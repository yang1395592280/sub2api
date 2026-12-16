<template>
  <AppLayout>
    <div class="space-y-6">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 class="text-2xl font-bold">Loomex Agent 运营中心</h1>
          <p class="mt-1 text-sm text-gray-500">实时在线设备监控、客户端专属折扣、邀请送福利配置与用户意见反馈管理</p>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button
            class="btn"
            :class="activeTab === 'online' ? 'btn-primary' : 'btn-secondary'"
            @click="activeTab = 'online'"
          >
            在线与活动配置
          </button>
          <button
            class="btn"
            :class="activeTab === 'analytics' ? 'btn-primary' : 'btn-secondary'"
            @click="switchToAnalytics"
          >
            App 使用统计
          </button>
          <button
            class="btn"
            :class="activeTab === 'feedback' ? 'btn-primary' : 'btn-secondary'"
            @click="switchToFeedback"
          >
            意见反馈 ({{ feedbackTotal }})
          </button>
          <button
            class="btn"
            :class="activeTab === 'plugins' ? 'btn-primary' : 'btn-secondary'"
            @click="switchToPlugins"
          >
            社区插件市场 ({{ communityPluginTotal }})
          </button>
          <button class="btn btn-secondary" :disabled="busy" @click="refreshAll">
            刷新
          </button>
        </div>
      </div>

      <!-- Tab 1: Online Stats & Discount Settings -->
      <template v-if="activeTab === 'online'">
        <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <div class="card p-5">
            <div class="text-xs text-gray-500">当前在线用户数</div>
            <div class="mt-2 text-3xl font-bold text-emerald-600">{{ stats?.online_users ?? 0 }}</div>
          </div>
          <div class="card p-5">
            <div class="text-xs text-gray-500">当前在线设备数</div>
            <div class="mt-2 text-3xl font-bold">{{ stats?.online_devices ?? 0 }}</div>
          </div>
          <div class="card p-5">
            <div class="text-xs text-gray-500">Agent 余额折扣活动</div>
            <div class="mt-2 flex items-baseline gap-2">
              <span class="text-2xl font-bold" :class="settings.discount_enabled ? 'text-primary-600' : 'text-gray-400'">
                {{ settings.discount_enabled ? `${(settings.discount_multiplier * 10).toFixed(1)} 折` : '已关闭' }}
              </span>
              <span class="text-xs text-gray-500">
                倍率 {{ settings.discount_multiplier }}
                <template v-if="settings.min_discount_version"> · ≥ v{{ settings.min_discount_version }}</template>
              </span>
            </div>
          </div>
          <div class="card p-5">
            <div class="text-xs text-gray-500">单账号并发设备上限</div>
            <div class="mt-2 text-3xl font-bold">{{ settings.max_devices_per_user }}</div>
          </div>
        </div>

        <div class="grid gap-4 lg:grid-cols-2">
          <section class="card space-y-3 p-5">
            <h2 class="font-semibold">系统平台分布</h2>
            <div v-if="platformEntries.length === 0" class="text-sm text-gray-400">暂无在线设备</div>
            <div v-else class="flex flex-wrap gap-2">
              <span
                v-for="[os, count] in platformEntries"
                :key="os"
                class="rounded-full bg-gray-100 px-3 py-1 text-xs font-medium dark:bg-dark-700"
              >
                {{ os }}：{{ count }}
              </span>
            </div>
          </section>
          <section class="card space-y-3 p-5">
            <h2 class="font-semibold">客户端版本分布</h2>
            <div v-if="versionEntries.length === 0" class="text-sm text-gray-400">暂无在线设备</div>
            <div v-else class="flex flex-wrap gap-2">
              <span
                v-for="[ver, count] in versionEntries"
                :key="ver"
                class="rounded-full bg-gray-100 px-3 py-1 text-xs font-medium dark:bg-dark-700"
              >
                v{{ ver }}：{{ count }}
              </span>
            </div>
          </section>
        </div>

        <form class="card space-y-4 p-5" @submit.prevent="saveSettings">
          <div class="flex items-center justify-between">
            <h2 class="font-semibold">Agent 专属折扣与防作弊设置</h2>
            <span class="text-xs text-gray-500">仅对余额按量扣费生效，订阅额度不打折</span>
          </div>
          <label class="flex items-center gap-2 text-sm">
            <input v-model="settings.discount_enabled" type="checkbox" />
            开启官方 Loomex Agent 余额扣费专属折扣（需通过客户端设备心跳与 HMAC 签名校验）
          </label>
          <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            <label class="block text-sm">
              折扣倍率（0.1 ~ 1.0，0.8 即 8 折）
              <input
                v-model.number="settings.discount_multiplier"
                class="input mt-1"
                type="number"
                min="0.1"
                max="1"
                step="0.05"
                required
              />
            </label>
            <label class="block text-sm">
              最低折扣版本号（留空不限）
              <input
                v-model.trim="settings.min_discount_version"
                class="input mt-1"
                type="text"
                placeholder="如 0.1.15，留空不限制"
              />
              <span class="mt-1 block text-xs text-gray-400">低于该版本的客户端仍可正常使用，但按原价计费</span>
            </label>
            <label class="block text-sm">
              单账号同时在线设备上限
              <input
                v-model.number="settings.max_devices_per_user"
                class="input mt-1"
                type="number"
                min="1"
                max="50"
                step="1"
                required
              />
            </label>
            <label class="block text-sm">
              在线心跳超时时间（秒）
              <input
                v-model.number="settings.online_ttl_seconds"
                class="input mt-1"
                type="number"
                min="30"
                max="600"
                step="10"
                required
              />
            </label>
          </div>
          <div class="flex items-center gap-3">
            <button class="btn btn-primary" :disabled="savingSettings">
              {{ savingSettings ? '保存中...' : '保存配置' }}
            </button>
            <span v-if="saveMessage" class="text-xs text-emerald-600">{{ saveMessage }}</span>
            <span v-if="saveError" class="text-xs text-red-500">{{ saveError }}</span>
          </div>
        </form>

        <form class="card space-y-4 p-5" @submit.prevent="saveInviteConfig">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-2">
              <h2 class="font-semibold">邀请送福利余额设置</h2>
              <span
                class="rounded-full px-2 py-0.5 text-xs font-medium"
                :class="
                  inviteConfig.enabled
                    ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
                    : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
                "
              >
                {{
                  inviteConfig.enabled
                    ? inviteConfig.reward_mode === 'crit_card'
                      ? `已开启 · 每次送 +1 次当天抽奖 + ${inviteConfig.crit_card_count} 张暴击卡${inviteConfig.makeup_card_count > 0 ? ` + ${inviteConfig.makeup_card_count} 张补签卡` : ''}`
                      : `已开启 · 每次 $${Number((inviteConfig.reward_amount || 0).toFixed(2))}`
                    : '已关闭'
                }}
              </span>
            </div>
            <span class="text-xs text-gray-500">
              {{
                inviteConfig.reward_mode === 'crit_card'
                  ? '好友首次下载并完成对话激活客户端后，邀请人当日大转盘自动 +1 次抽奖机会（当日 23:59 前有效），并同步发放签到暴击卡（勾选使用触发盘面金额翻倍）与补签卡'
                  : '好友首次下载并使用客户端后，发放至邀请人福利余额（gift_balance）'
              }}
            </span>
          </div>
          <div class="flex flex-wrap items-center justify-between gap-3">
            <label class="flex items-center gap-2 text-sm">
              <input v-model="inviteConfig.enabled" type="checkbox" />
              开启邀请好友使用 Loomex Agent 奖励活动（关闭后客户端将自动隐藏邀请奖励入口并停止发放）
            </label>
            <div class="flex items-center gap-2 text-sm">
              <span class="text-gray-500">奖励模式：</span>
              <select v-model="inviteConfig.reward_mode" class="input !w-auto !py-1.5 text-sm">
                <option value="crit_card">大转盘抽奖 + 暴击卡/补签卡（推荐）</option>
                <option value="welfare">福利余额（旧版）</option>
              </select>
            </div>
          </div>
          <div v-if="inviteConfig.reward_mode === 'crit_card'" class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            <label class="block text-sm">
              每次发放暴击卡（张）
              <input
                v-model.number="inviteConfig.crit_card_count"
                class="input mt-1"
                type="number"
                min="1"
                max="10"
                step="1"
                required
              />
              <span class="mt-1 block text-xs text-gray-400">每次有效邀请发放张数（1 ~ 10）</span>
            </label>
            <label class="block text-sm">
              暴击卡有效期（天）
              <input
                v-model.number="inviteConfig.crit_card_ttl_days"
                class="input mt-1"
                type="number"
                min="1"
                max="90"
                step="1"
                required
              />
              <span class="mt-1 block text-xs text-gray-400">超时自动过期，建议 7 ~ 14 天</span>
            </label>
            <label class="block text-sm">
              单张概率加成（%）
              <input
                v-model.number="inviteConfig.crit_card_prob_boost"
                class="input mt-1"
                type="number"
                min="5"
                max="100"
                step="5"
                required
              />
              <span class="mt-1 block text-xs text-gray-400">仅旧版四格翻牌生效（大转盘模式已 100% 中奖）</span>
            </label>
            <label class="block text-sm">
              中奖暴击倍率（×）
              <input
                v-model.number="inviteConfig.crit_card_multiplier"
                class="input mt-1"
                type="number"
                min="1"
                max="5"
                step="0.1"
                required
              />
              <span class="mt-1 block text-xs text-gray-400">大转盘勾选暴击卡时本次盘面金额翻倍倍率（默认 1.5×）</span>
            </label>
            <label class="block text-sm">
              每次发放补签卡（张）
              <input
                v-model.number="inviteConfig.makeup_card_count"
                class="input mt-1"
                type="number"
                min="0"
                max="10"
                step="1"
                required
              />
              <span class="mt-1 block text-xs text-gray-400">每次有效邀请同步发放补签卡张数（0 ~ 10）</span>
            </label>
            <label class="block text-sm">
              补签卡有效期（天）
              <input
                v-model.number="inviteConfig.makeup_card_ttl_days"
                class="input mt-1"
                type="number"
                min="1"
                max="180"
                step="1"
                required
              />
              <span class="mt-1 block text-xs text-gray-400">邀请所赠补签卡超时自动过期（默认 30 天）</span>
            </label>
          </div>
          <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            <label v-if="inviteConfig.reward_mode === 'welfare'" class="block text-sm">
              单次邀请奖励额度（USD）
              <input
                v-model.number="inviteConfig.reward_amount"
                class="input mt-1"
                type="number"
                min="0.01"
                max="500"
                step="0.01"
                required
              />
              <span class="mt-1 block text-xs text-gray-400">支持小数，范围 0.01 ~ 500</span>
            </label>
            <label class="block text-sm">
              单人每日奖励上限（次）
              <input
                v-model.number="inviteConfig.daily_cap"
                class="input mt-1"
                type="number"
                min="1"
                max="50"
                step="1"
                required
              />
              <span class="mt-1 block text-xs text-gray-400">每个邀请人每日最多领取次数（默认 5，同时决定当日大转盘邀新加抽的实际生效上限）</span>
            </label>
            <label class="block text-sm">
              邀请人最低消费门槛（USD）
              <input
                v-model.number="inviteConfig.inviter_min_usage"
                class="input mt-1"
                type="number"
                min="0"
                max="10000"
                step="0.5"
                required
              />
              <span class="mt-1 block text-xs text-gray-400">需累计消费满该额度或有充值记录，0 不限</span>
            </label>
            <label class="block text-sm">
              好友最低真实对话次数
              <input
                v-model.number="inviteConfig.invitee_min_requests"
                class="input mt-1"
                type="number"
                min="1"
                max="50"
                step="1"
                required
              />
              <span class="mt-1 block text-xs text-gray-400">被邀请人完成该次数客户端对话后触发发奖</span>
            </label>
          </div>
          <div class="flex items-center gap-3">
            <button class="btn btn-primary" :disabled="savingInviteConfig">
              {{ savingInviteConfig ? '保存中...' : '保存邀请配置' }}
            </button>
            <span v-if="inviteSaveMessage" class="text-xs text-emerald-600">{{ inviteSaveMessage }}</span>
            <span v-if="inviteSaveError" class="text-xs text-red-500">{{ inviteSaveError }}</span>
          </div>
        </form>

        <section class="card space-y-4 p-5">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <div class="flex flex-wrap items-center gap-2">
              <h2 class="font-semibold">当前在线设备列表</h2>
              <span
                v-if="stats && stats.online_devices > 0"
                class="rounded-full bg-gray-100 px-2.5 py-0.5 text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300"
              >
                {{ stats.online_users }} 个账号 · {{ stats.online_devices }} 台设备
              </span>
              <span
                v-if="multiDeviceUserCount > 0"
                class="rounded-full bg-blue-100 px-2.5 py-0.5 text-xs font-medium text-blue-700 dark:bg-blue-900/40 dark:text-blue-300"
              >
                {{ multiDeviceUserCount }} 个账号多设备在线
              </span>
            </div>
            <label class="flex items-center gap-2 text-xs text-gray-500">
              <span>排序方式</span>
              <select v-model="deviceSortMode" class="input !w-auto !py-1 text-xs">
                <option value="user_devices_desc">多设备优先（按账号稳定归组）</option>
                <option value="user_id_asc">按用户 ID（稳定）</option>
                <option value="version_desc">按客户端版本（降序）</option>
                <option value="last_seen_desc">按最近心跳</option>
              </select>
            </label>
          </div>
          <div class="overflow-x-auto">
            <table class="w-full text-left text-sm">
              <thead>
                <tr class="text-xs text-gray-500">
                  <th class="p-2">用户</th>
                  <th class="p-2">设备名 / ID</th>
                  <th class="p-2">系统 / 架构</th>
                  <th class="p-2">版本</th>
                  <th class="p-2">IP</th>
                  <th class="p-2">最近心跳</th>
                </tr>
              </thead>
              <tbody>
                <tr v-if="sortedOnlineDevices.length === 0">
                  <td colspan="6" class="p-6 text-center text-gray-400">当前无在线 Loomex Agent 设备</td>
                </tr>
                <tr
                  v-for="(d, idx) in sortedOnlineDevices"
                  :key="`${d.user_id}:${d.device_id}`"
                  class="border-t dark:border-dark-600"
                  :class="
                    idx > 0 && sortedOnlineDevices[idx - 1].user_id === d.user_id
                      ? 'bg-gray-50/60 dark:bg-dark-700/30'
                      : ''
                  "
                >
                  <td class="p-2">
                    <div class="flex flex-wrap items-center gap-1.5">
                      <span class="font-medium">{{ d.user_email || `User #${d.user_id}` }}</span>
                      <span
                        class="rounded-full px-2 py-0.5 text-[11px] font-medium"
                        :class="
                          getUserOnlineCount(d) > 1
                            ? 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300'
                            : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
                        "
                        :title="`该账号当前共有 ${getUserOnlineCount(d)} 台设备在线`"
                      >
                        {{ getUserOnlineCount(d) }} 台在线
                      </span>
                    </div>
                    <div class="text-xs text-gray-400">ID: {{ d.user_id }}</div>
                  </td>
                  <td class="p-2">
                    <div>{{ d.device_name || '-' }}</div>
                    <div class="font-mono text-xs text-gray-400">{{ d.device_id }}</div>
                  </td>
                  <td class="p-2">{{ d.os }} / {{ d.arch }}</td>
                  <td class="p-2">{{ d.app_version || '-' }}</td>
                  <td class="p-2 font-mono text-xs">{{ d.ip || '-' }}</td>
                  <td class="p-2 text-xs text-gray-500">{{ formatTime(d.last_seen_at) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </template>

      <!-- Tab 2: App Usage Analytics -->
      <template v-else-if="activeTab === 'analytics'">
        <div class="card flex flex-wrap items-center justify-between gap-3 p-4">
          <div>
            <div class="text-sm font-semibold">Loomex Agent 渠道使用与 8 折补贴统计</div>
            <div class="mt-0.5 text-xs text-gray-500">
              统计范围：{{ analytics?.summary.start_date || '-' }} ~ {{ analytics?.summary.end_date || '-' }}（基于 usage_logs 与 agent_devices 聚合）
            </div>
          </div>
          <div class="flex items-center gap-1.5">
            <button
              v-for="d in [7, 14, 30, 90]"
              :key="d"
              type="button"
              class="rounded-lg px-3 py-1.5 text-xs font-medium transition-colors"
              :class="
                analyticsDays === d
                  ? 'bg-primary-600 text-white'
                  : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-300 dark:hover:bg-dark-600'
              "
              @click="changeAnalyticsDays(d)"
            >
              近 {{ d }} 天
            </button>
          </div>
        </div>

        <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <div class="card p-5">
            <div class="text-xs text-gray-500">期间 App 活跃用户 / 活跃设备</div>
            <div class="mt-2 flex items-baseline gap-2">
              <span class="text-3xl font-bold text-emerald-600">{{ analytics?.summary.active_users ?? 0 }}</span>
              <span class="text-xs text-gray-400">人 · {{ analytics?.summary.registered_devices ?? 0 }} 台设备</span>
            </div>
          </div>
          <div class="card p-5">
            <div class="text-xs text-gray-500">App 总请求数（全站占比）</div>
            <div class="mt-2 flex items-baseline gap-2">
              <span class="text-3xl font-bold">{{ (analytics?.summary.app_requests ?? 0).toLocaleString() }}</span>
              <span class="text-xs font-medium text-indigo-600 dark:text-indigo-400">
                {{ (analytics?.summary.app_request_share_pct ?? 0).toFixed(1) }}%
              </span>
            </div>
            <div class="mt-1 text-xs text-gray-400">
              Token：{{ formatCompactTokens(analytics?.summary.app_tokens ?? 0) }}
            </div>
          </div>
          <div class="card p-5">
            <div class="text-xs text-gray-500">App 实际消费（占全站消耗）</div>
            <div class="mt-2 flex items-baseline gap-2">
              <span class="text-3xl font-bold text-primary-600">${{ (analytics?.summary.app_actual_cost ?? 0).toFixed(4) }}</span>
              <span class="text-xs font-medium text-primary-600">
                {{ (analytics?.summary.app_cost_share_pct ?? 0).toFixed(1) }}%
              </span>
            </div>
            <div class="mt-1 text-xs text-gray-400">
              全站同期：${{ (analytics?.summary.site_total_actual_cost ?? 0).toFixed(4) }}
            </div>
          </div>
          <div class="card p-5">
            <div class="text-xs text-gray-500">Loomex 8折累计补贴（用户立省）</div>
            <div class="mt-2 text-3xl font-bold text-amber-600 dark:text-amber-400">
              ${{ (analytics?.summary.app_discount_saved ?? 0).toFixed(4) }}
            </div>
            <div class="mt-1 text-xs text-gray-400">
              标准价：${{ (analytics?.summary.app_standard_cost ?? 0).toFixed(4) }}
            </div>
          </div>
        </div>

        <section class="card space-y-3 p-5">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2 class="font-semibold">App 每日消耗与活跃趋势</h2>
              <p class="text-xs text-gray-500">浅灰条为全站当日消费，蓝紫条为 Loomex Agent 消费，顶部数字为当日 App 活跃用户数</p>
            </div>
            <span v-if="hoveredDay" class="rounded-lg bg-gray-100 px-2.5 py-1 font-mono text-xs dark:bg-dark-700">
              {{ hoveredDay.date }} · DAU {{ hoveredDay.active_users }} · App ${{ hoveredDay.app_actual_cost.toFixed(4) }} ({{ hoveredDay.app_cost_share_pct.toFixed(1) }}%) · 立省 ${{ hoveredDay.discount_saved.toFixed(4) }}
            </span>
          </div>
          <div v-if="analyticsLoading" class="py-10 text-center text-sm text-gray-400">正在加载 App 使用统计...</div>
          <div v-else-if="!analytics || analytics.daily.length === 0" class="py-10 text-center text-sm text-gray-400">
            选定时间范围内暂无消费记录
          </div>
          <div v-else class="overflow-x-auto pb-2">
            <div class="flex min-w-[520px] items-end gap-2 pt-6" style="height: 210px">
              <div
                v-for="pt in analytics.daily"
                :key="pt.date"
                class="group flex flex-1 flex-col items-center gap-1"
                @mouseenter="hoveredDay = pt"
              >
                <span class="font-mono text-[10px] text-gray-400">{{ pt.active_users }}</span>
                <div class="relative flex w-full max-w-[34px] items-end justify-center rounded-t-md bg-gray-200/80 dark:bg-dark-700" :style="{ height: `${Math.max(6, Math.round((pt.site_actual_cost / maxDailySiteCost) * 140))}px` }">
                  <div
                    class="w-full rounded-t-md bg-indigo-500 transition-all group-hover:bg-indigo-600"
                    :style="{ height: `${Math.max(pt.app_actual_cost > 0 ? 4 : 0, Math.round((pt.app_actual_cost / maxDailySiteCost) * 140))}px` }"
                  />
                </div>
                <span class="font-mono text-[10px] text-gray-500">{{ pt.date.slice(5) }}</span>
              </div>
            </div>
          </div>
        </section>

        <div class="grid gap-4 lg:grid-cols-2">
          <section class="card space-y-3 p-5">
            <h2 class="font-semibold">App 热门模型 Top 10</h2>
            <div class="overflow-x-auto">
              <table class="w-full text-left text-xs">
                <thead>
                  <tr class="text-gray-500">
                    <th class="p-2">模型</th>
                    <th class="p-2 text-right">用户数</th>
                    <th class="p-2 text-right">请求数</th>
                    <th class="p-2 text-right">Token</th>
                    <th class="p-2 text-right">实际消费</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-if="!analytics || analytics.top_models.length === 0">
                    <td colspan="5" class="p-6 text-center text-gray-400">暂无数据</td>
                  </tr>
                  <tr v-for="m in analytics?.top_models || []" :key="m.model" class="border-t dark:border-dark-600">
                    <td class="p-2 font-mono font-medium">{{ m.model }}</td>
                    <td class="p-2 text-right font-mono">{{ m.users }}</td>
                    <td class="p-2 text-right font-mono">{{ m.requests.toLocaleString() }}</td>
                    <td class="p-2 text-right font-mono">{{ formatCompactTokens(m.total_tokens) }}</td>
                    <td class="p-2 text-right font-mono font-semibold text-emerald-600 dark:text-emerald-400">${{ m.actual_cost.toFixed(4) }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>

          <section class="card space-y-3 p-5">
            <h2 class="font-semibold">App 用户消费排行 Top 10</h2>
            <div class="overflow-x-auto">
              <table class="w-full text-left text-xs">
                <thead>
                  <tr class="text-gray-500">
                    <th class="p-2">用户</th>
                    <th class="p-2 text-right">请求数</th>
                    <th class="p-2 text-right">Token</th>
                    <th class="p-2 text-right">实际消费</th>
                    <th class="p-2 text-right">8折立省</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-if="!analytics || analytics.top_users.length === 0">
                    <td colspan="5" class="p-6 text-center text-gray-400">暂无数据</td>
                  </tr>
                  <tr v-for="u in analytics?.top_users || []" :key="u.user_id" class="border-t dark:border-dark-600">
                    <td class="p-2">
                      <div class="font-medium">{{ u.email || u.username || `User #${u.user_id}` }}</div>
                      <div class="text-[11px] text-gray-400">ID: {{ u.user_id }}</div>
                    </td>
                    <td class="p-2 text-right font-mono">{{ u.requests.toLocaleString() }}</td>
                    <td class="p-2 text-right font-mono">{{ formatCompactTokens(u.total_tokens) }}</td>
                    <td class="p-2 text-right font-mono font-semibold text-emerald-600 dark:text-emerald-400">${{ u.actual_cost.toFixed(4) }}</td>
                    <td class="p-2 text-right font-mono text-amber-600 dark:text-amber-400">${{ u.discount_saved.toFixed(4) }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>
        </div>
      </template>

      <!-- Tab 3: User Feedbacks -->
      <template v-else-if="activeTab === 'feedback'">
        <section class="card space-y-4 p-5">
          <div class="flex flex-wrap items-center gap-3">
            <select v-model="feedbackFilter.status" class="input w-36" @change="loadFeedbacks(1)">
              <option value="">全部状态</option>
              <option value="pending">待处理</option>
              <option value="reviewing">处理中</option>
              <option value="resolved">已解决</option>
              <option value="closed">已关闭</option>
            </select>
            <select v-model="feedbackFilter.category" class="input w-36" @change="loadFeedbacks(1)">
              <option value="">全部分类</option>
              <option value="bug">问题 Bug</option>
              <option value="suggestion">功能建议</option>
              <option value="billing">计费与优惠</option>
              <option value="other">其他</option>
            </select>
            <input
              v-model="feedbackFilter.keyword"
              class="input min-w-[220px] flex-1"
              placeholder="搜索反馈内容或用户邮箱..."
              @keyup.enter="loadFeedbacks(1)"
            />
            <button class="btn btn-primary" :disabled="busy" @click="loadFeedbacks(1)">查询</button>
          </div>

          <div class="space-y-3">
            <div v-if="feedbacks.length === 0" class="py-10 text-center text-sm text-gray-400">
              暂无符合条件的意见反馈
            </div>
            <div
              v-for="item in feedbacks"
              :key="item.id"
              class="rounded-xl border border-gray-200 p-4 dark:border-dark-600"
            >
              <div class="flex flex-wrap items-center justify-between gap-2">
                <div class="flex flex-wrap items-center gap-2 text-xs">
                  <span class="font-semibold text-gray-900 dark:text-white">
                    #{{ item.id }} · {{ item.user_email || item.username || `用户 ${item.user_id}` }}
                  </span>
                  <span class="rounded bg-gray-100 px-2 py-0.5 dark:bg-dark-700">{{ categoryLabel(item.category) }}</span>
                  <span class="rounded px-2 py-0.5 font-medium" :class="statusClass(item.status)">
                    {{ statusLabel(item.status) }}
                  </span>
                  <span v-if="item.app_version" class="text-gray-400">v{{ item.app_version }}</span>
                  <span v-if="item.os_info" class="text-gray-400">{{ item.os_info }}</span>
                </div>
                <div class="text-xs text-gray-400">{{ formatTime(item.created_at) }}</div>
              </div>

              <p class="mt-2 whitespace-pre-wrap text-sm text-gray-800 dark:text-gray-200">{{ item.content }}</p>

              <div v-if="item.images && item.images.length > 0" class="mt-3 flex flex-wrap gap-2">
                <button
                  v-for="(imgSrc, idx) in item.images"
                  :key="idx"
                  type="button"
                  class="h-20 w-24 overflow-hidden rounded-lg border border-gray-200 bg-gray-50 transition-transform hover:scale-105 dark:border-dark-600 dark:bg-dark-700"
                  title="点击查看大图"
                  @click="lightboxSrc = imgSrc"
                >
                  <img :src="imgSrc" :alt="`反馈截图 ${idx + 1}`" class="h-full w-full object-cover" />
                </button>
              </div>

              <div v-if="item.admin_reply && editingId !== item.id" class="mt-3 rounded-lg bg-emerald-50/70 p-3 text-xs text-emerald-900 dark:bg-emerald-900/20 dark:text-emerald-200">
                <div class="font-semibold">管理员回复（{{ formatTime(item.replied_at || item.updated_at) }}）：</div>
                <div class="mt-1 whitespace-pre-wrap">{{ item.admin_reply }}</div>
              </div>

              <div v-if="editingId === item.id" class="mt-3 space-y-2 border-t pt-3 dark:border-dark-600">
                <div class="flex items-center gap-3">
                  <label class="text-xs text-gray-500">处理状态</label>
                  <select v-model="replyForm.status" class="input w-36">
                    <option value="pending">待处理</option>
                    <option value="reviewing">处理中</option>
                    <option value="resolved">已解决</option>
                    <option value="closed">已关闭</option>
                  </select>
                </div>
                <textarea
                  v-model="replyForm.admin_reply"
                  class="input w-full"
                  rows="3"
                  placeholder="输入给用户的官方回复（用户在客户端可见）..."
                />
                <div class="flex items-center gap-2">
                  <button class="btn btn-primary" :disabled="savingReply" @click="submitReply(item.id)">
                    {{ savingReply ? '提交中...' : '保存回复' }}
                  </button>
                  <button class="btn btn-secondary" @click="editingId = null">取消</button>
                </div>
              </div>

              <div v-else class="mt-3 flex justify-end">
                <button class="btn btn-secondary text-xs" @click="openReply(item)">
                  {{ item.admin_reply ? '修改回复 / 状态' : '回复 / 处理' }}
                </button>
              </div>
            </div>
          </div>

          <div class="flex items-center justify-between pt-2 text-sm">
            <span class="text-xs text-gray-500">共 {{ feedbackTotal }} 条反馈</span>
            <div class="flex items-center gap-2">
              <button class="btn btn-secondary" :disabled="feedbackPage <= 1 || busy" @click="loadFeedbacks(feedbackPage - 1)">上一页</button>
              <span>{{ feedbackPage }} / {{ Math.max(1, Math.ceil(feedbackTotal / 20)) }}</span>
              <button class="btn btn-secondary" :disabled="feedbackPage * 20 >= feedbackTotal || busy" @click="loadFeedbacks(feedbackPage + 1)">下一页</button>
            </div>
          </div>
        </section>
      </template>

      <!-- Tab 4: Community Plugin Marketplace Moderation -->
      <template v-else-if="activeTab === 'plugins'">
        <section class="card space-y-4 p-5">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2 class="font-semibold">公共社区插件管理</h2>
              <p class="mt-0.5 text-xs text-gray-500">免审直发模式 · 支持查看用户举报、推荐置顶与一键下架违规插件</p>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <select v-model="pluginFilter.status" class="input w-32 text-xs" @change="loadCommunityPlugins(1)">
                <option value="">全部状态</option>
                <option value="published">已上架</option>
                <option value="unlisted">作者下架</option>
                <option value="banned">已封禁下架</option>
              </select>
              <select v-model="pluginFilter.sort" class="input w-32 text-xs" @change="loadCommunityPlugins(1)">
                <option value="latest">最新更新</option>
                <option value="popular">下载最多</option>
                <option value="reports">举报最多</option>
              </select>
              <input
                v-model.trim="pluginFilter.keyword"
                class="input w-48 text-xs"
                placeholder="搜名称 / slug / 作者"
                @keyup.enter="loadCommunityPlugins(1)"
              />
              <button class="btn btn-secondary text-xs" @click="loadCommunityPlugins(1)">筛选</button>
            </div>
          </div>

          <div v-if="communityPlugins.length === 0" class="py-10 text-center text-sm text-gray-400">
            暂无社区上传插件
          </div>

          <div v-else class="space-y-3">
            <div
              v-for="pl in communityPlugins"
              :key="pl.id"
              class="rounded-xl border border-gray-200 p-4 dark:border-dark-700"
            >
              <div class="flex flex-wrap items-start justify-between gap-3">
                <div class="min-w-0 flex-1 space-y-1">
                  <div class="flex flex-wrap items-center gap-2">
                    <span class="font-semibold">{{ pl.name }}</span>
                    <span class="rounded bg-gray-100 px-1.5 py-0.5 font-mono text-xs dark:bg-dark-700">
                      {{ pl.slug }} · v{{ pl.latest_version }}
                    </span>
                    <span class="rounded px-1.5 py-0.5 text-xs font-medium bg-indigo-100 text-indigo-700 dark:bg-indigo-900/40 dark:text-indigo-300">
                      {{ pl.tier }}
                    </span>
                    <span class="rounded px-1.5 py-0.5 text-xs bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                      {{ pl.source_kind === 'archive' ? '压缩包托管' : 'Git 仓库' }}
                    </span>
                    <span
                      class="rounded px-1.5 py-0.5 text-xs font-medium"
                      :class="
                        pl.status === 'published'
                          ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
                          : pl.status === 'banned'
                            ? 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300'
                            : 'bg-gray-200 text-gray-600 dark:bg-dark-600 dark:text-gray-300'
                      "
                    >
                      {{ pl.status === 'published' ? '已上架' : pl.status === 'banned' ? '已封禁' : '已下架' }}
                    </span>
                    <span v-if="pl.featured" class="rounded bg-amber-100 px-1.5 py-0.5 text-xs font-medium text-amber-700 dark:bg-amber-900/40 dark:text-amber-300">
                      精选置顶
                    </span>
                    <span v-if="pl.report_count > 0" class="rounded bg-red-100 px-1.5 py-0.5 text-xs font-medium text-red-700 dark:bg-red-900/40 dark:text-red-300">
                      被举报 {{ pl.report_count }} 次
                    </span>
                  </div>
                  <p class="text-xs text-gray-600 dark:text-gray-300">{{ pl.description || '无简介' }}</p>
                  <div class="flex flex-wrap items-center gap-3 text-xs text-gray-400">
                    <span>作者：{{ pl.author_name }} ({{ pl.author_email || '#' + pl.author_user_id }})</span>
                    <span>下载：{{ pl.downloads_count }}</span>
                    <span v-if="pl.source_kind === 'archive'">文件：{{ pl.file_count }} 个 · {{ (pl.archive_size_bytes / 1024).toFixed(1) }} KB</span>
                    <span v-else class="truncate max-w-xs">{{ pl.git_url }}</span>
                    <span>更新：{{ formatTime(pl.updated_at) }}</span>
                  </div>
                  <div v-if="pl.ban_reason" class="text-xs text-red-500">下架原因：{{ pl.ban_reason }}</div>
                </div>

                <div class="flex shrink-0 flex-wrap items-center gap-2">
                  <button
                    class="btn btn-secondary text-xs"
                    @click="togglePluginFeatured(pl)"
                  >
                    {{ pl.featured ? '取消精选' : '设为精选' }}
                  </button>
                  <button
                    v-if="pl.report_count > 0"
                    class="btn btn-secondary text-xs"
                    @click="togglePluginReports(pl.id)"
                  >
                    {{ expandedReportPluginId === pl.id ? '收起举报' : '查看举报' }}
                  </button>
                  <button
                    v-if="pl.status !== 'banned'"
                    class="rounded-lg bg-red-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-red-700"
                    @click="banPlugin(pl)"
                  >
                    一键下架
                  </button>
                  <button
                    v-else
                    class="btn btn-primary text-xs"
                    @click="restorePlugin(pl)"
                  >
                    恢复上架
                  </button>
                </div>
              </div>

              <div
                v-if="expandedReportPluginId === pl.id"
                class="mt-3 space-y-1.5 rounded-lg bg-red-50/70 p-3 text-xs dark:bg-red-950/30"
              >
                <div class="font-medium text-red-700 dark:text-red-300">用户举报记录：</div>
                <div v-if="(pluginReportsMap[pl.id] || []).length === 0" class="text-gray-400">加载中或暂无记录…</div>
                <div
                  v-for="rep in pluginReportsMap[pl.id] || []"
                  :key="rep.id"
                  class="flex items-start justify-between gap-2 border-t border-red-200/60 pt-1.5 dark:border-red-900/40"
                >
                  <span>{{ rep.reason }}</span>
                  <span class="shrink-0 text-gray-400">{{ rep.reporter_email || '#' + rep.reporter_user_id }} · {{ formatTime(rep.created_at) }}</span>
                </div>
              </div>
            </div>
          </div>
        </section>
      </template>
    </div>

    <!-- Feedback Image Lightbox -->
    <Teleport to="body">
      <div
        v-if="lightboxSrc"
        class="fixed inset-0 z-[9999] flex items-center justify-center bg-black/80 p-6 backdrop-blur-sm"
        @click="lightboxSrc = null"
      >
        <button
          type="button"
          class="absolute right-5 top-5 rounded-full bg-white/15 px-3 py-1.5 text-sm font-medium text-white hover:bg-white/25"
          @click="lightboxSrc = null"
        >
          关闭
        </button>
        <img
          :src="lightboxSrc"
          alt="反馈大图预览"
          class="max-h-[88vh] max-w-[92vw] rounded-xl border border-white/20 object-contain shadow-2xl"
          @click.stop
        />
      </div>
    </Teleport>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import {
  loomexAgentAPI,
  type CommunityPluginItem,
  type CommunityPluginReportItem,
  type LoomexAgentDailyTrendPoint,
  type LoomexAgentInviteConfig,
  type LoomexAgentOnlineDevice,
  type LoomexAgentOnlineStats,
  type LoomexAgentSettings,
  type LoomexAgentUsageAnalytics,
  type UserFeedbackItem
} from '@/api/loomexAgent'

const activeTab = ref<'online' | 'analytics' | 'feedback' | 'plugins'>('online')
const busy = ref(false)
const analytics = ref<LoomexAgentUsageAnalytics | null>(null)
const analyticsDays = ref(14)
const analyticsLoading = ref(false)
const hoveredDay = ref<LoomexAgentDailyTrendPoint | null>(null)
const savingSettings = ref(false)
const saveMessage = ref('')
const saveError = ref('')
const savingInviteConfig = ref(false)
const inviteSaveMessage = ref('')
const inviteSaveError = ref('')
const stats = ref<LoomexAgentOnlineStats | null>(null)
const deviceSortMode = ref<'user_devices_desc' | 'user_id_asc' | 'version_desc' | 'last_seen_desc'>('user_devices_desc')
const settings = reactive<LoomexAgentSettings>({
  discount_enabled: true,
  discount_multiplier: 0.8,
  max_devices_per_user: 5,
  online_ttl_seconds: 120,
  min_discount_version: ''
})
const inviteConfig = reactive<LoomexAgentInviteConfig>({
  enabled: true,
  reward_mode: 'crit_card',
  reward_amount: 0,
  crit_card_count: 1,
  crit_card_ttl_days: 14,
  crit_card_prob_boost: 25,
  crit_card_multiplier: 1.5,
  makeup_card_count: 1,
  makeup_card_ttl_days: 30,
  daily_cap: 5,
  inviter_min_usage: 1,
  invitee_min_requests: 1
})

const feedbacks = ref<UserFeedbackItem[]>([])
const feedbackTotal = ref(0)
const feedbackPage = ref(1)
const feedbackFilter = reactive({
  status: '',
  category: '',
  keyword: ''
})
const editingId = ref<number | null>(null)
const lightboxSrc = ref<string | null>(null)
const savingReply = ref(false)
const replyForm = reactive({
  status: 'resolved',
  admin_reply: ''
})

const communityPlugins = ref<CommunityPluginItem[]>([])
const communityPluginTotal = ref(0)
const pluginFilter = reactive({
  status: '',
  sort: 'latest',
  keyword: ''
})
const expandedReportPluginId = ref<number | null>(null)
const pluginReportsMap = reactive<Record<number, CommunityPluginReportItem[]>>({})

let pollTimer: number | null = null

const platformEntries = computed(() =>
  Object.entries(stats.value?.platform_breakdown || {}).sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
)
const versionEntries = computed(() =>
  Object.entries(stats.value?.version_breakdown || {}).sort((a, b) => compareSemver(a[0], b[0]))
)

const userOnlineCountMap = computed(() => {
  const counts: Record<number, number> = {}
  for (const d of stats.value?.devices || []) {
    counts[d.user_id] = (counts[d.user_id] || 0) + 1
  }
  return counts
})

const multiDeviceUserCount = computed(
  () => Object.values(userOnlineCountMap.value).filter((count) => count > 1).length
)

function getUserOnlineCount(device: LoomexAgentOnlineDevice): number {
  if (typeof device.user_online_count === 'number' && device.user_online_count > 0) {
    return device.user_online_count
  }
  return userOnlineCountMap.value[device.user_id] || 1
}

function compareSemver(a: string, b: string): number {
  const partsA = (a || '').replace(/^v/i, '').split('.').map((p) => parseInt(p, 10) || 0)
  const partsB = (b || '').replace(/^v/i, '').split('.').map((p) => parseInt(p, 10) || 0)
  const len = Math.max(partsA.length, partsB.length)
  for (let i = 0; i < len; i++) {
    const diff = (partsA[i] || 0) - (partsB[i] || 0)
    if (diff !== 0) return diff
  }
  return (a || '').localeCompare(b || '')
}

function compareDeviceIdentity(a: LoomexAgentOnlineDevice, b: LoomexAgentOnlineDevice): number {
  if (a.user_id !== b.user_id) return a.user_id - b.user_id
  const nameDiff = (a.device_name || '').trim().toLowerCase().localeCompare((b.device_name || '').trim().toLowerCase())
  if (nameDiff !== 0) return nameDiff
  return (a.device_id || '').localeCompare(b.device_id || '')
}

const sortedOnlineDevices = computed(() => {
  const list = [...(stats.value?.devices || [])]
  list.sort((a, b) => {
    if (deviceSortMode.value === 'user_devices_desc') {
      const countDiff = getUserOnlineCount(b) - getUserOnlineCount(a)
      if (countDiff !== 0) return countDiff
      return compareDeviceIdentity(a, b)
    }
    if (deviceSortMode.value === 'user_id_asc') {
      return compareDeviceIdentity(a, b)
    }
    if (deviceSortMode.value === 'version_desc') {
      const verDiff = compareSemver(b.app_version, a.app_version)
      if (verDiff !== 0) return verDiff
      return compareDeviceIdentity(a, b)
    }
    const timeA = Date.parse(a.last_seen_at || '') || 0
    const timeB = Date.parse(b.last_seen_at || '') || 0
    if (timeB !== timeA) return timeB - timeA
    return compareDeviceIdentity(a, b)
  })
  return list
})
const maxDailySiteCost = computed(() => {
  const list = analytics.value?.daily || []
  return Math.max(0.0001, ...list.map((d) => Math.max(d.site_actual_cost, d.app_actual_cost)))
})

function formatCompactTokens(n: number) {
  if (!n || n <= 0) return '0'
  if (n >= 1e9) return `${(n / 1e9).toFixed(2)}B`
  if (n >= 1e6) return `${(n / 1e6).toFixed(2)}M`
  if (n >= 1e3) return `${(n / 1e3).toFixed(1)}K`
  return String(n)
}

function formatTime(iso?: string | null) {
  if (!iso) return '-'
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString('zh-CN')
}

function categoryLabel(cat: string) {
  const map: Record<string, string> = {
    bug: '问题 Bug',
    suggestion: '功能建议',
    billing: '计费与优惠',
    other: '其他'
  }
  return map[cat] || cat
}

function statusLabel(st: string) {
  const map: Record<string, string> = {
    pending: '待处理',
    reviewing: '处理中',
    resolved: '已解决',
    closed: '已关闭'
  }
  return map[st] || st
}

function statusClass(st: string) {
  switch (st) {
    case 'resolved':
      return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
    case 'reviewing':
      return 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300'
    case 'closed':
      return 'bg-gray-200 text-gray-600 dark:bg-dark-600 dark:text-gray-300'
    default:
      return 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300'
  }
}

async function loadOnline() {
  const res = await loomexAgentAPI.getOnlineStats()
  stats.value = res
  if (res.settings) {
    Object.assign(settings, res.settings)
  }
}

async function loadInviteConfig() {
  const res = await loomexAgentAPI.getInviteConfig()
  if (res) {
    Object.assign(inviteConfig, res)
  }
}

async function loadFeedbacks(page = feedbackPage.value) {
  feedbackPage.value = page
  const res = await loomexAgentAPI.listFeedbacks({
    status: feedbackFilter.status || undefined,
    category: feedbackFilter.category || undefined,
    keyword: feedbackFilter.keyword.trim() || undefined,
    page,
    page_size: 20
  })
  feedbacks.value = res.items || []
  feedbackTotal.value = res.total || 0
}

async function loadAnalytics(days = analyticsDays.value) {
  analyticsLoading.value = true
  try {
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || 'Asia/Shanghai'
    analytics.value = await loomexAgentAPI.getUsageAnalytics({ days, timezone: tz })
    hoveredDay.value = analytics.value.daily.length > 0 ? analytics.value.daily[analytics.value.daily.length - 1] : null
  } finally {
    analyticsLoading.value = false
  }
}

function changeAnalyticsDays(days: number) {
  analyticsDays.value = days
  void loadAnalytics(days)
}

function switchToAnalytics() {
  activeTab.value = 'analytics'
  if (!analytics.value) {
    void loadAnalytics(analyticsDays.value)
  }
}

async function refreshAll() {
  busy.value = true
  try {
    const tasks: Promise<unknown>[] = [
      loadOnline(),
      loadInviteConfig(),
      loadFeedbacks(feedbackPage.value),
      loadCommunityPlugins(1)
    ]
    if (activeTab.value === 'analytics' || analytics.value) {
      tasks.push(loadAnalytics(analyticsDays.value))
    }
    await Promise.all(tasks)
  } finally {
    busy.value = false
  }
}

async function loadCommunityPlugins(page = 1) {
  try {
    const res = await loomexAgentAPI.listCommunityPlugins({
      status: pluginFilter.status || undefined,
      sort: pluginFilter.sort || 'latest',
      keyword: pluginFilter.keyword.trim() || undefined,
      page,
      page_size: 30
    })
    communityPlugins.value = res.items || []
    communityPluginTotal.value = res.total || 0
  } catch {
    // ignore
  }
}

function switchToPlugins() {
  activeTab.value = 'plugins'
  void loadCommunityPlugins(1)
}

async function togglePluginFeatured(pl: CommunityPluginItem) {
  const updated = await loomexAgentAPI.updateCommunityPluginStatus(pl.id, { featured: !pl.featured })
  const idx = communityPlugins.value.findIndex((item) => item.id === pl.id)
  if (idx !== -1) communityPlugins.value[idx] = updated
}

async function banPlugin(pl: CommunityPluginItem) {
  const reason = window.prompt(`确认封禁下架「${pl.name}」？请输入下架原因：`, '存在安全风险或违规内容')
  if (reason === null) return
  const updated = await loomexAgentAPI.updateCommunityPluginStatus(pl.id, {
    status: 'banned',
    ban_reason: reason.trim() || '管理员违规下架'
  })
  const idx = communityPlugins.value.findIndex((item) => item.id === pl.id)
  if (idx !== -1) communityPlugins.value[idx] = updated
}

async function restorePlugin(pl: CommunityPluginItem) {
  const updated = await loomexAgentAPI.updateCommunityPluginStatus(pl.id, { status: 'published', ban_reason: '' })
  const idx = communityPlugins.value.findIndex((item) => item.id === pl.id)
  if (idx !== -1) communityPlugins.value[idx] = updated
}

async function togglePluginReports(pluginId: number) {
  if (expandedReportPluginId.value === pluginId) {
    expandedReportPluginId.value = null
    return
  }
  expandedReportPluginId.value = pluginId
  const res = await loomexAgentAPI.listCommunityPluginReports(pluginId)
  pluginReportsMap[pluginId] = res.items || []
}

async function saveSettings() {
  savingSettings.value = true
  saveMessage.value = ''
  saveError.value = ''
  try {
    const saved = await loomexAgentAPI.saveSettings({
      ...settings,
      min_discount_version: (settings.min_discount_version || '').trim()
    })
    Object.assign(settings, saved)
    saveMessage.value = '配置已保存并立即生效'
  } catch (err: any) {
    saveError.value = err?.response?.data?.message || err?.message || '保存配置失败，请检查版本号格式（如 0.1.15）'
  } finally {
    savingSettings.value = false
  }
}

async function saveInviteConfig() {
  savingInviteConfig.value = true
  inviteSaveMessage.value = ''
  inviteSaveError.value = ''
  try {
    const saved = await loomexAgentAPI.saveInviteConfig({
      enabled: Boolean(inviteConfig.enabled),
      reward_mode: inviteConfig.reward_mode === 'welfare' ? 'welfare' : 'crit_card',
      reward_amount: inviteConfig.reward_mode === 'welfare' ? Number(inviteConfig.reward_amount) : 0,
      crit_card_count: Math.trunc(Number(inviteConfig.crit_card_count || 1)),
      crit_card_ttl_days: Math.trunc(Number(inviteConfig.crit_card_ttl_days || 14)),
      crit_card_prob_boost: Number(inviteConfig.crit_card_prob_boost || 25),
      crit_card_multiplier: Number(inviteConfig.crit_card_multiplier || 1.5),
      makeup_card_count: Math.trunc(Number(inviteConfig.makeup_card_count ?? 1)),
      makeup_card_ttl_days: Math.trunc(Number(inviteConfig.makeup_card_ttl_days || 30)),
      daily_cap: Math.trunc(Number(inviteConfig.daily_cap)),
      inviter_min_usage: Number(inviteConfig.inviter_min_usage),
      invitee_min_requests: Math.trunc(Number(inviteConfig.invitee_min_requests))
    })
    Object.assign(inviteConfig, saved)
    inviteSaveMessage.value = '邀请奖励配置已保存并立即生效'
  } catch (err: any) {
    inviteSaveError.value = err?.response?.data?.message || err?.message || '保存邀请配置失败，请检查填写范围'
  } finally {
    savingInviteConfig.value = false
  }
}

function switchToFeedback() {
  activeTab.value = 'feedback'
  void loadFeedbacks(1)
}

function openReply(item: UserFeedbackItem) {
  editingId.value = item.id
  replyForm.status = item.status === 'pending' ? 'resolved' : item.status
  replyForm.admin_reply = item.admin_reply || ''
}

async function submitReply(id: number) {
  savingReply.value = true
  try {
    const updated = await loomexAgentAPI.replyFeedback(id, {
      status: replyForm.status,
      admin_reply: replyForm.admin_reply
    })
    const idx = feedbacks.value.findIndex((f) => f.id === id)
    if (idx !== -1) {
      feedbacks.value[idx] = { ...feedbacks.value[idx], ...updated }
    }
    editingId.value = null
  } finally {
    savingReply.value = false
  }
}

onMounted(() => {
  void refreshAll()
  pollTimer = window.setInterval(() => {
    if (activeTab.value === 'online') {
      void loadOnline()
    }
  }, 30000)
})

onUnmounted(() => {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
  }
})
</script>
