package middleware

import (
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/authjwt"
	"medtrust-backend/repository"
)

// TicketPayload 一次性接入票据序列化载荷（类型别名指向纯包 pkg/authjwt，保持向后兼容）
type TicketPayload = authjwt.TicketPayload

// BlacklistKeyForToken 生成抗 Base64URL 签名延展性的规范 JWT 黑名单键（委托至 pkg/authjwt）
func BlacklistKeyForToken(tokenStr string, claims *CustomClaims) string {
	return authjwt.BlacklistKeyForToken(tokenStr, claims)
}

var (
	ticketAllowedMedicalFilePathRe   = regexp.MustCompile(`^/api/v1/medical-files/[0-9]+/(view|download)$`)
	ticketAllowedMedicalRecordDownRe = regexp.MustCompile(`^/api/v1/medical-records/[0-9]+/download$`)
)

func isTicketAllowedEndpoint(method, path string) bool {
	if method != http.MethodGet {
		return false
	}
	return path == "/api/v1/notifications/stream" ||
		ticketAllowedMedicalFilePathRe.MatchString(path) ||
		ticketAllowedMedicalRecordDownRe.MatchString(path)
}

func isUserDisabled(userID uint64) bool {
	if userID == 0 {
		return false
	}
	status, ok := repository.GetUserStatus(userID)
	if !ok && repository.DB != nil {
		st, err := repository.DefaultUserRepository.FindUserStatusByID(userID)
		if err != nil {
			// 安全兜底（Fail-Closed）：用户不存在或数据库查询异常时拒绝放行
			return true
		}
		status = st
		repository.CacheUserStatus(userID, status, 60*time.Second)
	}
	return status == "DISABLED"
}

func isMustChangePassword(userID uint64, claimFlag bool) bool {
	if !config.AppConfig.IsProduction() || userID == 0 {
		return false
	}
	if mustChange, ok := repository.GetUserMustChangePwd(userID); ok {
		return mustChange
	}
	if repository.DB != nil {
		mustChange, err := repository.DefaultUserRepository.FindMustChangePwdByID(userID)
		if err != nil {
			// 安全兜底（Fail-Closed）：查询失败时保守按需改密受限处理
			return true
		}
		repository.CacheUserMustChangePwd(userID, mustChange, 60*time.Second)
		return mustChange
	}
	return claimFlag
}

func isDisabledUserAllowedEndpoint(method, path string) bool {
	return method == http.MethodPost && path == "/api/v1/auth/logout"
}

func isPasswordChangeAllowedEndpoint(method, path string) bool {
	if method == http.MethodPut && path == "/api/v1/auth/password" {
		return true
	}
	if method == http.MethodPost && path == "/api/v1/auth/logout" {
		return true
	}
	if method == http.MethodGet && path == "/api/v1/auth/profile" {
		return true
	}
	return false
}

// CustomClaims 类型别名指向纯包 pkg/authjwt，保持向后兼容
type CustomClaims = authjwt.CustomClaims

func isIssuedAtRevokedByPasswordChange(userID uint64, issuedAtNs int64) bool {
	if userID == 0 {
		return false
	}
	pwdChangedNs, ok := repository.GetPasswordChangedAtNs(userID)
	if !ok && repository.DB != nil {
		ns, err := repository.DefaultUserRepository.FindPasswordChangedAtNsByID(userID)
		if err != nil {
			// 安全兜底（Fail-Closed）：用户已注销或数据库核验异常时视为凭证失效
			return true
		}
		pwdChangedNs = ns
		repository.CachePasswordChangedAtNs(userID, pwdChangedNs, 60*time.Second)
	}
	if pwdChangedNs <= 0 {
		return false
	}
	return issuedAtNs < pwdChangedNs
}

func isTokenRevokedByPasswordChange(userID uint64, claims *CustomClaims) bool {
	if userID == 0 || claims == nil {
		return false
	}
	tokenIatNs := claims.IssuedAtNano
	if tokenIatNs == 0 && claims.IssuedAt != nil {
		tokenIatNs = claims.IssuedAt.Time.UnixNano()
	}
	return isIssuedAtRevokedByPasswordChange(userID, tokenIatNs)
}

func GenerateToken(u *model.User) (string, error) {
	if u == nil {
		return authjwt.GenerateToken(authjwt.TokenSubject{}, config.AppConfig.Server.JWTSecret, config.AppConfig.Server.JWTExpireHours)
	}
	return authjwt.GenerateToken(authjwt.TokenSubject{
		UserID:              u.ID,
		UserNo:              u.UserNo,
		Username:            u.Username,
		Role:                u.Role,
		HospitalID:          u.HospitalID,
		DepartmentID:        u.DepartmentID,
		MustChangePwd:       u.MustChangePwd,
		PasswordChangedAtNs: u.PasswordChangedAtNs,
	}, config.AppConfig.Server.JWTSecret, config.AppConfig.Server.JWTExpireHours)
}

func JWTAuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 1. 优先检查单次有效票据 Ticket (仅限 GET /notifications/stream 及 GET /medical-files/:id/(view|download))
		if ticket := c.Query("ticket"); ticket != "" {
			if !isTicketAllowedEndpoint(c.Request.Method, c.Request.URL.Path) {
				c.AbortWithStatusJSON(http.StatusForbidden, model.Response{
					Code:    403,
					Message: "安全拦截：一次性接入票据仅允许用于 GET 实时通知流与附件浏览/下载接口",
				})
				return
			}
			if data, ok := repository.ConsumeSSETicket(ticket); ok {
				var tp TicketPayload
				if err := json.Unmarshal([]byte(data), &tp); err == nil && tp.UserID > 0 && tp.Role != "" {
					// 校验签发该票据的原会话是否已主动登出
					if tp.TokenKey != "" && repository.IsTokenBlacklisted(tp.TokenKey) {
						c.AbortWithStatusJSON(http.StatusUnauthorized, model.Response{
							Code:    401,
							Message: "原会话已登出，接入票据已失效，请重新登录",
						})
						return
					}
					// 校验改密/重置密码后的票据吊销（改密前签发的 Ticket 立即失效）
					if isIssuedAtRevokedByPasswordChange(tp.UserID, tp.IssuedAtNano) {
						c.AbortWithStatusJSON(http.StatusUnauthorized, model.Response{
							Code:    401,
							Message: "密码已修改或重置，原接入票据已失效，请重新登录",
						})
						return
					}
					// 检查用户封禁状态 (含缓存未命中时回源 MySQL 兜底)
					if isUserDisabled(tp.UserID) {
						c.AbortWithStatusJSON(http.StatusForbidden, model.Response{
							Code:    403,
							Message: "您的账号已被监管机构停用封禁，禁止继续执行系统操作",
							Data:    gin.H{"reason": "ACCOUNT_DISABLED"},
						})
						return
					}
					if isMustChangePassword(tp.UserID, false) {
						c.AbortWithStatusJSON(http.StatusForbidden, model.Response{
							Code:    403,
							Message: "安全拦截：首次登录或使用临时密码必须先修改密码后方可访问业务资源",
						})
						return
					}

					c.Set("user_id", tp.UserID)
					c.Set("user_no", tp.UserNo)
					c.Set("username", tp.Username)
					c.Set("role", tp.Role)
					c.Set("hospital_id", tp.HospitalID)
					c.Set("department_id", tp.DepartmentID)
					c.Next()
					return
				}
			}
			c.AbortWithStatusJSON(http.StatusUnauthorized, model.Response{
				Code:    401,
				Message: "SSE 接入票据无效或已过期，请重新申请",
			})
			return
		}

		authHeader := c.GetHeader("Authorization")
		tokenStr := ""

		if authHeader != "" {
			parts := strings.SplitN(authHeader, " ", 2)
			if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
				tokenStr = parts[1]
			} else {
				c.AbortWithStatusJSON(http.StatusUnauthorized, model.Response{
					Code:    401,
					Message: "Token 格式错误 (Bearer {token})",
				})
				return
			}
		} else {
			// 支持 URL Query token (供 <img> / 浏览器附件直接下载安全鉴权)
			// 生产模式一律拒绝：URL 中的长效 JWT 会经访问日志、Referer、浏览器历史泄露，
			// 前端已改为先 POST /auth/ticket 取一次性票据，再以 ?ticket= 访问。
			tokenStr = c.Query("token")
			if tokenStr != "" {
				if config.AppConfig.IsProduction() {
					c.AbortWithStatusJSON(http.StatusForbidden, model.Response{
						Code:    403,
						Message: "生产环境禁止在 URL 中明文传递 Token，请先 POST /api/v1/auth/ticket 获取一次性 Ticket 后以 ?ticket= 访问",
					})
					return
				}
				if !isTicketAllowedEndpoint(c.Request.Method, c.Request.URL.Path) {
					c.AbortWithStatusJSON(http.StatusUnauthorized, model.Response{
						Code:    401,
						Message: "安全拦截：URL 仅允许用于 GET 实时通知流与附件浏览/下载接口，请使用 Authorization: Bearer 标头传递令牌",
					})
					return
				}
				log.Printf("[Security WARNING (Demo Mode)] 检测到通过 URL 携带 JWT Token 访问 %s，建议升级为一次性 Ticket 鉴权", c.Request.URL.Path)
			}
		}

		if tokenStr == "" || strings.ContainsAny(tokenStr, " \t\r\n") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, model.Response{
				Code:    401,
				Message: "未提供认证 Token，请先登录",
			})
			return
		}

		// 先启用严格 Base64URL 解码与 HMAC 签名校验，阻断未用填充位改写及换行注入绕过黑名单
		claims, err := authjwt.ParseToken(tokenStr, config.AppConfig.Server.JWTSecret)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, model.Response{
				Code:    401,
				Message: "无效或已过期的身份令牌",
			})
			return
		}

		// 检查规范黑名单键（jti:/sigin:）与原串是否已被注销
		tokenKey := BlacklistKeyForToken(tokenStr, claims)
		if repository.IsTokenBlacklisted(tokenKey) || repository.IsTokenBlacklisted(tokenStr) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, model.Response{
				Code:    401,
				Message: "身份令牌已登出失效，请重新登录",
			})
			return
		}

		// 检查该用户改密/重置密码后旧令牌是否已被撤销
		if isTokenRevokedByPasswordChange(claims.UserID, claims) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, model.Response{
				Code:    401,
				Message: "密码已修改或重置，原身份令牌已失效，请重新登录",
			})
			return
		}

		// 实时核验账号状态 (通过 Redis / MemoryCache 高频削峰，仅在缓存未命中时回源 MySQL)
		if isUserDisabled(claims.UserID) && !isDisabledUserAllowedEndpoint(c.Request.Method, c.Request.URL.Path) {
			c.AbortWithStatusJSON(http.StatusForbidden, model.Response{
				Code:    403,
				Message: "您的账号已被监管机构停用封禁，禁止继续执行系统操作",
				Data:    gin.H{"reason": "ACCOUNT_DISABLED"},
			})
			return
		}
		if isMustChangePassword(claims.UserID, claims.MustChangePwd) && !isPasswordChangeAllowedEndpoint(c.Request.Method, c.Request.URL.Path) {
			c.AbortWithStatusJSON(http.StatusForbidden, model.Response{
				Code:    403,
				Message: "安全拦截：首次登录或使用临时密码必须先调用修改密码接口完成改密",
			})
			return
		}

		c.Set("user_id", claims.UserID)
		c.Set("user_no", claims.UserNo)
		c.Set("username", claims.Username)
		c.Set("role", claims.Role)
		c.Set("hospital_id", claims.HospitalID)
		c.Set("department_id", claims.DepartmentID)
		c.Set("token_blacklist_key", tokenKey)
		c.Next()
	}
}
