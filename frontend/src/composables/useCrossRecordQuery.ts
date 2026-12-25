// WP-16: 跨院检索数据获取与报告结构化解析缓存 (从 CrossQueryView 迁入, 接口调用与文案保持原样)
import { ref, watch, onMounted, onBeforeUnmount, type Ref } from 'vue'
import { ElMessage, ElNotification } from 'element-plus'
import { listRecordsApi } from '../api'
import { useAuthStore, onAuthCleared } from '../stores/auth'
import { parseMedicalExamResult, type ParsedMedicalReport } from '../utils/medicalReportParser'
import type { MedicalRecordRow } from '../types/clinical'
import type { CrossQueryScope } from './useCrossQueryScope'
import type { RouteLocationNormalizedLoaded } from 'vue-router'

interface StatsCounts {
  authorized: number
  local: number
  pending: number
  all: number
}

interface StatsCacheEntry {
  key: string
  counts: StatsCounts
  expiresAt: number
  staleExpiresAt: number
}

interface AllRecordsCacheEntry {
  key: string
  rows: MedicalRecordRow[]
  expiresAt: number
  staleExpiresAt: number
}

interface ScopeRecordsCacheEntry {
  rows: MedicalRecordRow[]
  staleExpiresAt: number
}

// 4 个范围菜单切换时采用 Stale-While-Revalidate 策略：
// 短期内免重复全量统计请求，同一会话内（60 分钟，登出/切号或手动刷新立即失效）静置后切换始终同步直出目标目录行并在后台静默校验，彻底杜绝过期后触发白幕遮罩闪烁
const STATS_CACHE_TTL_MS = 5_000
const ALL_RECORDS_CACHE_TTL_MS = 8_000
const STALE_DISPLAY_TTL_MS = 60 * 60_000
const LOADING_DELAY_MS = 180
let statsSummaryCache: StatsCacheEntry | null = null
let allRecordsCache: AllRecordsCacheEntry | null = null
const scopeRecordsCache = new Map<string, ScopeRecordsCacheEntry>()
let authClearHookRegistered = false

function clearCrossQueryCaches() {
  statsSummaryCache = null
  allRecordsCache = null
  scopeRecordsCache.clear()
}

function getCachedRowsForScope(
  key: string,
  scope: CrossQueryScope,
  currentHospId: number,
  currentDocId: number,
  now = Date.now()
): MedicalRecordRow[] | null {
  if (allRecordsCache && allRecordsCache.key === key && now < allRecordsCache.staleExpiresAt) {
    return filterRowsByScope(allRecordsCache.rows, scope, currentHospId, currentDocId)
  }
  const scopeEntry = scopeRecordsCache.get(`${key}:${scope}`)
  if (scopeEntry && now < scopeEntry.staleExpiresAt) {
    return scopeEntry.rows
  }
  return null
}

function areRecordListsEquivalent(a: MedicalRecordRow[], b: MedicalRecordRow[]): boolean {
  if (a.length !== b.length) return false
  for (let i = 0; i < a.length; i++) {
    const prev = a[i]
    const next = b[i]
    if (
      prev.id !== next.id ||
      prev.record_no !== next.record_no ||
      prev.hospital_id !== next.hospital_id ||
      prev.doctor_id !== next.doctor_id ||
      prev.has_access !== next.has_access ||
      prev.access_type !== next.access_type ||
      prev.is_tampered !== next.is_tampered ||
      prev.status !== next.status ||
      prev.data_type !== next.data_type ||
      prev.updated_at !== next.updated_at ||
      prev.created_at !== next.created_at ||
      prev.diagnosis !== next.diagnosis ||
      prev.symptoms !== next.symptoms ||
      prev.exam_items !== next.exam_items ||
      prev.exam_result !== next.exam_result
    ) {
      return false
    }
  }
  return true
}

function computeStatsCounts(
  allList: MedicalRecordRow[],
  currentHospId: number,
  currentDocId: number
): StatsCounts {
  if (currentHospId <= 0) {
    return {
      all: allList.length,
      local: 0,
      authorized: allList.filter((r) => r.has_access || r.access_type === 'BREAK_GLASS').length,
      pending: allList.filter((r) => !r.has_access && r.access_type !== 'BREAK_GLASS' && r.doctor_id !== currentDocId).length,
    }
  }
  return {
    all: allList.length,
    local: allList.filter((r) => r.hospital_id === currentHospId).length,
    authorized: allList.filter((r) => r.hospital_id !== currentHospId && (r.has_access || r.access_type === 'BREAK_GLASS')).length,
    pending: allList.filter((r) => r.hospital_id !== currentHospId && !r.has_access && r.access_type !== 'BREAK_GLASS' && r.doctor_id !== currentDocId).length,
  }
}

function filterRowsByScope(
  rows: MedicalRecordRow[],
  scope: CrossQueryScope,
  currentHospId: number,
  currentDocId: number
): MedicalRecordRow[] {
  if (scope === 'authorized') {
    return rows.filter((row) => (currentHospId <= 0 || row.hospital_id !== currentHospId) && (row.has_access || row.access_type === 'BREAK_GLASS'))
  }
  if (scope === 'pending') {
    return rows.filter((row) => (currentHospId <= 0 || row.hospital_id !== currentHospId) && !row.has_access && row.access_type !== 'BREAK_GLASS' && row.doctor_id !== currentDocId)
  }
  if (scope === 'local') {
    return currentHospId > 0 ? rows.filter((row) => row.hospital_id === currentHospId) : []
  }
  return rows
}

export interface UseCrossRecordQueryOptions {
  waitForEnterTransition?: () => Promise<void>
  reuseAcrossScopes?: boolean
}

export function useCrossRecordQuery(
  route: RouteLocationNormalizedLoaded,
  currentScope: Ref<CrossQueryScope>,
  options?: UseCrossRecordQueryOptions
) {
  if (!authClearHookRegistered) {
    authClearHookRegistered = true
    onAuthCleared(clearCrossQueryCaches)
  }

  const auth = useAuthStore()
  const mountedPath = route.path
  const initialHospId = auth.user?.hospital_id ?? 0
  const initialDocId = auth.user?.id || 0
  const cacheKey = `${initialDocId}_${initialHospId}`
  const nowAtSetup = Date.now()
  const cachedEntry = (statsSummaryCache && statsSummaryCache.key === cacheKey && nowAtSetup < statsSummaryCache.staleExpiresAt)
    ? statsSummaryCache
    : null

  const statsCount = ref<StatsCounts>(
    cachedEntry
      ? { ...cachedEntry.counts }
      : { authorized: 0, local: 0, pending: 0, all: 0 }
  )

  const selectedHospital = ref(0)
  const selectedDataType = ref('ALL')
  const searchKeyword = ref('')
  const appliedKeyword = ref('')
  const routePatientId = ref<number | undefined>(undefined)
  const results = ref<MedicalRecordRow[]>([])
  const loading = ref(false)
  const hasLoadedOnce = ref(false)

  const KEYWORD_DEBOUNCE_MS = 300
  let isUnmounted = false
  let searchSeq = 0
  let lastRequestedKeyword = ''
  let loadingDelayTimer: ReturnType<typeof setTimeout> | null = null
  let keywordDebounceTimer: ReturnType<typeof setTimeout> | null = null

  function clearLoadingDelayTimer() {
    if (loadingDelayTimer !== null) {
      clearTimeout(loadingDelayTimer)
      loadingDelayTimer = null
    }
  }

  function clearKeywordDebounceTimer() {
    if (keywordDebounceTimer !== null) {
      clearTimeout(keywordDebounceTimer)
      keywordDebounceTimer = null
    }
  }

  // 解析结果缓存（LRU 容量上限 200），防止长会话检索导致内存持续膨胀
  const MAX_PARSED_EXAM_CACHE = 200
  const parsedExamCache = new Map<string, ParsedMedicalReport>()

  function getParsedExam(exam: MedicalRecordRow): ParsedMedicalReport {
    if (!exam) return { hasItems: false, sections: [], summaryTags: [], isAnyAbnormal: false, hasKeywordMatch: false }
    const cacheKey = `${exam.id}_${exam.exam_result || ''}_${exam.diagnosis || ''}_${exam.symptoms || ''}_${searchKeyword.value}`
    if (parsedExamCache.has(cacheKey)) {
      const hit = parsedExamCache.get(cacheKey)!
      parsedExamCache.delete(cacheKey)
      parsedExamCache.set(cacheKey, hit)
      return hit
    }
    const text = exam.exam_result || exam.diagnosis || exam.symptoms || ''
    const parsed = parseMedicalExamResult(text, searchKeyword.value)
    if (parsedExamCache.size >= MAX_PARSED_EXAM_CACHE) {
      const firstKey = parsedExamCache.keys().next().value
      if (firstKey !== undefined) {
        parsedExamCache.delete(firstKey)
      }
    }
    parsedExamCache.set(cacheKey, parsed)
    return parsed
  }

  function getExamTableSummary(row: MedicalRecordRow): string {
    const parsed = getParsedExam(row)
    if (parsed.hasItems && parsed.sections.length > 0) {
      return parsed.sections.map(s => `${s.title}: ${s.conclusion}`).join('； ')
    }
    return row.diagnosis || row.symptoms || row.exam_result || '常规就诊记录'
  }

  function initFromRouteQuery() {
    const rawPid = Number(route.query.patient_id)
    if (Number.isFinite(rawPid) && rawPid > 0) {
      routePatientId.value = rawPid
      selectedHospital.value = 0
      searchKeyword.value = route.query.keyword ? String(route.query.keyword) : ''
      if (route.query.patient_name) {
        ElNotification({
          title: '已精准定位目标患者',
          message: `已按患者档案精准载入【${route.query.patient_name}】，正在检索全网既往就诊记录...`,
          type: 'info',
          duration: 4000
        })
      }
      return
    }

    routePatientId.value = undefined
    if (route.query.id_card) {
      searchKeyword.value = String(route.query.id_card)
      selectedHospital.value = 0
      if (route.query.patient_name) {
        ElNotification({
          title: '已自动填入患者身份证号',
          message: `已自动载入患者【${route.query.patient_name}】身份证号，正在检索全网既往就诊记录...`,
          type: 'info',
          duration: 4000
        })
      }
    } else if (route.query.keyword) {
      searchKeyword.value = String(route.query.keyword)
    }
    lastRequestedKeyword = searchKeyword.value.trim()
  }

  function clearRoutePatient(refetch = true) {
    routePatientId.value = undefined
    if (refetch) {
      void searchCrossRecords()
    }
  }

  function writeStatsCache(counts: StatsCounts, refreshTtl = true) {
    statsCount.value = counts
    const key = `${auth.user?.id || 0}_${auth.user?.hospital_id ?? 0}`
    const now = Date.now()
    if (!refreshTtl && statsSummaryCache && statsSummaryCache.key === key) {
      // 局部范围返回后仅同步界面计数，绝不顺延全量统计刷新期限，防止长期切页饿死 allRecordsCache 刷新
      statsSummaryCache = {
        key,
        counts: { ...counts },
        expiresAt: statsSummaryCache.expiresAt,
        staleExpiresAt: Math.max(statsSummaryCache.staleExpiresAt, now + STALE_DISPLAY_TTL_MS),
      }
      return
    }
    statsSummaryCache = {
      key,
      counts: { ...counts },
      expiresAt: refreshTtl ? now + STATS_CACHE_TTL_MS : 0,
      staleExpiresAt: now + STALE_DISPLAY_TTL_MS,
    }
  }

  function writeAllRecordsCache(rows: MedicalRecordRow[]) {
    const key = `${auth.user?.id || 0}_${auth.user?.hospital_id ?? 0}`
    const now = Date.now()
    allRecordsCache = {
      key,
      rows,
      expiresAt: now + ALL_RECORDS_CACHE_TTL_MS,
      staleExpiresAt: now + STALE_DISPLAY_TTL_MS,
    }
  }

  function writeScopeRecordsCache(scope: CrossQueryScope, rows: MedicalRecordRow[]) {
    const key = `${auth.user?.id || 0}_${auth.user?.hospital_id ?? 0}`
    scopeRecordsCache.set(`${key}:${scope}`, {
      rows,
      staleExpiresAt: Date.now() + STALE_DISPLAY_TTL_MS,
    })
  }

  async function fetchStatsSummary(force = false) {
    if (isUnmounted) return
    const key = `${auth.user?.id || 0}_${auth.user?.hospital_id ?? 0}`
    if (!force && statsSummaryCache && statsSummaryCache.key === key && Date.now() < statsSummaryCache.expiresAt) {
      statsCount.value = { ...statsSummaryCache.counts }
      return
    }
    try {
      const currentHospId = auth.user?.hospital_id ?? 0
      const currentDocId = auth.user?.id || 0
      const res = await listRecordsApi()
      if (isUnmounted) return
      if (res.code === 200 && res.data) {
        const rawList = (res.data || []) as MedicalRecordRow[]
        writeAllRecordsCache(rawList)
        const counts = computeStatsCounts(rawList, currentHospId, currentDocId)
        writeStatsCache(counts)
      }
    } catch (err) {
      console.warn('fetchStatsSummary error', err)
    }
  }

  async function searchCrossRecords(gatePromise?: Promise<void>) {
    const seq = ++searchSeq
    clearLoadingDelayTimer()
    clearKeywordDebounceTimer()

    const scope = currentScope.value
    const requestedKeyword = searchKeyword.value.trim()
    lastRequestedKeyword = requestedKeyword
    const currentHospId = auth.user?.hospital_id ?? 0
    const currentDocId = auth.user?.id || 0
    const key = `${currentDocId}_${currentHospId}`
    const isUnfiltered =
      !routePatientId.value &&
      selectedHospital.value === 0 &&
      selectedDataType.value === 'ALL' &&
      !requestedKeyword

    // Stale-While-Revalidate：命中最近快照时立即同步呈现目标目录行，后台静默向后端核验更新，彻底消除切换时的白幕遮罩闪烁
    const cachedRows =
      !gatePromise && isUnfiltered
        ? getCachedRowsForScope(key, scope, currentHospId, currentDocId)
        : null

    let requestFinished = false
    if (cachedRows !== null) {
      if (!areRecordListsEquivalent(results.value, cachedRows)) {
        results.value = cachedRows
      }
      appliedKeyword.value = requestedKeyword
      hasLoadedOnce.value = true
      loading.value = false
    } else {
      const scheduleDelayedLoading = () => {
        clearLoadingDelayTimer()
        loadingDelayTimer = setTimeout(() => {
          loadingDelayTimer = null
          if (!isUnmounted && seq === searchSeq && !requestFinished) {
            loading.value = true
          }
        }, LOADING_DELAY_MS)
      }
      if (!gatePromise) {
        scheduleDelayedLoading()
      } else {
        void gatePromise.then(() => {
          if (!isUnmounted && seq === searchSeq && !requestFinished) {
            scheduleDelayedLoading()
          }
        })
      }
    }

    try {
      const params: Record<string, unknown> = {
        keyword: requestedKeyword,
        data_type: selectedDataType.value
      }
      if (routePatientId.value && routePatientId.value > 0) {
        params.patient_id = routePatientId.value
      }

      if (scope === 'authorized') {
        if (currentHospId > 0) params.exclude_hospital_id = currentHospId
        params.only_cross_accessed = true
      } else if (scope === 'local') {
        if (currentHospId > 0) params.hospital_id = currentHospId
      } else if (scope === 'pending') {
        if (currentHospId > 0) params.exclude_hospital_id = currentHospId
      } else if (scope === 'all' && selectedHospital.value > 0) {
        params.hospital_id = selectedHospital.value
      }

      const res = await listRecordsApi(params)
      const isFullUnfilteredQuery = scope === 'all' && isUnfiltered

      // 若仍在执行入场过渡，等待过渡结束后再将数据写入表格，避免中途重排掉帧
      if (gatePromise) {
        await gatePromise
      }
      requestFinished = true
      if (isUnmounted || seq !== searchSeq) return

      if (res.code === 200) {
        const rawList = (res.data || []) as MedicalRecordRow[]
        const filtered = filterRowsByScope(rawList, scope, currentHospId, currentDocId)
        if (isFullUnfilteredQuery) {
          writeAllRecordsCache(rawList)
          writeStatsCache(computeStatsCounts(rawList, currentHospId, currentDocId), true)
        } else if (isUnfiltered) {
          writeScopeRecordsCache(scope, filtered)
          // 同步当前范围的真实最新计数，但不延长全量汇总 TTL，避免饿死 fetchStatsSummary 刷新
          const nextCounts: StatsCounts = { ...statsCount.value, [scope]: filtered.length }
          nextCounts.all = Math.max(nextCounts.all, nextCounts.local + nextCounts.authorized + nextCounts.pending)
          writeStatsCache(nextCounts, false)
        }
        if (!hasLoadedOnce.value || !areRecordListsEquivalent(results.value, filtered)) {
          results.value = filtered
        }
        appliedKeyword.value = requestedKeyword
      }
    } catch (err: unknown) {
      requestFinished = true
      if (isUnmounted || seq !== searchSeq) return
      console.error(err)
      const e = err as { __toastShown?: boolean; message?: string }
      if (!e?.__toastShown) {
        ElMessage.error(e?.message || '跨机构病历检索失败，请稍后重试')
      }
    } finally {
      requestFinished = true
      if (seq === searchSeq) {
        clearLoadingDelayTimer()
      }
      if (!isUnmounted && seq === searchSeq) {
        loading.value = false
        hasLoadedOnce.value = true
      }
    }
  }

  function refreshData() {
    clearCrossQueryCaches()
    parsedExamCache.clear()
    const isUnfilteredAll =
      currentScope.value === 'all' &&
      !routePatientId.value &&
      selectedHospital.value === 0 &&
      selectedDataType.value === 'ALL' &&
      !searchKeyword.value.trim()
    if (!isUnfilteredAll) {
      void fetchStatsSummary(true)
    }
    void searchCrossRecords()
  }

  function isActiveRoute(): boolean {
    if (isUnmounted) return false
    if (options?.reuseAcrossScopes) {
      return route.path.startsWith('/doctor/query/')
    }
    return route.path === mountedPath
  }

  // 路由驱动的自动重检索：合并 scope 与 query 监听，消除同时变更时的双倍重复请求
  watch(
    () => [
      route.params.scope,
      route.query?.patient_id,
      route.query?.id_card,
      route.query?.keyword,
      route.query?.patient_name,
    ] as const,
    ([nextScope, nextPatientId, nextIdCard, nextKeyword], [prevScope, prevPatientId, prevIdCard, prevKeyword]) => {
      if (!isActiveRoute()) return
      const queryChanged =
        nextPatientId !== prevPatientId ||
        nextIdCard !== prevIdCard ||
        nextKeyword !== prevKeyword
      const scopeChanged = nextScope !== prevScope
      if (queryChanged) {
        initFromRouteQuery()
      }
      if (scopeChanged || queryChanged) {
        const isFullUnfilteredAll =
          !routePatientId.value &&
          currentScope.value === 'all' &&
          selectedHospital.value === 0 &&
          selectedDataType.value === 'ALL' &&
          !searchKeyword.value.trim()
        searchCrossRecords()
        // 切换至无筛选全网检索时 searchCrossRecords 已拉取全量并更新汇总，避免并发重复打两遍全表接口
        if (!isFullUnfilteredAll) {
          fetchStatsSummary()
        }
      }
    }
  )

  // 输入关键词时自动防抖检索（同步覆盖直接删空输入框的场景），防止列表停留在旧数据却展示新关键词标题
  watch(searchKeyword, (nextVal) => {
    if (isUnmounted || !isActiveRoute()) return
    const trimmed = nextVal.trim()
    if (trimmed === lastRequestedKeyword) {
      clearKeywordDebounceTimer()
      return
    }
    clearKeywordDebounceTimer()
    keywordDebounceTimer = setTimeout(() => {
      keywordDebounceTimer = null
      if (!isUnmounted && isActiveRoute()) {
        void searchCrossRecords()
      }
    }, KEYWORD_DEBOUNCE_MS)
  })

  initFromRouteQuery()

  // 首帧同步注水：无入场过渡门控且为无筛选状态时直接命中热缓存，彻底消除跨页面重新进入时的空表格白屏闪烁
  if (
    !options?.waitForEnterTransition &&
    !routePatientId.value &&
    selectedHospital.value === 0 &&
    selectedDataType.value === 'ALL' &&
    !searchKeyword.value.trim()
  ) {
    const initialCachedRows = getCachedRowsForScope(cacheKey, currentScope.value, initialHospId, initialDocId, nowAtSetup)
    if (initialCachedRows !== null) {
      results.value = initialCachedRows
      hasLoadedOnce.value = true
    }
  }

  onMounted(() => {
    const enterGate = options?.waitForEnterTransition?.()
    const isFullUnfilteredAll =
      !routePatientId.value &&
      currentScope.value === 'all' &&
      selectedHospital.value === 0 &&
      selectedDataType.value === 'ALL' &&
      !searchKeyword.value.trim()

    // 在挂载首帧并发拉取列表与汇总统计，避免统计数字在入场动画后二次抖动回流
    void searchCrossRecords(enterGate)
    if (!isFullUnfilteredAll) {
      void fetchStatsSummary(false)
    }
  })

  onBeforeUnmount(() => {
    isUnmounted = true
    searchSeq++
    clearLoadingDelayTimer()
    clearKeywordDebounceTimer()
    parsedExamCache.clear()
  })

  return {
    statsCount,
    selectedHospital,
    selectedDataType,
    searchKeyword,
    appliedKeyword,
    routePatientId,
    results,
    loading,
    hasLoadedOnce,
    getParsedExam,
    getExamTableSummary,
    initFromRouteQuery,
    clearRoutePatient,
    fetchStatsSummary,
    searchCrossRecords,
    refreshData,
  }
}