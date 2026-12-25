package controller_test

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"medtrust-backend/middleware"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
)

type queryCountedBlockchainService struct {
	blockchain.BlockchainService
	queryAssetCount int32
}

func (q *queryCountedBlockchainService) QueryAsset(key string) (map[string]interface{}, bool) {
	atomic.AddInt32(&q.queryAssetCount, 1)
	return q.BlockchainService.QueryAsset(key)
}

func TestWave4_UpdateUserHospitalTransferInvalidatesOldJWT(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()

	hosp1 := model.Hospital{HospitalNo: fmt.Sprintf("H_W4T1_%d", ts), Name: "调院前医院", Level: "三甲", Status: 1}
	hosp2 := model.Hospital{HospitalNo: fmt.Sprintf("H_W4T2_%d", ts), Name: "调院后医院", Level: "三甲", Status: 1}
	repository.DB.Create(&hosp1)
	repository.DB.Create(&hosp2)
	adm := model.User{UserNo: fmt.Sprintf("ADM_W4T_%d", ts), Username: fmt.Sprintf("adm_w4t_%d", ts), RealName: "W4管理员", Role: "admin", Status: "NORMAL"}
	doc := model.User{UserNo: fmt.Sprintf("DOC_W4T_%d", ts), Username: fmt.Sprintf("doc_w4t_%d", ts), RealName: "W4调院医生", Role: "doctor", HospitalID: hosp1.ID, Status: "NORMAL"}
	repository.DB.Create(&adm)
	repository.DB.Create(&doc)
	t.Cleanup(func() {
		repository.InvalidateUserStatus(doc.ID)
		repository.InvalidatePasswordChangedAtNs(doc.ID)
		repository.DB.Unscoped().Delete(&doc)
		repository.DB.Unscoped().Delete(&adm)
		repository.DB.Unscoped().Delete(&hosp1)
		repository.DB.Unscoped().Delete(&hosp2)
	})

	oldDocTok, err := middleware.GenerateToken(&doc)
	if err != nil {
		t.Fatalf("GenerateToken doc failed: %v", err)
	}
	admAuth := authHeader(t, &adm)

	body := fmt.Sprintf(`{"real_name":"W4调院医生","hospital_id":%d}`, hosp2.ID)
	req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/system/users/%d", doc.ID), bytes.NewBufferString(body))
	req.Header.Set("Authorization", admAuth)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("UpdateUser hospital transfer expected 200, got %d body=%s", w.Code, w.Body.String())
	}

	// 旧 JWT 访问受保护接口必须立即被 401 吊销
	reqProf := httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile", nil)
	reqProf.Header.Set("Authorization", "Bearer "+oldDocTok)
	wProf := httptest.NewRecorder()
	r.ServeHTTP(wProf, reqProf)
	if wProf.Code != http.StatusUnauthorized {
		t.Fatalf("expected old JWT rejected with 401 after hospital transfer, got %d body=%s", wProf.Code, wProf.Body.String())
	}
}

func TestWave4_GetByIDBlocksUnauthorizedBeforeFabricOrIPFS(t *testing.T) {
	r := initHighVulnTestEnv(t)
	origBC := blockchain.DefaultService
	qbc := &queryCountedBlockchainService{BlockchainService: origBC}
	blockchain.DefaultService = qbc
	defer func() { blockchain.DefaultService = origBC }()

	ts := time.Now().UnixNano()
	hospA := model.Hospital{HospitalNo: fmt.Sprintf("H_W4GA_%d", ts), Name: "W4A院", Level: "三甲", Status: 1}
	hospB := model.Hospital{HospitalNo: fmt.Sprintf("H_W4GB_%d", ts), Name: "W4B院", Level: "三甲", Status: 1}
	repository.DB.Create(&hospA)
	repository.DB.Create(&hospB)
	patOwner := model.User{UserNo: fmt.Sprintf("P_W4GO_%d", ts), Username: fmt.Sprintf("p_w4go_%d", ts), RealName: "病历归属患者", Role: "patient", Status: "NORMAL"}
	patOther := model.User{UserNo: fmt.Sprintf("P_W4GX_%d", ts), Username: fmt.Sprintf("p_w4gx_%d", ts), RealName: "其他患者", Role: "patient", Status: "NORMAL"}
	docOwner := model.User{UserNo: fmt.Sprintf("D_W4GO_%d", ts), Username: fmt.Sprintf("d_w4go_%d", ts), RealName: "归属医生", Role: "doctor", HospitalID: hospA.ID, Status: "NORMAL"}
	docOther := model.User{UserNo: fmt.Sprintf("D_W4GX_%d", ts), Username: fmt.Sprintf("d_w4gx_%d", ts), RealName: "未授权医生", Role: "doctor", HospitalID: hospB.ID, Status: "NORMAL"}
	techDoc := model.User{UserNo: fmt.Sprintf("TECH_W4G_%d", ts), Username: fmt.Sprintf("tech_w4g_%d", ts), RealName: "技师账号", Role: "doctor", HospitalID: hospA.ID, Status: "NORMAL"}
	adm := model.User{UserNo: fmt.Sprintf("ADM_W4G_%d", ts), Username: fmt.Sprintf("adm_w4g_%d", ts), RealName: "管理员", Role: "admin", Status: "NORMAL"}
	for _, u := range []*model.User{&patOwner, &patOther, &docOwner, &docOther, &techDoc, &adm} {
		repository.DB.Create(u)
	}
	rec := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W4G_%d", ts), PatientID: patOwner.ID, DoctorID: docOwner.ID, HospitalID: hospA.ID,
		DepartmentName: "心内科", Diagnosis: "机密诊断", Status: "COMPLETED", FabricTxID: fmt.Sprintf("tx_w4g_%d", ts),
		CreatedAt: time.Now(),
	}
	repository.DB.Create(&rec)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&rec)
		for _, u := range []*model.User{&patOwner, &patOther, &docOwner, &docOther, &techDoc, &adm} {
			repository.DB.Unscoped().Delete(u)
		}
		repository.DB.Unscoped().Delete(&hospA)
		repository.DB.Unscoped().Delete(&hospB)
	})

	for _, tc := range []struct {
		name string
		user *model.User
	}{
		{"admin", &adm},
		{"tech_account", &techDoc},
		{"other_patient", &patOther},
		{"unauthorized_cross_doctor", &docOther},
	} {
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-records/%d", rec.ID), nil)
		req.Header.Set("Authorization", authHeader(t, tc.user))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s expected 403, got %d body=%s", tc.name, w.Code, w.Body.String())
		}
	}
	if got := atomic.LoadInt32(&qbc.queryAssetCount); got != 0 {
		t.Fatalf("expected 0 Fabric QueryAsset calls for unauthorized callers, got %d", got)
	}
}

func TestWave4_CompleteExamOrderAndInfectionRiskGuards(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()

	hospActive := model.Hospital{HospitalNo: fmt.Sprintf("H_W4EA_%d", ts), Name: "W4有效院", Level: "三甲", Status: 1}
	hospDisabled := model.Hospital{HospitalNo: fmt.Sprintf("H_W4ED_%d", ts), Name: "W4停用院", Level: "三甲", Status: 0}
	hospOther := model.Hospital{HospitalNo: fmt.Sprintf("H_W4EO_%d", ts), Name: "W4他院", Level: "三甲", Status: 1}
	repository.DB.Create(&hospActive)
	repository.DB.Create(&hospDisabled)
	repository.DB.Model(&hospDisabled).Update("status", 0)
	repository.DB.Create(&hospOther)

	pat := model.User{UserNo: fmt.Sprintf("P_W4EX_%d", ts), Username: fmt.Sprintf("p_w4ex_%d", ts), RealName: "W4检查患者", Role: "patient", Status: "NORMAL"}
	doc := model.User{UserNo: fmt.Sprintf("D_W4EX_%d", ts), Username: fmt.Sprintf("d_w4ex_%d", ts), RealName: "W4开单医生", Role: "doctor", HospitalID: hospActive.ID, Status: "NORMAL"}
	docDisabledHosp := model.User{UserNo: fmt.Sprintf("D_W4DH_%d", ts), Username: fmt.Sprintf("d_w4dh_%d", ts), RealName: "停用院医生", Role: "doctor", HospitalID: hospDisabled.ID, Status: "NORMAL"}
	techA := model.User{UserNo: fmt.Sprintf("TECH_W4XA_%d", ts), Username: fmt.Sprintf("tech_w4xa_%d", ts), RealName: "技师A", Role: "technician", HospitalID: hospActive.ID, Status: "NORMAL"}
	techB := model.User{UserNo: fmt.Sprintf("TECH_W4XB_%d", ts), Username: fmt.Sprintf("tech_w4xb_%d", ts), RealName: "技师B", Role: "technician", HospitalID: hospActive.ID, Status: "NORMAL"}
	techSpoofDoc := model.User{UserNo: fmt.Sprintf("TECH_W4XD_%d", ts), Username: fmt.Sprintf("tech_w4xd_%d", ts), RealName: "技师伪装医生", Role: "doctor", HospitalID: hospActive.ID, Status: "NORMAL"}
	for _, u := range []*model.User{&pat, &doc, &docDisabledHosp, &techA, &techB, &techSpoofDoc} {
		repository.DB.Create(u)
	}

	// 签发携带旧 hospActive 的 JWT，随后将 techB 调院至 hospOther（验证实时 DB 校验而非 JWT）
	techBStaleClaims := techB
	techBStaleTok, err := middleware.GenerateToken(&techBStaleClaims)
	if err != nil {
		t.Fatalf("GenerateToken techB failed: %v", err)
	}

	rec := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W4EX_%d", ts), PatientID: pat.ID, DoctorID: doc.ID, HospitalID: hospActive.ID,
		DepartmentName: "心内科", Diagnosis: "检查单门禁", Status: "WAITING_EXAM", CreatedAt: time.Now(),
	}
	repository.DB.Create(&rec)
	order := model.MedicalExamOrder{
		OrderNo: fmt.Sprintf("ORD_W4EX_%d", ts), RecordID: rec.ID, PatientID: pat.ID, DoctorID: doc.ID,
		HospitalID: hospActive.ID, ExamItem: "血常规", Status: "PROCESSING", TechnicianID: techA.ID, TechnicianName: techA.RealName,
		CreatedAt: time.Now(),
	}
	repository.DB.Create(&order)

	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&order)
		repository.DB.Unscoped().Delete(&rec)
		for _, u := range []*model.User{&pat, &doc, &docDisabledHosp, &techA, &techB, &techSpoofDoc} {
			repository.DB.Unscoped().Delete(u)
		}
		repository.DB.Unscoped().Delete(&hospActive)
		repository.DB.Unscoped().Delete(&hospDisabled)
		repository.DB.Unscoped().Delete(&hospOther)
	})

	makeForm := func(fields map[string]string) (*bytes.Buffer, string) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for k, v := range fields {
			_ = mw.WriteField(k, v)
		}
		_ = mw.Close()
		return &buf, mw.FormDataContentType()
	}

	// 1. 同院技师 B 抢单回传技师 A 的 PROCESSING 单 -> 409
	b1, ct1 := makeForm(map[string]string{"exam_result": "越权结果", "exam_conclusion": "越权", "technician_name": "伪造姓名"})
	req1 := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/exam-orders/%d/complete", order.ID), b1)
	req1.Header.Set("Authorization", authHeader(t, &techB))
	req1.Header.Set("Content-Type", ct1)
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req1)
	if w1.Code != http.StatusConflict {
		t.Fatalf("expected 409 on hijacking PROCESSING exam order, got %d body=%s", w1.Code, w1.Body.String())
	}

	// 2. techB 已调往他院，携带旧院 JWT 企图跨院提交 -> 403
	repository.DB.Model(&techB).Update("hospital_id", hospOther.ID)
	b2, ct2 := makeForm(map[string]string{"exam_result": "跨院陈旧JWT", "exam_conclusion": "拒绝"})
	req2 := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/exam-orders/%d/complete", order.ID), b2)
	req2.Header.Set("Authorization", "Bearer "+techBStaleTok)
	req2.Header.Set("Content-Type", ct2)
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-hospital stale JWT, got %d body=%s", w2.Code, w2.Body.String())
	}

	// 3. 技师 A 正常提交并传入伪造 technician_name -> DB 保存真实 RealName
	b3, ct3 := makeForm(map[string]string{"exam_result": "正常", "exam_conclusion": "未见异常", "technician_name": "伪造的假名"})
	req3 := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/exam-orders/%d/complete", order.ID), b3)
	req3.Header.Set("Authorization", authHeader(t, &techA))
	req3.Header.Set("Content-Type", ct3)
	w3 := httptest.NewRecorder()
	r.ServeHTTP(w3, req3)
	if w3.Code != http.StatusOK {
		t.Fatalf("expected 200 for techA completing own order, got %d body=%s", w3.Code, w3.Body.String())
	}
	var updatedOrder model.MedicalExamOrder
	repository.DB.First(&updatedOrder, order.ID)
	if updatedOrder.TechnicianName != techA.RealName || strings.Contains(updatedOrder.TechnicianName, "伪造") {
		t.Fatalf("expected canonical techA.RealName=%q, got %q", techA.RealName, updatedOrder.TechnicianName)
	}

	// 4. GetPatientInfectionRisks 拦截 tech_* 账号与停用机构医生 (403)
	for _, tc := range []struct {
		name string
		user *model.User
	}{
		{"tech_account", &techSpoofDoc},
		{"disabled_hospital_doctor", &docDisabledHosp},
	} {
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/patients/%d/infection-risks", pat.ID), nil)
		req.Header.Set("Authorization", authHeader(t, tc.user))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("GetPatientInfectionRisks %s expected 403, got %d body=%s", tc.name, w.Code, w.Body.String())
		}
	}
}
