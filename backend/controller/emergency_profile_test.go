package controller_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/repository"
)

func TestEmergencyProfile_PatientAndDoctorEditTracksLatestEditor(t *testing.T) {
	r, _, docLi, _, _ := initCharEnv(t)

	ts := time.Now().UnixNano()
	pat := model.User{
		UserNo:   fmt.Sprintf("PAT_EMG_%d", ts),
		Username: fmt.Sprintf("pat_emg_%d", ts),
		RealName: "测试急诊患者",
		Role:     "patient",
		Phone:    "13911112222",
		IDCard:   "110101199001012315",
		Status:   "NORMAL",
	}
	if err := repository.DB.Create(&pat).Error; err != nil {
		t.Fatalf("创建测试患者失败: %v", err)
	}
	// 构造 docLi 对 pat 的合法本院接诊记录以满足决策 2 医患关系准入条件
	docRec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_EMG_REL_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       docLi.ID,
		HospitalID:     docLi.HospitalID,
		DepartmentID:   docLi.DepartmentID,
		DepartmentName: "心血管内科",
		DataType:       "EMR",
		Diagnosis:      "急诊留观建档",
		Status:         "COMPLETED",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&docRec).Error; err != nil {
		t.Fatalf("创建测试接诊记录失败: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&docRec)
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.PatientEmergencyProfile{})
		repository.DB.Unscoped().Where("target_id = ? AND operation_type = 'UPDATE_EMERGENCY_PROFILE'", pat.UserNo).Delete(&model.AuditLog{})
		repository.DB.Unscoped().Delete(&pat)
	})

	// 1. 患者本人维护急救档案（明确否认过敏 -> has_allergies 必须为 false）
	patPayload := `{
		"blood_type": "O型 Rh+",
		"allergies": "无已知药物过敏史",
		"chronic_diseases": "支气管哮喘",
		"emergency_contact": "测试家属",
		"emergency_phone": "13811112222"
	}`
	reqPat := httptest.NewRequest(http.MethodPut, "/api/v1/auth/emergency-profile", bytes.NewBufferString(patPayload))
	reqPat.Header.Set("Content-Type", "application/json")
	reqPat.Header.Set("Authorization", authHeader(t, &pat))
	wPat := httptest.NewRecorder()
	r.ServeHTTP(wPat, reqPat)
	if wPat.Code != http.StatusOK {
		t.Fatalf("患者更新本人急救档案预期 200，实际 %d: %s", wPat.Code, wPat.Body.String())
	}
	var patResp struct {
		Code int        `json:"code"`
		Data model.User `json:"data"`
	}
	if err := json.Unmarshal(wPat.Body.Bytes(), &patResp); err != nil {
		t.Fatalf("解析患者响应失败: %v", err)
	}
	if patResp.Data.BloodType != "O型 Rh+" || patResp.Data.Allergies != "无已知药物过敏史" || patResp.Data.HasAllergies {
		t.Fatalf("患者档案字段或三态过敏判定错误: blood=%q allergies=%q has=%v",
			patResp.Data.BloodType, patResp.Data.Allergies, patResp.Data.HasAllergies)
	}
	if patResp.Data.EmergencyProfileEditor == nil || patResp.Data.EmergencyProfileEditor.Role != "patient" || patResp.Data.EmergencyProfileEditor.Name != pat.RealName {
		t.Fatalf("最新编辑人应为患者本人，实际: %+v", patResp.Data.EmergencyProfileEditor)
	}

	// 2. 医生核验更新同一患者急救档案（填写真实过敏 -> has_allergies 必须为 true，最新编辑人覆盖为医生完整身份）
	docPayload := `{
		"blood_type": "O型 Rh+",
		"allergies": "青霉素类（皮疹）",
		"chronic_diseases": "支气管哮喘、原发性高血压",
		"emergency_contact": "测试家属",
		"emergency_phone": "13811112222"
	}`
	reqDoc := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/patients/%d/emergency-profile", pat.ID), bytes.NewBufferString(docPayload))
	reqDoc.Header.Set("Content-Type", "application/json")
	reqDoc.Header.Set("Authorization", authHeader(t, docLi))
	wDoc := httptest.NewRecorder()
	r.ServeHTTP(wDoc, reqDoc)
	if wDoc.Code != http.StatusOK {
		t.Fatalf("医生更新患者急救档案预期 200，实际 %d: %s", wDoc.Code, wDoc.Body.String())
	}
	var docResp struct {
		Code int        `json:"code"`
		Data model.User `json:"data"`
	}
	if err := json.Unmarshal(wDoc.Body.Bytes(), &docResp); err != nil {
		t.Fatalf("解析医生响应失败: %v", err)
	}
	if !docResp.Data.HasAllergies || docResp.Data.Allergies != "青霉素类（皮疹）" {
		t.Fatalf("医生更新后过敏史判定异常: allergies=%q has=%v", docResp.Data.Allergies, docResp.Data.HasAllergies)
	}
	ed := docResp.Data.EmergencyProfileEditor
	if ed == nil || ed.Role != "doctor" || ed.UserID != docLi.ID || ed.Name != docLi.RealName || ed.Hospital == "" || ed.UpdatedAt == "" {
		t.Fatalf("最新编辑人未正确切换为医生完整身份快照: %+v", ed)
	}
	if docResp.Data.EmergencyPhone != "13811112222" {
		t.Fatalf("急诊联系电话应保持明文便于直拨，实际: %q", docResp.Data.EmergencyPhone)
	}

	// 3. 确认已写入审计日志
	var auditCount int64
	repository.DB.Model(&model.AuditLog{}).
		Where("target_id = ? AND operation_type = 'UPDATE_EMERGENCY_PROFILE'", pat.UserNo).
		Count(&auditCount)
	if auditCount < 2 {
		t.Fatalf("期望至少 2 条 UPDATE_EMERGENCY_PROFILE 审计日志，实际 %d", auditCount)
	}
}

func TestEmergencyProfile_RBACAndDOC12DerivedPrivacy(t *testing.T) {
	r, _, docLi, _, supZhao := initCharEnv(t)
	docWang, _ := repository.DefaultUserRepository.FindByUsername("doc_wang")
	if docWang == nil {
		t.Fatalf("缺少测试医生 doc_wang")
	}

	ts := time.Now().UnixNano()
	pat := model.User{
		UserNo:   fmt.Sprintf("PAT_PRIV_%d", ts),
		Username: fmt.Sprintf("pat_priv_%d", ts),
		RealName: "隐私边界测试患者",
		Role:     "patient",
		Phone:    "13933334444",
		IDCard:   "110101198502022315",
		Status:   "NORMAL",
	}
	if err := repository.DB.Create(&pat).Error; err != nil {
		t.Fatalf("创建患者失败: %v", err)
	}
	rec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_PRIV_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       docLi.ID,
		HospitalID:     docLi.HospitalID,
		DepartmentID:   docLi.DepartmentID,
		DepartmentName: "心血管内科",
		DataType:       "EMR",
		Diagnosis:      "原发性高血压 2 级",
		Symptoms:       "曾服用青霉素后出现全身皮疹",
		VitalSigns:     "BP: 150/95 mmHg",
		Status:         "COMPLETED",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("创建测试病历失败: %v", err)
	}
	profile := model.PatientEmergencyProfile{
		PatientID:        pat.ID,
		BloodType:        "B型 Rh+",
		Allergies:        "",
		ChronicDiseases:  "",
		EmergencyContact: "隐私家属",
		EmergencyPhone:   "13833334444",
		UpdatedByUserID:  docLi.ID,
		UpdatedByName:    docLi.RealName,
		UpdatedByRole:    "doctor",
		UpdatedByTitle:   docLi.Title,
	}
	if err := repository.DefaultEmergencyProfileRepository.Upsert(&profile); err != nil {
		t.Fatalf("写入急救档案失败: %v", err)
	}

	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.PatientEmergencyProfile{})
		repository.DB.Unscoped().Delete(&pat)
	})

	// 1. 监管员 / 患者禁止调用医生端更新接口
	for _, tc := range []struct {
		name string
		user *model.User
	}{
		{"supervisor", supZhao},
		{"patient", &pat},
	} {
		req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/patients/%d/emergency-profile", pat.ID), bytes.NewBufferString(`{"blood_type":"A型"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", authHeader(t, tc.user))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s 调用医生更新急救档案接口预期 403，实际 %d", tc.name, w.Code)
		}
	}

	// 2. 监管员在患者目录中不得看到血型/慢病/编辑人/推导线索
	reqSup := httptest.NewRequest(http.MethodGet, "/api/v1/patients", nil)
	reqSup.Header.Set("Authorization", authHeader(t, supZhao))
	wSup := httptest.NewRecorder()
	r.ServeHTTP(wSup, reqSup)
	var supResp struct {
		Data []model.User `json:"data"`
	}
	_ = json.Unmarshal(wSup.Body.Bytes(), &supResp)
	for _, u := range supResp.Data {
		if u.ID == pat.ID {
			if u.BloodType != "未登记" || u.EmergencyProfileEditor != nil || len(u.DerivedChronicDiseases) > 0 || len(u.DerivedAllergyClues) > 0 {
				t.Fatalf("监管员不应看到急救档案明细与推导线索: %+v", u)
			}
		}
	}

	// 3. 无权跨院医生 docWang 不得从 docLi 的未授权病历中推导慢病/过敏线索
	reqWang := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/patients/%d/emergency-profile", pat.ID), nil)
	reqWang.Header.Set("Authorization", authHeader(t, docWang))
	wWang := httptest.NewRecorder()
	r.ServeHTTP(wWang, reqWang)
	var wangResp struct {
		Data model.User `json:"data"`
	}
	_ = json.Unmarshal(wWang.Body.Bytes(), &wangResp)
	if len(wangResp.Data.DerivedChronicDiseases) > 0 || len(wangResp.Data.DerivedAllergyClues) > 0 {
		t.Fatalf("未授权跨院医生不应获得推导慢病/过敏线索: chronics=%v allergies=%v",
			wangResp.Data.DerivedChronicDiseases, wangResp.Data.DerivedAllergyClues)
	}

	// 4. 有权本院医生 docLi 应获得自动提取的慢病“高血压”与过敏线索
	reqLi := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/patients/%d/emergency-profile", pat.ID), nil)
	reqLi.Header.Set("Authorization", authHeader(t, docLi))
	wLi := httptest.NewRecorder()
	r.ServeHTTP(wLi, reqLi)
	var liResp struct {
		Data model.User `json:"data"`
	}
	_ = json.Unmarshal(wLi.Body.Bytes(), &liResp)
	if len(liResp.Data.DerivedChronicDiseases) == 0 || !strings.Contains(strings.Join(liResp.Data.DerivedChronicDiseases, ","), "高血压") {
		t.Fatalf("有权医生预期收到推导慢病“高血压”，实际: %v", liResp.Data.DerivedChronicDiseases)
	}
	if len(liResp.Data.DerivedAllergyClues) == 0 {
		t.Fatalf("有权医生预期收到疑似过敏线索，实际为空")
	}

	// 5. RESTRICTED 医生禁止修改急救档案
	restrictedDoc := model.User{
		UserNo:       fmt.Sprintf("DOC_RST_%d", ts),
		Username:     fmt.Sprintf("doc_rst_%d", ts),
		RealName:     "受限测试医生",
		Role:         "doctor",
		HospitalID:   docLi.HospitalID,
		DepartmentID: docLi.DepartmentID,
		Title:        "主治医师",
		Status:       "RESTRICTED",
	}
	if err := repository.DB.Create(&restrictedDoc).Error; err != nil {
		t.Fatalf("创建受限医生失败: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&restrictedDoc)
	})
	reqRst := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/patients/%d/emergency-profile", pat.ID), bytes.NewBufferString(`{"blood_type":"AB型"}`))
	reqRst.Header.Set("Content-Type", "application/json")
	reqRst.Header.Set("Authorization", authHeader(t, &restrictedDoc))
	wRst := httptest.NewRecorder()
	r.ServeHTTP(wRst, reqRst)
	if wRst.Code != http.StatusForbidden {
		t.Fatalf("RESTRICTED 医生更新患者急救档案预期 403，实际 %d: %s", wRst.Code, wRst.Body.String())
	}
}
