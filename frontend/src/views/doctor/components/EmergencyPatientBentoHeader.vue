<template>
  <div>
    <!-- ================= 界面上层：病人基础信息与急救生命画像 ================= -->
    <div class="tier-upper-patient-profile">
      <div class="profile-hero-strip">
        <div class="profile-avatar-box">
          <div class="avatar-circle" :class="patient.gender === '女' ? 'female' : 'male'">
            <span class="avatar-char">{{ patient.real_name ? patient.real_name.charAt(0) : '患' }}</span>
          </div>
        </div>

        <div class="profile-main-meta">
          <div class="name-row">
            <span class="patient-name">{{ patient.real_name }}</span>
            <el-tag :type="patient.gender === '女' ? 'danger' : (patient.gender === '男' ? 'primary' : 'info')" effect="plain" class="meta-tag">
              {{ patient.gender || '性别未登记' }}
            </el-tag>
            <el-tag type="info" effect="plain" class="meta-tag">
              {{ patient.age ? `${patient.age} 岁` : '年龄未登记' }}
            </el-tag>
            <el-tag size="small" :type="patient.id_card ? 'success' : 'warning'" effect="plain" class="meta-tag">
              {{ patient.id_card ? '实名档案已登记' : '实名信息待补录' }}
            </el-tag>
            <span class="patient-no-badge">ID: {{ patient.user_no || `PAT_${patient.id}` }}</span>
          </div>

          <div class="identity-info-row">
            <span class="info-item">
              <el-icon><Postcard /></el-icon>
              <span>身份证号：</span>
              <code class="code-val">{{ patient.id_card }}</code>
              <el-button link type="primary" size="small" @click="emit('copy-text', patient.id_card || '', '身份证号')">复制</el-button>
            </span>
            <span class="info-sep">|</span>
            <span class="info-item">
              <el-icon><Phone /></el-icon>
              <span>本人电话：</span>
              <span class="val">{{ patient.phone }}</span>
              <el-button link type="primary" size="small" @click="emit('copy-text', patient.phone || '', '联系电话')">复制</el-button>
            </span>
            <span class="info-sep">|</span>
            <span class="info-item">
              <el-icon><Lock /></el-icon>
              <span>授权密钥状态：</span>
              <el-tag v-if="patient.has_medical_key" size="small" type="success">已由患者预设生效 (支持现场核验)</el-tag>
              <el-tag v-else size="small" type="info">患者尚未设置现场调阅密钥</el-tag>
            </span>
          </div>
        </div>

        <div class="profile-actions-right">
          <el-button
            size="small"
            type="primary"
            plain
            :icon="Edit"
            :disabled="disableProfileEdit"
            :title="editDisabledTitle"
            @click="emit('open-edit-profile')"
          >
            编辑急救档案
          </el-button>
          <el-button size="small" :icon="Refresh" :loading="loadingRecords" @click="emit('refresh')">
            刷新病历
          </el-button>
        </div>
      </div>

      <div class="emergency-editor-bar">
        <div class="eeb-left">
          <span class="eeb-title">急救档案来源溯源：</span>
          <template v-if="patient.emergency_profile_editor">
            <el-tag
              size="small"
              :type="patient.emergency_profile_editor.role === 'doctor' ? 'primary' : 'success'"
              effect="light"
              disable-transitions
            >
              {{ patient.emergency_profile_editor.role === 'doctor' ? '医生核验' : '患者自填' }}
            </el-tag>
            <span class="eeb-editor">
              最新编辑人：<strong>{{ formatEmergencyEditorLabel(patient.emergency_profile_editor) }}</strong>
            </span>
            <span v-if="patient.emergency_profile_editor.updated_at" class="eeb-time">
              · 更新于 {{ patient.emergency_profile_editor.updated_at }}
            </span>
          </template>
          <span v-else class="eeb-empty">
            尚未登记持久化急救档案（点击右上角“编辑急救档案”补充，保存后自动记录最新编辑人身份）
          </span>
        </div>
      </div>

      <!-- 急救黄金决策 Bento 矩阵 -->
      <div class="emergency-bento-grid">
        <div class="bento-card blood-card">
          <div class="bento-header">
            <span class="bento-icon blood"><el-icon><FirstAidKit /></el-icon></span>
            <span class="bento-title">ABO / Rh 紧急血型</span>
          </div>
          <div class="bento-body">
            <div class="blood-type-display">
              <span class="blood-big" :class="{ 'is-unrecorded': !bloodTypeState.recorded }" :style="!bloodTypeState.recorded ? { color: '#dc2626' } : undefined">
                {{ bloodTypeState.displayText }}
              </span>
            </div>
            <p class="bento-note" :style="!bloodTypeState.recorded ? { color: '#b91c1c', fontWeight: 600 } : undefined">
              {{ bloodTypeState.noteText }}
            </p>
          </div>
        </div>

        <div
          class="bento-card allergy-card"
          :class="allergyState === 'danger' ? 'has-danger' : (allergyState === 'unrecorded' ? 'is-caution' : 'is-safe')"
        >
          <div class="bento-header">
            <span class="bento-icon allergy" :class="allergyState === 'danger' ? 'danger' : (allergyState === 'unrecorded' ? 'warning' : 'safe')">
              <el-icon><Warning v-if="allergyState !== 'safe'" /><CircleCheckFilled v-else /></el-icon>
            </span>
            <span class="bento-title">用药禁忌与致命过敏史</span>
            <span v-if="allergyState === 'danger'" class="danger-pill">严密防范</span>
            <span v-else-if="allergyState === 'unrecorded'" class="danger-pill" style="background: #fef3c7; color: #b45309; border: 1px solid #f59e0b;">未登记 · 须核实</span>
            <span v-else class="safe-pill">已确认无过敏</span>
          </div>
          <div class="bento-body">
            <div v-if="allergyState === 'danger'" class="allergy-content-box">
              <div class="allergy-text font-bold">
                <el-icon class="mr-1"><WarningFilled /></el-icon>{{ patient.allergies }}
              </div>
              <div class="allergy-rule">严禁下达含致敏成分抗生素或同类静脉针剂</div>
            </div>
            <div v-else-if="allergyState === 'unrecorded'" class="allergy-safe-box" style="border-color: #fcd34d; background: #fffbeb;">
              <div class="allergy-safe-title font-bold" style="color: #b45309;">
                <el-icon class="mr-1"><Warning /></el-icon>未登记过敏史 · 用药前须当面核实
              </div>
              <div class="allergy-safe-sub" style="color: #92400e;">
                档案尚未采集过敏史，绝不可等同于“无过敏” · 给药前须主动询问患者及家属并按规范皮试
              </div>
            </div>
            <div v-else class="allergy-safe-box">
              <div class="allergy-safe-title font-bold">
                <el-icon class="mr-1"><CircleCheck /></el-icon>{{ patient.allergies }}
              </div>
              <div class="allergy-safe-sub text-muted">
                档案已明确否认过敏史 · 常规用药仍需密切观察不良反应
              </div>
            </div>
            <div v-if="patient.derived_allergy_clues?.length" class="derived-clue-box">
              <div class="derived-clue-title">已授权病历线索（须核实）：</div>
              <div v-for="(clue, idx) in patient.derived_allergy_clues" :key="idx" class="derived-clue-item">
                {{ clue }}
              </div>
            </div>
          </div>
        </div>

        <div class="bento-card contact-card">
          <div class="bento-header">
            <span class="bento-icon contact"><el-icon><PhoneFilled /></el-icon></span>
            <span class="bento-title">紧急家属联系人</span>
          </div>
          <div class="bento-body">
            <div class="contact-person-name">
              {{ normalizeClinicalValue(patient.emergency_contact) || '家属 (未登记)' }}
            </div>
            <div class="contact-phone-row">
              <span class="contact-phone-num">{{ normalizeClinicalValue(patient.emergency_phone) || '未登记' }}</span>
              <el-button
                v-if="normalizeClinicalValue(patient.emergency_phone)"
                size="small"
                type="primary"
                plain
                @click="emit('copy-text', normalizeClinicalValue(patient.emergency_phone), '紧急电话')"
              >
                复制直拨
              </el-button>
            </div>
          </div>
        </div>

        <div class="bento-card vitals-card">
          <div class="bento-header">
            <span class="bento-icon vitals"><el-icon><Histogram /></el-icon></span>
            <span class="bento-title">最近床旁生命体征速查</span>
          </div>
          <div class="bento-body">
            <div class="vitals-display-row">
              {{ patient.latest_vital_signs || '暂无近期床旁体征记录（请立即进行现场床旁实测）' }}
            </div>
            <div v-if="emergencyVitalTags.length > 0" class="vitals-tags-row">
              <span v-for="(vt, idx) in emergencyVitalTags" :key="idx" :class="['v-tag', `v-tag-${vt.level}`]">
                {{ vt.text }}
              </span>
            </div>
            <p v-if="patient.latest_vital_signs" class="bento-note">采集时间：{{ latestVitalTimestamp }}</p>
            <p v-else class="bento-note">以急诊床旁监护仪实时读数为准</p>
          </div>
        </div>

        <div class="bento-card chronic-card">
          <div class="bento-header">
            <span class="bento-icon chronic"><el-icon><Notebook /></el-icon></span>
            <span class="bento-title">既往重大慢病 / 基础病</span>
          </div>
          <div class="bento-body">
            <div class="chronic-text">{{ normalizeClinicalValue(patient.chronic_diseases) || '暂未登记既往重大慢性病史' }}</div>
            <div v-if="patient.derived_chronic_diseases?.length" class="derived-chronic-row">
              <span class="derived-chronic-label">已授权病历提取：</span>
              <el-tag v-for="item in patient.derived_chronic_diseases" :key="item" size="small" type="primary" effect="light" disable-transitions>
                {{ item }}
              </el-tag>
            </div>
            <p class="bento-note">用药注意靶器官损伤与并发症相互作用</p>
          </div>
        </div>

        <div
          class="bento-card infection-card"
          :class="{
            'is-infectious': infectionViewModel.state === 'risk',
            'is-caution': infectionViewModel.state === 'error',
            'is-loading': infectionViewModel.state === 'loading',
          }"
        >
          <div class="bento-header">
            <span class="bento-icon infection"><el-icon><Aim /></el-icon></span>
            <span class="bento-title">医护防护与感染源预警</span>
            <span v-if="infectionViewModel.state === 'risk'" class="infect-danger-pill">{{ infectionViewModel.protectionLevelLabel }}</span>
            <span v-else-if="infectionViewModel.state === 'error'" class="infect-caution-pill">{{ infectionViewModel.protectionLevelLabel }}</span>
            <span v-else-if="infectionViewModel.state === 'loading'" class="infect-loading-pill">{{ infectionViewModel.protectionLevelLabel }}</span>
          </div>
          <div class="bento-body">
            <div v-if="infectionViewModel.state === 'risk'" class="infect-risk-box">
              <div class="infect-summary font-bold"><el-icon class="mr-1"><WarningFilled /></el-icon>{{ infectionViewModel.summaryText }}</div>
              <div class="infect-guide">{{ infectionViewModel.guideText }}</div>
            </div>
            <div v-else-if="infectionViewModel.state === 'loading'" class="infect-loading-box">
              <el-icon><Clock /></el-icon>
              <span>{{ infectionViewModel.summaryText }}</span>
            </div>
            <div v-else-if="infectionViewModel.state === 'error'" class="infect-caution-box">
              <div class="infect-caution-title font-bold"><el-icon class="mr-1"><Warning /></el-icon>{{ infectionViewModel.summaryText }}</div>
              <div class="infect-caution-guide">{{ infectionViewModel.guideText }}</div>
            </div>
            <div v-else class="infect-safe-box">
              <el-icon color="#059669"><CircleCheckFilled /></el-icon>
              <span>{{ infectionViewModel.summaryText }}</span>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- ================= 界面中上层：调阅授权与急救指令指挥台 ================= -->
    <div class="emergency-command-deck">
      <div class="deck-main-card">
        <div class="deck-brand-col">
          <div class="deck-tag-row">
            <span class="deck-dot"></span>
            <span class="deck-heading">跨院调阅授权与急救指令指挥中心</span>
            <span class="deck-chip">COMMAND DECK</span>
          </div>
          <p class="deck-sub-text">
            支持全量授权申请、分批勾选申请、患者现场密钥即时核验、急救法定破窗通道及跨期病历 SOAP 摘要汇总
          </p>
        </div>

        <div class="deck-action-buttons">
          <el-button class="deck-btn btn-primary-gradient" :icon="Key" @click="emit('open-all-consent')">
            申请全量权限
            <span v-if="unauthorizedCount > 0" class="btn-micro-badge primary">{{ unauthorizedCount }}份待批</span>
          </el-button>

          <el-badge :value="selectedUnauthorizedCount" :hidden="selectedUnauthorizedCount === 0" type="danger" class="deck-badge">
            <el-button
              type="success"
              class="deck-btn btn-success-gradient"
              :icon="DocumentCopy"
              :disabled="selectedUnauthorizedCount === 0"
              :title="selectedUnauthorizedCount === 0 ? '请先在下方列表勾选未授权病历' : '批量向患者发起所选病历授权申请'"
              @click="emit('open-batch-consent')"
            >
              分批申请已选病历
              <span class="btn-count-hint">({{ selectedUnauthorizedCount }})</span>
            </el-button>
          </el-badge>

          <el-button type="warning" plain class="deck-btn btn-warning-outline" :icon="Unlock" @click="emit('open-key-unlock')">
            现场密钥核验放行
          </el-button>

          <el-button type="danger" class="deck-btn btn-danger-gradient break-glass-anim" :icon="FirstAidKit" @click="emit('open-break-glass')">
            <span class="deck-pulse-ring"></span>
            【急救绿色通道】紧急破窗
          </el-button>

          <el-button class="deck-btn btn-ai-gradient" @click="emit('open-ai-diagnostic')">
            <el-icon class="mr-1"><DocumentChecked /></el-icon>
            <span>跨院病历 SOAP 汇总与线索</span>
          </el-button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import {
  FirstAidKit, Edit, CircleCheck, CircleCheckFilled, Warning, WarningFilled,
  Key, Postcard, Phone, PhoneFilled, Lock, Refresh, Histogram, Notebook,
  Aim, DocumentCopy, Unlock, DocumentChecked, Clock,
} from '@element-plus/icons-vue'
import {
  normalizeClinicalValue,
  resolveBloodTypeState,
  resolveAllergyState,
  resolveEmergencyInfectionViewModel,
  formatEmergencyEditorLabel,
} from '@/utils/emergencyPatientUtils'
import { evaluateVitalSummaryTags } from '@/utils/vitalSignsEvaluator'
import type { User } from '@/types'

const props = defineProps<{
  patient: User
  loadingRecords: boolean
  infectionAlertLoading: boolean
  infectionAlertError: boolean
  latestVitalTimestamp: string
  unauthorizedCount: number
  selectedUnauthorizedCount: number
  disableProfileEdit: boolean
  editDisabledTitle: string
}>()

const emit = defineEmits<{
  (e: 'copy-text', text: string, label: string): void
  (e: 'open-edit-profile'): void
  (e: 'refresh'): void
  (e: 'open-all-consent'): void
  (e: 'open-batch-consent'): void
  (e: 'open-key-unlock'): void
  (e: 'open-break-glass'): void
  (e: 'open-ai-diagnostic'): void
}>()

const bloodTypeState = computed(() => resolveBloodTypeState(props.patient.blood_type))
const allergyState = computed(() => resolveAllergyState(props.patient))
const emergencyVitalTags = computed(() => evaluateVitalSummaryTags(props.patient.latest_vital_signs))
const infectionViewModel = computed(() =>
  resolveEmergencyInfectionViewModel(props.patient.infection_alert, props.infectionAlertLoading, props.infectionAlertError),
)
</script>

<style scoped src="../PatientEmergencySearchView.css"></style>
