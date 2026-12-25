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

// UploadRecord 录入就诊事件并在本地完成 AES-256-GCM 加密，存入 IPFS，上链锚定存证 (具备幂等拦截与 DB.Transaction 强原子事务保护)
func (s *MedicalService) UploadRecord(p UploadRecordParams) (*model.MedicalRecord, error) {
	// 0. 幂等性校验拦截 (严格绑定 doctor_id + idempotency_key，防止跨医生碰撞回放)
	var resumeRecord *model.MedicalRecord
	if p.IdempotencyKey != "" {
		existing, err := repository.DefaultMedicalRepository.FindByDoctorAndIdempotencyKeyWithFiles(p.DoctorID, p.IdempotencyKey)
		if err == nil && existing.ID > 0 {
			if existing.SyncStatus == SyncStatusPending && len(existing.Files) == 0 && existing.FabricTxID == "" {
				log.Printf("[MedicalService] ♻️ 检测到历史 IPFS 离线暂存的空附件 PENDING 记录，复用原记录续传: DoctorID=%d, IdempotencyKey=%s, ID=%d, RecordNo=%s", p.DoctorID, p.IdempotencyKey, existing.ID, existing.RecordNo)
				resumeRecord = existing
			} else {
				log.Printf("[MedicalService] ⚠️ 触发幂等拦截: DoctorID=%d, IdempotencyKey=%s, 复用既有就诊记录 ID=%d, RecordNo=%s", p.DoctorID, p.IdempotencyKey, existing.ID, existing.RecordNo)
				return existing, nil
			}
		}
	}

	doc, err := repository.DefaultUserRepository.FindByID(p.DoctorID)
	if err != nil {
		return nil, fmt.Errorf("医生不存在: %w", err)
	}
	if doc.Status == "DISABLED" {
		return nil, ErrEncounterDoctorDisabled
	}
	if err := ensureHospitalActiveForActor(doc.HospitalID, 0); err != nil {
		return nil, err
	}

	patient, patErr := repository.DefaultUserRepository.FindByID(p.PatientID)
	if patErr != nil || patient == nil || patient.Role != "patient" {
		return nil, ErrPatientNotFound
	}
	patName := strings.TrimSpace(patient.RealName)
	if patName == "" {
		patName = strings.TrimSpace(patient.Username)
	}

	// 1. 生成就诊档案业务编号（续传空附件 PENDING 记录时沿用原编号）
	recordNo := ""
	if resumeRecord != nil && resumeRecord.RecordNo != "" {
		recordNo = resumeRecord.RecordNo
	} else {
		randBytes := make([]byte, 4)
		_, _ = rand.Read(randBytes)
		recordNo = fmt.Sprintf("ENC%s%s", time.Now().Format("20060102"), hex.EncodeToString(randBytes))
	}

	// 字段兜底兼容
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

	// 若未单独上传附件，系统自动为本次就诊生成规范电子病历归档切片凭证 (符合 PDF 1.4 标准，采用确定性时间)
	if len(p.FileData) == 0 {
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
		p.FileData = pdfBytes
		p.FileName = fmt.Sprintf("临床就诊规范归档凭据_%s.pdf", recordNo)
		p.FileType = "pdf"
	}

	// 2. 使用 AES-256-GCM 信封加密原始明文，绑定 AAD (patient:ID|record:NO)，生成 SHA-256 指纹
	masterKey := config.AppConfig.GetAESMasterKey()
	cipherData, encDEK, ivNonce, fileHash, err := crypto.EncryptMedicalFile(p.FileData, p.PatientID, recordNo, masterKey)
	if err != nil {
		return nil, fmt.Errorf("AES-256-GCM 加密失败: %w", err)
	}

	record := model.MedicalRecord{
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

	// 3. 密文存储至 IPFS 节点获取唯一 CID (严禁明文磁盘落地；fabric+live 下节点不可达不生成伪 CID，保持 PENDING)
	ipfsSvc := s.GetIPFSService()
	cid, err := ipfsSvc.Add(cipherData)
	if err != nil {
		if errors.Is(err, ipfs.ErrIPFSNodeUnavailable) && repository.DB != nil {
			syncErrMsg := fmt.Sprintf("IPFS 节点暂不可达，保持待补偿: %v", err)
			if resumeRecord != nil {
				_ = repository.DB.Model(&model.MedicalRecord{}).Where("id = ?", resumeRecord.ID).Updates(map[string]interface{}{
					"sync_status": SyncStatusPending,
					"sync_error":  syncErrMsg,
				}).Error
			} else {
				record.SyncStatus = SyncStatusPending
				record.SyncError = syncErrMsg
				_ = repository.DB.Create(&record).Error
			}
		}
		return nil, fmt.Errorf("IPFS 存储失败: %w", err)
	}

	if resumeRecord != nil {
		record.ID = resumeRecord.ID
		record.RecordNo = resumeRecord.RecordNo
		record.CreatedAt = resumeRecord.CreatedAt.UTC().Truncate(time.Second)
		if record.CreatedAt.IsZero() {
			record.CreatedAt = now
		}
	}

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

	clinicalHash := ComputeRecordHashV2WithFiles(&record, fileHash, []model.MedicalFile{fileRecord})
	chainPayload := map[string]interface{}{
		"record_no":      recordNo,
		"patient_id":     p.PatientID,
		"doctor_id":      p.DoctorID,
		"hospital_id":    doc.HospitalID,
		"cid":            cid,
		"file_hash":      fileHash,
		"clinical_hash":  clinicalHash,
		"data_type":      p.DataType,
		"encounter_type": p.EncounterType,
		"create_time":    record.CreatedAt.Format(time.RFC3339),
	}
	payloadJSON, marshalErr := json.Marshal(chainPayload)
	if marshalErr != nil {
		return nil, fmt.Errorf("序列化链上存证载荷失败: %w", marshalErr)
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

	// 4. Transactional Outbox：先在 MySQL 同事务原子落库 病历 + 附件 + Outbox 补偿任务，
	// 仅在本地 DB 事务失败回滚时清理孤儿 IPFS 块；一旦 DB 提交或发起上链，严禁删除已持久化 IPFS 密文块！
	dbCommitted := false
	defer func() {
		if !dbCommitted {
			if delErr := ipfsSvc.Delete(cid); delErr != nil {
				log.Printf("[UploadCleanup] ⚠️ 本地事务回滚后清理 IPFS 孤儿密文失败 cid=%s err=%v", cid, delErr)
			} else {
				log.Printf("[UploadCleanup] 已清理本地事务回滚产生的 IPFS 孤儿密文 cid=%s", cid)
			}
		}
	}()

	err = repository.Transaction(func(tx *repository.TxRunner) error {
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
			if err := tx.Create(&record); err != nil {
				return fmt.Errorf("创建病历数据库记录失败: %w", err)
			}
		}
		fileRecord.RecordID = record.ID
		if err := tx.Create(&fileRecord); err != nil {
			return fmt.Errorf("保存病历附件记录失败: %w", err)
		}
		if err := tx.Create(&outboxTask); err != nil {
			return fmt.Errorf("写入 Outbox 补偿任务失败: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	dbCommitted = true

	// 5. 联盟链交易锚定: 提交 MedicalAsset 智能合约存证（失败时保留已落库记录、IPFS 块与 Outbox 任务由后台幂等收敛）
	var (
		txID     string
		height   uint64
		chainErr error
	)
	if blockchain.DefaultService == nil {
		chainErr = errors.New("区块链存证服务未初始化")
	} else {
		txID, height, chainErr = blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", recordNo, chainPayload)
	}
	if chainErr != nil {
		// 若并发上链导致链码返回“已存在”，读回确认并幂等收敛为 COMPLETED，严禁覆写回 RETRYING
		if blockchain.DefaultService != nil && isChainAlreadyExistsOrTerminalErr(chainErr) {
			if chainData, exists := blockchain.DefaultService.QueryAsset(recordNo); exists && chainData != nil {
				recTxID, recHeight := recoverMedicalRecordTxMeta(recordNo)
				record.FabricTxID = recTxID
				record.BlockHeight = recHeight
				record.SyncStatus = SyncStatusCompleted
				if repository.DB != nil {
					_ = repository.Transaction(func(tx *repository.TxRunner) error {
						if err := tx.Model(&model.MedicalRecord{}).
							Where("id = ? AND sync_status != ?", record.ID, SyncStatusCompleted).
							Updates(map[string]interface{}{
								"fabric_tx_id": recTxID,
								"block_height": recHeight,
								"sync_status":  SyncStatusCompleted,
								"sync_error":   "",
							}); err != nil {
							return err
						}
						return tx.Model(&model.ConsistencyTask{}).Where("id = ?", outboxTask.ID).Updates(map[string]interface{}{
							"status":        "DONE",
							"last_error":    "",
							"next_retry_at": nil,
							"updated_at":    time.Now(),
						})
					})
				}
				record.Files = []model.MedicalFile{fileRecord}
				uploadIP := p.ClientIP
				if uploadIP == "" {
					uploadIP = "SYSTEM_INTERNAL"
				}
				DefaultAuditService.Log(p.DoctorID, "UPLOAD", "RECORD", recordNo, doc.HospitalID, "SUCCESS", "LOW", uploadIP)
				return &record, nil
			}
		}
		if repository.DB != nil {
			_ = repository.DB.Model(&model.MedicalRecord{}).
				Where("id = ? AND sync_status != ?", record.ID, SyncStatusCompleted).
				Updates(map[string]interface{}{
					"sync_status": SyncStatusRetrying,
					"sync_error":  fmt.Sprintf("区块链存证待补偿: %v", chainErr),
				}).Error
			_ = repository.DB.Model(&model.ConsistencyTask{}).Where("id = ?", outboxTask.ID).Updates(map[string]interface{}{
				"last_error":    chainErr.Error(),
				"next_retry_at": nil,
				"updated_at":    time.Now(),
			}).Error
		}
		return nil, fmt.Errorf("区块链存证失败(已写入 Outbox 待补偿): %w", chainErr)
	}

	// 6. 上链成功后回写 FabricTxID / BlockHeight / SyncStatus=COMPLETED 并收敛 Outbox=DONE
	record.FabricTxID = txID
	record.BlockHeight = height
	record.SyncStatus = SyncStatusCompleted
	if uErr := repository.Transaction(func(tx *repository.TxRunner) error {
		if err := tx.Model(&model.MedicalRecord{}).Where("id = ?", record.ID).Updates(map[string]interface{}{
			"fabric_tx_id": txID,
			"block_height": height,
			"sync_status":  SyncStatusCompleted,
			"sync_error":   "",
		}); err != nil {
			return err
		}
		return tx.Model(&model.ConsistencyTask{}).Where("id = ?", outboxTask.ID).Updates(map[string]interface{}{
			"status":        "DONE",
			"last_error":    "",
			"next_retry_at": nil,
			"updated_at":    time.Now(),
		})
	}); uErr != nil {
		log.Printf("[UploadRecord] ⚠️ 链上存证已确认但回写终态失败 record_no=%s tx=%s err=%v（保留 Outbox 待后台幂等收口）", recordNo, txID, uErr)
	}

	record.Files = []model.MedicalFile{fileRecord}
	// 严格遵循链下密文存储规范，服务端本地磁盘零明文落地，数据均以 AES-256-GCM 密文托管于 IPFS
	uploadIP := p.ClientIP
	if uploadIP == "" {
		uploadIP = "SYSTEM_INTERNAL"
	}
	DefaultAuditService.Log(p.DoctorID, "UPLOAD", "RECORD", recordNo, doc.HospitalID, "SUCCESS", "LOW", uploadIP)
	return &record, nil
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

// DecryptFileAndComputeHashVerified 支持指定 bypassLocalCache 绕过本地缓存直连 Kubo 执行防篡改验真解密
func (s *MedicalService) DecryptFileAndComputeHashVerified(rec *model.MedicalRecord, file *model.MedicalFile, bypassLocalCache bool) ([]byte, string, error) {
	if file == nil || file.IPFSCID == "" {
		return nil, "", fmt.Errorf("附件 CID 为空")
	}
	ipfsSvc := s.GetIPFSService()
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
