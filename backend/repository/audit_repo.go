package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"medtrust-backend/model"
)

type AuditRepository struct {
	db *gorm.DB
}

var DefaultAuditRepository = &AuditRepository{}

func NewAuditRepository(db *gorm.DB) *AuditRepository {
	return &AuditRepository{db: db}
}

func (r *AuditRepository) conn() *gorm.DB {
	if r != nil && r.db != nil {
		return r.db
	}
	return DB
}

func (r *AuditRepository) connWithCtx(ctx context.Context) *gorm.DB {
	db := r.conn()
	if db != nil && ctx != nil {
		return db.WithContext(ctx)
	}
	return db
}

func (r *AuditRepository) Create(log *model.AuditLog) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	return r.conn().Create(log).Error
}

func (r *AuditRepository) List(userID, hospitalID uint64, opType, riskLevel string, limit, offset int) ([]model.AuditLog, int64, error) {
	if r.conn() == nil {
		return nil, 0, errors.New("database not initialized")
	}
	query := r.conn().Model(&model.AuditLog{})
	if userID > 0 {
		query = query.Where("user_id = ?", userID)
	}
	if hospitalID > 0 {
		query = query.Where("hospital_id = ?", hospitalID)
	}
	if opType != "" {
		query = query.Where("operation_type = ?", opType)
	}
	if riskLevel != "" {
		query = query.Where("risk_level = ?", riskLevel)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 50
	} else if limit > 200 {
		limit = 200
	}
	var logs []model.AuditLog
	err := query.Order("created_at DESC").Limit(limit).Offset(offset).Find(&logs).Error
	return logs, total, err
}

func (r *AuditRepository) CountRecentAccess(doctorID uint64, duration time.Duration) int64 {
	if r.conn() == nil {
		return 0
	}
	var count int64
	since := time.Now().Add(-duration)
	r.conn().Model(&model.AuditLog{}).
		Where("user_id = ? AND created_at >= ?", doctorID, since).
		Count(&count)
	return count
}

func (r *AuditRepository) CountDistinctPatients(doctorID uint64, duration time.Duration) int64 {
	if r.conn() == nil {
		return 0
	}
	var count int64
	since := time.Now().Add(-duration)
	r.conn().Table("audit_logs").
		Joins("JOIN medical_records ON audit_logs.target_id = medical_records.record_no").
		Where("audit_logs.user_id = ? AND audit_logs.operation_type IN ('ACCESS', 'ACCESS_EVALUATE') AND audit_logs.result IN ('SUCCESS', 'ALLOWED') AND audit_logs.created_at >= ?", doctorID, since).
		Distinct("medical_records.patient_id").
		Count(&count)
	return count
}

func (r *AuditRepository) CountHistoricalViolations(doctorID uint64, days int) int64 {
	if r.conn() == nil {
		return 0
	}
	var count int64
	since := time.Now().AddDate(0, 0, -days)
	r.conn().Model(&model.EmergencyAccessEvent{}).
		Where("doctor_id = ? AND audit_status = 'CLOSED_VIOLATION' AND created_at >= ?", doctorID, since).
		Count(&count)
	return count
}

func (r *AuditRepository) GetDashboardStats() (*model.DashboardStatsDTO, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}

	stats := &model.DashboardStatsDTO{
		OrgStats:         make(map[string]int64),
		RiskDistribution: make(map[string]int64),
	}

	// 跨院共享与调阅总数
	var accessCount int64
	r.conn().Model(&model.AuditLog{}).Where("operation_type IN ('ACCESS', 'ACCESS_EVALUATE', 'BREAK_GLASS') AND result IN ('SUCCESS', 'ALLOWED')").Count(&accessCount)
	stats.TotalSharedCount = accessCount

	// 高危拦截
	var highRiskCount int64
	r.conn().Model(&model.AuditLog{}).Where("risk_level = 'HIGH' OR result = 'INTERCEPTED'").Count(&highRiskCount)
	stats.HighRiskAlerts = highRiskCount

	// 待审急诊事件（对齐 EmergencyRepository.CountPendingAudits）
	var pendingEmg int64
	r.conn().Model(&model.EmergencyAccessEvent{}).Where("audit_status IN ('PENDING_AUDIT', 'UNDER_INVESTIGATION')").Count(&pendingEmg)
	stats.PendingEmergencies = pendingEmg

	// 风险分布
	type riskCount struct {
		RiskLevel string
		Count     int64
	}
	var rcList []riskCount
	r.conn().Model(&model.AuditLog{}).Select("risk_level, count(*) as count").Group("risk_level").Scan(&rcList)
	for _, rc := range rcList {
		stats.RiskDistribution[rc.RiskLevel] = rc.Count
	}

	return stats, nil
}

type HospStat struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

type RiskStat struct {
	RiskLevel string `json:"risk_level"`
	Count     int64  `json:"count"`
}

type DayTrend struct {
	Date           string `json:"date"`
	FlowCount      int64  `json:"flow_count"`
	InterceptCount int64  `json:"intercept_count"`
}

type FlowItem struct {
	Source string `json:"source" gorm:"column:src"`
	Target string `json:"target" gorm:"column:tgt"`
	Value  int64  `json:"value"  gorm:"column:cnt"`
}

type PatientAuditFilter struct {
	PatientID     uint64
	UserNo        string
	RecordTargets []string
	AuthNos       []string
	EventNos      []string
	RequestNos    []string
}

func (r *AuditRepository) CountTotal() int64 {
	if r.conn() == nil {
		return 0
	}
	var count int64
	r.conn().Model(&model.AuditLog{}).Count(&count)
	return count
}

func (r *AuditRepository) CountIntercepted() int64 {
	if r.conn() == nil {
		return 0
	}
	var count int64
	r.conn().Model(&model.AuditLog{}).Where("result IN ('INTERCEPTED', 'FAILED')").Count(&count)
	return count
}

func (r *AuditRepository) GetHospStats() []HospStat {
	if r.conn() == nil {
		return nil
	}
	var hospStats []HospStat
	r.conn().Raw(`
		SELECT h.name, COUNT(r.id) as count 
		FROM hospitals h 
		LEFT JOIN medical_records r ON h.id = r.hospital_id 
		GROUP BY h.id, h.name
	`).Scan(&hospStats)
	return hospStats
}

func (r *AuditRepository) GetRiskStats() []RiskStat {
	if r.conn() == nil {
		return nil
	}
	var riskStats []RiskStat
	r.conn().Raw(`SELECT risk_level, COUNT(id) as count FROM audit_logs GROUP BY risk_level`).Scan(&riskStats)
	return riskStats
}

func (r *AuditRepository) GetThroughputTrends(days int) []DayTrend {
	if r.conn() == nil || days <= 0 {
		return nil
	}
	now := time.Now()
	loc := now.Location()
	startOfRange := time.Date(now.Year(), now.Month(), now.Day()-(days-1), 0, 0, 0, 0, loc)
	endOfRange := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, loc)

	type dayRow struct {
		DayKey         string `gorm:"column:day_key"`
		FlowCount      int64  `gorm:"column:flow_cnt"`
		InterceptCount int64  `gorm:"column:int_cnt"`
	}
	var rows []dayRow
	r.conn().Raw(`
		SELECT DATE_FORMAT(created_at, '%Y-%m-%d') AS day_key,
			COUNT(*) AS flow_cnt,
			SUM(CASE WHEN result IN ('INTERCEPTED', 'FAILED') THEN 1 ELSE 0 END) AS int_cnt
		FROM audit_logs
		WHERE created_at >= ? AND created_at < ?
		GROUP BY day_key
	`, startOfRange, endOfRange).Scan(&rows)

	byDay := make(map[string]dayRow, len(rows))
	for _, row := range rows {
		byDay[row.DayKey] = row
	}

	trendList := make([]DayTrend, 0, days)
	for i := days - 1; i >= 0; i-- {
		dayTime := time.Date(now.Year(), now.Month(), now.Day()-i, 0, 0, 0, 0, loc)
		dayKey := dayTime.Format("2006-01-02")
		row := byDay[dayKey]
		trendList = append(trendList, DayTrend{
			Date:           dayTime.Format("01-02"),
			FlowCount:      row.FlowCount,
			InterceptCount: row.InterceptCount,
		})
	}
	return trendList
}

func (r *AuditRepository) GetAccessHeatmapMatrix() [][3]int {
	if r.conn() == nil {
		return nil
	}
	type HeatItem struct {
		Weekday int `gorm:"column:wd"`
		Hour    int `gorm:"column:hr"`
		Count   int `gorm:"column:cnt"`
	}
	var dbItems []HeatItem
	since := time.Now().AddDate(0, 0, -7)
	r.conn().Raw(`
		SELECT WEEKDAY(created_at) AS wd, HOUR(created_at) AS hr, COUNT(*) AS cnt
		FROM audit_logs
		WHERE created_at >= ?
			AND operation_type IN ('ACCESS', 'ACCESS_EVALUATE', 'VIEW', 'DOWNLOAD', 'BREAK_GLASS', 'KEY_UNLOCK_SUCCESS', 'LIST_RECORDS')
		GROUP BY wd, hr
	`, since).Scan(&dbItems)

	matrix := make(map[string]int, 7*24)
	for _, item := range dbItems {
		key := fmt.Sprintf("%d-%d", item.Hour, item.Weekday)
		matrix[key] += item.Count
	}

	result := make([][3]int, 0, 7*24)
	for wd := 0; wd < 7; wd++ {
		for hr := 0; hr < 24; hr++ {
			key := fmt.Sprintf("%d-%d", hr, wd)
			result = append(result, [3]int{hr, wd, matrix[key]})
		}
	}
	return result
}

func (r *AuditRepository) GetHospitalFlows() []FlowItem {
	if r.conn() == nil {
		return nil
	}
	flows := make([]FlowItem, 0)
	r.conn().Raw(`
		SELECT 
			sh.name AS src,
			th.name AS tgt,
			COUNT(*) AS cnt
		FROM access_requests ar
		JOIN hospitals sh ON ar.source_hospital_id = sh.id
		JOIN hospitals th ON ar.target_hospital_id = th.id
		WHERE ar.source_hospital_id != ar.target_hospital_id
			AND ar.status = 'APPROVED'
		GROUP BY sh.name, th.name
	`).Scan(&flows)
	return flows
}

func (r *AuditRepository) GetAuthFunnelStats() (total, handled, approved, active int64) {
	if r.conn() == nil {
		return 0, 0, 0, 0
	}
	now := time.Now()
	r.conn().Model(&model.AccessRequest{}).Count(&total)
	r.conn().Model(&model.AccessRequest{}).Where("status IN ('APPROVED', 'REJECTED')").Count(&handled)
	r.conn().Model(&model.AccessRequest{}).Where("status = 'APPROVED'").Count(&approved)
	r.conn().Model(&model.Authorization{}).
		Where("status = 'ACTIVE' AND auth_target_type != 'PRIVATE' AND (start_time IS NULL OR start_time <= ?) AND end_time > ?", now, now).
		Count(&active)
	return total, handled, approved, active
}

// GetBlockchainTxStats SUP-09: 从持久化交易表聚合真实存证交易总数与最大区块高度，防止重启归零
func (r *AuditRepository) GetBlockchainTxStats() (int64, uint64) {
	if r.conn() == nil {
		return 0, 0
	}
	var total int64
	r.conn().Model(&model.BlockchainTransaction{}).Count(&total)
	var maxBlock struct {
		MaxBlock uint64 `gorm:"column:max_block"`
	}
	r.conn().Model(&model.BlockchainTransaction{}).Select("COALESCE(MAX(block_no), 0) AS max_block").Scan(&maxBlock)
	return total, maxBlock.MaxBlock
}

func (r *AuditRepository) ListBlockchainTransactions(businessType, txID, status string, offset, limit int) ([]model.BlockchainTransaction, int64, error) {
	if r.conn() == nil {
		return nil, 0, errors.New("database not initialized")
	}
	query := r.conn().Model(&model.BlockchainTransaction{})
	if businessType != "" {
		query = query.Where("business_type = ?", businessType)
	}
	if txID != "" {
		query = query.Where("tx_id LIKE ?", "%"+escapeLikePattern(txID)+"%")
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 50
	} else if limit > 200 {
		limit = 200
	}
	var list []model.BlockchainTransaction
	err := query.Order("id desc").Offset(offset).Limit(limit).Find(&list).Error
	return list, total, err
}

func filterValidAuditTargets(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		t := strings.TrimSpace(v)
		if t == "" || t == "__EMPTY__" {
			continue
		}
		out = append(out, t)
	}
	return out
}

func applyAuditLogFilters(query *gorm.DB, opType, riskLevel, keyword string, filter *PatientAuditFilter) *gorm.DB {
	if opType != "" {
		query = query.Where("operation_type = ?", opType)
	}
	if riskLevel != "" {
		query = query.Where("risk_level = ?", riskLevel)
	}
	if filter != nil {
		clauses := []string{"user_id = ?"}
		args := []interface{}{filter.PatientID}

		patientTargets := []string{fmt.Sprintf("PATIENT_%d", filter.PatientID), fmt.Sprintf("%d", filter.PatientID)}
		if u := strings.TrimSpace(filter.UserNo); u != "" {
			patientTargets = append(patientTargets, u)
		}
		clauses = append(clauses, "target_type = 'PATIENT' AND target_id IN ?")
		args = append(args, patientTargets)

		if recs := filterValidAuditTargets(filter.RecordTargets); len(recs) > 0 {
			clauses = append(clauses, "target_type = 'RECORD' AND target_id IN ?")
			args = append(args, recs)
		}
		if auths := filterValidAuditTargets(filter.AuthNos); len(auths) > 0 {
			clauses = append(clauses, "target_type IN ('AUTH', 'AUTHORIZATION') AND target_id IN ?")
			args = append(args, auths)
		}
		if evs := filterValidAuditTargets(filter.EventNos); len(evs) > 0 {
			clauses = append(clauses, "target_type IN ('EVENT', 'EMERGENCY') AND target_id IN ?")
			args = append(args, evs)
		}
		if reqs := filterValidAuditTargets(filter.RequestNos); len(reqs) > 0 {
			clauses = append(clauses, "target_type IN ('REQUEST', 'ACCESS_REQUEST') AND target_id IN ?")
			args = append(args, reqs)
		}
		query = query.Where("("+strings.Join(clauses, " OR ")+")", args...)
	}
	if kw := strings.TrimSpace(keyword); kw != "" {
		like := "%" + escapeLikePattern(kw) + "%"
		query = query.Where(
			"log_id LIKE ? OR target_id LIKE ? OR operation_type LIKE ? OR reason LIKE ? OR user_id IN (SELECT id FROM users WHERE real_name LIKE ? OR username LIKE ?)",
			like, like, like, like, like, like,
		)
	}
	return query
}

func (r *AuditRepository) ListAuditLogsWithFilter(opType, riskLevel string, filter *PatientAuditFilter, limit int) ([]model.AuditLog, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	query := applyAuditLogFilters(r.conn().Model(&model.AuditLog{}), opType, riskLevel, "", filter)
	if limit <= 0 {
		limit = 100
	} else if limit > 200 {
		limit = 200
	}
	var list []model.AuditLog
	err := query.Order("id desc").Limit(limit).Find(&list).Error
	return list, err
}

// ListAuditLogsPaged SUP-06: 支持关键词检索与服务端分页的审计日志查询
func (r *AuditRepository) ListAuditLogsPaged(opType, riskLevel, keyword string, filter *PatientAuditFilter, page, pageSize int) ([]model.AuditLog, int64, error) {
	if r.conn() == nil {
		return nil, 0, errors.New("database not initialized")
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	} else if pageSize > 200 {
		pageSize = 200
	}
	query := applyAuditLogFilters(r.conn().Model(&model.AuditLog{}), opType, riskLevel, keyword, filter)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var list []model.AuditLog
	offset := (page - 1) * pageSize
	err := query.Order("id desc").Offset(offset).Limit(pageSize).Find(&list).Error
	return list, total, err
}

// RecentAuditAccessCount 查询指定用户在窗口期内的有效独立就诊访问次数（带 30 秒同患者子资源去重）
func (r *AuditRepository) RecentAuditAccessCount(doctorID, patientID uint64, duration time.Duration) int64 {
	count, _ := r.RecentAuditAccessCountWithErr(doctorID, patientID, duration)
	return count
}

// RecentAuditAccessCountWithErr 查询指定用户在窗口期内的有效独立访问次数（SQL 按整数秒去重消除 LIMIT 500 致盲，Go 滑窗 30s 合并去重，并显式返回 r.conn() 错误供风控引擎 Fail-Safe 保守加分）
func (r *AuditRepository) RecentAuditAccessCountWithErr(doctorID, patientID uint64, duration time.Duration) (int64, error) {
	if r.conn() == nil {
		return 0, errors.New("database not initialized")
	}
	since := time.Now().Add(-duration)
	var secs []int64
	err := r.conn().Raw(`
		SELECT DISTINCT FLOOR(UNIX_TIMESTAMP(al.created_at)) AS sec
		FROM audit_logs al
		LEFT JOIN medical_records mr ON al.target_id = mr.record_no
		LEFT JOIN users pat ON al.target_type = 'PATIENT' AND al.target_id = pat.user_no
		WHERE al.user_id = ?
			AND al.created_at >= ?
			AND al.operation_type IN ('ACCESS', 'ACCESS_EVALUATE', 'KEY_UNLOCK_SUCCESS')
			AND al.result IN ('SUCCESS', 'ALLOWED')
			AND (mr.patient_id = ? OR pat.id = ?)
		ORDER BY sec ASC
	`, doctorID, since, patientID, patientID).Scan(&secs).Error
	if err != nil {
		return 0, err
	}
	// 30 秒同患者子资源合并去重：打开单病历并发触发详情+院感+多影像+验真仅计 1 次独立就诊调阅
	var count int64
	var lastKept int64
	for _, sec := range secs {
		if count == 0 || sec-lastKept >= 30 {
			count++
			lastKept = sec
		}
	}
	return count, nil
}

// DistinctPatientsAccessedByDoctor 查询指定医生在窗口期内访问的不同患者数（替代服务层直接操作 audit_logs 表）
func (r *AuditRepository) DistinctPatientsAccessedByDoctor(doctorID uint64, duration time.Duration) int64 {
	count, _ := r.DistinctPatientsAccessedByDoctorWithErr(doctorID, duration)
	return count
}

// DistinctPatientsAccessedByDoctorWithErr 查询指定医生在窗口期内访问的不同患者数（纳入 KEY_UNLOCK_SUCCESS 记录级与患者级解锁），显式返回 r.conn() 错误供风控 Fail-Safe 处理
func (r *AuditRepository) DistinctPatientsAccessedByDoctorWithErr(doctorID uint64, duration time.Duration) (int64, error) {
	if r.conn() == nil {
		return 0, errors.New("database not initialized")
	}
	var count int64
	since := time.Now().Add(-duration)
	err := r.conn().Raw(`
		SELECT COUNT(DISTINCT COALESCE(mr.patient_id, pat.id))
		FROM audit_logs al
		LEFT JOIN medical_records mr ON al.target_id = mr.record_no
		LEFT JOIN users pat ON al.target_type = 'PATIENT' AND al.target_id = pat.user_no
		WHERE al.user_id = ?
			AND al.created_at >= ?
			AND al.operation_type IN ('ACCESS', 'ACCESS_EVALUATE', 'KEY_UNLOCK_SUCCESS')
			AND al.result IN ('SUCCESS', 'ALLOWED')
			AND COALESCE(mr.patient_id, pat.id) IS NOT NULL
	`, doctorID, since).Scan(&count).Error
	if err != nil {
		return 0, err
	}
	return count, nil
}

// CreateRiskRecord 创建风控记录 WP-15
func (r *AuditRepository) CreateRiskRecord(riskRec *model.RiskRecord) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	return r.conn().Create(riskRec).Error
}

// UpdateFabricTxID WP-15: 回填审计日志的 fabric_tx_id 字段
func (r *AuditRepository) UpdateFabricTxID(logID uint64, txID string) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	return r.conn().Model(&model.AuditLog{}).Where("id = ?", logID).Update("fabric_tx_id", txID).Error
}

// ExpirePendingAccessRequests WP-15: 自动标记超期未审批调阅申请为 EXPIRED（供清理服务调用）
func (r *AuditRepository) ExpirePendingAccessRequests(now time.Time) (int64, error) {
	if r.conn() == nil {
		return 0, errors.New("database not initialized")
	}
	res := r.conn().Model(&model.AccessRequest{}).
		Where("status = ? AND expire_at > ? AND expire_at < ?", "PENDING", time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), now).
		Updates(map[string]interface{}{
			"status":   "EXPIRED",
			"decision": "EXPIRED",
		})
	return res.RowsAffected, res.Error
}

// GetActiveMedicalFileCIDs WP-15: 查询所有非空 ipfs_cid（合并 medical_files 与 medical_exam_orders，供清理孤儿文件防误删检查附件）
func (r *AuditRepository) GetActiveMedicalFileCIDs() ([]string, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var fileCIDs []string
	if err := r.conn().Model(&model.MedicalFile{}).Where("ipfs_cid != ''").Pluck("ipfs_cid", &fileCIDs).Error; err != nil {
		return nil, err
	}
	var orderCIDs []string
	if err := r.conn().Model(&model.MedicalExamOrder{}).Where("ipfs_cid != ''").Pluck("ipfs_cid", &orderCIDs).Error; err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(fileCIDs)+len(orderCIDs))
	merged := make([]string, 0, len(fileCIDs)+len(orderCIDs))
	for _, cid := range fileCIDs {
		if cid != "" {
			if _, ok := seen[cid]; !ok {
				seen[cid] = struct{}{}
				merged = append(merged, cid)
			}
		}
	}
	for _, cid := range orderCIDs {
		if cid != "" {
			if _, ok := seen[cid]; !ok {
				seen[cid] = struct{}{}
				merged = append(merged, cid)
			}
		}
	}
	return merged, nil
}
