<template>
  <el-container class="medtrust-layout-wrapper">
    <el-aside :width="isCollapse ? '64px' : '250px'" class="medtrust-sidebar">
      <div class="sidebar-brand">
        <img src="/emblem.png" class="brand-logo" alt="MedTrust 3D Emblem" />
        <div v-if="!isCollapse" class="brand-info">
          <span class="brand-title">MedTrust</span>
          <span class="brand-badge">医联体可信共享 2.0</span>
        </div>
      </div>

      <el-menu
        :default-active="activeMenu"
        router
        :collapse="isCollapse"
        :collapse-transition="false"
        :default-openeds="['/doctor/query']"
        class="medtrust-menu"
      >
        <!-- 医生 / 医技菜单 -->
        <template v-if="auth.user?.role === 'doctor'">
          <template v-if="isLabTechnician">
            <div class="menu-category" v-if="!isCollapse">医技检查工作台</div>
            <el-menu-item index="/doctor/lab-center">
              <el-icon><Tickets /></el-icon>
              <span>医技检查中心</span>
            </el-menu-item>
          </template>
          <template v-else>
            <div class="menu-category" v-if="!isCollapse">医生临床工作台</div>
            <el-menu-item index="/doctor/records">
              <el-icon><FolderAdd /></el-icon>
              <span>就诊记录与初诊录入</span>
            </el-menu-item>
            <el-menu-item index="/doctor/patient-search">
              <el-icon><FirstAidKit /></el-icon>
              <span>患者检索与急救调阅</span>
            </el-menu-item>
            <el-menu-item index="/doctor/lab-center">
              <el-icon><Tickets /></el-icon>
              <span>医技检查中心</span>
            </el-menu-item>

            <!-- 病历查询折叠子目录 -->
            <el-sub-menu index="/doctor/query">
              <template #title>
                <el-icon><Search /></el-icon>
                <span>跨院病历查询</span>
              </template>
              <el-menu-item index="/doctor/query/authorized">
                <el-icon><CircleCheckFilled /></el-icon>
                <span>已获授权外院病历</span>
              </el-menu-item>
              <el-menu-item index="/doctor/query/local">
                <el-icon><OfficeBuilding /></el-icon>
                <span>本院病历</span>
              </el-menu-item>
              <el-menu-item index="/doctor/query/pending">
                <el-icon><Lock /></el-icon>
                <span>待申请外院病历</span>
              </el-menu-item>
              <el-menu-item index="/doctor/query/all">
                <el-icon><Compass /></el-icon>
                <span>全网联合检索</span>
              </el-menu-item>
            </el-sub-menu>
          </template>
        </template>

        <!-- 患者菜单 -->
        <template v-if="auth.user?.role === 'patient'">
          <div class="menu-category" v-if="!isCollapse">患者健康中心</div>
          <el-menu-item index="/patient/records">
            <el-icon><Document /></el-icon>
            <span>我的电子健康档案</span>
          </el-menu-item>
          <el-menu-item index="/patient/auth" class="menu-item-with-badge">
            <el-icon><Key /></el-icon>
            <span class="menu-label-text">授权策略管理</span>
            <span v-if="pendingCount > 0" class="nav-pill-badge">{{ pendingCount }}</span>
          </el-menu-item>
          <el-menu-item index="/patient/emergency">
            <el-icon><Bell /></el-icon>
            <span>紧急访问知情面板</span>
          </el-menu-item>
        </template>

        <!-- 监管人员菜单 -->
        <template v-if="auth.user?.role === 'supervisor'">
          <div class="menu-category" v-if="!isCollapse">医疗监管审计中心</div>
          <el-menu-item index="/supervisor/overview">
            <el-icon><DataLine /></el-icon>
            <span>全网存证监控大屏</span>
          </el-menu-item>
          <el-menu-item index="/supervisor/emergency">
            <el-icon><WarningFilled /></el-icon>
            <span>紧急访问事件审核台</span>
          </el-menu-item>
          <el-menu-item index="/supervisor/audits">
            <el-icon><Monitor /></el-icon>
            <span>可信审计日志溯源</span>
          </el-menu-item>
          <el-menu-item index="/supervisor/verify">
            <el-icon><CircleCheck /></el-icon>
            <span>动态防篡改核验</span>
          </el-menu-item>
        </template>

        <!-- 管理员菜单 -->
        <template v-if="auth.user?.role === 'admin'">
          <div class="menu-category" v-if="!isCollapse">系统运维控制台</div>
          <el-menu-item index="/admin/users">
            <el-icon><User /></el-icon>
            <span>用户账号与状态惩戒</span>
          </el-menu-item>
          <el-menu-item index="/admin/hospitals">
            <el-icon><OfficeBuilding /></el-icon>
            <span>医院与科室字典</span>
          </el-menu-item>
          <el-menu-item index="/supervisor/overview">
            <el-icon><DataLine /></el-icon>
            <span>存证数据大屏</span>
          </el-menu-item>
        </template>

        <!-- 通用个人中心 / 我的 -->
        <div class="menu-category" v-if="!isCollapse">账户与个人中心</div>
        <el-menu-item index="/personal">
          <el-icon><UserFilled /></el-icon>
          <span>我的信息与设置</span>
        </el-menu-item>
      </el-menu>

      <div v-if="!isCollapse" class="sidebar-trust-footer">
        <span class="stf-dot"></span>
        <span class="stf-text">AES-256-GCM · Fabric 2.5 可信底座</span>
      </div>
    </el-aside>

    <el-container class="main-container">
      <el-header class="medtrust-header">
        <div class="header-left">
          <button
            type="button"
            class="collapse-btn"
            :aria-label="isCollapse ? '展开侧边导航栏' : '收起侧边导航栏'"
            :aria-expanded="!isCollapse"
            :title="isCollapse ? '展开侧边导航栏' : '收起侧边导航栏'"
            @click="isCollapse = !isCollapse"
          >
            <el-icon><component :is="isCollapse ? Expand : Fold" /></el-icon>
          </button>
          <div class="header-breadcrumb" aria-label="当前工作台位置">
            <span class="crumb-section">{{ currentSectionLabel }}</span>
            <span class="crumb-sep">/</span>
            <span class="crumb-current">{{ currentPageLabel }}</span>
          </div>
        </div>

        <div class="header-right">
          <!-- 统一可信基础设施状态舱（悬停展开 Fabric / IPFS / SSE 详细遥测） -->
          <el-popover placement="bottom-end" :width="320" trigger="hover" popper-class="trust-telemetry-popover">
            <template #reference>
              <div
                class="trust-telemetry-capsule"
                :class="[chainBadgeClass, { 'is-clickable': canOpenChainOverview }]"
                :role="canOpenChainOverview ? 'button' : undefined"
                :tabindex="canOpenChainOverview ? 0 : undefined"
                :aria-label="canOpenChainOverview ? '查看全网存证监控大屏' : '可信基础设施遥测状态'"
                @click="onChainBadgeClick"
                @keydown.enter.prevent="onChainBadgeClick"
                @keydown.space.prevent="onChainBadgeClick"
              >
                <span class="mini-pulse-dot" :class="chainDotClass"></span>
                <span class="chain-badge-text">{{ shortChainLabel }}</span>
                <span v-if="chainStatus.latest_block" class="chain-block-num">#{{ chainStatus.latest_block }}</span>
                <span class="capsule-sep"></span>
                <span class="capsule-sub-dots" title="IPFS 密文网关与实时通知通道">
                  <span class="sub-status-chip">
                    <span class="sub-dot" :class="ipfsOnline ? 'dot-green' : 'dot-amber'"></span>
                    <span class="sub-lbl">IPFS</span>
                  </span>
                  <span class="sub-status-chip">
                    <span class="sub-dot" :class="isChannelOnline ? 'dot-green' : 'dot-amber'"></span>
                    <span class="sub-lbl">SSE</span>
                  </span>
                </span>
              </div>
            </template>

            <div class="telemetry-popover-card">
              <div class="tpc-header">
                <span class="tpc-title">可信基础设施遥测状态</span>
                <span class="tpc-tag mono">{{ chainStatus.mode === 'mock' ? 'SANDBOX' : 'FABRIC 2.5' }}</span>
              </div>
              <div class="tpc-row">
                <div class="tpc-row-head">
                  <span class="mini-pulse-dot" :class="chainDotClass"></span>
                  <strong>{{ chainBadgeText }}</strong>
                  <span v-if="chainStatus.latest_block" class="tpc-block mono">#{{ chainStatus.latest_block }}</span>
                </div>
                <div class="tpc-row-desc">{{ chainTooltip }}</div>
              </div>
              <div class="tpc-row">
                <div class="tpc-row-head">
                  <span class="mini-pulse-dot" :class="ipfsOnline ? 'dot-green' : 'dot-amber'"></span>
                  <strong>{{ ipfsOnline ? 'IPFS 密文节点 (就绪)' : 'IPFS 存储状态待确认' }}</strong>
                </div>
                <div class="tpc-row-desc">{{ ipfsTooltip }}</div>
              </div>
              <div class="tpc-row">
                <div class="tpc-row-head">
                  <span class="mini-pulse-dot" :class="isChannelOnline ? 'dot-green' : 'dot-amber'"></span>
                  <strong>{{ isChannelOnline ? '实时通道已就绪 (SSE)' : '实时通道重连中' }}</strong>
                </div>
                <div class="tpc-row-desc">
                  {{ isChannelOnline ? '实时双向业务通知通道已连接，支持急诊调阅与审批即时提醒' : '实时通知通道连接中或已断开，系统将自动退避重连' }}
                </div>
              </div>
              <div v-if="canOpenChainOverview" class="tpc-footer">点击状态舱可直达全网存证监控大屏 →</div>
            </div>
          </el-popover>

          <!-- 角色标签（柔和浅底，避免抢夺视觉焦点） -->
          <el-tag
            :type="getRoleTagType(auth.user?.role)"
            effect="light"
            class="role-badge"
          >
            {{ getRoleName(auth.user?.role) }}
          </el-tag>

          <!-- 账号执业/监管状态标签：仅当受限或停用时展示惩戒告警，避免在正常状态下与角色“执业医生”徽标叠词重复 -->
          <el-tag
            v-if="auth.user?.status === 'RESTRICTED' || auth.user?.status === 'DISABLED'"
            :type="auth.user?.status === 'RESTRICTED' ? 'danger' : 'info'"
            :effect="auth.user?.status === 'RESTRICTED' ? 'dark' : 'light'"
            class="header-user-status-tag"
          >
            <span class="status-mini-dot" :class="auth.user?.status === 'RESTRICTED' ? 'dot-red-mini' : 'dot-gray-mini'"></span>
            {{ auth.user?.status === 'RESTRICTED' ? '监管受限' : '已停用' }}
          </el-tag>

          <!-- 用户真实姓名与所属机构科室常驻展示 -->
          <button
            type="button"
            class="user-profile clickable"
            aria-label="查看并维护个人信息"
            title="点击查看并维护个人信息"
            @click="router.push('/personal')"
          >
            <el-avatar size="small" :src="auth.user?.avatar" :style="{ backgroundColor: '#0369a1' }">
              {{ (auth.user?.real_name || '用').charAt(0) }}
            </el-avatar>
            <div class="user-meta-stacked">
              <span class="user-name">{{ auth.user?.real_name || auth.user?.username }}</span>
              <span class="user-affiliation">{{ userAffiliationDisplay }}</span>
            </div>
          </button>

          <el-button link type="danger" @click="onLogout" aria-label="退出系统" title="退出系统" class="logout-btn">
            <el-icon :size="18"><SwitchButton /></el-icon>
          </el-button>
        </div>
      </el-header>

      <el-main class="medtrust-main">
        <div class="medtrust-main-inner">
          <router-view v-slot="{ Component }">
            <transition name="fade-slide" mode="out-in">
              <component :is="Component" :key="routeViewKey" />
            </transition>
          </router-view>
        </div>
      </el-main>

      <!-- 全局受控 AI 助手悬浮窗 -->
      <AiAssistantDialog />
    </el-container>
  </el-container>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Expand, Fold, SwitchButton } from '@element-plus/icons-vue'
import { useAuthStore } from '../stores/auth'
import AiAssistantDialog from '../components/AiAssistantDialog.vue'
import { getBlockchainStatusApi, listPendingAccessRequestsApi } from '../api'
import { useSSE } from '../composables/useSSE'

const isCollapse = ref(false)
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const pendingCount = ref(0)

const { isConnected: isSSEConnected, connect: connectSSE, disconnect: disconnectSSE, addEventListener: addSSEListener } = useSSE()

interface BlockchainStatus {
  mode: string
  connected: boolean
  network: string
  chaincode: string
  peer: string
  latest_block: number
  message: string
}

const chainStatusLoaded = ref(false)
const chainStatus = ref<BlockchainStatus>({
  mode: 'fabric',
  connected: false,
  network: 'medicalchannel',
  chaincode: 'medical_contract',
  peer: 'peer0.org1.example.com',
  latest_block: 0,
  message: '正在检测联盟链状态...',
})

const displayChannelName = computed(() => {
  const net = chainStatus.value.network
  if (!net || net === 'medchannel') return 'medicalchannel'
  return net
})

const isChannelOnline = computed(() => isSSEConnected.value)

const ipfsOnline = computed(() => {
  return chainStatusLoaded.value && (chainStatus.value.connected || chainStatus.value.mode === 'mock')
})

const ipfsTooltip = computed(() => {
  if (!chainStatusLoaded.value) return '正在检测密文存储网关状态...'
  return ipfsOnline.value
    ? '密文存储网关可用，病历附件经 AES-256-GCM 加密后写入 IPFS 寻址'
    : '后端存储网关当前未连接，密文上传/读取可能受影响'
})

const canOpenChainOverview = computed(() => {
  return auth.user?.role === 'supervisor' || auth.user?.role === 'admin'
})

async function fetchChainStatus() {
  try {
    const res: any = await getBlockchainStatusApi()
    const st = (res && res.data !== undefined) ? res.data : res
    if (st && st.mode) {
      chainStatus.value = st
    }
    chainStatusLoaded.value = true
  } catch {
    chainStatusLoaded.value = true
    chainStatus.value = {
      mode: 'fabric',
      connected: false,
      network: 'medicalchannel',
      chaincode: 'medical_contract',
      peer: 'peer0.org1.example.com',
      latest_block: 0,
      message: 'Fabric Unavailable: Connection Failed',
    }
  }
}

const chainBadgeText = computed(() => {
  if (chainStatus.value.mode === 'mock') {
    return 'Mock 账本 (容灾模式)'
  }
  if (chainStatus.value.connected) {
    return `Fabric (${displayChannelName.value}) 在线`
  }
  return `Fabric 节点未连接`
})

const shortChainLabel = computed(() => {
  if (chainStatus.value.mode === 'mock') return '沙箱账本'
  if (chainStatus.value.connected) return 'Fabric 在线'
  return '链节点离线'
})

const routeMetaMap = computed<Record<string, { section: string; title: string }>>(() => ({
  '/doctor/records': { section: '医生临床工作台', title: '就诊记录与初诊录入' },
  '/doctor/patient-search': { section: '医生临床工作台', title: '患者检索与急救调阅' },
  '/doctor/lab-center': {
    section: isLabTechnician.value ? '医技检查工作台' : '医生临床工作台',
    title: '医技检查中心',
  },
  '/doctor/query/authorized': { section: '跨院病历查询', title: '已获授权外院病历' },
  '/doctor/query/local': { section: '跨院病历查询', title: '本院病历' },
  '/doctor/query/same': { section: '跨院病历查询', title: '本院病历' },
  '/doctor/query/pending': { section: '跨院病历查询', title: '待申请外院病历' },
  '/doctor/query/all': { section: '跨院病历查询', title: '全网联合检索' },
  '/doctor/query': { section: '跨院病历查询', title: '全网联合检索' },
  '/doctor/cross-query': { section: '跨院病历查询', title: '全网联合检索' },
  '/patient/records': { section: '患者健康中心', title: '我的电子健康档案' },
  '/patient/auth': { section: '患者健康中心', title: '授权策略管理' },
  '/patient/emergency': { section: '患者健康中心', title: '紧急访问知情面板' },
  '/supervisor/overview': { section: '医疗监管审计中心', title: '全网存证监控大屏' },
  '/supervisor/emergency': { section: '医疗监管审计中心', title: '紧急访问事件审核台' },
  '/supervisor/audits': { section: '医疗监管审计中心', title: '可信审计日志溯源' },
  '/supervisor/verify': { section: '医疗监管审计中心', title: '动态防篡改核验' },
  '/admin/users': { section: '系统运维控制台', title: '用户账号与状态惩戒' },
  '/admin/hospitals': { section: '系统运维控制台', title: '医院与科室字典' },
  '/personal': { section: '账户与个人中心', title: '我的信息与设置' },
}))

const currentSectionLabel = computed(() => {
  return routeMetaMap.value[route.path]?.section || 'MedTrust 2.0'
})

const currentPageLabel = computed(() => {
  return routeMetaMap.value[route.path]?.title || '跨机构医疗数据可信共享平台'
})

const chainTooltip = computed(() => {
  const net = displayChannelName.value
  const cc = chainStatus.value.chaincode === 'medical' ? 'medical_contract' : (chainStatus.value.chaincode || 'medical_contract')
  const heightText = chainStatus.value.latest_block ? `#${chainStatus.value.latest_block}` : '待同步'
  return `运行模式: ${chainStatus.value.mode} | 通道: ${net} | 合约: ${cc} | 节点: ${chainStatus.value.peer || '-'} | 最新高度: ${heightText}`
})

const chainBadgeClass = computed(() => {
  if (chainStatus.value.mode === 'fabric' && chainStatus.value.connected) return 'badge-fabric-ok'
  if (chainStatus.value.mode === 'mock') return 'badge-mock-dev'
  return 'badge-fabric-err'
})

const chainDotClass = computed(() => {
  if (chainStatus.value.mode === 'fabric' && chainStatus.value.connected) return 'dot-green'
  if (chainStatus.value.mode === 'mock') return 'dot-amber'
  return 'dot-red'
})

function onChainBadgeClick() {
  if (auth.user?.role === 'supervisor' || auth.user?.role === 'admin') {
    router.push('/supervisor/overview')
  }
}

const activeMenu = computed(() => {
  if (route.path === '/doctor/cross-query' || route.path === '/doctor/query') {
    return '/doctor/query/all'
  }
  if (route.path === '/doctor/query/same') {
    return '/doctor/query/local'
  }
  return route.path
})

const routeViewKey = computed(() =>
  route.name === 'doctor-query-scope' ? 'doctor-query-scope' : route.path
)

async function checkPendingConsent() {
  if (auth.user?.role === 'patient') {
    try {
      const res: any = await listPendingAccessRequestsApi()
      if (res.code === 200) {
        pendingCount.value = Array.isArray(res.data) ? res.data.length : 0
      }
    } catch {}
  }
}

function handleWindowResize() {
  if (window.innerWidth < 1200) {
    isCollapse.value = true
  }
}

let removeSSEListener: (() => void) | null = null
let prefetchIdleHandle: number | null = null
let prefetchFallbackTimer: ReturnType<typeof setTimeout> | null = null

type IdleCallbackWindow = Window & {
  requestIdleCallback?: (cb: () => void, opts?: { timeout: number }) => number
  cancelIdleCallback?: (id: number) => void
}

function scheduleDoctorChunkPrefetch() {
  if (auth.user?.role !== 'doctor' || isLabTechnician.value) return
  const prefetch = () => {
    void import('../views/doctor/CrossQueryView.vue').catch(() => {})
  }
  const win = window as IdleCallbackWindow
  if (typeof win.requestIdleCallback === 'function') {
    prefetchIdleHandle = win.requestIdleCallback(prefetch, { timeout: 1500 })
  } else {
    prefetchFallbackTimer = setTimeout(prefetch, 800)
  }
}

function cancelDoctorChunkPrefetch() {
  const win = window as IdleCallbackWindow
  if (prefetchIdleHandle !== null && typeof win.cancelIdleCallback === 'function') {
    win.cancelIdleCallback(prefetchIdleHandle)
    prefetchIdleHandle = null
  }
  if (prefetchFallbackTimer !== null) {
    clearTimeout(prefetchFallbackTimer)
    prefetchFallbackTimer = null
  }
}

onMounted(() => {
  handleWindowResize()
  window.addEventListener('resize', handleWindowResize)
  checkPendingConsent()
  fetchChainStatus()
  scheduleDoctorChunkPrefetch()

  // 启动 SSE 实时业务通知通道
  const token = auth.token
  if (token) {
    connectSSE(token)
  }

  // 注册全局事件监听器：当收到新的调阅申请时，实时刷新待处理徽章
  removeSSEListener = addSSEListener((event) => {
    if (event.type === 'access_request' && auth.user?.role === 'patient') {
      checkPendingConsent()
    }
  })
})

onUnmounted(() => {
  cancelDoctorChunkPrefetch()
  window.removeEventListener('resize', handleWindowResize)
  if (removeSSEListener) {
    removeSSEListener()
    removeSSEListener = null
  }
  disconnectSSE()
})

let lastRouteRefreshAt = 0

watch(() => route.path, () => {
  const now = Date.now()
  if (now - lastRouteRefreshAt >= 1500) {
    lastRouteRefreshAt = now
    checkPendingConsent()
    fetchChainStatus()
  }
  const token = auth.token
  if (token && !isSSEConnected.value) {
    connectSSE(token)
  }
})

function getRoleTagType(role?: string) {
  if (role === 'doctor') return 'primary'
  if (role === 'patient') return 'success'
  if (role === 'supervisor') return 'warning'
  if (role === 'admin') return 'danger'
  return 'info'
}

function getRoleName(role?: string) {
  if (role === 'doctor') return '执业医生'
  if (role === 'patient') return '患者中心'
  if (role === 'supervisor') return '监管审计'
  if (role === 'admin') return '系统管理'
  return '用户'
}

import { ElMessage, ElMessageBox } from 'element-plus'

const isLabTechnician = computed(() => {
  return auth.user?.role === 'doctor' && Boolean(auth.user?.username?.startsWith('tech_'))
})

const userAffiliationDisplay = computed(() => {
  const u = auth.user
  if (!u) return ''
  if (u.role === 'doctor') {
    const hosp = u.hospital_name || (u.hospital_id === 1 ? '第一人民医院' : (u.hospital_id === 2 ? '省立中心医院' : (u.hospital_id === 3 ? '协和医学中心' : '医疗机构')))
    const dept = u.department_name || (u.department_id === 1 || u.department_id === 3 ? '心血管内科' : (u.department_id === 2 || u.department_id === 4 ? '急诊科' : '临床科室'))
    return `${hosp} · ${dept}`
  }
  if (u.role === 'patient') {
    return '国家健康档案持有者'
  }
  if (u.role === 'supervisor') {
    return '国家卫健委 · 医疗监管审计中心'
  }
  if (u.role === 'admin') {
    return 'MedTrust 平台 · 运维技术部'
  }
  return u.hospital_name || '医疗联盟'
})

async function onLogout() {
  try {
    await ElMessageBox.confirm('确定要退出当前登录账号吗？', '退出系统确认', {
      confirmButtonText: '确认退出',
      cancelButtonText: '取消',
      type: 'info',
    })
  } catch {
    return
  }
  disconnectSSE()
  try {
    await auth.logout()
    ElMessage.success('已安全退出登录')
  } catch (err) {
    console.warn('Logout error:', err)
  } finally {
    router.push('/login')
  }
}
</script>

<style scoped>
.medtrust-layout-wrapper {
  height: 100vh;
  width: 100vw;
  display: flex;
  overflow: hidden;
  background: var(--mt-bg-canvas, #f4f6f9);
}
.medtrust-sidebar {
  background: #ffffff;
  border-right: 1px solid #e8eef5;
  display: flex;
  flex-direction: column;
  transition: width 0.28s cubic-bezier(0.2, 0.8, 0.2, 1);
  box-shadow: 1px 0 8px rgba(15, 23, 42, 0.025);
  z-index: 20;
}
.sidebar-brand {
  height: 60px;
  display: flex;
  align-items: center;
  padding: 0 16px;
  gap: 11px;
  border-bottom: 1px solid #eef2f6;
  flex-shrink: 0;
}
.brand-logo {
  width: 34px;
  height: 34px;
  object-fit: contain;
  filter: drop-shadow(0 2px 6px rgba(2, 132, 199, 0.22));
  transition: transform 0.2s cubic-bezier(0.22, 1, 0.36, 1);
  flex-shrink: 0;
}
.brand-logo:hover {
  transform: scale3d(1.06, 1.06, 1);
}
.brand-info {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.brand-title {
  font-size: 19px;
  font-weight: 800;
  color: #0f172a;
  letter-spacing: -0.4px;
}
.brand-badge {
  font-size: 11px;
  background: var(--mt-primary-soft, #f0f9ff);
  color: var(--mt-primary, #0369a1);
  border: 1px solid var(--mt-primary-border, #bae6fd);
  padding: 2px 5px;
  border-radius: 5px;
  font-weight: 700;
  white-space: nowrap;
}
.menu-category {
  font-size: 12px;
  color: var(--mt-text-muted, #526071);
  font-weight: 700;
  letter-spacing: 0.4px;
  padding: 14px 18px 6px;
  text-transform: uppercase;
}
.medtrust-menu {
  border-right: none;
  flex: 1;
  padding: 6px 0 12px;
  overflow-y: auto;
  overflow-x: hidden;
  --el-menu-bg-color: transparent;
  --el-menu-hover-bg-color: #f4f7fa;
  --el-menu-active-color: #0369a1;
  --el-menu-text-color: #475569;
}
.medtrust-menu:not(.el-menu--collapse) :deep(.el-menu-item),
.medtrust-menu:not(.el-menu--collapse) :deep(.el-sub-menu__title) {
  margin: 3px 10px;
  height: 40px;
  line-height: 40px;
  border-radius: 8px;
  padding: 0 12px !important;
  font-size: 13.5px;
  font-weight: 500;
  color: #475569;
  transition: background-color 0.18s ease, color 0.18s ease, box-shadow 0.18s ease;
}
.medtrust-menu:not(.el-menu--collapse) :deep(.el-sub-menu .el-menu-item) {
  margin: 2px 10px 2px 18px;
  height: 36px;
  line-height: 36px;
  padding-left: 34px !important;
  font-size: 13px;
}
.medtrust-menu :deep(.el-menu-item:hover),
.medtrust-menu :deep(.el-sub-menu__title:hover) {
  background-color: #f4f7fa !important;
  color: #0f172a !important;
}
.medtrust-menu :deep(.el-menu-item.is-active) {
  background-color: #eff8ff !important;
  color: #0369a1 !important;
  font-weight: 650;
  box-shadow: inset 3px 0 0 #0369a1;
}
.medtrust-menu.el-menu--collapse :deep(.el-menu-item),
.medtrust-menu.el-menu--collapse :deep(.el-sub-menu__title) {
  margin: 4px 8px;
  height: 40px;
  border-radius: 8px;
  padding: 0 !important;
  display: flex;
  align-items: center;
  justify-content: center;
}
.medtrust-menu :deep(.el-menu-item.menu-item-with-badge) {
  display: flex !important;
  align-items: center !important;
  justify-content: space-between !important;
  padding-right: 12px !important;
}
.menu-label-text {
  flex: 1;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.nav-pill-badge {
  display: inline-flex !important;
  align-items: center !important;
  justify-content: center !important;
  background-color: #dc2626;
  color: #ffffff;
  font-size: 12px;
  font-weight: 700;
  min-width: 18px;
  height: 18px;
  line-height: 18px;
  padding: 0 6px;
  border-radius: 9999px;
  margin-left: auto;
  flex-shrink: 0;
}
.sidebar-trust-footer {
  padding: 12px 16px;
  border-top: 1px solid #eef2f6;
  display: flex;
  align-items: center;
  gap: 8px;
  background: #fafbfd;
  flex-shrink: 0;
}
.stf-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #047857;
  box-shadow: 0 0 0 3px rgba(4, 120, 87, 0.14);
  flex-shrink: 0;
}
.stf-text {
  font-size: 11px;
  font-weight: 600;
  color: var(--mt-text-muted, #526071);
  letter-spacing: 0.1px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.main-container {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.medtrust-header {
  height: 60px;
  background: rgba(255, 255, 255, 0.96);
  border-bottom: 1px solid #e8eef5;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 22px;
  overflow: hidden !important;
  white-space: nowrap !important;
  z-index: 10;
}
.header-left {
  display: flex;
  align-items: center;
  gap: 14px;
  min-width: 0;
  flex-shrink: 1;
}
.collapse-btn {
  font-size: 18px;
  cursor: pointer;
  color: var(--mt-text-muted, #526071);
  border: none;
  background: transparent;
  padding: 0;
  font-family: inherit;
  width: 32px;
  height: 32px;
  border-radius: 7px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  transition: color 0.18s ease, background-color 0.18s ease;
  flex-shrink: 0;
}
.collapse-btn:hover {
  color: var(--mt-primary, #0369a1);
  background-color: #f1f5f9;
}
.header-breadcrumb {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  overflow: hidden;
}
.crumb-section {
  font-size: 13px;
  font-weight: 500;
  color: var(--mt-text-muted, #526071);
  white-space: nowrap;
}
.crumb-sep {
  font-size: 13px;
  color: #cbd5e1;
  user-select: none;
}
.crumb-current {
  font-size: 14.5px;
  font-weight: 700;
  color: #0f172a;
  letter-spacing: -0.1px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.header-right {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
  overflow: hidden !important;
  white-space: nowrap !important;
  scrollbar-width: none !important;
  -ms-overflow-style: none !important;
}
.header-right::-webkit-scrollbar {
  display: none !important;
  width: 0 !important;
  height: 0 !important;
}
.header-right > * {
  flex-shrink: 0;
}

.trust-telemetry-capsule {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 5px 12px;
  border-radius: 9999px;
  font-size: 12px;
  font-weight: 600;
  cursor: default;
  transition: background-color 0.18s ease, border-color 0.18s ease, color 0.18s ease;
  user-select: none;
  white-space: nowrap;
}
.trust-telemetry-capsule.is-clickable {
  cursor: pointer;
}
.trust-telemetry-capsule.badge-fabric-ok {
  background: #f8fafc;
  color: #334155;
  border: 1px solid #e2e8f0;
}
.trust-telemetry-capsule.badge-fabric-ok:hover {
  background: #f1f5f9;
  border-color: #cbd5e1;
}
.trust-telemetry-capsule.badge-mock-dev {
  background: #fffbeb;
  color: #b45309;
  border: 1px solid #fde68a;
}
.trust-telemetry-capsule.badge-mock-dev:hover {
  background: #fef3c7;
}
.trust-telemetry-capsule.badge-fabric-err {
  background: #fef2f2;
  color: #b91c1c;
  border: 1px solid #fecaca;
}
.trust-telemetry-capsule.badge-fabric-err:hover {
  background: #fee2e2;
}

.capsule-sep {
  width: 1px;
  height: 12px;
  background: #cbd5e1;
}
.capsule-sub-dots {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}
.sub-status-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11px;
  font-weight: 600;
  color: var(--mt-text-muted, #526071);
}
.sub-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  display: inline-block;
}

.mini-pulse-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  display: inline-block;
  flex-shrink: 0;
}
.dot-green {
  background-color: #059669;
  box-shadow: 0 0 0 2px rgba(5, 150, 105, 0.16);
}
.dot-amber {
  background-color: #d97706;
  box-shadow: 0 0 0 2px rgba(217, 119, 6, 0.16);
}
.dot-red {
  background-color: #dc2626;
  box-shadow: 0 0 0 2px rgba(220, 38, 38, 0.18);
}

.chain-badge-text {
  letter-spacing: 0.1px;
  white-space: nowrap;
}
.chain-block-num {
  font-family: var(--mt-font-mono, monospace) !important;
  font-variant-numeric: tabular-nums;
  font-weight: 700;
  font-size: 11.5px;
  padding: 1px 6px;
  border-radius: 9999px;
  background: #eef2f6;
  color: #0f172a;
  white-space: nowrap;
}

.telemetry-popover-card {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.tpc-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding-bottom: 8px;
  border-bottom: 1px solid #eef2f6;
}
.tpc-title {
  font-size: 13px;
  font-weight: 700;
  color: #0f172a;
}
.tpc-tag {
  font-size: 12px;
  font-weight: 700;
  padding: 2px 7px;
  border-radius: 4px;
  background: #f0f9ff;
  color: var(--mt-primary, #0369a1);
  border: 1px solid #bae6fd;
}
.tpc-row {
  background: #f8fafc;
  border: 1px solid #eef2f6;
  border-radius: 8px;
  padding: 8px 10px;
}
.tpc-row-head {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  color: #0f172a;
  margin-bottom: 3px;
}
.tpc-block {
  margin-left: auto;
  font-size: 12px;
  font-weight: 700;
  color: var(--mt-primary, #0369a1);
  background: #f0f9ff;
  padding: 1px 6px;
  border-radius: 4px;
}
.tpc-row-desc {
  font-size: 12px;
  color: var(--mt-text-muted, #526071);
  line-height: 1.45;
  word-break: break-word;
}
.tpc-footer {
  font-size: 12px;
  font-weight: 600;
  color: var(--mt-primary, #0369a1);
  text-align: right;
  padding-top: 2px;
}

.header-user-status-tag {
  font-weight: 700;
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.status-mini-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  display: inline-block;
}
.dot-green-mini {
  background: #059669;
}
.dot-red-mini {
  background: #ffffff;
}
.dot-gray-mini {
  background: #94a3b8;
}

.status-warning-tag {
  font-weight: 700;
}
.user-profile {
  display: flex;
  align-items: center;
  gap: 8px;
}
.user-profile.clickable {
  cursor: pointer;
  padding: 4px 10px 4px 6px;
  border-radius: 8px;
  border: 1px solid transparent;
  background: transparent;
  font: inherit;
  text-align: left;
  transition: background-color 0.18s ease, border-color 0.18s ease;
}
.user-profile.clickable:hover {
  background: #f8fafc;
  border-color: #e2e8f0;
}

.user-meta-stacked {
  display: flex;
  flex-direction: column;
  line-height: 1.25;
}
.user-name {
  font-size: 13px;
  font-weight: 650;
  color: #0f172a;
}
.user-affiliation {
  font-size: 11px;
  color: var(--mt-text-muted, #526071);
  max-width: 170px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.logout-btn {
  color: var(--mt-text-muted, #526071) !important;
  width: 32px;
  height: 32px;
  border-radius: 8px;
  padding: 0 !important;
  transition: color 0.18s ease, background-color 0.18s ease;
}
.logout-btn:hover {
  color: #dc2626 !important;
  background-color: #fef2f2 !important;
}
.medtrust-main {
  flex: 1;
  padding: 0;
  overflow-y: auto;
  overflow-x: hidden;
  scrollbar-gutter: stable;
  /* 不可启用 contain: layout，否则会创建包含块并劫持后代 position: fixed 弹窗/抽屉的视口定位 */
  background: var(--mt-bg-canvas, #f4f6f9);
}
.medtrust-main-inner {
  padding: 24px 26px 96px 26px;
  min-height: 100%;
  overflow-x: clip;
}

/* GPU 硬件加速丝滑路由切换动效 */
.fade-slide-enter-active {
  transition: opacity 0.18s cubic-bezier(0.16, 1, 0.3, 1),
              transform 0.18s cubic-bezier(0.16, 1, 0.3, 1);
  will-change: transform, opacity;
}
.fade-slide-leave-active {
  transition: opacity 0.11s ease-in,
              transform 0.11s ease-in;
  will-change: transform, opacity;
}
.fade-slide-enter-from {
  opacity: 0;
  transform: translate3d(0, 6px, 0);
}
.fade-slide-leave-to {
  opacity: 0;
  transform: translate3d(0, -4px, 0);
}

@media (max-width: 1480px) {
  .chain-block-num {
    display: none !important;
  }
}

@media (max-width: 1320px) {
  .user-affiliation {
    display: none !important;
  }
  .capsule-sep,
  .capsule-sub-dots {
    display: none !important;
  }
  .header-right {
    gap: 8px !important;
  }
}

@media (max-width: 1180px) {
  .crumb-section,
  .crumb-sep {
    display: none !important;
  }
}

@media (max-width: 1024px) {
  .role-badge {
    display: none !important;
  }
  .trust-telemetry-capsule {
    padding: 4px 9px !important;
    font-size: 11px !important;
  }
  .medtrust-header {
    padding: 0 14px !important;
  }
}
</style>
