package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/crypto"
	"medtrust-backend/repository"
)

func TestRekeyDatabase_TransactionalPaginatedUpgradeAndVerification(t *testing.T) {
	_, err := config.LoadConfig("../../config/config.yaml")
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	db, err := repository.InitDB()
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}

	oldKey := []byte("k7R9vX2mL4pQ8sY1wZ3bN5cE7tH9uI0j")
	newKey := []byte("p9M3qT6xR2wV8yC4zB1nH5kJ7dF0gL2s")

	ts := time.Now().UnixNano()
	recV1No := fmt.Sprintf("REC_REKEY_V1_%d", ts)
	recV2No := fmt.Sprintf("REC_REKEY_V2_%d", ts)

	// 1. 构造一条历史 v1 DEK 病历附件 + 一条 v2 DEK 病历附件
	plainV1 := []byte("legacy v1 clinical file")
	dekV1 := make([]byte, 32)
	_, _ = io.ReadFull(rand.Reader, dekV1)
	ivV1 := make([]byte, 12)
	_, _ = io.ReadFull(rand.Reader, ivV1)
	b1, _ := aes.NewCipher(dekV1)
	g1, _ := cipher.NewGCM(b1)
	cipherV1 := g1.Seal(nil, ivV1, plainV1, crypto.BuildAAD(4, recV1No))
	mb, _ := aes.NewCipher(oldKey)
	mg, _ := cipher.NewGCM(mb)
	dn := make([]byte, 12)
	_, _ = io.ReadFull(rand.Reader, dn)
	v1EncDEK := base64.StdEncoding.EncodeToString(mg.Seal(dn, dn, dekV1, nil))
	v1IVB64 := base64.StdEncoding.EncodeToString(ivV1)

	plainV2 := []byte("modern v2 clinical file")
	cipherV2, v2EncDEK, v2IVB64, _, err := crypto.EncryptMedicalFile(plainV2, 4, recV2No, oldKey)
	if err != nil {
		t.Fatalf("EncryptMedicalFile failed: %v", err)
	}

	r1 := model.MedicalRecord{RecordNo: recV1No, PatientID: 4, DoctorID: 2, HospitalID: 1, DataType: "EMR", Diagnosis: "rekey v1", Status: "COMPLETED"}
	r2 := model.MedicalRecord{RecordNo: recV2No, PatientID: 4, DoctorID: 2, HospitalID: 1, DataType: "EMR", Diagnosis: "rekey v2", Status: "COMPLETED"}
	if err := db.Create(&r1).Error; err != nil {
		t.Fatalf("create r1 failed: %v", err)
	}
	if err := db.Create(&r2).Error; err != nil {
		t.Fatalf("create r2 failed: %v", err)
	}
	f1 := model.MedicalFile{RecordID: r1.ID, FileName: "v1.pdf", FileType: "pdf", EncryptedDEK: v1EncDEK, IVNonce: v1IVB64}
	f2 := model.MedicalFile{RecordID: r2.ID, FileName: "v2.pdf", FileType: "pdf", EncryptedDEK: v2EncDEK, IVNonce: v2IVB64}
	db.Create(&f1)
	db.Create(&f2)
	t.Cleanup(func() {
		db.Unscoped().Delete(&model.MedicalFile{}, []uint64{f1.ID, f2.ID})
		db.Unscoped().Delete(&model.MedicalRecord{}, []uint64{r1.ID, r2.ID})
	})

	// 2. 仅对测试记录范围执行分页 (batchSize=1) dry-run 与 live 轮转
	scopeIDs := []uint64{f1.ID, f2.ID}
	dryReport, err := rekeyDatabase(db, oldKey, newKey, 1, true, scopeIDs)
	if err != nil {
		t.Fatalf("dry-run rekey failed: %v", err)
	}
	if dryReport.Rotated != 2 || dryReport.Failed != 0 {
		t.Fatalf("unexpected dry-run report: %+v", dryReport)
	}
	// dry-run 不得写库
	var checkF1 model.MedicalFile
	db.First(&checkF1, f1.ID)
	if checkF1.EncryptedDEK != v1EncDEK {
		t.Fatalf("dry-run mutated database")
	}

	// 3. Live 事务分页轮转 + 校验
	liveReport, err := rekeyDatabase(db, oldKey, newKey, 1, false, scopeIDs)
	if err != nil {
		t.Fatalf("live rekey failed: %v", err)
	}
	if liveReport.Rotated != 2 || liveReport.Failed != 0 {
		t.Fatalf("unexpected live report: %+v", liveReport)
	}

	var updatedF1, updatedF2 model.MedicalFile
	db.First(&updatedF1, f1.ID)
	db.First(&updatedF2, f2.ID)
	wantPrefix := "v2:" + crypto.ComputeKEKID(newKey) + ":"
	if !strings.HasPrefix(updatedF1.EncryptedDEK, wantPrefix) || !strings.HasPrefix(updatedF2.EncryptedDEK, wantPrefix) {
		t.Fatalf("expected both DEKs upgraded to %s, got f1=%s f2=%s", wantPrefix, updatedF1.EncryptedDEK, updatedF2.EncryptedDEK)
	}
	dec1, err := crypto.DecryptMedicalFile(cipherV1, updatedF1.EncryptedDEK, v1IVB64, 4, recV1No, newKey)
	if err != nil || !bytes.Equal(dec1, plainV1) {
		t.Fatalf("rekeyed f1 decrypt failed: %v", err)
	}
	dec2, err := crypto.DecryptMedicalFile(cipherV2, updatedF2.EncryptedDEK, v2IVB64, 4, recV2No, newKey)
	if err != nil || !bytes.Equal(dec2, plainV2) {
		t.Fatalf("rekeyed f2 decrypt failed: %v", err)
	}

	// 4. 幂等重跑：已轮转记录应跳过并验证通过，不报错
	rerunReport, err := rekeyDatabase(db, oldKey, newKey, 1, false, scopeIDs)
	if err != nil {
		t.Fatalf("idempotent rerun failed: %v", err)
	}
	if rerunReport.SkippedAlreadyRotated != 2 || rerunReport.Failed != 0 {
		t.Fatalf("expected 2 skipped already rotated, got %+v", rerunReport)
	}
}
