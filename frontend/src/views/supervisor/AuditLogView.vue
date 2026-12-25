<template>
  <div class="page-container">
    <div class="page-header">
      <div>
        <h2 class="page-title">全局不可篡改审计日志溯源</h2>
        <p class="page-sub">系统内所有上传、授权、调阅、Break-Glass、核验全生命周期均自动记账并锚定至 Fabric 联盟链</p>
      </div>
    </div>

    <el-card shadow="hover" class="box-card">
      <div class="filter-row flex-wrap">
        <el-input
          v-model="searchKeyword"
          placeholder="搜索主体、目标编号、原因或 UUID..."
          clearable
          style="width: min(310px, 100%);"
          @clear="handleSearchNow"
          @keyup.enter="handleSearchNow"
        />
        <el-select v-model="filterOp" placeholder="操作类型过滤" clearable style="width: 230px;" @change="handleFilterChange">
          <el-option label="全部类型" value="" />
          <el-option label="初诊建档 (CREATE_ENCOUNTER)" value="CREATE_ENCOUNTER" />
          <el-option label="医技接单 (PROCESS_EXAM_ORDER)" value="PROCESS_EXAM_ORDER" />
          <el-option label="检查回传 (COMPLETE_EXAM_ORDER)" value="COMPLETE_EXAM_ORDER" />
          <el-option label="终诊归档 (COMPLETE_ENCOUNTER)" value="COMPLETE_ENCOUNTER" />
          <el-option label="病历直传 (UPLOAD)" value="UPLOAD" />
          <el-option label="跨院调阅 (ACCESS)" value="ACCESS" />
          <el-option label="患者主动授权 (AUTHORIZE)" value="AUTHORIZE" />
          <el-option label="患者批准调阅 (APPROVE_CONSENT)" value="APPROVE_CONSENT" />
          <el-option label="撤销授权 (REVOKE)" value="REVOKE" />
          <el-option label="紧急破窗访问 (BREAK_GLASS)" value="BREAK_GLASS" />
          <el-option label="异议自动重开 (EMERGENCY_REOPENED)" value="EMERGENCY_REOPENED" />
          <el-option label="监管合规裁决 (AUDIT_CLOSE)" value="AUDIT_CLOSE" />
          <el-option label="解除医生受限 (UNRESTRICT_DOCTOR)" value="UNRESTRICT_DOCTOR" />
          <el-option label="防篡改核验 (VERIFY)" value="VERIFY" />
          <el-option label="模拟篡改演练 (TAMPER_ATTACK)" value="TAMPER_ATTACK" />
          <el-option label="篡改数据恢复 (TAMPER_RESTORE)" value="TAMPER_RESTORE" />
          <el-option label="安全登录认证 (LOGIN)" value="LOGIN" />
          <el-option label="安全退出登录 (LOGOUT)" value="LOGOUT" />
          <el-option label="查询病历列表 (LIST_RECORDS)" value="LIST_RECORDS" />
          <el-option label="密钥解锁授权 (KEY_UNLOCK_SUCCESS)" value="KEY_UNLOCK_SUCCESS" />
          <el-option label="跨院调阅预检 (ACCESS_PRECHECK)" value="ACCESS_PRECHECK" />
          <el-option label="权限网关评估 (ACCESS_EVALUATE)" value="ACCESS_EVALUATE" />
        </el-select>
        <el-select v-model="filterRisk" placeholder="风险等级" clearable style="width: 150px;" @change="handleFilterChange">
          <el-option label="全部风险" value="" />
          <el-option label="低风险 (LOW)" value="LOW" />
          <el-option label="中风险 (MEDIUM)" value="MEDIUM" />
          <el-option label="高风险 (HIGH)" value="HIGH" />
        </el-select>
        <el-button type="primary" plain :loading="loading" @click="loadLogs">刷新流水</el-button>
      </div>

      <el-table :data="logs" v-loading="loading" stripe style="width: 100%" empty-text="当前筛选条件下暂无审计日志">
        <el-table-column label="日志 UUID / 时间" width="188">
          <template #default="{ row }">
            <div style="white-space: nowrap;">
              <HashCapsule :value="row.log_id" :prefix-len="8" :suffix-len="6" label="日志 UUID" />
            </div>
            <div class="mono text-xs text-slate-500 mt-0.5" style="white-space: nowrap;">
              {{ row.created_at ? row.created_at.substring(0, 19).replace('T', ' ') : '' }}
            </div>
          </template>
        </el-table-column>
        <el-table-column prop="user_name" label="操作主体" width="96" show-overflow-tooltip />
        <el-table-column prop="operation_type" label="操作类型" width="132">
          <template #default="{ row }">
            <el-tag size="small" :type="getOpTagType(row.operation_type)">{{ formatOpType(row.operation_type) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="target_id" label="目标编号" width="140" show-overflow-tooltip>
          <template #default="{ row }">
            <el-button
              v-if="canJumpVerify(row)"
              link
              type="primary"
              size="small"
              class="mono"
              @click="jumpToVerify(row)"
            >
              {{ row.target_id }}
            </el-button>
            <span v-else class="mono">{{ row.target_id || '-' }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="result" label="执行结果" width="92">
          <template #default="{ row }">
            <el-tag size="small" :type="getResultTagType(row.result)">
              {{ formatResultText(row.result) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="risk_level" label="风险评级" width="84">
          <template #default="{ row }">
            <el-tag size="small" :type="row.risk_level === 'LOW' ? 'success' : (row.risk_level === 'MEDIUM' ? 'warning' : 'danger')">
              {{ formatRiskText(row.risk_level) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="fabric_tx_id" label="Fabric 存证 TxID" min-width="168">
          <template #default="{ row }">
            <div style="white-space: nowrap;">
              <HashCapsule :value="row.fabric_tx_id" :prefix-len="8" :suffix-len="6" label="Fabric TxID" />
            </div>
          </template>
        </el-table-column>
      </el-table>

      <div v-if="totalCount > 0" class="mt-4 flex justify-between items-center flex-wrap gap-2">
        <span class="text-xs text-slate-500">共 {{ totalCount }} 条链上审计流水</span>
        <el-pagination
          v-model:current-page="currentPage"
          v-model:page-size="pageSize"
          :page-sizes="[15, 30, 50, 100]"
          layout="total, sizes, prev, pager, next"
          :total="totalCount"
          background
          size="small"
          @current-change="loadLogs"
          @size-change="handleFilterChange"
        />
      </div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { ref, watch, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import HashCapsule from '@/components/common/HashCapsule.vue'
import { formatSupervisorAuditOp, formatSupervisorAuditResult } from '@/utils/tableDisplayHelpers'
import { listAuditLogsApi } from '../../api'
import type { AuditLog } from '@/types'

const router = useRouter()
const logs = ref<AuditLog[]>([])
const totalCount = ref(0)
const loading = ref(false)
const searchKeyword = ref('')
const filterOp = ref('')
const filterRisk = ref('')
const currentPage = ref(1)
const pageSize = ref(15)
let searchDebounceTimer: ReturnType<typeof setTimeout> | null = null
let loadSeq = 0

watch(searchKeyword, () => {
  if (searchDebounceTimer) clearTimeout(searchDebounceTimer)
  searchDebounceTimer = setTimeout(() => {
    currentPage.value = 1
    loadLogs()
  }, 300)
})

onUnmounted(() => {
  if (searchDebounceTimer) {
    clearTimeout(searchDebounceTimer)
    searchDebounceTimer = null
  }
})

onMounted(() => {
  loadLogs()
})

function handleFilterChange() {
  currentPage.value = 1
  loadLogs()
}

function handleSearchNow() {
  if (searchDebounceTimer) {
    clearTimeout(searchDebounceTimer)
    searchDebounceTimer = null
  }
  currentPage.value = 1
  loadLogs()
}

function canJumpVerify(row: AuditLog): boolean {
  if (!row || row.target_type !== 'RECORD') return false
  const tid = String(row.target_id || '').trim()
  return Boolean(tid && tid !== 'ALL' && !tid.startsWith('PAT_'))
}

function jumpToVerify(row: AuditLog) {
  const tid = String(row.target_id || '').trim()
  if (/^\d+$/.test(tid)) {
    router.push({ path: '/supervisor/verify', query: { record_id: tid } })
  } else {
    router.push({ path: '/supervisor/verify', query: { record_no: tid } })
  }
}

function getResultTagType(res?: string): 'success' | 'warning' | 'danger' | 'info' {
  if (res === 'SUCCESS' || res === 'ALLOWED' || res === 'COMPLETED') return 'success'
  if (res === 'PENDING' || res === 'PENDING_CHAIN_ANCHOR' || res === 'PARTIAL' || res === 'DEIDENTIFIED_PRECAUTION') return 'warning'
  if (res === 'INTERCEPTED' || res === 'DENIED' || res === 'FAILED' || res === 'REJECTED') return 'danger'
  return 'info'
}

function formatResultText(res?: string): string {
  return formatSupervisorAuditResult(res)
}

function formatRiskText(level?: string): string {
  const map: Record<string, string> = {
    LOW: '低风险',
    MEDIUM: '中风险',
    HIGH: '高风险',
  }
  return map[level || ''] || level || '-'
}

function getOpTagType(op?: string): 'success' | 'warning' | 'danger' | 'info' | 'primary' {
  if (!op) return 'info'
  if (op.includes('BREAK') || op.includes('EMERGENCY') || op.includes('TAMPER_ATTACK')) return 'danger'
  if (op.includes('AUTHORIZE') || op.includes('APPROVE') || op.includes('UPLOAD') || op.includes('COMPLETE_ENCOUNTER')) return 'success'
  if (op.includes('VERIFY') || op.includes('TAMPER_RESTORE') || op.includes('REVOKE')) return 'warning'
  if (op.includes('LOGIN')) return 'info'
  return 'primary'
}

function formatOpType(op?: string): string {
  return formatSupervisorAuditOp(op)
}

async function loadLogs() {
  const seq = ++loadSeq
  loading.value = true
  try {
    const res = await listAuditLogsApi({
      operation_type: filterOp.value,
      risk_level: filterRisk.value,
      keyword: searchKeyword.value.trim(),
      page: currentPage.value,
      page_size: pageSize.value,
    })
    if (seq !== loadSeq) return
    if (res.code === 200) {
      const data = res.data as AuditLog[] | { list?: AuditLog[]; total?: number } | null
      if (data && !Array.isArray(data) && Array.isArray(data.list)) {
        logs.value = data.list
        totalCount.value = Number(data.total ?? data.list.length)
      } else if (Array.isArray(data)) {
        logs.value = data
        totalCount.value = data.length
      } else {
        logs.value = []
        totalCount.value = 0
      }
    }
  } finally {
    if (seq === loadSeq) {
      loading.value = false
    }
  }
}
</script>

<style scoped>
.page-container {
  max-width: 1300px;
  margin: 0 auto;
}
.page-header {
  margin-bottom: 20px;
}
.page-title {
  font-size: 20px;
  font-weight: 750;
  color: #0f172a;
}
.page-sub {
  font-size: 13px;
  color: #64748b;
}
.box-card {
  border-radius: var(--mt-radius-md, 10px);
}
.filter-row {
  display: flex;
  gap: 12px;
  margin-bottom: 16px;
}
.tx-hash {
  font-family: var(--mt-font-mono, monospace);
  color: var(--mt-primary-hover, #0369a1);
}
</style>
