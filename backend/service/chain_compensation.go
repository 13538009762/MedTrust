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
// 返回 (txID, height, err) 与底层 CommitAsset 一致；err 非空时调用方应中断后续本地写入或按业务降级。
func CommitAssetWithCompensation(businessType, businessID string, payload map[string]interface{}) (string, uint64, error) {
	txID, height, err := blockchain.DefaultService.CommitAsset(businessType, businessID, payload)
	if err == nil {
		return txID, height, nil
	}

	log.Printf("[ChainCompensation] ❌ 链上存证失败 business_type=%s business_id=%s err=%v", businessType, businessID, err)

	// WP-10: 序列化原始载荷，供补偿重放时对全业务类型自动上链
	payloadJSON, _ := json.Marshal(payload)

	// 1. 关联病历置为 RETRYING，纳入 ReconcileAllPendingOrFailed 扫描范围
	if repository.DB != nil {
		if businessType == "MEDICAL_RECORD" {
			if dbErr := repository.DB.Model(&model.MedicalRecord{}).
				Where("record_no = ?", businessID).
				Updates(map[string]interface{}{
					"sync_status": SyncStatusRetrying,
					"sync_error":  fmt.Sprintf("链上存证失败待补偿: %v", err),
				}).Error; dbErr != nil {
				log.Printf("[ChainCompensation] ⚠️ 更新病历补偿状态失败 record_no=%s err=%v", businessID, dbErr)
			}
		}

		// 2. 幂等插入补偿任务：
		// - 多状态跃迁业务 (EMERGENCY_AUDIT / EMERGENCY_STATUS)：仅在存在完全相同的 (business_type, business_id, payload_json) 活跃任务时去重，绝不吞掉后续跃迁（如 UNDER_INVESTIGATION -> CLOSED_VIOLATION 或重开）！
		// - 一次性建单业务：同 (business_type, business_id) 已有 PENDING_RETRY / PROCESSING 任务时不重复入队。
		var existing model.ConsistencyTask
		var err2 error
		if businessType == "EMERGENCY_AUDIT" || businessType == "EMERGENCY_STATUS" {
			err2 = repository.DB.Where("business_type = ? AND business_id = ? AND payload_json = ? AND status IN (?)",
				businessType, businessID, string(payloadJSON), []string{"PENDING_RETRY", "PROCESSING"}).First(&existing).Error
		} else {
			err2 = repository.DB.Where("business_type = ? AND business_id = ? AND status IN (?)",
				businessType, businessID, []string{"PENDING_RETRY", "PROCESSING"}).First(&existing).Error
		}
		if repository.IsRecordNotFound(err2) {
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
			if err3 := repository.DB.Create(&task).Error; err3 != nil {
				log.Printf("[ChainCompensation] ⚠️ 写入补偿任务失败 business_id=%s err=%v", businessID, err3)
			} else {
				log.Printf("[ChainCompensation] 📌 已登记链上补偿任务 task_id=%d business_type=%s business_id=%s", task.ID, businessType, businessID)
			}
		} else if err2 != nil {
			log.Printf("[ChainCompensation] ⚠️ 查询补偿任务状态失败 business_id=%s err=%v", businessID, err2)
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
	if repository.DB == nil {
		return 0, 0, processedMedicalRecords
	}

	now := time.Now()
	// 回收崩溃遗留的超时 PROCESSING 任务，避免永久悬挂
	_ = repository.DB.Model(&model.ConsistencyTask{}).
		Where("status = ? AND updated_at < ?", "PROCESSING", now.Add(-staleProcessingTimeout)).
		Updates(map[string]interface{}{
			"status":     "PENDING_RETRY",
			"updated_at": now,
		}).Error

	var tasks []model.ConsistencyTask
	if err := repository.DB.
		Where("status = ? AND (next_retry_at IS NULL OR next_retry_at <= ?)", "PENDING_RETRY", now).
		Order("id asc").
		Limit(50).
		Find(&tasks).Error; err != nil {
		return 0, 0, processedMedicalRecords
	}

	blockedBusinessIDs := make(map[string]bool)
	for _, t := range tasks {
		// SUP-08: 同一 business_id 严格因果保序（例如 REVOKE_AUTH 绝不抢跑在未成功的 AUTHORIZATION 之前，EMERGENCY_AUDIT 严格按态序重放）
		if t.BusinessID != "" {
			if blockedBusinessIDs[t.BusinessID] {
				continue
			}
			// 若存在更早的终态 FAILED 前驱任务，级联置为 FAILED 转人工介入，杜绝永远滞留 PENDING_RETRY 饿死 Limit(50)
			var earlierFailed int64
			if err := repository.DB.Model(&model.ConsistencyTask{}).
				Where("id < ? AND business_id = ? AND status = 'FAILED'", t.ID, t.BusinessID).
				Count(&earlierFailed).Error; err == nil && earlierFailed > 0 {
				_ = repository.DB.Model(&model.ConsistencyTask{}).
					Where("id = ? AND status = 'PENDING_RETRY'", t.ID).
					Updates(map[string]interface{}{
						"status":        "FAILED",
						"last_error":    "前置因果补偿任务已耗尽重试失败，级联阻塞转人工介入",
						"next_retry_at": nil,
						"updated_at":    time.Now(),
					}).Error
				blockedBusinessIDs[t.BusinessID] = true
				continue
			}
			var earlierActive model.ConsistencyTask
			if err := repository.DB.Model(&model.ConsistencyTask{}).
				Where("id < ? AND business_id = ? AND status IN ('PENDING_RETRY', 'PROCESSING')", t.ID, t.BusinessID).
				Order("id asc").
				First(&earlierActive).Error; err == nil && earlierActive.ID > 0 {
				// 若前驱尚在退避窗口中，同步延后本任务 next_retry_at 防止每轮空占 Limit(50) 队头
				if earlierActive.NextRetryAt != nil && earlierActive.NextRetryAt.After(time.Now()) {
					_ = repository.DB.Model(&model.ConsistencyTask{}).
						Where("id = ? AND status = 'PENDING_RETRY'", t.ID).
						Updates(map[string]interface{}{
							"next_retry_at": earlierActive.NextRetryAt,
							"updated_at":    time.Now(),
						}).Error
				}
				blockedBusinessIDs[t.BusinessID] = true
				continue
			}
		}

		// 条件原子抢占：仅成功将 PENDING_RETRY -> PROCESSING 的 worker 执行上链，杜绝并发双提交
		claimTime := time.Now()
		claimRes := repository.DB.Model(&model.ConsistencyTask{}).
			Where("id = ? AND status = ? AND (next_retry_at IS NULL OR next_retry_at <= ?)", t.ID, "PENDING_RETRY", claimTime).
			Updates(map[string]interface{}{
				"status":     "PROCESSING",
				"updated_at": claimTime,
			})
		if claimRes.Error != nil || claimRes.RowsAffected == 0 {
			continue
		}

		processed++
		var recoveredOne bool
		var terminalConflict bool
		switch t.BusinessType {
		case "MEDICAL_RECORD":
			processedMedicalRecords[t.BusinessID] = true
			var rec model.MedicalRecord
			if err := repository.DB.Where("record_no = ?", t.BusinessID).First(&rec).Error; err == nil {
				if _, rErr := DefaultConsistencyService.ReconcileRecord(rec.ID); rErr == nil {
					recoveredOne = true
				} else {
					t.LastError = rErr.Error()
				}
			} else {
				t.LastError = fmt.Sprintf("关联病历不存在: %v", err)
			}
		default:
			// 针对 REVOKE_AUTH 先查本地授权表：若用户已通过人工 retry-revoke 接口完成链上确权撤销，则直接收口任务，避免重复上链
			if t.BusinessType == "REVOKE_AUTH" || t.BusinessType == "AUTH_REVOKE" {
				if existingAuth, aErr := repository.DefaultAuthPolicyRepository.FindAuthorizationByNo(t.BusinessID); aErr == nil && existingAuth != nil {
					if existingAuth.Status == "REVOKED" && existingAuth.RevokeTxID != "" {
						recoveredOne = true
						break
					}
				}
			}

			// WP-10: 其余业务类型基于 PayloadJSON 自动重放上链，并按业务类型精确回写对应字段
			payload := make(map[string]interface{})
			if t.PayloadJSON != "" {
				if uErr := json.Unmarshal([]byte(t.PayloadJSON), &payload); uErr != nil {
					log.Printf("[ChainCompensation] ⚠️ 补偿任务载荷解析失败 task_id=%d err=%v", t.ID, uErr)
				}
			}
			replayTxID, _, cErr := blockchain.DefaultService.CommitAsset(t.BusinessType, t.BusinessID, payload)
			if cErr != nil {
				// 若链码/账本明确返回“已存在”或“已处于终态”，核对链上真实状态是否匹配预期，严禁将相反终态裁决误标 DONE
				if isChainAlreadyExistsOrTerminalErr(cErr) {
					converged, conflict := confirmOnChainIdempotentState(t.BusinessType, t.BusinessID, payload, cErr)
					if converged {
						recoveredOne = true
						convergeLocalEntityOnAlreadyExists(t.BusinessType, t.BusinessID)
						log.Printf("[ChainCompensation] ✅ 链上资产已存在/终态一致，读回幂等收敛 DONE task_id=%d type=%s id=%s", t.ID, t.BusinessType, t.BusinessID)
					} else if conflict {
						terminalConflict = true
						t.LastError = fmt.Sprintf("链上终态与待补偿裁决冲突，禁止自动标 DONE，转人工介入: %v", cErr)
					} else {
						t.LastError = cErr.Error()
					}
				} else {
					// 不在此处 continue，确保落入下方重试计数递进与指数退避逻辑，并在耗尽后置为 FAILED
					t.LastError = cErr.Error()
				}
			} else {
				recoveredOne = true
				writeBackReplayedEntity(t.BusinessType, t.BusinessID, replayTxID)
			}
		}

		if recoveredOne {
			recovered++
			if dErr := repository.DB.Model(&model.ConsistencyTask{}).
				Where("id = ? AND status = ?", t.ID, "PROCESSING").
				Updates(map[string]interface{}{
					"status":        "DONE",
					"last_error":    "",
					"next_retry_at": nil,
					"updated_at":    time.Now(),
				}).Error; dErr != nil {
				log.Printf("[ChainCompensation] ⚠️ 补偿任务标记 DONE 失败 task_id=%d business_type=%s business_id=%s err=%v", t.ID, t.BusinessType, t.BusinessID, dErr)
			}
		} else {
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
			if rErr := repository.DB.Model(&model.ConsistencyTask{}).
				Where("id = ? AND status = ?", t.ID, "PROCESSING").
				Updates(map[string]interface{}{
					"status":        nextStatus,
					"retry_count":   nextRetry,
					"last_error":    t.LastError,
					"next_retry_at": nextRetryAt,
					"updated_at":    time.Now(),
				}).Error; rErr != nil {
				log.Printf("[ChainCompensation] ⚠️ 补偿任务回写重试计数失败 task_id=%d err=%v", t.ID, rErr)
			}
		}
	}
	return processed, recovered, processedMedicalRecords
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
			// 明确比对报错中提及的链上终态与当前任务目标终态
			if strings.Contains(errMsg, "CLOSED_VIOLATION") {
				if wantStatus == "CLOSED_VIOLATION" {
					return true, false
				}
				return false, true
			}
			if strings.Contains(errMsg, "CLOSED_APPROVED") {
				if wantStatus == "CLOSED_APPROVED" {
					return true, false
				}
				return false, true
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
			if commitErr != nil && strings.Contains(strings.ToUpper(commitErr.Error()), "REVOKED") {
				return true, false
			}
			return false, false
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
	if repository.DB == nil {
		return
	}
	recoveredTxID, _ := recoverEntityTxMeta(businessType, businessID)
	switch businessType {
	case "AUTHORIZATION", "AUTHORIZATION_KEY", "AUTH_RECORD":
		if recoveredTxID != "" {
			_ = repository.DB.Model(&model.Authorization{}).
				Where("auth_no = ? AND fabric_tx_id = ''", businessID).
				Updates(map[string]interface{}{"fabric_tx_id": recoveredTxID, "updated_at": time.Now()}).Error
		}
	case "REVOKE_AUTH", "AUTH_REVOKE":
		updates := map[string]interface{}{
			"status":       "REVOKED",
			"revoke_error": "",
			"updated_at":   time.Now(),
		}
		if recoveredTxID != "" {
			updates["revoke_tx_id"] = recoveredTxID
		}
		_ = repository.DB.Model(&model.Authorization{}).
			Where("auth_no = ?", businessID).
			Updates(updates).Error
	case "EMERGENCY_AUDIT", "EMERGENCY_ACCESS", "EMERGENCY", "EMERGENCY_STATUS":
		if recoveredTxID != "" {
			_ = repository.DB.Model(&model.EmergencyAccessEvent{}).
				Where("event_no = ? AND fabric_tx_id = ''", businessID).
				Update("fabric_tx_id", recoveredTxID).Error
		}
	case "AUDIT", "AUDIT_LOG", "AUDIT_RECORD":
		if recoveredTxID != "" {
			_ = repository.DB.Model(&model.AuditLog{}).
				Where("log_id = ? AND fabric_tx_id = ''", businessID).
				Update("fabric_tx_id", recoveredTxID).Error
		}
	}
}

func writeBackReplayedEntity(businessType, businessID, replayTxID string) {
	switch businessType {
	case "AUTHORIZATION", "AUTHORIZATION_KEY", "AUTH_RECORD":
		if uErr := repository.DB.Model(&model.Authorization{}).Where("auth_no = ?", businessID).
			Updates(map[string]interface{}{"fabric_tx_id": replayTxID, "updated_at": time.Now()}).Error; uErr != nil {
			log.Printf("[ChainCompensation] ⚠️ 回写授权 fabric_tx_id 失败 auth_no=%s txID=%s err=%v", businessID, replayTxID, uErr)
		}
	case "REVOKE_AUTH", "AUTH_REVOKE":
		if uErr := repository.DB.Model(&model.Authorization{}).Where("auth_no = ?", businessID).
			Updates(map[string]interface{}{
				"status":       "REVOKED",
				"revoke_tx_id": replayTxID,
				"revoke_error": "",
				"updated_at":   time.Now(),
			}).Error; uErr != nil {
			log.Printf("[ChainCompensation] ⚠️ 回写授权撤销 revoke_tx_id 失败 auth_no=%s txID=%s err=%v", businessID, replayTxID, uErr)
		}
	case "EMERGENCY_ACCESS", "EMERGENCY":
		if uErr := repository.DB.Model(&model.EmergencyAccessEvent{}).Where("event_no = ?", businessID).
			Update("fabric_tx_id", replayTxID).Error; uErr != nil {
			log.Printf("[ChainCompensation] ⚠️ 回写紧急事件 fabric_tx_id 失败 event_no=%s txID=%s err=%v", businessID, replayTxID, uErr)
		}
	case "EMERGENCY_AUDIT", "EMERGENCY_STATUS":
		// 仅在原破窗建单交易哈希缺失时补填，严禁审核重放覆写原始破窗建单凭证
		if uErr := repository.DB.Model(&model.EmergencyAccessEvent{}).Where("event_no = ? AND (fabric_tx_id = '' OR fabric_tx_id IS NULL)", businessID).
			Update("fabric_tx_id", replayTxID).Error; uErr != nil {
			log.Printf("[ChainCompensation] ⚠️ 回写紧急审核 fabric_tx_id 失败 event_no=%s txID=%s err=%v", businessID, replayTxID, uErr)
		}
	case "AUDIT", "AUDIT_LOG", "AUDIT_RECORD":
		if uErr := repository.DB.Model(&model.AuditLog{}).Where("log_id = ?", businessID).
			Update("fabric_tx_id", replayTxID).Error; uErr != nil {
			log.Printf("[ChainCompensation] ⚠️ 回写审计日志 fabric_tx_id 失败 log_id=%s txID=%s err=%v", businessID, replayTxID, uErr)
		}
	}
}