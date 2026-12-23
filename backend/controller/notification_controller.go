package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
	"medtrust-backend/pkg/sse"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

type NotificationController struct{}

var DefaultNotificationController = &NotificationController{}

// writeSSEEvent 为每次 SSE 写出设置 10 秒写超时并在出错后立即返回，避免半开死连接永久阻塞占满用户配额。
func writeSSEEvent(c *gin.Context, rc *http.ResponseController, payload string) error {
	if rc != nil {
		_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
	}
	_, err := fmt.Fprint(c.Writer, payload)
	if err == nil {
		c.Writer.Flush()
	}
	if rc != nil {
		_ = rc.SetWriteDeadline(time.Time{})
	}
	return err
}

// Stream 建立客户端 SSE 长连接
// GET /api/v1/notifications/stream?token=...
func (ctrl *NotificationController) Stream(c *gin.Context) {
	userIDVal, exists := c.Get("user_id")
	userID, ok := userIDVal.(uint64)
	if !exists || !ok || userID == 0 {
		c.JSON(http.StatusUnauthorized, model.Response{Code: 401, Message: "未授权访问：无效用户会话"})
		return
	}

	// 订阅用户通知通道
	ch := sse.Default.Subscribe(userID)
	if ch == nil {
		c.JSON(http.StatusServiceUnavailable, model.Response{Code: 503, Message: "实时通知通道并发连接数已达上限，请稍后重试"})
		return
	}
	defer sse.Default.Unsubscribe(userID, ch)

	// 获取 ResponseController 并先清除全局 WriteTimeout，具体每次写入时使用独立短超时保护
	rc := http.NewResponseController(c.Writer)
	_ = rc.SetWriteDeadline(time.Time{})

	// 设置 SSE 响应标头
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")

	// 发送初始握手确认
	if err := writeSSEEvent(c, rc, fmt.Sprintf("event: connected\ndata: {\"online\":true,\"user_id\":%d}\n\n", userID)); err != nil {
		return
	}

	// 启动心跳定时器（每25秒一次，保持 TCP 连接存活并及时探测断连）
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	notifyClose := c.Request.Context().Done()

	for {
		select {
		case <-notifyClose:
			return
		case event, ok := <-ch:
			if !ok {
				return
			}
			data, err := json.Marshal(event)
			if err == nil {
				if wErr := writeSSEEvent(c, rc, fmt.Sprintf("event: notify\ndata: %s\n\n", string(data))); wErr != nil {
					return
				}
			}
		case <-ticker.C:
			if wErr := writeSSEEvent(c, rc, fmt.Sprintf("event: heartbeat\ndata: {\"time\":%d}\n\n", time.Now().Unix())); wErr != nil {
				return
			}
		}
	}
}

// ConfirmAccessRequest 患者在线确认紧急访问申请 (POST /api/v1/access-requests/:req_no/confirm)
func (ctrl *NotificationController) ConfirmAccessRequest(c *gin.Context) {
	patientID := c.GetUint64("user_id")
	reqNo := c.Param("req_no")
	if reqNo == "" {
		reqNo = c.Param("id")
	}

	req, err := repository.DefaultAuthPolicyRepository.FindPatientAccessRequest(patientID, reqNo)
	if err != nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "未找到待确认的紧急访问申请记录"})
		return
	}

	if req.Status == "APPROVED" {
		c.JSON(http.StatusOK, model.Response{Code: 200, Message: "该申请已确认同意授权", Data: req})
		return
	}

	// 自动颁发生效授权策略
	now := time.Now()
	startTime := now
	endTime := now.Add(24 * time.Hour)
	authNo := fmt.Sprintf("AUTH%s%04d", now.Format("20060102150405"), req.ID%10000)

	txID, _, _ := service.CommitAssetWithCompensation("AUTHORIZATION", authNo, map[string]interface{}{
		"auth_no":     authNo,
		"patient_id":  patientID,
		"target_type": "DOCTOR",
		"target_id":   req.DoctorID,
		"scope":       req.ScopeType,
		"record_id":   req.RecordID,
		"status":      "ACTIVE",
		"expire_time": endTime.Format(time.RFC3339),
		"timestamp":   now.Format(time.RFC3339),
	})

	auth := model.Authorization{
		AuthNo:         authNo,
		PatientID:      patientID,
		AuthTargetType: "DOCTOR",
		AuthTargetID:   req.DoctorID,
		ScopeType:      req.ScopeType,
		RecordID:       req.RecordID,
		StartTime:      startTime,
		EndTime:        endTime,
		Status:         "ACTIVE",
		FabricTxID:     txID,
		CreatedAt:      now,
	}
	_ = repository.DefaultAuthPolicyRepository.CreateAuthorization(&auth)

	req.Status = "APPROVED"
	req.Decision = "ALLOWED"
	_ = repository.DefaultAuthPolicyRepository.SaveAccessRequest(req)

	if service.DefaultAuditService != nil {
		service.DefaultAuditService.Log(patientID, "APPROVE_CONSENT", "AUTH", authNo, 0, "SUCCESS", "LOW", c.ClientIP())
	}

	// SSE 实时推送到医生工作台
	sse.Default.Publish(req.DoctorID, sse.NotifyEvent{
		Type:  "request_approved",
		Title: "紧急访问申请已获患者确认同意",
		Message: fmt.Sprintf("申请单 %s 已获患者在线核准同意，临时调阅凭证已生效并在区块链存证", req.RequestNo),
		Payload: map[string]interface{}{
			"request_id": req.ID,
			"request_no": req.RequestNo,
			"auth_no":    authNo,
			"record_id":  req.RecordID,
		},
	})

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "患者已在线确认同意紧急访问，授权凭证已在区块链存证激活",
		Data:    auth,
	})
}

// EmergencyFeedback 患者对 Break-Glass 紧急访问的知情确认或投诉异议反馈接口
func (ctrl *NotificationController) EmergencyFeedback(c *gin.Context) {
	DefaultAccessController.PatientFeedback(c)
}

// ListNotifications 获取当前用户的实时通知/待办事项列表 (GET /api/v1/notifications)
func (ctrl *NotificationController) ListNotifications(c *gin.Context) {
	userID := c.GetUint64("user_id")
	userRole := c.GetString("role")

	list := make([]map[string]interface{}, 0)

	switch userRole {
	case "patient":
		reqs, _ := repository.DefaultAuthPolicyRepository.FindPendingRequestsByPatient(userID, 15)
		for _, r := range reqs {
			msg := fmt.Sprintf("医生发起了关于就诊记录 #%d 的跨院调阅申请，等待您的知情确认", r.RecordID)
			if r.ScopeType == "ALL" || r.RecordID == 0 {
				msg = "医生发起了您全部健康档案的跨院调阅申请，等待您的知情确认"
			}
			list = append(list, map[string]interface{}{
				"id":         r.ID,
				"biz_key":    fmt.Sprintf("access_request:%d", r.ID),
				"type":       "access_request",
				"title":      "跨院病历调阅申请待确认",
				"message":    msg,
				"created_at": r.CreatedAt,
				"payload":    r,
			})
		}

		emgs, _ := repository.DefaultEmergencyRepository.FindPendingFeedbackEventsByPatient(userID, 15)
		for _, e := range emgs {
			list = append(list, map[string]interface{}{
				"id":         e.ID,
				"biz_key":    fmt.Sprintf("break_glass:%s", e.EventNo),
				"type":       "break_glass",
				"title":      "紧急救治调阅事后知情通知",
				"message":    fmt.Sprintf("您的就诊记录发生紧急破窗调阅（原因：%s），请核实并提供反馈", e.EmergencyReason),
				"created_at": e.CreatedAt,
				"payload":    e,
			})
		}

	case "doctor":
		since := time.Now().Add(-7 * 24 * time.Hour)
		reqs, _ := repository.DefaultAuthPolicyRepository.ListRecentProcessedRequestsByDoctor(userID, since, 15)
		for _, r := range reqs {
			nType := "request_approved"
			title := "跨院调阅申请已获患者同意"
			msg := fmt.Sprintf("申请单 %s 已获患者核准，您现可调阅相关病历", r.RequestNo)
			if r.Status == "REJECTED" {
				nType = "request_rejected"
				title = "跨院调阅申请已被患者驳回"
				msg = fmt.Sprintf("申请单 %s 已被患者驳回，如属紧急救治请依法走应急流程", r.RequestNo)
			}
			list = append(list, map[string]interface{}{
				"id":         r.ID,
				"biz_key":    fmt.Sprintf("access_request_result:%s:%s", r.Status, r.RequestNo),
				"type":       nType,
				"title":      title,
				"message":    msg,
				"created_at": r.CreatedAt,
				"payload":    r,
			})
		}

	case "technician":
		hospID := c.GetUint64("hospital_id")
		if hospID == 0 {
			if u, err := repository.DefaultUserRepository.FindByID(userID); err == nil && u != nil {
				hospID = u.HospitalID
			}
		}
		if hospID > 0 {
			orders, _ := repository.DefaultExamOrderRepository.ListExamOrdersByFilter("PENDING", hospID, 0)
			if len(orders) > 15 {
				orders = orders[:15]
			}
			for _, o := range orders {
				list = append(list, map[string]interface{}{
					"id":         o.ID,
					"biz_key":    fmt.Sprintf("exam_order:%s", o.OrderNo),
					"type":       "exam_order_pending",
					"title":      "本院待接单医技检查申请",
					"message":    fmt.Sprintf("检查申请单 %s（%s）等待接单执行", o.OrderNo, o.ExamItem),
					"created_at": o.CreatedAt,
					"payload": map[string]interface{}{
						"id":        o.ID,
						"order_no":  o.OrderNo,
						"exam_item": o.ExamItem,
						"status":    o.Status,
					},
				})
			}
		}

	case "supervisor":
		emgs, _ := repository.DefaultEmergencyRepository.ListPendingAuditEvents(20)
		for _, e := range emgs {
			nType := "emergency_audit_pending"
			title := "紧急破窗事件待合规审核"
			msg := fmt.Sprintf("事件单 %s（原因：%s）等待卫健监管审核裁决", e.EventNo, e.EmergencyReason)
			if e.AuditStatus == "UNDER_INVESTIGATION" && e.PatientFeedback == "OBJECTED" {
				nType = "emergency_reopened"
				title = "患者异议破窗事件待复核"
				msg = fmt.Sprintf("事件单 %s 收到患者异议，处于调查复核状态，请及时裁决", e.EventNo)
			}
			list = append(list, map[string]interface{}{
				"id":         e.ID,
				"biz_key":    fmt.Sprintf("emergency_event:%s", e.EventNo),
				"type":       nType,
				"title":      title,
				"message":    msg,
				"created_at": e.UpdatedAt,
				"payload":    e,
			})
		}

	case "admin":
		pendingReqs, _ := repository.DefaultAccountChangeRepository.ListAll("PENDING", "", "", 20)
		for _, r := range pendingReqs {
			nType := "account_request_submitted"
			title := "新实名信息变更工单待审批"
			msg := fmt.Sprintf("工单 %s（原因：%s）等待管理员核验审批", r.RequestNo, r.Reason)
			if r.RequestType == service.AccountRequestTypeResignation {
				title = "新离职注销审批工单待处理"
				msg = fmt.Sprintf("离职注销工单 %s（原因：%s）等待管理员核验交接", r.RequestNo, r.Reason)
			}
			list = append(list, map[string]interface{}{
				"id":         r.ID,
				"biz_key":    fmt.Sprintf("account_request_pending:%s", r.RequestNo),
				"type":       nType,
				"title":      title,
				"message":    msg,
				"created_at": r.CreatedAt,
				"payload":    r,
			})
		}
	}

	if service.IsGovernedStaffRole(userRole) {
		since := time.Now().Add(-7 * 24 * time.Hour)
		reviewed, _ := repository.DefaultAccountChangeRepository.ListRecentReviewedByUserID(userID, since, 15)
		for _, r := range reviewed {
			typeLabel := "实名信息变更"
			if r.RequestType == service.AccountRequestTypeResignation {
				typeLabel = "离职注销"
			}
			nType := "account_request_approved"
			title := fmt.Sprintf("%s申请已通过", typeLabel)
			msg := fmt.Sprintf("工单 %s 已获管理员核准生效", r.RequestNo)
			if r.Status == service.AccountRequestStatusRejected {
				nType = "account_request_rejected"
				title = fmt.Sprintf("%s申请已被驳回", typeLabel)
				msg = fmt.Sprintf("工单 %s 未获通过，意见：%s", r.RequestNo, r.ReviewComment)
			}
			createdAt := r.UpdatedAt
			if r.ReviewedAt != nil {
				createdAt = *r.ReviewedAt
			}
			list = append(list, map[string]interface{}{
				"id":         r.ID,
				"biz_key":    fmt.Sprintf("account_request_result:%s:%s", r.Status, r.RequestNo),
				"type":       nType,
				"title":      title,
				"message":    msg,
				"created_at": createdAt,
				"payload":    r,
			})
		}
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "获取通知列表成功",
		Data:    list,
	})
}
