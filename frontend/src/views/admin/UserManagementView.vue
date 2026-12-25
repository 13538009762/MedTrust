<template>
  <div class="user-mgmt-page">
    <!-- 顶部状态统计看板（点击卡片快速切换角色过滤） -->
    <div class="stats-grid mb-4">
      <div
        class="stat-card blue is-clickable"
        :class="{ 'is-active-stat': activeRoleTab === 'ALL' }"
        @click="activeRoleTab = 'ALL'"
      >
        <div class="stat-icon"><el-icon><User /></el-icon></div>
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
          <el-icon><User /></el-icon>
        </div>
        <div>
          <h1 class="page-title">系统全域用户与角色权限管理</h1>
          <p class="page-sub">面向平台全体用户（医生、患者、监管审计员、管理员）的全量身份核验、详细电子档案、账号状态处置与资质管控</p>
        </div>
      </div>
      <div class="header-right">
        <el-button type="primary" size="large" :icon="Plus" @click="openCreateDialog">
          新增系统用户
        </el-button>
        <el-button :icon="Refresh" circle size="large" @click="loadUsers" aria-label="刷新用户列表" title="刷新列表" />
      </div>
    </div>

    <el-card shadow="never" class="mgmt-card">
      <!-- 角色分类标签页与搜索工具条 -->
      <div class="toolbar-wrapper">
        <el-radio-group v-model="activeRoleTab" size="default" class="role-tabs-group">
          <el-radio-button value="ALL">全部人员 ({{ totalAllCount }})</el-radio-button>
          <el-radio-button value="doctor">医生群体 ({{ doctorCount }})</el-radio-button>
          <el-radio-button value="technician">医技中心 ({{ technicianCount }})</el-radio-button>
          <el-radio-button value="patient">就诊患者 ({{ patientCount }})</el-radio-button>
          <el-radio-button value="supervisor">监管审计员 ({{ supervisorCount }})</el-radio-button>
          <el-radio-button value="admin">系统管理员 ({{ adminCount }})</el-radio-button>
        </el-radio-group>

        <div class="filter-controls">
          <el-select v-model="statusFilter" placeholder="账号状态" style="width: 140px;" clearable>
            <el-option label="全部状态" value="" />
            <el-option label="正常 (NORMAL)" value="NORMAL" />
            <el-option label="已限制 (RESTRICTED)" value="RESTRICTED" />
            <el-option label="已停用 (DISABLED)" value="DISABLED" />
          </el-select>

          <el-input
            v-model="searchKeyword"
            placeholder="搜索姓名、登录名、手机、身份证或卡号..."
            style="width: 320px;"
            clearable
            :prefix-icon="Search"
          />
        </div>
      </div>

      <!-- 用户主表格 -->
      <el-table :data="users" v-loading="loading" stripe style="width: 100%" class="user-table">
        <el-table-column prop="user_no" label="业务编号" width="115" show-overflow-tooltip>
          <template #default="{ row }">
            <span class="mono font-semibold text-xs">{{ row.user_no }}</span>
          </template>
        </el-table-column>

        <el-table-column label="用户身份" width="150">
          <template #default="{ row }">
            <div class="user-cell">
              <div class="user-avatar-tag" :class="row.role">
                {{ (row.real_name || row.username || '用').charAt(0) }}
              </div>
              <div class="user-name-col">
                <span class="user-real-name font-bold">{{ row.real_name || row.username }}</span>
                <span class="user-username text-xs text-gray-500">@{{ row.username }}</span>
              </div>
            </div>
          </template>
        </el-table-column>

        <el-table-column prop="role" label="系统角色" width="102">
          <template #default="{ row }">
            <el-tag size="small" :type="getRoleTag(row.role)" effect="plain">
              {{ formatRoleLabel(row.role) }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="手机 / 身份证" width="156">
          <template #default="{ row }">
            <div class="mono text-xs text-slate-800">{{ maskPhone(row.phone) }}</div>
            <div class="mono text-xs text-gray-500">{{ maskIdCard(row.id_card) }}</div>
          </template>
        </el-table-column>

        <el-table-column label="机构 / 科室 / 职权" min-width="190">
          <template #default="{ row }">
            <div v-if="row.role === 'doctor' || row.role === 'technician'">
              <span class="text-xs font-medium text-slate-800">{{ row.hospital_name || formatHospName(row.hospital_id) }}</span>
              <div class="text-xs text-blue-600 mt-0.5">
                {{ row.department_name || (row.role === 'technician' ? '医技科室' : '临床科室') }} · {{ row.title || (row.role === 'technician' ? '检验/影像技师' : '主治医师') }}
              </div>
            </div>
            <div v-else-if="row.role === 'patient'">
              <el-tag size="small" type="success" effect="plain">平台实名就诊人</el-tag>
            </div>
            <div v-else-if="row.role === 'supervisor'">
              <el-tag size="small" type="warning" effect="plain">卫健委联合监管</el-tag>
            </div>
            <div v-else>
              <el-tag size="small" type="danger" effect="plain">平台超级管理员</el-tag>
            </div>
          </template>
        </el-table-column>

        <el-table-column prop="status" label="账号状态" width="106" align="center">
          <template #default="{ row }">
            <div style="display: flex; flex-direction: column; align-items: center; gap: 3px;">
              <el-tag v-if="row.status === 'NORMAL'" type="success" size="small">正常</el-tag>
              <el-tag v-else-if="row.status === 'RESTRICTED'" type="warning" size="small">已限制</el-tag>
              <el-tag v-else-if="row.deactivated_reason === 'RESIGNED'" type="info" size="small" effect="dark">已离职注销</el-tag>
              <el-tag v-else type="danger" size="small">已禁用</el-tag>
              <el-tag v-if="isUserLocked(row)" type="danger" effect="plain" size="small">锁定中</el-tag>
            </div>
          </template>
        </el-table-column>

        <el-table-column label="管理操作" width="162" fixed="right" align="center">
          <template #default="{ row }">
            <div class="flex items-center justify-center gap-2" style="white-space: nowrap;">
              <el-button
                size="small"
                type="primary"
                link
                :icon="View"
                @click="openUserDrawer(row)"
              >
                查看详情
              </el-button>

              <el-tag v-if="row.id === auth.user?.id" size="small" type="info" effect="plain">
                当前登录
              </el-tag>
              <el-tag v-else-if="row.deactivated_reason === 'RESIGNED'" size="small" type="info" effect="plain">
                已归档
              </el-tag>
              <el-dropdown
                v-else
                trigger="click"
                placement="bottom-end"
                @command="(cmd: string) => handleUserRowCommand(cmd, row)"
              >
                <el-button size="small" type="primary" link>
                  更多<el-icon class="el-icon--right" :size="11"><ArrowDown /></el-icon>
                </el-button>
                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item command="edit">编辑资料</el-dropdown-item>
                    <template v-if="row.role === 'doctor'">
                      <el-dropdown-item v-if="row.status === 'RESTRICTED'" command="normal">
                        恢复正常
                      </el-dropdown-item>
                      <el-dropdown-item v-else command="restrict" :disabled="row.status === 'DISABLED'">
                        限制跨院
                      </el-dropdown-item>
                    </template>
                    <el-dropdown-item
                      v-if="row.status === 'DISABLED'"
                      command="enable"
                      :disabled="row.username === 'admin'"
                    >
                      启用账号
                    </el-dropdown-item>
                    <el-dropdown-item
                      v-else
                      command="disable"
                      :disabled="row.username === 'admin'"
                    >
                      停用账号
                    </el-dropdown-item>
                    <el-dropdown-item v-if="isUserLocked(row)" command="unlock">
                      解除登录锁定
                    </el-dropdown-item>
                    <el-dropdown-item command="reset_pwd" divided>
                      <span style="color: #b45309; font-weight: 600;">重置密码</span>
                    </el-dropdown-item>
                    <el-dropdown-item
                      v-if="row.role === 'doctor' || row.role === 'technician' || row.role === 'supervisor'"
                      command="resign"
                    >
                      <span style="color: #dc2626;">离职注销</span>
                    </el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
            </div>
          </template>
        </el-table-column>
      </el-table>

      <div class="mt-4 flex justify-end">
        <el-pagination
          v-model:current-page="page"
          v-model:page-size="pageSize"
          :page-sizes="[10, 20, 50, 100]"
          :total="total"
          layout="total, sizes, prev, pager, next, jumper"
          background
          @current-change="loadUsers"
          @size-change="handlePageSizeChange"
        />
      </div>
    </el-card>

    <!-- 用户详细电子档案抽屉 (查看平台用户完整档案信息，不只是医生) -->
    <el-drawer
      v-model="drawerVisible"
      title="平台用户全景电子档案卡"
      size="540px"
      direction="rtl"
      :lock-scroll="false"
    >
      <div v-if="selectedUser" class="drawer-user-body">
        <!-- 头部身份卡 -->
        <div class="user-hero-box mb-4">
          <div class="hero-avatar" :class="selectedUser.role">
            {{ (selectedUser.real_name || selectedUser.username || '用').charAt(0) }}
          </div>
          <div class="hero-details">
            <div class="hero-name-row">
              <span class="name">{{ selectedUser.real_name || selectedUser.username }}</span>
              <el-tag :type="getRoleTag(selectedUser.role)" size="small" class="ml-2">
                {{ formatRoleLabel(selectedUser.role) }}
              </el-tag>
              <el-tag
                :type="selectedUser.status === 'NORMAL' ? 'success' : selectedUser.status === 'RESTRICTED' ? 'warning' : 'danger'"
                size="small"
                effect="plain"
                class="ml-1"
              >
                {{ selectedUser.status }}
              </el-tag>
              <el-tag
                v-if="isUserLocked(selectedUser)"
                type="danger"
                effect="dark"
                size="small"
                class="ml-1"
              >
                登录锁定中
              </el-tag>
            </div>
            <div class="hero-user-no text-xs text-gray-500 mt-1">
              业务工号/卡号：<span class="mono">{{ selectedUser.user_no }}</span>
            </div>
            <div class="hero-username text-xs text-gray-500">
              登录账户名：<span class="mono font-semibold">@{{ selectedUser.username }}</span>
            </div>
          </div>
        </div>

        <el-divider content-position="left">实名身份与联系信息</el-divider>
        <div class="detail-info-grid">
          <div class="grid-item">
            <span class="lbl">真实姓名：</span>
            <span class="val font-semibold">{{ selectedUser.real_name || '-' }}</span>
          </div>
          <div class="grid-item">
            <span class="lbl">联系电话：</span>
            <span class="val mono">{{ maskPhone(selectedUser.phone) }}</span>
          </div>
          <div class="grid-item full">
            <span class="lbl">居民身份证号：</span>
            <span class="val mono font-semibold text-slate-800">{{ maskIdCard(selectedUser.id_card) }}</span>
          </div>
          <div class="grid-item full">
            <span class="lbl">实名核验状态：</span>
            <el-tag v-if="selectedUser.id_card" type="success" size="small" effect="plain">
              已登记实名身份凭证（脱敏保护）
            </el-tag>
            <el-tag v-else type="info" size="small" effect="plain">
              未登记身份证件信息
            </el-tag>
          </div>
        </div>

        <!-- 针对医生与医技角色的专属执业档案 -->
        <div v-if="selectedUser.role === 'doctor' || selectedUser.role === 'technician'">
          <el-divider content-position="left">医疗机构执业与职称凭证</el-divider>
          <div class="detail-info-grid">
            <div class="grid-item">
              <span class="lbl">执业医疗机构：</span>
              <span class="val font-medium text-blue-700">{{ selectedUser.hospital_name || formatHospName(selectedUser.hospital_id) }}</span>
            </div>
            <div class="grid-item">
              <span class="lbl">执业科室：</span>
              <span class="val">{{ selectedUser.department_name || (selectedUser.role === 'technician' ? '医技科室' : '临床科室') }}</span>
            </div>
            <div class="grid-item">
              <span class="lbl">岗位职称：</span>
              <span class="val">{{ selectedUser.title || (selectedUser.role === 'technician' ? '检验/影像技师' : '主治医师') }}</span>
            </div>
            <div class="grid-item">
              <span class="lbl">机构代码：</span>
              <span class="val mono">{{ formatHospCode(selectedUser) }}</span>
            </div>
            <div class="grid-item full">
              <span class="lbl">{{ selectedUser.role === 'technician' ? '医技岗位职责：' : '临床安全资质：' }}</span>
              <template v-if="selectedUser.role === 'technician'">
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

        <!-- 针对患者角色的专属健康档案 -->
        <div v-else-if="selectedUser.role === 'patient'">
          <el-divider content-position="left">就诊人健康档案与授权主权</el-divider>
          <div class="detail-info-grid">
            <div class="grid-item">
              <span class="lbl">就诊人主索引：</span>
              <span class="val mono text-green-700 font-bold">EMPI-{{ selectedUser.id }}</span>
            </div>
            <div class="grid-item">
              <span class="lbl">电子就诊卡号：</span>
              <span class="val mono font-semibold">{{ selectedUser.user_no }}</span>
            </div>
            <div class="grid-item full">
              <span class="lbl">病历调阅专属密钥：</span>
              <el-tag v-if="selectedUser.has_medical_key" size="small" type="success" effect="plain">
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

        <!-- 针对监管角色的监管审计权限 -->
        <div v-else-if="selectedUser.role === 'supervisor'">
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
            <span class="val text-xs text-gray-500">{{ formatTime(selectedUser.created_at) }}</span>
          </div>
          <div class="grid-item">
            <span class="lbl">区块链用户标识：</span>
            <span class="val mono text-xs text-gray-600">UID: {{ selectedUser.id }}</span>
          </div>
        </div>

        <el-alert
          v-if="selectedUser.deactivated_reason === 'RESIGNED'"
          type="info"
          show-icon
          :closable="false"
          class="mt-3"
          title="该账号已办理离职注销归档（不可直接恢复启用），历史医疗病历与链上存证已依法永久保留"
        >
          <template #default>
            <div class="text-xs text-slate-600 mt-1">
              <div v-if="selectedUser.deactivated_at">注销时间：{{ formatTime(selectedUser.deactivated_at) }}</div>
              <div v-if="selectedUser.deactivation_note">注销与交接说明：{{ selectedUser.deactivation_note }}</div>
            </div>
          </template>
        </el-alert>

        <!-- 底部快捷处置操作按钮 -->
        <div v-if="selectedUser.deactivated_reason !== 'RESIGNED'" class="drawer-actions mt-4">
          <el-button
            type="primary"
            plain
            @click="openEditDialog(selectedUser)"
          >
            编辑资料
          </el-button>
          <el-button
            v-if="isUserLocked(selectedUser)"
            type="success"
            plain
            @click="handleUnlockUser(selectedUser)"
          >
            解除登录锁定
          </el-button>
          <el-button
            v-if="selectedUser.status !== 'NORMAL'"
            type="success"
            @click="changeStatus(selectedUser.id, 'NORMAL')"
          >
            解封账号 (恢复正常)
          </el-button>
          <el-button
            v-if="selectedUser.role === 'doctor' && selectedUser.status !== 'RESTRICTED'"
            type="warning"
            @click="changeStatus(selectedUser.id, 'RESTRICTED')"
          >
            限制跨院执业 (RESTRICTED)
          </el-button>
          <el-button
            v-if="selectedUser.status !== 'DISABLED'"
            type="danger"
            :disabled="selectedUser.username === 'admin' || selectedUser.id === auth.user?.id"
            @click="changeStatus(selectedUser.id, 'DISABLED')"
          >
            停用此账号 (DISABLED)
          </el-button>
          <el-button
            v-if="['doctor', 'technician', 'supervisor'].includes(selectedUser.role) && selectedUser.id !== auth.user?.id"
            type="danger"
            plain
            @click="openResignDialog(selectedUser)"
          >
            办理离职注销
          </el-button>
          <el-button
            type="warning"
            plain
            :disabled="selectedUser.id === auth.user?.id"
            @click="handleResetPassword(selectedUser)"
          >
            重置登录密码
          </el-button>
        </div>
      </div>
    </el-drawer>

    <!-- 新增全类用户对话框 -->
    <el-dialog
      v-model="dialogVisible"
      :title="`管理员录入开设系统账号（${getDialogRoleText(form.role)}）`"
      width="640px"
      :lock-scroll="false"
    >
      <el-alert
        :title="getDialogAlertTitle(form.role)"
        type="info"
        :description="getDialogAlertDesc(form.role)"
        show-icon
        :closable="false"
        style="margin-bottom: 16px;"
      />
      <el-form :model="form" label-width="110px">
        <el-row :gutter="12">
          <el-col :span="12">
            <el-form-item label="开设角色类型" required>
              <el-select v-model="form.role" style="width: 100%;" @change="onCreateRoleChange">
                <el-option label="执业医生 (doctor)" value="doctor" />
                <el-option label="医技人员 (technician)" value="technician" />
                <el-option label="就诊患者 (patient)" value="patient" />
                <el-option label="监管审计员 (supervisor)" value="supervisor" />
                <el-option label="系统管理员 (admin)" value="admin" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="真实姓名" required>
              <el-input v-model="form.real_name" placeholder="如：陈晓华（不含职业/职称）" />
            </el-form-item>
          </el-col>
        </el-row>

        <el-row :gutter="12">
          <el-col :span="12">
            <el-form-item label="登录账号名" required>
              <el-input v-model="form.username" placeholder="如 doc_c 或 pat_zhang" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="初始密码">
              <el-input v-model="form.password" placeholder="留空将自动生成10位随机临时密码，或填≥8位含字母数字密码" show-password />
            </el-form-item>
          </el-col>
        </el-row>

        <el-row :gutter="12">
          <el-col :span="12">
            <el-form-item label="居民身份证" required>
              <el-input v-model="form.id_card" placeholder="18位身份证号" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="联系电话" required>
              <el-input v-model="form.phone" placeholder="11位手机号" />
            </el-form-item>
          </el-col>
        </el-row>

        <!-- 医生/医技专属表单项（动态读取真实医院与科室字典） -->
        <template v-if="form.role === 'doctor' || form.role === 'technician'">
          <el-row :gutter="12">
            <el-col :span="12">
              <el-form-item label="执业机构" required>
                <el-select v-model="form.hospital_id" style="width: 100%;" filterable @change="onCreateHospitalChange">
                  <el-option
                    v-for="h in hospitalsList"
                    :key="h.id"
                    :label="h.status === 0 ? `${h.name}（已停用）` : h.name"
                    :value="h.id"
                    :disabled="h.status === 0"
                  />
                </el-select>
              </el-form-item>
            </el-col>
            <el-col :span="12">
              <el-form-item label="执业科室" :required="form.role === 'technician'">
                <el-select
                  v-model="form.department_id"
                  style="width: 100%;"
                  filterable
                  clearable
                  :placeholder="filteredCreateDepartments.length === 0 ? '该医院尚未配置科室' : '请选择科室'"
                >
                  <el-option
                    v-for="d in filteredCreateDepartments"
                    :key="d.id"
                    :label="d.name"
                    :value="d.id"
                  />
                </el-select>
              </el-form-item>
            </el-col>
          </el-row>

          <el-form-item label="临床/医技职称">
            <el-select v-model="form.title" style="width: 100%;">
              <el-option label="主任医师" value="主任医师" />
              <el-option label="副主任医师" value="副主任医师" />
              <el-option label="主治医师" value="主治医师" />
              <el-option label="主管检验技师" value="主管检验技师" />
              <el-option label="副主任放射技师" value="副主任放射技师" />
              <el-option label="住院医师" value="住院医师" />
            </el-select>
          </el-form-item>
        </template>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="creatingUser" @click="submitAddUser">确认录入开设账号</el-button>
      </template>
    </el-dialog>

    <!-- 编辑用户资料对话框 (ADM-03) -->
    <el-dialog
      v-model="editDialogVisible"
      :title="`编辑用户资料（@${editForm.username} · ${formatRoleLabel(editForm.role)}）`"
      width="600px"
      :lock-scroll="false"
    >
      <el-form :model="editForm" label-width="105px">
        <el-row :gutter="12">
          <el-col :span="12">
            <el-form-item label="真实姓名" required>
              <el-input v-model="editForm.real_name" placeholder="请输入真实姓名（不含职业/职称）" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="联系电话">
              <el-input v-model="editForm.phone" placeholder="11位手机号" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item label="居民身份证">
          <el-input v-model="editForm.id_card" placeholder="18位身份证号" />
        </el-form-item>
        <template v-if="editForm.role === 'doctor' || editForm.role === 'technician'">
          <el-row :gutter="12">
            <el-col :span="12">
              <el-form-item label="执业机构" required>
                <el-select v-model="editForm.hospital_id" style="width: 100%;" filterable @change="onEditHospitalChange">
                  <el-option
                    v-for="h in hospitalsList"
                    :key="h.id"
                    :label="h.status === 0 ? `${h.name}（已停用）` : h.name"
                    :value="h.id"
                    :disabled="h.status === 0"
                  />
                </el-select>
              </el-form-item>
            </el-col>
            <el-col :span="12">
              <el-form-item label="执业科室" :required="editForm.role === 'technician'">
                <el-select
                  v-model="editForm.department_id"
                  style="width: 100%;"
                  filterable
                  clearable
                  :placeholder="filteredEditDepartments.length === 0 ? '该医院尚未配置科室' : '请选择科室'"
                >
                  <el-option
                    v-for="d in filteredEditDepartments"
                    :key="d.id"
                    :label="d.name"
                    :value="d.id"
                  />
                </el-select>
              </el-form-item>
            </el-col>
          </el-row>
          <el-form-item label="临床/医技职称">
            <el-select v-model="editForm.title" style="width: 100%;" allow-create filterable clearable>
              <el-option label="主任医师" value="主任医师" />
              <el-option label="副主任医师" value="副主任医师" />
              <el-option label="主治医师" value="主治医师" />
              <el-option label="主管检验技师" value="主管检验技师" />
              <el-option label="副主任放射技师" value="副主任放射技师" />
              <el-option label="住院医师" value="住院医师" />
            </el-select>
          </el-form-item>
        </template>
      </el-form>
      <template #footer>
        <el-button @click="editDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="updatingUser" @click="submitEditUser">保存修改</el-button>
      </template>
    </el-dialog>

    <!-- 办理执业/监管人员离职注销归档弹窗 -->
    <el-dialog
      v-model="resignDialogVisible"
      title="办理执业人员离职注销归档"
      width="560px"
      :lock-scroll="false"
      :close-on-click-modal="false"
    >
      <div v-if="resignTarget" v-loading="loadingOffboardingSummary">
        <el-alert
          type="error"
          show-icon
          :closable="false"
          title="离职注销后该账号将永久归档停用且不可直接恢复启用；在途会话立即失效，指向该医生的患者授权自动吊销，历史病历与链上存证永久保留。"
        />

        <div class="mt-3 p-3 rounded" style="background: #f8fafc; border: 1px solid #e2e8f0; font-size: 13px;">
          <div><strong>目标账号：</strong>{{ resignTarget.real_name }}（@{{ resignTarget.username }} · {{ formatRoleLabel(resignTarget.role) }}）</div>
          <div v-if="resignTarget.hospital_name" class="mt-1"><strong>所属机构：</strong>{{ resignTarget.hospital_name }} {{ resignTarget.department_name ? `· ${resignTarget.department_name}` : '' }}</div>
        </div>

        <div v-if="offboardingSummary" class="mt-3" style="display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: 8px;">
          <div style="padding: 10px 6px; border-radius: 10px; border: 1px solid #e2e8f0; text-align: center;" :style="offboardingSummary.pending_encounters > 0 ? 'background:#fef2f2;border-color:#fca5a5;' : 'background:#f8fafc;'">
            <div style="font-size: 18px; font-weight: 700;" :style="offboardingSummary.pending_encounters > 0 ? 'color:#dc2626;' : 'color:#0f172a;'">{{ offboardingSummary.pending_encounters }}</div>
            <div style="font-size: 11px; color: #64748b;">未完结接诊</div>
          </div>
          <div style="padding: 10px 6px; border-radius: 10px; border: 1px solid #e2e8f0; text-align: center;" :style="resignTarget.role === 'technician' && offboardingSummary.pending_exam_orders > 0 ? 'background:#fef2f2;border-color:#fca5a5;' : 'background:#f8fafc;'">
            <div style="font-size: 18px; font-weight: 700;" :style="resignTarget.role === 'technician' && offboardingSummary.pending_exam_orders > 0 ? 'color:#dc2626;' : 'color:#0f172a;'">{{ offboardingSummary.pending_exam_orders }}</div>
            <div style="font-size: 11px; color: #64748b;">待办检查单</div>
          </div>
          <div style="padding: 10px 6px; border-radius: 10px; background: #f8fafc; border: 1px solid #e2e8f0; text-align: center;">
            <div style="font-size: 18px; font-weight: 700; color: #0f172a;">{{ offboardingSummary.active_authorizations }}</div>
            <div style="font-size: 11px; color: #64748b;">在途授权</div>
          </div>
          <div style="padding: 10px 6px; border-radius: 10px; background: #f8fafc; border: 1px solid #e2e8f0; text-align: center;">
            <div style="font-size: 18px; font-weight: 700; color: #0f172a;">{{ offboardingSummary.pending_access_requests }}</div>
            <div style="font-size: 11px; color: #64748b;">待审调阅申请</div>
          </div>
          <div style="padding: 10px 6px; border-radius: 10px; background: #f0fdf4; border: 1px solid #bbf7d0; text-align: center;">
            <div style="font-size: 18px; font-weight: 700; color: #15803d;">{{ offboardingSummary.historical_records }}</div>
            <div style="font-size: 11px; color: #166534;">历史留存病历</div>
          </div>
        </div>

        <el-alert
          v-if="resignNeedsForceConfirm"
          type="warning"
          show-icon
          :closable="false"
          class="mt-3"
          title="检测到未完结的临床接诊或待办医技检查单，请确认科室交接完成后勾选下方选项方可继续注销。"
        />
        <el-checkbox v-if="resignNeedsForceConfirm" v-model="resignForceConfirm" class="mt-2">
          已确认临床/检验交接完毕，强制执行离职注销归档
        </el-checkbox>

        <el-form label-position="top" class="mt-3">
          <el-form-item label="离职注销原因" required>
            <el-input v-model="resignReason" type="textarea" :rows="2" maxlength="255" show-word-limit placeholder="如：医生离职、退休、执业注册变更等" />
          </el-form-item>
          <el-form-item label="工作交接说明（选填）">
            <el-input v-model="resignHandoverNote" type="textarea" :rows="2" maxlength="255" show-word-limit placeholder="如：待复诊患者已交接至同科室主任" />
          </el-form-item>
        </el-form>
      </div>
      <template #footer>
        <el-button @click="resignDialogVisible = false">取消</el-button>
        <el-button
          type="danger"
          :loading="submittingResign"
          :disabled="resignNeedsForceConfirm && !resignForceConfirm"
          @click="submitAdminResign"
        >
          确认办理离职注销
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, watch, h } from 'vue'
import { Plus, User, Search, Refresh, View, FirstAidKit, UserFilled, Management, Tickets, ArrowDown } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox, ElButton } from 'element-plus'
import axios from 'axios'
import { listUsersApi, updateUserStatusApi, createUserApi, updateUserApi, unlockUserApi, resetUserPasswordApi, listHospitalsApi, listDepartmentsApi, getUserOffboardingSummaryApi, resignUserApi } from '../../api'
import type { OffboardingWorkloadSummary } from '@/types'
import { useAuthStore } from '../../stores/auth'
import { useHospitalDirectoryStore } from '@/stores/hospitalDirectory'
import { validatePasswordStrength, isErrorToastShown, extractApiErrorMessage } from '@/utils/passwordPolicy'
import { copyTextToClipboard } from '@/utils/hashFormatters'

const auth = useAuthStore()
const hospitalStore = useHospitalDirectoryStore()
const users = ref<any[]>([])
const hospitalsList = ref<any[]>([])
const departmentsList = ref<any[]>([])
const loading = ref(false)
const creatingUser = ref(false)
const updatingUser = ref(false)
const dialogVisible = ref(false)
const editDialogVisible = ref(false)
const drawerVisible = ref(false)
const selectedUser = ref<any>(null)

const activeRoleTab = ref('ALL')
const searchKeyword = ref('')
const statusFilter = ref('')
const page = ref(1)
const pageSize = ref(20)
const total = ref(0)
const roleCounts = ref<Record<string, number>>({})
let searchDebounceTimer: ReturnType<typeof setTimeout> | null = null
let loadSeq = 0

const form = ref({
  username: '',
  password: '',
  real_name: '',
  role: 'doctor',
  hospital_id: 1 as number | undefined,
  department_id: 2 as number | undefined,
  title: '主治医师',
  phone: '',
  id_card: '',
})

const editForm = ref({
  id: 0,
  username: '',
  role: 'doctor',
  real_name: '',
  hospital_id: 0 as number | undefined,
  department_id: 0 as number | undefined,
  title: '',
  phone: '',
  id_card: '',
})

const totalAllCount = computed(() => {
  if (typeof roleCounts.value.total === 'number') return roleCounts.value.total
  return total.value || users.value.length
})
const doctorCount = computed(() => roleCounts.value.doctor ?? users.value.filter(u => u.role === 'doctor').length)
const technicianCount = computed(() => roleCounts.value.technician ?? users.value.filter(u => u.role === 'technician').length)
const patientCount = computed(() => roleCounts.value.patient ?? users.value.filter(u => u.role === 'patient').length)
const supervisorCount = computed(() => roleCounts.value.supervisor ?? users.value.filter(u => u.role === 'supervisor').length)
const adminCount = computed(() => roleCounts.value.admin ?? users.value.filter(u => u.role === 'admin').length)

const filteredCreateDepartments = computed(() => {
  if (!form.value.hospital_id) return []
  return departmentsList.value.filter(d => d.hospital_id === form.value.hospital_id)
})

const filteredEditDepartments = computed(() => {
  if (!editForm.value.hospital_id) return []
  return departmentsList.value.filter(d => d.hospital_id === editForm.value.hospital_id)
})

function isUserLocked(u: any): boolean {
  if (!u?.locked_until) return false
  const ts = new Date(u.locked_until).getTime()
  return Number.isFinite(ts) && ts > Date.now()
}

function onCreateRoleChange(role: string) {
  if (role === 'doctor' || role === 'technician') {
    const enabledHosp = hospitalsList.value.find(h => h.status !== 0)
    form.value.hospital_id = enabledHosp?.id ?? undefined
    const matchedDepts = form.value.hospital_id
      ? departmentsList.value.filter(d => d.hospital_id === form.value.hospital_id)
      : []
    form.value.department_id = matchedDepts[0]?.id ?? undefined
    form.value.title = role === 'technician' ? '主管检验技师' : '主治医师'
  } else {
    form.value.hospital_id = 0
    form.value.department_id = 0
    form.value.title = ''
  }
}

function onCreateHospitalChange() {
  const firstDept = filteredCreateDepartments.value[0]
  form.value.department_id = firstDept ? firstDept.id : undefined
}

function onEditHospitalChange() {
  const firstDept = filteredEditDepartments.value[0]
  editForm.value.department_id = firstDept ? firstDept.id : undefined
}

function maskPhone(phone?: string) {
  if (!phone) return '-'
  const s = String(phone).trim()
  if (s.length < 7) return s
  return `${s.slice(0, 3)}****${s.slice(-4)}`
}

function maskIdCard(id?: string) {
  if (!id) return '-'
  const s = String(id).trim()
  if (s.length < 10) return s
  return `${s.slice(0, 6)}********${s.slice(-4)}`
}

async function loadDictData() {
  try {
    const [hRes, dRes]: any = await Promise.all([listHospitalsApi(), listDepartmentsApi()])
    if (hRes?.code === 200 && Array.isArray(hRes.data)) {
      hospitalsList.value = hRes.data
    }
    if (dRes?.code === 200 && Array.isArray(dRes.data)) {
      departmentsList.value = dRes.data
    }
  } catch (err) {
    console.warn('加载医院/科室字典失败:', err)
  }
}

onMounted(() => {
  loadUsers()
  loadDictData()
})

onUnmounted(() => {
  if (searchDebounceTimer !== null) {
    clearTimeout(searchDebounceTimer)
    searchDebounceTimer = null
  }
})

watch([activeRoleTab, statusFilter], () => {
  page.value = 1
  loadUsers()
})

watch(searchKeyword, () => {
  if (searchDebounceTimer !== null) {
    clearTimeout(searchDebounceTimer)
  }
  searchDebounceTimer = setTimeout(() => {
    page.value = 1
    loadUsers()
  }, 300)
})

function handlePageSizeChange() {
  page.value = 1
  loadUsers()
}

async function loadUsers() {
  const seq = ++loadSeq
  loading.value = true
  try {
    const params = {
      page: page.value,
      page_size: pageSize.value,
      role: activeRoleTab.value !== 'ALL' ? activeRoleTab.value : undefined,
      status: statusFilter.value || undefined,
      keyword: searchKeyword.value.trim() || undefined,
    }
    const res: any = await listUsersApi(params)
    if (seq !== loadSeq) return
    if (res.code === 200) {
      if (Array.isArray(res.data)) {
        users.value = res.data
        total.value = res.data.length
      } else if (res.data && Array.isArray(res.data.list)) {
        users.value = res.data.list
        total.value = Number(res.data.total ?? res.data.list.length)
        if (res.data.role_counts && typeof res.data.role_counts === 'object') {
          roleCounts.value = res.data.role_counts
        }
      } else {
        users.value = []
        total.value = 0
      }
    }
  } catch (err: unknown) {
    if (seq !== loadSeq) return
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '获取用户列表失败'))
    }
  } finally {
    if (seq === loadSeq) {
      loading.value = false
    }
  }
}

function formatHospCode(user: any): string {
  if (user?.hospital_no) return user.hospital_no
  const matched = hospitalsList.value.find(h => h.id === user?.hospital_id)
  if (matched?.hospital_no) return matched.hospital_no
  return user?.hospital_id ? `ID-${user.hospital_id}` : '-'
}

function formatHospName(hId?: number) {
  if (!hId) return '-'
  const matched = hospitalsList.value.find(h => h.id === hId)
  if (matched?.name) return matched.name
  return hospitalStore.resolveName(hId)
}

function formatRoleLabel(role: string) {
  if (role === 'doctor') return '临床医生'
  if (role === 'technician') return '医技人员'
  if (role === 'patient') return '就诊患者'
  if (role === 'supervisor') return '监管审计员'
  if (role === 'admin') return '系统管理员'
  return role
}

function getRoleTag(role: string) {
  if (role === 'doctor') return 'primary'
  if (role === 'technician') return 'info'
  if (role === 'patient') return 'success'
  if (role === 'supervisor') return 'warning'
  return 'danger'
}

function formatTime(t?: string) {
  if (!t) return '-'
  return t.substring(0, 19).replace('T', ' ')
}

function openUserDrawer(row: any) {
  selectedUser.value = row
  drawerVisible.value = true
}

function openCreateDialog() {
  const initRole = activeRoleTab.value !== 'ALL' ? activeRoleTab.value : 'doctor'
  const isClinical = initRole === 'doctor' || initRole === 'technician'
  const defaultHosp = isClinical ? hospitalsList.value.find(h => h.status !== 0) : undefined
  const defaultHospId = defaultHosp?.id ?? (isClinical ? undefined : 0)
  const defaultDept = isClinical && defaultHospId
    ? departmentsList.value.find(d => d.hospital_id === defaultHospId)
    : undefined
  form.value = {
    username: '',
    password: '',
    real_name: '',
    role: initRole,
    hospital_id: defaultHospId,
    department_id: isClinical ? defaultDept?.id : 0,
    title: initRole === 'doctor' ? '主治医师' : initRole === 'technician' ? '主管检验技师' : '',
    phone: '',
    id_card: '',
  }
  dialogVisible.value = true
}

function openEditDialog(user: any) {
  if (!user || !user.id) return
  const isClinical = user.role === 'doctor' || user.role === 'technician'
  editForm.value = {
    id: user.id,
    username: user.username || '',
    role: user.role || 'doctor',
    real_name: user.real_name || '',
    hospital_id: isClinical ? (user.hospital_id || undefined) : 0,
    department_id: isClinical ? (user.department_id || undefined) : 0,
    title: isClinical ? (user.title || '') : '',
    phone: user.phone || '',
    id_card: user.id_card || '',
  }
  editDialogVisible.value = true
}

async function submitEditUser() {
  if (!editForm.value.real_name.trim()) {
    ElMessage.warning('真实姓名不能为空')
    return
  }
  const isClinical = editForm.value.role === 'doctor' || editForm.value.role === 'technician'
  if (isClinical && !editForm.value.hospital_id) {
    ElMessage.warning('临床医生与医技人员必须绑定所属医疗机构')
    return
  }
  if (editForm.value.role === 'technician' && !editForm.value.department_id) {
    ElMessage.warning('医技人员账号必须绑定所属检验/影像科室')
    return
  }
  updatingUser.value = true
  try {
    const payload = {
      real_name: editForm.value.real_name.trim(),
      phone: editForm.value.phone.trim(),
      id_card: editForm.value.id_card.trim(),
      hospital_id: isClinical ? (editForm.value.hospital_id || 0) : 0,
      department_id: isClinical ? (editForm.value.department_id || 0) : 0,
      title: isClinical ? editForm.value.title.trim() : '',
    }
    const res = await updateUserApi(editForm.value.id, payload)
    if (res.code === 200) {
      ElMessage.success('用户资料更新成功')
      editDialogVisible.value = false
      if (selectedUser.value && selectedUser.value.id === editForm.value.id && res.data) {
        selectedUser.value = res.data
      }
      loadUsers()
    } else {
      ElMessage.error(res?.message || '更新用户资料失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '更新用户资料失败'))
    }
  } finally {
    updatingUser.value = false
  }
}

// ── 离职注销归档弹窗逻辑 ───────────────────────────
const resignDialogVisible = ref(false)
const resignTarget = ref<any>(null)
const offboardingSummary = ref<OffboardingWorkloadSummary | null>(null)
const loadingOffboardingSummary = ref(false)
const resignReason = ref('')
const resignHandoverNote = ref('')
const resignForceConfirm = ref(false)
const submittingResign = ref(false)

const resignNeedsForceConfirm = computed(() => {
  if (!resignTarget.value || !offboardingSummary.value) return false
  if (offboardingSummary.value.pending_encounters > 0) return true
  if (resignTarget.value.role === 'technician' && offboardingSummary.value.pending_exam_orders > 0) return true
  return false
})

async function openResignDialog(user: any) {
  if (!user || !user.id) return
  resignTarget.value = user
  resignReason.value = ''
  resignHandoverNote.value = ''
  resignForceConfirm.value = false
  offboardingSummary.value = null
  resignDialogVisible.value = true
  loadingOffboardingSummary.value = true
  try {
    const res = await getUserOffboardingSummaryApi(user.id)
    if (res.code === 200 && res.data) {
      offboardingSummary.value = res.data
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '获取待交接工作量失败'))
    }
  } finally {
    loadingOffboardingSummary.value = false
  }
}

async function submitAdminResign() {
  if (!resignTarget.value) return
  const reason = resignReason.value.trim()
  if (reason.length < 2) {
    ElMessage.warning('请填写离职注销原因（至少 2 个字）')
    return
  }
  submittingResign.value = true
  try {
    const res = await resignUserApi(resignTarget.value.id, {
      reason,
      handover_note: resignHandoverNote.value.trim(),
      force_confirm: resignForceConfirm.value,
    })
    if (res.code === 200) {
      ElMessage.success(res.message || '已办理离职注销归档')
      resignDialogVisible.value = false
      drawerVisible.value = false
      loadUsers()
    } else {
      ElMessage.error(res.message || '办理离职注销失败')
    }
  } catch (err: unknown) {
    const payload = (axios.isAxiosError(err) ? err.response?.data : err) as
      | { code?: number; data?: { require_handover_confirm?: boolean; summary?: OffboardingWorkloadSummary }; message?: string }
      | undefined
    if (payload?.data?.require_handover_confirm && payload.data.summary) {
      offboardingSummary.value = payload.data.summary
      ElMessage.warning(payload.message || '存在未完结工作量，请勾选确认交接后再继续')
      return
    }
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '办理离职注销失败'))
    }
  } finally {
    submittingResign.value = false
  }
}

async function handleUnlockUser(user: any) {
  if (!user || !user.id) return
  try {
    const res = await unlockUserApi(user.id)
    if (res.code === 200) {
      ElMessage.success(res.message || `已解除用户 ${user.username} 的登录锁定`)
      if (selectedUser.value && selectedUser.value.id === user.id) {
        selectedUser.value.locked_until = null
      }
      loadUsers()
    } else {
      ElMessage.error(res?.message || '解除锁定失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '解除锁定失败'))
    }
  }
}

function getDialogRoleText(role: string) {
  if (role === 'doctor') return '执业医生建档'
  if (role === 'technician') return '医技人员建档'
  if (role === 'patient') return '患者实名建档'
  if (role === 'supervisor') return '监管审计员授权'
  return '系统管理员'
}

function getDialogAlertTitle(role: string) {
  if (role === 'doctor') return '医生执业账号专设机制'
  if (role === 'technician') return '医技检验/影像账号职责隔离机制'
  if (role === 'patient') return '就诊患者实名开卡机制'
  if (role === 'supervisor') return '监管合规委派机制'
  return '系统运维管理账号'
}

function getDialogAlertDesc(role: string) {
  if (role === 'doctor') {
    return '根据卫健可信医疗数据规范，临床医生账号涉及处方权与跨机构急救病历解密，必须由管理员核验执业医师资格证后在此录入开设。'
  }
  if (role === 'technician') {
    return '医技人员账号必须绑定所属医院及检验/影像科室，仅开放本院检查申请单接单与报告回传权限，系统严格隔离临床诊疗、跨院调阅与 AI 问诊功能。'
  }
  if (role === 'patient') {
    return '就诊患者账号基于真实居民身份证建档，关联统一电子健康卡与全网病历档案，支持个人自主知情同意与授权控制。'
  }
  if (role === 'supervisor') {
    return '监管人员账号具备全网就诊与跨机构调阅审计日志穿透核查权限，仅限各级卫生健康委员会授权人员开设。'
  }
  return '系统管理员账号具备平台全局用户维护、安全策略与机构权限配置权。'
}

async function changeStatus(id: number, status: string) {
  const targetUser = users.value.find(u => u.id === id) || selectedUser.value
  if (status === 'DISABLED' || status === 'RESTRICTED') {
    const actionLabel = status === 'DISABLED' ? '停用该账号' : '限制该医生跨院与急救破窗权限'
    const userNameText = targetUser ? `${targetUser.real_name || targetUser.username}（@${targetUser.username}）` : `用户 #${id}`
    try {
      await ElMessageBox.confirm(
        `确认对 ${userNameText} 执行「${actionLabel}」操作吗？变更后权限将立即生效。`,
        '高危账号状态变更确认',
        {
          confirmButtonText: '确认执行',
          cancelButtonText: '取消',
          type: 'warning',
        }
      )
    } catch {
      return
    }
  }

  try {
    const res: any = await updateUserStatusApi(id, status)
    if (res.code === 200) {
      ElMessage.success('账号状态变更成功！')
      if (selectedUser.value && selectedUser.value.id === id) {
        selectedUser.value.status = status
      }
      loadUsers()
    } else {
      ElMessage.error(res?.message || '账号状态变更失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '变更失败'))
    }
  }
}

function handleUserRowCommand(cmd: string, row: any) {
  switch (cmd) {
    case 'edit':
      openEditDialog(row)
      break
    case 'restrict':
      changeStatus(row.id, 'RESTRICTED')
      break
    case 'normal':
    case 'enable':
      changeStatus(row.id, 'NORMAL')
      break
    case 'disable':
      changeStatus(row.id, 'DISABLED')
      break
    case 'unlock':
      handleUnlockUser(row)
      break
    case 'reset_pwd':
      handleResetPassword(row)
      break
    case 'resign':
      openResignDialog(row)
      break
  }
}

async function showTempPasswordModal(
  username: string,
  tempPassword: string,
  notice?: string,
  title = '一次性临时密码已生成'
) {
  const copyCredential = async () => {
    const ok = await copyTextToClipboard(tempPassword)
    if (ok) {
      ElMessage.success(`已复制用户 ${username} 的临时密码到剪贴板`)
    } else {
      ElMessage.warning('当前浏览器暂不支持自动复制，请手动选中临时密码复制')
    }
  }

  await ElMessageBox.alert(
    h('div', { style: 'line-height: 1.7;' }, [
      h(
        'p',
        { style: 'margin: 0 0 10px; color: #b45309; font-weight: 600;' },
        notice || '⚠️ 安全提示：该临时密码仅展示这一次，关闭弹窗后无法再次查看，请立即复制交付用户。'
      ),
      h(
        'div',
        {
          style:
            'background: #f8fafc; border: 1px solid #cbd5e1; border-radius: 8px; padding: 12px 14px; display: flex; flex-direction: column; gap: 8px;',
        },
        [
          h('div', [
            h('span', { style: 'color: #64748b;' }, '登录账号：'),
            h('strong', { style: 'font-family: monospace; color: #0f172a;' }, username),
          ]),
          h('div', { style: 'display: flex; align-items: center; justify-content: space-between; gap: 10px;' }, [
            h('div', [
              h('span', { style: 'color: #64748b;' }, '临时密码：'),
              h(
                'code',
                {
                  style:
                    'font-size: 16px; font-weight: 700; letter-spacing: 1px; color: #0369a1; background: #e0f2fe; padding: 2px 8px; border-radius: 4px; user-select: all;',
                },
                tempPassword
              ),
            ]),
            h(
              ElButton,
              { type: 'primary', size: 'small', onClick: copyCredential },
              () => '一键复制密码'
            ),
          ]),
        ]
      ),
      h(
        'p',
        { style: 'margin: 10px 0 0; font-size: 12px; color: #64748b;' },
        '安全策略提醒：仅展示这一次，请立即复制交付用户；用户使用临时密码登录后系统将引导其尽快修改密码。'
      ),
    ]),
    title,
    {
      confirmButtonText: '我已妥善记录并关闭',
      type: 'warning',
      closeOnClickModal: false,
      closeOnPressEscape: false,
      showClose: false,
    }
  )
}

async function handleResetPassword(user: any) {
  if (!user || !user.id) return
  if (user.id === auth.user?.id) {
    ElMessage.warning('禁止通过重置接口重置当前登录自身密码，请前往个人中心修改')
    return
  }
  const userLabel = `${user.real_name || user.username}（@${user.username}）`
  try {
    await ElMessageBox.confirm(
      `确认重置用户 ${userLabel} 的登录密码吗？重置后系统将生成 10 位高强度随机临时密码，同时立即吊销该用户所有旧会话并清除密码错误锁定。`,
      '重置用户密码确认',
      {
        confirmButtonText: '确认重置',
        cancelButtonText: '取消',
        type: 'warning',
      }
    )
  } catch {
    return
  }

  try {
    const res = await resetUserPasswordApi(user.id)
    if (res.code === 200) {
      const tempPwd = res.data?.temp_password
      if (tempPwd) {
        await showTempPasswordModal(
          res.data?.username || user.username,
          tempPwd,
          res.data?.notice,
          '登录密码重置成功（一次性临时密码）'
        )
      } else {
        ElMessage.success(res.message || '用户密码已成功重置')
      }
    } else {
      ElMessage.error(res?.message || '重置密码失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '重置密码失败'))
    }
  }
}

async function submitAddUser() {
  if (!form.value.username || !form.value.real_name || !form.value.id_card || !form.value.phone) {
    ElMessage.warning('请填写完整的用户名、姓名、身份证号与联系电话')
    return
  }
  if (form.value.role === 'technician' && (!form.value.hospital_id || !form.value.department_id)) {
    ElMessage.warning('医技人员账号必须绑定所属医疗机构与检验/影像科室')
    return
  }
  if (form.value.password && form.value.password.trim()) {
    const pwdErr = validatePasswordStrength(form.value.password)
    if (pwdErr) {
      ElMessage.warning(pwdErr)
      return
    }
  }
  creatingUser.value = true
  try {
    const isClinical = form.value.role === 'doctor' || form.value.role === 'technician'
    const payload = {
      username: form.value.username.trim(),
      password: form.value.password,
      real_name: form.value.real_name.trim(),
      role: form.value.role,
      phone: form.value.phone.trim(),
      id_card: form.value.id_card.trim(),
      hospital_id: isClinical ? (form.value.hospital_id || 0) : 0,
      department_id: isClinical ? (form.value.department_id || 0) : 0,
      title: isClinical ? form.value.title : '',
    }
    const res = await createUserApi(payload)
    if (res.code === 200) {
      const createdUsername = res.data?.user?.username || form.value.username
      const tempPwd = res.data?.temp_password
      const notice = res.data?.notice
      dialogVisible.value = false
      loadUsers()
      if (tempPwd) {
        await showTempPasswordModal(
          createdUsername,
          tempPwd,
          notice,
          '用户账号创建成功（一次性临时密码）'
        )
      } else {
        ElMessage.success('用户账号创建成功！')
      }
    } else {
      ElMessage.error(res?.message || '创建失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(extractApiErrorMessage(err, '创建失败'))
    }
  } finally {
    creatingUser.value = false
  }
}
</script>

<style scoped>
.user-mgmt-page {
  max-width: 1400px;
  margin: 0 auto;
  padding: 4px;
}

.stats-grid {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 12px;
}

@media (max-width: 1080px) {
  .stats-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}

@media (max-width: 768px) {
  .stats-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px;
  }
  .hero-header {
    flex-direction: column;
    align-items: stretch;
    gap: 10px;
  }
  .toolbar-wrapper {
    flex-direction: column;
    align-items: stretch;
    gap: 10px;
  }
  .role-tabs-group {
    overflow-x: auto;
    max-width: 100%;
  }
  .filter-controls {
    flex-wrap: wrap;
    width: 100%;
  }
  .filter-controls :deep(.el-select),
  .filter-controls :deep(.el-input) {
    width: 100% !important;
  }
}

.stat-card.teal {
  --stat-accent: #0d9488;
}
.stat-card.teal .stat-icon {
  background: #f0fdfa;
  color: #0d9488;
}

.stat-card.is-clickable {
  cursor: pointer;
}

.stat-card.is-active-stat {
  border-color: var(--mt-primary, #0284c7);
  background: #f8fcff;
  box-shadow: 0 0 0 2px rgba(2, 132, 199, 0.12), var(--mt-shadow-card);
}

.hero-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 14px;
}

.header-left {
  display: flex;
  align-items: center;
  gap: 12px;
}

.header-icon-ring {
  width: 38px;
  height: 38px;
  border-radius: 9px;
  background: #f0f9ff;
  border: 1px solid #bae6fd;
  color: #0284c7;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 18px;
}

.page-title {
  font-size: 20px;
  font-weight: 750;
  color: #0f172a;
}

.page-sub {
  font-size: 13px;
  color: #64748b;
  margin-top: 2px;
}

.mgmt-card {
  border-radius: var(--mt-radius-md, 10px);
  border: 1px solid #e2e8f0;
}

.toolbar-wrapper {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 16px;
  flex-wrap: wrap;
  gap: 12px;
}

.filter-controls {
  display: flex;
  align-items: center;
  gap: 12px;
}

.user-cell {
  display: flex;
  align-items: center;
  gap: 10px;
}

.user-avatar-tag {
  width: 34px;
  height: 34px;
  border-radius: 8px;
  background: #f1f5f9;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 16px;
  flex-shrink: 0;
}

.user-avatar-tag.doctor { background: #eff6ff; }
.user-avatar-tag.patient { background: #ecfdf5; }
.user-avatar-tag.supervisor { background: #fef3c7; }
.user-avatar-tag.admin { background: #fee2e2; }

.user-name-col {
  display: flex;
  flex-direction: column;
}

.user-real-name {
  color: #1e293b;
  font-size: 0.92rem;
}

.mono {
  font-family: var(--mt-font-mono, monospace);
}

/* 抽屉样式 */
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

/* 修复表格右侧固定列 fixed="right" 样式污染与绿色垂直割裂线 */
:deep(.el-table__fixed-right) {
  background: #ffffff !important;
  box-shadow: -4px 0 12px rgba(15, 23, 42, 0.05) !important;
}
:deep(.el-table__fixed-right::before) {
  display: none !important;
}
:deep(.el-table__fixed-right-patch) {
  background: #ffffff !important;
  border-bottom: 1px solid #f1f5f9 !important;
}
:deep(.el-table__fixed-right .el-table__cell) {
  background: #ffffff !important;
}
:deep(.el-table__body tr:hover > td.el-table__fixed-right-column) {
  background-color: #f8fafc !important;
}
</style>
