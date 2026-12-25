import type { MedicalRecordRow } from '../types/clinical'

export interface CertChainBadgeInfo {
  tagType: 'danger' | 'success' | 'warning'
  tagLabel: string
  consensusText: string
  pdfBannerType: 'danger' | 'success' | 'warning'
  pdfBannerLabel: string
  pdfFooterNote: string
  isAnchored: boolean
}

export type CertChainRecordInput = Pick<
  MedicalRecordRow,
  'is_tampered' | 'verified' | 'fabric_tx_id' | 'ipfs_cid' | 'file_hash' | 'files'
>

/**
 * 依据真实链上存证/核验字段动态生成数字证书与红头 PDF 顶部状态徽章，
 * 避免硬编码“联盟链共识已上链”或“密文解密验证通过”。
 */
export function resolveCertChainBadge(
  record: CertChainRecordInput | null | undefined,
): CertChainBadgeInfo {
  const isTampered = Boolean(record?.is_tampered)
  const hasTx = Boolean(record?.fabric_tx_id && String(record.fabric_tx_id).trim())
  const hasCid = Boolean(record?.ipfs_cid || record?.files?.some((f) => Boolean(f.ipfs_cid)))
  const hasHash = Boolean(record?.file_hash || record?.files?.some((f) => Boolean(f.file_hash)))

  if (isTampered) {
    return {
      tagType: 'danger',
      tagLabel: '链上比对异常',
      consensusText: '指纹比对不匹配',
      pdfBannerType: 'danger',
      pdfBannerLabel: '底层数据已被篡改 · 链上存证核验失败 (不可采信)',
      pdfFooterNote: '警告：该病历链下数据与 Hyperledger Fabric 存证指纹不匹配，严禁直接采信',
      isAnchored: false,
    }
  }

  if (hasTx && (Boolean(record?.verified) || hasCid || hasHash)) {
    return {
      tagType: 'success',
      tagLabel: '联盟链共识已上链',
      consensusText: 'Raft (etcdraft) 已确认',
      pdfBannerType: 'success',
      pdfBannerLabel: '密文解密验证通过',
      pdfFooterNote: '本病历经 Hyperledger Fabric 真实存证，数字签名抗抵赖、防篡改',
      isAnchored: true,
    }
  }

  if (hasTx) {
    return {
      tagType: 'warning',
      tagLabel: '已上链 · 待复核',
      consensusText: '已提交待复核',
      pdfBannerType: 'warning',
      pdfBannerLabel: '已上链存证（待完整性复核）',
      pdfFooterNote: '本病历已提交 Hyperledger Fabric 存证，建议点击链上完整性核验复查',
      isAnchored: true,
    }
  }

  return {
    tagType: 'warning',
    tagLabel: '待同步上链',
    consensusText: '待共识确认',
    pdfBannerType: 'warning',
    pdfBannerLabel: '院内明文预览（待同步上链）',
    pdfFooterNote: '本病历尚未完成链上共识存证，归档后将写入 Hyperledger Fabric 联盟链',
    isAnchored: false,
  }
}

export function isAuditAllowedResult(result?: string | null): boolean {
  const normalized = String(result || '').trim().toUpperCase()
  return normalized === 'SUCCESS' || normalized === 'ALLOWED'
}

export function isAuditInterceptedResult(result?: string | null): boolean {
  const normalized = String(result || '').trim().toUpperCase()
  return normalized === 'INTERCEPTED' || normalized === 'DENIED' || normalized === 'BLOCKED'
}

export function formatPatientAuditResult(result?: string | null): string {
  if (isAuditAllowedResult(result)) return '已放行'
  if (isAuditInterceptedResult(result)) return '已拦截'
  if (String(result || '').trim().toUpperCase() === 'PENDING_CHAIN_ANCHOR') return '存证补偿中'
  return result || '-'
}

const PATIENT_AUDIT_OP_MAP: Readonly<Record<string, string>> = {
  LIST_RECORDS: '查询病历列表',
  VIEW_RECORD: '查阅病历详情',
  READ_RECORD: '查阅病历详情',
  GET_RECORD: '查阅病历详情',
  VIEW_DETAIL: '查阅病历详情',
  DOWNLOAD_RECORD: '下载病历凭证',
  DOWNLOAD_FILE: '下载病历凭证',
  CREATE_RECORD: '新建就诊病历',
  CREATE_ENCOUNTER: '新建就诊病历',
  UPDATE_RECORD: '更新/终审病历',
  COMPLETE_FINAL: '更新/终审病历',
  KEY_UNLOCK_SUCCESS: '现场密钥解锁',
  KEY_UNLOCK_FAIL: '现场密钥校验失败',
  KEY_UNLOCK_FAILED: '现场密钥校验失败',
  ACCESS_PRECHECK: '跨院调阅预检',
  ACCESS_EVALUATE: '权限网关评估',
  GRANT_CONSENT: '同意授权申请',
  APPROVE_CONSENT: '同意授权申请',
  REJECT_CONSENT: '拒绝授权申请',
  REVOKE_CONSENT: '撤销已有授权',
  REQUEST_CONSENT: '发起授权申请',
  VERIFY_RECORD: '链上完整性核验',
  TAMPER_CHECK: '链上完整性核验',
  LOGIN: '账号登录',
  LOGOUT: '退出登录',
}

export function formatPatientAuditOperation(op?: string | null): string {
  const raw = String(op || '').trim()
  if (!raw) return '-'
  const upper = raw.toUpperCase()
  if (upper.includes('BREAK_GLASS') || upper.includes('EMERGENCY')) {
    return '急救破窗调阅'
  }
  return PATIENT_AUDIT_OP_MAP[upper] || raw
}

export function formatAuditRiskLevel(level?: string | null): string {
  const upper = String(level || '').trim().toUpperCase()
  if (upper === 'CRITICAL') return '极高风险'
  if (upper === 'HIGH') return '高风险'
  if (upper === 'MEDIUM') return '中风险'
  return '低风险'
}

const PATIENT_AUDIT_TARGET_MAP: Readonly<Record<string, string>> = {
  RECORD: '医疗病历档案',
  CONSENT: '跨院授权记录',
  PATIENT: '个人健康档案',
  USER: '账号会话',
  AUTH: '账号会话',
  EXAM: '医技检查报告',
}

export function formatPatientAuditTarget(
  targetType?: string | null,
  targetId?: string | number | null,
): string {
  const typeKey = String(targetType || '').trim().toUpperCase()
  const label = PATIENT_AUDIT_TARGET_MAP[typeKey] || (String(targetType || '').trim() || '医疗数据')
  const idText = targetId === null || targetId === undefined ? '' : String(targetId).trim()
  if (idText && /^(ENC|MR-|REC-|ORD)/i.test(idText)) {
    return `${label} (${idText})`
  }
  return label
}

export interface SelfRoutineQueryInput {
  operation_type?: string
  result?: string
  user_id?: number
  operator_name?: string
  user_name?: string
}

export function isSelfRoutineListQuery(
  row: SelfRoutineQueryInput,
  currentUserId?: number,
  currentUserName?: string,
): boolean {
  if (String(row.operation_type || '').trim().toUpperCase() !== 'LIST_RECORDS') {
    return false
  }
  if (!isAuditAllowedResult(row.result)) {
    return false
  }
  const idMatches = currentUserId !== undefined && row.user_id === currentUserId
  const normalizedName = String(currentUserName || '').trim()
  const nameMatches = Boolean(
    normalizedName && (row.operator_name === normalizedName || row.user_name === normalizedName),
  )
  return idMatches || nameMatches
}

const MASKED_CLINICAL_RE = /^【(?:未取得|受控|已脱敏|无权限)|未取得患者授权|未授权掩码|脱敏保护/
const EMPTY_PLACEHOLDER_RE = /^(?:-|—|未录入|未登记|待同步|暂无)$/

export function isMaskedClinicalValue(val?: unknown): boolean {
  if (typeof val !== 'string') return false
  return MASKED_CLINICAL_RE.test(val.trim())
}

export function isRealClinicalValue(val?: unknown): boolean {
  if (typeof val !== 'string') return false
  const trimmed = val.trim()
  if (!trimmed) return false
  if (isMaskedClinicalValue(trimmed)) return false
  if (EMPTY_PLACEHOLDER_RE.test(trimmed)) return false
  return true
}

export interface TimelineAadInput {
  patient_name?: string
  patient_id?: number | string
  record_no?: string
}

export function formatTimelineAad(record?: TimelineAadInput | null): string {
  const recordNo = record?.record_no || '—'
  if (isRealClinicalValue(record?.patient_name)) {
    return `patient:${record?.patient_id ?? '—'}|record:${recordNo}`
  }
  return `patient:***|record:${recordNo}`
}

export interface TopologyNodeInfo {
  name: string
  msp: string
  peer: string
  tlsVersion: string
  isIndependentPeer: boolean
  dotClass: 'dot-green' | 'dot-amber' | 'dot-red'
  statusLabel: string
  statusTextClass: 'text-emerald-700' | 'text-amber-700' | 'text-red-600'
}

export function resolveTopologyNodeInfo(
  hospital: { id?: number; name: string },
  index: number,
  status: {
    mode?: string
    connected?: boolean
    peer?: string
    gateway_msp_id?: string
    gateway_endpoint?: string
    gateway_tls_enabled?: boolean
  },
): TopologyNodeInfo {
  const orgNum = hospital.id || index + 1
  const msp = `Org${orgNum}MSP`
  const isMock = status.mode === 'mock'
  const isGatewayNode = isMock
    ? false
    : status.gateway_msp_id
      ? msp === status.gateway_msp_id
      : orgNum === 1
  const isIndependentPeer = isGatewayNode

  let peer: string
  if (isGatewayNode) {
    const endpoint = (status.gateway_endpoint || '').trim()
    const peerHost = (status.peer || '').trim()
    if (peerHost && endpoint && peerHost !== endpoint) {
      peer = `${peerHost} (${endpoint})`
    } else {
      peer = endpoint || peerHost || '已配置 Fabric 网关节点'
    }
  } else if (isMock) {
    peer = '本地模拟账本（无真实 Peer 节点）'
  } else {
    peer = '经联盟网关共享通道接入（未配置逐节点独立探活）'
  }

  const name = isGatewayNode
    ? `${hospital.name}（网关直连节点）`
    : isMock
      ? `${hospital.name}（模拟成员）`
      : `${hospital.name}（联盟成员机构）`

  let tlsVersion: string
  if (isMock) {
    tlsVersion = '本地模拟模式（无 TLS）'
  } else if (isGatewayNode) {
    tlsVersion =
      status.gateway_tls_enabled === true
        ? 'TLS 已启用（网关实配证书）'
        : status.gateway_tls_enabled === false
          ? '未启用 TLS'
          : '以网关配置为准'
  } else {
    tlsVersion =
      status.gateway_tls_enabled === true
        ? '经联盟网关 TLS 通道代理'
        : '以联盟网关配置为准'
  }

  if (status.mode === 'fabric' && status.connected) {
    if (isGatewayNode) {
      return {
        name,
        msp,
        peer,
        tlsVersion,
        isIndependentPeer,
        dotClass: 'dot-green',
        statusLabel: 'Fabric 网关直连在线（已探活）',
        statusTextClass: 'text-emerald-700',
      }
    }
    return {
      name,
      msp,
      peer,
      tlsVersion,
      isIndependentPeer,
      dotClass: 'dot-amber',
      statusLabel: '联盟通道成员机构（共享网关在线，未逐节点探活）',
      statusTextClass: 'text-amber-700',
    }
  }

  if (isMock) {
    return {
      name,
      msp,
      peer,
      tlsVersion,
      isIndependentPeer,
      dotClass: 'dot-amber',
      statusLabel: '本地模拟账本模式（非真实共识）',
      statusTextClass: 'text-amber-700',
    }
  }

  return {
    name,
    msp,
    peer,
    tlsVersion,
    isIndependentPeer,
    dotClass: 'dot-red',
    statusLabel: 'Fabric 网关节点离线',
    statusTextClass: 'text-red-600',
  }
}
