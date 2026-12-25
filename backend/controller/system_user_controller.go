package controller

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"medtrust-backend/model"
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

	roleFilter := strings.TrimSpace(c.Query("role"))
	statusFilter := strings.TrimSpace(c.Query("status"))
	keyword := strings.TrimSpace(c.Query("keyword"))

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
		users, total, queryErr = repository.DefaultUserRepository.ListUsersPaged(page, pageSize, roleFilter, statusFilter, keyword)
	} else {
		users, queryErr = repository.DefaultUserRepository.ListUsersFiltered(roleFilter, statusFilter, keyword)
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

	targetUser, err := repository.DefaultUserRepository.FindUserByIDOrNoOrUsername(paramID)
	if err != nil || targetUser == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "用户不存在"})
		return
	}

	callerID := c.GetUint64("user_id")
	if targetUser.ID == callerID && status != "NORMAL" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "安全拦截：管理员严禁限制或停用当前正在使用的自身账号"})
		return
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
		// 固定按 id ASC 锁定全部活跃管理员行，防止两位管理员并发互禁把系统管理员归零且彻底避免交叉死锁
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
		if u.DeactivatedReason == service.DeactivatedReasonResigned && status != "DISABLED" {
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
			if u.DeactivatedReason != service.DeactivatedReasonResigned {
				statusUpdates["deactivated_reason"] = service.DeactivatedReasonAdminDisabled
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
			Where("id = ? AND (deactivated_reason != ? OR deactivated_reason IS NULL)", u.ID, service.DeactivatedReasonResigned).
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
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: brErr.msg})
			return
		}
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "更新账号状态失败: " + txErr.Error()})
		return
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
	if c.Request.Body != nil && c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "请求体 JSON 格式错误: " + err.Error()})
			return
		}
	}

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
	if idCard != "" {
		exists, err := repository.DefaultUserRepository.UserExistsByIDCard(idCard, excludeID)
		if err != nil {
			return http.StatusInternalServerError, "校验身份证号唯一性失败，请稍后重试"
		}
		if exists {
			return http.StatusConflict, "该居民身份证号已被其他账号占用"
		}
	}
	if phone != "" {
		exists, err := repository.DefaultUserRepository.UserExistsByPhone(phone, excludeID)
		if err != nil {
			return http.StatusInternalServerError, "校验联系电话唯一性失败，请稍后重试"
		}
		if exists {
			return http.StatusConflict, "该联系电话已被其他账号占用"
		}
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

	nameCnt, err := repository.DefaultUserRepository.CountByUsername(dto.Username)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "校验登录账号唯一性失败，请稍后重试"})
		return
	}
	noCnt, err := repository.DefaultUserRepository.CountByUserNo(dto.Username)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "校验业务编号唯一性失败，请稍后重试"})
		return
	}
	if nameCnt > 0 || noCnt > 0 {
		c.JSON(http.StatusConflict, model.Response{Code: 409, Message: "该登录账号名已被占用或与现有业务编号冲突，请更换其他用户名"})
		return
	}
	trimmedUserNo := strings.TrimSpace(dto.UserNo)
	if trimmedUserNo != "" {
		noDup, err := repository.DefaultUserRepository.CountByUserNo(trimmedUserNo)
		if err != nil {
			c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "校验业务编号唯一性失败，请稍后重试"})
			return
		}
		nameDup, err := repository.DefaultUserRepository.CountByUsername(trimmedUserNo)
		if err != nil {
			c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "校验登录账号唯一性失败，请稍后重试"})
			return
		}
		if noDup > 0 || nameDup > 0 {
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
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "更新用户资料失败: " + err.Error()})
		return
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
