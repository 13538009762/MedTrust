package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
)

// FindPatientRecordForPolicy 查询患者本人名下的病历（供控制器薄层校验归属）。
func (s *AccessPolicyService) FindPatientRecordForPolicy(recordID, patientID uint64) (*model.MedicalRecord, error) {
	return repository.DefaultMedicalRepository.FindPatientRecord(recordID, patientID)
}

// CreateAuthInput 患者自主创建授权策略入参
type CreateAuthInput struct {
	PatientID      uint64
	AuthTargetType string
	AuthTargetID   uint64
	ScopeType      string
	RecordID       uint64
	StartTime      time.Time
	EndTime        time.Time
	Days           int
	ClientIP       string
}

// CreateAuthorization 统一处理单份/全局授权策略创建、隐私锁委托、DB 先行落库及链上存证回填。
func (s *AccessPolicyService) CreateAuthorization(ctx context.Context, req CreateAuthInput) (*model.Authorization, string, error) {
	patientID := req.PatientID
	if req.AuthTargetType != "DOCTOR" && req.AuthTargetType != "HOSPITAL" && req.AuthTargetType != "ALL_DOCTORS" && req.AuthTargetType != "PRIVATE" {
		return nil, "", newServiceError(400, "授权目标类型无效，仅支持 DOCTOR, HOSPITAL, ALL_DOCTORS, PRIVATE")
	}
	if req.ScopeType != "ALL" && req.ScopeType != "SINGLE" {
		return nil, "", newServiceError(400, "授权范围无效，仅支持 ALL 或 SINGLE")
	}
	if req.AuthTargetType == "PRIVATE" && req.ScopeType == "ALL" {
		return nil, "", newServiceError(400, "隐私锁定 (PRIVATE) 仅支持针对单份病历 (SINGLE) 设置，全局私密请使用批量共享策略接口")
	}
	if req.AuthTargetType != "ALL_DOCTORS" && req.AuthTargetType != "PRIVATE" && req.AuthTargetID == 0 {
		return nil, "", newServiceError(400, "请选择具体的授权目标医生或医疗机构")
	}

	if req.AuthTargetType == "DOCTOR" {
		doc, docErr := repository.DefaultUserRepository.FindByID(req.AuthTargetID)
		if docErr != nil || doc == nil {
			return nil, "", newServiceError(400, "目标医生不存在")
		}
		if doc.Role != "doctor" || IsTechAccount(*doc) {
			return nil, "", newServiceError(400, "授权目标必须是临床执业医生账号")
		}
		if doc.Status != "NORMAL" {
			return nil, "", newServiceError(400, "目标医生当前处于受限或停用状态，暂不支持新增授权")
		}
		if doc.HospitalID > 0 {
			hosp, hospErr := repository.DefaultUserRepository.FindHospitalByID(doc.HospitalID)
			if hospErr != nil || hosp == nil || hosp.Status == 0 {
				return nil, "", newServiceError(400, "目标医生所属医疗机构已停用，暂不支持新增授权")
			}
		}
	} else if req.AuthTargetType == "HOSPITAL" {
		hosp, hospErr := repository.DefaultUserRepository.FindHospitalByID(req.AuthTargetID)
		if hospErr != nil || hosp == nil {
			return nil, "", newServiceError(400, "目标医疗机构不存在")
		}
		if hosp.Status == 0 {
			return nil, "", newServiceError(400, "目标医疗机构已停用，暂不支持新增授权")
		}
	}

	var targetRec *model.MedicalRecord
	if req.ScopeType == "ALL" {
		if req.RecordID != 0 {
			DefaultAuditService.Log(patientID, "AUTHORIZE_DENIED", "RECORD", fmt.Sprintf("%d", req.RecordID), 0, "INTERCEPTED", "HIGH", req.ClientIP)
			return nil, "", newServiceError(400, "全局授权 (ALL) 不可指定具体病历 record_id，请移除 record_id 或切换为单份病历授权 (SINGLE)")
		}
		req.RecordID = 0
	} else {
		if req.RecordID == 0 {
			return nil, "", newServiceError(400, "指定单份病历授权时必须选择具体病历")
		}
		rec, findErr := repository.DefaultMedicalRepository.FindRecordByID(req.RecordID)
		if findErr != nil || rec == nil {
			return nil, "", newServiceError(404, "目标病历不存在")
		}
		if rec.PatientID != patientID {
			DefaultAuditService.Log(patientID, "AUTHORIZE_DENIED", "RECORD", rec.RecordNo, rec.HospitalID, "INTERCEPTED", "HIGH", req.ClientIP)
			return nil, "", newServiceError(403, "越权拦截：无权针对非本人名下的病历建立授权策略")
		}
		targetRec = rec
	}

	if req.AuthTargetType == "PRIVATE" {
		res, pErr := s.SetRecordAccessPolicy(ctx, patientID, targetRec, SetRecordAccessPolicyInput{
			RecordID:   req.RecordID,
			PolicyType: "PRIVATE",
		})
		if pErr != nil {
			return nil, "", pErr
		}
		auditID := fmt.Sprintf("%d", req.RecordID)
		if targetRec != nil && targetRec.RecordNo != "" {
			auditID = targetRec.RecordNo
		}
		DefaultAuditService.Log(patientID, res.AuditOp, "RECORD", auditID, 0, "SUCCESS", "LOW", req.ClientIP)
		return res.Auth, res.Message, nil
	}

	now := time.Now()
	if req.Days < 0 {
		return nil, "", newServiceError(400, "授权有效天数不能为负数")
	}
	if req.Days > 0 {
		if req.Days > MaxAuthDays {
			return nil, "", newServiceError(400, fmt.Sprintf("授权有效天数超过上限（最多 %d 天），请缩短授权窗口", MaxAuthDays))
		}
		req.StartTime = now
		req.EndTime = req.StartTime.Add(time.Duration(req.Days) * 24 * time.Hour)
	} else {
		if req.StartTime.IsZero() {
			req.StartTime = now
		}
		if req.EndTime.IsZero() {
			req.EndTime = now.Add(time.Duration(MaxAuthDays) * 24 * time.Hour)
		}
	}
	if !req.EndTime.After(req.StartTime) || !req.EndTime.After(now) {
		return nil, "", newServiceError(400, "授权截止时间必须晚于开始时间和当前时间")
	}
	maxWindow := time.Duration(MaxAuthDays)*24*time.Hour + 60*time.Second
	if req.EndTime.Sub(now) > maxWindow {
		return nil, "", newServiceError(400, fmt.Sprintf("授权截止时间超过上限（自现在起最多 %d 天），请缩短授权窗口", MaxAuthDays))
	}

	randBytes := make([]byte, 3)
	_, _ = rand.Read(randBytes)
	authNo := fmt.Sprintf("AUTH%s%s", time.Now().Format("20060102"), hex.EncodeToString(randBytes))

	auth := model.Authorization{
		AuthNo:         authNo,
		PatientID:      patientID,
		AuthTargetType: req.AuthTargetType,
		AuthTargetID:   req.AuthTargetID,
		ScopeType:      req.ScopeType,
		RecordID:       req.RecordID,
		StartTime:      req.StartTime,
		EndTime:        req.EndTime,
		Status:         "ACTIVE",
		CreatedAt:      time.Now(),
	}
	if err := repository.DefaultAuthPolicyRepository.CreateAuthorization(&auth); err != nil {
		return nil, "", newServiceError(500, "授权策略写入数据库失败")
	}

	txID, _, chainErr := CommitAssetWithCompensation("AUTHORIZATION", authNo, map[string]interface{}{
		"auth_no":     authNo,
		"patient_id":  patientID,
		"target_type": req.AuthTargetType,
		"target_id":   req.AuthTargetID,
		"scope":       req.ScopeType,
		"record_id":   req.RecordID,
		"status":      "ACTIVE",
		"expire_time": req.EndTime.Format(time.RFC3339),
		"timestamp":   time.Now().Format(time.RFC3339),
	})
	respMsg := "授权策略建立并上链成功"
	if chainErr != nil {
		auth.ChainPending = true
		respMsg = "授权策略已生效落库，链上存证已进入后台补偿队列待确认"
		AuditChainAnchoringPending(patientID, "GRANT_AUTH", "AUTH", authNo, 0, chainErr)
	} else if txID != "" {
		auth.FabricTxID = txID
		_ = repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(auth.ID, map[string]interface{}{
			"fabric_tx_id": txID,
			"updated_at":   time.Now(),
		})
	}
	DefaultAuditService.Log(patientID, "AUTHORIZE", "AUTH", authNo, 0, "SUCCESS", "LOW", req.ClientIP)
	return &auth, respMsg, nil
}

// ListAuthorizationsForCaller 按角色行级租户过滤并脱敏返回授权策略列表。
func (s *AccessPolicyService) ListAuthorizationsForCaller(callerID uint64, role, rawStatus string) ([]model.Authorization, error) {
	statusFilter := strings.ToUpper(strings.TrimSpace(rawStatus))

	var list []model.Authorization
	var callerDoc *model.User
	var listErr error
	switch role {
	case "patient":
		rawList, err := repository.DefaultAuthPolicyRepository.ListAuthorizations(callerID, statusFilter)
		if err != nil {
			listErr = err
			break
		}
		list = make([]model.Authorization, 0, len(rawList))
		for _, item := range rawList {
			if item.AuthTargetType == "PRIVATE" {
				continue
			}
			list = append(list, item)
		}
	case "doctor":
		doc, dErr := repository.DefaultUserRepository.FindByID(callerID)
		if dErr != nil || doc == nil || doc.Role != "doctor" || IsTechAccount(*doc) {
			return nil, newServiceError(403, "权限拦截：仅临床执业医生可查询授出给本人或本院的授权策略")
		}
		callerDoc = doc
		list, listErr = repository.DefaultAuthPolicyRepository.ListAuthorizationsForDoctor(callerID, doc.HospitalID, statusFilter)
	case "supervisor":
		list, listErr = repository.DefaultAuthPolicyRepository.ListAuthorizations(0, statusFilter)
	default:
		return nil, newServiceError(403, "权限拦截：系统管理员按临床隐私隔离原则禁止调阅患者授权策略")
	}
	if listErr != nil {
		return nil, newServiceError(500, "查询授权策略失败，请稍后重试")
	}

	docIDs := make([]uint64, 0, len(list))
	hospIDs := make([]uint64, 0, len(list)+1)
	if callerDoc != nil && callerDoc.HospitalID > 0 {
		hospIDs = append(hospIDs, callerDoc.HospitalID)
	}
	recIDs := make([]uint64, 0, len(list))
	for _, a := range list {
		if a.AuthTargetType == "DOCTOR" && a.AuthTargetID > 0 {
			docIDs = append(docIDs, a.AuthTargetID)
		} else if a.AuthTargetType == "HOSPITAL" && a.AuthTargetID > 0 {
			hospIDs = append(hospIDs, a.AuthTargetID)
		}
		if a.RecordID > 0 {
			recIDs = append(recIDs, a.RecordID)
		}
	}

	docMap := loadUsersBatchService(docIDs)
	recMap := loadRecordsBatchService(recIDs)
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
		switch list[i].AuthTargetType {
		case "ALL_DOCTORS":
			list[i].TargetName = "全体执业医生 (全网公开)"
		case "DOCTOR":
			if doc, ok := docMap[list[i].AuthTargetID]; ok {
				hospSuffix := ""
				if hosp, hOk := hospMap[doc.HospitalID]; hOk && hosp.Name != "" {
					hospSuffix = " (" + hosp.Name + ")"
				}
				list[i].TargetName = doc.RealName + " 医生" + hospSuffix
			}
		case "HOSPITAL":
			if hosp, ok := hospMap[list[i].AuthTargetID]; ok {
				list[i].TargetName = hosp.Name
			}
		case "PRIVATE":
			list[i].TargetName = "仅本人可见 (隐私锁)"
		}

		if list[i].RecordID > 0 {
			if rec, ok := recMap[list[i].RecordID]; ok && rec.PatientID == list[i].PatientID && (role != "patient" || rec.PatientID == callerID) {
				list[i].RecordNo = rec.RecordNo
				list[i].RecordDiagnosis = rec.Diagnosis
				list[i].RecordDepartment = rec.DepartmentName
				if hosp, ok := hospMap[rec.HospitalID]; ok {
					list[i].RecordHospitalName = hosp.Name
				}
			}
		}
	}

	if role == "supervisor" {
		for i := range list {
			if list[i].RecordDiagnosis != "" {
				list[i].RecordDiagnosis = "*** [监管脱敏] ***"
			}
		}
	} else if role == "doctor" {
		now := time.Now()
		docRestrictedOrDisabled := callerDoc == nil || callerDoc.Status == "RESTRICTED" || callerDoc.Status == "DISABLED"
		if !docRestrictedOrDisabled && callerDoc.HospitalID > 0 {
			if h, ok := hospMap[callerDoc.HospitalID]; ok && h.Status == 0 {
				docRestrictedOrDisabled = true
			}
		}
		latestPrivByRecord := make(map[uint64]model.Authorization)
		if len(recIDs) > 0 {
			if privList, pErr := repository.DefaultAuthPolicyRepository.ListPrivAuthsByRecordIDs(recIDs, now); pErr == nil {
				for _, p := range privList {
					if cur, exists := latestPrivByRecord[p.RecordID]; !exists || repository.IsAuthorizationNewerThan(p, cur) {
						latestPrivByRecord[p.RecordID] = p
					}
				}
			}
		}
		for i := range list {
			if list[i].RecordID == 0 {
				continue
			}
			isEffective := !docRestrictedOrDisabled && list[i].IsActiveAt(now)
			if isEffective {
				if rec, ok := recMap[list[i].RecordID]; ok && rec.HospitalID > 0 {
					if rh, hOk := hospMap[rec.HospitalID]; hOk && rh.ID > 0 && rh.Status == 0 {
						isEffective = false
					}
				}
			}
			if isEffective {
				if priv, hasPriv := latestPrivByRecord[list[i].RecordID]; hasPriv {
					if list[i].ScopeType == "SINGLE" {
						if !repository.IsAuthorizationNewerThan(list[i], priv) {
							isEffective = false
						}
					} else {
						isOnSiteKey := list[i].AuthTargetType == "DOCTOR" && strings.HasPrefix(list[i].AuthNo, "AUTH-KEY-ALL-")
						if !isOnSiteKey || !repository.IsAuthorizationNewerThan(list[i], priv) {
							isEffective = false
						}
					}
				}
			}
			if !isEffective {
				if list[i].RecordDiagnosis != "" {
					list[i].RecordDiagnosis = "*** [授权已失效/脱敏] ***"
				}
				list[i].RecordDepartment = ""
			}
		}
	}
	return list, nil
}

// RevokeOutcome 单笔撤销或重试执行结果
type RevokeOutcome struct {
	HTTPStatus int
	StatusTag  string // COMPLETED, REVOKE_FAILED, NEEDS_RECONCILIATION
	Message    string
	TxID       string
	ErrMsg     string
	Auth       *model.Authorization
	IsDesync   bool
}

// RevokeItemDetail 批量撤销单项明细
type RevokeItemDetail struct {
	AuthID     uint64 `json:"auth_id"`
	AuthNo     string `json:"auth_no"`
	Status     string `json:"status"`
	FabricTxID string `json:"fabric_tx_id,omitempty"`
	Error      string `json:"error,omitempty"`
}

// RevokeAllResult 批量撤销/重试汇总
type RevokeAllResult struct {
	Total        int                `json:"total"`
	RevokedCount int                `json:"revoked_count"`
	FailedCount  int                `json:"failed_count"`
	Details      []RevokeItemDetail `json:"details"`
}

func executeRevokeAuthChainAndPersist(auth *model.Authorization, patientID uint64, chainUnavailableMsg, chainErrPrefix, dbErrPrefix string) (httpStatus int, statusTag, txID, errMsg string) {
	now := time.Now()
	if blockchain.DefaultService == nil {
		auth.Status = "REVOKE_FAILED"
		auth.RevokeError = chainUnavailableMsg
		auth.UpdatedAt = now
		_ = repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(auth.ID, map[string]interface{}{
			"status":       "REVOKE_FAILED",
			"revoke_error": auth.RevokeError,
			"operator_id":  patientID,
			"updated_at":   now,
		})
		return 503, "REVOKE_FAILED", "", auth.RevokeError
	}

	txID, _, err := CommitAssetWithCompensation("REVOKE_AUTH", auth.AuthNo, map[string]interface{}{
		"auth_no":    auth.AuthNo,
		"patient_id": patientID,
		"status":     "REVOKED",
		"timestamp":  now.Format(time.RFC3339),
	})
	if err != nil {
		errMsg = fmt.Sprintf("%s: %v", chainErrPrefix, err)
		auth.Status = "REVOKE_FAILED"
		auth.RevokeError = errMsg
		auth.UpdatedAt = now
		_ = repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(auth.ID, map[string]interface{}{
			"status":       "REVOKE_FAILED",
			"revoke_error": errMsg,
			"operator_id":  patientID,
			"updated_at":   now,
		})
		return 500, "REVOKE_FAILED", "", errMsg
	}

	now = time.Now()
	dbErr := repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(auth.ID, map[string]interface{}{
		"status":       "REVOKED",
		"revoke_tx_id": txID,
		"revoke_error": "",
		"operator_id":  patientID,
		"updated_at":   now,
	})
	if dbErr != nil {
		errMsg = fmt.Sprintf("%s (TxID: %s)，但本地数据库状态持久化失败: %v", dbErrPrefix, txID, dbErr)
		auth.Status = "NEEDS_RECONCILIATION"
		auth.RevokeTxID = txID
		auth.RevokeError = errMsg
		auth.UpdatedAt = now
		_ = repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(auth.ID, map[string]interface{}{
			"status":       "NEEDS_RECONCILIATION",
			"revoke_tx_id": txID,
			"revoke_error": errMsg,
			"operator_id":  patientID,
			"updated_at":   now,
		})
		return 500, "NEEDS_RECONCILIATION", txID, errMsg
	}

	auth.Status = "REVOKED"
	auth.RevokeTxID = txID
	auth.RevokeError = ""
	auth.UpdatedAt = now
	return 200, "COMPLETED", txID, ""
}

// RevokeAuthorization 原子抢占撤销权并提交链上撤销存证。
func (s *AccessPolicyService) RevokeAuthorization(id, patientID uint64, clientIP string) RevokeOutcome {
	rowsAffected, err := repository.DefaultAuthPolicyRepository.TryClaimRevokingActive(id, patientID)
	if err != nil {
		return RevokeOutcome{HTTPStatus: 500, Message: fmt.Sprintf("数据库状态锁定更新失败: %v", err)}
	}
	if rowsAffected == 0 {
		currentAuth, err := repository.DefaultAuthPolicyRepository.FindPatientAuthorization(id, patientID)
		if err != nil || currentAuth == nil {
			return RevokeOutcome{HTTPStatus: 404, Message: "未找到该授权条目"}
		}
		if currentAuth.AuthTargetType == "PRIVATE" {
			return RevokeOutcome{HTTPStatus: 400, Message: "隐私锁定策略受系统保护，请前往「我的病历 -> 共享可见性设置」中调整，不可通过撤销授权接口移除", Auth: currentAuth}
		}
		switch currentAuth.Status {
		case "REVOKED":
			return RevokeOutcome{HTTPStatus: 200, StatusTag: "COMPLETED", Message: "授权先前已完成撤销与链上存证，无需重复撤销", Auth: currentAuth}
		case "REVOKE_PENDING":
			return RevokeOutcome{HTTPStatus: 409, Message: "该授权正在撤销处理中，请勿重复发起并发请求", Auth: currentAuth}
		case "NEEDS_RECONCILIATION":
			return RevokeOutcome{HTTPStatus: 409, Message: "该授权处于待对账修复状态（链上已成功，本地待同步），请通过重试补偿接口处理", Auth: currentAuth}
		case "REVOKE_FAILED":
			return RevokeOutcome{HTTPStatus: 409, Message: "该授权先前撤销失败，请使用重试补偿接口（/retry）发起重试", Auth: currentAuth}
		default:
			return RevokeOutcome{HTTPStatus: 400, Message: fmt.Sprintf("授权状态不支持撤销: %s", currentAuth.Status), Auth: currentAuth}
		}
	}

	authPtr, err := repository.DefaultAuthPolicyRepository.FindPatientAuthorization(id, patientID)
	if err != nil || authPtr == nil {
		return RevokeOutcome{HTTPStatus: 500, Message: "读取授权记录失败"}
	}
	auth := *authPtr

	httpStatus, statusTag, txID, errMsg := executeRevokeAuthChainAndPersist(
		&auth, patientID,
		"区块链存证服务未初始化，禁止假成功撤销",
		"区块链撤销交易提交失败",
		"链上撤回已成功",
	)
	if httpStatus == 503 {
		DefaultAuditService.Log(patientID, "REVOKE", "AUTH", auth.AuthNo, 0, "FAILED", "HIGH", clientIP)
		return RevokeOutcome{HTTPStatus: 503, StatusTag: "REVOKE_FAILED", Message: "区块链存证服务不可用，授权撤销中断（状态已安全保留为 REVOKE_FAILED，支持后续重试补偿）", Auth: &auth}
	}
	if statusTag == "REVOKE_FAILED" {
		DefaultAuditService.Log(patientID, "REVOKE", "AUTH", auth.AuthNo, 0, "FAILED", "HIGH", clientIP)
		return RevokeOutcome{HTTPStatus: 500, StatusTag: "REVOKE_FAILED", Message: fmt.Sprintf("链上撤销存证失败: %s（已置为 REVOKE_FAILED，支持后续重试补偿）", errMsg), Auth: &auth}
	}
	if statusTag == "NEEDS_RECONCILIATION" {
		DefaultAuditService.Log(patientID, "REVOKE_DESYNC", "AUTH", auth.AuthNo, 0, "FAILED", "HIGH", clientIP)
		return RevokeOutcome{HTTPStatus: 500, StatusTag: "NEEDS_RECONCILIATION", Message: errMsg, TxID: txID, ErrMsg: errMsg, Auth: &auth, IsDesync: true}
	}
	DefaultAuditService.Log(patientID, "REVOKE", "AUTH", auth.AuthNo, 0, "SUCCESS", "LOW", clientIP)
	return RevokeOutcome{HTTPStatus: 200, StatusTag: "COMPLETED", Message: "授权已成功撤销并完成联盟链确权存证", TxID: txID, Auth: &auth}
}

// RevokeAllAuthorizations 一键撤销患者名下全部活跃非 PRIVATE 授权。
func (s *AccessPolicyService) RevokeAllAuthorizations(patientID uint64, source, clientIP, userAgent string) (RevokeAllResult, error) {
	if source == "" {
		source = "WEB"
	}
	activeAuths, err := repository.DefaultAuthPolicyRepository.FindActiveAuthorizationsByPatient(patientID)
	if err != nil {
		return RevokeAllResult{}, newServiceError(500, fmt.Sprintf("查询有效授权列表失败: %v", err))
	}
	total := len(activeAuths)
	if total == 0 {
		return RevokeAllResult{Total: 0}, nil
	}

	revokedCount, failedCount := 0, 0
	details := make([]RevokeItemDetail, 0, total)
	for _, a := range activeAuths {
		rowsAffected, claimErr := repository.DefaultAuthPolicyRepository.TryClaimRevokingActive(a.ID, patientID)
		if claimErr != nil || rowsAffected == 0 {
			continue
		}
		_, statusTag, txID, errMsg := executeRevokeAuthChainAndPersist(
			&a, patientID,
			"区块链存证服务未就绪，禁止假成功撤回",
			"区块链撤销存证失败",
			"链上撤回已确权",
		)
		if statusTag == "COMPLETED" {
			revokedCount++
			details = append(details, RevokeItemDetail{AuthID: a.ID, AuthNo: a.AuthNo, Status: "COMPLETED", FabricTxID: txID})
		} else {
			failedCount++
			details = append(details, RevokeItemDetail{AuthID: a.ID, AuthNo: a.AuthNo, Status: statusTag, FabricTxID: txID, Error: errMsg})
		}
	}

	resResult := "SUCCESS"
	if failedCount > 0 && revokedCount == 0 {
		resResult = "FAILED"
	} else if failedCount > 0 {
		resResult = "PARTIAL"
	}
	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        patientID,
		OperationType: "REVOKE_ALL_AUTH",
		TargetType:    "AUTHORIZATION",
		TargetID:      fmt.Sprintf("SUCCESS_%d_FAIL_%d", revokedCount, failedCount),
		HospitalID:    0,
		Result:        resResult,
		RiskLevel:     "LOW",
		Source:        source,
		Reason:        fmt.Sprintf("患者一键撤销名下授权: 成功 %d / 失败 %d", revokedCount, failedCount),
		IPAddress:     clientIP,
		UserAgent:     userAgent,
	})
	return RevokeAllResult{Total: total, RevokedCount: revokedCount, FailedCount: failedCount, Details: details}, nil
}

// RetryRevokeAuthorization 单笔重试失败/待对账/超时撤销授权。
func (s *AccessPolicyService) RetryRevokeAuthorization(id, patientID uint64, clientIP string) RevokeOutcome {
	authPtr, err := repository.DefaultAuthPolicyRepository.FindPatientAuthorization(id, patientID)
	if err != nil || authPtr == nil {
		return RevokeOutcome{HTTPStatus: 404, Message: "未找到该授权条目"}
	}
	auth := *authPtr
	if auth.AuthTargetType == "PRIVATE" {
		return RevokeOutcome{HTTPStatus: 400, Message: "隐私锁定策略受系统保护，请前往「我的病历 -> 共享可见性设置」中调整，不可通过重试撤销接口移除", Auth: &auth}
	}
	if auth.Status == "REVOKED" {
		return RevokeOutcome{HTTPStatus: 200, StatusTag: "COMPLETED", Message: "该授权先前已成功完成链上撤销，无需重试", Auth: &auth}
	}
	switch auth.Status {
	case "REVOKE_FAILED", "NEEDS_RECONCILIATION", "REVOKE_PENDING":
	default:
		return RevokeOutcome{HTTPStatus: 400, Message: fmt.Sprintf("授权状态 (%s) 不支持重试撤销，仅支持 REVOKE_FAILED / NEEDS_RECONCILIATION / 超时 REVOKE_PENDING", auth.Status), Auth: &auth}
	}

	if auth.Status == "NEEDS_RECONCILIATION" && auth.RevokeTxID != "" {
		if err := repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(auth.ID, map[string]interface{}{
			"status":       "REVOKED",
			"revoke_error": "",
			"updated_at":   time.Now(),
		}); err != nil {
			return RevokeOutcome{HTTPStatus: 500, Message: fmt.Sprintf("本地状态对账同步失败: %v", err)}
		}
		auth.Status = "REVOKED"
		auth.RevokeError = ""
		DefaultAuditService.Log(patientID, "RECONCILE_REVOKE", "AUTH", auth.AuthNo, 0, "SUCCESS", "LOW", clientIP)
		return RevokeOutcome{HTTPStatus: 200, StatusTag: "COMPLETED", Message: "已成功对账同步链上撤销终态", Auth: &auth}
	}

	if auth.Status == "REVOKE_PENDING" && time.Since(auth.UpdatedAt) < 2*time.Minute {
		return RevokeOutcome{HTTPStatus: 409, Message: "该授权正在撤销处理中（耗时未超过 2 分钟），请勿频繁重试", Auth: &auth}
	}

	staleCutoff := time.Now().Add(-2 * time.Minute)
	rowsAffected, claimErr := repository.DefaultAuthPolicyRepository.TryClaimRetryRevokingFailed(auth.ID, patientID, staleCutoff)
	if claimErr != nil {
		return RevokeOutcome{HTTPStatus: 500, Message: fmt.Sprintf("原子抢占重试状态失败: %v", claimErr)}
	}
	if rowsAffected == 0 {
		latest, _ := repository.DefaultAuthPolicyRepository.FindPatientAuthorization(auth.ID, patientID)
		if latest != nil && latest.Status == "REVOKED" {
			return RevokeOutcome{HTTPStatus: 200, StatusTag: "COMPLETED", Message: "该授权先前已成功完成链上撤销，无需重试", Auth: latest}
		}
		return RevokeOutcome{HTTPStatus: 409, Message: "该授权正在被并发处理或状态已变更，请刷新后重试", Auth: latest}
	}

	httpStatus, statusTag, txID, errMsg := executeRevokeAuthChainAndPersist(
		&auth, patientID,
		"区块链存证服务未就绪，重试中断",
		"重试提交区块链撤销失败",
		"重试链上撤回已成功",
	)
	if httpStatus == 503 {
		return RevokeOutcome{HTTPStatus: 503, StatusTag: "REVOKE_FAILED", Message: "区块链存证服务未连接，重试失败", Auth: &auth}
	}
	if statusTag == "REVOKE_FAILED" {
		return RevokeOutcome{HTTPStatus: 500, StatusTag: "REVOKE_FAILED", Message: errMsg, Auth: &auth}
	}
	if statusTag == "NEEDS_RECONCILIATION" {
		return RevokeOutcome{HTTPStatus: 500, StatusTag: "NEEDS_RECONCILIATION", Message: errMsg, TxID: txID, Auth: &auth, IsDesync: true}
	}
	DefaultAuditService.Log(patientID, "RETRY_REVOKE", "AUTH", auth.AuthNo, 0, "SUCCESS", "LOW", clientIP)
	return RevokeOutcome{HTTPStatus: 200, StatusTag: "COMPLETED", Message: "授权条目已成功重试并完成联盟链确权撤销", Auth: &auth}
}

// RetryFailedRevocations 批量重试名下失败撤销的授权条目。
func (s *AccessPolicyService) RetryFailedRevocations(patientID uint64, source, clientIP, userAgent string) (RevokeAllResult, error) {
	if source == "" {
		source = "WEB"
	}
	failedAuths, err := repository.DefaultAuthPolicyRepository.FindFailedRevokeAuthorizationsByPatient(patientID)
	if err != nil {
		return RevokeAllResult{}, newServiceError(500, fmt.Sprintf("查询失败授权列表失败: %v", err))
	}
	total := len(failedAuths)
	if total == 0 {
		return RevokeAllResult{Total: 0}, nil
	}

	revokedCount, failedCount := 0, 0
	details := make([]RevokeItemDetail, 0, total)
	staleCutoff := time.Now().Add(-2 * time.Minute)
	for _, a := range failedAuths {
		if a.AuthTargetType == "PRIVATE" {
			continue
		}
		if a.Status == "NEEDS_RECONCILIATION" && a.RevokeTxID != "" {
			err := repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(a.ID, map[string]interface{}{
				"status":       "REVOKED",
				"revoke_error": "",
				"updated_at":   time.Now(),
			})
			if err == nil {
				revokedCount++
				details = append(details, RevokeItemDetail{AuthID: a.ID, AuthNo: a.AuthNo, Status: "COMPLETED", FabricTxID: a.RevokeTxID})
			} else {
				failedCount++
				details = append(details, RevokeItemDetail{AuthID: a.ID, AuthNo: a.AuthNo, Status: "NEEDS_RECONCILIATION", Error: err.Error()})
			}
			continue
		}
		if a.Status == "REVOKE_PENDING" && time.Since(a.UpdatedAt) < 2*time.Minute {
			continue
		}
		rowsAffected, claimErr := repository.DefaultAuthPolicyRepository.TryClaimRetryRevokingFailed(a.ID, patientID, staleCutoff)
		if claimErr != nil || rowsAffected == 0 {
			continue
		}
		_, statusTag, txID, errMsg := executeRevokeAuthChainAndPersist(
			&a, patientID,
			"区块链存证服务未就绪，重试中断",
			"重试区块链撤销存证失败",
			"链上撤回已确权",
		)
		if statusTag == "COMPLETED" {
			revokedCount++
			details = append(details, RevokeItemDetail{AuthID: a.ID, AuthNo: a.AuthNo, Status: "COMPLETED", FabricTxID: txID})
		} else {
			failedCount++
			details = append(details, RevokeItemDetail{AuthID: a.ID, AuthNo: a.AuthNo, Status: statusTag, FabricTxID: txID, Error: errMsg})
		}
	}

	resResult := "SUCCESS"
	if failedCount > 0 && revokedCount == 0 {
		resResult = "FAILED"
	} else if failedCount > 0 {
		resResult = "PARTIAL"
	}
	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        patientID,
		OperationType: "RETRY_ALL_FAILED_AUTH",
		TargetType:    "AUTHORIZATION",
		TargetID:      fmt.Sprintf("SUCCESS_%d_FAIL_%d", revokedCount, failedCount),
		HospitalID:    0,
		Result:        resResult,
		RiskLevel:     "LOW",
		Source:        source,
		Reason:        fmt.Sprintf("重试补偿撤销名下失败授权: 成功 %d / 仍失败 %d", revokedCount, failedCount),
		IPAddress:     clientIP,
		UserAgent:     userAgent,
	})
	return RevokeAllResult{Total: total, RevokedCount: revokedCount, FailedCount: failedCount, Details: details}, nil
}
