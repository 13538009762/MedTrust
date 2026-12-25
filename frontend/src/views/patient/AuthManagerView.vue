<template>
  <div class="page-container">
    <div class="page-header">
      <div>
        <h2 class="page-title">患者知情授权与跨院审批中心</h2>
        <p class="page-sub">由患者自主控制个人医疗数据共享，在线审批外院医生门诊知情申请，生效即刻锚定 Fabric 联盟链，支持随时撤销</p>
      </div>
      <el-button type="primary" :icon="Plus" @click="dialogVisible = true">主动创建授权策略</el-button>
    </div>

    <!-- 0. 现场病历即时调阅专属密钥卡片 -->
    <div class="medical-key-banner-card mb-4">
      <div class="mkb-left">
        <div class="mkb-icon-wrap"><el-icon><Key /></el-icon></div>
        <div>
          <div class="mkb-title-row">
            <span class="mkb-title">我的跨院病历现场调阅专属密钥</span>
            <el-tag size="small" type="success" effect="dark">现场即时授权</el-tag>
          </div>
          <p class="mkb-sub">
            在其他医疗机构就诊时，您可直接向主治医生提供此密钥或在医生电脑现场输入，即可立即授权解锁您的健康病历，免去等待在线审批推送。
          </p>
        </div>
      </div>
      <div class="mkb-right">
        <div class="mkb-key-display">
          <span class="mkb-key-label">当前专属密钥：</span>
          <code class="mkb-key-code">{{ auth.user?.has_medical_key ? '已开启加密保护（未保存明文）' : '尚未设置（请点击右侧按钮设置 6 位专属密钥）' }}</code>
        </div>
        <el-button type="success" :icon="Key" size="default" @click="inspectDialogsRef?.openMedicalKeyDialog()">
          {{ auth.user?.has_medical_key ? '修改我的专属密钥' : '设置我的专属密钥' }}
        </el-button>
      </div>
    </div>

    <PendingAccessRequestsSection
      :pending-requests="pendingRequests"
      :loading-pending="loadingPending"
      :pending-loaded="pendingLoaded"
      :loading-detail="loadingDetail"
      @refresh-pending="loadPending"
      @refresh-auths="loadAuths"
      @view-record-detail="(item) => inspectDialogsRef?.openRecordDetail(item)"
      @go-to-records="goToRecords"
    />

    <AuthPolicyListSection
      :authorizations="authorizations"
      :loading="loading"
      @refresh-auths="loadAuths"
    />

    <CreateAuthPolicyDialog
      v-model="dialogVisible"
      @created="loadAuths"
      @preview-record="(rec) => inspectDialogsRef?.openRecordDirectly(rec)"
    />

    <AuthRecordInspectDialogs
      ref="inspectDialogsRef"
      @loading-detail-change="(val) => (loadingDetail = val)"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import { Plus, Key } from '@element-plus/icons-vue'
import { listAuthorizationsApi, listPendingAccessRequestsApi } from '@/api'
import { useAuthStore } from '@/stores/auth'
import { useSSE } from '@/composables/useSSE'
import PendingAccessRequestsSection from './components/PendingAccessRequestsSection.vue'
import AuthPolicyListSection from './components/AuthPolicyListSection.vue'
import CreateAuthPolicyDialog from './components/CreateAuthPolicyDialog.vue'
import AuthRecordInspectDialogs from './components/AuthRecordInspectDialogs.vue'
import type { AccessRequest, Authorization } from '@/types'

const router = useRouter()
const auth = useAuthStore()
const { addEventListener: addSSEListener } = useSSE()

const authorizations = ref<Authorization[]>([])
const pendingRequests = ref<AccessRequest[]>([])
const loading = ref(false)
const loadingPending = ref(true)
const pendingLoaded = ref(false)
const loadingDetail = ref(false)
const dialogVisible = ref(false)

const inspectDialogsRef = ref<InstanceType<typeof AuthRecordInspectDialogs>>()
let removeSSEListener: (() => void) | null = null

async function loadPending(): Promise<void> {
  loadingPending.value = true
  try {
    const res = await listPendingAccessRequestsApi()
    if (res.code === 200) {
      pendingRequests.value = Array.isArray(res.data) ? res.data : []
    }
  } catch (err) {
    console.error(err)
  } finally {
    loadingPending.value = false
    pendingLoaded.value = true
  }
}

async function loadAuths(): Promise<void> {
  loading.value = true
  try {
    const res = await listAuthorizationsApi()
    if (res.code === 200) {
      authorizations.value = Array.isArray(res.data) ? res.data : []
    }
  } finally {
    loading.value = false
  }
}

function goToRecords(): void {
  void router.push('/patient/records')
}

onMounted(() => {
  void loadAuths()
  void loadPending()
  removeSSEListener = addSSEListener((event) => {
    if (event.type === 'access_request') {
      void loadPending()
    } else if (event.type === 'key_unlock' || event.type === 'key_unlock_alert') {
      void loadAuths()
    }
  })
})

onUnmounted(() => {
  if (removeSSEListener) {
    removeSSEListener()
    removeSSEListener = null
  }
})
</script>

<style scoped src="./AuthManagerView.css"></style>
