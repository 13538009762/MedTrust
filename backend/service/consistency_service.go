package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/crypto"
	"medtrust-backend/pkg/pdf"
	"medtrust-backend/repository"
)

// 数据一致性状态机流转状态定义 (学术规范与工程鲁棒性对齐)
const (
	SyncStatusPending             = "PENDING"              // 初始接收，准备入库
	SyncStatusIPFSSuccess         = "IPFS_SUCCESS"         // 阶段一：密文文件已安全上传至分布式 IPFS 网络
	SyncStatusFabricSuccess       = "FABRIC_SUCCESS"       // 阶段二：资产综合哈希存证已上链背书
	SyncStatusDBSuccess           = "DB_SUCCESS"           // 阶段三：关系型数据库事务写入成功
	SyncStatusCompleted           = "COMPLETED"            // 状态机流转终态：三方状态严格一致
	SyncStatusFailed              = "FAILED"               // 失败终态：执行阻断
	SyncStatusRetrying            = "RETRYING"             // 瞬态错误，等待后台补偿对账重试
	SyncStatusNeedsReconciliation = "NEEDS_RECONCILIATION" // 数据不一致/链上缺失，需人工或对账任务深度补偿

	// MaxReconcileRetries 后台自动对账最大重试次数，超过后转人工介入，防止无限重试风暴
	MaxReconcileRetries = 10
	// ReconcileBatchLimit 单轮后台对账扫描上限，防止大表全表扫描卡顿
	ReconcileBatchLimit = 50
)

func chainStringField(m map[string]interface{}, keys ...string) string {
	if m == nil {
		return ""
	}
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		s := strings.TrimSpace(fmt.Sprintf("%v", v))
		if s != "" && s != "<nil>" {
			return s
		}
	}
	return ""
}

type refCountedKeyLock struct {
	mu   sync.Mutex
	refs int
}

type ConsistencyService struct {
	locksMu  sync.Mutex
	keyLocks map[string]*refCountedKeyLock
}

var DefaultConsistencyService = &ConsistencyService{}

func (s *ConsistencyService) lockKey(key string) func() {
	s.locksMu.Lock()
	if s.keyLocks == nil {
		s.keyLocks = make(map[string]*refCountedKeyLock)
	}
	entry, ok := s.keyLocks[key]
	if !ok {
		entry = &refCountedKeyLock{}
		s.keyLocks[key] = entry
	}
	entry.refs++
	s.locksMu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		s.locksMu.Lock()
		entry.refs--
		if entry.refs <= 0 {
			delete(s.keyLocks, key)
		}
		s.locksMu.Unlock()
	}
}

// KeyLockCount 返回当前活跃的业务键锁条目数（供单测核验无泄漏）。
func (s *ConsistencyService) KeyLockCount() int {
	s.locksMu.Lock()
	defer s.locksMu.Unlock()
	return len(s.keyLocks)
}

// CreateRecordWithConsistency 基于状态机流水线创建病历，支持幂等去重与跨分布式节点事务补偿
func (s *ConsistencyService) CreateRecordWithConsistency(p UploadRecordParams, idempotencyKey string) (*model.MedicalRecord, error) {
	lockKey := fmt.Sprintf("anon:%d:%d", p.DoctorID, time.Now().UnixNano())
	if idempotencyKey != "" {
		lockKey = fmt.Sprintf("%d:%s", p.DoctorID, idempotencyKey)
	}
	unlock := s.lockKey(lockKey)
	defer unlock()

	resumeRecord, idempHit := checkConsistencyIdempotency(p.DoctorID, idempotencyKey)
	if idempHit != nil {
		return idempHit, nil
	}
	doc, patientName, err := resolveConsistencyActors(p.DoctorID, p.PatientID)
	if err != nil {
		return nil, err
	}

	p, recordNo, now := normalizeConsistencyRecordInput(p, resumeRecord, doc, patientName)
	record := buildConsistencyRecordModel(p, recordNo, doc.HospitalID, idempotencyKey, now)

	masterKey := config.AppConfig.GetAESMasterKey()
	cipherData, encDEK, ivNonce, fileHash, err := crypto.EncryptMedicalFile(p.FileData, p.PatientID, recordNo, masterKey)
	if err != nil {
		return nil, fmt.Errorf("AES-256-GCM 信封加密失败: %w", err)
	}

	ipfsSvc := DefaultMedicalService.GetIPFSService()
	cid, err := ipfsSvc.PutData(cipherData)
	if err != nil {
		handleConsistencyIPFSFailure(err, resumeRecord, &record)
		return nil, fmt.Errorf("阶段一 IPFS 上传失败(已保持 PENDING): %w", err)
	}

	applyResumeRecordMetadata(resumeRecord, &record, now)
	fileRecord := model.MedicalFile{
		FileName:     p.FileName,
		FileType:     p.FileType,
		FileSize:     uint64(len(p.FileData)),
		IPFSCID:      cid,
		FileHash:     fileHash,
		EncryptedDEK: encDEK,
		IVNonce:      ivNonce,
		CreatedAt:    now,
	}

	chainPayload, outboxTask, err := buildRecordOutbox(recordNo, &record, doc.HospitalID, cid, fileHash, []model.MedicalFile{fileRecord}, record.CreatedAt, now)
	if err != nil {
		return nil, err
	}

	if repository.IsDBInitialized() {
		dbCommitted := false
		defer func() {
			if !dbCommitted {
				_ = ipfsSvc.Delete(cid)
			}
		}()
		record.SyncStatus = SyncStatusPending
		record.Files = nil
		if err := persistConsistencyRecordInTx(resumeRecord, &record, &fileRecord, &outboxTask); err != nil {
			return nil, err
		}
		dbCommitted = true
	}

	return anchorConsistencyRecord(p, doc, &record, &fileRecord, &outboxTask, chainPayload)
}

func checkConsistencyIdempotency(doctorID uint64, idempotencyKey string) (*model.MedicalRecord, *model.MedicalRecord) {
	if idempotencyKey == "" || !repository.IsDBInitialized() {
		return nil, nil
	}
	existing, err := repository.DefaultMedicalRepository.FindByDoctorAndIdempotencyKeyWithFiles(doctorID, idempotencyKey)
	if err != nil || existing == nil || existing.ID == 0 {
		return nil, nil
	}
	if existing.SyncStatus == SyncStatusPending && len(existing.Files) == 0 && existing.FabricTxID == "" {
		log.Printf("[ConsistencyService] ♻️ 检测到历史 IPFS 离线暂存的空附件 PENDING 记录，复用原记录续传: DoctorID=%d, IdempotencyKey=%s, ID=%d, RecordNo=%s", doctorID, idempotencyKey, existing.ID, existing.RecordNo)
		return existing, nil
	}
	log.Printf("[ConsistencyService] ⚠️ 触发幂等重放拦截: DoctorID=%d, IdempotencyKey=%s, 已存在记录 ID=%d, RecordNo=%s", doctorID, idempotencyKey, existing.ID, existing.RecordNo)
	return nil, existing
}

func resolveConsistencyActors(doctorID, patientID uint64) (model.User, string, error) {
	if !repository.IsDBInitialized() {
		return model.User{ID: doctorID, HospitalID: 1}, "", nil
	}
	docPtr, err := repository.DefaultUserRepository.FindByID(doctorID)
	if err != nil || docPtr == nil {
		return model.User{}, "", errors.New("医生信息不存在")
	}
	patPtr, patErr := repository.DefaultUserRepository.FindByID(patientID)
	if patErr != nil || patPtr == nil || patPtr.Role != "patient" {
		return model.User{}, "", ErrPatientNotFound
	}
	patientName := strings.TrimSpace(patPtr.RealName)
	if patientName == "" {
		patientName = strings.TrimSpace(patPtr.Username)
	}
	return *docPtr, patientName, nil
}

func normalizeConsistencyRecordInput(p UploadRecordParams, resumeRecord *model.MedicalRecord, doc model.User, patientName string) (UploadRecordParams, string, time.Time) {
	recordNo := ""
	if resumeRecord != nil && resumeRecord.RecordNo != "" {
		recordNo = resumeRecord.RecordNo
	} else {
		randBytes := make([]byte, 4)
		_, _ = rand.Read(randBytes)
		recordNo = fmt.Sprintf("ENC%s%s", time.Now().Format("20060102"), hex.EncodeToString(randBytes))
	}

	if p.Symptoms == "" && p.ChiefComplaint != "" {
		p.Symptoms = p.ChiefComplaint
	}
	if p.ChiefComplaint == "" && p.Symptoms != "" {
		p.ChiefComplaint = p.Symptoms
	}
	if strings.TrimSpace(p.DataType) == "" {
		p.DataType = "EMR"
	}
	if strings.TrimSpace(p.EncounterType) == "" {
		p.EncounterType = "OUTPATIENT"
	}
	if strings.TrimSpace(p.DepartmentName) == "" {
		p.DepartmentName = "综合门诊"
	}
	if strings.TrimSpace(p.Status) == "" || p.Status == "已接诊" {
		p.Status = "COMPLETED"
	}

	now := time.Now().UTC().Truncate(time.Second)
	if len(p.FileData) == 0 {
		pdfBytes, _ := pdf.GenerateAttestationPDF(pdf.AttestationData{
			RecordNo:        recordNo,
			PatientName:     patientName,
			DoctorName:      doc.RealName,
			HospitalName:    fmt.Sprintf("医疗机构#%d", doc.HospitalID),
			EncounterType:   p.EncounterType,
			DepartmentName:  p.DepartmentName,
			CreatedAt:       now,
			IssuedAt:        now,
			ChiefComplaint:  p.ChiefComplaint,
			PresentIllness:  p.PresentIllness,
			DiagnosticBasis: p.DiagnosticBasis,
			Diagnosis:       p.Diagnosis,
			Etiology:        p.Etiology,
			TreatmentPlan:   p.TreatmentPlan,
		})
		p.FileData = pdfBytes
		p.FileName = fmt.Sprintf("临床就诊规范归档凭据_%s.pdf", recordNo)
		p.FileType = "pdf"
	}
	if p.FileName == "" {
		p.FileName = fmt.Sprintf("临床就诊规范归档凭据_%s.pdf", recordNo)
	}
	if p.FileType == "" {
		p.FileType = "pdf"
	}
	return p, recordNo, now
}

func buildConsistencyRecordModel(p UploadRecordParams, recordNo string, hospitalID uint64, idempotencyKey string, now time.Time) model.MedicalRecord {
	return model.MedicalRecord{
		RecordNo:         recordNo,
		PatientID:        p.PatientID,
		DoctorID:         p.DoctorID,
		HospitalID:       hospitalID,
		DataType:         p.DataType,
		OnsetTime:        p.OnsetTime,
		Duration:         p.Duration,
		Symptoms:         p.Symptoms,
		Etiology:         p.Etiology,
		TreatmentPlan:    p.TreatmentPlan,
		VitalSigns:       p.VitalSigns,
		Diagnosis:        p.Diagnosis,
		EncounterType:    p.EncounterType,
		DepartmentName:   p.DepartmentName,
		Status:           p.Status,
		ChiefComplaint:   p.ChiefComplaint,
		PresentIllness:   p.PresentIllness,
		InitialDiagnosis: p.InitialDiagnosis,
		DiagnosticBasis:  p.DiagnosticBasis,
		NeedExam:         p.NeedExam,
		ExamItems:        p.ExamItems,
		ExamReason:       p.ExamReason,
		ExamResult:       p.ExamResult,
		ExamDoctor:       p.ExamDoctor,
		ExamTime:         p.ExamTime,
		IdempotencyKey:   idempotencyKey,
		SyncStatus:       SyncStatusPending,
		RetryCount:       0,
		CreatedAt:        now,
	}
}

func handleConsistencyIPFSFailure(err error, resumeRecord *model.MedicalRecord, record *model.MedicalRecord) {
	if !repository.IsDBInitialized() {
		return
	}
	syncErrMsg := fmt.Sprintf("IPFS 上传失败，保持 PENDING 待补偿: %v", err)
	if resumeRecord != nil {
		_ = repository.DefaultConsistencyRepository.MarkRecordSyncPending(resumeRecord.ID, syncErrMsg)
		return
	}
	record.SyncStatus = SyncStatusPending
	record.SyncError = syncErrMsg
	_ = repository.DefaultConsistencyRepository.CreatePendingMedicalRecord(record)
}

func persistConsistencyRecordInTx(resumeRecord *model.MedicalRecord, record *model.MedicalRecord, fileRecord *model.MedicalFile, outboxTask *model.ConsistencyTask) error {
	return repository.Transaction(func(tx *repository.TxRunner) error {
		if resumeRecord != nil {
			rows, uErr := tx.Model(&model.MedicalRecord{}).
				Where("id = ? AND sync_status = ? AND (fabric_tx_id = '' OR fabric_tx_id IS NULL)", record.ID, SyncStatusPending).
				UpdatesRows(map[string]interface{}{
					"patient_id":        record.PatientID,
					"hospital_id":       record.HospitalID,
					"data_type":         record.DataType,
					"onset_time":        record.OnsetTime,
					"duration":          record.Duration,
					"symptoms":          record.Symptoms,
					"etiology":          record.Etiology,
					"treatment_plan":    record.TreatmentPlan,
					"vital_signs":       record.VitalSigns,
					"diagnosis":         record.Diagnosis,
					"encounter_type":    record.EncounterType,
					"department_name":   record.DepartmentName,
					"status":            record.Status,
					"chief_complaint":   record.ChiefComplaint,
					"present_illness":   record.PresentIllness,
					"initial_diagnosis": record.InitialDiagnosis,
					"diagnostic_basis":  record.DiagnosticBasis,
					"need_exam":         record.NeedExam,
					"exam_items":        record.ExamItems,
					"exam_reason":       record.ExamReason,
					"exam_result":       record.ExamResult,
					"exam_doctor":       record.ExamDoctor,
					"exam_time":         record.ExamTime,
					"sync_status":       SyncStatusPending,
					"sync_error":        "",
				})
			if uErr != nil {
				return fmt.Errorf("阶段二续传更新 DB 失败: %w", uErr)
			}
			if rows == 0 {
				return fmt.Errorf("续传目标病历状态已变更，请重新查询")
			}
		} else if err := tx.Create(record); err != nil {
			return fmt.Errorf("阶段二 DB 事务写入失败: %w", err)
		}
		fileRecord.RecordID = record.ID
		if err := tx.Create(fileRecord); err != nil {
			return fmt.Errorf("保存病历附件失败: %w", err)
		}
		if err := tx.Create(outboxTask); err != nil {
			return fmt.Errorf("写入 Outbox 补偿任务失败: %w", err)
		}
		return nil
	})
}

func anchorConsistencyRecord(p UploadRecordParams, doc model.User, record *model.MedicalRecord, fileRecord *model.MedicalFile, outboxTask *model.ConsistencyTask, chainPayload map[string]interface{}) (*model.MedicalRecord, error) {
	txID, height, chainErr := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", record.RecordNo, chainPayload)
	if chainErr != nil {
		if isChainAlreadyExistsOrTerminalErr(chainErr) {
			if chainData, exists := blockchain.DefaultService.QueryAsset(record.RecordNo); exists && chainData != nil {
				recTxID, recHeight := recoverMedicalRecordTxMeta(record.RecordNo)
				record.FabricTxID = recTxID
				record.BlockHeight = recHeight
				record.SyncStatus = SyncStatusCompleted
				record.SyncError = ""
				if repository.IsDBInitialized() {
					_ = markRecordAndOutboxCompleted(record.ID, outboxTask.ID, recTxID, recHeight, true)
					record.Files = []model.MedicalFile{*fileRecord}
					DefaultAuditService.Log(p.DoctorID, "UPLOAD", "RECORD", record.RecordNo, doc.HospitalID, "SUCCESS", "LOW", resolveAuditIP(p.ClientIP))
				} else {
					record.Files = []model.MedicalFile{*fileRecord}
				}
				return record, nil
			}
		}
		record.SyncStatus = SyncStatusRetrying
		record.SyncError = fmt.Sprintf("Fabric 上链背书失败: %v", chainErr)
		if repository.IsDBInitialized() {
			_ = repository.DefaultConsistencyRepository.MarkRecordSyncRetryingByID(record.ID, record.SyncError)
			_ = repository.DefaultConsistencyRepository.UpdateTaskErrorImmediate(outboxTask.ID, chainErr.Error(), time.Now())
		}
		return nil, fmt.Errorf("阶段三 Fabric 上链失败(已写入 Outbox 置为 RETRYING 待补偿): %w", chainErr)
	}

	record.FabricTxID = txID
	record.BlockHeight = height
	record.SyncStatus = SyncStatusCompleted
	record.SyncError = ""
	if repository.IsDBInitialized() {
		if uErr := markRecordAndOutboxCompleted(record.ID, outboxTask.ID, txID, height, false); uErr != nil {
			log.Printf("[ConsistencyService] ⚠️ 链上存证成功但回写终态失败 record_no=%s tx=%s err=%v（保留 Outbox 待后台幂等收口）", record.RecordNo, txID, uErr)
		}
		record.Files = []model.MedicalFile{*fileRecord}
		DefaultAuditService.Log(p.DoctorID, "UPLOAD", "RECORD", record.RecordNo, doc.HospitalID, "SUCCESS", "LOW", resolveAuditIP(p.ClientIP))
	} else {
		record.Files = []model.MedicalFile{*fileRecord}
	}
	return record, nil
}

// ReconcileRecord 对指定病历执行幂等补偿与一致性修复
func (s *ConsistencyService) ReconcileRecord(recordID uint64) (*model.MedicalRecord, error) {
	unlock := s.lockKey(fmt.Sprintf("reconcile:%d", recordID))
	defer unlock()

	if !repository.IsDBInitialized() {
		return nil, errors.New("数据库未就绪")
	}

	recPtr, err := repository.DefaultMedicalRepository.FindRecordByID(recordID)
	if err != nil || recPtr == nil {
		return nil, fmt.Errorf("病历不存在: %w", err)
	}
	rec := *recPtr

	fileHash, cid := "", ""
	if primary := SelectPrimaryMedicalFile(&rec); primary != nil {
		fileHash = primary.FileHash
		cid = primary.IPFSCID
	}
	if rec.SyncStatus == SyncStatusPending && cid == "" && len(rec.Files) == 0 {
		return &rec, errors.New("病历尚未完成 IPFS 密文上传（CID 缺失），保持 PENDING 等待重传，禁止锚定空 CID")
	}
	v2Hash := ComputeRecordHashV2(&rec)
	v1Hash := ComputeRecordHashV1(&rec)

	chainData, exists := blockchain.DefaultService.QueryAsset(rec.RecordNo)
	if !exists || chainData == nil {
		var committed bool
		var recErr error
		chainData, exists, committed, recErr = reconcileMissingChainAsset(&rec, cid, fileHash, v2Hash)
		if recErr != nil {
			return &rec, recErr
		}
		if committed {
			return &rec, nil
		}
	}

	currChainHash := chainStringField(chainData, "clinical_hash", "file_hash")
	if currChainHash != v2Hash && currChainHash != v1Hash {
		rec.RetryCount++
		rec.SyncStatus = SyncStatusNeedsReconciliation
		rec.SyncError = fmt.Sprintf("链上哈希(%s)与本地临床哈希(%s)不一致，疑似单方篡改", currChainHash, v2Hash)
		_ = repository.DefaultConsistencyRepository.UpdateRecordSyncFields(rec.ID, map[string]interface{}{
			"retry_count": rec.RetryCount,
			"sync_status": rec.SyncStatus,
			"sync_error":  rec.SyncError,
		})
		return &rec, fmt.Errorf("数据存在一致性冲突: %s", rec.SyncError)
	}

	backfillConsistentRecord(&rec)
	return &rec, nil
}

func reconcileMissingChainAsset(rec *model.MedicalRecord, cid, fileHash, clinicalHash string) (map[string]interface{}, bool, bool, error) {
	txID, height, err := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", rec.RecordNo, map[string]interface{}{
		"record_no":      rec.RecordNo,
		"patient_id":     rec.PatientID,
		"doctor_id":      rec.DoctorID,
		"hospital_id":    rec.HospitalID,
		"cid":            cid,
		"file_hash":      fileHash,
		"clinical_hash":  clinicalHash,
		"data_type":      rec.DataType,
		"encounter_type": rec.EncounterType,
		"create_time":    rec.CreatedAt.UTC().Truncate(time.Second).Format(time.RFC3339),
	})
	if err != nil {
		if isChainAlreadyExistsOrTerminalErr(err) {
			if chainData, exists := blockchain.DefaultService.QueryAsset(rec.RecordNo); exists && chainData != nil {
				return chainData, true, false, nil
			}
		}
		rec.RetryCount++
		rec.SyncStatus = SyncStatusNeedsReconciliation
		rec.SyncError = fmt.Sprintf("对账补偿上链重试失败: %v", err)
		_ = repository.DefaultConsistencyRepository.UpdateRecordSyncFields(rec.ID, map[string]interface{}{
			"retry_count": rec.RetryCount,
			"sync_status": rec.SyncStatus,
			"sync_error":  rec.SyncError,
		})
		return nil, false, false, fmt.Errorf("补偿上链失败: %w", err)
	}

	rec.FabricTxID = txID
	rec.BlockHeight = height
	rec.SyncStatus = SyncStatusCompleted
	rec.SyncError = ""
	_ = repository.DefaultConsistencyRepository.UpdateRecordSyncFields(rec.ID, map[string]interface{}{
		"fabric_tx_id": txID,
		"block_height": height,
		"sync_status":  SyncStatusCompleted,
		"sync_error":   "",
	})
	log.Printf("[ConsistencyService] ✅ 成功对账并补齐病历 %s 链上存证: TxID=%s, Height=%d", rec.RecordNo, txID, height)
	return nil, true, true, nil
}

func backfillConsistentRecord(rec *model.MedicalRecord) {
	if rec.FabricTxID == "" {
		recoveredTxID, recoveredHeight := recoverMedicalRecordTxMeta(rec.RecordNo)
		txUpdates := map[string]interface{}{}
		if recoveredTxID != "" {
			txUpdates["fabric_tx_id"] = recoveredTxID
		}
		if recoveredHeight > 0 && rec.BlockHeight == 0 {
			txUpdates["block_height"] = recoveredHeight
		}
		if len(txUpdates) > 0 {
			if rows, err := repository.DefaultConsistencyRepository.BackfillRecordTxMetaIfEmpty(rec.ID, txUpdates); err == nil && rows > 0 {
				if recoveredTxID != "" {
					rec.FabricTxID = recoveredTxID
				}
				if recoveredHeight > 0 && rec.BlockHeight == 0 {
					rec.BlockHeight = recoveredHeight
				}
			}
		}
	}
	if rec.SyncStatus != SyncStatusCompleted {
		rec.SyncStatus = SyncStatusCompleted
		rec.SyncError = ""
		_ = repository.DefaultConsistencyRepository.UpdateRecordSyncFields(rec.ID, map[string]interface{}{
			"sync_status": SyncStatusCompleted,
			"sync_error":  "",
		})
	}
}

func businessTypesForRecovery(businessType string) []string {
	switch businessType {
	case "REVOKE_AUTH", "AUTH_REVOKE":
		return []string{"REVOKE_AUTH", "AUTH_REVOKE"}
	case "AUTHORIZATION", "AUTHORIZATION_KEY", "AUTH_RECORD":
		return []string{"AUTHORIZATION", "AUTHORIZATION_KEY", "AUTH_RECORD"}
	case "EMERGENCY_AUDIT", "EMERGENCY_STATUS":
		return []string{"EMERGENCY_AUDIT", "EMERGENCY_STATUS"}
	case "EMERGENCY_ACCESS", "EMERGENCY", "EMERGENCY_RECORD":
		return []string{"EMERGENCY_ACCESS", "EMERGENCY", "EMERGENCY_RECORD"}
	case "AUDIT", "AUDIT_LOG", "AUDIT_RECORD":
		return []string{"AUDIT", "AUDIT_LOG", "AUDIT_RECORD"}
	default:
		return []string{"MEDICAL_RECORD", "MEDICAL_ASSET"}
	}
}

func recoverEntityTxMeta(businessType, businessID string) (string, uint64) {
	if repository.IsDBInitialized() {
		types := businessTypesForRecovery(businessType)
		if btx, err := repository.DefaultConsistencyRepository.FindLatestBlockchainTxByTypesAndBizID(types, businessID); err == nil && btx != nil && btx.TxID != "" && !strings.HasPrefix(btx.TxID, "LOG-") {
			return btx.TxID, btx.BlockNo
		}
	}
	if (businessType == "MEDICAL_RECORD" || businessType == "MEDICAL_ASSET") && blockchain.DefaultService != nil {
		if hist, err := blockchain.DefaultService.GetHistory(businessID); err == nil {
			for i := len(hist) - 1; i >= 0; i-- {
				if hist[i].TxID != "" && !strings.HasPrefix(hist[i].TxID, "LOG-") {
					return hist[i].TxID, hist[i].BlockHeight
				}
			}
		}
	}
	return "", 0
}

func recoverMedicalRecordTxMeta(recordNo string) (string, uint64) {
	txID, blockNo := recoverEntityTxMeta("MEDICAL_RECORD", recordNo)
	if txID != "" {
		return txID, blockNo
	}
	return "RECONCILED_ON_CHAIN", 0
}

// ReconcileAllPendingOrFailed 批量对账补偿任务，分批处理未超过重试上限且已进入终态就诊的异常病历
func (s *ConsistencyService) ReconcileAllPendingOrFailed() (scanned int, reconciled int, err error) {
	return s.ReconcileAllPendingOrFailedExcluding(nil)
}

// ReconcileAllPendingOrFailedExcluding 批量对账补偿任务，跳过本轮已由 Outbox 补偿队列调度或仍持有活跃补偿任务的病历
func (s *ConsistencyService) ReconcileAllPendingOrFailedExcluding(excludeRecordNos map[string]bool) (scanned int, reconciled int, err error) {
	if !repository.IsDBInitialized() {
		return 0, 0, nil
	}

	activeTaskRecordNos := make(map[string]bool)
	for k, v := range excludeRecordNos {
		if v {
			activeTaskRecordNos[k] = true
		}
	}
	if activeBizIDs, tErr := repository.DefaultConsistencyRepository.PluckActiveMedicalRecordTaskBizIDs(); tErr == nil {
		for _, id := range activeBizIDs {
			activeTaskRecordNos[id] = true
		}
	}

	records, err := repository.DefaultConsistencyRepository.ListRecordsPendingReconciliation(
		[]string{
			SyncStatusPending,
			SyncStatusIPFSSuccess,
			SyncStatusFabricSuccess,
			SyncStatusRetrying,
			SyncStatusNeedsReconciliation,
		},
		MaxReconcileRetries,
		ReconcileBatchLimit,
	)
	if err != nil {
		return 0, 0, err
	}

	for _, r := range records {
		if activeTaskRecordNos[r.RecordNo] {
			continue
		}
		scanned++
		if _, recErr := s.ReconcileRecord(r.ID); recErr == nil {
			reconciled++
		}
	}
	return scanned, reconciled, nil
}
