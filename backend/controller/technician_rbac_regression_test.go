package controller_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func TestTechnicianRBAC_BlockedFromAllClinicalReadWriteAndVerifyRoutes(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()

	// 故意不使用 tech_ 前缀，验证五角色 RBAC 严格基于 role == "technician" 而非用户名约定
	techUser := model.User{
		UserNo:       fmt.Sprintf("TECH_RBAC_%d", ts),
		Username:     fmt.Sprintf("lab_operator_%d", ts),
		RealName:     "检验科操作员",
		Role:         "technician",
		HospitalID:   1,
		DepartmentID: 3,
		Status:       "NORMAL",
	}
	if err := repository.DB.Create(&techUser).Error; err != nil {
		t.Fatalf("create technician user failed: %v", err)
	}
	patient := model.User{
		UserNo:   fmt.Sprintf("PAT_TRBAC_%d", ts),
		Username: fmt.Sprintf("pat_trbac_%d", ts),
		RealName: "测试患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	if err := repository.DB.Create(&patient).Error; err != nil {
		t.Fatalf("create patient failed: %v", err)
	}
	rec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_TRBAC_%d", ts),
		PatientID:      patient.ID,
		DoctorID:       1,
		HospitalID:     1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		Diagnosis:      "临床保密诊断",
		Status:         "COMPLETED",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create record failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&patient)
		repository.DB.Unscoped().Delete(&techUser)
	})

	techAuth := authHeader(t, &techUser)

	blockedCases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"临床病历列表", http.MethodGet, "/api/v1/medical-records", ""},
		{"临床病历详情", http.MethodGet, fmt.Sprintf("/api/v1/medical-records/%d", rec.ID), ""},
		{"临床病历导出", http.MethodGet, fmt.Sprintf("/api/v1/medical-records/%d/download", rec.ID), ""},
		{"患者目录检索", http.MethodGet, "/api/v1/patients", ""},
		{"患者传染风险", http.MethodGet, fmt.Sprintf("/api/v1/patients/%d/infection-risks", patient.ID), ""},
		{"病历传染风险", http.MethodGet, fmt.Sprintf("/api/v1/medical-records/%d/infection-risks", rec.ID), ""},
		{"文本感染评估", http.MethodPost, "/api/v1/infection-risks/evaluate-text", `{"text":"发热"}`},
		{"AI诊断辅助", http.MethodPost, "/api/v1/ai/diagnostic-assist", fmt.Sprintf(`{"patient_id":%d}`, patient.ID)},
		{"初诊开单", http.MethodPost, "/api/v1/encounters/initial", fmt.Sprintf(`{"patient_id":%d}`, patient.ID)},
		{"终诊归档", http.MethodPost, fmt.Sprintf("/api/v1/encounters/%d/complete", rec.ID), `{}`},
		{"上传病历", http.MethodPost, "/api/v1/medical-records/upload", `{}`},
		{"单条破窗", http.MethodPost, "/api/v1/access/break-glass", fmt.Sprintf(`{"record_id":%d}`, rec.ID)},
		{"批量破窗", http.MethodPost, "/api/v1/access/emergency-batch", fmt.Sprintf(`{"patient_id":%d}`, patient.ID)},
		{"跨院调阅申请", http.MethodPost, "/api/v1/access/requests", fmt.Sprintf(`{"patient_id":%d,"record_id":%d}`, patient.ID, rec.ID)},
		{"知情同意申请", http.MethodPost, "/api/v1/access/requests/apply-consent", fmt.Sprintf(`{"record_id":%d}`, rec.ID)},
		{"批量知情申请", http.MethodPost, "/api/v1/access/batch-consent", fmt.Sprintf(`{"patient_id":%d,"record_ids":[%d]}`, patient.ID, rec.ID)},
		{"全档密钥解锁", http.MethodPost, "/api/v1/access/unlock-patient-key", fmt.Sprintf(`{"patient_id":%d,"medical_key":"123456"}`, patient.ID)},
		{"单档密钥解锁", http.MethodPost, "/api/v1/access/requests/unlock-by-key", fmt.Sprintf(`{"record_id":%d,"medical_key":"123456"}`, rec.ID)},
		{"授权列表查询", http.MethodGet, "/api/v1/authorizations", ""},
		{"链上核验GET", http.MethodGet, fmt.Sprintf("/api/v1/verification/%d", rec.ID), ""},
		{"链上核验POST", http.MethodPost, fmt.Sprintf("/api/v1/verification/%d", rec.ID), `{}`},
		{"临床医生目录", http.MethodGet, "/api/v1/system/doctors", ""},
	}

	for _, tc := range blockedCases {
		var bodyReader *strings.Reader
		if tc.body != "" {
			bodyReader = strings.NewReader(tc.body)
		} else {
			bodyReader = strings.NewReader("")
		}
		req := httptest.NewRequest(tc.method, tc.path, bodyReader)
		req.Header.Set("Authorization", techAuth)
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("technician must receive 403 on %s (%s %s), got %d: %s",
				tc.name, tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	allowedPaths := []string{
		"/api/v1/exam-orders",
		"/api/v1/system/hospitals",
		"/api/v1/system/departments",
	}
	for _, p := range allowedPaths {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.Header.Set("Authorization", techAuth)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("technician must receive 200 on %s, got %d: %s", p, w.Code, w.Body.String())
		}
	}
}

func TestTechnicianRBAC_StaleDoctorTokenRejectedByAccessEngine(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()

	techUser := model.User{
		UserNo:       fmt.Sprintf("TECH_STALE_%d", ts),
		Username:     fmt.Sprintf("tech_stale_%d", ts),
		RealName:     "迁移后技师",
		Role:         "technician",
		HospitalID:   1,
		DepartmentID: 3,
		Status:       "NORMAL",
	}
	if err := repository.DB.Create(&techUser).Error; err != nil {
		t.Fatalf("create tech failed: %v", err)
	}
	patient := model.User{
		UserNo:   fmt.Sprintf("PAT_STALE_%d", ts),
		Username: fmt.Sprintf("pat_stale_%d", ts),
		RealName: "患者A",
		Role:     "patient",
		Status:   "NORMAL",
	}
	if err := repository.DB.Create(&patient).Error; err != nil {
		t.Fatalf("create patient failed: %v", err)
	}
	rec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_STALE_%d", ts),
		PatientID:      patient.ID,
		DoctorID:       techUser.ID, // 即使历史记录误填为本人，AccessEngine 也应按 DB 实时 role=technician 拦截
		HospitalID:     1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		Diagnosis:      "高危隐私病历",
		Status:         "COMPLETED",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create record failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&patient)
		repository.DB.Unscoped().Delete(&techUser)
	})

	// 签发旧 role=doctor 的存量令牌，验证 AccessEngine 查库兜底 Fail-Closed
	staleClaimsUser := techUser
	staleClaimsUser.Role = "doctor"
	staleAuth := authHeader(t, &staleClaimsUser)

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-records/%d", rec.ID), nil)
	req.Header.Set("Authorization", staleAuth)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("stale doctor token for DB role=technician must be rejected with 403, got %d: %s", w.Code, w.Body.String())
	}
}

func TestTechnicianRBAC_MinimalFileWhitelistAndCrossOrderIsolation(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()

	techA := model.User{
		UserNo:       fmt.Sprintf("TECH_A_%d", ts),
		Username:     fmt.Sprintf("tech_a_%d", ts),
		RealName:     "一院检验技师A",
		Role:         "technician",
		HospitalID:   1,
		DepartmentID: 3,
		Status:       "NORMAL",
	}
	techB := model.User{
		UserNo:       fmt.Sprintf("TECH_B_%d", ts),
		Username:     fmt.Sprintf("tech_b_%d", ts),
		RealName:     "一院检验技师B",
		Role:         "technician",
		HospitalID:   1,
		DepartmentID: 3,
		Status:       "NORMAL",
	}
	techC := model.User{
		UserNo:       fmt.Sprintf("TECH_C_%d", ts),
		Username:     fmt.Sprintf("tech_c_%d", ts),
		RealName:     "二院检验技师C",
		Role:         "technician",
		HospitalID:   2,
		DepartmentID: 17,
		Status:       "NORMAL",
	}
	patient := model.User{
		UserNo:   fmt.Sprintf("PAT_FILE_%d", ts),
		Username: fmt.Sprintf("pat_file_%d", ts),
		RealName: "检查患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	for _, u := range []*model.User{&techA, &techB, &techC, &patient} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user %s failed: %v", u.Username, err)
		}
	}

	rec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_EXAMF_%d", ts),
		PatientID:      patient.ID,
		DoctorID:       1,
		HospitalID:     1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		Diagnosis:      "初诊待查",
		Status:         "PENDING_EXAM",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create record failed: %v", err)
	}

	orderA := model.MedicalExamOrder{
		OrderNo:    fmt.Sprintf("ORD_A_%d", ts),
		RecordID:   rec.ID,
		PatientID:  patient.ID,
		DoctorID:   1,
		HospitalID:     1,
		DepartmentName: "心内科",
		ExamItem:       "血常规五分类",
		Status:     "PENDING",
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	orderB := model.MedicalExamOrder{
		OrderNo:        fmt.Sprintf("ORD_B_%d", ts),
		RecordID:       rec.ID,
		PatientID:      patient.ID,
		DoctorID:       1,
		HospitalID:     1,
		DepartmentName: "心内科",
		ExamItem:       "胸部CT平扫",
		Status:         "COMPLETED",
		TechnicianID:   techB.ID,
		TechnicianName: techB.RealName,
		IPFSCID:        fmt.Sprintf("QmTechBFile%d", ts),
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&orderA).Error; err != nil {
		t.Fatalf("create orderA failed: %v", err)
	}
	if err := repository.DB.Create(&orderB).Error; err != nil {
		t.Fatalf("create orderB failed: %v", err)
	}

	clinicalFile := model.MedicalFile{
		RecordID:  rec.ID,
		FileName:  "临床隐私门诊摘要.pdf",
		FileType:  "pdf",
		FileSize:  128,
		IPFSCID:   fmt.Sprintf("QmClinicalOnly%d", ts),
		FileHash:  "dummyhash1",
		CreatedAt: time.Now(),
	}
	techBFile := model.MedicalFile{
		RecordID:  rec.ID,
		FileName:  "技师B影像报告.pdf",
		FileType:  "pdf",
		FileSize:  128,
		IPFSCID:   orderB.IPFSCID,
		FileHash:  "dummyhash2",
		CreatedAt: time.Now(),
	}
	if err := repository.DB.Create(&clinicalFile).Error; err != nil {
		t.Fatalf("create clinicalFile failed: %v", err)
	}
	if err := repository.DB.Create(&techBFile).Error; err != nil {
		t.Fatalf("create techBFile failed: %v", err)
	}

	t.Cleanup(func() {
		repository.DB.Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Where("record_id = ?", rec.ID).Delete(&model.MedicalExamOrder{})
		repository.DB.Where("user_id IN ?", []uint64{techA.ID, techB.ID, techC.ID}).Delete(&model.AuditLog{})
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&patient)
		repository.DB.Unscoped().Delete(&techA)
		repository.DB.Unscoped().Delete(&techB)
		repository.DB.Unscoped().Delete(&techC)
	})

	techAAuth := authHeader(t, &techA)
	techCAuth := authHeader(t, &techC)

	// 1. Tech A 接单
	reqProc := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/exam-orders/%d/process", orderA.ID), nil)
	reqProc.Header.Set("Authorization", techAAuth)
	wProc := httptest.NewRecorder()
	r.ServeHTTP(wProc, reqProc)
	if wProc.Code != http.StatusOK {
		t.Fatalf("technician ProcessExamOrder expected 200, got %d: %s", wProc.Code, wProc.Body.String())
	}

	// 2. Tech A 回传带加密附件的检验报告
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("exam_result", "WBC 6.2 x 10^9/L")
	_ = mw.WriteField("exam_conclusion", "未见明显异常")
	_ = mw.WriteField("file_title", "血常规检验报告单")
	fw, err := mw.CreateFormFile("file", "lab_report.pdf")
	if err != nil {
		t.Fatalf("CreateFormFile failed: %v", err)
	}
	samplePDF := []byte("%PDF-1.4\n%MedTrust Technician Report\n")
	if _, err := fw.Write(samplePDF); err != nil {
		t.Fatalf("write file failed: %v", err)
	}
	_ = mw.Close()

	reqComp := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/exam-orders/%d/complete", orderA.ID), &mpBuf)
	reqComp.Header.Set("Authorization", techAAuth)
	reqComp.Header.Set("Content-Type", mw.FormDataContentType())
	wComp := httptest.NewRecorder()
	r.ServeHTTP(wComp, reqComp)
	if wComp.Code != http.StatusOK {
		t.Fatalf("technician CompleteExamOrder expected 200, got %d: %s", wComp.Code, wComp.Body.String())
	}

	// 查找刚由 Tech A 回传落库的 MedicalFile
	var refreshedOrderA model.MedicalExamOrder
	if err := repository.DB.First(&refreshedOrderA, orderA.ID).Error; err != nil {
		t.Fatalf("reload orderA failed: %v", err)
	}
	var ownFile model.MedicalFile
	if err := repository.DB.Where("record_id = ? AND ipfs_cid = ?", rec.ID, refreshedOrderA.IPFSCID).First(&ownFile).Error; err != nil {
		t.Fatalf("find own MedicalFile failed: %v", err)
	}

	// 3. Tech A 预览与下载自己回传的附件 -> 200 OK 且记录审计日志
	for _, suffix := range []string{"view", "download"} {
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-files/%d/%s", ownFile.ID, suffix), nil)
		req.Header.Set("Authorization", techAAuth)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("technician %s own exam file expected 200, got %d: %s", suffix, w.Code, w.Body.String())
		}
		if !bytes.Equal(w.Body.Bytes(), samplePDF) {
			t.Fatalf("technician %s own exam file decrypted content mismatch", suffix)
		}
	}

	var allowAuditCount int64
	repository.DB.Model(&model.AuditLog{}).
		Where("user_id = ? AND operation_type IN ?", techA.ID, []string{"TECHNICIAN_FILE_VIEW", "TECHNICIAN_FILE_DOWNLOAD"}).
		Count(&allowAuditCount)
	if allowAuditCount < 2 {
		t.Fatalf("expected >=2 technician file access audit logs, got %d", allowAuditCount)
	}

	// 4. Tech A 访问同病历下的临床非检查单附件 -> 403
	reqClin := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-files/%d/view", clinicalFile.ID), nil)
	reqClin.Header.Set("Authorization", techAAuth)
	wClin := httptest.NewRecorder()
	r.ServeHTTP(wClin, reqClin)
	if wClin.Code != http.StatusForbidden {
		t.Fatalf("technician viewing unrelated clinical file expected 403, got %d: %s", wClin.Code, wClin.Body.String())
	}

	// 5. Tech A 访问同院另一技师 B 承接的检查单附件 -> 403
	reqOther := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-files/%d/view", techBFile.ID), nil)
	reqOther.Header.Set("Authorization", techAAuth)
	wOther := httptest.NewRecorder()
	r.ServeHTTP(wOther, reqOther)
	if wOther.Code != http.StatusForbidden {
		t.Fatalf("technician viewing another technician's file expected 403, got %d: %s", wOther.Code, wOther.Body.String())
	}

	// 6. 跨院技师 C 访问一院技师 A 的附件 -> 403
	reqCross := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-files/%d/view", ownFile.ID), nil)
	reqCross.Header.Set("Authorization", techCAuth)
	wCross := httptest.NewRecorder()
	r.ServeHTTP(wCross, reqCross)
	if wCross.Code != http.StatusForbidden {
		t.Fatalf("cross-hospital technician viewing file expected 403, got %d: %s", wCross.Code, wCross.Body.String())
	}
}

func TestSystemCreateUser_TechnicianRoleAndDoctorListExclusion(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()

	adminUser := model.User{
		UserNo:     fmt.Sprintf("ADM_TR_%d", ts),
		Username:   fmt.Sprintf("adm_tr_%d", ts),
		RealName:   "测试管理员",
		Role:       "admin",
		HospitalID: 1,
		Status:     "NORMAL",
	}
	if err := repository.DB.Create(&adminUser).Error; err != nil {
		t.Fatalf("create admin failed: %v", err)
	}
	hosp := model.Hospital{
		HospitalNo: fmt.Sprintf("HOSP_TR_%d", ts),
		Name:       "测试机构A",
		Level:      "三甲",
		Status:     1,
	}
	if err := repository.DB.Create(&hosp).Error; err != nil {
		t.Fatalf("create hospital failed: %v", err)
	}
	dept := model.Department{
		DeptNo:     fmt.Sprintf("DEPT_TR_%d", ts),
		HospitalID: hosp.ID,
		Name:       "测试医学检验科",
	}
	if err := repository.DB.Create(&dept).Error; err != nil {
		t.Fatalf("create dept failed: %v", err)
	}
	otherHosp := model.Hospital{
		HospitalNo: fmt.Sprintf("HOSP_TR2_%d", ts),
		Name:       "测试机构B",
		Level:      "三甲",
		Status:     1,
	}
	if err := repository.DB.Create(&otherHosp).Error; err != nil {
		t.Fatalf("create otherHosp failed: %v", err)
	}
	otherDept := model.Department{
		DeptNo:     fmt.Sprintf("DEPT_TR2_%d", ts),
		HospitalID: otherHosp.ID,
		Name:       "二院检验科",
	}
	if err := repository.DB.Create(&otherDept).Error; err != nil {
		t.Fatalf("create otherDept failed: %v", err)
	}

	createdUsername := fmt.Sprintf("lab_new_%d", ts)
	t.Cleanup(func() {
		repository.DB.Where("username = ?", createdUsername).Unscoped().Delete(&model.User{})
		repository.DB.Unscoped().Delete(&otherDept)
		repository.DB.Unscoped().Delete(&otherHosp)
		repository.DB.Unscoped().Delete(&dept)
		repository.DB.Unscoped().Delete(&hosp)
		repository.DB.Unscoped().Delete(&adminUser)
	})

	adminAuth := authHeader(t, &adminUser)

	// 1. 缺少 hospital_id / department_id 应被拒绝 (400)
	badPayload := fmt.Sprintf(`{"username":"%s","real_name":"新技师","role":"technician","password":"StrongPwd!2026"}`, createdUsername)
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/system/users", strings.NewReader(badPayload))
	reqBad.Header.Set("Authorization", adminAuth)
	reqBad.Header.Set("Content-Type", "application/json")
	wBad := httptest.NewRecorder()
	r.ServeHTTP(wBad, reqBad)
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("creating technician without hospital/dept expected 400, got %d: %s", wBad.Code, wBad.Body.String())
	}

	// 2. 科室不属于所选医院应被拒绝 (400)
	mismatchPayload := fmt.Sprintf(`{"username":"%s","real_name":"新技师","role":"technician","hospital_id":%d,"department_id":%d,"password":"StrongPwd!2026"}`,
		createdUsername, hosp.ID, otherDept.ID)
	reqMis := httptest.NewRequest(http.MethodPost, "/api/v1/system/users", strings.NewReader(mismatchPayload))
	reqMis.Header.Set("Authorization", adminAuth)
	reqMis.Header.Set("Content-Type", "application/json")
	wMis := httptest.NewRecorder()
	r.ServeHTTP(wMis, reqMis)
	if wMis.Code != http.StatusBadRequest {
		t.Fatalf("creating technician with mismatched dept expected 400, got %d: %s", wMis.Code, wMis.Body.String())
	}

	// 3. 合法院科建号应成功 (200) 且 user_no 以 TECH_ 开头
	okPayload := fmt.Sprintf(`{"username":"%s","real_name":"新技师","role":"technician","hospital_id":%d,"department_id":%d,"title":"主管检验技师","password":"StrongPwd!2026"}`,
		createdUsername, hosp.ID, dept.ID)
	reqOK := httptest.NewRequest(http.MethodPost, "/api/v1/system/users", strings.NewReader(okPayload))
	reqOK.Header.Set("Authorization", adminAuth)
	reqOK.Header.Set("Content-Type", "application/json")
	wOK := httptest.NewRecorder()
	r.ServeHTTP(wOK, reqOK)
	if wOK.Code != http.StatusOK {
		t.Fatalf("creating valid technician expected 200, got %d: %s", wOK.Code, wOK.Body.String())
	}
	var createResp struct {
		Code int `json:"code"`
		Data struct {
			User struct {
				UserNo string `json:"user_no"`
				Role   string `json:"role"`
			} `json:"user"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wOK.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("unmarshal create response failed: %v", err)
	}
	if createResp.Data.User.Role != "technician" || !strings.HasPrefix(createResp.Data.User.UserNo, "TECH_") {
		t.Fatalf("unexpected created technician response: role=%s user_no=%s", createResp.Data.User.Role, createResp.Data.User.UserNo)
	}

	// 4. 患者授权医生目录 /api/v1/system/doctors 不应包含 technician
	reqDocs := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/system/doctors?hospital_id=%d", hosp.ID), nil)
	reqDocs.Header.Set("Authorization", adminAuth)
	wDocs := httptest.NewRecorder()
	r.ServeHTTP(wDocs, reqDocs)
	if wDocs.Code != http.StatusOK {
		t.Fatalf("list doctors expected 200, got %d: %s", wDocs.Code, wDocs.Body.String())
	}
	if strings.Contains(wDocs.Body.String(), createdUsername) {
		t.Fatalf("technician %s must NOT appear in /api/v1/system/doctors", createdUsername)
	}

	// 5. 管理员分页筛选 role=technician 应可检索到该技师
	reqFilter := httptest.NewRequest(http.MethodGet, "/api/v1/system/users?page=1&page_size=50&role=technician&keyword="+createdUsername, nil)
	reqFilter.Header.Set("Authorization", adminAuth)
	wFilter := httptest.NewRecorder()
	r.ServeHTTP(wFilter, reqFilter)
	if wFilter.Code != http.StatusOK {
		t.Fatalf("filter technician users expected 200, got %d: %s", wFilter.Code, wFilter.Body.String())
	}
	if !strings.Contains(wFilter.Body.String(), createdUsername) {
		t.Fatalf("expected technician %s in role=technician list, body=%s", createdUsername, wFilter.Body.String())
	}
}

func TestListExamOrders_DoctorRespectsPrivateLockAndDD02_TechnicianReceivesMinimizedFields(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()

	docOwner := model.User{UserNo: fmt.Sprintf("DOC_T3O_%d", ts), Username: fmt.Sprintf("doc_t3o_%d", ts), RealName: "开单心内医生", Role: "doctor", HospitalID: 1, DepartmentID: 1, Title: "主治医师", Status: "NORMAL"}
	docSameDept := model.User{UserNo: fmt.Sprintf("DOC_T3S_%d", ts), Username: fmt.Sprintf("doc_t3s_%d", ts), RealName: "同科心内医生", Role: "doctor", HospitalID: 1, DepartmentID: 1, Title: "主治医师", Status: "NORMAL"}
	docDiffDeptJunior := model.User{UserNo: fmt.Sprintf("DOC_T3J_%d", ts), Username: fmt.Sprintf("doc_t3j_%d", ts), RealName: "跨科低年资医生", Role: "doctor", HospitalID: 1, DepartmentID: 2, Title: "住院医师", Status: "NORMAL"}
	tech := model.User{UserNo: fmt.Sprintf("TECH_T3_%d", ts), Username: fmt.Sprintf("tech_t3_%d", ts), RealName: "检验技师", Role: "technician", HospitalID: 1, DepartmentID: 3, Status: "NORMAL"}
	pat := model.User{UserNo: fmt.Sprintf("PAT_T3_%d", ts), Username: fmt.Sprintf("pat_t3_%d", ts), RealName: "检查隔离患者", Role: "patient", Status: "NORMAL"}
	for _, u := range []*model.User{&docOwner, &docSameDept, &docDiffDeptJunior, &tech, &pat} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user failed: %v", err)
		}
	}

	recPriv := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_T3P_%d", ts), PatientID: pat.ID, DoctorID: docOwner.ID, HospitalID: 1,
		DepartmentID: 1, DepartmentName: "心内科", ChiefComplaint: "绝密隐私主诉", InitialDiagnosis: "绝密初诊",
		DiagnosticBasis: "绝密依据", VitalSigns: "BP 130/80", Diagnosis: "隐私病历", Status: "PENDING_EXAM", CreatedAt: time.Now(),
	}
	recOpen := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_T3O_%d", ts), PatientID: pat.ID, DoctorID: docOwner.ID, HospitalID: 1,
		DepartmentID: 1, DepartmentName: "心内科", ChiefComplaint: "胸闷主诉", InitialDiagnosis: "待查冠心病",
		DiagnosticBasis: "心电图ST改变", VitalSigns: "BP 140/90", Diagnosis: "普通心内科病历", Status: "PENDING_EXAM", CreatedAt: time.Now(),
	}
	repository.DB.Create(&recPriv)
	repository.DB.Create(&recOpen)

	ordPriv := model.MedicalExamOrder{
		OrderNo: fmt.Sprintf("ORD_T3P_%d", ts), RecordID: recPriv.ID, PatientID: pat.ID, DoctorID: docOwner.ID,
		HospitalID: 1, DepartmentName: "心内科", ExamItem: "隐私项目检验", Status: "PENDING", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	ordOpen := model.MedicalExamOrder{
		OrderNo: fmt.Sprintf("ORD_T3O_%d", ts), RecordID: recOpen.ID, PatientID: pat.ID, DoctorID: docOwner.ID,
		HospitalID: 1, DepartmentName: "心内科", ExamItem: "心电图复查", Status: "PENDING", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	repository.DB.Create(&ordPriv)
	repository.DB.Create(&ordOpen)
	t.Cleanup(func() {
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.MedicalExamOrder{})
		repository.DB.Unscoped().Delete(&recPriv)
		repository.DB.Unscoped().Delete(&recOpen)
		repository.DB.Unscoped().Delete(&docOwner)
		repository.DB.Unscoped().Delete(&docSameDept)
		repository.DB.Unscoped().Delete(&docDiffDeptJunior)
		repository.DB.Unscoped().Delete(&tech)
		repository.DB.Unscoped().Delete(&pat)
	})

	// Lock recPriv as PRIVATE
	if _, err := service.DefaultAccessPolicyService.SetRecordAccessPolicy(context.Background(), pat.ID, &recPriv, service.SetRecordAccessPolicyInput{
		RecordID: recPriv.ID, PolicyType: "PRIVATE", Days: 30,
	}); err != nil {
		t.Fatalf("lock recPriv failed: %v", err)
	}

	// 1. Same-dept doctor sees ordOpen, NOT ordPriv (respects PRIVATE lock)
	reqSame := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/exam-orders?patient_id=%d", pat.ID), nil)
	reqSame.Header.Set("Authorization", authHeader(t, &docSameDept))
	wSame := httptest.NewRecorder()
	r.ServeHTTP(wSame, reqSame)
	if wSame.Code != http.StatusOK {
		t.Fatalf("same-dept list exam orders expected 200, got %d: %s", wSame.Code, wSame.Body.String())
	}
	if strings.Contains(wSame.Body.String(), ordPriv.OrderNo) || !strings.Contains(wSame.Body.String(), ordOpen.OrderNo) {
		t.Fatalf("TECH-03 expected same-dept doctor to see only open order, body=%s", wSame.Body.String())
	}

	// 2. Cross-dept junior doctor sees neither (DD-02)
	reqJr := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/exam-orders?patient_id=%d", pat.ID), nil)
	reqJr.Header.Set("Authorization", authHeader(t, &docDiffDeptJunior))
	wJr := httptest.NewRecorder()
	r.ServeHTTP(wJr, reqJr)
	if strings.Contains(wJr.Body.String(), ordPriv.OrderNo) || strings.Contains(wJr.Body.String(), ordOpen.OrderNo) {
		t.Fatalf("TECH-03 expected cross-dept junior doctor denied both orders, body=%s", wJr.Body.String())
	}

	// 3. Technician sees hospital orders with clinical fields cleared
	reqTech := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/exam-orders?patient_id=%d", pat.ID), nil)
	reqTech.Header.Set("Authorization", authHeader(t, &tech))
	wTech := httptest.NewRecorder()
	r.ServeHTTP(wTech, reqTech)
	if wTech.Code != http.StatusOK {
		t.Fatalf("tech list exam orders expected 200, got %d: %s", wTech.Code, wTech.Body.String())
	}
	if strings.Contains(wTech.Body.String(), "胸闷主诉") || strings.Contains(wTech.Body.String(), "待查冠心病") || strings.Contains(wTech.Body.String(), "心电图ST改变") || strings.Contains(wTech.Body.String(), "BP 140/90") {
		t.Fatalf("TECH-03 expected technician clinical details cleared, body=%s", wTech.Body.String())
	}
	if !strings.Contains(wTech.Body.String(), "心电图复查") {
		t.Fatalf("TECH-03 expected technician to still receive exam_item, body=%s", wTech.Body.String())
	}
}
