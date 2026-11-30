<template>
  <div class="card">
    <div class="flex items-center justify-between border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('dashboard.recentUsage') }}</h2>
      <span class="badge badge-gray">{{ t('dashboard.last7Days') }}</span>
    </div>
    <div class="p-6">
      <div v-if="loading" class="flex items-center justify-center py-12">
        <LoadingSpinner size="lg" />
      </div>
      <div v-else-if="data.length === 0" class="py-8">
        <EmptyState :title="t('dashboard.noUsageRecords')" :description="t('dashboard.startUsingApi')" />
      </div>
      <div v-else class="space-y-3">
        <div
          v-for="log in data"
          :key="log.id"
          class="flex items-center justify-between gap-3 rounded-xl bg-gray-50 p-4 transition-colors hover:bg-gray-100 dark:bg-dark-800/50 dark:hover:bg-dark-800"
        >
          <div class="flex min-w-0 items-center gap-3.5">
            <div
              class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl"
              :class="
                isLoomexAgent(log)
                  ? 'bg-indigo-100 text-indigo-600 dark:bg-indigo-900/40 dark:text-indigo-300'
                  : 'bg-primary-100 text-primary-600 dark:bg-primary-900/30 dark:text-primary-400'
              "
            >
              <Icon name="beaker" size="md" />
            </div>
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-1.5">
                <p class="truncate text-sm font-medium text-gray-900 dark:text-white">{{ log.model }}</p>
                <span
                  v-if="isLoomexAgent(log)"
                  class="inline-flex items-center rounded bg-indigo-100 px-1.5 py-px text-[10px] font-semibold text-indigo-700 dark:bg-indigo-500/20 dark:text-indigo-300"
                >
                  Loomex Agent
                </span>
                <span
                  v-else
                  class="inline-flex items-center rounded bg-slate-200/80 px-1.5 py-px text-[10px] font-medium text-slate-600 dark:bg-dark-700 dark:text-slate-300"
                >
                  API Key
                </span>
              </div>
              <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">
                {{ formatDateTime(log.created_at) }}
                <span v-if="log.api_key?.name" class="ml-1.5 text-gray-400">· {{ log.api_key.name }}</span>
              </p>
            </div>
          </div>
          <div class="shrink-0 text-right">
            <p class="flex items-center justify-end gap-1.5 text-sm font-semibold">
              <span
                v-if="getDiscount(log)"
                class="rounded bg-emerald-100 px-1.5 py-px text-[10px] font-semibold text-emerald-700 dark:bg-emerald-500/20 dark:text-emerald-300"
              >
                {{ formatDiscountZhe(getDiscount(log)!) }}
              </span>
              <span class="text-green-600 dark:text-green-400" :title="t('dashboard.actual')">${{ formatCost(log.actual_cost) }}</span>
              <span
                v-if="log.original_billed_cost && log.original_billed_cost > log.actual_cost"
                class="text-xs font-normal text-gray-400 line-through dark:text-gray-500"
                title="8折前费用"
              >
                ${{ formatCost(log.original_billed_cost) }}
              </span>
              <span v-else class="font-normal text-gray-400 dark:text-gray-500" :title="t('dashboard.standard')">
                / ${{ formatCost(log.total_cost) }}
              </span>
            </p>
            <p class="text-xs text-gray-500 dark:text-dark-400">{{ (log.input_tokens + log.output_tokens).toLocaleString() }} tokens</p>
          </div>
        </div>

        <router-link to="/usage" class="flex items-center justify-center gap-2 py-3 text-sm font-medium text-primary-600 transition-colors hover:text-primary-700 dark:text-primary-400 dark:hover:text-primary-300">
          {{ t('dashboard.viewAllUsage') }}
          <Icon name="arrowRight" size="sm" />
        </router-link>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTime } from '@/utils/format'
import type { UsageLog } from '@/types'

defineProps<{
  data: UsageLog[]
  loading: boolean
}>()
const { t } = useI18n()
const formatCost = (c: number) => c.toFixed(4)

const isLoomexAgent = (log: UsageLog): boolean => {
  if (log.client_source === 'loomex_agent') return true
  if ((log.user_agent || '').toLowerCase().includes('loomex-agent')) return true
  const keyName = (log.api_key?.name || '').trim().toLowerCase()
  return keyName.startsWith('loomex agent') || keyName.startsWith('desktop agent')
}

const getDiscount = (log: UsageLog): number | null => {
  if (typeof log.loomex_agent_discount === 'number' && log.loomex_agent_discount > 0 && log.loomex_agent_discount < 1) {
    return log.loomex_agent_discount
  }
  return null
}

const formatDiscountZhe = (discount: number): string => {
  const zhe = Math.round(discount * 100) / 10
  return `${Number.isInteger(zhe) ? zhe.toFixed(0) : zhe.toFixed(1)}折`
}
</script>
