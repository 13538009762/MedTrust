import { describe, it, expect } from 'vitest'
import {
  formatLabTechnicianDisplay,
  formatEmergencyReason,
  formatSupervisorAuditOp,
  formatSupervisorAuditResult,
  hasRealIcdCode,
} from '../tableDisplayHelpers'

describe('tableDisplayHelpers', () => {
  describe('formatLabTechnicianDisplay', () => {
    it('deduplicates trailing hospital name when name already includes org/dept parenthetical', () => {
      const res = formatLabTechnicianDisplay('刘主管 (省立二院·检验科) (省立中心医院)', '省立中心医院')
      expect(res.displayName).toBe('刘主管 (省立二院·检验科)')
      expect(res.showHospitalTag).toBe(false)
    })

    it('hides redundant hospital tag when technician name already contains hospital name', () => {
      const res = formatLabTechnicianDisplay('刘海峰 (省立中心医院·检验科)', '省立中心医院')
      expect(res.displayName).toBe('刘海峰 (省立中心医院·检验科)')
      expect(res.showHospitalTag).toBe(false)
    })

    it('shows hospital tag when technician name has no org info', () => {
      const res = formatLabTechnicianDisplay('刘海峰', '省立中心医院')
      expect(res.displayName).toBe('刘海峰')
      expect(res.showHospitalTag).toBe(true)
    })

    it('falls back cleanly when technician name is empty', () => {
      expect(formatLabTechnicianDisplay('', '第一人民医院')).toEqual({
        displayName: '医技科室',
        showHospitalTag: true,
      })
      expect(formatLabTechnicianDisplay(null, null)).toEqual({
        displayName: '医技科室',
        showHospitalTag: false,
      })
    })
  })

  describe('formatEmergencyReason', () => {
    it('maps known break-glass enum codes to readable Chinese', () => {
      expect(formatEmergencyReason('COMA')).toBe('深度昏迷 / 意识障碍')
      expect(formatEmergencyReason('CRITICAL')).toBe('严重创伤 / 创伤休克')
      expect(formatEmergencyReason('RESCUE')).toBe('心梗 / 心脏骤停抢救')
      expect(formatEmergencyReason('POISONING')).toBe('急性中毒 / 呼吸衰竭')
      expect(formatEmergencyReason('coma')).toBe('深度昏迷 / 意识障碍')
    })

    it('returns fallback or raw custom reason safely', () => {
      expect(formatEmergencyReason('')).toBe('-')
      expect(formatEmergencyReason('自定义急救指征')).toBe('自定义急救指征')
    })
  })

  describe('formatSupervisorAuditOp and formatSupervisorAuditResult', () => {
    it('maps previously missing audit operation types', () => {
      expect(formatSupervisorAuditOp('LOGOUT')).toBe('安全退出登录')
      expect(formatSupervisorAuditOp('LIST_RECORDS')).toBe('查询病历列表')
      expect(formatSupervisorAuditOp('KEY_UNLOCK_SUCCESS')).toBe('密钥解锁授权')
      expect(formatSupervisorAuditOp('ACCESS_PRECHECK')).toBe('跨院调阅预检')
      expect(formatSupervisorAuditOp('ACCESS_EVALUATE')).toBe('权限网关评估')
      expect(formatSupervisorAuditOp('LOGIN')).toBe('身份认证登录')
    })

    it('unifies SUCCESS and ALLOWED results to 已放行', () => {
      expect(formatSupervisorAuditResult('SUCCESS')).toBe('已放行')
      expect(formatSupervisorAuditResult('ALLOWED')).toBe('已放行')
      expect(formatSupervisorAuditResult('INTERCEPTED')).toBe('安全拦截')
      expect(formatSupervisorAuditResult('DENIED')).toBe('已拦截')
    })
  })

  describe('hasRealIcdCode', () => {
    it('filters placeholder ICD values and preserves real codes', () => {
      expect(hasRealIcdCode('未编码')).toBe(false)
      expect(hasRealIcdCode('-')).toBe(false)
      expect(hasRealIcdCode('—')).toBe(false)
      expect(hasRealIcdCode('N/A')).toBe(false)
      expect(hasRealIcdCode('')).toBe(false)
      expect(hasRealIcdCode('I10')).toBe(true)
      expect(hasRealIcdCode('J06.9')).toBe(true)
    })
  })
})
