/**
 * 用户与鉴权领域模型定义
 */
import type { InfectionAlert } from './clinical'

export type UserRole = 'doctor' | 'technician' | 'patient' | 'admin' | 'supervisor'
export type UserStatus = 'NORMAL' | 'RESTRICTED' | 'DISABLED'

export interface EmergencyProfileEditor {
  user_id: number
  name: string
  role: 'patient' | 'doctor' | string
  role_label: string
  title?: string
  hospital?: string
  department?: string
  updated_at?: string
}

export interface UpdateEmergencyProfileReq {
  blood_type: string
  allergies: string
  chronic_diseases: string
  emergency_contact: string
  emergency_phone: string
}

export interface User {
  id: number
  user_no: string
  username: string
  real_name: string
  role: UserRole
  hospital_id: number
  hospital_no?: string
  department_id: number
  title?: string
  phone?: string
  id_card?: string
  medical_key?: string
  medical_key_hash?: string
  must_change_pwd?: boolean
  locked_until?: string | null
  status: UserStatus
  deactivated_reason?: string
  deactivated_at?: string | null
  deactivation_note?: string
  hospital_name?: string
  hospital_status?: number
  department_name?: string
  has_medical_key?: boolean
  avatar?: string
  gender?: string
  age?: number
  infection_alert?: InfectionAlert | null
  failed_login_count?: number
  temp_password?: string
  blood_type?: string
  allergies?: string
  has_allergies?: boolean
  chronic_diseases?: string
  emergency_contact?: string
  emergency_phone?: string
  latest_vital_signs?: string
  emergency_profile_editor?: EmergencyProfileEditor | null
  derived_chronic_diseases?: string[]
  derived_allergy_clues?: string[]
  created_at?: string
  updated_at?: string
}

export interface LoginReq {
  username: string
  password: string
  captcha_id?: string
  captcha_token?: string
  captcha_answer?: string
}

export interface LoginResp {
  token: string
  user: User
  must_change_pwd?: boolean
}

export interface CaptchaResp {
  captcha_id?: string
  captcha_image?: string
  captcha_img?: string
  captcha_token?: string
}

export interface ChangePasswordReq {
  old_password: string
  new_password: string
}

export interface SetMedicalKeyReq {
  old_key?: string
  new_key: string
}

export interface CreateUserReq {
  username: string
  password?: string
  user_no?: string
  real_name: string
  role: UserRole
  hospital_id?: number
  department_id?: number
  title?: string
  phone?: string
  id_card?: string
  status?: UserStatus
}

export interface UpdateUserStatusReq {
  status: UserStatus
  deactivated_reason?: string
  deactivated_at?: string | null
  deactivation_note?: string
}

export interface UpdateUserReq {
  real_name?: string
  hospital_id?: number
  department_id?: number
  title?: string
  phone?: string
  id_card?: string
}

export interface ResetPasswordReq {
  new_password?: string
}

export type AccountRequestType = 'IDENTITY_UPDATE' | 'RESIGNATION_DEACTIVATE'
export type AccountRequestStatus = 'PENDING' | 'APPROVED' | 'REJECTED' | 'CANCELLED'

export interface OffboardingWorkloadSummary {
  pending_encounters: number
  pending_exam_orders: number
  active_authorizations: number
  pending_access_requests: number
  historical_records: number
}

export interface AccountChangeRequest {
  id: number
  request_no: string
  user_id: number
  user_role: UserRole | string
  hospital_id: number
  request_type: AccountRequestType
  old_real_name: string
  new_real_name: string
  old_id_card: string
  new_id_card: string
  reason: string
  proof_note: string
  handover_note: string
  status: AccountRequestStatus
  reviewer_id: number
  reviewer_name: string
  review_comment: string
  reviewed_at?: string | null
  fabric_tx_id?: string
  created_at: string
  updated_at: string
  username?: string
  user_no?: string
  current_real_name?: string
  current_title?: string
  hospital_name?: string
  department_name?: string
  user_status?: UserStatus
  deactivated_reason?: string
  offboarding_summary?: OffboardingWorkloadSummary
}

export interface SubmitAccountRequestReq {
  request_type: AccountRequestType
  new_real_name?: string
  new_id_card?: string
  reason: string
  proof_note?: string
  handover_note?: string
}

export interface ListAccountRequestsResp {
  list: AccountChangeRequest[]
  pending_count: number
}

export interface ReviewAccountRequestReq {
  decision: 'APPROVED' | 'REJECTED'
  review_comment?: string
  force_confirm?: boolean
}

export interface OffboardingExecResult {
  user_id: number
  user_no: string
  username: string
  hospital_id: number
  deactivated_at: string
  revoked_auth_count: number
  rejected_req_count: number
  cancelled_req_count: number
  summary?: OffboardingWorkloadSummary
}

export interface ReviewAccountRequestResp {
  request: AccountChangeRequest
  resign?: OffboardingExecResult | null
}

export interface AdminResignUserReq {
  reason: string
  handover_note?: string
  force_confirm?: boolean
}
