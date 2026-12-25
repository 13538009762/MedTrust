<template>
  <div class="patient-emergency-container">
    <transition name="mt-view-rise" mode="out-in">
      <div v-if="currentView === 'SEARCH'" key="search" class="emergency-search-view">
        <!-- 顶部检索区与快速定位 -->
        <div class="search-header-card">
          <div class="header-content">
            <div class="title-row">
              <div class="title-badge">
                <el-icon class="title-icon"><FirstAidKit /></el-icon>
                <h2>患者全景检索与急救调阅中心</h2>
              </div>
              <el-tag type="danger" effect="dark" class="emergency-mode-tag">
                <span class="live-pulse"></span> 临床急救响应就绪
              </el-tag>
            </div>
            <p class="subtitle">
              面向跨机构临床协同与急诊抢救：快速定位患者档案，调阅既往药物过敏史与生命体征，全览已授权就诊记录，支持全量/分批申请授权与急救破窗绿色通道。
            </p>

            <div class="search-controls-row">
              <div class="search-input-group">
                <el-input
                  v-model="searchKeyword"
                  placeholder="输入患者姓名、身份证号、手机号或患者编号检索..."
                  size="large"
                  clearable
                  :prefix-icon="Search"
                  class="patient-search-input"
                  @keyup.enter="triggerSearch"
                >
                  <template #append>
                    <el-button type="primary" :loading="searching" @click="triggerSearch">
                      定位患者
                    </el-button>
                  </template>
                </el-input>
              </div>
            </div>

            <!-- 多结果匹配消歧选择栏：检索到多位同名/相似患者时强制由医生核对选定 -->
            <div v-if="matchedCandidates.length > 1" class="candidate-disambiguation-bar mt-3">
              <div class="disambig-head">
                <el-icon color="#d97706"><WarningFilled /></el-icon>
                <span>共检索到 <strong>{{ matchedCandidates.length }}</strong> 位匹配患者，请核对身份证号与手机号后点击确认：</span>
              </div>
              <div class="disambig-list">
                <div
                  v-for="cand in matchedCandidates"
                  :key="cand.id"
                  class="disambig-item"
                  :class="{ active: selectedPatient?.id === cand.id }"
                  @click="confirmCandidatePatient(cand)"
                >
                  <span class="cand-name">{{ cand.real_name }}</span>
                  <el-tag size="small" plain>{{ cand.gender || '未登记' }} / {{ cand.age ? `${cand.age}岁` : '年龄未登记' }}</el-tag>
                  <span class="cand-meta mono">身份证：{{ maskIdCard(cand.id_card) }}</span>
                  <span class="cand-meta">手机：{{ cand.phone || '未登记' }}</span>
                  <el-button type="primary" size="small" plain class="ml-auto">选定此患者</el-button>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- 若未选定患者时的空态指引 -->
        <div v-if="!selectedPatient && !searching" class="empty-patient-guide">
          <el-empty description="输入患者姓名、身份证号、手机号或患者编号定位患者">
            <template #image>
              <div class="empty-icon-wrap">
                <el-icon :size="64" color="#059669"><Search /></el-icon>
              </div>
            </template>
            <div class="guide-features">
              <div class="guide-item">
                <el-icon class="g-icon green"><CircleCheck /></el-icon>
                <span>快速检索医联体跨院已授权病历</span>
              </div>
              <div class="guide-item">
                <el-icon class="g-icon red"><WarningFilled /></el-icon>
                <span>抢救核心：ABO血型、药物过敏与生命体征速查</span>
              </div>
              <div class="guide-item">
                <el-icon class="g-icon blue"><Key /></el-icon>
                <span>批量申请全量知情同意或分批勾选申请</span>
              </div>
              <div class="guide-item">
                <el-icon class="g-icon red"><FirstAidKit /></el-icon>
                <span>极危重症急救绿色通道（Break-Glass 存证上链）</span>
              </div>
            </div>
          </el-empty>
        </div>

        <!-- 当已选中目标患者时：展示 3 层完整界面 -->
        <div v-else-if="selectedPatient" class="patient-main-content">
          <EmergencyPatientBentoHeader
            :patient="selectedPatient"
            :loading-records="loadingRecords"
            :infection-alert-loading="infectionAlertLoading"
            :infection-alert-error="infectionAlertError"
            :latest-vital-timestamp="latestVitalTimestamp"
            :unauthorized-count="unauthorizedCount"
            :selected-unauthorized-count="selectedUnauthorizedRows.length"
            :disable-profile-edit="disableProfileEdit"
            :edit-disabled-title="editDisabledTitle"
            @copy-text="copyText"
            @open-edit-profile="emergencyProfileDialogVisible = true"
            @refresh="refreshPatientRecords"
            @open-all-consent="openAllConsentDialog"
            @open-batch-consent="openBatchConsentDialog"
            @open-key-unlock="accessDialogsRef?.openKeyUnlock()"
            @open-break-glass="accessDialogsRef?.openBreakGlass()"
            @open-ai-diagnostic="aiDiagnosticVisible = true"
          />

          <EmergencyRecordListPanel
            ref="recordListRef"
            v-model:selected-record-rows="selectedRecordRows"
            :patient-records="patientRecords"
            :loading-records="loadingRecords"
            :hospitals="hospitals"
            :departments="departments"
            :current-hospital-id="auth.user?.hospital_id"
            :is-wide-screen="isWideScreen"
            :authorized-count="authorizedCount"
            :unauthorized-count="unauthorizedCount"
            :local-count="localCount"
            :selected-unauthorized-count="selectedUnauthorizedRows.length"
            @view-detail="viewRecordDetail"
            @request-consent="openSingleConsentDialog"
            @open-batch-consent="openBatchConsentDialog"
            @refresh="refreshPatientRecords"
          />
        </div>
      </div>

      <!-- 居中简洁病历详情视图 -->
      <EmergencyRecordDetailCard
        v-else-if="currentView === 'DETAIL'"
        :key="`detail_${activeRecord?.id ?? 'none'}`"
        :record="activeRecord"
        :loading="loadingDetail"
        :selected-patient-name="selectedPatient?.real_name"
        :hospitals="hospitals"
        :departments="departments"
        @back="returnToSearchView"
        @copy-text="copyText"
      />
    </transition>

    <EmergencyAccessDialogs
      ref="accessDialogsRef"
      v-model:all-consent-visible="allConsentDialogVisible"
      v-model:batch-consent-visible="batchConsentDialogVisible"
      v-model:key-unlock-visible="keyUnlockDialogVisible"
      v-model:emergency-visible="emergencyDialogVisible"
      :selected-patient="selectedPatient"
      :selected-unauthorized-rows="selectedUnauthorizedRows"
      :hospitals="hospitals"
      :departments="departments"
      @refresh="refreshPatientRecords"
      @clear-selection="clearRecordSelection"
    />

    <AiDiagnosticDialog
      v-model="aiDiagnosticVisible"
      :patient="selectedPatient"
      :current-symptoms="''"
      :present-illness="''"
      :vital-signs="selectedPatient?.latest_vital_signs || ''"
      :department-name="'急诊与全景调阅中心'"
      @adopt-soap="handleAdoptEmergencySOAP"
      @adopt-treatment="handleAdoptEmergencyTreatment"
    />

    <EmergencyProfileEditDialog
      v-model="emergencyProfileDialogVisible"
      mode="doctor"
      :patient-name="selectedPatient?.real_name"
      :initial-profile="selectedPatient"
      :saving="savingEmergencyProfile"
      @submit="handleSaveEmergencyProfile"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, onActivated, onDeactivated } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import {
  Search, FirstAidKit, CircleCheck, WarningFilled, Key,
} from '@element-plus/icons-vue'
import AiDiagnosticDialog from '@/components/AiDiagnosticDialog.vue'
import EmergencyProfileEditDialog from '@/components/EmergencyProfileEditDialog.vue'
import EmergencyPatientBentoHeader from './components/EmergencyPatientBentoHeader.vue'
import EmergencyRecordListPanel from './components/EmergencyRecordListPanel.vue'
import EmergencyAccessDialogs from './components/EmergencyAccessDialogs.vue'
import EmergencyRecordDetailCard from './components/EmergencyRecordDetailCard.vue'
import { getRecordDetailApi } from '@/api'
import { useAuthStore } from '@/stores/auth'
import { useWorkspaceTabsStore } from '@/stores/workspaceTabs'
import { useViewportMetrics } from '@/composables/useViewportMetrics'
import { useEmergencyPatientSearch, type SoapAdoptPayload } from '@/composables/useEmergencyPatientSearch'
import { copyTextToClipboard } from '@/utils/clipboardToast'
import { maskIdCardNumber } from '@/utils/userProfileUtils'
import { isErrorToastShown } from '@/utils/passwordPolicy'
import { getApiErrorMessage } from '@/utils/apiError'
import type { MedicalRecord, UpdateEmergencyProfileReq, User } from '@/types'

defineOptions({ name: 'PatientEmergencySearchView' })

const auth = useAuthStore()
const route = useRoute()
const workspaceTabs = useWorkspaceTabsStore()
const { isWideScreen } = useViewportMetrics({ wideBreakpoint: 1200 })

const PATIENT_SEARCH_ROUTE_KEY = '/doctor/patient-search'
const openedRecordSnapshots = new Map<string, MedicalRecord>()
let unregisterBaseHandler: (() => void) | null = null
let isUnmounted = false
let detailReqSeq = 0

const {
  searchKeyword, searching, candidatePatients, matchedCandidates, selectedPatient,
  patientRecords, loadingRecords, infectionAlertLoading, infectionAlertError,
  savingEmergencyProfile, hospitals, departments,
  loadOrgDictionaries, fetchCandidatePatients, handleSearch, selectPatient,
  refreshPatientRecords, saveEmergencyProfile, persistEmergencyAdoptedAiToDraft,
} = useEmergencyPatientSearch(() => auth.user?.id)

const recordListRef = ref<InstanceType<typeof EmergencyRecordListPanel>>()
const accessDialogsRef = ref<InstanceType<typeof EmergencyAccessDialogs>>()
const selectedRecordRows = ref<MedicalRecord[]>([])

const currentView = ref<'SEARCH' | 'DETAIL'>('SEARCH')
const activeRecord = ref<MedicalRecord | null>(null)
const loadingDetail = ref(false)

const allConsentDialogVisible = ref(false)
const batchConsentDialogVisible = ref(false)
const keyUnlockDialogVisible = ref(false)
const emergencyDialogVisible = ref(false)
const aiDiagnosticVisible = ref(false)
const emergencyProfileDialogVisible = ref(false)

const disableProfileEdit = computed(() => auth.user?.status === 'RESTRICTED' || auth.user?.hospital_status === 0)
const editDisabledTitle = computed(() => {
  if (auth.user?.status === 'RESTRICTED') return '当前账号处于监管受限状态，无法修改急救档案'
  if (auth.user?.hospital_status === 0) return '所属机构已停用'
  return '核验并编辑该患者急救健康档案'
})

const latestVitalTimestamp = computed(() => {
  const patient = selectedPatient.value as (User & { latest_vital_time?: string; latest_visit_time?: string }) | null
  const explicitTime = patient?.latest_vital_time || patient?.latest_visit_time
  if (explicitTime) return String(explicitTime).replace('T', ' ').slice(0, 16)
  const withVitals = patientRecords.value.find((r) => Boolean(r?.has_access && r?.vital_signs && String(r.vital_signs).trim()))
  if (withVitals?.created_at) {
    return `${String(withVitals.created_at).replace('T', ' ').slice(0, 16)}（最近历史记录，请结合床旁实测核对）`
  }
  return '来源于最近历史记录，请结合床旁实测核对'
})

const authorizedCount = computed(() => patientRecords.value.filter((r) => r.has_access).length)
const unauthorizedCount = computed(() => patientRecords.value.filter((r) => !r.has_access).length)
const localCount = computed(() => patientRecords.value.filter((r) => r.hospital_id === auth.user?.hospital_id).length)
const selectedUnauthorizedRows = computed(() => selectedRecordRows.value.filter((r) => !r.has_access))

function maskIdCard(id?: string): string {
  return maskIdCardNumber(id) || '未登记'
}

function clearRecordSelection(): void {
  recordListRef.value?.clearSelection()
  selectedRecordRows.value = []
}

function resetSelectionOnPatientSwitch(): void {
  recordListRef.value?.resetPagination()
  clearRecordSelection()
}

function triggerSearch(): void {
  void handleSearch(resetSelectionOnPatientSwitch)
}

function confirmCandidatePatient(patient: User): void {
  matchedCandidates.value = []
  void selectPatient(patient, resetSelectionOnPatientSwitch)
  ElMessage.success(`已确认选定患者「${patient.real_name}」`)
}

async function copyText(text: string, label: string): Promise<void> {
  if (!text) return
  const ok = await copyTextToClipboard(text)
  ElMessage[ok ? 'success' : 'warning'](ok ? `已复制${label}到剪贴板` : `浏览器暂不支持自动复制，请手动复制${label}`)
}

function returnToSearchView(): void {
  currentView.value = 'SEARCH'
  workspaceTabs.deactivateSubTabs(PATIENT_SEARCH_ROUTE_KEY)
}

async function viewRecordDetail(record: MedicalRecord): Promise<void> {
  if (!record?.id) return
  const seq = ++detailReqSeq
  activeRecord.value = record
  currentView.value = 'DETAIL'
  loadingDetail.value = true
  try {
    const res = await getRecordDetailApi(record.id)
    if (seq !== detailReqSeq || isUnmounted) return
    if (res?.code === 200 && res?.data) {
      const merged: MedicalRecord = {
        ...record,
        ...res.data,
        access_type: res.data.access_type || record.access_type,
      }
      activeRecord.value = merged
      const tabId = `ps_detail_${record.id}`
      openedRecordSnapshots.set(tabId, merged)
      const pName = selectedPatient.value?.real_name || merged.patient_name || `患者#${merged.patient_id || ''}`
      workspaceTabs.openSubTab({
        id: tabId,
        routeKey: PATIENT_SEARCH_ROUTE_KEY,
        kind: 'EMERGENCY_DETAIL',
        title: `急救病历 · ${pName}`,
        tooltip: `急救全景病历 · ${pName} (${merged.record_no || ''})`,
        onActivate: () => {
          const snap = openedRecordSnapshots.get(tabId)
          if (snap) activeRecord.value = snap
          currentView.value = 'DETAIL'
        },
        onClose: () => {
          openedRecordSnapshots.delete(tabId)
          if (activeRecord.value?.id === record.id) currentView.value = 'SEARCH'
        },
      })
    } else {
      currentView.value = 'SEARCH'
      ElMessage.error(res?.message || '获取实时核验病历详情失败')
    }
  } catch (err: unknown) {
    if (seq !== detailReqSeq || isUnmounted) return
    currentView.value = 'SEARCH'
    if (!isErrorToastShown(err)) ElMessage.error(getApiErrorMessage(err, '病历详情权限核验失败，无法展示'))
  } finally {
    if (seq === detailReqSeq && !isUnmounted) loadingDetail.value = false
  }
}

function openSingleConsentDialog(record: MedicalRecord): void {
  selectedRecordRows.value = [record]
  batchConsentDialogVisible.value = true
}

function openAllConsentDialog(): void {
  if (!selectedPatient.value) return
  allConsentDialogVisible.value = true
}

function openBatchConsentDialog(): void {
  if (selectedUnauthorizedRows.value.length === 0) {
    ElMessage.warning('请先在下方病历表格中勾选需要申请调阅的未授权病历')
    return
  }
  batchConsentDialogVisible.value = true
}

async function handleSaveEmergencyProfile(payload: UpdateEmergencyProfileReq): Promise<void> {
  const ok = await saveEmergencyProfile(payload)
  if (ok) emergencyProfileDialogVisible.value = false
}

function handleAdoptEmergencySOAP(soap: SoapAdoptPayload): void {
  if (!soap) return
  const saved = persistEmergencyAdoptedAiToDraft({ soap })
  const text = `【S】${soap.subjective || soap.s || ''}\n【O】${soap.objective || soap.o || ''}\n【A】${soap.assessment || soap.a || ''}\n【P】${soap.plan || soap.p || ''}`
  try { sessionStorage.setItem('medtrust_ai_adopted_soap', text) } catch { /* ignore storage errors */ }
  ElMessage.success(saved ? '已将跨院 SOAP 摘要回填至当前患者接诊草稿' : '已暂存跨院 SOAP 摘要供接诊参考')
}

function handleAdoptEmergencyTreatment(plan: unknown): void {
  const text = typeof plan === 'string'
    ? plan.trim()
    : (plan && typeof plan === 'object'
        ? String((plan as Record<string, unknown>).plan || (plan as Record<string, unknown>).treatment_plan || (plan as Record<string, unknown>).summary || JSON.stringify(plan)).trim()
        : '')
  if (!text) return
  const saved = persistEmergencyAdoptedAiToDraft({ treatment: text })
  try { sessionStorage.setItem('medtrust_ai_adopted_treatment', text) } catch { /* ignore storage errors */ }
  ElMessage.success(saved ? '已将既往处置方案写入当前患者接诊草稿' : '已暂存既往处置方案供接诊参考')
}

onMounted(() => {
  unregisterBaseHandler = workspaceTabs.registerBaseListHandler(PATIENT_SEARCH_ROUTE_KEY, () => {
    currentView.value = 'SEARCH'
  })
  void loadOrgDictionaries()
  void fetchCandidatePatients(resetSelectionOnPatientSwitch)
})

onActivated(() => {
  const qPatId = route.query.patient_id ? Number(route.query.patient_id) : 0
  const qIdCard = typeof route.query.id_card === 'string' ? route.query.id_card : undefined
  if (qPatId && selectedPatient.value?.id !== qPatId) {
    workspaceTabs.deactivateSubTabs(PATIENT_SEARCH_ROUTE_KEY)
    currentView.value = 'SEARCH'
    const match = candidatePatients.value.find((p) => p.id === qPatId)
    if (match) void selectPatient(match, resetSelectionOnPatientSwitch)
    else void fetchCandidatePatients(resetSelectionOnPatientSwitch)
    return
  }
  if (qIdCard && selectedPatient.value?.id_card !== qIdCard) {
    workspaceTabs.deactivateSubTabs(PATIENT_SEARCH_ROUTE_KEY)
    currentView.value = 'SEARCH'
    const match = candidatePatients.value.find((p) => p.id_card === qIdCard)
    if (match) void selectPatient(match, resetSelectionOnPatientSwitch)
    else void fetchCandidatePatients(resetSelectionOnPatientSwitch)
    return
  }
  const activeId = workspaceTabs.getActiveSubTabId(PATIENT_SEARCH_ROUTE_KEY)
  if (activeId) {
    const snap = openedRecordSnapshots.get(activeId)
    if (snap) {
      activeRecord.value = snap
      currentView.value = 'DETAIL'
      return
    }
  }
  currentView.value = 'SEARCH'
})

onDeactivated(() => {
  // 保持 keep-alive 状态
})

onUnmounted(() => {
  isUnmounted = true
  unregisterBaseHandler?.()
  unregisterBaseHandler = null
  workspaceTabs.clearRouteSubTabs(PATIENT_SEARCH_ROUTE_KEY)
  openedRecordSnapshots.clear()
})
</script>

<style scoped src="./PatientEmergencySearchView.css"></style>
