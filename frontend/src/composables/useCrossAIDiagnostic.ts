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

  function openCrossAIDiagnostic(targetRecord?: MedicalRecordRow) {
    let pid = targetRecord?.patient_id || Number(route.query.patient_id) || 0
    let pname = targetRecord?.patient_name || (route.query.patient_name as string) || ''
    const rows = results.value || []

    if (!pid && rows.length > 0) {
      const uniquePids = Array.from(
        new Set(rows.map((r) => r.patient_id).filter((id): id is number => typeof id === 'number' && id > 0))
      )
      if (uniquePids.length > 1) {
        ElMessage.warning('当前检索结果包含多位患者，请先按具体患者姓名或身份证号筛选后再发起 AI 跨期病程推演')
        return
      }
      if (uniquePids.length === 1) {
        pid = uniquePids[0]
      }
    }

    if (!pid) {
      ElMessage.warning('请先检索并选定具体患者或病历记录，再发起 AI 跨期病程推演')
      return
    }

    const matchedRec =
      (targetRecord && targetRecord.patient_id === pid ? targetRecord : undefined) ||
      rows.find((r) => r.patient_id === pid)

    pname = pname || matchedRec?.patient_name || ''

    crossTargetPatient.value = {
      id: pid,
      real_name: pname || '就诊患者',
      user_no:
        (route.query.user_no as string) ||
        (matchedRec as (MedicalRecordRow & { patient_user_no?: string }) | undefined)?.patient_user_no ||
        (pid ? `PAT-${pid}` : ''),
      gender: (route.query.gender as string) || matchedRec?.patient_gender || undefined,
      age: Number(route.query.age) || matchedRec?.patient_age || undefined,
    }

    crossAIDiagnosticVisible.value = true
  }

  return { crossAIDiagnosticVisible, crossTargetPatient, openCrossAIDiagnostic }
}