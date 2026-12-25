package controller

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
	"medtrust-backend/pkg/security"
	"medtrust-backend/service"
)

type MedicalController struct{}

var DefaultMedicalController = &MedicalController{}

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
	patientID, _ := strconv.ParseUint(c.PostForm("patient_id"), 10, 64)
	if patientID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "缺少必要参数：患者ID"})
		return
	}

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
		DataType:         c.DefaultPostForm("data_type", "EMR"),
		OnsetTime:        c.PostForm("onset_time"),
		Duration:         c.PostForm("duration"),
		Symptoms:         c.PostForm("symptoms"),
		Etiology:         c.PostForm("etiology"),
		TreatmentPlan:    c.PostForm("treatment_plan"),
		VitalSigns:       c.PostForm("vital_signs"),
		Diagnosis:        c.PostForm("diagnosis"),
		FileName:         fileName,
		FileType:         fileType,
		FileData:         fileBytes,
		EncounterType:    c.DefaultPostForm("encounter_type", "OUTPATIENT"),
		DepartmentName:   c.DefaultPostForm("department_name", "综合门诊"),
		Status:           c.DefaultPostForm("status", "COMPLETED"),
		ChiefComplaint:   c.PostForm("chief_complaint"),
		PresentIllness:   c.PostForm("present_illness"),
		InitialDiagnosis: c.PostForm("initial_diagnosis"),
		DiagnosticBasis:  c.PostForm("diagnostic_basis"),
		NeedExam:         c.PostForm("need_exam") == "true" || c.PostForm("need_exam") == "1",
		ExamItems:        c.PostForm("exam_items"),
		ExamReason:       c.PostForm("exam_reason"),
		ExamResult:       c.PostForm("exam_result"),
		ExamDoctor:       c.PostForm("exam_doctor"),
		ExamTime:         c.PostForm("exam_time"),
		ClientIP:         c.ClientIP(),
		IdempotencyKey:   c.DefaultPostForm("idempotency_key", c.GetHeader("X-Idempotency-Key")),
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

	role := c.GetString("role")
	callerHospID := c.GetUint64("hospital_id")
	var liveCaller *model.User
	if currentUserID > 0 {
		u, err := service.ResolveLiveCaller(currentUserID)
		if err != nil {
			respondServiceError(c, err, http.StatusForbidden)
			return
		}
		liveCaller = u
		role = u.Role
		callerHospID = u.HospitalID
	}

	if role == "admin" {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限拦截 (403 Forbidden): 系统管理权限与临床数据分离，管理员严禁查阅患者病历列表"})
		return
	}
	if role == "technician" || (liveCaller != nil && service.IsTechAccount(*liveCaller)) {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限拦截 (403 Forbidden): 医技角色职责隔离，禁止查阅患者临床病历列表"})
		return
	}
	if role == "doctor" && service.IsCallerHospitalDisabled(currentUserID, callerHospID) {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "所属医疗机构已停用，暂停临床病历与患者目录调阅"})
		return
	}

	if onlyCross && excludeHospitalID == 0 && role == "doctor" {
		excludeHospitalID = callerHospID
	}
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

	list, err := service.DefaultMedicalService.GetRecords(patientID, doctorID, hospitalID, excludeHospitalID, currentUserID, onlyCrossAccessed, c.Query("keyword"), c.Query("data_type"), page, pageSize)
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

	recMeta, err := service.FindRecordSimpleByID(id)
	if err != nil || recMeta == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "记录不存在"})
		return
	}

	effectiveRole := role
	if currentUserID > 0 {
		caller, uErr := service.ResolveLiveCaller(currentUserID)
		if uErr != nil || caller == nil {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "账号状态异常或已停用，禁止查阅病历详情"})
			return
		}
		effectiveRole = caller.Role
		if service.IsTechAccount(*caller) {
			effectiveRole = "technician"
		}
	}

	if effectiveRole == "admin" {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限拦截 (403 Forbidden): 系统管理权限与临床数据分离，管理员严禁查阅患者病历详情"})
		return
	}
	if effectiveRole == "technician" {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限拦截 (403 Forbidden): 医技角色职责隔离，禁止查阅患者临床病历详情"})
		return
	}
	if effectiveRole == "patient" && recMeta.PatientID != currentUserID {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限拦截 (403 Forbidden): 水平越权拦截(IDOR)：禁止查阅非本人的就诊病历"})
		return
	}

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
	recPtr, err := service.FindRecordByID(id)
	if err != nil || recPtr == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "文件不存在"})
		return
	}
	rec := *recPtr

	currentUserID := c.GetUint64("user_id")
	role := c.GetString("role")
	if role == "technician" {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限拦截 (403 Forbidden): 医技角色职责隔离，禁止导出患者临床病历凭证"})
		return
	}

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

func (ctrl *MedicalController) serveRecordAttestationPDF(c *gin.Context, currentUserID uint64, role string, rec model.MedicalRecord, recordAccess bool) {
	res := service.BuildAttestationPDF(currentUserID, role, rec, recordAccess, c.ClientIP())
	if res.HTTPStatus != http.StatusOK {
		c.JSON(res.HTTPStatus, model.Response{Code: res.HTTPStatus, Message: res.Message, Data: res.Data})
		return
	}
	c.Header("Content-Disposition", service.EncodeAttachmentHeader("attachment", res.FileName))
	c.Header("Content-Type", "application/pdf")
	c.Data(http.StatusOK, "application/pdf", res.PDFBytes)
}
