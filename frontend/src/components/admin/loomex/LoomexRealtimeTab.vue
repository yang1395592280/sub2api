<template>
  <div class="space-y-6">
    <!-- Top KPI Row -->
    <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-5">
      <div class="card p-5">
        <div class="flex items-center justify-between text-xs text-gray-500">
          <span>当前在线用户 / 设备</span>
          <span class="rounded-full bg-emerald-100 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300">
            峰值 {{ overview?.peak_users_24h ?? 0 }}人 / {{ overview?.peak_devices_24h ?? 0 }}台
          </span>
        </div>
        <div class="mt-2 flex items-baseline gap-2">
          <span class="text-3xl font-bold text-emerald-600">{{ onlineStats?.online_users ?? 0 }}</span>
          <span class="text-sm text-gray-400">人 · {{ onlineStats?.online_devices ?? 0 }} 台在线</span>
        </div>
        <div class="mt-1 text-xs text-gray-400">
          桌面 {{ overview?.desktop_online_devices ?? 0 }} · 远程 WS：PC {{ overview?.ws_pc_count ?? 0 }} · 配对 {{ overview?.ws_paired_users ?? 0 }} 户
        </div>
      </div>

      <div class="card p-5">
        <div class="flex items-center justify-between text-xs text-gray-500">
          <span>手机 App 在线 / 历史</span>
          <span class="rounded-full bg-sky-100 px-2 py-0.5 text-[11px] font-medium text-sky-700 dark:bg-sky-900/40 dark:text-sky-300">
            历史峰值 {{ overview?.peak_mobile_devices_all_time ?? overview?.peak_mobile_devices_24h ?? 0 }} 台
          </span>
        </div>
        <div class="mt-2 flex items-baseline gap-2">
          <span class="text-3xl font-bold text-sky-600 dark:text-sky-400">{{ overview?.mobile_online_devices ?? 0 }}</span>
          <span class="text-sm text-gray-400">台在线 · {{ overview?.mobile_online_users ?? 0 }} 人</span>
        </div>
        <div class="mt-1 flex flex-wrap gap-1.5 text-xs text-gray-400">
          <span>历史累计 {{ (assets?.mobile_total_users ?? 0).toLocaleString() }} 人 / {{ (assets?.mobile_total_devices ?? 0).toLocaleString() }} 台</span>
          <span>· 今日活跃 {{ assets?.mobile_active_users_today ?? 0 }}</span>
          <span>· 7日 {{ assets?.mobile_active_users_7d ?? 0 }}</span>
        </div>
      </div>

      <div class="card p-5">
        <div class="text-xs text-gray-500">设备资产全貌（累计装机 / 新增）</div>
        <div class="mt-2 flex items-baseline gap-2">
          <span class="text-3xl font-bold">{{ (assets?.total_devices ?? 0).toLocaleString() }}</span>
          <span class="text-xs text-gray-400">台（{{ (assets?.total_users ?? 0).toLocaleString() }} 账号）</span>
        </div>
        <div class="mt-1 flex flex-wrap gap-2 text-xs text-gray-500">
          <span class="text-emerald-600 dark:text-emerald-400">今日 +{{ assets?.new_devices_today ?? 0 }}</span>
          <span>· 7日活跃 {{ assets?.active_devices_7d ?? 0 }}</span>
          <span class="text-amber-600 dark:text-amber-400">· 沉睡 {{ assets?.dormant_devices_14d ?? 0 }}</span>
        </div>
      </div>

      <div class="card p-5">
        <div class="text-xs text-gray-500">版本升级覆盖率</div>
        <div class="mt-2 flex items-baseline gap-2">
          <span class="text-3xl font-bold text-indigo-600 dark:text-indigo-400">
            {{ (versionHealth?.latest_coverage_pct ?? 0).toFixed(1) }}%
          </span>
          <span class="text-xs text-gray-400">
            最新 {{ versionHealth?.latest_version ? `v${versionHealth.latest_version}` : '检测中' }}
          </span>
        </div>
        <div class="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
          <div
            class="h-full rounded-full bg-indigo-500 transition-all"
            :style="{ width: `${Math.min(100, Math.max(0, versionHealth?.latest_coverage_pct ?? 0))}%` }"
          />
        </div>
        <div class="mt-1 text-xs text-gray-400">
          无折扣低版本：
          <span :class="(versionHealth?.below_min_discount_count ?? 0) > 0 ? 'font-medium text-amber-600' : ''">
            {{ versionHealth?.below_min_discount_count ?? 0 }} 台 ({{ (versionHealth?.below_min_discount_pct ?? 0).toFixed(1) }}%)
          </span>
        </div>
      </div>

      <div class="card p-5">
        <div class="text-xs text-gray-500">Agent 专属折扣策略</div>
        <div class="mt-2 flex items-baseline gap-2">
          <span
            class="text-2xl font-bold"
            :class="onlineStats?.settings.discount_enabled ? 'text-primary-600' : 'text-gray-400'"
          >
            {{
              onlineStats?.settings.discount_enabled
                ? `${(onlineStats.settings.discount_multiplier * 10).toFixed(1)} 折`
                : '已关闭'
            }}
          </span>
          <span class="text-xs text-gray-500">
            单号上限 {{ onlineStats?.settings.max_devices_per_user ?? 5 }} 台
          </span>
        </div>
        <div class="mt-1 text-xs text-gray-400">
          最低折扣版本：{{ onlineStats?.settings.min_discount_version ? `v${onlineStats.settings.min_discount_version}` : '不限' }}
          · 心跳 {{ onlineStats?.settings.online_ttl_seconds ?? 120 }}s
        </div>
      </div>
    </div>

    <!-- Online Concurrency Chart & Platform/Version Charts -->
    <div class="grid gap-4 lg:grid-cols-3">
      <section class="card space-y-3 p-5 lg:col-span-2">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 class="font-semibold">实时在线趋势曲线</h2>
            <p class="text-xs text-gray-500">每 5 分钟采样一次在线用户数、在线设备数与远程 WebSocket 连接</p>
          </div>
          <div class="flex items-center gap-1.5">
            <button
              v-for="h in [6, 24, 72, 168]"
              :key="h"
              type="button"
              class="rounded-lg px-2.5 py-1 text-xs font-medium transition-colors"
              :class="
                hours === h
                  ? 'bg-primary-600 text-white'
                  : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-300'
              "
              @click="changeHours(h)"
            >
              {{ h >= 24 ? `${h / 24}天` : `${h}小时` }}
            </button>
          </div>
        </div>
        <div class="h-64">
          <Line v-if="snapshotChartData.labels.length > 0" :data="snapshotChartData" :options="lineOptions" />
          <div v-else class="flex h-full items-center justify-center text-sm text-gray-400">暂无采样快照</div>
        </div>
      </section>

      <section class="card space-y-3 p-5">
        <div>
          <h2 class="font-semibold">30日活跃设备平台 / 架构</h2>
          <p class="text-xs text-gray-500">按 OS + CPU 架构分布，辅助打包与适配决策</p>
        </div>
        <div class="h-52">
          <Doughnut v-if="osArchChartData.labels.length > 0" :data="osArchChartData" :options="doughnutOptions" />
          <div v-else class="flex h-full items-center justify-center text-sm text-gray-400">暂无活跃设备</div>
        </div>
        <div class="flex flex-wrap gap-1.5 pt-1">
          <span
            v-for="[os, cnt] in platformEntries"
            :key="os"
            class="rounded-full bg-gray-100 px-2.5 py-0.5 text-[11px] font-medium dark:bg-dark-700"
          >
            在线 {{ os }}: {{ cnt }}
          </span>
        </div>
      </section>
    </div>

    <!-- Version Distribution Strip -->
    <section class="card space-y-3 p-5">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h2 class="font-semibold">客户端版本分布（在线 vs 7日活跃）</h2>
        <span class="text-xs text-gray-500">橙色标记表示低于最低折扣版本（无法享受专属折扣）</span>
      </div>
      <div v-if="versionEntries.length === 0" class="text-sm text-gray-400">暂无在线设备</div>
      <div v-else class="flex flex-wrap gap-2">
        <span
          v-for="[ver, count] in versionEntries"
          :key="ver"
          class="rounded-full px-3 py-1 text-xs font-medium"
          :class="versionBadgeClass(ver)"
        >
          v{{ ver }}：{{ count }} 台在线
          <template v-if="assets?.version_all_7d?.[ver]">
            （7日 {{ assets.version_all_7d[ver] }}）
          </template>
        </span>
      </div>
    </section>

    <!-- Device Control Table (Online / All Devices Switch + Search + Kick) -->
    <section class="card space-y-4 p-5">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex flex-wrap items-center gap-2">
          <h2 class="font-semibold">设备实时监控与管控</h2>
          <div class="flex rounded-lg bg-gray-100 p-0.5 text-xs dark:bg-dark-700">
            <button
              type="button"
              class="rounded-md px-2.5 py-1 font-medium transition-colors"
              :class="viewMode === 'online' ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-600 dark:text-white' : 'text-gray-500'"
              @click="viewMode = 'online'"
            >
              当前在线 ({{ onlineStats?.online_devices ?? 0 }})
            </button>
            <button
              type="button"
              class="rounded-md px-2.5 py-1 font-medium transition-colors"
              :class="viewMode === 'all' ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-600 dark:text-white' : 'text-gray-500'"
              @click="switchToAllDevices"
            >
              全量设备 ({{ assets?.total_devices ?? 0 }})
            </button>
          </div>
          <span
            v-if="multiDeviceUserCount > 0 && viewMode === 'online'"
            class="rounded-full bg-blue-100 px-2.5 py-0.5 text-xs font-medium text-blue-700 dark:bg-blue-900/40 dark:text-blue-300"
          >
            {{ multiDeviceUserCount }} 个账号多设备在线
          </span>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <input
            v-model.trim="keyword"
            class="input !w-48 !py-1.5 text-xs"
            placeholder="搜邮箱 / 设备名 / IP / ID"
            @keyup.enter="viewMode === 'all' && loadAllDevices(1)"
          />
          <select
            v-model="osFilter"
            class="input !w-28 !py-1.5 text-xs"
            @change="viewMode === 'all' && loadAllDevices(1)"
          >
            <option value="">全部系统</option>
            <option value="windows">Windows</option>
            <option value="macos">macOS</option>
            <option value="linux">Linux</option>
            <option value="ios">iOS 手机端</option>
            <option value="android">Android 手机端</option>
          </select>
          <select v-if="viewMode === 'online'" v-model="deviceSortMode" class="input !w-auto !py-1.5 text-xs">
            <option value="user_devices_desc">多设备优先</option>
            <option value="user_id_asc">按用户 ID</option>
            <option value="version_desc">按版本降序</option>
            <option value="last_seen_desc">按最近心跳</option>
          </select>
          <button
            v-if="viewMode === 'all'"
            type="button"
            class="btn btn-secondary !py-1.5 text-xs"
            @click="loadAllDevices(1)"
          >
            查询
          </button>
        </div>
      </div>

      <!-- Online Table -->
      <div v-if="viewMode === 'online'" class="overflow-x-auto">
        <table class="w-full text-left text-sm">
          <thead>
            <tr class="text-xs text-gray-500">
              <th class="p-2">用户</th>
              <th class="p-2">设备名 / ID</th>
              <th class="p-2">系统 / 架构</th>
              <th class="p-2">版本</th>
              <th class="p-2">远程状态</th>
              <th class="p-2">IP</th>
              <th class="p-2">最近心跳</th>
              <th class="p-2 text-right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="filteredOnlineDevices.length === 0">
              <td colspan="8" class="p-6 text-center text-gray-400">暂无匹配的在线设备</td>
            </tr>
            <tr
              v-for="(d, idx) in filteredOnlineDevices"
              :key="`${d.user_id}:${d.device_id}`"
              class="border-t dark:border-dark-600"
              :class="idx > 0 && filteredOnlineDevices[idx - 1].user_id === d.user_id ? 'bg-gray-50/60 dark:bg-dark-700/30' : ''"
            >
              <td class="p-2">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span class="font-medium">{{ d.user_email || `User #${d.user_id}` }}</span>
                  <span
                    class="rounded-full px-2 py-0.5 text-[11px] font-medium"
                    :class="
                      (d.user_online_count || 1) > 1
                        ? 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300'
                        : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
                    "
                  >
                    {{ d.user_online_count || 1 }} 台在线
                  </span>
                </div>
                <div class="text-xs text-gray-400">ID: {{ d.user_id }}</div>
              </td>
              <td class="p-2">
                <div>{{ d.device_name || '-' }}</div>
                <div class="font-mono text-xs text-gray-400">{{ d.device_id }}</div>
              </td>
              <td class="p-2 text-xs">{{ d.os }} / {{ d.arch }}</td>
              <td class="p-2">
                <span class="rounded px-2 py-0.5 font-mono text-xs" :class="versionBadgeClass(d.app_version)">
                  v{{ d.app_version || '-' }}
                </span>
              </td>
              <td class="p-2 text-xs">
                <span
                  v-if="d.ws_connected"
                  class="rounded-full bg-emerald-100 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300"
                >
                  WS 已连
                </span>
                <span v-else class="text-gray-400">仅心跳</span>
              </td>
              <td class="p-2 font-mono text-xs">{{ d.ip || '-' }}</td>
              <td class="p-2 text-xs text-gray-500">{{ formatDateTime(d.last_seen_at) }}</td>
              <td class="p-2 text-right">
                <button
                  type="button"
                  class="rounded-md border border-red-200 px-2.5 py-1 text-xs text-red-600 hover:bg-red-50 dark:border-red-900/50 dark:text-red-400 dark:hover:bg-red-950/30"
                  :disabled="kickingKey === `${d.user_id}:${d.device_id}`"
                  @click="handleKick(d.user_id, d.device_id, d.user_email || `#${d.user_id}`)"
                >
                  {{ kickingKey === `${d.user_id}:${d.device_id}` ? '处理中...' : '强制下线' }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- All Devices Paginated Table -->
      <div v-else class="space-y-3">
        <div class="overflow-x-auto">
          <table class="w-full text-left text-sm">
            <thead>
              <tr class="text-xs text-gray-500">
                <th class="p-2">用户</th>
                <th class="p-2">设备 / 硬件指纹</th>
                <th class="p-2">系统 / 版本</th>
                <th class="p-2">状态</th>
                <th class="p-2">最近 IP</th>
                <th class="p-2">首次装机 / 最近心跳</th>
                <th class="p-2 text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="allDevicesLoading">
                <td colspan="7" class="p-6 text-center text-gray-400">加载全量设备列表...</td>
              </tr>
              <tr v-else-if="allDevices.length === 0">
                <td colspan="7" class="p-6 text-center text-gray-400">暂无匹配设备</td>
              </tr>
              <tr v-for="d in allDevices" :key="d.id" class="border-t dark:border-dark-600">
                <td class="p-2">
                  <div class="font-medium">{{ d.user_email || d.username || `User #${d.user_id}` }}</div>
                  <div class="text-xs text-gray-400">ID: {{ d.user_id }}</div>
                </td>
                <td class="p-2">
                  <div>{{ d.device_name || '-' }}</div>
                  <div class="font-mono text-[11px] text-gray-400">
                    {{ d.device_id }}
                    <span v-if="d.hardware_hash"> · HW: {{ truncateHash(d.hardware_hash, 6) }}</span>
                  </div>
                </td>
                <td class="p-2 text-xs">
                  <div>{{ d.os || '-' }} / {{ d.arch || '-' }}</div>
                  <div class="font-mono text-gray-500">v{{ d.app_version || '-' }}</div>
                </td>
                <td class="p-2 text-xs">
                  <span
                    class="rounded-full px-2 py-0.5 text-[11px] font-medium"
                    :class="
                      d.online
                        ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
                        : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
                    "
                  >
                    {{ d.online ? (d.ws_connected ? '在线 + WS' : '在线') : '离线' }}
                  </span>
                </td>
                <td class="p-2 font-mono text-xs">{{ d.last_ip || '-' }}</td>
                <td class="p-2 text-xs text-gray-500">
                  <div>装机：{{ formatShortTime(d.created_at) }}</div>
                  <div>活跃：{{ formatShortTime(d.last_seen_at) }}</div>
                </td>
                <td class="p-2 text-right">
                  <button
                    v-if="d.online"
                    type="button"
                    class="rounded-md border border-red-200 px-2.5 py-1 text-xs text-red-600 hover:bg-red-50 dark:border-red-900/50 dark:text-red-400"
                    :disabled="kickingKey === `${d.user_id}:${d.device_id}`"
                    @click="handleKick(d.user_id, d.device_id, d.user_email || `#${d.user_id}`)"
                  >
                    踢下线
                  </button>
                  <span v-else class="text-xs text-gray-400">-</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="flex items-center justify-between text-xs text-gray-500">
          <span>共 {{ allDevicesTotal }} 台历史设备</span>
          <div class="flex items-center gap-2">
            <button
              type="button"
              class="btn btn-secondary !py-1 text-xs"
              :disabled="allDevicesPage <= 1 || allDevicesLoading"
              @click="loadAllDevices(allDevicesPage - 1)"
            >
              上一页
            </button>
            <span>{{ allDevicesPage }} / {{ Math.max(1, Math.ceil(allDevicesTotal / 20)) }}</span>
            <button
              type="button"
              class="btn btn-secondary !py-1 text-xs"
              :disabled="allDevicesPage * 20 >= allDevicesTotal || allDevicesLoading"
              @click="loadAllDevices(allDevicesPage + 1)"
            >
              下一页
            </button>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Line, Doughnut } from 'vue-chartjs'
import {
  Chart as ChartJS,
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  ArcElement,
  Title,
  Tooltip,
  Legend,
  Filler
} from 'chart.js'
import {
  loomexAgentAPI,
  type LoomexAgentAdminDeviceItem,
  type LoomexAgentRealtimeOverview
} from '@/api/loomexAgent'
import {
  CHART_PALETTE,
  compareSemverDesc,
  formatDateTime,
  formatShortTime,
  truncateHash
} from './formatters'

ChartJS.register(CategoryScale, LinearScale, PointElement, LineElement, ArcElement, Title, Tooltip, Legend, Filler)

const emit = defineEmits<{ (e: 'loaded', overview: LoomexAgentRealtimeOverview): void }>()

const hours = ref(24)
const overview = ref<LoomexAgentRealtimeOverview | null>(null)
const loading = ref(false)
const viewMode = ref<'online' | 'all'>('online')
const keyword = ref('')
const osFilter = ref('')
const deviceSortMode = ref<'user_devices_desc' | 'user_id_asc' | 'version_desc' | 'last_seen_desc'>('user_devices_desc')
const kickingKey = ref('')

const allDevices = ref<LoomexAgentAdminDeviceItem[]>([])
const allDevicesTotal = ref(0)
const allDevicesPage = ref(1)
const allDevicesLoading = ref(false)

const onlineStats = computed(() => overview.value?.online_stats ?? null)
const assets = computed(() => overview.value?.assets ?? null)
const versionHealth = computed(() => overview.value?.version_health ?? null)

const platformEntries = computed(() =>
  Object.entries(onlineStats.value?.platform_breakdown || {}).sort((a, b) => b[1] - a[1])
)
const versionEntries = computed(() =>
  Object.entries(onlineStats.value?.version_breakdown || {}).sort((a, b) => compareSemverDesc(a[0], b[0]))
)

const multiDeviceUserCount = computed(() => {
  const counts = new Map<number, number>()
  for (const d of onlineStats.value?.devices || []) {
    counts.set(d.user_id, (counts.get(d.user_id) || 0) + 1)
  }
  let n = 0
  for (const c of counts.values()) {
    if (c > 1) n++
  }
  return n
})

function isBelowMinDiscountVersion(ver?: string): boolean {
  const minVer = onlineStats.value?.settings.min_discount_version
  if (!minVer || !ver) return false
  return compareSemverDesc(ver, minVer) > 0
}

function versionBadgeClass(ver?: string): string {
  if (isBelowMinDiscountVersion(ver)) {
    return 'bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-300'
  }
  const latest = versionHealth.value?.latest_version
  if (latest && ver && compareSemverDesc(ver, latest) <= 0) {
    return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
  }
  return 'bg-gray-100 text-gray-700 dark:bg-dark-700 dark:text-gray-300'
}

const filteredOnlineDevices = computed(() => {
  const kw = keyword.value.toLowerCase()
  const osVal = osFilter.value.toLowerCase()
  const list = [...(onlineStats.value?.devices || [])].filter((d) => {
    if (osVal && (d.os || '').toLowerCase() !== osVal) return false
    if (!kw) return true
    return (
      (d.user_email || '').toLowerCase().includes(kw) ||
      (d.device_name || '').toLowerCase().includes(kw) ||
      (d.device_id || '').toLowerCase().includes(kw) ||
      (d.ip || '').toLowerCase().includes(kw) ||
      String(d.user_id).includes(kw)
    )
  })
  list.sort((a, b) => {
    if (deviceSortMode.value === 'last_seen_desc') {
      return new Date(b.last_seen_at).getTime() - new Date(a.last_seen_at).getTime()
    }
    if (deviceSortMode.value === 'version_desc') {
      const cmp = compareSemverDesc(a.app_version || '', b.app_version || '')
      if (cmp !== 0) return cmp
    }
    if (deviceSortMode.value === 'user_devices_desc') {
      const diff = (b.user_online_count || 1) - (a.user_online_count || 1)
      if (diff !== 0) return diff
    }
    if (a.user_id !== b.user_id) return a.user_id - b.user_id
    return a.device_id.localeCompare(b.device_id)
  })
  return list
})

const snapshotChartData = computed(() => {
  const snaps = overview.value?.snapshots || []
  return {
    labels: snaps.map((s) => formatShortTime(s.sampled_at)),
    datasets: [
      {
        label: '在线用户数',
        data: snaps.map((s) => s.online_users),
        borderColor: '#10b981',
        backgroundColor: 'rgba(16, 185, 129, 0.15)',
        fill: true,
        tension: 0.3,
        pointRadius: snaps.length > 40 ? 0 : 2.5
      },
      {
        label: '在线设备数',
        data: snaps.map((s) => s.online_devices),
        borderColor: '#4f46e5',
        backgroundColor: 'rgba(79, 70, 229, 0.08)',
        fill: false,
        tension: 0.3,
        pointRadius: snaps.length > 40 ? 0 : 2.5
      },
      {
        label: '手机 App 在线',
        data: snaps.map((s) => Math.max(s.mobile_online_devices || 0, s.ws_mobile_count || 0)),
        borderColor: '#0284c7',
        backgroundColor: 'rgba(2, 132, 199, 0.12)',
        fill: true,
        tension: 0.3,
        pointRadius: snaps.length > 40 ? 0 : 2.5
      },
      {
        label: '远程 WS 连接',
        data: snaps.map((s) => (s.ws_pc_count || 0) + (s.ws_mobile_count || 0)),
        borderColor: '#f59e0b',
        borderDash: [4, 4],
        fill: false,
        tension: 0.3,
        pointRadius: 0
      }
    ]
  }
})

const osArchChartData = computed(() => {
  const entries = Object.entries(assets.value?.os_arch_breakdown || {}).sort((a, b) => b[1] - a[1])
  return {
    labels: entries.map(([k]) => k),
    datasets: [
      {
        data: entries.map(([, v]) => v),
        backgroundColor: entries.map((_, i) => CHART_PALETTE[i % CHART_PALETTE.length]),
        borderWidth: 0
      }
    ]
  }
})

const lineOptions = {
  responsive: true,
  maintainAspectRatio: false,
  interaction: { mode: 'index' as const, intersect: false },
  plugins: { legend: { position: 'top' as const, labels: { boxWidth: 12, font: { size: 11 } } } },
  scales: {
    x: { ticks: { maxTicksLimit: 8, font: { size: 10 } }, grid: { display: false } },
    y: { beginAtZero: true, ticks: { precision: 0, font: { size: 10 } } }
  }
}

const doughnutOptions = {
  responsive: true,
  maintainAspectRatio: false,
  plugins: { legend: { position: 'right' as const, labels: { boxWidth: 10, font: { size: 11 } } } }
}

async function load() {
  loading.value = true
  try {
    const res = await loomexAgentAPI.getRealtimeOverview(hours.value)
    overview.value = res
    emit('loaded', res)
  } finally {
    loading.value = false
  }
}

function changeHours(h: number) {
  hours.value = h
  void load()
}

async function loadAllDevices(page = 1) {
  allDevicesLoading.value = true
  allDevicesPage.value = page
  try {
    const res = await loomexAgentAPI.listAllDevices({
      keyword: keyword.value || undefined,
      os: osFilter.value || undefined,
      page,
      page_size: 20
    })
    allDevices.value = res.items || []
    allDevicesTotal.value = res.total || 0
  } finally {
    allDevicesLoading.value = false
  }
}

function switchToAllDevices() {
  viewMode.value = 'all'
  if (allDevices.value.length === 0) {
    void loadAllDevices(1)
  }
}

async function handleKick(userId: number, deviceId: string, label: string) {
  if (!window.confirm(`确定强制下线 ${label} 的设备 ${deviceId} 吗？客户端需要重新建立会话。`)) return
  const key = `${userId}:${deviceId}`
  kickingKey.value = key
  try {
    await loomexAgentAPI.kickDevice(userId, deviceId)
    await load()
    if (viewMode.value === 'all') {
      await loadAllDevices(allDevicesPage.value)
    }
  } finally {
    kickingKey.value = ''
  }
}

onMounted(() => {
  void load()
})

defineExpose({ refresh: load })
</script>
