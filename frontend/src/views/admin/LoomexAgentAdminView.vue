<template>
  <AppLayout>
    <div class="space-y-6">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 class="text-2xl font-bold">Loomex Agent 运营与统计中心</h1>
          <p class="mt-1 text-sm text-gray-500">
            实时设备监控、增长留存、商业化补贴 ROI、裂变风控、远程生态质量与运营触达配置
          </p>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button
            v-for="tab in tabs"
            :key="tab.key"
            type="button"
            class="btn"
            :class="activeTab === tab.key ? 'btn-primary' : 'btn-secondary'"
            @click="activeTab = tab.key"
          >
            {{ tab.label }}
            <span
              v-if="tab.key === 'ecosystem' && pendingFeedbacks > 0"
              class="ml-1.5 rounded-full bg-amber-500 px-1.5 py-0.2 text-[10px] font-semibold text-white"
            >
              {{ pendingFeedbacks }}
            </span>
          </button>
          <button type="button" class="btn btn-secondary" :disabled="refreshing" @click="refreshActive">
            {{ refreshing ? '刷新中...' : '刷新' }}
          </button>
        </div>
      </div>

      <LoomexRealtimeTab v-if="activeTab === 'realtime'" ref="realtimeRef" />
      <LoomexGrowthTab v-else-if="activeTab === 'growth'" ref="growthRef" />
      <LoomexAnalyticsTab v-else-if="activeTab === 'analytics'" ref="analyticsRef" />
      <LoomexRiskInviteTab v-else-if="activeTab === 'risk'" ref="riskRef" />
      <LoomexEcosystemTab
        v-else-if="activeTab === 'ecosystem'"
        ref="ecosystemRef"
        @counts-updated="onEcoCountsUpdated"
      />
      <LoomexBriefingTab v-else-if="activeTab === 'briefings'" ref="briefingRef" />
      <LoomexSettingsTab v-else-if="activeTab === 'settings'" ref="settingsRef" />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import { loomexAgentAPI } from '@/api/loomexAgent'
import LoomexRealtimeTab from '@/components/admin/loomex/LoomexRealtimeTab.vue'
import LoomexGrowthTab from '@/components/admin/loomex/LoomexGrowthTab.vue'
import LoomexAnalyticsTab from '@/components/admin/loomex/LoomexAnalyticsTab.vue'
import LoomexRiskInviteTab from '@/components/admin/loomex/LoomexRiskInviteTab.vue'
import LoomexEcosystemTab from '@/components/admin/loomex/LoomexEcosystemTab.vue'
import LoomexBriefingTab from '@/components/admin/loomex/LoomexBriefingTab.vue'
import LoomexSettingsTab from '@/components/admin/loomex/LoomexSettingsTab.vue'

type TabKey = 'realtime' | 'growth' | 'analytics' | 'risk' | 'ecosystem' | 'briefings' | 'settings'

const tabs: Array<{ key: TabKey; label: string }> = [
  { key: 'realtime', label: '实时监控' },
  { key: 'growth', label: '增长与留存' },
  { key: 'analytics', label: '消费与补贴' },
  { key: 'risk', label: '裂变与风控' },
  { key: 'ecosystem', label: '生态与质量' },
  { key: 'briefings', label: '每日简讯' },
  { key: 'settings', label: '运营配置' }
]

const activeTab = ref<TabKey>('realtime')
const refreshing = ref(false)
const pendingFeedbacks = ref(0)

const realtimeRef = ref<InstanceType<typeof LoomexRealtimeTab> | null>(null)
const growthRef = ref<InstanceType<typeof LoomexGrowthTab> | null>(null)
const analyticsRef = ref<InstanceType<typeof LoomexAnalyticsTab> | null>(null)
const riskRef = ref<InstanceType<typeof LoomexRiskInviteTab> | null>(null)
const ecosystemRef = ref<InstanceType<typeof LoomexEcosystemTab> | null>(null)
const briefingRef = ref<InstanceType<typeof LoomexBriefingTab> | null>(null)
const settingsRef = ref<InstanceType<typeof LoomexSettingsTab> | null>(null)

let pollTimer: number | null = null

function onEcoCountsUpdated(payload: { pendingFeedbacks: number; totalPlugins: number }) {
  pendingFeedbacks.value = payload.pendingFeedbacks
}

async function refreshActive() {
  refreshing.value = true
  try {
    switch (activeTab.value) {
      case 'realtime':
        await realtimeRef.value?.refresh()
        break
      case 'growth':
        await growthRef.value?.refresh()
        break
      case 'analytics':
        await analyticsRef.value?.refresh()
        break
      case 'risk':
        await riskRef.value?.refresh()
        break
      case 'ecosystem':
        await ecosystemRef.value?.refresh()
        break
      case 'briefings':
        await briefingRef.value?.refresh()
        break
      case 'settings':
        await settingsRef.value?.refresh()
        break
    }
  } finally {
    refreshing.value = false
  }
}

onMounted(() => {
  // Fetch pending feedback badge count once on entry.
  void loomexAgentAPI
    .listFeedbacks({ status: 'pending', page: 1, page_size: 1 })
    .then((res) => {
      pendingFeedbacks.value = res.total || 0
    })
    .catch(() => {})

  pollTimer = window.setInterval(() => {
    if (activeTab.value === 'realtime') {
      void realtimeRef.value?.refresh()
    }
  }, 15000)
})

onUnmounted(() => {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
})
</script>
