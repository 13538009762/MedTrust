<template>
  <!-- 视图一：临床就诊记录列表与统计看板 (LIST) -->
  <div class="records-list-wrapper">
    <!-- 顶部四列清透波纹 KPI 指标卡片（点击联动快捷筛选） -->
    <div class="stats-grid kpi-spark-grid">
      <button
        type="button"
        class="stat-card blue is-clickable kpi-spark-card"
        :class="{ 'is-active-stat': statusFilterModel === 'ALL' }"
        @click="statusFilterModel = 'ALL'"
      >
        <div class="stat-icon">
          <el-icon><Document /></el-icon>
        </div>
        <div class="stat-info">
          <div class="stat-value">{{ records.length }}</div>
          <div class="stat-label">累计就诊记录</div>
        </div>
        <svg class="kpi-wave-svg" viewBox="0 0 180 68" preserveAspectRatio="none" aria-hidden="true">
          <defs>
            <linearGradient id="kpiWaveBlue" x1="0%" y1="0%" x2="0%" y2="100%">
              <stop offset="0%" stop-color="#3b82f6" stop-opacity="0.22" />
              <stop offset="100%" stop-color="#3b82f6" stop-opacity="0.02" />
            </linearGradient>
          </defs>
          <path d="M0,56 C32,52 54,32 86,38 C118,44 142,14 180,18 L180,68 L0,68 Z" fill="url(#kpiWaveBlue)" />
          <path d="M0,56 C32,52 54,32 86,38 C118,44 142,14 180,18" fill="none" stroke="#60a5fa" stroke-opacity="0.35" stroke-width="1.5" />
        </svg>
      </button>

      <button
        type="button"
        class="stat-card amber is-clickable kpi-spark-card"
        :class="{ 'is-active-stat': statusFilterModel === 'WAITING_EXAM' }"
        @click="statusFilterModel = 'WAITING_EXAM'"
      >
        <div class="stat-icon">
          <el-icon><Timer /></el-icon>
        </div>
        <div class="stat-info">
          <div class="stat-value">{{ waitingExamCount }}</div>
          <div class="stat-label">待医技检查 <span class="stat-sub-meta">(进行中)</span></div>
        </div>
        <svg class="kpi-wave-svg" viewBox="0 0 180 68" preserveAspectRatio="none" aria-hidden="true">
          <defs>
            <linearGradient id="kpiWaveAmber" x1="0%" y1="0%" x2="0%" y2="100%">
              <stop offset="0%" stop-color="#f59e0b" stop-opacity="0.22" />
              <stop offset="100%" stop-color="#f59e0b" stop-opacity="0.02" />
            </linearGradient>
          </defs>
          <path d="M0,58 C38,44 64,52 98,34 C132,16 154,26 180,16 L180,68 L0,68 Z" fill="url(#kpiWaveAmber)" />
          <path d="M0,58 C38,44 64,52 98,34 C132,16 154,26 180,16" fill="none" stroke="#fbbf24" stroke-opacity="0.35" stroke-width="1.5" />
        </svg>
      </button>

      <button
        type="button"
        class="stat-card green is-clickable kpi-spark-card"
        :class="{ 'is-active-stat': statusFilterModel === 'EXAM_COMPLETED' }"
        @click="statusFilterModel = 'EXAM_COMPLETED'"
      >
        <div class="stat-icon">
          <el-icon><CircleCheckFilled /></el-icon>
        </div>
        <div class="stat-info">
          <div class="stat-value">{{ examCompletedCount }}</div>
          <div class="stat-label">待下最终确诊 <span class="stat-sub-meta">(已回传)</span></div>
        </div>
        <svg class="kpi-wave-svg" viewBox="0 0 180 68" preserveAspectRatio="none" aria-hidden="true">
          <defs>
            <linearGradient id="kpiWaveGreen" x1="0%" y1="0%" x2="0%" y2="100%">
              <stop offset="0%" stop-color="#10b981" stop-opacity="0.22" />
              <stop offset="100%" stop-color="#10b981" stop-opacity="0.02" />
            </linearGradient>
          </defs>
          <path d="M0,56 C28,50 60,46 92,30 C124,14 150,24 180,12 L180,68 L0,68 Z" fill="url(#kpiWaveGreen)" />
          <path d="M0,56 C28,50 60,46 92,30 C124,14 150,24 180,12" fill="none" stroke="#34d399" stroke-opacity="0.35" stroke-width="1.5" />
        </svg>
      </button>

      <button
        type="button"
        class="stat-card purple is-clickable kpi-spark-card"
        :class="{ 'is-active-stat': statusFilterModel === 'COMPLETED' }"
        @click="statusFilterModel = 'COMPLETED'"
      >
        <div class="stat-icon">
          <svg width="22" height="22" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <path d="M12 2.5L4.5 5.6V11.3C4.5 16.2 7.7 20.6 12 22C16.3 20.6 19.5 16.2 19.5 11.3V5.6L12 2.5Z" fill="currentColor" fill-opacity="0.24" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" />
            <path d="M9.1 12.2L11.1 14.2L15.1 10" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </div>
        <div class="stat-info">
          <div class="stat-value">{{ completedCount }}</div>
          <div class="stat-label">已归档存证 <span v-if="records.length > 0" class="stat-sub-meta">({{ archiveRateText }})</span></div>
        </div>
        <svg class="kpi-wave-svg" viewBox="0 0 180 68" preserveAspectRatio="none" aria-hidden="true">
          <defs>
            <linearGradient id="kpiWavePurple" x1="0%" y1="0%" x2="0%" y2="100%">
              <stop offset="0%" stop-color="#6366f1" stop-opacity="0.22" />
              <stop offset="100%" stop-color="#6366f1" stop-opacity="0.02" />
            </linearGradient>
          </defs>
          <path d="M0,58 C34,54 58,36 96,40 C130,43 152,18 180,14 L180,68 L0,68 Z" fill="url(#kpiWavePurple)" />
          <path d="M0,58 C34,54 58,36 96,40 C130,43 152,18 180,14" fill="none" stroke="#818cf8" stroke-opacity="0.35" stroke-width="1.5" />
        </svg>
      </button>
    </div>

    <!-- 主内容瓷白悬浮卡片 -->
    <el-card class="main-card clinical-records-card" shadow="never">
      <template #header>
        <div class="card-header">
          <div class="header-title-group">
            <span class="title-accent-bar" aria-hidden="true"></span>
            <h2 class="header-title">临床就诊记录管理</h2>
            <span class="header-subtitle">管理患者的就诊记录与医疗文档，支持多院区协同共享</span>
          </div>

          <div class="header-actions">
            <el-button
              v-if="hasSavedDraft"
              type="warning"
              plain
              class="btn-draft-restore"
              :icon="Document"
              @click="$emit('restore-draft')"
            >
              恢复草稿【{{ draftPatientName }}】
            </el-button>

            <el-button
              class="btn-emergency-soft"
              @click="$router.push('/doctor/patient-search')"
            >
              <el-icon class="mr-1"><FirstAidKit /></el-icon>
              患者检索与急救调阅
            </el-button>

            <el-button
              type="primary"
              class="btn-create-encounter"
              :icon="Plus"
              @click="$emit('create-encounter')"
            >
              新建就诊记录
            </el-button>

            <el-button
              class="btn-export-soft"
              :icon="Download"
              :disabled="displayFilteredRecords.length === 0"
              @click="handleExportRecords"
            >
              {{ selectedRows.length > 0 ? `导出已选 (${selectedRows.length})` : '导出' }}
            </el-button>

            <el-button
              class="btn-refresh-icon"
              :icon="Refresh"
              title="刷新就诊记录列表"
              aria-label="刷新就诊记录列表"
              @click="$emit('refresh')"
            />
          </div>
        </div>
      </template>

      <!-- 状态胶囊筛选条 + 搜索框 + 高级筛选弹出层 -->
      <div class="table-toolbar">
        <div class="status-pill-tabs" role="tablist" aria-label="就诊状态筛选">
          <button
            v-for="tab in statusTabOptions"
            :key="tab.value"
            type="button"
            role="tab"
            :aria-selected="statusFilterModel === tab.value"
            class="status-pill-btn"
            :class="{ 'is-active': statusFilterModel === tab.value }"
            @click="statusFilterModel = tab.value"
          >
            {{ tab.label }} ({{ tab.count }})
          </button>
        </div>

        <div class="toolbar-right-controls">
          <el-input
            v-model="searchKeywordModel"
            placeholder="搜索患者、就诊号、诊断或检查..."
            class="clinical-search-input"
            clearable
          >
            <template #prefix>
              <el-icon class="search-prefix-icon"><Search /></el-icon>
            </template>
          </el-input>

          <el-popover placement="bottom-end" :width="340" trigger="click" popper-class="mt-adv-filter-popover">
            <template #reference>
              <button
                type="button"
                class="adv-filter-btn"
                :class="{ 'has-active-filters': activeAdvancedFilterCount > 0 }"
              >
                <el-icon :size="14"><Filter /></el-icon>
                <span>高级筛选</span>
                <span v-if="activeAdvancedFilterCount > 0" class="adv-count-pill">
                  {{ activeAdvancedFilterCount }}
                </span>
                <el-icon :size="12" class="adv-arrow"><ArrowDown /></el-icon>
              </button>
            </template>

            <div class="adv-filter-panel">
              <div class="afp-head">
                <span class="afp-title">多维条件筛选</span>
                <el-button
                  v-if="activeAdvancedFilterCount > 0"
                  link
                  type="primary"
                  size="small"
                  @click="resetAdvancedFilters"
                >
                  重置条件
                </el-button>
              </div>

              <div class="afp-field">
                <label class="afp-label">就诊类型</label>
                <el-select v-model="advEncounterType" size="small" style="width: 100%">
                  <el-option label="全部就诊类型" value="ALL" />
                  <el-option label="普通门诊" value="OUTPATIENT" />
                  <el-option label="急诊救治" value="EMERGENCY" />
                  <el-option label="住院就诊" value="INPATIENT" />
                </el-select>
              </div>

              <div class="afp-field">
                <label class="afp-label">就诊科室</label>
                <el-select v-model="advDepartment" size="small" style="width: 100%" filterable>
                  <el-option label="全部科室" value="ALL" />
                  <el-option v-for="dept in availableDepartments" :key="dept" :label="dept" :value="dept" />
                </el-select>
              </div>

              <div class="afp-field">
                <label class="afp-label">医技检查项</label>
                <el-select v-model="advExamFilter" size="small" style="width: 100%">
                  <el-option label="全部记录" value="ALL" />
                  <el-option label="含医技辅助检查" value="HAS_EXAM" />
                  <el-option label="无医技检查（直接确诊）" value="NO_EXAM" />
                </el-select>
              </div>

              <div class="afp-field">
                <label class="afp-label">安全与存证风险</label>
                <el-select v-model="advRiskFilter" size="small" style="width: 100%">
                  <el-option label="全部状态" value="ALL" />
                  <el-option label="仅看传染病防护预警" value="INFECTION_RISK" />
                  <el-option label="仅看链上防篡改告警" value="TAMPERED" />
                </el-select>
              </div>
            </div>
          </el-popover>
        </div>
      </div>

      <!-- 临床就诊记录表格 -->
      <el-table
        :data="displayPagedRecords"
        v-loading="loading"
        class="doctor-records-table is-timeline-clickable"
        style="width: 100%"
        @row-click="handleTableRowClick"
        @selection-change="handleSelectionChange"
      >
        <el-table-column type="selection" width="36" align="center" />

        <el-table-column prop="record_no" label="就诊号" min-width="130" show-overflow-tooltip>
          <template #default="{ row }">
            <span class="record-no-text mono">{{ row.record_no }}</span>
          </template>
        </el-table-column>

        <el-table-column label="患者信息" min-width="174">
          <template #default="{ row }">
            <div class="patient-info-cell">
              <button
                type="button"
                class="patient-timeline-link"
                title="点击打开右侧抽屉查看该患者既往病例时间线"
                @click.stop="openPatientTimelineDrawer(row)"
              >
                <span class="patient-mini-avatar" :class="getPatientAvatarTone(row)">
                  <img
                    v-if="getPatientAvatarUrl(row)"
                    :src="getPatientAvatarUrl(row)"
                    :alt="formatPatientName(row)"
                    class="pma-img"
                  />
                  <span v-else>{{ formatPatientName(row).charAt(0) }}</span>
                </span>
                <span class="patient-name-text">{{ formatPatientName(row) }}</span>
              </button>

              <span v-if="getPatientDemoMeta(row)" class="patient-demo-meta">
                {{ getPatientDemoMeta(row) }}
              </span>

              <el-tooltip
                v-if="row.infection_alert?.has_risk"
                :content="`医护安全预警：该患者有传染病携带史（${row.infection_alert.summary}）`"
                placement="top"
              >
                <span
                  class="infection-mini-pill"
                  role="button"
                  tabindex="0"
                  @click.stop="$emit('view-detail', row)"
                  @keydown.enter.stop.prevent="$emit('view-detail', row)"
                >
                  预警
                </span>
              </el-tooltip>
            </div>
          </template>
        </el-table-column>

        <el-table-column prop="encounter_type" label="就诊类型" width="84">
          <template #default="{ row }">
            <span class="encounter-type-pill" :class="getEncounterTypeClass(row.encounter_type)">
              {{ formatEncounterType(row.encounter_type) }}
            </span>
          </template>
        </el-table-column>

        <el-table-column prop="department_name" label="就诊科室" width="84">
          <template #default="{ row }">
            <span class="dept-cell-text">{{ row.department_name || '综合门诊' }}</span>
          </template>
        </el-table-column>

        <el-table-column label="临床初步诊断" min-width="116">
          <template #default="{ row }">
            <div class="diagnosis-cell">
              <div v-if="row.diagnosis" class="diag-primary-text">
                {{ row.diagnosis }}
              </div>
              <div v-else-if="row.initial_diagnosis" class="diag-initial-text">
                <span class="diag-prefix-tag">初诊</span>
                <span>{{ row.initial_diagnosis }}</span>
              </div>
              <div v-else class="diag-muted-text">
                {{ row.chief_complaint || '临床记录中' }}
              </div>

              <div v-if="row.need_exam || row.exam_items" class="exam-inline-meta">
                <span class="exam-inline-chip">{{ row.exam_items || '辅助检查' }}</span>
              </div>
            </div>
          </template>
        </el-table-column>

        <el-table-column prop="created_at" label="就诊时间" width="132">
          <template #default="{ row }">
            <span class="time-cell-text mono">{{ formatTime(row.created_at) }}</span>
          </template>
        </el-table-column>

        <el-table-column label="状态" width="92">
          <template #default="{ row }">
            <ChainVerifyBadge v-if="row.is_tampered" status="tampered" label="存在篡改" />
            <span v-else class="status-dot-pill" :class="getStatusPillMeta(row).cls">
              <span class="sdp-dot"></span>
              <span>{{ getStatusPillMeta(row).label }}</span>
            </span>
          </template>
        </el-table-column>

        <el-table-column label="操作" width="104">
          <template #default="{ row }">
            <div class="row-actions-cell" @click.stop>
              <button
                v-if="canFinalizeEncounter(row)"
                type="button"
                class="row-action-link is-urgent"
                @click="$emit('open-final', row)"
              >
                终诊
              </button>

              <button
                v-else-if="row.status === 'WAITING_EXAM' || row.status === 'PROCESSING_EXAM'"
                type="button"
                class="row-action-link"
                @click="$emit('view-detail', row)"
              >
                进度
              </button>

              <button
                v-else
                type="button"
                class="row-action-link"
                @click="$emit('view-detail', row)"
              >
                查看
              </button>

              <el-dropdown trigger="click" placement="bottom-end" @command="(cmd: string) => handleMoreCommand(cmd, row)">
                <button type="button" class="row-more-trigger">
                  <span>更多</span>
                  <el-icon :size="11"><ArrowDown /></el-icon>
                </button>
                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item command="detail">调阅全景病历</el-dropdown-item>
                    <el-dropdown-item
                      v-if="canFinalizeEncounter(row)"
                      command="final"
                    >
                      下达最终诊断
                    </el-dropdown-item>
                    <el-dropdown-item command="timeline">查看既往病例时间线</el-dropdown-item>
                    <el-dropdown-item command="pdf">查阅红头 PDF 病历</el-dropdown-item>
                    <el-dropdown-item command="copy" divided>复制就诊单号</el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
            </div>
          </template>
        </el-table-column>
      </el-table>

      <!-- 表格分页控制 -->
      <div class="table-pagination-wrapper">
        <span class="pagination-info">
          共 {{ displayFilteredRecords.length }} 条记录，当前第 {{ currentPage }} / {{ totalPages }} 页
        </span>
        <el-pagination
          v-model:current-page="pageModel"
          v-model:page-size="sizeModel"
          :page-sizes="[10, 20, 50]"
          :total="displayFilteredRecords.length"
          layout="prev, pager, next, sizes"
          background
          size="default"
        />
      </div>
    </el-card>

    <!-- 右侧病例时间线抽屉（点击候诊患者时非破坏式预览既往就诊史） -->
    <el-drawer
      v-model="timelineDrawerVisible"
      direction="rtl"
      size="540px"
      append-to-body
      :lock-scroll="false"
      destroy-on-close
    >
      <template #header>
        <div class="timeline-drawer-head">
          <div class="tdh-title-row">
            <span class="tdh-title">
              {{ activeDrawerRecord ? formatPatientName(activeDrawerRecord) : '患者' }} · 既往病例时间线
            </span>
            <el-tag
              v-if="activeDrawerRecord?.infection_alert?.has_risk"
              size="small"
              type="danger"
              effect="dark"
            >
              防护预警
            </el-tag>
          </div>
          <div class="tdh-sub">
            预载近 15 条跨院及本院归档病历，按时间倒序展示病因、症状现象、诊断与链上核验指纹
          </div>
        </div>
      </template>

      <div class="timeline-drawer-body">
        <div class="tdh-toolbar">
          <span v-if="activeDrawerRecord?.record_no" class="mono tdh-current-no">
            当前就诊单号：{{ activeDrawerRecord.record_no }}
          </span>
          <el-button
            size="small"
            plain
            :icon="Refresh"
            :loading="drawerLoading"
            @click="refreshDrawerTimeline"
          >
            刷新时间线
          </el-button>
        </div>

        <PatientClinicalTimeline
          :records="drawerRecords"
          :loading="drawerLoading"
          :compact="false"
          :allow-adopt="false"
          :allow-request-access="false"
          :current-hospital-id="auth.user?.hospital_id"
          empty-description="该患者暂无可展示的既往病例时间线记录"
          @view-detail="handleDrawerViewDetail"
        />
      </div>
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  Plus,
  Refresh,
  Search,
  Document,
  Timer,
  CircleCheckFilled,
  FirstAidKit,
  Download,
  Filter,
  ArrowDown,
} from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import ChainVerifyBadge from '@/components/common/ChainVerifyBadge.vue'
import PatientClinicalTimeline from '@/components/clinical/PatientClinicalTimeline.vue'
import { usePatientTimeline } from '@/composables/usePatientTimeline'
import { useAuthStore } from '@/stores/auth'
import { formatEncounterType, formatRecordStatus, formatTime } from '@/utils/recordFormatters'
import type { MedicalRecordRow, PatientOption } from '@/types/clinical'

const props = withDefaults(
  defineProps<{
    records: MedicalRecordRow[]
    filteredRecords: MedicalRecordRow[]
    pagedRecords: MedicalRecordRow[]
    patientList?: PatientOption[]
    loading: boolean
    activeStatusFilter: string
    searchKeyword: string
    currentPage: number
    pageSize: number
    waitingExamCount: number
    examCompletedCount: number
    completedCount: number
    isWideScreen: boolean
    hasSavedDraft: boolean
    draftPatientName: string
    formatPatientName: (rec?: MedicalRecordRow) => string
  }>(),
  {
    patientList: () => [],
  }
)

const emit = defineEmits<{
  (e: 'update:activeStatusFilter', val: string): void
  (e: 'update:searchKeyword', val: string): void
  (e: 'update:currentPage', val: number): void
  (e: 'update:pageSize', val: number): void
  (e: 'create-encounter'): void
  (e: 'restore-draft'): void
  (e: 'refresh'): void
  (e: 'open-final', row: MedicalRecordRow): void
  (e: 'view-detail', row: MedicalRecordRow): void
  (e: 'preview-pdf', row: MedicalRecordRow): void
  (e: 'copy-text', text: string, label: string): void
}>()

const statusFilterModel = computed({
  get: () => props.activeStatusFilter,
  set: (val: string) => emit('update:activeStatusFilter', val),
})
const searchKeywordModel = computed({
  get: () => props.searchKeyword,
  set: (val: string) => emit('update:searchKeyword', val),
})
const pageModel = computed({
  get: () => props.currentPage,
  set: (val: number) => emit('update:currentPage', val),
})
const sizeModel = computed({
  get: () => props.pageSize,
  set: (val: number) => emit('update:pageSize', val),
})

const archiveRateText = computed(() => {
  if (!props.records.length) return '0%'
  return `${Math.round((props.completedCount / props.records.length) * 100)}%`
})

const statusTabOptions = computed(() => [
  { value: 'ALL', label: '全部', count: props.records.length },
  { value: 'WAITING_EXAM', label: '待医技检查', count: props.waitingExamCount },
  { value: 'EXAM_COMPLETED', label: '待下确诊', count: props.examCompletedCount },
  { value: 'COMPLETED', label: '已归档', count: props.completedCount },
])

// ── 高级筛选 ──
const advEncounterType = ref<string>('ALL')
const advDepartment = ref<string>('ALL')
const advExamFilter = ref<string>('ALL')
const advRiskFilter = ref<string>('ALL')

const availableDepartments = computed<string[]>(() => {
  const set = new Set<string>()
  props.records.forEach((r) => {
    const dept = (r.department_name || '').trim()
    if (dept) set.add(dept)
  })
  return Array.from(set)
})

const activeAdvancedFilterCount = computed(() => {
  let count = 0
  if (advEncounterType.value !== 'ALL') count++
  if (advDepartment.value !== 'ALL') count++
  if (advExamFilter.value !== 'ALL') count++
  if (advRiskFilter.value !== 'ALL') count++
  return count
})

function resetAdvancedFilters() {
  advEncounterType.value = 'ALL'
  advDepartment.value = 'ALL'
  advExamFilter.value = 'ALL'
  advRiskFilter.value = 'ALL'
}

const displayFilteredRecords = computed<MedicalRecordRow[]>(() => {
  if (activeAdvancedFilterCount.value === 0) {
    return props.filteredRecords
  }
  return props.filteredRecords.filter((row) => {
    if (advEncounterType.value !== 'ALL' && (row.encounter_type || 'OUTPATIENT') !== advEncounterType.value) {
      return false
    }
    if (advDepartment.value !== 'ALL' && (row.department_name || '综合门诊') !== advDepartment.value) {
      return false
    }
    if (advExamFilter.value === 'HAS_EXAM' && !(row.need_exam || row.exam_items)) {
      return false
    }
    if (advExamFilter.value === 'NO_EXAM' && (row.need_exam || row.exam_items)) {
      return false
    }
    if (advRiskFilter.value === 'INFECTION_RISK' && !row.infection_alert?.has_risk) {
      return false
    }
    if (advRiskFilter.value === 'TAMPERED' && !row.is_tampered) {
      return false
    }
    return true
  })
})

const totalPages = computed(() =>
  Math.max(1, Math.ceil(displayFilteredRecords.value.length / Math.max(1, props.pageSize)))
)

const displayPagedRecords = computed<MedicalRecordRow[]>(() => {
  if (activeAdvancedFilterCount.value === 0) {
    return props.pagedRecords
  }
  const start = (props.currentPage - 1) * props.pageSize
  return displayFilteredRecords.value.slice(start, start + props.pageSize)
})

watch([advEncounterType, advDepartment, advExamFilter, advRiskFilter], () => {
  if (props.currentPage !== 1) {
    emit('update:currentPage', 1)
  }
})

// ── 患者信息 O(1) 字典映射（补齐性别/年龄/头像展示） ──
const patientMap = computed<Map<number, PatientOption>>(() => {
  const map = new Map<number, PatientOption>()
  for (const p of props.patientList) {
    if (p && typeof p.id === 'number') {
      map.set(p.id, p)
    }
  }
  return map
})

function lookupPatient(row: MedicalRecordRow): PatientOption | undefined {
  const pid = row.patient_id ?? row.patientId
  return pid ? patientMap.value.get(pid) : undefined
}

function getPatientAvatarUrl(row: MedicalRecordRow): string {
  const p = lookupPatient(row) as (PatientOption & { avatar?: string }) | undefined
  return p?.avatar || ''
}

function getPatientDemoMeta(row: MedicalRecordRow): string {
  const p = lookupPatient(row)
  const rawGender = row.patient_gender || row.gender || p?.gender || ''
  const genderLabel =
    rawGender === 'M' || rawGender === 'male' || rawGender === '男'
      ? '男'
      : rawGender === 'F' || rawGender === 'female' || rawGender === '女'
        ? '女'
        : ''
  const rawAge = row.patient_age ?? row.age ?? p?.age
  const ageLabel = rawAge && rawAge > 0 ? `${rawAge}岁` : ''
  return [genderLabel, ageLabel].filter(Boolean).join(' ')
}

function getPatientAvatarTone(row: MedicalRecordRow): string {
  const meta = getPatientDemoMeta(row)
  if (meta.startsWith('女')) return 'tone-rose'
  if (meta.startsWith('男')) return 'tone-blue'
  const seed = Number(row.patient_id || row.id || 0) % 4
  return ['tone-blue', 'tone-teal', 'tone-indigo', 'tone-amber'][seed] || 'tone-blue'
}

function getEncounterTypeClass(type?: string): string {
  if (type === 'EMERGENCY') return 'is-emergency'
  if (type === 'INPATIENT') return 'is-inpatient'
  return 'is-outpatient'
}

function getStatusPillMeta(row: MedicalRecordRow): { cls: string; label: string } {
  const st = row.status
  if (st === 'WAITING_EXAM') return { cls: 'is-amber', label: '待检查' }
  if (st === 'PROCESSING_EXAM') return { cls: 'is-sky', label: '检查中' }
  if (st === 'EXAM_COMPLETED') return { cls: 'is-blue', label: '待确诊' }
  if (st === 'INITIAL_DIAGNOSIS') return { cls: 'is-blue', label: '待确诊' }
  if (st === 'COMPLETED' || st === '已接诊' || st === '已归档存证') {
    return { cls: 'is-green', label: '已归档' }
  }
  return { cls: 'is-slate', label: formatRecordStatus(st) }
}

// ── 批量勾选与真实 CSV 导出 ──
const selectedRows = ref<MedicalRecordRow[]>([])

function handleSelectionChange(rows: MedicalRecordRow[]) {
  selectedRows.value = rows
}

function escapeCsvCell(val: unknown): string {
  const str = String(val ?? '').replace(/\r?\n/g, ' ')
  if (/[",]/.test(str)) {
    return `"${str.replace(/"/g, '""')}"`
  }
  return str
}

function handleExportRecords() {
  const targetRows = selectedRows.value.length > 0 ? selectedRows.value : displayFilteredRecords.value
  if (targetRows.length === 0) {
    ElMessage.warning('当前没有可导出的就诊记录')
    return
  }
  const headers = ['就诊号', '患者姓名', '患者概况', '就诊类型', '就诊科室', '临床诊断', '医技检查项目', '就诊时间', '状态']
  const lines = [
    headers.join(','),
    ...targetRows.map((row) => {
      const diag = row.diagnosis || row.initial_diagnosis || row.chief_complaint || ''
      const statusText = row.is_tampered ? '存在篡改' : getStatusPillMeta(row).label
      return [
        row.record_no,
        props.formatPatientName(row),
        getPatientDemoMeta(row) || '-',
        formatEncounterType(row.encounter_type),
        row.department_name || '综合门诊',
        diag,
        row.exam_items || (row.need_exam ? '辅助检查' : '无'),
        formatTime(row.created_at),
        statusText,
      ]
        .map(escapeCsvCell)
        .join(',')
    }),
  ]
  const blob = new Blob(['\uFEFF' + lines.join('\n')], { type: 'text/csv;charset=utf-8;' })
  const url = window.URL.createObjectURL(blob)
  const link = document.createElement('a')
  const stamp = new Date().toISOString().slice(0, 10)
  link.href = url
  link.download = `MedTrust_临床就诊记录_${stamp}.csv`
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  setTimeout(() => window.URL.revokeObjectURL(url), 30_000)
  ElMessage.success(`已导出 ${targetRows.length} 条临床就诊记录 (CSV)`)
}

// DOC-13: 仅本人经治且处于待确诊状态的病历允许发起终诊，避免点击同事病历填表后触发后端 403 COMPLETE_ENCOUNTER_IDOR
function canFinalizeEncounter(row: MedicalRecordRow): boolean {
  return (
    (row.status === 'EXAM_COMPLETED' || row.status === 'INITIAL_DIAGNOSIS') &&
    row.doctor_id === auth.user?.id
  )
}

// ── 更多下拉菜单操作 ──
function handleMoreCommand(cmd: string, row: MedicalRecordRow) {
  if (cmd === 'detail') {
    emit('view-detail', row)
  } else if (cmd === 'final') {
    if (canFinalizeEncounter(row)) {
      emit('open-final', row)
    }
  } else if (cmd === 'timeline') {
    openPatientTimelineDrawer(row)
  } else if (cmd === 'pdf') {
    emit('preview-pdf', row)
  } else if (cmd === 'copy') {
    emit('copy-text', row.record_no, '就诊单号')
  }
}

// ── 右侧病例时间线抽屉 ──
const auth = useAuthStore()
const timelineDrawerVisible = ref(false)
const activeDrawerRecord = ref<MedicalRecordRow | null>(null)
const {
  timelineRecords: drawerRecords,
  timelineLoading: drawerLoading,
  loadTimeline: loadDrawerTimeline,
} = usePatientTimeline(15)

function openPatientTimelineDrawer(row: MedicalRecordRow) {
  activeDrawerRecord.value = row
  timelineDrawerVisible.value = true
  void loadDrawerTimeline(row.patient_id)
}

function refreshDrawerTimeline() {
  if (activeDrawerRecord.value?.patient_id) {
    void loadDrawerTimeline(activeDrawerRecord.value.patient_id)
  }
}

function handleTableRowClick(row: MedicalRecordRow, _column: unknown, event: Event) {
  const target = event?.target as HTMLElement | null
  if (target?.closest('button, a, .el-button, .el-tag, .el-checkbox, .el-dropdown, .row-actions-cell')) return
  openPatientTimelineDrawer(row)
}

function handleDrawerViewDetail(rec: MedicalRecordRow) {
  timelineDrawerVisible.value = false
  emit('view-detail', rec)
}
</script>

<style scoped src="../DoctorRecordsView.css"></style>
<style scoped>
/* ==========================================================================
   顶部四列清透波纹 KPI 指标卡
   ========================================================================== */
.kpi-spark-grid {
  margin-bottom: 16px;
}

.kpi-spark-card {
  width: 100%;
  text-align: left;
  font-family: inherit;
  min-height: 90px;
  padding: 16px 20px;
  align-items: center;
}

.kpi-spark-card .stat-label {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.stat-sub-meta {
  font-size: 11.5px;
  color: #7c93b0;
  font-weight: 500;
  margin-left: 2px;
}

.kpi-wave-svg {
  position: absolute;
  right: 0;
  bottom: 0;
  width: 58%;
  height: 62%;
  pointer-events: none;
  z-index: 1;
}

/* ==========================================================================
   主内容卡片头部与操作按钮组
   ========================================================================== */
.clinical-records-card :deep(.el-card__header) {
  padding: 16px 22px 14px !important;
  border-bottom: 1px solid #edf3fa !important;
}

.clinical-records-card :deep(.el-card__body) {
  padding: 14px 22px 16px !important;
}

.doctor-records-table :deep(.el-table__cell .cell) {
  padding: 0 7px !important;
}

.doctor-records-table :deep(td.el-table__cell) {
  padding: 9px 0 !important;
}

.doctor-records-table :deep(th.el-table__cell) {
  height: 42px !important;
}

.doctor-records-table :deep(.el-checkbox__inner) {
  width: 15px;
  height: 15px;
  border-radius: 4px;
  border-color: #c5d5ea;
  background-color: #ffffff;
}

.doctor-records-table :deep(.el-checkbox__input.is-checked .el-checkbox__inner),
.doctor-records-table :deep(.el-checkbox__input.is-indeterminate .el-checkbox__inner) {
  border-color: #1677ff;
  background-color: #1677ff;
}

.header-title-group {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.title-accent-bar {
  width: 4px;
  height: 20px;
  border-radius: 999px;
  background: linear-gradient(180deg, #3b93ff 0%, #1677ff 100%);
  flex-shrink: 0;
}

.header-title {
  margin: 0;
  font-size: 18px;
  font-weight: 750;
  color: #0f2544;
  line-height: 1.25;
}

.header-subtitle {
  font-size: 13px;
  color: #6b7f99;
  font-weight: 450;
  margin-left: 4px;
}

.header-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.btn-emergency-soft {
  background: #fff3f4 !important;
  border: 1px solid #fecdd3 !important;
  color: #e11d48 !important;
  font-weight: 600;
  border-radius: 10px !important;
  height: 36px;
  padding: 0 14px;
}

.btn-emergency-soft:hover {
  background: #ffe4e7 !important;
  border-color: #fda4af !important;
  color: #be123c !important;
}

.btn-create-encounter {
  border-radius: 10px !important;
  height: 36px;
  padding: 0 16px;
  font-weight: 650;
}

.btn-export-soft,
.btn-refresh-icon {
  background: rgba(255, 255, 255, 0.88) !important;
  border: 1px solid rgba(208, 224, 245, 0.85) !important;
  color: #3b516e !important;
  border-radius: 10px !important;
  height: 36px;
}

.btn-export-soft {
  padding: 0 14px;
  font-weight: 550;
}

.btn-refresh-icon {
  width: 36px;
  padding: 0;
}

.btn-export-soft:hover:not(:disabled),
.btn-refresh-icon:hover {
  border-color: #91caff !important;
  color: #1677ff !important;
  background: #f3f8ff !important;
}

.btn-draft-restore {
  border-radius: 10px !important;
  height: 36px;
  font-weight: 600;
}

/* ==========================================================================
   状态胶囊筛选条 + 搜索框 + 高级筛选
   ========================================================================== */
.table-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 16px;
  flex-wrap: wrap;
}

.status-pill-tabs {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.status-pill-btn {
  appearance: none;
  height: 34px;
  padding: 0 15px;
  border-radius: 10px;
  border: 1px solid rgba(214, 228, 246, 0.85);
  background: rgba(244, 249, 255, 0.88);
  color: #445976;
  font-family: inherit;
  font-size: 13px;
  font-weight: 550;
  cursor: pointer;
  transition: background-color 0.18s ease, border-color 0.18s ease, color 0.18s ease, box-shadow 0.18s ease;
}

.status-pill-btn:hover {
  border-color: #bfd9fd;
  background: #ebf4ff;
  color: #1677ff;
}

.status-pill-btn.is-active {
  background: linear-gradient(135deg, #2b86ff 0%, #1677ff 100%);
  border-color: #1677ff;
  color: #ffffff;
  font-weight: 650;
  box-shadow: 0 4px 12px -2px rgba(22, 119, 255, 0.34);
}

.toolbar-right-controls {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.clinical-search-input {
  width: 280px;
}

.clinical-search-input :deep(.el-input__wrapper) {
  background-color: rgba(246, 250, 255, 0.88);
  border-radius: 10px !important;
  box-shadow: 0 0 0 1px rgba(212, 227, 246, 0.85) inset !important;
  height: 36px;
  padding: 0 12px;
}

.clinical-search-input :deep(.el-input__wrapper:hover) {
  box-shadow: 0 0 0 1px #b5cff2 inset !important;
  background-color: rgba(255, 255, 255, 0.9);
}

.clinical-search-input :deep(.el-input__wrapper.is-focus) {
  background-color: rgba(255, 255, 255, 0.96);
  box-shadow: 0 0 0 1.5px #1677ff inset, 0 0 0 3px rgba(22, 119, 255, 0.14) !important;
}

.search-prefix-icon {
  color: #7c93b0;
}

.adv-filter-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 36px;
  padding: 0 13px;
  border-radius: 10px;
  border: 1px solid rgba(208, 224, 245, 0.85);
  background: rgba(255, 255, 255, 0.88);
  color: #3b516e;
  font-family: inherit;
  font-size: 13px;
  font-weight: 550;
  cursor: pointer;
  transition: background-color 0.16s ease, border-color 0.16s ease, color 0.16s ease;
}

.adv-filter-btn:hover,
.adv-filter-btn.has-active-filters {
  border-color: #91caff;
  color: #1677ff;
  background: #f0f7ff;
}

.adv-count-pill {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 18px;
  height: 18px;
  padding: 0 5px;
  border-radius: 999px;
  background: #1677ff;
  color: #ffffff;
  font-size: 11px;
  font-weight: 700;
}

.adv-arrow {
  color: #7c93b0;
}

.adv-filter-panel {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.afp-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding-bottom: 8px;
  border-bottom: 1px solid #edf3fa;
}

.afp-title {
  font-size: 13.5px;
  font-weight: 700;
  color: #0f2544;
}

.afp-field {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.afp-label {
  font-size: 12px;
  font-weight: 600;
  color: #526782;
}

/* ==========================================================================
   表格单元格高精致度样式
   ========================================================================== */
.record-no-text {
  font-size: 12.5px;
  font-weight: 650;
  color: #1c314e;
  white-space: nowrap;
}

.patient-info-cell {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: nowrap;
  min-width: 0;
}

.patient-timeline-link {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  border: 1px solid transparent;
  background: transparent;
  padding: 2px 5px 2px 2px;
  border-radius: 999px;
  color: #0f2544;
  font-family: inherit;
  cursor: pointer;
  transition: background-color 0.16s ease, border-color 0.16s ease, color 0.16s ease;
  flex-shrink: 0;
}

.patient-timeline-link:hover {
  background: #eef6ff;
  border-color: #c5dffe;
  color: #1677ff;
}

.patient-mini-avatar {
  width: 26px;
  height: 26px;
  border-radius: 50%;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 11.5px;
  font-weight: 700;
  overflow: hidden;
  flex-shrink: 0;
  border: 1.5px solid #ffffff;
  box-shadow: 0 2px 6px rgba(15, 37, 68, 0.1);
}

.patient-mini-avatar.tone-blue {
  background: linear-gradient(135deg, #dbeafe 0%, #bfdbfe 100%);
  color: #1d4ed8;
}

.patient-mini-avatar.tone-rose {
  background: linear-gradient(135deg, #ffe4e6 0%, #fecdd3 100%);
  color: #be123c;
}

.patient-mini-avatar.tone-teal {
  background: linear-gradient(135deg, #ccfbf1 0%, #99f6e4 100%);
  color: #0f766e;
}

.patient-mini-avatar.tone-indigo {
  background: linear-gradient(135deg, #e0e7ff 0%, #c7d2fe 100%);
  color: #4338ca;
}

.patient-mini-avatar.tone-amber {
  background: linear-gradient(135deg, #fef3c7 0%, #fde68a 100%);
  color: #b45309;
}

.pma-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.patient-name-text {
  font-size: 13.5px;
  font-weight: 650;
  white-space: nowrap;
}

.patient-demo-meta {
  font-size: 12px;
  color: #6b7f99;
  white-space: nowrap;
}

.infection-mini-pill {
  display: inline-flex;
  align-items: center;
  flex-shrink: 0;
  white-space: nowrap;
  padding: 1px 6px;
  border-radius: 6px;
  background: #e11d48;
  color: #ffffff;
  font-size: 11px;
  font-weight: 700;
  white-space: nowrap;
  cursor: pointer;
  flex-shrink: 0;
}

/* 就诊类型柔和胶囊 */
.encounter-type-pill {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 3px 8px;
  border-radius: 7px;
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
}

.encounter-type-pill.is-outpatient {
  background: #eaf3ff;
  color: #1d6fe2;
}

.encounter-type-pill.is-emergency {
  background: #fff1f2;
  color: #e11d48;
}

.encounter-type-pill.is-inpatient {
  background: #f0edff;
  color: #6d28d9;
}

.dept-cell-text {
  font-size: 13.5px;
  color: #3b516e;
}

.diagnosis-cell {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.diag-primary-text {
  font-size: 13.5px;
  font-weight: 600;
  color: #0f2544;
  line-height: 1.4;
}

.diag-initial-text {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 13px;
  color: #1677ff;
  font-weight: 550;
}

.diag-prefix-tag {
  font-size: 11px;
  padding: 0 5px;
  border-radius: 4px;
  background: #eaf3ff;
  color: #1677ff;
  font-weight: 600;
  flex-shrink: 0;
}

.diag-muted-text {
  font-size: 13px;
  color: #6b7f99;
}

.exam-inline-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.exam-inline-chip {
  display: inline-flex;
  align-items: center;
  padding: 1px 7px;
  border-radius: 5px;
  background: #fff7e6;
  border: 1px solid #fde2b2;
  color: #b45309;
  font-size: 11px;
  font-weight: 600;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.time-cell-text {
  font-size: 12px;
  color: #526782;
  white-space: nowrap;
}

/* 带呼吸圆点的柔和状态胶囊 */
.status-dot-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 9px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 650;
  white-space: nowrap;
}

.sdp-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
}

.status-dot-pill.is-green {
  background: #e7f9f0;
  color: #059669;
}
.status-dot-pill.is-green .sdp-dot {
  background: #10b981;
}

.status-dot-pill.is-blue {
  background: #eaf3ff;
  color: #1677ff;
}
.status-dot-pill.is-blue .sdp-dot {
  background: #1677ff;
}

.status-dot-pill.is-sky {
  background: #e6f7ff;
  color: #0284c7;
}
.status-dot-pill.is-sky .sdp-dot {
  background: #0ea5e9;
}

.status-dot-pill.is-amber {
  background: #fff5e5;
  color: #d97706;
}
.status-dot-pill.is-amber .sdp-dot {
  background: #f59e0b;
}

.status-dot-pill.is-slate {
  background: #f1f5f9;
  color: #475569;
}
.status-dot-pill.is-slate .sdp-dot {
  background: #64748b;
}

.table-pagination-wrapper {
  padding: 14px 128px 2px 4px;
  margin-top: 8px;
}

.row-actions-cell {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.row-action-link {
  appearance: none;
  border: none;
  background: transparent;
  padding: 3px 4px;
  border-radius: 6px;
  font-family: inherit;
  font-size: 13px;
  font-weight: 600;
  color: #1677ff;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.row-action-link:hover {
  background: #eef6ff;
  color: #0b4db8;
}

.row-action-link.is-urgent {
  color: #e11d48;
  background: #fff1f2;
  padding: 3px 9px;
}

.row-action-link.is-urgent:hover {
  background: #ffe4e6;
  color: #be123c;
}

.row-more-trigger {
  appearance: none;
  border: none;
  background: transparent;
  padding: 3px 4px;
  border-radius: 6px;
  font-family: inherit;
  font-size: 13px;
  font-weight: 550;
  color: #1677ff;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.row-more-trigger:hover {
  background: #eef6ff;
  color: #0b4db8;
}

.is-timeline-clickable :deep(.el-table__row) {
  cursor: pointer;
}

/* 右侧病例时间线抽屉 */
.timeline-drawer-head {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.tdh-title-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.tdh-title {
  font-size: 16px;
  font-weight: 700;
  color: var(--mt-text-primary, #0f2544);
}

.tdh-sub {
  font-size: 12px;
  color: var(--mt-text-secondary, #526782);
  line-height: 1.45;
}

.timeline-drawer-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.tdh-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 10px;
  background: var(--mt-bg-muted, #f7faff);
  border: 1px solid var(--mt-border-base, #e2ebf6);
  border-radius: var(--mt-radius-sm, 9px);
}

.tdh-current-no {
  font-size: 12px;
  color: var(--mt-text-secondary, #526782);
}

@media (max-width: 1380px) {
  .header-subtitle {
    display: none;
  }
}

@media (max-width: 1120px) {
  .kpi-spark-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .clinical-search-input {
    width: 220px;
  }
}

@media (max-width: 680px) {
  .kpi-spark-grid {
    grid-template-columns: 1fr;
  }
}
</style>
