/**
 * 电子病历与附件领域模型定义
 */
import type { InfectionAlert, InfectionDisease } from './clinical'

export interface MedicalFile {
  id: number
  record_id: number
  file_name: string
  file_size: number
  file_type: string
  ipfs_cid: string
  ipfs_hash?: string
  file_hash?: string
  encrypted_key?: string
  checksum_sha256?: string
  is_compressed?: boolean
  created_at?: string
}

export interface MedicalRecord {
  id: number
  record_no: string
  patient_id: number
  doctor_id: number
  hospital_id: number
  department_id: number
  title: string
  diagnosis: string
  chief_complaint?: string
  symptoms?: string
  present_illness?: string
  onset_time?: string
  onsetTime?: string
  duration?: string
  etiology?: string
  treatment_plan?: string
  vital_signs?: string
  initial_diagnosis?: string
  diagnostic_basis?: string
  need_exam?: boolean
  exam_items?: string
  exam_reason?: string
  exam_result?: string
  exam_doctor?: string
  exam_time?: string
  encounter_type?: string
  status?: string
  sync_status?: string
  sync_error?: string
  data_type: string // EMR, REPORT, IMAGE
  ipfs_cid?: string
  file_hash?: string
  encrypted_symmetric_key?: string
  key_derivation_algorithm?: string
  fabric_tx_id?: string
  block_height?: number
  integrity_status?: string
  is_tampered?: boolean
  verified?: boolean
  chain_hash?: string
  current_hash?: string
  tamper_reason?: string
  has_access?: boolean
  access_type?: string
  sharing_scope?: string
  sharing_summary?: string
  active_auth_id?: number
  active_auth_target_type?: string
  active_auth_target_id?: number
  active_auth_target_name?: string
  patient_name?: string
  patient_id_card?: string
  patient_phone?: string
  patient_gender?: string
  patient_age?: number
  patient_user_no?: string
  doctor_name?: string
  hospital_name?: string
  department_name?: string
  files?: MedicalFile[]
  infection_alert?: InfectionAlert | null
  created_at?: string
  updated_at?: string
}

export interface MedicalExamOrder {
  id: number
  order_no: string
  record_id: number
  record_no?: string
  patient_id: number
  doctor_id?: number
  hospital_id: number
  department_name?: string
  exam_item?: string
  exam_reason?: string
  order_type?: string
  item_name?: string
  status: string // PENDING, PROCESSING, COMPLETED
  priority?: string
  technician_id?: number
  technician_name?: string
  technician_hospital_name?: string
  exam_result?: string
  exam_conclusion?: string
  executed_at?: string | null
  report_file_name?: string
  report_file_type?: string
  ipfs_cid?: string
  file_hash?: string
  file_id?: number
  result_summary?: string
  doctor_name?: string
  patient_name?: string
  patient_id_card?: string
  patient_phone?: string
  hospital_name?: string
  patient_chief_complaint?: string
  patient_initial_diagnosis?: string
  patient_diagnostic_basis?: string
  patient_vital_signs?: string
  encounter_type?: string
  created_at?: string
  updated_at?: string
}

export interface RecordQueryParams {
  patient_id?: number
  hospital_id?: number
  exclude_hospital_id?: number
  only_cross?: boolean
  only_cross_accessed?: boolean
  data_type?: string
  keyword?: string
  page?: number
  page_size?: number
}

export type InfectionRiskItem = InfectionDisease

export type InfectionDiseaseInfo = InfectionDisease

export type InfectionRiskSummary = InfectionAlert
