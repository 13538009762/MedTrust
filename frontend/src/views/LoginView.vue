<template>
  <div class="login-container">
    <!-- 左侧：满屏企业级深蓝临床架构幕 (.hero-area) -->
    <aside class="hero-area" aria-label="MedTrust 医疗数据可信共享平台说明">
      <!-- 极克制建筑线框底纹（纯细线，无发光无旋转） -->
      <svg class="hero-blueprint" viewBox="0 0 640 420" fill="none" aria-hidden="true">
        <g stroke="rgba(148, 163, 184, 0.08)" stroke-width="1">
          <line x1="0" y1="70" x2="640" y2="70" />
          <line x1="0" y1="140" x2="640" y2="140" />
          <line x1="0" y1="210" x2="640" y2="210" />
          <line x1="0" y1="280" x2="640" y2="280" />
          <line x1="0" y1="350" x2="640" y2="350" />
          <line x1="160" y1="0" x2="160" y2="420" />
          <line x1="320" y1="0" x2="320" y2="420" />
          <line x1="480" y1="0" x2="480" y2="420" />
        </g>
        <!-- 右上角极淡临床十字与账本节点几何示意 -->
        <g stroke="rgba(186, 230, 253, 0.1)" stroke-width="1">
          <rect x="440" y="34" width="160" height="160" rx="2" />
          <rect x="480" y="74" width="80" height="80" rx="2" />
          <line x1="520" y1="54" x2="520" y2="174" />
          <line x1="460" y1="114" x2="580" y2="114" />
          <rect x="476" y="70" width="8" height="8" fill="rgba(186, 230, 253, 0.12)" />
          <rect x="556" y="70" width="8" height="8" fill="rgba(186, 230, 253, 0.12)" />
          <rect x="476" y="150" width="8" height="8" fill="rgba(186, 230, 253, 0.12)" />
          <rect x="556" y="150" width="8" height="8" fill="rgba(186, 230, 253, 0.12)" />
        </g>
      </svg>

      <!-- 左栏顶部企业标识栏（与右栏顶栏严格 72px 等高对齐） -->
      <header class="hero-header">
        <div class="brand-lockup">
          <img src="/emblem.png" class="brand-emblem" alt="MedTrust 徽标" />
          <div class="brand-titles">
            <span class="brand-name">MedTrust</span>
            <span class="brand-sep" aria-hidden="true"></span>
            <span class="brand-full-name">医疗数据区块链可信共享平台 2.0</span>
          </div>
        </div>
      </header>

      <!-- 左栏主体：核心定位 + 2x2 结构化业务能力矩阵 -->
      <div class="hero-body">
        <div class="hero-intro">
          <div class="hero-kicker">
            <span class="kicker-bar" aria-hidden="true"></span>
            <span>跨机构医疗数据可信基础设施</span>
          </div>
          <h1 class="hero-title">安全可控的跨院临床数据共享底座</h1>
          <p class="hero-subtitle">
            围绕多院区医联体诊疗协同与合规监管需求，构建链下密文隔离存储与联盟链账本锚定体系，保障病历授权调阅、全链路防篡改核验与急诊破窗访问全程可信可溯。
          </p>
        </div>

        <div class="capability-matrix" role="list" aria-label="核心架构能力">
          <div
            v-for="item in capabilities"
            :key="item.code"
            class="capability-cell"
            role="listitem"
          >
            <div class="cell-head">
              <span class="cell-code mono">{{ item.code }}</span>
              <span class="cell-spec mono">{{ item.spec }}</span>
            </div>
            <h2 class="cell-title">{{ item.title }}</h2>
            <p class="cell-desc">{{ item.desc }}</p>
          </div>
        </div>
      </div>

      <!-- 左栏底部状态栏（与右栏底栏严格 56px 等高对齐） -->
      <footer class="hero-footer">
        <div class="consortium-strip">
          <span class="consortium-label">医联体互认机构</span>
          <span class="consortium-divider" aria-hidden="true"></span>
          <span class="consortium-names">第一人民医院（总院） / 省立中心医院 / 协和医学中心</span>
        </div>

        <div
          class="chain-status-inline"
          :class="chainConnected ? 'is-online' : 'is-standby'"
          :title="chainStatusTitle"
        >
          <span class="status-dot" aria-hidden="true"></span>
          <span class="status-text">{{ chainStatusText }}</span>
        </div>
      </footer>
    </aside>

    <!-- 右侧：满屏纯净白昼认证工作区 (.login-glass-card) -->
    <main class="login-glass-card" aria-label="统一身份认证与患者自主建档">
      <!-- 右栏顶部辅助栏（与左栏顶栏严格 72px 等高对齐） -->
      <header class="auth-topbar">
        <span class="auth-topbar-title">统一身份认证中心</span>
        <div class="auth-topbar-actions">
          <span class="compliance-tag">等保三级合规网关</span>
          <span class="topbar-sep" aria-hidden="true"></span>
          <button type="button" class="topbar-link-btn" @click="handleForgotPwd">
            资质与密码申诉
          </button>
        </div>
      </header>

      <!-- 右栏核心表单区（精准居中，固定舒适阅读宽度） -->
      <div class="auth-main">
        <div class="auth-form-shell">
          <!-- 企业级下划线模式切换栏 -->
          <div class="auth-tabs" role="tablist" aria-label="认证模式切换">
            <button
              type="button"
              role="tab"
              class="auth-tab"
              :class="{ 'is-active': mode === 'login' }"
              :aria-selected="mode === 'login'"
              @click="switchToLogin"
            >
              账号密码登录
            </button>
            <button
              type="button"
              role="tab"
              class="auth-tab"
              :class="{ 'is-active': mode === 'register' }"
              :aria-selected="mode === 'register'"
              @click="switchToRegister"
            >
              患者自主建档
            </button>
          </div>

          <transition name="form-fade" mode="out-in">
            <!-- 登录模式 -->
            <div v-if="mode === 'login'" key="login-mode" class="auth-stage">
              <div class="stage-header">
                <h2>欢迎登录</h2>
                <p>请使用医院分配的执业账号或个人健康档案账号登录系统</p>
              </div>

              <form class="login-form" @submit.prevent="handleLogin">
                <div class="field-group">
                  <label class="field-label" for="login-username">登录账号</label>
                  <el-form-item class="compact-form-item">
                    <el-input
                      id="login-username"
                      v-model="username"
                      placeholder="请输入账号名 / 执业医生证号 / 档案账号"
                      :prefix-icon="User"
                      size="large"
                      clearable
                      autocomplete="username"
                    />
                  </el-form-item>
                </div>

                <div class="field-group">
                  <label class="field-label" for="login-password">登录密码</label>
                  <el-form-item class="compact-form-item">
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

                <div class="field-group">
                  <label class="field-label" for="login-captcha">图形安全验证码</label>
                  <el-form-item class="compact-form-item">
                    <div class="captcha-wrapper">
                      <el-input
                        id="login-captcha"
                        v-model="captchaAnswer"
                        placeholder="请输入右侧算式结果"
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
                  <el-checkbox v-model="rememberUsername" size="small">记住账号</el-checkbox>
                  <el-link
                    type="info"
                    :underline="false"
                    class="forgot-link"
                    @click="handleForgotPwd"
                  >
                    忘记密码 / 资质申诉？
                  </el-link>
                </div>

                <el-button
                  type="primary"
                  class="login-btn"
                  :loading="loading"
                  native-type="submit"
                >
                  安 全 登 录
                </el-button>
              </form>

              <div class="auth-role-note">
                <span class="role-note-label">支持接入角色：</span>
                <span>执业医生、医技科室、就诊患者、监管专员、系统管理员</span>
              </div>

              <div class="register-footer">
                <span>还没有个人健康档案账户？</span>
                <el-link class="purple-link" :underline="false" @click="switchToRegister">
                  立即自主注册建档
                </el-link>
              </div>
              <div class="doctor-tip-footer">
                执业医生及监管账号涉及临床资质核验，须由所属医院管理员统一录入开设。
              </div>
            </div>

            <!-- 患者自主建档注册模式 -->
            <div v-else key="register-mode" class="auth-stage auth-stage--register">
              <div class="stage-header stage-header--compact">
                <h2>患者自主建档注册</h2>
                <p>创建个人跨院医疗可信共享健康档案账号</p>
              </div>

              <div class="reg-notice-strip" role="note">
                <el-icon class="notice-icon"><InfoFilled /></el-icon>
                <span>
                  <strong>仅限就诊患者自主建档：</strong>临床执业医生及监管专员账号须核验执业资质，由医疗机构管理员统一开设。
                </span>
              </div>

              <el-form
                :model="regForm"
                label-position="top"
                class="login-form reg-form"
                @submit.prevent="handleRegister"
              >
                <el-row :gutter="12">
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
                    <el-form-item label="登录账号名" required class="reg-form-item">
                      <el-input
                        v-model="regForm.username"
                        placeholder="如 pat_wang"
                        :prefix-icon="Edit"
                      />
                    </el-form-item>
                  </el-col>
                </el-row>

                <el-row :gutter="12">
                  <el-col :span="13">
                    <el-form-item label="居民身份证号" required class="reg-form-item">
                      <el-input
                        v-model="regForm.id_card"
                        placeholder="请输入18位居民身份证号"
                        :prefix-icon="CreditCard"
                        maxlength="18"
                      />
                    </el-form-item>
                  </el-col>
                  <el-col :span="11">
                    <el-form-item label="联系手机号" required class="reg-form-item">
                      <el-input
                        v-model="regForm.phone"
                        placeholder="请输入11位手机号"
                        :prefix-icon="Iphone"
                        maxlength="11"
                      />
                    </el-form-item>
                  </el-col>
                </el-row>
                <div class="reg-field-note">
                  身份证号用于跨院防重名精准索引，手机号用于接收急诊破窗知情预警。
                </div>

                <el-row :gutter="12">
                  <el-col :span="12">
                    <el-form-item label="登录密码" required class="reg-form-item">
                      <el-input
                        v-model="regForm.password"
                        type="password"
                        placeholder="≥8位，含字母与数字"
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
                        placeholder="请再次输入密码"
                        :prefix-icon="Lock"
                        show-password
                      />
                    </el-form-item>
                  </el-col>
                </el-row>

                <!-- 密码策略实时校核条 -->
                <div class="pwd-policy-bar" aria-live="polite">
                  <div class="pwd-segments">
                    <span
                      v-for="idx in 3"
                      :key="idx"
                      class="pwd-seg"
                      :class="idx <= passwordStrength.level ? `is-${passwordStrength.tone}` : ''"
                    ></span>
                  </div>
                  <div class="pwd-policy-meta">
                    <span class="pwd-checks">
                      <span :class="{ 'is-met': passwordStrength.hasMinLen }">至少8位</span>
                      <span :class="{ 'is-met': passwordStrength.hasLetter }">含字母</span>
                      <span :class="{ 'is-met': passwordStrength.hasDigit }">含数字</span>
                    </span>
                    <span class="pwd-status" :class="`is-${passwordStrength.tone}`">
                      {{ passwordStrength.label }}
                    </span>
                  </div>
                </div>

                <el-button
                  type="primary"
                  class="login-btn"
                  :loading="regLoading"
                  native-type="submit"
                >
                  立 即 完 成 自 主 建 档
                </el-button>
              </el-form>

              <div class="register-footer">
                <span>已有健康档案账号？</span>
                <el-link class="purple-link" :underline="false" @click="switchToLogin">
                  返回系统登录
                </el-link>
              </div>
            </div>
          </transition>
        </div>
      </div>

      <!-- 右栏底部版权与鉴权声明栏（与左栏底栏严格 56px 等高对齐） -->
      <footer class="auth-bottombar">
        <span>&copy; 2026 MedTrust 医疗数据可信共享平台</span>
        <span class="auth-badges-plain">
          <el-icon><CircleCheck /></el-icon>
          <span>密码学可信鉴权</span>
          <span class="plain-dot" aria-hidden="true">·</span>
          <span>X.509 机构认证</span>
        </span>
      </footer>
    </main>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import {
  User,
  Lock,
  CircleCheck,
  CreditCard,
  Iphone,
  Edit,
  Finished,
  Loading,
  Refresh,
  InfoFilled,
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

interface CapabilityItem {
  code: string
  spec: string
  title: string
  desc: string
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

const mode = ref<'login' | 'register'>('login')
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

const capabilities: CapabilityItem[] = [
  {
    code: '01',
    spec: 'AES-256-GCM / IPFS',
    title: '链下密文隔离存储',
    desc: '病历文本与影像附件经端侧对称加密后写入分布式 IPFS 节点，防止明文暴露并避免账本膨胀。',
  },
  {
    code: '02',
    spec: 'Hyperledger Fabric 2.5',
    title: '联盟链不可篡改存证',
    desc: '数据哈希指纹、患者授权策略与全生命周期操作实时上链锚定，支持监管端动态一致性核验。',
  },
  {
    code: '03',
    spec: 'Break-Glass Audit',
    title: '急诊破窗闭环监管',
    desc: '急危重症抢救即时放行跨院病历调阅，同步向患者推送知情预警并生成事后审计复核工单。',
  },
  {
    code: '04',
    spec: 'RBAC / X.509',
    title: '多角色统一安全网关',
    desc: '按医院、科室及角色权限边界统一收口接口鉴权，兼顾临床调阅效率与患者隐私合规。',
  },
]

const chainConnected = computed<boolean>(() => Boolean(chainStatus.value?.connected))

const chainStatusText = computed<string>(() => {
  if (!chainStatus.value) {
    return 'Fabric 联盟链 · 运行就绪'
  }
  const modeLabel = chainStatus.value.mode === 'mock' ? '联盟链沙箱已连接' : 'Fabric 联盟链已连接'
  if (chainStatus.value.latest_block > 0) {
    return `${modeLabel} · 区块 #${chainStatus.value.latest_block}`
  }
  return chainStatus.value.connected ? modeLabel : 'Fabric 联盟链待命'
})

const chainStatusTitle = computed<string>(() => {
  if (!chainStatus.value) {
    return 'Hyperledger Fabric 联盟链可信存证通道'
  }
  const network = chainStatus.value.network || 'medtrust-channel'
  return `通道 ${network} · 当前区块高度 #${chainStatus.value.latest_block}`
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
      label: '待设置密码',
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
      label: '强度偏弱',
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

onMounted(() => {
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
}

function handleForgotPwd(): void {
  ElMessageBox.alert(
    '根据国家医疗机构网络安全合规规范与等级保护（等保三级）要求，MedTrust 平台不设公开密码重置通道。临床医护人员、医技科室及监管专员如遗忘密码或出现数字证书异常，请携带有效执业证件至医院信息网络中心或医务部申请重置密码与资质复核；就诊患者可使用建档身份证件至院区便民服务台办理档案关联凭证重置。',
    '账户安全与密码申诉说明',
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
        if (res.data.user.username?.startsWith('tech_')) {
          await router.push('/doctor/lab-center')
        } else {
          await router.push('/doctor/records')
        }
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

  regLoading.value = true
  try {
    const res = await registerApi({
      real_name: regForm.value.real_name,
      username: regForm.value.username,
      id_card: regForm.value.id_card,
      phone: regForm.value.phone,
      password: regForm.value.password,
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
  } finally {
    regLoading.value = false
  }
}
</script>

<style scoped>
/* ==========================================================================
   MedTrust 2.0 · 满屏企业级非对称双栏认证门户 (Edge-to-Edge Enterprise Split)
   无浮空留白 · 无光球/渐变字/赛博特效 · 顶底严格水平对齐的机构级网格
   ========================================================================== */
.login-container {
  min-height: 100vh;
  width: 100%;
  display: grid;
  grid-template-columns: minmax(0, 56%) minmax(460px, 44%);
  background-color: #ffffff;
  overflow-x: hidden;
}

/* ==========================================================================
   左栏：企业级临床藏青蓝架构区 (.hero-area)
   ========================================================================== */
.hero-area {
  position: relative;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  background: linear-gradient(180deg, #0b1f33 0%, #0e2842 58%, #0a1b2d 100%);
  color: #f8fafc;
  border-right: 1px solid #1e3a57;
  overflow: hidden;
}

.hero-blueprint {
  position: absolute;
  top: 72px;
  right: 0;
  width: min(640px, 100%);
  height: auto;
  pointer-events: none;
  z-index: 0;
}

.hero-header,
.hero-body,
.hero-footer {
  position: relative;
  z-index: 1;
}

/* 左栏顶栏：72px 固定高度，与右栏顶栏严丝合缝对齐 */
.hero-header {
  height: 72px;
  padding: 0 48px;
  display: flex;
  align-items: center;
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
  flex-shrink: 0;
}

.brand-lockup {
  display: flex;
  align-items: center;
  gap: 12px;
}

.brand-emblem {
  width: 34px;
  height: 34px;
  object-fit: contain;
  flex-shrink: 0;
}

.brand-titles {
  display: flex;
  align-items: center;
  gap: 12px;
}

.brand-name {
  font-size: 20px;
  font-weight: 800;
  letter-spacing: -0.3px;
  color: #ffffff;
}

.brand-sep {
  width: 1px;
  height: 15px;
  background: rgba(255, 255, 255, 0.24);
}

.brand-full-name {
  font-size: 14px;
  font-weight: 500;
  color: #cbd5e1;
  letter-spacing: 0.2px;
}

/* 左栏中部主体 */
.hero-body {
  flex: 1;
  width: 100%;
  padding: 40px clamp(40px, 4.5vw, 72px);
  display: flex;
  flex-direction: column;
  justify-content: center;
  max-width: 880px;
  margin: 0 auto;
}

.hero-intro {
  margin-bottom: 36px;
}

.hero-kicker {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  font-size: 13px;
  font-weight: 600;
  color: #7dd3fc;
  letter-spacing: 0.5px;
  margin-bottom: 14px;
}

.kicker-bar {
  width: 24px;
  height: 2px;
  background: #38bdf8;
  display: inline-block;
}

.hero-title {
  font-size: clamp(28px, 2.4vw, 36px);
  font-weight: 700;
  color: #ffffff;
  line-height: 1.26;
  letter-spacing: -0.4px;
  margin: 0 0 16px 0;
}

.hero-subtitle {
  font-size: 14.5px;
  line-height: 1.72;
  color: #cbd5e1;
  margin: 0;
  max-width: 600px;
}

/* 2x2 企业级结构化细线能力矩阵（IBM Carbon / 金融政企风格） */
.capability-matrix {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  border-top: 1px solid rgba(255, 255, 255, 0.12);
  border-left: 1px solid rgba(255, 255, 255, 0.12);
}

.capability-cell {
  padding: 20px 22px;
  border-right: 1px solid rgba(255, 255, 255, 0.12);
  border-bottom: 1px solid rgba(255, 255, 255, 0.12);
  background: rgba(255, 255, 255, 0.015);
  transition: background-color 0.18s ease;
}

.capability-cell:hover {
  background: rgba(255, 255, 255, 0.04);
}

.cell-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 10px;
}

.cell-code {
  font-size: 12px;
  font-weight: 700;
  color: #38bdf8;
}

.cell-spec {
  font-size: 11px;
  color: #94a3b8;
  letter-spacing: 0.2px;
}

.cell-title {
  font-size: 15px;
  font-weight: 600;
  color: #f8fafc;
  margin: 0 0 6px 0;
  line-height: 1.35;
}

.cell-desc {
  font-size: 12.5px;
  line-height: 1.62;
  color: #94a3b8;
  margin: 0;
}

/* 左栏底栏：56px 固定高度，与右栏底栏水平对齐 */
.hero-footer {
  min-height: 56px;
  padding: 12px 48px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  border-top: 1px solid rgba(255, 255, 255, 0.08);
  background: rgba(7, 20, 34, 0.35);
  flex-shrink: 0;
}

.consortium-strip {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 12px;
}

.consortium-label {
  color: #94a3b8;
  font-weight: 500;
  white-space: nowrap;
}

.consortium-divider {
  width: 1px;
  height: 12px;
  background: rgba(255, 255, 255, 0.18);
}

.consortium-names {
  color: #e2e8f0;
  font-weight: 500;
}

.chain-status-inline {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 12px;
  color: #cbd5e1;
  white-space: nowrap;
}

.status-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
}

.chain-status-inline.is-online .status-dot {
  background: #10b981;
}

.chain-status-inline.is-standby .status-dot {
  background: #38bdf8;
}

/* ==========================================================================
   右栏：满屏纯净白昼认证工作区 (.login-glass-card)
   ========================================================================== */
.login-glass-card {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  background: #ffffff;
  min-width: 0;
}

/* 右栏顶栏：72px，与左栏顶栏齐平 */
.auth-topbar {
  height: 72px;
  padding: 0 40px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  border-bottom: 1px solid #eef2f6;
  flex-shrink: 0;
}

.auth-topbar-title {
  font-size: 13.5px;
  font-weight: 600;
  color: #334155;
}

.auth-topbar-actions {
  display: flex;
  align-items: center;
  gap: 12px;
  font-size: 12.5px;
}

.compliance-tag {
  color: #475569;
  font-weight: 500;
}

.topbar-sep {
  width: 1px;
  height: 12px;
  background: #cbd5e1;
}

.topbar-link-btn {
  appearance: none;
  background: transparent;
  border: none;
  padding: 0;
  font-family: inherit;
  font-size: 12.5px;
  font-weight: 500;
  color: var(--mt-primary, #0369a1);
  cursor: pointer;
}

.topbar-link-btn:hover {
  color: var(--mt-primary-hover, #075985);
  text-decoration: underline;
}

/* 右栏居中表单工作区 */
.auth-main {
  flex: 1;
  padding: 28px 40px;
  display: flex;
  align-items: center;
  justify-content: center;
}

.auth-form-shell {
  width: 100%;
  max-width: 412px;
}

/* 企业级下划线标签页切换 */
.auth-tabs {
  display: flex;
  gap: 28px;
  border-bottom: 1px solid #e2e8f0;
  margin-bottom: 24px;
}

.auth-tab {
  position: relative;
  appearance: none;
  background: transparent;
  border: none;
  padding: 0 2px 12px;
  font-family: inherit;
  font-size: 15px;
  font-weight: 600;
  color: #64748b;
  cursor: pointer;
  transition: color 0.16s ease;
}

.auth-tab:hover {
  color: #0f172a;
}

.auth-tab.is-active {
  color: var(--mt-primary, #0369a1);
}

.auth-tab.is-active::after {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  bottom: -1px;
  height: 2px;
  background: var(--mt-primary, #0369a1);
}

.stage-header {
  margin-bottom: 22px;
}

.stage-header--compact {
  margin-bottom: 14px;
}

.stage-header h2 {
  font-size: 24px;
  font-weight: 700;
  color: #0f172a;
  margin: 0 0 6px 0;
  letter-spacing: -0.3px;
}

.stage-header p {
  font-size: 13px;
  color: var(--mt-text-muted, #526071);
  margin: 0;
  line-height: 1.5;
}

/* 清晰锐利的企业级表单控件 */
.field-group {
  margin-bottom: 16px;
}

.field-label {
  display: block;
  font-size: 13px;
  font-weight: 600;
  color: #1e293b;
  margin-bottom: 6px;
}

.compact-form-item {
  margin-bottom: 0;
}

.login-form :deep(.el-input__wrapper) {
  background-color: #ffffff;
  box-shadow: 0 0 0 1px #cbd5e1 inset;
  border-radius: 6px;
  transition: box-shadow 0.16s ease;
}

.login-form :deep(.el-input__wrapper:hover) {
  box-shadow: 0 0 0 1px #64748b inset;
}

.login-form :deep(.el-input__wrapper.is-focus) {
  box-shadow: 0 0 0 1px var(--mt-primary, #0369a1) inset, 0 0 0 3px rgba(3, 105, 161, 0.16);
}

.login-form :deep(.el-input--large .el-input__wrapper) {
  min-height: 42px;
}

.reg-form :deep(.el-input__wrapper) {
  min-height: 38px;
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
  width: 128px;
  height: 42px;
  cursor: pointer;
  border-radius: 6px;
  overflow: hidden;
  border: 1px solid #cbd5e1;
  display: flex;
  align-items: center;
  justify-content: center;
  background: #f8fafc;
  transition: border-color 0.16s ease, box-shadow 0.16s ease;
  user-select: none;
  flex-shrink: 0;
}

.captcha-img-container:hover {
  border-color: var(--mt-primary, #0369a1);
  box-shadow: 0 0 0 3px rgba(3, 105, 161, 0.14);
}

.captcha-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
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
  margin: 4px 0 20px;
}

.form-aux-row :deep(.el-checkbox__inner) {
  border-color: #94a3b8;
  border-radius: 3px;
}

.form-aux-row :deep(.el-checkbox__label) {
  color: #334155;
  font-weight: 500;
}

.forgot-link {
  font-size: 12.5px;
  color: var(--mt-text-muted, #526071) !important;
  cursor: pointer;
}

.forgot-link:hover {
  color: var(--mt-primary, #0369a1) !important;
}

/* 沉稳实色企业主按钮（严格保持 #0369a1 = rgb(3, 105, 161)） */
.login-btn {
  width: 100%;
  height: 44px;
  border-radius: 6px;
  font-size: 14.5px;
  font-weight: 600;
  letter-spacing: 1.5px;
  background-color: var(--mt-primary, #0369a1) !important;
  border: 1px solid var(--mt-primary, #0369a1) !important;
  color: #ffffff !important;
  box-shadow: none !important;
  transition: background-color 0.16s ease, border-color 0.16s ease;
}

.login-btn:hover {
  background-color: var(--mt-primary-hover, #075985) !important;
  border-color: var(--mt-primary-hover, #075985) !important;
}

.auth-role-note {
  margin-top: 20px;
  padding: 11px 13px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  font-size: 12px;
  line-height: 1.55;
  color: #475569;
}

.role-note-label {
  font-weight: 600;
  color: #334155;
}

.register-footer {
  display: flex;
  justify-content: center;
  align-items: center;
  gap: 6px;
  margin-top: 18px;
  font-size: 13px;
  color: var(--mt-text-muted, #526071);
}

.doctor-tip-footer {
  text-align: center;
  margin-top: 8px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--mt-text-muted, #526071);
}

.purple-link {
  color: var(--mt-primary, #0369a1) !important;
  font-weight: 600;
  cursor: pointer;
}

.purple-link:hover {
  color: var(--mt-primary-hover, #075985) !important;
  text-decoration: underline;
}

/* ==========================================================================
   患者自主建档区域
   ========================================================================== */
.reg-notice-strip {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 10px 12px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-left: 3px solid var(--mt-primary, #0369a1);
  border-radius: 6px;
  margin-bottom: 14px;
  font-size: 12px;
  line-height: 1.55;
  color: #334155;
}

.notice-icon {
  color: var(--mt-primary, #0369a1);
  font-size: 15px;
  margin-top: 2px;
  flex-shrink: 0;
}

.reg-form-item {
  margin-bottom: 11px;
}

.reg-form-item :deep(.el-form-item__label) {
  padding-bottom: 4px;
  font-size: 12.5px;
  font-weight: 600;
  color: #1e293b;
  line-height: 1.25;
}

.reg-field-note {
  font-size: 11.5px;
  color: var(--mt-text-muted, #526071);
  margin: -3px 0 11px;
  line-height: 1.45;
}

.pwd-policy-bar {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  padding: 8px 10px;
  margin: 2px 0 16px;
}

.pwd-segments {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 5px;
  margin-bottom: 6px;
}

.pwd-seg {
  height: 3px;
  border-radius: 2px;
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

.pwd-policy-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 11.5px;
}

.pwd-checks {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  color: #64748b;
}

.pwd-checks .is-met {
  color: #047857;
  font-weight: 600;
}

.pwd-status {
  font-weight: 600;
  color: #64748b;
}

.pwd-status.is-weak {
  color: #dc2626;
}

.pwd-status.is-medium {
  color: #b45309;
}

.pwd-status.is-strong {
  color: #047857;
}

/* 右栏底栏：56px，与左栏底栏齐平 */
.auth-bottombar {
  min-height: 56px;
  padding: 12px 40px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  border-top: 1px solid #eef2f6;
  font-size: 12px;
  color: var(--mt-text-muted, #526071);
  flex-shrink: 0;
}

.auth-badges-plain {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: #475569;
}

.auth-badges-plain .el-icon {
  color: var(--mt-primary, #0369a1);
  font-size: 14px;
}

.plain-dot {
  color: #cbd5e1;
}

/* 平滑无夸张的表单切换 */
.form-fade-enter-active,
.form-fade-leave-active {
  transition: opacity 0.16s ease;
}

.form-fade-enter-from,
.form-fade-leave-to {
  opacity: 0;
}

/* ==========================================================================
   响应式适配
   ========================================================================== */
@media (max-width: 1180px) {
  .login-container {
    grid-template-columns: minmax(0, 52%) minmax(420px, 48%);
  }

  .hero-header,
  .hero-body,
  .hero-footer {
    padding-left: 32px;
    padding-right: 32px;
  }

  .auth-topbar,
  .auth-main,
  .auth-bottombar {
    padding-left: 28px;
    padding-right: 28px;
  }
}

@media (max-width: 960px) {
  .login-container {
    grid-template-columns: 1fr;
  }

  .hero-area {
    border-right: none;
    border-bottom: 1px solid #1e3a57;
  }

  .hero-body {
    padding: 28px 24px;
  }

  .hero-intro {
    margin-bottom: 24px;
  }

  .auth-topbar {
    height: auto;
    padding: 14px 24px;
  }

  .auth-main {
    padding: 28px 24px;
  }

  .auth-bottombar {
    padding: 14px 24px;
  }
}

@media (max-width: 640px) {
  .hero-header {
    padding: 0 18px;
  }

  .brand-sep,
  .brand-full-name {
    display: none;
  }

  .capability-matrix {
    grid-template-columns: 1fr;
  }

  .hero-footer,
  .auth-bottombar {
    padding: 12px 18px;
  }

  .auth-topbar,
  .auth-main {
    padding-left: 18px;
    padding-right: 18px;
  }
}
</style>
