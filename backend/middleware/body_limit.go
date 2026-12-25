package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
)

// MaxBodySizeMiddleware 限制 HTTP 请求体最大字节数，防范大请求体内存耗尽 DoS
func MaxBodySizeMiddleware(maxBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if maxBytes <= 0 {
			c.Next()
			return
		}
		if c.Request.ContentLength > maxBytes {
			c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, model.Response{
				Code:    http.StatusRequestEntityTooLarge,
				Message: "请求体过大，超出系统安全限制",
			})
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
		c.Next()
	}
}
