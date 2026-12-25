package service

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
)

// MaxChainCompensationRetries 补偿任务最大重试次数；超过后标记 FAILED 转人工介入，
// 避免持续失败的存证无限占用重放队列。
const (
	MaxChainCompensationRetries = 10
	staleProcessingTimeout      = 5 * time.Minute
	baseCompensationBackoff     = 15 * time.Second
	maxCompensationBackoff      = 30 * time.Minute
)

// isChainAlreadyExistsOrTerminalErr 判断链码/模拟账本返回是否为“资产已存在”或“已处于终态”，
// 表明先前请求已在链上提交成功，应走读回幂等收敛为 DONE，而非重复重试至死信。
func isChainAlreadyExistsOrTerminalErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "已存在") ||
		strings.Contains(msg, "already exists") ||
		strings.Contains(msg, "终态") ||
		strings.Contains(msg, "already in terminal") ||
		strings.Contains(msg, "禁止重复裁决") ||
		strings.Contains(msg, "禁止重复覆盖")
}

// CompensationBackoffDuration 计算指数退避间隔：15s * 2^(retryCount-1)，上限 30 分钟
func CompensationBackoffDuration(retryCount int) time.Duration {
	if retryCount <= 0 {
		return 0
	}
	shift := retryCount - 1
	if shift > 10 {
		shift = 10
	}
	d := baseCompensationBackoff << uint(shift)
	if d > maxCompensationBackoff {
		return maxCompensationBackoff
	}
	return d
}

// CommitAssetWithCompensation (WP-10) 统一链上存证提交入口：
// 检查 CommitAsset 返回的 err；失败时记录结构化错误上下文、将关联病历置为 RETRYING 状态，
// 并插入 ConsistencyTask 补偿任务，由 ConsistencyService 后台自动对账补齐缺失的链上交易。
func CommitAssetWithCompensation(businessType, businessID string, payload map[string]interface{}) (string, uint64, error) {
	txID, height, err := blockchain.DefaultService.CommitAsset(businessType, businessID, payload)
	if err == nil {
		return txID, height, nil
	}

	log.Printf("[ChainCompensation] ❌ 链上存证失败 business_type=%s business_id=%s err=%v", businessType, businessID, err)
	payloadJSON, _ := json.Marshal(payload)

	if repository.IsDBInitialized() {
		if businessType == "MEDICAL_RECORD" {
			if dbErr := repository.DefaultConsistencyRepository.MarkRecordSyncRetryingByNo(businessID, fmt.Sprintf("链上存证失败待补偿: %v", err)); dbErr != nil {
				log.Printf("[ChainCompensation] ⚠️ 更新病历补偿状态失败 record_no=%s err=%v", businessID, dbErr)
			}
		}

		matchPayload := businessType == "EMERGENCY_AUDIT" || businessType == "EMERGENCY_STATUS"
		exists, err2 := repository.DefaultConsistencyRepository.ExistsActiveTask(businessType, businessID, string(payloadJSON), matchPayload)
		if err2 != nil {
			log.Printf("[ChainCompensation] ⚠️ 查询补偿任务状态失败 business_id=%s err=%v", businessID, err2)
		} else if !exists {
			task := model.ConsistencyTask{
				BusinessType: businessType,
				BusinessID:   businessID,
				PayloadJSON:  string(payloadJSON),
				Status:       "PENDING_RETRY",
				RetryCount:   0,
				LastError:    err.Error(),
				CreatedAt:    time.Now(),
				UpdatedAt:    time.Now(),
			}
			if err3 := repository.DefaultConsistencyRepository.CreateTask(&task); err3 != nil {
				log.Printf("[ChainCompensation] ⚠️ 写入补偿任务失败 business_id=%s err=%v", businessID, err3)
			} else {
				log.Printf("[ChainCompensation] 📌 已登记链上补偿任务 task_id=%d business_type=%s business_id=%s", task.ID, businessType, businessID)
			}
		}
	}

	return "", 0, err
}

// ProcessPendingConsistencyTasks 后台处理补偿任务队列（幂等、条件原子抢占、指数退避与链码已存在/终态收敛）
func ProcessPendingConsistencyTasks() (processed int, recovered int) {
	processed, recovered, _ = ProcessPendingConsistencyTasksWithProcessed()
	return processed, recovered
}

// ProcessPendingConsistencyTasksWithProcessed 执行一轮补偿队列消费并返回本轮处理过的 MEDICAL_RECORD 编号集合，
// 供维护协程向 ReconcileAllPendingOrFailedExcluding 去重，防止同 Tick 内双重试。
func ProcessPendingConsistencyTasksWithProcessed() (processed int, recovered int, processedMedicalRecords map[string]bool) {
	processedMedicalRecords = make(map[string]bool)
	if !repository.IsDBInitialized() {
		return 0, 0, processedMedicalRecords
	}

	now := time.Now()
	_ = repository.DefaultConsistencyRepository.RecoverStaleProcessingTasks(now.Add(-staleProcessingTimeout), now)

	tasks, err := repository.DefaultConsistencyRepository.ListDuePendingTasks(now, 50)
	if err != nil {
		return 0, 0, processedMedicalRecords
	}

	blockedBusinessIDs := make(map[string]bool)
	for _, t := range tasks {
		if t.BusinessID != "" && shouldBlockTaskForCausalOrder(&t, blockedBusinessIDs) {
			continue
		}
		claimRows, claimErr := repository.DefaultConsistencyRepository.ClaimPendingTask(t.ID, time.Now())
		if claimErr != nil || claimRows == 0 {
			continue
		}

		processed++
		recoveredOne, terminalConflict := executeClaimedConsistencyTask(&t, processedMedicalRecords)
		if recoveredOne {
			recovered++
			if dErr := repository.DefaultConsistencyRepository.MarkTaskDoneFromProcessing(t.ID, time.Now()); dErr != nil {
				log.Printf("[ChainCompensation] ⚠️ 补偿任务标记 DONE 失败 task_id=%d business_type=%s business_id=%s err=%v", t.ID, t.BusinessType, t.BusinessID, dErr)
			}
			continue
		}
		scheduleTaskRetryOrFail(&t, terminalConflict, blockedBusinessIDs)
	}
	return processed, recovered, processedMedicalRecords
}

func shouldBlockTaskForCausalOrder(t *model.ConsistencyTask, blockedBusinessIDs map[string]bool) bool {
	if blockedBusinessIDs[t.BusinessID] {
		return true
	}
	if earlierFailed, err := repository.DefaultConsistencyRepository.CountEarlierFailedTasks(t.ID, t.BusinessID); err == nil && earlierFailed > 0 {
		_ = repository.DefaultConsistencyRepository.MarkTaskFailedCascade(t.ID, "前置因果补偿任务已耗尽重试失败，级联阻塞转人工介入", time.Now())
		blockedBusinessIDs[t.BusinessID] = true
		return true
	}
	if earlierActive, err := repository.DefaultConsistencyRepository.FindEarliestEarlierActiveTask(t.ID, t.BusinessID); err == nil && earlierActive != nil && earlierActive.ID > 0 {
		if earlierActive.NextRetryAt != nil && earlierActive.NextRetryAt.After(time.Now()) {
			_ = repository.DefaultConsistencyRepository.DeferPendingTask(t.ID, earlierActive.NextRetryAt, time.Now())
		}
		blockedBusinessIDs[t.BusinessID] = true
		return true
	}
	return false
}

func executeClaimedConsistencyTask(t *model.ConsistencyTask, processedMedicalRecords map[string]bool) (recoveredOne bool, terminalConflict bool) {
	if t.BusinessType == "MEDICAL_RECORD" {
		processedMedicalRecords[t.BusinessID] = true
		rec, err := repository.DefaultMedicalRepository.RecordByNoSimple(t.BusinessID)
		if err != nil {
			t.LastError = fmt.Sprintf("关联病历不存在: %v", err)
			return false, false
		}
		if _, rErr := DefaultConsistencyService.ReconcileRecord(rec.ID); rErr != nil {
			t.LastError = rErr.Error()
			return false, false
		}
		return true, false
	}

	if t.BusinessType == "REVOKE_AUTH" || t.BusinessType == "AUTH_REVOKE" {
		if existingAuth, aErr := repository.DefaultAuthPolicyRepository.FindAuthorizationByNo(t.BusinessID); aErr == nil && existingAuth != nil {
			if existingAuth.Status == "REVOKED" && existingAuth.RevokeTxID != "" {
				return true, false
			}
		}
	}

	payload := make(map[string]interface{})
	if t.PayloadJSON != "" {
		if uErr := json.Unmarshal([]byte(t.PayloadJSON), &payload); uErr != nil {
			log.Printf("[ChainCompensation] ⚠️ 补偿任务载荷解析失败 task_id=%d err=%v", t.ID, uErr)
		}
	}
	replayTxID, _, cErr := blockchain.DefaultService.CommitAsset(t.BusinessType, t.BusinessID, payload)
	if cErr != nil {
		if isChainAlreadyExistsOrTerminalErr(cErr) {
			converged, conflict := confirmOnChainIdempotentState(t.BusinessType, t.BusinessID, payload, cErr)
			if converged {
				convergeLocalEntityOnAlreadyExists(t.BusinessType, t.BusinessID)
				log.Printf("[ChainCompensation] ✅ 链上资产已存在/终态一致，读回幂等收敛 DONE task_id=%d type=%s id=%s", t.ID, t.BusinessType, t.BusinessID)
				return true, false
			}
			if conflict {
				t.LastError = fmt.Sprintf("链上终态与待补偿裁决冲突，禁止自动标 DONE，转人工介入: %v", cErr)
				return false, true
			}
		}
		t.LastError = cErr.Error()
		return false, false
	}
	writeBackReplayedEntity(t.BusinessType, t.BusinessID, replayTxID)
	return true, false
}

func scheduleTaskRetryOrFail(t *model.ConsistencyTask, terminalConflict bool, blockedBusinessIDs map[string]bool) {
	if t.BusinessID != "" {
		blockedBusinessIDs[t.BusinessID] = true
	}
	nextRetry := t.RetryCount + 1
	nextStatus := "PENDING_RETRY"
	var nextRetryAt *time.Time
	if terminalConflict || nextRetry >= MaxChainCompensationRetries {
		nextStatus = "FAILED"
		log.Printf("[ChainCompensation] ❌ 补偿任务终态失败转人工介入 task_id=%d business_type=%s business_id=%s conflict=%v last_error=%s",
			t.ID, t.BusinessType, t.BusinessID, terminalConflict, t.LastError)
	} else {
		target := time.Now().Add(CompensationBackoffDuration(nextRetry))
		nextRetryAt = &target
	}
	if rErr := repository.DefaultConsistencyRepository.MarkTaskRetryOrFailed(t.ID, nextStatus, nextRetry, t.LastError, nextRetryAt, time.Now()); rErr != nil {
		log.Printf("[ChainCompensation] ⚠️ 补偿任务回写重试计数失败 task_id=%d err=%v", t.ID, rErr)
	}
}

func confirmOnChainIdempotentState(businessType, businessID string, payload map[string]interface{}, commitErr error) (converged bool, terminalConflict bool) {
	if blockchain.DefaultService == nil {
		return false, false
	}
	switch businessType {
	case "EMERGENCY_AUDIT", "EMERGENCY_STATUS":
		wantStatus := strings.ToUpper(chainStringField(payload, "audit_status", "new_status", "status"))
		if blockchain.DefaultService.IsLiveFabric() {
			errMsg := ""
			if commitErr != nil {
				errMsg = strings.ToUpper(commitErr.Error())
			}
			if strings.Contains(errMsg, "CLOSED_VIOLATION") {
				return wantStatus == "CLOSED_VIOLATION", wantStatus != "CLOSED_VIOLATION"
			}
			if strings.Contains(errMsg, "CLOSED_APPROVED") {
				return wantStatus == "CLOSED_APPROVED", wantStatus != "CLOSED_APPROVED"
			}
			return false, false
		}
		data, ok := blockchain.DefaultService.QueryAsset("EMERG_" + businessID)
		if !ok || data == nil {
			return false, false
		}
		onChainStatus := strings.ToUpper(chainStringField(data, "audit_status", "status"))
		if wantStatus != "" && onChainStatus == wantStatus {
			return true, false
		}
		if onChainStatus == "CLOSED_APPROVED" || onChainStatus == "CLOSED_VIOLATION" {
			return false, true
		}
		return false, false
	case "REVOKE_AUTH", "AUTH_REVOKE":
		if blockchain.DefaultService.IsLiveFabric() {
			return commitErr != nil && strings.Contains(strings.ToUpper(commitErr.Error()), "REVOKED"), false
		}
		data, ok := blockchain.DefaultService.QueryAsset("AUTH_" + businessID)
		if !ok || data == nil {
			return false, false
		}
		return strings.EqualFold(chainStringField(data, "status"), "REVOKED"), false
	case "AUTHORIZATION", "AUTHORIZATION_KEY", "AUTH_RECORD":
		if blockchain.DefaultService.IsLiveFabric() {
			return true, false
		}
		_, ok := blockchain.DefaultService.QueryAsset("AUTH_" + businessID)
		return ok, false
	case "EMERGENCY", "EMERGENCY_ACCESS", "EMERGENCY_RECORD":
		if blockchain.DefaultService.IsLiveFabric() {
			return true, false
		}
		_, ok := blockchain.DefaultService.QueryAsset("EMERG_" + businessID)
		return ok, false
	case "AUDIT", "AUDIT_LOG", "AUDIT_RECORD":
		if blockchain.DefaultService.IsLiveFabric() {
			return true, false
		}
		_, ok := blockchain.DefaultService.QueryAsset("AUDIT_" + businessID)
		return ok, false
	default:
		return true, false
	}
}

func convergeLocalEntityOnAlreadyExists(businessType, businessID string) {
	if !repository.IsDBInitialized() {
		return
	}
	recoveredTxID, _ := recoverEntityTxMeta(businessType, businessID)
	now := time.Now()
	switch businessType {
	case "AUTHORIZATION", "AUTHORIZATION_KEY", "AUTH_RECORD":
		if recoveredTxID != "" {
			_ = repository.DefaultConsistencyRepository.BackfillAuthorizationTxID(businessID, recoveredTxID, true, now)
		}
	case "REVOKE_AUTH", "AUTH_REVOKE":
		_ = repository.DefaultConsistencyRepository.MarkAuthorizationRevokedTx(businessID, recoveredTxID, now)
	case "EMERGENCY_AUDIT", "EMERGENCY_ACCESS", "EMERGENCY", "EMERGENCY_STATUS":
		if recoveredTxID != "" {
			_ = repository.DefaultConsistencyRepository.BackfillEmergencyTxID(businessID, recoveredTxID, true)
		}
	case "AUDIT", "AUDIT_LOG", "AUDIT_RECORD":
		if recoveredTxID != "" {
			_ = repository.DefaultConsistencyRepository.BackfillAuditLogTxID(businessID, recoveredTxID, true)
		}
	}
}

func writeBackReplayedEntity(businessType, businessID, replayTxID string) {
	now := time.Now()
	switch businessType {
	case "AUTHORIZATION", "AUTHORIZATION_KEY", "AUTH_RECORD":
		if uErr := repository.DefaultConsistencyRepository.BackfillAuthorizationTxID(businessID, replayTxID, false, now); uErr != nil {
			log.Printf("[ChainCompensation] ⚠️ 回写授权 fabric_tx_id 失败 auth_no=%s txID=%s err=%v", businessID, replayTxID, uErr)
		}
	case "REVOKE_AUTH", "AUTH_REVOKE":
		if uErr := repository.DefaultConsistencyRepository.MarkAuthorizationRevokedTx(businessID, replayTxID, now); uErr != nil {
			log.Printf("[ChainCompensation] ⚠️ 回写授权撤销 revoke_tx_id 失败 auth_no=%s txID=%s err=%v", businessID, replayTxID, uErr)
		}
	case "EMERGENCY_ACCESS", "EMERGENCY":
		if uErr := repository.DefaultConsistencyRepository.BackfillEmergencyTxID(businessID, replayTxID, false); uErr != nil {
			log.Printf("[ChainCompensation] ⚠️ 回写紧急事件 fabric_tx_id 失败 event_no=%s txID=%s err=%v", businessID, replayTxID, uErr)
		}
	case "EMERGENCY_AUDIT", "EMERGENCY_STATUS":
		if uErr := repository.DefaultConsistencyRepository.BackfillEmergencyTxID(businessID, replayTxID, true); uErr != nil {
			log.Printf("[ChainCompensation] ⚠️ 回写紧急审核 fabric_tx_id 失败 event_no=%s txID=%s err=%v", businessID, replayTxID, uErr)
		}
	case "AUDIT", "AUDIT_LOG", "AUDIT_RECORD":
		if uErr := repository.DefaultConsistencyRepository.BackfillAuditLogTxID(businessID, replayTxID, false); uErr != nil {
			log.Printf("[ChainCompensation] ⚠️ 回写审计日志 fabric_tx_id 失败 log_id=%s txID=%s err=%v", businessID, replayTxID, uErr)
		}
	}
}
