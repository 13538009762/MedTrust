<template>
  <div class="patient-emergency-container">
    <transition name="mt-view-rise" mode="out-in">
    <div v-if="currentView === 'SEARCH'" key="search" class="emergency-search-view">
    <!-- 顶部检索区与快速定位 -->
    <div class="search-header-card">
      <div class="header-content">
        <div class="title-row">
          <div class="title-badge">
            <el-icon class="title-icon"><FirstAidKit /></el-icon>
            <h2>患者全景检索与急救调阅中心</h2>
          </div>
          <el-tag type="danger" effect="dark" class="emergency-mode-tag">
            <span class="live-pulse"></span> 临床急救响应就绪
          </el-tag>
        </div>
        <p class="subtitle">
          面向跨机构临床协同与急诊抢救：快速定位患者档案，调阅既往药物过敏史与生命体征，全览已授权就诊记录，支持全量/分批申请授权与急救破窗绿色通道。
        </p>

        <!-- 检索栏与候选患者芯片 -->
        <div class="search-controls-row">
          <div class="search-input-group">
            <el-input
              v-model="searchKeyword"
              placeholder="输入患者姓名、身份证号、手机号或患者编号检索..."
              size="large"
              clearable
              :prefix-icon="Search"
              class="patient-search-input"
              @keyup.enter="handleSearch"
            >
              <template #append>
                <el-button type="primary" :loading="searching" @click="handleSearch">
                  定位患者
                </el-button>
              </template>
            </el-input>
          </div>
        </div>

        <!-- 多结果匹配消歧选择栏：检索到多位同名/相似患者时强制由医生核对选定，杜绝调错档案 -->
        <div v-if="matchedCandidates.length > 1" class="candidate-disambiguation-bar mt-3">
          <div class="disambig-head">
            <el-icon color="#d97706"><WarningFilled /></el-icon>
            <span>共检索到 <strong>{{ matchedCandidates.length }}</strong> 位匹配患者，请核对身份证号与手机号后点击确认：</span>
          </div>
          <div class="disambig-list">
            <div
              v-for="cand in matchedCandidates"
              :key="cand.id"
              class="disambig-item"
              :class="{ active: selectedPatient?.id === cand.id }"
              @click="confirmCandidatePatient(cand)"
            >
              <span class="cand-name">{{ cand.real_name }}</span>
              <el-tag size="small" plain>{{ cand.gender || '未登记' }} / {{ cand.age ? `${cand.age}岁` : '年龄未登记' }}</el-tag>
              <span class="cand-meta mono">身份证：{{ maskIdCard(cand.id_card) }}</span>
              <span class="cand-meta">手机：{{ cand.phone || '未登记' }}</span>
              <el-button type="primary" size="small" plain class="ml-auto">选定此患者</el-button>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- 若未选定患者时的空态指引 -->
    <div v-if="!selectedPatient && !searching" class="empty-patient-guide">
      <el-empty description="输入患者姓名、身份证号、手机号或患者编号定位患者">
        <template #image>
          <div class="empty-icon-wrap">
            <el-icon :size="64" color="#059669"><Search /></el-icon>
          </div>
        </template>
        <div class="guide-features">
          <div class="guide-item">
            <el-icon class="g-icon green"><CircleCheck /></el-icon>
            <span>快速检索医联体跨院已授权病历</span>
          </div>
          <div class="guide-item">
            <el-icon class="g-icon red"><WarningFilled /></el-icon>
            <span>抢救核心：ABO血型、药物过敏与生命体征速查</span>
          </div>
          <div class="guide-item">
            <el-icon class="g-icon blue"><Key /></el-icon>
            <span>批量申请全量知情同意或分批勾选申请</span>
          </div>
          <div class="guide-item">
            <el-icon class="g-icon red"><FirstAidKit /></el-icon>
            <span>极危重症急救绿色通道（Break-Glass 存证上链）</span>
          </div>
        </div>
      </el-empty>
    </div>

    <!-- 当已选中目标患者时：展示 3 层完整界面 -->
    <div v-else-if="selectedPatient" class="patient-main-content">
      <!-- ================= 界面上层：病人基础信息与急救生命画像 ================= -->
      <div class="tier-upper-patient-profile">
        <!-- 患者身份总览条 -->
        <div class="profile-hero-strip">
          <div class="profile-avatar-box">
            <div class="avatar-circle" :class="selectedPatient.gender === '女' ? 'female' : 'male'">
              <span class="avatar-char">{{ selectedPatient.real_name ? selectedPatient.real_name.charAt(0) : '患' }}</span>
            </div>
          </div>

          <div class="profile-main-meta">
            <div class="name-row">
              <span class="patient-name">{{ selectedPatient.real_name }}</span>
              <el-tag :type="selectedPatient.gender === '女' ? 'danger' : (selectedPatient.gender === '男' ? 'primary' : 'info')" effect="plain" class="meta-tag">
                {{ selectedPatient.gender || '性别未登记' }}
              </el-tag>
              <el-tag type="info" effect="plain" class="meta-tag">
                {{ selectedPatient.age ? `${selectedPatient.age} 岁` : '年龄未登记' }}
              </el-tag>
              <el-tag
                size="small"
                :type="selectedPatient.id_card ? 'success' : 'warning'"
                effect="plain"
                class="meta-tag"
              >
                {{ selectedPatient.id_card ? '实名档案已登记' : '实名信息待补录' }}
              </el-tag>
              <span class="patient-no-badge">ID: {{ selectedPatient.user_no || `PAT_${selectedPatient.id}` }}</span>
            </div>

            <div class="identity-info-row">
              <span class="info-item">
                <el-icon><Postcard /></el-icon>
                <span>身份证号：</span>
                <code class="code-val">{{ selectedPatient.id_card }}</code>
                <el-button link type="primary" size="small" @click="copyText(selectedPatient.id_card, '身份证号')">复制</el-button>
              </span>
              <span class="info-sep">|</span>
              <span class="info-item">
                <el-icon><Phone /></el-icon>
                <span>本人电话：</span>
                <span class="val">{{ selectedPatient.phone }}</span>
                <el-button link type="primary" size="small" @click="copyText(selectedPatient.phone, '联系电话')">复制</el-button>
              </span>
              <span class="info-sep">|</span>
              <span class="info-item">
                <el-icon><Lock /></el-icon>
                <span>授权密钥状态：</span>
                <el-tag v-if="selectedPatient.has_medical_key" size="small" type="success">已由患者预设生效 (支持现场核验)</el-tag>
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
              :disabled="auth.user?.status === 'RESTRICTED' || auth.user?.hospital_status === 0"
              :title="auth.user?.status === 'RESTRICTED' ? '当前账号处于监管受限状态，无法修改急救档案' : (auth.user?.hospital_status === 0 ? '所属机构已停用' : '核验并编辑该患者急救健康档案')"
              @click="emergencyProfileDialogVisible = true"
            >
              编辑急救档案
            </el-button>
            <el-button size="small" :icon="Refresh" @click="refreshPatientRecords" :loading="loadingRecords">
              刷新病历
            </el-button>
          </div>
        </div>

        <!-- 急救档案最新编辑人溯源条 -->
        <div class="emergency-editor-bar">
          <div class="eeb-left">
            <span class="eeb-title">急救档案来源溯源：</span>
            <template v-if="selectedPatient.emergency_profile_editor">
              <el-tag
                size="small"
                :type="selectedPatient.emergency_profile_editor.role === 'doctor' ? 'primary' : 'success'"
                effect="light"
                disable-transitions
              >
                {{ selectedPatient.emergency_profile_editor.role === 'doctor' ? '医生核验' : '患者自填' }}
              </el-tag>
              <span class="eeb-editor">
                最新编辑人：<strong>{{ formatEmergencyEditorLabel(selectedPatient.emergency_profile_editor) }}</strong>
              </span>
              <span v-if="selectedPatient.emergency_profile_editor.updated_at" class="eeb-time">
                · 更新于 {{ selectedPatient.emergency_profile_editor.updated_at }}
              </span>
            </template>
            <span v-else class="eeb-empty">
              尚未登记持久化急救档案（点击右上角“编辑急救档案”补充，保存后自动记录最新编辑人身份）
            </span>
          </div>
        </div>

        <!-- 急救黄金决策 Bento 矩阵 (6大维度生命保障) -->
        <div class="emergency-bento-grid">
          <!-- 1. ABO / Rh 血型 (特大醒目红标) -->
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

          <!-- 2. 致命药物过敏史 (三态预警：高危过敏 / 未登记须核实 / 明确否认过敏) -->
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
                  <el-icon class="mr-1"><WarningFilled /></el-icon>{{ selectedPatient.allergies }}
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
                  <el-icon class="mr-1"><CircleCheck /></el-icon>{{ selectedPatient.allergies }}
                </div>
                <div class="allergy-safe-sub text-muted">
                  档案已明确否认过敏史 · 常规用药仍需密切观察不良反应
                </div>
              </div>
              <div v-if="selectedPatient.derived_allergy_clues?.length" class="derived-clue-box">
                <div class="derived-clue-title">已授权病历线索（须核实）：</div>
                <div v-for="(clue, idx) in selectedPatient.derived_allergy_clues" :key="idx" class="derived-clue-item">
                  {{ clue }}
                </div>
              </div>
            </div>
          </div>

          <!-- 3. 紧急联系人与电话 -->
          <div class="bento-card contact-card">
            <div class="bento-header">
              <span class="bento-icon contact"><el-icon><PhoneFilled /></el-icon></span>
              <span class="bento-title">紧急家属联系人</span>
            </div>
            <div class="bento-body">
              <div class="contact-person-name">
                {{ normalizeClinicalValue(selectedPatient.emergency_contact) || '家属 (未登记)' }}
              </div>
              <div class="contact-phone-row">
                <span class="contact-phone-num">{{ normalizeClinicalValue(selectedPatient.emergency_phone) || '未登记' }}</span>
                <el-button
                  v-if="normalizeClinicalValue(selectedPatient.emergency_phone)"
                  size="small"
                  type="primary"
                  plain
                  @click="copyText(normalizeClinicalValue(selectedPatient.emergency_phone), '紧急电话')"
                >
                  复制直拨
                </el-button>
              </div>
            </div>
          </div>

          <!-- 4. 最新床旁生命体征 -->
          <div class="bento-card vitals-card">
            <div class="bento-header">
              <span class="bento-icon vitals"><el-icon><Histogram /></el-icon></span>
              <span class="bento-title">最近床旁生命体征速查</span>
            </div>
            <div class="bento-body">
              <div class="vitals-display-row">
                {{ selectedPatient.latest_vital_signs || '暂无近期床旁体征记录（请立即进行现场床旁实测）' }}
              </div>
              <div v-if="emergencyVitalTags.length > 0" class="vitals-tags-row">
                <span
                  v-for="(vt, idx) in emergencyVitalTags"
                  :key="idx"
                  :class="['v-tag', `v-tag-${vt.level}`]"
                >
                  {{ vt.text }}
                </span>
              </div>
              <p v-if="selectedPatient.latest_vital_signs" class="bento-note">
                采集时间：{{ latestVitalTimestamp }}
              </p>
              <p v-else class="bento-note">以急诊床旁监护仪实时读数为准</p>
            </div>
          </div>

          <!-- 5. 既往重大慢性病史 -->
          <div class="bento-card chronic-card">
            <div class="bento-header">
              <span class="bento-icon chronic"><el-icon><Notebook /></el-icon></span>
              <span class="bento-title">既往重大慢病 / 基础病</span>
            </div>
            <div class="bento-body">
              <div class="chronic-text">
                {{ normalizeClinicalValue(selectedPatient.chronic_diseases) || '暂未登记既往重大慢性病史' }}
              </div>
              <div v-if="selectedPatient.derived_chronic_diseases?.length" class="derived-chronic-row">
                <span class="derived-chronic-label">已授权病历提取：</span>
                <el-tag
                  v-for="item in selectedPatient.derived_chronic_diseases"
                  :key="item"
                  size="small"
                  type="primary"
                  effect="light"
                  disable-transitions
                >
                  {{ item }}
                </el-tag>
              </div>
              <p class="bento-note">用药注意靶器官损伤与并发症相互作用</p>
            </div>
          </div>

          <!-- 6. 医护职业安全与高危传染病预警 -->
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
              <span v-if="infectionViewModel.state === 'risk'" class="infect-danger-pill">
                {{ infectionViewModel.protectionLevelLabel }}
              </span>
              <span v-else-if="infectionViewModel.state === 'error'" class="infect-caution-pill">
                {{ infectionViewModel.protectionLevelLabel }}
              </span>
              <span v-else-if="infectionViewModel.state === 'loading'" class="infect-loading-pill">
                {{ infectionViewModel.protectionLevelLabel }}
              </span>
            </div>
            <div class="bento-body">
              <div v-if="infectionViewModel.state === 'risk'" class="infect-risk-box">
                <div class="infect-summary font-bold">
                  <el-icon class="mr-1"><WarningFilled /></el-icon>{{ infectionViewModel.summaryText }}
                </div>
                <div class="infect-guide">
                  {{ infectionViewModel.guideText }}
                </div>
              </div>
              <div v-else-if="infectionViewModel.state === 'loading'" class="infect-loading-box">
                <el-icon><Clock /></el-icon>
                <span>{{ infectionViewModel.summaryText }}</span>
              </div>
              <div v-else-if="infectionViewModel.state === 'error'" class="infect-caution-box">
                <div class="infect-caution-title font-bold">
                  <el-icon class="mr-1"><Warning /></el-icon>{{ infectionViewModel.summaryText }}
                </div>
                <div class="infect-caution-guide">
                  {{ infectionViewModel.guideText }}
                </div>
              </div>
              <div v-else class="infect-safe-box">
                <el-icon color="#059669"><CircleCheckFilled /></el-icon>
                <span>{{ infectionViewModel.summaryText }}</span>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- ================= 界面中上层：调阅授权与急救指令指挥台 (Emergency Command Deck) ================= -->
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
            <!-- 1. 申请全量权限 -->
            <el-button
              class="deck-btn btn-primary-gradient"
              :icon="Key"
              @click="openAllConsentDialog"
            >
              申请全量权限
              <span v-if="unauthorizedCount > 0" class="btn-micro-badge primary">
                {{ unauthorizedCount }}份待批
              </span>
            </el-button>

            <!-- 2. 分批申请权限 -->
            <el-badge
              :value="selectedUnauthorizedRows.length"
              :hidden="selectedUnauthorizedRows.length === 0"
              type="danger"
              class="deck-badge"
            >
              <el-button
                type="success"
                class="deck-btn btn-success-gradient"
                :icon="DocumentCopy"
                :disabled="selectedUnauthorizedRows.length === 0"
                :title="selectedUnauthorizedRows.length === 0 ? '请先在下方列表勾选未授权病历' : '批量向患者发起所选病历授权申请'"
                @click="openBatchConsentDialog"
              >
                分批申请已选病历
                <span class="btn-count-hint">
                  ({{ selectedUnauthorizedRows.length }})
                </span>
              </el-button>
            </el-badge>

            <!-- 3. 现场密钥核验放行 -->
            <el-button
              type="warning"
              plain
              class="deck-btn btn-warning-outline"
              :icon="Unlock"
              @click="openKeyUnlockDialog"
            >
              现场密钥核验放行
            </el-button>

            <!-- 4. 急救绿色通道 (破窗) -->
            <el-button
              type="danger"
              class="deck-btn btn-danger-gradient break-glass-anim"
              :icon="FirstAidKit"
              @click="openEmergencyBreakGlassDialog"
            >
              <span class="deck-pulse-ring"></span>
              【急救绿色通道】紧急破窗
            </el-button>

            <!-- 5. 跨院既往病史 SOAP 简明汇总与隐匿线索 -->
            <el-button
              class="deck-btn btn-ai-gradient"
              @click="aiDiagnosticVisible = true"
            >
              <el-icon class="mr-1"><DocumentChecked /></el-icon>
              <span>跨院病历 SOAP 汇总与线索</span>
            </el-button>
          </div>
        </div>
      </div>

      <!-- ================= 界面中间：主要病例列表与多维调阅 ================= -->
      <div class="tier-middle-medical-records">
        <el-card class="records-card" shadow="never">
          <template #header>
            <div class="records-header-row">
              <div class="rh-left">
                <span class="rh-title">患者跨机构就诊与医技档案全网清单</span>
                <el-tag type="info" size="small" effect="plain" class="ml-2">
                  共检索到 {{ patientRecords.length }} 份病历
                </el-tag>
                <el-tag type="success" size="small" effect="light" class="ml-1">
                  已获授权 {{ authorizedCount }} 份
                </el-tag>
                <el-tag v-if="unauthorizedCount > 0" type="warning" size="small" effect="plain" class="ml-1">
                  未授权受控 {{ unauthorizedCount }} 份
                </el-tag>
              </div>

              <!-- 筛选器与视图切换 -->
              <div class="rh-filters">
                <el-radio-group v-model="recordsViewMode" size="small" class="view-mode-switch" aria-label="病历展示视图切换">
                  <el-radio-button value="TIMELINE">
                    <span class="vm-btn-inner"><el-icon><Clock /></el-icon>病例时间线视图</span>
                  </el-radio-button>
                  <el-radio-button value="TABLE">
                    <span class="vm-btn-inner"><el-icon><Tickets /></el-icon>表格视图</span>
                  </el-radio-button>
                </el-radio-group>

                <el-radio-group v-model="recordFilter" size="small">
                  <el-radio-button value="ALL">全部 ({{ patientRecords.length }})</el-radio-button>
                  <el-radio-button value="AUTHORIZED">
                    已授权免审 ({{ authorizedCount }})
                  </el-radio-button>
                  <el-radio-button value="UNAUTHORIZED">
                    未授权受控 ({{ unauthorizedCount }})
                  </el-radio-button>
                  <el-radio-button value="LOCAL">本院档案 ({{ localCount }})</el-radio-button>
                </el-radio-group>

                <el-input
                  v-model="recordSearchText"
                  placeholder="过滤诊断、医院、就诊编号..."
                  size="small"
                  clearable
                  style="width: 210px;"
                  :prefix-icon="Search"
                />
              </div>
            </div>
          </template>

          <!-- ===== 视图模式一：患者纵向病例时间线视图 ===== -->
          <transition name="mt-panel-rise" mode="out-in">
          <div v-if="recordsViewMode === 'TIMELINE'" key="timeline" class="emergency-timeline-wrap">
            <PatientClinicalTimeline
              :records="filteredPatientRecords"
              :loading="loadingRecords"
              :compact="false"
              max-height="600px"
              :allow-adopt="false"
              :allow-request-access="true"
              :hospital-map="hospitals"
              :department-map="departments"
              :current-hospital-id="auth.user?.hospital_id"
              empty-description="当前筛选条件下暂无该患者的病例时间线记录"
              @view-detail="viewRecordDetail"
              @request-consent="openSingleConsentDialog"
            />
            <div class="table-card-footer mt-3">
              <span class="tcf-stats text-muted">
                当前时间线展示 {{ filteredPatientRecords.length }} 份病历 (全网 {{ patientRecords.length }} 份)
              </span>
              <div class="tcf-right">
                <el-button size="small" text type="primary" @click="recordsViewMode = 'TABLE'">
                  切换表格视图（支持批量勾选授权）
                </el-button>
                <el-button size="small" text :icon="Refresh" @click="refreshPatientRecords" :loading="loadingRecords">
                  刷新列表
                </el-button>
              </div>
            </div>
          </div>

          <!-- ===== 视图模式二：病历档案清单表格视图 ===== -->
          <div v-else key="table" class="emergency-table-wrap">
          <!-- 批量操作指引条 (当用户勾选了记录时高亮展示) -->
          <div v-if="selectedRecordRows.length > 0" class="selection-notice-bar">
            <div class="sn-left">
              <el-icon color="#2563eb"><Select /></el-icon>
              <span>当前已勾选 <strong>{{ selectedRecordRows.length }}</strong> 份档案</span>
              <span v-if="selectedUnauthorizedRows.length > 0" class="unauth-highlight">
                （其中包含 <strong>{{ selectedUnauthorizedRows.length }}</strong> 份跨院未授权受控病历）
              </span>
            </div>
            <div class="sn-actions">
              <el-button
                v-if="selectedUnauthorizedRows.length > 0"
                type="success"
                size="small"
                @click="openBatchConsentDialog"
              >
                分批批量申请授权 ({{ selectedUnauthorizedRows.length }} 份)
              </el-button>
              <el-button size="small" link @click="clearSelection">取消勾选</el-button>
            </div>
          </div>

          <!-- 病历档案表格 (带内部视口滚动与冻结表头) -->
          <el-table
            ref="recordsTableRef"
            :data="pagedPatientRecords"
            v-loading="loadingRecords"
            stripe
            style="width: 100%"
            max-height="540"
            class="patient-records-table"
            row-key="id"
            @selection-change="handleSelectionChange"
          >
            <el-table-column type="selection" width="50" align="center" :selectable="isRecordSelectable" :reserve-selection="true" />

            <el-table-column prop="record_no" label="就诊编号" width="185">
              <template #default="{ row }">
                <span class="mono-code" style="white-space: nowrap;">{{ row.record_no }}</span>
              </template>
            </el-table-column>

            <el-table-column label="就诊医疗机构 / 科室" min-width="190">
              <template #default="{ row }">
                <div class="hosp-dept-cell">
                  <div class="hosp-name font-bold">
                    {{ row.hospital_name || getHospitalName(row.hospital_id) }}
                    <el-tag
                      v-if="row.hospital_id === auth.user?.hospital_id"
                      size="small"
                      type="success"
                      effect="plain"
                      class="ml-1"
                    >
                      本院
                    </el-tag>
                  </div>
                  <div class="dept-name text-muted">
                    科室：{{ row.department_name || getDepartmentName(row.department_id) }}
                    <span v-if="row.doctor_name" class="ml-1">· 接诊医生: {{ row.doctor_name }}</span>
                  </div>
                </div>
              </template>
            </el-table-column>

            <el-table-column prop="encounter_type" label="就诊类型" width="110" align="center">
              <template #default="{ row }">
                <el-tag
                  size="small"
                  :type="row.encounter_type === 'EMERGENCY' || row.encounter_type === '急诊' ? 'danger' : (row.encounter_type === 'INPATIENT' || row.encounter_type === '复诊' ? 'warning' : 'primary')"
                  effect="plain"
                  disable-transitions
                >
                  {{ formatEncounterType(row.encounter_type) }}
                </el-tag>
              </template>
            </el-table-column>

            <el-table-column label="临床诊断 / 主诉所见" min-width="240">
              <template #default="{ row }">
                <!-- 若已授权：展示完整诊断 -->
                <div v-if="row.has_access" class="diag-cell-authorized">
                  <div class="diag-text font-bold text-primary">
                    {{ row.diagnosis || '未明确确诊 (初诊观察中)' }}
                  </div>
                  <div v-if="row.symptoms" class="symptoms-text text-muted line-clamp-1">
                    主诉: {{ row.symptoms }}
                  </div>
                  <div v-if="row.exam_items" class="exam-items-tag">
                    <el-tag size="small" type="info" effect="light">检验/检查: {{ row.exam_items }}</el-tag>
                  </div>
                </div>

                <!-- 若未授权：展示脱敏保护锁 -->
                <div v-else class="diag-cell-locked">
                  <el-icon color="#d97706" class="mr-1"><Lock /></el-icon>
                  <span class="locked-text">跨院隐私密文脱敏保护 ({{ row.exam_items || '专科档案' }})</span>
                  <div class="locked-hint">需患者知情同意授权或破窗解密后查看明细</div>
                </div>
              </template>
            </el-table-column>

            <el-table-column label="调阅授权状态" width="165" align="center">
              <template #default="{ row }">
                <div class="access-status-badge-wrap">
                  <template v-if="row.has_access">
                    <el-tag
                      v-if="row.access_type === 'BREAK_GLASS'"
                      type="danger"
                      effect="dark"
                      size="small"
                      class="status-tag"
                    >
                      <span class="pulse-indicator-white"></span> 24h破窗放行中
                    </el-tag>
                    <el-tag
                      v-else-if="row.access_type === 'ALL_DOCTORS'"
                      type="success"
                      effect="dark"
                      size="small"
                      class="status-tag"
                    >
                      全体医生免审开放
                    </el-tag>
                    <el-tag
                      v-else-if="row.hospital_id === auth.user?.hospital_id"
                      type="success"
                      effect="plain"
                      size="small"
                      class="status-tag"
                    >
                      本院档案 (合规直接查看)
                    </el-tag>
                    <el-tag
                      v-else
                      type="success"
                      effect="dark"
                      size="small"
                      class="status-tag"
                    >
                      患者已授权解密
                    </el-tag>
                  </template>

                  <template v-else>
                    <el-tag type="warning" effect="plain" size="small" class="status-tag">
                      <el-icon><Lock /></el-icon> 未授权受控
                    </el-tag>
                  </template>
                </div>
              </template>
            </el-table-column>

            <el-table-column prop="created_at" label="就诊日期" width="165" align="center">
              <template #default="{ row }">
                <span class="time-text" style="white-space: nowrap;">{{ formatDate(row.created_at) }}</span>
              </template>
            </el-table-column>

            <!-- 操作列 -->
            <el-table-column label="操作" width="160" align="center" :fixed="isWideScreen ? 'right' : false">
              <template #default="{ row }">
                <!-- 若已有权限：查看完整病历 -->
                <el-button
                  v-if="row.has_access"
                  type="primary"
                  size="small"
                  @click="viewRecordDetail(row)"
                >
                  查看完整病历
                </el-button>

                <!-- 若无权限：发起单笔申请 -->
                <el-button
                  v-else
                  type="warning"
                  plain
                  size="small"
                  @click="openSingleConsentDialog(row)"
                >
                  申请单份调阅
                </el-button>
              </template>
            </el-table-column>
          </el-table>

          <!-- 表格底部汇总与分页 -->
          <div class="table-card-footer">
            <span class="tcf-stats text-muted">
              共检索到 {{ filteredPatientRecords.length }} 份病历 (全网 {{ patientRecords.length }} 份)
              <span v-if="selectedRecordRows.length > 0" class="text-primary font-bold ml-2">
                · 已勾选 {{ selectedRecordRows.length }} 份
              </span>
            </span>
            <div class="tcf-pagination">
              <el-pagination
                v-model:current-page="recordCurrentPage"
                v-model:page-size="recordPageSize"
                :page-sizes="[10, 20, 50]"
                :total="filteredPatientRecords.length"
                layout="total, sizes, prev, pager, next, jumper"
                background
                size="small"
              />
            </div>
            <div class="tcf-right">
              <el-button v-if="selectedRecordRows.length > 0" size="small" text type="primary" @click="clearSelection">
                清除勾选
              </el-button>
              <el-button size="small" text :icon="Refresh" @click="refreshPatientRecords" :loading="loadingRecords">
                刷新列表
              </el-button>
            </div>
          </div>
          </div>
          </transition>
        </el-card>
      </div>
    </div>
    </div>

    <!-- 居中简洁病历详情视图 (替代原右侧抽屉弹窗) -->
    <div v-else-if="currentView === 'DETAIL'" :key="`detail_${activeRecord?.id ?? 'none'}`" v-loading="loadingDetail" class="emergency-detail-page">
      <div class="emergency-detail-card">
        <div class="emergency-detail-topbar">
          <div class="edt-left">
            <el-button :icon="ArrowLeft" plain size="small" @click="returnToSearchView">返回患者检索</el-button>
            <h3 class="edt-title">就诊病历详情</h3>
            <el-tag v-if="activeRecord?.patient_name || selectedPatient?.real_name" size="small" type="info" effect="plain">
              {{ activeRecord?.patient_name || selectedPatient?.real_name }}
            </el-tag>
            <el-tag v-if="activeRecord" size="small" type="primary" effect="light">
              {{ formatEncounterType(activeRecord.encounter_type) }}
            </el-tag>
          </div>
          <div v-if="activeRecord" class="edt-right">
            <div class="edt-record-chip">
              <span class="edt-chip-val mono">{{ activeRecord.record_no }}</span>
              <el-tooltip content="复制就诊编号" placement="top">
                <el-icon
                  class="edt-copy-icon"
                  role="button"
                  tabindex="0"
                  aria-label="复制就诊编号"
                  @click.stop="copyText(activeRecord.record_no, '就诊编号')"
                  @keydown.enter.stop.prevent="copyText(activeRecord.record_no, '就诊编号')"
                  @keydown.space.stop.prevent="copyText(activeRecord.record_no, '就诊编号')"
                ><CopyDocument /></el-icon>
              </el-tooltip>
            </div>
            <el-tag
              v-if="activeRecord.access_type === 'BREAK_GLASS'"
              type="danger"
              effect="dark"
              size="small"
            >
              急救绿色通道破窗放行
            </el-tag>
            <el-tag v-else type="success" effect="dark" size="small">
              已获授权合法放行
            </el-tag>
          </div>
        </div>

        <template v-if="activeRecord">
          <el-alert
            v-if="activeRecord.is_tampered"
            title="高危警示：该份病历链上完整性核验失败，疑似已被非法篡改，禁止作为临床急救依据！"
            type="error"
            show-icon
            :closable="false"
            class="mb-3"
          />

          <!-- 紧凑 4 列元数据条 -->
          <div class="detail-meta-strip">
            <div class="dms-cell">
              <span class="dms-label">就诊机构</span>
              <span class="dms-value">{{ activeRecord.hospital_name || getHospitalName(activeRecord.hospital_id) }}</span>
            </div>
            <div class="dms-cell">
              <span class="dms-label">就诊科室</span>
              <span class="dms-value">{{ activeRecord.department_name || getDepartmentName(activeRecord.department_id) }}</span>
            </div>
            <div class="dms-cell">
              <span class="dms-label">接诊医师</span>
              <span class="dms-value">{{ activeRecord.doctor_name || '执业医师' }}</span>
            </div>
            <div class="dms-cell">
              <span class="dms-label">就诊时间</span>
              <span class="dms-value mono">{{ formatDate(activeRecord.created_at) }}</span>
            </div>
          </div>

          <!-- 临床核心内容 -->
          <div class="detail-section-card">
            <div class="section-title">
              <el-icon color="#2563eb"><Document /></el-icon>
              <span>临床主诉与现病史</span>
            </div>
            <div class="section-body content-text">
              {{ activeRecord.symptoms || '未详述主诉' }}
            </div>
          </div>

          <div class="detail-section-card">
            <div class="section-title">
              <el-icon color="#059669"><CircleCheckFilled /></el-icon>
              <span>临床明确诊断</span>
            </div>
            <div class="section-body content-text font-bold text-primary">
              {{ activeRecord.diagnosis || '待查或未明确诊断' }}
            </div>
          </div>

          <div class="detail-section-card" v-if="activeRecord.treatment_plan">
            <div class="section-title">
              <el-icon color="#d97706"><EditPen /></el-icon>
              <span>处置方案与医嘱处方</span>
            </div>
            <div class="section-body content-text">
              {{ activeRecord.treatment_plan }}
            </div>
          </div>

          <div class="detail-section-card" v-if="activeRecord.exam_items || activeRecord.exam_result">
            <div class="section-title">
              <el-icon color="#0284c7"><Tickets /></el-icon>
              <span>医技检查与化验报告</span>
            </div>
            <div class="section-body">
              <div class="exam-status-row mb-2">
                <span class="label">检查项目：</span>
                <span class="font-bold">{{ activeRecord.exam_items }}</span>
                <el-tag size="small" type="success" class="ml-2">{{ activeRecordMeta.examStatusLabel }}</el-tag>
              </div>
              <div class="exam-result-box" v-if="activeRecord.exam_result">
                <pre class="raw-pre">{{ activeRecord.exam_result }}</pre>
              </div>
            </div>
          </div>

          <!-- 紧凑 3 列区块链与 IPFS 可信存证栏 -->
          <div class="detail-section-card chain-card mb-0">
            <div class="section-title">
              <el-icon color="#0284c7"><Compass /></el-icon>
              <span>Fabric 联盟链不可篡改存证与 IPFS 锚定</span>
            </div>
            <div class="section-body chain-meta-grid">
              <div class="cm-item">
                <span class="cm-label">联盟链交易哈希 (TxID)</span>
                <HashCapsule :value="activeRecord.fabric_tx_id" :prefix-len="10" :suffix-len="8" label="联盟链 TxID" empty-text="待同步" />
              </div>
              <div class="cm-item">
                <span class="cm-label">账本区块高度 (Block Height)</span>
                <code class="cm-code">{{ activeRecordMeta.blockHeightText }}</code>
              </div>
              <div class="cm-item">
                <span class="cm-label">IPFS 密文 CID 存储哈希</span>
                <HashCapsule :value="activeRecordMeta.ipfsCid" :prefix-len="10" :suffix-len="8" label="IPFS CID" empty-text="—" />
              </div>
            </div>
          </div>
        </template>
      </div>
    </div>
    </transition>

    <!-- ================= 弹窗组件区 ================= -->

    <!-- 弹窗 1：申请全量权限确认对话框 -->
    <el-dialog
      v-model="allConsentDialogVisible"
      title="向患者发起全量病历知情调阅申请"
      width="540px"
      append-to-body
      :lock-scroll="false"
      @close="resetAllConsentForm"
    >
      <div class="dialog-content-box">
        <el-alert
          type="info"
          show-icon
          :closable="false"
          class="mb-3"
        >
          <template #title>
            <strong>知情同意全量授权规则说明</strong>
          </template>
          <div>
            提交后系统将通过患者端推送全局知情同意通知，患者在手机端点击【同意】后，您将获得该患者在医联体所有医疗机构历史就诊病历及后续所有检查报告的调阅权限。
          </div>
        </el-alert>

        <el-form label-position="top">
          <el-form-item label="目标患者">
            <el-input :model-value="`${selectedPatient?.real_name} (${selectedPatient?.id_card})`" disabled />
          </el-form-item>
          <el-form-item label="临床调阅目的 / 申请原因" required>
            <el-input
              v-model="allConsentForm.purpose"
              type="textarea"
              rows="3"
              placeholder="请输入临床调阅目的，例如：急诊床旁综合诊治、跨院多学科会诊、全面既往病史核查"
            />
          </el-form-item>
          <el-form-item label="申请有效天数">
            <el-radio-group v-model="allConsentForm.days">
              <el-radio-button :value="3">3 天 (短程接诊)</el-radio-button>
              <el-radio-button :value="7">7 天 (常规住院)</el-radio-button>
              <el-radio-button :value="30">30 天 (长程随访)</el-radio-button>
            </el-radio-group>
          </el-form-item>
        </el-form>
      </div>
      <template #footer>
        <el-button @click="allConsentDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="submittingConsent" @click="submitAllConsent">
          立即推送申请
        </el-button>
      </template>
    </el-dialog>

    <!-- 弹窗 2：分批申请权限对话框 (Batch Consent) -->
    <el-dialog
      v-model="batchConsentDialogVisible"
      title="分批申请病历调阅知情同意"
      width="580px"
      append-to-body
      :lock-scroll="false"
      @close="resetBatchConsentForm"
    >
      <div class="dialog-content-box">
        <el-alert
          type="success"
          show-icon
          :closable="false"
          class="mb-3"
        >
          <template #title>
            <span>已勾选 <strong>{{ selectedUnauthorizedRows.length }}</strong> 份待授权就诊病历</span>
          </template>
          <div>本次批量申请将聚合合并，患者只需在移动端一次性点击即可完成多份病历的批量审批放行。</div>
        </el-alert>

        <div class="selected-records-preview mb-3">
          <div class="preview-title">勾选的病历清单：</div>
          <div class="preview-list-scroll">
            <div v-for="r in selectedUnauthorizedRows" :key="r.id" class="preview-item">
              <span class="p-no font-bold">{{ r.record_no }}</span>
              <span class="p-hosp">{{ getHospitalName(r.hospital_id) }}</span>
              <span class="p-dept text-muted">({{ getDepartmentName(r.department_id) }})</span>
            </div>
          </div>
        </div>

        <el-form label-position="top">
          <el-form-item label="批量调阅事由" required>
            <el-input
              v-model="batchConsentForm.purpose"
              type="textarea"
              rows="2"
              placeholder="请输入批量调阅理由，例如：多学科联合会诊对比历史诊断及用药史"
            />
          </el-form-item>
          <el-form-item label="授权有效期">
            <el-radio-group v-model="batchConsentForm.days">
              <el-radio-button :value="3">3 天</el-radio-button>
              <el-radio-button :value="7">7 天 (推荐)</el-radio-button>
              <el-radio-button :value="30">30 天</el-radio-button>
            </el-radio-group>
          </el-form-item>
        </el-form>
      </div>
      <template #footer>
        <el-button @click="batchConsentDialogVisible = false">取消</el-button>
        <el-button type="success" :loading="submittingConsent" @click="submitBatchConsent">
          提交批量申请
        </el-button>
      </template>
    </el-dialog>

    <!-- 弹窗 3：患者现场专属密钥核验放行 (Patient Key) -->
    <el-dialog
      v-model="keyUnlockDialogVisible"
      title="患者现场专属密钥核验放行"
      width="480px"
      append-to-body
      :lock-scroll="false"
      @close="resetKeyUnlockForm"
    >
      <div class="dialog-content-box">
        <el-alert
          type="warning"
          show-icon
          :closable="false"
          class="mb-3"
        >
          <template #title>
            <strong>患者门诊/急诊现场授权机制</strong>
          </template>
          <div>
            患者可在其手机端个人中心或就医卡上查看专属 6 位数字调阅密钥。
            医生在就医现场输入核验后，系统将即时解密放行该患者全量档案，并即时上链存证！
          </div>
        </el-alert>

        <el-form label-position="top">
          <el-form-item label="目标患者">
            <el-input :model-value="`${selectedPatient?.real_name} (${selectedPatient?.id_card})`" disabled />
          </el-form-item>
          <el-form-item label="患者现场出示的专属授权密钥" required>
            <el-input
              v-model="keyUnlockForm.medicalKey"
              placeholder="请输入患者现场出示的 6 位数字授权密钥"
              maxlength="16"
              size="large"
              clearable
              show-password
            >
              <template #prefix><el-icon><Key /></el-icon></template>
            </el-input>
          </el-form-item>
          <el-form-item label="安全防爆破计算验证码" required>
            <div class="captcha-wrapper">
              <el-input
                v-model="keyUnlockForm.captchaAnswer"
                placeholder="请输入计算结果 (如 4)"
                size="default"
                clearable
                class="captcha-input"
                @keyup.enter="submitKeyUnlock"
              />
              <div
                class="captcha-img-container"
                role="button"
                tabindex="0"
                aria-label="刷新图形验证码"
                title="点击刷新验证码"
                @click="fetchKeyUnlockCaptcha"
                @keydown.enter.prevent="fetchKeyUnlockCaptcha"
                @keydown.space.prevent="fetchKeyUnlockCaptcha"
              >
                <img v-if="keyUnlockCaptchaImg" :src="keyUnlockCaptchaImg" alt="验证码" class="captcha-img" />
                <span v-else class="captcha-loading">加载中...</span>
              </div>
            </div>
          </el-form-item>
          <el-form-item label="调阅有效期">
            <el-radio-group v-model="keyUnlockForm.days">
              <el-radio-button :value="1">1 天 (门诊单次)</el-radio-button>
              <el-radio-button :value="7">7 天 (常规诊疗)</el-radio-button>
              <el-radio-button :value="30">30 天</el-radio-button>
            </el-radio-group>
          </el-form-item>
        </el-form>
      </div>
      <template #footer>
        <el-button @click="keyUnlockDialogVisible = false">取消</el-button>
        <el-button type="warning" :loading="submittingKey" @click="submitKeyUnlock">
          核验放行并存证上链
        </el-button>
      </template>
    </el-dialog>

    <!-- 弹窗 4：【急救绿色通道】紧急破窗调阅 (Break-Glass) -->
    <el-dialog
      v-model="emergencyDialogVisible"
      title="【急救绿色通道】紧急破窗调阅知情存证声明"
      width="680px"
      append-to-body
      :lock-scroll="false"
      class="break-glass-dialog"
      @close="resetEmergencyForm"
    >
      <div class="dialog-content-box">
        <div class="break-glass-warning-banner">
          <el-icon :size="28" color="#dc2626"><WarningFilled /></el-icon>
          <div class="bg-banner-text">
            <h4>国家卫生健康委医疗数据急救破窗法定授权机制</h4>
            <p>
              本功能仅限<strong>生命垂危、昏迷无自主意识、猝死抢救等无法线上授权且无法提供密钥</strong>的紧急抢救场景。
              系统将即时解密放行该患者全网所有就诊记录与检查影像，同时将本次急救调阅时间、经办医生、抢救原由实时写入 Fabric 联盟链进行不可篡改存证！
            </p>
          </div>
        </div>

        <el-form label-position="top" class="mt-4">
          <el-form-item label="抢救患者姓名及身份">
            <el-input :model-value="`${selectedPatient?.real_name} | 身份证号: ${selectedPatient?.id_card || '未登记'} | 血型: ${selectedPatient?.blood_type || '未登记'}`" disabled />
          </el-form-item>

          <el-form-item label="急危重症抢救原因分类" required>
            <el-radio-group v-model="emergencyForm.emergencyReason" class="emergency-reason-group">
              <el-radio-button value="COMA">深度昏迷 / 意识障碍</el-radio-button>
              <el-radio-button value="CRITICAL">多发严重创伤 / 创伤休克</el-radio-button>
              <el-radio-button value="RESCUE">突发急性心梗 / 心脏骤停抢救</el-radio-button>
              <el-radio-button value="POISONING">急性中毒 / 呼吸衰竭抢救</el-radio-button>
            </el-radio-group>
          </el-form-item>

          <el-form-item label="抢救病情详细描述及调阅依据" required>
            <el-input
              v-model="emergencyForm.description"
              type="textarea"
              rows="3"
              placeholder="请详细描述抢救现场指征（至少 15 字，如：突发晕厥呼吸微弱、血压骤降需紧急核查既往心血管与用药过敏史）"
            />
          </el-form-item>

          <div class="legal-disclaimer-box">
            <el-checkbox v-model="emergencyForm.doctorConfirmed" class="disclaimer-checkbox">
              <span class="disclaimer-text">
                本人作为主管执业医师已充分了解《医师法》及医疗数据安全规范，承诺所填写抢救原由完全属实，自愿承担法律责任，知晓本次调阅事件将同步广播上链并通知卫健监管中心。
              </span>
            </el-checkbox>
          </div>
        </el-form>
      </div>
      <template #footer>
        <div class="dialog-footer-actions">
          <el-button @click="emergencyDialogVisible = false">取消放弃</el-button>
          <el-button
            type="danger"
            :disabled="!emergencyForm.emergencyReason || !emergencyForm.doctorConfirmed || emergencyForm.description.trim().length < 15"
            :loading="submittingEmergency"
            @click="submitEmergencyAccess"
          >
            立即破窗解锁全部病历 (24小时绿色通道生效)
          </el-button>
        </div>
      </template>
    </el-dialog>

    <!-- AI 跨期全景病历关联辅助推演工作台弹窗 -->
    <AiDiagnosticDialog
      v-model="aiDiagnosticVisible"
      :patient="selectedPatient"
      :current-symptoms="''"
      :present-illness="''"
      :vital-signs="selectedPatient?.latest_vital_signs || ''"
      :department-name="'急诊与全景调阅中心'"
      @adopt-soap="handleAdoptEmergencySOAP"
      @adopt-treatment="handleAdoptEmergencyTreatment"
    />

    <!-- 医生核验与编辑患者急救健康档案弹窗 -->
    <EmergencyProfileEditDialog
      v-model="emergencyProfileDialogVisible"
      mode="doctor"
      :patient-name="selectedPatient?.real_name"
      :initial-profile="selectedPatient"
      :saving="savingEmergencyProfile"
      @submit="handleSaveEmergencyProfile"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted, onActivated, onDeactivated } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'

const windowWidth = ref(window.innerWidth)
function handleResize() {
  windowWidth.value = window.innerWidth
}
const isWideScreen = computed(() => windowWidth.value >= 1200)

import {
  Search,
  FirstAidKit,
  Edit,
  CircleCheck,
  CircleCheckFilled,
  Warning,
  WarningFilled,
  Key,
  Postcard,
  Phone,
  PhoneFilled,
  Lock,
  Refresh,
  Histogram,
  Notebook,
  Aim,
  Select,
  Document,
  DocumentCopy,
  Unlock,
  EditPen,
  Tickets,
  Compass,
  DocumentChecked,
  Clock,
  ArrowLeft,
  CopyDocument,
} from '@element-plus/icons-vue'
import HashCapsule from '@/components/common/HashCapsule.vue'
import { formatEncounterType } from '@/utils/recordFormatters'
import PatientClinicalTimeline from '@/components/clinical/PatientClinicalTimeline.vue'
import { unwrapTimelineRecordsResponse, type TimelineRecordApiResponse } from '@/composables/usePatientTimeline'
import {
  normalizeClinicalValue,
  resolveBloodTypeState,
  resolveAllergyState,
  resolveRecordDisplayMeta,
  resolveEmergencyInfectionViewModel,
  formatEmergencyEditorLabel
} from '@/utils/emergencyPatientUtils'
import {
  getCaptchaApi,
  listPatientsApi,
  listRecordsApi,
  getRecordDetailApi,
  listDepartmentsApi,
  getPatientInfectionRisksApi,
  updatePatientEmergencyProfileApi,
  applyConsentRequestApi,
  batchConsentRequestApi,
  unlockPatientKeyApi,
  breakGlassEmergencyBatchApi
} from '../../api'
import { useAuthStore } from '../../stores/auth'
import { useHospitalDirectoryStore } from '@/stores/hospitalDirectory'
import { useWorkspaceTabsStore } from '@/stores/workspaceTabs'
import AiDiagnosticDialog from '../../components/AiDiagnosticDialog.vue'
import EmergencyProfileEditDialog from '../../components/EmergencyProfileEditDialog.vue'
import type { UpdateEmergencyProfileReq } from '@/types'
import axios from 'axios'
import { evaluateVitalSummaryTags } from '@/utils/vitalSignsEvaluator'
import { copyTextToClipboard } from '@/utils/hashFormatters'
import { isErrorToastShown } from '@/utils/passwordPolicy'

defineOptions({ name: 'PatientEmergencySearchView' })

const auth = useAuthStore()
const route = useRoute()
const workspaceTabs = useWorkspaceTabsStore()
const PATIENT_SEARCH_ROUTE_KEY = '/doctor/patient-search'
const isViewActive = ref(true)
const openedRecordSnapshots = new Map<string, any>()
let unregisterBaseHandler: (() => void) | null = null

// 检索与患者状态
const searchKeyword = ref('')
const searching = ref(false)
const candidatePatients = ref<any[]>([])
const matchedCandidates = ref<any[]>([])
const selectedPatient = ref<any | null>(null)

const emergencyVitalTags = computed(() => evaluateVitalSummaryTags(selectedPatient.value?.latest_vital_signs))
const latestVitalTimestamp = computed(() => {
  const patient = selectedPatient.value
  const explicitTime = patient?.latest_vital_time || patient?.latest_visit_time
  if (explicitTime) return String(explicitTime).replace('T', ' ').slice(0, 16)
  const withVitals = patientRecords.value.find((r) => Boolean(r?.has_access && r?.vital_signs && String(r.vital_signs).trim()))
  if (withVitals?.created_at) {
    return `${String(withVitals.created_at).replace('T', ' ').slice(0, 16)}（最近历史记录，请结合床旁实测核对）`
  }
  return '来源于最近历史记录，请结合床旁实测核对'
})
const infectionAlertLoading = ref(false)
const infectionAlertError = ref(false)
let infectionReqSeq = 0
const infectionViewModel = computed(() =>
  resolveEmergencyInfectionViewModel(
    selectedPatient.value?.infection_alert,
    infectionAlertLoading.value,
    infectionAlertError.value
  )
)

function maskIdCard(id?: string) {
  if (!id || id.length < 8) return id || '未登记'
  return `${id.slice(0, 6)}********${id.slice(-4)}`
}

function confirmCandidatePatient(patient: any) {
  matchedCandidates.value = []
  selectPatient(patient)
  ElMessage.success(`已确认选定患者「${patient.real_name}」`)
}

// 病历状态与分页
const patientRecords = ref<any[]>([])
const loadingRecords = ref(false)
let recordsFetchSeq = 0
let recordsAbortController: AbortController | null = null
let isUnmounted = false
const recordsViewMode = ref<'TABLE' | 'TIMELINE'>('TABLE')
const recordFilter = ref('ALL')
const recordSearchText = ref('')
const recordsTableRef = ref<any>(null)
const selectedRecordRows = ref<any[]>([])
const recordCurrentPage = ref(1)
const recordPageSize = ref(10)

// 弹窗状态
const allConsentDialogVisible = ref(false)
const batchConsentDialogVisible = ref(false)
const keyUnlockDialogVisible = ref(false)
const emergencyDialogVisible = ref(false)
const currentView = ref<'SEARCH' | 'DETAIL'>('SEARCH')
const activeRecord = ref<any | null>(null)

// 提交状态
const submittingConsent = ref(false)
const submittingKey = ref(false)
const submittingEmergency = ref(false)

// 表单对象
const allConsentForm = ref({
  purpose: '急危重症抢救辅助诊疗，需核验既往全量就诊与药物史',
  days: 7,
})

const batchConsentForm = ref({
  purpose: '临床多学科急危重症跨院会诊，调阅选定专科病史',
  days: 7,
})

// AI 跨期全景推演弹窗状态
const aiDiagnosticVisible = ref(false)
const emergencyProfileDialogVisible = ref(false)
const savingEmergencyProfile = ref(false)

async function handleSaveEmergencyProfile(payload: UpdateEmergencyProfileReq) {
  const patientId = Number(selectedPatient.value?.id || 0)
  if (!patientId) return
  savingEmergencyProfile.value = true
  try {
    const res = await updatePatientEmergencyProfileApi(patientId, payload)
    if (res?.code === 200 && res.data) {
      const preservedAlert = selectedPatient.value?.infection_alert ?? null
      const merged = { ...res.data, infection_alert: preservedAlert }
      selectedPatient.value = merged
      candidatePatients.value = candidatePatients.value.map((p: any) =>
        p.id === patientId ? { ...p, ...res.data } : p
      )
      matchedCandidates.value = matchedCandidates.value.map((p: any) =>
        p.id === patientId ? { ...p, ...res.data } : p
      )
      emergencyProfileDialogVisible.value = false
      ElMessage.success('急救健康档案已保存并记录您的最新编辑身份')
    }
  } catch (err: any) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(err?.message || '保存急救健康档案失败')
    }
  } finally {
    savingEmergencyProfile.value = false
  }
}

// 密钥核验验证码状态
const keyUnlockCaptchaImg = ref('')
const keyUnlockForm = ref({
  medicalKey: '',
  days: 7,
  captchaAnswer: '',
  captchaToken: '',
})

async function fetchKeyUnlockCaptcha() {
  try {
    const res: any = await getCaptchaApi()
    if (res?.data) {
      keyUnlockCaptchaImg.value = res.data.captcha_img
      keyUnlockForm.value.captchaToken = res.data.captcha_token
      keyUnlockForm.value.captchaAnswer = ''
    }
  } catch (err) {
    console.error('获取验证码失败', err)
  }
}

const emergencyForm = ref({
  emergencyReason: '',
  description: '',
  doctorConfirmed: false,
})

function resetAllConsentForm() {
  allConsentForm.value = {
    purpose: '急危重症抢救辅助诊疗，需核验既往全量就诊与药物史',
    days: 7,
  }
}

function resetBatchConsentForm() {
  batchConsentForm.value = {
    purpose: '临床多学科急危重症跨院会诊，调阅选定专科病史',
    days: 7,
  }
}

function resetKeyUnlockForm() {
  keyUnlockForm.value = {
    medicalKey: '',
    days: 7,
    captchaAnswer: '',
    captchaToken: '',
  }
}

function resetEmergencyForm() {
  emergencyForm.value = {
    emergencyReason: '',
    description: '',
    doctorConfirmed: false,
  }
}

const hospitalDirectory = useHospitalDirectoryStore()

// 医院与科室字典统一复用全局 useHospitalDirectoryStore 与后端科室接口，避免硬编码示例名称
const hospitals = computed<Record<number, string>>(() => {
  const map: Record<number, string> = {}
  for (const h of hospitalDirectory.hospitals) {
    if (h?.id && h?.name) map[h.id] = h.name
  }
  return map
})

const departments = ref<Record<number, string>>({})

async function loadOrgDictionaries() {
  try {
    const [, deptRes] = await Promise.allSettled([
      hospitalDirectory.ensureLoaded(),
      listDepartmentsApi(),
    ])
    if (deptRes.status === 'fulfilled' && deptRes.value?.code === 200 && Array.isArray(deptRes.value.data)) {
      const next: Record<number, string> = {}
      for (const d of deptRes.value.data) {
        if (d?.id && d?.name) next[d.id] = d.name
      }
      departments.value = next
    }
  } catch {}
}

const bloodTypeState = computed(() => resolveBloodTypeState(selectedPatient.value?.blood_type))
const allergyState = computed(() => resolveAllergyState(selectedPatient.value))
const activeRecordMeta = computed(() => resolveRecordDisplayMeta(activeRecord.value))
const loadingDetail = ref(false)
let detailReqSeq = 0

// 计算属性：已授权 / 未授权统计
const authorizedCount = computed(() => {
  return patientRecords.value.filter(r => r.has_access).length
})

const unauthorizedCount = computed(() => {
  return patientRecords.value.filter(r => !r.has_access).length
})

const localCount = computed(() => {
  return patientRecords.value.filter(r => r.hospital_id === auth.user?.hospital_id).length
})

// 计算属性：选中的未授权病历
const selectedUnauthorizedRows = computed(() => {
  return selectedRecordRows.value.filter(r => !r.has_access)
})

// 计算属性：过滤后的病历
const filteredPatientRecords = computed(() => {
  return patientRecords.value.filter(r => {
    // 1. 状态分类过滤
    if (recordFilter.value === 'AUTHORIZED' && !r.has_access) return false
    if (recordFilter.value === 'UNAUTHORIZED' && r.has_access) return false
    if (recordFilter.value === 'LOCAL' && r.hospital_id !== auth.user?.hospital_id) return false

    // 2. 文本搜索过滤
    if (recordSearchText.value.trim()) {
      const q = recordSearchText.value.trim().toLowerCase()
      const no = (r.record_no || '').toLowerCase()
      const diag = (r.diagnosis || '').toLowerCase()
      const hosp = (r.hospital_name || getHospitalName(r.hospital_id) || '').toLowerCase()
      const dept = (r.department_name || getDepartmentName(r.department_id) || '').toLowerCase()
      const sym = (r.symptoms || '').toLowerCase()
      if (!no.includes(q) && !diag.includes(q) && !hosp.includes(q) && !dept.includes(q) && !sym.includes(q)) {
        return false
      }
    }
    return true
  })
})

const pagedPatientRecords = computed(() => {
  const start = (recordCurrentPage.value - 1) * recordPageSize.value
  return filteredPatientRecords.value.slice(start, start + recordPageSize.value)
})

watch([recordFilter, recordSearchText], () => {
  recordCurrentPage.value = 1
})

function getHospitalName(id: number) {
  return hospitals.value[id] || `医疗机构 #${id}`
}

function getDepartmentName(id: number) {
  return departments.value[id] || `临床科室 #${id}`
}

function formatDate(dtStr: string) {
  if (!dtStr) return '-'
  try {
    const d = new Date(dtStr)
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
  } catch {
    return dtStr
  }
}

function isRecordSelectable(_row: any) {
  return true
}

function handleSelectionChange(selection: any[]) {
  selectedRecordRows.value = selection
}

function clearSelection() {
  if (recordsTableRef.value) {
    recordsTableRef.value.clearSelection()
  }
  selectedRecordRows.value = []
}

async function copyText(text: string, label: string) {
  if (!text) return
  // 使用共享 HTTP 降级复制工具，且不在 Toast 中回显完整敏感明文（防诊室肩窥）
  const ok = await copyTextToClipboard(text)
  if (ok) {
    ElMessage.success(`已复制${label}到剪贴板`)
  } else {
    ElMessage.warning(`浏览器暂不支持自动复制，请手动复制${label}`)
  }
}

// 检索所有候选患者
async function fetchCandidatePatients() {
  try {
    const res: any = await listPatientsApi({ keyword: '' })
    const list = res.data || []
    candidatePatients.value = list
    // 如果路由带有 query 参数如 id_card 或 patient_id，则自动选中
    const qIdCard = route.query.id_card as string
    const qPatId = route.query.patient_id ? Number(route.query.patient_id) : 0
    if (qPatId) {
      const match = list.find((p: any) => p.id === qPatId)
      if (match) selectPatient(match)
    } else if (qIdCard) {
      const match = list.find((p: any) => p.id_card === qIdCard)
      if (match) selectPatient(match)
    } else if (list.length > 0 && !selectedPatient.value) {
      selectPatient(list[0])
    }
  } catch (err) {
    console.error('获取患者列表异常', err)
  }
}

// 根据关键字搜索患者（多结果时要求医生显式核对消歧，严禁静默加载第 1 条）
async function handleSearch() {
  if (!searchKeyword.value.trim()) {
    matchedCandidates.value = []
    fetchCandidatePatients()
    return
  }
  searching.value = true
  try {
    const res: any = await listPatientsApi({ keyword: searchKeyword.value.trim() })
    const list = res.data || []
    if (list.length === 1) {
      matchedCandidates.value = []
      selectPatient(list[0])
      ElMessage.success(`已精准定位到患者「${list[0].real_name}」`)
    } else if (list.length > 1) {
      matchedCandidates.value = list
      ElMessage.warning(`检索到 ${list.length} 位相似患者，请在上方列表核对身份证号后确认选定`)
    } else {
      matchedCandidates.value = []
      ElMessage.warning('未检索到匹配的患者，请核对姓名或身份证号')
    }
  } catch (err) {
    if (!isErrorToastShown(err)) {
      ElMessage.error('检索患者服务异常')
    }
  } finally {
    searching.value = false
  }
}

// 选中目标患者
async function selectPatient(patient: any) {
  selectedPatient.value = { ...patient, infection_alert: null }
  recordCurrentPage.value = 1
  clearSelection()
  await Promise.all([
    fetchPatientRecords(patient.id),
    fetchPatientInfectionAlert(patient.id),
  ])
}

// 实时拉取跨院传染病职业暴露预警（含序号防竞态覆盖，禁止快速切人串扰）
async function fetchPatientInfectionAlert(patientId: number) {
  const seq = ++infectionReqSeq
  infectionAlertLoading.value = true
  infectionAlertError.value = false
  try {
    const res = await getPatientInfectionRisksApi(patientId)
    if (seq !== infectionReqSeq || isUnmounted || selectedPatient.value?.id !== patientId) {
      return
    }
    const payload = res?.data ?? null
    if (!payload || typeof payload.has_risk !== 'boolean') {
      infectionAlertError.value = true
      selectedPatient.value = { ...selectedPatient.value, infection_alert: null }
      return
    }
    selectedPatient.value = { ...selectedPatient.value, infection_alert: payload }
  } catch {
    if (seq !== infectionReqSeq || isUnmounted || selectedPatient.value?.id !== patientId) {
      return
    }
    infectionAlertError.value = true
    selectedPatient.value = { ...selectedPatient.value, infection_alert: null }
  } finally {
    if (seq === infectionReqSeq && !isUnmounted) {
      infectionAlertLoading.value = false
    }
  }
}

// 获取患者全量历史病历档案（分页循环拉取，彻底消除 page_size=15 静默截断问题；具备请求序号与 AbortController 防竞态覆盖）
async function fetchPatientRecords(patientId: number) {
  if (recordsAbortController) {
    recordsAbortController.abort()
    recordsAbortController = null
  }
  const controller = new AbortController()
  recordsAbortController = controller
  const seq = ++recordsFetchSeq

  loadingRecords.value = true
  try {
    const pageSize = 100
    const allRecords: any[] = []
    for (let page = 1; page <= 10; page++) {
      if (seq !== recordsFetchSeq || isUnmounted || selectedPatient.value?.id !== patientId) {
        return
      }
      const res = (await listRecordsApi(
        { patient_id: patientId, page, page_size: pageSize },
        { signal: controller.signal }
      )) as TimelineRecordApiResponse
      if (seq !== recordsFetchSeq || isUnmounted || selectedPatient.value?.id !== patientId) {
        return
      }
      const batch = unwrapTimelineRecordsResponse(res)
      allRecords.push(...batch)
      if (batch.length < pageSize) {
        break
      }
    }
    if (seq === recordsFetchSeq && !isUnmounted && selectedPatient.value?.id === patientId) {
      patientRecords.value = allRecords
    }
  } catch (err) {
    if (
      axios.isCancel(err) ||
      (err as { code?: string; name?: string })?.code === 'ERR_CANCELED' ||
      (err as { name?: string })?.name === 'CanceledError'
    ) {
      return
    }
    if (seq !== recordsFetchSeq || isUnmounted) {
      return
    }
    if (!err || !(err as { __toastShown?: boolean }).__toastShown) {
      ElMessage.error('获取患者病历清单失败')
    }
  } finally {
    if (seq === recordsFetchSeq && !isUnmounted) {
      loadingRecords.value = false
    }
    if (recordsAbortController === controller) {
      recordsAbortController = null
    }
  }
}

function refreshPatientRecords() {
  if (selectedPatient.value) {
    void fetchPatientRecords(selectedPatient.value.id)
    void fetchPatientInfectionAlert(selectedPatient.value.id)
  }
}

function returnToSearchView() {
  currentView.value = 'SEARCH'
  workspaceTabs.deactivateSubTabs(PATIENT_SEARCH_ROUTE_KEY)
}

// 查看病历详情：强制走 GET /api/v1/medical-records/:id 实时链上防篡改验真、补全 files 并触发 ACCESS_EVALUATE 审计
async function viewRecordDetail(record: any) {
  if (!record?.id) return
  const seq = ++detailReqSeq
  activeRecord.value = record
  currentView.value = 'DETAIL'
  loadingDetail.value = true
  try {
    const res: any = await getRecordDetailApi(record.id)
    if (seq !== detailReqSeq || isUnmounted) return
    if (res?.code === 200 && res?.data) {
      const merged = {
        ...record,
        ...res.data,
        access_type: res.data.access_type || record.access_type,
      }
      activeRecord.value = merged
      const tabId = `ps_detail_${record.id}`
      openedRecordSnapshots.set(tabId, merged)
      const pName = selectedPatient.value?.real_name || merged.patient_name || `患者#${merged.patient_id || ''}`
      workspaceTabs.openSubTab({
        id: tabId,
        routeKey: PATIENT_SEARCH_ROUTE_KEY,
        kind: 'EMERGENCY_DETAIL',
        title: `急救病历 · ${pName}`,
        tooltip: `急救全景病历 · ${pName} (${merged.record_no || ''})`,
        onActivate: () => {
          const snap = openedRecordSnapshots.get(tabId)
          if (snap) activeRecord.value = snap
          currentView.value = 'DETAIL'
        },
        onClose: () => {
          openedRecordSnapshots.delete(tabId)
          if (activeRecord.value?.id === record.id) {
            currentView.value = 'SEARCH'
          }
        },
      })
    } else {
      currentView.value = 'SEARCH'
      ElMessage.error(res?.message || '获取实时核验病历详情失败')
    }
  } catch (err: any) {
    if (seq !== detailReqSeq || isUnmounted) return
    currentView.value = 'SEARCH'
    if (!isErrorToastShown(err)) {
      ElMessage.error(err?.message || '病历详情权限核验失败，无法展示')
    }
  } finally {
    if (seq === detailReqSeq && !isUnmounted) {
      loadingDetail.value = false
    }
  }
}

// 单份申请
function openSingleConsentDialog(record: any) {
  selectedRecordRows.value = [record]
  batchConsentDialogVisible.value = true
}

// 打开一键申请所有权限弹窗
function openAllConsentDialog() {
  if (!selectedPatient.value) return
  allConsentDialogVisible.value = true
}

// 提交一键申请全部权限
async function submitAllConsent() {
  if (!selectedPatient.value) return
  submittingConsent.value = true
  try {
    const res: any = await applyConsentRequestApi({
      patient_id: selectedPatient.value.id,
      purpose: allConsentForm.value.purpose || '急救抢救与综合会诊',
      days: allConsentForm.value.days || 7,
      scope_type: 'ALL',
    })
    ElMessage.success(res.message || '已成功发起全量病历知情调阅申请，已即时推送至患者手机端！')
    allConsentDialogVisible.value = false
    refreshPatientRecords()
  } catch (err: any) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(err?.message || '提交全量调阅申请失败')
    }
  } finally {
    submittingConsent.value = false
  }
}

// 打开分批申请弹窗
function openBatchConsentDialog() {
  if (selectedUnauthorizedRows.value.length === 0) {
    ElMessage.warning('请先在下方病历表格中勾选需要申请调阅的未授权病历')
    return
  }
  batchConsentDialogVisible.value = true
}

// 提交分批申请
async function submitBatchConsent() {
  if (!selectedPatient.value || selectedUnauthorizedRows.value.length === 0) return
  submittingConsent.value = true
  try {
    const recIds = selectedUnauthorizedRows.value.map(r => r.id)
    const res: any = await batchConsentRequestApi({
      patient_id: selectedPatient.value.id,
      record_ids: recIds,
      purpose: batchConsentForm.value.purpose || '跨院多学科联合会诊调阅',
      days: batchConsentForm.value.days || 7,
    })
    ElMessage.success(res.message || `已成功提交 ${recIds.length} 份病历的批量知情同意申请！`)
    batchConsentDialogVisible.value = false
    clearSelection()
    refreshPatientRecords()
  } catch (err: any) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(err?.message || '批量知情申请失败')
    }
  } finally {
    submittingConsent.value = false
  }
}

// 打开现场密钥解锁弹窗
function openKeyUnlockDialog() {
  if (!selectedPatient.value) return
  keyUnlockForm.value.medicalKey = ''
  fetchKeyUnlockCaptcha()
  keyUnlockDialogVisible.value = true
}

// 提交现场密钥解锁
async function submitKeyUnlock() {
  if (!selectedPatient.value || !keyUnlockForm.value.medicalKey.trim()) {
    ElMessage.warning('请输入患者提供的现场调阅密钥')
    return
  }
  if (!keyUnlockForm.value.captchaAnswer.trim()) {
    ElMessage.warning('请输入安全计算验证码以防密钥爆破')
    return
  }
  submittingKey.value = true
  try {
    const res: any = await unlockPatientKeyApi({
      patient_id: selectedPatient.value.id,
      medical_key: keyUnlockForm.value.medicalKey.trim(),
      captcha_answer: keyUnlockForm.value.captchaAnswer.trim(),
      captcha_token: keyUnlockForm.value.captchaToken,
      purpose: '门诊床旁现场患者出示密钥核验放行',
      days: keyUnlockForm.value.days || 7,
    })
    ElMessage.success(res.message || '患者现场密钥核验成功！已即时解密放行全量病历档案，存证已固化上链！')
    keyUnlockDialogVisible.value = false
    refreshPatientRecords()
  } catch (err: any) {
    fetchKeyUnlockCaptcha()
    if (!isErrorToastShown(err)) {
      ElMessage.error(err?.response?.data?.message || err?.message || '密钥或验证码校验失败，请核对后重试')
    }
  } finally {
    submittingKey.value = false
  }
}

// 打开急救破窗弹窗
function openEmergencyBreakGlassDialog() {
  if (!selectedPatient.value) return
  emergencyForm.value = {
    emergencyReason: 'CRITICAL',
    description: '',
    doctorConfirmed: false,
  }
  emergencyDialogVisible.value = true
}

function persistEmergencyAdoptedAiToDraft(patch: {
  soap?: { subjective?: string; s?: string; objective?: string; o?: string; assessment?: string; a?: string; plan?: string; p?: string }
  treatment?: string
}) {
  try {
    const uid = auth.user?.id
    const scopedKey = uid ? `medtrust_encounter_draft_${uid}` : 'medtrust_encounter_draft'
    const raw = sessionStorage.getItem(scopedKey) || sessionStorage.getItem('medtrust_encounter_draft')
    if (!raw || !selectedPatient.value?.id) return false
    const draft = JSON.parse(raw) as Record<string, any>
    if (!draft || draft.selectedPatientInfo?.id !== selectedPatient.value.id) return false
    draft.initForm = draft.initForm || {}
    draft.directForm = draft.directForm || {}
    if (patch.soap) {
      const s = patch.soap.subjective || patch.soap.s || ''
      const o = patch.soap.objective || patch.soap.o || ''
      const a = patch.soap.assessment || patch.soap.a || ''
      const p = patch.soap.plan || patch.soap.p || ''
      if (s) draft.initForm.chief_complaint = s
      if (o) draft.initForm.diagnostic_basis = o
      if (a) {
        if (draft.encounterMode === 'DIRECT') draft.directForm.diagnosis = a
        else draft.initForm.initial_diagnosis = a
      }
      if (p) draft.directForm.treatment_plan = p
    }
    if (patch.treatment) {
      const cur = String(draft.directForm.treatment_plan || '').trim()
      draft.directForm.treatment_plan = cur && !cur.includes(patch.treatment) ? `${cur}\n${patch.treatment}` : (cur || patch.treatment)
    }
    draft.timestamp = Date.now()
    sessionStorage.setItem(scopedKey, JSON.stringify(draft))
    return true
  } catch {
    return false
  }
}

function handleAdoptEmergencySOAP(soap: { subjective?: string; s?: string; objective?: string; o?: string; assessment?: string; a?: string; plan?: string; p?: string }) {
  if (!soap) return
  const saved = persistEmergencyAdoptedAiToDraft({ soap })
  const text = `【S】${soap.subjective || soap.s || ''}\n【O】${soap.objective || soap.o || ''}\n【A】${soap.assessment || soap.a || ''}\n【P】${soap.plan || soap.p || ''}`
  try { sessionStorage.setItem('medtrust_ai_adopted_soap', text) } catch {}
  ElMessage.success(saved ? '已将跨院 SOAP 摘要回填至当前患者接诊草稿' : '已暂存跨院 SOAP 摘要供接诊参考')
}

function handleAdoptEmergencyTreatment(plan: unknown) {
  const text = typeof plan === 'string'
    ? plan.trim()
    : (plan && typeof plan === 'object'
        ? String((plan as Record<string, unknown>).plan || (plan as Record<string, unknown>).treatment_plan || (plan as Record<string, unknown>).summary || JSON.stringify(plan)).trim()
        : '')
  if (!text) return
  const saved = persistEmergencyAdoptedAiToDraft({ treatment: text })
  try { sessionStorage.setItem('medtrust_ai_adopted_treatment', text) } catch {}
  ElMessage.success(saved ? '已将既往处置方案写入当前患者接诊草稿' : '已暂存既往处置方案供接诊参考')
}

// 提交急救破窗绿色通道
async function submitEmergencyAccess() {
  if (!selectedPatient.value) return
  if (!emergencyForm.value.emergencyReason) {
    ElMessage.warning('请先选择急危重症抢救原因分类')
    return
  }
  if (emergencyForm.value.description.trim().length < 15) {
    ElMessage.warning('请详细填写至少 15 个字的抢救指征与调阅依据')
    return
  }
  if (!emergencyForm.value.doctorConfirmed) {
    ElMessage.warning('请先勾选主管医生知情法律责任声明')
    return
  }
  submittingEmergency.value = true
  try {
    const res: any = await breakGlassEmergencyBatchApi({
      patient_id: selectedPatient.value.id,
      emergency_reason: emergencyForm.value.emergencyReason,
      description: emergencyForm.value.description,
      doctor_confirmed: true,
    })
    ElMessage.success(res.message || '急救绿色通道已激活！已成功为该患者解除全量密文保护，存证实时广播至 Fabric 联盟链！')
    emergencyDialogVisible.value = false
    refreshPatientRecords()
  } catch (err: any) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(err?.message || '急救绿色通道破窗失败')
    }
  } finally {
    submittingEmergency.value = false
  }
}

onMounted(() => {
  handleResize()
  window.addEventListener('resize', handleResize)
  unregisterBaseHandler = workspaceTabs.registerBaseListHandler(PATIENT_SEARCH_ROUTE_KEY, () => {
    currentView.value = 'SEARCH'
  })
  void loadOrgDictionaries()
  fetchCandidatePatients()
})

onActivated(() => {
  isViewActive.value = true
  const qPatId = route.query.patient_id ? Number(route.query.patient_id) : 0
  const qIdCard = route.query.id_card as string | undefined
  if (qPatId && selectedPatient.value?.id !== qPatId) {
    workspaceTabs.deactivateSubTabs(PATIENT_SEARCH_ROUTE_KEY)
    currentView.value = 'SEARCH'
    const match = candidatePatients.value.find((p: any) => p.id === qPatId)
    if (match) {
      void selectPatient(match)
      return
    }
    void fetchCandidatePatients()
    return
  }
  if (qIdCard && selectedPatient.value?.id_card !== qIdCard) {
    workspaceTabs.deactivateSubTabs(PATIENT_SEARCH_ROUTE_KEY)
    currentView.value = 'SEARCH'
    const match = candidatePatients.value.find((p: any) => p.id_card === qIdCard)
    if (match) {
      void selectPatient(match)
      return
    }
    void fetchCandidatePatients()
    return
  }
  const activeId = workspaceTabs.getActiveSubTabId(PATIENT_SEARCH_ROUTE_KEY)
  if (activeId) {
    const snap = openedRecordSnapshots.get(activeId)
    if (snap) {
      activeRecord.value = snap
      currentView.value = 'DETAIL'
      return
    }
  }
  currentView.value = 'SEARCH'
})

onDeactivated(() => {
  isViewActive.value = false
})

onUnmounted(() => {
  isUnmounted = true
  recordsFetchSeq += 1
  infectionReqSeq += 1
  if (recordsAbortController) {
    recordsAbortController.abort()
    recordsAbortController = null
  }
  unregisterBaseHandler?.()
  unregisterBaseHandler = null
  workspaceTabs.clearRouteSubTabs(PATIENT_SEARCH_ROUTE_KEY)
  openedRecordSnapshots.clear()
  window.removeEventListener('resize', handleResize)
})
</script>

<style scoped src="./PatientEmergencySearchView.css"></style>

<style>
/* 破窗弹窗全局渗透样式，确保 append-to-body 传送门下类名与复选框换行 100% 生效 */
.break-glass-dialog .el-dialog__body {
  padding: 20px 24px !important;
  overflow-x: hidden !important;
}

.break-glass-dialog .emergency-reason-group {
  display: grid !important;
  grid-template-columns: repeat(2, 1fr) !important;
  gap: 10px !important;
  width: 100% !important;
}

.break-glass-dialog .emergency-reason-group .el-radio-button {
  width: 100% !important;
  margin: 0 !important;
}

.break-glass-dialog .emergency-reason-group .el-radio-button__inner {
  width: 100% !important;
  border: 1px solid #dcdfe6 !important;
  border-radius: 6px !important;
  box-shadow: none !important;
  padding: 10px 12px !important;
  font-size: 13px !important;
  text-align: center !important;
  transition: color 0.18s ease, border-color 0.18s ease, background-color 0.18s ease !important;
  white-space: nowrap !important;
  overflow: hidden !important;
  text-overflow: ellipsis !important;
  display: block !important;
}

.break-glass-dialog .emergency-reason-group .el-radio-button__inner:hover {
  color: #0284c7 !important;
  border-color: #38bdf8 !important;
}

.break-glass-dialog .emergency-reason-group .el-radio-button__original-radio:checked + .el-radio-button__inner {
  background-color: #0284c7 !important;
  border-color: #0284c7 !important;
  color: #ffffff !important;
  font-weight: 600 !important;
  box-shadow: 0 2px 4px rgba(2, 132, 199, 0.25) !important;
}

.break-glass-dialog .legal-disclaimer-box {
  background: #f8fafc !important;
  border: 1px solid #e2e8f0 !important;
  padding: 12px 14px !important;
  border-radius: 8px !important;
  margin-top: 14px !important;
  box-sizing: border-box !important;
  width: 100% !important;
}

.break-glass-dialog .legal-disclaimer-box .el-checkbox {
  display: flex !important;
  align-items: flex-start !important;
  height: auto !important;
  white-space: normal !important;
  width: 100% !important;
  margin-right: 0 !important;
}

.break-glass-dialog .legal-disclaimer-box .el-checkbox__input {
  margin-top: 3px !important;
  flex-shrink: 0 !important;
}

.break-glass-dialog .legal-disclaimer-box .el-checkbox__inner {
  border-color: #64748b !important;
  border-width: 1.5px !important;
}

.break-glass-dialog .legal-disclaimer-box .el-checkbox__label {
  white-space: normal !important;
  word-break: break-all !important;
  overflow-wrap: break-word !important;
  line-height: 1.6 !important;
  padding-left: 8px !important;
  font-size: 13px !important;
  color: #334155 !important;
  flex: 1 !important;
}

.break-glass-dialog .disclaimer-text {
  font-size: 13px !important;
  color: #334155 !important;
  line-height: 1.6 !important;
  white-space: normal !important;
  word-break: break-all !important;
  overflow-wrap: break-word !important;
  display: inline-block !important;
}

.break-glass-dialog .dialog-footer-actions {
  display: flex !important;
  justify-content: flex-end !important;
  gap: 12px !important;
  width: 100% !important;
}
</style>
