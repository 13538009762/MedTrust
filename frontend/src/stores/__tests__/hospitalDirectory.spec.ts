import { describe, it, expect, beforeEach, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

const mockListHospitalsApi = vi.fn()

vi.mock('@/api', () => ({
  listHospitalsApi: () => mockListHospitalsApi(),
}))

import { useHospitalDirectoryStore } from '../hospitalDirectory'
import { clearHospitalNameDirectory, formatHospName } from '@/utils/recordFormatters'

describe('useHospitalDirectoryStore', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    clearHospitalNameDirectory()
    mockListHospitalsApi.mockReset()
  })

  it('loads hospitals once, syncs recordFormatters directory, and deduplicates concurrent requests', async () => {
    mockListHospitalsApi.mockResolvedValue({
      code: 200,
      data: [
        { id: 1, hospital_no: 'HOSP_A', name: '动态一院' },
        { id: 4, hospital_no: 'HOSP_D', name: '动态四院' },
      ],
    })

    const store = useHospitalDirectoryStore()
    const [r1, r2] = await Promise.all([store.ensureLoaded(), store.ensureLoaded()])
    expect(mockListHospitalsApi).toHaveBeenCalledTimes(1)
    expect(r1).toHaveLength(2)
    expect(r2).toHaveLength(2)
    expect(store.resolveName(4)).toBe('动态四院')
    expect(store.resolveName(77)).toBe('医疗机构 #77')
    expect(store.resolveName(1, '指定院区')).toBe('指定院区')
    expect(formatHospName(4)).toBe('动态四院')

    await store.ensureLoaded()
    expect(mockListHospitalsApi).toHaveBeenCalledTimes(1)

    await store.ensureLoaded(true)
    expect(mockListHospitalsApi).toHaveBeenCalledTimes(2)
  })
})
