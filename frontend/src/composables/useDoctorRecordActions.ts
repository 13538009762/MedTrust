/**
 * useDoctorRecordActions — DoctorRecordsView 通用操作抽取
 * 复用 useRecordFileActions 的附件/PDF/剪贴板能力，并叠加医生本院链上完整性核验与篡改预警。
 */
import { ref, type Ref } from 'vue'
import { ElMessage } from 'element-plus'
import { verifyRecordApi } from '@/api'
import { useRecordFileActions } from '@/composables/useRecordFileActions'
import { useTamperWarning } from '@/composables/useTamperWarning'
import { isErrorToastShown } from '@/utils/passwordPolicy'
import type { MedicalRecordRow, IntegrityVerifyResult } from '@/types/clinical'

export function useDoctorRecordActions(releasedRecord: Ref<MedicalRecordRow | null>) {
  const fileActions = useRecordFileActions(releasedRecord, { defaultCopyLabel: '内容' })
  const { promptTamperedRecordWarning } = useTamperWarning()

  // ── 链上完整性核验 ──
  const integrityDialogVisible = ref(false)
  const verifyingIntegrity = ref(false)
  const integrityResult = ref<IntegrityVerifyResult | null>(null)

  async function triggerVerifyRecordIntegrity(recordId: number) {
    if (!recordId) return
    verifyingIntegrity.value = true
    integrityResult.value = null
    integrityDialogVisible.value = true
    try {
      const res = await verifyRecordApi(recordId)
      if (res.code === 200 && res.data) {
        integrityResult.value = res.data as unknown as IntegrityVerifyResult
      } else {
        ElMessage.error(res.message || '核验异常')
      }
    } catch (err: unknown) {
      if (!isErrorToastShown(err)) {
        const e = err as { message?: string }
        ElMessage.error('链上完整性核验失败: ' + (e.message || '网络错误'))
      }
    } finally {
      verifyingIntegrity.value = false
    }
  }

  return {
    ...fileActions,
    // 篡改预警
    promptTamperedRecordWarning,
    // 链上核验
    integrityDialogVisible,
    verifyingIntegrity,
    integrityResult,
    triggerVerifyRecordIntegrity,
  }
}
