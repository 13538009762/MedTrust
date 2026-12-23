<template>
  <div class="account-approval-page">
    <!-- 顶部汇总看板 -->
    <div class="stats-grid mb-4">
      <div
        class="stat-card amber is-clickable"
        :class="{ 'is-active-stat': statusFilter === 'PENDING' && typeFilter === 'ALL' }"
        @click="applyQuickFilter('PENDING', 'ALL')"
      >
        <div class="stat-icon"><el-icon><Stamp /></el-icon></div>
        <div class="stat-info">
          <div class="stat-value">{{ pendingCount }}</div>
          <div class="stat-label">待审批工单</div>
        </div>
      </div>
      <div
        class="stat-card blue is-clickable"
        :class="{ 'is-active-stat': typeFilter === 'IDENTITY_UPDATE' }"
        @click="applyQuickFilter('ALL', typeFilter === 'IDENTITY_UPDATE' ? 'ALL' : 'IDENTITY_UPDATE')"
      >
        <div class="stat-icon"><el-icon><Postcard /></el-icon></div>
        <div class="stat-info">
          <div class="stat-value">{{ identityPendingCount }}</div>
          <div class="stat-label">待审实名变更</div>
        </div>
      </div>
      <div
        class="stat-card red is-clickable"
        :class="{ 'is-active-stat': typeFilter === 'RESIGNATION_DEACTIVATE' }"
        @click="applyQuickFilter('ALL', typeFilter === 'RESIGNATION_DEACTIVATE' ? 'ALL' : 'RESIGNATION_DEACTIVATE')"
      >
        <div class="stat-icon"><el-icon><SwitchButton /></el-icon></div>
        <div class="stat-info">
          <div class="stat-value">{{ resignationPendingCount }}</div>
          <div class="stat-label">待审离职注销</div>
        </div>
      </div>
      <div
        class="stat-card green is-clickable"
        :class="{ 'is-active-stat': statusFilter === 'APPROVED' }"
        @click="applyQuickFilter(statusFilter === 'APPROVED' ? 'ALL' : 'APPROVED', 'ALL')"
      >
        <div class="stat-icon"><el-icon><CircleCheck /></el-icon></div>
        <div class="stat-info">
          <div class="stat-value">{{ approvedCount }}</div>
          <div class="stat-label">已核准归档</div>
        </div>
      </div>
    </div>

    <!-- 标题栏 -->
    <div class="hero-header">
      <div class="header-left">
        <div class="header-icon-ring">
          <el-icon><DocumentChecked /></el-icon>
        </div>
        <div>
          <h1 class="page-title">实名变更与离职注销审批台</h1>
          <p class="page-sub">集中核验临床医生、医技人员与监管专员的实名信息变更申请及离职注销交接审批，所有裁决同步落盘审计</p>
        </div>
      </div>
      <div class="header-right">
        <el-button :icon="Refresh" size="large" @click="loadRequests">刷新工单</el-button>
      </div>
    </div>

    <el-card shadow="never" class="approval-card">
      <!-- 筛选工具条 -->
      <div class="toolbar-wrapper">
        <div class="filter-left">
          <el-radio-group v-model="statusFilter" size="default" @change="loadRequests">
            <el-radio-button value="PENDING">待审批 ({{ pendingCount }})</el-radio-button>
            <el-radio-button value="APPROVED">已通过</el-radio-button>
            <el-radio-button value="REJECTED">已驳回</el-radio-button>
            <el-radio-button value="CANCELLED">已撤回</el-radio-button>
            <el-radio-button value="ALL">全部工单</el-radio-button>
          </el-radio-group>

          <el-select v-model="typeFilter" style="width: 165px;" @change="loadRequests">
            <el-option label="全部工单类型" value="ALL" />
            <el-option label="实名信息变更" value="IDENTITY_UPDATE" />
            <el-option label="离职注销账号" value="RESIGNATION_DEACTIVATE" />
          </el-select>
        </div>

        <el-input
          v-model="keyword"
          placeholder="搜索工单号、申请人或原因..."
          style="width: 260px;"
          clearable
          :prefix-icon="Search"
          @keyup.enter="loadRequests"
          @clear="loadRequests"
        />
      </div>

      <!-- 工单主表格 -->
      <el-table :data="requests" v-loading="loading" stripe style="width: 100%" empty-text="当前筛选条件下暂无审批工单">
        <el-table-column prop="request_no" label="审批工单号" width="152">
          <template #default="{ row }">
            <div class="mono font-semibold text-slate-800">{{ row.request_no }}</div>
            <div class="text-xs text-slate-400 mt-0.5">{{ formatTime(row.created_at) }}</div>
          </template>
        </el-table-column>

        <el-table-column label="申请人信息" width="174">
          <template #default="{ row }">
            <div class="applicant-cell">
              <div class="applicant-top">
                <span class="font-bold text-slate-900">{{ row.current_real_name || row.old_real_name }}</span>
                <el-tag size="small" :type="getRoleTag(row.user_role)" effect="plain">
                  {{ formatRole(row.user_role) }}
                </el-tag>
              </div>
              <div class="text-xs text-slate-500 mono mt-0.5">
                @{{ row.username || row.user_id }} · {{ row.user_no || '-' }}
              </div>
              <div v-if="row.hospital_name" class="text-xs text-blue-600 mt-0.5">
                {{ row.hospital_name }}{{ row.department_name ? ` · ${row.department_name}` : '' }}
              </div>
            </div>
          </template>
        </el-table-column>

        <el-table-column label="申请类型" width="108" align="center">
          <template #default="{ row }">
            <el-tag
              v-if="row.request_type === 'IDENTITY_UPDATE'"
              type="primary"
              effect="light"
              size="small"
            >
              实名信息变更
            </el-tag>
            <el-tag
              v-else
              type="danger"
              effect="light"
              size="small"
            >
              离职注销账号
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="变更对比 / 离职交接摘要" min-width="230">
          <template #default="{ row }">
            <template v-if="row.request_type === 'IDENTITY_UPDATE'">
              <div v-if="row.old_real_name !== row.new_real_name" class="diff-row">
                <span class="diff-label">姓名：</span>
                <span class="diff-old">{{ row.old_real_name || '（空）' }}</span>
                <span class="diff-arrow">→</span>
                <span class="diff-new">{{ row.new_real_name }}</span>
              </div>
              <div v-if="row.old_id_card !== row.new_id_card" class="diff-row">
                <span class="diff-label">身份证：</span>
                <span class="diff-old mono">{{ maskIdCard(row.old_id_card) || '（未登记）' }}</span>
                <span class="diff-arrow">→</span>
                <span class="diff-new mono">{{ maskIdCard(row.new_id_card) }}</span>
              </div>
              <div v-if="row.proof_note" class="text-xs text-slate-500 mt-1">
                证明编号/说明：{{ row.proof_note }}
              </div>
            </template>

            <template v-else>
              <div v-if="row.offboarding_summary" class="summary-chips">
                <el-tag
                  size="small"
                  :type="row.offboarding_summary.pending_encounters > 0 ? 'danger' : 'info'"
                  effect="plain"
                >
                  未完结接诊 {{ row.offboarding_summary.pending_encounters }}
                </el-tag>
                <el-tag
                  size="small"
                  :type="row.user_role === 'technician' && row.offboarding_summary.pending_exam_orders > 0 ? 'danger' : 'info'"
                  effect="plain"
                >
                  待办检查 {{ row.offboarding_summary.pending_exam_orders }}
                </el-tag>
                <el-tag size="small" type="warning" effect="plain">
                  在途授权 {{ row.offboarding_summary.active_authorizations }}
                </el-tag>
                <el-tag size="small" type="success" effect="plain">
                  历史留存病历 {{ row.offboarding_summary.historical_records }}
                </el-tag>
              </div>
              <div v-if="row.handover_note" class="text-xs text-slate-600 mt-1">
                交接说明：{{ row.handover_note }}
              </div>
              <div v-else-if="row.status !== 'PENDING'" class="text-xs text-slate-500">
                账号已处理，历史病历与链上存证永久保留
              </div>
            </template>
          </template>
        </el-table-column>

        <el-table-column label="申请原因" min-width="140" show-overflow-tooltip>
          <template #default="{ row }">
            <div class="text-sm text-slate-700 leading-snug">{{ row.reason }}</div>
          </template>
        </el-table-column>

        <el-table-column label="审批状态与意见" width="136">
          <template #default="{ row }">
            <el-tag :type="getStatusTag(row.status)" size="small" effect="dark">
              {{ formatStatus(row.status) }}
            </el-tag>
            <div v-if="row.reviewer_name" class="text-xs text-slate-500 mt-1">
              审批人：{{ row.reviewer_name }}
            </div>
            <div v-if="row.review_comment" class="text-xs text-slate-600 mt-0.5">
              意见：{{ row.review_comment }}
            </div>
          </template>
        </el-table-column>

        <el-table-column label="操作" width="115" fixed="right" align="center">
          <template #default="{ row }">
            <template v-if="row.status === 'PENDING'">
              <el-button type="success" size="small" link @click="openReviewDialog(row, 'APPROVED')">
                审核通过
              </el-button>
              <el-button type="danger" size="small" link @click="openReviewDialog(row, 'REJECTED')">
                驳回
              </el-button>
            </template>
            <span v-else class="text-xs text-slate-400">已归档</span>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <!-- 审核确认弹窗 -->
    <el-dialog
      v-model="reviewVisible"
      :title="reviewDecision === 'APPROVED' ? '核准审批工单' : '驳回审批工单'"
      width="560px"
      :lock-scroll="false"
      :close-on-click-modal="false"
    >
      <div v-if="activeRequest" class="review-body">
        <div class="review-meta-card">
          <div class="meta-line">
            <span class="meta-label">工单编号：</span>
            <span class="mono font-semibold">{{ activeRequest.request_no }}</span>
          </div>
          <div class="meta-line">
            <span class="meta-label">申请人：</span>
            <span>{{ activeRequest.current_real_name || activeRequest.old_real_name }}（@{{ activeRequest.username }} · {{ formatRole(activeRequest.user_role) }}）</span>
          </div>
          <div class="meta-line">
            <span class="meta-label">申请类型：</span>
            <span>{{ activeRequest.request_type === 'IDENTITY_UPDATE' ? '实名信息变更' : '离职注销账号' }}</span>
          </div>
          <div v-if="activeRequest.request_type === 'IDENTITY_UPDATE'" class="meta-line">
            <span class="meta-label">变更内容：</span>
            <span>
              <template v-if="activeRequest.old_real_name !== activeRequest.new_real_name">
                姓名 {{ activeRequest.old_real_name }} → <strong>{{ activeRequest.new_real_name }}</strong>
              </template>
              <template v-if="activeRequest.old_id_card !== activeRequest.new_id_card">
                <span v-if="activeRequest.old_real_name !== activeRequest.new_real_name">；</span>
                身份证 {{ maskIdCard(activeRequest.old_id_card) || '未登记' }} → <strong class="mono">{{ activeRequest.new_id_card }}</strong>
              </template>
            </span>
          </div>
          <div class="meta-line">
            <span class="meta-label">申请原因：</span>
            <span>{{ activeRequest.reason }}</span>
          </div>
        </div>

        <!-- 离职注销核准时的工作量交接提醒 -->
        <template v-if="reviewDecision === 'APPROVED' && activeRequest.request_type === 'RESIGNATION_DEACTIVATE'">
          <el-alert
            type="error"
            show-icon
            :closable="false"
            class="mt-3"
            title="核准后该账号将永久归档停用，所有会话立即失效，在途跨院授权自动吊销，待审调阅申请自动驳回；历史病历与链上存证将依法永久保留。"
          />
          <div v-if="reviewSummary" class="handover-grid mt-3">
            <div class="hg-item" :class="{ 'is-warn': reviewSummary.pending_encounters > 0 }">
              <div class="hg-val">{{ reviewSummary.pending_encounters }}</div>
              <div class="hg-lbl">未完结接诊</div>
            </div>
            <div class="hg-item" :class="{ 'is-warn': activeRequest.user_role === 'technician' && reviewSummary.pending_exam_orders > 0 }">
              <div class="hg-val">{{ reviewSummary.pending_exam_orders }}</div>
              <div class="hg-lbl">待办检查单</div>
            </div>
            <div class="hg-item">
              <div class="hg-val">{{ reviewSummary.active_authorizations }}</div>
              <div class="hg-lbl">在途授权</div>
            </div>
            <div class="hg-item">
              <div class="hg-val">{{ reviewSummary.pending_access_requests }}</div>
              <div class="hg-lbl">待审调阅申请</div>
            </div>
            <div class="hg-item">
              <div class="hg-val">{{ reviewSummary.historical_records }}</div>
              <div class="hg-lbl">历史留存病历</div>
            </div>
          </div>

          <el-alert
            v-if="requiresForceConfirm"
            type="warning"
            show-icon
            :closable="false"
            class="mt-3"
            title="检测到该账号尚有未完结的临床接诊或待办医技检查单，请确认已完成科室工作交接后再强制执行注销。"
          />
          <el-checkbox
            v-if="requiresForceConfirm"
            v-model="forceConfirm"
            class="mt-2"
          >
            已确认临床/检验工作交接完毕，强制执行离职注销归档
          </el-checkbox>
        </template>

        <el-form label-position="top" class="mt-3">
          <el-form-item :label="reviewDecision === 'REJECTED' ? '驳回意见（必填）' : '审批备注（选填）'" :required="reviewDecision === 'REJECTED'">
            <el-input
              v-model="reviewComment"
              type="textarea"
              :rows="3"
              maxlength="500"
              show-word-limit
              :placeholder="reviewDecision === 'REJECTED' ? '请明确说明驳回原因，便于申请人补充材料后重新提交' : '可填写核验凭证编号或审批备注'"
            />
          </el-form-item>
        </el-form>
      </div>

      <template #footer>
        <el-button @click="reviewVisible = false">取消</el-button>
        <el-button
          :type="reviewDecision === 'APPROVED' ? 'success' : 'danger'"
          :loading="submittingReview"
          :disabled="reviewDecision === 'APPROVED' && requiresForceConfirm && !forceConfirm"
          @click="submitReview"
        >
          {{ reviewDecision === 'APPROVED' ? '确认核准生效' : '确认驳回工单' }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, watch } from 'vue'
import {
  Stamp,
  Postcard,
  SwitchButton,
  CircleCheck,
  DocumentChecked,
  Refresh,
  Search,
} from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import axios from 'axios'
import {
  listAccountRequestsApi,
  reviewAccountRequestApi,
  getUserOffboardingSummaryApi,
} from '@/api'
import type { AccountChangeRequest, OffboardingWorkloadSummary } from '@/types'
import { extractApiErrorMessage, isErrorToastShown } from '@/utils/passwordPolicy'

const loading = ref(false)
const requests = ref<AccountChangeRequest[]>([])
const allSnapshot = ref<AccountChangeRequest[]>([])
const pendingCount = ref(0)

const statusFilter = ref('PENDING')
const typeFilter = ref('ALL')
const keyword = ref('')
let loadSeq = 0
let searchDebounceTimer: ReturnType<typeof setTimeout> | null = null

function clearSearchDebounceTimer() {
  if (searchDebounceTimer !== null) {
    clearTimeout(searchDebounceTimer)
    searchDebounceTimer = null
  }
}

watch(keyword, () => {
  clearSearchDebounceTimer()
  searchDebounceTimer = setTimeout(() => {
    searchDebounceTimer = null
    void loadRequests()
  }, 300)
})

onUnmounted(() => {
  clearSearchDebounceTimer()
  loadSeq += 1
})

const identityPendingCount = computed(() =>
  allSnapshot.value.filter(r => r.status === 'PENDING' && r.request_type === 'IDENTITY_UPDATE').length
)
const resignationPendingCount = computed(() =>
  allSnapshot.value.filter(r => r.status === 'PENDING' && r.request_type === 'RESIGNATION_DEACTIVATE').length
)
const approvedCount = computed(() =>
  allSnapshot.value.filter(r => r.status === 'APPROVED').length
)

function applyQuickFilter(status: string, type: string) {
  statusFilter.value = status
  typeFilter.value = type
  void loadRequests()
}

async function loadRequests() {
  clearSearchDebounceTimer()
  const seq = ++loadSeq
  loading.value = true
  try {
    const [filteredRes, allRes] = await Promise.all([
      listAccountRequestsApi({
        status: statusFilter.value,
        request_type: typeFilter.value,
        keyword: keyword.value.trim() || undefined,
      }),
      listAccountRequestsApi({ status: 'ALL', request_type: 'ALL' }),
    ])
    if (seq !== loadSeq) return
    if (filteredRes.code === 200 && filteredRes.data) {
      requests.value = filteredRes.data.list || []
      pendingCount.value = filteredRes.data.pending_count ?? 0
    }
    if (allRes.code === 200 && allRes.data) {
      allSnapshot.value = allRes.data.list || []
      pendingCount.value = allRes.data.pending_count ?? pendingCount.value
    }
  } catch (err: unknown) {
    if (seq !== loadSeq) return
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '加载审批工单失败'))
    }
  } finally {
    if (seq === loadSeq) {
      loading.value = false
    }
  }
}

onMounted(() => {
  void loadRequests()
})

// 审核弹窗
const reviewVisible = ref(false)
const activeRequest = ref<AccountChangeRequest | null>(null)
const reviewDecision = ref<'APPROVED' | 'REJECTED'>('APPROVED')
const reviewComment = ref('')
const forceConfirm = ref(false)
const reviewSummary = ref<OffboardingWorkloadSummary | null>(null)
const submittingReview = ref(false)

const requiresForceConfirm = computed(() => {
  if (!activeRequest.value || reviewDecision.value !== 'APPROVED') return false
  if (activeRequest.value.request_type !== 'RESIGNATION_DEACTIVATE') return false
  const s = reviewSummary.value
  if (!s) return false
  if (s.pending_encounters > 0) return true
  if (activeRequest.value.user_role === 'technician' && s.pending_exam_orders > 0) return true
  return false
})

async function openReviewDialog(row: AccountChangeRequest, decision: 'APPROVED' | 'REJECTED') {
  activeRequest.value = row
  reviewDecision.value = decision
  reviewComment.value = ''
  forceConfirm.value = false
  reviewSummary.value = row.offboarding_summary || null
  reviewVisible.value = true

  if (decision === 'APPROVED' && row.request_type === 'RESIGNATION_DEACTIVATE' && !reviewSummary.value) {
    try {
      const res = await getUserOffboardingSummaryApi(row.user_id)
      if (res.code === 200 && res.data) {
        reviewSummary.value = res.data
      }
    } catch {}
  }
}

async function submitReview() {
  if (!activeRequest.value) return
  if (reviewDecision.value === 'REJECTED' && !reviewComment.value.trim()) {
    ElMessage.warning('驳回工单时必须填写驳回意见')
    return
  }
  submittingReview.value = true
  try {
    const res = await reviewAccountRequestApi(activeRequest.value.id, {
      decision: reviewDecision.value,
      review_comment: reviewComment.value.trim(),
      force_confirm: forceConfirm.value,
    })
    if (res.code === 200) {
      ElMessage.success(res.message || '审批处理成功')
      reviewVisible.value = false
      await loadRequests()
    } else {
      ElMessage.error(res.message || '审批处理失败')
    }
  } catch (err: unknown) {
    if (axios.isAxiosError(err) && err.response?.status === 409) {
      const payload = err.response.data as { data?: { require_handover_confirm?: boolean; summary?: OffboardingWorkloadSummary }; message?: string }
      if (payload?.data?.require_handover_confirm && payload.data.summary) {
        reviewSummary.value = payload.data.summary
        ElMessage.warning(payload.message || '存在未完结工作量，请勾选确认交接后再提交')
        return
      }
    }
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '审批处理失败'))
    }
  } finally {
    submittingReview.value = false
  }
}

function formatRole(role?: string) {
  if (role === 'doctor') return '执业医生'
  if (role === 'technician') return '医技人员'
  if (role === 'supervisor') return '监管专员'
  if (role === 'admin') return '管理员'
  return '患者'
}

function getRoleTag(role?: string): 'primary' | 'success' | 'warning' | 'danger' | 'info' {
  if (role === 'doctor') return 'primary'
  if (role === 'technician') return 'info'
  if (role === 'supervisor') return 'warning'
  return 'info'
}

function formatStatus(status?: string) {
  if (status === 'PENDING') return '待审批'
  if (status === 'APPROVED') return '已通过'
  if (status === 'REJECTED') return '已驳回'
  if (status === 'CANCELLED') return '已撤回'
  return status || '-'
}

function getStatusTag(status?: string): 'warning' | 'success' | 'danger' | 'info' {
  if (status === 'PENDING') return 'warning'
  if (status === 'APPROVED') return 'success'
  if (status === 'REJECTED') return 'danger'
  return 'info'
}

function maskIdCard(idCard?: string) {
  if (!idCard) return ''
  const s = idCard.trim()
  if (s.length < 10) return s
  return `${s.slice(0, 6)}${'*'.repeat(s.length - 10)}${s.slice(-4)}`
}

function formatTime(raw?: string) {
  if (!raw) return '-'
  return raw.replace('T', ' ').slice(0, 19)
}
</script>

<style scoped>
.account-approval-page {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.stats-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
}

.stat-card {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 16px 18px;
  border-radius: 14px;
  background: #ffffff;
  border: 1px solid #e2e8f0;
  transition: transform 0.16s ease, box-shadow 0.16s ease, border-color 0.16s ease;
}

.stat-card.is-clickable {
  cursor: pointer;
}

.stat-card.is-clickable:hover,
.stat-card.is-active-stat {
  transform: translateY(-2px);
  box-shadow: 0 8px 20px -10px rgba(15, 23, 42, 0.2);
}

.stat-card.amber.is-active-stat { border-color: #f59e0b; }
.stat-card.blue.is-active-stat { border-color: #2563eb; }
.stat-card.red.is-active-stat { border-color: #ef4444; }
.stat-card.green.is-active-stat { border-color: #10b981; }

.stat-icon {
  width: 44px;
  height: 44px;
  border-radius: 12px;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 20px;
}

.stat-card.amber .stat-icon { background: #fef3c7; color: #d97706; }
.stat-card.blue .stat-icon { background: #dbeafe; color: #2563eb; }
.stat-card.red .stat-icon { background: #fee2e2; color: #dc2626; }
.stat-card.green .stat-icon { background: #dcfce7; color: #16a34a; }

.stat-value {
  font-size: 24px;
  font-weight: 700;
  color: #0f172a;
  line-height: 1.1;
}

.stat-label {
  font-size: 12.5px;
  color: #64748b;
  margin-top: 4px;
}

.hero-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 20px 24px;
  border-radius: 16px;
  background: linear-gradient(135deg, #0f172a 0%, #1e3a8a 100%);
  color: #ffffff;
}

.header-left {
  display: flex;
  align-items: center;
  gap: 14px;
}

.header-icon-ring {
  width: 48px;
  height: 48px;
  border-radius: 14px;
  background: rgba(255, 255, 255, 0.14);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 24px;
}

.page-title {
  margin: 0;
  font-size: 20px;
  font-weight: 700;
}

.page-sub {
  margin: 4px 0 0;
  font-size: 13px;
  color: #475569;
}

.approval-card {
  border-radius: 16px;
  border: 1px solid #e2e8f0;
}

.toolbar-wrapper {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 16px;
}

.filter-left {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.applicant-top {
  display: flex;
  align-items: center;
  gap: 6px;
}

.diff-row {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  line-height: 1.6;
}

.diff-label {
  color: #64748b;
  min-width: 48px;
}

.diff-old {
  color: #94a3b8;
  text-decoration: line-through;
}

.diff-arrow {
  color: #2563eb;
  font-weight: 700;
}

.diff-new {
  color: #0f172a;
  font-weight: 600;
}

.summary-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.review-meta-card {
  padding: 12px 14px;
  border-radius: 10px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.meta-line {
  font-size: 13px;
  color: #334155;
  display: flex;
  gap: 6px;
}

.meta-label {
  color: #64748b;
  white-space: nowrap;
}

.handover-grid {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 8px;
}

.hg-item {
  padding: 10px 6px;
  border-radius: 10px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  text-align: center;
}

.hg-item.is-warn {
  background: #fef2f2;
  border-color: #fca5a5;
}

.hg-val {
  font-size: 20px;
  font-weight: 700;
  color: #0f172a;
}

.hg-item.is-warn .hg-val {
  color: #dc2626;
}

.hg-lbl {
  font-size: 11px;
  color: #64748b;
  margin-top: 2px;
}

.mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

@media (max-width: 1100px) {
  .stats-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
