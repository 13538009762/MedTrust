<template>
  <div>
    <!-- 顶部状态统计看板（点击卡片快速切换角色过滤） -->
    <div class="stats-grid mb-4">
      <div
        class="stat-card blue is-clickable"
        :class="{ 'is-active-stat': activeRoleTab === 'ALL' }"
        @click="activeRoleTab = 'ALL'"
      >
        <div class="stat-icon"><el-icon><UserIcon /></el-icon></div>
        <div class="stat-info">
          <div class="stat-value">{{ totalAllCount }}</div>
          <div class="stat-label">全部注册用户</div>
        </div>
      </div>
      <div
        class="stat-card cyan is-clickable"
        :class="{ 'is-active-stat': activeRoleTab === 'doctor' }"
        @click="activeRoleTab = activeRoleTab === 'doctor' ? 'ALL' : 'doctor'"
      >
        <div class="stat-icon"><el-icon><FirstAidKit /></el-icon></div>
        <div class="stat-info">
          <div class="stat-value">{{ doctorCount }}</div>
          <div class="stat-label">临床执业医生</div>
        </div>
      </div>
      <div
        class="stat-card teal is-clickable"
        :class="{ 'is-active-stat': activeRoleTab === 'technician' }"
        @click="activeRoleTab = activeRoleTab === 'technician' ? 'ALL' : 'technician'"
      >
        <div class="stat-icon"><el-icon><Tickets /></el-icon></div>
        <div class="stat-info">
          <div class="stat-value">{{ technicianCount }}</div>
          <div class="stat-label">医技中心</div>
        </div>
      </div>
      <div
        class="stat-card green is-clickable"
        :class="{ 'is-active-stat': activeRoleTab === 'patient' }"
        @click="activeRoleTab = activeRoleTab === 'patient' ? 'ALL' : 'patient'"
      >
        <div class="stat-icon"><el-icon><UserFilled /></el-icon></div>
        <div class="stat-info">
          <div class="stat-value">{{ patientCount }}</div>
          <div class="stat-label">就诊患者主体</div>
        </div>
      </div>
      <div
        class="stat-card purple is-clickable"
        :class="{ 'is-active-stat': activeRoleTab === 'supervisor' || activeRoleTab === 'admin' }"
        @click="activeRoleTab = activeRoleTab === 'supervisor' ? 'admin' : (activeRoleTab === 'admin' ? 'ALL' : 'supervisor')"
      >
        <div class="stat-icon"><el-icon><Management /></el-icon></div>
        <div class="stat-info">
          <div class="stat-value">{{ supervisorCount + adminCount }}</div>
          <div class="stat-label">监管审计与管理员</div>
        </div>
      </div>
    </div>

    <!-- 标题与新增卡片栏 -->
    <div class="hero-header">
      <div class="header-left">
        <div class="header-icon-ring">
          <el-icon><UserIcon /></el-icon>
        </div>
        <div>
          <h1 class="page-title">系统全域用户与角色权限管理</h1>
          <p class="page-sub">面向平台全体用户（医生、患者、监管审计员、管理员）的全量身份核验、详细电子档案、账号状态处置与资质管控</p>
        </div>
      </div>
      <div class="header-right">
        <el-button type="primary" size="large" :icon="Plus" @click="emit('create')">
          新增系统用户
        </el-button>
        <el-button :icon="Refresh" circle size="large" aria-label="刷新用户列表" title="刷新列表" @click="emit('refresh')" />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { Plus, User as UserIcon, Refresh, FirstAidKit, UserFilled, Management, Tickets } from '@element-plus/icons-vue'

const activeRoleTab = defineModel<string>('activeRoleTab', { required: true })

defineProps<{
  totalAllCount: number
  doctorCount: number
  technicianCount: number
  patientCount: number
  supervisorCount: number
  adminCount: number
}>()

const emit = defineEmits<{
  (e: 'create'): void
  (e: 'refresh'): void
}>()
</script>

<style scoped>
.stats-grid { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: 12px; }
@media (max-width: 1080px) { .stats-grid { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
@media (max-width: 768px) {
  .stats-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }
  .hero-header { flex-direction: column; align-items: stretch; gap: 10px; }
}
.stat-card.teal { --stat-accent: #0d9488; }
.stat-card.teal .stat-icon { background: #f0fdfa; color: #0d9488; }
.stat-card.is-clickable { cursor: pointer; }
.stat-card.is-active-stat { border-color: var(--mt-primary, #0284c7); background: #f8fcff; box-shadow: 0 0 0 2px rgba(2, 132, 199, 0.12), var(--mt-shadow-card); }
.hero-header { display: flex; justify-content: space-between; align-items: center; margin-bottom: 14px; }
.header-left { display: flex; align-items: center; gap: 12px; }
.header-icon-ring { width: 38px; height: 38px; border-radius: 9px; background: #f0f9ff; border: 1px solid #bae6fd; color: #0284c7; display: flex; align-items: center; justify-content: center; font-size: 18px; }
.page-title { font-size: 20px; font-weight: 750; color: #0f172a; }
.page-sub { font-size: 13px; color: #64748b; margin-top: 2px; }
</style>
