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
	"unicode/utf16"

	"github.com/gin-gonic/gin"
	"medtrust-backend/config"
	"medtrust-backend/controller"
	"medtrust-backend/middleware"
	"medtrust-backend/model"
	"medtrust-backend/pkg/pdf"
	"medtrust-backend/pkg/sse"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func setupP2DocTechEnv(t *testing.T) *gin.Engine {
	t.Helper()
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	db, err := repository.InitDB()
	if err != nil {
		t.Fatalf("连接数据库失败: %v", err)
	}
	repository.SeedInitialData(db)
	repository.InitRedis()
	service.InitMedicalService()

	gin.SetMode(gin.TestMode)
	r := gin.New()
	v1 := r.Group("/api/v1")
	auth := v1.Group("")
	auth.Use(middleware.JWTAuthMiddleware())
	{
		auth.GET("/medical-records", middleware.RequireRoles("doctor", "patient", "supervisor"), controller.DefaultMedicalController.List)
		auth.POST("/encounters/initial", middleware.RequireRoles("doctor"), controller.DefaultMedicalController.CreateEncounterInitial)
		auth.POST("/exam-orders/:id/process", middleware.RequireRoles("doctor", "technician"), controller.DefaultMedicalController.ProcessExamOrder)
		auth.POST("/access/break-glass", middleware.RequireRoles("doctor"), controller.DefaultAccessController.BreakGlass)
		auth.POST("/access/unlock-by-key", middleware.RequireRoles("doctor"), controller.DefaultAccessController.UnlockByKey)
		auth.POST("/access/unlock-patient-by-key", middleware.RequireRoles("doctor"), controller.DefaultAccessController.UnlockPatientByKey)
	}
	return r
}

func encodeUTF16BEHexForTest(s string) string {
	var b strings.Builder
	for _, code := range utf16.Encode([]rune(s)) {
		b.WriteString(fmt.Sprintf("%04X", code))
	}
	return b.String()
}

func TestDOC14_UnauthorizedListClearsExamAndCourseFields(t *testing.T) {
	r := setupP2DocTechEnv(t)
	ts := time.Now().UnixNano()

	docOwner := model.User{
		UserNo:       fmt.Sprintf("DOC14_O_%d", ts),
		Username:     fmt.Sprintf("doc14_o_%d", ts),
		RealName:     "开单医生",
		Role:         "doctor",
		HospitalID:   1,
		DepartmentID: 1,
		Status:       "NORMAL",
	}
	docOther := model.User{
		UserNo:       fmt.Sprintf("DOC14_X_%d", ts),
		Username:     fmt.Sprintf("doc14_x_%d", ts),
		RealName:     "跨院医生",
		Role:         "doctor",
		HospitalID:   2,
		DepartmentID: 4,
		Status:       "NORMAL",
	}
	pat := model.User{
		UserNo:   fmt.Sprintf("PAT14_%d", ts),
		Username: fmt.Sprintf("pat14_%d", ts),
		RealName: "隐私脱敏患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	for _, u := range []*model.User{&docOwner, &docOther, &pat} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("创建测试用户失败: %v", err)
		}
	}

	rec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_DOC14_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       docOwner.ID,
		HospitalID:     1,
		DepartmentID:   1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		Status:         "COMPLETED",
		NeedExam:       true,
		ExamItems:      "胸部CT平扫",
		ExamResult:     "双肺纹理增粗",
		OnsetTime:      "2026-12-01 08:30:00",
		Duration:       "持续 5 天",
		Diagnosis:      "社区获得性肺炎",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("创建测试病历失败: %v", err)
	}
	defer func() {
		repository.DB.Unscoped().Delete(&rec)
		for _, u := range []*model.User{&docOwner, &docOther, &pat} {
			repository.InvalidateUserStatus(u.ID)
			repository.DB.Unscoped().Delete(u)
		}
	}()

	tok := makeGovToken(t, &docOther)
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-records?patient_id=%d", pat.ID), nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("预期 200 OK，实际=%d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Code int                   `json:"code"`
		Data []model.MedicalRecord `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if len(resp.Data) != 1 {
		t.Fatalf("预期返回 1 条记录，实际=%d", len(resp.Data))
	}
	got := resp.Data[0]
	if got.HasAccess {
		t.Fatalf("跨院未授权病历不应 HasAccess=true")
	}
	if !got.NeedExam {
		t.Fatalf("DOC-14: 未授权病历应保留 need_exam 布尔标记")
	}
	if got.ExamItems != "" || got.ExamResult != "" || got.OnsetTime != "" || got.Duration != "" {
		t.Fatalf("DOC-14: 未授权病历必须清空 ExamItems/ExamResult/OnsetTime/Duration，实际=%+v", got)
	}
}

func TestDOC15_BreakGlass15RuneTrimAndCriticalPreScreen(t *testing.T) {
	r := setupP2DocTechEnv(t)
	ts := time.Now().UnixNano()

	docOwner := model.User{
		UserNo:       fmt.Sprintf("DOC15_O_%d", ts),
		Username:     fmt.Sprintf("doc15_o_%d", ts),
		RealName:     "原院医生",
		Role:         "doctor",
		HospitalID:   1,
		DepartmentID: 1,
		Status:       "NORMAL",
	}
	docEmg := model.User{
		UserNo:       fmt.Sprintf("DOC15_E_%d", ts),
		Username:     fmt.Sprintf("doc15_e_%d", ts),
		RealName:     "急诊破窗医生",
		Role:         "doctor",
		HospitalID:   2,
		DepartmentID: 4,
		Status:       "NORMAL",
	}
	pat := model.User{
		UserNo:   fmt.Sprintf("PAT15_%d", ts),
		Username: fmt.Sprintf("pat15_%d", ts),
		RealName: "急诊患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	for _, u := range []*model.User{&docOwner, &docEmg, &pat} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("创建测试用户失败: %v", err)
		}
	}
	rec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_DOC15_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       docOwner.ID,
		HospitalID:     1,
		DepartmentID:   1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		Status:         "COMPLETED",
		Diagnosis:      "既往哮喘史",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("创建测试病历失败: %v", err)
	}
	defer func() {
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.EmergencyAccessEvent{})
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Unscoped().Where("user_id = ?", docEmg.ID).Delete(&model.AuditLog{})
		repository.DB.Unscoped().Delete(&rec)
		for _, u := range []*model.User{&docOwner, &docEmg, &pat} {
			repository.InvalidateUserStatus(u.ID)
			repository.DB.Unscoped().Delete(u)
		}
	}()

	tok := makeGovToken(t, &docEmg)

	// 1. 14 字必须 400
	body14 := fmt.Sprintf(`{"record_id":%d,"emergency_reason":"POISONING","description":"患者急性中毒神志不清亟需调档","doctor_confirmed":true}`, rec.ID)
	req14 := httptest.NewRequest(http.MethodPost, "/api/v1/access/break-glass", strings.NewReader(body14))
	req14.Header.Set("Content-Type", "application/json")
	req14.Header.Set("Authorization", "Bearer "+tok)
	w14 := httptest.NewRecorder()
	r.ServeHTTP(w14, req14)
	if w14.Code != http.StatusBadRequest {
		t.Fatalf("DOC-15: 14 字破窗说明应返 400，实际=%d body=%s", w14.Code, w14.Body.String())
	}

	// 2. 纯空格填充绕过必须 400
	bodySpace := fmt.Sprintf(`{"record_id":%d,"emergency_reason":"POISONING","description":"                  ","doctor_confirmed":true}`, rec.ID)
	reqSpace := httptest.NewRequest(http.MethodPost, "/api/v1/access/break-glass", strings.NewReader(bodySpace))
	reqSpace.Header.Set("Content-Type", "application/json")
	reqSpace.Header.Set("Authorization", "Bearer "+tok)
	wSpace := httptest.NewRecorder()
	r.ServeHTTP(wSpace, reqSpace)
	if wSpace.Code != http.StatusBadRequest {
		t.Fatalf("DOC-15: 纯空格破窗说明应返 400，实际=%d body=%s", wSpace.Code, wSpace.Body.String())
	}

	// 3. 15 字 + 有效危重原因放行 200
	body15 := fmt.Sprintf(`{"record_id":%d,"emergency_reason":"POISONING","description":"患者急性中毒神志不清亟需调档查","doctor_confirmed":true}`, rec.ID)
	req15 := httptest.NewRequest(http.MethodPost, "/api/v1/access/break-glass", strings.NewReader(body15))
	req15.Header.Set("Content-Type", "application/json")
	req15.Header.Set("Authorization", "Bearer "+tok)
	w15 := httptest.NewRecorder()
	r.ServeHTTP(w15, req15)
	if w15.Code != http.StatusOK {
		t.Fatalf("DOC-15: 15 字破窗说明应返 200，实际=%d body=%s", w15.Code, w15.Body.String())
	}

	// 4. 预筛规则识别 EMERGENCY / POISONING / RESPIRATORY 为 RULE_PASS_CRITICAL
	for _, reason := range []string{"EMERGENCY", "POISONING", "RESPIRATORY"} {
		ev := &model.EmergencyAccessEvent{
			EmergencyReason: reason,
			Description:     "患者出现危急体征，立即启动绿色通道",
			PatientFeedback: "PENDING",
		}
		code, _ := service.DefaultEmergencyService.EvaluateRulePreScreenWithCount(ev, 1)
		if code != "RULE_PASS_CRITICAL" {
			t.Fatalf("DOC-15: reason=%s 预期 RULE_PASS_CRITICAL，实际=%s", reason, code)
		}
	}
}

func TestDOC16_EmptyExamItems_NoFabricatedEtiology_SOAPInPDF_KeyNotSet_CrossAccessedFilter(t *testing.T) {
	r := setupP2DocTechEnv(t)
	ts := time.Now().UnixNano()

	docOwner := model.User{
		UserNo:       fmt.Sprintf("DOC16_O_%d", ts),
		Username:     fmt.Sprintf("doc16_o_%d", ts),
		RealName:     "一院医生",
		Role:         "doctor",
		HospitalID:   1,
		DepartmentID: 1,
		Status:       "NORMAL",
	}
	docCross := model.User{
		UserNo:       fmt.Sprintf("DOC16_C_%d", ts),
		Username:     fmt.Sprintf("doc16_c_%d", ts),
		RealName:     "二院医生",
		Role:         "doctor",
		HospitalID:   2,
		DepartmentID: 4,
		Status:       "NORMAL",
	}
	docThird := model.User{
		UserNo:       fmt.Sprintf("DOC16_T_%d", ts),
		Username:     fmt.Sprintf("doc16_t_%d", ts),
		RealName:     "三院医生",
		Role:         "doctor",
		HospitalID:   3,
		DepartmentID: 5,
		Status:       "NORMAL",
	}
	pat := model.User{
		UserNo:   fmt.Sprintf("PAT16_%d", ts),
		Username: fmt.Sprintf("pat16_%d", ts),
		RealName: "综合回归患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	for _, u := range []*model.User{&docOwner, &docCross, &docThird, &pat} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("创建测试用户失败: %v", err)
		}
	}
	var createdRecIDs []uint64
	defer func() {
		if len(createdRecIDs) > 0 {
			repository.DB.Unscoped().Where("record_id IN ?", createdRecIDs).Delete(&model.MedicalFile{})
			repository.DB.Unscoped().Where("id IN ?", createdRecIDs).Delete(&model.MedicalRecord{})
		}
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.AccessRequest{})
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.MedicalRecord{})
		repository.DB.Unscoped().Where("user_id IN ?", []uint64{docOwner.ID, docCross.ID, docThird.ID}).Delete(&model.AuditLog{})
		for _, u := range []*model.User{&docOwner, &docCross, &docThird, &pat} {
			repository.InvalidateUserStatus(u.ID)
			repository.DB.Unscoped().Delete(u)
		}
	}()

	docOwnerTok := makeGovToken(t, &docOwner)
	docCrossTok := makeGovToken(t, &docCross)

	// 1. need_exam=true 且 exam_items 全空白必须返 400
	badEnc := fmt.Sprintf(`{"patient_id":%d,"department_name":"心内科","chief_complaint":"胸闷","initial_diagnosis":"待查","need_exam":true,"exam_items":["  ",""]}`, pat.ID)
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/encounters/initial", strings.NewReader(badEnc))
	reqBad.Header.Set("Content-Type", "application/json")
	reqBad.Header.Set("Authorization", "Bearer "+docOwnerTok)
	wBad := httptest.NewRecorder()
	r.ServeHTTP(wBad, reqBad)
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("DOC-16: 空白 exam_items 预期 400，实际=%d body=%s", wBad.Code, wBad.Body.String())
	}

	// 2. 终诊留空 etiology 不得伪造“急性细菌性感染”，且 SOAPContent 写入 PDF
	initRec, _, initErr := service.DefaultMedicalService.CreateEncounterInitial(service.CreateEncounterInitialParams{
		DoctorID:         docOwner.ID,
		PatientID:        pat.ID,
		DepartmentName:   "心内科",
		ChiefComplaint:   "咽痛不适",
		InitialDiagnosis: "急性咽炎",
		NeedExam:         false,
	})
	if initErr != nil || initRec == nil {
		t.Fatalf("创建初诊失败: %v", initErr)
	}
	createdRecIDs = append(createdRecIDs, initRec.ID)

	soapToken := fmt.Sprintf("SOAP_TOKEN_%d", ts)
	finalRec, finalErr := service.DefaultMedicalService.CompleteEncounterFinal(service.CompleteEncounterFinalParams{
		RecordID:      initRec.ID,
		DoctorID:      docOwner.ID,
		Diagnosis:     "急性咽炎",
		Etiology:      "",
		TreatmentPlan: "多饮水注意休息",
		SOAPContent:   soapToken,
	})
	if finalErr != nil {
		t.Fatalf("终诊失败: %v", finalErr)
	}
	if strings.Contains(finalRec.Etiology, "急性细菌性感染") {
		t.Fatalf("DOC-16: 不应硬编码伪造病因，实际 etiology=%q", finalRec.Etiology)
	}
	pdfBytes, pdfErr := pdf.GenerateAttestationPDF(pdf.AttestationData{
		RecordNo:    finalRec.RecordNo,
		Diagnosis:   finalRec.Diagnosis,
		SOAPContent: soapToken,
	})
	if pdfErr != nil {
		t.Fatalf("生成 PDF 失败: %v", pdfErr)
	}
	if !strings.Contains(string(pdfBytes), encodeUTF16BEHexForTest(soapToken)) {
		t.Fatalf("DOC-16: 生成 PDF 未包含传入的 SOAPContent")
	}

	// 3. 未设密钥患者调 UnlockByKey 与 UnlockPatientByKey 均返 400 且不触发锁定计数/不发告警 SSE
	ch := sse.Default.Subscribe(pat.ID)
	defer sse.Default.Unsubscribe(pat.ID, ch)

	for i := 0; i < 6; i++ {
		wKey := httptest.NewRecorder()
		reqKey := httptest.NewRequest(http.MethodPost, "/api/v1/access/unlock-by-key", bytes.NewBufferString(
			fmt.Sprintf(`{"record_id":%d,"medical_key":"123456","days":7}`, finalRec.ID),
		))
		reqKey.Header.Set("Content-Type", "application/json")
		reqKey.Header.Set("Authorization", "Bearer "+docCrossTok)
		r.ServeHTTP(wKey, reqKey)
		if wKey.Code != http.StatusBadRequest {
			t.Fatalf("DOC-16: 未设密钥 UnlockByKey 第 %d 次预期 400，实际=%d body=%s", i+1, wKey.Code, wKey.Body.String())
		}

		wPatKey := httptest.NewRecorder()
		reqPatKey := httptest.NewRequest(http.MethodPost, "/api/v1/access/unlock-patient-by-key", bytes.NewBufferString(
			fmt.Sprintf(`{"patient_id":%d,"medical_key":"123456","days":7}`, pat.ID),
		))
		reqPatKey.Header.Set("Content-Type", "application/json")
		reqPatKey.Header.Set("Authorization", "Bearer "+docCrossTok)
		r.ServeHTTP(wPatKey, reqPatKey)
		if wPatKey.Code != http.StatusBadRequest {
			t.Fatalf("DOC-16: 未设密钥 UnlockPatientByKey 第 %d 次预期 400，实际=%d body=%s", i+1, wPatKey.Code, wPatKey.Body.String())
		}
	}
	if locked, _ := service.IsKeyUnlockLocked(docCross.ID, pat.ID); locked {
		t.Fatalf("DOC-16: 对未设密钥患者尝试解锁不应锁定医生")
	}
	select {
	case evt := <-ch:
		if evt.Type == "key_unlock_alert" {
			t.Fatalf("DOC-16: 未设密钥不应发送暴力破解告警 SSE")
		}
	default:
	}

	// 4. 设置密钥后 UnlockPatientByKey 自动核销待审申请
	keyHash, _ := service.HashMedicalKeyBcrypt("654321")
	if err := repository.DB.Model(&model.User{}).Where("id = ?", pat.ID).Update("medical_key_hash", keyHash).Error; err != nil {
		t.Fatalf("写入患者密钥哈希失败: %v", err)
	}
	pendingReq := model.AccessRequest{
		RequestNo: fmt.Sprintf("REQ_DOC16_%d", ts),
		DoctorID:  docCross.ID,
		PatientID: pat.ID,
		RecordID:  finalRec.ID,
		ScopeType: "SINGLE",
		Status:    "PENDING",
		Days:      7,
		ExpireAt:  time.Now().Add(24 * time.Hour),
		CreatedAt: time.Now(),
	}
	if err := repository.DB.Create(&pendingReq).Error; err != nil {
		t.Fatalf("创建待审申请失败: %v", err)
	}
	wUnlock := httptest.NewRecorder()
	reqUnlock := httptest.NewRequest(http.MethodPost, "/api/v1/access/unlock-patient-by-key", bytes.NewBufferString(
		fmt.Sprintf(`{"patient_id":%d,"medical_key":"654321","days":7}`, pat.ID),
	))
	reqUnlock.Header.Set("Content-Type", "application/json")
	reqUnlock.Header.Set("Authorization", "Bearer "+docCrossTok)
	r.ServeHTTP(wUnlock, reqUnlock)
	if wUnlock.Code != http.StatusOK {
		t.Fatalf("DOC-16: UnlockPatientByKey 预期 200，实际=%d body=%s", wUnlock.Code, wUnlock.Body.String())
	}
	var updatedReq model.AccessRequest
	if err := repository.DB.First(&updatedReq, pendingReq.ID).Error; err != nil {
		t.Fatalf("回查申请单失败: %v", err)
	}
	if updatedReq.Status != "APPROVED" {
		t.Fatalf("DOC-16: 全档密钥解锁应自动核销待审申请为 APPROVED，实际=%s", updatedReq.Status)
	}

	// 5. only_cross_accessed=true 遵守 hospital_id/doctor_id 并二次剔除被 SINGLE PRIVATE 降级的记录
	recPriv := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_PRIV_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       docOwner.ID,
		HospitalID:     1,
		DepartmentID:   1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		Status:         "COMPLETED",
		Diagnosis:      "私密诊断",
		CreatedAt:      time.Now(),
	}
	recThird := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_THIRD_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       docThird.ID,
		HospitalID:     3,
		DepartmentID:   5,
		DepartmentName: "呼吸内科",
		DataType:       "EMR",
		Status:         "COMPLETED",
		Diagnosis:      "三院诊断",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&recPriv).Error; err != nil {
		t.Fatalf("创建私密病历失败: %v", err)
	}
	if err := repository.DB.Create(&recThird).Error; err != nil {
		t.Fatalf("创建三院病历失败: %v", err)
	}
	createdRecIDs = append(createdRecIDs, recPriv.ID, recThird.ID)

	privAuth := model.Authorization{
		AuthNo:         fmt.Sprintf("PRIV_DOC16_%d", ts),
		PatientID:      pat.ID,
		AuthTargetType: "PRIVATE",
		ScopeType:      "SINGLE",
		RecordID:       recPriv.ID,
		StartTime:      time.Now().Add(-time.Minute),
		EndTime:        time.Now().Add(24 * time.Hour),
		Status:         "ACTIVE",
		CreatedAt:      time.Now().Add(time.Second),
	}
	if err := repository.DB.Create(&privAuth).Error; err != nil {
		t.Fatalf("创建私密锁失败: %v", err)
	}

	crossList, err := service.DefaultMedicalService.GetRecords(pat.ID, docOwner.ID, 1, 0, docCross.ID, true, "", "", 1, 20)
	if err != nil {
		t.Fatalf("GetRecords(onlyCrossAccessed) 失败: %v", err)
	}
	if len(crossList) != 1 || crossList[0].ID != finalRec.ID {
		t.Fatalf("DOC-16: only_cross_accessed 应仅返回 hospital=1/doctor=docOwner 且未被 PRIVATE 降级的 finalRec(%d)，实际=%+v", finalRec.ID, crossList)
	}
}

func TestTECH05_ProcessExamOrderCASConflict409(t *testing.T) {
	r := setupP2DocTechEnv(t)
	ts := time.Now().UnixNano()

	doc := model.User{
		UserNo:       fmt.Sprintf("DOC_T05_%d", ts),
		Username:     fmt.Sprintf("doc_t05_%d", ts),
		RealName:     "开单医师",
		Role:         "doctor",
		HospitalID:   1,
		DepartmentID: 1,
		Status:       "NORMAL",
	}
	techA := model.User{
		UserNo:       fmt.Sprintf("TECH_A_%d", ts),
		Username:     fmt.Sprintf("tech_a_%d", ts),
		RealName:     "技师甲",
		Role:         "technician",
		HospitalID:   1,
		DepartmentID: 2,
		Status:       "NORMAL",
	}
	techB := model.User{
		UserNo:       fmt.Sprintf("TECH_B_%d", ts),
		Username:     fmt.Sprintf("tech_b_%d", ts),
		RealName:     "技师乙",
		Role:         "technician",
		HospitalID:   1,
		DepartmentID: 2,
		Status:       "NORMAL",
	}
	pat := model.User{
		UserNo:   fmt.Sprintf("PAT_T05_%d", ts),
		Username: fmt.Sprintf("pat_t05_%d", ts),
		RealName: "检查患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	for _, u := range []*model.User{&doc, &techA, &techB, &pat} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("创建测试用户失败: %v", err)
		}
	}
	rec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_T05_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       doc.ID,
		HospitalID:     1,
		DepartmentID:   1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		Status:         "WAITING_EXAM",
		NeedExam:       true,
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("创建母病历失败: %v", err)
	}
	order := model.MedicalExamOrder{
		OrderNo:    fmt.Sprintf("ORD_T05_%d", ts),
		RecordID:   rec.ID,
		PatientID:  pat.ID,
		DoctorID:   doc.ID,
		HospitalID: 1,
		ExamItem:   "血常规",
		Status:     "PENDING",
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	if err := repository.DB.Create(&order).Error; err != nil {
		t.Fatalf("创建检查单失败: %v", err)
	}
	defer func() {
		repository.DB.Unscoped().Delete(&order)
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Where("user_id IN ?", []uint64{doc.ID, techA.ID, techB.ID}).Delete(&model.AuditLog{})
		for _, u := range []*model.User{&doc, &techA, &techB, &pat} {
			repository.InvalidateUserStatus(u.ID)
			repository.DB.Unscoped().Delete(u)
		}
	}()

	tokA := makeGovToken(t, &techA)
	tokB := makeGovToken(t, &techB)

	reqA := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/exam-orders/%d/process", order.ID), nil)
	reqA.Header.Set("Authorization", "Bearer "+tokA)
	wA := httptest.NewRecorder()
	r.ServeHTTP(wA, reqA)
	if wA.Code != http.StatusOK {
		t.Fatalf("TECH-05: 技师甲首次接单预期 200，实际=%d body=%s", wA.Code, wA.Body.String())
	}

	reqB := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/exam-orders/%d/process", order.ID), nil)
	reqB.Header.Set("Authorization", "Bearer "+tokB)
	wB := httptest.NewRecorder()
	r.ServeHTTP(wB, reqB)
	if wB.Code != http.StatusConflict {
		t.Fatalf("TECH-05: 技师乙抢占已 PROCESSING 检查单预期 409 Conflict，实际=%d body=%s", wB.Code, wB.Body.String())
	}
}
