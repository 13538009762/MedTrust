import axios from 'axios'
import client from './client'
import type { ApiEnvelope, DiagnosticAssistResult } from '@/types'

function generateAiRequestId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  return `ai-req-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`
}

export function resolveAiChatUrl(rawBase?: string, apiBase?: string): string {
  const cleaned = (rawBase || '').trim().replace(/\/+$/, '')
  if (cleaned.startsWith('http://') || cleaned.startsWith('https://')) {
    if (cleaned.endsWith('/api/v1/ai/chat')) {
      return cleaned
    }
    if (cleaned.endsWith('/api/v1/ai')) {
      return `${cleaned}/chat`
    }
    if (cleaned.endsWith('/api/v1')) {
      return `${cleaned}/ai/chat`
    }
    return `${cleaned}/api/v1/ai/chat`
  }
  const normalizedApiBase = (apiBase || '/api/v1').trim().replace(/\/+$/, '')
  return `${normalizedApiBase}/ai/chat`
}

// 独立 AI Axios 实例：严禁复用主站 client 的 401/403 全局登出拦截器，避免 AI 服务鉴权异常误踢主站会话
export const aiClient = axios.create({
  timeout: 70000,
})

aiClient.interceptors.request.use((config) => {
  const token = sessionStorage.getItem('medtrust_token')
  if (token) {
    config.headers.Authorization = `Bearer ${token}`
  }
  if (!config.headers['X-Request-ID']) {
    config.headers['X-Request-ID'] = generateAiRequestId()
  }
  return config
})

aiClient.interceptors.response.use((response) => response.data)

export interface AiChatResponse {
  reply?: string
  tool_called?: string
  tool_status?: string
  tool_trace?: Array<{
    tool: string
    endpoint: string
    status_code: number
    auth_check: string
    gate1_guard?: string
    gate2_semantic?: string
    gate3_post_check?: string
  }>
  request_id?: string
}

export function diagnosticAssistApi(
  data: Record<string, unknown>,
  options?: { signal?: AbortSignal }
): Promise<ApiEnvelope<DiagnosticAssistResult>> {
  return client.post('/ai/diagnostic-assist', data, {
    timeout: 60000,
    signal: options?.signal,
  })
}

export function aiChatApi(
  message: string,
  options?: { signal?: AbortSignal }
): Promise<ApiEnvelope<AiChatResponse>> {
  const targetUrl = resolveAiChatUrl(import.meta.env.VITE_AI_BASE_URL, import.meta.env.VITE_API_BASE_URL)
  return aiClient.post(
    targetUrl,
    { message },
    {
      timeout: 70000,
      signal: options?.signal,
    }
  )
}

