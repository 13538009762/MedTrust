package captcha

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCaptchaExpiredTokenRejected(t *testing.T) {
	secret := resolveCaptchaSecret()
	expiredAt := time.Now().Add(-10 * time.Minute).Unix()
	nonce := int64(123456789)

	expiredPayload := CaptchaPayload{
		AnswerMAC: computeAnswerMAC(secret, nonce, expiredAt, "7"),
		ExpiresAt: expiredAt,
		Nonce:     nonce,
	}
	payloadBytes, _ := json.Marshal(expiredPayload)
	expiredB64 := base64.RawURLEncoding.EncodeToString(payloadBytes)

	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(expiredB64))
	expiredSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	expiredToken := expiredB64 + "." + expiredSig

	if ok, msg := VerifyCaptcha(expiredToken, "7"); ok {
		t.Fatalf("Expected expired token to be rejected")
	} else {
		t.Logf("Expired token properly rejected: %s", msg)
	}
}

func TestCaptchaLifecycle_InternalVectorAndSingleUse(t *testing.T) {
	res, correctAns, err := generateCaptchaWithAnswer()
	if err != nil {
		t.Fatalf("generateCaptchaWithAnswer failed: %v", err)
	}
	svgBytes, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(res.CaptchaImg, "data:image/svg+xml;base64,"))
	if err != nil {
		t.Fatalf("decode svg failed: %v", err)
	}
	if strings.Contains(strings.ToLower(string(svgBytes)), "<text") {
		t.Fatalf("SVG must not contain <text> tags")
	}

	// 1. 错答立即作废
	if ok, _ := VerifyCaptcha(res.CaptchaToken, "wrong_999"); ok {
		t.Fatalf("Expected wrong answer to fail")
	}
	if ok, _ := VerifyCaptcha(res.CaptchaToken, correctAns); ok {
		t.Fatalf("Wrong-answered token must be invalidated immediately")
	}

	// 2. 新 token 正确答案放行且不可重放
	res2, ans2, err := generateCaptchaWithAnswer()
	if err != nil {
		t.Fatalf("generateCaptchaWithAnswer #2 failed: %v", err)
	}
	if ok, msg := VerifyCaptcha(res2.CaptchaToken, ans2); !ok {
		t.Fatalf("Expected correct answer to succeed, got: %s", msg)
	}
	if ok, _ := VerifyCaptcha(res2.CaptchaToken, ans2); ok {
		t.Fatalf("Expected replayed token to be rejected")
	}
}

func TestCaptchaConcurrentReplayProtection(t *testing.T) {
	res, ans, err := generateCaptchaWithAnswer()
	if err != nil {
		t.Fatalf("generateCaptchaWithAnswer failed: %v", err)
	}

	const goroutines = 32
	var wg sync.WaitGroup
	var successCount int32
	start := make(chan struct{})

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if ok, _ := VerifyCaptcha(res.CaptchaToken, ans); ok {
				atomic.AddInt32(&successCount, 1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if successCount != 1 {
		t.Fatalf("并发重放防护失效：期望恰好 1 次通过，实际通过 %d 次", successCount)
	}
}

func TestCaptchaDistributedSETNXReplayProtection(t *testing.T) {
	// 模拟分布式 Redis SETNX 跨节点防重放：即使节点 B 本地内存为空，只要共享 SETNX 已被节点 A 消费，节点 B 必须拒绝
	sharedStore := make(map[string]bool)
	var mu sync.Mutex
	origHook := distributedConsumeNX
	distributedConsumeNX = func(key string, ttl time.Duration) (bool, bool) {
		mu.Lock()
		defer mu.Unlock()
		if sharedStore[key] {
			return true, false // Redis 已存在 -> 拒绝重放
		}
		sharedStore[key] = true
		return true, true // SETNX 首次成功
	}
	defer func() { distributedConsumeNX = origHook }()

	res, ans, err := generateCaptchaWithAnswer()
	if err != nil {
		t.Fatalf("generateCaptchaWithAnswer failed: %v", err)
	}

	// 节点 A 首次消费成功
	if ok, msg := VerifyCaptcha(res.CaptchaToken, ans); !ok {
		t.Fatalf("Node A expected VerifyCaptcha to succeed, got: %s", msg)
	}
	// 清空本地内存模拟节点 B 重放
	usedTokensLock.Lock()
	usedTokens = make(map[string]int64)
	usedTokensLock.Unlock()

	if ok, _ := VerifyCaptcha(res.CaptchaToken, ans); ok {
		t.Fatalf("Node B must reject replayed token via distributed SETNX")
	}
}

func TestGenerateCaptcha_SingleDigitRange(t *testing.T) {
	for i := 0; i < 200; i++ {
		_, ansStr, err := generateCaptchaWithAnswer()
		if err != nil {
			t.Fatalf("generateCaptchaWithAnswer failed: %v", err)
		}
		ans, err := strconv.Atoi(ansStr)
		if err != nil {
			t.Fatalf("expected numeric answer, got %q: %v", ansStr, err)
		}
		if ans < 0 || ans > 18 {
			t.Fatalf("expected single-digit math answer in [0, 18], got %d", ans)
		}
	}
}
