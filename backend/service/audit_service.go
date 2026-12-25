package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	stdlog "log"
	"sync"
	"time"
	"unicode/utf8"

	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
)

type auditChainJob struct {
	logRecordID uint64
	logID       string
	payload     map[string]interface{}
}

var (
	auditChainQueue    = make(chan auditChainJob, 1024)
	auditWorkerOnce    sync.Once
	auditWorkerWG      sync.WaitGroup
	auditQueueMu       sync.RWMutex
	auditWorkersClosed bool
)

func truncateAuditField(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	return string([]rune(s)[:maxRunes])
}

func runAuditChainJobSafe(job auditChainJob) {
	defer func() {
		if r := recover(); r != nil {
			stdlog.Printf("[AuditChain] ⚠️ worker job panic recovered log_id=%s err=%v", job.logID, r)
		}
	}()
	if blockchain.DefaultService == nil {
		return
	}
	txID, _, cErr := CommitAssetWithCompensation("AUDIT", job.logID, job.payload)
	if txID != "" && job.logRecordID > 0 {
		_ = repository.DefaultAuditRepository.UpdateFabricTxID(job.logRecordID, txID)
	} else if cErr != nil {
		stdlog.Printf("[AuditChain] ⚠️ 审计存证上链失败，已入补偿队列 log_id=%s err=%v", job.logID, cErr)
	}
}

func ensureAuditChainWorkers() {
	auditWorkerOnce.Do(func() {
		const workers = 4
		for i := 0; i < workers; i++ {
			auditWorkerWG.Add(1)
			go func() {
				defer auditWorkerWG.Done()
				defer func() {
					if r := recover(); r != nil {
						stdlog.Printf("[AuditChain] ⚠️ worker goroutine panic recovered: %v", r)
					}
				}()
				for job := range auditChainQueue {
					runAuditChainJobSafe(job)
				}
			}()
		}
	})
}

func drainRemainingAuditJobsToConsistency(ch <-chan auditChainJob, reason string) int {
	drained := 0
	for {
		select {
		case job, ok := <-ch:
			if !ok {
				return drained
			}
			enqueueAuditConsistencyFallback(job.logID, job.payload, reason)
			drained++
		default:
			return drained
		}
	}
}

// ShutdownAuditWorkers 在优雅停机阶段关闭队列通道并等待在途异步审计存证工作协程排空
func ShutdownAuditWorkers(ctx context.Context) {
	auditQueueMu.Lock()
	if !auditWorkersClosed {
		auditWorkersClosed = true
		close(auditChainQueue)
	}
	auditQueueMu.Unlock()

	done := make(chan struct{})
	go func() {
		auditWorkerWG.Wait()
		close(done)
	}()

	if ctx == nil {
		<-done
		return
	}
	select {
	case <-done:
	case <-ctx.Done():
		drained := drainRemainingAuditJobsToConsistency(auditChainQueue, "服务停机排空超时，未提交审计任务转存补偿队列")
		stdlog.Printf("[AuditChain] ⚠️ 停机等待超时，已将 %d 条未排空审计任务转存 consistency_tasks 补偿队列", drained)
	}
}

type AuditEntry struct {
	UserID        uint64
	OperationType string
	TargetType    string
	TargetID      string
	HospitalID    uint64
	Result        string
	RiskLevel     string
	RiskScore     int
	Source        string // WEB, API, AI_AGENT, SYSTEM, BREAK_GLASS
	Reason        string
	IPAddress     string
	UserAgent     string
}

type AuditService struct{}

var DefaultAuditService = &AuditService{}

// AuditChainAnchoringPending 链上存证失败但已登记补偿队列时落一条显式审计。
// 修复 5：禁止把"存证确认中"静默伪装为"已上链"——撤销/破窗/授权等关键动作的
// 链上凭证缺失必须可被审计追溯，而非只在日志里一闪而过。
func AuditChainAnchoringPending(userID uint64, opType, targetType, targetID string, hospitalID uint64, commitErr error) {
	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        userID,
		OperationType: opType,
		TargetType:    targetType,
		TargetID:      targetID,
		HospitalID:    hospitalID,
		Result:        "PENDING_CHAIN_ANCHOR",
		RiskLevel:     "MEDIUM",
		Source:        "SYSTEM",
		Reason:        fmt.Sprintf("链上存证暂未固化为账本交易，已登记补偿队列待后台重放: %v", commitErr),
	})
}

func (s *AuditService) Log(userID uint64, opType, targetType, targetID string, hospitalID uint64, result, riskLevel, ip string) {
	s.LogDetailed(AuditEntry{
		UserID:        userID,
		OperationType: opType,
		TargetType:    targetType,
		TargetID:      targetID,
		HospitalID:    hospitalID,
		Result:        result,
		RiskLevel:     riskLevel,
		IPAddress:     ip,
		Source:        "WEB",
	})
}

func (s *AuditService) LogDetailed(entry AuditEntry) {
	uuidBytes := make([]byte, 8)
	_, _ = rand.Read(uuidBytes)
	logID := fmt.Sprintf("LOG-%s-%d", hex.EncodeToString(uuidBytes), time.Now().UnixNano())

	if entry.Source == "" {
		entry.Source = "WEB"
	}
	if entry.RiskLevel == "" {
		entry.RiskLevel = "LOW"
	}

	entry.OperationType = truncateAuditField(entry.OperationType, 50)
	entry.TargetType = truncateAuditField(entry.TargetType, 50)
	entry.TargetID = truncateAuditField(entry.TargetID, 64)
	entry.Result = truncateAuditField(entry.Result, 32)
	entry.RiskLevel = truncateAuditField(entry.RiskLevel, 20)
	entry.Source = truncateAuditField(entry.Source, 30)
	entry.Reason = truncateAuditField(entry.Reason, 255)
	entry.IPAddress = truncateAuditField(entry.IPAddress, 50)
	entry.UserAgent = truncateAuditField(entry.UserAgent, 255)

	log := model.AuditLog{
		LogID:         logID,
		UserID:        entry.UserID,
		OperationType: entry.OperationType,
		TargetType:    entry.TargetType,
		TargetID:      entry.TargetID,
		HospitalID:    entry.HospitalID,
		Result:        entry.Result,
		RiskLevel:     entry.RiskLevel,
		RiskScore:     entry.RiskScore,
		Source:        entry.Source,
		Reason:        entry.Reason,
		IPAddress:     entry.IPAddress,
		UserAgent:     entry.UserAgent,
		CreatedAt:     time.Now(),
	}
	if err := repository.DefaultAuditRepository.Create(&log); err != nil {
		stdlog.Printf("[Audit] ⚠️ 审计日志落库失败 log_id=%s op=%s err=%v", logID, log.OperationType, err)
	}

	// 区块链存证通过有界工作池异步推进并回填 fabric_tx_id（杜绝高并发下 goroutine 无限膨胀）
	if blockchain.DefaultService != nil {
		ensureAuditChainWorkers()
		job := auditChainJob{
			logRecordID: log.ID,
			logID:       logID,
			payload: map[string]interface{}{
				"user_id":     entry.UserID,
				"op_type":     entry.OperationType,
				"target_type": entry.TargetType,
				"target_id":   entry.TargetID,
				"hospital_id": entry.HospitalID,
				"result":      entry.Result,
				"risk_level":  entry.RiskLevel,
				"risk_score":  entry.RiskScore,
				"source":      entry.Source,
				"reason":      entry.Reason,
				"timestamp":   time.Now().Format(time.RFC3339),
			},
		}
		auditQueueMu.RLock()
		if !auditWorkersClosed {
			select {
			case auditChainQueue <- job:
			default:
				stdlog.Printf("[AuditChain] ⚠️ 异步上链队列已满 (1024)，审计流水 %s 写入补偿任务表", logID)
				enqueueAuditConsistencyFallback(logID, job.payload, "异步审计上链队列已满，等待后台补偿重放")
			}
		} else {
			stdlog.Printf("[AuditChain] ⚠️ 异步工作池已关闭，审计流水 %s 写入补偿任务表", logID)
			enqueueAuditConsistencyFallback(logID, job.payload, "服务停机期间工作池已关闭，等待重启补偿重放")
		}
		auditQueueMu.RUnlock()
	}
}

func enqueueAuditConsistencyFallback(logID string, payload map[string]interface{}, reason string) {
	if !repository.IsDBInitialized() || logID == "" {
		return
	}
	payloadBytes, _ := json.Marshal(payload)
	now := time.Now()
	_ = repository.DefaultConsistencyRepository.CreateTask(&model.ConsistencyTask{
		BusinessType: "AUDIT",
		BusinessID:   logID,
		PayloadJSON:  string(payloadBytes),
		Status:       "PENDING_RETRY",
		LastError:    reason,
		CreatedAt:    now,
		UpdatedAt:    now,
	})
}
