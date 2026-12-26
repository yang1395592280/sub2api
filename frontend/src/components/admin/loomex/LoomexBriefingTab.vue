<template>
  <div class="space-y-6">
    <!-- Status & Quick Trigger Banner -->
    <div class="card p-5">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div class="flex items-center gap-2">
            <h2 class="font-semibold">AI 每日简讯引擎（内置 Horizon 风格流水线）</h2>
            <span
              class="rounded-full px-2 py-0.5 text-xs font-medium"
              :class="
                status.running
                  ? 'bg-sky-100 text-sky-700 dark:bg-sky-900/40 dark:text-sky-300'
                  : config.enabled
                    ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
                    : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
              "
            >
              {{ status.running ? '生成中...' : config.enabled ? `定时开启 · 每日 ${config.schedule_time}` : '定时未开启' }}
            </span>
          </div>
          <p class="mt-1 text-xs text-gray-500">
            每日一次由服务端统一聚合 HN / GitHub / RSS / Reddit / Telegram，经 AI 评分去重与深度拆解后下发至全站 Loomex Agent「消息中心」。
          </p>
        </div>
        <div class="flex items-center gap-2">
          <button
            type="button"
            class="btn btn-primary"
            :disabled="status.running || triggering"
            @click="triggerNow"
          >
            {{ status.running || triggering ? '正在生成...' : '立即生成今日简讯' }}
          </button>
        </div>
      </div>

      <div class="mt-4 grid gap-3 sm:grid-cols-4">
        <div class="rounded-lg border border-gray-200/80 p-3 dark:border-dark-700">
          <div class="text-xs text-gray-500">当前状态</div>
          <div class="mt-1 truncate text-sm font-medium">
            {{ status.running ? status.stage || '运行中' : status.last_error ? '上次失败' : status.last_success_at ? '运行正常' : '尚未执行' }}
          </div>
        </div>
        <div class="rounded-lg border border-gray-200/80 p-3 dark:border-dark-700">
          <div class="text-xs text-gray-500">最近成功期号</div>
          <div class="mt-1 text-sm font-medium">{{ status.last_briefing_date || '—' }}</div>
        </div>
        <div class="rounded-lg border border-gray-200/80 p-3 dark:border-dark-700">
          <div class="text-xs text-gray-500">上次筛选漏斗</div>
          <div class="mt-1 text-sm font-medium">
            {{ status.last_raw_count > 0 ? `${status.last_raw_count} 条 → 精选 ${status.last_selected_count} 条` : '—' }}
          </div>
        </div>
        <div class="rounded-lg border border-gray-200/80 p-3 dark:border-dark-700">
          <div class="text-xs text-gray-500">上次 Token 消耗</div>
          <div class="mt-1 font-mono text-sm font-medium">
            {{
              status.last_prompt_tokens + status.last_completion_tokens > 0
                ? `${Math.round((status.last_prompt_tokens + status.last_completion_tokens) / 1000)}K (${status.last_prompt_tokens} in / ${status.last_completion_tokens} out)`
                : '—'
            }}
          </div>
        </div>
      </div>

      <div v-if="status.last_error" class="mt-3 rounded-lg bg-red-50 px-3 py-2 text-xs text-red-600 dark:bg-red-900/20 dark:text-red-300">
        最近错误：{{ status.last_error }}
      </div>
      <div v-if="triggerMessage" class="mt-2 text-xs text-emerald-600">{{ triggerMessage }}</div>
      <div v-if="triggerError" class="mt-2 text-xs text-red-500">{{ triggerError }}</div>
    </div>

    <!-- Config Form -->
    <form class="card space-y-5 p-5" @submit.prevent="saveConfig">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h3 class="font-semibold">调度、模型与信源配置</h3>
        <label class="flex items-center gap-2 text-sm font-medium">
          <input v-model="form.enabled" type="checkbox" />
          开启每日自动定时生成与下发
        </label>
      </div>

      <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <label class="block text-sm">
          每日执行时间（HH:MM）
          <input v-model.trim="form.schedule_time" class="input mt-1" type="text" placeholder="08:00" required />
        </label>
        <label class="block text-sm">
          时区
          <input v-model.trim="form.timezone" class="input mt-1" type="text" placeholder="Asia/Shanghai" />
        </label>
        <label class="block text-sm">
          每日精选条数（3~20）
          <input v-model.number="form.max_items" class="input mt-1" type="number" min="3" max="20" />
        </label>
        <label class="block text-sm">
          入围分数红线（1~9.5）
          <input v-model.number="form.min_score" class="input mt-1" type="number" min="1" max="9.5" step="0.5" />
        </label>
      </div>

      <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <label class="block text-sm sm:col-span-2">
          OpenAI 兼容 API Base URL（默认直连本机中转站）
          <input
            v-model.trim="form.api_base_url"
            class="input mt-1 font-mono text-xs"
            type="text"
            autocomplete="off"
            spellcheck="false"
            placeholder="http://127.0.0.1:8318/v1"
          />
        </label>
        <label class="block text-sm sm:col-span-2">
          <span class="flex items-center justify-between gap-2">
            <span>API Key（{{ config.has_api_key ? `已配置：${config.api_key_masked}，留空保持不变` : '未配置' }}）</span>
            <button
              v-if="apiKeyInput"
              type="button"
              class="text-xs font-normal text-primary-600 hover:underline dark:text-primary-400"
              @click="showApiKey = !showApiKey"
            >
              {{ showApiKey ? '隐藏' : '明文核对' }}
            </button>
          </span>
          <!-- Use type="text" + text-security mask instead of type="password" so browsers never autofill admin login passwords into the API Key field -->
          <input
            v-model.trim="apiKeyInput"
            name="loomex_briefing_api_key_manual"
            class="input mt-1 font-mono text-xs"
            type="text"
            autocomplete="off"
            autocapitalize="off"
            autocorrect="off"
            spellcheck="false"
            data-lpignore="true"
            data-1p-ignore="true"
            :style="showApiKey ? undefined : ({ WebkitTextSecurity: 'disc' } as any)"
            placeholder="输入当前中转站有效的 sk-... 以更新，留空不修改"
          />
        </label>
      </div>

      <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <label class="block text-sm">
          粗筛打分模型（建议低价快速模型）
          <input v-model.trim="form.filter_model" class="input mt-1 font-mono text-xs" type="text" placeholder="gemini-2.5-flash" />
        </label>
        <label class="block text-sm">
          深度精编模型（留空复用粗筛模型）
          <input v-model.trim="form.enrich_model" class="input mt-1 font-mono text-xs" type="text" placeholder="deepseek-chat" />
        </label>
        <label class="block text-sm">
          抓取代理 URL（可选）
          <input v-model.trim="form.proxy_url" class="input mt-1 font-mono text-xs" type="text" placeholder="http://127.0.0.1:7890" />
        </label>
        <label class="block text-sm">
          历史保留天数（7~180）
          <input v-model.number="form.retention_days" class="input mt-1" type="number" min="7" max="180" />
        </label>
      </div>

      <label class="block text-sm">
        主编筛选偏好提示词（Custom Prompt）
        <textarea
          v-model="form.custom_prompt"
          rows="2"
          class="input mt-1 text-xs"
          placeholder="例如：重点关注 AI Coding Agent、大模型发布、工程实践与优质开源项目"
        />
      </label>

      <!-- Sources Grid -->
      <div class="space-y-3 rounded-xl border border-gray-200/80 p-4 dark:border-dark-700">
        <div class="text-sm font-medium">抓取信源开关</div>
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          <label class="flex items-center gap-2 text-sm">
            <input v-model="form.sources.hackernews_enabled" type="checkbox" />
            Hacker News 热门（阈值 ≥ {{ form.sources.hackernews_min_score }} 分）
          </label>
          <label class="flex items-center gap-2 text-sm">
            <input v-model="form.sources.github_enabled" type="checkbox" />
            GitHub 飙升项目与核心仓库 Release
          </label>
          <label class="flex items-center gap-2 text-sm">
            <input v-model="form.sources.rss_enabled" type="checkbox" />
            精选技术 / AI 官方 RSS（{{ form.sources.rss_feeds.filter((f) => f.enabled).length }} 个启用）
          </label>
          <label class="flex items-center gap-2 text-sm">
            <input v-model="form.sources.reddit_enabled" type="checkbox" />
            Reddit（{{ redditText || '无' }}）
          </label>
          <label class="flex items-center gap-2 text-sm">
            <input v-model="form.sources.telegram_enabled" type="checkbox" />
            Telegram 公开频道（{{ telegramText || '无' }}）
          </label>
        </div>

        <div class="grid gap-3 pt-2 sm:grid-cols-3">
          <label class="block text-xs text-gray-500">
            GitHub 追踪仓库（逗号分隔）
            <input v-model="githubReposText" class="input mt-1 font-mono text-xs" type="text" placeholder="openai/codex, anthropics/claude-code" />
          </label>
          <label class="block text-xs text-gray-500">
            Reddit Subreddits（逗号分隔）
            <input v-model="redditText" class="input mt-1 font-mono text-xs" type="text" placeholder="LocalLLaMA, MachineLearning" />
          </label>
          <label class="block text-xs text-gray-500">
            Telegram 公开频道（逗号分隔）
            <input v-model="telegramText" class="input mt-1 font-mono text-xs" type="text" placeholder="zaihuapd" />
          </label>
        </div>

        <!-- RSS Feeds list -->
        <div v-if="form.sources.rss_enabled" class="space-y-2 pt-2">
          <div class="flex items-center justify-between">
            <span class="text-xs font-medium text-gray-500">RSS / Atom 订阅列表</span>
            <button type="button" class="btn btn-secondary px-2 py-1 text-xs" @click="addRssFeed">
              + 添加 RSS
            </button>
          </div>
          <div
            v-for="(feed, idx) in form.sources.rss_feeds"
            :key="idx"
            class="grid items-center gap-2 sm:grid-cols-12"
          >
            <input v-model="feed.enabled" type="checkbox" class="sm:col-span-1" />
            <input v-model.trim="feed.name" class="input text-xs sm:col-span-3" placeholder="名称" />
            <input v-model.trim="feed.url" class="input font-mono text-xs sm:col-span-6" placeholder="https://.../rss.xml" />
            <button
              type="button"
              class="btn btn-secondary px-2 py-1 text-xs text-red-500 sm:col-span-2"
              @click="form.sources.rss_feeds.splice(idx, 1)"
            >
              移除
            </button>
          </div>
        </div>
      </div>

      <div class="flex items-center gap-3">
        <button type="submit" class="btn btn-primary" :disabled="saving">
          {{ saving ? '保存中...' : '保存简讯配置' }}
        </button>
        <span v-if="saveMessage" class="text-xs text-emerald-600">{{ saveMessage }}</span>
        <span v-if="saveError" class="text-xs text-red-500">{{ saveError }}</span>
      </div>
    </form>

    <!-- Published Issues List -->
    <div class="card p-5">
      <div class="mb-4 flex items-center justify-between">
        <h3 class="font-semibold">已发布每日简讯（共 {{ briefings.length }} 期）</h3>
        <button type="button" class="btn btn-secondary px-2.5 py-1 text-xs" @click="refresh">
          刷新列表
        </button>
      </div>

      <div v-if="briefings.length === 0" class="py-8 text-center text-sm text-gray-400">
        暂无已生成的简讯，配置 API Key 后点击上方「立即生成今日简讯」即可预览效果。
      </div>

      <div v-else class="divide-y divide-gray-200/70 dark:divide-dark-700">
        <div v-for="item in briefings" :key="item.id" class="py-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div>
              <div class="flex items-center gap-2">
                <span class="font-mono text-xs font-semibold text-primary-600 dark:text-primary-400">
                  {{ item.briefing_date }}
                </span>
                <span class="font-medium">{{ item.title }}</span>
                <span class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                  精选 {{ item.selected_count }} / {{ item.raw_count }}
                </span>
              </div>
              <p class="mt-1 line-clamp-2 text-xs text-gray-500">{{ item.overview }}</p>
              <div class="mt-1 flex flex-wrap items-center gap-2 text-[11px] text-gray-400">
                <span>模型：{{ item.model_used || '—' }}</span>
                <span>·</span>
                <span>Tokens：{{ item.prompt_tokens }} in / {{ item.completion_tokens }} out</span>
              </div>
            </div>
            <div class="flex shrink-0 items-center gap-2">
              <button
                type="button"
                class="btn btn-secondary px-2.5 py-1 text-xs"
                @click="previewId = previewId === item.id ? null : item.id"
              >
                {{ previewId === item.id ? '收起预览' : '预览正文' }}
              </button>
              <button
                type="button"
                class="btn btn-secondary px-2.5 py-1 text-xs text-red-500"
                @click="deleteItem(item.id)"
              >
                删除
              </button>
            </div>
          </div>

          <pre
            v-if="previewId === item.id"
            class="mt-3 max-h-96 overflow-auto whitespace-pre-wrap rounded-lg border border-gray-200 bg-gray-50 p-3 font-mono text-xs dark:border-dark-700 dark:bg-dark-800"
          >{{ item.content_markdown }}</pre>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import {
  loomexAgentAPI,
  type LoomexDailyBriefing,
  type LoomexDailyBriefingConfigUpdateReq,
  type LoomexDailyBriefingConfigView,
  type LoomexDailyBriefingStatus
} from '@/api/loomexAgent'

const defaultSources = () => ({
  hackernews_enabled: true,
  hackernews_limit: 25,
  hackernews_min_score: 80,
  github_enabled: true,
  github_repos: [] as string[],
  rss_enabled: true,
  rss_feeds: [] as Array<{ name: string; url: string; profile: string; enabled: boolean }>,
  reddit_enabled: true,
  reddit_subreddits: [] as string[],
  telegram_enabled: false,
  telegram_channels: [] as string[]
})

const config = ref<LoomexDailyBriefingConfigView>({
  enabled: false,
  schedule_time: '08:00',
  timezone: 'Asia/Shanghai',
  api_base_url: 'http://127.0.0.1:8080/v1',
  has_api_key: false,
  api_key_masked: '',
  filter_model: 'gemini-2.5-flash',
  enrich_model: 'deepseek-chat',
  proxy_url: '',
  max_items: 10,
  min_score: 6.5,
  retention_days: 30,
  lookback_hours: 36,
  custom_prompt: '',
  sources: defaultSources()
})

const form = ref<LoomexDailyBriefingConfigUpdateReq>({
  enabled: false,
  schedule_time: '08:00',
  timezone: 'Asia/Shanghai',
  api_base_url: 'http://127.0.0.1:8080/v1',
  filter_model: 'gemini-2.5-flash',
  enrich_model: 'deepseek-chat',
  proxy_url: '',
  max_items: 10,
  min_score: 6.5,
  retention_days: 30,
  lookback_hours: 36,
  custom_prompt: '',
  sources: defaultSources()
})

const apiKeyInput = ref('')
const showApiKey = ref(false)
const githubReposText = ref('')
const redditText = ref('')
const telegramText = ref('')

const status = ref<LoomexDailyBriefingStatus>({
  running: false,
  stage: '',
  last_raw_count: 0,
  last_selected_count: 0,
  last_prompt_tokens: 0,
  last_completion_tokens: 0
})

const briefings = ref<LoomexDailyBriefing[]>([])
const previewId = ref<number | null>(null)
const saving = ref(false)
const saveMessage = ref('')
const saveError = ref('')
const triggering = ref(false)
const triggerMessage = ref('')
const triggerError = ref('')

let statusPollTimer: number | null = null

function splitCSV(raw: string): string[] {
  return raw
    .split(/[,，\n]/)
    .map((s) => s.trim())
    .filter(Boolean)
}

function addRssFeed() {
  form.value.sources.rss_feeds.push({
    name: '',
    url: '',
    profile: 'tech-blog',
    enabled: true
  })
}

function applyConfigView(v: LoomexDailyBriefingConfigView) {
  config.value = v
  form.value = {
    enabled: v.enabled,
    schedule_time: v.schedule_time,
    timezone: v.timezone,
    api_base_url: v.api_base_url,
    filter_model: v.filter_model,
    enrich_model: v.enrich_model,
    proxy_url: v.proxy_url,
    max_items: v.max_items,
    min_score: v.min_score,
    retention_days: v.retention_days,
    lookback_hours: v.lookback_hours,
    custom_prompt: v.custom_prompt,
    sources: {
      ...v.sources,
      rss_feeds: (v.sources.rss_feeds || []).map((f) => ({ ...f }))
    }
  }
  githubReposText.value = (v.sources.github_repos || []).join(', ')
  redditText.value = (v.sources.reddit_subreddits || []).join(', ')
  telegramText.value = (v.sources.telegram_channels || []).join(', ')
}

function syncPolling() {
  if (status.value.running) {
    if (statusPollTimer === null) {
      statusPollTimer = window.setInterval(async () => {
        try {
          const st = await loomexAgentAPI.getDailyBriefingStatus()
          status.value = st
          if (!st.running) {
            stopPolling()
            briefings.value = await loomexAgentAPI.listDailyBriefings(30)
          }
        } catch {
          // ignore transient poll errors
        }
      }, 3000)
    }
  } else {
    stopPolling()
  }
}

function stopPolling() {
  if (statusPollTimer !== null) {
    window.clearInterval(statusPollTimer)
    statusPollTimer = null
  }
}

async function refresh() {
  const [cfg, st, list] = await Promise.all([
    loomexAgentAPI.getDailyBriefingConfig(),
    loomexAgentAPI.getDailyBriefingStatus(),
    loomexAgentAPI.listDailyBriefings(30)
  ])
  applyConfigView(cfg)
  status.value = st
  briefings.value = list || []
  syncPolling()
}

async function saveConfig() {
  saving.value = true
  saveMessage.value = ''
  saveError.value = ''
  try {
    const payload: LoomexDailyBriefingConfigUpdateReq = {
      ...form.value,
      api_key: apiKeyInput.value || undefined,
      sources: {
        ...form.value.sources,
        github_repos: splitCSV(githubReposText.value),
        reddit_subreddits: splitCSV(redditText.value),
        telegram_channels: splitCSV(telegramText.value)
      }
    }
    const updated = await loomexAgentAPI.saveDailyBriefingConfig(payload)
    applyConfigView(updated)
    apiKeyInput.value = ''
    saveMessage.value = '配置已保存'
  } catch (err: any) {
    saveError.value = err?.response?.data?.message || err?.message || '保存失败'
  } finally {
    saving.value = false
  }
}

async function triggerNow() {
  triggering.value = true
  triggerMessage.value = ''
  triggerError.value = ''
  try {
    const st = await loomexAgentAPI.triggerDailyBriefingGenerate()
    status.value = st
    triggerMessage.value = '已启动后台生成，请等待约 30~90 秒自动刷新结果。'
    syncPolling()
  } catch (err: any) {
    triggerError.value = err?.response?.data?.message || err?.message || '触发失败'
  } finally {
    triggering.value = false
  }
}

async function deleteItem(id: number) {
  if (!window.confirm('确认删除该期每日简讯？')) return
  await loomexAgentAPI.deleteDailyBriefing(id)
  briefings.value = briefings.value.filter((b) => b.id !== id)
}

onMounted(() => {
  void refresh()
})

onUnmounted(() => {
  stopPolling()
})

defineExpose({ refresh })
</script>
