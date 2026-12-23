<template>
  <!-- 症状、既往用药与化验单交叉比对 -->
  <div class="tab-pane-box">
    <!-- 既往用药与疗效反应 -->
    <div class="detail-section-card mb-3">
      <div class="dsc-header">
        <el-icon color="#0284c7"><FolderChecked /></el-icon>
        <span>过往使用药物、治疗反应与耐药机制分析</span>
      </div>
      <div class="dsc-body">
        <div v-if="cleanedPastMeds.length" class="med-history-wrap mb-2">
          <div class="mht-label">既往病历使用处方药品与处置摘录：</div>
          <div class="med-chip-grid">
            <span
              v-for="med in cleanedPastMeds"
              :key="med"
              class="med-chip"
            >
              {{ med }}
            </span>
          </div>
        </div>
        <div v-if="result.medication_correlation?.drug_response_analysis" class="dsc-text-block">
          <strong>用药疗效与病情反复评估：</strong>
          <p>{{ result.medication_correlation.drug_response_analysis }}</p>
        </div>
        <div v-if="result.medication_correlation?.interactions_and_risks" class="dsc-text-block alert-block mt-2">
          <strong>用药配伍禁忌与安全提示：</strong>
          <p>{{ result.medication_correlation.interactions_and_risks }}</p>
        </div>
        <div
          v-if="!cleanedPastMeds.length && !result.medication_correlation?.drug_response_analysis && !result.medication_correlation?.interactions_and_risks"
          class="text-xs text-slate-500"
        >
          暂无已授权的跨院既往处方与用药关联记录。
        </div>
      </div>
    </div>

    <!-- 历史医技与化验单异常指标对照表 -->
    <div class="detail-section-card">
      <div class="dsc-header">
        <el-icon color="#059669"><Collection /></el-icon>
        <span>历史医技检查与检验化验单异常指标对照</span>
      </div>
      <div class="dsc-body">
        <el-table
          :data="result.lab_correlation?.abnormal_indicators || []"
          size="small"
          border
          stripe
          class="lab-table"
        >
          <el-table-column prop="item_name" label="检查/化验项目" min-width="170" />
          <el-table-column label="核心结论与测量结果" min-width="260">
            <template #default="{ row }">
              <div v-if="row.conclusion" class="lab-conclusion">{{ row.conclusion }}</div>
              <div class="lab-detail">{{ normalizeText(row.history_value) }}</div>
            </template>
          </el-table-column>
          <el-table-column prop="status" label="临床状态" width="90">
            <template #default="{ row }">
              <el-tag
                size="small"
                :type="getLabStatusTagType(row.status)"
              >
                {{ getLabStatusText(row.status) }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="clinical_alert" label="对本次诊断之提示意义" min-width="220" />
        </el-table>
        <div class="lab-summary-text mt-2 text-muted">
          <el-icon><InfoFilled /></el-icon>
          <span>{{ result.lab_correlation?.summary }}</span>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { FolderChecked, Collection, InfoFilled } from '@element-plus/icons-vue'
import type { DiagnosticAssistResult } from '@/types/clinical'

const props = defineProps<{
  result: DiagnosticAssistResult
}>()

const cleanedPastMeds = computed(() => {
  const raw = props.result.medication_correlation?.past_medications ?? []
  return raw
    .map((m) => normalizeText(m))
    .filter((m) => m.length > 0 && !(m.startsWith('【') && m.endsWith('】')))
})

function normalizeText(raw?: string): string {
  if (!raw) return ''
  return raw.replace(/\\r\\n/g, '\n').replace(/\\n/g, '\n').trim()
}

function getLabStatusTagType(status?: string): 'danger' | 'warning' | 'success' {
  const s = String(status || '').trim().toUpperCase()
  if (s === 'ABNORMAL' || s === 'HIGH' || s === 'CRITICAL' || s === 'POSITIVE') return 'danger'
  if (s === 'WARNING' || s === 'ELEVATED' || s === 'BORDERLINE') return 'warning'
  return 'success'
}

function getLabStatusText(status?: string): string {
  const s = String(status || '').trim().toUpperCase()
  if (s === 'CRITICAL') return '危急'
  if (s === 'ABNORMAL' || s === 'HIGH' || s === 'POSITIVE') return '异常'
  if (s === 'WARNING' || s === 'ELEVATED' || s === 'BORDERLINE') return '提示'
  return '正常'
}
</script>

<style scoped>
.tab-pane-box {
  background: #ffffff;
  border-radius: 10px;
  padding: 14px;
  border: 1px solid #e2e8f0;
}

.detail-section-card {
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  padding: 12px 14px;
  background: #f8fafc;
}

.dsc-header {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  font-weight: 700;
  color: #1e293b;
  margin-bottom: 10px;
}

.mht-label {
  font-size: 12px;
  font-weight: 600;
  color: #475569;
  margin-bottom: 6px;
}

.med-chip-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.med-chip {
  display: inline-block;
  font-size: 12px;
  line-height: 1.45;
  color: #334155;
  background: #ffffff;
  border: 1px solid #cbd5e1;
  border-radius: 6px;
  padding: 4px 8px;
  word-break: break-word;
  max-width: 100%;
}

.dsc-text-block {
  font-size: 12px;
  line-height: 1.6;
  color: #334155;
}

.dsc-text-block.alert-block {
  background: #fff7ed;
  border-left: 3px solid #f97316;
  padding: 6px 10px;
  border-radius: 4px;
}

.lab-conclusion {
  font-size: 12.5px;
  font-weight: 700;
  color: #0f172a;
  margin-bottom: 3px;
}

.lab-detail {
  font-size: 11.5px;
  line-height: 1.45;
  color: #475569;
  white-space: pre-wrap;
}

.lab-summary-text {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
}
</style>
