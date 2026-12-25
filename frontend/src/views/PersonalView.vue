<template>
  <div class="personal-container">
    <!-- Hero 渐变横幅 -->
    <div class="hero-header">
      <div class="header-left">
        <div class="header-icon-ring">
          <el-icon><UserIcon /></el-icon>
        </div>
        <div>
          <h1 class="page-title">个人中心</h1>
          <p class="page-sub">{{ roleCopy.heroSubtitle }}</p>
        </div>
      </div>
      <div :class="['header-right-chip', `is-${identityAnchorBadge.level}`]">
        <span class="chain-status-dot"></span>
        <span>{{ identityAnchorBadge.label }}</span>
      </div>
    </div>

    <!-- 强制改密引导提示横幅 -->
    <el-alert
      v-if="auth.user?.must_change_pwd"
      title="首次登录或管理员已重置密码，请先修改登录密码后解锁全部功能"
      type="warning"
      show-icon
      :closable="false"
      style="margin-bottom: 16px;"
    >
      <template #default>
        <span>为保障医疗数据访问安全，请立即设置全新的强登录密码（至少 8 位且包含字母与数字），改密完成后当前会话将自动续期并解锁系统功能。</span>
        <el-button type="warning" size="small" style="margin-left: 12px;" @click="openPassDialog">
          立即修改密码
        </el-button>
      </template>
    </el-alert>

    <!-- 所属医疗机构停用警示横幅 -->
    <el-alert
      v-if="auth.user?.hospital_status === 0"
      type="error"
      show-icon
      :closable="false"
      style="margin-bottom: 16px;"
      :title="`您所属医疗机构（${auth.user?.hospital_name || '当前机构'}）已被管理员停用，当前仅可查看个人档案，临床接诊、检查回传与病历调阅已暂停`"
    />

    <PersonalIdentityCards
      :user="auth.user"
      :loading="loading"
      :role-copy="roleCopy"
      :user-initials="userInitials"
      :avatar-gradient="avatarGradient"
      @open-avatar="avatarDialogRef?.open()"
      @open-edit="securityDialogsRef?.openEditDialog()"
      @open-medical-key="securityDialogsRef?.openMedicalKeyDialog()"
      @open-password="openPassDialog"
      @open-emergency-profile="emergencyProfileDialogVisible = true"
      @copy-text="copyText"
    />

    <PersonalAccountRequestsCard
      v-if="isGovernedStaff"
      ref="accountRequestsRef"
      :user="auth.user"
    />

    <PersonalSecurityDialogs
      ref="securityDialogsRef"
      v-model:edit-visible="editVisible"
      v-model:pass-visible="passVisible"
      v-model:medical-key-visible="medicalKeyVisible"
      :user="auth.user"
      :is-governed-staff="isGovernedStaff"
      @user-updated="(u) => auth.setUser(u)"
      @password-changed="onPasswordChanged"
      @medical-key-updated="onMedicalKeyUpdated"
      @jump-identity-request="accountRequestsRef?.openIdentityReqDialog()"
    />

    <PersonalAvatarDialog
      ref="avatarDialogRef"
      v-model="avatarDialogVisible"
      :user="auth.user"
      :user-initials="userInitials"
      :avatar-gradient="avatarGradient"
      @user-updated="(u) => auth.setUser(u)"
    />

    <EmergencyProfileEditDialog
      v-if="auth.user?.role === 'patient'"
      v-model="emergencyProfileDialogVisible"
      mode="patient"
      :initial-profile="auth.user"
      :saving="savingEmergencyProfile"
      @submit="handleSaveMyEmergencyProfile"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { User as UserIcon } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import { getMeApi, updateMyEmergencyProfileApi, getBlockchainStatusApi } from '@/api'
import type { BlockchainStatus, UpdateEmergencyProfileReq, User } from '@/types'
import EmergencyProfileEditDialog from '@/components/EmergencyProfileEditDialog.vue'
import PersonalIdentityCards from './personal/PersonalIdentityCards.vue'
import PersonalAccountRequestsCard from './personal/PersonalAccountRequestsCard.vue'
import PersonalSecurityDialogs from './personal/PersonalSecurityDialogs.vue'
import PersonalAvatarDialog from './personal/PersonalAvatarDialog.vue'
import { getRoleProfileCopy } from '@/utils/userProfileUtils'
import { isErrorToastShown, extractApiErrorMessage } from '@/utils/passwordPolicy'
import { copyTextToClipboard } from '@/utils/clipboardToast'
import { useAuthStore } from '@/stores/auth'
import { useSSE } from '@/composables/useSSE'

const auth = useAuthStore()
const { connect: connectSSE } = useSSE()
const loading = ref(false)

const editVisible = ref(false)
const passVisible = ref(false)
const medicalKeyVisible = ref(false)
const avatarDialogVisible = ref(false)
const emergencyProfileDialogVisible = ref(false)
const savingEmergencyProfile = ref(false)

const securityDialogsRef = ref<InstanceType<typeof PersonalSecurityDialogs> | null>(null)
const avatarDialogRef = ref<InstanceType<typeof PersonalAvatarDialog> | null>(null)
const accountRequestsRef = ref<InstanceType<typeof PersonalAccountRequestsCard> | null>(null)

const isGovernedStaff = computed(() => {
  const role = auth.user?.role || ''
  return role === 'doctor' || role === 'technician' || role === 'supervisor'
})

const chainStatus = ref<BlockchainStatus | null>(null)
const chainStatusChecked = ref(false)

const identityAnchorBadge = computed(() => {
  const userStatus = auth.user?.status
  if (userStatus === 'DISABLED') return { label: '账号已停用 · 链上权限冻结', level: 'danger' }
  if (userStatus === 'RESTRICTED') return { label: '账号受限 · 仅限只读访问', level: 'warning' }
  if (!chainStatusChecked.value) return { label: '联盟链节点状态检测中...', level: 'neutral' }
  if (chainStatus.value?.connected && chainStatus.value.mode !== 'mock') {
    return { label: `Fabric 实网身份在线 · 块高 #${chainStatus.value.latest_block || 0}`, level: 'success' }
  }
  if (chainStatus.value?.mode === 'mock') return { label: '本地沙盒账本模式（非实网节点）', level: 'warning' }
  return { label: '联盟链节点离线 · 本地身份就绪', level: 'danger' }
})

const roleCopy = computed(() => getRoleProfileCopy(auth.user?.role))

const userInitials = computed(() => (auth.user?.real_name || auth.user?.username || '用').slice(0, 1).toUpperCase())

const avatarGradient = computed(() => {
  const role = auth.user?.role
  if (role === 'doctor') return '#0284c7'
  if (role === 'technician') return '#0891b2'
  if (role === 'patient') return '#059669'
  if (role === 'supervisor') return '#475569'
  if (role === 'admin') return '#0369a1'
  return '#0284c7'
})

function openPassDialog() {
  securityDialogsRef.value?.openPassDialog()
}

function onPasswordChanged(payload: { token?: string; user?: User }) {
  if (payload.token) auth.setToken(payload.token)
  if (payload.user) {
    auth.setUser({ ...(auth.user || {}), ...payload.user, must_change_pwd: false })
  } else if (auth.user) {
    auth.setUser({ ...auth.user, must_change_pwd: false })
  }
  if (payload.token) connectSSE(payload.token)
}

function onMedicalKeyUpdated() {
  if (auth.user) auth.setUser({ ...auth.user, has_medical_key: true })
}

async function copyText(text: string, label: string) {
  if (!text) return
  const ok = await copyTextToClipboard(text)
  if (ok) ElMessage.success(`已复制${label}到剪贴板`)
  else ElMessage.warning(`浏览器暂不支持自动复制，请手动复制${label}`)
}

async function handleSaveMyEmergencyProfile(payload: UpdateEmergencyProfileReq) {
  savingEmergencyProfile.value = true
  try {
    const res = await updateMyEmergencyProfileApi(payload)
    if (res?.code === 200 && res.data) {
      auth.setUser(res.data)
      emergencyProfileDialogVisible.value = false
      ElMessage.success('个人急救健康档案已保存')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '保存个人急救健康档案失败'))
    }
  } finally {
    savingEmergencyProfile.value = false
  }
}

onMounted(async () => {
  if (auth.user?.must_change_pwd) openPassDialog()
  try {
    const meRes = await getMeApi({ silent: true })
    if (meRes.code === 200 && meRes.data) auth.setUser(meRes.data)
  } catch {
    // 全局拦截器处理 401/403
  }
  try {
    const stRes = await getBlockchainStatusApi({ silent: true })
    if (stRes?.data?.mode) chainStatus.value = stRes.data
  } catch {
    chainStatus.value = null
  } finally {
    chainStatusChecked.value = true
  }
})
</script>

<style scoped src="./PersonalView.css"></style>
