package service

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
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
	// keyLocks 按 key（idempotencyKey 或 recordID）粒度引用计数加锁：
	// 同一业务键并发请求串行化，不同键并行执行；所有持有者释放后立即清理 map 条目，杜绝内存泄漏。
	locksMu  sync.Mutex
	keyLocks map[string]*refCountedKeyLock
}

var DefaultConsistencyService = &ConsistencyService{}

// lockKey 取出（或创建）该业务键专属的引用计数互斥锁并加锁，解锁后在无其他等待者时回收条目。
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
	lockKey := ""
	if idempotencyKey != "" {
		lockKey = fmt.Sprintf("%d:%s", p.DoctorID, idempotencyKey)
	} else {
		// 无幂等键时退化为"医生+患者+纳秒"随机键：等效于不互斥，但保持 unlock 语义一致
		lockKey = fmt.Sprintf("anon:%d:%d", p.DoctorID, time.Now().UnixNano())
	}
	unlock := s.lockKey(lockKey)
	defer unlock()

	// 1. 幂等性校验 (严格按 doctor_id + idempotency_key 隔离)
	var resumeRecord *model.MedicalRecord
	if idempotencyKey != "" && repository.DB != nil {
		var existing model.MedicalRecord
		if err := repository.DB.Where("doctor_id = ? AND idempotency_key = ?", p.DoctorID, idempotencyKey).First(&existing).Error; err == nil {
			var files []model.MedicalFile
			_ = repository.DB.Where("record_id = ?", existing.ID).Find(&files)
			existing.Files = files
			if existing.SyncStatus == SyncStatusPending && len(files) == 0 && existing.FabricTxID == "" {
				log.Printf("[ConsistencyService] ♻️ 检测到历史 IPFS 离线暂存的空附件 PENDING 记录，复用原记录续传: DoctorID=%d, IdempotencyKey=%s, ID=%d, RecordNo=%s", p.DoctorID, idempotencyKey, existing.ID, existing.RecordNo)
				resumeRecord = &existing
			} else {
				log.Printf("[ConsistencyService] ⚠️ 触发幂等重放拦截: DoctorID=%d, IdempotencyKey=%s, 已存在记录 ID=%d, RecordNo=%s", p.DoctorID, idempotencyKey, existing.ID, existing.RecordNo)
				return &existing, nil
			}
		}
	}

	var doc model.User
	if repository.DB != nil {
		if err := repository.DB.First(&doc, p.DoctorID).Error; err != nil {
			return nil, errors.New("医生信息不存在")
		}
	} else {
		doc = model.User{ID: p.DoctorID, HospitalID: 1}
	}

	patientName := ""
	if repository.DB != nil {
		var pat model.User
		if err := repository.DB.First(&pat, p.PatientID).Error; err != nil || pat.Role != "patient" {
			return nil, ErrPatientNotFound
		}
		patientName = strings.TrimSpace(pat.RealName)
		if patientName == "" {
			patientName = strings.TrimSpace(pat.Username)
		}
	}

	// 生成业务编号（续传空附件 PENDING 记录时沿用原编号）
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
	// 落库前统一所有默认值（与 GORM 标签严格对齐），防止先算哈希再由 DB 填充默认科室 "综合门诊" 引发假篡改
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

	// 初始草稿记录（处于 PENDING 状态）
	record := model.MedicalRecord{
		RecordNo:         recordNo,
		PatientID:        p.PatientID,
		DoctorID:         p.DoctorID,
		HospitalID:       doc.HospitalID,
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

	// 阶段 1: 密文上链下存储 (IPFS) — WP-09: 统一 AES-256-GCM 信封加密 (随机 DEK + MasterKey 封装 + AAD 绑定)
	masterKey := config.AppConfig.GetAESMasterKey()
	cipherData, encDEK, ivNonce, fileHash, err := crypto.EncryptMedicalFile(p.FileData, p.PatientID, recordNo, masterKey)
	if err != nil {
		return nil, fmt.Errorf("AES-256-GCM 信封加密失败: %w", err)
	}
	pack := cipherData

	ipfsSvc := DefaultMedicalService.GetIPFSService()
	cid, err := ipfsSvc.PutData(pack)
	if err != nil {
		// fabric+live 下 Kubo 不可达保持 PENDING 待补偿（绝不伪造离线 CID 上链，亦不置为不可恢复终态）
		syncErrMsg := fmt.Sprintf("IPFS 上传失败，保持 PENDING 待补偿: %v", err)
		if repository.DB != nil {
			if resumeRecord != nil {
				_ = repository.DB.Model(&model.MedicalRecord{}).Where("id = ?", resumeRecord.ID).Updates(map[string]interface{}{
					"sync_status": SyncStatusPending,
					"sync_error":  syncErrMsg,
				}).Error
			} else {
				record.SyncStatus = SyncStatusPending
				record.SyncError = syncErrMsg
				_ = repository.DB.Create(&record)
			}
		}
		return nil, fmt.Errorf("阶段一 IPFS 上传失败(已保持 PENDING): %w", err)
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

	// 计算包含全归属字段、规范化临床结构化字段与全附件排序指纹的 v2 综合哈希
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
	payloadJSON, _ := json.Marshal(chainPayload)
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

	// 阶段 2: Transactional Outbox 先落 MySQL 事务（病历 + 附件 + Outbox 任务）
	if repository.DB != nil {
		dbCommitted := false
		defer func() {
			if !dbCommitted {
				_ = ipfsSvc.Delete(cid)
			}
		}()

		record.SyncStatus = SyncStatusPending
		record.Files = nil
		if err := repository.Transaction(func(tx *repository.TxRunner) error {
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
			} else {
				if err := tx.Create(&record); err != nil {
					return fmt.Errorf("阶段二 DB 事务写入失败: %w", err)
				}
			}
			fileRecord.RecordID = record.ID
			if err := tx.Create(&fileRecord); err != nil {
				return fmt.Errorf("保存病历附件失败: %w", err)
			}
			if err := tx.Create(&outboxTask); err != nil {
				return fmt.Errorf("写入 Outbox 补偿任务失败: %w", err)
			}
			return nil
		}); err != nil {
			return nil, err
		}
		dbCommitted = true
	}

	// 阶段 3: 资产综合哈希上链存证 (Fabric)；失败时保留已落库记录、IPFS 块与 Outbox 任务
	txID, height, chainErr := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", recordNo, chainPayload)
	if chainErr != nil {
		if isChainAlreadyExistsOrTerminalErr(chainErr) {
			if chainData, exists := blockchain.DefaultService.QueryAsset(recordNo); exists && chainData != nil {
				recTxID, recHeight := recoverMedicalRecordTxMeta(recordNo)
				record.FabricTxID = recTxID
				record.BlockHeight = recHeight
				record.SyncStatus = SyncStatusCompleted
				record.SyncError = ""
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
					record.Files = []model.MedicalFile{fileRecord}
					uploadIP := p.ClientIP
					if uploadIP == "" {
						uploadIP = "SYSTEM_INTERNAL"
					}
					DefaultAuditService.Log(p.DoctorID, "UPLOAD", "RECORD", recordNo, doc.HospitalID, "SUCCESS", "LOW", uploadIP)
				} else {
					record.Files = []model.MedicalFile{fileRecord}
				}
				return &record, nil
			}
		}
		record.SyncStatus = SyncStatusRetrying
		record.SyncError = fmt.Sprintf("Fabric 上链背书失败: %v", chainErr)
		if repository.DB != nil {
			_ = repository.DB.Model(&model.MedicalRecord{}).
				Where("id = ? AND sync_status != ?", record.ID, SyncStatusCompleted).
				Updates(map[string]interface{}{
					"sync_status": SyncStatusRetrying,
					"sync_error":  record.SyncError,
				}).Error
			_ = repository.DB.Model(&model.ConsistencyTask{}).Where("id = ?", outboxTask.ID).Updates(map[string]interface{}{
				"last_error":    chainErr.Error(),
				"next_retry_at": nil,
				"updated_at":    time.Now(),
			}).Error
		}
		return nil, fmt.Errorf("阶段三 Fabric 上链失败(已写入 Outbox 置为 RETRYING 待补偿): %w", chainErr)
	}

	record.FabricTxID = txID
	record.BlockHeight = height
	record.SyncStatus = SyncStatusCompleted
	record.SyncError = ""

	if repository.DB != nil {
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
			log.Printf("[ConsistencyService] ⚠️ 链上存证成功但回写终态失败 record_no=%s tx=%s err=%v（保留 Outbox 待后台幂等收口）", recordNo, txID, uErr)
		}
		record.Files = []model.MedicalFile{fileRecord}

		uploadIP := p.ClientIP
		if uploadIP == "" {
			uploadIP = "SYSTEM_INTERNAL"
		}
		DefaultAuditService.Log(p.DoctorID, "UPLOAD", "RECORD", recordNo, doc.HospitalID, "SUCCESS", "LOW", uploadIP)
	} else {
		record.Files = []model.MedicalFile{fileRecord}
	}

	return &record, nil
}

// ReconcileRecord 对指定病历执行幂等补偿与一致性修复
func (s *ConsistencyService) ReconcileRecord(recordID uint64) (*model.MedicalRecord, error) {
	// 按 recordID 粒度互斥：同一病历的并发对账串行，不同病历互不阻塞
	unlock := s.lockKey(fmt.Sprintf("reconcile:%d", recordID))
	defer unlock()

	if repository.DB == nil {
		return nil, errors.New("数据库未就绪")
	}

	var rec model.MedicalRecord
	if err := repository.DB.Preload("Files").First(&rec, recordID).Error; err != nil {
		return nil, fmt.Errorf("病历不存在: %w", err)
	}

	fileHash := ""
	cid := ""
	if primary := SelectPrimaryMedicalFile(&rec); primary != nil {
		fileHash = primary.FileHash
		cid = primary.IPFSCID
	}
	// 若病历处于 PENDING 且尚未产出任何有效 IPFS CID（如 fabric+live 下 Kubo 写入失败），禁止提交空 CID 伪资产上链
	if rec.SyncStatus == SyncStatusPending && cid == "" && len(rec.Files) == 0 {
		return &rec, errors.New("病历尚未完成 IPFS 密文上传（CID 缺失），保持 PENDING 等待重传，禁止锚定空 CID")
	}
	v2Hash := ComputeRecordHashV2(&rec)
	v1Hash := ComputeRecordHashV1(&rec)
	clinicalHash := v2Hash

	chainData, exists := blockchain.DefaultService.QueryAsset(rec.RecordNo)

	// 情况 1: 链上完全缺失，重新提交资产存证
	if !exists || chainData == nil {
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
			// 若并发上链导致链码返回“已存在”，读回链上状态进入下方幂等核验收敛，绝不反复重放至死信
			if isChainAlreadyExistsOrTerminalErr(err) {
				chainData, exists = blockchain.DefaultService.QueryAsset(rec.RecordNo)
			}
			if !exists || chainData == nil {
				rec.RetryCount++
				rec.SyncStatus = SyncStatusNeedsReconciliation
				rec.SyncError = fmt.Sprintf("对账补偿上链重试失败: %v", err)
				repository.DB.Model(&rec).Updates(map[string]interface{}{
					"retry_count": rec.RetryCount,
					"sync_status": rec.SyncStatus,
					"sync_error":  rec.SyncError,
				})
				return &rec, fmt.Errorf("补偿上链失败: %w", err)
			}
		} else {
			rec.FabricTxID = txID
			rec.BlockHeight = height
			rec.SyncStatus = SyncStatusCompleted
			rec.SyncError = ""
			repository.DB.Model(&rec).Updates(map[string]interface{}{
				"fabric_tx_id": txID,
				"block_height": height,
				"sync_status":  SyncStatusCompleted,
				"sync_error":   "",
			})
			log.Printf("[ConsistencyService] ✅ 成功对账并补齐病历 %s 链上存证: TxID=%s, Height=%d", rec.RecordNo, txID, height)
			return &rec, nil
		}
	}

	// 情况 2: 链上存在，核查临床哈希一致性（兼容 v2 与存量 v1）
	currChainHash := chainStringField(chainData, "clinical_hash", "file_hash")

	if currChainHash != v2Hash && currChainHash != v1Hash {
		// 存在不一致，标记为 NEEDS_RECONCILIATION 并累计重试计数防止后台无限循环
		rec.RetryCount++
		rec.SyncStatus = SyncStatusNeedsReconciliation
		rec.SyncError = fmt.Sprintf("链上哈希(%s)与本地临床哈希(%s)不一致，疑似单方篡改", currChainHash, clinicalHash)
		repository.DB.Model(&rec).Updates(map[string]interface{}{
			"retry_count": rec.RetryCount,
			"sync_status": rec.SyncStatus,
			"sync_error":  rec.SyncError,
		})
		return &rec, fmt.Errorf("数据存在一致性冲突: %s", rec.SyncError)
	}

	// 状态一致：若 FabricTxID 缺失（如 CommitAsset 成功后进程崩溃），从本地交易存证表或链历史回填（条件更新防覆写真实 TxID）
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
			res := repository.DB.Model(&model.MedicalRecord{}).
				Where("id = ? AND (fabric_tx_id = '' OR fabric_tx_id IS NULL)", rec.ID).
				Updates(txUpdates)
			if res.Error == nil && res.RowsAffected > 0 {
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
		repository.DB.Model(&rec).Updates(map[string]interface{}{
			"sync_status": SyncStatusCompleted,
			"sync_error":  "",
		})
	}

	return &rec, nil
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
	if repository.DB != nil {
		var btx model.BlockchainTransaction
		types := businessTypesForRecovery(businessType)
		if err := repository.DB.Where("business_type IN ? AND business_id = ? AND tx_id <> ''", types, businessID).
			Order("id desc").First(&btx).Error; err == nil && btx.TxID != "" && !strings.HasPrefix(btx.TxID, "LOG-") {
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

// ReconcileAllPendingOrFailedExcluding 批量对账补偿任务，跳过本轮已由 Outbox 补偿队列调度或仍持有活跃补偿任务的病历，
// 彻底消除单 Tick 内重复重试与绕过指数退避的问题。
func (s *ConsistencyService) ReconcileAllPendingOrFailedExcluding(excludeRecordNos map[string]bool) (scanned int, reconciled int, err error) {
	if repository.DB == nil {
		return 0, 0, nil
	}

	// 查询所有已由 ConsistencyTask (Outbox) 接管的活跃病历编号，避免与 ProcessPendingConsistencyTasks 同 Tick 双重试
	activeTaskRecordNos := make(map[string]bool)
	for k, v := range excludeRecordNos {
		if v {
			activeTaskRecordNos[k] = true
		}
	}
	var activeBizIDs []string
	if tErr := repository.DB.Model(&model.ConsistencyTask{}).
		Where("business_type = ? AND status IN (?)", "MEDICAL_RECORD", []string{"PENDING_RETRY", "PROCESSING"}).
		Pluck("business_id", &activeBizIDs).Error; tErr == nil {
		for _, id := range activeBizIDs {
			activeTaskRecordNos[id] = true
		}
	}

	var records []model.MedicalRecord
	err = repository.DB.
		Where("sync_status IN (?)", []string{
			SyncStatusPending,
			SyncStatusIPFSSuccess,
			SyncStatusFabricSuccess,
			SyncStatusRetrying,
			SyncStatusNeedsReconciliation,
		}).
		Where("retry_count < ?", MaxReconcileRetries).
		Where("status NOT IN (?)", []string{"INITIAL_DIAGNOSIS", "WAITING_EXAM", "PROCESSING_EXAM", "EXAM_COMPLETED"}).
		Where("NOT (sync_status = ? AND NOT EXISTS (SELECT 1 FROM medical_files mf WHERE mf.record_id = medical_records.id AND mf.ipfs_cid <> ''))", SyncStatusPending).
		Order("id asc").
		Limit(ReconcileBatchLimit).
		Find(&records).Error
	if err != nil {
		return 0, 0, err
	}

	for _, r := range records {
		if activeTaskRecordNos[r.RecordNo] {
			continue
		}
		scanned++
		_, recErr := s.ReconcileRecord(r.ID)
		if recErr == nil {
			reconciled++
		}
	}
	return scanned, reconciled, nil
}
