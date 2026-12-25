<template>
  <div>
    <!-- 1. 待我知情审批的跨院调阅申请专区 -->
    <el-card shadow="hover" class="box-card mb-4 pending-card">
      <template #header>
        <div class="card-header-flex">
          <div class="header-title">
            <strong>待我知情审批的医生跨院调阅申请</strong>
            <el-badge v-if="pendingRequests.length > 0" :value="pendingRequests.length" class="pending-badge" type="danger" />
          </div>
          <span class="header-sub">外院经治医生在正常诊疗/会诊中发起知情同意申请，您核准同意后系统将自动释放调阅权限并存证上链</span>
        </div>
      </template>

      <div v-if="!pendingLoaded || loadingPending" v-loading="true" style="min-height: 110px;" element-loading-text="正在加载待审批申请..."></div>

      <div v-else-if="pendingRequests.length > 0">
        <el-alert
          :title="`您当前有 ${pendingRequests.length} 条待处理的医生调阅知情申请，请仔细核验医生资质与调阅目的`"
          type="warning"
          show-icon
          class="mb-3"
          :closable="false"
        />

        <!-- 批量审批与一键全选操作栏 -->
        <div class="pending-batch-toolbar mb-3">
          <div class="batch-toolbar-left">
            <el-checkbox
              :model-value="isAllSelected"
              :indeterminate="isIndeterminate"
              @change="toggleSelectAll"
            >
              <span class="batch-select-label">全选当前页 ({{ pendingRequests.length }})</span>
            </el-checkbox>
            <transition name="el-fade-in">
              <span v-if="selectedRequestIds.length > 0" class="selected-count-pill">
                已选中 <strong>{{ selectedRequestIds.length }}</strong> 项
              </span>
            </transition>
          </div>

          <div class="batch-toolbar-actions">
            <el-button
              type="success"
              size="small"
              :disabled="selectedRequestIds.length === 0"
              :loading="batchOperating && batchActionType === 'APPROVE_SELECTED'"
              @click="handleBatchApproveSelected"
            >
              <el-icon class="mr-1"><Check /></el-icon>
              批量同意所选 ({{ selectedRequestIds.length }})
            </el-button>

            <el-button
              type="danger"
              plain
              size="small"
              :disabled="selectedRequestIds.length === 0"
              :loading="batchOperating && batchActionType === 'REJECT_SELECTED'"
              @click="handleBatchRejectSelected"
            >
              <el-icon class="mr-1"><Close /></el-icon>
              批量拒绝所选 ({{ selectedRequestIds.length }})
            </el-button>

            <el-divider direction="vertical" class="toolbar-divider" />

            <el-button
              type="primary"
              plain
              size="small"
              :loading="batchOperating && batchActionType === 'APPROVE_ALL'"
              @click="handleOneClickApproveAll"
            >
              <el-icon class="mr-1"><Select /></el-icon>
              全部同意 ({{ pendingRequests.length }})
            </el-button>

            <el-button
              type="info"
              plain
              size="small"
              :loading="batchOperating && batchActionType === 'REJECT_ALL'"
              @click="handleOneClickRejectAll"
            >
              <el-icon class="mr-1"><Delete /></el-icon>
              全部拒绝 ({{ pendingRequests.length }})
            </el-button>
          </div>
        </div>

        <el-table
          :data="pendingRequests"
          row-key="id"
          class="pending-list-table"
          :row-class-name="getPendingRowClassName"
          @row-click="openRequestDetail"
        >
          <el-table-column width="46" align="center">
            <template #default="{ row }">
              <div @click.stop>
                <el-checkbox
                  :model-value="selectedRequestIds.includes(row.id)"
                  @change="(val: string | number | boolean) => toggleSelectItem(row.id, val)"
                />
              </div>
            </template>
          </el-table-column>

          <el-table-column label="申请单号" min-width="155">
            <template #default="{ row }">
              <div class="pl-req-cell">
                <strong class="mono pl-req-no">{{ row.request_no }}</strong>
                <span class="pl-req-time">{{ row.created_at ? row.created_at.substring(0, 16).replace('T', ' ') : '-' }}</span>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="申请医生" min-width="165">
            <template #default="{ row }">
              <div class="pl-doc-cell">
                <span class="doc-highlight">{{ row.doctor_name || '执业医生' }}</span>
                <span class="pl-doc-meta">{{ row.doctor_hospital_name || '外院机构' }} · {{ row.doctor_title || '主治医师' }}</span>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="申请范围 / 病历" min-width="250" show-overflow-tooltip>
            <template #default="{ row }">
              <div v-if="row.scope_type === 'ALL'" class="pl-scope-cell">
                <el-tag size="small" type="success" effect="dark">全部健康档案</el-tag>
              </div>
              <div v-else class="pl-scope-cell">
                <code class="rec-code mono pl-rec-code">{{ row.record_no || '指定病历' }}</code>
                <el-tooltip
                  :content="cleanClinicalText(row.record_diagnosis)"
                  placement="top"
                  :disabled="!row.record_diagnosis"
                >
                  <span class="pl-diag-text">{{ cleanClinicalText(row.record_diagnosis) || '点击查看临床详情' }}</span>
                </el-tooltip>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="风险评估" width="132" align="center">
            <template #default="{ row }">
              <el-tooltip
                v-if="row.risk_score !== undefined && row.risk_score !== null"
                :content="getRiskRulesTooltip(row)"
                placement="top"
              >
                <el-tag
                  size="small"
                  :type="row.risk_score >= 60 ? 'danger' : (row.risk_score >= 30 ? 'warning' : 'success')"
                  effect="light"
                  class="font-bold"
                >
                  {{ row.risk_score }}分 · {{ row.risk_score >= 60 ? '高风险' : (row.risk_score >= 30 ? '中风险' : '低风险') }}
                </el-tag>
              </el-tooltip>
              <el-tag v-else size="small" type="warning" effect="plain">待确认</el-tag>
            </template>
          </el-table-column>

          <el-table-column label="核准时长" width="108" align="center">
            <template #default="{ row }">
              <div @click.stop>
                <el-select v-model="approveDaysMap[row.id]" size="small" style="width: 82px" placeholder="天数">
                  <el-option :value="3" label="3 天" />
                  <el-option :value="7" label="7 天" />
                  <el-option :value="14" label="14 天" />
                  <el-option :value="30" label="30 天" />
                </el-select>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="操作" width="186" fixed="right" align="right">
            <template #default="{ row }">
              <div class="pl-actions" @click.stop>
                <el-button link type="primary" size="small" @click="openRequestDetail(row)">详情</el-button>
                <el-button link type="success" size="small" :loading="processingId === row.id" @click="approveConsent(row)">同意</el-button>
                <el-button link type="danger" size="small" :loading="processingId === row.id" @click="rejectConsent(row)">拒绝</el-button>
              </div>
            </template>
          </el-table-column>
        </el-table>
        <div class="pending-list-hint">点击任意申请行或右侧「详情」，可查看完整调阅目的、风险说明、对应病历摘要及红头 PDF 后再做决策。</div>
      </div>

      <el-empty
        v-else
        description="暂无待审批的医生跨院调阅申请。当外院医生在门诊随访中发起知情申请时，将在此处即时通知您！"
        :image-size="70"
      />
    </el-card>

    <!-- 抽屉：查看单条待审批调阅申请详情 -->
    <el-drawer
      v-model="requestDetailVisible"
      title="跨院调阅申请详情"
      size="min(620px, 94vw)"
      :lock-scroll="false"
      class="request-detail-drawer"
    >
      <div v-if="activeRequest" class="req-drawer-body">
        <div class="rd-top-bar">
          <div class="rd-no-line">
            <span class="rd-muted-lbl">申请单号</span>
            <strong class="mono rd-no">{{ activeRequest.request_no }}</strong>
          </div>
          <div class="rd-badges">
            <el-tag size="small" type="warning" effect="dark">待患者二次确认</el-tag>
            <el-tooltip
              v-if="activeRequest.risk_score !== undefined && activeRequest.risk_score !== null"
              :content="getRiskRulesTooltip(activeRequest)"
              placement="top"
            >
              <el-tag
                size="small"
                :type="activeRequest.risk_score >= 60 ? 'danger' : (activeRequest.risk_score >= 30 ? 'warning' : 'success')"
                effect="light"
                class="font-bold"
              >
                风险评分: {{ activeRequest.risk_score }}分 · {{ getRiskScoreText(activeRequest.risk_score) }}
              </el-tag>
            </el-tooltip>
          </div>
        </div>

        <div class="rd-section">
          <div class="rd-section-title">申请医生与时间信息</div>
          <div class="rd-info-grid">
            <div class="rd-info-item">
              <span class="rd-lbl">申请医生</span>
              <span class="doc-highlight">{{ activeRequest.doctor_name || '执业医生' }}</span>
            </div>
            <div class="rd-info-item">
              <span class="rd-lbl">执业职称</span>
              <span>{{ activeRequest.doctor_title || '主治医师' }}</span>
            </div>
            <div class="rd-info-item rd-span-2">
              <span class="rd-lbl">所属机构</span>
              <span>{{ activeRequest.doctor_hospital_name || '外院机构' }}</span>
            </div>
            <div class="rd-info-item rd-span-2">
              <span class="rd-lbl">发起时间</span>
              <span class="mono">{{ activeRequest.created_at ? activeRequest.created_at.substring(0, 16).replace('T', ' ') : '-' }}</span>
            </div>
          </div>
        </div>

        <div class="rd-section">
          <div class="rd-section-title">医生临床调阅目的说明</div>
          <div class="purpose-box">
            <p class="purpose-text">{{ activeRequest.purpose || '门诊专科联合随访评估与既往慢病复核，需调阅外院历史健康档案' }}</p>
          </div>
        </div>

        <div class="rd-section">
          <div class="rd-section-title">申请调阅的病历范围</div>
          <template v-if="activeRequest.scope_type === 'ALL'">
            <div class="scope-all-box rd-scope-all-card">
              <el-tag size="small" type="success" effect="dark">全部健康档案 (涵盖您在全网的所有既往就诊与检查)</el-tag>
              <el-button type="primary" link size="small" @click="emit('go-to-records')">
                前往「我的电子健康档案」查看全部记录
              </el-button>
            </div>
          </template>
          <template v-else>
            <div class="req-record-meta-box">
              <div class="rec-code-line">
                <code class="rec-code clickable-rec mono" @click="emit('view-record-detail', activeRequest)">{{ activeRequest.record_no || '单份指定就诊病历' }}</code>
                <el-tag v-if="activeRequest.record_hospital_name" size="small" type="primary">{{ activeRequest.record_hospital_name }}</el-tag>
                <el-tag v-if="activeRequest.record_department" size="small" type="info">{{ activeRequest.record_department }}</el-tag>
                <el-tag v-if="activeRequest.record_created_at" size="small" type="info" effect="plain" class="mono">{{ activeRequest.record_created_at }}</el-tag>
              </div>

              <div class="req-clinical-structured-summary mt-2">
                <div class="rcs-item">
                  <span class="rcs-label">临床诊断:</span>
                  <strong class="text-emerald-700">{{ cleanClinicalText(activeRequest.record_diagnosis) || '暂无诊断摘要' }}</strong>
                </div>
                <div v-if="cleanClinicalText(activeRequest.chief_complaint || activeRequest.symptoms)" class="rcs-item mt-1">
                  <span class="rcs-label">主诉摘要:</span>
                  <span class="rcs-text">{{ cleanClinicalText(activeRequest.chief_complaint || activeRequest.symptoms) }}</span>
                </div>
                <div v-if="cleanClinicalText(activeRequest.treatment_plan)" class="rcs-item mt-1">
                  <span class="rcs-label">处置方案:</span>
                  <span class="rcs-text">{{ cleanClinicalText(activeRequest.treatment_plan) }}</span>
                </div>
              </div>

              <div class="rec-action-btn-line mt-2">
                <el-button
                  type="primary"
                  size="small"
                  plain
                  :icon="View"
                  :loading="loadingDetail"
                  @click="emit('view-record-detail', activeRequest)"
                >
                  查看我对应的这份病历详情与红头 PDF
                </el-button>
              </div>
            </div>
          </template>
        </div>

        <div class="rd-section">
          <div class="rd-section-title">授权期限设置</div>
          <div class="rd-days-row">
            <span class="rd-lbl">期望授权期：</span>
            <el-tag size="small" type="info">{{ activeRequest.days || 7 }} 天</el-tag>
            <span class="rd-lbl ml-3">核准时长：</span>
            <el-select v-model="approveDaysMap[activeRequest.id]" size="small" style="width: 112px" placeholder="选择天数">
              <el-option :value="3" label="3 天" />
              <el-option :value="7" label="7 天" />
              <el-option :value="14" label="14 天" />
              <el-option :value="30" label="30 天" />
            </el-select>
          </div>
        </div>
      </div>

      <template #footer>
        <div v-if="activeRequest" class="rd-footer-actions">
          <el-button @click="requestDetailVisible = false">关闭</el-button>
          <el-button type="danger" plain :loading="processingId === activeRequest.id" @click="rejectConsent(activeRequest)">
            拒绝调阅
          </el-button>
          <el-button type="success" :loading="processingId === activeRequest.id" @click="approveConsent(activeRequest)">
            同意授权 (立即释放权限并上链)
          </el-button>
        </div>
      </template>
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { View, Check, Close, Select, Delete } from '@element-plus/icons-vue'
import { ElMessage, ElNotification, ElMessageBox } from 'element-plus'
import {
  approveAccessRequestApi,
  rejectAccessRequestApi,
  batchApproveAccessRequestsApi,
  batchRejectAccessRequestsApi,
} from '@/api'
import { cleanClinicalText, getRiskScoreText, getRiskRulesTooltip } from '@/utils/recordFormatters'
import { isErrorToastShown } from '@/utils/passwordPolicy'
import { getApiErrorMessage, isToastAlreadyShown } from '@/utils/apiError'
import type { AccessRequest } from '@/types'

const props = defineProps<{
  pendingRequests: AccessRequest[]
  loadingPending: boolean
  pendingLoaded: boolean
  loadingDetail: boolean
}>()

const emit = defineEmits<{
  (e: 'refresh-pending'): void
  (e: 'refresh-auths'): void
  (e: 'view-record-detail', item: AccessRequest): void
  (e: 'go-to-records'): void
}>()

const selectedRequestIds = ref<number[]>([])
const batchOperating = ref(false)
const batchActionType = ref<'APPROVE_SELECTED' | 'REJECT_SELECTED' | 'APPROVE_ALL' | 'REJECT_ALL' | null>(null)
const processingId = ref<number | null>(null)
const approveDaysMap = ref<Record<number, number>>({})
const requestDetailVisible = ref(false)
const activeRequest = ref<AccessRequest | null>(null)

watch(
  () => props.pendingRequests,
  (list) => {
    const nextDays: Record<number, number> = { ...approveDaysMap.value }
    for (const item of list) {
      if (!nextDays[item.id]) {
        const d = Number(item.days)
        nextDays[item.id] = [3, 7, 14, 30].includes(d) ? d : (d > 0 ? Math.min(d, 30) : 7)
      }
    }
    approveDaysMap.value = nextDays
    const currentIds = new Set(list.map((i) => i.id))
    selectedRequestIds.value = selectedRequestIds.value.filter((id) => currentIds.has(id))
    if (activeRequest.value) {
      const refreshed = list.find((i) => i.id === activeRequest.value?.id)
      if (refreshed) {
        activeRequest.value = refreshed
      } else {
        requestDetailVisible.value = false
        activeRequest.value = null
      }
    }
  },
  { immediate: true },
)

const isAllSelected = computed(
  () => props.pendingRequests.length > 0 && props.pendingRequests.every((item) => selectedRequestIds.value.includes(item.id)),
)

const isIndeterminate = computed(() => selectedRequestIds.value.length > 0 && !isAllSelected.value)

function toggleSelectAll(val: string | number | boolean): void {
  selectedRequestIds.value = val ? props.pendingRequests.map((item) => item.id) : []
}

function toggleSelectItem(id: number, val: string | number | boolean): void {
  if (val) {
    if (!selectedRequestIds.value.includes(id)) selectedRequestIds.value.push(id)
  } else {
    selectedRequestIds.value = selectedRequestIds.value.filter((i) => i !== id)
  }
}

function openRequestDetail(row: AccessRequest): void {
  activeRequest.value = row
  requestDetailVisible.value = true
}

function getPendingRowClassName({ row }: { row: AccessRequest }): string {
  return selectedRequestIds.value.includes(row.id) ? 'pending-row-selected' : 'pending-row-clickable'
}

async function approveConsent(item: AccessRequest): Promise<void> {
  const id = item.id
  const scopeDesc = item.scope_type === 'ALL'
    ? '【全部健康档案（含所有历史就诊与检查）】'
    : `病历「${item.record_no || id}」`
  const doctorDesc = item.doctor_name
    ? `${item.doctor_name}（${item.doctor_hospital_name || '外院机构'}）`
    : '申请医生'

  try {
    await ElMessageBox.confirm(
      `确认向 ${doctorDesc} 授权查阅您的 ${scopeDesc} 吗？\n同意后权限将立即生效并锚定上链，您可随时在下方列表中撤销。`,
      '确认同意跨院授权',
      {
        confirmButtonText: '确认同意授权',
        cancelButtonText: '再想想',
        type: item.scope_type === 'ALL' || (item.risk_score ?? 0) >= 60 ? 'warning' : 'success',
      },
    )
  } catch {
    return
  }

  processingId.value = id
  const selectedDays = approveDaysMap.value[id] ?? (Number(item.days) || 7)
  try {
    const res = await approveAccessRequestApi(id, selectedDays)
    if (res.code === 200) {
      ElNotification({
        title: '授权核准成功',
        message: '已向经治医生释放跨院调阅权限，授权策略已永久锚定至 Fabric 联盟链！该医生现在可直接查看病历。',
        type: 'success',
        duration: 6000,
      })
      selectedRequestIds.value = selectedRequestIds.value.filter((i) => i !== id)
      if (activeRequest.value?.id === id) {
        requestDetailVisible.value = false
        activeRequest.value = null
      }
      emit('refresh-pending')
      emit('refresh-auths')
      window.dispatchEvent(new CustomEvent('medtrust:notifications-sync'))
    } else {
      ElMessage.error(res.message || '授权审批失败，请稍后重试')
    }
  } catch (err: unknown) {
    if (!isToastAlreadyShown(err)) ElMessage.error(getApiErrorMessage(err, '授权审批失败'))
  } finally {
    processingId.value = null
  }
}

async function rejectConsent(item: AccessRequest): Promise<void> {
  const id = item.id
  try {
    await ElMessageBox.confirm(
      `确认拒绝 ${item.doctor_name || '该医生'} 的此次病历调阅申请吗？拒绝后该医生将无法查阅对应病历。`,
      '确认拒绝调阅申请',
      { confirmButtonText: '确认拒绝', cancelButtonText: '取消', type: 'warning' },
    )
  } catch {
    return
  }

  processingId.value = id
  try {
    const res = await rejectAccessRequestApi(id)
    if (res.code === 200) {
      ElMessage.info('已驳回该跨院调阅申请')
      selectedRequestIds.value = selectedRequestIds.value.filter((i) => i !== id)
      if (activeRequest.value?.id === id) {
        requestDetailVisible.value = false
        activeRequest.value = null
      }
      emit('refresh-pending')
      window.dispatchEvent(new CustomEvent('medtrust:notifications-sync'))
    } else {
      ElMessage.error(res.message || '驳回操作失败，请稍后重试')
    }
  } catch (err: unknown) {
    if (!isToastAlreadyShown(err)) ElMessage.error(getApiErrorMessage(err, '驳回失败'))
  } finally {
    processingId.value = null
  }
}

async function runBatchApprove(all: boolean): Promise<void> {
  const count = all ? props.pendingRequests.length : selectedRequestIds.value.length
  if (count === 0) {
    if (all) ElMessage.warning('当前暂无待处理的调阅申请')
    return
  }
  try {
    await ElMessageBox.confirm(
      all
        ? `【全部同意确认】您确定要核准当前全部 ${count} 条医生的跨院调阅申请吗？\n系统将自动向所有申请医生释放对应病历调阅权限，并依次固化存证至 Fabric 联盟链分布式账本。`
        : `您确定要批量同意所选的 ${count} 条医生跨院调阅知情申请吗？\n同意后将向对应经治医生释放病历查阅权限，并生成存证交易永久锚定至 Hyperledger Fabric 联盟链。`,
      all ? '批量同意授权确认' : '批量同意知情授权确认',
      {
        confirmButtonText: all ? `确认全部同意 (${count}项)` : `确认同意授权 (${count}项)`,
        cancelButtonText: '取消',
        type: all ? 'info' : 'success',
        confirmButtonClass: all ? undefined : 'el-button--success',
      },
    )
  } catch {
    return
  }

  batchOperating.value = true
  batchActionType.value = all ? 'APPROVE_ALL' : 'APPROVE_SELECTED'
  try {
    const res = await batchApproveAccessRequestsApi(all ? { all: true } : { request_ids: selectedRequestIds.value })
    if (res.code === 200) {
      const ok = res.data?.success_count ?? 0
      const fail = res.data?.failed_count ?? 0
      if (fail > 0) {
        ElNotification({
          title: ok > 0 ? '批量授权部分成功' : '批量授权全部失败',
          message: `成功 ${ok} 条，失败 ${fail} 条${Array.isArray(res.data?.errors) && res.data.errors.length ? `：${res.data.errors[0]}` : ''}`,
          type: ok > 0 ? 'warning' : 'error',
          duration: 7000,
        })
      } else {
        ElNotification({
          title: all ? '批量授权成功' : '批量授权核准成功',
          message: all ? `已全部核准 ${ok} 条调阅申请，全部授权凭据已锚定上链！` : `已成功核准 ${ok} 条调阅申请，授权已锚定至 Fabric 联盟链！`,
          type: 'success',
          duration: 6000,
        })
      }
      selectedRequestIds.value = []
      emit('refresh-pending')
      emit('refresh-auths')
      window.dispatchEvent(new CustomEvent('medtrust:notifications-sync'))
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) ElMessage.error(getApiErrorMessage(err, all ? '批量核准失败' : '批量授权处理失败'))
  } finally {
    batchOperating.value = false
    batchActionType.value = null
  }
}

async function runBatchReject(all: boolean): Promise<void> {
  const count = all ? props.pendingRequests.length : selectedRequestIds.value.length
  if (count === 0) {
    if (all) ElMessage.warning('当前暂无待处理的调阅申请')
    return
  }
  try {
    await ElMessageBox.confirm(
      all
        ? `【全部拒绝确认】您确定要驳回当前全部 ${count} 条跨院调阅申请吗？\n驳回后所有申请医生均无法查阅您的病历。`
        : `您确定要批量驳回所选的 ${count} 条医生跨院调阅申请吗？\n驳回后外院医生将无法获取对应病历的调阅权限。`,
      all ? '批量驳回确认' : '批量驳回申请确认',
      {
        confirmButtonText: all ? `确认全部驳回 (${count}项)` : `确认驳回 (${count}项)`,
        cancelButtonText: '取消',
        type: all ? 'error' : 'warning',
      },
    )
  } catch {
    return
  }

  batchOperating.value = true
  batchActionType.value = all ? 'REJECT_ALL' : 'REJECT_SELECTED'
  try {
    const res = await batchRejectAccessRequestsApi(all ? { all: true } : { request_ids: selectedRequestIds.value })
    if (res.code === 200) {
      const ok = res.data?.success_count ?? 0
      const fail = res.data?.failed_count ?? 0
      if (fail > 0) ElMessage.warning(`${all ? '全部' : '批量'}驳回部分完成：成功 ${ok} 条，失败 ${fail} 条`)
      else ElMessage.info(all ? `已全部驳回 ${ok} 条调阅申请` : `已成功批量驳回 ${ok} 条跨院调阅申请`)
      selectedRequestIds.value = []
      emit('refresh-pending')
      window.dispatchEvent(new CustomEvent('medtrust:notifications-sync'))
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) ElMessage.error(getApiErrorMessage(err, '批量驳回失败'))
  } finally {
    batchOperating.value = false
    batchActionType.value = null
  }
}

const handleBatchApproveSelected = () => runBatchApprove(false)
const handleOneClickApproveAll = () => runBatchApprove(true)
const handleBatchRejectSelected = () => runBatchReject(false)
const handleOneClickRejectAll = () => runBatchReject(true)
</script>

<style scoped src="../AuthManagerView.css"></style>
