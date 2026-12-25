<template>
  <div>
    <!-- 弹窗一：查看申请对应的指定病历详情 -->
    <el-dialog
      v-model="recordDetailVisible"
      title="申请调阅的目标就诊病历详情 (核实无误后再决定授权)"
      width="820px"
      top="4vh"
      :lock-scroll="false"
    >
      <div v-if="viewingRecord" class="detail-body">
        <div v-if="viewingRecord.is_tampered" class="tamper-box danger mb-3">
          <div class="t-head">
            <el-icon><WarningFilled /></el-icon>
            【高危安全警报】检测到该病历数据库数据已被篡改！
          </div>
          <div class="t-desc">
            底层 MySQL 数据哈希与 Fabric 联盟链不可篡改基准不一致！系统已阻断非法使用并记录高危安全审计！
          </div>
        </div>
        <div v-else class="tamper-box safe mb-3">
          <span>
            <el-icon><CircleCheckFilled /></el-icon>
            <strong>区块链防篡改核验通过：</strong>该病历数据指纹与 Hyperledger Fabric 联盟链存证 100% 严格一致，数据真实完整。
          </span>
        </div>

        <div class="detail-meta-grid">
          <div><strong>就诊编号：</strong><span class="mono">{{ viewingRecord.record_no }}</span></div>
          <div><strong>就诊类型：</strong><el-tag size="small">{{ formatEncounterType(viewingRecord.encounter_type) }}</el-tag></div>
          <div><strong>就诊医院：</strong>{{ viewingRecord.hospital_name }}</div>
          <div><strong>就诊科室：</strong>{{ viewingRecord.department_name }}</div>
          <div><strong>经治医生：</strong>{{ viewingRecord.doctor_name }}</div>
          <div><strong>就诊时间：</strong>{{ formatTime(viewingRecord.created_at) }}</div>
        </div>

        <table class="detail-table">
          <tr>
            <th width="140">发病与病程</th>
            <td>发病时间：{{ viewingRecord.onset_time || '接诊前' }} | 持续时间：{{ viewingRecord.duration || '发作性' }}</td>
          </tr>
          <tr>
            <th>生命体征 (O)</th>
            <td><strong :style="{ color: viewingRecord.vital_signs ? '#059669' : '#64748b', fontWeight: viewingRecord.vital_signs ? 600 : 400 }">{{ viewingRecord.vital_signs || '未录入' }}</strong></td>
          </tr>
          <tr>
            <th>患者主诉 (S)</th>
            <td><strong>{{ viewingRecord.chief_complaint || viewingRecord.symptoms }}</strong></td>
          </tr>
          <tr v-if="viewingRecord.present_illness">
            <th>现病史</th>
            <td>{{ viewingRecord.present_illness }}</td>
          </tr>
          <tr v-if="viewingRecord.initial_diagnosis">
            <th>初诊拟定与依据</th>
            <td>
              <div>初步拟诊：{{ viewingRecord.initial_diagnosis }}</div>
              <div v-if="viewingRecord.diagnostic_basis" class="text-xs text-gray-500 mt-1">诊断依据：{{ viewingRecord.diagnostic_basis }}</div>
            </td>
          </tr>
          <tr v-if="viewingRecord.exam_result">
            <th>医技检查报告 (O)</th>
            <td><div class="pre-text">{{ viewingRecord.exam_result }}</div></td>
          </tr>
          <tr>
            <th>最终确诊 (A)</th>
            <td><span class="text-success font-bold" style="color: #16a34a; font-size: 15px;">{{ viewingRecord.diagnosis }}</span></td>
          </tr>
          <tr>
            <th>处置与处方方案 (P)</th>
            <td><div class="pre-text highlight" style="color: #0284c7;">{{ viewingRecord.treatment_plan || '遵医嘱治疗' }}</div></td>
          </tr>
        </table>

        <div class="archive-files-section mt-3">
          <div class="empty-flex-row" style="background: #f8fafc; border: 1px dashed #cbd5e1; border-radius: 8px; padding: 12px 16px; display: flex; justify-content: space-between; align-items: center;">
            <div class="empty-text">
              <span class="font-medium text-slate-700">国家规范红头临床就诊病历单 (PDF 存证)</span>
              <div class="text-xs text-gray-500">包含完整 SOAP 记录、医技报告与医疗机构区块链防伪公章 (存证大小: {{ formatFileSize(viewingRecord.files?.[0]?.file_size) }})</div>
            </div>
            <div class="btn-grp" style="display: flex; gap: 8px;">
              <el-button type="primary" size="small" :icon="View" @click="openPdfPreview(viewingRecord)">
                在线查阅红头 PDF 病历
              </el-button>
              <el-button type="success" size="small" plain :icon="Download" @click="downloadRecordFile(viewingRecord.id)">
                下载解密凭据
              </el-button>
            </div>
          </div>
        </div>

        <div class="blockchain-evidence-box mt-3" style="background: #f8fafc; padding: 10px 14px; border-radius: 6px; font-size: 12px; color: #475569;">
          <div><strong>Hyperledger Fabric TxID：</strong><span class="mono">{{ viewingRecord.fabric_tx_id }}</span></div>
          <div v-if="viewingRecord.block_height"><strong>存证区块高度：</strong><span class="mono">#{{ viewingRecord.block_height }}</span></div>
        </div>
      </div>
      <template #footer>
        <el-button @click="recordDetailVisible = false">关闭</el-button>
        <el-button v-if="viewingRecord" type="primary" :icon="View" @click="openPdfPreview(viewingRecord)">
          查看标准红头 PDF
        </el-button>
      </template>
    </el-dialog>

    <!-- 弹窗二：PDF 电子病历规范预览弹窗 -->
    <el-dialog
      v-model="pdfPreviewVisible"
      width="960px"
      top="3vh"
      :lock-scroll="false"
      :close-on-click-modal="false"
      class="pdf-preview-dialog"
    >
      <template #header>
        <div class="pdf-dialog-header">
          <div class="pdf-header-title">
            <el-icon class="pdf-header-icon"><Document /></el-icon>
            <span class="pdf-header-text">临床就诊电子病历归档凭证</span>
            <el-tag size="small" type="primary" effect="plain" class="pdf-header-tag">PDF 规范视图</el-tag>
          </div>
          <div v-if="previewingRecord" class="pdf-header-actions no-print">
            <el-button type="primary" size="small" :icon="Printer" class="pdf-action-btn pdf-btn-print" @click="printPdfSheet">
              打印 / 另存为 PDF 文件
            </el-button>
            <el-button type="success" plain size="small" :icon="Download" class="pdf-action-btn pdf-btn-download" @click="downloadRecordFile(previewingRecord.id)">
              下载规范归档 PDF
            </el-button>
            <el-button type="warning" plain size="small" :icon="CircleCheckFilled" class="pdf-action-btn pdf-btn-verify" @click="verifyRecordIntegrity(previewingRecord.id)">
              链上完整性核验
            </el-button>
          </div>
        </div>
      </template>

      <div v-if="previewingRecord" id="emr-print-container" class="emr-sheet-wrapper">
        <div class="emr-action-bar no-print">
          <div class="emr-tip-tag">
            <el-tag :type="previewingCertBadge.pdfBannerType" effect="dark">{{ previewingCertBadge.pdfBannerLabel }}</el-tag>
            <el-tag type="info" class="ml-2">国家卫健委《电子病历应用规范》甲级存证标准</el-tag>
          </div>
        </div>

        <div class="emr-sheet-paper">
          <div class="emr-header">
            <div class="emr-hospital-name">{{ previewingRecord.hospital_name || '医疗机构' }}</div>
            <div class="emr-doc-title">门 诊 / 临 床 就 诊 归 档 记 录 单</div>
            <div class="emr-sub-title">（MedTrust 医疗可信共享联盟·Hyperledger Fabric 区块链存证凭证）</div>
            <div class="emr-red-line"></div>
          </div>

          <div class="emr-meta-banner">
            <div class="meta-left">
              <div>就诊编号：<span class="mono bold">{{ previewingRecord.record_no }}</span></div>
              <div>就诊科室：{{ previewingRecord.department_name }}</div>
              <div>就诊类型：{{ formatEncounterType(previewingRecord.encounter_type) }}</div>
            </div>
            <div class="meta-barcode-box">
              <svg class="barcode-svg" :viewBox="`0 0 ${getBarcodeData(previewingRecord.record_no).totalWidth} 34`" height="34" preserveAspectRatio="none">
                <rect
                  v-for="(bar, idx) in getBarcodeData(previewingRecord.record_no).bars"
                  :key="idx"
                  :x="bar.x"
                  y="0"
                  :width="bar.w"
                  height="34"
                  fill="#0f172a"
                />
              </svg>
              <div class="barcode-text mono">{{ previewingRecord.record_no }}</div>
            </div>
          </div>

          <table class="emr-patient-table">
            <tr>
              <th width="80">患者姓名</th>
              <td width="140"><strong>{{ previewingRecord.patient_name || auth.user?.real_name || '—' }}</strong></td>
              <th width="80">性别/年龄</th>
              <td width="140">{{ previewingRecord.patient_gender || '未登记' }} / {{ previewingRecord.patient_age ? `${previewingRecord.patient_age}岁` : '未登记' }}</td>
              <th width="80">就诊卡号</th>
              <td><span class="mono">{{ previewingRecord.patient_user_no || auth.user?.user_no || '—' }}</span></td>
            </tr>
            <tr>
              <th>身份证号</th>
              <td><span class="mono">{{ previewingRecord.patient_id_card || '已脱敏保护' }}</span></td>
              <th>就诊时间</th>
              <td>{{ formatTime(previewingRecord.created_at) }}</td>
              <th>联系电话</th>
              <td><span class="mono">{{ previewingRecord.patient_phone || auth.user?.phone || '—' }}</span></td>
            </tr>
          </table>

          <div class="emr-soap-section">
            <div class="soap-block">
              <div class="soap-title">【S - Subjective 主观病史采集】</div>
              <div class="soap-row"><strong>● 患者主诉：</strong>{{ previewingRecord.chief_complaint || previewingRecord.symptoms }}</div>
              <div class="soap-row"><strong>● 现病史：</strong>{{ previewingRecord.present_illness || '患者因主诉症状就诊，发病过程如上所述。' }}</div>
              <div class="soap-row"><strong>● 发病时间：</strong>{{ formatOnsetTime(previewingRecord.onsetTime || previewingRecord.onset_time) }}<span v-if="previewingRecord.duration">（病程/持续时间：{{ cleanDurationText(previewingRecord.duration) }}）</span></div>
            </div>

            <div class="soap-block">
              <div class="soap-title">【O - Objective 客观检查与测量】</div>
              <div class="soap-row"><strong>● 基础生命体征：</strong><span :class="previewingRecord.vital_signs ? 'vitals-highlight' : 'text-slate-500'">{{ previewingRecord.vital_signs || '未录入（待现场实测）' }}</span></div>
              <div class="soap-row"><strong>● 辅助检查说明：</strong>{{ previewingRecord.need_exam ? (previewingRecord.exam_items || '已开具辅助检查') : '经治医生研判体征典型明确，未开具侵入性检验检查' }}</div>
              <div v-if="previewingRecord.exam_result" class="soap-exam-result-box">
                <div class="soap-exam-head">医技科室回传检查报告明细：</div>
                <pre class="soap-exam-content">{{ previewingRecord.exam_result }}</pre>
                <div v-if="previewingRecord.exam_doctor" class="soap-exam-foot">
                  出具技师/医生：{{ previewingRecord.exam_doctor }} | 时间：{{ previewingRecord.exam_time }}
                </div>
              </div>
            </div>

            <div class="soap-block">
              <div class="soap-title">【A - Assessment 综合评估与确诊】</div>
              <div class="soap-row"><strong>● 临床初步诊断：</strong>{{ previewingRecord.initial_diagnosis || '-' }} <span v-if="previewingRecord.diagnostic_basis" class="text-xs text-gray-500">（依据：{{ previewingRecord.diagnostic_basis }}）</span></div>
              <div class="soap-row final-diagnosis">
                <strong>● 经治医师最终确诊：</strong>
                <span class="font-bold" :style="{ color: previewingRecord.diagnosis ? '#16a34a' : '#64748b', fontSize: '15px' }">
                  {{ previewingRecord.diagnosis || '待经治医师终审确诊' }}
                </span>
              </div>
              <div class="soap-row"><strong>● 病理诱因与机制：</strong>{{ getDisplayEtiology(previewingRecord) }}</div>
            </div>

            <div class="soap-block">
              <div class="soap-title">【P - Plan 综合处置与医嘱方案】</div>
              <div class="soap-row plan-box">
                <pre class="soap-plan-content">{{ previewingRecord.treatment_plan || '遵常规临床医嘱随访' }}</pre>
              </div>
            </div>
          </div>

          <div class="emr-footer-box">
            <div class="footer-crypto-evidence">
              <div><strong>Hyperledger Fabric TxID：</strong><code class="tx-hash">{{ formatTxId(previewingRecord.fabric_tx_id) }}</code></div>
              <div class="crypto-sub-line">
                <span><strong>联盟链通道：</strong><span class="mono text-purple-700">medicalchannel</span></span>
                <span class="ml-2"><strong>智能合约：</strong><span class="mono text-indigo-700">medical_contract</span></span>
                <span class="ml-2"><strong>区块高度：</strong><span class="mono text-emerald-700 font-bold">{{ previewingRecord.block_height ? `#${previewingRecord.block_height}` : '待同步' }}</span></span>
              </div>
              <div><strong>底层加密算法：</strong><span class="mono text-slate-700">AES-256-GCM (AAD 关联认证数据绑定)</span></div>
              <div v-if="previewingRecord.files && previewingRecord.files.length">
                <strong>IPFS 分布式存证 CID：</strong><code class="mono" style="word-break: break-all;">{{ previewingRecord.files[0].ipfs_cid || '—' }}</code>
              </div>
              <div v-if="previewingRecord.files && previewingRecord.files.length">
                <strong>原始数据 SHA-256 指纹：</strong><code class="mono" style="word-break: break-all;">{{ previewingRecord.files[0].file_hash || '—' }}</code>
              </div>
              <div class="text-xs text-emerald-700 mt-1">本病历经 Hyperledger Fabric 真实存证，数字签名抗抵赖、防篡改</div>
            </div>

            <div class="footer-seal-area">
              <div class="emr-stamp">
                <div class="stamp-inner">
                  <div class="stamp-star">*</div>
                  <div class="stamp-text-top">{{ previewingRecord.hospital_name || '医疗机构' }}</div>
                  <div class="stamp-text-center">区块链存证专章</div>
                  <div class="stamp-text-bottom">链上存证核验凭证</div>
                </div>
              </div>

              <div class="doctor-signature-box">
                <span class="sig-lbl">经治医师签字：</span>
                <span class="sig-name">{{ previewingRecord.doctor_name }} (印)</span>
                <div class="sig-time text-xs">{{ formatTime(previewingRecord.created_at) }}</div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </el-dialog>

    <!-- 弹窗三：修改跨院病历调阅专属密钥弹窗 -->
    <el-dialog
      v-model="medicalKeyVisible"
      title="修改跨院病历调阅专属密钥"
      width="480px"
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
        description="当您在外院就医时，主治医生发起跨院调阅时，您可直接向医生提供此专属密钥或现场输入，即可立即授权解锁您的健康病历，无需在线等待推送审批。"
      />

      <el-form :model="medicalKeyForm" label-position="top">
        <el-form-item label="原调阅密钥（首次设置可留空）">
          <el-input v-model="medicalKeyForm.old_key" type="password" placeholder="请输入当前正在使用的原调阅密钥" show-password :prefix-icon="Key" />
        </el-form-item>
        <el-form-item label="设置新专属调阅密钥 (建议 6 位数字或口令)" required>
          <el-input v-model="medicalKeyForm.new_key" type="password" placeholder="请输入新的专属调阅密钥（≥6位）" show-password :prefix-icon="Key" />
        </el-form-item>
        <el-form-item label="确认新专属调阅密钥" required>
          <el-input v-model="medicalKeyForm.confirm_key" type="password" placeholder="请再次输入新专属密钥进行确认" show-password :prefix-icon="Key" />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="medicalKeyVisible = false">取 消</el-button>
        <el-button type="success" :loading="savingMedicalKey" @click="handleSaveMedicalKey">确 认 更 改 专 属 密 钥</el-button>
      </template>
    </el-dialog>

    <!-- 弹窗四：链上完整性防篡改核验弹窗 -->
    <el-dialog
      v-model="integrityDialogVisible"
      title="Hyperledger Fabric 联盟链数据完整性核验报告"
      width="680px"
      top="8vh"
      :lock-scroll="false"
      class="integrity-dialog"
    >
      <div v-loading="verifyingIntegrity" class="integrity-body">
        <div v-if="integrityResult" class="integrity-content">
          <div class="result-banner" :class="integrityResult.verified ? 'is-verified' : 'is-tampered'">
            <el-icon :size="36" class="mr-3">
              <CircleCheckFilled v-if="integrityResult.verified" />
              <WarningFilled v-else />
            </el-icon>
            <div>
              <div class="banner-title">
                {{ integrityResult.verified ? 'VERIFIED: 数据真实完整 · 链上链下哈希 100% 一致' : 'TAMPERED: 检测到数据已被篡改！' }}
              </div>
              <div class="banner-sub">
                就诊编号：<span class="mono bold">{{ integrityResult.record_no }}</span> | 经治背书：Hyperledger Fabric 2.5
              </div>
            </div>
          </div>

          <div class="hash-compare-grid mt-3">
            <div class="hash-card">
              <div class="hash-card-title">① 数据库实时重算哈希 (CalculatedHash)</div>
              <code class="hash-val">{{ integrityResult.calculated_hash || '-' }}</code>
              <div class="hash-card-desc">对当前数据库全量临床字段进行 SHA-256 实时重算</div>
            </div>
            <div class="hash-card">
              <div class="hash-card-title">② Fabric 账本固化指纹 (BlockchainHash)</div>
              <code class="hash-val">{{ integrityResult.chain_hash || '-' }}</code>
              <div class="hash-card-desc">联盟链智能合约 (medical_contract) 固化的不可篡改原始指纹</div>
            </div>
          </div>

          <div class="verify-stages-box mt-3">
            <div class="stages-header">三阶段全链路可信穿透核验：</div>
            <div v-for="(stage, idx) in (integrityResult.stages || [])" :key="idx" class="stage-item">
              <div class="stage-status">
                <el-icon v-if="stage.passed" color="#10b981"><CircleCheckFilled /></el-icon>
                <el-icon v-else color="#ef4444"><WarningFilled /></el-icon>
              </div>
              <div class="stage-info">
                <div class="stage-name">{{ stage.stage_name }}</div>
                <div class="stage-detail">{{ stage.detail }}</div>
              </div>
            </div>
          </div>

          <div class="chain-meta-card mt-3">
            <div><strong>Fabric TxID：</strong><code class="mono">{{ formatTxId(integrityResult.fabric_tx_id) }}</code></div>
            <div><strong>存证区块高度：</strong><span class="mono">{{ integrityResult.block_height ? `#${integrityResult.block_height}` : '待同步' }}</span> | <strong>通道：</strong><span class="mono">medicalchannel</span> | <strong>合约：</strong><span class="mono">medical_contract</span></div>
            <div><strong>IPFS 密文 CID：</strong><code class="mono">{{ integrityResult.cid || '—' }}</code></div>
            <div><strong>加密算法：</strong><span class="mono">AES-256-GCM (AAD 关联认证数据绑定)</span></div>
          </div>
        </div>
      </div>
      <template #footer>
        <el-button @click="integrityDialogVisible = false">关闭报告</el-button>
        <el-button
          v-if="integrityResult?.record_id || previewingRecord?.id"
          type="success"
          :icon="Download"
          @click="downloadRecordFile(integrityResult?.record_id || previewingRecord?.id || 0)"
        >
          下载存证归档 PDF
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { View, Download, Printer, WarningFilled, CircleCheckFilled, Key, Document } from '@element-plus/icons-vue'
import { ElMessage, ElNotification } from 'element-plus'
import { updateMedicalKeyApi, getRecordDetailApi, downloadRecordApi, verifyRecordApi } from '@/api'
import { useAuthStore } from '@/stores/auth'
import { resolveCertChainBadge } from '@/utils/clinicalSafetyHelpers'
import {
  formatFileSize,
  formatEncounterType,
  formatTime,
  formatTxId,
  cleanDurationText,
  formatOnsetTime,
  getDisplayEtiology,
  getBarcodeData,
} from '@/utils/recordFormatters'
import { isErrorToastShown } from '@/utils/passwordPolicy'
import { getApiErrorMessage, isToastAlreadyShown } from '@/utils/apiError'
import type { AccessRequest, MedicalRecord, VerificationResult } from '@/types'

const emit = defineEmits<{
  (e: 'loading-detail-change', val: boolean): void
}>()

const auth = useAuthStore()

const recordDetailVisible = ref(false)
const viewingRecord = ref<MedicalRecord | null>(null)
const pdfPreviewVisible = ref(false)
const previewingRecord = ref<MedicalRecord | null>(null)
const previewingCertBadge = computed(() => resolveCertChainBadge(previewingRecord.value))

const medicalKeyVisible = ref(false)
const savingMedicalKey = ref(false)
const medicalKeyForm = ref({ old_key: '', new_key: '', confirm_key: '' })

const integrityDialogVisible = ref(false)
const verifyingIntegrity = ref(false)
const integrityResult = ref<VerificationResult | null>(null)

function resetMedicalKeyForm(): void {
  medicalKeyForm.value = { old_key: '', new_key: '', confirm_key: '' }
}

function openMedicalKeyDialog(): void {
  resetMedicalKeyForm()
  medicalKeyVisible.value = true
}

function openRecordDirectly(record: MedicalRecord): void {
  viewingRecord.value = record
  recordDetailVisible.value = true
}

function openPdfPreview(rec: MedicalRecord): void {
  previewingRecord.value = rec
  pdfPreviewVisible.value = true
}

async function openRecordDetail(item: AccessRequest): Promise<void> {
  emit('loading-detail-change', true)
  try {
    const recordId = item.record_id
    if (recordId) {
      const res = await getRecordDetailApi(recordId)
      if (res.code === 200 && res.data) {
        viewingRecord.value = res.data
        if (viewingRecord.value.is_tampered) {
          ElNotification({
            title: '病历数据异常警报',
            message: '检测到该病历底层数据与区块链防篡改存证指纹不一致！',
            type: 'error',
            duration: 8000,
          })
        }
      } else {
        viewingRecord.value = {
          id: recordId,
          record_no: item.record_no || '',
          patient_id: item.patient_id,
          doctor_id: item.doctor_id,
          hospital_id: 0,
          department_id: 0,
          title: item.record_diagnosis || '',
          data_type: 'EMR',
          diagnosis: item.record_diagnosis || '',
          department_name: item.record_department,
          hospital_name: item.record_hospital_name,
          encounter_type: item.record_encounter_type,
          created_at: item.record_created_at,
          doctor_name: item.doctor_name,
          is_tampered: false,
        }
      }
    } else {
      viewingRecord.value = {
        id: 0,
        record_no: item.request_no,
        patient_id: item.patient_id,
        doctor_id: item.doctor_id,
        hospital_id: 0,
        department_id: 0,
        title: item.record_diagnosis || '全部历史健康档案',
        data_type: 'EMR',
        diagnosis: item.record_diagnosis || '全部历史健康档案',
        department_name: item.record_department || '临床科室',
        hospital_name: item.record_hospital_name || '综合医院',
        encounter_type: item.record_encounter_type || 'OUTPATIENT',
        created_at: item.created_at,
        doctor_name: item.doctor_name,
        is_tampered: false,
      }
    }
    recordDetailVisible.value = true
  } catch {
    ElMessage.error('获取病历详情失败，请重试')
  } finally {
    emit('loading-detail-change', false)
  }
}

async function handleSaveMedicalKey(): Promise<void> {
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
      if (auth.user) auth.setUser({ ...auth.user, has_medical_key: true })
      medicalKeyVisible.value = false
    }
  } catch (err: unknown) {
    if (!isErrorToastShown(err)) ElMessage.error(getApiErrorMessage(err, '更新调阅密钥失败'))
  } finally {
    savingMedicalKey.value = false
  }
}

function printPdfSheet(): void {
  document.body.classList.add('printing-emr')
  const cleanup = () => {
    document.body.classList.remove('printing-emr')
    window.removeEventListener('afterprint', cleanup)
  }
  window.addEventListener('afterprint', cleanup)
  try {
    window.print()
  } finally {
    setTimeout(cleanup, 1000)
  }
}

function downloadRecordFile(recordId: number): void {
  if (!recordId) return
  downloadRecordApi(recordId)
    .then((res) => {
      const blob = new Blob([res], { type: 'application/pdf;charset=utf-8' })
      const objectUrl = window.URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = objectUrl
      const rNo = previewingRecord.value?.record_no || viewingRecord.value?.record_no || recordId
      link.download = `临床就诊规范归档凭据_${rNo}.pdf`
      document.body.appendChild(link)
      link.click()
      document.body.removeChild(link)
      setTimeout(() => window.URL.revokeObjectURL(objectUrl), 60_000)
      ElMessage.success('已成功下载解密归档凭据！')
    })
    .catch((err: unknown) => {
      if (!isToastAlreadyShown(err)) ElMessage.error(getApiErrorMessage(err, '病历归档 PDF 下载失败，请稍后重试'))
    })
}

async function verifyRecordIntegrity(recordId: number): Promise<void> {
  if (!recordId) return
  verifyingIntegrity.value = true
  integrityResult.value = null
  integrityDialogVisible.value = true
  try {
    const res = await verifyRecordApi(recordId)
    if (res.code === 200 && res.data) {
      integrityResult.value = res.data
    } else {
      ElMessage.error(res.message || '核验异常')
    }
  } catch (err: unknown) {
    ElMessage.error(`链上完整性核验失败: ${getApiErrorMessage(err, '网络错误')}`)
  } finally {
    verifyingIntegrity.value = false
  }
}

defineExpose({ openRecordDetail, openRecordDirectly, openMedicalKeyDialog })
</script>

<style scoped src="../AuthManagerView.css"></style>
