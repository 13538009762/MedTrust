<template>
  <el-header class="medtrust-header">
    <div class="header-left">
      <button
        type="button"
        class="header-icon-btn collapse-btn"
        :aria-label="isMobile ? (mobileDrawerVisible ? '关闭导航菜单' : '打开导航菜单') : (isCollapse ? '展开侧边导航栏' : '收起侧边导航栏')"
        :aria-expanded="isMobile ? mobileDrawerVisible : !isCollapse"
        :title="isMobile ? (mobileDrawerVisible ? '关闭导航菜单' : '打开导航菜单') : (isCollapse ? '展开侧边导航栏' : '收起侧边导航栏')"
        @click="emit('toggle-sidebar')"
      >
        <el-icon><component :is="isMobile ? (mobileDrawerVisible ? Fold : Expand) : (isCollapse ? Expand : Fold)" /></el-icon>
      </button>

      <button
        type="button"
        class="header-icon-btn home-btn"
        aria-label="返回工作台首页"
        title="返回工作台首页"
        @click="emit('go-home')"
      >
        <el-icon><HomeFilled /></el-icon>
      </button>

      <div class="workspace-tabs-strip" role="tablist" aria-label="当前工作台位置与病例标签">
        <span class="workspace-section-pill" :title="`返回 ${currentSectionLabel}`" @click="emit('go-home')">
          {{ shortSectionName }}
        </span>
        <span class="tab-chevron-sep" aria-hidden="true">/</span>

        <button
          type="button"
          class="workspace-tab-item workspace-root-tab"
          :class="{ 'is-active': !hasActiveSubTab }"
          role="tab"
          :aria-selected="!hasActiveSubTab"
          :title="hasActiveSubTab ? `返回 ${currentPageLabel}` : currentPageLabel"
          @click="emit('base-tab-click')"
        >
          <span class="wti-label">{{ currentPageLabel }}</span>
        </button>

        <template v-if="visibleSubTabs.length > 0">
          <span class="tab-chevron-sep" aria-hidden="true">/</span>
          <div
            v-for="sub in visibleSubTabs"
            :key="sub.id"
            class="workspace-tab-item workspace-sub-tab"
            :class="{ 'is-active': sub.id === currentActiveSubTabId }"
            role="tab"
            :aria-selected="sub.id === currentActiveSubTabId"
            :title="sub.tooltip || sub.title"
            tabindex="0"
            @click="emit('activate-sub-tab', sub.id)"
            @keydown.enter.prevent="emit('activate-sub-tab', sub.id)"
          >
            <span class="wti-kind-dot" :class="`kind-${sub.kind.toLowerCase()}`"></span>
            <span class="wti-label">{{ sub.title }}</span>
            <button
              type="button"
              class="wti-close"
              :aria-label="`关闭 ${sub.title}`"
              @click.stop="emit('close-sub-tab', sub.id)"
            >
              <el-icon :size="11"><Close /></el-icon>
            </button>
          </div>
        </template>

        <el-popover
          v-if="overflowSubTabs.length > 0"
          placement="bottom-start"
          :width="276"
          trigger="click"
          popper-class="mt-overflow-tabs-popover"
        >
          <template #reference>
            <button
              type="button"
              class="workspace-overflow-pill"
              :title="`还有 ${overflowSubTabs.length} 个已打开病例标签，点击切换或批量管理`"
            >
              <span>+{{ overflowSubTabs.length }}</span>
              <el-icon :size="11"><ArrowDown /></el-icon>
            </button>
          </template>

          <div class="overflow-tabs-panel">
            <div class="otp-head">
              <span class="otp-title">已打开病例视图 ({{ currentRouteSubTabs.length }})</span>
              <el-button link type="danger" size="small" @click="emit('close-all-sub-tabs')">
                全部关闭
              </el-button>
            </div>
            <div class="otp-list">
              <div
                v-for="tab in currentRouteSubTabs"
                :key="tab.id"
                class="otp-row"
                :class="{ 'is-active': tab.id === currentActiveSubTabId }"
                @click="emit('activate-sub-tab', tab.id)"
              >
                <span class="wti-kind-dot" :class="`kind-${tab.kind.toLowerCase()}`"></span>
                <span class="otp-row-title" :title="tab.tooltip || tab.title">{{ tab.title }}</span>
                <button
                  type="button"
                  class="wti-close"
                  :aria-label="`关闭 ${tab.title}`"
                  @click.stop="emit('close-sub-tab', tab.id)"
                >
                  <el-icon :size="11"><Close /></el-icon>
                </button>
              </div>
            </div>
          </div>
        </el-popover>
      </div>
    </div>

    <div class="header-right">
      <el-popover placement="bottom-end" :width="330" trigger="hover" popper-class="trust-telemetry-popover">
        <template #reference>
          <div
            class="trust-telemetry-capsule"
            :class="[chainBadgeClass, { 'is-clickable': canOpenChainOverview }]"
            :role="canOpenChainOverview ? 'button' : undefined"
            :tabindex="canOpenChainOverview ? 0 : undefined"
            :aria-label="canOpenChainOverview ? '查看全网存证监控大屏' : '可信基础设施遥测状态'"
            @click="emit('chain-badge-click')"
            @keydown.enter.prevent="emit('chain-badge-click')"
            @keydown.space.prevent="emit('chain-badge-click')"
          >
            <span class="mini-pulse-dot" :class="chainDotClass"></span>
            <span class="chain-badge-text">{{ systemStatusLabel }}</span>
            <span v-if="chainStatus.latest_block" class="chain-block-num">#{{ chainStatus.latest_block }}</span>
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
              <span class="mini-pulse-dot" :class="ipfsDotClass"></span>
              <strong>{{ ipfsStatusTitle }}</strong>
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

      <span class="header-v-sep clock-sep" aria-hidden="true"></span>
      <span class="header-clock mono" :title="currentDateFull">{{ currentClockText }}</span>
      <span class="header-v-sep" aria-hidden="true"></span>

      <el-popover placement="bottom-end" :width="340" trigger="click" popper-class="mt-notify-popover">
        <template #reference>
          <button type="button" class="header-notify-btn" aria-label="查看系统消息通知" title="消息通知中心">
            <el-icon :size="16"><Bell /></el-icon>
            <span class="notify-label">消息</span>
            <span v-if="unreadNotificationCount > 0" class="notify-count-badge">
              {{ unreadNotificationCount > 99 ? '99+' : unreadNotificationCount }}
            </span>
          </button>
        </template>

        <div class="notify-popover-panel">
          <div class="npp-head">
            <span class="npp-title">消息通知中心</span>
            <div class="npp-head-actions">
              <el-button v-if="headerNotifications.length > 0" link type="primary" size="small" @click="emit('mark-all-read')">
                全部已读
              </el-button>
              <el-button link size="small" @click="emit('refresh-notifications')">刷新</el-button>
            </div>
          </div>

          <div v-if="headerNotifications.length === 0" class="npp-empty">
            <el-icon :size="26" class="npp-empty-icon"><CircleCheck /></el-icon>
            <span>当前暂无未处理系统消息</span>
          </div>

          <div v-else class="npp-list">
            <button
              v-for="item in headerNotifications"
              :key="item.uid"
              type="button"
              class="npp-item"
              :class="{ 'is-unread': !item.read }"
              @click="emit('notification-click', item)"
            >
              <div class="npp-item-top">
                <span class="npp-item-title">{{ item.title }}</span>
                <span class="npp-item-time mono">{{ item.timeText }}</span>
              </div>
              <div class="npp-item-msg">{{ item.message }}</div>
            </button>
          </div>
        </div>
      </el-popover>

      <el-tag
        v-if="user?.status === 'RESTRICTED' || user?.status === 'DISABLED'"
        :type="user?.status === 'RESTRICTED' ? 'danger' : 'info'"
        :effect="user?.status === 'RESTRICTED' ? 'dark' : 'light'"
        class="header-user-status-tag"
      >
        <span class="status-mini-dot" :class="user?.status === 'RESTRICTED' ? 'dot-red-mini' : 'dot-gray-mini'"></span>
        {{ user?.status === 'RESTRICTED' ? '监管受限' : '已停用' }}
      </el-tag>
      <el-tag
        v-if="user?.hospital_status === 0"
        type="danger"
        effect="dark"
        class="header-user-status-tag"
      >
        机构已停用
      </el-tag>

      <el-dropdown trigger="click" placement="bottom-end" @command="(cmd: string) => emit('user-command', cmd)">
        <button
          type="button"
          class="user-profile-pill"
          aria-label="账户信息与快捷操作"
          title="点击展开账户菜单"
        >
          <el-avatar :size="30" :src="user?.avatar" class="user-avatar-circle">
            {{ (user?.real_name || '用').charAt(0) }}
          </el-avatar>
          <span class="user-name">{{ user?.real_name || user?.username }}</span>
          <span v-if="headerUserTitle" class="user-title-meta">· {{ headerUserTitle }}</span>
          <el-icon class="user-chevron" :size="13"><ArrowDown /></el-icon>
        </button>

        <template #dropdown>
          <el-dropdown-menu class="mt-user-dropdown">
            <div class="user-dropdown-summary">
              <div class="uds-top">
                <span class="uds-name">{{ user?.real_name || user?.username }}</span>
                <el-tag :type="getRoleTagType(user?.role)" effect="light" size="small">
                  {{ roleLabel }}
                </el-tag>
              </div>
              <div class="uds-affil">{{ userAffiliationDisplay }}</div>
            </div>
            <el-dropdown-item command="personal" divided>
              <el-icon><UserFilled /></el-icon>
              <span>我的信息与设置</span>
            </el-dropdown-item>
            <el-dropdown-item v-if="canOpenChainOverview" command="overview">
              <el-icon><DataLine /></el-icon>
              <span>全网存证监控大屏</span>
            </el-dropdown-item>
            <el-dropdown-item command="logout" divided class="dropdown-logout-item">
              <el-icon><SwitchButton /></el-icon>
              <span>安全退出登录</span>
            </el-dropdown-item>
          </el-dropdown-menu>
        </template>
      </el-dropdown>
    </div>
  </el-header>
</template>

<script setup lang="ts">
import { Expand, Fold, SwitchButton, HomeFilled, Bell, ArrowDown, Close, CircleCheck } from '@element-plus/icons-vue'
import { getRoleTagType } from '@/utils/userProfileUtils'
import type { ClinicalSubTab } from '@/stores/workspaceTabs'
import type { BlockchainStatus, User } from '@/types'
import type { HeaderNotificationItem } from '../composables/useHeaderNotifications'

defineProps<{
  isMobile: boolean
  mobileDrawerVisible: boolean
  isCollapse: boolean
  currentSectionLabel: string
  shortSectionName: string
  currentPageLabel: string
  hasActiveSubTab: boolean
  visibleSubTabs: ClinicalSubTab[]
  overflowSubTabs: ClinicalSubTab[]
  currentRouteSubTabs: ClinicalSubTab[]
  currentActiveSubTabId: string | null
  chainStatus: BlockchainStatus
  chainBadgeClass: string
  chainDotClass: string
  chainBadgeText: string
  systemStatusLabel: string
  chainTooltip: string
  ipfsDotClass: string
  ipfsStatusTitle: string
  ipfsTooltip: string
  isChannelOnline: boolean
  canOpenChainOverview: boolean
  currentClockText: string
  currentDateFull: string
  headerNotifications: HeaderNotificationItem[]
  unreadNotificationCount: number
  user: User | null
  headerUserTitle: string
  roleLabel: string
  userAffiliationDisplay: string
}>()

const emit = defineEmits<{
  (e: 'toggle-sidebar'): void
  (e: 'go-home'): void
  (e: 'base-tab-click'): void
  (e: 'activate-sub-tab', id: string): void
  (e: 'close-sub-tab', id: string): void
  (e: 'close-all-sub-tabs'): void
  (e: 'chain-badge-click'): void
  (e: 'mark-all-read'): void
  (e: 'refresh-notifications'): void
  (e: 'notification-click', item: HeaderNotificationItem): void
  (e: 'user-command', cmd: string): void
}>()
</script>

<style scoped>
.medtrust-header {
  height: 62px;
  background: linear-gradient(90deg, rgba(255, 255, 255, 0.32) 0%, rgba(255, 255, 255, 0.08) 55%, rgba(255, 255, 255, 0.24) 100%);
  border-bottom: 1px solid rgba(203, 221, 245, 0.45);
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 24px;
  overflow: hidden !important;
  white-space: nowrap !important;
  z-index: 10;
}

.header-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  flex: 1;
  overflow: hidden;
  padding-right: 12px;
}

.header-icon-btn {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  border: 1px solid rgba(255, 255, 255, 0.9);
  background: rgba(255, 255, 255, 0.84);
  color: #526782;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 16px;
  cursor: pointer;
  flex-shrink: 0;
  transition: color 0.18s ease, background-color 0.18s ease, border-color 0.18s ease, box-shadow 0.18s ease;
}

.header-icon-btn:hover {
  color: #1677ff;
  border-color: #91caff;
  background: rgba(255, 255, 255, 0.92);
  box-shadow: 0 3px 10px -4px rgba(22, 119, 255, 0.25);
}

.workspace-tabs-strip {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  flex: 1;
  overflow: hidden;
  padding-left: 2px;
}

.workspace-section-pill {
  font-size: 13px;
  font-weight: 500;
  color: #5a708c;
  cursor: pointer;
  padding: 5px 7px;
  border-radius: 8px;
  white-space: nowrap;
  flex-shrink: 0;
  transition: color 0.16s ease, background-color 0.16s ease;
}

.workspace-section-pill:hover {
  color: #1677ff;
  background: rgba(255, 255, 255, 0.55);
}

.tab-chevron-sep {
  font-size: 12px;
  color: #a9c0dc;
  user-select: none;
  flex-shrink: 0;
}

.workspace-tab-item {
  position: relative;
  appearance: none;
  font-family: inherit;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 34px;
  padding: 0 12px;
  border-radius: 10px;
  font-size: 13px;
  font-weight: 550;
  color: #4a607d;
  background: rgba(255, 255, 255, 0.8);
  border: 1px solid rgba(255, 255, 255, 0.88);
  cursor: pointer;
  user-select: none;
  white-space: nowrap;
  min-width: 0;
  flex-shrink: 1;
  transition: color 0.18s ease, background-color 0.18s ease, border-color 0.18s ease, box-shadow 0.18s ease;
}

.workspace-root-tab {
  flex-shrink: 0;
}

@keyframes mt-tab-pill-in {
  from {
    opacity: 0.15;
    transform: translate3d(0, 6px, 0);
  }
  to {
    opacity: 1;
    transform: translate3d(0, 0, 0);
  }
}

.workspace-sub-tab {
  animation: mt-tab-pill-in 0.18s cubic-bezier(0.22, 1, 0.36, 1) backwards;
}

.workspace-tab-item:hover {
  color: #1677ff;
  background: rgba(255, 255, 255, 0.88);
  border-color: #bfd9fd;
}

.workspace-tab-item.is-active {
  color: #1677ff;
  font-weight: 650;
  background: linear-gradient(180deg, rgba(224, 239, 255, 0.88) 0%, rgba(238, 246, 255, 0.82) 100%);
  border-color: rgba(160, 204, 254, 0.92);
  box-shadow: 0 4px 12px -4px rgba(22, 119, 255, 0.22);
}

.workspace-tab-item.is-active::after {
  content: '';
  position: absolute;
  left: 12px;
  right: 12px;
  bottom: -1px;
  height: 2.5px;
  border-radius: 999px;
  background: #1677ff;
}

.wti-kind-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
  background: #1677ff;
}

.wti-kind-dot.kind-create { background: #10b981; }
.wti-kind-dot.kind-final { background: #f59e0b; }
.wti-kind-dot.kind-detail { background: #1677ff; }
.wti-kind-dot.kind-cross_detail { background: #6366f1; }
.wti-kind-dot.kind-emergency_detail { background: #ef4444; }
.wti-kind-dot.kind-lab_process { background: #f59e0b; }
.wti-kind-dot.kind-lab_view { background: #0ea5e9; }

.wti-label {
  max-width: 148px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.wti-close {
  appearance: none;
  border: none;
  background: transparent;
  width: 16px;
  height: 16px;
  border-radius: 50%;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: #7c93b0;
  padding: 0;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.wti-close:hover {
  background: rgba(22, 119, 255, 0.14);
  color: #1677ff;
}

.workspace-overflow-pill {
  appearance: none;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  height: 32px;
  padding: 0 10px;
  border-radius: 999px;
  border: 1px solid rgba(180, 213, 254, 0.9);
  background: rgba(255, 255, 255, 0.88);
  color: #1677ff;
  font-family: inherit;
  font-size: 12px;
  font-weight: 700;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 0.16s ease, box-shadow 0.16s ease;
}

.workspace-overflow-pill:hover {
  background: #eef6ff;
  box-shadow: 0 3px 10px -4px rgba(22, 119, 255, 0.28);
}

.overflow-tabs-panel { display: flex; flex-direction: column; gap: 8px; }
.otp-head { display: flex; align-items: center; justify-content: space-between; padding-bottom: 6px; border-bottom: 1px solid #edf3fa; }
.otp-title { font-size: 12.5px; font-weight: 700; color: #0f2544; }
.otp-list { display: flex; flex-direction: column; gap: 4px; max-height: 260px; overflow-y: auto; }
.otp-row { display: flex; align-items: center; gap: 8px; padding: 7px 10px; border-radius: 8px; cursor: pointer; color: #3b516e; font-size: 12.5px; font-weight: 550; transition: background-color 0.15s ease, color 0.15s ease; }
.otp-row:hover { background: #f0f7ff; color: #1677ff; }
.otp-row.is-active { background: #e6f2ff; color: #1677ff; font-weight: 650; }
.otp-row-title { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

.header-right {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-shrink: 0;
  white-space: nowrap !important;
}

.header-v-sep { width: 1px; height: 14px; background: #d2e0f2; flex-shrink: 0; }

.trust-telemetry-capsule {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 5px 11px;
  border-radius: 9999px;
  font-size: 12.5px;
  font-weight: 600;
  cursor: default;
  transition: background-color 0.18s ease, border-color 0.18s ease, color 0.18s ease;
  user-select: none;
  white-space: nowrap;
}

.trust-telemetry-capsule.is-clickable { cursor: pointer; }
.trust-telemetry-capsule.badge-fabric-ok { background: rgba(232, 250, 242, 0.85); color: #047857; border: 1px solid rgba(167, 243, 208, 0.85); }
.trust-telemetry-capsule.badge-fabric-ok:hover { background: #dcfce7; }
.trust-telemetry-capsule.badge-mock-dev { background: rgba(255, 246, 230, 0.9); color: #b45309; border: 1px solid rgba(253, 226, 178, 0.9); }
.trust-telemetry-capsule.badge-fabric-err { background: rgba(255, 241, 242, 0.9); color: #be123c; border: 1px solid rgba(254, 205, 211, 0.9); }

.mini-pulse-dot { width: 7px; height: 7px; border-radius: 50%; display: inline-block; flex-shrink: 0; }
.dot-green { background-color: #10b981; box-shadow: 0 0 0 3px rgba(16, 185, 129, 0.2); }
.dot-amber { background-color: #f59e0b; box-shadow: 0 0 0 3px rgba(245, 158, 11, 0.2); }
.dot-red { background-color: #e11d48; box-shadow: 0 0 0 3px rgba(225, 29, 72, 0.2); }

.chain-block-num {
  font-family: var(--mt-font-mono, monospace) !important;
  font-variant-numeric: tabular-nums;
  font-weight: 700;
  font-size: 11px;
  padding: 1px 6px;
  border-radius: 9999px;
  background: rgba(255, 255, 255, 0.82);
  color: #0f2544;
}

.header-clock { font-size: 12.5px; font-weight: 600; color: #445976; letter-spacing: 0.1px; }

.header-notify-btn {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 34px;
  padding: 0 11px;
  border-radius: 10px;
  border: 1px solid transparent;
  background: transparent;
  color: #3b516e;
  font-family: inherit;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 0.16s ease, color 0.16s ease, border-color 0.16s ease;
}

.header-notify-btn:hover { background: rgba(255, 255, 255, 0.9); border-color: rgba(203, 221, 245, 0.85); color: #1677ff; }

.notify-count-badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 18px;
  height: 18px;
  padding: 0 5px;
  border-radius: 999px;
  background: linear-gradient(135deg, #fb7185 0%, #e11d48 100%);
  color: #ffffff;
  font-size: 11px;
  font-weight: 700;
  line-height: 1;
  box-shadow: 0 2px 6px rgba(225, 29, 72, 0.35);
}

.notify-popover-panel { display: flex; flex-direction: column; gap: 10px; }
.npp-head { display: flex; align-items: center; justify-content: space-between; padding-bottom: 8px; border-bottom: 1px solid #edf3fa; }
.npp-title { font-size: 13.5px; font-weight: 700; color: #0f2544; }
.npp-head-actions { display: flex; align-items: center; gap: 6px; }
.npp-empty { display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 8px; padding: 24px 12px; color: #6b7f99; font-size: 12.5px; }
.npp-empty-icon { color: #10b981; }
.npp-list { display: flex; flex-direction: column; gap: 8px; max-height: 300px; overflow-y: auto; }
.npp-item { width: 100%; text-align: left; appearance: none; border: 1px solid #eaf1fa; background: #f8fbff; border-radius: 10px; padding: 10px 12px; font-family: inherit; cursor: pointer; transition: border-color 0.16s ease, background-color 0.16s ease; }
.npp-item.is-unread { background: #eef6ff; border-color: #bfd9fd; }
.npp-item:hover { border-color: #91caff; background: #e6f2ff; }
.npp-item-top { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-bottom: 4px; }
.npp-item-title { font-size: 12.5px; font-weight: 700; color: #0f2544; }
.npp-item-time { font-size: 11px; color: #6b7f99; flex-shrink: 0; }
.npp-item-msg { font-size: 12px; color: #445976; line-height: 1.48; }

.telemetry-popover-card { display: flex; flex-direction: column; gap: 10px; }
.tpc-header { display: flex; align-items: center; justify-content: space-between; padding-bottom: 8px; border-bottom: 1px solid #edf3fa; }
.tpc-title { font-size: 13px; font-weight: 700; color: #0f2544; }
.tpc-tag { font-size: 11.5px; font-weight: 700; padding: 2px 8px; border-radius: 6px; background: #eaf3ff; color: #1677ff; border: 1px solid #bdd8fe; }
.tpc-row { background: #f7faff; border: 1px solid #eaf1fa; border-radius: 10px; padding: 9px 11px; }
.tpc-row-head { display: flex; align-items: center; gap: 6px; font-size: 12.5px; color: #0f2544; margin-bottom: 3px; }
.tpc-block { margin-left: auto; font-size: 11.5px; font-weight: 700; color: #1677ff; background: #eaf3ff; padding: 1px 6px; border-radius: 5px; }
.tpc-row-desc { font-size: 12px; color: #526782; line-height: 1.45; word-break: break-word; }
.tpc-footer { font-size: 12px; font-weight: 600; color: #1677ff; text-align: right; padding-top: 2px; }

.header-user-status-tag { font-weight: 700; display: inline-flex; align-items: center; gap: 4px; }
.status-mini-dot { width: 6px; height: 6px; border-radius: 50%; display: inline-block; }
.dot-red-mini { background: #ffffff; }
.dot-gray-mini { background: #94a3b8; }

.user-profile-pill {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 4px 10px 4px 5px;
  border-radius: 999px;
  border: 1px solid rgba(203, 221, 245, 0.85);
  background: rgba(255, 255, 255, 0.88);
  font-family: inherit;
  cursor: pointer;
  transition: border-color 0.18s ease, background-color 0.18s ease, box-shadow 0.18s ease;
}
.user-profile-pill:hover { background: #ffffff; border-color: #91caff; box-shadow: 0 4px 12px -4px rgba(22, 119, 255, 0.22); }
.user-avatar-circle { background: linear-gradient(135deg, #3b93ff 0%, #1677ff 100%); color: #ffffff; font-weight: 700; font-size: 13px; border: 1.5px solid #ffffff; box-shadow: 0 2px 6px rgba(22, 119, 255, 0.24); }
.user-name { font-size: 13px; font-weight: 650; color: #0f2544; white-space: nowrap; max-width: 112px; overflow: hidden; text-overflow: ellipsis; }
.user-title-meta { font-size: 12px; font-weight: 500; color: #526780; white-space: nowrap; max-width: 112px; overflow: hidden; text-overflow: ellipsis; }
.user-chevron { color: #6b7f99; }

.user-dropdown-summary { padding: 10px 14px 8px; min-width: 210px; }
.uds-top { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.uds-name { font-size: 14px; font-weight: 700; color: #0f2544; }
.uds-affil { font-size: 11.5px; color: #6b7f99; margin-top: 4px; }
.dropdown-logout-item { color: #e11d48 !important; }

@media (max-width: 1440px) {
  .chain-block-num { display: none !important; }
}

@media (max-width: 1280px) {
  .header-clock,
  .clock-sep { display: none !important; }
  .header-right { gap: 8px !important; }
}

@media (max-width: 1080px) {
  .workspace-section-pill,
  .tab-chevron-sep,
  .notify-label { display: none !important; }
  .medtrust-header { padding: 0 16px !important; }
}

@media (max-width: 768px) {
  .medtrust-header { padding: 0 10px !important; gap: 6px; }
  .header-left { min-width: 0; flex: 1; gap: 6px; }
  .header-right { gap: 6px !important; flex-shrink: 0; }
  .home-btn,
  .trust-telemetry-capsule,
  .header-v-sep,
  .user-title-meta,
  .user-name,
  .workspace-sub-tab { display: none !important; }
  .workspace-tabs-strip { min-width: 0; overflow: hidden; }
  .workspace-root-tab { max-width: 100%; overflow: hidden; }
  .workspace-root-tab .wti-label { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .user-profile-pill { padding: 3px 6px 3px 3px; gap: 4px; }
}
</style>
