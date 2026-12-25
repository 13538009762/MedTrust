<template>
  <el-container class="medtrust-layout-wrapper">
    <!-- 全画幅清透冰蓝光影与丝绸流光背景层 -->
    <div class="layout-ambient-backdrop" aria-hidden="true">
      <div class="ambient-mesh-orb orb-center-left"></div>
      <div class="ambient-mesh-orb orb-center-right"></div>
      <div class="ambient-mesh-orb orb-bottom-center"></div>
      <svg class="ambient-silk-svg" viewBox="0 0 1440 360" preserveAspectRatio="none">
        <defs>
          <linearGradient id="mtTopWash" x1="15%" y1="0%" x2="90%" y2="100%">
            <stop offset="0%" stop-color="#e3f0ff" stop-opacity="0.15" />
            <stop offset="48%" stop-color="#c9e2ff" stop-opacity="0.62" />
            <stop offset="82%" stop-color="#b6d7ff" stop-opacity="0.52" />
            <stop offset="100%" stop-color="#dcecff" stop-opacity="0.1" />
          </linearGradient>
          <linearGradient id="mtSilkRibbonA" x1="0%" y1="100%" x2="100%" y2="0%">
            <stop offset="0%" stop-color="#ffffff" stop-opacity="0.05" />
            <stop offset="35%" stop-color="#ffffff" stop-opacity="0.72" />
            <stop offset="70%" stop-color="#d4e8ff" stop-opacity="0.68" />
            <stop offset="100%" stop-color="#b3d4ff" stop-opacity="0.32" />
          </linearGradient>
          <linearGradient id="mtSilkRibbonB" x1="10%" y1="100%" x2="95%" y2="0%">
            <stop offset="0%" stop-color="#cbe3ff" stop-opacity="0.12" />
            <stop offset="45%" stop-color="#a8ceff" stop-opacity="0.38" />
            <stop offset="78%" stop-color="#ffffff" stop-opacity="0.68" />
            <stop offset="100%" stop-color="#d8ebff" stop-opacity="0.18" />
          </linearGradient>
          <linearGradient id="mtSilkCrest" x1="0%" y1="100%" x2="100%" y2="0%">
            <stop offset="0%" stop-color="#ffffff" stop-opacity="0" />
            <stop offset="45%" stop-color="#ffffff" stop-opacity="0.85" />
            <stop offset="100%" stop-color="#ffffff" stop-opacity="0.15" />
          </linearGradient>
        </defs>
        <path d="M236,0 L1440,0 L1440,245 C1240,210 1050,275 830,195 C620,120 420,185 236,130 Z" fill="url(#mtTopWash)" />
        <path d="M320,250 C520,175 680,15 960,0 L1185,0 C930,68 780,225 510,278 C420,295 360,280 320,250 Z" fill="url(#mtSilkRibbonA)" />
        <path d="M560,295 C775,200 945,48 1280,0 L1440,0 L1440,125 C1210,132 1030,245 780,315 C680,342 610,325 560,295 Z" fill="url(#mtSilkRibbonB)" />
        <path d="M415,245 C625,168 775,38 1045,0" fill="none" stroke="url(#mtSilkCrest)" stroke-width="2.2" />
        <path d="M645,286 C860,182 1020,58 1345,0" fill="none" stroke="url(#mtSilkCrest)" stroke-width="1.8" />
      </svg>
    </div>

    <SidebarNav
      :is-mobile="isMobile"
      :mobile-drawer-visible="mobileDrawerVisible"
      :effective-collapse="effectiveCollapse"
      :active-menu="activeMenu"
      :current-path="route.path"
      :role="auth.user?.role"
      :is-lab-technician="isLabTechnician"
      :pending-count="pendingCount"
      :can-use-ai-assistant="canUseAiAssistant"
      @go-home="goHome"
      @open-ai="openAiWorkspace"
    />

    <div
      v-if="isMobile && mobileDrawerVisible"
      class="mobile-sidebar-backdrop"
      aria-hidden="true"
      @click="mobileDrawerVisible = false"
    ></div>

    <el-container class="main-container">
      <TopHeaderBar
        :is-mobile="isMobile"
        :mobile-drawer-visible="mobileDrawerVisible"
        :is-collapse="isCollapse"
        :current-section-label="currentSectionLabel"
        :short-section-name="shortSectionName"
        :current-page-label="currentPageLabel"
        :has-active-sub-tab="hasActiveSubTab"
        :visible-sub-tabs="visibleSubTabs"
        :overflow-sub-tabs="overflowSubTabs"
        :current-route-sub-tabs="currentRouteSubTabs"
        :current-active-sub-tab-id="currentActiveSubTabId"
        :chain-status="chainStatus"
        :chain-badge-class="chainBadgeClass"
        :chain-dot-class="chainDotClass"
        :chain-badge-text="chainBadgeText"
        :system-status-label="systemStatusLabel"
        :chain-tooltip="chainTooltip"
        :ipfs-dot-class="ipfsDotClass"
        :ipfs-status-title="ipfsStatusTitle"
        :ipfs-tooltip="ipfsTooltip"
        :is-channel-online="isSSEConnected"
        :can-open-chain-overview="canOpenChainOverview"
        :current-clock-text="currentClockText"
        :current-date-full="currentDateFull"
        :header-notifications="headerNotifications"
        :unread-notification-count="unreadNotificationCount"
        :user="auth.user"
        :header-user-title="headerUserTitle"
        :role-label="getRoleName(auth.user?.role)"
        :user-affiliation-display="userAffiliationDisplay"
        @toggle-sidebar="handleSidebarToggle"
        @go-home="goHome"
        @base-tab-click="handleBasePageTabClick"
        @activate-sub-tab="workspaceTabs.activateSubTab"
        @close-sub-tab="workspaceTabs.closeSubTab"
        @close-all-sub-tabs="workspaceTabs.closeAllSubTabs(activeMenu)"
        @chain-badge-click="onChainBadgeClick"
        @mark-all-read="markAllNotificationsRead"
        @refresh-notifications="fetchHeaderNotifications"
        @notification-click="handleNotificationClick"
        @user-command="handleUserMenuCommand"
      />

      <el-main ref="mainScrollRef" class="medtrust-main" :class="{ 'is-fullbleed-workspace': isFullBleedWorkspace }">
        <div class="medtrust-main-inner" :class="{ 'is-fullbleed-workspace': isFullBleedWorkspace }">
          <el-alert
            v-if="auth.user?.hospital_status === 0"
            type="error"
            show-icon
            :closable="false"
            style="margin-bottom: 14px;"
            :title="`您所属医疗机构（${auth.user?.hospital_name || '当前机构'}）已被管理员停用，当前仅可查看个人档案，临床接诊、检查回传与病历调阅已暂停`"
          />
          <router-view v-slot="{ Component }">
            <transition name="mt-view-rise" mode="out-in">
              <keep-alive :include="cachedViewNames">
                <component :is="Component" :key="cachedComponentKey" />
              </keep-alive>
            </transition>
          </router-view>
        </div>
      </el-main>
    </el-container>
  </el-container>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useAuthStore, onAuthCleared } from '@/stores/auth'
import { useWorkspaceTabsStore, normalizeWorkspaceRouteKey, type ClinicalSubTab } from '@/stores/workspaceTabs'
import { getMeApi } from '@/api'
import { useSSE } from '@/composables/useSSE'
import { useHospitalDirectoryStore } from '@/stores/hospitalDirectory'
import SidebarNav from './components/SidebarNav.vue'
import TopHeaderBar from './components/TopHeaderBar.vue'
import { useHeaderNotifications } from './composables/useHeaderNotifications'
import { useInfrastructureTelemetry } from './composables/useInfrastructureTelemetry'

const isCollapse = ref(false)
const viewportWidth = ref(window.innerWidth)
const isMobile = computed(() => viewportWidth.value <= 768)
const mobileDrawerVisible = ref(false)
const effectiveCollapse = computed(() => (isMobile.value ? false : isCollapse.value))
const mainScrollRef = ref<{ $el?: HTMLElement } | null>(null)
const route = useRoute()
const router = useRouter()

const auth = useAuthStore()
const hospitalStore = useHospitalDirectoryStore()
const workspaceTabs = useWorkspaceTabsStore()
const { isConnected: isSSEConnected, connect: connectSSE, disconnect: disconnectSSE, addEventListener: addSSEListener } = useSSE()

const {
  pendingCount,
  headerNotifications,
  unreadNotificationCount,
  fetchHeaderNotifications,
  appendSSENotification,
  markAllNotificationsRead,
  handleNotificationClick,
  checkPendingConsent,
  handleNotificationsSync,
} = useHeaderNotifications(() => ({ id: auth.user?.id, role: auth.user?.role }))

const {
  chainStatus,
  currentClockText,
  currentDateFull,
  ipfsDotClass,
  ipfsStatusTitle,
  ipfsTooltip,
  chainBadgeText,
  systemStatusLabel,
  chainTooltip,
  chainBadgeClass,
  chainDotClass,
  fetchChainStatus,
  startClock,
  stopClock,
  scheduleRouteChunksPrefetch,
  cancelRouteChunksPrefetch,
} = useInfrastructureTelemetry(() => auth.user?.role)

function handleSidebarToggle() {
  if (isMobile.value) {
    mobileDrawerVisible.value = !mobileDrawerVisible.value
  } else {
    isCollapse.value = !isCollapse.value
  }
}

watch(() => route.path, () => {
  mobileDrawerVisible.value = false
})

watch(isMobile, (mobile) => {
  if (!mobile) {
    mobileDrawerVisible.value = false
  }
})

const canUseAiAssistant = computed(
  () => auth.user?.role !== 'technician' && !auth.user?.must_change_pwd,
)
const isFullBleedWorkspace = computed(() => route.path === '/ai-assistant')
const canOpenChainOverview = computed(() => auth.user?.role === 'supervisor' || auth.user?.role === 'admin')
const isLabTechnician = computed(() => auth.user?.role === 'technician')

function openAiWorkspace() {
  mobileDrawerVisible.value = false
  if (route.path !== '/ai-assistant') {
    router.push('/ai-assistant')
  }
}

const cachedViewNames = [
  'DoctorRecordsView',
  'CrossQueryView',
  'PatientEmergencySearchView',
  'LabCenterView',
  'AiAssistantView',
]
const keepAliveEpoch = ref(0)
const unregisterKeepAliveAuthCleared = onAuthCleared(() => {
  keepAliveEpoch.value += 1
})

const activeMenu = computed(() => normalizeWorkspaceRouteKey(route.path))
const currentRouteSubTabs = computed<ClinicalSubTab[]>(() => workspaceTabs.getSubTabsForRoute(activeMenu.value))
const currentActiveSubTabId = computed<string | null>(() => workspaceTabs.getActiveSubTabId(activeMenu.value))
const hasActiveSubTab = computed(() =>
  Boolean(currentActiveSubTabId.value && currentRouteSubTabs.value.some((t) => t.id === currentActiveSubTabId.value)),
)
const maxVisibleSubTabs = computed(() => (viewportWidth.value >= 1520 ? 2 : 1))
const visibleSubTabs = computed<ClinicalSubTab[]>(() => {
  const all = currentRouteSubTabs.value
  const limit = maxVisibleSubTabs.value
  if (all.length <= limit) return all
  const active = all.find((t) => t.id === currentActiveSubTabId.value)
  if (!active) return all.slice(-limit)
  if (limit === 1) return [active]
  const others = all.filter((t) => t.id !== active.id)
  return [...others.slice(-(limit - 1)), active]
})
const overflowSubTabs = computed<ClinicalSubTab[]>(() => {
  const visibleIds = new Set(visibleSubTabs.value.map((t) => t.id))
  return currentRouteSubTabs.value.filter((t) => !visibleIds.has(t.id))
})

function handleBasePageTabClick() {
  if (hasActiveSubTab.value) {
    workspaceTabs.returnToBaseList(activeMenu.value)
  }
}

const routeMetaMap = computed<Record<string, { section: string; title: string }>>(() => ({
  '/doctor/records': { section: '医疗文档工作台', title: '就诊记录与初诊录入' },
  '/doctor/patient-search': { section: '医疗文档工作台', title: '患者检索与急救调阅' },
  '/doctor/lab-center': {
    section: isLabTechnician.value ? '医技检查工作台' : '医疗文档工作台',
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
  '/patient/audits': { section: '患者健康中心', title: '访问审计轨迹' },
  '/supervisor/overview': { section: '医疗监管审计中心', title: '全网存证监控大屏' },
  '/supervisor/emergency': { section: '医疗监管审计中心', title: '紧急访问事件审核台' },
  '/supervisor/audits': { section: '医疗监管审计中心', title: '可信审计日志溯源' },
  '/supervisor/verify': { section: '医疗监管审计中心', title: '动态防篡改核验' },
  '/admin/users': { section: '系统运维控制台', title: '用户账号与状态惩戒' },
  '/admin/account-requests': { section: '系统运维控制台', title: '实名与离职审批' },
  '/admin/hospitals': { section: '系统运维控制台', title: '医院与科室字典' },
  '/ai-assistant': { section: '受控智能辅助', title: '受控检索 AI 工作台' },
  '/personal': { section: '账户与个人中心', title: '我的信息与设置' },
}))

const currentSectionLabel = computed(() => routeMetaMap.value[route.path]?.section || 'MedTrust 2.0')
const shortSectionName = computed(() => {
  const sec = currentSectionLabel.value
  if (sec.includes('工作台')) return '工作台'
  if (sec.includes('跨院')) return '跨院查询'
  if (sec.includes('患者')) return '健康中心'
  if (sec.includes('监管')) return '监管审计'
  if (sec.includes('运维')) return '运维台'
  if (sec.includes('受控智能')) return 'AI 辅助'
  return sec
})
const currentPageLabel = computed(() => routeMetaMap.value[route.path]?.title || '跨机构医疗数据可信共享平台')

watch(activeMenu, (nextKey) => workspaceTabs.setCurrentRouteKey(nextKey), { immediate: true })

const routeViewKey = computed(() => (route.name === 'doctor-query-scope' ? 'doctor-query-scope' : route.path))
const cachedComponentKey = computed(() => `${routeViewKey.value}_${keepAliveEpoch.value}`)

function getRoleHomePath(): string {
  const role = auth.user?.role
  if (role === 'technician') return '/doctor/lab-center'
  if (role === 'doctor') return '/doctor/records'
  if (role === 'patient') return '/patient/records'
  if (role === 'supervisor') return '/supervisor/overview'
  if (role === 'admin') return '/admin/users'
  return '/personal'
}

function goHome() {
  const target = getRoleHomePath()
  if (route.path !== target) router.push(target)
}

function onChainBadgeClick() {
  if (canOpenChainOverview.value) router.push('/supervisor/overview')
}

function handleWindowResize() {
  viewportWidth.value = window.innerWidth
  if (window.innerWidth < 1200) isCollapse.value = true
}

async function refreshCurrentUserProfile() {
  if (!auth.token) return
  try {
    const res = await getMeApi({ silent: true })
    if (res?.code === 200 && res.data) auth.setUser(res.data)
  } catch {
    // 401 与 403 ACCOUNT_DISABLED 由 client.ts 全局处理
  }
}

let removeSSEListener: (() => void) | null = null

onMounted(() => {
  handleWindowResize()
  window.addEventListener('resize', handleWindowResize)
  window.addEventListener('medtrust:notifications-sync', handleNotificationsSync)
  scheduleRouteChunksPrefetch()
  startClock()

  if (auth.token) {
    void refreshCurrentUserProfile()
    void hospitalStore.ensureLoaded()
  }
  if (!auth.user?.must_change_pwd) {
    void checkPendingConsent()
    void fetchChainStatus()
    void fetchHeaderNotifications()
    if (auth.token) connectSSE(auth.token)
  }

  removeSSEListener = addSSEListener((event) => {
    appendSSENotification(event)
    if (event.type === 'access_request' && auth.user?.role === 'patient') void checkPendingConsent()
    if (event.type === 'user_status_changed') void refreshCurrentUserProfile()
  })
})

onUnmounted(() => {
  stopClock()
  cancelRouteChunksPrefetch()
  window.removeEventListener('resize', handleWindowResize)
  window.removeEventListener('medtrust:notifications-sync', handleNotificationsSync)
  if (removeSSEListener) {
    removeSSEListener()
    removeSSEListener = null
  }
  unregisterKeepAliveAuthCleared()
  disconnectSSE()
})

let lastRouteRefreshAt = 0
watch(() => route.path, (nextPath, prevPath) => {
  const scrollEl = mainScrollRef.value?.$el
  if (scrollEl && scrollEl.scrollTop !== 0) scrollEl.scrollTop = 0
  if (auth.user?.must_change_pwd) return
  const isInPlaceCrossQuerySwitch =
    Boolean(prevPath && prevPath.startsWith('/doctor/query/')) && nextPath.startsWith('/doctor/query/')
  if (!isInPlaceCrossQuerySwitch) {
    const now = Date.now()
    if (now - lastRouteRefreshAt >= 1500) {
      lastRouteRefreshAt = now
      void checkPendingConsent()
      void fetchChainStatus()
      void fetchHeaderNotifications()
    }
  }
  if (auth.token && !isSSEConnected.value) connectSSE(auth.token)
})

watch(() => auth.user?.must_change_pwd, (mustChange, prevMustChange) => {
  if (prevMustChange && !mustChange && auth.token) {
    void checkPendingConsent()
    void fetchChainStatus()
    void fetchHeaderNotifications()
    connectSSE(auth.token)
  }
})

function getRoleName(role?: string) {
  if (role === 'doctor') return '执业医生'
  if (role === 'technician') return '医技中心'
  if (role === 'patient') return '患者中心'
  if (role === 'supervisor') return '监管审计'
  if (role === 'admin') return '系统管理'
  return '用户'
}

const headerUserTitle = computed(() => {
  const u = auth.user
  if (!u || u.role === 'patient') return ''
  return (u.title || '').trim()
})

const userAffiliationDisplay = computed(() => {
  const u = auth.user
  if (!u) return ''
  if (u.role === 'doctor' || u.role === 'technician') {
    const hosp = u.hospital_name || hospitalStore.resolveName(u.hospital_id)
    const fallbackDept = u.role === 'technician' ? '检验/影像中心' : '临床科室'
    return `${hosp} · ${u.department_name || fallbackDept}`
  }
  if (u.role === 'patient') return '国家健康档案持有者'
  if (u.role === 'supervisor') return '国家卫健委 · 医疗监管审计中心'
  if (u.role === 'admin') return 'MedTrust 平台 · 运维技术部'
  return u.hospital_name || '医疗联盟'
})

function handleUserMenuCommand(cmd: string) {
  if (cmd === 'personal') router.push('/personal')
  else if (cmd === 'overview') router.push('/supervisor/overview')
  else if (cmd === 'logout') void onLogout()
}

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
  position: relative;
  height: 100vh;
  width: 100vw;
  display: flex;
  overflow: hidden;
  background: linear-gradient(135deg, #e5f1ff 0%, #f1f7ff 42%, #e4effe 76%, #edf3ff 100%);
}

.layout-ambient-backdrop {
  position: absolute;
  inset: 0;
  pointer-events: none;
  z-index: 1;
  overflow: hidden;
  contain: strict;
}

.ambient-mesh-orb {
  position: absolute;
  border-radius: 50%;
  pointer-events: none;
}

.orb-center-left {
  width: 720px;
  height: 720px;
  left: 12%;
  top: 16%;
  background: radial-gradient(circle, rgba(96, 165, 250, 0.24) 0%, rgba(147, 197, 253, 0.12) 42%, rgba(147, 197, 253, 0) 70%);
}

.orb-center-right {
  width: 780px;
  height: 780px;
  right: -10%;
  top: 24%;
  background: radial-gradient(circle, rgba(129, 140, 248, 0.22) 0%, rgba(96, 165, 250, 0.12) 42%, rgba(96, 165, 250, 0) 70%);
}

.orb-bottom-center {
  width: 840px;
  height: 560px;
  left: 28%;
  bottom: -20%;
  background: radial-gradient(circle, rgba(56, 189, 248, 0.2) 0%, rgba(147, 197, 253, 0.1) 44%, rgba(147, 197, 253, 0) 72%);
}

.ambient-silk-svg {
  position: relative;
  z-index: 1;
  width: 100%;
  height: 360px;
  display: block;
}

.main-container {
  position: relative;
  z-index: 10;
  flex: 1;
  display: flex;
  flex-direction: column;
  min-width: 0;
  background: transparent;
}

.medtrust-main {
  flex: 1;
  padding: 0;
  overflow-y: auto;
  overflow-x: hidden;
  scrollbar-gutter: stable;
  background: transparent;
}

.medtrust-main.is-fullbleed-workspace {
  overflow: hidden;
  scrollbar-gutter: auto;
  display: flex;
  flex-direction: column;
}

.medtrust-main-inner {
  position: relative;
  padding: 16px 24px 72px 24px;
  min-height: 100%;
  overflow-x: clip;
}

.medtrust-main-inner.is-fullbleed-workspace {
  flex: 1;
  height: 100%;
  min-height: 0;
  padding: 14px 20px 18px 20px;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.mobile-sidebar-backdrop {
  position: fixed;
  inset: 0;
  z-index: 2050;
  background: rgba(15, 23, 42, 0.42);
  backdrop-filter: blur(2px);
}

@media (max-width: 768px) {
  .medtrust-main-inner {
    padding: 12px 12px 48px 12px;
  }
  .medtrust-main-inner.is-fullbleed-workspace {
    padding: 8px 8px 10px 8px;
  }
}
</style>
