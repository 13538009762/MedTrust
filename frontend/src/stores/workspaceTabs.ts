import { defineStore } from 'pinia'
import { ref, onScopeDispose } from 'vue'
import { onAuthCleared } from './auth'

export type ClinicalSubTabKind = 'CREATE' | 'FINAL' | 'DETAIL' | 'CROSS_DETAIL'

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
  const activeSubTabId = ref<string | null>(null)
  const baseListHandlers = new Map<string, () => void>()

  const unregisterAuthCleared = onAuthCleared(() => {
    const toClose = [...subTabs.value]
    subTabs.value = []
    activeSubTabId.value = null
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

  function registerBaseListHandler(routeKey: string, handler: () => void): () => void {
    baseListHandlers.set(routeKey, handler)
    return () => {
      if (baseListHandlers.get(routeKey) === handler) {
        baseListHandlers.delete(routeKey)
      }
    }
  }

  function openSubTab(payload: OpenSubTabPayload): void {
    const now = Date.now()
    const existing = subTabs.value.find((t) => t.id === payload.id)
    if (existing) {
      existing.title = payload.title
      existing.tooltip = payload.tooltip
      existing.kind = payload.kind
      existing.onActivate = payload.onActivate
      existing.onClose = payload.onClose
      existing.lastUsedAt = now
      activeSubTabId.value = existing.id
      return
    }

    const nextTabs = [...subTabs.value]
    let evicted: ClinicalSubTab | undefined
    // 超过上限时按 LRU 淘汰同路由下最早未激活的旧标签，避免无限叠加
    if (nextTabs.length >= MAX_SUB_TABS) {
      let evictIdx = -1
      let oldestTime = Infinity
      for (let i = 0; i < nextTabs.length; i++) {
        const candidate = nextTabs[i]
        if (candidate.id !== activeSubTabId.value && candidate.lastUsedAt < oldestTime) {
          oldestTime = candidate.lastUsedAt
          evictIdx = i
        }
      }
      if (evictIdx === -1) evictIdx = 0
      ;[evicted] = nextTabs.splice(evictIdx, 1)
    }

    nextTabs.push({
      ...payload,
      lastUsedAt: now,
    })
    subTabs.value = nextTabs
    activeSubTabId.value = payload.id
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
    return subTabs.value.filter((t) => t.routeKey === routeKey)
  }

  function activateSubTab(id: string): void {
    const tab = subTabs.value.find((t) => t.id === id)
    if (!tab) return
    tab.lastUsedAt = Date.now()
    activeSubTabId.value = tab.id
    tab.onActivate()
  }

  function deactivateSubTabs(routeKey?: string): void {
    if (!routeKey) {
      activeSubTabId.value = null
      return
    }
    const active = subTabs.value.find((t) => t.id === activeSubTabId.value)
    if (!active || active.routeKey === routeKey) {
      activeSubTabId.value = null
    }
  }

  function returnToBaseList(routeKey: string): void {
    deactivateSubTabs(routeKey)
    const handler = baseListHandlers.get(routeKey)
    if (handler) {
      handler()
    }
  }

  function closeSubTab(id: string): void {
    const idx = subTabs.value.findIndex((t) => t.id === id)
    if (idx === -1) return
    const target = subTabs.value[idx]
    const wasActive = activeSubTabId.value === id
    const routeKey = target.routeKey

    subTabs.value = subTabs.value.filter((t) => t.id !== id)
    target.onClose?.()

    if (wasActive) {
      const remainingSameRoute = subTabs.value.filter((t) => t.routeKey === routeKey)
      if (remainingSameRoute.length > 0) {
        const nextTab = remainingSameRoute[remainingSameRoute.length - 1]
        activateSubTab(nextTab.id)
      } else {
        activeSubTabId.value = null
        returnToBaseList(routeKey)
      }
    }
  }

  function closeAllSubTabs(routeKey?: string): void {
    if (routeKey) {
      const toClose = subTabs.value.filter((t) => t.routeKey === routeKey)
      subTabs.value = subTabs.value.filter((t) => t.routeKey !== routeKey)
      toClose.forEach((t) => t.onClose?.())
      returnToBaseList(routeKey)
      return
    }
    const toClose = [...subTabs.value]
    subTabs.value = []
    activeSubTabId.value = null
    toClose.forEach((t) => t.onClose?.())
  }

  function clearRouteSubTabs(routeKey: string): void {
    const toClose = subTabs.value.filter((t) => t.routeKey === routeKey)
    subTabs.value = subTabs.value.filter((t) => t.routeKey !== routeKey)
    const active = subTabs.value.find((t) => t.id === activeSubTabId.value)
    if (!active) {
      activeSubTabId.value = null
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
