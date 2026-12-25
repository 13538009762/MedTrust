package service_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func TestModule1B_InfectionAlertDeterministicOrder(t *testing.T) {
	svc := service.GetInfectionService()
	text := "患者既往有HIV感染及肺结核、梅毒病史"

	baseline := svc.EvaluateDirectText(text)
	if !baseline.HasRisk {
		t.Fatalf("expected risk detected for multi-disease text")
	}
	basePrec := strings.Join(baseline.Precautions, "|")
	baseGear := strings.Join(baseline.ProtectionGear, "|")
	baseSteps := strings.Join(baseline.EmergencySteps, "|")

	for i := 0; i < 20; i++ {
		cur := svc.EvaluateDirectText(text)
		if got := strings.Join(cur.Precautions, "|"); got != basePrec {
			t.Fatalf("run %d precautions order drifted:\nwant=%s\ngot=%s", i, basePrec, got)
		}
		if got := strings.Join(cur.ProtectionGear, "|"); got != baseGear {
			t.Fatalf("run %d protection gear order drifted:\nwant=%s\ngot=%s", i, baseGear, got)
		}
		if got := strings.Join(cur.EmergencySteps, "|"); got != baseSteps {
			t.Fatalf("run %d emergency steps order drifted:\nwant=%s\ngot=%s", i, baseSteps, got)
		}
	}
}

func TestModule1B_GetDoctorStatusFailClosedOnNotFound(t *testing.T) {
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("load config failed: %v", err)
	}
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("init db failed: %v", err)
	}

	provider := &service.DBAccessHistoryProvider{}
	got := provider.GetDoctorStatus(999999999)
	if got != "RESTRICTED" {
		t.Fatalf("expected GetDoctorStatus(nonexistent) = RESTRICTED (fail-closed), got %q", got)
	}
}

func TestModule1B_UploadRecordNilBlockchainDegradesToOutbox(t *testing.T) {
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("load config failed: %v", err)
	}
	db, err := repository.InitDB()
	if err != nil {
		t.Fatalf("init db failed: %v", err)
	}
	repository.SeedInitialData(db)

	var doc, pat model.User
	if err := repository.DB.Where("role = ? AND status = ? AND hospital_id > 0", "doctor", "NORMAL").First(&doc).Error; err != nil {
		t.Fatalf("query seed doctor failed: %v", err)
	}
	if err := repository.DB.Where("role = ? AND status = ?", "patient", "NORMAL").First(&pat).Error; err != nil {
		t.Fatalf("query seed patient failed: %v", err)
	}

	savedChain := blockchain.DefaultService
	savedMed := service.DefaultMedicalService
	blockchain.DefaultService = nil
	service.InitMedicalService("mock", "", t.TempDir())
	t.Cleanup(func() {
		blockchain.DefaultService = savedChain
		service.DefaultMedicalService = savedMed
	})

	idemKey := fmt.Sprintf("m1b_nil_chain_%d", time.Now().UnixNano())
	rec, upErr := service.DefaultMedicalService.UploadRecord(service.UploadRecordParams{
		DoctorID:       doc.ID,
		PatientID:      pat.ID,
		DataType:       "EMR",
		EncounterType:  "OUTPATIENT",
		DepartmentName: "心内科",
		Diagnosis:      "nil 区块链降级测试",
		TreatmentPlan:  "观察",
		IdempotencyKey: idemKey,
	})
	if upErr == nil {
		t.Fatalf("expected UploadRecord to return error when blockchain.DefaultService is nil")
	}
	if !strings.Contains(upErr.Error(), "Outbox") {
		t.Fatalf("expected Outbox degradation message, got: %v", upErr)
	}
	if rec != nil {
		t.Fatalf("expected nil record returned on pending Outbox failure")
	}

	var saved model.MedicalRecord
	if err := repository.DB.Where("doctor_id = ? AND idempotency_key = ?", doc.ID, idemKey).First(&saved).Error; err != nil {
		t.Fatalf("expected record persisted for Outbox retry: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("business_id = ?", saved.RecordNo).Delete(&model.ConsistencyTask{})
		repository.DB.Unscoped().Where("record_id = ?", saved.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&saved)
	})
	if saved.SyncStatus != service.SyncStatusRetrying {
		t.Fatalf("expected sync_status=%s, got %s", service.SyncStatusRetrying, saved.SyncStatus)
	}
}

func TestModule1B_AuditComparisonSummaryRuleBased(t *testing.T) {
	emg := &service.EmergencyService{}
	ev := &model.EmergencyAccessEvent{
		EventNo:         "EA_M1B_TEST",
		EmergencyReason: "OTHER",
		Description:     "急诊抢救调阅",
		PatientFeedback: "OBJECTED",
		PatientComment:  "我当时神志清醒未告知我",
	}
	summary := emg.GenerateAuditComparisonSummary(ev)
	if strings.Contains(summary, "【AI 医患") || strings.Contains(summary, "AI 严禁") {
		t.Fatalf("comparison summary must not claim to be AI: %s", summary)
	}
	if !strings.Contains(summary, "规则比对摘要") {
		t.Fatalf("expected truthful rule-based heading, got: %s", summary)
	}
}
