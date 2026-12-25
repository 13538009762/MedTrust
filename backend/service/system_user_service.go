package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"medtrust-backend/model"
	"medtrust-backend/pkg/security"
	"medtrust-backend/pkg/sse"
	"medtrust-backend/repository"
)

type SystemUserService struct{}

var DefaultSystemUserService = &SystemUserService{}

// ListUsersParams 用户目录查询入参
type ListUsersParams struct {
	HasPagination bool
	Page          int
	PageSize      int
	RoleFilter    string
	StatusFilter  string
	Keyword       string
	IsAdmin       bool
}

// ListUsers 分页或全量查询用户目录，并按角色执行 PII 脱敏与关联名称批量装配。
func (s *SystemUserService) ListUsers(p ListUsersParams) ([]model.User, int64, int, int, map[string]int64, error) {
	var users []model.User
	var total int64
	page := p.Page
	pageSize := p.PageSize
	var queryErr error

	if p.HasPagination {
		if page < 1 {
			page = 1
		}
		if pageSize <= 0 {
			pageSize = 50
		} else if pageSize > 200 {
			pageSize = 200
		}
		users, total, queryErr = repository.DefaultUserRepository.ListUsersPaged(page, pageSize, p.RoleFilter, p.StatusFilter, p.Keyword)
	} else {
		users, queryErr = repository.DefaultUserRepository.ListUsersFiltered(p.RoleFilter, p.StatusFilter, p.Keyword)
	}
	if queryErr != nil {
		return nil, 0, page, pageSize, nil, newServiceError(500, "查询用户目录失败")
	}

	hospIDs := make([]uint64, 0, len(users))
	deptIDs := make([]uint64, 0, len(users))
	for i := range users {
		users[i].HasMedicalKey = (users[i].MedicalKeyHash != "" || users[i].MedicalKey != "")
		users[i].PasswordHash = ""
		users[i].MedicalKey = ""
		users[i].MedicalKeyHash = ""
		if !p.IsAdmin {
			users[i].IDCard = maskIDCardService(users[i].IDCard)
			users[i].Phone = maskPhoneService(users[i].Phone)
		}
		if users[i].HospitalID > 0 {
			hospIDs = append(hospIDs, users[i].HospitalID)
		}
		if users[i].DepartmentID > 0 {
			deptIDs = append(deptIDs, users[i].DepartmentID)
		}
	}
	hospMap := loadHospitalsMapBatchService(hospIDs)
	deptMap := loadDepartmentsMapBatchService(deptIDs)
	for i := range users {
		if h, ok := hospMap[users[i].HospitalID]; ok {
			users[i].HospitalNo = h.HospitalNo
			users[i].HospitalName = h.Name
			st := h.Status
			users[i].HospitalStatus = &st
		}
		if d, ok := deptMap[users[i].DepartmentID]; ok {
			users[i].DepartmentName = d.Name
		}
	}

	var roleCounts map[string]int64
	if p.HasPagination {
		rc, rcErr := repository.DefaultUserRepository.CountUsersByRole()
		if rcErr != nil {
			roleCounts = map[string]int64{"total": total}
		} else {
			roleCounts = rc
		}
	}
	return users, total, page, pageSize, roleCounts, nil
}

// UpdateUserStatus 在事务内安全更新账号状态，防止管理员归零及离职账号恢复。
func (s *SystemUserService) UpdateUserStatus(callerID uint64, clientIP, paramID, rawStatus string) (*model.User, error) {
	status := strings.ToUpper(strings.TrimSpace(rawStatus))
	if status != "NORMAL" && status != "RESTRICTED" && status != "DISABLED" {
		return nil, newServiceError(400, "状态值无效，仅支持 NORMAL, RESTRICTED, DISABLED")
	}

	targetUser, err := repository.DefaultUserRepository.FindUserByIDOrNoOrUsername(paramID)
	if err != nil || targetUser == nil {
		return nil, newServiceError(404, "用户不存在")
	}
	if targetUser.ID == callerID && status != "NORMAL" {
		return nil, newServiceError(400, "安全拦截：管理员严禁限制或停用当前正在使用的自身账号")
	}

	type badRequestErr struct{ msg string }
	var (
		u                    model.User
		disabledPwdChangedNs int64
		brErr                *badRequestErr
	)
	now := time.Now()
	txErr := repository.Transaction(func(tx *repository.TxRunner) error {
		var activeAdmins []model.User
		adminsLocked := false
		if targetUser.Role == "admin" && status != "NORMAL" {
			if err := tx.WhereFindForUpdate(&activeAdmins, "role = ? AND status = ?", "admin", "NORMAL"); err != nil {
				return err
			}
			adminsLocked = true
		}
		if err := tx.FirstForUpdate(&u, targetUser.ID); err != nil {
			return err
		}
		if status == "RESTRICTED" && u.Role != "doctor" {
			brErr = &badRequestErr{msg: "状态约束：仅临床执业医生 (doctor) 角色支持 RESTRICTED 跨院限制状态"}
			return errors.New(brErr.msg)
		}
		if u.Role == "admin" && u.Status == "NORMAL" && status != "NORMAL" {
			if !adminsLocked {
				if err := tx.WhereFindForUpdate(&activeAdmins, "role = ? AND status = ?", "admin", "NORMAL"); err != nil {
					return err
				}
			}
			if len(activeAdmins) <= 1 {
				brErr = &badRequestErr{msg: "安全拦截：系统必须至少保留一名正常状态的管理员，禁止停用最后一名管理员"}
				return errors.New(brErr.msg)
			}
		}
		if u.DeactivatedReason == DeactivatedReasonResigned && status != "DISABLED" {
			brErr = &badRequestErr{msg: "安全拦截：已办理离职注销归档的账号不可直接恢复启用，如重新入职请按新工号重新建档"}
			return errors.New(brErr.msg)
		}

		statusUpdates := map[string]interface{}{
			"status":     status,
			"updated_at": now,
		}
		if status == "DISABLED" {
			nowNs := now.UnixNano()
			if u.PasswordChangedAtNs >= nowNs {
				nowNs = u.PasswordChangedAtNs + 1
			}
			disabledPwdChangedNs = nowNs
			statusUpdates["password_changed_at_ns"] = nowNs
			if u.DeactivatedReason != DeactivatedReasonResigned {
				statusUpdates["deactivated_reason"] = DeactivatedReasonAdminDisabled
			}
			if u.DeactivatedAt == nil {
				statusUpdates["deactivated_at"] = &now
			}
			return tx.Model(&model.User{}).Where("id = ?", u.ID).Updates(statusUpdates)
		}

		statusUpdates["deactivated_reason"] = ""
		statusUpdates["deactivated_at"] = nil
		statusUpdates["deactivation_note"] = ""
		rows, uErr := tx.Model(&model.User{}).
			Where("id = ? AND (deactivated_reason != ? OR deactivated_reason IS NULL)", u.ID, DeactivatedReasonResigned).
			UpdatesRows(statusUpdates)
		if uErr != nil {
			return uErr
		}
		if rows == 0 {
			brErr = &badRequestErr{msg: "安全拦截：已办理离职注销归档的账号不可直接恢复启用，如重新入职请按新工号重新建档"}
			return errors.New(brErr.msg)
		}
		return nil
	})
	if txErr != nil {
		if brErr != nil {
			return nil, newServiceError(400, brErr.msg)
		}
		return nil, newServiceError(500, "更新账号状态失败: "+txErr.Error())
	}

	repository.InvalidateUserStatus(u.ID)
	u.Status = status
	if status == "DISABLED" {
		if disabledPwdChangedNs > 0 {
			repository.CachePasswordChangedAtNs(u.ID, disabledPwdChangedNs, 24*time.Hour)
		}
		sse.Default.DisconnectUser(u.ID)
	} else {
		sse.Default.Publish(u.ID, sse.NotifyEvent{
			Type:    "user_status_changed",
			Title:   "账号状态已变更",
			Message: fmt.Sprintf("您的账号状态已由系统管理员更新为 %s", status),
			Payload: map[string]interface{}{"status": status},
		})
	}
	if DefaultAuditService != nil {
		DefaultAuditService.Log(callerID, "UPDATE_USER_STATUS", "USER", u.UserNo, u.HospitalID, "SUCCESS", "LOW", clientIP)
	}
	return &u, nil
}

// ResetUserPassword 管理员重置用户密码（为空时自动生成临时随机密码并强制首登改密）。
func (s *SystemUserService) ResetUserPassword(callerID uint64, clientIP, paramID, newPassword string) (*model.User, bool, string, error) {
	u, err := repository.DefaultUserRepository.FindUserByIDOrNoOrUsername(paramID)
	if err != nil {
		return nil, false, "", newServiceError(404, "用户不存在")
	}
	if u.ID == callerID {
		return nil, false, "", newServiceError(400, "安全拦截：禁止通过重置接口重置当前登录自身密码，请前往个人中心自主修改")
	}
	if u.DeactivatedReason == DeactivatedReasonResigned {
		return nil, false, "", newServiceError(400, "安全拦截：已离职注销归档的账号禁止重置密码")
	}

	newPwd := strings.TrimSpace(newPassword)
	isRandomTemp := false
	if newPwd == "" {
		newPwd = GenerateSecureRandomPassword(10)
		isRandomTemp = true
	} else if err := security.ValidatePasswordStrength(newPwd); err != nil {
		return nil, false, "", newServiceError(400, "新密码强度不足: "+err.Error())
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(newPwd), bcrypt.DefaultCost)
	if err != nil {
		return nil, false, "", newServiceError(500, "密码哈希生成失败")
	}
	if err := repository.DefaultUserRepository.UpdatePasswordWithPolicy(u.ID, string(hash), isRandomTemp); err != nil {
		return nil, false, "", newServiceError(500, "重置密码失败: "+err.Error())
	}
	sse.Default.DisconnectUser(u.ID)
	if DefaultAuditService != nil {
		DefaultAuditService.Log(callerID, "RESET_PASSWORD", "USER", u.UserNo, u.HospitalID, "SUCCESS", "MEDIUM", clientIP)
	}
	return u, isRandomTemp, newPwd, nil
}

func validateUserAffiliationAndUniqueness(role string, hospitalID, departmentID uint64, phone, idCard string, excludeID uint64) (int, string) {
	if role == "doctor" || role == "technician" {
		if hospitalID == 0 {
			return 400, "临床医生与医技角色必须绑定所属医疗机构"
		}
		hosp, hErr := repository.DefaultHospitalRepository.FindByID(hospitalID)
		if hErr != nil || hosp == nil {
			return 400, "所选医疗机构不存在"
		}
		if hosp.Status == 0 {
			return 400, "所选医疗机构已停用，禁止绑定或调整临床/医技账号"
		}
		if role == "technician" && departmentID == 0 {
			return 400, "医技角色必须绑定所属检验/影像科室"
		}
		if departmentID > 0 {
			deptMap, dErr := repository.DefaultHospitalRepository.FindDepartmentsByIDs([]uint64{departmentID})
			dept, ok := deptMap[departmentID]
			if dErr != nil || !ok || dept.HospitalID != hospitalID {
				return 400, "所选科室不存在或不属于当前所选医疗机构"
			}
		}
	}
	if idCard != "" {
		exists, err := repository.DefaultUserRepository.UserExistsByIDCard(idCard, excludeID)
		if err != nil {
			return 500, "校验身份证号唯一性失败，请稍后重试"
		}
		if exists {
			return 409, "该居民身份证号已被其他账号占用"
		}
	}
	if phone != "" {
		exists, err := repository.DefaultUserRepository.UserExistsByPhone(phone, excludeID)
		if err != nil {
			return 500, "校验联系电话唯一性失败，请稍后重试"
		}
		if exists {
			return 409, "该联系电话已被其他账号占用"
		}
	}
	return 0, ""
}

// CreateUserParams 创建用户入参
type CreateUserParams struct {
	Username     string
	Password     string
	UserNo       string
	RealName     string
	Role         string
	HospitalID   uint64
	DepartmentID uint64
	Title        string
	Phone        string
	IDCard       string
	Status       string
}

// CreateUser 管理员创建新用户并返回脱敏后的实体及可选临时密码。
func (s *SystemUserService) CreateUser(callerID uint64, clientIP string, p CreateUserParams) (*model.User, bool, string, error) {
	p.Username = strings.TrimSpace(p.Username)
	p.RealName = strings.TrimSpace(p.RealName)
	p.Phone = strings.TrimSpace(p.Phone)
	p.IDCard = strings.TrimSpace(p.IDCard)
	p.Title = strings.TrimSpace(p.Title)
	p.Role = strings.ToLower(strings.TrimSpace(p.Role))
	if p.Username == "" || p.RealName == "" {
		return nil, false, "", newServiceError(400, "参数错误，请填写有效的用户名与真实姓名")
	}
	if p.Role != "doctor" && p.Role != "technician" && p.Role != "patient" && p.Role != "supervisor" && p.Role != "admin" {
		return nil, false, "", newServiceError(400, "角色值无效，仅支持 doctor, technician, patient, supervisor, admin")
	}

	nameCnt, err := repository.DefaultUserRepository.CountByUsername(p.Username)
	if err != nil {
		return nil, false, "", newServiceError(500, "校验登录账号唯一性失败，请稍后重试")
	}
	noCnt, err := repository.DefaultUserRepository.CountByUserNo(p.Username)
	if err != nil {
		return nil, false, "", newServiceError(500, "校验业务编号唯一性失败，请稍后重试")
	}
	if nameCnt > 0 || noCnt > 0 {
		return nil, false, "", newServiceError(409, "该登录账号名已被占用或与现有业务编号冲突，请更换其他用户名")
	}
	trimmedUserNo := strings.TrimSpace(p.UserNo)
	if trimmedUserNo != "" {
		noDup, err := repository.DefaultUserRepository.CountByUserNo(trimmedUserNo)
		if err != nil {
			return nil, false, "", newServiceError(500, "校验业务编号唯一性失败，请稍后重试")
		}
		nameDup, err := repository.DefaultUserRepository.CountByUsername(trimmedUserNo)
		if err != nil {
			return nil, false, "", newServiceError(500, "校验登录账号唯一性失败，请稍后重试")
		}
		if noDup > 0 || nameDup > 0 {
			return nil, false, "", newServiceError(409, "该业务编号已被占用或与现有用户名冲突")
		}
		p.UserNo = trimmedUserNo
	}

	if p.Role == "patient" || p.Role == "supervisor" || p.Role == "admin" {
		p.HospitalID = 0
		p.DepartmentID = 0
		if p.Role == "patient" {
			p.Title = ""
		}
	}

	if statusCode, errMsg := validateUserAffiliationAndUniqueness(p.Role, p.HospitalID, p.DepartmentID, p.Phone, p.IDCard, 0); statusCode != 0 {
		return nil, false, "", newServiceError(statusCode, errMsg)
	}

	status := strings.ToUpper(strings.TrimSpace(p.Status))
	if status == "" {
		status = "NORMAL"
	} else if status != "NORMAL" && status != "RESTRICTED" && status != "DISABLED" {
		return nil, false, "", newServiceError(400, "状态值无效，仅支持 NORMAL, RESTRICTED, DISABLED")
	}
	if status == "RESTRICTED" && p.Role != "doctor" {
		return nil, false, "", newServiceError(400, "状态约束：仅临床执业医生 (doctor) 角色允许设置为 RESTRICTED 状态")
	}

	pwd := strings.TrimSpace(p.Password)
	isRandomTemp := false
	if pwd == "" {
		pwd = GenerateSecureRandomPassword(10)
		isRandomTemp = true
	} else if err := security.ValidatePasswordStrength(pwd); err != nil {
		return nil, false, "", newServiceError(400, "密码强度不足: "+err.Error())
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(pwd), bcrypt.DefaultCost)
	if err != nil {
		return nil, false, "", newServiceError(500, "密码哈希生成失败")
	}

	userNo := p.UserNo
	if userNo == "" {
		randBytes := make([]byte, 3)
		_, _ = rand.Read(randBytes)
		prefix := "USR"
		switch p.Role {
		case "doctor":
			prefix = "DOC"
		case "technician":
			prefix = "TECH"
		case "patient":
			prefix = "PAT"
		case "supervisor":
			prefix = "SUP"
		case "admin":
			prefix = "ADM"
		}
		userNo = fmt.Sprintf("%s_%s%s", prefix, time.Now().Format("200601"), hex.EncodeToString(randBytes))
	}

	u := model.User{
		UserNo:        userNo,
		Username:      p.Username,
		PasswordHash:  string(hash),
		RealName:      p.RealName,
		Role:          p.Role,
		HospitalID:    p.HospitalID,
		DepartmentID:  p.DepartmentID,
		Title:         p.Title,
		Phone:         p.Phone,
		IDCard:        p.IDCard,
		MustChangePwd: isRandomTemp,
		Status:        status,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
	if err := repository.DefaultUserRepository.Create(&u); err != nil {
		return nil, false, "", newServiceError(400, "创建用户失败: "+err.Error())
	}
	if DefaultAuditService != nil {
		DefaultAuditService.Log(callerID, "CREATE_USER", "USER", u.UserNo, u.HospitalID, "SUCCESS", "LOW", clientIP)
	}
	u.PasswordHash = ""
	u.MedicalKey = ""
	u.MedicalKeyHash = ""
	return &u, isRandomTemp, pwd, nil
}

// UpdateUserParams 编辑用户资料入参
type UpdateUserParams struct {
	RealName     *string
	HospitalID   *uint64
	DepartmentID *uint64
	Title        *string
	Phone        *string
	IDCard       *string
}

// UpdateUser 管理员编辑用户资料与机构/科室归属。
func (s *SystemUserService) UpdateUser(callerID uint64, clientIP, paramID string, p UpdateUserParams) (*model.User, error) {
	u, err := repository.DefaultUserRepository.FindUserByIDOrNoOrUsername(paramID)
	if err != nil || u == nil {
		return nil, newServiceError(404, "用户不存在")
	}
	if u.DeactivatedReason == DeactivatedReasonResigned {
		return nil, newServiceError(400, "安全拦截：已离职注销归档的账号禁止修改档案资料")
	}

	effectiveRealName := strings.TrimSpace(u.RealName)
	if p.RealName != nil {
		effectiveRealName = strings.TrimSpace(*p.RealName)
	}
	if effectiveRealName == "" {
		return nil, newServiceError(400, "真实姓名不能为空")
	}
	effectiveHospID := u.HospitalID
	if p.HospitalID != nil {
		effectiveHospID = *p.HospitalID
	}
	effectiveDeptID := u.DepartmentID
	if p.DepartmentID != nil {
		effectiveDeptID = *p.DepartmentID
	}
	effectiveTitle := strings.TrimSpace(u.Title)
	if p.Title != nil {
		effectiveTitle = strings.TrimSpace(*p.Title)
	}
	effectivePhone := strings.TrimSpace(u.Phone)
	if p.Phone != nil {
		effectivePhone = strings.TrimSpace(*p.Phone)
	}
	effectiveIDCard := strings.TrimSpace(u.IDCard)
	if p.IDCard != nil {
		effectiveIDCard = strings.TrimSpace(*p.IDCard)
	}

	if u.Role == "patient" || u.Role == "supervisor" || u.Role == "admin" {
		effectiveHospID = 0
		effectiveDeptID = 0
		if u.Role == "patient" {
			effectiveTitle = ""
		}
	}

	if statusCode, errMsg := validateUserAffiliationAndUniqueness(u.Role, effectiveHospID, effectiveDeptID, effectivePhone, effectiveIDCard, u.ID); statusCode != 0 {
		return nil, newServiceError(statusCode, errMsg)
	}

	affiliationChanged := effectiveHospID != u.HospitalID || effectiveDeptID != u.DepartmentID
	now := time.Now()
	var rotatedPwdChangedNs int64
	updates := map[string]interface{}{
		"real_name":     effectiveRealName,
		"hospital_id":   effectiveHospID,
		"department_id": effectiveDeptID,
		"title":         effectiveTitle,
		"phone":         effectivePhone,
		"id_card":       effectiveIDCard,
		"updated_at":    now,
	}
	if affiliationChanged {
		nowNs := now.UnixNano()
		if u.PasswordChangedAtNs >= nowNs {
			nowNs = u.PasswordChangedAtNs + 1
		}
		rotatedPwdChangedNs = nowNs
		updates["password_changed_at_ns"] = nowNs
	}
	if err := repository.DefaultUserRepository.UpdateUserFields(u.ID, updates); err != nil {
		return nil, newServiceError(500, "更新用户资料失败: "+err.Error())
	}
	if affiliationChanged {
		repository.CachePasswordChangedAtNs(u.ID, rotatedPwdChangedNs, 24*time.Hour)
		repository.InvalidateUserStatus(u.ID)
		sse.Default.DisconnectUser(u.ID)
	}

	u.RealName = effectiveRealName
	u.HospitalID = effectiveHospID
	u.DepartmentID = effectiveDeptID
	u.Title = effectiveTitle
	u.Phone = effectivePhone
	u.IDCard = effectiveIDCard
	u.UpdatedAt = now
	if u.HospitalID > 0 {
		if hosp, hErr := repository.DefaultHospitalRepository.FindByID(u.HospitalID); hErr == nil && hosp != nil {
			u.HospitalNo = hosp.HospitalNo
			u.HospitalName = hosp.Name
			st := hosp.Status
			u.HospitalStatus = &st
		}
	} else {
		u.HospitalNo = ""
		u.HospitalName = ""
		u.HospitalStatus = nil
	}
	if u.DepartmentID > 0 {
		if dept, dErr := repository.DefaultHospitalRepository.FindDepartmentByID(u.DepartmentID); dErr == nil && dept != nil {
			u.DepartmentName = dept.Name
		}
	} else {
		u.DepartmentName = ""
	}
	u.PasswordHash = ""
	u.MedicalKey = ""
	u.MedicalKeyHash = ""
	if DefaultAuditService != nil {
		DefaultAuditService.Log(callerID, "UPDATE_USER", "USER", u.UserNo, u.HospitalID, "SUCCESS", "LOW", clientIP)
	}
	return u, nil
}

// UnlockUser 管理员手动解除登录锁定。
func (s *SystemUserService) UnlockUser(callerID uint64, clientIP, paramID string) (*model.User, error) {
	u, err := repository.DefaultUserRepository.FindUserByIDOrNoOrUsername(paramID)
	if err != nil || u == nil {
		return nil, newServiceError(404, "用户不存在")
	}
	if u.DeactivatedReason == DeactivatedReasonResigned {
		return nil, newServiceError(400, "安全拦截：已离职注销归档的账号禁止解除锁定")
	}
	if err := repository.DefaultUserRepository.UpdateUserFields(u.ID, map[string]interface{}{
		"failed_login_count": 0,
		"locked_until":       nil,
		"updated_at":         time.Now(),
	}); err != nil {
		return nil, newServiceError(500, "解除登录锁定失败: "+err.Error())
	}
	if DefaultAuditService != nil {
		DefaultAuditService.Log(callerID, "UNLOCK_USER", "USER", u.UserNo, u.HospitalID, "SUCCESS", "LOW", clientIP)
	}
	return u, nil
}
