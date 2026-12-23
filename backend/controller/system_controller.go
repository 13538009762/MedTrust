package controller

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/security"
	"medtrust-backend/pkg/sse"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

type SystemController struct{}

var DefaultSystemController = &SystemController{}

func (ctrl *SystemController) ListUsers(c *gin.Context) {
	pageStr := strings.TrimSpace(c.Query("page"))
	pageSizeStr := strings.TrimSpace(c.Query("page_size"))
	hasPagination := pageStr != "" || pageSizeStr != ""

	var users []model.User
	var total int64
	var page, pageSize int
	var queryErr error

	if hasPagination {
		page, _ = strconv.Atoi(pageStr)
		if page < 1 {
			page = 1
		}
		pageSize, _ = strconv.Atoi(pageSizeStr)
		if pageSize <= 0 {
			pageSize = 50
		} else if pageSize > 200 {
			pageSize = 200
		}
		roleFilter := strings.TrimSpace(c.Query("role"))
		statusFilter := strings.TrimSpace(c.Query("status"))
		keyword := strings.TrimSpace(c.Query("keyword"))
		users, total, queryErr = repository.DefaultUserRepository.ListUsersPaged(page, pageSize, roleFilter, statusFilter, keyword)
	} else {
		users, queryErr = repository.DefaultUserRepository.ListAllUsers()
	}
	if queryErr != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "查询用户目录失败"})
		return
	}

	// 监管角色仅做治理视角，不应看到完整 PII 目录；仅系统管理员保留完整字段
	isAdmin := c.GetString("role") == "admin"

	// WP-13: 批量预加载机构与科室名称 (WHERE id IN，消除逐条 FindByID 的 N+1)
	hospIDs := make([]uint64, 0, len(users))
	deptIDs := make([]uint64, 0, len(users))
	for i := range users {
		users[i].HasMedicalKey = (users[i].MedicalKeyHash != "" || users[i].MedicalKey != "")
		users[i].PasswordHash = ""
		users[i].MedicalKey = ""
		users[i].MedicalKeyHash = ""
		// WP-08: 监管方视角脱敏身份证与手机号，防止治理通道沦为 PII 拖库入口
		if !isAdmin {
			users[i].IDCard = maskIDCard(users[i].IDCard)
			users[i].Phone = maskPhone(users[i].Phone)
		}
		if users[i].HospitalID > 0 {
			hospIDs = append(hospIDs, users[i].HospitalID)
		}
		if users[i].DepartmentID > 0 {
			deptIDs = append(deptIDs, users[i].DepartmentID)
		}
	}
	hospMap := loadHospitalsMapBatch(hospIDs)
	deptMap := loadDepartmentsMapBatch(deptIDs)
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

	if hasPagination {
		roleCounts, rcErr := repository.DefaultUserRepository.CountUsersByRole()
		if rcErr != nil {
			roleCounts = map[string]int64{"total": total}
		}
		c.JSON(http.StatusOK, model.Response{
			Code:    200,
			Message: "查询成功",
			Data: gin.H{
				"list":        users,
				"total":       total,
				"page":        page,
				"page_size":   pageSize,
				"role_counts": roleCounts,
			},
		})
		return
	}

	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: users})
}

type UpdateStatusReq struct {
	Status string `json:"status" binding:"required"` // NORMAL, RESTRICTED, DISABLED
}

func (ctrl *SystemController) UpdateUserStatus(c *gin.Context) {
	paramID := c.Param("id")
	var req UpdateStatusReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误: 缺少或无效的 status 字段"})
		return
	}

	status := strings.ToUpper(strings.TrimSpace(req.Status))
	if status != "NORMAL" && status != "RESTRICTED" && status != "DISABLED" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "状态值无效，仅支持 NORMAL, RESTRICTED, DISABLED"})
		return
	}

	u, err := repository.DefaultUserRepository.FindUserByIDOrNoOrUsername(paramID)
	if err != nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "用户不存在"})
		return
	}

	callerID := c.GetUint64("user_id")
	if u.ID == callerID && status != "NORMAL" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "安全拦截：管理员严禁限制或停用当前正在使用的自身账号"})
		return
	}
	if status == "RESTRICTED" && u.Role != "doctor" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "状态约束：仅临床执业医生 (doctor) 角色支持 RESTRICTED 跨院限制状态"})
		return
	}
	if u.Role == "admin" && u.Status == "NORMAL" && status != "NORMAL" {
		activeAdmins, cntErr := repository.DefaultUserRepository.CountActiveAdmins()
		if cntErr != nil {
			c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "校验活跃管理员数量失败"})
			return
		}
		if activeAdmins <= 1 {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "安全拦截：系统必须至少保留一名正常状态的管理员，禁止停用最后一名管理员"})
			return
		}
	}

	if u.DeactivatedReason == service.DeactivatedReasonResigned && status != "DISABLED" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "安全拦截：已办理离职注销归档的账号不可直接恢复启用，如重新入职请按新工号重新建档"})
		return
	}

	now := time.Now()
	statusUpdates := map[string]interface{}{
		"status":     status,
		"updated_at": now,
	}
	if status == "DISABLED" {
		if u.DeactivatedReason != service.DeactivatedReasonResigned {
			statusUpdates["deactivated_reason"] = service.DeactivatedReasonAdminDisabled
		}
		if u.DeactivatedAt == nil {
			statusUpdates["deactivated_at"] = &now
		}
	} else {
		statusUpdates["deactivated_reason"] = ""
		statusUpdates["deactivated_at"] = nil
		statusUpdates["deactivation_note"] = ""
	}

	if err := repository.DefaultUserRepository.UpdateUserFields(u.ID, statusUpdates); err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "更新账号状态失败: " + err.Error()})
		return
	}
	repository.InvalidateUserStatus(u.ID)
	u.Status = status
	if status == "DISABLED" {
		sse.Default.DisconnectUser(u.ID)
	} else {
		sse.Default.Publish(u.ID, sse.NotifyEvent{
			Type:    "user_status_changed",
			Title:   "账号状态已变更",
			Message: fmt.Sprintf("您的账号状态已由系统管理员更新为 %s", status),
			Payload: map[string]interface{}{"status": status},
		})
	}

	if service.DefaultAuditService != nil {
		service.DefaultAuditService.Log(c.GetUint64("user_id"), "UPDATE_USER_STATUS", "USER", u.UserNo, u.HospitalID, "SUCCESS", "LOW", c.ClientIP())
	}
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: fmt.Sprintf("用户 %s 账号状态已成功变更为 %s", u.Username, status),
		Data: gin.H{
			"id":       u.ID,
			"user_no":  u.UserNo,
			"username": u.Username,
			"status":   status,
		},
	})
}

type ResetPasswordReq struct {
	NewPassword string `json:"new_password"` // 若为空则系统自动生成安全随机密码
}

func (ctrl *SystemController) ResetUserPassword(c *gin.Context) {
	paramID := c.Param("id")
	var req ResetPasswordReq
	_ = c.ShouldBindJSON(&req)

	u, err := repository.DefaultUserRepository.FindUserByIDOrNoOrUsername(paramID)
	if err != nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "用户不存在"})
		return
	}

	if u.ID == c.GetUint64("user_id") {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "安全拦截：禁止通过重置接口重置当前登录自身密码，请前往个人中心自主修改"})
		return
	}
	if u.DeactivatedReason == service.DeactivatedReasonResigned {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "安全拦截：已离职注销归档的账号禁止重置密码"})
		return
	}

	newPwd := strings.TrimSpace(req.NewPassword)
	isRandomTemp := false
	if newPwd == "" {
		newPwd = service.GenerateSecureRandomPassword(10)
		isRandomTemp = true
	} else if err := security.ValidatePasswordStrength(newPwd); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "新密码强度不足: " + err.Error()})
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(newPwd), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "密码哈希生成失败"})
		return
	}

	if err := repository.DefaultUserRepository.UpdatePasswordWithPolicy(u.ID, string(hash), isRandomTemp); err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "重置密码失败: " + err.Error()})
		return
	}
	sse.Default.DisconnectUser(u.ID)

	if service.DefaultAuditService != nil {
		service.DefaultAuditService.Log(c.GetUint64("user_id"), "RESET_PASSWORD", "USER", u.UserNo, u.HospitalID, "SUCCESS", "MEDIUM", c.ClientIP())
	}

	respData := gin.H{
		"user_id":  u.ID,
		"username": u.Username,
	}
	if isRandomTemp {
		respData["temp_password"] = newPwd
		respData["notice"] = "已生成临时随机密码，请妥善保管并及时通知该用户在首次登录时修改"
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: fmt.Sprintf("用户 %s 的登录密码已成功重置", u.Username),
		Data:    respData,
	})
}

type CreateUserDTO struct {
	Username     string `json:"username" binding:"required"`
	Password     string `json:"password"`
	UserNo       string `json:"user_no"`
	RealName     string `json:"real_name" binding:"required"`
	Role         string `json:"role" binding:"required"`
	HospitalID   uint64 `json:"hospital_id"`
	DepartmentID uint64 `json:"department_id"`
	Title        string `json:"title"`
	Phone        string `json:"phone"`
	IDCard       string `json:"id_card"`
	Status       string `json:"status"`
}

// validateUserAffiliationAndUniqueness ADM-03: 统一校验临床/医技账号的机构启用态、科室归属及身份证/手机号查重
func validateUserAffiliationAndUniqueness(role string, hospitalID, departmentID uint64, phone, idCard string, excludeID uint64) (int, string) {
	if role == "doctor" || role == "technician" {
		if hospitalID == 0 {
			return http.StatusBadRequest, "临床医生与医技角色必须绑定所属医疗机构"
		}
		hosp, hErr := repository.DefaultHospitalRepository.FindByID(hospitalID)
		if hErr != nil || hosp == nil {
			return http.StatusBadRequest, "所选医疗机构不存在"
		}
		if hosp.Status == 0 {
			return http.StatusBadRequest, "所选医疗机构已停用，禁止绑定或调整临床/医技账号"
		}
		if role == "technician" && departmentID == 0 {
			return http.StatusBadRequest, "医技角色必须绑定所属检验/影像科室"
		}
		if departmentID > 0 {
			deptMap, dErr := repository.DefaultHospitalRepository.FindDepartmentsByIDs([]uint64{departmentID})
			dept, ok := deptMap[departmentID]
			if dErr != nil || !ok || dept.HospitalID != hospitalID {
				return http.StatusBadRequest, "所选科室不存在或不属于当前所选医疗机构"
			}
		}
	}
	if idCard != "" && repository.DefaultUserRepository.UserExistsByIDCard(idCard, excludeID) {
		return http.StatusConflict, "该居民身份证号已被其他账号占用"
	}
	if phone != "" && repository.DefaultUserRepository.UserExistsByPhone(phone, excludeID) {
		return http.StatusConflict, "该联系电话已被其他账号占用"
	}
	return 0, ""
}

func (ctrl *SystemController) CreateUser(c *gin.Context) {
	var dto CreateUserDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误，请填写用户名、姓名和角色"})
		return
	}

	dto.Username = strings.TrimSpace(dto.Username)
	dto.RealName = strings.TrimSpace(dto.RealName)
	dto.Phone = strings.TrimSpace(dto.Phone)
	dto.IDCard = strings.TrimSpace(dto.IDCard)
	dto.Title = strings.TrimSpace(dto.Title)
	dto.Role = strings.ToLower(strings.TrimSpace(dto.Role))
	if dto.Username == "" || dto.RealName == "" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误，请填写有效的用户名与真实姓名"})
		return
	}
	if dto.Role != "doctor" && dto.Role != "technician" && dto.Role != "patient" && dto.Role != "supervisor" && dto.Role != "admin" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "角色值无效，仅支持 doctor, technician, patient, supervisor, admin"})
		return
	}

	if repository.DefaultUserRepository.CountByUsername(dto.Username) > 0 || repository.DefaultUserRepository.CountByUserNo(dto.Username) > 0 {
		c.JSON(http.StatusConflict, model.Response{Code: 409, Message: "该登录账号名已被占用或与现有业务编号冲突，请更换其他用户名"})
		return
	}
	trimmedUserNo := strings.TrimSpace(dto.UserNo)
	if trimmedUserNo != "" {
		if repository.DefaultUserRepository.CountByUserNo(trimmedUserNo) > 0 || repository.DefaultUserRepository.CountByUsername(trimmedUserNo) > 0 {
			c.JSON(http.StatusConflict, model.Response{Code: 409, Message: "该业务编号已被占用或与现有用户名冲突"})
			return
		}
		dto.UserNo = trimmedUserNo
	}

	// ADM-02: 非临床角色强制清零所属机构与科室，患者清空临床职称默认值
	if dto.Role == "patient" || dto.Role == "supervisor" || dto.Role == "admin" {
		dto.HospitalID = 0
		dto.DepartmentID = 0
		if dto.Role == "patient" {
			dto.Title = ""
		}
	}

	// ADM-03: 医生与医技统一执行机构启用/科室归属及身份证/手机号查重校验
	if statusCode, errMsg := validateUserAffiliationAndUniqueness(dto.Role, dto.HospitalID, dto.DepartmentID, dto.Phone, dto.IDCard, 0); statusCode != 0 {
		c.JSON(statusCode, model.Response{Code: statusCode, Message: errMsg})
		return
	}

	status := strings.ToUpper(strings.TrimSpace(dto.Status))
	if status == "" {
		status = "NORMAL"
	} else if status != "NORMAL" && status != "RESTRICTED" && status != "DISABLED" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "状态值无效，仅支持 NORMAL, RESTRICTED, DISABLED"})
		return
	}
	if status == "RESTRICTED" && dto.Role != "doctor" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "状态约束：仅临床执业医生 (doctor) 角色允许设置为 RESTRICTED 状态"})
		return
	}

	pwd := strings.TrimSpace(dto.Password)
	isRandomTemp := false
	if pwd == "" {
		pwd = service.GenerateSecureRandomPassword(10)
		isRandomTemp = true
	} else {
		if err := security.ValidatePasswordStrength(pwd); err != nil {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "密码强度不足: " + err.Error()})
			return
		}
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(pwd), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "密码哈希生成失败"})
		return
	}

	userNo := dto.UserNo
	if userNo == "" {
		randBytes := make([]byte, 3)
		_, _ = rand.Read(randBytes)
		prefix := "USR"
		if dto.Role == "doctor" {
			prefix = "DOC"
		} else if dto.Role == "technician" {
			prefix = "TECH"
		} else if dto.Role == "patient" {
			prefix = "PAT"
		} else if dto.Role == "supervisor" {
			prefix = "SUP"
		} else if dto.Role == "admin" {
			prefix = "ADM"
		}
		userNo = fmt.Sprintf("%s_%s%s", prefix, time.Now().Format("200601"), hex.EncodeToString(randBytes))
	}

	u := model.User{
		UserNo:        userNo,
		Username:      dto.Username,
		PasswordHash:  string(hash),
		RealName:      dto.RealName,
		Role:          dto.Role,
		HospitalID:    dto.HospitalID,
		DepartmentID:  dto.DepartmentID,
		Title:         dto.Title,
		Phone:         dto.Phone,
		IDCard:        dto.IDCard,
		MustChangePwd: isRandomTemp,
		Status:        status,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}

	if err := repository.DefaultUserRepository.Create(&u); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "创建用户失败: " + err.Error()})
		return
	}

	if service.DefaultAuditService != nil {
		service.DefaultAuditService.Log(c.GetUint64("user_id"), "CREATE_USER", "USER", u.UserNo, u.HospitalID, "SUCCESS", "LOW", c.ClientIP())
	}

	u.PasswordHash = ""
	u.MedicalKey = ""
	u.MedicalKeyHash = ""

	respData := gin.H{
		"user": u,
	}
	if isRandomTemp {
		respData["temp_password"] = pwd
		respData["notice"] = "已为新用户生成高强度临时随机初始密码，用户首次登录时必须修改密码"
	}
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "用户创建成功",
		Data:    respData,
	})
}

type UpdateUserDTO struct {
	RealName     *string `json:"real_name"`
	HospitalID   *uint64 `json:"hospital_id"`
	DepartmentID *uint64 `json:"department_id"`
	Title        *string `json:"title"`
	Phone        *string `json:"phone"`
	IDCard       *string `json:"id_card"`
}

// UpdateUser ADM-03: 管理员编辑用户资料与机构/科室归属（按角色校验启用医院、科室归属及身份/手机去重）
func (ctrl *SystemController) UpdateUser(c *gin.Context) {
	paramID := c.Param("id")
	u, err := repository.DefaultUserRepository.FindUserByIDOrNoOrUsername(paramID)
	if err != nil || u == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "用户不存在"})
		return
	}
	if u.DeactivatedReason == service.DeactivatedReasonResigned {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "安全拦截：已离职注销归档的账号禁止修改档案资料"})
		return
	}

	var dto UpdateUserDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数格式错误: " + err.Error()})
		return
	}

	effectiveRealName := strings.TrimSpace(u.RealName)
	if dto.RealName != nil {
		effectiveRealName = strings.TrimSpace(*dto.RealName)
	}
	if effectiveRealName == "" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "真实姓名不能为空"})
		return
	}

	effectiveHospID := u.HospitalID
	if dto.HospitalID != nil {
		effectiveHospID = *dto.HospitalID
	}
	effectiveDeptID := u.DepartmentID
	if dto.DepartmentID != nil {
		effectiveDeptID = *dto.DepartmentID
	}
	effectiveTitle := strings.TrimSpace(u.Title)
	if dto.Title != nil {
		effectiveTitle = strings.TrimSpace(*dto.Title)
	}
	effectivePhone := strings.TrimSpace(u.Phone)
	if dto.Phone != nil {
		effectivePhone = strings.TrimSpace(*dto.Phone)
	}
	effectiveIDCard := strings.TrimSpace(u.IDCard)
	if dto.IDCard != nil {
		effectiveIDCard = strings.TrimSpace(*dto.IDCard)
	}

	if u.Role == "patient" || u.Role == "supervisor" || u.Role == "admin" {
		effectiveHospID = 0
		effectiveDeptID = 0
		if u.Role == "patient" {
			effectiveTitle = ""
		}
	}

	if statusCode, errMsg := validateUserAffiliationAndUniqueness(u.Role, effectiveHospID, effectiveDeptID, effectivePhone, effectiveIDCard, u.ID); statusCode != 0 {
		c.JSON(statusCode, model.Response{Code: statusCode, Message: errMsg})
		return
	}

	now := time.Now()
	updates := map[string]interface{}{
		"real_name":     effectiveRealName,
		"hospital_id":   effectiveHospID,
		"department_id": effectiveDeptID,
		"title":         effectiveTitle,
		"phone":         effectivePhone,
		"id_card":       effectiveIDCard,
		"updated_at":    now,
	}
	if err := repository.DefaultUserRepository.UpdateUserFields(u.ID, updates); err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "更新用户资料失败: " + err.Error()})
		return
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

	if service.DefaultAuditService != nil {
		service.DefaultAuditService.Log(c.GetUint64("user_id"), "UPDATE_USER", "USER", u.UserNo, u.HospitalID, "SUCCESS", "LOW", c.ClientIP())
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "用户资料更新成功",
		Data:    u,
	})
}

// UnlockUser ADM-03: 管理员手动解除因连续输错密码而锁定的账号
func (ctrl *SystemController) UnlockUser(c *gin.Context) {
	paramID := c.Param("id")
	u, err := repository.DefaultUserRepository.FindUserByIDOrNoOrUsername(paramID)
	if err != nil || u == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "用户不存在"})
		return
	}
	if u.DeactivatedReason == service.DeactivatedReasonResigned {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "安全拦截：已离职注销归档的账号禁止解除锁定"})
		return
	}

	if err := repository.DefaultUserRepository.UpdateUserFields(u.ID, map[string]interface{}{
		"failed_login_count": 0,
		"locked_until":       nil,
		"updated_at":         time.Now(),
	}); err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "解除登录锁定失败: " + err.Error()})
		return
	}

	if service.DefaultAuditService != nil {
		service.DefaultAuditService.Log(c.GetUint64("user_id"), "UNLOCK_USER", "USER", u.UserNo, u.HospitalID, "SUCCESS", "LOW", c.ClientIP())
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: fmt.Sprintf("已解除用户 %s 的登录锁定", u.Username),
		Data: gin.H{
			"id":           u.ID,
			"user_no":      u.UserNo,
			"username":     u.Username,
			"locked_until": nil,
		},
	})
}

func (ctrl *SystemController) ListHospitals(c *gin.Context) {
	list, _ := repository.DefaultHospitalRepository.ListHospitals()
	if c.GetString("role") == "patient" {
		filtered := make([]model.Hospital, 0, len(list))
		for _, h := range list {
			if h.Status == 1 {
				filtered = append(filtered, h)
			}
		}
		list = filtered
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: list})
}

func (ctrl *SystemController) ListDepartments(c *gin.Context) {
	hospID, _ := strconv.ParseUint(c.Query("hospital_id"), 10, 64)
	list, _ := repository.DefaultHospitalRepository.ListDepartments(hospID)
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: list})
}

func (ctrl *SystemController) ListDoctors(c *gin.Context) {
	hospID, _ := strconv.ParseUint(c.Query("hospital_id"), 10, 64)
	doctors, _ := repository.DefaultUserRepository.ListDoctors("", hospID)
	isPatientCaller := c.GetString("role") == "patient"

	// WP-13: 批量预加载机构与科室名称 (WHERE id IN，消除逐条 FindByID 的 N+1)
	hospIDs := make([]uint64, 0, len(doctors))
	deptIDs := make([]uint64, 0, len(doctors))
	for i := range doctors {
		// WP-08: 医生目录属公开可枚举资源，身份证/手机号一律脱敏，防止任意登录用户拖库
		doctors[i].IDCard = maskIDCard(doctors[i].IDCard)
		doctors[i].Phone = maskPhone(doctors[i].Phone)
		doctors[i].PasswordHash = ""
		doctors[i].MedicalKey = ""
		doctors[i].MedicalKeyHash = ""
		if doctors[i].HospitalID > 0 {
			hospIDs = append(hospIDs, doctors[i].HospitalID)
		}
		if doctors[i].DepartmentID > 0 {
			deptIDs = append(deptIDs, doctors[i].DepartmentID)
		}
	}
	hospMap := loadHospitalsMapBatch(hospIDs)
	deptMap := loadDepartmentsMapBatch(deptIDs)
	filtered := make([]model.User, 0, len(doctors))
	for i := range doctors {
		h, hasHosp := hospMap[doctors[i].HospitalID]
		if hasHosp {
			doctors[i].HospitalName = h.Name
		}
		if d, ok := deptMap[doctors[i].DepartmentID]; ok {
			doctors[i].DepartmentName = d.Name
		}
		// PAT-06: 患者视角仅返回状态 NORMAL 且所属医院启用的医生；监管员仍保留 RESTRICTED 供复权操作
		if isPatientCaller {
			if doctors[i].Status != "NORMAL" {
				continue
			}
			if doctors[i].HospitalID > 0 && hasHosp && h.Status == 0 {
				continue
			}
		}
		filtered = append(filtered, doctors[i])
	}

	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: filtered})
}

func (ctrl *SystemController) GetBlockchainStatus(c *gin.Context) {
	status := blockchain.DefaultService.GetBlockchainStatus()
	if _, dbMaxBlock := repository.DefaultAuditRepository.GetBlockchainTxStats(); dbMaxBlock > status.LatestBlock {
		status.LatestBlock = dbMaxBlock
	}
	c.JSON(http.StatusOK, model.Response{
		Code:    http.StatusOK,
		Message: "success",
		Data:    status,
	})
}

type CreateHospitalDTO struct {
	HospitalNo string `json:"hospital_no" binding:"required"`
	Name       string `json:"name" binding:"required"`
	Level      string `json:"level"`
	Address    string `json:"address"`
}

type UpdateHospitalDTO struct {
	Name    string `json:"name" binding:"required"`
	Level   string `json:"level"`
	Address string `json:"address"`
}

type UpdateHospitalStatusDTO struct {
	Status *int8 `json:"status" binding:"required"`
}

type CreateDepartmentDTO struct {
	DeptNo      string `json:"dept_no" binding:"required"`
	HospitalID  uint64 `json:"hospital_id" binding:"required"`
	Name        string `json:"name" binding:"required"`
	Description string `json:"description"`
}

type UpdateDepartmentDTO struct {
	Name        string `json:"name" binding:"required"`
	Description string `json:"description"`
}

func (ctrl *SystemController) CreateHospital(c *gin.Context) {
	var req CreateHospitalDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误: 机构代码和机构名称为必填项"})
		return
	}

	hospitalNo := strings.TrimSpace(req.HospitalNo)
	name := strings.TrimSpace(req.Name)
	if hospitalNo == "" || name == "" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "机构代码与机构名称不能为空"})
		return
	}

	if _, err := repository.DefaultHospitalRepository.FindByHospitalNo(hospitalNo); err == nil {
		c.JSON(http.StatusConflict, model.Response{Code: 409, Message: "机构代码已存在，请勿重复添加"})
		return
	}

	level := strings.TrimSpace(req.Level)
	if level == "" {
		level = "三甲"
	}

	h := model.Hospital{
		HospitalNo: hospitalNo,
		Name:       name,
		Level:      level,
		Address:    strings.TrimSpace(req.Address),
		Status:     1,
		CreatedAt:  time.Now(),
	}

	if err := repository.DefaultHospitalRepository.CreateHospital(&h); err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "创建医疗机构失败: " + err.Error()})
		return
	}

	if service.DefaultAuditService != nil {
		service.DefaultAuditService.Log(c.GetUint64("user_id"), "CREATE_HOSPITAL", "HOSPITAL", h.HospitalNo, h.ID, "SUCCESS", "LOW", c.ClientIP())
	}

	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "医疗机构接入成功", Data: h})
}

func (ctrl *SystemController) UpdateHospital(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的机构ID"})
		return
	}

	var req UpdateHospitalDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误: 机构名称为必填项"})
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "机构名称不能为空"})
		return
	}

	h, err := repository.DefaultHospitalRepository.FindByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "医疗机构不存在"})
		return
	}

	updates := map[string]interface{}{
		"name": name,
	}
	if req.Level != "" {
		updates["level"] = strings.TrimSpace(req.Level)
	}
	if req.Address != "" {
		updates["address"] = strings.TrimSpace(req.Address)
	}

	updatedH, err := repository.DefaultHospitalRepository.UpdateHospital(id, updates)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "更新医疗机构失败: " + err.Error()})
		return
	}
	h = updatedH

	if service.DefaultAuditService != nil {
		service.DefaultAuditService.Log(c.GetUint64("user_id"), "UPDATE_HOSPITAL", "HOSPITAL", h.HospitalNo, h.ID, "SUCCESS", "LOW", c.ClientIP())
	}

	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "机构信息更新成功", Data: h})
}

func (ctrl *SystemController) UpdateHospitalStatus(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的机构ID"})
		return
	}

	var req UpdateHospitalStatusDTO
	if err := c.ShouldBindJSON(&req); err != nil || req.Status == nil || (*req.Status != 0 && *req.Status != 1) {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误: 状态值仅支持 0(停用) 或 1(正常)"})
		return
	}

	h, err := repository.DefaultHospitalRepository.FindByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "医疗机构不存在"})
		return
	}

	newStatus := *req.Status
	if err := repository.DefaultHospitalRepository.UpdateHospitalStatus(h.ID, newStatus); err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "更新机构状态失败: " + err.Error()})
		return
	}

	if service.DefaultAuditService != nil {
		service.DefaultAuditService.Log(c.GetUint64("user_id"), "UPDATE_HOSPITAL_STATUS", "HOSPITAL", h.HospitalNo, h.ID, "SUCCESS", "LOW", c.ClientIP())
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: fmt.Sprintf("机构状态已成功更新为 %d", newStatus),
		Data: gin.H{
			"id":          h.ID,
			"hospital_no": h.HospitalNo,
			"status":      newStatus,
		},
	})
}

func (ctrl *SystemController) CreateDepartment(c *gin.Context) {
	var req CreateDepartmentDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误: 科室代码、所属机构及科室名称为必填项"})
		return
	}

	deptNo := strings.TrimSpace(req.DeptNo)
	name := strings.TrimSpace(req.Name)
	if deptNo == "" || name == "" || req.HospitalID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "科室代码、所属机构与科室名称均不能为空"})
		return
	}

	if _, err := repository.DefaultHospitalRepository.FindByID(req.HospitalID); err != nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "指定的所属医疗机构不存在"})
		return
	}

	if _, err := repository.DefaultHospitalRepository.FindDepartmentByHospAndNo(req.HospitalID, deptNo); err == nil {
		c.JSON(http.StatusConflict, model.Response{Code: 409, Message: "该机构下已存在相同科室代码，请勿重复创建"})
		return
	}
	if _, err := repository.DefaultHospitalRepository.FindDepartmentByHospAndName(req.HospitalID, name, 0); err == nil {
		c.JSON(http.StatusConflict, model.Response{Code: 409, Message: "该机构下已存在同名科室，请勿重复创建"})
		return
	}

	dept := model.Department{
		DeptNo:      deptNo,
		HospitalID:  req.HospitalID,
		Name:        name,
		Description: strings.TrimSpace(req.Description),
		CreatedAt:   time.Now(),
	}

	if err := repository.DefaultHospitalRepository.CreateDepartment(&dept); err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "创建科室失败: " + err.Error()})
		return
	}

	if service.DefaultAuditService != nil {
		service.DefaultAuditService.Log(c.GetUint64("user_id"), "CREATE_DEPARTMENT", "DEPARTMENT", dept.DeptNo, dept.HospitalID, "SUCCESS", "LOW", c.ClientIP())
	}

	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "科室创建成功", Data: dept})
}

func (ctrl *SystemController) UpdateDepartment(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的科室ID"})
		return
	}

	var req UpdateDepartmentDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误: 科室名称为必填项"})
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "科室名称不能为空"})
		return
	}

	dept, err := repository.DefaultHospitalRepository.FindDepartmentByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "科室不存在"})
		return
	}
	if _, dupErr := repository.DefaultHospitalRepository.FindDepartmentByHospAndName(dept.HospitalID, name, dept.ID); dupErr == nil {
		c.JSON(http.StatusConflict, model.Response{Code: 409, Message: "该机构下已存在同名科室，请更换科室名称"})
		return
	}

	updates := map[string]interface{}{
		"name":        name,
		"description": strings.TrimSpace(req.Description),
	}

	updatedDept, err := repository.DefaultHospitalRepository.UpdateDepartment(id, updates)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "更新科室失败: " + err.Error()})
		return
	}
	dept = updatedDept

	if service.DefaultAuditService != nil {
		service.DefaultAuditService.Log(c.GetUint64("user_id"), "UPDATE_DEPARTMENT", "DEPARTMENT", dept.DeptNo, dept.HospitalID, "SUCCESS", "LOW", c.ClientIP())
	}

	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "科室信息更新成功", Data: dept})
}

func (ctrl *SystemController) DeleteDepartment(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的科室ID"})
		return
	}

	dept, err := repository.DefaultHospitalRepository.FindDepartmentByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "科室不存在"})
		return
	}

	// 级联防灾校验 1: 检查是否存在关联医生/医护人员 (Fail-Closed)
	userCount, cntUserErr := repository.DefaultHospitalRepository.CountUsersByDepartment(dept.ID)
	if cntUserErr != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "核验科室关联人员失败，已拒绝删除"})
		return
	}
	if userCount > 0 {
		c.JSON(http.StatusConflict, model.Response{
			Code:    409,
			Message: fmt.Sprintf("该科室下尚有关联的 %d 位医生/医护人员，禁止删除", userCount),
		})
		return
	}

	// 级联防灾校验 2: 检查是否存在历史开立病历 (Fail-Closed)
	recordCount, cntRecErr := repository.DefaultHospitalRepository.CountRecordsByDepartment(dept.ID)
	if cntRecErr != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "核验科室关联历史病历失败，已拒绝删除"})
		return
	}
	if recordCount > 0 {
		c.JSON(http.StatusConflict, model.Response{
			Code:    409,
			Message: fmt.Sprintf("该科室已产生 %d 份历史诊疗病历档案，禁止直接删除", recordCount),
		})
		return
	}

	if err := repository.DefaultHospitalRepository.DeleteDepartment(dept.ID); err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "删除科室失败: " + err.Error()})
		return
	}

	if service.DefaultAuditService != nil {
		service.DefaultAuditService.Log(c.GetUint64("user_id"), "DELETE_DEPARTMENT", "DEPARTMENT", dept.DeptNo, dept.HospitalID, "SUCCESS", "LOW", c.ClientIP())
	}

	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "科室删除成功"})
}
