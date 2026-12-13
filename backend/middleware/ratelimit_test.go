package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func setupRateLimitTestRouter(limit int, window time.Duration) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RateLimitMiddleware(limit, window))
	r.GET("/api/test", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	return r
}

func TestRateLimit_UnderLimit(t *testing.T) {
	router := setupRateLimitTestRouter(5, time.Minute)

	for i := 0; i < 5; i++ {
		req, _ := http.NewRequest("GET", "/api/test", nil)
		req.RemoteAddr = "192.168.1.100:1234"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("第 %d 次请求应为 200 OK，实际为: %d", i+1, w.Code)
		}
	}
}

func TestRateLimit_ExceedLimit_Returns429(t *testing.T) {
	router := setupRateLimitTestRouter(3, time.Minute)

	// 前 3 次请求成功
	for i := 0; i < 3; i++ {
		req, _ := http.NewRequest("GET", "/api/test", nil)
		req.RemoteAddr = "192.168.1.101:5678"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("前 3 次应返回 200，实际: %d", w.Code)
		}
	}

	// 第 4 次请求应被拦截 (429 Too Many Requests)
	req4, _ := http.NewRequest("GET", "/api/test", nil)
	req4.RemoteAddr = "192.168.1.101:5678"
	w4 := httptest.NewRecorder()
	router.ServeHTTP(w4, req4)

	if w4.Code != http.StatusTooManyRequests {
		t.Fatalf("超额请求预期返回 429 Too Many Requests，实际: %d", w4.Code)
	}

	retryAfter := w4.Header().Get("Retry-After")
	if retryAfter == "" {
		t.Fatalf("429 响应头必须包含 Retry-After")
	}
}

func TestMemoryRateLimiter_BoundedBucketsAndStop(t *testing.T) {
	limiter := NewMemoryRateLimiter(5, time.Minute)
	defer limiter.Stop()

	for i := 0; i < maxRateLimitBuckets+50; i++ {
		ip := fmt.Sprintf("10.%d.%d.%d", (i>>16)&0xff, (i>>8)&0xff, i&0xff)
		limiter.Allow(ip)
	}
	limiter.mu.Lock()
	bucketLen := len(limiter.buckets)
	limiter.mu.Unlock()
	if bucketLen > maxRateLimitBuckets {
		t.Fatalf("rate limiter bucket map exceeded cap %d: got %d", maxRateLimitBuckets, bucketLen)
	}
}

func TestMemoryRateLimiter_EvictsLowestCountPreservesHotBucket(t *testing.T) {
	limiter := NewMemoryRateLimiter(3, time.Minute)
	defer limiter.Stop()

	attackerIP := "203.0.113.99"
	// 攻击者先触发限流 (count=3)，且其 resetTime 比后续喷洒的假 IP 更早
	for i := 0; i < 3; i++ {
		if ok, _, _ := limiter.Allow(attackerIP); !ok {
			t.Fatalf("initial request %d should be allowed", i+1)
		}
	}
	if ok, _, _ := limiter.Allow(attackerIP); ok {
		t.Fatalf("4th request from attacker should be blocked")
	}

	// 喷洒超过 maxRateLimitBuckets 个低频(count=1)假 IP 试图通过淘汰最早过期桶洗白自身限流状态
	for i := 0; i < maxRateLimitBuckets+100; i++ {
		decoyIP := fmt.Sprintf("198.%d.%d.%d", (i>>16)&0xff, (i>>8)&0xff, i&0xff)
		limiter.Allow(decoyIP)
	}

	// 高频已封禁攻击者桶不得被低频新桶淘汰
	if ok, _, _ := limiter.Allow(attackerIP); ok {
		t.Fatalf("【安全漏洞】高频受限 IP 桶被大量低频假 IP 驱逐，导致限流被绕过")
	}
}

func TestMemoryRateLimiter_IPv6Prefix64Normalization(t *testing.T) {
	limiter := NewMemoryRateLimiter(2, time.Minute)
	defer limiter.Stop()

	if ok, _, _ := limiter.Allow("2001:db8:abcd:0012::1"); !ok {
		t.Fatalf("IPv6 #1 should pass")
	}
	if ok, _, _ := limiter.Allow("2001:db8:abcd:0012::2"); !ok {
		t.Fatalf("IPv6 #2 should pass")
	}
	// 同一个 /64 子网下更换低 64 位主机地址仍应共享限流桶并被 429 拦截
	if ok, _, _ := limiter.Allow("2001:db8:abcd:0012:ffff:ffff:ffff:9999"); ok {
		t.Fatalf("【安全漏洞】同一 IPv6 /64 子网切换主机后缀绕过了限流器")
	}
	// 不同 /64 子网不受影响
	if ok, _, _ := limiter.Allow("2001:db8:abcd:0013::1"); !ok {
		t.Fatalf("不同 IPv6 /64 子网应独立计数并放行")
	}
}
