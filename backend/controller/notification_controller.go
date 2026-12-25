package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
	"medtrust-backend/pkg/sse"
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

	ch := sse.Default.Subscribe(userID)
	if ch == nil {
		c.JSON(http.StatusServiceUnavailable, model.Response{Code: 503, Message: "实时通知通道并发连接数已达上限，请稍后重试"})
		return
	}
	defer sse.Default.Unsubscribe(userID, ch)

	rc := http.NewResponseController(c.Writer)
	_ = rc.SetWriteDeadline(time.Time{})

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")

	if err := writeSSEEvent(c, rc, fmt.Sprintf("event: connected\ndata: {\"online\":true,\"user_id\":%d}\n\n", userID)); err != nil {
		return
	}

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

// EmergencyFeedback 患者对 Break-Glass 紧急访问的知情确认或投诉异议反馈接口
func (ctrl *NotificationController) EmergencyFeedback(c *gin.Context) {
	DefaultAccessController.PatientFeedback(c)
}

// ListNotifications 获取当前用户的实时通知/待办事项列表 (GET /api/v1/notifications)
func (ctrl *NotificationController) ListNotifications(c *gin.Context) {
	list := service.DefaultNotificationService.ListNotifications(
		c.GetUint64("user_id"),
		c.GetString("role"),
		c.GetUint64("hospital_id"),
	)
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "获取通知列表成功",
		Data:    list,
	})
}
