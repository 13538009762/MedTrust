import { describe, it, expect } from 'vitest'
import { parseMedicalExamResult } from '../medicalReportParser'
import { hasRealAllergy } from '../emergencyPatientUtils'
import { scanTextForInfections } from '../infectionGuard'

describe('Batch 2 long-running frontend stability fixes', () => {
  it('parseMedicalExamResult returns deterministic section ids without Math.random', () => {
    const sample = '【12导联心电图】窦性心律，心率 76 bpm，未见明显ST段抬高。\n【血常规】白细胞正常。'
    const first = parseMedicalExamResult(sample, '心电图')
    const second = parseMedicalExamResult(sample, '心电图')

    expect(first.hasItems).toBe(true)
    expect(first.sections.length).toBe(second.sections.length)
    expect(first.sections.map((s) => s.id)).toEqual(second.sections.map((s) => s.id))
  })

  it('hasRealAllergy terminates safely on cyclic objects without stack overflow', () => {
    const cyclic: Record<string, unknown> = {}
    cyclic.allergies = cyclic
    expect(hasRealAllergy(cyclic)).toBe(false)
  })

  it('scanTextForInfections handles edge cases without infinite loops', () => {
    const res = scanTextForInfections('')
    expect(res.has_risk).toBe(false)
    expect(res.risk_level).toBe('SAFE')

    const neg = scanTextForInfections('乙肝表面抗原(HBsAg)阴性，HIV阴性')
    expect(neg.has_risk).toBe(false)
  })
})
