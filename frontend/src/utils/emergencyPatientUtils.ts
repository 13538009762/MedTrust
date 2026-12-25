/**
 * 急诊患者搜索、致敏史判定与院感防护等级格式化工具
 */
import type { InfectionDisease } from '@/types/clinical'

const ADVERSATIVE_RE = /但是|然而|不过(?!敏)|唯独|但|却/
const EXACT_SAFE_ALLERGY_RE = /^(?:无|暂无|阴性|未见|未发现|否认|未报告|未登记|不详|无已知|无明确|明确否认.*|否认.*|暂无.*|暂未.*|未见.*|未发现.*|未报告.*|无(?:任何|明显|已知|明确|既往)?(?:药物|食物|临床)?过敏.*|对?[^\s,，;；。]{1,12}(?:药物|食物)?不过敏|[^\s,，;；。]{1,12}皮试阴性)$/
const UNRECORDED_PLACEHOLDER_RE = /^(?:|-|--|未登记|未填写|未记录|暂未登记|暂无登记|不详|未知|none|n\/a|null|undefined)$/i

/** 清洗临床档案占位符（"未登记" / "-" / 空串统一归一为空，避免被误判为有效临床值） */
export function normalizeClinicalValue(val?: string | null): string {
  if (val === null || val === undefined) return ''
  const trimmed = String(val).trim()
  if (!trimmed || UNRECORDED_PLACEHOLDER_RE.test(trimmed)) return ''
  return trimmed
}

export interface BloodTypeState {
  recorded: boolean
  displayText: string
  noteText: string
}

/** 解析急救血型卡片状态："未登记"/空值必须醒目提示输血前现场复核 */
export function resolveBloodTypeState(bloodType?: string | null): BloodTypeState {
  const normalized = normalizeClinicalValue(bloodType)
  if (!normalized) {
    return {
      recorded: false,
      displayText: '未登记 · 输血前必须现场复核',
      noteText: '档案暂无血型记录，严禁推定血型，输血前必须立即现场交叉配血复核',
    }
  }
  return {
    recorded: true,
    displayText: normalized,
    noteText: '急救输血配型核心依据 · 链上历史验血存证',
  }
}

export type AllergyCardState = 'danger' | 'unrecorded' | 'safe'

/**
 * 区分三态过敏史卡片：
 * - 'danger': 明确存在药物/食物过敏史（红标严密防范）
 * - 'unrecorded': 档案为"未登记"/空值/不详（琥珀警示，用药前须当面核实，严禁展示绿色安全）
 * - 'safe': 档案明确记录“否认过敏/无已知过敏”
 */
export function resolveAllergyState(
  candOrAllergies?: string | null | { allergies?: string | null; has_allergies?: boolean },
): AllergyCardState {
  if (hasRealAllergy(candOrAllergies)) {
    return 'danger'
  }
  const raw =
    typeof candOrAllergies === 'object' && candOrAllergies !== null
      ? candOrAllergies.allergies
      : candOrAllergies
  if (!normalizeClinicalValue(raw)) {
    return 'unrecorded'
  }
  return 'safe'
}

export interface RecordDisplayMeta {
  examStatusLabel: string
  blockHeightText: string
  ipfsCid: string
}

/** 对齐后端 MedicalRecord 真实字段：status / block_height / files[0].ipfs_cid */
export function resolveRecordDisplayMeta(
  record?: {
    status?: string
    exam_status?: string
    exam_result?: string
    block_height?: number
    fabric_block_height?: number
    ipfs_cid?: string
    files?: Array<{ id?: number; ipfs_cid?: string }>
  } | null,
): RecordDisplayMeta {
  const st = String(record?.status || '').toUpperCase()
  let examStatusLabel = record?.exam_status || ''
  if (!examStatusLabel) {
    switch (st) {
      case 'COMPLETED':
        examStatusLabel = '已归档存证'
        break
      case 'EXAM_COMPLETED':
        examStatusLabel = '检查完成/待确诊'
        break
      case 'PROCESSING_EXAM':
        examStatusLabel = '检查进行中'
        break
      case 'WAITING_EXAM':
        examStatusLabel = '待医技检查'
        break
      case 'INITIAL_DIAGNOSIS':
        examStatusLabel = '初诊待确诊'
        break
      default:
        examStatusLabel = record?.exam_result ? '检查完成' : '已登记'
    }
  }
  const height = Number(record?.block_height || record?.fabric_block_height || 0)
  const blockHeightText = height > 0 ? `Block #${height}` : '待同步'
  const ipfsCid = String(record?.ipfs_cid || record?.files?.[0]?.ipfs_cid || '')
  return {
    examStatusLabel,
    blockHeightText,
    ipfsCid,
  }
}

export function hasRealAllergy(
  candOrAllergies?: string | null | { allergies?: string | null; has_allergies?: boolean },
  depth = 0,
): boolean {
  if (!candOrAllergies || depth > 5) return false
  if (typeof candOrAllergies === 'object') {
    if (typeof candOrAllergies.has_allergies === 'boolean') {
      return candOrAllergies.has_allergies
    }
    return hasRealAllergy(candOrAllergies.allergies, depth + 1)
  }
  const t = String(candOrAllergies).trim()
  if (!t || t === '-' || t === '未登记' || t.toLowerCase() === 'none' || t.toLowerCase() === 'n/a') return false
  const clauses = t.split(/[,，;；。\n]+/).map(s => s.trim()).filter(Boolean)
  if (clauses.length === 0) return false
  return clauses.some(clause => {
    const advMatch = ADVERSATIVE_RE.exec(clause)
    if (advMatch && advMatch.index !== undefined) {
      const left = clause.slice(0, advMatch.index).trim()
      const right = clause.slice(advMatch.index + advMatch[0].length).trim()
      const leftAllergy = left.length > 0 && !EXACT_SAFE_ALLERGY_RE.test(left)
      const rightAllergy = right.length > 0 && !EXACT_SAFE_ALLERGY_RE.test(right)
      return leftAllergy || rightAllergy
    }
    return !EXACT_SAFE_ALLERGY_RE.test(clause)
  })
}

export function formatProtectionLevel(alert?: EmergencyInfectionAlertLike | null): string {
  if (!alert) return '二级防护'
  if (
    alert.risk_level === 'DEIDENTIFIED' ||
    alert.risk_level === 'CRITICAL' ||
    String(alert.precaution_level || '').startsWith('LEVEL_3')
  ) {
    return '三级防护'
  }
  const lvl = alert.level || '二级'
  if (typeof lvl === 'string') {
    if (lvl.endsWith('级防护')) return lvl
    if (lvl.endsWith('级')) return `${lvl}防护`
    if (lvl === '2' || lvl === '二') return '二级防护'
    if (lvl === '3' || lvl === '三') return '三级防护'
    if (lvl === '1' || lvl === '一') return '一级防护'
  }
  return '二级防护'
}

export function formatInfectionSummary(text?: string): string {
  if (!text) return '既往/长期携带病史'
  return text.replace(/必定\/长期携带病史/g, '既往/长期携带病史').replace(/必定携带/g, '长期携带')
}

export type InfectionCardState = 'loading' | 'error' | 'risk' | 'safe'

export interface EmergencyInfectionAlertLike {
  has_risk?: boolean
  risk_level?: string
  precaution_level?: string
  level?: string
  summary?: string
  banner_text?: string
  protection_guide?: string
  precautions?: string[] | null
  protection_gear?: string[] | null
  diseases?: Array<Partial<InfectionDisease>> | null
}

export interface EmergencyInfectionViewModel {
  state: InfectionCardState
  isDeidentified: boolean
  protectionLevelLabel: string
  summaryText: string
  guideText: string
  diseaseNames: string[]
}

export function resolveEmergencyInfectionViewModel(
  alert: EmergencyInfectionAlertLike | null | undefined,
  loading: boolean,
  error: boolean
): EmergencyInfectionViewModel {
  if (loading) {
    return {
      state: 'loading',
      isDeidentified: false,
      protectionLevelLabel: '核查中',
      summaryText: '正在实时核查跨院传染病职业暴露风险…',
      guideText: '核查结果返回前请严格执行标准预防与双向防护措施',
      diseaseNames: []
    }
  }

  if (error || !alert || typeof alert.has_risk !== 'boolean') {
    return {
      state: 'error',
      isDeidentified: false,
      protectionLevelLabel: '标准预防',
      summaryText: '传染病风险核查失败，请按标准预防接诊',
      guideText: '未能获取最新院感筛查结果，接诊与有创操作请务必按标准预防及双向防护规范执行',
      diseaseNames: []
    }
  }

  if (alert.has_risk) {
    const isDeidentified =
      alert.risk_level === 'DEIDENTIFIED' ||
      String(alert.precaution_level || '').startsWith('LEVEL_3')
    const diseaseNames = Array.isArray(alert.diseases)
      ? alert.diseases.map((d) => String(d?.name || '').trim()).filter(Boolean)
      : []

    const rawSummary = String(alert.summary || '').trim()
    const rawBanner = String(alert.banner_text || '').trim()
    let summaryText = formatInfectionSummary(rawSummary)
    let guideText = String(alert.protection_guide || '').trim()

    if (isDeidentified) {
      summaryText =
        rawSummary && rawSummary !== rawBanner
          ? formatInfectionSummary(rawSummary)
          : '存在需加强院感防护的高风险记录（具体病原体已脱敏）'
      guideText =
        rawBanner ||
        guideText ||
        '请严格执行标准预防与三级增强防护流程，按实际暴露风险配置双层手套、眼面及呼吸防护'
    } else {
      if (!guideText) {
        if (Array.isArray(alert.precautions) && alert.precautions.length > 0) {
          guideText = String(alert.precautions[0] || '').trim()
        } else if (Array.isArray(alert.protection_gear) && alert.protection_gear.length > 0) {
          guideText = `建议防护装备：${alert.protection_gear.join('、')}`
        } else {
          guideText = '防护提示：接触患者血液体液务必佩戴双层手套及护目屏'
        }
      }
    }

    return {
      state: 'risk',
      isDeidentified,
      protectionLevelLabel: formatProtectionLevel(alert),
      summaryText,
      guideText,
      diseaseNames
    }
  }

  return {
    state: 'safe',
    isDeidentified: false,
    protectionLevelLabel: '一级防护',
    summaryText: '未发现高危传染源（常规一级防护即可）',
    guideText: '',
    diseaseNames: []
  }
}

export interface EmergencyProfileEditorLike {
  user_id?: number
  name?: string
  role?: string
  role_label?: string
  title?: string
  hospital?: string
  department?: string
  updated_at?: string
}

/** 格式化急救健康档案最新编辑人身份标签（区分执业医生完整院科职称与患者本人） */
export function formatEmergencyEditorLabel(editor?: EmergencyProfileEditorLike | null): string {
  if (!editor) return ''
  const name = String(editor.name || '').trim()
  if (!name) return ''
  if (editor.role === 'doctor') {
    const title = String(editor.title || '').trim()
    const hosp = String(editor.hospital || '').trim()
    const dept = String(editor.department || '').trim()
    const head = title ? `${name} · ${title}` : name
    const affil = [hosp, dept].filter(Boolean).join(' · ')
    return affil ? `${head}（${affil}）` : `${head}（执业医生）`
  }
  if (editor.role === 'patient') {
    return `${name}（患者本人）`
  }
  const roleLabel = String(editor.role_label || '').trim()
  return roleLabel ? `${name}（${roleLabel}）` : name
}
