<template>
  <div class="space-y-6">
    <!-- Sub-view Switcher & Days Filter -->
    <div class="card flex flex-wrap items-center justify-between gap-3 p-4">
      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          class="rounded-lg px-3 py-1.5 text-xs font-medium transition-colors"
          :class="subView === 'overview' ? 'bg-primary-600 text-white' : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'"
          @click="subView = 'overview'"
        >
          远程联动与分发概览
        </button>
        <button
          type="button"
          class="rounded-lg px-3 py-1.5 text-xs font-medium transition-colors"
          :class="subView === 'feedback' ? 'bg-primary-600 text-white' : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'"
          @click="switchSubView('feedback')"
        >
          意见反馈处理 ({{ eco?.feedback_quality.total_count ?? feedbackTotal }})
        </button>
        <button
          type="button"
          class="rounded-lg px-3 py-1.5 text-xs font-medium transition-colors"
          :class="subView === 'plugins' ? 'bg-primary-600 text-white' : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'"
          @click="switchSubView('plugins')"
        >
          社区插件市场 ({{ eco?.plugin_ecosystem.total_plugins ?? communityPluginTotal }})
        </button>
      </div>

      <div v-if="subView === 'overview'" class="flex items-center gap-1.5">
        <button
          v-for="d in [7, 14, 30, 90]"
          :key="d"
          type="button"
          class="rounded-lg px-2.5 py-1 text-xs font-medium"
          :class="days === d ? 'bg-primary-600 text-white' : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'"
          @click="changeDays(d)"
        >
          近 {{ d }} 天
        </button>
      </div>
    </div>

    <!-- Sub-view 1: Remote Sync, OTA Distribution, Feedback & Plugin Quality Stats -->
    <template v-if="subView === 'overview'">
      <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <div class="card p-5">
          <div class="text-xs text-gray-500">PC × 移动端远程实时连接</div>
          <div class="mt-2 flex items-baseline gap-2">
            <span class="text-3xl font-bold text-emerald-600">{{ (eco?.ws_pc_count ?? 0) + (eco?.ws_mobile_count ?? 0) }}</span>
            <span class="text-xs text-gray-400">WS（PC {{ eco?.ws_pc_count ?? 0 }} / 移动 {{ eco?.ws_mobile_count ?? 0 }}）</span>
          </div>
          <div class="mt-1 text-xs text-gray-400">双端在线配对用户：{{ eco?.ws_paired_users ?? 0 }} 人</div>
        </div>

        <div class="card p-5">
          <div class="text-xs text-gray-500">期间远程指令 / 审批</div>
          <div class="mt-2 text-3xl font-bold text-indigo-600 dark:text-indigo-400">
            {{ totalRemoteCommands.toLocaleString() }}
          </div>
          <div class="mt-1 text-xs text-gray-400">
            Prompt {{ eco?.remote_totals.prompt_cmds ?? 0 }} · 审批 {{ eco?.remote_totals.approval_cmds ?? 0 }} · 定时任务 {{ eco?.remote_totals.task_cmds ?? 0 }}
          </div>
        </div>

        <div class="card p-5">
          <div class="text-xs text-gray-500">反馈处理质量（解决率 / SLA）</div>
          <div class="mt-2 flex items-baseline gap-2">
            <span class="text-3xl font-bold text-primary-600">{{ (eco?.feedback_quality.resolution_rate_pct ?? 0).toFixed(1) }}%</span>
            <span class="text-xs text-amber-600">待处理 {{ eco?.feedback_quality.pending_count ?? 0 }}</span>
          </div>
          <div class="mt-1 text-xs text-gray-400">
            平均首次响应：{{ (eco?.feedback_quality.avg_response_hours ?? 0).toFixed(1) }} 小时
          </div>
        </div>

        <div class="card p-5">
          <div class="text-xs text-gray-500">社区插件生态</div>
          <div class="mt-2 flex items-baseline gap-2">
            <span class="text-3xl font-bold">{{ eco?.plugin_ecosystem.published_count ?? 0 }}</span>
            <span class="text-xs text-gray-400">上架 / 共 {{ eco?.plugin_ecosystem.total_plugins ?? 0 }} 个</span>
          </div>
          <div class="mt-1 text-xs text-gray-400">
            累计下载 {{ (eco?.plugin_ecosystem.total_downloads ?? 0).toLocaleString() }} · 待处理举报 {{ eco?.plugin_ecosystem.open_reports_count ?? 0 }}
          </div>
        </div>
      </div>

      <!-- Remote Sync & Distribution Charts -->
      <div class="grid gap-4 lg:grid-cols-2">
        <section class="card space-y-3 p-5">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2 class="font-semibold">PC × 移动端远程联动趋势</h2>
              <p class="text-xs text-gray-500">
                信令链路累计：L1 {{ eco?.remote_totals.signal_l1 ?? 0 }} · L2 {{ eco?.remote_totals.signal_l2 ?? 0 }} · L3 {{ eco?.remote_totals.signal_l3 ?? 0 }} · 预览图 {{ eco?.remote_totals.preview_uploads ?? 0 }}
              </p>
            </div>
          </div>
          <div class="h-60">
            <Bar v-if="(eco?.remote_daily.length ?? 0) > 0" :data="remoteChartData" :options="stackedOptions" />
            <div v-else class="flex h-full items-center justify-center text-sm text-gray-400">期间暂无远程指令记录</div>
          </div>
        </section>

        <section class="card space-y-3 p-5">
          <div>
            <h2 class="font-semibold">桌面 Release 与 Mobile OTA 分发趋势</h2>
            <p class="text-xs text-gray-500">监控客户端版本检查、移动端 OTA Manifest 与热更新资源拉取量</p>
          </div>
          <div class="h-60">
            <Bar v-if="(eco?.distribution_daily.length ?? 0) > 0" :data="distChartData" :options="stackedOptions" />
            <div v-else class="flex h-full items-center justify-center text-sm text-gray-400">期间暂无分发检查事件</div>
          </div>
        </section>
      </div>

      <!-- Version Bug Clustering + Plugin Authors + Distribution Top -->
      <div class="grid gap-4 lg:grid-cols-3">
        <section class="card space-y-3 p-5">
          <h2 class="font-semibold">反馈按版本 Bug 聚类 Top 10</h2>
          <div class="flex flex-wrap gap-1.5 text-[11px]">
            <span
              v-for="[cat, cnt] in Object.entries(eco?.feedback_quality.category_counts || {})"
              :key="cat"
              class="rounded bg-gray-100 px-2 py-0.5 dark:bg-dark-700"
            >
              {{ categoryLabel(cat) }}: {{ cnt }}
            </span>
          </div>
          <table class="w-full text-left text-xs">
            <thead>
              <tr class="text-gray-500">
                <th class="p-2">客户端版本</th>
                <th class="p-2 text-right">Bug 数</th>
                <th class="p-2 text-right">总反馈</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!eco || eco.feedback_quality.top_bug_versions.length === 0">
                <td colspan="3" class="p-4 text-center text-gray-400">暂无版本反馈</td>
              </tr>
              <tr v-for="v in eco?.feedback_quality.top_bug_versions || []" :key="v.app_version" class="border-t dark:border-dark-600">
                <td class="p-2 font-mono font-medium">v{{ v.app_version }}</td>
                <td class="p-2 text-right font-mono font-semibold text-red-600">{{ v.bug_count }}</td>
                <td class="p-2 text-right font-mono">{{ v.total_count }}</td>
              </tr>
            </tbody>
          </table>
        </section>

        <section class="card space-y-3 p-5">
          <h2 class="font-semibold">插件开发者活跃榜</h2>
          <div class="flex flex-wrap gap-1.5 text-[11px]">
            <span
              v-for="[tier, cnt] in Object.entries(eco?.plugin_ecosystem.tier_counts || {})"
              :key="tier"
              class="rounded bg-indigo-50 px-2 py-0.5 text-indigo-700 dark:bg-indigo-900/40 dark:text-indigo-300"
            >
              {{ tier }}: {{ cnt }}
            </span>
            <span
              v-for="[src, cnt] in Object.entries(eco?.plugin_ecosystem.source_counts || {})"
              :key="src"
              class="rounded bg-gray-100 px-2 py-0.5 dark:bg-dark-700"
            >
              {{ src === 'archive' ? '压缩包' : 'Git' }}: {{ cnt }}
            </span>
          </div>
          <table class="w-full text-left text-xs">
            <thead>
              <tr class="text-gray-500">
                <th class="p-2">作者</th>
                <th class="p-2 text-right">插件数</th>
                <th class="p-2 text-right">总下载</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!eco || eco.plugin_ecosystem.top_authors.length === 0">
                <td colspan="3" class="p-4 text-center text-gray-400">暂无插件作者</td>
              </tr>
              <tr v-for="a in eco?.plugin_ecosystem.top_authors || []" :key="a.author_user_id" class="border-t dark:border-dark-600">
                <td class="p-2 font-medium">{{ a.author_name }}</td>
                <td class="p-2 text-right font-mono">{{ a.plugin_count }}</td>
                <td class="p-2 text-right font-mono font-semibold text-emerald-600">{{ a.downloads.toLocaleString() }}</td>
              </tr>
            </tbody>
          </table>
        </section>

        <section class="card space-y-3 p-5">
          <h2 class="font-semibold">OTA / 分发热点明细</h2>
          <table class="w-full text-left text-xs">
            <thead>
              <tr class="text-gray-500">
                <th class="p-2">类型 / 平台</th>
                <th class="p-2">版本 / Runtime</th>
                <th class="p-2 text-right">请求数</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!eco || eco.distribution_top.length === 0">
                <td colspan="3" class="p-4 text-center text-gray-400">暂无分发明细</td>
              </tr>
              <tr v-for="(d, idx) in eco?.distribution_top || []" :key="idx" class="border-t dark:border-dark-600">
                <td class="p-2">
                  <span class="rounded bg-gray-100 px-1.5 py-0.5 font-mono text-[10px] dark:bg-dark-700">{{ d.kind }}</span>
                  <span v-if="d.platform" class="ml-1 text-gray-500">{{ d.platform }}</span>
                </td>
                <td class="p-2 font-mono text-[11px] text-gray-500">
                  {{ d.runtime_version || d.version || '-' }}
                </td>
                <td class="p-2 text-right font-mono font-semibold">{{ d.count.toLocaleString() }}</td>
              </tr>
            </tbody>
          </table>
        </section>
      </div>
    </template>

    <!-- Sub-view 2: Feedback Management -->
    <template v-else-if="subView === 'feedback'">
      <section class="card space-y-4 p-5">
        <div class="flex flex-wrap items-center gap-3">
          <select v-model="feedbackFilter.status" class="input w-36" @change="loadFeedbacks(1)">
            <option value="">全部状态</option>
            <option value="pending">待处理</option>
            <option value="reviewing">处理中</option>
            <option value="resolved">已解决</option>
            <option value="closed">已关闭</option>
          </select>
          <select v-model="feedbackFilter.category" class="input w-36" @change="loadFeedbacks(1)">
            <option value="">全部分类</option>
            <option value="bug">问题 Bug</option>
            <option value="suggestion">功能建议</option>
            <option value="billing">计费与优惠</option>
            <option value="other">其他</option>
          </select>
          <input
            v-model="feedbackFilter.keyword"
            class="input min-w-[220px] flex-1"
            placeholder="搜索反馈内容或用户邮箱..."
            @keyup.enter="loadFeedbacks(1)"
          />
          <button class="btn btn-primary" :disabled="feedbackBusy" @click="loadFeedbacks(1)">查询</button>
        </div>

        <div class="space-y-3">
          <div v-if="feedbacks.length === 0" class="py-10 text-center text-sm text-gray-400">暂无符合条件的意见反馈</div>
          <div v-for="item in feedbacks" :key="item.id" class="rounded-xl border border-gray-200 p-4 dark:border-dark-600">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="flex flex-wrap items-center gap-2 text-xs">
                <span class="font-semibold text-gray-900 dark:text-white">
                  #{{ item.id }} · {{ item.user_email || item.username || `用户 ${item.user_id}` }}
                </span>
                <span class="rounded bg-gray-100 px-2 py-0.5 dark:bg-dark-700">{{ categoryLabel(item.category) }}</span>
                <span class="rounded px-2 py-0.5 font-medium" :class="statusClass(item.status)">
                  {{ statusLabel(item.status) }}
                </span>
                <span v-if="item.app_version" class="text-gray-400">v{{ item.app_version }}</span>
                <span v-if="item.os_info" class="text-gray-400">{{ item.os_info }}</span>
              </div>
              <div class="text-xs text-gray-400">{{ formatDateTime(item.created_at) }}</div>
            </div>

            <p class="mt-2 whitespace-pre-wrap text-sm text-gray-800 dark:text-gray-200">{{ item.content }}</p>

            <div v-if="item.images && item.images.length > 0" class="mt-3 flex flex-wrap gap-2">
              <button
                v-for="(imgSrc, idx) in item.images"
                :key="idx"
                type="button"
                class="h-20 w-24 overflow-hidden rounded-lg border border-gray-200 bg-gray-50 transition-transform hover:scale-105 dark:border-dark-600 dark:bg-dark-700"
                title="点击查看大图"
                @click="lightboxSrc = imgSrc"
              >
                <img :src="imgSrc" :alt="`反馈截图 ${idx + 1}`" class="h-full w-full object-cover" />
              </button>
            </div>

            <div v-if="item.admin_reply && editingId !== item.id" class="mt-3 rounded-lg bg-emerald-50/70 p-3 text-xs text-emerald-900 dark:bg-emerald-900/20 dark:text-emerald-200">
              <div class="font-semibold">管理员回复（{{ formatDateTime(item.replied_at || item.updated_at) }}）：</div>
              <div class="mt-1 whitespace-pre-wrap">{{ item.admin_reply }}</div>
            </div>

            <div v-if="editingId === item.id" class="mt-3 space-y-2 border-t pt-3 dark:border-dark-600">
              <div class="flex items-center gap-3">
                <label class="text-xs text-gray-500">处理状态</label>
                <select v-model="replyForm.status" class="input w-36">
                  <option value="pending">待处理</option>
                  <option value="reviewing">处理中</option>
                  <option value="resolved">已解决</option>
                  <option value="closed">已关闭</option>
                </select>
              </div>
              <textarea
                v-model="replyForm.admin_reply"
                class="input w-full"
                rows="3"
                placeholder="输入给用户的官方回复（用户在客户端可见）..."
              />
              <div class="flex items-center gap-2">
                <button class="btn btn-primary" :disabled="savingReply" @click="submitReply(item.id)">
                  {{ savingReply ? '提交中...' : '保存回复' }}
                </button>
                <button class="btn btn-secondary" @click="editingId = null">取消</button>
              </div>
            </div>

            <div v-else class="mt-3 flex justify-end">
              <button class="btn btn-secondary text-xs" @click="openReply(item)">
                {{ item.admin_reply ? '修改回复 / 状态' : '回复 / 处理' }}
              </button>
            </div>
          </div>
        </div>

        <div class="flex items-center justify-between pt-2 text-sm">
          <span class="text-xs text-gray-500">共 {{ feedbackTotal }} 条反馈</span>
          <div class="flex items-center gap-2">
            <button class="btn btn-secondary" :disabled="feedbackPage <= 1 || feedbackBusy" @click="loadFeedbacks(feedbackPage - 1)">上一页</button>
            <span>{{ feedbackPage }} / {{ Math.max(1, Math.ceil(feedbackTotal / 20)) }}</span>
            <button class="btn btn-secondary" :disabled="feedbackPage * 20 >= feedbackTotal || feedbackBusy" @click="loadFeedbacks(feedbackPage + 1)">下一页</button>
          </div>
        </div>
      </section>
    </template>

    <!-- Sub-view 3: Community Plugin Marketplace -->
    <template v-else>
      <section class="card space-y-4 p-5">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 class="font-semibold">公共社区插件管理</h2>
            <p class="mt-0.5 text-xs text-gray-500">免审直发模式 · 支持查看用户举报、推荐置顶与一键下架违规插件</p>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <select v-model="pluginFilter.status" class="input w-32 text-xs" @change="loadCommunityPlugins(1)">
              <option value="">全部状态</option>
              <option value="published">已上架</option>
              <option value="unlisted">作者下架</option>
              <option value="banned">已封禁下架</option>
            </select>
            <select v-model="pluginFilter.sort" class="input w-32 text-xs" @change="loadCommunityPlugins(1)">
              <option value="latest">最新更新</option>
              <option value="popular">下载最多</option>
              <option value="reports">举报最多</option>
            </select>
            <input
              v-model.trim="pluginFilter.keyword"
              class="input w-48 text-xs"
              placeholder="搜名称 / slug / 作者"
              @keyup.enter="loadCommunityPlugins(1)"
            />
            <button class="btn btn-secondary text-xs" @click="loadCommunityPlugins(1)">筛选</button>
          </div>
        </div>

        <div v-if="communityPlugins.length === 0" class="py-10 text-center text-sm text-gray-400">暂无社区上传插件</div>
        <div v-else class="space-y-3">
          <div v-for="pl in communityPlugins" :key="pl.id" class="rounded-xl border border-gray-200 p-4 dark:border-dark-700">
            <div class="flex flex-wrap items-start justify-between gap-3">
              <div class="min-w-0 flex-1 space-y-1">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="font-semibold">{{ pl.name }}</span>
                  <span class="rounded bg-gray-100 px-1.5 py-0.5 font-mono text-xs dark:bg-dark-700">
                    {{ pl.slug }} · v{{ pl.latest_version }}
                  </span>
                  <span class="rounded bg-indigo-100 px-1.5 py-0.5 text-xs font-medium text-indigo-700 dark:bg-indigo-900/40 dark:text-indigo-300">
                    {{ pl.tier }}
                  </span>
                  <span class="rounded bg-gray-100 px-1.5 py-0.5 text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                    {{ pl.source_kind === 'archive' ? '压缩包托管' : 'Git 仓库' }}
                  </span>
                  <span
                    class="rounded px-1.5 py-0.5 text-xs font-medium"
                    :class="
                      pl.status === 'published'
                        ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
                        : pl.status === 'banned'
                          ? 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300'
                          : 'bg-gray-200 text-gray-600 dark:bg-dark-600 dark:text-gray-300'
                    "
                  >
                    {{ pl.status === 'published' ? '已上架' : pl.status === 'banned' ? '已封禁' : '已下架' }}
                  </span>
                  <span v-if="pl.featured" class="rounded bg-amber-100 px-1.5 py-0.5 text-xs font-medium text-amber-700 dark:bg-amber-900/40 dark:text-amber-300">
                    精选置顶
                  </span>
                  <span v-if="pl.report_count > 0" class="rounded bg-red-100 px-1.5 py-0.5 text-xs font-medium text-red-700 dark:bg-red-900/40 dark:text-red-300">
                    被举报 {{ pl.report_count }} 次
                  </span>
                </div>
                <p class="text-xs text-gray-600 dark:text-gray-300">{{ pl.description || '无简介' }}</p>
                <div class="flex flex-wrap items-center gap-3 text-xs text-gray-400">
                  <span>作者：{{ pl.author_name }} ({{ pl.author_email || '#' + pl.author_user_id }})</span>
                  <span>下载：{{ pl.downloads_count }}</span>
                  <span v-if="pl.source_kind === 'archive'">文件：{{ pl.file_count }} 个 · {{ (pl.archive_size_bytes / 1024).toFixed(1) }} KB</span>
                  <span v-else class="max-w-xs truncate">{{ pl.git_url }}</span>
                  <span>更新：{{ formatDateTime(pl.updated_at) }}</span>
                </div>
                <div v-if="pl.ban_reason" class="text-xs text-red-500">下架原因：{{ pl.ban_reason }}</div>
              </div>

              <div class="flex shrink-0 flex-wrap items-center gap-2">
                <button class="btn btn-secondary text-xs" @click="togglePluginFeatured(pl)">
                  {{ pl.featured ? '取消精选' : '设为精选' }}
                </button>
                <button v-if="pl.report_count > 0" class="btn btn-secondary text-xs" @click="togglePluginReports(pl.id)">
                  {{ expandedReportPluginId === pl.id ? '收起举报' : '查看举报' }}
                </button>
                <button
                  v-if="pl.status !== 'banned'"
                  class="rounded-lg bg-red-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-red-700"
                  @click="banPlugin(pl)"
                >
                  一键下架
                </button>
                <button v-else class="btn btn-primary text-xs" @click="restorePlugin(pl)">恢复上架</button>
              </div>
            </div>

            <div v-if="expandedReportPluginId === pl.id" class="mt-3 space-y-1.5 rounded-lg bg-red-50/70 p-3 text-xs dark:bg-red-950/30">
              <div class="font-medium text-red-700 dark:text-red-300">用户举报记录：</div>
              <div v-if="(pluginReportsMap[pl.id] || []).length === 0" class="text-gray-400">加载中或暂无记录…</div>
              <div
                v-for="rep in pluginReportsMap[pl.id] || []"
                :key="rep.id"
                class="flex items-start justify-between gap-2 border-t border-red-200/60 pt-1.5 dark:border-red-900/40"
              >
                <span>{{ rep.reason }}</span>
                <span class="shrink-0 text-gray-400">{{ rep.reporter_email || '#' + rep.reporter_user_id }} · {{ formatDateTime(rep.created_at) }}</span>
              </div>
            </div>
          </div>
        </div>
      </section>
    </template>

    <!-- Feedback Image Lightbox -->
    <Teleport to="body">
      <div
        v-if="lightboxSrc"
        class="fixed inset-0 z-[9999] flex items-center justify-center bg-black/80 p-6 backdrop-blur-sm"
        @click="lightboxSrc = null"
      >
        <button
          type="button"
          class="absolute right-5 top-5 rounded-full bg-white/15 px-3 py-1.5 text-sm font-medium text-white hover:bg-white/25"
          @click="lightboxSrc = null"
        >
          关闭
        </button>
        <img
          :src="lightboxSrc"
          alt="反馈大图预览"
          class="max-h-[88vh] max-w-[92vw] rounded-xl border border-white/20 object-contain shadow-2xl"
          @click.stop
        />
      </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { Bar } from 'vue-chartjs'
import { Chart as ChartJS, CategoryScale, LinearScale, BarElement, Tooltip, Legend } from 'chart.js'
import {
  loomexAgentAPI,
  type CommunityPluginItem,
  type CommunityPluginReportItem,
  type LoomexAgentEcosystemAnalytics,
  type UserFeedbackItem
} from '@/api/loomexAgent'
import { formatDateTime, resolveLocalTimezone } from './formatters'

ChartJS.register(CategoryScale, LinearScale, BarElement, Tooltip, Legend)

const emit = defineEmits<{ (e: 'counts-updated', payload: { pendingFeedbacks: number; totalPlugins: number }): void }>()

const subView = ref<'overview' | 'feedback' | 'plugins'>('overview')
const days = ref(30)
const eco = ref<LoomexAgentEcosystemAnalytics | null>(null)

// Feedback state
const feedbacks = ref<UserFeedbackItem[]>([])
const feedbackTotal = ref(0)
const feedbackPage = ref(1)
const feedbackBusy = ref(false)
const feedbackFilter = reactive({ status: '', category: '', keyword: '' })
const editingId = ref<number | null>(null)
const savingReply = ref(false)
const replyForm = reactive({ status: 'resolved', admin_reply: '' })
const lightboxSrc = ref<string | null>(null)

// Plugins state
const communityPlugins = ref<CommunityPluginItem[]>([])
const communityPluginTotal = ref(0)
const pluginFilter = reactive({ status: '', sort: 'latest', keyword: '' })
const expandedReportPluginId = ref<number | null>(null)
const pluginReportsMap = reactive<Record<number, CommunityPluginReportItem[]>>({})

const totalRemoteCommands = computed(() => {
  const t = eco.value?.remote_totals
  if (!t) return 0
  return t.prompt_cmds + t.approval_cmds + t.task_cmds + t.other_cmds
})

const remoteChartData = computed(() => {
  const list = eco.value?.remote_daily || []
  return {
    labels: list.map((d) => d.date.slice(5)),
    datasets: [
      { label: '远程对话 Prompt', data: list.map((d) => d.prompt_cmds), backgroundColor: '#4f46e5', borderRadius: 3 },
      { label: '移动端审批', data: list.map((d) => d.approval_cmds), backgroundColor: '#10b981', borderRadius: 3 },
      { label: '定时任务触发', data: list.map((d) => d.task_cmds), backgroundColor: '#f59e0b', borderRadius: 3 },
      { label: '其他指令', data: list.map((d) => d.other_cmds), backgroundColor: '#94a3b8', borderRadius: 3 }
    ]
  }
})

const distChartData = computed(() => {
  const list = eco.value?.distribution_daily || []
  return {
    labels: list.map((d) => d.date.slice(5)),
    datasets: [
      { label: '桌面 Release 检查', data: list.map((d) => d.release_check), backgroundColor: '#6366f1', borderRadius: 3 },
      { label: 'Mobile OTA 检查', data: list.map((d) => d.ota_manifest), backgroundColor: '#10b981', borderRadius: 3 },
      { label: 'Mobile OTA 资源下载', data: list.map((d) => d.ota_asset), backgroundColor: '#06b6d4', borderRadius: 3 }
    ]
  }
})

const stackedOptions = {
  responsive: true,
  maintainAspectRatio: false,
  interaction: { mode: 'index' as const, intersect: false },
  plugins: { legend: { position: 'top' as const, labels: { boxWidth: 10, font: { size: 11 } } } },
  scales: {
    x: { stacked: true, grid: { display: false }, ticks: { font: { size: 10 } } },
    y: { stacked: true, beginAtZero: true, ticks: { precision: 0, font: { size: 10 } } }
  }
}

function categoryLabel(c: string): string {
  return ({ bug: '问题 Bug', suggestion: '功能建议', billing: '计费与优惠', other: '其他' } as Record<string, string>)[c] || c
}

function statusLabel(s: string): string {
  return ({ pending: '待处理', reviewing: '处理中', resolved: '已解决', closed: '已关闭' } as Record<string, string>)[s] || s
}

function statusClass(s: string): string {
  if (s === 'resolved') return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
  if (s === 'reviewing') return 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300'
  if (s === 'closed') return 'bg-gray-200 text-gray-600 dark:bg-dark-600 dark:text-gray-300'
  return 'bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-300'
}

async function loadEco(forceRefresh = false) {
  const res = await loomexAgentAPI.getEcosystemAnalytics({
    days: days.value,
    timezone: resolveLocalTimezone(),
    refresh: forceRefresh
  })
  eco.value = res
  emit('counts-updated', {
    pendingFeedbacks: res.feedback_quality.pending_count || 0,
    totalPlugins: res.plugin_ecosystem.total_plugins || 0
  })
}

async function loadFeedbacks(page = 1) {
  feedbackBusy.value = true
  feedbackPage.value = page
  try {
    const res = await loomexAgentAPI.listFeedbacks({
      status: feedbackFilter.status || undefined,
      category: feedbackFilter.category || undefined,
      keyword: feedbackFilter.keyword || undefined,
      page,
      page_size: 20
    })
    feedbacks.value = res.items || []
    feedbackTotal.value = res.total || 0
  } finally {
    feedbackBusy.value = false
  }
}

function openReply(item: UserFeedbackItem) {
  editingId.value = item.id
  replyForm.status = item.status === 'pending' ? 'resolved' : item.status
  replyForm.admin_reply = item.admin_reply || ''
}

async function submitReply(id: number) {
  savingReply.value = true
  try {
    await loomexAgentAPI.replyFeedback(id, { status: replyForm.status, admin_reply: replyForm.admin_reply })
    editingId.value = null
    await Promise.all([loadFeedbacks(feedbackPage.value), loadEco(true)])
  } finally {
    savingReply.value = false
  }
}

async function loadCommunityPlugins(page = 1) {
  const res = await loomexAgentAPI.listCommunityPlugins({
    status: pluginFilter.status || undefined,
    sort: pluginFilter.sort || 'latest',
    keyword: pluginFilter.keyword || undefined,
    page,
    page_size: 30
  })
  communityPlugins.value = res.items || []
  communityPluginTotal.value = res.total || 0
}

async function togglePluginFeatured(pl: CommunityPluginItem) {
  await loomexAgentAPI.updateCommunityPluginStatus(pl.id, { featured: !pl.featured })
  await Promise.all([loadCommunityPlugins(1), loadEco(true)])
}

async function banPlugin(pl: CommunityPluginItem) {
  const reason = window.prompt(`确定下架违规插件「${pl.name}」吗？请输入封禁原因：`, '违反社区安全规范')
  if (reason === null) return
  await loomexAgentAPI.updateCommunityPluginStatus(pl.id, { status: 'banned', ban_reason: reason.trim() })
  await Promise.all([loadCommunityPlugins(1), loadEco(true)])
}

async function restorePlugin(pl: CommunityPluginItem) {
  await loomexAgentAPI.updateCommunityPluginStatus(pl.id, { status: 'published', ban_reason: '' })
  await Promise.all([loadCommunityPlugins(1), loadEco(true)])
}

async function togglePluginReports(pluginId: number) {
  if (expandedReportPluginId.value === pluginId) {
    expandedReportPluginId.value = null
    return
  }
  expandedReportPluginId.value = pluginId
  const res = await loomexAgentAPI.listCommunityPluginReports(pluginId)
  pluginReportsMap[pluginId] = res.items || []
}

function switchSubView(v: 'overview' | 'feedback' | 'plugins') {
  subView.value = v
  if (v === 'feedback' && feedbacks.value.length === 0) void loadFeedbacks(1)
  if (v === 'plugins' && communityPlugins.value.length === 0) void loadCommunityPlugins(1)
}

function changeDays(d: number) {
  days.value = d
  void loadEco()
}

onMounted(() => {
  void loadEco()
})

defineExpose({
  refresh: async () => {
    await loadEco(true)
    if (subView.value === 'feedback') await loadFeedbacks(feedbackPage.value)
    if (subView.value === 'plugins') await loadCommunityPlugins(1)
  }
})
</script>
