import { defineStore } from 'pinia'
import { ref, computed, onScopeDispose } from 'vue'
import { onAuthCleared } from './auth'

export type ClinicalSubTabKind =
  | 'CREATE'
  | 'FINAL'
  | 'DETAIL'
  | 'CROSS_DETAIL'
  | 'EMERGENCY_DETAIL'
  | 'LAB_PROCESS'
  | 'LAB_VIEW'

export function normalizeWorkspaceRouteKey(path: string): string {
  if (path === '/doctor/cross-query' || path === '/doctor/query') {
    return '/doctor/query/all'
  }
  if (path === '/doctor/query/same') {
    return '/doctor/query/local'
  }
  return path
}

export interface ClinicalSubTab {
  id: string
  routeKey: string
  kind: ClinicalSubTabKind
  title: string
  tooltip?: string
  lastUsedAt: number
  onActivate: () => void
  onClose?: () => void
}

export interface OpenSubTabPayload {
  id: string
  routeKey: string
  kind: ClinicalSubTabKind
  title: string
  tooltip?: string
  onActivate: () => void
  onClose?: () => void
}

export const MAX_SUB_TABS = 8

export const useWorkspaceTabsStore = defineStore('workspaceTabs', () => {
  const subTabs = ref<ClinicalSubTab[]>([])
  const activeSubTabByRoute = ref<Record<string, string | null>>({})
  const currentRouteKey = ref<string>('')
  const baseListHandlers = new Map<string, () => void>()

  const activeSubTabId = computed<string | null>(() => {
    if (!currentRouteKey.value) return null
    return activeSubTabByRoute.value[currentRouteKey.value] ?? null
  })

  const unregisterAuthCleared = onAuthCleared(() => {
    const toClose = [...subTabs.value]
    subTabs.value = []
    activeSubTabByRoute.value = {}
    currentRouteKey.value = ''
    baseListHandlers.clear()
    toClose.forEach((t) => {
      try {
        t.onClose?.()
      } catch {}
    })
  })

  onScopeDispose(() => {
    unregisterAuthCleared()
  })

  function setCurrentRouteKey(routeKey: string): void {
    currentRouteKey.value = normalizeWorkspaceRouteKey(routeKey)
  }

  function getActiveSubTabId(routeKey: string): string | null {
    const rKey = normalizeWorkspaceRouteKey(routeKey)
    return activeSubTabByRoute.value[rKey] ?? null
  }

  function registerBaseListHandler(routeKey: string, handler: () => void): () => void {
    const rKey = normalizeWorkspaceRouteKey(routeKey)
    baseListHandlers.set(rKey, handler)
    return () => {
      if (baseListHandlers.get(rKey) === handler) {
        baseListHandlers.delete(rKey)
      }
    }
  }

  function openSubTab(payload: OpenSubTabPayload): void {
    const now = Date.now()
    const rKey = normalizeWorkspaceRouteKey(payload.routeKey)
    const existing = subTabs.value.find((t) => t.id === payload.id)
    if (existing) {
      existing.routeKey = rKey
      existing.title = payload.title
      existing.tooltip = payload.tooltip
      existing.kind = payload.kind
      existing.onActivate = payload.onActivate
      existing.onClose = payload.onClose
      existing.lastUsedAt = now
      activeSubTabByRoute.value = {
        ...activeSubTabByRoute.value,
        [rKey]: existing.id,
      }
      currentRouteKey.value = rKey
      return
    }

    const nextTabs = [...subTabs.value]
    let evicted: ClinicalSubTab | undefined
    // 超过上限时仅按 LRU 淘汰同侧边栏路由下最早未激活的旧标签，避免影响其他侧边栏记录
    const sameRouteCount = nextTabs.reduce((acc, t) => (t.routeKey === rKey ? acc + 1 : acc), 0)
    if (sameRouteCount >= MAX_SUB_TABS) {
      const routeActiveId = activeSubTabByRoute.value[rKey] ?? null
      let evictIdx = -1
      let oldestTime = Infinity
      let firstSameRouteIdx = -1
      for (let i = 0; i < nextTabs.length; i++) {
        const candidate = nextTabs[i]
        if (candidate.routeKey !== rKey) continue
        if (firstSameRouteIdx === -1) firstSameRouteIdx = i
        if (candidate.id !== routeActiveId && candidate.lastUsedAt < oldestTime) {
          oldestTime = candidate.lastUsedAt
          evictIdx = i
        }
      }
      if (evictIdx === -1) evictIdx = firstSameRouteIdx
      if (evictIdx !== -1) {
        ;[evicted] = nextTabs.splice(evictIdx, 1)
      }
    }

    nextTabs.push({
      ...payload,
      routeKey: rKey,
      lastUsedAt: now,
    })
    subTabs.value = nextTabs
    activeSubTabByRoute.value = {
      ...activeSubTabByRoute.value,
      [rKey]: payload.id,
    }
    currentRouteKey.value = rKey
    if (evicted) {
      try {
        evicted.onClose?.()
      } catch {}
    }
  }

  function updateSubTabTitle(id: string, title: string, tooltip?: string): void {
    const tab = subTabs.value.find((t) => t.id === id)
    if (tab) {
      tab.title = title
      if (tooltip !== undefined) tab.tooltip = tooltip
    }
  }

  function getSubTabsForRoute(routeKey: string): ClinicalSubTab[] {
    const rKey = normalizeWorkspaceRouteKey(routeKey)
    return subTabs.value.filter((t) => t.routeKey === rKey)
  }

  function activateSubTab(id: string): void {
    const tab = subTabs.value.find((t) => t.id === id)
    if (!tab) return
    tab.lastUsedAt = Date.now()
    activeSubTabByRoute.value = {
      ...activeSubTabByRoute.value,
      [tab.routeKey]: tab.id,
    }
    currentRouteKey.value = tab.routeKey
    tab.onActivate()
  }

  function deactivateSubTabs(routeKey?: string): void {
    if (!routeKey) {
      activeSubTabByRoute.value = {}
      return
    }
    const rKey = normalizeWorkspaceRouteKey(routeKey)
    activeSubTabByRoute.value = {
      ...activeSubTabByRoute.value,
      [rKey]: null,
    }
  }

  function returnToBaseList(routeKey: string): void {
    const rKey = normalizeWorkspaceRouteKey(routeKey)
    deactivateSubTabs(rKey)
    const handler = baseListHandlers.get(rKey)
    if (handler) {
      handler()
    }
  }

  function closeSubTab(id: string): void {
    const idx = subTabs.value.findIndex((t) => t.id === id)
    if (idx === -1) return
    const target = subTabs.value[idx]
    const routeKey = target.routeKey
    const wasActive = activeSubTabByRoute.value[routeKey] === id

    subTabs.value = subTabs.value.filter((t) => t.id !== id)
    target.onClose?.()

    if (wasActive) {
      const remainingSameRoute = subTabs.value.filter((t) => t.routeKey === routeKey)
      if (remainingSameRoute.length > 0) {
        const nextTab = remainingSameRoute[remainingSameRoute.length - 1]
        activateSubTab(nextTab.id)
      } else {
        activeSubTabByRoute.value = {
          ...activeSubTabByRoute.value,
          [routeKey]: null,
        }
        returnToBaseList(routeKey)
      }
    }
  }

  function closeAllSubTabs(routeKey?: string): void {
    if (routeKey) {
      const rKey = normalizeWorkspaceRouteKey(routeKey)
      const toClose = subTabs.value.filter((t) => t.routeKey === rKey)
      subTabs.value = subTabs.value.filter((t) => t.routeKey !== rKey)
      toClose.forEach((t) => t.onClose?.())
      returnToBaseList(rKey)
      return
    }
    const toClose = [...subTabs.value]
    subTabs.value = []
    activeSubTabByRoute.value = {}
    toClose.forEach((t) => t.onClose?.())
  }

  function clearRouteSubTabs(routeKey: string): void {
    const rKey = normalizeWorkspaceRouteKey(routeKey)
    const toClose = subTabs.value.filter((t) => t.routeKey === rKey)
    subTabs.value = subTabs.value.filter((t) => t.routeKey !== rKey)
    if (rKey in activeSubTabByRoute.value) {
      const nextActive = { ...activeSubTabByRoute.value }
      delete nextActive[rKey]
      activeSubTabByRoute.value = nextActive
    }
    toClose.forEach((t) => {
      try {
        t.onClose?.()
      } catch {}
    })
  }

  return {
    subTabs,
    activeSubTabId,
    activeSubTabByRoute,
    currentRouteKey,
    setCurrentRouteKey,
    getActiveSubTabId,
    registerBaseListHandler,
    openSubTab,
    updateSubTabTitle,
    getSubTabsForRoute,
    activateSubTab,
    deactivateSubTabs,
    returnToBaseList,
    closeSubTab,
    closeAllSubTabs,
    clearRouteSubTabs,
  }
})
