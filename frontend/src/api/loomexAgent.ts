import { apiClient } from './client'

export interface LoomexAgentSettings {
  discount_enabled: boolean
  discount_multiplier: number
  max_devices_per_user: number
  online_ttl_seconds: number
  min_discount_version: string
}

export interface LoomexAgentInviteConfig {
  enabled: boolean
  reward_mode: 'crit_card' | 'welfare'
  reward_amount: number
  crit_card_count: number
  crit_card_ttl_days: number
  crit_card_prob_boost: number
  crit_card_multiplier: number
  makeup_card_count: number
  makeup_card_ttl_days: number
  daily_cap: number
  inviter_min_usage: number
  invitee_min_requests: number
}

export interface LoomexAgentReleaseAsset {
  name: string
  platform: string
  format: string
  size: number
  download_url: string
}

export interface LoomexAgentLatestRelease {
  repo: string
  tag_name: string
  version: string
  name: string
  body: string
  html_url: string
  published_at: string
  checksums_url?: string
  assets: LoomexAgentReleaseAsset[]
  mobile?: LoomexAgentLatestRelease | null
}

export interface LoomexAgentOnlineDevice {
  user_id: number
  user_email: string
  user_online_count?: number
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

export interface CommunityPluginItem {
  id: number
  slug: string
  author_user_id: number
  author_name: string
  author_email?: string
  name: string
  description: string
  category: string
  tier: 'L1' | 'L2' | 'L3' | string
  source_kind: 'archive' | 'git' | string
  git_url?: string
  git_ref?: string
  git_subpath?: string
  latest_version: string
  archive_format?: string
  archive_sha256?: string
  archive_size_bytes: number
  file_count: number
  permissions: string[]
  tags: string[]
  has_executable_code: boolean
  has_service: boolean
  has_panel: boolean
  status: 'published' | 'unlisted' | 'banned' | string
  ban_reason?: string
  downloads_count: number
  report_count: number
  featured: boolean
  created_at: string
  updated_at: string
}

export interface CommunityPluginReportItem {
  id: number
  plugin_id: number
  reporter_user_id: number
  reporter_email?: string
  reason: string
  status: string
  created_at: string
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
  async getInviteConfig() {
    return (await apiClient.get<LoomexAgentInviteConfig>('/admin/agent/invite-config')).data
  },
  async saveInviteConfig(config: LoomexAgentInviteConfig) {
    return (await apiClient.put<LoomexAgentInviteConfig>('/admin/agent/invite-config', config)).data
  },
  async listFeedbacks(params: { status?: string; category?: string; keyword?: string; page?: number; page_size?: number }) {
    return (await apiClient.get<{ items: UserFeedbackItem[]; total: number; page: number; page_size: number }>('/admin/feedbacks', { params })).data
  },
  async replyFeedback(id: number, payload: { status: string; admin_reply: string }) {
    return (await apiClient.patch<UserFeedbackItem>(`/admin/feedbacks/${id}`, payload)).data
  },
  async listCommunityPlugins(params: { status?: string; keyword?: string; sort?: string; page?: number; page_size?: number }) {
    return (await apiClient.get<{ items: CommunityPluginItem[]; total: number; page: number; page_size: number }>('/admin/agent/plugins', { params })).data
  },
  async updateCommunityPluginStatus(id: number, payload: { status?: string; ban_reason?: string; featured?: boolean }) {
    return (await apiClient.post<CommunityPluginItem>(`/admin/agent/plugins/${id}/status`, payload)).data
  },
  async listCommunityPluginReports(id: number) {
    return (await apiClient.get<{ items: CommunityPluginReportItem[] }>(`/admin/agent/plugins/${id}/reports`)).data
  },
  async getLatestRelease(forceRefresh = false) {
    return (
      await apiClient.get<LoomexAgentLatestRelease>('/agent/latest-release', {
        params: forceRefresh ? { refresh: '1' } : undefined
      })
    ).data
  }
}
