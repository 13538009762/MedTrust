<template>
  <el-dialog
    v-model="dialogVisible"
    title="新增数据访问授权策略"
    width="min(620px, 94vw)"
    :lock-scroll="false"
    :close-on-click-modal="false"
    @open="initDialogData"
    @close="resetAuthDialog"
  >
    <el-form :model="form" label-width="110px">
      <el-form-item label="授权目标类型" required>
        <el-radio-group v-model="form.auth_target_type" size="default" @change="onTargetTypeChange">
          <el-radio-button value="DOCTOR">指定执业医生 (精确至个人 · 推荐)</el-radio-button>
          <el-radio-button value="HOSPITAL">指定医院机构 (全院科室)</el-radio-button>
          <el-radio-button value="ALL_DOCTORS">联盟全体医生 (全网公开)</el-radio-button>
        </el-radio-group>
      </el-form-item>

      <div v-if="form.auth_target_type === 'ALL_DOCTORS'" class="all-doctors-info-box mb-3">
        <div class="adi-title">全联盟医生开放调阅策略说明</div>
        <div class="adi-desc">
          此策略将向所有入驻联盟链的医疗机构认证执业医生开放直接调阅。外院医生在接诊随访、跨院转诊或应急救治时，无需等待发起审批即可直接查阅，方便异地就医。您可随时在此界面撤销该授权。
        </div>
      </div>

      <el-form-item v-if="form.auth_target_type !== 'ALL_DOCTORS'" label="目标医疗机构" required>
        <el-select
          v-model="selectedHospitalId"
          filterable
          placeholder="请选择医疗机构"
          style="width: 100%;"
          @change="onHospitalChange"
        >
          <el-option
            v-for="h in hospitalsList"
            :key="h.id"
            :label="h.name + (h.code ? ' (' + h.code + ')' : '')"
            :value="h.id"
          />
        </el-select>
      </el-form-item>

      <el-form-item v-if="form.auth_target_type === 'DOCTOR'" label="目标执业医生" required>
        <el-select
          v-model="form.auth_target_id"
          placeholder="请在选定医院中选择医生"
          style="width: 100%;"
          :loading="loadingDoctors"
        >
          <el-option
            v-for="doc in filteredDoctors"
            :key="doc.id"
            :label="doc.real_name + ' (' + (doc.department_name || '科室') + ' · ' + (doc.title || '主治医师') + ')'"
            :value="doc.id"
          >
            <div style="display: flex; justify-content: space-between; align-items: center; width: 100%;">
              <span><strong>{{ doc.real_name }}</strong> <small style="color: #64748b;">({{ doc.title || '主治医师' }})</small></span>
              <el-tag size="small" type="info">{{ doc.department_name || '综合门诊' }}</el-tag>
            </div>
          </el-option>
        </el-select>
        <div v-if="filteredDoctors.length === 0 && selectedHospitalId" class="text-xs text-amber-600 mt-1">
          当前选定医院暂无可指派的执业医生
        </div>
      </el-form-item>

      <el-divider style="margin: 14px 0;" />

      <el-form-item label="授权数据范围" required>
        <el-radio-group v-model="form.scope_type" size="default" @change="onScopeTypeChange">
          <el-radio value="SINGLE">指定单份就诊病历 (最小必要原则 · 推荐)</el-radio>
          <el-radio value="ALL">全部健康档案 (涵盖全网所有就诊记录)</el-radio>
        </el-radio-group>
      </el-form-item>

      <el-form-item v-if="form.scope_type === 'SINGLE'" label="选择目标病历" required>
        <el-select
          v-model="form.record_id"
          placeholder="请选择您要授权调阅的具体哪一份病历"
          style="width: 100%;"
          :loading="loadingMyRecords"
        >
          <el-option
            v-for="rec in myRecordsList"
            :key="rec.id"
            :label="'【' + rec.record_no + '】' + (rec.hospital_name || '医疗机构') + ' · ' + rec.diagnosis + ' (' + (rec.created_at ? rec.created_at.substring(0, 10) : '') + ')'"
            :value="rec.id"
          >
            <div style="display: flex; justify-content: space-between; align-items: center; width: 100%;">
              <span>
                <strong style="color: #0f172a;">{{ rec.record_no }}</strong>
                <span style="color: #059669; font-weight: bold; margin-left: 8px;">{{ rec.diagnosis }}</span>
              </span>
              <span style="font-size: 11px; color: #64748b;">
                {{ rec.hospital_name }} · {{ rec.created_at ? rec.created_at.substring(0, 10) : '' }}
              </span>
            </div>
          </el-option>
        </el-select>

        <div v-if="selectedRecordInfo" class="selected-record-preview-card mt-2">
          <div class="srp-header">
            <span class="srp-title">选定病历摘要</span>
            <el-button type="primary" link size="small" :icon="View" @click="emit('preview-record', selectedRecordInfo)">
              预览完整病历
            </el-button>
          </div>
          <div class="srp-grid">
            <div>就诊编号：<span class="mono bold">{{ selectedRecordInfo.record_no }}</span></div>
            <div>确诊结论：<strong class="text-emerald-700">{{ selectedRecordInfo.diagnosis }}</strong></div>
            <div>就诊医院：{{ selectedRecordInfo.hospital_name }}</div>
            <div>接诊科室：{{ selectedRecordInfo.department_name }}</div>
            <div>接诊医生：{{ selectedRecordInfo.doctor_name }}</div>
            <div>就诊时间：{{ selectedRecordInfo.created_at ? selectedRecordInfo.created_at.substring(0, 16).replace('T', ' ') : '-' }}</div>
          </div>
          <div v-if="selectedRecordInfo.chief_complaint || selectedRecordInfo.symptoms" class="srp-complaint mt-1">
            <strong>患者主诉：</strong>{{ selectedRecordInfo.chief_complaint || selectedRecordInfo.symptoms }}
          </div>
        </div>
        <div v-else-if="myRecordsList.length === 0" class="text-xs text-amber-600 mt-1">
          您当前暂无已归档的历史就诊病历
        </div>
      </el-form-item>

      <el-form-item label="有效期限" required>
        <div style="display: flex; align-items: center; gap: 12px; width: 100%;">
          <el-select v-model="form.days" style="width: 200px;">
            <el-option label="3 天 (急诊随访)" :value="3" />
            <el-option label="7 天 (常规门诊)" :value="7" />
            <el-option label="14 天 (两周疗程)" :value="14" />
            <el-option label="30 天 (慢病管理)" :value="30" />
            <el-option label="90 天 (长程康复)" :value="90" />
            <el-option label="365 天 (年度签约)" :value="365" />
          </el-select>
          <span class="text-xs text-slate-500">到期后系统将自动撤销权限，您也可随时撤销作废</span>
        </div>
      </el-form-item>
    </el-form>

    <template #footer>
      <el-button @click="dialogVisible = false">取消</el-button>
      <el-button type="primary" :loading="submitting" :disabled="!isFormValid" @click="submitCreate">
        签署并存证上链 (Hyperledger Fabric)
      </el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { View } from '@element-plus/icons-vue'
import { ElMessage, ElNotification } from 'element-plus'
import { listHospitalsApi, listDoctorsApi, listRecordsApi, createAuthorizationApi } from '@/api'
import { getApiErrorMessage } from '@/utils/apiError'
import type { Hospital, MedicalRecord, User } from '@/types'

const dialogVisible = defineModel<boolean>({ default: false })

const emit = defineEmits<{
  (e: 'created'): void
  (e: 'preview-record', record: MedicalRecord): void
}>()

const hospitalsList = ref<Hospital[]>([])
const allDoctorsList = ref<User[]>([])
const myRecordsList = ref<MedicalRecord[]>([])
const selectedHospitalId = ref<number | undefined>(undefined)
const loadingDoctors = ref(false)
const loadingMyRecords = ref(false)
const submitting = ref(false)

const form = ref({
  auth_target_type: 'DOCTOR' as 'DOCTOR' | 'HOSPITAL' | 'ALL_DOCTORS',
  auth_target_id: undefined as number | undefined,
  scope_type: 'SINGLE' as 'ALL' | 'SINGLE',
  record_id: undefined as number | undefined,
  days: 30,
})

function resetAuthDialog(): void {
  form.value = {
    auth_target_type: 'DOCTOR',
    auth_target_id: undefined,
    scope_type: 'SINGLE',
    record_id: undefined,
    days: 30,
  }
}

const filteredDoctors = computed(() =>
  selectedHospitalId.value
    ? allDoctorsList.value.filter((d) => d.hospital_id === selectedHospitalId.value)
    : allDoctorsList.value,
)

const selectedRecordInfo = computed(() =>
  form.value.record_id ? myRecordsList.value.find((r) => r.id === form.value.record_id) || null : null,
)

const isFormValid = computed(() => {
  if (!form.value.auth_target_type) return false
  if (form.value.auth_target_type === 'DOCTOR' && !form.value.auth_target_id) return false
  if (form.value.auth_target_type === 'HOSPITAL' && !selectedHospitalId.value) return false
  if (form.value.scope_type === 'SINGLE' && !form.value.record_id) return false
  return true
})

function onTargetTypeChange(val: string | number | boolean | undefined): void {
  if (val === 'ALL_DOCTORS') {
    form.value.auth_target_id = 0
  } else if (val === 'HOSPITAL') {
    form.value.auth_target_id = selectedHospitalId.value
  } else {
    form.value.auth_target_id = filteredDoctors.value.length > 0 ? filteredDoctors.value[0].id : undefined
  }
}

function onHospitalChange(hId: number): void {
  if (form.value.auth_target_type === 'HOSPITAL') {
    form.value.auth_target_id = hId
  } else {
    const docs = allDoctorsList.value.filter((d) => d.hospital_id === hId)
    form.value.auth_target_id = docs.length > 0 ? docs[0].id : undefined
  }
}

function onScopeTypeChange(val: string | number | boolean | undefined): void {
  if (val === 'SINGLE') {
    if (!form.value.record_id && myRecordsList.value.length > 0) {
      form.value.record_id = myRecordsList.value[0].id
    }
  } else {
    form.value.record_id = undefined
  }
}

async function loadHospitals(): Promise<void> {
  try {
    const res = await listHospitalsApi()
    if (res.code === 200) {
      hospitalsList.value = Array.isArray(res.data) ? res.data : []
      if (!selectedHospitalId.value && hospitalsList.value.length > 0) {
        selectedHospitalId.value = hospitalsList.value[0].id
        if (form.value.auth_target_type === 'HOSPITAL') {
          form.value.auth_target_id = hospitalsList.value[0].id
        }
      }
    }
  } catch (err) {
    console.error(err)
  }
}

async function loadDoctors(): Promise<void> {
  loadingDoctors.value = true
  try {
    const res = await listDoctorsApi()
    if (res.code === 200) {
      allDoctorsList.value = Array.isArray(res.data) ? res.data : []
      if (!form.value.auth_target_id && filteredDoctors.value.length > 0) {
        form.value.auth_target_id = filteredDoctors.value[0].id
      }
    }
  } catch (err) {
    console.error(err)
  } finally {
    loadingDoctors.value = false
  }
}

async function loadMyRecords(): Promise<void> {
  loadingMyRecords.value = true
  try {
    const res = await listRecordsApi()
    if (res.code === 200) {
      const data = res.data
      const list = Array.isArray(data)
        ? data
        : (data && typeof data === 'object' && 'list' in data && Array.isArray((data as { list?: MedicalRecord[] }).list)
            ? (data as { list: MedicalRecord[] }).list
            : [])
      myRecordsList.value = list
      if (form.value.scope_type === 'SINGLE' && !form.value.record_id && myRecordsList.value.length > 0) {
        form.value.record_id = myRecordsList.value[0].id
      }
    }
  } catch (err) {
    console.error(err)
  } finally {
    loadingMyRecords.value = false
  }
}

async function initDialogData(): Promise<void> {
  await loadHospitals()
  await Promise.all([loadDoctors(), loadMyRecords()])
}

async function submitCreate(): Promise<void> {
  if (!isFormValid.value) {
    ElMessage.warning('请完整选择授权对象与指定病历')
    return
  }

  let targetId = 0
  if (form.value.auth_target_type === 'HOSPITAL') targetId = selectedHospitalId.value || 0
  else if (form.value.auth_target_type === 'DOCTOR') targetId = form.value.auth_target_id || 0

  if (form.value.auth_target_type !== 'ALL_DOCTORS' && !targetId) {
    ElMessage.warning('请选择被授权的医疗机构或执业医生')
    return
  }

  submitting.value = true
  try {
    const payload: Record<string, unknown> = {
      auth_target_type: form.value.auth_target_type,
      auth_target_id: targetId,
      scope_type: form.value.scope_type,
      days: form.value.days || 30,
    }
    if (form.value.scope_type === 'SINGLE' && form.value.record_id) {
      payload.record_id = form.value.record_id
    }

    const res = await createAuthorizationApi(payload)
    if (res.code === 200) {
      const targetText = form.value.auth_target_type === 'ALL_DOCTORS'
        ? '全联盟全体执业医生 (全网公开)'
        : (form.value.auth_target_type === 'DOCTOR' ? '指定医生' : '指定医院机构')
      ElNotification({
        title: '授权策略建立成功',
        message: `已向【${targetText}】签发智能合约知情授权凭证，Fabric TxID: ${res.data?.fabric_tx_id?.substring(0, 18) || ''}...`,
        type: 'success',
        duration: 6000,
      })
      dialogVisible.value = false
      emit('created')
    }
  } catch (err: unknown) {
    ElMessage.error(getApiErrorMessage(err, '授权创建失败'))
  } finally {
    submitting.value = false
  }
}
</script>

<style scoped src="../AuthManagerView.css"></style>
