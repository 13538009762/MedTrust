import { describe, it, expect, vi, beforeEach } from 'vitest'
import { ref } from 'vue'
import type { MedicalRecordRow } from '@/types/clinical'
import type { RouteLocationNormalizedLoaded } from 'vue-router'

const {
  downloadRecordApiMock,
  listRecordsApiMock,
  getRecordDetailApiMock,
  getPatientInfectionRisksApiMock,
  breakGlassAccessApiMock,
  elMessageErrorMock,
  elMessageWarningMock,
} = vi.hoisted(() => ({
  downloadRecordApiMock: vi.fn(),
  listRecordsApiMock: vi.fn(),
  getRecordDetailApiMock: vi.fn(),
  getPatientInfectionRisksApiMock: vi.fn(),
  breakGlassAccessApiMock: vi.fn(),
  elMessageErrorMock: vi.fn(),
  elMessageWarningMock: vi.fn(),
}))

vi.mock('element-plus', () => ({
  ElMessage: {
    success: vi.fn(),
    warning: elMessageWarningMock,
    error: elMessageErrorMock,
    info: vi.fn(),
  },
  ElNotification: vi.fn(),
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn() }),
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: { id: 10, hospital_id: 1, role: 'doctor', real_name: '测试医生' },
    token: 'tok',
  }),
}))

vi.mock('@/utils/secureFileUrl', () => ({
  buildMedicalFileViewUrl: vi.fn(),
  buildMedicalFileDownloadUrl: vi.fn(),
  buildSecureFileUrl: vi.fn(),
}))

vi.mock('@/api', () => ({
  downloadRecordApi: downloadRecordApiMock,
  listRecordsApi: listRecordsApiMock,
  getRecordDetailApi: getRecordDetailApiMock,
  getPatientInfectionRisksApi: getPatientInfectionRisksApiMock,
  breakGlassAccessApi: breakGlassAccessApiMock,
  createAccessRequestApi: vi.fn(),
  getCaptchaApi: vi.fn().mockResolvedValue({ code: 200, data: { captcha_img: '', captcha_token: '' } }),
  unlockByKeyApi: vi.fn(),
  applyConsentRequestApi: vi.fn(),
  verifyRecordApi: vi.fn(),
}))

import { useCrossRecordFilters } from '../useCrossRecordFilters'
import { useRecordFileActions } from '../useRecordFileActions'
import { useDoctorRecordActions } from '../useDoctorRecordActions'
import { useDoctorRecordList } from '../useDoctorRecordList'
import { useCrossAIDiagnostic } from '../useCrossAIDiagnostic'
import { useBreakGlassFlow } from '../useBreakGlassFlow'

describe('P2-Batch 2 doctor & tech polish regression tests', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('DOC-14: useCrossRecordFilters prioritizes has_access and excludes unauthorized placeholder from EXAM_ONLY', () => {
    const records = ref<MedicalRecordRow[]>([
      {
        id: 1,
        record_no: 'R1',
        patient_id: 100,
        hospital_id: 1,
        doctor_id: 99,
        has_access: false,
        need_exam: false,
        exam_items: '【未取得患者授权】',
        exam_result: '【未取得患者授权】',
      },
      {
        id: 2,
        record_no: 'R2',
        patient_id: 100,
        hospital_id: 2,
        doctor_id: 88,
        has_access: true,
        access_type: 'AUTHORIZED',
        need_exam: true,
        exam_items: '血常规',
      },
    ])
    const route = { params: {}, query: {} } as unknown as RouteLocationNormalizedLoaded
    const filters = useCrossRecordFilters(
      records,
      () => ({ isAnyAbnormal: false, summaryTags: [], sections: [], hasItems: false, hasKeywordMatch: false }),
      ref(''),
      route
    )

    filters.quickClassifyMode.value = 'ACCESSIBLE'
    expect(filters.filteredResults.value.map((r) => r.id)).toEqual([2])

    filters.quickClassifyMode.value = 'NEED_AUTH'
    expect(filters.filteredResults.value.map((r) => r.id)).toEqual([1])

    filters.quickClassifyMode.value = 'EXAM_ONLY'
    expect(filters.filteredResults.value.map((r) => r.id)).toEqual([2])
  })

  it('DOC-15: useBreakGlassFlow enforces 15-character trimmed description threshold', async () => {
    const target = ref<MedicalRecordRow | null>({ id: 9, record_no: 'R9', patient_id: 1 })
    const flow = useBreakGlassFlow(target, { onReleased: vi.fn(), onAllowedDirect: vi.fn() })
    flow.bgForm.value.doctor_confirmed = true
    flow.bgForm.value.description = '患者急性中毒神志不清亟需调档' // 14 chars
    await flow.submitBreakGlass()
    expect(breakGlassAccessApiMock).not.toHaveBeenCalled()
    expect(elMessageWarningMock).toHaveBeenCalled()
  })

  it('DOC-16: downloadRecordFile never opens raw JSON URL tab on 409 tampered failure', async () => {
    const openSpy = vi.fn(() => null)
    vi.stubGlobal('window', { open: openSpy })
    const errBlob = new Blob([JSON.stringify({ message: '检测到病历已篡改，下载被拦截' })], { type: 'application/json' })
    downloadRecordApiMock.mockRejectedValue({ response: { status: 409, data: errBlob } })

    const rec = ref<MedicalRecordRow | null>({ id: 7, record_no: 'R7', patient_id: 1 })
    const crossActions = useRecordFileActions(rec)
    const localActions = useDoctorRecordActions(rec)

    crossActions.downloadRecordFile(7)
    localActions.downloadRecordFile(7)
    await new Promise((r) => setTimeout(r, 30))

    expect(openSpy).not.toHaveBeenCalled()
    expect(elMessageErrorMock).toHaveBeenCalledTimes(2)
    expect(elMessageErrorMock).toHaveBeenCalledWith('检测到病历已篡改，下载被拦截')
    vi.unstubAllGlobals()
  })

  it('DOC-16: useDoctorRecordList does not coerce non-archived record with diagnosis to COMPLETED', async () => {
    listRecordsApiMock.mockResolvedValueOnce({
      code: 200,
      data: [
        {
          id: 50,
          record_no: 'R50',
          patient_id: 1,
          status: 'EXAM_COMPLETED',
          need_exam: false,
          diagnosis: '待最终归档诊断',
          has_access: true,
        },
      ],
    })
    const list = useDoctorRecordList()
    await list.fetchRecords()
    expect(list.records.value[0]?.status).toBe('EXAM_COMPLETED')
  })

  it('DOC-16: useCrossAIDiagnostic never assigns id_card to user_no', () => {
    const route = {
      query: { patient_id: '7', patient_name: '张三', id_card: '110101199001011234' },
    } as unknown as RouteLocationNormalizedLoaded
    const rows = ref<MedicalRecordRow[]>([
      { id: 1, record_no: 'R1', patient_id: 7, patient_id_card: '110101199001011234' },
    ])
    const ai = useCrossAIDiagnostic(route, rows)
    ai.openCrossAIDiagnostic()
    expect(ai.crossTargetPatient.value.user_no).not.toContain('110101')
    expect(ai.crossTargetPatient.value.user_no).toBe('PAT-7')
  })
})
