package blockchain

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMockLedgerService(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "medtrust_ledger_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	mock := &MockLedgerService{
		ledgerDir:     tempDir,
		currentHeight: 100,
		stateStore:    make(map[string]string),
		history:       make([]ChainRecord, 0),
	}

	// 1. 验证运行状态
	status := mock.GetBlockchainStatus()
	if status.Mode != "mock" {
		t.Errorf("Expected mode 'mock', got '%s'", status.Mode)
	}
	if status.Message != "MockLedger Active" && status.Message != "MockLedger Development Mode" {
		t.Errorf("Expected message 'MockLedger Active', got '%s'", status.Message)
	}

	// 2. 验证存证提交
	payload := map[string]interface{}{
		"record_no":  "REC_TEST_MOCK_001",
		"patient_id": 1,
	}
	txID, height, err := mock.CommitAsset("MEDICAL_RECORD", "REC_TEST_MOCK_001", payload)
	if err != nil {
		t.Fatalf("CommitAsset failed: %v", err)
	}
	if txID == "" || height != 101 {
		t.Errorf("Invalid commit result: txID=%s, height=%d", txID, height)
	}

	// 3. 验证查询
	val, ok := mock.QueryAsset("REC_TEST_MOCK_001")
	if !ok || val["record_no"] != "REC_TEST_MOCK_001" {
		t.Errorf("QueryAsset failed: %v", val)
	}
}

func TestFabricOfflineMode(t *testing.T) {
	// 配置不可达的 Peer 节点以模拟 Fabric 网络停机 / 离线
	offlineCfg := FabricGatewayConfig{
		Mode:         "fabric",
		Enabled:      true,
		PeerEndpoint: "127.0.0.1:19999", // 不存在的端口
		GatewayPeer:  "peer0.org1.example.com",
		MSPID:        "Org1MSP",
		ChannelID:    "medicalchannel",
		ChaincodeID:  "medical_contract",
		TLSCertPath:  "non_existent_tls.crt",
		CertPath:     "non_existent_cert.crt",
		KeyPath:      "non_existent_key.pem",
	}

	gateway := NewFabricGatewayService(offlineCfg)

	// 1. 验证状态报告 Fabric Unavailable
	if gateway.IsLiveFabric() {
		t.Errorf("Expected IsLiveFabric() to be false when offline")
	}

	status := gateway.GetBlockchainStatus()
	if status.Mode != "fabric" {
		t.Errorf("Expected mode 'fabric', got '%s'", status.Mode)
	}
	if status.Connected != false {
		t.Errorf("Expected connected=false when network is down")
	}
	if !strings.HasPrefix(status.Message, "Fabric Unavailable") {
		t.Errorf("Expected status message to start with 'Fabric Unavailable', got '%s'", status.Message)
	}

	// 2. 验证严格拒绝上链存证，绝不虚假伪造成功或私自回退到 Mock
	_, _, err := gateway.CommitAsset("MEDICAL_RECORD", "REC_FAIL_TEST", map[string]interface{}{"data": 123})
	if err == nil {
		t.Fatalf("Expected error when committing to offline Fabric, but got nil")
	}
	if !strings.Contains(err.Error(), "strictly refusing to falsify on-chain confirmation") {
		t.Errorf("Expected rejection error message, got: %v", err)
	}
}

func TestFabricGatewayLive(t *testing.T) {
	liveCfg := FabricGatewayConfig{
		Mode:         "fabric",
		Enabled:      true,
		PeerEndpoint: "127.0.0.1:7051",
		GatewayPeer:  "peer0.org1.example.com",
		MSPID:        "Org1MSP",
		ChannelID:    "medicalchannel",
		ChaincodeID:  "medical_contract",
		TLSCertPath:  "../../fabric_crypto/peerOrganizations/org1.example.com/peers/peer0.org1.example.com/tls/ca.crt",
		CertPath:     "../../fabric_crypto/peerOrganizations/org1.example.com/users/Admin@org1.example.com/msp/signcerts/Admin@org1.example.com-cert.pem",
		KeyPath:      "../../fabric_crypto/peerOrganizations/org1.example.com/users/Admin@org1.example.com/msp/keystore",
	}

	gateway := NewFabricGatewayService(liveCfg)
	if !gateway.IsLiveFabric() {
		t.Skip("Fabric network not currently reachable on 7051, skipping live test")
	}

	status := gateway.GetBlockchainStatus()
	if status.Mode != "fabric" || !status.Connected || status.Message != "Fabric Network Running" {
		t.Errorf("Unexpected status: %+v", status)
	}

	// 存证真实上链测试 (使用动态唯一编号)
	testNo := fmt.Sprintf("TEST_REC_%d", time.Now().UnixNano())
	txID, height, err := gateway.CommitAsset("MEDICAL_RECORD", testNo, map[string]interface{}{
		"record_no":   testNo,
		"cid":         "QmUnitTestingCID",
		"file_hash":   "hash123",
		"hospital_id": "1",
		"data_type":   "EMR",
	})
	if err != nil {
		t.Fatalf("CommitAsset to live Fabric failed: %v", err)
	}
	if txID == "" || height == 0 {
		t.Errorf("Invalid txID or height: txID=%s, height=%d", txID, height)
	}
	t.Logf("✅ 真实上链成功! TxID=%s, Height=%d", txID, height)
}

func TestMockLedgerService_RevokeAndUpdateEmergency_NoDeadlock(t *testing.T) {
	tempDir := t.TempDir()
	mock := &MockLedgerService{
		ledgerDir:     tempDir,
		currentHeight: 100,
		stateStore:    make(map[string]string),
		history:       make([]ChainRecord, 0),
	}

	done := make(chan error, 1)
	go func() {
		if _, err := mock.CreateAuthorizationRecord(AuthorizationPayload{
			AuthID:     "AUTH-TEST-001",
			PatientID:  "4",
			TargetType: "DOCTOR",
			TargetID:   "2",
			ScopeType:  "SINGLE",
			RecordID:   "1",
			Status:     "ACTIVE",
		}); err != nil {
			done <- err
			return
		}
		if _, err := mock.RevokeAuthorizationRecord("AUTH-TEST-001"); err != nil {
			done <- err
			return
		}

		if _, err := mock.CreateEmergencyRecord(EmergencyPayload{
			EventNo:   "EA-TEST-001",
			DoctorID:  "2",
			PatientID: "4",
			RecordID:  "1",
			Status:    "PENDING_AUDIT",
		}); err != nil {
			done <- err
			return
		}
		if _, err := mock.UpdateEmergencyStatus("EA-TEST-001", "CLOSED_APPROVED"); err != nil {
			done <- err
			return
		}
		done <- nil
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("MockLedger high-level ops failed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("【死锁】MockLedgerService.RevokeAuthorizationRecord 或 UpdateEmergencyStatus 发生重入死锁")
	}

	if val, ok := mock.QueryAsset("AUTH_AUTH-TEST-001"); !ok || val["status"] != "REVOKED" {
		t.Fatalf("预期 AUTH_AUTH-TEST-001 状态为 REVOKED，实际: ok=%v, val=%v", ok, val)
	}
	if val, ok := mock.QueryAsset("EMERG_EA-TEST-001"); !ok || val["status"] != "CLOSED_APPROVED" {
		t.Fatalf("预期 EMERG_EA-TEST-001 状态为 CLOSED_APPROVED，实际: ok=%v, val=%v", ok, val)
	}
}

func TestFabricGateway_ConcurrentReadAndClose(t *testing.T) {
	offlineCfg := FabricGatewayConfig{
		Mode:         "fabric",
		Enabled:      true,
		PeerEndpoint: "127.0.0.1:19998",
		GatewayPeer:  "peer0.org1.example.com",
		MSPID:        "Org1MSP",
		ChannelID:    "medicalchannel",
		ChaincodeID:  "medical_contract",
		TLSCertPath:  "non_existent_tls.crt",
		CertPath:     "non_existent_cert.crt",
		KeyPath:      "non_existent_key.pem",
	}
	gateway := NewFabricGatewayService(offlineCfg)
	defer func() { _ = gateway.Close() }()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			_, _ = gateway.QueryAsset(fmt.Sprintf("REC_%d", id))
			_, _ = gateway.GetHistory(fmt.Sprintf("REC_%d", id))
			_ = gateway.GetBlockchainStatus()
			_, _ = gateway.GetStats()
		}(i)
	}
	wg.Wait()
}

func TestMockLedgerService_JSONLPersistenceAndCap(t *testing.T) {
	tempDir := t.TempDir()

	// Seed a legacy ledger_history.json entry before loading
	legacy := []ChainRecord{
		{
			TxID:        "tx-legacy-01",
			BlockHeight: 150,
			Timestamp:   time.Now().Format(time.RFC3339),
			AssetType:   "MEDICAL_RECORD",
			AssetID:     "REC_LEGACY_01",
			Payload:     map[string]interface{}{"clinical_hash": "hash-legacy-01"},
		},
	}
	rawLegacy, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal legacy failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tempDir, "ledger_history.json"), rawLegacy, 0644); err != nil {
		t.Fatalf("write legacy failed: %v", err)
	}

	mock := &MockLedgerService{
		ledgerDir:     tempDir,
		currentHeight: 100,
		stateStore:    make(map[string]string),
		history:       make([]ChainRecord, 0),
	}
	mock.load()
	if _, ok := mock.QueryAsset("REC_LEGACY_01"); !ok {
		t.Fatalf("expected legacy asset REC_LEGACY_01 loaded")
	}

	// Commit new record: must append to ledger_history.jsonl without rewriting ledger_history.json
	_, height, err := mock.CommitAsset("MEDICAL_RECORD", "REC_JSONL_02", map[string]interface{}{"clinical_hash": "hash-jsonl-02"})
	if err != nil || height != 151 {
		t.Fatalf("unexpected commit result: height=%d err=%v", height, err)
	}
	if _, statErr := os.Stat(filepath.Join(tempDir, "ledger_history.jsonl")); statErr != nil {
		t.Fatalf("expected ledger_history.jsonl to exist: %v", statErr)
	}

	// Reload in fresh instance and confirm both legacy + jsonl entries are present
	reloaded := &MockLedgerService{
		ledgerDir:     tempDir,
		currentHeight: 100,
		stateStore:    make(map[string]string),
		history:       make([]ChainRecord, 0),
	}
	reloaded.load()
	if val, ok := reloaded.QueryAsset("REC_JSONL_02"); !ok || val["clinical_hash"] != "hash-jsonl-02" {
		t.Fatalf("expected REC_JSONL_02 restored from jsonl, got ok=%v val=%v", ok, val)
	}
	if totalTx, curH := reloaded.GetStats(); curH != 151 || totalTx != 2+24 {
		t.Fatalf("unexpected stats after reload: totalTx=%d curH=%d", totalTx, curH)
	}

	// Verify in-memory history cap trimming when hitting maxInMemoryHistory
	mock.mu.Lock()
	mock.history = make([]ChainRecord, maxInMemoryHistory)
	mock.totalCommitted = maxInMemoryHistory
	mock.mu.Unlock()
	if _, _, err := mock.CommitAsset("MEDICAL_RECORD", "REC_CAP_03", map[string]interface{}{"k": "v"}); err != nil {
		t.Fatalf("commit at cap failed: %v", err)
	}
	mock.mu.RLock()
	histLen := len(mock.history)
	committed := mock.totalCommitted
	mock.mu.RUnlock()
	if histLen != maxInMemoryHistory {
		t.Fatalf("expected in-memory history capped at %d, got %d", maxInMemoryHistory, histLen)
	}
	if committed != maxInMemoryHistory+1 {
		t.Fatalf("expected totalCommitted=%d, got %d", maxInMemoryHistory+1, committed)
	}
}

func TestFabricGateway_CloseBlocksReconnectAndNilHistorySafe(t *testing.T) {
	offlineCfg := FabricGatewayConfig{
		Mode:         "fabric",
		Enabled:      true,
		PeerEndpoint: "127.0.0.1:19997",
		GatewayPeer:  "peer0.org1.example.com",
		MSPID:        "Org1MSP",
		ChannelID:    "medicalchannel",
		ChaincodeID:  "medical_contract",
		TLSCertPath:  "non_existent_tls.crt",
		CertPath:     "non_existent_cert.crt",
		KeyPath:      "non_existent_key.pem",
	}
	gateway := NewFabricGatewayService(offlineCfg)
	if err := gateway.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if err := gateway.tryConnect(); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("expected closed error after Close(), got: %v", err)
	}
}
