<template>
  <AppLayout>
    <div class="mx-auto max-w-7xl space-y-4 pb-10">
      <!-- Top Command Header -->
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div class="flex items-center gap-2.5">
            <h1 class="text-xl font-bold tracking-tight text-gray-900 dark:text-white sm:text-2xl">
              Loomex Agent 在线控制台
            </h1>
            <span
              class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium"
              :class="
                wsConnected
                  ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                  : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-300'
              "
            >
              <span
                class="h-2 w-2 rounded-full"
                :class="wsConnected ? 'animate-pulse bg-emerald-500' : 'bg-gray-400'"
              />
              {{ wsConnected ? '实时同步中' : '轮询同步中' }}
            </span>
          </div>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            实时同步你电脑端添加的工作目录、各项目下的会话与自动化任务，支持远程审批、追问与一键触发任务
          </p>
        </div>

        <div class="flex items-center gap-2">
          <span v-if="activeDevice" class="hidden text-xs text-gray-400 sm:inline">
            最近同步：{{ formatTime(activeDevice.updated_at) }}
          </span>
          <button
            type="button"
            class="btn btn-secondary inline-flex items-center gap-1.5 text-xs"
            :disabled="loading"
            @click="loadDevices"
          >
            <svg
              class="h-3.5 w-3.5"
              :class="loading ? 'animate-spin' : ''"
              fill="none"
              stroke="currentColor"
              viewBox="0 0 24 24"
            >
              <path
                stroke-linecap="round"
                stroke-linejoin="round"
                stroke-width="2"
                d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15"
              />
            </svg>
            <span>刷新状态</span>
          </button>
        </div>
      </div>

      <!-- Toast Notices -->
      <div
        v-if="notice"
        class="rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-4 py-2.5 text-xs font-medium text-emerald-700 dark:text-emerald-300"
      >
        {{ notice }}
      </div>
      <div
        v-if="errorMsg"
        class="rounded-xl border border-red-500/30 bg-red-500/10 px-4 py-2.5 text-xs font-medium text-red-700 dark:text-red-300"
      >
        {{ errorMsg }}
      </div>

      <!-- Devices Strip -->
      <section class="card p-4">
        <div class="mb-2.5 flex items-center justify-between">
          <div class="flex items-center gap-2">
            <span class="text-xs font-semibold text-gray-700 dark:text-gray-200">
              我的电脑设备 ({{ devices.length }})
            </span>
          </div>
          <span class="text-[11px] text-gray-400">
            登录桌面端 Loomex Agent 后自动上报工作目录、会话与定时任务
          </span>
        </div>

        <div v-if="devices.length === 0" class="rounded-xl border border-dashed border-gray-200 py-10 text-center dark:border-dark-600">
          <p class="text-sm font-medium text-gray-600 dark:text-gray-300">尚未检测到已登录的桌面端 Loomex Agent</p>
          <p class="mt-1 text-xs text-gray-400">在电脑上打开并登录 Loomex Agent 客户端后，这里会自动展示你的项目与任务</p>
        </div>

        <div v-else class="flex gap-3 overflow-x-auto pb-1">
          <button
            v-for="dev in devices"
            :key="dev.device_id"
            type="button"
            class="min-w-[240px] shrink-0 rounded-xl border p-3 text-left transition-all"
            :class="
              activeDevice?.device_id === dev.device_id
                ? 'border-primary-500 bg-primary-50/60 shadow-sm dark:border-primary-400 dark:bg-primary-900/20'
                : 'border-gray-200 bg-white hover:border-gray-300 dark:border-dark-600 dark:bg-dark-800/60 dark:hover:border-dark-500'
            "
            @click="selectDevice(dev.device_id)"
          >
            <div class="flex items-center justify-between gap-2">
              <div class="flex min-w-0 items-center gap-2">
                <span
                  class="h-2.5 w-2.5 shrink-0 rounded-full"
                  :class="dev.online ? 'bg-emerald-500 shadow-[0_0_0_3px_rgba(16,185,129,0.2)]' : 'bg-gray-400'"
                />
                <span class="truncate text-sm font-semibold text-gray-900 dark:text-white">
                  {{ dev.device_name || '未命名电脑' }}
                </span>
              </div>
              <span
                v-if="dev.pending_approvals?.length"
                class="shrink-0 rounded-full bg-amber-500 px-2 py-0.5 text-[10px] font-bold text-white"
              >
                待审批 {{ dev.pending_approvals.length }}
              </span>
            </div>
            <div class="mt-1.5 flex items-center justify-between text-[11px] text-gray-500 dark:text-gray-400">
              <span>{{ dev.os || '-' }} / {{ dev.arch || '-' }}</span>
              <span v-if="dev.app_version" class="font-mono text-[10px]">v{{ dev.app_version }}</span>
            </div>
            <div class="mt-2 flex flex-wrap items-center gap-1.5 text-[10.5px]">
              <span class="rounded-md bg-gray-100 px-1.5 py-0.5 font-medium text-gray-700 dark:bg-dark-700 dark:text-gray-300">
                {{ getDeviceProjects(dev).length }} 项目
              </span>
              <span class="rounded-md bg-sky-50 px-1.5 py-0.5 font-medium text-sky-700 dark:bg-sky-900/30 dark:text-sky-300">
                {{ dev.sessions?.length || 0 }} 会话
              </span>
              <span class="rounded-md bg-violet-50 px-1.5 py-0.5 font-medium text-violet-700 dark:bg-violet-900/30 dark:text-violet-300">
                {{ dev.tasks?.length || 0 }} 任务
              </span>
            </div>
          </button>
        </div>
      </section>

      <!-- Overview KPI Cards for Active Device -->
      <section v-if="activeDevice" class="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <div class="card flex items-center justify-between p-3.5">
          <div>
            <div class="text-[11px] font-medium text-gray-500 dark:text-gray-400">已添加工作目录</div>
            <div class="mt-1 text-xl font-bold text-gray-900 dark:text-white">
              {{ deviceProjects.length }}
            </div>
          </div>
          <div class="flex h-10 w-10 items-center justify-center rounded-xl bg-amber-100 text-amber-600 dark:bg-amber-900/30 dark:text-amber-400">
            <svg class="h-5 w-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M3 7a2 2 0 012-2h4l2 2h8a2 2 0 012 2v8a2 2 0 01-2 2H5a2 2 0 01-2-2V7z" />
            </svg>
          </div>
        </div>

        <div class="card flex items-center justify-between p-3.5">
          <div>
            <div class="text-[11px] font-medium text-gray-500 dark:text-gray-400">同步会话</div>
            <div class="mt-1 flex items-baseline gap-2">
              <span class="text-xl font-bold text-gray-900 dark:text-white">{{ activeDevice.sessions.length }}</span>
              <span v-if="totalRunningSessions > 0" class="text-[11px] font-medium text-sky-600 dark:text-sky-400">
                {{ totalRunningSessions }} 运行中
              </span>
            </div>
          </div>
          <div class="flex h-10 w-10 items-center justify-center rounded-xl bg-sky-100 text-sky-600 dark:bg-sky-900/30 dark:text-sky-400">
            <svg class="h-5 w-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M8 10h.01M12 10h.01M16 10h.01M9 16H5a2 2 0 01-2-2V6a2 2 0 012-2h14a2 2 0 012 2v8a2 2 0 01-2 2h-5l-5 5v-5z" />
            </svg>
          </div>
        </div>

        <div class="card flex items-center justify-between p-3.5">
          <div>
            <div class="text-[11px] font-medium text-gray-500 dark:text-gray-400">自动化任务</div>
            <div class="mt-1 flex items-baseline gap-2">
              <span class="text-xl font-bold text-gray-900 dark:text-white">{{ deviceTasks.length }}</span>
              <span class="text-[11px] font-medium text-emerald-600 dark:text-emerald-400">
                {{ enabledTaskCount }} 已启用
              </span>
            </div>
          </div>
          <div class="flex h-10 w-10 items-center justify-center rounded-xl bg-violet-100 text-violet-600 dark:bg-violet-900/30 dark:text-violet-400">
            <svg class="h-5 w-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 8v4l3 3m6-3a9 9 0 11-18 0 9 9 0 0118 0z" />
            </svg>
          </div>
        </div>

        <div class="card flex items-center justify-between p-3.5">
          <div>
            <div class="text-[11px] font-medium text-gray-500 dark:text-gray-400">待远程审批</div>
            <div class="mt-1 flex items-baseline gap-2">
              <span
                class="text-xl font-bold"
                :class="activeDevice.pending_approvals.length > 0 ? 'text-amber-600 dark:text-amber-400' : 'text-gray-900 dark:text-white'"
              >
                {{ activeDevice.pending_approvals.length }}
              </span>
              <span class="text-[11px] text-gray-400">
                {{ activeDevice.online ? '设备在线' : '设备离线' }}
              </span>
            </div>
          </div>
          <div
            class="flex h-10 w-10 items-center justify-center rounded-xl"
            :class="
              activeDevice.pending_approvals.length > 0
                ? 'bg-amber-100 text-amber-600 dark:bg-amber-900/30 dark:text-amber-400'
                : 'bg-emerald-100 text-emerald-600 dark:bg-emerald-900/30 dark:text-emerald-400'
            "
          >
            <svg class="h-5 w-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 12l2 2 4-4m5.618-4.016A11.955 11.955 0 0112 2.944a11.955 11.955 0 01-8.618 3.04A12.02 12.02 0 003 9c0 5.591 3.824 10.29 9 11.622 5.176-1.332 9-6.03 9-11.622 0-1.042-.133-2.052-.382-3.016z" />
            </svg>
          </div>
        </div>
      </section>

      <!-- High-Priority Pending Approvals Banner -->
      <section v-if="activeDevice && activeDevice.pending_approvals.length > 0" class="space-y-2.5">
        <div
          v-for="req in activeDevice.pending_approvals"
          :key="req.request_id"
          class="rounded-2xl border-2 border-amber-400 bg-amber-50/90 p-4 shadow-sm dark:border-amber-500/70 dark:bg-amber-950/35"
        >
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-2">
              <span class="rounded-full bg-amber-500 px-2.5 py-0.5 text-[10.5px] font-bold text-white">
                等待你的远程确认
              </span>
              <span class="text-sm font-semibold text-gray-900 dark:text-white">{{ req.title }}</span>
            </div>
            <span class="text-[11px] text-gray-500 dark:text-gray-400">单端确认后另一端自动收起</span>
          </div>

          <pre
            v-if="req.message"
            class="mt-2 max-h-40 overflow-auto whitespace-pre-wrap break-words rounded-xl bg-white/85 p-3 font-mono text-xs text-gray-800 dark:bg-dark-800 dark:text-gray-200"
          >{{ req.message }}</pre>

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

      <!-- Main 3-Column IDE-Style Remote Workbench -->
      <div
        v-if="activeDevice"
        class="grid gap-4 lg:grid-cols-[270px_1fr] xl:grid-cols-[270px_290px_1fr]"
      >
        <!-- Column 1: Projects / Working Directories -->
        <aside class="card flex max-h-[680px] flex-col overflow-hidden">
          <div class="border-b border-gray-100 p-3 dark:border-dark-700">
            <div class="flex items-center justify-between">
              <span class="text-xs font-semibold text-gray-800 dark:text-gray-100">
                工作目录 / 项目 ({{ deviceProjects.length }})
              </span>
            </div>
            <input
              v-model="projectSearch"
              type="text"
              class="input mt-2 w-full py-1.5 text-xs"
              placeholder="搜索项目名称或路径..."
            />
          </div>

          <div class="flex-1 space-y-1.5 overflow-y-auto p-2.5">
            <!-- All Projects Summary Item -->
            <button
              type="button"
              class="w-full rounded-xl border p-2.5 text-left transition-all"
              :class="
                selectedProjectPath === ALL_PROJECTS_KEY
                  ? 'border-primary-500 bg-primary-50/70 shadow-xs dark:border-primary-400 dark:bg-primary-900/25'
                  : 'border-transparent bg-gray-50/80 hover:bg-gray-100 dark:bg-dark-700/50 dark:hover:bg-dark-700'
              "
              @click="selectProject(ALL_PROJECTS_KEY)"
            >
              <div class="flex items-center justify-between gap-2">
                <div class="flex items-center gap-2">
                  <span class="flex h-6 w-6 items-center justify-center rounded-lg bg-primary-100 text-primary-600 dark:bg-primary-900/40 dark:text-primary-300">
                    <svg class="h-3.5 w-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                      <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 6a2 2 0 012-2h2a2 2 0 012 2v2a2 2 0 01-2 2H6a2 2 0 01-2-2V6zm10 0a2 2 0 012-2h2a2 2 0 012 2v2a2 2 0 01-2 2h-2a2 2 0 01-2-2V6zM4 16a2 2 0 012-2h2a2 2 0 012 2v2a2 2 0 01-2 2H6a2 2 0 01-2-2v-2zm10 0a2 2 0 012-2h2a2 2 0 012 2v2a2 2 0 01-2 2h-2a2 2 0 01-2-2v-2z" />
                    </svg>
                  </span>
                  <span class="text-xs font-semibold text-gray-900 dark:text-white">全部项目</span>
                </div>
              </div>
              <div class="mt-2 flex flex-wrap items-center gap-1.5 text-[10.5px]">
                <span class="rounded-md bg-white px-1.5 py-0.5 font-medium text-sky-700 ring-1 ring-inset ring-sky-200 dark:bg-dark-800 dark:text-sky-300 dark:ring-sky-800">
                  {{ activeDevice.sessions.length }} 个会话
                </span>
                <span class="rounded-md bg-white px-1.5 py-0.5 font-medium text-violet-700 ring-1 ring-inset ring-violet-200 dark:bg-dark-800 dark:text-violet-300">
                  {{ deviceTasks.length }} 个任务
                </span>
              </div>
            </button>

            <div
              v-if="filteredProjects.length === 0"
              class="py-8 text-center text-xs text-gray-400"
            >
              暂无匹配的项目目录
            </div>

            <!-- Individual Project Cards -->
            <button
              v-for="proj in filteredProjects"
              :key="proj.path"
              type="button"
              class="w-full rounded-xl border p-2.5 text-left transition-all"
              :class="
                selectedProjectPath === proj.path
                  ? 'border-primary-500 bg-primary-50/70 shadow-xs dark:border-primary-400 dark:bg-primary-900/25'
                  : 'border-gray-100 bg-white hover:border-gray-200 hover:bg-gray-50 dark:border-dark-700 dark:bg-dark-800/50 dark:hover:border-dark-600 dark:hover:bg-dark-700/70'
              "
              @click="selectProject(proj.path)"
            >
              <div class="flex items-start justify-between gap-2">
                <div class="flex min-w-0 items-center gap-2">
                  <span
                    class="flex h-6 w-6 shrink-0 items-center justify-center rounded-lg"
                    :class="
                      proj.is_default
                        ? 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-300'
                        : 'bg-amber-100/80 text-amber-600 dark:bg-amber-900/30 dark:text-amber-400'
                    "
                  >
                    <svg class="h-3.5 w-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                      <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M3 7a2 2 0 012-2h4l2 2h8a2 2 0 012 2v8a2 2 0 01-2 2H5a2 2 0 01-2-2V7z" />
                    </svg>
                  </span>
                  <div class="min-w-0">
                    <div class="flex items-center gap-1">
                      <span class="truncate text-xs font-semibold text-gray-900 dark:text-white">
                        {{ proj.name }}
                      </span>
                      <span
                        v-if="proj.pinned"
                        class="shrink-0 rounded bg-amber-100 px-1 py-px text-[9.5px] font-medium text-amber-700 dark:bg-amber-900/40 dark:text-amber-300"
                      >
                        置顶
                      </span>
                    </div>
                    <div
                      v-if="!proj.is_default && proj.path !== '__default__'"
                      class="truncate font-mono text-[10px] text-gray-400"
                      :title="proj.path"
                    >
                      {{ shortenPath(proj.path) }}
                    </div>
                  </div>
                </div>
                <span
                  v-if="proj.running_session_count > 0"
                  class="mt-0.5 flex h-2 w-2 shrink-0 rounded-full bg-sky-500 animate-ping"
                  title="有会话正在运行"
                />
              </div>

              <div class="mt-2 flex flex-wrap items-center gap-1.5 text-[10.5px]">
                <span
                  class="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 font-medium"
                  :class="
                    proj.running_session_count > 0
                      ? 'bg-sky-100 text-sky-700 dark:bg-sky-900/40 dark:text-sky-300'
                      : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
                  "
                >
                  <span>{{ proj.session_count }} 会话</span>
                  <span v-if="proj.running_session_count > 0" class="text-[9.5px]">
                    ({{ proj.running_session_count }} 运行)
                  </span>
                </span>
                <span
                  class="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 font-medium"
                  :class="
                    proj.enabled_task_count > 0
                      ? 'bg-violet-100 text-violet-700 dark:bg-violet-900/40 dark:text-violet-300'
                      : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
                  "
                >
                  <span>{{ proj.task_count }} 任务</span>
                </span>
              </div>
            </button>
          </div>
        </aside>

        <!-- Column 2: Selected Project's Sessions & Tasks -->
        <aside class="card flex max-h-[680px] flex-col overflow-hidden">
          <div class="border-b border-gray-100 p-3 dark:border-dark-700">
            <div class="flex items-center justify-between gap-2">
              <div class="min-w-0">
                <div class="truncate text-xs font-semibold text-gray-900 dark:text-white">
                  {{ selectedProjectObj ? selectedProjectObj.name : '全部项目' }}
                </div>
                <div
                  v-if="selectedProjectObj && !selectedProjectObj.is_default"
                  class="truncate font-mono text-[10px] text-gray-400"
                  :title="selectedProjectObj.path"
                >
                  {{ selectedProjectObj.path }}
                </div>
              </div>
              <button
                v-if="activeDevice.online"
                type="button"
                class="shrink-0 rounded-lg border border-primary-500/30 bg-primary-50 px-2 py-1 text-[11px] font-medium text-primary-600 transition-colors hover:bg-primary-100 dark:bg-primary-900/30 dark:text-primary-300 dark:hover:bg-primary-900/50"
                :disabled="sendingCmd"
                title="在当前选中项目下新建对话"
                @click="createNewSessionInProject"
              >
                + 新会话
              </button>
            </div>

            <!-- Segmented Tabs: Sessions vs Tasks -->
            <div class="mt-2.5 grid grid-cols-2 gap-1 rounded-xl bg-gray-100 p-1 dark:bg-dark-700/70">
              <button
                type="button"
                class="flex items-center justify-center gap-1.5 rounded-lg py-1.5 text-xs font-medium transition-all"
                :class="
                  projectPaneTab === 'sessions'
                    ? 'bg-white text-gray-900 shadow-xs dark:bg-dark-800 dark:text-white'
                    : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'
                "
                @click="projectPaneTab = 'sessions'"
              >
                <span>会话</span>
                <span class="rounded-full bg-sky-500/15 px-1.5 py-px font-mono text-[10px] text-sky-600 dark:text-sky-300">
                  {{ projectSessions.length }}
                </span>
              </button>
              <button
                type="button"
                class="flex items-center justify-center gap-1.5 rounded-lg py-1.5 text-xs font-medium transition-all"
                :class="
                  projectPaneTab === 'tasks'
                    ? 'bg-white text-gray-900 shadow-xs dark:bg-dark-800 dark:text-white'
                    : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'
                "
                @click="projectPaneTab = 'tasks'"
              >
                <span>任务</span>
                <span class="rounded-full bg-violet-500/15 px-1.5 py-px font-mono text-[10px] text-violet-600 dark:text-violet-300">
                  {{ projectTasks.length }}
                </span>
              </button>
            </div>
          </div>

          <!-- Sessions List -->
          <div v-if="projectPaneTab === 'sessions'" class="flex-1 space-y-1.5 overflow-y-auto p-2.5">
            <div v-if="projectSessions.length === 0" class="py-10 text-center text-xs text-gray-400">
              该项目下暂无会话
            </div>
            <button
              v-for="sess in projectSessions"
              :key="sess.session_id"
              type="button"
              class="w-full rounded-xl border p-2.5 text-left transition-all"
              :class="
                activeSession?.session_id === sess.session_id
                  ? 'border-primary-500 bg-primary-50/60 shadow-xs dark:border-primary-400 dark:bg-primary-900/20'
                  : 'border-transparent bg-gray-50/80 hover:bg-gray-100 dark:bg-dark-700/50 dark:hover:bg-dark-700'
              "
              @click="selectedSessionId = sess.session_id"
            >
              <div class="flex items-center justify-between gap-1.5">
                <span class="truncate text-xs font-semibold text-gray-900 dark:text-white">
                  {{ sess.title || '未命名对话' }}
                </span>
                <span
                  v-if="sess.status === 'running'"
                  class="shrink-0 rounded-full bg-sky-500/15 px-2 py-0.5 text-[10px] font-semibold text-sky-600 dark:text-sky-300"
                >
                  运行中
                </span>
                <span
                  v-else-if="sess.status === 'needs_approval'"
                  class="shrink-0 rounded-full bg-amber-500/15 px-2 py-0.5 text-[10px] font-semibold text-amber-600 dark:text-amber-300"
                >
                  待审批
                </span>
              </div>
              <div v-if="sess.active_turn_preview" class="mt-1 line-clamp-2 text-[11px] leading-relaxed text-gray-500 dark:text-gray-400">
                {{ sess.active_turn_preview }}
              </div>
              <div class="mt-1.5 flex items-center justify-between text-[10px] text-gray-400">
                <span v-if="selectedProjectPath === ALL_PROJECTS_KEY" class="max-w-[140px] truncate font-mono">
                  {{ projectLabelForDir(sess.workspace_dir) }}
                </span>
                <span v-else>{{ (sess.turns?.length || 0) }} 条消息</span>
                <span>{{ formatTime(sess.updated_at) }}</span>
              </div>
            </button>
          </div>

          <!-- Tasks List -->
          <div v-else class="flex-1 space-y-2 overflow-y-auto p-2.5">
            <div v-if="projectTasks.length === 0" class="py-10 text-center text-xs text-gray-400">
              该项目下暂无自动化任务
            </div>
            <div
              v-for="task in projectTasks"
              :key="task.id"
              class="rounded-xl border border-gray-200 bg-white p-3 dark:border-dark-600 dark:bg-dark-800/70"
            >
              <div class="flex items-start justify-between gap-2">
                <div class="min-w-0">
                  <div class="flex items-center gap-1.5">
                    <span
                      class="h-2 w-2 shrink-0 rounded-full"
                      :class="task.enabled ? 'bg-emerald-500' : 'bg-gray-300 dark:bg-gray-600'"
                    />
                    <span class="truncate text-xs font-semibold text-gray-900 dark:text-white">
                      {{ task.name }}
                    </span>
                  </div>
                  <div class="mt-1 flex flex-wrap items-center gap-1 text-[10px]">
                    <span class="rounded bg-gray-100 px-1.5 py-0.5 text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                      {{ formatSchedule(task) }}
                    </span>
                    <span
                      v-if="task.read_only"
                      class="rounded bg-sky-50 px-1.5 py-0.5 text-sky-600 dark:bg-sky-900/30 dark:text-sky-300"
                    >
                      只读
                    </span>
                    <span
                      v-if="task.last_status"
                      class="rounded px-1.5 py-0.5 font-medium"
                      :class="taskStatusClass(task.last_status)"
                    >
                      {{ taskStatusLabel(task.last_status) }}
                    </span>
                  </div>
                </div>

                <button
                  v-if="activeDevice.online"
                  type="button"
                  class="shrink-0 rounded-lg border border-primary-500/30 bg-primary-50 px-2 py-1 text-[10.5px] font-medium text-primary-600 transition-colors hover:bg-primary-100 disabled:opacity-45 dark:bg-primary-900/30 dark:text-primary-300"
                  :disabled="runningTaskId === task.id"
                  @click="triggerRemoteTask(task.id, task.name)"
                >
                  {{ runningTaskId === task.id ? '触发中' : '立即执行' }}
                </button>
              </div>

              <p v-if="task.prompt" class="mt-2 line-clamp-2 text-[11px] leading-relaxed text-gray-500 dark:text-gray-400">
                {{ task.prompt }}
              </p>

              <div class="mt-2 flex items-center justify-between text-[10px] text-gray-400">
                <span v-if="selectedProjectPath === ALL_PROJECTS_KEY" class="max-w-[140px] truncate font-mono">
                  {{ projectLabelForDir(task.workspace_dir) }}
                </span>
                <span v-else>{{ task.enabled ? '已启用' : '已暂停' }}</span>
                <span v-if="task.last_run_at">上次：{{ formatTime(task.last_run_at) }}</span>
              </div>
            </div>
          </div>
        </aside>

        <!-- Column 3: Live Chat Echo & Remote Composer -->
        <section class="card flex h-[680px] flex-col overflow-hidden lg:col-span-2 xl:col-span-1">
          <!-- Session Top Bar -->
          <div class="flex items-center justify-between gap-3 border-b border-gray-100 px-4 py-3 dark:border-dark-700">
            <div class="min-w-0">
              <div class="flex items-center gap-2">
                <span class="truncate text-sm font-semibold text-gray-900 dark:text-white">
                  {{ activeSession?.title || (selectedProjectObj ? `${selectedProjectObj.name} · 新对话` : '请选择一个会话') }}
                </span>
                <span
                  v-if="activeSession?.status === 'running'"
                  class="shrink-0 rounded-full bg-sky-500/15 px-2 py-0.5 text-[10.5px] font-semibold text-sky-600 dark:text-sky-300"
                >
                  执行中
                </span>
                <span
                  v-else-if="activeSession?.status === 'needs_approval'"
                  class="shrink-0 rounded-full bg-amber-500/15 px-2 py-0.5 text-[10.5px] font-semibold text-amber-600 dark:text-amber-300"
                >
                  等待审批
                </span>
              </div>
              <div
                v-if="activeSession?.workspace_dir || (selectedProjectObj && !selectedProjectObj.is_default)"
                class="mt-0.5 truncate font-mono text-[11px] text-gray-400"
              >
                {{ activeSession?.workspace_dir || selectedProjectObj?.path }}
              </div>
            </div>

            <button
              v-if="activeSession && (activeSession.status === 'running' || activeSession.status === 'needs_approval')"
              type="button"
              class="btn btn-secondary shrink-0 text-xs text-red-600 dark:text-red-400"
              :disabled="sendingCmd"
              @click="sendAbort"
            >
              停止任务
            </button>
          </div>

          <!-- Transcript Area -->
          <div class="flex-1 space-y-4 overflow-y-auto bg-gray-50/40 p-4 dark:bg-dark-900/20">
            <div
              v-if="!activeSession || !activeSession.turns?.length"
              class="flex h-full flex-col items-center justify-center text-center"
            >
              <div class="flex h-12 w-12 items-center justify-center rounded-2xl bg-primary-100/80 text-primary-600 dark:bg-primary-900/30 dark:text-primary-300">
                <svg class="h-6 w-6" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8" d="M8 12h.01M12 12h.01M16 12h.01M21 12c0 4.418-4.03 8-9 8a9.863 9.863 0 01-4.255-.949L3 20l1.395-3.72C3.512 15.042 3 13.574 3 12c0-4.418 4.03-8 9-8s9 3.582 9 8z" />
                </svg>
              </div>
              <p class="mt-3 text-sm font-medium text-gray-700 dark:text-gray-200">
                {{ activeSession ? '该会话暂无消息记录' : '在左侧选择一个项目或会话' }}
              </p>
              <p class="mt-1 max-w-sm text-xs text-gray-400">
                你可以直接在下方发送指令，电脑端 Loomex Agent 会立即接管并在对应工作目录中执行
              </p>
            </div>

            <div
              v-for="turn in activeSession?.turns || []"
              :key="turn.id"
              class="space-y-1.5"
              :class="turn.role === 'user' ? 'flex flex-col items-end' : ''"
            >
              <div class="flex items-center gap-2 text-[10.5px] text-gray-400">
                <span class="font-medium text-gray-600 dark:text-gray-300">
                  {{ turn.role === 'user' ? '你' : 'Loomex Agent' }}
                </span>
                <span>{{ formatTime(turn.created_at) }}</span>
              </div>

              <div
                v-if="turn.role === 'user'"
                class="max-w-[85%] whitespace-pre-wrap break-words rounded-2xl rounded-tr-sm bg-primary-600 px-3.5 py-2.5 text-xs leading-relaxed text-white shadow-xs"
              >
                {{ turn.content }}
              </div>

              <div v-else class="w-full space-y-2">
                <details
                  v-if="turn.process_items && turn.process_items.length > 0"
                  class="rounded-xl border border-gray-200 bg-white/90 px-3 py-2 text-xs dark:border-dark-600 dark:bg-dark-800/70"
                >
                  <summary class="cursor-pointer select-none font-medium text-gray-500 dark:text-gray-300">
                    {{ turn.status === 'streaming' ? '正在执行步骤' : '思考与工具执行过程' }}（{{ turn.process_items.length }} 步）
                  </summary>
                  <div class="mt-2 space-y-1.5 border-t border-gray-100 pt-2 dark:border-dark-700">
                    <div
                      v-for="(p, idx) in turn.process_items"
                      :key="idx"
                      class="rounded-lg bg-gray-50 p-2 font-mono text-[11px] dark:bg-dark-900/70"
                    >
                      <div class="flex items-center gap-1.5 font-semibold text-gray-700 dark:text-gray-200">
                        <span
                          class="rounded px-1.5 py-0.2 text-[9.5px]"
                          :class="
                            p.kind === 'tool'
                              ? 'bg-sky-100 text-sky-700 dark:bg-sky-900/40 dark:text-sky-300'
                              : p.kind === 'thinking'
                                ? 'bg-violet-100 text-violet-700 dark:bg-violet-900/40 dark:text-violet-300'
                                : 'bg-gray-200 text-gray-700 dark:bg-dark-700 dark:text-gray-300'
                          "
                        >
                          {{ p.kind === 'tool' ? '工具' : p.kind === 'thinking' ? '思考' : '说明' }}
                        </span>
                        <span class="truncate">{{ p.title }}</span>
                      </div>
                      <div v-if="p.detail" class="mt-1 line-clamp-4 whitespace-pre-wrap text-gray-500 dark:text-gray-400">
                        {{ p.detail }}
                      </div>
                    </div>
                  </div>
                </details>

                <div
                  class="break-words rounded-2xl rounded-tl-sm border border-gray-200 bg-white px-4 py-3 text-xs leading-relaxed text-gray-800 shadow-xs dark:border-dark-600 dark:bg-dark-800 dark:text-gray-100"
                >
                  <RemoteMarkdownMessage
                    v-if="turn.content"
                    :content="turn.content"
                    :preview-assets="turn.preview_assets"
                    :device-online="activeDevice.online"
                    :workspace-dir="activeSession?.workspace_dir || selectedProjectObj?.path"
                    @fetch-asset="handleFetchPreviewAsset"
                    @open-lightbox="openLightbox"
                  />
                  <span v-else-if="turn.status === 'streaming'" class="inline-flex items-center gap-2 text-primary-600 dark:text-primary-400">
                    <span class="h-2 w-2 animate-ping rounded-full bg-primary-500" />
                    <span>电脑端正在思考与执行中…</span>
                  </span>
                  <span v-else-if="turn.error" class="text-red-500">{{ turn.error }}</span>
                </div>
              </div>
            </div>
          </div>

          <!-- Remote Composer -->
          <form class="space-y-2 border-t border-gray-100 bg-white p-3 dark:border-dark-700 dark:bg-dark-800" @submit.prevent="sendPrompt">
            <!-- Remote Group / Model / Thinking Bar -->
            <div
              v-if="(activeDevice.available_groups?.length || 0) > 0 || (activeDevice.available_models?.length || 0) > 0"
              class="flex flex-wrap items-center gap-1.5 text-[11px]"
            >
              <select
                v-if="(activeDevice.available_groups?.length || 0) > 0"
                :value="activeDevice.active_group_id || ''"
                :disabled="!activeDevice.online || switchingModel"
                aria-label="选择分组"
                class="input max-w-[175px] truncate py-1 pr-6 text-[11px]"
                @change="handleSelectGroup(($event.target as HTMLSelectElement).value)"
              >
                <option value="" disabled>选择分组</option>
                <option
                  v-for="g in activeDevice.available_groups"
                  :key="g.id"
                  :value="g.id"
                >
                  {{ g.name }}{{ g.rate_multiplier ? ` (${g.rate_multiplier}x)` : '' }}
                </option>
              </select>

              <select
                v-if="(activeDevice.available_models?.length || 0) > 0"
                :value="activeDevice.active_model_id || ''"
                :disabled="!activeDevice.online || switchingModel"
                aria-label="选择模型"
                class="input max-w-[215px] truncate py-1 pr-6 font-mono text-[11px]"
                @change="handleSelectModel(($event.target as HTMLSelectElement).value)"
              >
                <option value="" disabled>选择模型</option>
                <option
                  v-for="m in activeDevice.available_models"
                  :key="m"
                  :value="m"
                >
                  {{ m }}
                </option>
              </select>

              <select
                v-if="(activeDevice.available_thinking_levels?.length || 0) > 0"
                :value="activeDevice.active_thinking_level || ''"
                :disabled="!activeDevice.online || switchingModel"
                aria-label="思考等级"
                class="input max-w-[115px] py-1 pr-6 text-[11px]"
                @change="handleSelectThinking(($event.target as HTMLSelectElement).value)"
              >
                <option
                  v-for="lv in activeDevice.available_thinking_levels"
                  :key="lv"
                  :value="lv"
                >
                  思考: {{ lv }}
                </option>
              </select>

              <span v-if="switchingModel" class="text-[10.5px] text-primary-500">
                切换中…
              </span>
            </div>

            <div class="flex items-end gap-2">
              <textarea
                v-model="promptText"
                rows="2"
                :disabled="!activeDevice.online || sendingCmd"
                class="input min-w-0 flex-1 resize-none text-xs"
                :placeholder="
                  activeDevice.online
                    ? '给电脑端发送指令或追问（⌘/Ctrl + Enter 发送）…'
                    : '该电脑当前离线，上线后可远程发送指令'
                "
                @keydown="handleComposerKeydown"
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

    <!-- Image Preview Lightbox -->
    <div
      v-if="lightboxItem"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-xs"
      @click.self="lightboxItem = null"
    >
      <div class="relative flex max-h-[90vh] max-w-[92vw] flex-col overflow-hidden rounded-2xl border border-white/15 bg-dark-900 shadow-2xl">
        <div class="flex items-center justify-between gap-3 border-b border-white/10 px-4 py-2.5 text-xs text-white">
          <span class="truncate font-mono">{{ lightboxItem.filename }}</span>
          <div class="flex items-center gap-2">
            <a
              :href="lightboxItem.url"
              :download="lightboxItem.filename"
              class="rounded-lg bg-white/10 px-2.5 py-1 text-[11px] font-medium text-white hover:bg-white/20"
            >
              下载原图
            </a>
            <button
              type="button"
              class="rounded-lg bg-white/10 px-2.5 py-1 text-[11px] font-medium text-white hover:bg-white/20"
              @click="lightboxItem = null"
            >
              关闭
            </button>
          </div>
        </div>
        <div class="flex items-center justify-center overflow-auto bg-black/40 p-3">
          <img
            :src="lightboxItem.url"
            :alt="lightboxItem.filename"
            class="max-h-[78vh] max-w-[88vw] rounded-lg object-contain"
          />
        </div>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import RemoteMarkdownMessage from '@/components/agent/RemoteMarkdownMessage.vue'
import {
  agentRemoteAPI,
  type RemoteDeviceSnapshot,
  type RemotePendingApproval,
  type RemoteProjectSnapshot,
  type RemoteTaskSnapshot
} from '@/api/agentRemote'

const ALL_PROJECTS_KEY = '__all__'

const devices = ref<RemoteDeviceSnapshot[]>([])
const selectedDeviceId = ref<string>('')
const selectedProjectPath = ref<string>(ALL_PROJECTS_KEY)
const selectedSessionId = ref<string>('')
const projectPaneTab = ref<'sessions' | 'tasks'>('sessions')
const projectSearch = ref('')

const loading = ref(false)
const wsConnected = ref(false)
const notice = ref('')
const errorMsg = ref('')
const promptText = ref('')
const promptMode = ref<'queue' | 'steer'>('queue')
const sendingCmd = ref(false)
const switchingModel = ref(false)
const runningTaskId = ref<string | null>(null)
const resolvingId = ref<string | null>(null)
const approvalInputs = reactive<Record<string, string>>({})
const lightboxItem = ref<{ url: string; filename: string; mimeType?: string } | null>(null)

let ws: WebSocket | null = null
let reconnectTimer: number | null = null
let pollTimer: number | null = null

const activeDevice = computed(
  () => devices.value.find((d) => d.device_id === selectedDeviceId.value) || devices.value[0] || null
)

function getDeviceProjects(dev: RemoteDeviceSnapshot | null): RemoteProjectSnapshot[] {
  if (!dev) return []
  if (Array.isArray(dev.projects) && dev.projects.length > 0) {
    return dev.projects
  }
  // 兜底兼容：若老版本客户端尚未推送 projects，则按 sessions/tasks 的 workspace_dir 聚合
  const map = new Map<string, RemoteProjectSnapshot>()
  const ensure = (dir?: string) => {
    const key = (dir || '').trim() || '__default__'
    let item = map.get(key)
    if (!item) {
      const parts = key.split(/[\\/]/).filter(Boolean)
      const isDefault = key === '__default__' || (Boolean(dev.default_workspace_dir) && key === dev.default_workspace_dir)
      item = {
        path: key,
        name: isDefault ? '默认文件夹' : parts[parts.length - 1] || key,
        is_default: isDefault,
        session_count: 0,
        running_session_count: 0,
        task_count: 0,
        enabled_task_count: 0,
        last_activity_at: 0
      }
      map.set(key, item)
    }
    return item
  }
  for (const s of dev.sessions || []) {
    const p = ensure(s.workspace_dir)
    p.session_count += 1
    if (s.status === 'running' || s.status === 'needs_approval') {
      p.running_session_count += 1
    }
    p.last_activity_at = Math.max(p.last_activity_at || 0, s.updated_at || 0)
  }
  for (const t of dev.tasks || []) {
    const p = ensure(t.workspace_dir)
    p.task_count += 1
    if (t.enabled) p.enabled_task_count += 1
    p.last_activity_at = Math.max(p.last_activity_at || 0, t.last_run_at || 0)
  }
  return Array.from(map.values())
}

const deviceProjects = computed(() => getDeviceProjects(activeDevice.value))
const deviceTasks = computed(() => activeDevice.value?.tasks || [])

const filteredProjects = computed(() => {
  const q = projectSearch.value.trim().toLowerCase()
  if (!q) return deviceProjects.value
  return deviceProjects.value.filter(
    (p) => p.name.toLowerCase().includes(q) || p.path.toLowerCase().includes(q)
  )
})

const selectedProjectObj = computed(() => {
  if (selectedProjectPath.value === ALL_PROJECTS_KEY) return null
  return deviceProjects.value.find((p) => p.path === selectedProjectPath.value) || null
})

function matchesSelectedProject(workspaceDir?: string): boolean {
  if (selectedProjectPath.value === ALL_PROJECTS_KEY) return true
  const norm = (workspaceDir || '').trim() || '__default__'
  if (selectedProjectPath.value === '__default__') {
    return (
      norm === '__default__' ||
      (Boolean(activeDevice.value?.default_workspace_dir) &&
        norm === activeDevice.value?.default_workspace_dir)
    )
  }
  return norm === selectedProjectPath.value
}

const projectSessions = computed(() => {
  const dev = activeDevice.value
  if (!dev) return []
  return (dev.sessions || []).filter((s) => matchesSelectedProject(s.workspace_dir))
})

const projectTasks = computed(() => {
  return deviceTasks.value.filter((t) => matchesSelectedProject(t.workspace_dir))
})

const activeSession = computed(() => {
  const list = projectSessions.value
  if (list.length === 0) return null
  return (
    list.find((s) => s.session_id === selectedSessionId.value) ||
    list.find((s) => s.session_id === activeDevice.value?.active_session_id) ||
    list[0] ||
    null
  )
})

const totalRunningSessions = computed(
  () =>
    (activeDevice.value?.sessions || []).filter(
      (s) => s.status === 'running' || s.status === 'needs_approval'
    ).length
)

const enabledTaskCount = computed(() => deviceTasks.value.filter((t) => t.enabled).length)

function shortenPath(path: string): string {
  const parts = path.split(/[\\/]/).filter(Boolean)
  if (parts.length <= 3) return path
  return `…/${parts.slice(-2).join('/')}`
}

function projectLabelForDir(dir?: string): string {
  if (!dir) return '默认文件夹'
  const found = deviceProjects.value.find((p) => p.path === dir)
  if (found) return found.name
  const parts = dir.split(/[\\/]/).filter(Boolean)
  return parts[parts.length - 1] || dir
}

function formatTime(ts?: number) {
  if (!ts) return '-'
  const d = new Date(ts)
  const now = new Date()
  if (d.toDateString() === now.toDateString()) {
    return d.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' })
  }
  return d.toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
}

function formatSchedule(task: RemoteTaskSnapshot): string {
  switch (task.schedule_kind) {
    case 'interval':
      return `每 ${task.interval_minutes || 60} 分钟`
    case 'daily':
      return `每天 ${task.daily_time || '09:00'}`
    case 'weekly': {
      const days = ['', '一', '二', '三', '四', '五', '六', '日']
      return `每周${days[task.weekly_day || 1] || '一'} ${task.daily_time || '09:00'}`
    }
    default:
      return '手动触发'
  }
}

function taskStatusLabel(st?: string): string {
  if (st === 'running') return '执行中'
  if (st === 'success') return '上次成功'
  if (st === 'error') return '上次失败'
  return st || ''
}

function taskStatusClass(st?: string): string {
  if (st === 'running') return 'bg-sky-100 text-sky-700 dark:bg-sky-900/40 dark:text-sky-300'
  if (st === 'success') return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
  if (st === 'error') return 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300'
  return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
}

function flashNotice(text: string) {
  notice.value = text
  window.setTimeout(() => {
    if (notice.value === text) notice.value = ''
  }, 3500)
}

function selectDevice(deviceId: string) {
  selectedDeviceId.value = deviceId
  selectedProjectPath.value = ALL_PROJECTS_KEY
  const dev = devices.value.find((d) => d.device_id === deviceId)
  if (dev) {
    selectedSessionId.value = dev.active_session_id || dev.sessions[0]?.session_id || ''
  }
}

function selectProject(path: string) {
  selectedProjectPath.value = path
  const firstSess = (activeDevice.value?.sessions || []).find((s) => {
    if (path === ALL_PROJECTS_KEY) return true
    const norm = (s.workspace_dir || '').trim() || '__default__'
    return norm === path
  })
  selectedSessionId.value = firstSess?.session_id || ''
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
            flashNotice('该审批已在电脑端处理完成，已自动收起')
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
  try {
    await agentRemoteAPI.dispatchCommand({
      device_id: activeDevice.value.device_id,
      session_id: req.session_id,
      type: 'resolve_ui',
      request_id: req.request_id,
      ...reply
    })
    removeApprovalLocal(activeDevice.value.device_id, req.request_id)
    flashNotice('已提交响应给电脑端，任务将继续执行')
  } catch (err: any) {
    errorMsg.value = err?.response?.data?.message || err?.message || '该审批可能已在电脑端处理'
    void loadDevices()
  } finally {
    resolvingId.value = null
  }
}

async function createNewSessionInProject() {
  if (!activeDevice.value || !activeDevice.value.online) return
  sendingCmd.value = true
  errorMsg.value = ''
  try {
    const wsDir =
      selectedProjectObj.value && !selectedProjectObj.value.is_default
        ? selectedProjectObj.value.path
        : activeDevice.value.default_workspace_dir || undefined
    await agentRemoteAPI.dispatchCommand({
      device_id: activeDevice.value.device_id,
      workspace_dir: wsDir,
      type: 'new_session'
    })
    projectPaneTab.value = 'sessions'
    flashNotice(`已通知电脑端在「${selectedProjectObj.value?.name || '当前项目'}」新建会话`)
  } catch (err: any) {
    errorMsg.value = err?.response?.data?.message || err?.message || '新建会话失败'
  } finally {
    sendingCmd.value = false
  }
}

async function triggerRemoteTask(taskId: string, taskName: string) {
  if (!activeDevice.value || !activeDevice.value.online) return
  runningTaskId.value = taskId
  errorMsg.value = ''
  try {
    await agentRemoteAPI.dispatchCommand({
      device_id: activeDevice.value.device_id,
      task_id: taskId,
      type: 'run_task'
    })
    flashNotice(`已下发立即执行任务：${taskName}`)
  } catch (err: any) {
    errorMsg.value = err?.response?.data?.message || err?.message || '触发任务失败'
  } finally {
    runningTaskId.value = null
  }
}

function handleComposerKeydown(e: KeyboardEvent) {
  if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
    e.preventDefault()
    void sendPrompt()
  }
}

function openLightbox(payload: { url: string; filename: string; mimeType?: string }) {
  lightboxItem.value = payload
}

async function handleSelectGroup(rawVal: string) {
  const groupId = Number(rawVal)
  if (!activeDevice.value || !activeDevice.value.online || !groupId) return
  switchingModel.value = true
  errorMsg.value = ''
  try {
    await agentRemoteAPI.dispatchCommand({
      device_id: activeDevice.value.device_id,
      session_id: activeSession.value?.session_id,
      type: 'select_model',
      group_id: groupId,
    })
    flashNotice('已通知电脑端切换分组，模型列表将自动刷新')
  } catch (err: any) {
    errorMsg.value = err?.response?.data?.message || err?.message || '切换分组失败'
  } finally {
    switchingModel.value = false
  }
}

async function handleSelectModel(modelId: string) {
  if (!activeDevice.value || !activeDevice.value.online || !modelId) return
  switchingModel.value = true
  errorMsg.value = ''
  try {
    await agentRemoteAPI.dispatchCommand({
      device_id: activeDevice.value.device_id,
      session_id: activeSession.value?.session_id,
      type: 'select_model',
      model_id: modelId,
    })
    flashNotice(`已切换模型：${modelId}`)
  } catch (err: any) {
    errorMsg.value = err?.response?.data?.message || err?.message || '切换模型失败'
  } finally {
    switchingModel.value = false
  }
}

async function handleSelectThinking(level: string) {
  if (!activeDevice.value || !activeDevice.value.online || !level) return
  switchingModel.value = true
  errorMsg.value = ''
  try {
    await agentRemoteAPI.dispatchCommand({
      device_id: activeDevice.value.device_id,
      session_id: activeSession.value?.session_id,
      type: 'select_model',
      thinking_level: level,
    })
    flashNotice(`已切换思考等级：${level}`)
  } catch (err: any) {
    errorMsg.value = err?.response?.data?.message || err?.message || '切换思考等级失败'
  } finally {
    switchingModel.value = false
  }
}

async function handleFetchPreviewAsset(payload: { path: string; workspaceDir?: string }) {
  if (!activeDevice.value || !activeDevice.value.online || !payload.path) return
  try {
    await agentRemoteAPI.dispatchCommand({
      device_id: activeDevice.value.device_id,
      session_id: activeSession.value?.session_id,
      workspace_dir: payload.workspaceDir,
      type: 'fetch_preview_asset',
      path: payload.path,
    })
    flashNotice('已向电脑端请求预览图，上传完成后将自动显示')
  } catch (err: any) {
    errorMsg.value = err?.response?.data?.message || err?.message || '拉取预览图失败'
  }
}

async function sendPrompt() {
  if (!activeDevice.value || !promptText.value.trim()) return
  sendingCmd.value = true
  errorMsg.value = ''
  try {
    const wsDir =
      selectedProjectObj.value && !selectedProjectObj.value.is_default
        ? selectedProjectObj.value.path
        : undefined
    await agentRemoteAPI.dispatchCommand({
      device_id: activeDevice.value.device_id,
      session_id: activeSession.value?.session_id,
      workspace_dir: wsDir,
      type: 'prompt',
      text: promptText.value.trim(),
      mode: activeSession.value?.status === 'running' ? promptMode.value : 'queue'
    })
    promptText.value = ''
    flashNotice('指令已发送给电脑端')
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
    flashNotice('已向电脑端发送停止任务信号')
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
