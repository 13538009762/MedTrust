package main

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/crypto"
	"medtrust-backend/repository"
)

func TestWave5_RekeyKeyResolutionAndRollbackCounts(t *testing.T) {
	k1 := []byte("1111111111111111111111111111111a")
	k2 := []byte("2222222222222222222222222222222b")
	k3 := []byte("3333333333333333333333333333333c")

	// 1. 二次轮转：MASTER=K2, PREV=K1, NEW=K3 -> primary=K2, fallback=K1
	cfg := &config.Config{}
	cfg.Security.AESMasterKey = string(k2)
	cfg.Security.AESPreviousMasterKey = string(k1)
	p, fb, err := resolveOldKeysForRekey("", cfg, k3)
	if err != nil || !bytes.Equal(p, k2) || !bytes.Equal(fb, k1) {
		t.Fatalf("expected primary=K2 fallback=K1, got err=%v p=%q fb=%q", err, string(p), string(fb))
	}

	// 2. 切换后首轮：MASTER=K2, PREV=K1, NEW=K2 -> primary=K1, fallback=nil
	p2, fb2, err := resolveOldKeysForRekey("", cfg, k2)
	if err != nil || !bytes.Equal(p2, k1) || len(fb2) != 0 {
		t.Fatalf("expected primary=K1 fallback=nil, got err=%v p=%q fb=%q", err, string(p2), string(fb2))
	}

	// 3. 事务回滚时不得虚报 Rotated 数量
	if _, err := config.LoadConfig("../../config/config.yaml"); err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	db, err := repository.InitDB()
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	ts := time.Now().UnixNano()
	rec := model.MedicalRecord{RecordNo: fmt.Sprintf("REC_W5RK_%d", ts), PatientID: 4, DoctorID: 2, HospitalID: 1, DataType: "EMR", Status: "COMPLETED"}
	db.Create(&rec)
	_, dekOK, ivOK, _, err := crypto.EncryptMedicalFile([]byte("valid"), 4, rec.RecordNo, k1)
	if err != nil {
		t.Fatalf("EncryptMedicalFile failed: %v", err)
	}
	fOK := model.MedicalFile{RecordID: rec.ID, FileName: "ok.pdf", FileType: "pdf", EncryptedDEK: dekOK, IVNonce: ivOK}
	fBad := model.MedicalFile{RecordID: rec.ID, FileName: "bad_dek.pdf", FileType: "pdf", EncryptedDEK: "v2:00000000:!!!not-valid-base64!!!", IVNonce: ivOK}
	if err := db.Create(&fOK).Error; err != nil {
		t.Fatalf("create fOK failed: %v", err)
	}
	if err := db.Create(&fBad).Error; err != nil {
		t.Fatalf("create fBad failed: %v", err)
	}
	t.Cleanup(func() {
		db.Unscoped().Delete(&model.MedicalFile{}, []uint64{fOK.ID, fBad.ID})
		db.Unscoped().Delete(&model.MedicalRecord{}, rec.ID)
	})

	rep, err := rekeyDatabaseWithFallback(db, k1, nil, k2, 10, false, []uint64{fOK.ID, fBad.ID})
	if err == nil {
		t.Fatalf("expected batch failure on corrupted DEK")
	}
	if rep.Rotated != 0 || rep.Failed != 1 {
		t.Fatalf("expected Rotated=0 Failed=1 on rolled-back batch, got %+v", rep)
	}
	var checkOK model.MedicalFile
	db.First(&checkOK, fOK.ID)
	if checkOK.EncryptedDEK != dekOK {
		t.Fatalf("expected fOK rolled back to original DEK")
	}
}
