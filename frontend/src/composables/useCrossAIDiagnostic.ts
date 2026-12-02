// WP-16: AI 跨期全景病程推演弹窗状态
import { ref, type Ref } from 'vue'
import { ElMessage } from 'element-plus'
import type { RouteLocationNormalizedLoaded } from 'vue-router'
import type { MedicalRecordRow, CrossTargetPatient } from '@/types/clinical'

export function useCrossAIDiagnostic(
  route: RouteLocationNormalizedLoaded,
  results: Ref<MedicalRecordRow[]>
) {
  const crossAIDiagnosticVisible = ref(false)
  const crossTargetPatient = ref<CrossTargetPatient>({
    id: 0,
    real_name: '',
    user_no: '',
  })

  function openCrossAIDiagnostic() {
    let pid = Number(route.query.patient_id) || 0
    let pname = (route.query.patient_name as string) || ''
    const firstRec = results.value?.length > 0 ? results.value[0] : undefined

    if (!pid && firstRec) {
      pid = firstRec.patient_id || 0
      pname = pname || firstRec.patient_name || ''
    }

    if (!pid) {
      ElMessage.warning('请先检索并选定具体患者或病历记录，再发起 AI 跨期病程推演')
      return
    }

    crossTargetPatient.value = {
      id: pid,
      real_name: pname || '就诊患者',
      user_no: (route.query.id_card as string) || '',
      gender: (route.query.gender as string) || firstRec?.patient_gender || undefined,
      age: Number(route.query.age) || firstRec?.patient_age || undefined,
    }

    crossAIDiagnosticVisible.value = true
  }

  return { crossAIDiagnosticVisible, crossTargetPatient, openCrossAIDiagnostic }
}