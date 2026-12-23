import { describe, it, expect, beforeEach, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

const mockAuthCleared = vi.hoisted(() => {
  const listeners = new Set<() => void>()
  return {
    listeners,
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

vi.mock('../auth', () => ({
  onAuthCleared: mockAuthCleared.onAuthCleared,
}))

import { useWorkspaceTabsStore, MAX_SUB_TABS, normalizeWorkspaceRouteKey } from '../workspaceTabs'

describe('useWorkspaceTabsStore', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it('stacks contextual clinical sub-tabs and enforces LRU cap', () => {
    const store = useWorkspaceTabsStore()

    for (let i = 1; i <= MAX_SUB_TABS + 2; i++) {
      store.openSubTab({
        id: `detail_${i}`,
        routeKey: '/doctor/records',
        kind: 'DETAIL',
        title: `查看病历 · 患者${i}`,
        onActivate: vi.fn(),
      })
    }

    expect(store.subTabs.length).toBe(MAX_SUB_TABS)
    expect(store.activeSubTabId).toBe(`detail_${MAX_SUB_TABS + 2}`)
    expect(store.subTabs.some((t) => t.id === 'detail_1')).toBe(false)
  })

  it('falls back to previous sub-tab or base list handler on close', () => {
    const store = useWorkspaceTabsStore()
    const onReturnList = vi.fn()
    const onActivateA = vi.fn()
    const onActivateB = vi.fn()

    store.registerBaseListHandler('/doctor/records', onReturnList)
    store.openSubTab({
      id: 'detail_a',
      routeKey: '/doctor/records',
      kind: 'DETAIL',
      title: '查看病历 · 张三',
      onActivate: onActivateA,
    })
    store.openSubTab({
      id: 'detail_b',
      routeKey: '/doctor/records',
      kind: 'DETAIL',
      title: '查看病历 · 李四',
      onActivate: onActivateB,
    })

    store.closeSubTab('detail_b')
    expect(store.activeSubTabId).toBe('detail_a')
    expect(onActivateA).toHaveBeenCalledTimes(1)

    store.closeSubTab('detail_a')
    expect(store.activeSubTabId).toBeNull()
    expect(onReturnList).toHaveBeenCalledTimes(1)
  })

  it('closes all sub-tabs for a route cleanly', () => {
    const store = useWorkspaceTabsStore()
    const onReturnList = vi.fn()
    store.registerBaseListHandler('/doctor/records', onReturnList)
    store.openSubTab({
      id: 'create_1',
      routeKey: '/doctor/records',
      kind: 'CREATE',
      title: '初诊录入',
      onActivate: vi.fn(),
    })
    store.openSubTab({
      id: 'detail_1',
      routeKey: '/doctor/records',
      kind: 'DETAIL',
      title: '查看病历 · 王芳',
      onActivate: vi.fn(),
    })

    store.closeAllSubTabs('/doctor/records')
    expect(store.getSubTabsForRoute('/doctor/records')).toHaveLength(0)
    expect(onReturnList).toHaveBeenCalledTimes(1)
  })

  it('invokes onClose when LRU evicts the oldest inactive tab', () => {
    const store = useWorkspaceTabsStore()
    const closeSpies = new Map<string, ReturnType<typeof vi.fn>>()

    for (let i = 1; i <= MAX_SUB_TABS + 1; i++) {
      const id = `detail_lru_${i}`
      const spy = vi.fn()
      closeSpies.set(id, spy)
      store.openSubTab({
        id,
        routeKey: '/doctor/records',
        kind: 'DETAIL',
        title: `查看病历 · 患者${i}`,
        onActivate: vi.fn(),
        onClose: spy,
      })
    }

    expect(closeSpies.get('detail_lru_1')).toHaveBeenCalledTimes(1)
    for (let i = 2; i <= MAX_SUB_TABS + 1; i++) {
      expect(closeSpies.get(`detail_lru_${i}`)).not.toHaveBeenCalled()
    }
  })

  it('invokes onClose on clearRouteSubTabs only for removed route tabs', () => {
    const store = useWorkspaceTabsStore()
    const closeRecords = vi.fn()
    const closeCross = vi.fn()

    store.openSubTab({
      id: 'rec_1',
      routeKey: '/doctor/records',
      kind: 'DETAIL',
      title: '病历1',
      onActivate: vi.fn(),
      onClose: closeRecords,
    })
    store.openSubTab({
      id: 'cross_1',
      routeKey: '/doctor/query',
      kind: 'CROSS_DETAIL',
      title: '跨院1',
      onActivate: vi.fn(),
      onClose: closeCross,
    })

    store.clearRouteSubTabs('/doctor/records')
    expect(closeRecords).toHaveBeenCalledTimes(1)
    expect(closeCross).not.toHaveBeenCalled()
    expect(store.getSubTabsForRoute('/doctor/query')).toHaveLength(1)
  })

  it('isolates onAuthCleared across separate Pinia instances and calls onClose', () => {
    // 第一个 Pinia 实例先注册一次
    const store1 = useWorkspaceTabsStore()
    const close1 = vi.fn()
    store1.openSubTab({
      id: 'inst1_tab',
      routeKey: '/doctor/records',
      kind: 'DETAIL',
      title: '实例1',
      onActivate: vi.fn(),
      onClose: close1,
    })

    // 切换到全新的第二个 Pinia 实例
    setActivePinia(createPinia())
    const store2 = useWorkspaceTabsStore()
    const close2 = vi.fn()
    store2.openSubTab({
      id: 'inst2_tab',
      routeKey: '/doctor/records',
      kind: 'DETAIL',
      title: '实例2',
      onActivate: vi.fn(),
      onClose: close2,
    })

    mockAuthCleared.trigger()

    expect(store2.subTabs).toHaveLength(0)
    expect(store2.activeSubTabId).toBeNull()
    expect(close2).toHaveBeenCalledTimes(1)
    expect(close1).toHaveBeenCalledTimes(1)
  })

  it('preserves per-route sub-tabs and independent active tab across sidebar switches', () => {
    const store = useWorkspaceTabsStore()

    store.setCurrentRouteKey('/doctor/records')
    store.openSubTab({
      id: 'dr_1',
      routeKey: '/doctor/records',
      kind: 'DETAIL',
      title: '查看病历 · 张三',
      onActivate: vi.fn(),
    })
    store.openSubTab({
      id: 'dr_2',
      routeKey: '/doctor/records',
      kind: 'CREATE',
      title: '初诊录入 · 林秀芝',
      onActivate: vi.fn(),
    })
    expect(store.activeSubTabId).toBe('dr_2')

    // 切换到其他侧边栏菜单并打开新记录
    store.setCurrentRouteKey('/doctor/query/authorized')
    expect(store.getSubTabsForRoute('/doctor/query/authorized')).toHaveLength(0)
    expect(store.activeSubTabId).toBeNull()

    store.openSubTab({
      id: 'cq_auth_1',
      routeKey: '/doctor/query/authorized',
      kind: 'CROSS_DETAIL',
      title: '跨院病历 · 李四',
      onActivate: vi.fn(),
    })
    expect(store.activeSubTabId).toBe('cq_auth_1')

    // 切回原侧边栏，保留的标签及激活状态完整恢复
    store.setCurrentRouteKey('/doctor/records')
    expect(store.getSubTabsForRoute('/doctor/records').map((t) => t.id)).toEqual(['dr_1', 'dr_2'])
    expect(store.activeSubTabId).toBe('dr_2')

    // 再次切回跨院已授权侧边栏，记录再次出现
    store.setCurrentRouteKey('/doctor/query/authorized')
    expect(store.getSubTabsForRoute('/doctor/query/authorized').map((t) => t.id)).toEqual(['cq_auth_1'])
    expect(store.activeSubTabId).toBe('cq_auth_1')
  })

  it('enforces MAX_SUB_TABS per route without evicting other sidebar routes', () => {
    const store = useWorkspaceTabsStore()
    const recordsClose = vi.fn()

    store.openSubTab({
      id: 'dr_keep',
      routeKey: '/doctor/records',
      kind: 'DETAIL',
      title: '保留病历 · 张三',
      onActivate: vi.fn(),
      onClose: recordsClose,
    })

    for (let i = 1; i <= MAX_SUB_TABS + 2; i++) {
      store.openSubTab({
        id: `cq_auth_${i}`,
        routeKey: '/doctor/query/authorized',
        kind: 'CROSS_DETAIL',
        title: `跨院病历 · 患者${i}`,
        onActivate: vi.fn(),
      })
    }

    expect(store.getSubTabsForRoute('/doctor/query/authorized')).toHaveLength(MAX_SUB_TABS)
    expect(store.getSubTabsForRoute('/doctor/records').map((t) => t.id)).toEqual(['dr_keep'])
    expect(recordsClose).not.toHaveBeenCalled()
    expect(store.getActiveSubTabId('/doctor/records')).toBe('dr_keep')
  })

  it('normalizes legacy route aliases and isolates cross-query scopes', () => {
    expect(normalizeWorkspaceRouteKey('/doctor/cross-query')).toBe('/doctor/query/all')
    expect(normalizeWorkspaceRouteKey('/doctor/query')).toBe('/doctor/query/all')
    expect(normalizeWorkspaceRouteKey('/doctor/query/same')).toBe('/doctor/query/local')
    expect(normalizeWorkspaceRouteKey('/doctor/query/authorized')).toBe('/doctor/query/authorized')
    expect(normalizeWorkspaceRouteKey('/doctor/query/local')).toBe('/doctor/query/local')
    expect(normalizeWorkspaceRouteKey('/doctor/records')).toBe('/doctor/records')

    const store = useWorkspaceTabsStore()
    store.openSubTab({
      id: 'auth_tab',
      routeKey: '/doctor/query/authorized',
      kind: 'CROSS_DETAIL',
      title: '已授权 · 张三',
      onActivate: vi.fn(),
    })
    store.openSubTab({
      id: 'local_tab',
      routeKey: '/doctor/query/same',
      kind: 'CROSS_DETAIL',
      title: '本院 · 王五',
      onActivate: vi.fn(),
    })

    expect(store.getSubTabsForRoute('/doctor/query/authorized').map((t) => t.id)).toEqual(['auth_tab'])
    expect(store.getSubTabsForRoute('/doctor/query/local').map((t) => t.id)).toEqual(['local_tab'])
    expect(store.getActiveSubTabId('/doctor/query/authorized')).toBe('auth_tab')
    expect(store.getActiveSubTabId('/doctor/query/local')).toBe('local_tab')
  })

  it('scopes closeAllSubTabs and deactivateSubTabs strictly to the target route', () => {
    const store = useWorkspaceTabsStore()
    const onAuthReturn = vi.fn()
    store.registerBaseListHandler('/doctor/query/authorized', onAuthReturn)

    store.openSubTab({
      id: 'dr_1',
      routeKey: '/doctor/records',
      kind: 'DETAIL',
      title: '病历1',
      onActivate: vi.fn(),
    })
    store.openSubTab({
      id: 'auth_1',
      routeKey: '/doctor/query/authorized',
      kind: 'CROSS_DETAIL',
      title: '已授权1',
      onActivate: vi.fn(),
    })

    store.deactivateSubTabs('/doctor/records')
    expect(store.getActiveSubTabId('/doctor/records')).toBeNull()
    expect(store.getActiveSubTabId('/doctor/query/authorized')).toBe('auth_1')

    store.closeAllSubTabs('/doctor/records')
    expect(store.getSubTabsForRoute('/doctor/records')).toHaveLength(0)
    expect(store.getSubTabsForRoute('/doctor/query/authorized').map((t) => t.id)).toEqual(['auth_1'])
    expect(store.getActiveSubTabId('/doctor/query/authorized')).toBe('auth_1')
    expect(onAuthReturn).not.toHaveBeenCalled()
  })
})
