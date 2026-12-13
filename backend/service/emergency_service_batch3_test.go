package service_test

import (
	"fmt"
	"testing"
	"time"

	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func TestBatch3_EmergencyAuthAnchoredAndAuditEventHardened(t *testing.T) {
	_, _ = config.LoadConfig("../config/config.yaml")
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	blockchain.InitBlockchainService(t.TempDir(), blockchain.FabricGatewayConfig{Mode: "local"})

	unique := time.Now().UnixNano()
	doc := model.User{
		UserNo:     fmt.Sprintf("DOC_B3_EMG_%d", unique),
		Username:   fmt.Sprintf("doc_b3_emg_%d", unique),
		RealName:   "急诊测试医生",
		Role:       "doctor",
		HospitalID: 1,
		Status:     "NORMAL",
	}
	disabledDoc := model.User{
		UserNo:     fmt.Sprintf("DOC_B3_DIS_%d", unique),
		Username:   fmt.Sprintf("doc_b3_dis_%d", unique),
		RealName:   "已封禁医生",
		Role:       "doctor",
		HospitalID: 2,
		Status:     "DISABLED",
	}
	pat := model.User{
		UserNo:   fmt.Sprintf("PAT_B3_EMG_%d", unique),
		Username: fmt.Sprintf("pat_b3_emg_%d", unique),
		RealName: "急诊测试患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	sup := model.User{
		UserNo:   fmt.Sprintf("SUP_B3_EMG_%d", unique),
		Username: fmt.Sprintf("sup_b3_emg_%d", unique),
		RealName: "监管专员",
		Role:     "supervisor",
		Status:   "NORMAL",
	}
	repository.DB.Create(&doc)
	repository.DB.Create(&disabledDoc)
	repository.DB.Create(&pat)
	repository.DB.Create(&sup)
	defer func() {
		repository.DB.Delete(&doc)
		repository.DB.Delete(&disabledDoc)
		repository.DB.Delete(&pat)
		repository.DB.Delete(&sup)
	}()

	rec := model.MedicalRecord{
		RecordNo:   fmt.Sprintf("REC_B3_EMG_%d", unique),
		PatientID:  pat.ID,
		DoctorID:   doc.ID,
		HospitalID: doc.HospitalID,
		Status:     "COMPLETED",
		Diagnosis:  "急诊外伤",
		CreatedAt:  time.Now(),
	}
	repository.DB.Create(&rec)
	defer repository.DB.Delete(&rec)

	// 1. SubmitEmergencyAccess must anchor AUTH_EMG* onto blockchain alongside emergency event
	ev, err := service.DefaultEmergencyService.SubmitEmergencyAccess(doc.ID, rec.ID, "SHOCK", "抢救", true)
	if err != nil {
		t.Fatalf("SubmitEmergencyAccess failed: %v", err)
	}
	var emgAuth model.Authorization
	if err := repository.DB.Where("patient_id = ? AND auth_target_id = ? AND auth_no LIKE 'AUTH_EMG%'", pat.ID, doc.ID).First(&emgAuth).Error; err != nil {
		t.Fatalf("expected AUTH_EMG authorization created in DB: %v", err)
	}
	defer func() {
		repository.DB.Where("patient_id = ? AND auth_target_id = ?", pat.ID, doc.ID).Delete(&model.Authorization{})
		repository.DB.Where("event_no = ?", ev.EventNo).Delete(&model.EmergencyAccessEvent{})
	}()

	if _, ok := blockchain.DefaultService.QueryAsset(emgAuth.AuthNo); !ok {
		t.Fatalf("expected emergency authorization %s to be anchored on blockchain for future revocation", emgAuth.AuthNo)
	}

	// 2. AuditEvent rejects invalid audit_status / punishment
	if err := service.DefaultEmergencyService.AuditEvent(sup.ID, ev.EventNo, "BOGUS", "c", ""); err == nil {
		t.Fatalf("expected invalid audit_status error")
	}
	if err := service.DefaultEmergencyService.AuditEvent(sup.ID, ev.EventNo, "CLOSED_VIOLATION", "c", "INVALID_PUNISHMENT"); err == nil {
		t.Fatalf("expected invalid punishment error")
	}

	// 3. AuditEvent must NOT downgrade admin-DISABLED doctor to RESTRICTED
	evDis := model.EmergencyAccessEvent{
		EventNo:          fmt.Sprintf("EA_DIS_%d", unique),
		DoctorID:         disabledDoc.ID,
		PatientID:        pat.ID,
		RecordID:         rec.ID,
		SourceHospitalID: disabledDoc.HospitalID,
		TargetHospitalID: rec.HospitalID,
		EmergencyReason:  "OTHER",
		AuditStatus:      "PENDING_AUDIT",
		CreatedAt:        time.Now(),
		UpdatedAt:        time.Now(),
	}
	repository.DB.Create(&evDis)
	defer repository.DB.Where("event_no = ?", evDis.EventNo).Delete(&model.EmergencyAccessEvent{})

	if err := service.DefaultEmergencyService.AuditEvent(sup.ID, evDis.EventNo, "CLOSED_VIOLATION", "违规", "RESTRICTED"); err != nil {
		t.Fatalf("AuditEvent for disabled doctor failed: %v", err)
	}
	var reloadedDisabled model.User
	repository.DB.First(&reloadedDisabled, disabledDoc.ID)
	if reloadedDisabled.Status != "DISABLED" {
		t.Fatalf("expected DISABLED doctor status preserved, got %q", reloadedDisabled.Status)
	}

	// 4. Terminal verdict lock: re-auditing CLOSED_VIOLATION fails
	if err := service.DefaultEmergencyService.AuditEvent(sup.ID, evDis.EventNo, "CLOSED_APPROVED", "flip", ""); err == nil {
		t.Fatalf("expected error when modifying already-closed emergency event")
	}
}
