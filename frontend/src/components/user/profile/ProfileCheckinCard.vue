<template>
  <div v-if="status?.enabled || status?.risk" id="profile-checkin" class="card checkin-card">
    <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <div class="flex flex-wrap items-center justify-between gap-4">
        <div>
          <div class="flex items-center gap-3">
            <div class="flex h-11 w-11 items-center justify-center rounded-2xl bg-emerald-100 text-emerald-600 dark:bg-emerald-900/20 dark:text-emerald-300">
              <Icon name="calendar" size="lg" />
            </div>
            <div>
              <h2 class="text-lg font-medium text-gray-900 dark:text-white">
                {{ t('wallet.checkinTitle') }}
              </h2>
              <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
                {{ `${t('wallet.checkinHint')} ${t('wallet.rewardRange')}: ${formatReward(status?.min_reward || 0)} – ${formatReward(status?.max_reward || 0)}` }}
              </p>
            </div>
          </div>
        </div>
        <div v-if="!status?.risk" class="flex shrink-0 flex-wrap items-center gap-2 sm:gap-2.5">
          <button
            v-if="!status?.wheel?.enabled"
            type="button"
            class="btn btn-primary"
            :disabled="submitting || loading || status?.stats.checked_in_today"
            @click="handleCheckinClick"
          >
            <Icon v-if="!submitting" name="gift" size="sm" class="mr-2" />
            <svg v-else class="mr-2 h-4 w-4 animate-spin" fill="none" viewBox="0 0 24 24">
              <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"></circle>
              <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"></path>
            </svg>
            {{
              status?.stats.checked_in_today
                ? t('wallet.checked')
                : submitting
                  ? t('wallet.checkinAction')
                  : t('wallet.checkinAction')
            }}
          </button>
          <button
            v-if="status?.bonus_enabled"
            data-testid="checkin-bonus-button"
            type="button"
            class="lucky-bonus-btn whitespace-nowrap"
            :disabled="bonusButtonDisabled"
            @click="handleLuckyBonus"
          >
            <span class="lucky-bonus-btn__shine"></span>
            <span class="relative z-10 flex items-center">
              <svg v-if="bonusSubmitting" class="mr-2 h-4 w-4 animate-spin" fill="none" viewBox="0 0 24 24">
                <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"></circle>
                <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"></path>
              </svg>
              <Icon v-else name="gift" size="sm" class="mr-2" />
              {{ bonusSubmitting ? t('wallet.bonusPending') : t('wallet.bonus') }}
            </span>
          </button>
        </div>
      </div>
    </div>

    <div class="px-6 py-6 space-y-6">
      <div v-if="status?.risk" class="space-y-2 rounded-2xl bg-red-50 px-4 py-4 text-sm text-red-700 dark:bg-red-950 dark:text-red-300">
        <p class="font-semibold">{{ t('wallet.suspended') }}</p>
        <p>{{ status.risk.reason }}</p>
        <p>{{ t('wallet.clearedAmount') }}: {{ formatReward(status.risk.cleared_amount) }} · {{ t('wallet.caseID') }}: {{ status.risk.case_id }}</p>
        <p>{{ t('wallet.reviewHint') }}</p>
      </div>
      <div class="grid grid-cols-3 gap-2 sm:gap-4">
        <div class="rounded-2xl bg-gray-50 px-2 py-3 sm:px-4 sm:py-4 dark:bg-dark-700/60">
          <div class="text-xs uppercase tracking-[0.18em] text-gray-400">{{ t('wallet.totalCheckins') }}</div>
          <div class="mt-2 text-2xl font-semibold text-gray-900 dark:text-white">{{ status?.stats.total_checkins || 0 }}</div>
        </div>
        <div class="rounded-2xl bg-gray-50 px-2 py-3 sm:px-4 sm:py-4 dark:bg-dark-700/60">
          <div class="text-xs uppercase tracking-[0.18em] text-gray-400">{{ t('wallet.monthReward') }}</div>
          <div class="mt-2 text-2xl font-semibold text-emerald-600 dark:text-emerald-300">
            {{ formatReward(monthlyReward) }}
          </div>
        </div>
        <div class="rounded-2xl bg-gray-50 px-2 py-3 sm:px-4 sm:py-4 dark:bg-dark-700/60">
          <div class="text-xs uppercase tracking-[0.18em] text-gray-400">{{ t('wallet.totalReward') }}</div>
          <div class="mt-2 text-2xl font-semibold text-gray-900 dark:text-white">
            {{ formatReward(status?.stats.total_reward || 0) }}
          </div>
        </div>
      </div>

      <div v-if="status?.streak && !status?.risk" data-testid="checkin-streak-panel" class="space-y-3 rounded-2xl border border-blue-200/80 bg-gradient-to-r from-blue-50/70 via-white to-amber-50/50 p-4 dark:border-blue-800/40 dark:from-blue-950/25 dark:via-dark-800 dark:to-amber-950/20">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-2">
            <span class="text-sm font-semibold text-gray-900 dark:text-white">
              {{ t('wallet.streakTitle', { cycle: status.streak.cycle_days }) }}
            </span>
            <span class="inline-flex items-center rounded-full bg-blue-600 px-2.5 py-0.5 text-xs font-bold text-white">
              {{ t('wallet.streakCurrent', { days: status.streak.current_streak }) }}
            </span>
            <span class="inline-flex items-center rounded-full border border-blue-200 bg-blue-50 px-2.5 py-0.5 text-xs font-semibold text-blue-700 dark:border-blue-700/50 dark:bg-blue-900/30 dark:text-blue-300">
              {{ t('wallet.makeupCardCount', { count: status.streak.available_makeup_cards }) }}
            </span>
            <span
              v-if="(status.streak.monthly_makeup_limit || 0) > 0"
              class="inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-semibold"
              :class="(status.streak.monthly_makeup_used || 0) >= (status.streak.monthly_makeup_limit || 0)
                ? 'border-gray-200 bg-gray-100 text-gray-500 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-400'
                : 'border-blue-200/80 bg-white/80 text-blue-700 dark:border-blue-800/40 dark:bg-dark-800 dark:text-blue-300'"
            >
              {{ t('wallet.makeupMonthlyQuota', { used: status.streak.monthly_makeup_used || 0, limit: status.streak.monthly_makeup_limit || 0 }) }}
            </span>
          </div>
          <div class="flex flex-wrap items-center gap-2 text-[11px] text-gray-500 dark:text-gray-400">
            <span v-if="status.streak.makeup_reward_day > 0">{{ t('wallet.streakMakeupRule', { day: status.streak.makeup_reward_day }) }}</span>
            <span v-if="status.streak.makeup_reward_day > 0 && status.streak.double_reward_day > 0">·</span>
            <span v-if="status.streak.double_reward_day > 0">{{ t('wallet.streakDoubleRule', { day: status.streak.double_reward_day, mult: status.streak.double_multiplier }) }}</span>
          </div>
        </div>
        <div class="grid gap-1.5" :style="{ gridTemplateColumns: `repeat(${Math.min(status.streak.cycle_days, 7)}, minmax(0, 1fr))` }">
          <div
            v-for="step in Math.min(status.streak.cycle_days, 7)"
            :key="step"
            class="flex flex-col items-center justify-center rounded-xl border px-1.5 py-2 text-center text-[11px]"
            :class="streakStepClass(step)"
          >
            <span class="font-mono font-bold">D{{ step }}</span>
            <span v-if="step === status.streak.double_reward_day" class="mt-0.5 text-[10px] font-bold text-amber-600 dark:text-amber-300">
              100% {{ status.streak.double_multiplier }}×
            </span>
            <span v-else-if="step === status.streak.makeup_reward_day" class="mt-0.5 text-[10px] font-semibold text-blue-600 dark:text-blue-300">
              +补签卡
            </span>
            <span v-else class="mt-0.5 text-[10px] opacity-70">
              {{ isStreakStepReached(step) ? '✓' : '·' }}
            </span>
          </div>
        </div>
      </div>

      <LuckyWheelStage
        v-if="status?.wheel?.enabled && !status?.risk"
        ref="wheelStage"
        :wheel="status.wheel"
        :streak="status.streak"
        :busy="submitting || loading"
        :use-crit-card="useCritCard"
        :bonus-enabled="Boolean(status.bonus_enabled)"
        :bonus-available="Boolean(status.bonus_available)"
        :bonus-success-rate="status.bonus_success_rate"
        :bonus-submitting="bonusSubmitting"
        :no-bonus-streak-days="status.no_bonus_streak_days ?? 0"
        :no-bonus-penalty-days="status.no_bonus_penalty_days ?? 3"
        :no-bonus-consolation-rate="status.no_bonus_consolation_rate ?? 85"
        :no-bonus-penalty-active="Boolean(status.no_bonus_penalty_active)"
        @update:use-crit-card="useCritCard = $event"
        @request-spin="handleCheckinClick"
        @request-bonus="handleLuckyBonus"
        @go-invite="handleGoInvite"
      />

      <div v-else-if="status?.game?.enabled && !status?.risk" data-testid="checkin-game-panel" class="space-y-4 rounded-2xl border border-emerald-200/80 bg-gradient-to-br from-emerald-50/70 via-white to-amber-50/50 p-4 sm:p-5 dark:border-emerald-800/40 dark:from-emerald-950/25 dark:via-dark-800 dark:to-amber-950/20">
        <div v-if="status.no_bonus_penalty_active" class="rounded-xl border border-rose-400/50 bg-rose-50/90 px-3.5 py-2.5 text-xs text-rose-800 dark:border-rose-500/45 dark:bg-rose-950/35 dark:text-rose-200">
          ⚠️ <strong>连续未翻倍降权提醒：</strong>你已连续 <strong>{{ status.no_bonus_streak_days ?? 3 }}</strong> 天签到未参与翻倍，本轮有 <strong>{{ status.no_bonus_consolation_rate ?? 85 }}%</strong> 概率仅获保底安慰奖；参与 1 次翻倍即可恢复正常。
        </div>
        <div v-if="!status.stats.checked_in_today && status.streak?.today_is_double_day" class="rounded-xl border border-amber-300 bg-amber-50/90 px-3.5 py-2.5 text-xs font-semibold text-amber-900 dark:border-amber-600/50 dark:bg-amber-950/40 dark:text-amber-200">
          🎉 {{ t('wallet.gameDoubleDayBanner', { day: status.streak.double_reward_day, mult: status.streak.double_multiplier }) }}
        </div>
        <div v-else-if="!status.stats.checked_in_today && status.streak?.today_grants_makeup_card" class="rounded-xl border border-blue-200 bg-blue-50/80 px-3.5 py-2 text-xs font-medium text-blue-800 dark:border-blue-700/40 dark:bg-blue-950/30 dark:text-blue-200">
          🎁 {{ t('wallet.gameMakeupGrantHint', { day: status.streak.makeup_reward_day }) }}
        </div>
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div>
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-base font-semibold text-gray-900 dark:text-white">{{ t('wallet.gameTitle') }}</span>
              <span class="inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-bold" :class="status.streak?.today_is_double_day || (useCritCard && (status.game.available_crit_cards || 0) > 0) ? 'bg-amber-500 text-white' : 'bg-emerald-600 text-white'">
                {{ t('wallet.gameWinRate') }} {{ effectiveGameWinRate }}%
              </span>
            </div>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{
                t('wallet.gameSubtitle', {
                  base: status.game.base_win_rate,
                  step: status.game.task_step,
                  consolation: formatReward(status.game.consolation_reward)
                })
              }}
            </p>
          </div>
          <div class="flex items-center gap-2 rounded-xl border border-amber-200/90 bg-amber-50/80 px-3 py-2 text-xs dark:border-amber-700/40 dark:bg-amber-950/30">
            <label v-if="status.game.available_crit_cards > 0" class="flex cursor-pointer items-center gap-2 font-medium text-amber-900 dark:text-amber-200">
              <input
                v-model="useCritCard"
                type="checkbox"
                class="h-4 w-4 rounded border-amber-400 text-amber-600 focus:ring-amber-500"
                :disabled="submitting || loading || status.stats.checked_in_today || !!status.streak?.today_is_double_day"
              />
              <span>
                {{
                  t('wallet.gameCritCardHint', {
                    count: status.game.available_crit_cards,
                    boost: status.game.next_crit_card?.prob_boost ?? 25,
                    mult: status.game.next_crit_card?.reward_multiplier ?? 1.5
                  })
                }}
              </span>
            </label>
            <span v-else class="text-amber-800/80 dark:text-amber-300/80">
              {{ t('wallet.gameCritCardEmpty') }}
            </span>
          </div>
        </div>

        <div class="grid grid-cols-2 gap-3 sm:grid-cols-4 sm:gap-3.5">
          <button
            v-for="slot in 4"
            :key="slot - 1"
            type="button"
            class="group relative flex flex-col items-center justify-center rounded-2xl border p-3.5 text-center transition-all"
            :class="[status.stats.checked_in_today ? 'min-h-[136px]' : 'min-h-[112px]', gameCardClass(slot - 1)]"
            :disabled="submitting || loading || status.stats.checked_in_today"
            @click="handleGameCardPick(slot - 1)"
          >
            <template v-if="revealedCardForSlot(slot - 1)">
              <span
                class="rounded-full px-2.5 py-0.5 text-[11px] font-bold"
                :class="revealedCardBadgeClass(revealedCardForSlot(slot - 1)!)"
              >
                {{ revealedCardOutcomeLabel(revealedCardForSlot(slot - 1)!) }}
              </span>
              <span
                class="mt-2.5 font-mono font-bold tracking-tight"
                :class="revealedCardForSlot(slot - 1)!.selected ? 'text-2xl text-gray-900 dark:text-white' : 'text-lg text-gray-600 dark:text-gray-300'"
              >
                +{{ formatReward(revealedCardForSlot(slot - 1)!.amount) }}
              </span>
              <span
                class="mt-2 rounded-md px-2 py-0.5 text-[11px] font-semibold"
                :class="revealedCardForSlot(slot - 1)!.selected
                  ? 'bg-emerald-600/15 text-emerald-700 dark:text-emerald-300'
                  : 'bg-gray-100 text-gray-400 dark:bg-dark-700 dark:text-gray-400'"
              >
                {{ revealedCardForSlot(slot - 1)!.selected ? t('wallet.gameCardPicked') : t('wallet.gameCardMissed') }}
              </span>
            </template>
            <template v-else-if="status.stats.checked_in_today && status.today_record && (status.today_record.selected_slot ?? 0) === slot - 1">
              <span
                class="rounded-full px-2.5 py-0.5 text-[11px] font-bold"
                :class="status.today_record.game_outcome === 'crit' || status.today_record.game_outcome === 'streak_double'
                  ? 'bg-amber-500 text-white'
                  : status.today_record.game_outcome === 'consolation'
                    ? 'bg-gray-200 text-gray-700 dark:bg-dark-600 dark:text-gray-200'
                    : 'bg-emerald-600 text-white'"
              >
                {{
                  status.today_record.game_outcome === 'streak_double'
                    ? t('wallet.gameOutcomeStreakDouble', { mult: status.today_record.crit_multiplier || 2 })
                    : status.today_record.game_outcome === 'crit'
                      ? t('wallet.gameOutcomeCrit', { mult: status.today_record.crit_multiplier || 1.5 })
                      : status.today_record.game_outcome === 'consolation'
                        ? t('wallet.gameOutcomeConsolation')
                        : t('wallet.gameOutcomeWin')
                }}
              </span>
              <span class="mt-2.5 font-mono text-2xl font-bold text-gray-900 dark:text-white">
                +{{ formatReward(status.today_record.base_reward_amount || status.today_record.reward_amount) }}
              </span>
              <span class="mt-2 rounded-md bg-emerald-600/15 px-2 py-0.5 text-[11px] font-semibold text-emerald-700 dark:text-emerald-300">
                {{ t('wallet.gameCardPicked') }}
              </span>
            </template>
            <template v-else>
              <span class="text-2xl">{{ status.stats.checked_in_today ? '🎴' : slot <= litPrizeCardsCount ? (status.streak?.today_is_double_day || (useCritCard && status.game.available_crit_cards > 0) ? '⚡' : '🎁') : '🎴' }}</span>
              <span class="mt-1.5 text-xs font-semibold text-gray-800 dark:text-gray-100">
                {{ t('wallet.gameCardLabel', { index: slot }) }}
              </span>
              <span class="mt-0.5 text-[11px] text-gray-400">
                {{ status.stats.checked_in_today ? t('wallet.gameCardMissed') : t('wallet.gamePickCardHint') }}
              </span>
            </template>
          </button>
        </div>

        <div class="space-y-2">
          <div class="text-xs font-semibold text-gray-600 dark:text-gray-300">
            {{ t('wallet.gameTasksTitle', { step: status.game.task_step }) }}
          </div>
          <div class="grid gap-2 sm:grid-cols-3">
            <div
              v-for="task in status.game.tasks"
              :key="task.key"
              class="flex items-start justify-between gap-2 rounded-xl border px-3 py-2.5 text-xs"
              :class="task.completed
                ? 'border-emerald-300 bg-emerald-50/70 dark:border-emerald-700/50 dark:bg-emerald-950/30'
                : 'border-gray-200 bg-white/80 dark:border-dark-600 dark:bg-dark-800/70'"
            >
              <div class="min-w-0">
                <div class="font-semibold text-gray-900 dark:text-white">{{ task.title }}</div>
                <div class="mt-0.5 text-[11px] text-gray-500 dark:text-gray-400">{{ task.description }}</div>
              </div>
              <span
                class="shrink-0 rounded-full px-2 py-0.5 text-[10px] font-bold"
                :class="task.completed
                  ? 'bg-emerald-600 text-white'
                  : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'"
              >
                {{ task.completed ? `${t('wallet.gameTaskDone')} +${task.boost_percent}%` : `+${task.boost_percent}%` }}
              </span>
            </div>
          </div>
        </div>
      </div>

      <div
        v-if="status?.bonus_enabled && !status?.risk"
        data-testid="lucky-bonus-panel"
        class="lucky-bonus-panel"
        :class="{
          'lucky-bonus-panel-win': bonusResultRecord?.bonus_status === 'win',
          'lucky-bonus-panel-lose': bonusResultRecord?.bonus_status === 'lose',
          'lucky-bonus-panel-idle': !bonusResultRecord,
          'lucky-bonus-panel-drawing': bonusSubmitting
        }"
      >
        <div class="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
          <div class="flex items-center gap-3">
            <div class="bonus-flip-card" :class="{ 'bonus-flip-card-active': bonusSubmitting, 'bonus-flip-card-win': bonusResultRecord?.bonus_status === 'win', 'bonus-flip-card-lose': bonusResultRecord?.bonus_status === 'lose' }" aria-hidden="true">
              <Icon
                :name="bonusSubmitting || !bonusResultRecord ? 'sparkles' : bonusResultRecord.bonus_status === 'win' ? 'trophy' : 'xCircle'"
                size="sm"
              />
              <span v-if="bonusResultRecord && !bonusSubmitting" class="text-sm font-extrabold leading-none">
                {{ bonusResultRecord.bonus_status === 'win' ? '×2' : '−0.5×' }}
              </span>
            </div>
            <div>
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-xs uppercase tracking-[0.2em] text-gray-500 dark:text-gray-400">
                  {{ t('wallet.bonusResultTitle') }}
                </span>
                <span
                  v-if="bonusResultRecord"
                  data-testid="lucky-bonus-panel-badge"
                  class="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-bold"
                  :class="bonusResultRecord.bonus_status === 'win'
                    ? 'bg-emerald-600 text-white dark:bg-emerald-500'
                    : 'bg-rose-600 text-white dark:bg-rose-500'"
                >
                  <Icon :name="bonusResultRecord.bonus_status === 'win' ? 'checkCircle' : 'xCircle'" size="xs" />
                  {{ bonusResultRecord.bonus_status === 'win' ? t('wallet.win') : t('wallet.lose') }}
                </span>
              </div>
              <div class="mt-2 text-lg font-semibold text-gray-900 dark:text-white">
                {{
                  bonusSubmitting
                    ? t('wallet.bonusPending')
                    : bonusResultRecord
                      ? bonusResultRecord.bonus_status === 'win'
                        ? t('wallet.bonusWin')
                        : t('wallet.bonusLose')
                      : status?.bonus_available
                        ? t('wallet.bonus')
                        : status?.stats.checked_in_today
                          ? (status?.today_record?.base_reward_amount || 0) <= 0
                            ? t('wallet.bonusNoCashReward')
                            : t('wallet.bonusAlreadyPlayed')
                          : t('wallet.bonusCheckinFirst')
                }}
              </div>
              <div class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                <template v-if="status?.bonus_available && (status?.today_record?.base_reward_amount || 0) > 0">
                  胜率 {{ status.bonus_success_rate }}% · 赢了最终净赚
                  <strong class="font-mono text-emerald-600 dark:text-emerald-400">+{{ formatReward((status.today_record?.base_reward_amount || 0) * 2) }}</strong>
                  · 输了最终净亏
                  <strong class="font-mono text-rose-600 dark:text-rose-400">-{{ formatReward((status.today_record?.base_reward_amount || 0) * 0.5) }}</strong>
                </template>
                <template v-else>
                  {{ t('wallet.bonusRule') }}
                </template>
              </div>
            </div>
          </div>
          <div class="flex flex-wrap items-center gap-3">
            <div class="grid min-w-[200px] flex-1 grid-cols-2 gap-3 text-sm">
              <div class="rounded-2xl bg-white/80 px-3 py-3 dark:bg-dark-900/40">
                <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('wallet.baseReward') }}</div>
                <div class="mt-1 font-semibold text-gray-900 dark:text-white">
                  {{ formatReward(status?.today_record?.base_reward_amount || 0) }}
                </div>
              </div>
              <div class="rounded-2xl bg-white/80 px-3 py-3 dark:bg-dark-900/40">
                <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('wallet.reward') }}</div>
                <div
                  class="mt-1 font-semibold"
                  :class="bonusSubmitting
                    ? 'text-gray-400 dark:text-gray-500'
                    : (status?.today_record?.reward_amount || 0) < 0
                      ? 'text-rose-600 dark:text-rose-300'
                      : (status?.today_record?.reward_amount || 0) > 0
                        ? 'text-emerald-600 dark:text-emerald-300'
                        : 'text-gray-900 dark:text-white'"
                >
                  {{ bonusSubmitting ? '…' : formatSignedReward(status?.today_record?.reward_amount || 0) }}
                </div>
              </div>
            </div>
            <button
              v-if="status?.bonus_available"
              type="button"
              class="lucky-bonus-btn shrink-0 whitespace-nowrap"
              :disabled="bonusButtonDisabled"
              @click="handleLuckyBonus"
            >
              <span class="lucky-bonus-btn__shine"></span>
              <span class="relative z-10 flex items-center gap-1.5">
                <Icon name="sparkles" size="sm" />
                <span>{{ bonusSubmitting ? t('wallet.bonusPending') : '立即挑战 2× 翻倍' }}</span>
              </span>
            </button>
          </div>
        </div>
      </div>

      <div v-if="!status?.risk && settings && (captchaProps.turnstileEnabled || captchaProps.tencentEnabled || captchaProps.aliyunEnabled)" class="rounded-2xl border border-primary-200 bg-primary-50 px-4 py-3 dark:border-primary-800/40 dark:bg-primary-900/10">
        <CaptchaChallenge
          ref="captcha"
          v-bind="captchaProps"
          @verify="onVerify"
          @expire="handleCaptchaExpire"
          @error="handleCaptchaExpire"
        />
      </div>

      <div class="rounded-3xl border border-gray-100 p-4 dark:border-dark-700">
        <div class="mb-4 flex items-center justify-between">
          <button type="button" class="calendar-nav-btn" @click="shiftMonth(-1)">
            <Icon name="chevronLeft" size="sm" />
          </button>
          <div class="text-sm font-medium text-gray-700 dark:text-gray-300">
            {{ monthLabel }}
          </div>
          <button type="button" class="calendar-nav-btn" @click="shiftMonth(1)">
            <Icon name="chevronRight" size="sm" />
          </button>
        </div>

        <div class="grid grid-cols-7 gap-2 text-center text-xs font-medium uppercase tracking-[0.12em] text-gray-400">
          <div v-for="weekday in weekdays" :key="weekday">
            {{ weekday }}
          </div>
        </div>

        <div v-if="loading" class="py-12 text-center text-sm text-gray-500 dark:text-gray-400">
          {{ t('common.loading') }}
        </div>

        <div v-else class="mt-3 grid grid-cols-7 gap-2">
          <div
            v-for="day in calendarDays"
            :key="day.key"
            class="calendar-cell"
            :class="{
              'calendar-cell-empty': !day.inCurrentMonth,
              'calendar-cell-checked': !!day.record,
              'calendar-cell-negative': day.record && day.record.reward_amount < 0,
              'calendar-cell-today': day.isToday
            }"
          >
            <div class="text-xs font-medium">{{ day.date.getDate() }}</div>
            <div
              v-if="day.record"
              class="mt-1 flex flex-col items-center justify-center gap-0.5 text-[10px] font-medium"
              :class="day.record.is_makeup ? 'text-blue-600 dark:text-blue-300' : day.record.reward_amount < 0 ? 'text-rose-600 dark:text-rose-300' : 'text-emerald-600 dark:text-emerald-300'"
            >
              <div v-if="day.record.is_makeup" class="inline-flex items-center gap-1 font-semibold">
                <span class="h-1.5 w-1.5 rounded-full bg-blue-500" />
                <span>{{ t('wallet.makeupTag') }}</span>
              </div>
              <div v-else class="inline-flex items-center gap-0.5">
                <Icon name="checkCircle" size="xs" />
                <span>{{ formatRewardCompact(day.record.reward_amount) }}</span>
              </div>
            </div>
            <button
              v-else-if="day.canMakeup && canMakeupThisMonth && !status?.risk"
              type="button"
              class="mt-1 inline-flex items-center gap-0.5 rounded-full bg-blue-600/15 px-1.5 py-0.5 text-[10px] font-semibold text-blue-700 hover:bg-blue-600/25 disabled:opacity-50 dark:text-blue-300"
              :disabled="makeupBusy"
              @click="handleMakeup(day.dateStr)"
            >
              <span class="h-1.5 w-1.5 rounded-full bg-blue-500" />
              <span>{{ t('wallet.makeupAction') }}</span>
            </button>
          </div>
        </div>
      </div>

      <div class="rounded-2xl bg-gray-50 px-4 py-4 text-sm text-gray-600 dark:bg-dark-700/60 dark:text-gray-300">
        <ul class="space-y-2">
          <li>{{ t('wallet.checkinHint') }}</li>
          <li>{{ t('wallet.bonusRule') }}</li>
          <li>{{ t('wallet.activityRule') }}</li>
          <li>{{ t('wallet.debt') }}</li>
        </ul>
      </div>
    </div>
    <CheckinBonusReveal :phase="bonusPhase" :record="revealedRecord" @close="bonusPhase = null" />
  </div>
  <div v-else class="py-12 text-center text-sm text-gray-500" role="status">
    {{ loading ? t('common.loading') : t(status ? 'wallet.checkinDisabled' : 'wallet.checkinLoadFailed') }}
    <button v-if="!loading && !status" type="button" class="btn btn-secondary ml-3" @click="fetchStatus()">{{ t('common.retry') }}</button>
  </div>
</template>

<script setup lang="ts">
import { formatWalletAmount } from '@/utils/walletDisplay'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import CaptchaChallenge from '@/components/CaptchaChallenge.vue'
import Icon from '@/components/icons/Icon.vue'
import CheckinBonusReveal from './CheckinBonusReveal.vue'
import LuckyWheelStage from './LuckyWheelStage.vue'
import { getPublicSettings } from '@/api/auth'
import { checkinAPI, type CheckinProof, type CheckinRecord, type CheckinRevealedCard, type CheckinStatus } from '@/api/checkin'
import type { PublicSettings } from '@/types'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { extractApiErrorMessage } from '@/utils/apiError'

const { t, locale } = useI18n()
const app = useAppStore()
const auth = useAuthStore()
const status = ref<CheckinStatus | null>(null)
const settings = ref<PublicSettings | null>(null)
const captcha = ref<InstanceType<typeof CaptchaChallenge> | null>(null)
const wheelStage = ref<InstanceType<typeof LuckyWheelStage> | null>(null)
const proof = ref<CheckinProof>({})
const pendingAction = ref<boolean | null>(null)
const website = ref('')
const loading = ref(false)
const submitting = ref(false)
const bonusSubmitting = ref(false)
const bonusPhase = ref<'drawing' | 'win' | 'lose' | null>(null)
const revealedRecord = ref<CheckinRecord | null>(null)
const currentMonth = ref(formatMonth(new Date()))
const selectedDate = ref('')
const selectedGameSlot = ref(0)
const useCritCard = ref(false)
const makeupBusy = ref(false)
let disposed = false
let loadRequest = 0
let bonusAnimationTimer: number | undefined

interface CalendarDay {
  key: string
  dateStr: string
  date: Date
  inCurrentMonth: boolean
  isToday: boolean
  canMakeup: boolean
  record?: CheckinRecord
}

const weekdays = computed(() => [
  t('wallet.weekdays.mon'), t('wallet.weekdays.tue'), t('wallet.weekdays.wed'),
  t('wallet.weekdays.thu'), t('wallet.weekdays.fri'), t('wallet.weekdays.sat'), t('wallet.weekdays.sun')
])
const monthLabel = computed(() => parseMonth(currentMonth.value).toLocaleDateString(locale?.value === 'zh' ? 'zh-CN' : 'en-US', { year: 'numeric', month: 'long' }))
const monthlyReward = computed(() => (status.value?.stats.records || []).reduce((sum, record) => sum + (record.reward_amount || 0), 0))
const bonusButtonDisabled = computed(() => loading.value || submitting.value || bonusSubmitting.value || !status.value?.bonus_enabled || !status.value?.bonus_available || !!status.value?.risk)
const canMakeupThisMonth = computed(() => {
  const s = status.value?.streak
  if (!s) return false
  if (typeof s.can_makeup_this_month === 'boolean') return s.can_makeup_this_month
  const limit = s.monthly_makeup_limit ?? 0
  const used = s.monthly_makeup_used ?? 0
  return (s.available_makeup_cards || 0) > 0 && (limit <= 0 || used < limit)
})
const effectiveGameWinRate = computed(() => {
  const g = status.value?.game
  if (!g?.enabled) return 100
  if (useCritCard.value && g.available_crit_cards > 0) return g.effective_win_rate_with_crit
  return g.current_win_rate
})
const litPrizeCardsCount = computed(() => Math.min(4, Math.max(1, Math.round(effectiveGameWinRate.value / 25))))
function isStreakStepReached(step: number): boolean {
  const s = status.value?.streak
  if (!s || s.current_streak <= 0) return false
  const completedInCycle = ((s.current_streak - 1) % s.cycle_days) + 1
  return step <= completedInCycle
}
function streakStepClass(step: number): string {
  const s = status.value?.streak
  if (!s) return 'border-gray-200 bg-white dark:border-dark-600 dark:bg-dark-800'
  if (isStreakStepReached(step)) {
    return 'border-emerald-300 bg-emerald-50 text-emerald-700 dark:border-emerald-700/60 dark:bg-emerald-950/40 dark:text-emerald-300'
  }
  if (!status.value?.stats.checked_in_today && step === s.cycle_day) {
    return 'border-blue-400 bg-blue-50 text-blue-700 ring-1 ring-blue-400/50 dark:border-blue-500 dark:bg-blue-950/40 dark:text-blue-200'
  }
  return 'border-gray-200/80 bg-white/80 text-gray-500 dark:border-dark-600 dark:bg-dark-800/70 dark:text-gray-400'
}
function revealedCardForSlot(slotIndex: number): CheckinRevealedCard | null {
  if (!status.value?.stats.checked_in_today) return null
  const list = status.value?.today_record?.revealed_cards
  if (!list || list.length === 0) return null
  return list.find(c => c.slot === slotIndex) ?? null
}
function revealedCardBadgeClass(card: CheckinRevealedCard): string {
  if (!card.selected) {
    return card.outcome === 'consolation'
      ? 'bg-gray-200/90 text-gray-600 dark:bg-dark-600 dark:text-gray-300'
      : 'bg-emerald-500/20 text-emerald-700 dark:text-emerald-300'
  }
  if (card.outcome === 'crit' || card.outcome === 'streak_double') return 'bg-amber-500 text-white'
  if (card.outcome === 'consolation') return 'bg-gray-500 text-white'
  return 'bg-emerald-600 text-white'
}
function revealedCardOutcomeLabel(card: CheckinRevealedCard): string {
  const mult = status.value?.today_record?.crit_multiplier || 1.5
  if (card.outcome === 'streak_double') return t('wallet.gameOutcomeStreakDouble', { mult: status.value?.today_record?.crit_multiplier || 2 })
  if (card.outcome === 'crit') return t('wallet.gameOutcomeCrit', { mult })
  if (card.outcome === 'consolation') return t('wallet.gameOutcomeConsolation')
  return t('wallet.gameOutcomeWin')
}
function gameCardClass(slotIndex: number) {
  const checked = !!status.value?.stats.checked_in_today
  const rev = revealedCardForSlot(slotIndex)
  const picked = rev ? rev.selected : (checked && (status.value?.today_record?.selected_slot ?? 0) === slotIndex)
  const outcome = rev ? rev.outcome : status.value?.today_record?.game_outcome
  if (picked) {
    if (outcome === 'crit' || outcome === 'streak_double') {
      return 'border-amber-400 bg-amber-50/95 shadow-lg ring-2 ring-amber-400/50 dark:border-amber-500/80 dark:bg-amber-950/40'
    }
    if (outcome === 'consolation') {
      return 'border-gray-400 bg-gray-50 shadow-md ring-2 ring-gray-300/60 dark:border-dark-500 dark:bg-dark-700/70'
    }
    return 'border-emerald-500 bg-emerald-50/95 shadow-lg ring-2 ring-emerald-400/50 dark:border-emerald-500/80 dark:bg-emerald-950/40'
  }
  if (checked) return 'border-gray-200/80 bg-white/75 opacity-80 dark:border-dark-600 dark:bg-dark-800/65'
  if (status.value?.streak?.today_is_double_day || (useCritCard.value && (status.value?.game?.available_crit_cards || 0) > 0)) {
    return 'cursor-pointer border-amber-300/90 bg-white hover:-translate-y-0.5 hover:border-amber-400 hover:shadow-md dark:border-amber-700/50 dark:bg-dark-800'
  }
  return 'cursor-pointer border-emerald-200/90 bg-white hover:-translate-y-0.5 hover:border-emerald-400 hover:shadow-md dark:border-dark-600 dark:bg-dark-800'
}
async function handleMakeup(dateStr: string) {
  if (makeupBusy.value) return
  if (!window.confirm(t('wallet.makeupConfirm', { date: dateStr }))) return
  makeupBusy.value = true
  try {
    await checkinAPI.makeup(dateStr)
    app.showSuccess(t('wallet.makeupSuccess', { date: dateStr }))
    await fetchStatus(true)
  } catch (error) {
    app.showError(extractApiErrorMessage(error, t('common.error')))
  } finally {
    makeupBusy.value = false
  }
}
function handleGameCardPick(slotIndex: number) {
  selectedGameSlot.value = slotIndex
  void claim(false)
}
const bonusResultRecord = computed(() => {
  if (bonusSubmitting.value) return null
  const record = status.value?.today_record
  return record && record.bonus_status !== 'none' ? record : null
})
const calendarDays = computed<CalendarDay[]>(() => {
  const monthDate = parseMonth(currentMonth.value)
  const firstOfMonth = new Date(monthDate.getFullYear(), monthDate.getMonth(), 1)
  const startOffset = (firstOfMonth.getDay() + 6) % 7
  const gridStart = new Date(firstOfMonth)
  gridStart.setDate(firstOfMonth.getDate() - startOffset)
  const today = formatDate(new Date())
  const todayMonth = today.slice(0, 7)
  const recordMap = new Map((status.value?.stats.records || []).map(record => [record.checkin_date, record]))
  return Array.from({ length: 42 }, (_, index) => {
    const date = new Date(gridStart)
    date.setDate(gridStart.getDate() + index)
    const formatted = formatDate(date)
    const inCurrentMonth = date.getMonth() === monthDate.getMonth()
    const rec = recordMap.get(formatted)
    const canMakeup = inCurrentMonth && formatted < today && formatted.slice(0, 7) === todayMonth && !rec
    return { key: `${formatted}-${index}`, dateStr: formatted, date, inCurrentMonth, isToday: formatted === today, canMakeup, record: rec }
  })
})
const captchaProps = computed(() => ({
  turnstileEnabled: settings.value?.turnstile_enabled ?? false,
  turnstileSiteKey: settings.value?.turnstile_site_key ?? '',
  tencentEnabled: settings.value?.tencent_captcha_enabled ?? false,
  tencentAppId: settings.value?.tencent_captcha_app_id ?? '',
  tencentRegion: settings.value?.tencent_captcha_region,
  aliyunEnabled: settings.value?.aliyun_captcha_enabled ?? false,
  aliyunSceneId: settings.value?.aliyun_captcha_scene_id ?? '',
  aliyunPrefix: settings.value?.aliyun_captcha_prefix ?? '',
  aliyunRegion: settings.value?.aliyun_captcha_region
}))

watch(currentMonth, () => { void fetchStatus() })
onMounted(async () => {
  await Promise.all([fetchStatus(), getPublicSettings().then(value => { settings.value = value }).catch(error => app.showError(extractApiErrorMessage(error, t('common.error'))))])
})
onBeforeUnmount(() => {
  disposed = true
  if (bonusAnimationTimer !== undefined) window.clearTimeout(bonusAnimationTimer)
})

async function fetchStatus(silent = false) {
  const requestID = ++loadRequest
  if (!silent) loading.value = true
  try {
    const result = await checkinAPI.status(currentMonth.value)
    if (!disposed && requestID === loadRequest) {
      status.value = result
      if (!selectedDate.value || !selectedDate.value.startsWith(currentMonth.value)) selectedDate.value = formatDate(new Date())
    }
  } catch (error) {
    if (!disposed && requestID === loadRequest) app.showError(extractApiErrorMessage(error, t('common.error')))
  } finally {
    if (!disposed && requestID === loadRequest && !silent) loading.value = false
  }
}

function handleCheckinClick() { void claim(false) }
function handleLuckyBonus() { void claim(true) }
function handleGoInvite() {
  void import('@/router').then((m) => m.default.push('/affiliate')).catch(() => {
    window.location.assign('/affiliate')
  })
}

async function claim(bonus: boolean) {
  const wheelCanSpin = Boolean(status.value?.wheel?.enabled && (status.value.wheel.remaining_spins ?? 0) > 0)
  const canCheckin = wheelCanSpin || !status.value?.stats.checked_in_today
  if (bonus ? bonusButtonDisabled.value : loading.value || submitting.value || !status.value?.enabled || !canCheckin || !!status.value?.risk) return
  pendingAction.value = bonus
  const actionCaptchaEnabled = settings.value?.tencent_captcha_enabled || settings.value?.aliyun_captcha_enabled
  if (actionCaptchaEnabled) {
    submitting.value = true
    try {
      const result = await captcha.value?.verifyAction()
      if (!result) {
        pendingAction.value = null
        submitting.value = false
        return
      }
      onVerify(result.token, result.randstr)
      await submitClaim(bonus)
    } finally {
      if (!disposed && pendingAction.value === bonus) pendingAction.value = null
    }
    return
  }
  if (settings.value?.turnstile_enabled && settings.value.turnstile_site_key) {
    // Turnstile is rendered inline; the verify event will finish this pending action.
    submitting.value = true
    return
  }
  await submitClaim(bonus)
}

function onVerify(token: string, randstr?: string) {
  proof.value = settings.value?.tencent_captcha_enabled
    ? { tencent_ticket: token, tencent_randstr: randstr }
    : { turnstile_token: token }
  if (pendingAction.value !== null && settings.value?.turnstile_enabled && !bonusSubmitting.value) void submitClaim(pendingAction.value)
}

async function submitClaim(bonus: boolean) {
  // The API decides the outcome; keep the card concealed until that result arrives.
  const startedAt = Date.now()
  if (bonus) {
    bonusSubmitting.value = true
    bonusPhase.value = 'drawing'
    revealedRecord.value = null
  }
  else submitting.value = true
  try {
    const result = await checkinAPI.play(bonus, {
      ...proof.value,
      website: website.value,
      ...(bonus ? {} : {
        selected_slot: selectedGameSlot.value,
        use_crit_card: useCritCard.value && (status.value?.game?.available_crit_cards || 0) > 0
      })
    })
    if (disposed) {
      await auth.refreshUser()
      return
    }
    if (bonus && result.bonus_status !== 'win' && result.bonus_status !== 'lose') throw new Error(t('common.error'))
    if (result.checkin_date) applyResult(result)
    if (bonus) {
      revealedRecord.value = result
      if (bonusAnimationTimer !== undefined) window.clearTimeout(bonusAnimationTimer)
      bonusAnimationTimer = window.setTimeout(() => {
        bonusAnimationTimer = undefined
        if (!disposed) {
          bonusPhase.value = result.bonus_status === 'win' ? 'win' : 'lose'
          bonusSubmitting.value = false
        }
      }, Math.max(0, 1200 - (Date.now() - startedAt)))
    }
    if (!bonus) {
      if (result.spin && wheelStage.value) {
        useCritCard.value = false
        wheelStage.value.playSpinAnimation(result, () => {
          void fetchStatus(true)
          void auth.refreshUser().catch(error => app.showError(extractApiErrorMessage(error, t('common.error'))))
        })
        return
      }
      app.showSuccess(
        result.makeup_card_granted
          ? `${t('wallet.checkinSuccess', { reward: formatReward(result.reward_amount) })} · ${t('wallet.makeupGrantedToast')}`
          : t('wallet.checkinSuccess', { reward: formatReward(result.reward_amount) })
      )
    }
    await Promise.all([fetchStatus(true), auth.refreshUser().catch(error => app.showError(extractApiErrorMessage(error, t('common.error'))))])
  } catch (error) {
    if (!disposed) {
      bonusSubmitting.value = false
      bonusPhase.value = null
      app.showError(extractApiErrorMessage(error, t('common.error')))
    }
  } finally {
    if (!disposed) {
      pendingAction.value = null
      proof.value = {}
      captcha.value?.reset()
      if (!bonus) bonusSubmitting.value = false
      submitting.value = false
    }
  }
}

function applyResult(result: CheckinRecord) {
  if (!status.value) return
  const previous = status.value.today_record
  status.value.today_record = result
  const hasCashBase = (result.base_reward_amount || result.reward_amount || 0) > 0
  status.value.bonus_available = Boolean(
    status.value.bonus_enabled &&
    (!result.bonus_status || result.bonus_status === 'none') &&
    hasCashBase
  )
  status.value.stats.checked_in_today = true
  status.value.stats.total_reward += result.reward_amount - (previous?.reward_amount || 0)
  if (!previous) status.value.stats.total_checkins += 1
  const records = status.value.stats.records.filter(record => record.checkin_date !== result.checkin_date)
  if (result.checkin_date.startsWith(currentMonth.value)) records.unshift(result)
  status.value.stats.records = records
  selectedDate.value = result.checkin_date
}

function shiftMonth(offset: number) {
  const date = parseMonth(currentMonth.value)
  date.setMonth(date.getMonth() + offset)
  currentMonth.value = formatMonth(date)
}
function parseMonth(value: string): Date {
  const [year, month] = value.split('-').map(Number)
  return new Date(year, (month || 1) - 1, 1)
}
function formatMonth(date: Date): string { return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}` }
function formatDate(date: Date): string { return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}` }
function formatReward(value: number): string {
  const amount = formatWalletAmount(value)
  return amount.startsWith('-') ? `-$${amount.slice(1)}` : `$${amount}`
}
function formatRewardCompact(value: number): string { return formatWalletAmount(value) }
function formatSignedReward(value: number): string { return `${formatWalletAmount(value).startsWith('-') ? '-' : '+'}${formatReward(Math.abs(value))}` }
function handleCaptchaExpire() { pendingAction.value = null; proof.value = {}; submitting.value = false }
</script>

<style scoped>
.lucky-bonus-btn {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  min-height: 2.5rem;
  border: 1px solid rgb(251 191 36 / 0.45);
  background: linear-gradient(135deg, rgb(255 247 205 / 1), rgb(255 226 153 / 1));
  color: rgb(120 53 15 / 1);
  border-radius: 9999px;
  padding: 0.55rem 0.95rem;
  font-size: 0.8125rem;
  font-weight: 700;
  line-height: 1;
  letter-spacing: 0.01em;
  box-shadow: 0 6px 16px rgb(245 158 11 / 0.1);
  transition: transform 0.2s ease, box-shadow 0.2s ease, opacity 0.2s ease;
}

.lucky-bonus-btn:hover:not(:disabled) {
  transform: translateY(-1px);
  box-shadow: 0 12px 24px rgb(245 158 11 / 0.16);
}

.lucky-bonus-btn:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.lucky-bonus-btn__shine {
  position: absolute;
  inset: 0;
  background: linear-gradient(120deg, transparent, rgb(255 255 255 / 0.6), transparent);
  transform: translateX(-100%);
  animation: lucky-bonus-shine 2.8s ease-in-out infinite;
}

.bonus-flip-card {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 0.2rem;
  width: 3.5rem;
  height: 4.5rem;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  border: 1px solid rgb(251 191 36 / 0.55);
  border-radius: 0.9rem;
  background: linear-gradient(145deg, rgb(254 243 199 / 1), rgb(252 211 77 / 1));
  color: rgb(161 98 7 / 1);
  box-shadow: 0 8px 18px rgb(180 83 9 / 0.12);
  font-size: 1.25rem;
  font-weight: 800;
}

.bonus-flip-card-active {
  animation: bonus-flip 0.65s linear infinite;
}

.bonus-flip-card-win {
  border-color: rgb(16 185 129 / 0.85);
  background: linear-gradient(145deg, rgb(236 253 245 / 1), rgb(110 231 183 / 1));
  color: rgb(4 120 87 / 1);
  box-shadow: 0 8px 18px rgb(16 185 129 / 0.22);
}

.bonus-flip-card-lose {
  border-color: rgb(251 113 133 / 0.9);
  background: linear-gradient(145deg, rgb(255 241 242 / 1), rgb(254 205 211 / 1));
  color: rgb(190 18 60 / 1);
  box-shadow: 0 8px 18px rgb(225 29 72 / 0.18);
}

.lucky-bonus-panel {
  border-radius: 1.5rem;
  padding: 1.1rem 1.2rem;
  border: 1px solid rgb(229 231 235 / 1);
  transition: border-color 0.35s ease, background 0.35s ease;
}

.lucky-bonus-panel-idle {
  background: linear-gradient(135deg, rgb(255 251 235 / 1), rgb(249 250 251 / 1));
}

.lucky-bonus-panel-win {
  border-color: rgb(52 211 153 / 0.85);
  background: radial-gradient(circle at top left, rgb(167 243 208 / 0.95), rgb(236 253 245 / 1) 44%, rgb(255 255 255 / 1));
}

.lucky-bonus-panel-lose {
  border-color: rgb(251 113 133 / 0.85);
  background: radial-gradient(circle at top left, rgb(254 205 211 / 0.95), rgb(255 241 242 / 1) 44%, rgb(255 255 255 / 1));
}

.calendar-nav-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 2rem;
  width: 2rem;
  border-radius: 9999px;
  border: 1px solid rgb(229 231 235 / 1);
  color: rgb(75 85 99 / 1);
  transition: background-color 0.2s ease, color 0.2s ease;
}

.calendar-nav-btn:hover {
  background: rgb(243 244 246 / 1);
}

.calendar-cell {
  min-height: 5rem;
  border-radius: 1rem;
  border: 1px solid rgb(243 244 246 / 1);
  padding: 0.75rem 0.5rem;
  text-align: center;
  color: rgb(31 41 55 / 1);
  background: rgb(255 255 255 / 1);
}

.calendar-cell-empty {
  opacity: 0.35;
}

.calendar-cell-checked {
  border-color: rgb(167 243 208 / 1);
  background: rgb(236 253 245 / 1);
}

.calendar-cell-negative {
  border-color: rgb(254 205 211 / 1);
  background: rgb(255 241 242 / 1);
}

.calendar-cell-today {
  box-shadow: inset 0 0 0 1px rgb(59 130 246 / 0.35);
}

:global(.dark) .calendar-nav-btn {
  border-color: rgb(55 65 81 / 1);
  color: rgb(209 213 219 / 1);
}

:global(.dark) .calendar-nav-btn:hover {
  background: rgb(31 41 55 / 1);
}

.dark .calendar-cell {
  border-color: rgb(31 41 55 / 1);
  color: rgb(243 244 246 / 1);
  background: rgb(17 24 39 / 0.25);
}

.dark .calendar-cell-checked {
  border-color: rgb(6 95 70 / 1);
  background: rgb(6 78 59 / 0.2);
}

.dark .calendar-cell-negative {
  border-color: rgb(159 18 57 / 1);
  background: rgb(136 19 55 / 0.2);
}

:global(.dark) .lucky-bonus-btn {
  border-color: rgb(245 158 11 / 0.35);
  background: linear-gradient(135deg, rgb(120 53 15 / 0.9), rgb(146 64 14 / 0.8));
  color: rgb(254 243 199 / 1);
}

:global(.dark) .lucky-bonus-panel-idle {
  background: linear-gradient(135deg, rgb(38 38 38 / 1), rgb(24 24 27 / 1));
  border-color: rgb(63 63 70 / 1);
}

:global(.dark) .lucky-bonus-panel-win {
  background: radial-gradient(circle at top left, rgb(6 78 59 / 0.55), rgb(17 24 39 / 0.92) 52%);
  border-color: rgb(5 150 105 / 0.4);
}

:global(.dark) .lucky-bonus-panel-lose {
  background: radial-gradient(circle at top left, rgb(136 19 55 / 0.55), rgb(17 24 39 / 0.92) 52%);
  border-color: rgb(244 63 94 / 0.45);
}

@keyframes lucky-bonus-shine {
  0% {
    transform: translateX(-130%);
  }
  30%,
  100% {
    transform: translateX(130%);
  }
}

@keyframes bonus-flip {
  0% { transform: rotateY(0deg) rotateZ(-4deg); }
  50% { transform: rotateY(180deg) rotateZ(4deg); }
  100% { transform: rotateY(360deg) rotateZ(-4deg); }
}

@media (prefers-reduced-motion: reduce) {
  .lucky-bonus-btn__shine,
  .bonus-flip-card-active {
    animation: none;
  }
}

@media (max-width: 639px) {
  .checkin-card > div { padding-left: .75rem; padding-right: .75rem; }
  .calendar-cell { min-height: 3.25rem; padding: .5rem .1rem; border-radius: .6rem; }
}
</style>
