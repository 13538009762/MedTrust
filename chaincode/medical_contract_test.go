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
	state map[string][]byte
	ts    *timestamppb.Timestamp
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

func (s *fakeStub) GetStateByRangeWithPagination(startKey, endKey string, pageSize int32, bookmark string) (shim.StateQueryIteratorInterface, *peer.QueryResponseMetadata, error) {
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
