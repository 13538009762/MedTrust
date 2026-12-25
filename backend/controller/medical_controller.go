package controller

import (
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"medtrust-backend/middleware"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/crypto"
	"medtrust-backend/pkg/ipfs"
	"medtrust-backend/pkg/pdf"
	"medtrust-backend/pkg/security"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

type MedicalController struct{}

var DefaultMedicalController = &MedicalController{}

func isCallerHospitalDisabled(userID, ctxHospID uint64) bool {
	hospID := ctxHospID
	if userID > 0 {
		u, err := repository.DefaultUserRepository.FindByID(userID)
		if err != nil || u == nil || u.Status == "DISABLED" {
			return true
		}
		hospID = u.HospitalID
	}
	if hospID == 0 {
		return false
	}
	hosp, err := repository.DefaultHospitalRepository.FindByID(hospID)
	return err != nil || hosp == nil || hosp.Status == 0
}

const maxMedicalUploadBytes = 50 << 20

func extractDenyReason(decision *service.AccessDecision, err error) string {
	if decision != nil && decision.Reason != "" {
		return decision.Reason
	}
	if err != nil {
		return err.Error()
	}
	return "访问权限核验未通过"
}

func (ctrl *MedicalController) Upload(c *gin.Context) {
	const maxUploadBytes = maxMedicalUploadBytes
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxUploadBytes)
	defer func() {
		if c.Request.MultipartForm != nil {
			_ = c.Request.MultipartForm.RemoveAll()
		}
	}()

	doctorID := c.GetUint64("user_id")
	patientIDStr := c.PostForm("patient_id")
	patientID, _ := strconv.ParseUint(patientIDStr, 10, 64)
	if patientID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "缺少必要参数：患者ID"})
		return
	}

	dataType := c.DefaultPostForm("data_type", "EMR")
	encounterType := c.DefaultPostForm("encounter_type", "OUTPATIENT")
	departmentName := c.DefaultPostForm("department_name", "综合门诊")
	status := c.DefaultPostForm("status", "COMPLETED")
	onsetTime := c.PostForm("onset_time")
	duration := c.PostForm("duration")
	symptoms := c.PostForm("symptoms")
	chiefComplaint := c.PostForm("chief_complaint")
	presentIllness := c.PostForm("present_illness")
	initialDiagnosis := c.PostForm("initial_diagnosis")
	diagnosticBasis := c.PostForm("diagnostic_basis")
	needExam := c.PostForm("need_exam") == "true" || c.PostForm("need_exam") == "1"
	examItems := c.PostForm("exam_items")
	examReason := c.PostForm("exam_reason")
	examResult := c.PostForm("exam_result")
	examDoctor := c.PostForm("exam_doctor")
	examTime := c.PostForm("exam_time")
	etiology := c.PostForm("etiology")
	treatmentPlan := c.PostForm("treatment_plan")
	vitalSigns := c.PostForm("vital_signs")
	diagnosis := c.PostForm("diagnosis")
	idempotencyKey := c.DefaultPostForm("idempotency_key", c.GetHeader("X-Idempotency-Key"))

	var fileBytes []byte
	fileName := ""
	fileType := "pdf"

	file, header, err := c.Request.FormFile("file")
	if err == nil && file != nil {
		defer file.Close()
		fb, readErr := io.ReadAll(io.LimitReader(file, maxUploadBytes+1))
		if readErr != nil {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "读取上传附件失败: " + readErr.Error()})
			return
		}
		if len(fb) > maxUploadBytes {
			c.JSON(http.StatusRequestEntityTooLarge, model.Response{Code: 413, Message: "上传附件大小超过 50MB 安全上限"})
			return
		}
		if len(fb) > 0 {
			if valErr := security.ValidateMedicalFile(header.Filename, fb); valErr != nil {
				c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "文件安全校验未通过: " + valErr.Error()})
				return
			}
			fileBytes = fb
			fileName = header.Filename
			if ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(fileName)), "."); ext != "" {
				fileType = ext
			}
		}
	}

	rec, err := service.DefaultMedicalService.UploadRecord(service.UploadRecordParams{
		DoctorID:         doctorID,
		PatientID:        patientID,
		DataType:         dataType,
		OnsetTime:        onsetTime,
		Duration:         duration,
		Symptoms:         symptoms,
		Etiology:         etiology,
		TreatmentPlan:    treatmentPlan,
		VitalSigns:       vitalSigns,
		Diagnosis:        diagnosis,
		FileName:         fileName,
		FileType:         fileType,
		FileData:         fileBytes,
		EncounterType:    encounterType,
		DepartmentName:   departmentName,
		Status:           status,
		ChiefComplaint:   chiefComplaint,
		PresentIllness:   presentIllness,
		InitialDiagnosis: initialDiagnosis,
		DiagnosticBasis:  diagnosticBasis,
		NeedExam:         needExam,
		ExamItems:        examItems,
		ExamReason:       examReason,
		ExamResult:       examResult,
		ExamDoctor:       examDoctor,
		ExamTime:         examTime,
		ClientIP:         c.ClientIP(),
		IdempotencyKey:   idempotencyKey,
	})
	if err != nil {
		if errors.Is(err, service.ErrEncounterDoctorDisabled) {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "所属医疗机构已停用或账号受限，暂停病历直传归档"})
			return
		}
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: err.Error()})
		return
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "就诊档案已完成加密存储、规则病历整理并成功锚定至联盟链存证",
		Data:    rec,
	})
}

func (ctrl *MedicalController) List(c *gin.Context) {
	patientID, _ := strconv.ParseUint(c.Query("patient_id"), 10, 64)
	doctorID, _ := strconv.ParseUint(c.Query("doctor_id"), 10, 64)
	hospitalID, _ := strconv.ParseUint(c.Query("hospital_id"), 10, 64)
	excludeHospitalID, _ := strconv.ParseUint(c.Query("exclude_hospital_id"), 10, 64)
	onlyCross := c.Query("only_cross") == "true"
	onlyCrossAccessed := c.Query("only_cross_accessed") == "true"
	currentUserID := c.GetUint64("user_id")

	// 以实时 DB 身份为准（防 JWT 过期/转院/角色变更导致越权或错配医院）
	role := c.GetString("role")
	callerHospID := c.GetUint64("hospital_id")
	var liveCaller *model.User
	if currentUserID > 0 {
		if u, uErr := repository.DefaultUserRepository.FindByID(currentUserID); uErr == nil && u != nil {
			liveCaller = u
			role = u.Role
			callerHospID = u.HospitalID
			if u.Status == "DISABLED" {
				c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "账号已被停用，禁止调阅病历列表"})
				return
			}
		} else {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "无法核验调用者实时身份，拒绝访问"})
			return
		}
	}

	if role == "admin" {
		c.JSON(http.StatusForbidden, model.Response{
			Code:    403,
			Message: "权限拦截 (403 Forbidden): 系统管理权限与临床数据分离，管理员严禁查阅患者病历列表",
		})
		return
	}
	if role == "technician" || (liveCaller != nil && service.IsTechAccount(*liveCaller)) {
		c.JSON(http.StatusForbidden, model.Response{
			Code:    403,
			Message: "权限拦截 (403 Forbidden): 医技角色职责隔离，禁止查阅患者临床病历列表",
		})
		return
	}
	if role == "doctor" && isCallerHospitalDisabled(currentUserID, callerHospID) {
		c.JSON(http.StatusForbidden, model.Response{
			Code:    403,
			Message: "所属医疗机构已停用，暂停临床病历与患者目录调阅",
		})
		return
	}

	if onlyCross && excludeHospitalID == 0 && role == "doctor" {
		excludeHospitalID = callerHospID
	}
	keyword := c.Query("keyword")
	dataType := c.Query("data_type")
	// 分页：默认第 1 页、每页 MaxRecordPageSize 条（与上限一致，现有前端不传参时行为不变）
	page := 1
	if v, err := strconv.Atoi(c.Query("page")); err == nil && v > 0 {
		page = v
	}
	pageSize := service.MaxRecordPageSize
	if v, err := strconv.Atoi(c.Query("page_size")); err == nil && v > 0 {
		pageSize = v
	}

	if role == "patient" {
		patientID = currentUserID
	}

	list, err := service.DefaultMedicalService.GetRecords(patientID, doctorID, hospitalID, excludeHospitalID, currentUserID, onlyCrossAccessed, keyword, dataType, page, pageSize)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: err.Error()})
		return
	}

	if currentUserID > 0 {
		targetStr := "ALL"
		if patientID > 0 {
			targetStr = fmt.Sprintf("PAT_%d", patientID)
		}
		service.DefaultAuditService.LogDetailed(service.AuditEntry{
			UserID:        currentUserID,
			OperationType: "LIST_RECORDS",
			TargetType:    "RECORD",
			TargetID:      targetStr,
			HospitalID:    callerHospID,
			Result:        "ALLOWED",
			RiskLevel:     "LOW",
			Source:        "WEB",
			IPAddress:     c.ClientIP(),
			UserAgent:     c.Request.UserAgent(),
			Reason:        fmt.Sprintf("分页查询病历列表(返回 %d 条)", len(list)),
		})
	}

	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: list})
}

func (ctrl *MedicalController) GetByID(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	currentUserID := c.GetUint64("user_id")
	role := c.GetString("role")

	// 1. 先读取轻量病历元数据（零 Fabric/IPFS 开销），严格执行「先鉴权、后验真解密」
	recMeta, err := repository.DefaultMedicalRepository.FindRecordSimpleByID(id)
	if err != nil || recMeta == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "记录不存在"})
		return
	}

	effectiveRole := role
	if currentUserID > 0 {
		caller, uErr := repository.DefaultUserRepository.FindByID(currentUserID)
		if uErr != nil || caller == nil || caller.Status == "DISABLED" {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "账号状态异常或已停用，禁止查阅病历详情"})
			return
		}
		effectiveRole = caller.Role
		if service.IsTechAccount(*caller) {
			effectiveRole = "technician"
		}
	}

	// 2. 若当前用户角色为 admin/technician：直接返回 403 Forbidden（职责隔离，禁止查阅患者临床病历详情）
	if effectiveRole == "admin" {
		c.JSON(http.StatusForbidden, model.Response{
			Code:    403,
			Message: "权限拦截 (403 Forbidden): 系统管理权限与临床数据分离，管理员严禁查阅患者病历详情",
		})
		return
	}
	if effectiveRole == "technician" {
		c.JSON(http.StatusForbidden, model.Response{
			Code:    403,
			Message: "权限拦截 (403 Forbidden): 医技角色职责隔离，禁止查阅患者临床病历详情",
		})
		return
	}

	// 3. 若当前用户角色为 patient：必须满足 record.PatientID == currentUserID，否则返回 403 Forbidden
	if effectiveRole == "patient" && recMeta.PatientID != currentUserID {
		c.JSON(http.StatusForbidden, model.Response{
			Code:    403,
			Message: "权限拦截 (403 Forbidden): 水平越权拦截(IDOR)：禁止查阅非本人的就诊病历",
		})
		return
	}

	// 4. 统一由 DefaultAccessEngine.Evaluate 鉴权（严格在调用 Fabric/IPFS 之前）
	decision, err := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
		UserID:      currentUserID,
		Role:        effectiveRole,
		PatientID:   recMeta.PatientID,
		RecordID:    recMeta.ID,
		Action:      "READ",
		Purpose:     "DIAGNOSIS",
		Source:      c.GetHeader("X-Source"),
		IPAddress:   c.ClientIP(),
		UserAgent:   c.Request.UserAgent(),
		IsEmergency: false,
	})
	if err != nil || decision == nil || !decision.Allowed {
		c.JSON(http.StatusForbidden, model.Response{
			Code:    403,
			Message: fmt.Sprintf("调阅权限拦截 (403 Forbidden): %s", extractDenyReason(decision, err)),
			Data:    decision,
		})
		return
	}

	// 5. 鉴权通过后方执行详情组装、Fabric/IPFS 实时核验与传染病范围预警
	rec, err := service.DefaultMedicalService.GetRecordByIDForCaller(id, currentUserID, effectiveRole)
	if err != nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "记录不存在"})
		return
	}

	if effectiveRole == "patient" {
		service.DefaultMedicalService.EnrichRecordSharingForPatient(rec, currentUserID)
	} else if effectiveRole == "doctor" {
		service.DefaultAccessEngine.RecordSuccessfulAccess(currentUserID, rec.PatientID)
	} else if effectiveRole == "supervisor" {
		// 监管人员进行治理与审计核验，执行严格字段脱敏，分离治理权限与医疗数据查阅权限
		rec.PatientIDCard = maskIDCard(rec.PatientIDCard)
		rec.PatientPhone = maskPhone(rec.PatientPhone)
		rec.Diagnosis = "【监管审计脱敏屏蔽】"
		rec.Symptoms = "【监管审计脱敏屏蔽】"
		rec.Etiology = "【监管审计脱敏屏蔽】"
		rec.TreatmentPlan = "【监管审计脱敏屏蔽】"
		rec.ChiefComplaint = "【监管审计脱敏屏蔽】"
		rec.PresentIllness = "【监管审计脱敏屏蔽】"
		rec.InitialDiagnosis = "【监管审计脱敏屏蔽】"
		rec.DiagnosticBasis = "【监管审计脱敏屏蔽】"
		rec.ExamReason = "【监管审计脱敏屏蔽】"
		rec.ExamResult = "【监管审计脱敏屏蔽】"
		rec.ExamItems = "【监管审计脱敏屏蔽】"
		rec.VitalSigns = "【监管脱敏屏蔽】"
		rec.InfectionAlert = nil
		rec.Files = nil
	}

	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: rec})
}

func (ctrl *MedicalController) Download(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	recPtr, err := repository.DefaultMedicalRepository.FindRecordByID(id)
	if err != nil || recPtr == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "文件不存在"})
		return
	}
	rec := *recPtr

	currentUserID := c.GetUint64("user_id")
	role := c.GetString("role")
	if role == "technician" {
		c.JSON(http.StatusForbidden, model.Response{
			Code:    403,
			Message: "权限拦截 (403 Forbidden): 医技角色职责隔离，禁止导出患者临床病历凭证",
		})
		return
	}

	// 统一由 DefaultAccessEngine.Evaluate 鉴权 (针对 patient 校验 IDOR，针对 admin/supervisor 校验下载禁令，针对 doctor 校验授权与风控)
	decision, err := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
		UserID:      currentUserID,
		Role:        role,
		PatientID:   rec.PatientID,
		RecordID:    rec.ID,
		Action:      "DOWNLOAD",
		Purpose:     "EVIDENCE_EXPORT",
		Source:      c.GetHeader("X-Source"),
		IPAddress:   c.ClientIP(),
		UserAgent:   c.Request.UserAgent(),
		IsEmergency: false,
	})
	if err != nil || decision == nil || !decision.Allowed {
		c.JSON(http.StatusForbidden, model.Response{
			Code:    403,
			Message: fmt.Sprintf("凭据下载拦截 (403 Forbidden): %s", extractDenyReason(decision, err)),
			Data:    decision,
		})
		return
	}

	ctrl.serveRecordAttestationPDF(c, currentUserID, role, rec, true)
}

// serveRecordAttestationPDF 执行病历防篡改核验并生成返回可信规范 PDF 凭据（供病历下载与附件兜底下载复用）
func (ctrl *MedicalController) serveRecordAttestationPDF(c *gin.Context, currentUserID uint64, role string, rec model.MedicalRecord, recordAccess bool) {
	// 导出带联盟链背书印章的红头 PDF 凭据前，必须强制执行区块链与 IPFS 防篡改验真，严禁为已篡改或未完成验真病历签发可信背书凭据
	if service.DefaultMedicalService != nil {
		detail := service.DefaultMedicalService.VerifyRecordDetailed(&rec)
		if rec.IsTampered {
			_ = repository.DefaultMedicalRepository.UpdateIntegrityStatus(rec.ID, "TAMPERED")
			service.DefaultAuditService.Log(currentUserID, "TAMPER_BLOCKED_EXPORT", "RECORD", rec.RecordNo, rec.HospitalID, "INTERCEPTED", "HIGH", c.ClientIP())
			c.JSON(http.StatusConflict, model.Response{
				Code:    409,
				Message: fmt.Sprintf("安全拦截：该病历未通过区块链防篡改完整性核验，禁止导出可信凭据 (%s)", rec.TamperReason),
				Data:    rec,
			})
			return
		}
		if !rec.Verified {
			bcOffline := blockchain.DefaultService == nil || !blockchain.DefaultService.GetBlockchainStatus().Connected
			stage1Deferred := detail != nil && (detail.LocalFileHash == "KEK_MISMATCH" || detail.LocalFileHash == "IPFS_NODE_UNAVAILABLE")
			if bcOffline || stage1Deferred {
				service.DefaultAuditService.Log(currentUserID, "EXPORT_BLOCKED_UNAVAILABLE", "RECORD", rec.RecordNo, rec.HospitalID, "FAILED", "MEDIUM", c.ClientIP())
				c.JSON(http.StatusServiceUnavailable, model.Response{
					Code:    503,
					Message: "链上存证网关/IPFS 存储暂不可用或主密钥处于轮转过渡期，暂无法签发带联盟链防伪背书印章的电子病历凭据（该病历未被判定为篡改）",
					Data:    rec,
				})
				return
			}
			service.DefaultAuditService.Log(currentUserID, "EXPORT_BLOCKED_UNVERIFIED", "RECORD", rec.RecordNo, rec.HospitalID, "INTERCEPTED", "MEDIUM", c.ClientIP())
			c.JSON(http.StatusConflict, model.Response{
				Code:    409,
				Message: "该病历尚未完成区块链分布式账本存证核验，禁止签发带联盟链防伪背书印章的电子病历凭据",
				Data:    rec,
			})
			return
		}
	}

	if recordAccess && role == "doctor" {
		service.DefaultAccessEngine.RecordSuccessfulAccess(currentUserID, rec.PatientID)
	}

	if pat, err := repository.DefaultUserRepository.FindByID(rec.PatientID); err == nil {
		rec.PatientName = pat.RealName
		rec.PatientIDCard = pat.IDCard
		rec.PatientPhone = pat.Phone
	}
	if doc, err := repository.DefaultUserRepository.FindByID(rec.DoctorID); err == nil {
		rec.DoctorName = doc.RealName
	}
	if hosp, err := repository.DefaultHospitalRepository.FindByID(rec.HospitalID); err == nil {
		rec.HospitalName = hosp.Name
	}

	fileName := fmt.Sprintf("临床规范电子病历凭据_%s.pdf", rec.RecordNo)
	cid := ""
	fileHash := ""
	if primary := service.SelectPrimaryMedicalFile(&rec); primary != nil {
		cid = primary.IPFSCID
		fileHash = primary.FileHash
		if candidate := strings.TrimSpace(primary.FileName); candidate != "" {
			if !strings.HasSuffix(strings.ToLower(candidate), ".pdf") {
				ext := filepath.Ext(candidate)
				base := strings.TrimSpace(strings.TrimSuffix(candidate, ext))
				if base != "" {
					candidate = base + ".pdf"
				} else {
					candidate = fileName
				}
			}
			fileName = candidate
		}
	}

	clinicalHash := rec.CurrentHash
	if clinicalHash == "" {
		clinicalHash = service.ComputeRecordHashV2(&rec)
	}

	pdfBytes, err := pdf.GenerateAttestationPDF(pdf.AttestationData{
		RecordNo:         rec.RecordNo,
		HospitalName:     rec.HospitalName,
		EncounterType:    rec.EncounterType,
		DepartmentName:   rec.DepartmentName,
		PatientName:      rec.PatientName,
		PatientIDCard:    rec.PatientIDCard,
		PatientPhone:     rec.PatientPhone,
		DoctorName:       rec.DoctorName,
		CreatedAt:        rec.CreatedAt,
		IssuedAt:         rec.CreatedAt,
		ChiefComplaint:   rec.ChiefComplaint,
		PresentIllness:   rec.PresentIllness,
		OnsetTime:        rec.OnsetTime,
		Duration:         rec.Duration,
		VitalSigns:       rec.VitalSigns,
		ExamResult:       rec.ExamResult,
		InitialDiagnosis: rec.InitialDiagnosis,
		DiagnosticBasis:  rec.DiagnosticBasis,
		Diagnosis:        rec.Diagnosis,
		Etiology:         rec.Etiology,
		TreatmentPlan:    rec.TreatmentPlan,
		FabricTxID:       rec.FabricTxID,
		BlockHeight:      rec.BlockHeight,
		IPFSCID:          cid,
		FileHash:         fileHash,
		ClinicalHash:     clinicalHash,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "生成规范 PDF 凭据失败: " + err.Error()})
		return
	}

	encodedName := url.QueryEscape(fileName)
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"; filename*=UTF-8''%s", encodedName, encodedName))
	c.Header("Content-Type", "application/pdf")
	c.Data(http.StatusOK, "application/pdf", pdfBytes)
}

// ListPatients 供医生选择患者或通过姓名/手机号/身份证号检索患者
func (ctrl *MedicalController) ListPatients(c *gin.Context) {
	keyword := c.Query("keyword")
	userID := c.GetUint64("user_id")
	role := c.GetString("role")
	if role == "doctor" && isCallerHospitalDisabled(userID, c.GetUint64("hospital_id")) {
		c.JSON(http.StatusForbidden, model.Response{
			Code:    403,
			Message: "所属医疗机构已停用，暂停临床病历与患者目录调阅",
		})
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
	if role == "doctor" && isCallerHospitalDisabled(userID, c.GetUint64("hospital_id")) {
		c.JSON(http.StatusForbidden, model.Response{
			Code:    403,
			Message: "所属医疗机构已停用，暂停临床病历与患者目录调阅",
		})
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
	if role == "doctor" && isCallerHospitalDisabled(userID, c.GetUint64("hospital_id")) {
		c.JSON(http.StatusForbidden, model.Response{
			Code:    403,
			Message: "所属医疗机构已停用，暂停修改患者急救档案",
		})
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

// CreateEncounterInitial 医生创建初诊记录与开具医技检查
func (ctrl *MedicalController) CreateEncounterInitial(c *gin.Context) {
	doctorID := c.GetUint64("user_id")
	var p service.CreateEncounterInitialParams
	if err := c.ShouldBindJSON(&p); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数解析失败: " + err.Error()})
		return
	}
	p.DoctorID = doctorID
	p.ClientIP = c.ClientIP()
	if p.PatientID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "缺少必要参数：患者ID"})
		return
	}

	record, orders, err := service.DefaultMedicalService.CreateEncounterInitial(p)
	if err != nil {
		if errors.Is(err, service.ErrEncounterEmptyExamItems) || errors.Is(err, service.ErrEncounterContradictoryParams) || errors.Is(err, service.ErrPatientNotFound) {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: err.Error()})
			return
		}
		if errors.Is(err, service.ErrEncounterDoctorDisabled) {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "所属医疗机构已停用或账号受限，暂停初诊接诊与开单"})
			return
		}
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: err.Error()})
		return
	}

	msg := "初诊就诊记录创建成功，待后续完善诊断并归档"
	if record != nil && record.Status == "COMPLETED" {
		msg = "就诊记录创建成功，已直接完成最终确诊并锚定至联盟链存证"
	} else if len(orders) > 0 {
		msg = "初诊就诊记录创建成功，已联动生成医技检查单"
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: msg,
		Data: gin.H{
			"record": record,
			"orders": orders,
		},
	})
}

// ListExamOrders 查询医技检查申请单列表 (严格限制只能查询本院检查单，禁止跨院调取)
func (ctrl *MedicalController) ListExamOrders(c *gin.Context) {
	status := c.Query("status")
	patientID, _ := strconv.ParseUint(c.Query("patient_id"), 10, 64)

	role := c.GetString("role")
	userHospID := c.GetUint64("hospital_id")
	userID := c.GetUint64("user_id")

	var liveCaller *model.User
	if userID > 0 {
		caller, uErr := repository.DefaultUserRepository.FindByID(userID)
		if uErr != nil || caller == nil || caller.Status == "DISABLED" {
			respondError(c, http.StatusForbidden, 403, "账号已被停用或不存在，禁止调取检查申请单")
			return
		}
		liveCaller = caller
		role = caller.Role
		userHospID = caller.HospitalID
	}

	// 职责隔离：系统运维管理员严禁查阅临床病历与医技检查列表
	if role == "admin" {
		service.DefaultAuditService.Log(userID, "LIST_EXAM_ORDERS_BLOCKED", "EXAM_ORDER", "LIST", userHospID, "INTERCEPTED", "HIGH", c.ClientIP())
		respondError(c, http.StatusForbidden, 403, "系统管理权限与临床数据分离：禁止系统管理员查阅医技检查申请单与结果")
		return
	}

	// 零信任 IDOR 防护：患者角色只能查询本人检查单，禁止通过篡改 patient_id 横向越权
	if role == "patient" {
		if patientID != 0 && patientID != userID {
			respondError(c, http.StatusForbidden, 403, "无权查看他人检查申请单")
			return
		}
		patientID = userID
	}

	var hospitalID uint64
	if role == "supervisor" {
		hospitalID, _ = strconv.ParseUint(c.Query("hospital_id"), 10, 64)
	} else if role == "patient" {
		hospitalID = 0
	} else {
		hospitalID = userHospID
		if hospitalID == 0 {
			respondError(c, http.StatusForbidden, 403, "权限不足：当前账号未绑定所属医疗机构，禁止调取检查申请单")
			return
		}
	}

	recordIDFilter, _ := strconv.ParseUint(c.Query("record_id"), 10, 64)

	// TECH-03 / ADM-04: 校验医生/技师自身所属机构启用态
	if role == "doctor" || role == "technician" {
		if hosp, hErr := repository.DefaultHospitalRepository.FindByID(hospitalID); hErr != nil || hosp == nil || hosp.Status == 0 {
			respondError(c, http.StatusForbidden, 403, "所属医疗机构已停用，暂停医技检查单调阅")
			return
		}
	}
	isTechCaller := role == "technician" || (liveCaller != nil && service.IsTechAccount(*liveCaller))

	list, err := service.DefaultMedicalService.ListExamOrders(status, hospitalID, patientID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: err.Error()})
		return
	}
	if recordIDFilter > 0 {
		byRec := make([]model.MedicalExamOrder, 0, len(list))
		for _, ord := range list {
			if ord.RecordID == recordIDFilter {
				byRec = append(byRec, ord)
			}
		}
		list = byRec
	}

	// TECH-03: 医生按单份母病历严格执行 AccessEngine 鉴权（尊重 PRIVATE 锁 / DD-02 科室与职称 / RESTRICTED / 患者授权）
	if role == "doctor" && !isTechCaller {
		allowedList := make([]model.MedicalExamOrder, 0, len(list))
		recDecisionCache := make(map[uint64]bool)
		for _, ord := range list {
			if ord.DoctorID == userID {
				allowedList = append(allowedList, ord)
				continue
			}
			if ord.RecordID == 0 {
				continue
			}
			allowed, cached := recDecisionCache[ord.RecordID]
			if !cached {
				dec, dErr := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
					UserID:    userID,
					Role:      "doctor",
					PatientID: ord.PatientID,
					RecordID:  ord.RecordID,
					Action:    "VIEW",
					DryRun:    true,
				})
				allowed = dErr == nil && dec != nil && dec.Allowed
				recDecisionCache[ord.RecordID] = allowed
			}
			if allowed {
				allowedList = append(allowedList, ord)
			}
		}
		list = allowedList
	}

	// TECH-03: 医技角色遵循最小知情原则，清空非必要临床初诊细节
	if isTechCaller {
		for i := range list {
			list[i].PatientChiefComplaint = ""
			list[i].PatientInitialDiagnosis = ""
			list[i].PatientDiagnosticBasis = ""
			list[i].PatientVitalSigns = ""
		}
	}

	// 监管员查阅检查单时脱敏临床诊断与检验结论明文，分离治理权限与临床数据查阅边界
	if role == "supervisor" {
		for i := range list {
			list[i].PatientChiefComplaint = "【监管审计脱敏屏蔽】"
			list[i].PatientInitialDiagnosis = "【监管审计脱敏屏蔽】"
			list[i].PatientDiagnosticBasis = "【监管审计脱敏屏蔽】"
			list[i].PatientVitalSigns = "【监管脱敏屏蔽】"
			list[i].ExamReason = "【监管审计脱敏屏蔽】"
			list[i].ExamResult = "【监管审计脱敏屏蔽】"
			list[i].ExamConclusion = "【监管审计脱敏屏蔽】"
		}
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: list})
}

// ProcessExamOrder 医技科室接单
func (ctrl *MedicalController) ProcessExamOrder(c *gin.Context) {
	orderID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	userID := c.GetUint64("user_id")

	// 强制读取实时 DB 身份与所属机构（防止转院后旧 JWT hospital_id 越权）
	u, uErr := repository.DefaultUserRepository.FindByID(userID)
	if uErr != nil || u == nil || u.Status == "DISABLED" {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "账号已被停用或不存在，禁止医技接单操作"})
		return
	}
	userName := strings.TrimSpace(u.RealName)
	if userName == "" {
		userName = strings.TrimSpace(u.Username)
	}
	if userName == "" {
		userName = "检验科技师"
	}
	userHospID := u.HospitalID
	effectiveRole := u.Role

	// 校验单据存在性及本院权限
	orderPtr, err := repository.DefaultMedicalRepository.FindExamOrderByID(orderID)
	if err != nil || orderPtr == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "检查申请单不存在"})
		return
	}
	order := *orderPtr
	if (effectiveRole != "doctor" && effectiveRole != "technician") || userHospID == 0 || order.HospitalID != userHospID {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限不足：医技中心仅可接单处理本院申请单，禁止跨机构越权操作"})
		return
	}

	if err := service.DefaultMedicalService.ProcessExamOrder(orderID, userID, userName, c.ClientIP()); err != nil {
		if errors.Is(err, service.ErrEncounterDoctorDisabled) {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "所属医疗机构已停用或账号受限，暂停医技接单操作"})
			return
		}
		if errors.Is(err, service.ErrExamOrderAlreadyClaimed) || errors.Is(err, service.ErrExamOrderClaimedByOther) || strings.Contains(err.Error(), "已完成") || strings.Contains(err.Error(), "已存证上链") {
			c.JSON(http.StatusConflict, model.Response{Code: 409, Message: err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: err.Error()})
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "接单成功，检查状态已更新为检查中"})
}

// CompleteExamOrder 医技科室提交检查报告并回传
func (ctrl *MedicalController) CompleteExamOrder(c *gin.Context) {
	orderID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	userID := c.GetUint64("user_id")

	// 强制读取实时 DB 身份与所属机构（防止转院后旧 JWT hospital_id 越权及表单伪造 technician_name）
	u, uErr := repository.DefaultUserRepository.FindByID(userID)
	if uErr != nil || u == nil || u.Status == "DISABLED" {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "账号已被停用或不存在，暂停检查报告回传"})
		return
	}
	userName := strings.TrimSpace(u.RealName)
	if userName == "" {
		userName = strings.TrimSpace(u.Username)
	}
	if userName == "" {
		userName = "检验科/影像中心主管"
	}
	userHospID := u.HospitalID
	effectiveRole := u.Role

	// 校验单据存在性及本院权限
	orderPtr, err := repository.DefaultMedicalRepository.FindExamOrderByID(orderID)
	if err != nil || orderPtr == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "检查申请单不存在"})
		return
	}
	order := *orderPtr
	if (effectiveRole != "doctor" && effectiveRole != "technician") || userHospID == 0 || order.HospitalID != userHospID {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限不足：医技中心仅可出具本院检查报告，禁止跨机构越权操作"})
		return
	}

	const maxUploadBytes = maxMedicalUploadBytes
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxUploadBytes)
	defer func() {
		if c.Request.MultipartForm != nil {
			_ = c.Request.MultipartForm.RemoveAll()
		}
	}()

	// 忽略客户端伪造的 technician_name，严格使用实时 DB 实名
	technicianName := userName
	examResult := c.PostForm("exam_result")
	examConclusion := c.PostForm("exam_conclusion")
	fileTitle := strings.TrimSpace(c.PostForm("file_title"))

	var fileBytes []byte
	fileName := ""
	fileType := "jpg"

	file, header, err := c.Request.FormFile("file")
	if err != nil && !errors.Is(err, http.ErrMissingFile) && !errors.Is(err, http.ErrNotMultipart) {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			c.JSON(http.StatusRequestEntityTooLarge, model.Response{Code: 413, Message: "检查报告附件大小超过 50MB 安全上限"})
			return
		}
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "解析检查报告附件失败: " + err.Error()})
		return
	}
	if err == nil && file != nil {
		defer file.Close()
		fb, readErr := io.ReadAll(io.LimitReader(file, maxUploadBytes+1))
		if readErr != nil {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "读取检查报告附件失败: " + readErr.Error()})
			return
		}
		if len(fb) > maxUploadBytes {
			c.JSON(http.StatusRequestEntityTooLarge, model.Response{Code: 413, Message: "检查报告附件大小超过 50MB 安全上限"})
			return
		}
		if len(fb) > 0 {
			if valErr := security.ValidateMedicalFile(header.Filename, fb); valErr != nil {
				c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "文件安全校验未通过: " + valErr.Error()})
				return
			}
			fileBytes = fb
			fileName = header.Filename
			fileType = strings.ToLower(strings.TrimPrefix(filepath.Ext(fileName), "."))
			if fileType == "" {
				fileType = "jpg"
			}
		}
	}

	orderRes, err := service.DefaultMedicalService.CompleteExamOrder(service.CompleteExamOrderParams{
		OrderID:        orderID,
		TechnicianID:   userID,
		TechnicianName: technicianName,
		ExamResult:     examResult,
		ExamConclusion: examConclusion,
		FileName:       fileName,
		FileType:       fileType,
		FileData:       fileBytes,
		FileTitle:      fileTitle,
		ClientIP:       c.ClientIP(),
	})
	if err != nil {
		if errors.Is(err, service.ErrEncounterDoctorDisabled) {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "所属医疗机构已停用或账号受限，暂停检查报告回传"})
			return
		}
		if errors.Is(err, service.ErrEncounterAlreadyCompleted) || errors.Is(err, service.ErrExamOrderClaimedByOther) || strings.Contains(err.Error(), "已完成") || strings.Contains(err.Error(), "已存证上链") {
			c.JSON(http.StatusConflict, model.Response{Code: 409, Message: err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: err.Error()})
		return
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "检查报告提交成功，已完成回传与状态流转",
		Data:    orderRes,
	})
}

// CompleteEncounterFinal 医生下达最终确诊并执行可信存证上链
func (ctrl *MedicalController) CompleteEncounterFinal(c *gin.Context) {
	recordID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || recordID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的就诊记录ID"})
		return
	}
	doctorID := c.GetUint64("user_id")

	var p service.CompleteEncounterFinalParams
	if err := c.ShouldBindJSON(&p); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数解析失败: " + err.Error()})
		return
	}
	p.RecordID = recordID
	p.DoctorID = doctorID
	p.ClientIP = c.ClientIP()

	record, err := service.DefaultMedicalService.CompleteEncounterFinal(p)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrRecordNotFound):
			c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: err.Error()})
		case errors.Is(err, service.ErrEncounterForbidden), errors.Is(err, service.ErrEncounterDoctorDisabled):
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: err.Error()})
		case errors.Is(err, service.ErrEncounterAlreadyCompleted), errors.Is(err, service.ErrEncounterPendingExams):
			c.JSON(http.StatusConflict, model.Response{Code: 409, Message: err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: err.Error()})
		}
		return
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "就诊病历最终确诊已确认，可信存证上链与 IPFS 存储完成",
		Data:    record,
	})
}

// retrieveAndDecryptMedicalFile 统一附件授权鉴权、IPFS 密文寻址、AES-256-GCM 动态流式解密与内容类型推断 (论文核心流式解密模型)
func (ctrl *MedicalController) retrieveAndDecryptMedicalFile(c *gin.Context, action string) (*model.MedicalFile, *model.MedicalRecord, []byte, string, error) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	filePtr, err := repository.DefaultMedicalRepository.FindFileByID(id)
	if err != nil || filePtr == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "附件文件不存在"})
		return nil, nil, nil, "", err
	}
	file := *filePtr

	var rec model.MedicalRecord
	if file.RecordID > 0 {
		if r, err := repository.DefaultMedicalRepository.FindRecordByID(file.RecordID); err == nil && r != nil {
			rec = *r
		}
	}

	if rec.ID == 0 {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "无法关联所属病历记录"})
		return nil, nil, nil, "", fmt.Errorf("record not found")
	}

	currentUserID := c.GetUint64("user_id")
	role := c.GetString("role")

	purpose := "FILE_PREVIEW"
	if action == "DOWNLOAD" {
		purpose = "FILE_DOWNLOAD"
	}

	// 医技角色最小只读白名单（TECH-01）：仅允许查阅/下载本院且由本人承接回传的 MedicalExamOrder 关联附件并记审计日志
	if role == "technician" {
		techUser, uErr := repository.DefaultUserRepository.FindByID(currentUserID)
		if uErr != nil || techUser == nil || techUser.Role != "technician" || techUser.Status == "DISABLED" || techUser.HospitalID == 0 {
			service.DefaultAuditService.Log(currentUserID, "TECHNICIAN_FILE_DENIED", "MEDICAL_FILE", fmt.Sprintf("%d", file.ID), rec.HospitalID, "INTERCEPTED", "HIGH", c.ClientIP())
			c.JSON(http.StatusForbidden, model.Response{
				Code:    403,
				Message: "医疗附件调阅拦截 (403 Forbidden): 医技账号身份或所属机构状态异常，拒绝访问",
			})
			return nil, nil, nil, "", fmt.Errorf("technician access denied")
		}
		if hosp, hErr := repository.DefaultHospitalRepository.FindByID(techUser.HospitalID); hErr != nil || hosp == nil || hosp.Status == 0 {
			service.DefaultAuditService.Log(currentUserID, "TECHNICIAN_FILE_DENIED", "MEDICAL_FILE", fmt.Sprintf("%d", file.ID), techUser.HospitalID, "INTERCEPTED", "HIGH", c.ClientIP())
			c.JSON(http.StatusForbidden, model.Response{
				Code:    403,
				Message: "所属医疗机构已停用，暂停医技附件查阅",
			})
			return nil, nil, nil, "", fmt.Errorf("technician hospital disabled")
		}
		owned, ownErr := repository.DefaultExamOrderRepository.HasTechnicianOwnedFile(currentUserID, techUser.HospitalID, rec.ID, file.IPFSCID)
		if ownErr != nil || !owned {
			service.DefaultAuditService.Log(currentUserID, "TECHNICIAN_FILE_DENIED", "MEDICAL_FILE", fmt.Sprintf("%d", file.ID), techUser.HospitalID, "INTERCEPTED", "HIGH", c.ClientIP())
			c.JSON(http.StatusForbidden, model.Response{
				Code:    403,
				Message: "医疗附件调阅拦截 (403 Forbidden): 医技角色仅限查阅本院且由本人承接/回传的检查申请单关联附件",
			})
			return nil, nil, nil, "", fmt.Errorf("technician file whitelist denied")
		}
		auditAction := "TECHNICIAN_FILE_VIEW"
		if action == "DOWNLOAD" {
			auditAction = "TECHNICIAN_FILE_DOWNLOAD"
		}
		service.DefaultAuditService.Log(currentUserID, auditAction, "MEDICAL_FILE", fmt.Sprintf("%d", file.ID), techUser.HospitalID, "SUCCESS", "LOW", c.ClientIP())
	} else {
		decision, err := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
			UserID:      currentUserID,
			Role:        role,
			PatientID:   rec.PatientID,
			RecordID:    rec.ID,
			Action:      action,
			Purpose:     purpose,
			Source:      c.GetHeader("X-Source"),
			IPAddress:   c.ClientIP(),
			UserAgent:   c.Request.UserAgent(),
			IsEmergency: false,
		})
		if err != nil || decision == nil || !decision.Allowed {
			c.JSON(http.StatusForbidden, model.Response{
				Code:    403,
				Message: fmt.Sprintf("医疗附件调阅拦截 (403 Forbidden): %s", extractDenyReason(decision, err)),
				Data:    decision,
			})
			return nil, nil, nil, "", fmt.Errorf("access denied")
		}

		if role == "doctor" {
			service.DefaultAccessEngine.RecordSuccessfulAccess(currentUserID, rec.PatientID)
		}
	}

	var plainData []byte
	if file.IPFSCID != "" {
		data, decryptedHash, decErr := service.DefaultMedicalService.DecryptFileAndComputeHash(&rec, &file)
		if decErr != nil {
			if errors.Is(decErr, crypto.ErrKEKMismatch) {
				service.DefaultAuditService.Log(currentUserID, "FILE_KEK_MISMATCH", "RECORD", rec.RecordNo, rec.HospitalID, "FAILED", "MEDIUM", c.ClientIP())
				c.JSON(http.StatusServiceUnavailable, model.Response{
					Code:    503,
					Message: "系统信封主密钥版本不匹配（可能处于密钥轮转过渡期），请联系管理员配置 AES_PREVIOUS_MASTER_KEY 或完成 DEK 重包装；该病历未被判定为篡改",
				})
				return nil, nil, nil, "", fmt.Errorf("attachment KEK mismatch: %w", decErr)
			}
			// SUP-07: 仅真正的 IPFS 节点网络不可达返回 503（绝不标 TAMPERED）；缺失/404/CID 篡改/DEK/GCM 失败一律 409 + TAMPERED
			if errors.Is(decErr, ipfs.ErrIPFSNodeUnavailable) {
				service.DefaultAuditService.Log(currentUserID, "FILE_STORAGE_UNAVAILABLE", "RECORD", rec.RecordNo, rec.HospitalID, "FAILED", "MEDIUM", c.ClientIP())
				c.JSON(http.StatusServiceUnavailable, model.Response{
					Code:    503,
					Message: "IPFS 分布式存储节点暂时不可达，附件暂不可访问，请稍后重试；该病历未被判定为篡改",
				})
				return nil, nil, nil, "", fmt.Errorf("ipfs unavailable: %w", decErr)
			}
			// 解密验签/DEK 解包/密文损坏均视为完整性受损，严禁静默降级为仿真预览或重定向
			_ = repository.DefaultMedicalRepository.UpdateIntegrityStatus(rec.ID, "TAMPERED")
			service.DefaultAuditService.Log(currentUserID, "FILE_INTEGRITY_FAILED", "RECORD", rec.RecordNo, rec.HospitalID, "INTERCEPTED", "HIGH", c.ClientIP())
			c.JSON(http.StatusConflict, model.Response{
				Code:    409,
				Message: fmt.Sprintf("安全拦截：附件密文块拉取或 AES-256-GCM 认证标签校验失败，文件可能已遭篡改或损坏 (%v)", decErr),
			})
			return nil, nil, nil, "", fmt.Errorf("attachment integrity check failed: %w", decErr)
		} else {
			if file.FileHash != "" && decryptedHash != file.FileHash {
				_ = repository.DefaultMedicalRepository.UpdateIntegrityStatus(rec.ID, "TAMPERED")
				service.DefaultAuditService.Log(currentUserID, "FILE_HASH_MISMATCH", "RECORD", rec.RecordNo, rec.HospitalID, "INTERCEPTED", "HIGH", c.ClientIP())
				c.JSON(http.StatusConflict, model.Response{
					Code:    409,
					Message: "安全拦截：附件解密明文 SHA-256 指纹与登记指纹不匹配，附件可能已遭替换",
				})
				return nil, nil, nil, "", fmt.Errorf("attachment hash mismatch")
			}
			plainData = data
		}
	}

	ext := strings.ToLower(file.FileType)
	contentType := "application/octet-stream"
	switch ext {
	case "png":
		contentType = "image/png"
	case "jpg", "jpeg":
		contentType = "image/jpeg"
	case "gif":
		contentType = "image/gif"
	case "webp":
		contentType = "image/webp"
	case "svg":
		contentType = "image/svg+xml"
	case "pdf":
		contentType = "application/pdf"
	}

	return &file, &rec, plainData, contentType, nil
}

// ViewMedicalFile 查阅病历附件或影像（支持图片/PDF在线预览，从 IPFS 拉取并在内存中动态流式解密，零磁盘落地）
func (ctrl *MedicalController) ViewMedicalFile(c *gin.Context) {
	file, _, plainData, contentType, err := ctrl.retrieveAndDecryptMedicalFile(c, "VIEW")
	if err != nil {
		return
	}

	if len(plainData) > 0 {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Content-Security-Policy", "sandbox")
		lowerCT := strings.ToLower(strings.TrimSpace(contentType))
		if strings.Contains(lowerCT, "svg") || strings.Contains(lowerCT, "html") || strings.Contains(lowerCT, "javascript") {
			c.Header("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.QueryEscape(file.FileName)))
			c.Data(http.StatusOK, "application/octet-stream", plainData)
			return
		}
		c.Header("Content-Disposition", fmt.Sprintf("inline; filename*=UTF-8''%s", url.QueryEscape(file.FileName)))
		c.Data(http.StatusOK, contentType, plainData)
		return
	}

	// 密文未就绪或初始模板记录时，以医学切片/报告动态流式渲染兜底
	ctrl.serveMockMedicalImage(c, file)
}

// DownloadMedicalFile 下载病历附件 (内存动态解密流式传输)
func (ctrl *MedicalController) DownloadMedicalFile(c *gin.Context) {
	file, rec, plainData, _, err := ctrl.retrieveAndDecryptMedicalFile(c, "DOWNLOAD")
	if err != nil {
		return
	}

	if len(plainData) > 0 {
		encodedFileName := url.QueryEscape(file.FileName)
		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"; filename*=UTF-8''%s", encodedFileName, encodedFileName))
		c.Header("Content-Type", "application/octet-stream")
		c.Data(http.StatusOK, "application/octet-stream", plainData)
		return
	}

	if rec != nil && rec.ID > 0 {
		ctrl.serveRecordAttestationPDF(c, c.GetUint64("user_id"), c.GetString("role"), *rec, false)
		return
	}
	ctrl.serveMockMedicalImage(c, file)
}

func (ctrl *MedicalController) serveMockMedicalImage(c *gin.Context, file *model.MedicalFile) {
	var rec model.MedicalRecord
	if file.RecordID > 0 {
		if r, err := repository.DefaultMedicalRepository.FindRecordByID(file.RecordID); err == nil && r != nil {
			rec = *r
		}
	}
	verifyColor := "#b45309"
	verifyBg := "#fef3c7"
	verifyBorder := "#fcd34d"
	verifyText := "未锚定或待核验（当前无链下原始影像附件实体，仅展示结构化元数据）"
	if rec.ID > 0 && service.DefaultMedicalService != nil {
		service.DefaultMedicalService.VerifyRecord(&rec)
		if rec.IsTampered {
			c.JSON(http.StatusConflict, model.Response{
				Code:    409,
				Message: fmt.Sprintf("安全拦截：关联病历未通过防篡改校验，禁止渲染存证预览卡片 (%s)", rec.TamperReason),
			})
			return
		}
		if rec.Verified {
			verifyColor = "#047857"
			verifyBg = "#ecfdf5"
			verifyBorder = "#6ee7b7"
			if rec.FabricTxID != "" {
				verifyText = fmt.Sprintf("已锚定 Fabric 链上交易 · 摘要校验通过 (区块 #%d)", rec.BlockHeight)
			} else {
				verifyText = "账本结构化摘要校验：通过（待同步链上交易号）"
			}
		}
	}

	recordNo := rec.RecordNo
	if recordNo == "" {
		recordNo = "未关联病历单号"
	}
	fileName := file.FileName
	if fileName == "" {
		fileName = "无原始附件"
	}
	fileType := strings.ToUpper(strings.TrimSpace(file.FileType))
	if fileType == "" {
		fileType = "STRUCTURED"
	}
	diag := strings.TrimSpace(rec.Diagnosis)
	if diag == "" {
		diag = "待确诊"
	}
	if diagRunes := []rune(diag); len(diagRunes) > 38 {
		diag = string(diagRunes[:38]) + "..."
	}
	vitals := strings.TrimSpace(rec.VitalSigns)
	if vitals == "" {
		vitals = "未录入"
	}
	if vRunes := []rune(vitals); len(vRunes) > 52 {
		vitals = string(vRunes[:52]) + "..."
	}
	cidText := strings.TrimSpace(file.IPFSCID)
	if cidText == "" {
		cidText = "无链下附件"
	}
	hashText := strings.TrimSpace(file.FileHash)
	if hashText == "" {
		hashText = "无附件哈希"
	}
	txText := strings.TrimSpace(rec.FabricTxID)
	if txText == "" {
		txText = "待上链同步"
	}

	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="900" height="540" viewBox="0 0 900 540">
  <rect width="900" height="540" fill="#f8fafc" />
  <rect x="24" y="24" width="852" height="492" rx="12" fill="#ffffff" stroke="#cbd5e1" stroke-width="1.5" />

  <!-- 头部说明 -->
  <rect x="24" y="24" width="852" height="84" rx="12" fill="#f1f5f9" />
  <rect x="24" y="92" width="852" height="16" fill="#f1f5f9" />
  <line x1="24" y1="108" x2="876" y2="108" stroke="#e2e8f0" stroke-width="1" />
  <text x="52" y="60" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="20" font-weight="bold" fill="#0f172a">结构化病历存证元数据预览</text>
  <text x="52" y="86" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#475569">当前档案无链下原始影像附件实体，以下展示真实数据库与链上存证元数据</text>
  <rect x="740" y="46" width="108" height="30" rx="6" fill="#e2e8f0" />
  <text x="794" y="66" text-anchor="middle" font-family="monospace" font-size="12" font-weight="bold" fill="#334155">%s</text>

  <!-- 真实临床与附件元数据 -->
  <text x="52" y="152" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#64748b">病历单号 (RecordNo)</text>
  <text x="230" y="152" font-family="monospace" font-size="14" font-weight="bold" fill="#0f172a">%s</text>
  <line x1="52" y1="168" x2="848" y2="168" stroke="#f1f5f9" stroke-width="1" />

  <text x="52" y="198" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#64748b">附件名称 (FileName)</text>
  <text x="230" y="198" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="14" fill="#1e293b">%s</text>
  <line x1="52" y1="214" x2="848" y2="214" stroke="#f1f5f9" stroke-width="1" />

  <text x="52" y="244" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#64748b">临床确诊 (Diagnosis)</text>
  <text x="230" y="244" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="14" font-weight="bold" fill="#0f172a">%s</text>
  <line x1="52" y1="260" x2="848" y2="260" stroke="#f1f5f9" stroke-width="1" />

  <text x="52" y="290" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#64748b">生命体征 (VitalSigns)</text>
  <text x="230" y="290" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#334155">%s</text>
  <line x1="52" y1="306" x2="848" y2="306" stroke="#f1f5f9" stroke-width="1" />

  <text x="52" y="336" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#64748b">IPFS 密文 CID</text>
  <text x="230" y="336" font-family="monospace" font-size="12" fill="#475569">%s</text>
  <line x1="52" y1="352" x2="848" y2="352" stroke="#f1f5f9" stroke-width="1" />

  <text x="52" y="382" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#64748b">文件 SHA-256</text>
  <text x="230" y="382" font-family="monospace" font-size="12" fill="#475569">%s</text>
  <line x1="52" y1="398" x2="848" y2="398" stroke="#f1f5f9" stroke-width="1" />

  <text x="52" y="428" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#64748b">Fabric 交易哈希</text>
  <text x="230" y="428" font-family="monospace" font-size="12" fill="#475569">%s</text>

  <!-- 底部真实存证校验状态栏 -->
  <rect x="52" y="452" width="796" height="44" rx="8" fill="%s" stroke="%s" stroke-width="1" />
  <text x="72" y="479" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" font-weight="bold" fill="%s">%s</text>
</svg>`,
		html.EscapeString(fileType),
		html.EscapeString(recordNo),
		html.EscapeString(fileName),
		html.EscapeString(diag),
		html.EscapeString(vitals),
		html.EscapeString(cidText),
		html.EscapeString(hashText),
		html.EscapeString(txText),
		verifyBg, verifyBorder, verifyColor, html.EscapeString(verifyText),
	)

	encodedSvgName := url.QueryEscape(file.FileName + ".svg")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "sandbox")
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Type", "image/svg+xml; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf("inline; filename=\"%s\"; filename*=UTF-8''%s", encodedSvgName, encodedSvgName))
	c.Data(http.StatusOK, "image/svg+xml; charset=utf-8", []byte(svg))
}

// GetPatientInfectionRisks 查询患者高危传染病及医护安全威胁分析
func (ctrl *MedicalController) GetPatientInfectionRisks(c *gin.Context) {
	patientIDStr := c.Param("id")
	patientID, err := strconv.ParseUint(patientIDStr, 10, 64)
	if err != nil || patientID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的患者ID"})
		return
	}

	currentUserID := c.GetUint64("user_id")
	role := c.GetString("role")
	var caller *model.User
	if currentUserID > 0 {
		u, uErr := repository.DefaultUserRepository.FindByID(currentUserID)
		if uErr != nil || u == nil || u.Status == "DISABLED" {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "账号已被停用或不存在，禁止访问"})
			return
		}
		caller = u
		role = u.Role
		if service.IsTechAccount(*u) {
			role = "technician"
		}
	}

	// 身份校验：仅允许临床 doctor 或患者本人访问；admin、supervisor、technician 与非本人患者一律返回 403 Forbidden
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
		if isCallerHospitalDisabled(currentUserID, hID) {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "所属医疗机构已停用，暂停传染病风险预检与调阅"})
			return
		}
	}

	// 若调用者为医生，必须按其实际已授权病历集合 (authSet) 计算风险，严禁穿透暴露患者外院 PRIVATE 锁定的私密病名与单号
	if role == "doctor" {
		authSet, authErr := service.DefaultMedicalService.GetAuthorizedRecordIDsForDoctor(patientID, currentUserID)
		if authErr != nil {
			c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "核验病历授权范围失败，请稍后重试"})
			return
		}
		if len(authSet) == 0 {
			// WP-07: 分级脱敏响应——预授权急诊分诊医生不再被 403 硬阻断，改为返回脱敏职业暴露防护等级，
			// 既保护医护人员免遭针刺伤职业暴露，又保守患者具体病原学诊断隐私 (不泄露 HIV/梅毒等病名)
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
				Diseases:        nil,
				Precautions:     nil,
				ProtectionGear:  nil,
				EmergencySteps:  nil,
				DetectedFrom:    nil,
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
	recordIDStr := c.Param("id")
	recordID, err := strconv.ParseUint(recordIDStr, 10, 64)
	if err != nil || recordID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的病历ID"})
		return
	}

	currentUserID := c.GetUint64("user_id")
	role := c.GetString("role")
	var caller *model.User
	if currentUserID > 0 {
		u, uErr := repository.DefaultUserRepository.FindByID(currentUserID)
		if uErr != nil || u == nil || u.Status == "DISABLED" {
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
		c.JSON(http.StatusForbidden, model.Response{
			Code:    403,
			Message: "治理/管理或医技权限与临床病原学数据分离，禁止访问病历高危传染病临床明细",
		})
		return
	}
	if role == "doctor" {
		var hID uint64
		if caller != nil {
			hID = caller.HospitalID
		}
		if isCallerHospitalDisabled(currentUserID, hID) {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "所属医疗机构已停用，暂停传染病风险查询"})
			return
		}
	}

	recPtr, err := repository.DefaultMedicalRepository.FindRecordByID(recordID)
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

	alert := service.GetInfectionService().EvaluateDirectText(req.Text)
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "success", Data: alert})
}

// DiagnosticAssist 医生工作台：AI 跨期病历关联辅助诊断与鉴别分析
func (ctrl *MedicalController) DiagnosticAssist(c *gin.Context) {
	currentUserID := c.GetUint64("user_id")
	role := c.GetString("role")
	var caller *model.User
	if currentUserID > 0 {
		u, uErr := repository.DefaultUserRepository.FindByID(currentUserID)
		if uErr != nil || u == nil || u.Status == "DISABLED" {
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
	if caller != nil && isCallerHospitalDisabled(currentUserID, caller.HospitalID) {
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
