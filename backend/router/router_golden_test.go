package router_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"medtrust-backend/config"
	"medtrust-backend/middleware"
	"medtrust-backend/model"
	"medtrust-backend/repository"
	"medtrust-backend/router"
)

func TestGoldenRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := router.SetupRouter()

	routes := r.Routes()
	var routeStrings []string
	for _, route := range routes {
		routeStrings = append(routeStrings, fmt.Sprintf("%-7s %s", route.Method, route.Path))
	}
	sort.Strings(routeStrings)

	goldenPath := filepath.Join("..", "..", "tests", "golden", "routes.txt")
	content := ""
	for _, s := range routeStrings {
		content += s + "\n"
	}

	// 如果金样文件不存在，则首次创建
	if _, err := os.Stat(goldenPath); os.IsNotExist(err) {
		err := os.WriteFile(goldenPath, []byte(content), 0644)
		if err != nil {
			t.Fatalf("写入路由金样文件失败: %v", err)
		}
		t.Logf("✅ 首次创建路由金样文件，共 %d 条路由", len(routeStrings))
		return
	}

	// 比对金样
	existing, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("读取路由金样文件失败: %v", err)
	}

	if string(existing) != content {
		t.Fatalf("❌ 路由表与金样不一致！\n期望:\n%s\n实际:\n%s", string(existing), content)
	}

	t.Logf("✅ 路由表金样比对通过，共 %d 条路由完全一致", len(routeStrings))
}

func TestAuthSensitiveRoutesHaveRateLimitHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repository.CacheUserStatus(9901, "NORMAL", time.Minute)
	repository.CachePasswordChangedAtNs(9901, 0, time.Minute)
	repository.CacheUserMustChangePwd(9901, false, time.Minute)
	t.Cleanup(func() {
		repository.InvalidateUserStatus(9901)
		repository.InvalidateUserMustChangePwd(9901)
		repository.SecurityCache.Delete(fmt.Sprintf("%s%d", repository.UserPwdChangedPrefix, 9901))
	})

	config.AppConfig.Server.JWTSecret = "medtrust_secure_jwt_secret_key_2026"
	config.AppConfig.Server.JWTExpireHours = 24
	r := router.SetupRouter()
	defer middleware.StopAllRateLimiters()

	tok, err := middleware.GenerateToken(&model.User{
		ID:       9901,
		UserNo:   "RL_TEST_USER",
		Username: "rl_test",
		Role:     "patient",
	})
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	cases := []struct {
		method string
		path   string
		auth   bool
	}{
		{http.MethodGet, "/api/v1/auth/captcha", false},
		{http.MethodPost, "/api/v1/auth/ticket", true},
		{http.MethodPut, "/api/v1/auth/password", true},
		{http.MethodPut, "/api/v1/auth/medical-key", true},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.RemoteAddr = "203.0.113.55:12345"
		if tc.auth {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Header().Get("X-RateLimit-Limit") == "" {
			t.Fatalf("敏感认证路由 %s %s 未挂载限流中间件 (缺少 X-RateLimit-Limit 响应头)", tc.method, tc.path)
		}
	}
}
