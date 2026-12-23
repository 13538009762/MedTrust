import { describe, it, expect } from 'vitest'
import {
  getRoleTagType,
  getRoleName,
  getRoleProfileCopy,
  formatProfileCreatedAt,
  maskIdCardNumber,
  maskPhoneNumber,
  formatNotificationTime,
  presetAvatars,
} from '../userProfileUtils'

describe('userProfileUtils unit tests', () => {
  it('getRoleTagType maps role to appropriate tag styling', () => {
    expect(getRoleTagType('doctor')).toBe('primary')
    expect(getRoleTagType('patient')).toBe('success')
    expect(getRoleTagType('supervisor')).toBe('warning')
    expect(getRoleTagType('admin')).toBe('danger')
    expect(getRoleTagType()).toBe('info')
  })

  it('getRoleName maps role to correct localized display name', () => {
    expect(getRoleName('doctor')).toBe('执业医生')
    expect(getRoleName('patient')).toBe('居民患者')
    expect(getRoleName('supervisor')).toBe('卫健监管专员')
    expect(getRoleName('admin')).toBe('系统管理员')
    expect(getRoleName('guest')).toBe('系统用户')
  })

  it('getRoleProfileCopy returns distinct role-appropriate copy for all 5 roles and fallback', () => {
    expect(getRoleProfileCopy('doctor').cardTitle).toBe('医疗机构与执业资质')
    expect(getRoleProfileCopy('doctor').normalStatusText).toBe('正常执业 / 存证受控')

    expect(getRoleProfileCopy('technician').cardTitle).toBe('所属机构与医技资质')
    expect(getRoleProfileCopy('technician').normalStatusText).toBe('正常在岗 / 存证受控')

    expect(getRoleProfileCopy('patient').cardTitle).toBe('个人身份与健康档案概况')
    expect(getRoleProfileCopy('patient').normalStatusText).toBe('正常使用 / 存证受控')

    expect(getRoleProfileCopy('supervisor').cardTitle).toBe('监管机构与合规职权')
    expect(getRoleProfileCopy('supervisor').normalStatusText).toBe('正常履职 / 存证受控')

    expect(getRoleProfileCopy('admin').cardTitle).toBe('平台运维与管理权限')
    expect(getRoleProfileCopy('admin').normalStatusText).toBe('正常在岗 / 存证受控')

    expect(getRoleProfileCopy('unknown').cardTitle).toBe('机构与身份资质')
  })

  it('formatProfileCreatedAt filters Go zero-times and formats valid timestamps', () => {
    expect(formatProfileCreatedAt('0001-01-01T00:00:00Z')).toBe('已实名建档生效')
    expect(formatProfileCreatedAt('0001-01-01 00:00:00')).toBe('已实名建档生效')
    expect(formatProfileCreatedAt('0000-00-00 00:00:00')).toBe('已实名建档生效')
    expect(formatProfileCreatedAt('')).toBe('已实名建档生效')
    expect(formatProfileCreatedAt(null)).toBe('已实名建档生效')
    expect(formatProfileCreatedAt('2026-09-10T20:37:08+08:00')).toBe('2026-09-10 20:37:08')
  })

  it('maskIdCardNumber and maskPhoneNumber mask sensitive PII safely', () => {
    expect(maskIdCardNumber('110101199001011234')).toBe('110101********1234')
    expect(maskIdCardNumber('123456')).toBe('123456')
    expect(maskIdCardNumber('')).toBe('')

    expect(maskPhoneNumber('13812345678')).toBe('138****5678')
    expect(maskPhoneNumber('1234')).toBe('12**34')
    expect(maskPhoneNumber('12')).toBe('12')
    expect(maskPhoneNumber(undefined)).toBe('')
  })

  it('formatNotificationTime includes date and year when cross-year', () => {
    const now = new Date(2026, 11, 23, 19, 30, 0)
    expect(formatNotificationTime('2026-12-21T08:05:00', now)).toBe('12-21 08:05')
    expect(formatNotificationTime('2026-12-21 08:05:12', now)).toBe('12-21 08:05')
    expect(formatNotificationTime('2025-12-31T23:59:00', now)).toBe('2025-12-31 23:59')
    expect(formatNotificationTime('', now)).toBe('12-23 19:30')
  })

  it('presetAvatars contains 8 valid SVG presets', () => {
    expect(presetAvatars.length).toBe(8)
    presetAvatars.forEach(av => {
      expect(av.name).toBeTruthy()
      expect(av.url).toContain('data:image/svg+xml')
    })
  })
})
