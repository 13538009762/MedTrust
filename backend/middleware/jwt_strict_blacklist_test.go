package middleware_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"medtrust-backend/config"
	"medtrust-backend/middleware"
	"medtrust-backend/model"
	"medtrust-backend/repository"
)

const b64urlChars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

func mutateLastB64Char(sig string) string {
	last := sig[len(sig)-1]
	idx := strings.IndexByte(b64urlChars, last)
	if idx < 0 {
		return sig
	}
	alt := (idx ^ 0x01)
	return sig[:len(sig)-1] + string(b64urlChars[alt])
}

func TestJWT_StrictDecodingAndCanonicalBlacklist(t *testing.T) {
	gin.SetMode(gin.TestMode)
	config.AppConfig.Server.JWTSecret = "medtrust_test_strict_jwt_secret_key_2026!"
	config.AppConfig.Server.JWTExpireHours = 1

	uid := uint64(99887)
	repository.CacheUserStatus(uid, "NORMAL", 2*time.Minute)
	repository.CachePasswordChangedAtNs(uid, 0, 2*time.Minute)
	repository.CacheUserMustChangePwd(uid, false, 2*time.Minute)
	t.Cleanup(func() {
		repository.InvalidateUserStatus(uid)
		repository.InvalidateUserMustChangePwd(uid)
		repository.InvalidatePasswordChangedAtNs(uid)
	})

	u := &model.User{
		ID:       uid,
		UserNo:   "DOC_STRICT_JWT",
		Username: "doc_strict_jwt",
		Role:     "doctor",
	}
	tok, err := middleware.GenerateToken(u)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 3 || len(parts[2]) != 43 {
		t.Fatalf("unexpected JWT format: parts=%d siglen=%d", len(parts), len(parts[2]))
	}
	mutatedTok := parts[0] + "." + parts[1] + "." + mutateLastB64Char(parts[2])

	r := gin.New()
	r.GET("/api/v1/protected", middleware.JWTAuthMiddleware(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true, "token_key": c.GetString("token_blacklist_key")})
	})

	// 1. 原合法令牌放行
	reqOK := httptest.NewRequest(http.MethodGet, "/api/v1/protected", nil)
	reqOK.Header.Set("Authorization", "Bearer "+tok)
	wOK := httptest.NewRecorder()
	r.ServeHTTP(wOK, reqOK)
	if wOK.Code != http.StatusOK {
		t.Fatalf("valid JWT expected 200, got %d body=%s", wOK.Code, wOK.Body.String())
	}

	// 2. 篡改第 43 位签名字符的 2 个未使用尾比特：必须 401 拒绝
	reqMut := httptest.NewRequest(http.MethodGet, "/api/v1/protected", nil)
	reqMut.Header.Set("Authorization", "Bearer "+mutatedTok)
	wMut := httptest.NewRecorder()
	r.ServeHTTP(wMut, reqMut)
	if wMut.Code != http.StatusUnauthorized {
		t.Fatalf("【严重漏洞】JWT 接受了 Base64URL 尾比特篡改签名: code=%d body=%s", wMut.Code, wMut.Body.String())
	}

	// 3. repository.BlacklistToken(tok) 对变体同样命中（规范 sigin: 键纵深防御）
	if err := repository.BlacklistToken(tok, 5*time.Minute); err != nil {
		t.Fatalf("BlacklistToken failed: %v", err)
	}
	if !repository.IsTokenBlacklisted(mutatedTok) {
		t.Fatalf("expected IsTokenBlacklisted to match mutated JWT via canonical key")
	}

	// 4. 登出后原令牌亦必须返回 401
	reqAfter := httptest.NewRequest(http.MethodGet, "/api/v1/protected", nil)
	reqAfter.Header.Set("Authorization", "Bearer "+tok)
	wAfter := httptest.NewRecorder()
	r.ServeHTTP(wAfter, reqAfter)
	if wAfter.Code != http.StatusUnauthorized {
		t.Fatalf("blacklisted JWT expected 401, got %d", wAfter.Code)
	}

	// 5. 含 CRLF 的 JWT 必须返回 401
	reqCRLF := httptest.NewRequest(http.MethodGet, "/api/v1/protected", nil)
	reqCRLF.Header.Set("Authorization", "Bearer "+parts[0]+"."+parts[1]+"."+parts[2][:5]+"\n"+parts[2][5:])
	wCRLF := httptest.NewRecorder()
	r.ServeHTTP(wCRLF, reqCRLF)
	if wCRLF.Code != http.StatusUnauthorized {
		t.Fatalf("expected CRLF JWT rejected 401, got %d", wCRLF.Code)
	}

	_ = fmt.Sprintf("checked %d", uid)
}

func TestJWT_DefaultExpireAndCaseInsensitiveBearerAndDemoQueryTokenGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevEnv := config.AppConfig.AppEnv
	prevExp := config.AppConfig.Server.JWTExpireHours
	config.AppConfig.AppEnv = "demo"
	config.AppConfig.Server.JWTSecret = "medtrust_test_strict_jwt_secret_key_2026!"
	config.AppConfig.Server.JWTExpireHours = 0
	t.Cleanup(func() {
		config.AppConfig.AppEnv = prevEnv
		config.AppConfig.Server.JWTExpireHours = prevExp
	})

	uid := uint64(99888)
	repository.CacheUserStatus(uid, "NORMAL", 2*time.Minute)
	repository.CachePasswordChangedAtNs(uid, 0, 2*time.Minute)
	repository.CacheUserMustChangePwd(uid, false, 2*time.Minute)
	t.Cleanup(func() {
		repository.InvalidateUserStatus(uid)
		repository.InvalidateUserMustChangePwd(uid)
		repository.InvalidatePasswordChangedAtNs(uid)
	})

	tok, err := middleware.GenerateToken(&model.User{
		ID:       uid,
		UserNo:   "DOC_EXP_TEST",
		Username: "doc_exp_test",
		Role:     "doctor",
	})
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	r := gin.New()
	r.Use(middleware.JWTAuthMiddleware())
	r.GET("/api/v1/protected", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	r.POST("/api/v1/protected", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	r.GET("/api/v1/notifications/stream", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })

	// 1. JWTExpireHours=0 兜底 24 小时，大小写不敏感 bearer 正常通过
	reqBearer := httptest.NewRequest(http.MethodGet, "/api/v1/protected", nil)
	reqBearer.Header.Set("Authorization", "bearer "+tok)
	wBearer := httptest.NewRecorder()
	r.ServeHTTP(wBearer, reqBearer)
	if wBearer.Code != http.StatusOK {
		t.Fatalf("JWTExpireHours=0 且小写 bearer 预期 200，实际 %d: %s", wBearer.Code, wBearer.Body.String())
	}

	// 2. Demo 模式下 ?token= 访问非白名单写接口应被 401 拦截
	reqPostQ := httptest.NewRequest(http.MethodPost, "/api/v1/protected?token="+tok, nil)
	wPostQ := httptest.NewRecorder()
	r.ServeHTTP(wPostQ, reqPostQ)
	if wPostQ.Code != http.StatusUnauthorized {
		t.Fatalf("Demo 模式 ?token= 访问 POST 接口预期 401，实际 %d: %s", wPostQ.Code, wPostQ.Body.String())
	}

	// 3. Demo 模式下 ?token= 访问白名单 GET 流接口允许通过
	reqStreamQ := httptest.NewRequest(http.MethodGet, "/api/v1/notifications/stream?token="+tok, nil)
	wStreamQ := httptest.NewRecorder()
	r.ServeHTTP(wStreamQ, reqStreamQ)
	if wStreamQ.Code != http.StatusOK {
		t.Fatalf("Demo 模式 ?token= 访问 SSE 流预期 200，实际 %d: %s", wStreamQ.Code, wStreamQ.Body.String())
	}
}
