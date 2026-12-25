package controller

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
	"medtrust-backend/service"
)

type RevokeItemDetail = service.RevokeItemDetail
type RevokeAllResultDTO = service.RevokeAllResult

func (ctrl *AccessController) RevokeAuthorization(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的授权 ID"})
		return
	}
	out := service.DefaultAccessPolicyService.RevokeAuthorization(id, c.GetUint64("user_id"), c.ClientIP())
	if out.IsDesync && out.Auth != nil {
		c.JSON(out.HTTPStatus, model.Response{
			Code:    out.HTTPStatus,
			Message: out.Message,
			Data: gin.H{
				"id":           out.Auth.ID,
				"auth_no":      out.Auth.AuthNo,
				"status":       "NEEDS_RECONCILIATION",
				"revoke_tx_id": out.TxID,
				"error":        out.ErrMsg,
			},
		})
		return
	}
	c.JSON(out.HTTPStatus, model.Response{Code: out.HTTPStatus, Message: out.Message, Data: out.Auth})
}

func (ctrl *AccessController) RevokeAllAuthorizations(c *gin.Context) {
	res, err := service.DefaultAccessPolicyService.RevokeAllAuthorizations(
		c.GetUint64("user_id"),
		c.GetHeader("X-Source"),
		c.ClientIP(),
		c.Request.UserAgent(),
	)
	if err != nil {
		respondServiceError(c, err, http.StatusInternalServerError)
		return
	}
	if res.Total == 0 {
		c.JSON(http.StatusOK, model.Response{Code: 200, Message: "当前名下暂无生效中的授权策略", Data: res})
		return
	}
	msg := fmt.Sprintf("一键撤销处理完毕：成功撤销 %d 份，失败 %d 份（详情已上链存证）", res.RevokedCount, res.FailedCount)
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: msg, Data: res})
}

func (ctrl *AccessController) RetryRevokeAuthorization(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的授权 ID"})
		return
	}
	out := service.DefaultAccessPolicyService.RetryRevokeAuthorization(id, c.GetUint64("user_id"), c.ClientIP())
	if out.IsDesync && out.Auth != nil {
		c.JSON(out.HTTPStatus, model.Response{
			Code:    out.HTTPStatus,
			Message: out.Message,
			Data: gin.H{
				"id":           out.Auth.ID,
				"status":       "NEEDS_RECONCILIATION",
				"revoke_tx_id": out.TxID,
			},
		})
		return
	}
	c.JSON(out.HTTPStatus, model.Response{Code: out.HTTPStatus, Message: out.Message, Data: out.Auth})
}

func (ctrl *AccessController) RetryFailedRevocations(c *gin.Context) {
	res, err := service.DefaultAccessPolicyService.RetryFailedRevocations(
		c.GetUint64("user_id"),
		c.GetHeader("X-Source"),
		c.ClientIP(),
		c.Request.UserAgent(),
	)
	if err != nil {
		respondServiceError(c, err, http.StatusInternalServerError)
		return
	}
	if res.Total == 0 {
		c.JSON(http.StatusOK, model.Response{Code: 200, Message: "当前名下没有需要重试的失败撤回条目", Data: res})
		return
	}
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: fmt.Sprintf("重试对账完成：成功确权撤销 %d 份，仍失败 %d 份", res.RevokedCount, res.FailedCount),
		Data:    res,
	})
}
