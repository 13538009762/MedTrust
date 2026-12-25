<template>
  <el-container class="medtrust-layout-wrapper">
    <!-- 全画幅清透冰蓝光影与丝绸流光背景层（顶部丝带 + 中下部柔和极光云雾，为毛玻璃卡片提供真实透色景深） -->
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
        <!-- 柔和天蓝高光云幕 -->
        <path d="M236,0 L1440,0 L1440,245 C1240,210 1050,275 830,195 C620,120 420,185 236,130 Z" fill="url(#mtTopWash)" />
        <!-- 主斜向丝绸流光带 1 -->
        <path d="M320,250 C520,175 680,15 960,0 L1185,0 C930,68 780,225 510,278 C420,295 360,280 320,250 Z" fill="url(#mtSilkRibbonA)" />
        <!-- 辅斜向丝绸流光带 2 -->
        <path d="M560,295 C775,200 945,48 1280,0 L1440,0 L1440,125 C1210,132 1030,245 780,315 C680,342 610,325 560,295 Z" fill="url(#mtSilkRibbonB)" />
        <!-- 精致白色高光丝线描边 -->
        <path d="M415,245 C625,168 775,38 1045,0" fill="none" stroke="url(#mtSilkCrest)" stroke-width="2.2" />
        <path d="M645,286 C860,182 1020,58 1345,0" fill="none" stroke="url(#mtSilkCrest)" stroke-width="1.8" />
      </svg>
    </div>

    <!-- 左侧清透医疗导航栏（桌面可折叠 / 移动端抽屉） -->
    <el-aside
      :width="isMobile ? '248px' : (effectiveCollapse ? '68px' : '236px')"
      :class="['medtrust-sidebar', { 'is-mobile-drawer': isMobile, 'is-mobile-open': isMobile && mobileDrawerVisible }]"
    >
      <div class="sidebar-brand" :class="{ 'is-collapsed': effectiveCollapse }" @click="goHome" role="button" tabindex="0" @keydown.enter.prevent="goHome">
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
        <template v-if="auth.user?.role === 'doctor' || auth.user?.role === 'technician'">
          <template v-if="isLabTechnician">
            <div class="menu-category" v-if="!effectiveCollapse">医技检查工作台</div>
            <el-menu-item index="/doctor/lab-center">
              <el-icon><Tickets /></el-icon>
              <span>医技检查中心</span>
            </el-menu-item>
          </template>
          <template v-else>
            <div class="menu-category" v-if="!effectiveCollapse">医疗文档工作台</div>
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
          <div class="menu-category" v-if="!effectiveCollapse">患者健康中心</div>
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
        <template v-if="auth.user?.role === 'supervisor'">
          <div class="menu-category" v-if="!effectiveCollapse">医疗监管审计中心</div>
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
          <div class="menu-category" v-if="!effectiveCollapse">系统运维控制台</div>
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
        <div class="menu-category" v-if="!effectiveCollapse">账户与个人中心</div>
        <el-menu-item index="/personal">
          <el-icon><UserFilled /></el-icon>
          <span>我的信息与设置</span>
        </el-menu-item>
      </el-menu>

      <!-- 侧边栏受控 AI 检索入口（切换至全屏对话工作台） -->
      <div v-if="canUseAiAssistant" class="sidebar-ai-section" :class="{ 'is-collapsed': effectiveCollapse }">
        <el-tooltip :disabled="!effectiveCollapse" content="受控检索（AI 智能工作台）" placement="right">
          <button
            type="button"
            class="sidebar-ai-trigger"
            :class="{ 'is-collapsed': effectiveCollapse, 'is-active': route.path === '/ai-assistant' }"
            aria-label="打开 MedTrust 受控检索 AI 工作台"
            @click="openAiWorkspace"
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

      <!-- 侧边栏可信安全徽章（位于底部建筑插画上方，不遮挡插画主体） -->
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

      <!-- 侧边栏底部建筑柔光插画 + 漂浮医疗十字装饰层与版本号 -->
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
            <!-- 右上大号半透明医疗十字 -->
            <path d="M168 20 H182 V38 H200 V52 H182 V70 H168 V52 H150 V38 H168 Z" fill="url(#mtCrossSoft)" />
            <!-- 右中中号半透明医疗十字 -->
            <path d="M126 62 H134 V72 H144 V80 H134 V90 H126 V80 H116 V72 H126 Z" fill="url(#mtCrossLight)" />
            <!-- 左上轻盈小十字点缀 -->
            <path d="M196 86 H202 V93 H209 V99 H202 V106 H196 V99 H189 V93 H196 Z" fill="url(#mtCrossLight)" opacity="0.85" />
            <!-- 建筑柔雾高光弧线 -->
            <path d="M0 120 Q118 84 236 112 L236 220 L0 220 Z" fill="url(#mtCrossLight)" opacity="0.22" />
          </svg>
        </div>
        <div class="sidebar-version-bar">MedTrust v2.0.0</div>
      </div>
    </el-aside>

    <div
      v-if="isMobile && mobileDrawerVisible"
      class="mobile-sidebar-backdrop"
      aria-hidden="true"
      @click="mobileDrawerVisible = false"
    ></div>

    <el-container class="main-container">
      <!-- 顶部空气感玻璃导航栏 -->
      <el-header class="medtrust-header">
        <div class="header-left">
          <button
            type="button"
            class="header-icon-btn collapse-btn"
            :aria-label="isMobile ? (mobileDrawerVisible ? '关闭导航菜单' : '打开导航菜单') : (isCollapse ? '展开侧边导航栏' : '收起侧边导航栏')"
            :aria-expanded="isMobile ? mobileDrawerVisible : !isCollapse"
            :title="isMobile ? (mobileDrawerVisible ? '关闭导航菜单' : '打开导航菜单') : (isCollapse ? '展开侧边导航栏' : '收起侧边导航栏')"
            @click="handleSidebarToggle"
          >
            <el-icon><component :is="isMobile ? (mobileDrawerVisible ? Fold : Expand) : (isCollapse ? Expand : Fold)" /></el-icon>
          </button>

          <button
            type="button"
            class="header-icon-btn home-btn"
            aria-label="返回工作台首页"
            title="返回工作台首页"
            @click="goHome"
          >
            <el-icon><HomeFilled /></el-icon>
          </button>

          <!-- 顶部克制面屑与临床子视图标签条（普通菜单不叠加；仅录入/确诊/查看病历等界面叠加，超出自动折叠至 +N 溢出菜单） -->
          <div class="workspace-tabs-strip" role="tablist" aria-label="当前工作台位置与病例标签">
            <span class="workspace-section-pill" @click="goHome" :title="`返回 ${currentSectionLabel}`">
              {{ shortSectionName }}
            </span>
            <span class="tab-chevron-sep" aria-hidden="true">/</span>

            <!-- 当前主页面胶囊（处于子视图时点击可一键返回列表） -->
            <button
              type="button"
              class="workspace-tab-item workspace-root-tab"
              :class="{ 'is-active': !hasActiveSubTab }"
              role="tab"
              :aria-selected="!hasActiveSubTab"
              :title="hasActiveSubTab ? `返回 ${currentPageLabel}` : currentPageLabel"
              @click="handleBasePageTabClick"
            >
              <span class="wti-label">{{ currentPageLabel }}</span>
            </button>

            <!-- 仅在打开录入/确诊/查看病历等子视图时叠加显示 -->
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
                @click="workspaceTabs.activateSubTab(sub.id)"
                @keydown.enter.prevent="workspaceTabs.activateSubTab(sub.id)"
              >
                <span class="wti-kind-dot" :class="`kind-${sub.kind.toLowerCase()}`"></span>
                <span class="wti-label">{{ sub.title }}</span>
                <button
                  type="button"
                  class="wti-close"
                  :aria-label="`关闭 ${sub.title}`"
                  @click.stop="workspaceTabs.closeSubTab(sub.id)"
                >
                  <el-icon :size="11"><Close /></el-icon>
                </button>
              </div>
            </template>

            <!-- 叠加过多时自动收纳至 +N 溢出管理弹出层，严防挤压右侧系统状态栏 -->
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
                  <el-button link type="danger" size="small" @click="workspaceTabs.closeAllSubTabs(activeMenu)">
                    全部关闭
                  </el-button>
                </div>
                <div class="otp-list">
                  <div
                    v-for="tab in currentRouteSubTabs"
                    :key="tab.id"
                    class="otp-row"
                    :class="{ 'is-active': tab.id === currentActiveSubTabId }"
                    @click="workspaceTabs.activateSubTab(tab.id)"
                  >
                    <span class="wti-kind-dot" :class="`kind-${tab.kind.toLowerCase()}`"></span>
                    <span class="otp-row-title" :title="tab.tooltip || tab.title">{{ tab.title }}</span>
                    <button
                      type="button"
                      class="wti-close"
                      :aria-label="`关闭 ${tab.title}`"
                      @click.stop="workspaceTabs.closeSubTab(tab.id)"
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
          <!-- 统一可信基础设施状态舱（悬停展开 Fabric / IPFS / SSE 详细遥测） -->
          <el-popover placement="bottom-end" :width="330" trigger="hover" popper-class="trust-telemetry-popover">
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

          <!-- 实时临床时钟 -->
          <span class="header-clock mono" :title="currentDateFull">{{ currentClockText }}</span>

          <span class="header-v-sep" aria-hidden="true"></span>

          <!-- 消息通知中心（接入真实通知接口 + SSE 实时事件流） -->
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
                  <el-button v-if="headerNotifications.length > 0" link type="primary" size="small" @click="markAllNotificationsRead">
                    全部已读
                  </el-button>
                  <el-button link size="small" @click="fetchHeaderNotifications">刷新</el-button>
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
                  @click="handleNotificationClick(item)"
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

          <!-- 账号执业/监管受限状态标签（仅受限或停用时高亮提示） -->
          <el-tag
            v-if="auth.user?.status === 'RESTRICTED' || auth.user?.status === 'DISABLED'"
            :type="auth.user?.status === 'RESTRICTED' ? 'danger' : 'info'"
            :effect="auth.user?.status === 'RESTRICTED' ? 'dark' : 'light'"
            class="header-user-status-tag"
          >
            <span class="status-mini-dot" :class="auth.user?.status === 'RESTRICTED' ? 'dot-red-mini' : 'dot-gray-mini'"></span>
            {{ auth.user?.status === 'RESTRICTED' ? '监管受限' : '已停用' }}
          </el-tag>
          <el-tag
            v-if="auth.user?.hospital_status === 0"
            type="danger"
            effect="dark"
            class="header-user-status-tag"
          >
            机构已停用
          </el-tag>

          <!-- 用户身份下拉胶囊（整合个人档案、机构科室、角色徽章与安全退出） -->
          <el-dropdown trigger="click" placement="bottom-end" @command="handleUserMenuCommand">
            <button
              type="button"
              class="user-profile-pill"
              aria-label="账户信息与快捷操作"
              title="点击展开账户菜单"
            >
              <el-avatar :size="30" :src="auth.user?.avatar" class="user-avatar-circle">
                {{ (auth.user?.real_name || '用').charAt(0) }}
              </el-avatar>
              <span class="user-name">{{ auth.user?.real_name || auth.user?.username }}</span>
              <span v-if="headerUserTitle" class="user-title-meta">· {{ headerUserTitle }}</span>
              <el-icon class="user-chevron" :size="13"><ArrowDown /></el-icon>
            </button>

            <template #dropdown>
              <el-dropdown-menu class="mt-user-dropdown">
                <div class="user-dropdown-summary">
                  <div class="uds-top">
                    <span class="uds-name">{{ auth.user?.real_name || auth.user?.username }}</span>
                    <el-tag :type="getRoleTagType(auth.user?.role)" effect="light" size="small">
                      {{ getRoleName(auth.user?.role) }}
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
import { Expand, Fold, SwitchButton, HomeFilled, Bell, ArrowDown, Close, CircleCheck, Service } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useAuthStore, onAuthCleared } from '../stores/auth'
import { useWorkspaceTabsStore, normalizeWorkspaceRouteKey, type ClinicalSubTab } from '../stores/workspaceTabs'
import { formatNotificationTime } from '../utils/userProfileUtils'
import { getBlockchainStatusApi, getMeApi, listPendingAccessRequestsApi, listNotificationsApi } from '../api'
import { useSSE, type SSENotifyEvent } from '../composables/useSSE'
import { useHospitalDirectoryStore } from '@/stores/hospitalDirectory'
import type { BlockchainStatus, NotificationItem } from '../types'

interface HeaderNotificationItem {
  uid: string
  bizKey: string
  type: string
  title: string
  message: string
  timeText: string
  read: boolean
  targetPath?: string
}

const isCollapse = ref(false)
const viewportWidth = ref(window.innerWidth)
const isMobile = computed(() => viewportWidth.value <= 768)
const mobileDrawerVisible = ref(false)
const effectiveCollapse = computed(() => (isMobile.value ? false : isCollapse.value))
const mainScrollRef = ref<{ $el?: HTMLElement } | null>(null)
const route = useRoute()
const router = useRouter()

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
const auth = useAuthStore()
const hospitalStore = useHospitalDirectoryStore()
const workspaceTabs = useWorkspaceTabsStore()
const pendingCount = ref(0)
const canUseAiAssistant = computed(
  () => auth.user?.role !== 'technician' && !auth.user?.must_change_pwd,
)
const isFullBleedWorkspace = computed(() => route.path === '/ai-assistant')

function openAiWorkspace() {
  mobileDrawerVisible.value = false
  if (route.path !== '/ai-assistant') {
    router.push('/ai-assistant')
  }
}

const { isConnected: isSSEConnected, connect: connectSSE, disconnect: disconnectSSE, addEventListener: addSSEListener } = useSSE()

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

// ── 实时时钟 ──
const nowTick = ref<Date>(new Date())
let clockTimer: ReturnType<typeof setInterval> | null = null

const currentClockText = computed(() => {
  const d = nowTick.value
  const h = d.getHours()
  const period = h < 12 ? '上午' : '下午'
  const hh = String(h).padStart(2, '0')
  const mm = String(d.getMinutes()).padStart(2, '0')
  return `${period} ${hh}:${mm}`
})

const currentDateFull = computed(() => {
  const d = nowTick.value
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${currentClockText.value}`
})

// ── 顶部临床子视图标签条（按左侧侧边栏独立保留记录 + 自适应防溢出折叠） ──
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

const currentRouteSubTabs = computed<ClinicalSubTab[]>(() =>
  workspaceTabs.getSubTabsForRoute(activeMenu.value)
)

const currentActiveSubTabId = computed<string | null>(() =>
  workspaceTabs.getActiveSubTabId(activeMenu.value)
)

const hasActiveSubTab = computed(() =>
  Boolean(
    currentActiveSubTabId.value &&
      currentRouteSubTabs.value.some((t) => t.id === currentActiveSubTabId.value)
  )
)

const maxVisibleSubTabs = computed(() => {
  if (viewportWidth.value >= 1520) return 2
  return 1
})

const visibleSubTabs = computed<ClinicalSubTab[]>(() => {
  const all = currentRouteSubTabs.value
  const limit = maxVisibleSubTabs.value
  if (all.length <= limit) return all

  const active = all.find((t) => t.id === currentActiveSubTabId.value)
  if (!active) {
    return all.slice(-limit)
  }
  if (limit === 1) {
    return [active]
  }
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

// ── 消息通知中心状态 ──
const headerNotifications = ref<HeaderNotificationItem[]>([])

const unreadNotificationCount = computed(() => {
  return headerNotifications.value.filter(n => !n.read).length
})

function readStorageKey(): string {
  return `medtrust_read_notifications_${auth.user?.id ?? 'anon'}`
}

function loadReadNotificationKeys(): Set<string> {
  try {
    const raw = localStorage.getItem(readStorageKey())
    if (!raw) return new Set()
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return new Set()
    return new Set(parsed.filter((k): k is string => typeof k === 'string'))
  } catch {
    return new Set()
  }
}

function saveReadNotificationKeys(keys: Set<string>) {
  try {
    const trimmed = Array.from(keys).slice(-200)
    localStorage.setItem(readStorageKey(), JSON.stringify(trimmed))
  } catch {
    // 忽略隐私模式或配额异常
  }
}

function normalizeNotifyType(type: string): string {
  return type === 'break_glass_alert' ? 'break_glass' : type
}

function deriveBizKey(type: string, id?: number | string, payload?: any, explicitKey?: string): string {
  if (explicitKey) return explicitKey
  const norm = normalizeNotifyType(type)
  if (norm === 'break_glass' && payload?.event_no) {
    return `break_glass:${payload.event_no}`
  }
  if (norm === 'exam_order_pending' && payload?.order_no) {
    return `exam_order:${payload.order_no}`
  }
  if (norm === 'emergency_reopened' && payload?.event_no) {
    return `emergency_event:${payload.event_no}`
  }
  if (id !== undefined && id !== null && id !== '') {
    return `${norm}:${id}`
  }
  return `${norm}:sse:${Date.now()}_${Math.random().toString(36).slice(2, 6)}`
}

function formatShortTime(raw?: string): string {
  return formatNotificationTime(raw)
}

function targetPathForNotifyType(type: string): string | undefined {
  switch (normalizeNotifyType(type)) {
    case 'access_request':
    case 'key_unlock':
    case 'key_unlock_alert':
      return '/patient/auth'
    case 'break_glass':
      return '/patient/emergency'
    case 'emergency_audit_pending':
    case 'emergency_reopened':
      return '/supervisor/emergency'
    case 'request_approved':
      return '/doctor/query/authorized'
    case 'request_rejected':
      return '/doctor/query/pending'
    case 'exam_order_pending':
      return '/doctor/lab-center'
    default:
      return undefined
  }
}

async function fetchHeaderNotifications() {
  try {
    const res = await listNotificationsApi()
    const items = Array.isArray(res?.data) ? (res.data as NotificationItem[]) : []
    const readKeys = loadReadNotificationKeys()
    const apiMapped: HeaderNotificationItem[] = items.map(item => {
      const normType = normalizeNotifyType(item.type)
      const bizKey = deriveBizKey(normType, item.id, item.payload, item.biz_key)
      return {
        uid: `api_${bizKey}`,
        bizKey,
        type: normType,
        title: item.title || '系统通知',
        message: item.message || '',
        timeText: formatShortTime(item.created_at),
        read: readKeys.has(bizKey),
        targetPath: targetPathForNotifyType(normType),
      }
    })
    const apiKeys = new Set(apiMapped.map(n => n.bizKey))
    // 合并并保留未出现在 API 结果中的实时 SSE 推送通知，按 bizKey 去重
    const sseOnly = headerNotifications.value.filter(
      n => n.uid.startsWith('sse_') && !apiKeys.has(n.bizKey)
    )
    const seen = new Set<string>()
    const merged: HeaderNotificationItem[] = []
    for (const item of [...sseOnly, ...apiMapped]) {
      if (seen.has(item.bizKey)) continue
      seen.add(item.bizKey)
      merged.push(item)
    }
    headerNotifications.value = merged.slice(0, 20)
  } catch {
    // 静默兜底，不干扰主工作台
  }
}

function appendSSENotification(event: SSENotifyEvent) {
  const normType = normalizeNotifyType(event.type)
  const payloadId = event.payload?.id ?? event.payload?.request_id ?? event.payload?.record_id
  const bizKey = deriveBizKey(normType, payloadId, event.payload)
  const readKeys = loadReadNotificationKeys()
  const entry: HeaderNotificationItem = {
    uid: `sse_${bizKey}`,
    bizKey,
    type: normType,
    title: event.title || '系统实时通知',
    message: event.message || '',
    timeText: formatShortTime(),
    read: readKeys.has(bizKey),
    targetPath: targetPathForNotifyType(normType),
  }
  const rest = headerNotifications.value.filter(n => n.bizKey !== bizKey)
  headerNotifications.value = [entry, ...rest].slice(0, 20)
}

function markAllNotificationsRead() {
  const readKeys = loadReadNotificationKeys()
  for (const item of headerNotifications.value) {
    readKeys.add(item.bizKey)
  }
  saveReadNotificationKeys(readKeys)
  headerNotifications.value = headerNotifications.value.map(item => ({ ...item, read: true }))
}

function handleNotificationClick(item: HeaderNotificationItem) {
  const readKeys = loadReadNotificationKeys()
  readKeys.add(item.bizKey)
  saveReadNotificationKeys(readKeys)
  item.read = true
  if (item.targetPath && route.path !== item.targetPath) {
    router.push(item.targetPath)
  }
}

const displayChannelName = computed(() => {
  const net = chainStatus.value.network
  if (!net || net === 'medchannel') return 'medicalchannel'
  return net
})

const isChannelOnline = computed(() => isSSEConnected.value)

const ipfsDotClass = computed(() => {
  if (!chainStatusLoaded.value || chainStatus.value.ipfs_connected === undefined) return 'dot-amber'
  if (chainStatus.value.ipfs_connected === false) return 'dot-red'
  return chainStatus.value.ipfs_mode === 'live' ? 'dot-green' : 'dot-amber'
})

const ipfsStatusTitle = computed(() => {
  if (!chainStatusLoaded.value || chainStatus.value.ipfs_connected === undefined) {
    return 'IPFS 存储状态检测中'
  }
  if (chainStatus.value.ipfs_connected === false) {
    return 'IPFS 密文节点 (离线)'
  }
  if (chainStatus.value.ipfs_mode === 'live') {
    return 'IPFS Kubo 密文节点 (在线)'
  }
  return 'IPFS 本地模拟存储 (容灾模式)'
})

const ipfsTooltip = computed(() => {
  if (!chainStatusLoaded.value) return '正在检测密文存储网关状态...'
  if (chainStatus.value.ipfs_message) return chainStatus.value.ipfs_message
  if (chainStatus.value.ipfs_connected === false) {
    return 'IPFS 密文存储节点当前不可达，链下附件上传与读取可能受影响'
  }
  if (chainStatus.value.ipfs_mode === 'mock') {
    return '当前运行于本地模拟 IPFS 密文目录，非实网 Kubo 节点'
  }
  if (chainStatus.value.ipfs_connected === true && chainStatus.value.ipfs_mode === 'live') {
    return '密文存储网关可用，病历附件经 AES-256-GCM 加密后写入真实 IPFS Kubo 节点'
  }
  return '后端尚未返回 IPFS 节点健康探测结果'
})

const canOpenChainOverview = computed(() => {
  return auth.user?.role === 'supervisor' || auth.user?.role === 'admin'
})

async function fetchChainStatus() {
  try {
    const res = await getBlockchainStatusApi({ silent: true })
    const st = (res && res.data !== undefined) ? res.data : (res as unknown as BlockchainStatus)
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
  return 'Fabric 节点未连接'
})

const systemStatusLabel = computed(() => {
  if (chainStatus.value.mode === 'fabric' && chainStatus.value.connected) return '系统运行正常'
  if (chainStatus.value.mode === 'mock') return '沙箱运行正常'
  if (!chainStatusLoaded.value) return '状态检测中'
  return '链节点离线'
})

const isLabTechnician = computed(() => {
  return auth.user?.role === 'technician'
})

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

const currentSectionLabel = computed(() => {
  return routeMetaMap.value[route.path]?.section || 'MedTrust 2.0'
})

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

const currentPageLabel = computed(() => {
  return routeMetaMap.value[route.path]?.title || '跨机构医疗数据可信共享平台'
})

const activeMenu = computed(() => normalizeWorkspaceRouteKey(route.path))

watch(
  activeMenu,
  (nextKey) => {
    workspaceTabs.setCurrentRouteKey(nextKey)
  },
  { immediate: true }
)

const routeViewKey = computed(() =>
  route.name === 'doctor-query-scope' ? 'doctor-query-scope' : route.path
)

const cachedComponentKey = computed(() => `${routeViewKey.value}_${keepAliveEpoch.value}`)

function getRoleHomePath(): string {
  const role = auth.user?.role
  if (role === 'technician') {
    return '/doctor/lab-center'
  }
  if (role === 'doctor') {
    return '/doctor/records'
  }
  if (role === 'patient') return '/patient/records'
  if (role === 'supervisor') return '/supervisor/overview'
  if (role === 'admin') return '/admin/users'
  return '/personal'
}

function goHome() {
  const target = getRoleHomePath()
  if (route.path !== target) {
    router.push(target)
  }
}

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

async function checkPendingConsent() {
  if (auth.user?.role === 'patient') {
    try {
      const res = await listPendingAccessRequestsApi()
      if (res.code === 200) {
        pendingCount.value = Array.isArray(res.data) ? res.data.length : 0
      }
    } catch {}
  }
}

function handleWindowResize() {
  viewportWidth.value = window.innerWidth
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

function scheduleRouteChunksPrefetch() {
  const role = auth.user?.role
  if (!role) return
  const prefetch = () => {
    if (role === 'technician') {
      void import('../views/doctor/LabCenterView.vue')
        .then(() => import('../views/PersonalView.vue'))
        .catch(() => {})
      return
    }
    if (role === 'doctor') {
      // 优先预加载跨院病历查询单页，避免并发抢占 HTTP 连接池拖慢首次点击
      void import('../views/doctor/CrossQueryView.vue')
        .then(() => Promise.allSettled([
          import('../views/doctor/PatientEmergencySearchView.vue'),
          import('../views/doctor/LabCenterView.vue'),
          import('../views/AiAssistantView.vue'),
          import('../views/PersonalView.vue'),
        ]))
        .catch(() => {})
      return
    }
    void Promise.allSettled([
      import('../views/PersonalView.vue'),
      import('../views/AiAssistantView.vue'),
    ])
    if (role === 'patient') {
      void import('../views/patient/AuthManagerView.vue').catch(() => {})
      void import('../views/patient/EmergencyNoticeView.vue').catch(() => {})
    } else if (role === 'supervisor') {
      void import('../views/supervisor/EmergencyAuditView.vue').catch(() => {})
      void import('../views/supervisor/AuditLogView.vue').catch(() => {})
      void import('../views/supervisor/VerifyView.vue').catch(() => {})
    } else if (role === 'admin') {
      void import('../views/admin/AccountApprovalView.vue').catch(() => {})
      void import('../views/admin/HospitalManagementView.vue').catch(() => {})
      void import('../views/supervisor/OverviewView.vue').catch(() => {})
    }
  }
  const win = window as IdleCallbackWindow
  if (typeof win.requestIdleCallback === 'function') {
    prefetchIdleHandle = win.requestIdleCallback(prefetch, { timeout: 350 })
  } else {
    prefetchFallbackTimer = setTimeout(prefetch, 180)
  }
}

function cancelRouteChunksPrefetch() {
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

async function refreshCurrentUserProfile() {
  if (!auth.token) return
  try {
    const res = await getMeApi({ silent: true })
    if (res?.code === 200 && res.data) {
      auth.setUser(res.data)
    }
  } catch {
    // 401 与 403 ACCOUNT_DISABLED 由 client.ts 全局处理，此处静默吸收瞬时异常
  }
}

function handleNotificationsSync() {
  void checkPendingConsent()
  void fetchHeaderNotifications()
}

onMounted(() => {
  handleWindowResize()
  window.addEventListener('resize', handleWindowResize)
  window.addEventListener('medtrust:notifications-sync', handleNotificationsSync)
  scheduleRouteChunksPrefetch()

  clockTimer = setInterval(() => {
    nowTick.value = new Date()
  }, 30_000)

  if (auth.token) {
    void refreshCurrentUserProfile()
    void hospitalStore.ensureLoaded()
  }

  if (!auth.user?.must_change_pwd) {
    checkPendingConsent()
    fetchChainStatus()
    fetchHeaderNotifications()
    const token = auth.token
    if (token) {
      connectSSE(token)
    }
  }

  removeSSEListener = addSSEListener((event) => {
    appendSSENotification(event)
    if (event.type === 'access_request' && auth.user?.role === 'patient') {
      checkPendingConsent()
    }
    if (event.type === 'user_status_changed') {
      void refreshCurrentUserProfile()
    }
  })
})

onUnmounted(() => {
  if (clockTimer !== null) {
    clearInterval(clockTimer)
    clockTimer = null
  }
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
  if (scrollEl && scrollEl.scrollTop !== 0) {
    scrollEl.scrollTop = 0
  }
  if (auth.user?.must_change_pwd) {
    return
  }
  // 跨院病历查询 4 个目录子项间原地切换，无需重复轮询链状态与顶部通知，避免与病历列表接口争抢连接
  const isInPlaceCrossQuerySwitch =
    Boolean(prevPath && prevPath.startsWith('/doctor/query/')) &&
    nextPath.startsWith('/doctor/query/')
  if (!isInPlaceCrossQuerySwitch) {
    const now = Date.now()
    if (now - lastRouteRefreshAt >= 1500) {
      lastRouteRefreshAt = now
      checkPendingConsent()
      fetchChainStatus()
      fetchHeaderNotifications()
    }
  }
  const token = auth.token
  if (token && !isSSEConnected.value) {
    connectSSE(token)
  }
})

watch(() => auth.user?.must_change_pwd, (mustChange, prevMustChange) => {
  if (prevMustChange && !mustChange && auth.token) {
    checkPendingConsent()
    fetchChainStatus()
    fetchHeaderNotifications()
    connectSSE(auth.token)
  }
})

function getRoleTagType(role?: string) {
  if (role === 'doctor') return 'primary'
  if (role === 'technician') return 'info'
  if (role === 'patient') return 'success'
  if (role === 'supervisor') return 'warning'
  if (role === 'admin') return 'danger'
  return 'info'
}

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
    const dept = u.department_name || fallbackDept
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

function handleUserMenuCommand(cmd: string) {
  if (cmd === 'personal') {
    router.push('/personal')
  } else if (cmd === 'overview') {
    router.push('/supervisor/overview')
  } else if (cmd === 'logout') {
    void onLogout()
  }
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

/* 全画幅清透极光柔雾 + 顶部丝绸流光画布层（使用零 blur 的平滑径向渐变，避免大尺寸 filter: blur(68px) 反复重绘 GPU 离屏纹理） */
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

/* ==========================================================================
   左侧清透毛玻璃导航栏
   ========================================================================== */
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
  /* 激活态为 linear-gradient 且与右侧内容区同步直出，移除渐变过渡防止切页时双激活残影与整栏数十次重绘 */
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

/* 侧边栏受控 AI 检索入口 */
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

/* 可信安全卡片独立区块（置于底部医院插画上方） */
.sidebar-trust-section {
  position: relative;
  z-index: 2;
  padding: 8px 14px 4px;
  flex-shrink: 0;
}

/* 底部建筑柔光插画 + 漂浮医疗十字装饰容器 */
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

/* ==========================================================================
   右侧主区域与顶部清透玻璃顶栏
   ========================================================================== */
.main-container {
  position: relative;
  z-index: 10;
  flex: 1;
  display: flex;
  flex-direction: column;
  min-width: 0;
  background: transparent;
}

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

/* 工作台标签条（严格防溢出，绝不与右侧状态区冲突） */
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

.wti-kind-dot.kind-create {
  background: #10b981;
}

.wti-kind-dot.kind-final {
  background: #f59e0b;
}

.wti-kind-dot.kind-detail {
  background: #1677ff;
}

.wti-kind-dot.kind-cross_detail {
  background: #6366f1;
}

.wti-kind-dot.kind-emergency_detail {
  background: #ef4444;
}

.wti-kind-dot.kind-lab_process {
  background: #f59e0b;
}

.wti-kind-dot.kind-lab_view {
  background: #0ea5e9;
}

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

/* 超出折叠 +N 溢出管理胶囊 */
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

.overflow-tabs-panel {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.otp-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding-bottom: 6px;
  border-bottom: 1px solid #edf3fa;
}

.otp-title {
  font-size: 12.5px;
  font-weight: 700;
  color: #0f2544;
}

.otp-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-height: 260px;
  overflow-y: auto;
}

.otp-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 10px;
  border-radius: 8px;
  cursor: pointer;
  color: #3b516e;
  font-size: 12.5px;
  font-weight: 550;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.otp-row:hover {
  background: #f0f7ff;
  color: #1677ff;
}

.otp-row.is-active {
  background: #e6f2ff;
  color: #1677ff;
  font-weight: 650;
}

.otp-row-title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* 顶部右侧状态、时钟、通知与用户胶囊 */
.header-right {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-shrink: 0;
  white-space: nowrap !important;
}

.header-v-sep {
  width: 1px;
  height: 14px;
  background: #d2e0f2;
  flex-shrink: 0;
}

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

.trust-telemetry-capsule.is-clickable {
  cursor: pointer;
}

.trust-telemetry-capsule.badge-fabric-ok {
  background: rgba(232, 250, 242, 0.85);
  color: #047857;
  border: 1px solid rgba(167, 243, 208, 0.85);
}

.trust-telemetry-capsule.badge-fabric-ok:hover {
  background: #dcfce7;
}

.trust-telemetry-capsule.badge-mock-dev {
  background: rgba(255, 246, 230, 0.9);
  color: #b45309;
  border: 1px solid rgba(253, 226, 178, 0.9);
}

.trust-telemetry-capsule.badge-fabric-err {
  background: rgba(255, 241, 242, 0.9);
  color: #be123c;
  border: 1px solid rgba(254, 205, 211, 0.9);
}

.mini-pulse-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  display: inline-block;
  flex-shrink: 0;
}

.dot-green {
  background-color: #10b981;
  box-shadow: 0 0 0 3px rgba(16, 185, 129, 0.2);
}

.dot-amber {
  background-color: #f59e0b;
  box-shadow: 0 0 0 3px rgba(245, 158, 11, 0.2);
}

.dot-red {
  background-color: #e11d48;
  box-shadow: 0 0 0 3px rgba(225, 29, 72, 0.2);
}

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

.header-clock {
  font-size: 12.5px;
  font-weight: 600;
  color: #445976;
  letter-spacing: 0.1px;
}

/* 消息通知按钮 */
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

.header-notify-btn:hover {
  background: rgba(255, 255, 255, 0.9);
  border-color: rgba(203, 221, 245, 0.85);
  color: #1677ff;
}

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

/* 通知弹窗内容 */
.notify-popover-panel {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.npp-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding-bottom: 8px;
  border-bottom: 1px solid #edf3fa;
}

.npp-title {
  font-size: 13.5px;
  font-weight: 700;
  color: #0f2544;
}

.npp-head-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.npp-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 24px 12px;
  color: #6b7f99;
  font-size: 12.5px;
}

.npp-empty-icon {
  color: #10b981;
}

.npp-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 300px;
  overflow-y: auto;
}

.npp-item {
  width: 100%;
  text-align: left;
  appearance: none;
  border: 1px solid #eaf1fa;
  background: #f8fbff;
  border-radius: 10px;
  padding: 10px 12px;
  font-family: inherit;
  cursor: pointer;
  transition: border-color 0.16s ease, background-color 0.16s ease;
}

.npp-item.is-unread {
  background: #eef6ff;
  border-color: #bfd9fd;
}

.npp-item:hover {
  border-color: #91caff;
  background: #e6f2ff;
}

.npp-item-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 4px;
}

.npp-item-title {
  font-size: 12.5px;
  font-weight: 700;
  color: #0f2544;
}

.npp-item-time {
  font-size: 11px;
  color: #6b7f99;
  flex-shrink: 0;
}

.npp-item-msg {
  font-size: 12px;
  color: #445976;
  line-height: 1.48;
}

/* 遥测弹窗 */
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
  border-bottom: 1px solid #edf3fa;
}

.tpc-title {
  font-size: 13px;
  font-weight: 700;
  color: #0f2544;
}

.tpc-tag {
  font-size: 11.5px;
  font-weight: 700;
  padding: 2px 8px;
  border-radius: 6px;
  background: #eaf3ff;
  color: #1677ff;
  border: 1px solid #bdd8fe;
}

.tpc-row {
  background: #f7faff;
  border: 1px solid #eaf1fa;
  border-radius: 10px;
  padding: 9px 11px;
}

.tpc-row-head {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  color: #0f2544;
  margin-bottom: 3px;
}

.tpc-block {
  margin-left: auto;
  font-size: 11.5px;
  font-weight: 700;
  color: #1677ff;
  background: #eaf3ff;
  padding: 1px 6px;
  border-radius: 5px;
}

.tpc-row-desc {
  font-size: 12px;
  color: #526782;
  line-height: 1.45;
  word-break: break-word;
}

.tpc-footer {
  font-size: 12px;
  font-weight: 600;
  color: #1677ff;
  text-align: right;
  padding-top: 2px;
}

/* 账号受限标签 */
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

.dot-red-mini {
  background: #ffffff;
}

.dot-gray-mini {
  background: #94a3b8;
}

/* 用户头像下拉按钮 */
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

.user-profile-pill:hover {
  background: #ffffff;
  border-color: #91caff;
  box-shadow: 0 4px 12px -4px rgba(22, 119, 255, 0.22);
}

.user-avatar-circle {
  background: linear-gradient(135deg, #3b93ff 0%, #1677ff 100%);
  color: #ffffff;
  font-weight: 700;
  font-size: 13px;
  border: 1.5px solid #ffffff;
  box-shadow: 0 2px 6px rgba(22, 119, 255, 0.24);
}

.user-name {
  font-size: 13px;
  font-weight: 650;
  color: #0f2544;
  white-space: nowrap;
  max-width: 112px;
  overflow: hidden;
  text-overflow: ellipsis;
}

.user-title-meta {
  font-size: 12px;
  font-weight: 500;
  color: #526780;
  white-space: nowrap;
  max-width: 112px;
  overflow: hidden;
  text-overflow: ellipsis;
}

.user-chevron {
  color: #6b7f99;
}

.user-dropdown-summary {
  padding: 10px 14px 8px;
  min-width: 210px;
}

.uds-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.uds-name {
  font-size: 14px;
  font-weight: 700;
  color: #0f2544;
}

.uds-affil {
  font-size: 11.5px;
  color: #6b7f99;
  margin-top: 4px;
}

.dropdown-logout-item {
  color: #e11d48 !important;
}

/* 主滚动内容区 */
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

/* 路由切换采用全局 mt-view-rise（enter-only translate3d + opacity，结束释放合成层） */

@media (max-width: 1440px) {
  .chain-block-num {
    display: none !important;
  }
}

@media (max-width: 1280px) {
  .header-clock,
  .clock-sep {
    display: none !important;
  }
  .header-right {
    gap: 8px !important;
  }
}

@media (max-width: 1080px) {
  .workspace-section-pill,
  .tab-chevron-sep {
    display: none !important;
  }
  .notify-label {
    display: none !important;
  }
  .medtrust-header {
    padding: 0 16px !important;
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

.mobile-sidebar-backdrop {
  position: fixed;
  inset: 0;
  z-index: 2050;
  background: rgba(15, 23, 42, 0.42);
  backdrop-filter: blur(2px);
}

@media (max-width: 768px) {
  .medtrust-header {
    padding: 0 10px !important;
    gap: 6px;
  }
  .header-left {
    min-width: 0;
    flex: 1;
    gap: 6px;
  }
  .header-right {
    gap: 6px !important;
    flex-shrink: 0;
  }
  .home-btn,
  .trust-telemetry-capsule,
  .header-v-sep,
  .user-title-meta,
  .user-name,
  .workspace-sub-tab {
    display: none !important;
  }
  .workspace-tabs-strip {
    min-width: 0;
    overflow: hidden;
  }
  .workspace-root-tab {
    max-width: 100%;
    overflow: hidden;
  }
  .workspace-root-tab .wti-label {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .user-profile-pill {
    padding: 3px 6px 3px 3px;
    gap: 4px;
  }
  .medtrust-main-inner {
    padding: 12px 12px 48px 12px;
  }
  .medtrust-main-inner.is-fullbleed-workspace {
    padding: 8px 8px 10px 8px;
  }
}
</style>
