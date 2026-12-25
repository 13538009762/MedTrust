import { describe, it, expect, vi, beforeEach } from 'vitest'
import { ref } from 'vue'

const {
  createInitialEncounterApiMock,
  completeEncounterFinalApiMock,
  getPatientInfectionRisksApiMock,
  listPatientsApiMock,
  loadTimelineMock,
  resetTimelineMock,
  elMessageSuccessMock,
} = vi.hoisted(() => ({
  createInitialEncounterApiMock: vi.fn(),
  completeEncounterFinalApiMock: vi.fn(),
  getPatientInfectionRisksApiMock: vi.fn(),
  listPatientsApiMock: vi.fn(),
  loadTimelineMock: vi.fn(),
  resetTimelineMock: vi.fn(),
  elMessageSuccessMock: vi.fn(),
}))

vi.mock('element-plus', () => ({
  ElMessage: {
    success: elMessageSuccessMock,
    info: vi.fn(),
    warning: vi.fn(),
    error: vi.fn(),
  },
  ElMessageBox: {
    confirm: vi.fn(),
    alert: vi.fn(),
  },
}))

vi.mock('../../api', () => ({
  createInitialEncounterApi: createInitialEncounterApiMock,
  completeEncounterFinalApi: completeEncounterFinalApiMock,
  getPatientInfectionRisksApi: getPatientInfectionRisksApiMock,
  listPatientsApi: listPatientsApiMock,
}))

vi.mock('../usePatientTimeline', () => ({
  usePatientTimeline: () => ({
    timelineRecords: ref([]),
    timelineLoading: ref(false),
    loadTimeline: loadTimelineMock,
    resetTimeline: resetTimelineMock,
  }),
}))

vi.mock('../../stores/auth', () => ({
  onAuthCleared: () => () => {},
  useAuthStore: () => ({
    user: {
      id: 1,
      real_name: '李建国',
      hospital_name: '第一人民医院',
      department_name: '心血管内科',
    },
    token: 'test-token',
  }),
}))

import { useEncounterWorkflow } from '../useEncounterWorkflow'
import type { InfectionAlert, MedicalRecordRow } from '@/types/clinical'

describe('useEncounterWorkflow patient selection regression tests', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    const mem = new Map<string, string>()
    vi.stubGlobal('sessionStorage', {
      getItem: (k: string) => mem.get(k) ?? null,
      setItem: (k: string, v: string) => mem.set(k, v),
      removeItem: (k: string) => mem.delete(k),
      clear: () => mem.clear(),
    })
  })

  it('sets initForm.patient_id when selecting a patient via search dropdown', async () => {
    getPatientInfectionRisksApiMock.mockResolvedValue({
      code: 200,
      data: { has_risk: true, summary: 'HIV' },
    })

    const wf = useEncounterWorkflow({
      setView: vi.fn(),
      refreshRecords: vi.fn(),
    })
    wf.patientList.value = [
      { id: 26, user_no: 'PAT_0009', real_name: '周华强', username: 'pat_zhouhq' },
    ]

    expect(wf.initForm.value.patient_id).toBeUndefined()

    await wf.onPatientSelect(26)

    expect(wf.initForm.value.patient_id).toBe(26)
    expect(wf.selectedPatientInfo.value?.real_name).toBe('周华强')
    expect(wf.selectedPatientInfectionAlert.value).toEqual({ has_risk: true, summary: 'HIV' })
    expect(loadTimelineMock).toHaveBeenCalledWith(26)
  })

  it('clears initForm.patient_id and infection state when patient selection is cleared', async () => {
    getPatientInfectionRisksApiMock.mockResolvedValue({
      code: 200,
      data: { has_risk: false },
    })

    const wf = useEncounterWorkflow({
      setView: vi.fn(),
      refreshRecords: vi.fn(),
    })
    wf.patientList.value = [
      { id: 4, user_no: 'PAT_0001', real_name: '张三', username: 'pat_zhang' },
    ]

    await wf.onPatientSelect(4)
    expect(wf.initForm.value.patient_id).toBe(4)

    await wf.onPatientSelect(undefined)
    expect(wf.initForm.value.patient_id).toBeUndefined()
    expect(wf.selectedPatientInfo.value).toBeNull()
    expect(wf.selectedPatientInfectionAlert.value).toBeNull()
    expect(resetTimelineMock).toHaveBeenCalled()
  })

  it('ignores stale infection risk response if doctor switches/clears patient mid-flight', async () => {
    let resolveRisk!: (val: { code: number; data: { has_risk: boolean; summary?: string } }) => void
    getPatientInfectionRisksApiMock.mockImplementation(
      () =>
        new Promise((resolve) => {
          resolveRisk = resolve
        })
    )

    const wf = useEncounterWorkflow({
      setView: vi.fn(),
      refreshRecords: vi.fn(),
    })
    wf.patientList.value = [
      { id: 26, user_no: 'PAT_0009', real_name: '周华强', username: 'pat_zhouhq' },
    ]

    const pendingSelect = wf.onPatientSelect(26)
    wf.changeSelectedPatient()
    resolveRisk({ code: 200, data: { has_risk: true, summary: 'HIV' } })
    await pendingSelect

    expect(wf.initForm.value.patient_id).toBeUndefined()
    expect(wf.selectedPatientInfectionAlert.value).toBeNull()
  })

  it('does not auto-fill fake symptoms on select and resets clinical fields when switching patients', async () => {
    getPatientInfectionRisksApiMock.mockResolvedValue({
      code: 200,
      data: { has_risk: false },
    })

    const wf = useEncounterWorkflow({
      setView: vi.fn(),
      refreshRecords: vi.fn(),
    })
    wf.patientList.value = [
      { id: 4, user_no: 'PAT_0001', real_name: '张三', username: 'pat_zhang' },
      { id: 5, user_no: 'PAT_0002', real_name: '李四', username: 'pat_li' },
    ]

    await wf.onPatientSelect(4)
    expect(wf.initForm.value.chief_complaint).toBe('')
    expect(wf.directForm.value.diagnosis).toBe('')

    wf.initForm.value.chief_complaint = '患者A专属主诉'
    wf.directForm.value.diagnosis = '患者A专属确诊'
    wf.vitals.value.blood_pressure = '150/95'

    wf.changeSelectedPatient()
    expect(wf.initForm.value.chief_complaint).toBe('')
    expect(wf.directForm.value.diagnosis).toBe('')
    expect(wf.vitals.value.blood_pressure).toBe('')
  })

  it('regenerates final SOAP with latest diagnosis and treatment plan on submit unless manually edited', async () => {
    completeEncounterFinalApiMock.mockResolvedValue({ code: 200, data: {} })
    const wf = useEncounterWorkflow({
      setView: vi.fn(),
      refreshRecords: vi.fn(),
    })

    await wf.openFinalDialog({
      id: 88,
      record_no: 'REC-88',
      patient_id: 26,
      patient_name: '周华强',
      department_name: '心内科',
      encounter_type: 'OUTPATIENT',
      initial_diagnosis: '胸痛待查',
      infection_alert: { has_risk: false } as unknown as InfectionAlert,
    })

    // Doctor updates final diagnosis & treatment plan after modal opened without manually editing SOAP
    wf.finalForm.value.diagnosis = '急性非ST段抬高型心肌梗死'
    wf.finalForm.value.treatment_plan = '双联抗血小板并转入CCU监护'
    await wf.submitFinalEncounter()

    expect(completeEncounterFinalApiMock).toHaveBeenCalledTimes(1)
    const payload = completeEncounterFinalApiMock.mock.calls[0][1]
    expect(payload.soap_content).toContain('急性非ST段抬高型心肌梗死')
    expect(payload.soap_content).toContain('双联抗血小板并转入CCU监护')

    // If doctor manually edits SOAP, preserve manual text
    completeEncounterFinalApiMock.mockClear()
    await wf.openFinalDialog({
      id: 89,
      record_no: 'REC-89',
      patient_id: 26,
      patient_name: '周华强',
      department_name: '心内科',
      encounter_type: 'OUTPATIENT',
      initial_diagnosis: '高血压',
      infection_alert: { has_risk: false } as unknown as InfectionAlert,
    })
    wf.finalForm.value.soap_content = '医生手动审定完整自定义SOAP病历正文'
    wf.finalForm.value.diagnosis = '原发性高血压2级'
    await wf.submitFinalEncounter()
    expect(completeEncounterFinalApiMock.mock.calls[0][1].soap_content).toBe('医生手动审定完整自定义SOAP病历正文')
  })

  it('preserves existing CRITICAL infection alert when risk API fails transiently', async () => {
    getPatientInfectionRisksApiMock.mockRejectedValueOnce(new Error('network timeout'))
    const wf = useEncounterWorkflow({
      setView: vi.fn(),
      refreshRecords: vi.fn(),
    })
    const criticalAlert = {
      has_risk: true,
      risk_level: 'CRITICAL',
      summary: '艾滋病 (HIV)',
    } as unknown as InfectionAlert
    wf.patientList.value = [
      { id: 26, user_no: 'PAT_0009', real_name: '周华强', username: 'pat_zhouhq', infection_alert: criticalAlert },
    ]

    await wf.onPatientSelect(26)
    expect(wf.selectedPatientInfectionAlert.value).toEqual(criticalAlert)
  })

  it('clears previous vitals on startNewBlankEncounter, enforces submit re-entrancy guard, and expires drafts after 30 minutes', async () => {
    let resolveSubmit!: (v: { code: number; data: Record<string, never> }) => void
    createInitialEncounterApiMock.mockImplementationOnce(
      () => new Promise((resolve) => { resolveSubmit = resolve })
    )

    const wf = useEncounterWorkflow({
      setView: vi.fn(),
      refreshRecords: vi.fn(),
    })

    // Previous patient vitals must not leak into a new blank encounter
    wf.vitals.value = { temperature: '39.8', blood_pressure: '190/120', heart_rate: '140', spo2: '88' }
    wf.startNewBlankEncounter()
    expect(wf.vitals.value).toEqual({ temperature: '', blood_pressure: '', heart_rate: '', spo2: '' })

    // Direct encounter regenerates SOAP with latest form data and blocks concurrent double submit
    wf.initForm.value.patient_id = 4
    wf.directForm.value.diagnosis = '急性支气管炎'
    wf.generateDirectSOAP()
    wf.directForm.value.diagnosis = '社区获得性肺炎'
    wf.directForm.value.treatment_plan = '规范抗感染并随访胸片'

    const p1 = wf.submitDirectEncounter()
    const p2 = wf.submitDirectEncounter()
    expect(createInitialEncounterApiMock).toHaveBeenCalledTimes(1)
    expect(createInitialEncounterApiMock.mock.calls[0][0].soap_content).toContain('社区获得性肺炎')
    expect(createInitialEncounterApiMock.mock.calls[0][0].soap_content).toContain('规范抗感染并随访胸片')
    resolveSubmit({ code: 200, data: {} })
    await Promise.all([p1, p2])

    // Draft older than 30 minutes must be treated as expired and cleared
    sessionStorage.setItem(
      'medtrust_encounter_draft_1',
      JSON.stringify({
        selectedPatientInfo: { id: 4, real_name: '张三' },
        timestamp: Date.now() - 31 * 60 * 1000,
      })
    )
    wf.updateDraftState()
    expect(wf.hasSavedDraft.value).toBe(false)
    expect(wf.checkAndRestoreDraft(true)).toBe(false)
  })

  it('DOC-07: isolates finalForm drafts across multiple patients and clears draft & notifies close on submit', async () => {
    completeEncounterFinalApiMock.mockResolvedValue({ code: 200, data: {} })
    const onFinalSubmitted = vi.fn()
    const wf = useEncounterWorkflow({
      setView: vi.fn(),
      refreshRecords: vi.fn(),
      onFinalSubmitted,
    })

    const recA: MedicalRecordRow = {
      id: 201,
      record_no: 'REC-201',
      patient_id: 11,
      patient_name: '患者甲',
      department_name: '心内科',
      encounter_type: 'OUTPATIENT',
      initial_diagnosis: '甲初诊',
      infection_alert: { has_risk: false, risk_level: 'SAFE', summary: '' },
    }
    const recB: MedicalRecordRow = {
      id: 202,
      record_no: 'REC-202',
      patient_id: 12,
      patient_name: '患者乙',
      department_name: '呼吸科',
      encounter_type: 'OUTPATIENT',
      initial_diagnosis: '乙初诊',
      infection_alert: { has_risk: false, risk_level: 'SAFE', summary: '' },
    }

    // 1. Open Patient A final dialog and edit diagnosis & custom SOAP
    await wf.openFinalDialog(recA)
    wf.finalForm.value.diagnosis = '患者甲最终诊断'
    wf.finalForm.value.treatment_plan = '患者甲处方方案'
    wf.finalForm.value.soap_content = '患者甲手动自定义SOAP'

    // 2. Open Patient B final dialog and edit differently
    await wf.openFinalDialog(recB)
    expect(wf.finalForm.value.diagnosis).toBe('乙初诊')
    wf.finalForm.value.diagnosis = '患者乙最终诊断'
    wf.finalForm.value.treatment_plan = '患者乙处方方案'

    // 3. Switch back to Patient A tab -> must restore Patient A's exact draft and manual SOAP
    wf.switchFinalRecord(recA)
    expect(wf.activeRecordForFinal.value?.id).toBe(201)
    expect(wf.finalForm.value.diagnosis).toBe('患者甲最终诊断')
    expect(wf.finalForm.value.treatment_plan).toBe('患者甲处方方案')
    expect(wf.finalForm.value.soap_content).toBe('患者甲手动自定义SOAP')

    // 4. Switch back to Patient B -> must restore Patient B's draft without cross-contamination
    wf.switchFinalRecord(recB)
    expect(wf.activeRecordForFinal.value?.id).toBe(202)
    expect(wf.finalForm.value.diagnosis).toBe('患者乙最终诊断')
    expect(wf.finalForm.value.treatment_plan).toBe('患者乙处方方案')

    // 5. Submit Patient A -> preserves Patient A manual SOAP, invokes onFinalSubmitted(201), and clears active final state
    wf.switchFinalRecord(recA)
    await wf.submitFinalEncounter()
    expect(completeEncounterFinalApiMock).toHaveBeenCalledWith(
      201,
      expect.objectContaining({
        record_id: 201,
        diagnosis: '患者甲最终诊断',
        soap_content: '患者甲手动自定义SOAP',
      })
    )
    expect(onFinalSubmitted).toHaveBeenCalledWith(201)
    expect(wf.activeRecordForFinal.value).toBeNull()
    expect(wf.finalForm.value.diagnosis).toBe('')
  })

  it('Batch 1: outputs 未录入 instead of false 生命体征平稳 when vital_signs is missing in generated SOAP', async () => {
    const wf = useEncounterWorkflow({
      setView: vi.fn(),
      refreshRecords: vi.fn(),
    })

    await wf.openFinalDialog({
      id: 301,
      record_no: 'REC-301',
      patient_id: 26,
      patient_name: '周华强',
      department_name: '心内科',
      encounter_type: 'OUTPATIENT',
      initial_diagnosis: '胸痛待查',
      vital_signs: '',
      infection_alert: { has_risk: false } as unknown as InfectionAlert,
    })

    wf.generateSOAPRecord()
    expect(wf.finalForm.value.soap_content).toContain('查体生命体征：未录入')
    expect(wf.finalForm.value.soap_content).not.toContain('生命体征平稳')
  })
})
