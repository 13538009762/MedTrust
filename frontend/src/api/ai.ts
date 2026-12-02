import client from './client'
import type { ApiEnvelope } from '@/types'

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
): Promise<ApiEnvelope<unknown>> {
  return client.post('/ai/diagnostic-assist', data, {
    timeout: 60000,
    signal: options?.signal,
  })
}

export function aiChatApi(
  message: string,
  options?: { signal?: AbortSignal }
): Promise<ApiEnvelope<AiChatResponse>> {
  const rawBase = (import.meta.env.VITE_AI_BASE_URL || '').trim().replace(/\/$/, '')
  const targetUrl =
    rawBase.startsWith('http://') || rawBase.startsWith('https://')
      ? `${rawBase}/chat`
      : '/ai/chat'
  return client.post(
    targetUrl,
    { message },
    {
      ...(targetUrl !== '/ai/chat' ? { baseURL: '' } : {}),
      timeout: 70000,
      signal: options?.signal,
      silent: true,
    }
  )
}

