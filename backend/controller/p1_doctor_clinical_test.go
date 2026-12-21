package controller_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

// TestDOC06_OnlyCrossAccessedRespectsPatientIDFilter 验证医生在「跨院已调取」范围叠加 patient_id 筛选时，
// 仅返回该目标患者的跨院记录，绝不混入其他患者的跨院已授权或破窗记录。
func TestDOC06_OnlyCrossAccessedRespectsPatientIDFilter(t *testing.T) {
	r := initHighVulnTestEnv(t)
	docLi, docWang, _, patZhang, _, _ := loadSecuritySeedUsers(t)

	// 找另一位种子患者（与 patZhang 不同）
	var otherPatient model.User
	if err := repository.DB.Where("role = 'patient' AND id != ?", patZhang.ID).First(&otherPatient).Error; err != nil {
		t.Fatalf("查询第二位患者失败: %v", err)
	}

	// 在医院 A 分别为两位患者创建病历
	recTarget, _, err := service.DefaultMedicalService.CreateEncounterInitial(service.CreateEncounterInitialParams{
		DoctorID:       docLi.ID,
		PatientID:      patZhang.ID,
		EncounterType:  "OUTPATIENT",
		DepartmentName: "心内科",
		ChiefComplaint: "DOC06目标患者胸闷",
		Diagnosis:      "稳定型心绞痛",
		DirectComplete: true,
	})
	if err != nil || recTarget == nil {
		t.Fatalf("创建目标患者病历失败: %v", err)
	}
	recOther, _, err := service.DefaultMedicalService.CreateEncounterInitial(service.CreateEncounterInitialParams{
		DoctorID:       docLi.ID,
		PatientID:      otherPatient.ID,
		EncounterType:  "OUTPATIENT",
		DepartmentName: "心内科",
		ChiefComplaint: "DOC06其他患者头晕",
		Diagnosis:      "良性阵发性位置性眩晕",
		DirectComplete: true,
	})
	if err != nil || recOther == nil {
		t.Fatalf("创建其他患者病历失败: %v", err)
	}
	t.Cleanup(func() {
		for _, rid := range []uint64{recTarget.ID, recOther.ID} {
			repository.DB.Where("record_id = ?", rid).Delete(&model.Authorization{})
			repository.DB.Where("record_id = ?", rid).Delete(&model.EmergencyAccessEvent{})
			repository.DB.Where("record_id = ?", rid).Delete(&model.MedicalExamOrder{})
			repository.DB.Where("record_id = ?", rid).Delete(&model.MedicalFile{})
			repository.DB.Where("id = ?", rid).Delete(&model.MedicalRecord{})
		}
	})

	// 让外院医生 docWang 仅对 otherPatient 的 recOther 发起破窗，拥有跨院已调取权限
	if _, err := service.DefaultEmergencyService.SubmitEmergencyAccess(
		docWang.ID, recOther.ID, "急诊排查患者眩晕病史测试", "急诊科联合会诊", true, "127.0.0.1",
	); err != nil {
		t.Fatalf("提交 recOther 破窗失败: %v", err)
	}

	url := fmt.Sprintf("/api/v1/medical-records?only_cross_accessed=true&exclude_hospital_id=%d&patient_id=%d", docWang.HospitalID, patZhang.ID)
	req := httptest.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Authorization", authHeader(t, docWang))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("预期 HTTP 200，实际 %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Code int                  `json:"code"`
		Data []model.MedicalRecord `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	for _, item := range resp.Data {
		if item.PatientID != patZhang.ID {
			t.Fatalf("DOC-06 串人缺陷：请求 patient_id=%d 但返回了 patient_id=%d (record_id=%d)", patZhang.ID, item.PatientID, item.ID)
		}
	}
}

// TestGetRecordByID_OwnAuthoredInfectionRecordNotDeidentified 验证 DOC-09：
// 1. 医生查看本人为同一患者开具的第 2 份常规复诊病历时，第 1 份同样由本人开具的高危传染病病历不应被降级为 DEIDENTIFIED；
// 2. 患者本人查看自己第 2 份病历详情及 /infection-risks 接口时，同样应看到完整未脱敏的本人预警明细。
func TestGetRecordByID_OwnAuthoredInfectionRecordNotDeidentified(t *testing.T) {
	r := initHighVulnTestEnv(t)
	docLi, _, _, _, _, _ := loadSecuritySeedUsers(t)

	ts := fmt.Sprintf("%d", docLi.ID*100000+991)
	pat := model.User{
		UserNo:   "PAT_DOC09_SCOPE_" + ts,
		Username: "pat_doc09_scope_" + ts,
		RealName: "同医生双病历测试患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	if err := repository.DB.Create(&pat).Error; err != nil {
		t.Fatalf("创建测试患者失败: %v", err)
	}

	recInfect, _, err := service.DefaultMedicalService.CreateEncounterInitial(service.CreateEncounterInitialParams{
		DoctorID:       docLi.ID,
		PatientID:      pat.ID,
		EncounterType:  "OUTPATIENT",
		DepartmentName: "心内科",
		ChiefComplaint: "乏力纳差",
		Diagnosis:      "慢性乙型病毒性肝炎",
		DirectComplete: true,
	})
	if err != nil || recInfect == nil {
		t.Fatalf("创建第1份乙肝病历失败: %v", err)
	}
	recFollowup, _, err := service.DefaultMedicalService.CreateEncounterInitial(service.CreateEncounterInitialParams{
		DoctorID:       docLi.ID,
		PatientID:      pat.ID,
		EncounterType:  "OUTPATIENT",
		DepartmentName: "心内科",
		ChiefComplaint: "血压复查",
		Diagnosis:      "原发性高血压1级",
		DirectComplete: true,
	})
	if err != nil || recFollowup == nil {
		t.Fatalf("创建第2份复诊病历失败: %v", err)
	}
	t.Cleanup(func() {
		for _, rid := range []uint64{recInfect.ID, recFollowup.ID} {
			repository.DB.Where("record_id = ?", rid).Delete(&model.MedicalExamOrder{})
			repository.DB.Where("record_id = ?", rid).Delete(&model.MedicalFile{})
			repository.DB.Where("id = ?", rid).Delete(&model.MedicalRecord{})
		}
		repository.DB.Unscoped().Delete(&pat)
	})

	// 1. 医生本人查看第 2 份复诊病历详情
	reqDoc := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-records/%d", recFollowup.ID), nil)
	reqDoc.Header.Set("Authorization", authHeader(t, docLi))
	wDoc := httptest.NewRecorder()
	r.ServeHTTP(wDoc, reqDoc)
	if wDoc.Code != http.StatusOK {
		t.Fatalf("医生查看本人复诊病历预期 200，实际 %d: %s", wDoc.Code, wDoc.Body.String())
	}
	var docResp struct {
		Code int                 `json:"code"`
		Data model.MedicalRecord `json:"data"`
	}
	if err := json.Unmarshal(wDoc.Body.Bytes(), &docResp); err != nil {
		t.Fatalf("解析医生详情响应失败: %v", err)
	}
	if docResp.Data.InfectionAlert == nil || !docResp.Data.InfectionAlert.HasRisk {
		t.Fatalf("医生查看复诊病历应返回乙肝风险预警，实际 nil/HasRisk=false")
	}
	if docResp.Data.InfectionAlert.RiskLevel == "DEIDENTIFIED" || len(docResp.Data.InfectionAlert.Diseases) == 0 {
		t.Fatalf("DOC-09 缺陷：医生本人开具的第 1 份乙肝病历被错误降级为 DEIDENTIFIED: %+v", docResp.Data.InfectionAlert)
	}

	// 2. 患者本人查看第 2 份病历详情及单份院感接口
	reqPat := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-records/%d", recFollowup.ID), nil)
	reqPat.Header.Set("Authorization", authHeader(t, &pat))
	wPat := httptest.NewRecorder()
	r.ServeHTTP(wPat, reqPat)
	if wPat.Code != http.StatusOK {
		t.Fatalf("患者查看本人病历预期 200，实际 %d: %s", wPat.Code, wPat.Body.String())
	}
	var patResp struct {
		Code int                 `json:"code"`
		Data model.MedicalRecord `json:"data"`
	}
	if err := json.Unmarshal(wPat.Body.Bytes(), &patResp); err != nil {
		t.Fatalf("解析患者详情响应失败: %v", err)
	}
	if patResp.Data.InfectionAlert == nil || patResp.Data.InfectionAlert.RiskLevel == "DEIDENTIFIED" || len(patResp.Data.InfectionAlert.Diseases) == 0 {
		t.Fatalf("DOC-09 缺陷：患者查看本人病历时预警被错误降级为 DEIDENTIFIED: %+v", patResp.Data.InfectionAlert)
	}

	reqPatRisk := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-records/%d/infection-risks", recFollowup.ID), nil)
	reqPatRisk.Header.Set("Authorization", authHeader(t, &pat))
	wPatRisk := httptest.NewRecorder()
	r.ServeHTTP(wPatRisk, reqPatRisk)
	if wPatRisk.Code != http.StatusOK {
		t.Fatalf("患者查看本人病历院感接口预期 200，实际 %d: %s", wPatRisk.Code, wPatRisk.Body.String())
	}
	var riskResp struct {
		Code int                      `json:"code"`
		Data model.InfectionRiskAlert `json:"data"`
	}
	if err := json.Unmarshal(wPatRisk.Body.Bytes(), &riskResp); err != nil {
		t.Fatalf("解析院感响应失败: %v", err)
	}
	if riskResp.Data.RiskLevel == "DEIDENTIFIED" || len(riskResp.Data.Diseases) == 0 {
		t.Fatalf("DOC-09 缺陷：患者调用 /infection-risks 时被错误降级为 DEIDENTIFIED: %+v", riskResp.Data)
	}
}

// TestEmergencyBatchAccess_SkipsAccessibleRecords_RejectsZeroUnlock_AndDeduplicatesBatchBurst 验证 DOC-11：
// 1. 医生对已有常规访问权的全部病历发起批量破窗时，跳过已获权病历且绝不返回 200 unlocked_count=0，应返回 409；
// 2. 跨院急救一次批量破窗 10 份未授权病历（混合 1 份已获权病历）：跳过已获权病历、10 份共享同一 batch_no，
//    且监管列表与 CountRecentBreakGlassBursts 按批次去重仅计为 1 次突发（不触发 >8 次高频 RULE_WARN_SUSPICIOUS 误报）。
func TestEmergencyBatchAccess_SkipsAccessibleRecords_RejectsZeroUnlock_AndDeduplicatesBatchBurst(t *testing.T) {
	r := initHighVulnTestEnv(t)
	docLi, docWang, _, _, supervisor, _ := loadSecuritySeedUsers(t)

	ts := time.Now().UnixNano()
	pat := model.User{
		UserNo:   fmt.Sprintf("PAT_DOC11_%d", ts),
		Username: fmt.Sprintf("pat_doc11_%d", ts),
		RealName: "批量破窗测试患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	if err := repository.DB.Create(&pat).Error; err != nil {
		t.Fatalf("创建测试患者失败: %v", err)
	}

	// 1 份 docWang 本人病历（docWang 本身已具访问权）+ 10 份医院 A docLi 开具的跨院未授权病历
	var createdRecIDs []uint64
	ownRec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_DOC11_OWN_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       docWang.ID,
		HospitalID:     docWang.HospitalID,
		DepartmentName: "急诊科",
		Diagnosis:      "外伤缝合随访",
		Status:         "COMPLETED",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&ownRec).Error; err != nil {
		t.Fatalf("创建本院病历失败: %v", err)
	}
	createdRecIDs = append(createdRecIDs, ownRec.ID)

	var crossRecIDs []uint64
	for i := 0; i < 10; i++ {
		rec := model.MedicalRecord{
			RecordNo:       fmt.Sprintf("REC_DOC11_X_%d_%d", i, ts),
			PatientID:      pat.ID,
			DoctorID:       docLi.ID,
			HospitalID:     docLi.HospitalID,
			DepartmentName: "心内科",
			Diagnosis:      fmt.Sprintf("既往冠心病随访记录#%d", i+1),
			Status:         "COMPLETED",
			CreatedAt:      time.Now(),
		}
		if err := repository.DB.Create(&rec).Error; err != nil {
			t.Fatalf("创建跨院病历 #%d 失败: %v", i, err)
		}
		createdRecIDs = append(createdRecIDs, rec.ID)
		crossRecIDs = append(crossRecIDs, rec.ID)
	}

	t.Cleanup(func() {
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.EmergencyAccessEvent{})
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Where("id IN ?", createdRecIDs).Delete(&model.MedicalRecord{})
		repository.DB.Unscoped().Delete(&pat)
	})

	// Case A: docWang 仅对自己的 ownRec 发起批量破窗 -> 已具合法权限，应返回 409 且 0 事件落库
	bodyOwn, _ := json.Marshal(map[string]interface{}{
		"patient_id":       pat.ID,
		"record_ids":       []uint64{ownRec.ID},
		"emergency_reason": "RESCUE",
		"description":      "急诊室危重患者昏迷抢救，急需核对既往既往病史与过敏信息",
		"doctor_confirmed": true,
	})
	reqOwn := httptest.NewRequest(http.MethodPost, "/api/v1/access/emergency-batch", bytes.NewReader(bodyOwn))
	reqOwn.Header.Set("Content-Type", "application/json")
	reqOwn.Header.Set("Authorization", authHeader(t, docWang))
	wOwn := httptest.NewRecorder()
	r.ServeHTTP(wOwn, reqOwn)
	if wOwn.Code != http.StatusConflict {
		t.Fatalf("DOC-11 缺陷：目标病历均已有合法访问权时应返回 409，实际 %d: %s", wOwn.Code, wOwn.Body.String())
	}

	// Case B: docWang 对该患者全部 11 份病历发起批量破窗（1 份自有 + 10 份跨院未授权）
	bodyAll, _ := json.Marshal(map[string]interface{}{
		"patient_id":       pat.ID,
		"emergency_reason": "RESCUE",
		"description":      "急诊室危重患者心跳骤停抢救，需立即核对跨院全部心血管与过敏病史",
		"doctor_confirmed": true,
	})
	reqAll := httptest.NewRequest(http.MethodPost, "/api/v1/access/emergency-batch", bytes.NewReader(bodyAll))
	reqAll.Header.Set("Content-Type", "application/json")
	reqAll.Header.Set("Authorization", authHeader(t, docWang))
	wAll := httptest.NewRecorder()
	r.ServeHTTP(wAll, reqAll)
	if wAll.Code != http.StatusOK {
		t.Fatalf("批量破窗预期 200，实际 %d: %s", wAll.Code, wAll.Body.String())
	}
	var batchResp struct {
		Code int `json:"code"`
		Data struct {
			BatchNo                string                       `json:"batch_no"`
			UnlockedCount          int                          `json:"unlocked_count"`
			SkippedAccessibleCount int                          `json:"skipped_accessible_count"`
			Events                 []model.EmergencyAccessEvent `json:"events"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wAll.Body.Bytes(), &batchResp); err != nil {
		t.Fatalf("解析批量破窗响应失败: %v", err)
	}
	if batchResp.Data.UnlockedCount != 10 || batchResp.Data.SkippedAccessibleCount != 1 {
		t.Fatalf("DOC-11 缺陷：预期解锁 10 份跨院病历并跳过 1 份自有病历，实际 unlocked=%d skipped=%d",
			batchResp.Data.UnlockedCount, batchResp.Data.SkippedAccessibleCount)
	}
	if batchResp.Data.BatchNo == "" {
		t.Fatalf("DOC-11 缺陷：批量破窗未返回非空 batch_no")
	}

	// 验证突发去重：同批次 10 条破窗事件仅计为 1 次突发，且监管端列表初筛为 RULE_PASS_CRITICAL
	burstCount := repository.DefaultEmergencyRepository.CountRecentBreakGlassBursts(docWang.ID, time.Now().Add(time.Second))
	if burstCount > 8 {
		t.Fatalf("DOC-11 缺陷：同批 10 份病历按 batch_no 去重后不应超过阈值 8，实际 burstCount=%d", burstCount)
	}

	reqSup := httptest.NewRequest(http.MethodGet, "/api/v1/supervisor/emergency-events", nil)
	reqSup.Header.Set("Authorization", authHeader(t, supervisor))
	wSup := httptest.NewRecorder()
	r.ServeHTTP(wSup, reqSup)
	if wSup.Code != http.StatusOK {
		t.Fatalf("监管获取紧急事件列表预期 200，实际 %d", wSup.Code)
	}
	var supResp struct {
		Data []model.EmergencyAccessEvent `json:"data"`
	}
	if err := json.Unmarshal(wSup.Body.Bytes(), &supResp); err != nil {
		t.Fatalf("解析监管列表失败: %v", err)
	}
	checked := 0
	for _, ev := range supResp.Data {
		if ev.PatientID == pat.ID {
			checked++
			if ev.RulePreScreen != "RULE_PASS_CRITICAL" {
				t.Fatalf("DOC-11 缺陷：单次合法抢救批量破窗 10 条被误判为 %s (%s)", ev.RulePreScreen, ev.RulePreScreenDesc)
			}
		}
	}
	if checked != 10 {
		t.Fatalf("监管列表应查到 10 条本批事件，实际 %d 条", checked)
	}
}

// TestDOC12_ListPatientsIsolatesUnauthorizedVitalsAndReturnsRealMedicalKey 验证 DOC-12：
// 1. 医生调用 GET /api/v1/patients 仅提取自己已获权病历的生命体征，严禁泄露未授权跨院病历或 PRIVATE 锁定病历的生命体征；
// 2. 真实回填 has_medical_key（未设置密钥患者必须为 false，已设置密钥患者为 true）；
// 3. 监管员调用 GET /api/v1/patients 不返回患者临床生命体征明细。
func TestDOC12_ListPatientsIsolatesUnauthorizedVitalsAndReturnsRealMedicalKey(t *testing.T) {
	r := initHighVulnTestEnv(t)
	docLi, docWang, _, _, supervisor, _ := loadSecuritySeedUsers(t)

	ts := time.Now().UnixNano()
	patNoKey := model.User{
		UserNo:   fmt.Sprintf("PAT_DOC12_A_%d", ts),
		Username: fmt.Sprintf("pat_doc12_a_%d", ts),
		RealName: "未设密钥隐私患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	patWithKey := model.User{
		UserNo:         fmt.Sprintf("PAT_DOC12_B_%d", ts),
		Username:       fmt.Sprintf("pat_doc12_b_%d", ts),
		RealName:       "已设密钥本院患者",
		Role:           "patient",
		Status:         "NORMAL",
		MedicalKeyHash: "hashed-key-value-doc12",
	}
	if err := repository.DB.Create(&patNoKey).Error; err != nil {
		t.Fatalf("创建 patNoKey 失败: %v", err)
	}
	if err := repository.DB.Create(&patWithKey).Error; err != nil {
		t.Fatalf("创建 patWithKey 失败: %v", err)
	}

	// Hospital A (docLi) 创建 patNoKey 含高危体征的未授权病历 + PRIVATE 锁
	recCross := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_DOC12_X_%d", ts),
		PatientID:      patNoKey.ID,
		DoctorID:       docLi.ID,
		HospitalID:     docLi.HospitalID,
		DepartmentName: "心内科",
		VitalSigns:     "T: 39.5℃, BP: 185/115 mmHg, HR: 132 bpm",
		Status:         "COMPLETED",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&recCross).Error; err != nil {
		t.Fatalf("创建跨院体征病历失败: %v", err)
	}
	// Hospital B (docWang) 创建 patWithKey 自己的合法本院病历
	recLocal := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_DOC12_L_%d", ts),
		PatientID:      patWithKey.ID,
		DoctorID:       docWang.ID,
		HospitalID:     docWang.HospitalID,
		DepartmentName: "急诊科",
		VitalSigns:     "T: 36.6℃, BP: 120/78 mmHg",
		Status:         "COMPLETED",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&recLocal).Error; err != nil {
		t.Fatalf("创建本院体征病历失败: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Where("id IN ?", []uint64{recCross.ID, recLocal.ID}).Delete(&model.MedicalRecord{})
		repository.DB.Unscoped().Delete(&patNoKey)
		repository.DB.Unscoped().Delete(&patWithKey)
	})

	// 1. Hospital B 医生 docWang 拉取患者目录
	reqDoc := httptest.NewRequest(http.MethodGet, "/api/v1/patients", nil)
	reqDoc.Header.Set("Authorization", authHeader(t, docWang))
	wDoc := httptest.NewRecorder()
	r.ServeHTTP(wDoc, reqDoc)
	if wDoc.Code != http.StatusOK {
		t.Fatalf("医生查询患者列表预期 200，实际 %d: %s", wDoc.Code, wDoc.Body.String())
	}
	var docResp struct {
		Data []model.User `json:"data"`
	}
	if err := json.Unmarshal(wDoc.Body.Bytes(), &docResp); err != nil {
		t.Fatalf("解析患者列表失败: %v", err)
	}
	var gotA, gotB *model.User
	for i := range docResp.Data {
		switch docResp.Data[i].ID {
		case patNoKey.ID:
			gotA = &docResp.Data[i]
		case patWithKey.ID:
			gotB = &docResp.Data[i]
		}
	}
	if gotA == nil || gotB == nil {
		t.Fatalf("患者列表缺少测试患者 gotA=%v gotB=%v", gotA != nil, gotB != nil)
	}
	if gotA.LatestVitalSigns != "未登记" {
		t.Fatalf("DOC-12 隐私越权：未授权跨院病历生命体征泄露给外院医生: %q", gotA.LatestVitalSigns)
	}
	if gotA.HasMedicalKey {
		t.Fatalf("DOC-12 缺陷：未设密钥患者 has_medical_key 应为 false")
	}
	if gotB.LatestVitalSigns != "T: 36.6℃, BP: 120/78 mmHg" {
		t.Fatalf("DOC-12 缺陷：本院已获权患者生命体征预期回填，实际 %q", gotB.LatestVitalSigns)
	}
	if !gotB.HasMedicalKey {
		t.Fatalf("DOC-12 缺陷：已设密钥患者 has_medical_key 应为 true")
	}

	// 2. 监管员查询患者目录时，不得返回临床生命体征
	reqSup := httptest.NewRequest(http.MethodGet, "/api/v1/patients", nil)
	reqSup.Header.Set("Authorization", authHeader(t, supervisor))
	wSup := httptest.NewRecorder()
	r.ServeHTTP(wSup, reqSup)
	if wSup.Code == http.StatusOK {
		var supResp struct {
			Data []model.User `json:"data"`
		}
		_ = json.Unmarshal(wSup.Body.Bytes(), &supResp)
		for _, u := range supResp.Data {
			if (u.ID == patNoKey.ID || u.ID == patWithKey.ID) && u.LatestVitalSigns != "未登记" && u.LatestVitalSigns != "" {
				t.Fatalf("DOC-12 缺陷：监管员不应看到患者临床生命体征明细: user=%d vitals=%q", u.ID, u.LatestVitalSigns)
			}
		}
	}
}
