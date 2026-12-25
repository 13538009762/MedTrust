package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"medtrust-backend/middleware"
	"medtrust-backend/model"
	"medtrust-backend/service"
)

// ListPatients 供医生选择患者或通过姓名/手机号/身份证号检索患者
func (ctrl *MedicalController) ListPatients(c *gin.Context) {
	keyword := c.Query("keyword")
	userID := c.GetUint64("user_id")
	role := c.GetString("role")
	if role == "doctor" && service.IsCallerHospitalDisabled(userID, c.GetUint64("hospital_id")) {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "所属医疗机构已停用，暂停临床病历与患者目录调阅"})
		return
	}
	patients, err := service.DefaultMedicalService.ListPatientsForCaller(keyword, userID, role)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: err.Error()})
		return
	}
	for i := range patients {
		patients[i].Phone = maskPhone(patients[i].Phone)
		patients[i].IDCard = maskIDCard(patients[i].IDCard)
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: patients})
}

// GetPatientEmergencyProfile 获取单个患者急救健康档案与最新编辑人信息
func (ctrl *MedicalController) GetPatientEmergencyProfile(c *gin.Context) {
	patientID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || patientID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的患者 ID"})
		return
	}
	userID := c.GetUint64("user_id")
	role := c.GetString("role")
	if role == "doctor" && service.IsCallerHospitalDisabled(userID, c.GetUint64("hospital_id")) {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "所属医疗机构已停用，暂停临床病历与患者目录调阅"})
		return
	}
	patient, svcErr := service.DefaultMedicalService.GetEnrichedPatientForCaller(patientID, userID, role)
	if svcErr != nil {
		if service.IsEmergencyProfilePermissionError(svcErr) {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: svcErr.Error()})
			return
		}
		if errors.Is(svcErr, service.ErrEmergencyProfileNotFound) {
			c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: svcErr.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: svcErr.Error()})
		return
	}
	if role == "doctor" {
		patient.Phone = maskPhone(patient.Phone)
		patient.IDCard = maskIDCard(patient.IDCard)
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "获取成功", Data: patient})
}

// UpdatePatientEmergencyProfile 医生端核验/补充更新患者急救健康档案（保留最新编辑人身份）
func (ctrl *MedicalController) UpdatePatientEmergencyProfile(c *gin.Context) {
	patientID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || patientID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的患者 ID"})
		return
	}
	userID := c.GetUint64("user_id")
	role := c.GetString("role")
	if role == "doctor" && service.IsCallerHospitalDisabled(userID, c.GetUint64("hospital_id")) {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "所属医疗机构已停用，暂停修改患者急救档案"})
		return
	}
	var req model.UpdateEmergencyProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数格式错误"})
		return
	}
	patient, svcErr := service.DefaultMedicalService.UpsertPatientEmergencyProfile(
		patientID, req, userID, role, c.ClientIP(), c.Request.UserAgent(),
	)
	if svcErr != nil {
		if service.IsEmergencyProfilePermissionError(svcErr) {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: svcErr.Error()})
			return
		}
		if errors.Is(svcErr, service.ErrEmergencyProfileNotFound) {
			c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: svcErr.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: svcErr.Error()})
		return
	}
	if role == "doctor" {
		patient.Phone = maskPhone(patient.Phone)
		patient.IDCard = maskIDCard(patient.IDCard)
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "急救健康档案已保存并记录最新编辑人身份", Data: patient})
}

// GetPatientInfectionRisks 查询患者高危传染病及医护安全威胁分析
func (ctrl *MedicalController) GetPatientInfectionRisks(c *gin.Context) {
	patientID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || patientID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的患者ID"})
		return
	}

	currentUserID := c.GetUint64("user_id")
	role := c.GetString("role")
	var caller *model.User
	if currentUserID > 0 {
		u, uErr := service.ResolveLiveCaller(currentUserID)
		if uErr != nil || u == nil {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "账号已被停用或不存在，禁止访问"})
			return
		}
		caller = u
		role = u.Role
		if service.IsTechAccount(*u) {
			role = "technician"
		}
	}

	if role == "admin" || role == "supervisor" {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "治理/管理权限与临床病原学数据分离，禁止访问患者高危传染病临床明细"})
		return
	}
	if role == "patient" && currentUserID != patientID {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限拦截：禁止查看其他患者的高危传染病信息"})
		return
	}
	if role != "doctor" && role != "patient" {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限不足，禁止访问"})
		return
	}
	if role == "doctor" {
		var hID uint64
		if caller != nil {
			hID = caller.HospitalID
		}
		if service.IsCallerHospitalDisabled(currentUserID, hID) {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "所属医疗机构已停用，暂停传染病风险预检与调阅"})
			return
		}
		authSet, authErr := service.DefaultMedicalService.GetAuthorizedRecordIDsForDoctor(patientID, currentUserID)
		if authErr != nil {
			c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "核验病历授权范围失败，请稍后重试"})
			return
		}
		if len(authSet) == 0 {
			fullAlert, err := service.GetInfectionService().AnalyzePatientRisks(patientID)
			if err != nil {
				c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "排查患者传染病风险失败: " + err.Error()})
				return
			}
			precautionLevel := "LEVEL_1_STANDARD"
			bannerText := "✅ 常规标准防护：按标准预防原则执行即可，暂未发现需特殊升级防护的提示"
			if fullAlert.HasRisk {
				precautionLevel = service.DeidentifiedPrecautionLevel
				bannerText = service.DeidentifiedPrecautionBanner
			}
			service.DefaultAuditService.LogDetailed(service.AuditEntry{
				UserID:        currentUserID,
				OperationType: "TRIAGE_EXPOSURE_PRECHECK",
				TargetType:    "PATIENT",
				TargetID:      fmt.Sprintf("%d", patientID),
				Result:        "DEIDENTIFIED_PRECAUTION",
				RiskLevel:     "MEDIUM",
				Reason:        "预授权分诊医生触发职业暴露防护等级预检，已返回脱敏防护等级并隐去具体病原学诊断",
				IPAddress:     c.ClientIP(),
				UserAgent:     c.Request.UserAgent(),
				Source:        "INFECTION_RISK",
			})
			c.JSON(http.StatusOK, model.Response{Code: 200, Message: "success", Data: model.InfectionRiskAlert{
				HasRisk:         fullAlert.HasRisk,
				RiskLevel:       "DEIDENTIFIED",
				Summary:         bannerText,
				PrecautionLevel: precautionLevel,
				BannerText:      bannerText,
			}})
			return
		}

		scopedAlert, err := service.GetInfectionService().AnalyzePatientRisksWithScope(patientID, authSet)
		if err != nil {
			c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "排查患者传染病风险失败: " + err.Error()})
			return
		}
		c.JSON(http.StatusOK, model.Response{Code: 200, Message: "success", Data: scopedAlert})
		return
	}

	alert, err := service.GetInfectionService().AnalyzePatientRisks(patientID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "排查患者传染病风险失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "success", Data: alert})
}

// GetRecordInfectionRisks 查询病历涉及的高危传染病及医护安全威胁分析 (防越权保护)
func (ctrl *MedicalController) GetRecordInfectionRisks(c *gin.Context) {
	recordID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || recordID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的病历ID"})
		return
	}

	currentUserID := c.GetUint64("user_id")
	role := c.GetString("role")
	var caller *model.User
	if currentUserID > 0 {
		u, uErr := service.ResolveLiveCaller(currentUserID)
		if uErr != nil || u == nil {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "账号已被停用或不存在，禁止访问"})
			return
		}
		caller = u
		role = u.Role
		if service.IsTechAccount(*u) {
			role = "technician"
		}
	}
	if role == "admin" || role == "supervisor" || role == "technician" {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "治理/管理或医技权限与临床病原学数据分离，禁止访问病历高危传染病临床明细"})
		return
	}
	if role == "doctor" {
		var hID uint64
		if caller != nil {
			hID = caller.HospitalID
		}
		if service.IsCallerHospitalDisabled(currentUserID, hID) {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "所属医疗机构已停用，暂停传染病风险查询"})
			return
		}
	}

	recPtr, err := service.FindRecordByID(recordID)
	if err != nil || recPtr == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "病历不存在"})
		return
	}
	rec := *recPtr

	decision, err := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
		UserID:      currentUserID,
		Role:        role,
		PatientID:   rec.PatientID,
		RecordID:    rec.ID,
		Action:      "READ",
		Purpose:     "INFECTION_ALERT",
		Source:      c.GetHeader("X-Source"),
		IPAddress:   c.ClientIP(),
		UserAgent:   c.Request.UserAgent(),
		IsEmergency: false,
	})
	if err != nil || decision == nil || !decision.Allowed {
		c.JSON(http.StatusForbidden, model.Response{
			Code:    403,
			Message: fmt.Sprintf("权限拦截 (403 Forbidden): %s", extractDenyReason(decision, err)),
		})
		return
	}

	if role == "doctor" {
		service.DefaultAccessEngine.RecordSuccessfulAccess(currentUserID, rec.PatientID)
		authSet := map[uint64]bool{recordID: true}
		if rec.PatientID > 0 {
			scopedSet, authErr := service.DefaultMedicalService.GetAuthorizedRecordIDsForDoctor(rec.PatientID, currentUserID)
			if authErr != nil {
				c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "核验病历授权范围失败，请稍后重试"})
				return
			}
			for id := range scopedSet {
				authSet[id] = true
			}
			alert, err := service.GetInfectionService().AnalyzePatientRisksWithScope(rec.PatientID, authSet)
			if err != nil {
				c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "排查病历传染病风险失败: " + err.Error()})
				return
			}
			c.JSON(http.StatusOK, model.Response{Code: 200, Message: "success", Data: alert})
			return
		}
	}

	if role == "patient" && rec.PatientID == currentUserID && rec.PatientID > 0 {
		alert, err := service.GetInfectionService().AnalyzePatientRisks(rec.PatientID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "排查病历传染病风险失败: " + err.Error()})
			return
		}
		c.JSON(http.StatusOK, model.Response{Code: 200, Message: "success", Data: alert})
		return
	}

	alert, err := service.GetInfectionService().AnalyzeRecordRisks(recordID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "排查病历传染病风险失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "success", Data: alert})
}

// EvaluateInfectionText 即时文本高危传染病评估 (供医生接诊输入时动态校验)
func (ctrl *MedicalController) EvaluateInfectionText(c *gin.Context) {
	var req struct {
		Text string `json:"text"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数解析失败"})
		return
	}
	if len(req.Text) > 64*1024 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "待评估文本超过 64KB 安全上限"})
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "success", Data: service.GetInfectionService().EvaluateDirectText(req.Text)})
}

// DiagnosticAssist 医生工作台：AI 跨期病历关联辅助诊断与鉴别分析
func (ctrl *MedicalController) DiagnosticAssist(c *gin.Context) {
	currentUserID := c.GetUint64("user_id")
	role := c.GetString("role")
	var caller *model.User
	if currentUserID > 0 {
		u, uErr := service.ResolveLiveCaller(currentUserID)
		if uErr != nil || u == nil {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "账号已被停用或不存在，禁止调用 AI 辅助诊断服务"})
			return
		}
		caller = u
		role = u.Role
		if service.IsTechAccount(*u) {
			role = "technician"
		}
	}
	if role != "doctor" {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "仅临床执业医师角色可调用 AI 辅助诊断服务"})
		return
	}
	if caller != nil && service.IsCallerHospitalDisabled(currentUserID, caller.HospitalID) {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "所属医疗机构已停用，暂停调用 AI 辅助诊断服务"})
		return
	}

	var req model.DiagnosticAssistRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误: " + err.Error()})
		return
	}

	result, err := service.GetAIDiagnosticService().AnalyzePatientDiagnosticCorrelationWithContext(
		c.Request.Context(),
		currentUserID,
		req,
		service.DiagnosticAuditMeta{
			Source:    c.GetHeader("X-Source"),
			IPAddress: c.ClientIP(),
			UserAgent: c.Request.UserAgent(),
			RequestID: c.GetString(middleware.RequestIDContextKey),
		},
	)
	if err != nil {
		if errors.Is(err, service.ErrAIDiagnosticForbidden) {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: err.Error()})
			return
		}
		if errors.Is(err, service.ErrAIDiagnosticAllTampered) {
			c.JSON(http.StatusConflict, model.Response{Code: 409, Message: err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "AI 辅助诊断执行失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "AI 跨期病历关联辅助诊断推演成功",
		Data:    result,
	})
}
