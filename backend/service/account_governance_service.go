package service

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/sse"
	"medtrust-backend/repository"
)

const (
	AccountRequestTypeIdentityUpdate = "IDENTITY_UPDATE"
	AccountRequestTypeResignation    = "RESIGNATION_DEACTIVATE"

	AccountRequestStatusPending   = "PENDING"
	AccountRequestStatusApproved  = "APPROVED"
	AccountRequestStatusRejected  = "REJECTED"
	AccountRequestStatusCancelled = "CANCELLED"

	DeactivatedReasonResigned      = "RESIGNED"
	DeactivatedReasonAdminDisabled = "ADMIN_DISABLED"
)

var (
	ErrAccountRequestNotFound         = errors.New("未找到指定的审批工单")
	ErrAccountRequestAlreadyProcessed = errors.New("该工单已被处理或已撤回，请刷新后查看")
	ErrDuplicatePendingAccountRequest = errors.New("您已存在同类型的待审批工单，请勿重复提交")
	ErrUserAlreadyResigned            = errors.New("该账号已完成离职注销归档，不可重复操作")
	ErrIDCardConflict                 = errors.New("该居民身份证号已被其他账号占用")
	ErrOffboardingHandoverRequired    = errors.New("检测到该账号存在未完结的接诊或检查单，请确认工作交接后再执行离职注销")
)

// OffboardingHandoverError 携带待交接工作量统计，供控制器返回 409 与汇总数据给前端二次确认
type OffboardingHandoverError struct {
	Summary *model.OffboardingWorkloadSummary
	Err     error
}

func (e *OffboardingHandoverError) Error() string {
	return e.Err.Error()
}

func (e *OffboardingHandoverError) Unwrap() error {
	return e.Err
}

// isGovernedStaffRole 判定是否属于需要审批变更实名信息与离职注销归档的执业/监管角色
func isGovernedStaffRole(role string) bool {
	return role == "doctor" || role == "technician" || role == "supervisor"
}

// IsGovernedStaffRole 导出角色判定供控制器复用
func IsGovernedStaffRole(role string) bool {
	return isGovernedStaffRole(role)
}

func truncateRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max])
}

func maskGovernanceIDCard(idCard string) string {
	s := strings.TrimSpace(idCard)
	if len(s) < 10 {
		return s
	}
	return s[:6] + strings.Repeat("*", len(s)-10) + s[len(s)-4:]
}

func needsOffboardingHandoverConfirm(role string, summary *model.OffboardingWorkloadSummary) bool {
	if summary == nil {
		return false
	}
	return summary.PendingEncounters > 0 || summary.PendingExamOrders > 0
}

type SubmitAccountRequestInput struct {
	RequestType  string
	NewRealName  string
	NewIDCard    string
	Reason       string
	ProofNote    string
	HandoverNote string
}

type ReviewAccountRequestInput struct {
	Decision      string
	ReviewComment string
	ForceConfirm  bool
}

type AdminResignInput struct {
	Reason       string
	HandoverNote string
	ForceConfirm bool
}

type OffboardingExecResult struct {
	UserID              uint64                            `json:"user_id"`
	UserNo              string                            `json:"user_no"`
	Username            string                            `json:"username"`
	HospitalID          uint64                            `json:"hospital_id"`
	DeactivatedAt       time.Time                         `json:"deactivated_at"`
	PasswordChangedAtNs int64                             `json:"-"`
	RevokedAuthCount    int                               `json:"revoked_auth_count"`
	RejectedReqCount    int                               `json:"rejected_req_count"`
	CancelledReqCount   int                               `json:"cancelled_req_count"`
	Summary             *model.OffboardingWorkloadSummary `json:"summary,omitempty"`
	RevokedAuths        []model.Authorization             `json:"-"`
}

type AccountGovernanceService struct{}

var DefaultAccountGovernanceService = &AccountGovernanceService{}

// SubmitRequest 执业/监管用户提交实名变更或离职注销审批工单
func (s *AccountGovernanceService) SubmitRequest(userID uint64, input SubmitAccountRequestInput, clientIP, userAgent string) (*model.AccountChangeRequest, error) {
	if clientIP == "" {
		clientIP = "UNKNOWN"
	}
	if userAgent == "" {
		userAgent = "Unknown"
	}

	u, err := repository.DefaultUserRepository.FindByID(userID)
	if err != nil || u == nil {
		return nil, errors.New("用户不存在")
	}
	if !isGovernedStaffRole(u.Role) {
		return nil, errors.New("仅临床医生、医技人员与卫健监管账号支持提交实名变更或离职注销审批工单")
	}
	if u.Status == "DISABLED" {
		return nil, errors.New("当前账号已停用或已离职注销，无法提交新工单")
	}

	reqType := strings.ToUpper(strings.TrimSpace(input.RequestType))
	if reqType != AccountRequestTypeIdentityUpdate && reqType != AccountRequestTypeResignation {
		return nil, errors.New("不支持的工单类型，仅支持 IDENTITY_UPDATE 或 RESIGNATION_DEACTIVATE")
	}

	reason := strings.TrimSpace(input.Reason)
	if utf8.RuneCountInString(reason) < 2 {
		return nil, errors.New("请填写申请原因（至少 2 个字）")
	}
	reason = truncateRunes(reason, 500)
	proofNote := truncateRunes(input.ProofNote, 255)
	handoverNote := truncateRunes(input.HandoverNote, 500)

	now := time.Now()
	reqNo := fmt.Sprintf("ACR%s%04d", now.Format("20060102150405"), cryptoRandInt(10000))
	acr := &model.AccountChangeRequest{
		RequestNo:    reqNo,
		UserID:       u.ID,
		UserRole:     u.Role,
		HospitalID:   u.HospitalID,
		RequestType:  reqType,
		OldRealName:  strings.TrimSpace(u.RealName),
		OldIDCard:    strings.TrimSpace(u.IDCard),
		Reason:       reason,
		ProofNote:    proofNote,
		HandoverNote: handoverNote,
		Status:       AccountRequestStatusPending,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	opType := "SUBMIT_RESIGNATION_REQUEST"
	notifyTitle := "新离职注销审批工单待处理"
	notifyMsg := fmt.Sprintf("%s（@%s）提交了离职注销申请单 %s，请核验交接情况", u.RealName, u.Username, reqNo)

	if reqType == AccountRequestTypeIdentityUpdate {
		newRealName := strings.TrimSpace(input.NewRealName)
		newIDCard := strings.TrimSpace(input.NewIDCard)
		if newRealName == "" {
			newRealName = strings.TrimSpace(u.RealName)
		}
		if newIDCard == "" {
			newIDCard = strings.TrimSpace(u.IDCard)
		}
		if newRealName == "" {
			return nil, errors.New("变更后的真实姓名不能为空")
		}
		nameChanged := newRealName != strings.TrimSpace(u.RealName)
		idChanged := newIDCard != strings.TrimSpace(u.IDCard)
		if !nameChanged && !idChanged {
			return nil, errors.New("请至少修改真实姓名或居民身份证号中的一项")
		}
		if idChanged && !reCNIDCard.MatchString(newIDCard) {
			return nil, errors.New("新居民身份证号格式不正确，请输入合法的 18 位身份证号码")
		}
		acr.NewRealName = newRealName
		acr.NewIDCard = newIDCard
		opType = "SUBMIT_IDENTITY_CHANGE_REQUEST"
		notifyTitle = "新实名信息变更工单待审批"
		notifyMsg = fmt.Sprintf("%s（@%s）提交了实名信息变更申请单 %s，请及时核验审批", u.RealName, u.Username, reqNo)
	} else {
		acr.NewRealName = strings.TrimSpace(u.RealName)
		acr.NewIDCard = strings.TrimSpace(u.IDCard)
	}

	txErr := repository.Transaction(func(tx *repository.TxRunner) error {
		var lockedUser model.User
		if err := tx.FirstForUpdate(&lockedUser, userID); err != nil {
			if repository.IsRecordNotFound(err) {
				return errors.New("用户不存在")
			}
			return err
		}
		if lockedUser.Status == "DISABLED" {
			return errors.New("当前账号已停用或已离职注销，无法提交新工单")
		}
		// 以行锁读取到的最新用户快照校准旧实名与所属医院，避免并发变更导致工单快照陈旧
		acr.HospitalID = lockedUser.HospitalID
		acr.OldRealName = strings.TrimSpace(lockedUser.RealName)
		acr.OldIDCard = strings.TrimSpace(lockedUser.IDCard)
		if reqType == AccountRequestTypeIdentityUpdate {
			if strings.TrimSpace(input.NewRealName) == "" {
				acr.NewRealName = acr.OldRealName
			}
			if strings.TrimSpace(input.NewIDCard) == "" {
				acr.NewIDCard = acr.OldIDCard
			}
			if acr.NewRealName == "" {
				return errors.New("变更后的真实姓名不能为空")
			}
			if acr.NewRealName == acr.OldRealName && acr.NewIDCard == acr.OldIDCard {
				return errors.New("请至少修改真实姓名或居民身份证号中的一项")
			}
		} else {
			acr.NewRealName = acr.OldRealName
			acr.NewIDCard = acr.OldIDCard
		}
		var existing []model.AccountChangeRequest
		if err := tx.WhereFind(&existing, "user_id = ? AND request_type = ? AND status = ?", lockedUser.ID, reqType, AccountRequestStatusPending); err != nil {
			return fmt.Errorf("检查待审批工单失败: %w", err)
		}
		if len(existing) > 0 {
			return ErrDuplicatePendingAccountRequest
		}
		if reqType == AccountRequestTypeIdentityUpdate && acr.NewIDCard != strings.TrimSpace(lockedUser.IDCard) {
			var conflicts []model.User
			if err := tx.WhereFind(&conflicts, "id_card = ? AND id != ?", acr.NewIDCard, lockedUser.ID); err != nil {
				return err
			}
			if len(conflicts) > 0 {
				return ErrIDCardConflict
			}
		}
		return tx.Create(acr)
	})
	if txErr != nil {
		if errors.Is(txErr, ErrDuplicatePendingAccountRequest) || errors.Is(txErr, ErrIDCardConflict) {
			return nil, txErr
		}
		return nil, fmt.Errorf("提交审批工单失败: %w", txErr)
	}

	if DefaultAuditService != nil {
		DefaultAuditService.LogDetailed(AuditEntry{
			UserID:        u.ID,
			OperationType: opType,
			TargetType:    "ACCOUNT_REQUEST",
			TargetID:      acr.RequestNo,
			HospitalID:    u.HospitalID,
			Result:        "SUCCESS",
			RiskLevel:     "MEDIUM",
			RiskScore:     40,
			Source:        "WEB",
			Reason:        reason,
			IPAddress:     clientIP,
			UserAgent:     userAgent,
		})
	}

	// 实时通知所有在线活跃管理员
	if adminIDs, aErr := repository.DefaultAccountChangeRepository.ListActiveAdminIDs(); aErr == nil {
		for _, aid := range adminIDs {
			sse.Default.Publish(aid, sse.NotifyEvent{
				Type:    "account_request_submitted",
				Title:   notifyTitle,
				Message: notifyMsg,
				Payload: map[string]interface{}{
					"id":           acr.ID,
					"request_no":   acr.RequestNo,
					"request_type": acr.RequestType,
					"user_id":      u.ID,
				},
			})
		}
	}

	enriched := s.EnrichRequests([]model.AccountChangeRequest{*acr}, false)
	if len(enriched) > 0 {
		return &enriched[0], nil
	}
	return acr, nil
}

// CancelRequest 申请人撤回自己名下待审批工单
func (s *AccountGovernanceService) CancelRequest(requestID, userID uint64, clientIP, userAgent string) error {
	if clientIP == "" {
		clientIP = "UNKNOWN"
	}
	if userAgent == "" {
		userAgent = "Unknown"
	}

	req, err := repository.DefaultAccountChangeRepository.FindByID(requestID)
	if err != nil || req == nil {
		return ErrAccountRequestNotFound
	}
	if req.UserID != userID {
		return errors.New("无权撤回他人的审批工单")
	}

	rows, err := repository.DefaultAccountChangeRepository.CancelPendingByUser(requestID, userID)
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrAccountRequestAlreadyProcessed
	}

	if DefaultAuditService != nil {
		DefaultAuditService.LogDetailed(AuditEntry{
			UserID:        userID,
			OperationType: "CANCEL_ACCOUNT_REQUEST",
			TargetType:    "ACCOUNT_REQUEST",
			TargetID:      req.RequestNo,
			HospitalID:    req.HospitalID,
			Result:        "SUCCESS",
			RiskLevel:     "LOW",
			RiskScore:     10,
			Source:        "WEB",
			Reason:        "申请人主动撤回待审工单",
			IPAddress:     clientIP,
			UserAgent:     userAgent,
		})
	}
	return nil
}

// ReviewRequest 管理员审批实名变更或离职注销工单（事务行锁防并发重复审批）
func (s *AccountGovernanceService) ReviewRequest(requestID, reviewerID uint64, input ReviewAccountRequestInput, clientIP, userAgent string) (*model.AccountChangeRequest, *OffboardingExecResult, error) {
	if clientIP == "" {
		clientIP = "UNKNOWN"
	}
	if userAgent == "" {
		userAgent = "Unknown"
	}

	decision := strings.ToUpper(strings.TrimSpace(input.Decision))
	if decision != AccountRequestStatusApproved && decision != AccountRequestStatusRejected {
		return nil, nil, errors.New("审批决策无效，仅支持 APPROVED 或 REJECTED")
	}
	comment := truncateRunes(input.ReviewComment, 500)
	if decision == AccountRequestStatusRejected && comment == "" {
		return nil, nil, errors.New("驳回工单时必须填写驳回意见")
	}

	reviewer, err := repository.DefaultUserRepository.FindByID(reviewerID)
	if err != nil || reviewer == nil {
		return nil, nil, errors.New("审批人信息不存在")
	}
	reviewerName := strings.TrimSpace(reviewer.RealName)
	if reviewerName == "" {
		reviewerName = reviewer.Username
	}

	var updatedReq model.AccountChangeRequest
	var resignResult *OffboardingExecResult

	txErr := repository.Transaction(func(tx *repository.TxRunner) error {
		var req model.AccountChangeRequest
		if err := tx.FirstForUpdate(&req, requestID); err != nil {
			if repository.IsRecordNotFound(err) {
				return ErrAccountRequestNotFound
			}
			return err
		}
		if req.Status != AccountRequestStatusPending {
			return ErrAccountRequestAlreadyProcessed
		}

		now := time.Now()
		if decision == AccountRequestStatusRejected {
			req.Status = AccountRequestStatusRejected
			req.ReviewerID = reviewerID
			req.ReviewerName = reviewerName
			req.ReviewComment = comment
			req.ReviewedAt = &now
			req.UpdatedAt = now
			if err := tx.Model(&model.AccountChangeRequest{}).Where("id = ?", req.ID).Updates(map[string]interface{}{
				"status":         req.Status,
				"reviewer_id":    req.ReviewerID,
				"reviewer_name":  req.ReviewerName,
				"review_comment": req.ReviewComment,
				"reviewed_at":    req.ReviewedAt,
				"updated_at":     req.UpdatedAt,
			}); err != nil {
				return err
			}
			updatedReq = req
			return nil
		}

		// APPROVED
		switch req.RequestType {
		case AccountRequestTypeIdentityUpdate:
			var target model.User
			if err := tx.FirstForUpdate(&target, req.UserID); err != nil {
				return errors.New("目标用户不存在")
			}
			if target.DeactivatedReason == DeactivatedReasonResigned {
				return ErrUserAlreadyResigned
			}
			newRealName := strings.TrimSpace(req.NewRealName)
			newIDCard := strings.TrimSpace(req.NewIDCard)
			nameChanged := newRealName != "" && newRealName != strings.TrimSpace(req.OldRealName)
			idChanged := newIDCard != "" && newIDCard != strings.TrimSpace(req.OldIDCard)
			if !nameChanged && !idChanged {
				return errors.New("工单未包含有效实名变更项")
			}
			updates := map[string]interface{}{
				"updated_at": now,
			}
			if nameChanged {
				updates["real_name"] = newRealName
			}
			if idChanged {
				if !reCNIDCard.MatchString(newIDCard) {
					return errors.New("新居民身份证号格式无效")
				}
				var conflicts []model.User
				if err := tx.WhereFind(&conflicts, "id_card = ? AND id != ?", newIDCard, target.ID); err != nil {
					return err
				}
				if len(conflicts) > 0 {
					return ErrIDCardConflict
				}
				updates["id_card"] = newIDCard
			}
			if err := tx.Model(&model.User{}).Where("id = ?", target.ID).Updates(updates); err != nil {
				return err
			}

		case AccountRequestTypeResignation:
			res, rErr := s.executeResignationInTx(tx, req.UserID, reviewerID, req.Reason, req.HandoverNote, req.ID, input.ForceConfirm, now)
			if rErr != nil {
				return rErr
			}
			resignResult = res
		default:
			return errors.New("不支持的工单类型")
		}

		req.Status = AccountRequestStatusApproved
		req.ReviewerID = reviewerID
		req.ReviewerName = reviewerName
		req.ReviewComment = comment
		req.ReviewedAt = &now
		req.UpdatedAt = now
		if err := tx.Model(&model.AccountChangeRequest{}).Where("id = ?", req.ID).Updates(map[string]interface{}{
			"status":         req.Status,
			"reviewer_id":    req.ReviewerID,
			"reviewer_name":  req.ReviewerName,
			"review_comment": req.ReviewComment,
			"reviewed_at":    req.ReviewedAt,
			"updated_at":     req.UpdatedAt,
		}); err != nil {
			return err
		}
		updatedReq = req
		return nil
	})
	if txErr != nil {
		return nil, nil, txErr
	}

	// 事务提交后执行缓存失效、会话吊销、链上授权撤销补偿与审计留痕
	if decision == AccountRequestStatusRejected {
		if DefaultAuditService != nil {
			DefaultAuditService.LogDetailed(AuditEntry{
				UserID:        reviewerID,
				OperationType: "REJECT_ACCOUNT_REQUEST",
				TargetType:    "ACCOUNT_REQUEST",
				TargetID:      updatedReq.RequestNo,
				HospitalID:    updatedReq.HospitalID,
				Result:        "SUCCESS",
				RiskLevel:     "LOW",
				RiskScore:     15,
				Source:        "WEB",
				Reason:        comment,
				IPAddress:     clientIP,
				UserAgent:     userAgent,
			})
		}
		typeLabel := "实名信息变更"
		if updatedReq.RequestType == AccountRequestTypeResignation {
			typeLabel = "离职注销"
		}
		sse.Default.Publish(updatedReq.UserID, sse.NotifyEvent{
			Type:    "account_request_rejected",
			Title:   fmt.Sprintf("%s申请已被驳回", typeLabel),
			Message: fmt.Sprintf("工单 %s 未获通过，意见：%s", updatedReq.RequestNo, comment),
			Payload: map[string]interface{}{
				"id":             updatedReq.ID,
				"request_no":     updatedReq.RequestNo,
				"request_type":   updatedReq.RequestType,
				"review_comment": comment,
			},
		})
	} else if updatedReq.RequestType == AccountRequestTypeIdentityUpdate {
		if DefaultAuditService != nil {
			DefaultAuditService.LogDetailed(AuditEntry{
				UserID:        reviewerID,
				OperationType: "APPROVE_IDENTITY_CHANGE",
				TargetType:    "ACCOUNT_REQUEST",
				TargetID:      updatedReq.RequestNo,
				HospitalID:    updatedReq.HospitalID,
				Result:        "SUCCESS",
				RiskLevel:     "MEDIUM",
				RiskScore:     50,
				Source:        "WEB",
				Reason:        fmt.Sprintf("实名变更已核准: %s -> %s", updatedReq.OldRealName, updatedReq.NewRealName),
				IPAddress:     clientIP,
				UserAgent:     userAgent,
			})
		}
		sse.Default.Publish(updatedReq.UserID, sse.NotifyEvent{
			Type:    "account_request_approved",
			Title:   "实名信息变更申请已通过",
			Message: fmt.Sprintf("工单 %s 已获管理员核准生效，您的个人身份档案已同步更新", updatedReq.RequestNo),
			Payload: map[string]interface{}{
				"id":           updatedReq.ID,
				"request_no":   updatedReq.RequestNo,
				"request_type": updatedReq.RequestType,
			},
		})
	} else if resignResult != nil {
		s.finalizeResignationPostCommit(resignResult, reviewerID, updatedReq.Reason, updatedReq.RequestNo, clientIP, userAgent)
	}

	enriched := s.EnrichRequests([]model.AccountChangeRequest{updatedReq}, false)
	if len(enriched) > 0 {
		return &enriched[0], resignResult, nil
	}
	return &updatedReq, resignResult, nil
}

// AdminDirectResign 管理员直接为执业/监管人员办理离职注销归档
func (s *AccountGovernanceService) AdminDirectResign(targetUserID, adminID uint64, input AdminResignInput, clientIP, userAgent string) (*OffboardingExecResult, error) {
	if clientIP == "" {
		clientIP = "UNKNOWN"
	}
	if userAgent == "" {
		userAgent = "Unknown"
	}
	if targetUserID == adminID {
		return nil, errors.New("安全拦截：管理员严禁对当前登录自身账号办理离职注销")
	}

	reason := strings.TrimSpace(input.Reason)
	if utf8.RuneCountInString(reason) < 2 {
		return nil, errors.New("请填写离职注销原因（至少 2 个字）")
	}
	reason = truncateRunes(reason, 255)
	handoverNote := truncateRunes(input.HandoverNote, 255)

	var result *OffboardingExecResult
	now := time.Now()
	txErr := repository.Transaction(func(tx *repository.TxRunner) error {
		res, rErr := s.executeResignationInTx(tx, targetUserID, adminID, reason, handoverNote, 0, input.ForceConfirm, now)
		if rErr != nil {
			return rErr
		}
		result = res
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}

	s.finalizeResignationPostCommit(result, adminID, reason, "", clientIP, userAgent)
	return result, nil
}

func (s *AccountGovernanceService) executeResignationInTx(
	tx *repository.TxRunner,
	targetUserID uint64,
	operatorID uint64,
	reason string,
	handoverNote string,
	excludeRequestID uint64,
	forceConfirm bool,
	now time.Time,
) (*OffboardingExecResult, error) {
	var target model.User
	if err := tx.FirstForUpdate(&target, targetUserID); err != nil {
		if repository.IsRecordNotFound(err) {
			return nil, errors.New("目标用户不存在")
		}
		return nil, err
	}
	if !isGovernedStaffRole(target.Role) {
		return nil, errors.New("仅临床医生、医技人员与卫健监管账号支持离职注销归档流程")
	}
	if target.DeactivatedReason == DeactivatedReasonResigned {
		return nil, ErrUserAlreadyResigned
	}

	summary, err := repository.DefaultAccountChangeRepository.GetOffboardingWorkloadSummaryInTx(tx, target.ID, target.Role)
	if err != nil {
		return nil, err
	}
	if needsOffboardingHandoverConfirm(target.Role, summary) && !forceConfirm {
		return nil, &OffboardingHandoverError{
			Summary: summary,
			Err:     ErrOffboardingHandoverRequired,
		}
	}

	note := reason
	if handoverNote != "" {
		note = reason + " | 交接说明：" + handoverNote
	}
	note = truncateRunes(note, 255)
	nowNs := now.UnixNano()
	if target.PasswordChangedAtNs >= nowNs {
		nowNs = target.PasswordChangedAtNs + 1
	}

	if err := tx.Model(&model.User{}).Where("id = ?", target.ID).Updates(map[string]interface{}{
		"status":                 "DISABLED",
		"deactivated_reason":     DeactivatedReasonResigned,
		"deactivated_at":         &now,
		"deactivation_note":      note,
		"password_changed_at_ns": nowNs,
		"failed_login_count":     0,
		"locked_until":           nil,
		"updated_at":             now,
	}); err != nil {
		return nil, err
	}

	// 释放离职人员当前接单处理中的检查单，防止医技工作台永久卡死
	if err := tx.Model(&model.MedicalExamOrder{}).
		Where("technician_id = ? AND status = ?", target.ID, "PROCESSING").
		Updates(map[string]interface{}{
			"status":          "PENDING",
			"technician_id":   0,
			"technician_name": "",
			"updated_at":      now,
		}); err != nil {
		return nil, err
	}

	// 自动吊销指向该医生的在途生效授权
	var activeAuths []model.Authorization
	if err := tx.WhereFind(&activeAuths, "auth_target_type = ? AND auth_target_id = ? AND status = ? AND end_time > ?", "DOCTOR", target.ID, "ACTIVE", now); err != nil {
		return nil, err
	}
	if len(activeAuths) > 0 {
		authIDs := make([]uint64, 0, len(activeAuths))
		for _, a := range activeAuths {
			authIDs = append(authIDs, a.ID)
		}
		if err := tx.Model(&model.Authorization{}).Where("id IN ?", authIDs).Updates(map[string]interface{}{
			"status":        "REVOKED",
			"revoke_reason": "执业人员离职注销，系统自动吊销",
			"operator_id":   operatorID,
			"updated_at":    now,
		}); err != nil {
			return nil, err
		}
	}

	// 自动驳回该医生尚未处理的跨院调阅申请
	var pendingReqs []model.AccessRequest
	if err := tx.WhereFind(&pendingReqs, "doctor_id = ? AND status = ?", target.ID, "PENDING"); err != nil {
		return nil, err
	}
	if len(pendingReqs) > 0 {
		reqIDs := make([]uint64, 0, len(pendingReqs))
		for _, r := range pendingReqs {
			reqIDs = append(reqIDs, r.ID)
		}
		if err := tx.Model(&model.AccessRequest{}).Where("id IN ?", reqIDs).Updates(map[string]interface{}{
			"status":   "REJECTED",
			"decision": "REJECTED",
		}); err != nil {
			return nil, err
		}
	}

	// 取消该用户其他仍处于待审批状态的账号治理工单
	var otherPending []model.AccountChangeRequest
	if excludeRequestID > 0 {
		err = tx.WhereFind(&otherPending, "user_id = ? AND status = ? AND id != ?", target.ID, AccountRequestStatusPending, excludeRequestID)
	} else {
		err = tx.WhereFind(&otherPending, "user_id = ? AND status = ?", target.ID, AccountRequestStatusPending)
	}
	if err != nil {
		return nil, err
	}
	if len(otherPending) > 0 {
		otherIDs := make([]uint64, 0, len(otherPending))
		for _, o := range otherPending {
			otherIDs = append(otherIDs, o.ID)
		}
		if err := tx.Model(&model.AccountChangeRequest{}).Where("id IN ?", otherIDs).Updates(map[string]interface{}{
			"status":         AccountRequestStatusCancelled,
			"review_comment": "账号已办理离职注销，其余待审工单自动取消",
			"reviewed_at":    &now,
			"updated_at":     now,
		}); err != nil {
			return nil, err
		}
	}

	return &OffboardingExecResult{
		UserID:              target.ID,
		UserNo:              target.UserNo,
		Username:            target.Username,
		HospitalID:          target.HospitalID,
		DeactivatedAt:       now,
		PasswordChangedAtNs: nowNs,
		RevokedAuthCount:    len(activeAuths),
		RejectedReqCount:    len(pendingReqs),
		CancelledReqCount:   len(otherPending),
		Summary:             summary,
		RevokedAuths:        activeAuths,
	}, nil
}

func (s *AccountGovernanceService) finalizeResignationPostCommit(
	res *OffboardingExecResult,
	operatorID uint64,
	reason string,
	requestNo string,
	clientIP string,
	userAgent string,
) {
	if res == nil {
		return
	}
	repository.InvalidateUserStatus(res.UserID)
	repository.CachePasswordChangedAtNs(res.UserID, res.PasswordChangedAtNs, 24*time.Hour)
	sse.Default.DisconnectUser(res.UserID)

	// 最佳努力将自动吊销的患者授权同步上链（失败进入补偿队列，不阻断离职注销主流程）
	if blockchain.DefaultService != nil {
		ts := res.DeactivatedAt.Format(time.RFC3339)
		for _, a := range res.RevokedAuths {
			if a.AuthNo == "" {
				continue
			}
			txID, _, cErr := CommitAssetWithCompensation("REVOKE_AUTH", a.AuthNo, map[string]interface{}{
				"auth_no":    a.AuthNo,
				"patient_id": a.PatientID,
				"status":     "REVOKED",
				"reason":     "DOCTOR_RESIGNED",
				"timestamp":  ts,
			})
			if cErr != nil {
				AuditChainAnchoringPending(operatorID, "REVOKE_AUTH_ON_RESIGN_PENDING", "AUTH", a.AuthNo, res.HospitalID, cErr)
			} else if txID != "" && repository.DB != nil {
				_ = repository.DB.Model(&model.Authorization{}).
					Where("id = ? AND (revoke_tx_id = '' OR revoke_tx_id IS NULL)", a.ID).
					Update("revoke_tx_id", txID).Error
			}
		}
	}

	auditReason := fmt.Sprintf("离职注销归档: %s (吊销授权 %d 条, 驳回待审调阅 %d 条)", reason, res.RevokedAuthCount, res.RejectedReqCount)
	if requestNo != "" {
		auditReason = fmt.Sprintf("工单 %s ", requestNo) + auditReason
	}
	if DefaultAuditService != nil {
		DefaultAuditService.LogDetailed(AuditEntry{
			UserID:        operatorID,
			OperationType: "USER_RESIGNATION_DEACTIVATE",
			TargetType:    "USER",
			TargetID:      res.UserNo,
			HospitalID:    res.HospitalID,
			Result:        "SUCCESS",
			RiskLevel:     "HIGH",
			RiskScore:     70,
			Source:        "WEB",
			Reason:        truncateRunes(auditReason, 255),
			IPAddress:     clientIP,
			UserAgent:     userAgent,
		})
	}
}

// EnrichRequests 批量填充工单关联的用户/医院/科室信息及离职工作量摘要，避免 N+1 查询
func (s *AccountGovernanceService) EnrichRequests(list []model.AccountChangeRequest, maskPII bool) []model.AccountChangeRequest {
	if len(list) == 0 {
		return list
	}
	userIDSet := make(map[uint64]bool, len(list))
	userIDs := make([]uint64, 0, len(list))
	hospIDSet := make(map[uint64]bool)
	hospIDs := make([]uint64, 0)
	for _, r := range list {
		if r.UserID > 0 && !userIDSet[r.UserID] {
			userIDSet[r.UserID] = true
			userIDs = append(userIDs, r.UserID)
		}
		if r.HospitalID > 0 && !hospIDSet[r.HospitalID] {
			hospIDSet[r.HospitalID] = true
			hospIDs = append(hospIDs, r.HospitalID)
		}
	}

	userMap := make(map[uint64]model.User, len(userIDs))
	deptIDSet := make(map[uint64]bool)
	deptIDs := make([]uint64, 0)
	if len(userIDs) > 0 {
		if users, err := repository.DefaultUserRepository.FindByIDs(userIDs); err == nil {
			for _, u := range users {
				userMap[u.ID] = u
				if u.HospitalID > 0 && !hospIDSet[u.HospitalID] {
					hospIDSet[u.HospitalID] = true
					hospIDs = append(hospIDs, u.HospitalID)
				}
				if u.DepartmentID > 0 && !deptIDSet[u.DepartmentID] {
					deptIDSet[u.DepartmentID] = true
					deptIDs = append(deptIDs, u.DepartmentID)
				}
			}
		}
	}

	hospMap := make(map[uint64]model.Hospital, len(hospIDs))
	if len(hospIDs) > 0 {
		if hosps, err := repository.DefaultUserRepository.FindHospitalsByIDs(hospIDs); err == nil {
			for _, h := range hosps {
				hospMap[h.ID] = h
			}
		}
	}

	deptMap := make(map[uint64]model.Department, len(deptIDs))
	if len(deptIDs) > 0 {
		if dm, err := repository.DefaultHospitalRepository.FindDepartmentsByIDs(deptIDs); err == nil {
			deptMap = dm
		}
	}

	out := make([]model.AccountChangeRequest, len(list))
	for i, item := range list {
		if u, ok := userMap[item.UserID]; ok {
			item.Username = u.Username
			item.UserNo = u.UserNo
			item.CurrentRealName = u.RealName
			item.CurrentTitle = u.Title
			item.UserStatus = u.Status
			item.DeactivatedReason = u.DeactivatedReason
			if h, hOk := hospMap[u.HospitalID]; hOk {
				item.HospitalName = h.Name
			}
			if d, dOk := deptMap[u.DepartmentID]; dOk {
				item.DepartmentName = d.Name
			}
		} else if h, hOk := hospMap[item.HospitalID]; hOk {
			item.HospitalName = h.Name
		}

		if item.RequestType == AccountRequestTypeResignation && item.Status == AccountRequestStatusPending {
			if summary, sErr := repository.DefaultAccountChangeRepository.GetOffboardingWorkloadSummary(item.UserID, item.UserRole); sErr == nil {
				item.OffboardingSummary = summary
			}
		}

		if maskPII {
			item.OldIDCard = maskGovernanceIDCard(item.OldIDCard)
			item.NewIDCard = maskGovernanceIDCard(item.NewIDCard)
		}
		out[i] = item
	}
	return out
}

// ListMyRequests 查询指定用户提交的账号治理工单并填充关联展示信息。
func (s *AccountGovernanceService) ListMyRequests(userID uint64) ([]model.AccountChangeRequest, error) {
	list, err := repository.DefaultAccountChangeRepository.ListByUserID(userID, 50)
	if err != nil {
		return nil, err
	}
	return s.EnrichRequests(list, false), nil
}

// ListAllRequests 管理员查询全量账号治理工单及待审批计数。
func (s *AccountGovernanceService) ListAllRequests(status, reqType, keyword string) ([]model.AccountChangeRequest, int64, error) {
	list, err := repository.DefaultAccountChangeRepository.ListAll(status, reqType, keyword, 100)
	if err != nil {
		return nil, 0, err
	}
	pendingCount, _ := repository.DefaultAccountChangeRepository.CountPending()
	return s.EnrichRequests(list, false), pendingCount, nil
}

// GetOffboardingSummaryByParam 按 ID/工号/用户名查询离职交接工作量摘要。
func (s *AccountGovernanceService) GetOffboardingSummaryByParam(paramID string) (*model.OffboardingWorkloadSummary, error) {
	u, err := repository.DefaultUserRepository.FindUserByIDOrNoOrUsername(paramID)
	if err != nil || u == nil {
		return nil, newServiceError(404, "用户不存在")
	}
	summary, sErr := repository.DefaultAccountChangeRepository.GetOffboardingWorkloadSummary(u.ID, u.Role)
	if sErr != nil {
		return nil, newServiceError(500, "统计离职交接工作量失败")
	}
	return summary, nil
}

// AdminDirectResignByParam 按 ID/工号/用户名办理管理员直接离职注销归档。
func (s *AccountGovernanceService) AdminDirectResignByParam(paramID string, adminID uint64, input AdminResignInput, clientIP, userAgent string) (*OffboardingExecResult, error) {
	u, err := repository.DefaultUserRepository.FindUserByIDOrNoOrUsername(paramID)
	if err != nil || u == nil {
		return nil, newServiceError(404, "用户不存在")
	}
	return s.AdminDirectResign(u.ID, adminID, input, clientIP, userAgent)
}
