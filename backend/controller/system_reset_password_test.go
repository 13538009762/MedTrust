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
	"medtrust-backend/middleware"
	"medtrust-backend/model"
	"medtrust-backend/repository"
	"medtrust-backend/router"
)

func TestAdminResetUserPassword_RouteMountedAndGeneratesUsableTempPassword(t *testing.T) {
	gin.SetMode(gin.TestMode)
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	db, err := repository.InitDB()
	if err != nil {
		t.Fatalf("连接数据库失败: %v", err)
	}
	repository.SeedInitialData(db)
	repository.InitRedis()

	r := router.SetupRouter()
	defer middleware.StopAllRateLimiters()

	ts := time.Now().UnixNano()
	origPwd := "OrigPass2026"
	origHash, err := bcrypt.GenerateFromPassword([]byte(origPwd), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("生成初始密码哈希失败: %v", err)
	}

	// 创建一个已被连续输错锁定 15 分钟的目标用户，测试重置密码同时解救锁定账号
	lockUntil := time.Now().Add(15 * time.Minute)
	targetUser := model.User{
		UserNo:           fmt.Sprintf("RST_TGT_%d", ts),
		Username:         fmt.Sprintf("rst_tgt_%d", ts),
		PasswordHash:     string(origHash),
		RealName:         "待重置密码测试员",
		Role:             "doctor",
		HospitalID:       1,
		DepartmentID:     1,
		Status:           "NORMAL",
		FailedLoginCount: 5,
		LockedUntil:      &lockUntil,
		CreatedAt:        time.Now(),
		UpdatedAt:        time.Now(),
	}
	if err := repository.DB.Create(&targetUser).Error; err != nil {
		t.Fatalf("创建目标测试用户失败: %v", err)
	}
	defer func() {
		repository.InvalidateUserStatus(targetUser.ID)
		repository.InvalidateUserMustChangePwd(targetUser.ID)
		repository.SecurityCache.Delete(fmt.Sprintf("%s%d", repository.UserPwdChangedPrefix, targetUser.ID))
		repository.DB.Unscoped().Delete(&targetUser)
	}()

	// 先签发一个目标用户重置前的有效 JWT（确保重置后立即被 401 吊销）
	oldTargetToken, err := middleware.GenerateToken(&targetUser)
	if err != nil {
		t.Fatalf("签发目标用户旧 Token 失败: %v", err)
	}

	// 1. 非管理员角色 (doctor / patient / supervisor / technician) 调用重置密码路由 -> 全部断言 403
	nonAdminRoles := []string{"doctor", "patient", "supervisor", "technician"}
	resetPath := fmt.Sprintf("/api/v1/system/users/%d/reset-password", targetUser.ID)
	for _, roleName := range nonAdminRoles {
		var u model.User
		if err := repository.DB.Where("role = ? AND status = ?", roleName, "NORMAL").First(&u).Error; err != nil {
			t.Fatalf("查询种子角色 %s 用户失败: %v", roleName, err)
		}
		tok, err := middleware.GenerateToken(&u)
		if err != nil {
			t.Fatalf("签发 %s (%s) Token 失败: %v", roleName, u.Username, err)
		}
		req := httptest.NewRequest(http.MethodPost, resetPath, bytes.NewBufferString(`{}`))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "198.51.100.10:12345"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("非管理员角色 %s 调用 %s 期望 403, 实际 %d: %s", roleName, resetPath, w.Code, w.Body.String())
		}
	}

	// 2. 获取管理员 Token
	var adminUser model.User
	if err := repository.DB.Where("username = ?", "admin").First(&adminUser).Error; err != nil {
		t.Fatalf("查询 admin 账号失败: %v", err)
	}
	adminToken, err := middleware.GenerateToken(&adminUser)
	if err != nil {
		t.Fatalf("签发 admin Token 失败: %v", err)
	}

	// 2.5 管理员严禁通过重置接口重置自身密码 -> 断言 400
	selfResetPath := fmt.Sprintf("/api/v1/system/users/%d/reset-password", adminUser.ID)
	reqSelf := httptest.NewRequest(http.MethodPost, selfResetPath, bytes.NewBufferString(`{}`))
	reqSelf.Header.Set("Authorization", "Bearer "+adminToken)
	reqSelf.Header.Set("Content-Type", "application/json")
	reqSelf.RemoteAddr = "198.51.100.11:12345"
	wSelf := httptest.NewRecorder()
	r.ServeHTTP(wSelf, reqSelf)
	if wSelf.Code != http.StatusBadRequest {
		t.Fatalf("管理员自重置密码期望 400, 实际 %d: %s", wSelf.Code, wSelf.Body.String())
	}

	// 2.6 畸形 JSON 请求体必须返回 400，严禁误触发随机重置密码
	reqBadJSON := httptest.NewRequest(http.MethodPost, resetPath, bytes.NewBufferString(`{invalid`))
	reqBadJSON.Header.Set("Authorization", "Bearer "+adminToken)
	reqBadJSON.Header.Set("Content-Type", "application/json")
	reqBadJSON.RemoteAddr = "198.51.100.15:12345"
	wBadJSON := httptest.NewRecorder()
	r.ServeHTTP(wBadJSON, reqBadJSON)
	if wBadJSON.Code != http.StatusBadRequest {
		t.Fatalf("畸形 JSON 请求体重置密码期望 400, 实际 %d: %s", wBadJSON.Code, wBadJSON.Body.String())
	}
	var afterBadJSON model.User
	if err := repository.DB.First(&afterBadJSON, targetUser.ID).Error; err != nil {
		t.Fatalf("回查目标用户失败: %v", err)
	}
	if afterBadJSON.PasswordHash != targetUser.PasswordHash {
		t.Fatalf("畸形 JSON 请求不应修改用户密码哈希")
	}

	// 等待极短时间确保 password_changed_at_ns 严格大于 oldTargetToken.IssuedAtNano
	time.Sleep(10 * time.Millisecond)

	// 3. 管理员调用重置目标用户密码（空 body -> 自动生成 10 位临时密码 + 清除锁定）
	reqReset := httptest.NewRequest(http.MethodPost, resetPath, bytes.NewBufferString(`{}`))
	reqReset.Header.Set("Authorization", "Bearer "+adminToken)
	reqReset.Header.Set("Content-Type", "application/json")
	reqReset.RemoteAddr = "198.51.100.12:12345"
	wReset := httptest.NewRecorder()
	r.ServeHTTP(wReset, reqReset)
	if wReset.Code != http.StatusOK {
		t.Fatalf("管理员重置密码失败, 期望 200, 实际 %d: %s", wReset.Code, wReset.Body.String())
	}

	var resetResp struct {
		Code int `json:"code"`
		Data struct {
			UserID       uint64 `json:"user_id"`
			Username     string `json:"username"`
			TempPassword string `json:"temp_password"`
			Notice       string `json:"notice"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wReset.Body.Bytes(), &resetResp); err != nil {
		t.Fatalf("解析重置响应失败: %v, body=%s", err, wReset.Body.String())
	}
	if len(resetResp.Data.TempPassword) != 10 {
		t.Fatalf("期望生成 10 位随机临时密码，实际 len=%d (%q)", len(resetResp.Data.TempPassword), resetResp.Data.TempPassword)
	}
	if resetResp.Data.Username != targetUser.Username {
		t.Fatalf("期望 username=%s，实际=%s", targetUser.Username, resetResp.Data.Username)
	}

	// 4. 旧 JWT 必须立即失效 (401)
	reqOld := httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile", nil)
	reqOld.Header.Set("Authorization", "Bearer "+oldTargetToken)
	wOld := httptest.NewRecorder()
	r.ServeHTTP(wOld, reqOld)
	if wOld.Code != http.StatusUnauthorized {
		t.Fatalf("重置密码后原旧 JWT 应返回 401，实际 %d: %s", wOld.Code, wOld.Body.String())
	}

	// 5. 原密码登录必须失败 (401)
	badLoginPayload, _ := json.Marshal(map[string]string{
		"username": targetUser.Username,
		"password": origPwd,
	})
	reqBadLogin := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(badLoginPayload))
	reqBadLogin.Header.Set("Content-Type", "application/json")
	reqBadLogin.RemoteAddr = "198.51.100.13:12345"
	wBadLogin := httptest.NewRecorder()
	r.ServeHTTP(wBadLogin, reqBadLogin)
	if wBadLogin.Code != http.StatusUnauthorized {
		t.Fatalf("原密码登录应失败返回 401，实际 %d: %s", wBadLogin.Code, wBadLogin.Body.String())
	}

	// 6. 使用临时密码登录必须成功 (200) —— 同时证明 locked_until / failed_login_count 已被重置清零
	okLoginPayload, _ := json.Marshal(map[string]string{
		"username": targetUser.Username,
		"password": resetResp.Data.TempPassword,
	})
	reqOkLogin := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(okLoginPayload))
	reqOkLogin.Header.Set("Content-Type", "application/json")
	reqOkLogin.RemoteAddr = "198.51.100.14:12345"
	wOkLogin := httptest.NewRecorder()
	r.ServeHTTP(wOkLogin, reqOkLogin)
	if wOkLogin.Code != http.StatusOK {
		t.Fatalf("使用临时密码登录应返回 200（并清除原有账号锁定），实际 %d: %s", wOkLogin.Code, wOkLogin.Body.String())
	}
}

func TestAdminCreateUser_AutoGeneratesUsableTempPassword(t *testing.T) {
	gin.SetMode(gin.TestMode)
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	db, err := repository.InitDB()
	if err != nil {
		t.Fatalf("连接数据库失败: %v", err)
	}
	repository.SeedInitialData(db)
	repository.InitRedis()

	r := router.SetupRouter()
	defer middleware.StopAllRateLimiters()

	var adminUser model.User
	if err := repository.DB.Where("username = ?", "admin").First(&adminUser).Error; err != nil {
		t.Fatalf("查询 admin 账号失败: %v", err)
	}
	adminToken, err := middleware.GenerateToken(&adminUser)
	if err != nil {
		t.Fatalf("签发 admin Token 失败: %v", err)
	}

	ts := time.Now().UnixNano()
	newUsername := fmt.Sprintf("auto_temp_%d", ts)
	createPayload, _ := json.Marshal(map[string]interface{}{
		"username":      newUsername,
		"password":      "",
		"real_name":     "自动临时密码建号测试",
		"role":          "technician",
		"hospital_id":   1,
		"department_id": 1,
		"phone":         "13800138099",
		"id_card":       "440101199001011234",
	})
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/v1/system/users", bytes.NewReader(createPayload))
	reqCreate.Header.Set("Authorization", "Bearer "+adminToken)
	reqCreate.Header.Set("Content-Type", "application/json")
	reqCreate.RemoteAddr = "198.51.100.20:12345"
	wCreate := httptest.NewRecorder()
	r.ServeHTTP(wCreate, reqCreate)
	if wCreate.Code != http.StatusOK {
		t.Fatalf("管理员留空密码建号失败, 期望 200, 实际 %d: %s", wCreate.Code, wCreate.Body.String())
	}

	var createResp struct {
		Code int `json:"code"`
		Data struct {
			User         model.User `json:"user"`
			TempPassword string     `json:"temp_password"`
			Notice       string     `json:"notice"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wCreate.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("解析建号响应失败: %v, body=%s", err, wCreate.Body.String())
	}
	defer func() {
		if createResp.Data.User.ID > 0 {
			repository.DB.Unscoped().Delete(&model.User{}, createResp.Data.User.ID)
		}
	}()

	if len(createResp.Data.TempPassword) != 10 {
		t.Fatalf("留空密码建号应返回 10 位随机临时密码，实际 len=%d (%q)", len(createResp.Data.TempPassword), createResp.Data.TempPassword)
	}
	if !createResp.Data.User.MustChangePwd {
		t.Fatalf("留空密码建号后 user.must_change_pwd 必须为 true")
	}

	// 验证该新账号可使用返回的 temp_password 成功登录
	loginPayload, _ := json.Marshal(map[string]string{
		"username": newUsername,
		"password": createResp.Data.TempPassword,
	})
	reqLogin := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginPayload))
	reqLogin.Header.Set("Content-Type", "application/json")
	reqLogin.RemoteAddr = "198.51.100.21:12345"
	wLogin := httptest.NewRecorder()
	r.ServeHTTP(wLogin, reqLogin)
	if wLogin.Code != http.StatusOK {
		t.Fatalf("新建用户使用临时密码登录应返回 200，实际 %d: %s", wLogin.Code, wLogin.Body.String())
	}
}
