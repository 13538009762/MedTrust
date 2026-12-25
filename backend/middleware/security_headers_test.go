package middleware

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"medtrust-backend/config"
)

func setupSecurityHeadersTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(SecurityHeadersMiddleware())
	r.GET("/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	return r
}

func TestSecurityHeaders_DefaultReportOnly(t *testing.T) {
	_ = os.Setenv("CSP_ENFORCE", "false")
	defer os.Unsetenv("CSP_ENFORCE")

	router := setupSecurityHeadersTestRouter()
	req, _ := http.NewRequest("GET", "/ping", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("预期 200，实际: %d", w.Code)
	}

	if w.Header().Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Errorf("X-Frame-Options 缺失或不为 SAMEORIGIN: %s", w.Header().Get("X-Frame-Options"))
	}
	if w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("X-Content-Type-Options 缺失或不为 nosniff: %s", w.Header().Get("X-Content-Type-Options"))
	}
	if w.Header().Get("X-XSS-Protection") != "1; mode=block" {
		t.Errorf("X-XSS-Protection 缺失: %s", w.Header().Get("X-XSS-Protection"))
	}
	if w.Header().Get("Referrer-Policy") != "strict-origin-when-cross-origin" {
		t.Errorf("Referrer-Policy 缺失: %s", w.Header().Get("Referrer-Policy"))
	}
	if w.Header().Get("Content-Security-Policy-Report-Only") == "" {
		t.Errorf("默认模式下应输出 Content-Security-Policy-Report-Only 标头")
	}
	if w.Header().Get("Content-Security-Policy") != "" {
		t.Errorf("默认模式下不应输出 Content-Security-Policy 强拦截标头")
	}
}

func TestSecurityHeaders_EnforceMode(t *testing.T) {
	_ = os.Setenv("CSP_ENFORCE", "true")
	defer os.Unsetenv("CSP_ENFORCE")

	router := setupSecurityHeadersTestRouter()
	req, _ := http.NewRequest("GET", "/ping", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Header().Get("Content-Security-Policy") == "" {
		t.Errorf("强阻断模式下应输出 Content-Security-Policy 标头")
	}
	if w.Header().Get("Content-Security-Policy-Report-Only") != "" {
		t.Errorf("强阻断模式下不应输出 Content-Security-Policy-Report-Only")
	}
}

func TestSecurityHeaders_ProductionStrictCSP(t *testing.T) {
	prevEnv := config.AppConfig.AppEnv
	config.AppConfig.AppEnv = "production"
	t.Cleanup(func() {
		config.AppConfig.AppEnv = prevEnv
	})
	_ = os.Unsetenv("CSP_ENFORCE")

	router := setupSecurityHeadersTestRouter()
	req, _ := http.NewRequest("GET", "/ping", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	csp := w.Header().Get("Content-Security-Policy")
	if csp == "" {
		t.Fatalf("生产模式默认应输出 Content-Security-Policy 强阻断标头")
	}
	if !strings.Contains(csp, "script-src 'self';") {
		t.Errorf("生产模式 CSP 必须收紧 script-src 为 'self'，实际: %s", csp)
	}
	if !strings.Contains(csp, "connect-src 'self';") {
		t.Errorf("生产模式 CSP 必须收紧 connect-src 为 'self'，实际: %s", csp)
	}
	if strings.Contains(csp, "'unsafe-eval'") || strings.Contains(csp, "localhost:") || strings.Contains(csp, "127.0.0.1:") {
		t.Errorf("生产模式 CSP 不得包含 'unsafe-eval' 或本地通配地址，实际: %s", csp)
	}
}
