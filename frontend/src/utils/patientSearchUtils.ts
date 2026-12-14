import type { PatientOption } from '../types/clinical'

/**
 * Filter selectable patients in the encounter search dropdown by name,
 * account username, medical card number, ID card, or phone number.
 */
export function filterPatientOptions(patients: PatientOption[], query: string): PatientOption[] {
  const kw = query.trim().toLowerCase()
  if (!kw) return patients
  // 忽略纯 '*' 掩码查询，避免所有脱敏身份证/手机号被通配命中
  if (/^\*+$/.test(kw)) return []

  return patients.filter((p) => {
    const plainFields = [p.real_name, p.username, p.user_no]
    if (plainFields.some((val) => typeof val === 'string' && val.toLowerCase().includes(kw))) {
      return true
    }
    const maskedFields = [p.id_card, p.phone]
    return maskedFields.some((val) => {
      if (typeof val !== 'string' || !val) return false
      return val.split(/\*+/).some((seg) => seg.length > 0 && seg.toLowerCase().includes(kw))
    })
  })
}
