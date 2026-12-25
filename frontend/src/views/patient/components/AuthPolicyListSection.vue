<template>
  <el-card shadow="hover" class="box-card">
    <template #header>
      <div class="card-header-flex">
        <strong>我已生效与历史授权策略存证 (Fabric 联盟链分布式账本)</strong>
        <div class="flex items-center gap-2">
          <el-button
            v-if="hasFailedRevokes"
            size="small"
            type="warning"
            plain
            :loading="retryingAllRevokes"
            @click="handleRetryAllFailedRevokes"
          >
            一键重试失败撤销
          </el-button>
          <el-button
            v-if="hasActiveRevokableAuths"
            size="small"
            type="danger"
            plain
            :loading="revokingAllAuths"
            @click="handleRevokeAllAuths"
          >
            一键撤销全部授权
          </el-button>
        </div>
      </div>
    </template>

    <el-table v-loading="loading" :data="authorizations" stripe style="width: 100%">
      <el-table-column label="授权流水号 / 有效期" width="156">
        <template #default="{ row }">
          <div class="mono text-xs font-semibold">{{ row.auth_no }}</div>
          <div class="mono text-xs text-slate-500">至 {{ row.end_time ? row.end_time.substring(0, 10) : '-' }}</div>
        </template>
      </el-table-column>

      <el-table-column label="被授权方 / 类型" width="168" show-overflow-tooltip>
        <template #default="{ row }">
          <div class="text-sm font-medium text-slate-800">{{ row.target_name }}</div>
          <div class="mt-0.5">
            <el-tag v-if="row.auth_target_type === 'ALL_DOCTORS'" size="small" type="success" effect="dark">全体执业医生</el-tag>
            <el-tag v-else-if="row.auth_target_type === 'DOCTOR'" size="small" type="primary">执业医生</el-tag>
            <el-tag v-else-if="row.auth_target_type === 'HOSPITAL'" size="small" type="warning">医院机构</el-tag>
            <el-tag v-else-if="row.auth_target_type === 'PRIVATE'" size="small" type="info">隐私锁定</el-tag>
            <el-tag v-else size="small" type="info">{{ row.auth_target_type || '未知策略' }}</el-tag>
          </div>
        </template>
      </el-table-column>

      <el-table-column prop="scope_type" label="授权范围与指定病历" min-width="190">
        <template #default="{ row }">
          <div v-if="row.scope_type === 'ALL'">
            <el-tag size="small" type="success" effect="dark">全部健康档案</el-tag>
          </div>
          <div v-else class="single-auth-scope-cell">
            <el-tag size="small" type="primary" effect="light">指定单份病历</el-tag>
            <div v-if="row.record_no" class="mt-1" style="font-size: 11px; line-height: 1.3;">
              <code class="mono bold text-emerald-800">{{ row.record_no }}</code>
              <div style="color: #64748b;">{{ row.record_hospital_name ? row.record_hospital_name + ' · ' : '' }}{{ row.record_diagnosis || '' }}</div>
            </div>
          </div>
        </template>
      </el-table-column>

      <el-table-column prop="status" label="状态" width="102">
        <template #default="{ row }">
          <el-tooltip v-if="row.revoke_error && isRevokeAnomaly(row.status)" :content="row.revoke_error" placement="top">
            <el-tag size="small" :type="authStatusTagType(row)">{{ authStatusLabel(row) }}</el-tag>
          </el-tooltip>
          <el-tag v-else size="small" :type="authStatusTagType(row)">{{ authStatusLabel(row) }}</el-tag>
        </template>
      </el-table-column>

      <el-table-column prop="fabric_tx_id" label="Fabric 存证 TxID" min-width="168">
        <template #default="{ row }">
          <div style="white-space: nowrap;">
            <HashCapsule :value="row.fabric_tx_id" :prefix-len="8" :suffix-len="6" label="Fabric TxID" />
          </div>
        </template>
      </el-table-column>

      <el-table-column label="操作" width="100" fixed="right">
        <template #default="{ row }">
          <el-button
            v-if="isRevokeAnomaly(row.status)"
            link
            type="warning"
            :loading="retryingRevokeId === row.id"
            @click="handleRetryRevoke(row.id)"
          >
            重试撤销
          </el-button>
          <el-popconfirm
            v-else-if="isAuthEffectivelyActive(row) && row.auth_target_type !== 'PRIVATE'"
            title="确定立即撤销此授权？撤销后该医生将无法继续调阅，撤销行为记录至区块链。"
            @confirm="revokeAuth(row.id)"
          >
            <template #reference>
              <el-button link type="danger">撤销授权</el-button>
            </template>
          </el-popconfirm>
          <span v-else-if="row.auth_target_type === 'PRIVATE'" class="text-muted">隐私锁受保护</span>
          <span v-else class="text-muted">{{ isAuthExpired(row) ? '已到期' : '已撤销' }}</span>
        </template>
      </el-table-column>
    </el-table>
  </el-card>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import HashCapsule from '@/components/common/HashCapsule.vue'
import {
  revokeAuthorizationApi,
  revokeAllAuthorizationsApi,
  retryRevokeApi,
  retryAllFailedRevokesApi,
} from '@/api'
import { getApiErrorMessage } from '@/utils/apiError'
import type { Authorization } from '@/types'

const props = defineProps<{
  authorizations: Authorization[]
  loading: boolean
}>()

const emit = defineEmits<{
  (e: 'refresh-auths'): void
}>()

const retryingRevokeId = ref<number | null>(null)
const retryingAllRevokes = ref(false)
const revokingAllAuths = ref(false)

function isRevokeAnomaly(status?: string): boolean {
  return status === 'REVOKE_PENDING' || status === 'REVOKE_FAILED' || status === 'NEEDS_RECONCILIATION'
}

function isAuthExpired(row: Authorization): boolean {
  if (row.status === 'EXPIRED') return true
  if (row.status === 'ACTIVE' && row.end_time) {
    const t = new Date(row.end_time).getTime()
    return Number.isFinite(t) && t <= Date.now()
  }
  return false
}

function isAuthEffectivelyActive(row: Authorization): boolean {
  return row.status === 'ACTIVE' && !isAuthExpired(row)
}

function authStatusTagType(row: Authorization): 'success' | 'info' | 'warning' | 'danger' {
  if (row.status === 'REVOKE_FAILED' || row.status === 'NEEDS_RECONCILIATION') return 'danger'
  if (row.status === 'REVOKE_PENDING' || row.status === 'REVOKING') return 'warning'
  if (isAuthExpired(row)) return 'info'
  if (row.status === 'ACTIVE') return 'success'
  return 'danger'
}

function authStatusLabel(row: Authorization): string {
  switch (row.status) {
    case 'REVOKE_PENDING':
    case 'REVOKING':
      return '撤销同步中'
    case 'REVOKE_FAILED':
      return '撤销失败'
    case 'NEEDS_RECONCILIATION':
      return '待人工对账'
    case 'EXPIRED':
      return '已过期'
    case 'ACTIVE':
      return isAuthExpired(row) ? '已过期' : '生效中'
    default:
      return '已撤销'
  }
}

const hasFailedRevokes = computed(() => props.authorizations.some((a) => isRevokeAnomaly(a.status)))
const hasActiveRevokableAuths = computed(() =>
  props.authorizations.some((a) => isAuthEffectivelyActive(a) && a.auth_target_type !== 'PRIVATE'),
)

async function revokeAuth(id: number): Promise<void> {
  try {
    const res = await revokeAuthorizationApi(id)
    if (res.code === 200) {
      ElMessage.success('授权已成功撤销')
      emit('refresh-auths')
    }
  } catch (err: unknown) {
    ElMessage.error(getApiErrorMessage(err, '撤销失败'))
  }
}

async function handleRetryRevoke(id: number): Promise<void> {
  retryingRevokeId.value = id
  try {
    const res = await retryRevokeApi(id)
    if (res?.code === 200) {
      ElMessage.success(res.message || '已重新执行撤销并完成链上同步')
      emit('refresh-auths')
    } else {
      ElMessage.error(res?.message || '重试撤销失败')
    }
  } catch (err: unknown) {
    ElMessage.error(getApiErrorMessage(err, '重试撤销失败'))
  } finally {
    retryingRevokeId.value = null
  }
}

async function handleRetryAllFailedRevokes(): Promise<void> {
  retryingAllRevokes.value = true
  try {
    const res = await retryAllFailedRevokesApi()
    if (res?.code === 200) {
      ElMessage.success(res.message || '已批量重试全部失败撤销任务')
      emit('refresh-auths')
    } else {
      ElMessage.error(res?.message || '批量重试撤销失败')
    }
  } catch (err: unknown) {
    ElMessage.error(getApiErrorMessage(err, '批量重试撤销失败'))
  } finally {
    retryingAllRevokes.value = false
  }
}

async function handleRevokeAllAuths(): Promise<void> {
  try {
    await ElMessageBox.confirm(
      '确定要一键撤销当前全部生效中的对外授权（不含单份 PRIVATE 隐私锁）吗？撤销记录将固化上链。',
      '一键撤销全部授权确认',
      { confirmButtonText: '确认全部撤销', cancelButtonText: '取消', type: 'warning' },
    )
  } catch {
    return
  }
  revokingAllAuths.value = true
  try {
    const res = await revokeAllAuthorizationsApi()
    if (res?.code === 200) {
      ElMessage.success(res.message || '已全部撤销生效中的对外授权')
      emit('refresh-auths')
    } else {
      ElMessage.error(res?.message || '一键撤销失败')
    }
  } catch (err: unknown) {
    ElMessage.error(getApiErrorMessage(err, '一键撤销失败'))
  } finally {
    revokingAllAuths.value = false
  }
}
</script>

<style scoped src="../AuthManagerView.css"></style>
