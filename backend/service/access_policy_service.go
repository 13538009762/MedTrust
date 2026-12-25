package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
)

// AccessPolicyService WP-14: 患者病历访问策略领域服务
// 承载原 access_policy_controller.go 中的策略状态迁移、撤销旧授权、
// 链上存证与授权落库逻辑，控制器退化为薄 HTTP 适配层。
type AccessPolicyService struct{}

var DefaultAccessPolicyService = &AccessPolicyService{}

// SetRecordAccessPolicyInput 单份病历策略入参
type SetRecordAccessPolicyInput struct {
	RecordID     uint64
	PolicyType   string // ALL_DOCTORS, HOSPITAL, DOCTOR, PRIVATE
	AuthTargetID uint64 // 医院ID 或 医生用户ID
	Days         int
}

// SetRecordAccessPolicyResult 策略设置结果（供控制器组装响应文案）
type SetRecordAccessPolicyResult struct {
	Auth                 *model.Authorization
	AuditOp              string // 审计操作类型
	Message              string // 面向用户的成功文案
	AffectedCount        int
	SkippedPrivateCount  int
	UnlockedPrivateCount int
	LockedRecordCount    int
}

// validatePolicyTargetHospital PAT-06 策略目标医院校验（存在且未停用）
func validatePolicyTargetHospital(hospitalID uint64) (*model.Hospital, error) {
	if hospitalID == 0 {
		return nil, ErrMissingTarget
	}
	hospPtr, err := repository.DefaultHospitalRepository.FindByID(hospitalID)
	if err != nil || hospPtr == nil {
		return nil, ErrHospitalNotFound
	}
	if hospPtr.Status == 0 {
		return nil, ErrTargetHospitalDisabled
	}
	return hospPtr, nil
}

// validatePolicyTargetDoctor PAT-06 策略目标医生校验（存在、临床医生角色、非医技账号、NORMAL 状态、所属医院未停用）
func validatePolicyTargetDoctor(doctorID uint64) (*model.User, error) {
	if doctorID == 0 {
		return nil, ErrMissingTarget
	}
	docPtr, err := repository.DefaultUserRepository.FindByID(doctorID)
	if err != nil || docPtr == nil || docPtr.Role != "doctor" || IsTechAccount(*docPtr) {
		return nil, ErrDoctorNotFound
	}
	if docPtr.Status != "NORMAL" {
		return nil, ErrTargetDoctorIneligible
	}
	if docPtr.HospitalID > 0 {
		hosp, hErr := repository.DefaultHospitalRepository.FindByID(docPtr.HospitalID)
		if hErr != nil || hosp == nil || hosp.Status == 0 {
			return nil, ErrTargetDoctorIneligible
		}
	}
	return docPtr, nil
}

// SetRecordAccessPolicy 患者快速设置单份病历的访问权限
func (s *AccessPolicyService) SetRecordAccessPolicy(ctx context.Context, patientID uint64, rec *model.MedicalRecord, input SetRecordAccessPolicyInput) (*SetRecordAccessPolicyResult, error) {
	now := time.Now()
	days, err := ClampAuthDays(input.Days, 365)
	if err != nil {
		return nil, err
	}
	startTime := now
	endTime := startTime.Add(time.Duration(days) * 24 * time.Hour)

	switch input.PolicyType {
	case "ALL_DOCTORS":
		auth, err := commitAndReplaceAuthorization(ReplaceAuthParams{PatientID: patientID, ScopeType: "SINGLE", RecordID: input.RecordID, TargetType: "ALL_DOCTORS", StartTime: startTime, EndTime: endTime, Now: now})
		if err != nil {
			return nil, err
		}
		return &SetRecordAccessPolicyResult{
			Auth:    auth,
			AuditOp: "SET_RECORD_VISIBILITY",
			Message: "已成功设置该病历为「全体医生可见」，所有医院执业医生可直接免审调阅，策略已固化上链",
		}, nil
	case "HOSPITAL":
		hospPtr, err := validatePolicyTargetHospital(input.AuthTargetID)
		if err != nil {
			return nil, err
		}
		hosp := *hospPtr
		// PAT-02: 单份病历设为「仅限指定医院」时自动建立/保留 SINGLE PRIVATE 排他基线，严格屏蔽全局 ALL_DOCTORS/ALL 回落
		auth, err := commitAndReplaceAuthorization(ReplaceAuthParams{PatientID: patientID, ScopeType: "SINGLE", RecordID: input.RecordID, TargetType: "HOSPITAL", TargetID: input.AuthTargetID, StartTime: startTime, EndTime: endTime, Now: now, PreservePrivateLock: true, EnsureExclusivePrivateBaseline: true})
		if err != nil {
			return nil, err
		}
		return &SetRecordAccessPolicyResult{
			Auth:    auth,
			AuditOp: "SET_RECORD_VISIBILITY",
			Message: fmt.Sprintf("已成功设置该病历为「%s」全体医生可见，策略已固化上链", hosp.Name),
		}, nil
	case "DOCTOR":
		docPtr, err := validatePolicyTargetDoctor(input.AuthTargetID)
		if err != nil {
			return nil, err
		}
		doc := *docPtr
		// PAT-02: 单份病历设为「仅限指定医生」时自动建立/保留 SINGLE PRIVATE 排他基线，严格屏蔽全局 ALL_DOCTORS/ALL 回落
		auth, err := commitAndReplaceAuthorization(ReplaceAuthParams{PatientID: patientID, ScopeType: "SINGLE", RecordID: input.RecordID, TargetType: "DOCTOR", TargetID: input.AuthTargetID, StartTime: startTime, EndTime: endTime, Now: now, PreservePrivateLock: true, EnsureExclusivePrivateBaseline: true})
		if err != nil {
			return nil, err
		}
		docName := doctorDisplayNameWithSuffix(doc)
		return &SetRecordAccessPolicyResult{
			Auth:    auth,
			AuditOp: "SET_RECORD_VISIBILITY",
			Message: fmt.Sprintf("已成功设置该病历为「%s」专属授权调阅，策略已固化上链", docName),
		}, nil
	case "PRIVATE":
		// 撤销对该病历的所有单份活跃授权并记录私密锚点
		auth, err := commitAndReplaceAuthorization(ReplaceAuthParams{PatientID: patientID, ScopeType: "SINGLE", RecordID: input.RecordID, TargetType: "PRIVATE", StartTime: now, EndTime: now.Add(3650 * 24 * time.Hour), Now: now})
		if err != nil {
			return nil, err
		}
		return &SetRecordAccessPolicyResult{
			Auth:    auth,
			AuditOp: "REVOKE_RECORD_VISIBILITY",
			Message: "已将该病历恢复为「私密受控」，其他医生调阅需通过系统知情同意审批，存证已固化上链",
		}, nil
	default:
		return nil, ErrUnsupportedPolicyType
	}
}

// BatchSetAccessPolicyInput 全部健康档案策略入参
type BatchSetAccessPolicyInput struct {
	PolicyType           string
	AuthTargetID         uint64
	Days                 int
	UnlockPrivateRecords bool
}

// BatchSetAccessPolicy 患者批量设置全部健康档案的访问共享权限
func (s *AccessPolicyService) BatchSetAccessPolicy(ctx context.Context, patientID uint64, input BatchSetAccessPolicyInput) (*SetRecordAccessPolicyResult, error) {
	now := time.Now()
	days, err := ClampAuthDays(input.Days, 365)
	if err != nil {
		return nil, err
	}
	startTime := now
	endTime := startTime.Add(time.Duration(days) * 24 * time.Hour)

	records, _ := repository.DefaultMedicalRepository.FindRecordsByPatient(patientID)
	totalRecords := len(records)
	lockedRecordIDs, lockedAuths, err := findPatientSingleLockedRecords(patientID, now)
	if err != nil {
		return nil, err
	}
	lockedCount := len(lockedRecordIDs)

	var unlockedPrivateCount int
	var skippedPrivateCount int
	var affectedCount int
	var extraRevokeAuths []model.Authorization
	const unlockReason = "患者批量开放全部档案时明确勾选解除单份隐私锁"

	prepareGlobalLockHandling := func() {
		if input.UnlockPrivateRecords && lockedCount > 0 {
			extraRevokeAuths = lockedAuths
			unlockedPrivateCount = lockedCount
			affectedCount = totalRecords
			return
		}
		skippedPrivateCount = lockedCount
		if totalRecords >= lockedCount {
			affectedCount = totalRecords - lockedCount
		}
	}

	appendLockNotice := func(baseMsg string) string {
		if unlockedPrivateCount > 0 {
			return fmt.Sprintf("%s（已同步解除 %d 份单独锁定/专属限制病历）", baseMsg, unlockedPrivateCount)
		}
		if skippedPrivateCount > 0 {
			return fmt.Sprintf("%s（已保留 %d 份单独锁定/专属限制病历，未受本次批量操作覆盖）", baseMsg, skippedPrivateCount)
		}
		return baseMsg
	}

	switch input.PolicyType {
	case "ALL_DOCTORS":
		prepareGlobalLockHandling()
		auth, err := commitAndReplaceAuthorization(ReplaceAuthParams{PatientID: patientID, ScopeType: "ALL", TargetType: "ALL_DOCTORS", StartTime: startTime, EndTime: endTime, Now: now, ExtraRevokeAuths: extraRevokeAuths, ExtraRevokeReason: unlockReason})
		if err != nil {
			return nil, err
		}
		remainingLocked := lockedCount - unlockedPrivateCount
		return &SetRecordAccessPolicyResult{
			Auth:                 auth,
			AuditOp:              "SET_ALL_VISIBILITY",
			Message:              appendLockNotice("已成功开启「全部健康档案对所有医生可见」，全网盟医生均可直接查阅您的历史健康档案"),
			AffectedCount:        affectedCount,
			SkippedPrivateCount:  skippedPrivateCount,
			UnlockedPrivateCount: unlockedPrivateCount,
			LockedRecordCount:    remainingLocked,
		}, nil
	case "HOSPITAL":
		hospPtr, err := validatePolicyTargetHospital(input.AuthTargetID)
		if err != nil {
			return nil, err
		}
		hosp := *hospPtr
		prepareGlobalLockHandling()
		auth, err := commitAndReplaceAuthorization(ReplaceAuthParams{PatientID: patientID, ScopeType: "ALL", TargetType: "HOSPITAL", TargetID: input.AuthTargetID, StartTime: startTime, EndTime: endTime, Now: now, ExtraRevokeAuths: extraRevokeAuths, ExtraRevokeReason: unlockReason})
		if err != nil {
			return nil, err
		}
		remainingLocked := lockedCount - unlockedPrivateCount
		return &SetRecordAccessPolicyResult{
			Auth:                 auth,
			AuditOp:              "SET_ALL_VISIBILITY",
			Message:              appendLockNotice(fmt.Sprintf("已成功开启「全部健康档案对 %s 全体医生可见」，策略已固化上链", hosp.Name)),
			AffectedCount:        affectedCount,
			SkippedPrivateCount:  skippedPrivateCount,
			UnlockedPrivateCount: unlockedPrivateCount,
			LockedRecordCount:    remainingLocked,
		}, nil
	case "DOCTOR":
		docPtr, err := validatePolicyTargetDoctor(input.AuthTargetID)
		if err != nil {
			return nil, err
		}
		doc := *docPtr
		prepareGlobalLockHandling()
		auth, err := commitAndReplaceAuthorization(ReplaceAuthParams{PatientID: patientID, ScopeType: "ALL", TargetType: "DOCTOR", TargetID: input.AuthTargetID, StartTime: startTime, EndTime: endTime, Now: now, ExtraRevokeAuths: extraRevokeAuths, ExtraRevokeReason: unlockReason})
		if err != nil {
			return nil, err
		}
		docName := doctorDisplayNameWithSuffix(doc)
		remainingLocked := lockedCount - unlockedPrivateCount
		return &SetRecordAccessPolicyResult{
			Auth:                 auth,
			AuditOp:              "SET_ALL_VISIBILITY",
			Message:              appendLockNotice(fmt.Sprintf("已成功开启「全部健康档案对 %s 可见」，策略已固化上链", docName)),
			AffectedCount:        affectedCount,
			SkippedPrivateCount:  skippedPrivateCount,
			UnlockedPrivateCount: unlockedPrivateCount,
			LockedRecordCount:    remainingLocked,
		}, nil
	case "PRIVATE":
		// 同步清理全局与非 PRIVATE 单条活跃授权，保留既有 SINGLE PRIVATE 锁基线
		if err := revokeAllNonPrivateAuthorizations(patientID, now); err != nil {
			return nil, err
		}
		return &SetRecordAccessPolicyResult{
			AuditOp:           "REVOKE_ALL_VISIBILITY",
			Message:           "已关闭全局公开并收回非私密单条授权，恢复为私密受控模式",
			AffectedCount:     totalRecords,
			LockedRecordCount: lockedCount,
		}, nil
	default:
		return nil, ErrUnsupportedPolicyType
	}
}

// findPatientSingleLockedRecords 查找患者当前生效中的单份 PRIVATE 锁定病历集合及其关联的单份授权（含排他 PRIVATE 基线与单份专属白名单）
func findPatientSingleLockedRecords(patientID uint64, now time.Time) (map[uint64]bool, []model.Authorization, error) {
	activeAuths, err := repository.DefaultAuthPolicyRepository.ListAuthorizations(patientID, "ACTIVE")
	if err != nil {
		return nil, nil, fmt.Errorf("查询患者单份隐私锁失败: %w", err)
	}
	lockedRecIDs := make(map[uint64]bool)
	for _, a := range activeAuths {
		if !a.IsActiveAt(now) {
			continue
		}
		if a.ScopeType == "SINGLE" && a.RecordID > 0 && a.AuthTargetType == "PRIVATE" {
			lockedRecIDs[a.RecordID] = true
		}
	}
	var toRevoke []model.Authorization
	for _, a := range activeAuths {
		if a.ScopeType == "SINGLE" && a.RecordID > 0 && lockedRecIDs[a.RecordID] {
			toRevoke = append(toRevoke, a)
		}
	}
	return lockedRecIDs, toRevoke, nil
}

// --- 内部辅助 ---

// commitAndReplaceAuthorization 原子替换指定作用域活跃授权：DB 事务先行提交（旧授权撤销 + 可选批量解锁隐私锁 + 排他 PRIVATE 基线 + 新授权），
// 提交成功后逐笔提交链上 REVOKE_AUTH / AUTHORIZATION 存证并回填 TxID，避免 DB 失败留下孤儿链上交易。
// 当 preservePrivateLock 为 true 时，保留该病历原有的 SINGLE PRIVATE 锁基线不予撤销；
// 当 ensureExclusivePrivateBaseline 为 true 时，若该单份病历尚无生效中的 SINGLE PRIVATE 锁基线，则在同事务中先写入一条更早时间戳的 SINGLE PRIVATE 排他基线，
// 确保单份显式策略（DOCTOR/HOSPITAL）严格覆盖并屏蔽全局 ALL_DOCTORS/ALL 授权，且单份授权撤销/过期后安全回退至私密态。
// ReplaceAuthParams 封装原子替换授权策略参数，替代原 12 参数长签名。
type ReplaceAuthParams struct {
	PatientID                      uint64
	ScopeType                      string
	RecordID                       uint64
	TargetType                     string
	TargetID                       uint64
	StartTime                      time.Time
	EndTime                        time.Time
	Now                            time.Time
	PreservePrivateLock            bool
	EnsureExclusivePrivateBaseline bool
	ExtraRevokeAuths               []model.Authorization
	ExtraRevokeReason              string
}

func commitAndReplaceAuthorization(p ReplaceAuthParams) (*model.Authorization, error) {
	patientID := p.PatientID
	scopeType := p.ScopeType
	recordID := p.RecordID
	targetType := p.TargetType
	targetID := p.TargetID
	startTime := p.StartTime
	endTime := p.EndTime
	now := p.Now
	preservePrivateLock := p.PreservePrivateLock
	ensureExclusivePrivateBaseline := p.EnsureExclusivePrivateBaseline
	extraRevokeAuths := p.ExtraRevokeAuths
	extraRevokeReason := p.ExtraRevokeReason
	oldAuths, err := repository.DefaultAuthPolicyRepository.FindActiveAuthorizationsForScope(patientID, scopeType, recordID)
	if err != nil {
		return nil, fmt.Errorf("查询待替换授权策略失败: %w", err)
	}
	oldIDs := make([]uint64, 0, len(oldAuths))
	oldToRevoke := make([]model.Authorization, 0, len(oldAuths))
	hasActivePrivateLock := false
	var latestPrivCreatedAt time.Time
	for _, oa := range oldAuths {
		if preservePrivateLock && oa.AuthTargetType == "PRIVATE" {
			if oa.IsActiveAt(now) {
				hasActivePrivateLock = true
				if oa.CreatedAt.After(latestPrivCreatedAt) {
					latestPrivCreatedAt = oa.CreatedAt
				}
			}
			continue
		}
		oldIDs = append(oldIDs, oa.ID)
		oldToRevoke = append(oldToRevoke, oa)
	}

	extraIDs := make([]uint64, 0, len(extraRevokeAuths))
	for _, ea := range extraRevokeAuths {
		extraIDs = append(extraIDs, ea.ID)
	}

	var privBaseline *model.Authorization
	if ensureExclusivePrivateBaseline && scopeType == "SINGLE" && recordID > 0 && !hasActivePrivateLock {
		privAuthNo := fmt.Sprintf("AUTHPRIV%s%s", now.Format("20060102"), randomHex3())
		privCreatedAt := now.Add(-time.Second)
		privBaseline = &model.Authorization{
			AuthNo:         privAuthNo,
			PatientID:      patientID,
			AuthTargetType: "PRIVATE",
			AuthTargetID:   0,
			ScopeType:      "SINGLE",
			RecordID:       recordID,
			StartTime:      privCreatedAt,
			EndTime:        now.Add(3650 * 24 * time.Hour),
			Status:         "ACTIVE",
			CreatedAt:      privCreatedAt,
		}
	}

	var newAuth *model.Authorization
	if targetType != "" {
		authNo := fmt.Sprintf("AUTH%s%s", now.Format("20060102"), randomHex3())
		newCreatedAt := now
		if hasActivePrivateLock && !newCreatedAt.After(latestPrivCreatedAt) {
			newCreatedAt = latestPrivCreatedAt.Add(time.Second)
		}
		newAuth = &model.Authorization{
			AuthNo:         authNo,
			PatientID:      patientID,
			AuthTargetType: targetType,
			AuthTargetID:   targetID,
			ScopeType:      scopeType,
			RecordID:       recordID,
			StartTime:      startTime,
			EndTime:        endTime,
			Status:         "ACTIVE",
			CreatedAt:      newCreatedAt,
		}
	}

	// 1. DB 事务先行提交，确保批量解锁、旧授权撤销、排他基线与新授权严格原子
	if err := repository.Transaction(func(tx *repository.TxRunner) error {
		if len(oldIDs) > 0 {
			if err := tx.Model(&model.Authorization{}).
				Where("id IN ? AND patient_id = ?", oldIDs, patientID).
				Updates(map[string]interface{}{"status": "REVOKED", "updated_at": now}); err != nil {
				return fmt.Errorf("更新旧授权撤销状态失败: %w", err)
			}
		}
		if len(extraIDs) > 0 {
			updates := map[string]interface{}{
				"status":     "REVOKED",
				"updated_at": now,
			}
			if extraRevokeReason != "" {
				updates["revoke_reason"] = extraRevokeReason
			}
			if err := tx.Model(&model.Authorization{}).
				Where("id IN ? AND patient_id = ?", extraIDs, patientID).
				Updates(updates); err != nil {
				return fmt.Errorf("更新批量解锁隐私锁状态失败: %w", err)
			}
		}
		// 先落排他 PRIVATE 基线再落单份白名单，确保自增 ID 与 CreatedAt 均满足 IsAuthorizationNewerThan(newAuth, privBaseline)
		if privBaseline != nil {
			if err := tx.Create(privBaseline); err != nil {
				return fmt.Errorf("持久化单份排他隐私基线失败: %w", err)
			}
		}
		if newAuth != nil {
			if err := tx.Create(newAuth); err != nil {
				return fmt.Errorf("持久化新授权策略失败: %w", err)
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	// 2. DB 提交成功后异步/补偿同步上链并回填 TxID
	for _, oa := range oldToRevoke {
		if oa.AuthNo == "" || blockchain.DefaultService == nil {
			continue
		}
		txID, _, cErr := CommitAssetWithCompensation("REVOKE_AUTH", oa.AuthNo, map[string]interface{}{
			"auth_no":    oa.AuthNo,
			"patient_id": patientID,
			"status":     "REVOKED",
			"timestamp":  now.Format(time.RFC3339),
		})
		if cErr != nil {
			AuditChainAnchoringPending(patientID, "REVOKE_AUTH", "AUTH", oa.AuthNo, 0, cErr)
		} else if txID != "" {
			_ = repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(oa.ID, map[string]interface{}{
				"revoke_tx_id": txID,
				"updated_at":   time.Now(),
			})
		}
	}

	for _, ea := range extraRevokeAuths {
		if ea.AuthNo == "" || blockchain.DefaultService == nil {
			continue
		}
		txID, _, cErr := CommitAssetWithCompensation("REVOKE_AUTH", ea.AuthNo, map[string]interface{}{
			"auth_no":    ea.AuthNo,
			"patient_id": patientID,
			"status":     "REVOKED",
			"reason":     "BATCH_UNLOCK_PRIVATE_RECORDS",
			"timestamp":  now.Format(time.RFC3339),
		})
		if cErr != nil {
			AuditChainAnchoringPending(patientID, "REVOKE_AUTH", "AUTH", ea.AuthNo, 0, cErr)
		} else if txID != "" {
			_ = repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(ea.ID, map[string]interface{}{
				"revoke_tx_id": txID,
				"updated_at":   time.Now(),
			})
		}
	}

	if privBaseline != nil {
		privTxID, _, privErr := CommitAssetWithCompensation("AUTHORIZATION", privBaseline.AuthNo, map[string]interface{}{
			"auth_no":     privBaseline.AuthNo,
			"patient_id":  patientID,
			"target_type": "PRIVATE",
			"target_id":   0,
			"scope":       "SINGLE",
			"record_id":   recordID,
			"status":      "ACTIVE",
			"expire_time": privBaseline.EndTime.Format(time.RFC3339),
			"timestamp":   privBaseline.CreatedAt.Format(time.RFC3339),
		})
		if privErr != nil {
			AuditChainAnchoringPending(patientID, "GRANT_AUTH", "AUTH", privBaseline.AuthNo, 0, privErr)
		} else if privTxID != "" {
			privBaseline.FabricTxID = privTxID
			_ = repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(privBaseline.ID, map[string]interface{}{
				"fabric_tx_id": privTxID,
				"updated_at":   time.Now(),
			})
		}
	}

	if newAuth != nil {
		txID, _, cErr := CommitAssetWithCompensation("AUTHORIZATION", newAuth.AuthNo, map[string]interface{}{
			"auth_no":     newAuth.AuthNo,
			"patient_id":  patientID,
			"target_type": targetType,
			"target_id":   targetID,
			"scope":       scopeType,
			"record_id":   recordID,
			"status":      "ACTIVE",
			"expire_time": endTime.Format(time.RFC3339),
			"timestamp":   now.Format(time.RFC3339),
		})
		if cErr != nil {
			AuditChainAnchoringPending(patientID, "GRANT_AUTH", "AUTH", newAuth.AuthNo, 0, cErr)
		} else if txID != "" {
			newAuth.FabricTxID = txID
			_ = repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(newAuth.ID, map[string]interface{}{
				"fabric_tx_id": txID,
				"updated_at":   time.Now(),
			})
		}
	}

	return newAuth, nil
}

// revokeAllNonPrivateAuthorizations 撤销患者名下全部非 PRIVATE 的活跃授权（覆盖 ALL 全局与 SINGLE 单条），保留 PRIVATE 锁基线（DB 先行后链上存证回填）
func revokeAllNonPrivateAuthorizations(patientID uint64, now time.Time) error {
	activeAuths, err := repository.DefaultAuthPolicyRepository.FindActiveAuthorizationsByPatient(patientID)
	if err != nil {
		return fmt.Errorf("查询患者活跃授权策略失败: %w", err)
	}
	if len(activeAuths) == 0 {
		return nil
	}
	revokeIDs := make([]uint64, 0, len(activeAuths))
	toRevoke := make([]model.Authorization, 0, len(activeAuths))
	for _, oa := range activeAuths {
		if oa.AuthTargetType == "PRIVATE" {
			continue
		}
		revokeIDs = append(revokeIDs, oa.ID)
		toRevoke = append(toRevoke, oa)
	}
	if len(revokeIDs) == 0 {
		return nil
	}
	if err := repository.Transaction(func(tx *repository.TxRunner) error {
		return tx.Model(&model.Authorization{}).
			Where("id IN ? AND patient_id = ?", revokeIDs, patientID).
			Updates(map[string]interface{}{"status": "REVOKED", "updated_at": now})
	}); err != nil {
		return err
	}
	for _, oa := range toRevoke {
		if oa.AuthNo == "" || blockchain.DefaultService == nil {
			continue
		}
		txID, _, cErr := CommitAssetWithCompensation("REVOKE_AUTH", oa.AuthNo, map[string]interface{}{
			"auth_no":    oa.AuthNo,
			"patient_id": patientID,
			"status":     "REVOKED",
			"timestamp":  now.Format(time.RFC3339),
		})
		if cErr != nil {
			AuditChainAnchoringPending(patientID, "REVOKE_AUTH", "AUTH", oa.AuthNo, 0, cErr)
		} else if txID != "" {
			_ = repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(oa.ID, map[string]interface{}{
				"revoke_tx_id": txID,
				"updated_at":   time.Now(),
			})
		}
	}
	return nil
}

// doctorDisplayNameWithSuffix 医生展示名（补齐"医生/医师"后缀）
func doctorDisplayNameWithSuffix(doctor model.User) string {
	docName := doctor.RealName
	if !strings.HasSuffix(docName, "医生") && !strings.HasSuffix(docName, "医师") {
		docName += " 医生"
	}
	return docName
}