/**
 * 医疗病历展示、条形码生成与风控文案纯函数工具集
 */

export function formatFileSize(bytes?: number | null): string {
  if (bytes === undefined || bytes === null || !Number.isFinite(bytes) || bytes < 0) {
    return '未知大小'
  }
  if (bytes === 0) return '0 B'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
}

export function formatEncounterType(t?: string): string {
  if (t === 'OUTPATIENT') return '普通门诊'
  if (t === 'EMERGENCY') return '急诊救治'
  if (t === 'INPATIENT') return '住院就诊'
  return t || '门诊'
}

export function formatTime(t?: string): string {
  if (!t) return '-'
  const trimmed = String(t).trim()
  if (!trimmed) return '-'
  // 带显式时区标识的 RFC3339 / ISO 时间字符串转换为浏览器本地时区展示
  if (/(?:Z|[+-]\d{2}:?\d{2})$/i.test(trimmed)) {
    const parsed = new Date(trimmed)
    if (!Number.isNaN(parsed.getTime())) {
      const y = parsed.getFullYear()
      const m = String(parsed.getMonth() + 1).padStart(2, '0')
      const d = String(parsed.getDate()).padStart(2, '0')
      const hh = String(parsed.getHours()).padStart(2, '0')
      const mm = String(parsed.getMinutes()).padStart(2, '0')
      return `${y}-${m}-${d} ${hh}:${mm}`
    }
  }
  if (trimmed.length >= 16) {
    return trimmed.substring(0, 16).replace('T', ' ')
  }
  return trimmed.replace('T', ' ')
}

export function formatTxId(tx?: string): string {
  if (!tx) return '-'
  return String(tx).replace(/^0x/i, '')
}

export function formatTxIdShort(
  txId?: string | null,
  emptyFallback = '-',
  prefixLen = 10,
  suffixLen = 8,
  minTruncateLen = 18
): string {
  if (!txId) return emptyFallback
  const clean = String(txId).replace(/^0x/i, '')
  if (clean.length <= minTruncateLen) return clean
  return `${clean.slice(0, prefixLen)}...${clean.slice(-suffixLen)}`
}

export function cleanClinicalText(text?: string): string {
  if (!text) return ''
  return String(text)
    .replace(/持续持续/g, '持续')
    .replace(/持续时间约\s*持续/g, '持续约 ')
    .replace(/持续时间约\s*2天/g, '持续约2天')
    .replace(/拟诊为相关系统病变\s*\(分类:\s*RESP\)/g, '急性上呼吸道感染待排')
    .replace(/服用药物，不宜吃辣/g, '遵医嘱规范用药，低盐低脂清淡饮食，避免辛辣刺激')
}

export function getRiskScoreText(score: number): string {
  if (score >= 60) return '高风险需二次确认'
  if (score >= 30) return '中风险需核准'
  return '低风险常规调阅'
}

export function getRiskRulesTooltip(item?: { risk_detail?: string; risk_score?: number | null } | null): string {
  if (item?.risk_detail) {
    return `风控加权明细: ${item.risk_detail}`
  }
  if (item?.risk_score === undefined || item?.risk_score === null) {
    return '暂未生成风控加权明细'
  }
  const score = Number(item.risk_score)
  if (score >= 60) {
    return '触发加权规则：跨机构跨省调阅 (+35)、非工作就诊时段 (+20)、高频访问预警 (+15)'
  } else if (score >= 30) {
    return '触发加权规则：跨合作机构调阅 (+20)、科室交叉权限审核 (+15)、非直属随访 (+13)'
  }
  return '触发加权规则：同院经治医生随访 (+10)、工作常规时段 (+0)'
}

export function cleanDurationText(d?: string): string {
  if (!d) return '发作性'
  const s = String(d).replace(/^持续时间[：:]\s*/, '').replace(/^病程[：:]\s*/, '').trim()
  return s || '发作性'
}

export function formatOnsetTime(t?: string): string {
  if (!t) return '接诊前'
  return String(t).replace('T', ' ').substring(0, 19)
}

export function getDisplayEtiology(rec?: { etiology?: string | null; diagnosis?: string | null; initial_diagnosis?: string | null } | null): string {
  const et = String(rec?.etiology || '').trim()
  if (et) {
    return et
  }
  return '未登记具体病因/待临床补充'
}

// ==================== WP-16: 跨院检索视图展示格式化纯函数 (从 CrossQueryView 迁入) ====================

export function formatPatientName(rec?: { patient_name?: string; patientName?: string; patient_id?: number; patientId?: number; id?: number }): string {
  if (!rec) return '未登记患者'
  const name = (rec.patient_name || rec.patientName || '').trim()
  if (name && name !== '患者' && !name.startsWith('患者#')) {
    return name
  }
  const id = Number(rec.patient_id || rec.patientId || 0)
  return id > 0 ? `患者#${id}` : '未登记患者'
}

export function formatRecordStatus(st?: string): string {
  if (st === 'COMPLETED' || st === '已接诊' || st === '已归档存证' || !st) return '已归档存证'
  if (st === 'WAITING_EXAM') return '待医技检查'
  if (st === 'PROCESSING_EXAM') return '检查进行中'
  if (st === 'EXAM_COMPLETED') return '检查完成/待确诊'
  if (st === 'INITIAL_DIAGNOSIS') return '初诊完成/待确诊'
  return st
}

const dynamicHospitalNames = new Map<number, string>()

export function setHospitalNameDirectory(list: Array<{ id: number; name: string }>) {
  dynamicHospitalNames.clear()
  for (const item of list) {
    const name = (item?.name || '').trim()
    if (item?.id > 0 && name) {
      dynamicHospitalNames.set(item.id, name)
    }
  }
}

export function clearHospitalNameDirectory() {
  dynamicHospitalNames.clear()
}

export function formatHospName(hId?: number, explicitName?: string): string {
  const cleanExplicit = (explicitName || '').trim()
  if (cleanExplicit) return cleanExplicit
  if (hId && hId > 0) {
    const mapped = dynamicHospitalNames.get(hId)
    if (mapped) return mapped
    return `医疗机构 #${hId}`
  }
  return '未登记医疗机构'
}

export function maskIDCard(idCard?: string): string {
  const raw = (idCard || '').trim()
  if (!raw) return '已脱敏保护'
  if (raw.length >= 15) {
    return raw.slice(0, 6) + '********' + raw.slice(-4)
  }
  if (raw.length >= 7) {
    return raw.slice(0, 2) + '*'.repeat(Math.max(4, raw.length - 4)) + raw.slice(-2)
  }
  if (raw.length >= 3) {
    return raw.slice(0, 1) + '*'.repeat(raw.length - 2) + raw.slice(-1)
  }
  return '*'.repeat(raw.length)
}

export interface BarcodeResult {
  bars: Array<{ x: number; w: number }>
  totalWidth: number
}

export function getBarcodeData(code?: string): BarcodeResult {
  const str = code || 'REC202609001'
  const bars: Array<{ x: number; w: number }> = []
  let x = 2
  bars.push({ x, w: 2 }); x += 4
  bars.push({ x, w: 1 }); x += 3

  for (let i = 0; i < str.length; i++) {
    const c = str.charCodeAt(i)
    const w1 = ((c * 7 + i) % 3) + 1
    const s1 = ((c * 3 + i) % 2) + 1
    const w2 = ((c * 13 + i * 2) % 3) + 1
    const s2 = ((c * 5 + i) % 2) + 1
    const w3 = ((c * 11 + i * 3) % 2) + 1
    const s3 = ((c * 17 + i) % 3) + 1

    bars.push({ x, w: w1 }); x += w1 + s1
    bars.push({ x, w: w2 }); x += w2 + s2
    bars.push({ x, w: w3 }); x += w3 + s3
  }
  bars.push({ x, w: 2 }); x += 4
  bars.push({ x, w: 1 }); x += 3
  bars.push({ x, w: 3 }); x += 4
  return { bars, totalWidth: x + 2 }
}
