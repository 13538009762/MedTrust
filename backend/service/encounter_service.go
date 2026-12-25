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
	"strings"
	"time"
)

// CreateEncounterInitialParams 医生第一阶段接诊参数
type CreateEncounterInitialParams struct {
	DoctorID         uint64   `json:"doctor_id"`
	PatientID        uint64   `json:"patient_id"`
	EncounterType    string   `json:"encounter_type"`
	DepartmentName   string   `json:"department_name"`
	OnsetTime        string   `json:"onset_time"`
	Duration         string   `json:"duration"`
	ChiefComplaint   string   `json:"chief_complaint"`
	PresentIllness   string   `json:"present_illness"`
	VitalSigns       string   `json:"vital_signs"`
	InitialDiagnosis string   `json:"initial_diagnosis"`
	DiagnosticBasis  string   `json:"diagnostic_basis"`
	NeedExam         bool     `json:"need_exam"`
	ExamItems        []string `json:"exam_items"`
	ExamReason       string   `json:"exam_reason"`
	DirectComplete   bool     `json:"direct_complete"`
	Diagnosis        string   `json:"diagnosis"`
	Etiology         string   `json:"etiology"`
	TreatmentPlan    string   `json:"treatment_plan"`
	SOAPContent      string   `json:"soap_content"`
	ClientIP         string   `json:"-"`
}

func resolveAuditIP(ip string) string {
	if strings.TrimSpace(ip) != "" {
		return strings.TrimSpace(ip)
	}
	return "SYSTEM_INTERNAL"
}

func ensureHospitalActiveForActor(actorHospitalID, orderHospitalID uint64) error {
	check := func(hid uint64) error {
		if hid == 0 {
			return nil
		}
		hosp, err := repository.DefaultHospitalRepository.FindByID(hid)
		if err != nil || hosp == nil || hosp.Status == 0 {
			return ErrEncounterDoctorDisabled
		}
		return nil
	}
	if err := check(actorHospitalID); err != nil {
		return err
	}
	if orderHospitalID > 0 && orderHospitalID != actorHospitalID {
		if err := check(orderHospitalID); err != nil {
			return err
		}
	}
	return nil
}

// CreateEncounterInitial 医生创建初诊记录并开具医技检查申请单
func (s *MedicalService) CreateEncounterInitial(p CreateEncounterInitialParams) (*model.MedicalRecord, []*model.MedicalExamOrder, error) {
	var doc model.User
	if d, err := repository.DefaultUserRepository.FindByID(p.DoctorID); err != nil || d == nil {
		return nil, nil, fmt.Errorf("医生不存在: %w", err)
	} else {
		doc = *d
	}
	if doc.Role != "doctor" || IsTechAccount(doc) || doc.Status == "DISABLED" {
		return nil, nil, ErrEncounterDoctorDisabled
	}
	if err := ensureHospitalActiveForActor(doc.HospitalID, 0); err != nil {
		return nil, nil, err
	}
	pat, pErr := repository.DefaultUserRepository.FindByID(p.PatientID)
	if pErr != nil || pat == nil || pat.Role != "patient" {
		return nil, nil, ErrPatientNotFound
	}
	if p.NeedExam && p.DirectComplete {
		return nil, nil, ErrEncounterContradictoryParams
	}

	// DOC-16: 清洗空白检查项，防止 need_exam=true 且全部为空白时卡死 WAITING_EXAM 且无任何检查单
	cleanExamItems := make([]string, 0, len(p.ExamItems))
	for _, item := range p.ExamItems {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			cleanExamItems = append(cleanExamItems, trimmed)
		}
	}
	if p.NeedExam && len(cleanExamItems) == 0 {
		return nil, nil, ErrEncounterEmptyExamItems
	}

	randBytes := make([]byte, 4)
	_, _ = rand.Read(randBytes)
	recordNo := fmt.Sprintf("ENC%s%s", time.Now().Format("20060102"), hex.EncodeToString(randBytes))

	status := "INITIAL_DIAGNOSIS"
	if p.NeedExam && len(cleanExamItems) > 0 {
		status = "WAITING_EXAM"
	}

	if p.EncounterType == "" {
		p.EncounterType = "OUTPATIENT"
	}
	if p.DepartmentName == "" {
		p.DepartmentName = "综合门诊"
	}

	examItemsStr := strings.Join(cleanExamItems, ", ")

	record := model.MedicalRecord{
		RecordNo:         recordNo,
		PatientID:        p.PatientID,
		DoctorID:         p.DoctorID,
		HospitalID:       doc.HospitalID,
		DepartmentID:     resolveRecordDepartmentID(doc, p.DepartmentName),
		DataType:         "EMR",
		EncounterType:    p.EncounterType,
		DepartmentName:   p.DepartmentName,
		Status:           status,
		OnsetTime:        p.OnsetTime,
		Duration:         p.Duration,
		ChiefComplaint:   p.ChiefComplaint,
		Symptoms:         p.ChiefComplaint,
		PresentIllness:   p.PresentIllness,
		VitalSigns:       p.VitalSigns,
		InitialDiagnosis: p.InitialDiagnosis,
		DiagnosticBasis:  p.DiagnosticBasis,
		Etiology:         p.DiagnosticBasis,
		NeedExam:         p.NeedExam,
		ExamItems:        examItemsStr,
		ExamReason:       p.ExamReason,
		CreatedAt:        time.Now().UTC().Truncate(time.Second),
	}

	var createdOrders []*model.MedicalExamOrder
	if err := repository.Transaction(func(tx *repository.TxRunner) error {
		if err := tx.Create(&record); err != nil {
			return fmt.Errorf("创建就诊记录失败: %w", err)
		}
		if p.NeedExam && len(cleanExamItems) > 0 {
			for i, trimmed := range cleanExamItems {
				ordRand := make([]byte, 6)
				if _, err := rand.Read(ordRand); err != nil {
					return fmt.Errorf("生成检查申请单号随机熵失败: %w", err)
				}
				orderNo := fmt.Sprintf("ORD%s%s%02d", time.Now().Format("20060102"), hex.EncodeToString(ordRand), i+1)

				order := &model.MedicalExamOrder{
					OrderNo:        orderNo,
					RecordID:       record.ID,
					PatientID:      p.PatientID,
					DoctorID:       p.DoctorID,
					HospitalID:     doc.HospitalID,
					DepartmentName: p.DepartmentName,
					ExamItem:       trimmed,
					ExamReason:     p.ExamReason,
					Status:         "PENDING",
					CreatedAt:      time.Now(),
					UpdatedAt:      time.Now(),
				}
				if err := tx.Create(order); err != nil {
					return fmt.Errorf("创建医技检查单(%s)失败: %w", trimmed, err)
				}
				createdOrders = append(createdOrders, order)
			}
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}

	// SUP-05: 补齐初诊建档成功审计日志
	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        p.DoctorID,
		OperationType: "CREATE_ENCOUNTER",
		TargetType:    "RECORD",
		TargetID:      record.RecordNo,
		HospitalID:    doc.HospitalID,
		Result:        "SUCCESS",
		RiskLevel:     "LOW",
		Source:        "WEB",
		IPAddress:     resolveAuditIP(p.ClientIP),
		Reason:        fmt.Sprintf("创建初诊记录(%s)，联动开具 %d 张检查单", record.Status, len(createdOrders)),
	})

	// 若医生选择无需检查直接确诊归档 (DirectComplete)
	if p.DirectComplete || (!p.NeedExam && p.Diagnosis != "" && p.TreatmentPlan != "") {
		finalRec, err := s.CompleteEncounterFinal(CompleteEncounterFinalParams{
			RecordID:      record.ID,
			DoctorID:      p.DoctorID,
			Diagnosis:     p.Diagnosis,
			Etiology:      p.Etiology,
			TreatmentPlan: p.TreatmentPlan,
			SOAPContent:   p.SOAPContent,
			ClientIP:      p.ClientIP,
		})
		if err != nil {
			return &record, nil, fmt.Errorf("初诊记录(%s)已建档但终诊存证失败，请在待诊列表继续归档: %w", record.RecordNo, err)
		}
		return finalRec, nil, nil
	}

	return &record, createdOrders, nil
}

// ListExamOrders 医技检查中心查询检查单列表
func (s *MedicalService) ListExamOrders(status string, hospitalID uint64, patientID uint64) ([]model.MedicalExamOrder, error) {
	list, err := repository.DefaultExamOrderRepository.ListExamOrdersByFilter(status, hospitalID, patientID)
	if err != nil {
		return nil, err
	}

	// WP-13: 先单遍收集外键 ID，再批量 WHERE id IN 查询，内存组装展示字段 (消除 N+1)
	if len(list) > 0 {
		userIDSet := make([]uint64, 0, len(list)*2)
		hospIDSet := make([]uint64, 0, len(list)*2)
		recordIDSet := make([]uint64, 0, len(list))
		cidSet := make([]string, 0, len(list))
		for i := range list {
			userIDSet = append(userIDSet, list[i].PatientID, list[i].DoctorID)
			hospIDSet = append(hospIDSet, list[i].HospitalID)
			if list[i].RecordID > 0 {
				recordIDSet = append(recordIDSet, list[i].RecordID)
			}
			if list[i].IPFSCID != "" {
				cidSet = append(cidSet, list[i].IPFSCID)
			}
			if list[i].TechnicianID > 0 {
				userIDSet = append(userIDSet, list[i].TechnicianID)
			}
		}

		userMap := loadUsersBatchService(userIDSet)
		hospMap := loadHospitalsBatchService(hospIDSet)
		recMap := loadRecordsBatchService(recordIDSet)
		cidFileMap := make(map[string]uint64)
		if len(cidSet) > 0 {
			cidFileMap, _ = repository.DefaultExamOrderRepository.FindFileIDsByCIDs(cidSet)
		}

		for i := range list {
			if pat, ok := userMap[list[i].PatientID]; ok {
				list[i].PatientName = pat.RealName
				// WP-08: 列表端点统一脱敏患者身份证/手机号，降低批量拖库风险
				list[i].PatientIDCard = maskIDCardService(pat.IDCard)
				list[i].PatientPhone = maskPhoneService(pat.Phone)
			}
			if doc, ok := userMap[list[i].DoctorID]; ok {
				list[i].DoctorName = doc.RealName
			}
			if hosp, ok := hospMap[list[i].HospitalID]; ok {
				list[i].HospitalName = hosp.Name
			}
			if rec, ok := recMap[list[i].RecordID]; ok {
				list[i].RecordNo = rec.RecordNo
				list[i].PatientChiefComplaint = rec.ChiefComplaint
				if list[i].PatientChiefComplaint == "" {
					list[i].PatientChiefComplaint = rec.Symptoms
				}
				list[i].PatientInitialDiagnosis = rec.InitialDiagnosis
				list[i].PatientDiagnosticBasis = rec.DiagnosticBasis
				list[i].PatientVitalSigns = rec.VitalSigns
				list[i].EncounterType = rec.EncounterType
			}
			if list[i].IPFSCID != "" {
				if fid, ok := cidFileMap[list[i].IPFSCID]; ok {
					list[i].FileID = fid
				}
			}
			if list[i].TechnicianID > 0 {
				if tech, ok := userMap[list[i].TechnicianID]; ok && tech.HospitalID > 0 {
					if thosp, ok := hospMap[tech.HospitalID]; ok {
						list[i].TechnicianHospitalName = thosp.Name
					}
				}
			}
		}
	}

	return list, nil
}

// ProcessExamOrder 医技科室将检查单置为处理中
func (s *MedicalService) ProcessExamOrder(orderID uint64, technicianID uint64, technicianName string, clientIP ...string) error {
	ip := "SYSTEM_INTERNAL"
	if len(clientIP) > 0 && strings.TrimSpace(clientIP[0]) != "" {
		ip = strings.TrimSpace(clientIP[0])
	}
	var order model.MedicalExamOrder
	if o, err := repository.DefaultMedicalRepository.FindExamOrderByID(orderID); err != nil || o == nil {
		return fmt.Errorf("检查单不存在: %w", err)
	} else {
		order = *o
	}
	actor, aErr := repository.DefaultUserRepository.FindByID(technicianID)
	if aErr != nil || actor == nil || (actor.Role != "doctor" && actor.Role != "technician") || actor.Status == "DISABLED" || actor.HospitalID == 0 || actor.HospitalID != order.HospitalID {
		return ErrEncounterDoctorDisabled
	}
	if err := ensureHospitalActiveForActor(actor.HospitalID, order.HospitalID); err != nil {
		return err
	}
	if rn := strings.TrimSpace(actor.RealName); rn != "" {
		technicianName = rn
	}
	if order.Status == "COMPLETED" {
		return fmt.Errorf("%w: 检查单已完成，禁止重复接单或变更状态", ErrExamOrderAlreadyClaimed)
	}
	if order.Status != "PENDING" {
		return ErrExamOrderAlreadyClaimed
	}
	if recPtr, err := repository.DefaultMedicalRepository.FindRecordByID(order.RecordID); err == nil && recPtr != nil && recPtr.FabricTxID != "" {
		return fmt.Errorf("关联病历已存证上链，禁止再次变更检查单状态")
	}

	txErr := repository.Transaction(func(tx *repository.TxRunner) error {
		rows, err := tx.Model(&model.MedicalExamOrder{}).
			Where("id = ? AND status = ?", orderID, "PENDING").
			UpdatesRows(map[string]interface{}{
				"status":          "PROCESSING",
				"technician_id":   technicianID,
				"technician_name": technicianName,
				"updated_at":      time.Now(),
			})
		if err != nil {
			return fmt.Errorf("更新检查单状态失败: %w", err)
		}
		if rows == 0 {
			return ErrExamOrderAlreadyClaimed
		}
		// 同步就诊记录状态为 检查进行中
		return tx.Model(&model.MedicalRecord{}).
			Where("id = ? AND status = ?", order.RecordID, "WAITING_EXAM").
			Update("status", "PROCESSING_EXAM")
	})
	if txErr != nil {
		return txErr
	}
	// SUP-05: 补齐医技接单成功审计日志
	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        technicianID,
		OperationType: "PROCESS_EXAM_ORDER",
		TargetType:    "EXAM_ORDER",
		TargetID:      order.OrderNo,
		HospitalID:    order.HospitalID,
		Result:        "SUCCESS",
		RiskLevel:     "LOW",
		Source:        "WEB",
		IPAddress:     ip,
		Reason:        fmt.Sprintf("医技接单开始检查(%s)", order.ExamItem),
	})
	return nil
}

// CompleteExamOrderParams 医技科室提交检查结果
type CompleteExamOrderParams struct {
	OrderID        uint64
	TechnicianID   uint64
	TechnicianName string
	ExamResult     string
	ExamConclusion string
	FileName       string
	FileType       string
	FileData       []byte
	FileTitle      string
	ClientIP       string
}

// CompleteExamOrder 医技人员提交报告，回传至就诊记录
func (s *MedicalService) CompleteExamOrder(p CompleteExamOrderParams) (*model.MedicalExamOrder, error) {
	var order model.MedicalExamOrder
	if o, err := repository.DefaultMedicalRepository.FindExamOrderByID(p.OrderID); err != nil || o == nil {
		return nil, fmt.Errorf("检查单不存在: %w", err)
	} else {
		order = *o
	}
	actor, aErr := repository.DefaultUserRepository.FindByID(p.TechnicianID)
	if aErr != nil || actor == nil || (actor.Role != "doctor" && actor.Role != "technician") || actor.Status == "DISABLED" || actor.HospitalID == 0 || actor.HospitalID != order.HospitalID {
		return nil, ErrEncounterDoctorDisabled
	}
	if err := ensureHospitalActiveForActor(actor.HospitalID, order.HospitalID); err != nil {
		return nil, err
	}
	if rn := strings.TrimSpace(actor.RealName); rn != "" {
		p.TechnicianName = rn
	}
	if order.Status == "COMPLETED" {
		return nil, fmt.Errorf("检查单已完成，禁止重复提交或覆盖")
	}
	if order.Status == "PROCESSING" && order.TechnicianID > 0 && order.TechnicianID != p.TechnicianID {
		return nil, ErrExamOrderClaimedByOther
	}

	var rec model.MedicalRecord
	var recFound bool
	if rPtr, err := repository.DefaultMedicalRepository.FindRecordByID(order.RecordID); err == nil && rPtr != nil {
		rec = *rPtr
		recFound = true
		if rec.Status == "COMPLETED" || rec.FabricTxID != "" {
			return nil, fmt.Errorf("%w: 关联病历已完成终审归档或已存证上链，禁止覆写检查结论", ErrEncounterAlreadyCompleted)
		}
	}

	now := time.Now()
	order.Status = "COMPLETED"
	order.TechnicianID = p.TechnicianID
	order.TechnicianName = p.TechnicianName
	order.ExamResult = p.ExamResult
	order.ExamConclusion = p.ExamConclusion
	order.ExecutedAt = &now
	order.UpdatedAt = now
	// WP-10 / DOC-05: 加密与 IPFS 密文落盘在锁外执行；病历行锁、检查单 CAS、汇总与状态推进全部在事务行锁内原子完成
	var pendingFiles []*model.MedicalFile
	var uploadedCID string

	// 若上传了影像/报告附件
	if len(p.FileData) > 0 {
		if order.RecordID > 0 && (!recFound || strings.TrimSpace(rec.RecordNo) == "") {
			return nil, fmt.Errorf("无法解析关联病历编号，拒绝使用检查单号作为错误 AAD 加密附件")
		}
		targetRecordNo := strings.TrimSpace(rec.RecordNo)
		if targetRecordNo == "" {
			targetRecordNo = order.OrderNo
		}
		// WP-09: 统一 AES-256-GCM 信封加密 (随机 DEK + MasterKey 封装 + AAD 绑定)，EncryptedDEK/IVNonce 持久化至 medical_files
		masterKey := config.AppConfig.GetAESMasterKey()
		cipherData, encDEK, ivNonce, fileHash, err := crypto.EncryptMedicalFile(p.FileData, order.PatientID, targetRecordNo, masterKey)
		if err != nil {
			return nil, fmt.Errorf("检查报告附件 AES-256-GCM 加密失败: %w", err)
		}
		cid, err := s.GetIPFSService().PutData(cipherData)
		if err != nil {
			return nil, fmt.Errorf("检查报告附件存储至 IPFS 失败: %w", err)
		}
		uploadedCID = cid

		finalFileName := p.FileName
		if p.FileTitle != "" {
			cleanTitle := strings.TrimSpace(p.FileTitle)
			ext := strings.ToLower(p.FileType)
			if ext != "" && !strings.HasSuffix(strings.ToLower(cleanTitle), "."+ext) {
				finalFileName = fmt.Sprintf("%s.%s", cleanTitle, ext)
			} else {
				finalFileName = cleanTitle
			}
		} else if order.ExamItem != "" && !strings.Contains(finalFileName, order.ExamItem) {
			ext := strings.ToLower(p.FileType)
			finalFileName = fmt.Sprintf("【%s】%s", order.ExamItem, p.FileName)
			if ext != "" && !strings.HasSuffix(strings.ToLower(finalFileName), "."+ext) {
				finalFileName = fmt.Sprintf("%s.%s", finalFileName, ext)
			}
		}

		order.IPFSCID = cid
		order.FileHash = fileHash
		order.ReportFileName = finalFileName
		order.ReportFileType = p.FileType

		// 插入 MedicalFile 记录并绑定到当前 RecordID，确保全院/跨院调阅病历时能够穿透查看附件 (零本地明文落地)
		medFile := model.MedicalFile{
			RecordID:     order.RecordID,
			FileName:     finalFileName,
			FileType:     p.FileType,
			FileSize:     uint64(len(p.FileData)),
			IPFSCID:      cid,
			FileHash:     fileHash,
			EncryptedDEK: encDEK,
			IVNonce:      ivNonce,
			CreatedAt:    now,
		}
		// WP-10: 附件落库延迟到与检查单/就诊记录同一事务中原子提交
		pendingFiles = append(pendingFiles, &medFile)
	}

	dbCommitted := false
	defer func() {
		if !dbCommitted && uploadedCID != "" {
			_ = s.GetIPFSService().Delete(uploadedCID)
		}
	}()

	// WP-10 / DOC-05: 统一先锁父级 medical_records 行 (FOR UPDATE)，消除多检查单并发丢更新/状态卡死，并与终诊保持一致加锁序防死锁
	if err := repository.Transaction(func(tx *repository.TxRunner) error {
		var lockedRec model.MedicalRecord
		lockedFound := false
		if order.RecordID > 0 {
			if err := tx.FirstForUpdate(&lockedRec, order.RecordID); err != nil {
				if !repository.IsRecordNotFound(err) {
					return fmt.Errorf("锁定关联就诊记录失败: %w", err)
				}
			} else {
				lockedFound = true
				if lockedRec.Status == "COMPLETED" || lockedRec.FabricTxID != "" {
					return fmt.Errorf("%w: 关联病历已完成终审归档或已存证上链，禁止覆写检查结论", ErrEncounterAlreadyCompleted)
				}
			}
		}

		for _, f := range pendingFiles {
			if err := tx.Create(f); err != nil {
				return fmt.Errorf("归档检验附件失败: %w", err)
			}
			if order.FileID == 0 {
				order.FileID = f.ID
			}
		}
		orderUpdates := map[string]interface{}{
			"status":           order.Status,
			"technician_id":    order.TechnicianID,
			"technician_name":  order.TechnicianName,
			"exam_result":      order.ExamResult,
			"exam_conclusion":  order.ExamConclusion,
			"executed_at":      order.ExecutedAt,
			"updated_at":       order.UpdatedAt,
			"report_file_name": order.ReportFileName,
			"report_file_type": order.ReportFileType,
			"ipfs_cid":         order.IPFSCID,
			"file_hash":        order.FileHash,
		}
		rows, err := tx.Model(&model.MedicalExamOrder{}).
			Where("id = ? AND status != ? AND (technician_id = 0 OR technician_id = ?)", order.ID, "COMPLETED", p.TechnicianID).
			UpdatesRows(orderUpdates)
		if err != nil {
			return fmt.Errorf("更新检查单失败: %w", err)
		}
		if rows == 0 {
			if curOrd, curErr := repository.DefaultMedicalRepository.FindExamOrderByID(order.ID); curErr == nil && curOrd != nil {
				if curOrd.Status == "PROCESSING" && curOrd.TechnicianID != 0 && curOrd.TechnicianID != p.TechnicianID {
					return ErrExamOrderClaimedByOther
				}
			}
			return fmt.Errorf("检查单已完成或状态已变更，禁止重复提交或覆盖")
		}

		if !lockedFound {
			return nil
		}

		// 在父记录排他锁保护下权威重查所有检查单，保证多检查单并发回传不丢失结果、不卡死 PROCESSING_EXAM
		var allOrders []model.MedicalExamOrder
		if err := tx.WhereFind(&allOrders, "record_id = ?", order.RecordID); err != nil {
			return fmt.Errorf("锁内重查关联检查单失败: %w", err)
		}

		techHospNameMap := make(map[uint64]string)
		techRealNameMap := make(map[uint64]string)
		techIDSet := make([]uint64, 0, len(allOrders)+1)
		techSeen := make(map[uint64]bool)
		if p.TechnicianID > 0 {
			techSeen[p.TechnicianID] = true
			techIDSet = append(techIDSet, p.TechnicianID)
		}
		for _, o := range allOrders {
			if o.TechnicianID > 0 && !techSeen[o.TechnicianID] {
				techSeen[o.TechnicianID] = true
				techIDSet = append(techIDSet, o.TechnicianID)
			}
		}
		if len(techIDSet) > 0 {
			if techUsers, uErr := repository.DefaultUserRepository.FindByIDs(techIDSet); uErr == nil {
				hospIDSet := make([]uint64, 0, len(techUsers))
				hospSeen := make(map[uint64]bool)
				userHospID := make(map[uint64]uint64, len(techUsers))
				for _, u := range techUsers {
					if rn := strings.TrimSpace(u.RealName); rn != "" {
						techRealNameMap[u.ID] = rn
					}
					if u.HospitalID > 0 {
						userHospID[u.ID] = u.HospitalID
						if !hospSeen[u.HospitalID] {
							hospSeen[u.HospitalID] = true
							hospIDSet = append(hospIDSet, u.HospitalID)
						}
					}
				}
				if len(hospIDSet) > 0 {
					if hosps, hErr := repository.DefaultUserRepository.FindHospitalsByIDs(hospIDSet); hErr == nil {
						hospNameByID := make(map[uint64]string, len(hosps))
						for _, h := range hosps {
							hospNameByID[h.ID] = h.Name
						}
						for uid, hid := range userHospID {
							techHospNameMap[uid] = hospNameByID[hid]
						}
					}
				}
			}
		}

		allCompleted := len(allOrders) > 0
		var sb strings.Builder
		for _, o := range allOrders {
			if o.Status != "COMPLETED" {
				allCompleted = false
			} else {
				techHosp := techHospNameMap[o.TechnicianID]
				cleanTechName := strings.TrimSpace(o.TechnicianName)
				if cleanTechName == "" {
					if rn := techRealNameMap[o.TechnicianID]; rn != "" {
						cleanTechName = rn
					} else {
						cleanTechName = "执业医技人员"
					}
				}
				if techHosp != "" && !strings.Contains(cleanTechName, techHosp) && !strings.Contains(cleanTechName, "（") && !strings.Contains(cleanTechName, "(") {
					cleanTechName = fmt.Sprintf("%s（%s·医技科）", cleanTechName, techHosp)
				}
				execTimeStr := now.Format("2006-01-02 15:04")
				if o.ExecutedAt != nil {
					execTimeStr = o.ExecutedAt.Format("2006-01-02 15:04")
				}
				sb.WriteString(fmt.Sprintf("【%s】%s\n结论: %s (出具人: %s, 时间: %s)\n",
					o.ExamItem, o.ExamResult, o.ExamConclusion, cleanTechName, execTimeStr))
			}
		}

		cleanDoc := strings.TrimSpace(p.TechnicianName)
		if cleanDoc == "" {
			if rn := techRealNameMap[p.TechnicianID]; rn != "" {
				cleanDoc = rn
			} else if rn := strings.TrimSpace(actor.RealName); rn != "" {
				cleanDoc = rn
			} else {
				cleanDoc = "执业医技人员"
			}
		}
		if hospName := techHospNameMap[p.TechnicianID]; hospName != "" && !strings.Contains(cleanDoc, hospName) && !strings.Contains(cleanDoc, "（") && !strings.Contains(cleanDoc, "(") {
			cleanDoc = fmt.Sprintf("%s（%s·医技科）", cleanDoc, hospName)
		}

		nextStatus := "PROCESSING_EXAM"
		if allCompleted {
			nextStatus = "EXAM_COMPLETED"
		}

		recRows, recErr := tx.Model(&model.MedicalRecord{}).
			Where("id = ? AND status != ? AND (fabric_tx_id = '' OR fabric_tx_id IS NULL)", lockedRec.ID, "COMPLETED").
			UpdatesRows(map[string]interface{}{
				"exam_result": strings.TrimSpace(sb.String()),
				"exam_doctor": cleanDoc,
				"exam_time":   now.Format("2006-01-02 15:04:05"),
				"status":      nextStatus,
			})
		if recErr != nil {
			return fmt.Errorf("更新关联就诊记录检查结论失败: %w", recErr)
		}
		if recRows == 0 {
			return fmt.Errorf("%w: 关联病历状态已变更，禁止覆写检查结论", ErrEncounterAlreadyCompleted)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	dbCommitted = true

	// SUP-05: 补齐检查报告回传成功审计日志
	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        p.TechnicianID,
		OperationType: "COMPLETE_EXAM_ORDER",
		TargetType:    "EXAM_ORDER",
		TargetID:      order.OrderNo,
		HospitalID:    order.HospitalID,
		Result:        "SUCCESS",
		RiskLevel:     "LOW",
		Source:        "WEB",
		IPAddress:     resolveAuditIP(p.ClientIP),
		Reason:        fmt.Sprintf("提交检查报告并回传母病历(%s)", order.ExamItem),
	})

	return &order, nil
}

// CompleteEncounterFinalParams 医生完成最终诊断归档参数
type CompleteEncounterFinalParams struct {
	RecordID      uint64 `json:"record_id"`
	DoctorID      uint64 `json:"doctor_id"`
	Diagnosis     string `json:"diagnosis"`
	Etiology      string `json:"etiology"`
	TreatmentPlan string `json:"treatment_plan"`
	SOAPContent   string `json:"soap_content"`
	ClientIP      string `json:"-"`
}

// CompleteEncounterFinal 医生确认最终确诊并执行可信存证上链
func (s *MedicalService) CompleteEncounterFinal(p CompleteEncounterFinalParams) (*model.MedicalRecord, error) {
	var rec model.MedicalRecord
	if rPtr, err := repository.DefaultMedicalRepository.FindRecordByID(p.RecordID); err != nil || rPtr == nil {
		return nil, fmt.Errorf("%w: %v", ErrRecordNotFound, err)
	} else {
		rec = *rPtr
	}

	var doc model.User
	if dPtr, err := repository.DefaultUserRepository.FindByID(p.DoctorID); err != nil || dPtr == nil {
		return nil, fmt.Errorf("医生信息不存在: %w", err)
	} else {
		doc = *dPtr
	}

	if doc.Role != "doctor" || IsTechAccount(doc) || doc.Status == "DISABLED" || (doc.Status == "RESTRICTED" && rec.HospitalID != doc.HospitalID) {
		return nil, ErrEncounterDoctorDisabled
	}
	if err := ensureHospitalActiveForActor(doc.HospitalID, rec.HospitalID); err != nil {
		return nil, err
	}
	if rec.DoctorID != p.DoctorID {
		DefaultAuditService.LogDetailed(AuditEntry{
			UserID:        p.DoctorID,
			OperationType: "COMPLETE_ENCOUNTER_IDOR",
			TargetType:    "RECORD",
			TargetID:      rec.RecordNo,
			HospitalID:    doc.HospitalID,
			Result:        "INTERCEPTED",
			RiskLevel:     "HIGH",
			RiskScore:     90,
			Source:        "API",
			IPAddress:     resolveAuditIP(p.ClientIP),
			Reason:        fmt.Sprintf("医生(ID=%d)尝试越权覆盖经治医生(ID=%d)开立的就诊记录", p.DoctorID, rec.DoctorID),
		})
		return nil, ErrEncounterForbidden
	}

	// DOC-04: 锁外快速预检——终态（含 Outbox 待补偿 COMPLETED）或已锚定上链均严禁重复提交，存在未完成检查单时严禁提前终诊
	if rec.Status == "COMPLETED" || rec.FabricTxID != "" {
		return nil, ErrEncounterAlreadyCompleted
	}
	if preOrders, ordErr := repository.DefaultExamOrderRepository.FindExamOrdersByRecordID(rec.ID); ordErr != nil {
		return nil, fmt.Errorf("核验关联检查申请单状态失败: %w", ordErr)
	} else {
		for _, ord := range preOrders {
			if ord.Status != "COMPLETED" {
				return nil, ErrEncounterPendingExams
			}
		}
	}

	// DOC-16: 忠实保留医生填写的病因分析，严禁根据诊断子串硬编码伪造临床病理结论
	rec.Diagnosis = p.Diagnosis
	if strings.TrimSpace(p.Etiology) != "" {
		rec.Etiology = strings.TrimSpace(p.Etiology)
	}
	rec.TreatmentPlan = p.TreatmentPlan
	rec.Status = "COMPLETED"

	if rec.ChiefComplaint == "" {
		rec.ChiefComplaint = rec.Symptoms
	}
	if rec.Symptoms == "" {
		rec.Symptoms = rec.ChiefComplaint
	}

	// 保证就诊类型与科室逻辑一致
	if strings.Contains(rec.DepartmentName, "急诊") || strings.Contains(rec.DepartmentName, "急救") {
		if rec.EncounterType == "" || rec.EncounterType == "OUTPATIENT" {
			rec.EncounterType = "EMERGENCY"
		}
	} else if rec.EncounterType == "" {
		rec.EncounterType = "OUTPATIENT"
	}

	// 补充就诊人与机构基础信息
	if rec.PatientName == "" {
		if pat, err := repository.DefaultUserRepository.FindByID(rec.PatientID); err == nil && pat != nil {
			rec.PatientName = pat.RealName
			rec.PatientIDCard = pat.IDCard
			rec.PatientPhone = pat.Phone
		}
	}
	if rec.HospitalName == "" {
		hospID := rec.HospitalID
		if hospID == 0 {
			hospID = doc.HospitalID
		}
		if hosp, err := repository.DefaultHospitalRepository.FindByID(hospID); err == nil && hosp != nil {
			rec.HospitalName = hosp.Name
		}
	}

	// 1. 生成规范 PDF 归档文件并计算原始文件 SHA-256 指纹与结构化临床综合哈希
	pdfTime := rec.CreatedAt.UTC().Truncate(time.Second)
	if pdfTime.IsZero() {
		pdfTime = time.Now().UTC().Truncate(time.Second)
	}
	pdfBytes, pdfErr := pdf.GenerateAttestationPDF(pdf.AttestationData{
		RecordNo:         rec.RecordNo,
		HospitalName:     rec.HospitalName,
		EncounterType:    rec.EncounterType,
		DepartmentName:   rec.DepartmentName,
		PatientName:      rec.PatientName,
		PatientIDCard:    rec.PatientIDCard,
		PatientPhone:     rec.PatientPhone,
		DoctorName:       doc.RealName,
		CreatedAt:        pdfTime,
		IssuedAt:         pdfTime,
		ChiefComplaint:   rec.ChiefComplaint,
		PresentIllness:   rec.PresentIllness,
		OnsetTime:        rec.OnsetTime,
		Duration:         rec.Duration,
		VitalSigns:       rec.VitalSigns,
		ExamResult:       rec.ExamResult,
		InitialDiagnosis: rec.InitialDiagnosis,
		DiagnosticBasis:  rec.DiagnosticBasis,
		Diagnosis:        rec.Diagnosis,
		Etiology:         rec.Etiology,
		TreatmentPlan:    rec.TreatmentPlan,
		SOAPContent:      strings.TrimSpace(p.SOAPContent),
	})
	if pdfErr != nil {
		return nil, fmt.Errorf("生成临床就诊规范归档 PDF 凭据失败: %w", pdfErr)
	}
	if len(pdfBytes) == 0 {
		return nil, errors.New("生成临床就诊规范归档 PDF 凭据失败: PDF 内容为空")
	}
	fileBytes := pdfBytes

	// 2. AES-256-GCM 信封加密（绑定 AAD patient:ID|record:NO）并持久化至 IPFS 密文存储区
	masterKey := config.AppConfig.GetAESMasterKey()
	cipherData, encDEK, ivNonce, fileHash, err := crypto.EncryptMedicalFile(fileBytes, rec.PatientID, rec.RecordNo, masterKey)
	if err != nil {
		return nil, fmt.Errorf("AES-256-GCM 加密失败: %w", err)
	}

	ipfsSvc := s.GetIPFSService()
	cid, err := ipfsSvc.Add(cipherData)
	if err != nil {
		if errors.Is(err, ipfs.ErrIPFSNodeUnavailable) && repository.DB != nil {
			_ = repository.DB.Model(&model.MedicalRecord{}).Where("id = ?", rec.ID).Updates(map[string]interface{}{
				"sync_status": SyncStatusPending,
				"sync_error":  fmt.Sprintf("IPFS 节点不可达，保持 PENDING 待补偿: %v", err),
			}).Error
		}
		return nil, fmt.Errorf("IPFS 密文存储失败: %w", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	fileRecord := model.MedicalFile{
		RecordID:     rec.ID,
		FileName:     fmt.Sprintf("临床就诊规范归档凭据_%s.pdf", rec.RecordNo),
		FileType:     "pdf",
		FileSize:     uint64(len(fileBytes)),
		IPFSCID:      cid,
		EncryptedDEK: encDEK,
		IVNonce:      ivNonce,
		FileHash:     fileHash,
		CreatedAt:    now,
	}

	// 3. Transactional Outbox + DOC-04/DOC-05 排他行锁与 CAS 防重：
	// 在 MySQL 事务内先以 FOR UPDATE 锁定病历行，再次权威核验终态与未完检查单并基于最新附件集计算临床综合哈希，
	// 仅本地事务回滚时清理本请求新上传的孤儿 IPFS 块；一旦 DB 事务提交或上链后，严禁删除已持久化 IPFS 块！
	dbCommitted := false
	defer func() {
		if !dbCommitted {
			_ = ipfsSvc.Delete(cid)
		}
	}()

	patientName := rec.PatientName
	patientIDCard := rec.PatientIDCard
	patientPhone := rec.PatientPhone
	hospitalName := rec.HospitalName
	finalDiagnosis := rec.Diagnosis
	finalEtiology := rec.Etiology
	finalTreatmentPlan := rec.TreatmentPlan
	finalChiefComplaint := rec.ChiefComplaint
	finalSymptoms := rec.Symptoms
	finalEncounterType := rec.EncounterType

	var allFiles []model.MedicalFile
	var chainPayload map[string]interface{}
	var outboxTask model.ConsistencyTask

	if err := repository.Transaction(func(tx *repository.TxRunner) error {
		var lockedRec model.MedicalRecord
		if err := tx.FirstForUpdate(&lockedRec, p.RecordID); err != nil {
			if repository.IsRecordNotFound(err) {
				return ErrRecordNotFound
			}
			return err
		}
		if lockedRec.DoctorID != p.DoctorID {
			return ErrEncounterForbidden
		}
		if lockedRec.Status == "COMPLETED" || lockedRec.FabricTxID != "" {
			return ErrEncounterAlreadyCompleted
		}

		var unfinishedOrders []model.MedicalExamOrder
		if err := tx.WhereFind(&unfinishedOrders, "record_id = ? AND status != ?", lockedRec.ID, "COMPLETED"); err != nil {
			return fmt.Errorf("锁内核验未完成检查单失败: %w", err)
		}
		if len(unfinishedOrders) > 0 {
			return ErrEncounterPendingExams
		}

		var existingFiles []model.MedicalFile
		if err := tx.WhereFind(&existingFiles, "record_id = ?", lockedRec.ID); err != nil {
			return fmt.Errorf("锁内加载既有附件清单失败: %w", err)
		}

		lockedRec.Diagnosis = finalDiagnosis
		lockedRec.Etiology = finalEtiology
		lockedRec.TreatmentPlan = finalTreatmentPlan
		lockedRec.ChiefComplaint = finalChiefComplaint
		lockedRec.Symptoms = finalSymptoms
		lockedRec.EncounterType = finalEncounterType
		lockedRec.Status = "COMPLETED"
		lockedRec.SyncStatus = SyncStatusPending
		lockedRec.SyncError = ""

		// 将锁内既有医技检查附件与最终归档 PDF 统一纳入 v2 综合哈希锚定
		allFiles = make([]model.MedicalFile, 0, len(existingFiles)+1)
		allFiles = append(allFiles, existingFiles...)
		allFiles = append(allFiles, fileRecord)
		clinicalHash := ComputeRecordHashV2WithFiles(&lockedRec, fileHash, allFiles)

		chainPayload = map[string]interface{}{
			"record_no":      lockedRec.RecordNo,
			"patient_id":     lockedRec.PatientID,
			"doctor_id":      p.DoctorID,
			"hospital_id":    lockedRec.HospitalID,
			"cid":            cid,
			"file_hash":      fileHash,
			"clinical_hash":  clinicalHash,
			"data_type":      lockedRec.DataType,
			"encounter_type": lockedRec.EncounterType,
			"create_time":    now.Format(time.RFC3339),
		}
		payloadJSON, marshalErr := json.Marshal(chainPayload)
		if marshalErr != nil {
			return fmt.Errorf("序列化链上存证载荷失败: %w", marshalErr)
		}
		initialNextRetry := time.Now().Add(90 * time.Second)
		outboxTask = model.ConsistencyTask{
			BusinessType: "MEDICAL_RECORD",
			BusinessID:   lockedRec.RecordNo,
			PayloadJSON:  string(payloadJSON),
			Status:       "PENDING_RETRY",
			RetryCount:   0,
			LastError:    "awaiting initial blockchain commit",
			NextRetryAt:  &initialNextRetry,
			CreatedAt:    now,
			UpdatedAt:    now,
		}

		rows, uErr := tx.Model(&model.MedicalRecord{}).
			Where("id = ? AND status != ? AND (fabric_tx_id = '' OR fabric_tx_id IS NULL)", lockedRec.ID, "COMPLETED").
			UpdatesRows(map[string]interface{}{
				"diagnosis":       lockedRec.Diagnosis,
				"etiology":        lockedRec.Etiology,
				"treatment_plan":  lockedRec.TreatmentPlan,
				"chief_complaint": lockedRec.ChiefComplaint,
				"symptoms":        lockedRec.Symptoms,
				"encounter_type":  lockedRec.EncounterType,
				"status":          "COMPLETED",
				"sync_status":     SyncStatusPending,
				"sync_error":      "",
			})
		if uErr != nil {
			return uErr
		}
		if rows == 0 {
			return ErrEncounterAlreadyCompleted
		}
		if err := tx.Create(&fileRecord); err != nil {
			return err
		}
		if err := tx.Create(&outboxTask); err != nil {
			return err
		}

		lockedRec.PatientName = patientName
		lockedRec.PatientIDCard = patientIDCard
		lockedRec.PatientPhone = patientPhone
		lockedRec.HospitalName = hospitalName
		rec = lockedRec
		return nil
	}); err != nil {
		if errors.Is(err, ErrEncounterAlreadyCompleted) || errors.Is(err, ErrEncounterPendingExams) || errors.Is(err, ErrEncounterForbidden) || errors.Is(err, ErrRecordNotFound) {
			return nil, err
		}
		return nil, fmt.Errorf("保存就诊最终记录失败: %w", err)
	}
	dbCommitted = true

	// 4. 提交联盟链存证（失败时严禁删除 IPFS 块，由 Outbox 后台幂等收敛）
	var (
		txID     string
		height   uint64
		chainErr error
	)
	if blockchain.DefaultService == nil {
		chainErr = errors.New("区块链存证服务未初始化")
	} else {
		txID, height, chainErr = blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", rec.RecordNo, chainPayload)
	}
	if chainErr != nil {
		if blockchain.DefaultService != nil && isChainAlreadyExistsOrTerminalErr(chainErr) {
			if chainData, exists := blockchain.DefaultService.QueryAsset(rec.RecordNo); exists && chainData != nil {
				recTxID, recHeight := recoverMedicalRecordTxMeta(rec.RecordNo)
				rec.FabricTxID = recTxID
				rec.BlockHeight = recHeight
				rec.SyncStatus = SyncStatusCompleted
				if repository.DB != nil {
					_ = repository.Transaction(func(tx *repository.TxRunner) error {
						if err := tx.Model(&model.MedicalRecord{}).
							Where("id = ? AND sync_status != ?", rec.ID, SyncStatusCompleted).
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
				allFiles[len(allFiles)-1] = fileRecord
				rec.Files = allFiles
				DefaultAuditService.LogDetailed(AuditEntry{
					UserID:        p.DoctorID,
					OperationType: "COMPLETE_ENCOUNTER",
					TargetType:    "RECORD",
					TargetID:      rec.RecordNo,
					HospitalID:    rec.HospitalID,
					Result:        "SUCCESS",
					RiskLevel:     "LOW",
					Source:        "WEB",
					IPAddress:     resolveAuditIP(p.ClientIP),
					Reason:        fmt.Sprintf("最终确诊归档并完成链上存证幂等收敛(tx=%s)", recTxID),
				})
				s.VerifyRecord(&rec)
				rec.HasAccess = true
				rec.PatientIDCard = maskIDCardService(rec.PatientIDCard)
				rec.PatientPhone = maskPhoneService(rec.PatientPhone)
				return &rec, nil
			}
		}
		if repository.DB != nil {
			_ = repository.DB.Model(&model.MedicalRecord{}).
				Where("id = ? AND sync_status != ?", rec.ID, SyncStatusCompleted).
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
		return nil, fmt.Errorf("区块链存证写入失败(已写入 Outbox 待补偿): %w", chainErr)
	}

	rec.FabricTxID = txID
	rec.BlockHeight = height
	rec.SyncStatus = SyncStatusCompleted
	if uErr := repository.Transaction(func(tx *repository.TxRunner) error {
		if err := tx.Model(&model.MedicalRecord{}).Where("id = ?", rec.ID).Updates(map[string]interface{}{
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
		log.Printf("[CompleteEncounterFinal] ⚠️ 链上存证已确认但回写终态失败 record_no=%s tx=%s err=%v（保留 Outbox 待后台幂等收口）", rec.RecordNo, txID, uErr)
	}

	allFiles[len(allFiles)-1] = fileRecord
	rec.Files = allFiles

	// SUP-05: 补齐终诊归档存证成功审计日志
	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        p.DoctorID,
		OperationType: "COMPLETE_ENCOUNTER",
		TargetType:    "RECORD",
		TargetID:      rec.RecordNo,
		HospitalID:    rec.HospitalID,
		Result:        "SUCCESS",
		RiskLevel:     "LOW",
		Source:        "WEB",
		IPAddress:     resolveAuditIP(p.ClientIP),
		Reason:        fmt.Sprintf("最终确诊归档并完成链上存证(tx=%s)", txID),
	})

	s.VerifyRecord(&rec)
	rec.HasAccess = true
	rec.PatientIDCard = maskIDCardService(rec.PatientIDCard)
	rec.PatientPhone = maskPhoneService(rec.PatientPhone)
	return &rec, nil
}
