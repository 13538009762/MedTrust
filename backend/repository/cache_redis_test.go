package repository

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestMemoryCache_BoundedCapacityEviction(t *testing.T) {
	cache := NewMemoryCacheWithCap(5*time.Minute, 5)
	defer cache.Close()

	for i := 0; i < 12; i++ {
		cache.Set(fmt.Sprintf("k-%02d", i), i, time.Duration(i+1)*time.Minute)
	}
	if cache.Len() > 5 {
		t.Fatalf("expected cache length bounded <= 5, got %d", cache.Len())
	}
	// Latest keys with longest TTL should still exist
	if _, ok := cache.Get("k-11"); !ok {
		t.Fatalf("expected newest entry k-11 to remain after eviction")
	}
}

func TestEnsureDSNTimeouts_AddsMissingOnly(t *testing.T) {
	noQuery := ensureDSNTimeouts("root:pass@tcp(127.0.0.1:3306)/medtrust")
	if !strings.Contains(noQuery, "?timeout=5s&readTimeout=15s&writeTimeout=15s") {
		t.Fatalf("unexpected DSN without query: %s", noQuery)
	}

	partial := ensureDSNTimeouts("root:pass@tcp(127.0.0.1:3306)/medtrust?charset=utf8mb4&readTimeout=3s")
	if !strings.Contains(partial, "timeout=5s") || !strings.Contains(partial, "writeTimeout=15s") {
		t.Fatalf("expected missing timeouts appended, got: %s", partial)
	}
	if strings.Count(partial, "readTimeout=") != 1 {
		t.Fatalf("readTimeout should not be duplicated, got: %s", partial)
	}
}

func TestSSETicket_SingleConsumeSemantics(t *testing.T) {
	ticket := fmt.Sprintf("tkt-batch2-%d", time.Now().UnixNano())
	if err := StoreSSETicket(ticket, "user:42", 30*time.Second); err != nil {
		t.Fatalf("StoreSSETicket failed: %v", err)
	}

	val, ok := ConsumeSSETicket(ticket)
	if !ok || val != "user:42" {
		t.Fatalf("first consume failed: ok=%v val=%q", ok, val)
	}
	if val2, ok2 := ConsumeSSETicket(ticket); ok2 || val2 != "" {
		t.Fatalf("second consume must fail to prevent double-spend, got ok=%v val=%q", ok2, val2)
	}
}

func TestRedisCircuitBreaker_TripsOnRepeatedErrors(t *testing.T) {
	savedRDB := RDB
	savedAvail := redisAvailable.Load()
	redisCircuitMu.Lock()
	savedFails := redisConsecFailures
	savedOpenUntil := redisOpenUntil
	redisCircuitMu.Unlock()

	defer func() {
		RDB = savedRDB
		redisAvailable.Store(savedAvail)
		redisCircuitMu.Lock()
		redisConsecFailures = savedFails
		redisOpenUntil = savedOpenUntil
		redisCircuitMu.Unlock()
	}()

	RDB = redis.NewClient(&redis.Options{Addr: "127.0.0.1:19996"})
	defer RDB.Close()
	redisAvailable.Store(true)
	redisCircuitMu.Lock()
	redisConsecFailures = 0
	redisOpenUntil = time.Time{}
	redisCircuitMu.Unlock()

	// redis.Nil must NOT trip the circuit
	recordRedisResult(redis.Nil)
	if !IsRedisAvailable() {
		t.Fatalf("redis.Nil must keep circuit closed")
	}

	for i := 0; i < redisCircuitThreshold; i++ {
		recordRedisResult(errors.New("connection refused"))
	}
	if IsRedisAvailable() {
		t.Fatalf("expected circuit breaker to open after %d errors", redisCircuitThreshold)
	}
	if canUseRedis() {
		t.Fatalf("expected canUseRedis() false during open cooldown window")
	}
}

func TestCacheDomainIsolation_TicketFloodDoesNotEvictSecurityCache(t *testing.T) {
	origSecurity := SecurityCache
	origTicket := TicketCache
	origAvail := redisAvailable.Load()
	origRDB := RDB

	// 离线降级模式 + 小容量票据池模拟高并发刷 Ticket 洪水
	redisAvailable.Store(false)
	RDB = nil
	SecurityCache = NewMemoryCacheWithCap(5*time.Minute, 100)
	TicketCache = NewMemoryCacheWithCap(5*time.Minute, 10)
	defer func() {
		SecurityCache.Close()
		TicketCache.Close()
		SecurityCache = origSecurity
		TicketCache = origTicket
		redisAvailable.Store(origAvail)
		RDB = origRDB
	}()

	// 1. 写入安全关键状态：JWT 黑名单、封禁状态、改密时间戳、密钥解锁锁定
	revokedToken := "jwt.revoked.critical.token"
	_ = BlacklistToken(revokedToken, 30*time.Minute)
	CacheUserStatus(777, "DISABLED", 30*time.Minute)
	CachePasswordChangedAtNs(777, time.Now().UnixNano(), 30*time.Minute)
	SetKeyUnlockLock("doc:777", 15*time.Minute)

	// 2. 用远超票据池容量 (10) 的海量 SSE Ticket 刷爆 TicketCache
	for i := 0; i < 200; i++ {
		if err := StoreSSETicket(fmt.Sprintf("flood-ticket-%04d", i), `{"user_id":1,"role":"doctor"}`, 2*time.Hour); err != nil {
			t.Fatalf("StoreSSETicket failed: %v", err)
		}
	}

	if TicketCache.Len() > 10 {
		t.Fatalf("expected TicketCache bounded <= 10, got %d", TicketCache.Len())
	}

	// 3. 安全池中的所有黑名单/封禁/改密/锁定记录必须毫发无损
	if !IsTokenBlacklisted(revokedToken) {
		t.Fatalf("【安全漏洞】刷 SSE Ticket 驱逐了 Token 黑名单记录")
	}
	if st, ok := GetUserStatus(777); !ok || st != "DISABLED" {
		t.Fatalf("【安全漏洞】刷 SSE Ticket 驱逐了用户封禁状态缓存: ok=%v st=%q", ok, st)
	}
	if ts, ok := GetPasswordChangedAtNs(777); !ok || ts <= 0 {
		t.Fatalf("【安全漏洞】刷 SSE Ticket 驱逐了改密时间戳缓存")
	}
	if locked, _ := GetKeyUnlockLockRemaining("doc:777"); !locked {
		t.Fatalf("【安全漏洞】刷 SSE Ticket 驱逐了密钥防爆破锁定记录")
	}
}

func TestDualRead_SecurityCacheSurvivesRedisMissAndNewRecordQueryGuardsNilDB(t *testing.T) {
	origSecurity := SecurityCache
	origDB := DB
	SecurityCache = NewMemoryCacheWithCap(5*time.Minute, 100)
	DB = nil
	t.Cleanup(func() {
		SecurityCache.Close()
		SecurityCache = origSecurity
		DB = origDB
	})

	// 1. P0-1: NewRecordQuery on nil DB must return error instead of panicking
	if q, err := DefaultMedicalRepository.NewRecordQuery(); err == nil || q != nil {
		t.Fatalf("expected NewRecordQuery() error on nil DB, got q=%v err=%v", q, err)
	}

	// 2. P1-1: Dual-read honors SecurityCache entries even when Redis is available/empty
	tok := "hdr.payload.sig123456"
	key := canonicalBlacklistKey(tok)
	SecurityCache.Set(key, true, 5*time.Minute)
	if !IsTokenBlacklisted(tok) {
		t.Fatalf("IsTokenBlacklisted must honor SecurityCache entry")
	}

	expectedTs := time.Now().UnixNano()
	SecurityCache.Set(fmt.Sprintf("%s%d", UserPwdChangedPrefix, 888), expectedTs, 5*time.Minute)
	if ts, ok := GetPasswordChangedAtNs(888); !ok || ts != expectedTs {
		t.Fatalf("GetPasswordChangedAtNs must honor SecurityCache entry: ok=%v ts=%d want=%d", ok, ts, expectedTs)
	}

	SecurityCache.Set(KeyUnlockLockPrefix+"doc:888", time.Now().Add(10*time.Minute), 10*time.Minute)
	if locked, mins := GetKeyUnlockLockRemaining("doc:888"); !locked || mins <= 0 {
		t.Fatalf("GetKeyUnlockLockRemaining must honor SecurityCache entry: locked=%v mins=%d", locked, mins)
	}
}
