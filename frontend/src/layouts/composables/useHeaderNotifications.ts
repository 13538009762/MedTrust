import { ref, computed } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { listPendingAccessRequestsApi, listNotificationsApi } from '@/api'
import { formatNotificationTime } from '@/utils/userProfileUtils'
import type { SSENotifyEvent } from '@/composables/useSSE'
import type { NotificationItem } from '@/types'

export interface HeaderNotificationItem {
  uid: string
  bizKey: string
  type: string
  title: string
  message: string
  timeText: string
  read: boolean
  targetPath?: string
}

export function normalizeNotifyType(type: string): string {
  return type === 'break_glass_alert' ? 'break_glass' : type
}

export function deriveBizKey(
  type: string,
  id?: number | string | unknown,
  payload?: Record<string, unknown>,
  explicitKey?: string,
): string {
  if (explicitKey) return explicitKey
  const norm = normalizeNotifyType(type)
  if (norm === 'break_glass' && typeof payload?.event_no === 'string' && payload.event_no) {
    return `break_glass:${payload.event_no}`
  }
  if (norm === 'exam_order_pending' && typeof payload?.order_no === 'string' && payload.order_no) {
    return `exam_order:${payload.order_no}`
  }
  if (norm === 'emergency_reopened' && typeof payload?.event_no === 'string' && payload.event_no) {
    return `emergency_event:${payload.event_no}`
  }
  if (typeof id === 'string' || typeof id === 'number') {
    if (String(id) !== '') {
      return `${norm}:${id}`
    }
  }
  return `${norm}:sse:${Date.now()}_${Math.random().toString(36).slice(2, 6)}`
}

export function targetPathForNotifyType(type: string): string | undefined {
  switch (normalizeNotifyType(type)) {
    case 'access_request':
    case 'key_unlock':
    case 'key_unlock_alert':
      return '/patient/auth'
    case 'break_glass':
      return '/patient/emergency'
    case 'emergency_audit_pending':
    case 'emergency_reopened':
      return '/supervisor/emergency'
    case 'request_approved':
      return '/doctor/query/authorized'
    case 'request_rejected':
      return '/doctor/query/pending'
    case 'exam_order_pending':
      return '/doctor/lab-center'
    default:
      return undefined
  }
}

export function useHeaderNotifications(getUserInfo: () => { id?: number; role?: string }) {
  const route = useRoute()
  const router = useRouter()

  const pendingCount = ref(0)
  const headerNotifications = ref<HeaderNotificationItem[]>([])

  const unreadNotificationCount = computed(() =>
    headerNotifications.value.filter((n) => !n.read).length,
  )

  function readStorageKey(): string {
    return `medtrust_read_notifications_${getUserInfo().id ?? 'anon'}`
  }

  function loadReadNotificationKeys(): Set<string> {
    try {
      const raw = localStorage.getItem(readStorageKey())
      if (!raw) return new Set()
      const parsed: unknown = JSON.parse(raw)
      if (!Array.isArray(parsed)) return new Set()
      return new Set(parsed.filter((k): k is string => typeof k === 'string'))
    } catch {
      return new Set()
    }
  }

  function saveReadNotificationKeys(keys: Set<string>) {
    try {
      const trimmed = Array.from(keys).slice(-200)
      localStorage.setItem(readStorageKey(), JSON.stringify(trimmed))
    } catch {
      // 忽略隐私模式或配额异常
    }
  }

  async function fetchHeaderNotifications() {
    try {
      const res = await listNotificationsApi()
      const items = Array.isArray(res?.data) ? (res.data as NotificationItem[]) : []
      const readKeys = loadReadNotificationKeys()
      const apiMapped: HeaderNotificationItem[] = items.map((item) => {
        const normType = normalizeNotifyType(item.type)
        const bizKey = deriveBizKey(normType, item.id, item.payload, item.biz_key)
        return {
          uid: `api_${bizKey}`,
          bizKey,
          type: normType,
          title: item.title || '系统通知',
          message: item.message || '',
          timeText: formatNotificationTime(item.created_at),
          read: readKeys.has(bizKey),
          targetPath: targetPathForNotifyType(normType),
        }
      })
      const apiKeys = new Set(apiMapped.map((n) => n.bizKey))
      const sseOnly = headerNotifications.value.filter(
        (n) => n.uid.startsWith('sse_') && !apiKeys.has(n.bizKey),
      )
      const seen = new Set<string>()
      const merged: HeaderNotificationItem[] = []
      for (const item of [...sseOnly, ...apiMapped]) {
        if (seen.has(item.bizKey)) continue
        seen.add(item.bizKey)
        merged.push(item)
      }
      headerNotifications.value = merged.slice(0, 20)
    } catch {
      // 静默兜底，不干扰主工作台
    }
  }

  function appendSSENotification(event: SSENotifyEvent) {
    const normType = normalizeNotifyType(event.type)
    const payload = event.payload as Record<string, unknown> | undefined
    const payloadId = payload?.id ?? payload?.request_id ?? payload?.record_id
    const bizKey = deriveBizKey(normType, payloadId, payload)
    const readKeys = loadReadNotificationKeys()
    const entry: HeaderNotificationItem = {
      uid: `sse_${bizKey}`,
      bizKey,
      type: normType,
      title: event.title || '系统实时通知',
      message: event.message || '',
      timeText: formatNotificationTime(),
      read: readKeys.has(bizKey),
      targetPath: targetPathForNotifyType(normType),
    }
    const rest = headerNotifications.value.filter((n) => n.bizKey !== bizKey)
    headerNotifications.value = [entry, ...rest].slice(0, 20)
  }

  function markAllNotificationsRead() {
    const readKeys = loadReadNotificationKeys()
    for (const item of headerNotifications.value) {
      readKeys.add(item.bizKey)
    }
    saveReadNotificationKeys(readKeys)
    headerNotifications.value = headerNotifications.value.map((item) => ({ ...item, read: true }))
  }

  function handleNotificationClick(item: HeaderNotificationItem) {
    const readKeys = loadReadNotificationKeys()
    readKeys.add(item.bizKey)
    saveReadNotificationKeys(readKeys)
    item.read = true
    if (item.targetPath && route.path !== item.targetPath) {
      router.push(item.targetPath)
    }
  }

  async function checkPendingConsent() {
    if (getUserInfo().role === 'patient') {
      try {
        const res = await listPendingAccessRequestsApi()
        if (res.code === 200) {
          pendingCount.value = Array.isArray(res.data) ? res.data.length : 0
        }
      } catch {
        // 忽略后台角标轮询失败
      }
    }
  }

  function handleNotificationsSync() {
    void checkPendingConsent()
    void fetchHeaderNotifications()
  }

  return {
    pendingCount,
    headerNotifications,
    unreadNotificationCount,
    fetchHeaderNotifications,
    appendSSENotification,
    markAllNotificationsRead,
    handleNotificationClick,
    checkPendingConsent,
    handleNotificationsSync,
  }
}
