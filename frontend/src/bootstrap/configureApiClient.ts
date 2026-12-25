import { ElMessage } from 'element-plus'
import router from '../router'
import { useAuthStore } from '../stores/auth'
import {
  configureApiClient,
  resetApiClientStateForTest,
  type SessionInvalidReason,
} from '../api/client'

let isHandling401 = false
let reset401Timer: ReturnType<typeof setTimeout> | null = null
let isHandlingDisabled = false
let resetDisabledTimer: ReturnType<typeof setTimeout> | null = null

export function resetApiClientBootstrapForTest(): void {
  if (reset401Timer) {
    clearTimeout(reset401Timer)
    reset401Timer = null
  }
  if (resetDisabledTimer) {
    clearTimeout(resetDisabledTimer)
    resetDisabledTimer = null
  }
  isHandling401 = false
  isHandlingDisabled = false
  resetApiClientStateForTest()
}

function redirectToLogin(preserveRedirect: boolean): void {
  if (router.currentRoute.value.name === 'login') return
  if (preserveRedirect) {
    const currentFullPath = router.currentRoute.value.fullPath
    if (currentFullPath && currentFullPath !== '/' && !currentFullPath.startsWith('/login')) {
      router.replace({ path: '/login', query: { redirect: currentFullPath } })
      return
    }
  }
  router.replace('/login')
}

function handleSessionInvalidated(
  reason: SessionInvalidReason,
  message: string,
  options: { silent: boolean; preserveRedirect: boolean }
): void {
  // 同步清空 Pinia 内存态与 sessionStorage，避免 router.beforeEach 读取残留 auth.token 陷入登录重定向死循环
  try {
    useAuthStore().clearAuth()
  } catch {
    sessionStorage.removeItem('medtrust_token')
    sessionStorage.removeItem('medtrust_user')
  }

  if (reason === 'EXPIRED') {
    if (!isHandling401) {
      isHandling401 = true
      redirectToLogin(options.preserveRedirect)
      if (reset401Timer) clearTimeout(reset401Timer)
      reset401Timer = setTimeout(() => {
        isHandling401 = false
        reset401Timer = null
      }, 1500)
    }
  } else if (!isHandlingDisabled) {
    isHandlingDisabled = true
    redirectToLogin(false)
    if (resetDisabledTimer) clearTimeout(resetDisabledTimer)
    resetDisabledTimer = setTimeout(() => {
      isHandlingDisabled = false
      resetDisabledTimer = null
    }, 1500)
  }

  if (!options.silent) {
    ElMessage.error({ message, grouping: true })
  }
}

export function initApiClient(): void {
  configureApiClient({
    getToken: () => sessionStorage.getItem('medtrust_token') || '',
    onSessionInvalidated: handleSessionInvalidated,
    onErrorToast: (message) => {
      ElMessage.error({ message, grouping: true })
    },
    isAccountDisabledPayload: (data) => {
      const payload = data as { message?: string; data?: { reason?: string } } | null | undefined
      return (
        payload?.data?.reason === 'ACCOUNT_DISABLED' ||
        (typeof payload?.message === 'string' && payload.message.includes('停用封禁'))
      )
    },
    shouldSuppressErrorToast: (status, data) => {
      const payload = data as { data?: { require_handover_confirm?: boolean } } | null | undefined
      return status === 409 && Boolean(payload?.data?.require_handover_confirm)
    },
  })
}
