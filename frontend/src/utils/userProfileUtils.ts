export interface PresetAvatar {
  name: string
  tag: string
  tagType: 'primary' | 'success' | 'warning' | 'danger' | 'info'
  bg: string
  url: string
}

export function getRoleTagType(role?: string): 'primary' | 'success' | 'warning' | 'danger' | 'info' {
  if (role === 'doctor') return 'primary'
  if (role === 'technician') return 'info'
  if (role === 'patient') return 'success'
  if (role === 'supervisor') return 'warning'
  if (role === 'admin') return 'danger'
  return 'info'
}

export function getRoleName(role?: string): string {
  if (role === 'doctor') return '执业医生'
  if (role === 'technician') return '医技人员'
  if (role === 'patient') return '居民患者'
  if (role === 'supervisor') return '卫健监管专员'
  if (role === 'admin') return '系统管理员'
  return '系统用户'
}

export interface RoleProfileCopy {
  cardTitle: string
  normalStatusText: string
  orgLabel: string
  deptLabel: string
  stripOrgLabel: string
  heroSubtitle: string
}

export function getRoleProfileCopy(role?: string): RoleProfileCopy {
  if (role === 'doctor') {
    return {
      cardTitle: '医疗机构与执业资质',
      normalStatusText: '正常执业 / 存证受控',
      orgLabel: '所属医疗机构',
      deptLabel: '所属科室 / 部门',
      stripOrgLabel: '所属医疗机构 / 科室',
      heroSubtitle: '查看并维护您的执业身份档案、临床资质与跨院防重名唯一标识',
    }
  }
  if (role === 'technician') {
    return {
      cardTitle: '所属机构与医技资质',
      normalStatusText: '正常在岗 / 存证受控',
      orgLabel: '所属医疗机构',
      deptLabel: '所属医技科室',
      stripOrgLabel: '所属医疗机构 / 医技科室',
      heroSubtitle: '查看并维护您的医技身份档案、检验/影像资质与实名唯一标识',
    }
  }
  if (role === 'patient') {
    return {
      cardTitle: '个人身份与健康档案概况',
      normalStatusText: '正常使用 / 存证受控',
      orgLabel: '健康档案归属',
      deptLabel: '档案类型',
      stripOrgLabel: '健康档案归属',
      heroSubtitle: '查看并维护您的个人实名档案、跨院调阅密钥与防重名唯一标识',
    }
  }
  if (role === 'supervisor') {
    return {
      cardTitle: '监管机构与合规职权',
      normalStatusText: '正常履职 / 存证受控',
      orgLabel: '所属监管机构',
      deptLabel: '所属监管部门',
      stripOrgLabel: '所属监管机构 / 部门',
      heroSubtitle: '查看并维护您的监管专员档案、审计合规权限与安全凭据',
    }
  }
  if (role === 'admin') {
    return {
      cardTitle: '平台运维与管理权限',
      normalStatusText: '正常在岗 / 存证受控',
      orgLabel: '所属运维单位',
      deptLabel: '所属管理部门',
      stripOrgLabel: '运维归属 / 管理部门',
      heroSubtitle: '查看并维护您的系统运维档案、平台治理权限与安全凭据',
    }
  }
  return {
    cardTitle: '机构与身份资质',
    normalStatusText: '正常在网 / 存证受控',
    orgLabel: '所属机构',
    deptLabel: '所属部门',
    stripOrgLabel: '所属机构 / 部门',
    heroSubtitle: '查看并维护您的个人身份档案与跨院防重名唯一标识',
  }
}

export function formatProfileCreatedAt(raw?: string | null): string {
  const trimmed = String(raw || '').trim()
  if (!trimmed || trimmed.startsWith('0001-01-01') || trimmed.startsWith('0000-00-00')) {
    return '已实名建档生效'
  }
  return trimmed.replace('T', ' ').substring(0, 19)
}

export function maskIdCardNumber(idCard?: string | null): string {
  const s = String(idCard || '').trim()
  if (!s) return ''
  if (s.length < 10) return s
  return `${s.slice(0, 6)}${'*'.repeat(s.length - 10)}${s.slice(-4)}`
}

export function maskPhoneNumber(phone?: string | null): string {
  const s = String(phone || '').trim()
  if (!s) return ''
  if (s.length >= 7) return `${s.slice(0, 3)}****${s.slice(-4)}`
  if (s.length >= 4) return `${s.slice(0, 2)}**${s.slice(-2)}`
  return s
}

export function formatNotificationTime(raw?: string | null, now: Date = new Date()): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  const formatDate = (d: Date) => {
    const mmdd = `${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
    const hhmm = `${pad(d.getHours())}:${pad(d.getMinutes())}`
    return d.getFullYear() === now.getFullYear() ? `${mmdd} ${hhmm}` : `${d.getFullYear()}-${mmdd} ${hhmm}`
  }

  const trimmed = String(raw || '').trim()
  if (!trimmed) {
    return `${pad(now.getMonth() + 1)}-${pad(now.getDate())} ${pad(now.getHours())}:${pad(now.getMinutes())}`
  }

  let parsed = new Date(trimmed)
  if (Number.isNaN(parsed.getTime()) && /^\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}/.test(trimmed)) {
    parsed = new Date(trimmed.replace(/\s+/, 'T'))
  }
  if (!Number.isNaN(parsed.getTime())) {
    return formatDate(parsed)
  }

  const normalized = trimmed.replace('T', ' ')
  return normalized.length >= 16 ? normalized.slice(5, 16) : normalized.slice(0, 16)
}

// 8 款精心设计的医疗与行业角色专属 SVG 预设头像
export const presetAvatars: PresetAvatar[] = [
  {
    name: '主任医师 (男)',
    tag: '临床专家',
    tagType: 'primary',
    bg: 'linear-gradient(135deg, #eff6ff 0%, #dbeafe 100%)',
    url: 'data:image/svg+xml;utf8,<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><circle cx="50" cy="50" r="48" fill="%233b82f6"/><circle cx="50" cy="40" r="18" fill="%23ffedd5"/><path d="M32 36 Q50 20 68 36 Q62 26 50 26 Q38 26 32 36 Z" fill="%231e293b"/><circle cx="43" cy="39" r="2.5" fill="%231e293b"/><circle cx="57" cy="39" r="2.5" fill="%231e293b"/><path d="M46 47 Q50 51 54 47" stroke="%23ea580c" stroke-width="2" fill="none" stroke-linecap="round"/><path d="M22 84 C22 66 32 60 50 60 C68 60 78 66 78 84 Z" fill="%23ffffff"/><path d="M44 60 L50 72 L56 60 Z" fill="%230284c7"/><path d="M38 60 C38 72 40 76 44 78" stroke="%230284c7" stroke-width="3" fill="none" stroke-linecap="round"/><circle cx="44" cy="79" r="3.5" fill="%230369a1"/></svg>'
  },
  {
    name: '专家医师 (女)',
    tag: '主治专家',
    tagType: 'success',
    bg: 'linear-gradient(135deg, #ecfdf5 0%, #d1fae5 100%)',
    url: 'data:image/svg+xml;utf8,<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><circle cx="50" cy="50" r="48" fill="%2310b981"/><path d="M28 42 C28 26 72 26 72 42 C72 58 66 60 66 60 L34 60 C34 60 28 58 28 42 Z" fill="%23334155"/><circle cx="50" cy="40" r="17" fill="%23fef3c7"/><circle cx="43" cy="39" r="2.5" fill="%231e293b"/><circle cx="57" cy="39" r="2.5" fill="%231e293b"/><path d="M46 47 Q50 50 54 47" stroke="%23e11d48" stroke-width="2" fill="none" stroke-linecap="round"/><path d="M22 84 C22 66 32 60 50 60 C68 60 78 66 78 84 Z" fill="%23ffffff"/><path d="M45 60 L50 70 L55 60 Z" fill="%23059669"/><path d="M48 68 H52 M50 66 V70" stroke="%23ffffff" stroke-width="2" stroke-linecap="round"/></svg>'
  },
  {
    name: '青年骨干医生',
    tag: '住院/主治',
    tagType: 'primary',
    bg: 'linear-gradient(135deg, #f5f3ff 0%, #ede9fe 100%)',
    url: 'data:image/svg+xml;utf8,<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><circle cx="50" cy="50" r="48" fill="%238b5cf6"/><circle cx="50" cy="40" r="18" fill="%23fed7aa"/><path d="M30 38 Q50 20 70 38 Q64 24 50 24 Q36 24 30 38 Z" fill="%230f172a"/><circle cx="43" cy="39" r="2.5" fill="%230f172a"/><circle cx="57" cy="39" r="2.5" fill="%230f172a"/><path d="M46 48 Q50 51 54 48" stroke="%23ea580c" stroke-width="2" fill="none" stroke-linecap="round"/><path d="M22 84 C22 66 32 60 50 60 C68 60 78 66 78 84 Z" fill="%23ffffff"/><path d="M42 60 L50 72 L58 60 Z" fill="%237c3aed"/></svg>'
  },
  {
    name: '科室主任医师',
    tag: '资深主任',
    tagType: 'warning',
    bg: 'linear-gradient(135deg, #fffbeb 0%, #fef3c7 100%)',
    url: 'data:image/svg+xml;utf8,<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><circle cx="50" cy="50" r="48" fill="%236366f1"/><circle cx="50" cy="40" r="18" fill="%23ffedd5"/><path d="M31 38 Q50 22 69 38 Q62 26 50 26 Q38 26 31 38 Z" fill="%23475569"/><circle cx="43" cy="39" r="2" fill="%231e293b"/><circle cx="57" cy="39" r="2" fill="%231e293b"/><circle cx="43" cy="39" r="5" stroke="%23334155" stroke-width="1.5" fill="none"/><circle cx="57" cy="39" r="5" stroke="%23334155" stroke-width="1.5" fill="none"/><line x1="48" y1="39" x2="52" y2="39" stroke="%23334155" stroke-width="1.5"/><path d="M46 48 Q50 51 54 48" stroke="%23ea580c" stroke-width="2" fill="none" stroke-linecap="round"/><path d="M22 84 C22 66 32 60 50 60 C68 60 78 66 78 84 Z" fill="%23ffffff"/><path d="M46 60 L50 68 L54 60 Z" fill="%234f46e5"/></svg>'
  },
  {
    name: '卫健监管专员',
    tag: '审计监管',
    tagType: 'warning',
    bg: 'linear-gradient(135deg, #fff7ed 0%, #ffedd5 100%)',
    url: 'data:image/svg+xml;utf8,<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><circle cx="50" cy="50" r="48" fill="%23f59e0b"/><circle cx="50" cy="39" r="18" fill="%23fed7aa"/><path d="M32 35 Q50 21 68 35 Q60 25 50 25 Q40 25 32 35 Z" fill="%231e293b"/><circle cx="43" cy="39" r="2.5" fill="%231e293b"/><circle cx="57" cy="39" r="2.5" fill="%231e293b"/><path d="M46 47 Q50 50 54 47" stroke="%23c2410c" stroke-width="2" fill="none" stroke-linecap="round"/><path d="M20 84 C20 65 30 58 50 58 C70 58 80 65 80 84 Z" fill="%231e293b"/><path d="M46 58 L50 70 L54 58 Z" fill="%23ffffff"/><path d="M48 64 L50 78 L52 64 Z" fill="%23d97706"/><circle cx="68" cy="72" r="7" fill="%23fbbf24"/><path d="M68 68 L70 71 L73 70 L71 73 L73 76 L69 75 L67 77 L67 74 L64 73 L67 71 Z" fill="%23b45309"/></svg>'
  },
  {
    name: '系统技术管理员',
    tag: '系统运维',
    tagType: 'danger',
    bg: 'linear-gradient(135deg, #fef2f2 0%, #fee2e2 100%)',
    url: 'data:image/svg+xml;utf8,<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><circle cx="50" cy="50" r="48" fill="%23ef4444"/><circle cx="50" cy="39" r="18" fill="%23ffedd5"/><path d="M30 36 Q50 22 70 36 Q62 25 50 25 Q38 25 30 36 Z" fill="%230f172a"/><circle cx="43" cy="39" r="2.5" fill="%230f172a"/><circle cx="57" cy="39" r="2.5" fill="%230f172a"/><path d="M46 47 Q50 50 54 47" stroke="%23b91c1c" stroke-width="2" fill="none" stroke-linecap="round"/><path d="M20 84 C20 65 30 59 50 59 C70 59 80 65 80 84 Z" fill="%23334155"/><path d="M42 66 L47 71 L42 76" stroke="%2322c55e" stroke-width="2.5" fill="none" stroke-linecap="round" stroke-linejoin="round"/><line x1="50" y1="76" x2="58" y2="76" stroke="%2322c55e" stroke-width="2.5" stroke-linecap="round"/></svg>'
  },
  {
    name: '居民就诊患者 (男)',
    tag: '健康档案',
    tagType: 'info',
    bg: 'linear-gradient(135deg, #ecfeff 0%, #cffafe 100%)',
    url: 'data:image/svg+xml;utf8,<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><circle cx="50" cy="50" r="48" fill="%2306b6d4"/><circle cx="50" cy="39" r="18" fill="%23ffedd5"/><path d="M32 35 Q50 20 68 35 Q60 24 50 24 Q40 24 32 35 Z" fill="%23334155"/><circle cx="43" cy="39" r="2.5" fill="%231e293b"/><circle cx="57" cy="39" r="2.5" fill="%231e293b"/><path d="M46 47 Q50 51 54 47" stroke="%23ea580c" stroke-width="2" fill="none" stroke-linecap="round"/><path d="M22 84 C22 66 32 60 50 60 C68 60 78 66 78 84 Z" fill="%230891b2"/><circle cx="50" cy="72" r="5" fill="%23ec4899"/><path d="M48 70 C48 68 52 68 52 70 C52 72 50 74 50 74 C50 74 48 72 48 70 Z" fill="%23ffffff"/></svg>'
  },
  {
    name: '居民就诊患者 (女)',
    tag: '健康档案',
    tagType: 'info',
    bg: 'linear-gradient(135deg, #fdf2f8 0%, #fce7f3 100%)',
    url: 'data:image/svg+xml;utf8,<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><circle cx="50" cy="50" r="48" fill="%23ec4899"/><path d="M26 44 C26 26 74 26 74 44 C74 62 66 62 66 62 L34 62 C34 62 26 62 26 44 Z" fill="%23475569"/><circle cx="50" cy="40" r="17" fill="%23ffedd5"/><circle cx="43" cy="39" r="2.5" fill="%231e293b"/><circle cx="57" cy="39" r="2.5" fill="%231e293b"/><path d="M46 47 Q50 50 54 47" stroke="%23e11d48" stroke-width="2" fill="none" stroke-linecap="round"/><path d="M22 84 C22 66 32 60 50 60 C68 60 78 66 78 84 Z" fill="%23db2777"/><path d="M46 68 Q50 64 54 68 Q50 74 46 68 Z" fill="%23ffffff"/></svg>'
  }
]
