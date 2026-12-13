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
  listeners = new Map<string, Array<(e?: any) => void>>()
  onerror: ((e?: any) => void) | null = null

  constructor(url: string) {
    this.url = url
    MockEventSource.instances.push(this)
  }

  addEventListener(type: string, cb: (e?: any) => void) {
    const arr = this.listeners.get(type) ?? []
    arr.push(cb)
    this.listeners.set(type, arr)
  }

  emit(type: string, payload?: any) {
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
})
