import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { effectScope } from 'vue'

const { createSSETicketApiMock } = vi.hoisted(() => ({
  createSSETicketApiMock: vi.fn(),
}))

vi.mock('../../api/auth', () => ({
  createSSETicketApi: createSSETicketApiMock,
}))

vi.mock('../../router', () => ({
  default: { push: vi.fn(), currentRoute: { value: { path: '/patient/records' } } },
}))

vi.mock('element-plus', () => ({
  ElNotification: vi.fn(),
}))

class MockEventSource {
  static CONNECTING = 0
  static OPEN = 1
  static CLOSED = 2
  static instances: MockEventSource[] = []

  url: string
  readyState = MockEventSource.CONNECTING
  closeCalled = 0
  listeners = new Map<string, Array<(e?: { data?: string }) => void>>()
  onerror: ((e?: Event) => void) | null = null

  constructor(url: string) {
    this.url = url
    MockEventSource.instances.push(this)
  }

  addEventListener(type: string, cb: (e?: { data?: string }) => void) {
    const arr = this.listeners.get(type) ?? []
    arr.push(cb)
    this.listeners.set(type, arr)
  }

  emit(type: string, payload?: { data?: string }) {
    if (type === 'connected') {
      this.readyState = MockEventSource.OPEN
    }
    const arr = this.listeners.get(type) ?? []
    arr.forEach((cb) => cb(payload))
  }

  close() {
    this.closeCalled += 1
    this.readyState = MockEventSource.CLOSED
  }
}

describe('useSSE singleton lifecycle across child route disposal', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    MockEventSource.instances = []
    vi.stubGlobal('EventSource', MockEventSource)
    const store = new Map<string, string>([['medtrust_token', 'jwt-token-123']])
    vi.stubGlobal('sessionStorage', {
      get length() {
        return store.size
      },
      key: (i: number) => Array.from(store.keys())[i] ?? null,
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => { store.set(k, v) },
      removeItem: (k: string) => { store.delete(k) },
      clear: () => { store.clear() },
    })
    createSSETicketApiMock.mockResolvedValue({ code: 200, data: { ticket: 'sse-ticket-abc' } })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('keeps singleton EventSource alive when child route scope disposes and only removes child listener', async () => {
    const { useSSE } = await import('../useSSE')

    const layoutScope = effectScope()
    const childScope = effectScope()

    const layoutListener = vi.fn()
    const childListener = vi.fn()

    let layoutSSE!: ReturnType<typeof useSSE>
    layoutScope.run(() => {
      layoutSSE = useSSE()
      layoutSSE.addEventListener(layoutListener)
    })

    await layoutSSE.connect('jwt-token-123')
    expect(MockEventSource.instances.length).toBe(1)
    const es = MockEventSource.instances[0]
    es.emit('connected')
    expect(layoutSSE.isConnected.value).toBe(true)

    childScope.run(() => {
      const childSSE = useSSE()
      childSSE.addEventListener(childListener)
    })

    // Disposing the child view must NOT tear down the singleton EventSource!
    childScope.stop()
    expect(es.closeCalled).toBe(0)
    expect(layoutSSE.isConnected.value).toBe(true)

    // Subsequent SSE events still notify MainLayout listener, NOT disposed child listener
    es.emit('notify', {
      data: JSON.stringify({ type: 'access_request', title: 't', message: 'm' }),
    })
    expect(layoutListener).toHaveBeenCalledTimes(1)
    expect(childListener).not.toHaveBeenCalled()

    // Explicit disconnect on logout/layout unmount closes the singleton cleanly
    layoutSSE.disconnect()
    expect(es.closeCalled).toBe(1)
    expect(layoutSSE.isConnected.value).toBe(false)
    layoutScope.stop()
  })

  it('does not clear active isConnecting lock from stale connect finally and reconnects on token switch', async () => {
    const { useSSE } = await import('../useSSE')
    const scope = effectScope()
    let sse!: ReturnType<typeof useSSE>
    scope.run(() => {
      sse = useSSE()
    })

    let resolveTicket1!: (v: { code: number; data: { ticket: string } }) => void
    let resolveTicket2!: (v: { code: number; data: { ticket: string } }) => void
    createSSETicketApiMock
      .mockImplementationOnce(() => new Promise((r) => { resolveTicket1 = r }))
      .mockImplementationOnce(() => new Promise((r) => { resolveTicket2 = r }))
      .mockResolvedValue({ code: 200, data: { ticket: 'sse-ticket-user-b' } })

    // Start connect #1, then disconnect & start connect #2 while #1 is still in flight
    const c1 = sse.connect('jwt-token-123')
    sse.disconnect()
    const c2 = sse.connect('jwt-token-123')

    // Stale connect #1 settles while connect #2 is still waiting for ticket
    resolveTicket1({ code: 200, data: { ticket: 'stale-ticket-1' } })
    await c1

    // Concurrent connect #3 with same token must still be blocked by connect #2's lock
    const c3 = sse.connect('jwt-token-123')
    expect(createSSETicketApiMock).toHaveBeenCalledTimes(2)

    resolveTicket2({ code: 200, data: { ticket: 'fresh-ticket-2' } })
    await Promise.all([c2, c3])
    expect(MockEventSource.instances).toHaveLength(1)
    expect(MockEventSource.instances[0].url).toContain('fresh-ticket-2')
    MockEventSource.instances[0].emit('connected')

    // Switching to another user's token must close old stream and reconnect with new ticket
    sessionStorage.setItem('medtrust_token', 'jwt-token-user-b')
    await sse.connect('jwt-token-user-b')
    expect(MockEventSource.instances[0].closeCalled).toBe(1)
    expect(MockEventSource.instances).toHaveLength(2)
    expect(MockEventSource.instances[1].url).toContain('sse-ticket-user-b')

    sse.disconnect()
    scope.stop()
  })

  it('applies ±20% jitter to reconnect backoff delay', async () => {
    vi.useFakeTimers()
    const randomSpy = vi.spyOn(Math, 'random').mockReturnValue(0) // 0.8x factor => 4000ms instead of 5000ms
    try {
      const { useSSE } = await import('../useSSE')
      const scope = effectScope()
      let sse!: ReturnType<typeof useSSE>
      scope.run(() => {
        sse = useSSE()
      })

      createSSETicketApiMock.mockResolvedValueOnce({ code: 500, data: null })
      createSSETicketApiMock.mockResolvedValueOnce({ code: 200, data: { ticket: 'jitter-retry-ticket' } })

      await sse.connect('jwt-token-123')
      expect(MockEventSource.instances).toHaveLength(0)

      // With -20% jitter on 5000ms base delay, retry fires at 4000ms (before 5000ms)
      await vi.advanceTimersByTimeAsync(4100)
      expect(MockEventSource.instances).toHaveLength(1)
      expect(MockEventSource.instances[0].url).toContain('jitter-retry-ticket')

      sse.disconnect()
      scope.stop()
    } finally {
      randomSpy.mockRestore()
      vi.useRealTimers()
    }
  })

  it('stops reconnecting when SSE ticket endpoint rejects with 403 ACCOUNT_DISABLED', async () => {
    vi.useFakeTimers()
    try {
      const { useSSE } = await import('../useSSE')
      const scope = effectScope()
      let sse!: ReturnType<typeof useSSE>
      scope.run(() => {
        sse = useSSE()
      })

      createSSETicketApiMock.mockRejectedValueOnce({
        code: 403,
        message: '您的账号已被监管机构停用封禁',
        data: { reason: 'ACCOUNT_DISABLED' },
      })

      await sse.connect('jwt-token-123')
      expect(createSSETicketApiMock).toHaveBeenCalledTimes(1)
      expect(MockEventSource.instances).toHaveLength(0)

      await vi.advanceTimersByTimeAsync(65000)
      expect(createSSETicketApiMock).toHaveBeenCalledTimes(1)
      expect(MockEventSource.instances).toHaveLength(0)

      sse.disconnect()
      scope.stop()
    } finally {
      vi.useRealTimers()
    }
  })
})
