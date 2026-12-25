package controller

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func (ctrl *SystemController) ListHospitals(c *gin.Context) {
	list, err := repository.DefaultHospitalRepository.ListHospitals()
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "查询医疗机构列表失败，请稍后重试"})
		return
	}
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
	list, err := repository.DefaultHospitalRepository.ListDepartments(hospID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "查询科室列表失败，请稍后重试"})
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: list})
}

func (ctrl *SystemController) ListDoctors(c *gin.Context) {
	hospID, _ := strconv.ParseUint(c.Query("hospital_id"), 10, 64)
	doctors, err := repository.DefaultUserRepository.ListDoctors("", hospID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "查询医生目录失败，请稍后重试"})
		return
	}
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
	var status blockchain.BlockchainStatusDTO
	if blockchain.DefaultService != nil {
		status = blockchain.DefaultService.GetBlockchainStatus()
	} else {
		status = blockchain.BlockchainStatusDTO{
			Mode:      "offline",
			Connected: false,
			Message:   "区块链存证服务未初始化或暂不可用",
		}
	}
	if _, dbMaxBlock := repository.DefaultAuditRepository.GetBlockchainTxStats(); dbMaxBlock > status.LatestBlock {
		status.LatestBlock = dbMaxBlock
	}
	if service.DefaultMedicalService != nil {
		if ipfsSvc := service.DefaultMedicalService.GetIPFSService(); ipfsSvc != nil {
			ipfsMode, ipfsConn, ipfsMsg := ipfsSvc.Status()
			status.IPFSMode = ipfsMode
			status.IPFSConnected = &ipfsConn
			status.IPFSMessage = ipfsMsg
		}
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
