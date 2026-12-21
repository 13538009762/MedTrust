/**
 * useDoctorRecordActions — DoctorRecordsView 通用操作抽取
 * 文件下载 / 复制 / PDF 预览 / 篡改预警 / 链上核验 复用逻辑
 */
import { ref, type Ref } from 'vue'
import { ElMessage } from 'element-plus'
import { verifyRecordApi, downloadRecordApi, getPatientInfectionRisksApi } from '@/api'
import { buildMedicalFileViewUrl, buildMedicalFileDownloadUrl } from '@/utils/secureFileUrl'
import { useTamperWarning } from '@/composables/useTamperWarning'
import { isErrorToastShown } from '@/utils/passwordPolicy'
import type { MedicalRecordRow, IntegrityVerifyResult } from '@/types/clinical'

export function useDoctorRecordActions(releasedRecord: Ref<MedicalRecordRow | null>) {
  const { promptTamperedRecordWarning } = useTamperWarning()
  // ── PDF 预览 & 影像弹窗 ──
  const pdfPreviewVisible = ref(false)
  const previewingRecord = ref<MedicalRecordRow | null>(null)

  const imageModalVisible = ref(false)
  const imageModalUrl = ref('')
  const imageModalTitle = ref('')
  const imageModalFileId = ref<number | null>(null)

  let pdfPreviewSeq = 0

  async function openImageModal(file: { id: number; file_name?: string }) {
    try {
      imageModalFileId.value = file.id
      imageModalUrl.value = await buildMedicalFileViewUrl(file.id)
      imageModalTitle.value = file.file_name || '医学检查图像'
      imageModalVisible.value = true
    } catch (err: unknown) {
      if (!isErrorToastShown(err)) {
        const e = err as { message?: string }
        ElMessage.error(e?.message || '加载医学图像预览失败，请稍后重试')
      }
    }
  }

  // 一次性票据只能消费一次：下载时重新申领，不能复用 <img> 已用过的 URL。
  // 传入 file 时下载该附件；不传则下载当前大图弹窗对应附件。
  async function downloadImageFile(file?: { id: number; file_name?: string }) {
    const fileId = file?.id ?? imageModalFileId.value
    if (fileId === null || fileId === undefined) return
    try {
      const url = await buildMedicalFileDownloadUrl(fileId)
      downloadFileDirect(url, file?.file_name || imageModalTitle.value)
    } catch (err: unknown) {
      if (!isErrorToastShown(err)) {
        const e = err as { message?: string }
        ElMessage.error(e?.message || '下载医学附件失败，请稍后重试')
      }
    }
  }

  async function openAttachmentFile(file: { id: number; file_name?: string }) {
    if (!file?.id) return
    try {
      const url = await buildMedicalFileViewUrl(file.id)
      window.open(url, '_blank', 'noopener,noreferrer')
    } catch (err: unknown) {
      if (!isErrorToastShown(err)) {
        const e = err as { message?: string }
        ElMessage.error(e?.message || '预览医学附件失败，请稍后重试')
      }
    }
  }

  async function downloadAttachmentFile(file: { id: number; file_name?: string }) {
    if (!file?.id) return
    try {
      const url = await buildMedicalFileDownloadUrl(file.id)
      downloadFileDirect(url, file.file_name || 'medical_attachment')
    } catch (err: unknown) {
      if (!isErrorToastShown(err)) {
        const e = err as { message?: string }
        ElMessage.error(e?.message || '下载医学附件失败，请稍后重试')
      }
    }
  }

  function downloadFileDirect(url: string, fileName?: string) {
    const a = document.createElement('a')
    a.href = url
    a.download = fileName || 'medical_file'
    a.target = '_blank'
    document.body.appendChild(a)
    a.click()
    document.body.removeChild(a)
  }

  async function openPdfPreview(rec: MedicalRecordRow | null) {
    if (!rec) return
    const seq = ++pdfPreviewSeq
    const clonedRec: MedicalRecordRow = { ...rec }
    previewingRecord.value = clonedRec
    if (!clonedRec.infection_alert && clonedRec.patient_id) {
      try {
        const riskRes = await getPatientInfectionRisksApi(clonedRec.patient_id)
        if (seq !== pdfPreviewSeq) return
        if (riskRes.code === 200 && riskRes.data?.has_risk) {
          previewingRecord.value = {
            ...clonedRec,
            infection_alert: riskRes.data as unknown as typeof clonedRec.infection_alert,
          }
        }
      } catch {}
    }
    if (seq !== pdfPreviewSeq) return
    pdfPreviewVisible.value = true
  }

  function downloadRecordFile(recordId?: number) {
    if (!recordId) return
    downloadRecordApi(recordId)
      .then((res: Blob) => {
        const blob = new Blob([res], { type: 'application/pdf;charset=utf-8' })
        const objectUrl = window.URL.createObjectURL(blob)
        const link = document.createElement('a')
        link.href = objectUrl
        const rNo = previewingRecord.value?.record_no || releasedRecord.value?.record_no || recordId
        link.download = `临床就诊规范归档凭据_${rNo}.pdf`
        document.body.appendChild(link)
        link.click()
        document.body.removeChild(link)
        setTimeout(() => window.URL.revokeObjectURL(objectUrl), 60_000)
        ElMessage.success('已成功下载解密归档凭据！')
      })
      .catch(async (err: unknown) => {
        if (isErrorToastShown(err)) return
        let msg = ''
        const e = err as { message?: string; response?: { data?: unknown } }
        const respData = e?.response?.data
        if (respData instanceof Blob) {
          try {
            const text = await respData.text()
            const parsed = JSON.parse(text) as { message?: string }
            if (parsed?.message) msg = parsed.message
          } catch {
            // ignore non-JSON blob error body
          }
        } else if (respData && typeof respData === 'object' && 'message' in respData) {
          msg = String((respData as { message?: unknown }).message || '')
        }
        ElMessage.error(msg || e?.message || '下载解密归档凭据失败，请稍后重试')
      })
  }

  function copyToClipboard(text: string, label = '内容') {
    if (!text) return
    if (navigator.clipboard) {
      navigator.clipboard.writeText(text).then(() => {
        ElMessage.success(`${label}已成功复制到剪贴板！`)
      }).catch(() => {
        ElMessage.warning('复制失败，请手动划选')
      })
    } else {
      const textArea = document.createElement('textarea')
      textArea.value = text
      document.body.appendChild(textArea)
      textArea.select()
      try {
        document.execCommand('copy')
        ElMessage.success(`${label}已成功复制到剪贴板！`)
      } catch {
        ElMessage.warning('复制失败，请手动划选')
      }
      document.body.removeChild(textArea)
    }
  }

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
    // PDF & 影像
    pdfPreviewVisible,
    previewingRecord,
    imageModalVisible,
    imageModalUrl,
    imageModalTitle,
    openImageModal,
    downloadImageFile,
    openAttachmentFile,
    downloadAttachmentFile,
    downloadFileDirect,
    openPdfPreview,
    // 下载 & 复制
    downloadRecordFile,
    copyToClipboard,
    // 篡改预警
    promptTamperedRecordWarning,
    // 链上核验
    integrityDialogVisible,
    verifyingIntegrity,
    integrityResult,
    triggerVerifyRecordIntegrity,
  }
}