/**
 * 访问控制、授权凭证与调阅申请模型定义
 */

export interface Authorization {
  id: number
  auth_no: string
  patient_id: number
  auth_target_type: 'ALL_DOCTORS' | 'HOSPITAL' | 'DOCTOR' | 'PRIVATE'
  auth_target_id: number
  scope_type: 'ALL' | 'SINGLE'
  record_id: number
  start_time: string
  end_time: string
  status: 'ACTIVE' | 'REVOKING' | 'REVOKE_PENDING' | 'REVOKED' | 'REVOKE_FAILED' | 'NEEDS_RECONCILIATION' | 'EXPIRED' | string
  fabric_tx_id?: string
  revoke_tx_id?: string
  revoke_reason?: string
  revoke_error?: string
  chain_pending?: boolean
  operator_id?: number
  target_name?: string
  record_no?: string
  record_hospital_name?: string
  record_diagnosis?: string
  record_department?: string
  created_at?: string
  updated_at?: string
  deduplicated?: boolean
}

export interface AccessRequest {
  id: number
  request_no: string
  doctor_id: number
  doctor_title?: string
  record_id: number
  patient_id: number
  source_hospital_id?: number
  target_hospital_id?: number
  scope_type: 'ALL' | 'SINGLE' | string
  purpose: string
  days?: number
  risk_score?: number
  risk_level?: string
  risk_detail?: string
  status: 'PENDING' | 'APPROVED' | 'REJECTED' | 'EXPIRED' | string
  decision?: string
  doctor_name?: string
  doctor_hospital_name?: string
  patient_name?: string
  hospital_name?: string
  record_no?: string
  record_diagnosis?: string
  record_department?: string
  record_hospital_name?: string
  record_encounter_type?: string
  record_created_at?: string
  chief_complaint?: string
  symptoms?: string
  treatment_plan?: string
  risk_rules?: string[]
  expire_at?: string
  created_at?: string
  updated_at?: string
  deduplicated?: boolean
}

export interface SetRecordAccessPolicyReq {
  policy_type: 'ALL_DOCTORS' | 'HOSPITAL' | 'DOCTOR' | 'PRIVATE' | string
  auth_target_id?: number
  days?: number
}

export interface SetAllAccessPolicyReq {
  policy_type: 'ALL_DOCTORS' | 'HOSPITAL' | 'DOCTOR' | 'PRIVATE' | string
  auth_target_id?: number
  days?: number
  unlock_private_records?: boolean
}

export interface CreateAccessRequestReq {
  doctor_id?: number
  record_id?: number
  patient_id?: number
  scope_type?: 'ALL' | 'SINGLE'
  purpose?: string
  days?: number
  precheck_only?: boolean
}

export interface BatchAccessRequestReq {
  doctor_id?: number
  patient_id: number
  record_ids: number[]
  purpose?: string
  days?: number
}

export interface KeyUnlockVerifyReq {
  patient_id: number
  medical_key: string
  captcha_token?: string
  captcha_answer?: string
  purpose?: string
  days?: number
}

export interface KeyUnlockVerifyRecordReq {
  record_id: number
  medical_key: string
  captcha_token?: string
  captcha_answer?: string
  purpose?: string
  days?: number
}

export interface RevokeAuthorizationReq {
  reason?: string
}
