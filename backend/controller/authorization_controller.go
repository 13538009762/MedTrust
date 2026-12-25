package controller

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
	"medtrust-backend/service"
)

type CreateAuthRequest struct {
	AuthTargetType string    `json:"auth_target_type" binding:"required"` // DOCTOR, HOSPITAL, ALL_DOCTORS
	AuthTargetID   uint64    `json:"auth_target_id"`                      // 当 ALL_DOCTORS 时可为 0
	ScopeType      string    `json:"scope_type" binding:"required"`       // ALL, SINGLE
	RecordID       uint64    `json:"record_id"`
	StartTime      time.Time `json:"start_time"`
	EndTime        time.Time `json:"end_time"`
	Days           int       `json:"days"`
}

func (ctrl *AccessController) CreateAuthorization(c *gin.Context) {
	var req CreateAuthRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误"})
		return
	}

	auth, msg, err := service.DefaultAccessPolicyService.CreateAuthorization(serviceCtx(c), service.CreateAuthInput{
		PatientID:      c.GetUint64("user_id"),
		AuthTargetType: req.AuthTargetType,
		AuthTargetID:   req.AuthTargetID,
		ScopeType:      req.ScopeType,
		RecordID:       req.RecordID,
		StartTime:      req.StartTime,
		EndTime:        req.EndTime,
		Days:           req.Days,
		ClientIP:       c.ClientIP(),
	})
	if err != nil {
		respondAccessPolicyError(c, err)
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: msg, Data: auth})
}

func (ctrl *AccessController) ListAuthorizations(c *gin.Context) {
	list, err := service.DefaultAccessPolicyService.ListAuthorizationsForCaller(
		c.GetUint64("user_id"),
		c.GetString("role"),
		c.Query("status"),
	)
	if err != nil {
		respondServiceError(c, err, http.StatusInternalServerError)
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: list})
}
