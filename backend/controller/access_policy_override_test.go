package controller_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func TestPAT02_SingleRecordPolicyStrictlyOverridesGlobalAllDoctors(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()

	pat := model.User{UserNo: fmt.Sprintf("PAT_P02_%d", ts), Username: fmt.Sprintf("pat_p02_%d", ts), RealName: "策略测试患者", Role: "patient", Status: "NORMAL"}
	docOwner := model.User{UserNo: fmt.Sprintf("DOC_OWN_%d", ts), Username: fmt.Sprintf("doc_own_%d", ts), RealName: "经治医生", Role: "doctor", HospitalID: 1, Status: "NORMAL"}
	docA := model.User{UserNo: fmt.Sprintf("DOC_A_%d", ts), Username: fmt.Sprintf("doc_a_%d", ts), RealName: "王定向医生", Role: "doctor", HospitalID: 2, Status: "NORMAL"}
	docB := model.User{UserNo: fmt.Sprintf("DOC_B_%d", ts), Username: fmt.Sprintf("doc_b_%d", ts), RealName: "赵外院医生", Role: "doctor", HospitalID: 3, Status: "NORMAL"}
	for _, u := range []*model.User{&pat, &docOwner, &docA, &docB} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user failed: %v", err)
		}
	}

	rec1 := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_P02_1_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       docOwner.ID,
		HospitalID:     1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		Diagnosis:      "单份专属策略测试病历1",
		Status:         "COMPLETED",
		CreatedAt:      time.Now(),
	}
	rec2 := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_P02_2_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       docOwner.ID,
		HospitalID:     1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		Diagnosis:      "单份专属策略测试病历2",
		Status:         "COMPLETED",
		CreatedAt:      time.Now(),
	}
	for _, rec := range []*model.MedicalRecord{&rec1, &rec2} {
		if err := repository.DB.Create(rec).Error; err != nil {
			t.Fatalf("create record failed: %v", err)
		}
	}

	t.Cleanup(func() {
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.AccessRequest{})
		repository.DB.Unscoped().Delete(&rec1)
		repository.DB.Unscoped().Delete(&rec2)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&docOwner)
		repository.DB.Unscoped().Delete(&docA)
		repository.DB.Unscoped().Delete(&docB)
	})

	// 1. 患者先开启全局 ALL_DOCTORS（不提前点击 PRIVATE）
	if _, err := service.DefaultAccessPolicyService.BatchSetAccessPolicy(context.Background(), pat.ID, service.BatchSetAccessPolicyInput{
		PolicyType: "ALL_DOCTORS",
		Days:       30,
	}); err != nil {
		t.Fatalf("BatchSetAccessPolicy ALL_DOCTORS failed: %v", err)
	}

	// 2. 患者将 rec1 直接设为「仅限王定向医生 (DOCTOR = docA)」
	resDoc, err := service.DefaultAccessPolicyService.SetRecordAccessPolicy(context.Background(), pat.ID, &rec1, service.SetRecordAccessPolicyInput{
		RecordID:     rec1.ID,
		PolicyType:   "DOCTOR",
		AuthTargetID: docA.ID,
		Days:         14,
	})
	if err != nil {
		t.Fatalf("SetRecordAccessPolicy DOCTOR failed: %v", err)
	}

	// 2a. docA 命中白名单 -> ALLOWED
	decA, err := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
		UserID: docA.ID, Role: "doctor", PatientID: pat.ID, RecordID: rec1.ID, Action: "READ", Purpose: "DIAGNOSIS",
	})
	if err != nil || !decA.Allowed {
		t.Fatalf("targeted docA must be ALLOWED on rec1, got allowed=%v reason=%s err=%v", decA != nil && decA.Allowed, decA.Reason, err)
	}

	// 2b. docB 未命中单份白名单 -> 必须 REJECTED，严禁回落全局 ALL_DOCTORS
	decB, err := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
		UserID: docB.ID, Role: "doctor", PatientID: pat.ID, RecordID: rec1.ID, Action: "READ", Purpose: "DIAGNOSIS",
	})
	if err != nil || decB.Allowed {
		t.Fatalf("【PAT-02 越权漏洞】非白名单 docB 命中全局 ALL_DOCTORS 绕过了单份 DOCTOR 专属策略: allowed=%v reason=%s", decB != nil && decB.Allowed, decB.Reason)
	}

	// 2c. 患者视角 GetRecords 应展示专属医生摘要，而非误显示为「私密受控」
	patRecs, err := service.DefaultMedicalService.GetRecords(pat.ID, 0, 0, 0, pat.ID, false, "", "", 1, 50)
	if err != nil {
		t.Fatalf("GetRecords as patient failed: %v", err)
	}
	foundRec1 := false
	for _, pr := range patRecs {
		if pr.ID == rec1.ID {
			foundRec1 = true
			if pr.SharingScope != "DOCTOR" || !strings.Contains(pr.SharingSummary, "王定向医生") {
				t.Fatalf("patient sharing summary expected DOCTOR/王定向医生, got scope=%s summary=%s", pr.SharingScope, pr.SharingSummary)
			}
		}
	}
	if !foundRec1 {
		t.Fatalf("rec1 not found in patient GetRecords")
	}

	// 2d. 患者撤销 docA 的单份授权后，rec1 必须回退到私密锁定态，docA 与 docB 均不得再通过全局 ALL_DOCTORS 调阅
	patAuth := authHeader(t, &pat)
	reqRev := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/v1/authorizations/%d", resDoc.Auth.ID), nil)
	reqRev.Header.Set("Authorization", patAuth)
	wRev := httptest.NewRecorder()
	r.ServeHTTP(wRev, reqRev)
	if wRev.Code != http.StatusOK {
		t.Fatalf("revoke single doctor auth expected 200, got %d: %s", wRev.Code, wRev.Body.String())
	}
	decAAfter, _ := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
		UserID: docA.ID, Role: "doctor", PatientID: pat.ID, RecordID: rec1.ID, Action: "READ", Purpose: "DIAGNOSIS",
	})
	decBAfter, _ := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
		UserID: docB.ID, Role: "doctor", PatientID: pat.ID, RecordID: rec1.ID, Action: "READ", Purpose: "DIAGNOSIS",
	})
	if decAAfter.Allowed || decBAfter.Allowed {
		t.Fatalf("after revoking single DOCTOR grant, neither docA nor docB may fall back to ALL_DOCTORS (docA=%v docB=%v)", decAAfter.Allowed, decBAfter.Allowed)
	}

	// 3. 患者将 rec2 直接设为「仅限医院2 (HOSPITAL = 2)」
	if _, err := service.DefaultAccessPolicyService.SetRecordAccessPolicy(context.Background(), pat.ID, &rec2, service.SetRecordAccessPolicyInput{
		RecordID:     rec2.ID,
		PolicyType:   "HOSPITAL",
		AuthTargetID: 2,
		Days:         14,
	}); err != nil {
		t.Fatalf("SetRecordAccessPolicy HOSPITAL failed: %v", err)
	}
	decHosp2, _ := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
		UserID: docA.ID, Role: "doctor", PatientID: pat.ID, RecordID: rec2.ID, Action: "READ", Purpose: "DIAGNOSIS",
	})
	decHosp3, _ := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
		UserID: docB.ID, Role: "doctor", PatientID: pat.ID, RecordID: rec2.ID, Action: "READ", Purpose: "DIAGNOSIS",
	})
	if !decHosp2.Allowed {
		t.Fatalf("hospital 2 doctor docA must be ALLOWED on rec2, reason=%s", decHosp2.Reason)
	}
	if decHosp3.Allowed {
		t.Fatalf("【PAT-02 越权漏洞】hospital 3 doctor docB bypassed single HOSPITAL=2 restriction via global ALL_DOCTORS")
	}

	// 4. 患者显式将 rec2 切回单份 ALL_DOCTORS 后，应解除基线隐私锁并允许 docB
	if _, err := service.DefaultAccessPolicyService.SetRecordAccessPolicy(context.Background(), pat.ID, &rec2, service.SetRecordAccessPolicyInput{
		RecordID:   rec2.ID,
		PolicyType: "ALL_DOCTORS",
		Days:       14,
	}); err != nil {
		t.Fatalf("SetRecordAccessPolicy ALL_DOCTORS failed: %v", err)
	}
	decReopen, _ := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
		UserID: docB.ID, Role: "doctor", PatientID: pat.ID, RecordID: rec2.ID, Action: "READ", Purpose: "DIAGNOSIS",
	})
	if !decReopen.Allowed {
		t.Fatalf("after explicitly setting rec2 to ALL_DOCTORS, docB must be ALLOWED, reason=%s", decReopen.Reason)
	}
}

func TestPAT02_AdditiveApproveRequestDoesNotBlockGlobalHospitalGrant(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()

	pat := model.User{UserNo: fmt.Sprintf("PAT_ADD_%d", ts), Username: fmt.Sprintf("pat_add_%d", ts), RealName: "增量审批患者", Role: "patient", Status: "NORMAL"}
	docOwn := model.User{UserNo: fmt.Sprintf("DOC_AOWN_%d", ts), Username: fmt.Sprintf("doc_aown_%d", ts), RealName: "一院经治", Role: "doctor", HospitalID: 1, Status: "NORMAL"}
	docH2 := model.User{UserNo: fmt.Sprintf("DOC_AH2_%d", ts), Username: fmt.Sprintf("doc_ah2_%d", ts), RealName: "二院医生", Role: "doctor", HospitalID: 2, Status: "NORMAL"}
	docH3 := model.User{UserNo: fmt.Sprintf("DOC_AH3_%d", ts), Username: fmt.Sprintf("doc_ah3_%d", ts), RealName: "三院医生", Role: "doctor", HospitalID: 3, Status: "NORMAL"}
	for _, u := range []*model.User{&pat, &docOwn, &docH2, &docH3} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user failed: %v", err)
		}
	}
	rec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_ADD_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       docOwn.ID,
		HospitalID:     1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		Diagnosis:      "增量审批测试病历",
		Status:         "COMPLETED",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create rec failed: %v", err)
	}
	accessReq := model.AccessRequest{
		RequestNo: fmt.Sprintf("REQ_ADD_%d", ts),
		DoctorID:  docH3.ID,
		PatientID: pat.ID,
		RecordID:  rec.ID,
		ScopeType: "SINGLE",
		Purpose:   "外院会诊",
		Status:    "PENDING",
		ExpireAt:  time.Now().Add(24 * time.Hour),
		CreatedAt: time.Now(),
	}
	if err := repository.DB.Create(&accessReq).Error; err != nil {
		t.Fatalf("create accessReq failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.AccessRequest{})
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&docOwn)
		repository.DB.Unscoped().Delete(&docH2)
		repository.DB.Unscoped().Delete(&docH3)
	})

	// 患者全局授权给医院 2
	if _, err := service.DefaultAccessPolicyService.BatchSetAccessPolicy(context.Background(), pat.ID, service.BatchSetAccessPolicyInput{
		PolicyType:   "HOSPITAL",
		AuthTargetID: 2,
		Days:         30,
	}); err != nil {
		t.Fatalf("BatchSetAccessPolicy HOSPITAL=2 failed: %v", err)
	}

	// 患者审批同意三院医生 docH3 的临时单次调阅申请（增量授权，不得破坏既有医院 2 全局授权）
	patAuth := authHeader(t, &pat)
	reqApp := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/access/requests/%d/approve", accessReq.ID), strings.NewReader(`{"days":7}`))
	reqApp.Header.Set("Authorization", patAuth)
	reqApp.Header.Set("Content-Type", "application/json")
	wApp := httptest.NewRecorder()
	r.ServeHTTP(wApp, reqApp)
	if wApp.Code != http.StatusOK {
		t.Fatalf("ApproveRequest expected 200, got %d: %s", wApp.Code, wApp.Body.String())
	}

	decH3, _ := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
		UserID: docH3.ID, Role: "doctor", PatientID: pat.ID, RecordID: rec.ID, Action: "READ", Purpose: "DIAGNOSIS",
	})
	decH2, _ := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
		UserID: docH2.ID, Role: "doctor", PatientID: pat.ID, RecordID: rec.ID, Action: "READ", Purpose: "DIAGNOSIS",
	})
	if !decH3.Allowed {
		t.Fatalf("approved docH3 must be ALLOWED, reason=%s", decH3.Reason)
	}
	if !decH2.Allowed {
		t.Fatalf("global HOSPITAL=2 docH2 must remain ALLOWED after additive ApproveRequest, reason=%s", decH2.Reason)
	}
}

func TestBatchAccessPolicy_DefaultPreservesPrivateLocks_OptInUnlocks(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()

	pat := model.User{UserNo: fmt.Sprintf("PAT_P5_%d", ts), Username: fmt.Sprintf("pat_p5_%d", ts), RealName: "批量策略患者", Role: "patient", Status: "NORMAL"}
	docOwn := model.User{UserNo: fmt.Sprintf("DOC_P5O_%d", ts), Username: fmt.Sprintf("doc_p5o_%d", ts), RealName: "经治医生", Role: "doctor", HospitalID: 1, Status: "NORMAL"}
	docExt := model.User{UserNo: fmt.Sprintf("DOC_P5E_%d", ts), Username: fmt.Sprintf("doc_p5e_%d", ts), RealName: "外院医生", Role: "doctor", HospitalID: 2, Status: "NORMAL"}
	for _, u := range []*model.User{&pat, &docOwn, &docExt} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user failed: %v", err)
		}
	}
	recLocked := model.MedicalRecord{RecordNo: fmt.Sprintf("REC_P5L_%d", ts), PatientID: pat.ID, DoctorID: docOwn.ID, HospitalID: 1, Diagnosis: "隐私病历", Status: "COMPLETED", CreatedAt: time.Now()}
	recOpen := model.MedicalRecord{RecordNo: fmt.Sprintf("REC_P5O_%d", ts), PatientID: pat.ID, DoctorID: docOwn.ID, HospitalID: 1, Diagnosis: "普通病历", Status: "COMPLETED", CreatedAt: time.Now()}
	if err := repository.DB.Create(&recLocked).Error; err != nil {
		t.Fatalf("create recLocked failed: %v", err)
	}
	if err := repository.DB.Create(&recOpen).Error; err != nil {
		t.Fatalf("create recOpen failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Unscoped().Delete(&recLocked)
		repository.DB.Unscoped().Delete(&recOpen)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&docOwn)
		repository.DB.Unscoped().Delete(&docExt)
	})

	// Lock recLocked as PRIVATE
	if _, err := service.DefaultAccessPolicyService.SetRecordAccessPolicy(context.Background(), pat.ID, &recLocked, service.SetRecordAccessPolicyInput{
		RecordID: recLocked.ID, PolicyType: "PRIVATE", Days: 30,
	}); err != nil {
		t.Fatalf("lock recLocked failed: %v", err)
	}

	patAuth := authHeader(t, &pat)
	// 1. Default batch open (unlock_private_records=false) preserves PRIVATE lock
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/medical-records/batch-access-policy", strings.NewReader(`{"policy_type":"ALL_DOCTORS","days":30}`))
	req1.Header.Set("Authorization", patAuth)
	req1.Header.Set("Content-Type", "application/json")
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req1)
	if w1.Code != http.StatusOK {
		t.Fatalf("batch open default expected 200, got %d: %s", w1.Code, w1.Body.String())
	}
	var resp1 struct {
		Data struct {
			AffectedCount        int `json:"affected_count"`
			SkippedPrivateCount  int `json:"skipped_private_count"`
			UnlockedPrivateCount int `json:"unlocked_private_count"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w1.Body.Bytes(), &resp1)
	if resp1.Data.SkippedPrivateCount != 1 || resp1.Data.UnlockedPrivateCount != 0 || resp1.Data.AffectedCount != 1 {
		t.Fatalf("unexpected default batch open counts: %+v", resp1.Data)
	}
	if dec, _ := service.DefaultAccessEngine.Evaluate(service.AccessRequest{UserID: docExt.ID, Role: "doctor", PatientID: pat.ID, RecordID: recLocked.ID, Action: "READ"}); dec.Allowed {
		t.Fatalf("locked record must stay denied when unlock_private_records=false")
	}

	// 2. TestGetRecordByID_PatientIncludesSharingPolicyFields
	reqDet := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-records/%d", recOpen.ID), nil)
	reqDet.Header.Set("Authorization", patAuth)
	wDet := httptest.NewRecorder()
	r.ServeHTTP(wDet, reqDet)
	if wDet.Code != http.StatusOK {
		t.Fatalf("patient GetByID expected 200, got %d: %s", wDet.Code, wDet.Body.String())
	}
	var detResp struct {
		Data struct {
			SharingScope   string `json:"sharing_scope"`
			SharingSummary string `json:"sharing_summary"`
			ActiveAuthID   uint64 `json:"active_auth_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wDet.Body.Bytes(), &detResp)
	if detResp.Data.SharingScope != "ALL_DOCTORS" || detResp.Data.ActiveAuthID == 0 || detResp.Data.SharingSummary == "" {
		t.Fatalf("PAT-05 expected patient GetByID to enrich sharing fields, got %+v", detResp.Data)
	}

	// 3. Opt-in batch open (unlock_private_records=true) revokes single PRIVATE locks and unlocks recLocked
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/medical-records/batch-access-policy", strings.NewReader(`{"policy_type":"ALL_DOCTORS","days":30,"unlock_private_records":true}`))
	req2.Header.Set("Authorization", patAuth)
	req2.Header.Set("Content-Type", "application/json")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("batch open opt-in expected 200, got %d: %s", w2.Code, w2.Body.String())
	}
	var resp2 struct {
		Data struct {
			AffectedCount        int `json:"affected_count"`
			SkippedPrivateCount  int `json:"skipped_private_count"`
			UnlockedPrivateCount int `json:"unlocked_private_count"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w2.Body.Bytes(), &resp2)
	if resp2.Data.UnlockedPrivateCount != 1 || resp2.Data.SkippedPrivateCount != 0 || resp2.Data.AffectedCount != 2 {
		t.Fatalf("unexpected opt-in batch open counts: %+v", resp2.Data)
	}
	if dec, _ := service.DefaultAccessEngine.Evaluate(service.AccessRequest{UserID: docExt.ID, Role: "doctor", PatientID: pat.ID, RecordID: recLocked.ID, Action: "READ"}); !dec.Allowed {
		t.Fatalf("locked record should be allowed after unlock_private_records=true, reason=%s", dec.Reason)
	}
}
