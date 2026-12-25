package service

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
)

func initWave4ServiceTestEnv(t *testing.T) {
	t.Helper()
	cfg, err := config.LoadConfig("../config/config.yaml")
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	tmp := t.TempDir()
	blockchain.InitBlockchainService(filepath.Join(tmp, "ledger"), blockchain.FabricGatewayConfig{Mode: "mock"})
	InitMedicalService("mock", cfg.IPFS.APIURL, filepath.Join(tmp, "ipfs"))
	InitAccessEngine(cfg.Risk.LowThreshold, cfg.Risk.HighThreshold)

	origAIEnabled := config.AppConfig.AI.Enabled
	config.AppConfig.AI.Enabled = false
	t.Cleanup(func() {
		config.AppConfig.AI.Enabled = origAIEnabled
	})

	loc, _ := time.LoadLocation("Asia/Shanghai")
	if loc == nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	dayClock := time.Date(2026, 6, 20, 14, 0, 0, 0, loc)
	DefaultAccessEngine.SetClock(func() time.Time { return dayClock })
	t.Cleanup(func() { DefaultAccessEngine.SetClock(nil) })
}

func TestWave4_EncounterAndExamOrderIntegrity(t *testing.T) {
	initWave4ServiceTestEnv(t)
	ts := time.Now().UnixNano()

	hosp := model.Hospital{HospitalNo: fmt.Sprintf("H_W4E_%d", ts), Name: "W4临床医院", Level: "三甲", Status: 1}
	repository.DB.Create(&hosp)
	doc := model.User{UserNo: fmt.Sprintf("D_W4E_%d", ts), Username: fmt.Sprintf("d_w4e_%d", ts), RealName: "W4主治医师", Role: "doctor", HospitalID: hosp.ID, Status: "NORMAL"}
	techSpoofDoc := model.User{UserNo: fmt.Sprintf("TECH_W4E_%d", ts), Username: fmt.Sprintf("tech_w4e_%d", ts), RealName: "W4技师伪装", Role: "doctor", HospitalID: hosp.ID, Status: "NORMAL"}
	techA := model.User{UserNo: fmt.Sprintf("TECH_W4A_%d", ts), Username: fmt.Sprintf("tech_w4a_%d", ts), RealName: "真实技师甲", Role: "technician", HospitalID: hosp.ID, Status: "NORMAL"}
	techB := model.User{UserNo: fmt.Sprintf("TECH_W4B_%d", ts), Username: fmt.Sprintf("tech_w4b_%d", ts), RealName: "真实技师乙", Role: "technician", HospitalID: hosp.ID, Status: "NORMAL"}
	pat := model.User{UserNo: fmt.Sprintf("P_W4E_%d", ts), Username: fmt.Sprintf("p_w4e_%d", ts), RealName: "W4患者", Role: "patient", Status: "NORMAL"}
	for _, u := range []*model.User{&doc, &techSpoofDoc, &techA, &techB, &pat} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user failed: %v", err)
		}
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.MedicalExamOrder{})
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.MedicalRecord{})
		repository.DB.Unscoped().Where("user_id IN ?", []uint64{doc.ID, techA.ID, techB.ID}).Delete(&model.AuditLog{})
		repository.DB.Unscoped().Delete(&doc)
		repository.DB.Unscoped().Delete(&techSpoofDoc)
		repository.DB.Unscoped().Delete(&techA)
		repository.DB.Unscoped().Delete(&techB)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&hosp)
	})

	// 1. NeedExam && DirectComplete 互斥 -> ErrEncounterContradictoryParams
	_, _, err := DefaultMedicalService.CreateEncounterInitial(CreateEncounterInitialParams{
		DoctorID:       doc.ID,
		PatientID:      pat.ID,
		NeedExam:       true,
		DirectComplete: true,
		ExamItems:      []string{"血常规"},
		Diagnosis:      "测试互斥",
		TreatmentPlan:  "观察",
	})
	if !errors.Is(err, ErrEncounterContradictoryParams) {
		t.Fatalf("expected ErrEncounterContradictoryParams, got %v", err)
	}

	// 2. tech_* 账号禁止开具初诊
	_, _, err = DefaultMedicalService.CreateEncounterInitial(CreateEncounterInitialParams{
		DoctorID:  techSpoofDoc.ID,
		PatientID: pat.ID,
		Diagnosis: "技师非法开诊",
	})
	if !errors.Is(err, ErrEncounterDoctorDisabled) {
		t.Fatalf("expected ErrEncounterDoctorDisabled for tech_* account, got %v", err)
	}

	// 3. 目标非 patient 角色拒绝建档
	_, _, err = DefaultMedicalService.CreateEncounterInitial(CreateEncounterInitialParams{
		DoctorID:  doc.ID,
		PatientID: techA.ID,
		Diagnosis: "给技师建档",
	})
	if !errors.Is(err, ErrPatientNotFound) {
		t.Fatalf("expected ErrPatientNotFound for non-patient target, got %v", err)
	}

	// 4. 正常创建初诊与检查单，验证技师 A 接单后技师 B 无法抢单回传，且技师姓名以 DB 为准
	rec, orders, err := DefaultMedicalService.CreateEncounterInitial(CreateEncounterInitialParams{
		DoctorID:       doc.ID,
		PatientID:      pat.ID,
		DepartmentName: "心内科",
		ChiefComplaint: "胸闷",
		NeedExam:       true,
		ExamItems:      []string{"心电图"},
	})
	if err != nil || rec == nil || len(orders) != 1 {
		t.Fatalf("CreateEncounterInitial failed: rec=%v orders=%d err=%v", rec, len(orders), err)
	}
	order := orders[0]
	if err := DefaultMedicalService.ProcessExamOrder(order.ID, techA.ID, "伪造接单人", "127.0.0.1"); err != nil {
		t.Fatalf("ProcessExamOrder techA failed: %v", err)
	}
	var dbOrder model.MedicalExamOrder
	repository.DB.First(&dbOrder, order.ID)
	if dbOrder.TechnicianName != techA.RealName {
		t.Fatalf("expected DB canonical TechnicianName=%q, got %q", techA.RealName, dbOrder.TechnicianName)
	}

	_, err = DefaultMedicalService.CompleteExamOrder(CompleteExamOrderParams{
		OrderID:        order.ID,
		TechnicianID:   techB.ID,
		TechnicianName: "抢单者伪造名",
		ExamResult:     "试图劫持",
		ExamConclusion: "劫持结论",
	})
	if !errors.Is(err, ErrExamOrderClaimedByOther) {
		t.Fatalf("expected ErrExamOrderClaimedByOther for techB hijack, got %v", err)
	}

	// 5. 关联病历 RecordNo 缺失时禁止静默回退 order.OrderNo 作为 AAD 加密附件
	repository.DB.Model(&model.MedicalRecord{}).Where("id = ?", rec.ID).Update("record_no", "")
	_, err = DefaultMedicalService.CompleteExamOrder(CompleteExamOrderParams{
		OrderID:      order.ID,
		TechnicianID: techA.ID,
		ExamResult:   "正常",
		FileName:     "ecg.pdf",
		FileType:     "pdf",
		FileData:     []byte("%PDF-1.4 test"),
	})
	if err == nil || !strings.Contains(err.Error(), "AAD") {
		t.Fatalf("expected AAD refusal when record_no missing, got %v", err)
	}
}

func TestWave4_SharingSummaryDecision4AndPostFilterPagination(t *testing.T) {
	initWave4ServiceTestEnv(t)
	ts := time.Now().UnixNano()
	now := DefaultAccessEngine.currentTime()

	hospA := model.Hospital{HospitalNo: fmt.Sprintf("H_W4Q1_%d", ts), Name: "W4查询院A", Level: "三甲", Status: 1}
	hospB := model.Hospital{HospitalNo: fmt.Sprintf("H_W4Q2_%d", ts), Name: "W4查询院B", Level: "三甲", Status: 1}
	repository.DB.Create(&hospA)
	repository.DB.Create(&hospB)
	pat := model.User{UserNo: fmt.Sprintf("P_W4Q_%d", ts), Username: fmt.Sprintf("p_w4q_%d", ts), RealName: "W4查询患者", Role: "patient", Status: "NORMAL"}
	docA := model.User{UserNo: fmt.Sprintf("D_W4QA_%d", ts), Username: fmt.Sprintf("d_w4qa_%d", ts), RealName: "W4甲医生", Role: "doctor", HospitalID: hospA.ID, Status: "NORMAL"}
	docB := model.User{UserNo: fmt.Sprintf("D_W4QB_%d", ts), Username: fmt.Sprintf("d_w4qb_%d", ts), RealName: "W4乙医生", Role: "doctor", HospitalID: hospB.ID, Status: "NORMAL"}
	for _, u := range []*model.User{&pat, &docA, &docB} {
		repository.DB.Create(u)
	}

	recOpen := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W4OPEN_%d", ts), PatientID: pat.ID, DoctorID: docA.ID, HospitalID: hospA.ID,
		DepartmentName: "心内科", Diagnosis: "默认受控诊断", Status: "COMPLETED", CreatedAt: now.Add(-time.Hour),
	}
	recPriv := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W4PRIV_%d", ts), PatientID: pat.ID, DoctorID: docA.ID, HospitalID: hospA.ID,
		DepartmentName: "心内科", Diagnosis: "显式私密诊断", Status: "COMPLETED", CreatedAt: now.Add(-2 * time.Hour),
	}
	repository.DB.Create(&recOpen)
	repository.DB.Create(&recPriv)

	privLock := model.Authorization{
		AuthNo: fmt.Sprintf("AUTHPRIV_W4_%d", ts), PatientID: pat.ID,
		AuthTargetType: "PRIVATE", ScopeType: "SINGLE", RecordID: recPriv.ID,
		StartTime: now.Add(-3 * time.Hour), EndTime: now.Add(24 * time.Hour),
		Status: "ACTIVE", CreatedAt: now.Add(-3 * time.Hour),
	}
	repository.DB.Create(&privLock)

	// 创建 2 条外院含敏感词（docB 未授权）+ 1 条本院含同一关键字（docB 可见）的记录验证分页前过滤
	secretKw := fmt.Sprintf("W4秘密诊断_%d", ts)
	recHidden1 := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W4H1_%d", ts), PatientID: pat.ID, DoctorID: docA.ID, HospitalID: hospA.ID,
		DepartmentName: "心内科", Diagnosis: secretKw, Status: "COMPLETED", CreatedAt: now.Add(-1 * time.Minute),
	}
	recHidden2 := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W4H2_%d", ts), PatientID: pat.ID, DoctorID: docA.ID, HospitalID: hospA.ID,
		DepartmentName: "心内科", Diagnosis: secretKw, Status: "COMPLETED", CreatedAt: now.Add(-2 * time.Minute),
	}
	recVisible := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W4V1_%d", ts), PatientID: pat.ID, DoctorID: docB.ID, HospitalID: hospB.ID,
		DepartmentName: "心内科", Diagnosis: secretKw, Status: "COMPLETED", CreatedAt: now.Add(-5 * time.Minute),
	}
	repository.DB.Create(&recHidden1)
	repository.DB.Create(&recHidden2)
	repository.DB.Create(&recVisible)

	t.Cleanup(func() {
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.MedicalRecord{})
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&docA)
		repository.DB.Unscoped().Delete(&docB)
		repository.DB.Unscoped().Delete(&hospA)
		repository.DB.Unscoped().Delete(&hospB)
	})

	// 1. 决策 4：列表与详情共享摘要文案严格区分
	list, err := DefaultMedicalService.GetRecords(pat.ID, 0, 0, 0, pat.ID, false, "", "", 1, 20)
	if err != nil {
		t.Fatalf("GetRecords for patient failed: %v", err)
	}
	var foundOpen, foundPriv bool
	for _, r := range list {
		if r.ID == recOpen.ID {
			foundOpen = true
			if r.SharingSummary != "院内默认受控（本院同科/会诊可见，跨院需授权）" {
				t.Fatalf("expected default controlled summary, got %q", r.SharingSummary)
			}
		}
		if r.ID == recPriv.ID {
			foundPriv = true
			if r.SharingSummary != "私密锁定（仅本人与经治医生）" {
				t.Fatalf("expected explicit private lock summary, got %q", r.SharingSummary)
			}
		}
	}
	if !foundOpen || !foundPriv {
		t.Fatalf("expected both open and priv records in patient list")
	}

	DefaultMedicalService.EnrichRecordSharingForPatient(&recOpen, pat.ID)
	DefaultMedicalService.EnrichRecordSharingForPatient(&recPriv, pat.ID)
	if recOpen.SharingSummary != "院内默认受控（本院同科/会诊可见，跨院需授权）" {
		t.Fatalf("detail open summary mismatch: %q", recOpen.SharingSummary)
	}
	if recPriv.SharingSummary != "私密锁定（仅本人与经治医生）" {
		t.Fatalf("detail priv summary mismatch: %q", recPriv.SharingSummary)
	}

	// 2. 分页前过滤：docB 查 page=1, pageSize=1, keyword=secretKw 必须命中第 3 条可见记录而非空页
	docList, err := DefaultMedicalService.GetRecords(0, 0, 0, 0, docB.ID, false, secretKw, "", 1, 1)
	if err != nil {
		t.Fatalf("GetRecords keyword post-filter failed: %v", err)
	}
	if len(docList) != 1 || docList[0].ID != recVisible.ID {
		t.Fatalf("expected visible record %d on page 1 after post-filter pagination, got %+v", recVisible.ID, docList)
	}
}

func TestWave4_InfectionParserAndDeidentifiedBannerEscalation(t *testing.T) {
	initWave4ServiceTestEnv(t)
	ts := time.Now().UnixNano()

	// 1. 自包含否定句“家族史无特殊”不得吞没后续乙肝表面抗原阳性
	filtered := filterAffirmativeClinicalText("家族史无特殊，乙肝表面抗原阳性")
	if !strings.Contains(filtered, "乙肝表面抗原阳性") {
		t.Fatalf("expected HBV finding preserved after self-contained family negation, got %q", filtered)
	}

	// 2. “HIV抗体 阴性 HBsAg(+)” 仅检出乙肝，不误报 HIV
	hosp := model.Hospital{HospitalNo: fmt.Sprintf("H_W4I_%d", ts), Name: "W4院感医院", Level: "三甲", Status: 1}
	repository.DB.Create(&hosp)
	pat := model.User{UserNo: fmt.Sprintf("P_W4I_%d", ts), Username: fmt.Sprintf("p_w4i_%d", ts), RealName: "W4院感患者", Role: "patient", Status: "NORMAL"}
	doc := model.User{UserNo: fmt.Sprintf("D_W4I_%d", ts), Username: fmt.Sprintf("d_w4i_%d", ts), RealName: "W4院感医生", Role: "doctor", HospitalID: hosp.ID, Status: "NORMAL"}
	repository.DB.Create(&pat)
	repository.DB.Create(&doc)

	recMixed := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W4IM_%d", ts), PatientID: pat.ID, DoctorID: doc.ID, HospitalID: hosp.ID,
		DepartmentName: "感染科", Diagnosis: "HIV抗体 阴性 HBsAg(+)", Status: "COMPLETED", CreatedAt: time.Now(),
	}
	// 未授权记录含 CRITICAL 病原体（肺结核/狂犬病），已授权记录仅 MEDIUM_HIGH（MRSA）
	recAuthMH := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W4MH_%d", ts), PatientID: pat.ID, DoctorID: doc.ID, HospitalID: hosp.ID,
		DepartmentName: "呼吸科", Diagnosis: "MRSA 定植感染", Status: "COMPLETED", CreatedAt: time.Now().Add(-time.Hour),
	}
	recUnauthCrit := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W4CR_%d", ts), PatientID: pat.ID, DoctorID: doc.ID, HospitalID: hosp.ID,
		DepartmentName: "急诊科", Diagnosis: "确诊狂犬病病毒感染", Status: "COMPLETED", CreatedAt: time.Now().Add(-2 * time.Hour),
	}
	repository.DB.Create(&recMixed)
	repository.DB.Create(&recAuthMH)
	repository.DB.Create(&recUnauthCrit)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.MedicalRecord{})
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&doc)
		repository.DB.Unscoped().Delete(&hosp)
	})

	alertMixed, err := DefaultInfectionService.AnalyzePatientRisksWithScope(pat.ID, map[uint64]bool{recMixed.ID: true})
	if err != nil {
		t.Fatalf("AnalyzePatientRisksWithScope failed: %v", err)
	}
	var sawHIV, sawHBV bool
	for _, r := range alertMixed.Diseases {
		if strings.Contains(r.Name, "HIV") || strings.Contains(r.Name, "艾滋") {
			sawHIV = true
		}
		if strings.Contains(r.Name, "乙型肝炎") || strings.Contains(r.Name, "HBV") {
			sawHBV = true
		}
	}
	if sawHIV || !sawHBV {
		t.Fatalf("expected only HBV and no HIV for 'HIV抗体 阴性 HBsAg(+)', sawHIV=%v sawHBV=%v diseases=%+v", sawHIV, sawHBV, alertMixed.Diseases)
	}

	alertEsc, err := DefaultInfectionService.AnalyzePatientRisksWithScope(pat.ID, map[uint64]bool{recAuthMH.ID: true})
	if err != nil {
		t.Fatalf("AnalyzePatientRisksWithScope escalation failed: %v", err)
	}
	if alertEsc.PrecautionLevel != DeidentifiedPrecautionLevel {
		t.Fatalf("expected PrecautionLevel=%s when unauthorized CRITICAL risk exists, got %s", DeidentifiedPrecautionLevel, alertEsc.PrecautionLevel)
	}
	if alertEsc.BannerText != DeidentifiedPrecautionBanner {
		t.Fatalf("expected deidentified BannerText, got %q", alertEsc.BannerText)
	}
	if strings.Contains(alertEsc.Summary, "狂犬") || strings.Contains(alertEsc.BannerText, "狂犬") {
		t.Fatalf("banner/summary must NOT leak hidden unauthorized pathogen name")
	}
}

func TestWave4_AIDiagnosticHardeningAndGuard(t *testing.T) {
	initWave4ServiceTestEnv(t)
	s := GetAIDiagnosticService()
	ts := time.Now().UnixNano()
	now := DefaultAccessEngine.currentTime()

	hospA := model.Hospital{HospitalNo: fmt.Sprintf("H_W4AA_%d", ts), Name: "W4AI甲院", Level: "三甲", Status: 1}
	repository.DB.Create(&hospA)
	pat := model.User{
		UserNo: fmt.Sprintf("P_W4AI_%d", ts), Username: fmt.Sprintf("p_w4ai_%d", ts),
		RealName: "W4AI患者", Role: "patient", Status: "NORMAL",
		IDCard: "110101199005151234",
	}
	docA := model.User{UserNo: fmt.Sprintf("D_W4AA_%d", ts), Username: fmt.Sprintf("d_w4aa_%d", ts), RealName: "W4主治", Role: "doctor", HospitalID: hospA.ID, Status: "NORMAL"}
	docOther := model.User{UserNo: fmt.Sprintf("D_W4AO_%d", ts), Username: fmt.Sprintf("d_w4ao_%d", ts), RealName: "W4他科医生", Role: "doctor", HospitalID: hospA.ID, Status: "NORMAL"}
	techDoc := model.User{UserNo: fmt.Sprintf("TECH_W4AI_%d", ts), Username: fmt.Sprintf("tech_w4ai_%d", ts), RealName: "W4技师伪装", Role: "doctor", HospitalID: hospA.ID, Status: "NORMAL"}
	for _, u := range []*model.User{&pat, &docA, &docOther, &techDoc} {
		repository.DB.Create(u)
	}

	// 1. 干净锚定病历，随后静默篡改 DB 诊断但保留 IntegrityStatus='VERIFIED'
	recSilent := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W4SIL_%d", ts), PatientID: pat.ID, DoctorID: docA.ID, HospitalID: hospA.ID,
		DepartmentName: "呼吸内科", DataType: "EMR", ChiefComplaint: "咳嗽", Diagnosis: "普通上感", TreatmentPlan: "多饮水",
		Status: "COMPLETED", IntegrityStatus: "VERIFIED", CreatedAt: now.Add(-2 * time.Hour),
	}
	repository.DB.Create(&recSilent)
	txID, bh, err := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", recSilent.RecordNo, map[string]interface{}{
		"record_no":     recSilent.RecordNo,
		"patient_id":    recSilent.PatientID,
		"doctor_id":     recSilent.DoctorID,
		"hospital_id":   recSilent.HospitalID,
		"clinical_hash": ComputeRecordHashV2(&recSilent),
		"data_type":     recSilent.DataType,
		"create_time":   recSilent.CreatedAt.UTC().Truncate(time.Second).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("CommitAsset failed: %v", err)
	}
	repository.DB.Model(&recSilent).Updates(map[string]interface{}{
		"fabric_tx_id":     txID,
		"block_height":     bh,
		"diagnosis":        "静默篡改后的伪造重症诊断",
		"integrity_status": "VERIFIED",
	})

	t.Cleanup(func() {
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.MedicalRecord{})
		repository.DB.Unscoped().Where("user_id IN ?", []uint64{docA.ID, docOther.ID}).Delete(&model.AuditLog{})
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&docA)
		repository.DB.Unscoped().Delete(&docOther)
		repository.DB.Unscoped().Delete(&techDoc)
		repository.DB.Unscoped().Delete(&hospA)
	})

	// 1) 在创建 recPriv 之前先验证 docA 仅有一份静默篡改病历时，实时 VerifyRecord 触发 ErrAIDiagnosticAllTampered
	_, err = s.AnalyzePatientDiagnosticCorrelationWithContext(context.Background(), docA.ID, model.DiagnosticAssistRequest{
		PatientID:       pat.ID,
		CurrentSymptoms: "复查咳嗽",
	}, DiagnosticAuditMeta{Source: "TEST_W4"})
	if !errors.Is(err, ErrAIDiagnosticAllTampered) {
		t.Fatalf("expected ErrAIDiagnosticAllTampered on silently tampered record, got %v", err)
	}
	var dbAfter model.MedicalRecord
	repository.DB.First(&dbAfter, recSilent.ID)
	if dbAfter.IntegrityStatus != "TAMPERED" {
		t.Fatalf("expected IntegrityStatus persisted to TAMPERED, got %s", dbAfter.IntegrityStatus)
	}

	// 2) 创建同院但被 PRIVATE 锁定的在途病历 -> docOther 不得凭本院在途接诊绕过 0 授权门禁
	recPriv := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W4AP_%d", ts), PatientID: pat.ID, DoctorID: docA.ID, HospitalID: hospA.ID,
		DepartmentName: "呼吸内科", DataType: "EMR", Diagnosis: "私密诊断", Status: "WAITING_EXAM", CreatedAt: now.Add(-30 * time.Minute),
	}
	repository.DB.Create(&recPriv)
	privLock := model.Authorization{
		AuthNo: fmt.Sprintf("AUTHPRIV_W4A_%d", ts), PatientID: pat.ID,
		AuthTargetType: "PRIVATE", ScopeType: "SINGLE", RecordID: recPriv.ID,
		StartTime: now.Add(-time.Hour), EndTime: now.Add(24 * time.Hour),
		Status: "ACTIVE", CreatedAt: now.Add(-time.Hour),
	}
	repository.DB.Create(&privLock)

	// ValidateAuthorizedRecordScope 拦截 tech_* 账号
	if got := s.ValidateAuthorizedRecordScope(techDoc.ID, pat.ID, []uint64{recSilent.ID}); len(got) != 0 {
		t.Fatalf("expected tech_* blocked by ValidateAuthorizedRecordScope, got %v", got)
	}

	// docOther 无权访问 recPriv（PRIVATE 锁），不得绕过 0 授权门禁
	if got := s.ValidateAuthorizedRecordScope(docOther.ID, pat.ID, []uint64{recPriv.ID}); len(got) != 0 {
		t.Fatalf("expected docOther blocked on PRIVATE locked record, got %v", got)
	}
	if _, err := s.AnalyzePatientDiagnosticCorrelationWithContext(context.Background(), docOther.ID, model.DiagnosticAssistRequest{
		PatientID:       pat.ID,
		CurrentSymptoms: "跨科调阅尝试",
	}, DiagnosticAuditMeta{Source: "TEST_W4_PRIV"}); !errors.Is(err, ErrAIDiagnosticForbidden) {
		t.Fatalf("expected ErrAIDiagnosticForbidden for docOther on PRIVATE in-hospital encounter, got %v", err)
	}

	// enrichPatientIdentityProfile 回填性别与年龄（身份证倒数第 2 位奇数 -> 男，1990-05-15）
	patCopy := pat
	DefaultMedicalService.enrichPatientIdentityProfile(&patCopy)
	if patCopy.Gender != "男" || patCopy.Age < 30 {
		t.Fatalf("expected gender='男' and realistic age from IDCard, got gender=%q age=%d", patCopy.Gender, patCopy.Age)
	}

	// enforceNonDiagnosticOutputGuard 剥离处方/诊断越权词与幻觉病历号
	res := &model.DiagnosticAssistResult{
		AnalysisSummary: "联系手机 13812345678，建议服用阿莫西林胶囊 500mg tid",
		HiddenAllergyClues: []model.HiddenClueDTO{
			{ClueType: "过敏史", Content: "青霉素皮疹", SourceRecordNo: "REC_FAKE_HALLUCINATED"},
			{ClueType: "过敏史", Content: "磺胺皮疹", SourceRecordNo: recSilent.RecordNo},
		},
		ClinicalWarnings: []string{
			"建议静滴头孢曲松钠 2g",
			"请接诊医师当面复核过敏史",
		},
	}
	s.enforceNonDiagnosticOutputGuard(res, []model.MedicalRecord{recSilent})
	if strings.Contains(res.AnalysisSummary, "13812345678") || strings.Contains(res.AnalysisSummary, "阿莫西林") {
		t.Fatalf("expected PII and prescription guarded in AnalysisSummary, got %q", res.AnalysisSummary)
	}
	if len(res.HiddenAllergyClues) != 2 || res.HiddenAllergyClues[0].SourceRecordNo != "" || res.HiddenAllergyClues[1].SourceRecordNo != recSilent.RecordNo {
		t.Fatalf("expected hallucinated SourceRecordNo cleared while preserving valid ref, got %+v", res.HiddenAllergyClues)
	}
	if len(res.ClinicalWarnings) != 1 || !strings.Contains(res.ClinicalWarnings[0], "复核过敏史") {
		t.Fatalf("expected non-diagnostic warning stripped from ClinicalWarnings, got %+v", res.ClinicalWarnings)
	}
}
