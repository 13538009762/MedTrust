package service_test

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/crypto"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func TestVerification_AuthenticRecordPasses(t *testing.T) {
	cfg, err := config.LoadConfig("../config/config.yaml")
	if err != nil {
		t.Fatalf("Load config failed: %v", err)
	}
	_, err = repository.InitDB()
	if err != nil {
		t.Fatalf("Init DB failed: %v", err)
	}

	tempLedger := t.TempDir()
	tempIPFS := t.TempDir()
	blockchain.InitBlockchainService(tempLedger, blockchain.FabricGatewayConfig{Mode: "local"})
	service.InitMedicalService(cfg.IPFS.APIURL, tempIPFS)

	// 创建可信病历并执行真实 AES-256-GCM 加密与 IPFS 密文存储
	recordNo := fmt.Sprintf("REC_VERIFY_%d", time.Now().UnixNano())
	fileData := []byte("可信病历存证数据")
	masterKey := cfg.GetAESMasterKey()
	cipherData, encDEK, ivNonce, fileHash, err := crypto.EncryptMedicalFile(fileData, 1001, recordNo, masterKey)
	if err != nil {
		t.Fatalf("EncryptMedicalFile failed: %v", err)
	}
	cid, err := service.DefaultMedicalService.GetIPFSService().Add(cipherData)
	if err != nil {
		t.Fatalf("IPFS Add failed: %v", err)
	}

	rec := model.MedicalRecord{
		RecordNo:      recordNo,
		PatientID:     1001,
		DoctorID:      2001,
		HospitalID:    1,
		DataType:      "门诊",
		Symptoms:      "咳嗽发热",
		Diagnosis:     "急性支气管炎",
		TreatmentPlan: "对症止咳化痰",
		SyncStatus:    service.SyncStatusCompleted,
		CreatedAt:     time.Now(),
	}
	repository.DB.Create(&rec)
	defer repository.DB.Delete(&rec)

	f := model.MedicalFile{
		RecordID:     rec.ID,
		FileName:     "verify_cert.pdf",
		FileType:     "pdf",
		FileSize:     uint64(len(fileData)),
		IPFSCID:      cid,
		EncryptedDEK: encDEK,
		IVNonce:      ivNonce,
		FileHash:     fileHash,
		CreatedAt:    time.Now(),
	}
	repository.DB.Create(&f)
	defer repository.DB.Delete(&f)
	rec.Files = []model.MedicalFile{f}

	clinicalHash := service.ComputeRecordHash(&rec)

	// 提交区块链上链存证
	txID, height, err := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", recordNo, map[string]interface{}{
		"record_no":     recordNo,
		"patient_id":    rec.PatientID,
		"doctor_id":     rec.DoctorID,
		"hospital_id":   rec.HospitalID,
		"cid":           f.IPFSCID,
		"file_hash":     fileHash,
		"clinical_hash": clinicalHash,
		"data_type":     rec.DataType,
		"create_time":   rec.CreatedAt.Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("CommitAsset failed: %v", err)
	}

	repository.DB.Model(&rec).Updates(map[string]interface{}{
		"fabric_tx_id": txID,
		"block_height": height,
	})

	// 1. 测试初始真实病历：校验必须通过
	res, err := service.DefaultVerificationService.Verify(rec.ID)
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if !res.Verified {
		t.Fatalf("真实未经篡改的病历预期 Verified=true，但为 false (Message: %s)", res.Message)
	}

	// 2. 测试黑客模拟篡改演练 (修改诊断与医嘱)：校验必须拦截报警
	tamperRes, err := service.DefaultVerificationService.SimulateTamper(rec.ID)
	if err != nil {
		t.Fatalf("SimulateTamper failed: %v", err)
	}
	if tamperRes.Verified {
		t.Fatalf("数据被篡改后预期 Verified=false 报警，但仍返回 true")
	}

	// 3. 测试一键恢复：恢复后校验必须再次通过
	restoreRes, err := service.DefaultVerificationService.RestoreTamperedRecord(rec.ID)
	if err != nil {
		t.Fatalf("RestoreTamperedRecord failed: %v", err)
	}
	if !restoreRes.Verified {
		t.Fatalf("数据恢复后预期 Verified=true，但仍为 false")
	}

	// 4. 测试 IPFS 密文或 DEK 被篡改：第一阶段 AES-256-GCM 验签必须拦截报警
	repository.DB.Model(&f).Update("encrypted_dek", "dGFtcGVyZWRfZGVrX2Jhc2U2NF9pbnZhbGlkX3RhZw==")
	ipfsTamperRes, err := service.DefaultVerificationService.Verify(rec.ID)
	if err != nil {
		t.Fatalf("Verify after IPFS/DEK tamper failed: %v", err)
	}
	if ipfsTamperRes.Verified || (len(ipfsTamperRes.Stages) > 0 && ipfsTamperRes.Stages[0].Passed) {
		t.Fatalf("IPFS 密文/DEK 被篡改后预期 Verified=false 且 Stage1.Passed=false，但返回 Verified=%v", ipfsTamperRes.Verified)
	}
}

func TestVerification_MissingLedgerAsset(t *testing.T) {
	cfg, err := config.LoadConfig("../config/config.yaml")
	if err != nil {
		t.Fatalf("Load config failed: %v", err)
	}
	_, err = repository.InitDB()
	if err != nil {
		t.Fatalf("Init DB failed: %v", err)
	}

	tempLedger := t.TempDir()
	tempIPFS := t.TempDir()
	blockchain.InitBlockchainService(tempLedger, blockchain.FabricGatewayConfig{Mode: "local"})
	service.InitMedicalService(cfg.IPFS.APIURL, tempIPFS)

	// 创建未上链的孤立病历
	orphanRec := model.MedicalRecord{
		RecordNo:   fmt.Sprintf("REC_ORPHAN_%d", time.Now().UnixNano()),
		PatientID:  1002,
		DoctorID:   2002,
		HospitalID: 1,
		Diagnosis:  "未上链病历",
		CreatedAt:  time.Now(),
	}
	repository.DB.Create(&orphanRec)
	defer repository.DB.Delete(&orphanRec)

	res, err := service.DefaultVerificationService.Verify(orphanRec.ID)
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	// 链上存证缺失必须被判定为不可信/篡改
	if res.Verified {
		t.Fatalf("链上存证缺失的病历必须判定为 Verified=false，但返回了 true")
	}
}

func TestVerification_LegacyDefaultSecretDecryptCompatibility(t *testing.T) {
	cfg, err := config.LoadConfig("../config/config.yaml")
	if err != nil {
		t.Fatalf("Load config failed: %v", err)
	}
	tempIPFS := t.TempDir()
	service.InitMedicalService(cfg.IPFS.APIURL, tempIPFS)

	plain := []byte("%PDF-1.4 legacy medical record attachment")
	patientID := uint64(4)
	recordNo := fmt.Sprintf("ENC_LEGACY_%d", time.Now().UnixNano())

	// 1. 模拟升级 WP-09 前（未配置独立环境变量时使用 DefaultMasterSecret）生成的旧派生密文
	t.Setenv("MEDTRUST_CRYPTO_MASTER_KEY", "")
	t.Setenv("AES_MASTER_KEY", "")
	legacyPack, legacyHash, err := crypto.EncryptRecordFile(plain, patientID, recordNo)
	if err != nil {
		t.Fatalf("EncryptRecordFile failed: %v", err)
	}
	cid, err := service.DefaultMedicalService.GetIPFSService().Add(legacyPack)
	if err != nil {
		t.Fatalf("IPFS Add failed: %v", err)
	}

	rec := &model.MedicalRecord{RecordNo: recordNo, PatientID: patientID}
	file := &model.MedicalFile{FileName: "临床就诊规范归档凭据_" + recordNo + ".pdf", IPFSCID: cid, FileHash: legacyHash}

	// 2. 启用独立 AES_MASTER_KEY 后，非生产模式应能向下兼容解密历史旧密文并精准校验哈希
	t.Setenv("AES_MASTER_KEY", "k7R9vX2mL4pQ8sY1wZ3bN5cE7tH9uI0j")
	origEnv := config.AppConfig.AppEnv
	config.AppConfig.AppEnv = "demo"
	defer func() { config.AppConfig.AppEnv = origEnv }()

	decBytes, decHash, decErr := service.DefaultMedicalService.DecryptFileAndComputeHash(rec, file)
	if decErr != nil {
		t.Fatalf("expected legacy compatibility decryption to succeed in demo mode, got: %v", decErr)
	}
	if string(decBytes) != string(plain) || decHash != legacyHash {
		t.Fatalf("decrypted content/hash mismatch: got hash=%s want=%s", decHash, legacyHash)
	}

	// 3. 生产模式下禁止回退内置默认密钥
	config.AppConfig.AppEnv = "production"
	if _, _, prodErr := service.DefaultMedicalService.DecryptFileAndComputeHash(rec, file); prodErr == nil {
		t.Fatalf("production mode must NOT fall back to DefaultMasterSecret")
	}
}

func TestVerification_MultiFileChainHashCompatibility(t *testing.T) {
	cfg, err := config.LoadConfig("../config/config.yaml")
	if err != nil {
		t.Fatalf("Load config failed: %v", err)
	}
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("Init DB failed: %v", err)
	}

	tempLedger := t.TempDir()
	tempIPFS := t.TempDir()
	blockchain.InitBlockchainService(tempLedger, blockchain.FabricGatewayConfig{Mode: "local"})
	service.InitMedicalService(cfg.IPFS.APIURL, tempIPFS)

	recordNo := fmt.Sprintf("REC_MULTI_%d", time.Now().UnixNano())
	rec := model.MedicalRecord{
		RecordNo:      recordNo,
		PatientID:     1009,
		DoctorID:      2009,
		HospitalID:    1,
		DataType:      "OUTPATIENT",
		EncounterType: "OUTPATIENT",
		Status:        "COMPLETED",
		Diagnosis:     "多附件归档核验回归测试",
		TreatmentPlan: "常规随访复查",
		CreatedAt:     time.Now(),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("Create record failed: %v", err)
	}
	defer repository.DB.Unscoped().Delete(&model.MedicalRecord{}, rec.ID)

	imgPlain := []byte("ORIGINAL_LAB_IMAGE_BYTES_01")
	archivePlain := []byte("%PDF-1.4 ARCHIVE_RECEIPT_BYTES_02")
	masterKey := config.AppConfig.GetAESMasterKey()
	imgCipher, imgDEK, imgIV, imgHash, err := crypto.EncryptMedicalFile(imgPlain, rec.PatientID, rec.RecordNo, masterKey)
	if err != nil {
		t.Fatalf("EncryptMedicalFile (img) failed: %v", err)
	}
	imgCID, err := service.DefaultMedicalService.GetIPFSService().Add(imgCipher)
	if err != nil {
		t.Fatalf("IPFS Add (img) failed: %v", err)
	}
	cipherData, encDEK, ivNonce, archiveHash, err := crypto.EncryptMedicalFile(archivePlain, rec.PatientID, rec.RecordNo, masterKey)
	if err != nil {
		t.Fatalf("EncryptMedicalFile failed: %v", err)
	}
	archiveCID, err := service.DefaultMedicalService.GetIPFSService().Add(cipherData)
	if err != nil {
		t.Fatalf("IPFS Add failed: %v", err)
	}

	fImg := model.MedicalFile{RecordID: rec.ID, FileName: "检验影像_01.png", FileHash: imgHash, IPFSCID: imgCID, EncryptedDEK: imgDEK, IVNonce: imgIV}
	fArc := model.MedicalFile{RecordID: rec.ID, FileName: "临床就诊规范归档凭据_" + recordNo + ".pdf", FileHash: archiveHash, IPFSCID: archiveCID, EncryptedDEK: encDEK, IVNonce: ivNonce}
	repository.DB.Create(&fImg)
	repository.DB.Create(&fArc)
	defer func() {
		repository.DB.Unscoped().Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
	}()

	// 链上 file_hash 锚定首个上传的检验影像哈希，主归档凭据位于末尾且完整加密
	clinicalHash := service.ComputeRecordHash(&rec)
	txID, height, commitErr := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", rec.RecordNo, map[string]interface{}{
		"record_no":     rec.RecordNo,
		"patient_id":    rec.PatientID,
		"doctor_id":     rec.DoctorID,
		"hospital_id":   rec.HospitalID,
		"cid":           archiveCID,
		"file_hash":     imgHash,
		"clinical_hash": clinicalHash,
		"data_type":     rec.DataType,
		"create_time":   rec.CreatedAt.Format(time.RFC3339),
	})
	if commitErr != nil {
		t.Fatalf("CommitAsset failed: %v", commitErr)
	}
	repository.DB.Model(&rec).Updates(map[string]interface{}{
		"fabric_tx_id": txID,
		"block_height": height,
	})

	// 1. 多附件记录在主归档凭据与链上首个附件均真实一致时，Verify 与 VerifyRecord 均应通过
	res, err := service.DefaultVerificationService.Verify(rec.ID)
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if !res.Verified {
		t.Fatalf("expected multi-file record Verify=true, got false: %s", res.Message)
	}

	repository.DB.Preload("Files").First(&rec, rec.ID)
	service.DefaultMedicalService.VerifyRecord(&rec)
	if !rec.Verified || rec.IsTampered {
		t.Fatalf("expected multi-file VerifyRecord Verified=true IsTampered=false, got reason=%s", rec.TamperReason)
	}

	// 2. 若将主归档凭据对应 IPFS 内容替换为另一个可解密密文（与 primaryFile.FileHash 不符），仍必须判定篡改
	badPlain := []byte("TAMPERED_PDF_PAYLOAD")
	badCipher, badDEK, badIV, _, _ := crypto.EncryptMedicalFile(badPlain, rec.PatientID, rec.RecordNo, masterKey)
	badCID, _ := service.DefaultMedicalService.GetIPFSService().Add(badCipher)
	repository.DB.Model(&fArc).Updates(map[string]interface{}{"ipfs_cid": badCID, "encrypted_dek": badDEK, "iv_nonce": badIV})

	tamperedRes, err := service.DefaultVerificationService.Verify(rec.ID)
	if err != nil {
		t.Fatalf("Verify after tamper failed: %v", err)
	}
	if tamperedRes.Verified || (len(tamperedRes.Stages) > 0 && tamperedRes.Stages[0].Passed) {
		t.Fatalf("expected tampered primary attachment to fail verification even with sibling file on chain")
	}
}

// TestVerification_ExpandedFieldsAndNoBootOverwrite 验证：
// 1. 现病史(PresentIllness)、生命体征(VitalSigns)、检查结果(ExamResult) 等扩充临床字段遭篡改时可被 ComputeRecordHash / VerifyRecord 捕获；
// 2. EnsureBaselineLedgerAnchored 绝不会在服务重启时覆写已上链非种子病历的被篡改哈希。
func TestVerification_ExpandedFieldsAndNoBootOverwrite(t *testing.T) {
	cfg, err := config.LoadConfig("../config/config.yaml")
	if err != nil {
		t.Fatalf("Load config failed: %v", err)
	}
	if _, err = repository.InitDB(); err != nil {
		t.Fatalf("Init DB failed: %v", err)
	}
	tempDir := t.TempDir()
	blockchain.InitBlockchainService(filepath.Join(tempDir, "ledger"), blockchain.FabricGatewayConfig{Mode: "mock"})
	service.InitMedicalService("mock", cfg.IPFS.APIURL, filepath.Join(tempDir, "ipfs"))

	ts := time.Now().UnixNano()
	recNo := fmt.Sprintf("REC_EXP_%d", ts)
	masterKey := config.AppConfig.GetAESMasterKey()
	cipherData, encDEK, ivNonce, fileHash, err := crypto.EncryptMedicalFile([]byte("EXPANDED_FIELDS_ARCHIVE"), 1, recNo, masterKey)
	if err != nil {
		t.Fatalf("EncryptMedicalFile failed: %v", err)
	}
	cid, err := service.DefaultMedicalService.GetIPFSService().Add(cipherData)
	if err != nil {
		t.Fatalf("IPFS Add failed: %v", err)
	}

	rec := model.MedicalRecord{
		RecordNo:         recNo,
		PatientID:        1,
		DoctorID:         1,
		HospitalID:       1,
		DataType:         "EMR",
		EncounterType:    "OUTPATIENT",
		DepartmentName:   "心内科",
		ChiefComplaint:   "胸闷气促1天",
		PresentIllness:   "昨日起无明显诱因胸闷",
		VitalSigns:       "BP 120/80mmHg, HR 72bpm",
		InitialDiagnosis: "待查胸闷",
		DiagnosticBasis:  "结合心电图与肌钙蛋白排査",
		ExamItems:        "心电图",
		ExamResult:       "窦性心律，未见ST段抬高",
		Diagnosis:        "稳定型心绞痛待排",
		Symptoms:         "胸闷",
		TreatmentPlan:    "休息并复查",
		CreatedAt:        time.Now(),
	}
	repository.DB.Create(&rec)
	fRec := model.MedicalFile{RecordID: rec.ID, FileName: "归档_" + recNo + ".pdf", FileHash: fileHash, IPFSCID: cid, EncryptedDEK: encDEK, IVNonce: ivNonce}
	repository.DB.Create(&fRec)
	defer func() {
		repository.DB.Unscoped().Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, rec.ID)
	}()

	repository.DB.Preload("Files").First(&rec, rec.ID)
	origClinicalHash := service.ComputeRecordHash(&rec)
	txID, height, err := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", recNo, map[string]interface{}{
		"record_no":     recNo,
		"patient_id":    rec.PatientID,
		"doctor_id":     rec.DoctorID,
		"hospital_id":   rec.HospitalID,
		"cid":           cid,
		"file_hash":     fileHash,
		"clinical_hash": origClinicalHash,
		"data_type":     rec.DataType,
		"create_time":   rec.CreatedAt.Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("CommitAsset failed: %v", err)
	}
	repository.DB.Model(&rec).Updates(map[string]interface{}{"fabric_tx_id": txID, "block_height": height})

	// 恶意篡改 VitalSigns 与 ExamResult (历史 9 字段哈希无法发现的字段)
	repository.DB.Model(&rec).Updates(map[string]interface{}{
		"vital_signs": "BP 210/130mmHg (TAMPERED)",
		"exam_result": "急性前壁ST段弓背抬高 (TAMPERED)",
	})

	// 重启锚定检查绝不可将篡改后哈希覆盖回链上账本
	service.EnsureBaselineLedgerAnchored()
	chainAfterBoot, exists := blockchain.DefaultService.QueryAsset(recNo)
	if !exists || chainAfterBoot == nil || fmt.Sprintf("%v", chainAfterBoot["clinical_hash"]) != origClinicalHash {
		t.Fatalf("EnsureBaselineLedgerAnchored 不应覆盖已有链上 clinical_hash! got=%v want=%s", chainAfterBoot, origClinicalHash)
	}

	// 验真必须捕获到 VitalSigns / ExamResult 篡改
	res, err := service.DefaultVerificationService.Verify(rec.ID)
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if res.Verified {
		t.Fatalf("篡改 VitalSigns / ExamResult 后 Verify 必须失败")
	}
}

func TestVerification_V2OwnershipAllAttachmentsAndV1SeedCompat(t *testing.T) {
	cfg, err := config.LoadConfig("../config/config.yaml")
	if err != nil {
		t.Fatalf("Load config failed: %v", err)
	}
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("Init DB failed: %v", err)
	}
	tempDir := t.TempDir()
	blockchain.InitBlockchainService(filepath.Join(tempDir, "ledger"), blockchain.FabricGatewayConfig{Mode: "mock"})
	service.InitMedicalService("mock", cfg.IPFS.APIURL, filepath.Join(tempDir, "ipfs"))

	masterKey := config.AppConfig.GetAESMasterKey()
	now := time.Now().UTC().Truncate(time.Second)

	// 0. CRLF -> LF normalization determinism in ComputeRecordHashV2
	rLF := &model.MedicalRecord{RecordNo: "NORM_1", PatientID: 1, DoctorID: 2, HospitalID: 1, Title: "病历", Diagnosis: "A\nB", CreatedAt: now}
	rCRLF := &model.MedicalRecord{RecordNo: "NORM_1", PatientID: 1, DoctorID: 2, HospitalID: 1, Title: "病历", Diagnosis: "A\r\nB", CreatedAt: now}
	if service.ComputeRecordHashV2(rLF) != service.ComputeRecordHashV2(rCRLF) {
		t.Fatalf("ComputeRecordHashV2 must normalize \\r\\n to \\n")
	}

	// 1. Legacy v1 seed record compatibility: anchored using ComputeRecordHashWithFileHash (v1) -> MUST still verify true
	v1RecNo := fmt.Sprintf("REC20250501_V1_%d", time.Now().UnixNano())
	v1Plain := []byte("v1 legacy seed file")
	v1Cipher, v1DEK, v1IV, v1FileHash, err := crypto.EncryptMedicalFile(v1Plain, 4, v1RecNo, masterKey)
	if err != nil {
		t.Fatalf("Encrypt v1 failed: %v", err)
	}
	v1CID, err := service.DefaultMedicalService.GetIPFSService().Add(v1Cipher)
	if err != nil {
		t.Fatalf("IPFS Add v1 failed: %v", err)
	}
	v1Rec := model.MedicalRecord{
		RecordNo:       v1RecNo,
		PatientID:      4,
		DoctorID:       2,
		HospitalID:     1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		EncounterType:  "OUTPATIENT",
		Diagnosis:      "劳力性心绞痛",
		TreatmentPlan:  "单硝酸异山梨酯",
		Status:         "COMPLETED",
		SyncStatus:     service.SyncStatusCompleted,
		CreatedAt:      now,
	}
	repository.DB.Create(&v1Rec)
	v1File := model.MedicalFile{RecordID: v1Rec.ID, FileName: "规范诊疗记录_" + v1RecNo + ".pdf", FileType: "pdf", IPFSCID: v1CID, FileHash: v1FileHash, EncryptedDEK: v1DEK, IVNonce: v1IV, CreatedAt: now}
	repository.DB.Create(&v1File)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("record_id = ?", v1Rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, v1Rec.ID)
	})
	v1Hash := service.ComputeRecordHashWithFileHash(&v1Rec, v1FileHash)
	v1Tx, v1H, err := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", v1RecNo, map[string]interface{}{
		"record_no":     v1RecNo,
		"patient_id":    v1Rec.PatientID,
		"doctor_id":     v1Rec.DoctorID,
		"hospital_id":   v1Rec.HospitalID,
		"cid":           v1CID,
		"file_hash":     v1FileHash,
		"clinical_hash": v1Hash,
	})
	if err != nil {
		t.Fatalf("CommitAsset v1 failed: %v", err)
	}
	repository.DB.Model(&v1Rec).Updates(map[string]interface{}{"fabric_tx_id": v1Tx, "block_height": v1H})
	v1Res, err := service.DefaultVerificationService.Verify(v1Rec.ID)
	if err != nil || !v1Res.Verified {
		t.Fatalf("legacy v1 seed record must remain Verified=true, got verified=%v msg=%s err=%v", v1Res.Verified, v1Res.Message, err)
	}

	// 2. V2 record: test ownership tampering, missing medical_files, and appended forged attachment
	v2RecNo := fmt.Sprintf("REC_V2_%d", time.Now().UnixNano())
	v2Plain := []byte("v2 authentic pdf bytes")
	v2Cipher, v2DEK, v2IV, v2FileHash, _ := crypto.EncryptMedicalFile(v2Plain, 4, v2RecNo, masterKey)
	v2CID, _ := service.DefaultMedicalService.GetIPFSService().Add(v2Cipher)
	v2Rec := model.MedicalRecord{
		RecordNo:       v2RecNo,
		PatientID:      4,
		DoctorID:       2,
		HospitalID:     1,
		Title:          "心血管门诊归档",
		DepartmentName: "心内科",
		DataType:       "EMR",
		EncounterType:  "OUTPATIENT",
		Diagnosis:      "冠心病",
		TreatmentPlan:  "阿托伐他汀",
		ExamDoctor:     "刘主管",
		ExamTime:       "2026-06-15 10:00:00",
		Status:         "COMPLETED",
		SyncStatus:     service.SyncStatusCompleted,
		CreatedAt:      now,
	}
	repository.DB.Create(&v2Rec)
	v2File := model.MedicalFile{RecordID: v2Rec.ID, FileName: "临床就诊规范归档凭据_" + v2RecNo + ".pdf", FileType: "pdf", IPFSCID: v2CID, FileHash: v2FileHash, EncryptedDEK: v2DEK, IVNonce: v2IV, CreatedAt: now}
	repository.DB.Create(&v2File)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("record_id = ?", v2Rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, v2Rec.ID)
	})
	v2Rec.Files = []model.MedicalFile{v2File}
	v2Hash := service.ComputeRecordHashV2(&v2Rec)
	v2Tx, v2H, err := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", v2RecNo, map[string]interface{}{
		"record_no":     v2RecNo,
		"patient_id":    v2Rec.PatientID,
		"doctor_id":     v2Rec.DoctorID,
		"hospital_id":   v2Rec.HospitalID,
		"cid":           v2CID,
		"file_hash":     v2FileHash,
		"clinical_hash": v2Hash,
	})
	if err != nil {
		t.Fatalf("CommitAsset v2 failed: %v", err)
	}
	repository.DB.Model(&v2Rec).Updates(map[string]interface{}{"fabric_tx_id": v2Tx, "block_height": v2H})

	// 2a. Clean v2 record passes
	okRes, err := service.DefaultVerificationService.Verify(v2Rec.ID)
	if err != nil || !okRes.Verified {
		t.Fatalf("clean v2 record must pass Verify, got verified=%v msg=%s err=%v", okRes.Verified, okRes.Message, err)
	}

	// 2b. Tamper doctor_id & hospital_id -> MUST be detected!
	repository.DB.Model(&v2Rec).Updates(map[string]interface{}{"doctor_id": 999, "hospital_id": 99})
	ownRes, _ := service.DefaultVerificationService.Verify(v2Rec.ID)
	if ownRes.Verified {
		t.Fatalf("tampering doctor_id/hospital_id MUST fail verification")
	}
	repository.DB.Model(&v2Rec).Updates(map[string]interface{}{"doctor_id": 2, "hospital_id": 1})

	// 2c. Append a validly encrypted forged 2nd attachment -> MUST be detected!
	forgedPlain := []byte("FORGED_ARCHIVE_ATTACHMENT")
	forgedCipher, forgedDEK, forgedIV, forgedHash, _ := crypto.EncryptMedicalFile(forgedPlain, 4, v2RecNo, masterKey)
	forgedCID, _ := service.DefaultMedicalService.GetIPFSService().Add(forgedCipher)
	forgedFile := model.MedicalFile{RecordID: v2Rec.ID, FileName: "临床就诊规范归档凭据_forged.pdf", FileType: "pdf", IPFSCID: forgedCID, FileHash: forgedHash, EncryptedDEK: forgedDEK, IVNonce: forgedIV, CreatedAt: now}
	repository.DB.Create(&forgedFile)
	forgedRes, _ := service.DefaultVerificationService.Verify(v2Rec.ID)
	if forgedRes.Verified {
		t.Fatalf("appending forged 2nd archive attachment MUST fail verification")
	}
	repository.DB.Unscoped().Delete(&forgedFile)

	// 2d. Delete all medical_files rows -> MUST be detected (stage1 fail)!
	repository.DB.Unscoped().Where("record_id = ?", v2Rec.ID).Delete(&model.MedicalFile{})
	missingFileRes, _ := service.DefaultVerificationService.Verify(v2Rec.ID)
	if missingFileRes.Verified || (len(missingFileRes.Stages) > 0 && missingFileRes.Stages[0].Passed) {
		t.Fatalf("deleting medical_files MUST fail Stage 1 and Verify")
	}
}

func TestVerification_Stage3SyncStatusAndReversibleTamper(t *testing.T) {
	cfg, _ := config.LoadConfig("../config/config.yaml")
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("Init DB failed: %v", err)
	}
	tempDir := t.TempDir()
	blockchain.InitBlockchainService(filepath.Join(tempDir, "ledger"), blockchain.FabricGatewayConfig{Mode: "mock"})
	service.InitMedicalService("mock", cfg.IPFS.APIURL, filepath.Join(tempDir, "ipfs"))

	masterKey := config.AppConfig.GetAESMasterKey()
	now := time.Now().UTC().Truncate(time.Second)
	recNo := fmt.Sprintf("REC_ST3_%d", time.Now().UnixNano())
	cipherData, encDEK, ivNonce, fileHash, _ := crypto.EncryptMedicalFile([]byte("stage3 test pdf"), 4, recNo, masterKey)
	cid, _ := service.DefaultMedicalService.GetIPFSService().Add(cipherData)

	rec := model.MedicalRecord{
		RecordNo:       recNo,
		PatientID:      4,
		DoctorID:       2,
		HospitalID:     1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		EncounterType:  "OUTPATIENT",
		Diagnosis:      "原发性高血压",
		TreatmentPlan:  "氨氯地平 5mg qd",
		Status:         "COMPLETED",
		SyncStatus:     service.SyncStatusNeedsReconciliation,
		CreatedAt:      now,
	}
	repository.DB.Create(&rec)
	f := model.MedicalFile{RecordID: rec.ID, FileName: "归档凭据_" + recNo + ".pdf", FileType: "pdf", IPFSCID: cid, FileHash: fileHash, EncryptedDEK: encDEK, IVNonce: ivNonce, CreatedAt: now}
	repository.DB.Create(&f)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, rec.ID)
	})
	rec.Files = []model.MedicalFile{f}
	h := service.ComputeRecordHashV2(&rec)
	txID, height, _ := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", recNo, map[string]interface{}{
		"record_no": recNo, "patient_id": rec.PatientID, "doctor_id": rec.DoctorID, "hospital_id": rec.HospitalID,
		"cid": cid, "file_hash": fileHash, "clinical_hash": h,
	})
	repository.DB.Model(&rec).Updates(map[string]interface{}{"fabric_tx_id": txID, "block_height": height})

	// 1. SyncStatus == NEEDS_RECONCILIATION -> Stage 3 MUST fail and Verified MUST be false
	res, err := service.DefaultVerificationService.Verify(rec.ID)
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if res.Verified || len(res.Stages) < 3 || res.Stages[2].Passed {
		t.Fatalf("expected Verified=false and Stage3.Passed=false when SyncStatus=NEEDS_RECONCILIATION, got verified=%v stage3=%+v", res.Verified, res.Stages[2])
	}

	// Restore SyncStatus=COMPLETED and verify reversible SimulateTamper even across process restart (fresh VerificationService without in-memory backup)
	repository.DB.Model(&rec).Update("sync_status", service.SyncStatusCompleted)
	if _, err := service.DefaultVerificationService.SimulateTamper(rec.ID); err != nil {
		t.Fatalf("SimulateTamper failed: %v", err)
	}
	freshVerifier := &service.VerificationService{}
	restored, err := freshVerifier.RestoreTamperedRecord(rec.ID)
	if err != nil {
		t.Fatalf("RestoreTamperedRecord without memory backup failed: %v", err)
	}
	if !restored.Verified {
		t.Fatalf("expected reversible SimulateTamper to restore exact Diagnosis & TreatmentPlan and pass Verify even without memory backup, got msg=%s", restored.Message)
	}
}

func TestUploadRecord_TransactionalOutboxPreservesIPFSOnChainFailure(t *testing.T) {
	cfg, _ := config.LoadConfig("../config/config.yaml")
	db, err := repository.InitDB()
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	repository.SeedInitialData(db)

	docLi, err := repository.DefaultUserRepository.FindByUsername("doc_li")
	if err != nil {
		t.Fatalf("missing doc_li: %v", err)
	}
	patZhang, err := repository.DefaultUserRepository.FindByUsername("pat_zhang")
	if err != nil {
		t.Fatalf("missing pat_zhang: %v", err)
	}

	tempIPFS := t.TempDir()
	service.InitMedicalService("mock", cfg.IPFS.APIURL, tempIPFS)

	// Point blockchain to an offline Fabric gateway so CommitAsset fails deterministically
	origBC := blockchain.DefaultService
	offlineGW := blockchain.NewFabricGatewayService(blockchain.FabricGatewayConfig{
		Mode:         "fabric",
		Enabled:      true,
		PeerEndpoint: "127.0.0.1:19996",
		TLSCertPath:  "none",
		CertPath:     "none",
		KeyPath:      "none",
	})
	blockchain.DefaultService = offlineGW
	t.Cleanup(func() {
		_ = offlineGW.Close()
		blockchain.DefaultService = origBC
	})

	idemKey := fmt.Sprintf("OUTBOX_TEST_%d", time.Now().UnixNano())
	_, uploadErr := service.DefaultMedicalService.UploadRecord(service.UploadRecordParams{
		DoctorID:       docLi.ID,
		PatientID:      patZhang.ID,
		DataType:       "EMR",
		DepartmentName: "心内科",
		Diagnosis:      "Outbox 防删块测试",
		TreatmentPlan:  "对症观察",
		FileData:       []byte("OUTBOX_PRESERVED_CIPHER_PLAINTEXT"),
		FileName:       "outbox.pdf",
		FileType:       "pdf",
		IdempotencyKey: idemKey,
	})
	if uploadErr == nil {
		t.Fatalf("expected UploadRecord to return error when Fabric is offline")
	}

	// Verify MedicalRecord, MedicalFile, Outbox ConsistencyTask were atomically persisted, AND IPFS block was NOT deleted!
	var persisted model.MedicalRecord
	if err := repository.DB.Preload("Files").Where("doctor_id = ? AND idempotency_key = ?", docLi.ID, idemKey).First(&persisted).Error; err != nil {
		t.Fatalf("expected MedicalRecord to remain persisted via Transactional Outbox when Fabric fails, got err=%v", err)
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("business_id = ?", persisted.RecordNo).Delete(&model.ConsistencyTask{})
		repository.DB.Unscoped().Where("record_id = ?", persisted.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, persisted.ID)
	})
	if len(persisted.Files) == 0 || persisted.Files[0].IPFSCID == "" {
		t.Fatalf("expected MedicalFile with CID to be persisted")
	}
	if _, catErr := service.DefaultMedicalService.GetIPFSService().Cat(persisted.Files[0].IPFSCID); catErr != nil {
		t.Fatalf("IPFS ciphertext block MUST NOT be deleted after DB commit / chain failure: %v", catErr)
	}
	var outbox model.ConsistencyTask
	if err := repository.DB.Where("business_type = ? AND business_id = ? AND status = ?", "MEDICAL_RECORD", persisted.RecordNo, "PENDING_RETRY").First(&outbox).Error; err != nil {
		t.Fatalf("expected durable Outbox ConsistencyTask to exist in DB: %v", err)
	}
}

func TestVerifyRecord_KEKMismatchNotLabeledTamperedAndRolloverPasses(t *testing.T) {
	cfg, err := config.LoadConfig("../config/config.yaml")
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	_, err = repository.InitDB()
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}

	service.InitMedicalService("mock", cfg.IPFS.APIURL, t.TempDir())
	origBC := blockchain.DefaultService
	blockchain.InitBlockchainService(t.TempDir(), blockchain.FabricGatewayConfig{Mode: "local"})
	t.Cleanup(func() {
		blockchain.DefaultService = origBC
	})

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

	recNo := fmt.Sprintf("REC_KEK_MISMATCH_%d", time.Now().UnixNano())
	plain := []byte("%PDF-1.4 KEK rollover test document")
	cipherData, encDEK, ivNonce, fileHash, err := crypto.EncryptMedicalFile(plain, 4, recNo, []byte(keyOld))
	if err != nil {
		t.Fatalf("EncryptMedicalFile failed: %v", err)
	}
	cid, err := service.DefaultMedicalService.GetIPFSService().Add(cipherData)
	if err != nil {
		t.Fatalf("IPFS Add failed: %v", err)
	}

	rec := model.MedicalRecord{
		RecordNo:       recNo,
		PatientID:      4,
		DoctorID:       2,
		HospitalID:     1,
		DataType:       "EMR",
		EncounterType:  "OUTPATIENT",
		DepartmentName: "心内科",
		Diagnosis:      "主密钥轮转不误标篡改测试",
		Status:         "COMPLETED",
		SyncStatus:     service.SyncStatusCompleted,
		IntegrityStatus: "VERIFIED",
		CreatedAt:      time.Now().Truncate(time.Second),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create record failed: %v", err)
	}
	f := model.MedicalFile{
		RecordID: rec.ID, FileName: "kek_test.pdf", FileType: "pdf",
		IPFSCID: cid, FileHash: fileHash, EncryptedDEK: encDEK, IVNonce: ivNonce,
	}
	repository.DB.Create(&f)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, rec.ID)
	})

	rec.Files = []model.MedicalFile{f}
	clinicalHash := service.ComputeRecordHash(&rec)
	txID, h, err := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", recNo, map[string]interface{}{
		"record_no":     recNo,
		"patient_id":    rec.PatientID,
		"doctor_id":     rec.DoctorID,
		"hospital_id":   rec.HospitalID,
		"cid":           cid,
		"file_hash":     fileHash,
		"clinical_hash": clinicalHash,
	})
	if err != nil {
		t.Fatalf("CommitAsset failed: %v", err)
	}
	repository.DB.Model(&rec).Updates(map[string]interface{}{"fabric_tx_id": txID, "block_height": h})

	// 1. 切换主密钥为 keyNew，但未配置 AESPreviousMasterKey -> KEK 失配不得误标为 TAMPERED
	config.AppConfig.Security.AESMasterKey = keyNew
	config.AppConfig.Security.AESPreviousMasterKey = ""

	res, err := service.DefaultVerificationService.Verify(rec.ID)
	if err != nil {
		t.Fatalf("Verify returned error: %v", err)
	}
	if res.Verified {
		t.Fatalf("expected Verified=false when KEK mismatches")
	}
	if len(res.Stages) == 0 || res.Stages[0].LocalVal != "KEK_MISMATCH" {
		t.Fatalf("expected stage1 LocalVal=KEK_MISMATCH, got %+v", res.Stages)
	}
	var dbCheck model.MedicalRecord
	repository.DB.First(&dbCheck, rec.ID)
	if dbCheck.IntegrityStatus == "TAMPERED" {
		t.Fatalf("【严重误报】KEK 失配将病历误标为 IntegrityStatus=TAMPERED")
	}

	// 2. 配置 AESPreviousMasterKey=keyOld 后平滑回退验真 100% 通过
	config.AppConfig.Security.AESPreviousMasterKey = keyOld
	resOK, err := service.DefaultVerificationService.Verify(rec.ID)
	if err != nil || !resOK.Verified {
		t.Fatalf("配置 AESPreviousMasterKey 后预期验真通过，实际 verified=%v msg=%s err=%v", resOK.Verified, resOK.Message, err)
	}
}

func TestDecryptFile_RejectsEmptyRecordNoWeakDerivationFallback(t *testing.T) {
	cfg, _ := config.LoadConfig("../config/config.yaml")
	service.InitMedicalService("mock", cfg.IPFS.APIURL, t.TempDir())
	recNo := fmt.Sprintf("REC_NO_EMPTY_FALLBACK_%d", time.Now().UnixNano())
	// 用空 recordNo 弱派生的遗留密文不得被真实病历 recNo 误解密放行
	weakPack, _, err := crypto.EncryptRecordFile([]byte("WEAK_EMPTY_RECORD_NO_CIPHER"), 4, "")
	if err != nil {
		t.Fatalf("EncryptRecordFile failed: %v", err)
	}
	cid, err := service.DefaultMedicalService.GetIPFSService().Add(weakPack)
	if err != nil {
		t.Fatalf("IPFS Add failed: %v", err)
	}
	rec := &model.MedicalRecord{PatientID: 4, RecordNo: recNo}
	f := &model.MedicalFile{IPFSCID: cid, FileName: "weak.bin"}
	if _, _, decErr := service.DefaultMedicalService.DecryptFileAndComputeHash(rec, f); decErr == nil {
		t.Fatalf("【安全漏洞】DecryptFileAndComputeHash 仍回退至 recordNo=\"\" 弱派生解密")
	}
}
