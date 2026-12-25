import { ref } from 'vue'
import { defineStore } from 'pinia'
import { listHospitalsApi } from '@/api'
import { setHospitalNameDirectory } from '@/utils/recordFormatters'

export interface HospitalDirectoryItem {
  id: number
  hospital_no?: string
  name: string
  level?: string
  address?: string
  status?: number
}

export const useHospitalDirectoryStore = defineStore('hospitalDirectory', () => {
  const hospitals = ref<HospitalDirectoryItem[]>([])
  const loaded = ref(false)
  const loading = ref(false)
  let inFlight: Promise<HospitalDirectoryItem[]> | null = null

  function setFromList(list: HospitalDirectoryItem[]) {
    hospitals.value = Array.isArray(list) ? list : []
    loaded.value = true
    setHospitalNameDirectory(hospitals.value)
  }

  async function ensureLoaded(force = false): Promise<HospitalDirectoryItem[]> {
    if (loaded.value && !force) {
      return hospitals.value
    }
    if (inFlight && !force) {
      return inFlight
    }
    loading.value = true
    const req = (async () => {
      try {
        const res = await listHospitalsApi()
        if (res && res.code === 200 && Array.isArray(res.data)) {
          setFromList(res.data as HospitalDirectoryItem[])
        }
        return hospitals.value
      } catch {
        return hospitals.value
      } finally {
        loading.value = false
        inFlight = null
      }
    })()
    inFlight = req
    return req
  }

  function resolveName(hospitalId?: number, explicitName?: string): string {
    const cleanExplicit = (explicitName || '').trim()
    if (cleanExplicit) return cleanExplicit
    if (hospitalId && hospitalId > 0) {
      const matched = hospitals.value.find(h => h.id === hospitalId)
      if (matched && matched.name.trim()) {
        return matched.name.trim()
      }
      return `医疗机构 #${hospitalId}`
    }
    return '未登记医疗机构'
  }

  function reset() {
    hospitals.value = []
    loaded.value = false
    loading.value = false
    inFlight = null
    setHospitalNameDirectory([])
  }

  return {
    hospitals,
    loaded,
    loading,
    setFromList,
    ensureLoaded,
    resolveName,
    reset,
  }
})
