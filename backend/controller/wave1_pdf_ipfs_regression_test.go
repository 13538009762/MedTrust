package controller_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

// TestWave1_PDFExportBlocksUnverifiedAndTampered 覆盖 #1（决策 3）：
// 只有 Verified && !IsTampered 才允许导出带联盟链防伪背书印章的 PDF。
func TestWave1_PDFExportBlocksUnverifiedAndTampered(t *testing.T) {
	r := initHighVulnTestEnv(t)
	docLi, _, _, patZhang, _, _ := loadSecuritySeedUsers(t)

	origKey := config.AppConfig.Security.AESMasterKey
	origPrev := config.AppConfig.Security.AESPreviousMasterKey
	t.Cleanup(func() {
		config.AppConfig.Security.AESMasterKey = origKey
		config.AppConfig.Security.AESPreviousMasterKey = origPrev
	})
	keyOld := "k7R9vX2mL4pQ8sY1wZ3bN5cE7tH9uI0j"
	keyNew := "p9M3qT6xR2wV8yC4zB1nH5kJ7dF0gL2s"
	config.AppConfig.Security.AESMasterKey = keyOld
	config.AppConfig.Security.AESPreviousMasterKey = ""

	ts := time.Now().UnixNano()
	recNo := fmt.Sprintf("REC_W1_PDF_%d", ts)
	cipherData, encDEK, ivNonce, fileHash, err := crypto.EncryptMedicalFile([]byte("%PDF-1.4 wave1 pdf gate"), patZhang.ID, recNo, []byte(keyOld))
	if err != nil {
		t.Fatalf("EncryptMedicalFile failed: %v", err)
	}
	cid, err := service.DefaultMedicalService.GetIPFSService().Add(cipherData)
	if err != nil {
		t.Fatalf("IPFS Add failed: %v", err)
	}
	rec := model.MedicalRecord{
		RecordNo:        recNo,
		PatientID:       patZhang.ID,
		DoctorID:        docLi.ID,
		HospitalID:      docLi.HospitalID,
		DataType:        "EMR",
		EncounterType:   "OUTPATIENT",
		DepartmentName:  "心内科",
		Diagnosis:       "PDF导出门禁测试",
		TreatmentPlan:   "定期随访",
		Status:          "COMPLETED",
		SyncStatus:      service.SyncStatusCompleted,
		IntegrityStatus: "VERIFIED",
		CreatedAt:       time.Now().UTC().Truncate(time.Second),
	}
	repository.DB.Create(&rec)
	f := model.MedicalFile{
		RecordID: rec.ID, FileName: "临床就诊规范归档凭据_" + recNo + ".pdf", FileType: "pdf",
		IPFSCID: cid, FileHash: fileHash, EncryptedDEK: encDEK, IVNonce: ivNonce,
	}
	repository.DB.Create(&f)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, rec.ID)
	})

	patAuth := authHeader(t, patZhang)
	doDownload := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-records/%d/download", rec.ID), nil)
		req.Header.Set("Authorization", patAuth)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 1. 未上链草稿 -> 必须 409 拦截
	if w := doDownload(); w.Code != http.StatusConflict {
		t.Fatalf("unanchored record PDF export expected 409, got %d body=%s", w.Code, w.Body.String())
	}

	// 锚定到 Mock 账本
	rec.Files = []model.MedicalFile{f}
	h := service.ComputeRecordHashV2(&rec)
	txID, bh, err := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", recNo, map[string]interface{}{
		"record_no": recNo, "patient_id": rec.PatientID, "doctor_id": rec.DoctorID, "hospital_id": rec.HospitalID,
		"cid": cid, "file_hash": fileHash, "clinical_hash": h,
	})
	if err != nil {
		t.Fatalf("CommitAsset failed: %v", err)
	}
	repository.DB.Model(&rec).Updates(map[string]interface{}{"fabric_tx_id": txID, "block_height": bh})

	// 2. 正常已锚定 Mock 记录 -> 200 OK PDF
	if w := doDownload(); w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "application/pdf") {
		t.Fatalf("anchored valid record PDF export expected 200 application/pdf, got %d ct=%s body=%s", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}

	// 3. 仅 KEK_MISMATCH（临床数据未篡改）-> 503 拦截，不得签发背书 PDF，也不标 TAMPERED
	config.AppConfig.Security.AESMasterKey = keyNew
	wKEK := doDownload()
	if wKEK.Code != http.StatusServiceUnavailable {
		t.Fatalf("KEK_MISMATCH PDF export expected 503, got %d body=%s", wKEK.Code, wKEK.Body.String())
	}
	var dbClean model.MedicalRecord
	repository.DB.First(&dbClean, rec.ID)
	if dbClean.IntegrityStatus == "TAMPERED" {
		t.Fatalf("clean KEK_MISMATCH must NOT persist TAMPERED")
	}

	// 4. KEK_MISMATCH + 篡改 Diagnosis -> 409 拦截并标 TAMPERED
	repository.DB.Model(&rec).Update("diagnosis", "篡改诊断_企图骗取背书PDF")
	wTamper := doDownload()
	if wTamper.Code != http.StatusConflict {
		t.Fatalf("KEK_MISMATCH + tampered diagnosis PDF export expected 409, got %d body=%s", wTamper.Code, wTamper.Body.String())
	}
	var dbTampered model.MedicalRecord
	repository.DB.First(&dbTampered, rec.ID)
	if dbTampered.IntegrityStatus != "TAMPERED" {
		t.Fatalf("expected IntegrityStatus=TAMPERED, got %s", dbTampered.IntegrityStatus)
	}
}

// TestWave1_DeletedIPFSBlockReturns409Not503 覆盖 #4：
// 删除本地 IPFS 密文块（非 Kubo 网络不可达）后预览/下载必须返回 409 + TAMPERED，而不是 503。
func TestWave1_DeletedIPFSBlockReturns409Not503(t *testing.T) {
	r := initHighVulnTestEnv(t)
	docLi, _, _, patZhang, _, _ := loadSecuritySeedUsers(t)

	storageDir := filepath.Join(t.TempDir(), "ipfs_del_test")
	service.InitMedicalService("mock", config.AppConfig.IPFS.APIURL, storageDir)

	rec, err := service.DefaultMedicalService.UploadRecord(service.UploadRecordParams{
		DoctorID:       docLi.ID,
		PatientID:      patZhang.ID,
		DepartmentName: "心内科",
		Diagnosis:      "缺失IPFS块409测试",
		TreatmentPlan:  "观察",
		FileName:       "report.txt",
		FileType:       "txt",
		FileData:       []byte("will be deleted to simulate missing block"),
	})
	if err != nil || len(rec.Files) == 0 {
		t.Fatalf("UploadRecord failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("business_id = ?", rec.RecordNo).Delete(&model.ConsistencyTask{})
		repository.DB.Unscoped().Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, rec.ID)
	})

	// 模拟攻击者删除 IPFS 密文块
	blockPath := filepath.Join(storageDir, rec.Files[0].IPFSCID)
	if err := os.Remove(blockPath); err != nil {
		t.Fatalf("remove block failed: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/medical-files/%d/view", rec.Files[0].ID), nil)
	req.Header.Set("Authorization", authHeader(t, patZhang))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusConflict {
		t.Fatalf("【严重漏洞】缺失/删除 IPFS 密文块返回 %d 而非 409 Conflict! body=%s", w.Code, w.Body.String())
	}
	var dbRec model.MedicalRecord
	repository.DB.First(&dbRec, rec.ID)
	if dbRec.IntegrityStatus != "TAMPERED" {
		t.Fatalf("expected IntegrityStatus=TAMPERED on deleted IPFS block, got %s", dbRec.IntegrityStatus)
	}
}
