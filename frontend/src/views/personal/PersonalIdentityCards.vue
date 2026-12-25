<template>
  <div>
    <!-- 个人资料主卡片 -->
    <div v-loading="loading" class="profile-card">
      <!-- 1. 顶部身份横幅 -->
      <div class="profile-hero-section">
        <div
          class="avatar-col"
          role="button"
          tabindex="0"
          aria-label="更换个人自定义头像"
          title="点击更换个人自定义头像"
          @click="emit('open-avatar')"
          @keydown.enter.space.prevent="emit('open-avatar')"
        >
          <div class="user-avatar-circle" :style="{ background: user?.avatar ? '#ffffff' : avatarGradient }">
            <img v-if="user?.avatar" :src="user.avatar" class="user-avatar-img" alt="用户头像" />
            <span v-else class="user-avatar-text">{{ userInitials }}</span>
            <div class="avatar-hover-overlay">
              <el-icon class="camera-icon"><Camera /></el-icon>
              <span class="change-hint-text">更换头像</span>
            </div>
          </div>
          <el-button link type="primary" size="small" class="change-avatar-btn">
            更换头像
          </el-button>
        </div>

        <div class="identity-col">
          <div class="identity-name-row">
            <h2 class="user-title-name">{{ user?.real_name || '未填写真实姓名' }}</h2>
            <el-tag size="default" :type="getRoleTagType(user?.role)" effect="dark" class="role-badge">
              {{ getRoleName(user?.role) }}
            </el-tag>
            <el-tag
              size="small"
              :type="user?.status === 'NORMAL' ? 'success' : (user?.status === 'RESTRICTED' ? 'danger' : 'info')"
              effect="light"
              class="status-tag"
            >
              <span class="status-dot" :class="{ 'dot-danger': user?.status !== 'NORMAL' }"></span>
              {{ user?.status === 'NORMAL' ? '正常在网' : (user?.status === 'RESTRICTED' ? '跨院受限' : '账号已停用') }}
            </el-tag>
          </div>

          <div class="identity-sub-row">
            <span class="identity-chip">
              <span class="chip-label">登录账号:</span>
              <span class="chip-val font-mono">@{{ user?.username || '—' }}</span>
            </span>
            <span class="identity-chip">
              <span class="chip-label">电子工号/档案号:</span>
              <code class="emp-code">{{ user?.user_no || '—' }}</code>
            </span>
            <span v-if="user?.hospital_name" class="identity-chip">
              <span class="chip-label">归属机构:</span>
              <span class="chip-val">{{ user?.hospital_name }}</span>
            </span>
          </div>

          <div class="dept-bar">
            <span class="dept-label">{{ user?.role === 'patient' ? '档案身份:' : '资质/专业科室:' }}</span>
            <div class="dept-pill">
              <span class="dept-name">{{ user?.role === 'patient' ? '个人电子健康档案持有者' : (user?.department_name || '综合业务管理') }}</span>
              <el-tag size="small" type="info" effect="plain" class="title-tag">
                {{ user?.title || (user?.role === 'patient' ? '实名电子就诊人' : '医疗业务人员') }}
              </el-tag>
            </div>
          </div>
        </div>

        <div class="actions-col">
          <el-button type="primary" :icon="Edit" class="btn-action-primary" @click="emit('open-edit')">
            编辑个人信息
          </el-button>
          <el-button v-if="user?.role === 'patient'" type="success" :icon="Key" class="btn-action-primary" @click="emit('open-medical-key')">
            修改病历调阅密钥
          </el-button>
          <el-button type="warning" plain :icon="Lock" class="btn-action-secondary" @click="emit('open-password')">
            修改登录密码
          </el-button>
        </div>
      </div>

      <el-divider class="profile-divider" />

      <!-- 2. 双栏多维结构化资料卡片 -->
      <div class="info-blocks-grid">
        <div class="info-block-card">
          <div class="block-card-header">
            <span class="block-title">{{ roleCopy.cardTitle }}</span>
          </div>
          <div class="block-card-body">
            <div v-if="user?.role !== 'patient'" class="field-item">
              <span class="field-label">{{ roleCopy.orgLabel }}</span>
              <div class="field-val font-bold">
                {{ user?.hospital_name || '跨医疗机构统一联合网络' }}
              </div>
            </div>

            <div v-if="user?.role !== 'patient'" class="field-item">
              <span class="field-label">{{ roleCopy.deptLabel }}</span>
              <div class="field-val">
                <el-tag size="small" type="primary" effect="plain">
                  {{ user?.department_name || '综合业务管理中心' }}
                </el-tag>
              </div>
            </div>

            <div class="field-item">
              <span class="field-label">系统安全角色</span>
              <div class="field-val">
                <el-tag size="default" :type="getRoleTagType(user?.role)" effect="light">
                  {{ getRoleName(user?.role) }}
                </el-tag>
              </div>
            </div>

            <div class="field-item">
              <span class="field-label">{{ user?.role === 'patient' ? '建档身份' : '临床职称 / 身份' }}</span>
              <div class="field-val font-bold">
                {{ user?.title || (user?.role === 'patient' ? '实名制就诊人 (持身份证建档)' : '系统工作人员') }}
              </div>
            </div>

            <div v-if="(user?.role === 'doctor' || user?.role === 'technician') && user?.hospital_id" class="field-item">
              <span class="field-label">联盟链节点 MSP</span>
              <div class="field-val font-mono text-muted text-xs">
                Org{{ user.hospital_id }}MSP
              </div>
            </div>
          </div>
        </div>

        <div class="info-block-card">
          <div class="block-card-header">
            <span class="block-title">身份认证与跨院防重名索引</span>
            <el-button
              v-if="user?.id_card || user?.phone"
              link
              type="primary"
              size="small"
              :icon="showSensitiveInfo ? Hide : View"
              style="margin-left: auto;"
              @click="showSensitiveInfo = !showSensitiveInfo"
            >
              {{ showSensitiveInfo ? '隐藏明文' : '查看明文' }}
            </el-button>
          </div>
          <div class="block-card-body">
            <div class="field-item">
              <span class="field-label">居民身份证号</span>
              <div class="field-val contact-val">
                <span class="font-mono text-primary font-bold">
                  {{ displayIdCard }}
                </span>
                <el-button
                  v-if="user?.id_card"
                  link
                  type="primary"
                  size="small"
                  :icon="CopyDocument"
                  title="复制身份证号"
                  @click="emit('copy-text', user.id_card, '身份证号')"
                />
              </div>
            </div>

            <div class="field-item">
              <span class="field-label">关联联系手机</span>
              <div class="field-val contact-val">
                <span class="font-mono font-bold">
                  {{ displayPhone }}
                </span>
                <el-button
                  v-if="user?.phone"
                  link
                  type="primary"
                  size="small"
                  :icon="CopyDocument"
                  title="复制手机号"
                  @click="emit('copy-text', user.phone, '手机号')"
                />
              </div>
            </div>

            <div v-if="user?.role === 'patient'" class="field-item">
              <span class="field-label">跨院病历调阅专属密钥</span>
              <div class="field-val contact-val">
                <span class="font-mono font-bold" style="color: #64748b">
                  {{ user?.has_medical_key ? '已开启加密保护（未保存明文）' : '尚未设置（建议立即设置 6 位专属密钥）' }}
                </span>
                <el-button
                  v-if="!user?.has_medical_key"
                  type="success"
                  link
                  size="small"
                  @click="emit('open-medical-key')"
                >
                  立即设置
                </el-button>
              </div>
            </div>

            <div class="field-item">
              <span class="field-label">跨院防重名索引</span>
              <div class="field-val">
                <el-tag size="small" :type="user?.id_card ? 'success' : 'warning'" effect="plain">
                  {{ user?.id_card ? '已开启跨机构精准唯一匹配' : '待补录身份证号' }}
                </el-tag>
              </div>
            </div>

            <div v-if="user?.role === 'patient'" class="field-item">
              <span class="field-label">急救破窗知情推送</span>
              <div class="field-val text-muted text-xs">
                发生紧急抢救调阅时系统将实时向您推送知情通知
              </div>
            </div>

            <div class="field-item">
              <span class="field-label">系统建档时间</span>
              <div class="field-val text-muted font-mono text-xs">
                {{ formattedCreatedAt }}
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- 账号执业权限与安全合规状态条 -->
    <div class="stats-section">
      <div class="account-security-strip">
        <div class="security-strip-item">
          <span class="strip-label">当前安全角色</span>
          <span class="strip-value">{{ getRoleName(user?.role) }}</span>
        </div>
        <div class="security-strip-divider"></div>
        <div class="security-strip-item">
          <span class="strip-label">{{ roleCopy.stripOrgLabel }}</span>
          <span class="strip-value">
            {{ user?.hospital_name || '医联体可信共享网络' }} · {{ user?.department_name || (user?.role === 'patient' ? '实名就诊档案' : '综合业务管理') }}
          </span>
        </div>
        <div class="security-strip-divider"></div>
        <div class="security-strip-item">
          <span class="strip-label">实名防重名索引</span>
          <span class="strip-value font-mono">{{ user?.id_card ? '已绑定身份证主键' : '待补录身份证号' }}</span>
        </div>
        <div class="security-strip-divider"></div>
        <div class="security-strip-item">
          <span class="strip-label">账号监管状态</span>
          <span class="strip-value" :class="user?.status === 'NORMAL' ? 'text-green' : 'text-amber'">
            {{ user?.status === 'NORMAL' ? roleCopy.normalStatusText : '监管受限状态' }}
          </span>
        </div>
      </div>
    </div>

    <!-- 患者个人急救健康档案 -->
    <div v-if="user?.role === 'patient'" class="profile-card" style="margin-top: 18px;">
      <div style="display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 12px; margin-bottom: 14px;">
        <div>
          <h3 style="margin: 0; font-size: 16px; font-weight: 700; color: #0f172a;">个人急救健康档案</h3>
          <p style="margin: 4px 0 0; font-size: 12.5px; color: #64748b;">
            供急诊医生抢救时快速核验血型、过敏史、既往慢病及紧急家属联系方式；保存后自动记录最新编辑人身份
          </p>
        </div>
        <el-button type="primary" :icon="Edit" @click="emit('open-emergency-profile')">
          维护急救档案
        </el-button>
      </div>

      <div style="display: flex; align-items: center; flex-wrap: wrap; gap: 8px; padding: 8px 12px; margin-bottom: 14px; border-radius: 8px; background: #f4f9ff; border: 1px solid #dbeafe; font-size: 12.5px; color: #334155;">
        <strong style="color: #1e3a5f;">最近编辑溯源：</strong>
        <template v-if="user?.emergency_profile_editor">
          <el-tag
            size="small"
            :type="user.emergency_profile_editor.role === 'doctor' ? 'primary' : 'success'"
            effect="light"
            disable-transitions
          >
            {{ user.emergency_profile_editor.role === 'doctor' ? '医生核验' : '患者自填' }}
          </el-tag>
          <span>{{ formatEmergencyEditorLabel(user.emergency_profile_editor) }}</span>
          <span v-if="user.emergency_profile_editor.updated_at" style="color: #64748b;">
            · {{ user.emergency_profile_editor.updated_at }}
          </span>
        </template>
        <span v-else style="color: #b45309;">尚未登记急救档案，建议立即完善以保障急诊救治安全</span>
      </div>

      <div class="info-blocks-grid">
        <div class="info-block-card">
          <div class="block-card-body">
            <div class="field-item">
              <span class="field-label">ABO / Rh 血型</span>
              <div class="field-val font-bold">
                <el-tag
                  size="small"
                  :type="normalizeClinicalValue(user?.blood_type) ? 'primary' : 'warning'"
                  effect="plain"
                  disable-transitions
                >
                  {{ normalizeClinicalValue(user?.blood_type) || '未登记（输血前须现场复核）' }}
                </el-tag>
              </div>
            </div>
            <div class="field-item">
              <span class="field-label">药物过敏史</span>
              <div class="field-val">
                <el-tag
                  size="small"
                  :type="patientAllergyState === 'danger' ? 'danger' : (patientAllergyState === 'safe' ? 'success' : 'warning')"
                  effect="light"
                  disable-transitions
                >
                  {{ patientAllergyState === 'danger' ? user?.allergies : (patientAllergyState === 'safe' ? (user?.allergies || '无已知药物过敏史') : '未登记 · 须核实') }}
                </el-tag>
              </div>
            </div>
          </div>
        </div>

        <div class="info-block-card">
          <div class="block-card-body">
            <div class="field-item">
              <span class="field-label">既往重大慢病 / 基础病</span>
              <div class="field-val">
                {{ normalizeClinicalValue(user?.chronic_diseases) || '暂未登记' }}
              </div>
            </div>
            <div class="field-item">
              <span class="field-label">紧急家属联系人 / 电话</span>
              <div class="field-val">
                {{ normalizeClinicalValue(user?.emergency_contact) || '未登记' }}
                <span v-if="normalizeClinicalValue(user?.emergency_phone)" class="font-mono" style="margin-left: 8px; color: #0369a1;">
                  {{ user?.emergency_phone }}
                </span>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { Edit, Lock, Camera, CopyDocument, Key, View, Hide } from '@element-plus/icons-vue'
import type { User } from '@/types'
import {
  normalizeClinicalValue,
  resolveAllergyState,
  formatEmergencyEditorLabel,
} from '@/utils/emergencyPatientUtils'
import {
  getRoleTagType,
  getRoleName,
  formatProfileCreatedAt,
  maskIdCardNumber,
  maskPhoneNumber,
  type RoleProfileCopy,
} from '@/utils/userProfileUtils'

const props = defineProps<{
  user: User | null
  loading: boolean
  roleCopy: RoleProfileCopy
  userInitials: string
  avatarGradient: string
}>()

const emit = defineEmits<{
  (e: 'open-avatar'): void
  (e: 'open-edit'): void
  (e: 'open-medical-key'): void
  (e: 'open-password'): void
  (e: 'open-emergency-profile'): void
  (e: 'copy-text', text: string, label: string): void
}>()

const showSensitiveInfo = ref(false)

const displayIdCard = computed(() => {
  const raw = props.user?.id_card
  if (!raw) return '尚未录入'
  return showSensitiveInfo.value ? raw : maskIdCardNumber(raw)
})

const displayPhone = computed(() => {
  const raw = props.user?.phone
  if (!raw) return '尚未绑定'
  return showSensitiveInfo.value ? raw : maskPhoneNumber(raw)
})

const formattedCreatedAt = computed(() => formatProfileCreatedAt(props.user?.created_at))
const patientAllergyState = computed(() => resolveAllergyState(props.user))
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
.profile-hero-section { display: flex; align-items: center; gap: 24px; flex-wrap: wrap; }
.avatar-col { flex-shrink: 0; display: flex; flex-direction: column; align-items: center; gap: 6px; cursor: pointer; }
.user-avatar-circle { width: 76px; height: 76px; border-radius: 8px; position: relative; display: flex; align-items: center; justify-content: center; border: 2px solid #e2e8f0; transition: border-color 0.2s ease; overflow: hidden; }
.avatar-col:hover .user-avatar-circle { border-color: var(--mt-primary, #0284c7); }
.user-avatar-img { width: 100%; height: 100%; object-fit: cover; display: block; }
.user-avatar-text { font-size: 28px; font-weight: 700; color: #ffffff; }
.avatar-hover-overlay { position: absolute; inset: 0; background: rgba(15, 23, 42, 0.65); color: #ffffff; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 2px; opacity: 0; transition: opacity 0.2s ease; border-radius: 6px; }
.avatar-col:hover .avatar-hover-overlay { opacity: 1; }
.camera-icon { font-size: 20px; }
.change-hint-text { font-size: 11px; font-weight: 600; }
.change-avatar-btn { font-size: 12px; font-weight: 600; padding: 0; }
.identity-col { flex: 1; display: flex; flex-direction: column; gap: 10px; min-width: 280px; }
.identity-name-row { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; }
.user-title-name { margin: 0; font-size: 22px; font-weight: 700; color: #0f172a; }
.role-badge { font-weight: 600; border-radius: 6px; font-size: 12px; padding: 0 8px; height: 24px; line-height: 24px; }
.status-tag { display: inline-flex; align-items: center; gap: 5px; font-size: 12px; font-weight: 600; border-radius: 12px; padding: 0 10px; height: 24px; }
.status-dot { width: 6px; height: 6px; border-radius: 50%; background: #10b981; display: inline-block; }
.dot-danger { background: #ef4444; }
.identity-sub-row { display: flex; align-items: center; flex-wrap: wrap; gap: 16px; font-size: 13px; }
.identity-chip { display: inline-flex; align-items: center; gap: 6px; }
.chip-label { color: #64748b; font-weight: 500; }
.chip-val { color: #1e293b; font-weight: 600; }
.font-mono { font-family: 'JetBrains Mono', Consolas, Monaco, monospace; }
.emp-code { background: #f1f5f9; padding: 2px 8px; border-radius: 4px; font-family: var(--mt-font-mono, 'JetBrains Mono', Consolas, Monaco, monospace); font-weight: 600; color: var(--mt-primary, #0284c7); border: 1px solid #e2e8f0; }
.dept-bar { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; font-size: 13px; }
.dept-label { color: #64748b; font-weight: 500; }
.dept-pill { display: inline-flex; align-items: center; gap: 6px; background: var(--mt-primary-soft, #f0f9ff); border: 1px solid var(--mt-primary-border, #bae6fd); padding: 3px 10px; border-radius: 4px; }
.dept-name { font-weight: 600; color: #1e293b; }
.title-tag { height: 20px; line-height: 18px; padding: 0 6px; font-size: 11px; }
.actions-col { display: flex; align-items: center; gap: 10px; align-self: flex-start; padding-top: 4px; }
.btn-action-primary, .btn-action-secondary { border-radius: 6px; font-weight: 600; padding: 8px 14px; }
.profile-divider { margin: 16px 0; border-color: #f1f5f9; }
.info-blocks-grid { display: grid; grid-template-columns: repeat(2, 1fr); gap: 16px; }
@media (max-width: 880px) { .info-blocks-grid { grid-template-columns: 1fr; gap: 12px; } }
.info-block-card { background: #f8fafc; border: 1px solid #e2e8f0; border-radius: 6px; padding: 14px 18px; display: flex; flex-direction: column; }
.info-block-card:hover { border-color: #cbd5e1; }
.block-card-header { display: flex; align-items: center; gap: 8px; padding-bottom: 10px; border-bottom: 1px solid #e2e8f0; margin-bottom: 4px; }
.block-title { font-size: 14px; font-weight: 700; color: #1e293b; }
.block-card-body { display: flex; flex-direction: column; }
.field-item { display: flex; align-items: center; justify-content: space-between; gap: 14px; padding: 8px 0; border-bottom: 1px dashed #e2e8f0; font-size: 13px; min-height: 36px; }
.field-item:last-child { border-bottom: none; padding-bottom: 2px; }
.field-label { color: #64748b; font-weight: 500; flex-shrink: 0; min-width: 110px; }
.field-val { color: #1e293b; }
.contact-val { display: inline-flex; align-items: center; gap: 8px; }
.font-bold { font-weight: 600; }
.text-primary { color: var(--mt-primary, #0284c7); }
.text-muted { color: #94a3b8; }
.text-xs { font-size: 12px; }
.stats-section { margin-top: 16px; }
.account-security-strip { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 12px; min-height: 46px; padding: 10px 18px; background: #ffffff; border: 1px solid var(--mt-border-base, #e2e8f0); border-radius: 6px; }
.security-strip-item { display: flex; align-items: center; gap: 8px; font-size: 13px; }
.strip-label { color: #64748b; font-weight: 500; }
.strip-value { color: #0f172a; font-weight: 600; }
.security-strip-divider { width: 1px; height: 18px; background: #e2e8f0; }
.text-green { color: var(--mt-success, #059669); }
.text-amber { color: var(--mt-warning, #d97706); }
</style>
