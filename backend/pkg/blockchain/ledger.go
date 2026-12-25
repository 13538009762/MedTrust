package blockchain

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxInMemoryHistory = 10000

// MockLedgerService 高仿真本地区块链账本引擎 (满足无 Docker 容器环境下的答辩与单测演示)
type MockLedgerService struct {
	ledgerDir      string
	currentHeight  uint64
	stateStore     map[string]string
	history        []ChainRecord
	totalCommitted int
	mu             sync.RWMutex
}

// 保持向前兼容别名
type LedgerEngine = MockLedgerService

var DefaultLedger *MockLedgerService
var defaultLedgerMu sync.Mutex

func InitLedger(ledgerDir string) *MockLedgerService {
	defaultLedgerMu.Lock()
	defer defaultLedgerMu.Unlock()

	cleanDir := ""
	if ledgerDir != "" {
		cleanDir = filepath.Clean(ledgerDir)
	}
	if DefaultLedger != nil && (cleanDir == "" || filepath.Clean(DefaultLedger.ledgerDir) == cleanDir) {
		DefaultService = DefaultLedger
		return DefaultLedger
	}

	if ledgerDir != "" {
		_ = os.MkdirAll(ledgerDir, 0755)
	}
	DefaultLedger = &MockLedgerService{
		ledgerDir:     ledgerDir,
		currentHeight: 100,
		stateStore:    make(map[string]string),
		history:       make([]ChainRecord, 0),
	}
	DefaultLedger.load()
	DefaultService = DefaultLedger
	return DefaultLedger
}

// InitBlockchainService 初始化区块链服务引擎 (支持 Fabric 2.5 官方网关与 Mock 引擎无缝切换)
func InitBlockchainService(ledgerDir string, fabricCfg FabricGatewayConfig) BlockchainService {
	mock := InitLedger(ledgerDir)

	// 优先以入参指定的模式为准，未指定时再降级读取环境变量 BLOCKCHAIN_MODE
	mode := strings.ToLower(fabricCfg.Mode)
	if mode == "" {
		mode = strings.ToLower(os.Getenv("BLOCKCHAIN_MODE"))
	}
	if mode == "" {
		if fabricCfg.Enabled {
			mode = "fabric"
		} else {
			mode = "mock"
		}
	}

	if mode == "fabric" {
		gateway := NewFabricGatewayService(fabricCfg)
		DefaultService = gateway
		return gateway
	}

	DefaultService = mock
	return mock
}

func (l *MockLedgerService) IsLiveFabric() bool {
	return false
}

func (l *MockLedgerService) GetBlockchainStatus() BlockchainStatusDTO {
	l.mu.RLock()
	defer l.mu.RUnlock()
	tlsEnabled := false
	return BlockchainStatusDTO{
		Mode:              "mock",
		Connected:         true,
		Message:           "MockLedger Active",
		Network:           "medicalchannel",
		Chaincode:         "medical_contract",
		Peer:              "peer0.org1.example.com (Mock)",
		LatestBlock:       l.currentHeight,
		GatewayMSPID:      "MockMSP",
		GatewayEndpoint:   "local-mock-ledger",
		GatewayTLSEnabled: &tlsEnabled,
	}
}

func (l *MockLedgerService) appendHistoryLocked(rec ChainRecord) {
	l.totalCommitted++
	l.history = append(l.history, rec)
	if len(l.history) > maxInMemoryHistory {
		trimmed := make([]ChainRecord, maxInMemoryHistory)
		copy(trimmed, l.history[len(l.history)-maxInMemoryHistory:])
		l.history = trimmed
	}
}

// mockCanonicalStateKey 严格对齐真实 Fabric 链码 (medical_contract.go) 的键前缀与写/更新语义：
// ASSET_ / AUTH_ / EMERG_ / AUDIT_ 隔离命名空间，消除不同业务类型同 ID 相互覆盖。
func mockCanonicalStateKey(assetType, assetID string) (prefix string, stateKey string, isUpdate bool) {
	t := strings.ToUpper(strings.TrimSpace(assetType))
	clean := func(pfx string) string {
		if strings.HasPrefix(assetID, pfx) {
			return assetID
		}
		return pfx + assetID
	}
	switch t {
	case "MEDICAL_RECORD", "MEDICAL_ASSET":
		return "ASSET_", clean("ASSET_"), false
	case "AUTHORIZATION", "AUTHORIZATION_KEY", "AUTH_RECORD":
		return "AUTH_", clean("AUTH_"), false
	case "REVOKE_AUTH", "AUTH_REVOKE":
		return "AUTH_", clean("AUTH_"), true
	case "EMERGENCY", "EMERGENCY_ACCESS", "EMERGENCY_RECORD":
		return "EMERG_", clean("EMERG_"), false
	case "EMERGENCY_AUDIT", "EMERGENCY_STATUS":
		return "EMERG_", clean("EMERG_"), true
	default:
		return "AUDIT_", clean("AUDIT_"), false
	}
}

func isMockEmergencyViolationTerminal(status string) bool {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "CLOSED_VIOLATION", "VIOLATION":
		return true
	default:
		return false
	}
}

func isMockEmergencyApprovedStatus(status string) bool {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "CLOSED_APPROVED", "APPROVED":
		return true
	default:
		return false
	}
}

func mergeStatePayload(existingRaw string, prefix string, payload map[string]interface{}) string {
	merged := make(map[string]interface{})
	if existingRaw != "" {
		_ = json.Unmarshal([]byte(existingRaw), &merged)
	}
	for k, v := range payload {
		merged[k] = v
	}
	if prefix == "AUTH_" {
		merged["status"] = "REVOKED"
	} else if prefix == "EMERG_" {
		if st := payloadStr(payload, "audit_status", "new_status", "status"); st != "" {
			merged["status"] = st
		}
	}
	b, _ := json.Marshal(merged)
	return string(b)
}

func (l *MockLedgerService) applyLoadedRecordLocked(rec ChainRecord) {
	if rec.BlockHeight > l.currentHeight {
		l.currentHeight = rec.BlockHeight
	}
	prefix, stateKey, isUpdate := mockCanonicalStateKey(rec.AssetType, rec.AssetID)
	if isUpdate {
		l.stateStore[stateKey] = mergeStatePayload(l.stateStore[stateKey], prefix, rec.Payload)
	} else {
		payloadBytes, _ := json.Marshal(rec.Payload)
		l.stateStore[stateKey] = string(payloadBytes)
	}
	l.appendHistoryLocked(rec)
}

func (l *MockLedgerService) load() {
	l.mu.Lock()
	defer l.mu.Unlock()

	// 1. 兼容加载历史全量 JSON 文件
	historyFile := filepath.Join(l.ledgerDir, "ledger_history.json")
	if data, err := os.ReadFile(historyFile); err == nil {
		var list []ChainRecord
		if err := json.Unmarshal(data, &list); err == nil {
			for _, rec := range list {
				l.applyLoadedRecordLocked(rec)
			}
		}
	}

	// 2. 加载追加写 NDJSON 日志 (ledger_history.jsonl)，并自愈崩溃遗留的截断半行或缺失尾部换行
	jsonlFile := filepath.Join(l.ledgerDir, "ledger_history.jsonl")
	rawBytes, err := os.ReadFile(jsonlFile)
	if err != nil {
		return
	}
	needHeal := len(rawBytes) > 0 && rawBytes[len(rawBytes)-1] != '\n'
	validLines := make([][]byte, 0)

	scanner := bufio.NewScanner(strings.NewReader(string(rawBytes)))
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rec ChainRecord
		if uErr := json.Unmarshal([]byte(line), &rec); uErr == nil {
			l.applyLoadedRecordLocked(rec)
			validLines = append(validLines, []byte(line))
		} else {
			needHeal = true
		}
	}
	if scanner.Err() != nil {
		needHeal = true
	}

	if needHeal && l.ledgerDir != "" {
		l.rewriteJSONLLocked(jsonlFile, validLines)
	}
}

func (l *MockLedgerService) rewriteJSONLLocked(jsonlFile string, validLines [][]byte) {
	tmpFile, err := os.CreateTemp(l.ledgerDir, ".ledger-heal-*")
	if err != nil {
		return
	}
	tmpPath := tmpFile.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpPath)
		}
	}()
	for _, line := range validLines {
		if _, err := tmpFile.Write(line); err != nil {
			_ = tmpFile.Close()
			return
		}
		if _, err := tmpFile.Write([]byte("\n")); err != nil {
			_ = tmpFile.Close()
			return
		}
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return
	}
	if err := tmpFile.Close(); err != nil {
		return
	}
	if err := os.Rename(tmpPath, jsonlFile); err != nil {
		_ = os.Remove(jsonlFile)
		if err2 := os.Rename(tmpPath, jsonlFile); err2 != nil {
			return
		}
	}
	ok = true
}

// appendRecord 采用 O(1) 仅追加写入 NDJSON 并 Sync 落盘，消除全量重写 O(N^2) I/O 退化
func (l *MockLedgerService) appendRecord(rec ChainRecord) error {
	if l.ledgerDir == "" {
		return nil
	}
	if err := os.MkdirAll(l.ledgerDir, 0755); err != nil {
		return fmt.Errorf("create ledger dir: %w", err)
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("marshal ledger record: %w", err)
	}
	line = append(line, '\n')
	jsonlFile := filepath.Join(l.ledgerDir, "ledger_history.jsonl")
	f, err := os.OpenFile(jsonlFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return fmt.Errorf("open ledger file: %w", err)
	}
	if _, err := f.Write(line); err != nil {
		_ = f.Close()
		return fmt.Errorf("write ledger record: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("sync ledger file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close ledger file: %w", err)
	}
	return nil
}

func (l *MockLedgerService) CommitAsset(assetType, assetID string, payload map[string]interface{}) (txID string, height uint64, err error) {
	prefix, stateKey, isUpdate := mockCanonicalStateKey(assetType, assetID)

	l.mu.Lock()
	if l.stateStore == nil {
		l.stateStore = make(map[string]string)
	}

	if !isUpdate && prefix == "EMERG_" {
		cloned := make(map[string]interface{}, len(payload)+1)
		for k, v := range payload {
			cloned[k] = v
		}
		cloned["status"] = "PENDING_AUDIT"
		delete(cloned, "supervisor_id")
		delete(cloned, "audit_comment")
		delete(cloned, "comment")
		delete(cloned, "punishment")
		delete(cloned, "audit_time")
		payload = cloned
	}

	// 1. 严格对齐真实 Fabric 链码的判重与终态保护语义
	if !isUpdate {
		if _, exists := l.stateStore[stateKey]; exists {
			l.mu.Unlock()
			switch prefix {
			case "ASSET_":
				return "", 0, fmt.Errorf("医疗资产 %s 已存在于账本中，禁止重复覆盖", assetID)
			case "AUTH_":
				return "", 0, fmt.Errorf("授权记录 %s 已存在于账本中", assetID)
			case "EMERG_":
				return "", 0, fmt.Errorf("紧急访问事件 %s 已存在于账本中", assetID)
			default:
				return "", 0, fmt.Errorf("审计日志 %s 已存在于账本中", assetID)
			}
		}
	} else if prefix == "EMERG_" {
		nextStatus := strings.ToUpper(strings.TrimSpace(payloadStr(payload, "audit_status", "new_status", "status")))
		switch nextStatus {
		case "UNDER_INVESTIGATION", "CLOSED_APPROVED", "CLOSED_VIOLATION":
		default:
			l.mu.Unlock()
			return "", 0, fmt.Errorf("非法的紧急访问裁决目标状态 %q", nextStatus)
		}
		if existingRaw, exists := l.stateStore[stateKey]; exists {
			var existingMap map[string]interface{}
			if json.Unmarshal([]byte(existingRaw), &existingMap) == nil {
				curStatus := payloadStr(existingMap, "status")
				if isMockEmergencyViolationTerminal(curStatus) {
					l.mu.Unlock()
					return "", 0, fmt.Errorf("紧急事件 %s 已处于违规终态(%s)，禁止重复裁决或覆盖", assetID, curStatus)
				}
				if isMockEmergencyApprovedStatus(curStatus) {
					punishment := strings.ToUpper(strings.TrimSpace(payloadStr(payload, "punishment")))
					comment := payloadStr(payload, "audit_comment", "comment")
					isPatientReopen := nextStatus == "UNDER_INVESTIGATION" &&
						(punishment == "" || punishment == "NONE") &&
						strings.HasPrefix(comment, "[PATIENT_OBJECTED_REOPEN]")
					if !isPatientReopen {
						l.mu.Unlock()
						return "", 0, fmt.Errorf("紧急事件 %s 已处于终态(%s)，仅允许患者异议触发重开为 UNDER_INVESTIGATION", assetID, curStatus)
					}
				}
			}
		}
	}

	alreadyRevoked := false
	if isUpdate && prefix == "AUTH_" {
		if existingRaw, exists := l.stateStore[stateKey]; exists {
			var existingMap map[string]interface{}
			if json.Unmarshal([]byte(existingRaw), &existingMap) == nil {
				if strings.EqualFold(strings.TrimSpace(payloadStr(existingMap, "status")), "REVOKED") {
					alreadyRevoked = true
				}
			}
		}
	}

	l.currentHeight++
	height = l.currentHeight
	nowStr := time.Now().Format(time.RFC3339)
	h := sha256.New()
	h.Write([]byte(fmt.Sprintf("%s-%s-%d-%s", assetType, assetID, height, nowStr)))
	txID = hex.EncodeToString(h.Sum(nil))

	if alreadyRevoked {
		// 终态幂等保护：已处于 REVOKED 时保留原始撤销人与撤销时间溯源，不覆写世界状态
		l.mu.Unlock()
		return txID, height, nil
	}

	rec := ChainRecord{
		TxID:        txID,
		BlockHeight: height,
		Timestamp:   nowStr,
		AssetType:   assetType,
		AssetID:     assetID,
		Payload:     payload,
	}

	if persistErr := l.appendRecord(rec); persistErr != nil {
		l.currentHeight--
		l.mu.Unlock()
		return "", 0, fmt.Errorf("Mock 账本持久化写入失败: %w", persistErr)
	}
	l.appendHistoryLocked(rec)
	if isUpdate {
		l.stateStore[stateKey] = mergeStatePayload(l.stateStore[stateKey], prefix, payload)
	} else {
		payloadBytes, _ := json.Marshal(payload)
		l.stateStore[stateKey] = string(payloadBytes)
	}
	recorder := getTxRecorder()
	l.mu.Unlock()

	// TxRecorder 在锁外执行 DB 写入，避免数据库慢查询阻塞账本读写
	if recorder != nil {
		recorder(assetType, assetID, txID, height, "medicalchannel", "medical_contract", "VALID")
	}

	return txID, height, nil
}

func (l *MockLedgerService) QueryAsset(assetID string) (map[string]interface{}, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	var str string
	var ok bool
	if strings.HasPrefix(assetID, "RECORD_") {
		str, ok = l.stateStore["ASSET_"+strings.TrimPrefix(assetID, "RECORD_")]
	} else if strings.HasPrefix(assetID, "EMERGENCY_") {
		str, ok = l.stateStore["EMERG_"+strings.TrimPrefix(assetID, "EMERGENCY_")]
	} else if strings.HasPrefix(assetID, "ASSET_") || strings.HasPrefix(assetID, "AUTH_") ||
		strings.HasPrefix(assetID, "EMERG_") || strings.HasPrefix(assetID, "AUDIT_") {
		str, ok = l.stateStore[assetID]
	} else {
		str, ok = l.stateStore["ASSET_"+assetID]
		if !ok {
			str, ok = l.stateStore[assetID]
		}
	}
	if !ok {
		return nil, false
	}
	var res map[string]interface{}
	if err := json.Unmarshal([]byte(str), &res); err != nil {
		return nil, false
	}
	return res, true
}

func (l *MockLedgerService) GetStats() (totalTx int, currentHeight uint64) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	total := l.totalCommitted
	if len(l.history) > total {
		total = len(l.history)
	}
	return total, l.currentHeight
}

func (l *MockLedgerService) GetHistory(assetID string) ([]ChainRecord, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	var matches []ChainRecord
	for _, rec := range l.history {
		if rec.AssetID == assetID {
			matches = append(matches, rec)
		}
	}
	return matches, nil
}
