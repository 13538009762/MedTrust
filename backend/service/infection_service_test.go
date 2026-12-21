package service_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func TestInfectionRiskEngine(t *testing.T) {
	// 初始化配置与数据库
	_, err := config.LoadConfig("../config/config.yaml")
	if err != nil {
		t.Fatalf("Failed to load config: %v", err)
	}

	_, err = repository.InitDB()
	if err != nil {
		t.Fatalf("Failed to init DB: %v", err)
	}

	engine := service.GetInfectionService()

	// 1. 测试周华强 (PAT_0009, id: 26) - 艾滋病 HIV
	alertHIV, err := engine.AnalyzePatientRisks(26)
	if err != nil {
		t.Fatalf("AnalyzePatientRisks(26) failed: %v", err)
	}
	fmt.Printf("[TEST HIV] HasRisk: %v, RiskLevel: %s, Diseases: %d\n", alertHIV.HasRisk, alertHIV.RiskLevel, len(alertHIV.Diseases))
	if !alertHIV.HasRisk || alertHIV.RiskLevel != "CRITICAL" {
		t.Errorf("Expected CRITICAL HIV alert, got: %+v", alertHIV)
	}
	if len(alertHIV.ProtectionGear) == 0 {
		t.Errorf("Expected protection gear items, got 0")
	}

	// 2. 测试林秀芝 (PAT_0010, id: 27) - 活动性肺结核 TB
	alertTB, err := engine.AnalyzePatientRisks(27)
	if err != nil {
		t.Fatalf("AnalyzePatientRisks(27) failed: %v", err)
	}
	fmt.Printf("[TEST TB] HasRisk: %v, RiskLevel: %s, Diseases: %d\n", alertTB.HasRisk, alertTB.RiskLevel, len(alertTB.Diseases))
	if !alertTB.HasRisk || alertTB.RiskLevel != "HIGH" {
		t.Errorf("Expected HIGH TB alert, got: %+v", alertTB)
	}

	// 3. 测试张三 (PAT_0001, id: 4) - 慢性乙肝 HBV
	alertHBV, err := engine.AnalyzePatientRisks(4)
	if err != nil {
		t.Fatalf("AnalyzePatientRisks(4) failed: %v", err)
	}
	fmt.Printf("[TEST HBV] HasRisk: %v, RiskLevel: %s, Diseases: %d\n", alertHBV.HasRisk, alertHBV.RiskLevel, len(alertHBV.Diseases))
	if !alertHBV.HasRisk {
		t.Errorf("Expected HBV alert for Zhang San, got: %+v", alertHBV)
	}

	// 4. 测试李四 (PAT_0002, id: 5) - 无高危传染病
	alertSafe, err := engine.AnalyzePatientRisks(5)
	if err != nil {
		t.Fatalf("AnalyzePatientRisks(5) failed: %v", err)
	}
	fmt.Printf("[TEST SAFE] HasRisk: %v, RiskLevel: %s\n", alertSafe.HasRisk, alertSafe.RiskLevel)
	if alertSafe.HasRisk {
		t.Errorf("Expected SAFE status for Li Si, got risk: %+v", alertSafe)
	}
}

func TestInfectionRiskEngine_NegationAndScopeRedaction(t *testing.T) {
	svc := service.GetInfectionService()

	negText := "主诉咳嗽发热，HIV抗体阴性，HBsAg(-)，梅毒TPPA阴性，否认肺结核及丙肝感染史，血肌酐(creatinine)正常"
	if alert := svc.EvaluateDirectText(negText); alert.HasRisk {
		t.Fatalf("阴性检验结果与否认陈述不应触发传染病假阳性预警: %+v", alert)
	}

	mixedText := "患者胸痛伴活动性肺结核，HIV(-)，HBsAg(-)"
	mixedAlert := svc.EvaluateDirectText(mixedText)
	if !mixedAlert.HasRisk || len(mixedAlert.Diseases) != 1 || mixedAlert.Diseases[0].MatchedKeyword != "肺结核" {
		t.Fatalf("混合阴阳性文本应仅命中阳性肺结核而不误报HIV/HBV: %+v", mixedAlert)
	}
}

type infectionGoldenCase struct {
	ID                     string   `json:"id"`
	Description            string   `json:"description"`
	Text                   string   `json:"text"`
	ExpectHasRisk          bool     `json:"expect_has_risk"`
	ExpectDiseasesContains []string `json:"expect_diseases_contains"`
	ForbidDiseasesContains []string `json:"forbid_diseases_contains"`
}

// TestInfectionRiskEngine_DD03_SharedGoldenCorpus 加载前后端共享 16 组黄金临床语料校验 Go 院感解析器
func TestInfectionRiskEngine_DD03_SharedGoldenCorpus(t *testing.T) {
	corpusPath := filepath.Join("..", "..", "tests", "golden", "infection_negation_cases.json")
	raw, err := os.ReadFile(corpusPath)
	if err != nil {
		t.Fatalf("failed to load shared golden corpus %s: %v", corpusPath, err)
	}
	var cases []infectionGoldenCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("failed to parse golden corpus JSON: %v", err)
	}
	if len(cases) < 16 {
		t.Fatalf("expected at least 16 golden cases, got %d", len(cases))
	}

	svc := service.GetInfectionService()
	for _, tc := range cases {
		t.Run(tc.ID, func(t *testing.T) {
			alert := svc.EvaluateDirectText(tc.Text)
			if alert.HasRisk != tc.ExpectHasRisk {
				t.Fatalf("[%s] %s: HasRisk=%v want=%v (diseases=%+v)", tc.ID, tc.Description, alert.HasRisk, tc.ExpectHasRisk, alert.Diseases)
			}
			var matchedNames []string
			for _, d := range alert.Diseases {
				matchedNames = append(matchedNames, d.Name)
			}
			joined := strings.Join(matchedNames, " | ")
			for _, want := range tc.ExpectDiseasesContains {
				if !strings.Contains(joined, want) {
					t.Fatalf("[%s] expected disease containing %q, got %v", tc.ID, want, matchedNames)
				}
			}
			for _, forbid := range tc.ForbidDiseasesContains {
				if strings.Contains(joined, forbid) {
					t.Fatalf("[%s] forbidden false-positive disease containing %q matched: %v", tc.ID, forbid, matchedNames)
				}
			}
		})
	}
}

// TestInfectionRiskEngine_DD03_PendingExamItemsNotScanned_AndDeidentifiedGuidance 验证：
//  1. 待检项目 ExamItems 与 ExamReason 不再触发误报，仅扫描真实检验结果 ExamResult；
//  2. 未授权高危传染病统一返回 DEIDENTIFIED + LEVEL_3_ENHANCED_PRECAUTION + DD-03 临床规范防护提示（无侧信道差异）。
func TestInfectionRiskEngine_DD03_PendingExamItemsNotScanned_AndDeidentifiedGuidance(t *testing.T) {
	_, _ = config.LoadConfig("../config/config.yaml")
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}

	ts := time.Now().UnixNano()
	patPending := model.User{UserNo: fmt.Sprintf("P_DD03_P_%d", ts), Username: fmt.Sprintf("p_dd03_p_%d", ts), RealName: "待检患者", Role: "patient", Status: "NORMAL"}
	patLocked := model.User{UserNo: fmt.Sprintf("P_DD03_L_%d", ts), Username: fmt.Sprintf("p_dd03_l_%d", ts), RealName: "隐私锁患者", Role: "patient", Status: "NORMAL"}
	repository.DB.Create(&patPending)
	repository.DB.Create(&patLocked)
	t.Cleanup(func() {
		repository.DB.Where("patient_id IN ?", []uint64{patPending.ID, patLocked.ID}).Delete(&model.MedicalExamOrder{})
		repository.DB.Where("patient_id IN ?", []uint64{patPending.ID, patLocked.ID}).Delete(&model.MedicalRecord{})
		repository.DB.Delete(&patPending)
		repository.DB.Delete(&patLocked)
	})

	// 1. 仅在 ExamItems 与 ExamReason 提及 HIV/乙肝/肺结核排查，无阳性诊断和结果 -> 必须为 SAFE
	recPending := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_DD03_P_%d", ts), PatientID: patPending.ID, DoctorID: 1, HospitalID: 1,
		Diagnosis: "普通急性上呼吸道感染", ExamItems: "HIV抗体筛查、乙肝表面抗原、肺结核T-SPOT", ExamReason: "术前常规排查HIV及乙肝",
		ExamResult: "", Status: "WAITING_EXAM", CreatedAt: time.Now(),
	}
	repository.DB.Create(&recPending)
	ordPending := model.MedicalExamOrder{
		OrderNo: fmt.Sprintf("ORD_DD03_P_%d", ts), RecordID: recPending.ID, PatientID: patPending.ID, DoctorID: 1, HospitalID: 1,
		ExamItem: "HIV-Ab检测、HBsAg检测", ExamReason: "排除艾滋病与慢性乙肝", ExamResult: "", Status: "PENDING", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	repository.DB.Create(&ordPending)

	svc := service.GetInfectionService()
	pendingAlert, err := svc.AnalyzePatientRisks(patPending.ID)
	if err != nil {
		t.Fatalf("AnalyzePatientRisks(patPending) failed: %v", err)
	}
	if pendingAlert.HasRisk {
		t.Fatalf("【Task 7 漏洞】待检项目 ExamItems/ExamReason 触发了传染病假阳性预警: %+v", pendingAlert)
	}

	// 2. 未授权高危记录（无论血源 HIV 还是空气传播肺结核）均统一返回 DD-03 DEIDENTIFIED + LEVEL_3_ENHANCED_PRECAUTION + 规范防护提示
	recTB := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_DD03_TB_%d", ts), PatientID: patLocked.ID, DoctorID: 1, HospitalID: 1,
		Diagnosis: "活动性肺结核", Status: "COMPLETED", CreatedAt: time.Now(),
	}
	repository.DB.Create(&recTB)

	deidAlert, err := svc.AnalyzePatientRisksWithScope(patLocked.ID, map[uint64]bool{})
	if err != nil {
		t.Fatalf("AnalyzePatientRisksWithScope failed: %v", err)
	}
	if !deidAlert.HasRisk || deidAlert.RiskLevel != "DEIDENTIFIED" {
		t.Fatalf("预期 DEIDENTIFIED 脱敏预警，实际: %+v", deidAlert)
	}
	if deidAlert.PrecautionLevel != "LEVEL_3_ENHANCED_PRECAUTION" {
		t.Fatalf("【DD-03 偏差】未授权高危 PrecautionLevel 应统一为 LEVEL_3_ENHANCED_PRECAUTION，实际: %q", deidAlert.PrecautionLevel)
	}
	if !strings.Contains(deidAlert.BannerText, "存在需加强院感防护的高风险记录") || !strings.Contains(deidAlert.BannerText, "空气传播风险或气溶胶操作") {
		t.Fatalf("【DD-03 偏差】BannerText 未采用 DD-03 临床规范提示: %q", deidAlert.BannerText)
	}
	if len(deidAlert.Diseases) != 0 || strings.Contains(deidAlert.BannerText, "肺结核") {
		t.Fatalf("【DD-03 泄露】DEIDENTIFIED 模式下不得暴露具体病原体或病名: %+v", deidAlert)
	}
}

// TestInfectionScan_FamilyHistoryDoesNotSwallowNextFieldPositive 验证 DOC-09：
// 当 PresentIllness 包含"家族史无特殊"时，后续 ExamResult 字段中的阳性传染病结果 (HBsAg(+) / HIV抗体阳性)
// 绝不可因跨字段共享 inFamilyHistory 状态而被吞噬漏报。
func TestInfectionScan_FamilyHistoryDoesNotSwallowNextFieldPositive(t *testing.T) {
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("Failed to load config: %v", err)
	}
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("Failed to init DB: %v", err)
	}

	ts := time.Now().UnixNano()
	pat := model.User{
		UserNo:   fmt.Sprintf("PAT_DOC09_%d", ts),
		Username: fmt.Sprintf("pat_doc09_%d", ts),
		RealName: "家族史边界测试患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	if err := repository.DB.Create(&pat).Error; err != nil {
		t.Fatalf("create test patient failed: %v", err)
	}
	rec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_DOC09_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       1,
		HospitalID:     1,
		ChiefComplaint: "乏力伴低热1周",
		PresentIllness: "患者近1周感乏力、食欲减退，家族史无特殊",
		ExamResult:     "HBsAg(+)，HIV抗体阳性",
		Status:         "COMPLETED",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create test record failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&pat)
	})

	alert, err := service.GetInfectionService().AnalyzeRecordRisks(rec.ID)
	if err != nil {
		t.Fatalf("AnalyzeRecordRisks failed: %v", err)
	}
	if !alert.HasRisk || len(alert.Diseases) < 2 {
		t.Fatalf("DOC-09 跨字段漏报：PresentIllness 含家族史时吞掉了 ExamResult 中的 HBsAg(+)/HIV抗体阳性: %+v", alert)
	}
}
