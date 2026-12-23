export interface LabTechnicianDisplay {
  displayName: string
  showHospitalTag: boolean
}

const ORG_PAREN_RE = /[（(][^()（）]*(?:医院|中心|院|科|医技)[^()（）]*[)）]/

function escapeRegExp(input: string): string {
  return input.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

/**
 * 规范化医技报告单出具人员及机构文案，消除
 * “刘主管 (省立二院·检验科) (省立中心医院)” + 冗余灰标的三重重复。
 */
export function formatLabTechnicianDisplay(
  technicianName?: string | null,
  technicianHospitalName?: string | null,
): LabTechnicianDisplay {
  const rawName = String(technicianName || '').trim()
  const hosp = String(technicianHospitalName || '').trim()

  if (!rawName) {
    return { displayName: '医技科室', showHospitalTag: Boolean(hosp) }
  }

  let cleanedName = rawName
  if (hosp) {
    const trailingHospRe = new RegExp(`\\s*[（(]${escapeRegExp(hosp)}[)）]\\s*$`)
    if (trailingHospRe.test(cleanedName)) {
      const withoutTrailing = cleanedName.replace(trailingHospRe, '').trim()
      if (ORG_PAREN_RE.test(withoutTrailing) || withoutTrailing.includes(hosp)) {
        cleanedName = withoutTrailing
      }
    }
  }

  const hasOrgInName = Boolean(
    ORG_PAREN_RE.test(cleanedName) || (hosp && cleanedName.includes(hosp)),
  )

  return {
    displayName: cleanedName,
    showHospitalTag: Boolean(hosp) && !hasOrgInName,
  }
}

const EMERGENCY_REASON_MAP: Readonly<Record<string, string>> = {
  COMA: '深度昏迷 / 意识障碍',
  CRITICAL: '严重创伤 / 创伤休克',
  RESCUE: '心梗 / 心脏骤停抢救',
  POISONING: '急性中毒 / 呼吸衰竭',
}

export function formatEmergencyReason(reason?: string | null): string {
  const raw = String(reason || '').trim()
  if (!raw) return '-'
  return EMERGENCY_REASON_MAP[raw.toUpperCase()] || raw
}

const SUPERVISOR_AUDIT_OP_MAP: Readonly<Record<string, string>> = {
  CREATE_ENCOUNTER: '初诊建档',
  CREATE_RECORD: '新建就诊病历',
  UPDATE_RECORD: '更新病历记录',
  PROCESS_EXAM_ORDER: '医技接单',
  COMPLETE_EXAM_ORDER: '检查回传',
  COMPLETE_ENCOUNTER: '终诊归档',
  UPLOAD: '病历直传上链',
  LIST_RECORDS: '查询病历列表',
  VIEW_RECORD: '查阅病历详情',
  READ_RECORD: '查阅病历详情',
  GET_RECORD: '查阅病历详情',
  DOWNLOAD_RECORD: '下载病历凭证',
  DOWNLOAD_FILE: '下载病历凭证',
  AUTHORIZE: '患者主动授权',
  APPROVE_CONSENT: '患者批准调阅',
  REQUEST_CONSENT: '发起跨院授权申请',
  REJECT_CONSENT: '患者驳回授权',
  REVOKE: '撤销授权',
  REVOKE_ALL_AUTH: '批量撤销授权',
  SET_RECORD_VISIBILITY: '单份隐私策略',
  KEY_UNLOCK_SUCCESS: '密钥解锁授权',
  KEY_UNLOCK_FAIL: '密钥解锁失败',
  KEY_UNLOCK_FAILED: '密钥解锁失败',
  ACCESS: '跨院调阅',
  ACCESS_PRECHECK: '跨院调阅预检',
  ACCESS_EVALUATE: '权限网关评估',
  BREAK_GLASS: '紧急破窗调阅',
  EMERGENCY_REOPENED: '异议自动重开',
  VERIFY: '防篡改核验',
  VERIFY_RECORD: '防篡改核验',
  TAMPER_ATTACK: '模拟篡改演练',
  TAMPER_RESTORE: '篡改数据恢复',
  AUDIT_CLOSE: '监管合规裁决',
  UNRESTRICT_DOCTOR: '解除执业限制',
  FEEDBACK: '患者异议申诉',
  LOGIN: '身份认证登录',
  LOGOUT: '安全退出登录',
}

export function formatSupervisorAuditOp(op?: string | null): string {
  const raw = String(op || '').trim()
  if (!raw) return '-'
  return SUPERVISOR_AUDIT_OP_MAP[raw.toUpperCase()] || raw
}

const SUPERVISOR_AUDIT_RESULT_MAP: Readonly<Record<string, string>> = {
  SUCCESS: '已放行',
  ALLOWED: '已放行',
  COMPLETED: '已完成',
  PENDING: '处理中',
  PENDING_CHAIN_ANCHOR: '待链上补偿',
  PARTIAL: '部分完成',
  DEIDENTIFIED_PRECAUTION: '脱敏防护放行',
  INTERCEPTED: '安全拦截',
  DENIED: '已拦截',
  FAILED: '失败',
  REJECTED: '已驳回',
}

export function formatSupervisorAuditResult(res?: string | null): string {
  const raw = String(res || '').trim()
  if (!raw) return '-'
  return SUPERVISOR_AUDIT_RESULT_MAP[raw.toUpperCase()] || raw
}

const EMPTY_ICD_RE = /^(?:未编码|-|—|N\/A|未知|暂无)$/i

export function hasRealIcdCode(code?: string | null): boolean {
  const trimmed = String(code || '').trim()
  if (!trimmed) return false
  return !EMPTY_ICD_RE.test(trimmed)
}
