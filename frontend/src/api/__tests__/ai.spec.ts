import { describe, it, expect, vi, beforeEach } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import axios from 'axios'

const mockRouter = vi.hoisted(() => ({
  currentRoute: { value: { name: 'doctor-records' } },
  replace: vi.fn(),
  push: vi.fn(),
}))

vi.mock('@/router', () => ({ default: mockRouter }))
vi.mock('../router', () => ({ default: mockRouter }))
vi.mock('element-plus', () => ({
  ElMessage: { error: vi.fn(), success: vi.fn(), warning: vi.fn(), info: vi.fn() },
}))

import { aiChatApi, aiClient, resolveAiChatUrl } from '../ai'
import { useAuthStore } from '@/stores/auth'

describe('AI client isolation and URL normalization', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    const mem: Record<string, string> = {}
    vi.stubGlobal('sessionStorage', {
      getItem: (k: string) => mem[k] ?? null,
      setItem: (k: string, v: string) => {
        mem[k] = v
      },
      removeItem: (k: string) => {
        delete mem[k]
      },
      clear: () => {
        for (const k of Object.keys(mem)) delete mem[k]
      },
    })
    setActivePinia(createPinia())
  })

  it('normalizes VITE_AI_BASE_URL variants to /api/v1/ai/chat', () => {
    expect(resolveAiChatUrl('')).toBe('/api/v1/ai/chat')
    expect(resolveAiChatUrl('', '/api/v1/')).toBe('/api/v1/ai/chat')
    expect(resolveAiChatUrl('http://127.0.0.1:8000')).toBe('http://127.0.0.1:8000/api/v1/ai/chat')
    expect(resolveAiChatUrl('http://127.0.0.1:8000/')).toBe('http://127.0.0.1:8000/api/v1/ai/chat')
    expect(resolveAiChatUrl('http://127.0.0.1:8000/api/v1')).toBe('http://127.0.0.1:8000/api/v1/ai/chat')
    expect(resolveAiChatUrl('http://127.0.0.1:8000/api/v1/ai')).toBe('http://127.0.0.1:8000/api/v1/ai/chat')
    expect(resolveAiChatUrl('http://127.0.0.1:8000/api/v1/ai/chat')).toBe('http://127.0.0.1:8000/api/v1/ai/chat')
  })

  it('does not call clearAuth or logout when aiClient receives HTTP 401', async () => {
    const auth = useAuthStore()
    auth.setAuth('main-site-active-jwt', {
      id: 1,
      user_no: 'DOC01',
      username: 'doc_li',
      real_name: '李医生',
      role: 'doctor',
      hospital_id: 1,
      department_id: 1,
      status: 'NORMAL',
    })
    const clearAuthSpy = vi.spyOn(auth, 'clearAuth')

    aiClient.defaults.adapter = async (cfg) => {
      throw new axios.AxiosError('Unauthorized', 'ERR_BAD_REQUEST', cfg, undefined, {
        status: 401,
        statusText: 'Unauthorized',
        headers: {},
        config: cfg,
        data: { code: 401, message: 'AI 服务令牌校验失败' },
      })
    }

    await expect(aiChatApi('查询张三最近的检查记录')).rejects.toMatchObject({
      response: { status: 401 },
    })

    expect(clearAuthSpy).not.toHaveBeenCalled()
    expect(auth.token).toBe('main-site-active-jwt')
    expect(auth.user?.id).toBe(1)
    expect(sessionStorage.getItem('medtrust_token')).toBe('main-site-active-jwt')
  })
})
