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
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func shanghaiTestLoc() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil || loc == nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

func TestBreakGlassFollowup_AllowedAtNightAfter30Minutes(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()
	loc := shanghaiTestLoc()
	nightStart := time.Date(2026, 6, 15, 20, 0, 0, 0, loc)

	pat := model.User{
		UserNo:   fmt.Sprintf("PAT_BG1_%d", ts),
		Username: fmt.Sprintf("pat_bg1_%d", ts),
		RealName: "夜间破窗患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	docOwner := model.User{
		UserNo:     fmt.Sprintf("DOC_BG1O_%d", ts),
		Username:   fmt.Sprintf("doc_bg1o_%d", ts),
		RealName:   "本院主治医师",
		Role:       "doctor",
		HospitalID: 1,
		Status:     "NORMAL",
	}
	docExt := model.User{
		UserNo:     fmt.Sprintf("DOC_BG1E_%d", ts),
		Username:   fmt.Sprintf("doc_bg1e_%d", ts),
		RealName:   "外院急诊医师",
		Role:       "doctor",
		HospitalID: 2,
		Status:     "NORMAL",
	}
	for _, u := range []*model.User{&pat, &docOwner, &docExt} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user failed: %v", err)
		}
	}

	rec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_BG1_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       docOwner.ID,
		HospitalID:     1,
		DepartmentName: "急诊医学科",
		DataType:       "EMR",
		ChiefComplaint: "突发胸痛伴呼吸困难2小时",
		Diagnosis:      "急性ST段抬高型心肌梗死（夜间随访测试明文）",
		TreatmentPlan:  "急诊PCI溶栓治疗",
		Status:         "COMPLETED",
		SyncStatus:     service.SyncStatusCompleted,
		CreatedAt:      time.Now().UTC().Truncate(time.Second),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create record failed: %v", err)
	}
	// 决策 3 要求导出防伪 PDF 凭据前病历须完成链上锚定且 Verified==true
	clinicalHash := service.ComputeRecordHashV2(&rec)
	if txID, h, cErr := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", rec.RecordNo, map[string]interface{}{
		"record_no":     rec.RecordNo,
		"patient_id":    rec.PatientID,
		"doctor_id":     rec.DoctorID,
		"hospital_id":   rec.HospitalID,
		"clinical_hash": clinicalHash,
		"data_type":     rec.DataType,
		"create_time":   rec.CreatedAt.Format(time.RFC3339),
	}); cErr != nil {
		t.Fatalf("anchor break-glass test record failed: %v", cErr)
	} else {
		repository.DB.Model(&rec).Updates(map[string]interface{}{
			"fabric_tx_id": txID,
			"block_height": h,
		})
	}

	t.Cleanup(func() {
		service.DefaultAccessEngine.SetClock(nil)
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.EmergencyAccessEvent{})
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Where("user_id = ?", docExt.ID).Delete(&model.AuditLog{})
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&docOwner)
		repository.DB.Unscoped().Delete(&docExt)
	})

	// 1. 冻结风控时钟至夜间 20:00 CST，跨院医生执行 BreakGlass
	service.DefaultAccessEngine.SetClock(func() time.Time { return nightStart })
	docAuth := authHeader(t, &docExt)

	bgBody := fmt.Sprintf(`{"record_id":%d,"emergency_reason":"RESCUE","description":"患者突发急性心肌梗死意识模糊需紧急调阅既往病史实施抢救","doctor_confirmed":true}`, rec.ID)
	reqBG := httptest.NewRequest(http.MethodPost, "/api/v1/access/break-glass", strings.NewReader(bgBody))
	reqBG.Header.Set("Content-Type", "application/json")
	reqBG.Header.Set("Authorization", docAuth)
	wBG := httptest.NewRecorder()
	r.ServeHTTP(wBG, reqBG)
	if wBG.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/access/break-glass failed: status=%d body=%s", wBG.Code, wBG.Body.String())
	}

	// 将生成的破窗事件与伴生 AUTH_EMG* 授权时间对齐到 nightStart (20:00 CST)
	repository.DB.Model(&model.EmergencyAccessEvent{}).
		Where("doctor_id = ? AND record_id = ?", docExt.ID, rec.ID).
		Update("created_at", nightStart)
	repository.DB.Model(&model.Authorization{}).
		Where("patient_id = ? AND auth_target_id = ? AND record_id = ?", pat.ID, docExt.ID, rec.ID).
		Updates(map[string]interface{}{
			"created_at": nightStart,
			"start_time": nightStart,
			"end_time":   nightStart.Add(24 * time.Hour),
		})

	// 2. 推进时钟 +45 分钟 (20:45 CST，已超过 30 分钟确认窗，但仍在 24h 破窗随访有效期内)
	service.DefaultAccessEngine.SetClock(func() time.Time { return nightStart.Add(45 * time.Minute) })

	// 2a. GET /api/v1/medical-records/:id 必须 200 OK（不得被 403 PENDING_CONFIRM 死锁）
	reqDetail := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-records/%d", rec.ID), nil)
	reqDetail.Header.Set("Authorization", docAuth)
	wDetail := httptest.NewRecorder()
	r.ServeHTTP(wDetail, reqDetail)
	if wDetail.Code != http.StatusOK {
		t.Fatalf("【DOC-01】夜间破窗 45 分钟后调阅详情预期 200 OK，实际 status=%d body=%s", wDetail.Code, wDetail.Body.String())
	}

	// 2b. GET /api/v1/medical-records/:id/download 必须 200 OK
	reqDL := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-records/%d/download", rec.ID), nil)
	reqDL.Header.Set("Authorization", docAuth)
	wDL := httptest.NewRecorder()
	r.ServeHTTP(wDL, reqDL)
	if wDL.Code != http.StatusOK {
		t.Fatalf("【DOC-01】夜间破窗 45 分钟后下载 PDF 凭据预期 200 OK，实际 status=%d body=%s", wDL.Code, wDL.Body.String())
	}
	if !strings.Contains(wDL.Header().Get("Content-Type"), "application/pdf") {
		t.Fatalf("下载响应 Content-Type 应为 application/pdf，实际=%s", wDL.Header().Get("Content-Type"))
	}
}

func TestBreakGlassFollowup_AllowedUnderFrequencyRule(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()
	loc := shanghaiTestLoc()
	dayStart := time.Date(2026, 6, 15, 14, 0, 0, 0, loc)

	pat := model.User{
		UserNo:   fmt.Sprintf("PAT_BG2_%d", ts),
		Username: fmt.Sprintf("pat_bg2_%d", ts),
		RealName: "高频随访患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	docOwner := model.User{
		UserNo:     fmt.Sprintf("DOC_BG2O_%d", ts),
		Username:   fmt.Sprintf("doc_bg2o_%d", ts),
		RealName:   "主治医师",
		Role:       "doctor",
		HospitalID: 1,
		Status:     "NORMAL",
	}
	docExt := model.User{
		UserNo:     fmt.Sprintf("DOC_BG2E_%d", ts),
		Username:   fmt.Sprintf("doc_bg2e_%d", ts),
		RealName:   "跨院急诊医生",
		Role:       "doctor",
		HospitalID: 2,
		Status:     "NORMAL",
	}
	for _, u := range []*model.User{&pat, &docOwner, &docExt} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user failed: %v", err)
		}
	}

	rec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_BG2_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       docOwner.ID,
		HospitalID:     1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		Diagnosis:      "室性心动过速（白天高频破窗随访明文）",
		Status:         "COMPLETED",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create record failed: %v", err)
	}

	t.Cleanup(func() {
		service.DefaultAccessEngine.SetClock(nil)
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.EmergencyAccessEvent{})
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Where("user_id = ?", docExt.ID).Delete(&model.AuditLog{})
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&docOwner)
		repository.DB.Unscoped().Delete(&docExt)
	})

	service.DefaultAccessEngine.SetClock(func() time.Time { return dayStart })
	docAuth := authHeader(t, &docExt)

	bgBody := fmt.Sprintf(`{"record_id":%d,"emergency_reason":"CRITICAL","description":"患者突发持续室性心动过速生命体征不稳需立即破窗查明病史","doctor_confirmed":true}`, rec.ID)
	reqBG := httptest.NewRequest(http.MethodPost, "/api/v1/access/break-glass", strings.NewReader(bgBody))
	reqBG.Header.Set("Content-Type", "application/json")
	reqBG.Header.Set("Authorization", docAuth)
	wBG := httptest.NewRecorder()
	r.ServeHTTP(wBG, reqBG)
	if wBG.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/access/break-glass failed: status=%d body=%s", wBG.Code, wBG.Body.String())
	}

	repository.DB.Model(&model.EmergencyAccessEvent{}).
		Where("doctor_id = ? AND record_id = ?", docExt.ID, rec.ID).
		Update("created_at", dayStart)
	repository.DB.Model(&model.Authorization{}).
		Where("patient_id = ? AND auth_target_id = ? AND record_id = ?", pat.ID, docExt.ID, rec.ID).
		Updates(map[string]interface{}{
			"created_at": dayStart,
			"start_time": dayStart,
			"end_time":   dayStart.Add(24 * time.Hour),
		})

	// 5 分钟内连续记录 3 次独立调阅（间隔 >30s 避免子资源去重），触发 RULE-F1 (+25) + RULE-D1 (+15) = 40 (MEDIUM)
	for i := 1; i <= 3; i++ {
		hitTime := dayStart.Add(time.Duration(i) * time.Minute)
		service.DefaultAccessEngine.SetClock(func() time.Time { return hitTime })
		service.DefaultAccessEngine.RecordSuccessfulAccess(docExt.ID, pat.ID)
	}
	service.DefaultAccessEngine.SetClock(func() time.Time { return dayStart.Add(4 * time.Minute) })

	reqDetail := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-records/%d", rec.ID), nil)
	reqDetail.Header.Set("Authorization", docAuth)
	wDetail := httptest.NewRecorder()
	r.ServeHTTP(wDetail, reqDetail)
	if wDetail.Code != http.StatusOK {
		t.Fatalf("【DOC-01】白天触发 RULE-F1 后调阅已破窗记录预期 200 OK，实际 status=%d body=%s", wDetail.Code, wDetail.Body.String())
	}
}

func TestBreakGlassFollowup_BlockedWhenHighRiskOnBothListAndDetail(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()
	loc := shanghaiTestLoc()
	nightNow := time.Date(2026, 6, 15, 20, 30, 0, 0, loc)

	pat := model.User{
		UserNo:   fmt.Sprintf("PAT_BG3_%d", ts),
		Username: fmt.Sprintf("pat_bg3_%d", ts),
		RealName: "高危拦截患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	docOwner := model.User{
		UserNo:     fmt.Sprintf("DOC_BG3O_%d", ts),
		Username:   fmt.Sprintf("doc_bg3o_%d", ts),
		RealName:   "本院接诊医师",
		Role:       "doctor",
		HospitalID: 1,
		Status:     "NORMAL",
	}
	docHighRisk := model.User{
		UserNo:     fmt.Sprintf("DOC_BG3H_%d", ts),
		Username:   fmt.Sprintf("doc_bg3h_%d", ts),
		RealName:   "高危异常外院医生",
		Role:       "doctor",
		HospitalID: 2,
		Status:     "NORMAL",
	}
	for _, u := range []*model.User{&pat, &docOwner, &docHighRisk} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user failed: %v", err)
		}
	}

	secretDiag := fmt.Sprintf("绝密肿瘤诊断明文_%d", ts)
	rec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_BG3_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       docOwner.ID,
		HospitalID:     1,
		DepartmentName: "肿瘤科",
		DataType:       "EMR",
		Diagnosis:      secretDiag,
		Status:         "COMPLETED",
		CreatedAt:      time.Now(),
	}
	recOther := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_BG3_OTHER_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       docOwner.ID,
		HospitalID:     1,
		DepartmentName: "肿瘤科",
		DataType:       "EMR",
		Diagnosis:      "历史违规关联病历",
		Status:         "COMPLETED",
		CreatedAt:      time.Now(),
	}
	for _, m := range []*model.MedicalRecord{&rec, &recOther} {
		if err := repository.DB.Create(m).Error; err != nil {
			t.Fatalf("create record failed: %v", err)
		}
	}

	// 1. 构造 30 天内历史违规裁定 -> 触发 RULE-H1 (+35)
	// 叠加跨院 RULE-D1 (+15) + 夜间 RULE-T1 (+20) = 70 >= 60 (HIGH)
	pastViolation := model.EmergencyAccessEvent{
		EventNo:         fmt.Sprintf("EMG_VIO_BG3_%d", ts),
		DoctorID:        docHighRisk.ID,
		PatientID:       pat.ID,
		RecordID:        recOther.ID,
		EmergencyReason: "OTHER",
		Description:     "历史违规破窗事件",
		AuditStatus:     "CLOSED_VIOLATION",
		PatientFeedback: "OBJECTED",
		CreatedAt:       time.Now().Add(-48 * time.Hour),
	}
	// 2. 构造针对 rec 的 24h 活跃破窗事件与伴生授权
	activeEmg := model.EmergencyAccessEvent{
		EventNo:         fmt.Sprintf("EMG_ACT_BG3_%d", ts),
		DoctorID:        docHighRisk.ID,
		PatientID:       pat.ID,
		RecordID:        rec.ID,
		EmergencyReason: "RESCUE",
		Description:     "当前活跃破窗测试事件记录",
		AuditStatus:     "PENDING_AUDIT",
		PatientFeedback: "PENDING",
		CreatedAt:       nightNow.Add(-1 * time.Hour),
	}
	activeAuth := model.Authorization{
		AuthNo:         fmt.Sprintf("AUTH_EMG_BG3_%d", ts),
		PatientID:      pat.ID,
		RecordID:       rec.ID,
		ScopeType:      "SINGLE",
		AuthTargetType: "DOCTOR",
		AuthTargetID:   docHighRisk.ID,
		Status:         "ACTIVE",
		StartTime:      nightNow.Add(-1 * time.Hour),
		EndTime:        nightNow.Add(23 * time.Hour),
		CreatedAt:      nightNow.Add(-1 * time.Hour),
	}
	if err := repository.DB.Create(&pastViolation).Error; err != nil {
		t.Fatalf("create pastViolation failed: %v", err)
	}
	if err := repository.DB.Create(&activeEmg).Error; err != nil {
		t.Fatalf("create activeEmg failed: %v", err)
	}
	if err := repository.DB.Create(&activeAuth).Error; err != nil {
		t.Fatalf("create activeAuth failed: %v", err)
	}

	t.Cleanup(func() {
		service.DefaultAccessEngine.SetClock(nil)
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.EmergencyAccessEvent{})
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Where("user_id = ?", docHighRisk.ID).Delete(&model.AuditLog{})
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&recOther)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&docOwner)
		repository.DB.Unscoped().Delete(&docHighRisk)
	})

	service.DefaultAccessEngine.SetClock(func() time.Time { return nightNow })
	docAuth := authHeader(t, &docHighRisk)

	// 3a. 详情接口必须 403 拦截
	reqDetail := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-records/%d", rec.ID), nil)
	reqDetail.Header.Set("Authorization", docAuth)
	wDetail := httptest.NewRecorder()
	r.ServeHTTP(wDetail, reqDetail)
	if wDetail.Code != http.StatusForbidden {
		t.Fatalf("【DOC-01】HIGH 风险异常医生详情接口应返回 403，实际 status=%d body=%s", wDetail.Code, wDetail.Body.String())
	}

	// 3b. 列表接口必须同步拦截并脱敏，严禁返回 has_access=true 或诊断明文
	reqList := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-records?patient_id=%d", pat.ID), nil)
	reqList.Header.Set("Authorization", docAuth)
	wList := httptest.NewRecorder()
	r.ServeHTTP(wList, reqList)
	if wList.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/medical-records failed: status=%d body=%s", wList.Code, wList.Body.String())
	}
	if strings.Contains(wList.Body.String(), secretDiag) {
		t.Fatalf("【DOC-01】HIGH 风险异常医生在列表接口泄露了 BREAK_GLASS 病历明文！body=%s", wList.Body.String())
	}

	var resp struct {
		Code int `json:"code"`
		Data []struct {
			ID         uint64 `json:"id"`
			HasAccess  bool   `json:"has_access"`
			AccessType string `json:"access_type"`
			Diagnosis  string `json:"diagnosis"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wList.Body.Bytes(), &resp); err != nil {
		t.Fatalf("parse list response failed: %v", err)
	}
	found := false
	for _, item := range resp.Data {
		if item.ID == rec.ID {
			found = true
			if item.HasAccess {
				t.Fatalf("【DOC-01】HIGH 风险下列表不应返回 has_access=true（当前 access_type=%s diagnosis=%s）", item.AccessType, item.Diagnosis)
			}
		}
	}
	if !found {
		t.Fatalf("列表响应未找到目标病历 rec.ID=%d", rec.ID)
	}
}

func TestBreakGlassFollowup_TerminatedImmediatelyAfterRevokingAuthEmgOrSettingPrivate(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()
	now := time.Now()
	service.DefaultAccessEngine.SetClock(func() time.Time { return now })
	t.Cleanup(func() { service.DefaultAccessEngine.SetClock(time.Now) })

	pat := model.User{UserNo: fmt.Sprintf("PAT_P4_%d", ts), Username: fmt.Sprintf("pat_p4_%d", ts), RealName: "破窗终止患者", Role: "patient", Status: "NORMAL"}
	docOwn := model.User{UserNo: fmt.Sprintf("DOC_P4O_%d", ts), Username: fmt.Sprintf("doc_p4o_%d", ts), RealName: "本院医生", Role: "doctor", HospitalID: 1, Status: "NORMAL"}
	docExt := model.User{UserNo: fmt.Sprintf("DOC_P4E_%d", ts), Username: fmt.Sprintf("doc_p4e_%d", ts), RealName: "外院急救医生", Role: "doctor", HospitalID: 2, Status: "NORMAL"}
	for _, u := range []*model.User{&pat, &docOwn, &docExt} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user failed: %v", err)
		}
	}
	rec1 := model.MedicalRecord{RecordNo: fmt.Sprintf("REC_P4A_%d", ts), PatientID: pat.ID, DoctorID: docOwn.ID, HospitalID: 1, Diagnosis: "病例A", Status: "COMPLETED", CreatedAt: now}
	rec2 := model.MedicalRecord{RecordNo: fmt.Sprintf("REC_P4B_%d", ts), PatientID: pat.ID, DoctorID: docOwn.ID, HospitalID: 1, Diagnosis: "病例B", Status: "COMPLETED", CreatedAt: now}
	if err := repository.DB.Create(&rec1).Error; err != nil {
		t.Fatalf("create rec1 failed: %v", err)
	}
	if err := repository.DB.Create(&rec2).Error; err != nil {
		t.Fatalf("create rec2 failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.EmergencyAccessEvent{})
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Where("user_id IN ?", []uint64{pat.ID, docExt.ID}).Delete(&model.AuditLog{})
		repository.DB.Unscoped().Delete(&rec1)
		repository.DB.Unscoped().Delete(&rec2)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&docOwn)
		repository.DB.Unscoped().Delete(&docExt)
	})

	// 1. Revoking AUTH_EMG* immediately terminates 24h follow-up on rec1
	if _, err := service.DefaultEmergencyService.SubmitEmergencyAccessWithBatch(docExt.ID, rec1.ID, "SHOCK", "急危重症抢救需调阅病历A", true, fmt.Sprintf("BATCH_%d", ts)); err != nil {
		t.Fatalf("break-glass rec1 failed: %v", err)
	}
	if _, err := service.DefaultEmergencyService.SubmitEmergencyAccessWithBatch(docExt.ID, rec2.ID, "SHOCK", "急危重症抢救需调阅病历B", true, fmt.Sprintf("BATCH_%d", ts)); err != nil {
		t.Fatalf("break-glass rec2 failed: %v", err)
	}
	var emgAuth1 model.Authorization
	if err := repository.DB.Where("patient_id = ? AND auth_target_id = ? AND record_id = ? AND auth_no LIKE 'AUTH_EMG%'", pat.ID, docExt.ID, rec1.ID).First(&emgAuth1).Error; err != nil {
		t.Fatalf("find AUTH_EMG for rec1 failed: %v", err)
	}
	patAuth := authHeader(t, &pat)
	reqRev := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/v1/authorizations/%d", emgAuth1.ID), nil)
	reqRev.Header.Set("Authorization", patAuth)
	wRev := httptest.NewRecorder()
	r.ServeHTTP(wRev, reqRev)
	if wRev.Code != http.StatusOK {
		t.Fatalf("revoke AUTH_EMG1 expected 200, got %d: %s", wRev.Code, wRev.Body.String())
	}
	if dec, _ := service.DefaultAccessEngine.Evaluate(service.AccessRequest{UserID: docExt.ID, Role: "doctor", PatientID: pat.ID, RecordID: rec1.ID, Action: "READ"}); dec.Allowed {
		t.Fatalf("PAT-04 expected rec1 denied immediately after revoking AUTH_EMG*")
	}

	// 2. Setting SINGLE PRIVATE after break-glass immediately blocks rec2 follow-up
	// Ensure private lock CreatedAt is strictly after emg event CreatedAt
	repository.DB.Model(&model.EmergencyAccessEvent{}).Where("record_id = ?", rec2.ID).Update("created_at", now.Add(-2*time.Minute))
	if _, err := service.DefaultAccessPolicyService.SetRecordAccessPolicy(context.Background(), pat.ID, &rec2, service.SetRecordAccessPolicyInput{
		RecordID: rec2.ID, PolicyType: "PRIVATE", Days: 30,
	}); err != nil {
		t.Fatalf("set PRIVATE on rec2 failed: %v", err)
	}
	if dec, _ := service.DefaultAccessEngine.Evaluate(service.AccessRequest{UserID: docExt.ID, Role: "doctor", PatientID: pat.ID, RecordID: rec2.ID, Action: "READ"}); dec.Allowed {
		t.Fatalf("PAT-04 expected rec2 denied immediately after setting newer SINGLE PRIVATE lock")
	}
}

func TestBatchBreakGlass_ObjectingOneCascadesSiblingEvents(t *testing.T) {
	_ = initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()
	now := time.Now()
	batchNo := fmt.Sprintf("BG-CASC-%d", ts)

	pat := model.User{UserNo: fmt.Sprintf("PAT_BC_%d", ts), Username: fmt.Sprintf("pat_bc_%d", ts), RealName: "级联异议患者", Role: "patient", Status: "NORMAL"}
	docOwn := model.User{UserNo: fmt.Sprintf("DOC_BCO_%d", ts), Username: fmt.Sprintf("doc_bco_%d", ts), RealName: "本院医生", Role: "doctor", HospitalID: 1, Status: "NORMAL"}
	docExt := model.User{UserNo: fmt.Sprintf("DOC_BCE_%d", ts), Username: fmt.Sprintf("doc_bce_%d", ts), RealName: "外院医生", Role: "doctor", HospitalID: 2, Status: "NORMAL"}
	for _, u := range []*model.User{&pat, &docOwn, &docExt} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user failed: %v", err)
		}
	}
	rec1 := model.MedicalRecord{RecordNo: fmt.Sprintf("REC_BCA_%d", ts), PatientID: pat.ID, DoctorID: docOwn.ID, HospitalID: 1, Diagnosis: "病例1", Status: "COMPLETED", CreatedAt: now}
	rec2 := model.MedicalRecord{RecordNo: fmt.Sprintf("REC_BCB_%d", ts), PatientID: pat.ID, DoctorID: docOwn.ID, HospitalID: 1, Diagnosis: "病例2", Status: "COMPLETED", CreatedAt: now}
	repository.DB.Create(&rec1)
	repository.DB.Create(&rec2)
	t.Cleanup(func() {
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.EmergencyAccessEvent{})
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Unscoped().Delete(&rec1)
		repository.DB.Unscoped().Delete(&rec2)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&docOwn)
		repository.DB.Unscoped().Delete(&docExt)
	})

	ev1, err := service.DefaultEmergencyService.SubmitEmergencyAccessWithBatch(docExt.ID, rec1.ID, "SHOCK", "急诊抢救批量破窗说明1", true, batchNo)
	if err != nil {
		t.Fatalf("ev1 failed: %v", err)
	}
	ev2, err := service.DefaultEmergencyService.SubmitEmergencyAccessWithBatch(docExt.ID, rec2.ID, "SHOCK", "急诊抢救批量破窗说明2", true, batchNo)
	if err != nil {
		t.Fatalf("ev2 failed: %v", err)
	}

	if err := service.DefaultEmergencyService.SubmitPatientFeedback(pat.ID, ev1.EventNo, "OBJECTED", "整批异议申诉"); err != nil {
		t.Fatalf("SubmitPatientFeedback OBJECTED failed: %v", err)
	}
	var refreshed2 model.EmergencyAccessEvent
	repository.DB.Where("event_no = ?", ev2.EventNo).First(&refreshed2)
	if refreshed2.PatientFeedback != "OBJECTED" {
		t.Fatalf("PAT-04 expected sibling event %s cascaded to OBJECTED, got %s", ev2.EventNo, refreshed2.PatientFeedback)
	}
	var activeEmgCnt int64
	repository.DB.Model(&model.Authorization{}).
		Where("patient_id = ? AND auth_target_id = ? AND auth_no LIKE 'AUTH_EMG%' AND status = 'ACTIVE'", pat.ID, docExt.ID).
		Count(&activeEmgCnt)
	if activeEmgCnt != 0 {
		t.Fatalf("PAT-04 expected all sibling AUTH_EMG* revoked, still active=%d", activeEmgCnt)
	}
}
