package controller

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

type SupervisorController struct{}

var DefaultSupervisorController = &SupervisorController{}

func (ctrl *SupervisorController) Overview(c *gin.Context) {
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

	// 1. 统计不同机构病历占比
	hospStats := repository.DefaultAuditRepository.GetHospStats()

	// 2. 统计风险等级分布
	riskStats := repository.DefaultAuditRepository.GetRiskStats()

	// 3. 统计近7天全局流转量与风险拦截走势 (ECharts 折线/柱状图数据源)
	trendList := repository.DefaultAuditRepository.GetThroughputTrends(7)

	// 4. 统计防篡改核验通过率与拦截总量 (SUP-09: 仅统计已锚定上链记录，不将未归档病历虚报为已验真)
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

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "查询成功",
		Data: gin.H{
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
		},
	})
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

func (ctrl *SupervisorController) ListEmergencyEvents(c *gin.Context) {
	status := c.Query("status")
	role := c.GetString("role")
	userID := c.GetUint64("user_id")
	var patientFilterID uint64
	if role == "patient" {
		patientFilterID = userID
	}
	list, err := repository.DefaultEmergencyRepository.ListEventsByFilter(status, patientFilterID, 500)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "查询紧急访问事件失败: " + err.Error()})
		return
	}

	// WP-13: 先单遍收集外键 ID，再批量 WHERE id IN 查询，内存组装展示字段 (消除 N+1)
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
	userMap := loadUsersBatch(userIDSet)
	recMap := loadRecordsBatch(recordIDSet)
	hospMap := loadHospitalsBatch(hospIDSet)

	// Batch 2 + DOC-11: 基于未经过 status 过滤的全量窗口事件按医生分组滑窗，在 O(N log N) 内计算每位医生在 [t-1h, t] 窗口期内的去重破窗突发次数
	// 同批次 batch_no（或独立单次的 event_no）计为 1 次，防止单次抢救解锁同一患者 N 份病历误触发 >8 次高频告警
	burstCountMap := make(map[int]int64, len(list))
	if role != "patient" && len(list) > 0 {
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
	}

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

		// 第一道关卡：Go 纯代码客观合理性初筛；SUP-09: 对患者角色隐藏内部监管风控与惩戒建议，且仅在患者真实异议时生成争议对比摘要
		if role != "patient" {
			code, desc := service.DefaultEmergencyService.EvaluateRulePreScreenWithCount(&list[i], burstCountMap[i])
			list[i].RulePreScreen = code
			list[i].RulePreScreenDesc = desc

			if list[i].PatientFeedback == "OBJECTED" {
				list[i].AuditComparisonSummary = service.DefaultEmergencyService.GenerateAuditComparisonSummary(&list[i])
			}
		}
		// admin 运维治理视角隔离患者临床急救叙述与完整姓名
		if role == "admin" {
			list[i].Description = "【系统运维治理视角已隐藏临床急救描述】"
			if strings.TrimSpace(list[i].PatientComment) != "" {
				list[i].PatientComment = "【系统运维治理视角已隐藏患者临床申诉】"
			}
			list[i].AuditComparisonSummary = ""
			list[i].PatientName = maskPatientNameForGovernance(list[i].PatientName)
		}
	}

	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: list})
}

type AuditEmergencyRequest struct {
	AuditStatus  string `json:"audit_status"`
	Decision     string `json:"decision"`
	AuditComment string `json:"audit_comment"`
	Comment      string `json:"comment"`
	Punishment   string `json:"punishment"` // NORMAL, RESTRICTED, DISABLED
}

func (ctrl *SupervisorController) AuditEmergencyEvent(c *gin.Context) {
	supervisorID := c.GetUint64("user_id")
	eventNo := c.Param("event_no")

	var req AuditEmergencyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误: " + err.Error()})
		return
	}

	status := req.AuditStatus
	if status == "" {
		status = req.Decision
	}
	comment := req.AuditComment
	if comment == "" {
		comment = req.Comment
	}
	if status == "" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "缺少审核裁决状态 (audit_status 或 decision)"})
		return
	}

	punishment := req.Punishment
	if punishment == "" && status == "CLOSED_VIOLATION" {
		punishment = "RESTRICTED"
	}

	if err := service.DefaultEmergencyService.AuditEvent(supervisorID, eventNo, status, comment, punishment, c.ClientIP()); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: err.Error()})
		return
	}

	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "审核裁决与处置已固化生效"})
}

func (ctrl *SupervisorController) ListAuditLogs(c *gin.Context) {
	opType := c.Query("operation_type")
	riskLevel := c.Query("risk_level")
	keyword := strings.TrimSpace(c.Query("keyword"))
	pageStr := strings.TrimSpace(c.Query("page"))
	pageSizeStr := strings.TrimSpace(c.Query("page_size"))
	hasPagination := pageStr != "" || pageSizeStr != ""
	currentUserID := c.GetUint64("user_id")
	role := c.GetString("role")

	var filter *repository.PatientAuditFilter
	// 患者角色数据隔离: 仅允许调阅涉及本人的访问痕迹与全生命周期追踪 ("谁访问过我的数据")
	if role == "patient" {
		pat, _ := repository.DefaultUserRepository.FindByID(currentUserID)
		userNo := ""
		if pat != nil {
			userNo = pat.UserNo
		}

		recordNos, recordIDs := repository.DefaultMedicalRepository.GetPatientRecordIdentifiers(currentUserID)
		authNos := repository.DefaultAuthPolicyRepository.GetPatientAuthNos(currentUserID)
		eventNos := repository.DefaultEmergencyRepository.GetPatientEventNos(currentUserID)
		requestNos := repository.DefaultAuthPolicyRepository.GetPatientRequestNos(currentUserID)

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
			PatientID:     currentUserID,
			UserNo:        userNo,
			RecordTargets: allRecordTargets,
			AuthNos:       authNos,
			EventNos:      eventNos,
			RequestNos:    requestNos,
		}
	}

	var list []model.AuditLog
	var total int64
	var page, pageSize int
	var err error
	if hasPagination {
		page, _ = strconv.Atoi(pageStr)
		if page < 1 {
			page = 1
		}
		pageSize, _ = strconv.Atoi(pageSizeStr)
		if pageSize <= 0 {
			pageSize = 20
		} else if pageSize > 200 {
			pageSize = 200
		}
		list, total, err = repository.DefaultAuditRepository.ListAuditLogsPaged(opType, riskLevel, keyword, filter, page, pageSize)
	} else if keyword != "" {
		list, total, err = repository.DefaultAuditRepository.ListAuditLogsPaged(opType, riskLevel, keyword, filter, 1, 100)
	} else {
		list, err = repository.DefaultAuditRepository.ListAuditLogsWithFilter(opType, riskLevel, filter, 100)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "查询审计日志失败: " + err.Error()})
		return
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

		userMap := loadUsersBatch(userIDs)
		hospMap := loadHospitalsBatch(hospIDs)

		for i := range list {
			if u, ok := userMap[list[i].UserID]; ok {
				list[i].UserName = u.RealName
			}
			if h, ok := hospMap[list[i].HospitalID]; ok {
				list[i].HospitalName = h.Name
			}
		}
	}

	if hasPagination {
		c.JSON(http.StatusOK, model.Response{
			Code:    200,
			Message: "查询成功",
			Data: gin.H{
				"list":      list,
				"total":     total,
				"page":      page,
				"page_size": pageSize,
			},
		})
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: list})
}

func (ctrl *SupervisorController) VerifyRecord(c *gin.Context) {
	recordID, err := strconv.ParseUint(c.Param("record_id"), 10, 64)
	if err != nil || recordID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的病历 ID"})
		return
	}
	callerID := c.GetUint64("user_id")
	callerRole := c.GetString("role")

	// WP-02: IDOR 防护——先取病历归属，按角色做行级所有权校验
	recPtr, recErr := repository.DefaultMedicalRepository.FindRecordByID(recordID)
	if recErr != nil || recPtr == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "病历不存在"})
		return
	}
	rec := *recPtr

	if callerRole == "patient" && rec.PatientID != callerID {
		service.DefaultAuditService.LogDetailed(service.AuditEntry{
			UserID:        callerID,
			OperationType: "VERIFY_RECORD",
			TargetType:    "RECORD",
			TargetID:      fmt.Sprintf("%d", recordID),
			Result:        "INTERCEPTED",
			RiskLevel:     "HIGH",
			Reason:        "患者尝试核验他人病历 (IDOR 越权探测)，已被零信任网关拦截",
			IPAddress:     c.ClientIP(),
			UserAgent:     c.Request.UserAgent(),
		})
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限拦截：您只能核验本人名下的病历存证"})
		return
	}
	if callerRole == "doctor" {
		decision, evalErr := service.DefaultAccessEngine.Evaluate(service.AccessRequest{
			UserID:      callerID,
			Role:        "doctor",
			PatientID:   rec.PatientID,
			RecordID:    recordID,
			Action:      "READ",
			Purpose:     "VERIFY_RECORD",
			Source:      c.GetHeader("X-Source"),
			IPAddress:   c.ClientIP(),
			UserAgent:   c.Request.UserAgent(),
			IsEmergency: false,
		})
		if evalErr != nil || decision == nil || !decision.Allowed {
			service.DefaultAuditService.LogDetailed(service.AuditEntry{
				UserID:        callerID,
				OperationType: "VERIFY_RECORD",
				TargetType:    "RECORD",
				TargetID:      fmt.Sprintf("%d", recordID),
				HospitalID:    rec.HospitalID,
				Result:        "INTERCEPTED",
				RiskLevel:     "HIGH",
				Reason:        "医生跨院越权核验未授权病历 (IDOR 探测)，已被统一权限引擎拦截",
				IPAddress:     c.ClientIP(),
				UserAgent:     c.Request.UserAgent(),
			})
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限拦截：您未获得该病历的跨院授权或诊疗关系，禁止核验他人医院病历存证"})
			return
		}
	}

	res, err := service.DefaultVerificationService.VerifyByActor(recordID, callerID, c.ClientIP())
	if err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: err.Error()})
		return
	}

	// WP-02: patient/admin 角色脱敏内部链上原始资产 (含 MSP/creator 等内部标识)，防内部信息泄露
	if res != nil && (callerRole == "patient" || callerRole == "admin") {
		res.RawAsset = nil
	}

	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "防篡改核验完成", Data: res})
}

// SimulateTamper 真实触发数据库篡改演练 (答辩核心演示亮点，生产环境强制禁用)
func (ctrl *SupervisorController) SimulateTamper(c *gin.Context) {
	if config.AppConfig.IsProduction() {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "安全拦截：生产环境已禁用数据库篡改演练接口"})
		return
	}
	// WP-02: 纵深防御——即使路由中间件被绕过，控制器层仍强制 supervisor-only
	if c.GetString("role") != "supervisor" {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限拦截：篡改演练仅限监管人员 (supervisor) 角色执行"})
		return
	}
	recordID, err := strconv.ParseUint(c.Param("record_id"), 10, 64)
	if err != nil || recordID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的病历 ID"})
		return
	}
	res, err := service.DefaultVerificationService.SimulateTamperByActor(recordID, c.GetUint64("user_id"), c.ClientIP())
	if err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: err.Error()})
		return
	}
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "【演示警报】数据恶意篡改演练已触发！系统动态验真检测到哈希不匹配，已亮起红标报警！",
		Data:    res,
	})
}

// RestoreTamperedRecord 一键恢复真实病历数据（生产环境强制禁用）
func (ctrl *SupervisorController) RestoreTamperedRecord(c *gin.Context) {
	if config.AppConfig.IsProduction() {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "安全拦截：生产环境已禁用篡改演练恢复接口"})
		return
	}
	// WP-02: 纵深防御——恢复操作同样仅限 supervisor
	if c.GetString("role") != "supervisor" {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限拦截：数据恢复仅限监管人员 (supervisor) 角色执行"})
		return
	}
	recordID, err := strconv.ParseUint(c.Param("record_id"), 10, 64)
	if err != nil || recordID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的病历 ID"})
		return
	}
	res, err := service.DefaultVerificationService.RestoreTamperedRecordByActor(recordID, c.GetUint64("user_id"), c.ClientIP())
	if err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: err.Error()})
		return
	}
	msg := "数据已成功一键恢复！重新计算哈希与 Fabric 链上指纹恢复一致，绿标通过！"
	if res != nil && !res.Verified {
		msg = "已尝试恢复基准字段，但复验仍未通过（可能存在外部工具篡改其他字段或附件），请核查详情"
	}
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: msg,
		Data:    res,
	})
}

type LiftDoctorRestrictionDTO struct {
	DoctorID uint64 `json:"doctor_id" binding:"required"`
	Comment  string `json:"comment"`
}

// LiftDoctorRestriction 监管人员一键解除医生受限惩戒
func (ctrl *SupervisorController) LiftDoctorRestriction(c *gin.Context) {
	supervisorID := c.GetUint64("user_id")
	var req LiftDoctorRestrictionDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误: " + err.Error()})
		return
	}

	if err := service.DefaultEmergencyService.LiftDoctorRestriction(supervisorID, req.DoctorID, req.Comment, c.ClientIP()); err != nil {
		if errors.Is(err, service.ErrInvalidRestrictionTarget) {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: err.Error()})
		return
	}

	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "已成功解除该医生的权限限制，状态恢复为 NORMAL 正常"})
}

// AccessHeatmap 统计近7天×24小时的全网调阅行为热力图矩阵
func (ctrl *SupervisorController) AccessHeatmap(c *gin.Context) {
	result := repository.DefaultAuditRepository.GetAccessHeatmapMatrix()

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "获取全网调阅行为时空热力分布成功",
		Data:    result,
	})
}

// HospitalFlow 统计机构间跨院医疗数据共享流向矩阵 (供 Sankey 桑基图)
func (ctrl *SupervisorController) HospitalFlow(c *gin.Context) {
	flows := repository.DefaultAuditRepository.GetHospitalFlows()

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "获取跨机构数据流向图数据成功",
		Data:    flows,
	})
}

// AuthFunnel 统计患者自主知情授权闭环漏斗数据
func (ctrl *SupervisorController) AuthFunnel(c *gin.Context) {
	totalRequests, handledRequests, approvedRequests, activeAuths := repository.DefaultAuditRepository.GetAuthFunnelStats()

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "获取授权闭环转化漏斗数据成功",
		Data: gin.H{
			"total":    totalRequests,
			"handled":  handledRequests,
			"approved": approvedRequests,
			"active":   activeAuths,
		},
	})
}

// ListBlockchainTransactions 获取区块链浏览器存证交易列表 (支撑监管端区块链浏览器真实流水)
func (ctrl *SupervisorController) ListBlockchainTransactions(c *gin.Context) {
	page, pageSize, offset := parsePagination(c, 20)

	businessType := c.Query("business_type")
	txID := c.Query("tx_id")
	status := c.Query("status")

	list, total, err := repository.DefaultAuditRepository.ListBlockchainTransactions(businessType, txID, status, offset, pageSize)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "查询区块链存证交易流水失败，请稍后重试"})
		return
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "获取区块链浏览器存证交易流水成功",
		Data: gin.H{
			"total":     total,
			"page":      page,
			"page_size": pageSize,
			"list":      list,
		},
	})
}
