import { defineStore } from 'pinia'
import { ref, computed, onScopeDispose } from 'vue'
import axios from 'axios'
import { aiChatApi, type AiChatResponse } from '../api/ai'
import { onAuthCleared } from './auth'

export interface AiToolTraceItem {
  tool: string
  endpoint: string
  status_code: number
  auth_check: string
  gate1_guard?: string
  gate2_semantic?: string
  gate3_post_check?: string
}

export interface AiChatMessage {
  id: string
  sender: 'user' | 'ai'
  text: string
  createdAt: number
  tool?: string
  tool_status?: string
  tool_trace?: AiToolTraceItem[]
}

export interface AiConversation {
  id: string
  title: string
  createdAt: number
  updatedAt: number
  messages: AiChatMessage[]
}

export interface AiConversationGroup {
  label: string
  items: AiConversation[]
}

export const AI_CHAT_STORAGE_PREFIX = 'medtrust_ai_conversations_v1:'
export const AI_CHAT_RETENTION_DAYS = 7
export const AI_CHAT_RETENTION_MS = AI_CHAT_RETENTION_DAYS * 24 * 60 * 60 * 1000
export const MAX_CONVERSATIONS = 50
export const MAX_MESSAGES_PER_CONVERSATION = 100

function generateLocalId(prefix: string): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return `${prefix}_${crypto.randomUUID()}`
  }
  return `${prefix}_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 10)}`
}

export function buildStorageKey(userId: number | string): string {
  return `${AI_CHAT_STORAGE_PREFIX}${userId}`
}

export function buildConversationTitle(firstQuery: string): string {
  const cleaned = firstQuery.replace(/\s+/g, ' ').trim()
  if (!cleaned) return '新对话'
  return cleaned.length > 22 ? `${cleaned.slice(0, 22)}...` : cleaned
}

export function pruneExpiredConversations(
  list: AiConversation[],
  now: number = Date.now(),
): AiConversation[] {
  const cutoff = now - AI_CHAT_RETENTION_MS
  return list
    .filter((item) => item && typeof item.id === 'string' && typeof item.updatedAt === 'number' && item.updatedAt >= cutoff)
    .sort((a, b) => b.updatedAt - a.updatedAt)
    .slice(0, MAX_CONVERSATIONS)
}

export function getRetentionRemainingDays(updatedAt: number, now: number = Date.now()): number {
  const remainingMs = updatedAt + AI_CHAT_RETENTION_MS - now
  if (remainingMs <= 0) return 0
  return Math.max(1, Math.ceil(remainingMs / (24 * 60 * 60 * 1000)))
}

export function formatRelativeChatTime(timestamp: number, now: number = Date.now()): string {
  const diffMs = Math.max(0, now - timestamp)
  const diffMin = Math.floor(diffMs / 60000)
  if (diffMin < 1) return '刚刚'
  if (diffMin < 60) return `${diffMin} 分钟前`
  const date = new Date(timestamp)
  const nowDate = new Date(now)
  const sameDay =
    date.getFullYear() === nowDate.getFullYear() &&
    date.getMonth() === nowDate.getMonth() &&
    date.getDate() === nowDate.getDate()
  const hh = String(date.getHours()).padStart(2, '0')
  const mm = String(date.getMinutes()).padStart(2, '0')
  if (sameDay) return `${hh}:${mm}`
  const yesterday = new Date(nowDate.getFullYear(), nowDate.getMonth(), nowDate.getDate() - 1)
  if (
    date.getFullYear() === yesterday.getFullYear() &&
    date.getMonth() === yesterday.getMonth() &&
    date.getDate() === yesterday.getDate()
  ) {
    return `昨天 ${hh}:${mm}`
  }
  return `${date.getMonth() + 1}月${date.getDate()}日`
}

function getStartOfDay(timestamp: number): number {
  const d = new Date(timestamp)
  return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
}

function readConversationsFromStorage(userId: number | string): AiConversation[] {
  try {
    const raw = sessionStorage.getItem(buildStorageKey(userId))
    if (!raw) return []
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    const valid: AiConversation[] = []
    for (const item of parsed) {
      if (
        item &&
        typeof item === 'object' &&
        typeof (item as AiConversation).id === 'string' &&
        typeof (item as AiConversation).title === 'string' &&
        typeof (item as AiConversation).updatedAt === 'number' &&
        Array.isArray((item as AiConversation).messages)
      ) {
        const conv = item as AiConversation
        valid.push({
          id: conv.id,
          title: conv.title,
          createdAt: typeof conv.createdAt === 'number' ? conv.createdAt : conv.updatedAt,
          updatedAt: conv.updatedAt,
          messages: conv.messages.slice(-MAX_MESSAGES_PER_CONVERSATION),
        })
      }
    }
    return pruneExpiredConversations(valid)
  } catch {
    return []
  }
}

function writeConversationsToStorage(userId: number | string, list: AiConversation[]): void {
  try {
    // Do not waste storage with multiple empty drafts; persist conversations that have messages or keep latest empty.
    const toPersist = pruneExpiredConversations(list).filter(
      (c, idx) => c.messages.length > 0 || idx === 0,
    )
    sessionStorage.setItem(buildStorageKey(userId), JSON.stringify(toPersist))
  } catch {
    // Ignore storage quota or private browsing restrictions gracefully
  }
}

function makeEmptyConversation(now: number = Date.now()): AiConversation {
  return {
    id: generateLocalId('conv'),
    title: '新对话',
    createdAt: now,
    updatedAt: now,
    messages: [],
  }
}

export const useAiChatStore = defineStore('aiChat', () => {
  const activeUserId = ref<string | null>(null)
  const conversations = ref<AiConversation[]>([])
  const activeConversationId = ref<string>('')
  const loadingConversationId = ref<string | null>(null)
  const draftByConversation = ref<Record<string, string>>({})

  let activeAbort: AbortController | null = null
  let activeRequestSeq = 0

  const activeConversation = computed<AiConversation | null>(() => {
    return conversations.value.find((c) => c.id === activeConversationId.value) ?? null
  })

  const isCurrentLoading = computed<boolean>(() => {
    return Boolean(loadingConversationId.value && loadingConversationId.value === activeConversationId.value)
  })

  const isAnyLoading = computed<boolean>(() => loadingConversationId.value !== null)

  const groupedConversations = computed<AiConversationGroup[]>(() => {
    const now = Date.now()
    const todayStart = getStartOfDay(now)
    const yesterdayStart = todayStart - 24 * 60 * 60 * 1000

    const today: AiConversation[] = []
    const yesterday: AiConversation[] = []
    const recent: AiConversation[] = []

    for (const conv of conversations.value) {
      if (conv.messages.length === 0 && conv.id !== activeConversationId.value) {
        continue
      }
      if (conv.updatedAt >= todayStart) {
        today.push(conv)
      } else if (conv.updatedAt >= yesterdayStart) {
        yesterday.push(conv)
      } else {
        recent.push(conv)
      }
    }

    const groups: AiConversationGroup[] = []
    if (today.length > 0) groups.push({ label: '今天', items: today })
    if (yesterday.length > 0) groups.push({ label: '昨天', items: yesterday })
    if (recent.length > 0) groups.push({ label: '近 7 天', items: recent })
    return groups
  })

  function persistCurrent(): void {
    if (!activeUserId.value) return
    writeConversationsToStorage(activeUserId.value, conversations.value)
  }

  function stopGeneration(): void {
    if (activeAbort) {
      activeAbort.abort()
      activeAbort = null
    }
    loadingConversationId.value = null
  }

  function resetInMemoryState(): void {
    stopGeneration()
    activeUserId.value = null
    conversations.value = []
    activeConversationId.value = ''
    draftByConversation.value = {}
  }

  function pruneExpired(now: number = Date.now()): void {
    const pruned = pruneExpiredConversations(conversations.value, now)
    const changed = pruned.length !== conversations.value.length
    conversations.value = pruned
    if (conversations.value.length === 0) {
      const fresh = makeEmptyConversation(now)
      conversations.value = [fresh]
      activeConversationId.value = fresh.id
    } else if (!conversations.value.some((c) => c.id === activeConversationId.value)) {
      activeConversationId.value = conversations.value[0].id
    }
    if (changed) {
      persistCurrent()
    }
  }

  function ensureUserSession(userId: number | string | undefined): void {
    if (userId === undefined || userId === null || userId === '') {
      resetInMemoryState()
      return
    }
    const uid = String(userId)
    if (activeUserId.value === uid && conversations.value.length > 0) {
      pruneExpired()
      return
    }
    stopGeneration()
    activeUserId.value = uid
    draftByConversation.value = {}
    const loaded = readConversationsFromStorage(uid)
    if (loaded.length > 0) {
      conversations.value = loaded
      activeConversationId.value = loaded[0].id
    } else {
      const fresh = makeEmptyConversation()
      conversations.value = [fresh]
      activeConversationId.value = fresh.id
    }
    persistCurrent()
  }

  function createNewConversation(): string {
    const existingEmpty = conversations.value.find((c) => c.messages.length === 0)
    if (existingEmpty) {
      activeConversationId.value = existingEmpty.id
      return existingEmpty.id
    }
    const fresh = makeEmptyConversation()
    conversations.value = [fresh, ...conversations.value].slice(0, MAX_CONVERSATIONS)
    activeConversationId.value = fresh.id
    persistCurrent()
    return fresh.id
  }

  function selectConversation(id: string): void {
    if (conversations.value.some((c) => c.id === id)) {
      activeConversationId.value = id
    }
  }

  function deleteConversation(id: string): void {
    if (loadingConversationId.value === id) {
      stopGeneration()
    }
    const next = conversations.value.filter((c) => c.id !== id)
    const nextDrafts = { ...draftByConversation.value }
    delete nextDrafts[id]
    draftByConversation.value = nextDrafts

    if (next.length === 0) {
      const fresh = makeEmptyConversation()
      conversations.value = [fresh]
      activeConversationId.value = fresh.id
    } else {
      conversations.value = next
      if (activeConversationId.value === id) {
        activeConversationId.value = next[0].id
      }
    }
    persistCurrent()
  }

  function clearAllConversations(): void {
    stopGeneration()
    draftByConversation.value = {}
    const fresh = makeEmptyConversation()
    conversations.value = [fresh]
    activeConversationId.value = fresh.id
    persistCurrent()
  }

  function setDraft(conversationId: string, text: string): void {
    draftByConversation.value = {
      ...draftByConversation.value,
      [conversationId]: text,
    }
  }

  function getDraft(conversationId: string): string {
    return draftByConversation.value[conversationId] ?? ''
  }

  function pushMessageToConversation(convId: string, msg: AiChatMessage): void {
    const idx = conversations.value.findIndex((c) => c.id === convId)
    if (idx === -1) return
    const target = conversations.value[idx]
    const nextMessages = [...target.messages, msg]
    if (nextMessages.length > MAX_MESSAGES_PER_CONVERSATION) {
      nextMessages.splice(0, nextMessages.length - MAX_MESSAGES_PER_CONVERSATION)
    }
    const nextTitle =
      target.messages.length === 0 && msg.sender === 'user'
        ? buildConversationTitle(msg.text)
        : target.title
    const updated: AiConversation = {
      ...target,
      title: nextTitle,
      updatedAt: msg.createdAt,
      messages: nextMessages,
    }
    const rest = conversations.value.filter((c) => c.id !== convId)
    conversations.value = [updated, ...rest]
    persistCurrent()
  }

  async function sendMessage(rawQuery: string, userId: number | string | undefined): Promise<void> {
    const query = rawQuery.trim()
    if (!query || isAnyLoading.value) return
    ensureUserSession(userId)
    if (!activeUserId.value || !activeConversationId.value) return

    const originUserId = activeUserId.value
    const originConvId = activeConversationId.value
    setDraft(originConvId, '')

    pushMessageToConversation(originConvId, {
      id: generateLocalId('msg'),
      sender: 'user',
      text: query,
      createdAt: Date.now(),
    })

    const controller = new AbortController()
    const seq = ++activeRequestSeq
    activeAbort = controller
    loadingConversationId.value = originConvId

    try {
      const res = await aiChatApi(query, { signal: controller.signal })
      if (originUserId !== activeUserId.value || seq !== activeRequestSeq) {
        return
      }
      if (res?.code === 200) {
        const data: AiChatResponse = res.data || {}
        pushMessageToConversation(originConvId, {
          id: generateLocalId('msg'),
          sender: 'ai',
          text: data.reply || res.message || '已处理您的请求。',
          createdAt: Date.now(),
          tool: data.tool_called,
          tool_status: data.tool_status,
          tool_trace: data.tool_trace || [],
        })
      } else {
        pushMessageToConversation(originConvId, {
          id: generateLocalId('msg'),
          sender: 'ai',
          text: `> 抱歉，未能获得响应：${res?.message || '未知异常'}`,
          createdAt: Date.now(),
        })
      }
    } catch (err: unknown) {
      if (originUserId !== activeUserId.value || seq !== activeRequestSeq) {
        return
      }
      const apiErr = err as {
        code?: number | string
        message?: string
        detail?: string
        response?: { status?: number; data?: { detail?: string; message?: string } }
      }
      if (axios.isCancel(err) || apiErr?.code === 'ERR_CANCELED') {
        pushMessageToConversation(originConvId, {
          id: generateLocalId('msg'),
          sender: 'ai',
          text: '> 已停止本次检索请求。',
          createdAt: Date.now(),
        })
        return
      }
      let errMsg = '> 智能检索服务暂时繁忙或不可达，请稍后重试。'
      const status = apiErr?.response?.status ?? (typeof apiErr?.code === 'number' ? apiErr.code : undefined)
      const detail =
        apiErr?.response?.data?.detail ||
        apiErr?.response?.data?.message ||
        apiErr?.detail ||
        apiErr?.message
      if (status === 401) {
        errMsg = `> 会话鉴权未通过：${detail || '请重新登录后再试'}`
      } else if (status === 403) {
        errMsg = `> 当前账号无权执行该项数据查询：${detail || '已由安全网关合规拦截'}`
      } else if (detail) {
        errMsg = `> 服务提示：${detail}`
      }
      pushMessageToConversation(originConvId, {
        id: generateLocalId('msg'),
        sender: 'ai',
        text: errMsg,
        createdAt: Date.now(),
      })
    } finally {
      if (activeAbort === controller && seq === activeRequestSeq) {
        activeAbort = null
        loadingConversationId.value = null
      }
    }
  }

  const unregisterAuthCleared = onAuthCleared(() => {
    const uid = activeUserId.value
    if (uid) {
      const storageKey = buildStorageKey(uid)
      try {
        sessionStorage.removeItem(storageKey)
      } catch {
        // ignore storage errors
      }
      try {
        localStorage.removeItem(storageKey)
      } catch {
        // ignore legacy storage cleanup errors
      }
    }
    resetInMemoryState()
  })

  onScopeDispose(() => {
    stopGeneration()
    unregisterAuthCleared()
  })

  return {
    activeUserId,
    conversations,
    activeConversationId,
    activeConversation,
    loadingConversationId,
    isCurrentLoading,
    isAnyLoading,
    groupedConversations,
    ensureUserSession,
    pruneExpired,
    createNewConversation,
    selectConversation,
    deleteConversation,
    clearAllConversations,
    setDraft,
    getDraft,
    sendMessage,
    stopGeneration,
  }
})
