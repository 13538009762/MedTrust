export interface ApiErrorShape {
  code?: number
  message?: string
  data?: unknown
  __toastShown?: boolean
  response?: {
    status?: number
    data?: {
      code?: number
      message?: string
      data?: unknown
    }
  }
}

export function asApiError(err: unknown): ApiErrorShape {
  if (err && typeof err === 'object') {
    return err as ApiErrorShape
  }
  if (typeof err === 'string') {
    return { message: err }
  }
  return {}
}

export function getApiErrorMessage(err: unknown, fallback = '操作失败'): string {
  const e = asApiError(err)
  return e.response?.data?.message || e.message || fallback
}

export function isToastAlreadyShown(err: unknown): boolean {
  return Boolean(asApiError(err).__toastShown)
}
