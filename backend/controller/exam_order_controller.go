package controller

import (
	"errors"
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

// ListExamOrders 查询医技检查申请单列表 (严格限制只能查询本院检查单，禁止跨院调取)
func (ctrl *MedicalController) ListExamOrders(c *gin.Context) {
	status := c.Query("status")
	patientID, _ := strconv.ParseUint(c.Query("patient_id"), 10, 64)

	role := c.GetString("role")
	userHospID := c.GetUint64("hospital_id")
	userID := c.GetUint64("user_id")

	var liveCaller *model.User
	if userID > 0 {
		caller, uErr := service.ResolveLiveCaller(userID)
		if uErr != nil || caller == nil {
			respondError(c, http.StatusForbidden, 403, "账号已被停用或不存在，禁止调取检查申请单")
			return
		}
		liveCaller = caller
		role = caller.Role
		userHospID = caller.HospitalID
	}

	if role == "admin" {
		service.DefaultAuditService.Log(userID, "LIST_EXAM_ORDERS_BLOCKED", "EXAM_ORDER", "LIST", userHospID, "INTERCEPTED", "HIGH", c.ClientIP())
		respondError(c, http.StatusForbidden, 403, "系统管理权限与临床数据分离：禁止系统管理员查阅医技检查申请单与结果")
		return
	}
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

	if (role == "doctor" || role == "technician") && service.IsHospitalDisabledByID(hospitalID) {
		respondError(c, http.StatusForbidden, 403, "所属医疗机构已停用，暂停医技检查单调阅")
		return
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

	if isTechCaller {
		for i := range list {
			list[i].PatientChiefComplaint = ""
			list[i].PatientInitialDiagnosis = ""
			list[i].PatientDiagnosticBasis = ""
			list[i].PatientVitalSigns = ""
		}
	}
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

	u, uErr := service.ResolveLiveCaller(userID)
	if uErr != nil || u == nil {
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

	orderPtr, err := service.FindExamOrderByID(orderID)
	if err != nil || orderPtr == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "检查申请单不存在"})
		return
	}
	if (u.Role != "doctor" && u.Role != "technician") || u.HospitalID == 0 || orderPtr.HospitalID != u.HospitalID {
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

	u, uErr := service.ResolveLiveCaller(userID)
	if uErr != nil || u == nil {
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

	orderPtr, err := service.FindExamOrderByID(orderID)
	if err != nil || orderPtr == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "检查申请单不存在"})
		return
	}
	if (u.Role != "doctor" && u.Role != "technician") || u.HospitalID == 0 || orderPtr.HospitalID != u.HospitalID {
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
		TechnicianName: userName,
		ExamResult:     c.PostForm("exam_result"),
		ExamConclusion: c.PostForm("exam_conclusion"),
		FileName:       fileName,
		FileType:       fileType,
		FileData:       fileBytes,
		FileTitle:      strings.TrimSpace(c.PostForm("file_title")),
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
