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
          placeholder="搜索操作主体、目标编号、原因或日志 UUID..."
          clearable
          style="width: min(280px, 100%);"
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
        <el-table-column prop="log_id" label="日志追踪 UUID" width="180">
          <template #default="{ row }">
            <HashCapsule :value="row.log_id" :prefix-len="8" :suffix-len="6" label="日志 UUID" />
          </template>
        </el-table-column>
        <el-table-column prop="created_at" label="操作时间戳" width="170">
          <template #default="{ row }">
            {{ row.created_at ? row.created_at.substring(0, 19).replace('T', ' ') : '' }}
          </template>
        </el-table-column>
        <el-table-column prop="user_name" label="操作主体" width="120" />
        <el-table-column prop="operation_type" label="操作类型" width="160">
          <template #default="{ row }">
            <el-tag size="small" :type="getOpTagType(row.operation_type)">{{ formatOpType(row.operation_type) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="target_id" label="目标编号" width="165">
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
        <el-table-column prop="result" label="执行结果" width="130">
          <template #default="{ row }">
            <el-tag size="small" :type="getResultTagType(row.result)">
              {{ formatResultText(row.result) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="risk_level" label="风险评分评级" width="120">
          <template #default="{ row }">
            <el-tag size="small" :type="row.risk_level === 'LOW' ? 'success' : (row.risk_level === 'MEDIUM' ? 'warning' : 'danger')">
              {{ formatRiskText(row.risk_level) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="fabric_tx_id" label="Fabric 存证 TxID" min-width="200">
          <template #default="{ row }">
            <HashCapsule :value="row.fabric_tx_id" :prefix-len="8" :suffix-len="6" label="Fabric TxID" />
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
          small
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
import { listAuditLogsApi } from '../../api'

const router = useRouter()
const logs = ref<any[]>([])
const totalCount = ref(0)
const loading = ref(false)
const searchKeyword = ref('')
const filterOp = ref('')
const filterRisk = ref('')
const currentPage = ref(1)
const pageSize = ref(15)
let searchDebounceTimer: ReturnType<typeof setTimeout> | null = null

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

function canJumpVerify(row: any): boolean {
  if (!row || row.target_type !== 'RECORD') return false
  const tid = String(row.target_id || '').trim()
  return Boolean(tid && tid !== 'ALL' && !tid.startsWith('PAT_'))
}

function jumpToVerify(row: any) {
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
  const map: Record<string, string> = {
    SUCCESS: '成功',
    ALLOWED: '已放行',
    COMPLETED: '已完成',
    PENDING: '处理中',
    PENDING_CHAIN_ANCHOR: '待链上补偿',
    PARTIAL: '部分完成',
    DEIDENTIFIED_PRECAUTION: '脱敏防护放行',
    INTERCEPTED: '安全拦截',
    DENIED: '已拦截',
    FAILED: '失败',
    REJECTED: '已驳回',
  }
  return map[res || ''] || res || '-'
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
  const map: Record<string, string> = {
    CREATE_ENCOUNTER: '初诊建档',
    PROCESS_EXAM_ORDER: '医技接单',
    COMPLETE_EXAM_ORDER: '检查回传',
    COMPLETE_ENCOUNTER: '终诊归档',
    UPLOAD: '病历直传上链',
    AUTHORIZE: '患者主动授权',
    APPROVE_CONSENT: '患者批准调阅',
    REVOKE: '撤销授权',
    REVOKE_ALL_AUTH: '批量撤销授权',
    SET_RECORD_VISIBILITY: '单份隐私策略',
    KEY_UNLOCK_SUCCESS: '密钥解锁授权',
    ACCESS: '跨院调阅',
    BREAK_GLASS: '紧急破窗调阅',
    EMERGENCY_REOPENED: '异议自动重开',
    VERIFY: '防篡改核验',
    VERIFY_RECORD: '防篡改核验',
    TAMPER_ATTACK: '模拟篡改演练',
    TAMPER_RESTORE: '篡改数据恢复',
    AUDIT_CLOSE: '监管合规裁决',
    UNRESTRICT_DOCTOR: '解除执业限制',
    FEEDBACK: '患者异议申诉',
    LOGIN: '身份认证登录',
  }
  return map[op || ''] || op || '-'
}

async function loadLogs() {
  loading.value = true
  try {
    const res: any = await listAuditLogsApi({
      operation_type: filterOp.value,
      risk_level: filterRisk.value,
      keyword: searchKeyword.value.trim(),
      page: currentPage.value,
      page_size: pageSize.value,
    })
    if (res.code === 200) {
      if (res.data && Array.isArray(res.data.list)) {
        logs.value = res.data.list
        totalCount.value = Number(res.data.total ?? res.data.list.length)
      } else if (Array.isArray(res.data)) {
        logs.value = res.data
        totalCount.value = res.data.length
      } else {
        logs.value = []
        totalCount.value = 0
      }
    }
  } finally {
    loading.value = false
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
