<template>
  <div data-testid="checkin-wheel-stage" class="space-y-4">
    <!-- Day 7 Double / Day 5 Makeup Banner -->
    <div
      v-if="wheel.next_spin_is_double_day"
      class="flex items-center gap-2 rounded-xl border border-amber-400/50 bg-gradient-to-r from-amber-500/15 via-amber-500/10 to-emerald-500/10 px-3.5 py-2.5 text-xs font-semibold text-amber-800 dark:text-amber-200"
    >
      <span>🎉</span>
      <span>今日连签第 {{ streak?.double_reward_day ?? 7 }} 天：本次基础签到自动激活 {{ streak?.double_multiplier ?? 2 }}× 超级金盘（无需消耗暴击卡）</span>
    </div>
    <div
      v-else-if="wheel.remaining_base_spins > 0 && streak?.today_grants_makeup_card"
      class="flex items-center gap-2 rounded-xl border border-blue-400/40 bg-blue-500/10 px-3.5 py-2 text-xs font-medium text-blue-700 dark:text-blue-200"
    >
      <span>🎁</span>
      <span>今日完成基础签到将达成连签第 {{ streak.makeup_reward_day }} 天，额外获赠 1 张补签卡！</span>
    </div>

    <!-- Consecutive No-Double Penalty Notice -->
    <div
      v-if="noBonusPenaltyActive"
      data-testid="no-bonus-penalty-banner"
      class="flex items-start gap-2 rounded-xl border border-rose-400/50 bg-gradient-to-r from-rose-500/12 via-amber-500/10 to-rose-500/8 px-3.5 py-2.5 text-xs text-rose-800 dark:text-rose-200"
    >
      <span class="shrink-0">⚠️</span>
      <span>
        <strong>连续未翻倍降权提醒：</strong>你已连续 <strong>{{ noBonusStreakDays ?? 3 }}</strong> 天签到未参与「幸运翻倍」，本轮抽奖有 <strong>{{ noBonusConsolationRate ?? 85 }}%</strong> 概率仅获保底安慰奖；今日签到后参与 <strong>1 次翻倍挑战</strong>（不论输赢）即可立即恢复正常概率。
      </span>
    </div>
    <div
      v-else-if="bonusEnabled && (noBonusPenaltyDays ?? 0) > 0 && (noBonusStreakDays ?? 0) > 0"
      class="flex items-center gap-2 rounded-xl border border-amber-400/35 bg-amber-500/8 px-3.5 py-2 text-[11px] text-amber-800 dark:text-amber-200"
    >
      <span>💡</span>
      <span>
        已连续 <strong>{{ noBonusStreakDays }}/{{ noBonusPenaltyDays }}</strong> 天未参与翻倍；连续满 {{ noBonusPenaltyDays }} 天未翻倍将触发大概率保底安慰奖，参与 1 次翻倍即清零。
      </span>
    </div>

    <!-- Main 2-Column Stage -->
    <div class="grid grid-cols-1 gap-5 lg:grid-cols-12 lg:items-center">
      <!-- Left: 8-Segment Luminous Prize Wheel -->
      <div class="flex flex-col items-center justify-center lg:col-span-6">
        <div class="relative flex h-[296px] w-[296px] items-center justify-center sm:h-[320px] sm:w-[320px]">
          <!-- Ambient glow behind wheel -->
          <div
            class="pointer-events-none absolute inset-4 rounded-full blur-2xl transition-opacity duration-500"
            :class="wheel.upgrade_level > 0 || critPreviewActive || wheel.next_spin_is_double_day
              ? 'bg-gradient-to-tr from-emerald-500/25 via-amber-400/20 to-emerald-400/20 opacity-95'
              : 'bg-emerald-500/15 opacity-70'"
          />

          <!-- Top Golden Pointer -->
          <div class="pointer-events-none absolute -top-2 left-1/2 z-20 -translate-x-1/2 drop-shadow-[0_4px_10px_rgba(245,158,11,0.55)]">
            <svg width="28" height="36" viewBox="0 0 28 36" fill="none">
              <defs>
                <linearGradient id="web-ptr-grad" x1="14" y1="0" x2="14" y2="36" gradientUnits="userSpaceOnUse">
                  <stop offset="0%" stop-color="#FDE68A" />
                  <stop offset="55%" stop-color="#F59E0B" />
                  <stop offset="100%" stop-color="#B45309" />
                </linearGradient>
              </defs>
              <path d="M14 35L3.5 11.5C2.5 9.2 3.2 6.5 5 4.8C7.4 2.5 10.6 1.5 14 1.5C17.4 1.5 20.6 2.5 23 4.8C24.8 6.5 25.5 9.2 24.5 11.5L14 35Z" fill="url(#web-ptr-grad)" stroke="#FEF3C7" stroke-width="1.4" />
              <circle cx="14" cy="10" r="3.4" fill="#FFFBEB" />
            </svg>
          </div>

          <!-- Rotating SVG Wheel -->
          <div
            class="relative h-full w-full rounded-full p-2.5 shadow-[0_14px_40px_rgba(0,0,0,0.35)]"
            style="background: radial-gradient(circle, rgba(245,158,11,0.22) 0%, rgba(15,23,36,0.96) 68%, rgba(16,185,129,0.28) 100%);"
          >
            <svg
              viewBox="0 0 320 320"
              class="h-full w-full select-none"
              :style="wheelTransformStyle"
            >
              <defs>
                <linearGradient id="web-seg-normal-a" x1="0" y1="0" x2="1" y2="1">
                  <stop offset="0%" stop-color="#172433" />
                  <stop offset="100%" stop-color="#101B27" />
                </linearGradient>
                <linearGradient id="web-seg-normal-b" x1="0" y1="0" x2="1" y2="1">
                  <stop offset="0%" stop-color="#163434" />
                  <stop offset="100%" stop-color="#0E2528" />
                </linearGradient>
                <linearGradient id="web-seg-gold" x1="0" y1="0" x2="1" y2="1">
                  <stop offset="0%" stop-color="#C88B2B" />
                  <stop offset="100%" stop-color="#8A5714" />
                </linearGradient>
                <linearGradient id="web-seg-jackpot" x1="0" y1="0" x2="1" y2="1">
                  <stop offset="0%" stop-color="#FDE08D" />
                  <stop offset="55%" stop-color="#F59E0B" />
                  <stop offset="100%" stop-color="#B45309" />
                </linearGradient>
                <linearGradient id="web-seg-crit" x1="0" y1="0" x2="1" y2="1">
                  <stop offset="0%" stop-color="#10B981" />
                  <stop offset="100%" stop-color="#047857" />
                </linearGradient>
                <linearGradient id="web-seg-makeup" x1="0" y1="0" x2="1" y2="1">
                  <stop offset="0%" stop-color="#1E3A5F" />
                  <stop offset="100%" stop-color="#14263D" />
                </linearGradient>
              </defs>

              <!-- Outer rim ring -->
              <circle cx="160" cy="160" r="154" fill="none" stroke="rgba(251,191,36,0.45)" stroke-width="3" />

              <g v-for="(slot, idx) in displaySlots" :key="slot.index">
                <path
                  :d="sectorPath(idx)"
                  :fill="sectorFill(slot, idx)"
                  stroke="rgba(255,255,255,0.16)"
                  stroke-width="1.2"
                />
                <g :transform="labelTransform(idx)">
                  <text
                    x="0"
                    :y="slot.sub_label ? -5 : 4"
                    text-anchor="middle"
                    :fill="slot.tier === 'jackpot' ? '#291502' : '#F8FAFC'"
                    class="font-mono font-extrabold"
                    :font-size="slot.prize_type === 'makeup_card' ? 13.5 : 15.5"
                  >
                    {{ slot.displayLabel }}
                  </text>
                  <text
                    v-if="slot.sub_label"
                    x="0"
                    y="12"
                    text-anchor="middle"
                    :fill="slot.tier === 'jackpot' ? '#451A03' : 'rgba(241,245,249,0.88)'"
                    font-size="10.5"
                    font-weight="700"
                  >
                    {{ slot.sub_label }}
                  </text>
                  <text
                    v-else-if="slot.upgraded"
                    x="0"
                    y="12"
                    text-anchor="middle"
                    fill="#FEF3C7"
                    font-size="9.5"
                    font-weight="700"
                  >
                    金奖
                  </text>
                </g>
              </g>

              <!-- Rim indicator lights -->
              <circle
                v-for="n in 16"
                :key="`dot-${n}`"
                :cx="rimDot(n - 1).x"
                :cy="rimDot(n - 1).y"
                r="2.4"
                :fill="n % 2 === 0 ? '#FDE68A' : '#34D399'"
                opacity="0.88"
              />
            </svg>

            <!-- Center Spin CTA Hub -->
            <button
              type="button"
              data-testid="wheel-spin-button"
              :disabled="spinDisabled"
              @click="handleSpinPress"
              class="absolute top-1/2 left-1/2 z-10 flex h-[86px] w-[86px] -translate-x-1/2 -translate-y-1/2 flex-col items-center justify-center rounded-full border-[3px] border-amber-300/80 text-center shadow-[0_0_28px_rgba(16,185,129,0.55)] transition-transform active:scale-95 disabled:cursor-not-allowed disabled:opacity-55"
              :class="wheel.remaining_spins > 0
                ? 'cursor-pointer bg-gradient-to-b from-emerald-400 via-emerald-500 to-emerald-700 text-white hover:scale-105'
                : 'bg-slate-800 text-slate-300 border-slate-600 shadow-none'"
            >
              <span class="text-sm font-extrabold tracking-wide leading-tight">
                {{ spinning ? '抽奖中' : wheel.remaining_spins > 0 ? '点击抽奖' : '已抽完' }}
              </span>
              <span v-if="wheel.remaining_spins > 0 && !spinning" class="mt-0.5 text-[10px] font-semibold text-emerald-50/90">
                {{ wheel.next_spin_is_double_day ? `${streak?.double_multiplier ?? 2}× 金盘` : critPreviewActive ? `${wheel.next_crit_card?.reward_multiplier ?? 1.5}× 暴击` : '100%中奖' }}
              </span>
            </button>
          </div>
        </div>

        <!-- Remaining Spins Pill -->
        <div class="mt-3 flex flex-col items-center gap-1 text-center">
          <div
            class="inline-flex items-center gap-1.5 rounded-full border px-3.5 py-1 text-xs font-semibold"
            :class="wheel.remaining_spins > 0
              ? 'border-emerald-500/40 bg-emerald-500/12 text-emerald-700 dark:text-emerald-300'
              : 'border-gray-300 bg-gray-100 text-gray-500 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-400'"
          >
            <span>剩余 {{ wheel.remaining_spins }} 次</span>
            <span class="text-[11px] opacity-80">
              （基础 {{ wheel.remaining_base_spins }} + 邀请赠 {{ wheel.remaining_invite_spins }}）
            </span>
          </div>
          <span class="text-[11px] text-gray-500 dark:text-gray-400">
            转盘 100% 中奖 · 盘面升级当日全次数共享{{ bonusEnabled ? ' · 抽完可自选 2× 翻倍挑战' : '' }}
          </span>
        </div>
      </div>

      <!-- Right: Card 1 (Upgrade Gold Wheel) + Card 2 (Invite Extra Spins) -->
      <div class="space-y-3.5 lg:col-span-6">
        <!-- Card 1: Tasks Upgrade -->
        <div class="space-y-2.5 rounded-2xl border border-gray-200/80 bg-gray-50/80 p-4 dark:border-dark-600 dark:bg-dark-800/80">
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-2 text-xs font-bold text-gray-900 dark:text-white">
              <span class="h-2 w-2 rounded-full bg-emerald-500" />
              <span>一、做任务 · 升级金盘（当日全次数共享）</span>
            </div>
            <span class="rounded-full bg-amber-500/15 px-2 py-0.5 font-mono text-[10px] font-bold text-amber-700 dark:text-amber-300">
              已升 {{ wheel.upgraded_slot_count }}/4 格
            </span>
          </div>

          <div class="space-y-2">
            <!-- Task 1 -->
            <div
              class="flex items-center justify-between gap-2 rounded-xl border px-3 py-2.5 text-xs transition-colors"
              :class="wheel.task1_done
                ? 'border-emerald-500/40 bg-emerald-500/10'
                : 'border-gray-200 bg-white dark:border-dark-600 dark:bg-dark-900/50'"
            >
              <div class="min-w-0">
                <div class="font-semibold text-gray-900 dark:text-white">
                  今日用 Loomex Agent 对话 1 次 → 2 格升级金奖
                </div>
                <div class="mt-0.5 text-[11px] text-gray-500 dark:text-gray-400">
                  连接官方中转站完成至少 1 次有效对话（不含本地网关）
                </div>
              </div>
              <span
                class="shrink-0 rounded-lg px-2.5 py-1 text-[11px] font-bold"
                :class="wheel.task1_done
                  ? 'bg-emerald-600 text-white'
                  : 'border border-gray-200 bg-gray-100 text-gray-600 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-300'"
              >
                {{ wheel.task1_done ? '已升级 ✓' : '待完成' }}
              </span>
            </div>

            <!-- Task 2 -->
            <div
              class="flex items-center justify-between gap-2 rounded-xl border px-3 py-2.5 text-xs transition-colors"
              :class="wheel.task2_done
                ? 'border-emerald-500/40 bg-emerald-500/10'
                : 'border-gray-200 bg-white dark:border-dark-600 dark:bg-dark-900/50'"
            >
              <div class="min-w-0">
                <div class="font-semibold text-gray-900 dark:text-white">
                  今日充值消费满 ${{ wheel.task2_threshold }} → 再升 2 格金奖
                </div>
                <div class="mt-0.5 text-[11px] text-gray-500 dark:text-gray-400">
                  当前进度：${{ Number(wheel.task2_progress || 0).toFixed(2) }} / ${{ wheel.task2_threshold }}
                </div>
              </div>
              <span
                class="shrink-0 rounded-lg px-2.5 py-1 text-[11px] font-bold"
                :class="wheel.task2_done
                  ? 'bg-emerald-600 text-white'
                  : 'border border-gray-200 bg-gray-100 text-gray-600 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-300'"
              >
                {{ wheel.task2_done ? '已升级 ✓' : '待达标' }}
              </span>
            </div>

            <!-- Crit Card Toggle -->
            <div class="flex items-center justify-between gap-2 rounded-xl border border-gray-200/80 bg-white/80 px-3 py-2 text-xs dark:border-dark-600 dark:bg-dark-900/40">
              <div class="min-w-0 text-[11px]">
                <span v-if="wheel.available_crit_cards > 0" class="font-semibold text-amber-800 dark:text-amber-200">
                  使用暴击卡（余 {{ wheel.available_crit_cards }} 张）→ 本次盘面金额 ×{{ wheel.next_crit_card?.reward_multiplier ?? 1.5 }}
                </span>
                <span v-else class="text-gray-500 dark:text-gray-400">
                  暂无暴击卡 · 邀请好友激活 Agent 同步送暴击卡 + 补签卡
                </span>
              </div>
              <label
                v-if="wheel.available_crit_cards > 0"
                class="relative inline-flex shrink-0 cursor-pointer items-center"
              >
                <input
                  type="checkbox"
                  :checked="useCritCard && !wheel.next_spin_is_double_day"
                  :disabled="spinning || wheel.remaining_spins <= 0 || wheel.next_spin_is_double_day"
                  class="peer sr-only"
                  @change="emit('update:useCritCard', ($event.target as HTMLInputElement).checked)"
                />
                <div class="peer h-5 w-9 rounded-full bg-gray-300 after:absolute after:top-[2px] after:left-[2px] after:h-4 after:w-4 after:rounded-full after:bg-white after:transition-all peer-checked:bg-emerald-500 peer-checked:after:translate-x-4 peer-disabled:opacity-50 dark:bg-dark-600" />
              </label>
            </div>
          </div>
        </div>

        <!-- Card 2: Invite Friends for Same-Day Extra Spins -->
        <div class="space-y-2.5 rounded-2xl border border-amber-400/45 bg-gradient-to-br from-amber-500/12 via-amber-500/5 to-transparent p-4">
          <div class="flex items-center justify-between gap-2">
            <div class="text-xs font-bold text-amber-800 dark:text-amber-300">
              二、邀请好友 · 当天加送抽奖
            </div>
            <span class="rounded-full bg-amber-500/20 px-2 py-0.5 font-mono text-[10px] font-bold text-amber-800 dark:text-amber-200">
              每日上限 +{{ wheel.invite_daily_limit }} 次
            </span>
          </div>
          <p class="text-[11px] leading-relaxed text-amber-900/80 dark:text-amber-100/80">
            好友今日通过你的邀请注册并首次激活 Loomex Agent（通过风控），立即送 <strong>+1 次</strong>当天转盘抽奖（<strong>当日 23:59 前有效</strong>，共享已升级金盘），并同步发放暴击卡与补签卡！
          </p>
          <div class="flex flex-wrap items-center justify-between gap-2 pt-0.5">
            <span class="rounded-lg border border-amber-500/30 bg-white/70 px-2.5 py-1 font-mono text-[11px] font-semibold text-amber-900 dark:bg-dark-900/60 dark:text-amber-200">
              今日已邀 {{ wheel.today_invited_count }}/{{ wheel.invite_daily_limit }} 人 · 已获 +{{ wheel.invite_spins_earned }} 次
            </span>
            <button
              type="button"
              class="inline-flex items-center gap-1.5 rounded-xl bg-gradient-to-r from-amber-400 to-amber-500 px-3.5 py-1.5 text-xs font-bold text-slate-950 shadow-sm transition hover:brightness-105"
              @click="emit('go-invite')"
            >
              <span>去邀请好友</span>
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- Today's Spins Summary Strip (when at least 1 spin recorded today) -->
    <div
      v-if="wheel.today_spins.length > 0"
      class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-emerald-500/25 bg-emerald-500/5 px-3.5 py-2 text-xs"
    >
      <div class="flex flex-wrap items-center gap-2">
        <span class="font-semibold text-emerald-700 dark:text-emerald-300">今日抽奖记录：</span>
        <span
          v-for="sp in wheel.today_spins"
          :key="sp.id"
          class="inline-flex items-center gap-1 rounded-md border border-emerald-500/25 bg-white/80 px-2 py-0.5 font-mono text-[11px] font-semibold text-gray-800 dark:bg-dark-800 dark:text-gray-200"
        >
          <span class="text-[10px] text-gray-400">#{{ sp.spin_index }}</span>
          <span v-if="sp.prize_type === 'makeup_card'" class="text-blue-600 dark:text-blue-400">补签卡 +1</span>
          <span v-else class="text-emerald-600 dark:text-emerald-400">+${{ formatMoney(sp.reward_amount) }}</span>
          <span v-if="sp.source === 'invite_bonus'" class="rounded bg-amber-500/20 px-1 text-[9px] text-amber-700 dark:text-amber-300">邀新赠</span>
        </span>
      </div>
      <span class="font-mono text-xs font-bold text-emerald-700 dark:text-emerald-300">
        今日总计 +${{ formatMoney(wheel.today_total_reward) }}
      </span>
    </div>

    <!-- Bottom Crystal-Clear 3-Column Rules Strip -->
    <div class="rounded-xl border border-gray-200/80 bg-gray-50/70 px-4 py-3 dark:border-dark-700 dark:bg-dark-900/40">
      <div class="mb-1.5 text-[11px] font-bold text-gray-700 dark:text-gray-300">玩法规则一览</div>
      <div class="grid grid-cols-1 gap-2 text-[11px] leading-relaxed text-gray-500 sm:grid-cols-3 dark:text-gray-400">
        <div>
          ① 每日 00:00 重置 1 次基础抽奖，转盘 8 格 100% 中奖{{ bonusEnabled ? `；抽中现金后可自选 1 次「幸运翻倍」（赢 +2× / 输 −1×，扣除与获得 1:1 成正比）` : '' }}
        </div>
        <div>
          ② 先完成对话/消费任务升级金盘，金盘对当日全部抽奖次数共享{{ bonusEnabled && (noBonusPenaltyDays ?? 3) > 0 ? `；连续 ${noBonusPenaltyDays ?? 3} 天不翻倍将大概率（${noBonusConsolationRate ?? 85}%）仅获保底奖，参与 1 次翻倍即恢复` : '' }}
        </div>
        <div>③ 邀新送的次数仅限当日 23:59 前有效（最多 +{{ wheel.invite_daily_limit }} 次/天），连签第 7 天必享 2× 金盘</div>
      </div>
    </div>

    <!-- Gentle Pre-Spin Confirmation when Task 1 is Not Yet Done -->
    <BaseDialog :show="showUpgradeNudge" title="先对话 1 次可升级 2 格金奖" width="narrow" :z-index="70" @close="showUpgradeNudge = false">
      <div class="space-y-4 text-sm text-gray-600 dark:text-gray-300">
        <p>你今天还没有通过 Loomex Agent 完成 1 次对话，当前处于基础盘面。先发 1 句对话就能立刻把 2 个小奖格升级为金奖格，且对今天所有抽奖次数生效。</p>
        <div class="flex items-center justify-end gap-2">
          <button type="button" class="btn btn-secondary" @click="showUpgradeNudge = false">先去对话升级</button>
          <button type="button" class="btn btn-primary" @click="confirmDirectSpin">直接抽奖</button>
        </div>
      </div>
    </BaseDialog>

    <!-- Celebratory Win & Extra-Spin Dialog -->
    <BaseDialog :show="!!winResult" title="恭喜中奖" width="narrow" :z-index="75" @close="winResult = null">
      <div v-if="winResult" class="space-y-4 py-2 text-center">
        <div class="inline-flex items-center gap-1.5 rounded-full border border-amber-400/50 bg-amber-500/15 px-3 py-1 text-xs font-bold text-amber-700 dark:text-amber-300">
          <span>🎉</span>
          <span>{{ winHeadline }}</span>
        </div>

        <div class="py-1">
          <div v-if="winResult.spin?.prize_type === 'makeup_card'" class="font-mono text-3xl font-extrabold text-blue-600 dark:text-blue-400">
            补签卡 +1 张
          </div>
          <div v-else class="font-mono text-4xl font-extrabold tracking-tight text-emerald-600 dark:text-emerald-400">
            +${{ formatMoney(winResult.spin?.reward_amount ?? winResult.reward_amount) }}
          </div>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ winResult.spin?.prize_type === 'makeup_card' ? '已放入补签卡包（30 天有效）' : '已实时入账至签到福利余额' }}
          </p>
        </div>

        <div class="grid grid-cols-2 gap-2 rounded-xl border border-gray-200/80 bg-gray-50 p-2.5 text-xs dark:border-dark-600 dark:bg-dark-800">
          <div>
            <div class="text-gray-400">当前连签</div>
            <div class="mt-0.5 font-mono font-bold text-gray-900 dark:text-white">{{ streak?.current_streak ?? winResult.streak_days ?? 1 }} 天</div>
          </div>
          <div>
            <div class="text-gray-400">今日累计收益</div>
            <div
              class="mt-0.5 font-mono font-bold"
              :class="winResult.reward_amount < 0 ? 'text-rose-600 dark:text-rose-400' : 'text-emerald-600 dark:text-emerald-400'"
            >
              {{ winResult.reward_amount < 0 ? `-$${formatMoney(Math.abs(winResult.reward_amount))}` : `+$${formatMoney(winResult.reward_amount)}` }}
            </div>
          </div>
        </div>

        <div
          v-if="(winResult.remaining_invite_spins ?? wheel.remaining_invite_spins) > 0"
          class="rounded-xl border border-amber-400/50 bg-amber-500/12 px-3 py-2 text-xs font-semibold text-amber-800 dark:text-amber-200"
        >
          🎁 你还有 {{ winResult.remaining_invite_spins ?? wheel.remaining_invite_spins }} 次「邀请好友赠送」抽奖机会（当日有效）
        </div>

        <div
          v-if="canChallengeBonusFromWin"
          class="rounded-xl border border-amber-400/50 bg-gradient-to-r from-amber-500/12 via-orange-500/8 to-rose-500/10 px-3 py-2.5 text-left text-xs"
        >
          <div class="flex items-center justify-between gap-2 font-bold text-amber-800 dark:text-amber-200">
            <span>🔥 幸运翻倍挑战（今日 1 次）</span>
            <span class="rounded-full bg-amber-500/20 px-2 py-0.5 font-mono text-[10px]">胜率 {{ bonusSuccessRate ?? 50 }}%</span>
          </div>
          <div class="mt-1 flex flex-wrap items-center justify-between gap-1 text-[11px] text-gray-600 dark:text-gray-300">
            <span>
              赢了净赚 <strong class="font-mono text-emerald-600 dark:text-emerald-400">+${{ formatMoney(winBonusBaseAmount * 2) }}</strong>
            </span>
            <span>
              输了净亏 <strong class="font-mono text-rose-600 dark:text-rose-400">-${{ formatMoney(winBonusBaseAmount) }}</strong>
            </span>
          </div>
        </div>

        <div class="flex flex-wrap items-center justify-center gap-2 pt-1">
          <button
            v-if="canChallengeBonusFromWin"
            type="button"
            :disabled="bonusSubmitting"
            class="rounded-xl bg-gradient-to-r from-amber-500 via-orange-500 to-rose-500 px-4 py-2.5 text-xs font-extrabold text-white shadow-md transition hover:brightness-105 disabled:opacity-50"
            @click="handleChallengeBonusFromWin"
          >
            🔥 挑战翻倍（赢 2× / 输 −1×）
          </button>
          <button
            v-if="(winResult.remaining_spins ?? wheel.remaining_spins) > 0"
            type="button"
            class="rounded-xl bg-gradient-to-r from-emerald-500 to-amber-500 px-5 py-2.5 text-xs font-extrabold text-white shadow-md transition hover:brightness-105"
            @click="handleSpinAgain"
          >
            立即再抽 1 次（余 {{ winResult.remaining_spins ?? wheel.remaining_spins }} 次）
          </button>
          <button
            type="button"
            class="btn btn-secondary text-xs"
            @click="winResult = null"
          >
            见好就收
          </button>
        </div>
      </div>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import type { CheckinRecord, CheckinStreakState, CheckinWheelSlot, CheckinWheelState } from '@/api/checkin'
import { formatWalletAmount } from '@/utils/walletDisplay'

const props = defineProps<{
  wheel: CheckinWheelState
  streak?: CheckinStreakState | null
  busy: boolean
  useCritCard: boolean
  bonusEnabled?: boolean
  bonusAvailable?: boolean
  bonusSuccessRate?: number
  bonusSubmitting?: boolean
  noBonusStreakDays?: number
  noBonusPenaltyDays?: number
  noBonusConsolationRate?: number
  noBonusPenaltyActive?: boolean
}>()

const emit = defineEmits<{
  'update:useCritCard': [value: boolean]
  'request-spin': []
  'request-bonus': []
  'go-invite': []
}>()

const rotation = ref(0)
const spinning = ref(false)
const showUpgradeNudge = ref(false)
const winResult = ref<CheckinRecord | null>(null)
let spinTimer: number | undefined

const critPreviewActive = computed(
  () => props.useCritCard && !props.wheel.next_spin_is_double_day && props.wheel.available_crit_cards > 0
)

const spinDisabled = computed(
  () => props.busy || spinning.value || props.wheel.remaining_spins <= 0
)

const displaySlots = computed(() => {
  const mult = critPreviewActive.value ? (props.wheel.next_crit_card?.reward_multiplier ?? 1.5) : 1
  return props.wheel.slots.map((s) => {
    if (s.prize_type === 'amount' && mult > 1) {
      const scaled = Math.round(s.amount * mult * 100) / 100
      return { ...s, displayLabel: `$${scaled >= 0.1 ? scaled.toFixed(2) : scaled}` }
    }
    return { ...s, displayLabel: s.label }
  })
})

const wheelTransformStyle = computed(() => ({
  transform: `rotate(${rotation.value}deg)`,
  transition: spinning.value ? 'transform 4.1s cubic-bezier(0.14, 0.86, 0.22, 1)' : 'none'
}))

const winHeadline = computed(() => {
  const sp = winResult.value?.spin
  if (!sp) return '签到成功'
  if (sp.streak_double_applied) return '连签第 7 天 · 2× 超级金盘生效'
  if (sp.prize_type === 'double_crit') return `命中 2× 暴击大奖（${sp.multiplier}×）`
  if (sp.source === 'invite_bonus') return '邀请好友加赠抽奖命中！'
  if (sp.upgrade_level > 0) return '幸运中奖 · 金盘加成已生效'
  return '每日签到抽奖中奖'
})

function formatMoney(v?: number | null): string {
  return formatWalletAmount(v ?? 0)
}

function polarToCartesian(cx: number, cy: number, r: number, angleDeg: number) {
  const rad = ((angleDeg - 90) * Math.PI) / 180
  return { x: cx + r * Math.cos(rad), y: cy + r * Math.sin(rad) }
}

function sectorPath(idx: number): string {
  const start = idx * 45
  const end = start + 45
  const p1 = polarToCartesian(160, 160, 148, start)
  const p2 = polarToCartesian(160, 160, 148, end)
  return `M 160 160 L ${p1.x.toFixed(2)} ${p1.y.toFixed(2)} A 148 148 0 0 1 ${p2.x.toFixed(2)} ${p2.y.toFixed(2)} Z`
}

function labelTransform(idx: number): string {
  const mid = idx * 45 + 22.5
  const p = polarToCartesian(160, 160, 102, mid)
  return `translate(${p.x.toFixed(2)}, ${p.y.toFixed(2)}) rotate(${mid})`
}

function rimDot(idx: number) {
  return polarToCartesian(160, 160, 154, idx * 22.5)
}

function sectorFill(slot: CheckinWheelSlot, idx: number): string {
  if (slot.tier === 'jackpot') return 'url(#web-seg-jackpot)'
  if (slot.tier === 'crit') return 'url(#web-seg-crit)'
  if (slot.tier === 'makeup') return 'url(#web-seg-makeup)'
  if (slot.upgraded || slot.tier === 'gold' || critPreviewActive.value || props.wheel.next_spin_is_double_day) {
    return 'url(#web-seg-gold)'
  }
  return idx % 2 === 0 ? 'url(#web-seg-normal-a)' : 'url(#web-seg-normal-b)'
}

function handleSpinPress() {
  if (spinDisabled.value) return
  if (props.wheel.remaining_base_spins > 0 && !props.wheel.task1_done && !props.wheel.next_spin_is_double_day) {
    showUpgradeNudge.value = true
    return
  }
  emit('request-spin')
}

function confirmDirectSpin() {
  showUpgradeNudge.value = false
  emit('request-spin')
}

const winBonusBaseAmount = computed(() => {
  if (!winResult.value) return 0
  return winResult.value.base_reward_amount || winResult.value.reward_amount || 0
})

const canChallengeBonusFromWin = computed(() => {
  if (!props.bonusEnabled || !winResult.value) return false
  const status = winResult.value.bonus_status
  if (status && status !== 'none') return false
  return winBonusBaseAmount.value > 0
})

function handleChallengeBonusFromWin() {
  winResult.value = null
  emit('request-bonus')
}

function handleSpinAgain() {
  winResult.value = null
  emit('request-spin')
}

function playSpinAnimation(record: CheckinRecord, onDone?: () => void) {
  const slotIdx = record.spin?.slot_index ?? record.selected_slot ?? 0
  const jitter = (Math.random() - 0.5) * 16
  const targetMod = (((360 - (slotIdx * 45 + 22.5) + jitter) % 360) + 360) % 360
  const currentMod = ((rotation.value % 360) + 360) % 360
  let delta = targetMod - currentMod
  if (delta <= 0) delta += 360
  spinning.value = true
  rotation.value = rotation.value + 5 * 360 + delta
  if (spinTimer !== undefined) window.clearTimeout(spinTimer)
  spinTimer = window.setTimeout(() => {
    spinTimer = undefined
    spinning.value = false
    winResult.value = record
    onDone?.()
  }, 4200)
}

onBeforeUnmount(() => {
  if (spinTimer !== undefined) window.clearTimeout(spinTimer)
})

defineExpose({ playSpinAnimation, isSpinning: spinning })
</script>
