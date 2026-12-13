package middleware

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
)

// normalizeRateLimitIP 归一化限流客户端 IP：
// - IPv4 归一化为标准点分十进制；
// - IPv6 归一化至 /64 前缀子网，防止攻击者在单段 IPv6 /64 分配内轮换低 64 位主机后缀绕过限流。
func normalizeRateLimitIP(rawIP string) string {
	s := strings.TrimSpace(rawIP)
	if s == "" {
		return "unknown"
	}
	if host, _, err := net.SplitHostPort(s); err == nil && host != "" {
		s = host
	}
	s = strings.TrimPrefix(strings.TrimSuffix(s, "]"), "[")
	parsed := net.ParseIP(s)
	if parsed == nil {
		return s
	}
	if ip4 := parsed.To4(); ip4 != nil {
		return ip4.String()
	}
	ip6 := parsed.To16()
	if ip6 != nil {
		masked := ip6.Mask(net.CIDRMask(64, 128))
		return masked.String() + "/64"
	}
	return s
}

const maxRateLimitBuckets = 10000

var (
	rateLimitersMu         sync.Mutex
	registeredRateLimiters []*MemoryRateLimiter
)

// StopAllRateLimiters 优雅停止所有由路由注册的限流器后台清理协程
func StopAllRateLimiters() {
	rateLimitersMu.Lock()
	limiters := registeredRateLimiters
	registeredRateLimiters = nil
	rateLimitersMu.Unlock()
	for _, l := range limiters {
		l.Stop()
	}
}

type ipBucket struct {
	count     int
	resetTime time.Time
}

type MemoryRateLimiter struct {
	mu        sync.Mutex
	buckets   map[string]*ipBucket
	limit     int
	window    time.Duration
	stopChan  chan struct{}
	closeOnce sync.Once
}

func NewMemoryRateLimiter(limit int, window time.Duration) *MemoryRateLimiter {
	limiter := &MemoryRateLimiter{
		buckets:  make(map[string]*ipBucket),
		limit:    limit,
		window:   window,
		stopChan: make(chan struct{}),
	}

	// 启动定期清理过期 IP 桶的后台协程，防止内存泄露
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[RateLimit] ⚠️ cleanup goroutine panic recovered: %v", r)
			}
		}()
		ticker := time.NewTicker(2 * window)
		defer ticker.Stop()
		for {
			select {
			case <-limiter.stopChan:
				return
			case <-ticker.C:
				limiter.mu.Lock()
				now := time.Now()
				for ip, b := range limiter.buckets {
					if now.After(b.resetTime) {
						delete(limiter.buckets, ip)
					}
				}
				limiter.mu.Unlock()
			}
		}
	}()

	return limiter
}

// Stop 优雅终止限流器的后台清理协程
func (limiter *MemoryRateLimiter) Stop() {
	if limiter == nil {
		return
	}
	limiter.closeOnce.Do(func() {
		if limiter.stopChan != nil {
			close(limiter.stopChan)
		}
	})
}

func (limiter *MemoryRateLimiter) Allow(ip string) (bool, int, time.Duration) {
	ip = normalizeRateLimitIP(ip)

	limiter.mu.Lock()
	defer limiter.mu.Unlock()

	now := time.Now()
	b, exists := limiter.buckets[ip]

	if !exists || now.After(b.resetTime) {
		if !exists && len(limiter.buckets) >= maxRateLimitBuckets {
			// 先清扫已过期条目；仍满时优先淘汰低频桶（保护高频/已触顶限流桶不被假 IP 洪水驱逐洗白）
			for k, item := range limiter.buckets {
				if now.After(item.resetTime) {
					delete(limiter.buckets, k)
				}
			}
			if len(limiter.buckets) >= maxRateLimitBuckets {
				type kv struct {
					ip    string
					count int
					reset time.Time
				}
				items := make([]kv, 0, len(limiter.buckets))
				for k, item := range limiter.buckets {
					items = append(items, kv{ip: k, count: item.count, reset: item.resetTime})
				}
				sort.Slice(items, func(i, j int) bool {
					if items[i].count != items[j].count {
						return items[i].count < items[j].count
					}
					return items[i].reset.Before(items[j].reset)
				})
				evictBatch := maxRateLimitBuckets / 20
				if evictBatch < 1 {
					evictBatch = 1
				}
				need := len(limiter.buckets) - maxRateLimitBuckets + evictBatch
				if need > len(items) {
					need = len(items)
				}
				for i := 0; i < need; i++ {
					delete(limiter.buckets, items[i].ip)
				}
			}
		}
		limiter.buckets[ip] = &ipBucket{
			count:     1,
			resetTime: now.Add(limiter.window),
		}
		return true, limiter.limit - 1, limiter.window
	}

	if b.count < limiter.limit {
		b.count++
		remaining := limiter.limit - b.count
		return true, remaining, b.resetTime.Sub(now)
	}

	retryAfter := b.resetTime.Sub(now)
	if retryAfter < time.Second {
		retryAfter = time.Second
	}
	return false, 0, retryAfter
}

// RateLimitMiddleware 基于客户端 IP 的限流中间件 (防暴力破解与 API 洪水攻击)
func RateLimitMiddleware(limit int, window time.Duration) gin.HandlerFunc {
	limiter := NewMemoryRateLimiter(limit, window)
	rateLimitersMu.Lock()
	registeredRateLimiters = append(registeredRateLimiters, limiter)
	rateLimitersMu.Unlock()

	return func(c *gin.Context) {
		ip := c.ClientIP()
		if ip == "" {
			ip = "unknown"
		}

		allowed, remaining, retryAfter := limiter.Allow(ip)
		c.Writer.Header().Set("X-RateLimit-Limit", fmt.Sprintf("%d", limit))
		c.Writer.Header().Set("X-RateLimit-Remaining", fmt.Sprintf("%d", remaining))

		if !allowed {
			seconds := int(retryAfter.Seconds())
			if seconds <= 0 {
				seconds = 1
			}
			c.Writer.Header().Set("Retry-After", fmt.Sprintf("%d", seconds))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, model.Response{
				Code:    429,
				Message: fmt.Sprintf("请求过于频繁，系统已触发安全限流，请 %d 秒后重试", seconds),
			})
			return
		}

		c.Next()
	}
}
