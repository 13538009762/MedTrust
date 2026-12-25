import { describe, it, expect, vi, beforeEach } from 'vitest'
import { ref } from 'vue'
import { createPinia, setActivePinia } from 'pinia'

const {
  getPatientInfectionRisksApiMock,
  listRecordsApiMock,
  elMessageWarningMock,
  elMessageSuccessMock,
} = vi.hoisted(() => ({
  getPatientInfectionRisksApiMock: vi.fn(),
  listRecordsApiMock: vi.fn(),
  elMessageWarningMock: vi.fn(),
  elMessageSuccessMock: vi.fn(),
}))

vi.mock('element-plus', () => ({
  ElMessage: {
    success: elMessageSuccessMock,
    warning: elMessageWarningMock,
    error: vi.fn(),
    info: vi.fn(),
  },
  ElMessageBox: {
    confirm: vi.fn(),
    alert: vi.fn(),
  },
}))

vi.mock('@/utils/secureFileUrl', () => ({
  buildMedicalFileViewUrl: vi.fn(),
  buildMedicalFileDownloadUrl: vi.fn(),
  buildSecureFileUrl: vi.fn(),
}))

vi.mock('../../router', () => ({
  default: { push: vi.fn(), currentRoute: { value: {} } },
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn() }),
}))

vi.mock('@/api', () => ({
  verifyRecordApi: vi.fn(),
  downloadRecordApi: vi.fn(),
  getPatientInfectionRisksApi: getPatientInfectionRisksApiMock,
  listRecordsApi: listRecordsApiMock,
  getRecordDetailApi: vi.fn(),
  logoutApi: vi.fn(),
}))

import { usePrescriptionPresets } from '../usePrescriptionPresets'
import { useCrossAIDiagnostic } from '../useCrossAIDiagnostic'
import { useDoctorRecordActions } from '../useDoctorRecordActions'
import { useRecordFileActions } from '../useRecordFileActions'
import { useDoctorRecordList } from '../useDoctorRecordList'
import { useAuthStore } from '../../stores/auth'
import { registerEncounterDraftCleanup } from '@/utils/encounterDraftStorage'
import { buildMedicalFileViewUrl, buildMedicalFileDownloadUrl } from '@/utils/secureFileUrl'
import type { InfectionAlert, MedicalRecordRow } from '@/types/clinical'
import type { User } from '@/types'
import type { RouteLocationNormalizedLoaded } from 'vue-router'

describe('Batch 1C Frontend P0 regressions', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    setActivePinia(createPinia())
    registerEncounterDraftCleanup()
    const store = new Map<string, string>()
    vi.stubGlobal('sessionStorage', {
      get length() {
        return store.size
      },
      key: (i: number) => Array.from(store.keys())[i] ?? null,
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => { store.set(k, v) },
      removeItem: (k: string) => { store.delete(k) },
      clear: () => { store.clear() },
    })
  })

  it('fillQuickDirectPreset selects cardio preset instead of falling back to infection preset', () => {
    const directForm = ref({ diagnosis: '', etiology: '', treatment_plan: '', soap_content: '' })
    const finalForm = ref({ diagnosis: '', etiology: '', treatment_plan: '', soap_content: '' })
    const genDirect = vi.fn()
    const genFinal = vi.fn()

    const { fillQuickDirectPreset } = usePrescriptionPresets(directForm, finalForm, genDirect, genFinal)
    fillQuickDirectPreset()

    expect(directForm.value.diagnosis).toContain('高血压')
    expect(genDirect).toHaveBeenCalledTimes(1)
  })

  it('useCrossAIDiagnostic refuses opening when no patient is selected and uses no hardcoded defaults', () => {
    const route = { query: {} } as unknown as RouteLocationNormalizedLoaded
    const results = ref<MedicalRecordRow[]>([])

    const { crossAIDiagnosticVisible, crossTargetPatient, openCrossAIDiagnostic } = useCrossAIDiagnostic(route, results)
    openCrossAIDiagnostic()

    expect(crossAIDiagnosticVisible.value).toBe(false)
    expect(crossTargetPatient.value.id).toBe(0)
    expect(crossTargetPatient.value.real_name).toBe('')
    expect(elMessageWarningMock).toHaveBeenCalled()
  })

  it('useCrossAIDiagnostic warns on ambiguous multi-patient list and matches exact patient_id metadata', () => {
    const multiResults = ref<MedicalRecordRow[]>([
      { id: 1, record_no: 'REC-001', patient_id: 10, patient_name: '张三', patient_gender: '男', patient_age: 45 },
      { id: 2, record_no: 'REC-002', patient_id: 20, patient_name: '李四', patient_gender: '女', patient_age: 32 },
    ])

    // Without route patient_id and with multiple distinct patients, refuse guessing results[0]
    const ambiguous = useCrossAIDiagnostic({ query: {} } as unknown as RouteLocationNormalizedLoaded, multiResults)
    ambiguous.openCrossAIDiagnostic()
    expect(ambiguous.crossAIDiagnosticVisible.value).toBe(false)
    expect(elMessageWarningMock).toHaveBeenCalled()

    // With explicit patient_id=20, must match patient 20's gender & age (NOT results[0] patient 10)
    const exact = useCrossAIDiagnostic({ query: { patient_id: '20' } } as unknown as RouteLocationNormalizedLoaded, multiResults)
    exact.openCrossAIDiagnostic()
    expect(exact.crossAIDiagnosticVisible.value).toBe(true)
    expect(exact.crossTargetPatient.value.id).toBe(20)
    expect(exact.crossTargetPatient.value.real_name).toBe('李四')
    expect(exact.crossTargetPatient.value.gender).toBe('女')
    expect(exact.crossTargetPatient.value.age).toBe(32)
  })

  it('openPdfPreview ignores stale async infection_alert responses across rapid record switches', async () => {
    let resolveFirst!: (val: unknown) => void
    let resolveSecond!: (val: unknown) => void
    getPatientInfectionRisksApiMock
      .mockImplementationOnce(() => new Promise((r) => { resolveFirst = r }))
      .mockImplementationOnce(() => new Promise((r) => { resolveSecond = r }))

    const releasedRecord = ref<MedicalRecordRow | null>(null)
    const { openPdfPreview, previewingRecord } = useDoctorRecordActions(releasedRecord)

    const recA: MedicalRecordRow = { id: 101, record_no: 'REC-A', patient_id: 11 }
    const recB: MedicalRecordRow = { id: 102, record_no: 'REC-B', patient_id: 22 }

    const p1 = openPdfPreview(recA)
    const p2 = openPdfPreview(recB)

    resolveSecond({ code: 200, data: { has_risk: true, summary: 'PATIENT_B_RISK' } })
    await p2

    resolveFirst({ code: 200, data: { has_risk: true, summary: 'PATIENT_A_RISK' } })
    await p1

    expect(previewingRecord.value?.id).toBe(102)
    expect((previewingRecord.value?.infection_alert as InfectionAlert | undefined)?.summary).toBe('PATIENT_B_RISK')
    expect(recA.infection_alert).toBeUndefined()
    expect(recB.infection_alert).toBeUndefined()
  })

  it('auth store strips plaintext medical_key on setUser and clears scoped drafts on clearAuth', () => {
    const auth = useAuthStore()
    auth.setUser({ id: 7, username: 'pat', role: 'patient', real_name: '患者', has_medical_key: true, medical_key: '123456' } as unknown as User)
    expect((auth.user as Partial<User> | null)?.medical_key).toBeUndefined()
    expect(sessionStorage.getItem('medtrust_user')).not.toContain('123456')

    sessionStorage.setItem('medtrust_encounter_draft', '{"a":1}')
    sessionStorage.setItem('medtrust_encounter_draft_7', '{"b":2}')
    auth.clearAuth()

    expect(sessionStorage.getItem('medtrust_encounter_draft')).toBeNull()
    expect(sessionStorage.getItem('medtrust_encounter_draft_7')).toBeNull()
  })

  it('DOC-08: openAttachmentFile & downloadAttachmentFile use /medical-files/:id ticket URLs in both local and cross actions', async () => {
    vi.mocked(buildMedicalFileViewUrl).mockResolvedValue('/api/v1/medical-files/55/view?ticket=view-tkt')
    vi.mocked(buildMedicalFileDownloadUrl).mockResolvedValue('/api/v1/medical-files/55/download?ticket=dl-tkt')

    const openSpy = vi.fn()
    vi.stubGlobal('window', { open: openSpy })
    const clickSpy = vi.fn()
    const createdAnchors: Array<{ href: string; download: string }> = []
    vi.stubGlobal('document', {
      createElement: () => {
        const a = { href: '', download: '', target: '', click: clickSpy }
        createdAnchors.push(a)
        return a
      },
      body: {
        appendChild: vi.fn(),
        removeChild: vi.fn(),
      },
    })

    const released = ref<MedicalRecordRow | null>(null)
    const localActions = useDoctorRecordActions(released)
    const crossActions = useRecordFileActions(released)

    await localActions.openAttachmentFile({ id: 55, file_name: '血常规报告.pdf' })
    expect(buildMedicalFileViewUrl).toHaveBeenCalledWith(55)
    expect(openSpy).toHaveBeenCalledWith('/api/v1/medical-files/55/view?ticket=view-tkt', '_blank', 'noopener,noreferrer')

    await localActions.downloadAttachmentFile({ id: 55, file_name: '血常规报告.pdf' })
    expect(buildMedicalFileDownloadUrl).toHaveBeenCalledWith(55)
    expect(createdAnchors[0]).toMatchObject({
      href: '/api/v1/medical-files/55/download?ticket=dl-tkt',
      download: '血常规报告.pdf',
    })

    await crossActions.openAttachmentFile({ id: 55, file_name: 'DICOM影像.dcm' })
    await crossActions.downloadAttachmentFile({ id: 55, file_name: 'DICOM影像.dcm' })
    expect(buildMedicalFileViewUrl).toHaveBeenCalledTimes(2)
    expect(buildMedicalFileDownloadUrl).toHaveBeenCalledTimes(2)
  })

  it('DOC-13: useDoctorRecordList scopes queries to auth hospital_id and paginates until exhausted', async () => {
    const auth = useAuthStore()
    auth.setUser({ id: 2, username: 'doc_wang', role: 'doctor', real_name: '王医生', hospital_id: 2 } as unknown as User)

    const page1 = Array.from({ length: 100 }, (_, i) => ({
      id: i + 1,
      record_no: `REC-P1-${i + 1}`,
      hospital_id: 2,
      doctor_id: 2,
      has_access: true,
      status: 'COMPLETED',
    }))
    const page2 = Array.from({ length: 25 }, (_, i) => ({
      id: 101 + i,
      record_no: `REC-P2-${i + 1}`,
      hospital_id: 2,
      doctor_id: 2,
      has_access: true,
      status: 'EXAM_COMPLETED',
    }))
    listRecordsApiMock
      .mockResolvedValueOnce({ code: 200, data: page1 })
      .mockResolvedValueOnce({ code: 200, data: page2 })

    const list = useDoctorRecordList()
    await list.fetchRecords()

    expect(listRecordsApiMock).toHaveBeenCalledTimes(2)
    expect(listRecordsApiMock).toHaveBeenNthCalledWith(1, { hospital_id: 2, page: 1, page_size: 100 })
    expect(listRecordsApiMock).toHaveBeenNthCalledWith(2, { hospital_id: 2, page: 2, page_size: 100 })
    expect(list.records.value).toHaveLength(125)
  })
})
