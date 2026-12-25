<template>
  <div>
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

        <template v-if="form.role === 'doctor' || form.role === 'technician'">
          <el-row :gutter="12">
            <el-col :span="12">
              <el-form-item label="执业机构" required>
                <el-select v-model="form.hospital_id" style="width: 100%;" filterable @change="onCreateHospitalChange">
                  <el-option
                    v-for="h in hospitals"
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
                  <el-option v-for="d in filteredCreateDepartments" :key="d.id" :label="d.name" :value="d.id" />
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

    <!-- 编辑用户资料对话框 -->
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
                    v-for="h in hospitals"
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
                  <el-option v-for="d in filteredEditDepartments" :key="d.id" :label="d.name" :value="d.id" />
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
import { ref, computed, h } from 'vue'
import { ElMessage, ElMessageBox, ElButton } from 'element-plus'
import axios from 'axios'
import {
  createUserApi,
  updateUserApi,
  getUserOffboardingSummaryApi,
  resignUserApi,
} from '@/api'
import { validatePasswordStrength, isErrorToastShown, extractApiErrorMessage } from '@/utils/passwordPolicy'
import { copyTextToClipboard } from '@/utils/clipboardToast'
import type {
  Department,
  Hospital,
  OffboardingWorkloadSummary,
  User,
  UserRole,
} from '@/types'

const props = defineProps<{
  hospitals: Hospital[]
  departments: Department[]
  formatRoleLabel: (role: string) => string
}>()

const emit = defineEmits<{
  (e: 'saved', updatedUser?: User): void
  (e: 'resigned'): void
}>()

const dialogVisible = ref(false)
const editDialogVisible = ref(false)
const creatingUser = ref(false)
const updatingUser = ref(false)

const form = ref({
  username: '',
  password: '',
  real_name: '',
  role: 'doctor' as UserRole,
  hospital_id: undefined as number | undefined,
  department_id: undefined as number | undefined,
  title: '主治医师',
  phone: '',
  id_card: '',
})

const editForm = ref({
  id: 0,
  username: '',
  role: 'doctor' as UserRole,
  real_name: '',
  hospital_id: undefined as number | undefined,
  department_id: undefined as number | undefined,
  title: '',
  phone: '',
  id_card: '',
})

const resignDialogVisible = ref(false)
const resignTarget = ref<User | null>(null)
const offboardingSummary = ref<OffboardingWorkloadSummary | null>(null)
const loadingOffboardingSummary = ref(false)
const resignReason = ref('')
const resignHandoverNote = ref('')
const resignForceConfirm = ref(false)
const submittingResign = ref(false)

const filteredCreateDepartments = computed(() =>
  form.value.hospital_id ? props.departments.filter((d) => d.hospital_id === form.value.hospital_id) : [],
)

const filteredEditDepartments = computed(() =>
  editForm.value.hospital_id ? props.departments.filter((d) => d.hospital_id === editForm.value.hospital_id) : [],
)

const resignNeedsForceConfirm = computed(() => {
  if (!resignTarget.value || !offboardingSummary.value) return false
  if (offboardingSummary.value.pending_encounters > 0) return true
  if (resignTarget.value.role === 'technician' && offboardingSummary.value.pending_exam_orders > 0) return true
  return false
})

function onCreateRoleChange(role: UserRole): void {
  if (role === 'doctor' || role === 'technician') {
    const enabledHosp = props.hospitals.find((h) => h.status !== 0)
    form.value.hospital_id = enabledHosp?.id ?? undefined
    const matchedDepts = form.value.hospital_id
      ? props.departments.filter((d) => d.hospital_id === form.value.hospital_id)
      : []
    form.value.department_id = matchedDepts[0]?.id ?? undefined
    form.value.title = role === 'technician' ? '主管检验技师' : '主治医师'
  } else {
    form.value.hospital_id = 0
    form.value.department_id = 0
    form.value.title = ''
  }
}

function onCreateHospitalChange(): void {
  const firstDept = filteredCreateDepartments.value[0]
  form.value.department_id = firstDept ? firstDept.id : undefined
}

function onEditHospitalChange(): void {
  const firstDept = filteredEditDepartments.value[0]
  editForm.value.department_id = firstDept ? firstDept.id : undefined
}

function getDialogRoleText(role: string): string {
  if (role === 'doctor') return '执业医生建档'
  if (role === 'technician') return '医技人员建档'
  if (role === 'patient') return '患者实名建档'
  if (role === 'supervisor') return '监管审计员授权'
  return '系统管理员'
}

function getDialogAlertTitle(role: string): string {
  if (role === 'doctor') return '医生执业账号专设机制'
  if (role === 'technician') return '医技检验/影像账号职责隔离机制'
  if (role === 'patient') return '就诊患者实名开卡机制'
  if (role === 'supervisor') return '监管合规委派机制'
  return '系统运维管理账号'
}

function getDialogAlertDesc(role: string): string {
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

async function showTempPasswordModal(
  username: string,
  tempPassword: string,
  notice?: string,
  title = '一次性临时密码已生成',
): Promise<void> {
  const copyCredential = async (): Promise<void> => {
    const ok = await copyTextToClipboard(tempPassword)
    ElMessage[ok ? 'success' : 'warning'](
      ok ? `已复制用户 ${username} 的临时密码到剪贴板` : '当前浏览器暂不支持自动复制，请手动选中临时密码复制',
    )
  }

  await ElMessageBox.alert(
    h('div', { style: 'line-height: 1.7;' }, [
      h(
        'p',
        { style: 'margin: 0 0 10px; color: #b45309; font-weight: 600;' },
        notice || '⚠️ 安全提示：该临时密码仅展示这一次，关闭弹窗后无法再次查看，请立即复制交付用户。',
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
                tempPassword,
              ),
            ]),
            h(ElButton, { type: 'primary', size: 'small', onClick: copyCredential }, () => '一键复制密码'),
          ]),
        ],
      ),
      h(
        'p',
        { style: 'margin: 10px 0 0; font-size: 12px; color: #64748b;' },
        '安全策略提醒：仅展示这一次，请立即复制交付用户；用户使用临时密码登录后系统将引导其尽快修改密码。',
      ),
    ]),
    title,
    {
      confirmButtonText: '我已妥善记录并关闭',
      type: 'warning',
      closeOnClickModal: false,
      closeOnPressEscape: false,
      showClose: false,
    },
  )
}

function openCreateDialog(activeRoleTab: string): void {
  const initRole: UserRole =
    activeRoleTab !== 'ALL' &&
    (activeRoleTab === 'doctor' ||
      activeRoleTab === 'technician' ||
      activeRoleTab === 'patient' ||
      activeRoleTab === 'supervisor' ||
      activeRoleTab === 'admin')
      ? activeRoleTab
      : 'doctor'
  const isClinical = initRole === 'doctor' || initRole === 'technician'
  const defaultHosp = isClinical ? props.hospitals.find((h) => h.status !== 0) : undefined
  const defaultHospId = defaultHosp?.id ?? (isClinical ? undefined : 0)
  const defaultDept = isClinical && defaultHospId
    ? props.departments.find((d) => d.hospital_id === defaultHospId)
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

function openEditDialog(user: User): void {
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

async function openResignDialog(user: User): Promise<void> {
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
    if (res.code === 200 && res.data) offboardingSummary.value = res.data
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) ElMessage.error(extractApiErrorMessage(err, '获取待交接工作量失败'))
  } finally {
    loadingOffboardingSummary.value = false
  }
}

async function submitAddUser(): Promise<void> {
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
    const res = await createUserApi({
      username: form.value.username.trim(),
      password: form.value.password,
      real_name: form.value.real_name.trim(),
      role: form.value.role,
      phone: form.value.phone.trim(),
      id_card: form.value.id_card.trim(),
      hospital_id: isClinical ? (form.value.hospital_id || 0) : 0,
      department_id: isClinical ? (form.value.department_id || 0) : 0,
      title: isClinical ? form.value.title : '',
    })
    if (res.code === 200) {
      const createdUsername = res.data?.user?.username || form.value.username
      const tempPwd = res.data?.temp_password
      const notice = res.data?.notice
      dialogVisible.value = false
      emit('saved')
      if (tempPwd) {
        await showTempPasswordModal(createdUsername, tempPwd, notice, '用户账号创建成功（一次性临时密码）')
      } else {
        ElMessage.success('用户账号创建成功！')
      }
    } else {
      ElMessage.error(res?.message || '创建失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) ElMessage.error(extractApiErrorMessage(err, '创建失败'))
  } finally {
    creatingUser.value = false
  }
}

async function submitEditUser(): Promise<void> {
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
    const res = await updateUserApi(editForm.value.id, {
      real_name: editForm.value.real_name.trim(),
      phone: editForm.value.phone.trim(),
      id_card: editForm.value.id_card.trim(),
      hospital_id: isClinical ? (editForm.value.hospital_id || 0) : 0,
      department_id: isClinical ? (editForm.value.department_id || 0) : 0,
      title: isClinical ? editForm.value.title.trim() : '',
    })
    if (res.code === 200) {
      ElMessage.success('用户资料更新成功')
      editDialogVisible.value = false
      emit('saved', res.data)
    } else {
      ElMessage.error(res?.message || '更新用户资料失败')
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) ElMessage.error(extractApiErrorMessage(err, '更新用户资料失败'))
  } finally {
    updatingUser.value = false
  }
}

async function submitAdminResign(): Promise<void> {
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
      emit('resigned')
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
    if (!isErrorToastShown(err)) ElMessage.error(extractApiErrorMessage(err, '办理离职注销失败'))
  } finally {
    submittingResign.value = false
  }
}

defineExpose({ openCreateDialog, openEditDialog, openResignDialog, showTempPasswordModal })
</script>
