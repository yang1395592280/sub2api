<template>
  <div class="min-h-screen bg-gray-50 px-4 py-8 text-gray-900 dark:bg-dark-950 dark:text-gray-100 sm:px-6 lg:px-8">
    <div class="mx-auto max-w-4xl space-y-6">
      <!-- Top bar -->
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex items-center gap-3">
          <div class="flex h-10 w-10 items-center justify-center rounded-xl bg-sky-600 text-white shadow-sm">
            <svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path
                stroke-linecap="round"
                stroke-linejoin="round"
                d="M4 16v2a2 2 0 002 2h12a2 2 0 002-2v-2M7 10l5 5m0 0l5-5m-5 5V4"
              />
            </svg>
          </div>
          <div>
            <h1 class="text-xl font-bold tracking-tight text-gray-900 dark:text-white sm:text-2xl">
              Loomex Agent 官方下载中心
            </h1>
            <p class="text-xs text-gray-500 dark:text-dark-400 sm:text-sm">
              免登录高速直连下载 · 支持 macOS / Windows / Linux 桌面端与 Android / iOS 手机端
            </p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl border border-gray-200 bg-white px-3 py-1.5 text-xs font-medium text-gray-700 transition hover:bg-gray-100 dark:border-dark-700 dark:bg-dark-800 dark:text-gray-200 dark:hover:bg-dark-700"
            @click="copyPageUrl"
          >
            {{ copied ? '已复制下载页链接' : '复制本页链接' }}
          </button>
          <router-link
            to="/home"
            class="inline-flex items-center gap-1 rounded-xl border border-gray-200 bg-white px-3 py-1.5 text-xs font-medium text-gray-700 transition hover:bg-gray-100 dark:border-dark-700 dark:bg-dark-800 dark:text-gray-200 dark:hover:bg-dark-700"
          >
            返回首页
          </router-link>
        </div>
      </div>

      <!-- Loading -->
      <div v-if="loading && !release" class="grid gap-4 sm:grid-cols-2">
        <div
          v-for="n in 4"
          :key="n"
          class="h-40 animate-pulse rounded-2xl border border-gray-200 bg-white dark:border-dark-800 dark:bg-dark-900"
        />
      </div>

      <!-- Error fallback -->
      <div
        v-else-if="errorMessage && !release"
        class="space-y-3 rounded-2xl border border-amber-200 bg-amber-50 p-5 text-sm text-amber-800 dark:border-amber-800/60 dark:bg-amber-900/20 dark:text-amber-200"
      >
        <p>{{ errorMessage }}</p>
        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="rounded-xl border border-amber-300 bg-white px-3.5 py-1.5 text-xs font-medium text-amber-800 hover:bg-amber-100 dark:border-amber-700 dark:bg-dark-800 dark:text-amber-200"
            @click="fetchRelease(true)"
          >
            重新加载
          </button>
          <a
            :href="FALLBACK_RELEASES_URL"
            target="_blank"
            rel="noopener noreferrer"
            class="rounded-xl bg-sky-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-sky-700"
          >
            前往 GitHub 备用发布页 ↗
          </a>
        </div>
      </div>

      <!-- Release content -->
      <template v-else-if="release">
        <!-- Desktop section -->
        <section class="space-y-4 rounded-2xl border border-gray-200/80 bg-white p-5 shadow-sm dark:border-dark-800 dark:bg-dark-900">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex flex-wrap items-center gap-2">
              <h2 class="text-base font-semibold text-gray-900 dark:text-white">
                Loomex Agent 桌面端
              </h2>
              <span
                v-if="release.tag_name"
                class="rounded-full bg-sky-100 px-2.5 py-0.5 font-mono text-xs font-semibold text-sky-700 dark:bg-sky-900/40 dark:text-sky-300"
              >
                {{ release.tag_name }}
              </span>
              <span v-if="publishedTimeText" class="text-xs text-gray-500 dark:text-dark-400">
                发布于 {{ publishedTimeText }}
              </span>
            </div>
            <div class="flex items-center gap-2">
              <button
                type="button"
                class="rounded-lg border border-gray-200 bg-gray-50 px-2.5 py-1 text-xs font-medium text-gray-600 transition hover:bg-gray-100 disabled:opacity-50 dark:border-dark-700 dark:bg-dark-800 dark:text-gray-300"
                :disabled="loading"
                @click="fetchRelease(true)"
              >
                {{ loading ? '刷新中...' : '刷新版本' }}
              </button>
              <a
                :href="release.html_url || FALLBACK_RELEASES_URL"
                target="_blank"
                rel="noopener noreferrer"
                class="rounded-lg border border-gray-200 bg-gray-50 px-2.5 py-1 text-xs font-medium text-gray-600 transition hover:bg-gray-100 dark:border-dark-700 dark:bg-dark-800 dark:text-gray-300"
              >
                GitHub 备用页 ↗
              </a>
            </div>
          </div>

          <div class="grid gap-3.5 sm:grid-cols-2">
            <div
              v-for="card in platformCards"
              :key="card.key"
              class="flex flex-col justify-between rounded-xl border p-4 transition"
              :class="
                card.recommended
                  ? 'border-sky-400 bg-sky-50/50 ring-1 ring-sky-200 dark:border-sky-600 dark:bg-sky-900/15 dark:ring-sky-800/60'
                  : 'border-gray-200 bg-gray-50/50 dark:border-dark-700 dark:bg-dark-800/50'
              "
            >
              <div>
                <div class="flex items-start justify-between gap-2">
                  <div>
                    <div class="flex flex-wrap items-center gap-1.5">
                      <span class="font-semibold text-gray-900 dark:text-white">{{ card.title }}</span>
                      <span
                        class="rounded bg-gray-200/80 px-1.5 py-0.5 font-mono text-[11px] text-gray-700 dark:bg-dark-700 dark:text-gray-300"
                      >
                        {{ card.archLabel }}
                      </span>
                    </div>
                    <p class="mt-1 text-xs text-gray-500 dark:text-dark-400">{{ card.hint }}</p>
                  </div>
                  <span
                    v-if="card.recommended"
                    class="shrink-0 rounded-full bg-sky-600 px-2 py-0.5 text-[11px] font-medium text-white"
                  >
                    推荐当前设备
                  </span>
                </div>
              </div>

              <div class="mt-4 flex flex-wrap items-center gap-2">
                <a
                  v-if="card.primary"
                  :href="card.primary.download_url"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-flex items-center gap-1.5 rounded-xl px-3.5 py-2 text-xs font-semibold transition"
                  :class="
                    card.recommended
                      ? 'bg-sky-600 text-white hover:bg-sky-700'
                      : 'bg-gray-900 text-white hover:bg-gray-800 dark:bg-sky-600 dark:hover:bg-sky-500'
                  "
                >
                  <span>下载 {{ formatLabel(card.primary.format) }}</span>
                  <span v-if="card.primary.size" class="opacity-80">({{ formatBytes(card.primary.size) }})</span>
                </a>
                <span v-else class="text-xs text-gray-400">当前版本暂未提供此平台包</span>

                <a
                  v-for="extra in card.extras"
                  :key="extra.name"
                  :href="extra.download_url"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-flex items-center gap-1 rounded-xl border border-gray-200 bg-white px-2.5 py-1.5 text-xs font-medium text-gray-700 transition hover:bg-gray-100 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200 dark:hover:bg-dark-700"
                >
                  <span>{{ formatLabel(extra.format) }}</span>
                  <span v-if="extra.size" class="text-gray-400">({{ formatBytes(extra.size) }})</span>
                </a>
              </div>
            </div>
          </div>

          <div
            v-if="release.body"
            class="rounded-xl border border-gray-200/80 bg-gray-50 p-3.5 text-xs text-gray-600 dark:border-dark-700 dark:bg-dark-800/60 dark:text-gray-300"
          >
            <div class="mb-1 font-semibold text-gray-800 dark:text-gray-200">更新说明</div>
            <p class="whitespace-pre-line leading-relaxed">{{ release.body }}</p>
          </div>

          <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-gray-400">
            <span>默认通过官方高速直连节点（Cloudflare R2）分发，保留 GitHub 备用通道；客户端内置 Ed25519 离线验签与一键热更新。</span>
            <a
              v-if="release.checksums_url"
              :href="release.checksums_url"
              target="_blank"
              rel="noopener noreferrer"
              class="font-mono text-sky-600 hover:underline dark:text-sky-400"
            >
              SHA256SUMS.txt ↗
            </a>
          </div>
        </section>

        <!-- Mobile section -->
        <section class="space-y-4 rounded-2xl border border-gray-200/80 bg-white p-5 shadow-sm dark:border-dark-800 dark:bg-dark-900">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex flex-wrap items-center gap-2">
              <h2 class="text-base font-semibold text-gray-900 dark:text-white">
                Loomex Agent 手机端
              </h2>
              <span
                v-if="mobileRelease?.tag_name"
                class="rounded-full bg-emerald-100 px-2.5 py-0.5 font-mono text-xs font-semibold text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300"
              >
                {{ mobileRelease.tag_name }}
              </span>
              <span v-if="mobilePublishedTimeText" class="text-xs text-gray-500 dark:text-dark-400">
                发布于 {{ mobilePublishedTimeText }}
              </span>
            </div>
            <a
              :href="mobileRelease?.html_url || FALLBACK_MOBILE_RELEASES_URL"
              target="_blank"
              rel="noopener noreferrer"
              class="rounded-lg border border-gray-200 bg-gray-50 px-2.5 py-1 text-xs font-medium text-gray-600 transition hover:bg-gray-100 dark:border-dark-700 dark:bg-dark-800 dark:text-gray-300"
            >
              GitHub 备用页 ↗
            </a>
          </div>

          <div class="grid gap-3.5 sm:grid-cols-2">
            <div
              v-for="card in mobilePlatformCards"
              :key="card.key"
              class="flex flex-col justify-between rounded-xl border p-4 transition"
              :class="
                card.recommended
                  ? 'border-emerald-400 bg-emerald-50/50 ring-1 ring-emerald-200 dark:border-emerald-600 dark:bg-emerald-900/15 dark:ring-emerald-800/60'
                  : 'border-gray-200 bg-gray-50/50 dark:border-dark-700 dark:bg-dark-800/50'
              "
            >
              <div>
                <div class="flex items-start justify-between gap-2">
                  <div>
                    <div class="flex flex-wrap items-center gap-1.5">
                      <span class="font-semibold text-gray-900 dark:text-white">{{ card.title }}</span>
                      <span
                        class="rounded bg-gray-200/80 px-1.5 py-0.5 font-mono text-[11px] text-gray-700 dark:bg-dark-700 dark:text-gray-300"
                      >
                        {{ card.archLabel }}
                      </span>
                      <span
                        v-if="card.badge"
                        class="rounded bg-amber-100 px-1.5 py-0.5 text-[11px] font-medium text-amber-700 dark:bg-amber-900/40 dark:text-amber-300"
                      >
                        {{ card.badge }}
                      </span>
                    </div>
                    <p class="mt-1 text-xs text-gray-500 dark:text-dark-400">{{ card.hint }}</p>
                  </div>
                  <span
                    v-if="card.recommended"
                    class="shrink-0 rounded-full bg-emerald-600 px-2 py-0.5 text-[11px] font-medium text-white"
                  >
                    推荐当前设备
                  </span>
                </div>
              </div>

              <div class="mt-4 flex flex-wrap items-center gap-2">
                <a
                  v-if="card.primary"
                  :href="card.primary.download_url"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-flex items-center gap-1.5 rounded-xl bg-emerald-600 px-3.5 py-2 text-xs font-semibold text-white transition hover:bg-emerald-700"
                >
                  <span>下载 {{ formatLabel(card.primary.format) }}</span>
                  <span v-if="card.primary.size" class="opacity-85">({{ formatBytes(card.primary.size) }})</span>
                </a>
                <span v-else class="text-xs text-gray-400">暂未发布该平台安装包</span>
              </div>
            </div>
          </div>
        </section>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import {
  loomexAgentAPI,
  type LoomexAgentLatestRelease,
  type LoomexAgentReleaseAsset
} from '@/api/loomexAgent'

const FALLBACK_RELEASES_URL =
  'https://github.com/yang1395592280/loomex-agent-releases/releases/latest'
const FALLBACK_MOBILE_RELEASES_URL =
  'https://github.com/yang1395592280/loomex-agent-mobile-releases/releases/latest'

const loading = ref(false)
const errorMessage = ref('')
const copied = ref(false)
const release = ref<LoomexAgentLatestRelease | null>(null)
const detectedPlatform = ref<string>(detectClientPlatform())

function detectClientPlatform(): string {
  if (typeof navigator === 'undefined') return ''
  const ua = (navigator.userAgent || '').toLowerCase()
  const platform = ((navigator as Navigator & { platform?: string }).platform || '').toLowerCase()
  if (ua.includes('android')) return 'android'
  if (/iphone|ipad|ipod/.test(ua) || (platform === 'macintel' && navigator.maxTouchPoints > 1)) {
    return 'ios'
  }
  if (ua.includes('win') || platform.includes('win')) return 'windows-x64'
  if (ua.includes('mac') || platform.includes('mac')) return 'macos-arm64'
  if (ua.includes('linux') || platform.includes('linux')) return 'linux-amd64'
  return ''
}

function refineDetectedArch() {
  const nav = navigator as Navigator & {
    userAgentData?: {
      getHighEntropyValues?: (hints: string[]) => Promise<{ architecture?: string; platform?: string }>
    }
  }
  if (!nav?.userAgentData?.getHighEntropyValues) return
  nav.userAgentData
    .getHighEntropyValues(['architecture', 'platform'])
    .then((info) => {
      const plat = (info.platform || '').toLowerCase()
      const arch = (info.architecture || '').toLowerCase()
      if (plat.includes('android')) detectedPlatform.value = 'android'
      else if (plat.includes('ios')) detectedPlatform.value = 'ios'
      else if (plat.includes('mac')) detectedPlatform.value = arch.includes('x86') ? 'macos-x64' : 'macos-arm64'
      else if (plat.includes('win')) detectedPlatform.value = 'windows-x64'
      else if (plat.includes('linux')) detectedPlatform.value = 'linux-amd64'
    })
    .catch(() => {})
}

async function fetchRelease(forceRefresh = false) {
  loading.value = true
  errorMessage.value = ''
  try {
    release.value = await loomexAgentAPI.getLatestRelease(forceRefresh)
  } catch (err: any) {
    errorMessage.value =
      err?.response?.data?.message ||
      err?.message ||
      '获取最新版本信息失败，请点击下方重试或前往 GitHub 备用发布页下载。'
  } finally {
    loading.value = false
  }
}

async function copyPageUrl() {
  try {
    await navigator.clipboard.writeText(window.location.href)
    copied.value = true
    window.setTimeout(() => {
      copied.value = false
    }, 2000)
  } catch {
    // ignore clipboard errors
  }
}

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return ''
  const mb = bytes / (1024 * 1024)
  return mb >= 1 ? `${mb.toFixed(1)} MB` : `${(bytes / 1024).toFixed(0)} KB`
}

function formatLabel(format: string): string {
  switch ((format || '').toLowerCase()) {
    case 'dmg':
      return '.dmg 安装镜像'
    case 'zip':
      return '.zip 压缩包'
    case 'exe':
      return '.exe 安装程序'
    case 'msi':
      return '.msi 安装包'
    case 'deb':
      return '.deb 安装包'
    case 'tar.gz':
    case 'gz':
      return '.tar.gz 便携包'
    case 'apk':
      return '.apk 安装包'
    case 'ipa':
      return '.ipa 安装包'
    default:
      return format ? `.${format}` : '安装包'
  }
}

function pickPlatformAssets(
  assets: LoomexAgentReleaseAsset[] | undefined,
  platformKey: string,
  preferredFormats: string[]
) {
  const list = (assets || []).filter((a) => a.platform === platformKey)
  if (list.length === 0) {
    return { primary: null as LoomexAgentReleaseAsset | null, extras: [] as LoomexAgentReleaseAsset[] }
  }
  const sorted = [...list].sort((a, b) => {
    const ai = preferredFormats.indexOf(a.format.toLowerCase())
    const bi = preferredFormats.indexOf(b.format.toLowerCase())
    return (ai === -1 ? 99 : ai) - (bi === -1 ? 99 : bi)
  })
  return { primary: sorted[0] || null, extras: sorted.slice(1) }
}

const mobileRelease = computed(() => release.value?.mobile ?? null)

const platformCards = computed(() => {
  const assets = release.value?.assets
  const macArm = pickPlatformAssets(assets, 'macos-arm64', ['dmg', 'zip'])
  const macX64 = pickPlatformAssets(assets, 'macos-x64', ['dmg', 'zip'])
  const winX64 = pickPlatformAssets(assets, 'windows-x64', ['exe', 'msi', 'zip'])
  const linuxAmd64 = pickPlatformAssets(assets, 'linux-amd64', ['deb', 'gz', 'appimage'])

  return [
    {
      key: 'macos-arm64',
      title: 'macOS (Apple Silicon)',
      archLabel: 'M1 / M2 / M3 / M4',
      hint: '适用于 Apple M 系列芯片 Mac，双击 .dmg 拖入「应用程序」即可使用。',
      recommended: detectedPlatform.value === 'macos-arm64',
      primary: macArm.primary,
      extras: macArm.extras
    },
    {
      key: 'macos-x64',
      title: 'macOS (Intel 芯片)',
      archLabel: 'x86_64',
      hint: '适用于老款 Intel 处理器 Mac，支持 .dmg 镜像或 .zip 压缩包安装。',
      recommended: detectedPlatform.value === 'macos-x64',
      primary: macX64.primary,
      extras: macX64.extras
    },
    {
      key: 'windows-x64',
      title: 'Windows (64 位)',
      archLabel: 'x64',
      hint: '适用于 Windows 10 / 11 64 位系统，下载 .exe 双击一键安装。',
      recommended: detectedPlatform.value === 'windows-x64',
      primary: winX64.primary,
      extras: winX64.extras
    },
    {
      key: 'linux-amd64',
      title: 'Linux (Ubuntu / Debian)',
      archLabel: 'amd64',
      hint: '适用于 Ubuntu / Debian 64 位桌面环境，下载 .deb 后运行 sudo apt install 安装。',
      recommended: detectedPlatform.value === 'linux-amd64',
      primary: linuxAmd64.primary,
      extras: linuxAmd64.extras
    }
  ]
})

const mobilePlatformCards = computed(() => {
  const pool = [...(mobileRelease.value?.assets || []), ...(release.value?.assets || [])]
  const android = pickPlatformAssets(pool, 'android', ['apk', 'aab'])
  const ios = pickPlatformAssets(pool, 'ios', ['ipa'])
  return [
    {
      key: 'android',
      title: 'Android 手机版',
      archLabel: 'APK',
      badge: '',
      hint: 'Android 8.0+ 通用安装包，下载 .apk 后直接安装，支持手机直连与远程控电脑。',
      recommended: detectedPlatform.value === 'android',
      primary: android.primary
    },
    {
      key: 'ios',
      title: 'iOS 手机版',
      archLabel: 'IPA',
      badge: '需自签',
      hint: 'iOS 15.0+ · 下载 .ipa 后使用 AltStore / SideStore / Sideloadly / 爱思助手自签安装。',
      recommended: detectedPlatform.value === 'ios',
      primary: ios.primary
    }
  ]
})

const publishedTimeText = computed(() => {
  const iso = release.value?.published_at
  if (!iso) return ''
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleString('zh-CN')
})

const mobilePublishedTimeText = computed(() => {
  const iso = mobileRelease.value?.published_at
  if (!iso) return ''
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleString('zh-CN')
})

onMounted(() => {
  refineDetectedArch()
  void fetchRelease(false)
})
</script>
