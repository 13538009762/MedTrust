<template>
  <!-- 跨院记录结果列表与多维筛选工作台 (WP-16: 从 CrossQueryView 抽取) -->
  <el-card shadow="hover" class="box-card table-wrapper-card">
    <template #header>
      <div class="table-card-header">
        <div class="tch-left">
          <strong>跨机构就诊与医技病历列表</strong>
          <el-tag size="small" type="info" disable-transitions class="ml-2">
            当前展示 {{ filteredResults.length }} / {{ results.length }} 项
          </el-tag>
          <span v-if="loading" class="table-sync-pill" aria-live="polite">
            <span class="table-sync-dot"></span>
            同步中...
          </span>
        </div>

        <!-- 右侧：自定义列按钮与清空筛选 -->
        <div class="tch-right">
          <el-button
            v-if="activeFilterCount > 0"
            size="small"
            type="danger"
            plain
            @click="$emit('reset-filters')"
          >
            清除筛选 ({{ activeFilterCount }})
          </el-button>

          <!-- 自定义列浮层面板 (Popover) -->
          <el-popover
            placement="bottom-end"
            :width="270"
            trigger="click"
            :persistent="false"
            popper-class="column-setting-popover"
          >
            <template #reference>
              <el-button size="small" :icon="Setting" plain>
                自定义列 ({{ visibleColumnsCount }}/{{ tableColumns.length }})
              </el-button>
            </template>

            <div class="col-popover-content">
              <div class="col-popover-head">
                <strong>自定义表格显示列</strong>
                <span class="text-xs text-slate-500">（已实时本地保存）</span>
              </div>
              <div class="col-checkbox-list">
                <div
                  v-for="col in tableColumns"
                  :key="col.key"
                  class="col-checkbox-item"
                >
                  <el-checkbox
                    :model-value="col.visible"
                    @update:model-value="(val: unknown) => emit('toggle-column', col.key, Boolean(val))"
                  >
                    <span>{{ col.label }}</span>
                  </el-checkbox>
                </div>
              </div>
              <div class="col-popover-footer">
                <el-button size="small" link type="primary" @click="$emit('select-all-columns')">全选</el-button>
                <el-button size="small" link type="info" @click="$emit('reset-columns')">恢复默认</el-button>
              </div>
            </div>
          </el-popover>
        </div>
      </div>
    </template>

    <!-- 智能筛选与快捷归类工作台 -->
    <div class="filter-workbench mb-3">
      <div class="workbench-row classify-row flex items-center justify-between flex-wrap gap-2">
        <div class="flex items-center flex-wrap gap-2">
          <span class="wb-label">快捷归类：</span>
          <el-radio-group v-model="classifyModel" size="small" class="classify-tabs">
            <el-radio-button value="ALL">
              <span>全部档案 ({{ results.length }})</span>
            </el-radio-button>
            <el-radio-button value="ATTENTION">
              <span>重点关注 (异常/告警)</span>
            </el-radio-button>
            <el-radio-button value="ACCESSIBLE">
              <span>立即可查 (已放行)</span>
            </el-radio-button>
            <el-radio-button value="NEED_AUTH">
              <span>待安全网关核准</span>
            </el-radio-button>
            <el-radio-button value="EXAM_ONLY">
              <span>仅医技检查/切片</span>
            </el-radio-button>
          </el-radio-group>
        </div>

        <el-popover placement="bottom-end" :width="320" trigger="click">
          <template #reference>
            <el-button size="small" :type="secondaryFilterCount > 0 ? 'primary' : 'default'" plain :icon="Filter">
              高级筛选<span v-if="secondaryFilterCount > 0" class="ml-1">({{ secondaryFilterCount }})</span>
              <el-icon class="ml-1" :size="11"><ArrowDown /></el-icon>
            </el-button>
          </template>
          <div class="flex flex-col gap-3 p-1">
            <div class="flex items-center justify-between">
              <span class="text-xs text-slate-600">调阅权限</span>
              <el-select :model-value="filterAuthStatus" size="small" :persistent="false" style="width: 170px;" @update:model-value="$emit('update:filterAuthStatus', $event)">
                <el-option label="全部状态" value="ALL" />
                <el-option label="本人责任病历" value="SELF" />
                <el-option label="本院同僚放行" value="HOSPITAL" />
                <el-option label="跨院已授权" value="AUTHORIZED" />
                <el-option label="待网关核准" value="PENDING" />
                <el-option label="24h破窗放行" value="BREAK_GLASS" />
              </el-select>
            </div>
            <div class="flex items-center justify-between">
              <span class="text-xs text-slate-600">临床指标</span>
              <el-select :model-value="filterClinicalStatus" size="small" :persistent="false" style="width: 170px;" @update:model-value="$emit('update:filterClinicalStatus', $event)">
                <el-option label="全部指标" value="ALL" />
                <el-option label="仅看阳性/异常" value="ABNORMAL" />
                <el-option label="仅看大致正常" value="NORMAL" />
              </el-select>
            </div>
            <div class="flex items-center justify-between">
              <span class="text-xs text-slate-600">防篡改状态</span>
              <el-select :model-value="filterTamperStatus" size="small" :persistent="false" style="width: 170px;" @update:model-value="$emit('update:filterTamperStatus', $event)">
                <el-option label="全部校验" value="ALL" />
                <el-option label="账本一致" value="SAFE" />
                <el-option label="存在篡改" value="TAMPERED" />
              </el-select>
            </div>
            <div class="flex items-center justify-between">
              <span class="text-xs text-slate-600">就诊时间</span>
              <el-select :model-value="filterTimeRange" size="small" :persistent="false" style="width: 170px;" @update:model-value="$emit('update:filterTimeRange', $event)">
                <el-option label="全部时间" value="ALL" />
                <el-option label="近 3 天" value="3D" />
                <el-option label="近 1 周" value="7D" />
                <el-option label="近 1 个月" value="30D" />
                <el-option label="近 3 个月" value="90D" />
              </el-select>
            </div>
          </div>
        </el-popover>
      </div>

      <!-- 活动标签展示（仅在有生效筛选时占用垂直空间） -->
      <div v-if="activeFilterCount > 0" class="workbench-row filters-row">
        <div class="active-filter-pills">
          <el-tag
            v-if="quickClassifyMode !== 'ALL'"
            size="small"
            closable
            type="danger"
            @close="classifyModel = 'ALL'"
          >
            归类: {{ quickClassifyMode === 'ATTENTION' ? '需重点关注' : (quickClassifyMode === 'ACCESSIBLE' ? '立即可查阅' : (quickClassifyMode === 'NEED_AUTH' ? '待核准' : '仅医技单')) }}
          </el-tag>
          <el-tag
            v-if="filterAuthStatus !== 'ALL'"
            size="small"
            closable
            type="warning"
            @close="$emit('update:filterAuthStatus', 'ALL')"
          >
            权限: {{ filterAuthStatus }}
          </el-tag>
          <el-tag
            v-if="filterClinicalStatus !== 'ALL'"
            size="small"
            closable
            type="primary"
            @close="$emit('update:filterClinicalStatus', 'ALL')"
          >
            指标: {{ filterClinicalStatus === 'ABNORMAL' ? '仅阳性/异常' : '仅正常' }}
          </el-tag>
          <el-tag
            v-if="filterTamperStatus !== 'ALL'"
            size="small"
            closable
            type="danger"
            @close="$emit('update:filterTamperStatus', 'ALL')"
          >
            校验: {{ filterTamperStatus === 'TAMPERED' ? '存在篡改' : '账本一致' }}
          </el-tag>
          <el-tag
            v-if="filterTimeRange !== 'ALL'"
            size="small"
            closable
            type="info"
            @close="$emit('update:filterTimeRange', 'ALL')"
          >
            时间: {{ filterTimeRange }}
          </el-tag>
        </div>
      </div>
    </div>

    <!-- 数据表格绑定 paginatedResults，采用顶部细线同步指示替代全表白幕 v-loading 遮罩，彻底消除切页闪白 -->
    <div class="cross-query-table-shell">
      <div v-if="loading" class="table-sync-bar" aria-hidden="true"></div>
      <el-table
        :data="paginatedResults"
        row-key="id"
        stripe
        style="width: 100%"
        :max-height="tableMaxHeight"
        class="cross-query-table"
      >
      <template #empty>
        <span class="text-xs text-slate-500">
          {{ initialLoading || loading ? '正在载入跨院病历...' : '暂无符合条件的病历记录' }}
        </span>
      </template>
      <el-table-column v-if="isColumnVisible('record_no')" prop="record_no" label="病历单号" width="145" show-overflow-tooltip />
      <el-table-column v-if="isColumnVisible('patient')" label="就诊患者" min-width="136">
        <template #default="{ row }">
          <div class="patient-cell">
            <span class="patient-name font-bold">{{ formatPatientName(row) }}</span>
            <div class="patient-sub">
              <span v-if="row.patient_phone">{{ row.patient_phone }}</span>
              <span v-if="row.patient_id_card" class="id-card-tag">{{ maskIDCard(row.patient_id_card) }}</span>
            </div>
          </div>
        </template>
      </el-table-column>

      <el-table-column v-if="isColumnVisible('hospital')" label="机构 / 开具医生" min-width="155">
        <template #default="{ row }">
          <div class="hosp-cell">
            <span class="hosp-name">{{ row.hospital_name }}</span>
            <div class="flex items-center gap-1 flex-wrap mt-0.5">
              <el-tag
                v-if="row.doctor_id === userId"
                size="small"
                type="success"
                effect="light"
                disable-transitions
                class="tag-pill"
              >
                本人开具
              </el-tag>
              <el-tag
                v-else-if="row.hospital_id === userHospitalId"
                size="small"
                type="primary"
                effect="light"
                disable-transitions
                class="tag-pill"
              >
                本院同僚
              </el-tag>
              <el-tag
                v-else
                size="small"
                type="warning"
                effect="plain"
                disable-transitions
                class="tag-pill"
              >
                跨院机构
              </el-tag>
              <span v-if="!isColumnVisible('doctor') && row.doctor_name" class="text-xs text-slate-600" :class="{ 'self-doc-text': row.doctor_id === userId }">
                {{ row.doctor_name }}<span v-if="row.doctor_id === userId" class="self-tag">(您)</span>
              </span>
            </div>
          </div>
        </template>
      </el-table-column>

      <el-table-column v-if="isColumnVisible('doctor')" label="开具医生" width="115">
        <template #default="{ row }">
          <span :class="{ 'self-doc-text': row.doctor_id === userId }">
            {{ row.doctor_name }}
            <span v-if="row.doctor_id === userId" class="self-tag">(您)</span>
          </span>
        </template>
      </el-table-column>

      <el-table-column v-if="isColumnVisible('data_type')" prop="data_type" label="类别" width="84">
        <template #default="{ row }">
          <el-tag v-if="row.data_type === 'IMAGE'" size="small" type="warning" effect="light" disable-transitions>影像切片</el-tag>
          <el-tag v-else-if="row.data_type === 'REPORT'" size="small" type="success" effect="light" disable-transitions>检验单</el-tag>
          <el-tag v-else-if="row.need_exam || (row.has_access && Boolean(row.exam_items?.trim() || row.exam_result?.trim()))" size="small" type="primary" effect="light" disable-transitions>含检查</el-tag>
          <el-tag v-else size="small" type="info" effect="light" disable-transitions>门诊病历</el-tag>
        </template>
      </el-table-column>
      <el-table-column v-if="isColumnVisible('course')" label="发病与病程" width="130">
        <template #default="{ row }">
          <div v-if="row.onset_time || row.duration" style="font-size: 12px; line-height: 1.4;">
            <div>{{ row.onset_time ? row.onset_time.substring(0, 16) : '接诊记录' }}</div>
            <div style="color: #64748b;">{{ row.duration || '-' }}</div>
          </div>
          <span v-else style="color: #94a3b8; font-size: 12px;">常规就诊</span>
        </template>
      </el-table-column>
      <el-table-column v-if="isColumnVisible('diagnosis')" label="检查项目与临床诊断" min-width="190">
        <template #default="{ row }">
          <div v-if="row.has_access && row.exam_items && !row.exam_items.includes('未取得患者授权')" class="text-xs text-indigo-700 font-bold mb-1">
            检查: <span v-html="highlightText(row.exam_items, searchKeyword)"></span>
          </div>
          <div v-if="row.has_access" class="table-diag-box">
            <div v-if="getParsedExam(row).summaryTags.length" class="table-tags-row mb-1">
              <el-tag
                v-for="t in getParsedExam(row).summaryTags.slice(0, 2)"
                :key="t.text"
                size="small"
                :type="t.type"
                effect="light"
                disable-transitions
                class="mr-1"
              >
                {{ t.text }}
              </el-tag>
            </div>
            <div class="text-xs text-slate-800 table-summary-text" v-html="highlightText(getExamTableSummary(row), searchKeyword)"></div>
          </div>
          <div v-else class="text-xs text-amber-700 font-medium">
            敏感诊疗数据已受掩码保护 (点击【跨院调阅】核准)
          </div>
        </template>
      </el-table-column>
      <el-table-column v-if="isColumnVisible('tamper')" label="防篡改状态" width="94" align="center">
        <template #default="{ row }">
          <el-tag v-if="row.is_tampered" type="danger" effect="dark" disable-transitions class="tamper-tag-glow" size="small">
            存在篡改
          </el-tag>
          <el-tag v-else type="success" effect="light" disable-transitions size="small">
            校验一致
          </el-tag>
        </template>
      </el-table-column>

      <el-table-column v-if="isColumnVisible('auth_status')" label="调阅授权状态" width="118" align="center">
        <template #default="{ row }">
          <el-tag v-if="!row.has_access" type="info" effect="plain" size="small" disable-transitions>
            待核准
          </el-tag>
          <el-tag v-else-if="row.access_type === 'OWNER' || row.doctor_id === userId" type="success" effect="plain" size="small" disable-transitions>
            本人责任病历
          </el-tag>
          <el-tag v-else-if="row.access_type === 'BREAK_GLASS'" type="danger" effect="dark" size="small" disable-transitions>
            24h破窗放行
          </el-tag>
          <el-tag v-else-if="row.access_type === 'HOSPITAL' || row.hospital_id === userHospitalId" type="primary" effect="plain" size="small" disable-transitions>
            本院放行
          </el-tag>
          <el-tag v-else-if="row.access_type === 'ALL_DOCTORS'" type="success" effect="light" size="small" disable-transitions>
            全体可见
          </el-tag>
          <el-tag v-else type="success" effect="light" size="small" disable-transitions>
            跨院已授权
          </el-tag>
        </template>
      </el-table-column>

      <el-table-column v-if="isColumnVisible('date')" prop="created_at" label="就诊日期" width="102">
        <template #default="{ row }">
          {{ row.created_at ? row.created_at.substring(0, 10) : '' }}
        </template>
      </el-table-column>
      <el-table-column v-if="isColumnVisible('action')" label="调阅操作" width="196" :fixed="isWideScreen ? 'right' : false">
        <template #default="{ row }">
          <div v-if="!row.has_access" class="action-btn-group" style="display: flex; gap: 6px; white-space: nowrap;">
            <el-button
              type="warning"
              size="small"
              title="经安全网关发起跨院知情同意申请或现场密钥解锁"
              @click="$emit('access', row)"
            >
              跨院调阅
            </el-button>
            <el-button
              type="danger"
              size="small"
              plain
              title="患者危重抢救时快速触发 Break-Glass 破窗"
              @click="$emit('break-glass', row)"
            >
              紧急破窗
            </el-button>
          </div>
          <el-button
            v-else-if="row.access_type === 'OWNER' || row.doctor_id === userId"
            type="success"
            size="small"
            @click="$emit('access', row)"
          >
            直接查看 (免申请)
          </el-button>
          <el-button
            v-else-if="row.access_type === 'BREAK_GLASS'"
            type="danger"
            size="small"
            @click="$emit('access', row)"
          >
            直接查看 (破窗)
          </el-button>
          <el-button
            v-else-if="row.access_type === 'HOSPITAL' || row.hospital_id === userHospitalId"
            type="primary"
            size="small"
            @click="$emit('access', row)"
          >
            院内调阅
          </el-button>
          <el-button
            v-else-if="row.access_type === 'ALL_DOCTORS'"
            type="success"
            size="small"
            @click="$emit('access', row)"
          >
            直接查看 (公开)
          </el-button>
          <el-button
            v-else
            type="success"
            size="small"
            @click="$emit('access', row)"
          >
            直接查看 (已授权)
          </el-button>
        </template>
      </el-table-column>
      </el-table>
    </div>

    <!-- 表格底部：分页与快捷跳转栏 -->
    <div class="table-pagination-wrapper">
      <div class="tp-info text-xs text-slate-500">
        共 <strong class="text-slate-800">{{ filteredResults.length }}</strong> 条跨机构病历记录
        <span v-if="filteredResults.length !== results.length"> (已过滤筛选)</span>
      </div>
      <el-pagination
        v-model:current-page="pageModel"
        v-model:page-size="sizeModel"
        :page-sizes="[10, 15, 20, 50, 100]"
        :total="filteredResults.length"
        layout="sizes, prev, pager, next, jumper"
        background
        size="small"
        @size-change="$emit('size-change', $event)"
        @current-change="$emit('current-change', $event)"
      />
    </div>
  </el-card>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Setting, Filter, ArrowDown } from '@element-plus/icons-vue'
import { highlightText } from '@/utils/medicalReportParser'
import type { ParsedMedicalReport } from '@/utils/medicalReportParser'
import type { MedicalRecordRow, TableColumnItem } from '@/types/clinical'

type ClassifyMode = 'ALL' | 'ATTENTION' | 'ACCESSIBLE' | 'NEED_AUTH' | 'EXAM_ONLY'

const props = defineProps<{
  results: MedicalRecordRow[]
  filteredResults: MedicalRecordRow[]
  paginatedResults: MedicalRecordRow[]
  loading: boolean
  initialLoading?: boolean
  tableMaxHeight: string
  isWideScreen: boolean
  userId: number | undefined
  userHospitalId: number | undefined
  searchKeyword: string
  quickClassifyMode: ClassifyMode
  filterAuthStatus: string
  filterClinicalStatus: string
  filterTamperStatus: string
  filterTimeRange: string
  activeFilterCount: number
  tableColumns: TableColumnItem[]
  visibleColumnsCount: number
  currentPage: number
  pageSize: number
  formatPatientName: (rec?: MedicalRecordRow) => string
  maskIDCard: (idCard?: string) => string
  getParsedExam: (exam: MedicalRecordRow) => ParsedMedicalReport
  getExamTableSummary: (row: MedicalRecordRow) => string
  isColumnVisible: (key: string) => boolean
}>()

const emit = defineEmits<{
  (e: 'update:quickClassifyMode', val: ClassifyMode): void
  (e: 'update:filterAuthStatus', val: string): void
  (e: 'update:filterClinicalStatus', val: string): void
  (e: 'update:filterTamperStatus', val: string): void
  (e: 'update:filterTimeRange', val: string): void
  (e: 'update:currentPage', val: number): void
  (e: 'update:pageSize', val: number): void
  (e: 'access', row: MedicalRecordRow): void
  (e: 'break-glass', row: MedicalRecordRow): void
  (e: 'reset-filters'): void
  (e: 'save-columns'): void
  (e: 'select-all-columns'): void
  (e: 'reset-columns'): void
  (e: 'toggle-column', key: string, visible: boolean): void
  (e: 'size-change', val: number): void
  (e: 'current-change', val: number): void
}>()

const secondaryFilterCount = computed(() => {
  let count = 0
  if (props.filterAuthStatus !== 'ALL') count++
  if (props.filterClinicalStatus !== 'ALL') count++
  if (props.filterTamperStatus !== 'ALL') count++
  if (props.filterTimeRange !== 'ALL') count++
  return count
})

const classifyModel = computed({
  get: () => props.quickClassifyMode,
  set: (val: ClassifyMode) => emit('update:quickClassifyMode', val),
})
const pageModel = computed({
  get: () => props.currentPage,
  set: (val: number) => emit('update:currentPage', val),
})
const sizeModel = computed({
  get: () => props.pageSize,
  set: (val: number) => emit('update:pageSize', val),
})
</script>

