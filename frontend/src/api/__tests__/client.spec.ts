import { describe, it, expect, vi, beforeEach } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import axios, { type InternalAxiosRequestConfig } from 'axios'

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

import api from '../client'
import { initApiClient, resetApiClientBootstrapForTest } from '@/bootstrap/configureApiClient'
import { useAuthStore } from '@/stores/auth'

describe('API client 401 handler', () => {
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
    resetApiClientBootstrapForTest()
    initApiClient()
  })

  it('clears Pinia auth.token and sessionStorage on 401 to avoid /login redirect loop', async () => {
    const auth = useAuthStore()
    auth.setAuth('expired-jwt-token', {
      id: 1,
      user_no: 'DOC01',
      username: 'doc_li',
      real_name: '李医生',
      role: 'doctor',
      hospital_id: 1,
      department_id: 1,
      status: 'NORMAL',
    })
    expect(auth.token).toBe('expired-jwt-token')
    expect(sessionStorage.getItem('medtrust_token')).toBe('expired-jwt-token')

    api.defaults.adapter = async () => {
      throw new axios.AxiosError('Unauthorized', 'ERR_BAD_REQUEST', undefined, undefined, {
        status: 401,
        statusText: 'Unauthorized',
        headers: {},
        config: {} as InternalAxiosRequestConfig,
        data: { code: 401, message: '登录已过期' },
      })
    }

    await expect(api.get('/medical-records')).rejects.toMatchObject({ code: 401 })

    expect(auth.token).toBe('')
    expect(auth.user).toBeNull()
    expect(sessionStorage.getItem('medtrust_token')).toBeNull()
    expect(mockRouter.replace).toHaveBeenCalledWith('/login')
  })

  it('does not attach old token, wipe active auth, or swallow error toasts on public /auth/login 401', async () => {
    const auth = useAuthStore()
    auth.setAuth('active-jwt-token', {
      id: 1,
      user_no: 'DOC01',
      username: 'doc_li',
      real_name: '李医生',
      role: 'doctor',
      hospital_id: 1,
      department_id: 1,
      status: 'NORMAL',
    })

    const capturedHeaders: Array<string | undefined> = []
    api.defaults.adapter = async (cfg) => {
      capturedHeaders.push(cfg.headers?.Authorization as string | undefined)
      throw new axios.AxiosError('Unauthorized', 'ERR_BAD_REQUEST', cfg, undefined, {
        status: 401,
        statusText: 'Unauthorized',
        headers: {},
        config: cfg,
        data: { code: 401, message: '用户名或密码错误' },
      })
    }

    await expect(api.post('/auth/login', { username: 'doc_b', password: 'wrong' })).rejects.toMatchObject({ code: 401 })
    await expect(api.post('/auth/login', { username: 'doc_b', password: 'wrong2' })).rejects.toMatchObject({ code: 401 })

    expect(capturedHeaders).toEqual([undefined, undefined])
    expect(auth.token).toBe('active-jwt-token')
    expect(sessionStorage.getItem('medtrust_token')).toBe('active-jwt-token')
    const { ElMessage } = await import('element-plus')
    expect(ElMessage.error).toHaveBeenCalledTimes(2)
  })

  it('clears auth, redirects to /login, and shows toast on 403 ACCOUNT_DISABLED', async () => {
    const auth = useAuthStore()
    auth.setAuth('disabled-jwt-token', {
      id: 2,
      user_no: 'DOC02',
      username: 'doc_disabled',
      real_name: '被封禁医生',
      role: 'doctor',
      hospital_id: 1,
      department_id: 1,
      status: 'NORMAL',
    })

    api.defaults.adapter = async (cfg) => {
      throw new axios.AxiosError('Forbidden', 'ERR_BAD_REQUEST', cfg, undefined, {
        status: 403,
        statusText: 'Forbidden',
        headers: {},
        config: cfg,
        data: {
          code: 403,
          message: '您的账号已被监管机构停用封禁，禁止继续执行系统操作',
          data: { reason: 'ACCOUNT_DISABLED' },
        },
      })
    }

    await expect(api.get('/auth/profile')).rejects.toMatchObject({
      code: 403,
      data: { reason: 'ACCOUNT_DISABLED' },
    })

    expect(auth.token).toBe('')
    expect(auth.user).toBeNull()
    expect(sessionStorage.getItem('medtrust_token')).toBeNull()
    expect(mockRouter.replace).toHaveBeenCalledWith('/login')
    const { ElMessage } = await import('element-plus')
    expect(ElMessage.error).toHaveBeenCalledTimes(1)
  })

  it('does not clear auth or redirect on regular business 403', async () => {
    const auth = useAuthStore()
    auth.setAuth('active-doc-token', {
      id: 3,
      user_no: 'DOC03',
      username: 'doc_active',
      real_name: '正常医生',
      role: 'doctor',
      hospital_id: 1,
      department_id: 1,
      status: 'NORMAL',
    })

    api.defaults.adapter = async (cfg) => {
      throw new axios.AxiosError('Forbidden', 'ERR_BAD_REQUEST', cfg, undefined, {
        status: 403,
        statusText: 'Forbidden',
        headers: {},
        config: cfg,
        data: {
          code: 403,
          message: '无权调阅该跨院病历',
          data: { action: 'NEED_BREAK_GLASS' },
        },
      })
    }

    await expect(api.get('/medical-records/99')).rejects.toMatchObject({ code: 403 })

    expect(auth.token).toBe('active-doc-token')
    expect(auth.user?.id).toBe(3)
    expect(sessionStorage.getItem('medtrust_token')).toBe('active-doc-token')
    expect(mockRouter.replace).not.toHaveBeenCalled()
  })

  it('rejects 409 require_handover_confirm with unwrapped payload and suppresses global toast', async () => {
    const auth = useAuthStore()
    auth.setAuth('admin-token', {
      id: 10,
      user_no: 'ADM01',
      username: 'admin',
      real_name: '管理员',
      role: 'admin',
      hospital_id: 0,
      department_id: 0,
      status: 'NORMAL',
    })

    api.defaults.adapter = async (cfg) => {
      throw new axios.AxiosError('Conflict', 'ERR_BAD_REQUEST', cfg, undefined, {
        status: 409,
        statusText: 'Conflict',
        headers: {},
        config: cfg,
        data: {
          code: 409,
          message: '存在未完结工作量',
          data: {
            require_handover_confirm: true,
            summary: { pending_encounters: 2 },
          },
        },
      })
    }

    await expect(api.post('/system/users/5/resign', { reason: '离职' })).rejects.toMatchObject({
      code: 409,
      data: {
        require_handover_confirm: true,
        summary: { pending_encounters: 2 },
      },
    })

    const { ElMessage } = await import('element-plus')
    expect(ElMessage.error).not.toHaveBeenCalled()
  })
})
