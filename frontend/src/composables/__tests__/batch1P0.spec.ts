import { describe, it, expect, vi, beforeEach } from 'vitest'
import { ref } from 'vue'
import { createPinia, setActivePinia } from 'pinia'

const {
  getPatientInfectionRisksApiMock,
  elMessageWarningMock,
  elMessageSuccessMock,
} = vi.hoisted(() => ({
  getPatientInfectionRisksApiMock: vi.fn(),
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

vi.mock('@/api', () => ({
  verifyRecordApi: vi.fn(),
  downloadRecordApi: vi.fn(),
  getPatientInfectionRisksApi: getPatientInfectionRisksApiMock,
  logoutApi: vi.fn(),
}))

import { usePrescriptionPresets } from '../usePrescriptionPresets'
import { useCrossAIDiagnostic } from '../useCrossAIDiagnostic'
import { useDoctorRecordActions } from '../useDoctorRecordActions'
import { useAuthStore } from '../../stores/auth'
import type { MedicalRecordRow } from '@/types/clinical'

describe('Batch 1C Frontend P0 regressions', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    setActivePinia(createPinia())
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
    const directForm = ref({ diagnosis: '', etiology: '', treatment_plan: '' })
    const finalForm = ref({ diagnosis: '', etiology: '', treatment_plan: '' })
    const genDirect = vi.fn()
    const genFinal = vi.fn()

    const { fillQuickDirectPreset } = usePrescriptionPresets(directForm, finalForm, genDirect, genFinal)
    fillQuickDirectPreset()

    expect(directForm.value.diagnosis).toContain('高血压')
    expect(genDirect).toHaveBeenCalledTimes(1)
  })

  it('useCrossAIDiagnostic refuses opening when no patient is selected and uses no hardcoded defaults', () => {
    const route = { query: {} } as any
    const results = ref<MedicalRecordRow[]>([])

    const { crossAIDiagnosticVisible, crossTargetPatient, openCrossAIDiagnostic } = useCrossAIDiagnostic(route, results)
    openCrossAIDiagnostic()

    expect(crossAIDiagnosticVisible.value).toBe(false)
    expect(crossTargetPatient.value.id).toBe(0)
    expect(crossTargetPatient.value.real_name).toBe('')
    expect(elMessageWarningMock).toHaveBeenCalled()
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
    expect((previewingRecord.value?.infection_alert as any)?.summary).toBe('PATIENT_B_RISK')
    expect(recA.infection_alert).toBeUndefined()
    expect(recB.infection_alert).toBeUndefined()
  })

  it('auth store strips plaintext medical_key on setUser and clears scoped drafts on clearAuth', () => {
    const auth = useAuthStore()
    auth.setUser({ id: 7, username: 'pat', role: 'patient', real_name: '患者', has_medical_key: true, medical_key: '123456' } as any)
    expect((auth.user as any).medical_key).toBeUndefined()
    expect(sessionStorage.getItem('medtrust_user')).not.toContain('123456')

    sessionStorage.setItem('medtrust_encounter_draft', '{"a":1}')
    sessionStorage.setItem('medtrust_encounter_draft_7', '{"b":2}')
    auth.clearAuth()

    expect(sessionStorage.getItem('medtrust_encounter_draft')).toBeNull()
    expect(sessionStorage.getItem('medtrust_encounter_draft_7')).toBeNull()
  })
})
