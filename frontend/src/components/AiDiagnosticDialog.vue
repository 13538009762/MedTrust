<template>
  <el-dialog
    v-model="visible"
    title="跨院既往病史 SOAP 客观摘要（经治医生复核）"
    width="min(980px, 94vw)"
    class="ai-diagnostic-dialog"
    :close-on-click-modal="false"
    :lock-scroll="false"
    destroy-on-close
    append-to-body
  >
    <!-- 弹窗顶栏：患者档案与授权调阅状态摘要 -->
    <div class="ai-header-strip">
      <div class="patient-brief-box">
        <div class="patient-avatar-circle">
          {{ (patientInfo?.real_name || patientInfo?.username || '患').slice(0, 1) }}
        </div>
        <div class="patient-text-meta">
          <div class="p-name-row">
            <span class="p-name font-bold">{{ patientInfo?.real_name || patientInfo?.username || '就诊患者' }}</span>
            <el-tag size="small" type="primary" effect="plain">
              {{ formatGender(patientInfo?.gender || diagnosticResult?.patient_gender) }} / {{ (patientInfo?.age || diagnosticResult?.patient_age) ? `${patientInfo?.age || diagnosticResult?.patient_age}岁` : '年龄未登记' }}
            </el-tag>
            <span class="p-id-card font-mono text-muted">档案号: {{ patientInfo?.user_no || '—' }}</span>
          </div>
          <div class="p-auth-stats">
            <span class="stat-pill success">
              <el-icon><CircleCheckFilled /></el-icon>
              已授权调阅 <strong>{{ diagnosticResult ? (diagnosticResult.authorized_record_count ?? 0) : (loading ? '...' : '—') }}</strong> 份跨期病历
            </span>
            <span class="stat-pill info">
              <el-icon><Document /></el-icon>
              关联 <strong>{{ diagnosticResult ? (diagnosticResult.total_exam_order_count ?? 0) : (loading ? '...' : '—') }}</strong> 份医技化验单
            </span>
          </div>
        </div>
      </div>

      <div class="engine-badge-box">
        <div class="engine-tag" :class="diagnosticResult?.engine_mode === 'EXTERNAL_API' ? 'llm' : 'knowledge'">
          <el-icon><Cpu /></el-icon>
          <span>{{ diagnosticResult?.engine_mode === 'EXTERNAL_API' ? '外部大模型 API' : 'MedTrust 跨院病历语义提炼引擎' }}</span>
        </div>
        <div class="model-caption font-mono">
          {{ diagnosticResult?.model_name || 'MedTrust-SOAP-Extractor-V2' }}
        </div>
      </div>
    </div>

    <!-- 正在推理中的动态流水线动画 -->
    <div v-if="loading" class="ai-loading-pipeline">
      <div class="pipeline-spinner-ring">
        <el-icon class="is-loading" :size="48" color="#0369a1"><Loading /></el-icon>
      </div>
      <div class="pipeline-title">正在执行跨机构病历授权核验、SOAP 摘要生成与隐匿线索抽取...</div>
      <div class="pipeline-steps-row">
        <div class="step-node" :class="{ done: pipelineStep >= 1, active: pipelineStep === 1 }">
          <div class="step-dot">1</div>
          <span class="step-text">调阅已授权跨期病历档案与化验单</span>
        </div>
        <div class="step-line" :class="{ filled: pipelineStep >= 2 }"></div>
        <div class="step-node" :class="{ done: pipelineStep >= 2, active: pipelineStep === 2 }">
          <div class="step-dot">2</div>
          <span class="step-text">测算发病时间间隔与演化周期</span>
        </div>
        <div class="step-line" :class="{ filled: pipelineStep >= 3 }"></div>
        <div class="step-node" :class="{ done: pipelineStep >= 3, active: pipelineStep === 3 }">
          <div class="step-dot">3</div>
          <span class="step-text">比对既往用药史、抽取隐匿过敏线索</span>
        </div>
        <div class="step-line" :class="{ filled: pipelineStep >= 4 }"></div>
        <div class="step-node" :class="{ done: pipelineStep >= 4, active: pipelineStep === 4 }">
          <div class="step-dot">4</div>
          <span class="step-text">核验授权访问边界并提炼 SOAP 临床摘要</span>
        </div>
      </div>
      <el-button size="small" plain class="mt-4" @click="cancelDiagnosticAnalysis">
        取消本次提取
      </el-button>
    </div>

    <!-- 诊断结果主体展示区 -->
    <div v-else-if="diagnosticResult" class="diagnostic-result-container">
      <!-- DOC-03: 若存在链上防篡改核验异常病历，顶部强制展示红色隔离告警 -->
      <el-alert
        v-if="(diagnosticResult.excluded_tampered_count || 0) > 0"
        type="error"
        :closable="false"
        show-icon
        class="mb-3"
        :title="`安全隔离提示：已自动剔除 ${diagnosticResult.excluded_tampered_count} 份链上篡改异常病历`"
        :description="`以下病历因防篡改核验异常未纳入本次 SOAP 摘要与 AI 推理：${(diagnosticResult.excluded_tampered_records || []).join('、')}。请先在病历详情执行防篡改核验与链上恢复。`"
      />

      <!-- 1. 高信号风险提示条（仅存在真实过敏/高危线索或语义矛盾时呈现） -->
      <div v-if="realCluesCount > 0 || realContradictionsCount > 0" class="risk-signal-strip mb-3">
        <div class="rss-items">
          <div v-if="realCluesCount > 0" class="rss-pill danger">
            <el-icon><WarningFilled /></el-icon>
            <span>检出 <strong>{{ realCluesCount }}</strong> 条隐匿过敏/高危线索</span>
            <button type="button" class="rss-link" @click="activeTab = 'clues'">查看线索</button>
          </div>
          <div v-if="realContradictionsCount > 0" class="rss-pill warning">
            <el-icon><WarningFilled /></el-icon>
            <span>检出 <strong>{{ realContradictionsCount }}</strong> 处跨院陈述矛盾</span>
            <button type="button" class="rss-link" @click="activeTab = 'contradictions'">查看矛盾</button>
          </div>
        </div>
      </div>

      <!-- 2. 综合诊断简述卡片（精简） -->
      <div class="summary-hero-card">
        <div class="shc-header">
          <el-icon :size="17" color="#0369a1"><DocumentChecked /></el-icon>
          <span class="shc-title">跨院病程演进简述</span>
          <el-tag
            size="small"
            :type="(diagnosticResult.excluded_tampered_count || 0) > 0 ? 'danger' : 'success'"
            effect="light"
            class="ml-auto"
          >
            {{ verificationGuardLabel }}
          </el-tag>
        </div>
        <div class="shc-body">
          {{ diagnosticResult.analysis_summary }}
        </div>
      </div>

      <!-- 选项卡导航切换各维度分析 (WP-16: 各 tab 内容拆分至 ai-diagnostic/ 子面板) -->
      <el-tabs v-model="activeTab" class="diagnostic-tabs">
        <el-tab-pane label="SOAP 摘要" name="soap">
          <SoapSummaryPanel :result="diagnosticResult" @adopt-soap="adoptSOAP" />
        </el-tab-pane>

        <el-tab-pane
          :label="`隐匿线索${realCluesCount > 0 ? ` (${realCluesCount})` : ''}`"
          name="clues"
        >
          <HiddenCluesPanel :result="diagnosticResult" />
        </el-tab-pane>

        <el-tab-pane
          :label="`语义矛盾${realContradictionsCount > 0 ? ` (${realContradictionsCount})` : ''}`"
          name="contradictions"
        >
          <ContradictionPanel :result="diagnosticResult" />
        </el-tab-pane>

        <el-tab-pane label="时序演变" name="timeline">
          <TimelineCorrelationPanel
            :result="diagnosticResult"
            :current-symptoms="currentSymptoms"
            :present-illness="presentIllness"
          />
        </el-tab-pane>

        <el-tab-pane label="用药与化验" name="correlation">
          <MedicationCorrelationPanel :result="diagnosticResult" />
        </el-tab-pane>

        <el-tab-pane label="历史处置" name="treatment">
          <TreatmentTracePanel :result="diagnosticResult" @adopt-treatment="adoptTreatment" />
        </el-tab-pane>

        <el-tab-pane label="提示词与配置" name="prompt">
          <PromptConfigPanel :result="diagnosticResult" @copy-prompt="copyPrompt" />
        </el-tab-pane>
      </el-tabs>

      <!-- 底部临床安全防范与决策支持准则卡片 -->
      <div v-if="diagnosticResult.clinical_warnings?.length" class="clinical-warnings-box mt-3">
        <div class="cwb-header">
          <el-icon color="#dc2626"><WarningFilled /></el-icon>
          <span class="font-bold text-danger">经治医生临床安全防范与合规审方准则</span>
        </div>
        <ul class="cwb-list">
          <li v-for="(w, idx) in diagnosticResult.clinical_warnings" :key="idx">
            {{ w }}
          </li>
        </ul>
      </div>
    </div>

    <!-- 请求失败或空态引导（杜绝失败后主体区域一片空白） -->
    <div v-else class="ai-error-fallback">
      <el-result
        :icon="errorMessage ? 'error' : 'info'"
        :title="errorMessage ? '跨院 SOAP 摘要提取失败' : '暂无可展示的跨院汇总结果'"
        :sub-title="errorMessage || '请点击下方按钮重新拉取已授权的跨期历史病历并生成客观摘要'"
      >
        <template #extra>
          <el-button type="primary" :icon="Refresh" @click="runDiagnosticAnalysis">
            重新提取摘要
          </el-button>
        </template>
      </el-result>
    </div>

    <!-- 弹窗底部操作工具栏 -->
    <template #footer>
      <div class="ai-dialog-footer">
        <span class="footer-hint text-muted">
          <el-icon><InfoFilled /></el-icon>
          由语义引擎基于已授权病历自动提炼，可能存在遗漏或偏差；仅作临床参考，最终诊断与处方权归属执业医师
        </span>
        <div class="footer-btn-group">
          <el-button @click="visible = false">关 闭</el-button>
          <el-button
            type="primary"
            plain
            :icon="Refresh"
            :loading="loading"
            @click="runDiagnosticAnalysis"
          >
            重新提取摘要
          </el-button>
          <el-button
            type="success"
            :icon="DocumentCopy"
            :disabled="!diagnosticResult?.soap_summary"
            @click="adoptAllToRecord"
          >
            引用历史摘要至草稿
          </el-button>
        </div>
      </div>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, watch, computed, onUnmounted } from 'vue'
import {
  DocumentChecked, CircleCheckFilled, Document, Cpu, Loading,
  InfoFilled, WarningFilled, Refresh, DocumentCopy
} from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import axios from 'axios'
import { diagnosticAssistApi } from '../api'
import { isErrorToastShown, extractApiErrorMessage } from '@/utils/passwordPolicy'
import { copyTextToClipboard } from '@/utils/clipboardToast'
import SoapSummaryPanel from './ai-diagnostic/SoapSummaryPanel.vue'
import HiddenCluesPanel from './ai-diagnostic/HiddenCluesPanel.vue'
import ContradictionPanel from './ai-diagnostic/ContradictionPanel.vue'
import TimelineCorrelationPanel from './ai-diagnostic/TimelineCorrelationPanel.vue'
import MedicationCorrelationPanel from './ai-diagnostic/MedicationCorrelationPanel.vue'
import TreatmentTracePanel from './ai-diagnostic/TreatmentTracePanel.vue'
import PromptConfigPanel from './ai-diagnostic/PromptConfigPanel.vue'
import type { DiagnosticAssistResult, SOAPSummaryDTO, RecommendedTreatmentPlan } from '@/types/clinical'

const props = defineProps<{
  modelValue: boolean
  patient: Record<string, any> | null | undefined
  currentSymptoms?: string
  presentIllness?: string
  vitalSigns?: string
  departmentName?: string
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
  (e: 'adopt-diagnosis', item: unknown): void
  (e: 'adopt-treatment', plan: RecommendedTreatmentPlan): void
  (e: 'adopt-soap', soap: SOAPSummaryDTO): void
}>()

const visible = computed({
  get: () => props.modelValue,
  set: (val) => emit('update:modelValue', val),
})

const loading = ref(false)
const pipelineStep = ref(1)
const activeTab = ref('soap')
const diagnosticResult = ref<DiagnosticAssistResult | null>(null)
const errorMessage = ref('')
let stepTimer: ReturnType<typeof setInterval> | null = null
let activeAbortController: AbortController | null = null

const patientInfo = computed(() => props.patient || {})

const realCluesCount = computed(() =>
  (diagnosticResult.value?.hidden_allergy_clues || []).filter(
    (c) => !String(c.clue_type || '').includes('正常')
  ).length
)

const realContradictionsCount = computed(() =>
  (diagnosticResult.value?.semantic_contradictions || []).filter(
    (ct) => !String(ct.contradiction_type || '').includes('正常')
  ).length
)

const verificationGuardLabel = computed<string>(() => {
  const raw = diagnosticResult.value?.post_verification_guard
  if (typeof raw === 'string' && raw.trim()) {
    return raw.replace(/\bGo\s*/gi, '').trim()
  }
  return '已通过访问权限后置核验（仅聚合已授权病历）'
})

function cleanupPendingAnalysis() {
  if (stepTimer) {
    clearInterval(stepTimer)
    stepTimer = null
  }
  if (activeAbortController) {
    activeAbortController.abort()
    activeAbortController = null
  }
}

function cancelDiagnosticAnalysis() {
  cleanupPendingAnalysis()
  loading.value = false
  errorMessage.value = '已取消本次跨院摘要提取，可随时点击下方按钮重新拉取'
}

onUnmounted(() => {
  cleanupPendingAnalysis()
})

function formatGender(gender?: string) {
  if (!gender) return '性别未登记'
  const g = String(gender).trim().toUpperCase()
  if (g === 'FEMALE' || g === '女' || g === 'F') return '女'
  if (g === 'MALE' || g === '男' || g === 'M') return '男'
  return gender
}

watch(
  () => props.modelValue,
  (val) => {
    if (val) {
      activeTab.value = 'soap'
      runDiagnosticAnalysis()
    } else {
      cleanupPendingAnalysis()
      loading.value = false
    }
  },
  { immediate: true }
)

async function runDiagnosticAnalysis() {
  if (!props.patient?.id) {
    errorMessage.value = '尚未指定有效的就诊患者，无法执行跨院病历汇总'
    ElMessage.warning('尚未指定有效的就诊患者')
    return
  }

  cleanupPendingAnalysis()
  const controller = new AbortController()
  activeAbortController = controller

  loading.value = true
  pipelineStep.value = 1
  diagnosticResult.value = null
  errorMessage.value = ''

  // 动画流水线定时推进
  stepTimer = setInterval(() => {
    if (pipelineStep.value < 4) {
      pipelineStep.value++
    }
  }, 1200)

  try {
    const res = await diagnosticAssistApi(
      {
        patient_id: props.patient.id,
        current_symptoms: props.currentSymptoms || '',
        present_illness: props.presentIllness || '',
        vital_signs: props.vitalSigns || '',
        department_name: props.departmentName || '全科/综合门诊',
      },
      { signal: controller.signal }
    )

    if (activeAbortController !== controller) return
    if (stepTimer) {
      clearInterval(stepTimer)
      stepTimer = null
    }
    pipelineStep.value = 4

    if (res.code === 200 && res.data) {
      diagnosticResult.value = res.data
    } else {
      errorMessage.value = res?.message || '临床摘要检索返回格式异常，请重试'
      ElMessage.warning(errorMessage.value)
    }
  } catch (err: unknown) {
    const cancelErr = err as { code?: string } | null
    if (axios.isCancel(err) || cancelErr?.code === 'ERR_CANCELED') {
      return
    }
    if (stepTimer) {
      clearInterval(stepTimer)
      stepTimer = null
    }
    console.error('[AI Diagnostic Assist Error]:', err)
    errorMessage.value = extractApiErrorMessage(err, '调用临床线索聚合服务超时或失败，请稍后重试')
    if (!isErrorToastShown(err)) {
      ElMessage.error(errorMessage.value)
    }
  } finally {
    if (activeAbortController === controller) {
      activeAbortController = null
      loading.value = false
    }
  }
}

function adoptSOAP(soap: SOAPSummaryDTO) {
  emit('adopt-soap', soap)
  if (navigator.clipboard && soap) {
    const text = `【S 主诉与既往病史】\n${soap.subjective || ''}\n\n【O 客观检查体征】\n${soap.objective || ''}\n\n【A 各院确诊归纳】\n${soap.assessment || ''}\n\n【P 历史处方用药】\n${soap.plan || ''}`
    navigator.clipboard.writeText(text).catch(() => {})
  }
  ElMessage.success('已采纳跨院 SOAP 摘要至病历草稿并复制到剪贴板')
}

function adoptTreatment(treatment: RecommendedTreatmentPlan) {
  emit('adopt-treatment', treatment)
  ElMessage.success('已引用既往处置摘要供医师核对参考')
}

function adoptAllToRecord() {
  if (!diagnosticResult.value?.soap_summary) {
    ElMessage.warning('暂无有效的 SOAP 摘要可采纳')
    return
  }
  emit('adopt-soap', diagnosticResult.value.soap_summary)
  if (diagnosticResult.value.recommended_treatment) {
    emit('adopt-treatment', diagnosticResult.value.recommended_treatment)
  }
  ElMessage.success('已采纳跨院 SOAP 结构化摘要与既往用药线索至当前病历草稿')
  visible.value = false
}

function copyPrompt() {
  if (!diagnosticResult.value?.raw_prompt) return
  void copyTextToClipboard(diagnosticResult.value.raw_prompt).then((ok) => {
    if (ok) {
      ElMessage.success('已复制 AI 临床推理完整提示词到剪贴板')
    } else {
      ElMessage.warning('当前浏览器不支持自动复制，请手动选择复制')
    }
  })
}
</script>

<style scoped>
.ai-diagnostic-dialog :deep(.el-dialog__body) {
  padding: 12px 20px 20px 20px;
  background: #f8fafc;
}

/* 顶部患者与状态横幅 */
.ai-header-strip {
  background: #ffffff;
  border-radius: 12px;
  padding: 14px 18px;
  border: 1px solid #e2e8f0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 14px;
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.04);
}

.patient-brief-box {
  display: flex;
  align-items: center;
  gap: 14px;
}

.patient-avatar-circle {
  width: 44px;
  height: 44px;
  border-radius: 8px;
  background: #0369a1;
  color: #ffffff;
  font-weight: 700;
  font-size: 18px;
  display: flex;
  align-items: center;
  justify-content: center;
  box-shadow: 0 2px 6px rgba(3, 105, 161, 0.25);
}

.patient-text-meta {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.p-name-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.p-name {
  font-size: 16px;
  color: #1e293b;
}

.p-auth-stats {
  display: flex;
  align-items: center;
  gap: 10px;
}

.stat-pill {
  font-size: 12px;
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  border-radius: 6px;
}

.stat-pill.success {
  background: #ecfdf5;
  color: #047857;
}

.stat-pill.info {
  background: #eff6ff;
  color: #1d4ed8;
}

.engine-badge-box {
  text-align: right;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 4px;
}

.engine-tag {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 4px 10px;
  border-radius: 20px;
  font-size: 12px;
  font-weight: 600;
}

.engine-tag.knowledge {
  background: #f0f9ff;
  color: #0369a1;
  border: 1px solid #bae6fd;
}

.engine-tag.llm {
  background: #ecfdf5;
  color: #047857;
  border: 1px solid #a7f3d0;
}

.model-caption {
  font-size: 12px;
  color: var(--mt-text-muted, #526071);
}

/* 流水线加载动画 */
.ai-loading-pipeline {
  background: #ffffff;
  border-radius: 12px;
  padding: 48px 24px;
  text-align: center;
  border: 1px solid #e2e8f0;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 16px;
}

.pipeline-title {
  font-size: 16px;
  font-weight: 700;
  color: #334155;
}

.pipeline-steps-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 16px;
  max-width: 820px;
  width: 100%;
  justify-content: center;
}

.step-node {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  width: 160px;
}

.step-dot {
  width: 28px;
  height: 28px;
  border-radius: 50%;
  background: #e2e8f0;
  color: var(--mt-text-muted, #526071);
  font-size: 13px;
  font-weight: 700;
  display: flex;
  align-items: center;
  justify-content: center;
  transition: background-color 0.25s ease, color 0.25s ease, box-shadow 0.25s ease;
}

.step-node.active .step-dot {
  background: #0369a1;
  color: #ffffff;
  box-shadow: 0 0 0 4px #e0f2fe;
}

.step-node.done .step-dot {
  background: #0d9488;
  color: #ffffff;
}

.step-text {
  font-size: 12px;
  color: var(--mt-text-muted, #526071);
  text-align: center;
  line-height: 1.35;
}

.step-line {
  flex: 1;
  height: 3px;
  background: #e2e8f0;
  margin-bottom: 22px;
  border-radius: 2px;
  transition: background 0.3s ease;
}

.step-line.filled {
  background: #0d9488;
}

/* 高信号风险提示条 */
.risk-signal-strip {
  margin-bottom: 10px;
}

.rss-items {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.rss-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 11px;
  border-radius: 8px;
  font-size: 12px;
  border: 1px solid transparent;
}

.rss-pill.danger {
  background: #fef2f2;
  border-color: #fecaca;
  color: #991b1b;
}

.rss-pill.warning {
  background: #fffbeb;
  border-color: #fde68a;
  color: #92400e;
}

.rss-link {
  border: none;
  background: transparent;
  padding: 0 2px;
  font-size: 12px;
  font-weight: 700;
  color: inherit;
  text-decoration: underline;
  cursor: pointer;
}

/* 结论横幅 */
.summary-hero-card {
  background: #f0f9ff;
  border: 1px solid #bae6fd;
  border-left: 4px solid #0369a1;
  border-radius: 8px;
  padding: 10px 14px;
  margin-bottom: 10px;
}

.shc-header {
  display: flex;
  align-items: center;
  gap: 7px;
  margin-bottom: 4px;
}

.shc-title {
  font-size: 13px;
  font-weight: 700;
  color: #0369a1;
}

.shc-body {
  font-size: 12.5px;
  line-height: 1.5;
  color: #334155;
}

/* 标签面板通用容器 */
.diagnostic-tabs :deep(.el-tabs__header) {
  margin-bottom: 10px;
}

/* 警告框 */
.clinical-warnings-box {
  background: #fef2f2;
  border: 1px solid #fecaca;
  border-radius: 8px;
  padding: 8px 12px;
}

.cwb-header {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 3px;
  font-size: 12px;
}

.cwb-list {
  margin: 0;
  padding-left: 16px;
  font-size: 11.5px;
  color: #991b1b;
  line-height: 1.45;
}

/* 底部栏 */
.ai-dialog-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.footer-hint {
  font-size: 12px;
  display: flex;
  align-items: center;
  gap: 4px;
}

.footer-btn-group {
  display: flex;
  gap: 10px;
}
</style>
