import client from './client'
import type { ApiEnvelope, NotificationItem } from '@/types'

export function listNotificationsApi(): Promise<ApiEnvelope<NotificationItem[]>> {
  return client.get('/notifications')
}
