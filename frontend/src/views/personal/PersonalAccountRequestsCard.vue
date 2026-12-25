<template>
  <div>
    <div v-loading="loadingRequests" class="profile-card" style="margin-top: 18px;">
      <div style="display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 12px; margin-bottom: 14px;">
        <div>
          <h3 style="margin: 0; font-size: 16px; font-weight: 700; color: #0f172a;">实名信息变更与离职注销审批工单</h3>
          <p style="margin: 4px 0 0; font-size: 12.5px; color: #64748b;">
            执业医生、医技人员与监管专员修改真实姓名/身份证号或申请离职注销，均须提交工单经系统管理员核验审批后生效
          </p>
        </div>
        <div style="display: flex; gap: 10px;">
          <el-button type="primary" @click="openIdentityReqDialog">
            申请修改实名/身份证
          </el-button>
          <el-button type="danger" plain @click="openResignReqDialog">
            申请离职注销账号
          </el-button>
        </div>
      </div>

      <el-table :data="myAccountRequests" stripe size="small" style="width: 100%" empty-text="暂无实名变更或离职注销申请记录">
        <el-table-column label="工单编号 / 提交时间" width="158">
          <template #default="{ row }">
            <div class="font-mono" style="font-weight: 600; font-size: 12px;">{{ row.request_no }}</div>
            <div class="font-mono text-xs text-muted">{{ formatReqTime(row.created_at) }}</div>
          </template>
        </el-table-column>
        <el-table-column label="申请类型" width="110" align="center">
          <template #default="{ row }">
            <el-tag v-if="row.request_type === 'IDENTITY_UPDATE'" type="primary" size="small" effect="light">
              实名信息变更
            </el-tag>
            <el-tag v-else type="danger" size="small" effect="light">
              离职注销账号
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="变更对比 / 交接说明" min-width="210">
          <template #default="{ row }">
            <template v-if="row.request_type === 'IDENTITY_UPDATE'">
              <div v-if="row.old_real_name !== row.new_real_name" style="font-size: 12.5px;">
                姓名：{{ row.old_real_name || '（空）' }} → <strong>{{ row.new_real_name }}</strong>
              </div>
              <div v-if="row.old_id_card !== row.new_id_card" style="font-size: 12.5px;" class="font-mono">
                身份证：{{ maskIdCardNumber(row.old_id_card) || '未登记' }} → <strong>{{ maskIdCardNumber(row.new_id_card) }}</strong>
              </div>
            </template>
            <template v-else>
              <div style="font-size: 12.5px; color: #475569;">
                {{ row.handover_note ? `交接说明：${row.handover_note}` : '离职注销后历史病历与链上存证永久保留' }}
              </div>
            </template>
          </template>
        </el-table-column>
        <el-table-column prop="reason" label="申请原因" min-width="140" show-overflow-tooltip />
        <el-table-column label="状态" width="84" align="center">
          <template #default="{ row }">
            <el-tag :type="getAccountReqStatusType(row.status)" size="small" effect="dark">
              {{ formatAccountReqStatus(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="审核人 / 意见" min-width="140" show-overflow-tooltip>
          <template #default="{ row }">
            <div v-if="row.reviewer_name" style="font-size: 12px; color: #475569;">{{ row.reviewer_name }}</div>
            <div style="font-size: 12px; color: #64748b;">{{ row.review_comment || '—' }}</div>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="72" align="center">
          <template #default="{ row }">
            <el-button
              v-if="row.status === 'PENDING'"
              type="warning"
              link
              size="small"
              @click="handleCancelMyRequest(row)"
            >
              撤回
            </el-button>
            <span v-else class="text-xs text-muted">—</span>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <!-- 提交实名信息变更工单弹窗 -->
    <el-dialog
      v-model="identityReqVisible"
      title="提交实名信息变更申请"
      width="520px"
      :lock-scroll="false"
      :close-on-click-modal="false"
    >
      <el-alert
        type="info"
        show-icon
        :closable="false"
        style="margin-bottom: 14px;"
        title="提交后将推送至系统管理员核验审批，审核通过前原身份档案保持不变。"
      />
      <el-form :model="identityReqForm" label-position="top">
        <el-form-item label="当前真实姓名">
          <el-input :model-value="user?.real_name || ''" disabled />
        </el-form-item>
        <el-form-item label="新真实姓名（如不修改可保持不变）">
          <el-input v-model="identityReqForm.new_real_name" placeholder="请输入变更后的纯真实姓名（不含职业/职称）" />
        </el-form-item>
        <el-form-item label="新18位居民身份证号（如不修改可保持不变）">
          <el-input v-model="identityReqForm.new_id_card" maxlength="18" placeholder="请输入合法的18位居民身份证号" />
        </el-form-item>
        <el-form-item label="证明材料编号/说明（选填）">
          <el-input v-model="identityReqForm.proof_note" maxlength="255" placeholder="如：户口簿变更页编号、执业证换发单号等" />
        </el-form-item>
        <el-form-item label="变更原因" required>
          <el-input
            v-model="identityReqForm.reason"
            type="textarea"
            :rows="3"
            maxlength="500"
            show-word-limit
            placeholder="请简要说明姓名或身份证号变更原因"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="identityReqVisible = false">取消</el-button>
        <el-button type="primary" :loading="submittingAccountReq" @click="handleSubmitIdentityRequest">
          提交审批工单
        </el-button>
      </template>
    </el-dialog>

    <!-- 提交离职注销申请弹窗 -->
    <el-dialog
      v-model="resignReqVisible"
      title="申请离职注销账号"
      width="520px"
      :lock-scroll="false"
      :close-on-click-modal="false"
    >
      <el-alert
        type="warning"
        show-icon
        :closable="false"
        style="margin-bottom: 14px;"
        title="重要提示：经管理员核准离职注销后，当前账号将永久归档停用且不可直接恢复；在途跨院患者授权将自动吊销，历史接诊病历与链上存证将依法永久保留。"
      />
      <el-form :model="resignReqForm" label-position="top">
        <el-form-item label="离职注销原因" required>
          <el-input
            v-model="resignReqForm.reason"
            type="textarea"
            :rows="3"
            maxlength="500"
            show-word-limit
            placeholder="如：工作调动离职、退休停执业等"
          />
        </el-form-item>
        <el-form-item label="临床/科室交接说明（选填）">
          <el-input
            v-model="resignReqForm.handover_note"
            type="textarea"
            :rows="2"
            maxlength="500"
            show-word-limit
            placeholder="如：待复诊患者与检查单已交接给同科室李医生"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="resignReqVisible = false">取消</el-button>
        <el-button type="danger" :loading="submittingAccountReq" @click="handleSubmitResignRequest">
          确认提交离职注销申请
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  listMyAccountRequestsApi,
  submitAccountRequestApi,
  cancelMyAccountRequestApi,
} from '@/api'
import type { AccountChangeRequest, User } from '@/types'
import { maskIdCardNumber } from '@/utils/userProfileUtils'
import { isErrorToastShown, extractApiErrorMessage } from '@/utils/passwordPolicy'

const props = defineProps<{
  user: User | null
}>()

const ID_CARD_REGEX = /^[1-9]\d{5}(19|20)\d{2}(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])\d{3}[\dXx]$/

const loadingRequests = ref(false)
const submittingAccountReq = ref(false)
const myAccountRequests = ref<AccountChangeRequest[]>([])

const identityReqVisible = ref(false)
const identityReqForm = ref({
  new_real_name: '',
  new_id_card: '',
  proof_note: '',
  reason: '',
})

const resignReqVisible = ref(false)
const resignReqForm = ref({
  reason: '',
  handover_note: '',
})

async function loadMyAccountRequests() {
  loadingRequests.value = true
  try {
    const res = await listMyAccountRequestsApi()
    if (res.code === 200 && Array.isArray(res.data)) {
      myAccountRequests.value = res.data
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '加载审批工单记录失败'))
    }
  } finally {
    loadingRequests.value = false
  }
}

function openIdentityReqDialog() {
  identityReqForm.value = {
    new_real_name: props.user?.real_name || '',
    new_id_card: props.user?.id_card || '',
    proof_note: '',
    reason: '',
  }
  identityReqVisible.value = true
}

function openResignReqDialog() {
  resignReqForm.value = {
    reason: '',
    handover_note: '',
  }
  resignReqVisible.value = true
}

async function handleSubmitIdentityRequest() {
  const newName = identityReqForm.value.new_real_name.trim()
  const newID = identityReqForm.value.new_id_card.trim()
  const reason = identityReqForm.value.reason.trim()
  const oldName = (props.user?.real_name || '').trim()
  const oldID = (props.user?.id_card || '').trim()

  if (newName === oldName && newID === oldID) {
    ElMessage.warning('请至少修改真实姓名或居民身份证号中的一项')
    return
  }
  if (newID && newID !== oldID && !ID_CARD_REGEX.test(newID)) {
    ElMessage.warning('请输入合法的 18 位居民身份证号码')
    return
  }
  if (reason.length < 2) {
    ElMessage.warning('请填写变更原因（至少 2 个字）')
    return
  }

  submittingAccountReq.value = true
  try {
    const res = await submitAccountRequestApi({
      request_type: 'IDENTITY_UPDATE',
      new_real_name: newName,
      new_id_card: newID,
      proof_note: identityReqForm.value.proof_note.trim(),
      reason,
    })
    if (res.code === 200) {
      ElMessage.success(res.message || '实名信息变更工单已提交，请等待管理员审批')
      identityReqVisible.value = false
      await loadMyAccountRequests()
    } else {
      ElMessage.error(res.message || '提交申请失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '提交实名变更工单失败'))
    }
  } finally {
    submittingAccountReq.value = false
  }
}

async function handleSubmitResignRequest() {
  const reason = resignReqForm.value.reason.trim()
  if (reason.length < 2) {
    ElMessage.warning('请填写离职注销原因（至少 2 个字）')
    return
  }
  submittingAccountReq.value = true
  try {
    const res = await submitAccountRequestApi({
      request_type: 'RESIGNATION_DEACTIVATE',
      reason,
      handover_note: resignReqForm.value.handover_note.trim(),
    })
    if (res.code === 200) {
      ElMessage.success(res.message || '离职注销申请已提交，请等待管理员核验交接')
      resignReqVisible.value = false
      await loadMyAccountRequests()
    } else {
      ElMessage.error(res.message || '提交离职注销申请失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '提交离职注销申请失败'))
    }
  } finally {
    submittingAccountReq.value = false
  }
}

async function handleCancelMyRequest(row: AccountChangeRequest) {
  try {
    await ElMessageBox.confirm(`确认撤回工单 ${row.request_no} 吗？`, '撤回审批工单', {
      confirmButtonText: '确认撤回',
      cancelButtonText: '取消',
      type: 'warning',
    })
  } catch {
    return
  }
  try {
    const res = await cancelMyAccountRequestApi(row.id)
    if (res.code === 200) {
      ElMessage.success('已成功撤回工单')
      await loadMyAccountRequests()
    } else {
      ElMessage.error(res.message || '撤回失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '撤回工单失败'))
    }
  }
}

function formatAccountReqStatus(status?: string) {
  if (status === 'PENDING') return '待审批'
  if (status === 'APPROVED') return '已通过'
  if (status === 'REJECTED') return '已驳回'
  if (status === 'CANCELLED') return '已撤回'
  return status || '-'
}

function getAccountReqStatusType(status?: string): 'warning' | 'success' | 'danger' | 'info' {
  if (status === 'PENDING') return 'warning'
  if (status === 'APPROVED') return 'success'
  if (status === 'REJECTED') return 'danger'
  return 'info'
}

function formatReqTime(raw?: string) {
  const trimmed = String(raw || '').trim()
  if (!trimmed || trimmed.startsWith('0001-01-01') || trimmed.startsWith('0000-00-00')) {
    return '-'
  }
  return trimmed.replace('T', ' ').slice(0, 19)
}

onMounted(() => {
  void loadMyAccountRequests()
})

defineExpose({ openIdentityReqDialog })
</script>

<style scoped>
.profile-card {
  margin-bottom: 16px;
  padding: 20px 24px;
  background: #ffffff;
  border-radius: 8px;
  border: 1px solid var(--mt-border-base, #e2e8f0);
  box-shadow: var(--mt-shadow-sm, 0 1px 2px rgba(15, 23, 42, 0.04));
}
.font-mono { font-family: 'JetBrains Mono', Consolas, Monaco, monospace; }
.text-muted { color: #94a3b8; }
.text-xs { font-size: 12px; }
</style>
