<template>
  <div class="doctor-records-container">
    <transition name="mt-view-rise" mode="out-in">
    <!-- 视图一：就诊记录列表与统计看板 (LIST) -->
    <div v-if="currentView === 'LIST'" key="list" class="records-list-wrapper">
      <EncounterTriageQueuePanel
        v-model:active-status-filter="activeStatusFilter"
        v-model:search-keyword="searchKeyword"
        v-model:current-page="currentPage"
        v-model:page-size="pageSize"
        :records="records"
        :filtered-records="filteredRecords"
        :paged-records="pagedRecords"
        :patient-list="patientList"
        :loading="loading"
        :waiting-exam-count="waitingExamCount"
        :exam-completed-count="examCompletedCount"
        :completed-count="completedCount"
        :is-wide-screen="isWideScreen"
        :has-saved-draft="hasSavedDraft"
        :draft-patient-name="draftPatientName"
        :format-patient-name="formatPatientName"
        @create-encounter="openInitialDialog"
        @restore-draft="checkAndRestoreDraft(false)"
        @refresh="fetchRecords"
        @open-final="openFinalDialog"
        @view-detail="handleViewDetail"
        @preview-pdf="handlePdfPreview"
        @copy-text="copyToClipboard"
      />
    </div>

    <!-- 视图二：接诊初诊工作台 (CREATE) —— 子组件承载全部模板 (WP-16) -->
    <div v-else-if="currentView === 'CREATE'" key="create">
      <EncounterCreateDialog
        :patient-list="patientList"
        :sel-pid="initForm.patient_id"
        :si="selectedPatientInfo"
        :ia="selectedPatientInfectionAlert"
        v-model:m="encounterMode"
        v-model:exam-list="selectedExamList"
        :init-form="initForm"
        :vitals="vitals"
        :direct-form="directForm"
        :presets="prescriptionPresets"
        :submitting="submitting"
        :doctor-info="`${auth.user?.real_name || '经治医师'} (${auth.user?.title || '执业医师'} · ${auth.user?.department_name || '临床科室'})`"
        :timeline-records="patientTimelineRecords"
        :timeline-loading="patientTimelineLoading"
        :current-hospital-id="auth.user?.hospital_id"
        @cancel="handleCancelEncounter()"
        @change-patient="changeSelectedPatient()"
        @quick-fill-vitals="quickFillVitals()"
        @open-ai-diagnostic-assist="openAIDiagnosticAssist()"
        @generate-direct-soap="generateDirectSOAP()"
        @apply-prescription-preset="(p: PrescriptionPreset) => applyPrescriptionPreset(p, 'DIRECT')"
        @fill-direct-preset="fillQuickDirectPreset()"
        @submit-direct="submitDirectEncounter()"
        @submit-exam="submitInitialEncounter()"
        @open-infection-guide="openCreateInfectionGuide()"
        @cross-query-patient="goToCrossQueryForPatient()"
        @on-select-patient="onPatientSelect"
        @on-pick-quick-patient="pickQuickPatient"
      />
    </div>

    <!-- 视图三：最终确诊与规范 SOAP 病历生成存证工作台 (FINAL) -->
    <div v-else-if="currentView === 'FINAL'" :key="`final_${activeRecordForFinal?.id ?? 'none'}`">
      <FinalDiagnosisDialog
        :record="activeRecordForFinal"
        :form-state="finalForm"
        :submitting-final="submittingFinal"
        :presets="prescriptionPresets as PrescriptionPreset[]"
        @back="currentView = 'LIST'"
        @apply-prescription-preset="applyFinalPreset"
        @generate-soap-record="generateSOAPRecord()"
        @submit-final="submitFinalEncounter()"
        @view-image="imageModalImageClick"
        @download-image="downloadImageFile"
        @view-file="openAttachmentFile"
        @download-file="downloadAttachmentFile"
      />
    </div>

    <!-- 视图四：全景病历详情调阅工作台 (DETAIL) -->
    <div v-else-if="currentView === 'DETAIL'" :key="`detail_${detailRecord?.id ?? 'none'}`" :class="['inpage-workstation-wrapper', { 'tampered-watermark-overlay': detailRecord?.is_tampered }]">
      <div class="ws-page-header-card sticky-header">
        <div class="ws-header-left">
          <el-button :icon="ArrowLeft" plain size="small" @click="currentView = 'LIST'" class="back-btn">返回列表</el-button>
          <div class="ws-header-title-box">
            <span class="ws-page-title">临床就诊全景病历</span>
            <el-tag v-if="detailRecord?.is_tampered" size="small" type="danger" effect="dark" class="tamper-tag-glow">
              <el-icon class="mr-1"><WarningFilled /></el-icon> 底层数据库已被恶意篡改 · 存证不匹配
            </el-tag>
            <el-tag v-else-if="detailRecord?.verified" size="small" type="success" effect="light">已存证核验</el-tag>
            <el-tag v-else size="small" type="warning" effect="light">存证待复核</el-tag>
            <div v-if="detailRecord" class="ws-record-chip">
              <span class="chip-lbl">单号</span>
              <span class="chip-val mono">{{ detailRecord.record_no }}</span>
              <el-tooltip content="复制单号" placement="top">
                <el-icon
                  class="copy-icon"
                  role="button"
                  tabindex="0"
                  aria-label="复制就诊单号"
                  @click.stop="copyToClipboard(detailRecord.record_no, '就诊单号')"
                  @keydown.enter.stop.prevent="copyToClipboard(detailRecord.record_no, '就诊单号')"
                  @keydown.space.stop.prevent="copyToClipboard(detailRecord.record_no, '就诊单号')"
                ><CopyDocument /></el-icon>
              </el-tooltip>
            </div>
          </div>
        </div>
        <div class="ws-header-right">
          <InfectionSafetyAlert
            v-if="detailRecord?.infection_alert?.has_risk" :alert="detailRecord.infection_alert" mode="badge"
          />
          <el-button type="primary" size="small" :icon="View" @click="handlePdfPreview(detailRecord)">查阅红头 PDF</el-button>
        </div>
      </div>

      <RecordDetailWorkstation
        :record="detailRecord" variant="local"
        :user-id="auth.user?.id" :user-hospital-id="auth.user?.hospital_id" :token="auth.token"
        :format-patient-name="formatPatientName" :mask-i-d-card="maskID"
        :format-hosp-name="formatHospName" :format-record-status="formatRecordStatus"
        @view-image="imageModalImageClick"
        @view-file="openAttachmentFile"
        @view-pdf="handlePdfPreview($event)"
        @download-image="downloadImageFile"
        @download-file="downloadAttachmentFile"
        @download-record="downloadRecordFile"
        @copy-text="(t: string, l: string) => copyToClipboard(t, l)"
        @back="currentView = 'LIST'"
      />
    </div>
    </transition>

    <!-- PDF 电子病历规范预览弹窗 -->
    <RedHeaderPdfPreviewDialog
      v-model:visible="pdfPreviewVisible" :record="previewingRecord"
      :format-hosp-name="formatHospName" :mask-i-d-card="maskID"
      @download-record="downloadRecordFile" @verify-integrity="triggerVerifyRecordIntegrity"
    />

    <!-- 影像大图全屏查阅弹窗 -->
    <el-dialog
      v-model="imageModalVisible" :title="imageModalTitle || '医学检验/影像检查原图'"
      width="860px" top="4vh" :lock-scroll="false"
    >
      <div class="text-center p-3">
        <img :src="imageModalUrl"
          style="max-width: 100%; max-height: 72vh; border-radius: 8px; box-shadow: 0 4px 16px rgba(0,0,0,0.15);" alt="医学图像" />
      </div>
      <template #footer>
        <el-button @click="imageModalVisible = false">关闭预览</el-button>
        <el-button type="primary" :icon="Download" @click="downloadImageFile()">下载原始影像文件</el-button>
      </template>
    </el-dialog>

    <!-- 链上完整性防篡改核验弹窗 -->
    <RecordIntegrityDialog
      v-model="integrityDialogVisible" :result="integrityResult" :loading="verifyingIntegrity"
      @download="downloadRecordFile(Number($event || previewingRecord?.id))"
    />

    <!-- 跨院既往病史 SOAP 简明汇总与隐匿线索提取弹窗 -->
    <AiDiagnosticDialog
      v-model="aiDiagnosticVisible" :patient="selectedPatientInfo"
      :current-symptoms="initForm.chief_complaint" :present-illness="initForm.present_illness"
      :vital-signs="formatVitalSignsText()" :department-name="initForm.department_name"
      @adopt-soap="handleAdoptSOAPFromAI"
      @adopt-treatment="handleAdoptTreatmentFromAI"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted, onActivated } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { View, Download, ArrowLeft, CopyDocument, WarningFilled } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import { useAuthStore } from '../../stores/auth'
import { useWorkspaceTabsStore } from '@/stores/workspaceTabs'
import { useHospitalDirectoryStore } from '@/stores/hospitalDirectory'
import AiDiagnosticDialog from '../../components/AiDiagnosticDialog.vue'
import RecordIntegrityDialog from '../../components/RecordIntegrityDialog.vue'
import InfectionSafetyAlert from '../../components/InfectionSafetyAlert.vue'
import EncounterTriageQueuePanel from './components/EncounterTriageQueuePanel.vue'
import FinalDiagnosisDialog from './components/FinalDiagnosisDialog.vue'
import RecordDetailWorkstation from './components/RecordDetailWorkstation.vue'
import RedHeaderPdfPreviewDialog from './components/RedHeaderPdfPreviewDialog.vue'
import EncounterCreateDialog from './components/EncounterCreateDialog.vue'
import { useEncounterWorkflow } from '@/composables/useEncounterWorkflow'
import { useDoctorRecordList } from '@/composables/useDoctorRecordList'
import { useDoctorRecordActions } from '@/composables/useDoctorRecordActions'
import { usePrescriptionPresets } from '@/composables/usePrescriptionPresets'
import type { MedicalRecordRow, PrescriptionPreset } from '@/types/clinical'

defineOptions({ name: 'DoctorRecordsView' })

// ── 视图编排 ──
const currentView = ref<'LIST' | 'CREATE' | 'FINAL' | 'DETAIL'>('LIST')

// ── 屏幕宽度 ──
const windowWidth = ref(window.innerWidth)
function handleResize() {
  windowWidth.value = window.innerWidth
}
const isWideScreen = computed(() => windowWidth.value >= 1200)

// ── Router & Auth ──
const router = useRouter()
const route = useRoute()
const auth = useAuthStore()
const workspaceTabs = useWorkspaceTabsStore()
const hospitalStore = useHospitalDirectoryStore()
const DOCTOR_RECORDS_ROUTE_KEY = '/doctor/records'
const openedDetailSnapshots = new Map<string, MedicalRecordRow>()
const openedFinalSnapshots = new Map<string, MedicalRecordRow>()
let unregisterBaseHandler: (() => void) | null = null

// ── 列表 composable ──
const list = useDoctorRecordList()
const {
  loading, records, activeStatusFilter, searchKeyword,
  waitingExamCount, examCompletedCount, completedCount,
  currentPage, pageSize, filteredRecords, pagedRecords,
  formatPatientName, formatRecordStatus, fetchRecords, detailRecord, openViewDetail,
} = list

// ── 接诊工作流 composable ──
const wf = useEncounterWorkflow({
  setView: (view) => { currentView.value = view },
  refreshRecords: fetchRecords,
  onCreateSubmitted: () => {
    workspaceTabs.closeSubTab(CREATE_TAB_ID)
  },
  onFinalSubmitted: (recordId) => {
    const tabId = `dr_final_${recordId}`
    openedFinalSnapshots.delete(tabId)
    workspaceTabs.closeSubTab(tabId)
  },
})
const {
  draftPatientName, hasSavedDraft, updateDraftState, saveEncounterDraft, checkAndRestoreDraft,
  selectedPatientInfo, selectedPatientInfectionAlert, patientList,
  patientTimelineRecords, patientTimelineLoading, selectedExamList,
  submitting, submittingFinal, encounterMode, initForm, vitals, directForm, finalForm, activeRecordForFinal,
  fetchPatients, onPatientSelect, pickQuickPatient, changeSelectedPatient,
  quickFillVitals, formatVitalSignsText, generateDirectSOAP, generateSOAPRecord,
  openInitialDialog, handleCancelEncounter,
  submitDirectEncounter, submitInitialEncounter, openFinalDialog, switchFinalRecord, clearFinalDraft, submitFinalEncounter,
} = wf
// pickQuickPatient handled via @on-pick-quick-patient event from EncounterCreateDialog

// ── 文件操作 composable ──
const fileActions = useDoctorRecordActions(detailRecord)
const {
  pdfPreviewVisible, previewingRecord,
  imageModalVisible, imageModalUrl, imageModalTitle,
  openImageModal, downloadImageFile, openAttachmentFile, downloadAttachmentFile, copyToClipboard, openPdfPreview: _openPdfPreview,
  promptTamperedRecordWarning,
  integrityDialogVisible, verifyingIntegrity, integrityResult, triggerVerifyRecordIntegrity,
  downloadRecordFile,
} = fileActions

// ── 处方预设 composable ──
const presets = usePrescriptionPresets(directForm, finalForm, generateDirectSOAP, generateSOAPRecord)
const { prescriptionPresets, applyPrescriptionPreset, fillQuickDirectPreset } = presets

// ── AI 辅助诊断 ──
const aiDiagnosticVisible = ref(false)

function openAIDiagnosticAssist() {
  if (!initForm.value.patient_id && !selectedPatientInfo.value?.id) {
    ElMessage.warning('请先在第 1 步选择或核验就诊患者')
    return
  }
  aiDiagnosticVisible.value = true
}

function handleAdoptSOAPFromAI(soap: { subjective?: string; s?: string; objective?: string; o?: string; assessment?: string; a?: string; plan?: string; p?: string }) {
  if (!soap) return
  const s = soap.subjective || soap.s || ''
  const o = soap.objective || soap.o || ''
  const a = soap.assessment || soap.a || ''
  const p = soap.plan || soap.p || ''

  if (s) initForm.value.chief_complaint = s
  if (o) initForm.value.diagnostic_basis = o

  if (encounterMode.value === 'DIRECT') {
    if (a) directForm.value.diagnosis = a
    if (p) directForm.value.treatment_plan = p
    generateDirectSOAP()
  } else {
    if (a) initForm.value.initial_diagnosis = a
  }
  ElMessage.success('已采纳跨院 SOAP 摘要结构化信息回填至接诊记录')
}

function handleAdoptTreatmentFromAI(plan: unknown) {
  const text = typeof plan === 'string'
    ? plan.trim()
    : (plan && typeof plan === 'object'
        ? String(
            (plan as Record<string, unknown>).treatment_plan_text ||
            (plan as Record<string, unknown>).plan ||
            (plan as Record<string, unknown>).treatment_plan ||
            (plan as Record<string, unknown>).summary ||
            JSON.stringify(plan)
          ).trim()
        : '')
  if (!text) return
  if (encounterMode.value === 'DIRECT') {
    const cur = directForm.value.treatment_plan?.trim() || ''
    directForm.value.treatment_plan = cur && !cur.includes(text) ? `${cur}\n${text}` : (cur || text)
    generateDirectSOAP()
  } else {
    const cur = initForm.value.present_illness?.trim() || ''
    const snippet = `【既往处置参考】${text}`
    initForm.value.present_illness = cur && !cur.includes(text) ? `${cur}\n${snippet}` : (cur || snippet)
  }
  ElMessage.success('已将既往处置方案线索引用至接诊草稿')
}

// ── 传染性预警引用 ──
const createInfectionAlertRef = ref<{ openGuideModal?: () => void } | null>(null)
function openCreateInfectionGuide() {
  createInfectionAlertRef.value?.openGuideModal?.()
}

// ── 格式化 helpers ──
function maskID(idCard?: string) {
  if (!idCard || idCard.length < 8) return '已脱敏保护'
  return idCard.substring(0, 6) + '********' + idCard.substring(idCard.length - 4)
}

function formatHospName(hId?: number) {
  return hospitalStore.resolveName(hId)
}

// ── 跨院跳转 ──
function goToCrossQueryForPatient() {
  if (!selectedPatientInfo.value) {
    ElMessage.warning('请先在左侧选择就诊患者')
    return
  }
  saveEncounterDraft()
  ElMessage.info({
    message: `已暂存患者【${selectedPatientInfo.value.real_name}】初诊录入内容，调阅病历后点击左上角即可返回继续编辑`,
    duration: 3500
  })
  router.push({
    path: '/doctor/cross-query',
    query: {
      patient_id: String(selectedPatientInfo.value.id),
      patient_name: selectedPatientInfo.value.real_name,
      scope: 'all',
      from: 'encounter_create'
    }
  })
}

// ── 事件代理 ──
function handleViewDetail(row: MedicalRecordRow) {
  openViewDetail(row, (v) => { currentView.value = v }, promptTamperedRecordWarning)
}

function handlePdfPreview(rec: MedicalRecordRow | null) {
  _openPdfPreview(rec)
}

interface ImageFileArg { id: number; file_name?: string }
function imageModalImageClick(file: ImageFileArg) {
  openImageModal(file)
}

// 终诊弹窗专用的处方预设调用
function applyFinalPreset(preset: PrescriptionPreset, target: string) {
  applyPrescriptionPreset(preset, target || 'FINAL')
}

// ── 顶部临床子视图标签同步（仅在录入/终诊/查看病历时叠加，普通切页不叠加） ──
const CREATE_TAB_ID = 'dr_create_encounter'

watch(
  [currentView, detailRecord, activeRecordForFinal],
  ([view, detail, finalRec]) => {
    if (view === 'LIST') {
      workspaceTabs.deactivateSubTabs(DOCTOR_RECORDS_ROUTE_KEY)
      return
    }
    if (view === 'CREATE') {
      const patientName = selectedPatientInfo.value?.real_name
      const title = patientName ? `初诊录入 · ${patientName}` : '新建初诊录入'
      workspaceTabs.openSubTab({
        id: CREATE_TAB_ID,
        routeKey: DOCTOR_RECORDS_ROUTE_KEY,
        kind: 'CREATE',
        title,
        tooltip: patientName ? `正在为患者【${patientName}】录入初诊记录` : '新建临床接诊与初诊录入',
        onActivate: () => {
          currentView.value = 'CREATE'
        },
        onClose: () => {
          if (currentView.value === 'CREATE') {
            currentView.value = 'LIST'
          }
        },
      })
      return
    }
    if (view === 'FINAL' && finalRec) {
      const tabId = `dr_final_${finalRec.id}`
      openedFinalSnapshots.set(tabId, finalRec)
      const pName = formatPatientName(finalRec)
      workspaceTabs.openSubTab({
        id: tabId,
        routeKey: DOCTOR_RECORDS_ROUTE_KEY,
        kind: 'FINAL',
        title: `最终确诊 · ${pName}`,
        tooltip: `下达最终确诊 · ${pName} (${finalRec.record_no})`,
        onActivate: () => {
          const snap = openedFinalSnapshots.get(tabId)
          if (snap) switchFinalRecord(snap)
          currentView.value = 'FINAL'
        },
        onClose: () => {
          openedFinalSnapshots.delete(tabId)
          clearFinalDraft(finalRec.id)
        },
      })
      return
    }
    if (view === 'DETAIL' && detail) {
      const tabId = `dr_detail_${detail.id}`
      openedDetailSnapshots.set(tabId, detail)
      const pName = formatPatientName(detail)
      workspaceTabs.openSubTab({
        id: tabId,
        routeKey: DOCTOR_RECORDS_ROUTE_KEY,
        kind: 'DETAIL',
        title: `查看病历 · ${pName}`,
        tooltip: `临床全景病历 · ${pName} (${detail.record_no})`,
        onActivate: () => {
          const snap = openedDetailSnapshots.get(tabId)
          if (snap) detailRecord.value = snap
          currentView.value = 'DETAIL'
        },
        onClose: () => {
          openedDetailSnapshots.delete(tabId)
        },
      })
    }
  }
)

watch(selectedPatientInfo, (info) => {
  if (currentView.value === 'CREATE') {
    const title = info?.real_name ? `初诊录入 · ${info.real_name}` : '新建初诊录入'
    workspaceTabs.updateSubTabTitle(
      CREATE_TAB_ID,
      title,
      info?.real_name ? `正在为患者【${info.real_name}】录入初诊记录` : '新建临床接诊与初诊录入'
    )
  }
})

watch([activeStatusFilter, searchKeyword], () => {
  currentPage.value = 1
})

onMounted(() => {
  handleResize()
  window.addEventListener('resize', handleResize)
  unregisterBaseHandler = workspaceTabs.registerBaseListHandler(DOCTOR_RECORDS_ROUTE_KEY, () => {
    currentView.value = 'LIST'
  })
  fetchRecords()
  fetchPatients()
  void hospitalStore.ensureLoaded()
  updateDraftState()

  if (route.query.restore_encounter === '1') {
    const ok = checkAndRestoreDraft(false)
    if (ok) {
      router.replace({ path: '/doctor/records' })
    }
  }
})

onActivated(() => {
  updateDraftState()
})

watch(() => [route.path, route.query.restore_encounter] as const, ([path, val]) => {
  if (path === DOCTOR_RECORDS_ROUTE_KEY && val === '1') {
    const ok = checkAndRestoreDraft(false)
    if (ok) {
      router.replace({ path: '/doctor/records' })
    }
  }
})

onUnmounted(() => {
  window.removeEventListener('resize', handleResize)
  unregisterBaseHandler?.()
  unregisterBaseHandler = null
  workspaceTabs.clearRouteSubTabs(DOCTOR_RECORDS_ROUTE_KEY)
  openedDetailSnapshots.clear()
  openedFinalSnapshots.clear()
  clearFinalDraft()
})
</script>

<style scoped src="./DoctorRecordsView.css"></style>
