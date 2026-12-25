<template>
  <div class="personal-container">
    <!-- Hero 渐变横幅 -->
    <div class="hero-header">
      <div class="header-left">
        <div class="header-icon-ring">
          <el-icon><User /></el-icon>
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

    <!-- 强制改密引导提示横幅（首次登录/临时密码/管理员重置密码） -->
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

    <!-- 所属医疗机构停用警示横幅 (ADM-04) -->
    <el-alert
      v-if="auth.user?.hospital_status === 0"
      type="error"
      show-icon
      :closable="false"
      style="margin-bottom: 16px;"
      :title="`您所属医疗机构（${auth.user?.hospital_name || '当前机构'}）已被管理员停用，当前仅可查看个人档案，临床接诊、检查回传与病历调阅已暂停`"
    />

    <!-- 个人资料主卡片 -->
    <div class="profile-card" v-loading="loading">
      <!-- 1. 顶部身份横幅 -->
      <div class="profile-hero-section">
        <!-- 头像区 -->
        <div
          class="avatar-col"
          role="button"
          tabindex="0"
          aria-label="更换个人自定义头像"
          @click="openAvatarDialog"
          @keydown.enter.space.prevent="openAvatarDialog"
          title="点击更换个人自定义头像"
        >
          <div class="user-avatar-circle" :style="{ background: auth.user?.avatar ? '#ffffff' : avatarGradient }">
            <img v-if="auth.user?.avatar" :src="auth.user.avatar" class="user-avatar-img" alt="用户头像" />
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

        <!-- 核心身份信息区 -->
        <div class="identity-col">
          <div class="identity-name-row">
            <h2 class="user-title-name">{{ auth.user?.real_name || '未填写真实姓名' }}</h2>
            <el-tag size="default" :type="getRoleTagType(auth.user?.role)" effect="dark" class="role-badge">
              {{ getRoleName(auth.user?.role) }}
            </el-tag>
            <el-tag
              size="small"
              :type="auth.user?.status === 'NORMAL' ? 'success' : (auth.user?.status === 'RESTRICTED' ? 'danger' : 'info')"
              effect="light"
              class="status-tag"
            >
              <span class="status-dot" :class="{ 'dot-danger': auth.user?.status !== 'NORMAL' }"></span>
              {{ auth.user?.status === 'NORMAL' ? '正常在网' : (auth.user?.status === 'RESTRICTED' ? '跨院受限' : '账号已停用') }}
            </el-tag>
          </div>

          <div class="identity-sub-row">
            <span class="identity-chip">
              <span class="chip-label">登录账号:</span>
              <span class="chip-val font-mono">@{{ auth.user?.username || '—' }}</span>
            </span>
            <span class="identity-chip">
              <span class="chip-label">电子工号/档案号:</span>
              <code class="emp-code">{{ auth.user?.user_no || '—' }}</code>
            </span>
            <span v-if="auth.user?.hospital_name" class="identity-chip">
              <span class="chip-label">归属机构:</span>
              <span class="chip-val">{{ auth.user?.hospital_name }}</span>
            </span>
          </div>

          <!-- 资质与科室标签栏（患者显示身份，医护/监管/管理显示专业科室） -->
          <div class="dept-bar">
            <span class="dept-label">{{ auth.user?.role === 'patient' ? '档案身份:' : '资质/专业科室:' }}</span>
            <div class="dept-pill">
              <span class="dept-name">{{ auth.user?.role === 'patient' ? '个人电子健康档案持有者' : (auth.user?.department_name || '综合业务管理') }}</span>
              <el-tag size="small" type="info" effect="plain" class="title-tag">
                {{ auth.user?.title || (auth.user?.role === 'patient' ? '实名电子就诊人' : '医疗业务人员') }}
              </el-tag>
            </div>
          </div>
        </div>

        <!-- 右侧操作按钮组 -->
        <div class="actions-col">
          <el-button type="primary" :icon="Edit" class="btn-action-primary" @click="openEditDialog">
            编辑个人信息
          </el-button>
          <el-button v-if="auth.user?.role === 'patient'" type="success" :icon="Key" class="btn-action-primary" @click="openMedicalKeyDialog">
            修改病历调阅密钥
          </el-button>
          <el-button type="warning" plain :icon="Lock" class="btn-action-secondary" @click="openPassDialog">
            修改登录密码
          </el-button>
        </div>
      </div>

      <el-divider class="profile-divider" />

      <!-- 2. 双栏多维结构化资料卡片 -->
      <div class="info-blocks-grid">
        <!-- 卡片 1: 机构与身份资质（按角色区分文案） -->
        <div class="info-block-card">
          <div class="block-card-header">
            <span class="block-title">{{ roleCopy.cardTitle }}</span>
          </div>
          <div class="block-card-body">
            <div v-if="auth.user?.role !== 'patient'" class="field-item">
              <span class="field-label">{{ roleCopy.orgLabel }}</span>
              <div class="field-val font-bold">
                {{ auth.user?.hospital_name || '跨医疗机构统一联合网络' }}
              </div>
            </div>

            <div v-if="auth.user?.role !== 'patient'" class="field-item">
              <span class="field-label">{{ roleCopy.deptLabel }}</span>
              <div class="field-val">
                <el-tag size="small" type="primary" effect="plain">
                  {{ auth.user?.department_name || '综合业务管理中心' }}
                </el-tag>
              </div>
            </div>

            <div class="field-item">
              <span class="field-label">系统安全角色</span>
              <div class="field-val">
                <el-tag size="default" :type="getRoleTagType(auth.user?.role)" effect="light">
                  {{ getRoleName(auth.user?.role) }}
                </el-tag>
              </div>
            </div>

            <div class="field-item">
              <span class="field-label">{{ auth.user?.role === 'patient' ? '建档身份' : '临床职称 / 身份' }}</span>
              <div class="field-val font-bold">
                {{ auth.user?.title || (auth.user?.role === 'patient' ? '实名制就诊人 (持身份证建档)' : '系统工作人员') }}
              </div>
            </div>

            <div v-if="(auth.user?.role === 'doctor' || auth.user?.role === 'technician') && auth.user?.hospital_id" class="field-item">
              <span class="field-label">联盟链节点 MSP</span>
              <div class="field-val font-mono text-muted text-xs">
                Org{{ auth.user.hospital_id }}MSP
              </div>
            </div>
          </div>
        </div>

        <!-- 卡片 2: 身份认证与安全资料 -->
        <div class="info-block-card">
          <div class="block-card-header">
            <span class="block-title">身份认证与跨院防重名索引</span>
            <el-button
              v-if="auth.user?.id_card || auth.user?.phone"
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
                  v-if="auth.user?.id_card"
                  link
                  type="primary"
                  size="small"
                  :icon="CopyDocument"
                  @click="copyText(auth.user?.id_card, '身份证号')"
                  title="复制身份证号"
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
                  v-if="auth.user?.phone"
                  link
                  type="primary"
                  size="small"
                  :icon="CopyDocument"
                  @click="copyText(auth.user?.phone, '手机号')"
                  title="复制手机号"
                />
              </div>
            </div>

            <div v-if="auth.user?.role === 'patient'" class="field-item">
              <span class="field-label">跨院病历调阅专属密钥</span>
              <div class="field-val contact-val">
                <span class="font-mono font-bold" style="color: #64748b">
                  {{ auth.user?.has_medical_key ? '已开启加密保护（未保存明文）' : '尚未设置（建议立即设置 6 位专属密钥）' }}
                </span>
                <el-button
                  v-if="!auth.user?.has_medical_key"
                  type="success"
                  link
                  size="small"
                  @click="openMedicalKeyDialog"
                >
                  立即设置
                </el-button>
              </div>
            </div>

            <div class="field-item">
              <span class="field-label">跨院防重名索引</span>
              <div class="field-val">
                <el-tag size="small" :type="auth.user?.id_card ? 'success' : 'warning'" effect="plain">
                  {{ auth.user?.id_card ? '已开启跨机构精准唯一匹配' : '待补录身份证号' }}
                </el-tag>
              </div>
            </div>

            <div v-if="auth.user?.role === 'patient'" class="field-item">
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

    <!-- 账号执业权限与安全合规状态条（基于当前登录会话真实上下文） -->
    <div class="stats-section">
      <div class="account-security-strip">
        <div class="security-strip-item">
          <span class="strip-label">当前安全角色</span>
          <span class="strip-value">{{ getRoleName(auth.user?.role) }}</span>
        </div>
        <div class="security-strip-divider"></div>
        <div class="security-strip-item">
          <span class="strip-label">{{ roleCopy.stripOrgLabel }}</span>
          <span class="strip-value">
            {{ auth.user?.hospital_name || '医联体可信共享网络' }} · {{ auth.user?.department_name || (auth.user?.role === 'patient' ? '实名就诊档案' : '综合业务管理') }}
          </span>
        </div>
        <div class="security-strip-divider"></div>
        <div class="security-strip-item">
          <span class="strip-label">实名防重名索引</span>
          <span class="strip-value font-mono">{{ auth.user?.id_card ? '已绑定身份证主键' : '待补录身份证号' }}</span>
        </div>
        <div class="security-strip-divider"></div>
        <div class="security-strip-item">
          <span class="strip-label">账号监管状态</span>
          <span class="strip-value" :class="auth.user?.status === 'NORMAL' ? 'text-green' : 'text-amber'">
            {{ auth.user?.status === 'NORMAL' ? roleCopy.normalStatusText : '监管受限状态' }}
          </span>
        </div>
      </div>
    </div>

    <!-- 2.2 患者个人急救健康档案（可自行维护；医生核验补充后自动保留最新编辑人身份） -->
    <div v-if="auth.user?.role === 'patient'" class="profile-card" style="margin-top: 18px;">
      <div style="display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 12px; margin-bottom: 14px;">
        <div>
          <h3 style="margin: 0; font-size: 16px; font-weight: 700; color: #0f172a;">个人急救健康档案</h3>
          <p style="margin: 4px 0 0; font-size: 12.5px; color: #64748b;">
            供急诊医生抢救时快速核验血型、过敏史、既往慢病及紧急家属联系方式；保存后自动记录最新编辑人身份
          </p>
        </div>
        <el-button type="primary" :icon="Edit" @click="emergencyProfileDialogVisible = true">
          维护急救档案
        </el-button>
      </div>

      <div
        style="display: flex; align-items: center; flex-wrap: wrap; gap: 8px; padding: 8px 12px; margin-bottom: 14px; border-radius: 8px; background: #f4f9ff; border: 1px solid #dbeafe; font-size: 12.5px; color: #334155;"
      >
        <strong style="color: #1e3a5f;">最近编辑溯源：</strong>
        <template v-if="auth.user?.emergency_profile_editor">
          <el-tag
            size="small"
            :type="auth.user.emergency_profile_editor.role === 'doctor' ? 'primary' : 'success'"
            effect="light"
            disable-transitions
          >
            {{ auth.user.emergency_profile_editor.role === 'doctor' ? '医生核验' : '患者自填' }}
          </el-tag>
          <span>{{ formatEmergencyEditorLabel(auth.user.emergency_profile_editor) }}</span>
          <span v-if="auth.user.emergency_profile_editor.updated_at" style="color: #64748b;">
            · {{ auth.user.emergency_profile_editor.updated_at }}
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
                  :type="normalizeClinicalValue(auth.user?.blood_type) ? 'primary' : 'warning'"
                  effect="plain"
                  disable-transitions
                >
                  {{ normalizeClinicalValue(auth.user?.blood_type) || '未登记（输血前须现场复核）' }}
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
                  {{ patientAllergyState === 'danger' ? auth.user?.allergies : (patientAllergyState === 'safe' ? (auth.user?.allergies || '无已知药物过敏史') : '未登记 · 须核实') }}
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
                {{ normalizeClinicalValue(auth.user?.chronic_diseases) || '暂未登记' }}
              </div>
            </div>
            <div class="field-item">
              <span class="field-label">紧急家属联系人 / 电话</span>
              <div class="field-val">
                {{ normalizeClinicalValue(auth.user?.emergency_contact) || '未登记' }}
                <span v-if="normalizeClinicalValue(auth.user?.emergency_phone)" class="font-mono" style="margin-left: 8px; color: #0369a1;">
                  {{ auth.user?.emergency_phone }}
                </span>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- 2.5 执业/监管账号实名信息变更与离职注销工单卡片 -->
    <div v-if="isGovernedStaff" class="profile-card" style="margin-top: 18px;" v-loading="loadingRequests">
      <div style="display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 12px; margin-bottom: 14px;">
        <div>
          <h3 style="margin: 0; font-size: 16px; font-weight: 700; color: #0f172a;">实名信息变更与离职注销审批工单</h3>
          <p style="margin: 4px 0 0; font-size: 12.5px; color: #64748b;">
            执业医生、医技人员与监管专员修改真实姓名/身份证号或申请离职注销，均须提交工单经系统管理员核验审批后生效
          </p>
        </div>
        <div style="display: flex; gap: 10px;">
          <el-button type="primary" @click="openIdentityReqDialog">
            申请修改实名/身份证
          </el-button>
          <el-button type="danger" plain @click="openResignReqDialog">
            申请离职注销账号
          </el-button>
        </div>
      </div>

      <el-table :data="myAccountRequests" stripe size="small" style="width: 100%" empty-text="暂无实名变更或离职注销申请记录">
        <el-table-column label="工单编号 / 提交时间" width="158">
          <template #default="{ row }">
            <div class="font-mono" style="font-weight: 600; font-size: 12px;">{{ row.request_no }}</div>
            <div class="font-mono text-xs text-muted">{{ formatReqTime(row.created_at) }}</div>
          </template>
        </el-table-column>
        <el-table-column label="申请类型" width="110" align="center">
          <template #default="{ row }">
            <el-tag v-if="row.request_type === 'IDENTITY_UPDATE'" type="primary" size="small" effect="light">
              实名信息变更
            </el-tag>
            <el-tag v-else type="danger" size="small" effect="light">
              离职注销账号
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="变更对比 / 交接说明" min-width="210">
          <template #default="{ row }">
            <template v-if="row.request_type === 'IDENTITY_UPDATE'">
              <div v-if="row.old_real_name !== row.new_real_name" style="font-size: 12.5px;">
                姓名：{{ row.old_real_name || '（空）' }} → <strong>{{ row.new_real_name }}</strong>
              </div>
              <div v-if="row.old_id_card !== row.new_id_card" style="font-size: 12.5px;" class="font-mono">
                身份证：{{ maskLocalIdCard(row.old_id_card) || '未登记' }} → <strong>{{ maskLocalIdCard(row.new_id_card) }}</strong>
              </div>
            </template>
            <template v-else>
              <div style="font-size: 12.5px; color: #475569;">
                {{ row.handover_note ? `交接说明：${row.handover_note}` : '离职注销后历史病历与链上存证永久保留' }}
              </div>
            </template>
          </template>
        </el-table-column>
        <el-table-column prop="reason" label="申请原因" min-width="140" show-overflow-tooltip />
        <el-table-column label="状态" width="84" align="center">
          <template #default="{ row }">
            <el-tag :type="getAccountReqStatusType(row.status)" size="small" effect="dark">
              {{ formatAccountReqStatus(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="审核人 / 意见" min-width="140" show-overflow-tooltip>
          <template #default="{ row }">
            <div v-if="row.reviewer_name" style="font-size: 12px; color: #475569;">{{ row.reviewer_name }}</div>
            <div style="font-size: 12px; color: #64748b;">{{ row.review_comment || '—' }}</div>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="72" align="center">
          <template #default="{ row }">
            <el-button
              v-if="row.status === 'PENDING'"
              type="warning"
              link
              size="small"
              @click="handleCancelMyRequest(row)"
            >
              撤回
            </el-button>
            <span v-else class="text-xs text-muted">—</span>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <!-- 2.6 提交实名信息变更工单弹窗 -->
    <el-dialog
      v-model="identityReqVisible"
      title="提交实名信息变更申请"
      width="520px"
      :lock-scroll="false"
      :close-on-click-modal="false"
    >
      <el-alert
        type="info"
        show-icon
        :closable="false"
        style="margin-bottom: 14px;"
        title="提交后将推送至系统管理员核验审批，审核通过前原身份档案保持不变。"
      />
      <el-form :model="identityReqForm" label-position="top">
        <el-form-item label="当前真实姓名">
          <el-input :model-value="auth.user?.real_name || ''" disabled />
        </el-form-item>
        <el-form-item label="新真实姓名（如不修改可保持不变）">
          <el-input v-model="identityReqForm.new_real_name" placeholder="请输入变更后的纯真实姓名（不含职业/职称）" />
        </el-form-item>
        <el-form-item label="新18位居民身份证号（如不修改可保持不变）">
          <el-input v-model="identityReqForm.new_id_card" maxlength="18" placeholder="请输入合法的18位居民身份证号" />
        </el-form-item>
        <el-form-item label="证明材料编号/说明（选填）">
          <el-input v-model="identityReqForm.proof_note" maxlength="255" placeholder="如：户口簿变更页编号、执业证换发单号等" />
        </el-form-item>
        <el-form-item label="变更原因" required>
          <el-input
            v-model="identityReqForm.reason"
            type="textarea"
            :rows="3"
            maxlength="500"
            show-word-limit
            placeholder="请简要说明姓名或身份证号变更原因"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="identityReqVisible = false">取消</el-button>
        <el-button type="primary" :loading="submittingAccountReq" @click="handleSubmitIdentityRequest">
          提交审批工单
        </el-button>
      </template>
    </el-dialog>

    <!-- 2.7 提交离职注销申请弹窗 -->
    <el-dialog
      v-model="resignReqVisible"
      title="申请离职注销账号"
      width="520px"
      :lock-scroll="false"
      :close-on-click-modal="false"
    >
      <el-alert
        type="warning"
        show-icon
        :closable="false"
        style="margin-bottom: 14px;"
        title="重要提示：经管理员核准离职注销后，当前账号将永久归档停用且不可直接恢复；在途跨院患者授权将自动吊销，历史接诊病历与链上存证将依法永久保留。"
      />
      <el-form :model="resignReqForm" label-position="top">
        <el-form-item label="离职注销原因" required>
          <el-input
            v-model="resignReqForm.reason"
            type="textarea"
            :rows="3"
            maxlength="500"
            show-word-limit
            placeholder="如：工作调动离职、退休停执业等"
          />
        </el-form-item>
        <el-form-item label="临床/科室交接说明（选填）">
          <el-input
            v-model="resignReqForm.handover_note"
            type="textarea"
            :rows="2"
            maxlength="500"
            show-word-limit
            placeholder="如：待复诊患者与检查单已交接给同科室李医生"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="resignReqVisible = false">取消</el-button>
        <el-button type="danger" :loading="submittingAccountReq" @click="handleSubmitResignRequest">
          确认提交离职注销申请
        </el-button>
      </template>
    </el-dialog>

    <!-- 3. 编辑个人信息弹窗 (Edit Profile Dialog) -->
    <el-dialog 
      title="编辑个人档案与联系信息" 
      v-model="editVisible" 
      width="540px"
      class="personal-edit-dialog"
      :lock-scroll="false"
      :close-on-click-modal="false"
      @close="editFormRef?.clearValidate()"
    >
      <el-alert
        title="提示：更新手机号或身份证号后，跨机构就诊检索与急救调阅推送将立即同步更新生效。"
        type="info"
        show-icon
        :closable="false"
        class="mb-3"
      />

      <el-form ref="editFormRef" :model="editForm" :rules="editRules" label-position="top" class="edit-form">
        <el-form-item label="真实姓名" prop="real_name" required>
          <el-input
            v-model="editForm.real_name"
            :disabled="isGovernedStaff"
            placeholder="请输入真实姓名（不含职业/职称，如：李建国）"
            :prefix-icon="User"
          />
          <div v-if="isGovernedStaff" class="form-tip">
            执业/监管账号的真实姓名受审批管控，不可直接修改。
            <el-button type="primary" link size="small" @click="jumpToIdentityRequest">提交实名变更工单</el-button>
          </div>
          <div v-else class="form-tip">请填写纯真实姓名，职业角色与专业职称将由系统在资质栏单独展示</div>
        </el-form-item>

        <el-form-item label="18位居民身份证号（跨院防同名混淆精准主键）" prop="id_card" :required="!isGovernedStaff">
          <el-input
            v-model="editForm.id_card"
            :disabled="isGovernedStaff"
            placeholder="请输入18位身份证号"
            :prefix-icon="CreditCard"
            maxlength="18"
          />
          <div v-if="isGovernedStaff" class="form-tip">
            执业/监管账号的居民身份证号受审批管控，如需更正请通过实名变更工单提交审核。
            <el-button type="primary" link size="small" @click="jumpToIdentityRequest">前往申请</el-button>
          </div>
          <div v-else class="form-tip">用于跨医院就诊调阅时精准唯一定位健康档案，杜绝同名混淆</div>
        </el-form-item>

        <el-form-item label="11位手机号码（接收 Break-Glass 抢救知情推送）" prop="phone" required>
          <el-input 
            v-model="editForm.phone" 
            placeholder="请输入11位手机号" 
            :prefix-icon="Iphone"
            maxlength="11" 
          />
          <div class="form-tip">发生紧急破窗调阅时，系统网关将向该手机号发送安全预警</div>
        </el-form-item>

        <el-form-item v-if="auth.user?.role === 'doctor' || auth.user?.role === 'technician' || auth.user?.role === 'admin'" label="专业职称 / 资质级别">
          <el-input
            v-model="editForm.title"
            :disabled="auth.user?.role === 'doctor' || auth.user?.role === 'technician'"
            placeholder="如：主任医师、副主任医师、主治医师、主管检验技师"
          />
          <div v-if="auth.user?.role === 'doctor' || auth.user?.role === 'technician'" class="form-tip">执业/医技职称涉及科室业务资质权限，由医院管理员统一核定，不可自行修改</div>
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="editVisible = false">取 消</el-button>
        <el-button type="primary" :loading="savingProfile" @click="handleSaveProfile">
          保 存 并 同 步 生 效
        </el-button>
      </template>
    </el-dialog>

    <!-- 4. 修改登录密码弹窗 (Change Password Dialog) -->
    <el-dialog 
      title="修改登录密码" 
      v-model="passVisible" 
      width="460px"
      class="personal-pass-dialog"
      :lock-scroll="false"
      :close-on-click-modal="false"
      @close="resetPassForm"
    >
      <el-form :model="passForm" label-position="top">
        <el-form-item label="原登录密码" required>
          <el-input 
            v-model="passForm.old_password" 
            type="password" 
            placeholder="请输入当前正在使用的登录密码" 
            show-password 
            :prefix-icon="Lock"
          />
        </el-form-item>

        <el-form-item label="设置新密码 (≥8位，须含英文字母与数字)" required>
          <el-input 
            v-model="passForm.new_password" 
            type="password" 
            placeholder="请输入至少 8 位且含字母与数字的新密码" 
            show-password 
            :prefix-icon="Lock"
          />
        </el-form-item>

        <el-form-item label="确认新密码" required>
          <el-input 
            v-model="passForm.confirm_password" 
            type="password" 
            placeholder="请再次输入新密码进行确认" 
            show-password 
            :prefix-icon="Lock"
          />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="passVisible = false">取 消</el-button>
        <el-button type="primary" :loading="savingPass" @click="handleSavePassword">
          确 认 更 改 密 码
        </el-button>
      </template>
    </el-dialog>

    <!-- 5. 修改跨院病历调阅专属密钥弹窗 (Change Medical Key Dialog) -->
    <el-dialog 
      title="修改跨院病历调阅专属密钥" 
      v-model="medicalKeyVisible" 
      width="480px"
      class="personal-pass-dialog"
      :lock-scroll="false"
      :close-on-click-modal="false"
      @close="resetMedicalKeyForm"
    >
      <el-alert
        title="关于跨院病历调阅专属密钥"
        type="success"
        show-icon
        :closable="false"
        class="mb-3"
        description="当您在外院就医时，主治医生发起跨院调阅时，您可直接向医生提供此专属密钥或在医生电脑现场输入，即可立即授权解锁您的健康病历，无需在线等待推送审批。"
      />

      <el-form :model="medicalKeyForm" label-position="top">
        <el-form-item label="原调阅密钥（首次设置可留空）">
          <el-input 
            v-model="medicalKeyForm.old_key" 
            type="password" 
            placeholder="请输入当前正在使用的原调阅密钥" 
            show-password 
            :prefix-icon="Key"
          />
        </el-form-item>

        <el-form-item label="设置新专属调阅密钥 (建议 6 位数字或口令)" required>
          <el-input 
            v-model="medicalKeyForm.new_key" 
            type="password" 
            placeholder="请输入新的专属调阅密钥（≥6位）" 
            show-password 
            :prefix-icon="Key"
          />
        </el-form-item>

        <el-form-item label="确认新专属调阅密钥" required>
          <el-input 
            v-model="medicalKeyForm.confirm_key" 
            type="password" 
            placeholder="请再次输入新专属密钥进行确认" 
            show-password 
            :prefix-icon="Key"
          />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="medicalKeyVisible = false">取 消</el-button>
        <el-button type="success" :loading="savingMedicalKey" @click="handleSaveMedicalKey">
          确 认 更 改 专 属 密 钥
        </el-button>
      </template>
    </el-dialog>

    <!-- 6. 更换与自定义个人头像弹窗 (Custom Avatar Dialog) -->
    <el-dialog
      title="自定义个人头像"
      v-model="avatarDialogVisible"
      width="640px"
      class="personal-avatar-dialog"
      :lock-scroll="false"
      :close-on-click-modal="false"
      destroy-on-close
    >
      <div class="avatar-modal-body">
        <el-tabs v-model="avatarActiveTab" class="avatar-tabs">
          <!-- Tab 1: 本地照片上传与调节 -->
          <el-tab-pane label="本地照片上传" name="upload">
            <div class="upload-tab-pane">
              <!-- 未选图片时的拖拽上传区域 -->
              <div
                v-if="!previewAvatarUrl"
                class="avatar-drop-zone"
                @click="triggerFileSelect"
                @dragover.prevent
                @drop.prevent="handleFileDrop"
              >
                <div class="drop-icon-box">
                  <el-icon :size="44" class="upload-cloud-icon"><UploadFilled /></el-icon>
                </div>
                <div class="drop-text-primary">点击或拖拽本地照片至此</div>
                <div class="drop-text-sub">
                  支持 JPG、PNG、WebP、GIF 等格式，单张最大 8MB
                </div>
                <el-button type="primary" plain size="small" class="select-photo-btn">
                  选择本地文件
                </el-button>
              </div>

              <!-- 已选图片时的调节与裁剪预览区域 -->
              <div v-else class="avatar-adjust-wrapper">
                <div class="adjust-preview-row">
                  <!-- 大预览裁切视口 -->
                  <div class="crop-viewport-box">
                    <div class="crop-viewport">
                      <div
                        class="crop-image-inner"
                        :style="{
                          transform: `scale(${avatarZoom / 100}) rotate(${avatarRotate}deg)`,
                        }"
                      >
                        <img :src="previewAvatarUrl" class="crop-source-img" alt="源图预览" />
                      </div>
                      <div class="crop-circle-guide"></div>
                    </div>
                    <div class="crop-guide-text">圆圈内区域即为最终头像呈现效果</div>
                  </div>

                  <!-- 实时多端尺寸预览效果 -->
                  <div class="preview-variants-col">
                    <div class="variant-label">系统多场景实时效果</div>

                    <div class="variant-item">
                      <div class="variant-circle circle-84">
                        <img
                          :src="previewAvatarUrl"
                          :style="{
                            transform: `scale(${avatarZoom / 100}) rotate(${avatarRotate}deg)`,
                          }"
                          alt="主页头像"
                        />
                      </div>
                      <span class="variant-caption">84px 个人中心</span>
                    </div>

                    <div class="variant-item">
                      <div class="variant-circle circle-40">
                        <img
                          :src="previewAvatarUrl"
                          :style="{
                            transform: `scale(${avatarZoom / 100}) rotate(${avatarRotate}deg)`,
                          }"
                          alt="顶栏头像"
                        />
                      </div>
                      <span class="variant-caption">40px 全局顶栏</span>
                    </div>

                    <div class="variant-item">
                      <div class="variant-circle circle-32">
                        <img
                          :src="previewAvatarUrl"
                          :style="{
                            transform: `scale(${avatarZoom / 100}) rotate(${avatarRotate}deg)`,
                          }"
                          alt="AI对话头像"
                        />
                      </div>
                      <span class="variant-caption">32px AI问答</span>
                    </div>
                  </div>
                </div>

                <!-- 调节工具条：缩放滑块与旋转 -->
                <div class="adjust-controls-bar">
                  <div class="zoom-control-item">
                    <span class="ctrl-label">缩放调节:</span>
                    <el-slider
                      v-model="avatarZoom"
                      :min="100"
                      :max="250"
                      :step="5"
                      :format-tooltip="(val: any) => `${val}%`"
                      class="zoom-slider"
                    />
                    <span class="zoom-val-text font-mono">{{ avatarZoom }}%</span>
                  </div>

                  <div class="tool-actions-row">
                    <el-button size="small" :icon="RefreshRight" @click="rotateAvatarClockwise">
                      向右旋转 90°
                    </el-button>
                    <el-button size="small" :icon="Refresh" @click="resetAvatarAdjustments">
                      重置缩放
                    </el-button>
                    <el-button size="small" type="primary" link :icon="Picture" @click="triggerFileSelect">
                      重新选择照片
                    </el-button>
                  </div>
                </div>
              </div>

              <!-- 隐藏原生文件上传 input -->
              <input
                ref="fileInputRef"
                type="file"
                accept="image/png,image/jpeg,image/jpg,image/webp,image/gif"
                style="display: none"
                @change="onFileInputChange"
              />
            </div>
          </el-tab-pane>

          <!-- Tab 2: 医疗与职业精选预设形象 -->
          <el-tab-pane label="医疗精选预设" name="presets">
            <div class="presets-tab-pane">
              <div class="preset-tip">
                您可直接选取由 MedTrust 为医疗行业设计的职业身份专属头像形象：
              </div>
              <div class="preset-avatar-grid">
                <div
                  v-for="(item, idx) in presetAvatars"
                  :key="idx"
                  class="preset-item-card"
                  :class="{ active: selectedPresetIdx === idx }"
                  @click="selectPreset(item, idx)"
                >
                  <div class="preset-img-wrapper" :style="{ background: item.bg }">
                    <img :src="item.url" class="preset-img" :alt="item.name" />
                    <div v-if="selectedPresetIdx === idx" class="preset-selected-badge">
                      <el-icon><Check /></el-icon>
                    </div>
                  </div>
                  <div class="preset-name">{{ item.name }}</div>
                  <el-tag size="small" :type="item.tagType" effect="plain" class="preset-tag">
                    {{ item.tag }}
                  </el-tag>
                </div>
              </div>
            </div>
          </el-tab-pane>
        </el-tabs>

        <!-- 默认文字印记头像说明与快捷恢复按钮 -->
        <div class="default-restore-box">
          <div class="default-restore-left">
            <div class="restore-mini-circle" :style="{ background: avatarGradient }">
              {{ userInitials }}
            </div>
            <div>
              <div class="restore-title">系统原生数字印记头像</div>
              <div class="restore-desc">根据真实姓名首字母与执业角色生成的标准身份标识</div>
            </div>
          </div>
          <el-button
            size="small"
            plain
            :disabled="!auth.user?.avatar && !previewAvatarUrl && selectedPresetIdx === -1"
            @click="handleRestoreDefaultAvatar"
          >
            恢复默认印记
          </el-button>
        </div>
      </div>

      <template #footer>
        <div class="dialog-footer-split">
          <span class="footer-tip">
            <el-icon><InfoFilled /></el-icon>
            保存后全网个人主页、系统全局顶栏将立即同步生效
          </span>
          <div class="footer-btn-group">
            <el-button @click="avatarDialogVisible = false">取 消</el-button>
            <el-button
              type="primary"
              :loading="savingAvatar"
              :disabled="!previewAvatarUrl && selectedPresetIdx === -1"
              @click="handleSaveAvatar"
            >
              保 存 并 应 用 头 像
            </el-button>
          </div>
        </div>
      </template>
    </el-dialog>

    <!-- 患者维护个人急救健康档案弹窗 -->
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
import { 
  User, Edit, Lock, Camera, CopyDocument, CreditCard, Iphone, Key, 
  UploadFilled, RefreshRight, Refresh, Picture, Check, InfoFilled, View, Hide
} from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox, type FormInstance, type FormRules } from 'element-plus'
import {
  getMeApi,
  updateAvatarApi,
  updateProfileApi,
  updateMyEmergencyProfileApi,
  updatePasswordApi,
  updateMedicalKeyApi,
  listMyAccountRequestsApi,
  submitAccountRequestApi,
  cancelMyAccountRequestApi,
  getBlockchainStatusApi,
} from '../api'
import type { AccountChangeRequest, BlockchainStatus, UpdateEmergencyProfileReq } from '@/types'
import EmergencyProfileEditDialog from '@/components/EmergencyProfileEditDialog.vue'
import {
  normalizeClinicalValue,
  resolveAllergyState,
  formatEmergencyEditorLabel,
} from '@/utils/emergencyPatientUtils'
import {
  getRoleTagType,
  getRoleName,
  getRoleProfileCopy,
  formatProfileCreatedAt,
  maskIdCardNumber,
  maskPhoneNumber,
  presetAvatars,
} from '@/utils/userProfileUtils'
import { validatePasswordStrength, isErrorToastShown, extractApiErrorMessage } from '@/utils/passwordPolicy'
import { copyTextToClipboard } from '@/utils/clipboardToast'
import { useAuthStore } from '../stores/auth'
import { useSSE } from '../composables/useSSE'

const auth = useAuthStore()
const { connect: connectSSE } = useSSE()
const loading = ref(false)

const isGovernedStaff = computed(() => {
  const role = auth.user?.role || ''
  return role === 'doctor' || role === 'technician' || role === 'supervisor'
})

const chainStatus = ref<BlockchainStatus | null>(null)
const chainStatusChecked = ref(false)

const identityAnchorBadge = computed(() => {
  const userStatus = auth.user?.status
  if (userStatus === 'DISABLED') {
    return { label: '账号已停用 · 链上权限冻结', level: 'danger' }
  }
  if (userStatus === 'RESTRICTED') {
    return { label: '账号受限 · 仅限只读访问', level: 'warning' }
  }
  if (!chainStatusChecked.value) {
    return { label: '联盟链节点状态检测中...', level: 'neutral' }
  }
  if (chainStatus.value?.connected && chainStatus.value.mode !== 'mock') {
    return {
      label: `Fabric 实网身份在线 · 块高 #${chainStatus.value.latest_block || 0}`,
      level: 'success',
    }
  }
  if (chainStatus.value?.mode === 'mock') {
    return { label: '本地沙盒账本模式（非实网节点）', level: 'warning' }
  }
  return { label: '联盟链节点离线 · 本地身份就绪', level: 'danger' }
})

onMounted(async () => {
  if (auth.user?.must_change_pwd) {
    openPassDialog()
  }
  try {
    const meRes = await getMeApi({ silent: true })
    if (meRes.code === 200 && meRes.data) {
      auth.setUser(meRes.data)
    }
  } catch {}
  try {
    const stRes = await getBlockchainStatusApi({ silent: true })
    if (stRes && stRes.data && stRes.data.mode) {
      chainStatus.value = stRes.data
    }
  } catch {
    chainStatus.value = null
  } finally {
    chainStatusChecked.value = true
  }
  if (isGovernedStaff.value) {
    void loadMyAccountRequests()
  }
})

const formattedCreatedAt = computed(() => {
  const raw = (auth.user as { created_at?: string } | null)?.created_at
  return formatProfileCreatedAt(raw)
})

const roleCopy = computed(() => getRoleProfileCopy(auth.user?.role))

const showSensitiveInfo = ref(false)
const displayIdCard = computed(() => {
  const raw = auth.user?.id_card
  if (!raw) return '尚未录入'
  return showSensitiveInfo.value ? raw : maskIdCardNumber(raw)
})
const displayPhone = computed(() => {
  const raw = auth.user?.phone
  if (!raw) return '尚未绑定'
  return showSensitiveInfo.value ? raw : maskPhoneNumber(raw)
})

// 头像纯色与首字母计算
const userInitials = computed(() => {
  const name = auth.user?.real_name || auth.user?.username || '用'
  return name.slice(0, 1).toUpperCase()
})

const avatarGradient = computed(() => {
  const role = auth.user?.role
  if (role === 'doctor') return '#0284c7'
  if (role === 'technician') return '#0891b2'
  if (role === 'patient') return '#059669'
  if (role === 'supervisor') return '#475569'
  if (role === 'admin') return '#0369a1'
  return '#0284c7'
})

// ── 个人头像更换与自定义业务逻辑 ──────────────────────────
const avatarDialogVisible = ref(false)
const avatarActiveTab = ref('upload')
const previewAvatarUrl = ref('')
const avatarZoom = ref(100)
const avatarRotate = ref(0)
const selectedPresetIdx = ref(-1)
const savingAvatar = ref(false)
const fileInputRef = ref<HTMLInputElement | null>(null)

function openAvatarDialog() {
  previewAvatarUrl.value = auth.user?.avatar || ''
  avatarZoom.value = 100
  avatarRotate.value = 0
  selectedPresetIdx.value = -1
  avatarActiveTab.value = 'upload'
  avatarDialogVisible.value = true
}



function triggerFileSelect() {
  if (fileInputRef.value) {
    fileInputRef.value.value = ''
    fileInputRef.value.click()
  }
}

function onFileInputChange(event: Event) {
  const target = event.target as HTMLInputElement
  const file = target.files?.[0]
  if (file) {
    processSelectedImage(file)
  }
}

function handleFileDrop(event: DragEvent) {
  const file = event.dataTransfer?.files?.[0]
  if (file) {
    processSelectedImage(file)
  }
}

const ALLOWED_AVATAR_MIME_TYPES = new Set([
  'image/png',
  'image/jpeg',
  'image/jpg',
  'image/webp',
  'image/gif',
])

function processSelectedImage(file: File) {
  const lowerName = (file.name || '').toLowerCase()
  const mime = (file.type || '').toLowerCase()
  if (mime === 'image/svg+xml' || lowerName.endsWith('.svg') || lowerName.endsWith('.svgz')) {
    ElMessage.warning('出于安全合规要求，禁止上传 SVG 矢量图像，请选择 PNG、JPG、WebP 或 GIF 图片')
    return
  }
  if (!ALLOWED_AVATAR_MIME_TYPES.has(mime)) {
    ElMessage.warning('仅支持上传 PNG、JPG、WebP、GIF 格式图片')
    return
  }
  if (file.size > 8 * 1024 * 1024) {
    ElMessage.warning('图片大小不能超过 8MB')
    return
  }
  const reader = new FileReader()
  reader.onload = (e) => {
    previewAvatarUrl.value = e.target?.result as string
    selectedPresetIdx.value = -1
    avatarZoom.value = 100
    avatarRotate.value = 0
    ElMessage.success('已载入本地照片，您可使用缩放与旋转工具微调')
  }
  reader.readAsDataURL(file)
}

function rotateAvatarClockwise() {
  avatarRotate.value = (avatarRotate.value + 90) % 360
}

function resetAvatarAdjustments() {
  avatarZoom.value = 100
  avatarRotate.value = 0
}

function selectPreset(item: any, idx: number) {
  selectedPresetIdx.value = idx
  previewAvatarUrl.value = item.url
  avatarZoom.value = 100
  avatarRotate.value = 0
}

// 利用离线 Canvas 将调节后的图片优化渲染为 360x360 高清正方形 Base64
async function generateOptimizedAvatarBase64(sourceUrl?: string): Promise<string> {
  return new Promise((resolve) => {
    const targetUrl = sourceUrl || previewAvatarUrl.value
    if (!targetUrl) {
      resolve('')
      return
    }
    const isSvgSource = targetUrl.startsWith('data:image/svg+xml')

    const img = new Image()
    img.crossOrigin = 'anonymous'
    img.onload = () => {
      const canvas = document.createElement('canvas')
      const size = 360
      canvas.width = size
      canvas.height = size
      const ctx = canvas.getContext('2d')
      if (!ctx) {
        resolve(isSvgSource ? '' : targetUrl)
        return
      }

      ctx.clearRect(0, 0, size, size)
      ctx.save()

      // 平移到中心并旋转
      ctx.translate(size / 2, size / 2)
      ctx.rotate((avatarRotate.value * Math.PI) / 180)

      const scale = avatarZoom.value / 100
      const srcW = img.naturalWidth || img.width || size
      const srcH = img.naturalHeight || img.height || size
      // 保持长宽比填满居中
      const minDimension = Math.min(srcW, srcH)
      const drawWidth = (srcW / minDimension) * size * scale
      const drawHeight = (srcH / minDimension) * size * scale

      ctx.drawImage(img, -drawWidth / 2, -drawHeight / 2, drawWidth, drawHeight)
      ctx.restore()

      // SVG 预设栅格化为 PNG，自定义照片转换为高质量 JPEG Base64
      try {
        const resultBase64 = isSvgSource
          ? canvas.toDataURL('image/png')
          : canvas.toDataURL('image/jpeg', 0.88)
        resolve(resultBase64)
      } catch {
        resolve(isSvgSource ? '' : targetUrl)
      }
    }
    img.onerror = () => {
      resolve(isSvgSource ? '' : targetUrl)
    }
    img.src = targetUrl
  })
}

async function handleSaveAvatar() {
  savingAvatar.value = true
  let finalAvatarData = ''
  try {
    if (avatarActiveTab.value === 'presets' && selectedPresetIdx.value >= 0) {
      finalAvatarData = await generateOptimizedAvatarBase64(presetAvatars[selectedPresetIdx.value].url)
    } else if (previewAvatarUrl.value) {
      finalAvatarData = await generateOptimizedAvatarBase64()
    }

    if (!finalAvatarData) {
      ElMessage.warning('请先选择或上传一张头像照片')
      savingAvatar.value = false
      return
    }

    const res: any = await updateAvatarApi(finalAvatarData)
    if (res.code === 200 && res.data) {
      auth.setUser(res.data)
      ElMessage.success('自定义头像更换成功，全系统已同步生效！')
      avatarDialogVisible.value = false
    } else {
      ElMessage.error(res?.message || '保存头像失败，请缩小图片体积后重试')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '保存头像失败，请检查图片大小或网络后重试'))
    }
  } finally {
    savingAvatar.value = false
  }
}

async function handleRestoreDefaultAvatar() {
  savingAvatar.value = true
  try {
    const res: any = await updateAvatarApi('')
    if (res.code === 200) {
      if (res.data) {
        auth.setUser(res.data)
      } else if (auth.user) {
        auth.setUser({ ...auth.user, avatar: '' })
      }
      previewAvatarUrl.value = ''
      selectedPresetIdx.value = -1
      ElMessage.success('已恢复为系统默认头像')
      avatarDialogVisible.value = false
    } else {
      ElMessage.error(res?.message || '恢复默认头像失败，请稍后重试')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '恢复默认头像失败，请稍后重试'))
    }
  } finally {
    savingAvatar.value = false
  }
}


async function copyText(text?: string, label = '内容') {
  if (!text) return
  // 使用带 HTTP 降级的共享复制工具，且不在 Toast 中暴露完整身份证号/手机号（防止公共诊室肩窥泄露）
  const ok = await copyTextToClipboard(text)
  if (ok) {
    ElMessage.success(`已复制${label}到剪贴板`)
  } else {
    ElMessage.warning(`浏览器暂不支持自动复制，请手动复制${label}`)
  }
}

// ── 编辑个人资料 ─────────────────────────────
const editVisible = ref(false)
const editFormRef = ref<FormInstance>()
const savingProfile = ref(false)
const editForm = ref({
  real_name: '',
  phone: '',
  id_card: '',
  title: '',
})

const ID_CARD_REGEX = /^[1-9]\d{5}(19|20)\d{2}(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])\d{3}[\dXx]$/
const PHONE_REGEX = /^1[3-9]\d{9}$/

const editRules = computed<FormRules>(() => {
  const isPatient = auth.user?.role === 'patient'
  const governed = isGovernedStaff.value
  return {
    real_name: governed ? [] : [{ required: true, message: '请输入真实姓名', trigger: 'blur' }],
    id_card: governed
      ? []
      : isPatient
      ? [
          { required: true, message: '请输入18位身份证号', trigger: 'blur' },
          { pattern: ID_CARD_REGEX, message: '请输入合法的18位居民身份证号码', trigger: 'blur' },
        ]
      : [
          {
            validator: (_rule: unknown, value: string, callback: (err?: Error) => void) => {
              const trimmed = (value || '').trim()
              if (!trimmed || ID_CARD_REGEX.test(trimmed)) {
                callback()
              } else {
                callback(new Error('请输入合法的18位居民身份证号码，或留空'))
              }
            },
            trigger: 'blur',
          },
        ],
    phone: [
      { required: true, message: '请输入11位手机号', trigger: 'blur' },
      { pattern: PHONE_REGEX, message: '请输入合法的11位中国大陆手机号码', trigger: 'blur' },
    ],
  }
})

function openEditDialog() {
  if (!auth.user) return
  editForm.value = {
    real_name: auth.user.real_name || '',
    phone: auth.user.phone || '',
    id_card: (auth.user as { id_card?: string }).id_card || '',
    title: auth.user.title || '',
  }
  editVisible.value = true
}

async function handleSaveProfile() {
  try {
    const valid = await editFormRef.value?.validate()
    if (valid === false) return
  } catch {
    return
  }

  savingProfile.value = true
  try {
    const payload = isGovernedStaff.value
      ? { phone: editForm.value.phone.trim() }
      : editForm.value
    const res: any = await updateProfileApi(payload)
    if (res.code === 200) {
      ElMessage.success('个人档案信息更新成功！')
      // 同步更新 Pinia 状态及 sessionStorage
      auth.setUser(res.data)
      editVisible.value = false
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '更新个人资料失败'))
    }
  } finally {
    savingProfile.value = false
  }
}

// ── 修改密码 ───────────────────────────────
const passVisible = ref(false)
const savingPass = ref(false)
const passForm = ref({
  old_password: '',
  new_password: '',
  confirm_password: '',
})

function resetPassForm() {
  passForm.value = {
    old_password: '',
    new_password: '',
    confirm_password: '',
  }
}

function openPassDialog() {
  resetPassForm()
  passVisible.value = true
}

async function handleSavePassword() {
  if (!passForm.value.old_password) {
    ElMessage.warning('请输入当前原密码')
    return
  }
  const pwdError = validatePasswordStrength(passForm.value.new_password)
  if (pwdError) {
    ElMessage.warning(pwdError)
    return
  }
  if (passForm.value.new_password !== passForm.value.confirm_password) {
    ElMessage.warning('两次输入的新密码不一致，请核对')
    return
  }

  savingPass.value = true
  try {
    const res = await updatePasswordApi({
      old_password: passForm.value.old_password,
      new_password: passForm.value.new_password,
    })
    if (res.code === 200) {
      const renewedToken = res.data?.token
      if (renewedToken) {
        auth.setToken(renewedToken)
      }
      if (res.data?.user) {
        auth.setUser({ ...(auth.user || {}), ...res.data.user, must_change_pwd: false })
      } else if (auth.user) {
        auth.setUser({ ...auth.user, must_change_pwd: false })
      }
      if (renewedToken) {
        connectSSE(renewedToken)
      }
      ElMessage.success('登录密码已成功更新，会话已自动续期，请牢记新密码！')
      passVisible.value = false
    } else {
      ElMessage.error(res?.message || '修改密码失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '修改密码失败'))
    }
  } finally {
    savingPass.value = false
  }
}

// ── 跨院病历调阅专属密钥 ───────────────────
const medicalKeyVisible = ref(false)
const savingMedicalKey = ref(false)
const emergencyProfileDialogVisible = ref(false)
const savingEmergencyProfile = ref(false)
const patientAllergyState = computed(() => resolveAllergyState(auth.user))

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
const medicalKeyForm = ref({
  old_key: '',
  new_key: '',
  confirm_key: '',
})

function resetMedicalKeyForm() {
  medicalKeyForm.value = {
    old_key: '',
    new_key: '',
    confirm_key: '',
  }
}

function openMedicalKeyDialog() {
  resetMedicalKeyForm()
  medicalKeyVisible.value = true
}

async function handleSaveMedicalKey() {
  if (!medicalKeyForm.value.new_key.trim()) {
    ElMessage.warning('请输入新的专属调阅密钥')
    return
  }
  if (medicalKeyForm.value.new_key.trim().length < 6) {
    ElMessage.warning('专属调阅密钥长度不能少于 6 位')
    return
  }
  if (medicalKeyForm.value.new_key !== medicalKeyForm.value.confirm_key) {
    ElMessage.warning('两次输入的新专属密钥不一致，请核对')
    return
  }

  savingMedicalKey.value = true
  try {
    const res: any = await updateMedicalKeyApi({
      old_key: medicalKeyForm.value.old_key,
      new_key: medicalKeyForm.value.new_key,
    })
    if (res.code === 200) {
      ElMessage.success(res.message || '病历调阅专属密钥已成功更新！')
      if (auth.user) {
        auth.setUser({ ...auth.user, has_medical_key: true })
      }
      medicalKeyVisible.value = false
    } else {
      ElMessage.error(res?.message || '更新调阅密钥失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '更新调阅密钥失败'))
    }
  } finally {
    savingMedicalKey.value = false
  }
}
// ── 实名信息变更与离职注销审批工单（执业/监管账号） ──────────────
const loadingRequests = ref(false)
const submittingAccountReq = ref(false)
const myAccountRequests = ref<AccountChangeRequest[]>([])

const identityReqVisible = ref(false)
const identityReqForm = ref({
  new_real_name: '',
  new_id_card: '',
  proof_note: '',
  reason: '',
})

const resignReqVisible = ref(false)
const resignReqForm = ref({
  reason: '',
  handover_note: '',
})

async function loadMyAccountRequests() {
  if (!isGovernedStaff.value) return
  loadingRequests.value = true
  try {
    const res = await listMyAccountRequestsApi()
    if (res.code === 200 && Array.isArray(res.data)) {
      myAccountRequests.value = res.data
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '加载审批工单记录失败'))
    }
  } finally {
    loadingRequests.value = false
  }
}

function openIdentityReqDialog() {
  identityReqForm.value = {
    new_real_name: auth.user?.real_name || '',
    new_id_card: auth.user?.id_card || '',
    proof_note: '',
    reason: '',
  }
  identityReqVisible.value = true
}

function jumpToIdentityRequest() {
  editVisible.value = false
  openIdentityReqDialog()
}

function openResignReqDialog() {
  resignReqForm.value = {
    reason: '',
    handover_note: '',
  }
  resignReqVisible.value = true
}

async function handleSubmitIdentityRequest() {
  const newName = identityReqForm.value.new_real_name.trim()
  const newID = identityReqForm.value.new_id_card.trim()
  const reason = identityReqForm.value.reason.trim()
  const oldName = (auth.user?.real_name || '').trim()
  const oldID = (auth.user?.id_card || '').trim()

  if (newName === oldName && newID === oldID) {
    ElMessage.warning('请至少修改真实姓名或居民身份证号中的一项')
    return
  }
  if (newID && newID !== oldID && !ID_CARD_REGEX.test(newID)) {
    ElMessage.warning('请输入合法的 18 位居民身份证号码')
    return
  }
  if (reason.length < 2) {
    ElMessage.warning('请填写变更原因（至少 2 个字）')
    return
  }

  submittingAccountReq.value = true
  try {
    const res = await submitAccountRequestApi({
      request_type: 'IDENTITY_UPDATE',
      new_real_name: newName,
      new_id_card: newID,
      proof_note: identityReqForm.value.proof_note.trim(),
      reason,
    })
    if (res.code === 200) {
      ElMessage.success(res.message || '实名信息变更工单已提交，请等待管理员审批')
      identityReqVisible.value = false
      await loadMyAccountRequests()
    } else {
      ElMessage.error(res.message || '提交申请失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '提交实名变更工单失败'))
    }
  } finally {
    submittingAccountReq.value = false
  }
}

async function handleSubmitResignRequest() {
  const reason = resignReqForm.value.reason.trim()
  if (reason.length < 2) {
    ElMessage.warning('请填写离职注销原因（至少 2 个字）')
    return
  }
  submittingAccountReq.value = true
  try {
    const res = await submitAccountRequestApi({
      request_type: 'RESIGNATION_DEACTIVATE',
      reason,
      handover_note: resignReqForm.value.handover_note.trim(),
    })
    if (res.code === 200) {
      ElMessage.success(res.message || '离职注销申请已提交，请等待管理员核验交接')
      resignReqVisible.value = false
      await loadMyAccountRequests()
    } else {
      ElMessage.error(res.message || '提交离职注销申请失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '提交离职注销申请失败'))
    }
  } finally {
    submittingAccountReq.value = false
  }
}

async function handleCancelMyRequest(row: AccountChangeRequest) {
  try {
    await ElMessageBox.confirm(`确认撤回工单 ${row.request_no} 吗？`, '撤回审批工单', {
      confirmButtonText: '确认撤回',
      cancelButtonText: '取消',
      type: 'warning',
    })
  } catch {
    return
  }
  try {
    const res = await cancelMyAccountRequestApi(row.id)
    if (res.code === 200) {
      ElMessage.success('已成功撤回工单')
      await loadMyAccountRequests()
    } else {
      ElMessage.error(res.message || '撤回失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '撤回工单失败'))
    }
  }
}

function formatAccountReqStatus(status?: string) {
  if (status === 'PENDING') return '待审批'
  if (status === 'APPROVED') return '已通过'
  if (status === 'REJECTED') return '已驳回'
  if (status === 'CANCELLED') return '已撤回'
  return status || '-'
}

function getAccountReqStatusType(status?: string): 'warning' | 'success' | 'danger' | 'info' {
  if (status === 'PENDING') return 'warning'
  if (status === 'APPROVED') return 'success'
  if (status === 'REJECTED') return 'danger'
  return 'info'
}

function maskLocalIdCard(idCard?: string) {
  return maskIdCardNumber(idCard)
}

function formatReqTime(raw?: string) {
  const trimmed = String(raw || '').trim()
  if (!trimmed || trimmed.startsWith('0001-01-01') || trimmed.startsWith('0000-00-00')) {
    return '-'
  }
  return trimmed.replace('T', ' ').slice(0, 19)
}
</script>

<style scoped src="./PersonalView.css"></style>
