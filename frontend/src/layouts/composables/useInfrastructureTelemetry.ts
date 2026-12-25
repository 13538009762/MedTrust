import { ref, computed, onScopeDispose } from 'vue'
import { getBlockchainStatusApi } from '@/api'
import type { BlockchainStatus } from '@/types'

type IdleCallbackWindow = Window & {
  requestIdleCallback?: (cb: () => void, opts?: { timeout: number }) => number
  cancelIdleCallback?: (id: number) => void
}

export function useInfrastructureTelemetry(getRole: () => string | undefined) {
  const chainStatusLoaded = ref(false)
  const chainStatus = ref<BlockchainStatus>({
    mode: 'fabric',
    connected: false,
    network: 'medicalchannel',
    chaincode: 'medical_contract',
    peer: 'peer0.org1.example.com',
    latest_block: 0,
    message: '正在检测联盟链状态...',
  })

  // ── 实时临床时钟 ──
  const nowTick = ref<Date>(new Date())
  let clockTimer: ReturnType<typeof setInterval> | null = null
  let prefetchIdleHandle: number | null = null
  let prefetchFallbackTimer: ReturnType<typeof setTimeout> | null = null

  const currentClockText = computed(() => {
    const d = nowTick.value
    const h = d.getHours()
    const period = h < 12 ? '上午' : '下午'
    const hh = String(h).padStart(2, '0')
    const mm = String(d.getMinutes()).padStart(2, '0')
    return `${period} ${hh}:${mm}`
  })

  const currentDateFull = computed(() => {
    const d = nowTick.value
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${currentClockText.value}`
  })

  const displayChannelName = computed(() => {
    const net = chainStatus.value.network
    if (!net || net === 'medchannel') return 'medicalchannel'
    return net
  })

  const ipfsDotClass = computed(() => {
    if (!chainStatusLoaded.value || chainStatus.value.ipfs_connected === undefined) return 'dot-amber'
    if (chainStatus.value.ipfs_connected === false) return 'dot-red'
    return chainStatus.value.ipfs_mode === 'live' ? 'dot-green' : 'dot-amber'
  })

  const ipfsStatusTitle = computed(() => {
    if (!chainStatusLoaded.value || chainStatus.value.ipfs_connected === undefined) {
      return 'IPFS 存储状态检测中'
    }
    if (chainStatus.value.ipfs_connected === false) {
      return 'IPFS 密文节点 (离线)'
    }
    if (chainStatus.value.ipfs_mode === 'live') {
      return 'IPFS Kubo 密文节点 (在线)'
    }
    return 'IPFS 本地模拟存储 (容灾模式)'
  })

  const ipfsTooltip = computed(() => {
    if (!chainStatusLoaded.value) return '正在检测密文存储网关状态...'
    if (chainStatus.value.ipfs_message) return chainStatus.value.ipfs_message
    if (chainStatus.value.ipfs_connected === false) {
      return 'IPFS 密文存储节点当前不可达，链下附件上传与读取可能受影响'
    }
    if (chainStatus.value.ipfs_mode === 'mock') {
      return '当前运行于本地模拟 IPFS 密文目录，非实网 Kubo 节点'
    }
    if (chainStatus.value.ipfs_connected === true && chainStatus.value.ipfs_mode === 'live') {
      return '密文存储网关可用，病历附件经 AES-256-GCM 加密后写入真实 IPFS Kubo 节点'
    }
    return '后端尚未返回 IPFS 节点健康探测结果'
  })

  const chainBadgeText = computed(() => {
    if (chainStatus.value.mode === 'mock') {
      return 'Mock 账本 (容灾模式)'
    }
    if (chainStatus.value.connected) {
      return `Fabric (${displayChannelName.value}) 在线`
    }
    return 'Fabric 节点未连接'
  })

  const systemStatusLabel = computed(() => {
    if (chainStatus.value.mode === 'fabric' && chainStatus.value.connected) return '系统运行正常'
    if (chainStatus.value.mode === 'mock') return '沙箱运行正常'
    if (!chainStatusLoaded.value) return '状态检测中'
    return '链节点离线'
  })

  const chainTooltip = computed(() => {
    const net = displayChannelName.value
    const cc = chainStatus.value.chaincode === 'medical' ? 'medical_contract' : (chainStatus.value.chaincode || 'medical_contract')
    const heightText = chainStatus.value.latest_block ? `#${chainStatus.value.latest_block}` : '待同步'
    return `运行模式: ${chainStatus.value.mode} | 通道: ${net} | 合约: ${cc} | 节点: ${chainStatus.value.peer || '-'} | 最新高度: ${heightText}`
  })

  const chainBadgeClass = computed(() => {
    if (chainStatus.value.mode === 'fabric' && chainStatus.value.connected) return 'badge-fabric-ok'
    if (chainStatus.value.mode === 'mock') return 'badge-mock-dev'
    return 'badge-fabric-err'
  })

  const chainDotClass = computed(() => {
    if (chainStatus.value.mode === 'fabric' && chainStatus.value.connected) return 'dot-green'
    if (chainStatus.value.mode === 'mock') return 'dot-amber'
    return 'dot-red'
  })

  async function fetchChainStatus() {
    try {
      const res = await getBlockchainStatusApi({ silent: true })
      const st = res && res.data !== undefined ? res.data : (res as unknown as BlockchainStatus)
      if (st && st.mode) {
        chainStatus.value = st
      }
      chainStatusLoaded.value = true
    } catch {
      chainStatusLoaded.value = true
      chainStatus.value = {
        mode: 'fabric',
        connected: false,
        network: 'medicalchannel',
        chaincode: 'medical_contract',
        peer: 'peer0.org1.example.com',
        latest_block: 0,
        message: 'Fabric Unavailable: Connection Failed',
      }
    }
  }

  function startClock() {
    if (clockTimer !== null) return
    clockTimer = setInterval(() => {
      nowTick.value = new Date()
    }, 30_000)
  }

  function stopClock() {
    if (clockTimer !== null) {
      clearInterval(clockTimer)
      clockTimer = null
    }
  }

  function scheduleRouteChunksPrefetch() {
    const role = getRole()
    if (!role) return
    const prefetch = () => {
      if (role === 'technician') {
        void import('@/views/doctor/LabCenterView.vue')
          .then(() => import('@/views/PersonalView.vue'))
          .catch(() => {})
        return
      }
      if (role === 'doctor') {
        void import('@/views/doctor/CrossQueryView.vue')
          .then(() =>
            Promise.allSettled([
              import('@/views/doctor/PatientEmergencySearchView.vue'),
              import('@/views/doctor/LabCenterView.vue'),
              import('@/views/AiAssistantView.vue'),
              import('@/views/PersonalView.vue'),
            ]),
          )
          .catch(() => {})
        return
      }
      void Promise.allSettled([
        import('@/views/PersonalView.vue'),
        import('@/views/AiAssistantView.vue'),
      ])
      if (role === 'patient') {
        void import('@/views/patient/AuthManagerView.vue').catch(() => {})
        void import('@/views/patient/EmergencyNoticeView.vue').catch(() => {})
      } else if (role === 'supervisor') {
        void import('@/views/supervisor/EmergencyAuditView.vue').catch(() => {})
        void import('@/views/supervisor/AuditLogView.vue').catch(() => {})
        void import('@/views/supervisor/VerifyView.vue').catch(() => {})
      } else if (role === 'admin') {
        void import('@/views/admin/AccountApprovalView.vue').catch(() => {})
        void import('@/views/admin/HospitalManagementView.vue').catch(() => {})
        void import('@/views/supervisor/OverviewView.vue').catch(() => {})
      }
    }
    const win = window as IdleCallbackWindow
    if (typeof win.requestIdleCallback === 'function') {
      prefetchIdleHandle = win.requestIdleCallback(prefetch, { timeout: 350 })
    } else {
      prefetchFallbackTimer = setTimeout(prefetch, 180)
    }
  }

  function cancelRouteChunksPrefetch() {
    const win = window as IdleCallbackWindow
    if (prefetchIdleHandle !== null && typeof win.cancelIdleCallback === 'function') {
      win.cancelIdleCallback(prefetchIdleHandle)
      prefetchIdleHandle = null
    }
    if (prefetchFallbackTimer !== null) {
      clearTimeout(prefetchFallbackTimer)
      prefetchFallbackTimer = null
    }
  }

  onScopeDispose(() => {
    stopClock()
    cancelRouteChunksPrefetch()
  })

  return {
    chainStatusLoaded,
    chainStatus,
    currentClockText,
    currentDateFull,
    ipfsDotClass,
    ipfsStatusTitle,
    ipfsTooltip,
    chainBadgeText,
    systemStatusLabel,
    chainTooltip,
    chainBadgeClass,
    chainDotClass,
    fetchChainStatus,
    startClock,
    stopClock,
    scheduleRouteChunksPrefetch,
    cancelRouteChunksPrefetch,
  }
}
