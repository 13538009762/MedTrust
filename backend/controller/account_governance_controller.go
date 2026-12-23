package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

type AccountGovernanceController struct{}

var DefaultAccountGovernanceController = &AccountGovernanceController{}

type SubmitAccountRequestDTO struct {
	RequestType  string `json:"request_type" binding:"required"`
	NewRealName  string `json:"new_real_name"`
	NewIDCard    string `json:"new_id_card"`
	Reason       string `json:"reason" binding:"required"`
	ProofNote    string `json:"proof_note"`
	HandoverNote string `json:"handover_note"`
}

// SubmitMyRequest 执业/监管人员提交实名信息变更或离职注销审批工单
// POST /api/v1/auth/account-requests
func (ctrl *AccountGovernanceController) SubmitMyRequest(c *gin.Context) {
	userID := c.GetUint64("user_id")
	var dto SubmitAccountRequestDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误，请填写工单类型与申请原因"})
		return
	}

	req, err := service.DefaultAccountGovernanceService.SubmitRequest(userID, service.SubmitAccountRequestInput{
		RequestType:  dto.RequestType,
		NewRealName:  dto.NewRealName,
		NewIDCard:    dto.NewIDCard,
		Reason:       dto.Reason,
		ProofNote:    dto.ProofNote,
		HandoverNote: dto.HandoverNote,
	}, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		statusCode := http.StatusBadRequest
		if errors.Is(err, service.ErrDuplicatePendingAccountRequest) || errors.Is(err, service.ErrIDCardConflict) {
			statusCode = http.StatusConflict
		}
		c.JSON(statusCode, model.Response{Code: statusCode, Message: err.Error()})
		return
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "审批工单已提交，请等待系统管理员核验处理",
		Data:    req,
	})
}

// ListMyRequests 查询当前登录用户提交的账号治理审批工单列表
// GET /api/v1/auth/account-requests
func (ctrl *AccountGovernanceController) ListMyRequests(c *gin.Context) {
	userID := c.GetUint64("user_id")
	list, err := repository.DefaultAccountChangeRepository.ListByUserID(userID, 50)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "查询审批工单失败"})
		return
	}
	enriched := service.DefaultAccountGovernanceService.EnrichRequests(list, false)
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "查询成功",
		Data:    enriched,
	})
}

// CancelMyRequest 申请人撤回自己名下待审批工单
// POST /api/v1/auth/account-requests/:id/cancel
func (ctrl *AccountGovernanceController) CancelMyRequest(c *gin.Context) {
	userID := c.GetUint64("user_id")
	reqID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || reqID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的工单 ID"})
		return
	}

	if err := service.DefaultAccountGovernanceService.CancelRequest(reqID, userID, c.ClientIP(), c.Request.UserAgent()); err != nil {
		statusCode := http.StatusBadRequest
		if errors.Is(err, service.ErrAccountRequestNotFound) {
			statusCode = http.StatusNotFound
		} else if errors.Is(err, service.ErrAccountRequestAlreadyProcessed) {
			statusCode = http.StatusConflict
		}
		c.JSON(statusCode, model.Response{Code: statusCode, Message: err.Error()})
		return
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "工单已成功撤回",
		Data:    nil,
	})
}

// ListAllRequests 管理员查询全部实名变更与离职注销审批工单
// GET /api/v1/system/account-requests
func (ctrl *AccountGovernanceController) ListAllRequests(c *gin.Context) {
	status := strings.TrimSpace(c.Query("status"))
	reqType := strings.TrimSpace(c.Query("request_type"))
	keyword := strings.TrimSpace(c.Query("keyword"))

	list, err := repository.DefaultAccountChangeRepository.ListAll(status, reqType, keyword, 100)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "查询审批工单列表失败"})
		return
	}
	pendingCount, _ := repository.DefaultAccountChangeRepository.CountPending()
	enriched := service.DefaultAccountGovernanceService.EnrichRequests(list, false)

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "查询成功",
		Data: gin.H{
			"list":          enriched,
			"pending_count": pendingCount,
		},
	})
}

type ReviewAccountRequestDTO struct {
	Decision      string `json:"decision" binding:"required"`
	ReviewComment string `json:"review_comment"`
	ForceConfirm  bool   `json:"force_confirm"`
}

// ReviewRequest 管理员审核实名信息变更或离职注销工单
// POST /api/v1/system/account-requests/:id/review
func (ctrl *AccountGovernanceController) ReviewRequest(c *gin.Context) {
	reviewerID := c.GetUint64("user_id")
	reqID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || reqID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的工单 ID"})
		return
	}

	var dto ReviewAccountRequestDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误，请提供审批决策 decision"})
		return
	}

	req, resignResult, err := service.DefaultAccountGovernanceService.ReviewRequest(reqID, reviewerID, service.ReviewAccountRequestInput{
		Decision:      dto.Decision,
		ReviewComment: dto.ReviewComment,
		ForceConfirm:  dto.ForceConfirm,
	}, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		var handoverErr *service.OffboardingHandoverError
		if errors.As(err, &handoverErr) {
			c.JSON(http.StatusConflict, model.Response{
				Code:    409,
				Message: handoverErr.Error(),
				Data: gin.H{
					"require_handover_confirm": true,
					"summary":                  handoverErr.Summary,
				},
			})
			return
		}
		statusCode := http.StatusBadRequest
		if errors.Is(err, service.ErrAccountRequestNotFound) {
			statusCode = http.StatusNotFound
		} else if errors.Is(err, service.ErrAccountRequestAlreadyProcessed) || errors.Is(err, service.ErrIDCardConflict) || errors.Is(err, service.ErrUserAlreadyResigned) {
			statusCode = http.StatusConflict
		}
		c.JSON(statusCode, model.Response{Code: statusCode, Message: err.Error()})
		return
	}

	msg := "审批处理成功"
	if req.Status == service.AccountRequestStatusApproved {
		if req.RequestType == service.AccountRequestTypeIdentityUpdate {
			msg = "已核准实名信息变更，用户身份档案已同步更新"
		} else {
			msg = "已核准离职注销，账号已归档停用并完成在途授权清理"
		}
	} else if req.Status == service.AccountRequestStatusRejected {
		msg = "已驳回该审批工单并通知申请人"
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: msg,
		Data: gin.H{
			"request": req,
			"resign":  resignResult,
		},
	})
}

// GetOffboardingSummary 管理员查看指定执业/监管用户的离职待交接工作量与历史病历留存统计
// GET /api/v1/system/users/:id/offboarding-summary
func (ctrl *AccountGovernanceController) GetOffboardingSummary(c *gin.Context) {
	u, err := repository.DefaultUserRepository.FindUserByIDOrNoOrUsername(c.Param("id"))
	if err != nil || u == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "用户不存在"})
		return
	}
	summary, sErr := repository.DefaultAccountChangeRepository.GetOffboardingWorkloadSummary(u.ID, u.Role)
	if sErr != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "统计离职交接工作量失败"})
		return
	}
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "获取离职交接摘要成功",
		Data:    summary,
	})
}

type AdminResignDTO struct {
	Reason       string `json:"reason" binding:"required"`
	HandoverNote string `json:"handover_note"`
	ForceConfirm bool   `json:"force_confirm"`
}

// ResignUser 管理员直接办理医生/医技/监管账号离职注销归档
// POST /api/v1/system/users/:id/resign
func (ctrl *AccountGovernanceController) ResignUser(c *gin.Context) {
	adminID := c.GetUint64("user_id")
	u, err := repository.DefaultUserRepository.FindUserByIDOrNoOrUsername(c.Param("id"))
	if err != nil || u == nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "用户不存在"})
		return
	}

	var dto AdminResignDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误，请填写离职注销原因"})
		return
	}

	res, rErr := service.DefaultAccountGovernanceService.AdminDirectResign(u.ID, adminID, service.AdminResignInput{
		Reason:       dto.Reason,
		HandoverNote: dto.HandoverNote,
		ForceConfirm: dto.ForceConfirm,
	}, c.ClientIP(), c.Request.UserAgent())
	if rErr != nil {
		var handoverErr *service.OffboardingHandoverError
		if errors.As(rErr, &handoverErr) {
			c.JSON(http.StatusConflict, model.Response{
				Code:    409,
				Message: handoverErr.Error(),
				Data: gin.H{
					"require_handover_confirm": true,
					"summary":                  handoverErr.Summary,
				},
			})
			return
		}
		statusCode := http.StatusBadRequest
		if errors.Is(rErr, service.ErrUserAlreadyResigned) {
			statusCode = http.StatusConflict
		}
		c.JSON(statusCode, model.Response{Code: statusCode, Message: rErr.Error()})
		return
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "已办理离职注销归档，历史医疗记录与链上存证已永久保留",
		Data:    res,
	})
}
