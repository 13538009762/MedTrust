<template>
  <el-aside
    :width="isMobile ? '248px' : (effectiveCollapse ? '68px' : '236px')"
    :class="['medtrust-sidebar', { 'is-mobile-drawer': isMobile, 'is-mobile-open': isMobile && mobileDrawerVisible }]"
  >
    <div class="sidebar-brand" :class="{ 'is-collapsed': effectiveCollapse }" role="button" tabindex="0" @click="emit('go-home')" @keydown.enter.prevent="emit('go-home')">
      <div class="brand-emblem-box">
        <img src="/emblem.png" class="brand-logo" alt="MedTrust Emblem" />
      </div>
      <div v-if="!effectiveCollapse" class="brand-info">
        <span class="brand-title">MedTrust</span>
        <span class="brand-subtitle">医疗文档共享平台</span>
      </div>
    </div>

    <el-menu
      :default-active="activeMenu"
      router
      :collapse="effectiveCollapse"
      :collapse-transition="false"
      :default-openeds="['/doctor/query']"
      class="medtrust-menu"
    >
      <!-- 医生 / 医技菜单 -->
      <template v-if="role === 'doctor' || role === 'technician'">
        <template v-if="isLabTechnician">
          <div v-if="!effectiveCollapse" class="menu-category">医技检查工作台</div>
          <el-menu-item index="/doctor/lab-center">
            <el-icon><Tickets /></el-icon>
            <span>医技检查中心</span>
          </el-menu-item>
        </template>
        <template v-else>
          <div v-if="!effectiveCollapse" class="menu-category">医疗文档工作台</div>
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
      <template v-if="role === 'patient'">
        <div v-if="!effectiveCollapse" class="menu-category">患者健康中心</div>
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
        <el-menu-item index="/patient/audits">
          <el-icon><Monitor /></el-icon>
          <span>访问审计轨迹</span>
        </el-menu-item>
      </template>

      <!-- 监管人员菜单 -->
      <template v-if="role === 'supervisor'">
        <div v-if="!effectiveCollapse" class="menu-category">医疗监管审计中心</div>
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
      <template v-if="role === 'admin'">
        <div v-if="!effectiveCollapse" class="menu-category">系统运维控制台</div>
        <el-menu-item index="/admin/users">
          <el-icon><User /></el-icon>
          <span>用户账号与状态惩戒</span>
        </el-menu-item>
        <el-menu-item index="/admin/account-requests">
          <el-icon><Document /></el-icon>
          <span>实名与离职审批</span>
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
      <div v-if="!effectiveCollapse" class="menu-category">账户与个人中心</div>
      <el-menu-item index="/personal">
        <el-icon><UserFilled /></el-icon>
        <span>我的信息与设置</span>
      </el-menu-item>
    </el-menu>

    <!-- 侧边栏受控 AI 检索入口 -->
    <div v-if="canUseAiAssistant" class="sidebar-ai-section" :class="{ 'is-collapsed': effectiveCollapse }">
      <el-tooltip :disabled="!effectiveCollapse" content="受控检索（AI 智能工作台）" placement="right">
        <button
          type="button"
          class="sidebar-ai-trigger"
          :class="{ 'is-collapsed': effectiveCollapse, 'is-active': currentPath === '/ai-assistant' }"
          aria-label="打开 MedTrust 受控检索 AI 工作台"
          @click="emit('open-ai')"
        >
          <span class="sai-icon-wrap" aria-hidden="true">
            <el-icon :size="16"><Service /></el-icon>
          </span>
          <template v-if="!effectiveCollapse">
            <span class="sai-label">受控检索</span>
            <span class="sai-badge">AI</span>
          </template>
        </button>
      </el-tooltip>
    </div>

    <!-- 侧边栏可信安全徽章 -->
    <div v-if="!effectiveCollapse" class="sidebar-trust-section">
      <div class="sidebar-trust-card">
        <div class="stc-shield-badge" aria-hidden="true">
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none">
            <path d="M12 2L4 5.4V11.2C4 16.4 7.4 21.1 12 22.5C16.6 21.1 20 16.4 20 11.2V5.4L12 2Z" fill="url(#mtShieldGrad)" />
            <path d="M9.2 12.2L11.1 14.1L15.2 9.8" stroke="#ffffff" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" />
            <defs>
              <linearGradient id="mtShieldGrad" x1="4" y1="2" x2="20" y2="22.5" gradientUnits="userSpaceOnUse">
                <stop stop-color="#3b93ff" />
                <stop offset="1" stop-color="#1677ff" />
              </linearGradient>
            </defs>
          </svg>
        </div>
        <div class="stc-copy">
          <div class="stc-title">安全 · 可信 · 高效</div>
          <div class="stc-sub">让医疗数据更有价值 · Fabric</div>
        </div>
      </div>
    </div>

    <!-- 侧边栏底部建筑柔光插画与版本号 -->
    <div v-if="!effectiveCollapse" class="sidebar-atmosphere-footer">
      <div class="sidebar-bottom-artwork" aria-hidden="true">
        <div class="sidebar-campus-photo"></div>
        <svg class="sidebar-crosses-svg" viewBox="0 0 236 220" fill="none">
          <defs>
            <linearGradient id="mtCrossSoft" x1="0%" y1="0%" x2="100%" y2="100%">
              <stop offset="0%" stop-color="#9bc7ff" stop-opacity="0.46" />
              <stop offset="100%" stop-color="#d2e7ff" stop-opacity="0.18" />
            </linearGradient>
            <linearGradient id="mtCrossLight" x1="0%" y1="0%" x2="0%" y2="100%">
              <stop offset="0%" stop-color="#b7d8ff" stop-opacity="0.52" />
              <stop offset="100%" stop-color="#e3f0ff" stop-opacity="0.16" />
            </linearGradient>
          </defs>
          <path d="M168 20 H182 V38 H200 V52 H182 V70 H168 V52 H150 V38 H168 Z" fill="url(#mtCrossSoft)" />
          <path d="M126 62 H134 V72 H144 V80 H134 V90 H126 V80 H116 V72 H126 Z" fill="url(#mtCrossLight)" />
          <path d="M196 86 H202 V93 H209 V99 H202 V106 H196 V99 H189 V93 H196 Z" fill="url(#mtCrossLight)" opacity="0.85" />
          <path d="M0 120 Q118 84 236 112 L236 220 L0 220 Z" fill="url(#mtCrossLight)" opacity="0.22" />
        </svg>
      </div>
      <div class="sidebar-version-bar">MedTrust v2.0.0</div>
    </div>
  </el-aside>
</template>

<script setup lang="ts">
import { Bell, CircleCheck, Service } from '@element-plus/icons-vue'
import type { UserRole } from '@/types'

defineProps<{
  isMobile: boolean
  mobileDrawerVisible: boolean
  effectiveCollapse: boolean
  activeMenu: string
  currentPath: string
  role?: UserRole
  isLabTechnician: boolean
  pendingCount: number
  canUseAiAssistant: boolean
}>()

const emit = defineEmits<{
  (e: 'go-home'): void
  (e: 'open-ai'): void
}>()
</script>

<style scoped>
.medtrust-sidebar {
  position: relative;
  z-index: 20;
  background: linear-gradient(180deg, rgba(255, 255, 255, 0.94) 0%, rgba(247, 251, 255, 0.92) 66%, rgba(236, 245, 255, 0.9) 100%);
  border-right: 1px solid rgba(255, 255, 255, 0.9);
  display: flex;
  flex-direction: column;
  transition: width 0.28s cubic-bezier(0.2, 0.8, 0.2, 1);
  box-shadow: 6px 0 28px -12px rgba(22, 74, 150, 0.12);
  overflow: hidden;
}

.sidebar-brand {
  position: relative;
  z-index: 2;
  height: 66px;
  display: flex;
  align-items: center;
  padding: 0 20px;
  gap: 12px;
  flex-shrink: 0;
  cursor: pointer;
  user-select: none;
}

.sidebar-brand.is-collapsed {
  justify-content: center;
  padding: 0;
}

.brand-emblem-box {
  width: 38px;
  height: 38px;
  border-radius: 12px;
  background: linear-gradient(145deg, #eef6ff 0%, #dbeafe 100%);
  border: 1px solid rgba(147, 197, 253, 0.65);
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  box-shadow: 0 4px 12px -4px rgba(22, 119, 255, 0.28);
}

.brand-logo {
  width: 28px;
  height: 28px;
  object-fit: contain;
  transition: transform 0.2s cubic-bezier(0.22, 1, 0.36, 1);
}

.sidebar-brand:hover .brand-logo {
  transform: scale3d(1.06, 1.06, 1);
}

.brand-info {
  display: flex;
  flex-direction: column;
  min-width: 0;
  line-height: 1.2;
}

.brand-title {
  font-size: 19px;
  font-weight: 800;
  color: #0f2544;
  letter-spacing: -0.02em;
}

.brand-subtitle {
  font-size: 11.5px;
  font-weight: 500;
  color: #6b7f99;
  margin-top: 2px;
  white-space: nowrap;
}

.menu-category {
  font-size: 12px;
  color: #1e3a5f;
  font-weight: 700;
  letter-spacing: 0.3px;
  padding: 10px 20px 4px;
}

.medtrust-menu {
  position: relative;
  z-index: 2;
  border-right: none;
  flex: 1;
  min-height: 0;
  padding: 2px 0 8px;
  overflow-y: auto;
  overflow-x: hidden;
  --el-menu-bg-color: transparent;
  --el-menu-hover-bg-color: rgba(22, 119, 255, 0.06);
  --el-menu-active-color: #1677ff;
  --el-menu-text-color: #445976;
}

.medtrust-menu:not(.el-menu--collapse) :deep(.el-menu-item),
.medtrust-menu:not(.el-menu--collapse) :deep(.el-sub-menu__title) {
  margin: 2px 12px;
  height: 38px;
  line-height: 38px;
  border-radius: 10px;
  padding: 0 14px !important;
  font-size: 13.5px;
  font-weight: 500;
  color: #445976;
  transition: none !important;
}

.medtrust-menu:not(.el-menu--collapse) :deep(.el-sub-menu .el-menu-item) {
  margin: 1.5px 12px 1.5px 20px;
  height: 34px;
  line-height: 34px;
  padding-left: 34px !important;
  font-size: 13px;
  color: #526782;
}

.medtrust-menu :deep(.el-menu-item:hover),
.medtrust-menu :deep(.el-sub-menu__title:hover) {
  background-color: rgba(22, 119, 255, 0.07) !important;
  color: #1677ff !important;
}

.medtrust-menu :deep(.el-menu-item.is-active) {
  background: linear-gradient(90deg, #ddeeff 0%, #edf6ff 100%) !important;
  color: #1677ff !important;
  font-weight: 650;
  box-shadow: inset 3.5px 0 0 #1677ff, 0 2px 10px -4px rgba(22, 119, 255, 0.24);
}

.medtrust-menu :deep(.el-menu-item .el-icon),
.medtrust-menu :deep(.el-sub-menu__title .el-icon) {
  font-size: 16px;
}

.medtrust-menu.el-menu--collapse :deep(.el-menu-item),
.medtrust-menu.el-menu--collapse :deep(.el-sub-menu__title) {
  margin: 4px 10px;
  height: 42px;
  border-radius: 10px;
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
  background-color: #e11d48;
  color: #ffffff;
  font-size: 11px;
  font-weight: 700;
  min-width: 18px;
  height: 18px;
  line-height: 18px;
  padding: 0 6px;
  border-radius: 9999px;
  margin-left: auto;
  flex-shrink: 0;
}

.sidebar-ai-section {
  position: relative;
  z-index: 2;
  padding: 6px 14px 2px;
  flex-shrink: 0;
}

.sidebar-ai-section.is-collapsed {
  padding: 6px 10px 4px;
}

.sidebar-ai-trigger {
  width: 100%;
  height: 40px;
  border-radius: 11px;
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 0 12px;
  font: inherit;
  font-size: 13.5px;
  font-weight: 650;
  color: #1677ff;
  background: linear-gradient(135deg, rgba(22, 119, 255, 0.1) 0%, rgba(59, 147, 255, 0.14) 100%);
  border: 1px solid rgba(22, 119, 255, 0.24);
  cursor: pointer;
  transition: background 0.18s ease, color 0.18s ease, border-color 0.18s ease, box-shadow 0.18s ease;
}

.sidebar-ai-trigger:hover,
.sidebar-ai-trigger.is-active {
  background: linear-gradient(135deg, #2f88ff 0%, #1668f3 100%);
  border-color: rgba(22, 104, 243, 0.9);
  color: #ffffff;
  box-shadow: 0 8px 18px -8px rgba(22, 104, 243, 0.48);
}

.sidebar-ai-trigger.is-collapsed {
  justify-content: center;
  padding: 0;
  height: 42px;
}

.sai-icon-wrap {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.sai-label {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.sai-badge {
  margin-left: auto;
  font-size: 10.5px;
  font-weight: 700;
  line-height: 1.4;
  padding: 1px 6px;
  border-radius: 9999px;
  background: rgba(22, 119, 255, 0.14);
  color: #1677ff;
  transition: background 0.18s ease, color 0.18s ease;
}

.sidebar-ai-trigger:hover .sai-badge,
.sidebar-ai-trigger.is-active .sai-badge {
  background: rgba(255, 255, 255, 0.22);
  color: #ffffff;
}

.sidebar-trust-section {
  position: relative;
  z-index: 2;
  padding: 8px 14px 4px;
  flex-shrink: 0;
}

.sidebar-atmosphere-footer {
  position: relative;
  z-index: 1;
  height: 210px;
  padding: 0 14px 10px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
  overflow: hidden;
}

.sidebar-bottom-artwork {
  position: absolute;
  inset: 0;
  pointer-events: none;
  z-index: 1;
  overflow: hidden;
  contain: strict;
}

.sidebar-campus-photo {
  position: absolute;
  left: -12px;
  right: -12px;
  bottom: 20px;
  height: 175px;
  background-image: url('/images/login-campus-bg.jpg');
  background-size: 255% auto;
  background-position: 10% 100%;
  background-repeat: no-repeat;
  opacity: 0.24;
  filter: grayscale(100%) brightness(1.15);
  mask-image: linear-gradient(180deg, transparent 0%, rgba(0, 0, 0, 0.48) 26%, rgba(0, 0, 0, 0.9) 68%, transparent 100%);
  -webkit-mask-image: linear-gradient(180deg, transparent 0%, rgba(0, 0, 0, 0.48) 26%, rgba(0, 0, 0, 0.9) 68%, transparent 100%);
}

.sidebar-crosses-svg {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  display: block;
}

.sidebar-trust-card {
  position: relative;
  display: flex;
  align-items: center;
  gap: 11px;
  padding: 12px 13px;
  border-radius: 14px;
  background: rgba(255, 255, 255, 0.94);
  border: 1px solid rgba(191, 219, 254, 0.72);
  box-shadow:
    0 8px 22px -10px rgba(22, 85, 178, 0.16),
    0 1px 4px rgba(15, 37, 68, 0.05),
    inset 0 1px 0 rgba(255, 255, 255, 0.96);
}

.stc-shield-badge {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  background: #eaf3ff;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.stc-copy {
  min-width: 0;
}

.stc-title {
  font-size: 13px;
  font-weight: 700;
  color: #0f2544;
  letter-spacing: 0.2px;
}

.stc-sub {
  font-size: 10.5px;
  color: #6b7f99;
  margin-top: 2px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.sidebar-version-bar {
  position: relative;
  z-index: 2;
  margin-top: 0;
  padding-left: 4px;
  font-size: 11.5px;
  font-weight: 500;
  color: #7c93b0;
  letter-spacing: 0.2px;
}

@media (max-height: 760px) {
  .sidebar-atmosphere-footer {
    height: 168px;
  }

  .sidebar-campus-photo {
    height: 142px;
  }
}

.medtrust-sidebar.is-mobile-drawer {
  position: fixed;
  top: 0;
  left: 0;
  bottom: 0;
  width: 248px !important;
  z-index: 2100;
  transform: translateX(-100%);
  transition: transform 0.24s cubic-bezier(0.2, 0.8, 0.2, 1);
}

.medtrust-sidebar.is-mobile-drawer.is-mobile-open {
  transform: translateX(0);
}
</style>
