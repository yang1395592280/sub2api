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
            每日一次由服务端统一聚合金融财经（华尔街见闻/财联社/金十/CNBC/FT）、科技与 AI（GitHub/HN/IT之家/TechCrunch）、政治时事（联合早报/澎湃/凤凰/参考消息/BBC）及热门社区等信源，经 AI 筛选去重与精编后下发至全站 Loomex Agent「消息中心」（最高支持 50 条）。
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
          每日精选条数（3~50）
          <input v-model.number="form.max_items" class="input mt-1" type="number" min="3" max="50" />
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

      <!-- Style Presets Bar -->
      <div class="rounded-xl border border-primary-200/70 bg-primary-50/40 p-3.5 dark:border-primary-800/50 dark:bg-primary-950/20">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div>
            <div class="text-xs font-semibold text-gray-800 dark:text-gray-100">一键套用内容风格与信源预设</div>
            <div class="mt-0.5 text-[11px] text-gray-500">不会改动你的 API Base URL、API Key 与模型配置，套用后点击底部「保存简讯配置」生效。</div>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <button type="button" class="btn btn-primary px-2.5 py-1 text-xs" @click="applyStylePreset('panorama')">
              🌍 全景全领域（金融/科技/政治/时事 · 50条）
            </button>
            <button type="button" class="btn btn-secondary px-2.5 py-1 text-xs" @click="applyStylePreset('balanced')">
              🍉 摸鱼吃瓜 + AI 均衡双拼（50/50）
            </button>
            <button type="button" class="btn btn-secondary px-2.5 py-1 text-xs" @click="applyStylePreset('moyu')">
              🍿 纯互联网摸鱼吃瓜
            </button>
            <button type="button" class="btn btn-secondary px-2.5 py-1 text-xs" @click="applyStylePreset('geek')">
              ⚡ 纯硬核 AI / 极客
            </button>
          </div>
        </div>
        <div v-if="presetNotice" class="mt-2 text-xs font-medium text-primary-600 dark:text-primary-400">
          {{ presetNotice }}
        </div>
      </div>

      <!-- Sources Grid -->
      <div class="space-y-3 rounded-xl border border-gray-200/80 p-4 dark:border-dark-700">
        <div class="text-sm font-medium">抓取信源开关</div>
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          <label class="flex items-center gap-2 text-sm font-medium text-primary-700 dark:text-primary-300">
            <input v-model="form.sources.china_hot_enabled" type="checkbox" />
            金融 / 时政 / 科技 / 社区热榜（已选 {{ form.sources.china_hot_sources.length }} 个）
          </label>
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
            精选中文吃瓜 / 科技 RSS（{{ form.sources.rss_feeds.filter((f) => f.enabled).length }} 个启用）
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

        <!-- Chinese Hot-List Platform Chips -->
        <div v-if="form.sources.china_hot_enabled" class="flex flex-wrap items-center gap-2 pt-1">
          <span class="text-xs text-gray-500">热榜平台：</span>
          <label
            v-for="opt in chinaHotOptions"
            :key="opt.key"
            class="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs transition-colors"
            :class="
              form.sources.china_hot_sources.includes(opt.key)
                ? 'border-primary-400 bg-primary-50 text-primary-700 dark:border-primary-600 dark:bg-primary-900/30 dark:text-primary-300'
                : 'border-gray-200 text-gray-500 dark:border-dark-700 dark:text-gray-400'
            "
          >
            <input
              type="checkbox"
              class="sr-only"
              :checked="form.sources.china_hot_sources.includes(opt.key)"
              @change="toggleChinaHotSource(opt.key)"
            />
            <span>{{ opt.label }}</span>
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

const chinaHotOptions = [
  // 金融 / 财经
  { key: 'wallstreetcn', label: '💰 华尔街见闻(金融)' },
  { key: 'cls', label: '💰 财联社热门/电报(金融)' },
  { key: 'jin10', label: '💰 金十数据快讯(金融)' },
  { key: 'gelonghui', label: '💰 格隆汇(财经)' },
  { key: 'xueqiu', label: '💰 雪球热股(股市)' },
  // 政治 / 国际 / 时事
  { key: 'zaobao', label: '🌍 联合早报(政治/国际)' },
  { key: 'thepaper', label: '📰 澎湃新闻热榜(时事)' },
  { key: 'ifeng', label: '🌍 凤凰网热点(时政/国际)' },
  { key: 'cankaoxiaoxi', label: '🌍 参考消息(国际政治)' },
  { key: 'sputniknewscn', label: '🌍 国际时事快讯(时政)' },
  // 科技热榜
  { key: 'ithome_hot', label: '💻 IT之家热榜(科技)' },
  { key: 'solidot', label: '💻 Solidot 奇客(科技)' },
  { key: 'juejin', label: '💻 掘金热榜(科技)' },
  // 摸鱼社区 / 视频
  { key: 'bilibili', label: '🎬 B站视频热榜(封面+热评)' },
  { key: 'zhihu_hot', label: '知乎热榜 Top15' },
  { key: 'weibo', label: '微博热搜' },
  { key: 'douyin', label: '抖音热榜' },
  { key: 'hupu', label: '虎扑步行街' },
  { key: 'tieba', label: '贴吧热议' },
  { key: 'v2ex', label: 'V2EX 热门(含热评)' },
  { key: 'coolapk', label: '酷安热榜' },
  { key: 'baidu', label: '百度热搜' },
  { key: 'toutiao', label: '头条热榜' },
  { key: 'zhihu_daily', label: '知乎日报' }
]

const defaultSources = () => ({
  china_hot_enabled: true,
  china_hot_sources: [
    'wallstreetcn',
    'cls',
    'jin10',
    'gelonghui',
    'zaobao',
    'thepaper',
    'ifeng',
    'cankaoxiaoxi',
    'ithome_hot',
    'solidot',
    'juejin',
    'bilibili',
    'zhihu_hot',
    'weibo',
    'v2ex'
  ] as string[],
  hackernews_enabled: true,
  hackernews_limit: 20,
  hackernews_min_score: 100,
  github_enabled: true,
  github_repos: [] as string[],
  rss_enabled: true,
  rss_feeds: [] as Array<{ name: string; url: string; profile: string; enabled: boolean }>,
  reddit_enabled: false,
  reddit_subreddits: [] as string[],
  telegram_enabled: true,
  telegram_channels: ['zaihuapd'] as string[]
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
  max_items: 30,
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
  max_items: 30,
  min_score: 6.5,
  retention_days: 30,
  lookback_hours: 36,
  custom_prompt: '',
  sources: defaultSources()
})

const apiKeyInput = ref('')
const showApiKey = ref(false)
const presetNotice = ref('')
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

function toggleChinaHotSource(key: string) {
  const list = form.value.sources.china_hot_sources || []
  if (list.includes(key)) {
    form.value.sources.china_hot_sources = list.filter((k) => k !== key)
  } else {
    form.value.sources.china_hot_sources = [...list, key]
  }
}

function applyStylePreset(preset: 'panorama' | 'balanced' | 'moyu' | 'geek') {
  if (preset === 'panorama') {
    form.value.max_items = 50
    form.value.custom_prompt =
      '全景覆盖金融财经（美股/A股/宏观利率/大宗商品/商业产经）、硬核科技与 AI（大模型/芯片半导体/开源工具/前沿科技）、国际政治与国内外重大时事要闻，同时兼顾精选高热度的 B站爆款热片与知乎/V2EX/微博热议话题；重事实与关键影响、讲人话，彻底过滤水文软文与空洞套话。'
    form.value.sources = {
      china_hot_enabled: true,
      china_hot_sources: [
        'wallstreetcn',
        'cls',
        'jin10',
        'gelonghui',
        'xueqiu',
        'zaobao',
        'thepaper',
        'ifeng',
        'cankaoxiaoxi',
        'sputniknewscn',
        'ithome_hot',
        'solidot',
        'juejin',
        'bilibili',
        'zhihu_hot',
        'weibo',
        'v2ex'
      ],
      hackernews_enabled: true,
      hackernews_limit: 25,
      hackernews_min_score: 100,
      github_enabled: true,
      github_repos: ['openai/codex', 'anthropics/claude-code', 'astral-sh/uv'],
      rss_enabled: true,
      rss_feeds: [
        { name: 'CNBC Finance', url: 'https://search.cnbc.com/rs/search/combinedcms/view.xml?partnerId=wrss01&id=10000664', profile: 'finance', enabled: true },
        { name: 'Financial Times', url: 'https://www.ft.com/rss/home/international', profile: 'finance', enabled: true },
        { name: 'BBC 中文', url: 'https://feeds.bbci.co.uk/zhongwen/simp/rss.xml', profile: 'politics', enabled: true },
        { name: 'The Guardian World', url: 'https://www.theguardian.com/world/rss', profile: 'politics', enabled: true },
        { name: 'TechCrunch', url: 'https://techcrunch.com/feed/', profile: 'tech-news', enabled: true },
        { name: 'The Verge', url: 'https://www.theverge.com/rss/index.xml', profile: 'tech-news', enabled: true },
        { name: 'IT之家', url: 'https://www.ithome.com/rss/', profile: 'tech-news', enabled: true },
        { name: '虎嗅', url: 'https://www.huxiu.com/rss/0.xml', profile: 'moyu', enabled: true },
        { name: '少数派', url: 'https://sspai.com/feed', profile: 'tech-blog', enabled: true },
        { name: 'OpenAI News', url: 'https://openai.com/news/rss.xml', profile: 'tech-news', enabled: true },
        { name: 'Simon Willison', url: 'https://simonwillison.net/atom/everything/', profile: 'tech-blog', enabled: true }
      ],
      reddit_enabled: false,
      reddit_subreddits: ['LocalLLaMA'],
      telegram_enabled: true,
      telegram_channels: ['zaihuapd']
    }
    presetNotice.value = '已填入「🌍 全景全领域（金融/科技/政治/时事 · 50条）」预设，点击下方「保存简讯配置」即可生效。'
  } else if (preset === 'balanced') {
    form.value.custom_prompt =
      '50% B站爆款热片（搞笑整活、AI短片、沙雕生活、娱乐吃瓜视频）+ 公开沙雕/文娱吃瓜与神评段子（知乎热榜、微博热搜、抖音热榜、虎扑步行街、贴吧、酷安、V2EX 真实热评）+ 50% 真正好玩的 AI 大新闻与实用开源工具；彻底杜绝官媒通稿、会议口号、枯燥学术论文与 AI 播音腔套话。'
    form.value.sources = {
      china_hot_enabled: true,
      china_hot_sources: ['bilibili', 'zhihu_hot', 'weibo', 'douyin', 'hupu', 'tieba', 'v2ex', 'coolapk', 'juejin'],
      hackernews_enabled: true,
      hackernews_limit: 15,
      hackernews_min_score: 120,
      github_enabled: true,
      github_repos: ['openai/codex', 'anthropics/claude-code', 'astral-sh/uv'],
      rss_enabled: true,
      rss_feeds: [
        { name: 'IT之家', url: 'https://www.ithome.com/rss/', profile: 'moyu', enabled: true },
        { name: '虎嗅', url: 'https://www.huxiu.com/rss/0.xml', profile: 'moyu', enabled: true },
        { name: '少数派', url: 'https://sspai.com/feed', profile: 'moyu', enabled: true },
        { name: '爱范儿', url: 'https://www.ifanr.com/feed', profile: 'moyu', enabled: true },
        { name: '机核', url: 'https://www.gcores.com/rss', profile: 'gaming', enabled: true },
        { name: '阮一峰的网络日志', url: 'https://www.ruanyifeng.com/blog/atom.xml', profile: 'tech-blog', enabled: true },
        { name: 'OpenAI News', url: 'https://openai.com/news/rss.xml', profile: 'tech-news', enabled: true },
        { name: 'Simon Willison', url: 'https://simonwillison.net/atom/everything/', profile: 'tech-blog', enabled: true }
      ],
      reddit_enabled: false,
      reddit_subreddits: ['LocalLLaMA'],
      telegram_enabled: true,
      telegram_channels: ['zaihuapd']
    }
    presetNotice.value = '已填入「🎬 B站视频热榜 + 文娱沙雕吃瓜 + AI 均衡双拼（50/50）」预设，点击下方「保存简讯配置」即可生效。'
  } else if (preset === 'moyu') {
    form.value.custom_prompt =
      '主打 B站搞笑/沙雕/娱乐热片（带封面与真实热评）+ 公开文娱/社会吃瓜与内涵段子：微博热搜、抖音热榜、知乎热榜、虎扑步行街、贴吧老哥玩梗、酷安吐槽与 V2EX 真实神评，口语化说人话，彻底过滤官媒通稿与 AI 腔套话。'
    form.value.sources = {
      china_hot_enabled: true,
      china_hot_sources: ['bilibili', 'zhihu_hot', 'weibo', 'douyin', 'hupu', 'tieba', 'v2ex', 'coolapk'],
      hackernews_enabled: false,
      hackernews_limit: 15,
      hackernews_min_score: 120,
      github_enabled: false,
      github_repos: [],
      rss_enabled: true,
      rss_feeds: [
        { name: 'IT之家', url: 'https://www.ithome.com/rss/', profile: 'moyu', enabled: true },
        { name: '虎嗅', url: 'https://www.huxiu.com/rss/0.xml', profile: 'moyu', enabled: true },
        { name: '少数派', url: 'https://sspai.com/feed', profile: 'moyu', enabled: true },
        { name: '爱范儿', url: 'https://www.ifanr.com/feed', profile: 'moyu', enabled: true },
        { name: '机核', url: 'https://www.gcores.com/rss', profile: 'gaming', enabled: true },
        { name: 'Solidot', url: 'https://www.solidot.org/index.rss', profile: 'moyu', enabled: true }
      ],
      reddit_enabled: false,
      reddit_subreddits: [],
      telegram_enabled: true,
      telegram_channels: ['zaihuapd']
    }
    presetNotice.value = '已填入「🍿 纯互联网摸鱼吃瓜」预设，点击下方「保存简讯配置」即可生效。'
  } else {
    form.value.custom_prompt =
      '重点关注官方大模型发布、AI Coding Agent、工程实践、优质开源项目与效率工具，过滤水文与营销推广。'
    form.value.sources = {
      china_hot_enabled: false,
      china_hot_sources: [],
      hackernews_enabled: true,
      hackernews_limit: 25,
      hackernews_min_score: 80,
      github_enabled: true,
      github_repos: ['openai/codex', 'anthropics/claude-code', 'vllm-project/vllm', 'astral-sh/uv'],
      rss_enabled: true,
      rss_feeds: [
        { name: 'Simon Willison', url: 'https://simonwillison.net/atom/everything/', profile: 'tech-blog', enabled: true },
        { name: 'OpenAI News', url: 'https://openai.com/news/rss.xml', profile: 'tech-news', enabled: true },
        { name: 'Hugging Face Blog', url: 'https://huggingface.co/blog/feed.xml', profile: 'tech-blog', enabled: true },
        { name: 'vLLM Blog', url: 'https://blog.vllm.ai/feed.xml', profile: 'tech-blog', enabled: true },
        { name: 'Cloudflare Blog', url: 'https://blog.cloudflare.com/rss/', profile: 'tech-blog', enabled: true },
        { name: '阮一峰的网络日志', url: 'https://www.ruanyifeng.com/blog/atom.xml', profile: 'tech-blog', enabled: true }
      ],
      reddit_enabled: true,
      reddit_subreddits: ['LocalLLaMA', 'MachineLearning'],
      telegram_enabled: false,
      telegram_channels: ['zaihuapd']
    }
    presetNotice.value = '已填入「⚡ 纯硬核 AI / 极客」预设，点击下方「保存简讯配置」即可生效。'
  }
  githubReposText.value = (form.value.sources.github_repos || []).join(', ')
  redditText.value = (form.value.sources.reddit_subreddits || []).join(', ')
  telegramText.value = (form.value.sources.telegram_channels || []).join(', ')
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
      china_hot_enabled: Boolean(v.sources.china_hot_enabled),
      china_hot_sources: [...(v.sources.china_hot_sources || [])],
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
