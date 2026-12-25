package controller_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/crypto"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func TestAuditBatch1_DoctorCannotSelfEscalateTitle(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()

	doc := model.User{
		UserNo:       fmt.Sprintf("DOC_TITLE_%d", ts),
		Username:     fmt.Sprintf("doc_title_%d", ts),
		RealName:     "住院医测试",
		IDCard:       "110101199001011234",
		Role:         "doctor",
		HospitalID:   1,
		DepartmentID: 1,
		Title:        "住院医师",
		Status:       "NORMAL",
	}
	if err := repository.DB.Create(&doc).Error; err != nil {
		t.Fatalf("create doctor failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&doc)
	})

	payload := `{"real_name":"住院医测试","phone":"13811112222","id_card":"110101199001011234","title":"主任医师"}`
	req := httptest.NewRequest(http.MethodPut, "/api/v1/auth/profile", bytes.NewBufferString(payload))
	req.Header.Set("Authorization", authHeader(t, &doc))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT /auth/profile status=%d body=%s", w.Code, w.Body.String())
	}

	var refreshed model.User
	if err := repository.DB.First(&refreshed, doc.ID).Error; err != nil {
		t.Fatalf("reload doctor failed: %v", err)
	}
	if refreshed.Title != "住院医师" {
		t.Fatalf("医生通过个人资料自改职称提权成功: got=%q want=住院医师", refreshed.Title)
	}
}

func TestAuditBatch1_SubmitAccessRequestIDORAndPendingLeakBlocked(t *testing.T) {
	r := initHighVulnTestEnv(t)
	docLi, docWang, _, patZhang, _, _ := loadSecuritySeedUsers(t)
	ts := time.Now().UnixNano()

	patVictim := model.User{
		UserNo:   fmt.Sprintf("PAT_VIC_%d", ts),
		Username: fmt.Sprintf("pat_vic_%d", ts),
		RealName: "受害患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	if err := repository.DB.Create(&patVictim).Error; err != nil {
		t.Fatalf("create victim patient failed: %v", err)
	}
	secretDiag := fmt.Sprintf("高度机密精神心理诊断_%d", ts)
	recVictim := model.MedicalRecord{
		RecordNo:   fmt.Sprintf("REC_VIC_%d", ts),
		PatientID:  patVictim.ID,
		DoctorID:   docLi.ID,
		HospitalID: docLi.HospitalID,
		DataType:   "EMR",
		Diagnosis:  secretDiag,
		Status:     "COMPLETED",
		SyncStatus: service.SyncStatusCompleted,
		CreatedAt:  time.Now(),
	}
	if err := repository.DB.Create(&recVictim).Error; err != nil {
		t.Fatalf("create victim record failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Where("record_id = ?", recVictim.ID).Delete(&model.AccessRequest{})
		repository.DB.Unscoped().Delete(&recVictim)
		repository.DB.Unscoped().Delete(&patVictim)
	})

	// 恶意医生将受害者 record_id 与共谋患者 patZhang.ID 配对提交访问申请
	body := fmt.Sprintf(`{"patient_id":%d,"record_id":%d,"purpose":"IDOR probe"}`, patZhang.ID, recVictim.ID)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/access/requests", bytes.NewBufferString(body))
	req.Header.Set("Authorization", authHeader(t, docWang))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("跨患者 IDOR SubmitAccessRequest 预期 403，实际=%d body=%s", w.Code, w.Body.String())
	}

	var cnt int64
	repository.DB.Model(&model.AccessRequest{}).
		Where("doctor_id = ? AND patient_id = ? AND record_id = ?", docWang.ID, patZhang.ID, recVictim.ID).
		Count(&cnt)
	if cnt != 0 {
		t.Fatalf("跨患者 IDOR 不应在 access_requests 落库 PENDING 记录, count=%d", cnt)
	}

	// 即便历史库中存在一条错配 AccessRequest，ListPendingRequests 也绝不可暴露受害者诊断
	badReq := model.AccessRequest{
		RequestNo: fmt.Sprintf("REQ_BAD_%d", ts),
		DoctorID:  docWang.ID,
		PatientID: patZhang.ID,
		RecordID:  recVictim.ID,
		Status:    "PENDING",
		ScopeType: "SINGLE",
		ExpireAt:  time.Now().Add(24 * time.Hour),
		CreatedAt: time.Now(),
	}
	repository.DB.Create(&badReq)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&badReq)
	})

	reqPend := httptest.NewRequest(http.MethodGet, "/api/v1/access/requests/pending", nil)
	reqPend.Header.Set("Authorization", authHeader(t, patZhang))
	wPend := httptest.NewRecorder()
	r.ServeHTTP(wPend, reqPend)
	if wPend.Code != http.StatusOK {
		t.Fatalf("GET /access/requests/pending failed: %d %s", wPend.Code, wPend.Body.String())
	}
	if strings.Contains(wPend.Body.String(), secretDiag) {
		t.Fatalf("ListPendingRequests 泄露了非本人病历诊断明文: %s", wPend.Body.String())
	}
}

func TestAuditBatch1_ListAuthorizationsMasksRevokedDiagnosisForDoctor(t *testing.T) {
	r := initHighVulnTestEnv(t)
	docLi, docWang, _, patZhang, _, _ := loadSecuritySeedUsers(t)
	ts := time.Now().UnixNano()

	secretDiag := fmt.Sprintf("撤销后绝不可见的私密诊断_%d", ts)
	rec := model.MedicalRecord{
		RecordNo:   fmt.Sprintf("REC_REV_MASK_%d", ts),
		PatientID:  patZhang.ID,
		DoctorID:   docLi.ID,
		HospitalID: docLi.HospitalID,
		DataType:   "EMR",
		Diagnosis:  secretDiag,
		Status:     "COMPLETED",
		SyncStatus: service.SyncStatusCompleted,
		CreatedAt:  time.Now(),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create record failed: %v", err)
	}
	revokedAuth := model.Authorization{
		AuthNo:         fmt.Sprintf("AUTH_REV_MASK_%d", ts),
		PatientID:      patZhang.ID,
		AuthTargetType: "DOCTOR",
		AuthTargetID:   docWang.ID,
		ScopeType:      "SINGLE",
		RecordID:       rec.ID,
		StartTime:      time.Now().Add(-2 * time.Hour),
		EndTime:        time.Now().Add(24 * time.Hour),
		Status:         "REVOKED",
		CreatedAt:      time.Now().Add(-2 * time.Hour),
	}
	repository.DB.Create(&revokedAuth)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&revokedAuth)
		repository.DB.Unscoped().Delete(&rec)
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/authorizations?status=REVOKED", nil)
	req.Header.Set("Authorization", authHeader(t, docWang))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /authorizations failed: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), secretDiag) {
		t.Fatalf("医生查询已撤销授权时泄露了临床诊断明文: %s", w.Body.String())
	}
}

func TestAuditBatch1_RevokeAllPreservesPrivateLocks(t *testing.T) {
	r := initHighVulnTestEnv(t)
	_, docWang, _, patZhang, _, _ := loadSecuritySeedUsers(t)
	ts := time.Now().UnixNano()

	privAuth := model.Authorization{
		AuthNo:         fmt.Sprintf("AUTH_PRIV_KEEP_%d", ts),
		PatientID:      patZhang.ID,
		AuthTargetType: "PRIVATE",
		AuthTargetID:   0,
		ScopeType:      "SINGLE",
		RecordID:       1,
		StartTime:      time.Now().Add(-time.Hour),
		EndTime:        time.Now().AddDate(10, 0, 0),
		Status:         "ACTIVE",
		CreatedAt:      time.Now(),
	}
	grantAuth := model.Authorization{
		AuthNo:         fmt.Sprintf("AUTH_GRANT_REV_%d", ts),
		PatientID:      patZhang.ID,
		AuthTargetType: "DOCTOR",
		AuthTargetID:   docWang.ID,
		ScopeType:      "SINGLE",
		RecordID:       2,
		StartTime:      time.Now().Add(-time.Hour),
		EndTime:        time.Now().Add(24 * time.Hour),
		Status:         "ACTIVE",
		CreatedAt:      time.Now(),
	}
	repository.DB.Create(&privAuth)
	repository.DB.Create(&grantAuth)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&privAuth)
		repository.DB.Unscoped().Delete(&grantAuth)
	})

	// 预先将正常授权写入 mock 账本，确保链码撤销成功
	_, _, _ = blockchain.DefaultService.CommitAsset("AUTHORIZATION", grantAuth.AuthNo, map[string]interface{}{
		"auth_no":    grantAuth.AuthNo,
		"patient_id": patZhang.ID,
		"status":     "ACTIVE",
	})

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/authorizations/revoke-all", nil)
	req.Header.Set("Authorization", authHeader(t, patZhang))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("DELETE /authorizations/revoke-all failed: %d %s", w.Code, w.Body.String())
	}

	var checkPriv, checkGrant model.Authorization
	repository.DB.First(&checkPriv, privAuth.ID)
	repository.DB.First(&checkGrant, grantAuth.ID)
	if checkPriv.Status != "ACTIVE" {
		t.Fatalf("一键撤销不应撤销 PRIVATE 隐私锁! got=%s want=ACTIVE", checkPriv.Status)
	}
	if checkGrant.Status != "REVOKED" {
		t.Fatalf("一键撤销应撤销普通 DOCTOR 授权! got=%s want=REVOKED", checkGrant.Status)
	}
}

func TestAuditBatch1_NightCrossHospitalRecentExplicitConfirmUnblocked(t *testing.T) {
	_ = initHighVulnTestEnv(t)
	docLi, docWang, _, patZhang, _, _ := loadSecuritySeedUsers(t)
	ts := time.Now().UnixNano()

	nightTime := time.Date(2026, 12, 9, 22, 30, 0, 0, time.Local)
	service.DefaultAccessEngine.SetClock(func() time.Time { return nightTime })
	defer service.DefaultAccessEngine.SetClock(nil)

	rec := model.MedicalRecord{
		RecordNo:   fmt.Sprintf("REC_NIGHT_%d", ts),
		PatientID:  patZhang.ID,
		DoctorID:   docLi.ID,
		HospitalID: docLi.HospitalID,
		DataType:   "EMR",
		Diagnosis:  "夜间跨院会诊测试",
		Status:     "COMPLETED",
		SyncStatus: service.SyncStatusCompleted,
		CreatedAt:  nightTime.Add(-24 * time.Hour),
	}
	repository.DB.Create(&rec)

	// 1. 超过 30 分钟的旧授权在夜间仍应走 PENDING_CONFIRM（需要患者二次确认）
	oldAuth := model.Authorization{
		AuthNo:         fmt.Sprintf("AUTH_NIGHT_OLD_%d", ts),
		PatientID:      patZhang.ID,
		AuthTargetType: "DOCTOR",
		AuthTargetID:   docWang.ID,
		ScopeType:      "SINGLE",
		RecordID:       rec.ID,
		StartTime:      nightTime.Add(-2 * time.Hour),
		EndTime:        nightTime.Add(24 * time.Hour),
		Status:         "ACTIVE",
		CreatedAt:      nightTime.Add(-2 * time.Hour),
	}
	repository.DB.Create(&oldAuth)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&oldAuth)
		repository.DB.Unscoped().Delete(&rec)
	})

	decOld, err := service.DefaultAccessEngine.EvaluateAccess(docWang.ID, patZhang.ID, rec.ID, false)
	if err != nil {
		t.Fatalf("EvaluateAccess old auth failed: %v", err)
	}
	if decOld.Allowed || decOld.Decision != "PENDING_CONFIRM" {
		t.Fatalf("夜间旧授权预期 PENDING_CONFIRM，实际 allowed=%v decision=%s", decOld.Allowed, decOld.Decision)
	}

	// 2. 患者近期（5分钟前）刚刚显式批准或密钥解锁的新授权，在夜间（22:30）应直接核验放行，不再死锁
	freshAuth := model.Authorization{
		AuthNo:         fmt.Sprintf("AUTH_NIGHT_FRESH_%d", ts),
		PatientID:      patZhang.ID,
		AuthTargetType: "DOCTOR",
		AuthTargetID:   docWang.ID,
		ScopeType:      "SINGLE",
		RecordID:       rec.ID,
		StartTime:      nightTime.Add(-5 * time.Minute),
		EndTime:        nightTime.Add(24 * time.Hour),
		Status:         "ACTIVE",
		CreatedAt:      nightTime.Add(-5 * time.Minute),
	}
	repository.DB.Create(&freshAuth)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&freshAuth)
	})

	decFresh, err := service.DefaultAccessEngine.EvaluateAccess(docWang.ID, patZhang.ID, rec.ID, false)
	if err != nil {
		t.Fatalf("EvaluateAccess fresh auth failed: %v", err)
	}
	if !decFresh.Allowed || decFresh.Decision != "ALLOWED" {
		t.Fatalf("夜间新近确认授权预期 ALLOWED，实际 allowed=%v decision=%s reason=%s", decFresh.Allowed, decFresh.Decision, decFresh.Reason)
	}
}

func TestAuditBatch1_VerifyRecordFailsClosedOnMissingIPFSWithEmptyDEK(t *testing.T) {
	_ = initHighVulnTestEnv(t)
	docLi, _, _, patZhang, _, _ := loadSecuritySeedUsers(t)
	ts := time.Now().UnixNano()

	recNo := fmt.Sprintf("REC_BYPASS_%d", ts)
	rec := model.MedicalRecord{
		RecordNo:   recNo,
		PatientID:  patZhang.ID,
		DoctorID:   docLi.ID,
		HospitalID: docLi.HospitalID,
		DataType:   "EMR",
		Diagnosis:  "篡改绕过测试",
		Status:     "COMPLETED",
		SyncStatus: service.SyncStatusCompleted,
		CreatedAt:  time.Now(),
	}
	repository.DB.Create(&rec)

	fakeHash := crypto.ComputeSHA256([]byte("tampered-plaintext"))
	f := model.MedicalFile{
		RecordID:     rec.ID,
		FileName:     "missing_blob.pdf",
		FileType:     "pdf",
		FileSize:     128,
		IPFSCID:      fmt.Sprintf("QmMissingBlob%d", ts),
		FileHash:     fakeHash,
		EncryptedDEK: "", // 攻击者清空 EncryptedDEK 试图绕过 IPFS 拉取与 GCM 校验
		IVNonce:      "",
		CreatedAt:    time.Now(),
	}
	repository.DB.Create(&f)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&f)
		repository.DB.Unscoped().Delete(&rec)
	})

	rec.Files = []model.MedicalFile{f}
	clinicalHash := service.ComputeRecordHash(&rec)
	txID, height, err := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", recNo, map[string]interface{}{
		"record_no":     recNo,
		"patient_id":    rec.PatientID,
		"doctor_id":     rec.DoctorID,
		"hospital_id":   rec.HospitalID,
		"cid":           f.IPFSCID,
		"file_hash":     fakeHash,
		"clinical_hash": clinicalHash,
	})
	if err != nil {
		t.Fatalf("CommitAsset failed: %v", err)
	}
	repository.DB.Model(&rec).Updates(map[string]interface{}{"fabric_tx_id": txID, "block_height": height})

	res, err := service.DefaultVerificationService.Verify(rec.ID)
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if res.Verified {
		t.Fatalf("IPFS 密文块缺失且 EncryptedDEK 为空时绝不可返回 Verified=true")
	}
	if len(res.Stages) > 0 && res.Stages[0].Passed {
		t.Fatalf("IPFS 密文块缺失时阶段一必须失败")
	}
}

func TestAuditBatch1_EnsureBaselineLedgerAnchoredSkipsWaitingExam(t *testing.T) {
	_ = initHighVulnTestEnv(t)
	docLi, _, _, patZhang, _, _ := loadSecuritySeedUsers(t)
	ts := time.Now().UnixNano()

	recNo := fmt.Sprintf("REC_WAIT_%d", ts)
	rec := model.MedicalRecord{
		RecordNo:   recNo,
		PatientID:  patZhang.ID,
		DoctorID:   docLi.ID,
		HospitalID: docLi.HospitalID,
		DataType:   "EMR",
		Diagnosis:  "",
		Status:     "WAITING_EXAM",
		SyncStatus: service.SyncStatusPending,
		CreatedAt:  time.Now(),
	}
	repository.DB.Create(&rec)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&rec)
	})

	service.EnsureBaselineLedgerAnchored()

	var reloaded model.MedicalRecord
	repository.DB.First(&reloaded, rec.ID)
	if reloaded.FabricTxID != "" {
		t.Fatalf("EnsureBaselineLedgerAnchored 不应将 WAITING_EXAM 在途病历强行上链，实际 tx_id=%s", reloaded.FabricTxID)
	}
	if _, exists := blockchain.DefaultService.QueryAsset(recNo); exists {
		t.Fatalf("EnsureBaselineLedgerAnchored 不应为 WAITING_EXAM 写入链上资产")
	}
	_ = context.Background()
	_ = json.Marshal
}
