import { describe, it, expect, beforeEach, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

const mockAuthCleared = vi.hoisted(() => {
  const listeners = new Set<() => void>()
  return {
    onAuthCleared: vi.fn((cb: () => void) => {
      listeners.add(cb)
      return () => {
        listeners.delete(cb)
      }
    }),
    trigger: () => {
      listeners.forEach((cb) => cb())
    },
  }
})

const mockAiChatApi = vi.hoisted(() => vi.fn())

vi.mock('../auth', () => ({
  onAuthCleared: mockAuthCleared.onAuthCleared,
}))

vi.mock('../../api/ai', () => ({
  aiChatApi: mockAiChatApi,
}))

import {
  AI_CHAT_RETENTION_MS,
  buildConversationTitle,
  buildStorageKey,
  getRetentionRemainingDays,
  pruneExpiredConversations,
  useAiChatStore,
  type AiConversation,
} from '../aiChat'

function createMemoryStorage(): Storage {
  const map = new Map<string, string>()
  return {
    get length() {
      return map.size
    },
    clear() {
      map.clear()
    },
    getItem(key: string) {
      return map.get(key) ?? null
    },
    key(index: number) {
      return Array.from(map.keys())[index] ?? null
    },
    removeItem(key: string) {
      map.delete(key)
    },
    setItem(key: string, value: string) {
      map.set(key, value)
    },
  }
}

describe('useAiChatStore & 7-day retention helpers', () => {
  let storage: Storage

  beforeEach(() => {
    storage = createMemoryStorage()
    vi.stubGlobal('sessionStorage', storage)
    vi.stubGlobal('localStorage', createMemoryStorage())
    mockAiChatApi.mockReset()
    setActivePinia(createPinia())
  })

  it('prunes conversations older than 7 days while keeping recent ones', () => {
    const now = 1_800_000_000_000
    const keepConv: AiConversation = {
      id: 'keep',
      title: '最近对话',
      createdAt: now - AI_CHAT_RETENTION_MS + 60_000,
      updatedAt: now - AI_CHAT_RETENTION_MS + 60_000,
      messages: [],
    }
    const expiredConv: AiConversation = {
      id: 'expired',
      title: '过期对话',
      createdAt: now - AI_CHAT_RETENTION_MS - 60_000,
      updatedAt: now - AI_CHAT_RETENTION_MS - 60_000,
      messages: [],
    }

    const pruned = pruneExpiredConversations([expiredConv, keepConv], now)
    expect(pruned.map((c) => c.id)).toEqual(['keep'])
    expect(getRetentionRemainingDays(now - 6 * 24 * 60 * 60 * 1000, now)).toBe(1)
    expect(getRetentionRemainingDays(now - 8 * 24 * 60 * 60 * 1000, now)).toBe(0)
  })

  it('builds concise conversation titles from first user prompt', () => {
    expect(buildConversationTitle('  查询患者张三的病历  ')).toBe('查询患者张三的病历')
    expect(buildConversationTitle('这是一段超过二十二个字符的非常长的患者跨院病历检索指令文本')).toBe(
      '这是一段超过二十二个字符的非常长的患者跨院病...',
    )
    expect(buildConversationTitle('   ')).toBe('新对话')
  })

  it('persists conversations across store reloads and isolates accounts', async () => {
    mockAiChatApi.mockResolvedValue({
      code: 200,
      message: 'ok',
      data: {
        reply: '### 病历检索概览\n共 2 条',
        tool_called: 'search_medical_records',
        tool_status: 'EXECUTED',
        tool_trace: [],
      },
    })

    const store = useAiChatStore()
    store.ensureUserSession(101)
    await store.sendMessage('查询患者张三的病历', 101)

    expect(store.activeConversation?.title).toBe('查询患者张三的病历')
    expect(store.activeConversation?.messages).toHaveLength(2)

    // Switch to another user account -> isolated empty state
    store.ensureUserSession(202)
    expect(store.activeConversation?.messages).toHaveLength(0)

    // Simulate page reload / returning to AI view for user 101
    setActivePinia(createPinia())
    const reloaded = useAiChatStore()
    reloaded.ensureUserSession(101)
    expect(reloaded.conversations).toHaveLength(1)
    expect(reloaded.activeConversation?.title).toBe('查询患者张三的病历')
    expect(reloaded.activeConversation?.messages[1].text).toContain('病历检索概览')

    // Expired records saved in localStorage are automatically purged on load
    const oldTime = Date.now() - AI_CHAT_RETENTION_MS - 3600_000
    const rawList: AiConversation[] = [
      {
        id: 'old_1',
        title: '八天前记录',
        createdAt: oldTime,
        updatedAt: oldTime,
        messages: [{ id: 'm1', sender: 'user', text: '旧消息', createdAt: oldTime }],
      },
    ]
    storage.setItem(buildStorageKey(303), JSON.stringify(rawList))
    reloaded.ensureUserSession(303)
    expect(reloaded.activeConversation?.messages).toHaveLength(0)
  })

  it('reuses empty draft conversation and supports switching and deleting chats', async () => {
    mockAiChatApi.mockResolvedValue({
      code: 200,
      message: 'ok',
      data: { reply: '完成', tool_status: 'EXECUTED', tool_trace: [] },
    })

    const store = useAiChatStore()
    store.ensureUserSession(7)
    const firstId = store.activeConversationId
    expect(store.createNewConversation()).toBe(firstId)

    await store.sendMessage('第一次查询', 7)
    const secondId = store.createNewConversation()
    expect(secondId).not.toBe(firstId)

    await store.sendMessage('第二次查询', 7)
    expect(store.conversations).toHaveLength(2)

    store.selectConversation(firstId)
    expect(store.activeConversation?.title).toBe('第一次查询')

    store.deleteConversation(firstId)
    expect(store.conversations).toHaveLength(1)
    expect(store.activeConversationId).toBe(secondId)

    // Clearing auth wipes both in-memory state and sessionStorage for shared hospital PCs
    mockAuthCleared.trigger()
    expect(store.conversations).toHaveLength(0)
    expect(storage.getItem(buildStorageKey(7))).toBeNull()
  })
})
