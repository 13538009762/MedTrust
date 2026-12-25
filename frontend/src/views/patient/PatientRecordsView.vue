<template>
  <div class="page-container">
    <!-- 1. 规范页面顶栏 -->
    <div class="page-header">
      <div class="header-left">
        <div class="title-row">
          <h2 class="page-title">我的电子健康档案</h2>
          <el-tag size="small" type="success" effect="plain" class="page-header-tag">
            区块链全流程存证
          </el-tag>
        </div>
        <p class="page-sub">查看您在联盟链医疗机构建立的所有门诊病历、结构化临床问诊记录、检验报告与影像数据</p>
      </div>
      <div class="header-actions">
        <el-button type="success" plain :icon="Share" @click="openBatchPolicyDialog">
          批量设置共享范围
        </el-button>
        <el-button type="primary" :icon="Key" @click="$router.push('/patient/auth')">
          知情授权管理中心
        </el-button>
      </div>
    </div>

    <!-- 2. 患者自主隐私与数据主权卡片 -->
    <div class="privacy-sovereignty-card mb-4">
      <div class="psc-left">
        <div class="psc-icon-wrap">
          <el-icon :size="22"><CircleCheckFilled /></el-icon>
        </div>
        <div class="psc-content">
          <div class="psc-title-line">
            <span class="psc-title">患者自主数据主权：您对每一份就诊病历均享有 100% 的知情与共享控制权</span>
            <el-tag size="small" type="success" effect="dark" class="psc-badge">Fabric 智能合约存证</el-tag>
          </div>
          <p class="psc-desc">
            系统默认遵循隐私最小化保护原则。若您需要跨院转诊、异地就医或联合会诊，可灵活配置病历共享权限：<strong>全面公开、指定某家医院全体医生或指定单个医生专属调阅</strong>。所有授权策略均实时固化至 Fabric 联盟链分布式账本，支持随时恢复私密受控。
          </p>
        </div>
      </div>
      <div class="psc-right">
        <div
          class="psc-metric cursor-pointer"
          :class="{ 'is-active-metric': scopeFilter === 'ALL' }"
          title="点击查看全部病历"
          @click="scopeFilter = 'ALL'"
        >
          <span class="metric-val">{{ records.length }}</span>
          <span class="metric-lbl">累计病历</span>
        </div>
        <div class="psc-metric-sep"></div>
        <div
          class="psc-metric cursor-pointer"
          :class="{ 'is-active-metric': scopeFilter === 'PUBLIC' }"
          title="点击筛选全网公开病历"
          @click="scopeFilter = scopeFilter === 'PUBLIC' ? 'ALL' : 'PUBLIC'"
        >
          <span class="metric-val text-emerald-600">{{ publicRecordCount }}</span>
          <span class="metric-lbl">全网公开</span>
        </div>
        <div class="psc-metric-sep"></div>
        <div
          class="psc-metric cursor-pointer"
          :class="{ 'is-active-metric': scopeFilter === 'TARGETED' }"
          title="点击筛选定向授权病历"
          @click="scopeFilter = scopeFilter === 'TARGETED' ? 'ALL' : 'TARGETED'"
        >
          <span class="metric-val text-blue-600">{{ targetedRecordCount }}</span>
          <span class="metric-lbl">定向授权</span>
        </div>
      </div>
    </div>

    <!-- 2.5 搜索与筛选工具条 -->
    <div class="patient-filter-bar mb-4 flex items-center gap-2 flex-wrap">
      <el-input
        v-model="searchKeyword"
        placeholder="搜索诊断、症状、医院、医生或病历编号..."
        clearable
        style="width: min(320px, 100%);"
      />
      <el-select v-model="scopeFilter" style="width: 160px;">
        <el-option label="全部共享状态" value="ALL" />
        <el-option label="全网公开" value="PUBLIC" />
        <el-option label="定向授权" value="TARGETED" />
        <el-option label="私密受控" value="PRIVATE" />
      </el-select>
      <el-select v-model="hospitalFilter" clearable placeholder="按就诊医院筛选" style="width: 180px;">
        <el-option v-for="h in hospitalsList" :key="h.id" :label="h.name" :value="h.name" />
      </el-select>
      <el-date-picker
        v-model="dateFilter"
        type="date"
        placeholder="按就诊日期筛选"
        format="YYYY-MM-DD"
        value-format="YYYY-MM-DD"
        clearable
        :editable="false"
        popper-class="patient-record-date-popper"
        style="width: 175px;"
      >
        <template #default="cell">
          <div
            class="el-date-table-cell patient-cal-cell"
            :class="{
              'has-records': getDateRecordCount(cell) > 0,
              'is-selected-cell': cell.isCurrent,
            }"
            :title="getDateRecordCount(cell) > 0 ? `该日有 ${getDateRecordCount(cell)} 条病历记录` : undefined"
          >
            <span class="el-date-table-cell__text">{{ cell.renderText ?? cell.text }}</span>
            <span v-if="getDateRecordCount(cell) > 0" class="patient-cal-dot" aria-hidden="true"></span>
          </div>
        </template>
      </el-date-picker>
      <el-button
        v-if="hasActiveFilters"
        link
        type="primary"
        @click="resetFilters"
      >
        重置筛选
      </el-button>
    </div>

    <!-- 3. 时间线就诊记录列表 -->
    <div class="timeline-wrapper" v-loading="loadingRecords" element-loading-text="正在加载您的电子健康档案...">
      <el-result
        v-if="loadError && !loadingRecords"
        icon="error"
        title="健康档案加载失败"
        :sub-title="loadError"
      >
        <template #extra>
          <el-button type="primary" @click="fetchRecords">重新加载</el-button>
        </template>
      </el-result>
      <el-timeline v-else-if="filteredRecords.length">
        <el-timeline-item
          v-for="rec in filteredRecords"
          :key="rec.id"
          :timestamp="rec.created_at ? rec.created_at.substring(0, 16).replace('T', ' ') : ''"
          placement="top"
          type="primary"
          class="med-timeline-node"
        >
          <div class="record-glass-card">
            <!-- 卡片头部：机构、医生、标签群 -->
            <div class="rg-head">
              <div class="rg-head-left">
                <div class="hosp-pill">
                  <el-icon class="mr-1 text-emerald-600"><OfficeBuilding /></el-icon>
                  <span>{{ rec.hospital_name || '联盟医疗中心' }}</span>
                </div>
                <span class="h-sep">·</span>
                <div class="doc-pill">
                  <el-icon class="mr-1 text-slate-500"><User /></el-icon>
                  <span>接诊医师：{{ formatDoctorName(rec.doctor_name) }}</span>
                </div>
                <el-tag size="small" effect="plain" type="info" class="encounter-type-tag">
                  {{ formatEncounterType(rec.encounter_type) }}
                </el-tag>
              </div>

              <div class="rg-head-right">
                <!-- 访问权公开状态徽章 -->
                <el-tag
                  v-if="rec.sharing_scope === 'ALL_DOCTORS'"
                  size="small"
                  type="success"
                  effect="light"
                  class="scope-badge"
                >
                  <el-icon class="mr-1"><Share /></el-icon>
                  全体医生可见
                </el-tag>
                <el-tag
                  v-else-if="rec.sharing_scope === 'HOSPITAL'"
                  size="small"
                  type="primary"
                  effect="light"
                  class="scope-badge"
                >
                  <el-icon class="mr-1"><OfficeBuilding /></el-icon>
                  {{ rec.sharing_summary || (rec.active_auth_target_name ? `仅限【${rec.active_auth_target_name}】` : '指定医院可见') }}
                </el-tag>
                <el-tag
                  v-else-if="rec.sharing_scope === 'DOCTOR'"
                  size="small"
                  type="warning"
                  effect="light"
                  class="scope-badge"
                >
                  <el-icon class="mr-1"><User /></el-icon>
                  {{ rec.sharing_summary || (rec.active_auth_target_name ? `仅限【${rec.active_auth_target_name} 医生】` : '指定医生可见') }}
                </el-tag>
                <el-tag
                  v-else-if="rec.sharing_scope === 'AUTHORIZED'"
                  size="small"
                  type="primary"
                  effect="light"
                  class="scope-badge"
                >
                  <el-icon class="mr-1"><Check /></el-icon>
                  {{ rec.sharing_summary || '已定向授权' }}
                </el-tag>
                <el-tag
                  v-else
                  size="small"
                  type="info"
                  effect="plain"
                  class="scope-badge"
                >
                  <el-icon class="mr-1"><Lock /></el-icon>
                  私密受控 (需授权)
                </el-tag>

                <!-- 防篡改核验 (PAT-09 三态) -->
                <ChainVerifyBadge v-if="rec.is_tampered" status="tampered" label="存在篡改风险" />
                <ChainVerifyBadge v-else-if="rec.verified" status="verified" label="链上核验通过" />
                <ChainVerifyBadge v-else status="pending" label="待核验/同步中" />

                <!-- 数据类型与区块高度 -->
                <el-tag size="small" class="data-type-pill">{{ formatDataTypeLabel(rec.data_type) }}</el-tag>
                <span v-if="rec.block_height" class="block-pill">
                  <el-icon><Connection /></el-icon>
                  存证区块 #{{ rec.block_height }}
                </span>
              </div>
            </div>

            <!-- 结构化关键信息胶囊卡 -->
            <div v-if="rec.onset_time || rec.symptoms || rec.treatment_plan || rec.vital_signs" class="clinical-structured-capsule">
              <!-- 生命体征指标栏 -->
              <div v-if="rec.vital_signs" class="vitals-row">
                <span class="capsule-label">生命体征：</span>
                <span class="vitals-val">{{ rec.vital_signs }}</span>
              </div>

              <div class="capsule-grid">
                <div class="capsule-item">
                  <span class="capsule-label">发病时间：</span>
                  <span class="capsule-val">{{ rec.onset_time || '接诊前' }}（{{ rec.duration || '急性起病' }}）</span>
                </div>
                <div v-if="rec.etiology" class="capsule-item">
                  <span class="capsule-label">病因与诱因：</span>
                  <span class="etiology-chip">{{ rec.etiology }}</span>
                </div>
              </div>

              <div v-if="rec.symptoms" class="capsule-item full-width">
                <span class="capsule-label">核心临床症状：</span>
                <span class="capsule-val">{{ rec.symptoms }}</span>
              </div>

              <div v-if="rec.treatment_plan" class="capsule-item full-width treatment-plan-row">
                <span class="capsule-label">医生处置建议：</span>
                <span class="plan-text">{{ rec.treatment_plan }}</span>
              </div>
            </div>

            <!-- 诊断结论高亮栏 -->
            <div class="diagnosis-callout">
              <span class="diag-label">病历诊断小结：</span>
              <el-tag
                v-if="hasRealIcdCode(rec.icd_code || getIcdCode(rec.diagnosis))"
                size="small"
                type="primary"
                effect="light"
                class="icd-badge font-mono mr-2"
              >
                ICD-10: {{ rec.icd_code || getIcdCode(rec.diagnosis) }}
              </el-tag>
              <span class="diag-value font-bold">{{ rec.diagnosis || '记录中' }}</span>
            </div>

            <!-- 底栏元数据与权限操作 -->
            <div class="rg-footer">
              <div class="meta-ids">
                <span class="meta-item">
                  <span class="meta-lbl">就诊单号:</span>
                  <code class="meta-code">{{ rec.record_no }}</code>
                </span>
                <span class="meta-dot">|</span>
                <span class="meta-item">
                  <span class="meta-lbl">存证 TxID:</span>
                  <el-tooltip :content="rec.fabric_tx_id || '-'" placement="top">
                    <code class="meta-code tx-hash" @click="copyTxId(rec.fabric_tx_id)">
                      {{ formatTxId(rec.fabric_tx_id) }}
                      <el-icon class="copy-icon"><CopyDocument /></el-icon>
                    </code>
                  </el-tooltip>
                </span>
              </div>

              <div class="meta-actions">
                <el-button
                  size="small"
                  :type="rec.sharing_scope === 'ALL_DOCTORS' ? 'success' : (rec.sharing_scope === 'HOSPITAL' || rec.sharing_scope === 'DOCTOR' || rec.sharing_scope === 'AUTHORIZED' ? 'primary' : 'info')"
                  plain
                  @click="openAccessPolicyDialog(rec)"
                >
                  <el-icon class="mr-1"><Lock /></el-icon>
                  访问权限设置
                  <span v-if="rec.sharing_scope === 'ALL_DOCTORS'" class="policy-active-text">(全网公开)</span>
                  <span v-else-if="rec.sharing_scope === 'HOSPITAL'" class="policy-active-text">(指定医院)</span>
                  <span v-else-if="rec.sharing_scope === 'DOCTOR'" class="policy-active-text">(指定医生)</span>
                </el-button>
                <el-button link type="primary" size="small" @click="viewFullDetail(rec)">
                  查看完整病历卡片
                  <el-icon class="ml-1"><ArrowRight /></el-icon>
                </el-button>
              </div>
            </div>
          </div>
        </el-timeline-item>
      </el-timeline>
      <el-empty v-else-if="!loadingRecords" description="暂无就诊记录" />
    </div>

    <!-- 完整病历详情对话框 -->
    <el-dialog v-model="detailVisible" title="个人就诊病历详情" width="min(760px, 94vw)" :lock-scroll="false">
      <div v-if="selectedRec" class="patient-detail-box">
        <!-- 篡改告警横幅 -->
        <div v-if="selectedRec.is_tampered" class="tamper-warning-box">
          <div class="tw-head">
            <el-icon class="tw-icon"><WarningFilled /></el-icon>
            <span class="tw-title">【安全预警】检测到病历数据完整性校验异常，请联系医疗机构或监管人员核查</span>
          </div>
          <div class="tw-body">
            系统检测到底层数据库中的临床数据与 Fabric 联盟链上不可篡改的存证指纹存在差异。为保障就医用药安全，系统已启用安全保护并阻断异常操作。
          </div>
          <details class="tw-details-collapse mt-3" style="cursor: pointer; font-size: 13px;">
            <summary style="color: #ef4444; font-weight: 600; outline: none; margin-bottom: 8px;">查看区块链存证技术详情</summary>
            <div class="tw-hashes">
              <div class="tw-h-item danger">
                <span class="lbl">数据库当前计算哈希 (Current Hash)：</span>
                <code>{{ selectedRec.current_hash }}</code>
              </div>
              <div class="tw-h-item chain">
                <span class="lbl">区块链不可篡改基准 (Chain Hash)：</span>
                <code>{{ selectedRec.chain_hash }}</code>
              </div>
            </div>
          </details>
        </div>

        <div v-else-if="selectedRec.verified" class="verified-safe-box">
          <el-icon><CircleCheckFilled /></el-icon>
          <span><strong>区块链防篡改校验通过：</strong>该病历所有临床症状、用药方案与影像数据指纹均与 Fabric 联盟链上固化存证 100% 严格一致，数据真实完整，未遭任何篡改。</span>
        </div>
        <div v-else class="verified-safe-box" style="background: #fffbeb; border-color: #fde68a; color: #92400e;">
          <el-icon><Connection /></el-icon>
          <span><strong>链上存证待核验/同步中：</strong>点击下方「立即执行链上防篡改核验」按钮可实时比对本地数据与区块链存证指纹。</span>
        </div>

        <!-- PAT-09: 单份防篡改即时核验卡 -->
        <div class="detail-policy-strip" style="margin-top: 8px;">
          <div class="dps-left">
            <span class="dps-label">链上核验状态：</span>
            <ChainVerifyBadge
              :status="selectedRec.is_tampered ? 'tampered' : (selectedRec.verified ? 'verified' : 'pending')"
              :label="selectedRec.is_tampered ? '检测到篡改风险' : (selectedRec.verified ? '指纹校验一致' : '待核验/同步中')"
            />
            <span v-if="singleVerifyResult" class="text-xs text-slate-600 ml-2">{{ singleVerifyResult.message }}</span>
          </div>
          <el-button size="small" plain :loading="verifyingRecord" @click="runSingleRecordVerify(selectedRec.id)">
            立即执行链上防篡改核验
          </el-button>
        </div>

        <!-- 详情弹窗中的访问权限配置条 -->
        <div class="detail-policy-strip">
          <div class="dps-left">
            <span class="dps-label">当前调阅控制：</span>
            <el-tag
              :type="selectedRec.sharing_scope === 'ALL_DOCTORS' ? 'success' : (selectedRec.sharing_scope === 'HOSPITAL' || selectedRec.sharing_scope === 'DOCTOR' || selectedRec.sharing_scope === 'AUTHORIZED' ? 'primary' : 'info')"
              effect="dark"
              size="default"
            >
              {{ selectedRec.sharing_summary || (selectedRec.sharing_scope === 'ALL_DOCTORS' ? '全体医生可见 (全联盟免审调阅)' : '私密受控 (需知情同意申请)') }}
            </el-tag>
          </div>
          <el-button
            size="small"
            type="primary"
            @click="openAccessPolicyDialog(selectedRec)"
          >
            变更此病历访问权限
          </el-button>
        </div>

        <table class="clinical-structured-table">
          <tbody>
            <tr>
              <th width="140">就诊医疗机构</th>
              <td>{{ selectedRec.hospital_name }}（主治医生：{{ formatDoctorName(selectedRec.doctor_name) }}）</td>
            </tr>
            <tr>
              <th>病历编号与时间</th>
              <td>单号：{{ selectedRec.record_no }} | 就诊时间：{{ selectedRec.created_at ? selectedRec.created_at.substring(0, 16).replace('T', ' ') : '-' }}</td>
            </tr>
            <tr>
              <th>发病与病程</th>
              <td>发病时间：{{ selectedRec.onset_time || '接诊前' }} | 持续周期：{{ selectedRec.duration || '急性发作' }}</td>
            </tr>
            <tr v-if="selectedRec.vital_signs">
              <th>生命体征参数</th>
              <td><strong style="color: #0d9488;">{{ selectedRec.vital_signs }}</strong></td>
            </tr>
            <tr>
              <th>主要临床症状</th>
              <td>{{ selectedRec.symptoms || selectedRec.diagnosis }}</td>
            </tr>
            <tr>
              <th>诱发因素与病因</th>
              <td><div class="cause-box">{{ selectedRec.etiology || '无特殊诱因记录' }}</div></td>
            </tr>
            <tr>
              <th>治疗建议方案</th>
              <td><div class="plan-box">{{ selectedRec.treatment_plan || '遵医嘱随诊' }}</div></td>
            </tr>
            <tr v-if="selectedRec.exam_items || selectedRec.exam_result">
              <th>检查检验报告</th>
              <td>
                <div v-if="selectedRec.exam_items" class="text-xs text-slate-600 mb-1">检查项目：{{ selectedRec.exam_items }}</div>
                <pre v-if="selectedRec.exam_result" class="full-pre">{{ selectedRec.exam_result }}</pre>
                <span v-else class="text-xs text-slate-500">检查报告尚未回传</span>
              </td>
            </tr>
            <tr>
              <th>完整病历小结</th>
              <td><pre class="full-pre">{{ selectedRec.diagnosis }}</pre></td>
            </tr>
            <tr v-if="selectedRec.files && selectedRec.files.length">
              <th>关联附件与影像</th>
              <td>
                <div class="flex flex-col gap-2">
                  <div
                    v-for="file in selectedRec.files"
                    :key="file.id"
                    class="flex items-center justify-between gap-2 px-2 py-1 rounded border border-slate-200 bg-slate-50"
                  >
                    <span class="text-xs text-slate-700 truncate">{{ file.file_name || `附件 #${file.id}` }}</span>
                    <div class="flex items-center gap-1 shrink-0">
                      <el-button size="small" link type="primary" @click="openPatientFile(file)">预览</el-button>
                      <el-button size="small" link type="success" @click="downloadPatientFile(file)">下载</el-button>
                    </div>
                  </div>
                </div>
              </td>
            </tr>
            <tr v-if="detailExamOrders.length">
              <th>检查单进度</th>
              <td>
                <div class="flex flex-col gap-2">
                  <div
                    v-for="ord in detailExamOrders"
                    :key="ord.id"
                    class="px-2 py-1.5 rounded border border-slate-200 bg-slate-50 text-xs"
                  >
                    <div class="flex items-center justify-between gap-2">
                      <strong>{{ ord.exam_items || ord.order_no }}</strong>
                      <el-tag size="small" :type="ord.status === 'COMPLETED' ? 'success' : 'warning'">
                        {{ ord.status === 'COMPLETED' ? '已完成回传' : (ord.status || '待检查') }}
                      </el-tag>
                    </div>
                    <div v-if="ord.result_summary" class="text-slate-600 mt-1">{{ ord.result_summary }}</div>
                  </div>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <template #footer>
        <el-button @click="detailVisible = false">关闭</el-button>
        <el-button
          v-if="selectedRec"
          type="primary"
          plain
          :loading="downloadingPdf"
          @click="downloadPatientRecordPdf(selectedRec)"
        >
          下载电子病历 PDF
        </el-button>
      </template>
    </el-dialog>

    <!-- 单病历访问权限选择弹窗 -->
    <el-dialog
      v-model="policyDialogVisible"
      title="病历访问权限与共享范围配置"
      width="min(650px, 94vw)"
      :lock-scroll="false"
      :close-on-click-modal="false"
    >
      <div v-if="policyTargetRec" class="policy-modal-body">
        <div class="target-rec-summary">
          <div class="trs-row">
            <span class="trs-label">目标病历：</span>
            <code class="trs-code">{{ policyTargetRec.record_no }}</code>
            <el-tag size="small" type="primary" class="ml-2">{{ policyTargetRec.hospital_name }}</el-tag>
          </div>
          <div class="trs-row">
            <span class="trs-label">就诊确诊：</span>
            <strong class="text-emerald-700">{{ policyTargetRec.diagnosis ? policyTargetRec.diagnosis.substring(0, 45) : '临床门诊记录' }}</strong>
          </div>
        </div>

        <el-form label-position="top" class="mt-4">
          <el-form-item label="请选择该病历的访问权开放模式与授权范围：" required>
            <el-radio-group v-model="policyForm.policy_type" class="policy-radio-group">
              <!-- 模式 1：让所有医生都可见 -->
              <div
                class="policy-option-card"
                :class="{ active: policyForm.policy_type === 'ALL_DOCTORS', 'active-all': policyForm.policy_type === 'ALL_DOCTORS' }"
                @click="policyForm.policy_type = 'ALL_DOCTORS'"
              >
                <div class="poc-header">
                  <el-radio value="ALL_DOCTORS">
                    <strong style="font-size: 14.5px; color: #047857;">让所有医生都可见 (全联盟免审直接调阅)</strong>
                  </el-radio>
                  <el-tag size="small" type="success" effect="dark">推荐跨院就医</el-tag>
                </div>
                <p class="poc-desc">
                  向医联体内所有合作医院的执业医生全面开放调阅权限。任何外院医生在门诊随访、跨院转诊或紧急救治时，均可免去发起知情审批流程，直接查阅完整临床诊断、检验报告与影像切片。
                </p>
              </div>

              <!-- 模式 2：指定医疗机构全体成员可见 -->
              <div
                class="policy-option-card"
                :class="{ active: policyForm.policy_type === 'HOSPITAL', 'active-hospital': policyForm.policy_type === 'HOSPITAL' }"
                @click="policyForm.policy_type = 'HOSPITAL'"
              >
                <div class="poc-header">
                  <el-radio value="HOSPITAL">
                    <strong style="font-size: 14.5px; color: #1d4ed8;">指定医疗机构全体成员可见 (按医院定向授权)</strong>
                  </el-radio>
                  <el-tag size="small" type="primary" effect="dark">跨院协同</el-tag>
                </div>
                <p class="poc-desc">
                  仅向选定的某家合作医院全体执业医生开放免审调阅权限，其他医院医生无权直接查看。
                </p>
                <!-- 目标医院下拉选择框 -->
                <div v-if="policyForm.policy_type === 'HOSPITAL'" class="poc-extra-config" @click.stop>
                  <div class="pec-title">
                    <el-icon><OfficeBuilding /></el-icon>
                    <span>请选择授权开放的目标合作医院：</span>
                  </div>
                  <el-select
                    v-model="policyForm.hospital_id"
                    placeholder="请选择或输入搜索目标医院名称"
                    filterable
                    clearable
                    style="width: 100%;"
                  >
                    <el-option
                      v-for="h in hospitalsList"
                      :key="h.id"
                      :label="`${h.name} (${h.level || '三甲'} · ${h.city || '合作机构'})`"
                      :value="h.id"
                    />
                  </el-select>
                </div>
              </div>

              <!-- 模式 3：指定单个医生可见 -->
              <div
                class="policy-option-card"
                :class="{ active: policyForm.policy_type === 'DOCTOR', 'active-doctor': policyForm.policy_type === 'DOCTOR' }"
                @click="policyForm.policy_type = 'DOCTOR'"
              >
                <div class="poc-header">
                  <el-radio value="DOCTOR">
                    <strong style="font-size: 14.5px; color: #6d28d9;">指定单个医生可见 (专家/主管医生精准授权)</strong>
                  </el-radio>
                  <el-tag size="small" type="warning" effect="dark">精准受控</el-tag>
                </div>
                <p class="poc-desc">
                  仅向选定的某一位专家名医或主管医生开放专属调阅权限，其他任何医生均无权直接查阅。
                </p>
                <!-- 目标医生与医院筛选 -->
                <div v-if="policyForm.policy_type === 'DOCTOR'" class="poc-extra-config" @click.stop>
                  <div class="pec-title">
                    <el-icon><User /></el-icon>
                    <span>请选择授权开放的目标医生（支持按医院筛选联动）：</span>
                  </div>
                  <div class="pec-filters">
                    <div class="filter-item">
                      <span class="sub-label">按医院筛选：</span>
                      <el-select
                        v-model="doctorHospFilter"
                        placeholder="全部合作医院"
                        clearable
                        style="width: 100%;"
                      >
                        <el-option
                          v-for="h in hospitalsList"
                          :key="h.id"
                          :label="h.name"
                          :value="h.id"
                        />
                      </el-select>
                    </div>
                    <div class="filter-item">
                      <span class="sub-label">目标医生：</span>
                      <el-select
                        v-model="policyForm.doctor_id"
                        placeholder="选择或输入医生姓名搜索"
                        filterable
                        clearable
                        style="width: 100%;"
                      >
                        <el-option
                          v-for="doc in filteredDoctors"
                          :key="doc.id"
                          :label="`${doc.real_name}【${doc.title || '执业医师'}】· ${doc.hospital_name || ''} · ${doc.department_name || ''}`"
                          :value="doc.id"
                        >
                          <div style="display: flex; justify-content: space-between; align-items: center;">
                            <span>
                              <strong>{{ doc.real_name }}</strong>
                              <el-tag size="small" type="info" class="ml-1">{{ doc.title || '医师' }}</el-tag>
                            </span>
                            <span style="color: #94a3b8; font-size: 12px;">{{ doc.hospital_name }} - {{ doc.department_name }}</span>
                          </div>
                        </el-option>
                      </el-select>
                    </div>
                  </div>
                </div>
              </div>

              <!-- 模式 4：私密受控选项 -->
              <div
                class="policy-option-card"
                :class="{ active: policyForm.policy_type === 'PRIVATE', 'active-private': policyForm.policy_type === 'PRIVATE' }"
                @click="policyForm.policy_type = 'PRIVATE'"
              >
                <div class="poc-header">
                  <el-radio value="PRIVATE">
                    <strong style="font-size: 14.5px; color: #334155;">仅本人与原经治医生可见 (私密受控保护)</strong>
                  </el-radio>
                  <el-tag size="small" type="info">默认隐私保护</el-tag>
                </div>
                <p class="poc-desc">
                  仅限原开具接诊医生及本科室医生可见。其他任何跨机构医生如需查阅，必须通过系统向您发起在线知情同意申请并由您审批同意，或由您提供现场专属密钥。
                </p>
              </div>
            </el-radio-group>
          </el-form-item>

          <el-form-item v-if="policyForm.policy_type !== 'PRIVATE'" label="开放有效期限：">
            <el-select v-model="policyForm.days" style="width: 100%;">
              <el-option label="7 天 (临时跨院就医/单次门诊)" :value="7" />
              <el-option label="30 天 (短期随访评估)" :value="30" />
              <el-option label="90 天 (中期慢病监测)" :value="90" />
              <el-option label="365 天 (1年长期开放，推荐)" :value="365" />
            </el-select>
          </el-form-item>
        </el-form>

        <div class="blockchain-tip-box">
          <el-icon class="mr-1"><Connection /></el-icon>
          <span>提示：点击保存后，授权策略或撤销指令将即刻打包签署并锚定至 Fabric 联盟链分布式账本中，确保合规可溯。</span>
        </div>
      </div>

      <template #footer>
        <div class="dialog-footer">
          <el-button @click="policyDialogVisible = false">取消</el-button>
          <el-button
            type="primary"
            :loading="policySubmitting"
            @click="submitAccessPolicy"
          >
            确认保存并上链存证
          </el-button>
        </div>
      </template>
    </el-dialog>

    <!-- 批量设置全部档案可见性弹窗 -->
    <el-dialog
      v-model="batchDialogVisible"
      title="批量设置健康档案访问权限与共享范围"
      width="650px"
      :lock-scroll="false"
      :close-on-click-modal="false"
    >
      <div class="batch-modal-body">
        <el-alert
          title="此操作将针对您在医联体内归档的全部门诊病历、化验报告与医学影像统一配置共享规则"
          type="warning"
          show-icon
          :closable="false"
          class="mb-3"
        />

        <el-form label-position="top">
          <el-form-item label="请选择全局访问策略与授权范围：" required>
            <el-radio-group v-model="batchForm.policy_type" class="policy-radio-group">
              <div
                class="policy-option-card"
                :class="{ active: batchForm.policy_type === 'ALL_DOCTORS', 'active-all': batchForm.policy_type === 'ALL_DOCTORS' }"
                @click="batchForm.policy_type = 'ALL_DOCTORS'"
              >
                <div class="poc-header">
                  <el-radio value="ALL_DOCTORS">
                    <strong style="font-size: 14.5px; color: #047857;">全部健康档案对所有医生可见 (全联盟免审直接调阅)</strong>
                  </el-radio>
                  <el-tag size="small" type="success" effect="dark">全网公开</el-tag>
                </div>
                <p class="poc-desc">
                  医联体全网所有执业医生均可直接调阅您的全部历史就诊与检查档案，适合多病共患或需要频繁跨院复诊的患者。
                </p>
              </div>

              <div
                class="policy-option-card"
                :class="{ active: batchForm.policy_type === 'HOSPITAL', 'active-hospital': batchForm.policy_type === 'HOSPITAL' }"
                @click="batchForm.policy_type = 'HOSPITAL'"
              >
                <div class="poc-header">
                  <el-radio value="HOSPITAL">
                    <strong style="font-size: 14.5px; color: #1d4ed8;">指定医疗机构全体成员可见 (定向医院公开全部病历)</strong>
                  </el-radio>
                  <el-tag size="small" type="primary" effect="dark">跨院协同</el-tag>
                </div>
                <p class="poc-desc">
                  向选定的某家合作医院全体执业医生开放查阅您的全部历史档案，其他医院医生仍需申请知情同意。
                </p>
                <div v-if="batchForm.policy_type === 'HOSPITAL'" class="poc-extra-config" @click.stop>
                  <div class="pec-title">
                    <el-icon><OfficeBuilding /></el-icon>
                    <span>请选择授权开放的目标合作医院：</span>
                  </div>
                  <el-select
                    v-model="batchForm.hospital_id"
                    placeholder="请选择或输入搜索目标医院名称"
                    filterable
                    clearable
                    style="width: 100%;"
                  >
                    <el-option
                      v-for="h in hospitalsList"
                      :key="h.id"
                      :label="`${h.name} (${h.level || '三甲'} · ${h.city || '合作机构'})`"
                      :value="h.id"
                    />
                  </el-select>
                </div>
              </div>

              <div
                class="policy-option-card"
                :class="{ active: batchForm.policy_type === 'DOCTOR', 'active-doctor': batchForm.policy_type === 'DOCTOR' }"
                @click="batchForm.policy_type = 'DOCTOR'"
              >
                <div class="poc-header">
                  <el-radio value="DOCTOR">
                    <strong style="font-size: 14.5px; color: #6d28d9;">指定单个医生可见 (授权专属专家查阅全部病历)</strong>
                  </el-radio>
                  <el-tag size="small" type="warning" effect="dark">专家托管</el-tag>
                </div>
                <p class="poc-desc">
                  向选定的某位主管医生或名医专家开放您全套历史病历的直接调阅权，便于专家统筹长期诊疗方案。
                </p>
                <div v-if="batchForm.policy_type === 'DOCTOR'" class="poc-extra-config" @click.stop>
                  <div class="pec-title">
                    <el-icon><User /></el-icon>
                    <span>请选择授权开放的医生：</span>
                  </div>
                  <div class="pec-filters">
                    <div class="filter-item">
                      <span class="sub-label">所属医院筛选：</span>
                      <el-select
                        v-model="batchHospFilter"
                        placeholder="全部合作医院"
                        clearable
                        style="width: 100%;"
                      >
                        <el-option
                          v-for="h in hospitalsList"
                          :key="h.id"
                          :label="h.name"
                          :value="h.id"
                        />
                      </el-select>
                    </div>
                    <div class="filter-item">
                      <span class="sub-label">选择目标医生：</span>
                      <el-select
                        v-model="batchForm.doctor_id"
                        placeholder="选择或输入医生姓名搜索"
                        filterable
                        clearable
                        style="width: 100%;"
                      >
                        <el-option
                          v-for="doc in batchFilteredDoctors"
                          :key="doc.id"
                          :label="`${doc.real_name}【${doc.title || '执业医师'}】· ${doc.hospital_name || ''} · ${doc.department_name || ''}`"
                          :value="doc.id"
                        >
                          <div style="display: flex; justify-content: space-between; align-items: center;">
                            <span>
                              <strong>{{ doc.real_name }}</strong>
                              <el-tag size="small" type="info" class="ml-1">{{ doc.title || '医师' }}</el-tag>
                            </span>
                            <span style="color: #94a3b8; font-size: 12px;">{{ doc.hospital_name }} - {{ doc.department_name }}</span>
                          </div>
                        </el-option>
                      </el-select>
                    </div>
                  </div>
                </div>
              </div>

              <div
                class="policy-option-card"
                :class="{ active: batchForm.policy_type === 'PRIVATE', 'active-private': batchForm.policy_type === 'PRIVATE' }"
                @click="batchForm.policy_type = 'PRIVATE'"
              >
                <div class="poc-header">
                  <el-radio value="PRIVATE">
                    <strong style="font-size: 14.5px; color: #334155;">全部档案恢复为私密受控 (关闭全局公开)</strong>
                  </el-radio>
                  <el-tag size="small" type="info">默认隐私保护</el-tag>
                </div>
                <p class="poc-desc">
                  撤销全局公开策略，所有跨院医生查阅均需单独发起知情同意申请。
                </p>
              </div>
            </el-radio-group>
          </el-form-item>

          <el-form-item v-if="batchForm.policy_type !== 'PRIVATE'" label="全局开放有效期限：">
            <el-select v-model="batchForm.days" style="width: 100%;">
              <el-option label="30 天" :value="30" />
              <el-option label="90 天" :value="90" />
              <el-option label="365 天 (1年，推荐)" :value="365" />
            </el-select>
          </el-form-item>

          <el-form-item v-if="batchForm.policy_type !== 'PRIVATE' && lockedRecordCount > 0">
            <div class="w-full p-3 rounded border border-amber-200 bg-amber-50">
              <el-checkbox v-model="batchForm.unlock_private_records">
                <span class="text-sm font-medium text-amber-900">
                  同时解除已单独锁定的 PRIVATE / 专属限制病历（当前受影响 {{ lockedRecordCount }} 份）
                </span>
              </el-checkbox>
              <p class="text-xs text-amber-700 mt-1 ml-6">
                默认不勾选：将保留您此前单独设定的隐私锁与专属限制，仅对未单独锁定的病历生效。
              </p>
            </div>
          </el-form-item>
        </el-form>
      </div>

      <template #footer>
        <div class="dialog-footer">
          <el-button @click="batchDialogVisible = false">取消</el-button>
          <el-button
            type="primary"
            :loading="batchSubmitting"
            @click="submitBatchPolicy"
          >
            提交并固化上链
          </el-button>
        </div>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted } from 'vue'
import {
  WarningFilled,
  CircleCheckFilled,
  Share,
  Key,
  OfficeBuilding,
  User,
  Connection,
  Check,
  Lock,
  CopyDocument,
  ArrowRight
} from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox, ElNotification } from 'element-plus'
import ChainVerifyBadge from '@/components/common/ChainVerifyBadge.vue'
import { getIcdCode } from '@/utils/clinicalTemplates'
import { hasRealIcdCode } from '@/utils/tableDisplayHelpers'
import {
  listHospitalsApi,
  listDoctorsApi,
  listRecordsApi,
  getRecordDetailApi,
  setRecordAccessPolicyApi,
  setBatchAccessPolicyApi,
  downloadRecordApi,
  listExamOrdersApi,
  verifyRecordApi
} from '../../api'
import { buildMedicalFileViewUrl, buildMedicalFileDownloadUrl } from '@/utils/secureFileUrl'
import { copyTextToClipboard } from '@/utils/hashFormatters'
import { formatEncounterType } from '@/utils/recordFormatters'

const records = ref<any[]>([])
const loadingRecords = ref(false)
const loadError = ref('')
const searchKeyword = ref('')
const scopeFilter = ref<'ALL' | 'PUBLIC' | 'TARGETED' | 'PRIVATE'>('ALL')
const hospitalFilter = ref('')
const dateFilter = ref('')
const downloadingPdf = ref(false)
const detailVisible = ref(false)
const selectedRec = ref<any>(null)

function extractRecordDateKey(raw?: string): string {
  if (!raw || typeof raw !== 'string') return ''
  const head = raw.trim().slice(0, 10)
  return /^\d{4}-\d{2}-\d{2}$/.test(head) ? head : ''
}

const recordsMatchingOtherFilters = computed(() => {
  return records.value.filter(rec => {
    if (scopeFilter.value === 'PUBLIC' && rec.sharing_scope !== 'ALL_DOCTORS') return false
    if (scopeFilter.value === 'TARGETED' && !['HOSPITAL', 'DOCTOR', 'AUTHORIZED'].includes(rec.sharing_scope)) return false
    if (scopeFilter.value === 'PRIVATE' && ['ALL_DOCTORS', 'HOSPITAL', 'DOCTOR', 'AUTHORIZED'].includes(rec.sharing_scope)) return false
    if (hospitalFilter.value && rec.hospital_name !== hospitalFilter.value) return false
    if (searchKeyword.value.trim()) {
      const kw = searchKeyword.value.trim().toLowerCase()
      const hay = `${rec.record_no || ''} ${rec.diagnosis || ''} ${rec.symptoms || ''} ${rec.hospital_name || ''} ${rec.doctor_name || ''}`.toLowerCase()
      if (!hay.includes(kw)) return false
    }
    return true
  })
})

const recordDateCountMap = computed<Map<string, number>>(() => {
  const map = new Map<string, number>()
  for (const rec of recordsMatchingOtherFilters.value) {
    const key = extractRecordDateKey(rec.created_at)
    if (!key) continue
    map.set(key, (map.get(key) ?? 0) + 1)
  }
  return map
})

interface DatePickerCellSlot {
  dayjs?: { format: (fmt: string) => string }
  text?: number | string
  renderText?: number | string
  type?: string
  isCurrent?: boolean
}

function getDateRecordCount(cell: DatePickerCellSlot): number {
  const key = cell.dayjs?.format('YYYY-MM-DD')
  if (!key) return 0
  return recordDateCountMap.value.get(key) ?? 0
}

const filteredRecords = computed(() => {
  if (!dateFilter.value) return recordsMatchingOtherFilters.value
  return recordsMatchingOtherFilters.value.filter(rec => extractRecordDateKey(rec.created_at) === dateFilter.value)
})

const hasActiveFilters = computed(() =>
  Boolean(searchKeyword.value || scopeFilter.value !== 'ALL' || hospitalFilter.value || dateFilter.value)
)

function resetFilters() {
  searchKeyword.value = ''
  scopeFilter.value = 'ALL'
  hospitalFilter.value = ''
  dateFilter.value = ''
}

function formatDataTypeLabel(dt?: string): string {
  if (dt === 'REPORT') return '检查报告'
  if (dt === 'IMAGE') return '影像记录'
  return '门诊病历'
}

async function downloadPatientRecordPdf(rec: any) {
  if (!rec?.id) return
  downloadingPdf.value = true
  try {
    const res: any = await downloadRecordApi(rec.id)
    const blob = new Blob([res], { type: 'application/pdf;charset=utf-8' })
    const link = document.createElement('a')
    const objectUrl = window.URL.createObjectURL(blob)
    link.href = objectUrl
    link.download = `我的电子病历_${rec.record_no || rec.id}.pdf`
    document.body.appendChild(link)
    link.click()
    document.body.removeChild(link)
    window.setTimeout(() => window.URL.revokeObjectURL(objectUrl), 1000)
    ElMessage.success('电子病历 PDF 下载成功')
  } catch (err: any) {
    if (!err?.__toastShown) {
      ElMessage.error(err?.message || '病历 PDF 下载失败，请稍后重试')
    }
  } finally {
    downloadingPdf.value = false
  }
}

// 统计公开与定向授权数量
const publicRecordCount = computed(() => {
  return records.value.filter(r => r.sharing_scope === 'ALL_DOCTORS').length
})
const targetedRecordCount = computed(() => {
  return records.value.filter(r => r.sharing_scope === 'HOSPITAL' || r.sharing_scope === 'DOCTOR' || r.sharing_scope === 'AUTHORIZED').length
})

// 合作医院与医生列表（供灵活筛选和定向授权）
const hospitalsList = ref<any[]>([])
const doctorsList = ref<any[]>([])
const doctorHospFilter = ref<number | undefined>(undefined)
const batchHospFilter = ref<number | undefined>(undefined)

watch(doctorHospFilter, (hospId) => {
  if (hospId && policyForm.value.doctor_id) {
    const doc = doctorsList.value.find(d => d.id === policyForm.value.doctor_id)
    if (doc && doc.hospital_id !== hospId) {
      policyForm.value.doctor_id = undefined
    }
  }
})

watch(batchHospFilter, (hospId) => {
  if (hospId && batchForm.value.doctor_id) {
    const doc = doctorsList.value.find(d => d.id === batchForm.value.doctor_id)
    if (doc && doc.hospital_id !== hospId) {
      batchForm.value.doctor_id = undefined
    }
  }
})

const filteredDoctors = computed(() => {
  if (!doctorHospFilter.value) {
    return doctorsList.value
  }
  return doctorsList.value.filter(d => d.hospital_id === doctorHospFilter.value)
})

const batchFilteredDoctors = computed(() => {
  if (!batchHospFilter.value) {
    return doctorsList.value
  }
  return doctorsList.value.filter(d => d.hospital_id === batchHospFilter.value)
})

// 单病历访问策略控制
const policyDialogVisible = ref(false)
const policyTargetRec = ref<any>(null)
const policyForm = ref({
  policy_type: 'PRIVATE',
  hospital_id: undefined as number | undefined,
  doctor_id: undefined as number | undefined,
  days: 365,
})
const policySubmitting = ref(false)

// 批量设置访问策略
const batchDialogVisible = ref(false)
const batchForm = ref({
  policy_type: 'PRIVATE',
  hospital_id: undefined as number | undefined,
  doctor_id: undefined as number | undefined,
  days: 365,
  unlock_private_records: false,
})
const batchSubmitting = ref(false)
const detailExamOrders = ref<any[]>([])
const verifyingRecord = ref(false)
const singleVerifyResult = ref<{ ok: boolean; message: string } | null>(null)

const lockedRecordCount = computed(() =>
  records.value.filter((r: any) =>
    r.active_auth_id > 0 &&
    (r.sharing_scope === 'PRIVATE' || (!String(r.sharing_summary || '').includes('(全局)') && !String(r.sharing_summary || '').includes('(全网公开)')))
  ).length
)

async function loadHospitals() {
  try {
    const res: any = await listHospitalsApi()
    if (res.code === 200) {
      hospitalsList.value = Array.isArray(res.data) ? res.data : []
    }
  } catch (err) {
    console.error('加载医疗机构列表失败', err)
  }
}

async function loadDoctors() {
  try {
    const res: any = await listDoctorsApi()
    if (res.code === 200) {
      doctorsList.value = Array.isArray(res.data) ? res.data : []
    }
  } catch (err) {
    console.error('加载医生列表失败', err)
  }
}

async function fetchRecords() {
  loadingRecords.value = true
  loadError.value = ''
  try {
    const res: any = await listRecordsApi()
    if (res.code === 200) {
      const rawList = Array.isArray(res.data) ? res.data : (res.data?.list || [])
      // 如实呈现后端返回的每条就诊记录，禁止使用前端假模板覆盖真实复诊病历内容
      records.value = rawList.map((rec: any) => ({
        ...rec,
        icd_code: rec.icd_code || getIcdCode(rec.diagnosis),
      }))
    } else {
      loadError.value = res?.message || '无法获取就诊记录，请稍后重试'
    }
  } catch (err: any) {
    loadError.value = err?.message || '网络连接异常，暂时无法拉取电子健康档案'
  } finally {
    loadingRecords.value = false
  }
}

onMounted(() => {
  fetchRecords()
  loadHospitals()
  loadDoctors()
})

async function viewFullDetail(rec: any) {
  detailExamOrders.value = []
  singleVerifyResult.value = null
  try {
    const res: any = await getRecordDetailApi(rec.id)
    if (res.code === 200) {
      selectedRec.value = res.data
    } else {
      selectedRec.value = rec
    }
  } catch {
    selectedRec.value = rec
  }
  detailVisible.value = true
  try {
    const ordRes: any = await listExamOrdersApi({ record_id: rec.id })
    if (ordRes?.code === 200 && Array.isArray(ordRes.data)) {
      detailExamOrders.value = ordRes.data
    }
  } catch {
    detailExamOrders.value = []
  }
  if (selectedRec.value?.is_tampered) {
    ElNotification({
      title: '病历真实性预警',
      message: '检测到该病历底层数据与区块链防篡改存证指纹不一致，系统已提示医疗机构复核！',
      type: 'error',
      duration: 8000
    })
  }
}

async function runSingleRecordVerify(recordId: number) {
  verifyingRecord.value = true
  singleVerifyResult.value = null
  try {
    const res: any = await verifyRecordApi(recordId)
    const data = res?.data
    const ok = res?.code === 200 && data && data.is_tampered === false
    if (selectedRec.value && selectedRec.value.id === recordId && data) {
      selectedRec.value.is_tampered = Boolean(data.is_tampered)
      selectedRec.value.verified = !data.is_tampered
      if (data.chain_hash) selectedRec.value.chain_hash = data.chain_hash
      if (data.current_hash) selectedRec.value.current_hash = data.current_hash
    }
    singleVerifyResult.value = {
      ok,
      message: ok ? '即时核验通过，与链上指纹一致' : (data?.message || data?.tamper_reason || res?.message || '检测到完整性异常'),
    }
    if (ok) ElMessage.success('链上防篡改核验通过')
    else ElMessage.error(singleVerifyResult.value.message)
  } catch (err: any) {
    singleVerifyResult.value = { ok: false, message: err?.message || '核验请求失败' }
  } finally {
    verifyingRecord.value = false
  }
}

async function openPatientFile(file: any) {
  try {
    const url = await buildMedicalFileViewUrl(file.id)
    window.open(url, '_blank', 'noopener,noreferrer')
  } catch (err: any) {
    ElMessage.error(err?.message || '无法打开附件预览')
  }
}

async function downloadPatientFile(file: any) {
  try {
    const url = await buildMedicalFileDownloadUrl(file.id)
    const a = document.createElement('a')
    a.href = url
    a.download = file.file_name || `medical_file_${file.id}`
    a.rel = 'noopener noreferrer'
    document.body.appendChild(a)
    a.click()
    document.body.removeChild(a)
  } catch (err: any) {
    ElMessage.error(err?.message || '无法下载附件')
  }
}

function openAccessPolicyDialog(rec: any) {
  policyTargetRec.value = rec
  doctorHospFilter.value = undefined

  let pType = 'PRIVATE'
  let hospId: number | undefined = undefined
  let docId: number | undefined = undefined

  if (rec.active_auth_target_type === 'HOSPITAL' && rec.active_auth_target_id) {
    pType = 'HOSPITAL'
    hospId = rec.active_auth_target_id
  } else if (rec.active_auth_target_type === 'DOCTOR' && rec.active_auth_target_id) {
    pType = 'DOCTOR'
    docId = rec.active_auth_target_id
    const d = doctorsList.value.find((item: any) => item.id === docId)
    if (d && d.hospital_id) {
      doctorHospFilter.value = d.hospital_id
    }
  } else if (rec.sharing_scope === 'ALL_DOCTORS') {
    pType = 'ALL_DOCTORS'
  } else if (rec.sharing_scope === 'PRIVATE') {
    pType = 'PRIVATE'
  }

  policyForm.value = {
    policy_type: pType,
    hospital_id: hospId,
    doctor_id: docId,
    days: 365,
  }
  policyDialogVisible.value = true
}

async function submitAccessPolicy() {
  if (!policyTargetRec.value) return

  let authTargetId = 0
  if (policyForm.value.policy_type === 'HOSPITAL') {
    if (!policyForm.value.hospital_id) {
      ElMessage.warning('请选择要授权的目标合作医院')
      return
    }
    authTargetId = policyForm.value.hospital_id
  } else if (policyForm.value.policy_type === 'DOCTOR') {
    if (!policyForm.value.doctor_id) {
      ElMessage.warning('请选择要授权的目标医生')
      return
    }
    authTargetId = policyForm.value.doctor_id
  }

  policySubmitting.value = true
  try {
    const res: any = await setRecordAccessPolicyApi(policyTargetRec.value.id, {
      policy_type: policyForm.value.policy_type,
      auth_target_id: authTargetId,
      days: policyForm.value.days,
    })
    if (res.code === 200) {
      ElMessage.success(res.message || '访问权限设置成功，区块链存证已生效！')
      policyDialogVisible.value = false
      await fetchRecords()
      if (selectedRec.value && selectedRec.value.id === policyTargetRec.value.id) {
        const refreshed = records.value.find(r => r.id === policyTargetRec.value.id)
        if (refreshed) {
          selectedRec.value = { ...selectedRec.value, ...refreshed }
        } else {
          selectedRec.value.sharing_scope = policyForm.value.policy_type
          selectedRec.value.sharing_summary = ''
        }
      }
    } else {
      ElMessage.error(res.message || '设置失败')
    }
  } catch (err: any) {
    if (!err?.__toastShown) {
      ElMessage.error(err?.message || '网络请求异常，请稍后重试')
    }
  } finally {
    policySubmitting.value = false
  }
}

function openBatchPolicyDialog() {
  batchHospFilter.value = undefined
  batchForm.value = {
    policy_type: 'PRIVATE',
    hospital_id: undefined,
    doctor_id: undefined,
    days: 365,
    unlock_private_records: false,
  }
  batchDialogVisible.value = true
}

async function submitBatchPolicy() {
  let authTargetId = 0
  if (batchForm.value.policy_type === 'HOSPITAL') {
    if (!batchForm.value.hospital_id) {
      ElMessage.warning('请选择要授权的目标合作医院')
      return
    }
    authTargetId = batchForm.value.hospital_id
  } else if (batchForm.value.policy_type === 'DOCTOR') {
    if (!batchForm.value.doctor_id) {
      ElMessage.warning('请选择要授权的目标医生')
      return
    }
    authTargetId = batchForm.value.doctor_id
  }

  if (batchForm.value.policy_type !== 'PRIVATE' && batchForm.value.unlock_private_records && lockedRecordCount.value > 0) {
    try {
      await ElMessageBox.confirm(
        `您已勾选「同时解除已单独锁定的 PRIVATE / 专属限制病历」，这将一并解除 ${lockedRecordCount.value} 份单独锁定病历的隐私保护，使其纳入本次批量策略范围。确认继续吗？`,
        '解除单份隐私锁二次确认',
        {
          confirmButtonText: '确认解除并应用',
          cancelButtonText: '保留锁定并取消',
          type: 'warning',
        }
      )
    } catch {
      return
    }
  } else if (batchForm.value.policy_type === 'ALL_DOCTORS') {
    try {
      await ElMessageBox.confirm(
        `您确定要将名下全部 ${records.value.length} 份电子病历批量设为「全体合作医院医生可见」吗？${lockedRecordCount.value > 0 ? `（当前已单独锁定的 ${lockedRecordCount.value} 份病历将继续保持锁定）` : ''}您后续可随时改回私密受控。`,
        '批量公开全部病历确认',
        {
          confirmButtonText: '确认全部公开',
          cancelButtonText: '取消',
          type: 'warning',
        }
      )
    } catch {
      return
    }
  }

  batchSubmitting.value = true
  try {
    const res: any = await setBatchAccessPolicyApi({
      policy_type: batchForm.value.policy_type,
      auth_target_id: authTargetId,
      days: batchForm.value.days,
      unlock_private_records: batchForm.value.policy_type !== 'PRIVATE' ? batchForm.value.unlock_private_records : false,
    })
    if (res.code === 200) {
      const skipped = Number(res.data?.skipped_private_count || 0)
      const unlocked = Number(res.data?.unlocked_private_count || 0)
      if (unlocked > 0) {
        ElMessage.success(`批量策略已生效，并同步解除 ${unlocked} 份单独锁定病历`)
      } else if (skipped > 0) {
        ElMessage.success(`批量策略已生效，跳过 ${skipped} 份单独锁定病历`)
      } else {
        ElMessage.success(res.message || '批量访问策略已成功更新至联盟链！')
      }
      batchDialogVisible.value = false
      await fetchRecords()
    } else {
      ElMessage.error(res.message || '操作失败')
    }
  } catch (err: any) {
    if (!err?.__toastShown) {
      ElMessage.error(err?.message || '网络请求异常')
    }
  } finally {
    batchSubmitting.value = false
  }
}

// 格式化接诊医师姓名（直接展示纯姓名，不重复拼接职业/称谓后缀）
function formatDoctorName(name?: string) {
  return (name || '').trim() || '未知医师'
}

// 格式化 TxID 缩略展示（确保清除 0x 前缀，展示纯净 Fabric 交易哈希）
function formatTxId(txId?: string) {
  if (!txId) return '-'
  const clean = txId.replace(/^0x/i, '')
  if (clean.length <= 18) return clean
  return `${clean.substring(0, 10)}...${clean.substring(clean.length - 8)}`
}

// 复制 TxID 到剪贴板
function copyTxId(txId?: string) {
  if (!txId) return
  const clean = txId.replace(/^0x/i, '')
  void copyTextToClipboard(clean).then((ok) => {
    if (ok) {
      ElMessage.success('区块链存证 TxID 已复制到剪贴板')
    } else {
      ElMessage.info(`TxID: ${clean}`)
    }
  })
}
</script>

<style scoped src="./PatientRecordsView.css"></style>

<style>
.patient-record-date-popper .el-date-table td {
  height: 38px;
  padding: 2px 0;
}

.patient-record-date-popper .patient-cal-cell {
  position: relative;
  height: 34px;
  display: flex;
  align-items: flex-start;
  justify-content: center;
  padding-top: 2px;
  box-sizing: border-box;
}

.patient-record-date-popper .patient-cal-dot {
  position: absolute;
  bottom: 2px;
  left: 50%;
  transform: translateX(-50%);
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background-color: #1677ff;
  pointer-events: none;
}

.patient-record-date-popper td.prev-month .patient-cal-dot,
.patient-record-date-popper td.next-month .patient-cal-dot {
  opacity: 0.4;
}

.patient-record-date-popper td.current .patient-cal-dot,
.patient-record-date-popper .patient-cal-cell.is-selected-cell .patient-cal-dot {
  background-color: #1677ff;
  box-shadow: 0 0 0 1px #ffffff;
}

.patient-record-date-popper .patient-cal-cell.has-records .el-date-table-cell__text {
  font-weight: 650;
}
</style>
