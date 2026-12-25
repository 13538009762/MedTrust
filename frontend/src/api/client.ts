import axios from 'axios'

declare module 'axios' {
  export interface AxiosRequestConfig {
    /** 静默模式：为 true 时不触发全局错误弹窗（如后台轮询或 SSE 重连） */
    silent?: boolean
  }
}

export type SessionInvalidReason = 'EXPIRED' | 'ACCOUNT_DISABLED'

export interface ApiClientHooks {
  getToken: () => string
  onSessionInvalidated: (
    reason: SessionInvalidReason,
    message: string,
    options: { silent: boolean; preserveRedirect: boolean }
  ) => void
  onErrorToast: (message: string) => void
  isAccountDisabledPayload?: (data: unknown) => boolean
  shouldSuppressErrorToast?: (status: number, data: unknown) => boolean
}

const defaultHooks: ApiClientHooks = {
  getToken: () => {
    try {
      return sessionStorage.getItem('medtrust_token') || ''
    } catch {
      return ''
    }
  },
  onSessionInvalidated: () => {
    try {
      sessionStorage.removeItem('medtrust_token')
      sessionStorage.removeItem('medtrust_user')
    } catch {
      // ignore storage errors in non-browser environments
    }
  },
  onErrorToast: () => {
    // No-op until bootstrap registers UI feedback hook
  },
  isAccountDisabledPayload: (data: unknown) => {
    const payload = data as { data?: { reason?: string } } | null | undefined
    return payload?.data?.reason === 'ACCOUNT_DISABLED'
  },
  shouldSuppressErrorToast: () => false,
}

let activeHooks: ApiClientHooks = { ...defaultHooks }

export function configureApiClient(hooks: Partial<ApiClientHooks>): void {
  activeHooks = {
    ...activeHooks,
    ...hooks,
  }
}

export function resetApiClientStateForTest(): void {
  activeHooks = { ...defaultHooks }
}

const api = axios.create({
  baseURL: import.meta.env.VITE_API_BASE_URL || '/api/v1',
  timeout: 15000,
})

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

function extractSentBearerToken(error: unknown): string {
  const err = error as {
    config?: { headers?: Record<string, unknown> }
    response?: { config?: { headers?: Record<string, unknown> } }
  }
  const rawAuthHeader =
    err?.config?.headers?.Authorization ??
    err?.config?.headers?.authorization ??
    err?.response?.config?.headers?.Authorization ??
    err?.response?.config?.headers?.authorization
  if (typeof rawAuthHeader === 'string' && rawAuthHeader.startsWith('Bearer ')) {
    return rawAuthHeader.slice(7).trim()
  }
  return ''
}

function handleSessionInvalidated(
  error: unknown,
  data: unknown,
  reason: SessionInvalidReason,
  defaultMessage: string,
  isSilent: boolean
): Promise<never> {
  const sentToken = extractSentBearerToken(error)
  const currentToken = activeHooks.getToken()
  if (sentToken && currentToken && sentToken !== currentToken) {
    return Promise.reject(data)
  }

  const msg = (data as { message?: string } | null | undefined)?.message || defaultMessage
  activeHooks.onSessionInvalidated(reason, msg, {
    silent: isSilent,
    preserveRedirect: reason === 'EXPIRED',
  })

  if (!isSilent) {
    return Promise.reject(markToastShown(data))
  }
  return Promise.reject(data)
}

api.interceptors.request.use((config) => {
  const token = activeHooks.getToken()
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

      const status = error.response.status
      if (status === 401) {
        const reqUrl = error?.config?.url || error?.response?.config?.url
        if (isPublicAuthRequest(reqUrl)) {
          if (!isSilent) {
            activeHooks.onErrorToast(data?.message || '认证失败，请检查账号或密码')
            return Promise.reject(markToastShown(data))
          }
          return Promise.reject(data)
        }
        return handleSessionInvalidated(error, data, 'EXPIRED', '登录已过期，请重新登录', isSilent)
      }

      if (status === 403) {
        const isAccountDisabled = Boolean(activeHooks.isAccountDisabledPayload?.(data))
        if (isAccountDisabled) {
          return handleSessionInvalidated(
            error,
            data,
            'ACCOUNT_DISABLED',
            '您的账号已被停用封禁，请重新联系管理员',
            isSilent
          )
        }
        // 403 留给业务层做定制引导或权限提示
        return Promise.reject(data)
      }

      if (activeHooks.shouldSuppressErrorToast?.(status, data)) {
        return Promise.reject(data)
      }
      if (!isSilent) {
        activeHooks.onErrorToast(data?.message || '请求服务失败，请稍后重试')
        return Promise.reject(markToastShown(data))
      }
      return Promise.reject(data)
    }

    // 主动取消的请求不弹错误提示
    if (axios.isCancel(error) || error?.code === 'ERR_CANCELED') {
      return Promise.reject(error)
    }

    if (!isSilent) {
      const isTimeout =
        error?.code === 'ECONNABORTED' || String(error?.message || '').toLowerCase().includes('timeout')
      activeHooks.onErrorToast(isTimeout ? '请求响应较慢，请稍后重试' : '网络连接异常，请检查网络后重试')
      return Promise.reject(markToastShown(error))
    }
    return Promise.reject(error)
  }
)

export default api
