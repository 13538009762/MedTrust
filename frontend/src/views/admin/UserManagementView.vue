<template>
  <div class="user-mgmt-page">
    <UserStatsHeader
      v-model:active-role-tab="activeRoleTab"
      :total-all-count="totalAllCount"
      :doctor-count="doctorCount"
      :technician-count="technicianCount"
      :patient-count="patientCount"
      :supervisor-count="supervisorCount"
      :admin-count="adminCount"
      @create="formDialogsRef?.openCreateDialog(activeRoleTab)"
      @refresh="loadUsers"
    />

    <el-card shadow="never" class="mgmt-card">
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

      <el-table v-loading="loading" :data="users" stripe style="width: 100%" class="user-table">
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
              <el-button size="small" type="primary" link :icon="View" @click="openUserDrawer(row)">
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
                      <el-dropdown-item v-if="row.status === 'RESTRICTED'" command="normal">恢复正常</el-dropdown-item>
                      <el-dropdown-item v-else command="restrict" :disabled="row.status === 'DISABLED'">限制跨院</el-dropdown-item>
                    </template>
                    <el-dropdown-item v-if="row.status === 'DISABLED'" command="enable" :disabled="row.username === 'admin'">启用账号</el-dropdown-item>
                    <el-dropdown-item v-else command="disable" :disabled="row.username === 'admin'">停用账号</el-dropdown-item>
                    <el-dropdown-item v-if="isUserLocked(row)" command="unlock">解除登录锁定</el-dropdown-item>
                    <el-dropdown-item command="reset_pwd" divided>
                      <span style="color: #b45309; font-weight: 600;">重置密码</span>
                    </el-dropdown-item>
                    <el-dropdown-item v-if="row.role === 'doctor' || row.role === 'technician' || row.role === 'supervisor'" command="resign">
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

    <UserDetailDrawer
      v-model="drawerVisible"
      :user="selectedUser"
      :current-user-id="auth.user?.id"
      :is-user-locked="isUserLocked"
      :format-hosp-name="formatHospName"
      :format-hosp-code="formatHospCode"
      :format-role-label="formatRoleLabel"
      :format-time="formatTime"
      :mask-phone="maskPhone"
      :mask-id-card="maskIdCard"
      @edit="(u) => formDialogsRef?.openEditDialog(u)"
      @unlock="handleUnlockUser"
      @change-status="changeStatus"
      @resign="(u) => formDialogsRef?.openResignDialog(u)"
      @reset-password="handleResetPassword"
    />

    <UserFormDialogs
      ref="formDialogsRef"
      :hospitals="hospitalsList"
      :departments="departmentsList"
      :format-role-label="formatRoleLabel"
      @saved="handleFormSaved"
      @resigned="handleFormResigned"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, watch } from 'vue'
import { Search, View, ArrowDown } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { listUsersApi, updateUserStatusApi, unlockUserApi, resetUserPasswordApi, listHospitalsApi, listDepartmentsApi } from '@/api'
import { useAuthStore } from '@/stores/auth'
import { useHospitalDirectoryStore } from '@/stores/hospitalDirectory'
import { isErrorToastShown, extractApiErrorMessage } from '@/utils/passwordPolicy'
import { getRoleTagType as getRoleTag, maskIdCardNumber } from '@/utils/userProfileUtils'
import UserStatsHeader from './components/UserStatsHeader.vue'
import UserDetailDrawer from './components/UserDetailDrawer.vue'
import UserFormDialogs from './components/UserFormDialogs.vue'
import type { Department, Hospital, User, UserStatus } from '@/types'

const auth = useAuthStore()
const hospitalStore = useHospitalDirectoryStore()
const users = ref<User[]>([])
const hospitalsList = ref<Hospital[]>([])
const departmentsList = ref<Department[]>([])
const loading = ref(false)
const drawerVisible = ref(false)
const selectedUser = ref<User | null>(null)
const formDialogsRef = ref<InstanceType<typeof UserFormDialogs>>()

const activeRoleTab = ref('ALL')
const searchKeyword = ref('')
const statusFilter = ref('')
const page = ref(1)
const pageSize = ref(20)
const total = ref(0)
const roleCounts = ref<Record<string, number>>({})
let searchDebounceTimer: ReturnType<typeof setTimeout> | null = null
let loadSeq = 0

const totalAllCount = computed(() => (typeof roleCounts.value.total === 'number' ? roleCounts.value.total : total.value || users.value.length))
const doctorCount = computed(() => roleCounts.value.doctor ?? users.value.filter((u) => u.role === 'doctor').length)
const technicianCount = computed(() => roleCounts.value.technician ?? users.value.filter((u) => u.role === 'technician').length)
const patientCount = computed(() => roleCounts.value.patient ?? users.value.filter((u) => u.role === 'patient').length)
const supervisorCount = computed(() => roleCounts.value.supervisor ?? users.value.filter((u) => u.role === 'supervisor').length)
const adminCount = computed(() => roleCounts.value.admin ?? users.value.filter((u) => u.role === 'admin').length)

function isUserLocked(u: User): boolean {
  if (!u?.locked_until) return false
  const ts = new Date(u.locked_until).getTime()
  return Number.isFinite(ts) && ts > Date.now()
}

function maskPhone(phone?: string): string {
  if (!phone) return '-'
  const s = String(phone).trim()
  return s.length < 7 ? s : `${s.slice(0, 3)}****${s.slice(-4)}`
}

function maskIdCard(id?: string): string {
  return maskIdCardNumber(id) || '-'
}

function formatHospCode(user: User): string {
  if (user?.hospital_no) return user.hospital_no
  const matched = hospitalsList.value.find((h) => h.id === user?.hospital_id)
  if (matched?.hospital_no) return matched.hospital_no
  return user?.hospital_id ? `ID-${user.hospital_id}` : '-'
}

function formatHospName(hId?: number): string {
  if (!hId) return '-'
  const matched = hospitalsList.value.find((h) => h.id === hId)
  return matched?.name || hospitalStore.resolveName(hId)
}

function formatRoleLabel(role: string): string {
  if (role === 'doctor') return '临床医生'
  if (role === 'technician') return '医技人员'
  if (role === 'patient') return '就诊患者'
  if (role === 'supervisor') return '监管审计员'
  if (role === 'admin') return '系统管理员'
  return role
}

function formatTime(t?: string): string {
  return t ? t.substring(0, 19).replace('T', ' ') : '-'
}

async function loadDictData(): Promise<void> {
  try {
    const [hRes, dRes] = await Promise.all([listHospitalsApi(), listDepartmentsApi()])
    if (hRes?.code === 200 && Array.isArray(hRes.data)) hospitalsList.value = hRes.data
    if (dRes?.code === 200 && Array.isArray(dRes.data)) departmentsList.value = dRes.data
  } catch (err) {
    console.warn('加载医院/科室字典失败:', err)
  }
}

async function loadUsers(): Promise<void> {
  const seq = ++loadSeq
  loading.value = true
  try {
    const res = await listUsersApi({
      page: page.value,
      page_size: pageSize.value,
      role: activeRoleTab.value !== 'ALL' ? activeRoleTab.value : undefined,
      status: statusFilter.value || undefined,
      keyword: searchKeyword.value.trim() || undefined,
    })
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
    if (!isErrorToastShown(err)) ElMessage.error(extractApiErrorMessage(err, '获取用户列表失败'))
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

function handlePageSizeChange(): void {
  page.value = 1
  void loadUsers()
}

function openUserDrawer(row: User): void {
  selectedUser.value = row
  drawerVisible.value = true
}

function handleFormSaved(updatedUser?: User): void {
  if (updatedUser && selectedUser.value && selectedUser.value.id === updatedUser.id) {
    selectedUser.value = updatedUser
  }
  void loadUsers()
}

function handleFormResigned(): void {
  drawerVisible.value = false
  void loadUsers()
}

async function handleUnlockUser(user: User): Promise<void> {
  if (!user || !user.id) return
  try {
    const res = await unlockUserApi(user.id)
    if (res.code === 200) {
      ElMessage.success(res.message || `已解除用户 ${user.username} 的登录锁定`)
      if (selectedUser.value && selectedUser.value.id === user.id) selectedUser.value.locked_until = null
      void loadUsers()
    } else {
      ElMessage.error(res?.message || '解除锁定失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) ElMessage.error(extractApiErrorMessage(err, '解除锁定失败'))
  }
}

async function changeStatus(id: number, status: UserStatus): Promise<void> {
  const targetUser = users.value.find((u) => u.id === id) || selectedUser.value
  if (status === 'DISABLED' || status === 'RESTRICTED') {
    const actionLabel = status === 'DISABLED' ? '停用该账号' : '限制该医生跨院与急救破窗权限'
    const userNameText = targetUser ? `${targetUser.real_name || targetUser.username}（@${targetUser.username}）` : `用户 #${id}`
    try {
      await ElMessageBox.confirm(
        `确认对 ${userNameText} 执行「${actionLabel}」操作吗？变更后权限将立即生效。`,
        '高危账号状态变更确认',
        { confirmButtonText: '确认执行', cancelButtonText: '取消', type: 'warning' },
      )
    } catch {
      return
    }
  }
  try {
    const res = await updateUserStatusApi(id, status)
    if (res.code === 200) {
      ElMessage.success('账号状态变更成功！')
      if (selectedUser.value && selectedUser.value.id === id) selectedUser.value.status = status
      void loadUsers()
    } else {
      ElMessage.error(res?.message || '账号状态变更失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) ElMessage.error(extractApiErrorMessage(err, '变更失败'))
  }
}

async function handleResetPassword(user: User): Promise<void> {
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
      { confirmButtonText: '确认重置', cancelButtonText: '取消', type: 'warning' },
    )
  } catch {
    return
  }
  try {
    const res = await resetUserPasswordApi(user.id)
    if (res.code === 200) {
      const tempPwd = res.data?.temp_password
      if (tempPwd && formDialogsRef.value) {
        await formDialogsRef.value.showTempPasswordModal(
          res.data?.username || user.username,
          tempPwd,
          res.data?.notice,
          '登录密码重置成功（一次性临时密码）',
        )
      } else {
        ElMessage.success(res.message || '用户密码已成功重置')
      }
    } else {
      ElMessage.error(res?.message || '重置密码失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) ElMessage.error(extractApiErrorMessage(err, '重置密码失败'))
  }
}

function handleUserRowCommand(cmd: string, row: User): void {
  switch (cmd) {
    case 'edit': formDialogsRef.value?.openEditDialog(row); break
    case 'restrict': void changeStatus(row.id, 'RESTRICTED'); break
    case 'normal':
    case 'enable': void changeStatus(row.id, 'NORMAL'); break
    case 'disable': void changeStatus(row.id, 'DISABLED'); break
    case 'unlock': void handleUnlockUser(row); break
    case 'reset_pwd': void handleResetPassword(row); break
    case 'resign': void formDialogsRef.value?.openResignDialog(row); break
  }
}

onMounted(() => {
  void loadUsers()
  void loadDictData()
})

onUnmounted(() => {
  if (searchDebounceTimer !== null) {
    clearTimeout(searchDebounceTimer)
    searchDebounceTimer = null
  }
})

watch([activeRoleTab, statusFilter], () => {
  page.value = 1
  void loadUsers()
})

watch(searchKeyword, () => {
  if (searchDebounceTimer !== null) clearTimeout(searchDebounceTimer)
  searchDebounceTimer = setTimeout(() => {
    page.value = 1
    void loadUsers()
  }, 300)
})
</script>

<style scoped>
.user-mgmt-page { max-width: 1400px; margin: 0 auto; padding: 4px; }
@media (max-width: 768px) {
  .toolbar-wrapper { flex-direction: column; align-items: stretch; gap: 10px; }
  .role-tabs-group { overflow-x: auto; max-width: 100%; }
  .filter-controls { flex-wrap: wrap; width: 100%; }
  .filter-controls :deep(.el-select), .filter-controls :deep(.el-input) { width: 100% !important; }
}
.mgmt-card { border-radius: var(--mt-radius-md, 10px); border: 1px solid #e2e8f0; }
.toolbar-wrapper { display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px; flex-wrap: wrap; gap: 12px; }
.filter-controls { display: flex; align-items: center; gap: 12px; }
.user-cell { display: flex; align-items: center; gap: 10px; }
.user-avatar-tag { width: 34px; height: 34px; border-radius: 8px; background: #f1f5f9; display: flex; align-items: center; justify-content: center; font-size: 16px; flex-shrink: 0; }
.user-avatar-tag.doctor { background: #eff6ff; }
.user-avatar-tag.patient { background: #ecfdf5; }
.user-avatar-tag.supervisor { background: #fef3c7; }
.user-avatar-tag.admin { background: #fee2e2; }
.user-name-col { display: flex; flex-direction: column; }
.user-real-name { color: #1e293b; font-size: 0.92rem; }
.mono { font-family: var(--mt-font-mono, monospace); }
:deep(.el-table__fixed-right) { background: #ffffff !important; box-shadow: -4px 0 12px rgba(15, 23, 42, 0.05) !important; }
:deep(.el-table__fixed-right::before) { display: none !important; }
:deep(.el-table__fixed-right-patch) { background: #ffffff !important; border-bottom: 1px solid #f1f5f9 !important; }
:deep(.el-table__fixed-right .el-table__cell) { background: #ffffff !important; }
:deep(.el-table__body tr:hover > td.el-table__fixed-right-column) { background-color: #f8fafc !important; }
</style>
