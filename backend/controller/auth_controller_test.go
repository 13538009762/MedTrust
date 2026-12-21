package controller_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"medtrust-backend/config"
	"medtrust-backend/controller"
	"medtrust-backend/middleware"
	"medtrust-backend/model"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

// buildAuthTestEngine 构建完整带有 JWTAuthMiddleware 和 AuthController 的测试路由引擎
func buildAuthTestEngine() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()

	v1 := r.Group("/api/v1")
	{
		v1.POST("/auth/login", controller.DefaultAuthController.Login)
		v1.POST("/auth/register", controller.DefaultAuthController.Register)

		authGroup := v1.Group("")
		authGroup.Use(middleware.JWTAuthMiddleware())
		{
			authGroup.POST("/auth/logout", controller.DefaultAuthController.Logout)
			authGroup.GET("/auth/profile", controller.DefaultAuthController.Profile)
			authGroup.PUT("/auth/password", controller.DefaultAuthController.ChangePassword)
			authGroup.POST("/auth/ticket", controller.DefaultAuthController.CreateSSETicket)
		}
	}
	return r
}

func TestAuthLoginLogoutAndBlacklist(t *testing.T) {
	_, err := config.LoadConfig("../config/config.yaml")
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	db, err := repository.InitDB()
	if err != nil {
		t.Fatalf("连接数据库失败: %v", err)
	}
	repository.SeedInitialData(db)
	repository.InitRedis()

	engine := buildAuthTestEngine()

	// 1. 测试登录 doc_li / 123456
	loginPayload, _ := json.Marshal(map[string]string{
		"username": "doc_li",
		"password": "123456",
	})
	req := httptest.NewRequest("POST", "/api/v1/auth/login", bytes.NewReader(loginPayload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("登录请求失败, 期望 200, 实际 %d: %s", w.Code, w.Body.String())
	}

	var loginResp struct {
		Code int `json:"code"`
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &loginResp); err != nil || loginResp.Data.Token == "" {
		t.Fatalf("解析登录响应 Token 失败: %v", err)
	}
	token := loginResp.Data.Token

	// 2. 携带有效 Token 访问 /auth/profile
	reqProfile := httptest.NewRequest("GET", "/api/v1/auth/profile", nil)
	reqProfile.Header.Set("Authorization", "Bearer "+token)
	wProfile := httptest.NewRecorder()
	engine.ServeHTTP(wProfile, reqProfile)
	if wProfile.Code != http.StatusOK {
		t.Fatalf("携带有效 Token 获取个人信息失败, 期望 200, 实际 %d: %s", wProfile.Code, wProfile.Body.String())
	}

	// 3. 执行登出 POST /auth/logout
	reqLogout := httptest.NewRequest("POST", "/api/v1/auth/logout", nil)
	reqLogout.Header.Set("Authorization", "Bearer "+token)
	wLogout := httptest.NewRecorder()
	engine.ServeHTTP(wLogout, reqLogout)
	if wLogout.Code != http.StatusOK {
		t.Fatalf("执行登出失败, 期望 200, 实际 %d: %s", wLogout.Code, wLogout.Body.String())
	}

	// 4. 验证 Token 是否已被加入黑名单
	if !repository.IsTokenBlacklisted(token) {
		t.Fatalf("登出后 Token 未在黑名单中命中!")
	}

	// 5. 再次携带已注销的 Token 访问 /auth/profile，必须被拦截并返回 401
	reqProfileAfterLogout := httptest.NewRequest("GET", "/api/v1/auth/profile", nil)
	reqProfileAfterLogout.Header.Set("Authorization", "Bearer "+token)
	wProfileAfter := httptest.NewRecorder()
	engine.ServeHTTP(wProfileAfter, reqProfileAfterLogout)

	if wProfileAfter.Code != http.StatusUnauthorized {
		t.Fatalf("已注销的 Token 未被中间件拦截, 期望 401 Unauthorized, 实际 %d: %s", wProfileAfter.Code, wProfileAfter.Body.String())
	}

	var errResp model.Response
	_ = json.Unmarshal(wProfileAfter.Body.Bytes(), &errResp)
	if errResp.Code != 401 {
		t.Fatalf("响应结构体 Code 期望 401, 实际 %d", errResp.Code)
	}

	t.Logf("✅ 登出与 Token 黑名单拦截闭环验证通过: 登录 -> 鉴权通过 -> 登出加黑名单 -> 再次访问被拒(401)")
}

func TestAuthPasswordPolicyAndAdminSelfDisableGuard(t *testing.T) {
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("连接数据库失败: %v", err)
	}

	// 1. AuthService 注册与改密必须执行强密码校验（防止 6 位弱口令绕过）
	if _, err := service.DefaultAuthService.RegisterPatient("weak_pwd_user", "123456", "弱口令", "", ""); err == nil {
		t.Fatalf("RegisterPatient 应拒绝 6 位弱口令 '123456'")
	}
	if err := service.DefaultAuthService.ChangePassword(1, "old", "123456"); err == nil {
		t.Fatalf("ChangePassword 应拒绝 6 位弱口令 '123456'")
	}

	// 2. 管理员不得停用正在使用的自身账号
	ts := time.Now().UnixNano()
	adminUser := model.User{
		UserNo:   fmt.Sprintf("ADM_SELF_%d", ts),
		Username: fmt.Sprintf("adm_self_%d", ts),
		RealName: "自保管理员",
		Role:     "admin",
		Status:   "NORMAL",
	}
	repository.DB.Create(&adminUser)
	defer repository.DB.Unscoped().Delete(&adminUser)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.PUT("/api/v1/system/users/:id/status", func(c *gin.Context) {
		c.Set("user_id", adminUser.ID)
		c.Next()
	}, controller.DefaultSystemController.UpdateUserStatus)

	body, _ := json.Marshal(map[string]string{"status": "DISABLED"})
	req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/system/users/%d/status", adminUser.ID), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("管理员自停用应返回 400，实际: %d (%s)", w.Code, w.Body.String())
	}
}

func TestChangePassword_RevokesOldTokenAndReturnsValidNewToken(t *testing.T) {
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	db, err := repository.InitDB()
	if err != nil {
		t.Fatalf("连接数据库失败: %v", err)
	}
	repository.SeedInitialData(db)
	repository.InitRedis()

	// 在生产模式策略下验证 must_change_pwd 拦截 -> 改密无缝续期 -> 解锁全量接口
	prevEnv := config.AppConfig.AppEnv
	config.AppConfig.AppEnv = "production"
	defer func() {
		config.AppConfig.AppEnv = prevEnv
	}()

	ts := time.Now().UnixNano()
	oldPwd := "InitPass2026"
	newPwd := "RenewPass2026"
	pwdHash, err := bcrypt.GenerateFromPassword([]byte(oldPwd), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("生成初始密码哈希失败: %v", err)
	}
	testUser := model.User{
		UserNo:        fmt.Sprintf("PWD_RENEW_%d", ts),
		Username:      fmt.Sprintf("pwd_renew_%d", ts),
		PasswordHash:  string(pwdHash),
		RealName:      "改密续期测试员",
		Role:          "doctor",
		HospitalID:    1,
		DepartmentID:  1,
		MustChangePwd: true,
		Status:        "NORMAL",
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
	if err := repository.DB.Create(&testUser).Error; err != nil {
		t.Fatalf("创建测试用户失败: %v", err)
	}
	defer func() {
		repository.InvalidateUserMustChangePwd(testUser.ID)
		repository.InvalidateUserStatus(testUser.ID)
		repository.SecurityCache.Delete(fmt.Sprintf("%s%d", repository.UserPwdChangedPrefix, testUser.ID))
		repository.DB.Unscoped().Delete(&testUser)
	}()

	engine := buildAuthTestEngine()

	// 1. 登录获取 oldToken
	loginPayload, _ := json.Marshal(map[string]string{
		"username": testUser.Username,
		"password": oldPwd,
	})
	reqLogin := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginPayload))
	reqLogin.Header.Set("Content-Type", "application/json")
	wLogin := httptest.NewRecorder()
	engine.ServeHTTP(wLogin, reqLogin)
	if wLogin.Code != http.StatusOK {
		t.Fatalf("登录失败, 期望 200, 实际 %d: %s", wLogin.Code, wLogin.Body.String())
	}

	var loginResp struct {
		Code int `json:"code"`
		Data struct {
			Token string     `json:"token"`
			User  model.User `json:"user"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wLogin.Body.Bytes(), &loginResp); err != nil || loginResp.Data.Token == "" {
		t.Fatalf("解析登录响应失败: err=%v body=%s", err, wLogin.Body.String())
	}
	oldToken := loginResp.Data.Token
	if !loginResp.Data.User.MustChangePwd {
		t.Fatalf("生产环境下首次登录 user.must_change_pwd 应为 true")
	}

	// 2. 改密前尝试申请 SSE ticket 应被生产环境 must_change_pwd 拦截 (403)
	reqPreTicket := httptest.NewRequest(http.MethodPost, "/api/v1/auth/ticket", nil)
	reqPreTicket.Header.Set("Authorization", "Bearer "+oldToken)
	wPreTicket := httptest.NewRecorder()
	engine.ServeHTTP(wPreTicket, reqPreTicket)
	if wPreTicket.Code != http.StatusForbidden {
		t.Fatalf("must_change_pwd=true 期间访问 /auth/ticket 应返回 403, 实际 %d: %s", wPreTicket.Code, wPreTicket.Body.String())
	}

	// 3. 调用 PUT /api/v1/auth/password 修改密码 -> 断言 200 且返回新 token + user.must_change_pwd == false
	changePayload, _ := json.Marshal(map[string]string{
		"old_password": oldPwd,
		"new_password": newPwd,
	})
	reqChange := httptest.NewRequest(http.MethodPut, "/api/v1/auth/password", bytes.NewReader(changePayload))
	reqChange.Header.Set("Authorization", "Bearer "+oldToken)
	reqChange.Header.Set("Content-Type", "application/json")
	wChange := httptest.NewRecorder()
	engine.ServeHTTP(wChange, reqChange)
	if wChange.Code != http.StatusOK {
		t.Fatalf("修改密码失败, 期望 200, 实际 %d: %s", wChange.Code, wChange.Body.String())
	}

	var changeResp struct {
		Code int `json:"code"`
		Data struct {
			Token string     `json:"token"`
			User  model.User `json:"user"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wChange.Body.Bytes(), &changeResp); err != nil {
		t.Fatalf("解析改密响应失败: %v, body=%s", err, wChange.Body.String())
	}
	newToken := changeResp.Data.Token
	if newToken == "" {
		t.Fatalf("改密成功响应必须返回新 JWT data.token，实际 body=%s", wChange.Body.String())
	}
	if newToken == oldToken {
		t.Fatalf("改密返回的新 Token 不得与旧 Token 相同")
	}
	if changeResp.Data.User.MustChangePwd {
		t.Fatalf("改密成功后 data.user.must_change_pwd 必须为 false")
	}
	if changeResp.Data.User.Username != testUser.Username {
		t.Fatalf("改密成功后 data.user.username 期望 %s, 实际 %s", testUser.Username, changeResp.Data.User.Username)
	}

	// 4. 使用旧 Token 访问 /auth/profile -> 必须立即被吊销 (401)
	reqOldProfile := httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile", nil)
	reqOldProfile.Header.Set("Authorization", "Bearer "+oldToken)
	wOldProfile := httptest.NewRecorder()
	engine.ServeHTTP(wOldProfile, reqOldProfile)
	if wOldProfile.Code != http.StatusUnauthorized {
		t.Fatalf("改密后旧 Token 必须立即返回 401，实际 %d: %s", wOldProfile.Code, wOldProfile.Body.String())
	}

	// 5. 使用新 Token 访问 /auth/profile 与 /auth/ticket -> 均必须返回 200 OK
	reqNewProfile := httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile", nil)
	reqNewProfile.Header.Set("Authorization", "Bearer "+newToken)
	wNewProfile := httptest.NewRecorder()
	engine.ServeHTTP(wNewProfile, reqNewProfile)
	if wNewProfile.Code != http.StatusOK {
		t.Fatalf("改密后新 Token 访问 /auth/profile 应返回 200，实际 %d: %s", wNewProfile.Code, wNewProfile.Body.String())
	}

	reqNewTicket := httptest.NewRequest(http.MethodPost, "/api/v1/auth/ticket", nil)
	reqNewTicket.Header.Set("Authorization", "Bearer "+newToken)
	wNewTicket := httptest.NewRecorder()
	engine.ServeHTTP(wNewTicket, reqNewTicket)
	if wNewTicket.Code != http.StatusOK {
		t.Fatalf("改密后新 Token 申请 /auth/ticket 应返回 200，实际 %d: %s", wNewTicket.Code, wNewTicket.Body.String())
	}
}

func TestRedLine_SeedDemoAccountsLoginWith123456(t *testing.T) {
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	db, err := repository.InitDB()
	if err != nil {
		t.Fatalf("连接数据库失败: %v", err)
	}
	repository.SeedInitialData(db)
	repository.InitRedis()

	engine := buildAuthTestEngine()
	demoCases := []struct {
		username     string
		expectedRole string
	}{
		{"doc_li", "doctor"},
		{"tech_lab_a", "technician"},
		{"pat_zhang", "patient"},
		{"supervisor", "supervisor"},
		{"admin", "admin"},
	}

	for _, dc := range demoCases {
		payload, _ := json.Marshal(map[string]string{
			"username": dc.username,
			"password": "123456",
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("红线回归失败：演示账号 %s 使用 123456 登录期望 200，实际 %d: %s", dc.username, w.Code, w.Body.String())
		}
		var resp struct {
			Code int `json:"code"`
			Data struct {
				Token string     `json:"token"`
				User  model.User `json:"user"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.Data.Token == "" {
			t.Fatalf("解析演示账号 %s 登录响应失败: err=%v body=%s", dc.username, err, w.Body.String())
		}
		if resp.Data.User.Role != dc.expectedRole {
			t.Fatalf("演示账号 %s 角色期望 %s，实际 %s", dc.username, dc.expectedRole, resp.Data.User.Role)
		}
		if resp.Data.User.MustChangePwd {
			t.Fatalf("演示模式下 %s 不应触发强制改密阻断", dc.username)
		}
	}
}

func TestAuthProfile_DemoModeClearsMustChangePwd_ProductionPreservesIt(t *testing.T) {
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	db, err := repository.InitDB()
	if err != nil {
		t.Fatalf("连接数据库失败: %v", err)
	}
	repository.SeedInitialData(db)
	repository.InitRedis()

	prevEnv := config.AppConfig.AppEnv
	defer func() {
		config.AppConfig.AppEnv = prevEnv
	}()

	ts := time.Now().UnixNano()
	rawPwd := "DemoClear2026!"
	pwdHash, err := bcrypt.GenerateFromPassword([]byte(rawPwd), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("生成密码哈希失败: %v", err)
	}
	u := model.User{
		UserNo:        fmt.Sprintf("DEMO_MCP_%d", ts),
		Username:      fmt.Sprintf("demo_mcp_%d", ts),
		PasswordHash:  string(pwdHash),
		RealName:      "演示改密口径测试",
		Role:          "doctor",
		HospitalID:    1,
		DepartmentID:  1,
		MustChangePwd: true,
		Status:        "NORMAL",
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
	if err := repository.DB.Create(&u).Error; err != nil {
		t.Fatalf("创建测试用户失败: %v", err)
	}
	defer func() {
		repository.InvalidateUserMustChangePwd(u.ID)
		repository.InvalidateUserStatus(u.ID)
		repository.DB.Unscoped().Delete(&u)
	}()

	engine := buildAuthTestEngine()

	// 1. 演示模式：登录与 /auth/profile 均统一置 must_change_pwd = false
	config.AppConfig.AppEnv = "development"
	repository.InvalidateUserMustChangePwd(u.ID)
	loginPayload, _ := json.Marshal(map[string]string{
		"username": u.Username,
		"password": rawPwd,
	})
	reqLogin := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginPayload))
	reqLogin.Header.Set("Content-Type", "application/json")
	wLogin := httptest.NewRecorder()
	engine.ServeHTTP(wLogin, reqLogin)
	if wLogin.Code != http.StatusOK {
		t.Fatalf("登录失败, 期望 200, 实际 %d: %s", wLogin.Code, wLogin.Body.String())
	}
	var loginResp struct {
		Data struct {
			Token string     `json:"token"`
			User  model.User `json:"user"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wLogin.Body.Bytes(), &loginResp); err != nil || loginResp.Data.Token == "" {
		t.Fatalf("解析登录响应失败: err=%v body=%s", err, wLogin.Body.String())
	}
	if loginResp.Data.User.MustChangePwd {
		t.Fatalf("演示模式下登录响应 must_change_pwd 应为 false")
	}

	reqDemoProfile := httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile", nil)
	reqDemoProfile.Header.Set("Authorization", "Bearer "+loginResp.Data.Token)
	wDemoProfile := httptest.NewRecorder()
	engine.ServeHTTP(wDemoProfile, reqDemoProfile)
	if wDemoProfile.Code != http.StatusOK {
		t.Fatalf("演示模式 GET /auth/profile 失败, 实际 %d: %s", wDemoProfile.Code, wDemoProfile.Body.String())
	}
	var demoProfileResp struct {
		Data model.User `json:"data"`
	}
	if err := json.Unmarshal(wDemoProfile.Body.Bytes(), &demoProfileResp); err != nil {
		t.Fatalf("解析演示模式 profile 响应失败: %v", err)
	}
	if demoProfileResp.Data.MustChangePwd {
		t.Fatalf("演示模式下 GET /auth/profile 应返回 must_change_pwd=false")
	}

	// 2. 生产模式：GET /auth/profile 原样保留真实 DB 值 must_change_pwd = true
	config.AppConfig.AppEnv = "production"
	repository.InvalidateUserMustChangePwd(u.ID)
	reqProdProfile := httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile", nil)
	reqProdProfile.Header.Set("Authorization", "Bearer "+loginResp.Data.Token)
	wProdProfile := httptest.NewRecorder()
	engine.ServeHTTP(wProdProfile, reqProdProfile)
	if wProdProfile.Code != http.StatusOK {
		t.Fatalf("生产模式 GET /auth/profile 失败, 实际 %d: %s", wProdProfile.Code, wProdProfile.Body.String())
	}
	var prodProfileResp struct {
		Data model.User `json:"data"`
	}
	if err := json.Unmarshal(wProdProfile.Body.Bytes(), &prodProfileResp); err != nil {
		t.Fatalf("解析生产模式 profile 响应失败: %v", err)
	}
	if !prodProfileResp.Data.MustChangePwd {
		t.Fatalf("生产模式下 GET /auth/profile 应保留真实 DB 值 must_change_pwd=true")
	}
}

func TestDisabledUser_CanLogoutAndBlacklistToken_OtherEndpointsReturn403AccountDisabled(t *testing.T) {
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	db, err := repository.InitDB()
	if err != nil {
		t.Fatalf("连接数据库失败: %v", err)
	}
	repository.SeedInitialData(db)
	repository.InitRedis()

	ts := time.Now().UnixNano()
	rawPwd := "DisabledTest2026!"
	pwdHash, err := bcrypt.GenerateFromPassword([]byte(rawPwd), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("生成密码哈希失败: %v", err)
	}
	u := model.User{
		UserNo:       fmt.Sprintf("DIS_TEST_%d", ts),
		Username:     fmt.Sprintf("dis_test_%d", ts),
		PasswordHash: string(pwdHash),
		RealName:     "停用踢出测试",
		Role:         "doctor",
		HospitalID:   1,
		DepartmentID: 1,
		Status:       "NORMAL",
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := repository.DB.Create(&u).Error; err != nil {
		t.Fatalf("创建测试用户失败: %v", err)
	}
	defer func() {
		repository.InvalidateUserStatus(u.ID)
		repository.DB.Unscoped().Delete(&u)
	}()

	engine := buildAuthTestEngine()

	loginPayload, _ := json.Marshal(map[string]string{
		"username": u.Username,
		"password": rawPwd,
	})
	reqLogin := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginPayload))
	reqLogin.Header.Set("Content-Type", "application/json")
	wLogin := httptest.NewRecorder()
	engine.ServeHTTP(wLogin, reqLogin)
	if wLogin.Code != http.StatusOK {
		t.Fatalf("登录失败, 实际 %d: %s", wLogin.Code, wLogin.Body.String())
	}
	var loginResp struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wLogin.Body.Bytes(), &loginResp); err != nil || loginResp.Data.Token == "" {
		t.Fatalf("解析登录 Token 失败: err=%v", err)
	}
	token := loginResp.Data.Token

	// 停用账号并清理状态缓存
	if err := repository.DB.Model(&u).Update("status", "DISABLED").Error; err != nil {
		t.Fatalf("更新用户状态为 DISABLED 失败: %v", err)
	}
	repository.InvalidateUserStatus(u.ID)

	// 1. 其他受保护接口必须返回 403 且 data.reason == ACCOUNT_DISABLED
	reqProfile := httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile", nil)
	reqProfile.Header.Set("Authorization", "Bearer "+token)
	wProfile := httptest.NewRecorder()
	engine.ServeHTTP(wProfile, reqProfile)
	if wProfile.Code != http.StatusForbidden {
		t.Fatalf("停用用户访问 /auth/profile 应返回 403, 实际 %d: %s", wProfile.Code, wProfile.Body.String())
	}
	var profileErr struct {
		Code    int               `json:"code"`
		Message string            `json:"message"`
		Data    map[string]string `json:"data"`
	}
	if err := json.Unmarshal(wProfile.Body.Bytes(), &profileErr); err != nil {
		t.Fatalf("解析 403 响应失败: %v", err)
	}
	if profileErr.Data["reason"] != "ACCOUNT_DISABLED" {
		t.Fatalf("期望 data.reason=ACCOUNT_DISABLED, 实际 %+v", profileErr.Data)
	}

	// 2. 停用用户仍允许 POST /api/v1/auth/logout 将旧 Token 拉入黑名单
	reqLogout := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	reqLogout.Header.Set("Authorization", "Bearer "+token)
	wLogout := httptest.NewRecorder()
	engine.ServeHTTP(wLogout, reqLogout)
	if wLogout.Code != http.StatusOK {
		t.Fatalf("停用用户调用 /auth/logout 应返回 200, 实际 %d: %s", wLogout.Code, wLogout.Body.String())
	}
	if !repository.IsTokenBlacklisted(token) {
		t.Fatalf("停用用户登出后 Token 未加入黑名单")
	}

	// 3. 再次携带已拉黑 Token 请求 /auth/profile 应被黑名单拦截返回 401
	reqAfterLogout := httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile", nil)
	reqAfterLogout.Header.Set("Authorization", "Bearer "+token)
	wAfterLogout := httptest.NewRecorder()
	engine.ServeHTTP(wAfterLogout, reqAfterLogout)
	if wAfterLogout.Code != http.StatusUnauthorized {
		t.Fatalf("已拉黑 Token 访问 /auth/profile 应返回 401, 实际 %d: %s", wAfterLogout.Code, wAfterLogout.Body.String())
	}
}
