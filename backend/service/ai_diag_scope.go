package service

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/risk"
	"medtrust-backend/repository"
)

func (s *AIDiagnosticService) resolveDiagnosticActors(doctorID, patientID uint64) (model.User, model.User, error) {
	if patientID == 0 {
		return model.User{}, model.User{}, errors.New("患者 ID 不能为空")
	}
	pPtr, err := repository.DefaultUserRepository.FindByID(patientID)
	if err != nil || pPtr == nil || pPtr.Role != "patient" {
		return model.User{}, model.User{}, ErrPatientNotFound
	}
	patient := *pPtr
	if DefaultMedicalService != nil {
		DefaultMedicalService.enrichPatientIdentityProfile(&patient)
	}

	dPtr, err := repository.DefaultUserRepository.FindByID(doctorID)
	if err != nil || dPtr == nil {
		return model.User{}, model.User{}, errors.New("经治医生信息不存在")
	}
	doctor := *dPtr
	if doctor.Role != "doctor" || IsTechAccount(doctor) || doctor.Status == "DISABLED" {
		return model.User{}, model.User{}, ErrAIDiagnosticForbidden
	}
	if doctor.HospitalID > 0 {
		if hosp, hErr := repository.DefaultUserRepository.FindHospitalByID(doctor.HospitalID); hErr != nil || hosp == nil || hosp.Status == 0 {
			return model.User{}, model.User{}, ErrAIDiagnosticForbidden
		}
	}
	return patient, doctor, nil
}

type diagnosticRecordScope struct {
	authorizedRecords       []model.MedicalRecord
	excludedTamperedRecords []string
	trustedSet              map[uint64]bool
	hasCrossRecord          bool
	hasInHospitalActive     bool
}

func (s *AIDiagnosticService) collectTrustedDiagnosticRecords(doctor model.User, patient model.User, doctorID, patientID uint64, meta DiagnosticAuditMeta) (diagnosticRecordScope, error) {
	var scope diagnosticRecordScope
	allRecords, err := DefaultMedicalService.GetRecords(patientID, 0, 0, 0, doctorID, false, "", "", 0, 0)
	if err != nil {
		return scope, fmt.Errorf("读取患者授权病历失败: %w", err)
	}

	var candidateRecords []model.MedicalRecord
	var candidateIDs []uint64
	for _, r := range allRecords {
		if doctor.HospitalID > 0 && r.HospitalID == doctor.HospitalID && (r.DoctorID == doctorID || r.HasAccess) &&
			(r.Status == "INITIAL_DIAGNOSIS" || r.Status == "WAITING_EXAM" || r.Status == "PROCESSING_EXAM" || r.Status == "EXAM_COMPLETED") {
			scope.hasInHospitalActive = true
		}
		if r.HasAccess {
			candidateRecords = append(candidateRecords, r)
			candidateIDs = append(candidateIDs, r.ID)
		}
	}

	// 关卡三：Go 授权范围后置校验 (二次严格核验全部病历 ID，杜绝大模型越权引用)
	validSet := make(map[uint64]bool)
	for _, id := range s.ValidateAuthorizedRecordScope(doctorID, patientID, candidateIDs) {
		validSet[id] = true
	}

	scope.trustedSet = make(map[uint64]bool, len(candidateRecords))
	for _, r := range candidateRecords {
		if !validSet[r.ID] {
			continue
		}
		verifyRecordIntegrityForAI(&r)
		// DOC-03: 强制隔离已检测到篡改的病历，严禁篡改内容进入 SOAP、线索、时间轴与外部 LLM Prompt
		if r.IsTampered || strings.EqualFold(strings.TrimSpace(r.IntegrityStatus), "TAMPERED") {
			label := strings.TrimSpace(r.RecordNo)
			if label == "" {
				label = fmt.Sprintf("REC#%d", r.ID)
			}
			scope.excludedTamperedRecords = append(scope.excludedTamperedRecords, label)
			continue
		}
		scope.authorizedRecords = append(scope.authorizedRecords, r)
		scope.trustedSet[r.ID] = true
		if r.HospitalID != doctor.HospitalID {
			scope.hasCrossRecord = true
		}
	}

	if err := checkDiagnosticScopeGuards(doctor, patient, doctorID, patientID, scope, meta); err != nil {
		return scope, err
	}
	return scope, nil
}

func verifyRecordIntegrityForAI(r *model.MedicalRecord) {
	if r.IsTampered || strings.EqualFold(strings.TrimSpace(r.IntegrityStatus), "TAMPERED") {
		return
	}
	if r.FabricTxID == "" || DefaultMedicalService == nil || blockchain.DefaultService == nil {
		return
	}
	shouldVerify := blockchain.DefaultService.GetBlockchainStatus().Mode == "fabric"
	if !shouldVerify {
		_, shouldVerify = blockchain.DefaultService.QueryAsset(r.RecordNo)
	}
	if !shouldVerify {
		return
	}
	DefaultMedicalService.VerifyRecord(r)
	if r.IsTampered {
		_ = repository.DefaultMedicalRepository.UpdateIntegrityStatus(r.ID, "TAMPERED")
		r.IntegrityStatus = "TAMPERED"
	}
}

func checkDiagnosticScopeGuards(doctor, patient model.User, doctorID, patientID uint64, scope diagnosticRecordScope, meta DiagnosticAuditMeta) error {
	// DOC-03: 若全部已授权历史病历均处于篡改异常态且无任何干净病历可供聚合，严禁输出误导性临床摘要
	if len(scope.authorizedRecords) == 0 && len(scope.excludedTamperedRecords) > 0 {
		DefaultAuditService.LogDetailed(AuditEntry{
			UserID:        doctorID,
			OperationType: "AI_DIAGNOSTIC_ASSIST_DENIED",
			TargetType:    "PATIENT",
			TargetID:      patient.UserNo,
			HospitalID:    doctor.HospitalID,
			Result:        "INTERCEPTED",
			RiskLevel:     "HIGH",
			RiskScore:     70,
			Source:        strings.TrimSpace(meta.Source),
			Reason:        fmt.Sprintf("已授权病历全部处于链上篡改异常态，已拒绝生成 AI 辅助诊断摘要 (%s)", strings.Join(scope.excludedTamperedRecords, "、")),
			IPAddress:     meta.IPAddress,
			UserAgent:     meta.UserAgent,
		})
		return fmt.Errorf("%w（已拦截异常病历：%s）", ErrAIDiagnosticAllTampered, strings.Join(scope.excludedTamperedRecords, "、"))
	}

	// Task 8 零信任守门：0 授权且无本院在途接诊严禁调用 AI 跨院辅助诊断
	if len(scope.authorizedRecords) == 0 && !scope.hasInHospitalActive {
		DefaultAuditService.LogDetailed(AuditEntry{
			UserID:        doctorID,
			OperationType: "AI_DIAGNOSTIC_ASSIST_DENIED",
			TargetType:    "PATIENT",
			TargetID:      patient.UserNo,
			HospitalID:    doctor.HospitalID,
			Result:        "INTERCEPTED",
			RiskLevel:     "MEDIUM",
			RiskScore:     45,
			Source:        strings.TrimSpace(meta.Source),
			Reason:        "0 授权且无本院在途接诊记录，已阻断 AI 辅助诊断调用",
			IPAddress:     meta.IPAddress,
			UserAgent:     meta.UserAgent,
		})
		return ErrAIDiagnosticForbidden
	}

	// 纳入动态风控引擎：高危拦截 + 成功访问计入滑动频次窗口
	if DefaultAccessEngine != nil && DefaultAccessEngine.GetRiskEngine() != nil {
		eval := DefaultAccessEngine.GetRiskEngine().Evaluate(doctorID, patientID, scope.hasCrossRecord, true, false)
		if eval.Level == "HIGH" {
			DefaultAuditService.LogDetailed(AuditEntry{
				UserID:        doctorID,
				OperationType: "AI_DIAGNOSTIC_ASSIST_DENIED",
				TargetType:    "PATIENT",
				TargetID:      patient.UserNo,
				HospitalID:    doctor.HospitalID,
				Result:        "INTERCEPTED",
				RiskLevel:     "HIGH",
				RiskScore:     eval.TotalScore,
				Source:        strings.TrimSpace(meta.Source),
				Reason:        fmt.Sprintf("AI 辅助诊断触发 HIGH 风险拦截 (score=%d)", eval.TotalScore),
				IPAddress:     meta.IPAddress,
				UserAgent:     meta.UserAgent,
			})
			return ErrAIDiagnosticForbidden
		}
		DefaultAccessEngine.RecordSuccessfulAccess(doctorID, patientID)
	}
	return nil
}

func loadTrustedExamOrders(patientID uint64, trustedSet map[uint64]bool) []model.MedicalExamOrder {
	allExamOrders, _ := repository.DefaultExamOrderRepository.FindExamOrdersByPatientID(patientID)
	var examOrders []model.MedicalExamOrder
	for _, o := range allExamOrders {
		if trustedSet[o.RecordID] {
			examOrders = append(examOrders, o)
		}
	}
	return examOrders
}

func buildDiagnosticTimeline(authorizedRecords []model.MedicalRecord) []model.TimelineCorrelationItem {
	sort.Slice(authorizedRecords, func(i, j int) bool {
		return authorizedRecords[i].CreatedAt.Before(authorizedRecords[j].CreatedAt)
	})
	now := time.Now()
	var timelineItems []model.TimelineCorrelationItem
	var prevTime *time.Time
	for _, r := range authorizedRecords {
		daysAgo := int(now.Sub(r.CreatedAt).Hours() / 24)
		intervalDays := 0
		intervalText := "首诊基准建立"
		evolutionStatus := "平稳代偿"
		if prevTime != nil {
			intervalDays = int(r.CreatedAt.Sub(*prevTime).Hours() / 24)
			intervalDays, intervalText, evolutionStatus = classifyVisitInterval(intervalDays)
		}
		examSum := r.ExamItems
		if r.ExamResult != "" {
			examSum += " (" + r.ExamResult + ")"
		}
		if examSum == "" {
			examSum = "常规临床查体"
		}
		chief := r.ChiefComplaint
		if chief == "" {
			chief = r.Symptoms
		}
		timelineItems = append(timelineItems, model.TimelineCorrelationItem{
			RecordID:         r.ID,
			RecordNo:         r.RecordNo,
			VisitDate:        r.CreatedAt.Format("2006-01-02"),
			DaysAgo:          daysAgo,
			IntervalDays:     intervalDays,
			IntervalFromPrev: intervalText,
			HospitalName:     r.HospitalName,
			DepartmentName:   r.DepartmentName,
			ChiefComplaint:   chief,
			Diagnosis:        r.Diagnosis,
			TreatmentPlan:    r.TreatmentPlan,
			ExamSummary:      examSum,
			EvolutionStatus:  evolutionStatus,
		})
		curTime := r.CreatedAt
		prevTime = &curTime
	}
	return timelineItems
}

func classifyVisitInterval(intervalDays int) (int, string, string) {
	if intervalDays <= 0 {
		return 0, "同日再次就诊 (间隔不足 24 小时)", "同日复诊/急性波动"
	}
	if intervalDays <= 20 {
		return intervalDays, fmt.Sprintf("距上次就诊仅隔 %d 天 (发作急骤加速)", intervalDays), "频发加剧"
	}
	if intervalDays <= 60 {
		return intervalDays, fmt.Sprintf("距上次就诊间隔 %d 天 (间歇性复发)", intervalDays), "间歇复发"
	}
	return intervalDays, fmt.Sprintf("距上次就诊间隔 %d 天", intervalDays), "慢性迁延"
}

func extractPastMedications(authorizedRecords []model.MedicalRecord) []string {
	var pastMeds []string
	medMap := make(map[string]bool)
	for _, r := range authorizedRecords {
		normalized := normalizeRecordText(r.TreatmentPlan)
		if normalized == "" {
			continue
		}
		for _, rawLine := range strings.Split(normalized, "\n") {
			l := strings.TrimSpace(rawLine)
			if l == "" || isPureBracketHeader(l) {
				continue
			}
			clean := stripLeadingListMarker(l)
			if clean == "" {
				continue
			}
			if key := compactDedupKey(clean); key != "" && !medMap[key] {
				medMap[key] = true
				pastMeds = append(pastMeds, clean)
			}
		}
	}
	return pastMeds
}

func extractAbnormalLabItems(examOrders []model.MedicalExamOrder) []model.LabIndicatorItem {
	var abnormalLabs []model.LabIndicatorItem
	for _, eo := range examOrders {
		if eo.Status == "COMPLETED" && eo.ExamResult != "" {
			status := classifyLabResultStatus(eo.ExamResult, eo.ExamConclusion)
			alert := "指标在临床安全阈值范围内"
			if status == "ABNORMAL" {
				alert = "发现阳性/异常特征，建议作为本次鉴别诊断重点参考依据"
			}
			abnormalLabs = append(abnormalLabs, model.LabIndicatorItem{
				ItemName:      eo.ExamItem,
				HistoryValue:  normalizeRecordText(eo.ExamResult),
				Conclusion:    strings.TrimSpace(eo.ExamConclusion),
				Status:        status,
				ClinicalAlert: alert,
			})
		}
	}
	if len(abnormalLabs) == 0 {
		abnormalLabs = append(abnormalLabs, model.LabIndicatorItem{
			ItemName:      "检验/检查",
			HistoryValue:  "本次授权范围内未见异常检验/检查结果记录",
			Status:        "NORMAL",
			ClinicalAlert: "历史病历及医技检查单中暂无阳性异常指标",
		})
	}
	return abnormalLabs
}

// ValidateAuthorizedRecordScope 关卡三：Go 授权范围后置校验
// 严格核验当前医生对目标病历是否具备合法明文查阅权 (本院归属 / ACTIVE 授权 / 有效 Break-Glass)
func (s *AIDiagnosticService) ValidateAuthorizedRecordScope(doctorID, patientID uint64, recordIDs []uint64) []uint64 {
	if len(recordIDs) == 0 {
		return nil
	}

	dPtr, err := repository.DefaultUserRepository.FindByID(doctorID)
	if err != nil || dPtr == nil {
		return nil
	}
	doctor := *dPtr
	if doctor.Role != "doctor" || IsTechAccount(doctor) || doctor.Status == "DISABLED" {
		return nil
	}
	if doctor.HospitalID > 0 {
		docHosp, hErr := repository.DefaultUserRepository.FindHospitalByID(doctor.HospitalID)
		if hErr != nil || docHosp == nil || docHosp.Status == 0 {
			return nil
		}
	}

	var docDeptName string
	if doctor.DepartmentID > 0 {
		if deptPtr, deptErr := repository.DefaultUserRepository.FindDepartmentByID(doctor.DepartmentID); deptErr == nil && deptPtr != nil {
			docDeptName = deptPtr.Name
		}
	}

	now := currentAccessEngineTime()
	auths, authsErr := repository.DefaultAuthPolicyRepository.ListAuthorizations(patientID, "ACTIVE")
	if authsErr != nil {
		return nil
	}

	records, recErr := repository.DefaultMedicalRepository.FindRecordsSimpleByIDs(recordIDs)
	if recErr != nil || len(records) == 0 {
		return nil
	}
	recMap, hospMap := preloadScopeRecordsAndHospitals(records)
	if hospMap == nil {
		return nil
	}
	emgRecordMap := preloadScopeBreakGlassMap(doctor, doctorID, patientID, auths, now)

	riskCache := make(map[bool]risk.RiskEvaluation)
	checkRiskAllowed := func(recID uint64, isCross bool, accessChan string) bool {
		if DefaultAccessEngine == nil || DefaultAccessEngine.GetRiskEngine() == nil {
			return true
		}
		eval, cached := riskCache[isCross]
		if !cached {
			eval = DefaultAccessEngine.GetRiskEngine().Evaluate(doctorID, patientID, isCross, true, false)
			riskCache[isCross] = eval
		}
		if eval.Level == "HIGH" {
			return false
		}
		if eval.Level == "MEDIUM" && accessChan != "BREAK_GLASS" {
			if !isCross && accessChan == "HOSPITAL" && isOnlyRestrictedStatusMedium(eval) {
				return true
			}
			return canWaiveMediumWithExplicitConfirm(eval, isCross, doctor.Status) &&
				hasRecentExplicitDoctorConfirm(auths, doctorID, recID, now)
		}
		return true
	}

	var validatedIDs []uint64
	for _, rid := range recordIDs {
		rec, ok := recMap[rid]
		if !ok || rec.PatientID != patientID {
			continue
		}
		if rec.HospitalID > 0 {
			if recHosp, exists := hospMap[rec.HospitalID]; !exists || recHosp.Status == 0 {
				continue
			}
		}
		if isSingleRecordScopeAuthorized(rec, doctor, doctorID, docDeptName, auths, emgRecordMap, now, checkRiskAllowed) {
			validatedIDs = append(validatedIDs, rid)
		}
	}
	return validatedIDs
}

func preloadScopeRecordsAndHospitals(records []model.MedicalRecord) (map[uint64]model.MedicalRecord, map[uint64]model.Hospital) {
	recMap := make(map[uint64]model.MedicalRecord, len(records))
	hospIDs := make([]uint64, 0, len(records))
	hospSeen := make(map[uint64]bool)
	for _, r := range records {
		recMap[r.ID] = r
		if r.HospitalID > 0 && !hospSeen[r.HospitalID] {
			hospSeen[r.HospitalID] = true
			hospIDs = append(hospIDs, r.HospitalID)
		}
	}
	hospMap := make(map[uint64]model.Hospital, len(hospIDs))
	if len(hospIDs) > 0 {
		hosps, hErr := repository.DefaultUserRepository.FindHospitalsByIDs(hospIDs)
		if hErr != nil {
			return recMap, nil
		}
		for _, h := range hosps {
			hospMap[h.ID] = h
		}
	}
	return recMap, hospMap
}

func preloadScopeBreakGlassMap(doctor model.User, doctorID, patientID uint64, auths []model.Authorization, now time.Time) map[uint64]bool {
	emgRecordMap := make(map[uint64]bool)
	if doctor.Status == "RESTRICTED" {
		return emgRecordMap
	}
	if emgs, emgErr := repository.DefaultEmergencyRepository.ListRecentActiveEmgs(doctorID, now.Add(-24*time.Hour)); emgErr == nil {
		for _, e := range emgs {
			if e.PatientID == patientID && isEmergencyEventStillFollowupValid(e, auths, auths, doctorID, now) {
				emgRecordMap[e.RecordID] = true
			}
		}
	}
	return emgRecordMap
}

func isSingleRecordScopeAuthorized(
	rec model.MedicalRecord,
	doctor model.User,
	doctorID uint64,
	docDeptName string,
	auths []model.Authorization,
	emgRecordMap map[uint64]bool,
	now time.Time,
	checkRiskAllowed func(recID uint64, isCross bool, accessChan string) bool,
) bool {
	if rec.DoctorID == doctorID {
		return true
	}
	isCross := rec.HospitalID != doctor.HospitalID
	hasConsent, _ := EvaluateConsentInAuthorizations(auths, doctorID, doctor.HospitalID, rec.ID, now)

	if doctor.Status != "RESTRICTED" && emgRecordMap[rec.ID] {
		return checkRiskAllowed(rec.ID, isCross, "BREAK_GLASS")
	}
	if !isCross {
		hasActivePrivateLock := HasActivePrivateLockInAuthorizations(auths, rec.ID, now)
		isSameDept := IsSameDepartmentCollab(doctor, docDeptName, rec)
		isSenior := doctor.Title == "主任医师" || doctor.Title == "副主任医师"
		if !hasActivePrivateLock && (isSameDept || isSenior) {
			return checkRiskAllowed(rec.ID, false, "HOSPITAL")
		}
		if hasConsent {
			return checkRiskAllowed(rec.ID, false, "AUTHORIZED")
		}
		return false
	}
	if doctor.Status != "RESTRICTED" && hasConsent {
		return checkRiskAllowed(rec.ID, true, "AUTHORIZED")
	}
	return false
}
