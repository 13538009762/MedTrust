package main

import (
	"crypto/x509"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/hyperledger/fabric-chaincode-go/pkg/cid"
	"github.com/hyperledger/fabric-chaincode-go/shim"
	"github.com/hyperledger/fabric-contract-api-go/contractapi"
	"github.com/hyperledger/fabric-protos-go/ledger/queryresult"
	"github.com/hyperledger/fabric-protos-go/peer"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type fakeClientIdentity struct {
	cid.ClientIdentity
	mspID string
	id    string
	attrs map[string]string
}

func (f *fakeClientIdentity) GetMSPID() (string, error) { return f.mspID, nil }
func (f *fakeClientIdentity) GetID() (string, error)    { return f.id, nil }
func (f *fakeClientIdentity) GetX509Certificate() (*x509.Certificate, error) {
	return nil, nil
}
func (f *fakeClientIdentity) GetAttributeValue(attrName string) (string, bool, error) {
	if f.attrs == nil {
		return "", false, nil
	}
	v, ok := f.attrs[attrName]
	return v, ok, nil
}

type fakeStateIterator struct {
	items []*queryresult.KV
	idx   int
}

func (it *fakeStateIterator) HasNext() bool { return it.idx < len(it.items) }
func (it *fakeStateIterator) Next() (*queryresult.KV, error) {
	item := it.items[it.idx]
	it.idx++
	return item, nil
}
func (it *fakeStateIterator) Close() error { return nil }

type fakeStub struct {
	shim.ChaincodeStubInterface
	state                          map[string][]byte
	ts                             *timestamppb.Timestamp
	rangeScanCount                 int
	partialCompositePaginatedCount int
	lastRangeEndKey                string
	compositeKeyErr                error
}

func (s *fakeStub) GetState(key string) ([]byte, error) {
	return s.state[key], nil
}
func (s *fakeStub) PutState(key string, value []byte) error {
	cp := make([]byte, len(value))
	copy(cp, value)
	s.state[key] = cp
	return nil
}
func (s *fakeStub) GetTxTimestamp() (*timestamppb.Timestamp, error) {
	return s.ts, nil
}
func (s *fakeStub) GetStateByRange(startKey, endKey string) (shim.StateQueryIteratorInterface, error) {
	s.rangeScanCount++
	s.lastRangeEndKey = endKey
	var keys []string
	for k := range s.state {
		if k >= startKey && k < endKey {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	items := make([]*queryresult.KV, 0, len(keys))
	for _, k := range keys {
		items = append(items, &queryresult.KV{Key: k, Value: s.state[k]})
	}
	return &fakeStateIterator{items: items}, nil
}

func (s *fakeStub) CreateCompositeKey(objectType string, attributes []string) (string, error) {
	if s.compositeKeyErr != nil {
		return "", s.compositeKeyErr
	}
	return "\x00" + objectType + "\x00" + strings.Join(attributes, "\x00") + "\x00", nil
}

func (s *fakeStub) SplitCompositeKey(compositeKey string) (string, []string, error) {
	trimmed := strings.Trim(compositeKey, "\x00")
	parts := strings.Split(trimmed, "\x00")
	if len(parts) < 1 {
		return "", nil, fmt.Errorf("invalid composite key")
	}
	return parts[0], parts[1:], nil
}

func (s *fakeStub) GetStateByPartialCompositeKey(objectType string, keys []string) (shim.StateQueryIteratorInterface, error) {
	prefix := "\x00" + objectType + "\x00" + strings.Join(keys, "\x00") + "\x00"
	var matched []string
	for k := range s.state {
		if strings.HasPrefix(k, prefix) {
			matched = append(matched, k)
		}
	}
	sort.Strings(matched)
	items := make([]*queryresult.KV, 0, len(matched))
	for _, k := range matched {
		items = append(items, &queryresult.KV{Key: k, Value: s.state[k]})
	}
	return &fakeStateIterator{items: items}, nil
}

func (s *fakeStub) GetStateByPartialCompositeKeyWithPagination(objectType string, keys []string, pageSize int32, bookmark string) (shim.StateQueryIteratorInterface, *peer.QueryResponseMetadata, error) {
	s.partialCompositePaginatedCount++
	prefix := "\x00" + objectType + "\x00" + strings.Join(keys, "\x00") + "\x00"
	var matched []string
	for k := range s.state {
		if strings.HasPrefix(k, prefix) && (bookmark == "" || k >= bookmark) {
			matched = append(matched, k)
		}
	}
	sort.Strings(matched)
	limit := int(pageSize)
	if limit <= 0 {
		limit = len(matched)
	}
	nextBookmark := ""
	if len(matched) > limit {
		nextBookmark = matched[limit]
		matched = matched[:limit]
	}
	items := make([]*queryresult.KV, 0, len(matched))
	for _, k := range matched {
		items = append(items, &queryresult.KV{Key: k, Value: s.state[k]})
	}
	meta := &peer.QueryResponseMetadata{
		FetchedRecordsCount: int32(len(items)),
		Bookmark:            nextBookmark,
	}
	return &fakeStateIterator{items: items}, meta, nil
}

func (s *fakeStub) GetStateByRangeWithPagination(startKey, endKey string, pageSize int32, bookmark string) (shim.StateQueryIteratorInterface, *peer.QueryResponseMetadata, error) {
	s.rangeScanCount++
	s.lastRangeEndKey = endKey
	var keys []string
	for k := range s.state {
		if k >= startKey && k < endKey && (bookmark == "" || k >= bookmark) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	limit := int(pageSize)
	if limit <= 0 {
		limit = len(keys)
	}
	nextBookmark := ""
	if len(keys) > limit {
		nextBookmark = keys[limit]
		keys = keys[:limit]
	}
	items := make([]*queryresult.KV, 0, len(keys))
	for _, k := range keys {
		items = append(items, &queryresult.KV{Key: k, Value: s.state[k]})
	}
	meta := &peer.QueryResponseMetadata{
		FetchedRecordsCount: int32(len(items)),
		Bookmark:            nextBookmark,
	}
	return &fakeStateIterator{items: items}, meta, nil
}

type fakeTxContext struct {
	contractapi.TransactionContextInterface
	stub *fakeStub
	id   *fakeClientIdentity
}

func (c *fakeTxContext) GetStub() shim.ChaincodeStubInterface { return c.stub }
func (c *fakeTxContext) GetClientIdentity() cid.ClientIdentity {
	return c.id
}

func newTestCtx(mspID, identityID string) *fakeTxContext {
	return &fakeTxContext{
		stub: &fakeStub{
			state: make(map[string][]byte),
			ts:    &timestamppb.Timestamp{Seconds: 1770000000},
		},
		id: &fakeClientIdentity{mspID: mspID, id: identityID},
	}
}

func TestChaincodeSchemaAllowsLegacyAssetsWithoutIdentityFields(t *testing.T) {
	cc, err := contractapi.NewChaincode(new(MedicalContract))
	if err != nil {
		t.Fatalf("NewChaincode failed: %v", err)
	}
	if cc == nil {
		t.Fatal("expected non-nil chaincode")
	}

	// Ensure legacy JSON without endorser_msp_id / client_identity_id unmarshals cleanly
	// and marshals cleanly with metadata:",optional" schema compatibility.
	legacyJSON := `{"record_id":"REC202609001","patient_id":"4","cid":"Qm123","file_hash":"abc","clinical_hash":"def","hospital_id":"1","creator_id":"1","data_type":"EMR","create_time":"2026-09-01T00:00:00Z"}`
	var asset MedicalAsset
	if err := json.Unmarshal([]byte(legacyJSON), &asset); err != nil {
		t.Fatalf("unmarshal legacy MedicalAsset failed: %v", err)
	}
	if asset.EndorserMSPID != "" || asset.ClientIdentityID != "" {
		t.Fatalf("expected empty identity fields for legacy asset, got %+v", asset)
	}
}

func TestChaincode_UnifiedContractsStampIdentityAndRejectDuplicates(t *testing.T) {
	contract := new(MedicalContract)
	ctx := newTestCtx("HospitalAMSP", "x509::CN=doc_li")

	// 1. 伪造身份字段必须在链码侧被覆写为真实提交方 MSP，且重复创建同一 RecordID 被拒绝
	err := contract.CreateMedicalAsset(ctx, `{"record_id":"REC-1","patient_id":"4","cid":"Qm1","file_hash":"fh1","clinical_hash":"ch1","endorser_msp_id":"SpoofedMSP"}`)
	if err != nil {
		t.Fatalf("CreateMedicalAsset failed: %v", err)
	}
	asset, err := contract.QueryMedicalAsset(ctx, "REC-1")
	if err != nil {
		t.Fatalf("QueryMedicalAsset failed: %v", err)
	}
	if asset.EndorserMSPID != "HospitalAMSP" {
		t.Fatalf("expected stamped EndorserMSPID=HospitalAMSP, got %q", asset.EndorserMSPID)
	}
	if err := contract.CreateMedicalRecord(ctx, "REC-1", "Qm2", "fh2", "1", "EMR", ""); err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Fatalf("expected duplicate CreateMedicalRecord error, got %v", err)
	}

	// 2. CreateAuthorization 与 RevokeAuthorization 统一使用 AuthorizationRecord 并强制 MSP 盖章与判重
	if err := contract.CreateAuthorization(ctx, "AUTH-1", "4", "1", "1", "SINGLE", "2027-01-01T00:00:00Z", "ACTIVE"); err != nil {
		t.Fatalf("CreateAuthorization failed: %v", err)
	}
	if err := contract.CreateAuthorizationRecord(ctx, `{"auth_no":"AUTH-1","patient_id":"4"}`); err == nil {
		t.Fatalf("expected duplicate CreateAuthorizationRecord error")
	}
	if err := contract.RevokeAuthorization(ctx, "AUTH-1"); err != nil {
		t.Fatalf("RevokeAuthorization failed: %v", err)
	}
	var savedAuth AuthorizationRecord
	if err := json.Unmarshal(ctx.stub.state["AUTH_AUTH-1"], &savedAuth); err != nil {
		t.Fatalf("unmarshal AUTH-1 failed: %v", err)
	}
	if savedAuth.Status != "REVOKED" || savedAuth.EndorserMSPID != "HospitalAMSP" {
		t.Fatalf("expected REVOKED with HospitalAMSP stamp, got %+v", savedAuth)
	}

	// 3. CreateAuditRecord / CreateAuditLog 统一被 QueryAuditLogs 解析且拒绝空 ID/重复 ID
	badCtx := newTestCtx("InvalidMSPName", "bad")
	if err := contract.CreateAuditLog(badCtx, "LOG-BAD", "1", "ACCESS", "REC-1", "LOW", ""); err == nil {
		t.Fatalf("expected CreateAuditLog to enforce MSP format validation")
	}
	if err := contract.CreateAuditRecord(ctx, `{"log_id":"LOG-1","user_id":"1","op_type":"ACCESS_EVALUATE","target_id":"REC-1","risk_level":"LOW"}`); err != nil {
		t.Fatalf("CreateAuditRecord failed: %v", err)
	}
	logs, err := contract.QueryAuditLogs(ctx, "REC-1")
	if err != nil {
		t.Fatalf("QueryAuditLogs failed: %v", err)
	}
	if len(logs) != 1 || logs[0].AuditID != "LOG-1" || logs[0].Action != "ACCESS_EVALUATE" || logs[0].RecordID != "REC-1" {
		t.Fatalf("unexpected QueryAuditLogs result: %+v", logs)
	}
}

func TestChaincode_Batch3Hardening_EmergencyAuthAndAuditPagination(t *testing.T) {
	contract := new(MedicalContract)
	hospCtx := newTestCtx("HospitalAMSP", "x509::CN=doc_h2")
	supCtx := &fakeTxContext{
		stub: hospCtx.stub,
		id:   &fakeClientIdentity{mspID: "Org1MSP", id: "x509::CN=sup_zhao", attrs: map[string]string{"role": "supervisor"}},
	}
	docRoleOrg1Ctx := &fakeTxContext{
		stub: hospCtx.stub,
		id:   &fakeClientIdentity{mspID: "Org1MSP", id: "x509::CN=doc_org1", attrs: map[string]string{"role": "doctor"}},
	}

	// 1. Empty QueryAuditLogs returns non-nil empty slice (marshals to "[]", never "null")
	emptyLogs, err := contract.QueryAuditLogs(hospCtx, "REC_NONE")
	if err != nil {
		t.Fatalf("QueryAuditLogs empty failed: %v", err)
	}
	if emptyLogs == nil {
		t.Fatalf("expected non-nil empty slice from QueryAuditLogs")
	}
	rawEmpty, _ := json.Marshal(emptyLogs)
	if string(rawEmpty) != "[]" {
		t.Fatalf("expected empty logs to marshal to '[]', got %s", string(rawEmpty))
	}

	// 2. CreateEmergencyRecord strips spoofed CLOSED_APPROVED and forces PENDING_AUDIT
	if err := contract.CreateEmergencyRecord(hospCtx, `{"event_no":"EA-B3-01","doctor_id":"2","patient_id":"4","record_id":"1","status":"CLOSED_APPROVED","supervisor_id":"999","audit_comment":"spoof"}`); err != nil {
		t.Fatalf("CreateEmergencyRecord failed: %v", err)
	}
	var createdEA EmergencyAccessRecord
	if err := json.Unmarshal(hospCtx.stub.state["EMERGENCY_EA-B3-01"], &createdEA); err != nil {
		t.Fatalf("unmarshal emergency failed: %v", err)
	}
	if createdEA.Status != "PENDING_AUDIT" || createdEA.SupervisorID != "" || createdEA.AuditComment != "" || createdEA.EndorserMSPID != "HospitalAMSP" {
		t.Fatalf("expected forced PENDING_AUDIT with HospitalAMSP provenance and stripped spoof fields, got %+v", createdEA)
	}

	// 3. Hospital MSP and doctor role are rejected by UpdateEmergencyStatus
	if err := contract.UpdateEmergencyStatus(hospCtx, "EA-B3-01", "CLOSED_APPROVED", "1", "self-approve", "", ""); err == nil {
		t.Fatalf("expected HospitalAMSP self-approval of emergency event to fail")
	}
	if err := contract.UpdateEmergencyStatus(docRoleOrg1Ctx, "EA-B3-01", "CLOSED_APPROVED", "1", "doc-role", "", ""); err == nil {
		t.Fatalf("expected role=doctor on Org1MSP to fail UpdateEmergencyStatus")
	}
	if err := contract.UpdateEmergencyStatus(supCtx, "EA-B3-01", "BOGUS_STATUS", "312", "bad status", "", ""); err == nil {
		t.Fatalf("expected invalid status enum to be rejected")
	}

	// 4. Supervisor on Org1MSP closes verdict, preserving creator EndorserMSPID while stamping AuditedByMSPID
	if err := contract.UpdateEmergencyStatus(supCtx, "EA-B3-01", "CLOSED_VIOLATION", "312", "违规", "RESTRICTED", ""); err != nil {
		t.Fatalf("supervisor UpdateEmergencyStatus failed: %v", err)
	}
	var closedEA EmergencyAccessRecord
	_ = json.Unmarshal(hospCtx.stub.state["EMERGENCY_EA-B3-01"], &closedEA)
	if closedEA.EndorserMSPID != "HospitalAMSP" || closedEA.AuditedByMSPID != "Org1MSP" {
		t.Fatalf("expected preserved EndorserMSPID=HospitalAMSP and AuditedByMSPID=Org1MSP, got %+v", closedEA)
	}
	// Terminal verdict lock
	if err := contract.UpdateEmergencyStatus(supCtx, "EA-B3-01", "CLOSED_APPROVED", "312", "flip", "", ""); err == nil {
		t.Fatalf("expected terminal-state lock to reject modifying CLOSED_VIOLATION")
	}

	// 5. Legacy Authorization migration preserves patient/target IDs and creator EndorserMSPID
	hospCtx.stub.state["AUTH_AUTH-LEG-1"] = []byte(`{"authorization_id":"AUTH-LEG-1","patient_id":"4","doctor_id":"2","hospital_id":"1","authorization_scope":"SINGLE","status":"ACTIVE"}`)
	if err := contract.RevokeAuthorizationRecord(supCtx, "AUTH-LEG-1"); err != nil {
		t.Fatalf("RevokeAuthorizationRecord legacy failed: %v", err)
	}
	var revAuth AuthorizationRecord
	_ = json.Unmarshal(hospCtx.stub.state["AUTH_AUTH-LEG-1"], &revAuth)
	if revAuth.AuthNo != "AUTH-LEG-1" || revAuth.PatientID != "4" || revAuth.TargetID != "2" || revAuth.Status != "REVOKED" || revAuth.RevokedByMSPID != "Org1MSP" {
		t.Fatalf("unexpected legacy revoked authorization: %+v", revAuth)
	}

	// 6. Composite key index lookup & pagination for AuditLog
	for i := 1; i <= 5; i++ {
		if err := contract.CreateAuditRecord(hospCtx, fmt.Sprintf(`{"log_id":"LOG-PAG-%d","user_id":"1","op_type":"ACCESS","target_id":"REC-PAG","risk_level":"LOW"}`, i)); err != nil {
			t.Fatalf("CreateAuditRecord %d failed: %v", i, err)
		}
	}
	idxLogs, err := contract.QueryAuditLogs(hospCtx, "REC-PAG")
	if err != nil || len(idxLogs) != 5 {
		t.Fatalf("expected 5 indexed audit logs for REC-PAG, got len=%d err=%v", len(idxLogs), err)
	}
	page1, err := contract.QueryAuditLogsPaginated(hospCtx, "REC-PAG", 2, "")
	if err != nil || len(page1.Records) != 2 || page1.Bookmark == "" {
		t.Fatalf("unexpected page1 result: %+v err=%v", page1, err)
	}
	page2, err := contract.QueryAuditLogsPaginated(hospCtx, "REC-PAG", 2, page1.Bookmark)
	if err != nil || len(page2.Records) != 2 {
		t.Fatalf("unexpected page2 result: %+v err=%v", page2, err)
	}
}

func TestChaincode_Batch4Hardening_FailClosedAuditorOwnershipTxTimeAndIndexedPagination(t *testing.T) {
	contract := new(MedicalContract)
	hospACtx := newTestCtx("HospitalAMSP", "x509::CN=doc_h1")
	hospBCtx := &fakeTxContext{
		stub: hospACtx.stub,
		id:   &fakeClientIdentity{mspID: "HospitalBMSP", id: "x509::CN=doc_h2"},
	}
	org1AdminNoRoleCtx := &fakeTxContext{
		stub: hospACtx.stub,
		id:   &fakeClientIdentity{mspID: "Org1MSP", id: "x509::CN=Admin@org1.example.com"},
	}
	org1SupervisorCtx := &fakeTxContext{
		stub: hospACtx.stub,
		id:   &fakeClientIdentity{mspID: "Org1MSP", id: "x509::CN=supervisor", attrs: map[string]string{"role": "supervisor"}},
	}
	regulatorNoRoleCtx := &fakeTxContext{
		stub: hospACtx.stub,
		id:   &fakeClientIdentity{mspID: "RegulatorMSP", id: "x509::CN=reg_auditor"},
	}
	regulatorDocRoleCtx := &fakeTxContext{
		stub: hospACtx.stub,
		id:   &fakeClientIdentity{mspID: "RegulatorMSP", id: "x509::CN=reg_doc", attrs: map[string]string{"role": "doctor"}},
	}

	// 1. Fail-Closed: Org1MSP without ABAC role attribute (e.g. cryptogen Admin@org1) MUST be rejected
	if err := contract.CreateEmergencyRecord(hospACtx, `{"event_no":"EA-B4-01","doctor_id":"2","patient_id":"4","record_id":"1","timestamp":"2099-01-01T00:00:00Z"}`); err != nil {
		t.Fatalf("CreateEmergencyRecord failed: %v", err)
	}
	if err := contract.UpdateEmergencyStatus(org1AdminNoRoleCtx, "EA-B4-01", "CLOSED_APPROVED", "1", "self-approve", "", "2099-01-01T00:00:00Z"); err == nil {
		t.Fatalf("expected Org1MSP without role attribute to be rejected (Fail-Closed)")
	}
	if err := contract.UpdateEmergencyStatus(regulatorDocRoleCtx, "EA-B4-01", "CLOSED_APPROVED", "1", "wrong-role", "", ""); err == nil {
		t.Fatalf("expected RegulatorMSP with role=doctor to be rejected")
	}
	// Dedicated RegulatorMSP without role attr can move to UNDER_INVESTIGATION
	if err := contract.UpdateEmergencyStatus(regulatorNoRoleCtx, "EA-B4-01", "UNDER_INVESTIGATION", "901", "reviewing", "", "2099-01-01T00:00:00Z"); err != nil {
		t.Fatalf("expected RegulatorMSP to be allowed: %v", err)
	}
	// Org1MSP with Fabric CA role=supervisor attr closes verdict
	if err := contract.UpdateEmergencyStatus(org1SupervisorCtx, "EA-B4-01", "CLOSED_APPROVED", "312", "verified", "", "2099-12-31T23:59:59Z"); err != nil {
		t.Fatalf("expected Org1MSP role=supervisor to succeed: %v", err)
	}

	// 2. Authoritative TxTimestamp overrides spoofed client timestamps
	expectedTxTime := "2026-02-02T02:40:00Z" // unix 1770000000
	var ea EmergencyAccessRecord
	if err := json.Unmarshal(hospACtx.stub.state["EMERGENCY_EA-B4-01"], &ea); err != nil {
		t.Fatalf("unmarshal emergency failed: %v", err)
	}
	if ea.Timestamp != expectedTxTime {
		t.Fatalf("expected CreateEmergencyRecord timestamp=%s (from TxTimestamp), got %s", expectedTxTime, ea.Timestamp)
	}
	if ea.AuditTime != expectedTxTime {
		t.Fatalf("expected UpdateEmergencyStatus audit_time=%s (from TxTimestamp), got %s", expectedTxTime, ea.AuditTime)
	}
	if err := contract.CreateMedicalAsset(hospACtx, `{"record_id":"REC-B4-TS","patient_id":"4","cid":"Qm1","file_hash":"f","clinical_hash":"c","create_time":"1999-01-01T00:00:00Z"}`); err != nil {
		t.Fatalf("CreateMedicalAsset failed: %v", err)
	}
	asset, err := contract.QueryMedicalAsset(hospACtx, "REC-B4-TS")
	if err != nil {
		t.Fatalf("QueryMedicalAsset failed: %v", err)
	}
	if asset.CreateTime != expectedTxTime {
		t.Fatalf("expected CreateMedicalAsset create_time=%s (from TxTimestamp), got %s", expectedTxTime, asset.CreateTime)
	}

	// 3. RevokeAuthorizationRecord: cross-MSP denied; repeated revoke idempotent without overwriting provenance
	if err := contract.CreateAuthorizationRecord(hospACtx, `{"auth_no":"AUTH-B4-01","patient_id":"4","target_type":"DOCTOR","target_id":"2","scope":"SINGLE","record_id":"1"}`); err != nil {
		t.Fatalf("CreateAuthorizationRecord failed: %v", err)
	}
	if err := contract.RevokeAuthorizationRecord(hospBCtx, "AUTH-B4-01"); err == nil {
		t.Fatalf("expected cross-MSP revocation by HospitalBMSP to be rejected")
	}
	if err := contract.RevokeAuthorizationRecord(org1AdminNoRoleCtx, "AUTH-B4-01"); err == nil {
		t.Fatalf("expected cross-MSP revocation by Org1MSP without supervisor role to be rejected")
	}
	// Original owner revokes at T1
	if err := contract.RevokeAuthorizationRecord(hospACtx, "AUTH-B4-01"); err != nil {
		t.Fatalf("owner RevokeAuthorizationRecord failed: %v", err)
	}
	// Advance TxTimestamp to T2 and replay revoke as supervisor -> must be idempotent & keep T1 provenance
	hospACtx.stub.ts = &timestamppb.Timestamp{Seconds: 1770003600}
	if err := contract.RevokeAuthorizationRecord(org1SupervisorCtx, "AUTH-B4-01"); err != nil {
		t.Fatalf("idempotent second revoke by supervisor should succeed: %v", err)
	}
	var authAfter AuthorizationRecord
	if err := json.Unmarshal(hospACtx.stub.state["AUTH_AUTH-B4-01"], &authAfter); err != nil {
		t.Fatalf("unmarshal AUTH-B4-01 failed: %v", err)
	}
	if authAfter.RevokedByMSPID != "HospitalAMSP" || authAfter.RevokeTime != expectedTxTime {
		t.Fatalf("idempotent revoke must NOT overwrite original provenance: got revoked_by=%s time=%s", authAfter.RevokedByMSPID, authAfter.RevokeTime)
	}

	// 4. Audit queries: empty recordID lookup must NOT fall back to full range scan; paginated per-record uses composite index; range endKey is "AUDIT`"
	for i := 1; i <= 30; i++ {
		if err := contract.CreateAuditRecord(hospACtx, fmt.Sprintf(`{"log_id":"LOG-NOISE-%02d","user_id":"1","op_type":"ACCESS","target_id":"REC-OTHER","risk_level":"LOW"}`, i)); err != nil {
			t.Fatalf("CreateAuditRecord noise %d failed: %v", i, err)
		}
	}
	for i := 1; i <= 3; i++ {
		if err := contract.CreateAuditRecord(hospACtx, fmt.Sprintf(`{"log_id":"LOG-HIT-%02d","user_id":"1","op_type":"ACCESS","target_id":"REC-TARGET","risk_level":"HIGH"}`, i)); err != nil {
			t.Fatalf("CreateAuditRecord target %d failed: %v", i, err)
		}
	}
	hospACtx.stub.rangeScanCount = 0
	hospACtx.stub.partialCompositePaginatedCount = 0

	emptyLogs, err := contract.QueryAuditLogs(hospACtx, "REC-EMPTY-NO-SCAN")
	if err != nil || len(emptyLogs) != 0 {
		t.Fatalf("expected 0 logs for REC-EMPTY-NO-SCAN, got len=%d err=%v", len(emptyLogs), err)
	}
	if hospACtx.stub.rangeScanCount != 0 {
		t.Fatalf("expected empty QueryAuditLogs to NOT fall back to GetStateByRange, got rangeScanCount=%d", hospACtx.stub.rangeScanCount)
	}

	p1, err := contract.QueryAuditLogsPaginated(hospACtx, "REC-TARGET", 2, "")
	if err != nil {
		t.Fatalf("QueryAuditLogsPaginated p1 failed: %v", err)
	}
	if len(p1.Records) != 2 || p1.Bookmark == "" {
		t.Fatalf("expected 2 target records on page 1 despite 30 noise records, got len=%d bookmark=%q", len(p1.Records), p1.Bookmark)
	}
	if hospACtx.stub.partialCompositePaginatedCount != 1 || hospACtx.stub.rangeScanCount != 0 {
		t.Fatalf("expected indexed pagination (composite=1, range=0), got composite=%d range=%d", hospACtx.stub.partialCompositePaginatedCount, hospACtx.stub.rangeScanCount)
	}
	p2, err := contract.QueryAuditLogsPaginated(hospACtx, "REC-TARGET", 2, p1.Bookmark)
	if err != nil || len(p2.Records) != 1 {
		t.Fatalf("expected 1 target record on page 2, got len=%d err=%v", len(p2.Records), err)
	}

	// Range scan for ALL must use strict prefix endKey "AUDIT`"
	allPage, err := contract.QueryAuditLogsPaginated(hospACtx, "ALL", 10, "")
	if err != nil || len(allPage.Records) != 10 {
		t.Fatalf("expected 10 records for ALL page 1, got len=%d err=%v", len(allPage.Records), err)
	}
	if hospACtx.stub.lastRangeEndKey != "AUDIT`" {
		t.Fatalf("expected strict AUDIT_ prefix upper bound 'AUDIT`', got %q", hospACtx.stub.lastRangeEndKey)
	}
}

func TestChaincode_SUP02_ClosedApprovedReopensOnPatientObjection_ViolationImmutable(t *testing.T) {
	contract := new(MedicalContract)
	hospCtx := newTestCtx("HospitalAMSP", "x509::CN=doc_h1")
	supCtx := &fakeTxContext{
		stub: hospCtx.stub,
		id:   &fakeClientIdentity{mspID: "Org1MSP", id: "x509::CN=supervisor", attrs: map[string]string{"role": "supervisor"}},
	}

	// 1. Create emergency event & close as CLOSED_APPROVED
	if err := contract.CreateEmergencyRecord(hospCtx, `{"event_no":"EA-SUP02-1","doctor_id":"2","patient_id":"4","record_id":"1"}`); err != nil {
		t.Fatalf("CreateEmergencyRecord failed: %v", err)
	}
	if err := contract.UpdateEmergencyStatus(supCtx, "EA-SUP02-1", "CLOSED_APPROVED", "312", "提前合规结案", "NORMAL", ""); err != nil {
		t.Fatalf("close APPROVED failed: %v", err)
	}

	// 2. Normal supervisor override / invalid reopen on CLOSED_APPROVED must be rejected
	if err := contract.UpdateEmergencyStatus(supCtx, "EA-SUP02-1", "CLOSED_VIOLATION", "312", "direct flip", "RESTRICTED", ""); err == nil {
		t.Fatalf("expected CLOSED_APPROVED -> CLOSED_VIOLATION directly to fail")
	}
	if err := contract.UpdateEmergencyStatus(supCtx, "EA-SUP02-1", "UNDER_INVESTIGATION", "312", "missing prefix", "NONE", ""); err == nil {
		t.Fatalf("expected reopen without [PATIENT_OBJECTED_REOPEN] prefix to fail")
	}
	if err := contract.UpdateEmergencyStatus(supCtx, "EA-SUP02-1", "UNDER_INVESTIGATION", "312", "[PATIENT_OBJECTED_REOPEN] bad punish", "RESTRICTED", ""); err == nil {
		t.Fatalf("expected reopen with punishment=RESTRICTED to fail")
	}

	// 3. Valid patient-objection reopen succeeds
	if err := contract.UpdateEmergencyStatus(supCtx, "EA-SUP02-1", "UNDER_INVESTIGATION", "PATIENT_REOPEN_SYSTEM", "[PATIENT_OBJECTED_REOPEN] 本人当时未就诊", "NONE", ""); err != nil {
		t.Fatalf("expected valid CLOSED_APPROVED -> UNDER_INVESTIGATION reopen to succeed: %v", err)
	}
	var reopened EmergencyAccessRecord
	_ = json.Unmarshal(hospCtx.stub.state["EMERGENCY_EA-SUP02-1"], &reopened)
	if reopened.Status != "UNDER_INVESTIGATION" {
		t.Fatalf("expected status=UNDER_INVESTIGATION, got %s", reopened.Status)
	}

	// 4. Subsequent CLOSED_VIOLATION is strictly immutable even with reopen prefix
	if err := contract.UpdateEmergencyStatus(supCtx, "EA-SUP02-1", "CLOSED_VIOLATION", "312", "核实违规", "RESTRICTED", ""); err != nil {
		t.Fatalf("close VIOLATION failed: %v", err)
	}
	if err := contract.UpdateEmergencyStatus(supCtx, "EA-SUP02-1", "UNDER_INVESTIGATION", "PATIENT_REOPEN_SYSTEM", "[PATIENT_OBJECTED_REOPEN] late objection", "NONE", ""); err == nil {
		t.Fatalf("expected CLOSED_VIOLATION to remain strictly immutable")
	}

	// 5. SUP-03: AuditRecord supports optional Reason while staying compatible with legacy records without reason
	if err := contract.CreateAuditRecord(hospCtx, `{"log_id":"LOG-SUP03-WITH","user_id":"312","op_type":"UNRESTRICT_DOCTOR","target_id":"2","risk_level":"LOW","reason":"完成整改考核合格"}`); err != nil {
		t.Fatalf("CreateAuditRecord with reason failed: %v", err)
	}
	if err := contract.CreateAuditRecord(hospCtx, `{"log_id":"LOG-SUP03-LEGACY","user_id":"312","op_type":"ACCESS","target_id":"1","risk_level":"LOW"}`); err != nil {
		t.Fatalf("CreateAuditRecord legacy without reason failed: %v", err)
	}
	var withReason AuditRecord
	if err := json.Unmarshal(hospCtx.stub.state["AUDIT_LOG-SUP03-WITH"], &withReason); err != nil {
		t.Fatalf("unmarshal audit with reason failed: %v", err)
	}
	if withReason.Reason != "完成整改考核合格" {
		t.Fatalf("expected reason preserved on chain, got %q", withReason.Reason)
	}
}

func TestChaincode_Module3AuditRegression(t *testing.T) {
	contract := new(MedicalContract)
	hospCtx := newTestCtx("HospitalAMSP", "x509::CN=doc_h1")
	org2NoRoleCtx := &fakeTxContext{
		stub: hospCtx.stub,
		id:   &fakeClientIdentity{mspID: "Org2MSP", id: "x509::CN=Admin@org2.example.com"},
	}
	org2SupCtx := &fakeTxContext{
		stub: hospCtx.stub,
		id:   &fakeClientIdentity{mspID: "Org2MSP", id: "x509::CN=sup_org2", attrs: map[string]string{"role": "supervisor"}},
	}

	// 1. P1-1: Org2MSP requires role=supervisor/admin for UpdateEmergencyStatus
	if err := contract.CreateEmergencyRecord(hospCtx, `{"event_no":"EA-M3-01","doctor_id":"2","patient_id":"4","record_id":"1"}`); err != nil {
		t.Fatalf("CreateEmergencyRecord failed: %v", err)
	}
	if err := contract.UpdateEmergencyStatus(org2NoRoleCtx, "EA-M3-01", "CLOSED_APPROVED", "501", "no role", "", ""); err == nil {
		t.Fatalf("expected Org2MSP without role attribute to be rejected")
	}
	if err := contract.UpdateEmergencyStatus(org2SupCtx, "EA-M3-01", "CLOSED_APPROVED", "501", "approved", "NORMAL", ""); err != nil {
		t.Fatalf("expected Org2MSP with role=supervisor to succeed: %v", err)
	}

	// 2. P1-2: Required fields & enum checks across the 4 write endpoints
	if err := contract.CreateMedicalAsset(hospCtx, `{"record_id":"REC-EMPTY-HASH","patient_id":"4"}`); err == nil {
		t.Fatalf("expected CreateMedicalAsset with empty hashes to fail")
	}
	if err := contract.CreateMedicalAsset(hospCtx, `{"record_id":"REC-BAD-TYPE","file_hash":"fh","data_type":"INVALID_TYPE"}`); err == nil {
		t.Fatalf("expected CreateMedicalAsset with invalid data_type to fail")
	}
	if err := contract.CreateAuthorizationRecord(hospCtx, `{"auth_no":"AUTH-NO-PAT","target_type":"DOCTOR","scope":"SINGLE"}`); err == nil {
		t.Fatalf("expected CreateAuthorizationRecord without patient_id to fail")
	}
	if err := contract.CreateAuthorizationRecord(hospCtx, `{"auth_no":"AUTH-BAD-TARGET","patient_id":"4","target_type":"ADMIN","scope":"SINGLE"}`); err == nil {
		t.Fatalf("expected CreateAuthorizationRecord with invalid target_type to fail")
	}
	if err := contract.CreateAuthorizationRecord(hospCtx, `{"auth_no":"AUTH-BAD-SCOPE","patient_id":"4","target_type":"DOCTOR","scope":"GLOBAL"}`); err == nil {
		t.Fatalf("expected CreateAuthorizationRecord with invalid scope to fail")
	}
	if err := contract.CreateAuthorizationRecord(hospCtx, `{"auth_no":"AUTH-REV-INIT","patient_id":"4","target_type":"DOCTOR","scope":"SINGLE","status":"REVOKED"}`); err == nil {
		t.Fatalf("expected CreateAuthorizationRecord with non-ACTIVE initial status to fail")
	}
	if err := contract.CreateEmergencyRecord(hospCtx, `{"event_no":"EA-MISSING-FIELDS","doctor_id":"2"}`); err == nil {
		t.Fatalf("expected CreateEmergencyRecord missing patient_id/record_id to fail")
	}
	if err := contract.CreateAuditRecord(hospCtx, `{"log_id":"LOG-MISSING-OP","user_id":"1"}`); err == nil {
		t.Fatalf("expected CreateAuditRecord missing op_type to fail")
	}
	if err := contract.CreateAuditRecord(hospCtx, `{"log_id":"LOG-BAD-RISK","user_id":"1","op_type":"ACCESS","risk_level":"EXTREME"}`); err == nil {
		t.Fatalf("expected CreateAuditRecord invalid risk_level to fail")
	}

	// 3. P2-1: CreateCompositeKey error must fail CreateAuditRecord without writing orphan main key
	hospCtx.stub.compositeKeyErr = fmt.Errorf("mock composite key failure")
	if err := contract.CreateAuditRecord(hospCtx, `{"log_id":"LOG-IDX-ERR","user_id":"1","op_type":"ACCESS","target_id":"REC-IDX","risk_level":"LOW"}`); err == nil {
		t.Fatalf("expected CreateAuditRecord to propagate CreateCompositeKey error")
	}
	if hospCtx.stub.state["AUDIT_LOG-IDX-ERR"] != nil {
		t.Fatalf("expected main audit key NOT to be persisted when composite key creation fails")
	}
	hospCtx.stub.compositeKeyErr = nil

	// 4. P2-2: QueryAuditLogs / Paginated preserve full provenance fields and validate caller MSP
	if err := contract.CreateAuditRecord(hospCtx, `{"log_id":"LOG-FULL-01","user_id":"312","op_type":"UNRESTRICT_DOCTOR","target_type":"USER","target_id":"REC-FULL","hospital_id":"2","result":"SUCCESS","risk_level":"MEDIUM","reason":"整改合格"}`); err != nil {
		t.Fatalf("CreateAuditRecord full failed: %v", err)
	}
	logs, err := contract.QueryAuditLogs(hospCtx, "REC-FULL")
	if err != nil || len(logs) != 1 {
		t.Fatalf("QueryAuditLogs full failed: len=%d err=%v", len(logs), err)
	}
	got := logs[0]
	if got.TargetType != "USER" || got.HospitalID != "2" || got.Result != "SUCCESS" || got.Reason != "整改合格" || got.EndorserMSPID != "HospitalAMSP" || got.ClientIdentityID != "x509::CN=doc_h1" {
		t.Fatalf("expected full provenance fields preserved, got %+v", got)
	}
	page, err := contract.QueryAuditLogsPaginated(hospCtx, "REC-FULL", 10, "")
	if err != nil || len(page.Records) != 1 || page.Records[0].EndorserMSPID != "HospitalAMSP" {
		t.Fatalf("expected paginated provenance fields preserved, got %+v err=%v", page, err)
	}
	badMSPCtx := &fakeTxContext{
		stub: hospCtx.stub,
		id:   &fakeClientIdentity{mspID: "BadMSPName", id: "bad"},
	}
	if _, err := contract.QueryAuditLogs(badMSPCtx, "REC-FULL"); err == nil {
		t.Fatalf("expected invalid MSP to be rejected by QueryAuditLogs")
	}
	if _, err := contract.QueryAuditLogsPaginated(badMSPCtx, "REC-FULL", 10, ""); err == nil {
		t.Fatalf("expected invalid MSP to be rejected by QueryAuditLogsPaginated")
	}
}
