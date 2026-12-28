<template>
  <button
    type="button"
    data-testid="header-client-download"
    class="inline-flex shrink-0 items-center gap-1.5 rounded-xl border border-sky-200 bg-sky-50 px-2.5 py-1.5 text-sm font-medium text-sky-700 transition hover:border-sky-300 hover:bg-sky-100 hover:text-sky-800 dark:border-sky-800/70 dark:bg-sky-900/20 dark:text-sky-300 dark:hover:bg-sky-900/30"
    title="下载 Loomex Agent 桌面端与手机客户端"
    aria-label="客户端下载"
    aria-haspopup="dialog"
    @click="openDialog"
  >
    <svg
      class="h-4 w-4 flex-shrink-0"
      fill="none"
      viewBox="0 0 24 24"
      stroke="currentColor"
      stroke-width="2"
    >
      <path
        stroke-linecap="round"
        stroke-linejoin="round"
        d="M4 16v2a2 2 0 002 2h12a2 2 0 002-2v-2M7 10l5 5m0 0l5-5m-5 5V4"
      />
    </svg>
    <span class="hidden sm:inline">客户端下载</span>
  </button>

  <BaseDialog
    :show="open"
    title="下载 Loomex Agent 客户端"
    width="wide"
    :close-on-click-outside="true"
    @close="open = false"
  >
    <div class="space-y-4">
      <!-- Top release meta bar -->
      <div
        class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-gray-200/80 bg-gray-50/80 px-4 py-3 dark:border-dark-700 dark:bg-dark-800/60"
      >
        <div class="flex flex-wrap items-center gap-2 text-sm">
          <span class="font-semibold text-gray-900 dark:text-white">Loomex Agent 桌面端</span>
          <span
            v-if="release?.tag_name"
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
            class="rounded-lg border border-gray-200 bg-white px-2.5 py-1 text-xs font-medium text-gray-600 transition hover:bg-gray-100 disabled:opacity-50 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-300 dark:hover:bg-dark-600"
            :disabled="loading"
            @click="fetchRelease(true)"
          >
            {{ loading ? '获取中...' : '刷新版本' }}
          </button>
          <a
            href="/download"
            target="_blank"
            rel="noopener noreferrer"
            class="inline-flex items-center gap-1 rounded-lg border border-sky-200 bg-sky-50 px-2.5 py-1 text-xs font-medium text-sky-700 transition hover:bg-sky-100 dark:border-sky-800/70 dark:bg-sky-900/25 dark:text-sky-300 dark:hover:bg-sky-900/40"
          >
            <span>公开下载页</span>
            <span aria-hidden="true">↗</span>
          </a>
          <a
            :href="release?.html_url || FALLBACK_RELEASES_URL"
            target="_blank"
            rel="noopener noreferrer"
            class="inline-flex items-center gap-1 rounded-lg border border-gray-200 bg-white px-2.5 py-1 text-xs font-medium text-gray-700 transition hover:bg-gray-100 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-dark-600"
          >
            <span>GitHub 备用页</span>
            <span aria-hidden="true">↗</span>
          </a>
        </div>
      </div>

      <!-- Loading -->
      <div v-if="loading && !release" class="grid gap-3 sm:grid-cols-2">
        <div
          v-for="n in 4"
          :key="n"
          class="h-36 animate-pulse rounded-xl border border-gray-200/80 bg-gray-100/70 dark:border-dark-700 dark:bg-dark-800/60"
        />
      </div>

      <!-- Error fallback -->
      <div
        v-else-if="errorMessage && !release"
        class="space-y-3 rounded-xl border border-amber-200 bg-amber-50/70 p-4 text-sm text-amber-800 dark:border-amber-800/60 dark:bg-amber-900/20 dark:text-amber-200"
      >
        <p>{{ errorMessage }}</p>
        <div class="flex flex-wrap items-center gap-2">
          <button type="button" class="btn btn-secondary text-xs" @click="fetchRelease(true)">
            重新获取
          </button>
          <a
            :href="FALLBACK_RELEASES_URL"
            target="_blank"
            rel="noopener noreferrer"
            class="btn btn-primary text-xs"
          >
            前往 GitHub 下载最新版本 ↗
          </a>
        </div>
      </div>

      <!-- Desktop & Mobile Platform cards -->
      <template v-else-if="release">
        <div class="grid gap-3 sm:grid-cols-2">
          <div
            v-for="card in platformCards"
            :key="card.key"
            class="flex flex-col justify-between rounded-xl border p-4 transition"
            :class="
              card.recommended
                ? 'border-sky-300 bg-sky-50/40 dark:border-sky-700/80 dark:bg-sky-900/15'
                : 'border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-800/50'
            "
          >
            <div>
              <div class="flex items-start justify-between gap-2">
                <div class="flex items-center gap-2.5">
                  <div
                    class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg"
                    :class="card.iconBgClass"
                  >
                    <!-- Apple icon -->
                    <svg
                      v-if="card.osIcon === 'apple'"
                      class="h-5 w-5"
                      fill="currentColor"
                      viewBox="0 0 24 24"
                    >
                      <path
                        d="M18.71 19.5c-.83 1.24-1.71 2.45-3.05 2.47-1.34.03-1.77-.79-3.29-.79-1.53 0-2 .77-3.27.82-1.31.05-2.3-1.32-3.14-2.53C4.25 17 2.94 12.45 4.7 9.39c.87-1.52 2.43-2.48 4.12-2.51 1.28-.02 2.5.87 3.29.87.78 0 2.26-1.07 3.81-.91.65.03 2.47.26 3.64 1.98-.09.06-2.17 1.28-2.15 3.81.03 3.02 2.65 4.03 2.68 4.04-.03.07-.42 1.44-1.38 2.83M15.97 6.33c.64-.78 1.08-1.86.96-2.94-.93.04-2.06.62-2.72 1.4-.58.68-1.1 1.79-.96 2.84 1.04.08 2.09-.52 2.72-1.3z"
                      />
                    </svg>
                    <!-- Windows icon -->
                    <svg
                      v-else-if="card.osIcon === 'windows'"
                      class="h-5 w-5"
                      fill="currentColor"
                      viewBox="0 0 24 24"
                    >
                      <path
                        d="M3 5.548l7.354-1.008v7.094H3V5.548zm0 12.904l7.354 1.008v-7.018H3v6.01zm8.165 1.119L21 21v-8.558h-9.835v7.129zm0-15.142v7.205H21V3l-9.835 1.429z"
                      />
                    </svg>
                    <!-- Linux icon -->
                    <svg
                      v-else
                      class="h-5 w-5"
                      fill="none"
                      viewBox="0 0 24 24"
                      stroke="currentColor"
                      stroke-width="1.8"
                    >
                      <path
                        stroke-linecap="round"
                        stroke-linejoin="round"
                        d="M8 9l3 3-3 3m5 0h3M5 20h14a2 2 0 002-2V6a2 2 0 00-2-2H5a2 2 0 00-2 2v12a2 2 0 002 2z"
                      />
                    </svg>
                  </div>
                  <div>
                    <div class="flex flex-wrap items-center gap-1.5">
                      <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
                        {{ card.title }}
                      </h3>
                      <span
                        class="rounded bg-gray-100 px-1.5 py-0.5 font-mono text-[11px] font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300"
                      >
                        {{ card.archLabel }}
                      </span>
                    </div>
                    <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">
                      {{ card.subtitle }}
                    </p>
                  </div>
                </div>
                <span
                  v-if="card.recommended"
                  class="shrink-0 rounded-full bg-sky-100 px-2 py-0.5 text-[11px] font-medium text-sky-700 dark:bg-sky-900/50 dark:text-sky-300"
                >
                  推荐当前设备
                </span>
              </div>
              <p class="mt-2.5 text-xs leading-relaxed text-gray-500 dark:text-dark-400">
                {{ card.hint }}
              </p>
            </div>

            <div class="mt-3.5 space-y-2">
              <a
                v-if="card.primary"
                :href="card.primary.download_url"
                target="_blank"
                rel="noopener noreferrer"
                class="inline-flex w-full items-center justify-between gap-2 rounded-lg px-3 py-2 text-xs font-semibold transition"
                :class="
                  card.recommended
                    ? 'bg-sky-600 text-white hover:bg-sky-700'
                    : 'bg-gray-900 text-white hover:bg-gray-800 dark:bg-primary-600 dark:hover:bg-primary-500'
                "
              >
                <span class="truncate">下载 {{ formatLabel(card.primary.format) }}</span>
                <span class="shrink-0 font-mono text-[11px] opacity-85">
                  {{ formatBytes(card.primary.size) }}
                </span>
              </a>
              <div
                v-else
                class="rounded-lg border border-dashed border-gray-200 px-3 py-2 text-center text-xs text-gray-400 dark:border-dark-600"
              >
                当前版本暂未包含该平台安装包
              </div>

              <div v-if="card.extras.length > 0" class="flex flex-wrap gap-1.5">
                <a
                  v-for="extra in card.extras"
                  :key="extra.name"
                  :href="extra.download_url"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-flex items-center gap-1.5 rounded-lg border border-gray-200 bg-white px-2.5 py-1 text-[11px] font-medium text-gray-700 transition hover:border-gray-300 hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-700/80 dark:text-gray-200 dark:hover:bg-dark-700"
                >
                  <span>备用 {{ formatLabel(extra.format) }}</span>
                  <span class="font-mono text-gray-400">{{ formatBytes(extra.size) }}</span>
                </a>
              </div>
            </div>
          </div>
        </div>

        <!-- Mobile client section (Android & iOS) -->
        <div class="space-y-2.5 pt-1">
          <div
            class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-gray-200/80 bg-gray-50/80 px-4 py-2.5 dark:border-dark-700 dark:bg-dark-800/60"
          >
            <div class="flex flex-wrap items-center gap-2 text-sm">
              <span class="font-semibold text-gray-900 dark:text-white">手机客户端</span>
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
            <div class="flex items-center gap-2">
              <a
                v-if="mobileRelease?.checksums_url"
                :href="mobileRelease.checksums_url"
                target="_blank"
                rel="noopener noreferrer"
                class="font-mono text-[11px] text-sky-600 hover:underline dark:text-sky-400"
              >
                SHA256SUMS.txt ↗
              </a>
              <a
                :href="mobileRelease?.html_url || FALLBACK_MOBILE_RELEASES_URL"
                target="_blank"
                rel="noopener noreferrer"
                class="inline-flex items-center gap-1 rounded-lg border border-gray-200 bg-white px-2.5 py-1 text-xs font-medium text-gray-700 transition hover:bg-gray-100 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-dark-600"
              >
                <span>手机端发布页</span>
                <span aria-hidden="true">↗</span>
              </a>
            </div>
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <div
              v-for="card in mobilePlatformCards"
              :key="card.key"
              class="flex flex-col justify-between rounded-xl border p-4 transition"
              :class="
                card.recommended
                  ? 'border-sky-300 bg-sky-50/40 dark:border-sky-700/80 dark:bg-sky-900/15'
                  : 'border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-800/50'
              "
            >
              <div>
                <div class="flex items-start justify-between gap-2">
                  <div class="flex items-center gap-2.5">
                    <div
                      class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg"
                      :class="card.iconBgClass"
                    >
                      <!-- Android icon -->
                      <svg
                        v-if="card.osIcon === 'android'"
                        class="h-5 w-5"
                        fill="currentColor"
                        viewBox="0 0 24 24"
                      >
                        <path
                          d="M17.6 9.48l1.84-3.18c.16-.31.04-.69-.26-.85-.29-.15-.65-.06-.83.22l-1.88 3.24a11.463 11.463 0 00-8.94 0L5.65 5.67c-.19-.28-.54-.37-.83-.22-.3.16-.42.54-.26.85L6.4 9.48A10.78 10.78 0 001 18h22a10.78 10.78 0 00-5.4-8.52zM7 15.25a1.25 1.25 0 110-2.5 1.25 1.25 0 010 2.5zm10 0a1.25 1.25 0 110-2.5 1.25 1.25 0 010 2.5z"
                        />
                      </svg>
                      <!-- iOS Apple icon -->
                      <svg
                        v-else
                        class="h-5 w-5"
                        fill="currentColor"
                        viewBox="0 0 24 24"
                      >
                        <path
                          d="M18.71 19.5c-.83 1.24-1.71 2.45-3.05 2.47-1.34.03-1.77-.79-3.29-.79-1.53 0-2 .77-3.27.82-1.31.05-2.3-1.32-3.14-2.53C4.25 17 2.94 12.45 4.7 9.39c.87-1.52 2.43-2.48 4.12-2.51 1.28-.02 2.5.87 3.29.87.78 0 2.26-1.07 3.81-.91.65.03 2.47.26 3.64 1.98-.09.06-2.17 1.28-2.15 3.81.03 3.02 2.65 4.03 2.68 4.04-.03.07-.42 1.44-1.38 2.83M15.97 6.33c.64-.78 1.08-1.86.96-2.94-.93.04-2.06.62-2.72 1.4-.58.68-1.1 1.79-.96 2.84 1.04.08 2.09-.52 2.72-1.3z"
                        />
                      </svg>
                    </div>
                    <div>
                      <div class="flex flex-wrap items-center gap-1.5">
                        <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
                          {{ card.title }}
                        </h3>
                        <span
                          class="rounded bg-gray-100 px-1.5 py-0.5 font-mono text-[11px] font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300"
                        >
                          {{ card.archLabel }}
                        </span>
                        <span
                          v-if="card.badge"
                          class="rounded-full bg-amber-100 px-2 py-0.5 text-[11px] font-semibold text-amber-800 dark:bg-amber-900/50 dark:text-amber-300"
                        >
                          {{ card.badge }}
                        </span>
                      </div>
                      <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">
                        {{ card.subtitle }}
                      </p>
                    </div>
                  </div>
                  <span
                    v-if="card.recommended"
                    class="shrink-0 rounded-full bg-sky-100 px-2 py-0.5 text-[11px] font-medium text-sky-700 dark:bg-sky-900/50 dark:text-sky-300"
                  >
                    推荐当前设备
                  </span>
                </div>
                <p class="mt-2.5 text-xs leading-relaxed text-gray-500 dark:text-dark-400">
                  {{ card.hint }}
                </p>
              </div>

              <div class="mt-3.5 space-y-2">
                <a
                  v-if="card.primary"
                  :href="card.primary.download_url"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-flex w-full items-center justify-between gap-2 rounded-lg px-3 py-2 text-xs font-semibold transition"
                  :class="
                    card.recommended
                      ? 'bg-sky-600 text-white hover:bg-sky-700'
                      : 'bg-gray-900 text-white hover:bg-gray-800 dark:bg-primary-600 dark:hover:bg-primary-500'
                  "
                >
                  <span class="truncate">
                    下载 {{ formatLabel(card.primary.format) }}{{ card.badge ? `（${card.badge}）` : '' }}
                  </span>
                  <span class="shrink-0 font-mono text-[11px] opacity-85">
                    {{ formatBytes(card.primary.size) }}
                  </span>
                </a>
                <a
                  v-else
                  :href="mobileRelease?.html_url || FALLBACK_MOBILE_RELEASES_URL"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-flex w-full items-center justify-center rounded-lg border border-dashed border-gray-300 px-3 py-2 text-center text-xs font-medium text-gray-500 transition hover:border-gray-400 hover:text-gray-700 dark:border-dark-600 dark:text-dark-300"
                >
                  暂未检测到安装包 · 前往手机端发布页查看 ↗
                </a>

                <div v-if="card.extras.length > 0" class="flex flex-wrap gap-1.5">
                  <a
                    v-for="extra in card.extras"
                    :key="extra.name"
                    :href="extra.download_url"
                    target="_blank"
                    rel="noopener noreferrer"
                    class="inline-flex items-center gap-1.5 rounded-lg border border-gray-200 bg-white px-2.5 py-1 text-[11px] font-medium text-gray-700 transition hover:border-gray-300 hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-700/80 dark:text-gray-200 dark:hover:bg-dark-700"
                  >
                    <span>备用 {{ formatLabel(extra.format) }}</span>
                    <span class="font-mono text-gray-400">{{ formatBytes(extra.size) }}</span>
                  </a>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- Any extra non-standard platform assets -->
        <div
          v-if="otherAssets.length > 0"
          class="rounded-xl border border-gray-200/80 p-3 dark:border-dark-700"
        >
          <div class="mb-2 text-xs font-medium text-gray-600 dark:text-gray-300">其他安装包</div>
          <div class="flex flex-wrap gap-2">
            <a
              v-for="asset in otherAssets"
              :key="asset.name"
              :href="asset.download_url"
              target="_blank"
              rel="noopener noreferrer"
              class="inline-flex items-center gap-2 rounded-lg border border-gray-200 bg-gray-50 px-3 py-1.5 text-xs text-gray-700 hover:bg-gray-100 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200"
            >
              <span class="font-mono">{{ asset.name }}</span>
              <span class="text-gray-400">{{ formatBytes(asset.size) }}</span>
            </a>
          </div>
        </div>

        <!-- Release notes & checksum footer -->
        <div
          v-if="release.body"
          class="rounded-xl border border-gray-200/80 bg-gray-50/70 p-3.5 text-xs dark:border-dark-700 dark:bg-dark-800/50"
        >
          <div class="font-semibold text-gray-700 dark:text-gray-200">桌面端本次更新内容</div>
          <p class="mt-1.5 whitespace-pre-wrap leading-relaxed text-gray-600 dark:text-gray-300">
            {{ release.body }}
          </p>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-gray-400">
          <span>默认优先通过官方高速直连节点（Cloudflare R2）下载，同时保留 GitHub 备用通道；桌面端支持内建热更新与 Ed25519 离线验签。</span>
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
      </template>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import {
  loomexAgentAPI,
  type LoomexAgentLatestRelease,
  type LoomexAgentReleaseAsset
} from '@/api/loomexAgent'

const FALLBACK_RELEASES_URL = 'https://github.com/yang1395592280/loomex-agent-releases/releases/latest'
const FALLBACK_MOBILE_RELEASES_URL =
  'https://github.com/yang1395592280/loomex-agent-mobile-releases/releases/latest'

const open = ref(false)
const loading = ref(false)
const errorMessage = ref('')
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
  if (ua.includes('mac') || platform.includes('mac')) {
    // Most modern Macs are Apple Silicon; userAgentData architecture check refines below if supported.
    return 'macos-arm64'
  }
  if (ua.includes('linux') || platform.includes('linux')) return 'linux-amd64'
  return ''
}

function refineDetectedArch() {
  const nav = navigator as Navigator & {
    userAgentData?: { getHighEntropyValues?: (hints: string[]) => Promise<{ architecture?: string; platform?: string }> }
  }
  if (!nav?.userAgentData?.getHighEntropyValues) return
  nav.userAgentData
    .getHighEntropyValues(['architecture', 'platform'])
    .then((info) => {
      const plat = (info.platform || '').toLowerCase()
      const arch = (info.architecture || '').toLowerCase()
      if (plat.includes('android')) {
        detectedPlatform.value = 'android'
      } else if (plat.includes('ios')) {
        detectedPlatform.value = 'ios'
      } else if (plat.includes('mac')) {
        detectedPlatform.value = arch.includes('x86') ? 'macos-x64' : 'macos-arm64'
      } else if (plat.includes('win')) {
        detectedPlatform.value = 'windows-x64'
      } else if (plat.includes('linux')) {
        detectedPlatform.value = 'linux-amd64'
      }
    })
    .catch(() => {
      // ignore unsupported UA hints
    })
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
      '获取最新版本信息失败，可直接前往 GitHub 发布页选择对应版本下载。'
  } finally {
    loading.value = false
  }
}

function openDialog() {
  open.value = true
  refineDetectedArch()
  if (!release.value && !loading.value) {
    void fetchRelease(false)
  }
}

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return ''
  const mb = bytes / (1024 * 1024)
  if (mb >= 1) return `${mb.toFixed(1)} MB`
  const kb = bytes / 1024
  return `${kb.toFixed(0)} KB`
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
    case 'appimage':
      return '.AppImage'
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
  if (list.length === 0) return { primary: null as LoomexAgentReleaseAsset | null, extras: [] as LoomexAgentReleaseAsset[] }
  const sorted = [...list].sort((a, b) => {
    const ai = preferredFormats.indexOf(a.format.toLowerCase())
    const bi = preferredFormats.indexOf(b.format.toLowerCase())
    const ar = ai === -1 ? 99 : ai
    const br = bi === -1 ? 99 : bi
    return ar - br
  })
  return {
    primary: sorted[0] || null,
    extras: sorted.slice(1)
  }
}

const KNOWN_PLATFORMS = new Set(['macos-arm64', 'macos-x64', 'windows-x64', 'linux-amd64'])
const mobileRelease = computed(() => release.value?.mobile ?? null)

const platformCards = computed(() => {
  const assets = release.value?.assets
  const macArm = pickPlatformAssets(assets, 'macos-arm64', ['dmg', 'zip'])
  const macX64 = pickPlatformAssets(assets, 'macos-x64', ['dmg', 'zip'])
  const winX64 = pickPlatformAssets(assets, 'windows-x64', ['exe', 'msi', 'zip'])
  const linuxAmd64 = pickPlatformAssets(assets, 'linux-amd64', ['deb', 'appimage', 'rpm'])

  return [
    {
      key: 'macos-arm64',
      title: 'macOS (Apple Silicon)',
      archLabel: 'M1 / M2 / M3 / M4',
      subtitle: 'macOS ARM64 版本',
      hint: '适用于 Apple M 系列芯片 Mac，双击 .dmg 拖入「应用程序」即可使用。',
      osIcon: 'apple' as const,
      iconBgClass: 'bg-gray-900 text-white dark:bg-white/10 dark:text-white',
      recommended: detectedPlatform.value === 'macos-arm64',
      primary: macArm.primary,
      extras: macArm.extras
    },
    {
      key: 'macos-x64',
      title: 'macOS (Intel 芯片)',
      archLabel: 'x86_64',
      subtitle: 'macOS Intel 版本',
      hint: '适用于老款 Intel 处理器 Mac，支持 .dmg 镜像或 .zip 压缩包安装。',
      osIcon: 'apple' as const,
      iconBgClass: 'bg-gray-700 text-white dark:bg-white/10 dark:text-gray-200',
      recommended: detectedPlatform.value === 'macos-x64',
      primary: macX64.primary,
      extras: macX64.extras
    },
    {
      key: 'windows-x64',
      title: 'Windows (64 位)',
      archLabel: 'x64',
      subtitle: 'Windows 10 / 11 安装程序',
      hint: '适用于 Windows 10 / 11 64 位系统，下载 .exe 双击按向导一键安装。',
      osIcon: 'windows' as const,
      iconBgClass: 'bg-blue-600 text-white dark:bg-blue-500/25 dark:text-blue-300',
      recommended: detectedPlatform.value === 'windows-x64',
      primary: winX64.primary,
      extras: winX64.extras
    },
    {
      key: 'linux-amd64',
      title: 'Linux (Ubuntu / Debian)',
      archLabel: 'amd64',
      subtitle: 'Linux Debian 系安装包',
      hint: '适用于 Ubuntu / Debian 64 位桌面环境，下载 .deb 后运行 sudo apt install 安装。',
      osIcon: 'linux' as const,
      iconBgClass: 'bg-amber-600 text-white dark:bg-amber-500/25 dark:text-amber-300',
      recommended: detectedPlatform.value === 'linux-amd64',
      primary: linuxAmd64.primary,
      extras: linuxAmd64.extras
    }
  ]
})

const mobilePlatformCards = computed(() => {
  // 优先从独立手机端发版仓获取；若主发版仓内也附带了 apk/ipa 则一并兼容识别
  const pool = [...(mobileRelease.value?.assets || []), ...(release.value?.assets || [])]
  const android = pickPlatformAssets(pool, 'android', ['apk', 'aab'])
  const ios = pickPlatformAssets(pool, 'ios', ['ipa'])

  return [
    {
      key: 'android',
      title: 'Android 手机版',
      archLabel: 'APK',
      badge: '',
      subtitle: 'Android 8.0+ 通用安装包',
      hint: '下载 .apk 后直接在手机安装，支持手机直连对话与远程控制已绑定电脑。',
      osIcon: 'android' as const,
      iconBgClass: 'bg-emerald-600 text-white dark:bg-emerald-500/25 dark:text-emerald-300',
      recommended: detectedPlatform.value === 'android',
      primary: android.primary,
      extras: android.extras
    },
    {
      key: 'ios',
      title: 'iOS 手机版',
      archLabel: 'IPA',
      badge: '需自签',
      subtitle: 'iOS 15.0+ · 需自签安装',
      hint: 'iOS 暂未上架 App Store，下载 .ipa 后需使用 AltStore、SideStore、Sideloadly、爱思助手或个人/企业证书自签安装。',
      osIcon: 'apple' as const,
      iconBgClass: 'bg-slate-900 text-white dark:bg-white/10 dark:text-white',
      recommended: detectedPlatform.value === 'ios',
      primary: ios.primary,
      extras: ios.extras
    }
  ]
})

const otherAssets = computed(() =>
  (release.value?.assets || []).filter(
    (a) => !KNOWN_PLATFORMS.has(a.platform) && a.platform !== 'android' && a.platform !== 'ios'
  )
)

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
</script>
