<template>
  <div class="page-container">
    <div class="page-header flex justify-between items-center flex-wrap gap-2">
      <div>
        <h2 class="page-title">谁访问过我的数据（访问审计轨迹）</h2>
        <p class="page-sub">基于区块链可信审计日志，透明追溯每一次对您健康档案的调阅、授权变更、破窗访问与拦截告警</p>
      </div>
      <div class="flex items-center gap-2">
        <el-button plain :loading="loading" @click="loadLogs">刷新轨迹</el-button>
      </div>
    </div>

    <el-card shadow="hover" class="box-card">
      <div class="mb-3 flex items-center gap-2 flex-wrap">
        <el-radio-group v-model="resultFilter" size="small">
          <el-radio-button value="ALL">全部记录 ({{ visibleBaseLogs.length }})</el-radio-button>
          <el-radio-button value="SUCCESS">正常放行 ({{ successCount }})</el-radio-button>
          <el-radio-button value="INTERCEPTED">拦截告警 ({{ interceptedCount }})</el-radio-button>
        </el-radio-group>
        <el-input
          v-model="keyword"
          size="small"
          clearable
          placeholder="搜索操作类型、单号、原因..."
          style="width: 240px;"
        />
        <el-checkbox v-model="hideSelfListQuery" size="small">
          隐藏本人常规列表查询<span v-if="hiddenSelfListCount > 0" class="text-slate-400">（已折叠 {{ hiddenSelfListCount }} 条）</span>
        </el-checkbox>
      </div>

      <el-alert
        v-if="loadError"
        type="error"
        :title="loadError"
        show-icon
        :closable="false"
        class="mb-3"
      />

      <el-table
        :data="filteredLogs"
        v-loading="loading"
        stripe
        style="width: 100%;"
        empty-text="暂无与您相关的访问审计记录"
      >
        <el-table-column prop="created_at" label="访问时间" width="165">
          <template #default="{ row }">
            <span class="mono text-xs">{{ formatTime(row.created_at) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作人 / 机构" min-width="180">
          <template #default="{ row }">
            <div class="text-sm text-slate-800">{{ row.operator_name || row.user_name || `用户 #${row.user_id || '-'}` }}</div>
            <div class="text-xs text-slate-500">{{ row.hospital_name || (row.hospital_id ? `医院 #${row.hospital_id}` : '平台/本人') }}</div>
          </template>
        </el-table-column>
        <el-table-column prop="operation_type" label="操作类型" width="180">
          <template #default="{ row }">
            <el-tag size="small" effect="light" :type="isBreakGlassOp(row.operation_type) ? 'danger' : 'info'">
              {{ formatPatientAuditOperation(row.operation_type) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="结果状态" width="130" align="center">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="isAuditAllowedResult(row.result) ? 'success' : (isAuditInterceptedResult(row.result) ? 'danger' : 'warning')"
            >
              {{ formatPatientAuditResult(row.result) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="风险等级" width="100" align="center">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.risk_level === 'HIGH' || row.risk_level === 'CRITICAL' ? 'danger' : (row.risk_level === 'MEDIUM' ? 'warning' : 'success')"
              effect="plain"
            >
              {{ formatAuditRiskLevel(row.risk_level) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="目标对象 / 说明" min-width="220">
          <template #default="{ row }">
            <div class="text-xs text-slate-700">{{ formatPatientAuditTarget(row.target_type, row.target_id) }}</div>
            <div v-if="row.reason" class="text-xs text-slate-500 mt-0.5">{{ row.reason }}</div>
          </template>
        </el-table-column>
      </el-table>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { listAuditLogsApi } from '../../api'
import { useAuthStore } from '../../stores/auth'
import {
  isAuditAllowedResult,
  isAuditInterceptedResult,
  formatPatientAuditResult,
  formatPatientAuditOperation,
  formatAuditRiskLevel,
  formatPatientAuditTarget,
  isSelfRoutineListQuery,
} from '@/utils/clinicalSafetyHelpers'

interface PatientAuditLogRow {
  id?: number
  created_at?: string
  operator_name?: string
  user_name?: string
  user_id?: number
  hospital_name?: string
  hospital_id?: number
  operation_type?: string
  result?: string
  risk_level?: string
  target_type?: string
  target_id?: string | number
  reason?: string
}

interface AuditLogApiEnvelope {
  code?: number
  message?: string
  data?: PatientAuditLogRow[] | { list?: PatientAuditLogRow[] }
}

const auth = useAuthStore()
const logs = ref<PatientAuditLogRow[]>([])
const loading = ref(false)
const loadError = ref('')
const resultFilter = ref<'ALL' | 'SUCCESS' | 'INTERCEPTED'>('ALL')
const keyword = ref('')
const hideSelfListQuery = ref(true)

const hiddenSelfListCount = computed(() =>
  logs.value.filter((l) => isSelfRoutineListQuery(l, auth.user?.id, auth.user?.real_name)).length,
)

const visibleBaseLogs = computed(() => {
  if (!hideSelfListQuery.value) return logs.value
  return logs.value.filter((l) => !isSelfRoutineListQuery(l, auth.user?.id, auth.user?.real_name))
})

const successCount = computed(() =>
  visibleBaseLogs.value.filter((l) => isAuditAllowedResult(l.result)).length,
)
const interceptedCount = computed(() =>
  visibleBaseLogs.value.filter((l) => isAuditInterceptedResult(l.result)).length,
)

const filteredLogs = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return visibleBaseLogs.value.filter((l) => {
    if (resultFilter.value === 'SUCCESS' && !isAuditAllowedResult(l.result)) return false
    if (resultFilter.value === 'INTERCEPTED' && !isAuditInterceptedResult(l.result)) return false
    if (!kw) return true
    const haystack = [
      l.operation_type,
      formatPatientAuditOperation(l.operation_type),
      l.target_type,
      l.target_id !== undefined ? String(l.target_id) : '',
      formatPatientAuditTarget(l.target_type, l.target_id),
      l.risk_level,
      formatAuditRiskLevel(l.risk_level),
      l.reason,
      l.operator_name,
      l.user_name,
      l.hospital_name,
    ].filter(Boolean).join(' ').toLowerCase()
    return haystack.includes(kw)
  })
})

async function loadLogs() {
  loading.value = true
  loadError.value = ''
  try {
    const res = (await listAuditLogsApi()) as AuditLogApiEnvelope
    if (res?.code === 200) {
      logs.value = Array.isArray(res.data) ? res.data : (res.data?.list || [])
    } else {
      loadError.value = res?.message || '获取访问审计记录失败'
    }
  } catch (err: unknown) {
    loadError.value = err instanceof Error ? err.message : '网络连接异常，暂时无法加载访问审计轨迹'
  } finally {
    loading.value = false
  }
}

function formatTime(raw?: string): string {
  if (!raw) return '-'
  return String(raw).replace('T', ' ').slice(0, 19)
}

function isBreakGlassOp(op?: string): boolean {
  const s = String(op || '').toUpperCase()
  return s.includes('BREAK_GLASS') || s.includes('EMERGENCY')
}

onMounted(() => {
  loadLogs()
})
</script>

<style scoped>
.page-container {
  padding: 20px;
}
.page-header {
  margin-bottom: 16px;
}
.page-title {
  margin: 0;
  font-size: 20px;
  font-weight: 700;
  color: var(--el-text-color-primary);
}
.page-sub {
  margin: 4px 0 0;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
.mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}
</style>
