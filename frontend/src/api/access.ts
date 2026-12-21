import client from './client'
import type {
  ApiEnvelope,
  Authorization,
  AccessRequest,
  CreateAccessRequestReq,
  BatchAccessRequestReq,
  KeyUnlockVerifyReq,
  KeyUnlockVerifyRecordReq,
  EmergencyUnlockReq,
  EmergencySingleUnlockReq,
  PatientEmergencyFeedbackReq,
  SetRecordAccessPolicyReq,
  SetAllAccessPolicyReq,
} from '@/types'

export function listAuthorizationsApi(): Promise<ApiEnvelope<Authorization[]>> {
  return client.get('/authorizations')
}

export function createAuthorizationApi(payload: Record<string, unknown>): Promise<ApiEnvelope<Authorization>> {
  return client.post('/authorizations', payload)
}

export function revokeAuthorizationApi(id: number): Promise<ApiEnvelope<unknown>> {
  return client.delete(`/authorizations/${id}`)
}

export function revokeAllAuthorizationsApi(): Promise<ApiEnvelope<unknown>> {
  return client.delete('/authorizations/revoke-all')
}

export function retryRevokeApi(id: number): Promise<ApiEnvelope<unknown>> {
  return client.post(`/authorizations/${id}/retry-revoke`)
}

export function retryAllFailedRevokesApi(): Promise<ApiEnvelope<unknown>> {
  return client.post('/authorizations/retry-failed-revokes')
}

export function setRecordAccessPolicyApi(id: number, data: SetRecordAccessPolicyReq): Promise<ApiEnvelope<unknown>> {
  return client.post(`/medical-records/${id}/access-policy`, data)
}

export function setBatchAccessPolicyApi(data: SetAllAccessPolicyReq): Promise<ApiEnvelope<unknown>> {
  return client.post('/medical-records/batch-access-policy', data)
}

export function listPendingAccessRequestsApi(): Promise<ApiEnvelope<AccessRequest[]>> {
  return client.get('/access/requests/pending')
}

export function createAccessRequestApi(data: CreateAccessRequestReq): Promise<ApiEnvelope<AccessRequest>> {
  return client.post('/access/requests', data)
}

export function applyConsentRequestApi(data: Record<string, unknown>): Promise<ApiEnvelope<unknown>> {
  return client.post('/access/requests/apply-consent', data)
}

export function batchConsentRequestApi(data: BatchAccessRequestReq | Record<string, unknown>): Promise<ApiEnvelope<unknown>> {
  return client.post('/access/batch-consent', data)
}

export function approveAccessRequestApi(id: number, days?: number): Promise<ApiEnvelope<unknown>> {
  const payload = typeof days === 'number' && Number.isFinite(days) ? { days } : undefined
  return client.post(`/access/requests/${id}/approve`, payload)
}

export function rejectAccessRequestApi(id: number): Promise<ApiEnvelope<unknown>> {
  return client.post(`/access/requests/${id}/reject`)
}

export interface BatchProcessConsentReq {
  request_ids?: number[]
  all?: boolean
}

export function batchApproveAccessRequestsApi(data: BatchProcessConsentReq): Promise<ApiEnvelope<{
  total_count: number
  success_count: number
  failed_count: number
  auth_nos?: string[]
  errors?: string[]
}>> {
  return client.post('/access/requests/batch-approve', data)
}

export function batchRejectAccessRequestsApi(data: BatchProcessConsentReq): Promise<ApiEnvelope<{
  total_count: number
  success_count: number
  failed_count: number
  errors?: string[]
}>> {
  return client.post('/access/requests/batch-reject', data)
}

export function unlockByKeyApi(data: KeyUnlockVerifyRecordReq): Promise<ApiEnvelope<unknown>> {
  return client.post('/access/requests/unlock-by-key', data)
}

export function unlockPatientKeyApi(data: KeyUnlockVerifyReq): Promise<ApiEnvelope<unknown>> {
  return client.post('/access/unlock-patient-key', data)
}

export function breakGlassAccessApi(data: EmergencySingleUnlockReq | Record<string, unknown>): Promise<ApiEnvelope<unknown>> {
  return client.post('/access/break-glass', data)
}

export function breakGlassEmergencyBatchApi(data: EmergencyUnlockReq | Record<string, unknown>): Promise<ApiEnvelope<unknown>> {
  return client.post('/access/emergency-batch', data)
}

export function submitBreakGlassFeedbackApi(data: PatientEmergencyFeedbackReq | Record<string, unknown>): Promise<ApiEnvelope<unknown>> {
  return client.post('/access/break-glass/patient-feedback', data)
}
