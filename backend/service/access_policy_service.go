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
	Auth     *model.Authorization
	AuditOp  string // 审计操作类型
	Message  string // 面向用户的成功文案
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
		auth, err := commitAndReplaceAuthorization(patientID, "SINGLE", input.RecordID, "ALL_DOCTORS", 0, startTime, endTime, now, false)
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
		// 单点授权不得撤销原有的 SINGLE PRIVATE 锁基线，防止后续全局策略或同院同事越权绕过私密锁
		auth, err := commitAndReplaceAuthorization(patientID, "SINGLE", input.RecordID, "HOSPITAL", input.AuthTargetID, startTime, endTime, now, true)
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
		// 单点授权某位医生时不得撤销原有的 SINGLE PRIVATE 锁基线（DD-02 / Task 5）
		auth, err := commitAndReplaceAuthorization(patientID, "SINGLE", input.RecordID, "DOCTOR", input.AuthTargetID, startTime, endTime, now, true)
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
		auth, err := commitAndReplaceAuthorization(patientID, "SINGLE", input.RecordID, "PRIVATE", 0, now, now.Add(3650*24*time.Hour), now, false)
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
	PolicyType   string
	AuthTargetID uint64
	Days         int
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

	switch input.PolicyType {
	case "ALL_DOCTORS":
		auth, err := commitAndReplaceAuthorization(patientID, "ALL", 0, "ALL_DOCTORS", 0, startTime, endTime, now, false)
		if err != nil {
			return nil, err
		}
		return &SetRecordAccessPolicyResult{
			Auth:    auth,
			AuditOp: "SET_ALL_VISIBILITY",
			Message: "已成功开启「全部健康档案对所有医生可见」，全网盟医生均可直接查阅您的历史健康档案",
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
		auth, err := commitAndReplaceAuthorization(patientID, "ALL", 0, "HOSPITAL", input.AuthTargetID, startTime, endTime, now, false)
		if err != nil {
			return nil, err
		}
		return &SetRecordAccessPolicyResult{
			Auth:    auth,
			AuditOp: "SET_ALL_VISIBILITY",
			Message: fmt.Sprintf("已成功开启「全部健康档案对 %s 全体医生可见」，策略已固化上链", hosp.Name),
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
		auth, err := commitAndReplaceAuthorization(patientID, "ALL", 0, "DOCTOR", input.AuthTargetID, startTime, endTime, now, false)
		if err != nil {
			return nil, err
		}
		docName := doctorDisplayNameWithSuffix(doc)
		return &SetRecordAccessPolicyResult{
			Auth:    auth,
			AuditOp: "SET_ALL_VISIBILITY",
			Message: fmt.Sprintf("已成功开启「全部健康档案对 %s 可见」，策略已固化上链", docName),
		}, nil
	case "PRIVATE":
		// 同步清理全局与非 PRIVATE 单条活跃授权，保留既有 SINGLE PRIVATE 锁基线
		if err := revokeAllNonPrivateAuthorizations(patientID, now); err != nil {
			return nil, err
		}
		return &SetRecordAccessPolicyResult{
			AuditOp: "REVOKE_ALL_VISIBILITY",
			Message: "已关闭全局公开并收回非私密单条授权，恢复为私密受控模式",
		}, nil
	default:
		return nil, ErrUnsupportedPolicyType
	}
}

// --- 内部辅助 ---

// commitAndReplaceAuthorization 原子替换指定作用域活跃授权：链上撤销/新签存证完成后，在同一本地事务内撤销旧授权并创建新授权。
// 当 preservePrivateLock 为 true 时，保留该病历原有的 SINGLE PRIVATE 锁基线不予撤销。
func commitAndReplaceAuthorization(patientID uint64, scopeType string, recordID uint64, targetType string, targetID uint64, startTime, endTime, now time.Time, preservePrivateLock bool) (*model.Authorization, error) {
	oldAuths, err := repository.DefaultAuthPolicyRepository.FindActiveAuthorizationsForScope(patientID, scopeType, recordID)
	if err != nil {
		return nil, fmt.Errorf("查询待替换授权策略失败: %w", err)
	}
	oldIDs := make([]uint64, 0, len(oldAuths))
	for _, oa := range oldAuths {
		if preservePrivateLock && oa.AuthTargetType == "PRIVATE" {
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
			"timestamp":   now.Format(time.RFC3339),
		})
		if cErr != nil {
			// 授权存证失败时授权仍在本地生效（DB 为准），但必须显式审计"存证确认中"
			AuditChainAnchoringPending(patientID, "GRANT_AUTH", "AUTH", authNo, 0, cErr)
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
			CreatedAt:      now,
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