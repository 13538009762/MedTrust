package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/pkg/risk"
	"medtrust-backend/pkg/sse"
	"medtrust-backend/repository"
)

// AccessRequestService WP-14: 访问申请/知情同意领域服务
// 承载原 access_request_controller.go 中的风控评估、申请单落库、链上授权存证、
// DB 事务与 SSE 实时通知等业务逻辑，控制器退化为薄 HTTP 适配层。
type AccessRequestService struct{}

var DefaultAccessRequestService = &AccessRequestService{}

// AccessRequestInput 常规访问申请入参
type AccessRequestInput struct {
	PatientID    uint64
	RecordID     uint64
	Purpose      string
	PrecheckOnly bool
}

func hasHighAnomalyRisk(eval risk.RiskEvaluation) bool {
	if eval.Level != "HIGH" {
		return false
	}
	for _, f := range eval.Factors {
		if !f.Triggered {
			continue
		}
		switch f.RuleID {
		case "RULE-F1", "RULE-F2", "RULE-H1", "RULE-S1", "RULE-DB1":
			return true
		}
	}
	return false
}

// SubmitAccessRequest 医生发起常规访问申请：风控评估 + 申请单落库 + 审计
func (s *AccessRequestService) SubmitAccessRequest(ctx context.Context, doctorID uint64, input AccessRequestInput) (*AccessDecision, error) {
	var doctor model.User
	if d, err := repository.DefaultUserRepository.FindByID(doctorID); err == nil && d != nil {
		doctor = *d
	}
	var record model.MedicalRecord
	if r, err := repository.DefaultMedicalRepository.FindRecordByID(input.RecordID); err == nil && r != nil {
		record = *r
	}

	decision, err := DefaultAccessEngine.Evaluate(AccessRequest{
		UserID:      doctorID,
		Role:        "doctor",
		PatientID:   input.PatientID,
		RecordID:    input.RecordID,
		Action:      "VIEW",
		Purpose:     input.Purpose,
		Source:      "WEB",
		IPAddress:   clientIPFromContext(ctx),
		IsEmergency: false,
		DryRun:      input.PrecheckOnly,
	})
	if err != nil {
		return nil, err
	}

	// IDOR 或高危拒绝/异常高风险拦截：绝不允许将患者与非本人病历关联入库为 PENDING 申请，防止跨患者信息探测与异常申请刷屏
	if record.ID == 0 || record.PatientID != input.PatientID || decision.Decision == "REJECTED" || hasHighAnomalyRisk(decision.RiskEvaluation) {
		targetID := record.RecordNo
		if targetID == "" {
			targetID = fmt.Sprintf("REC_%d", input.RecordID)
		}
		DefaultAuditService.Log(doctorID, "ACCESS", "RECORD", targetID, doctor.HospitalID, "INTERCEPTED", decision.RiskEvaluation.Level, clientIPFromContext(ctx))
		return decision, nil
	}

	// DOC-10: 仅预检 (precheck_only=true) 或已经直接放行 (decision.Allowed=true) 时，绝不落库幽灵 PENDING 申请单
	if input.PrecheckOnly || decision.Allowed {
		result := "INTERCEPTED"
		opType := "ACCESS_PRECHECK"
		if decision.Allowed {
			result = "SUCCESS"
			opType = "ACCESS"
		}
		DefaultAuditService.Log(doctorID, opType, "RECORD", record.RecordNo, doctor.HospitalID, result, decision.RiskEvaluation.Level, clientIPFromContext(ctx))
		return decision, nil
	}

	// 显式落库前先按同维度活跃 PENDING 申请幂等去重
	now := time.Now()
	if existing, existErr := repository.DefaultAuthPolicyRepository.FindActivePendingRequest(doctorID, input.PatientID, input.RecordID, "SINGLE", now); existErr != nil || existing == nil {
		accessRec := model.AccessRequest{
			// 与既有单号格式保持一致：REQ{yyyyMMdd}{rand}
			RequestNo:        fmt.Sprintf("REQ%s%s", now.Format("20060102"), randomHex3()),
			DoctorID:         doctorID,
			PatientID:        input.PatientID,
			RecordID:         input.RecordID,
			SourceHospitalID: doctor.HospitalID,
			TargetHospitalID: record.HospitalID,
			Purpose:          input.Purpose,
			RiskScore:        decision.RiskEvaluation.TotalScore,
			RiskLevel:        decision.RiskEvaluation.Level,
			Decision:         decision.Decision,
			Status:           "PENDING",
			ScopeType:        "SINGLE",
			Days:             7,
			ExpireAt:         now.AddDate(0, 0, 7),
			CreatedAt:        now,
		}
		if err := repository.DefaultAuthPolicyRepository.CreateAccessRequest(&accessRec); err != nil {
			return nil, fmt.Errorf("创建调阅申请失败: %w", err)
		}
	}

	DefaultAuditService.Log(doctorID, "ACCESS", "RECORD", record.RecordNo, doctor.HospitalID, "INTERCEPTED", decision.RiskEvaluation.Level, clientIPFromContext(ctx))
	return decision, nil
}

// ApplyConsentInput 知情同意申请入参
type ApplyConsentInput struct {
	RecordID  uint64
	PatientID uint64
	Purpose   string
	ScopeType string
	Days      int
}

// evaluateConsentRequestRisk 调取统一 RiskEngine 计算调阅申请的真实风控评分与规则摘要（杜绝硬编码 15/LOW）
func evaluateConsentRequestRisk(doctorID, patientID uint64, isCrossHospital bool) (int, string, string) {
	if DefaultAccessEngine == nil || DefaultAccessEngine.GetRiskEngine() == nil {
		if isCrossHospital {
			return 45, "MEDIUM", "RULE-D1; RULE-A1"
		}
		return 30, "MEDIUM", "RULE-A1"
	}
	eval := DefaultAccessEngine.GetRiskEngine().Evaluate(doctorID, patientID, isCrossHospital, false, false)
	detail := strings.Join(eval.RulesFired, "; ")
	if runes := []rune(detail); len(runes) > 500 {
		detail = string(runes[:500])
	}
	return eval.TotalScore, eval.Level, detail
}

// ApplyConsent 医生发起知情授权申请（通知患者在线核准）
func (s *AccessRequestService) ApplyConsent(ctx context.Context, doctorID uint64, input ApplyConsentInput) (*model.AccessRequest, error) {
	var targetPatientID uint64
	var targetHospitalID uint64
	if input.RecordID > 0 {
		rec, err := repository.DefaultMedicalRepository.FindRecordByID(input.RecordID)
		if err != nil || rec == nil {
			return nil, ErrRecordNotFound
		}
		if input.PatientID > 0 && rec.PatientID != input.PatientID {
			return nil, fmt.Errorf("越权拦截：病历记录(ID:%d)不属于指定患者(ID:%d)", rec.ID, input.PatientID)
		}
		targetPatientID = rec.PatientID
		targetHospitalID = rec.HospitalID
		// 安全铁律：指定了具体 RecordID 时强制 ScopeType = SINGLE，严防前端展示单条却静默扩权全档
		input.ScopeType = "SINGLE"
	} else if input.PatientID > 0 {
		pat, err := repository.DefaultUserRepository.FindByID(input.PatientID)
		if err != nil || pat == nil || pat.Role != "patient" {
			return nil, ErrPatientNotFound
		}
		targetPatientID = pat.ID
		input.ScopeType = "ALL"
	} else {
		return nil, ErrMissingTarget
	}

	// 禁 RESTRICTED/DISABLED 及停用医院医生发起调阅申请
	docPtr, eligErr := validateKeyUnlockDoctorEligibility(doctorID, targetHospitalID)
	if eligErr != nil {
		return nil, eligErr
	}
	doctor := *docPtr

	if input.Purpose == "" {
		input.Purpose = "门诊专科联合随访评估与既往慢病复核，需调阅外院历史健康档案"
	}
	days, clampErr := ClampAuthDays(input.Days, 7)
	if clampErr != nil {
		return nil, clampErr
	}
	input.Days = days

	now := time.Now()
	// DOC-10: 存在同维度未过期活跃 PENDING 申请时幂等复用，避免重复建单与刷屏推送 SSE
	if existing, existErr := repository.DefaultAuthPolicyRepository.FindActivePendingRequest(doctorID, targetPatientID, input.RecordID, input.ScopeType, now); existErr == nil && existing != nil && existing.ID > 0 {
		existing.Deduplicated = true
		return existing, nil
	}

	isCross := targetHospitalID == 0 || doctor.HospitalID != targetHospitalID
	riskScore, riskLevel, riskDetail := evaluateConsentRequestRisk(doctorID, targetPatientID, isCross)

	reqNo := generateRequestNo("REQ-CONSENT")
	accessRec := model.AccessRequest{
		RequestNo:        reqNo,
		DoctorID:         doctorID,
		PatientID:        targetPatientID,
		RecordID:         input.RecordID,
		SourceHospitalID: doctor.HospitalID,
		TargetHospitalID: targetHospitalID,
		Purpose:          input.Purpose,
		RiskScore:        riskScore,
		RiskLevel:        riskLevel,
		RiskDetail:       riskDetail,
		Decision:         "PENDING_CONFIRM",
		Status:           "PENDING",
		ScopeType:        input.ScopeType,
		Days:             input.Days,
		ExpireAt:         now.AddDate(0, 0, input.Days),
		CreatedAt:        now,
	}
	if err := repository.DefaultAuthPolicyRepository.CreateAccessRequest(&accessRec); err != nil {
		return nil, fmt.Errorf("创建知情同意申请失败: %w", err)
	}

	DefaultAuditService.Log(doctorID, "CONSENT_APPLY", "REQUEST", reqNo, doctor.HospitalID, "PENDING", riskLevel, clientIPFromContext(ctx))

	// 通过 SSE 实时推送通知患者
	docName := doctorDisplayName(doctor)
	hospName := hospitalDisplayName(doctor.HospitalID)
	sse.Default.Publish(targetPatientID, sse.NotifyEvent{
		Type:    "access_request",
		Title:   "收到新的跨院调阅申请",
		Message: fmt.Sprintf("%s（%s）向您申请跨院调阅医疗病历，请及时在线知情核准", docName, hospName),
		Payload: map[string]interface{}{
			"request_id":  accessRec.ID,
			"request_no":  reqNo,
			"doctor_name": docName,
			"hospital":    hospName,
			"scope_type":  input.ScopeType,
		},
	})
	return &accessRec, nil
}

// BatchApplyConsentInput 批量知情同意申请入参
type BatchApplyConsentInput struct {
	PatientID uint64
	RecordIDs []uint64
	Purpose   string
	Days      int
}

// BatchApplyConsent 医生分批/勾选申请多份病历的调阅知情同意
func (s *AccessRequestService) BatchApplyConsent(ctx context.Context, doctorID uint64, input BatchApplyConsentInput) ([]model.AccessRequest, error) {
	if len(input.RecordIDs) == 0 {
		return nil, ErrEmptyRecordList
	}

	docPtr, eligErr := validateKeyUnlockDoctorEligibility(doctorID, 0)
	if eligErr != nil {
		return nil, eligErr
	}
	doctor := *docPtr

	pat, pErr := repository.DefaultUserRepository.FindByID(input.PatientID)
	if pErr != nil || pat == nil || pat.Role != "patient" {
		return nil, ErrPatientNotFound
	}

	if input.Purpose == "" {
		input.Purpose = "急救临床协同诊疗，批量申请调阅患者既往受控病历档案"
	}
	days, clampErr := ClampAuthDays(input.Days, 7)
	if clampErr != nil {
		return nil, clampErr
	}
	input.Days = days

	records, err := repository.DefaultMedicalRepository.FindRecordsByIDs(input.RecordIDs)
	if err != nil || len(records) != len(input.RecordIDs) {
		return nil, ErrRecordListMismatch
	}
	for _, rec := range records {
		if rec.PatientID != input.PatientID {
			return nil, fmt.Errorf("越权拦截：病历记录(ID:%d)不属于患者(ID:%d)，禁止跨患者批量申请", rec.ID, input.PatientID)
		}
		if _, hErr := validateKeyUnlockDoctorEligibility(doctorID, rec.HospitalID); hErr != nil {
			return nil, hErr
		}
	}

	var createdRequests []model.AccessRequest
	newlyCreatedCount := 0
	now := time.Now()
	expireAt := now.AddDate(0, 0, input.Days)
	highestRiskLevel := "LOW"

	for _, rec := range records {
		if existing, existErr := repository.DefaultAuthPolicyRepository.FindActivePendingRequest(doctorID, input.PatientID, rec.ID, "SINGLE", now); existErr == nil && existing != nil && existing.ID > 0 {
			existing.Deduplicated = true
			createdRequests = append(createdRequests, *existing)
			continue
		}
		isCross := doctor.HospitalID != rec.HospitalID
		riskScore, riskLevel, riskDetail := evaluateConsentRequestRisk(doctorID, input.PatientID, isCross)
		if riskLevel == "HIGH" || (riskLevel == "MEDIUM" && highestRiskLevel == "LOW") {
			highestRiskLevel = riskLevel
		}
		accessRec := model.AccessRequest{
			RequestNo:        generateRequestNo("REQ-CONSENT"),
			DoctorID:         doctorID,
			PatientID:        input.PatientID,
			RecordID:         rec.ID,
			SourceHospitalID: doctor.HospitalID,
			TargetHospitalID: rec.HospitalID,
			Purpose:          input.Purpose,
			RiskScore:        riskScore,
			RiskLevel:        riskLevel,
			RiskDetail:       riskDetail,
			Decision:         "PENDING_CONFIRM",
			Status:           "PENDING",
			ScopeType:        "SINGLE",
			Days:             input.Days,
			ExpireAt:         expireAt,
			CreatedAt:        now,
		}
		if err := repository.DefaultAuthPolicyRepository.CreateAccessRequest(&accessRec); err != nil {
			return nil, fmt.Errorf("创建批量知情同意申请失败: %w", err)
		}
		newlyCreatedCount++
		createdRequests = append(createdRequests, accessRec)
	}

	if newlyCreatedCount > 0 {
		DefaultAuditService.Log(doctorID, "BATCH_CONSENT_APPLY", "REQUEST_BATCH", fmt.Sprintf("PATIENT_%d", input.PatientID), doctor.HospitalID, "PENDING", highestRiskLevel, clientIPFromContext(ctx))

		docName := doctorDisplayName(doctor)
		hospName := hospitalDisplayName(doctor.HospitalID)
		sse.Default.Publish(input.PatientID, sse.NotifyEvent{
			Type:    "access_request",
			Title:   "收到批量病历调阅申请",
			Message: fmt.Sprintf("%s（%s）向您批量申请调阅 %d 份就诊档案，请及时处理", docName, hospName, newlyCreatedCount),
			Payload: map[string]interface{}{
				"count":       newlyCreatedCount,
				"doctor_name": docName,
				"hospital":    hospName,
			},
		})
	}
	return createdRequests, nil
}

// ListPendingRequests 患者视角待处理调阅申请列表（批量预加载医生/病历/医院展示字段）
func (s *AccessRequestService) ListPendingRequests(ctx context.Context, patientID uint64) ([]model.AccessRequest, error) {
	list, _ := repository.DefaultAuthPolicyRepository.FindPendingRequestsByPatient(patientID, 100)
	if len(list) == 0 {
		return list, nil
	}

	docIDs := make([]uint64, 0, len(list))
	recIDs := make([]uint64, 0, len(list))
	for _, item := range list {
		docIDs = append(docIDs, item.DoctorID)
		recIDs = append(recIDs, item.RecordID)
	}

	docMap := loadUsersBatchService(docIDs)
	recMap := loadRecordsBatchService(recIDs)

	hospIDs := make([]uint64, 0, len(docMap)+len(recMap))
	for _, d := range docMap {
		if d.HospitalID > 0 {
			hospIDs = append(hospIDs, d.HospitalID)
		}
	}
	for _, r := range recMap {
		if r.HospitalID > 0 {
			hospIDs = append(hospIDs, r.HospitalID)
		}
	}
	hospMap := loadHospitalsBatchService(hospIDs)

	for i := range list {
		if doc, ok := docMap[list[i].DoctorID]; ok {
			list[i].DoctorName = doc.RealName
			list[i].DoctorTitle = doc.Title
			if hosp, ok := hospMap[doc.HospitalID]; ok {
				list[i].DoctorHospitalName = hosp.Name
			}
		}
		if list[i].RecordID > 0 {
			if rec, ok := recMap[list[i].RecordID]; ok && rec.PatientID == patientID {
				list[i].RecordNo = rec.RecordNo
				list[i].RecordDiagnosis = rec.Diagnosis
				list[i].RecordDepartment = rec.DepartmentName
				list[i].RecordEncounterType = rec.EncounterType
				list[i].RecordCreatedAt = rec.CreatedAt.Format("2006-01-02 15:04")
				if rhosp, ok := hospMap[rec.HospitalID]; ok {
					list[i].RecordHospitalName = rhosp.Name
				}
			}
		}
	}
	return list, nil
}

// ApproveRequest 患者核准同意调阅申请：过期校验 + 事务 CAS 防重占坑 + 建立授权 + 链上存证 + SSE 通知医生
func (s *AccessRequestService) ApproveRequest(ctx context.Context, patientID uint64, req *model.AccessRequest) (*model.Authorization, error) {
	if req == nil || req.ID == 0 {
		return nil, ErrMissingTarget
	}
	if req.Status != "PENDING" {
		return nil, ErrRequestAlreadyHandled
	}
	now := time.Now()
	hasExpireAt := !req.ExpireAt.IsZero() && req.ExpireAt.After(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC))
	if hasExpireAt && !req.ExpireAt.After(now) {
		_ = repository.Transaction(func(tx *repository.TxRunner) error {
			_, err := tx.Model(&model.AccessRequest{}).
				Where("id = ? AND patient_id = ? AND status = 'PENDING'", req.ID, patientID).
				UpdatesRows(map[string]interface{}{"status": "EXPIRED", "decision": "EXPIRED"})
			return err
		})
		return nil, ErrRequestExpired
	}

	// 审批前复核申请医生当前执业资格与医院启停状态（防提交后受限/停用/离职仍被误核准）
	if _, eligErr := validateKeyUnlockDoctorEligibility(req.DoctorID, req.TargetHospitalID); eligErr != nil {
		return nil, ErrRequestDoctorIneligible
	}

	days, clampErr := ClampAuthDays(req.Days, 7)
	if clampErr != nil {
		days = 7
	}
	scopeType := req.ScopeType
	if req.RecordID > 0 {
		scopeType = "SINGLE"
	} else if scopeType == "" {
		scopeType = "ALL"
	}

	startTime := now
	endTime := startTime.Add(time.Duration(days) * 24 * time.Hour)
	authNo := fmt.Sprintf("AUTH%s%s", now.Format("20060102"), randomHex3())

	auth := model.Authorization{
		AuthNo:         authNo,
		PatientID:      patientID,
		AuthTargetType: "DOCTOR",
		AuthTargetID:   req.DoctorID,
		ScopeType:      scopeType,
		RecordID:       req.RecordID,
		StartTime:      startTime,
		EndTime:        endTime,
		Status:         "ACTIVE",
		CreatedAt:      now,
	}

	// WP-10 / Task 6: 先在本地事务内执行条件 CAS 占坑（status='PENDING' -> 'APPROVED'）并原子建权，
	// 彻底阻断并发双点审批产生重复授权或孤儿链上交易
	if err := repository.Transaction(func(tx *repository.TxRunner) error {
		rows, err := tx.Model(&model.AccessRequest{}).
			Where("id = ? AND patient_id = ? AND status = 'PENDING'", req.ID, patientID).
			UpdatesRows(map[string]interface{}{
				"status":     "APPROVED",
				"decision":   "ALLOWED",
				"scope_type": scopeType,
				"days":       days,
			})
		if err != nil {
			return err
		}
		if rows == 0 {
			return ErrRequestAlreadyHandled
		}
		return tx.Create(&auth)
	}); err != nil {
		return nil, err
	}

	req.Status = "APPROVED"
	req.Decision = "ALLOWED"
	req.ScopeType = scopeType
	req.Days = days

	txID, _, cErr := CommitAssetWithCompensation("AUTHORIZATION", authNo, map[string]interface{}{
		"auth_no":     authNo,
		"patient_id":  patientID,
		"target_type": "DOCTOR",
		"target_id":   req.DoctorID,
		"scope":       scopeType,
		"record_id":   req.RecordID,
		"status":      "ACTIVE",
		"expire_time": auth.EndTime.Format(time.RFC3339),
		"timestamp":   now.Format(time.RFC3339),
	})
	if cErr != nil {
		// 修复 5：知情同意授权存证失败不得静默，落显式审计（授权仍按 DB 生效，补偿队列负责重放）
		AuditChainAnchoringPending(patientID, "APPROVE_CONSENT_ANCHOR_PENDING", "AUTH", authNo, 0, cErr)
	} else if txID != "" {
		auth.FabricTxID = txID
		_ = repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(auth.ID, map[string]interface{}{
			"fabric_tx_id": txID,
			"updated_at":   time.Now(),
		})
	}

	DefaultAuditService.Log(patientID, "APPROVE_CONSENT", "AUTH", authNo, 0, "SUCCESS", "LOW", clientIPFromContext(ctx))

	// 通过 SSE 实时通知申请医生
	sse.Default.Publish(req.DoctorID, sse.NotifyEvent{
		Type:    "request_approved",
		Title:   "跨院调阅申请已获患者批准",
		Message: fmt.Sprintf("单号为 %s 的跨院调阅申请已获患者核准同意，权限已激活并存证上链", req.RequestNo),
		Payload: map[string]interface{}{
			"request_id": req.ID,
			"request_no": req.RequestNo,
			"auth_no":    authNo,
			"record_id":  req.RecordID,
		},
	})
	return &auth, nil
}

// RejectRequest 患者驳回调阅申请（条件 CAS 防并发重复处理）
func (s *AccessRequestService) RejectRequest(ctx context.Context, patientID uint64, req *model.AccessRequest) error {
	if req == nil || req.ID == 0 {
		return ErrMissingTarget
	}
	if err := repository.Transaction(func(tx *repository.TxRunner) error {
		rows, err := tx.Model(&model.AccessRequest{}).
			Where("id = ? AND patient_id = ? AND status = 'PENDING'", req.ID, patientID).
			UpdatesRows(map[string]interface{}{
				"status":   "REJECTED",
				"decision": "REJECTED",
			})
		if err != nil {
			return fmt.Errorf("更新调阅申请驳回状态失败: %w", err)
		}
		if rows == 0 {
			return ErrRequestAlreadyHandled
		}
		return nil
	}); err != nil {
		return err
	}
	req.Status = "REJECTED"
	req.Decision = "REJECTED"

	DefaultAuditService.Log(patientID, "REJECT_CONSENT", "REQUEST", req.RequestNo, 0, "SUCCESS", "LOW", clientIPFromContext(ctx))

	// 通过 SSE 实时通知申请医生
	sse.Default.Publish(req.DoctorID, sse.NotifyEvent{
		Type:    "request_rejected",
		Title:   "跨院调阅申请已被患者驳回",
		Message: fmt.Sprintf("单号为 %s 的跨院调阅申请已被患者驳回，未能获取调阅权限", req.RequestNo),
		Payload: map[string]interface{}{
			"request_id": req.ID,
			"request_no": req.RequestNo,
		},
	})
	return nil
}

// BatchConsentProcessResult 批量审批/驳回结果汇总
type BatchConsentProcessResult struct {
	TotalCount   int      `json:"total_count"`
	SuccessCount int      `json:"success_count"`
	FailedCount  int      `json:"failed_count"`
	AuthNos      []string `json:"auth_nos,omitempty"`
	Errors       []string `json:"errors,omitempty"`
}

// BatchApproveRequests 批量或一键全部核准调阅申请，释放访问权限并自动建立上链授权
func (s *AccessRequestService) BatchApproveRequests(ctx context.Context, patientID uint64, requestIDs []uint64, all bool) (*BatchConsentProcessResult, error) {
	var reqs []model.AccessRequest
	var err error
	if all {
		reqs, err = repository.DefaultAuthPolicyRepository.FindPendingRequestsByPatient(patientID, 500)
	} else {
		reqs, err = repository.DefaultAuthPolicyRepository.FindPendingRequestsByIDs(patientID, requestIDs)
	}
	if err != nil {
		return nil, err
	}

	result := &BatchConsentProcessResult{
		TotalCount: len(reqs),
		AuthNos:    make([]string, 0, len(reqs)),
		Errors:     make([]string, 0),
	}

	for i := range reqs {
		req := &reqs[i]
		if req.Status != "PENDING" {
			continue
		}
		auth, approveErr := s.ApproveRequest(ctx, patientID, req)
		if approveErr != nil {
			result.FailedCount++
			result.Errors = append(result.Errors, fmt.Sprintf("申请单 %s: %v", req.RequestNo, approveErr))
		} else {
			result.SuccessCount++
			if auth != nil {
				result.AuthNos = append(result.AuthNos, auth.AuthNo)
			}
		}
	}
	return result, nil
}

// BatchRejectRequests 批量或一键全部驳回调阅申请
func (s *AccessRequestService) BatchRejectRequests(ctx context.Context, patientID uint64, requestIDs []uint64, all bool) (*BatchConsentProcessResult, error) {
	var reqs []model.AccessRequest
	var err error
	if all {
		reqs, err = repository.DefaultAuthPolicyRepository.FindPendingRequestsByPatient(patientID, 500)
	} else {
		reqs, err = repository.DefaultAuthPolicyRepository.FindPendingRequestsByIDs(patientID, requestIDs)
	}
	if err != nil {
		return nil, err
	}

	result := &BatchConsentProcessResult{
		TotalCount: len(reqs),
		Errors:     make([]string, 0),
	}

	for i := range reqs {
		req := &reqs[i]
		if req.Status != "PENDING" {
			continue
		}
		rejectErr := s.RejectRequest(ctx, patientID, req)
		if rejectErr != nil {
			result.FailedCount++
			result.Errors = append(result.Errors, fmt.Sprintf("申请单 %s: %v", req.RequestNo, rejectErr))
		} else {
			result.SuccessCount++
		}
	}
	return result, nil
}

// --- 内部辅助 ---

func generateRequestNo(prefix string) string {
	return fmt.Sprintf("%s-%s-%s", prefix, time.Now().Format("20060102"), randomHex3())
}

func randomHex3() string {
	randBytes := make([]byte, 3)
	_, _ = rand.Read(randBytes)
	return hex.EncodeToString(randBytes)
}

// doctorDisplayName 医生展示名（实名优先，回退用户名）
func doctorDisplayName(doctor model.User) string {
	if doctor.RealName != "" {
		return doctor.RealName
	}
	return doctor.Username
}

// hospitalDisplayName 医院展示名（查询失败回退默认值）
func hospitalDisplayName(hospitalID uint64) string {
	if hospPtr, err := repository.DefaultHospitalRepository.FindByID(hospitalID); err == nil && hospPtr != nil && hospPtr.Name != "" {
		return hospPtr.Name
	}
	return "外院医疗机构"
}

// clientIPFromContext 从上下文提取客户端 IP（缺失时回退空串）
func clientIPFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if ip, ok := ctx.Value(ClientIPContextKey{}).(string); ok {
		return ip
	}
	return ""
}

// FindPatientAccessRequest 查询指定患者名下的调阅申请单（供控制器薄层读取）。
func (s *AccessRequestService) FindPatientAccessRequest(patientID uint64, id string) (*model.AccessRequest, error) {
	return repository.DefaultAuthPolicyRepository.FindPatientAccessRequest(patientID, id)
}

// ClientIPContextKey gin 上下文中客户端 IP 的键类型
type ClientIPContextKey struct{}