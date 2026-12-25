package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"medtrust-backend/config"
	"medtrust-backend/model"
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

func (e *EncounterService) medical() *MedicalService {
	if e != nil && e.parent != nil {
		return e.parent
	}
	return DefaultMedicalService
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

func (s *MedicalService) CreateEncounterInitial(p CreateEncounterInitialParams) (*model.MedicalRecord, []*model.MedicalExamOrder, error) {
	if s != nil && s.Encounter != nil {
		return s.Encounter.CreateEncounterInitial(p)
	}
	return (&EncounterService{parent: s}).CreateEncounterInitial(p)
}

// CreateEncounterInitial 医生创建初诊记录并开具医技检查申请单
func (e *EncounterService) CreateEncounterInitial(p CreateEncounterInitialParams) (*model.MedicalRecord, []*model.MedicalExamOrder, error) {
	doc, cleanExamItems, err := validateCreateEncounterParams(p)
	if err != nil {
		return nil, nil, err
	}

	record := buildInitialEncounterRecord(p, doc, cleanExamItems)
	createdOrders, err := persistInitialEncounter(p, doc, &record, cleanExamItems)
	if err != nil {
		return nil, nil, err
	}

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

	if p.DirectComplete || (!p.NeedExam && p.Diagnosis != "" && p.TreatmentPlan != "") {
		finalRec, err := e.CompleteEncounterFinal(CompleteEncounterFinalParams{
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

func validateCreateEncounterParams(p CreateEncounterInitialParams) (model.User, []string, error) {
	d, err := repository.DefaultUserRepository.FindByID(p.DoctorID)
	if err != nil || d == nil {
		return model.User{}, nil, fmt.Errorf("医生不存在: %w", err)
	}
	doc := *d
	if doc.Role != "doctor" || IsTechAccount(doc) || doc.Status == "DISABLED" {
		return model.User{}, nil, ErrEncounterDoctorDisabled
	}
	if err := ensureHospitalActiveForActor(doc.HospitalID, 0); err != nil {
		return model.User{}, nil, err
	}
	pat, pErr := repository.DefaultUserRepository.FindByID(p.PatientID)
	if pErr != nil || pat == nil || pat.Role != "patient" {
		return model.User{}, nil, ErrPatientNotFound
	}
	if p.NeedExam && p.DirectComplete {
		return model.User{}, nil, ErrEncounterContradictoryParams
	}
	cleanExamItems := make([]string, 0, len(p.ExamItems))
	for _, item := range p.ExamItems {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			cleanExamItems = append(cleanExamItems, trimmed)
		}
	}
	if p.NeedExam && len(cleanExamItems) == 0 {
		return model.User{}, nil, ErrEncounterEmptyExamItems
	}
	return doc, cleanExamItems, nil
}

func buildInitialEncounterRecord(p CreateEncounterInitialParams, doc model.User, cleanExamItems []string) model.MedicalRecord {
	randBytes := make([]byte, 4)
	_, _ = rand.Read(randBytes)
	recordNo := fmt.Sprintf("ENC%s%s", time.Now().Format("20060102"), hex.EncodeToString(randBytes))

	status := "INITIAL_DIAGNOSIS"
	if p.NeedExam && len(cleanExamItems) > 0 {
		status = "WAITING_EXAM"
	}
	encounterType := p.EncounterType
	if encounterType == "" {
		encounterType = "OUTPATIENT"
	}
	deptName := p.DepartmentName
	if deptName == "" {
		deptName = "综合门诊"
	}

	return model.MedicalRecord{
		RecordNo:         recordNo,
		PatientID:        p.PatientID,
		DoctorID:         p.DoctorID,
		HospitalID:       doc.HospitalID,
		DepartmentID:     resolveRecordDepartmentID(doc, deptName),
		DataType:         "EMR",
		EncounterType:    encounterType,
		DepartmentName:   deptName,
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
		ExamItems:        strings.Join(cleanExamItems, ", "),
		ExamReason:       p.ExamReason,
		CreatedAt:        time.Now().UTC().Truncate(time.Second),
	}
}

func persistInitialEncounter(p CreateEncounterInitialParams, doc model.User, record *model.MedicalRecord, cleanExamItems []string) ([]*model.MedicalExamOrder, error) {
	var createdOrders []*model.MedicalExamOrder
	err := repository.Transaction(func(tx *repository.TxRunner) error {
		if err := tx.Create(record); err != nil {
			return fmt.Errorf("创建就诊记录失败: %w", err)
		}
		if !p.NeedExam || len(cleanExamItems) == 0 {
			return nil
		}
		for i, trimmed := range cleanExamItems {
			ordRand := make([]byte, 6)
			if _, err := rand.Read(ordRand); err != nil {
				return fmt.Errorf("生成检查申请单号随机熵失败: %w", err)
			}
			order := &model.MedicalExamOrder{
				OrderNo:        fmt.Sprintf("ORD%s%s%02d", time.Now().Format("20060102"), hex.EncodeToString(ordRand), i+1),
				RecordID:       record.ID,
				PatientID:      p.PatientID,
				DoctorID:       p.DoctorID,
				HospitalID:     doc.HospitalID,
				DepartmentName: record.DepartmentName,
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
		return nil
	})
	return createdOrders, err
}

func (s *MedicalService) ListExamOrders(status string, hospitalID uint64, patientID uint64) ([]model.MedicalExamOrder, error) {
	if s != nil && s.Encounter != nil {
		return s.Encounter.ListExamOrders(status, hospitalID, patientID)
	}
	return (&EncounterService{parent: s}).ListExamOrders(status, hospitalID, patientID)
}

// ListExamOrders 医技检查中心查询检查单列表
func (e *EncounterService) ListExamOrders(status string, hospitalID uint64, patientID uint64) ([]model.MedicalExamOrder, error) {
	list, err := repository.DefaultExamOrderRepository.ListExamOrdersByFilter(status, hospitalID, patientID)
	if err != nil || len(list) == 0 {
		return list, err
	}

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
		enrichExamOrderRow(&list[i], userMap, hospMap, recMap, cidFileMap)
	}
	return list, nil
}

func enrichExamOrderRow(o *model.MedicalExamOrder, userMap map[uint64]model.User, hospMap map[uint64]model.Hospital, recMap map[uint64]model.MedicalRecord, cidFileMap map[string]uint64) {
	if pat, ok := userMap[o.PatientID]; ok {
		o.PatientName = pat.RealName
		o.PatientIDCard = maskIDCardService(pat.IDCard)
		o.PatientPhone = maskPhoneService(pat.Phone)
	}
	if doc, ok := userMap[o.DoctorID]; ok {
		o.DoctorName = doc.RealName
	}
	if hosp, ok := hospMap[o.HospitalID]; ok {
		o.HospitalName = hosp.Name
	}
	if rec, ok := recMap[o.RecordID]; ok {
		o.RecordNo = rec.RecordNo
		o.PatientChiefComplaint = rec.ChiefComplaint
		if o.PatientChiefComplaint == "" {
			o.PatientChiefComplaint = rec.Symptoms
		}
		o.PatientInitialDiagnosis = rec.InitialDiagnosis
		o.PatientDiagnosticBasis = rec.DiagnosticBasis
		o.PatientVitalSigns = rec.VitalSigns
		o.EncounterType = rec.EncounterType
	}
	if o.IPFSCID != "" {
		if fid, ok := cidFileMap[o.IPFSCID]; ok {
			o.FileID = fid
		}
	}
	if o.TechnicianID > 0 {
		if tech, ok := userMap[o.TechnicianID]; ok && tech.HospitalID > 0 {
			if thosp, ok := hospMap[tech.HospitalID]; ok {
				o.TechnicianHospitalName = thosp.Name
			}
		}
	}
}

func (s *MedicalService) ProcessExamOrder(orderID uint64, technicianID uint64, technicianName string, clientIP ...string) error {
	if s != nil && s.Encounter != nil {
		return s.Encounter.ProcessExamOrder(orderID, technicianID, technicianName, clientIP...)
	}
	return (&EncounterService{parent: s}).ProcessExamOrder(orderID, technicianID, technicianName, clientIP...)
}

// ProcessExamOrder 医技科室将检查单置为处理中
func (e *EncounterService) ProcessExamOrder(orderID uint64, technicianID uint64, technicianName string, clientIP ...string) error {
	ip := "SYSTEM_INTERNAL"
	if len(clientIP) > 0 && strings.TrimSpace(clientIP[0]) != "" {
		ip = strings.TrimSpace(clientIP[0])
	}
	o, err := repository.DefaultMedicalRepository.FindExamOrderByID(orderID)
	if err != nil || o == nil {
		return fmt.Errorf("检查单不存在: %w", err)
	}
	order := *o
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
		return tx.Model(&model.MedicalRecord{}).
			Where("id = ? AND status = ?", order.RecordID, "WAITING_EXAM").
			Update("status", "PROCESSING_EXAM")
	})
	if txErr != nil {
		return txErr
	}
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

func (s *MedicalService) CompleteExamOrder(p CompleteExamOrderParams) (*model.MedicalExamOrder, error) {
	if s != nil && s.Encounter != nil {
		return s.Encounter.CompleteExamOrder(p)
	}
	return (&EncounterService{parent: s}).CompleteExamOrder(p)
}

// CompleteExamOrder 医技人员提交报告，回传至就诊记录
func (e *EncounterService) CompleteExamOrder(p CompleteExamOrderParams) (*model.MedicalExamOrder, error) {
	order, actor, rec, recFound, techName, err := validateExamOrderCompletion(p)
	if err != nil {
		return nil, err
	}
	p.TechnicianName = techName

	now := time.Now()
	order.Status = "COMPLETED"
	order.TechnicianID = p.TechnicianID
	order.TechnicianName = p.TechnicianName
	order.ExamResult = p.ExamResult
	order.ExamConclusion = p.ExamConclusion
	order.ExecutedAt = &now
	order.UpdatedAt = now

	var pendingFiles []*model.MedicalFile
	var uploadedCID string
	if len(p.FileData) > 0 {
		medFile, cid, err := e.encryptAndStoreExamOrderFile(p, &order, &rec, recFound, now)
		if err != nil {
			return nil, err
		}
		uploadedCID = cid
		pendingFiles = append(pendingFiles, medFile)
	}

	dbCommitted := false
	defer cleanupOrphanIPFS(&dbCommitted, e.medical().GetIPFSService(), uploadedCID, "CompleteExamOrder")

	if err := applyExamOrderCompletionInTx(p, &order, actor, pendingFiles, now); err != nil {
		return nil, err
	}
	dbCommitted = true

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

func validateExamOrderCompletion(p CompleteExamOrderParams) (model.MedicalExamOrder, model.User, model.MedicalRecord, bool, string, error) {
	o, err := repository.DefaultMedicalRepository.FindExamOrderByID(p.OrderID)
	if err != nil || o == nil {
		return model.MedicalExamOrder{}, model.User{}, model.MedicalRecord{}, false, "", fmt.Errorf("检查单不存在: %w", err)
	}
	order := *o
	actor, aErr := repository.DefaultUserRepository.FindByID(p.TechnicianID)
	if aErr != nil || actor == nil || (actor.Role != "doctor" && actor.Role != "technician") || actor.Status == "DISABLED" || actor.HospitalID == 0 || actor.HospitalID != order.HospitalID {
		return model.MedicalExamOrder{}, model.User{}, model.MedicalRecord{}, false, "", ErrEncounterDoctorDisabled
	}
	if err := ensureHospitalActiveForActor(actor.HospitalID, order.HospitalID); err != nil {
		return model.MedicalExamOrder{}, model.User{}, model.MedicalRecord{}, false, "", err
	}
	techName := p.TechnicianName
	if rn := strings.TrimSpace(actor.RealName); rn != "" {
		techName = rn
	}
	if order.Status == "COMPLETED" {
		return model.MedicalExamOrder{}, model.User{}, model.MedicalRecord{}, false, "", fmt.Errorf("检查单已完成，禁止重复提交或覆盖")
	}
	if order.Status == "PROCESSING" && order.TechnicianID > 0 && order.TechnicianID != p.TechnicianID {
		return model.MedicalExamOrder{}, model.User{}, model.MedicalRecord{}, false, "", ErrExamOrderClaimedByOther
	}

	var rec model.MedicalRecord
	var recFound bool
	if rPtr, err := repository.DefaultMedicalRepository.FindRecordByID(order.RecordID); err == nil && rPtr != nil {
		rec = *rPtr
		recFound = true
		if rec.Status == "COMPLETED" || rec.FabricTxID != "" {
			return model.MedicalExamOrder{}, model.User{}, model.MedicalRecord{}, false, "", fmt.Errorf("%w: 关联病历已完成终审归档或已存证上链，禁止覆写检查结论", ErrEncounterAlreadyCompleted)
		}
	}
	return order, *actor, rec, recFound, techName, nil
}

func (e *EncounterService) encryptAndStoreExamOrderFile(p CompleteExamOrderParams, order *model.MedicalExamOrder, rec *model.MedicalRecord, recFound bool, now time.Time) (*model.MedicalFile, string, error) {
	if order.RecordID > 0 && (!recFound || strings.TrimSpace(rec.RecordNo) == "") {
		return nil, "", fmt.Errorf("无法解析关联病历编号，拒绝使用检查单号作为错误 AAD 加密附件")
	}
	targetRecordNo := strings.TrimSpace(rec.RecordNo)
	if targetRecordNo == "" {
		targetRecordNo = order.OrderNo
	}
	masterKey := config.AppConfig.GetAESMasterKey()
	cipherData, encDEK, ivNonce, fileHash, err := crypto.EncryptMedicalFile(p.FileData, order.PatientID, targetRecordNo, masterKey)
	if err != nil {
		return nil, "", fmt.Errorf("检查报告附件 AES-256-GCM 加密失败: %w", err)
	}
	cid, err := e.medical().GetIPFSService().PutData(cipherData)
	if err != nil {
		return nil, "", fmt.Errorf("检查报告附件存储至 IPFS 失败: %w", err)
	}

	finalFileName := formatExamOrderFileName(p, order.ExamItem)
	order.IPFSCID = cid
	order.FileHash = fileHash
	order.ReportFileName = finalFileName
	order.ReportFileType = p.FileType

	return &model.MedicalFile{
		RecordID:     order.RecordID,
		FileName:     finalFileName,
		FileType:     p.FileType,
		FileSize:     uint64(len(p.FileData)),
		IPFSCID:      cid,
		FileHash:     fileHash,
		EncryptedDEK: encDEK,
		IVNonce:      ivNonce,
		CreatedAt:    now,
	}, cid, nil
}

func formatExamOrderFileName(p CompleteExamOrderParams, examItem string) string {
	ext := strings.ToLower(p.FileType)
	if p.FileTitle != "" {
		cleanTitle := strings.TrimSpace(p.FileTitle)
		if ext != "" && !strings.HasSuffix(strings.ToLower(cleanTitle), "."+ext) {
			return fmt.Sprintf("%s.%s", cleanTitle, ext)
		}
		return cleanTitle
	}
	if examItem != "" && !strings.Contains(p.FileName, examItem) {
		name := fmt.Sprintf("【%s】%s", examItem, p.FileName)
		if ext != "" && !strings.HasSuffix(strings.ToLower(name), "."+ext) {
			return fmt.Sprintf("%s.%s", name, ext)
		}
		return name
	}
	return p.FileName
}

func applyExamOrderCompletionInTx(p CompleteExamOrderParams, order *model.MedicalExamOrder, actor model.User, pendingFiles []*model.MedicalFile, now time.Time) error {
	return repository.Transaction(func(tx *repository.TxRunner) error {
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
		if err := casUpdateCompletedOrder(tx, order, p.TechnicianID); err != nil {
			return err
		}
		if !lockedFound {
			return nil
		}
		return rollupExamOrdersToRecord(tx, lockedRec.ID, p.TechnicianID, p.TechnicianName, actor.RealName, now)
	})
}

func casUpdateCompletedOrder(tx *repository.TxRunner, order *model.MedicalExamOrder, technicianID uint64) error {
	rows, err := tx.Model(&model.MedicalExamOrder{}).
		Where("id = ? AND status != ? AND (technician_id = 0 OR technician_id = ?)", order.ID, "COMPLETED", technicianID).
		UpdatesRows(map[string]interface{}{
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
		})
	if err != nil {
		return fmt.Errorf("更新检查单失败: %w", err)
	}
	if rows == 0 {
		if curOrd, curErr := repository.DefaultMedicalRepository.FindExamOrderByID(order.ID); curErr == nil && curOrd != nil {
			if curOrd.Status == "PROCESSING" && curOrd.TechnicianID != 0 && curOrd.TechnicianID != technicianID {
				return ErrExamOrderClaimedByOther
			}
		}
		return fmt.Errorf("检查单已完成或状态已变更，禁止重复提交或覆盖")
	}
	return nil
}

func rollupExamOrdersToRecord(tx *repository.TxRunner, recordID, technicianID uint64, technicianName, actorRealName string, now time.Time) error {
	var allOrders []model.MedicalExamOrder
	if err := tx.WhereFind(&allOrders, "record_id = ?", recordID); err != nil {
		return fmt.Errorf("锁内重查关联检查单失败: %w", err)
	}
	techHospMap, techNameMap := loadTechDisplayMaps(allOrders, technicianID)
	summary, allCompleted := buildAggregatedExamResult(allOrders, techHospMap, techNameMap, now)
	cleanDoc := formatTechDisplayName(technicianName, technicianID, actorRealName, techHospMap, techNameMap)

	nextStatus := "PROCESSING_EXAM"
	if allCompleted {
		nextStatus = "EXAM_COMPLETED"
	}
	recRows, recErr := tx.Model(&model.MedicalRecord{}).
		Where("id = ? AND status != ? AND (fabric_tx_id = '' OR fabric_tx_id IS NULL)", recordID, "COMPLETED").
		UpdatesRows(map[string]interface{}{
			"exam_result": summary,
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
}

func loadTechDisplayMaps(allOrders []model.MedicalExamOrder, actorID uint64) (map[uint64]string, map[uint64]string) {
	techHospMap := make(map[uint64]string)
	techNameMap := make(map[uint64]string)
	seen := make(map[uint64]bool)
	ids := make([]uint64, 0, len(allOrders)+1)
	if actorID > 0 {
		seen[actorID] = true
		ids = append(ids, actorID)
	}
	for _, o := range allOrders {
		if o.TechnicianID > 0 && !seen[o.TechnicianID] {
			seen[o.TechnicianID] = true
			ids = append(ids, o.TechnicianID)
		}
	}
	if len(ids) == 0 {
		return techHospMap, techNameMap
	}
	techUsers, uErr := repository.DefaultUserRepository.FindByIDs(ids)
	if uErr != nil {
		return techHospMap, techNameMap
	}
	hospSeen := make(map[uint64]bool)
	hospIDs := make([]uint64, 0, len(techUsers))
	userHospID := make(map[uint64]uint64, len(techUsers))
	for _, u := range techUsers {
		if rn := strings.TrimSpace(u.RealName); rn != "" {
			techNameMap[u.ID] = rn
		}
		if u.HospitalID > 0 {
			userHospID[u.ID] = u.HospitalID
			if !hospSeen[u.HospitalID] {
				hospSeen[u.HospitalID] = true
				hospIDs = append(hospIDs, u.HospitalID)
			}
		}
	}
	if len(hospIDs) > 0 {
		if hosps, hErr := repository.DefaultUserRepository.FindHospitalsByIDs(hospIDs); hErr == nil {
			hospNameByID := make(map[uint64]string, len(hosps))
			for _, h := range hosps {
				hospNameByID[h.ID] = h.Name
			}
			for uid, hid := range userHospID {
				techHospMap[uid] = hospNameByID[hid]
			}
		}
	}
	return techHospMap, techNameMap
}

func buildAggregatedExamResult(allOrders []model.MedicalExamOrder, techHospMap, techNameMap map[uint64]string, now time.Time) (string, bool) {
	allCompleted := len(allOrders) > 0
	var sb strings.Builder
	for _, o := range allOrders {
		if o.Status != "COMPLETED" {
			allCompleted = false
			continue
		}
		cleanTechName := formatTechDisplayName(o.TechnicianName, o.TechnicianID, "", techHospMap, techNameMap)
		execTimeStr := now.Format("2006-01-02 15:04")
		if o.ExecutedAt != nil {
			execTimeStr = o.ExecutedAt.Format("2006-01-02 15:04")
		}
		sb.WriteString(fmt.Sprintf("【%s】%s\n结论: %s (出具人: %s, 时间: %s)\n",
			o.ExamItem, o.ExamResult, o.ExamConclusion, cleanTechName, execTimeStr))
	}
	return strings.TrimSpace(sb.String()), allCompleted
}

func formatTechDisplayName(name string, techID uint64, fallbackName string, techHospMap, techNameMap map[uint64]string) string {
	clean := strings.TrimSpace(name)
	if clean == "" {
		if rn := techNameMap[techID]; rn != "" {
			clean = rn
		} else if rn := strings.TrimSpace(fallbackName); rn != "" {
			clean = rn
		} else {
			clean = "执业医技人员"
		}
	}
	if hosp := techHospMap[techID]; hosp != "" && !strings.Contains(clean, hosp) && !strings.Contains(clean, "（") && !strings.Contains(clean, "(") {
		clean = fmt.Sprintf("%s（%s·医技科）", clean, hosp)
	}
	return clean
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

func (s *MedicalService) CompleteEncounterFinal(p CompleteEncounterFinalParams) (*model.MedicalRecord, error) {
	if s != nil && s.Encounter != nil {
		return s.Encounter.CompleteEncounterFinal(p)
	}
	return (&EncounterService{parent: s}).CompleteEncounterFinal(p)
}

// CompleteEncounterFinal 医生确认最终确诊并执行可信存证上链
func (e *EncounterService) CompleteEncounterFinal(p CompleteEncounterFinalParams) (*model.MedicalRecord, error) {
	rec, doc, err := validateEncounterFinalParams(p)
	if err != nil {
		return nil, err
	}
	enrichEncounterFinalMetadata(&rec, &doc, p)

	fileRecord, cid, now, err := e.buildAndStoreEncounterFinalPDF(&rec, &doc, p.SOAPContent)
	if err != nil {
		return nil, err
	}

	dbCommitted := false
	defer cleanupOrphanIPFS(&dbCommitted, e.medical().GetIPFSService(), cid, "CompleteEncounterFinal")

	allFiles, chainPayload, outboxTask, err := persistEncounterFinalInTx(p, &rec, fileRecord, now)
	if err != nil {
		return nil, err
	}
	dbCommitted = true

	txID, _, recovered, chainErr := anchorRecordWithOutbox(&rec, outboxTask.ID, chainPayload, "CompleteEncounterFinal")
	if chainErr != nil {
		return nil, fmt.Errorf("区块链存证写入失败(已写入 Outbox 待补偿): %w", chainErr)
	}

	allFiles[len(allFiles)-1] = *fileRecord
	rec.Files = allFiles
	reason := fmt.Sprintf("最终确诊归档并完成链上存证(tx=%s)", txID)
	if recovered {
		reason = fmt.Sprintf("最终确诊归档并完成链上存证幂等收敛(tx=%s)", txID)
	}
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
		Reason:        reason,
	})

	e.medical().VerifyRecord(&rec)
	rec.HasAccess = true
	rec.PatientIDCard = maskIDCardService(rec.PatientIDCard)
	rec.PatientPhone = maskPhoneService(rec.PatientPhone)
	return &rec, nil
}

func validateEncounterFinalParams(p CompleteEncounterFinalParams) (model.MedicalRecord, model.User, error) {
	rPtr, err := repository.DefaultMedicalRepository.FindRecordByID(p.RecordID)
	if err != nil || rPtr == nil {
		return model.MedicalRecord{}, model.User{}, fmt.Errorf("%w: %v", ErrRecordNotFound, err)
	}
	rec := *rPtr
	dPtr, err := repository.DefaultUserRepository.FindByID(p.DoctorID)
	if err != nil || dPtr == nil {
		return model.MedicalRecord{}, model.User{}, fmt.Errorf("医生信息不存在: %w", err)
	}
	doc := *dPtr

	if doc.Role != "doctor" || IsTechAccount(doc) || doc.Status == "DISABLED" || (doc.Status == "RESTRICTED" && rec.HospitalID != doc.HospitalID) {
		return model.MedicalRecord{}, model.User{}, ErrEncounterDoctorDisabled
	}
	if err := ensureHospitalActiveForActor(doc.HospitalID, rec.HospitalID); err != nil {
		return model.MedicalRecord{}, model.User{}, err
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
		return model.MedicalRecord{}, model.User{}, ErrEncounterForbidden
	}
	if rec.Status == "COMPLETED" || rec.FabricTxID != "" {
		return model.MedicalRecord{}, model.User{}, ErrEncounterAlreadyCompleted
	}
	preOrders, ordErr := repository.DefaultExamOrderRepository.FindExamOrdersByRecordID(rec.ID)
	if ordErr != nil {
		return model.MedicalRecord{}, model.User{}, fmt.Errorf("核验关联检查申请单状态失败: %w", ordErr)
	}
	for _, ord := range preOrders {
		if ord.Status != "COMPLETED" {
			return model.MedicalRecord{}, model.User{}, ErrEncounterPendingExams
		}
	}
	return rec, doc, nil
}

func enrichEncounterFinalMetadata(rec *model.MedicalRecord, doc *model.User, p CompleteEncounterFinalParams) {
	// DOC-16: 忠实保留医生填写的病因分析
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
	if strings.Contains(rec.DepartmentName, "急诊") || strings.Contains(rec.DepartmentName, "急救") {
		if rec.EncounterType == "" || rec.EncounterType == "OUTPATIENT" {
			rec.EncounterType = "EMERGENCY"
		}
	} else if rec.EncounterType == "" {
		rec.EncounterType = "OUTPATIENT"
	}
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
}

func (e *EncounterService) buildAndStoreEncounterFinalPDF(rec *model.MedicalRecord, doc *model.User, soapContent string) (*model.MedicalFile, string, time.Time, error) {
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
		SOAPContent:      strings.TrimSpace(soapContent),
	})
	if pdfErr != nil {
		return nil, "", time.Time{}, fmt.Errorf("生成临床就诊规范归档 PDF 凭据失败: %w", pdfErr)
	}
	if len(pdfBytes) == 0 {
		return nil, "", time.Time{}, errors.New("生成临床就诊规范归档 PDF 凭据失败: PDF 内容为空")
	}

	masterKey := config.AppConfig.GetAESMasterKey()
	cipherData, encDEK, ivNonce, fileHash, err := crypto.EncryptMedicalFile(pdfBytes, rec.PatientID, rec.RecordNo, masterKey)
	if err != nil {
		return nil, "", time.Time{}, fmt.Errorf("AES-256-GCM 加密失败: %w", err)
	}

	cid, err := e.medical().GetIPFSService().Add(cipherData)
	if err != nil {
		if errors.Is(err, ipfs.ErrIPFSNodeUnavailable) && repository.DB != nil {
			_ = repository.DB.Model(&model.MedicalRecord{}).Where("id = ?", rec.ID).Updates(map[string]interface{}{
				"sync_status": SyncStatusPending,
				"sync_error":  fmt.Sprintf("IPFS 节点不可达，保持 PENDING 待补偿: %v", err),
			}).Error
		}
		return nil, "", time.Time{}, fmt.Errorf("IPFS 密文存储失败: %w", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	return &model.MedicalFile{
		RecordID:     rec.ID,
		FileName:     fmt.Sprintf("临床就诊规范归档凭据_%s.pdf", rec.RecordNo),
		FileType:     "pdf",
		FileSize:     uint64(len(pdfBytes)),
		IPFSCID:      cid,
		EncryptedDEK: encDEK,
		IVNonce:      ivNonce,
		FileHash:     fileHash,
		CreatedAt:    now,
	}, cid, now, nil
}

func persistEncounterFinalInTx(p CompleteEncounterFinalParams, rec *model.MedicalRecord, fileRecord *model.MedicalFile, now time.Time) ([]model.MedicalFile, map[string]interface{}, model.ConsistencyTask, error) {
	snapshot := *rec
	var (
		allFiles     []model.MedicalFile
		chainPayload map[string]interface{}
		outboxTask   model.ConsistencyTask
	)
	err := repository.Transaction(func(tx *repository.TxRunner) error {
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

		lockedRec.Diagnosis = snapshot.Diagnosis
		lockedRec.Etiology = snapshot.Etiology
		lockedRec.TreatmentPlan = snapshot.TreatmentPlan
		lockedRec.ChiefComplaint = snapshot.ChiefComplaint
		lockedRec.Symptoms = snapshot.Symptoms
		lockedRec.EncounterType = snapshot.EncounterType
		lockedRec.Status = "COMPLETED"
		lockedRec.SyncStatus = SyncStatusPending
		lockedRec.SyncError = ""

		allFiles = make([]model.MedicalFile, 0, len(existingFiles)+1)
		allFiles = append(allFiles, existingFiles...)
		allFiles = append(allFiles, *fileRecord)

		var buildErr error
		chainPayload, outboxTask, buildErr = buildRecordOutbox(lockedRec.RecordNo, &lockedRec, lockedRec.HospitalID, fileRecord.IPFSCID, fileRecord.FileHash, allFiles, now, now)
		if buildErr != nil {
			return buildErr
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
		if err := tx.Create(fileRecord); err != nil {
			return err
		}
		if err := tx.Create(&outboxTask); err != nil {
			return err
		}

		lockedRec.PatientName = snapshot.PatientName
		lockedRec.PatientIDCard = snapshot.PatientIDCard
		lockedRec.PatientPhone = snapshot.PatientPhone
		lockedRec.HospitalName = snapshot.HospitalName
		*rec = lockedRec
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrEncounterAlreadyCompleted) || errors.Is(err, ErrEncounterPendingExams) || errors.Is(err, ErrEncounterForbidden) || errors.Is(err, ErrRecordNotFound) {
			return nil, nil, model.ConsistencyTask{}, err
		}
		return nil, nil, model.ConsistencyTask{}, fmt.Errorf("保存就诊最终记录失败: %w", err)
	}
	return allFiles, chainPayload, outboxTask, nil
}
