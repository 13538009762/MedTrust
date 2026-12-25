import { describe, it, expect } from 'vitest'
import {
  hasRealAllergy,
  formatProtectionLevel,
  formatInfectionSummary,
  resolveEmergencyInfectionViewModel,
  normalizeClinicalValue,
  resolveBloodTypeState,
  resolveAllergyState,
  resolveRecordDisplayMeta,
  formatEmergencyEditorLabel
} from '../emergencyPatientUtils'

describe('emergencyPatientUtils unit tests', () => {
  it('hasRealAllergy should identify true allergy vs safe negative expressions', () => {
    expect(hasRealAllergy()).toBe(false)
    expect(hasRealAllergy('')).toBe(false)
    expect(hasRealAllergy('未发现明确药物过敏史')).toBe(false)
    expect(hasRealAllergy('否认药物过敏史')).toBe(false)
    expect(hasRealAllergy('青霉素过敏')).toBe(true)
    expect(hasRealAllergy('青霉素过敏，无头孢过敏')).toBe(true)
    expect(hasRealAllergy('无水乙醇过敏')).toBe(true)
    expect(hasRealAllergy({ allergies: '头孢类过敏，皮疹' })).toBe(true)
    expect(hasRealAllergy({ allergies: '暂无' })).toBe(false)
    expect(hasRealAllergy({ has_allergies: true })).toBe(true)
    expect(hasRealAllergy({ has_allergies: false })).toBe(false)
    // Task 7 / DD-03: 常见否定/占位/转折边界
    expect(hasRealAllergy('未登记')).toBe(false)
    expect(hasRealAllergy('无明确药物过敏史')).toBe(false)
    expect(hasRealAllergy('青霉素不过敏')).toBe(false)
    expect(hasRealAllergy('否认过敏史，但对阿莫西林过敏')).toBe(true)
    expect(hasRealAllergy('暂无药物过敏但曾青霉素皮疹')).toBe(true)
  })

  it('formatProtectionLevel should format various levels to X级防护 and never downgrade DEIDENTIFIED', () => {
    expect(formatProtectionLevel()).toBe('二级防护')
    expect(formatProtectionLevel({ level: '三级' })).toBe('三级防护')
    expect(formatProtectionLevel({ level: '一级防护' })).toBe('一级防护')
    expect(formatProtectionLevel({ risk_level: 'CRITICAL' })).toBe('三级防护')
    expect(formatProtectionLevel({ risk_level: 'DEIDENTIFIED' })).toBe('三级防护')
    expect(formatProtectionLevel({ precaution_level: 'LEVEL_3_ENHANCED_PRECAUTION' })).toBe('三级防护')
  })

  it('formatInfectionSummary should replace aggressive terminology', () => {
    expect(formatInfectionSummary()).toBe('既往/长期携带病史')
    expect(formatInfectionSummary('患者必定携带乙肝病毒')).toBe('患者长期携带乙肝病毒')
    expect(formatInfectionSummary('必定/长期携带病史')).toBe('既往/长期携带病史')
  })

  it('resolveEmergencyInfectionViewModel should distinguish loading, error, DEIDENTIFIED, HIGH_RISK and safe states', () => {
    // 1. 加载中绝不误报绿色安全
    const loadingVm = resolveEmergencyInfectionViewModel(null, true, false)
    expect(loadingVm.state).toBe('loading')
    expect(loadingVm.summaryText).toContain('核查')

    // 2. 接口失败或空数据必须按标准预防告警，绝不误报安全
    const errorVm = resolveEmergencyInfectionViewModel(null, false, true)
    expect(errorVm.state).toBe('error')
    expect(errorVm.guideText).toContain('标准预防')

    const unloadedVm = resolveEmergencyInfectionViewModel(undefined, false, false)
    expect(unloadedVm.state).toBe('error')

    // 3. 破窗前脱敏高危 (DEIDENTIFIED / LEVEL_3_ENHANCED_PRECAUTION)
    const deidVm = resolveEmergencyInfectionViewModel(
      {
        has_risk: true,
        risk_level: 'DEIDENTIFIED',
        precaution_level: 'LEVEL_3_ENHANCED_PRECAUTION',
        summary: '存在需加强院感防护的高风险记录（具体病原体已脱敏）',
        banner_text: '存在需加强院感防护的高风险记录（具体病原体已脱敏）；请严格执行标准预防与院感防控流程'
      },
      false,
      false
    )
    expect(deidVm.state).toBe('risk')
    expect(deidVm.isDeidentified).toBe(true)
    expect(deidVm.protectionLevelLabel).toBe('三级防护')
    expect(deidVm.guideText).toContain('标准预防')

    // 4. 破窗/授权后明细高危 (HIGH / CRITICAL)
    const highRiskVm = resolveEmergencyInfectionViewModel(
      {
        has_risk: true,
        risk_level: 'HIGH',
        summary: '检测到患者有【慢性乙型病毒性肝炎 (HBV)】既往/长期携带病史',
        diseases: [
          {
            name: '慢性乙型病毒性肝炎 (HBV)',
            category: '血源传播',
            persistence: '长期携带',
            threat_to_doctor: '针刺伤暴露',
            transmission: '血液',
            risk_level: 'HIGH',
            matched_keyword: '乙肝'
          }
        ],
        precautions: ['静脉采血与穿刺操作必须规范佩戴双层手套']
      },
      false,
      false
    )
    expect(highRiskVm.state).toBe('risk')
    expect(highRiskVm.isDeidentified).toBe(false)
    expect(highRiskVm.diseaseNames).toEqual(['慢性乙型病毒性肝炎 (HBV)'])
    expect(highRiskVm.guideText).toContain('双层手套')

    // 5. 确证无高危传染源 (has_risk === false 且加载成功)
    const safeVm = resolveEmergencyInfectionViewModel(
      {
        has_risk: false,
        risk_level: 'SAFE',
        summary: '未检出高危传染病携带记录'
      },
      false,
      false
    )
    expect(safeVm.state).toBe('safe')
    expect(safeVm.summaryText).toContain('常规一级防护')
  })

  it('DOC-12: distinguishes unrecorded blood type / allergies from safe negative values and aligns record metadata', () => {
    expect(normalizeClinicalValue('未登记')).toBe('')
    expect(normalizeClinicalValue('  ')).toBe('')
    expect(normalizeClinicalValue('A型 Rh+')).toBe('A型 Rh+')

    const unrecordedBlood = resolveBloodTypeState('未登记')
    expect(unrecordedBlood.recorded).toBe(false)
    expect(unrecordedBlood.displayText).toContain('未登记')
    expect(unrecordedBlood.displayText).toContain('复核')

    const validBlood = resolveBloodTypeState('O型 Rh+')
    expect(validBlood.recorded).toBe(true)
    expect(validBlood.displayText).toBe('O型 Rh+')

    expect(resolveAllergyState({ allergies: '未登记', has_allergies: false })).toBe('unrecorded')
    expect(resolveAllergyState({ allergies: '', has_allergies: false })).toBe('unrecorded')
    expect(resolveAllergyState({ allergies: '否认药物过敏史', has_allergies: false })).toBe('safe')
    expect(resolveAllergyState({ allergies: '青霉素过敏', has_allergies: true })).toBe('danger')

    const meta = resolveRecordDisplayMeta({
      status: 'EXAM_COMPLETED',
      block_height: 42,
      files: [{ id: 9, ipfs_cid: 'bafkrei-file-cid-001' }],
    })
    expect(meta.examStatusLabel).toBe('检查完成/待确诊')
    expect(meta.blockHeightText).toBe('Block #42')
    expect(meta.ipfsCid).toBe('bafkrei-file-cid-001')
  })

  it('formatEmergencyEditorLabel should format doctor, patient, and empty editor identities', () => {
    expect(formatEmergencyEditorLabel(null)).toBe('')
    expect(formatEmergencyEditorLabel({ name: '张三', role: 'patient', role_label: '患者本人' })).toBe('张三（患者本人）')
    expect(
      formatEmergencyEditorLabel({
        name: '王明德',
        role: 'doctor',
        title: '主治医师',
        hospital: '省立中心医院',
        department: '心血管内科',
      }),
    ).toBe('王明德 · 主治医师（省立中心医院 · 心血管内科）')
  })
})
