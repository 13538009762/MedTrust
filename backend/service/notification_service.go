package service

import (
	"fmt"
	"time"

	"medtrust-backend/repository"
)

type NotificationService struct{}

var DefaultNotificationService = &NotificationService{}

// ListNotifications 聚合当前登录角色的待办与实时通知列表。
func (s *NotificationService) ListNotifications(userID uint64, userRole string, hospitalID uint64) []map[string]interface{} {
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
		hospID := hospitalID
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
			if r.RequestType == AccountRequestTypeResignation {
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

	if IsGovernedStaffRole(userRole) {
		since := time.Now().Add(-7 * 24 * time.Hour)
		reviewed, _ := repository.DefaultAccountChangeRepository.ListRecentReviewedByUserID(userID, since, 15)
		for _, r := range reviewed {
			typeLabel := "实名信息变更"
			if r.RequestType == AccountRequestTypeResignation {
				typeLabel = "离职注销"
			}
			nType := "account_request_approved"
			title := fmt.Sprintf("%s申请已通过", typeLabel)
			msg := fmt.Sprintf("工单 %s 已获管理员核准生效", r.RequestNo)
			if r.Status == AccountRequestStatusRejected {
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

	return list
}
