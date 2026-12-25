package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/pkg/sse"
	"medtrust-backend/repository"
)

// KeyUnlockService WP-14 / Task 6: 患者密钥解锁领域服务
// 承载密钥核验、单医生分片串行防爆破锁定（移除跨医生全局 pat:<id> DoS 误锁）、
// HIGH 风险拦截、30天上限约束、链上授权存证与患者实时 SSE 告警通知。
type KeyUnlockService struct{}

var DefaultKeyUnlockService = &KeyUnlockService{}

// --- 防暴锁定（按 (doctorID, patientID) 分片串行锁 + Redis Lua 原子计数 + 本地安全域容灾） ---

const (
	keyUnlockDoctorLimit  = 5
	keyUnlockLockDuration = 15 * time.Minute
	numKeyUnlockShards    = 64
)

var keyUnlockLockShards [numKeyUnlockShards]sync.Mutex

func keyUnlockMutex(doctorID, patientID uint64) *sync.Mutex {
	idx := (doctorID*31 + patientID) % numKeyUnlockShards
	return &keyUnlockLockShards[idx]
}

func keyUnlockDoctorScope(doctorID, patientID uint64) string {
	return fmt.Sprintf("doc:%d:pat:%d", doctorID, patientID)
}

// IsKeyUnlockLocked 检查单医生对目标患者 (doctorID, patientID) 是否处于防暴锁定，返回剩余分钟数
// Task 6: 已移除跨医生全局 pat:<id> 封锁，杜绝恶意账号借失败次数 DoS 阻断合法接诊医生。
func IsKeyUnlockLocked(doctorID, patientID uint64) (bool, int) {
	if locked, rem := repository.GetKeyUnlockLockRemaining(keyUnlockDoctorScope(doctorID, patientID)); locked {
		return true, rem
	}
	return false, 0
}

// RecordKeyUnlockResult 记录一次核验结果；单医生针对同一患者连续失败累计 5 次后锁定该医生通道 15 分钟
func RecordKeyUnlockResult(doctorID, patientID uint64, success bool) int {
	docScope := keyUnlockDoctorScope(doctorID, patientID)
	if success {
		repository.ClearKeyUnlockFailure(docScope)
		return 0
	}
	docCnt := repository.IncrementKeyUnlockFailure(docScope, keyUnlockLockDuration)
	if docCnt >= keyUnlockDoctorLimit {
		repository.SetKeyUnlockLock(docScope, keyUnlockLockDuration)
	}
	return docCnt
}

// checkKeyUnlockRiskBlocked 在密钥解锁前调用统一风控引擎拦截 HIGH 风险医生
func checkKeyUnlockRiskBlocked(doctor model.User, patientID uint64, isCrossHospital bool, targetType, targetID, clientIP string) error {
	if DefaultAccessEngine == nil || DefaultAccessEngine.GetRiskEngine() == nil {
		return nil
	}
	eval := DefaultAccessEngine.GetRiskEngine().Evaluate(doctor.ID, patientID, isCrossHospital, true, false)
	if eval.Level == "HIGH" {
		DefaultAuditService.LogDetailed(AuditEntry{
			UserID:        doctor.ID,
			OperationType: "KEY_UNLOCK_BLOCKED_HIGH_RISK",
			TargetType:    targetType,
			TargetID:      targetID,
			HospitalID:    doctor.HospitalID,
			Result:        "INTERCEPTED",
			RiskLevel:     "HIGH",
			RiskScore:     eval.TotalScore,
			Source:        "KEY_UNLOCK",
			Reason:        fmt.Sprintf("密钥解锁被风控拦截: score=%d rules=%s", eval.TotalScore, strings.Join(eval.RulesFired, "; ")),
			IPAddress:     clientIP,
		})
		return ErrKeyUnlockHighRisk
	}
	return nil
}

// validateKeyUnlockDoctorEligibility 校验发起密钥解锁的医生账号与医疗机构是否正常执业（防 RESTRICTED/DISABLED/停用医院/医技账号绕过）
func validateKeyUnlockDoctorEligibility(doctorID uint64, targetRecordHospitalID uint64) (*model.User, error) {
	docPtr, err := repository.DefaultUserRepository.FindByID(doctorID)
	if err != nil || docPtr == nil {
		return nil, ErrDoctorNotFound
	}
	if docPtr.Role != "doctor" || IsTechAccount(*docPtr) || docPtr.Status == "DISABLED" || docPtr.Status == "RESTRICTED" {
		return nil, ErrEncounterDoctorDisabled
	}
	if docPtr.HospitalID > 0 {
		hosp, hErr := repository.DefaultHospitalRepository.FindByID(docPtr.HospitalID)
		if hErr != nil || hosp == nil || hosp.Status == 0 {
			return nil, ErrEncounterDoctorDisabled
		}
	}
	if targetRecordHospitalID > 0 && targetRecordHospitalID != docPtr.HospitalID {
		hosp, hErr := repository.DefaultHospitalRepository.FindByID(targetRecordHospitalID)
		if hErr != nil || hosp == nil || hosp.Status == 0 {
			return nil, ErrEncounterDoctorDisabled
		}
	}
	return docPtr, nil
}

func hasPatientMedicalKey(patient model.User) bool {
	return strings.TrimSpace(patient.MedicalKeyHash) != "" || strings.TrimSpace(patient.MedicalKey) != ""
}

// UnlockPatientByKeyInput 患者全档密钥解锁入参
type UnlockPatientByKeyInput struct {
	PatientID  uint64
	MedicalKey string
	Days       int
}

// UnlockPatientByKey 医生输入患者专属密钥，核验通过后即时解锁该患者全套病历并固化上链。
// 返回建立的授权凭证；密钥错误时返回 ErrKeyVerifyFailed / ErrKeyUnlockLimit / ErrKeyUnlockLocked。
func (s *KeyUnlockService) UnlockPatientByKey(ctx context.Context, doctorID uint64, input UnlockPatientByKeyInput) (*model.Authorization, *model.User, error) {
	docPtr, eligErr := validateKeyUnlockDoctorEligibility(doctorID, 0)
	if eligErr != nil {
		return nil, nil, eligErr
	}
	doctor := *docPtr

	days, clampErr := ClampKeyUnlockDays(input.Days, 7)
	if clampErr != nil {
		return nil, nil, clampErr
	}

	patientPtr, err := repository.DefaultUserRepository.FindByID(input.PatientID)
	if err != nil || patientPtr == nil || patientPtr.Role != "patient" {
		return nil, nil, ErrPatientNotFound
	}
	patient := *patientPtr

	isCrossHospital := true
	if doctor.HospitalID > 0 {
		if recs, rErr := repository.DefaultMedicalRepository.FindRecordsByPatient(patient.ID); rErr == nil && len(recs) > 0 {
			allSameHosp := true
			for _, r := range recs {
				if r.HospitalID != doctor.HospitalID {
					allSameHosp = false
					break
				}
			}
			if allSameHosp {
				isCrossHospital = false
			}
		}
	}

	if err := checkKeyUnlockRiskBlocked(doctor, patient.ID, isCrossHospital, "PATIENT", patient.UserNo, clientIPFromContext(ctx)); err != nil {
		return nil, nil, err
	}
	// DOC-16: 未设密钥患者前置拦截，绝不扣减医生防爆破计数或向患者发送误报暴力破解告警
	if !hasPatientMedicalKey(patient) {
		return nil, nil, ErrMedicalKeyNotSet
	}

	// 单医生分片串行锁：确保高并发暴力试探严格在第 5 次失败时即刻锁定
	mu := keyUnlockMutex(doctorID, patient.ID)
	mu.Lock()
	if locked, _ := IsKeyUnlockLocked(doctorID, patient.ID); locked {
		mu.Unlock()
		return nil, nil, ErrKeyUnlockLocked
	}
	inputKey := strings.TrimSpace(input.MedicalKey)
	if !VerifyMedicalKey(inputKey, patient.UserNo, patient.MedicalKeyHash, patient.MedicalKey) {
		failCnt := RecordKeyUnlockResult(doctorID, patient.ID, false)
		mu.Unlock()
		DefaultAuditService.Log(doctorID, "KEY_UNLOCK_FAILED", "PATIENT", patient.UserNo, doctor.HospitalID, "INTERCEPTED", "HIGH", clientIPFromContext(ctx))
		if failCnt >= keyUnlockDoctorLimit {
			docName := doctorDisplayName(doctor)
			hospName := hospitalDisplayName(doctor.HospitalID)
			sse.Default.Publish(patient.ID, sse.NotifyEvent{
				Type:    "key_unlock_alert",
				Title:   "异常密钥核验防暴锁定告警",
				Message: fmt.Sprintf("%s（%s）针对您的个人密钥连续 5 次核验失败，系统已自动锁定该医生 15 分钟", docName, hospName),
				Payload: map[string]interface{}{"doctor_id": doctorID, "doctor_name": docName, "hospital": hospName},
			})
			return nil, nil, ErrKeyUnlockLimit
		}
		return nil, nil, ErrKeyVerifyFailed
	}
	RecordKeyUnlockResult(doctorID, patient.ID, true)
	mu.Unlock()

	startTime := time.Now()
	endTime := startTime.Add(time.Duration(days) * 24 * time.Hour)

	authNo := fmt.Sprintf("AUTH-KEY-ALL-%s-%s", startTime.Format("20060102"), randomHex3())
	auth, err := commitAndCreateAuthorizationWithMethod("AUTHORIZATION_KEY", authNo, "DOCTOR", doctorID, "ALL", 0, patient.ID, startTime, endTime, "")
	if err != nil {
		return nil, nil, err
	}

	// DOC-16: 全档现场密钥解锁成功后自动核销该医生对该患者的待审申请单
	if err := repository.DefaultAuthPolicyRepository.ApprovePendingRequestsForPatient(patient.ID, doctorID); err != nil {
		return nil, nil, fmt.Errorf("核准关联待处理调阅申请失败: %w", err)
	}

	if DefaultAccessEngine != nil {
		DefaultAccessEngine.RecordSuccessfulAccess(doctorID, patient.ID)
	}
	DefaultAuditService.Log(doctorID, "KEY_UNLOCK_SUCCESS", "PATIENT", patient.UserNo, doctor.HospitalID, "SUCCESS", "LOW", clientIPFromContext(ctx))

	docName := doctorDisplayName(doctor)
	hospName := hospitalDisplayName(doctor.HospitalID)
	sse.Default.Publish(patient.ID, sse.NotifyEvent{
		Type:    "key_unlock",
		Title:   "个人密钥已解锁全部健康档案",
		Message: fmt.Sprintf("%s（%s）已通过您的现场个人密钥解锁全套健康档案（有效期 %d 天），如非本人授权请立即在隐私中心撤销", docName, hospName, days),
		Payload: map[string]interface{}{
			"auth_no":     authNo,
			"doctor_id":   doctorID,
			"doctor_name": docName,
			"hospital":    hospName,
			"scope_type":  "ALL",
			"days":        days,
		},
	})
	return auth, &patient, nil
}

// UnlockByKeyInput 单份病历密钥解锁入参
type UnlockByKeyInput struct {
	RecordID   uint64
	MedicalKey string
	Days       int
}

// UnlockByKeyResult 单份解锁结果：授权 + 完整解锁病历
type UnlockByKeyResult struct {
	Auth   *model.Authorization
	Record *model.MedicalRecord
}

// UnlockByKey 医生输入病历专属密钥，核验通过后即时解锁该病历、核准关联待处理申请并加载完整内容
func (s *KeyUnlockService) UnlockByKey(ctx context.Context, doctorID uint64, input UnlockByKeyInput) (*UnlockByKeyResult, error) {
	recPtr, err := repository.DefaultMedicalRepository.FindRecordByID(input.RecordID)
	if err != nil || recPtr == nil {
		return nil, ErrRecordNotFound
	}
	rec := *recPtr

	docPtr, eligErr := validateKeyUnlockDoctorEligibility(doctorID, rec.HospitalID)
	if eligErr != nil {
		return nil, eligErr
	}
	doctor := *docPtr

	days, clampErr := ClampKeyUnlockDays(input.Days, 7)
	if clampErr != nil {
		return nil, clampErr
	}

	patientPtr, err := repository.DefaultUserRepository.FindByID(rec.PatientID)
	if err != nil || patientPtr == nil || patientPtr.Role != "patient" {
		return nil, ErrPatientNotFound
	}
	patient := *patientPtr

	if err := checkKeyUnlockRiskBlocked(doctor, patient.ID, rec.HospitalID != doctor.HospitalID, "RECORD", rec.RecordNo, clientIPFromContext(ctx)); err != nil {
		return nil, err
	}
	// DOC-16: 未设密钥患者前置拦截，绝不扣减医生防爆破计数或向患者发送误报暴力破解告警
	if !hasPatientMedicalKey(patient) {
		return nil, ErrMedicalKeyNotSet
	}

	// 单医生分片串行锁：确保高并发暴力试探严格在第 5 次失败时即刻锁定
	mu := keyUnlockMutex(doctorID, patient.ID)
	mu.Lock()
	if locked, _ := IsKeyUnlockLocked(doctorID, patient.ID); locked {
		mu.Unlock()
		return nil, ErrKeyUnlockLocked
	}
	inputKey := strings.TrimSpace(input.MedicalKey)
	if !VerifyMedicalKey(inputKey, patient.UserNo, patient.MedicalKeyHash, patient.MedicalKey) {
		failCnt := RecordKeyUnlockResult(doctorID, patient.ID, false)
		mu.Unlock()
		DefaultAuditService.Log(doctorID, "KEY_UNLOCK_FAILED", "RECORD", rec.RecordNo, doctor.HospitalID, "INTERCEPTED", "HIGH", clientIPFromContext(ctx))
		if failCnt >= keyUnlockDoctorLimit {
			docName := doctorDisplayName(doctor)
			hospName := hospitalDisplayName(doctor.HospitalID)
			sse.Default.Publish(patient.ID, sse.NotifyEvent{
				Type:    "key_unlock_alert",
				Title:   "异常密钥核验防暴锁定告警",
				Message: fmt.Sprintf("%s（%s）尝试解锁病历（%s）连续 5 次密钥错误，已自动锁定 15 分钟", docName, hospName, rec.RecordNo),
				Payload: map[string]interface{}{"doctor_id": doctorID, "doctor_name": docName, "hospital": hospName, "record_no": rec.RecordNo},
			})
			return nil, ErrKeyUnlockLimit
		}
		return nil, ErrKeyVerifyFailed
	}
	RecordKeyUnlockResult(doctorID, patient.ID, true)
	mu.Unlock()

	// 密钥核验通过：生成即时生效的授权凭证
	startTime := time.Now()
	endTime := startTime.Add(time.Duration(days) * 24 * time.Hour)

	authNo := fmt.Sprintf("AUTH-KEY-%s-%s", time.Now().Format("20060102"), randomHex3())
	auth, err := commitAndCreateAuthorizationWithMethod("AUTHORIZATION_KEY", authNo, "DOCTOR", doctorID, "SINGLE", input.RecordID, patient.ID, startTime, endTime, "PATIENT_KEY_VERIFIED")
	if err != nil {
		return nil, err
	}

	// 若有关于此病历与医生的待处理申请单，顺便标记为已核准
	if err := repository.DefaultAuthPolicyRepository.ApprovePendingRequests(input.RecordID, doctorID); err != nil {
		return nil, fmt.Errorf("核准关联待处理调阅申请失败: %w", err)
	}

	if DefaultAccessEngine != nil {
		DefaultAccessEngine.RecordSuccessfulAccess(doctorID, patient.ID)
	}
	DefaultAuditService.Log(doctorID, "KEY_UNLOCK_SUCCESS", "RECORD", rec.RecordNo, doctor.HospitalID, "SUCCESS", "LOW", clientIPFromContext(ctx))

	docName := doctorDisplayName(doctor)
	hospName := hospitalDisplayName(doctor.HospitalID)
	sse.Default.Publish(patient.ID, sse.NotifyEvent{
		Type:    "key_unlock",
		Title:   "个人密钥已解锁单份病历",
		Message: fmt.Sprintf("%s（%s）已通过您的现场个人密钥解锁病历 %s（有效期 %d 天），如非本人授权请立即撤销", docName, hospName, rec.RecordNo, days),
		Payload: map[string]interface{}{
			"auth_no":     authNo,
			"record_id":   rec.ID,
			"record_no":   rec.RecordNo,
			"doctor_id":   doctorID,
			"doctor_name": docName,
			"hospital":    hospName,
			"scope_type":  "SINGLE",
			"days":        days,
		},
	})

	// 加载完整解锁病历
	fullRecord, err := DefaultMedicalService.GetRecordByIDForCaller(input.RecordID, doctorID, "doctor")
	if err != nil {
		return nil, fmt.Errorf("解锁病历失败: %w", err)
	}

	return &UnlockByKeyResult{Auth: auth, Record: fullRecord}, nil
}

// --- 内部辅助 ---

// commitAndCreateAuthorizationWithMethod 密钥解锁专用的"DB 先行 + 提交后链上存证回填"（支持 auth_method 扩展字段）
func commitAndCreateAuthorizationWithMethod(businessType, authNo, targetType string, targetID uint64, scopeType string, recordID, patientID uint64, startTime, endTime time.Time, authMethod string) (*model.Authorization, error) {
	auth := model.Authorization{
		AuthNo:         authNo,
		PatientID:      patientID,
		AuthTargetType: targetType,
		AuthTargetID:   targetID,
		ScopeType:      scopeType,
		RecordID:       recordID,
		StartTime:      startTime,
		EndTime:        endTime,
		Status:         "ACTIVE",
		CreatedAt:      time.Now(),
	}
	if err := repository.DefaultAuthPolicyRepository.CreateAuthorization(&auth); err != nil {
		return nil, fmt.Errorf("保存密钥解锁授权记录失败: %w", err)
	}

	payload := map[string]interface{}{
		"auth_no":     authNo,
		"patient_id":  patientID,
		"target_type": targetType,
		"target_id":   targetID,
		"scope":       scopeType,
		"record_id":   recordID,
		"status":      "ACTIVE",
		"expire_time": endTime.Format(time.RFC3339),
		"timestamp":   time.Now().Format(time.RFC3339),
	}
	if authMethod != "" {
		payload["auth_method"] = authMethod
	}
	txID, _, cErr := CommitAssetWithCompensation(businessType, authNo, payload)
	if cErr != nil {
		// 修复 5：密钥解锁授权存证失败时必须显式审计（授权仍在本地生效），补偿队列已接手重放
		AuditChainAnchoringPending(patientID, "GRANT_AUTH_KEY", "AUTH", authNo, 0, cErr)
	} else if txID != "" {
		auth.FabricTxID = txID
		_ = repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(auth.ID, map[string]interface{}{
			"fabric_tx_id": txID,
			"updated_at":   time.Now(),
		})
	}
	return &auth, nil
}