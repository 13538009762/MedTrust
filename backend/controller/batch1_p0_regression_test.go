package controller_test

import (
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

// TestBatch1P0_BreakGlassObjectionBlocksAccess 验证患者对破窗提出异议后：
// 1. 应急放行授权 (AUTH_EMG%) 在同事务内即时撤销；
// 2. FindRecentActiveEvent 不再匹配该已异议事件；
// 3. 医生后续调阅访问被立即阻断。
func TestBatch1P0_BreakGlassObjectionBlocksAccess(t *testing.T) {
	r := initHighVulnTestEnv(t)
	_ = r
	docLi, docWang, _, patZhang, _, _ := loadSecuritySeedUsers(t)

	rec, _, err := service.DefaultMedicalService.CreateEncounterInitial(service.CreateEncounterInitialParams{
		DoctorID:       docLi.ID,
		PatientID:      patZhang.ID,
		EncounterType:  "OUTPATIENT",
		DepartmentName: "心内科",
		ChiefComplaint: "突发胸闷测试",
		Diagnosis:      "高血压危象",
		DirectComplete: true,
	})
	if err != nil || rec == nil {
		t.Fatalf("创建测试病历失败: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Where("record_id = ?", rec.ID).Delete(&model.Authorization{})
		repository.DB.Where("record_id = ?", rec.ID).Delete(&model.EmergencyAccessEvent{})
		repository.DB.Where("record_id = ?", rec.ID).Delete(&model.MedicalExamOrder{})
		repository.DB.Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Where("id = ?", rec.ID).Delete(&model.MedicalRecord{})
	})

	evt, err := service.DefaultEmergencyService.SubmitEmergencyAccess(
		docWang.ID, rec.ID, "抢救危重患者急需核对既往过敏与用药史", "急诊科抢救室联合会诊", true, "127.0.0.1",
	)
	if err != nil || evt == nil {
		t.Fatalf("提交 Break-Glass 申请失败: %v", err)
	}

	// 异议前：在 24h 应急窗口内应当允许调阅
	decBefore, err := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
		UserID:      docWang.ID,
		Role:        "doctor",
		PatientID:   patZhang.ID,
		RecordID:    rec.ID,
		Action:      "READ",
		Purpose:     "EMERGENCY",
		Source:      "WEB",
		IPAddress:   "127.0.0.1",
		IsEmergency: false,
	})
	if err != nil || !decBefore.Allowed {
		t.Fatalf("患者提出异议前预期紧急窗口放行，实际: allowed=%v reason=%s err=%v", decBefore.Allowed, decBefore.Reason, err)
	}

	// 患者提出异议 OBJECTED
	if err := service.DefaultEmergencyService.SubmitPatientFeedback(patZhang.ID, evt.EventNo, "OBJECTED", "本人未处于急诊状态"); err != nil {
		t.Fatalf("患者提交 OBJECTED 反馈失败: %v", err)
	}

	// 验证 FindRecentActiveEvent 不再将该事件视作有效应急通道
	if activeEvt, actErr := repository.DefaultEmergencyRepository.FindRecentActiveEvent(
		docWang.ID, patZhang.ID, rec.ID, time.Now().Add(-24*time.Hour),
	); actErr == nil && activeEvt != nil {
		t.Fatalf("患者异议后 FindRecentActiveEvent 不应再返回有效事件，实际返回: %s", activeEvt.EventNo)
	}

	// 验证关联 AUTH_EMG% 授权已被收回为 REVOKED
	var activeEmgCount int64
	repository.DB.Model(&model.Authorization{}).
		Where("patient_id = ? AND auth_target_id = ? AND record_id = ? AND auth_no LIKE 'AUTH_EMG%' AND status = 'ACTIVE'",
			patZhang.ID, docWang.ID, rec.ID).
		Count(&activeEmgCount)
	if activeEmgCount != 0 {
		t.Fatalf("患者异议后 AUTH_EMG%% 活跃授权应全部撤销，实际剩余=%d", activeEmgCount)
	}

	// 验证后续常规调阅立即被阻断
	decAfter, err := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
		UserID:      docWang.ID,
		Role:        "doctor",
		PatientID:   patZhang.ID,
		RecordID:    rec.ID,
		Action:      "READ",
		Purpose:     "EMERGENCY",
		Source:      "WEB",
		IPAddress:   "127.0.0.1",
		IsEmergency: false,
	})
	if err == nil && decAfter.Allowed {
		t.Fatalf("患者异议撤销破窗后仍允许调阅，违反安全阻断要求")
	}
}

// TestBatch1P0_ExamOrdersRBACAndImmutableAfterComplete 验证检查申请单权限边界与终态防覆写：
// 1. admin 不得执行接单 (/process) 与提交报告 (/complete) 临床写操作；
// 2. 未绑定医院 (hospital_id == 0) 的医生无法绕过本院校验；
// 3. 已完成 (COMPLETED) 检查单或关联病历已上链 (FabricTxID != "") 时返回 409 拒绝覆写。
func TestBatch1P0_ExamOrdersRBACAndImmutableAfterComplete(t *testing.T) {
	r := initHighVulnTestEnv(t)
	docLi, _, _, patZhang, supervisor, admin := loadSecuritySeedUsers(t)

	ts := time.Now().UnixNano()
	docNoHosp := model.User{
		UserNo:       fmt.Sprintf("DOC_NOHOSP_%d", ts),
		Username:     fmt.Sprintf("doc_nohosp_%d", ts),
		RealName:     "无所属机构医生",
		Role:         "doctor",
		HospitalID:   0,
		DepartmentID: 0,
		Status:       "NORMAL",
	}
	if err := repository.DB.Create(&docNoHosp).Error; err != nil {
		t.Fatalf("创建无机构测试医生失败: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&docNoHosp)
	})

	rec, orders, err := service.DefaultMedicalService.CreateEncounterInitial(service.CreateEncounterInitialParams{
		DoctorID:         docLi.ID,
		PatientID:        patZhang.ID,
		EncounterType:    "OUTPATIENT",
		DepartmentName:   "心内科",
		ChiefComplaint:   "心悸气短",
		InitialDiagnosis: "心律失常待查",
		NeedExam:         true,
		ExamItems:        []string{"十二导联心电图"},
	})
	if err != nil || rec == nil || len(orders) == 0 {
		t.Fatalf("创建初诊及检查单失败: rec=%v orders=%d err=%v", rec, len(orders), err)
	}
	t.Cleanup(func() {
		repository.DB.Where("record_id = ?", rec.ID).Delete(&model.MedicalExamOrder{})
		repository.DB.Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Where("id = ?", rec.ID).Delete(&model.MedicalRecord{})
	})
	orderID := orders[0].ID

	// 1. admin 调用列表 GET /exam-orders 及 process / complete 均必须被 403 拦截
	reqAdminList := httptest.NewRequest(http.MethodGet, "/api/v1/exam-orders", nil)
	reqAdminList.Header.Set("Authorization", authHeader(t, admin))
	wAdminList := httptest.NewRecorder()
	r.ServeHTTP(wAdminList, reqAdminList)
	if wAdminList.Code != http.StatusForbidden {
		t.Fatalf("admin 调用 GET /exam-orders 预期 403，实际: %d (%s)", wAdminList.Code, wAdminList.Body.String())
	}

	for _, action := range []string{"process", "complete"} {
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/exam-orders/%d/%s", orderID, action), nil)
		req.Header.Set("Authorization", authHeader(t, admin))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("admin 调用 /exam-orders/%d/%s 预期 403，实际: %d (%s)", orderID, action, w.Code, w.Body.String())
		}
	}

	// 1b. supervisor 调用 GET /exam-orders 时必须对临床主诉/初诊/结论脱敏
	reqSupList := httptest.NewRequest(http.MethodGet, "/api/v1/exam-orders", nil)
	reqSupList.Header.Set("Authorization", authHeader(t, supervisor))
	wSupList := httptest.NewRecorder()
	r.ServeHTTP(wSupList, reqSupList)
	if wSupList.Code != http.StatusOK {
		t.Fatalf("supervisor 查询 /exam-orders 预期 200，实际: %d (%s)", wSupList.Code, wSupList.Body.String())
	}
	if strings.Contains(wSupList.Body.String(), "心悸气短") || strings.Contains(wSupList.Body.String(), "心律失常待查") {
		t.Fatalf("supervisor 查询 /exam-orders 泄露了未脱敏临床主诉或初诊: %s", wSupList.Body.String())
	}

	// 2. hospital_id == 0 医生调用列表/接单/报告均必须被 403 拦截
	reqListNoHosp := httptest.NewRequest(http.MethodGet, "/api/v1/exam-orders", nil)
	reqListNoHosp.Header.Set("Authorization", authHeader(t, &docNoHosp))
	wListNoHosp := httptest.NewRecorder()
	r.ServeHTTP(wListNoHosp, reqListNoHosp)
	if wListNoHosp.Code != http.StatusForbidden {
		t.Fatalf("hospital_id=0 医生查询 /exam-orders 预期 403，实际: %d (%s)", wListNoHosp.Code, wListNoHosp.Body.String())
	}

	for _, action := range []string{"process", "complete"} {
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/exam-orders/%d/%s", orderID, action), nil)
		req.Header.Set("Authorization", authHeader(t, &docNoHosp))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("hospital_id=0 医生调用 /exam-orders/%d/%s 预期 403，实际: %d (%s)", orderID, action, w.Code, w.Body.String())
		}
	}

	// 3. 本院医生正常接单并回传报告后，再次接单或提交必须返回 409 Conflict
	reqProc := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/exam-orders/%d/process", orderID), nil)
	reqProc.Header.Set("Authorization", authHeader(t, docLi))
	wProc := httptest.NewRecorder()
	r.ServeHTTP(wProc, reqProc)
	if wProc.Code != http.StatusOK {
		t.Fatalf("本院医生接单预期 200，实际: %d (%s)", wProc.Code, wProc.Body.String())
	}

	reqComp := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/exam-orders/%d/complete", orderID),
		strings.NewReader("exam_result=窦性心律&exam_conclusion=大致正常心电图"))
	reqComp.Header.Set("Authorization", authHeader(t, docLi))
	reqComp.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wComp := httptest.NewRecorder()
	r.ServeHTTP(wComp, reqComp)
	if wComp.Code != http.StatusOK {
		t.Fatalf("本院医生提交检查报告预期 200，实际: %d (%s)", wComp.Code, wComp.Body.String())
	}

	for _, action := range []string{"process", "complete"} {
		reqReplay := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/exam-orders/%d/%s", orderID, action), nil)
		reqReplay.Header.Set("Authorization", authHeader(t, docLi))
		wReplay := httptest.NewRecorder()
		r.ServeHTTP(wReplay, reqReplay)
		if wReplay.Code != http.StatusConflict {
			t.Fatalf("已完成检查单再次调用 /%s 预期 409 Conflict，实际: %d (%s)", action, wReplay.Code, wReplay.Body.String())
		}
	}

	// 4. 若关联病历已存证上链 (FabricTxID != "")，PENDING 检查单也严禁修改或回传报告
	anchoredRec, _, err := service.DefaultMedicalService.CreateEncounterInitial(service.CreateEncounterInitialParams{
		DoctorID:       docLi.ID,
		PatientID:      patZhang.ID,
		EncounterType:  "OUTPATIENT",
		DepartmentName: "心内科",
		ChiefComplaint: "上链锁定检查测试",
		Diagnosis:      "上链锁定确诊",
		DirectComplete: true,
	})
	if err != nil || anchoredRec == nil || anchoredRec.FabricTxID == "" {
		t.Fatalf("创建已上链测试病历失败: rec=%+v err=%v", anchoredRec, err)
	}
	anchoredOrder := model.MedicalExamOrder{
		OrderNo:    fmt.Sprintf("ORD_LOCK_%d", ts),
		RecordID:   anchoredRec.ID,
		PatientID:  patZhang.ID,
		DoctorID:   docLi.ID,
		HospitalID: docLi.HospitalID,
		ExamItem:   "心脏彩超",
		Status:     "PENDING",
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	if err := repository.DB.Create(&anchoredOrder).Error; err != nil {
		t.Fatalf("创建关联已上链病历的检查单失败: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Where("id = ?", anchoredOrder.ID).Delete(&model.MedicalExamOrder{})
		repository.DB.Where("record_id = ?", anchoredRec.ID).Delete(&model.MedicalFile{})
		repository.DB.Where("id = ?", anchoredRec.ID).Delete(&model.MedicalRecord{})
	})

	reqAnchored := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/exam-orders/%d/complete", anchoredOrder.ID), nil)
	reqAnchored.Header.Set("Authorization", authHeader(t, docLi))
	wAnchored := httptest.NewRecorder()
	r.ServeHTTP(wAnchored, reqAnchored)
	if wAnchored.Code != http.StatusConflict {
		t.Fatalf("关联已上链病历的检查单提交报告预期 409 Conflict，实际: %d (%s)", wAnchored.Code, wAnchored.Body.String())
	}
}

// TestBatch1P0_TicketDownloadAndNoRedirectFallback 验证：
// 1. DownloadMedicalFile 在无 IPFS 实体时直接返回 PDF (200 application/pdf)，不再 302 重定向；
// 2. 一次性 ?ticket= 可直接用于 GET /api/v1/medical-records/:id/download 下载病历凭据。
func TestBatch1P0_TicketDownloadAndNoRedirectFallback(t *testing.T) {
	r := initHighVulnTestEnv(t)
	docLi, _, _, patZhang, _, _ := loadSecuritySeedUsers(t)

	rec, _, err := service.DefaultMedicalService.CreateEncounterInitial(service.CreateEncounterInitialParams{
		DoctorID:       docLi.ID,
		PatientID:      patZhang.ID,
		EncounterType:  "OUTPATIENT",
		DepartmentName: "心内科",
		ChiefComplaint: "凭据直出下载测试",
		DirectComplete: false,
	})
	if err != nil || rec == nil {
		t.Fatalf("创建初诊测试病历失败: %v", err)
	}
	medFile := model.MedicalFile{
		RecordID:  rec.ID,
		FileName:  "attestation_fallback.pdf",
		FileType:  "pdf",
		FileSize:  0,
		IPFSCID:   "",
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}
	if err := repository.DB.Create(&medFile).Error; err != nil {
		t.Fatalf("创建空 CID 测试附件失败: %v", err)
	}
	rec, err = service.DefaultMedicalService.CompleteEncounterFinal(service.CompleteEncounterFinalParams{
		RecordID:      rec.ID,
		DoctorID:      docLi.ID,
		Diagnosis:     "窦性心动过速",
		TreatmentPlan: "门诊随访观察",
	})
	if err != nil || rec == nil {
		t.Fatalf("终诊归档测试病历失败: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Where("business_id = ?", rec.RecordNo).Delete(&model.ConsistencyTask{})
		repository.DB.Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Where("id = ?", rec.ID).Delete(&model.MedicalRecord{})
	})

	patToken := authHeader(t, patZhang)
	issueTicket := func() string {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/ticket", nil)
		req.Header.Set("Authorization", patToken)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("签发 Ticket 失败: status=%d body=%s", w.Code, w.Body.String())
		}
		var resp struct {
			Data struct {
				Ticket string `json:"ticket"`
			} `json:"data"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &resp)
		return resp.Data.Ticket
	}

	// 1. DownloadMedicalFile 无 IPFS 实体兜底直接 200 返回 PDF，禁止 302
	t1 := issueTicket()
	reqFile := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-files/%d/download?ticket=%s", medFile.ID, t1), nil)
	wFile := httptest.NewRecorder()
	r.ServeHTTP(wFile, reqFile)
	if wFile.Code != http.StatusOK {
		t.Fatalf("DownloadMedicalFile 兜底导出预期 200（禁止 302 重定向），实际: %d body=%s", wFile.Code, wFile.Body.String())
	}
	if ct := wFile.Header().Get("Content-Type"); !strings.Contains(ct, "application/pdf") {
		t.Fatalf("DownloadMedicalFile 预期返回 application/pdf，实际: %s", ct)
	}

	// 2. ?ticket= 直接访问 GET /api/v1/medical-records/:id/download 返回 200 PDF
	t2 := issueTicket()
	reqRec := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-records/%d/download?ticket=%s", rec.ID, t2), nil)
	wRec := httptest.NewRecorder()
	r.ServeHTTP(wRec, reqRec)
	if wRec.Code != http.StatusOK {
		t.Fatalf("GET /medical-records/:id/download 使用 Ticket 预期 200，实际: %d body=%s", wRec.Code, wRec.Body.String())
	}
	if ct := wRec.Header().Get("Content-Type"); !strings.Contains(ct, "application/pdf") {
		t.Fatalf("Download 预期返回 application/pdf，实际: %s", ct)
	}
}
