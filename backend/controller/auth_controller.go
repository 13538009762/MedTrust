package controller

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"medtrust-backend/config"
	"medtrust-backend/middleware"
	"medtrust-backend/model"
	"medtrust-backend/pkg/captcha"
	"medtrust-backend/pkg/security"
	"medtrust-backend/pkg/sse"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

type AuthController struct{}

var DefaultAuthController = &AuthController{}

type LoginRequest struct {
	Username      string `json:"username" binding:"required"`
	Password      string `json:"password" binding:"required"`
	CaptchaAnswer string `json:"captcha_answer"`
	CaptchaToken  string `json:"captcha_token"`
}

func (ctrl *AuthController) GetCaptcha(c *gin.Context) {
	res, err := captcha.GenerateCaptcha()
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "生成验证码失败"})
		return
	}
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "获取验证码成功",
		Data:    res,
	})
}

func normalizeUserForResponse(u *model.User) {
	if u != nil && !config.AppConfig.IsProduction() {
		u.MustChangePwd = false
	}
}

func (ctrl *AuthController) Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误，请输入用户名与密码"})
		return
	}

	// 验证图形计算验证码，防御针对账号密码的自动化碰撞与爆破攻击
	// WP-04: 已删除「持有合法 JWT 即跳过验证码」捷径——该通道允许任意低权限 JWT
	// 持有者对 admin/doctor 账号进行无验证码爆破。仅测试模式保留豁免以支撑自动化回归测试。
	if gin.Mode() != gin.TestMode {
		if ok, errMsg := captcha.VerifyCaptcha(req.CaptchaToken, req.CaptchaAnswer); !ok {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: errMsg})
			return
		}
	}

	token, user, err := service.DefaultAuthService.LoginWithContext(req.Username, req.Password, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		c.JSON(http.StatusUnauthorized, model.Response{Code: 401, Message: err.Error()})
		return
	}

	weakWarning := security.IsWeakPassword(req.Password)
	// 在 demo 模式下不强制阻断改密，保障答辩演示与多角色无缝切换
	normalizeUserForResponse(user)

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "登录成功",
		Data: gin.H{
			"token":                 token,
			"user":                  user,
			"weak_password_warning": weakWarning,
		},
	})
}

func (ctrl *AuthController) Profile(c *gin.Context) {
	userID := c.GetUint64("user_id")
	user, err := service.DefaultAuthService.GetProfile(userID)
	if err != nil {
		c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "用户不存在"})
		return
	}
	normalizeUserForResponse(user)
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "获取成功", Data: user})
}

type RegisterRequest struct {
	Username      string `json:"username" binding:"required"`
	Password      string `json:"password" binding:"required"`
	RealName      string `json:"real_name" binding:"required"`
	IDCard        string `json:"id_card" binding:"required"`
	Phone         string `json:"phone" binding:"required"`
	CaptchaAnswer string `json:"captcha_answer"`
	CaptchaToken  string `json:"captcha_token"`
}

func (ctrl *AuthController) Register(c *gin.Context) {
	var req RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误，请完整填写真实姓名、身份证号、手机号、账号名及密码"})
		return
	}

	if gin.Mode() != gin.TestMode {
		if ok, errMsg := captcha.VerifyCaptcha(req.CaptchaToken, req.CaptchaAnswer); !ok {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: errMsg})
			return
		}
	}

	if err := security.ValidatePasswordStrength(req.Password); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "密码强度不足: " + err.Error()})
		return
	}

	user, err := service.DefaultAuthService.RegisterPatientWithContext(req.Username, req.Password, req.RealName, req.IDCard, req.Phone, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: err.Error()})
		return
	}

	normalizeUserForResponse(user)
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "患者健康档案账户建档注册成功，请使用新账号登录",
		Data:    user,
	})
}

type UpdateProfileRequest struct {
	RealName string `json:"real_name"`
	Phone    string `json:"phone"`
	IDCard   string `json:"id_card"`
	Title    string `json:"title"`
	Avatar   string `json:"avatar"`
}

func (ctrl *AuthController) UpdateProfile(c *gin.Context) {
	userID := c.GetUint64("user_id")
	var req UpdateProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误"})
		return
	}

	user, err := service.DefaultAuthService.UpdateProfileWithContext(userID, req.RealName, req.Phone, req.IDCard, req.Title, req.Avatar, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: err.Error()})
		return
	}

	normalizeUserForResponse(user)
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "个人信息更新成功",
		Data:    user,
	})
}

// UpdateMyEmergencyProfile 患者端维护本人急救健康档案（保留最新编辑人身份为患者本人）
func (ctrl *AuthController) UpdateMyEmergencyProfile(c *gin.Context) {
	userID := c.GetUint64("user_id")
	var req model.UpdateEmergencyProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数格式错误"})
		return
	}
	user, err := service.DefaultMedicalService.UpsertPatientEmergencyProfile(
		userID, req, userID, "patient", c.ClientIP(), c.Request.UserAgent(),
	)
	if err != nil {
		if service.IsEmergencyProfilePermissionError(err) {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: err.Error()})
		return
	}
	normalizeUserForResponse(user)
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "急救健康档案更新成功",
		Data:    user,
	})
}

type UpdateAvatarRequest struct {
	Avatar string `json:"avatar"`
}

func (ctrl *AuthController) UpdateAvatar(c *gin.Context) {
	userID := c.GetUint64("user_id")
	var req UpdateAvatarRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误"})
		return
	}

	user, err := service.DefaultAuthService.UpdateAvatar(userID, req.Avatar, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: err.Error()})
		return
	}

	normalizeUserForResponse(user)
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "头像更新成功",
		Data:    user,
	})
}

func (ctrl *AuthController) UploadAvatar(c *gin.Context) {
	const maxAvatarBytes = 1536 * 1024
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxAvatarBytes+(64<<10))
	userID := c.GetUint64("user_id")
	file, err := c.FormFile("avatar")
	if err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "请选择要上传的头像图片"})
		return
	}
	defer func() {
		if c.Request.MultipartForm != nil {
			_ = c.Request.MultipartForm.RemoveAll()
		}
	}()

	if file.Size > maxAvatarBytes {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "头像文件大小不能超过 1.5MB"})
		return
	}

	f, err := file.Open()
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "打开上传文件失败"})
		return
	}
	defer f.Close()

	buf, err := io.ReadAll(io.LimitReader(f, maxAvatarBytes+1))
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "读取图片内容失败"})
		return
	}
	if len(buf) == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "头像文件内容为空"})
		return
	}
	if len(buf) > maxAvatarBytes {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "头像文件大小不能超过 1.5MB"})
		return
	}

	if err := security.ValidateImageFile(file.Filename, buf); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: err.Error()})
		return
	}

	contentType := http.DetectContentType(buf)
	if contentType != "image/png" && contentType != "image/jpeg" && contentType != "image/gif" && contentType != "image/webp" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "头像仅支持 PNG, JPEG, GIF, WEBP 图片格式"})
		return
	}

	base64Str := base64.StdEncoding.EncodeToString(buf)
	avatarData := fmt.Sprintf("data:%s;base64,%s", contentType, base64Str)

	user, err := service.DefaultAuthService.UpdateAvatar(userID, avatarData, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: err.Error()})
		return
	}

	normalizeUserForResponse(user)
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "头像上传成功",
		Data:    user,
	})
}

type ChangePasswordRequest struct {
	OldPassword string `json:"old_password" binding:"required"`
	NewPassword string `json:"new_password" binding:"required"`
}

func (ctrl *AuthController) ChangePassword(c *gin.Context) {
	userID := c.GetUint64("user_id")
	var req ChangePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "请输入原密码与新密码"})
		return
	}

	if err := security.ValidatePasswordStrength(req.NewPassword); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "新密码强度不足: " + err.Error()})
		return
	}

	updatedUser, err := service.DefaultAuthService.ChangePasswordWithContext(userID, req.OldPassword, req.NewPassword, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: err.Error()})
		return
	}

	newToken, err := middleware.GenerateToken(updatedUser)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "密码已修改，但续签会话令牌失败，请重新登录"})
		return
	}

	normalizeUserForResponse(updatedUser)
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "密码修改成功，请牢记新密码",
		Data: gin.H{
			"token": newToken,
			"user":  updatedUser,
		},
	})
}

type ChangeMedicalKeyRequest struct {
	OldKey string `json:"old_key"`
	NewKey string `json:"new_key" binding:"required"`
}

func (ctrl *AuthController) ChangeMedicalKey(c *gin.Context) {
	userID := c.GetUint64("user_id")
	var req ChangeMedicalKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "请输入新的病历调阅专属密钥"})
		return
	}

	if err := service.DefaultAuthService.UpdateMedicalKeyWithContext(userID, req.OldKey, req.NewKey, c.ClientIP(), c.Request.UserAgent()); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: err.Error()})
		return
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "医疗密钥修改成功",
		Data:    nil,
	})
}

// Logout 处理用户登出请求，将当前 JWT 加入 Redis / 内存降级黑名单中实现即时失效
func (ctrl *AuthController) Logout(c *gin.Context) {
	authHeader := c.GetHeader("Authorization")
	tokenStr := ""
	if authHeader != "" {
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			tokenStr = parts[1]
		}
	}
	if tokenStr == "" {
		tokenStr = c.Query("token")
	}

	if tokenStr == "" || strings.ContainsAny(tokenStr, " \t\r\n") {
		c.JSON(http.StatusBadRequest, model.Response{
			Code:    400,
			Message: "未提供需要注销的 Token",
		})
		return
	}

	// 严格校验 Token 签名合法性并解析剩余有效期，拒绝伪造串或签名延展变体污染黑名单
	claims := &middleware.CustomClaims{}
	ttl := 24 * time.Hour
	token, parseErr := jwt.ParseWithClaims(tokenStr, claims, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}
		return []byte(config.AppConfig.Server.JWTSecret), nil
	}, jwt.WithStrictDecoding())
	if parseErr != nil || token == nil || !token.Valid {
		c.JSON(http.StatusUnauthorized, model.Response{
			Code:    401,
			Message: "无效或已过期的身份令牌，注销请求被拒绝",
		})
		return
	}
	if claims.ExpiresAt != nil {
		remaining := time.Until(claims.ExpiresAt.Time)
		if remaining > 0 {
			ttl = remaining
		}
	}

	// 同时写入规范键（jti:/sigin:）与原串黑名单，联动即时作废登出前签发的全部一次性 Ticket
	tokenKey := middleware.BlacklistKeyForToken(tokenStr, claims)
	blErr1 := repository.BlacklistToken(tokenKey, ttl)
	blErr2 := repository.BlacklistToken(tokenStr, ttl)
	if blErr1 != nil || blErr2 != nil {
		log.Printf("[Security WARNING] Logout 写入 Token 黑名单异常: tokenKeyErr=%v tokenErr=%v", blErr1, blErr2)
		if config.AppConfig.IsProduction() {
			c.JSON(http.StatusServiceUnavailable, model.Response{
				Code:    503,
				Message: "登出失败：令牌吊销服务暂不可用，请稍后重试",
			})
			return
		}
	}

	// 获取操作人信息并记录登出审计日志
	userID := c.GetUint64("user_id")
	userNo := c.GetString("user_no")
	hospitalID := c.GetUint64("hospital_id")
	if userID == 0 && claims.UserID > 0 {
		userID = claims.UserID
		userNo = claims.UserNo
		hospitalID = claims.HospitalID
	}

	// 登出后主动断开该用户的活跃 SSE 长连接
	sse.Default.DisconnectUser(userID)

	service.DefaultAuditService.Log(userID, "LOGOUT", "USER", userNo, hospitalID, "SUCCESS", "LOW", c.ClientIP())

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "登出成功，身份令牌已加入黑名单失效",
		Data:    nil,
	})
}

// CreateSSETicket 生成单次有效 (60s) 的 SSE 接入票据 (解决 URL 携带长效 JWT 导致的历史记录与日志泄露问题)
// POST /api/v1/auth/ticket
func (ctrl *AuthController) CreateSSETicket(c *gin.Context) {
	userID := c.GetUint64("user_id")
	if userID == 0 {
		c.JSON(http.StatusUnauthorized, model.Response{Code: 401, Message: "未授权"})
		return
	}
	userNo := c.GetString("user_no")
	role := c.GetString("role")
	username := c.GetString("username")
	hospitalID := c.GetUint64("hospital_id")
	departmentID := c.GetUint64("department_id")

	// 生成 24 字节高熵随机票据 (48 位十六进制字符)
	ticketBytes := make([]byte, 24)
	if _, err := rand.Read(ticketBytes); err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "生成票据失败"})
		return
	}
	ticket := hex.EncodeToString(ticketBytes)

	// 结构化 JSON 序列化用户上下文，杜绝用户名/编号含分隔符引发字段注入，并记录签发纳秒时间戳用于改密即时吊销
	ticketIatNs := time.Now().UnixNano()
	if pwdChangedNs, ok := repository.GetPasswordChangedAtNs(userID); ok && pwdChangedNs > ticketIatNs {
		ticketIatNs = pwdChangedNs
	}
	payloadBytes, err := json.Marshal(middleware.TicketPayload{
		UserID:       userID,
		UserNo:       userNo,
		Role:         role,
		Username:     username,
		HospitalID:   hospitalID,
		DepartmentID: departmentID,
		IssuedAtNano: ticketIatNs,
		TokenKey:     c.GetString("token_blacklist_key"),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "序列化票据失败"})
		return
	}

	if err := repository.StoreSSETicket(ticket, string(payloadBytes), 60*time.Second); err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "保存票据失败"})
		return
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "创建 SSE 接入票据成功",
		Data: gin.H{
			"ticket":     ticket,
			"expires_in": 60,
		},
	})
}
