<template>
  <div class="page-container">
    <div class="page-header">
      <div>
        <h2 class="page-title">患者知情授权与跨院审批中心</h2>
        <p class="page-sub">由患者自主控制个人医疗数据共享，在线审批外院医生门诊知情申请，生效即刻锚定 Fabric 联盟链，支持随时撤销</p>
      </div>
      <el-button type="primary" :icon="Plus" @click="dialogVisible = true">主动创建授权策略</el-button>
    </div>

    <!-- 0. 现场病历即时调阅专属密钥卡片 -->
    <div class="medical-key-banner-card mb-4">
      <div class="mkb-left">
        <div class="mkb-icon-wrap"><el-icon><Key /></el-icon></div>
        <div>
          <div class="mkb-title-row">
            <span class="mkb-title">我的跨院病历现场调阅专属密钥</span>
            <el-tag size="small" type="success" effect="dark">现场即时授权</el-tag>
          </div>
          <p class="mkb-sub">
            在其他医疗机构就诊时，您可直接向主治医生提供此密钥或在医生电脑现场输入，即可立即授权解锁您的健康病历，免去等待在线审批推送。
          </p>
        </div>
      </div>
      <div class="mkb-right">
        <div class="mkb-key-display">
          <span class="mkb-key-label">当前专属密钥：</span>
          <code class="mkb-key-code">{{ auth.user?.has_medical_key ? '已开启加密保护（未保存明文）' : '尚未设置（请点击右侧按钮设置 6 位专属密钥）' }}</code>
        </div>
        <el-button type="success" :icon="Key" size="default" @click="openMedicalKeyDialog">
          {{ auth.user?.has_medical_key ? '修改我的专属密钥' : '设置我的专属密钥' }}
        </el-button>
      </div>
    </div>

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
            <!-- 批量同意选定项 -->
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

            <!-- 批量拒绝选定项 -->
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

            <!-- 批量全部同意 -->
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

            <!-- 批量全部拒绝 -->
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

        <!-- 紧凑型待审批申请列表 (点击行或「查看详情」展开完整审批抽屉) -->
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
                  @change="(val: boolean) => toggleSelectItem(row.id, val)"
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
                <el-select
                  v-model="approveDaysMap[row.id]"
                  size="small"
                  style="width: 82px"
                  placeholder="天数"
                >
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
                <el-button link type="primary" size="small" @click="openRequestDetail(row)">
                  详情
                </el-button>
                <el-button
                  link
                  type="success"
                  size="small"
                  :loading="processingId === row.id"
                  @click="approveConsent(row)"
                >
                  同意
                </el-button>
                <el-button
                  link
                  type="danger"
                  size="small"
                  :loading="processingId === row.id"
                  @click="rejectConsent(row)"
                >
                  拒绝
                </el-button>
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

    <!-- 2. 已生效与历史授权策略存证 -->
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

      <el-table :data="authorizations" v-loading="loading" stripe style="width: 100%">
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
              <el-tag v-if="row.auth_target_type === 'ALL_DOCTORS'" size="small" type="success" effect="dark">
                全体执业医生
              </el-tag>
              <el-tag v-else-if="row.auth_target_type === 'DOCTOR'" size="small" type="primary">
                执业医生
              </el-tag>
              <el-tag v-else-if="row.auth_target_type === 'HOSPITAL'" size="small" type="warning">
                医院机构
              </el-tag>
              <el-tag v-else-if="row.auth_target_type === 'PRIVATE'" size="small" type="info">
                隐私锁定
              </el-tag>
              <el-tag v-else size="small" type="info">
                {{ row.auth_target_type || '未知策略' }}
              </el-tag>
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
            <el-tooltip
              v-if="row.revoke_error && isRevokeAnomaly(row.status)"
              :content="row.revoke_error"
              placement="top"
            >
              <el-tag size="small" :type="authStatusTagType(row)">
                {{ authStatusLabel(row) }}
              </el-tag>
            </el-tooltip>
            <el-tag v-else size="small" :type="authStatusTagType(row)">
              {{ authStatusLabel(row) }}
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

    <!-- 新增数据访问授权策略弹窗 (增强级联筛选与单份指定病历选择) -->
    <el-dialog v-model="dialogVisible" title="新增数据访问授权策略" width="min(620px, 94vw)" :lock-scroll="false" :close-on-click-modal="false" @open="initDialogData" @close="resetAuthDialog">
      <el-form :model="form" label-width="110px">
        <el-form-item label="授权目标类型" required>
          <el-radio-group v-model="form.auth_target_type" size="default" @change="onTargetTypeChange">
            <el-radio-button value="DOCTOR">指定执业医生 (精确至个人 · 推荐)</el-radio-button>
            <el-radio-button value="HOSPITAL">指定医院机构 (全院科室)</el-radio-button>
            <el-radio-button value="ALL_DOCTORS">联盟全体医生 (全网公开)</el-radio-button>
          </el-radio-group>
        </el-form-item>

        <!-- 全联盟医生开放调阅说明提示 -->
        <div v-if="form.auth_target_type === 'ALL_DOCTORS'" class="all-doctors-info-box mb-3">
          <div class="adi-title">全联盟医生开放调阅策略说明</div>
          <div class="adi-desc">
            此策略将向所有入驻联盟链的医疗机构认证执业医生开放直接调阅。外院医生在接诊随访、跨院转诊或应急救治时，无需等待发起审批即可直接查阅，方便异地就医。您可随时在此界面撤销该授权。
          </div>
        </div>

        <!-- 级联选择 1: 筛选医院 (当指定医生或医院时显示) -->
        <el-form-item v-if="form.auth_target_type !== 'ALL_DOCTORS'" label="目标医疗机构" required>
          <el-select
            v-model="selectedHospitalId"
            filterable
            placeholder="请选择医疗机构"
            style="width: 100%;"
            @change="onHospitalChange"
          >
            <el-option
              v-for="h in hospitalsList"
              :key="h.id"
              :label="h.name + (h.code ? ' (' + h.code + ')' : '')"
              :value="h.id"
            />
          </el-select>
        </el-form-item>

        <!-- 级联选择 2: 筛选医生 (当选择DOCTOR时) -->
        <el-form-item v-if="form.auth_target_type === 'DOCTOR'" label="目标执业医生" required>
          <el-select
            v-model="form.auth_target_id"
            placeholder="请在选定医院中选择医生"
            style="width: 100%;"
            :loading="loadingDoctors"
          >
            <el-option
              v-for="doc in filteredDoctors"
              :key="doc.id"
              :label="doc.real_name + ' (' + (doc.department_name || '科室') + ' · ' + (doc.title || '主治医师') + ')'"
              :value="doc.id"
            >
              <div style="display: flex; justify-content: space-between; align-items: center; width: 100%;">
                <span><strong>{{ doc.real_name }}</strong> <small style="color: #64748b;">({{ doc.title || '主治医师' }})</small></span>
                <el-tag size="small" type="info">{{ doc.department_name || '综合门诊' }}</el-tag>
              </div>
            </el-option>
          </el-select>
          <div v-if="filteredDoctors.length === 0 && selectedHospitalId" class="text-xs text-amber-600 mt-1">
            当前选定医院暂无可指派的执业医生
          </div>
        </el-form-item>

        <el-divider style="margin: 14px 0;" />

        <!-- 授权范围 -->
        <el-form-item label="授权数据范围" required>
          <el-radio-group v-model="form.scope_type" size="default" @change="onScopeTypeChange">
            <el-radio value="SINGLE">指定单份就诊病历 (最小必要原则 · 推荐)</el-radio>
            <el-radio value="ALL">全部健康档案 (涵盖全网所有就诊记录)</el-radio>
          </el-radio-group>
        </el-form-item>

        <!-- 指定具体病历选择器 -->
        <el-form-item v-if="form.scope_type === 'SINGLE'" label="选择目标病历" required>
          <el-select
            v-model="form.record_id"
            placeholder="请选择您要授权调阅的具体哪一份病历"
            style="width: 100%;"
            :loading="loadingMyRecords"
          >
            <el-option
              v-for="rec in myRecordsList"
              :key="rec.id"
              :label="'【' + rec.record_no + '】' + (rec.hospital_name || '医疗机构') + ' · ' + rec.diagnosis + ' (' + (rec.created_at ? rec.created_at.substring(0, 10) : '') + ')'"
              :value="rec.id"
            >
              <div style="display: flex; justify-content: space-between; align-items: center; width: 100%;">
                <span>
                  <strong style="color: #0f172a;">{{ rec.record_no }}</strong>
                  <span style="color: #059669; font-weight: bold; margin-left: 8px;">{{ rec.diagnosis }}</span>
                </span>
                <span style="font-size: 11px; color: #64748b;">
                  {{ rec.hospital_name }} · {{ rec.created_at ? rec.created_at.substring(0, 10) : '' }}
                </span>
              </div>
            </el-option>
          </el-select>

          <!-- 选定病历后的卡片概览与红头查看 -->
          <div v-if="selectedRecordInfo" class="selected-record-preview-card mt-2">
            <div class="srp-header">
              <span class="srp-title">选定病历摘要</span>
              <el-button type="primary" link size="small" :icon="View" @click="openSelectedRecordDetail">
                预览完整病历
              </el-button>
            </div>
            <div class="srp-grid">
              <div>就诊编号：<span class="mono bold">{{ selectedRecordInfo.record_no }}</span></div>
              <div>确诊结论：<strong class="text-emerald-700">{{ selectedRecordInfo.diagnosis }}</strong></div>
              <div>就诊医院：{{ selectedRecordInfo.hospital_name }}</div>
              <div>接诊科室：{{ selectedRecordInfo.department_name }}</div>
              <div>接诊医生：{{ selectedRecordInfo.doctor_name }}</div>
              <div>就诊时间：{{ selectedRecordInfo.created_at ? selectedRecordInfo.created_at.substring(0, 16).replace('T', ' ') : '-' }}</div>
            </div>
            <div v-if="selectedRecordInfo.chief_complaint || selectedRecordInfo.symptoms" class="srp-complaint mt-1">
              <strong>患者主诉：</strong>{{ selectedRecordInfo.chief_complaint || selectedRecordInfo.symptoms }}
            </div>
          </div>
          <div v-else-if="myRecordsList.length === 0" class="text-xs text-amber-600 mt-1">
            您当前暂无已归档的历史就诊病历
          </div>
        </el-form-item>

        <!-- 授权有效期 -->
        <el-form-item label="有效期限" required>
          <div style="display: flex; align-items: center; gap: 12px; width: 100%;">
            <el-select v-model="form.days" style="width: 200px;">
              <el-option label="3 天 (急诊随访)" :value="3" />
              <el-option label="7 天 (常规门诊)" :value="7" />
              <el-option label="14 天 (两周疗程)" :value="14" />
              <el-option label="30 天 (慢病管理)" :value="30" />
              <el-option label="90 天 (长程康复)" :value="90" />
              <el-option label="365 天 (年度签约)" :value="365" />
            </el-select>
            <span class="text-xs text-slate-500">到期后系统将自动撤销权限，您也可随时撤销作废</span>
          </div>
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button
          type="primary"
          :loading="submitting"
          :disabled="!isFormValid"
          @click="submitCreate"
        >
          签署并存证上链 (Hyperledger Fabric)
        </el-button>
      </template>
    </el-dialog>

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
              <el-button type="primary" link size="small" @click="goToRecords">
                前往「我的电子健康档案」查看全部记录
              </el-button>
            </div>
          </template>
          <template v-else>
            <div class="req-record-meta-box">
              <div class="rec-code-line">
                <code class="rec-code clickable-rec mono" @click="viewRecordDetail(activeRequest)">{{ activeRequest.record_no || '单份指定就诊病历' }}</code>
                <el-tag v-if="activeRequest.record_hospital_name" size="small" type="primary">
                  {{ activeRequest.record_hospital_name }}
                </el-tag>
                <el-tag v-if="activeRequest.record_department" size="small" type="info">
                  {{ activeRequest.record_department }}
                </el-tag>
                <el-tag v-if="activeRequest.record_created_at" size="small" type="info" effect="plain" class="mono">
                  {{ activeRequest.record_created_at }}
                </el-tag>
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
                  @click="viewRecordDetail(activeRequest)"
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
            <el-select
              v-model="approveDaysMap[activeRequest.id]"
              size="small"
              style="width: 112px"
              placeholder="选择天数"
            >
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
          <el-button
            type="danger"
            plain
            :loading="processingId === activeRequest.id"
            @click="rejectConsent(activeRequest)"
          >
            拒绝调阅
          </el-button>
          <el-button
            type="success"
            :loading="processingId === activeRequest.id"
            @click="approveConsent(activeRequest)"
          >
            同意授权 (立即释放权限并上链)
          </el-button>
        </div>
      </template>
    </el-drawer>

    <!-- 弹窗一：查看申请对应的指定病历详情 -->
    <el-dialog
      v-model="recordDetailVisible"
      title="申请调阅的目标就诊病历详情 (核实无误后再决定授权)"
      width="820px"
      top="4vh"
      :lock-scroll="false"
    >
      <div v-if="viewingRecord" class="detail-body">
        <!-- 篡改与存证核验横幅 -->
        <div v-if="viewingRecord.is_tampered" class="tamper-box danger mb-3">
          <div class="t-head">
            <el-icon><WarningFilled /></el-icon>
            【高危安全警报】检测到该病历数据库数据已被篡改！
          </div>
          <div class="t-desc">
            底层 MySQL 数据哈希与 Fabric 联盟链不可篡改基准不一致！系统已阻断非法使用并记录高危安全审计！
          </div>
        </div>
        <div v-else class="tamper-box safe mb-3">
          <span>
            <el-icon><CircleCheckFilled /></el-icon>
            <strong>区块链防篡改核验通过：</strong>该病历数据指纹与 Hyperledger Fabric 联盟链存证 100% 严格一致，数据真实完整。
          </span>
        </div>

        <div class="detail-meta-grid">
          <div><strong>就诊编号：</strong><span class="mono">{{ viewingRecord.record_no }}</span></div>
          <div><strong>就诊类型：</strong><el-tag size="small">{{ formatEncounterType(viewingRecord.encounter_type) }}</el-tag></div>
          <div><strong>就诊医院：</strong>{{ viewingRecord.hospital_name }}</div>
          <div><strong>就诊科室：</strong>{{ viewingRecord.department_name }}</div>
          <div><strong>经治医生：</strong>{{ viewingRecord.doctor_name }}</div>
          <div><strong>就诊时间：</strong>{{ formatTime(viewingRecord.created_at) }}</div>
        </div>

        <table class="detail-table">
          <tr>
            <th width="140">发病与病程</th>
            <td>发病时间：{{ viewingRecord.onset_time || '接诊前' }} | 持续时间：{{ viewingRecord.duration || '发作性' }}</td>
          </tr>
          <tr>
            <th>生命体征 (O)</th>
            <td><strong :style="{ color: viewingRecord.vital_signs ? '#059669' : '#64748b', fontWeight: viewingRecord.vital_signs ? 600 : 400 }">{{ viewingRecord.vital_signs || '未录入' }}</strong></td>
          </tr>
          <tr>
            <th>患者主诉 (S)</th>
            <td><strong>{{ viewingRecord.chief_complaint || viewingRecord.symptoms }}</strong></td>
          </tr>
          <tr v-if="viewingRecord.present_illness">
            <th>现病史</th>
            <td>{{ viewingRecord.present_illness }}</td>
          </tr>
          <tr v-if="viewingRecord.initial_diagnosis">
            <th>初诊拟定与依据</th>
            <td>
              <div>初步拟诊：{{ viewingRecord.initial_diagnosis }}</div>
              <div v-if="viewingRecord.diagnostic_basis" class="text-xs text-gray-500 mt-1">诊断依据：{{ viewingRecord.diagnostic_basis }}</div>
            </td>
          </tr>
          <tr v-if="viewingRecord.exam_result">
            <th>医技检查报告 (O)</th>
            <td><div class="pre-text">{{ viewingRecord.exam_result }}</div></td>
          </tr>
          <tr>
            <th>最终确诊 (A)</th>
            <td><span class="text-success font-bold" style="color: #16a34a; font-size: 15px;">{{ viewingRecord.diagnosis }}</span></td>
          </tr>
          <tr>
            <th>处置与处方方案 (P)</th>
            <td><div class="pre-text highlight" style="color: #0284c7;">{{ viewingRecord.treatment_plan || '遵医嘱治疗' }}</div></td>
          </tr>
        </table>

        <!-- 临床归档文件卡片与 PDF 查阅 -->
        <div class="archive-files-section mt-3">
          <div class="empty-flex-row" style="background: #f8fafc; border: 1px dashed #cbd5e1; border-radius: 8px; padding: 12px 16px; display: flex; justify-content: space-between; align-items: center;">
            <div class="empty-text">
              <span class="font-medium text-slate-700">国家规范红头临床就诊病历单 (PDF 存证)</span>
              <div class="text-xs text-gray-500">包含完整 SOAP 记录、医技报告与医疗机构区块链防伪公章 (存证大小: {{ formatFileSize(viewingRecord.files?.[0]?.file_size) }})</div>
            </div>
            <div class="btn-grp" style="display: flex; gap: 8px;">
              <el-button type="primary" size="small" :icon="View" @click="openPdfPreview(viewingRecord)">
                在线查阅红头 PDF 病历
              </el-button>
              <el-button type="success" size="small" plain :icon="Download" @click="downloadRecordFile(viewingRecord.id)">
                下载解密凭据
              </el-button>
            </div>
          </div>
        </div>

        <div class="blockchain-evidence-box mt-3" style="background: #f8fafc; padding: 10px 14px; border-radius: 6px; font-size: 12px; color: #475569;">
          <div><strong>Hyperledger Fabric TxID：</strong><span class="mono">{{ viewingRecord.fabric_tx_id }}</span></div>
          <div v-if="viewingRecord.block_height"><strong>存证区块高度：</strong><span class="mono">#{{ viewingRecord.block_height }}</span></div>
        </div>
      </div>
      <template #footer>
        <el-button @click="recordDetailVisible = false">关闭</el-button>
        <el-button type="primary" :icon="View" @click="openPdfPreview(viewingRecord)">
          查看标准红头 PDF
        </el-button>
      </template>
    </el-dialog>

    <!-- 弹窗二：PDF 电子病历规范预览弹窗 -->
    <el-dialog
      v-model="pdfPreviewVisible"
      width="960px"
      top="3vh"
      :lock-scroll="false"
      :close-on-click-modal="false"
      class="pdf-preview-dialog"
    >
      <template #header>
        <div class="pdf-dialog-header">
          <div class="pdf-header-title">
            <el-icon class="pdf-header-icon"><Document /></el-icon>
            <span class="pdf-header-text">临床就诊电子病历归档凭证</span>
            <el-tag size="small" type="primary" effect="plain" class="pdf-header-tag">PDF 规范视图</el-tag>
          </div>
          <div class="pdf-header-actions no-print">
            <el-button
              type="primary"
              size="small"
              :icon="Printer"
              class="pdf-action-btn pdf-btn-print"
              @click="printPdfSheet"
            >
              打印 / 另存为 PDF 文件
            </el-button>
            <el-button
              type="success"
              plain
              size="small"
              :icon="Download"
              class="pdf-action-btn pdf-btn-download"
              @click="downloadRecordFile(previewingRecord.id)"
            >
              下载规范归档 PDF
            </el-button>
            <el-button
              type="warning"
              plain
              size="small"
              :icon="CircleCheckFilled"
              class="pdf-action-btn pdf-btn-verify"
              @click="verifyRecordIntegrity(previewingRecord.id)"
            >
              链上完整性核验
            </el-button>
          </div>
        </div>
      </template>

      <div v-if="previewingRecord" id="emr-print-container" class="emr-sheet-wrapper">
        <!-- 存证规范与安全防护状态栏 -->
        <div class="emr-action-bar no-print">
          <div class="emr-tip-tag">
            <el-tag :type="previewingCertBadge.pdfBannerType" effect="dark">{{ previewingCertBadge.pdfBannerLabel }}</el-tag>
            <el-tag type="info" class="ml-2">国家卫健委《电子病历应用规范》甲级存证标准</el-tag>
          </div>
        </div>

        <!-- 正式红头病历文档纸张 -->
        <div class="emr-sheet-paper">
          <!-- 红头医院名称与标题 -->
          <div class="emr-header">
            <div class="emr-hospital-name">{{ previewingRecord.hospital_name || '医疗机构' }}</div>
            <div class="emr-doc-title">门 诊 / 临 床 就 诊 归 档 记 录 单</div>
            <div class="emr-sub-title">（MedTrust 医疗可信共享联盟·Hyperledger Fabric 区块链存证凭证）</div>
            <div class="emr-red-line"></div>
          </div>

          <!-- 条形码与凭证流水号 -->
          <div class="emr-meta-banner">
            <div class="meta-left">
              <div>就诊编号：<span class="mono bold">{{ previewingRecord.record_no }}</span></div>
              <div>就诊科室：{{ previewingRecord.department_name }}</div>
              <div>就诊类型：{{ formatEncounterType(previewingRecord.encounter_type) }}</div>
            </div>
            <div class="meta-barcode-box">
              <svg class="barcode-svg" :viewBox="`0 0 ${getBarcodeData(previewingRecord.record_no).totalWidth} 34`" height="34" preserveAspectRatio="none">
                <rect
                  v-for="(bar, idx) in getBarcodeData(previewingRecord.record_no).bars"
                  :key="idx"
                  :x="bar.x"
                  y="0"
                  :width="bar.w"
                  height="34"
                  fill="#0f172a"
                />
              </svg>
              <div class="barcode-text mono">{{ previewingRecord.record_no }}</div>
            </div>
          </div>

          <!-- 患者基本人口学信息表 -->
          <table class="emr-patient-table">
            <tr>
              <th width="80">患者姓名</th>
              <td width="140"><strong>{{ previewingRecord.patient_name || auth.user?.real_name || '—' }}</strong></td>
              <th width="80">性别/年龄</th>
              <td width="140">{{ previewingRecord.patient_gender || '未登记' }} / {{ previewingRecord.patient_age ? `${previewingRecord.patient_age}岁` : '未登记' }}</td>
              <th width="80">就诊卡号</th>
              <td><span class="mono">{{ previewingRecord.patient_user_no || auth.user?.user_no || '—' }}</span></td>
            </tr>
            <tr>
              <th>身份证号</th>
              <td><span class="mono">{{ previewingRecord.patient_id_card || '已脱敏保护' }}</span></td>
              <th>就诊时间</th>
              <td>{{ formatTime(previewingRecord.created_at) }}</td>
              <th>联系电话</th>
              <td><span class="mono">{{ previewingRecord.patient_phone || auth.user?.phone || '—' }}</span></td>
            </tr>
          </table>

          <!-- 临床 SOAP 详细内容 -->
          <div class="emr-soap-section">
            <div class="soap-block">
              <div class="soap-title">【S - Subjective 主观病史采集】</div>
              <div class="soap-row"><strong>● 患者主诉：</strong>{{ previewingRecord.chief_complaint || previewingRecord.symptoms }}</div>
              <div class="soap-row"><strong>● 现病史：</strong>{{ previewingRecord.present_illness || '患者因主诉症状就诊，发病过程如上所述。' }}</div>
              <div class="soap-row"><strong>● 发病时间：</strong>{{ formatOnsetTime(previewingRecord.onsetTime || previewingRecord.onset_time) }}<span v-if="previewingRecord.duration">（病程/持续时间：{{ cleanDurationText(previewingRecord.duration) }}）</span></div>
            </div>

            <div class="soap-block">
              <div class="soap-title">【O - Objective 客观检查与测量】</div>
              <div class="soap-row"><strong>● 基础生命体征：</strong><span :class="previewingRecord.vital_signs ? 'vitals-highlight' : 'text-slate-500'">{{ previewingRecord.vital_signs || '未录入（待现场实测）' }}</span></div>
              <div class="soap-row"><strong>● 辅助检查说明：</strong>{{ previewingRecord.need_exam ? (previewingRecord.exam_items || '已开具辅助检查') : '经治医生研判体征典型明确，未开具侵入性检验检查' }}</div>
              <div v-if="previewingRecord.exam_result" class="soap-exam-result-box">
                <div class="soap-exam-head">医技科室回传检查报告明细：</div>
                <pre class="soap-exam-content">{{ previewingRecord.exam_result }}</pre>
                <div v-if="previewingRecord.exam_doctor" class="soap-exam-foot">
                  出具技师/医生：{{ previewingRecord.exam_doctor }} | 时间：{{ previewingRecord.exam_time }}
                </div>
              </div>
            </div>

            <div class="soap-block">
              <div class="soap-title">【A - Assessment 综合评估与确诊】</div>
              <div class="soap-row"><strong>● 临床初步诊断：</strong>{{ previewingRecord.initial_diagnosis || '-' }} <span v-if="previewingRecord.diagnostic_basis" class="text-xs text-gray-500">（依据：{{ previewingRecord.diagnostic_basis }}）</span></div>
              <div class="soap-row final-diagnosis">
                <strong>● 经治医师最终确诊：</strong>
                <span
                  class="font-bold"
                  :style="{ color: previewingRecord.diagnosis ? '#16a34a' : '#64748b', fontSize: '15px' }"
                >{{ previewingRecord.diagnosis || '待经治医师终审确诊' }}</span>
              </div>
              <div class="soap-row">
                <strong>● 病理诱因与机制：</strong>{{ getDisplayEtiology(previewingRecord) }}
              </div>
            </div>

            <div class="soap-block">
              <div class="soap-title">【P - Plan 综合处置与医嘱方案】</div>
              <div class="soap-row plan-box">
                <pre class="soap-plan-content">{{ previewingRecord.treatment_plan || '遵常规临床医嘱随访' }}</pre>
              </div>
            </div>
          </div>

          <!-- 底端医师电子签名与区块链防伪存证图章 -->
          <div class="emr-footer-box">
            <div class="footer-crypto-evidence">
              <div><strong>Hyperledger Fabric TxID：</strong><code class="tx-hash">{{ formatTxId(previewingRecord.fabric_tx_id) }}</code></div>
              <div class="crypto-sub-line">
                <span><strong>联盟链通道：</strong><span class="mono text-purple-700">medicalchannel</span></span>
                <span class="ml-2"><strong>智能合约：</strong><span class="mono text-indigo-700">medical_contract</span></span>
                <span class="ml-2"><strong>区块高度：</strong><span class="mono text-emerald-700 font-bold">{{ previewingRecord.block_height ? `#${previewingRecord.block_height}` : '待同步' }}</span></span>
              </div>
              <div><strong>底层加密算法：</strong><span class="mono text-slate-700">AES-256-GCM (AAD 关联认证数据绑定)</span></div>
              <div v-if="previewingRecord.files && previewingRecord.files.length">
                <strong>IPFS 分布式存证 CID：</strong><code class="mono" style="word-break: break-all;">{{ previewingRecord.files[0].ipfs_cid || '—' }}</code>
              </div>
              <div v-if="previewingRecord.files && previewingRecord.files.length">
                <strong>原始数据 SHA-256 指纹：</strong><code class="mono" style="word-break: break-all;">{{ previewingRecord.files[0].file_hash || '—' }}</code>
              </div>
              <div class="text-xs text-emerald-700 mt-1">本病历经 Hyperledger Fabric 真实存证，数字签名抗抵赖、防篡改</div>
            </div>

            <div class="footer-seal-area">
              <!-- 防伪公章样式 -->
              <div class="emr-stamp">
                <div class="stamp-inner">
                  <div class="stamp-star">*</div>
                  <div class="stamp-text-top">{{ previewingRecord.hospital_name || '医疗机构' }}</div>
                  <div class="stamp-text-center">区块链存证专章</div>
                  <div class="stamp-text-bottom">链上存证核验凭证</div>
                </div>
              </div>

              <!-- 医师签字 -->
              <div class="doctor-signature-box">
                <span class="sig-lbl">经治医师签字：</span>
                <span class="sig-name">{{ previewingRecord.doctor_name }} (印)</span>
                <div class="sig-time text-xs">{{ formatTime(previewingRecord.created_at) }}</div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </el-dialog>

    <!-- 4. 修改跨院病历调阅专属密钥弹窗 -->
    <el-dialog 
      title="修改跨院病历调阅专属密钥" 
      v-model="medicalKeyVisible" 
      width="480px"
      :lock-scroll="false"
      :close-on-click-modal="false"
      @close="resetMedicalKeyForm"
    >
      <el-alert
        title="关于跨院病历调阅专属密钥"
        type="success"
        show-icon
        :closable="false"
        class="mb-3"
        description="当您在外院就医时，主治医生发起跨院调阅时，您可直接向医生提供此专属密钥或现场输入，即可立即授权解锁您的健康病历，无需在线等待推送审批。"
      />

      <el-form :model="medicalKeyForm" label-position="top">
        <el-form-item label="原调阅密钥（首次设置可留空）">
          <el-input 
            v-model="medicalKeyForm.old_key" 
            type="password" 
            placeholder="请输入当前正在使用的原调阅密钥" 
            show-password 
            :prefix-icon="Key"
          />
        </el-form-item>

        <el-form-item label="设置新专属调阅密钥 (建议 6 位数字或口令)" required>
          <el-input 
            v-model="medicalKeyForm.new_key" 
            type="password" 
            placeholder="请输入新的专属调阅密钥（≥6位）" 
            show-password 
            :prefix-icon="Key"
          />
        </el-form-item>

        <el-form-item label="确认新专属调阅密钥" required>
          <el-input 
            v-model="medicalKeyForm.confirm_key" 
            type="password" 
            placeholder="请再次输入新专属密钥进行确认" 
            show-password 
            :prefix-icon="Key"
          />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="medicalKeyVisible = false">取 消</el-button>
        <el-button type="success" :loading="savingMedicalKey" @click="handleSaveMedicalKey">
          确 认 更 改 专 属 密 钥
        </el-button>
      </template>
    </el-dialog>

    <!-- 链上完整性防篡改核验弹窗 (密码学链上背书核验) -->
    <el-dialog
      v-model="integrityDialogVisible"
      title="Hyperledger Fabric 联盟链数据完整性核验报告"
      width="680px"
      top="8vh"
      :lock-scroll="false"
      class="integrity-dialog"
    >
      <div v-loading="verifyingIntegrity" class="integrity-body">
        <div v-if="integrityResult" class="integrity-content">
          <!-- 核心核验结论徽章 -->
          <div class="result-banner" :class="integrityResult.verified ? 'is-verified' : 'is-tampered'">
            <el-icon :size="36" class="mr-3">
              <CircleCheckFilled v-if="integrityResult.verified" />
              <WarningFilled v-else />
            </el-icon>
            <div>
              <div class="banner-title">
                {{ integrityResult.verified ? 'VERIFIED: 数据真实完整 · 链上链下哈希 100% 一致' : 'TAMPERED: 检测到数据已被篡改！' }}
              </div>
              <div class="banner-sub">
                就诊编号：<span class="mono bold">{{ integrityResult.record_no }}</span> | 经治背书：Hyperledger Fabric 2.5
              </div>
            </div>
          </div>

          <!-- 双哈希对比面板 -->
          <div class="hash-compare-grid mt-3">
            <div class="hash-card">
              <div class="hash-card-title">① 数据库实时重算哈希 (CalculatedHash)</div>
              <code class="hash-val">{{ integrityResult.calculated_hash || '-' }}</code>
              <div class="hash-card-desc">对当前数据库全量临床字段进行 SHA-256 实时重算</div>
            </div>
            <div class="hash-card">
              <div class="hash-card-title">② Fabric 账本固化指纹 (BlockchainHash)</div>
              <code class="hash-val">{{ integrityResult.chain_hash || '-' }}</code>
              <div class="hash-card-desc">联盟链智能合约 (medical_contract) 固化的不可篡改原始指纹</div>
            </div>
          </div>

          <!-- 三阶段核验清单 -->
          <div class="verify-stages-box mt-3">
            <div class="stages-header">三阶段全链路可信穿透核验：</div>
            <div v-for="(stage, idx) in (integrityResult.stages || [])" :key="idx" class="stage-item">
              <div class="stage-status">
                <el-icon v-if="stage.passed" color="#10b981"><CircleCheckFilled /></el-icon>
                <el-icon v-else color="#ef4444"><WarningFilled /></el-icon>
              </div>
              <div class="stage-info">
                <div class="stage-name">{{ stage.stage_name }}</div>
                <div class="stage-detail">{{ stage.detail }}</div>
              </div>
            </div>
          </div>

          <!-- 底部区块链元数据 -->
          <div class="chain-meta-card mt-3">
            <div><strong>Fabric TxID：</strong><code class="mono">{{ formatTxId(integrityResult.fabric_tx_id) }}</code></div>
            <div><strong>存证区块高度：</strong><span class="mono">{{ integrityResult.block_height ? `#${integrityResult.block_height}` : '待同步' }}</span> | <strong>通道：</strong><span class="mono">medicalchannel</span> | <strong>合约：</strong><span class="mono">medical_contract</span></div>
            <div><strong>IPFS 密文 CID：</strong><code class="mono">{{ integrityResult.cid || integrityResult.ipfs_cid || '—' }}</code></div>
            <div><strong>加密算法：</strong><span class="mono">AES-256-GCM (AAD 关联认证数据绑定)</span></div>
          </div>
        </div>
      </div>
      <template #footer>
        <el-button @click="integrityDialogVisible = false">关闭报告</el-button>
        <el-button type="success" :icon="Download" @click="downloadRecordFile(integrityResult?.record_id || previewingRecord?.id)">
          下载存证归档 PDF
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import { Plus, View, Download, Printer, WarningFilled, CircleCheckFilled, Key, Check, Close, Select, Delete } from '@element-plus/icons-vue'
import { ElMessage, ElNotification, ElMessageBox } from 'element-plus'
import HashCapsule from '@/components/common/HashCapsule.vue'
import { resolveCertChainBadge } from '@/utils/clinicalSafetyHelpers'
import {
  formatFileSize,
  formatEncounterType,
  formatTime,
  formatTxId,
  cleanClinicalText,
  getRiskScoreText,
  getRiskRulesTooltip,
  cleanDurationText,
  formatOnsetTime,
  getDisplayEtiology,
  getBarcodeData
} from '@/utils/recordFormatters'
import {
  updateMedicalKeyApi,
  listHospitalsApi,
  listDoctorsApi,
  listRecordsApi,
  getRecordDetailApi,
  downloadRecordApi,
  listAuthorizationsApi,
  createAuthorizationApi,
  revokeAuthorizationApi,
  revokeAllAuthorizationsApi,
  retryRevokeApi,
  retryAllFailedRevokesApi,
  listPendingAccessRequestsApi,
  approveAccessRequestApi,
  rejectAccessRequestApi,
  batchApproveAccessRequestsApi,
  batchRejectAccessRequestsApi,
  verifyRecordApi
} from '../../api'
import { useAuthStore } from '../../stores/auth'
import { useSSE } from '../../composables/useSSE'
import { isErrorToastShown } from '@/utils/passwordPolicy'

const router = useRouter()
const auth = useAuthStore()
const authorizations = ref<any[]>([])
const pendingRequests = ref<any[]>([])
const loading = ref(false)
const loadingPending = ref(true)
const pendingLoaded = ref(false)
const dialogVisible = ref(false)
const submitting = ref(false)
const processingId = ref<number | null>(null)

// 批量选择与审批/驳回状态
const selectedRequestIds = ref<number[]>([])
const batchOperating = ref(false)
const batchActionType = ref<'APPROVE_SELECTED' | 'REJECT_SELECTED' | 'APPROVE_ALL' | 'REJECT_ALL' | null>(null)

const isAllSelected = computed(() => {
  if (pendingRequests.value.length === 0) return false
  return pendingRequests.value.every((item: any) => selectedRequestIds.value.includes(item.id))
})

const isIndeterminate = computed(() => {
  return selectedRequestIds.value.length > 0 && !isAllSelected.value
})

function toggleSelectAll(val: any) {
  const checked = Boolean(val)
  if (checked) {
    selectedRequestIds.value = pendingRequests.value.map((item: any) => item.id)
  } else {
    selectedRequestIds.value = []
  }
}

function toggleSelectItem(id: number, val: any) {
  const checked = Boolean(val)
  if (checked) {
    if (!selectedRequestIds.value.includes(id)) {
      selectedRequestIds.value.push(id)
    }
  } else {
    selectedRequestIds.value = selectedRequestIds.value.filter((i) => i !== id)
  }
}

// 详情查看与 PDF 规范预览状态
const requestDetailVisible = ref(false)
const activeRequest = ref<any>(null)

function openRequestDetail(row: any) {
  activeRequest.value = row
  requestDetailVisible.value = true
}

function getPendingRowClassName({ row }: { row: any }) {
  return selectedRequestIds.value.includes(row.id) ? 'pending-row-selected' : 'pending-row-clickable'
}

const recordDetailVisible = ref(false)
const viewingRecord = ref<any>(null)
const loadingDetail = ref(false)

const pdfPreviewVisible = ref(false)
const previewingRecord = ref<any>(null)
const previewingCertBadge = computed(() => resolveCertChainBadge(previewingRecord.value))

// ── 跨院病历调阅专属密钥 ───────────────────
const medicalKeyVisible = ref(false)
const savingMedicalKey = ref(false)
const medicalKeyForm = ref({
  old_key: '',
  new_key: '',
  confirm_key: '',
})

function resetMedicalKeyForm() {
  medicalKeyForm.value = {
    old_key: '',
    new_key: '',
    confirm_key: '',
  }
}

function openMedicalKeyDialog() {
  resetMedicalKeyForm()
  medicalKeyVisible.value = true
}

async function handleSaveMedicalKey() {
  if (!medicalKeyForm.value.new_key.trim()) {
    ElMessage.warning('请输入新的专属调阅密钥')
    return
  }
  if (medicalKeyForm.value.new_key.trim().length < 6) {
    ElMessage.warning('专属调阅密钥长度不能少于 6 位')
    return
  }
  if (medicalKeyForm.value.new_key !== medicalKeyForm.value.confirm_key) {
    ElMessage.warning('两次输入的新专属密钥不一致，请核对')
    return
  }

  savingMedicalKey.value = true
  try {
    const res: any = await updateMedicalKeyApi({
      old_key: medicalKeyForm.value.old_key,
      new_key: medicalKeyForm.value.new_key,
    })
    if (res.code === 200) {
      ElMessage.success(res.message || '病历调阅专属密钥已成功更新！')
      if (auth.user) {
        auth.setUser({ ...auth.user, has_medical_key: true })
      }
      medicalKeyVisible.value = false
    }
  } catch (err: any) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(err?.message || err?.response?.data?.message || '更新调阅密钥失败')
    }
  } finally {
    savingMedicalKey.value = false
  }
}

// 级联医院/医生与病历选择器数据状态
const hospitalsList = ref<any[]>([])
const allDoctorsList = ref<any[]>([])
const myRecordsList = ref<any[]>([])
const selectedHospitalId = ref<number | undefined>(undefined)
const loadingDoctors = ref(false)
const loadingMyRecords = ref(false)

const form = ref({
  auth_target_type: 'DOCTOR' as 'DOCTOR' | 'HOSPITAL' | 'ALL_DOCTORS',
  auth_target_id: undefined as number | undefined,
  scope_type: 'SINGLE' as 'ALL' | 'SINGLE',
  record_id: undefined as number | undefined,
  days: 30,
})

function resetAuthDialog() {
  form.value = {
    auth_target_type: 'DOCTOR',
    auth_target_id: undefined,
    scope_type: 'SINGLE',
    record_id: undefined,
    days: 30,
  }
}

const filteredDoctors = computed(() => {
  if (!selectedHospitalId.value) return allDoctorsList.value
  return allDoctorsList.value.filter((d: any) => d.hospital_id === selectedHospitalId.value)
})

const selectedRecordInfo = computed(() => {
  if (!form.value.record_id) return null
  return myRecordsList.value.find((r: any) => r.id === form.value.record_id) || null
})

const isFormValid = computed(() => {
  if (!form.value.auth_target_type) return false
  if (form.value.auth_target_type === 'ALL_DOCTORS') {
    if (form.value.scope_type === 'SINGLE' && !form.value.record_id) return false
    return true
  }
  if (form.value.auth_target_type === 'DOCTOR' && !form.value.auth_target_id) return false
  if (form.value.auth_target_type === 'HOSPITAL' && !selectedHospitalId.value) return false
  if (form.value.scope_type === 'SINGLE' && !form.value.record_id) return false
  return true
})

function onTargetTypeChange(val: string) {
  if (val === 'ALL_DOCTORS') {
    form.value.auth_target_id = 0
  } else if (val === 'HOSPITAL') {
    form.value.auth_target_id = selectedHospitalId.value
  } else {
    // DOCTOR
    if (filteredDoctors.value.length > 0) {
      form.value.auth_target_id = filteredDoctors.value[0].id
    } else {
      form.value.auth_target_id = undefined
    }
  }
}

function onHospitalChange(hId: number) {
  if (form.value.auth_target_type === 'HOSPITAL') {
    form.value.auth_target_id = hId
  } else {
    const docs = allDoctorsList.value.filter((d: any) => d.hospital_id === hId)
    if (docs.length > 0) {
      form.value.auth_target_id = docs[0].id
    } else {
      form.value.auth_target_id = undefined
    }
  }
}

function onScopeTypeChange(val: string) {
  if (val === 'SINGLE') {
    if (!form.value.record_id && myRecordsList.value.length > 0) {
      form.value.record_id = myRecordsList.value[0].id
    }
  } else {
    form.value.record_id = undefined
  }
}

async function initDialogData() {
  // 先加载医院确立 selectedHospitalId，再并行加载医生与病历，消除级联竞态
  await loadHospitals()
  await Promise.all([loadDoctors(), loadMyRecords()])
}

async function loadHospitals() {
  try {
    const res: any = await listHospitalsApi()
    if (res.code === 200) {
      hospitalsList.value = res.data || []
      if (!selectedHospitalId.value && hospitalsList.value.length > 0) {
        selectedHospitalId.value = hospitalsList.value[0].id
        if (form.value.auth_target_type === 'HOSPITAL') {
          form.value.auth_target_id = hospitalsList.value[0].id
        }
      }
    }
  } catch (err) {
    console.error(err)
  }
}

async function loadDoctors() {
  loadingDoctors.value = true
  try {
    const res: any = await listDoctorsApi()
    if (res.code === 200) {
      allDoctorsList.value = res.data || []
      if (!form.value.auth_target_id && filteredDoctors.value.length > 0) {
        form.value.auth_target_id = filteredDoctors.value[0].id
      }
    }
  } catch (err) {
    console.error(err)
  } finally {
    loadingDoctors.value = false
  }
}

async function loadMyRecords() {
  loadingMyRecords.value = true
  try {
    const res: any = await listRecordsApi()
    if (res.code === 200) {
      myRecordsList.value = res.data || []
      if (form.value.scope_type === 'SINGLE' && !form.value.record_id && myRecordsList.value.length > 0) {
        form.value.record_id = myRecordsList.value[0].id
      }
    }
  } catch (err) {
    console.error(err)
  } finally {
    loadingMyRecords.value = false
  }
}

function openSelectedRecordDetail() {
  if (selectedRecordInfo.value) {
    viewingRecord.value = selectedRecordInfo.value
    recordDetailVisible.value = true
  }
}

const { addEventListener: addSSEListener } = useSSE()
let removeSSEListener: (() => void) | null = null

const approveDaysMap = ref<Record<number, number>>({})

onMounted(() => {
  loadAuths()
  loadPending()

  // 监听实时 SSE 通知：收到医生新的申请或密钥解锁时，无感自动刷新列表
  removeSSEListener = addSSEListener((event) => {
    if (event.type === 'access_request') {
      loadPending()
    } else if (event.type === 'key_unlock' || event.type === 'key_unlock_alert') {
      loadAuths()
    }
  })
})

onUnmounted(() => {
  if (removeSSEListener) {
    removeSSEListener()
    removeSSEListener = null
  }
})

async function loadPending() {
  loadingPending.value = true
  try {
    const res: any = await listPendingAccessRequestsApi()
    if (res.code === 200) {
      pendingRequests.value = res.data || []
      const nextDays: Record<number, number> = { ...approveDaysMap.value }
      for (const item of pendingRequests.value) {
        if (!nextDays[item.id]) {
          const d = Number(item.days)
          nextDays[item.id] = [3, 7, 14, 30].includes(d) ? d : (d > 0 ? Math.min(d, 30) : 7)
        }
      }
      approveDaysMap.value = nextDays
      const currentIds = new Set(pendingRequests.value.map((i: any) => i.id))
      selectedRequestIds.value = selectedRequestIds.value.filter((id) => currentIds.has(id))
      if (activeRequest.value) {
        const refreshed = pendingRequests.value.find((i: any) => i.id === activeRequest.value.id)
        if (refreshed) {
          activeRequest.value = refreshed
        } else {
          requestDetailVisible.value = false
          activeRequest.value = null
        }
      }
    }
  } catch (err) {
    console.error(err)
  } finally {
    loadingPending.value = false
    pendingLoaded.value = true
  }
}

async function loadAuths() {
  loading.value = true
  try {
    const res: any = await listAuthorizationsApi()
    if (res.code === 200) {
      authorizations.value = Array.isArray(res.data) ? res.data : []
    }
  } finally {
    loading.value = false
  }
}

async function approveConsent(item: any) {
  const id = typeof item === 'number' ? item : item.id
  const scopeDesc = item?.scope_type === 'ALL'
    ? '【全部健康档案（含所有历史就诊与检查）】'
    : `病历「${item?.record_no || id}」`
  const doctorDesc = item?.doctor_name
    ? `${item.doctor_name}（${item.doctor_hospital_name || '外院机构'}）`
    : '申请医生'

  try {
    await ElMessageBox.confirm(
      `确认向 ${doctorDesc} 授权查阅您的 ${scopeDesc} 吗？\n同意后权限将立即生效并锚定上链，您可随时在下方列表中撤销。`,
      '确认同意跨院授权',
      {
        confirmButtonText: '确认同意授权',
        cancelButtonText: '再想想',
        type: item?.scope_type === 'ALL' || (item?.risk_score ?? 0) >= 60 ? 'warning' : 'success',
      }
    )
  } catch {
    return
  }

  processingId.value = id
  const selectedDays = approveDaysMap.value[id] ?? (Number(item?.days) || 7)
  try {
    const res: any = await approveAccessRequestApi(id, selectedDays)
    if (res.code === 200) {
      ElNotification({
        title: '授权核准成功',
        message: '已向经治医生释放跨院调阅权限，授权策略已永久锚定至 Fabric 联盟链！该医生现在可直接查看病历。',
        type: 'success',
        duration: 6000
      })
      selectedRequestIds.value = selectedRequestIds.value.filter((i) => i !== id)
      if (activeRequest.value?.id === id) {
        requestDetailVisible.value = false
        activeRequest.value = null
      }
      loadPending()
      loadAuths()
      window.dispatchEvent(new CustomEvent('medtrust:notifications-sync'))
    } else {
      ElMessage.error(res?.message || '授权审批失败，请稍后重试')
    }
  } catch (err: any) {
    if (!err?.__toastShown) {
      ElMessage.error(err?.message || '授权审批失败')
    }
  } finally {
    processingId.value = null
  }
}

async function rejectConsent(item: any) {
  const id = typeof item === 'number' ? item : item.id
  const doctorDesc = item?.doctor_name || '该医生'

  try {
    await ElMessageBox.confirm(
      `确认拒绝 ${doctorDesc} 的此次病历调阅申请吗？拒绝后该医生将无法查阅对应病历。`,
      '确认拒绝调阅申请',
      {
        confirmButtonText: '确认拒绝',
        cancelButtonText: '取消',
        type: 'warning',
      }
    )
  } catch {
    return
  }

  processingId.value = id
  try {
    const res: any = await rejectAccessRequestApi(id)
    if (res.code === 200) {
      ElMessage.info('已驳回该跨院调阅申请')
      selectedRequestIds.value = selectedRequestIds.value.filter((i) => i !== id)
      if (activeRequest.value?.id === id) {
        requestDetailVisible.value = false
        activeRequest.value = null
      }
      loadPending()
      window.dispatchEvent(new CustomEvent('medtrust:notifications-sync'))
    } else {
      ElMessage.error(res?.message || '驳回操作失败，请稍后重试')
    }
  } catch (err: any) {
    if (!err?.__toastShown) {
      ElMessage.error(err?.message || '驳回失败')
    }
  } finally {
    processingId.value = null
  }
}

async function handleBatchApproveSelected() {
  if (selectedRequestIds.value.length === 0) return
  const count = selectedRequestIds.value.length

  try {
    await ElMessageBox.confirm(
      `您确定要批量同意所选的 ${count} 条医生跨院调阅知情申请吗？\n同意后将向对应经治医生释放病历查阅权限，并生成存证交易永久锚定至 Hyperledger Fabric 联盟链。`,
      '批量同意知情授权确认',
      {
        confirmButtonText: `确认同意授权 (${count}项)`,
        cancelButtonText: '取消',
        type: 'success',
        confirmButtonClass: 'el-button--success',
      }
    )
  } catch {
    return
  }

  batchOperating.value = true
  batchActionType.value = 'APPROVE_SELECTED'
  try {
    const res: any = await batchApproveAccessRequestsApi({ request_ids: selectedRequestIds.value })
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
          title: '批量授权核准成功',
          message: `已成功核准 ${ok} 条调阅申请，授权已锚定至 Fabric 联盟链！`,
          type: 'success',
          duration: 6000,
        })
      }
      selectedRequestIds.value = []
      await loadPending()
      await loadAuths()
      window.dispatchEvent(new CustomEvent('medtrust:notifications-sync'))
    }
  } catch (err: any) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(err?.message || err?.response?.data?.message || '批量授权处理失败')
    }
  } finally {
    batchOperating.value = false
    batchActionType.value = null
  }
}

async function handleBatchRejectSelected() {
  if (selectedRequestIds.value.length === 0) return
  const count = selectedRequestIds.value.length

  try {
    await ElMessageBox.confirm(
      `您确定要批量驳回所选的 ${count} 条医生跨院调阅申请吗？\n驳回后外院医生将无法获取对应病历的调阅权限。`,
      '批量驳回申请确认',
      {
        confirmButtonText: `确认驳回 (${count}项)`,
        cancelButtonText: '取消',
        type: 'warning',
      }
    )
  } catch {
    return
  }

  batchOperating.value = true
  batchActionType.value = 'REJECT_SELECTED'
  try {
    const res: any = await batchRejectAccessRequestsApi({ request_ids: selectedRequestIds.value })
    if (res.code === 200) {
      const ok = res.data?.success_count ?? 0
      const fail = res.data?.failed_count ?? 0
      if (fail > 0) {
        ElMessage.warning(`批量驳回部分完成：成功 ${ok} 条，失败 ${fail} 条`)
      } else {
        ElMessage.info(`已成功批量驳回 ${ok} 条跨院调阅申请`)
      }
      selectedRequestIds.value = []
      await loadPending()
      window.dispatchEvent(new CustomEvent('medtrust:notifications-sync'))
    }
  } catch (err: any) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(err?.message || err?.response?.data?.message || '批量驳回失败')
    }
  } finally {
    batchOperating.value = false
    batchActionType.value = null
  }
}

async function handleOneClickApproveAll() {
  const count = pendingRequests.value.length
  if (count === 0) {
    ElMessage.warning('当前暂无待处理的调阅申请')
    return
  }

  try {
    await ElMessageBox.confirm(
      `【全部同意确认】您确定要核准当前全部 ${count} 条医生的跨院调阅申请吗？\n系统将自动向所有申请医生释放对应病历调阅权限，并依次固化存证至 Fabric 联盟链分布式账本。`,
      '批量同意授权确认',
      {
        confirmButtonText: `确认全部同意 (${count}项)`,
        cancelButtonText: '取消',
        type: 'info',
      }
    )
  } catch {
    return
  }

  batchOperating.value = true
  batchActionType.value = 'APPROVE_ALL'
  try {
    const res: any = await batchApproveAccessRequestsApi({ all: true })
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
          title: '批量授权成功',
          message: `已全部核准 ${ok} 条调阅申请，全部授权凭据已锚定上链！`,
          type: 'success',
          duration: 6000,
        })
      }
      selectedRequestIds.value = []
      await loadPending()
      await loadAuths()
      window.dispatchEvent(new CustomEvent('medtrust:notifications-sync'))
    }
  } catch (err: any) {
    ElMessage.error(err?.message || err?.response?.data?.message || '批量核准失败')
  } finally {
    batchOperating.value = false
    batchActionType.value = null
  }
}

async function handleOneClickRejectAll() {
  const count = pendingRequests.value.length
  if (count === 0) {
    ElMessage.warning('当前暂无待处理的调阅申请')
    return
  }

  try {
    await ElMessageBox.confirm(
      `【全部拒绝确认】您确定要驳回当前全部 ${count} 条跨院调阅申请吗？\n驳回后所有申请医生均无法查阅您的病历。`,
      '批量驳回确认',
      {
        confirmButtonText: `确认全部驳回 (${count}项)`,
        cancelButtonText: '取消',
        type: 'error',
      }
    )
  } catch {
    return
  }

  batchOperating.value = true
  batchActionType.value = 'REJECT_ALL'
  try {
    const res: any = await batchRejectAccessRequestsApi({ all: true })
    if (res.code === 200) {
      const ok = res.data?.success_count ?? 0
      const fail = res.data?.failed_count ?? 0
      if (fail > 0) {
        ElMessage.warning(`全部驳回部分完成：成功 ${ok} 条，失败 ${fail} 条`)
      } else {
        ElMessage.info(`已全部驳回 ${ok} 条调阅申请`)
      }
      selectedRequestIds.value = []
      await loadPending()
      window.dispatchEvent(new CustomEvent('medtrust:notifications-sync'))
    }
  } catch (err: any) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(err?.message || err?.response?.data?.message || '批量驳回失败')
    }
  } finally {
    batchOperating.value = false
    batchActionType.value = null
  }
}

async function submitCreate() {
  if (!isFormValid.value) {
    ElMessage.warning('请完整选择授权对象与指定病历')
    return
  }

  let targetId = 0
  if (form.value.auth_target_type === 'HOSPITAL') {
    targetId = selectedHospitalId.value || 0
  } else if (form.value.auth_target_type === 'DOCTOR') {
    targetId = form.value.auth_target_id || 0
  } else {
    targetId = 0
  }

  if (form.value.auth_target_type !== 'ALL_DOCTORS' && !targetId) {
    ElMessage.warning('请选择被授权的医疗机构或执业医生')
    return
  }

  submitting.value = true
  try {
    const days = form.value.days || 30
    const payload: any = {
      auth_target_type: form.value.auth_target_type,
      auth_target_id: targetId,
      scope_type: form.value.scope_type,
      days,
    }
    if (form.value.scope_type === 'SINGLE' && form.value.record_id) {
      payload.record_id = form.value.record_id
    }

    const res: any = await createAuthorizationApi(payload)
    if (res.code === 200) {
      const targetText = form.value.auth_target_type === 'ALL_DOCTORS'
        ? '全联盟全体执业医生 (全网公开)'
        : (form.value.auth_target_type === 'DOCTOR' ? '指定医生' : '指定医院机构')
      ElNotification({
        title: '授权策略建立成功',
        message: `已向【${targetText}】签发智能合约知情授权凭证，Fabric TxID: ${res.data?.fabric_tx_id?.substring(0, 18)}...`,
        type: 'success',
        duration: 6000
      })
      dialogVisible.value = false
      loadAuths()
    }
  } catch (err: any) {
    ElMessage.error(err?.message || '授权创建失败')
  } finally {
    submitting.value = false
  }
}

async function revokeAuth(id: number) {
  try {
    const res: any = await revokeAuthorizationApi(id)
    if (res.code === 200) {
      ElMessage.success('授权已成功撤销')
      loadAuths()
    }
  } catch (err: any) {
    ElMessage.error(err?.message || '撤销失败')
  }
}

const retryingRevokeId = ref<number | null>(null)
const retryingAllRevokes = ref(false)
const revokingAllAuths = ref(false)

function isRevokeAnomaly(status?: string): boolean {
  return status === 'REVOKE_PENDING' || status === 'REVOKE_FAILED' || status === 'NEEDS_RECONCILIATION'
}

function isAuthExpired(row: any): boolean {
  if (row?.status === 'EXPIRED') return true
  if (row?.status === 'ACTIVE' && row?.end_time) {
    const t = new Date(row.end_time).getTime()
    return Number.isFinite(t) && t <= Date.now()
  }
  return false
}

function isAuthEffectivelyActive(row: any): boolean {
  return row?.status === 'ACTIVE' && !isAuthExpired(row)
}

function authStatusTagType(row: any): 'success' | 'info' | 'warning' | 'danger' {
  if (row?.status === 'REVOKE_FAILED' || row?.status === 'NEEDS_RECONCILIATION') return 'danger'
  if (row?.status === 'REVOKE_PENDING' || row?.status === 'REVOKING') return 'warning'
  if (isAuthExpired(row)) return 'info'
  if (row?.status === 'ACTIVE') return 'success'
  return 'danger'
}

function authStatusLabel(row: any): string {
  switch (row?.status) {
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

const hasFailedRevokes = computed(() => authorizations.value.some((a: any) => isRevokeAnomaly(a.status)))
const hasActiveRevokableAuths = computed(() =>
  authorizations.value.some((a: any) => isAuthEffectivelyActive(a) && a.auth_target_type !== 'PRIVATE')
)

async function handleRetryRevoke(id: number) {
  retryingRevokeId.value = id
  try {
    const res: any = await retryRevokeApi(id)
    if (res?.code === 200) {
      ElMessage.success(res?.message || '已重新执行撤销并完成链上同步')
      await loadAuths()
    } else {
      ElMessage.error(res?.message || '重试撤销失败')
    }
  } catch (err: any) {
    ElMessage.error(err?.message || '重试撤销失败')
  } finally {
    retryingRevokeId.value = null
  }
}

async function handleRetryAllFailedRevokes() {
  retryingAllRevokes.value = true
  try {
    const res: any = await retryAllFailedRevokesApi()
    if (res?.code === 200) {
      ElMessage.success(res?.message || '已批量重试全部失败撤销任务')
      await loadAuths()
    } else {
      ElMessage.error(res?.message || '批量重试撤销失败')
    }
  } catch (err: any) {
    ElMessage.error(err?.message || '批量重试撤销失败')
  } finally {
    retryingAllRevokes.value = false
  }
}

async function handleRevokeAllAuths() {
  try {
    await ElMessageBox.confirm(
      '确定要一键撤销当前全部生效中的对外授权（不含单份 PRIVATE 隐私锁）吗？撤销记录将固化上链。',
      '一键撤销全部授权确认',
      {
        confirmButtonText: '确认全部撤销',
        cancelButtonText: '取消',
        type: 'warning',
      }
    )
  } catch {
    return
  }
  revokingAllAuths.value = true
  try {
    const res: any = await revokeAllAuthorizationsApi()
    if (res?.code === 200) {
      ElMessage.success(res?.message || '已全部撤销生效中的对外授权')
      await loadAuths()
    } else {
      ElMessage.error(res?.message || '一键撤销失败')
    }
  } catch (err: any) {
    ElMessage.error(err?.message || '一键撤销失败')
  } finally {
    revokingAllAuths.value = false
  }
}

function goToRecords() {
  router.push('/patient/records')
}

async function viewRecordDetail(item: any) {
  loadingDetail.value = true
  try {
    const recordId = item.record_id
    if (recordId) {
      const res: any = await getRecordDetailApi(recordId)
      if (res.code === 200) {
        viewingRecord.value = res.data
        if (viewingRecord.value?.is_tampered) {
          ElNotification({
            title: '病历数据异常警报',
            message: '检测到该病历底层数据与区块链防篡改存证指纹不一致！',
            type: 'error',
            duration: 8000
          })
        }
      } else {
        viewingRecord.value = {
          record_no: item.record_no,
          diagnosis: item.record_diagnosis,
          department_name: item.record_department,
          hospital_name: item.record_hospital_name,
          encounter_type: item.record_encounter_type,
          created_at: item.record_created_at,
          doctor_name: item.doctor_name,
          is_tampered: false,
        }
      }
    } else {
      viewingRecord.value = {
        record_no: item.request_no,
        diagnosis: item.record_diagnosis || '全部历史健康档案',
        department_name: item.record_department || '临床科室',
        hospital_name: item.record_hospital_name || '综合医院',
        encounter_type: item.record_encounter_type || 'OUTPATIENT',
        created_at: item.created_at,
        doctor_name: item.doctor_name,
        is_tampered: false,
      }
    }
    recordDetailVisible.value = true
  } catch (err) {
    ElMessage.error('获取病历详情失败，请重试')
  } finally {
    loadingDetail.value = false
  }
}

function openPdfPreview(rec: any) {
  previewingRecord.value = rec
  pdfPreviewVisible.value = true
}

function printPdfSheet() {
  document.body.classList.add('printing-emr')
  const cleanup = () => {
    document.body.classList.remove('printing-emr')
    window.removeEventListener('afterprint', cleanup)
  }
  window.addEventListener('afterprint', cleanup)
  try {
    window.print()
  } finally {
    setTimeout(cleanup, 1000)
  }
}

function downloadRecordFile(recordId: number) {
  downloadRecordApi(recordId)
    .then((res: any) => {
      const blob = new Blob([res], { type: 'application/pdf;charset=utf-8' })
      const objectUrl = window.URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = objectUrl
      const rNo = previewingRecord.value?.record_no || viewingRecord.value?.record_no || recordId
      link.download = `临床就诊规范归档凭据_${rNo}.pdf`
      document.body.appendChild(link)
      link.click()
      document.body.removeChild(link)
      setTimeout(() => window.URL.revokeObjectURL(objectUrl), 60_000)
      ElMessage.success('已成功下载解密归档凭据！')
    })
    .catch((err: any) => {
      if (!err?.__toastShown) {
        ElMessage.error(err?.message || '病历归档 PDF 下载失败，请稍后重试')
      }
    })
}

// 链上完整性验真报告弹窗状态
const integrityDialogVisible = ref(false)
const verifyingIntegrity = ref(false)
const integrityResult = ref<any>(null)

async function verifyRecordIntegrity(recordId: number) {
  if (!recordId) return
  verifyingIntegrity.value = true
  integrityResult.value = null
  integrityDialogVisible.value = true
  try {
    const res: any = await verifyRecordApi(recordId)
    if (res.code === 200 && res.data) {
      integrityResult.value = res.data
    } else {
      ElMessage.error(res.message || '核验异常')
    }
  } catch (err: any) {
    ElMessage.error('链上完整性核验失败: ' + (err.message || '网络错误'))
  } finally {
    verifyingIntegrity.value = false
  }
}

</script>

<style scoped src="./AuthManagerView.css"></style>
