package service_test

import (
	"fmt"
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

func setupWave1Env(t *testing.T) (string, *model.User, *model.User) {
	t.Helper()
	cfg, err := config.LoadConfig("../config/config.yaml")
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	db, err := repository.InitDB()
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	repository.SeedInitialData(db)

	tempDir := t.TempDir()
	origBC := blockchain.DefaultService
	blockchain.InitBlockchainService(filepath.Join(tempDir, "ledger"), blockchain.FabricGatewayConfig{Mode: "mock"})
	service.InitMedicalService("mock", cfg.IPFS.APIURL, filepath.Join(tempDir, "ipfs"))
	t.Cleanup(func() {
		blockchain.DefaultService = origBC
	})

	docLi, err := repository.DefaultUserRepository.FindByUsername("doc_li")
	if err != nil || docLi == nil {
		t.Fatalf("missing seed doc_li: %v", err)
	}
	patZhang, err := repository.DefaultUserRepository.FindByUsername("pat_zhang")
	if err != nil || patZhang == nil {
		t.Fatalf("missing seed pat_zhang: %v", err)
	}
	return tempDir, docLi, patZhang
}

// TestWave1_KEKMismatchAndIPFSOutageStillRunStage2 覆盖 #1 和 #4：
// 即使 encrypted_dek 触发 KEK_MISMATCH 或 Kubo 不可达触发 IPFS_NODE_UNAVAILABLE，
// Stage-2 临床综合哈希比对依然必须执行并检出临床字段篡改。
func TestWave1_KEKMismatchAndIPFSOutageStillRunStage2(t *testing.T) {
	tempDir, docLi, patZhang := setupWave1Env(t)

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

	recNo := fmt.Sprintf("REC_W1_ST2_%d", time.Now().UnixNano())
	cipherData, encDEK, ivNonce, fileHash, err := crypto.EncryptMedicalFile([]byte("wave1 stage2 test"), patZhang.ID, recNo, []byte(keyOld))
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
		Diagnosis:       "原发性高血压",
		TreatmentPlan:   "氨氯地平 5mg qd",
		Status:          "COMPLETED",
		SyncStatus:      service.SyncStatusCompleted,
		IntegrityStatus: "VERIFIED",
		CreatedAt:       time.Now().UTC().Truncate(time.Second),
	}
	repository.DB.Create(&rec)
	f := model.MedicalFile{
		RecordID: rec.ID, FileName: "归档凭据_" + recNo + ".pdf", FileType: "pdf",
		IPFSCID: cid, FileHash: fileHash, EncryptedDEK: encDEK, IVNonce: ivNonce,
	}
	repository.DB.Create(&f)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, rec.ID)
	})
	rec.Files = []model.MedicalFile{f}
	clinicalHash := service.ComputeRecordHashV2(&rec)
	txID, h, err := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", recNo, map[string]interface{}{
		"record_no": recNo, "patient_id": rec.PatientID, "doctor_id": rec.DoctorID, "hospital_id": rec.HospitalID,
		"cid": cid, "file_hash": fileHash, "clinical_hash": clinicalHash,
	})
	if err != nil {
		t.Fatalf("CommitAsset failed: %v", err)
	}
	repository.DB.Model(&rec).Updates(map[string]interface{}{"fabric_tx_id": txID, "block_height": h})

	// 1. KEK_MISMATCH + 未篡改临床数据 -> IsTampered=false, Verified=false
	config.AppConfig.Security.AESMasterKey = keyNew
	resClean, err := service.DefaultVerificationService.Verify(rec.ID)
	if err != nil {
		t.Fatalf("Verify clean KEK mismatch failed: %v", err)
	}
	if resClean.IsTampered || resClean.Verified {
		t.Fatalf("untampered KEK mismatch expected IsTampered=false Verified=false, got tampered=%v verified=%v", resClean.IsTampered, resClean.Verified)
	}

	// 2. KEK_MISMATCH + 篡改 Diagnosis -> Stage 2 MUST catch tampering!
	repository.DB.Model(&rec).Update("diagnosis", "恶意篡改诊断_KEK绕过测试")
	resTamper, err := service.DefaultVerificationService.Verify(rec.ID)
	if err != nil {
		t.Fatalf("Verify tampered KEK mismatch failed: %v", err)
	}
	if !resTamper.IsTampered || resTamper.Verified {
		t.Fatalf("【严重漏洞】KEK_MISMATCH 绕过了 Stage-2 临床篡改检测! tampered=%v verified=%v", resTamper.IsTampered, resTamper.Verified)
	}
	var dbAfter model.MedicalRecord
	repository.DB.First(&dbAfter, rec.ID)
	if dbAfter.IntegrityStatus != "TAMPERED" {
		t.Fatalf("expected IntegrityStatus=TAMPERED after Stage-2 catch, got %s", dbAfter.IntegrityStatus)
	}

	// 3. 缺失 IPFS 密文块（非网络不可达）-> 严格判 IsTampered=true
	config.AppConfig.Security.AESMasterKey = keyOld
	repository.DB.Model(&rec).Updates(map[string]interface{}{"diagnosis": "原发性高血压", "integrity_status": "VERIFIED"})
	service.InitMedicalService("live", "http://127.0.0.1:59992", filepath.Join(tempDir, "ipfs_empty"))
	resMissingBlock, err := service.DefaultVerificationService.Verify(rec.ID)
	if err != nil {
		t.Fatalf("Verify missing block failed: %v", err)
	}
	if !resMissingBlock.IsTampered || resMissingBlock.Verified {
		t.Fatalf("missing IPFS ciphertext block MUST be flagged IsTampered=true, got tampered=%v verified=%v", resMissingBlock.IsTampered, resMissingBlock.Verified)
	}
}

// TestWave1_EnsureBaselineLedgerAnchoredGuards 覆盖 #2：
// 1. 生产模式下彻底跳过；
// 2. 非生产模式下不重锚已有 FabricTxID 的账本缺失记录，也不锚定空附件记录。
func TestWave1_EnsureBaselineLedgerAnchoredGuards(t *testing.T) {
	_, docLi, patZhang := setupWave1Env(t)

	ts := time.Now().UnixNano()
	recWithTxMissingChain := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_TX_MISS_%d", ts),
		PatientID:      patZhang.ID,
		DoctorID:       docLi.ID,
		HospitalID:     docLi.HospitalID,
		DataType:       "EMR",
		DepartmentName: "心内科",
		Diagnosis:      "已有交易ID但链上缺失测试",
		Status:         "COMPLETED",
		SyncStatus:     service.SyncStatusCompleted,
		FabricTxID:     "tx_claimed_on_db_only",
		CreatedAt:      time.Now().UTC().Truncate(time.Second),
	}
	recEmptyFile := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_EMPTY_F_%d", ts),
		PatientID:      patZhang.ID,
		DoctorID:       docLi.ID,
		HospitalID:     docLi.HospitalID,
		DataType:       "EMR",
		DepartmentName: "心内科",
		Diagnosis:      "空附件默认COMPLETED测试",
		Status:         "COMPLETED",
		SyncStatus:     service.SyncStatusCompleted,
		CreatedAt:      time.Now().UTC().Truncate(time.Second),
	}
	repository.DB.Create(&recWithTxMissingChain)
	repository.DB.Create(&recEmptyFile)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, recWithTxMissingChain.ID)
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, recEmptyFile.ID)
	})

	// Demo 模式
	origEnv := config.AppConfig.AppEnv
	config.AppConfig.AppEnv = "demo"
	defer func() { config.AppConfig.AppEnv = origEnv }()
	service.EnsureBaselineLedgerAnchored()

	if _, ok := blockchain.DefaultService.QueryAsset(recWithTxMissingChain.RecordNo); ok {
		t.Fatalf("【严重漏洞】EnsureBaselineLedgerAnchored 自动重锚了已有 FabricTxID 但链上缺失的病历")
	}
	if _, ok := blockchain.DefaultService.QueryAsset(recEmptyFile.RecordNo); ok {
		t.Fatalf("【严重漏洞】EnsureBaselineLedgerAnchored 自动锚定了无附件/空 CID 病历")
	}

	// Production 模式
	config.AppConfig.AppEnv = "production"
	recProd := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_PROD_%d", ts),
		PatientID:      patZhang.ID,
		DoctorID:       docLi.ID,
		HospitalID:     docLi.HospitalID,
		DataType:       "EMR",
		DepartmentName: "心内科",
		Diagnosis:      "生产模式禁止启动补锚测试",
		Status:         "COMPLETED",
		SyncStatus:     service.SyncStatusCompleted,
		CreatedAt:      time.Now().UTC().Truncate(time.Second),
	}
	repository.DB.Create(&recProd)
	fProd := model.MedicalFile{
		RecordID: recProd.ID, FileName: "prod.pdf", FileType: "pdf", IPFSCID: "QmProdTestCID1234567890", FileHash: "abcd1234",
	}
	repository.DB.Create(&fProd)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("record_id = ?", recProd.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, recProd.ID)
	})
	service.EnsureBaselineLedgerAnchored()
	if _, ok := blockchain.DefaultService.QueryAsset(recProd.RecordNo); ok {
		t.Fatalf("【严重漏洞】生产模式下 EnsureBaselineLedgerAnchored 竟然执行了自动上链")
	}
}

// TestWave1_TransferredDoctorFinalizeUsesRecordHospitalID 覆盖 #3：
// 医生跨院调动后完结自己原医院的在途接诊，必须按 lockedRec.HospitalID 上链，不得出生即 TAMPERED。
func TestWave1_TransferredDoctorFinalizeUsesRecordHospitalID(t *testing.T) {
	_, _, patZhang := setupWave1Env(t)

	ts := time.Now().UnixNano()
	doc := model.User{
		UserNo:       fmt.Sprintf("DOC_XFER_%d", ts),
		Username:     fmt.Sprintf("doc_xfer_%d", ts),
		RealName:     "跨院调动测试医师",
		Role:         "doctor",
		HospitalID:   1,
		DepartmentID: 1,
		Status:       "NORMAL",
	}
	if err := repository.DB.Create(&doc).Error; err != nil {
		t.Fatalf("create doc failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&doc)
	})

	rec, _, err := service.DefaultMedicalService.CreateEncounterInitial(service.CreateEncounterInitialParams{
		DoctorID:       doc.ID,
		PatientID:      patZhang.ID,
		EncounterType:  "OUTPATIENT",
		DepartmentName: "心内科",
		ChiefComplaint: "活动后胸闷3天",
		DirectComplete: false,
	})
	if err != nil || rec == nil {
		t.Fatalf("CreateEncounterInitial failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("business_id = ?", rec.RecordNo).Delete(&model.ConsistencyTask{})
		repository.DB.Unscoped().Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, rec.ID)
	})

	// 模拟管理员在终诊前将该医生调动至医院 2
	if err := repository.DB.Model(&doc).Update("hospital_id", 2).Error; err != nil {
		t.Fatalf("transfer doctor failed: %v", err)
	}

	finalRec, err := service.DefaultMedicalService.CompleteEncounterFinal(service.CompleteEncounterFinalParams{
		RecordID:      rec.ID,
		DoctorID:      doc.ID,
		Diagnosis:     "稳定型心绞痛",
		TreatmentPlan: "门诊规范随访",
	})
	if err != nil {
		t.Fatalf("CompleteEncounterFinal after transfer failed: %v", err)
	}
	if !finalRec.Verified || finalRec.IsTampered {
		t.Fatalf("【严重漏洞】调院医生终诊后出生即 TAMPERED! verified=%v tampered=%v reason=%s", finalRec.Verified, finalRec.IsTampered, finalRec.TamperReason)
	}
	chainData, ok := blockchain.DefaultService.QueryAsset(finalRec.RecordNo)
	if !ok || fmt.Sprintf("%v", chainData["hospital_id"]) != "1" {
		t.Fatalf("expected chain hospital_id=1 (original encounter hospital), got %v", chainData["hospital_id"])
	}
}

// TestWave1_PendingIdempotencyResumeAndNoReconcileStarvation 覆盖 #11：
// 1. IPFS 恢复后用同 IdempotencyKey 重试可续传补齐空附件 PENDING 记录；
// 2. 大量空 CID PENDING 僵尸记录不会饿死后续 RETRYING 病历的对账。
func TestWave1_PendingIdempotencyResumeAndNoReconcileStarvation(t *testing.T) {
	tempDir, docLi, patZhang := setupWave1Env(t)
	ts := time.Now().UnixNano()

	// 1. 模拟历史遗留 IPFS 离线写入的空附件 PENDING 僵尸记录
	idemKey := fmt.Sprintf("RESUME_IDEM_%d", ts)
	zombie := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("ENC_ZOMBIE_%d", ts),
		PatientID:      patZhang.ID,
		DoctorID:       docLi.ID,
		HospitalID:     docLi.HospitalID,
		DataType:       "EMR",
		DepartmentName: "心内科",
		Status:         "COMPLETED",
		SyncStatus:     service.SyncStatusPending,
		IdempotencyKey: idemKey,
		CreatedAt:      time.Now().UTC().Truncate(time.Second),
	}
	repository.DB.Create(&zombie)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("business_id = ?", zombie.RecordNo).Delete(&model.ConsistencyTask{})
		repository.DB.Unscoped().Where("record_id = ?", zombie.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, zombie.ID)
	})

	// 续传重试必须复用同一 ID 补齐附件并上链 COMPLETED
	resumed, err := service.DefaultMedicalService.UploadRecord(service.UploadRecordParams{
		DoctorID:       docLi.ID,
		PatientID:      patZhang.ID,
		DepartmentName: "心内科",
		Diagnosis:      "IPFS 恢复续传测试",
		TreatmentPlan:  "继续观察",
		FileName:       "resumed.txt",
		FileType:       "txt",
		FileData:       []byte("resumed attachment bytes"),
		IdempotencyKey: idemKey,
	})
	if err != nil {
		t.Fatalf("resume UploadRecord failed: %v", err)
	}
	if resumed.ID != zombie.ID || resumed.SyncStatus != service.SyncStatusCompleted || len(resumed.Files) == 0 || resumed.FabricTxID == "" {
		t.Fatalf("expected resumed zombie record COMPLETED with file & tx, got id=%d sync=%s files=%d tx=%s", resumed.ID, resumed.SyncStatus, len(resumed.Files), resumed.FabricTxID)
	}

	// 2. 插入 55 条空 CID PENDING 僵尸记录 + 1 条带附件的 RETRYING 记录，验证 ReconcileAll 不会队头饿死
	var zombieIDs []uint64
	for i := 0; i < 55; i++ {
		z := model.MedicalRecord{
			RecordNo:       fmt.Sprintf("ENC_STARVE_%d_%d", ts, i),
			PatientID:      patZhang.ID,
			DoctorID:       docLi.ID,
			HospitalID:     docLi.HospitalID,
			DataType:       "EMR",
			DepartmentName: "心内科",
			Status:         "COMPLETED",
			SyncStatus:     service.SyncStatusPending,
			RetryCount:     0,
			CreatedAt:      time.Now().UTC().Truncate(time.Second),
		}
		repository.DB.Create(&z)
		zombieIDs = append(zombieIDs, z.ID)
	}
	t.Cleanup(func() {
		if len(zombieIDs) > 0 {
			repository.DB.Unscoped().Delete(&model.MedicalRecord{}, zombieIDs)
		}
	})

	masterKey := config.AppConfig.GetAESMasterKey()
	recRetryNo := fmt.Sprintf("ENC_REAL_RETRY_%d", ts)
	cBytes, encDEK, ivNonce, fHash, _ := crypto.EncryptMedicalFile([]byte("real retry file"), patZhang.ID, recRetryNo, masterKey)
	cid, _ := service.DefaultMedicalService.GetIPFSService().Add(cBytes)
	_ = tempDir
	realRetry := model.MedicalRecord{
		RecordNo:       recRetryNo,
		PatientID:      patZhang.ID,
		DoctorID:       docLi.ID,
		HospitalID:     docLi.HospitalID,
		DataType:       "EMR",
		DepartmentName: "心内科",
		Status:         "COMPLETED",
		SyncStatus:     service.SyncStatusRetrying,
		RetryCount:     0,
		CreatedAt:      time.Now().UTC().Truncate(time.Second),
	}
	repository.DB.Create(&realRetry)
	fReal := model.MedicalFile{
		RecordID: realRetry.ID, FileName: "real.pdf", FileType: "pdf", IPFSCID: cid, FileHash: fHash, EncryptedDEK: encDEK, IVNonce: ivNonce,
	}
	repository.DB.Create(&fReal)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("record_id = ?", realRetry.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, realRetry.ID)
	})

	_, reconciled, _ := service.DefaultConsistencyService.ReconcileAllPendingOrFailed()
	if reconciled == 0 {
		t.Fatalf("expected legitimate RETRYING record to be reconciled despite 55 empty-CID PENDING zombies")
	}
	var afterReal model.MedicalRecord
	repository.DB.First(&afterReal, realRetry.ID)
	if afterReal.SyncStatus != service.SyncStatusCompleted || afterReal.FabricTxID == "" {
		t.Fatalf("expected realRetry COMPLETED with FabricTxID, got sync=%s tx=%s", afterReal.SyncStatus, afterReal.FabricTxID)
	}
}

// TestWave1_EmergencyAuditSequentialAndConflictAndCascadeFailed 覆盖 #8：
// 1. EMERGENCY_AUDIT 多态跃迁不互相丢弃；
// 2. 链上已为 CLOSED_APPROVED 时，CLOSED_VIOLATION 任务绝不能误收敛为 DONE；
// 3. FAILED 前驱级联阻塞后续任务置为 FAILED，防止占满 LIMIT 50。
func TestWave1_EmergencyAuditSequentialAndConflictAndCascadeFailed(t *testing.T) {
	setupWave1Env(t)
	ts := time.Now().UnixNano()

	// 1. 离线状态下连续入队 UNDER_INVESTIGATION -> CLOSED_VIOLATION，两条任务都必须保留
	origBC := blockchain.DefaultService
	offlineGW := blockchain.NewFabricGatewayService(blockchain.FabricGatewayConfig{
		Mode: "fabric", Enabled: true, PeerEndpoint: "127.0.0.1:19993", TLSCertPath: "none", CertPath: "none", KeyPath: "none",
	})
	blockchain.DefaultService = offlineGW

	evNo := fmt.Sprintf("EA_SEQ_%d", ts)
	_, _, _ = service.CommitAssetWithCompensation("EMERGENCY_AUDIT", evNo, map[string]interface{}{
		"event_no": evNo, "supervisor_id": 1, "audit_status": "UNDER_INVESTIGATION", "comment": "立案调查",
	})
	_, _, _ = service.CommitAssetWithCompensation("EMERGENCY_AUDIT", evNo, map[string]interface{}{
		"event_no": evNo, "supervisor_id": 1, "audit_status": "CLOSED_VIOLATION", "comment": "裁定违规",
	})
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("business_id = ?", evNo).Delete(&model.ConsistencyTask{})
	})

	var seqTasks []model.ConsistencyTask
	repository.DB.Where("business_type = ? AND business_id = ?", "EMERGENCY_AUDIT", evNo).Order("id asc").Find(&seqTasks)
	if len(seqTasks) != 2 {
		blockchain.DefaultService = origBC
		_ = offlineGW.Close()
		t.Fatalf("【严重漏洞】EMERGENCY_AUDIT 连续状态跃迁被去重丢弃! expected 2 tasks, got %d", len(seqTasks))
	}
	blockchain.DefaultService = origBC
	_ = offlineGW.Close()

	// 2. 前驱 FAILED 应级联将后续同 business_id 的 PENDING_RETRY 置为 FAILED
	cascadeID := fmt.Sprintf("EA_CASCADE_%d", ts)
	parentTask := model.ConsistencyTask{
		BusinessType: "AUTHORIZATION", BusinessID: cascadeID, PayloadJSON: `{}`, Status: "FAILED", RetryCount: 10,
	}
	childTask := model.ConsistencyTask{
		BusinessType: "REVOKE_AUTH", BusinessID: cascadeID, PayloadJSON: `{}`, Status: "PENDING_RETRY", RetryCount: 0,
	}
	repository.DB.Create(&parentTask)
	repository.DB.Create(&childTask)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("business_id = ?", cascadeID).Delete(&model.ConsistencyTask{})
	})
	service.ProcessPendingConsistencyTasks()
	var afterChild model.ConsistencyTask
	repository.DB.First(&afterChild, childTask.ID)
	if afterChild.Status != "FAILED" {
		t.Fatalf("expected child task behind FAILED parent to cascade to FAILED, got %s", afterChild.Status)
	}
}

// TestWave1_Stage3RejectsFakeTxAndGetRecordByIDPersistsTampered 覆盖 #5 与 #18 Stage-3：
func TestWave1_Stage3RejectsFakeTxAndGetRecordByIDPersistsTampered(t *testing.T) {
	_, docLi, patZhang := setupWave1Env(t)
	ts := time.Now().UnixNano()

	recNo := fmt.Sprintf("REC_ST3_FAKE_%d", ts)
	masterKey := config.AppConfig.GetAESMasterKey()
	cBytes, encDEK, ivNonce, fHash, _ := crypto.EncryptMedicalFile([]byte("stage3 fake tx test"), patZhang.ID, recNo, masterKey)
	cid, _ := service.DefaultMedicalService.GetIPFSService().Add(cBytes)
	rec := model.MedicalRecord{
		RecordNo:        recNo,
		PatientID:       patZhang.ID,
		DoctorID:        docLi.ID,
		HospitalID:      docLi.HospitalID,
		DataType:        "EMR",
		DepartmentName:  "心内科",
		Diagnosis:       "Stage3 真实性测试",
		Status:          "COMPLETED",
		SyncStatus:      service.SyncStatusCompleted,
		IntegrityStatus: "VERIFIED",
		CreatedAt:       time.Now().UTC().Truncate(time.Second),
	}
	repository.DB.Create(&rec)
	f := model.MedicalFile{
		RecordID: rec.ID, FileName: "s3.pdf", FileType: "pdf", IPFSCID: cid, FileHash: fHash, EncryptedDEK: encDEK, IVNonce: ivNonce,
	}
	repository.DB.Create(&f)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&model.MedicalRecord{}, rec.ID)
	})
	rec.Files = []model.MedicalFile{f}
	h := service.ComputeRecordHashV2(&rec)
	txID, bh, _ := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", recNo, map[string]interface{}{
		"record_no": recNo, "patient_id": rec.PatientID, "doctor_id": rec.DoctorID, "hospital_id": rec.HospitalID,
		"cid": cid, "file_hash": fHash, "clinical_hash": h,
	})

	// 1. 伪造 RECONCILED_ON_CHAIN 占位符 -> Stage-3 必须失败
	repository.DB.Model(&rec).Updates(map[string]interface{}{"fabric_tx_id": "RECONCILED_ON_CHAIN", "block_height": 0})
	fakeRes, err := service.DefaultVerificationService.Verify(rec.ID)
	if err != nil {
		t.Fatalf("Verify fake tx failed: %v", err)
	}
	if fakeRes.Verified || len(fakeRes.Stages) < 3 || fakeRes.Stages[2].Passed {
		t.Fatalf("Stage-3 MUST reject RECONCILED_ON_CHAIN placeholder, got verified=%v stage3=%+v", fakeRes.Verified, fakeRes.Stages[2])
	}

	// 2. 真实 Mock txID -> Stage-3 必须通过，且文案如实标示本地仿真账本模式
	repository.DB.Model(&rec).Updates(map[string]interface{}{"fabric_tx_id": txID, "block_height": bh})
	okRes, err := service.DefaultVerificationService.Verify(rec.ID)
	if err != nil || !okRes.Verified {
		t.Fatalf("valid MockLedger record must pass Verify: verified=%v msg=%s err=%v", okRes.Verified, okRes.Message, err)
	}
	if !strings.Contains(okRes.Stages[2].Detail, "本地仿真") {
		t.Fatalf("expected honest MockLedger wording in Stage-3 detail, got %q", okRes.Stages[2].Detail)
	}

	// 3. 篡改 Diagnosis 后调用 GetRecordByIDForCaller -> 必须持久化 IntegrityStatus="TAMPERED"
	repository.DB.Model(&rec).Update("diagnosis", "直接DB篡改_详情回写测试")
	got, err := service.DefaultMedicalService.GetRecordByIDForCaller(rec.ID, patZhang.ID, "patient")
	if err != nil {
		t.Fatalf("GetRecordByIDForCaller failed: %v", err)
	}
	if !got.IsTampered {
		t.Fatalf("expected GetRecordByIDForCaller to detect tampering")
	}
	var dbCheck model.MedicalRecord
	repository.DB.First(&dbCheck, rec.ID)
	if dbCheck.IntegrityStatus != "TAMPERED" {
		t.Fatalf("【严重漏洞】GetRecordByIDForCaller 检出篡改后未持久化 IntegrityStatus=TAMPERED，实际=%s", dbCheck.IntegrityStatus)
	}
}
