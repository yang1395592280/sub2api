import { apiClient } from './client'

export interface LoomexAgentSettings {
  discount_enabled: boolean
  discount_multiplier: number
  max_devices_per_user: number
  online_ttl_seconds: number
  min_discount_version: string
}

export interface LoomexAgentOnlineDevice {
  user_id: number
  user_email: string
  device_id: string
  device_name: string
  os: string
  arch: string
  app_version: string
  ip: string
  last_seen_at: string
}

export interface LoomexAgentOnlineStats {
  online_users: number
  online_devices: number
  platform_breakdown: Record<string, number>
  version_breakdown: Record<string, number>
  devices: LoomexAgentOnlineDevice[]
  settings: LoomexAgentSettings
}

export interface LoomexAgentUsageSummary {
  days: number
  start_date: string
  end_date: string
  active_users: number
  registered_devices: number
  app_requests: number
  app_tokens: number
  app_actual_cost: number
  app_standard_cost: number
  app_discount_saved: number
  site_total_requests: number
  site_total_actual_cost: number
  app_cost_share_pct: number
  app_request_share_pct: number
}

export interface LoomexAgentDailyTrendPoint {
  date: string
  active_users: number
  app_requests: number
  app_tokens: number
  app_actual_cost: number
  discount_saved: number
  site_actual_cost: number
  site_requests: number
  app_cost_share_pct: number
}

export interface LoomexAgentModelStat {
  model: string
  requests: number
  users: number
  total_tokens: number
  actual_cost: number
}

export interface LoomexAgentTopUserStat {
  user_id: number
  email: string
  username: string
  requests: number
  total_tokens: number
  actual_cost: number
  discount_saved: number
}

export interface LoomexAgentUsageAnalytics {
  summary: LoomexAgentUsageSummary
  daily: LoomexAgentDailyTrendPoint[]
  top_models: LoomexAgentModelStat[]
  top_users: LoomexAgentTopUserStat[]
}

export interface UserFeedbackItem {
  id: number
  user_id: number
  user_email?: string
  username?: string
  source: string
  category: 'bug' | 'suggestion' | 'billing' | 'other' | string
  content: string
  images?: string[]
  app_version: string
  os_info: string
  status: 'pending' | 'reviewing' | 'resolved' | 'closed' | string
  admin_reply: string
  replied_by?: number | null
  replied_at?: string | null
  created_at: string
  updated_at: string
}

export const loomexAgentAPI = {
  async getOnlineStats() {
    return (await apiClient.get<LoomexAgentOnlineStats>('/admin/agent/online')).data
  },
  async getUsageAnalytics(params?: { days?: number; start_date?: string; end_date?: string; timezone?: string }) {
    return (await apiClient.get<LoomexAgentUsageAnalytics>('/admin/agent/usage-stats', { params })).data
  },
  async getSettings() {
    return (await apiClient.get<LoomexAgentSettings>('/admin/agent/settings')).data
  },
  async saveSettings(settings: LoomexAgentSettings) {
    return (await apiClient.put<LoomexAgentSettings>('/admin/agent/settings', settings)).data
  },
  async listFeedbacks(params: { status?: string; category?: string; keyword?: string; page?: number; page_size?: number }) {
    return (await apiClient.get<{ items: UserFeedbackItem[]; total: number; page: number; page_size: number }>('/admin/feedbacks', { params })).data
  },
  async replyFeedback(id: number, payload: { status: string; admin_reply: string }) {
    return (await apiClient.patch<UserFeedbackItem>(`/admin/feedbacks/${id}`, payload)).data
  }
}
