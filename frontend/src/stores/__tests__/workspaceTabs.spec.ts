import { describe, it, expect, beforeEach, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('../auth', () => ({
  onAuthCleared: vi.fn(() => () => {}),
}))

import { useWorkspaceTabsStore, MAX_SUB_TABS } from '../workspaceTabs'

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
})
