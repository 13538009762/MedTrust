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
          <el-radio-button value="ALL">全部记录 ({{ logs.length }})</el-radio-button>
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
              {{ row.operation_type || '-' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="结果状态" width="130" align="center">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.result === 'SUCCESS' ? 'success' : (row.result === 'INTERCEPTED' ? 'danger' : 'warning')"
            >
              {{ formatResult(row.result) }}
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
              {{ row.risk_level || 'LOW' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="目标对象 / 说明" min-width="220">
          <template #default="{ row }">
            <div class="text-xs font-mono text-slate-700">{{ row.target_type || '-' }} / {{ row.target_id || '-' }}</div>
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

const logs = ref<any[]>([])
const loading = ref(false)
const loadError = ref('')
const resultFilter = ref<'ALL' | 'SUCCESS' | 'INTERCEPTED'>('ALL')
const keyword = ref('')

const successCount = computed(() => logs.value.filter(l => l.result === 'SUCCESS').length)
const interceptedCount = computed(() => logs.value.filter(l => l.result === 'INTERCEPTED').length)

const filteredLogs = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return logs.value.filter((l) => {
    if (resultFilter.value === 'SUCCESS' && l.result !== 'SUCCESS') return false
    if (resultFilter.value === 'INTERCEPTED' && l.result !== 'INTERCEPTED') return false
    if (!kw) return true
    const haystack = [
      l.operation_type,
      l.target_type,
      l.target_id,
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
    const res: any = await listAuditLogsApi()
    if (res?.code === 200) {
      logs.value = Array.isArray(res.data) ? res.data : (res.data?.list || [])
    } else {
      loadError.value = res?.message || '获取访问审计记录失败'
    }
  } catch (err: any) {
    loadError.value = err?.message || '网络连接异常，暂时无法加载访问审计轨迹'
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

function formatResult(result?: string): string {
  if (result === 'SUCCESS') return '已放行'
  if (result === 'INTERCEPTED') return '已拦截'
  if (result === 'PENDING_CHAIN_ANCHOR') return '存证补偿中'
  return result || '-'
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
