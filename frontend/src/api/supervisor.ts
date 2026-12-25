import type { AxiosRequestConfig } from 'axios'
import client from './client'
import type {
  ApiEnvelope,
  DashboardOverview,
  EmergencyAccessEvent,
  AuditLog,
  VerificationResult,
  AuditEmergencyReq,
  LiftDoctorRestrictionReq,
  HospitalFlowItem,
  AuthFunnelStats,
  BlockchainTransaction,
  BlockchainTxListResp,
  PaginationResult,
} from '@/types'

export function getSupervisorOverviewApi(): Promise<ApiEnvelope<DashboardOverview>> {
  return client.get('/supervisor/overview')
}

export function getAccessHeatmapApi(): Promise<ApiEnvelope<[number, number, number][]>> {
  return client.get('/supervisor/access-heatmap')
}

export function getHospitalFlowApi(): Promise<ApiEnvelope<HospitalFlowItem[]>> {
  return client.get('/supervisor/hospital-flow')
}

export function getAuthFunnelApi(): Promise<ApiEnvelope<AuthFunnelStats>> {
  return client.get('/supervisor/auth-funnel')
}

export function listEmergencyEventsApi(status?: string): Promise<ApiEnvelope<EmergencyAccessEvent[]>> {
  return client.get('/supervisor/emergency-events', {
    params: status ? { status } : undefined,
  })
}

export function auditEmergencyEventApi(
  eventNo: string,
  data: AuditEmergencyReq,
): Promise<ApiEnvelope<EmergencyAccessEvent | null>> {
  return client.post(`/supervisor/emergency-events/${encodeURIComponent(eventNo)}/audit`, data)
}

export function liftDoctorRestrictionApi(
  data: LiftDoctorRestrictionReq,
): Promise<ApiEnvelope<{ doctor_id?: number; status?: string } | null>> {
  return client.post('/supervisor/lift-doctor-restriction', data)
}

export function listBlockchainTransactionsApi(
  page = 1,
  pageSize = 30,
  config?: AxiosRequestConfig,
): Promise<ApiEnvelope<BlockchainTxListResp | BlockchainTransaction[]>> {
  return client.get('/blockchain/transactions', {
    ...config,
    params: { ...config?.params, page, page_size: pageSize },
  })
}

export function listAuditLogsApi(
  params?: {
    operation_type?: string
    risk_level?: string
    keyword?: string
    page?: number
    page_size?: number
  },
  config?: AxiosRequestConfig,
): Promise<ApiEnvelope<AuditLog[] | PaginationResult<AuditLog>>> {
  return client.get('/audit-logs', { ...config, params })
}

export function verifyRecordApi(recordId: number): Promise<ApiEnvelope<VerificationResult>> {
  return client.post(`/verification/${recordId}`)
}

export function simulateTamperRecordApi(recordId: number): Promise<ApiEnvelope<VerificationResult>> {
  return client.post(`/verification/simulate-tamper/${recordId}`)
}

export function restoreRecordApi(recordId: number): Promise<ApiEnvelope<VerificationResult>> {
  return client.post(`/verification/restore/${recordId}`)
}
