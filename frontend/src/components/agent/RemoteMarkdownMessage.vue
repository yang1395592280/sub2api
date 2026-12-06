<template>
  <div class="remote-md-root space-y-2.5">
    <!-- eslint-disable-next-line vue/no-v-html -->
    <div
      class="remote-md-body break-words text-xs leading-relaxed text-gray-800 dark:text-gray-100"
      v-html="renderedHtml"
      @click="handleMarkdownClick"
    />

    <!-- Local generated preview images strip (for SVG/PNG links or tool outputs) -->
    <div
      v-if="galleryItems.length > 0"
      class="flex flex-wrap gap-2 border-t border-gray-100 pt-2.5 dark:border-dark-700"
    >
      <button
        v-for="item in galleryItems"
        :key="item.asset_id"
        type="button"
        class="group relative flex flex-col overflow-hidden rounded-xl border border-gray-200 bg-gray-50 text-left transition-all hover:border-primary-400 hover:shadow-sm dark:border-dark-600 dark:bg-dark-900/70"
        @click="openAsset(item)"
      >
        <div class="flex h-24 w-32 items-center justify-center overflow-hidden bg-white dark:bg-dark-800">
          <img
            v-if="blobUrls[item.asset_id]"
            :src="blobUrls[item.asset_id]"
            :alt="item.filename || '本地预览图'"
            loading="lazy"
            decoding="async"
            class="h-full w-full object-contain transition-transform duration-200 group-hover:scale-105"
          />
          <span v-else class="text-[10.5px] text-gray-400">加载预览图中…</span>
        </div>
        <div class="flex items-center justify-between gap-1 border-t border-gray-100 px-2 py-1 dark:border-dark-700">
          <span class="max-w-[112px] truncate font-mono text-[10px] text-gray-600 dark:text-gray-300">
            {{ item.filename || 'preview' }}
          </span>
        </div>
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, watch } from 'vue'
import { Marked } from 'marked'
import DOMPurify from 'dompurify'
import { agentRemoteAPI, type RemotePreviewAsset } from '@/api/agentRemote'

const props = defineProps<{
  content: string
  previewAssets?: RemotePreviewAsset[]
  deviceOnline?: boolean
  workspaceDir?: string
}>()

const emit = defineEmits<{
  fetchAsset: [payload: { path: string; workspaceDir?: string }]
  openLightbox: [payload: { url: string; filename: string; mimeType?: string }]
}>()

const blobUrls = reactive<Record<string, string>>({})
const loadingIds = new Set<string>()
const requestedPaths = reactive<Record<string, boolean>>({})

const LOCAL_IMAGE_EXT_RE = /\.(?:png|jpe?g|webp|gif|svg)(?:[?#].*)?$/i

function escapeHtml(str: string): string {
  return str
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

function safeDecodePath(raw: string): string {
  const cleaned = raw.trim().replace(/^<|>$/g, '')
  try {
    return decodeURIComponent(cleaned)
  } catch {
    return cleaned
  }
}

function basenameOf(raw: string): string {
  const clean = safeDecodePath(raw).split(/[?#]/)[0]
  const parts = clean.split(/[\\/]/).filter(Boolean)
  return parts[parts.length - 1] || clean
}

function isLocalImageRef(href?: string | null): boolean {
  if (!href) return false
  const trimmed = href.trim().replace(/^<|>$/g, '')
  if (!trimmed || /^(?:https?:|data:|blob:|mailto:|tel:|#)/i.test(trimmed)) return false
  return LOCAL_IMAGE_EXT_RE.test(trimmed)
}

const assetLookup = computed(() => {
  const byExact = new Map<string, RemotePreviewAsset>()
  const byDecoded = new Map<string, RemotePreviewAsset>()
  const byName = new Map<string, RemotePreviewAsset>()
  for (const asset of props.previewAssets || []) {
    if (!asset?.asset_id) continue
    if (asset.raw_path) {
      byExact.set(asset.raw_path.trim(), asset)
      byDecoded.set(safeDecodePath(asset.raw_path), asset)
      byName.set(basenameOf(asset.raw_path).toLowerCase(), asset)
    }
    if (asset.filename) {
      byName.set(asset.filename.trim().toLowerCase(), asset)
    }
  }
  return { byExact, byDecoded, byName }
})

function findAssetForHref(href?: string | null): RemotePreviewAsset | null {
  if (!href) return null
  const clean = href.trim().replace(/^<|>$/g, '')
  const { byExact, byDecoded, byName } = assetLookup.value
  return (
    byExact.get(clean) ||
    byDecoded.get(safeDecodePath(clean)) ||
    byName.get(basenameOf(clean).toLowerCase()) ||
    null
  )
}

async function ensureBlobLoaded(assetId: string) {
  if (!assetId || blobUrls[assetId] || loadingIds.has(assetId)) return
  loadingIds.add(assetId)
  try {
    const blob = await agentRemoteAPI.fetchPreviewAssetBlob(assetId)
    blobUrls[assetId] = URL.createObjectURL(blob)
  } catch {
    // Ignore expired or unavailable asset; user can retry fetch
  } finally {
    loadingIds.delete(assetId)
  }
}

watch(
  () => props.previewAssets,
  (list) => {
    for (const item of list || []) {
      if (item?.asset_id) {
        void ensureBlobLoaded(item.asset_id)
      }
    }
  },
  { immediate: true, deep: true }
)

onBeforeUnmount(() => {
  for (const url of Object.values(blobUrls)) {
    if (url.startsWith('blob:')) {
      URL.revokeObjectURL(url)
    }
  }
})

const galleryItems = computed(() => {
  const seen = new Set<string>()
  const out: RemotePreviewAsset[] = []
  for (const item of props.previewAssets || []) {
    if (!item?.asset_id || seen.has(item.asset_id)) continue
    seen.add(item.asset_id)
    out.push(item)
  }
  return out
})

const renderedHtml = computed(() => {
  const src = props.content || ''
  if (!src) return ''

  const instance = new Marked({
    gfm: true,
    breaks: true,
  })

  instance.use({
    renderer: {
      image({ href, title, text }) {
        const cleanHref = (href || '').trim().replace(/^<|>$/g, '')
        const matched = findAssetForHref(cleanHref)
        const altText = escapeHtml(text || matched?.filename || '本地预览图')
        if (matched) {
          const url = blobUrls[matched.asset_id]
          const fname = escapeHtml(matched.filename || basenameOf(cleanHref))
          if (url) {
            return `<figure class="remote-md-figure my-2 overflow-hidden rounded-xl border border-gray-200 bg-gray-50 dark:border-dark-600 dark:bg-dark-900/60">
              <button type="button" class="block w-full cursor-zoom-in bg-white p-1.5 text-center dark:bg-dark-800" data-preview-asset-id="${escapeHtml(matched.asset_id)}" data-preview-name="${fname}">
                <img src="${escapeHtml(url)}" alt="${altText}" loading="lazy" decoding="async" class="mx-auto max-h-72 max-w-full rounded-lg object-contain" />
              </button>
              <figcaption class="flex items-center justify-between gap-2 border-t border-gray-100 px-2.5 py-1.5 text-[10.5px] text-gray-500 dark:border-dark-700 dark:text-gray-400">
                <span class="truncate">${altText}</span>
                <span class="shrink-0 text-primary-600 dark:text-primary-400">点击放大</span>
              </figcaption>
            </figure>`
          }
          return `<div class="my-2 flex items-center gap-2 rounded-xl border border-gray-200 bg-gray-50 px-3 py-2 text-[11px] text-gray-500 dark:border-dark-600 dark:bg-dark-900/60 dark:text-gray-400">
            <span>正在加载电脑端预览图：${fname}…</span>
          </div>`
        }

        if (isLocalImageRef(cleanHref)) {
          const fname = escapeHtml(basenameOf(cleanHref))
          const isFetching = Boolean(requestedPaths[cleanHref])
          const label = isFetching
            ? `正在向电脑端拉取 ${fname}…`
            : props.deviceOnline
              ? `从电脑端加载预览图：${fname}`
              : `本地预览图（电脑离线）：${fname}`
          return `<div class="my-2 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-dashed border-gray-300 bg-gray-50/80 px-3 py-2 text-[11px] dark:border-dark-600 dark:bg-dark-900/50">
            <span class="min-w-0 truncate text-gray-600 dark:text-gray-300" title="${escapeHtml(cleanHref)}">${altText}</span>
            <button type="button" class="shrink-0 rounded-lg border border-primary-500/35 bg-primary-50 px-2.5 py-1 text-[10.5px] font-medium text-primary-600 transition-colors hover:bg-primary-100 dark:bg-primary-900/30 dark:text-primary-300" data-fetch-local-path="${escapeHtml(cleanHref)}">${label}</button>
          </div>`
        }

        if (/^https?:\/\//i.test(cleanHref)) {
          const titleAttr = title ? ` title="${escapeHtml(title)}"` : ''
          return `<img src="${escapeHtml(cleanHref)}" alt="${altText}"${titleAttr} loading="lazy" decoding="async" class="my-2 max-h-72 max-w-full rounded-lg border border-gray-200 object-contain dark:border-dark-600" />`
        }

        return `<span class="font-mono text-[11px] text-gray-500">[图片: ${altText}]</span>`
      },

      link({ href, title, text }) {
        const cleanHref = (href || '').trim().replace(/^<|>$/g, '')
        const matched = findAssetForHref(cleanHref)
        const label = escapeHtml(text || basenameOf(cleanHref) || cleanHref)
        if (matched) {
          const fname = escapeHtml(matched.filename || basenameOf(cleanHref))
          return `<button type="button" class="inline-flex items-center gap-1 rounded-md border border-primary-500/30 bg-primary-50 px-1.5 py-0.5 text-[11px] font-medium text-primary-600 hover:bg-primary-100 dark:bg-primary-900/30 dark:text-primary-300" data-preview-asset-id="${escapeHtml(matched.asset_id)}" data-preview-name="${fname}">${label}</button>`
        }
        if (isLocalImageRef(cleanHref)) {
          const isFetching = Boolean(requestedPaths[cleanHref])
          return `<button type="button" class="inline-flex items-center gap-1 rounded-md border border-primary-500/30 bg-primary-50/70 px-1.5 py-0.5 text-[11px] font-medium text-primary-600 hover:bg-primary-100 dark:bg-primary-900/25 dark:text-primary-300" data-fetch-local-path="${escapeHtml(cleanHref)}" title="${escapeHtml(cleanHref)}">${isFetching ? '拉取中…' : label}</button>`
        }
        if (/^https?:\/\//i.test(cleanHref)) {
          const titleAttr = title ? ` title="${escapeHtml(title)}"` : ''
          return `<a href="${escapeHtml(cleanHref)}"${titleAttr} target="_blank" rel="noopener noreferrer" class="text-primary-600 underline decoration-primary-500/40 underline-offset-2 hover:text-primary-700 dark:text-primary-400">${label}</a>`
        }
        return `<code class="rounded bg-gray-100 px-1 py-0.5 font-mono text-[11px] text-gray-700 dark:bg-dark-700 dark:text-gray-200">${label}</code>`
      },

      table(token) {
        const headerCells = token.header
          .map((cell) => {
            const align = cell.align ? ` style="text-align:${cell.align}"` : ''
            return `<th${align}>${this.parser.parseInline(cell.tokens)}</th>`
          })
          .join('')
        const bodyRows = token.rows
          .map((row) => {
            const tds = row
              .map((cell) => {
                const align = cell.align ? ` style="text-align:${cell.align}"` : ''
                return `<td${align}>${this.parser.parseInline(cell.tokens)}</td>`
              })
              .join('')
            return `<tr>${tds}</tr>`
          })
          .join('')
        return `<div class="remote-md-table-wrap my-2 overflow-x-auto rounded-lg border border-gray-200 dark:border-dark-600"><table class="remote-md-table"><thead><tr>${headerCells}</tr></thead><tbody>${bodyRows}</tbody></table></div>`
      },
    },
  })

  const rawHtml = instance.parse(src) as string
  return DOMPurify.sanitize(rawHtml, {
    ADD_ATTR: [
      'target',
      'rel',
      'data-preview-asset-id',
      'data-fetch-local-path',
      'data-preview-name',
      'loading',
      'decoding',
    ],
    ALLOWED_URI_REGEXP: /^(?:(?:https?|mailto|tel|blob):|[^a-z]|[a-z+.-]+(?:[^a-z+.-:]|$))/i,
  })
})

function openAsset(asset: RemotePreviewAsset) {
  const url = blobUrls[asset.asset_id]
  if (!url) {
    void ensureBlobLoaded(asset.asset_id)
    return
  }
  emit('openLightbox', {
    url,
    filename: asset.filename || 'preview.png',
    mimeType: asset.mime_type,
  })
}

function handleMarkdownClick(e: MouseEvent) {
  const target = e.target as HTMLElement | null
  if (!target) return
  const previewBtn = target.closest<HTMLElement>('[data-preview-asset-id]')
  if (previewBtn) {
    const assetId = previewBtn.dataset.previewAssetId || ''
    const found = (props.previewAssets || []).find((a) => a.asset_id === assetId)
    if (found) {
      openAsset(found)
    } else if (assetId && blobUrls[assetId]) {
      emit('openLightbox', {
        url: blobUrls[assetId],
        filename: previewBtn.dataset.previewName || 'preview.png',
      })
    }
    return
  }

  const fetchBtn = target.closest<HTMLElement>('[data-fetch-local-path]')
  if (fetchBtn) {
    const rawPath = fetchBtn.dataset.fetchLocalPath || ''
    if (!rawPath || !props.deviceOnline) return
    requestedPaths[rawPath] = true
    emit('fetchAsset', { path: rawPath, workspaceDir: props.workspaceDir })
    window.setTimeout(() => {
      delete requestedPaths[rawPath]
    }, 12000)
  }
}
</script>

<style scoped>
.remote-md-body :deep(h1),
.remote-md-body :deep(h2),
.remote-md-body :deep(h3),
.remote-md-body :deep(h4) {
  font-weight: 600;
  margin-top: 0.75rem;
  margin-bottom: 0.35rem;
  line-height: 1.4;
}

.remote-md-body :deep(h1) {
  font-size: 0.95rem;
}
.remote-md-body :deep(h2) {
  font-size: 0.875rem;
}
.remote-md-body :deep(h3) {
  font-size: 0.8125rem;
}

.remote-md-body :deep(p) {
  margin: 0.35rem 0;
}

.remote-md-body :deep(p:first-child) {
  margin-top: 0;
}
.remote-md-body :deep(p:last-child) {
  margin-bottom: 0;
}

.remote-md-body :deep(ul),
.remote-md-body :deep(ol) {
  margin: 0.35rem 0;
  padding-left: 1.25rem;
}

.remote-md-body :deep(ul) {
  list-style-type: disc;
}
.remote-md-body :deep(ol) {
  list-style-type: decimal;
}

.remote-md-body :deep(li) {
  margin: 0.18rem 0;
}

.remote-md-body :deep(blockquote) {
  margin: 0.5rem 0;
  border-left: 3px solid rgb(99 102 241 / 0.5);
  padding-left: 0.75rem;
  color: rgb(107 114 128);
}

.remote-md-body :deep(code) {
  border-radius: 0.3rem;
  background-color: rgb(243 244 246);
  padding: 0.1rem 0.3rem;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 0.7rem;
}

.dark .remote-md-body :deep(code) {
  background-color: rgb(31 41 55);
}

.remote-md-body :deep(pre) {
  margin: 0.5rem 0;
  overflow-x: auto;
  border-radius: 0.65rem;
  background-color: rgb(17 24 39);
  padding: 0.7rem 0.85rem;
  color: rgb(243 244 246);
}

.remote-md-body :deep(pre code) {
  background: transparent;
  padding: 0;
  color: inherit;
}

.remote-md-body :deep(.remote-md-table) {
  width: 100%;
  border-collapse: collapse;
  font-size: 0.72rem;
}

.remote-md-body :deep(.remote-md-table th),
.remote-md-body :deep(.remote-md-table td) {
  border-bottom: 1px solid rgb(229 231 235);
  padding: 0.45rem 0.6rem;
  text-align: left;
  vertical-align: top;
}

.remote-md-body :deep(.remote-md-table th) {
  background-color: rgb(249 250 251);
  font-weight: 600;
  white-space: nowrap;
}

.dark .remote-md-body :deep(.remote-md-table th),
.dark .remote-md-body :deep(.remote-md-table td) {
  border-color: rgb(55 65 81);
}

.dark .remote-md-body :deep(.remote-md-table th) {
  background-color: rgb(31 41 55 / 0.8);
}

.remote-md-body :deep(.remote-md-table tbody tr:last-child td) {
  border-bottom: none;
}

.remote-md-body :deep(hr) {
  margin: 0.6rem 0;
  border-color: rgb(229 231 235);
}
.dark .remote-md-body :deep(hr) {
  border-color: rgb(55 65 81);
}
</style>
