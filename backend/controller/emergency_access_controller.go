package controller

import (
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
	"medtrust-backend/pkg/sse"
	"medtrust-backend/repository"
	"medtrust-backend/service"
	"net/http"
	"strings"
	"time"
)

type EmergencyBatchAccessDTO struct {
	PatientID       uint64   `json:"patient_id" binding:"required"`
	RecordIDs       []uint64 `json:"record_ids"`                          // 可选，若为空则针对该患者所有病历
	EmergencyReason string   `json:"emergency_reason" binding:"required"` // RESCUE, COMA, CRITICAL, OTHER
	Description     string   `json:"description" binding:"required"`
	DoctorConfirmed bool     `json:"doctor_confirmed" binding:"required"`
}

// EmergencyBatchAccess 急救抢救场景：医生一键开启绿色通道/紧急破窗调阅该患者全部病历
func (ctrl *AccessController) EmergencyBatchAccess(c *gin.Context) {
	doctorID := c.GetUint64("user_id")
	var req EmergencyBatchAccessDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误：请勾选医生法定免责声明并提供抢救原由"})
		return
	}

	if !req.DoctorConfirmed {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "开启急诊破窗绿色通道必须经执业医生本人签署知情法律声明"})
		return
	}

	trimmedReason := strings.TrimSpace(req.EmergencyReason)
	trimmedDesc := strings.TrimSpace(req.Description)
	if trimmedReason == "" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "请选择有效的急危重症抢救原因分类"})
		return
	}
	// WP-01 / DOC-15: 强化抢救说明合理性校验，防止刷单式滥用与空白填充绕过
	if len([]rune(trimmedDesc)) < 15 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "抢救说明过于简略：请至少以 15 字如实描述患者危急体征与抢救必要性"})
		return
	}

	patientPtr, err := repository.DefaultUserRepository.FindByID(req.PatientID)
	if err != nil || patientPtr == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "患者档案不存在"})
		return
	}
	patient := *patientPtr

	var doctor model.User
	if d, err := repository.DefaultUserRepository.FindByID(doctorID); err == nil && d != nil {
		doctor = *d
	}

	// WP-01: 零信任守门——受惩戒 RESTRICTED 医生严禁发起批量破窗，立即拦截并落审计
	if doctor.Status == "RESTRICTED" || doctor.Status == "DISABLED" {
		service.DefaultAuditService.LogDetailed(service.AuditEntry{
			UserID:        doctorID,
			OperationType: "EMERGENCY_BATCH_ACCESS",
			TargetType:    "PATIENT",
			TargetID:      patient.UserNo,
			HospitalID:    doctor.HospitalID,
			Result:        "INTERCEPTED",
			RiskLevel:     "CRITICAL",
			Reason:        "受惩戒限制状态医生尝试发起批量破窗，已被零信任网关拦截",
			IPAddress:     c.ClientIP(),
			UserAgent:     c.Request.UserAgent(),
			Source:        "BREAK_GLASS",
		})
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限拦截：您的执业状态处于受限/停用状态，禁止发起紧急破窗调阅，如有异议请联系监管方申诉解除"})
		return
	}

	// Task 6: 24h 内已被患者异议 (OBJECTED) 或监管裁定违规 (CLOSED_VIOLATION) 严禁同医生重破窗
	if blocked, blkErr := repository.DefaultEmergencyRepository.HasRecentObjectedOrViolationEvent(doctorID, req.PatientID, 0, time.Now().Add(-24*time.Hour)); blkErr != nil || blocked {
		service.DefaultAuditService.LogDetailed(service.AuditEntry{
			UserID:        doctorID,
			OperationType: "EMERGENCY_BATCH_ACCESS",
			TargetType:    "PATIENT",
			TargetID:      patient.UserNo,
			HospitalID:    doctor.HospitalID,
			Result:        "INTERCEPTED",
			RiskLevel:     "HIGH",
			Reason:        service.ErrBreakGlassBlockedByObjection.Error(),
			IPAddress:     c.ClientIP(),
			UserAgent:     c.Request.UserAgent(),
			Source:        "BREAK_GLASS",
		})
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: service.ErrBreakGlassBlockedByObjection.Error()})
		return
	}

	// WP-01: (doctorID, patientID) 对级 1 小时冷却窗口，防止批量破窗刷单滥用
	if recent, err := repository.DefaultEmergencyRepository.FindRecentByDoctorAndPatient(doctorID, req.PatientID, time.Now().Add(-1*time.Hour)); err == nil && len(recent) > 0 {
		c.JSON(http.StatusTooManyRequests, model.Response{
			Code:    429,
			Message: "操作过于频繁：您在 1 小时内已对该患者执行过紧急破窗放行，急救窗口内请直接通过常规调阅通道 (GET /api/v1/medical-records/:id) 使用既有紧急授权读取病历",
		})
		return
	}

	var records []model.MedicalRecord
	if len(req.RecordIDs) > 0 {
		records, _ = repository.DefaultMedicalRepository.FindRecordsByPatientAndIDs(req.PatientID, req.RecordIDs)
	} else {
		records, _ = repository.DefaultMedicalRepository.FindRecordsByPatient(req.PatientID)
	}

	if len(records) == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "该患者名下暂无可解锁的就诊档案"})
		return
	}

	// DOC-11 + WP-01: 先按只读常规鉴权跳过医生已具合法访问权的病历，再逐份经统一权限引擎 Evaluate (IsEmergency=true) 核验，
	// 同批次所有破窗事件共享同一 batchNo，避免 1 次抢救多份病历误触发 >8 次短时高频预警。
	batchNo := fmt.Sprintf("BG-BATCH-%s-%d", time.Now().Format("20060102150405"), doctorID)
	var events []model.EmergencyAccessEvent
	var interceptedCount int
	var skippedAccessibleCount int
	var cooldownCount int
	for _, rec := range records {
		regDecision, regErr := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
			UserID:      doctorID,
			Role:        "doctor",
			PatientID:   rec.PatientID,
			RecordID:    rec.ID,
			Action:      "VIEW",
			IsEmergency: false,
			DryRun:      true,
		})
		if regErr == nil && regDecision != nil && regDecision.Allowed {
			skippedAccessibleCount++
			continue
		}

		decision, evalErr := service.DefaultAccessEngine.EvaluateAccess(doctorID, rec.PatientID, rec.ID, true)
		if evalErr != nil || decision == nil || !decision.Allowed {
			interceptedCount++
			continue
		}
		ev, err := service.DefaultEmergencyService.SubmitEmergencyAccessWithBatch(
			doctorID,
			rec.ID,
			trimmedReason,
			trimmedDesc,
			req.DoctorConfirmed,
			batchNo,
			c.ClientIP(),
		)
		if err != nil {
			if errors.Is(err, service.ErrBreakGlassCooldown) {
				cooldownCount++
			} else if errors.Is(err, service.ErrBreakGlassBlockedByObjection) || errors.Is(err, service.ErrEncounterDoctorDisabled) {
				interceptedCount++
			}
			continue
		}
		if ev != nil {
			events = append(events, *ev)
		}
	}

	// PAT-04: 批量破窗完成后在循环外聚合推送 1 条 SSE 通知给患者，避免 N 份病历刷屏轰炸
	if len(events) > 0 {
		recNos := make([]string, 0, len(events))
		for _, ev := range events {
			if ev.RecordID > 0 {
				if r, rErr := repository.DefaultMedicalRepository.FindRecordByID(ev.RecordID); rErr == nil && r != nil && r.RecordNo != "" {
					recNos = append(recNos, r.RecordNo)
				}
			}
		}
		summaryMsg := fmt.Sprintf("急诊医生通过批量绿色通道（批次号 %s）对您的 %d 份病历执行了紧急抢救破窗调阅，事件已固化上链，请及时在知情面板核查", batchNo, len(events))
		if len(recNos) == 1 {
			summaryMsg = fmt.Sprintf("急诊医生通过批量绿色通道（批次号 %s）对您的病历（%s）执行了紧急抢救破窗调阅，事件已固化上链，请及时在知情面板核查", batchNo, recNos[0])
		}
		sse.Default.Publish(req.PatientID, sse.NotifyEvent{
			Type:    "break_glass",
			Title:   "紧急救治批量破窗访问通知",
			Message: summaryMsg,
			Payload: map[string]interface{}{
				"batch_no":   batchNo,
				"count":      len(events),
				"record_nos": recNos,
				"reason":     req.EmergencyReason,
				"batch":      true,
			},
		})
	}

	if interceptedCount > 0 {
		service.DefaultAuditService.LogDetailed(service.AuditEntry{
			UserID:        doctorID,
			OperationType: "EMERGENCY_BATCH_ACCESS",
			TargetType:    "PATIENT",
			TargetID:      patient.UserNo,
			HospitalID:    doctor.HospitalID,
			Result:        "INTERCEPTED",
			RiskLevel:     "HIGH",
			Reason:        fmt.Sprintf("批量破窗中 %d 份病历被统一权限引擎拦截", interceptedCount),
			IPAddress:     c.ClientIP(),
			UserAgent:     c.Request.UserAgent(),
			Source:        "BREAK_GLASS",
		})
	}

	if len(events) == 0 {
		if interceptedCount > 0 {
			// 全部目标病历均被零信任引擎拦截：严格阻断，禁止落入下方虚假 SUCCESS 审计与 200 OK
			c.JSON(http.StatusForbidden, model.Response{
				Code:    403,
				Message: "零信任网关拦截：目标病历均未满足紧急破窗准入策略",
				Data: gin.H{
					"unlocked_count":           0,
					"intercepted_count":        interceptedCount,
					"skipped_accessible_count": skippedAccessibleCount,
					"events":                   events,
				},
			})
			return
		}
		if cooldownCount > 0 {
			c.JSON(http.StatusTooManyRequests, model.Response{
				Code:    429,
				Message: "操作过于频繁：目标病历在 1 小时内均处于有效急诊破窗冷却期，请直接走常规调阅接口查阅",
				Data: gin.H{
					"unlocked_count":           0,
					"cooldown_count":           cooldownCount,
					"skipped_accessible_count": skippedAccessibleCount,
					"events":                   events,
				},
			})
			return
		}
		if skippedAccessibleCount > 0 {
			c.JSON(http.StatusConflict, model.Response{
				Code:    409,
				Message: "该患者所有历史病历您均已具备合法访问权限，无需发起紧急破窗",
				Data: gin.H{
					"unlocked_count":           0,
					"skipped_accessible_count": skippedAccessibleCount,
					"intercepted_count":        0,
					"events":                   events,
				},
			})
			return
		}
		c.JSON(http.StatusBadRequest, model.Response{
			Code:    400,
			Message: "未能解锁任何符合条件的病历，请核查目标档案状态后重试",
			Data: gin.H{
				"unlocked_count": 0,
				"events":         events,
			},
		})
		return
	}

	service.DefaultAuditService.Log(doctorID, "EMERGENCY_BATCH_ACCESS", "PATIENT", patient.UserNo, doctor.HospitalID, "SUCCESS", "HIGH", c.ClientIP())

	c.JSON(http.StatusOK, model.Response{
		Code: 200,
		Message: fmt.Sprintf("【急诊绿色通道已放行】已成功对患者「%s」的 %d 份未授权病历执行紧急破窗调阅（已自动跳过 %d 份原具合法权限病历，另有 %d 份被权限引擎拦截），事件与区块链存证已实时固化至 Fabric 分布式账本！",
			patient.RealName, len(events), skippedAccessibleCount, interceptedCount),
		Data: gin.H{
			"batch_no":                 batchNo,
			"unlocked_count":           len(events),
			"skipped_accessible_count": skippedAccessibleCount,
			"intercepted_count":        interceptedCount,
			"events":                   events,
		},
	})
}

// ListPendingRequests 患者查询向自己发起的待处理调阅申请

type BreakGlassRequest struct {
	RecordID        uint64      `json:"record_id"`
	EmergencyReason string      `json:"emergency_reason"` // RESCUE, COMA, CRITICAL, OTHER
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

// BreakGlass 医生发起紧急抢救调阅
func (ctrl *AccessController) BreakGlass(c *gin.Context) {
	doctorID := c.GetUint64("user_id")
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

	recPtr, err := repository.DefaultMedicalRepository.FindRecordByID(req.RecordID)
	if err != nil || recPtr == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "病历不存在"})
		return
	}
	rec := *recPtr

	// 若医生已具备常规合法调阅权限，直接返回 409 指引走常规通道，避免制造虚假破窗事件
	regDecision, regErr := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
		UserID:      doctorID,
		Role:        "doctor",
		PatientID:   rec.PatientID,
		RecordID:    req.RecordID,
		Action:      "VIEW",
		IsEmergency: false,
		DryRun:      true,
	})
	if regErr == nil && regDecision != nil && regDecision.Allowed {
		c.JSON(http.StatusConflict, model.Response{
			Code:    409,
			Message: "您对该病历已具备合法访问权限，无需发起紧急破窗调阅，请直接走常规调阅接口读取病历",
			Data:    regDecision,
		})
		return
	}

	// 统一权限网关的前置核验 (医生身份、是否被处罚 RESTRICTED)
	decision, _ := service.DefaultAccessEngine.EvaluateAccess(doctorID, rec.PatientID, req.RecordID, true)
	if !decision.Allowed {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: decision.Reason, Data: decision})
		return
	}

	// 检查同一医生针对同一患者及病历在最近 1 小时内是否已经存在状态为有效/待审的紧急访问记录
	oneHourAgo := time.Now().Add(-1 * time.Hour)
	if existingEvent, err := repository.DefaultEmergencyRepository.FindRecentActiveEvent(doctorID, rec.PatientID, req.RecordID, oneHourAgo); err == nil && existingEvent != nil && existingEvent.ID > 0 {
		// WP-01: 同一病历重复破窗不再静默复用放行 (200)，显式返回 429 指引客户端改走常规调阅通道
		c.JSON(http.StatusTooManyRequests, model.Response{
			Code:    429,
			Message: "该病历在 1 小时内已处于有效急救破窗授权状态：请勿重复发起破窗，直接通过常规调阅接口 GET /api/v1/medical-records/:id 使用既有紧急授权读取病历",
			Data:    formatEmergencyEventResponse(existingEvent, nil),
		})
		return
	}

	// 生成事件单并上链
	event, err := service.DefaultEmergencyService.SubmitEmergencyAccess(doctorID, req.RecordID, trimmedReason, trimmedDesc, isConfirmed, c.ClientIP())
	if err != nil {
		switch {
		case errors.Is(err, service.ErrBreakGlassBlockedByObjection), errors.Is(err, service.ErrEncounterDoctorDisabled):
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: err.Error()})
		case errors.Is(err, service.ErrBreakGlassCooldown):
			c.JSON(http.StatusTooManyRequests, model.Response{Code: 429, Message: err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: err.Error()})
		}
		return
	}

	// 解密放行病历数据
	fullRecord, _ := service.DefaultMedicalService.GetRecordByIDForCaller(req.RecordID, doctorID, "doctor")

	// 通过 SSE 实时推送急救破窗知情通知给患者
	sse.Default.Publish(rec.PatientID, sse.NotifyEvent{
		Type:    "break_glass",
		Title:   "紧急救治破窗访问通知",
		Message: fmt.Sprintf("急诊医生对您的病历（%s）执行了紧急抢救破窗调阅，事件已固化上链，请及时在知情面板核查", rec.RecordNo),
		Payload: map[string]interface{}{
			"record_id": rec.ID,
			"record_no": rec.RecordNo,
			"reason":    req.EmergencyReason,
		},
	})

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "紧急访问申请已核准放行，生成待审核事件单并全量存证",
		Data:    formatEmergencyEventResponse(event, fullRecord),
	})
}

type PatientFeedbackRequest struct {
	EventNo  string `json:"event_no"`
	Feedback string `json:"feedback"` // CONFIRMED, OBJECTED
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
