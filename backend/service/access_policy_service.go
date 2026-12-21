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
		auth, err := commitAndReplaceAuthorization(patientID, "SINGLE", input.RecordID, "ALL_DOCTORS", 0, startTime, endTime, now, false, false)
		if err != nil {
			return nil, err
		}
		return &SetRecordAccessPolicyResult{
			Auth:    auth,
			AuditOp: "SET_RECORD_VISIBILITY",
			Message: "已成功设置该病历为「全体医生可见」，所有医院执业医生可直接免审调阅，策略已固化上链",
		}, nil
	case "HOSPITAL":
		if input.AuthTargetID == 0 {
			return nil, ErrMissingTarget
		}
		hospPtr, err := repository.DefaultHospitalRepository.FindByID(input.AuthTargetID)
		if err != nil || hospPtr == nil {
			return nil, ErrHospitalNotFound
		}
		hosp := *hospPtr
		// PAT-02: 单份病历设为「仅限指定医院」时自动建立/保留 SINGLE PRIVATE 排他基线，严格屏蔽全局 ALL_DOCTORS/ALL 回落
		auth, err := commitAndReplaceAuthorization(patientID, "SINGLE", input.RecordID, "HOSPITAL", input.AuthTargetID, startTime, endTime, now, true, true)
		if err != nil {
			return nil, err
		}
		return &SetRecordAccessPolicyResult{
			Auth:    auth,
			AuditOp: "SET_RECORD_VISIBILITY",
			Message: fmt.Sprintf("已成功设置该病历为「%s」全体医生可见，策略已固化上链", hosp.Name),
		}, nil
	case "DOCTOR":
		if input.AuthTargetID == 0 {
			return nil, ErrMissingTarget
		}
		docPtr, err := repository.DefaultUserRepository.FindDoctorByID(input.AuthTargetID)
		if err != nil || docPtr == nil {
			return nil, ErrDoctorNotFound
		}
		doc := *docPtr
		// PAT-02: 单份病历设为「仅限指定医生」时自动建立/保留 SINGLE PRIVATE 排他基线，严格屏蔽全局 ALL_DOCTORS/ALL 回落
		auth, err := commitAndReplaceAuthorization(patientID, "SINGLE", input.RecordID, "DOCTOR", input.AuthTargetID, startTime, endTime, now, true, true)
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
		auth, err := commitAndReplaceAuthorization(patientID, "SINGLE", input.RecordID, "PRIVATE", 0, now, now.Add(3650*24*time.Hour), now, false, false)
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

	prepareGlobalLockHandling := func() error {
		if input.UnlockPrivateRecords && lockedCount > 0 {
			if err := revokeSingleLockedAuthorizations(patientID, lockedAuths, now); err != nil {
				return err
			}
			unlockedPrivateCount = lockedCount
			affectedCount = totalRecords
			return nil
		}
		skippedPrivateCount = lockedCount
		if totalRecords >= lockedCount {
			affectedCount = totalRecords - lockedCount
		}
		return nil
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
		if err := prepareGlobalLockHandling(); err != nil {
			return nil, err
		}
		auth, err := commitAndReplaceAuthorization(patientID, "ALL", 0, "ALL_DOCTORS", 0, startTime, endTime, now, false, false)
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
		if input.AuthTargetID == 0 {
			return nil, ErrMissingTarget
		}
		hospPtr, err := repository.DefaultHospitalRepository.FindByID(input.AuthTargetID)
		if err != nil || hospPtr == nil {
			return nil, ErrHospitalNotFound
		}
		hosp := *hospPtr
		if err := prepareGlobalLockHandling(); err != nil {
			return nil, err
		}
		auth, err := commitAndReplaceAuthorization(patientID, "ALL", 0, "HOSPITAL", input.AuthTargetID, startTime, endTime, now, false, false)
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
		if input.AuthTargetID == 0 {
			return nil, ErrMissingTarget
		}
		docPtr, err := repository.DefaultUserRepository.FindDoctorByID(input.AuthTargetID)
		if err != nil || docPtr == nil {
			return nil, ErrDoctorNotFound
		}
		doc := *docPtr
		if err := prepareGlobalLockHandling(); err != nil {
			return nil, err
		}
		auth, err := commitAndReplaceAuthorization(patientID, "ALL", 0, "DOCTOR", input.AuthTargetID, startTime, endTime, now, false, false)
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

// revokeSingleLockedAuthorizations 撤销单份 PRIVATE 锁定病历关联的单份隐私锁与专属授权，并提交链上 REVOKE_AUTH 存证补偿
func revokeSingleLockedAuthorizations(patientID uint64, lockedAuths []model.Authorization, now time.Time) error {
	if len(lockedAuths) == 0 {
		return nil
	}
	ids := make([]uint64, 0, len(lockedAuths))
	for _, oa := range lockedAuths {
		ids = append(ids, oa.ID)
		if oa.AuthNo != "" && blockchain.DefaultService != nil {
			if _, _, cErr := CommitAssetWithCompensation("REVOKE_AUTH", oa.AuthNo, map[string]interface{}{
				"auth_no":    oa.AuthNo,
				"patient_id": patientID,
				"status":     "REVOKED",
				"reason":     "BATCH_UNLOCK_PRIVATE_RECORDS",
				"timestamp":  now.Format(time.RFC3339),
			}); cErr != nil {
				AuditChainAnchoringPending(patientID, "REVOKE_AUTH", "AUTH", oa.AuthNo, 0, cErr)
			}
		}
	}
	return repository.Transaction(func(tx *repository.TxRunner) error {
		return tx.Model(&model.Authorization{}).
			Where("id IN ? AND patient_id = ?", ids, patientID).
			Updates(map[string]interface{}{
				"status":        "REVOKED",
				"revoke_reason": "患者批量开放全部档案时明确勾选解除单份隐私锁",
				"updated_at":    now,
			})
	})
}

// --- 内部辅助 ---

// commitAndReplaceAuthorization 原子替换指定作用域活跃授权：链上撤销/新签存证完成后，在同一本地事务内撤销旧授权并创建新授权。
// 当 preservePrivateLock 为 true 时，保留该病历原有的 SINGLE PRIVATE 锁基线不予撤销；
// 当 ensureExclusivePrivateBaseline 为 true 时，若该单份病历尚无生效中的 SINGLE PRIVATE 锁基线，则在同事务中先写入一条更早时间戳的 SINGLE PRIVATE 排他基线，
// 确保单份显式策略（DOCTOR/HOSPITAL）严格覆盖并屏蔽全局 ALL_DOCTORS/ALL 授权，且单份授权撤销/过期后安全回退至私密态。
func commitAndReplaceAuthorization(patientID uint64, scopeType string, recordID uint64, targetType string, targetID uint64, startTime, endTime, now time.Time, preservePrivateLock bool, ensureExclusivePrivateBaseline bool) (*model.Authorization, error) {
	oldAuths, err := repository.DefaultAuthPolicyRepository.FindActiveAuthorizationsForScope(patientID, scopeType, recordID)
	if err != nil {
		return nil, fmt.Errorf("查询待替换授权策略失败: %w", err)
	}
	oldIDs := make([]uint64, 0, len(oldAuths))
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
		if oa.AuthNo != "" && blockchain.DefaultService != nil {
			if _, _, cErr := CommitAssetWithCompensation("REVOKE_AUTH", oa.AuthNo, map[string]interface{}{
				"auth_no":    oa.AuthNo,
				"patient_id": patientID,
				"status":     "REVOKED",
				"timestamp":  now.Format(time.RFC3339),
			}); cErr != nil {
				// 撤销存证失败不得静默——落显式审计标记"存证确认中"，补偿队列已接手重放
				AuditChainAnchoringPending(patientID, "REVOKE_AUTH", "AUTH", oa.AuthNo, 0, cErr)
			}
		}
	}

	var privBaseline *model.Authorization
	if ensureExclusivePrivateBaseline && scopeType == "SINGLE" && recordID > 0 && !hasActivePrivateLock {
		privAuthNo := fmt.Sprintf("AUTHPRIV%s%s", now.Format("20060102"), randomHex3())
		privTxID, _, privErr := CommitAssetWithCompensation("AUTHORIZATION", privAuthNo, map[string]interface{}{
			"auth_no":     privAuthNo,
			"patient_id":  patientID,
			"target_type": "PRIVATE",
			"target_id":   0,
			"scope":       "SINGLE",
			"record_id":   recordID,
			"status":      "ACTIVE",
			"expire_time": now.Add(3650 * 24 * time.Hour).Format(time.RFC3339),
			"timestamp":   now.Add(-time.Second).Format(time.RFC3339),
		})
		if privErr != nil {
			AuditChainAnchoringPending(patientID, "GRANT_AUTH", "AUTH", privAuthNo, 0, privErr)
		}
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
			FabricTxID:     privTxID,
			CreatedAt:      privCreatedAt,
		}
	}

	var newAuth *model.Authorization
	if targetType != "" {
		authNo := fmt.Sprintf("AUTH%s%s", now.Format("20060102"), randomHex3())
		txID, _, cErr := CommitAssetWithCompensation("AUTHORIZATION", authNo, map[string]interface{}{
			"auth_no":     authNo,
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
			// 授权存证失败时授权仍在本地生效（DB 为准），但必须显式审计"存证确认中"
			AuditChainAnchoringPending(patientID, "GRANT_AUTH", "AUTH", authNo, 0, cErr)
		}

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
			FabricTxID:     txID,
			CreatedAt:      newCreatedAt,
		}
	}

	if err := repository.Transaction(func(tx *repository.TxRunner) error {
		if len(oldIDs) > 0 {
			if err := tx.Model(&model.Authorization{}).
				Where("id IN ? AND patient_id = ?", oldIDs, patientID).
				Updates(map[string]interface{}{"status": "REVOKED"}); err != nil {
				return fmt.Errorf("更新旧授权撤销状态失败: %w", err)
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
	return newAuth, nil
}

// revokeAllNonPrivateAuthorizations 撤销患者名下全部非 PRIVATE 的活跃授权（覆盖 ALL 全局与 SINGLE 单条），保留 PRIVATE 锁基线
func revokeAllNonPrivateAuthorizations(patientID uint64, now time.Time) error {
	activeAuths, err := repository.DefaultAuthPolicyRepository.FindActiveAuthorizationsByPatient(patientID)
	if err != nil {
		return fmt.Errorf("查询患者活跃授权策略失败: %w", err)
	}
	if len(activeAuths) == 0 {
		return nil
	}
	revokeIDs := make([]uint64, 0, len(activeAuths))
	for _, oa := range activeAuths {
		if oa.AuthTargetType == "PRIVATE" {
			continue
		}
		revokeIDs = append(revokeIDs, oa.ID)
		if oa.AuthNo != "" && blockchain.DefaultService != nil {
			if _, _, cErr := CommitAssetWithCompensation("REVOKE_AUTH", oa.AuthNo, map[string]interface{}{
				"auth_no":    oa.AuthNo,
				"patient_id": patientID,
				"status":     "REVOKED",
				"timestamp":  now.Format(time.RFC3339),
			}); cErr != nil {
				AuditChainAnchoringPending(patientID, "REVOKE_AUTH", "AUTH", oa.AuthNo, 0, cErr)
			}
		}
	}
	if len(revokeIDs) == 0 {
		return nil
	}
	return repository.Transaction(func(tx *repository.TxRunner) error {
		return tx.Model(&model.Authorization{}).
			Where("id IN ? AND patient_id = ?", revokeIDs, patientID).
			Updates(map[string]interface{}{"status": "REVOKED"})
	})
}

// doctorDisplayNameWithSuffix 医生展示名（补齐"医生/医师"后缀）
func doctorDisplayNameWithSuffix(doctor model.User) string {
	docName := doctor.RealName
	if !strings.HasSuffix(docName, "医生") && !strings.HasSuffix(docName, "医师") {
		docName += " 医生"
	}
	return docName
}