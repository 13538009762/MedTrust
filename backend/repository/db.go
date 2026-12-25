package repository

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"medtrust-backend/config"
	"medtrust-backend/model"
)

var (
	DB             *gorm.DB
	initDBMu       sync.Mutex
	initializedDSN string
)

// TxRunner 事务内写操作收口：service 层通过它执行事务写入，不直接触碰 GORM 构建器
type TxRunner struct {
	db *gorm.DB
}

// Create 在事务内创建一条记录
func (t *TxRunner) Create(value interface{}) error {
	return t.db.Create(value).Error
}

// Save 在事务内整体保存一条记录
func (t *TxRunner) Save(value interface{}) error {
	return t.db.Save(value).Error
}

// FirstForUpdate 在事务内按主键查询并施加排他行锁 (SELECT ... FOR UPDATE)
func (t *TxRunner) FirstForUpdate(dest interface{}, id uint64) error {
	return t.db.Clauses(clause.Locking{Strength: "UPDATE"}).First(dest, id).Error
}

// WhereFind 在事务内按条件查询记录列表（按主键升序返回，保证并发聚合顺序确定）
func (t *TxRunner) WhereFind(dest interface{}, query interface{}, args ...interface{}) error {
	return t.db.Where(query, args...).Order("id ASC").Find(dest).Error
}

// WhereFindForUpdate 在事务内按条件查询并施加排他行锁（按主键升序加锁避免交叉死锁）
func (t *TxRunner) WhereFindForUpdate(dest interface{}, query interface{}, args ...interface{}) error {
	return t.db.Clauses(clause.Locking{Strength: "UPDATE"}).Where(query, args...).Order("id ASC").Find(dest).Error
}

// Model 在事务内指定目标表模型（批量更新场景）
func (t *TxRunner) Model(value interface{}) *TxRunnerQuery {
	return &TxRunnerQuery{db: t.db.Model(value)}
}

// TxRunnerQuery 事务内条件更新链（仅暴露收口的条件构建操作）
type TxRunnerQuery struct {
	db *gorm.DB
}

// Where 追加查询条件
func (q *TxRunnerQuery) Where(query interface{}, args ...interface{}) *TxRunnerQuery {
	return &TxRunnerQuery{db: q.db.Where(query, args...)}
}

// Updates 批量更新字段
func (q *TxRunnerQuery) Updates(values interface{}) error {
	return q.db.Updates(values).Error
}

// UpdatesRows 批量更新字段并返回受影响行数
func (q *TxRunnerQuery) UpdatesRows(values map[string]interface{}) (int64, error) {
	res := q.db.Updates(values)
	return res.RowsAffected, res.Error
}

// Update 更新单个字段
func (q *TxRunnerQuery) Update(column string, value interface{}) error {
	return q.db.Update(column, value).Error
}

// IsRecordNotFound 判定错误是否为 GORM 未找到记录（供上层区分正常缺失与底层 DB 故障，避免 Fail-Open）
func IsRecordNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}

// EscapeLikePattern 转义 SQL LIKE 通配符 (\, %, _)，防止恶意通配输入导致全表慢查询或越界匹配
func EscapeLikePattern(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// escapeLikePattern 保留包内别名，统一委托至 EscapeLikePattern
func escapeLikePattern(s string) string {
	return EscapeLikePattern(s)
}

// ensureDSNTimeouts 为 MySQL DSN 补充默认连接/读写超时参数（仅补充缺失项），防止慢查询无限阻塞连接池
func ensureDSNTimeouts(dsn string) string {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return dsn
	}
	base, query, hasQuery := strings.Cut(trimmed, "?")
	existing := make(map[string]bool)
	if hasQuery && query != "" {
		for _, part := range strings.Split(query, "&") {
			if k, _, ok := strings.Cut(part, "="); ok {
				existing[strings.ToLower(strings.TrimSpace(k))] = true
			}
		}
	}
	var additions []string
	if !existing["timeout"] {
		additions = append(additions, "timeout=5s")
	}
	if !existing["readtimeout"] {
		additions = append(additions, "readTimeout=15s")
	}
	if !existing["writetimeout"] {
		additions = append(additions, "writeTimeout=15s")
	}
	if len(additions) == 0 {
		return trimmed
	}
	if !hasQuery || query == "" {
		return base + "?" + strings.Join(additions, "&")
	}
	return trimmed + "&" + strings.Join(additions, "&")
}

// IsDBInitialized 轻量数据库就绪检查（替代 service 层直接读取 repository.DB）
func IsDBInitialized() bool {
	return DB != nil
}

// Transaction WP-14/WP-15: 多表原子写事务封装。fn 返回 error 时自动回滚。
func Transaction(fn func(tx *TxRunner) error) error {
	return TransactionWithContext(context.Background(), fn)
}

// TransactionWithContext 支持传入 context.Context 的多表原子写事务封装。
func TransactionWithContext(ctx context.Context, fn func(tx *TxRunner) error) error {
	if DB == nil {
		return errors.New("database not initialized")
	}
	db := DB
	if ctx != nil {
		db = db.WithContext(ctx)
	}
	return db.Transaction(func(txDB *gorm.DB) error {
		return fn(&TxRunner{db: txDB})
	})
}

// InitDB 初始化 MySQL 数据库连接、自动迁移表结构并幂等写入标准测试种子数据
func InitDB() (*gorm.DB, error) {
	dsn := ensureDSNTimeouts(config.AppConfig.Database.DSN)
	initDBMu.Lock()
	defer initDBMu.Unlock()
	if DB != nil && initializedDSN == dsn {
		return DB, nil
	}

	var err error
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to MySQL database: %w", err)
	}
	DB = db
	initializedDSN = dsn

	// 配置连接池参数与空闲回收时间，防止高并发及长时运行耗尽系统 TCP 端口与 MySQL 最大连接数
	if sqlDB, err := DB.DB(); err == nil {
		sqlDB.SetMaxIdleConns(20)
		sqlDB.SetMaxOpenConns(40)
		sqlDB.SetConnMaxLifetime(10 * time.Minute)
		sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	}

	// 无损迁移历史误拼列名 medical_exam_orders.ip_fsc_id -> ipfs_cid，防止 AutoMigrate 新建空列导致历史 CID 孤立
	if DB.Migrator().HasTable(&model.MedicalExamOrder{}) &&
		DB.Migrator().HasColumn(&model.MedicalExamOrder{}, "ip_fsc_id") &&
		!DB.Migrator().HasColumn(&model.MedicalExamOrder{}, "ipfs_cid") {
		if rErr := DB.Migrator().RenameColumn(&model.MedicalExamOrder{}, "ip_fsc_id", "ipfs_cid"); rErr != nil {
			log.Printf("[DB] Rename medical_exam_orders.ip_fsc_id -> ipfs_cid warning: %v", rErr)
		}
	}

	// 自动迁移 9 张核心表 + 扩展表
	err = DB.AutoMigrate(
		&model.User{},
		&model.Hospital{},
		&model.Department{},
		&model.MedicalRecord{},
		&model.MedicalFile{},
		&model.MedicalExamOrder{},
		&model.Authorization{},
		&model.AccessRequest{},
		&model.EmergencyAccessEvent{},
		&model.AuditLog{},
		&model.RiskRecord{},
		&model.BlockchainTransaction{},
		&model.ConsistencyTask{},
		&model.AccountChangeRequest{},
		&model.PatientEmergencyProfile{},
	)
	if err != nil {
		return nil, fmt.Errorf("failed to auto-migrate database schema: %w", err)
	}

	// 非生产环境下自动注入幂等标准测试种子数据
	if !config.AppConfig.IsProduction() {
		SeedInitialData(DB)
	}

	return DB, nil
}
