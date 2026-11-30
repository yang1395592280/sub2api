<template>
  <AppLayout>
    <div class="mx-auto max-w-5xl space-y-4 pb-8">
      <!-- Top Header -->
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h1 class="text-xl font-bold sm:text-2xl">Agent 远程控制台</h1>
          <p class="mt-0.5 text-xs text-gray-500">
            实时查看名下电脑端 Loomex Agent 正在执行的任务、远程审批与追问
          </p>
        </div>
        <div class="flex items-center gap-2">
          <span
            class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium"
            :class="wsConnected ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300' : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-300'"
          >
            <span class="h-2 w-2 rounded-full" :class="wsConnected ? 'bg-emerald-500 animate-pulse' : 'bg-gray-400'" />
            {{ wsConnected ? '实时同步中' : '轮询同步中' }}
          </span>
          <button class="btn btn-secondary text-xs" :disabled="loading" @click="loadDevices">
            刷新
          </button>
        </div>
      </div>

      <!-- Toast notice -->
      <div
        v-if="notice"
        class="rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-3.5 py-2 text-xs text-emerald-700 dark:text-emerald-300"
      >
        {{ notice }}
      </div>
      <div
        v-if="errorMsg"
        class="rounded-xl border border-red-500/30 bg-red-500/10 px-3.5 py-2 text-xs text-red-700 dark:text-red-300"
      >
        {{ errorMsg }}
      </div>

      <!-- Device Switcher Strip -->
      <section class="card p-3.5">
        <div class="mb-2 flex items-center justify-between">
          <span class="text-xs font-semibold text-gray-600 dark:text-gray-300">我的电脑设备 ({{ devices.length }})</span>
          <span v-if="activeDevice" class="text-[11px] text-gray-400">
            更新于 {{ formatTime(activeDevice.updated_at) }}
          </span>
        </div>

        <div v-if="devices.length === 0" class="py-6 text-center text-xs text-gray-400">
          尚未检测到已登录的桌面端 Loomex Agent。在电脑上登录本账号后，这里会自动出现你的设备。
        </div>

        <div v-else class="flex gap-2.5 overflow-x-auto pb-1">
          <div
            v-for="dev in devices"
            :key="dev.device_id"
            class="min-w-[200px] shrink-0 cursor-pointer rounded-xl border p-3 transition-all"
            :class="selectedDeviceId === dev.device_id
              ? 'border-primary-500 bg-primary-50/50 dark:bg-primary-900/20'
              : 'border-gray-200 hover:border-gray-300 dark:border-dark-600'"
            @click="selectDevice(dev.device_id)"
          >
            <div class="flex items-center justify-between gap-2">
              <div class="flex min-w-0 items-center gap-1.5">
                <span
                  class="h-2 w-2 shrink-0 rounded-full"
                  :class="dev.online ? 'bg-emerald-500' : 'bg-gray-400'"
                />
                <span class="truncate text-sm font-semibold">{{ dev.device_name || '未命名电脑' }}</span>
              </div>
              <span
                v-if="dev.pending_approvals?.length"
                class="shrink-0 rounded-full bg-amber-500 px-1.5 py-0.5 text-[10px] font-bold text-white"
              >
                待审批 {{ dev.pending_approvals.length }}
              </span>
            </div>
            <div class="mt-1 flex items-center justify-between text-[11px] text-gray-500">
              <span>{{ dev.os || '-' }} / {{ dev.arch || '-' }}</span>
              <span>{{ dev.sessions?.length || 0 }} 个对话</span>
            </div>
          </div>
        </div>
      </section>

      <!-- High-Priority Pending Approvals / Questions Banner -->
      <section
        v-if="activeDevice && activeDevice.pending_approvals.length > 0"
        class="space-y-2.5"
      >
        <div
          v-for="req in activeDevice.pending_approvals"
          :key="req.request_id"
          class="rounded-2xl border-2 border-amber-400 bg-amber-50/80 p-4 shadow-sm dark:border-amber-500/70 dark:bg-amber-950/30"
        >
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-2">
              <span class="rounded-full bg-amber-500 px-2 py-0.5 text-[10px] font-bold text-white">
                等待电脑端确认
              </span>
              <span class="text-sm font-semibold text-gray-900 dark:text-white">{{ req.title }}</span>
            </div>
            <span class="text-[11px] text-gray-500">单端确认后另一端自动收起</span>
          </div>

          <pre
            v-if="req.message"
            class="mt-2 max-h-40 overflow-auto whitespace-pre-wrap break-words rounded-xl bg-white/80 p-3 font-mono text-xs text-gray-800 dark:bg-dark-800 dark:text-gray-200"
          >{{ req.message }}</pre>

          <!-- Confirm buttons -->
          <div v-if="req.method === 'confirm'" class="mt-3 flex flex-wrap gap-2">
            <button
              class="btn btn-primary text-xs"
              :disabled="resolvingId === req.request_id"
              @click="resolveApproval(req, { confirmed: true })"
            >
              允许执行
            </button>
            <button
              class="btn btn-secondary text-xs"
              :disabled="resolvingId === req.request_id"
              @click="resolveApproval(req, { confirmed: false })"
            >
              拒绝
            </button>
          </div>

          <!-- Select options -->
          <div v-else-if="req.method === 'select' && req.options?.length" class="mt-3 flex flex-wrap gap-2">
            <button
              v-for="opt in req.options"
              :key="opt"
              class="btn btn-primary text-xs"
              :disabled="resolvingId === req.request_id"
              @click="resolveApproval(req, { value: opt })"
            >
              {{ opt }}
            </button>
            <button
              class="btn btn-secondary text-xs"
              :disabled="resolvingId === req.request_id"
              @click="resolveApproval(req, { cancelled: true })"
            >
              取消
            </button>
          </div>

          <!-- Free-text input / editor -->
          <div v-else class="mt-3 space-y-2">
            <textarea
              v-model="approvalInputs[req.request_id]"
              rows="2"
              class="input w-full text-xs"
              :placeholder="req.placeholder || '输入回复内容并提交给电脑端…'"
            />
            <div class="flex gap-2">
              <button
                class="btn btn-primary text-xs"
                :disabled="resolvingId === req.request_id"
                @click="resolveApproval(req, { value: approvalInputs[req.request_id] || '' })"
              >
                提交回答
              </button>
              <button
                class="btn btn-secondary text-xs"
                :disabled="resolvingId === req.request_id"
                @click="resolveApproval(req, { cancelled: true })"
              >
                取消
              </button>
            </div>
          </div>
        </div>
      </section>

      <!-- Main Area: Sessions & Live Chat Echo -->
      <div v-if="activeDevice" class="grid gap-4 lg:grid-cols-[260px_1fr]">
        <!-- Sessions List -->
        <aside class="card space-y-2 p-3">
          <div class="text-xs font-semibold text-gray-500">该电脑的活跃会话</div>
          <div v-if="activeDevice.sessions.length === 0" class="py-6 text-center text-xs text-gray-400">
            暂无同步会话
          </div>
          <div v-else class="flex gap-2 overflow-x-auto lg:flex-col lg:overflow-x-visible">
            <button
              v-for="sess in activeDevice.sessions"
              :key="sess.session_id"
              type="button"
              class="min-w-[180px] shrink-0 rounded-xl border p-2.5 text-left transition-colors lg:min-w-0"
              :class="selectedSessionId === sess.session_id
                ? 'border-primary-500 bg-primary-50/50 dark:bg-primary-900/20'
                : 'border-transparent bg-gray-50 hover:bg-gray-100 dark:bg-dark-700/60 dark:hover:bg-dark-700'"
              @click="selectedSessionId = sess.session_id"
            >
              <div class="flex items-center justify-between gap-1.5">
                <span class="truncate text-xs font-semibold">{{ sess.title || '未命名对话' }}</span>
                <span
                  v-if="sess.status === 'running'"
                  class="shrink-0 rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] font-medium text-sky-600"
                >
                  运行中
                </span>
                <span
                  v-else-if="sess.status === 'needs_approval'"
                  class="shrink-0 rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-medium text-amber-600"
                >
                  待审批
                </span>
              </div>
              <div v-if="sess.active_turn_preview" class="mt-1 line-clamp-1 text-[11px] text-gray-500">
                {{ sess.active_turn_preview }}
              </div>
            </button>
          </div>
        </aside>

        <!-- Live Chat Echo + Mobile Composer -->
        <section class="card flex min-h-[420px] flex-col overflow-hidden">
          <div class="flex items-center justify-between border-b px-4 py-3 dark:border-dark-600">
            <div class="min-w-0">
              <div class="truncate text-sm font-semibold">
                {{ activeSession?.title || '请选择一个会话' }}
              </div>
              <div v-if="activeSession?.workspace_dir" class="truncate font-mono text-[11px] text-gray-400">
                {{ activeSession.workspace_dir }}
              </div>
            </div>
            <button
              v-if="activeSession && (activeSession.status === 'running' || activeSession.status === 'needs_approval')"
              class="btn btn-secondary shrink-0 text-xs text-red-600"
              :disabled="sendingCmd"
              @click="sendAbort"
            >
              停止任务
            </button>
          </div>

          <div class="flex-1 space-y-3 overflow-y-auto p-4" style="max-height: 55vh">
            <div v-if="!activeSession || !activeSession.turns?.length" class="py-12 text-center text-xs text-gray-400">
              暂无消息记录，可在下方直接向这台电脑发送指令
            </div>
            <div
              v-for="turn in activeSession?.turns || []"
              :key="turn.id"
              class="space-y-1.5"
              :class="turn.role === 'user' ? 'flex flex-col items-end' : ''"
            >
              <div
                v-if="turn.role === 'user'"
                class="max-w-[85%] whitespace-pre-wrap rounded-2xl bg-primary-600 px-3.5 py-2 text-xs text-white"
              >
                {{ turn.content }}
              </div>
              <div v-else class="space-y-1.5">
                <details
                  v-if="turn.process_items && turn.process_items.length > 0"
                  class="rounded-xl border border-gray-200 bg-gray-50/70 px-3 py-2 text-xs dark:border-dark-600 dark:bg-dark-700/40"
                >
                  <summary class="cursor-pointer select-none text-gray-500">
                    {{ turn.status === 'streaming' ? '正在执行步骤' : '思考与工具过程' }}（{{ turn.process_items.length }} 步）
                  </summary>
                  <div class="mt-2 space-y-1.5 border-t pt-2 dark:border-dark-600">
                    <div
                      v-for="(p, idx) in turn.process_items"
                      :key="idx"
                      class="rounded bg-white/80 p-2 font-mono text-[11px] dark:bg-dark-800"
                    >
                      <div class="font-semibold text-gray-700 dark:text-gray-200">
                        [{{ p.kind }}] {{ p.title }}
                      </div>
                      <div v-if="p.detail" class="mt-0.5 line-clamp-4 whitespace-pre-wrap text-gray-500">
                        {{ p.detail }}
                      </div>
                    </div>
                  </div>
                </details>

                <div
                  class="whitespace-pre-wrap break-words rounded-2xl border border-gray-200 bg-white px-3.5 py-2.5 text-xs leading-relaxed text-gray-800 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-100"
                >
                  <span v-if="turn.content">{{ turn.content }}</span>
                  <span v-else-if="turn.status === 'streaming'" class="animate-pulse text-gray-400">
                    电脑端正在思考与生成中…
                  </span>
                  <span v-else-if="turn.error" class="text-red-500">{{ turn.error }}</span>
                </div>
              </div>
            </div>
          </div>

          <!-- Bottom Composer -->
          <form
            class="border-t p-3 dark:border-dark-600"
            @submit.prevent="sendPrompt"
          >
            <div class="flex items-end gap-2">
              <textarea
                v-model="promptText"
                rows="2"
                :disabled="!activeDevice.online || sendingCmd"
                class="input min-w-0 flex-1 resize-none text-xs"
                :placeholder="activeDevice.online ? '给这台电脑发送新消息或追问…' : '该电脑当前离线，上线后可发送指令'"
              />
              <div class="flex shrink-0 flex-col gap-1.5">
                <select
                  v-if="activeSession?.status === 'running'"
                  v-model="promptMode"
                  class="input py-1 text-[11px]"
                >
                  <option value="queue">排队</option>
                  <option value="steer">插队</option>
                </select>
                <button
                  type="submit"
                  class="btn btn-primary text-xs"
                  :disabled="!activeDevice.online || sendingCmd || !promptText.trim()"
                >
                  {{ sendingCmd ? '发送中' : '发送' }}
                </button>
              </div>
            </div>
          </form>
        </section>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import {
  agentRemoteAPI,
  type RemoteDeviceSnapshot,
  type RemotePendingApproval
} from '@/api/agentRemote'

const devices = ref<RemoteDeviceSnapshot[]>([])
const selectedDeviceId = ref<string>('')
const selectedSessionId = ref<string>('')
const loading = ref(false)
const wsConnected = ref(false)
const notice = ref('')
const errorMsg = ref('')
const promptText = ref('')
const promptMode = ref<'queue' | 'steer'>('queue')
const sendingCmd = ref(false)
const resolvingId = ref<string | null>(null)
const approvalInputs = reactive<Record<string, string>>({})

let ws: WebSocket | null = null
let reconnectTimer: number | null = null
let pollTimer: number | null = null

const activeDevice = computed(
  () => devices.value.find((d) => d.device_id === selectedDeviceId.value) || devices.value[0] || null
)

const activeSession = computed(() => {
  const dev = activeDevice.value
  if (!dev) return null
  return (
    dev.sessions.find((s) => s.session_id === selectedSessionId.value) ||
    dev.sessions.find((s) => s.session_id === dev.active_session_id) ||
    dev.sessions[0] ||
    null
  )
})

function formatTime(ts?: number) {
  if (!ts) return '-'
  return new Date(ts).toLocaleTimeString('zh-CN')
}

function selectDevice(deviceId: string) {
  selectedDeviceId.value = deviceId
  const dev = devices.value.find((d) => d.device_id === deviceId)
  if (dev) {
    selectedSessionId.value = dev.active_session_id || dev.sessions[0]?.session_id || ''
  }
}

function applyDevices(list: RemoteDeviceSnapshot[]) {
  devices.value = list
  if (!selectedDeviceId.value && list.length > 0) {
    selectDevice(list[0].device_id)
  } else if (activeDevice.value && !selectedSessionId.value) {
    selectedSessionId.value =
      activeDevice.value.active_session_id || activeDevice.value.sessions[0]?.session_id || ''
  }
}

function upsertSnapshot(snap: RemoteDeviceSnapshot) {
  const idx = devices.value.findIndex((d) => d.device_id === snap.device_id)
  if (idx >= 0) {
    devices.value[idx] = { ...devices.value[idx], ...snap, online: true }
  } else {
    devices.value.unshift({ ...snap, online: true })
  }
  if (!selectedDeviceId.value) {
    selectDevice(snap.device_id)
  }
}

function removeApprovalLocal(deviceId: string, requestId: string) {
  const dev = devices.value.find((d) => d.device_id === deviceId)
  if (!dev) return
  dev.pending_approvals = dev.pending_approvals.filter((p) => p.request_id !== requestId)
}

async function loadDevices() {
  loading.value = true
  errorMsg.value = ''
  try {
    const list = await agentRemoteAPI.listDevices()
    applyDevices(list)
  } catch (err: any) {
    errorMsg.value = err?.message || '加载设备列表失败'
  } finally {
    loading.value = false
  }
}

function connectWS() {
  const token = window.localStorage.getItem('auth_token')
  if (!token) return
  try {
    ws = new WebSocket(agentRemoteAPI.buildWebSocketUrl(token))
    ws.onopen = () => {
      wsConnected.value = true
    }
    ws.onmessage = (ev) => {
      try {
        const msg = JSON.parse(ev.data)
        if (msg.type === 'initial_devices' && Array.isArray(msg.devices)) {
          applyDevices(msg.devices)
        } else if (msg.type === 'snapshot_update' && msg.snapshot) {
          upsertSnapshot(msg.snapshot)
        } else if (msg.type === 'ui_resolved' && msg.device_id && msg.request_id) {
          removeApprovalLocal(msg.device_id, msg.request_id)
          if (msg.resolved_by === 'pc') {
            notice.value = '该审批已在电脑端处理完成，已自动收起'
            window.setTimeout(() => {
              notice.value = ''
            }, 3000)
          }
        }
      } catch {
        // ignore malformed frame
      }
    }
    ws.onclose = () => {
      wsConnected.value = false
      ws = null
      reconnectTimer = window.setTimeout(() => connectWS(), 5000)
    }
    ws.onerror = () => {
      wsConnected.value = false
    }
  } catch {
    wsConnected.value = false
  }
}

async function resolveApproval(
  req: RemotePendingApproval,
  reply: { confirmed?: boolean; value?: string; cancelled?: boolean }
) {
  if (!activeDevice.value) return
  resolvingId.value = req.request_id
  errorMsg.value = ''
  notice.value = ''
  try {
    await agentRemoteAPI.dispatchCommand({
      device_id: activeDevice.value.device_id,
      session_id: req.session_id,
      type: 'resolve_ui',
      request_id: req.request_id,
      ...reply
    })
    removeApprovalLocal(activeDevice.value.device_id, req.request_id)
    notice.value = '已提交响应给电脑端，任务将继续执行'
  } catch (err: any) {
    errorMsg.value = err?.response?.data?.message || err?.message || '该审批可能已在电脑端处理'
    void loadDevices()
  } finally {
    resolvingId.value = null
  }
}

async function sendPrompt() {
  if (!activeDevice.value || !promptText.value.trim()) return
  sendingCmd.value = true
  errorMsg.value = ''
  notice.value = ''
  try {
    await agentRemoteAPI.dispatchCommand({
      device_id: activeDevice.value.device_id,
      session_id: activeSession.value?.session_id,
      type: 'prompt',
      text: promptText.value.trim(),
      mode: activeSession.value?.status === 'running' ? promptMode.value : 'queue'
    })
    promptText.value = ''
    notice.value = '指令已发送给电脑端'
  } catch (err: any) {
    errorMsg.value = err?.response?.data?.message || err?.message || '发送失败'
  } finally {
    sendingCmd.value = false
  }
}

async function sendAbort() {
  if (!activeDevice.value) return
  sendingCmd.value = true
  try {
    await agentRemoteAPI.dispatchCommand({
      device_id: activeDevice.value.device_id,
      session_id: activeSession.value?.session_id,
      type: 'abort'
    })
    notice.value = '已向电脑端发送停止任务信号'
  } catch (err: any) {
    errorMsg.value = err?.response?.data?.message || err?.message || '停止失败'
  } finally {
    sendingCmd.value = false
  }
}

onMounted(() => {
  void loadDevices()
  connectWS()
  pollTimer = window.setInterval(() => {
    if (!wsConnected.value) {
      void loadDevices()
    }
  }, 5000)
})

onUnmounted(() => {
  if (reconnectTimer !== null) window.clearTimeout(reconnectTimer)
  if (pollTimer !== null) window.clearInterval(pollTimer)
  if (ws) {
    ws.onclose = null
    ws.close()
  }
})
</script>
