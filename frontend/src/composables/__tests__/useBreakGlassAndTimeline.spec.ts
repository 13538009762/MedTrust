import { describe, it, expect, vi, beforeEach } from 'vitest'
import { ref } from 'vue'
import type { MedicalRecordRow } from '@/types/clinical'

const {
  createAccessRequestApiMock,
  getCaptchaApiMock,
  unlockByKeyApiMock,
  applyConsentRequestApiMock,
  breakGlassAccessApiMock,
  getRecordDetailApiMock,
  listRecordsApiMock,
} = vi.hoisted(() => ({
  createAccessRequestApiMock: vi.fn(),
  getCaptchaApiMock: vi.fn(),
  unlockByKeyApiMock: vi.fn(),
  applyConsentRequestApiMock: vi.fn(),
  breakGlassAccessApiMock: vi.fn(),
  getRecordDetailApiMock: vi.fn(),
  listRecordsApiMock: vi.fn(),
}))

vi.mock('element-plus', () => ({
  ElMessage: {
    success: vi.fn(),
    warning: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
  },
  ElNotification: vi.fn(),
}))

vi.mock('@/api', () => ({
  createAccessRequestApi: createAccessRequestApiMock,
  getCaptchaApi: getCaptchaApiMock,
  unlockByKeyApi: unlockByKeyApiMock,
  applyConsentRequestApi: applyConsentRequestApiMock,
  breakGlassAccessApi: breakGlassAccessApiMock,
  getRecordDetailApi: getRecordDetailApiMock,
  listRecordsApi: listRecordsApiMock,
}))

import { useBreakGlassFlow } from '../useBreakGlassFlow'
import { usePatientTimeline } from '../usePatientTimeline'

describe('useBreakGlassFlow safety & re-entrancy tests', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getCaptchaApiMock.mockResolvedValue({ code: 200, data: { captcha_img: 'img', captcha_token: 'tok' } })
  })

  it('does not fabricate fake REQ- numbers when backend omits request_no', async () => {
    createAccessRequestApiMock.mockResolvedValueOnce({
      code: 200,
      data: { allowed: false, decision: 'PENDING_CONFIRM', reason: '需患者确认' },
    })

    const target = ref<MedicalRecordRow | null>(null)
    const flow = useBreakGlassFlow(target, {
      onReleased: vi.fn(),
      onAllowedDirect: vi.fn(),
    })

    await flow.submitAccessRequest({ id: 5, record_no: 'REC-005', patient_id: 9 })
    expect(flow.riskDecisionReqNo.value).toBe('')
    expect(flow.riskDecisionReqNo.value).not.toMatch(/^REQ-/)
  })

  it('guards unlockByKey, submitConsentRequest, and submitBreakGlass against concurrent double submit', async () => {
    let resolveUnlock!: (v: { code: number; data: { record: { id: number } } }) => void
    let resolveConsent!: (v: { code: number; data: { request_no: string } }) => void
    let resolveBG!: (v: { code: number; data: { event: { event_no: string }; record: { id: number } } }) => void
    unlockByKeyApiMock.mockImplementationOnce(() => new Promise((r) => { resolveUnlock = r }))
    applyConsentRequestApiMock.mockImplementationOnce(() => new Promise((r) => { resolveConsent = r }))
    breakGlassAccessApiMock.mockImplementationOnce(() => new Promise((r) => { resolveBG = r }))

    const target = ref<MedicalRecordRow | null>({ id: 12, record_no: 'REC-012', patient_id: 3, patient_name: '张三' })
    const flow = useBreakGlassFlow(target, {
      onReleased: vi.fn(),
      onAllowedDirect: vi.fn(),
    })

    // Key unlock re-entrancy
    flow.patientKey.value = 'secret-key'
    flow.unlockCaptchaAnswer.value = '42'
    const u1 = flow.handleUnlockByKey()
    const u2 = flow.handleUnlockByKey()
    expect(unlockByKeyApiMock).toHaveBeenCalledTimes(1)
    resolveUnlock({ code: 200, data: { record: { id: 12 } } })
    await Promise.all([u1, u2])

    // Consent apply re-entrancy
    const c1 = flow.submitConsentRequest()
    const c2 = flow.submitConsentRequest()
    expect(applyConsentRequestApiMock).toHaveBeenCalledTimes(1)
    resolveConsent({ code: 200, data: { request_no: 'AR-001' } })
    await Promise.all([c1, c2])

    // Break-Glass re-entrancy
    flow.bgForm.value.description = '患者突发意识丧失伴严重低氧，需紧急调阅外院既往病史'
    flow.bgForm.value.doctor_confirmed = true
    const b1 = flow.submitBreakGlass()
    const b2 = flow.submitBreakGlass()
    expect(breakGlassAccessApiMock).toHaveBeenCalledTimes(1)
    resolveBG({ code: 200, data: { event: { event_no: 'EMG-001' }, record: { id: 12 } } })
    await Promise.all([b1, b2])
  })

  it('DOC-10: sends precheck_only=true, preserves PENDING_CONFIRM/CONSENT on 403, and sends patient_id+record_id=0 for ALL scope', async () => {
    createAccessRequestApiMock.mockRejectedValueOnce({
      code: 403,
      message: '检测到中风险操作，等待患者在线确认二次授权',
      data: {
        allowed: false,
        decision: 'PENDING_CONFIRM',
        risk_evaluation: { level: 'MEDIUM', total_score: 45, factors: [] },
      },
    })

    const target = ref<MedicalRecordRow | null>(null)
    const flow = useBreakGlassFlow(target, {
      onReleased: vi.fn(),
      onAllowedDirect: vi.fn(),
    })

    await flow.submitAccessRequest({ id: 77, record_no: 'REC-077', patient_id: 9, patient_name: '张三' })

    expect(createAccessRequestApiMock).toHaveBeenCalledWith(
      expect.objectContaining({
        patient_id: 9,
        record_id: 77,
        precheck_only: true,
      })
    )
    expect(flow.riskDecisionState.value).toBe('PENDING_CONFIRM')
    expect(flow.accessChannel.value).toBe('PATIENT_KEY')
    expect(flow.breakGlassVisible.value).toBe(true)

    // Scope ALL must send patient_id and record_id: 0 so backend keeps scope_type='ALL'
    applyConsentRequestApiMock.mockResolvedValueOnce({ code: 200, data: { request_no: 'REQ-ALL-1' } })
    flow.consentForm.value.scope_type = 'ALL'
    flow.consentForm.value.days = 14
    await flow.submitConsentRequest()

    expect(applyConsentRequestApiMock).toHaveBeenCalledWith(
      expect.objectContaining({
        patient_id: 9,
        record_id: 0,
        scope_type: 'ALL',
        days: 14,
      })
    )
  })
})

describe('usePatientTimeline silent mode, error, and hasMore tests', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('passes { silent: true } to listRecordsApi and exposes hasMore and timelineError', async () => {
    const twoRecords: MedicalRecordRow[] = [
      { id: 1, record_no: 'R1' },
      { id: 2, record_no: 'R2' },
    ]
    listRecordsApiMock.mockResolvedValueOnce({ code: 200, data: twoRecords })

    const tl = usePatientTimeline(2)
    await tl.loadTimeline(42)

    expect(listRecordsApiMock).toHaveBeenCalledWith(
      { patient_id: 42, page: 1, page_size: 2 },
      { silent: true }
    )
    expect(tl.timelineRecords.value).toHaveLength(2)
    expect(tl.hasMore.value).toBe(true)
    expect(tl.timelineError.value).toBe('')

    listRecordsApiMock.mockRejectedValueOnce(new Error('时间线服务暂不可用'))
    await tl.loadTimeline(42)
    expect(tl.timelineRecords.value).toEqual([])
    expect(tl.hasMore.value).toBe(false)
    expect(tl.timelineError.value).toContain('时间线服务暂不可用')
  })
})
