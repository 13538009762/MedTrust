import client from './client'
import type {
  ApiEnvelope,
  User,
  LoginReq,
  LoginResp,
  CaptchaResp,
  AccountChangeRequest,
  SubmitAccountRequestReq,
  UpdateEmergencyProfileReq,
} from '@/types'

export function loginApi(data: LoginReq): Promise<ApiEnvelope<LoginResp>> {
  return client.post('/auth/login', data)
}

export function registerApi(data: Record<string, unknown>): Promise<ApiEnvelope<User>> {
  return client.post('/auth/register', data)
}

export function logoutApi(): Promise<ApiEnvelope<unknown>> {
  return client.post('/auth/logout', undefined, { silent: true })
}

export function createSSETicketApi(): Promise<ApiEnvelope<{ ticket: string; expires_in: number }>> {
  return client.post('/auth/ticket', undefined, { silent: true })
}

export function getCaptchaApi(): Promise<ApiEnvelope<CaptchaResp>> {
  return client.get('/auth/captcha')
}

export function getMeApi(options?: { silent?: boolean }): Promise<ApiEnvelope<User>> {
  return client.get('/auth/profile', options)
}

export interface UpdatePasswordResp {
  token?: string
  user?: User
}

export function updatePasswordApi(data: { old_password?: string; new_password: string }): Promise<ApiEnvelope<UpdatePasswordResp | null>> {
  return client.put('/auth/password', data)
}

export function updateMedicalKeyApi(data: { old_key?: string; new_key: string }): Promise<ApiEnvelope<unknown>> {
  return client.put('/auth/medical-key', data)
}

export function updateProfileApi(data: Record<string, unknown>): Promise<ApiEnvelope<User>> {
  return client.put('/auth/profile', data)
}

export function updateMyEmergencyProfileApi(data: UpdateEmergencyProfileReq): Promise<ApiEnvelope<User>> {
  return client.put('/auth/emergency-profile', data)
}

export function updateAvatarApi(data: { avatar: string } | string): Promise<ApiEnvelope<User>> {
  const payload = typeof data === 'string' ? { avatar: data } : data
  return client.put('/auth/avatar', payload)
}

export function listMyAccountRequestsApi(): Promise<ApiEnvelope<AccountChangeRequest[]>> {
  return client.get('/auth/account-requests')
}

export function submitAccountRequestApi(data: SubmitAccountRequestReq): Promise<ApiEnvelope<AccountChangeRequest>> {
  return client.post('/auth/account-requests', data)
}

export function cancelMyAccountRequestApi(id: number): Promise<ApiEnvelope<null>> {
  return client.post(`/auth/account-requests/${id}/cancel`)
}
