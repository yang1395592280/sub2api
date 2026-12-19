<template>
  <div class="space-y-6">
    <!-- Toolbar -->
    <div class="card flex flex-wrap items-center justify-between gap-3 p-4">
      <div>
        <div class="text-sm font-semibold">Loomex Agent 商业化消费、补贴 ROI 与性能统计</div>
        <div class="mt-0.5 text-xs text-gray-500">
          统计范围：{{ analytics?.summary.start_date || '-' }} ~ {{ analytics?.summary.end_date || '-' }}
        </div>
      </div>
      <div class="flex flex-wrap items-center gap-2">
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
        <button
          type="button"
          class="btn btn-secondary !py-1.5 text-xs"
          :disabled="exporting"
          @click="handleExportCSV"
        >
          {{ exporting ? '导出中...' : '导出 CSV' }}
        </button>
      </div>
    </div>

    <!-- Primary KPIs -->
    <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
      <div class="card p-5">
        <div class="text-xs text-gray-500">期间 App 活跃用户 / 活跃设备</div>
        <div class="mt-2 flex items-baseline gap-2">
          <span class="text-3xl font-bold text-emerald-600">{{ analytics?.summary.active_users ?? 0 }}</span>
          <span class="text-xs text-gray-400">人 · {{ analytics?.summary.registered_devices ?? 0 }} 台设备</span>
        </div>
        <div class="mt-1 text-xs text-gray-400">
          单请求均价：{{ formatUSD(analytics?.efficiency?.app_avg_cost_per_request, 5) }}
        </div>
      </div>

      <div class="card p-5">
        <div class="text-xs text-gray-500">App 总请求数（占全站）</div>
        <div class="mt-2 flex items-baseline gap-2">
          <span class="text-3xl font-bold">{{ (analytics?.summary.app_requests ?? 0).toLocaleString() }}</span>
          <span class="text-xs font-medium text-indigo-600 dark:text-indigo-400">
            {{ (analytics?.summary.app_request_share_pct ?? 0).toFixed(1) }}%
          </span>
        </div>
        <div class="mt-1 text-xs text-gray-400">
          Token：{{ formatCompactTokens(analytics?.summary.app_tokens) }}
        </div>
      </div>

      <div class="card p-5">
        <div class="text-xs text-gray-500">App 实际消费（占全站）</div>
        <div class="mt-2 flex items-baseline gap-2">
          <span class="text-3xl font-bold text-primary-600">{{ formatUSD(analytics?.summary.app_actual_cost, 4) }}</span>
          <span class="text-xs font-medium text-primary-600">
            {{ (analytics?.summary.app_cost_share_pct ?? 0).toFixed(1) }}%
          </span>
        </div>
        <div class="mt-1 text-xs text-gray-400">
          全站同期：{{ formatUSD(analytics?.summary.site_total_actual_cost, 4) }}
        </div>
      </div>

      <div class="card p-5">
        <div class="text-xs text-gray-500">折扣累计补贴（用户立省）</div>
        <div class="mt-2 text-3xl font-bold text-amber-600 dark:text-amber-400">
          {{ formatUSD(analytics?.summary.app_discount_saved, 4) }}
        </div>
        <div class="mt-1 text-xs text-gray-400">
          标准价：{{ formatUSD(analytics?.summary.app_standard_cost, 4) }}
          · 实付比 {{ (analytics?.subsidy_roi?.effective_discount_rate ?? 100).toFixed(1) }}%
        </div>
      </div>
    </div>

    <!-- Subsidy ROI + Wallet Breakdown + Cache/Latency Efficiency -->
    <div class="grid gap-4 lg:grid-cols-3">
      <!-- Subsidy ROI -->
      <section class="card space-y-3 p-5">
        <div class="flex items-center justify-between">
          <h2 class="font-semibold">专属折扣补贴 ROI 评估</h2>
          <span class="rounded-full bg-indigo-100 px-2 py-0.5 text-[11px] font-medium text-indigo-700 dark:bg-indigo-900/40 dark:text-indigo-300">
            样本 {{ roi?.evaluated_users ?? 0 }} 人
          </span>
        </div>
        <p class="text-xs text-gray-500">对比同一批用户首用 App 前 7 天 vs 后 7 天的日均消费增量</p>
        <div class="grid grid-cols-2 gap-3 pt-1">
          <div class="rounded-lg bg-gray-50 p-3 dark:bg-dark-700/60">
            <div class="text-[11px] text-gray-500">每 \$1 补贴撬动增量</div>
            <div
              class="mt-1 text-2xl font-bold"
              :class="(roi?.roi_multiplier ?? 0) >= 1 ? 'text-emerald-600' : 'text-amber-600'"
            >
              {{ (roi?.roi_multiplier ?? 0).toFixed(2) }}×
            </div>
          </div>
          <div class="rounded-lg bg-gray-50 p-3 dark:bg-dark-700/60">
            <div class="text-[11px] text-gray-500">首用后日均消费变化</div>
            <div
              class="mt-1 text-2xl font-bold"
              :class="(roi?.uplift_pct ?? 0) >= 0 ? 'text-emerald-600' : 'text-red-500'"
            >
              {{ (roi?.uplift_pct ?? 0) >= 0 ? '+' : '' }}{{ (roi?.uplift_pct ?? 0).toFixed(1) }}%
            </div>
          </div>
        </div>
        <div class="space-y-1 text-xs text-gray-500">
          <div class="flex justify-between">
            <span>用前日均 → 用后日均</span>
            <span class="font-mono font-medium text-gray-800 dark:text-gray-200">
              {{ formatUSD(roi?.avg_daily_cost_before, 3) }} → {{ formatUSD(roi?.avg_daily_cost_after, 3) }}
            </span>
          </div>
          <div class="flex justify-between">
            <span>期间折扣请求 / 原价请求</span>
            <span class="font-mono">
              {{ (roi?.discounted_requests ?? 0).toLocaleString() }} / {{ (roi?.full_price_requests ?? 0).toLocaleString() }}
            </span>
          </div>
        </div>
      </section>

      <!-- Wallet Cost Breakdown -->
      <section class="card space-y-3 p-5">
        <div>
          <h2 class="font-semibold">App 消费资金构成</h2>
          <p class="text-xs text-gray-500">区分真实充值余额、福利余额与订阅额度</p>
        </div>
        <div class="h-36">
          <Doughnut v-if="walletHasData" :data="walletChartData" :options="doughnutOptions" />
          <div v-else class="flex h-full items-center justify-center text-xs text-gray-400">暂无扣费明细</div>
        </div>
        <div class="grid grid-cols-3 gap-2 text-center text-xs">
          <div class="rounded bg-gray-50 p-2 dark:bg-dark-700/50">
            <div class="text-gray-400">真实余额</div>
            <div class="font-mono font-semibold text-indigo-600 dark:text-indigo-400">
              {{ formatUSD((wallet?.paid_cost ?? 0) + (wallet?.legacy_balance_cost ?? 0), 2) }}
            </div>
          </div>
          <div class="rounded bg-gray-50 p-2 dark:bg-dark-700/50">
            <div class="text-gray-400">福利余额</div>
            <div class="font-mono font-semibold text-amber-600 dark:text-amber-400">
              {{ formatUSD(wallet?.welfare_cost, 2) }}
            </div>
          </div>
          <div class="rounded bg-gray-50 p-2 dark:bg-dark-700/50">
            <div class="text-gray-400">订阅额度</div>
            <div class="font-mono font-semibold text-emerald-600 dark:text-emerald-400">
              {{ formatUSD(wallet?.subscription_cost, 2) }}
            </div>
          </div>
        </div>
      </section>

      <!-- Cache Hit Rate & Latency -->
      <section class="card space-y-3 p-5">
        <div>
          <h2 class="font-semibold">缓存命中率与延迟体验</h2>
          <p class="text-xs text-gray-500">App 渠道 vs 非 App 渠道横向对比</p>
        </div>
        <div class="space-y-3 pt-1 text-xs">
          <div class="space-y-1">
            <div class="flex justify-between">
              <span class="text-gray-500">Prompt Cache 命中率</span>
              <span class="font-mono font-semibold text-emerald-600 dark:text-emerald-400">
                App {{ (eff?.app_cache_hit_pct ?? 0).toFixed(1) }}% vs 非App {{ (eff?.non_app_cache_hit_pct ?? 0).toFixed(1) }}%
              </span>
            </div>
            <div class="h-2 w-full overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
              <div
                class="h-full rounded-full bg-emerald-500"
                :style="{ width: `${Math.min(100, eff?.app_cache_hit_pct ?? 0)}%` }"
              />
            </div>
          </div>

          <div class="grid grid-cols-2 gap-2.5">
            <div class="rounded-lg bg-gray-50 p-3 dark:bg-dark-700/60">
              <div class="text-[11px] text-gray-400">平均首字延迟 (TTFT)</div>
              <div class="mt-1 font-mono text-lg font-bold">{{ formatMs(eff?.app_avg_ttft_ms) }}</div>
              <div class="text-[11px] text-gray-400">非App：{{ formatMs(eff?.non_app_avg_ttft_ms) }}</div>
            </div>
            <div class="rounded-lg bg-gray-50 p-3 dark:bg-dark-700/60">
              <div class="text-[11px] text-gray-400">平均完整耗时</div>
              <div class="mt-1 font-mono text-lg font-bold">{{ formatMs(eff?.app_avg_duration_ms) }}</div>
              <div class="text-[11px] text-gray-400">非App：{{ formatMs(eff?.non_app_avg_duration_ms) }}</div>
            </div>
          </div>

          <div class="text-[11px] text-gray-400">
            App 缓存读取：{{ formatCompactTokens(eff?.app_cache_read_tokens) }} / 总输入 {{ formatCompactTokens(eff?.app_input_total_tokens) }}
          </div>
        </div>
      </section>
    </div>

    <!-- Daily Consumption & Active Users Chart -->
    <div class="grid gap-4 lg:grid-cols-2">
      <section class="card space-y-3 p-5">
        <div>
          <h2 class="font-semibold">每日消费对比（App vs 全站）与补贴</h2>
          <p class="text-xs text-gray-500">柱条展示全站与 App 每日实际消费，折线展示每日 App 活跃用户数</p>
        </div>
        <div class="h-64">
          <Bar v-if="(analytics?.daily.length ?? 0) > 0" :data="dailySpendChartData" :options="dailySpendOptions" />
          <div v-else class="flex h-full items-center justify-center text-sm text-gray-400">暂无消费趋势</div>
        </div>
      </section>

      <section class="card space-y-3 p-5">
        <div>
          <h2 class="font-semibold">App 热门模型每日消费演变</h2>
          <p class="text-xs text-gray-500">Top 6 模型按日堆叠消费，观察模型偏好迁移</p>
        </div>
        <div class="h-64">
          <Bar v-if="(analytics?.daily_models?.length ?? 0) > 0" :data="dailyModelsChartData" :options="stackedBarOptions" />
          <div v-else class="flex h-full items-center justify-center text-sm text-gray-400">暂无模型趋势数据</div>
        </div>
      </section>
    </div>

    <!-- Top Models & Top Users Tables -->
    <div class="grid gap-4 lg:grid-cols-2">
      <section class="card space-y-3 p-5">
        <h2 class="font-semibold">App 热门模型 Top 10（含缓存与耗时）</h2>
        <div class="overflow-x-auto">
          <table class="w-full text-left text-xs">
            <thead>
              <tr class="text-gray-500">
                <th class="p-2">模型</th>
                <th class="p-2 text-right">用户 / 请求</th>
                <th class="p-2 text-right">缓存命中</th>
                <th class="p-2 text-right">TTFT / 耗时</th>
                <th class="p-2 text-right">实际消费</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!analytics || analytics.top_models.length === 0">
                <td colspan="5" class="p-6 text-center text-gray-400">暂无数据</td>
              </tr>
              <tr v-for="m in analytics?.top_models || []" :key="m.model" class="border-t dark:border-dark-600">
                <td class="p-2">
                  <div class="font-mono font-medium">{{ m.model }}</div>
                  <div class="text-[11px] text-gray-400">Token: {{ formatCompactTokens(m.total_tokens) }}</div>
                </td>
                <td class="p-2 text-right font-mono">{{ m.users }}人 / {{ m.requests.toLocaleString() }}</td>
                <td class="p-2 text-right font-mono text-emerald-600 dark:text-emerald-400">
                  {{ (m.cache_hit_pct ?? 0).toFixed(1) }}%
                </td>
                <td class="p-2 text-right font-mono text-gray-500">
                  {{ formatMs(m.avg_ttft_ms) }} / {{ formatMs(m.avg_duration_ms) }}
                </td>
                <td class="p-2 text-right font-mono font-semibold text-emerald-600 dark:text-emerald-400">
                  {{ formatUSD(m.actual_cost, 4) }}
                </td>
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
                <th class="p-2 text-right">折扣立省</th>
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
                <td class="p-2 text-right font-mono font-semibold text-emerald-600 dark:text-emerald-400">
                  {{ formatUSD(u.actual_cost, 4) }}
                </td>
                <td class="p-2 text-right font-mono text-amber-600 dark:text-amber-400">
                  {{ formatUSD(u.discount_saved, 4) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Bar, Doughnut } from 'vue-chartjs'
import {
  Chart as ChartJS,
  CategoryScale,
  LinearScale,
  BarElement,
  PointElement,
  LineElement,
  ArcElement,
  Tooltip,
  Legend
} from 'chart.js'
import { loomexAgentAPI, type LoomexAgentUsageAnalytics } from '@/api/loomexAgent'
import { CHART_PALETTE, formatCompactTokens, formatMs, formatUSD, resolveLocalTimezone } from './formatters'

ChartJS.register(CategoryScale, LinearScale, BarElement, PointElement, LineElement, ArcElement, Tooltip, Legend)

const days = ref(14)
const analytics = ref<LoomexAgentUsageAnalytics | null>(null)
const loading = ref(false)
const exporting = ref(false)

const wallet = computed(() => analytics.value?.wallet_breakdown)
const roi = computed(() => analytics.value?.subsidy_roi)
const eff = computed(() => analytics.value?.efficiency)

const walletHasData = computed(() => {
  const w = wallet.value
  if (!w) return false
  return w.paid_cost + w.welfare_cost + w.subscription_cost + w.legacy_balance_cost > 0
})

const walletChartData = computed(() => {
  const w = wallet.value
  return {
    labels: ['真实余额', '福利余额', '订阅额度'],
    datasets: [
      {
        data: [
          Number(((w?.paid_cost || 0) + (w?.legacy_balance_cost || 0)).toFixed(4)),
          Number((w?.welfare_cost || 0).toFixed(4)),
          Number((w?.subscription_cost || 0).toFixed(4))
        ],
        backgroundColor: ['#4f46e5', '#f59e0b', '#10b981'],
        borderWidth: 0
      }
    ]
  }
})

const dailySpendChartData = computed(() => {
  const daily = analytics.value?.daily || []
  return {
    labels: daily.map((d) => d.date.slice(5)),
    datasets: [
      {
        label: '全站消费 ($)',
        data: daily.map((d) => Number(d.site_actual_cost.toFixed(4))),
        backgroundColor: 'rgba(148, 163, 184, 0.35)',
        borderRadius: 4
      },
      {
        label: 'App 消费 ($)',
        data: daily.map((d) => Number(d.app_actual_cost.toFixed(4))),
        backgroundColor: '#4f46e5',
        borderRadius: 4
      },
      {
        label: '折扣立省 ($)',
        data: daily.map((d) => Number(d.discount_saved.toFixed(4))),
        backgroundColor: '#f59e0b',
        borderRadius: 4
      }
    ]
  }
})

const dailyModelsChartData = computed(() => {
  const pts = analytics.value?.daily_models || []
  const names = analytics.value?.daily_model_names || []
  return {
    labels: pts.map((p) => p.date.slice(5)),
    datasets: names.map((name, idx) => ({
      label: name,
      data: pts.map((p) => Number((p.models[name] || 0).toFixed(4))),
      backgroundColor: CHART_PALETTE[idx % CHART_PALETTE.length],
      borderRadius: 2
    }))
  }
})

const doughnutOptions = {
  responsive: true,
  maintainAspectRatio: false,
  plugins: { legend: { position: 'right' as const, labels: { boxWidth: 10, font: { size: 11 } } } }
}

const dailySpendOptions = {
  responsive: true,
  maintainAspectRatio: false,
  interaction: { mode: 'index' as const, intersect: false },
  plugins: { legend: { position: 'top' as const, labels: { boxWidth: 12, font: { size: 11 } } } },
  scales: {
    x: { grid: { display: false }, ticks: { font: { size: 10 } } },
    y: { beginAtZero: true, ticks: { font: { size: 10 } } }
  }
}

const stackedBarOptions = {
  responsive: true,
  maintainAspectRatio: false,
  interaction: { mode: 'index' as const, intersect: false },
  plugins: { legend: { position: 'top' as const, labels: { boxWidth: 10, font: { size: 10 } } } },
  scales: {
    x: { stacked: true, grid: { display: false }, ticks: { font: { size: 10 } } },
    y: { stacked: true, beginAtZero: true, ticks: { font: { size: 10 } } }
  }
}

async function load() {
  loading.value = true
  try {
    analytics.value = await loomexAgentAPI.getUsageAnalytics({
      days: days.value,
      timezone: resolveLocalTimezone()
    })
  } finally {
    loading.value = false
  }
}

function changeDays(d: number) {
  days.value = d
  void load()
}

async function handleExportCSV() {
  exporting.value = true
  try {
    const blob = await loomexAgentAPI.exportUsageAnalyticsCSV({
      days: days.value,
      timezone: resolveLocalTimezone()
    })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `loomex-agent-usage-${days.value}d.csv`
    document.body.appendChild(a)
    a.click()
    a.remove()
    URL.revokeObjectURL(url)
  } finally {
    exporting.value = false
  }
}

onMounted(() => {
  void load()
})

defineExpose({ refresh: load })
</script>
