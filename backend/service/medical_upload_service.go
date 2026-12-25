package service

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/crypto"
	"medtrust-backend/pkg/ipfs"
	"medtrust-backend/pkg/pdf"
	"medtrust-backend/repository"
	"sort"
	"strings"
	"time"
)

type UploadRecordParams struct {
	DoctorID         uint64
	PatientID        uint64
	DataType         string
	OnsetTime        string
	Duration         string
	Symptoms         string
	Etiology         string
	TreatmentPlan    string
	VitalSigns       string
	Diagnosis        string
	FileName         string
	FileType         string
	FileData         []byte
	EncounterType    string
	DepartmentName   string
	Status           string
	ChiefComplaint   string
	PresentIllness   string
	InitialDiagnosis string
	DiagnosticBasis  string
	NeedExam         bool
	ExamItems        string
	ExamReason       string
	ExamResult       string
	ExamDoctor       string
	ExamTime         string
	ClientIP         string
	IdempotencyKey   string
}

func (u *MedicalUploadService) medical() *MedicalService {
	if u != nil && u.parent != nil {
		return u.parent
	}
	return DefaultMedicalService
}

// UploadRecord 兼容门面：委托至 MedicalUploadService.UploadRecord。
func (s *MedicalService) UploadRecord(p UploadRecordParams) (*model.MedicalRecord, error) {
	if s != nil && s.Upload != nil {
		return s.Upload.UploadRecord(p)
	}
	return (&MedicalUploadService{parent: s}).UploadRecord(p)
}

// UploadRecord 录入就诊事件并在本地完成 AES-256-GCM 加密，存入 IPFS，上链锚定存证 (具备幂等拦截与 DB.Transaction 强原子事务保护)
func (u *MedicalUploadService) UploadRecord(p UploadRecordParams) (*model.MedicalRecord, error) {
	resumeRecord, idempHit := checkUploadIdempotency(p)
	if idempHit != nil {
		return idempHit, nil
	}

	doc, patName, err := validateUploadActors(p)
	if err != nil {
		return nil, err
	}

	p, recordNo, now, err := prepareUploadPayload(p, resumeRecord, doc, patName)
	if err != nil {
		return nil, err
	}

	masterKey := config.AppConfig.GetAESMasterKey()
	cipherData, encDEK, ivNonce, fileHash, err := crypto.EncryptMedicalFile(p.FileData, p.PatientID, recordNo, masterKey)
	if err != nil {
		return nil, fmt.Errorf("AES-256-GCM 加密失败: %w", err)
	}

	record := buildUploadRecordModel(p, recordNo, doc, now)
	ipfsSvc := u.medical().GetIPFSService()
	cid, err := ipfsSvc.Add(cipherData)
	if err != nil {
		handleUploadIPFSFailure(err, resumeRecord, &record)
		return nil, fmt.Errorf("IPFS 存储失败: %w", err)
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

	dbCommitted := false
	defer cleanupOrphanIPFS(&dbCommitted, ipfsSvc, cid, "UploadCleanup")

	if err := persistUploadWithOutbox(resumeRecord, &record, &fileRecord, &outboxTask); err != nil {
		return nil, err
	}
	dbCommitted = true

	return u.anchorUploadedRecord(p, doc, &record, &fileRecord, &outboxTask, chainPayload)
}

func checkUploadIdempotency(p UploadRecordParams) (*model.MedicalRecord, *model.MedicalRecord) {
	if p.IdempotencyKey == "" {
		return nil, nil
	}
	existing, err := repository.DefaultMedicalRepository.FindByDoctorAndIdempotencyKeyWithFiles(p.DoctorID, p.IdempotencyKey)
	if err != nil || existing.ID == 0 {
		return nil, nil
	}
	if existing.SyncStatus == SyncStatusPending && len(existing.Files) == 0 && existing.FabricTxID == "" {
		log.Printf("[MedicalService] ♻️ 检测到历史 IPFS 离线暂存的空附件 PENDING 记录，复用原记录续传: DoctorID=%d, IdempotencyKey=%s, ID=%d, RecordNo=%s", p.DoctorID, p.IdempotencyKey, existing.ID, existing.RecordNo)
		return existing, nil
	}
	log.Printf("[MedicalService] ⚠️ 触发幂等拦截: DoctorID=%d, IdempotencyKey=%s, 复用既有就诊记录 ID=%d, RecordNo=%s", p.DoctorID, p.IdempotencyKey, existing.ID, existing.RecordNo)
	return nil, existing
}

func validateUploadActors(p UploadRecordParams) (*model.User, string, error) {
	doc, err := repository.DefaultUserRepository.FindByID(p.DoctorID)
	if err != nil {
		return nil, "", fmt.Errorf("医生不存在: %w", err)
	}
	if doc.Status == "DISABLED" {
		return nil, "", ErrEncounterDoctorDisabled
	}
	if err := ensureHospitalActiveForActor(doc.HospitalID, 0); err != nil {
		return nil, "", err
	}
	patient, patErr := repository.DefaultUserRepository.FindByID(p.PatientID)
	if patErr != nil || patient == nil || patient.Role != "patient" {
		return nil, "", ErrPatientNotFound
	}
	patName := strings.TrimSpace(patient.RealName)
	if patName == "" {
		patName = strings.TrimSpace(patient.Username)
	}
	return doc, patName, nil
}

func prepareUploadPayload(p UploadRecordParams, resumeRecord *model.MedicalRecord, doc *model.User, patName string) (UploadRecordParams, string, time.Time, error) {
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
	if p.DataType == "" {
		p.DataType = "EMR"
	}
	if p.EncounterType == "" {
		p.EncounterType = "OUTPATIENT"
	}
	if p.DepartmentName == "" {
		p.DepartmentName = "综合门诊"
	}
	// DOC-04: 直传归档接口会立即锚定上链，强制归档为终态 COMPLETED，严禁携带未完成中间态上链
	p.Status = "COMPLETED"

	now := time.Now().UTC().Truncate(time.Second)
	if len(p.FileData) == 0 {
		pdfBytes, err := generateUploadAttestationPDF(p, recordNo, doc, patName, now)
		if err != nil {
			return p, "", now, err
		}
		p.FileData = pdfBytes
		p.FileName = fmt.Sprintf("临床就诊规范归档凭据_%s.pdf", recordNo)
		p.FileType = "pdf"
	}
	return p, recordNo, now, nil
}

func generateUploadAttestationPDF(p UploadRecordParams, recordNo string, doc *model.User, patName string, now time.Time) ([]byte, error) {
	hospName := doc.HospitalName
	if hospName == "" && doc.HospitalID > 0 {
		if hosp, err := repository.DefaultHospitalRepository.FindByID(doc.HospitalID); err == nil && hosp.Name != "" {
			hospName = hosp.Name
		}
	}
	pdfBytes, pdfErr := pdf.GenerateAttestationPDF(pdf.AttestationData{
		RecordNo:         recordNo,
		HospitalName:     hospName,
		EncounterType:    p.EncounterType,
		DepartmentName:   p.DepartmentName,
		PatientName:      patName,
		DoctorName:       doc.RealName,
		CreatedAt:        now,
		IssuedAt:         now,
		ChiefComplaint:   p.ChiefComplaint,
		PresentIllness:   p.PresentIllness,
		OnsetTime:        p.OnsetTime,
		Duration:         p.Duration,
		VitalSigns:       p.VitalSigns,
		ExamResult:       p.ExamResult,
		InitialDiagnosis: p.InitialDiagnosis,
		DiagnosticBasis:  p.DiagnosticBasis,
		Diagnosis:        p.Diagnosis,
		Etiology:         p.Etiology,
		TreatmentPlan:    p.TreatmentPlan,
	})
	if pdfErr != nil {
		return nil, fmt.Errorf("生成规范电子病历归档 PDF 凭据失败: %w", pdfErr)
	}
	if len(pdfBytes) == 0 {
		return nil, errors.New("生成规范电子病历归档 PDF 凭据失败: PDF 内容为空")
	}
	return pdfBytes, nil
}

func buildUploadRecordModel(p UploadRecordParams, recordNo string, doc *model.User, now time.Time) model.MedicalRecord {
	return model.MedicalRecord{
		RecordNo:         recordNo,
		PatientID:        p.PatientID,
		DoctorID:         p.DoctorID,
		HospitalID:       doc.HospitalID,
		DepartmentID:     resolveRecordDepartmentID(*doc, p.DepartmentName),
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
		IdempotencyKey:   p.IdempotencyKey,
		SyncStatus:       SyncStatusPending,
		CreatedAt:        now,
	}
}

func handleUploadIPFSFailure(err error, resumeRecord *model.MedicalRecord, record *model.MedicalRecord) {
	if !errors.Is(err, ipfs.ErrIPFSNodeUnavailable) || repository.DB == nil {
		return
	}
	syncErrMsg := fmt.Sprintf("IPFS 节点暂不可达，保持待补偿: %v", err)
	if resumeRecord != nil {
		_ = repository.DB.Model(&model.MedicalRecord{}).Where("id = ?", resumeRecord.ID).Updates(map[string]interface{}{
			"sync_status": SyncStatusPending,
			"sync_error":  syncErrMsg,
		}).Error
		return
	}
	record.SyncStatus = SyncStatusPending
	record.SyncError = syncErrMsg
	_ = repository.DB.Create(record).Error
}

func applyResumeRecordMetadata(resumeRecord *model.MedicalRecord, record *model.MedicalRecord, now time.Time) {
	if resumeRecord == nil {
		return
	}
	record.ID = resumeRecord.ID
	record.RecordNo = resumeRecord.RecordNo
	record.CreatedAt = resumeRecord.CreatedAt.UTC().Truncate(time.Second)
	if record.CreatedAt.IsZero() {
		record.CreatedAt = now
	}
}

func buildRecordOutbox(recordNo string, record *model.MedicalRecord, hospitalID uint64, cid, fileHash string, allFiles []model.MedicalFile, createTime, now time.Time) (map[string]interface{}, model.ConsistencyTask, error) {
	clinicalHash := ComputeRecordHashV2WithFiles(record, fileHash, allFiles)
	chainPayload := map[string]interface{}{
		"record_no":      recordNo,
		"patient_id":     record.PatientID,
		"doctor_id":      record.DoctorID,
		"hospital_id":    hospitalID,
		"cid":            cid,
		"file_hash":      fileHash,
		"clinical_hash":  clinicalHash,
		"data_type":      record.DataType,
		"encounter_type": record.EncounterType,
		"create_time":    createTime.Format(time.RFC3339),
	}
	payloadJSON, marshalErr := json.Marshal(chainPayload)
	if marshalErr != nil {
		return nil, model.ConsistencyTask{}, fmt.Errorf("序列化链上存证载荷失败: %w", marshalErr)
	}
	// 初始延迟 90s 再允许后台补偿协程抢占，避免与当前同步 CommitAsset 竞态双提交
	initialNextRetry := time.Now().Add(90 * time.Second)
	outboxTask := model.ConsistencyTask{
		BusinessType: "MEDICAL_RECORD",
		BusinessID:   recordNo,
		PayloadJSON:  string(payloadJSON),
		Status:       "PENDING_RETRY",
		RetryCount:   0,
		LastError:    "awaiting initial blockchain commit",
		NextRetryAt:  &initialNextRetry,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	return chainPayload, outboxTask, nil
}

func cleanupOrphanIPFS(dbCommitted *bool, ipfsSvc ipfs.IPFSService, cid, logTag string) {
	if *dbCommitted || cid == "" {
		return
	}
	if delErr := ipfsSvc.Delete(cid); delErr != nil {
		log.Printf("[%s] ⚠️ 本地事务回滚后清理 IPFS 孤儿密文失败 cid=%s err=%v", logTag, cid, delErr)
	} else {
		log.Printf("[%s] 已清理本地事务回滚产生的 IPFS 孤儿密文 cid=%s", logTag, cid)
	}
}

func persistUploadWithOutbox(resumeRecord *model.MedicalRecord, record *model.MedicalRecord, fileRecord *model.MedicalFile, outboxTask *model.ConsistencyTask) error {
	return repository.Transaction(func(tx *repository.TxRunner) error {
		if resumeRecord != nil {
			rows, uErr := tx.Model(&model.MedicalRecord{}).
				Where("id = ? AND sync_status = ? AND (fabric_tx_id = '' OR fabric_tx_id IS NULL)", record.ID, SyncStatusPending).
				UpdatesRows(map[string]interface{}{
					"patient_id":        record.PatientID,
					"hospital_id":       record.HospitalID,
					"department_id":     record.DepartmentID,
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
				return fmt.Errorf("更新续传病历记录失败: %w", uErr)
			}
			if rows == 0 {
				return fmt.Errorf("续传目标病历状态已变更，请重新查询")
			}
		} else {
			if err := tx.Create(record); err != nil {
				return fmt.Errorf("创建病历数据库记录失败: %w", err)
			}
		}
		fileRecord.RecordID = record.ID
		if err := tx.Create(fileRecord); err != nil {
			return fmt.Errorf("保存病历附件记录失败: %w", err)
		}
		if err := tx.Create(outboxTask); err != nil {
			return fmt.Errorf("写入 Outbox 补偿任务失败: %w", err)
		}
		return nil
	})
}

// anchorRecordWithOutbox 提交联盟链存证并收敛 Outbox 状态（UploadRecord 与 CompleteEncounterFinal 共享）。
// 返回 (txID, height, recoveredFromAlreadyExists, err)。
func anchorRecordWithOutbox(record *model.MedicalRecord, outboxID uint64, chainPayload map[string]interface{}, logTag string) (string, uint64, bool, error) {
	var (
		txID     string
		height   uint64
		chainErr error
	)
	if blockchain.DefaultService == nil {
		chainErr = errors.New("区块链存证服务未初始化")
	} else {
		txID, height, chainErr = blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", record.RecordNo, chainPayload)
	}
	if chainErr != nil {
		if blockchain.DefaultService != nil && isChainAlreadyExistsOrTerminalErr(chainErr) {
			if chainData, exists := blockchain.DefaultService.QueryAsset(record.RecordNo); exists && chainData != nil {
				recTxID, recHeight := recoverMedicalRecordTxMeta(record.RecordNo)
				record.FabricTxID = recTxID
				record.BlockHeight = recHeight
				record.SyncStatus = SyncStatusCompleted
				markRecordAndOutboxCompleted(record.ID, outboxID, recTxID, recHeight, true)
				return recTxID, recHeight, true, nil
			}
		}
		markRecordRetryingAndOutboxError(record.ID, outboxID, chainErr)
		return "", 0, false, chainErr
	}

	record.FabricTxID = txID
	record.BlockHeight = height
	record.SyncStatus = SyncStatusCompleted
	if uErr := markRecordAndOutboxCompleted(record.ID, outboxID, txID, height, false); uErr != nil {
		log.Printf("[%s] ⚠️ 链上存证已确认但回写终态失败 record_no=%s tx=%s err=%v（保留 Outbox 待后台幂等收口）", logTag, record.RecordNo, txID, uErr)
	}
	return txID, height, false, nil
}

func markRecordAndOutboxCompleted(recordID, outboxID uint64, txID string, height uint64, guardNotCompleted bool) error {
	if guardNotCompleted && repository.DB == nil {
		return nil
	}
	return repository.Transaction(func(tx *repository.TxRunner) error {
		q := tx.Model(&model.MedicalRecord{})
		if guardNotCompleted {
			q = q.Where("id = ? AND sync_status != ?", recordID, SyncStatusCompleted)
		} else {
			q = q.Where("id = ?", recordID)
		}
		if err := q.Updates(map[string]interface{}{
			"fabric_tx_id": txID,
			"block_height": height,
			"sync_status":  SyncStatusCompleted,
			"sync_error":   "",
		}); err != nil {
			return err
		}
		return tx.Model(&model.ConsistencyTask{}).Where("id = ?", outboxID).Updates(map[string]interface{}{
			"status":        "DONE",
			"last_error":    "",
			"next_retry_at": nil,
			"updated_at":    time.Now(),
		})
	})
}

func markRecordRetryingAndOutboxError(recordID, outboxID uint64, chainErr error) {
	if repository.DB == nil {
		return
	}
	_ = repository.DB.Model(&model.MedicalRecord{}).
		Where("id = ? AND sync_status != ?", recordID, SyncStatusCompleted).
		Updates(map[string]interface{}{
			"sync_status": SyncStatusRetrying,
			"sync_error":  fmt.Sprintf("区块链存证待补偿: %v", chainErr),
		}).Error
	_ = repository.DB.Model(&model.ConsistencyTask{}).Where("id = ?", outboxID).Updates(map[string]interface{}{
		"last_error":    chainErr.Error(),
		"next_retry_at": nil,
		"updated_at":    time.Now(),
	}).Error
}

func (u *MedicalUploadService) anchorUploadedRecord(p UploadRecordParams, doc *model.User, record *model.MedicalRecord, fileRecord *model.MedicalFile, outboxTask *model.ConsistencyTask, chainPayload map[string]interface{}) (*model.MedicalRecord, error) {
	_, _, _, chainErr := anchorRecordWithOutbox(record, outboxTask.ID, chainPayload, "UploadRecord")
	if chainErr != nil {
		return nil, fmt.Errorf("区块链存证失败(已写入 Outbox 待补偿): %w", chainErr)
	}
	record.Files = []model.MedicalFile{*fileRecord}
	DefaultAuditService.Log(p.DoctorID, "UPLOAD", "RECORD", record.RecordNo, doc.HospitalID, "SUCCESS", "LOW", resolveAuditIP(p.ClientIP))
	return record, nil
}

// ComputeRecordHash 计算结构化病历与影像哈希综合指纹，任何字段被篡改均会导致哈希不符
type clinicalHashPayload struct {
	RecordNo         string `json:"record_no"`
	DataType         string `json:"data_type"`
	EncounterType    string `json:"encounter_type"`
	DepartmentName   string `json:"department_name"`
	OnsetTime        string `json:"onset_time"`
	Duration         string `json:"duration"`
	Symptoms         string `json:"symptoms"`
	Etiology         string `json:"etiology"`
	TreatmentPlan    string `json:"treatment_plan"`
	Diagnosis        string `json:"diagnosis"`
	ChiefComplaint   string `json:"chief_complaint"`
	PresentIllness   string `json:"present_illness"`
	VitalSigns       string `json:"vital_signs"`
	InitialDiagnosis string `json:"initial_diagnosis"`
	DiagnosticBasis  string `json:"diagnostic_basis"`
	ExamItems        string `json:"exam_items"`
	ExamReason       string `json:"exam_reason"`
	ExamResult       string `json:"exam_result"`
	FileHash         string `json:"file_hash"`
}

// ComputeRecordHashWithFileHash 基于全量临床结构化字段与指定附件 SHA-256 计算规范 JSON 指纹，
// 防止分隔符注入并确保任何临床明细或检査所见被篡改均导致哈希失配。
func ComputeRecordHashWithFileHash(r *model.MedicalRecord, fileHash string) string {
	if r == nil {
		return crypto.CalculateSHA256(nil)
	}
	payload := clinicalHashPayload{
		RecordNo:         r.RecordNo,
		DataType:         r.DataType,
		EncounterType:    r.EncounterType,
		DepartmentName:   r.DepartmentName,
		OnsetTime:        r.OnsetTime,
		Duration:         r.Duration,
		Symptoms:         r.Symptoms,
		Etiology:         r.Etiology,
		TreatmentPlan:    r.TreatmentPlan,
		Diagnosis:        r.Diagnosis,
		ChiefComplaint:   r.ChiefComplaint,
		PresentIllness:   r.PresentIllness,
		VitalSigns:       r.VitalSigns,
		InitialDiagnosis: r.InitialDiagnosis,
		DiagnosticBasis:  r.DiagnosticBasis,
		ExamItems:        r.ExamItems,
		ExamReason:       r.ExamReason,
		ExamResult:       r.ExamResult,
		FileHash:         fileHash,
	}
	raw, _ := json.Marshal(payload)
	return crypto.CalculateSHA256(raw)
}

// normalizeClinicalText 归一化跨平台换行符 (\r\n -> \n)，消除 Windows/Linux 提交换行差异引起的假篡改
func normalizeClinicalText(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

// clinicalHashPayloadV2 病历结构化综合哈希 v2 规范负载：
// 完整锚定归属元数据（PatientID/DoctorID/HospitalID）、临床全字段（含 Title/NeedExam/ExamDoctor/ExamTime/CreatedAt）
// 以及按字典序排序的全量附件指纹，彻底杜绝归属字段篡改与追加/删除伪造附件绕过。
type clinicalHashPayloadV2 struct {
	Version          int      `json:"v"`
	RecordNo         string   `json:"record_no"`
	PatientID        uint64   `json:"patient_id"`
	DoctorID         uint64   `json:"doctor_id"`
	HospitalID       uint64   `json:"hospital_id"`
	DataType         string   `json:"data_type"`
	Title            string   `json:"title"`
	EncounterType    string   `json:"encounter_type"`
	DepartmentName   string   `json:"department_name"`
	OnsetTime        string   `json:"onset_time"`
	Duration         string   `json:"duration"`
	Symptoms         string   `json:"symptoms"`
	Etiology         string   `json:"etiology"`
	TreatmentPlan    string   `json:"treatment_plan"`
	Diagnosis        string   `json:"diagnosis"`
	ChiefComplaint   string   `json:"chief_complaint"`
	PresentIllness   string   `json:"present_illness"`
	VitalSigns       string   `json:"vital_signs"`
	InitialDiagnosis string   `json:"initial_diagnosis"`
	DiagnosticBasis  string   `json:"diagnostic_basis"`
	NeedExam         bool     `json:"need_exam"`
	ExamItems        string   `json:"exam_items"`
	ExamReason       string   `json:"exam_reason"`
	ExamResult       string   `json:"exam_result"`
	ExamDoctor       string   `json:"exam_doctor"`
	ExamTime         string   `json:"exam_time"`
	CreatedAt        string   `json:"created_at"`
	FileHash         string   `json:"file_hash"`
	AttachmentHashes []string `json:"attachment_hashes"`
}

func buildSortedAttachmentFingerprints(files []model.MedicalFile) []string {
	if len(files) == 0 {
		return []string{}
	}
	fps := make([]string, 0, len(files))
	for _, f := range files {
		fps = append(fps, fmt.Sprintf("%s|%s|%s",
			strings.TrimSpace(f.FileHash),
			strings.TrimSpace(f.IPFSCID),
			strings.TrimSpace(f.FileName),
		))
	}
	sort.Strings(fps)
	return fps
}

// ComputeRecordHashV2WithFiles 计算 v2 全归属字段 + 全附件排序指纹综合哈希
func ComputeRecordHashV2WithFiles(r *model.MedicalRecord, primaryFileHash string, files []model.MedicalFile) string {
	if r == nil {
		return crypto.CalculateSHA256(nil)
	}
	createdAtStr := ""
	if !r.CreatedAt.IsZero() {
		createdAtStr = r.CreatedAt.UTC().Truncate(time.Second).Format(time.RFC3339)
	}
	payload := clinicalHashPayloadV2{
		Version:          2,
		RecordNo:         strings.TrimSpace(r.RecordNo),
		PatientID:        r.PatientID,
		DoctorID:         r.DoctorID,
		HospitalID:       r.HospitalID,
		DataType:         normalizeClinicalText(r.DataType),
		Title:            normalizeClinicalText(r.Title),
		EncounterType:    normalizeClinicalText(r.EncounterType),
		DepartmentName:   normalizeClinicalText(r.DepartmentName),
		OnsetTime:        normalizeClinicalText(r.OnsetTime),
		Duration:         normalizeClinicalText(r.Duration),
		Symptoms:         normalizeClinicalText(r.Symptoms),
		Etiology:         normalizeClinicalText(r.Etiology),
		TreatmentPlan:    normalizeClinicalText(r.TreatmentPlan),
		Diagnosis:        normalizeClinicalText(r.Diagnosis),
		ChiefComplaint:   normalizeClinicalText(r.ChiefComplaint),
		PresentIllness:   normalizeClinicalText(r.PresentIllness),
		VitalSigns:       normalizeClinicalText(r.VitalSigns),
		InitialDiagnosis: normalizeClinicalText(r.InitialDiagnosis),
		DiagnosticBasis:  normalizeClinicalText(r.DiagnosticBasis),
		NeedExam:         r.NeedExam,
		ExamItems:        normalizeClinicalText(r.ExamItems),
		ExamReason:       normalizeClinicalText(r.ExamReason),
		ExamResult:       normalizeClinicalText(r.ExamResult),
		ExamDoctor:       normalizeClinicalText(r.ExamDoctor),
		ExamTime:         normalizeClinicalText(r.ExamTime),
		CreatedAt:        createdAtStr,
		FileHash:         strings.TrimSpace(primaryFileHash),
		AttachmentHashes: buildSortedAttachmentFingerprints(files),
	}
	raw, _ := json.Marshal(payload)
	return crypto.CalculateSHA256(raw)
}

// ComputeRecordHashV2 自动加载关联附件并计算 v2 病历综合哈希
func ComputeRecordHashV2(r *model.MedicalRecord) string {
	if r == nil {
		return crypto.CalculateSHA256(nil)
	}
	if len(r.Files) == 0 && r.ID > 0 {
		if files, err := repository.DefaultMedicalRepository.FindFilesByRecordID(r.ID); err == nil {
			r.Files = files
		}
	}
	fileHash := ""
	if primary := SelectPrimaryMedicalFile(r); primary != nil {
		fileHash = primary.FileHash
	}
	return ComputeRecordHashV2WithFiles(r, fileHash, r.Files)
}

// ComputeRecordHashV1 保留 v1 综合哈希计算入口，专用于兼容存量已上链 v1 种子病历核验
func ComputeRecordHashV1(r *model.MedicalRecord) string {
	if r == nil {
		return crypto.CalculateSHA256(nil)
	}
	if len(r.Files) == 0 && r.ID > 0 {
		if files, err := repository.DefaultMedicalRepository.FindFilesByRecordID(r.ID); err == nil {
			r.Files = files
		}
	}
	fileHash := ""
	if primary := SelectPrimaryMedicalFile(r); primary != nil {
		fileHash = primary.FileHash
	}
	return ComputeRecordHashWithFileHash(r, fileHash)
}

// ComputeRecordHash 计算结构化病历与全量附件的综合指纹（默认输出 v2 规范哈希）
func ComputeRecordHash(r *model.MedicalRecord) string {
	return ComputeRecordHashV2(r)
}

// DecryptFileAndComputeHash 从 IPFS 拉取密文并在内存中执行 AES-256-GCM 验签解密，返回解密后明文、重算的 SHA-256 及错误信息
func (s *MedicalService) DecryptFileAndComputeHash(rec *model.MedicalRecord, file *model.MedicalFile) ([]byte, string, error) {
	return s.DecryptFileAndComputeHashVerified(rec, file, false)
}

// DecryptFileAndComputeHashVerified 兼容门面：委托至 MedicalUploadService.DecryptFileAndComputeHashVerified。
func (s *MedicalService) DecryptFileAndComputeHashVerified(rec *model.MedicalRecord, file *model.MedicalFile, bypassLocalCache bool) ([]byte, string, error) {
	if s != nil && s.Upload != nil {
		return s.Upload.DecryptFileAndComputeHashVerified(rec, file, bypassLocalCache)
	}
	return (&MedicalUploadService{parent: s}).DecryptFileAndComputeHashVerified(rec, file, bypassLocalCache)
}

// DecryptFileAndComputeHashVerified 支持指定 bypassLocalCache 绕过本地缓存直连 Kubo 执行防篡改验真解密
func (u *MedicalUploadService) DecryptFileAndComputeHashVerified(rec *model.MedicalRecord, file *model.MedicalFile, bypassLocalCache bool) ([]byte, string, error) {
	if file == nil || file.IPFSCID == "" {
		return nil, "", fmt.Errorf("附件 CID 为空")
	}
	ipfsSvc := u.medical().GetIPFSService()
	cipherPack, err := ipfsSvc.CatVerified(file.IPFSCID, bypassLocalCache)
	if err != nil {
		return nil, "", fmt.Errorf("从 IPFS 拉取密文失败 (CID=%s): %w", file.IPFSCID, err)
	}
	if len(cipherPack) == 0 {
		return nil, "", fmt.Errorf("IPFS 密文块为空 (CID=%s)", file.IPFSCID)
	}

	var plainData []byte
	var decErr error
	if file.EncryptedDEK != "" && file.IVNonce != "" {
		masterKey := config.AppConfig.GetAESMasterKey()
		prevMasterKey := config.AppConfig.GetAESPreviousMasterKey()
		plainData, decErr = crypto.DecryptMedicalFileWithKeys(cipherPack, file.EncryptedDEK, file.IVNonce, rec.PatientID, rec.RecordNo, masterKey, prevMasterKey)
	} else {
		if rec.RecordNo == "" {
			return nil, "", fmt.Errorf("病历编号为空，拒绝弱派生解密")
		}
		plainData, decErr = crypto.DecryptRecordFile(cipherPack, rec.PatientID, rec.RecordNo)
		// 非生产环境下向下兼容未配置独立 AES_MASTER_KEY 前生成的旧派生密文（严禁回退到 recordNo="" 弱派生）
		if decErr != nil && !config.AppConfig.IsProduction() {
			plainData, decErr = crypto.DecryptRecordFileWithSecret(cipherPack, rec.PatientID, rec.RecordNo, crypto.DefaultMasterSecret)
		}
	}
	if decErr != nil || len(plainData) == 0 {
		if errors.Is(decErr, crypto.ErrKEKMismatch) {
			return nil, "", fmt.Errorf("信封主密钥 KEK 版本不匹配（请检查 AES_MASTER_KEY / AES_PREVIOUS_MASTER_KEY 配置）: %w", decErr)
		}
		return nil, "", fmt.Errorf("AES-256-GCM 认证标签或 AAD 校验失败: %w", decErr)
	}
	return plainData, crypto.ComputeSHA256(plainData), nil
}

// SelectPrimaryMedicalFile 选择用于链上锚定核验的主归档附件
func SelectPrimaryMedicalFile(r *model.MedicalRecord) *model.MedicalFile {
	if r == nil || len(r.Files) == 0 {
		return nil
	}
	target := &r.Files[len(r.Files)-1]
	for i := len(r.Files) - 1; i >= 0; i-- {
		if strings.Contains(r.Files[i].FileName, "归档凭据") || strings.Contains(r.Files[i].FileName, r.RecordNo) {
			target = &r.Files[i]
			break
		}
	}
	return target
}

// MatchRecordChainFileHash 统一校验主归档附件或同病历多附件与链上登记 file_hash 的一致性。
// 当提供 decryptedHash 时，首先要求其与 primaryFile.FileHash（若非空）一致；在主附件通过校验的前提下，
// 若链上 file_hash 锚定于同病历的其他历史附件，也视为多附件归档场景一致。
func MatchRecordChainFileHash(files []model.MedicalFile, primaryFile *model.MedicalFile, decryptedHash, chainFileHash string) (string, bool) {
	if primaryFile == nil {
		return "", chainFileHash == ""
	}
	localHash := primaryFile.FileHash
	if decryptedHash != "" {
		if primaryFile.FileHash == "" || decryptedHash != primaryFile.FileHash {
			return decryptedHash, false
		}
		localHash = decryptedHash
	}
	if chainFileHash == "" || localHash == chainFileHash {
		return localHash, true
	}
	if len(files) > 1 {
		for _, f := range files {
			if f.FileHash == chainFileHash {
				return f.FileHash, true
			}
		}
	}
	return localHash, false
}

// ShortHashPrefix 安全截取哈希前 16 位用于告警展示，避免短串切片越界 panic。
func ShortHashPrefix(h string) string {
	if len(h) <= 16 {
		return h
	}
	return h[:16]
}
