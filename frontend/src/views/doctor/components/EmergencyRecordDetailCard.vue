<template>
  <div v-loading="loading" class="emergency-detail-page">
    <div class="emergency-detail-card">
      <div class="emergency-detail-topbar">
        <div class="edt-left">
          <el-button :icon="ArrowLeft" plain size="small" @click="emit('back')">返回患者检索</el-button>
          <h3 class="edt-title">就诊病历详情</h3>
          <el-tag v-if="record?.patient_name || selectedPatientName" size="small" type="info" effect="plain">
            {{ record?.patient_name || selectedPatientName }}
          </el-tag>
          <el-tag v-if="record" size="small" type="primary" effect="light">
            {{ formatEncounterType(record.encounter_type) }}
          </el-tag>
        </div>
        <div v-if="record" class="edt-right">
          <div class="edt-record-chip">
            <span class="edt-chip-val mono">{{ record.record_no }}</span>
            <el-tooltip content="复制就诊编号" placement="top">
              <el-icon
                class="edt-copy-icon"
                role="button"
                tabindex="0"
                aria-label="复制就诊编号"
                @click.stop="emit('copy-text', record.record_no, '就诊编号')"
                @keydown.enter.stop.prevent="emit('copy-text', record.record_no, '就诊编号')"
                @keydown.space.stop.prevent="emit('copy-text', record.record_no, '就诊编号')"
              ><CopyDocument /></el-icon>
            </el-tooltip>
          </div>
          <el-tag v-if="record.access_type === 'BREAK_GLASS'" type="danger" effect="dark" size="small">
            急救绿色通道破窗放行
          </el-tag>
          <el-tag v-else type="success" effect="dark" size="small">
            已获授权合法放行
          </el-tag>
        </div>
      </div>

      <template v-if="record">
        <el-alert
          v-if="record.is_tampered"
          title="高危警示：该份病历链上完整性核验失败，疑似已被非法篡改，禁止作为临床急救依据！"
          type="error"
          show-icon
          :closable="false"
          class="mb-3"
        />

        <div class="detail-meta-strip">
          <div class="dms-cell">
            <span class="dms-label">就诊机构</span>
            <span class="dms-value">{{ record.hospital_name || getHospitalName(record.hospital_id) }}</span>
          </div>
          <div class="dms-cell">
            <span class="dms-label">就诊科室</span>
            <span class="dms-value">{{ record.department_name || getDepartmentName(record.department_id) }}</span>
          </div>
          <div class="dms-cell">
            <span class="dms-label">接诊医师</span>
            <span class="dms-value">{{ record.doctor_name || '执业医师' }}</span>
          </div>
          <div class="dms-cell">
            <span class="dms-label">就诊时间</span>
            <span class="dms-value mono">{{ formatDate(record.created_at) }}</span>
          </div>
        </div>

        <div class="detail-section-card">
          <div class="section-title">
            <el-icon color="#2563eb"><Document /></el-icon>
            <span>临床主诉与现病史</span>
          </div>
          <div class="section-body content-text">{{ record.symptoms || '未详述主诉' }}</div>
        </div>

        <div class="detail-section-card">
          <div class="section-title">
            <el-icon color="#059669"><CircleCheckFilled /></el-icon>
            <span>临床明确诊断</span>
          </div>
          <div class="section-body content-text font-bold text-primary">{{ record.diagnosis || '待查或未明确诊断' }}</div>
        </div>

        <div v-if="record.treatment_plan" class="detail-section-card">
          <div class="section-title">
            <el-icon color="#d97706"><EditPen /></el-icon>
            <span>处置方案与医嘱处方</span>
          </div>
          <div class="section-body content-text">{{ record.treatment_plan }}</div>
        </div>

        <div v-if="record.exam_items || record.exam_result" class="detail-section-card">
          <div class="section-title">
            <el-icon color="#0284c7"><Tickets /></el-icon>
            <span>医技检查与化验报告</span>
          </div>
          <div class="section-body">
            <div class="exam-status-row mb-2">
              <span class="label">检查项目：</span>
              <span class="font-bold">{{ record.exam_items }}</span>
              <el-tag size="small" type="success" class="ml-2">{{ activeRecordMeta.examStatusLabel }}</el-tag>
            </div>
            <div v-if="record.exam_result" class="exam-result-box">
              <pre class="raw-pre">{{ record.exam_result }}</pre>
            </div>
          </div>
        </div>

        <div class="detail-section-card chain-card mb-0">
          <div class="section-title">
            <el-icon color="#0284c7"><Compass /></el-icon>
            <span>Fabric 联盟链不可篡改存证与 IPFS 锚定</span>
          </div>
          <div class="section-body chain-meta-grid">
            <div class="cm-item">
              <span class="cm-label">联盟链交易哈希 (TxID)</span>
              <HashCapsule :value="record.fabric_tx_id" :prefix-len="10" :suffix-len="8" label="联盟链 TxID" empty-text="待同步" />
            </div>
            <div class="cm-item">
              <span class="cm-label">账本区块高度 (Block Height)</span>
              <code class="cm-code">{{ activeRecordMeta.blockHeightText }}</code>
            </div>
            <div class="cm-item">
              <span class="cm-label">IPFS 密文 CID 存储哈希</span>
              <HashCapsule :value="activeRecordMeta.ipfsCid" :prefix-len="10" :suffix-len="8" label="IPFS CID" empty-text="—" />
            </div>
          </div>
        </div>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import {
  ArrowLeft,
  CopyDocument,
  Document,
  CircleCheckFilled,
  EditPen,
  Tickets,
  Compass,
} from '@element-plus/icons-vue'
import HashCapsule from '@/components/common/HashCapsule.vue'
import { formatEncounterType } from '@/utils/recordFormatters'
import { resolveRecordDisplayMeta } from '@/utils/emergencyPatientUtils'
import type { MedicalRecord } from '@/types'

const props = defineProps<{
  record: MedicalRecord | null
  loading: boolean
  selectedPatientName?: string
  hospitals: Record<number, string>
  departments: Record<number, string>
}>()

const emit = defineEmits<{
  (e: 'back'): void
  (e: 'copy-text', text: string, label: string): void
}>()

const activeRecordMeta = computed(() => resolveRecordDisplayMeta(props.record))

function getHospitalName(id: number): string {
  return props.hospitals[id] || `医疗机构 #${id}`
}

function getDepartmentName(id: number): string {
  return props.departments[id] || `临床科室 #${id}`
}

function formatDate(dtStr?: string): string {
  if (!dtStr) return '-'
  try {
    const d = new Date(dtStr)
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
  } catch {
    return dtStr
  }
}
</script>

<style scoped src="../PatientEmergencySearchView.css"></style>
