<template>
  <div class="login-container">
    <!-- 顶部通栏导航 -->
    <header class="top-nav">
      <div class="nav-brand">
        <img src="/emblem.png" class="brand-logo" alt="MedTrust 徽标" />
        <div class="brand-text">
          <span class="brand-name">MedTrust</span>
          <span class="brand-sep" aria-hidden="true"></span>
          <span class="brand-sub">医疗数据可信共享平台 2.0</span>
        </div>
      </div>

      <div class="nav-right">
        <div
          class="chain-pill"
          :class="chainConnected ? 'is-live' : 'is-standby'"
          :title="chainStatusTitle"
        >
          <span class="chain-dot" aria-hidden="true"></span>
          <span class="chain-text">{{ chainStatusText }}</span>
        </div>
        <span class="nav-divider" aria-hidden="true"></span>
        <button type="button" class="nav-link-btn" @click="handleInstitutionAppeal">
          机构入驻/申诉
        </button>
      </div>
    </header>

    <!-- 中央主体：左视觉叙事 + 右悬浮磨砂认证舱 -->
    <div class="main-content">
      <!-- 左侧 Hero 区域（靠上布局，让底部现代医院园区实景完整呈现） -->
      <section class="hero-area" aria-label="平台简介与核心能力">
        <div class="hero-eyebrow">
          <span class="eyebrow-dot" aria-hidden="true"></span>
          <span>Hyperledger Fabric 联盟链 · IPFS 密文隔离存证</span>
        </div>

        <h1 class="hero-title">
          医疗数据可信共享，<br />
          始于每一次严谨授权。
        </h1>

        <p class="hero-subtitle">
          面向跨院区医联体临床协同，以链下密文隔离存储与联盟链账本锚定守护患者隐私，让每一次病历调阅都有据可查、可信可控。
        </p>

        <!-- 三列磨砂瓷白特性卡（克制矢量图标，高对比度易读） -->
        <div class="feature-grid" role="list" aria-label="核心安全与业务能力">
          <article
            v-for="item in featureCards"
            :key="item.title"
            class="feature-card"
            role="listitem"
          >
            <div class="feature-icon" :class="item.tone" aria-hidden="true">
              <el-icon><component :is="item.icon" /></el-icon>
            </div>
            <h2 class="feature-title">{{ item.title }}</h2>
            <p class="feature-desc">{{ item.desc }}</p>
          </article>
        </div>
      </section>

      <!-- 右侧悬浮磨砂白瓷登录/建档舱 (.login-glass-card) -->
      <main class="login-glass-card" aria-label="身份认证与患者自主建档">
        <!-- 顶部真实功能模式切换分段胶囊 -->
        <div class="mode-segmented" role="tablist" aria-label="认证模式切换">
          <button
            type="button"
            role="tab"
            class="seg-btn"
            :class="{ 'is-active': mode === 'login' }"
            :aria-selected="mode === 'login'"
            @click="switchToLogin"
          >
            <el-icon><User /></el-icon>
            <span>账号登录</span>
          </button>
          <button
            type="button"
            role="tab"
            class="seg-btn"
            :class="{ 'is-active': mode === 'register' }"
            :aria-selected="mode === 'register'"
            @click="switchToRegister"
          >
            <el-icon><Edit /></el-icon>
            <span>患者建档</span>
          </button>
        </div>

        <transition name="card-fade" mode="out-in">
          <!-- 登录模式 -->
          <div v-if="mode === 'login'" key="login-mode" class="auth-body">
            <div class="card-header">
              <h2>欢迎登录</h2>
              <p>使用机构执业账号或个人健康档案账号登录 MedTrust</p>
            </div>

            <form class="auth-form" @submit.prevent="handleLogin">
              <div class="field-block">
                <label class="field-label" for="login-username">账号</label>
                <el-form-item class="bare-item">
                  <el-input
                    id="login-username"
                    v-model="username"
                    placeholder="请输入账号名 / 执业医生证号 / 健康档案号"
                    :prefix-icon="User"
                    size="large"
                    clearable
                    autocomplete="username"
                  />
                </el-form-item>
              </div>

              <div class="field-block">
                <label class="field-label" for="login-password">密码</label>
                <el-form-item class="bare-item">
                  <el-input
                    id="login-password"
                    v-model="password"
                    type="password"
                    placeholder="请输入系统登录密码"
                    :prefix-icon="Lock"
                    size="large"
                    show-password
                    autocomplete="current-password"
                  />
                </el-form-item>
              </div>

              <div class="field-block">
                <label class="field-label" for="login-captcha">安全验证码</label>
                <el-form-item class="bare-item">
                  <div class="captcha-wrapper">
                    <el-input
                      id="login-captcha"
                      v-model="captchaAnswer"
                      placeholder="请输入计算结果"
                      :prefix-icon="Finished"
                      size="large"
                      class="captcha-input"
                      autocomplete="off"
                    />
                    <div
                      class="captcha-img-container"
                      role="button"
                      tabindex="0"
                      aria-label="刷新图形验证码"
                      title="点击刷新验证码"
                      @click="fetchCaptcha"
                      @keydown.enter.prevent="fetchCaptcha"
                      @keydown.space.prevent="fetchCaptcha"
                    >
                      <img
                        v-if="captchaImg"
                        :src="captchaImg"
                        alt="验证码"
                        class="captcha-img"
                      />
                      <span
                        v-if="captchaImg"
                        class="captcha-refresh-hint"
                        aria-hidden="true"
                      >
                        <el-icon><Refresh /></el-icon>
                        <span>点击刷新</span>
                      </span>
                      <span v-else-if="captchaLoading" class="captcha-loading">
                        <el-icon class="is-loading"><Loading /></el-icon>
                        加载中
                      </span>
                      <span v-else class="captcha-loading is-retry">
                        <el-icon><Refresh /></el-icon>
                        点击刷新
                      </span>
                    </div>
                  </div>
                </el-form-item>
              </div>

              <div class="form-aux-row">
                <el-checkbox v-model="rememberUsername">记住账号</el-checkbox>
                <button type="button" class="forgot-link-btn" @click="handleForgotPwd">
                  忘记密码？
                </button>
              </div>

              <el-button
                type="primary"
                class="login-btn"
                :loading="loading"
                native-type="submit"
              >
                <span class="btn-content">
                  <span>安全登录</span>
                  <el-icon v-if="!loading" class="btn-arrow"><Right /></el-icon>
                </span>
              </el-button>
            </form>

            <div class="card-footer">
              <div class="register-footer">
                <span>还没有个人健康档案？</span>
                <el-link class="accent-link" underline="never" @click="switchToRegister">
                  立即自主注册建档
                </el-link>
              </div>
              <p class="role-caption">
                支持执业医生、医技科室、就诊患者与监管专员登录；临床执业及监管账号由医院管理员核验开设。
              </p>

              <div v-if="enableDemoAccounts" class="demo-panel">
                <button
                  type="button"
                  class="demo-toggle-btn"
                  :aria-expanded="demoDrawerOpen"
                  aria-controls="demo-account-drawer"
                  @click="demoDrawerOpen = !demoDrawerOpen"
                >
                  <span>演示账号一键填充</span>
                  <el-icon class="demo-chevron" :class="{ 'is-open': demoDrawerOpen }">
                    <ArrowDown />
                  </el-icon>
                </button>
                <div
                  v-show="demoDrawerOpen"
                  id="demo-account-drawer"
                  class="demo-grid"
                  role="group"
                  aria-label="演示角色账号快捷填充"
                >
                  <button
                    v-for="item in demoAccounts"
                    :key="item.username"
                    type="button"
                    class="demo-chip"
                    :title="`填充 ${item.username}（${item.hint}）`"
                    @click="fillDemoAccount(item)"
                  >
                    <span class="demo-chip-role">{{ item.roleLabel }}</span>
                    <span class="demo-chip-user">{{ item.username }}</span>
                  </button>
                </div>
              </div>
            </div>
          </div>

          <!-- 患者自主建档模式 -->
          <div v-else key="register-mode" class="auth-body auth-body--register">
            <div class="card-header card-header--compact">
              <h2>患者自主建档注册</h2>
              <p>创建个人跨院电子健康档案访问账号</p>
            </div>

            <div class="reg-notice" role="note">
              <el-icon class="notice-icon"><InfoFilled /></el-icon>
              <span>仅限就诊患者自主建档；临床执业医生及监管专员账号须由医院管理员核验开设。</span>
            </div>

            <el-form
              :model="regForm"
              label-position="top"
              class="auth-form reg-form"
              @submit.prevent="handleRegister"
            >
              <el-row :gutter="10">
                <el-col :span="12">
                  <el-form-item label="真实姓名" required class="reg-form-item">
                    <el-input
                      v-model="regForm.real_name"
                      placeholder="就诊人真实姓名"
                      :prefix-icon="User"
                    />
                  </el-form-item>
                </el-col>
                <el-col :span="12">
                  <el-form-item label="登录账号" required class="reg-form-item">
                    <el-input
                      v-model="regForm.username"
                      placeholder="如 pat_wang"
                      :prefix-icon="Edit"
                    />
                  </el-form-item>
                </el-col>
              </el-row>

              <el-row :gutter="10">
                <el-col :span="13">
                  <el-form-item label="居民身份证号" required class="reg-form-item">
                    <el-input
                      v-model="regForm.id_card"
                      placeholder="18位居民身份证号"
                      :prefix-icon="CreditCard"
                      maxlength="18"
                    />
                  </el-form-item>
                </el-col>
                <el-col :span="11">
                  <el-form-item label="联系手机号" required class="reg-form-item">
                    <el-input
                      v-model="regForm.phone"
                      placeholder="11位手机号"
                      :prefix-icon="Iphone"
                      maxlength="11"
                    />
                  </el-form-item>
                </el-col>
              </el-row>

              <p class="reg-tip">
                用于跨院防重名精准索引档案，急诊破窗时实时推送知情预警。
              </p>

              <el-row :gutter="10">
                <el-col :span="12">
                  <el-form-item label="设置密码" required class="reg-form-item">
                    <el-input
                      v-model="regForm.password"
                      type="password"
                      placeholder="至少8位含字母数字"
                      :prefix-icon="Lock"
                      show-password
                    />
                  </el-form-item>
                </el-col>
                <el-col :span="12">
                  <el-form-item label="确认密码" required class="reg-form-item">
                    <el-input
                      v-model="regForm.confirm_password"
                      type="password"
                      placeholder="再次输入密码"
                      :prefix-icon="Lock"
                      show-password
                    />
                  </el-form-item>
                </el-col>
              </el-row>

              <!-- 实时密码强度校验条 -->
              <div class="pwd-meter" aria-live="polite">
                <div class="pwd-track">
                  <span
                    v-for="idx in 3"
                    :key="idx"
                    class="pwd-seg"
                    :class="idx <= passwordStrength.level ? `is-${passwordStrength.tone}` : ''"
                  ></span>
                </div>
                <div class="pwd-meta">
                  <span class="pwd-checks">
                    <span :class="{ 'is-met': passwordStrength.hasMinLen }">至少 8 位</span>
                    <span :class="{ 'is-met': passwordStrength.hasLetter }">含字母</span>
                    <span :class="{ 'is-met': passwordStrength.hasDigit }">含数字</span>
                  </span>
                  <span class="pwd-grade" :class="`is-${passwordStrength.tone}`">
                    {{ passwordStrength.label }}
                  </span>
                </div>
              </div>

              <el-form-item label="安全验证码" required class="reg-form-item">
                <div class="captcha-wrapper">
                  <el-input
                    id="register-captcha"
                    v-model="captchaAnswer"
                    placeholder="请输入计算结果"
                    :prefix-icon="Finished"
                    size="large"
                    class="captcha-input"
                    autocomplete="off"
                  />
                  <div
                    class="captcha-img-container"
                    role="button"
                    tabindex="0"
                    aria-label="刷新图形验证码"
                    title="点击刷新验证码"
                    @click="fetchCaptcha"
                    @keydown.enter.prevent="fetchCaptcha"
                    @keydown.space.prevent="fetchCaptcha"
                  >
                    <img
                      v-if="captchaImg"
                      :src="captchaImg"
                      alt="验证码"
                      class="captcha-img"
                    />
                    <span
                      v-if="captchaImg"
                      class="captcha-refresh-hint"
                      aria-hidden="true"
                    >
                      <el-icon><Refresh /></el-icon>
                      <span>点击刷新</span>
                    </span>
                    <span v-else-if="captchaLoading" class="captcha-loading">
                      <el-icon class="is-loading"><Loading /></el-icon>
                      加载中
                    </span>
                    <span v-else class="captcha-loading is-retry">
                      <el-icon><Refresh /></el-icon>
                      点击刷新
                    </span>
                  </div>
                </div>
              </el-form-item>

              <el-button
                type="primary"
                class="login-btn"
                :loading="regLoading"
                native-type="submit"
              >
                完成自主建档
              </el-button>
            </el-form>

            <div class="register-footer register-footer--reg">
              <span>已有健康档案账号？</span>
              <el-link class="accent-link" underline="never" @click="switchToLogin">
                返回系统登录
              </el-link>
            </div>
          </div>
        </transition>
      </main>
    </div>

    <!-- 底部通栏磨砂状态栏 -->
    <footer class="bottom-bar">
      <div class="bottom-left">
        <span class="bottom-strong">跨院互认网络</span>
        <span class="bottom-dot" aria-hidden="true">·</span>
        <span>支持区域医联体与各级医疗机构协同接入</span>
      </div>

      <div class="bottom-center">
        <span>可信身份鉴权 · 多机构资质认证 · 全链路合规审计</span>
      </div>

      <div class="bottom-right">
        <span>MedTrust 医疗数据可信共享平台 · v2.0</span>
        <span class="bottom-sep" aria-hidden="true">|</span>
        <button type="button" class="bottom-link-btn" @click="handleComplianceInfo">
          安全合规说明
        </button>
      </div>
    </footer>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, watch, nextTick } from 'vue'
import type { Component } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import {
  User,
  Lock,
  Share,
  CreditCard,
  Iphone,
  Edit,
  Finished,
  Loading,
  Refresh,
  FirstAidKit,
  InfoFilled,
  Right,
  ArrowDown,
} from '@element-plus/icons-vue'
import { ElMessage, ElNotification, ElMessageBox } from 'element-plus'
import { getCaptchaApi, loginApi, registerApi, getBlockchainStatusApi } from '../api'
import { useAuthStore } from '../stores/auth'
import type { BlockchainStatus } from '../types'
import {
  validatePasswordStrength,
  isErrorToastShown,
  extractApiErrorMessage,
} from '../utils/passwordPolicy'

interface FeatureCardItem {
  title: string
  desc: string
  icon: Component
  tone: 'tone-blue' | 'tone-teal' | 'tone-coral'
}

interface RegisterFormState {
  real_name: string
  username: string
  id_card: string
  phone: string
  password: string
  confirm_password: string
}

interface PasswordStrengthState {
  level: 0 | 1 | 2 | 3
  tone: 'idle' | 'weak' | 'medium' | 'strong'
  label: string
  hasMinLen: boolean
  hasLetter: boolean
  hasDigit: boolean
}

interface DemoAccountItem {
  roleLabel: string
  username: string
  password: string
  hint: string
}

const mode = ref<'login' | 'register'>('login')
const demoDrawerOpen = ref<boolean>(false)
const username = ref<string>('')
const password = ref<string>('')
const loading = ref<boolean>(false)
const rememberUsername = ref<boolean>(false)
const captchaImg = ref<string>('')
const captchaToken = ref<string>('')
const captchaAnswer = ref<string>('')
const captchaLoading = ref<boolean>(false)
const regLoading = ref<boolean>(false)
const chainStatus = ref<BlockchainStatus | null>(null)

const router = useRouter()
const route = useRoute()
const auth = useAuthStore()

const regForm = ref<RegisterFormState>({
  real_name: '',
  username: '',
  id_card: '',
  phone: '',
  password: '',
  confirm_password: '',
})

const featureCards: FeatureCardItem[] = [
  {
    title: '端侧密文与链下隔离',
    desc: 'AES-256-GCM 端侧加密写入 IPFS，明文绝不暴露。',
    icon: Lock,
    tone: 'tone-blue',
  },
  {
    title: '联盟链不可篡改存证',
    desc: '数据指纹与授权实时锚定 Fabric，全程可核验。',
    icon: Share,
    tone: 'tone-teal',
  },
  {
    title: '急诊破窗与知情闭环',
    desc: '急危重症即时放行，同步患者预警与监管审计。',
    icon: FirstAidKit,
    tone: 'tone-coral',
  },
]

const enableDemoAccounts = import.meta.env.DEV || import.meta.env.VITE_ENABLE_DEMO_ACCOUNTS === 'true'

const demoAccounts: DemoAccountItem[] = enableDemoAccounts
  ? [
      { roleLabel: '执业医生', username: 'doc_a', password: '123456', hint: '心内科' },
      { roleLabel: '医技科室', username: 'tech_lab_a', password: '123456', hint: '检验科' },
      { roleLabel: '就诊患者', username: 'pat_zhang', password: '123456', hint: '张三' },
      { roleLabel: '监管专员', username: 'supervisor', password: '123456', hint: '合规督察' },
      { roleLabel: '系统管理员', username: 'admin', password: '123456', hint: '平台管理' },
    ]
  : []

const chainConnected = computed<boolean>(() => Boolean(chainStatus.value?.connected))

const chainStatusText = computed<string>(() => {
  if (!chainStatus.value) {
    return 'Fabric 联盟链就绪'
  }
  const label = chainStatus.value.mode === 'mock' ? '联盟链沙箱已连接' : 'Fabric 联盟链已连接'
  if (chainStatus.value.latest_block > 0) {
    return `${label} · 区块 #${chainStatus.value.latest_block}`
  }
  return chainStatus.value.connected ? label : 'Fabric 联盟链待命'
})

const chainStatusTitle = computed<string>(() => {
  if (!chainStatus.value) {
    return 'Hyperledger Fabric 联盟链可信存证通道'
  }
  const network = chainStatus.value.network || 'medtrust-channel'
  return `通道 ${network} · 最新区块高度 #${chainStatus.value.latest_block}`
})

const passwordStrength = computed<PasswordStrengthState>(() => {
  const raw = regForm.value.password.trim()
  const hasMinLen = raw.length >= 8
  const hasLetter = /[A-Za-z]/.test(raw)
  const hasDigit = /\d/.test(raw)

  if (!raw) {
    return {
      level: 0,
      tone: 'idle',
      label: '待设置',
      hasMinLen: false,
      hasLetter: false,
      hasDigit: false,
    }
  }

  const policyError = validatePasswordStrength(raw)
  if (policyError) {
    return {
      level: 1,
      tone: 'weak',
      label: '偏弱',
      hasMinLen,
      hasLetter,
      hasDigit,
    }
  }

  const hasSymbolOrUpper = /[^A-Za-z0-9]/.test(raw) || (/[A-Z]/.test(raw) && /[a-z]/.test(raw))
  if (raw.length >= 12 || hasSymbolOrUpper) {
    return {
      level: 3,
      tone: 'strong',
      label: '安全可靠',
      hasMinLen,
      hasLetter,
      hasDigit,
    }
  }

  return {
    level: 2,
    tone: 'medium',
    label: '符合规范',
    hasMinLen,
    hasLetter,
    hasDigit,
  }
})

async function fetchCaptcha(): Promise<void> {
  if (captchaLoading.value) return
  captchaLoading.value = true
  try {
    const res = await getCaptchaApi()
    if (res.code === 200 && res.data) {
      captchaImg.value = res.data.captcha_img || res.data.captcha_image || ''
      captchaToken.value = res.data.captcha_token || res.data.captcha_id || ''
      captchaAnswer.value = ''
    }
  } catch (err) {
    console.error('Failed to fetch captcha', err)
  } finally {
    captchaLoading.value = false
  }
}

async function fetchChainTelemetry(): Promise<void> {
  try {
    const res = await getBlockchainStatusApi({ silent: true })
    if (res.code === 200 && res.data) {
      chainStatus.value = res.data
    }
  } catch {
    chainStatus.value = null
  }
}

async function clearExistingSessionBeforeLogin(): Promise<void> {
  if (auth.token || sessionStorage.getItem('medtrust_token')) {
    await auth.logout()
  }
}

onMounted(() => {
  if (route.query.force_login === '1' || route.query.force_login === 'true') {
    void clearExistingSessionBeforeLogin()
  }
  const savedUser = localStorage.getItem('medtrust_remembered_username')
  if (savedUser) {
    username.value = savedUser
    rememberUsername.value = true
  }
  void fetchChainTelemetry()
})

watch(
  () => route.fullPath,
  (newPath) => {
    if (newPath && newPath.includes('/login')) {
      void fetchCaptcha()
    }
  },
  { immediate: true }
)

watch(mode, (newMode) => {
  if (newMode === 'login' && !captchaImg.value) {
    void fetchCaptcha()
  }
})

function switchToLogin(): void {
  mode.value = 'login'
}

function switchToRegister(): void {
  regForm.value = {
    real_name: '',
    username: '',
    id_card: '',
    phone: '',
    password: '',
    confirm_password: '',
  }
  mode.value = 'register'
  void fetchCaptcha()
}

function handleInstitutionAppeal(): void {
  ElMessageBox.alert(
    '医联体新增院区接入、执业医生 / 医技科室 / 监管专员账号开设以及 X.509 机构数字证书核验，请联系联盟链治理委员会或本院信息网络中心提交机构入驻与执业资质核验申请。审核通过后由平台管理员统一签发组织身份并启用账号。',
    '机构入驻与资质核验申诉',
    {
      confirmButtonText: '已悉知',
      type: 'info',
      customClass: 'security-notice-box',
    }
  ).catch(() => {})
}

function handleComplianceInfo(): void {
  ElMessageBox.alert(
    'MedTrust 2.0 严格遵循国家网络安全等级保护三级及医疗健康数据安全管理规范：病历正文经 AES-256-GCM 端侧加密后写入 IPFS 链下隔离存储，数据指纹与授权记录实时锚定 Hyperledger Fabric 联盟链账本，并结合 X.509 双向身份核验与全程不可篡改审计确保调阅可信可控。',
    '平台安全与合规说明',
    {
      confirmButtonText: '已悉知',
      type: 'info',
      customClass: 'security-notice-box',
    }
  ).catch(() => {})
}

async function fillDemoAccount(item: DemoAccountItem): Promise<void> {
  username.value = item.username
  password.value = item.password
  ElMessage.info(`已填充${item.roleLabel}演示账号（${item.username}），请输入安全验证码后登录`)
  await nextTick()
  document.getElementById('login-captcha')?.focus()
}

function handleForgotPwd(): void {
  ElMessageBox.alert(
    '根据国家医疗机构网络安全合规规范与等级保护（等保三级）要求，MedTrust 平台不设公开密码重置通道。临床医护人员、医技科室及监管专员如遗忘密码，请携带有效执业证件至医院信息网络中心或医务部申请重置登录凭证；就诊患者可使用建档身份证件至院区便民服务台办理密码找回。',
    '忘记密码与凭证找回说明',
    {
      confirmButtonText: '已悉知',
      type: 'info',
      customClass: 'security-notice-box',
    }
  ).catch(() => {})
}

async function handleLogin(): Promise<void> {
  if (!username.value || !password.value) {
    ElMessage.warning('请输入用户名和密码')
    return
  }
  if (!captchaAnswer.value.trim()) {
    ElMessage.warning('请输入安全验证码计算结果，防止撞库爆破')
    return
  }

  loading.value = true
  try {
    await clearExistingSessionBeforeLogin()
    const res = await loginApi({
      username: username.value,
      password: password.value,
      captcha_answer: captchaAnswer.value.trim(),
      captcha_token: captchaToken.value,
    })

    if (res.code === 200 && res.data) {
      if (rememberUsername.value) {
        localStorage.setItem('medtrust_remembered_username', username.value)
      } else {
        localStorage.removeItem('medtrust_remembered_username')
      }

      auth.setAuth(res.data.token, res.data.user)
      ElMessage.success(`登录成功！欢迎回来，${res.data.user.real_name}`)

      const redirectTarget = typeof route.query.redirect === 'string' ? route.query.redirect : ''
      if (
        redirectTarget &&
        redirectTarget.startsWith('/') &&
        !redirectTarget.startsWith('//') &&
        !redirectTarget.startsWith('/login')
      ) {
        await router.push(redirectTarget)
        return
      }

      const role = res.data.user.role
      if (role === 'doctor') {
        await router.push('/doctor/records')
      } else if (role === 'technician') {
        await router.push('/doctor/lab-center')
      } else if (role === 'patient') {
        await router.push('/patient/records')
      } else if (role === 'supervisor') {
        await router.push('/supervisor/overview')
      } else if (role === 'admin') {
        await router.push('/admin/users')
      } else {
        await router.push('/')
      }
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '登录失败，请检查账号密码'))
    }
    void fetchCaptcha()
  } finally {
    loading.value = false
  }
}

async function handleRegister(): Promise<void> {
  if (!regForm.value.real_name) {
    ElMessage.warning('请填写真实姓名')
    return
  }
  if (!regForm.value.username) {
    ElMessage.warning('请设置登录账号名')
    return
  }
  if (!regForm.value.id_card || regForm.value.id_card.length < 15) {
    ElMessage.warning('请输入正确的18位居民身份证号（防重名建档必需）')
    return
  }
  if (!regForm.value.phone || regForm.value.phone.length < 11) {
    ElMessage.warning('请输入正确的11位手机号码')
    return
  }
  const pwdError = validatePasswordStrength(regForm.value.password)
  if (pwdError) {
    ElMessage.warning(pwdError)
    return
  }
  if (regForm.value.password !== regForm.value.confirm_password) {
    ElMessage.warning('两次输入的密码不一致，请核对')
    return
  }
  if (!captchaAnswer.value.trim()) {
    ElMessage.warning('请输入安全验证码计算结果')
    return
  }

  regLoading.value = true
  try {
    const res = await registerApi({
      real_name: regForm.value.real_name,
      username: regForm.value.username,
      id_card: regForm.value.id_card,
      phone: regForm.value.phone,
      password: regForm.value.password,
      captcha_answer: captchaAnswer.value.trim(),
      captcha_token: captchaToken.value,
    })

    if (res.code === 200) {
      ElNotification({
        title: '建档注册成功',
        message: `恭喜患者 ${res.data?.real_name}，您的健康档案编号为 ${res.data?.user_no}，请使用刚才设置的密码登录！`,
        type: 'success',
        duration: 5000,
      })
      username.value = regForm.value.username
      password.value = ''
      mode.value = 'login'
      void fetchCaptcha()
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '注册失败'))
    }
    void fetchCaptcha()
  } finally {
    regLoading.value = false
  }
}
</script>

<style scoped>
/* ==========================================================================
   MedTrust 2.0 · 现代医院实景地平线 × 悬浮磨砂认证舱
   - 真实建筑摄影底图 + 克制深海天际对比度稳定层（零科幻全息与霓虹特效）
   - 顶部通栏导航 + 左侧三列高对比磨砂特性卡 + 右侧磨砂瓷白登录舱 + 底部通栏状态条
   ========================================================================== */
.login-container {
  position: relative;
  min-height: 100vh;
  width: 100%;
  background-color: #0e3157;
  background-image: url('/images/login-campus-bg.jpg');
  background-size: cover;
  background-position: center bottom;
  background-repeat: no-repeat;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  overflow-x: hidden;
  font-family: var(--mt-font-sans, -apple-system, BlinkMacSystemFont, "PingFang SC", "HarmonyOS Sans SC", "Microsoft YaHei UI", sans-serif);
  -webkit-font-smoothing: antialiased;
  -moz-osx-font-smoothing: grayscale;
}

/* 顶部极轻压暗与左上天际文字对比度稳定层（不遮挡底部现代医院实景） */
.login-container::before {
  content: '';
  position: absolute;
  inset: 0;
  background:
    linear-gradient(180deg, rgba(6, 26, 52, 0.56) 0%, rgba(6, 26, 52, 0.16) 15%, rgba(6, 26, 52, 0) 32%),
    radial-gradient(ellipse 58% 52% at 22% 30%, rgba(6, 25, 48, 0.34) 0%, rgba(6, 25, 48, 0) 74%);
  pointer-events: none;
  z-index: 0;
}

.top-nav,
.main-content,
.bottom-bar {
  position: relative;
  z-index: 2;
}

/* ==========================================================================
   顶部通栏导航
   ========================================================================== */
.top-nav {
  height: 68px;
  padding: 0 clamp(24px, 4vw, 56px);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  flex-shrink: 0;
}

.nav-brand {
  display: flex;
  align-items: center;
  gap: 11px;
}

.brand-logo {
  width: 34px;
  height: 34px;
  object-fit: contain;
  flex-shrink: 0;
  filter: drop-shadow(0 2px 6px rgba(4, 18, 38, 0.35));
}

.brand-text {
  display: flex;
  align-items: center;
  gap: 11px;
}

.brand-name {
  font-size: 20px;
  font-weight: 800;
  letter-spacing: -0.02em;
  color: #ffffff;
}

.brand-sep {
  width: 1px;
  height: 15px;
  background: rgba(255, 255, 255, 0.32);
}

.brand-sub {
  font-size: 14px;
  font-weight: 500;
  color: rgba(241, 245, 249, 0.92);
  white-space: nowrap;
}

.nav-right {
  display: flex;
  align-items: center;
  gap: 14px;
}

.chain-pill {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 5px 12px;
  border-radius: 9999px;
  background: rgba(9, 32, 56, 0.56);
  backdrop-filter: blur(12px);
  -webkit-backdrop-filter: blur(12px);
  border: 1px solid rgba(255, 255, 255, 0.22);
  font-size: 12px;
  font-weight: 500;
  color: #f8fafc;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.chain-pill.is-live {
  background: rgba(6, 56, 52, 0.58);
  border-color: rgba(110, 231, 183, 0.38);
}

.chain-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
}

.chain-pill.is-live .chain-dot {
  background: #34d399;
}

.chain-pill.is-standby .chain-dot {
  background: #7dd3fc;
}

.nav-divider {
  width: 1px;
  height: 13px;
  background: rgba(255, 255, 255, 0.28);
}

.nav-link-btn {
  appearance: none;
  border: none;
  background: transparent;
  padding: 4px 2px;
  font-family: inherit;
  font-size: 13px;
  font-weight: 500;
  color: rgba(248, 250, 252, 0.92);
  cursor: pointer;
  white-space: nowrap;
  transition: opacity 0.16s ease;
}

.nav-link-btn:hover {
  opacity: 0.78;
  text-decoration: underline;
}

/* ==========================================================================
   中央主舞台：左视觉区（上偏留出医院建筑景深） + 右悬浮认证舱
   ========================================================================== */
.main-content {
  flex: 1;
  width: 100%;
  max-width: 1440px;
  margin: 0 auto;
  padding: clamp(14px, 2.6vh, 30px) clamp(28px, 4.5vw, 64px) clamp(18px, 3vh, 36px);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: clamp(32px, 5vw, 84px);
  box-sizing: border-box;
}

/* 左侧 Hero 区域（垂直偏上，为下方现代医院建筑屋顶留足呼吸空间） */
.hero-area {
  flex: 1;
  max-width: 608px;
  align-self: flex-start;
  padding-top: clamp(2px, 1.8vh, 24px);
  min-width: 0;
}

.hero-eyebrow {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 5px 13px;
  border-radius: 9999px;
  background: rgba(8, 30, 56, 0.48);
  backdrop-filter: blur(10px);
  -webkit-backdrop-filter: blur(10px);
  border: 1px solid rgba(186, 230, 253, 0.26);
  font-size: 12.5px;
  font-weight: 500;
  color: #e0f2fe;
  margin-bottom: 14px;
}

.eyebrow-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #38bdf8;
  flex-shrink: 0;
}

.hero-title {
  font-size: clamp(32px, 3vw, 44px);
  font-weight: 700;
  color: #ffffff;
  line-height: 1.2;
  letter-spacing: -0.025em;
  margin: 0 0 14px 0;
  text-shadow: 0 2px 16px rgba(6, 24, 48, 0.28);
}

.hero-subtitle {
  font-size: 14.5px;
  line-height: 1.72;
  color: rgba(241, 245, 249, 0.92);
  margin: 0 0 22px 0;
  max-width: 520px;
  text-shadow: 0 1px 8px rgba(6, 24, 48, 0.22);
}

/* 三列高对比深色半透明毛玻璃特性卡（强化浅蓝天际可读性） */
.feature-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
}

.feature-card {
  padding: 18px 16px 16px;
  border-radius: 15px;
  background: linear-gradient(
    155deg,
    rgba(15, 23, 42, 0.28) 0%,
    rgba(15, 23, 42, 0.36) 52%,
    rgba(12, 32, 62, 0.5) 100%
  );
  backdrop-filter: blur(20px) saturate(1.5);
  -webkit-backdrop-filter: blur(20px) saturate(1.5);
  border: 1px solid rgba(255, 255, 255, 0.38);
  box-shadow:
    0 14px 32px -12px rgba(4, 18, 38, 0.36),
    0 2px 8px rgba(4, 18, 38, 0.16),
    inset 0 1px 0 rgba(255, 255, 255, 0.34),
    inset 0 -1px 0 rgba(255, 255, 255, 0.1);
  transition:
    transform 0.22s cubic-bezier(0.22, 1, 0.36, 1),
    background 0.22s ease,
    border-color 0.22s ease,
    box-shadow 0.22s ease;
}

.feature-card:hover {
  transform: translateY(-2px);
  background: linear-gradient(
    155deg,
    rgba(15, 23, 42, 0.34) 0%,
    rgba(15, 23, 42, 0.42) 52%,
    rgba(12, 32, 62, 0.56) 100%
  );
  border-color: rgba(224, 242, 254, 0.58);
  box-shadow:
    0 18px 38px -10px rgba(4, 18, 38, 0.44),
    0 4px 12px rgba(4, 18, 38, 0.2),
    inset 0 1px 0 rgba(255, 255, 255, 0.44);
}

.feature-icon {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 17px;
  margin-bottom: 12px;
  backdrop-filter: blur(8px);
  -webkit-backdrop-filter: blur(8px);
}

.feature-icon.tone-blue {
  background: rgba(56, 189, 248, 0.22);
  border: 1px solid rgba(125, 211, 252, 0.38);
  color: #bae6fd;
}

.feature-icon.tone-teal {
  background: rgba(45, 212, 191, 0.2);
  border: 1px solid rgba(94, 234, 212, 0.36);
  color: #99f6e4;
}

.feature-icon.tone-coral {
  background: rgba(251, 113, 133, 0.22);
  border: 1px solid rgba(253, 164, 175, 0.38);
  color: #fecdd3;
}

.feature-title {
  font-size: 14px;
  font-weight: 700;
  color: #ffffff;
  line-height: 1.35;
  margin: 0 0 6px 0;
  text-shadow: 0 1px 4px rgba(5, 20, 42, 0.28);
}

.feature-desc {
  font-size: 12px;
  line-height: 1.58;
  color: rgba(241, 245, 249, 0.94);
  margin: 0;
  text-shadow: 0 1px 3px rgba(5, 20, 42, 0.28);
}

/* ==========================================================================
   右侧悬浮磨砂白瓷登录舱 (.login-glass-card)
   ========================================================================== */
.login-glass-card {
  width: clamp(410px, 31vw, 452px);
  flex-shrink: 0;
  padding: 28px 32px 24px;
  border-radius: 20px;
  background: rgba(255, 255, 255, 0.93);
  backdrop-filter: blur(24px) saturate(1.35);
  -webkit-backdrop-filter: blur(24px) saturate(1.35);
  border: 1px solid rgba(255, 255, 255, 0.92);
  box-shadow:
    0 24px 56px -14px rgba(8, 34, 66, 0.24),
    0 6px 18px -4px rgba(8, 34, 66, 0.08);
  box-sizing: border-box;
}

/* 顶部真实功能分段胶囊 */
.mode-segmented {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 3px;
  padding: 4px;
  background: rgba(15, 23, 42, 0.06);
  border-radius: 12px;
  margin-bottom: 22px;
}

.seg-btn {
  appearance: none;
  border: none;
  background: transparent;
  padding: 8px 12px;
  border-radius: 9px;
  font-family: inherit;
  font-size: 13.5px;
  font-weight: 600;
  color: #475569;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  transition: color 0.18s ease, background-color 0.18s ease, box-shadow 0.18s ease;
}

.seg-btn:hover {
  color: #0f172a;
}

.seg-btn.is-active {
  background: #ffffff;
  color: var(--mt-primary, #0369a1);
  box-shadow: 0 2px 6px rgba(15, 23, 42, 0.08), 0 0.5px 1px rgba(15, 23, 42, 0.05);
}

.card-header {
  margin-bottom: 20px;
}

.card-header--compact {
  margin-bottom: 12px;
}

.card-header h2 {
  font-size: 24px;
  font-weight: 700;
  color: #0f172a;
  letter-spacing: -0.02em;
  margin: 0 0 5px 0;
  line-height: 1.25;
}

.card-header p {
  font-size: 13px;
  color: var(--mt-text-muted, #526071);
  margin: 0;
  line-height: 1.5;
}

.field-block {
  margin-bottom: 14px;
}

.field-label {
  display: block;
  font-size: 12.5px;
  font-weight: 600;
  color: #1e293b;
  margin-bottom: 6px;
}

.bare-item {
  margin-bottom: 0;
}

.auth-form :deep(.el-input__wrapper) {
  background-color: #ffffff;
  box-shadow: 0 0 0 1px #cbd5e1 inset !important;
  border-radius: 10px !important;
  padding: 2px 12px;
  transition: box-shadow 0.16s ease;
}

.auth-form :deep(.el-input__wrapper:hover) {
  box-shadow: 0 0 0 1px #64748b inset !important;
}

.auth-form :deep(.el-input__wrapper.is-focus) {
  box-shadow:
    0 0 0 1.5px var(--mt-primary, #0369a1) inset,
    0 0 0 3.5px rgba(3, 105, 161, 0.16) !important;
}

.auth-form :deep(.el-input--large .el-input__wrapper) {
  min-height: 44px;
}

.reg-form :deep(.el-input__wrapper) {
  min-height: 38px;
  border-radius: 9px !important;
}

.captcha-wrapper {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
}

.captcha-input {
  flex: 1;
}

.captcha-img-container {
  position: relative;
  width: 152px;
  height: 44px;
  cursor: pointer;
  border-radius: 10px;
  overflow: hidden;
  border: 1px solid #cbd5e1;
  display: flex;
  align-items: center;
  justify-content: center;
  background: #f0fdf4;
  transition: border-color 0.16s ease, box-shadow 0.16s ease;
  user-select: none;
  flex-shrink: 0;
}

.captcha-img-container:hover,
.captcha-img-container:focus-visible {
  border-color: var(--mt-primary, #0369a1);
  box-shadow: 0 0 0 3px rgba(3, 105, 161, 0.14);
  outline: none;
}

.captcha-img {
  width: 100%;
  height: 100%;
  object-fit: contain;
  display: block;
}

.captcha-refresh-hint {
  position: absolute;
  inset: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  font-size: 12px;
  font-weight: 600;
  color: #ffffff;
  background: rgba(15, 23, 42, 0.62);
  backdrop-filter: blur(2px);
  -webkit-backdrop-filter: blur(2px);
  opacity: 0;
  pointer-events: none;
  transition: opacity 0.16s ease;
}

.captcha-img-container:hover .captcha-refresh-hint,
.captcha-img-container:focus-visible .captcha-refresh-hint {
  opacity: 1;
}

.captcha-loading {
  font-size: 12px;
  color: var(--mt-primary, #0369a1);
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.captcha-loading.is-retry {
  color: var(--mt-text-muted, #526071);
}

.form-aux-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin: 4px 0 18px;
}

.form-aux-row :deep(.el-checkbox__inner) {
  border-radius: 4px;
  border-color: #94a3b8;
}

.form-aux-row :deep(.el-checkbox__label) {
  font-size: 13px;
  color: #334155;
  font-weight: 500;
}

.forgot-link-btn {
  appearance: none;
  border: none;
  background: transparent;
  padding: 2px;
  font-family: inherit;
  font-size: 13px;
  font-weight: 500;
  color: var(--mt-primary, #0369a1);
  cursor: pointer;
}

.forgot-link-btn:hover {
  color: var(--mt-primary-hover, #075985);
  text-decoration: underline;
}

/* 沉稳纯正临床蓝主按钮（严格保留 #0369a1 = rgb(3, 105, 161)，去掉廉价蓝青霓虹渐变） */
.login-btn {
  width: 100%;
  height: 44px;
  border-radius: 10px !important;
  font-size: 15px;
  font-weight: 600;
  letter-spacing: 0.04em;
  background-color: var(--mt-primary, #0369a1) !important;
  border: 1px solid var(--mt-primary, #0369a1) !important;
  color: #ffffff !important;
  box-shadow: 0 4px 12px -2px rgba(3, 105, 161, 0.3) !important;
  transition: background-color 0.16s ease, border-color 0.16s ease, transform 0.12s ease;
}

.login-btn:hover {
  background-color: var(--mt-primary-hover, #075985) !important;
  border-color: var(--mt-primary-hover, #075985) !important;
}

.login-btn:active {
  transform: scale(0.992);
}

.btn-content {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
}

.btn-arrow {
  font-size: 15px;
  transition: transform 0.16s ease;
}

.login-btn:hover .btn-arrow {
  transform: translateX(2px);
}

.card-footer {
  margin-top: 20px;
  padding-top: 16px;
  border-top: 1px solid #e2e8f0;
}

.register-footer {
  display: flex;
  justify-content: center;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  color: var(--mt-text-muted, #526071);
}

.register-footer--reg {
  margin-top: 14px;
}

.accent-link {
  color: var(--mt-primary, #0369a1) !important;
  font-weight: 600;
  font-size: 13px;
  cursor: pointer;
}

.accent-link:hover {
  color: var(--mt-primary-hover, #075985) !important;
  text-decoration: underline;
}

.role-caption {
  margin: 10px 0 0;
  text-align: center;
  font-size: 11.5px;
  line-height: 1.58;
  color: var(--mt-text-muted, #526071);
}

/* 演示账号快捷填充（默认收起，保持企业级简洁观感） */
.demo-panel {
  margin-top: 10px;
  display: flex;
  flex-direction: column;
  align-items: center;
}

.demo-toggle-btn {
  appearance: none;
  border: none;
  background: transparent;
  padding: 4px 10px;
  border-radius: 6px;
  font-family: inherit;
  font-size: 11.5px;
  font-weight: 500;
  color: #64748b;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  transition: color 0.16s ease, background-color 0.16s ease;
}

.demo-toggle-btn:hover {
  color: var(--mt-primary, #0369a1);
  background: rgba(3, 105, 161, 0.06);
}

.demo-chevron {
  font-size: 12px;
  transition: transform 0.18s ease;
}

.demo-chevron.is-open {
  transform: rotate(180deg);
}

.demo-grid {
  width: 100%;
  margin-top: 8px;
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 6px;
}

.demo-chip {
  appearance: none;
  border: 1px solid #e2e8f0;
  background: #f8fafc;
  border-radius: 8px;
  padding: 6px 8px;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 1px;
  font-family: inherit;
  transition: border-color 0.16s ease, background-color 0.16s ease, color 0.16s ease;
}

.demo-chip:hover {
  border-color: var(--mt-primary, #0369a1);
  background: #f0f9ff;
}

.demo-chip-role {
  font-size: 11px;
  font-weight: 600;
  color: #1e293b;
  line-height: 1.3;
  white-space: nowrap;
}

.demo-chip-user {
  font-size: 10.5px;
  color: #64748b;
  font-variant-numeric: tabular-nums;
  line-height: 1.2;
}

/* ==========================================================================
   患者自主建档模式样式
   ========================================================================== */
.reg-notice {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  padding: 9px 11px;
  background: #f0f9ff;
  border: 1px solid #bae6fd;
  border-radius: 9px;
  margin-bottom: 12px;
  font-size: 11.5px;
  line-height: 1.5;
  color: #0c4a6e;
}

.notice-icon {
  color: var(--mt-primary, #0369a1);
  font-size: 14px;
  margin-top: 1px;
  flex-shrink: 0;
}

.reg-form-item {
  margin-bottom: 10px;
}

.reg-form-item :deep(.el-form-item__label) {
  padding-bottom: 3px;
  font-size: 12px;
  font-weight: 600;
  color: #1e293b;
  line-height: 1.25;
}

.reg-tip {
  font-size: 11.5px;
  line-height: 1.45;
  color: var(--mt-text-muted, #526071);
  margin: -2px 0 10px;
}

.pwd-meter {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 9px;
  padding: 8px 10px;
  margin: 2px 0 14px;
}

.pwd-track {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 5px;
  margin-bottom: 6px;
}

.pwd-seg {
  height: 3.5px;
  border-radius: 9999px;
  background: #e2e8f0;
  transition: background-color 0.18s ease;
}

.pwd-seg.is-weak {
  background: #dc2626;
}

.pwd-seg.is-medium {
  background: #b45309;
}

.pwd-seg.is-strong {
  background: #047857;
}

.pwd-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 11.5px;
}

.pwd-checks {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  color: #64748b;
}

.pwd-checks .is-met {
  color: #047857;
  font-weight: 600;
}

.pwd-grade {
  font-weight: 600;
  color: #64748b;
}

.pwd-grade.is-weak {
  color: #dc2626;
}

.pwd-grade.is-medium {
  color: #b45309;
}

.pwd-grade.is-strong {
  color: #047857;
}

/* 切换淡入过渡 */
.card-fade-enter-active,
.card-fade-leave-active {
  transition: opacity 0.18s ease, transform 0.18s ease;
}

.card-fade-enter-from {
  opacity: 0;
  transform: translate3d(0, 4px, 0);
}

.card-fade-leave-to {
  opacity: 0;
  transform: translate3d(0, -4px, 0);
}

/* ==========================================================================
   底部通栏通透毛玻璃状态条
   ========================================================================== */
.bottom-bar {
  min-height: 48px;
  padding: 10px clamp(24px, 4vw, 56px);
  display: grid;
  grid-template-columns: 1fr auto 1fr;
  align-items: center;
  gap: 16px;
  background: linear-gradient(
    180deg,
    rgba(15, 23, 42, 0.65) 0%,
    rgba(15, 23, 42, 0.74) 100%
  );
  backdrop-filter: blur(22px) saturate(1.5);
  -webkit-backdrop-filter: blur(22px) saturate(1.5);
  border-top: 1px solid rgba(255, 255, 255, 0.24);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.16);
  font-size: 12px;
  color: #f1f5f9;
  flex-shrink: 0;
}

.bottom-left {
  display: flex;
  align-items: center;
  gap: 7px;
  justify-self: start;
  flex-wrap: wrap;
}

.bottom-strong {
  font-weight: 600;
  color: #ffffff;
}

.bottom-dot,
.bottom-sep {
  color: rgba(226, 232, 240, 0.62);
}

.bottom-center {
  justify-self: center;
  color: rgba(241, 245, 249, 0.94);
  font-weight: 500;
  white-space: nowrap;
}

.bottom-right {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  justify-self: end;
  color: rgba(241, 245, 249, 0.94);
  white-space: nowrap;
}

.bottom-link-btn {
  appearance: none;
  border: none;
  background: transparent;
  padding: 0;
  font-family: inherit;
  font-size: 12px;
  font-weight: 600;
  color: #bae6fd;
  cursor: pointer;
  transition: color 0.16s ease;
}

.bottom-link-btn:hover {
  color: #ffffff;
  text-decoration: underline;
}

/* 减弱动态效果适配 */
@media (prefers-reduced-motion: reduce) {
  .feature-card,
  .login-btn,
  .btn-arrow,
  .captcha-refresh-hint,
  .demo-chevron,
  .card-fade-enter-active,
  .card-fade-leave-active {
    transition: none !important;
  }
}

/* ==========================================================================
   响应式适配
   ========================================================================== */
@media (max-width: 1180px) {
  .bottom-bar {
    grid-template-columns: 1fr auto;
  }

  .bottom-center {
    display: none;
  }
}

@media (max-width: 1020px) {
  .main-content {
    flex-direction: column;
    align-items: center;
    gap: 28px;
    padding-top: 12px;
    padding-bottom: 28px;
  }

  .hero-area {
    align-self: center;
    padding-top: 8px;
    max-width: 680px;
    width: 100%;
  }

  .login-glass-card {
    width: min(460px, 100%);
  }

  .bottom-bar {
    grid-template-columns: 1fr;
    text-align: center;
    gap: 6px;
  }

  .bottom-left,
  .bottom-right {
    justify-self: center;
  }
}

@media (max-width: 680px) {
  .top-nav {
    height: auto;
    padding: 14px 16px;
  }

  .brand-sep,
  .brand-sub,
  .nav-divider,
  .nav-link-btn {
    display: none;
  }

  .feature-grid {
    grid-template-columns: 1fr;
  }

  .login-glass-card {
    padding: 22px 18px 20px;
  }
}
</style>
