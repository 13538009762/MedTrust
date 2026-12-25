package repository

import (
	"context"
	"errors"
	"medtrust-backend/model"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type UserRepository struct {
	db *gorm.DB
}

var DefaultUserRepository = &UserRepository{}

func NewUserRepository(db *gorm.DB) *UserRepository {
	return &UserRepository{db: db}
}

func (r *UserRepository) conn() *gorm.DB {
	if r != nil && r.db != nil {
		return r.db
	}
	return DB
}

func (r *UserRepository) connWithCtx(ctx context.Context) *gorm.DB {
	db := r.conn()
	if db != nil && ctx != nil {
		return db.WithContext(ctx)
	}
	return db
}

func (r *UserRepository) FindByID(id uint64) (*model.User, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var u model.User
	if err := r.conn().First(&u, id).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *UserRepository) FindByUsername(username string) (*model.User, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var u model.User
	if err := r.conn().Where("username = ? OR user_no = ?", username, username).First(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *UserRepository) FindByUserNo(userNo string) (*model.User, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var u model.User
	if err := r.conn().Where("user_no = ?", userNo).First(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *UserRepository) Create(u *model.User) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	return r.conn().Create(u).Error
}

func (r *UserRepository) UpdateStatus(id uint64, status string) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	err := r.conn().Model(&model.User{}).Where("id = ?", id).Update("status", status).Error
	if err == nil {
		InvalidateUserStatus(id)
	}
	return err
}

func (r *UserRepository) ListUsers(role, keyword string, hospitalID uint64) ([]model.User, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	query := r.conn().Model(&model.User{})
	if role != "" {
		query = query.Where("role = ?", role)
	}
	if hospitalID > 0 {
		query = query.Where("hospital_id = ?", hospitalID)
	}
	if keyword != "" {
		like := "%" + escapeLikePattern(keyword) + "%"
		query = query.Where("real_name LIKE ? OR username LIKE ? OR user_no LIKE ?", like, like, like)
	}
	var users []model.User
	err := query.Omit("avatar").Limit(500).Find(&users).Error
	return users, err
}

func (r *UserRepository) FindHospitalByID(id uint64) (*model.Hospital, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var h model.Hospital
	if err := r.conn().First(&h, id).Error; err != nil {
		return nil, err
	}
	return &h, nil
}

func (r *UserRepository) ListHospitals() ([]model.Hospital, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var list []model.Hospital
	err := r.conn().Find(&list).Error
	return list, err
}

func (r *UserRepository) ListDepartments(hospitalID uint64) ([]model.Department, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var list []model.Department
	query := r.conn().Model(&model.Department{})
	if hospitalID > 0 {
		query = query.Where("hospital_id = ?", hospitalID)
	}
	err := query.Find(&list).Error
	return list, err
}

func (r *UserRepository) FindDepartmentByID(id uint64) (*model.Department, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var d model.Department
	if err := r.conn().First(&d, id).Error; err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *UserRepository) UpdatePassword(id uint64, newHash string) error {
	return r.UpdatePasswordWithPolicy(id, newHash, false)
}

func (r *UserRepository) UpdatePasswordWithPolicy(id uint64, newHash string, mustChangePwd bool) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	var nowNs int64
	err := r.conn().Transaction(func(tx *gorm.DB) error {
		var u model.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id, password_changed_at_ns").First(&u, id).Error; err != nil {
			return err
		}
		now := time.Now()
		nowNs = now.UnixNano()
		if u.PasswordChangedAtNs >= nowNs {
			nowNs = u.PasswordChangedAtNs + 1
		}
		return tx.Model(&model.User{}).Where("id = ?", id).Updates(map[string]interface{}{
			"password_hash":          newHash,
			"must_change_pwd":        mustChangePwd,
			"password_changed_at_ns": nowNs,
			"failed_login_count":     0,
			"locked_until":           nil,
			"updated_at":             now,
		}).Error
	})
	if err == nil {
		CachePasswordChangedAtNs(id, nowNs, 24*time.Hour)
		CacheUserMustChangePwd(id, mustChangePwd, 24*time.Hour)
	}
	return err
}

func (r *UserRepository) UpdateMedicalKeyHash(id uint64, hash string) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	return r.conn().Model(&model.User{}).Where("id = ?", id).Update("medical_key_hash", hash).Error
}

func (r *UserRepository) CheckStatus(id uint64) (string, error) {
	u, err := r.FindByID(id)
	if err != nil {
		return "", err
	}
	if u.Status == "" {
		return "NORMAL", nil
	}
	return u.Status, nil
}

func (r *UserRepository) FindByIDs(ids []uint64) ([]model.User, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	if len(ids) == 0 {
		return []model.User{}, nil
	}
	var users []model.User
	err := r.conn().Omit("avatar").Where("id IN ?", ids).Find(&users).Error
	return users, err
}

func (r *UserRepository) FindHospitalsByIDs(ids []uint64) ([]model.Hospital, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	if len(ids) == 0 {
		return []model.Hospital{}, nil
	}
	var hosps []model.Hospital
	err := r.conn().Where("id IN ?", ids).Find(&hosps).Error
	return hosps, err
}

func (r *UserRepository) FindUserByIDOrNoOrUsername(paramID string) (*model.User, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var u model.User
	var err error
	if id, parseErr := strconv.ParseUint(paramID, 10, 64); parseErr == nil && id > 0 {
		err = r.conn().First(&u, id).Error
	} else {
		err = r.conn().Where("user_no = ? OR username = ?", paramID, paramID).First(&u).Error
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *UserRepository) ListAllUsers() ([]model.User, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var users []model.User
	err := r.conn().Omit("avatar").Order("id asc").Limit(500).Find(&users).Error
	return users, err
}

func applyUserListFilters(q *gorm.DB, role, status, keyword string) *gorm.DB {
	if role != "" && strings.ToUpper(role) != "ALL" {
		q = q.Where("role = ?", role)
	}
	if status != "" {
		q = q.Where("status = ?", strings.ToUpper(status))
	}
	if keyword != "" {
		like := "%" + escapeLikePattern(keyword) + "%"
		q = q.Where("(username LIKE ? OR real_name LIKE ? OR phone = ? OR id_card = ? OR user_no LIKE ?)", like, like, keyword, keyword, like)
	}
	return q
}

// ListUsersFiltered 按角色/状态/关键字过滤用户目录（无分页模式，显式忽略 LONGTEXT avatar 列）
func (r *UserRepository) ListUsersFiltered(role, status, keyword string) ([]model.User, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	q := applyUserListFilters(r.conn().Model(&model.User{}).Omit("avatar"), role, status, keyword)
	var users []model.User
	err := q.Order("id asc").Limit(500).Find(&users).Error
	return users, err
}

// ListUsersPaged 分页及按角色/状态/关键字检索用户目录（显式忽略 LONGTEXT avatar 列防列表 OOM）
func (r *UserRepository) ListUsersPaged(page, pageSize int, role, status, keyword string) ([]model.User, int64, error) {
	if r.conn() == nil {
		return nil, 0, errors.New("database not initialized")
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 50
	} else if pageSize > 200 {
		pageSize = 200
	}

	q := applyUserListFilters(r.conn().Model(&model.User{}).Omit("avatar"), role, status, keyword)

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var users []model.User
	err := q.Order("id asc").Offset((page - 1) * pageSize).Limit(pageSize).Find(&users).Error
	return users, total, err
}

func (r *UserRepository) ListDoctors(keyword string, hospitalID uint64) ([]model.User, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	query := r.conn().Omit("avatar").Where("role = 'doctor'")
	if hospitalID > 0 {
		query = query.Where("hospital_id = ?", hospitalID)
	}
	if keyword != "" {
		like := "%" + escapeLikePattern(keyword) + "%"
		query = query.Where("real_name LIKE ? OR user_no LIKE ? OR title LIKE ?",
			like, like, like)
	}
	var doctors []model.User
	err := query.Limit(500).Find(&doctors).Error
	return doctors, err
}

func (r *UserRepository) FindDoctorByID(id uint64) (*model.User, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var doc model.User
	if err := r.conn().Where("id = ? AND role = 'doctor'", id).First(&doc).Error; err != nil {
		return nil, err
	}
	return &doc, nil
}

func (r *UserRepository) UserByIDOrNoAndUsername(paramID string) (*model.User, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var u model.User
	var err error
	if id, parseErr := strconv.ParseUint(paramID, 10, 64); parseErr == nil && id > 0 {
		err = r.conn().First(&u, id).Error
	} else {
		err = r.conn().Where("user_no = ? OR username = ?", paramID, paramID).First(&u).Error
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// FindUserStatusByID WP-15: 查询用户状态字段，供风控层直接获取医生执业状态
func (r *UserRepository) FindUserStatusByID(id uint64) (string, error) {
	if r.conn() == nil {
		return "", errors.New("database not initialized")
	}
	var u model.User
	if err := r.conn().Select("status").First(&u, id).Error; err != nil {
		return "", err
	}
	return u.Status, nil
}

// FindMustChangePwdByID 轻查询用户是否强制首次改密标记
func (r *UserRepository) FindMustChangePwdByID(id uint64) (bool, error) {
	if r.conn() == nil {
		return false, errors.New("database not initialized")
	}
	var u model.User
	if err := r.conn().Select("id, must_change_pwd").First(&u, id).Error; err != nil {
		return false, err
	}
	return u.MustChangePwd, nil
}

// FindPasswordChangedAtNsByID 轻查询用户最近改密时间戳（纳秒）
func (r *UserRepository) FindPasswordChangedAtNsByID(id uint64) (int64, error) {
	if r.conn() == nil {
		return 0, errors.New("database not initialized")
	}
	var u model.User
	if err := r.conn().Select("id, password_changed_at_ns").First(&u, id).Error; err != nil {
		return 0, err
	}
	return u.PasswordChangedAtNs, nil
}

// FindHospitalByIDFull 查询医院完整记录（含 Name）
func (r *UserRepository) FindHospitalByIDFull(id uint64) (*model.Hospital, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var h model.Hospital
	if err := r.conn().First(&h, id).Error; err != nil {
		return nil, err
	}
	return &h, nil
}

// ListPatients 按角色和关键字查询患者列表
func (r *UserRepository) ListPatients(keyword string) ([]model.User, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	query := r.conn().Model(&model.User{}).Omit("avatar").Where("role = ?", "patient")
	if keyword != "" {
		like := "%" + escapeLikePattern(keyword) + "%"
		query = query.Where("real_name LIKE ? OR phone = ? OR id_card = ? OR user_no LIKE ?",
			like, keyword, keyword, like)
	}
	var list []model.User
	err := query.Order("id asc").Limit(500).Find(&list).Error
	return list, err
}

// UserExistsByField WP-15: 根据白名单字段（用户名/员工号/手机号/身份证号）查询用户记录
func (r *UserRepository) UserExistsByField(field, value string) (*model.User, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var allowedCol string
	switch field {
	case "username", "user_no", "phone", "id_card":
		allowedCol = field
	default:
		return nil, errors.New("unsupported user lookup field")
	}
	var u model.User
	if err := r.conn().Omit("avatar").Where(allowedCol+" = ?", value).First(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

// CountByUsername WP-15: 统计指定用户名是否已存在（注册查重用，Fail-Closed 返回错误）
func (r *UserRepository) CountByUsername(username string) (int64, error) {
	if r.conn() == nil {
		return 0, errors.New("database not initialized")
	}
	var count int64
	if err := r.conn().Model(&model.User{}).Where("username = ?", username).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// CountByUserNo G-09: 统计指定业务编号/工号/档案号是否已存在（Fail-Closed 返回错误）
func (r *UserRepository) CountByUserNo(userNo string) (int64, error) {
	if r.conn() == nil {
		return 0, errors.New("database not initialized")
	}
	trimmed := strings.TrimSpace(userNo)
	if trimmed == "" {
		return 0, nil
	}
	var count int64
	if err := r.conn().Model(&model.User{}).Where("user_no = ?", trimmed).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// CountActiveAdmins ADM-07: 统计当前处于 NORMAL 正常状态的平台管理员数量
func (r *UserRepository) CountActiveAdmins() (int64, error) {
	if r.conn() == nil {
		return 0, errors.New("database not initialized")
	}
	var count int64
	err := r.conn().Model(&model.User{}).Where("role = ? AND status = ?", "admin", "NORMAL").Count(&count).Error
	return count, err
}

// CountUsersByRole ADM-07: 按角色统计全局用户数量（供管理台顶部 KPI 与角色页签展示真实总数）
func (r *UserRepository) CountUsersByRole() (map[string]int64, error) {
	result := map[string]int64{
		"total":      0,
		"doctor":     0,
		"technician": 0,
		"patient":    0,
		"supervisor": 0,
		"admin":      0,
	}
	if r.conn() == nil {
		return result, errors.New("database not initialized")
	}
	type roleCountRow struct {
		Role  string
		Count int64
	}
	var rows []roleCountRow
	if err := r.conn().Model(&model.User{}).Select("role, COUNT(*) AS count").Group("role").Scan(&rows).Error; err != nil {
		return result, err
	}
	var total int64
	for _, row := range rows {
		result[row.Role] = row.Count
		total += row.Count
	}
	result["total"] = total
	return result, nil
}

// UsersWithPlainMedicalKey WP-15: 查询所有残留明文医疗密钥的用户（供密钥迁移使用）
func (r *UserRepository) UsersWithPlainMedicalKey() ([]model.User, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var users []model.User
	err := r.conn().Where("medical_key != '' AND (medical_key_hash = '' OR medical_key_hash IS NULL)").Find(&users).Error
	return users, err
}

// UpdateMedicalKeyMigration WP-15: 更新用户医疗密钥为哈希存储
func (r *UserRepository) UpdateMedicalKeyMigration(userID uint64, newHash string) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	return r.conn().Model(&model.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"medical_key_hash": newHash,
		"medical_key":      "",
		"updated_at":       time.Now(),
	}).Error
}

// UserExistsByIDCard WP-15: 检查身份证号是否已被其他用户使用（Fail-Closed 返回错误）
func (r *UserRepository) UserExistsByIDCard(idCard string, excludeID uint64) (bool, error) {
	if r.conn() == nil {
		return false, errors.New("database not initialized")
	}
	var count int64
	if err := r.conn().Model(&model.User{}).Where("id_card = ? AND id != ?", idCard, excludeID).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// UserExistsByPhone ADM-03: 检查手机号是否已被其他用户使用（Fail-Closed 返回错误）
func (r *UserRepository) UserExistsByPhone(phone string, excludeID uint64) (bool, error) {
	if r.conn() == nil {
		return false, errors.New("database not initialized")
	}
	trimmed := strings.TrimSpace(phone)
	if trimmed == "" {
		return false, nil
	}
	var count int64
	if err := r.conn().Model(&model.User{}).Where("phone = ? AND id != ?", trimmed, excludeID).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// UpdateUserFields WP-15: 按用户 ID 批量更新指定字段
func (r *UserRepository) UpdateUserFields(userID uint64, updates map[string]interface{}) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	if err := r.conn().Model(&model.User{}).Where("id = ?", userID).Updates(updates).Error; err != nil {
		return err
	}
	if v, ok := updates["must_change_pwd"]; ok {
		if b, okBool := v.(bool); okBool {
			CacheUserMustChangePwd(userID, b, 24*time.Hour)
		} else {
			InvalidateUserMustChangePwd(userID)
		}
	}
	return nil
}

// IncrementFailedLogin 原子递增用户密码错误次数并在达到阈值时自动锁定账号，防止并发撞库 TOCTOU 绕过。
// 当上一轮锁定期已届满 (LockedUntil <= now) 时先归零历史失败计数，防止单次误输即再次锁号的永久锁号 DoS。
func (r *UserRepository) IncrementFailedLogin(userID uint64, lockThreshold int, lockDuration time.Duration) (int, error) {
	if r.conn() == nil {
		return 0, errors.New("database not initialized")
	}
	var newCount int
	err := r.conn().Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		var u model.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id, failed_login_count, locked_until").First(&u, userID).Error; err != nil {
			return err
		}
		baseCount := u.FailedLoginCount
		clearExpiredLock := false
		if u.LockedUntil != nil && !u.LockedUntil.After(now) {
			baseCount = 0
			clearExpiredLock = true
		}
		newCount = baseCount + 1
		updates := map[string]interface{}{
			"failed_login_count": newCount,
		}
		if lockThreshold > 0 && newCount >= lockThreshold {
			updates["locked_until"] = now.Add(lockDuration)
		} else if clearExpiredLock {
			updates["locked_until"] = nil
		}
		return tx.Model(&model.User{}).Where("id = ?", userID).Updates(updates).Error
	})
	return newCount, err
}
