<template>
  <div>
    <!-- 编辑个人信息弹窗 -->
    <el-dialog
      v-model="editVisible"
      title="编辑个人档案与联系信息"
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
            :prefix-icon="UserIcon"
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

        <el-form-item v-if="user?.role === 'doctor' || user?.role === 'technician' || user?.role === 'admin'" label="专业职称 / 资质级别">
          <el-input
            v-model="editForm.title"
            :disabled="user?.role === 'doctor' || user?.role === 'technician'"
            placeholder="如：主任医师、副主任医师、主治医师、主管检验技师"
          />
          <div v-if="user?.role === 'doctor' || user?.role === 'technician'" class="form-tip">
            执业/医技职称涉及科室业务资质权限，由医院管理员统一核定，不可自行修改
          </div>
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="editVisible = false">取 消</el-button>
        <el-button type="primary" :loading="savingProfile" @click="handleSaveProfile">
          保 存 并 同 步 生 效
        </el-button>
      </template>
    </el-dialog>

    <!-- 修改登录密码弹窗 -->
    <el-dialog
      v-model="passVisible"
      title="修改登录密码"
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

    <!-- 修改跨院病历调阅专属密钥弹窗 -->
    <el-dialog
      v-model="medicalKeyVisible"
      title="修改跨院病历调阅专属密钥"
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
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { User as UserIcon, Lock, CreditCard, Iphone, Key } from '@element-plus/icons-vue'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { updateProfileApi, updatePasswordApi, updateMedicalKeyApi } from '@/api'
import type { User } from '@/types'
import { validatePasswordStrength, isErrorToastShown, extractApiErrorMessage } from '@/utils/passwordPolicy'

const props = defineProps<{
  user: User | null
  isGovernedStaff: boolean
}>()

const emit = defineEmits<{
  (e: 'user-updated', user: User): void
  (e: 'password-changed', payload: { token?: string; user?: User }): void
  (e: 'medical-key-updated'): void
  (e: 'jump-identity-request'): void
}>()

const editVisible = defineModel<boolean>('editVisible', { default: false })
const passVisible = defineModel<boolean>('passVisible', { default: false })
const medicalKeyVisible = defineModel<boolean>('medicalKeyVisible', { default: false })

const ID_CARD_REGEX = /^[1-9]\d{5}(19|20)\d{2}(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])\d{3}[\dXx]$/
const PHONE_REGEX = /^1[3-9]\d{9}$/

const editFormRef = ref<FormInstance>()
const savingProfile = ref(false)
const editForm = ref({ real_name: '', phone: '', id_card: '', title: '' })

const editRules = computed<FormRules>(() => {
  const isPatient = props.user?.role === 'patient'
  const governed = props.isGovernedStaff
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
              if (!trimmed || ID_CARD_REGEX.test(trimmed)) callback()
              else callback(new Error('请输入合法的18位居民身份证号码，或留空'))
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
  if (!props.user) return
  editForm.value = {
    real_name: props.user.real_name || '',
    phone: props.user.phone || '',
    id_card: props.user.id_card || '',
    title: props.user.title || '',
  }
  editVisible.value = true
}

function jumpToIdentityRequest() {
  editVisible.value = false
  emit('jump-identity-request')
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
    const payload = props.isGovernedStaff ? { phone: editForm.value.phone.trim() } : editForm.value
    const res = await updateProfileApi(payload)
    if (res.code === 200 && res.data) {
      ElMessage.success('个人档案信息更新成功！')
      emit('user-updated', res.data)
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

const savingPass = ref(false)
const passForm = ref({ old_password: '', new_password: '', confirm_password: '' })

function resetPassForm() {
  passForm.value = { old_password: '', new_password: '', confirm_password: '' }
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
      emit('password-changed', { token: res.data?.token, user: res.data?.user })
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

const savingMedicalKey = ref(false)
const medicalKeyForm = ref({ old_key: '', new_key: '', confirm_key: '' })

function resetMedicalKeyForm() {
  medicalKeyForm.value = { old_key: '', new_key: '', confirm_key: '' }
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
    const res = await updateMedicalKeyApi({
      old_key: medicalKeyForm.value.old_key,
      new_key: medicalKeyForm.value.new_key,
    })
    if (res.code === 200) {
      ElMessage.success(res.message || '病历调阅专属密钥已成功更新！')
      emit('medical-key-updated')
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

defineExpose({ openEditDialog, openPassDialog, openMedicalKeyDialog })
</script>

<style scoped>
.form-tip {
  font-size: 11px;
  color: var(--mt-primary, #0284c7);
  margin-top: 4px;
  line-height: 1.3;
}
</style>
