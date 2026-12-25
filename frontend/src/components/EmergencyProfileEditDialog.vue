<template>
  <el-dialog
    :model-value="modelValue"
    :title="dialogTitle"
    width="620px"
    append-to-body
    :close-on-click-modal="false"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="ep-dialog-body">
      <div class="ep-provenance-banner">
        <span class="ep-pb-label">当前最新编辑人：</span>
        <span v-if="currentEditorText" class="ep-pb-val">
          {{ currentEditorText }}
          <span v-if="initialProfile?.emergency_profile_editor?.updated_at" class="ep-pb-time">
            · {{ initialProfile.emergency_profile_editor.updated_at }}
          </span>
        </span>
        <span v-else class="ep-pb-empty">尚未建档登记</span>
      </div>
      <p class="ep-provenance-tip">
        {{ mode === 'doctor'
          ? '保存后将覆盖当前记录，并自动留存您的医生姓名、职称、所属医院与科室作为最新编辑人身份写入审计日志。'
          : '保存后将更新您的个人急救健康档案，并记录为“患者本人”最新编辑（就诊医生核验补充后会同步更新最新编辑人身份）。'
        }}
      </p>

      <el-form ref="formRef" :model="form" :rules="rules" label-width="116px" label-position="left">
        <el-form-item label="ABO / Rh 血型" prop="blood_type">
          <el-select
            v-model="form.blood_type"
            placeholder="请选择血型（不确定请留空）"
            clearable
            filterable
            allow-create
            style="width: 100%;"
          >
            <el-option v-for="opt in BLOOD_TYPE_OPTIONS" :key="opt" :label="opt" :value="opt" />
          </el-select>
        </el-form-item>

        <el-form-item label="药物过敏史" prop="allergies">
          <div class="ep-allergy-wrap">
            <el-radio-group v-model="allergyMode" size="small" class="ep-allergy-radios">
              <el-radio-button value="UNRECORDED">未登记 / 待核实</el-radio-button>
              <el-radio-button value="NONE">明确无已知过敏</el-radio-button>
              <el-radio-button value="HAS_ALLERGY">存在过敏史</el-radio-button>
            </el-radio-group>

            <template v-if="allergyMode === 'HAS_ALLERGY'">
              <el-input
                v-model="form.allergies"
                type="textarea"
                :rows="2"
                maxlength="500"
                show-word-limit
                placeholder="请填写具体致敏药物/食物及反应（如：青霉素类（皮疹）、磺胺类）"
                class="mt-2"
              />
              <div class="ep-quick-tags">
                <span class="ep-qt-label">快捷追加：</span>
                <el-tag
                  v-for="tag in ALLERGY_QUICK_TAGS"
                  :key="tag"
                  size="small"
                  effect="plain"
                  class="ep-qt-tag"
                  @click="appendQuickTag('allergies', tag)"
                >
                  + {{ tag }}
                </el-tag>
              </div>
            </template>
          </div>
        </el-form-item>

        <el-form-item label="既往重大慢病" prop="chronic_diseases">
          <div class="ep-chronic-wrap">
            <el-input
              v-model="form.chronic_diseases"
              type="textarea"
              :rows="2"
              maxlength="500"
              show-word-limit
              placeholder="如：原发性高血压 2 级、2型糖尿病、冠心病（支架术后）"
            />
            <div class="ep-quick-tags">
              <span class="ep-qt-label">快捷追加：</span>
              <el-tag
                v-for="tag in CHRONIC_QUICK_TAGS"
                :key="tag"
                size="small"
                effect="plain"
                class="ep-qt-tag"
                @click="appendQuickTag('chronic_diseases', tag)"
              >
                + {{ tag }}
              </el-tag>
            </div>
          </div>
        </el-form-item>

        <el-form-item label="紧急联系人" prop="emergency_contact">
          <el-input
            v-model="form.emergency_contact"
            maxlength="64"
            clearable
            placeholder="如：张丽（配偶）"
          />
        </el-form-item>

        <el-form-item label="紧急联系电话" prop="emergency_phone">
          <el-input
            v-model="form.emergency_phone"
            maxlength="20"
            clearable
            placeholder="如：13800138001"
          />
        </el-form-item>
      </el-form>
    </div>

    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="saving" @click="handleSubmit">
        {{ mode === 'doctor' ? '确认核验并保存' : '保存急救档案' }}
      </el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import type { User, UpdateEmergencyProfileReq } from '@/types'
import {
  normalizeClinicalValue,
  resolveAllergyState,
  formatEmergencyEditorLabel,
} from '@/utils/emergencyPatientUtils'

const props = defineProps<{
  modelValue: boolean
  patientName?: string
  mode: 'doctor' | 'patient'
  initialProfile: Partial<User> | null
  saving?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
  (e: 'submit', payload: UpdateEmergencyProfileReq): void
}>()

const BLOOD_TYPE_OPTIONS = [
  'A型 Rh+',
  'A型 Rh-',
  'B型 Rh+',
  'B型 Rh-',
  'O型 Rh+',
  'O型 Rh-',
  'AB型 Rh+',
  'AB型 Rh-',
]

const ALLERGY_QUICK_TAGS = ['青霉素类（皮疹）', '头孢类', '磺胺类', '阿司匹林', '碘造影剂', '海鲜']
const CHRONIC_QUICK_TAGS = ['原发性高血压', '2型糖尿病', '冠心病', '支气管哮喘', '高脂血症', '慢阻肺(COPD)']

type AllergyMode = 'UNRECORDED' | 'NONE' | 'HAS_ALLERGY'

const formRef = ref<FormInstance | null>(null)
const allergyMode = ref<AllergyMode>('UNRECORDED')
const form = ref<UpdateEmergencyProfileReq>({
  blood_type: '',
  allergies: '',
  chronic_diseases: '',
  emergency_contact: '',
  emergency_phone: '',
})

const dialogTitle = computed(() => {
  if (props.mode === 'doctor') {
    return props.patientName ? `核验与编辑急救健康档案 · ${props.patientName}` : '核验与编辑急救健康档案'
  }
  return '维护个人急救健康档案'
})

const currentEditorText = computed(() => formatEmergencyEditorLabel(props.initialProfile?.emergency_profile_editor))

const rules: FormRules = {
  emergency_phone: [
    {
      validator: (_rule, value: string, callback) => {
        const trimmed = (value || '').trim()
        if (!trimmed) {
          callback()
          return
        }
        if (!/^[0-9+\-\s]{7,20}$/.test(trimmed)) {
          callback(new Error('请输入有效的 7-20 位联系电话'))
          return
        }
        callback()
      },
      trigger: 'blur',
    },
  ],
}

function hydrateFromProfile() {
  const p = props.initialProfile
  form.value = {
    blood_type: normalizeClinicalValue(p?.blood_type),
    allergies: normalizeClinicalValue(p?.allergies),
    chronic_diseases: normalizeClinicalValue(p?.chronic_diseases),
    emergency_contact: normalizeClinicalValue(p?.emergency_contact),
    emergency_phone: normalizeClinicalValue(p?.emergency_phone),
  }
  const st = resolveAllergyState(p)
  if (st === 'danger') {
    allergyMode.value = 'HAS_ALLERGY'
  } else if (st === 'safe') {
    allergyMode.value = 'NONE'
    form.value.allergies = ''
  } else {
    allergyMode.value = 'UNRECORDED'
    form.value.allergies = ''
  }
}

watch(
  () => props.modelValue,
  (visible) => {
    if (visible) {
      hydrateFromProfile()
      formRef.value?.clearValidate()
    }
  },
)

function appendQuickTag(field: 'allergies' | 'chronic_diseases', tag: string) {
  const cur = (form.value[field] || '').trim()
  if (!cur) {
    form.value[field] = tag
    return
  }
  if (cur.includes(tag)) return
  form.value[field] = `${cur}、${tag}`
}

async function handleSubmit() {
  if (formRef.value) {
    try {
      await formRef.value.validate()
    } catch {
      return
    }
  }
  let allergiesPayload = ''
  if (allergyMode.value === 'NONE') {
    allergiesPayload = '无已知药物过敏史'
  } else if (allergyMode.value === 'HAS_ALLERGY') {
    const trimmed = form.value.allergies.trim()
    if (!trimmed) {
      ElMessage.warning('选择“存在过敏史”后请填写具体致敏原或不良反应')
      return
    }
    allergiesPayload = trimmed
  }
  emit('submit', {
    blood_type: (form.value.blood_type || '').trim(),
    allergies: allergiesPayload,
    chronic_diseases: (form.value.chronic_diseases || '').trim(),
    emergency_contact: (form.value.emergency_contact || '').trim(),
    emergency_phone: (form.value.emergency_phone || '').trim(),
  })
}
</script>

<style scoped>
.ep-dialog-body {
  padding: 2px 2px 0;
}
.ep-provenance-banner {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  padding: 9px 12px;
  border-radius: 8px;
  background: #f0f7ff;
  border: 1px solid #bfdbfe;
  font-size: 12.5px;
  color: #1e3a8a;
}
.ep-pb-label {
  font-weight: 700;
}
.ep-pb-val {
  color: #0f2544;
  font-weight: 600;
}
.ep-pb-time {
  color: #64748b;
  font-weight: 500;
}
.ep-pb-empty {
  color: #b45309;
  font-weight: 600;
}
.ep-provenance-tip {
  margin: 8px 0 16px;
  font-size: 12px;
  color: #64748b;
  line-height: 1.5;
}
.ep-allergy-wrap,
.ep-chronic-wrap {
  width: 100%;
}
.ep-allergy-radios {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.ep-quick-tags {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 8px;
}
.ep-qt-label {
  font-size: 12px;
  color: #64748b;
}
.ep-qt-tag {
  cursor: pointer;
  user-select: none;
}
.ep-qt-tag:hover {
  border-color: #1677ff;
  color: #1677ff;
}
.mt-2 {
  margin-top: 8px;
}
</style>
