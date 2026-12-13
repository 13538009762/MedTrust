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
var once sync.Once

func InitLedger(ledgerDir string) *MockLedgerService {
	once.Do(func() {
		_ = os.MkdirAll(ledgerDir, 0755)
		DefaultLedger = &MockLedgerService{
			ledgerDir:     ledgerDir,
			currentHeight: 100,
			stateStore:    make(map[string]string),
			history:       make([]ChainRecord, 0),
		}
		DefaultLedger.load()
		DefaultService = DefaultLedger
	})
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
	return BlockchainStatusDTO{
		Mode:        "mock",
		Connected:   true,
		Message:     "MockLedger Active",
		Network:     "medicalchannel",
		Chaincode:   "medical_contract",
		Peer:        "peer0.org1.example.com (Mock)",
		LatestBlock: l.currentHeight,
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

func (l *MockLedgerService) applyLoadedRecordLocked(rec ChainRecord) {
	if rec.BlockHeight > l.currentHeight {
		l.currentHeight = rec.BlockHeight
	}
	payloadBytes, _ := json.Marshal(rec.Payload)
	l.stateStore[rec.AssetID] = string(payloadBytes)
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

	// 2. 加载追加写 NDJSON 日志 (ledger_history.jsonl)
	jsonlFile := filepath.Join(l.ledgerDir, "ledger_history.jsonl")
	if f, err := os.Open(jsonlFile); err == nil {
		defer f.Close()
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var rec ChainRecord
			if uErr := json.Unmarshal([]byte(line), &rec); uErr == nil {
				l.applyLoadedRecordLocked(rec)
			}
		}
	}
}

// appendRecord 采用 O(1) 仅追加写入 NDJSON，彻底消除全量重写 ledger_history.json 的 O(N^2) I/O 退化
func (l *MockLedgerService) appendRecord(rec ChainRecord) {
	if l.ledgerDir == "" {
		return
	}
	_ = os.MkdirAll(l.ledgerDir, 0755)
	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	line = append(line, '\n')
	jsonlFile := filepath.Join(l.ledgerDir, "ledger_history.jsonl")
	f, err := os.OpenFile(jsonlFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return
	}
	_, _ = f.Write(line)
	_ = f.Close()
}

func (l *MockLedgerService) CommitAsset(assetType, assetID string, payload map[string]interface{}) (txID string, height uint64, err error) {
	l.mu.Lock()
	l.currentHeight++
	height = l.currentHeight
	nowStr := time.Now().Format(time.RFC3339)
	h := sha256.New()
	h.Write([]byte(fmt.Sprintf("%s-%s-%d-%s", assetType, assetID, height, nowStr)))
	txID = hex.EncodeToString(h.Sum(nil))

	rec := ChainRecord{
		TxID:        txID,
		BlockHeight: height,
		Timestamp:   nowStr,
		AssetType:   assetType,
		AssetID:     assetID,
		Payload:     payload,
	}

	l.appendHistoryLocked(rec)
	payloadBytes, _ := json.Marshal(payload)
	l.stateStore[assetID] = string(payloadBytes)
	l.appendRecord(rec)
	recorder := TxRecorder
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
	str, ok := l.stateStore[assetID]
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
	return total + 24, l.currentHeight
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
