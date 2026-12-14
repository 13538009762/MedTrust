import { describe, it, expect } from 'vitest'
import { validatePasswordStrength } from '../passwordPolicy'

describe('passwordPolicy frontend-backend contract alignment', () => {
  it('rejects passwords shorter than 8 chars or lacking letter/digit mix', () => {
    expect(validatePasswordStrength('123456')).toContain('8')
    expect(validatePasswordStrength('12345678')).toBeTruthy()
    expect(validatePasswordStrength('abcdefgh')).toContain('字母和数字')
    expect(validatePasswordStrength('admin123')).toContain('弱密码')
  })

  it('accepts strong alphanumeric passwords >= 8 chars and <= 72 UTF-8 bytes', () => {
    expect(validatePasswordStrength('MedTrust2026')).toBeNull()
    expect(validatePasswordStrength('a1b2c3d4')).toBeNull()
    expect(validatePasswordStrength('A1' + 'a'.repeat(70))).toBeNull()
  })

  it('rejects passwords exceeding 72 UTF-8 bytes to prevent bcrypt truncation', () => {
    expect(validatePasswordStrength('A1' + 'a'.repeat(71))).toContain('72')
    expect(validatePasswordStrength('A1' + '密'.repeat(24))).toContain('72')
  })
})
