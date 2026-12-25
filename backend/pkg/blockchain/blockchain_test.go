package blockchain

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"github.com/hyperledger/fabric-gateway/pkg/client"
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
	if status.GatewayMSPID != "MockMSP" || status.GatewayEndpoint != "local-mock-ledger" || status.GatewayTLSEnabled == nil || *status.GatewayTLSEnabled {
		t.Errorf("Unexpected mock gateway metadata: %+v", status)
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
	if status.GatewayMSPID != "Org1MSP" || status.GatewayTLSEnabled == nil {
		t.Errorf("Expected fabric gateway metadata to be populated, got %+v", status)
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
	if totalTx, curH := reloaded.GetStats(); curH != 151 || totalTx != 2 {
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

func TestFabricGateway_DualIdentityContractSelection(t *testing.T) {
	primaryContract := &client.Contract{}
	supervisorContract := &client.Contract{}

	// 1. 双身份齐全：普通写入走 primary (Admin@org1)，监管裁决专走 supervisor (Supervisor@org1)
	gwDual := &FabricGatewayService{
		cfg: FabricGatewayConfig{
			Mode:               "fabric",
			SupervisorCertPath: "./supervisor-cert.pem",
			SupervisorKeyPath:  "./supervisor-keystore",
		},
		connected:          true,
		contract:           primaryContract,
		supervisorContract: supervisorContract,
	}
	for _, ordinary := range []string{"MEDICAL_RECORD", "MEDICAL_ASSET", "AUTHORIZATION", "REVOKE_AUTH", "EMERGENCY", "AUDIT"} {
		c, role, err := gwDual.selectContractForAsset(ordinary, "ID-1")
		if err != nil || c != primaryContract || role != "primary" {
			t.Fatalf("ordinary asset %s should route to primary contract, got role=%q same=%v err=%v", ordinary, role, c == primaryContract, err)
		}
	}
	for _, auditType := range []string{"EMERGENCY_AUDIT", "EMERGENCY_STATUS"} {
		c, role, err := gwDual.selectContractForAsset(auditType, "EA-1")
		if err != nil || c != supervisorContract || role != "supervisor" {
			t.Fatalf("supervisor audit asset %s should route to supervisor contract, got role=%q same=%v err=%v", auditType, role, c == supervisorContract, err)
		}
	}

	// 2. 配置了 Supervisor 证书但加载失败：普通写入不受影响，监管裁决必须显式拒绝
	gwBrokenSup := &FabricGatewayService{
		cfg: FabricGatewayConfig{
			Mode:               "fabric",
			SupervisorCertPath: "./missing-supervisor.pem",
			SupervisorKeyPath:  "./missing-keystore",
		},
		connected:     true,
		contract:      primaryContract,
		supervisorErr: "cert not found",
	}
	if c, role, err := gwBrokenSup.selectContractForAsset("MEDICAL_RECORD", "REC-1"); err != nil || c != primaryContract || role != "primary" {
		t.Fatalf("ordinary write should still work when supervisor cert missing: role=%q err=%v", role, err)
	}
	if _, _, err := gwBrokenSup.selectContractForAsset("EMERGENCY_AUDIT", "EA-1"); err == nil || !strings.Contains(err.Error(), "supervisor identity unavailable") {
		t.Fatalf("expected explicit supervisor unavailable error, got: %v", err)
	}

	// 3. 未配置 Supervisor 证书：监管裁决使用主身份提交（交由链码 Fail-Closed 检验）
	gwPrimaryOnly := &FabricGatewayService{
		cfg:       FabricGatewayConfig{Mode: "fabric"},
		connected: true,
		contract:  primaryContract,
	}
	if c, role, err := gwPrimaryOnly.selectContractForAsset("EMERGENCY_AUDIT", "EA-1"); err != nil || c != primaryContract || role != "primary" {
		t.Fatalf("primary-only gateway should pass primary contract to chaincode: role=%q err=%v", role, err)
	}
}

func TestFabricGatewayLive_DualIdentityEmergencyAudit(t *testing.T) {
	supCert := resolveCryptoPath("../../fabric_crypto/peerOrganizations/org1.example.com/users/Supervisor@org1.example.com/msp/signcerts/Supervisor@org1.example.com-cert.pem")
	supKey := resolveCryptoPath("../../fabric_crypto/peerOrganizations/org1.example.com/users/Supervisor@org1.example.com/msp/keystore")
	if _, err := os.Stat(supCert); err != nil {
		t.Skipf("Supervisor@org1 cert not present at %s, skipping dual-identity live test", supCert)
	}

	baseCfg := FabricGatewayConfig{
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

	adminOnlyGW := NewFabricGatewayService(baseCfg)
	defer func() { _ = adminOnlyGW.Close() }()
	if !adminOnlyGW.IsLiveFabric() {
		t.Skip("Fabric network not reachable on 7051, skipping live dual-identity test")
	}

	dualCfg := baseCfg
	dualCfg.SupervisorMSPID = "Org1MSP"
	dualCfg.SupervisorCertPath = supCert
	dualCfg.SupervisorKeyPath = supKey
	dualGW := NewFabricGatewayService(dualCfg)
	defer func() { _ = dualGW.Close() }()
	if !dualGW.IsLiveFabric() {
		t.Fatalf("dual-identity gateway failed to connect")
	}

	eventNo := fmt.Sprintf("EA_STAGE1_GATE_%d", time.Now().UnixNano())
	// 1. Admin@org1 submits emergency break-glass event (ordinary hospital write -> must succeed)
	createTxID, createHeight, err := adminOnlyGW.CommitAsset("EMERGENCY", eventNo, map[string]interface{}{
		"event_no":    eventNo,
		"doctor_id":   "2",
		"patient_id":  "4",
		"record_id":   "REC20250501001",
		"hospital_id": "1",
		"reason":      "CRITICAL_RESCUE",
		"description": "Stage 1 live dual-identity gate test",
	})
	if err != nil || createTxID == "" || createHeight == 0 {
		t.Fatalf("Admin@org1 CreateEmergencyRecord failed: txID=%s height=%d err=%v", createTxID, createHeight, err)
	}
	t.Logf("✅ Admin@org1 CreateEmergencyRecord committed: event=%s txID=%s height=%d", eventNo, createTxID, createHeight)

	// 2. Admin@org1 (no role=supervisor ABAC attr) attempts UpdateEmergencyStatus -> MUST be rejected by chaincode
	_, _, rejectErr := adminOnlyGW.CommitAsset("EMERGENCY_AUDIT", eventNo, map[string]interface{}{
		"event_no":      eventNo,
		"audit_status":  "CLOSED_APPROVED",
		"supervisor_id": "312",
		"comment":       "Admin self-approval attempt",
		"punishment":    "",
	})
	if rejectErr == nil {
		t.Fatalf("SECURITY FAILURE: Admin@org1 without role=supervisor was allowed to call UpdateEmergencyStatus!")
	}
	t.Logf("✅ Admin@org1 UpdateEmergencyStatus rejected as expected by Fail-Closed chaincode: %v", rejectErr)

	// 3. Dual-identity gateway routes UpdateEmergencyStatus to Supervisor@org1 (with role=supervisor:ecert) -> MUST succeed
	auditTxID, auditHeight, auditErr := dualGW.CommitAsset("EMERGENCY_AUDIT", eventNo, map[string]interface{}{
		"event_no":      eventNo,
		"audit_status":  "CLOSED_APPROVED",
		"supervisor_id": "312",
		"comment":       "Stage 1 Route-A Supervisor verified",
		"punishment":    "",
	})
	if auditErr != nil || auditTxID == "" || auditHeight == 0 {
		t.Fatalf("Supervisor@org1 UpdateEmergencyStatus failed: txID=%s height=%d err=%v", auditTxID, auditHeight, auditErr)
	}
	t.Logf("✅ Supervisor@org1 UpdateEmergencyStatus committed on live Fabric: event=%s txID=%s height=%d", eventNo, auditTxID, auditHeight)
}

func TestMockLedgerService_PrefixedKeysDuplicateRejectionAndJSONLHalfLineHeal(t *testing.T) {
	tempDir := t.TempDir()
	mock := &MockLedgerService{
		ledgerDir:     tempDir,
		currentHeight: 100,
		stateStore:    make(map[string]string),
		history:       make([]ChainRecord, 0),
	}

	// 1. Duplicate MEDICAL_RECORD must be rejected (aligned with Fabric chaincode)
	if _, _, err := mock.CommitAsset("MEDICAL_RECORD", "REC_DUP_001", map[string]interface{}{
		"record_no":     "REC_DUP_001",
		"clinical_hash": "hash-1",
	}); err != nil {
		t.Fatalf("first CommitAsset failed: %v", err)
	}
	if _, _, err := mock.CommitAsset("MEDICAL_RECORD", "REC_DUP_001", map[string]interface{}{
		"record_no":     "REC_DUP_001",
		"clinical_hash": "hash-2-overwrite",
	}); err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Fatalf("expected duplicate MEDICAL_RECORD rejection with '已存在', got err=%v", err)
	}

	// 2. Distinct asset types sharing the same ID must NOT overwrite each other (ASSET_ vs AUDIT_)
	if _, _, err := mock.CommitAsset("AUDIT_LOG", "REC_DUP_001", map[string]interface{}{
		"log_id": "REC_DUP_001",
		"action": "VERIFY",
	}); err != nil {
		t.Fatalf("AUDIT_LOG with same ID as MEDICAL_RECORD should use AUDIT_ prefix without collision: %v", err)
	}
	medAsset, ok := mock.QueryAsset("REC_DUP_001")
	if !ok || medAsset["clinical_hash"] != "hash-1" {
		t.Fatalf("MEDICAL_RECORD state was overwritten by AUDIT_LOG: ok=%v asset=%v", ok, medAsset)
	}

	// 3. Terminal emergency status update must reject duplicate ruling
	if _, err := mock.CreateEmergencyRecord(EmergencyPayload{
		EventNo: "EA_TERM_001",
		Status:  "PENDING_AUDIT",
	}); err != nil {
		t.Fatalf("CreateEmergencyRecord failed: %v", err)
	}
	if _, err := mock.UpdateEmergencyStatus("EA_TERM_001", "CLOSED_APPROVED"); err != nil {
		t.Fatalf("first UpdateEmergencyStatus failed: %v", err)
	}
	if _, err := mock.UpdateEmergencyStatus("EA_TERM_001", "CLOSED_VIOLATION"); err == nil || !strings.Contains(err.Error(), "终态") {
		t.Fatalf("expected terminal emergency status rejection with '终态', got err=%v", err)
	}

	// 4. Truncated JSONL half-line without trailing newline must self-heal on load() so future appends survive reload
	jsonlPath := filepath.Join(tempDir, "ledger_history.jsonl")
	f, err := os.OpenFile(jsonlPath, os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		t.Fatalf("open jsonl failed: %v", err)
	}
	_, _ = f.WriteString(`{"tx_id":"corrupt-half-line","asset_id":"BROKEN`)
	_ = f.Close()

	reloaded := &MockLedgerService{
		ledgerDir:     tempDir,
		currentHeight: 100,
		stateStore:    make(map[string]string),
		history:       make([]ChainRecord, 0),
	}
	reloaded.load()

	if _, _, err := reloaded.CommitAsset("MEDICAL_RECORD", "REC_AFTER_HEAL", map[string]interface{}{
		"record_no":     "REC_AFTER_HEAL",
		"clinical_hash": "hash-after-heal",
	}); err != nil {
		t.Fatalf("CommitAsset after half-line heal failed: %v", err)
	}

	reloaded2 := &MockLedgerService{
		ledgerDir:     tempDir,
		currentHeight: 100,
		stateStore:    make(map[string]string),
		history:       make([]ChainRecord, 0),
	}
	reloaded2.load()
	gotHealed, ok := reloaded2.QueryAsset("REC_AFTER_HEAL")
	if !ok || gotHealed["clinical_hash"] != "hash-after-heal" {
		t.Fatalf("record committed after corrupt JSONL half-line was lost on reload: ok=%v got=%v", ok, gotHealed)
	}
}

func TestMockLedgerService_PersistFailureDoesNotMutateState(t *testing.T) {
	// 将 ledgerDir 指向已存在的普通文件，必然导致 appendRecord 写盘失败
	blockingFile := filepath.Join(t.TempDir(), "not_a_dir")
	if err := os.WriteFile(blockingFile, []byte("x"), 0644); err != nil {
		t.Fatalf("write blocking file failed: %v", err)
	}
	mock := &MockLedgerService{
		ledgerDir:     blockingFile,
		currentHeight: 10,
		stateStore:    make(map[string]string),
		history:       make([]ChainRecord, 0),
	}
	if _, _, err := mock.CommitAsset("MEDICAL_RECORD", "REC_FAIL_PERSIST", map[string]interface{}{
		"record_no":     "REC_FAIL_PERSIST",
		"clinical_hash": "hash-fail",
	}); err == nil {
		t.Fatalf("expected CommitAsset to fail when appendRecord cannot write to disk")
	}
	if _, ok := mock.QueryAsset("REC_FAIL_PERSIST"); ok {
		t.Fatalf("stateStore must NOT contain record when persistence failed")
	}
	if _, h := mock.GetStats(); h != 10 {
		t.Fatalf("currentHeight should be rolled back to 10, got %d", h)
	}
}
