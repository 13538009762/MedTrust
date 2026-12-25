package service

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
)

type SupervisorService struct{}

var DefaultSupervisorService = &SupervisorService{}

// ServiceError 携带语义化 HTTP 状态码的领域错误，供薄控制器直接映射响应。
type ServiceError struct {
	HTTPStatus int
	Code       int
	Message    string
}

func (e *ServiceError) Error() string {
	return e.Message
}

func newServiceError(status int, message string) *ServiceError {
	return &ServiceError{HTTPStatus: status, Code: status, Message: message}
}

func maskPatientNameForGovernance(name string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) == 1 {
		return "*"
	}
	return string(runes[0]) + strings.Repeat("*", len(runes)-1)
}

// GetOverview 统计监管看板核心总览指标。
func (s *SupervisorService) GetOverview() map[string]interface{} {
	totalRecords := repository.DefaultMedicalRepository.CountTotal()
	totalEmergencies := repository.DefaultEmergencyRepository.CountTotal()
	pendingAudits := repository.DefaultEmergencyRepository.CountPendingAudits()
	totalLogs := repository.DefaultAuditRepository.CountTotal()

	var rawTotalTx int
	var blockHeight uint64
	if blockchain.DefaultService != nil {
		rawTotalTx, blockHeight = blockchain.DefaultService.GetStats()
	}
	totalTx := int64(rawTotalTx)
	if dbTxCount, dbMaxBlock := repository.DefaultAuditRepository.GetBlockchainTxStats(); dbTxCount > totalTx || dbMaxBlock > blockHeight {
		if dbTxCount > totalTx {
			totalTx = dbTxCount
		}
		if dbMaxBlock > blockHeight {
			blockHeight = dbMaxBlock
		}
	}

	hospStats := repository.DefaultAuditRepository.GetHospStats()
	riskStats := repository.DefaultAuditRepository.GetRiskStats()
	trendList := repository.DefaultAuditRepository.GetThroughputTrends(7)

	tamperedCount := repository.DefaultMedicalRepository.CountIntegrityStatus("TAMPERED")
	verifiedCount := repository.DefaultMedicalRepository.CountAnchoredVerified()
	anchoredTotal := verifiedCount + tamperedCount
	passRate := 100.0
	if anchoredTotal > 0 {
		passRate = float64(verifiedCount) / float64(anchoredTotal) * 100.0
		if passRate < 0 {
			passRate = 0
		}
	}

	totalIntercepted := repository.DefaultAuditRepository.CountIntercepted()

	return map[string]interface{}{
		"total_records":          totalRecords,
		"total_emergencies":      totalEmergencies,
		"pending_audits":         pendingAudits,
		"total_logs":             totalLogs,
		"total_tx":               totalTx,
		"block_height":           blockHeight,
		"hosp_stats":             hospStats,
		"risk_stats":             riskStats,
		"throughput_trend":       trendList,
		"total_intercepted":      totalIntercepted,
		"tampered_count":         tamperedCount,
		"verified_count":         verifiedCount,
		"verification_pass_rate": passRate,
	}
}

// ListEmergencyEvents 查询紧急访问事件列表并完成批量名称组装、O(N log N) 突发频次滑窗初筛及角色脱敏。
func (s *SupervisorService) ListEmergencyEvents(status, role string, userID uint64) ([]model.EmergencyAccessEvent, error) {
	var patientFilterID uint64
	if role == "patient" {
		patientFilterID = userID
	}
	list, err := repository.DefaultEmergencyRepository.ListEventsByFilter(status, patientFilterID, 500)
	if err != nil {
		return nil, err
	}

	userIDSet := make([]uint64, 0, len(list)*2)
	recordIDSet := make([]uint64, 0, len(list))
	hospIDSet := make([]uint64, 0, len(list)*2)
	for i := range list {
		userIDSet = append(userIDSet, list[i].DoctorID, list[i].PatientID)
		if list[i].RecordID > 0 {
			recordIDSet = append(recordIDSet, list[i].RecordID)
		}
		if list[i].SourceHospitalID > 0 {
			hospIDSet = append(hospIDSet, list[i].SourceHospitalID)
		}
		if list[i].TargetHospitalID > 0 {
			hospIDSet = append(hospIDSet, list[i].TargetHospitalID)
		}
	}
	userMap := loadUsersBatchService(userIDSet)
	recMap := loadRecordsBatchService(recordIDSet)
	hospMap := loadHospitalsBatchService(hospIDSet)

	burstCountMap := computeEmergencyBurstCounts(list, role)

	for i := range list {
		if doc, ok := userMap[list[i].DoctorID]; ok {
			list[i].DoctorName = doc.RealName
		}
		if pat, ok := userMap[list[i].PatientID]; ok {
			list[i].PatientName = pat.RealName
		}
		if rec, ok := recMap[list[i].RecordID]; ok {
			list[i].RecordNo = rec.RecordNo
		}
		if h1, ok := hospMap[list[i].SourceHospitalID]; ok {
			list[i].SourceHospitalName = h1.Name
		}
		if h2, ok := hospMap[list[i].TargetHospitalID]; ok {
			list[i].TargetHospitalName = h2.Name
		}

		if role != "patient" {
			code, desc := DefaultEmergencyService.EvaluateRulePreScreenWithCount(&list[i], burstCountMap[i])
			list[i].RulePreScreen = code
			list[i].RulePreScreenDesc = desc

			if list[i].PatientFeedback == "OBJECTED" {
				list[i].AuditComparisonSummary = DefaultEmergencyService.GenerateAuditComparisonSummary(&list[i])
			}
		}
		if role == "admin" {
			list[i].Description = "【系统运维治理视角已隐藏临床急救描述】"
			if strings.TrimSpace(list[i].PatientComment) != "" {
				list[i].PatientComment = "【系统运维治理视角已隐藏患者临床申诉】"
			}
			list[i].AuditComparisonSummary = ""
			list[i].PatientName = maskPatientNameForGovernance(list[i].PatientName)
		}
	}
	return list, nil
}

func computeEmergencyBurstCounts(list []model.EmergencyAccessEvent, role string) map[int]int64 {
	burstCountMap := make(map[int]int64, len(list))
	if role == "patient" || len(list) == 0 {
		return burstCountMap
	}
	docIDSeen := make(map[uint64]bool)
	docIDs := make([]uint64, 0)
	minTime := list[0].CreatedAt
	maxTime := list[0].CreatedAt
	for i := range list {
		if !docIDSeen[list[i].DoctorID] {
			docIDSeen[list[i].DoctorID] = true
			docIDs = append(docIDs, list[i].DoctorID)
		}
		if list[i].CreatedAt.Before(minTime) {
			minTime = list[i].CreatedAt
		}
		if list[i].CreatedAt.After(maxTime) {
			maxTime = list[i].CreatedAt
		}
	}
	burstSource := list
	if fullWin, wErr := repository.DefaultEmergencyRepository.ListEventsForBurstWindow(docIDs, minTime.Add(-1*time.Hour), maxTime); wErr == nil && len(fullWin) > 0 {
		burstSource = fullWin
	}
	burstKey := func(ev *model.EmergencyAccessEvent) string {
		if ev.BatchNo != "" {
			return "B:" + ev.BatchNo
		}
		return "E:" + ev.EventNo
	}
	srcByDoc := make(map[uint64][]model.EmergencyAccessEvent)
	for i := range burstSource {
		ev := burstSource[i]
		srcByDoc[ev.DoctorID] = append(srcByDoc[ev.DoctorID], ev)
	}
	for docID := range srcByDoc {
		evs := srcByDoc[docID]
		sort.Slice(evs, func(a, b int) bool {
			return evs[a].CreatedAt.Before(evs[b].CreatedAt)
		})
		srcByDoc[docID] = evs
	}
	targetByDoc := make(map[uint64][]int)
	for i := range list {
		targetByDoc[list[i].DoctorID] = append(targetByDoc[list[i].DoctorID], i)
	}
	for docID, indices := range targetByDoc {
		sort.Slice(indices, func(a, b int) bool {
			return list[indices[a]].CreatedAt.Before(list[indices[b]].CreatedAt)
		})
		evs := srcByDoc[docID]
		left := 0
		upper := 0
		windowKeyCounts := make(map[string]int)
		for _, idx := range indices {
			curTime := list[idx].CreatedAt
			windowStart := curTime.Add(-1 * time.Hour)
			for upper < len(evs) && !evs[upper].CreatedAt.After(curTime) {
				k := burstKey(&evs[upper])
				windowKeyCounts[k]++
				upper++
			}
			for left < upper && evs[left].CreatedAt.Before(windowStart) {
				k := burstKey(&evs[left])
				windowKeyCounts[k]--
				if windowKeyCounts[k] <= 0 {
					delete(windowKeyCounts, k)
				}
				left++
			}
			burstCountMap[idx] = int64(len(windowKeyCounts))
		}
	}
	return burstCountMap
}

// ListAuditLogsParams 审计日志查询参数
type ListAuditLogsParams struct {
	OpType        string
	RiskLevel     string
	Keyword       string
	HasPagination bool
	Page          int
	PageSize      int
	CallerID      uint64
	CallerRole    string
}

// ListAuditLogs 查询审计日志（患者视角自动执行全生命周期数据隔离）。
func (s *SupervisorService) ListAuditLogs(p ListAuditLogsParams) ([]model.AuditLog, int64, int, int, error) {
	var filter *repository.PatientAuditFilter
	if p.CallerRole == "patient" {
		pat, _ := repository.DefaultUserRepository.FindByID(p.CallerID)
		userNo := ""
		if pat != nil {
			userNo = pat.UserNo
		}

		recordNos, recordIDs := repository.DefaultMedicalRepository.GetPatientRecordIdentifiers(p.CallerID)
		authNos := repository.DefaultAuthPolicyRepository.GetPatientAuthNos(p.CallerID)
		eventNos := repository.DefaultEmergencyRepository.GetPatientEventNos(p.CallerID)
		requestNos := repository.DefaultAuthPolicyRepository.GetPatientRequestNos(p.CallerID)

		var recIdStrs []string
		for _, rid := range recordIDs {
			recIdStrs = append(recIdStrs, fmt.Sprintf("%d", rid), fmt.Sprintf("REC_%d", rid))
		}
		allRecordTargets := append(recordNos, recIdStrs...)
		if len(allRecordTargets) == 0 {
			allRecordTargets = []string{"__EMPTY__"}
		}
		if len(authNos) == 0 {
			authNos = []string{"__EMPTY__"}
		}
		if len(eventNos) == 0 {
			eventNos = []string{"__EMPTY__"}
		}
		if len(requestNos) == 0 {
			requestNos = []string{"__EMPTY__"}
		}

		filter = &repository.PatientAuditFilter{
			PatientID:     p.CallerID,
			UserNo:        userNo,
			RecordTargets: allRecordTargets,
			AuthNos:       authNos,
			EventNos:      eventNos,
			RequestNos:    requestNos,
		}
	}

	var list []model.AuditLog
	var total int64
	page := p.Page
	pageSize := p.PageSize
	var err error

	if p.HasPagination {
		if page < 1 {
			page = 1
		}
		if pageSize <= 0 {
			pageSize = 20
		} else if pageSize > 200 {
			pageSize = 200
		}
		list, total, err = repository.DefaultAuditRepository.ListAuditLogsPaged(p.OpType, p.RiskLevel, p.Keyword, filter, page, pageSize)
	} else if p.Keyword != "" {
		list, total, err = repository.DefaultAuditRepository.ListAuditLogsPaged(p.OpType, p.RiskLevel, p.Keyword, filter, 1, 100)
	} else {
		list, err = repository.DefaultAuditRepository.ListAuditLogsWithFilter(p.OpType, p.RiskLevel, filter, 100)
	}
	if err != nil {
		return nil, 0, page, pageSize, err
	}

	if len(list) > 0 {
		userIDs := make([]uint64, 0, len(list))
		hospIDs := make([]uint64, 0, len(list))
		for _, item := range list {
			if item.UserID > 0 {
				userIDs = append(userIDs, item.UserID)
			}
			if item.HospitalID > 0 {
				hospIDs = append(hospIDs, item.HospitalID)
			}
		}
		userMap := loadUsersBatchService(userIDs)
		hospMap := loadHospitalsBatchService(hospIDs)
		for i := range list {
			if u, ok := userMap[list[i].UserID]; ok {
				list[i].UserName = u.RealName
			}
			if h, ok := hospMap[list[i].HospitalID]; ok {
				list[i].HospitalName = h.Name
			}
		}
	}

	return list, total, page, pageSize, nil
}

// VerifyRecordForActor 执行带 IDOR 权限核验与角色脱敏的防篡改存证验真。
func (s *SupervisorService) VerifyRecordForActor(recordID, callerID uint64, callerRole, source, clientIP, userAgent string) (*VerificationResult, error) {
	recPtr, recErr := repository.DefaultMedicalRepository.FindRecordByID(recordID)
	if recErr != nil || recPtr == nil {
		return nil, newServiceError(404, "病历不存在")
	}
	rec := *recPtr

	if callerRole == "patient" && rec.PatientID != callerID {
		DefaultAuditService.LogDetailed(AuditEntry{
			UserID:        callerID,
			OperationType: "VERIFY_RECORD",
			TargetType:    "RECORD",
			TargetID:      fmt.Sprintf("%d", recordID),
			Result:        "INTERCEPTED",
			RiskLevel:     "HIGH",
			Reason:        "患者尝试核验他人病历 (IDOR 越权探测)，已被零信任网关拦截",
			IPAddress:     clientIP,
			UserAgent:     userAgent,
		})
		return nil, newServiceError(403, "权限拦截：您只能核验本人名下的病历存证")
	}
	if callerRole == "doctor" {
		decision, evalErr := DefaultAccessEngine.Evaluate(AccessRequest{
			UserID:      callerID,
			Role:        "doctor",
			PatientID:   rec.PatientID,
			RecordID:    recordID,
			Action:      "READ",
			Purpose:     "VERIFY_RECORD",
			Source:      source,
			IPAddress:   clientIP,
			UserAgent:   userAgent,
			IsEmergency: false,
		})
		if evalErr != nil || decision == nil || !decision.Allowed {
			DefaultAuditService.LogDetailed(AuditEntry{
				UserID:        callerID,
				OperationType: "VERIFY_RECORD",
				TargetType:    "RECORD",
				TargetID:      fmt.Sprintf("%d", recordID),
				HospitalID:    rec.HospitalID,
				Result:        "INTERCEPTED",
				RiskLevel:     "HIGH",
				Reason:        "医生跨院越权核验未授权病历 (IDOR 探测)，已被统一权限引擎拦截",
				IPAddress:     clientIP,
				UserAgent:     userAgent,
			})
			return nil, newServiceError(403, "权限拦截：您未获得该病历的跨院授权或诊疗关系，禁止核验他人医院病历存证")
		}
	}

	res, err := DefaultVerificationService.VerifyByActor(recordID, callerID, clientIP)
	if err != nil {
		return nil, newServiceError(400, err.Error())
	}
	if res != nil && (callerRole == "patient" || callerRole == "admin") {
		res.RawAsset = nil
	}
	return res, nil
}

// GetAccessHeatmapMatrix 返回近 7 天 × 24 小时调阅行为热力分布。
func (s *SupervisorService) GetAccessHeatmapMatrix() interface{} {
	return repository.DefaultAuditRepository.GetAccessHeatmapMatrix()
}

// GetHospitalFlows 返回机构间数据流向矩阵。
func (s *SupervisorService) GetHospitalFlows() interface{} {
	return repository.DefaultAuditRepository.GetHospitalFlows()
}

// GetAuthFunnelStats 返回授权闭环漏斗统计。
func (s *SupervisorService) GetAuthFunnelStats() (total, handled, approved, active int64) {
	return repository.DefaultAuditRepository.GetAuthFunnelStats()
}

// ListBlockchainTransactions 查询区块链存证交易流水。
func (s *SupervisorService) ListBlockchainTransactions(businessType, txID, status string, offset, pageSize int) ([]model.BlockchainTransaction, int64, error) {
	return repository.DefaultAuditRepository.ListBlockchainTransactions(businessType, txID, status, offset, pageSize)
}
