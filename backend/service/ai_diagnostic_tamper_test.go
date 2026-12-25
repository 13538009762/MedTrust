package service

import (
	"context"
	"encoding/json"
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

func initAIDiagnosticTamperTestEnv(t *testing.T) {
	t.Helper()
	cfg, _ := config.LoadConfig("../config/config.yaml")
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	blockchain.InitBlockchainService(filepath.Join(t.TempDir(), "ledger"), blockchain.FabricGatewayConfig{Mode: "mock"})
	InitMedicalService("mock", cfg.IPFS.APIURL, filepath.Join(t.TempDir(), "ipfs"))
	InitAccessEngine(cfg.Risk.LowThreshold, cfg.Risk.HighThreshold)

	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil || loc == nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	daytime := time.Date(2026, 6, 15, 14, 0, 0, 0, loc)
	DefaultAccessEngine.SetClock(func() time.Time { return daytime })
	t.Cleanup(func() {
		DefaultAccessEngine.SetClock(nil)
	})
}

func TestAIDiagnostic_ExcludesTamperedRecords_MixedRecords(t *testing.T) {
	initAIDiagnosticTamperTestEnv(t)
	s := GetAIDiagnosticService()
	ts := time.Now().UnixNano()

	pat := model.User{
		UserNo:   fmt.Sprintf("P_AIT1_%d", ts),
		Username: fmt.Sprintf("p_ait1_%d", ts),
		RealName: "篡改隔离测试患者A",
		Role:     "patient",
		Status:   "NORMAL",
	}
	doc := model.User{
		UserNo:     fmt.Sprintf("D_AIT1_%d", ts),
		Username:   fmt.Sprintf("d_ait1_%d", ts),
		RealName:   "篡改隔离接诊医师A",
		Role:       "doctor",
		HospitalID: 1,
		Status:     "NORMAL",
	}
	if err := repository.DB.Create(&pat).Error; err != nil {
		t.Fatalf("create pat failed: %v", err)
	}
	if err := repository.DB.Create(&doc).Error; err != nil {
		t.Fatalf("create doc failed: %v", err)
	}

	tamperToken := "伪造诊断_TAMPER_XYZ"
	tamperLabToken := "伪造检验_TAMPER_LAB_XYZ"

	recClean := model.MedicalRecord{
		RecordNo:        fmt.Sprintf("REC_AIT_CLEAN_%d", ts),
		PatientID:       pat.ID,
		DoctorID:        doc.ID,
		HospitalID:      1,
		DepartmentName:  "呼吸内科",
		DataType:        "EMR",
		ChiefComplaint:  "咳嗽咽痛3天",
		Symptoms:        "低热伴干咳",
		Diagnosis:       "急性上呼吸道感染",
		TreatmentPlan:   "对症止咳补液观察",
		Status:          "COMPLETED",
		FabricTxID:      fmt.Sprintf("tx_clean_%d", ts),
		IntegrityStatus: "VERIFIED",
		CreatedAt:       time.Now().Add(-48 * time.Hour),
	}
	recTampered := model.MedicalRecord{
		RecordNo:        fmt.Sprintf("REC_AIT_TAMPER_%d", ts),
		PatientID:       pat.ID,
		DoctorID:        doc.ID,
		HospitalID:      1,
		DepartmentName:  "呼吸内科",
		DataType:        "EMR",
		ChiefComplaint:  "主诉曾服用" + tamperToken + "后过敏皮疹",
		Symptoms:        tamperToken,
		Diagnosis:       tamperToken,
		TreatmentPlan:   "立即大剂量注射" + tamperToken,
		Status:          "COMPLETED",
		FabricTxID:      fmt.Sprintf("tx_tamper_%d", ts),
		IntegrityStatus: "TAMPERED",
		CreatedAt:       time.Now().Add(-24 * time.Hour),
	}
	if err := repository.DB.Create(&recClean).Error; err != nil {
		t.Fatalf("create recClean failed: %v", err)
	}
	// 将干净病历真实锚定到 Mock 账本，确保实时 VerifyRecord 校验通过
	if cleanTx, cleanHeight, aErr := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", recClean.RecordNo, map[string]interface{}{
		"record_no":     recClean.RecordNo,
		"patient_id":    recClean.PatientID,
		"doctor_id":     recClean.DoctorID,
		"hospital_id":   recClean.HospitalID,
		"clinical_hash": ComputeRecordHashV2(&recClean),
		"data_type":     recClean.DataType,
		"create_time":   recClean.CreatedAt.UTC().Truncate(time.Second).Format(time.RFC3339),
	}); aErr != nil {
		t.Fatalf("anchor recClean failed: %v", aErr)
	} else {
		repository.DB.Model(&recClean).Updates(map[string]interface{}{
			"fabric_tx_id": cleanTx,
			"block_height": cleanHeight,
		})
	}
	if err := repository.DB.Create(&recTampered).Error; err != nil {
		t.Fatalf("create recTampered failed: %v", err)
	}

	tamperedOrder := model.MedicalExamOrder{
		OrderNo:        fmt.Sprintf("ORD_AIT_TAMPER_%d", ts),
		RecordID:       recTampered.ID,
		PatientID:      pat.ID,
		DoctorID:       doc.ID,
		HospitalID:     1,
		DepartmentName: "呼吸内科",
		ExamItem:       "血常规检验",
		Status:         "COMPLETED",
		ExamResult:     tamperLabToken + " 显著升高异常",
		ExamConclusion: "异常提示：" + tamperLabToken,
		CreatedAt:      time.Now().Add(-24 * time.Hour),
	}
	if err := repository.DB.Create(&tamperedOrder).Error; err != nil {
		t.Fatalf("create tamperedOrder failed: %v", err)
	}

	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&tamperedOrder)
		repository.DB.Unscoped().Delete(&recClean)
		repository.DB.Unscoped().Delete(&recTampered)
		repository.DB.Where("user_id = ?", doc.ID).Delete(&model.AuditLog{})
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&doc)
	})

	res, err := s.AnalyzePatientDiagnosticCorrelationWithContext(context.Background(), doc.ID, model.DiagnosticAssistRequest{
		PatientID:       pat.ID,
		CurrentSymptoms: "复诊复查咳嗽情况",
		PresentIllness:  "今日症状较前缓解",
	}, DiagnosticAuditMeta{Source: "TEST_TAMPER_MIXED"})
	if err != nil {
		t.Fatalf("混合病历场景预期自动隔离篡改病历并返回可信摘要，实际报错: %v", err)
	}

	if res.ExcludedTamperedCount != 1 {
		t.Fatalf("【DOC-03】ExcludedTamperedCount 预期=1，实际=%d", res.ExcludedTamperedCount)
	}
	if len(res.ExcludedTamperedRecords) != 1 || res.ExcludedTamperedRecords[0] != recTampered.RecordNo {
		t.Fatalf("【DOC-03】ExcludedTamperedRecords 预期=[%s]，实际=%v", recTampered.RecordNo, res.ExcludedTamperedRecords)
	}
	if res.AuthorizedRecordCount != 1 {
		t.Fatalf("【DOC-03】有效可信病历数 AuthorizedRecordCount 预期=1，实际=%d", res.AuthorizedRecordCount)
	}
	if !strings.Contains(res.PostVerificationGuard, "剔除") && !strings.Contains(res.PostVerificationGuard, "隔离") {
		t.Fatalf("【DOC-03】PostVerificationGuard 必须明确提示已自动隔离/剔除篡改病历，实际=%s", res.PostVerificationGuard)
	}

	rawJSON, _ := json.Marshal(res)
	payload := string(rawJSON)
	if strings.Contains(payload, tamperToken) {
		t.Fatalf("【DOC-03 严重缺陷】篡改病历特征词 %q 仍泄露进入 AI 诊断报告/Prompt！", tamperToken)
	}
	if strings.Contains(payload, tamperLabToken) {
		t.Fatalf("【DOC-03 严重缺陷】篡改病历关联检查单特征词 %q 仍泄露进入 AI 诊断报告/Prompt！", tamperLabToken)
	}
	for _, tl := range res.TimelineCorrelation {
		if tl.RecordID == recTampered.ID || tl.RecordNo == recTampered.RecordNo {
			t.Fatalf("【DOC-03】时间轴 TimelineCorrelation 不得包含被篡改病历 %s", recTampered.RecordNo)
		}
	}
}

func TestAIDiagnostic_ExcludesTamperedRecords_AllTamperedRejected(t *testing.T) {
	initAIDiagnosticTamperTestEnv(t)
	s := GetAIDiagnosticService()
	ts := time.Now().UnixNano()

	pat := model.User{
		UserNo:   fmt.Sprintf("P_AIT2_%d", ts),
		Username: fmt.Sprintf("p_ait2_%d", ts),
		RealName: "全量篡改患者B",
		Role:     "patient",
		Status:   "NORMAL",
	}
	doc := model.User{
		UserNo:     fmt.Sprintf("D_AIT2_%d", ts),
		Username:   fmt.Sprintf("d_ait2_%d", ts),
		RealName:   "全量篡改医师B",
		Role:       "doctor",
		HospitalID: 1,
		Status:     "NORMAL",
	}
	if err := repository.DB.Create(&pat).Error; err != nil {
		t.Fatalf("create pat failed: %v", err)
	}
	if err := repository.DB.Create(&doc).Error; err != nil {
		t.Fatalf("create doc failed: %v", err)
	}

	recOnlyTampered := model.MedicalRecord{
		RecordNo:        fmt.Sprintf("REC_AIT_ONLY_TAMPER_%d", ts),
		PatientID:       pat.ID,
		DoctorID:        doc.ID,
		HospitalID:      1,
		DepartmentName:  "心内科",
		DataType:        "EMR",
		ChiefComplaint:  "伪造胸痛主诉_ALL_TAMPER",
		Diagnosis:       "伪造心肌梗死_ALL_TAMPER",
		TreatmentPlan:   "伪造溶栓处方_ALL_TAMPER",
		Status:          "COMPLETED",
		FabricTxID:      fmt.Sprintf("tx_only_tamper_%d", ts),
		IntegrityStatus: "TAMPERED",
		CreatedAt:       time.Now().Add(-12 * time.Hour),
	}
	if err := repository.DB.Create(&recOnlyTampered).Error; err != nil {
		t.Fatalf("create recOnlyTampered failed: %v", err)
	}

	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&recOnlyTampered)
		repository.DB.Where("user_id = ?", doc.ID).Delete(&model.AuditLog{})
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&doc)
	})

	res, err := s.AnalyzePatientDiagnosticCorrelationWithContext(context.Background(), doc.ID, model.DiagnosticAssistRequest{
		PatientID:       pat.ID,
		CurrentSymptoms: "胸闷复诊",
	}, DiagnosticAuditMeta{Source: "TEST_TAMPER_ALL"})
	if err == nil || !errors.Is(err, ErrAIDiagnosticAllTampered) {
		t.Fatalf("【DOC-03 严重缺陷】全部已授权病历被篡改时必须返回 ErrAIDiagnosticAllTampered 拒绝出 SOAP，实际 err=%v res=%+v", err, res)
	}
	if res != nil {
		t.Fatalf("全部篡改拦截时不应返回报告实体，实际=%+v", res)
	}
}
