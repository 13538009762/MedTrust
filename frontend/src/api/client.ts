import axios from 'axios'
import { ElMessage } from 'element-plus'
import router from '../router'
import { useAuthStore } from '../stores/auth'

declare module 'axios' {
  export interface AxiosRequestConfig {
    /** 静默模式：为 true 时不触发全局 ElMessage 错误弹窗（如后台轮询或 SSE 重连） */
    silent?: boolean
  }
}

const api = axios.create({
  baseURL: import.meta.env.VITE_API_BASE_URL || '/api/v1',
  timeout: 15000,
})

let isHandling401 = false
let reset401Timer: ReturnType<typeof setTimeout> | null = null
let isHandlingDisabled = false
let resetDisabledTimer: ReturnType<typeof setTimeout> | null = null

const PUBLIC_AUTH_PATHS = ['/auth/login', '/auth/register', '/auth/captcha']

function isPublicAuthRequest(url?: string): boolean {
  if (!url) return false
  return PUBLIC_AUTH_PATHS.some((p) => url.includes(p))
}

function markToastShown<T>(payload: T): T {
  if (payload && typeof payload === 'object') {
    try {
      Object.defineProperty(payload, '__toastShown', {
        value: true,
        enumerable: false,
        configurable: true,
      })
    } catch {
      ;(payload as Record<string, unknown>).__toastShown = true
    }
  }
  return payload
}

function generateRequestId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  return `req-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`
}

api.interceptors.request.use((config) => {
  const token = sessionStorage.getItem('medtrust_token')
  if (token && !isPublicAuthRequest(config.url)) {
    config.headers.Authorization = `Bearer ${token}`
  }
  if (!config.headers['X-Request-ID']) {
    config.headers['X-Request-ID'] = generateRequestId()
  }
  return config
})

api.interceptors.response.use(
  (response) => {
    return response.data
  },
  async (error) => {
    const isSilent = Boolean(error?.config?.silent)

    if (error.response) {
      let data = error.response.data
      if (typeof Blob !== 'undefined' && data instanceof Blob) {
        try {
          const blobText = await data.text()
          const parsed = JSON.parse(blobText)
          if (parsed && typeof parsed === 'object') {
            data = parsed
          }
        } catch {
          // 非 JSON Blob（如二进制流异常），包装为 Error 对象避免向原始 Blob 挂载动态属性
          const blobErr = new Error('文件下载或接口返回异常') as Error & { blob?: Blob }
          blobErr.blob = data
          data = blobErr
        }
      }
      if (error.response.status === 401) {
        const reqUrl = error?.config?.url || error?.response?.config?.url
        if (isPublicAuthRequest(reqUrl)) {
          if (!isSilent) {
            ElMessage.error({ message: data?.message || '认证失败，请检查账号或密码', grouping: true })
            return Promise.reject(markToastShown(data))
          }
          return Promise.reject(data)
        }
        const rawAuthHeader =
          error?.config?.headers?.Authorization ??
          error?.config?.headers?.authorization ??
          error?.response?.config?.headers?.Authorization ??
          error?.response?.config?.headers?.authorization
        const sentToken =
          typeof rawAuthHeader === 'string' && rawAuthHeader.startsWith('Bearer ')
            ? rawAuthHeader.slice(7).trim()
            : ''
        const currentToken = sessionStorage.getItem('medtrust_token') || ''
        if (sentToken && currentToken && sentToken !== currentToken) {
          return Promise.reject(data)
        }
        // 同步清空 Pinia 内存态与 sessionStorage，避免 router.beforeEach 读取残留 auth.token 陷入登录重定向死循环
        try {
          useAuthStore().clearAuth()
        } catch {
          sessionStorage.removeItem('medtrust_token')
          sessionStorage.removeItem('medtrust_user')
        }
        if (!isHandling401) {
          isHandling401 = true
          if (router.currentRoute.value.name !== 'login') {
            const currentFullPath = router.currentRoute.value.fullPath
            if (currentFullPath && currentFullPath !== '/' && !currentFullPath.startsWith('/login')) {
              router.replace({ path: '/login', query: { redirect: currentFullPath } })
            } else {
              router.replace('/login')
            }
          }
          if (reset401Timer) clearTimeout(reset401Timer)
          reset401Timer = setTimeout(() => {
            isHandling401 = false
            reset401Timer = null
          }, 1500)
        }
        if (!isSilent) {
          ElMessage.error({ message: data?.message || '登录已过期，请重新登录', grouping: true })
          return Promise.reject(markToastShown(data))
        }
        return Promise.reject(data)
      } else if (error.response.status === 403) {
        const isAccountDisabled =
          data?.data?.reason === 'ACCOUNT_DISABLED' ||
          (typeof data?.message === 'string' && data.message.includes('停用封禁'))
        if (isAccountDisabled) {
          const rawAuthHeader =
            error?.config?.headers?.Authorization ??
            error?.config?.headers?.authorization ??
            error?.response?.config?.headers?.Authorization ??
            error?.response?.config?.headers?.authorization
          const sentToken =
            typeof rawAuthHeader === 'string' && rawAuthHeader.startsWith('Bearer ')
              ? rawAuthHeader.slice(7).trim()
              : ''
          const currentToken = sessionStorage.getItem('medtrust_token') || ''
          if (sentToken && currentToken && sentToken !== currentToken) {
            return Promise.reject(data)
          }
          try {
            useAuthStore().clearAuth()
          } catch {
            sessionStorage.removeItem('medtrust_token')
            sessionStorage.removeItem('medtrust_user')
          }
          if (!isHandlingDisabled) {
            isHandlingDisabled = true
            if (router.currentRoute.value.name !== 'login') {
              router.replace('/login')
            }
            if (resetDisabledTimer) clearTimeout(resetDisabledTimer)
            resetDisabledTimer = setTimeout(() => {
              isHandlingDisabled = false
              resetDisabledTimer = null
            }, 1500)
          }
          if (!isSilent) {
            ElMessage.error({
              message: data?.message || '您的账号已被停用封禁，请重新联系管理员',
              grouping: true,
            })
            return Promise.reject(markToastShown(data))
          }
          return Promise.reject(data)
        }
        // 403 留给业务层做定制引导或权限提示
        return Promise.reject(data)
      } else {
        if (error.response.status === 409 && data?.data?.require_handover_confirm) {
          return Promise.reject(data)
        }
        if (!isSilent) {
          ElMessage.error({ message: data?.message || '请求服务失败，请稍后重试', grouping: true })
          return Promise.reject(markToastShown(data))
        }
        return Promise.reject(data)
      }
    }

    // 主动取消的请求不弹错误提示
    if (axios.isCancel(error) || error?.code === 'ERR_CANCELED') {
      return Promise.reject(error)
    }

    if (!isSilent) {
      const isTimeout = error?.code === 'ECONNABORTED' || String(error?.message || '').toLowerCase().includes('timeout')
      ElMessage.error({
        message: isTimeout ? '请求响应较慢，请稍后重试' : '网络连接异常，请检查网络后重试',
        grouping: true,
      })
      return Promise.reject(markToastShown(error))
    }
    return Promise.reject(error)
  }
)

export default api
