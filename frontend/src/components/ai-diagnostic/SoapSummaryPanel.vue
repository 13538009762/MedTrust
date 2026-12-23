<template>
  <div class="soap-panel">
    <!-- 顶部精简工具栏 -->
    <div class="soap-toolbar">
      <div class="toolbar-left">
        <span class="meta-pill neutral">
          授权病历 <strong>{{ result.authorized_record_count ?? soap?.total_record_count ?? 0 }}</strong> 份
        </span>
        <span v-if="mergedCount > 0" class="meta-pill dedup">
          <el-icon><Filter /></el-icon>
          已去重合并 <strong>{{ mergedCount }}</strong> 条同日重复
        </span>
        <div class="mode-switch" role="tablist" aria-label="SOAP 展示模式">
          <button
            type="button"
            class="mode-btn"
            :class="{ active: viewMode === 'structured' }"
            @click="viewMode = 'structured'"
          >
            结构化视图
          </button>
          <button
            type="button"
            class="mode-btn"
            :class="{ active: viewMode === 'text' }"
            @click="viewMode = 'text'"
          >
            纯文本摘要
          </button>
        </div>
      </div>

      <el-button
        type="primary"
        size="small"
        :icon="DocumentCopy"
        :disabled="!soap"
        @click="soap && emit('adopt-soap', soap)"
      >
        引用 SOAP 摘要至草稿
      </el-button>
    </div>

    <!-- 模式 A：结构化四象限临床视图 -->
    <div v-if="viewMode === 'structured'" class="soap-grid">
      <!-- S: 患者主诉与既往病史 -->
      <section class="soap-card s-card">
        <header class="card-head">
          <span class="soap-badge">S</span>
          <div class="head-titles">
            <h4 class="card-title">患者主诉与既往病史</h4>
            <span class="card-sub">Subjective</span>
          </div>
          <span v-if="subjectiveItems.length" class="head-count">
            {{ subjectiveItems.length }} 条轨迹
          </span>
        </header>

        <div class="card-body">
          <div v-if="soap?.current_complaint" class="current-complaint-strip">
            <span class="strip-tag">本次</span>
            <div class="strip-text">
              <strong>{{ soap.current_complaint }}</strong>
              <span v-if="soap.present_illness" class="strip-sub"> · {{ soap.present_illness }}</span>
            </div>
          </div>

          <div v-if="isExternalEngine && soap?.subjective" class="ai-synth-banner">
            <span class="synth-label">AI 精炼</span>
            <span class="synth-text">{{ soap.subjective }}</span>
          </div>

          <template v-if="subjectiveItems.length">
            <ul class="complaint-list">
              <li
                v-for="(item, idx) in visibleSubjectiveItems"
                :key="`${item.visit_date}-${item.hospital_name}-${idx}`"
                class="complaint-row"
              >
                <span class="date-chip font-mono">{{ formatShortDate(item.visit_date) }}</span>
                <div class="complaint-main">
                  <div class="complaint-meta">
                    <span class="hosp-label">{{ item.hospital_name || '本院' }}</span>
                    <span v-if="item.department" class="dept-label">{{ item.department }}</span>
                    <span v-if="(item.repeat_count ?? 1) > 1" class="repeat-pill">×{{ item.repeat_count }}</span>
                  </div>
                  <div class="complaint-text">{{ item.complaint }}</div>
                </div>
              </li>
            </ul>
            <button
              v-if="hiddenSubjectiveCount > 0"
              type="button"
              class="expand-toggle"
              @click="showAllSubjective = !showAllSubjective"
            >
              {{ showAllSubjective ? '收起较早记录' : `展开其余 ${hiddenSubjectiveCount} 条较早记录` }}
            </button>
          </template>

          <div v-else class="fallback-text">
            {{ soap?.subjective || '暂无既往主诉记录' }}
          </div>
        </div>
      </section>

      <!-- O: 跨院客观检查与生命体征 -->
      <section class="soap-card o-card">
        <header class="card-head">
          <span class="soap-badge">O</span>
          <div class="head-titles">
            <h4 class="card-title">跨院客观检查与体征</h4>
            <span class="card-sub">Objective</span>
          </div>
          <span v-if="objectiveFindings.length" class="head-count alert">
            {{ objectiveFindings.length }} 项异常
          </span>
        </header>

        <div class="card-body">
          <div v-if="vitalItems.length" class="vitals-grid">
            <div
              v-for="v in vitalItems"
              :key="v.label"
              class="vital-chip"
              :class="vitalStatusClass(v.status)"
            >
              <span class="vital-label">{{ v.label }}</span>
              <span class="vital-val font-mono">{{ v.value }}</span>
            </div>
          </div>

          <template v-if="objectiveFindings.length">
            <div class="finding-list">
              <div
                v-for="(f, idx) in objectiveFindings"
                :key="`${f.item_name}-${idx}`"
                class="finding-card"
                :class="f.status === 'WARNING' ? 'is-warning' : 'is-abnormal'"
              >
                <div class="finding-head">
                  <span class="finding-name">{{ f.item_name }}</span>
                  <el-tag
                    size="small"
                    :type="f.status === 'WARNING' ? 'warning' : 'danger'"
                    effect="light"
                  >
                    {{ f.status === 'WARNING' ? '提示' : '异常' }}
                  </el-tag>
                </div>
                <div class="finding-conclusion">{{ f.conclusion }}</div>
                <template v-if="f.detail && f.detail !== f.conclusion">
                  <button
                    type="button"
                    class="detail-toggle"
                    @click="toggleFindingDetail(idx)"
                  >
                    {{ expandedFindings[idx] ? '收起详细数值 ▴' : '查看详细数值 ▾' }}
                  </button>
                  <pre v-if="expandedFindings[idx]" class="finding-detail font-mono">{{ f.detail }}</pre>
                </template>
              </div>
            </div>
            <div v-if="normalExamCount > 0" class="normal-summary-row">
              <span class="normal-dot">✓</span>
              另有 {{ normalExamCount }} 项既往常规检查结果正常
            </div>
          </template>

          <div v-else-if="hasStructuredObjective" class="normal-empty-card">
            <span class="normal-dot">✓</span>
            <span>
              {{ normalExamCount > 0
                ? `既往 ${normalExamCount} 项检查未见异常或危急值记录`
                : '本次授权调阅范围内未见异常检验/检查记录' }}
            </span>
          </div>

          <div v-else class="fallback-text">
            {{ soap?.objective || '暂无跨院客观检查与生命体征记录' }}
          </div>
        </div>
      </section>

      <!-- A: 各院既有临床确诊汇总 -->
      <section class="soap-card a-card">
        <header class="card-head">
          <span class="soap-badge">A</span>
          <div class="head-titles">
            <h4 class="card-title">各院既有临床确诊汇总</h4>
            <span class="card-sub">Assessment</span>
          </div>
          <span v-if="assessmentItems.length" class="head-count">
            {{ assessmentItems.length }} 项去重
          </span>
        </header>

        <div class="card-body">
          <template v-if="assessmentItems.length">
            <ul class="diag-list">
              <li
                v-for="(d, idx) in visibleAssessmentItems"
                :key="`${d.diagnosis}-${idx}`"
                class="diag-row"
                :class="{ 'is-critical': d.is_critical }"
              >
                <span class="diag-dot" :class="{ critical: d.is_critical }"></span>
                <span class="diag-name">{{ d.diagnosis }}</span>
                <div class="diag-meta">
                  <span v-if="d.hospitals?.length" class="diag-chip">
                    {{ d.hospitals.join('/') }}
                  </span>
                  <span v-if="d.latest_date" class="diag-chip date font-mono">
                    {{ formatShortDate(d.latest_date) }}
                  </span>
                  <span v-if="(d.count ?? 1) > 1" class="repeat-pill">×{{ d.count }}</span>
                </div>
              </li>
            </ul>
            <button
              v-if="hiddenAssessmentCount > 0"
              type="button"
              class="expand-toggle"
              @click="showAllAssessment = !showAllAssessment"
            >
              {{ showAllAssessment ? '收起其余确诊' : `展开其余 ${hiddenAssessmentCount} 项确诊` }}
            </button>
          </template>

          <div v-else class="fallback-text">
            {{ soap?.assessment || '暂无跨院确诊记录' }}
          </div>
        </div>

        <footer class="card-foot">
          仅客观摘录各院既有诊断，不做新疾病确诊，供接诊医师鉴别衔接。
        </footer>
      </section>

      <!-- P: 历史处置与已用药物记录 -->
      <section class="soap-card p-card">
        <header class="card-head">
          <span class="soap-badge">P</span>
          <div class="head-titles">
            <h4 class="card-title">历史处置与已用药物</h4>
            <span class="card-sub">Plan</span>
          </div>
          <span v-if="totalPlanItems > 0" class="head-count">
            {{ totalPlanItems }} 条记录
          </span>
        </header>

        <div class="card-body">
          <template v-if="planGroups.length">
            <!-- 1. 禁忌与安全警示置顶 -->
            <div v-if="safetyGroup" class="safety-banner">
              <div class="safety-title">
                <span>⚠</span>
                <span>{{ safetyGroup.category }}</span>
              </div>
              <ul class="safety-list">
                <li v-for="(item, idx) in safetyGroup.items" :key="idx">{{ item }}</li>
              </ul>
            </div>

            <!-- 2. 既往核心用药 -->
            <div v-if="medGroup" class="plan-section">
              <div class="plan-sec-label">{{ medGroup.category }}</div>
              <div class="med-pill-list">
                <span
                  v-for="(item, idx) in visibleMedItems"
                  :key="idx"
                  class="med-pill"
                >
                  {{ item }}
                </span>
              </div>
              <button
                v-if="hiddenMedCount > 0"
                type="button"
                class="expand-toggle"
                @click="showAllMeds = !showAllMeds"
              >
                {{ showAllMeds ? '收起用药记录' : `展开其余 ${hiddenMedCount} 项用药` }}
              </button>
            </div>

            <!-- 3. 历史检查处置与生活方式（默认折叠） -->
            <div v-if="secondaryPlanCount > 0" class="secondary-plan-wrap">
              <button
                type="button"
                class="secondary-toggle"
                @click="showSecondaryPlans = !showSecondaryPlans"
              >
                <span>
                  {{ showSecondaryPlans ? '收起' : '展开' }}历史检查处置与随访嘱托（{{ secondaryPlanCount }} 项）
                </span>
                <span>{{ showSecondaryPlans ? '▴' : '▾' }}</span>
              </button>
              <div v-if="showSecondaryPlans" class="secondary-groups">
                <div
                  v-for="g in secondaryGroups"
                  :key="g.category"
                  class="plan-section compact"
                >
                  <div class="plan-sec-label">{{ g.category }}</div>
                  <ul class="simple-plan-list">
                    <li v-for="(item, idx) in g.items" :key="idx">{{ item }}</li>
                  </ul>
                </div>
              </div>
            </div>
          </template>

          <div v-else class="fallback-text">
            {{ soap?.plan || '暂无历史处方记录' }}
          </div>
        </div>

        <footer class="card-foot">
          仅供用药史追溯与防范重复用药，当前处方由接诊医师亲自开具。
        </footer>
      </section>
    </div>

    <!-- 模式 B：精炼纯文本视图 -->
    <div v-else class="soap-grid text-mode">
      <section class="soap-card s-card">
        <header class="card-head">
          <span class="soap-badge">S</span>
          <div class="head-titles">
            <h4 class="card-title">患者主诉与既往病史</h4>
            <span class="card-sub">Subjective</span>
          </div>
        </header>
        <div class="plain-text-body">{{ soap?.subjective || '暂无既往主诉' }}</div>
      </section>

      <section class="soap-card o-card">
        <header class="card-head">
          <span class="soap-badge">O</span>
          <div class="head-titles">
            <h4 class="card-title">跨院客观检查与体征</h4>
            <span class="card-sub">Objective</span>
          </div>
        </header>
        <div class="plain-text-body">{{ soap?.objective || '暂无跨院客观检查与生命体征记录' }}</div>
      </section>

      <section class="soap-card a-card">
        <header class="card-head">
          <span class="soap-badge">A</span>
          <div class="head-titles">
            <h4 class="card-title">各院既有临床确诊汇总</h4>
            <span class="card-sub">Assessment</span>
          </div>
        </header>
        <div class="plain-text-body">{{ soap?.assessment || '暂无跨院确诊记录' }}</div>
      </section>

      <section class="soap-card p-card">
        <header class="card-head">
          <span class="soap-badge">P</span>
          <div class="head-titles">
            <h4 class="card-title">历史处置与已用药物</h4>
            <span class="card-sub">Plan</span>
          </div>
        </header>
        <div class="plain-text-body">{{ soap?.plan || '暂无历史处方记录' }}</div>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { DocumentCopy, Filter } from '@element-plus/icons-vue'
import type { DiagnosticAssistResult, SOAPSummaryDTO, SOAPPlanGroup } from '@/types/clinical'

const props = defineProps<{
  result: DiagnosticAssistResult
}>()

const emit = defineEmits<{
  (e: 'adopt-soap', soap: SOAPSummaryDTO): void
}>()

const viewMode = ref<'structured' | 'text'>('structured')
const showAllSubjective = ref(false)
const showAllAssessment = ref(false)
const showAllMeds = ref(false)
const showSecondaryPlans = ref(false)
const expandedFindings = ref<Record<number, boolean>>({})

const soap = computed(() => props.result.soap_summary)
const isExternalEngine = computed(() => props.result.engine_mode === 'EXTERNAL_API')
const mergedCount = computed(() => soap.value?.merged_duplicate_count ?? 0)

const subjectiveItems = computed(() => soap.value?.subjective_items ?? [])
const visibleSubjectiveItems = computed(() =>
  showAllSubjective.value ? subjectiveItems.value : subjectiveItems.value.slice(0, 5)
)
const hiddenSubjectiveCount = computed(() => Math.max(0, subjectiveItems.value.length - 5))

const vitalItems = computed(() => soap.value?.vital_items ?? [])
const objectiveFindings = computed(() => soap.value?.objective_findings ?? [])
const normalExamCount = computed(() => soap.value?.normal_exam_count ?? 0)
const hasStructuredObjective = computed(
  () => vitalItems.value.length > 0 || objectiveFindings.value.length > 0 || normalExamCount.value > 0
)

const assessmentItems = computed(() => soap.value?.assessment_items ?? [])
const visibleAssessmentItems = computed(() =>
  showAllAssessment.value ? assessmentItems.value : assessmentItems.value.slice(0, 6)
)
const hiddenAssessmentCount = computed(() => Math.max(0, assessmentItems.value.length - 6))

const planGroups = computed<SOAPPlanGroup[]>(() => soap.value?.plan_groups ?? [])
const safetyGroup = computed(() => planGroups.value.find((g) => g.category === '禁忌与安全警示'))
const medGroup = computed(() => planGroups.value.find((g) => g.category === '既往核心用药'))
const secondaryGroups = computed(() =>
  planGroups.value.filter((g) => g.category !== '禁忌与安全警示' && g.category !== '既往核心用药')
)
const secondaryPlanCount = computed(() =>
  secondaryGroups.value.reduce((acc, g) => acc + g.items.length, 0)
)
const totalPlanItems = computed(() =>
  planGroups.value.reduce((acc, g) => acc + g.items.length, 0)
)
const visibleMedItems = computed(() => {
  const items = medGroup.value?.items ?? []
  return showAllMeds.value ? items : items.slice(0, 6)
})
const hiddenMedCount = computed(() => Math.max(0, (medGroup.value?.items.length ?? 0) - 6))

function formatShortDate(date?: string): string {
  if (!date) return '—'
  return date.length >= 10 ? date.slice(5, 10) : date
}

function vitalStatusClass(status?: string): string {
  const s = String(status || '').toUpperCase()
  if (s === 'ABNORMAL' || s === 'CRITICAL') return 'is-abnormal'
  if (s === 'ELEVATED' || s === 'WARNING') return 'is-elevated'
  return 'is-normal'
}

function toggleFindingDetail(idx: number): void {
  expandedFindings.value = {
    ...expandedFindings.value,
    [idx]: !expandedFindings.value[idx],
  }
}
</script>

<style scoped>
.soap-panel {
  background: #ffffff;
  border-radius: 12px;
  padding: 14px;
  border: 1px solid #e2e8f0;
}

.soap-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  margin-bottom: 14px;
}

.toolbar-left {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.meta-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 12px;
  padding: 3px 9px;
  border-radius: 999px;
  font-weight: 500;
}

.meta-pill.neutral {
  background: #f1f5f9;
  color: #334155;
}

.meta-pill.dedup {
  background: #ecfdf5;
  color: #047857;
  border: 1px solid #a7f3d0;
}

.mode-switch {
  display: inline-flex;
  background: #f1f5f9;
  padding: 2px;
  border-radius: 8px;
  border: 1px solid #e2e8f0;
}

.mode-btn {
  border: none;
  background: transparent;
  padding: 3px 10px;
  font-size: 12px;
  font-weight: 600;
  color: #475569;
  border-radius: 6px;
  cursor: pointer;
  transition: all 0.18s ease;
}

.mode-btn.active {
  background: #ffffff;
  color: #0369a1;
  box-shadow: 0 1px 3px rgba(15, 23, 42, 0.08);
}

.soap-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
  align-items: stretch;
}

@media (max-width: 768px) {
  .soap-grid {
    grid-template-columns: 1fr;
  }
}

.soap-card {
  display: flex;
  flex-direction: column;
  background: #ffffff;
  border-radius: 10px;
  border: 1px solid #e2e8f0;
  padding: 14px 16px;
  min-width: 0;
  box-shadow: 0 1px 3px rgba(15, 23, 42, 0.04);
}

.s-card { border-top: 3px solid #0284c7; }
.o-card { border-top: 3px solid #0d9488; }
.a-card { border-top: 3px solid #059669; }
.p-card { border-top: 3px solid #d97706; }

.card-head {
  display: flex;
  align-items: center;
  gap: 9px;
  margin-bottom: 12px;
}

.soap-badge {
  width: 26px;
  height: 26px;
  border-radius: 7px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 13px;
  font-weight: 800;
  flex-shrink: 0;
}

.s-card .soap-badge { background: #e0f2fe; color: #0284c7; }
.o-card .soap-badge { background: #ccfbf1; color: #0f766e; }
.a-card .soap-badge { background: #d1fae5; color: #047857; }
.p-card .soap-badge { background: #fef3c7; color: #b45309; }

.head-titles {
  display: flex;
  align-items: baseline;
  gap: 6px;
  min-width: 0;
}

.card-title {
  margin: 0;
  font-size: 14px;
  font-weight: 700;
  color: #0f172a;
}

.card-sub {
  font-size: 11px;
  color: #64748b;
  font-weight: 500;
}

.head-count {
  margin-left: auto;
  font-size: 11px;
  font-weight: 600;
  color: #475569;
  background: #f1f5f9;
  padding: 2px 7px;
  border-radius: 999px;
  white-space: nowrap;
}

.head-count.alert {
  background: #fef2f2;
  color: #b91c1c;
}

.card-body {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 9px;
  min-width: 0;
}

.card-foot {
  margin-top: 10px;
  padding-top: 8px;
  border-top: 1px dashed #e2e8f0;
  font-size: 11px;
  color: #64748b;
  line-height: 1.4;
}

/* S 卡片 */
.current-complaint-strip {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  background: #f0f9ff;
  border: 1px solid #bae6fd;
  border-radius: 8px;
  padding: 8px 10px;
  font-size: 12.5px;
  line-height: 1.45;
  color: #0c4a6e;
}

.strip-tag {
  background: #0284c7;
  color: #ffffff;
  font-size: 10px;
  font-weight: 700;
  padding: 1px 6px;
  border-radius: 4px;
  flex-shrink: 0;
  margin-top: 2px;
}

.strip-sub {
  color: #334155;
}

.ai-synth-banner {
  background: #f5f3ff;
  border: 1px solid #ddd6fe;
  border-radius: 7px;
  padding: 7px 10px;
  font-size: 12px;
  line-height: 1.5;
  color: #3b0764;
  display: flex;
  gap: 7px;
  align-items: flex-start;
}

.synth-label {
  background: #7c3aed;
  color: #fff;
  font-size: 10px;
  font-weight: 700;
  padding: 1px 5px;
  border-radius: 4px;
  flex-shrink: 0;
  margin-top: 2px;
}

.synth-text {
  white-space: pre-wrap;
}

.complaint-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.complaint-row {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 6px 8px;
  background: #f8fafc;
  border-radius: 7px;
  border: 1px solid #f1f5f9;
}

.date-chip {
  font-size: 11px;
  font-weight: 700;
  color: #0369a1;
  background: #e0f2fe;
  padding: 2px 6px;
  border-radius: 5px;
  flex-shrink: 0;
  margin-top: 1px;
}

.complaint-main {
  flex: 1;
  min-width: 0;
}

.complaint-meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 5px;
  font-size: 11px;
  color: #64748b;
  margin-bottom: 2px;
}

.hosp-label {
  font-weight: 600;
  color: #334155;
}

.dept-label::before {
  content: '· ';
}

.repeat-pill {
  font-size: 10px;
  font-weight: 700;
  color: #0369a1;
  background: #e0f2fe;
  border-radius: 999px;
  padding: 0 6px;
  line-height: 16px;
}

.complaint-text {
  font-size: 12.5px;
  color: #1e293b;
  line-height: 1.45;
  word-break: break-word;
}

/* O 卡片 */
.vitals-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 7px;
}

.vital-chip {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 6px 10px;
  border-radius: 7px;
  font-size: 12px;
  border: 1px solid transparent;
}

.vital-chip.is-normal {
  background: #ecfdf5;
  border-color: #a7f3d0;
  color: #065f46;
}

.vital-chip.is-elevated {
  background: #fffbeb;
  border-color: #fde68a;
  color: #92400e;
}

.vital-chip.is-abnormal {
  background: #fef2f2;
  border-color: #fecaca;
  color: #991b1b;
}

.vital-label {
  font-weight: 600;
  font-size: 11.5px;
}

.vital-val {
  font-weight: 700;
  font-size: 12.5px;
}

.finding-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.finding-card {
  border-radius: 8px;
  padding: 9px 11px;
  border: 1px solid #e2e8f0;
  border-left-width: 3px;
}

.finding-card.is-abnormal {
  background: #fffafa;
  border-color: #fecaca;
  border-left-color: #dc2626;
}

.finding-card.is-warning {
  background: #fffdf5;
  border-color: #fde68a;
  border-left-color: #d97706;
}

.finding-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 4px;
}

.finding-name {
  font-size: 12.5px;
  font-weight: 700;
  color: #0f172a;
}

.finding-conclusion {
  font-size: 12.5px;
  line-height: 1.5;
  color: #334155;
}

.detail-toggle {
  margin-top: 6px;
  background: none;
  border: none;
  padding: 0;
  font-size: 11.5px;
  font-weight: 600;
  color: #0369a1;
  cursor: pointer;
}

.finding-detail {
  margin: 6px 0 0;
  padding: 8px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  font-size: 11px;
  line-height: 1.5;
  color: #334155;
  white-space: pre-wrap;
  word-break: break-word;
}

.normal-summary-row,
.normal-empty-card {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: #065f46;
  background: #ecfdf5;
  border: 1px solid #a7f3d0;
  border-radius: 7px;
  padding: 7px 10px;
}

.normal-dot {
  font-weight: 800;
}

/* A 卡片 */
.diag-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.diag-row {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 7px 9px;
  border-radius: 7px;
  background: #f8fafc;
  border: 1px solid #f1f5f9;
}

.diag-row.is-critical {
  background: #fff5f5;
  border-color: #fecaca;
}

.diag-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #10b981;
  margin-top: 6px;
  flex-shrink: 0;
}

.diag-dot.critical {
  background: #dc2626;
}

.diag-name {
  flex: 1;
  font-size: 12.5px;
  font-weight: 600;
  color: #1e293b;
  line-height: 1.4;
  word-break: break-word;
}

.diag-row.is-critical .diag-name {
  color: #991b1b;
}

.diag-meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 4px;
  flex-shrink: 0;
  max-width: 48%;
}

.diag-chip {
  font-size: 10.5px;
  color: #475569;
  background: #ffffff;
  border: 1px solid #e2e8f0;
  border-radius: 4px;
  padding: 1px 5px;
  white-space: nowrap;
}

.diag-chip.date {
  color: #0f766e;
  border-color: #99f6e4;
  background: #f0fdfa;
}

/* P 卡片 */
.safety-banner {
  background: #fef2f2;
  border: 1px solid #fecaca;
  border-left: 3px solid #dc2626;
  border-radius: 8px;
  padding: 9px 11px;
}

.safety-title {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  font-weight: 700;
  color: #991b1b;
  margin-bottom: 4px;
}

.safety-list {
  margin: 0;
  padding-left: 16px;
  font-size: 12px;
  line-height: 1.45;
  color: #7f1d1d;
}

.plan-section {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.plan-section.compact {
  margin-top: 8px;
}

.plan-sec-label {
  font-size: 11.5px;
  font-weight: 700;
  color: #475569;
}

.med-pill-list {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.med-pill {
  display: inline-block;
  font-size: 12px;
  line-height: 1.4;
  color: #1e293b;
  background: #fffbeb;
  border: 1px solid #fde68a;
  border-radius: 6px;
  padding: 4px 8px;
  word-break: break-word;
}

.secondary-plan-wrap {
  border-top: 1px dashed #e2e8f0;
  padding-top: 8px;
}

.secondary-toggle {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 7px;
  padding: 6px 10px;
  font-size: 12px;
  font-weight: 600;
  color: #334155;
  cursor: pointer;
}

.secondary-toggle:hover {
  background: #f1f5f9;
}

.secondary-groups {
  padding: 4px 2px 0;
}

.simple-plan-list {
  margin: 0;
  padding-left: 16px;
  font-size: 12px;
  line-height: 1.5;
  color: #334155;
}

.expand-toggle {
  align-self: flex-start;
  background: none;
  border: none;
  padding: 2px 0;
  font-size: 12px;
  font-weight: 600;
  color: #0369a1;
  cursor: pointer;
}

.expand-toggle:hover {
  text-decoration: underline;
}

.fallback-text,
.plain-text-body {
  font-size: 12.5px;
  line-height: 1.65;
  color: #334155;
  white-space: pre-wrap;
  word-break: break-word;
}
</style>
