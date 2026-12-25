package controller_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/sse"
	"medtrust-backend/repository"
)

func TestWave3_RetryRevokeGuardsAndConcurrency(t *testing.T) {
	initControllerAuthTestDB(t)
	origBC := blockchain.DefaultService
	mockBC := &countedBlockchainService{BlockchainService: origBC}
	blockchain.DefaultService = mockBC
	defer func() { blockchain.DefaultService = origBC }()

	ts := time.Now().UnixNano()
	pat := model.User{UserNo: fmt.Sprintf("P_W3RR_%d", ts), Username: fmt.Sprintf("p_w3rr_%d", ts), RealName: "重试患者", Role: "patient", Status: "NORMAL"}
	repository.DB.Create(&pat)
	defer repository.DB.Unscoped().Delete(&pat)

	r, _ := setupTestRouter(pat.ID, "patient")

	priv := model.Authorization{
		AuthNo: fmt.Sprintf("AUTHPRIV_W3RR_%d", ts), PatientID: pat.ID,
		AuthTargetType: "PRIVATE", ScopeType: "SINGLE", RecordID: 1,
		StartTime: time.Now().Add(-time.Hour), EndTime: time.Now().Add(24 * time.Hour),
		Status: "REVOKE_FAILED", CreatedAt: time.Now(),
	}
	activeAuth := model.Authorization{
		AuthNo: fmt.Sprintf("AUTHACT_W3RR_%d", ts), PatientID: pat.ID,
		AuthTargetType: "DOCTOR", AuthTargetID: 1, ScopeType: "ALL",
		StartTime: time.Now().Add(-time.Hour), EndTime: time.Now().Add(24 * time.Hour),
		Status: "ACTIVE", CreatedAt: time.Now(),
	}
	expiredAuth := model.Authorization{
		AuthNo: fmt.Sprintf("AUTHEXP_W3RR_%d", ts), PatientID: pat.ID,
		AuthTargetType: "DOCTOR", AuthTargetID: 1, ScopeType: "ALL",
		StartTime: time.Now().Add(-48 * time.Hour), EndTime: time.Now().Add(-24 * time.Hour),
		Status: "EXPIRED", CreatedAt: time.Now().Add(-48 * time.Hour),
	}
	failedAuth := model.Authorization{
		AuthNo: fmt.Sprintf("AUTHFAIL_W3RR_%d", ts), PatientID: pat.ID,
		AuthTargetType: "DOCTOR", AuthTargetID: 1, ScopeType: "ALL",
		StartTime: time.Now().Add(-time.Hour), EndTime: time.Now().Add(24 * time.Hour),
		Status: "REVOKE_FAILED", CreatedAt: time.Now(),
	}
	for _, a := range []*model.Authorization{&priv, &activeAuth, &expiredAuth, &failedAuth} {
		repository.DB.Create(a)
		defer repository.DB.Unscoped().Delete(a)
	}

	for _, tc := range []struct {
		name string
		id   uint64
	}{
		{"PRIVATE", priv.ID},
		{"ACTIVE", activeAuth.ID},
		{"EXPIRED", expiredAuth.ID},
	} {
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/authorizations/%d/retry-revoke", tc.id), nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s 预期 400，实际 %d body=%s", tc.name, w.Code, w.Body.String())
		}
	}

	// 并发重试 REVOKE_FAILED 仅允许 1 次提交 Fabric REVOKE_AUTH
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/authorizations/%d/retry-revoke", failedAuth.ID), nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
		}()
	}
	wg.Wait()
	if got := atomic.LoadInt32(&mockBC.revokeAuthCount); got != 1 {
		t.Fatalf("预期并发重试仅提交 1 次 REVOKE_AUTH，实际=%d", got)
	}
}

func TestWave3_CreateAuthPrivateAndListAuthMaskingAndTechBlock(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()

	pat := model.User{UserNo: fmt.Sprintf("P_W3CA_%d", ts), Username: fmt.Sprintf("p_w3ca_%d", ts), RealName: "授权测试患者", Role: "patient", Status: "NORMAL"}
	docH2 := model.User{UserNo: fmt.Sprintf("D_W3H2_%d", ts), Username: fmt.Sprintf("d_w3h2_%d", ts), RealName: "二院医生", Role: "doctor", HospitalID: 2, Status: "NORMAL"}
	techDoc := model.User{UserNo: fmt.Sprintf("TECH_W3CA_%d", ts), Username: fmt.Sprintf("tech_w3ca_%d", ts), RealName: "技师伪装医生", Role: "doctor", HospitalID: 1, Status: "NORMAL"}
	for _, u := range []*model.User{&pat, &docH2, &techDoc} {
		repository.DB.Create(u)
	}
	rec := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W3CA_%d", ts), PatientID: pat.ID, DoctorID: 1, HospitalID: 1,
		DepartmentName: "心内科", Diagnosis: fmt.Sprintf("PAT02医院专属诊断_%d", ts), Status: "COMPLETED", CreatedAt: time.Now(),
	}
	repository.DB.Create(&rec)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&docH2)
		repository.DB.Unscoped().Delete(&techDoc)
	})

	patAuth := authHeader(t, &pat)
	// 1. ALL + PRIVATE 必须返回 400
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/authorizations", bytes.NewBufferString(`{"auth_target_type":"PRIVATE","scope_type":"ALL","days":7}`))
	reqBad.Header.Set("Content-Type", "application/json")
	reqBad.Header.Set("Authorization", patAuth)
	wBad := httptest.NewRecorder()
	r.ServeHTTP(wBad, reqBad)
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("ALL + PRIVATE 预期 400，实际 %d body=%s", wBad.Code, wBad.Body.String())
	}

	// 2. SINGLE + PRIVATE 委托 SetRecordAccessPolicy 生成长期隐私锁
	reqPriv := httptest.NewRequest(http.MethodPost, "/api/v1/authorizations", bytes.NewBufferString(fmt.Sprintf(`{"auth_target_type":"PRIVATE","scope_type":"SINGLE","record_id":%d,"days":7}`, rec.ID)))
	reqPriv.Header.Set("Content-Type", "application/json")
	reqPriv.Header.Set("Authorization", patAuth)
	wPriv := httptest.NewRecorder()
	r.ServeHTTP(wPriv, reqPriv)
	if wPriv.Code != http.StatusOK {
		t.Fatalf("SINGLE + PRIVATE 预期 200，实际 %d body=%s", wPriv.Code, wPriv.Body.String())
	}

	// 3. 在 PRIVATE 锁之后创建已生效的 SINGLE HOSPITAL=2 授权，医生视角列表不得误脱敏诊断明文
	newerHospAuth := model.Authorization{
		AuthNo: fmt.Sprintf("AUTH_W3HOSP_%d", ts), PatientID: pat.ID,
		AuthTargetType: "HOSPITAL", AuthTargetID: 2, ScopeType: "SINGLE", RecordID: rec.ID,
		StartTime: time.Now().Add(-time.Second), EndTime: time.Now().Add(24 * time.Hour),
		Status: "ACTIVE", CreatedAt: time.Now().Add(2 * time.Second),
	}
	repository.DB.Create(&newerHospAuth)
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/authorizations", nil)
	reqList.Header.Set("Authorization", authHeader(t, &docH2))
	wList := httptest.NewRecorder()
	r.ServeHTTP(wList, reqList)
	if wList.Code != http.StatusOK {
		t.Fatalf("doctor ListAuthorizations expected 200, got %d body=%s", wList.Code, wList.Body.String())
	}
	if !strings.Contains(wList.Body.String(), rec.Diagnosis) {
		t.Fatalf("晚于 PRIVATE 锁的 SINGLE HOSPITAL 授权不应被误脱敏: body=%s", wList.Body.String())
	}

	// 4. tech_* 账号（即使 role=doctor）调用 ListAuthorizations 必须被 403 拒绝
	reqTech := httptest.NewRequest(http.MethodGet, "/api/v1/authorizations", nil)
	reqTech.Header.Set("Authorization", authHeader(t, &techDoc))
	wTech := httptest.NewRecorder()
	r.ServeHTTP(wTech, reqTech)
	if wTech.Code != http.StatusForbidden {
		t.Fatalf("tech_* 调用 ListAuthorizations 预期 403，实际 %d body=%s", wTech.Code, wTech.Body.String())
	}
}

func TestWave3_Decision2_EmergencyProfileRelationTechAndSSE(t *testing.T) {
	r, _, docLi, _, _ := initCharEnv(t)
	ts := time.Now().UnixNano()

	pat := model.User{UserNo: fmt.Sprintf("P_W3EP_%d", ts), Username: fmt.Sprintf("p_w3ep_%d", ts), RealName: "急救档案患者", Role: "patient", Status: "NORMAL"}
	docUnrelated := model.User{UserNo: fmt.Sprintf("D_W3UN_%d", ts), Username: fmt.Sprintf("d_w3un_%d", ts), RealName: "无关系外院医生", Role: "doctor", HospitalID: 2, Status: "NORMAL"}
	techDoctorRole := model.User{UserNo: fmt.Sprintf("TECH_W3EP_%d", ts), Username: fmt.Sprintf("tech_w3ep_%d", ts), RealName: "医技账号", Role: "doctor", HospitalID: docLi.HospitalID, Status: "NORMAL"}
	for _, u := range []*model.User{&pat, &docUnrelated, &techDoctorRole} {
		repository.DB.Create(u)
	}
	rec := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W3EP_%d", ts), PatientID: pat.ID, DoctorID: docLi.ID,
		HospitalID: docLi.HospitalID, DepartmentID: docLi.DepartmentID, DepartmentName: "心血管内科",
		Diagnosis: "急救档案测试", Status: "COMPLETED", CreatedAt: time.Now(),
	}
	repository.DB.Create(&rec)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.PatientEmergencyProfile{})
		repository.DB.Unscoped().Where("target_id = ?", pat.UserNo).Delete(&model.AuditLog{})
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&docUnrelated)
		repository.DB.Unscoped().Delete(&techDoctorRole)
	})

	payload := `{"blood_type":"A型 Rh+","allergies":"头孢类","chronic_diseases":"高血压"}`
	// 1. 无医患关系外院医生 -> 403
	reqUnrel := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/patients/%d/emergency-profile", pat.ID), bytes.NewBufferString(payload))
	reqUnrel.Header.Set("Content-Type", "application/json")
	reqUnrel.Header.Set("Authorization", authHeader(t, &docUnrelated))
	wUnrel := httptest.NewRecorder()
	r.ServeHTTP(wUnrel, reqUnrel)
	if wUnrel.Code != http.StatusForbidden {
		t.Fatalf("无医患关系医生修改急救档案预期 403，实际 %d body=%s", wUnrel.Code, wUnrel.Body.String())
	}

	// 2. tech_* 账号（即使 DB role=doctor） -> 403
	reqTech := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/patients/%d/emergency-profile", pat.ID), bytes.NewBufferString(payload))
	reqTech.Header.Set("Content-Type", "application/json")
	reqTech.Header.Set("Authorization", authHeader(t, &techDoctorRole))
	wTech := httptest.NewRecorder()
	r.ServeHTTP(wTech, reqTech)
	if wTech.Code != http.StatusForbidden {
		t.Fatalf("tech_* 账号修改急救档案预期 403，实际 %d body=%s", wTech.Code, wTech.Body.String())
	}

	// 3. 合法接诊医生 docLi -> 200 且向患者推送 emergency_profile_updated SSE
	ch := sse.Default.Subscribe(pat.ID)
	defer sse.Default.Unsubscribe(pat.ID, ch)
	reqOk := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/patients/%d/emergency-profile", pat.ID), bytes.NewBufferString(payload))
	reqOk.Header.Set("Content-Type", "application/json")
	reqOk.Header.Set("Authorization", authHeader(t, docLi))
	wOk := httptest.NewRecorder()
	r.ServeHTTP(wOk, reqOk)
	if wOk.Code != http.StatusOK {
		t.Fatalf("有医患关系医生修改急救档案预期 200，实际 %d body=%s", wOk.Code, wOk.Body.String())
	}
	select {
	case evt := <-ch:
		if evt.Type != "emergency_profile_updated" {
			t.Fatalf("预期 SSE 事件 emergency_profile_updated，实际 %s", evt.Type)
		}
	case <-time.After(1 * time.Second):
		t.Fatalf("医生保存急救档案后未推送 emergency_profile_updated SSE 通知")
	}
}

func TestWave3_SupervisorBurstWindowUnfilteredAndBreakGlassAlreadyAccessible(t *testing.T) {
	r, _, docLi, _, supZhao := initCharEnv(t)
	ts := time.Now().UnixNano()
	now := time.Now()

	pat := model.User{UserNo: fmt.Sprintf("P_W3SB_%d", ts), Username: fmt.Sprintf("p_w3sb_%d", ts), RealName: "突发测试患者", Role: "patient", Status: "NORMAL"}
	docBurst := model.User{UserNo: fmt.Sprintf("D_W3SB_%d", ts), Username: fmt.Sprintf("d_w3sb_%d", ts), RealName: "高频破窗医生", Role: "doctor", HospitalID: 2, Status: "NORMAL"}
	repository.DB.Create(&pat)
	repository.DB.Create(&docBurst)
	rec := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W3SB_%d", ts), PatientID: pat.ID, DoctorID: docLi.ID, HospitalID: docLi.HospitalID,
		DepartmentID: docLi.DepartmentID, DepartmentName: "心血管内科", Diagnosis: "突发窗口测试", Status: "COMPLETED", CreatedAt: now,
	}
	repository.DB.Create(&rec)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("doctor_id = ?", docBurst.ID).Delete(&model.EmergencyAccessEvent{})
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&docBurst)
	})

	// 1. 同一医生 1h 内产生 9 次破窗：8 次已结案 CLOSED_APPROVED，1 次待审 PENDING_AUDIT
	for i := 0; i < 8; i++ {
		repository.DB.Create(&model.EmergencyAccessEvent{
			EventNo: fmt.Sprintf("EA_W3B_%d_%d", ts, i), DoctorID: docBurst.ID, PatientID: pat.ID, RecordID: rec.ID,
			SourceHospitalID: 2, TargetHospitalID: docLi.HospitalID, EmergencyReason: "SHOCK",
			Description: "患者突发休克意识丧失需立即实施抢救措施", AuditStatus: "CLOSED_APPROVED", PatientFeedback: "CONFIRMED",
			CreatedAt: now.Add(-time.Duration(10+i) * time.Minute), UpdatedAt: now,
		})
	}
	pendingEv := model.EmergencyAccessEvent{
		EventNo: fmt.Sprintf("EA_W3BP_%d", ts), DoctorID: docBurst.ID, PatientID: pat.ID, RecordID: rec.ID,
		SourceHospitalID: 2, TargetHospitalID: docLi.HospitalID, EmergencyReason: "SHOCK",
		Description: "患者突发休克意识丧失需立即实施抢救措施", AuditStatus: "PENDING_AUDIT", PatientFeedback: "PENDING",
		CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now,
	}
	repository.DB.Create(&pendingEv)

	reqSup := httptest.NewRequest(http.MethodGet, "/api/v1/supervisor/emergency-events?status=PENDING_AUDIT", nil)
	reqSup.Header.Set("Authorization", authHeader(t, supZhao))
	wSup := httptest.NewRecorder()
	r.ServeHTTP(wSup, reqSup)
	if wSup.Code != http.StatusOK {
		t.Fatalf("ListEmergencyEvents expected 200, got %d body=%s", wSup.Code, wSup.Body.String())
	}
	var supResp struct {
		Data []model.EmergencyAccessEvent `json:"data"`
	}
	if err := json.Unmarshal(wSup.Body.Bytes(), &supResp); err != nil {
		t.Fatalf("parse response failed: %v", err)
	}
	foundPending := false
	for _, ev := range supResp.Data {
		if ev.EventNo == pendingEv.EventNo {
			foundPending = true
			if ev.RulePreScreen != "RULE_WARN_SUSPICIOUS" || !strings.Contains(ev.RulePreScreenDesc, "9 次") {
				t.Fatalf("筛选 ?status=PENDING_AUDIT 后突发计数必须覆盖全量窗口并告警 >8 次，实际 code=%s desc=%s", ev.RulePreScreen, ev.RulePreScreenDesc)
			}
		}
	}
	if !foundPending {
		t.Fatalf("未在 PENDING_AUDIT 列表中找到 %s", pendingEv.EventNo)
	}

	// 2. BreakGlass 对医生本人已合法可访问的病历必须返回 409 Conflict
	bgBody := fmt.Sprintf(`{"record_id":%d,"emergency_reason":"SHOCK","description":"患者突发休克意识丧失需立即调阅历史病历","doctor_confirmed":true}`, rec.ID)
	reqBG := httptest.NewRequest(http.MethodPost, "/api/v1/access/break-glass", strings.NewReader(bgBody))
	reqBG.Header.Set("Content-Type", "application/json")
	reqBG.Header.Set("Authorization", authHeader(t, docLi))
	wBG := httptest.NewRecorder()
	r.ServeHTTP(wBG, reqBG)
	if wBG.Code != http.StatusConflict {
		t.Fatalf("已合法可访问病历发起 BreakGlass 预期 409，实际 %d body=%s", wBG.Code, wBG.Body.String())
	}
}
