<template>
  <div class="tier-middle-medical-records">
    <el-card class="records-card" shadow="never">
      <template #header>
        <div class="records-header-row">
          <div class="rh-left">
            <span class="rh-title">患者跨机构就诊与医技档案全网清单</span>
            <el-tag type="info" size="small" effect="plain" class="ml-2">共检索到 {{ patientRecords.length }} 份病历</el-tag>
            <el-tag type="success" size="small" effect="light" class="ml-1">已获授权 {{ authorizedCount }} 份</el-tag>
            <el-tag v-if="unauthorizedCount > 0" type="warning" size="small" effect="plain" class="ml-1">未授权受控 {{ unauthorizedCount }} 份</el-tag>
          </div>

          <div class="rh-filters">
            <el-radio-group v-model="recordsViewMode" size="small" class="view-mode-switch" aria-label="病历展示视图切换">
              <el-radio-button value="TIMELINE">
                <span class="vm-btn-inner"><el-icon><Clock /></el-icon>病例时间线视图</span>
              </el-radio-button>
              <el-radio-button value="TABLE">
                <span class="vm-btn-inner"><el-icon><Tickets /></el-icon>表格视图</span>
              </el-radio-button>
            </el-radio-group>

            <el-radio-group v-model="recordFilter" size="small">
              <el-radio-button value="ALL">全部 ({{ patientRecords.length }})</el-radio-button>
              <el-radio-button value="AUTHORIZED">已授权免审 ({{ authorizedCount }})</el-radio-button>
              <el-radio-button value="UNAUTHORIZED">未授权受控 ({{ unauthorizedCount }})</el-radio-button>
              <el-radio-button value="LOCAL">本院档案 ({{ localCount }})</el-radio-button>
            </el-radio-group>

            <el-input
              v-model="recordSearchText"
              placeholder="过滤诊断、医院、就诊编号..."
              size="small"
              clearable
              style="width: 210px;"
              :prefix-icon="Search"
            />
          </div>
        </div>
      </template>

      <transition name="mt-panel-rise" mode="out-in">
        <div v-if="recordsViewMode === 'TIMELINE'" key="timeline" class="emergency-timeline-wrap">
          <PatientClinicalTimeline
            :records="filteredPatientRecords"
            :loading="loadingRecords"
            :compact="false"
            max-height="600px"
            :allow-adopt="false"
            :allow-request-access="true"
            :hospital-map="hospitals"
            :department-map="departments"
            :current-hospital-id="currentHospitalId"
            empty-description="当前筛选条件下暂无该患者的病例时间线记录"
            @view-detail="(r) => emit('view-detail', r as MedicalRecord)"
            @request-consent="(r) => emit('request-consent', r as MedicalRecord)"
          />
          <div class="table-card-footer mt-3">
            <span class="tcf-stats text-muted">
              当前时间线展示 {{ filteredPatientRecords.length }} 份病历 (全网 {{ patientRecords.length }} 份)
            </span>
            <div class="tcf-right">
              <el-button size="small" text type="primary" @click="recordsViewMode = 'TABLE'">
                切换表格视图（支持批量勾选授权）
              </el-button>
              <el-button size="small" text :icon="Refresh" :loading="loadingRecords" @click="emit('refresh')">
                刷新列表
              </el-button>
            </div>
          </div>
        </div>

        <div v-else key="table" class="emergency-table-wrap">
          <div v-if="selectedRecordRows.length > 0" class="selection-notice-bar">
            <div class="sn-left">
              <el-icon color="#2563eb"><Select /></el-icon>
              <span>当前已勾选 <strong>{{ selectedRecordRows.length }}</strong> 份档案</span>
              <span v-if="selectedUnauthorizedCount > 0" class="unauth-highlight">
                （其中包含 <strong>{{ selectedUnauthorizedCount }}</strong> 份跨院未授权受控病历）
              </span>
            </div>
            <div class="sn-actions">
              <el-button v-if="selectedUnauthorizedCount > 0" type="success" size="small" @click="emit('open-batch-consent')">
                分批批量申请授权 ({{ selectedUnauthorizedCount }} 份)
              </el-button>
              <el-button size="small" link @click="clearSelection">取消勾选</el-button>
            </div>
          </div>

          <el-table
            ref="recordsTableRef"
            v-loading="loadingRecords"
            :data="pagedPatientRecords"
            stripe
            style="width: 100%"
            max-height="540"
            class="patient-records-table"
            row-key="id"
            @selection-change="onSelectionChange"
          >
            <el-table-column type="selection" width="50" align="center" :selectable="() => true" :reserve-selection="true" />

            <el-table-column prop="record_no" label="就诊编号" width="185">
              <template #default="{ row }">
                <span class="mono-code" style="white-space: nowrap;">{{ row.record_no }}</span>
              </template>
            </el-table-column>

            <el-table-column label="就诊医疗机构 / 科室" min-width="190">
              <template #default="{ row }">
                <div class="hosp-dept-cell">
                  <div class="hosp-name font-bold">
                    {{ row.hospital_name || getHospitalName(row.hospital_id) }}
                    <el-tag v-if="row.hospital_id === currentHospitalId" size="small" type="success" effect="plain" class="ml-1">
                      本院
                    </el-tag>
                  </div>
                  <div class="dept-name text-muted">
                    科室：{{ row.department_name || getDepartmentName(row.department_id) }}
                    <span v-if="row.doctor_name" class="ml-1">· 接诊医生: {{ row.doctor_name }}</span>
                  </div>
                </div>
              </template>
            </el-table-column>

            <el-table-column prop="encounter_type" label="就诊类型" width="110" align="center">
              <template #default="{ row }">
                <el-tag
                  size="small"
                  :type="row.encounter_type === 'EMERGENCY' || row.encounter_type === '急诊' ? 'danger' : (row.encounter_type === 'INPATIENT' || row.encounter_type === '复诊' ? 'warning' : 'primary')"
                  effect="plain"
                  disable-transitions
                >
                  {{ formatEncounterType(row.encounter_type) }}
                </el-tag>
              </template>
            </el-table-column>

            <el-table-column label="临床诊断 / 主诉所见" min-width="240">
              <template #default="{ row }">
                <div v-if="row.has_access" class="diag-cell-authorized">
                  <div class="diag-text font-bold text-primary">{{ row.diagnosis || '未明确确诊 (初诊观察中)' }}</div>
                  <div v-if="row.symptoms" class="symptoms-text text-muted line-clamp-1">主诉: {{ row.symptoms }}</div>
                  <div v-if="row.exam_items" class="exam-items-tag">
                    <el-tag size="small" type="info" effect="light">检验/检查: {{ row.exam_items }}</el-tag>
                  </div>
                </div>
                <div v-else class="diag-cell-locked">
                  <el-icon color="#d97706" class="mr-1"><Lock /></el-icon>
                  <span class="locked-text">跨院隐私密文脱敏保护 ({{ row.exam_items || '专科档案' }})</span>
                  <div class="locked-hint">需患者知情同意授权或破窗解密后查看明细</div>
                </div>
              </template>
            </el-table-column>

            <el-table-column label="调阅授权状态" width="165" align="center">
              <template #default="{ row }">
                <div class="access-status-badge-wrap">
                  <template v-if="row.has_access">
                    <el-tag v-if="row.access_type === 'BREAK_GLASS'" type="danger" effect="dark" size="small" class="status-tag">
                      <span class="pulse-indicator-white"></span> 24h破窗放行中
                    </el-tag>
                    <el-tag v-else-if="row.access_type === 'ALL_DOCTORS'" type="success" effect="dark" size="small" class="status-tag">
                      全体医生免审开放
                    </el-tag>
                    <el-tag v-else-if="row.hospital_id === currentHospitalId" type="success" effect="plain" size="small" class="status-tag">
                      本院档案 (合规直接查看)
                    </el-tag>
                    <el-tag v-else type="success" effect="dark" size="small" class="status-tag">
                      患者已授权解密
                    </el-tag>
                  </template>
                  <template v-else>
                    <el-tag type="warning" effect="plain" size="small" class="status-tag">
                      <el-icon><Lock /></el-icon> 未授权受控
                    </el-tag>
                  </template>
                </div>
              </template>
            </el-table-column>

            <el-table-column prop="created_at" label="就诊日期" width="165" align="center">
              <template #default="{ row }">
                <span class="time-text" style="white-space: nowrap;">{{ formatDate(row.created_at) }}</span>
              </template>
            </el-table-column>

            <el-table-column label="操作" width="160" align="center" :fixed="isWideScreen ? 'right' : false">
              <template #default="{ row }">
                <el-button v-if="row.has_access" type="primary" size="small" @click="emit('view-detail', row)">
                  查看完整病历
                </el-button>
                <el-button v-else type="warning" plain size="small" @click="emit('request-consent', row)">
                  申请单份调阅
                </el-button>
              </template>
            </el-table-column>
          </el-table>

          <div class="table-card-footer">
            <span class="tcf-stats text-muted">
              共检索到 {{ filteredPatientRecords.length }} 份病历 (全网 {{ patientRecords.length }} 份)
              <span v-if="selectedRecordRows.length > 0" class="text-primary font-bold ml-2">
                · 已勾选 {{ selectedRecordRows.length }} 份
              </span>
            </span>
            <div class="tcf-pagination">
              <el-pagination
                v-model:current-page="recordCurrentPage"
                v-model:page-size="recordPageSize"
                :page-sizes="[10, 20, 50]"
                :total="filteredPatientRecords.length"
                layout="total, sizes, prev, pager, next, jumper"
                background
                size="small"
              />
            </div>
            <div class="tcf-right">
              <el-button v-if="selectedRecordRows.length > 0" size="small" text type="primary" @click="clearSelection">
                清除勾选
              </el-button>
              <el-button size="small" text :icon="Refresh" :loading="loadingRecords" @click="emit('refresh')">
                刷新列表
              </el-button>
            </div>
          </div>
        </div>
      </transition>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import type { TableInstance } from 'element-plus'
import { Search, Lock, Refresh, Select, Tickets, Clock } from '@element-plus/icons-vue'
import PatientClinicalTimeline from '@/components/clinical/PatientClinicalTimeline.vue'
import { formatEncounterType } from '@/utils/recordFormatters'
import type { MedicalRecord } from '@/types'

const props = defineProps<{
  patientRecords: MedicalRecord[]
  loadingRecords: boolean
  hospitals: Record<number, string>
  departments: Record<number, string>
  currentHospitalId?: number
  isWideScreen: boolean
  authorizedCount: number
  unauthorizedCount: number
  localCount: number
  selectedRecordRows: MedicalRecord[]
  selectedUnauthorizedCount: number
}>()

const emit = defineEmits<{
  (e: 'update:selectedRecordRows', rows: MedicalRecord[]): void
  (e: 'view-detail', record: MedicalRecord): void
  (e: 'request-consent', record: MedicalRecord): void
  (e: 'open-batch-consent'): void
  (e: 'refresh'): void
}>()

const recordsViewMode = ref<'TABLE' | 'TIMELINE'>('TABLE')
const recordFilter = ref('ALL')
const recordSearchText = ref('')
const recordCurrentPage = ref(1)
const recordPageSize = ref(10)
const recordsTableRef = ref<TableInstance>()

function getHospitalName(id: number): string {
  return props.hospitals[id] || `医疗机构 #${id}`
}

function getDepartmentName(id: number): string {
  return props.departments[id] || `临床科室 #${id}`
}

function formatDate(dtStr?: string): string {
  if (!dtStr) return '-'
  try {
    const d = new Date(dtStr)
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
  } catch {
    return dtStr
  }
}

const filteredPatientRecords = computed(() =>
  props.patientRecords.filter((r) => {
    if (recordFilter.value === 'AUTHORIZED' && !r.has_access) return false
    if (recordFilter.value === 'UNAUTHORIZED' && r.has_access) return false
    if (recordFilter.value === 'LOCAL' && r.hospital_id !== props.currentHospitalId) return false
    const q = recordSearchText.value.trim().toLowerCase()
    if (!q) return true
    const no = (r.record_no || '').toLowerCase()
    const diag = (r.diagnosis || '').toLowerCase()
    const hosp = (r.hospital_name || getHospitalName(r.hospital_id) || '').toLowerCase()
    const dept = (r.department_name || getDepartmentName(r.department_id) || '').toLowerCase()
    const sym = (r.symptoms || '').toLowerCase()
    return no.includes(q) || diag.includes(q) || hosp.includes(q) || dept.includes(q) || sym.includes(q)
  }),
)

const pagedPatientRecords = computed(() => {
  const start = (recordCurrentPage.value - 1) * recordPageSize.value
  return filteredPatientRecords.value.slice(start, start + recordPageSize.value)
})

watch([recordFilter, recordSearchText], () => {
  recordCurrentPage.value = 1
})

function onSelectionChange(selection: MedicalRecord[]) {
  emit('update:selectedRecordRows', selection)
}

function clearSelection() {
  recordsTableRef.value?.clearSelection()
  emit('update:selectedRecordRows', [])
}

function resetPagination() {
  recordCurrentPage.value = 1
}

defineExpose({ clearSelection, resetPagination })
</script>

<style scoped src="../PatientEmergencySearchView.css"></style>
