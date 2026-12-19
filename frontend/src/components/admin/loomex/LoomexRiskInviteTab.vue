<template>
  <div class="space-y-6">
    <!-- Filter Header -->
    <div class="card flex flex-wrap items-center justify-between gap-3 p-4">
      <div>
        <div class="text-sm font-semibold">裂变拉新审计与防作弊风控中心</div>
        <div class="mt-0.5 text-xs text-gray-500">
          统计范围：{{ inviteStats?.start_date || '-' }} ~ {{ inviteStats?.end_date || '-' }}
        </div>
      </div>
      <div class="flex items-center gap-1.5">
        <button
          v-for="d in [7, 14, 30, 90]"
          :key="d"
          type="button"
          class="rounded-lg px-3 py-1.5 text-xs font-medium transition-colors"
          :class="
            days === d
              ? 'bg-primary-600 text-white'
              : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-300'
          "
          @click="changeDays(d)"
        >
          近 {{ d }} 天
        </button>
      </div>
    </div>

    <!-- Top KPI Row -->
    <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
      <div class="card p-5">
        <div class="text-xs text-gray-500">有效邀新发奖 / 拦截</div>
        <div class="mt-2 flex items-baseline gap-2">
          <span class="text-3xl font-bold text-emerald-600">{{ inviteStats?.granted_count ?? 0 }}</span>
          <span class="text-xs text-red-500">拦截 {{ inviteStats?.blocked_count ?? 0 }} · 撤销 {{ inviteStats?.revoked_count ?? 0 }}</span>
        </div>
        <div class="mt-1 text-xs text-gray-400">
          虚拟机拦截：{{ inviteStats?.vm_blocked_count ?? 0 }} · 发放额度 {{ formatUSD(inviteStats?.total_reward_amount, 2) }}
        </div>
      </div>

      <div class="card p-5">
        <div class="text-xs text-gray-500">蹭折扣 / 伪造客户端拦截</div>
        <div class="mt-2 text-3xl font-bold text-red-600 dark:text-red-400">
          {{ (riskStats?.total_security_hits ?? 0).toLocaleString() }}
        </div>
        <div class="mt-1 text-xs text-gray-400">
          第三方代理/CLI：{{ riskStats?.external_client_hits ?? 0 }} · 签名异常：{{ riskStats?.signature_fail_hits ?? 0 }}
        </div>
      </div>

      <div class="card p-5">
        <div class="text-xs text-gray-500">同机多号预警（hardware_hash）</div>
        <div class="mt-2 text-3xl font-bold text-amber-600 dark:text-amber-400">
          {{ riskStats?.shared_hardware_count ?? 0 }}
        </div>
        <div class="mt-1 text-xs text-gray-400">同一台物理设备登录 ≥2 个账号</div>
      </div>

      <div class="card p-5">
        <div class="text-xs text-gray-500">多机共享 / 高并发异常账号</div>
        <div class="mt-2 text-3xl font-bold text-indigo-600 dark:text-indigo-400">
          {{ riskStats?.multi_device_user_count ?? 0 }}
        </div>
        <div class="mt-1 text-xs text-gray-400">≥3 台设备或 7 日跨 ≥3 个 IP</div>
      </div>
    </div>

    <!-- Invite Funnel + Invite Trend Chart -->
    <div class="grid gap-4 lg:grid-cols-5">
      <section class="card space-y-3 p-5 lg:col-span-2">
        <h2 class="font-semibold">邀请裂变转化漏斗</h2>
        <div class="space-y-3 pt-1">
          <div v-for="(step, idx) in inviteStats?.funnel || []" :key="step.key" class="space-y-1">
            <div class="flex items-center justify-between text-xs">
              <span class="font-medium">{{ idx + 1 }}. {{ step.label }}</span>
              <span class="font-mono">
                <strong>{{ step.users }}</strong> 人
                <span class="text-gray-400">({{ step.rate_pct.toFixed(1) }}%)</span>
              </span>
            </div>
            <div class="h-2.5 w-full overflow-hidden rounded bg-gray-100 dark:bg-dark-700">
              <div
                class="h-full rounded"
                :style="{
                  width: `${Math.max(step.users > 0 ? 5 : 0, Math.min(100, step.rate_pct))}%`,
                  backgroundColor: CHART_PALETTE[idx % CHART_PALETTE.length]
                }"
              />
            </div>
          </div>
        </div>
        <div v-if="(inviteStats?.block_reasons.length ?? 0) > 0" class="border-t pt-3 dark:border-dark-600">
          <div class="mb-2 text-xs font-medium text-gray-500">邀请风控拦截原因 Top</div>
          <div class="flex flex-wrap gap-1.5">
            <span
              v-for="r in inviteStats?.block_reasons || []"
              :key="r.reason"
              class="rounded bg-red-50 px-2 py-0.5 text-[11px] text-red-700 dark:bg-red-950/40 dark:text-red-300"
            >
              {{ r.reason }}: {{ r.count }}
            </span>
          </div>
        </div>
      </section>

      <section class="card space-y-3 p-5 lg:col-span-3">
        <h2 class="font-semibold">每日邀新发奖 vs 风控拦截趋势</h2>
        <div class="h-60">
          <Bar v-if="(inviteStats?.daily.length ?? 0) > 0" :data="inviteDailyChartData" :options="stackedOptions" />
          <div v-else class="flex h-full items-center justify-center text-sm text-gray-400">选定区间暂无邀请记录</div>
        </div>
      </section>
    </div>

    <!-- KOC Leaderboard & Invite Rewards Audit Table -->
    <div class="grid gap-4 lg:grid-cols-3">
      <section class="card space-y-3 p-5">
        <h2 class="font-semibold">推广达人排行榜（KOC）</h2>
        <div class="overflow-x-auto">
          <table class="w-full text-left text-xs">
            <thead>
              <tr class="text-gray-500">
                <th class="p-2">邀请人</th>
                <th class="p-2 text-right">成功/拦截</th>
                <th class="p-2 text-right">好友总消费</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!inviteStats || inviteStats.top_inviters.length === 0">
                <td colspan="3" class="p-6 text-center text-gray-400">暂无数据</td>
              </tr>
              <tr v-for="k in inviteStats?.top_inviters || []" :key="k.user_id" class="border-t dark:border-dark-600">
                <td class="p-2">
                  <div class="font-medium">{{ k.email || k.username || `#${k.user_id}` }}</div>
                  <div class="text-[11px] text-gray-400">ID: {{ k.user_id }}</div>
                </td>
                <td class="p-2 text-right font-mono">
                  <span class="font-semibold text-emerald-600">{{ k.granted_count }}</span>
                  <span class="text-gray-400"> / </span>
                  <span class="text-red-500">{{ k.blocked_count }}</span>
                </td>
                <td class="p-2 text-right font-mono font-semibold text-indigo-600 dark:text-indigo-400">
                  {{ formatUSD(k.invitee_total_spend, 2) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <!-- Invite Rewards Audit & Revoke -->
      <section class="card space-y-3 p-5 lg:col-span-2">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h2 class="font-semibold">邀请奖励审核与追回</h2>
          <div class="flex flex-wrap items-center gap-2">
            <select v-model="rewardFilter.status" class="input !w-28 !py-1 text-xs" @change="loadRewards(1)">
              <option value="">全部状态</option>
              <option value="granted">已发放</option>
              <option value="blocked">已拦截</option>
              <option value="revoked">已撤销</option>
            </select>
            <input
              v-model.trim="rewardFilter.keyword"
              class="input !w-44 !py-1 text-xs"
              placeholder="搜邮箱 / 风险原因 / IP"
              @keyup.enter="loadRewards(1)"
            />
            <button type="button" class="btn btn-secondary !py-1 text-xs" @click="loadRewards(1)">筛选</button>
          </div>
        </div>
        <div class="overflow-x-auto">
          <table class="w-full text-left text-xs">
            <thead>
              <tr class="text-gray-500">
                <th class="p-2">邀请人 → 被邀请人</th>
                <th class="p-2">设备 / IP</th>
                <th class="p-2">状态 / 风险原因</th>
                <th class="p-2">时间</th>
                <th class="p-2 text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="rewardsLoading">
                <td colspan="5" class="p-6 text-center text-gray-400">加载邀请记录...</td>
              </tr>
              <tr v-else-if="rewards.length === 0">
                <td colspan="5" class="p-6 text-center text-gray-400">暂无邀请审计记录</td>
              </tr>
              <tr v-for="rec in rewards" :key="rec.id" class="border-t dark:border-dark-600">
                <td class="p-2">
                  <div class="font-medium">{{ rec.inviter_email || `#${rec.inviter_id}` }}</div>
                  <div class="text-[11px] text-gray-400">→ {{ rec.invitee_email || `#${rec.invitee_id}` }}</div>
                </td>
                <td class="p-2 font-mono text-[11px] text-gray-500">
                  <div>{{ rec.os || '-' }} v{{ rec.app_version || '-' }} <span v-if="rec.is_vm" class="text-red-500">[VM]</span></div>
                  <div>{{ rec.invitee_ip || '-' }}</div>
                </td>
                <td class="p-2">
                  <span
                    class="rounded px-1.5 py-0.5 text-[11px] font-medium"
                    :class="
                      rec.status === 'granted'
                        ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
                        : rec.status === 'blocked'
                          ? 'bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-300'
                          : 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300'
                    "
                  >
                    {{ rec.status === 'granted' ? '已发放' : rec.status === 'blocked' ? '已拦截' : '已撤销' }}
                  </span>
                  <div v-if="rec.risk_reason" class="mt-0.5 max-w-[200px] truncate text-[11px] text-gray-400" :title="rec.risk_reason">
                    {{ rec.risk_reason }}
                  </div>
                </td>
                <td class="p-2 text-[11px] text-gray-500">{{ formatShortTime(rec.created_at) }}</td>
                <td class="p-2 text-right">
                  <button
                    v-if="rec.status === 'granted'"
                    type="button"
                    class="rounded border border-red-200 px-2 py-0.5 text-[11px] text-red-600 hover:bg-red-50 dark:border-red-900/50 dark:text-red-400"
                    :disabled="revokingId === rec.id"
                    @click="handleRevoke(rec)"
                  >
                    {{ revokingId === rec.id ? '撤销中...' : '撤销追回' }}
                  </button>
                  <span v-else class="text-gray-400">-</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="flex items-center justify-between text-xs text-gray-500">
          <span>共 {{ rewardsTotal }} 条</span>
          <div class="flex items-center gap-2">
            <button type="button" class="btn btn-secondary !py-1 text-xs" :disabled="rewardsPage <= 1" @click="loadRewards(rewardsPage - 1)">上一页</button>
            <span>{{ rewardsPage }} / {{ Math.max(1, Math.ceil(rewardsTotal / 15)) }}</span>
            <button type="button" class="btn btn-secondary !py-1 text-xs" :disabled="rewardsPage * 15 >= rewardsTotal" @click="loadRewards(rewardsPage + 1)">下一页</button>
          </div>
        </div>
      </section>
    </div>

    <!-- Anti-Cheat Security Trend & Top Actors -->
    <div class="grid gap-4 lg:grid-cols-2">
      <section class="card space-y-3 p-5">
        <div>
          <h2 class="font-semibold">防作弊 / 蹭折扣拦截每日趋势</h2>
          <p class="text-xs text-gray-500">监控第三方插件伪造、HMAC 签名异常与控制接口拒绝情况</p>
        </div>
        <div class="h-56">
          <Bar v-if="(riskStats?.daily.length ?? 0) > 0" :data="riskDailyChartData" :options="stackedOptions" />
          <div v-else class="flex h-full items-center justify-center text-sm text-gray-400">期间暂无安全拦截事件</div>
        </div>
        <div v-if="(riskStats?.top_reasons.length ?? 0) > 0" class="flex flex-wrap gap-1.5 pt-1">
          <span
            v-for="item in riskStats?.top_reasons || []"
            :key="`${item.event_type}:${item.reason}`"
            class="rounded bg-gray-100 px-2 py-0.5 font-mono text-[11px] dark:bg-dark-700"
          >
            {{ item.reason }}: {{ item.count }}
          </span>
        </div>
      </section>

      <section class="card space-y-3 p-5">
        <h2 class="font-semibold">高频触发风控账号 / IP Top 15</h2>
        <div class="overflow-x-auto">
          <table class="w-full text-left text-xs">
            <thead>
              <tr class="text-gray-500">
                <th class="p-2">账号 / IP</th>
                <th class="p-2 text-right">命中次数</th>
                <th class="p-2">主要原因</th>
                <th class="p-2">最近触发</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!riskStats || riskStats.top_actors.length === 0">
                <td colspan="4" class="p-6 text-center text-gray-400">暂无异常触发记录</td>
              </tr>
              <tr v-for="(a, idx) in riskStats?.top_actors || []" :key="`${a.user_id}-${a.ip}-${idx}`" class="border-t dark:border-dark-600">
                <td class="p-2">
                  <div class="font-medium">{{ a.email || (a.user_id ? `User #${a.user_id}` : '匿名') }}</div>
                  <div class="font-mono text-[11px] text-gray-400">{{ a.ip || '-' }}</div>
                </td>
                <td class="p-2 text-right font-mono font-semibold text-red-600">{{ a.hit_count }}</td>
                <td class="p-2 font-mono text-[11px] text-gray-500">{{ a.top_reason }}</td>
                <td class="p-2 text-[11px] text-gray-400">{{ formatShortTime(a.last_hit_at) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>

    <!-- Shared Hardware Multi-Account & Multi-Device Sharing Alerts -->
    <div class="grid gap-4 lg:grid-cols-2">
      <section class="card space-y-3 p-5">
        <h2 class="font-semibold">同机多号预警（相同 Hardware Hash）</h2>
        <div class="overflow-x-auto">
          <table class="w-full text-left text-xs">
            <thead>
              <tr class="text-gray-500">
                <th class="p-2">硬件指纹</th>
                <th class="p-2 text-right">关联账号 / 设备</th>
                <th class="p-2">涉及账号</th>
                <th class="p-2">最近活跃</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!riskStats || riskStats.shared_hardwares.length === 0">
                <td colspan="4" class="p-6 text-center text-gray-400">未发现同机多号异常</td>
              </tr>
              <tr v-for="hw in riskStats?.shared_hardwares || []" :key="hw.hardware_hash" class="border-t dark:border-dark-600">
                <td class="p-2 font-mono text-[11px]" :title="hw.hardware_hash">{{ truncateHash(hw.hardware_hash, 8) }}</td>
                <td class="p-2 text-right font-mono font-semibold text-amber-600">
                  {{ hw.account_count }} 号 / {{ hw.device_count }} 台
                </td>
                <td class="p-2 max-w-[220px] truncate text-[11px] text-gray-500" :title="hw.user_emails.join(', ')">
                  {{ hw.user_emails.join(', ') }}
                </td>
                <td class="p-2 text-[11px] text-gray-400">{{ formatShortTime(hw.last_seen_at) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <section class="card space-y-3 p-5">
        <h2 class="font-semibold">一号多机 / 多 IP 共享预警</h2>
        <div class="overflow-x-auto">
          <table class="w-full text-left text-xs">
            <thead>
              <tr class="text-gray-500">
                <th class="p-2">用户</th>
                <th class="p-2 text-right">累计 / 7日设备</th>
                <th class="p-2 text-right">7日 IP 数</th>
                <th class="p-2 text-right">当前在线</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!riskStats || riskStats.multi_device_users.length === 0">
                <td colspan="4" class="p-6 text-center text-gray-400">未发现一号多机共享异常</td>
              </tr>
              <tr v-for="u in riskStats?.multi_device_users || []" :key="u.user_id" class="border-t dark:border-dark-600">
                <td class="p-2">
                  <div class="font-medium">{{ u.email || u.username || `User #${u.user_id}` }}</div>
                  <div class="text-[11px] text-gray-400">ID: {{ u.user_id }}</div>
                </td>
                <td class="p-2 text-right font-mono">{{ u.total_devices }} / {{ u.active_devices_7d }}</td>
                <td class="p-2 text-right font-mono font-semibold text-indigo-600 dark:text-indigo-400">{{ u.distinct_ips_7d }}</td>
                <td class="p-2 text-right font-mono">{{ u.online_now }} 台</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { Bar } from 'vue-chartjs'
import { Chart as ChartJS, CategoryScale, LinearScale, BarElement, Tooltip, Legend } from 'chart.js'
import {
  loomexAgentAPI,
  type LoomexAgentInviteAnalytics,
  type LoomexAgentInviteRecord,
  type LoomexAgentRiskAnalytics
} from '@/api/loomexAgent'
import { CHART_PALETTE, formatShortTime, formatUSD, resolveLocalTimezone, truncateHash } from './formatters'

ChartJS.register(CategoryScale, LinearScale, BarElement, Tooltip, Legend)

const days = ref(30)
const inviteStats = ref<LoomexAgentInviteAnalytics | null>(null)
const riskStats = ref<LoomexAgentRiskAnalytics | null>(null)

const rewards = ref<LoomexAgentInviteRecord[]>([])
const rewardsTotal = ref(0)
const rewardsPage = ref(1)
const rewardsLoading = ref(false)
const revokingId = ref<number | null>(null)
const rewardFilter = reactive({ status: '', keyword: '' })

const inviteDailyChartData = computed(() => {
  const list = inviteStats.value?.daily || []
  return {
    labels: list.map((d) => d.date.slice(5)),
    datasets: [
      { label: '已发放', data: list.map((d) => d.granted), backgroundColor: '#10b981', borderRadius: 3 },
      { label: '已拦截', data: list.map((d) => d.blocked), backgroundColor: '#f59e0b', borderRadius: 3 },
      { label: '已撤销', data: list.map((d) => d.revoked), backgroundColor: '#ef4444', borderRadius: 3 }
    ]
  }
})

const riskDailyChartData = computed(() => {
  const list = riskStats.value?.daily || []
  return {
    labels: list.map((d) => d.date.slice(5)),
    datasets: [
      { label: '第三方伪造/代理', data: list.map((d) => d.external_client), backgroundColor: '#ef4444', borderRadius: 3 },
      { label: '签名/共享异常', data: list.map((d) => d.signature_failed), backgroundColor: '#f59e0b', borderRadius: 3 },
      { label: '控制接口拒绝', data: list.map((d) => d.control_rejected), backgroundColor: '#6366f1', borderRadius: 3 }
    ]
  }
})

const stackedOptions = {
  responsive: true,
  maintainAspectRatio: false,
  interaction: { mode: 'index' as const, intersect: false },
  plugins: { legend: { position: 'top' as const, labels: { boxWidth: 10, font: { size: 11 } } } },
  scales: {
    x: { stacked: true, grid: { display: false }, ticks: { font: { size: 10 } } },
    y: { stacked: true, beginAtZero: true, ticks: { precision: 0, font: { size: 10 } } }
  }
}

async function load(forceRefresh = false) {
  const tz = resolveLocalTimezone()
  const [inv, rsk] = await Promise.all([
    loomexAgentAPI.getInviteAnalytics({ days: days.value, timezone: tz, refresh: forceRefresh }),
    loomexAgentAPI.getRiskAnalytics({ days: days.value, timezone: tz, refresh: forceRefresh })
  ])
  inviteStats.value = inv
  riskStats.value = rsk
}

async function loadRewards(page = 1) {
  rewardsLoading.value = true
  rewardsPage.value = page
  try {
    const res = await loomexAgentAPI.listInviteRewards({
      status: rewardFilter.status || undefined,
      keyword: rewardFilter.keyword || undefined,
      page,
      page_size: 15
    })
    rewards.value = res.items || []
    rewardsTotal.value = res.total || 0
  } finally {
    rewardsLoading.value = false
  }
}

async function handleRevoke(rec: LoomexAgentInviteRecord) {
  const reason = window.prompt(`确认撤销邀请记录 #${rec.id} 并扣回福利余额？请输入原因：`, '疑似刷单作弊')
  if (reason === null) return
  revokingId.value = rec.id
  try {
    await loomexAgentAPI.revokeInviteReward(rec.id, reason.trim() || '管理员手动撤销')
    await Promise.all([load(true), loadRewards(rewardsPage.value)])
  } finally {
    revokingId.value = null
  }
}

function changeDays(d: number) {
  days.value = d
  void load()
}

onMounted(() => {
  void Promise.all([load(), loadRewards(1)])
})

defineExpose({
  refresh: () => Promise.all([load(true), loadRewards(rewardsPage.value)])
})
</script>
