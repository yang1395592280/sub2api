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

export interface LoomexBriefingRSSFeed {
  name: string
  url: string
  profile: string
  enabled: boolean
}

export interface LoomexBriefingSourcesConfig {
  china_hot_enabled: boolean
  china_hot_sources: string[]
  hackernews_enabled: boolean
  hackernews_limit: number
  hackernews_min_score: number
  github_enabled: boolean
  github_repos: string[]
  rss_enabled: boolean
  rss_feeds: LoomexBriefingRSSFeed[]
  reddit_enabled: boolean
  reddit_subreddits: string[]
  telegram_enabled: boolean
  telegram_channels: string[]
}

export interface LoomexDailyBriefingConfigView {
  enabled: boolean
  schedule_time: string
  timezone: string
  api_base_url: string
  has_api_key: boolean
  api_key_masked: string
  filter_model: string
  enrich_model: string
  proxy_url: string
  max_items: number
  min_score: number
  retention_days: number
  lookback_hours: number
  custom_prompt: string
  sources: LoomexBriefingSourcesConfig
}

export interface LoomexDailyBriefingConfigUpdateReq {
  enabled: boolean
  schedule_time: string
  timezone: string
  api_base_url: string
  api_key?: string
  clear_api_key?: boolean
  filter_model: string
  enrich_model: string
  proxy_url: string
  max_items: number
  min_score: number
  retention_days: number
  lookback_hours: number
  custom_prompt: string
  sources: LoomexBriefingSourcesConfig
}

export interface LoomexBriefingItem {
  id: string
  title: string
  category: string
  score: number
  source_name: string
  source_url: string
  cover_url?: string
  media_type?: string
  video_duration?: string
  play_count?: string
  author_name?: string
  summary: string
  why_it_matters: string
  takeaway: string
  community_buzz?: string
  ai_comment?: string
  tags: string[]
}

export interface LoomexDailyBriefing {
  id: number
  briefing_date: string
  title: string
  overview: string
  content_markdown: string
  items: LoomexBriefingItem[]
  tags: string[]
  raw_count: number
  selected_count: number
  model_used: string
  prompt_tokens: number
  completion_tokens: number
  status: string
  published_at: string
  created_at: string
  updated_at: string
  read_at?: string | null
}

export interface LoomexDailyBriefingStatus {
  running: boolean
  stage: string
  last_run_at?: string
  last_success_at?: string
  last_briefing_date?: string
  last_error?: string
  last_warnings?: string[]
  last_raw_count: number
  last_selected_count: number
  last_prompt_tokens: number
  last_completion_tokens: number
}

export interface LoomexAgentOpsNotice {
  notice_enabled: boolean
  notice_id: string
  notice_level: 'info' | 'warning' | 'critical' | string
  notice_title: string
  notice_body: string
  notice_link_url: string
  notice_link_text: string
  min_recommend_version: string
  min_force_upgrade_version: string
  upgrade_message: string
  updated_at?: string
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
  client_type?: 'desktop' | 'mobile' | string
  app_version: string
  ip: string
  ws_connected?: boolean
  last_seen_at: string
}

export interface LoomexAgentOnlineStats {
  online_users: number
  online_devices: number
  desktop_online_users?: number
  desktop_online_devices?: number
  mobile_online_users?: number
  mobile_online_devices?: number
  platform_breakdown: Record<string, number>
  version_breakdown: Record<string, number>
  mobile_platform_breakdown?: Record<string, number>
  mobile_version_breakdown?: Record<string, number>
  devices: LoomexAgentOnlineDevice[]
  settings: LoomexAgentSettings
}

export interface LoomexAgentOnlineSnapshot {
  sampled_at: string
  online_users: number
  online_devices: number
  desktop_online_devices?: number
  mobile_online_devices?: number
  ws_pc_count: number
  ws_mobile_count: number
}

export interface LoomexAgentDeviceAssetSummary {
  total_devices: number
  total_users: number
  new_devices_today: number
  new_devices_7d: number
  active_devices_7d: number
  active_devices_30d: number
  dormant_devices_14d: number
  os_arch_breakdown: Record<string, number>
  version_all_7d: Record<string, number>
  mobile_total_devices?: number
  mobile_total_users?: number
  mobile_new_devices_today?: number
  mobile_new_devices_7d?: number
  mobile_active_devices_today?: number
  mobile_active_users_today?: number
  mobile_active_devices_7d?: number
  mobile_active_users_7d?: number
  mobile_active_devices_30d?: number
  mobile_active_users_30d?: number
  mobile_os_breakdown?: Record<string, number>
  mobile_version_all_7d?: Record<string, number>
}

export interface LoomexAgentVersionHealth {
  latest_version: string
  latest_coverage_pct: number
  latest_online_count: number
  below_min_discount_count: number
  below_min_discount_pct: number
  outdated_online_count: number
}

export interface LoomexAgentRealtimeOverview {
  online_stats: LoomexAgentOnlineStats
  assets: LoomexAgentDeviceAssetSummary
  version_health: LoomexAgentVersionHealth
  snapshots: LoomexAgentOnlineSnapshot[]
  peak_users_24h: number
  peak_devices_24h: number
  desktop_online_users?: number
  desktop_online_devices?: number
  mobile_online_users?: number
  mobile_online_devices?: number
  peak_mobile_devices_24h?: number
  peak_mobile_devices_all_time?: number
  peak_mobile_at?: string
  ws_pc_count: number
  ws_mobile_count: number
  ws_paired_users: number
  remote_sync_users: number
}

export interface LoomexAgentAdminDeviceItem {
  id: number
  user_id: number
  user_email: string
  username: string
  device_id: string
  device_name: string
  os: string
  arch: string
  app_version: string
  last_ip: string
  hardware_hash?: string
  online: boolean
  ws_connected: boolean
  last_seen_at: string
  created_at: string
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
  avg_ttft_ms?: number
  avg_duration_ms?: number
  cache_hit_pct?: number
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

export interface LoomexAgentWalletCostBreakdown {
  paid_cost: number
  welfare_cost: number
  subscription_cost: number
  legacy_balance_cost: number
  paid_share_pct: number
  welfare_share_pct: number
  subscription_share_pct: number
}

export interface LoomexAgentSubsidyROI {
  evaluated_users: number
  avg_daily_cost_before: number
  avg_daily_cost_after: number
  incremental_spend_7d: number
  discount_subsidy_7d: number
  roi_multiplier: number
  uplift_pct: number
  discounted_requests: number
  full_price_requests: number
  effective_discount_rate: number
}

export interface LoomexAgentEfficiencyMetrics {
  app_cache_hit_pct: number
  non_app_cache_hit_pct: number
  app_avg_ttft_ms: number
  non_app_avg_ttft_ms: number
  app_avg_duration_ms: number
  non_app_avg_duration_ms: number
  app_cache_read_tokens: number
  app_input_total_tokens: number
  app_avg_cost_per_request: number
}

export interface LoomexAgentDailyModelPoint {
  date: string
  models: Record<string, number>
}

export interface LoomexAgentUsageAnalytics {
  summary: LoomexAgentUsageSummary
  daily: LoomexAgentDailyTrendPoint[]
  top_models: LoomexAgentModelStat[]
  top_users: LoomexAgentTopUserStat[]
  wallet_breakdown?: LoomexAgentWalletCostBreakdown
  subsidy_roi?: LoomexAgentSubsidyROI
  efficiency?: LoomexAgentEfficiencyMetrics
  daily_models?: LoomexAgentDailyModelPoint[]
  daily_model_names?: string[]
}

export interface LoomexAgentFunnelStep {
  key: string
  label: string
  users: number
  rate_pct: number
  prev_pct: number
  sub_caption?: string
}

export interface LoomexAgentRetentionCohort {
  cohort_date: string
  new_users: number
  d1_pct: number
  d3_pct: number
  d7_pct: number
  d14_pct: number
  d30_pct: number
  d1_count: number
  d3_count: number
  d7_count: number
  d14_count: number
  d30_count: number
}

export interface LoomexAgentHeatmapCell {
  day_of_week: number
  hour: number
  requests: number
  users: number
}

export interface LoomexAgentChurnRiskUser {
  user_id: number
  email: string
  username: string
  prev_14d_cost: number
  prev_14d_requests: number
  recent_3d_app_cost: number
  recent_3d_other_cost: number
  last_app_seen_at: string
  inactive_days: number
  migrated_to_api: boolean
}

export interface LoomexAgentGrowthAnalytics {
  start_date: string
  end_date: string
  days: number
  dau: number
  wau: number
  mau: number
  stickiness_pct: number
  new_app_users: number
  funnel: LoomexAgentFunnelStep[]
  cohorts: LoomexAgentRetentionCohort[]
  heatmap: LoomexAgentHeatmapCell[]
  churn_risks: LoomexAgentChurnRiskUser[]
}

export interface LoomexAgentInviteRecord {
  id: number
  inviter_id: number
  inviter_email?: string
  invitee_id: number
  invitee_email: string
  play_date: string
  hardware_hash?: string
  device_id?: string
  inviter_ip?: string
  invitee_ip?: string
  os?: string
  arch?: string
  app_version?: string
  is_vm: boolean
  reward_type?: string
  reward_amount: number
  crit_card_count?: number
  makeup_card_count?: number
  status: 'granted' | 'blocked' | 'revoked' | string
  risk_reason?: string
  granted_at?: string | null
  revoked_at?: string | null
  created_at: string
}

export interface LoomexAgentInviteAnalytics {
  days: number
  start_date: string
  end_date: string
  total_bound_invitees: number
  installed_invitees: number
  granted_count: number
  blocked_count: number
  revoked_count: number
  paid_invitees: number
  total_reward_amount: number
  vm_blocked_count: number
  funnel: LoomexAgentFunnelStep[]
  daily: Array<{ date: string; granted: number; blocked: number; revoked: number }>
  block_reasons: Array<{ reason: string; count: number }>
  top_inviters: Array<{
    user_id: number
    email: string
    username: string
    granted_count: number
    blocked_count: number
    revoked_count: number
    total_reward_amount: number
    invitee_total_spend: number
  }>
}

export interface LoomexAgentRiskAnalytics {
  days: number
  start_date: string
  end_date: string
  total_security_hits: number
  external_client_hits: number
  signature_fail_hits: number
  shared_hardware_count: number
  multi_device_user_count: number
  daily: Array<{
    date: string
    total_blocked: number
    external_client: number
    signature_failed: number
    control_rejected: number
  }>
  top_reasons: Array<{ event_type: string; reason: string; count: number }>
  top_actors: Array<{
    user_id: number
    email: string
    ip: string
    hit_count: number
    top_reason: string
    last_hit_at: string
  }>
  shared_hardwares: Array<{
    hardware_hash: string
    account_count: number
    device_count: number
    user_emails: string[]
    last_seen_at: string
  }>
  multi_device_users: Array<{
    user_id: number
    email: string
    username: string
    total_devices: number
    active_devices_7d: number
    distinct_ips_7d: number
    online_now: number
    last_seen_at: string
  }>
}

export interface LoomexAgentEcosystemAnalytics {
  days: number
  start_date: string
  end_date: string
  ws_pc_count: number
  ws_mobile_count: number
  ws_paired_users: number
  remote_daily: Array<{
    date: string
    prompt_cmds: number
    approval_cmds: number
    task_cmds: number
    other_cmds: number
    signal_l1: number
    signal_l2: number
    signal_l3: number
    preview_uploads: number
  }>
  remote_totals: {
    prompt_cmds: number
    approval_cmds: number
    task_cmds: number
    other_cmds: number
    signal_l1: number
    signal_l2: number
    signal_l3: number
    preview_uploads: number
  }
  distribution_daily: Array<{
    date: string
    release_check: number
    ota_manifest: number
    ota_asset: number
  }>
  distribution_top: Array<{
    kind: string
    platform: string
    version: string
    runtime_version: string
    count: number
  }>
  feedback_quality: {
    total_count: number
    pending_count: number
    resolved_count: number
    resolution_rate_pct: number
    avg_response_hours: number
    category_counts: Record<string, number>
    top_bug_versions: Array<{ app_version: string; bug_count: number; total_count: number }>
  }
  plugin_ecosystem: {
    total_plugins: number
    published_count: number
    banned_count: number
    featured_count: number
    total_downloads: number
    open_reports_count: number
    tier_counts: Record<string, number>
    source_counts: Record<string, number>
    top_authors: Array<{ author_user_id: number; author_name: string; plugin_count: number; downloads: number }>
  }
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
  async getRealtimeOverview(hours = 24) {
    return (await apiClient.get<LoomexAgentRealtimeOverview>('/admin/agent/realtime-overview', { params: { hours } })).data
  },
  async listAllDevices(params: { keyword?: string; os?: string; version?: string; online_only?: boolean; page?: number; page_size?: number }) {
    return (
      await apiClient.get<{ items: LoomexAgentAdminDeviceItem[]; total: number; page: number; page_size: number }>(
        '/admin/agent/devices',
        { params: { ...params, online_only: params.online_only ? '1' : undefined } }
      )
    ).data
  },
  async kickDevice(userId: number, deviceId: string) {
    return (await apiClient.post<{ kicked: boolean; revoked_sessions: number }>('/admin/agent/devices/kick', { user_id: userId, device_id: deviceId })).data
  },
  async getGrowthAnalytics(params?: { days?: number; timezone?: string; refresh?: boolean }) {
    return (
      await apiClient.get<LoomexAgentGrowthAnalytics>('/admin/agent/growth-stats', {
        params: { ...params, refresh: params?.refresh ? '1' : undefined }
      })
    ).data
  },
  async getUsageAnalytics(params?: { days?: number; start_date?: string; end_date?: string; timezone?: string }) {
    return (await apiClient.get<LoomexAgentUsageAnalytics>('/admin/agent/usage-stats', { params })).data
  },
  async exportUsageAnalyticsCSV(params?: { days?: number; timezone?: string }) {
    const resp = await apiClient.get<Blob>('/admin/agent/usage-stats/export', {
      params,
      responseType: 'blob'
    })
    return resp.data
  },
  async getInviteAnalytics(params?: { days?: number; timezone?: string; refresh?: boolean }) {
    return (
      await apiClient.get<LoomexAgentInviteAnalytics>('/admin/agent/invite-stats', {
        params: { ...params, refresh: params?.refresh ? '1' : undefined }
      })
    ).data
  },
  async listInviteRewards(params: { status?: string; keyword?: string; page?: number; page_size?: number }) {
    return (
      await apiClient.get<{ items: LoomexAgentInviteRecord[]; total: number; page: number; page_size: number }>(
        '/admin/agent/invite-rewards',
        { params }
      )
    ).data
  },
  async revokeInviteReward(id: number, reason: string) {
    return (await apiClient.post<{ revoked: boolean }>(`/admin/agent/invite-rewards/${id}/revoke`, { reason })).data
  },
  async getRiskAnalytics(params?: { days?: number; timezone?: string; refresh?: boolean }) {
    return (
      await apiClient.get<LoomexAgentRiskAnalytics>('/admin/agent/risk-stats', {
        params: { ...params, refresh: params?.refresh ? '1' : undefined }
      })
    ).data
  },
  async getEcosystemAnalytics(params?: { days?: number; timezone?: string; refresh?: boolean }) {
    return (
      await apiClient.get<LoomexAgentEcosystemAnalytics>('/admin/agent/ecosystem-stats', {
        params: { ...params, refresh: params?.refresh ? '1' : undefined }
      })
    ).data
  },
  async getOpsNotice() {
    return (await apiClient.get<LoomexAgentOpsNotice>('/admin/agent/ops-notice')).data
  },
  async saveOpsNotice(payload: LoomexAgentOpsNotice) {
    return (await apiClient.put<LoomexAgentOpsNotice>('/admin/agent/ops-notice', payload)).data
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
  },
  async getDailyBriefingConfig() {
    return (await apiClient.get<LoomexDailyBriefingConfigView>('/admin/agent/briefings/config')).data
  },
  async saveDailyBriefingConfig(payload: LoomexDailyBriefingConfigUpdateReq) {
    return (await apiClient.put<LoomexDailyBriefingConfigView>('/admin/agent/briefings/config', payload)).data
  },
  async getDailyBriefingStatus() {
    return (await apiClient.get<LoomexDailyBriefingStatus>('/admin/agent/briefings/status')).data
  },
  async triggerDailyBriefingGenerate(date?: string) {
    return (await apiClient.post<LoomexDailyBriefingStatus>('/admin/agent/briefings/generate', date ? { date } : {})).data
  },
  async listDailyBriefings(limit = 30) {
    return (await apiClient.get<LoomexDailyBriefing[]>('/admin/agent/briefings', { params: { limit } })).data
  },
  async deleteDailyBriefing(id: number) {
    return (await apiClient.delete<{ message: string }>(`/admin/agent/briefings/${id}`)).data
  }
}
