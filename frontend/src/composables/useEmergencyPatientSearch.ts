import { ref, computed, onScopeDispose } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import axios from 'axios'
import {
  listPatientsApi,
  listRecordsApi,
  listDepartmentsApi,
  getPatientInfectionRisksApi,
  updatePatientEmergencyProfileApi,
} from '@/api'
import { useHospitalDirectoryStore } from '@/stores/hospitalDirectory'
import { unwrapTimelineRecordsResponse, type TimelineRecordApiResponse } from '@/composables/usePatientTimeline'
import { isErrorToastShown } from '@/utils/passwordPolicy'
import { getEncounterDraftStorageKey, readRawEncounterDraft } from '@/utils/encounterDraftStorage'
import { getApiErrorMessage } from '@/utils/apiError'
import type { MedicalRecord, UpdateEmergencyProfileReq, User } from '@/types'

export interface SoapAdoptPayload {
  subjective?: string
  s?: string
  objective?: string
  o?: string
  assessment?: string
  a?: string
  plan?: string
  p?: string
}

interface EncounterDraftShape {
  selectedPatientInfo?: { id?: number }
  encounterMode?: string
  initForm?: Record<string, unknown>
  directForm?: Record<string, unknown>
  timestamp?: number
}

export function useEmergencyPatientSearch(getCurrentUserId: () => number | undefined) {
  const route = useRoute()
  const hospitalDirectory = useHospitalDirectoryStore()

  const searchKeyword = ref('')
  const searching = ref(false)
  const candidatePatients = ref<User[]>([])
  const matchedCandidates = ref<User[]>([])
  const selectedPatient = ref<User | null>(null)

  const patientRecords = ref<MedicalRecord[]>([])
  const loadingRecords = ref(false)
  const infectionAlertLoading = ref(false)
  const infectionAlertError = ref(false)
  const savingEmergencyProfile = ref(false)
  const departments = ref<Record<number, string>>({})

  let recordsFetchSeq = 0
  let recordsAbortController: AbortController | null = null
  let infectionReqSeq = 0
  let isDisposed = false

  const hospitals = computed<Record<number, string>>(() => {
    const map: Record<number, string> = {}
    for (const h of hospitalDirectory.hospitals) {
      if (h?.id && h?.name) map[h.id] = h.name
    }
    return map
  })

  function getHospitalName(id: number): string {
    return hospitals.value[id] || `医疗机构 #${id}`
  }

  function getDepartmentName(id: number): string {
    return departments.value[id] || `临床科室 #${id}`
  }

  async function loadOrgDictionaries(): Promise<void> {
    try {
      const [, deptRes] = await Promise.allSettled([
        hospitalDirectory.ensureLoaded(),
        listDepartmentsApi(),
      ])
      if (deptRes.status === 'fulfilled' && deptRes.value?.code === 200 && Array.isArray(deptRes.value.data)) {
        const next: Record<number, string> = {}
        for (const d of deptRes.value.data) {
          if (d?.id && d?.name) next[d.id] = d.name
        }
        departments.value = next
      }
    } catch {
      // 字典预热失败不阻断主检索
    }
  }

  async function fetchPatientInfectionAlert(patientId: number): Promise<void> {
    const seq = ++infectionReqSeq
    infectionAlertLoading.value = true
    infectionAlertError.value = false
    try {
      const res = await getPatientInfectionRisksApi(patientId)
      if (seq !== infectionReqSeq || isDisposed || selectedPatient.value?.id !== patientId) return
      const payload = res?.data ?? null
      if (!payload || typeof payload.has_risk !== 'boolean') {
        infectionAlertError.value = true
        if (selectedPatient.value) selectedPatient.value = { ...selectedPatient.value, infection_alert: null }
        return
      }
      if (selectedPatient.value) selectedPatient.value = { ...selectedPatient.value, infection_alert: payload }
    } catch {
      if (seq !== infectionReqSeq || isDisposed || selectedPatient.value?.id !== patientId) return
      infectionAlertError.value = true
      if (selectedPatient.value) selectedPatient.value = { ...selectedPatient.value, infection_alert: null }
    } finally {
      if (seq === infectionReqSeq && !isDisposed) infectionAlertLoading.value = false
    }
  }

  async function fetchPatientRecords(patientId: number): Promise<void> {
    if (recordsAbortController) {
      recordsAbortController.abort()
      recordsAbortController = null
    }
    const controller = new AbortController()
    recordsAbortController = controller
    const seq = ++recordsFetchSeq

    loadingRecords.value = true
    try {
      const pageSize = 100
      const allRecords: MedicalRecord[] = []
      for (let page = 1; page <= 10; page++) {
        if (seq !== recordsFetchSeq || isDisposed || selectedPatient.value?.id !== patientId) return
        const res = (await listRecordsApi(
          { patient_id: patientId, page, page_size: pageSize },
          { signal: controller.signal },
        )) as TimelineRecordApiResponse
        if (seq !== recordsFetchSeq || isDisposed || selectedPatient.value?.id !== patientId) return
        const batch = unwrapTimelineRecordsResponse(res) as MedicalRecord[]
        allRecords.push(...batch)
        if (batch.length < pageSize) break
      }
      if (seq === recordsFetchSeq && !isDisposed && selectedPatient.value?.id === patientId) {
        patientRecords.value = allRecords
      }
    } catch (err: unknown) {
      const maybeCancel = err as { code?: string; name?: string; __toastShown?: boolean } | null
      if (axios.isCancel(err) || maybeCancel?.code === 'ERR_CANCELED' || maybeCancel?.name === 'CanceledError') {
        return
      }
      if (seq !== recordsFetchSeq || isDisposed) return
      if (!maybeCancel?.__toastShown) {
        ElMessage.error('获取患者病历清单失败')
      }
    } finally {
      if (seq === recordsFetchSeq && !isDisposed) loadingRecords.value = false
      if (recordsAbortController === controller) recordsAbortController = null
    }
  }

  async function selectPatient(patient: User, onSelected?: () => void): Promise<void> {
    selectedPatient.value = { ...patient, infection_alert: null }
    onSelected?.()
    await Promise.all([
      fetchPatientRecords(patient.id),
      fetchPatientInfectionAlert(patient.id),
    ])
  }

  async function fetchCandidatePatients(onSelected?: () => void): Promise<void> {
    try {
      const res = await listPatientsApi({ keyword: '' })
      const list = Array.isArray(res.data) ? res.data : []
      candidatePatients.value = list
      const qIdCard = typeof route.query.id_card === 'string' ? route.query.id_card : ''
      const qPatId = route.query.patient_id ? Number(route.query.patient_id) : 0
      if (qPatId) {
        const match = list.find((p) => p.id === qPatId)
        if (match) await selectPatient(match, onSelected)
      } else if (qIdCard) {
        const match = list.find((p) => p.id_card === qIdCard)
        if (match) await selectPatient(match, onSelected)
      } else if (list.length > 0 && !selectedPatient.value) {
        await selectPatient(list[0], onSelected)
      }
    } catch (err) {
      console.error('获取患者列表异常', err)
    }
  }

  async function handleSearch(onSelected?: () => void): Promise<void> {
    if (!searchKeyword.value.trim()) {
      matchedCandidates.value = []
      await fetchCandidatePatients(onSelected)
      return
    }
    searching.value = true
    try {
      const res = await listPatientsApi({ keyword: searchKeyword.value.trim() })
      const list = Array.isArray(res.data) ? res.data : []
      if (list.length === 1) {
        matchedCandidates.value = []
        await selectPatient(list[0], onSelected)
        ElMessage.success(`已精准定位到患者「${list[0].real_name}」`)
      } else if (list.length > 1) {
        matchedCandidates.value = list
        ElMessage.warning(`检索到 ${list.length} 位相似患者，请在上方列表核对身份证号后确认选定`)
      } else {
        matchedCandidates.value = []
        ElMessage.warning('未检索到匹配的患者，请核对姓名或身份证号')
      }
    } catch (err: unknown) {
      if (!isErrorToastShown(err)) {
        ElMessage.error('检索患者服务异常')
      }
    } finally {
      searching.value = false
    }
  }

  function refreshPatientRecords(): void {
    if (!selectedPatient.value) return
    void fetchPatientRecords(selectedPatient.value.id)
    void fetchPatientInfectionAlert(selectedPatient.value.id)
  }

  async function saveEmergencyProfile(payload: UpdateEmergencyProfileReq): Promise<boolean> {
    const patientId = Number(selectedPatient.value?.id || 0)
    if (!patientId) return false
    savingEmergencyProfile.value = true
    try {
      const res = await updatePatientEmergencyProfileApi(patientId, payload)
      if (res?.code === 200 && res.data) {
        const preservedAlert = selectedPatient.value?.infection_alert ?? null
        selectedPatient.value = { ...res.data, infection_alert: preservedAlert }
        candidatePatients.value = candidatePatients.value.map((p) => (p.id === patientId ? { ...p, ...res.data } : p))
        matchedCandidates.value = matchedCandidates.value.map((p) => (p.id === patientId ? { ...p, ...res.data } : p))
        ElMessage.success('急救健康档案已保存并记录您的最新编辑身份')
        return true
      }
      return false
    } catch (err: unknown) {
      if (!isErrorToastShown(err)) {
        ElMessage.error(getApiErrorMessage(err, '保存急救健康档案失败'))
      }
      return false
    } finally {
      savingEmergencyProfile.value = false
    }
  }

  function persistEmergencyAdoptedAiToDraft(patch: { soap?: SoapAdoptPayload; treatment?: string }): boolean {
    try {
      const userId = getCurrentUserId()
      const raw = readRawEncounterDraft(userId)
      if (!raw || !selectedPatient.value?.id) return false
      const draft = JSON.parse(raw) as EncounterDraftShape
      if (!draft || draft.selectedPatientInfo?.id !== selectedPatient.value.id) return false
      draft.initForm = draft.initForm || {}
      draft.directForm = draft.directForm || {}
      if (patch.soap) {
        const s = patch.soap.subjective || patch.soap.s || ''
        const o = patch.soap.objective || patch.soap.o || ''
        const a = patch.soap.assessment || patch.soap.a || ''
        const p = patch.soap.plan || patch.soap.p || ''
        if (s) draft.initForm.chief_complaint = s
        if (o) draft.initForm.diagnostic_basis = o
        if (a) {
          if (draft.encounterMode === 'DIRECT') draft.directForm.diagnosis = a
          else draft.initForm.initial_diagnosis = a
        }
        if (p) draft.directForm.treatment_plan = p
      }
      if (patch.treatment) {
        const cur = String(draft.directForm.treatment_plan || '').trim()
        draft.directForm.treatment_plan =
          cur && !cur.includes(patch.treatment) ? `${cur}\n${patch.treatment}` : cur || patch.treatment
      }
      draft.timestamp = Date.now()
      sessionStorage.setItem(getEncounterDraftStorageKey(userId), JSON.stringify(draft))
      return true
    } catch {
      return false
    }
  }

  onScopeDispose(() => {
    isDisposed = true
    recordsFetchSeq += 1
    infectionReqSeq += 1
    if (recordsAbortController) {
      recordsAbortController.abort()
      recordsAbortController = null
    }
  })

  return {
    searchKeyword,
    searching,
    candidatePatients,
    matchedCandidates,
    selectedPatient,
    patientRecords,
    loadingRecords,
    infectionAlertLoading,
    infectionAlertError,
    savingEmergencyProfile,
    hospitals,
    departments,
    getHospitalName,
    getDepartmentName,
    loadOrgDictionaries,
    fetchCandidatePatients,
    handleSearch,
    selectPatient,
    refreshPatientRecords,
    saveEmergencyProfile,
    persistEmergencyAdoptedAiToDraft,
  }
}
