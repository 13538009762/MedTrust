import { describe, it, expect, vi, beforeEach } from 'vitest'
import { effectScope } from 'vue'

const {
  elNotificationMock,
  routerPushMock,
  clientPostMock,
  clientGetMock,
} = vi.hoisted(() => ({
  elNotificationMock: vi.fn(),
  routerPushMock: vi.fn(),
  clientPostMock: vi.fn(),
  clientGetMock: vi.fn(),
}))

vi.mock('element-plus', () => ({
  ElNotification: elNotificationMock,
  ElMessage: {
    success: vi.fn(),
    warning: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
  },
}))

vi.mock('@/router', () => ({
  default: {
    currentRoute: { value: { path: '/patient/records' } },
    push: routerPushMock,
  },
}))

vi.mock('@/api/client', () => ({
  default: {
    post: clientPostMock,
    get: clientGetMock,
    put: vi.fn(),
    delete: vi.fn(),
  },
}))

vi.mock('@/api/auth', () => ({
  createSSETicketApi: vi.fn().mockResolvedValue({ code: 200, data: { ticket: 't-123' } }),
}))

import { approveAccessRequestApi } from '@/api/access'
import { listUsersApi } from '@/api/system'
import { useSSE } from '@/composables/useSSE'

describe('P2-Batch 3 final governance regression tests', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('PAT-10: approveAccessRequestApi omits body when days unset and forwards custom days', async () => {
    clientPostMock.mockResolvedValue({ code: 200 })

    await approveAccessRequestApi(42)
    expect(clientPostMock).toHaveBeenCalledWith('/access/requests/42/approve', undefined)

    await approveAccessRequestApi(42, 14)
    expect(clientPostMock).toHaveBeenCalledWith('/access/requests/42/approve', { days: 14 })
  })

  it('ADM-06: listUsersApi forwards server-side pagination and filter params', async () => {
    clientGetMock.mockResolvedValue({ code: 200, data: { list: [], total: 0, page: 1, page_size: 20 } })

    await listUsersApi()
    expect(clientGetMock).toHaveBeenCalledWith('/system/users', undefined)

    await listUsersApi({ page: 2, page_size: 20, role: 'technician', status: 'NORMAL', keyword: 'lab' })
    expect(clientGetMock).toHaveBeenCalledWith('/system/users', {
      params: { page: 2, page_size: 20, role: 'technician', status: 'NORMAL', keyword: 'lab' },
    })
  })

  it('G-08: useSSE routes key_unlock and key_unlock_alert to /patient/auth with expected severity', async () => {
    class MockEventSource {
      static instances: MockEventSource[] = []
      onopen: (() => void) | null = null
      onerror: (() => void) | null = null
      listeners: Record<string, (e: { data: string }) => void> = {}
      url: string
      constructor(url: string) {
        this.url = url
        MockEventSource.instances.push(this)
      }
      addEventListener(name: string, fn: (e: { data: string }) => void) {
        this.listeners[name] = fn
      }
      close() {}
    }

    vi.stubGlobal('EventSource', MockEventSource)
    vi.stubGlobal('sessionStorage', {
      getItem: (k: string) => (k === 'medtrust_token' ? 'jwt-token' : null),
      setItem: vi.fn(),
      removeItem: vi.fn(),
      clear: vi.fn(),
    })

    const scope = effectScope()
    const sse = scope.run(() => useSSE())!
    try {
      await sse.connect('jwt-token')
      const es = MockEventSource.instances[MockEventSource.instances.length - 1]
      expect(es).toBeDefined()

      es.listeners['notify']({
        data: JSON.stringify({
          type: 'key_unlock',
          title: '密钥解锁通知',
          message: '医生使用密钥解锁了您的病历',
        }),
      })
      expect(elNotificationMock).toHaveBeenLastCalledWith(
        expect.objectContaining({
          type: 'warning',
          duration: 9000,
        })
      )
      const firstCallArg = elNotificationMock.mock.calls[0][0]
      firstCallArg.onClick()
      expect(routerPushMock).toHaveBeenLastCalledWith('/patient/auth')

      es.listeners['notify']({
        data: JSON.stringify({
          type: 'key_unlock_alert',
          title: '密钥异常告警',
          message: '连续多次输入错误密钥',
        }),
      })
      expect(elNotificationMock).toHaveBeenLastCalledWith(
        expect.objectContaining({
          type: 'error',
          duration: 0,
        })
      )
    } finally {
      sse.disconnect()
      scope.stop()
      vi.unstubAllGlobals()
    }
  })
})
