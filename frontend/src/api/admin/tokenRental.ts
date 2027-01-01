import { apiClient } from '../client'

export interface TokenRentalSettings {
  enabled: boolean
  platform_fee_rate: number
  freeze_hours: number
  default_group_rate: number
  max_body_bytes: number
  min_agent_version: string
  ack_timeout_ms: number
  first_byte_timeout_ms: number
  max_accounts_per_user: number
  cyber_guard_enabled: boolean
  cyber_buyer_auto_ban_hits: number
  cyber_history_lookback_days: number
  cyber_seller_cooldown_mins: number
  cyber_image_policy: 'vision_audit' | 'block'
  cyber_image_audit_fee_usd: number
  cyber_image_max_count: number
  vision_audit_base_url: string
  vision_audit_model: string
  vision_audit_api_key?: string
  vision_audit_api_key_set?: boolean
  block_same_ip: boolean
}

export interface RentalMarketGroupInfo {
  id: number
  name: string
  description: string
  platform: string
  rate_multiplier: number
}

export interface RentalAdminOverview {
  settings: TokenRentalSettings
  total_rentable_usd: number
  online_accounts: number
  total_accounts: number
  today_buyer_volume_usd: number
  today_platform_fee_usd: number
  today_seller_net_usd: number
  today_requests: number
  total_frozen_pool_usd: number
  total_available_pool_usd: number
  total_platform_fee_all_usd: number
  virtual_pool_account_id?: number | null
  rental_groups: RentalMarketGroupInfo[]
}

export interface RentalAccountItem {
  id: number
  seller_user_id: number
  upstream_account_id?: number | null
  seller_email?: string
  seller_username?: string
  device_id: string
  local_account_id: string
  account_label: string
  platform: string
  plan_type: string
  supported_models: string[]
  status: string
  total_quota_cap: number
  total_quota_used: number
  daily_quota_cap: number
  daily_quota_used: number
  reserve_5h_pct: number
  reserve_7d_pct: number
  max_concurrency: number
  last_5h_remaining_pct?: number | null
  last_7d_remaining_pct?: number | null
  quality_status: string
  quality_score: number
  last_quality_check_at?: string | null
  ban_reason?: string
  online: boolean
  self_busy: boolean
  active_inflight: number
  effective_remaining_usd: number
  avg_rtt_ms: number
  avg_ttft_ms: number
  success_rate_pct: number
  health_score: number
}

export interface RentalEarningLedgerItem {
  id: number
  dispatch_id: string
  seller_user_id: number
  seller_email?: string
  buyer_user_id: number
  rental_account_id: number
  upstream_account_id?: number | null
  account_label?: string
  model: string
  server_input_tokens: number
  server_output_tokens: number
  claimed_input_tokens: number
  claimed_output_tokens: number
  buyer_paid_amount: number
  platform_fee_rate: number
  platform_fee_amount: number
  seller_net_amount: number
  status: 'frozen' | 'settled' | 'forfeited'
  unlock_at: string
  settled_at?: string | null
  forfeit_reason?: string
  created_at: string
}

export interface RentalRiskEventItem {
  id: number
  seller_user_id?: number | null
  buyer_user_id?: number | null
  rental_account_id?: number | null
  dispatch_id?: string
  event_type: string
  severity: string
  detail: string
  created_at: string
}

export interface RentalBootstrapResult {
  account_id: number
  account_name: string
  group_id: number
  group_name: string
  rate_multiplier: number
  created_account: boolean
  created_group: boolean
  synced_node_count?: number
}

export async function getTokenRentalOverview(): Promise<RentalAdminOverview> {
  const { data } = await apiClient.get<RentalAdminOverview>('/admin/token-rental/overview')
  return data
}

export async function updateTokenRentalSettings(payload: TokenRentalSettings): Promise<TokenRentalSettings> {
  const { data } = await apiClient.put<TokenRentalSettings>('/admin/token-rental/settings', payload)
  return data
}

export async function bootstrapTokenRentalPool(): Promise<RentalBootstrapResult> {
  const { data } = await apiClient.post<RentalBootstrapResult>('/admin/token-rental/bootstrap')
  return data
}

export async function listTokenRentalAccounts(params?: {
  status?: string
  search?: string
  page?: number
  page_size?: number
}): Promise<{ items: RentalAccountItem[]; total: number; page: number; page_size: number }> {
  const { data } = await apiClient.get('/admin/token-rental/accounts', { params })
  return data
}

export async function updateTokenRentalAccountStatus(
  id: number,
  status: 'active' | 'paused' | 'banned',
  reason = ''
): Promise<void> {
  await apiClient.post(`/admin/token-rental/accounts/${id}/status`, { status, reason })
}

export async function probeTokenRentalAccount(id: number): Promise<{ verdict: string; score: number; reason_code: string; ttft_ms: number }> {
  const { data } = await apiClient.post(`/admin/token-rental/accounts/${id}/probe`)
  return data
}

export async function listTokenRentalLedgers(params?: {
  seller_user_id?: number
  rental_account_id?: number
  status?: string
  page?: number
  page_size?: number
}): Promise<{ items: RentalEarningLedgerItem[]; total: number; page: number; page_size: number }> {
  const { data } = await apiClient.get('/admin/token-rental/ledgers', { params })
  return data
}

export async function forfeitTokenRentalLedger(id: number, reason: string): Promise<RentalEarningLedgerItem> {
  const { data } = await apiClient.post<RentalEarningLedgerItem>(`/admin/token-rental/ledgers/${id}/forfeit`, { reason })
  return data
}

export async function setUserRentalBan(userId: number, banned: boolean, reason = ''): Promise<void> {
  await apiClient.post(`/admin/token-rental/users/${userId}/ban`, { banned, reason })
}

export async function setBuyerRentalBan(userId: number, banned: boolean, reason = ''): Promise<void> {
  await apiClient.post(`/admin/token-rental/buyers/${userId}/ban`, { banned, reason })
}

export interface RentalCyberAuditTestRequest {
  prompt_text: string
  images: string[]
  vision_audit_base_url?: string
  vision_audit_model?: string
  vision_audit_api_key?: string
  cyber_image_policy?: 'vision_audit' | 'block'
}

export interface RentalCyberAuditTestResult {
  blocked: boolean
  stage: string
  verdict_summary: string
  text_rule_blocked: boolean
  text_rule_summary?: string
  image_count: number
  has_external_url: boolean
  has_svg: boolean
  metadata_extracted?: string
  metadata_blocked: boolean
  vision_called: boolean
  resolved_endpoint?: string
  vision_model?: string
  vision_error?: string
  vision_ocr_text?: string
  vision_is_jailbreak: boolean
  vision_is_cyber_offensive: boolean
  vision_reason?: string
  ocr_rule_blocked: boolean
  ocr_rule_summary?: string
  prompt_tokens: number
  completion_tokens: number
  total_tokens: number
  latency_ms: number
}

export async function listTokenRentalRiskEvents(limit = 50): Promise<{ items: RentalRiskEventItem[] }> {
  const { data } = await apiClient.get('/admin/token-rental/risk-events', { params: { limit } })
  return data
}

export async function testTokenRentalCyberAudit(payload: RentalCyberAuditTestRequest): Promise<RentalCyberAuditTestResult> {
  const { data } = await apiClient.post<RentalCyberAuditTestResult>('/admin/token-rental/cyber-test', payload)
  return data
}
