import { ref } from 'vue'
import { listRecordsApi } from '@/api'
import type { MedicalRecordRow } from '@/types/clinical'
import {
  unwrapTimelineRecordsResponse,
  type TimelineRecordApiResponse
} from '@/utils/timelineFormatters'

export { unwrapTimelineRecordsResponse, type TimelineRecordApiResponse }

/**
 * 患者既往病例时间线静默预拉取复用组合式函数（带竞态序号保护，默认限制 page_size=15）
 */
export function usePatientTimeline(defaultPageSize: number = 15) {
  const timelineRecords = ref<MedicalRecordRow[]>([])
  const timelineLoading = ref<boolean>(false)
  const timelineError = ref<string>('')
  const hasMore = ref<boolean>(false)
  let fetchSeq = 0

  function resetTimeline(): void {
    ++fetchSeq
    timelineRecords.value = []
    timelineLoading.value = false
    timelineError.value = ''
    hasMore.value = false
  }

  async function loadTimeline(patientId?: number, pageSize: number = defaultPageSize): Promise<void> {
    const seq = ++fetchSeq
    if (!patientId) {
      timelineRecords.value = []
      timelineLoading.value = false
      timelineError.value = ''
      hasMore.value = false
      return
    }
    timelineLoading.value = true
    timelineError.value = ''
    hasMore.value = false
    try {
      const res = (await listRecordsApi(
        {
          patient_id: patientId,
          page: 1,
          page_size: pageSize
        },
        { silent: true }
      )) as TimelineRecordApiResponse & { message?: string }
      if (seq !== fetchSeq) return
      if (res && res.code !== 200) {
        timelineRecords.value = []
        hasMore.value = false
        timelineError.value = res.message || '历史就诊时间线加载失败'
        return
      }
      const records = unwrapTimelineRecordsResponse(res)
      timelineRecords.value = records
      const rawData = res?.data as { total?: number; has_more?: boolean } | MedicalRecordRow[] | undefined
      if (rawData && !Array.isArray(rawData) && typeof rawData.has_more === 'boolean') {
        hasMore.value = rawData.has_more
      } else if (rawData && !Array.isArray(rawData) && typeof rawData.total === 'number') {
        hasMore.value = records.length < rawData.total
      } else {
        hasMore.value = records.length >= pageSize
      }
    } catch (err: unknown) {
      if (seq !== fetchSeq) return
      timelineRecords.value = []
      hasMore.value = false
      const e = err as { message?: string }
      timelineError.value = e?.message || '历史就诊时间线加载失败，请稍后重试'
    } finally {
      if (seq === fetchSeq) {
        timelineLoading.value = false
      }
    }
  }

  return {
    timelineRecords,
    timelineLoading,
    timelineError,
    hasMore,
    loadTimeline,
    resetTimeline
  }
}
