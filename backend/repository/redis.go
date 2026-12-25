package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
	"medtrust-backend/config"
)

const (
	redisCircuitThreshold = 2
	redisCircuitCooldown  = 30 * time.Second
)

var (
	RDB                 *redis.Client
	redisOnce           sync.Once
	redisAvailable      atomic.Bool
	redisCircuitMu      sync.Mutex
	redisConsecFailures int
	redisOpenUntil      time.Time
)

// InitRedis 初始化 Redis 客户端连接并校验连通性，若未配置或连接失败则自动平滑降级至 MemoryCache 内存缓存
func InitRedis() {
	redisOnce.Do(func() {
		addr := config.AppConfig.Redis.Addr
		if addr == "" {
			addr = "127.0.0.1:6379"
		}

		RDB = redis.NewClient(&redis.Options{
			Addr:         addr,
			Password:     config.AppConfig.Redis.Password,
			DB:           config.AppConfig.Redis.DB,
			DialTimeout:  2 * time.Second,
			ReadTimeout:  2 * time.Second,
			WriteTimeout: 2 * time.Second,
		})

		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()

		if err := RDB.Ping(ctx).Err(); err != nil {
			redisAvailable.Store(false)
			redisCircuitMu.Lock()
			redisOpenUntil = time.Now().Add(redisCircuitCooldown)
			redisCircuitMu.Unlock()
			log.Printf("[Redis] ⚠️ Redis 服务未就绪 (%s: %v)，系统平滑启用 MemoryCache 内存缓存与 Token 黑名单容灾机制", addr, err)
		} else {
			redisAvailable.Store(true)
			log.Printf("[Redis] ✅ Redis 服务连接成功 (%s)，已启用分布式 Token 黑名单与高性能状态缓存", addr)
		}
	})
}

// IsRedisAvailable 返回当前 Redis 是否连通可用
func IsRedisAvailable() bool {
	return redisAvailable.Load()
}

// canUseRedis 判断是否允许执行 Redis 请求（熔断期间直接快速失败降级，冷却期满允许单次半开探测）
func canUseRedis() bool {
	if RDB == nil {
		return false
	}
	if redisAvailable.Load() {
		return true
	}
	redisCircuitMu.Lock()
	defer redisCircuitMu.Unlock()
	now := time.Now()
	if now.Before(redisOpenUntil) {
		return false
	}
	// 半开探测推进下一个冷却窗口，防止并发请求穿透雪崩
	redisOpenUntil = now.Add(redisCircuitCooldown)
	return true
}

func recordRedisResult(err error) {
	if err == nil || errors.Is(err, redis.Nil) {
		redisCircuitMu.Lock()
		wasDown := !redisAvailable.Load()
		redisConsecFailures = 0
		redisOpenUntil = time.Time{}
		redisAvailable.Store(true)
		redisCircuitMu.Unlock()
		if wasDown {
			log.Printf("[Redis] 🔄 Redis 探测恢复正常，熔断器关闭")
		}
		return
	}

	redisCircuitMu.Lock()
	redisConsecFailures++
	if redisConsecFailures >= redisCircuitThreshold {
		wasUp := redisAvailable.Swap(false)
		redisOpenUntil = time.Now().Add(redisCircuitCooldown)
		redisCircuitMu.Unlock()
		if wasUp {
			log.Printf("[Redis] ⚡ 连续失败触发熔断 (%s)，%v 内直接降级本地 MemoryCache: %v", RDB.Options().Addr, redisCircuitCooldown, err)
		}
		return
	}
	redisCircuitMu.Unlock()
}

// canonicalBlacklistKey 将 3 段 JWT 规范化为 header.payload 的 SHA-256 键（免疫签名段未用比特延展），
// jti:/sigin:/raw: 前缀键与非 3 段键保持原语义。
func canonicalBlacklistKey(tokenStr string) string {
	if strings.HasPrefix(tokenStr, "jti:") || strings.HasPrefix(tokenStr, "sigin:") || strings.HasPrefix(tokenStr, "raw:") {
		return "blacklist:" + tokenStr
	}
	parts := strings.Split(tokenStr, ".")
	if len(parts) == 3 && parts[0] != "" && parts[1] != "" {
		sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		return "blacklist:sigin:" + hex.EncodeToString(sum[:])
	}
	return "blacklist:" + tokenStr
}

// BlacklistToken 将注销的 JWT Token 加入黑名单（Redis 在线时作为单一权威源，离线或故障时降级本地 SecurityCache）
func BlacklistToken(tokenStr string, ttl time.Duration) error {
	key := canonicalBlacklistKey(tokenStr)
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}

	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
		err := RDB.Set(ctx, key, "revoked", ttl).Err()
		cancel()
		recordRedisResult(err)
		if err == nil {
			SecurityCache.Delete(key)
			return nil
		}
		log.Printf("[Redis] 写入 Token 黑名单失败: %v, 使用内存缓存兜底", err)
		SecurityCache.Set(key, true, ttl)
		return err
	}

	SecurityCache.Set(key, true, ttl)
	return nil
}

// IsTokenBlacklisted 检查 Token 是否在黑名单中（Redis 与本地 SecurityCache 双查取严，消除熔断恢复期间的吊销失忆）
func IsTokenBlacklisted(tokenStr string) bool {
	key := canonicalBlacklistKey(tokenStr)

	if _, ok := SecurityCache.Get(key); ok {
		return true
	}

	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		val, err := RDB.Get(ctx, key).Result()
		cancel()
		recordRedisResult(err)
		if err == nil {
			return val != ""
		}
	}

	return false
}

// CloseRedis 优雅关闭 Redis 连接
func CloseRedis() {
	redisAvailable.Store(false)
	if RDB != nil {
		_ = RDB.Close()
	}
}

const UserStatusCachePrefix = "user:status:"

// CacheUserStatus 将用户状态写入权威缓存（Redis 在线时直写 Redis 并清理本地残留，离线/异常降级 SecurityCache）
func CacheUserStatus(userID uint64, status string, ttl time.Duration) {
	if userID == 0 || status == "" {
		return
	}
	if ttl <= 0 {
		ttl = 60 * time.Second
	}
	key := fmt.Sprintf("%s%d", UserStatusCachePrefix, userID)

	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		err := RDB.Set(ctx, key, status, ttl).Err()
		cancel()
		recordRedisResult(err)
		if err == nil {
			SecurityCache.Delete(key)
			return
		}
	}
	SecurityCache.Set(key, status, ttl)
}

// GetUserStatus 获取用户账号状态（Redis 在线时直连单一权威源消除跨节点失效滞后，离线/异常降级 SecurityCache）
func GetUserStatus(userID uint64) (string, bool) {
	if userID == 0 {
		return "", false
	}
	key := fmt.Sprintf("%s%d", UserStatusCachePrefix, userID)

	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		val, err := RDB.Get(ctx, key).Result()
		cancel()
		recordRedisResult(err)
		if err == nil && val != "" {
			return val, true
		}
		if errors.Is(err, redis.Nil) {
			return "", false
		}
	}

	if val, ok := SecurityCache.Get(key); ok {
		if s, ok := val.(string); ok {
			return s, true
		}
	}

	return "", false
}

// InvalidateUserStatus 主动使指定用户的状态缓存失效 (写后失效，保证状态秒级强一致性)
func InvalidateUserStatus(userID uint64) {
	if userID == 0 {
		return
	}
	key := fmt.Sprintf("%s%d", UserStatusCachePrefix, userID)

	// 1. 清理安全域本地内存缓存
	SecurityCache.Delete(key)

	// 2. 清理 Redis 缓存
	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		err := RDB.Del(ctx, key).Err()
		cancel()
		recordRedisResult(err)
	}
}

const SSETicketPrefix = "sse:ticket:"

// StoreSSETicket 将单次有效 SSE 接入票据存入缓存 (TTL 默认为 60s)
// Redis 可用时仅写入 Redis 单源权威存储，消除 Redis GETDEL 返回 Nil 后本地兜底引起的双花重放风险。
func StoreSSETicket(ticket, data string, ttl time.Duration) error {
	if ticket == "" || data == "" {
		return fmt.Errorf("ticket and data cannot be empty")
	}
	if ttl <= 0 {
		ttl = 60 * time.Second
	}
	key := SSETicketPrefix + ticket

	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		err := RDB.Set(ctx, key, data, ttl).Err()
		cancel()
		recordRedisResult(err)
		if err == nil {
			return nil
		}
		log.Printf("[Redis] 写入 SSE Ticket 失败: %v, 回退本地内存缓存", err)
	}

	TicketCache.Set(key, data, ttl)
	return nil
}

// ConsumeSSETicket 原子获取并立即删除单次有效票据 (严格防双花与重放)
//
// Redis 在线时以原子 GETDEL 为唯一权威来源：返回 redis.Nil 说明已消费或过期，严禁再读本地缓存；
// 仅当 Redis 不可用或发生通信异常时，才使用独立票据池 TicketCache.GetAndDelete。
func ConsumeSSETicket(ticket string) (string, bool) {
	if ticket == "" {
		return "", false
	}
	key := SSETicketPrefix + ticket

	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		val, err := RDB.GetDel(ctx, key).Result()
		cancel()
		recordRedisResult(err)
		if err == nil && val != "" {
			TicketCache.Delete(key)
			return val, true
		}
		if errors.Is(err, redis.Nil) {
			return "", false
		}
		// Redis 出现网络或服务错误，回落本地票据池兜底
	}

	if val, ok := TicketCache.GetAndDelete(key); ok {
		if s, ok := val.(string); ok && s != "" {
			return s, true
		}
	}

	return "", false
}

const CaptchaUsedPrefix = "captcha:used:"

// ConsumeCaptchaTokenNX 通过 Redis SETNX 原子消费验证码令牌哈希（防跨实例并发重放）。
// 返回 (usedRedis=true, acquired=true) 表示首次抢占成功；(true, false) 表示已被重放消费；
// (false, false) 表示 Redis 不可用或发生通信故障，调用方应降级本地互斥表。
func ConsumeCaptchaTokenNX(tokenHash string, ttl time.Duration) (bool, bool) {
	if tokenHash == "" {
		return false, false
	}
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if !canUseRedis() {
		return false, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	acquired, err := RDB.SetNX(ctx, CaptchaUsedPrefix+tokenHash, "1", ttl).Result()
	cancel()
	recordRedisResult(err)
	if err != nil {
		return false, false
	}
	return true, acquired
}

const (
	UserPwdChangedPrefix    = "user:pwd_changed_ns:"
	UserMustChangePwdPrefix = "user:must_change_pwd:"
	KeyUnlockCounterPref    = "key_unlock:fail:"
	KeyUnlockLockPrefix     = "key_unlock:lock:"
)

// CacheUserMustChangePwd 缓存用户首次登录强制改密标记（Redis 在线时为单一权威源，避免 24h 本地脏缓存跨节点锁死/绕过）
func CacheUserMustChangePwd(userID uint64, mustChange bool, ttl time.Duration) {
	if userID == 0 {
		return
	}
	if ttl <= 0 {
		ttl = 60 * time.Second
	}
	key := fmt.Sprintf("%s%d", UserMustChangePwdPrefix, userID)
	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		val := "0"
		if mustChange {
			val = "1"
		}
		err := RDB.Set(ctx, key, val, ttl).Err()
		cancel()
		recordRedisResult(err)
		if err == nil {
			SecurityCache.Delete(key)
			return
		}
	}
	SecurityCache.Set(key, mustChange, ttl)
}

// GetUserMustChangePwd 读取用户强制改密标记（Redis 在线时直连权威源，离线/异常降级 SecurityCache）
func GetUserMustChangePwd(userID uint64) (bool, bool) {
	if userID == 0 {
		return false, false
	}
	key := fmt.Sprintf("%s%d", UserMustChangePwdPrefix, userID)
	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		val, err := RDB.Get(ctx, key).Result()
		cancel()
		recordRedisResult(err)
		if err == nil {
			return val == "1" || val == "true", true
		}
		if errors.Is(err, redis.Nil) {
			return false, false
		}
	}
	if val, ok := SecurityCache.Get(key); ok {
		if b, ok := val.(bool); ok {
			return b, true
		}
	}
	return false, false
}

// InvalidateUserMustChangePwd 失效用户强制改密标记缓存
func InvalidateUserMustChangePwd(userID uint64) {
	if userID == 0 {
		return
	}
	key := fmt.Sprintf("%s%d", UserMustChangePwdPrefix, userID)
	SecurityCache.Delete(key)
	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		err := RDB.Del(ctx, key).Err()
		cancel()
		recordRedisResult(err)
	}
}

// CachePasswordChangedAtNs 缓存用户最近一次改密/重置密码的纳秒时间戳（Redis 在线时直写 Redis 并清理本地残留，离线/异常降级 SecurityCache）
func CachePasswordChangedAtNs(userID uint64, tsNs int64, ttl time.Duration) {
	if userID == 0 {
		return
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	key := fmt.Sprintf("%s%d", UserPwdChangedPrefix, userID)
	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		err := RDB.Set(ctx, key, fmt.Sprintf("%d", tsNs), ttl).Err()
		cancel()
		recordRedisResult(err)
		if err == nil {
			SecurityCache.Delete(key)
			return
		}
	}
	SecurityCache.Set(key, tsNs, ttl)
}

// GetPasswordChangedAtNs 读取用户最近改密时间戳（Redis 与本地 SecurityCache 双查取最大值，消除熔断恢复后改密吊销失忆）
func GetPasswordChangedAtNs(userID uint64) (int64, bool) {
	if userID == 0 {
		return 0, false
	}
	key := fmt.Sprintf("%s%d", UserPwdChangedPrefix, userID)
	var maxTs int64
	found := false

	if val, ok := SecurityCache.Get(key); ok {
		if ts, ok := val.(int64); ok {
			maxTs = ts
			found = true
		}
	}

	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		val, err := RDB.Get(ctx, key).Int64()
		cancel()
		recordRedisResult(err)
		if err == nil {
			if !found || val > maxTs {
				maxTs = val
				found = true
			}
		}
	}
	return maxTs, found
}

// InvalidatePasswordChangedAtNs 清理用户改密时间戳缓存（双删 Redis 与本地容灾缓存）
func InvalidatePasswordChangedAtNs(userID uint64) {
	if userID == 0 {
		return
	}
	key := fmt.Sprintf("%s%d", UserPwdChangedPrefix, userID)
	SecurityCache.Delete(key)
	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		err := RDB.Del(ctx, key).Err()
		cancel()
		recordRedisResult(err)
	}
}

var keyUnlockIncrScript = redis.NewScript(`
local c = redis.call("INCR", KEYS[1])
if c == 1 or redis.call("PTTL", KEYS[1]) < 0 then
	redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
return c
`)

// IncrementKeyUnlockFailure 递增密钥解锁失败计数（Redis Lua 固定窗口原子自增，本地容灾采用 IncrFixedWindow 保持相同固定窗口语义）
func IncrementKeyUnlockFailure(scopeKey string, ttl time.Duration) int {
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	key := KeyUnlockCounterPref + scopeKey
	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		cnt, err := keyUnlockIncrScript.Run(ctx, RDB, []string{key}, ttl.Milliseconds()).Int64()
		cancel()
		recordRedisResult(err)
		if err == nil {
			return int(cnt)
		}
	}
	return SecurityCache.IncrFixedWindow(key, ttl)
}

// SetKeyUnlockLock 写入密钥解锁锁定窗口（Redis 在线时直写 Redis 并清理本地残留，离线/异常降级 SecurityCache）
func SetKeyUnlockLock(scopeKey string, ttl time.Duration) {
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	key := KeyUnlockLockPrefix + scopeKey
	until := time.Now().Add(ttl)
	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		err := RDB.Set(ctx, key, until.Unix(), ttl).Err()
		cancel()
		recordRedisResult(err)
		if err == nil {
			SecurityCache.Delete(key)
			return
		}
	}
	SecurityCache.Set(key, until, ttl)
}

// GetKeyUnlockLockRemaining 检查某维度是否处于密钥防爆破锁定窗口，返回 (locked, remainingMinutes)
// Redis 与本地 SecurityCache 双查取最大剩余锁定时间，消除熔断恢复后的锁定失忆
func GetKeyUnlockLockRemaining(scopeKey string) (bool, int) {
	key := KeyUnlockLockPrefix + scopeKey
	now := time.Now()
	var maxUntil time.Time

	if val, ok := SecurityCache.Get(key); ok {
		if until, ok := val.(time.Time); ok && until.After(now) && until.After(maxUntil) {
			maxUntil = until
		}
	}

	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		ts, err := RDB.Get(ctx, key).Int64()
		cancel()
		recordRedisResult(err)
		if err == nil {
			until := time.Unix(ts, 0)
			if until.After(now) && until.After(maxUntil) {
				maxUntil = until
			}
		}
	}
	if !maxUntil.IsZero() {
		return true, int(maxUntil.Sub(now).Minutes()) + 1
	}
	return false, 0
}

// ClearKeyUnlockFailure 清除单维度密钥解锁失败计数与锁定状态
func ClearKeyUnlockFailure(scopeKey string) {
	cntKey := KeyUnlockCounterPref + scopeKey
	lockKey := KeyUnlockLockPrefix + scopeKey
	SecurityCache.Delete(cntKey)
	SecurityCache.Delete(lockKey)
	if canUseRedis() {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		err := RDB.Del(ctx, cntKey, lockKey).Err()
		cancel()
		recordRedisResult(err)
	}
}
