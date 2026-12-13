package sse

import (
	"sync"
)

// NotifyEvent 实时通知事件
type NotifyEvent struct {
	Type    string      `json:"type"`    // "access_request" | "request_approved" | "request_rejected" | "break_glass"
	Title   string      `json:"title"`   // 通知标题
	Message string      `json:"message"` // 通知具体内容
	Payload interface{} `json:"payload"` // 附带业务载荷
}

const (
	maxConnsPerUser = 8
	maxTotalConns   = 10000
)

// Hub 全局 SSE 客户端连接管理器
type Hub struct {
	mu         sync.RWMutex
	clients    map[uint64]map[chan NotifyEvent]bool
	totalConns int
	closed     bool
}

var Default = &Hub{
	clients: make(map[uint64]map[chan NotifyEvent]bool),
}

// Subscribe 注册一个用户的 SSE 接收通道（受单用户及全局最大连接数保护，超限或已关闭返回 nil）
func (h *Hub) Subscribe(userID uint64) chan NotifyEvent {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return nil
	}
	if h.totalConns >= maxTotalConns {
		return nil
	}
	userClients := h.clients[userID]
	if len(userClients) >= maxConnsPerUser {
		return nil
	}

	ch := make(chan NotifyEvent, 32)
	if userClients == nil {
		userClients = make(map[chan NotifyEvent]bool)
		h.clients[userID] = userClients
	}
	userClients[ch] = true
	h.totalConns++
	return ch
}

// Unsubscribe 注销并关闭用户的 SSE 通道 (带重复关闭保护)
func (h *Hub) Unsubscribe(userID uint64, ch chan NotifyEvent) {
	if ch == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	if userClients, ok := h.clients[userID]; ok {
		if userClients[ch] {
			delete(userClients, ch)
			h.totalConns--
			close(ch)
		}
		if len(userClients) == 0 {
			delete(h.clients, userID)
		}
	}
}

// Publish 向指定用户的所有在线客户端广播事件 (在读锁保护下非阻塞投递，彻底消除发送/关闭竞态)
func (h *Hub) Publish(userID uint64, event NotifyEvent) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	if userClients, ok := h.clients[userID]; ok {
		for ch := range userClients {
			select {
			case ch <- event:
			default:
			}
		}
	}
}

// BroadcastAll 向全平台所有在线连接广播（在读锁保护下非阻塞投递，彻底消除发送/关闭竞态）
func (h *Hub) BroadcastAll(event NotifyEvent) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for _, userClients := range h.clients {
		for ch := range userClients {
			select {
			case ch <- event:
			default:
			}
		}
	}
}

// OnlineCount 当前在线客户端总数
func (h *Hub) OnlineCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()

	return h.totalConns
}

// DisconnectUser 主动断开指定用户的全部活跃 SSE 长连接（用于封号、改密、重置密码、登出等会话吊销场景）
func (h *Hub) DisconnectUser(userID uint64) int {
	if userID == 0 {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	userClients, ok := h.clients[userID]
	if !ok {
		return 0
	}
	disconnected := 0
	for ch := range userClients {
		delete(userClients, ch)
		h.totalConns--
		close(ch)
		disconnected++
	}
	delete(h.clients, userID)
	return disconnected
}

// CloseAll 优雅关闭全部活跃 SSE 连接（在停机时先唤醒并断开长连接处理器，防止 http.Server.Shutdown 阻塞超时）
func (h *Hub) CloseAll() {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.closed = true
	for _, userClients := range h.clients {
		for ch := range userClients {
			close(ch)
		}
	}
	h.clients = make(map[uint64]map[chan NotifyEvent]bool)
	h.totalConns = 0
}
