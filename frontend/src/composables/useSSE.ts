import { ref, onScopeDispose } from 'vue'
import { ElNotification } from 'element-plus'
import router from '../router'
import { createSSETicketApi } from '../api/auth'
import { onAuthCleared } from '../stores/auth'

export interface SSENotifyEvent {
  type: 'access_request' | 'request_approved' | 'request_rejected' | 'break_glass' | string
  title: string
  message: string
  payload?: Record<string, unknown>
}

type EventCallback = (event: SSENotifyEvent) => void

const isConnected = ref(false)
const eventListeners: EventCallback[] = []
let eventSource: EventSource | null = null
let reconnectTimer: ReturnType<typeof setTimeout> | null = null
let reconnectAttempt = 0
let isConnecting = false
let connectSeq = 0
let activeToken: string | null = null
const RECONNECT_BACKOFF_MS = [5000, 10000, 20000, 30000, 60000]
let authClearRegistered = false

function teardownSSE() {
  connectSeq += 1
  isConnecting = false
  activeToken = null
  if (reconnectTimer) {
    clearTimeout(reconnectTimer)
    reconnectTimer = null
  }
  if (eventSource) {
    try {
      eventSource.close()
    } catch {}
    eventSource = null
  }
  isConnected.value = false
  reconnectAttempt = 0
}

const activeBreakGlassNotices: Array<{ close: () => void }> = []

export function useSSE() {
  const localListeners: EventCallback[] = []
  if (!authClearRegistered) {
    authClearRegistered = true
    onAuthCleared(() => teardownSSE())
  }

  onScopeDispose(() => {
    localListeners.forEach((cb) => {
      const idx = eventListeners.indexOf(cb)
      if (idx !== -1) eventListeners.splice(idx, 1)
    })
    localListeners.length = 0
  })

  function scheduleReconnect() {
    if (reconnectTimer) return
    const baseDelay = RECONNECT_BACKOFF_MS[Math.min(reconnectAttempt, RECONNECT_BACKOFF_MS.length - 1)]
    // 叠加 ±20% 随机抖动，防止服务端重启时所有客户端同毫秒重连雪崩
    const jitterFactor = 0.8 + Math.random() * 0.4
    const delay = Math.round(baseDelay * jitterFactor)
    reconnectAttempt += 1
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null
      const currentToken = sessionStorage.getItem('medtrust_token')
      if (currentToken) {
        connect(currentToken)
      }
    }, delay)
  }
  function addEventListener(cb: EventCallback) {
    if (!eventListeners.includes(cb)) {
      eventListeners.push(cb)
      localListeners.push(cb)
    }
    return () => {
      const idx = eventListeners.indexOf(cb)
      if (idx !== -1) eventListeners.splice(idx, 1)
      const localIdx = localListeners.indexOf(cb)
      if (localIdx !== -1) localListeners.splice(localIdx, 1)
    }
  }

  function notifySubscribers(event: SSENotifyEvent) {
    ;[...eventListeners].forEach(cb => {
      try {
        cb(event)
      } catch (e) {
        console.error('[SSE] Listener error:', e)
      }
    })
  }

  async function connect(token?: string) {
    const effectiveToken = token || sessionStorage.getItem('medtrust_token')
    if (!effectiveToken) return

    const tokenChanged = activeToken !== null && activeToken !== effectiveToken
    if (tokenChanged) {
      teardownSSE()
    } else {
      if (isConnecting) return
      if (
        eventSource &&
        (eventSource.readyState === EventSource.OPEN || eventSource.readyState === EventSource.CONNECTING)
      ) {
        return
      }
    }

    const seq = ++connectSeq
    activeToken = effectiveToken
    isConnecting = true
    let ticket = ''
    let fatalAuthDenied = false
    try {
      try {
        const res = await createSSETicketApi()
        if (res && res.code === 200 && res.data?.ticket) {
          ticket = res.data.ticket
        } else if (res && (res.code === 401 || res.code === 403)) {
          fatalAuthDenied = true
        }
      } catch (err: unknown) {
        const errObj = err as { code?: number; response?: { status?: number } } | null
        const status = errObj?.code ?? errObj?.response?.status
        if (status === 401 || status === 403) {
          fatalAuthDenied = true
        }
        console.warn('[MedTrust SSE] 获取单次 Ticket 失败:', err)
      }

      // 登出清理、账号切换或后续连接已接管时放弃本次过期票据建连
      if (seq !== connectSeq || activeToken !== effectiveToken || !sessionStorage.getItem('medtrust_token')) {
        return
      }

      if (fatalAuthDenied) {
        return
      }

      if (eventSource) {
        try {
          eventSource.close()
        } catch {}
        eventSource = null
      }

      // 严禁在 URL 查询参数中降级透传长效 JWT，无有效一次性票据时交由重连定时器指数退避重试
      if (!ticket) {
        scheduleReconnect()
        return
      }

      const baseApi = import.meta.env.VITE_API_BASE_URL || '/api/v1'
      const sseUrl = `${baseApi}/notifications/stream?ticket=${encodeURIComponent(ticket)}`

      try {
        const es = new EventSource(sseUrl)
        eventSource = es

        es.addEventListener('connected', () => {
          if (seq !== connectSeq) return
          isConnected.value = true
          reconnectAttempt = 0
          if (reconnectTimer) {
            clearTimeout(reconnectTimer)
            reconnectTimer = null
          }
          console.log('[MedTrust SSE] 实时双向业务通知长连接建立成功')
        })

        es.addEventListener('notify', (e: MessageEvent) => {
          if (seq !== connectSeq) return
          try {
            const event: SSENotifyEvent = JSON.parse(e.data)
            handleIncomingEvent(event)
            notifySubscribers(event)
          } catch (err) {
            console.error('[MedTrust SSE] 解析通知数据失败:', err)
          }
        })

        es.addEventListener('heartbeat', () => {
          if (seq !== connectSeq) return
          isConnected.value = true
        })

        es.onerror = () => {
          if (seq !== connectSeq) return
          isConnected.value = false
          if (eventSource === es) {
            try {
              es.close()
            } catch {}
            eventSource = null
          } else {
            try {
              es.close()
            } catch {}
          }
          scheduleReconnect()
        }
      } catch (e) {
        console.warn('[MedTrust SSE] 创建 EventSource 异常:', e)
        if (seq === connectSeq) {
          scheduleReconnect()
        }
      }
    } finally {
      if (seq === connectSeq) {
        isConnecting = false
      }
    }
  }

  function handleIncomingEvent(event: SSENotifyEvent) {
    let notifyType: 'success' | 'warning' | 'info' | 'error' = 'info'
    let targetPath = ''

    switch (event.type) {
      case 'access_request':
        notifyType = 'warning'
        targetPath = '/patient/auth'
        break
      case 'request_approved':
        notifyType = 'success'
        targetPath = '/doctor/query/authorized'
        break
      case 'request_rejected':
        notifyType = 'error'
        targetPath = '/doctor/query/pending'
        break
      case 'break_glass':
        notifyType = 'error'
        targetPath = '/patient/emergency'
        break
      case 'emergency_reopened':
        notifyType = 'warning'
        targetPath = '/supervisor/emergency'
        break
      case 'user_status_changed':
        notifyType = event.payload?.status === 'RESTRICTED' ? 'warning' : 'success'
        targetPath = '/personal'
        break
      case 'key_unlock':
        notifyType = 'warning'
        targetPath = '/patient/auth'
        break
      case 'key_unlock_alert':
        notifyType = 'error'
        targetPath = '/patient/auth'
        break
      default:
        notifyType = 'info'
    }

    // PAT-04: 同类型 break_glass 通知去重替换防刷屏
    if (event.type === 'break_glass') {
      while (activeBreakGlassNotices.length > 0) {
        activeBreakGlassNotices.pop()?.close()
      }
    }

    const displayMessage = targetPath
      ? `${event.message || ''}（点击立即查看）`
      : event.message

    const instance = ElNotification({
      title: event.title || '系统即时通知',
      message: displayMessage,
      type: notifyType,
      duration: event.type === 'break_glass' || event.type === 'key_unlock_alert' ? 0 : 9000,
      position: 'top-right',
      dangerouslyUseHTMLString: false,
      onClick: () => {
        if (targetPath && router.currentRoute.value.path !== targetPath) {
          router.push(targetPath)
        }
      }
    })
    if (event.type === 'break_glass' && instance && typeof instance.close === 'function') {
      activeBreakGlassNotices.push(instance)
    }
  }

  function disconnect() {
    teardownSSE()
  }

  return {
    isConnected,
    connect,
    disconnect,
    addEventListener,
  }
}
