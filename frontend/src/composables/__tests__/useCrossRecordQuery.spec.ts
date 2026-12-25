import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { reactive, computed, nextTick } from 'vue'
import type { RouteLocationNormalizedLoaded } from 'vue-router'
import type { CrossQueryScope } from '../useCrossQueryScope'

const { listRecordsApiMock, elNotificationMock, elMessageErrorMock, hooks, authClearedCallbacks } = vi.hoisted(() => ({
  listRecordsApiMock: vi.fn(),
  elNotificationMock: vi.fn(),
  elMessageErrorMock: vi.fn(),
  hooks: {
    mounted: [] as Array<() => void>,
    unmounted: [] as Array<() => void>,
  },
  authClearedCallbacks: [] as Array<() => void>,
}))

vi.mock('vue', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue')>()
  return {
    ...actual,
    onMounted: (fn: () => void) => {
      hooks.mounted.push(fn)
    },
    onBeforeUnmount: (fn: () => void) => {
      hooks.unmounted.push(fn)
    },
  }
})

vi.mock('element-plus', () => ({
  ElNotification: elNotificationMock,
  ElMessage: {
    error: elMessageErrorMock,
    warning: vi.fn(),
    success: vi.fn(),
    info: vi.fn(),
  },
}))

vi.mock('../../api', () => ({
  listRecordsApi: listRecordsApiMock,
}))

vi.mock('../../stores/auth', () => ({
  useAuthStore: () => ({
    user: { id: 10, hospital_id: 1 },
  }),
  onAuthCleared: (cb: () => void) => {
    authClearedCallbacks.push(cb)
    return () => {
      const idx = authClearedCallbacks.indexOf(cb)
      if (idx !== -1) authClearedCallbacks.splice(idx, 1)
    }
  },
}))

import { useCrossRecordQuery } from '../useCrossRecordQuery'

const sampleRecords = [
  { id: 1, hospital_id: 1, doctor_id: 10, has_access: true, access_type: 'LOCAL' },
  { id: 2, hospital_id: 2, doctor_id: 20, has_access: true, access_type: 'AUTHORIZED' },
  { id: 3, hospital_id: 2, doctor_id: 21, has_access: false, access_type: 'UNAUTHORIZED' },
]

function createMockRoute(scope: CrossQueryScope) {
  return reactive({
    path: `/doctor/query/${scope}`,
    params: { scope },
    query: {},
  }) as unknown as RouteLocationNormalizedLoaded
}

async function flushMicrotasks() {
  await Promise.resolve()
  await Promise.resolve()
  await nextTick()
}

describe('useCrossRecordQuery transition & lifecycle optimization', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.useFakeTimers()
    hooks.mounted.length = 0
    hooks.unmounted.length = 0
    listRecordsApiMock.mockResolvedValue({ code: 200, data: sampleRecords })
  })

  afterEach(() => {
    authClearedCallbacks.forEach((cb) => cb())
    vi.advanceTimersByTime(10_000)
    vi.useRealTimers()
  })

  it('starts request on mount in parallel with enter transition and holds table update until transition settles', async () => {
    const route = createMockRoute('all')
    const currentScope = computed(() => route.params.scope as CrossQueryScope)
    let releaseTransition!: () => void
    const settlePromise = new Promise<void>((resolve) => {
      releaseTransition = resolve
    })

    const q = useCrossRecordQuery(route, currentScope, {
      waitForEnterTransition: () => settlePromise,
    })

    // Setup should not eagerly fire network calls or activate v-loading before mount
    expect(listRecordsApiMock).not.toHaveBeenCalled()
    expect(q.loading.value).toBe(false)

    // Mounting triggers the single unfiltered 'all' request immediately while transition runs
    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()

    expect(listRecordsApiMock).toHaveBeenCalledTimes(1)
    expect(q.results.value).toHaveLength(0)

    // Once the 250ms enter transition completes, buffered data commits cleanly in one batch
    releaseTransition()
    await flushMicrotasks()

    expect(q.results.value).toHaveLength(3)
    expect(q.statsCount.value).toEqual({
      all: 3,
      local: 1,
      authorized: 1,
      pending: 1,
    })
    expect(q.loading.value).toBe(false)
  })

  it('prevents the dying instance from refetching when route changes during leave transition', async () => {
    const route = createMockRoute('authorized')
    const currentScope = computed(() => route.params.scope as CrossQueryScope)

    const q = useCrossRecordQuery(route, currentScope)
    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()

    const callsAfterMount = listRecordsApiMock.mock.calls.length

    // Simulate clicking another query tab in <transition mode="out-in">: route updates while old instance leaves
    route.path = '/doctor/query/pending'
    route.params.scope = 'pending'
    await flushMicrotasks()

    expect(listRecordsApiMock).toHaveBeenCalledTimes(callsAfterMount)
    expect(q.loading.value).toBe(false)

    hooks.unmounted.forEach((fn) => fn())
  })

  it('reuses recent stats cache across tab switches and clears it on refreshData', async () => {
    const routeAll = createMockRoute('all')
    const q1 = useCrossRecordQuery(routeAll, computed(() => routeAll.params.scope as CrossQueryScope))
    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()
    hooks.unmounted.forEach((fn) => fn())

    vi.clearAllMocks()
    hooks.mounted.length = 0
    hooks.unmounted.length = 0
    listRecordsApiMock.mockResolvedValue({ code: 200, data: sampleRecords })

    // Switching to 'local' within TTL seeds counts synchronously and fires only 1 scoped query
    const routeLocal = createMockRoute('local')
    const q2 = useCrossRecordQuery(routeLocal, computed(() => routeLocal.params.scope as CrossQueryScope))
    expect(q2.statsCount.value).toEqual({ all: 3, local: 1, authorized: 1, pending: 1 })

    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()
    expect(listRecordsApiMock).toHaveBeenCalledTimes(1)
    expect(q2.results.value).toHaveLength(1)

    // refreshData invalidates cache and refreshes both stats and records
    q2.refreshData()
    await flushMicrotasks()
    expect(listRecordsApiMock).toHaveBeenCalledTimes(3)
    void q1
  })

  it('deduplicates refreshData on unfiltered all scope to a single listRecordsApi call', async () => {
    listRecordsApiMock.mockResolvedValue({ code: 200, data: sampleRecords })
    const routeAll = createMockRoute('all')
    const q = useCrossRecordQuery(routeAll, computed(() => routeAll.params.scope as CrossQueryScope))
    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()

    vi.clearAllMocks()
    listRecordsApiMock.mockResolvedValue({ code: 200, data: sampleRecords })
    q.refreshData()
    await flushMicrotasks()
    expect(listRecordsApiMock).toHaveBeenCalledTimes(1)
  })

  it('supports in-place scope switching when reuseAcrossScopes is enabled without stray refetches on other routes', async () => {
    const route = createMockRoute('authorized')
    const currentScope = computed(() => route.params.scope as CrossQueryScope)

    const q = useCrossRecordQuery(route, currentScope, { reuseAcrossScopes: true })
    expect(q.hasLoadedOnce.value).toBe(false)

    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()
    expect(q.hasLoadedOnce.value).toBe(true)
    expect(q.results.value).toHaveLength(1)
    const callsAfterMount = listRecordsApiMock.mock.calls.length

    // Switching to /doctor/query/local while mounted in-place triggers a scoped refetch
    route.path = '/doctor/query/local'
    route.params.scope = 'local'
    await flushMicrotasks()
    expect(listRecordsApiMock.mock.calls.length).toBeGreaterThan(callsAfterMount)
    expect(q.results.value).toHaveLength(1)
    const callsAfterLocal = listRecordsApiMock.mock.calls.length

    // Leaving /doctor/query/* must NOT trigger a stray refetch during leave transition
    route.path = '/doctor/records'
    route.params.scope = ''
    await flushMicrotasks()
    expect(listRecordsApiMock).toHaveBeenCalledTimes(callsAfterLocal)

    hooks.unmounted.forEach((fn) => fn())
  })

  it('passes only_cross_accessed: true when querying authorized scope', async () => {
    const route = createMockRoute('authorized')
    const currentScope = computed(() => route.params.scope as CrossQueryScope)

    useCrossRecordQuery(route, currentScope)
    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()

    const scopedCall = listRecordsApiMock.mock.calls.find(
      (call) => call[0] && call[0].exclude_hospital_id === 1
    )
    expect(scopedCall).toBeTruthy()
    expect(scopedCall?.[0]).toMatchObject({
      exclude_hospital_id: 1,
      only_cross_accessed: true,
    })

    hooks.unmounted.forEach((fn) => fn())
  })

  it('suppresses error toast from stale failed requests after a newer query starts', async () => {
    let rejectFirst!: (err: Error) => void
    listRecordsApiMock
      .mockImplementationOnce(() => new Promise((_, reject) => { rejectFirst = reject }))
      .mockResolvedValue({ code: 200, data: sampleRecords })

    const route = createMockRoute('all')
    const currentScope = computed(() => route.params.scope as CrossQueryScope)
    const q = useCrossRecordQuery(route, currentScope)

    const p1 = q.searchCrossRecords()
    const p2 = q.searchCrossRecords()
    await p2

    rejectFirst(new Error('stale network timeout'))
    await p1

    expect(elMessageErrorMock).not.toHaveBeenCalled()
    hooks.unmounted.forEach((fn) => fn())
  })

  it('merges route scope and query watches into a single search request and keys exam cache by symptoms', async () => {
    const route = createMockRoute('all')
    const currentScope = computed(() => route.params.scope as CrossQueryScope)
    const q = useCrossRecordQuery(route, currentScope, { reuseAcrossScopes: true })

    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()
    vi.clearAllMocks()
    listRecordsApiMock.mockResolvedValue({ code: 200, data: sampleRecords })

    // Simultaneous scope + query transition must trigger only one scoped search (not duplicated)
    route.path = '/doctor/query/authorized'
    route.params.scope = 'authorized'
    route.query = { keyword: '胸痛' }
    await flushMicrotasks()

    const scopedCalls = listRecordsApiMock.mock.calls.filter(
      (call) => call[0] && call[0].only_cross_accessed === true
    )
    expect(scopedCalls).toHaveLength(1)

    // Exam cache key must incorporate symptoms when exam_result and diagnosis are empty
    const parsedA = q.getParsedExam({ id: 99, symptoms: '胸痛伴大汗' } as Parameters<typeof q.getParsedExam>[0])
    const parsedB = q.getParsedExam({ id: 99, symptoms: '头晕伴恶心' } as Parameters<typeof q.getParsedExam>[0])
    expect(parsedA.pureSummary).toBe('胸痛伴大汗')
    expect(parsedB.pureSummary).toBe('头晕伴恶心')

    hooks.unmounted.forEach((fn) => fn())
  })

  it('paints target scope synchronously from recent all-records cache without flashing loading mask', async () => {
    const route = createMockRoute('authorized')
    const currentScope = computed(() => route.params.scope as CrossQueryScope)
    const q = useCrossRecordQuery(route, currentScope, { reuseAcrossScopes: true })

    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()

    // Now delay the next backend response so we can inspect synchronous instant-paint state
    let resolveNext!: (val: { code: number; data: typeof sampleRecords }) => void
    listRecordsApiMock.mockImplementationOnce(
      () => new Promise((resolve) => { resolveNext = resolve })
    )

    route.path = '/doctor/query/local'
    route.params.scope = 'local'
    await nextTick()

    // Cached local rows paint immediately without activating v-loading mask
    expect(q.results.value.map((r) => r.id)).toEqual([1])
    expect(q.loading.value).toBe(false)

    // Even if background revalidation exceeds 180ms, cached switch remains mask-free
    vi.advanceTimersByTime(300)
    expect(q.loading.value).toBe(false)

    resolveNext({ code: 200, data: sampleRecords })
    await flushMicrotasks()
    expect(q.results.value.map((r) => r.id)).toEqual([1])
    expect(q.loading.value).toBe(false)

    hooks.unmounted.forEach((fn) => fn())
  })

  it('delays loading mask by 180ms so fast cold queries never flash spinner while slow queries still show loading', async () => {
    let resolveSlow!: (val: { code: number; data: typeof sampleRecords }) => void
    listRecordsApiMock.mockImplementationOnce(
      () => new Promise((resolve) => { resolveSlow = resolve })
    )

    const route = createMockRoute('all')
    const currentScope = computed(() => route.params.scope as CrossQueryScope)
    const q = useCrossRecordQuery(route, currentScope)
    // 使用带关键词的冷查询，确保不命中全量无筛选快照缓存
    q.searchKeyword.value = '胸痛'

    const reqPromise = q.searchCrossRecords()
    expect(q.loading.value).toBe(false)

    // Under 180ms threshold: no loading mask flash
    vi.advanceTimersByTime(150)
    expect(q.loading.value).toBe(false)

    // Past 180ms threshold: loading indicator appears smoothly
    vi.advanceTimersByTime(50)
    expect(q.loading.value).toBe(true)

    resolveSlow({ code: 200, data: sampleRecords })
    await reqPromise
    expect(q.loading.value).toBe(false)
    expect(q.results.value).toHaveLength(3)

    hooks.unmounted.forEach((fn) => fn())
  })

  it('keeps stale-while-revalidate instant paint after 8s TTL expires so scope switching never flashes loading mask', async () => {
    const route = createMockRoute('authorized')
    const currentScope = computed(() => route.params.scope as CrossQueryScope)
    const q = useCrossRecordQuery(route, currentScope, { reuseAcrossScopes: true })

    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()
    expect(q.results.value.map((r) => r.id)).toEqual([2])

    // Wait 12 seconds (past old 8s hard expiry) as user reads records, then switch to 'local' with slow backend (>180ms)
    vi.advanceTimersByTime(12_000)

    let resolveSlow!: (val: { code: number; data: typeof sampleRecords }) => void
    listRecordsApiMock.mockImplementationOnce(
      () => new Promise((resolve) => { resolveSlow = resolve })
    )

    route.path = '/doctor/query/local'
    route.params.scope = 'local'
    await nextTick()

    // Must paint cached local row synchronously (not stale authorized row) with zero loading mask
    expect(q.results.value.map((r) => r.id)).toEqual([1])
    expect(q.loading.value).toBe(false)

    // Even when backend takes 300ms (>180ms), background revalidation must NOT flash loading mask
    vi.advanceTimersByTime(300)
    expect(q.loading.value).toBe(false)

    resolveSlow({ code: 200, data: sampleRecords })
    await flushMicrotasks()
    expect(q.results.value.map((r) => r.id)).toEqual([1])
    expect(q.loading.value).toBe(false)

    hooks.unmounted.forEach((fn) => fn())
  })

  it('keeps stale-while-revalidate instant paint after >5min idle when switching to local scope', async () => {
    const route = createMockRoute('authorized')
    const currentScope = computed(() => route.params.scope as CrossQueryScope)
    const q = useCrossRecordQuery(route, currentScope, { reuseAcrossScopes: true })

    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()
    expect(q.results.value.map((r) => r.id)).toEqual([2])

    // Simulate 15 minutes idle (> old 5min SWR display TTL), then click local scope with slow backend (>180ms)
    vi.advanceTimersByTime(15 * 60_000)

    let resolveSlow!: (val: { code: number; data: typeof sampleRecords }) => void
    listRecordsApiMock.mockImplementationOnce(
      () => new Promise((resolve) => { resolveSlow = resolve })
    )

    route.path = '/doctor/query/local'
    route.params.scope = 'local'
    await nextTick()

    expect(q.results.value.map((r) => r.id)).toEqual([1])
    expect(q.loading.value).toBe(false)

    vi.advanceTimersByTime(300)
    expect(q.loading.value).toBe(false)

    resolveSlow({ code: 200, data: sampleRecords })
    await flushMicrotasks()
    expect(q.results.value.map((r) => r.id)).toEqual([1])
    expect(q.loading.value).toBe(false)

    hooks.unmounted.forEach((fn) => fn())
  })

  it('does not starve full snapshot refresh when repeatedly switching between partial scopes within 5s', async () => {
    const route = createMockRoute('authorized')
    const currentScope = computed(() => route.params.scope as CrossQueryScope)
    const q = useCrossRecordQuery(route, currentScope, { reuseAcrossScopes: true })

    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()
    vi.clearAllMocks()
    listRecordsApiMock.mockResolvedValue({ code: 200, data: sampleRecords })

    // Switch between partial scopes every 3s for 9s total (never pauses >5s, never clicks 'all')
    vi.advanceTimersByTime(3_000)
    route.path = '/doctor/query/local'
    route.params.scope = 'local'
    await flushMicrotasks()

    vi.advanceTimersByTime(3_000)
    route.path = '/doctor/query/pending'
    route.params.scope = 'pending'
    await flushMicrotasks()

    vi.advanceTimersByTime(3_000)
    route.path = '/doctor/query/authorized'
    route.params.scope = 'authorized'
    await flushMicrotasks()

    // Full snapshot refresh (unfiltered listRecordsApi() with no args) must have fired once stats TTL elapsed
    const fullStatsCalls = listRecordsApiMock.mock.calls.filter((call) => call.length === 0 || call[0] === undefined)
    expect(fullStatsCalls.length).toBeGreaterThanOrEqual(1)
    expect(q.loading.value).toBe(false)

    hooks.unmounted.forEach((fn) => fn())
  })

  it('avoids firing duplicate full-table listRecordsApi calls when switching to unfiltered all scope after stats TTL', async () => {
    const route = createMockRoute('local')
    const currentScope = computed(() => route.params.scope as CrossQueryScope)
    const q = useCrossRecordQuery(route, currentScope, { reuseAcrossScopes: true })

    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()
    vi.advanceTimersByTime(6_000)
    vi.clearAllMocks()
    listRecordsApiMock.mockResolvedValue({ code: 200, data: sampleRecords })

    route.path = '/doctor/query/all'
    route.params.scope = 'all'
    await flushMicrotasks()

    // Switching to unfiltered 'all' already fetches the complete record set; must not fire a second duplicate call
    expect(listRecordsApiMock).toHaveBeenCalledTimes(1)
    expect(q.results.value).toHaveLength(3)

    hooks.unmounted.forEach((fn) => fn())
  })

  it('synchronously hydrates results and hasLoadedOnce on remount from warm cache to eliminate empty white table flash', async () => {
    const routeFirst = createMockRoute('local')
    const q1 = useCrossRecordQuery(routeFirst, computed(() => routeFirst.params.scope as CrossQueryScope), { reuseAcrossScopes: true })
    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()
    hooks.unmounted.forEach((fn) => fn())

    vi.clearAllMocks()
    hooks.mounted.length = 0
    hooks.unmounted.length = 0

    let resolveSlow!: (val: { code: number; data: typeof sampleRecords }) => void
    listRecordsApiMock.mockImplementationOnce(
      () => new Promise((resolve) => { resolveSlow = resolve })
    )

    // Re-enter CrossQueryView on 'pending' (e.g., returning from /doctor/records)
    const routeSecond = createMockRoute('pending')
    const q2 = useCrossRecordQuery(routeSecond, computed(() => routeSecond.params.scope as CrossQueryScope), { reuseAcrossScopes: true })

    // Frame 0 (even before onMounted): cached pending row is already hydrated, zero empty table flash
    expect(q2.results.value.map((r) => r.id)).toEqual([3])
    expect(q2.hasLoadedOnce.value).toBe(true)
    expect(q2.loading.value).toBe(false)

    hooks.mounted.forEach((fn) => fn())
    vi.advanceTimersByTime(300)
    expect(q2.loading.value).toBe(false)

    resolveSlow({ code: 200, data: sampleRecords })
    await flushMicrotasks()
    expect(q2.results.value.map((r) => r.id)).toEqual([3])

    hooks.unmounted.forEach((fn) => fn())
    void q1
  })

  it('clears cross-query caches when auth session clears so account switch never leaks stale records', async () => {
    const route1 = createMockRoute('all')
    const q1 = useCrossRecordQuery(route1, computed(() => route1.params.scope as CrossQueryScope), { reuseAcrossScopes: true })
    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()
    hooks.unmounted.forEach((fn) => fn())

    // Simulate logout / account switch
    expect(authClearedCallbacks.length).toBeGreaterThan(0)
    authClearedCallbacks.forEach((cb) => cb())

    hooks.mounted.length = 0
    hooks.unmounted.length = 0
    const route2 = createMockRoute('local')
    const q2 = useCrossRecordQuery(route2, computed(() => route2.params.scope as CrossQueryScope), { reuseAcrossScopes: true })
    expect(q2.results.value).toEqual([])
    expect(q2.hasLoadedOnce.value).toBe(false)
    expect(q2.statsCount.value).toEqual({ authorized: 0, local: 0, pending: 0, all: 0 })

    void q1
  })

  it('DOC-06: queries by exact patient_id when navigated from encounter without stuffing masked id_card into keyword', async () => {
    const route = createMockRoute('all')
    route.query = {
      patient_id: '42',
      patient_name: '张伟',
      scope: 'all',
      from: 'encounter_create',
    }
    const currentScope = computed(() => route.params.scope as CrossQueryScope)
    const q = useCrossRecordQuery(route, currentScope, { reuseAcrossScopes: true })

    expect(q.routePatientId.value).toBe(42)
    expect(q.searchKeyword.value).toBe('')

    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()

    const firstCallParams = listRecordsApiMock.mock.calls[0]?.[0]
    expect(firstCallParams).toMatchObject({
      patient_id: 42,
      keyword: '',
    })

    // Clearing target patient drops patient_id filter and refetches
    vi.clearAllMocks()
    listRecordsApiMock.mockResolvedValue({ code: 200, data: sampleRecords })
    q.clearRoutePatient()
    await flushMicrotasks()

    expect(q.routePatientId.value).toBeUndefined()
    const afterClearParams = listRecordsApiMock.mock.calls[0]?.[0]
    expect(afterClearParams?.patient_id).toBeUndefined()

    hooks.unmounted.forEach((fn) => fn())
  })

  it('keeps appliedKeyword in sync with fetched results and debounces typing without leaking stale records', async () => {
    const route = createMockRoute('all')
    const currentScope = computed(() => route.params.scope as CrossQueryScope)
    const q = useCrossRecordQuery(route, currentScope, { reuseAcrossScopes: true })

    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()
    vi.clearAllMocks()

    const zhangSanRows = [
      { id: 101, record_no: 'REC_ZS_1', patient_name: '张三', hospital_id: 1, doctor_id: 1, has_access: true, data_type: 'REPORT' },
    ]
    listRecordsApiMock.mockResolvedValue({ code: 200, data: zhangSanRows })

    // Typing "张三" must NOT immediately flip appliedKeyword while stale unfiltered results are still rendered
    q.searchKeyword.value = '张三'
    await nextTick()
    expect(q.appliedKeyword.value).toBe('')
    expect(listRecordsApiMock).not.toHaveBeenCalled()

    // After 300ms debounce, auto-search fires and updates appliedKeyword atomically with results
    vi.advanceTimersByTime(300)
    await flushMicrotasks()
    expect(listRecordsApiMock).toHaveBeenCalledTimes(1)
    expect(listRecordsApiMock).toHaveBeenCalledWith(expect.objectContaining({ keyword: '张三' }))
    expect(q.appliedKeyword.value).toBe('张三')
    expect(q.results.value.map((r) => r.patient_name)).toEqual(['张三'])

    // Clearing input back to '' triggers debounced reload and resets appliedKeyword
    vi.clearAllMocks()
    listRecordsApiMock.mockResolvedValue({ code: 200, data: sampleRecords })
    q.searchKeyword.value = ''
    await nextTick()
    expect(q.appliedKeyword.value).toBe('张三')
    vi.advanceTimersByTime(300)
    await flushMicrotasks()
    expect(listRecordsApiMock).toHaveBeenCalledWith(expect.objectContaining({ keyword: '' }))
    expect(q.appliedKeyword.value).toBe('')

    hooks.unmounted.forEach((fn) => fn())
  })

  it('cancels pending keyword debounce when user immediately submits via Enter or button', async () => {
    const route = createMockRoute('all')
    const currentScope = computed(() => route.params.scope as CrossQueryScope)
    const q = useCrossRecordQuery(route, currentScope, { reuseAcrossScopes: true })

    hooks.mounted.forEach((fn) => fn())
    await flushMicrotasks()
    vi.clearAllMocks()

    listRecordsApiMock.mockResolvedValue({ code: 200, data: sampleRecords })
    q.searchKeyword.value = '  张三  '
    await nextTick()
    await q.searchCrossRecords()
    vi.advanceTimersByTime(400)
    await flushMicrotasks()

    expect(listRecordsApiMock).toHaveBeenCalledTimes(1)
    expect(listRecordsApiMock).toHaveBeenCalledWith(expect.objectContaining({ keyword: '张三' }))
    expect(q.appliedKeyword.value).toBe('张三')

    hooks.unmounted.forEach((fn) => fn())
  })
})
