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
			users[i].HospitalName = h.Name
		}
		if d, ok := deptMap[users[i].DepartmentID]; ok {
			users[i].DepartmentName = d.Name
		}
	}

	if hasPagination {
		c.JSON(http.StatusOK, model.Response{
			Code:    200,
			Message: "查询成功",
			Data: gin.H{
				"list":      users,
				"total":     total,
				"page":      page,
				"page_size": pageSize,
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

	if u.ID == c.GetUint64("user_id") && status == "DISABLED" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "安全拦截：管理员严禁停用当前正在使用的自身账号"})
		return
	}

	u.Status = status
	_ = repository.DefaultUserRepository.UpdateStatus(u.ID, status)
	if status == "DISABLED" {
		sse.Default.DisconnectUser(u.ID)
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

func (ctrl *SystemController) CreateUser(c *gin.Context) {
	var dto CreateUserDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误，请填写用户名、姓名和角色"})
		return
	}

	dto.Role = strings.ToLower(strings.TrimSpace(dto.Role))
	if dto.Role != "doctor" && dto.Role != "patient" && dto.Role != "supervisor" && dto.Role != "admin" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "角色值无效，仅支持 doctor, patient, supervisor, admin"})
		return
	}

	status := strings.ToUpper(strings.TrimSpace(dto.Status))
	if status == "" {
		status = "NORMAL"
	} else if status != "NORMAL" && status != "RESTRICTED" && status != "DISABLED" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "状态值无效，仅支持 NORMAL, RESTRICTED, DISABLED"})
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

func (ctrl *SystemController) ListHospitals(c *gin.Context) {
	list, _ := repository.DefaultHospitalRepository.ListHospitals()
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
	for i := range doctors {
		if h, ok := hospMap[doctors[i].HospitalID]; ok {
			doctors[i].HospitalName = h.Name
		}
		if d, ok := deptMap[doctors[i].DepartmentID]; ok {
			doctors[i].DepartmentName = d.Name
		}
	}

	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: doctors})
}

func (ctrl *SystemController) GetBlockchainStatus(c *gin.Context) {
	status := blockchain.DefaultService.GetBlockchainStatus()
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

	// 级联防灾校验 1: 检查是否存在关联医生/医护人员
	userCount, _ := repository.DefaultHospitalRepository.CountUsersByDepartment(dept.ID)
	if userCount > 0 {
		c.JSON(http.StatusConflict, model.Response{
			Code:    409,
			Message: fmt.Sprintf("该科室下尚有关联的 %d 位医生/医护人员，禁止删除", userCount),
		})
		return
	}

	// 级联防灾校验 2: 检查是否存在历史开立病历
	recordCount, _ := repository.DefaultHospitalRepository.CountRecordsByDepartment(dept.ID)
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
