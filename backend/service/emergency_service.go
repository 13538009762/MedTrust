package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/sse"
	"medtrust-backend/repository"
)

const numBreakGlassLockShards = 64

var breakGlassLockShards [numBreakGlassLockShards]sync.Mutex

func breakGlassMutex(doctorID, recordID uint64) *sync.Mutex {
	idx := (doctorID*31 + recordID) % numBreakGlassLockShards
	return &breakGlassLockShards[idx]
}

type EmergencyService struct{}

var DefaultEmergencyService = &EmergencyService{}

// SubmitEmergencyAccess 提交 Break-Glass 紧急访问申请并直接生成事件上链
func (s *EmergencyService) SubmitEmergencyAccess(doctorID, recordID uint64, reason, desc string, confirmed bool, clientIP ...string) (*model.EmergencyAccessEvent, error) {
	return s.SubmitEmergencyAccessWithBatch(doctorID, recordID, reason, desc, confirmed, "", clientIP...)
}

// SubmitEmergencyAccessWithBatch 提交 Break-Glass 紧急访问申请（支持可选 batchNo 标识同批次批量破窗）
func (s *EmergencyService) SubmitEmergencyAccessWithBatch(doctorID, recordID uint64, reason, desc string, confirmed bool, batchNo string, clientIP ...string) (*model.EmergencyAccessEvent, error) {
	ip := "SYSTEM_INTERNAL"
	if len(clientIP) > 0 && clientIP[0] != "" {
		ip = clientIP[0]
	}

	// 按 (doctorID, recordID) 分片互斥，关闭并发重复破窗与异议后重破窗 TOCTOU 竞态窗口
	mu := breakGlassMutex(doctorID, recordID)
	mu.Lock()
	defer mu.Unlock()

	doctorPtr, dbErr := repository.DefaultUserRepository.FindByID(doctorID)
	if dbErr != nil {
		return nil, fmt.Errorf("医生不存在: %w", dbErr)
	}
	var doctor model.User
	if doctorPtr != nil {
		doctor = *doctorPtr
	}
	if doctor.Role != "doctor" || IsTechAccount(doctor) || doctor.Status == "DISABLED" || doctor.Status == "RESTRICTED" {
		return nil, ErrEncounterDoctorDisabled
	}

	recordPtr, recErr := repository.DefaultMedicalRepository.FindRecordByID(recordID)
	if recErr != nil {
		return nil, fmt.Errorf("病历不存在: %w", recErr)
	}
	var record model.MedicalRecord
	if recordPtr != nil {
		record = *recordPtr
	}

	now := time.Now()
	// 硬拦截：24h 内已被患者异议 (OBJECTED) 或监管裁定违规 (CLOSED_VIOLATION) 时严禁同医生重破窗
	blocked, blkErr := repository.DefaultEmergencyRepository.HasRecentObjectedOrViolationEvent(doctorID, record.PatientID, recordID, now.Add(-24*time.Hour))
	if blkErr != nil {
		return nil, fmt.Errorf("核查历史破窗异议记录失败: %w", blkErr)
	}
	if blocked {
		DefaultAuditService.Log(doctorID, "BREAK_GLASS_BLOCKED_OBJECTION", "RECORD", record.RecordNo, doctor.HospitalID, "INTERCEPTED", "HIGH", ip)
		return nil, ErrBreakGlassBlockedByObjection
	}
	// 并发互斥下的 1h 同病历冷却检查，防止多协程同时穿透外层检查重复生成破窗单
	if existing, existErr := repository.DefaultEmergencyRepository.FindRecentActiveEvent(doctorID, record.PatientID, recordID, now.Add(-1*time.Hour)); existErr == nil && existing != nil && existing.ID > 0 {
		return nil, ErrBreakGlassCooldown
	}

	// 生成事件单号并锚定破窗事件 + 24小时临时应急授权凭证上链（保证后续患者撤销时链码端 AUTH_EMG* 条目存在）
	randBytes := make([]byte, 6)
	if _, err := rand.Read(randBytes); err != nil {
		return nil, fmt.Errorf("生成破窗事件单号随机熵失败: %w", err)
	}
	eventNo := fmt.Sprintf("EA%s%s", now.Format("20060102"), hex.EncodeToString(randBytes))
	authNo := fmt.Sprintf("AUTH_EMG%s%s", now.Format("20060102"), hex.EncodeToString(randBytes))
	startTime := now
	endTime := now.Add(24 * time.Hour)

	// DB 先行原子提交事件单与 24h 临时应急授权，再提交链上存证并回填真实 TxID（严禁将事件 TxID 冒充授权 TxID）
	event := model.EmergencyAccessEvent{
		EventNo:          eventNo,
		BatchNo:          batchNo,
		DoctorID:         doctorID,
		PatientID:        record.PatientID,
		RecordID:         recordID,
		SourceHospitalID: doctor.HospitalID,
		TargetHospitalID: record.HospitalID,
		EmergencyReason:  reason,
		Description:      desc,
		DoctorConfirmed:  1,
		PatientFeedback:  "PENDING",
		AuditStatus:      "PENDING_AUDIT",
		CreatedAt:        now,
		UpdatedAt:        now,
	}

	// 自动生成 24 小时紧急破窗临时通行授权，确保急救期间及随诊期间直接放行，重启服务依然生效
	emgAuth := model.Authorization{
		AuthNo:         authNo,
		PatientID:      record.PatientID,
		AuthTargetType: "DOCTOR",
		AuthTargetID:   doctorID,
		ScopeType:      "SINGLE",
		RecordID:       recordID,
		StartTime:      startTime,
		EndTime:        endTime,
		Status:         "ACTIVE",
		CreatedAt:      now,
	}

	// WP-10: 事件单与 24 小时临时绿色通道授权必须包裹在同一本地事务中，保证原子性
	if err := repository.Transaction(func(tx *repository.TxRunner) error {
		if err := tx.Create(&event); err != nil {
			return err
		}
		return tx.Create(&emgAuth)
	}); err != nil {
		return nil, err
	}

	// 上链存证 (WP-10: 失败自动登记补偿队列，而非硬失败中断急救流程)
	eventPayload := map[string]interface{}{
		"event_no":    eventNo,
		"doctor_id":   fmt.Sprintf("%d", doctorID),
		"patient_id":  fmt.Sprintf("%d", record.PatientID),
		"record_id":   fmt.Sprintf("%d", recordID),
		"hospital_id": fmt.Sprintf("%d", doctor.HospitalID),
		"reason":      reason,
		"description": desc,
		"timestamp":   now.Format(time.RFC3339),
		"status":      "PENDING_AUDIT",
	}
	if batchNo != "" {
		eventPayload["batch_no"] = batchNo
	}
	txID, _, cErr := CommitAssetWithCompensation("EMERGENCY_ACCESS", eventNo, eventPayload)
	if cErr != nil {
		// 修复 5：破窗事件已落库（急救不中断），但链上凭证缺失必须显式审计，禁止静默
		AuditChainAnchoringPending(doctorID, "BREAK_GLASS_ANCHOR_PENDING", "EVENT", eventNo, doctor.HospitalID, cErr)
	} else if txID != "" {
		event.FabricTxID = txID
		_ = repository.DefaultEmergencyRepository.UpdateEventFields(event.ID, map[string]interface{}{
			"fabric_tx_id": txID,
			"updated_at":   time.Now(),
		})
	}

	authTxID, _, authChainErr := CommitAssetWithCompensation("AUTHORIZATION", authNo, map[string]interface{}{
		"auth_no":     authNo,
		"patient_id":  record.PatientID,
		"target_type": "DOCTOR",
		"target_id":   doctorID,
		"hospital_id": doctor.HospitalID,
		"scope":       "SINGLE",
		"record_id":   recordID,
		"expire_time": endTime.Format(time.RFC3339),
		"status":      "ACTIVE",
		"timestamp":   now.Format(time.RFC3339),
	})
	if authChainErr != nil {
		AuditChainAnchoringPending(doctorID, "BREAK_GLASS_AUTH_ANCHOR_PENDING", "AUTH", authNo, doctor.HospitalID, authChainErr)
	} else if authTxID != "" {
		emgAuth.FabricTxID = authTxID
		_ = repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(emgAuth.ID, map[string]interface{}{
			"fabric_tx_id": authTxID,
			"updated_at":   time.Now(),
		})
	}

	DefaultAuditService.Log(doctorID, "BREAK_GLASS", "EVENT", eventNo, doctor.HospitalID, "SUCCESS", "HIGH", ip)
	return &event, nil
}

// SubmitPatientFeedback 患者对紧急调阅做出知情确认或投诉（严格校验枚举与终态不可逆，OBJECTED 时同步 REVOKE_AUTH 上链）
func (s *EmergencyService) SubmitPatientFeedback(patientID uint64, eventNo, feedback, comment string, clientIP ...string) error {
	ip := "SYSTEM_INTERNAL"
	if len(clientIP) > 0 && clientIP[0] != "" {
		ip = clientIP[0]
	}

	feedback = strings.ToUpper(strings.TrimSpace(feedback))
	switch feedback {
	case "CONFIRMED", "OBJECTED":
	default:
		return fmt.Errorf("非法的患者反馈状态: %s（仅支持 CONFIRMED 或 OBJECTED）", feedback)
	}

	eventPtr, emgErr := repository.DefaultEmergencyRepository.FindByEventNo(eventNo)
	if emgErr != nil || eventPtr == nil || eventPtr.PatientID != patientID {
		return fmt.Errorf("未找到该紧急事件单或无权操作")
	}
	event := *eventPtr
	if event.PatientFeedback != "" && event.PatientFeedback != "PENDING" {
		return fmt.Errorf("该紧急事件单已完成患者反馈 (%s)，终态不可修改", event.PatientFeedback)
	}

	now := time.Now()
	updates := map[string]interface{}{
		"patient_feedback": feedback,
		"updated_at":       now,
	}
	if comment != "" {
		updates["patient_comment"] = comment
	}

	var revokedAuths []model.Authorization
	var reopenedEvents []model.EmergencyAccessEvent

	if err := repository.Transaction(func(tx *repository.TxRunner) error {
		// SUP-02 TOCTOU 防护：事务内对主事件施加 FOR UPDATE 排他锁后再核验状态与 AuditStatus
		var lockedEvent model.EmergencyAccessEvent
		if err := tx.FirstForUpdate(&lockedEvent, event.ID); err != nil {
			return fmt.Errorf("锁定紧急事件单失败: %w", err)
		}
		if lockedEvent.PatientID != patientID {
			return fmt.Errorf("未找到该紧急事件单或无权操作")
		}
		if lockedEvent.PatientFeedback != "" && lockedEvent.PatientFeedback != "PENDING" {
			return fmt.Errorf("该紧急事件单已完成患者反馈 (%s)，终态不可修改", lockedEvent.PatientFeedback)
		}

		// 条件 CAS：仅允许从 PENDING（或空初态）迁移到终态 CONFIRMED/OBJECTED
		rows, err := tx.Model(&model.EmergencyAccessEvent{}).
			Where("id = ? AND patient_id = ? AND (patient_feedback = 'PENDING' OR patient_feedback = '')", lockedEvent.ID, patientID).
			UpdatesRows(updates)
		if err != nil {
			return fmt.Errorf("更新事件反馈失败: %w", err)
		}
		if rows == 0 {
			return fmt.Errorf("该紧急事件单已完成患者反馈或无权操作，终态不可修改")
		}

		// SUP-02: 若监管已提前合规结案 (CLOSED_APPROVED)，基于锁定行判断并自动重开为 UNDER_INVESTIGATION
		if feedback == "OBJECTED" && lockedEvent.AuditStatus == "CLOSED_APPROVED" {
			if reRows, reErr := tx.Model(&model.EmergencyAccessEvent{}).
				Where("id = ? AND patient_id = ? AND audit_status = 'CLOSED_APPROVED'", lockedEvent.ID, patientID).
				UpdatesRows(map[string]interface{}{
					"audit_status": "UNDER_INVESTIGATION",
					"updated_at":   now,
				}); reErr != nil {
				return fmt.Errorf("重开已结案紧急事件单失败: %w", reErr)
			} else if reRows > 0 {
				reopenedEvents = append(reopenedEvents, lockedEvent)
			}
		}

		// PAT-04: 患者提出异议 (OBJECTED) 时，事务内加锁并整批级联标记同批次或 24h 内同医生-患者活跃破窗事件为 OBJECTED 并收回全部 AUTH_EMG*
		if feedback == "OBJECTED" {
			windowStart := now.Add(-24 * time.Hour)
			var siblings []model.EmergencyAccessEvent
			var sibErr error
			if lockedEvent.BatchNo != "" {
				sibErr = tx.WhereFindForUpdate(
					&siblings,
					"doctor_id = ? AND patient_id = ? AND event_no != ? AND (patient_feedback = 'PENDING' OR patient_feedback = '') AND (batch_no = ? OR created_at >= ?)",
					lockedEvent.DoctorID, lockedEvent.PatientID, lockedEvent.EventNo, lockedEvent.BatchNo, windowStart,
				)
			} else {
				sibErr = tx.WhereFindForUpdate(
					&siblings,
					"doctor_id = ? AND patient_id = ? AND event_no != ? AND (patient_feedback = 'PENDING' OR patient_feedback = '') AND created_at >= ?",
					lockedEvent.DoctorID, lockedEvent.PatientID, lockedEvent.EventNo, windowStart,
				)
			}
			if sibErr != nil {
				return fmt.Errorf("查询并锁定同批破窗事件失败: %w", sibErr)
			}

			recordIDs := make([]uint64, 0, len(siblings)+1)
			recordIDs = append(recordIDs, lockedEvent.RecordID)
			for _, sib := range siblings {
				recordIDs = append(recordIDs, sib.RecordID)
				sibUpdates := map[string]interface{}{
					"patient_feedback": "OBJECTED",
					"updated_at":       now,
				}
				if comment != "" {
					sibUpdates["patient_comment"] = fmt.Sprintf("[同批级联异议自 %s] %s", eventNo, comment)
				} else {
					sibUpdates["patient_comment"] = fmt.Sprintf("[同批级联异议自 %s]", eventNo)
				}
				if _, sibErr := tx.Model(&model.EmergencyAccessEvent{}).
					Where("id = ? AND patient_id = ? AND (patient_feedback = 'PENDING' OR patient_feedback = '')", sib.ID, patientID).
					UpdatesRows(sibUpdates); sibErr != nil {
					return fmt.Errorf("级联更新同批破窗事件 %s 失败: %w", sib.EventNo, sibErr)
				}
				if sib.AuditStatus == "CLOSED_APPROVED" {
					if reRows, reErr := tx.Model(&model.EmergencyAccessEvent{}).
						Where("id = ? AND patient_id = ? AND audit_status = 'CLOSED_APPROVED'", sib.ID, patientID).
						UpdatesRows(map[string]interface{}{
							"audit_status": "UNDER_INVESTIGATION",
							"updated_at":   now,
						}); reErr != nil {
						return fmt.Errorf("重开同批已结案破窗事件 %s 失败: %w", sib.EventNo, reErr)
					} else if reRows > 0 {
						reopenedEvents = append(reopenedEvents, sib)
					}
				}
			}

			// 事务内锁定并读取待撤销 AUTH_EMG*，确保 DB 撤销集合与链上 REVOKE_AUTH 集合严格一致
			if findErr := tx.WhereFindForUpdate(
				&revokedAuths,
				"patient_id = ? AND auth_target_id = ? AND record_id IN (?) AND auth_no LIKE 'AUTH_EMG%' AND status = 'ACTIVE'",
				lockedEvent.PatientID, lockedEvent.DoctorID, recordIDs,
			); findErr != nil {
				return fmt.Errorf("锁定待收回紧急授权失败: %w", findErr)
			}
			if len(revokedAuths) > 0 {
				revokeAuthIDs := make([]uint64, 0, len(revokedAuths))
				for _, a := range revokedAuths {
					revokeAuthIDs = append(revokeAuthIDs, a.ID)
				}
				if err := tx.Model(&model.Authorization{}).
					Where("id IN ? AND patient_id = ?", revokeAuthIDs, patientID).
					Updates(map[string]interface{}{
						"status":        "REVOKED",
						"revoke_reason": "患者对破窗行为提出异议，紧急放行即时终止",
						"updated_at":    now,
					}); err != nil {
					return fmt.Errorf("收回紧急放行授权失败: %w", err)
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}

	// 患者异议撤销 AUTH_EMG* 后，同步执行 REVOKE_AUTH 上链存证（失败登记补偿队列与审计，禁止静默）
	if feedback == "OBJECTED" && blockchain.DefaultService != nil {
		for _, a := range revokedAuths {
			if a.AuthNo == "" {
				continue
			}
			txID, _, cErr := CommitAssetWithCompensation("REVOKE_AUTH", a.AuthNo, map[string]interface{}{
				"auth_no":    a.AuthNo,
				"patient_id": patientID,
				"event_no":   eventNo,
				"status":     "REVOKED",
				"reason":     "PATIENT_OBJECTED",
				"timestamp":  now.Format(time.RFC3339),
			})
			if cErr != nil {
				AuditChainAnchoringPending(patientID, "REVOKE_AUTH", "AUTH", a.AuthNo, event.TargetHospitalID, cErr)
			} else if txID != "" {
				_ = repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(a.ID, map[string]interface{}{
					"revoke_tx_id": txID,
					"updated_at":   time.Now(),
				})
			}
		}
	}

	// SUP-02: 对从 CLOSED_APPROVED 自动重开的事件，上链留痕并实时 SSE 推送监管员
	if len(reopenedEvents) > 0 {
		supervisors, supErr := repository.DefaultUserRepository.ListUsers("supervisor", "", 0)
		if supErr != nil {
			log.Printf("[EmergencyService] ⚠️ 查询监管员列表失败，重开破窗工单可能无法推送 SSE 告警: %v", supErr)
		}
		reopenComment := strings.TrimSpace("[PATIENT_OBJECTED_REOPEN] " + comment)
		for _, reEv := range reopenedEvents {
			if blockchain.DefaultService != nil {
				if _, _, cErr := CommitAssetWithCompensation("EMERGENCY_AUDIT", reEv.EventNo, map[string]interface{}{
					"event_no":      reEv.EventNo,
					"supervisor_id": "PATIENT_REOPEN_SYSTEM",
					"audit_status":  "UNDER_INVESTIGATION",
					"audit_comment": reopenComment,
					"comment":       reopenComment,
					"punishment":    "NONE",
					"timestamp":     now.Format(time.RFC3339),
				}); cErr != nil {
					AuditChainAnchoringPending(patientID, "EMERGENCY_REOPEN_ANCHOR_PENDING", "EVENT", reEv.EventNo, reEv.TargetHospitalID, cErr)
				}
			}
			DefaultAuditService.LogDetailed(AuditEntry{
				UserID:        patientID,
				OperationType: "EMERGENCY_REOPENED",
				TargetType:    "EVENT",
				TargetID:      reEv.EventNo,
				HospitalID:    reEv.TargetHospitalID,
				Result:        "SUCCESS",
				RiskLevel:     "HIGH",
				Source:        "WEB",
				IPAddress:     ip,
				Reason:        reopenComment,
			})
			for _, sup := range supervisors {
				if sup.Status != "NORMAL" {
					continue
				}
				sse.Default.Publish(sup.ID, sse.NotifyEvent{
					Type:    "emergency_reopened",
					Title:   "已结案破窗事件因患者异议自动重开",
					Message: fmt.Sprintf("事件单 %s 原已合规结案，现患者提出异议已自动重开为待调查状态，24h 随访授权已同步阻断，请立即复核", reEv.EventNo),
					Payload: map[string]interface{}{
						"event_no":   reEv.EventNo,
						"patient_id": patientID,
						"doctor_id":  reEv.DoctorID,
						"batch_no":   reEv.BatchNo,
					},
				})
			}
		}
	}

	DefaultAuditService.Log(patientID, "FEEDBACK", "EVENT", eventNo, event.TargetHospitalID, "SUCCESS", "LOW", ip)
	return nil
}

// AuditEvent 监管人员执行审核裁决并执行阶梯式惩戒
func (s *EmergencyService) AuditEvent(supervisorID uint64, eventNo, auditStatus, comment, punishment string, clientIP ...string) error {
	ip := "SYSTEM_INTERNAL"
	if len(clientIP) > 0 && clientIP[0] != "" {
		ip = clientIP[0]
	}

	auditStatus = strings.TrimSpace(auditStatus)
	punishment = strings.TrimSpace(punishment)
	switch auditStatus {
	case "UNDER_INVESTIGATION", "CLOSED_APPROVED", "CLOSED_VIOLATION":
	default:
		return fmt.Errorf("非法的紧急访问裁决状态: %s", auditStatus)
	}
	switch punishment {
	case "", "NORMAL", "RESTRICTED", "DISABLED":
	default:
		return fmt.Errorf("非法的阶梯惩戒措施: %s", punishment)
	}
	if auditStatus == "CLOSED_APPROVED" && punishment != "" && punishment != "NORMAL" {
		return fmt.Errorf("合规结案 (CLOSED_APPROVED) 不得附加限制或停用惩戒措施")
	}
	if auditStatus == "UNDER_INVESTIGATION" && (punishment == "RESTRICTED" || punishment == "DISABLED") {
		return fmt.Errorf("立案调查中 (UNDER_INVESTIGATION) 尚无最终违规结论，不得提前施加 RESTRICTED/DISABLED 惩戒")
	}

	eventPtr, emgErr := repository.DefaultEmergencyRepository.FindByEventNo(eventNo)
	if emgErr != nil || eventPtr == nil {
		return fmt.Errorf("未找到紧急事件单: %w", emgErr)
	}
	event := *eventPtr
	if event.AuditStatus == "CLOSED_APPROVED" || event.AuditStatus == "CLOSED_VIOLATION" {
		return fmt.Errorf("该紧急事件单已完成终态裁决 (%s)，禁止重复修改", event.AuditStatus)
	}

	now := time.Now()
	var revokedAuths []model.Authorization
	var disabledPwdChangedNs int64

	// WP-10 / Task 6: 事件审核采用行锁 + 条件 CAS 更新与阶梯式惩戒同事务原子提交，防止并发覆写终态裁决
	if err := repository.Transaction(func(tx *repository.TxRunner) error {
		var lockedEvent model.EmergencyAccessEvent
		if err := tx.FirstForUpdate(&lockedEvent, event.ID); err != nil {
			return fmt.Errorf("锁定紧急事件单失败: %w", err)
		}
		if lockedEvent.AuditStatus == "CLOSED_APPROVED" || lockedEvent.AuditStatus == "CLOSED_VIOLATION" {
			return fmt.Errorf("该紧急事件单已完成终态裁决 (%s)，禁止重复修改", lockedEvent.AuditStatus)
		}
		rows, err := tx.Model(&model.EmergencyAccessEvent{}).
			Where("id = ? AND audit_status NOT IN ('CLOSED_APPROVED', 'CLOSED_VIOLATION')", lockedEvent.ID).
			UpdatesRows(map[string]interface{}{
				"audit_status":  auditStatus,
				"supervisor_id": supervisorID,
				"audit_comment": comment,
				"updated_at":    now,
			})
		if err != nil {
			return fmt.Errorf("保存审核结果失败: %w", err)
		}
		if rows == 0 {
			return fmt.Errorf("该紧急事件单已完成终态裁决，禁止重复修改")
		}

		// 执行惩戒联动 (RESTRICTED, DISABLED)
		if auditStatus == "CLOSED_VIOLATION" || (punishment != "" && punishment != "NORMAL") {
			recordIDSet := map[uint64]bool{lockedEvent.RecordID: true}
			recordIDs := []uint64{lockedEvent.RecordID}
			// 若为批量破窗裁定违规，级联收回同 BatchNo 下全部关联病历的 AUTH_EMG* 授权
			if auditStatus == "CLOSED_VIOLATION" && lockedEvent.BatchNo != "" {
				var batchSibs []model.EmergencyAccessEvent
				if err := tx.WhereFind(&batchSibs, "batch_no = ? AND doctor_id = ? AND patient_id = ?", lockedEvent.BatchNo, lockedEvent.DoctorID, lockedEvent.PatientID); err != nil {
					return fmt.Errorf("查询同批破窗事件失败: %w", err)
				}
				for _, sib := range batchSibs {
					if !recordIDSet[sib.RecordID] {
						recordIDSet[sib.RecordID] = true
						recordIDs = append(recordIDs, sib.RecordID)
					}
				}
			}
			if findErr := tx.WhereFindForUpdate(
				&revokedAuths,
				"patient_id = ? AND auth_target_id = ? AND record_id IN (?) AND auth_no LIKE 'AUTH_EMG%' AND status = 'ACTIVE'",
				lockedEvent.PatientID, lockedEvent.DoctorID, recordIDs,
			); findErr != nil {
				return fmt.Errorf("锁定待收回紧急授权失败: %w", findErr)
			}
			if len(revokedAuths) > 0 {
				revokeAuthIDs := make([]uint64, 0, len(revokedAuths))
				for _, a := range revokedAuths {
					revokeAuthIDs = append(revokeAuthIDs, a.ID)
				}
				if err := tx.Model(&model.Authorization{}).
					Where("id IN ? AND patient_id = ?", revokeAuthIDs, lockedEvent.PatientID).
					Updates(map[string]interface{}{"status": "REVOKED", "revoke_reason": "监管裁定违规破窗，收回紧急放行权限", "updated_at": now}); err != nil {
					return err
				}
			}
		}
		if punishment == "DISABLED" {
			var doc model.User
			if err := tx.FirstForUpdate(&doc, event.DoctorID); err != nil {
				return err
			}
			pwdNs := now.UnixNano()
			if doc.PasswordChangedAtNs >= pwdNs {
				pwdNs = doc.PasswordChangedAtNs + 1
			}
			disabledPwdChangedNs = pwdNs
			updates := map[string]interface{}{
				"status":                 "DISABLED",
				"password_changed_at_ns": pwdNs,
				"updated_at":             now,
			}
			if doc.DeactivatedReason != DeactivatedReasonResigned {
				updates["deactivated_reason"] = "SUPERVISOR_DISABLED"
			}
			if doc.DeactivatedAt == nil {
				updates["deactivated_at"] = &now
			}
			if err := tx.Model(&model.User{}).Where("id = ?", event.DoctorID).Updates(updates); err != nil {
				return err
			}
		} else if punishment != "" && punishment != "NORMAL" {
			// 安全铁律：严禁通过后续破窗审核将管理员永久封禁(DISABLED)账号降级为 RESTRICTED，防止借道复权解封
			query := tx.Model(&model.User{}).Where("id = ?", event.DoctorID)
			if punishment == "RESTRICTED" {
				query = query.Where("status != ? AND (deactivated_reason != ? OR deactivated_reason IS NULL)", "DISABLED", DeactivatedReasonResigned)
			}
			if err := query.Update("status", punishment); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	repository.InvalidateUserStatus(event.DoctorID)
	if punishment == "DISABLED" {
		if disabledPwdChangedNs > 0 {
			repository.CachePasswordChangedAtNs(event.DoctorID, disabledPwdChangedNs, 24*time.Hour)
		}
		sse.Default.DisconnectUser(event.DoctorID)
	} else if punishment == "RESTRICTED" {
		sse.Default.Publish(event.DoctorID, sse.NotifyEvent{
			Type:    "user_status_changed",
			Title:   "账号执业状态已变更",
			Message: "监管审核已将您的账号调整为 RESTRICTED 受限状态，请刷新查看最新权限",
			Payload: map[string]interface{}{
				"status":   "RESTRICTED",
				"event_no": eventNo,
			},
		})
	}

	// 若裁定违规收回了紧急授权，同步 REVOKE_AUTH 上链
	if blockchain.DefaultService != nil {
		for _, a := range revokedAuths {
			if a.AuthNo == "" {
				continue
			}
			txID, _, cErr := CommitAssetWithCompensation("REVOKE_AUTH", a.AuthNo, map[string]interface{}{
				"auth_no":       a.AuthNo,
				"patient_id":    event.PatientID,
				"event_no":      eventNo,
				"supervisor_id": supervisorID,
				"status":        "REVOKED",
				"reason":        "SUPERVISOR_CLOSED_VIOLATION",
				"timestamp":     now.Format(time.RFC3339),
			})
			if cErr != nil {
				AuditChainAnchoringPending(supervisorID, "REVOKE_AUTH", "AUTH", a.AuthNo, 0, cErr)
			} else if txID != "" {
				_ = repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(a.ID, map[string]interface{}{
					"revoke_tx_id": txID,
					"updated_at":   time.Now(),
				})
			}
		}
	}

	// WP-10: 链上审核存证失败时登记补偿任务，而非静默吞掉错误
	if _, _, cErr := CommitAssetWithCompensation("EMERGENCY_AUDIT", eventNo, map[string]interface{}{
		"event_no":      eventNo,
		"supervisor_id": supervisorID,
		"audit_status":  auditStatus,
		"comment":       comment,
		"punishment":    punishment,
		"timestamp":     time.Now().Format(time.RFC3339),
	}); cErr != nil {
		// 修复 5：监管裁定的链上凭证缺失必须显式审计，禁止静默
		AuditChainAnchoringPending(supervisorID, "AUDIT_CLOSE_ANCHOR_PENDING", "EVENT", eventNo, 0, cErr)
	}

	DefaultAuditService.Log(supervisorID, "AUDIT_CLOSE", "EVENT", eventNo, 0, "SUCCESS", "LOW", ip)
	return nil
}

// LiftDoctorRestriction 监管人员一键解除对医生的处罚限制，恢复正常执业状态
func (s *EmergencyService) LiftDoctorRestriction(supervisorID, doctorID uint64, comment string, clientIP ...string) error {
	ip := "SYSTEM_INTERNAL"
	if len(clientIP) > 0 && clientIP[0] != "" {
		ip = clientIP[0]
	}

	var doc model.User
	txErr := repository.Transaction(func(tx *repository.TxRunner) error {
		if err := tx.FirstForUpdate(&doc, doctorID); err != nil {
			if repository.IsRecordNotFound(err) {
				return fmt.Errorf("医生不存在: %w", err)
			}
			return err
		}
		if doc.Role != "doctor" || doc.Status != "RESTRICTED" || doc.DeactivatedReason == DeactivatedReasonResigned {
			return ErrInvalidRestrictionTarget
		}
		rows, err := tx.Model(&model.User{}).
			Where("id = ? AND role = ? AND status = ? AND (deactivated_reason = '' OR deactivated_reason IS NULL)", doctorID, "doctor", "RESTRICTED").
			UpdatesRows(map[string]interface{}{
				"status":     "NORMAL",
				"updated_at": time.Now(),
			})
		if err != nil {
			return err
		}
		if rows == 0 {
			return ErrInvalidRestrictionTarget
		}
		return nil
	})
	if txErr != nil {
		if errors.Is(txErr, ErrInvalidRestrictionTarget) {
			DefaultAuditService.LogDetailed(AuditEntry{
				UserID:        supervisorID,
				OperationType: "UNRESTRICT_DOCTOR_BLOCKED",
				TargetType:    "USER",
				TargetID:      fmt.Sprintf("%d", doctorID),
				HospitalID:    doc.HospitalID,
				Result:        "INTERCEPTED",
				RiskLevel:     "HIGH",
				RiskScore:     70,
				Source:        "WEB",
				IPAddress:     ip,
				Reason:        fmt.Sprintf("拦截越权解除限制：目标账号角色=%s，当前状态=%s，注销原因=%s（仅允许解除 RESTRICTED 执业医生）", doc.Role, doc.Status, doc.DeactivatedReason),
			})
			return ErrInvalidRestrictionTarget
		}
		return txErr
	}
	repository.InvalidateUserStatus(doctorID)
	sse.Default.Publish(doctorID, sse.NotifyEvent{
		Type:    "user_status_changed",
		Title:   "账号执业状态已恢复",
		Message: "监管机构已解除您的处罚限制，账号已恢复 NORMAL 正常执业状态",
		Payload: map[string]interface{}{
			"status": "NORMAL",
		},
	})

	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        supervisorID,
		OperationType: "UNRESTRICT_DOCTOR",
		TargetType:    "USER",
		TargetID:      fmt.Sprintf("%d", doctorID),
		HospitalID:    doc.HospitalID,
		Result:        "SUCCESS",
		RiskLevel:     "LOW",
		Source:        "WEB",
		IPAddress:     ip,
		Reason:        strings.TrimSpace(comment),
	})
	return nil
}

// EvaluateRulePreScreen 关卡一：Go 纯代码客观合理性初筛 (0 Token 消耗，毫秒级判定)
func (s *EmergencyService) EvaluateRulePreScreen(event *model.EmergencyAccessEvent) (string, string) {
	// WP-13: 循环外批量调用方请使用 EvaluateRulePreScreenWithCount 预计算 burst 次数，避免逐条 COUNT(*) SQL
	var recentBursts int64
	if isRepoInit() {
		recentBursts = repository.DefaultEmergencyRepository.CountRecentBreakGlassBursts(event.DoctorID, event.CreatedAt)
	}
	return s.EvaluateRulePreScreenWithCount(event, recentBursts)
}

// EvaluateRulePreScreenWithCount WP-13: 零 SQL 版本规则初筛——recentBursts 由调用方基于已加载的
// 内存事件切片预计算（同一医生在 event.CreatedAt 前 1 小时窗口 [t-1h, t] 内的破窗次数），全程无数据库往返
func (s *EmergencyService) EvaluateRulePreScreenWithCount(event *model.EmergencyAccessEvent, recentBursts int64) (string, string) {
	reasonUpper := strings.ToUpper(strings.TrimSpace(event.EmergencyReason))
	descUpper := strings.ToUpper(strings.TrimSpace(event.Description))

	// 判断是否为明确的危急重症指征 (COMA, SHOCK, CARDIAC_ARREST, RESCUE, CRITICAL, EMERGENCY, POISONING, RESPIRATORY 等)
	isCritical := strings.Contains(reasonUpper, "COMA") || strings.Contains(reasonUpper, "SHOCK") ||
		strings.Contains(reasonUpper, "CARDIAC") || strings.Contains(reasonUpper, "ARREST") ||
		strings.Contains(reasonUpper, "RESCUE") || strings.Contains(reasonUpper, "CRITICAL") ||
		strings.Contains(reasonUpper, "EMERGENCY") || strings.Contains(reasonUpper, "POISONING") ||
		strings.Contains(reasonUpper, "RESPIRATORY") ||
		strings.Contains(reasonUpper, "昏迷") || strings.Contains(reasonUpper, "休克") ||
		strings.Contains(reasonUpper, "中毒") || strings.Contains(reasonUpper, "呼吸衰竭") ||
		strings.Contains(reasonUpper, "心跳骤停") ||
		strings.Contains(descUpper, "抢救") || strings.Contains(descUpper, "意识丧失") ||
		strings.Contains(descUpper, "心室颤动") || strings.Contains(descUpper, "大出血") ||
		strings.Contains(descUpper, "中毒") || strings.Contains(descUpper, "呼吸衰竭") ||
		strings.Contains(descUpper, "休克") || strings.Contains(descUpper, "昏迷")

	// recentBursts 已由调用方预计算传入 (WP-13: 零 SQL 循环安全判定)

	// 若理由过于笼统 (如 OTHER, 其它, 调阅) 或 1小时内超过 8 次破窗，或患者已提出异议
	isSuspicious := strings.Contains(reasonUpper, "OTHER") || strings.Contains(reasonUpper, "其它") ||
		strings.Contains(reasonUpper, "其他") || strings.EqualFold(reasonUpper, "NORMAL") ||
		recentBursts > 8 || event.PatientFeedback == "OBJECTED"

	if isCritical && !isSuspicious {
		return "RULE_PASS_CRITICAL", "[规则初筛：符合急诊危急重症指征 (抢救指征明确，客观体征吻合)]"
	}

	if event.PatientFeedback == "OBJECTED" {
		return "RULE_WARN_SUSPICIOUS", "[规则初筛：患者已提出正式异议投诉，存在医患陈述重大分歧，建议重点复核]"
	}
	if recentBursts > 8 {
		return "RULE_WARN_SUSPICIOUS", fmt.Sprintf("[规则初筛：触发短时高频破窗预警 (1小时内发起 %d 次)，建议核实抢救真实性]", recentBursts)
	}
	// 非危急重症指征或原因笼统均标为存疑待人工复核，消除原死分支误放行
	return "RULE_WARN_SUSPICIOUS", "[规则初筛：未命中明确急诊危急重症指征或破窗原因笼统，建议重点复核临床记录]"
}

// GenerateAuditComparisonSummary 关卡二：医患陈述争议焦点规则比对辅助摘要 (基于关键词规则客观列举争议焦点，裁决权保留在监管专员手中)
func (s *EmergencyService) GenerateAuditComparisonSummary(event *model.EmergencyAccessEvent) string {
	if event == nil {
		return ""
	}

	docClaim := event.Description
	if docClaim == "" {
		docClaim = fmt.Sprintf("紧急破窗原因登记为：%s，执行紧急调阅抢救。", event.EmergencyReason)
	}

	patientClaim := event.PatientComment
	var sb strings.Builder
	if event.PatientFeedback == "CONFIRMED" {
		if patientClaim == "" {
			patientClaim = "患者已完成知情核验，确认本次紧急破窗调阅情况属实且无异议。"
		}
		sb.WriteString("【医患核验陈述规则比对摘要】\n")
		sb.WriteString(fmt.Sprintf("• 【医生抢救陈述】：%s\n", docClaim))
		sb.WriteString(fmt.Sprintf("• 【患者核验反馈】：%s\n", patientClaim))
		sb.WriteString("• 【合规状态说明】：患者已确认无异议，请结合急诊病程与规则初筛结果进行合规归档或例行抽查。\n")
		sb.WriteString("• 【监管裁决提示】：系统规则摘要严禁自动作出裁决或惩戒。请由监管人员复核后人工结案。")
		return sb.String()
	}
	if event.PatientFeedback != "OBJECTED" {
		if patientClaim == "" {
			patientClaim = "患者暂未提交异议或确认反馈（状态：等待知情核验）。"
		}
		sb.WriteString("【医患核验陈述规则比对摘要】\n")
		sb.WriteString(fmt.Sprintf("• 【医生抢救陈述】：%s\n", docClaim))
		sb.WriteString(fmt.Sprintf("• 【患者当前状态】：%s\n", patientClaim))
		sb.WriteString("• 【合规状态说明】：当前尚未收到患者异议申诉；若需先行合规结案，后续患者一旦提交异议系统将自动重开为立案调查。\n")
		sb.WriteString("• 【监管裁决提示】：系统规则摘要严禁自动作出裁决或惩戒。请依据临床抢救证据链审慎决定是否等待患者反馈或先行结案。")
		return sb.String()
	}

	if patientClaim == "" {
		patientClaim = "患者对本次紧急破窗调阅提出异议，声明就诊时段自身意识清醒未授权或未在该院急诊接受抢救。"
	}

	sb.WriteString("【医患陈述争议焦点规则比对摘要】\n")
	sb.WriteString(fmt.Sprintf("• 【医生抢救陈述】：%s\n", docClaim))
	sb.WriteString(fmt.Sprintf("• 【患者异议申诉】：%s\n", patientClaim))
	sb.WriteString("• 【核心合规争议焦点】：\n")

	if strings.Contains(patientClaim, "未就诊") || strings.Contains(patientClaim, "未去") || strings.Contains(patientClaim, "没去") {
		sb.WriteString("  1. 就诊真实性分歧：医生主张急诊抢救调阅，患者声称当日并未前往调阅方医院，存在账号冒用或借道查阅嫌疑；\n")
	} else if strings.Contains(patientClaim, "清醒") || strings.Contains(patientClaim, "未告知") || strings.Contains(patientClaim, "不知情") {
		sb.WriteString("  1. 破窗程序合规分歧：患者主张当时神志清楚具备自主授权能力，医生未先行申请知情同意直接破窗；\n")
	} else {
		sb.WriteString("  1. 调阅必要性争议：患者对病历调阅的急迫性与范围提出异议，需复核当时生命体征；\n")
	}
	sb.WriteString("  2. 临床证据链要求：请监管人员核验当日急诊抢救流水号、急查心电图/生化检验开立时间戳与病程签名；\n")
	sb.WriteString("• 【监管裁决提示】：系统规则摘要严禁自动实施封号惩戒。请依据真实抢救证据，人工裁定【合规结案】或【确认违规并执行 RESTRICTED 权限降级】。")

	return sb.String()
}
