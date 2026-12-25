/**
 * 审计日志、区块链与系统看板监控模型定义
 */
import type { User } from './user'

export interface AuditLog {
  id: number
  log_id?: string
  user_id: number
  operation_type: string
  target_type: string
  target_id: string
  hospital_id: number
  result: 'SUCCESS' | 'FAILED' | 'INTERCEPTED' | string
  risk_level: 'LOW' | 'MEDIUM' | 'HIGH' | string
  risk_score?: number
  source?: string
  reason?: string
  ip_address: string
  user_agent?: string
  fabric_tx_id?: string
  user_name?: string
  hospital_name?: string
  created_at: string
}

export interface BlockchainTransaction {
  id: number
  tx_id: string
  business_type: string
  business_id: string
  block_no: number
  channel_name?: string
  chaincode_name?: string
  status: string
  created_at: string
}

export interface BlockchainStatus {
  mode: 'fabric' | 'mock' | string
  connected: boolean
  network?: string
  chaincode?: string
  peer?: string
  latest_block: number
  message?: string
  ipfs_mode?: 'live' | 'mock' | string
  ipfs_connected?: boolean
  ipfs_message?: string
  gateway_msp_id?: string
  gateway_endpoint?: string
  gateway_tls_enabled?: boolean
}

export interface HospStat {
  name: string
  count: number
}

export interface RiskStat {
  risk_level: string
  count: number
}

export interface DayTrend {
  date: string
  flow_count: number
  intercept_count: number
}

export interface DashboardOverview {
  total_records: number
  total_emergencies: number
  pending_audits: number
  total_logs: number
  total_tx: number
  block_height: number
  hosp_stats: HospStat[]
  risk_stats: RiskStat[]
  throughput_trend: DayTrend[]
  total_intercepted: number
  tampered_count: number
  verified_count: number
  verification_pass_rate: number
}

export interface HospitalFlowItem {
  source: string
  target: string
  value: number
}

export interface AuthFunnelStats {
  total: number
  handled: number
  approved: number
  active: number
}

export interface NotificationItem {
  id: number
  biz_key?: string
  type: string
  title: string
  message: string
  created_at: string
  payload?: Record<string, unknown>
}

export interface BlockchainTxListResp {
  list: BlockchainTransaction[]
  total: number
  page: number
  page_size: number
}

export interface PagedUsersResp {
  list: User[]
  total: number
  page: number
  page_size: number
  role_counts?: Record<string, number>
}

export interface VerificationStageItem {
  stage_name: string
  passed: boolean
  local_val: string
  chain_val: string
  detail: string
}

export interface VerificationResult {
  record_id: number
  record_no: string
  calculated_hash: string
  chain_hash: string
  verified: boolean
  is_tampered?: boolean
  tamper_reason?: string
  sync_status?: string
  cid: string
  fabric_tx_id: string
  block_height: number
  raw_asset?: Record<string, unknown>
  stages: VerificationStageItem[]
  message: string
}
