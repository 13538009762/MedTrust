package controller

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
	"medtrust-backend/service"
)

type EmergencyBatchAccessDTO struct {
	PatientID       uint64   `json:"patient_id" binding:"required"`
	RecordIDs       []uint64 `json:"record_ids"`
	EmergencyReason string   `json:"emergency_reason" binding:"required"`
	Description     string   `json:"description" binding:"required"`
	DoctorConfirmed bool     `json:"doctor_confirmed" binding:"required"`
}

func (ctrl *AccessController) EmergencyBatchAccess(c *gin.Context) {
	var req EmergencyBatchAccessDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误：请勾选医生法定免责声明并提供抢救原由"})
		return
	}
	res := service.DefaultEmergencyService.ExecuteEmergencyBatchAccess(service.EmergencyBatchInput{
		DoctorID:        c.GetUint64("user_id"),
		PatientID:       req.PatientID,
		RecordIDs:       req.RecordIDs,
		EmergencyReason: req.EmergencyReason,
		Description:     req.Description,
		DoctorConfirmed: req.DoctorConfirmed,
		ClientIP:        c.ClientIP(),
		UserAgent:       c.Request.UserAgent(),
	})

	var data interface{}
	if res.HTTPStatus == http.StatusOK {
		data = gin.H{
			"batch_no":                 res.BatchNo,
			"unlocked_count":           len(res.Events),
			"skipped_accessible_count": res.SkippedAccessibleCount,
			"intercepted_count":        res.InterceptedCount,
			"events":                   res.Events,
		}
	} else if res.HTTPStatus == http.StatusForbidden && res.InterceptedCount > 0 {
		data = gin.H{
			"unlocked_count":           0,
			"intercepted_count":        res.InterceptedCount,
			"skipped_accessible_count": res.SkippedAccessibleCount,
			"events":                   res.Events,
		}
	} else if res.HTTPStatus == http.StatusTooManyRequests && res.CooldownCount > 0 {
		data = gin.H{
			"unlocked_count":           0,
			"cooldown_count":           res.CooldownCount,
			"skipped_accessible_count": res.SkippedAccessibleCount,
			"events":                   res.Events,
		}
	} else if res.HTTPStatus == http.StatusConflict {
		data = gin.H{
			"unlocked_count":           0,
			"skipped_accessible_count": res.SkippedAccessibleCount,
			"intercepted_count":        0,
			"events":                   res.Events,
		}
	} else if res.HTTPStatus == http.StatusBadRequest && res.Events == nil && res.Message == "未能解锁任何符合条件的病历，请核查目标档案状态后重试" {
		data = gin.H{"unlocked_count": 0, "events": res.Events}
	}
	c.JSON(res.HTTPStatus, model.Response{Code: res.HTTPStatus, Message: res.Message, Data: data})
}

type BreakGlassRequest struct {
	RecordID        uint64      `json:"record_id"`
	EmergencyReason string      `json:"emergency_reason"`
	Description     string      `json:"description"`
	DoctorConfirmed interface{} `json:"doctor_confirmed"`
}

func formatEmergencyEventResponse(ev *model.EmergencyAccessEvent, rec *model.MedicalRecord) gin.H {
	return gin.H{
		"id":                 ev.ID,
		"event_no":           ev.EventNo,
		"batch_no":           ev.BatchNo,
		"doctor_id":          ev.DoctorID,
		"patient_id":         ev.PatientID,
		"record_id":          ev.RecordID,
		"source_hospital_id": ev.SourceHospitalID,
		"target_hospital_id": ev.TargetHospitalID,
		"emergency_reason":   ev.EmergencyReason,
		"description":        ev.Description,
		"doctor_confirmed":   ev.DoctorConfirmed,
		"patient_feedback":   ev.PatientFeedback,
		"patient_comment":    ev.PatientComment,
		"audit_status":       ev.AuditStatus,
		"supervisor_id":      ev.SupervisorID,
		"audit_comment":      ev.AuditComment,
		"fabric_tx_id":       ev.FabricTxID,
		"created_at":         ev.CreatedAt,
		"updated_at":         ev.UpdatedAt,
		"event":              *ev,
		"record":             rec,
	}
}

func (ctrl *AccessController) BreakGlass(c *gin.Context) {
	var req BreakGlassRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "必须如实填写抢救说明并勾选临床法律责任免责声明"})
		return
	}

	isConfirmed := false
	switch v := req.DoctorConfirmed.(type) {
	case bool:
		isConfirmed = v
	case float64:
		isConfirmed = (v == 1)
	case int:
		isConfirmed = (v == 1)
	case string:
		isConfirmed = (v == "1" || strings.EqualFold(v, "true"))
	}

	trimmedReason := strings.TrimSpace(req.EmergencyReason)
	trimmedDesc := strings.TrimSpace(req.Description)
	if !isConfirmed || req.RecordID == 0 || trimmedReason == "" || len([]rune(trimmedDesc)) < 15 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "必须如实填写至少 15 字的抢救说明并勾选临床法律责任免责声明"})
		return
	}

	res := service.DefaultEmergencyService.ExecuteSingleBreakGlass(
		c.GetUint64("user_id"), req.RecordID, trimmedReason, trimmedDesc, isConfirmed, c.ClientIP(),
	)
	var data interface{}
	if res.Event != nil {
		data = formatEmergencyEventResponse(res.Event, res.Record)
	} else if res.Decision != nil {
		data = res.Decision
	}
	c.JSON(res.HTTPStatus, model.Response{Code: res.HTTPStatus, Message: res.Message, Data: data})
}

type PatientFeedbackRequest struct {
	EventNo  string `json:"event_no"`
	Feedback string `json:"feedback"`
	Comment  string `json:"comment"`
}

func (ctrl *AccessController) PatientFeedback(c *gin.Context) {
	patientID := c.GetUint64("user_id")
	var req PatientFeedbackRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误: " + err.Error()})
		return
	}
	if req.EventNo == "" {
		req.EventNo = c.Param("event_no")
	}
	if req.EventNo == "" || req.Feedback == "" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误：缺少事件单号或反馈意见"})
		return
	}
	if err := service.DefaultEmergencyService.SubmitPatientFeedback(patientID, req.EventNo, req.Feedback, req.Comment, c.ClientIP()); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: err.Error()})
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "反馈已成功提交并归档"})
}
