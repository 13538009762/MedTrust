import type { AxiosRequestConfig } from 'axios'
import client from './client'
import type {
  ApiEnvelope,
  MedicalRecord,
  MedicalExamOrder,
  RecordQueryParams,
  InfectionRiskSummary,
  User,
  UpdateEmergencyProfileReq,
} from '@/types'

export interface InitialEncounterResult {
  record?: MedicalRecord
  exam_orders?: MedicalExamOrder[]
  id?: number
  record_no?: string
}

export function listRecordsApi(params?: RecordQueryParams, config?: AxiosRequestConfig): Promise<ApiEnvelope<MedicalRecord[]>> {
  return client.get('/medical-records', { ...config, params })
}

export function getRecordDetailApi(id: number): Promise<ApiEnvelope<MedicalRecord>> {
  return client.get(`/medical-records/${id}`)
}

export function createRecordApi(data: FormData | Record<string, unknown>): Promise<ApiEnvelope<MedicalRecord>> {
  return client.post('/medical-records/upload', data, { timeout: 120000 })
}

export function downloadRecordApi(id: number): Promise<Blob> {
  return client.get(`/medical-records/${id}/download`, { responseType: 'blob', timeout: 120000 })
}

export function getRecordInfectionRisksApi(id: number): Promise<ApiEnvelope<InfectionRiskSummary>> {
  return client.get(`/medical-records/${id}/infection-risks`)
}

export function getPatientInfectionRisksApi(patientId: number): Promise<ApiEnvelope<InfectionRiskSummary>> {
  return client.get(`/patients/${patientId}/infection-risks`)
}

export function listPatientsApi(params?: { keyword?: string }): Promise<ApiEnvelope<User[]>> {
  return client.get('/patients', { params })
}

export function getPatientEmergencyProfileApi(patientId: number): Promise<ApiEnvelope<User>> {
  return client.get(`/patients/${patientId}/emergency-profile`)
}

export function updatePatientEmergencyProfileApi(
  patientId: number,
  data: UpdateEmergencyProfileReq,
): Promise<ApiEnvelope<User>> {
  return client.put(`/patients/${patientId}/emergency-profile`, data)
}

export function createInitialEncounterApi(
  payload: Record<string, unknown>,
): Promise<ApiEnvelope<InitialEncounterResult>> {
  return client.post('/encounters/initial', payload)
}

export function completeEncounterFinalApi(
  id: number,
  payload: Record<string, unknown>,
): Promise<ApiEnvelope<MedicalRecord>> {
  return client.post(`/encounters/${id}/complete`, payload)
}

export function listExamOrdersApi(params?: {
  status?: string
  hospital_id?: number
  patient_id?: number
  record_id?: number
}): Promise<ApiEnvelope<MedicalExamOrder[]>> {
  return client.get('/exam-orders', { params })
}

export function processExamOrderApi(id: number): Promise<ApiEnvelope<MedicalExamOrder | null>> {
  return client.post(`/exam-orders/${id}/process`)
}

export function completeExamOrderApi(id: number, data: FormData): Promise<ApiEnvelope<MedicalExamOrder>> {
  return client.post(`/exam-orders/${id}/complete`, data, { timeout: 120000 })
}
