import { describe, it, expect } from 'vitest'
import {
  formatFileSize,
  formatEncounterType,
  formatTime,
  formatPatientName,
  formatTxId,
  cleanClinicalText,
  getRiskScoreText,
  getRiskRulesTooltip,
  cleanDurationText,
  formatOnsetTime,
  getDisplayEtiology,
  maskIDCard,
  getBarcodeData,
  formatHospName,
  setHospitalNameDirectory,
  clearHospitalNameDirectory,
} from '../recordFormatters'

describe('recordFormatters unit tests', () => {
  it('formatFileSize should format bytes accurately including 0 B and missing values', () => {
    expect(formatFileSize()).toBe('未知大小')
    expect(formatFileSize(0)).toBe('0 B')
    expect(formatFileSize(500)).toBe('500 B')
    expect(formatFileSize(2048)).toBe('2.0 KB')
    expect(formatFileSize(2097152)).toBe('2.00 MB')
  })

  it('formatEncounterType should map encounter types', () => {
    expect(formatEncounterType('OUTPATIENT')).toBe('普通门诊')
    expect(formatEncounterType('EMERGENCY')).toBe('急诊救治')
    expect(formatEncounterType('INPATIENT')).toBe('住院就诊')
    expect(formatEncounterType()).toBe('门诊')
  })

  it('formatTime should format ISO time string to local time', () => {
    expect(formatTime()).toBe('-')
    const utcIso = '2026-05-01T14:30:00Z'
    const d = new Date(utcIso)
    const expectedLocal = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
    expect(formatTime(utcIso)).toBe(expectedLocal)
    expect(formatTime('2026-05-01 14:30:00')).toBe('2026-05-01 14:30')
  })

  it('formatPatientName should use patient_id and never confuse record id with patient id', () => {
    expect(formatPatientName()).toBe('未登记患者')
    expect(formatPatientName({ patient_id: 42 })).toBe('患者#42')
    expect(formatPatientName({ patient_name: '患者', id: 7 })).toBe('未登记患者')
    expect(formatPatientName({ patient_name: '患者', patient_id: 42, id: 7 })).toBe('患者#42')
    expect(formatPatientName({ patient_name: '王明' })).toBe('王明')
  })

  it('formatTxId should strip 0x prefix', () => {
    expect(formatTxId()).toBe('-')
    expect(formatTxId('0x123abc')).toBe('123abc')
    expect(formatTxId('456def')).toBe('456def')
  })

  it('cleanClinicalText should clean redundant words', () => {
    expect(cleanClinicalText('持续持续发热')).toBe('持续发热')
    expect(cleanClinicalText('持续时间约 持续2天')).toBe('持续约 2天')
  })

  it('getRiskScoreText should map risk scores', () => {
    expect(getRiskScoreText(75)).toBe('高风险需二次确认')
    expect(getRiskScoreText(45)).toBe('中风险需核准')
    expect(getRiskScoreText(10)).toBe('低风险常规调阅')
  })

  it('getRiskRulesTooltip should return detailed or inferred rules', () => {
    expect(getRiskRulesTooltip({ risk_detail: 'custom detail' })).toContain('custom detail')
    expect(getRiskRulesTooltip({ risk_score: 70 })).toContain('高频访问预警')
    expect(getRiskRulesTooltip({ risk_score: 40 })).toContain('跨合作机构调阅')
    expect(getRiskRulesTooltip({ risk_score: 15 })).toContain('同院经治医生随访')
  })

  it('cleanDurationText should clean prefix labels', () => {
    expect(cleanDurationText('持续时间：3天')).toBe('3天')
    expect(cleanDurationText('病程: 1周')).toBe('1周')
    expect(cleanDurationText()).toBe('发作性')
  })

  it('formatOnsetTime should format onset timestamp', () => {
    expect(formatOnsetTime()).toBe('接诊前')
    expect(formatOnsetTime('2026-05-01T10:00:00')).toBe('2026-05-01 10:00:00')
  })

  it('getDisplayEtiology should not fabricate bacterial or lab hallucinations when etiology is empty', () => {
    expect(getDisplayEtiology({ etiology: '明确外伤' })).toBe('明确外伤')
    const hbvEtiology = getDisplayEtiology({ diagnosis: '慢性乙型病毒性肝炎', etiology: '' })
    expect(hbvEtiology).not.toContain('急性细菌性感染')
    expect(hbvEtiology).not.toContain('白细胞')
    expect(hbvEtiology).toBe('未登记具体病因/待临床补充')
    expect(getDisplayEtiology({ diagnosis: '慢性浅表性胃炎' })).toBe('未登记具体病因/待临床补充')
    expect(getDisplayEtiology()).toBe('未登记具体病因/待临床补充')
  })

  it('maskIDCard should mask short and standard ID cards without leaking plaintext', () => {
    expect(maskIDCard()).toBe('已脱敏保护')
    expect(maskIDCard('110101198805122315')).toBe('110101********2315')
    const short8 = maskIDCard('A1234567')
    expect(short8).toContain('*')
    expect(short8).not.toBe('A1234567')
    expect(short8).not.toContain('12345')
    const short6 = maskIDCard('A12345')
    expect(short6).toContain('*')
    expect(short6).not.toBe('A12345')
  })

  it('getBarcodeData should return valid SVG bars and total width', () => {
    const res = getBarcodeData('REC202609001')
    expect(res.bars.length).toBeGreaterThan(0)
    expect(res.totalWidth).toBeGreaterThan(0)
  })

  it('formatHospName should use dynamic directory and never hardcode hospital 1/2/3', () => {
    clearHospitalNameDirectory()
    expect(formatHospName(1)).toBe('医疗机构 #1')
    expect(formatHospName(99)).toBe('医疗机构 #99')
    expect(formatHospName(undefined)).toBe('未登记医疗机构')
    expect(formatHospName(1, '显式传入医院')).toBe('显式传入医院')

    setHospitalNameDirectory([
      { id: 1, name: '更名后的总院' },
      { id: 4, name: '市第四人民医院' },
    ])
    expect(formatHospName(1)).toBe('更名后的总院')
    expect(formatHospName(4)).toBe('市第四人民医院')
    expect(formatHospName(5)).toBe('医疗机构 #5')
    clearHospitalNameDirectory()
  })
})
