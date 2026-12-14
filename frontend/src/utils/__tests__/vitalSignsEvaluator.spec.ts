import { describe, it, expect } from 'vitest'
import {
  evaluateTemperature,
  evaluateBloodPressure,
  evaluateHeartRate,
  evaluateSpo2,
  evaluateVitalSummaryTags,
} from '../vitalSignsEvaluator'

describe('vitalSignsEvaluator clinical safety tests', () => {
  it('flags hypertensive crisis and shock as critical instead of normal', () => {
    expect(evaluateBloodPressure('185/115').level).toBe('critical')
    expect(evaluateBloodPressure('80/50').level).toBe('critical')
    expect(evaluateBloodPressure('145/92').level).toBe('elevated')
    expect(evaluateBloodPressure('120/78').level).toBe('normal')
    expect(evaluateBloodPressure('').level).toBe('unknown')
  })

  it('evaluates temperature, heart rate, and SpO2 thresholds accurately', () => {
    expect(evaluateTemperature('39.5').level).toBe('critical')
    expect(evaluateTemperature('37.8').level).toBe('elevated')
    expect(evaluateTemperature('36.5').level).toBe('normal')
    expect(evaluateTemperature('').level).toBe('unknown')

    expect(evaluateHeartRate('138').level).toBe('critical')
    expect(evaluateHeartRate('52').level).toBe('elevated')
    expect(evaluateHeartRate('76').level).toBe('normal')

    expect(evaluateSpo2('86').level).toBe('critical')
    expect(evaluateSpo2('92').level).toBe('elevated')
    expect(evaluateSpo2('98').level).toBe('normal')
  })

  it('returns empty tags for missing vitals and dynamic tags for parsed emergency vitals', () => {
    expect(evaluateVitalSummaryTags('')).toEqual([])
    const tags = evaluateVitalSummaryTags('BP: 185/115 mmHg, HR: 132 bpm, SpO2: 88%, T: 39.2℃')
    expect(tags.every((t) => t.level === 'critical')).toBe(true)
    expect(tags.length).toBe(4)
  })

  it('rejects physiologically impossible vital values as unknown', () => {
    expect(evaluateSpo2('980%').level).toBe('unknown')
    expect(evaluateSpo2('15%').level).toBe('unknown')
    expect(evaluateTemperature('50').level).toBe('unknown')
    expect(evaluateTemperature('20').level).toBe('unknown')
    expect(evaluateHeartRate('0').level).toBe('unknown')
    expect(evaluateHeartRate('350').level).toBe('unknown')
    expect(evaluateBloodPressure('80/120').level).toBe('unknown')
    expect(evaluateBloodPressure('400/90').level).toBe('unknown')
  })

  it('classifies isolated systolic hypertension (165/55) as elevated rather than hypotension', () => {
    const res = evaluateBloodPressure('165/55')
    expect(res.level).toBe('elevated')
    expect(res.label).not.toContain('低血压')
    expect(res.label).toContain('单纯收缩期')
  })

  it('parses vitals separated by pipe, Chinese pause mark, and pulse keyword', () => {
    const tags = evaluateVitalSummaryTags('血压：125/78 | 脉搏：76、血氧：98% | 体温：36.6℃')
    expect(tags).toHaveLength(4)
    expect(tags.every((t) => t.level === 'normal')).toBe(true)
  })
})
