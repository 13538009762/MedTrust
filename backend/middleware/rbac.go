package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
)

// IsTechnicianUsername 沿用四角色枚举（doctor/patient/admin/supervisor），通过 tech_* 用户名约定识别医技账号
func IsTechnicianUsername(username string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(username)), "tech_")
}

// RejectTechnicianClinicalAccess 强制拦截医技账号越权调用临床开单、病历上传、紧急破窗、调阅申请、密钥解锁及 AI 诊断等接口
func RejectTechnicianClinicalAccess() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetString("role") == "doctor" && IsTechnicianUsername(c.GetString("username")) {
			c.AbortWithStatusJSON(http.StatusForbidden, model.Response{
				Code:    403,
				Message: "RBAC 权限拦截：医技账号仅限使用检验/影像检查工作台，禁止执行临床诊疗、紧急破窗、授权申请或 AI 诊断操作",
			})
			return
		}
		c.Next()
	}
}

func RequireRoles(roles ...string) gin.HandlerFunc {
	roleMap := make(map[string]struct{})
	for _, r := range roles {
		roleMap[r] = struct{}{}
	}

	return func(c *gin.Context) {
		currentRole, exists := c.Get("role")
		roleStr, ok := currentRole.(string)
		if !exists || !ok || roleStr == "" {
			c.AbortWithStatusJSON(http.StatusForbidden, model.Response{
				Code:    403,
				Message: "无权访问：未识别的用户角色",
			})
			return
		}
		if _, allowed := roleMap[roleStr]; !allowed {
			c.AbortWithStatusJSON(http.StatusForbidden, model.Response{
				Code:    403,
				Message: "RBAC 权限拦截：您当前角色无法执行此操作",
			})
			return
		}
		c.Next()
	}
}
