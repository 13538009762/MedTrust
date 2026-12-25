package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/service"
)

type SupervisorController struct{}

var DefaultSupervisorController = &SupervisorController{}

func (ctrl *SupervisorController) Overview(c *gin.Context) {
	data := service.DefaultSupervisorService.GetOverview()
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "查询成功",
		Data:    data,
	})
}

func (ctrl *SupervisorController) ListEmergencyEvents(c *gin.Context) {
	list, err := service.DefaultSupervisorService.ListEmergencyEvents(
		c.Query("status"),
		c.GetString("role"),
		c.GetUint64("user_id"),
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "查询紧急访问事件失败: " + err.Error()})
		return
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
	pageStr := strings.TrimSpace(c.Query("page"))
	pageSizeStr := strings.TrimSpace(c.Query("page_size"))
	hasPagination := pageStr != "" || pageSizeStr != ""
	page, _ := strconv.Atoi(pageStr)
	pageSize, _ := strconv.Atoi(pageSizeStr)

	list, total, outPage, outPageSize, err := service.DefaultSupervisorService.ListAuditLogs(service.ListAuditLogsParams{
		OpType:        c.Query("operation_type"),
		RiskLevel:     c.Query("risk_level"),
		Keyword:       strings.TrimSpace(c.Query("keyword")),
		HasPagination: hasPagination,
		Page:          page,
		PageSize:      pageSize,
		CallerID:      c.GetUint64("user_id"),
		CallerRole:    c.GetString("role"),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "查询审计日志失败: " + err.Error()})
		return
	}

	if hasPagination {
		c.JSON(http.StatusOK, model.Response{
			Code:    200,
			Message: "查询成功",
			Data: gin.H{
				"list":      list,
				"total":     total,
				"page":      outPage,
				"page_size": outPageSize,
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

	res, err := service.DefaultSupervisorService.VerifyRecordForActor(
		recordID,
		c.GetUint64("user_id"),
		c.GetString("role"),
		c.GetHeader("X-Source"),
		c.ClientIP(),
		c.Request.UserAgent(),
	)
	if err != nil {
		var svcErr *service.ServiceError
		if errors.As(err, &svcErr) {
			c.JSON(svcErr.HTTPStatus, model.Response{Code: svcErr.Code, Message: svcErr.Message})
			return
		}
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: err.Error()})
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "防篡改核验完成", Data: res})
}

// SimulateTamper 真实触发数据库篡改演练 (答辩核心演示亮点，生产环境强制禁用)
func (ctrl *SupervisorController) SimulateTamper(c *gin.Context) {
	if config.AppConfig.IsProduction() {
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "安全拦截：生产环境已禁用数据库篡改演练接口"})
		return
	}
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

func (ctrl *SupervisorController) AccessHeatmap(c *gin.Context) {
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "获取全网调阅行为时空热力分布成功",
		Data:    service.DefaultSupervisorService.GetAccessHeatmapMatrix(),
	})
}

func (ctrl *SupervisorController) HospitalFlow(c *gin.Context) {
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "获取跨机构数据流向图数据成功",
		Data:    service.DefaultSupervisorService.GetHospitalFlows(),
	})
}

func (ctrl *SupervisorController) AuthFunnel(c *gin.Context) {
	totalRequests, handledRequests, approvedRequests, activeAuths := service.DefaultSupervisorService.GetAuthFunnelStats()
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

func (ctrl *SupervisorController) ListBlockchainTransactions(c *gin.Context) {
	page, pageSize, offset := parsePagination(c, 20)
	list, total, err := service.DefaultSupervisorService.ListBlockchainTransactions(
		c.Query("business_type"),
		c.Query("tx_id"),
		c.Query("status"),
		offset,
		pageSize,
	)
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
