<template>
  <div>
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
        <el-alert type="info" show-icon :closable="false" class="mb-3">
          <template #title><strong>知情同意全量授权规则说明</strong></template>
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
              :rows="3"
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
        <el-button type="primary" :loading="submittingConsent" @click="submitAllConsent">立即推送申请</el-button>
      </template>
    </el-dialog>

    <!-- 弹窗 2：分批申请权限对话框 -->
    <el-dialog
      v-model="batchConsentDialogVisible"
      title="分批申请病历调阅知情同意"
      width="580px"
      append-to-body
      :lock-scroll="false"
      @close="resetBatchConsentForm"
    >
      <div class="dialog-content-box">
        <el-alert type="success" show-icon :closable="false" class="mb-3">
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
              :rows="2"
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
        <el-button type="success" :loading="submittingConsent" @click="submitBatchConsent">提交批量申请</el-button>
      </template>
    </el-dialog>

    <!-- 弹窗 3：患者现场专属密钥核验放行 -->
    <el-dialog
      v-model="keyUnlockDialogVisible"
      title="患者现场专属密钥核验放行"
      width="480px"
      append-to-body
      :lock-scroll="false"
      @close="resetKeyUnlockForm"
    >
      <div class="dialog-content-box">
        <el-alert type="warning" show-icon :closable="false" class="mb-3">
          <template #title><strong>患者门诊/急诊现场授权机制</strong></template>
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
        <el-button type="warning" :loading="submittingKey" @click="submitKeyUnlock">核验放行并存证上链</el-button>
      </template>
    </el-dialog>

    <!-- 弹窗 4：【急救绿色通道】紧急破窗调阅 -->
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
              :rows="3"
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
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Key, WarningFilled } from '@element-plus/icons-vue'
import {
  getCaptchaApi,
  applyConsentRequestApi,
  batchConsentRequestApi,
  unlockPatientKeyApi,
  breakGlassEmergencyBatchApi,
} from '@/api'
import { isErrorToastShown } from '@/utils/passwordPolicy'
import { getApiErrorMessage } from '@/utils/apiError'
import type { MedicalRecord, User } from '@/types'

const props = defineProps<{
  selectedPatient: User | null
  selectedUnauthorizedRows: MedicalRecord[]
  hospitals: Record<number, string>
  departments: Record<number, string>
}>()

const emit = defineEmits<{
  (e: 'refresh'): void
  (e: 'clear-selection'): void
}>()

const allConsentDialogVisible = defineModel<boolean>('allConsentVisible', { default: false })
const batchConsentDialogVisible = defineModel<boolean>('batchConsentVisible', { default: false })
const keyUnlockDialogVisible = defineModel<boolean>('keyUnlockVisible', { default: false })
const emergencyDialogVisible = defineModel<boolean>('emergencyVisible', { default: false })

const submittingConsent = ref(false)
const submittingKey = ref(false)
const submittingEmergency = ref(false)

const allConsentForm = ref({ purpose: '急危重症抢救辅助诊疗，需核验既往全量就诊与药物史', days: 7 })
const batchConsentForm = ref({ purpose: '临床多学科急危重症跨院会诊，调阅选定专科病史', days: 7 })
const keyUnlockCaptchaImg = ref('')
const keyUnlockForm = ref({ medicalKey: '', days: 7, captchaAnswer: '', captchaToken: '' })
const emergencyForm = ref({ emergencyReason: '', description: '', doctorConfirmed: false })

function getHospitalName(id: number): string {
  return props.hospitals[id] || `医疗机构 #${id}`
}
function getDepartmentName(id: number): string {
  return props.departments[id] || `临床科室 #${id}`
}

function resetAllConsentForm() {
  allConsentForm.value = { purpose: '急危重症抢救辅助诊疗，需核验既往全量就诊与药物史', days: 7 }
}
function resetBatchConsentForm() {
  batchConsentForm.value = { purpose: '临床多学科急危重症跨院会诊，调阅选定专科病史', days: 7 }
}
function resetKeyUnlockForm() {
  keyUnlockForm.value = { medicalKey: '', days: 7, captchaAnswer: '', captchaToken: '' }
}
function resetEmergencyForm() {
  emergencyForm.value = { emergencyReason: '', description: '', doctorConfirmed: false }
}

async function fetchKeyUnlockCaptcha() {
  try {
    const res = await getCaptchaApi()
    if (res?.data) {
      keyUnlockCaptchaImg.value = res.data.captcha_img || res.data.captcha_image || ''
      keyUnlockForm.value.captchaToken = res.data.captcha_token || ''
      keyUnlockForm.value.captchaAnswer = ''
    }
  } catch (err) {
    console.error('获取验证码失败', err)
  }
}

function openKeyUnlock() {
  if (!props.selectedPatient) return
  keyUnlockForm.value.medicalKey = ''
  void fetchKeyUnlockCaptcha()
  keyUnlockDialogVisible.value = true
}

function openBreakGlass() {
  if (!props.selectedPatient) return
  emergencyForm.value = { emergencyReason: 'CRITICAL', description: '', doctorConfirmed: false }
  emergencyDialogVisible.value = true
}

async function submitAllConsent() {
  if (!props.selectedPatient) return
  submittingConsent.value = true
  try {
    const res = await applyConsentRequestApi({
      patient_id: props.selectedPatient.id,
      purpose: allConsentForm.value.purpose || '急救抢救与综合会诊',
      days: allConsentForm.value.days || 7,
      scope_type: 'ALL',
    })
    ElMessage.success(res.message || '已成功发起全量病历知情调阅申请，已即时推送至患者手机端！')
    allConsentDialogVisible.value = false
    emit('refresh')
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(getApiErrorMessage(err, '提交全量调阅申请失败'))
    }
  } finally {
    submittingConsent.value = false
  }
}

async function submitBatchConsent() {
  if (!props.selectedPatient || props.selectedUnauthorizedRows.length === 0) return
  submittingConsent.value = true
  try {
    const recIds = props.selectedUnauthorizedRows.map((r) => r.id)
    const res = await batchConsentRequestApi({
      patient_id: props.selectedPatient.id,
      record_ids: recIds,
      purpose: batchConsentForm.value.purpose || '跨院多学科联合会诊调阅',
      days: batchConsentForm.value.days || 7,
    })
    ElMessage.success(res.message || `已成功提交 ${recIds.length} 份病历的批量知情同意申请！`)
    batchConsentDialogVisible.value = false
    emit('clear-selection')
    emit('refresh')
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(getApiErrorMessage(err, '批量知情申请失败'))
    }
  } finally {
    submittingConsent.value = false
  }
}

async function submitKeyUnlock() {
  if (!props.selectedPatient || !keyUnlockForm.value.medicalKey.trim()) {
    ElMessage.warning('请输入患者提供的现场调阅密钥')
    return
  }
  if (!keyUnlockForm.value.captchaAnswer.trim()) {
    ElMessage.warning('请输入安全计算验证码以防密钥爆破')
    return
  }
  submittingKey.value = true
  try {
    const res = await unlockPatientKeyApi({
      patient_id: props.selectedPatient.id,
      medical_key: keyUnlockForm.value.medicalKey.trim(),
      captcha_answer: keyUnlockForm.value.captchaAnswer.trim(),
      captcha_token: keyUnlockForm.value.captchaToken,
      purpose: '门诊床旁现场患者出示密钥核验放行',
      days: keyUnlockForm.value.days || 7,
    })
    ElMessage.success(res.message || '患者现场密钥核验成功！已即时解密放行全量病历档案，存证已固化上链！')
    keyUnlockDialogVisible.value = false
    emit('refresh')
  } catch (err: unknown) {
    void fetchKeyUnlockCaptcha()
    if (!isErrorToastShown(err)) {
      ElMessage.error(getApiErrorMessage(err, '密钥或验证码校验失败，请核对后重试'))
    }
  } finally {
    submittingKey.value = false
  }
}

async function submitEmergencyAccess() {
  if (!props.selectedPatient) return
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
    const res = await breakGlassEmergencyBatchApi({
      patient_id: props.selectedPatient.id,
      emergency_reason: emergencyForm.value.emergencyReason,
      description: emergencyForm.value.description,
      doctor_confirmed: true,
    })
    ElMessage.success(res.message || '急救绿色通道已激活！已成功为该患者解除全量密文保护，存证实时广播至 Fabric 联盟链！')
    emergencyDialogVisible.value = false
    emit('refresh')
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) {
      ElMessage.error(getApiErrorMessage(err, '急救绿色通道破窗失败'))
    }
  } finally {
    submittingEmergency.value = false
  }
}

defineExpose({ openKeyUnlock, openBreakGlass })
</script>

<style scoped>
.mb-3 { margin-bottom: 12px; }
.mt-4 { margin-top: 16px; }
.font-bold { font-weight: bold; }
.text-muted { color: #64748b; }

.selected-records-preview {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  padding: 10px 12px;
}
.preview-title { font-size: 12px; font-weight: 700; color: #475569; margin-bottom: 6px; }
.preview-list-scroll { max-height: 120px; overflow-y: auto; display: flex; flex-direction: column; gap: 4px; }
.preview-item { display: flex; align-items: center; gap: 8px; font-size: 12px; background: #ffffff; padding: 4px 8px; border-radius: 4px; border: 1px solid #f1f5f9; }

.captcha-wrapper { display: flex; align-items: center; gap: 12px; width: 100%; }
.captcha-input { flex: 1; }
.captcha-img-container {
  width: 120px; height: 40px; cursor: pointer; border-radius: 6px; overflow: hidden;
  border: 1px solid #cbd5e1; display: flex; align-items: center; justify-content: center;
  background: #f8fafc; user-select: none; flex-shrink: 0;
  transition: border-color 0.18s ease, box-shadow 0.18s ease, transform 0.18s ease;
}
.captcha-img-container:hover {
  border-color: var(--mt-primary, #0284c7);
  box-shadow: var(--mt-focus-ring, 0 0 0 3px rgba(2, 132, 199, 0.12));
  transform: translate3d(0, -1px, 0);
}
.captcha-img { width: 100%; height: 100%; object-fit: cover; }
.captcha-loading { font-size: 12px; color: var(--mt-primary, #0284c7); font-weight: 500; }

/* 破窗弹窗传送门样式（append-to-body 下使用 :global 限定于 .break-glass-dialog 专属类） */
:global(.break-glass-dialog .el-dialog__body) {
  padding: 20px 24px !important;
  overflow-x: hidden !important;
}

:global(.break-glass-dialog .break-glass-warning-banner) {
  background: #fef2f2;
  border: 1px solid #fecaca;
  border-radius: 8px;
  padding: 14px 16px;
  display: flex;
  align-items: flex-start;
  gap: 12px;
}

:global(.break-glass-dialog .bg-banner-text h4) {
  margin: 0 0 6px;
  color: #b91c1c;
  font-size: 14px;
  font-weight: 700;
}

:global(.break-glass-dialog .bg-banner-text p) {
  margin: 0;
  font-size: 12px;
  color: #7f1d1d;
  line-height: 1.5;
}

:global(.break-glass-dialog .emergency-reason-group) {
  display: grid !important;
  grid-template-columns: repeat(2, 1fr) !important;
  gap: 10px !important;
  width: 100% !important;
}

:global(.break-glass-dialog .emergency-reason-group .el-radio-button) {
  width: 100% !important;
  margin: 0 !important;
}

:global(.break-glass-dialog .emergency-reason-group .el-radio-button__inner) {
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

:global(.break-glass-dialog .emergency-reason-group .el-radio-button__inner:hover) {
  color: #0284c7 !important;
  border-color: #38bdf8 !important;
}

:global(.break-glass-dialog .emergency-reason-group .el-radio-button__original-radio:checked + .el-radio-button__inner) {
  background-color: #0284c7 !important;
  border-color: #0284c7 !important;
  color: #ffffff !important;
  font-weight: 600 !important;
  box-shadow: 0 2px 4px rgba(2, 132, 199, 0.25) !important;
}

:global(.break-glass-dialog .legal-disclaimer-box) {
  background: #f8fafc !important;
  border: 1px solid #e2e8f0 !important;
  padding: 12px 14px !important;
  border-radius: 8px !important;
  margin-top: 14px !important;
  box-sizing: border-box !important;
  width: 100% !important;
}

:global(.break-glass-dialog .legal-disclaimer-box .el-checkbox) {
  display: flex !important;
  align-items: flex-start !important;
  height: auto !important;
  white-space: normal !important;
  width: 100% !important;
  margin-right: 0 !important;
}

:global(.break-glass-dialog .legal-disclaimer-box .el-checkbox__input) {
  margin-top: 3px !important;
  flex-shrink: 0 !important;
}

:global(.break-glass-dialog .legal-disclaimer-box .el-checkbox__inner) {
  border-color: #64748b !important;
  border-width: 1.5px !important;
}

:global(.break-glass-dialog .legal-disclaimer-box .el-checkbox__label) {
  white-space: normal !important;
  word-break: break-all !important;
  overflow-wrap: break-word !important;
  line-height: 1.6 !important;
  padding-left: 8px !important;
  font-size: 13px !important;
  color: #334155 !important;
  flex: 1 !important;
}

:global(.break-glass-dialog .disclaimer-text) {
  font-size: 13px !important;
  color: #334155 !important;
  line-height: 1.6 !important;
  white-space: normal !important;
  word-break: break-all !important;
  overflow-wrap: break-word !important;
  display: inline-block !important;
}

:global(.break-glass-dialog .dialog-footer-actions) {
  display: flex !important;
  justify-content: flex-end !important;
  gap: 12px !important;
  width: 100% !important;
}
</style>
