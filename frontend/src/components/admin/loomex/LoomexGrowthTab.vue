<template>
  <div class="space-y-6">
    <!-- Filter Bar -->
    <div class="card flex flex-wrap items-center justify-between gap-3 p-4">
      <div>
        <div class="text-sm font-semibold">用户增长、留存与渠道转化分析</div>
        <div class="mt-0.5 text-xs text-gray-500">
          统计范围：{{ growth?.start_date || '-' }} ~ {{ growth?.end_date || '-' }}（基于 usage_logs 与 agent_devices）
        </div>
      </div>
      <div class="flex items-center gap-1.5">
        <button
          v-for="d in [7, 14, 30, 60, 90]"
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

    <!-- DAU / WAU / MAU / Stickiness KPIs -->
    <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
      <div class="card p-5">
        <div class="text-xs text-gray-500">滚动 DAU（近 24h）</div>
        <div class="mt-2 text-3xl font-bold text-emerald-600">{{ growth?.dau ?? 0 }}</div>
        <div class="mt-1 text-xs text-gray-400">期间新增装机用户：+{{ growth?.new_app_users ?? 0 }}</div>
      </div>
      <div class="card p-5">
        <div class="text-xs text-gray-500">滚动 WAU（近 7 天）</div>
        <div class="mt-2 text-3xl font-bold text-indigo-600 dark:text-indigo-400">{{ growth?.wau ?? 0 }}</div>
        <div class="mt-1 text-xs text-gray-400">
          DAU/WAU：{{ growth && growth.wau > 0 ? ((growth.dau / growth.wau) * 100).toFixed(1) : '0.0' }}%
        </div>
      </div>
      <div class="card p-5">
        <div class="text-xs text-gray-500">滚动 MAU（近 30 天）</div>
        <div class="mt-2 text-3xl font-bold">{{ growth?.mau ?? 0 }}</div>
        <div class="mt-1 text-xs text-gray-400">月活去重 App 对话用户</div>
      </div>
      <div class="card p-5">
        <div class="text-xs text-gray-500">用户粘性（DAU / MAU）</div>
        <div class="mt-2 text-3xl font-bold text-amber-600 dark:text-amber-400">
          {{ (growth?.stickiness_pct ?? 0).toFixed(1) }}%
        </div>
        <div class="mt-1 text-xs text-gray-400">≥25% 属于高频生产力工具</div>
      </div>
    </div>

    <!-- Conversion Funnel + Cohort Retention -->
    <div class="grid gap-4 lg:grid-cols-5">
      <section class="card space-y-3 p-5 lg:col-span-2">
        <div>
          <h2 class="font-semibold">全站 → App 渠道转化漏斗</h2>
          <p class="text-xs text-gray-500">看全站用户装机、首次对话、复购到主力迁移的每步留存</p>
        </div>
        <div v-if="loading" class="py-8 text-center text-sm text-gray-400">加载漏斗数据...</div>
        <div v-else class="space-y-3 pt-1">
          <div v-for="(step, idx) in growth?.funnel || []" :key="step.key" class="space-y-1">
            <div class="flex items-center justify-between text-xs">
              <span class="font-medium">{{ idx + 1 }}. {{ step.label }}</span>
              <span class="font-mono">
                <strong>{{ step.users.toLocaleString() }}</strong> 人
                <span class="text-gray-400">（占全站 {{ step.rate_pct.toFixed(1) }}%</span>
                <span v-if="idx > 0" class="text-indigo-600 dark:text-indigo-400"> · 环比 {{ step.prev_pct.toFixed(1) }}%</span>
                <span class="text-gray-400">）</span>
              </span>
            </div>
            <div class="h-3 w-full overflow-hidden rounded-md bg-gray-100 dark:bg-dark-700">
              <div
                class="h-full rounded-md transition-all"
                :style="{
                  width: `${Math.max(step.users > 0 ? 4 : 0, Math.min(100, step.rate_pct))}%`,
                  backgroundColor: CHART_PALETTE[idx % CHART_PALETTE.length]
                }"
              />
            </div>
            <div v-if="step.sub_caption" class="text-[11px] text-gray-400">{{ step.sub_caption }}</div>
          </div>
        </div>
      </section>

      <section class="card space-y-3 p-5 lg:col-span-3">
        <div>
          <h2 class="font-semibold">周维度留存矩阵（Cohort Retention）</h2>
          <p class="text-xs text-gray-500">按首次使用 App 的自然周分组，观察次日 / 3日 / 7日 / 14日 / 30日回访率</p>
        </div>
        <div class="overflow-x-auto">
          <table class="w-full text-center text-xs">
            <thead>
              <tr class="text-gray-500">
                <th class="p-2 text-left">首用周</th>
                <th class="p-2 text-right">新增人数</th>
                <th class="p-2">次日 (D1)</th>
                <th class="p-2">3日 (D3)</th>
                <th class="p-2">7日 (D7)</th>
                <th class="p-2">14日 (D14)</th>
                <th class="p-2">30日 (D30)</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!growth || growth.cohorts.length === 0">
                <td colspan="7" class="p-6 text-center text-gray-400">暂无留存数据</td>
              </tr>
              <tr v-for="c in growth?.cohorts || []" :key="c.cohort_date" class="border-t dark:border-dark-600">
                <td class="p-2 text-left font-mono font-medium">{{ c.cohort_date }}</td>
                <td class="p-2 text-right font-mono">{{ c.new_users }}</td>
                <td class="p-1.5">
                  <span class="block rounded py-1 font-mono" :style="cohortCellStyle(c.d1_pct)" :title="`${c.d1_count}人`">
                    {{ c.d1_pct.toFixed(1) }}%
                  </span>
                </td>
                <td class="p-1.5">
                  <span class="block rounded py-1 font-mono" :style="cohortCellStyle(c.d3_pct)" :title="`${c.d3_count}人`">
                    {{ c.d3_pct.toFixed(1) }}%
                  </span>
                </td>
                <td class="p-1.5">
                  <span class="block rounded py-1 font-mono" :style="cohortCellStyle(c.d7_pct)" :title="`${c.d7_count}人`">
                    {{ c.d7_pct.toFixed(1) }}%
                  </span>
                </td>
                <td class="p-1.5">
                  <span class="block rounded py-1 font-mono" :style="cohortCellStyle(c.d14_pct)" :title="`${c.d14_count}人`">
                    {{ c.d14_pct.toFixed(1) }}%
                  </span>
                </td>
                <td class="p-1.5">
                  <span class="block rounded py-1 font-mono" :style="cohortCellStyle(c.d30_pct)" :title="`${c.d30_count}人`">
                    {{ c.d30_pct.toFixed(1) }}%
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>

    <!-- 24x7 Activity Heatmap -->
    <section class="card space-y-3 p-5">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2 class="font-semibold">24×7 活跃时段热力图</h2>
          <p class="text-xs text-gray-500">颜色越深代表该时段 App 请求越密集，用于安排发版窗口与运营触达时间</p>
        </div>
        <span class="text-xs text-gray-400">峰值单时段：{{ maxHeatmapRequests.toLocaleString() }} 次请求</span>
      </div>
      <div class="overflow-x-auto">
        <div class="min-w-[680px] space-y-1">
          <div class="grid grid-cols-[44px_repeat(24,minmax(0,1fr))] gap-1 text-center text-[10px] text-gray-400">
            <span />
            <span v-for="hr in 24" :key="hr">{{ hr - 1 }}</span>
          </div>
          <div
            v-for="dow in weekdayOrder"
            :key="dow.idx"
            class="grid grid-cols-[44px_repeat(24,minmax(0,1fr))] items-center gap-1"
          >
            <span class="text-xs text-gray-500">{{ dow.label }}</span>
            <div
              v-for="hr in 24"
              :key="hr"
              class="h-6 rounded transition-transform hover:scale-105"
              :style="heatmapCellStyle(dow.idx, hr - 1)"
              :title="heatmapTitle(dow.label, dow.idx, hr - 1)"
            />
          </div>
        </div>
      </div>
    </section>

    <!-- High-value Churn Risk Alert Table -->
    <section class="card space-y-3 p-5">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2 class="font-semibold">高价值用户流失预警（近 3 天 App 停用）</h2>
          <p class="text-xs text-gray-500">
            过去 14 天在 App 内活跃消费、但近 3 天突然在 App 归零的用户（标记“回流 API”代表仍在站点消费但弃用了 App）
          </p>
        </div>
        <span class="rounded-full bg-amber-100 px-2.5 py-0.5 text-xs font-medium text-amber-800 dark:bg-amber-900/40 dark:text-amber-300">
          {{ growth?.churn_risks.length ?? 0 }} 位关注用户
        </span>
      </div>
      <div class="overflow-x-auto">
        <table class="w-full text-left text-xs">
          <thead>
            <tr class="text-gray-500">
              <th class="p-2">用户</th>
              <th class="p-2 text-right">前14天 App 消费</th>
              <th class="p-2 text-right">前14天请求</th>
              <th class="p-2 text-right">近3天非App消费</th>
              <th class="p-2">流失类型</th>
              <th class="p-2">最后 App 活跃</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!growth || growth.churn_risks.length === 0">
              <td colspan="6" class="p-6 text-center text-gray-400">当前无高价值 App 流失预警</td>
            </tr>
            <tr v-for="u in growth?.churn_risks || []" :key="u.user_id" class="border-t dark:border-dark-600">
              <td class="p-2">
                <div class="font-medium">{{ u.email || u.username || `User #${u.user_id}` }}</div>
                <div class="text-[11px] text-gray-400">ID: {{ u.user_id }}</div>
              </td>
              <td class="p-2 text-right font-mono font-semibold text-emerald-600 dark:text-emerald-400">
                {{ formatUSD(u.prev_14d_cost, 4) }}
              </td>
              <td class="p-2 text-right font-mono">{{ u.prev_14d_requests.toLocaleString() }}</td>
              <td class="p-2 text-right font-mono">{{ formatUSD(u.recent_3d_other_cost, 4) }}</td>
              <td class="p-2">
                <span
                  class="rounded-full px-2 py-0.5 text-[11px] font-medium"
                  :class="
                    u.migrated_to_api
                      ? 'bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-300'
                      : 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300'
                  "
                >
                  {{ u.migrated_to_api ? '转回非 App 渠道' : `静默 ${u.inactive_days} 天` }}
                </span>
              </td>
              <td class="p-2 text-gray-500">{{ formatDateTime(u.last_app_seen_at) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { loomexAgentAPI, type LoomexAgentGrowthAnalytics } from '@/api/loomexAgent'
import { CHART_PALETTE, formatDateTime, formatUSD, resolveLocalTimezone } from './formatters'

const days = ref(30)
const growth = ref<LoomexAgentGrowthAnalytics | null>(null)
const loading = ref(false)

const weekdayOrder = [
  { idx: 1, label: '周一' },
  { idx: 2, label: '周二' },
  { idx: 3, label: '周三' },
  { idx: 4, label: '周四' },
  { idx: 5, label: '周五' },
  { idx: 6, label: '周六' },
  { idx: 0, label: '周日' }
]

const heatmapMap = computed(() => {
  const m = new Map<string, { requests: number; users: number }>()
  for (const c of growth.value?.heatmap || []) {
    m.set(`${c.day_of_week}:${c.hour}`, { requests: c.requests, users: c.users })
  }
  return m
})

const maxHeatmapRequests = computed(() => {
  let max = 0
  for (const c of growth.value?.heatmap || []) {
    if (c.requests > max) max = c.requests
  }
  return max
})

function heatmapCellStyle(dow: number, hr: number) {
  const cell = heatmapMap.value.get(`${dow}:${hr}`)
  const req = cell?.requests || 0
  if (req <= 0 || maxHeatmapRequests.value <= 0) {
    return { backgroundColor: 'rgba(148, 163, 184, 0.12)' }
  }
  const ratio = Math.min(1, req / maxHeatmapRequests.value)
  const alpha = 0.18 + ratio * 0.82
  return { backgroundColor: `rgba(79, 70, 229, ${alpha.toFixed(2)})` }
}

function heatmapTitle(dayLabel: string, dow: number, hr: number): string {
  const cell = heatmapMap.value.get(`${dow}:${hr}`)
  return `${dayLabel} ${String(hr).padStart(2, '0')}:00 — ${cell?.requests || 0} 次请求 · ${cell?.users || 0} 位用户`
}

function cohortCellStyle(pct: number) {
  if (pct <= 0) return { backgroundColor: 'rgba(148,163,184,0.08)', color: '#9ca3af' }
  const alpha = Math.min(0.85, 0.12 + (pct / 100) * 0.75)
  return {
    backgroundColor: `rgba(16, 185, 129, ${alpha.toFixed(2)})`,
    color: pct >= 55 ? '#ffffff' : undefined
  }
}

async function load(forceRefresh = false) {
  loading.value = true
  try {
    growth.value = await loomexAgentAPI.getGrowthAnalytics({
      days: days.value,
      timezone: resolveLocalTimezone(),
      refresh: forceRefresh
    })
  } finally {
    loading.value = false
  }
}

function changeDays(d: number) {
  days.value = d
  void load()
}

onMounted(() => {
  void load()
})

defineExpose({ refresh: () => load(true) })
</script>
