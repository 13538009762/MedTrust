package blockchain

import (
	"testing"
)

func TestWave5_MockLedgerAlignmentWithChaincode(t *testing.T) {
	mock := &MockLedgerService{
		ledgerDir:     t.TempDir(),
		currentHeight: 100,
		stateStore:    make(map[string]string),
		history:       make([]ChainRecord, 0),
	}

	// 1. EMERGENCY 建单强制 PENDING_AUDIT 并剥离伪造裁决字段
	if _, _, err := mock.CommitAsset("EMERGENCY", "EA_W5_1", map[string]interface{}{
		"event_no":      "EA_W5_1",
		"status":        "CLOSED_APPROVED",
		"supervisor_id": "99",
		"audit_comment": "伪造",
	}); err != nil {
		t.Fatalf("create EMERGENCY failed: %v", err)
	}
	ev, ok := mock.QueryAsset("EMERGENCY_EA_W5_1")
	if !ok || ev["status"] != "PENDING_AUDIT" {
		t.Fatalf("expected PENDING_AUDIT and EMERGENCY_ alias lookup, got ok=%v ev=%+v", ok, ev)
	}
	if _, hasSup := ev["supervisor_id"]; hasSup {
		t.Fatalf("expected forged supervisor_id stripped, got %+v", ev)
	}

	// 2. EMERGENCY_AUDIT 拒绝非法状态
	if _, _, err := mock.CommitAsset("EMERGENCY_AUDIT", "EA_W5_1", map[string]interface{}{
		"event_no":     "EA_W5_1",
		"audit_status": "BOGUS",
	}); err == nil {
		t.Fatalf("expected invalid EMERGENCY_AUDIT status rejected")
	}

	// 3. REVOKE_AUTH 幂等保护：重复撤销保留原始撤销溯源
	if _, _, err := mock.CommitAsset("AUTHORIZATION", "W5_AUTH_1", map[string]interface{}{
		"auth_no": "W5_AUTH_1", "status": "ACTIVE",
	}); err != nil {
		t.Fatalf("create AUTH failed: %v", err)
	}
	if _, _, err := mock.CommitAsset("REVOKE_AUTH", "W5_AUTH_1", map[string]interface{}{
		"auth_no": "W5_AUTH_1", "reason": "FIRST_REVOKE", "timestamp": "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatalf("first REVOKE_AUTH failed: %v", err)
	}
	if _, _, err := mock.CommitAsset("REVOKE_AUTH", "W5_AUTH_1", map[string]interface{}{
		"auth_no": "W5_AUTH_1", "reason": "SECOND_OVERWRITE", "timestamp": "2026-12-12T00:00:00Z",
	}); err != nil {
		t.Fatalf("idempotent second REVOKE_AUTH failed: %v", err)
	}
	auth, ok := mock.QueryAsset("AUTH_W5_AUTH_1")
	if !ok || auth["reason"] != "FIRST_REVOKE" || auth["timestamp"] != "2026-01-01T00:00:00Z" {
		t.Fatalf("expected original revoke provenance preserved, got %+v", auth)
	}

	// 4. RECORD_ 别名查询
	if _, _, err := mock.CommitAsset("MEDICAL_RECORD", "REC_W5_1", map[string]interface{}{"record_no": "REC_W5_1"}); err != nil {
		t.Fatalf("create MEDICAL_RECORD failed: %v", err)
	}
	if _, ok := mock.QueryAsset("RECORD_REC_W5_1"); !ok {
		t.Fatalf("expected RECORD_ prefix alias lookup to succeed")
	}
}
