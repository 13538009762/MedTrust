import { describe, it, expect } from 'vitest'
import fs from 'node:fs'
import path from 'node:path'
import {
  escapeHtml,
  highlightText,
  extractAlertTags,
  parseMedicalExamResult
} from '../medicalReportParser'
import { scanTextForInfections } from '../infectionGuard'

describe('medicalReportParser unit tests', () => {
  it('escapeHtml should escape HTML entities properly', () => {
    expect(escapeHtml('<script>alert("xss")</script>')).toBe(
      '&lt;script&gt;alert(&quot;xss&quot;)&lt;/script&gt;'
    )
    expect(escapeHtml("Tom & Jerry 'cat'")).toBe(
      'Tom &amp; Jerry &#039;cat&#039;'
    )
  })

  it('highlightText should wrap keyword in mark tag safely', () => {
    const raw = '患者出现心肌缺血症状'
    const highlighted = highlightText(raw, '心肌缺血')
    expect(highlighted).toContain('<mark class="med-kw-mark">心肌缺血</mark>')
  })

  it('highlightText should not corrupt HTML entities when searching gt/lt/amp', () => {
    const raw = 'WBC > 10.0, ALT < 40, GGT 升高'
    const highlighted = highlightText(raw, 'gt')
    expect(highlighted).toContain('WBC &gt; 10.0')
    expect(highlighted).toContain('ALT &lt; 40')
    expect(highlighted).toContain('G<mark class="med-kw-mark">GT</mark>')
    expect(highlighted).not.toContain('&<mark')

    const ltHighlighted = highlightText(raw, 'lt')
    expect(ltHighlighted).toContain('A<mark class="med-kw-mark">LT</mark> &lt; 40')
    expect(ltHighlighted).not.toContain('&<mark')
  })

  it('extractAlertTags should identify abnormal danger tags', () => {
    const text = '患者急性心肌梗死合并室性早搏，建议立即急诊救治'
    const result = extractAlertTags(text)
    expect(result.isAbnormal).toBe(true)
    expect(result.tags.length).toBeGreaterThan(0)
    const tagTexts = result.tags.map(t => t.text)
    expect(tagTexts.some(t => t.includes('心梗'))).toBe(true)
    expect(result.tags[0].level).toBe(3)
  })

  it('extractAlertTags should enforce ami word boundary and filter negated findings', () => {
    const res1 = extractAlertTags('Vitamin D 正常，aminotransferase 正常，未见心肌缺血，未见ST-T改变')
    expect(res1.isAbnormal).toBe(false)
    expect(res1.tags.some(t => t.text.includes('心梗'))).toBe(false)
    expect(res1.tags.some(t => t.text.includes('心肌供血不足'))).toBe(false)
    expect(res1.tags.some(t => t.text.includes('ST-T'))).toBe(false)

    const res2 = extractAlertTags('排除心肌梗死，未见磨玻璃结节，但见右肺下叶斑片状炎性渗出')
    expect(res2.isAbnormal).toBe(true)
    expect(res2.tags.some(t => t.text.includes('心梗'))).toBe(false)
    expect(res2.tags.some(t => t.text.includes('结节'))).toBe(false)
    expect(res2.tags.some(t => t.text.includes('炎性渗出'))).toBe(true)

    const res3 = extractAlertTags('拟诊急性 AMI，肌钙蛋白强阳性')
    expect(res3.isAbnormal).toBe(true)
    expect(res3.tags.some(t => t.text === '急性心梗预警')).toBe(true)
  })

  it('parseMedicalExamResult should parse structured report without swallowing subsequent lines', () => {
    const raw = `
【12导联心电图】
检查所见: 窦性心律，HR 78bpm，PR间期0.16s
诊断结论: ST段轻度下移0.05mV，T波倒置
建议: 结合临床随访
• 复查心肌酶谱
    `
    const parsed = parseMedicalExamResult(raw, 'ST段')
    expect(parsed.hasItems).toBe(true)
    expect(parsed.sections.length).toBe(1)
    expect(parsed.sections[0].conclusion).toContain('ST段轻度下移')
    expect(parsed.sections[0].conclusion).not.toContain('复查心肌酶谱')
    expect(parsed.sections[0].conclusion).not.toContain('建议:')
    expect(parsed.sections[0].suggestion).toContain('结合临床随访')
    expect(parsed.sections[0].findings).not.toContain('诊断')
    expect(parsed.sections[0].findings.some(f => f.includes('复查心肌酶谱'))).toBe(true)
    expect(parsed.sections[0].hasKeywordMatch).toBe(true)
  })

  it('parseMedicalExamResult should not misparse EMR headings or access masks as exam sections', () => {
    const emr = '【门诊病历】主诉：发热2天。初步诊断：急性上呼吸道感染。'
    const parsedEmr = parseMedicalExamResult(emr)
    expect(parsedEmr.hasItems).toBe(false)
    expect(parsedEmr.sections).toHaveLength(0)
    expect(parsedEmr.pureSummary).toBe(emr)

    const masked = '【未取得患者授权】'
    const parsedMasked = parseMedicalExamResult(masked)
    expect(parsedMasked.hasItems).toBe(false)
    expect(parsedMasked.pureSummary).toBe(masked)
  })
})

describe('infectionGuard unit tests', () => {
  it('scanTextForInfections should detect high-risk infectious diseases', () => {
    const report = '患者HIV抗体确证试验阳性，合并持续低热与口腔真菌感染'
    const alert = scanTextForInfections(report)
    expect(alert.has_risk).toBe(true)
    expect(alert.diseases.length).toBeGreaterThan(0)
    expect(alert.diseases[0].name).toContain('艾滋病')
  })

  it('scanTextForInfections should return no risk for normal report', () => {
    const report = '常规体检，心肺未见明显异常，腹软无压痛'
    const alert = scanTextForInfections(report)
    expect(alert.has_risk).toBe(false)
    expect(alert.diseases.length).toBe(0)
  })

  it('DD-03 shared 16-case clinical negation golden corpus parity with Go backend', () => {
    const corpusPath = path.resolve(__dirname, '../../../../tests/golden/infection_negation_cases.json')
    const cases: Array<{
      id: string
      description: string
      text: string
      expect_has_risk: boolean
      expect_diseases_contains: string[]
      forbid_diseases_contains: string[]
    }> = JSON.parse(fs.readFileSync(corpusPath, 'utf-8'))

    expect(cases.length).toBeGreaterThanOrEqual(16)

    for (const tc of cases) {
      const alert = scanTextForInfections(tc.text)
      expect(alert.has_risk, `[${tc.id}] ${tc.description}`).toBe(tc.expect_has_risk)
      const names = alert.diseases.map(d => d.name).join(' | ')
      for (const want of tc.expect_diseases_contains) {
        expect(names, `[${tc.id}] expected disease containing "${want}"`).toContain(want)
      }
      for (const forbid of tc.forbid_diseases_contains) {
        expect(names, `[${tc.id}] forbidden false positive "${forbid}"`).not.toContain(forbid)
      }
    }
  })
})
