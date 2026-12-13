package controller_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/crypto"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func TestServeRecordAttestationPDF_UsesPrimaryFileAndForcesPDFExtension(t *testing.T) {
	r := initHighVulnTestEnv(t)
	docLi, _, _, patZhang, _, _ := loadSecuritySeedUsers(t)

	now := time.Now().UTC().Truncate(time.Second)
	recNo := fmt.Sprintf("ENC_ATT_PRIMARY_%d", time.Now().UnixNano())
	masterKey := config.AppConfig.GetAESMasterKey()

	// Files[0] is a lab PNG image; Files[1] is the primary attestation PDF archive
	imgCipher, imgDEK, imgIV, imgHash, err := crypto.EncryptMedicalFile([]byte("PNG_IMAGE_CONTENT"), patZhang.ID, recNo, masterKey)
	if err != nil {
		t.Fatalf("Encrypt image failed: %v", err)
	}
	imgCID, err := service.DefaultMedicalService.GetIPFSService().Add(imgCipher)
	if err != nil {
		t.Fatalf("IPFS add image failed: %v", err)
	}

	arcCipher, arcDEK, arcIV, arcHash, err := crypto.EncryptMedicalFile([]byte("%PDF-1.4 PRIMARY ARCHIVE"), patZhang.ID, recNo, masterKey)
	if err != nil {
		t.Fatalf("Encrypt archive failed: %v", err)
	}
	arcCID, err := service.DefaultMedicalService.GetIPFSService().Add(arcCipher)
	if err != nil {
		t.Fatalf("IPFS add archive failed: %v", err)
	}

	rec := model.MedicalRecord{
		RecordNo:       recNo,
		PatientID:      patZhang.ID,
		DoctorID:       docLi.ID,
		HospitalID:     docLi.HospitalID,
		DataType:       "EMR",
		EncounterType:  "OUTPATIENT",
		DepartmentName: "心内科",
		Diagnosis:      "主附件选择下载测试",
		TreatmentPlan:  "定期随访",
		Status:         "COMPLETED",
		SyncStatus:     service.SyncStatusCompleted,
		CreatedAt:      now,
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create record failed: %v", err)
	}
	f0 := model.MedicalFile{
		RecordID: rec.ID, FileName: "chest_xray_scan.png", FileType: "png",
		IPFSCID: imgCID, FileHash: imgHash, EncryptedDEK: imgDEK, IVNonce: imgIV, CreatedAt: now,
	}
	f1 := model.MedicalFile{
		RecordID: rec.ID, FileName: "临床就诊规范归档凭据_" + recNo, FileType: "pdf", // missing .pdf suffix intentionally
		IPFSCID: arcCID, FileHash: arcHash, EncryptedDEK: arcDEK, IVNonce: arcIV, CreatedAt: now.Add(time.Second),
	}
	repository.DB.Create(&f0)
	repository.DB.Create(&f1)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, rec.ID)
	})

	rec.Files = []model.MedicalFile{f0, f1}
	clinicalHash := service.ComputeRecordHash(&rec)
	txID, height, err := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", recNo, map[string]interface{}{
		"record_no":     recNo,
		"patient_id":    rec.PatientID,
		"doctor_id":     rec.DoctorID,
		"hospital_id":   rec.HospitalID,
		"cid":           arcCID,
		"file_hash":     arcHash,
		"clinical_hash": clinicalHash,
	})
	if err != nil {
		t.Fatalf("CommitAsset failed: %v", err)
	}
	repository.DB.Model(&rec).Updates(map[string]interface{}{"fabric_tx_id": txID, "block_height": height})

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-records/%d/download", rec.ID), nil)
	req.Header.Set("Authorization", authHeader(t, patZhang))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK downloading attestation PDF, got %d body=%s", w.Code, w.Body.String())
	}
	cd := w.Header().Get("Content-Disposition")
	decodedCD, _ := url.QueryUnescape(cd)
	if strings.Contains(strings.ToLower(decodedCD), ".png") {
		t.Fatalf("serveRecordAttestationPDF mistakenly used Files[0] .png filename: Content-Disposition=%q", decodedCD)
	}
	if !strings.Contains(strings.ToLower(decodedCD), ".pdf") {
		t.Fatalf("serveRecordAttestationPDF must enforce .pdf filename extension: Content-Disposition=%q", decodedCD)
	}

	// 验证所有 ViewMedicalFile 内联响应（含 PDF 与图片）均设置 Content-Security-Policy: sandbox
	for _, fileID := range []uint64{f0.ID, f1.ID} {
		viewReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-files/%d/view", fileID), nil)
		viewReq.Header.Set("Authorization", authHeader(t, patZhang))
		viewW := httptest.NewRecorder()
		r.ServeHTTP(viewW, viewReq)
		if viewW.Code != http.StatusOK {
			t.Fatalf("ViewMedicalFile(%d) failed: status=%d body=%s", fileID, viewW.Code, viewW.Body.String())
		}
		csp := strings.ToLower(viewW.Header().Get("Content-Security-Policy"))
		if !strings.Contains(csp, "sandbox") {
			t.Fatalf("【安全漏洞】ViewMedicalFile(%d) 内联预览未设置 Content-Security-Policy: sandbox，实际 CSP=%q", fileID, csp)
		}
	}
}
