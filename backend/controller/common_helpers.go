package controller

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
)

// maskPhone 手机号前三后四脱敏 (中四位掩码)
func maskPhone(phone string) string {
	runes := []rune(phone)
	if len(runes) <= 7 {
		return phone
	}
	return string(runes[:3]) + "****" + string(runes[len(runes)-4:])
}

// maskIDCard 居民身份证号前六后四脱敏 (中八位掩码)
func maskIDCard(idCard string) string {
	runes := []rune(idCard)
	if len(runes) <= 10 {
		return idCard
	}
	return string(runes[:6]) + "********" + string(runes[len(runes)-4:])
}

// parsePagination 解析标准分页入参 (page, page_size) 并计算 DB 偏移量 offset
func parsePagination(c *gin.Context, defaultPageSize int) (page int, pageSize int, offset int) {
	if defaultPageSize <= 0 {
		defaultPageSize = 20
	}
	page, _ = strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ = strconv.Atoi(c.DefaultQuery("page_size", strconv.Itoa(defaultPageSize)))

	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = defaultPageSize
	}
	offset = (page - 1) * pageSize
	return page, pageSize, offset
}

// respondError 统一异常响应快捷封装
func respondError(c *gin.Context, httpStatus int, code int, message string) {
	c.JSON(httpStatus, model.Response{
		Code:    code,
		Message: message,
	})
}
