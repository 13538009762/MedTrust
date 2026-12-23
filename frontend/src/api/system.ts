import type { AxiosRequestConfig } from 'axios'
import client from './client'
import type {
  ApiEnvelope,
  BlockchainStatus,
  Hospital,
  Department,
  User,
  PagedUsersResp,
  CreateHospitalReq,
  UpdateHospitalReq,
  CreateDepartmentReq,
  UpdateDepartmentReq,
  CreateUserReq,
  UpdateUserReq,
  ResetPasswordReq,
  ListAccountRequestsResp,
  ReviewAccountRequestReq,
  ReviewAccountRequestResp,
  OffboardingWorkloadSummary,
  OffboardingExecResult,
  AdminResignUserReq,
} from '@/types'

export interface CreateUserResp {
  user: User
  temp_password?: string
  notice?: string
}

export interface ResetUserPasswordResp {
  user_id: number
  username: string
  temp_password?: string
  notice?: string
}

export function getBlockchainStatusApi(config?: AxiosRequestConfig): Promise<ApiEnvelope<BlockchainStatus>> {
  return client.get('/system/blockchain/status', config)
}

export function listHospitalsApi(): Promise<ApiEnvelope<Hospital[]>> {
  return client.get('/system/hospitals')
}

export function createHospitalApi(data: CreateHospitalReq): Promise<ApiEnvelope<Hospital>> {
  return client.post('/system/hospitals', data)
}

export function updateHospitalApi(id: number, data: UpdateHospitalReq): Promise<ApiEnvelope<Hospital>> {
  return client.put(`/system/hospitals/${id}`, data)
}

export function updateHospitalStatusApi(id: number, status: number | string): Promise<ApiEnvelope<unknown>> {
  return client.put(`/system/hospitals/${id}/status`, { status })
}

export function listDepartmentsApi(hospitalId?: number): Promise<ApiEnvelope<Department[]>> {
  const url = hospitalId ? `/system/departments?hospital_id=${hospitalId}` : '/system/departments'
  return client.get(url)
}

export function createDepartmentApi(data: CreateDepartmentReq): Promise<ApiEnvelope<Department>> {
  return client.post('/system/departments', data)
}

export function updateDepartmentApi(id: number, data: UpdateDepartmentReq): Promise<ApiEnvelope<Department>> {
  return client.put(`/system/departments/${id}`, data)
}

export function deleteDepartmentApi(id: number): Promise<ApiEnvelope<unknown>> {
  return client.delete(`/system/departments/${id}`)
}

export interface ListUsersParams {
  page?: number
  page_size?: number
  role?: string
  status?: string
  keyword?: string
}

export function listUsersApi(params?: ListUsersParams): Promise<ApiEnvelope<User[] | PagedUsersResp>> {
  return client.get('/system/users', params ? { params } : undefined)
}

export function createUserApi(data: CreateUserReq | Record<string, unknown>): Promise<ApiEnvelope<CreateUserResp>> {
  return client.post('/system/users', data)
}

export function updateUserApi(id: number | string, data: UpdateUserReq): Promise<ApiEnvelope<User>> {
  return client.put(`/system/users/${id}`, data)
}

export function unlockUserApi(id: number | string): Promise<ApiEnvelope<unknown>> {
  return client.post(`/system/users/${id}/unlock`)
}

export function resetUserPasswordApi(
  id: number | string,
  data?: ResetPasswordReq
): Promise<ApiEnvelope<ResetUserPasswordResp>> {
  return client.post(`/system/users/${id}/reset-password`, data ?? {})
}

export function updateUserStatusApi(id: number, status: string): Promise<ApiEnvelope<unknown>> {
  return client.put(`/system/users/${id}/status`, { status })
}

export function listDoctorsApi(hospitalId?: number): Promise<ApiEnvelope<User[]>> {
  const url = hospitalId ? `/system/doctors?hospital_id=${hospitalId}` : '/system/doctors'
  return client.get(url)
}

export interface ListAccountRequestsParams {
  status?: string
  request_type?: string
  keyword?: string
}

export function listAccountRequestsApi(params?: ListAccountRequestsParams): Promise<ApiEnvelope<ListAccountRequestsResp>> {
  return client.get('/system/account-requests', params ? { params } : undefined)
}

export function reviewAccountRequestApi(
  id: number,
  data: ReviewAccountRequestReq
): Promise<ApiEnvelope<ReviewAccountRequestResp>> {
  return client.post(`/system/account-requests/${id}/review`, data)
}

export function getUserOffboardingSummaryApi(id: number | string): Promise<ApiEnvelope<OffboardingWorkloadSummary>> {
  return client.get(`/system/users/${id}/offboarding-summary`)
}

export function resignUserApi(
  id: number | string,
  data: AdminResignUserReq
): Promise<ApiEnvelope<OffboardingExecResult>> {
  return client.post(`/system/users/${id}/resign`, data)
}
