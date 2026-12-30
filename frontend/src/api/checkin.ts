import { apiClient } from './client'

export interface CheckinRevealedCard {
  slot: number
  outcome: 'win' | 'crit' | 'streak_double' | 'consolation'
  amount: number
  selected: boolean
}

export interface CheckinRecord {
  id?: number
  user_id?: number
  checkin_date: string
  reward_amount: number
  base_reward_amount: number
  bonus_status: 'none' | 'win' | 'lose'
  bonus_delta_amount: number
  game_mode?: string
  win_probability?: number
  tasks_completed?: number
  game_outcome?: 'win' | 'crit' | 'streak_double' | 'consolation' | 'makeup'
  selected_slot?: number
  crit_card_id?: number | null
  crit_multiplier?: number
  revealed_cards?: CheckinRevealedCard[]
  is_makeup?: boolean
  streak_days?: number
  streak_double_applied?: boolean
  makeup_card_granted?: boolean
  spin?: CheckinWheelSpin | null
  remaining_spins?: number
  remaining_invite_spins?: number
}

export interface CheckinWheelSlot {
  index: number
  label: string
  sub_label?: string
  prize_type: 'amount' | 'double_crit' | 'makeup_card'
  amount: number
  base_amount: number
  tier: 'normal' | 'gold' | 'jackpot' | 'crit' | 'makeup'
  upgraded: boolean
  upgrade_tier: number
  weight: number
}

export interface CheckinWheelSpin {
  id: number
  spin_index: number
  source: 'daily_base' | 'invite_bonus'
  slot_index: number
  slot_label: string
  prize_type: 'amount' | 'double_crit' | 'makeup_card'
  reward_amount: number
  multiplier: number
  upgrade_level: number
  crit_card_id?: number | null
  streak_double_applied: boolean
  makeup_card_granted: boolean
  created_at: string
}

export interface CheckinWheelState {
  enabled: boolean
  slots: CheckinWheelSlot[]
  upgrade_level: number
  upgraded_slot_count: number
  task1_done: boolean
  task2_done: boolean
  task2_threshold: number
  task2_progress: number
  base_spins_total: number
  base_spins_used: number
  invite_daily_limit: number
  today_invited_count: number
  invite_spins_earned: number
  invite_spins_used: number
  remaining_spins: number
  remaining_base_spins: number
  remaining_invite_spins: number
  today_total_reward: number
  today_spins: CheckinWheelSpin[]
  next_spin_is_double_day: boolean
  available_crit_cards: number
  next_crit_card?: CheckinCritCard | null
}

export interface CheckinGameTask {
  key: string
  title: string
  description: string
  boost_percent: number
  completed: boolean
  progress: number
  target: number
  unit: string
}

export interface CheckinCritCard {
  id: number
  user_id: number
  source: string
  prob_boost: number
  reward_multiplier: number
  status: string
  expires_at: string
  created_at: string
  used_at?: string | null
}

export interface CheckinGameState {
  enabled: boolean
  slot_count: number
  base_win_rate: number
  task_step: number
  consolation_reward: number
  tasks_completed: number
  tasks: CheckinGameTask[]
  current_win_rate: number
  available_crit_cards: number
  next_crit_card?: CheckinCritCard | null
  effective_win_rate_with_crit: number
}

export interface CheckinMakeupCard {
  id: number
  user_id: number
  source: string
  status: string
  used_checkin_date?: string
  expires_at: string
  created_at: string
  used_at?: string | null
}

export interface CheckinStreakState {
  current_streak: number
  longest_streak: number
  cycle_days: number
  cycle_day: number
  next_streak_day: number
  makeup_reward_day: number
  double_reward_day: number
  double_multiplier: number
  today_is_double_day: boolean
  today_grants_makeup_card: boolean
  available_makeup_cards: number
  next_makeup_card?: CheckinMakeupCard | null
  monthly_makeup_used?: number
  monthly_makeup_limit?: number
  can_makeup_this_month?: boolean
}

export interface CheckinRisk {
  id: number
  user_id: number
  status: 'observing' | 'cleared' | 'revoked' | 'restored'
  reason: string
  evidence: string
  observe_until: string
  cleared_amount: number
  created_at: string
  decided_at: string | null
}

export interface CheckinSettings {
  enabled: boolean
  min_reward: number
  max_reward: number
  bonus_enabled: boolean
  bonus_success_rate: number
  distribution: Array<{ start_percent: number; end_percent: number; weight: number }> | null
  game_enabled?: boolean
  base_win_rate?: number
  task_step?: number
  consolation_reward?: number
  task2_paid_threshold?: number
  task3_paid_threshold?: number
  streak_cycle_days?: number
  streak_makeup_reward_day?: number
  streak_double_reward_day?: number
  streak_double_multiplier?: number
  makeup_card_ttl_days?: number
  makeup_monthly_limit?: number
  wheel_invite_daily_limit?: number
  no_bonus_penalty_days?: number
  no_bonus_consolation_rate?: number
}

export interface WalletUsagePolicy { paid_units: number; welfare_units: number }

export interface CheckinStatus extends Omit<CheckinSettings, 'distribution'> {
  bonus_available: boolean
  no_bonus_streak_days?: number
  no_bonus_penalty_active?: boolean
  timezone: string
  today_record: CheckinRecord | null
  game?: CheckinGameState | null
  wheel?: CheckinWheelState | null
  streak?: CheckinStreakState | null
  risk?: { case_id: number; reason: string; cleared_amount: number; decided_at: string }
  stats: { total_reward: number; total_checkins: number; checked_in_today: boolean; records: CheckinRecord[] }
}

export interface CheckinProof {
  website?: string
  turnstile_token?: string
  tencent_ticket?: string
  tencent_randstr?: string
  selected_slot?: number
  use_crit_card?: boolean
}

export const checkinAPI = {
  async status(month?: string) {
    return (await apiClient.get<CheckinStatus>('/user/checkin', { params: { month } })).data
  },
  async play(bonus: boolean, proof: CheckinProof) {
    const { data: challenge } = await apiClient.get<{ token: string }>('/user/checkin/challenge')
    return (await apiClient.post<CheckinRecord>(bonus ? '/user/checkin/lucky-bonus' : '/user/checkin', {
      ...proof, page_token: challenge.token
    })).data
  },
  async makeup(date: string) {
    return (await apiClient.post<CheckinRecord>('/user/checkin/makeup', { date })).data
  },
  async settings() { return (await apiClient.get<CheckinSettings>('/admin/checkins/settings')).data },
  async walletPolicy() { return (await apiClient.get<WalletUsagePolicy>('/admin/checkins/wallet-policy')).data },
  async saveWalletPolicy(policy: WalletUsagePolicy) { return (await apiClient.put<WalletUsagePolicy>('/admin/checkins/wallet-policy', policy)).data },
  async saveSettings(settings: CheckinSettings) { return (await apiClient.put<CheckinSettings>('/admin/checkins/settings', settings)).data },
  async records(page = 1) {
    return (await apiClient.get<{ items: Array<CheckinRecord & { user_email: string; created_at: string }>; total: number }>('/admin/checkins', { params: { page, page_size: 20 } })).data
  },
  async risks(page = 1) {
    return (await apiClient.get<{ items: CheckinRisk[]; total: number }>('/admin/checkins/risks', { params: { page, page_size: 20 } })).data
  },
  async confirmRisk(userID: number, reason: string, evidence: string) {
    return (await apiClient.post<CheckinRisk>('/admin/checkins/risks', { user_id: userID, reason, evidence })).data
  },
  async resolveRisk(id: number, action: 'revoke' | 'restore') {
    await apiClient.post(`/admin/checkins/risks/${id}/resolve`, { action })
  }
}
