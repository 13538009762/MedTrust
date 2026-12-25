<template>
  <div class="page-container">
    <div class="page-header">
      <div>
        <h2 class="page-title">医疗数据防篡改动态对比核验工作台</h2>
        <p class="page-sub">从 IPFS 拉取密文并在内存流式解密，重算明文及多维综合哈希，实时比对 Fabric 账本原始指纹，实现动态闭环验真</p>
      </div>
    </div>

    <!-- 选择核验记录与演练操作栏 -->
    <el-card shadow="hover" class="box-card mb-4">
      <div class="verify-bar">
        <el-select
          v-model="selectedRecordId"
          filterable
          remote
          reserve-keyword
          :remote-method="searchRecordsRemote"
          :loading="searchingRecords"
          placeholder="搜索病历单号、患者姓名或选择档案"
          style="width: min(380px, 100%);"
        >
          <el-option
            v-for="r in records"
            :key="r.id"
            :label="`${r.record_no} - 患者: ${r.patient_name || '已脱敏档案'} (${r.hospital_name || '未知机构'})`"
            :value="r.id"
          />
        </el-select>
        <el-button type="primary" :loading="verifying" :disabled="!selectedRecordId" @click="triggerVerify">立即发起链上动态核验</el-button>
        <el-button
          type="info"
          plain
          :disabled="!verifyResult"
          :title="verifyResult ? '查看链上原始资产载荷' : '请先发起链上动态核验获取真实账本原值'"
          @click="showRawAssetModal = true"
        >
          查看区块链原始存证 (Raw Asset)
        </el-button>
        <el-button
          type="danger"
          plain
          :loading="tampering"
          :disabled="!canSimulateTamper"
          :title="canSimulateTamper ? '向已完成终诊上链病历注入可逆模拟篡改' : '仅已完成终诊归档且已上链存证的病历允许模拟篡改演练'"
          @click="simulateTamper"
        >
          模拟数据库篡改 (演练)
        </el-button>
        <el-button v-if="hasTampered" type="success" :loading="restoring" @click="restoreTamper">
          恢复原始基准数据 (撤销篡改)
        </el-button>
      </div>
    </el-card>

    <!-- 核验结论看板 -->
    <el-card v-if="verifyResult" shadow="hover" class="box-card mb-4">
      <div class="result-badge" :class="verifyResult.verified ? 'verified-bg' : (isResultTampered ? 'tampered-bg' : 'pending-bg')">
        <el-icon :size="48" class="result-icon">
          <CircleCheck v-if="verifyResult.verified" />
          <CircleClose v-else />
        </el-icon>
        <div class="result-info">
          <div class="result-title">
            {{
              verifyResult.verified
                ? 'VERIFIED · 数据真实完整 (区块链存证一致)'
                : isResultTampered
                  ? 'TAMPER_ALERT · 检测到数据完整性哈希不匹配 (已被恶意篡改)'
                  : 'UNVERIFIED · 暂未完成链上验真 (待同步或存储节点不可达)'
            }}
          </div>
          <p class="result-desc">{{ verifyResult.message }}</p>
        </div>
      </div>

      <!-- 三阶段核验细分卡片 (密码学分层核验核心机制) -->
      <div class="stages-breakdown mb-4">
        <h4 class="stages-title">三阶段防篡改递进式密码学核验明细</h4>
        <div class="stages-grid">
          <div
            v-for="(st, idx) in stageItems"
            :key="idx"
            class="stage-card"
            :class="`stage-${st.status}`"
          >
            <div class="sc-head">
              <span class="sc-num">阶段 {{ idx + 1 }}</span>
              <span class="sc-name">{{ st.title }}</span>
              <el-tag
                size="small"
                :type="st.status === 'pass' ? 'success' : (st.status === 'pending' ? 'info' : 'danger')"
                :effect="st.status === 'fail' ? 'dark' : 'light'"
              >
                {{ st.status === 'pass' ? '通过 (Pass)' : (st.status === 'pending' ? '待核验 (Pending)' : '失配 (Alert)') }}
              </el-tag>
            </div>
            <p class="sc-detail">{{ st.detail }}</p>
            <div class="sc-vals">
              <div class="val-row">
                <span class="vl">本地重算:</span>
                <code class="vc" :class="{ 'text-danger': st.status === 'fail' }">{{ st.localVal }}</code>
              </div>
              <div class="val-row">
                <span class="vl">链上固化:</span>
                <code class="vc">{{ st.chainVal }}</code>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- 链上存证哈希对比明细 -->
      <div class="hash-compare-box">
        <div class="hash-row">
          <div class="hash-header">
            <span class="hash-label">1. 数据库当前 18 项临床核心字段 SHA-256 综合摘要 (H_calc):</span>
            <el-tag size="small" :type="verifyResult.verified ? 'success' : 'danger'">
              {{ verifyResult.verified ? '校验匹配' : '哈希突变' }}
            </el-tag>
          </div>
          <HashCapsule :value="verifyResult.calculated_hash" :truncate="false" label="数据库计算摘要 H_calc" />
        </div>
        <div class="hash-row">
          <div class="hash-header">
            <span class="hash-label">2. Fabric 联盟链账本固化原始 ClinicalHash (H_chain):</span>
            <el-tag size="small" type="info">区块高度不可篡改</el-tag>
          </div>
          <HashCapsule :value="verifyResult.chain_hash" :truncate="false" label="Fabric 基准哈希 H_chain" />
        </div>
        <div class="hash-row">
          <span class="hash-label">3. 链下 IPFS 内容寻址唯一标识 (CID):</span>
          <HashCapsule :value="verifyResult.cid" :truncate="false" label="IPFS CID" empty-text="待同步" />
        </div>
        <div class="hash-row">
          <span class="hash-label">4. 联盟链存证交易凭证 (Fabric TxID):</span>
          <div class="flex items-center gap-2 flex-wrap">
            <HashCapsule :value="verifyResult.fabric_tx_id" :truncate="false" label="Fabric TxID" empty-text="待同步" />
            <span class="text-xs text-slate-500 mono">
              {{ verifyResult.block_height ? `(区块高度: #${verifyResult.block_height})` : '(区块高度: 待同步)' }}
            </span>
          </div>
        </div>
      </div>
    </el-card>

    <!-- 医疗数据可信流转 14 节点全生命周期时间线 -->
    <el-card shadow="hover" class="box-card">
      <TrustedFlowTimeline :record="selectedRecord" :tampered="hasTampered" :verified="Boolean(verifyResult)" />
    </el-card>

    <!-- 区块链原始存证弹窗 (Raw Asset Modal) -->
    <el-dialog
      v-model="showRawAssetModal"
      title="Hyperledger Fabric 账本状态数据库原始存证 (Raw Asset Payload)"
      width="min(780px, 94vw)"
      :lock-scroll="false"
    >
      <div class="raw-asset-container">
        <div class="ra-banner">
          <span>● 通道: <strong>medicalchannel</strong> | 智能合约: <strong>medical_contract</strong> | 接口: <strong>QueryMedicalAsset</strong></span>
          <el-button size="small" type="primary" plain @click="copyRawJSON">复制原始 JSON</el-button>
        </div>
        <pre class="ra-json-code"><code>{{ formattedRawAsset }}</code></pre>
      </div>
      <template #footer>
        <el-button @click="showRawAssetModal = false">关闭</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import { useRoute } from 'vue-router'
import { CircleCheck, CircleClose } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { copyTextToClipboard } from '@/utils/clipboardToast'
import { isErrorToastShown } from '@/utils/passwordPolicy'
import { getApiErrorMessage } from '@/utils/apiError'
import HashCapsule from '@/components/common/HashCapsule.vue'
import TrustedFlowTimeline from '../../components/TrustedFlowTimeline.vue'
import {
  listRecordsApi,
  getRecordDetailApi,
  verifyRecordApi,
  simulateTamperRecordApi,
  restoreRecordApi
} from '../../api'
import type { MedicalRecord, VerificationResult } from '@/types'

const route = useRoute()
const records = ref<MedicalRecord[]>([])
const searchingRecords = ref(false)
const selectedRecordId = ref<number | null>(null)
const verifying = ref(false)
const tampering = ref(false)
const restoring = ref(false)
const hasTampered = ref(false)
const verifyResult = ref<(VerificationResult & { network?: string }) | null>(null)
const showRawAssetModal = ref(false)

let verifyOpSeq = 0
let isUnmounted = false

const selectedRecord = computed(() => {
  return records.value.find(r => r.id === selectedRecordId.value) || null
})

const canSimulateTamper = computed(() => {
  return Boolean(selectedRecord.value?.id && selectedRecord.value?.fabric_tx_id && selectedRecord.value?.status === 'COMPLETED')
})

const isResultTampered = computed(() => {
  return Boolean(verifyResult.value && verifyResult.value.is_tampered === true)
})

// 切换待核验病历时立即使在途异步操作失效并清空上一条病历的核验结果与篡改标记，防止结果串档误恢复
watch(selectedRecordId, () => {
  verifyOpSeq++
  verifying.value = false
  tampering.value = false
  restoring.value = false
  verifyResult.value = null
  hasTampered.value = Boolean(selectedRecord.value?.is_tampered)
})

const stageItems = computed(() => {
  const vr = verifyResult.value
  if (vr && Array.isArray(vr.stages) && vr.stages.length === 3) {
    return vr.stages.map((s) => {
      const passed = Boolean(s.passed)
      return {
        title: s.stage_name,
        passed,
        status: passed ? ('pass' as const) : ('fail' as const),
        localVal: s.local_val || '-',
        chainVal: s.chain_val || '-',
        detail: s.detail || ''
      }
    })
  }
  if (!vr) {
    return [
      {
        title: '阶段一：IPFS 密文拉取与原始文件完整性核验',
        passed: false,
        status: 'pending' as const,
        localVal: '待执行实时核验',
        chainVal: '待执行实时核验',
        detail: '尚未触发实时核验，请点击「执行防篡改实时核验」以向 IPFS 节点发起在线比对。'
      },
      {
        title: '阶段二：结构化临床病历 SHA-256 综合摘要核验',
        passed: false,
        status: 'pending' as const,
        localVal: '待执行实时核验',
        chainVal: '待执行实时核验',
        detail: '尚未触发实时核验，请点击「执行防篡改实时核验」以重算临床字段摘要并与账本基准比对。'
      },
      {
        title: '阶段三：联盟链身份与交易存证核验',
        passed: false,
        status: 'pending' as const,
        localVal: '待执行实时核验',
        chainVal: '待执行实时核验',
        detail: '尚未触发实时核验，请点击「执行防篡改实时核验」以查询 Fabric 账本交易状态与区块高度。'
      }
    ]
  }
  const rec: Partial<MedicalRecord> = selectedRecord.value || {}
  const pass = Boolean(vr.verified)

  const fileH = (rec.files && rec.files[0]?.file_hash) || ''
  const calcH = vr.calculated_hash || rec.current_hash || ''
  const chainH = vr.chain_hash || rec.chain_hash || ''
  const rawTx = vr.fabric_tx_id || rec.fabric_tx_id || ''
  const txID = rawTx ? String(rawTx).replace(/^0x/i, '') : ''
  const bHeight = vr.block_height || rec.block_height || null

  return [
    {
      title: '阶段一：IPFS 密文拉取与原始文件完整性校验',
      passed: Boolean(fileH),
      status: fileH ? ('pass' as const) : ('pending' as const),
      localVal: fileH || '无附件哈希',
      chainVal: fileH || '无附件哈希',
      detail: fileH
        ? '后端未返回分阶段明细，当前仅展示关联附件登记哈希；完整校验结论以实时核验接口返回为准。'
        : '当前病历未登记链下附件哈希。'
    },
    {
      title: '阶段二：结构化临床病历 SHA-256 规范综合摘要验真',
      passed: pass,
      status: pass ? ('pass' as const) : ('fail' as const),
      localVal: calcH || '待同步',
      chainVal: chainH || '待同步',
      detail: pass
        ? '数据库临床结构化字段综合摘要与账本记录一致。'
        : '临床结构化字段综合摘要与账本基准不一致或待完成核验。'
    },
    {
      title: '阶段三：联盟链身份与交易存证核验',
      passed: Boolean(txID),
      status: txID ? ('pass' as const) : ('pending' as const),
      localVal: txID || '待同步',
      chainVal: bHeight ? `Block #${bHeight} | ${vr.network || 'medicalchannel'}` : `区块高度待同步 | ${vr.network || 'medicalchannel'}`,
      detail: '交易哈希与区块高度来自后端实时查询结果（背书节点明细以服务端 stages 返回为准）。'
    }
  ]
})

const formattedRawAsset = computed(() => {
  const rec: Partial<MedicalRecord> = selectedRecord.value || {}
  const vr = verifyResult.value
  const raw = (vr && vr.raw_asset) || {
    record_id: rec.record_no || '—',
    patient_id: rec.patient_id != null ? String(rec.patient_id) : '—',
    cid: (rec.files && rec.files[0]?.ipfs_cid) || '待同步',
    file_hash: (rec.files && rec.files[0]?.file_hash) || '待同步',
    clinical_hash: rec.chain_hash || '待同步',
    hospital_id: rec.hospital_id != null ? String(rec.hospital_id) : '—',
    creator_id: rec.doctor_id != null ? String(rec.doctor_id) : '—',
    data_type: rec.data_type || 'EMR',
    create_time: rec.created_at || '—',
  }
  return JSON.stringify(raw, null, 2)
})

async function copyRawJSON() {
  const ok = await copyTextToClipboard(formattedRawAsset.value)
  if (ok) {
    ElMessage.success('区块链原始存证 JSON 已复制到剪贴板！')
  } else {
    ElMessage.warning('复制失败，请手动划选')
  }
}

let remoteSearchSeq = 0

async function searchRecordsRemote(query: string) {
  const seq = ++remoteSearchSeq
  searchingRecords.value = true
  try {
    const res = await listRecordsApi({ keyword: query.trim(), page: 1, page_size: 50 })
    if (isUnmounted || seq !== remoteSearchSeq) return
    if (res.code === 200 && Array.isArray(res.data)) {
      const current = selectedRecord.value
      const next = [...res.data]
      if (current && !next.some(r => r.id === current.id)) {
        next.unshift(current)
      }
      records.value = next
    }
  } catch (err) {
    if (seq !== remoteSearchSeq) return
    console.error(err)
  } finally {
    if (seq === remoteSearchSeq) {
      searchingRecords.value = false
    }
  }
}

onMounted(async () => {
  isUnmounted = false
  const queryRecordId = Number(route.query.record_id || 0)
  const queryRecordNo = typeof route.query.record_no === 'string' ? route.query.record_no.trim() : ''
  try {
    const res = await listRecordsApi({ page: 1, page_size: 50 })
    if (isUnmounted) return
    if (res.code === 200 && Array.isArray(res.data)) {
      records.value = res.data
    }

    if (queryRecordId > 0) {
      let matched = records.value.find(r => r.id === queryRecordId)
      if (!matched) {
        try {
          const detailRes = await getRecordDetailApi(queryRecordId)
          if (detailRes?.code === 200 && detailRes.data) {
            matched = detailRes.data
            records.value = [matched, ...records.value]
          }
        } catch {}
      }
      if (matched) {
        selectedRecordId.value = matched.id
        await triggerVerify()
        return
      }
    } else if (queryRecordNo) {
      let matched = records.value.find(r => r.record_no === queryRecordNo)
      if (!matched) {
        const searchRes = await listRecordsApi({ keyword: queryRecordNo, page: 1, page_size: 20 })
        if (searchRes?.code === 200 && Array.isArray(searchRes.data) && searchRes.data.length) {
          matched = searchRes.data.find((r) => r.record_no === queryRecordNo) || searchRes.data[0]
          if (matched && !records.value.some(r => r.id === matched?.id)) {
            records.value = [matched, ...records.value]
          }
        }
      }
      if (matched) {
        selectedRecordId.value = matched.id
        await triggerVerify()
        return
      }
    }

    if (records.value.length > 0 && !selectedRecordId.value) {
      selectedRecordId.value = records.value[0].id
    }
  } catch (err) {
    console.error(err)
  }
})

onUnmounted(() => {
  isUnmounted = true
  verifyOpSeq++
})

async function triggerVerify() {
  const targetId = selectedRecordId.value
  if (!targetId) return
  const seq = ++verifyOpSeq
  verifying.value = true
  try {
    const res = await verifyRecordApi(targetId)
    if (isUnmounted || seq !== verifyOpSeq || selectedRecordId.value !== targetId) return
    if (res.code === 200 && res.data) {
      verifyResult.value = res.data
      hasTampered.value = Boolean(res.data.is_tampered)
      if (res.data.verified) {
        ElMessage.success('核验通过：IPFS 文件指纹与 Fabric 账本凭据完全一致！')
      } else if (res.data.is_tampered) {
        ElMessage.error('核验失败：检测到病历已被篡改，系统已记录高危审计警报！')
      } else {
        ElMessage.warning(res.data.message || '该病历暂未完成链上最终验真')
      }
    }
  } catch (err: unknown) {
    if (isUnmounted || seq !== verifyOpSeq) return
    if (!isErrorToastShown(err)) {
      ElMessage.error(getApiErrorMessage(err, '核验请求失败'))
    }
  } finally {
    if (!isUnmounted && seq === verifyOpSeq) {
      verifying.value = false
    }
  }
}

async function simulateTamper() {
  const targetId = selectedRecordId.value
  if (!targetId) {
    ElMessage.warning('请先选择需要篡改演示的病历')
    return
  }
  const seq = ++verifyOpSeq
  try {
    await ElMessageBox.confirm(
      `该操作会向所选病历（${selectedRecord.value?.record_no || targetId}）的底层数据库记录注入模拟篡改数据用于安全对抗演练，演练后需点击「恢复原始基准数据」还原。确定继续吗？`,
      '高危安全演练二次确认',
      {
        confirmButtonText: '确认执行模拟篡改',
        cancelButtonText: '取消',
        type: 'warning',
      }
    )
  } catch {
    return
  }
  if (isUnmounted || seq !== verifyOpSeq || selectedRecordId.value !== targetId) return
  tampering.value = true
  try {
    const res = await simulateTamperRecordApi(targetId)
    if (isUnmounted || seq !== verifyOpSeq || selectedRecordId.value !== targetId) return
    if (res.code === 200 && res.data) {
      verifyResult.value = res.data
      hasTampered.value = true
      ElMessage.error('【演示攻击成功】已向数据库注入非法篡改数据，动态验真系统已识别异常并触发高危警报！')
    }
  } catch (err: unknown) {
    if (isUnmounted || seq !== verifyOpSeq) return
    if (!isErrorToastShown(err)) {
      ElMessage.error(getApiErrorMessage(err, '模拟篡改请求失败'))
    }
  } finally {
    if (!isUnmounted && seq === verifyOpSeq) {
      tampering.value = false
    }
  }
}

async function restoreTamper() {
  const targetId = selectedRecordId.value
  if (!targetId) return
  const seq = ++verifyOpSeq
  restoring.value = true
  try {
    const res = await restoreRecordApi(targetId)
    if (isUnmounted || seq !== verifyOpSeq || selectedRecordId.value !== targetId) return
    if (res.code === 200 && res.data) {
      verifyResult.value = res.data
      hasTampered.value = Boolean(res.data?.is_tampered)
      if (res.data?.verified) {
        ElMessage.success('基准数据已恢复！重算 SHA-256 与 Fabric 链上指纹恢复一致，校验通过。')
      } else {
        ElMessage.warning(res.message || '已尝试恢复基准字段，但复验仍未通过，请核查详情')
      }
    }
  } catch (err: unknown) {
    if (isUnmounted || seq !== verifyOpSeq) return
    if (!isErrorToastShown(err)) {
      ElMessage.error(getApiErrorMessage(err, '恢复请求失败'))
    }
  } finally {
    if (!isUnmounted && seq === verifyOpSeq) {
      restoring.value = false
    }
  }
}
</script>

<style scoped>
.page-container {
  max-width: 1200px;
  margin: 0 auto;
}
.page-header {
  margin-bottom: 20px;
}
.page-title {
  font-size: 20px;
  font-weight: 750;
  color: #0f172a;
}
.page-sub {
  font-size: 13px;
  color: #64748b;
  margin-top: 4px;
}
.box-card {
  border-radius: var(--mt-radius-md, 10px);
}
.mb-4 {
  margin-bottom: 16px;
}
.verify-bar {
  display: flex;
  gap: 12px;
  align-items: center;
  flex-wrap: wrap;
}
.result-badge {
  display: flex;
  align-items: center;
  gap: 16px;
  padding: 20px 24px;
  border-radius: 12px;
  margin-bottom: 20px;
}
.verified-bg {
  background: #ecfdf5;
  border: 1px solid #6ee7b7;
  color: #047857;
}
.tampered-bg {
  background: #fef2f2;
  border: 1px solid #fca5a5;
  color: #b91c1c;
}
.pending-bg {
  background: #fffbeb;
  border: 1px solid #fcd34d;
  color: #92400e;
}
.result-icon {
  flex-shrink: 0;
}
.result-title {
  font-size: 17px;
  font-weight: 800;
  margin-bottom: 4px;
}
.result-desc {
  font-size: 13px;
  margin: 0;
  opacity: 0.9;
}
.stages-breakdown {
  background: #f8fafc;
  padding: 16px;
  border-radius: 10px;
  border: 1px solid #e2e8f0;
}
.stages-title {
  margin: 0 0 12px 0;
  font-size: 14px;
  font-weight: 700;
  color: #1e293b;
}
.stages-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
  gap: 14px;
}
.stage-card {
  background: #ffffff;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  padding: 12px;
  border-left: 4px solid #10b981;
}
.stage-fail {
  border-left-color: #ef4444;
  background: #fff5f5;
}
.stage-pending {
  border-left-color: #94a3b8;
  background: #f8fafc;
}
.sc-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 6px;
}
.sc-num {
  font-size: 11px;
  background: #e2e8f0;
  color: #334155;
  font-weight: 700;
  padding: 1px 6px;
  border-radius: 4px;
}
.sc-name {
  font-size: 13px;
  font-weight: 700;
  color: #0f172a;
}
.sc-detail {
  font-size: 12px;
  color: #475569;
  line-height: 1.45;
  margin: 0 0 8px 0;
}
.sc-vals {
  font-size: 11px;
  background: #f8fafc;
  padding: 6px 8px;
  border-radius: 4px;
}
.val-row {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 3px;
}
.val-row:last-child {
  margin-bottom: 0;
}
.vl {
  color: #64748b;
  flex-shrink: 0;
}
.vc {
  font-family: var(--mt-font-mono, monospace);
  word-break: break-all;
  color: #0f172a;
}
.text-danger {
  color: #dc2626 !important;
  font-weight: 700;
}
.hash-compare-box {
  background: #f8fafc;
  padding: 16px;
  border-radius: 10px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.hash-row {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.hash-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.hash-label {
  font-size: 13px;
  color: #475569;
  font-weight: 600;
}
.hash-code {
  background: #ffffff;
  padding: 8px 12px;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  font-size: 13px;
  color: #0f172a;
  word-break: break-all;
}
.mismatch-code {
  background: #fff1f2;
  border-color: #fda4af;
  color: #be123c;
  font-weight: 600;
}
.text-muted {
  color: #64748b;
}
.raw-asset-container {
  background: #0f172a;
  color: #e2e8f0;
  border-radius: 8px;
  padding: 14px;
}
.ra-banner {
  display: flex;
  justify-content: space-between;
  align-items: center;
  border-bottom: 1px solid #334155;
  padding-bottom: 10px;
  margin-bottom: 12px;
  font-size: 12px;
  color: #94a3b8;
}
.ra-banner strong {
  color: #38bdf8;
}
.ra-json-code {
  margin: 0;
  font-family: var(--mt-font-mono, monospace);
  font-size: 12px;
  line-height: 1.5;
  color: #a7f3d0;
  max-height: 450px;
  overflow-y: auto;
}
</style>
