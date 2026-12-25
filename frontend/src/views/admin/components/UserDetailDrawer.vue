<template>
  <el-drawer
    v-model="visible"
    title="平台用户全景电子档案卡"
    size="540px"
    direction="rtl"
    :lock-scroll="false"
  >
    <div v-if="user" class="drawer-user-body">
      <div class="user-hero-box mb-4">
        <div class="hero-avatar" :class="user.role">
          {{ (user.real_name || user.username || '用').charAt(0) }}
        </div>
        <div class="hero-details">
          <div class="hero-name-row">
            <span class="name">{{ user.real_name || user.username }}</span>
            <el-tag :type="getRoleTag(user.role)" size="small" class="ml-2">
              {{ formatRoleLabel(user.role) }}
            </el-tag>
            <el-tag
              :type="user.status === 'NORMAL' ? 'success' : user.status === 'RESTRICTED' ? 'warning' : 'danger'"
              size="small"
              effect="plain"
              class="ml-1"
            >
              {{ user.status }}
            </el-tag>
            <el-tag v-if="isUserLocked(user)" type="danger" effect="dark" size="small" class="ml-1">
              登录锁定中
            </el-tag>
          </div>
          <div class="hero-user-no text-xs text-gray-500 mt-1">
            业务工号/卡号：<span class="mono">{{ user.user_no }}</span>
          </div>
          <div class="hero-username text-xs text-gray-500">
            登录账户名：<span class="mono font-semibold">@{{ user.username }}</span>
          </div>
        </div>
      </div>

      <el-divider content-position="left">实名身份与联系信息</el-divider>
      <div class="detail-info-grid">
        <div class="grid-item">
          <span class="lbl">真实姓名：</span>
          <span class="val font-semibold">{{ user.real_name || '-' }}</span>
        </div>
        <div class="grid-item">
          <span class="lbl">联系电话：</span>
          <span class="val mono">{{ maskPhone(user.phone) }}</span>
        </div>
        <div class="grid-item full">
          <span class="lbl">居民身份证号：</span>
          <span class="val mono font-semibold text-slate-800">{{ maskIdCard(user.id_card) }}</span>
        </div>
        <div class="grid-item full">
          <span class="lbl">实名核验状态：</span>
          <el-tag v-if="user.id_card" type="success" size="small" effect="plain">
            已登记实名身份凭证（脱敏保护）
          </el-tag>
          <el-tag v-else type="info" size="small" effect="plain">
            未登记身份证件信息
          </el-tag>
        </div>
      </div>

      <div v-if="user.role === 'doctor' || user.role === 'technician'">
        <el-divider content-position="left">医疗机构执业与职称凭证</el-divider>
        <div class="detail-info-grid">
          <div class="grid-item">
            <span class="lbl">执业医疗机构：</span>
            <span class="val font-medium text-blue-700">{{ user.hospital_name || formatHospName(user.hospital_id) }}</span>
          </div>
          <div class="grid-item">
            <span class="lbl">执业科室：</span>
            <span class="val">{{ user.department_name || (user.role === 'technician' ? '医技科室' : '临床科室') }}</span>
          </div>
          <div class="grid-item">
            <span class="lbl">岗位职称：</span>
            <span class="val">{{ user.title || (user.role === 'technician' ? '检验/影像技师' : '主治医师') }}</span>
          </div>
          <div class="grid-item">
            <span class="lbl">机构代码：</span>
            <span class="val mono">{{ formatHospCode(user) }}</span>
          </div>
          <div class="grid-item full">
            <span class="lbl">{{ user.role === 'technician' ? '医技岗位职责：' : '临床安全资质：' }}</span>
            <template v-if="user.role === 'technician'">
              <el-tag type="info" size="small" effect="plain" class="mr-1">本院检查单接单与报告回传</el-tag>
              <el-tag type="warning" size="small" effect="plain">严禁跨院病历调阅与诊断操作</el-tag>
            </template>
            <template v-else>
              <el-tag type="primary" size="small" effect="plain" class="mr-1">具本院接诊处方权</el-tag>
              <el-tag type="warning" size="small" effect="plain" class="mr-1">支持跨机构知情申请</el-tag>
              <el-tag type="danger" size="small" effect="plain">支持急诊破窗调阅</el-tag>
            </template>
          </div>
        </div>
      </div>

      <div v-else-if="user.role === 'patient'">
        <el-divider content-position="left">就诊人健康档案与授权主权</el-divider>
        <div class="detail-info-grid">
          <div class="grid-item">
            <span class="lbl">就诊人主索引：</span>
            <span class="val mono text-green-700 font-bold">EMPI-{{ user.id }}</span>
          </div>
          <div class="grid-item">
            <span class="lbl">电子就诊卡号：</span>
            <span class="val mono font-semibold">{{ user.user_no }}</span>
          </div>
          <div class="grid-item full">
            <span class="lbl">病历调阅专属密钥：</span>
            <el-tag v-if="user.has_medical_key" size="small" type="success" effect="plain">
              已启用单向加密保护（仅患者本人可见与重置）
            </el-tag>
            <el-tag v-else size="small" type="warning" effect="plain">
              尚未设置专属调阅密钥
            </el-tag>
          </div>
          <div class="grid-item full">
            <span class="lbl">跨院数据主权：</span>
            <div class="text-xs text-gray-600 mt-1 leading-relaxed">
              患者对自身所有在各级医疗机构生成的电子病历拥有 100% 自主授权主权。外院医生调阅时必须通过该患者显式在线知情授权或现场提供此专属密钥，或由系统在急救破窗后自动通知患者行使异议与审计回溯追责权。
            </div>
          </div>
        </div>
      </div>

      <div v-else-if="user.role === 'supervisor'">
        <el-divider content-position="left">监管合规与审计授权范围</el-divider>
        <div class="detail-info-grid">
          <div class="grid-item full">
            <span class="lbl">委派监管机构：</span>
            <span class="val font-semibold text-purple-700">国家卫生健康委员会 / 省级医疗数据安全监管专班</span>
          </div>
          <div class="grid-item full">
            <span class="lbl">审计权限范围：</span>
            <el-tag type="warning" size="small" effect="plain" class="mr-1">全网调阅操作审计</el-tag>
            <el-tag type="danger" size="small" effect="plain" class="mr-1">急危重症破窗闭环复核</el-tag>
            <el-tag type="success" size="small" effect="plain">区块链存证指纹核验</el-tag>
          </div>
        </div>
      </div>

      <el-divider content-position="left">系统安全与账户运维</el-divider>
      <div class="detail-info-grid">
        <div class="grid-item">
          <span class="lbl">账户注册时间：</span>
          <span class="val text-xs text-gray-500">{{ formatTime(user.created_at) }}</span>
        </div>
        <div class="grid-item">
          <span class="lbl">区块链用户标识：</span>
          <span class="val mono text-xs text-gray-600">UID: {{ user.id }}</span>
        </div>
      </div>

      <el-alert
        v-if="user.deactivated_reason === 'RESIGNED'"
        type="info"
        show-icon
        :closable="false"
        class="mt-3"
        title="该账号已办理离职注销归档（不可直接恢复启用），历史医疗病历与链上存证已依法永久保留"
      >
        <template #default>
          <div class="text-xs text-slate-600 mt-1">
            <div v-if="user.deactivated_at">注销时间：{{ formatTime(user.deactivated_at) }}</div>
            <div v-if="user.deactivation_note">注销与交接说明：{{ user.deactivation_note }}</div>
          </div>
        </template>
      </el-alert>

      <div v-if="user.deactivated_reason !== 'RESIGNED'" class="drawer-actions mt-4">
        <el-button type="primary" plain @click="emit('edit', user)">编辑资料</el-button>
        <el-button v-if="isUserLocked(user)" type="success" plain @click="emit('unlock', user)">解除登录锁定</el-button>
        <el-button v-if="user.status !== 'NORMAL'" type="success" @click="emit('change-status', user.id, 'NORMAL')">
          解封账号 (恢复正常)
        </el-button>
        <el-button
          v-if="user.role === 'doctor' && user.status !== 'RESTRICTED'"
          type="warning"
          @click="emit('change-status', user.id, 'RESTRICTED')"
        >
          限制跨院执业 (RESTRICTED)
        </el-button>
        <el-button
          v-if="user.status !== 'DISABLED'"
          type="danger"
          :disabled="user.username === 'admin' || user.id === currentUserId"
          @click="emit('change-status', user.id, 'DISABLED')"
        >
          停用此账号 (DISABLED)
        </el-button>
        <el-button
          v-if="['doctor', 'technician', 'supervisor'].includes(user.role) && user.id !== currentUserId"
          type="danger"
          plain
          @click="emit('resign', user)"
        >
          办理离职注销
        </el-button>
        <el-button
          type="warning"
          plain
          :disabled="user.id === currentUserId"
          @click="emit('reset-password', user)"
        >
          重置登录密码
        </el-button>
      </div>
    </div>
  </el-drawer>
</template>

<script setup lang="ts">
import { getRoleTagType as getRoleTag } from '@/utils/userProfileUtils'
import type { User, UserStatus } from '@/types'

const visible = defineModel<boolean>({ default: false })

defineProps<{
  user: User | null
  currentUserId?: number
  isUserLocked: (u: User) => boolean
  formatHospName: (hId?: number) => string
  formatHospCode: (u: User) => string
  formatRoleLabel: (role: string) => string
  formatTime: (t?: string) => string
  maskPhone: (phone?: string) => string
  maskIdCard: (id?: string) => string
}>()

const emit = defineEmits<{
  (e: 'edit', user: User): void
  (e: 'unlock', user: User): void
  (e: 'change-status', id: number, status: UserStatus): void
  (e: 'resign', user: User): void
  (e: 'reset-password', user: User): void
}>()
</script>

<style scoped>
.drawer-user-body {
  padding: 8px 16px 24px;
}

.user-hero-box {
  display: flex;
  align-items: center;
  gap: 16px;
  padding: 16px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 10px;
}

.hero-avatar {
  width: 44px;
  height: 44px;
  border-radius: 6px;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 20px;
  background: #f0f9ff;
  color: #0284c7;
  border: 1px solid #bae6fd;
}

.hero-name-row {
  display: flex;
  align-items: center;
}

.hero-name-row .name {
  font-size: 18px;
  font-weight: 700;
  color: #0f172a;
}

.detail-info-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 12px 16px;
  font-size: 0.88rem;
  background: #fdfdfd;
  padding: 12px 14px;
  border-radius: 8px;
  border: 1px solid #f1f5f9;
}

.grid-item {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.grid-item.full {
  grid-column: span 2;
}

.grid-item .lbl {
  color: #64748b;
  font-size: 0.82rem;
}

.grid-item .val {
  color: #1e293b;
}

.drawer-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  padding-top: 16px;
}

.mono {
  font-family: var(--mt-font-mono, monospace);
}
</style>
