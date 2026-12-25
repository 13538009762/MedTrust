package service

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/pkg/sse"
	"medtrust-backend/repository"
)

// EmergencyBatchInput 急诊批量破窗输入
type EmergencyBatchInput struct {
	DoctorID        uint64
	PatientID       uint64
	RecordIDs       []uint64
	EmergencyReason string
	Description     string
	DoctorConfirmed bool
	ClientIP        string
	UserAgent       string
}

// EmergencyBatchResult 急诊批量破窗执行结果
type EmergencyBatchResult struct {
	HTTPStatus             int
	Message                string
	BatchNo                string
	Events                 []model.EmergencyAccessEvent
	SkippedAccessibleCount int
	InterceptedCount       int
	CooldownCount          int
}

// ExecuteEmergencyBatchAccess 编排批量急诊破窗（含医生状态拦截、异议冷却、逐份鉴权、批量 SSE 推送与审计）。
func (s *EmergencyService) ExecuteEmergencyBatchAccess(in EmergencyBatchInput) EmergencyBatchResult {
	if !in.DoctorConfirmed {
		return EmergencyBatchResult{HTTPStatus: 400, Message: "开启急诊破窗绿色通道必须经执业医生本人签署知情法律声明"}
	}
	trimmedReason := strings.TrimSpace(in.EmergencyReason)
	trimmedDesc := strings.TrimSpace(in.Description)
	if trimmedReason == "" {
		return EmergencyBatchResult{HTTPStatus: 400, Message: "请选择有效的急危重症抢救原因分类"}
	}
	if len([]rune(trimmedDesc)) < 15 {
		return EmergencyBatchResult{HTTPStatus: 400, Message: "抢救说明过于简略：请至少以 15 字如实描述患者危急体征与抢救必要性"}
	}

	patientPtr, err := repository.DefaultUserRepository.FindByID(in.PatientID)
	if err != nil || patientPtr == nil {
		return EmergencyBatchResult{HTTPStatus: 404, Message: "患者档案不存在"}
	}
	patient := *patientPtr

	var doctor model.User
	if d, err := repository.DefaultUserRepository.FindByID(in.DoctorID); err == nil && d != nil {
		doctor = *d
	}

	if doctor.Status == "RESTRICTED" || doctor.Status == "DISABLED" {
		DefaultAuditService.LogDetailed(AuditEntry{
			UserID:        in.DoctorID,
			OperationType: "EMERGENCY_BATCH_ACCESS",
			TargetType:    "PATIENT",
			TargetID:      patient.UserNo,
			HospitalID:    doctor.HospitalID,
			Result:        "INTERCEPTED",
			RiskLevel:     "CRITICAL",
			Reason:        "受惩戒限制状态医生尝试发起批量破窗，已被零信任网关拦截",
			IPAddress:     in.ClientIP,
			UserAgent:     in.UserAgent,
			Source:        "BREAK_GLASS",
		})
		return EmergencyBatchResult{HTTPStatus: 403, Message: "权限拦截：您的执业状态处于受限/停用状态，禁止发起紧急破窗调阅，如有异议请联系监管方申诉解除"}
	}

	if blocked, blkErr := repository.DefaultEmergencyRepository.HasRecentObjectedOrViolationEvent(in.DoctorID, in.PatientID, 0, time.Now().Add(-24*time.Hour)); blkErr != nil || blocked {
		DefaultAuditService.LogDetailed(AuditEntry{
			UserID:        in.DoctorID,
			OperationType: "EMERGENCY_BATCH_ACCESS",
			TargetType:    "PATIENT",
			TargetID:      patient.UserNo,
			HospitalID:    doctor.HospitalID,
			Result:        "INTERCEPTED",
			RiskLevel:     "HIGH",
			Reason:        ErrBreakGlassBlockedByObjection.Error(),
			IPAddress:     in.ClientIP,
			UserAgent:     in.UserAgent,
			Source:        "BREAK_GLASS",
		})
		return EmergencyBatchResult{HTTPStatus: 403, Message: ErrBreakGlassBlockedByObjection.Error()}
	}

	if recent, err := repository.DefaultEmergencyRepository.FindRecentByDoctorAndPatient(in.DoctorID, in.PatientID, time.Now().Add(-1*time.Hour)); err == nil && len(recent) > 0 {
		return EmergencyBatchResult{
			HTTPStatus: 429,
			Message:    "操作过于频繁：您在 1 小时内已对该患者执行过紧急破窗放行，急救窗口内请直接通过常规调阅通道 (GET /api/v1/medical-records/:id) 使用既有紧急授权读取病历",
		}
	}

	var records []model.MedicalRecord
	if len(in.RecordIDs) > 0 {
		records, _ = repository.DefaultMedicalRepository.FindRecordsByPatientAndIDs(in.PatientID, in.RecordIDs)
	} else {
		records, _ = repository.DefaultMedicalRepository.FindRecordsByPatient(in.PatientID)
	}
	if len(records) == 0 {
		return EmergencyBatchResult{HTTPStatus: 400, Message: "该患者名下暂无可解锁的就诊档案"}
	}

	batchNo := fmt.Sprintf("BG-BATCH-%s-%d", time.Now().Format("20060102150405"), in.DoctorID)
	var events []model.EmergencyAccessEvent
	var interceptedCount, skippedAccessibleCount, cooldownCount int
	for _, rec := range records {
		regDecision, regErr := DefaultAccessEngine.Evaluate(AccessRequest{
			UserID:      in.DoctorID,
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
		decision, evalErr := DefaultAccessEngine.EvaluateAccess(in.DoctorID, rec.PatientID, rec.ID, true)
		if evalErr != nil || decision == nil || !decision.Allowed {
			interceptedCount++
			continue
		}
		ev, err := s.SubmitEmergencyAccessWithBatch(
			in.DoctorID, rec.ID, trimmedReason, trimmedDesc, in.DoctorConfirmed, batchNo, in.ClientIP,
		)
		if err != nil {
			if errors.Is(err, ErrBreakGlassCooldown) {
				cooldownCount++
			} else if errors.Is(err, ErrBreakGlassBlockedByObjection) || errors.Is(err, ErrEncounterDoctorDisabled) {
				interceptedCount++
			}
			continue
		}
		if ev != nil {
			events = append(events, *ev)
		}
	}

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
		sse.Default.Publish(in.PatientID, sse.NotifyEvent{
			Type:    "break_glass",
			Title:   "紧急救治批量破窗访问通知",
			Message: summaryMsg,
			Payload: map[string]interface{}{
				"batch_no":   batchNo,
				"count":      len(events),
				"record_nos": recNos,
				"reason":     in.EmergencyReason,
				"batch":      true,
			},
		})
	}

	if interceptedCount > 0 {
		DefaultAuditService.LogDetailed(AuditEntry{
			UserID:        in.DoctorID,
			OperationType: "EMERGENCY_BATCH_ACCESS",
			TargetType:    "PATIENT",
			TargetID:      patient.UserNo,
			HospitalID:    doctor.HospitalID,
			Result:        "INTERCEPTED",
			RiskLevel:     "HIGH",
			Reason:        fmt.Sprintf("批量破窗中 %d 份病历被统一权限引擎拦截", interceptedCount),
			IPAddress:     in.ClientIP,
			UserAgent:     in.UserAgent,
			Source:        "BREAK_GLASS",
		})
	}

	if len(events) == 0 {
		if interceptedCount > 0 {
			return EmergencyBatchResult{
				HTTPStatus: 403, Message: "零信任网关拦截：目标病历均未满足紧急破窗准入策略",
				InterceptedCount: interceptedCount, SkippedAccessibleCount: skippedAccessibleCount, Events: events,
			}
		}
		if cooldownCount > 0 {
			return EmergencyBatchResult{
				HTTPStatus: 429, Message: "操作过于频繁：目标病历在 1 小时内均处于有效急诊破窗冷却期，请直接走常规调阅接口查阅",
				CooldownCount: cooldownCount, SkippedAccessibleCount: skippedAccessibleCount, Events: events,
			}
		}
		if skippedAccessibleCount > 0 {
			return EmergencyBatchResult{
				HTTPStatus: 409, Message: "该患者所有历史病历您均已具备合法访问权限，无需发起紧急破窗",
				SkippedAccessibleCount: skippedAccessibleCount, Events: events,
			}
		}
		return EmergencyBatchResult{HTTPStatus: 400, Message: "未能解锁任何符合条件的病历，请核查目标档案状态后重试", Events: events}
	}

	DefaultAuditService.Log(in.DoctorID, "EMERGENCY_BATCH_ACCESS", "PATIENT", patient.UserNo, doctor.HospitalID, "SUCCESS", "HIGH", in.ClientIP)
	return EmergencyBatchResult{
		HTTPStatus: 200,
		Message: fmt.Sprintf("【急诊绿色通道已放行】已成功对患者「%s」的 %d 份未授权病历执行紧急破窗调阅（已自动跳过 %d 份原具合法权限病历，另有 %d 份被权限引擎拦截），事件与区块链存证已实时固化至 Fabric 分布式账本！",
			patient.RealName, len(events), skippedAccessibleCount, interceptedCount),
		BatchNo:                batchNo,
		Events:                 events,
		SkippedAccessibleCount: skippedAccessibleCount,
		InterceptedCount:       interceptedCount,
	}
}

// BreakGlassSingleResult 单份破窗执行结果
type BreakGlassSingleResult struct {
	HTTPStatus int
	Message    string
	Event      *model.EmergencyAccessEvent
	Record     *model.MedicalRecord
	Decision   *AccessDecision
}

// ExecuteSingleBreakGlass 编排单份病历紧急破窗（含常规权限检查、冷却拦截、上链存证、病历解锁与患者推送）。
func (s *EmergencyService) ExecuteSingleBreakGlass(doctorID, recordID uint64, reason, desc string, confirmed bool, clientIP string) BreakGlassSingleResult {
	recPtr, err := repository.DefaultMedicalRepository.FindRecordByID(recordID)
	if err != nil || recPtr == nil {
		return BreakGlassSingleResult{HTTPStatus: 404, Message: "病历不存在"}
	}
	rec := *recPtr

	regDecision, regErr := DefaultAccessEngine.Evaluate(AccessRequest{
		UserID:      doctorID,
		Role:        "doctor",
		PatientID:   rec.PatientID,
		RecordID:    recordID,
		Action:      "VIEW",
		IsEmergency: false,
		DryRun:      true,
	})
	if regErr == nil && regDecision != nil && regDecision.Allowed {
		return BreakGlassSingleResult{
			HTTPStatus: 409,
			Message:    "您对该病历已具备合法访问权限，无需发起紧急破窗调阅，请直接走常规调阅接口读取病历",
			Decision:   regDecision,
		}
	}

	decision, _ := DefaultAccessEngine.EvaluateAccess(doctorID, rec.PatientID, recordID, true)
	if !decision.Allowed {
		return BreakGlassSingleResult{HTTPStatus: 403, Message: decision.Reason, Decision: decision}
	}

	oneHourAgo := time.Now().Add(-1 * time.Hour)
	if existingEvent, err := repository.DefaultEmergencyRepository.FindRecentActiveEvent(doctorID, rec.PatientID, recordID, oneHourAgo); err == nil && existingEvent != nil && existingEvent.ID > 0 {
		return BreakGlassSingleResult{
			HTTPStatus: 429,
			Message:    "该病历在 1 小时内已处于有效急救破窗授权状态：请勿重复发起破窗，直接通过常规调阅接口 GET /api/v1/medical-records/:id 使用既有紧急授权读取病历",
			Event:      existingEvent,
		}
	}

	event, err := s.SubmitEmergencyAccess(doctorID, recordID, reason, desc, confirmed, clientIP)
	if err != nil {
		switch {
		case errors.Is(err, ErrBreakGlassBlockedByObjection), errors.Is(err, ErrEncounterDoctorDisabled):
			return BreakGlassSingleResult{HTTPStatus: 403, Message: err.Error()}
		case errors.Is(err, ErrBreakGlassCooldown):
			return BreakGlassSingleResult{HTTPStatus: 429, Message: err.Error()}
		default:
			return BreakGlassSingleResult{HTTPStatus: 500, Message: err.Error()}
		}
	}

	fullRecord, _ := DefaultMedicalService.GetRecordByIDForCaller(recordID, doctorID, "doctor")
	sse.Default.Publish(rec.PatientID, sse.NotifyEvent{
		Type:    "break_glass",
		Title:   "紧急救治破窗访问通知",
		Message: fmt.Sprintf("急诊医生对您的病历（%s）执行了紧急抢救破窗调阅，事件已固化上链，请及时在知情面板核查", rec.RecordNo),
		Payload: map[string]interface{}{
			"record_id": rec.ID,
			"record_no": rec.RecordNo,
			"reason":    reason,
		},
	})
	return BreakGlassSingleResult{
		HTTPStatus: 200,
		Message:    "紧急访问申请已核准放行，生成待审核事件单并全量存证",
		Event:      event,
		Record:     fullRecord,
	}
}
