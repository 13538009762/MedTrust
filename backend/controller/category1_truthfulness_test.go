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
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func TestCategory1_BlockchainStatusIncludesRealIPFSStatus(t *testing.T) {
	r := initHighVulnTestEnv(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/system/blockchain/status", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/system/blockchain/status expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp struct {
		Code int `json:"code"`
		Data struct {
			Mode          string `json:"mode"`
			Connected     bool   `json:"connected"`
			IPFSMode      string `json:"ipfs_mode"`
			IPFSConnected *bool  `json:"ipfs_connected"`
			IPFSMessage   string `json:"ipfs_message"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response failed: %v", err)
	}
	if resp.Data.IPFSMode == "" || resp.Data.IPFSConnected == nil || resp.Data.IPFSMessage == "" {
		t.Fatalf("expected ipfs_mode, ipfs_connected, ipfs_message to be populated, got: %+v", resp.Data)
	}
}

func TestCategory1_ViewMedicalFilePreviewSVGHasNoFakeECGAndBlocksTamper(t *testing.T) {
	r := initHighVulnTestEnv(t)
	docLi, _, _, patZhang, _, _ := loadSecuritySeedUsers(t)

	now := time.Now().UTC().Truncate(time.Second)
	recNo := fmt.Sprintf("ENC_PREVIEW_HONEST_%d", time.Now().UnixNano())

	rec := model.MedicalRecord{
		RecordNo:       recNo,
		PatientID:      patZhang.ID,
		DoctorID:       docLi.ID,
		HospitalID:     docLi.HospitalID,
		DataType:       "EMR",
		EncounterType:  "OUTPATIENT",
		DepartmentName: "心内科",
		Diagnosis:      "诚实元数据预览测试",
		VitalSigns:     "T 36.6℃ BP 120/80mmHg",
		TreatmentPlan:  "定期随访",
		Status:         "COMPLETED",
		SyncStatus:     service.SyncStatusCompleted,
		CreatedAt:      now,
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create record failed: %v", err)
	}
	f := model.MedicalFile{
		RecordID:  rec.ID,
		FileName:  "metadata_only_ecg.png",
		FileType:  "png",
		IPFSCID:   "",
		FileHash:  "",
		CreatedAt: now,
	}
	if err := repository.DB.Create(&f).Error; err != nil {
		t.Fatalf("create file failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, rec.ID)
	})

	rec.Files = []model.MedicalFile{f}
	clinicalHash := service.ComputeRecordHash(&rec)
	txID, height, err := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", recNo, map[string]interface{}{
		"record_no":     recNo,
		"patient_id":    rec.PatientID,
		"doctor_id":     rec.DoctorID,
		"hospital_id":   rec.HospitalID,
		"cid":           "",
		"file_hash":     "",
		"clinical_hash": clinicalHash,
	})
	if err != nil {
		t.Fatalf("commit asset failed: %v", err)
	}
	repository.DB.Model(&rec).Updates(map[string]interface{}{
		"fabric_tx_id": txID,
		"block_height": height,
	})

	// 1. Untampered file with no off-chain entity renders honest metadata SVG (no fake ECG waveform)
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-files/%d/view", f.ID), nil)
	req.Header.Set("Authorization", authHeader(t, docLi))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/medical-files/%d/view expected 200, got %d: %s", f.ID, w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, "结构化病历存证元数据预览") {
		t.Fatalf("expected honest preview title in SVG, got: %s", body)
	}
	if !strings.Contains(body, "无链下原始影像附件实体") {
		t.Fatalf("expected explicit missing-attachment notice in SVG, got: %s", body)
	}
	if strings.Contains(body, "pacsGrid") || strings.Contains(body, "仿真 PACS 视窗") || strings.Contains(body, "L 135 250 L 145 320") {
		t.Fatalf("preview SVG must NOT contain fake ECG waveform or simulated PACS grid: %s", body)
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "image/svg+xml") {
		t.Fatalf("expected SVG content-type, got %q", ct)
	}

	// 2. Tampered record must still be blocked with 409 Conflict
	repository.DB.Model(&rec).Update("diagnosis", "被篡改后的诊断")
	reqTampered := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-files/%d/view", f.ID), nil)
	reqTampered.Header.Set("Authorization", authHeader(t, docLi))
	wTampered := httptest.NewRecorder()
	r.ServeHTTP(wTampered, reqTampered)

	if wTampered.Code != http.StatusConflict {
		t.Fatalf("expected tampered record preview to be blocked with 409, got %d: %s", wTampered.Code, wTampered.Body.String())
	}
}
