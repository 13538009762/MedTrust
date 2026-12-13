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
