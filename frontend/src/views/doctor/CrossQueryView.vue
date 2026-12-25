<template>
  <div class="page-container cross-query-page">
    <transition name="mt-view-rise" mode="out-in">
    <!-- 视图一：跨院病例检索与多维筛选视图 (QUERY) -->
    <div v-if="currentView === 'QUERY'" key="query" :class="['query-main-wrapper', scopeAnimClass]">
      <CrossQueryHeaderBar
        :scope-meta="scopeMeta"
        :is-from-encounter="isFromEncounter"
        :has-encounter-draft="hasEncounterDraft"
        :has-id-card-query="hasIdCardQuery"
        :patient-name="routePatientName"
        :patient-id="routePatientId"
        :id-card="routeIdCard"
        @return-encounter="returnToEncounter"
        @back-records="router.push('/doctor/records')"
        @open-cross-ai="openCrossAIDiagnostic"
        @clear-patient="handleClearTargetPatient"
        @refresh="refreshData"
      />

    <!-- 检索与分支快捷导航区 -->
    <PatientDirectorySearchPanel
      v-model:current-scope="currentScope"
      v-model:selected-hospital="selectedHospital"
      v-model:selected-data-type="selectedDataType"
      v-model:search-keyword="searchKeyword"
      :stats-count="statsCount"
      :loading="loading"
      @search="searchCrossRecords"
      @clear="handleSearchClear"
    />

    <!-- 该患者做过的所有检查单与医学影像概览专区 -->
    <CrossExamOverviewCard
      :results="results"
      :search-keyword="appliedKeyword"
      :patient-name="routePatientName"
      :user-id="auth.user?.id"
      :user-hospital-id="auth.user?.hospital_id"
      :get-parsed-exam="getParsedExam"
      @access="handleAccess"
    />

    <!-- 跨院记录结果列表 (直接挂载表格，消除骨架屏二次替换闪烁) -->
    <CrossRecordResultTable
      v-model:quick-classify-mode="quickClassifyMode"
      v-model:filter-auth-status="filterAuthStatus"
      v-model:filter-clinical-status="filterClinicalStatus"
      v-model:filter-tamper-status="filterTamperStatus"
      v-model:filter-time-range="filterTimeRange"
      v-model:current-page="currentPage"
      v-model:page-size="pageSize"
      :results="results"
      :filtered-results="filteredResults"
      :paginated-results="paginatedResults"
      :loading="loading"
      :initial-loading="!hasLoadedOnce"
      :table-max-height="tableMaxHeight"
      :is-wide-screen="isWideScreen"
      :user-id="auth.user?.id"
      :user-hospital-id="auth.user?.hospital_id"
      :search-keyword="appliedKeyword"
      :active-filter-count="activeFilterCount"
      :table-columns="tableColumns"
      :visible-columns-count="visibleColumnsCount"
      :format-patient-name="formatPatientName"
      :mask-i-d-card="maskIDCard"
      :get-parsed-exam="getParsedExam"
      :get-exam-table-summary="getExamTableSummary"
      :is-column-visible="isColumnVisible"
      @access="handleAccess"
      @break-glass="bgFlow.openBreakGlassDirect"
      @reset-filters="resetAllFilters"
      @save-columns="saveColumnsConfig"
      @select-all-columns="selectAllColumns"
      @reset-columns="resetColumns"
      @toggle-column="toggleColumnVisibility"
      @size-change="handleSizeChange"
      @current-change="handleCurrentChange"
    />
    </div>
    <!-- 视图二：跨院医疗数据已核准解密放行全景工作台 (DETAIL) -->
    <div v-else-if="currentView === 'DETAIL'" :key="`detail_${releasedRecord?.id ?? 'none'}`" :class="['inpage-workstation-wrapper', { 'tampered-watermark-overlay': releasedRecord?.is_tampered }]">
      <!-- 顶部工作台粘性控制栏 (轻量纤细版 48px) -->
      <div class="ws-page-header-card sticky-header">
        <div class="ws-header-left">
          <el-button :icon="ArrowLeft" plain size="small" @click="returnToQueryList" class="back-btn">返回检索</el-button>
          <el-button
            v-if="isFromEncounter || hasEncounterDraft"
            type="primary"
            size="small"
            :icon="ArrowLeft"
            @click="returnToEncounter"
            class="back-btn draft-back-btn"
          >
            返回接诊录入
          </el-button>
          <div class="ws-header-title-box">
            <span class="ws-page-title">跨院解密就诊全景病历</span>
            <el-tag
              v-if="releasedRecord?.is_tampered"
              size="small"
              type="danger"
              effect="dark"
              class="tamper-tag-glow"
            >
              <el-icon class="mr-1"><WarningFilled /></el-icon> 数据已被恶意篡改 · 存证不匹配
            </el-tag>
            <el-tag v-else-if="releasedRecord?.verified" size="small" type="success" effect="light">已放行解密 (存证一致)</el-tag>
            <el-tag v-else size="small" type="warning" effect="light">已放行解密 (存证待复核)</el-tag>
            <div v-if="releasedRecord" class="ws-record-chip">
              <span class="chip-lbl">单号</span>
              <span class="chip-val mono">{{ releasedRecord.record_no }}</span>
              <el-tooltip content="复制单号" placement="top">
                <el-icon
                  class="copy-icon"
                  role="button"
                  tabindex="0"
                  aria-label="复制就诊单号"
                  @click.stop="copyToClipboard(releasedRecord.record_no, '就诊单号')"
                  @keydown.enter.stop.prevent="copyToClipboard(releasedRecord.record_no, '就诊单号')"
                  @keydown.space.stop.prevent="copyToClipboard(releasedRecord.record_no, '就诊单号')"
                ><CopyDocument /></el-icon>
              </el-tooltip>
            </div>
          </div>
        </div>
        <div class="ws-header-right">
          <InfectionSafetyAlert
            v-if="releasedRecord?.infection_alert?.has_risk"
            :alert="releasedRecord.infection_alert!"
            mode="badge"
          />
          <el-button type="primary" size="small" :icon="View" @click="openPdfPreview(releasedRecord)">查阅红头 PDF</el-button>
        </div>
      </div>

      <RecordDetailWorkstation
        :record="releasedRecord"
        variant="cross"
        :user-id="auth.user?.id"
        :user-hospital-id="auth.user?.hospital_id"
        :is-break-glass-release="isBreakGlassRelease"
        :token="auth.token"
        :format-patient-name="formatPatientName"
        :mask-i-d-card="maskIDCard"
        :format-hosp-name="formatHospName"
        :format-record-status="formatRecordStatus"
        @view-image="openImageModal"
        @view-file="openAttachmentFile"
        @view-pdf="openPdfPreview"
        @download-image="downloadImageFile"
        @download-file="downloadAttachmentFile"
        @download-record="downloadRecordFile"
        @copy-text="copyToClipboard"
        @back="returnToQueryList"
      />
    </div>
    </transition>
    <!-- 调阅网关三态弹窗 (知情同意 / 现场密钥解锁 / Break-Glass) -->
    <AccessRequestAndKeyUnlockDialog
      v-if="hasOpenedBreakGlass"
      v-model:visible="bgFlow.breakGlassVisible.value"
      v-model:access-channel="bgFlow.accessChannel.value"
      v-model:patient-key="bgFlow.patientKey.value"
      v-model:captcha-answer="bgFlow.unlockCaptchaAnswer.value"
      :risk-decision-state="bgFlow.riskDecisionState.value"
      :risk-decision-req-no="bgFlow.riskDecisionReqNo.value"
      :intercept-risk-eval="bgFlow.interceptRiskEval.value"
      :display-risk-score="bgFlow.displayRiskScore.value"
      :consent-form="bgFlow.consentForm.value"
      :bg-form="bgFlow.bgForm.value"
      :current-target="currentTarget"
      :captcha-img="bgFlow.unlockCaptchaImg.value"
      :captcha-token="bgFlow.unlockCaptchaToken.value"
      :unlocking-by-key="bgFlow.unlockingByKey.value"
      :submitting-consent="bgFlow.submittingConsent.value"
      :submitting-b-g="bgFlow.submittingBG.value"
      :restricted="auth.user?.status === 'RESTRICTED'"
      :format-hosp-name="formatHospName"
      @unlock-by-key="bgFlow.handleUnlockByKey"
      @fetch-captcha="bgFlow.fetchUnlockCaptcha"
      @submit-consent="bgFlow.submitConsentRequest"
      @submit-break-glass="bgFlow.submitBreakGlass"
      @enter-detail="enterDetailFromAllowed"
    />

    <!-- PDF 电子病历规范预览弹窗 -->
    <RedHeaderPdfPreviewDialog
      v-if="hasOpenedPdf"
      v-model:visible="pdfPreviewVisible"
      :record="previewingRecord"
      :format-hosp-name="formatHospName"
      :mask-i-d-card="maskIDCard"
      @download-record="downloadRecordFile"
      @verify-integrity="verifyRecordIntegrity"
    />

    <!-- 影像大图全屏查阅弹窗 -->
    <el-dialog
      v-if="hasOpenedImage"
      v-model="imageModalVisible"
      :title="imageModalTitle || '医学检验/影像检查原图'"
      width="860px"
      top="4vh"
      :lock-scroll="false"
    >
      <div class="text-center p-3">
        <img
          :src="imageModalUrl"
          style="max-width: 100%; max-height: 72vh; border-radius: 8px; box-shadow: 0 4px 16px rgba(0,0,0,0.15);"
          alt="医学图像"
        />
      </div>
      <template #footer>
        <el-button @click="imageModalVisible = false">关闭预览</el-button>
        <el-button type="primary" :icon="Download" @click="downloadImageFile()">
          下载原始影像文件
        </el-button>
      </template>
    </el-dialog>

    <!-- 链上完整性防篡改核验弹窗 (惰性挂载 + 密码学链上背书核验) -->
    <ChainIntegrityVerifyDialog
      v-if="hasOpenedIntegrity"
      ref="integrityDialog"
      @download="downloadRecordFile($event || previewingRecord?.id)"
    />

    <!-- AI 跨期全景病程与疾病关联推演工作台弹窗 -->
    <AiDiagnosticDialog
      v-if="hasOpenedCrossAI"
      v-model="crossAIDiagnosticVisible"
      :patient="crossTargetPatient"
      :current-symptoms="''"
      :present-illness="''"
      :department-name="'跨机构联合就诊中心'"
      @adopt-soap="handleAdoptCrossSOAP"
      @adopt-treatment="handleAdoptCrossTreatment"
    />
  </div>
</template>

<script setup lang="ts">
// WP-16 拆分编排器：模板引用子组件展示，业务逻辑保留在视图层与 composables 中，文案与交互保持原样。
import { ref, computed, watch, onMounted, onBeforeUnmount, onActivated, onDeactivated, defineAsyncComponent } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { WarningFilled, View, Download, ArrowLeft, CopyDocument } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import { getRecordDetailApi } from '../../api'
import { useAuthStore } from '../../stores/auth'
import { useWorkspaceTabsStore } from '@/stores/workspaceTabs'
import { useHospitalDirectoryStore } from '@/stores/hospitalDirectory'
import { formatPatientName, formatRecordStatus, maskIDCard } from '../../utils/recordFormatters'
import { isErrorToastShown } from '@/utils/passwordPolicy'
import PatientDirectorySearchPanel from './components/PatientDirectorySearchPanel.vue'
import CrossRecordResultTable from './components/CrossRecordResultTable.vue'
import CrossExamOverviewCard from './components/CrossExamOverviewCard.vue'
import CrossQueryHeaderBar from './components/CrossQueryHeaderBar.vue'
import './CrossQueryView.css'

// 非首屏重型弹窗与详情工作台改为异步按需加载，消除首次进入跨院检索时的同步模块解析与样式注入卡顿
const InfectionSafetyAlert = defineAsyncComponent(() => import('../../components/InfectionSafetyAlert.vue'))
const AiDiagnosticDialog = defineAsyncComponent(() => import('../../components/AiDiagnosticDialog.vue'))
const AccessRequestAndKeyUnlockDialog = defineAsyncComponent(() => import('./components/AccessRequestAndKeyUnlockDialog.vue'))
const RecordDetailWorkstation = defineAsyncComponent(() => import('./components/RecordDetailWorkstation.vue'))
const RedHeaderPdfPreviewDialog = defineAsyncComponent(() => import('./components/RedHeaderPdfPreviewDialog.vue'))
const ChainIntegrityVerifyDialog = defineAsyncComponent(() => import('./components/ChainIntegrityVerifyDialog.vue'))
import { useBreakGlassFlow } from '@/composables/useBreakGlassFlow'
import { useCrossQueryScope } from '@/composables/useCrossQueryScope'
import { useCrossRecordQuery } from '@/composables/useCrossRecordQuery'
import { useCrossRecordFilters } from '@/composables/useCrossRecordFilters'
import { useCrossTableColumns } from '@/composables/useCrossTableColumns'
import { useTamperWarning } from '@/composables/useTamperWarning'
import { useRecordFileActions } from '@/composables/useRecordFileActions'
import { useViewportMetrics } from '@/composables/useViewportMetrics'
import { useCrossAIDiagnostic } from '@/composables/useCrossAIDiagnostic'
import type { MedicalRecordRow } from '@/types/clinical'

defineOptions({ name: 'CrossQueryView' })

const currentView = ref<'QUERY' | 'DETAIL'>('QUERY')

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const workspaceTabs = useWorkspaceTabsStore()
const hospitalStore = useHospitalDirectoryStore()

function formatHospName(hId?: number) {
  return hospitalStore.resolveName(hId)
}
const CROSS_QUERY_SCOPE_KEYS = [
  '/doctor/query/authorized',
  '/doctor/query/local',
  '/doctor/query/pending',
  '/doctor/query/all',
] as const
const openedCrossSnapshots = new Map<string, { record: MedicalRecordRow; isBreakGlass: boolean }>()
const unregisterCrossBaseHandlers: Array<() => void> = []
const isViewActive = ref(true)

const isFromEncounter = computed(() => route.query.from === 'encounter_create')

const hasEncounterDraft = computed(() => {
  try {
    const uid = auth.user?.id
    const scopedKey = uid ? `medtrust_encounter_draft_${uid}` : 'medtrust_encounter_draft'
    const draft = sessionStorage.getItem(scopedKey) || sessionStorage.getItem('medtrust_encounter_draft')
    return !!draft
  } catch {
    return false
  }
})

const routePatientName = computed(() => (route.query.patient_name as string) || undefined)
const routeIdCard = computed(() => (route.query.id_card as string) || undefined)

function returnToEncounter() {
  router.push({
    path: '/doctor/records',
    query: {
      restore_encounter: '1'
    }
  })
}

onMounted(() => {
  void hospitalStore.ensureLoaded()
  for (const key of CROSS_QUERY_SCOPE_KEYS) {
    const unregister = workspaceTabs.registerBaseListHandler(key, () => {
      if (currentCrossRouteKey.value === key) {
        currentView.value = 'QUERY'
      }
    })
    unregisterCrossBaseHandlers.push(unregister)
  }
})

onActivated(() => {
  isViewActive.value = true
  syncViewWithActiveSubTab(currentCrossRouteKey.value)
})

onDeactivated(() => {
  isViewActive.value = false
  scopeAnimPhase.value = 'none'
})

onBeforeUnmount(() => {
  while (unregisterCrossBaseHandlers.length > 0) {
    unregisterCrossBaseHandlers.pop()?.()
  }
  for (const key of CROSS_QUERY_SCOPE_KEYS) {
    workspaceTabs.clearRouteSubTabs(key)
  }
  openedCrossSnapshots.clear()
})

// ── 分支范围元信息与数据获取/筛选/表格列 (composables) ────────────────
const { currentScope, scopeMeta } = useCrossQueryScope(route, router)
const currentCrossRouteKey = computed(() => `/doctor/query/${currentScope.value}`)

const scopeAnimPhase = ref<'none' | 'a' | 'b'>('none')
const scopeAnimClass = computed(() => {
  if (scopeAnimPhase.value === 'a') return 'mt-scope-rise-a'
  if (scopeAnimPhase.value === 'b') return 'mt-scope-rise-b'
  return ''
})

watch(currentScope, () => {
  if (isViewActive.value && currentView.value === 'QUERY') {
    scopeAnimPhase.value = scopeAnimPhase.value === 'a' ? 'b' : 'a'
  }
})

const {
  statsCount, selectedHospital, selectedDataType, searchKeyword, appliedKeyword, routePatientId, results, loading, hasLoadedOnce,
  getParsedExam, getExamTableSummary, clearRoutePatient, searchCrossRecords, refreshData,
} = useCrossRecordQuery(route, currentScope, {
  reuseAcrossScopes: true,
})

const hasIdCardQuery = computed(() => !!routePatientId.value || !!route.query.id_card)

function handleClearTargetPatient() {
  const hadRouteFilter = Boolean(route.query.patient_id || route.query.id_card || route.query.keyword)
  searchKeyword.value = ''
  if (hadRouteFilter || route.query.patient_name) {
    clearRoutePatient(!hadRouteFilter)
    const nextQuery = { ...route.query }
    delete nextQuery.patient_id
    delete nextQuery.patient_name
    delete nextQuery.id_card
    delete nextQuery.keyword
    void router.replace({ path: route.path, query: nextQuery })
    return
  }
  clearRoutePatient(true)
}

function handleSearchClear() {
  if (routePatientId.value || route.query.id_card) {
    handleClearTargetPatient()
    return
  }
  void searchCrossRecords()
}

function syncViewWithActiveSubTab(scopeKey: string) {
  if (route.query.patient_id || route.query.id_card) {
    workspaceTabs.deactivateSubTabs(scopeKey)
    currentView.value = 'QUERY'
    return
  }
  const activeId = workspaceTabs.getActiveSubTabId(scopeKey)
  if (activeId) {
    const snap = openedCrossSnapshots.get(activeId)
    if (snap) {
      releasedRecord.value = snap.record
      isBreakGlassRelease.value = snap.isBreakGlass
      currentView.value = 'DETAIL'
      return
    }
  }
  currentView.value = 'QUERY'
}

watch(
  () => [route.path, route.query.patient_id, route.query.id_card] as const,
  ([nextPath]) => {
    if (!isViewActive.value || !nextPath.startsWith('/doctor/query/')) return
    syncViewWithActiveSubTab(currentCrossRouteKey.value)
  }
)

const {
  quickClassifyMode, filterAuthStatus, filterClinicalStatus, filterTamperStatus, filterTimeRange,
  activeFilterCount, resetAllFilters, filteredResults,
  currentPage, pageSize, paginatedResults, handleSizeChange, handleCurrentChange,
} = useCrossRecordFilters(results, getParsedExam, searchKeyword, route)

const { tableColumns, saveColumnsConfig, isColumnVisible, resetColumns, selectAllColumns, toggleColumnVisibility, visibleColumnsCount } = useCrossTableColumns()

const { isWideScreen, tableMaxHeight } = useViewportMetrics()

// ── AI 跨期全景病程推演与关联分析 ────────────────────────
const { crossAIDiagnosticVisible, crossTargetPatient, openCrossAIDiagnostic } = useCrossAIDiagnostic(route, results)

// ── 跨院调阅网关三态流转 (composable) ────────────────────────
const currentTarget = ref<MedicalRecordRow | null>(null)
const releasedRecord = ref<MedicalRecordRow | null>(null)
const isBreakGlassRelease = ref(false)

function openCrossDetailView(record: MedicalRecordRow, isBreakGlass: boolean) {
  const scope = currentScope.value
  const scopeKey = currentCrossRouteKey.value
  const tabId = `cq_${scope}_detail_${record.id}`
  openedCrossSnapshots.set(tabId, { record, isBreakGlass })
  releasedRecord.value = record
  isBreakGlassRelease.value = isBreakGlass
  currentView.value = 'DETAIL'
  const pName = formatPatientName(record)
  workspaceTabs.openSubTab({
    id: tabId,
    routeKey: scopeKey,
    kind: 'CROSS_DETAIL',
    title: `跨院病历 · ${pName}`,
    tooltip: `跨院解密全景病历 · ${pName} (${record.record_no})`,
    onActivate: () => {
      const snap = openedCrossSnapshots.get(tabId)
      if (snap) {
        releasedRecord.value = snap.record
        isBreakGlassRelease.value = snap.isBreakGlass
      }
      currentView.value = 'DETAIL'
    },
    onClose: () => {
      openedCrossSnapshots.delete(tabId)
    },
  })
}

function returnToQueryList() {
  currentView.value = 'QUERY'
  workspaceTabs.deactivateSubTabs(currentCrossRouteKey.value)
}

const { promptTamperedRecordWarning } = useTamperWarning()

const {
  pdfPreviewVisible, previewingRecord, imageModalVisible, imageModalUrl, imageModalTitle,
  openImageModal, downloadImageFile, openAttachmentFile, downloadAttachmentFile, openPdfPreview, downloadRecordFile, copyToClipboard,
} = useRecordFileActions(releasedRecord)

const bgFlow = useBreakGlassFlow(currentTarget, {
  onReleased: (record, via) => {
    openCrossDetailView(record, via === 'BREAK_GLASS')
    if (record.is_tampered) {
      promptTamperedRecordWarning(record)
    }
  },
  onAllowedDirect: (record, isEmergency) => {
    openCrossDetailView(record, isEmergency)
    if (record.is_tampered) {
      promptTamperedRecordWarning(record)
    }
  },
  onRefresh: refreshData,
})

// ── 弹窗惰性挂载标记 (首次打开后保持挂载以完整保留关闭过渡) ────────────────
const hasOpenedBreakGlass = ref(false)
const hasOpenedPdf = ref(false)
const hasOpenedImage = ref(false)
const hasOpenedCrossAI = ref(false)

watch(() => bgFlow.breakGlassVisible.value, (val) => {
  if (val) hasOpenedBreakGlass.value = true
}, { immediate: true })
watch(pdfPreviewVisible, (val) => {
  if (val) hasOpenedPdf.value = true
}, { immediate: true })
watch(imageModalVisible, (val) => {
  if (val) hasOpenedImage.value = true
}, { immediate: true })
watch(crossAIDiagnosticVisible, (val) => {
  if (val) hasOpenedCrossAI.value = true
}, { immediate: true })

// ── 链上完整性核验弹窗 (按需异步加载 + 子组件 expose 的 verifyRecordIntegrity) ────────────────
interface ChainIntegrityVerifyDialogHandle {
  verifyRecordIntegrity: (recordId: number) => Promise<void> | void
}
const hasOpenedIntegrity = ref(false)
const pendingIntegrityRecordId = ref<number | null>(null)
const integrityDialog = ref<ChainIntegrityVerifyDialogHandle | null>(null)

function verifyRecordIntegrity(recordId: number) {
  if (integrityDialog.value) {
    void integrityDialog.value.verifyRecordIntegrity(recordId)
    return
  }
  pendingIntegrityRecordId.value = recordId
  hasOpenedIntegrity.value = true
}

watch(integrityDialog, (inst) => {
  if (inst && pendingIntegrityRecordId.value !== null) {
    const id = pendingIntegrityRecordId.value
    pendingIntegrityRecordId.value = null
    void inst.verifyRecordIntegrity(id)
  }
})

async function enterDetailFromAllowed() {
  if (!currentTarget.value) return
  bgFlow.breakGlassVisible.value = false
  try {
    const recRes = await getRecordDetailApi(currentTarget.value.id)
    if (recRes.code === 200) {
      const rec = recRes.data as MedicalRecordRow
      openCrossDetailView(rec, isBreakGlassRelease.value)
      if (rec?.is_tampered) {
        promptTamperedRecordWarning(rec)
      }
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      const e = err as { message?: string }
      ElMessage.error(e?.message || '获取病历详情失败')
    }
  }
}

function persistAdoptedAiToDraft(patch: {
  soap?: { subjective?: string; s?: string; objective?: string; o?: string; assessment?: string; a?: string; plan?: string; p?: string }
  treatment?: string
}) {
  try {
    const uid = auth.user?.id
    const scopedKey = uid ? `medtrust_encounter_draft_${uid}` : 'medtrust_encounter_draft'
    const raw = sessionStorage.getItem(scopedKey) || sessionStorage.getItem('medtrust_encounter_draft')
    if (!raw) return false
    const draft = JSON.parse(raw) as Record<string, any>
    if (!draft || draft.selectedPatientInfo?.id !== crossTargetPatient.value.id) return false
    draft.initForm = draft.initForm || {}
    draft.directForm = draft.directForm || {}
    if (patch.soap) {
      const s = patch.soap.subjective || patch.soap.s || ''
      const o = patch.soap.objective || patch.soap.o || ''
      const a = patch.soap.assessment || patch.soap.a || ''
      const p = patch.soap.plan || patch.soap.p || ''
      if (s) draft.initForm.chief_complaint = s
      if (o) draft.initForm.diagnostic_basis = o
      if (a) {
        if (draft.encounterMode === 'DIRECT') draft.directForm.diagnosis = a
        else draft.initForm.initial_diagnosis = a
      }
      if (p) draft.directForm.treatment_plan = p
    }
    if (patch.treatment) {
      const cur = String(draft.directForm.treatment_plan || '').trim()
      draft.directForm.treatment_plan = cur && !cur.includes(patch.treatment) ? `${cur}\n${patch.treatment}` : (cur || patch.treatment)
    }
    draft.timestamp = Date.now()
    sessionStorage.setItem(scopedKey, JSON.stringify(draft))
    return true
  } catch {
    return false
  }
}

function handleAdoptCrossSOAP(soap: { subjective?: string; s?: string; objective?: string; o?: string; assessment?: string; a?: string; plan?: string; p?: string }) {
  if (!soap) return
  const saved = persistAdoptedAiToDraft({ soap })
  const text = `【S】${soap.subjective || soap.s || ''}\n【O】${soap.objective || soap.o || ''}\n【A】${soap.assessment || soap.a || ''}\n【P】${soap.plan || soap.p || ''}`
  try { sessionStorage.setItem('medtrust_ai_adopted_soap', text) } catch {}
  if (saved) {
    ElMessage.success('已将跨院 SOAP 摘要回填至当前患者接诊草稿')
  } else {
    ElMessage.success('已暂存跨院 SOAP 摘要（可在接诊录入页直接粘贴引用）')
  }
}

function handleAdoptCrossTreatment(plan: unknown) {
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
  const saved = persistAdoptedAiToDraft({ treatment: text })
  try { sessionStorage.setItem('medtrust_ai_adopted_treatment', text) } catch {}
  if (saved) {
    ElMessage.success('已将既往处置方案写入当前患者接诊草稿')
  } else {
    ElMessage.success('已暂存既往处置方案供接诊参考')
  }
}

async function handleAccess(row: MedicalRecordRow) {
  currentTarget.value = row

  // 1. DOC-14: 严格以 row.has_access 为第一判据，避免本院未授权(PRIVATE/跨科)病历跳过安全网关预检
  if (row.has_access) {
    try {
      const recRes = await getRecordDetailApi(row.id)
      if (recRes.code === 200) {
        const rec = recRes.data as MedicalRecordRow
        openCrossDetailView(rec, row.access_type === 'BREAK_GLASS')
        if (rec?.is_tampered) {
          promptTamperedRecordWarning(rec)
        } else {
          ElMessage.success('【调阅放行】已核验权限凭据，解密病历成功')
        }
        return
      }
    } catch (err: unknown) {
      const e = err as { message?: string }
      console.warn('Direct record fetch failed, falling back to gateway access evaluation', e)
    }
  }

  // 2. 跨院未授权记录，向安全规则与风险网关提交调阅申请
  await bgFlow.submitAccessRequest(row)
}
</script>
