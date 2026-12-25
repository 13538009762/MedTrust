package repository

import (
	"log"
	"sort"
	"sync"
	"time"
)

const (
	defaultMaxCacheEntries         = 20000
	defaultMaxSecurityCacheEntries = 50000
	defaultMaxTicketCacheEntries   = 20000
)

type memoryCacheItem struct {
	val      interface{}
	expireAt time.Time
}

// MemoryCache 用于在无 Redis 环境下的内存降级容灾实现 (具备容量上限淘汰、惰性淘汰与后台 Ticker 定期回收机制，杜绝内存泄漏)
type MemoryCache struct {
	mu         sync.RWMutex
	items      map[string]memoryCacheItem
	maxEntries int
	stop       chan struct{}
	closeOnce  sync.Once
}

func NewMemoryCache(cleanInterval time.Duration) *MemoryCache {
	return NewMemoryCacheWithCap(cleanInterval, defaultMaxCacheEntries)
}

func NewMemoryCacheWithCap(cleanInterval time.Duration, maxEntries int) *MemoryCache {
	if cleanInterval <= 0 {
		cleanInterval = 1 * time.Minute
	}
	if maxEntries <= 0 {
		maxEntries = defaultMaxCacheEntries
	}
	c := &MemoryCache{
		items:      make(map[string]memoryCacheItem),
		maxEntries: maxEntries,
		stop:       make(chan struct{}),
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[MemoryCache] ⚠️ cleanup goroutine panic recovered: %v", r)
			}
		}()
		ticker := time.NewTicker(cleanInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				func() {
					defer func() {
						if r := recover(); r != nil {
							log.Printf("[MemoryCache] ⚠️ sweep tick panic recovered: %v", r)
						}
					}()
					c.mu.Lock()
					now := time.Now()
					for k, item := range c.items {
						if now.After(item.expireAt) {
							delete(c.items, k)
						}
					}
					c.mu.Unlock()
				}()
			case <-c.stop:
				return
			}
		}
	}()
	return c
}

var (
	// DefaultCache 保留用于通用低敏感缓存及向后兼容
	DefaultCache = NewMemoryCache(1 * time.Minute)
	// SecurityCache 专用高安全域内存池：仅存放 JWT 黑名单、用户封禁状态、改密时间戳、密钥锁定记录，
	// 与一次性票据池严格物理隔离，防止高并发刷 Ticket 挤出黑名单或锁号状态。
	SecurityCache = NewMemoryCacheWithCap(1*time.Minute, defaultMaxSecurityCacheEntries)
	// TicketCache 专用普通一次性票据池：仅存放短时 SSE/附件接入票据。
	TicketCache = NewMemoryCacheWithCap(1*time.Minute, defaultMaxTicketCacheEntries)
)

// CloseAllCaches 优雅关闭所有全局内存缓存清理协程
func CloseAllCaches() {
	DefaultCache.Close()
	SecurityCache.Close()
	TicketCache.Close()
}

func (c *MemoryCache) Len() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.items)
}

func (c *MemoryCache) evictLocked(now time.Time) {
	// 1. 先清理已过期条目
	for k, item := range c.items {
		if now.After(item.expireAt) {
			delete(c.items, k)
		}
	}
	// 2. 仍达容量上限时，抽样淘汰最早过期的条目，严控堆内存与持锁尾延迟
	if len(c.items) >= c.maxEntries {
		const maxEvictSample = 256
		type keyExpiry struct {
			key      string
			expireAt time.Time
		}
		sampleCap := len(c.items)
		if sampleCap > maxEvictSample {
			sampleCap = maxEvictSample
		}
		candidates := make([]keyExpiry, 0, sampleCap)
		for k, item := range c.items {
			candidates = append(candidates, keyExpiry{key: k, expireAt: item.expireAt})
			if len(candidates) >= sampleCap {
				break
			}
		}
		sort.Slice(candidates, func(i, j int) bool {
			return candidates[i].expireAt.Before(candidates[j].expireAt)
		})
		evictBatch := c.maxEntries / 10
		if evictBatch < 1 {
			evictBatch = 1
		}
		need := len(c.items) - c.maxEntries + evictBatch
		if need > len(candidates) {
			need = len(candidates)
		}
		for i := 0; i < need; i++ {
			delete(c.items, candidates[i].key)
		}
	}
}

func (c *MemoryCache) Set(key string, val interface{}, ttl time.Duration) {
	now := time.Now()
	expireAt := now.Add(ttl)

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.items == nil {
		c.items = make(map[string]memoryCacheItem)
	}
	if _, exists := c.items[key]; !exists && c.maxEntries > 0 && len(c.items) >= c.maxEntries {
		c.evictLocked(now)
	}

	c.items[key] = memoryCacheItem{val: val, expireAt: expireAt}
}

func (c *MemoryCache) Get(key string) (interface{}, bool) {
	c.mu.RLock()
	item, ok := c.items[key]
	c.mu.RUnlock()
	if !ok {
		return nil, false
	}
	if time.Now().After(item.expireAt) {
		c.mu.Lock()
		if cur, exists := c.items[key]; exists && time.Now().After(cur.expireAt) {
			delete(c.items, key)
		}
		c.mu.Unlock()
		return nil, false
	}
	return item.val, true
}

func (c *MemoryCache) Delete(key string) {
	c.mu.Lock()
	delete(c.items, key)
	c.mu.Unlock()
}

// GetAndDelete 原子地取出并删除键，供一次性票据等防重放场景使用。
func (c *MemoryCache) GetAndDelete(key string) (interface{}, bool) {
	c.mu.Lock()
	item, ok := c.items[key]
	if ok {
		delete(c.items, key)
	}
	c.mu.Unlock()
	if !ok {
		return nil, false
	}
	if time.Now().After(item.expireAt) {
		return nil, false
	}
	return item.val, true
}

// IncrFixedWindow 原子固定窗口递增：仅在首次写入或已过期时设定 expireAt=now+ttl，
// 后续递增严格保留原过期时间，与 Redis Lua 固定窗口语义完全一致。
func (c *MemoryCache) IncrFixedWindow(key string, ttl time.Duration) int {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.items == nil {
		c.items = make(map[string]memoryCacheItem)
	}
	if item, ok := c.items[key]; ok && now.Before(item.expireAt) {
		cur := 0
		if n, okInt := item.val.(int); okInt {
			cur = n
		}
		cur++
		c.items[key] = memoryCacheItem{val: cur, expireAt: item.expireAt}
		return cur
	}
	if _, exists := c.items[key]; !exists && c.maxEntries > 0 && len(c.items) >= c.maxEntries {
		c.evictLocked(now)
	}
	c.items[key] = memoryCacheItem{val: 1, expireAt: now.Add(ttl)}
	return 1
}

func (c *MemoryCache) Close() {
	if c == nil {
		return
	}
	c.closeOnce.Do(func() {
		if c.stop != nil {
			close(c.stop)
		}
	})
}
