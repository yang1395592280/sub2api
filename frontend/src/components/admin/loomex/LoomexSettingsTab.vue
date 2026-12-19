<template>
  <div class="space-y-6">
    <!-- 1. Agent Discount & Anti-Cheat Settings -->
    <form class="card space-y-4 p-5" @submit.prevent="saveSettings">
      <div class="flex flex-wrap items-center justify-between gap-2">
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
            step="any"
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
          {{ savingSettings ? '保存中...' : '保存折扣配置' }}
        </button>
        <span v-if="saveMessage" class="text-xs text-emerald-600">{{ saveMessage }}</span>
        <span v-if="saveError" class="text-xs text-red-500">{{ saveError }}</span>
      </div>
    </form>

    <!-- 2. Client Operations Notice & Version Upgrade Policy (Phase 4) -->
    <form class="card space-y-4 p-5" @submit.prevent="saveOpsNotice">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <h2 class="font-semibold">客户端公告与版本升级引导策略</h2>
          <span
            class="rounded-full px-2 py-0.5 text-xs font-medium"
            :class="
              opsNotice.notice_enabled || opsNotice.min_recommend_version || opsNotice.min_force_upgrade_version
                ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
                : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
            "
          >
            {{ opsNotice.notice_enabled ? '公告已开启' : '公告未开启' }}
            <template v-if="opsNotice.min_force_upgrade_version"> · 强升 ≥v{{ opsNotice.min_force_upgrade_version }}</template>
            <template v-else-if="opsNotice.min_recommend_version"> · 建议 ≥v{{ opsNotice.min_recommend_version }}</template>
          </span>
        </div>
        <span class="text-xs text-gray-500">通过 `/api/v1/agent/heartbeat` 可选字段 `ops_notice` 下发，向后兼容旧客户端</span>
      </div>

      <label class="flex items-center gap-2 text-sm">
        <input v-model="opsNotice.notice_enabled" type="checkbox" />
        在客户端顶部展示运营公告横幅
      </label>

      <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <label class="block text-sm">
          公告级别
          <select v-model="opsNotice.notice_level" class="input mt-1">
            <option value="info">普通通知（蓝）</option>
            <option value="warning">重要提醒（橙）</option>
            <option value="critical">紧急公告（红）</option>
          </select>
        </label>
        <label class="block text-sm lg:col-span-2">
          公告标题
          <input v-model.trim="opsNotice.notice_title" class="input mt-1" type="text" placeholder="例如：Loomex Agent v0.2.0 正式发布" />
        </label>
        <label class="block text-sm">
          公告标识 ID（留空自动生成）
          <input v-model.trim="opsNotice.notice_id" class="input mt-1 font-mono text-xs" type="text" placeholder="用于客户端记录已关闭状态" />
        </label>
      </div>

      <label class="block text-sm">
        公告正文
        <textarea
          v-model.trim="opsNotice.notice_body"
          class="input mt-1 w-full"
          rows="2"
          placeholder="简要说明活动、版本更新亮点或维护窗口..."
        />
      </label>

      <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <label class="block text-sm lg:col-span-2">
          跳转链接 URL（可选）
          <input v-model.trim="opsNotice.notice_link_url" class="input mt-1" type="url" placeholder="https://..." />
        </label>
        <label class="block text-sm">
          跳转按钮文案
          <input v-model.trim="opsNotice.notice_link_text" class="input mt-1" type="text" placeholder="立即查看 / 下载新版" />
        </label>
        <label class="block text-sm">
          建议升级最低版本（引导弹窗）
          <input v-model.trim="opsNotice.min_recommend_version" class="input mt-1" type="text" placeholder="如 0.1.90，留空不提示" />
        </label>
      </div>

      <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <label class="block text-sm">
          强制升级最低版本（阻断旧版）
          <input v-model.trim="opsNotice.min_force_upgrade_version" class="input mt-1" type="text" placeholder="如 0.1.60，慎用" />
        </label>
        <label class="block text-sm lg:col-span-3">
          升级提示文案
          <input v-model.trim="opsNotice.upgrade_message" class="input mt-1" type="text" placeholder="检测到新版本，修复了流式断连与缓存问题，建议立即升级。" />
        </label>
      </div>

      <!-- Live Preview Banner -->
      <div
        v-if="opsNotice.notice_enabled && (opsNotice.notice_title || opsNotice.notice_body)"
        class="rounded-xl border px-4 py-3 text-xs"
        :class="
          opsNotice.notice_level === 'critical'
            ? 'border-red-200 bg-red-50 text-red-800 dark:border-red-900/50 dark:bg-red-950/30 dark:text-red-200'
            : opsNotice.notice_level === 'warning'
              ? 'border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-900/50 dark:bg-amber-950/30 dark:text-amber-200'
              : 'border-indigo-200 bg-indigo-50 text-indigo-800 dark:border-indigo-900/50 dark:bg-indigo-950/30 dark:text-indigo-200'
        "
      >
        <div class="font-semibold">[客户端横幅预览] {{ opsNotice.notice_title || '未命名公告' }}</div>
        <div v-if="opsNotice.notice_body" class="mt-0.5">{{ opsNotice.notice_body }}</div>
      </div>

      <div class="flex items-center gap-3">
        <button class="btn btn-primary" :disabled="savingNotice">
          {{ savingNotice ? '保存中...' : '保存公告与升级策略' }}
        </button>
        <span v-if="noticeMessage" class="text-xs text-emerald-600">{{ noticeMessage }}</span>
        <span v-if="noticeError" class="text-xs text-red-500">{{ noticeError }}</span>
      </div>
    </form>

    <!-- 3. Invite Rewards Settings -->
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
                  ? `已开启 · +1次抽奖 + ${inviteConfig.crit_card_count}张暴击卡${inviteConfig.makeup_card_count > 0 ? ` + ${inviteConfig.makeup_card_count}张补签卡` : ''}`
                  : `已开启 · 每次 $${Number((inviteConfig.reward_amount || 0).toFixed(2))}`
                : '已关闭'
            }}
          </span>
        </div>
        <span class="text-xs text-gray-500">好友首次下载并完成对话激活客户端后触发发奖</span>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-3">
        <label class="flex items-center gap-2 text-sm">
          <input v-model="inviteConfig.enabled" type="checkbox" />
          开启邀请好友使用 Loomex Agent 奖励活动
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
          <input v-model.number="inviteConfig.crit_card_count" class="input mt-1" type="number" min="1" max="10" step="1" required />
        </label>
        <label class="block text-sm">
          暴击卡有效期（天）
          <input v-model.number="inviteConfig.crit_card_ttl_days" class="input mt-1" type="number" min="1" max="90" step="1" required />
        </label>
        <label class="block text-sm">
          单张概率加成（%）
          <input v-model.number="inviteConfig.crit_card_prob_boost" class="input mt-1" type="number" min="5" max="100" step="5" required />
        </label>
        <label class="block text-sm">
          中奖暴击倍率（×）
          <input v-model.number="inviteConfig.crit_card_multiplier" class="input mt-1" type="number" min="1" max="5" step="0.1" required />
        </label>
        <label class="block text-sm">
          每次发放补签卡（张）
          <input v-model.number="inviteConfig.makeup_card_count" class="input mt-1" type="number" min="0" max="10" step="1" required />
        </label>
        <label class="block text-sm">
          补签卡有效期（天）
          <input v-model.number="inviteConfig.makeup_card_ttl_days" class="input mt-1" type="number" min="1" max="180" step="1" required />
        </label>
      </div>

      <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <label v-if="inviteConfig.reward_mode === 'welfare'" class="block text-sm">
          单次邀请奖励额度（USD）
          <input v-model.number="inviteConfig.reward_amount" class="input mt-1" type="number" min="0.01" max="500" step="0.01" required />
        </label>
        <label class="block text-sm">
          单人每日奖励上限（次）
          <input v-model.number="inviteConfig.daily_cap" class="input mt-1" type="number" min="1" max="50" step="1" required />
        </label>
        <label class="block text-sm">
          邀请人最低消费门槛（USD）
          <input v-model.number="inviteConfig.inviter_min_usage" class="input mt-1" type="number" min="0" max="10000" step="0.5" required />
        </label>
        <label class="block text-sm">
          好友最低真实对话次数
          <input v-model.number="inviteConfig.invitee_min_requests" class="input mt-1" type="number" min="1" max="50" step="1" required />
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
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import {
  loomexAgentAPI,
  type LoomexAgentInviteConfig,
  type LoomexAgentOpsNotice,
  type LoomexAgentSettings
} from '@/api/loomexAgent'

const settings = reactive<LoomexAgentSettings>({
  discount_enabled: true,
  discount_multiplier: 0.8,
  max_devices_per_user: 5,
  online_ttl_seconds: 120,
  min_discount_version: ''
})
const savingSettings = ref(false)
const saveMessage = ref('')
const saveError = ref('')

const opsNotice = reactive<LoomexAgentOpsNotice>({
  notice_enabled: false,
  notice_id: '',
  notice_level: 'info',
  notice_title: '',
  notice_body: '',
  notice_link_url: '',
  notice_link_text: '',
  min_recommend_version: '',
  min_force_upgrade_version: '',
  upgrade_message: ''
})
const savingNotice = ref(false)
const noticeMessage = ref('')
const noticeError = ref('')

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
const savingInviteConfig = ref(false)
const inviteSaveMessage = ref('')
const inviteSaveError = ref('')

async function load() {
  const [s, inv, notice] = await Promise.all([
    loomexAgentAPI.getSettings(),
    loomexAgentAPI.getInviteConfig(),
    loomexAgentAPI.getOpsNotice()
  ])
  Object.assign(settings, s)
  Object.assign(inviteConfig, inv)
  Object.assign(opsNotice, notice)
}

async function saveSettings() {
  savingSettings.value = true
  saveMessage.value = ''
  saveError.value = ''
  try {
    const saved = await loomexAgentAPI.saveSettings({ ...settings })
    Object.assign(settings, saved)
    saveMessage.value = '折扣与防作弊配置已保存'
  } catch (err: any) {
    saveError.value = err?.response?.data?.message || err?.message || '保存失败'
  } finally {
    savingSettings.value = false
  }
}

async function saveOpsNotice() {
  savingNotice.value = true
  noticeMessage.value = ''
  noticeError.value = ''
  try {
    const saved = await loomexAgentAPI.saveOpsNotice({ ...opsNotice })
    Object.assign(opsNotice, saved)
    noticeMessage.value = '客户端公告与升级策略已生效'
  } catch (err: any) {
    noticeError.value = err?.response?.data?.message || err?.message || '保存失败'
  } finally {
    savingNotice.value = false
  }
}

async function saveInviteConfig() {
  savingInviteConfig.value = true
  inviteSaveMessage.value = ''
  inviteSaveError.value = ''
  try {
    const saved = await loomexAgentAPI.saveInviteConfig({ ...inviteConfig })
    Object.assign(inviteConfig, saved)
    inviteSaveMessage.value = '邀请奖励配置已保存'
  } catch (err: any) {
    inviteSaveError.value = err?.response?.data?.message || err?.message || '保存失败'
  } finally {
    savingInviteConfig.value = false
  }
}

onMounted(() => {
  void load()
})

defineExpose({ refresh: load })
</script>
