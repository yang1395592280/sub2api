<template>
  <AppLayout>
    <div class="space-y-6">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 class="text-xl font-bold text-gray-900 dark:text-white">算力交易管控</h1>
          <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">
            Loomex Agent 自有账号 Token 出租市场：仅限充值余额（禁福利、不叠 88 折），平台实时抽成 + 48 小时冻结结算 + 降智暗桩风控
          </p>
        </div>
        <div class="flex items-center gap-2">
          <button
            type="button"
            class="btn btn-secondary text-sm"
            :disabled="bootstrapping"
            @click="handleBootstrap"
          >
            {{ bootstrapping ? '初始化中...' : '初始化 0.3x 出租分组并同步 1:1 镜像账号' }}
          </button>
          <button type="button" class="btn btn-primary text-sm" :disabled="loading" @click="reloadAll">
            {{ loading ? '刷新中...' : '刷新大盘' }}
          </button>
        </div>
      </div>

      <!-- 架构原理、本地代理安全机制与防套利规则详解 -->
      <div class="card border-l-4 border-l-teal-500 p-4">
        <div class="flex items-center justify-between gap-2">
          <div class="flex items-center gap-2 text-sm font-semibold text-gray-900 dark:text-white">
            <span>平台运行原理、卖家本地代理安全保障与防作弊结算规则</span>
          </div>
          <button
            type="button"
            class="text-xs font-medium text-primary-600 hover:underline dark:text-primary-400"
            @click="showGuide = !showGuide"
          >
            {{ showGuide ? '收起说明' : '展开完整说明' }}
          </button>
        </div>
        <div v-if="showGuide" class="mt-3 grid grid-cols-1 gap-3 text-xs leading-relaxed text-gray-600 md:grid-cols-2 xl:grid-cols-4 dark:text-dark-300">
          <div class="rounded-lg bg-gray-50 p-3 dark:bg-dark-800/70">
            <div class="font-semibold text-gray-900 dark:text-white">1. 纯本地账号代理（凭证零上传）</div>
            <p class="mt-1">
              卖家自有账号的 OAuth / Refresh Token 始终加密保存在卖家本机 Loomex Agent 内，<strong>永不上传至 sub2api 服务器</strong>。服务端仅在卖家 Agent 在线时通过加密反向隧道（HTTP/2 SSE / WebSocket）下发任务，经卖家本机原生网络直连上游，有效避免机房 IP 集中风控与账号托管泄露风险。
            </p>
          </div>
          <div class="rounded-lg bg-gray-50 p-3 dark:bg-dark-800/70">
            <div class="font-semibold text-gray-900 dark:text-white">2. 卖家上架 1:1 自动同步镜像上游账号</div>
            <p class="mt-1">
              卖家每上架 1 个自有账号，系统自动在 <code class="font-mono">accounts</code> 表 1:1 同步独立镜像账号（<code class="font-mono">type=agent_rental_node</code>）并默认绑入出租分组；上线/离线/保底线/降智自动联动可调度态。管理员可按规则自由分入不同倍率出租分组，且代码层强锁<strong>仅可绑定 <code class="font-mono">group_role=token_rental</code> 专用分组</strong>。
            </p>
          </div>
          <div class="rounded-lg bg-gray-50 p-3 dark:bg-dark-800/70">
            <div class="font-semibold text-gray-900 dark:text-white">3. 余额/折扣隔离与 48h 冻结账本</div>
            <p class="mt-1">
              出租分组强制<strong>仅扣真实充值余额（禁福利余额）、跳过 Agent 88 折</strong>，从根源杜绝福利洗现与套利。买方实付金额实时按抽成率（当前 {{ feePercent }}%）归属平台，其余净收益入卖方 <code class="font-mono">rental_frozen_balance</code> 冻结 {{ settingsForm.freeze_hours }} 小时后自动解冻至 <code class="font-mono">rental_balance</code>（在「用户管理」独立列展示）。
            </p>
          </div>
          <div class="rounded-lg bg-gray-50 p-3 dark:bg-dark-800/70">
            <div class="font-semibold text-gray-900 dark:text-white">4. 仅限本分组的破限/Cyber 严筛与独立核算</div>
            <p class="mt-1">
              <strong>仅作用于 <code class="font-mono">token_rental</code> 社区出租分组</strong>（绝不影响官方主力分组）：内置 4 阶段破限/反混淆（Unicode Tag 走私、零宽/BiDi/同形字/Leetspeak、Base64/Hex/ROT13 解码）+ MITRE ATT&amp;CK Cyber 严筛，命中 <code class="font-mono">cyber_policy</code> 严禁 Failover 连环重试、触发 {{ settingsForm.cyber_buyer_auto_ban_hits }} 次自动禁买社区池、无辜卖家免扣分保护冷却。
            </p>
          </div>
        </div>
      </div>

      <!-- KPI 大盘卡片 -->
      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-5">
        <div class="card p-4">
          <div class="text-xs text-gray-500 dark:text-dark-400">全网实时可出租总额度</div>
          <div class="mt-1 text-2xl font-bold text-emerald-600 dark:text-emerald-400 tabular-nums">
            ${{ fmt(overview?.total_rentable_usd) }}
          </div>
          <div class="mt-1 text-xs text-gray-400">
            在线 {{ overview?.online_accounts ?? 0 }} / 总挂牌 {{ overview?.total_accounts ?? 0 }} 账号
          </div>
        </div>
        <div class="card p-4">
          <div class="text-xs text-gray-500 dark:text-dark-400">今日社区成交额（充值余额）</div>
          <div class="mt-1 text-2xl font-bold text-gray-900 dark:text-white tabular-nums">
            ${{ fmt(overview?.today_buyer_volume_usd) }}
          </div>
          <div class="mt-1 text-xs text-gray-400">今日订单 {{ overview?.today_requests ?? 0 }} 笔</div>
        </div>
        <div class="card p-4">
          <div class="text-xs text-gray-500 dark:text-dark-400">今日平台净抽成（零成本纯利）</div>
          <div class="mt-1 text-2xl font-bold text-primary-600 dark:text-primary-400 tabular-nums">
            ${{ fmt(overview?.today_platform_fee_usd) }}
          </div>
          <div class="mt-1 text-xs text-gray-400">累计抽成 ${{ fmt(overview?.total_platform_fee_all_usd) }}</div>
        </div>
        <div class="card p-4">
          <div class="text-xs text-gray-500 dark:text-dark-400">卖方冻结池总额（观察期）</div>
          <div class="mt-1 text-2xl font-bold text-amber-600 dark:text-amber-400 tabular-nums">
            ${{ fmt(overview?.total_frozen_pool_usd) }}
          </div>
          <div class="mt-1 text-xs text-gray-400">冻结时长 {{ settingsForm.freeze_hours }} 小时</div>
        </div>
        <div class="card p-4">
          <div class="text-xs text-gray-500 dark:text-dark-400">卖方已解冻可用收益池</div>
          <div class="mt-1 text-2xl font-bold text-teal-600 dark:text-teal-400 tabular-nums">
            ${{ fmt(overview?.total_available_pool_usd) }}
          </div>
          <div class="mt-1 text-xs text-gray-400">
            已创建出租分组 {{ overview?.rental_groups?.length ?? 0 }} 个（1:1 镜像账号）
          </div>
        </div>
      </div>

      <!-- Tabs -->
      <div class="border-b border-gray-200 dark:border-dark-700">
        <nav class="-mb-px flex gap-6 text-sm font-medium">
          <button
            v-for="tab in tabs"
            :key="tab.key"
            type="button"
            class="border-b-2 pb-3 transition-colors"
            :class="
              activeTab === tab.key
                ? 'border-primary-500 text-primary-600 dark:text-primary-400'
                : 'border-transparent text-gray-500 hover:text-gray-700 dark:text-dark-400'
            "
            @click="activeTab = tab.key"
          >
            {{ tab.label }}
          </button>
        </nav>
      </div>

      <!-- Tab 1: 在线与挂牌节点 -->
      <div v-if="activeTab === 'accounts'" class="card overflow-hidden">
        <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 p-4 dark:border-dark-700">
          <div class="flex items-center gap-2">
            <input
              v-model="accountSearch"
              type="text"
              placeholder="搜索卖家邮箱 / 账号备注 / 设备 ID"
              class="input w-64 text-sm"
              @keyup.enter="loadAccounts"
            />
            <select v-model="accountStatus" class="input w-36 text-sm" @change="loadAccounts">
              <option value="all">全部状态</option>
              <option value="active">出租中</option>
              <option value="paused">已暂停</option>
              <option value="quota_reached">已达上限</option>
              <option value="quality_failed">质检不通过</option>
              <option value="banned">已封禁</option>
            </select>
            <button type="button" class="btn btn-secondary text-sm" @click="loadAccounts">筛选</button>
          </div>
          <div class="text-xs text-gray-500">共 {{ accountsTotal }} 个挂牌账号</div>
        </div>
        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-200 text-sm dark:divide-dark-700">
            <thead class="bg-gray-50 text-left text-xs uppercase text-gray-500 dark:bg-dark-800 dark:text-dark-400">
              <tr>
                <th class="px-4 py-3">卖家 / 账号</th>
                <th class="px-4 py-3">在线 / 状态</th>
                <th class="px-4 py-3">设定上限 / 已出租 / 有效剩余</th>
                <th class="px-4 py-3">5h / 7d 余量</th>
                <th class="px-4 py-3">速度与质量</th>
                <th class="px-4 py-3 text-right">管控操作</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="acc in accounts" :key="acc.id">
                <td class="px-4 py-3">
                  <div class="font-medium text-gray-900 dark:text-white">
                    {{ acc.account_label || acc.local_account_id }}
                    <span
                      v-if="acc.upstream_account_id"
                      class="ml-1.5 rounded bg-teal-50 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-teal-700 dark:bg-teal-900/30 dark:text-teal-300"
                    >
                      上游 #{{ acc.upstream_account_id }}
                    </span>
                  </div>
                  <div class="text-xs text-gray-500">节点 #{{ acc.id }} · {{ acc.seller_email || 'UID ' + acc.seller_user_id }} · {{ acc.plan_type }}</div>
                </td>
                <td class="px-4 py-3">
                  <div class="flex items-center gap-1.5">
                    <span class="h-2 w-2 rounded-full" :class="acc.online ? 'bg-emerald-500' : 'bg-gray-300'"></span>
                    <span class="text-xs font-medium">{{ acc.online ? (acc.self_busy ? '在线(自用中)' : '在线') : '离线' }}</span>
                    <span class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] dark:bg-dark-700">{{ acc.status }}</span>
                  </div>
                  <div class="mt-0.5 text-[11px] text-gray-400">并发 {{ acc.active_inflight }} / {{ acc.max_concurrency }}</div>
                </td>
                <td class="px-4 py-3 tabular-nums">
                  <div class="text-xs">总限 ${{ fmt(acc.total_quota_cap) }} · 已用 ${{ fmt(acc.total_quota_used) }}</div>
                  <div class="text-xs text-gray-500">日限 ${{ fmt(acc.daily_quota_cap) }} · 今用 ${{ fmt(acc.daily_quota_used) }}</div>
                  <div class="text-xs font-semibold text-emerald-600 dark:text-emerald-400">
                    实时可租 ${{ fmt(acc.effective_remaining_usd) }}
                  </div>
                </td>
                <td class="px-4 py-3 text-xs tabular-nums">
                  <div>5h: {{ acc.last_5h_remaining_pct != null ? acc.last_5h_remaining_pct.toFixed(0) + '%' : '-' }} (保底 {{ acc.reserve_5h_pct }}%)</div>
                  <div class="text-gray-500">7d: {{ acc.last_7d_remaining_pct != null ? acc.last_7d_remaining_pct.toFixed(0) + '%' : '-' }} (保底 {{ acc.reserve_7d_pct }}%)</div>
                </td>
                <td class="px-4 py-3 text-xs tabular-nums">
                  <div>评分 {{ acc.health_score }} · TTFT {{ acc.avg_ttft_ms || '-' }}ms</div>
                  <div :class="acc.quality_status === 'failed' ? 'text-red-500 font-medium' : 'text-gray-500'">
                    降智体检: {{ acc.quality_status }} ({{ acc.quality_score }}分)
                  </div>
                </td>
                <td class="px-4 py-3 text-right">
                  <div class="inline-flex items-center gap-2">
                    <button
                      type="button"
                      class="text-xs text-teal-600 hover:underline dark:text-teal-400"
                      @click="inspectAccountLedgers(acc)"
                    >
                      调用追溯
                    </button>
                    <button
                      type="button"
                      class="text-xs text-primary-600 hover:underline disabled:opacity-40"
                      :disabled="!acc.online"
                      @click="handleProbe(acc)"
                    >
                      降智检测
                    </button>
                    <button
                      v-if="acc.status === 'active'"
                      type="button"
                      class="text-xs text-amber-600 hover:underline"
                      @click="handleAccountStatus(acc, 'paused')"
                    >
                      暂停
                    </button>
                    <button
                      v-else-if="acc.status !== 'banned'"
                      type="button"
                      class="text-xs text-emerald-600 hover:underline"
                      @click="handleAccountStatus(acc, 'active')"
                    >
                      恢复
                    </button>
                    <button
                      v-if="acc.status !== 'banned'"
                      type="button"
                      class="text-xs text-red-600 hover:underline"
                      @click="handleAccountStatus(acc, 'banned')"
                    >
                      封禁
                    </button>
                  </div>
                </td>
              </tr>
              <tr v-if="accounts.length === 0">
                <td colspan="6" class="px-4 py-8 text-center text-gray-400">暂无挂牌出租账号</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- Tab 2: 收益与冻结账本 -->
      <div v-if="activeTab === 'ledgers'" class="card overflow-hidden">
        <div class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-100 p-4 dark:border-dark-700">
          <div class="flex flex-wrap items-center gap-2">
            <select v-model="ledgerStatus" class="input w-36 text-sm" @change="loadLedgers">
              <option value="all">全部账单</option>
              <option value="frozen">冻结观察期</option>
              <option value="settled">已解冻入账</option>
              <option value="forfeited">风控罚没</option>
            </select>
            <span
              v-if="ledgerFilterAccountId"
              class="inline-flex items-center gap-1.5 rounded-full bg-teal-50 px-2.5 py-1 text-xs font-medium text-teal-700 dark:bg-teal-900/30 dark:text-teal-300"
            >
              正在追溯节点 #{{ ledgerFilterAccountId }} ({{ ledgerFilterAccountLabel }})
              <button type="button" class="hover:text-red-500" @click="clearLedgerAccountFilter">✕</button>
            </span>
            <button type="button" class="btn btn-secondary text-sm" @click="loadLedgers">刷新</button>
          </div>
          <div class="text-xs text-gray-500">共 {{ ledgersTotal }} 条流水</div>
        </div>
        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-200 text-sm dark:divide-dark-700">
            <thead class="bg-gray-50 text-left text-xs uppercase text-gray-500 dark:bg-dark-800 dark:text-dark-400">
              <tr>
                <th class="px-4 py-3">单号 / 时间</th>
                <th class="px-4 py-3">卖家 / 账号</th>
                <th class="px-4 py-3">模型 / Token(核验 vs 声明)</th>
                <th class="px-4 py-3">买方实付 / 抽成 / 卖方实得</th>
                <th class="px-4 py-3">状态 / 解冻时间</th>
                <th class="px-4 py-3 text-right">风控操作</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="item in ledgers" :key="item.id">
                <td class="px-4 py-3 text-xs">
                  <div class="font-mono text-gray-700 dark:text-gray-200">{{ item.dispatch_id }}</div>
                  <div class="text-gray-400">{{ fmtTime(item.created_at) }}</div>
                </td>
                <td class="px-4 py-3 text-xs">
                  <div class="font-medium">{{ item.seller_email || 'UID ' + item.seller_user_id }}</div>
                  <div class="text-gray-400">{{ item.account_label || '#' + item.rental_account_id }}</div>
                </td>
                <td class="px-4 py-3 text-xs tabular-nums">
                  <div class="font-medium">{{ item.model }}</div>
                  <div class="text-gray-400">
                    核验 {{ item.server_input_tokens }}/{{ item.server_output_tokens }} · 声明 {{ item.claimed_input_tokens }}/{{ item.claimed_output_tokens }}
                  </div>
                </td>
                <td class="px-4 py-3 text-xs tabular-nums">
                  <div>付 ${{ fmt(item.buyer_paid_amount, 4) }} · 抽 {{ (item.platform_fee_rate * 100).toFixed(0) }}% (${{ fmt(item.platform_fee_amount, 4) }})</div>
                  <div class="font-semibold text-emerald-600 dark:text-emerald-400">卖方 +${{ fmt(item.seller_net_amount, 4) }}</div>
                </td>
                <td class="px-4 py-3 text-xs">
                  <span
                    class="rounded px-2 py-0.5 font-medium"
                    :class="{
                      'bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300': item.status === 'frozen',
                      'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300': item.status === 'settled',
                      'bg-red-50 text-red-700 dark:bg-red-900/30 dark:text-red-300': item.status === 'forfeited'
                    }"
                  >
                    {{ item.status === 'frozen' ? '冻结中' : item.status === 'settled' ? '已解冻' : '已罚没' }}
                  </span>
                  <div class="mt-0.5 text-[11px] text-gray-400">
                    {{ item.status === 'frozen' ? '解冻: ' + fmtTime(item.unlock_at) : item.forfeit_reason || fmtTime(item.settled_at) }}
                  </div>
                </td>
                <td class="px-4 py-3 text-right">
                  <button
                    v-if="item.status === 'frozen'"
                    type="button"
                    class="text-xs font-medium text-red-600 hover:underline"
                    @click="handleForfeit(item)"
                  >
                    罚没冻结收益
                  </button>
                  <span v-else class="text-xs text-gray-300">-</span>
                </td>
              </tr>
              <tr v-if="ledgers.length === 0">
                <td colspan="6" class="px-4 py-8 text-center text-gray-400">暂无出租收益流水</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- Tab 3: 全局规则与抽成设置 -->
      <div v-if="activeTab === 'settings'" class="card max-w-2xl p-6 space-y-4">
        <div class="flex items-center justify-between">
          <div>
            <div class="font-medium text-gray-900 dark:text-white">开启社区 Token 交易市场</div>
            <div class="text-xs text-gray-500">关闭后新请求不再路由至社区卖方节点（紧急熔断开关）</div>
          </div>
          <input v-model="settingsForm.enabled" type="checkbox" class="h-5 w-5 rounded border-gray-300 text-primary-600" />
        </div>
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <label class="block text-xs font-medium text-gray-600 dark:text-dark-300">平台抽成比例（%）</label>
            <input v-model.number="feePercent" type="number" min="1" max="60" step="1" class="input mt-1 w-full" />
            <p class="mt-1 text-[11px] text-gray-400">默认 10%，从买方实付充值余额中扣除，实时生效</p>
          </div>
          <div>
            <label class="block text-xs font-medium text-gray-600 dark:text-dark-300">卖方收益冻结时长（小时）</label>
            <input v-model.number="settingsForm.freeze_hours" type="number" min="1" max="168" class="input mt-1 w-full" />
            <p class="mt-1 text-[11px] text-gray-400">默认 48 小时（1~2 天风控观察期），到期自动解冻</p>
          </div>
          <div>
            <label class="block text-xs font-medium text-gray-600 dark:text-dark-300">初始化出租分组默认倍率</label>
            <input v-model.number="settingsForm.default_group_rate" type="number" min="0.05" max="5" step="0.05" class="input mt-1 w-full" />
            <p class="mt-1 text-[11px] text-gray-400">默认 0.30x（不叠加 88 折，仅扣充值余额）</p>
          </div>
          <div>
            <label class="block text-xs font-medium text-gray-600 dark:text-dark-300">单用户最大挂牌账号数</label>
            <input v-model.number="settingsForm.max_accounts_per_user" type="number" min="1" max="100" class="input mt-1 w-full" />
          </div>
          <div>
            <label class="block text-xs font-medium text-gray-600 dark:text-dark-300">接单 ACK 超时（ms）</label>
            <input v-model.number="settingsForm.ack_timeout_ms" type="number" min="200" max="5000" class="input mt-1 w-full" />
          </div>
          <div>
            <label class="block text-xs font-medium text-gray-600 dark:text-dark-300">首字超时秒切（ms）</label>
            <input v-model.number="settingsForm.first_byte_timeout_ms" type="number" min="1500" max="30000" class="input mt-1 w-full" />
          </div>
        </div>
        <!-- 买方破限 & Cyber 防护配置区（仅作用于 token_rental 出租分组） -->
        <div class="rounded-xl border border-red-200 bg-red-50/50 p-4 space-y-3 dark:border-red-900/50 dark:bg-red-950/20">
          <div class="flex items-center justify-between">
            <div>
              <div class="text-sm font-semibold text-red-900 dark:text-red-200">仅限社区出租分组的破限 &amp; Cyber 严筛护盾</div>
              <div class="text-xs text-red-700/80 dark:text-red-300/80">仅作用于 token_rental 分组（绝不影响用户使用官方主力分组）：开启 4 阶段破限/反混淆 + MITRE ATT&amp;CK 事前拦截、命中 cyber_policy 严禁 Failover 重试并自动禁买社区池</div>
            </div>
            <input v-model="settingsForm.cyber_guard_enabled" type="checkbox" class="h-5 w-5 rounded border-gray-300 text-red-600" />
          </div>
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label class="block text-xs font-medium text-gray-700 dark:text-dark-300">本分组触发几次 Cyber 自动禁买</label>
              <input v-model.number="settingsForm.cyber_buyer_auto_ban_hits" type="number" min="1" max="20" class="input mt-1 w-full" />
              <p class="mt-0.5 text-[11px] text-gray-400">建议 1 次（仅禁社区出租分组，官方分组不受影响）</p>
            </div>
            <div>
              <label class="block text-xs font-medium text-gray-700 dark:text-dark-300">受波及卖家保护冷却（分钟）</label>
              <input v-model.number="settingsForm.cyber_seller_cooldown_mins" type="number" min="0" max="240" class="input mt-1 w-full" />
              <p class="mt-0.5 text-[11px] text-gray-400">不扣卖家健康分，仅短暂避风头</p>
            </div>
          </div>

          <!-- 图片破限视觉预审（由请求买方从真实充值余额实时付费） -->
          <div class="mt-3 border-t border-red-200/80 pt-3 space-y-3 dark:border-red-900/50">
            <div class="text-xs font-semibold text-red-900 dark:text-red-200">
              图片破限 / 截图 Cyber 视觉预审（费用由发起请求的买方从真实充值余额买单）
            </div>
            <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <div>
                <label class="block text-xs font-medium text-gray-700 dark:text-dark-300">图片安全策略</label>
                <select v-model="settingsForm.cyber_image_policy" class="input mt-1 w-full">
                  <option value="vision_audit">视觉预审（买方付费，推荐）</option>
                  <option value="block">紧急禁止传图（纯文本模式）</option>
                </select>
              </div>
              <div>
                <label class="block text-xs font-medium text-gray-700 dark:text-dark-300">单张图片预审收费（USD/张）</label>
                <input v-model.number="settingsForm.cyber_image_audit_fee_usd" type="number" min="0" max="1" step="0.0005" class="input mt-1 w-full" />
                <p class="mt-0.5 text-[11px] text-gray-400">默认 $0.0020/张，审核不通过也扣费防白嫖</p>
              </div>
              <div>
                <label class="block text-xs font-medium text-gray-700 dark:text-dark-300">单次最多允许图片数</label>
                <input v-model.number="settingsForm.cyber_image_max_count" type="number" min="1" max="10" class="input mt-1 w-full" />
              </div>
            </div>
            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label class="block text-xs font-medium text-gray-700 dark:text-dark-300">视觉审核 API URL（OpenAI 兼容）</label>
                <input
                  v-model="settingsForm.vision_audit_base_url"
                  type="text"
                  placeholder="https://www.loomex.lol/v1/chat/completions"
                  class="input mt-1 w-full"
                />
              </div>
              <div>
                <label class="block text-xs font-medium text-gray-700 dark:text-dark-300">廉价视觉审核模型名</label>
                <input
                  v-model="settingsForm.vision_audit_model"
                  type="text"
                  placeholder="gpt-4o-mini / gemini-2.5-flash"
                  class="input mt-1 w-full"
                />
              </div>
            </div>
            <div>
              <label class="flex items-center gap-2 text-xs font-medium text-gray-700 dark:text-dark-300">
                <span>视觉审核专用 API Key</span>
                <span
                  v-if="settingsForm.vision_audit_api_key_set"
                  class="rounded bg-emerald-100 px-1.5 py-0.5 text-[10px] font-semibold text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300"
                >
                  已配置（留空则保持不变）
                </span>
                <span v-else class="rounded bg-amber-100 px-1.5 py-0.5 text-[10px] text-amber-700">
                  未配置（未配置时自动 Fail-Closed 拒图）
                </span>
              </label>
              <input
                v-model="settingsForm.vision_audit_api_key"
                type="password"
                placeholder="输入新的 sk-... 密钥；留空则保留现有密钥"
                class="input mt-1 w-full"
              />
            </div>
          </div>
        </div>
        <div class="pt-2">
          <button type="button" class="btn btn-primary" :disabled="savingSettings" @click="handleSaveSettings">
            {{ savingSettings ? '保存中...' : '保存全局配置' }}
          </button>
        </div>
      </div>

      <!-- Tab 4: 风控告警日志 -->
      <div v-if="activeTab === 'risks'" class="card overflow-hidden">
        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-200 text-sm dark:divide-dark-700">
            <thead class="bg-gray-50 text-left text-xs uppercase text-gray-500 dark:bg-dark-800 dark:text-dark-400">
              <tr>
                <th class="px-4 py-3">时间</th>
                <th class="px-4 py-3">类型 / 级别</th>
                <th class="px-4 py-3">涉及卖家 / 买家 / 账号</th>
                <th class="px-4 py-3">详情</th>
                <th class="px-4 py-3 text-right">买方 Cyber 管控</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="ev in riskEvents" :key="ev.id">
                <td class="px-4 py-3 text-xs text-gray-400">{{ fmtTime(ev.created_at) }}</td>
                <td class="px-4 py-3 text-xs">
                  <span class="rounded bg-red-50 px-2 py-0.5 font-medium text-red-700 dark:bg-red-900/30 dark:text-red-300">
                    {{ ev.event_type }}
                  </span>
                </td>
                <td class="px-4 py-3 text-xs">
                  卖家 #{{ ev.seller_user_id || '-' }} · 买家 #{{ ev.buyer_user_id || '-' }} · 节点 #{{ ev.rental_account_id || '-' }}
                </td>
                <td class="px-4 py-3 text-xs text-gray-600 dark:text-gray-300">{{ ev.detail }}</td>
                <td class="px-4 py-3 text-right text-xs">
                  <div v-if="ev.buyer_user_id" class="inline-flex items-center gap-2">
                    <button type="button" class="text-red-600 hover:underline" @click="handleBuyerBan(ev.buyer_user_id, true)">
                      禁买
                    </button>
                    <button type="button" class="text-emerald-600 hover:underline" @click="handleBuyerBan(ev.buyer_user_id, false)">
                      解封
                    </button>
                  </div>
                  <span v-else class="text-gray-300">-</span>
                </td>
              </tr>
              <tr v-if="riskEvents.length === 0">
                <td colspan="5" class="px-4 py-8 text-center text-gray-400">暂无风控告警事件</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref, computed } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import { useAppStore } from '@/stores/app'
import {
  bootstrapTokenRentalPool,
  forfeitTokenRentalLedger,
  getTokenRentalOverview,
  listTokenRentalAccounts,
  listTokenRentalLedgers,
  listTokenRentalRiskEvents,
  probeTokenRentalAccount,
  setBuyerRentalBan,
  updateTokenRentalAccountStatus,
  updateTokenRentalSettings,
  type RentalAccountItem,
  type RentalAdminOverview,
  type RentalEarningLedgerItem,
  type RentalRiskEventItem,
  type TokenRentalSettings
} from '@/api/admin/tokenRental'

const appStore = useAppStore()
const loading = ref(false)
const bootstrapping = ref(false)
const savingSettings = ref(false)
const showGuide = ref(true)
const activeTab = ref<'accounts' | 'ledgers' | 'settings' | 'risks'>('accounts')
const tabs = [
  { key: 'accounts' as const, label: '在线与挂牌节点' },
  { key: 'ledgers' as const, label: '收益与冻结账本' },
  { key: 'settings' as const, label: '抽成与全局规则' },
  { key: 'risks' as const, label: '风控告警审计' }
]

const overview = ref<RentalAdminOverview | null>(null)
const accounts = ref<RentalAccountItem[]>([])
const accountsTotal = ref(0)
const accountSearch = ref('')
const accountStatus = ref('all')

const ledgers = ref<RentalEarningLedgerItem[]>([])
const ledgersTotal = ref(0)
const ledgerStatus = ref('all')
const ledgerFilterAccountId = ref<number | undefined>(undefined)
const ledgerFilterAccountLabel = ref('')

const riskEvents = ref<RentalRiskEventItem[]>([])

const settingsForm = reactive<TokenRentalSettings>({
  enabled: true,
  platform_fee_rate: 0.1,
  freeze_hours: 48,
  default_group_rate: 0.3,
  max_body_bytes: 1572864,
  min_agent_version: '',
  ack_timeout_ms: 500,
  first_byte_timeout_ms: 6000,
  max_accounts_per_user: 10,
  cyber_guard_enabled: true,
  cyber_buyer_auto_ban_hits: 1,
  cyber_history_lookback_days: 0,
  cyber_seller_cooldown_mins: 15,
  cyber_image_policy: 'vision_audit',
  cyber_image_audit_fee_usd: 0.002,
  cyber_image_max_count: 4,
  vision_audit_base_url: '',
  vision_audit_model: 'gpt-4o-mini',
  vision_audit_api_key: '',
  vision_audit_api_key_set: false
})

const feePercent = computed({
  get: () => Math.round(settingsForm.platform_fee_rate * 100),
  set: (v: number) => {
    settingsForm.platform_fee_rate = Math.max(0.01, Math.min(0.6, (Number(v) || 10) / 100))
  }
})

function fmt(val?: number | null, digits = 2): string {
  return Number(val ?? 0).toFixed(digits)
}

function fmtTime(raw?: string | null): string {
  if (!raw) return '-'
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return raw
  return d.toLocaleString('zh-CN', { hour12: false })
}

async function loadOverview() {
  overview.value = await getTokenRentalOverview()
  if (overview.value?.settings) {
    Object.assign(settingsForm, overview.value.settings)
  }
}

async function loadAccounts() {
  const res = await listTokenRentalAccounts({
    status: accountStatus.value,
    search: accountSearch.value.trim(),
    page: 1,
    page_size: 50
  })
  accounts.value = res.items || []
  accountsTotal.value = res.total || 0
}

async function loadLedgers() {
  const res = await listTokenRentalLedgers({
    rental_account_id: ledgerFilterAccountId.value,
    status: ledgerStatus.value,
    page: 1,
    page_size: 50
  })
  ledgers.value = res.items || []
  ledgersTotal.value = res.total || 0
}

function inspectAccountLedgers(acc: RentalAccountItem) {
  ledgerFilterAccountId.value = acc.id
  ledgerFilterAccountLabel.value = acc.account_label || acc.local_account_id
  activeTab.value = 'ledgers'
  void loadLedgers()
}

function clearLedgerAccountFilter() {
  ledgerFilterAccountId.value = undefined
  ledgerFilterAccountLabel.value = ''
  void loadLedgers()
}

async function loadRisks() {
  const res = await listTokenRentalRiskEvents(50)
  riskEvents.value = res.items || []
}

async function reloadAll() {
  loading.value = true
  try {
    await Promise.all([loadOverview(), loadAccounts(), loadLedgers(), loadRisks()])
  } catch (err: any) {
    appStore.showError(err?.message || '加载算力交易大盘失败')
  } finally {
    loading.value = false
  }
}

async function handleBootstrap() {
  bootstrapping.value = true
  try {
    const res = await bootstrapTokenRentalPool()
    appStore.showSuccess(`已就绪：分组「${res.group_name}」(倍率 ${res.rate_multiplier}x)，已 1:1 同步 ${res.synced_node_count ?? 0} 个卖家镜像账号`)
    await loadOverview()
  } catch (err: any) {
    appStore.showError(err?.message || '初始化失败')
  } finally {
    bootstrapping.value = false
  }
}

async function handleSaveSettings() {
  savingSettings.value = true
  try {
    const updated = await updateTokenRentalSettings({ ...settingsForm })
    Object.assign(settingsForm, updated)
    appStore.showSuccess('全局配置已更新并热生效')
    await loadOverview()
  } catch (err: any) {
    appStore.showError(err?.message || '保存配置失败')
  } finally {
    savingSettings.value = false
  }
}

async function handleAccountStatus(acc: RentalAccountItem, status: 'active' | 'paused' | 'banned') {
  const reason = status === 'banned' ? (window.prompt('请输入封禁原因：', '疑似降智或作弊') || '') : ''
  if (status === 'banned' && !reason) return
  try {
    await updateTokenRentalAccountStatus(acc.id, status, reason)
    appStore.showSuccess('节点状态已更新')
    await Promise.all([loadOverview(), loadAccounts()])
  } catch (err: any) {
    appStore.showError(err?.message || '操作失败')
  }
}

async function handleProbe(acc: RentalAccountItem) {
  try {
    const res = await probeTokenRentalAccount(acc.id)
    appStore.showSuccess(`降智体检完成：${res.verdict} (${res.score}分，TTFT ${res.ttft_ms}ms)`)
    await loadAccounts()
  } catch (err: any) {
    appStore.showError(err?.message || '体检失败')
  }
}

async function handleForfeit(item: RentalEarningLedgerItem) {
  const reason = window.prompt(`确认罚没单号 ${item.dispatch_id} 的冻结收益 $${fmt(item.seller_net_amount, 4)}？请输入原因：`, '模型掉包/异常刷单')
  if (!reason) return
  try {
    await forfeitTokenRentalLedger(item.id, reason)
    appStore.showSuccess('冻结收益已罚没')
    await Promise.all([loadOverview(), loadLedgers(), loadRisks()])
  } catch (err: any) {
    appStore.showError(err?.message || '罚没失败')
  }
}

async function handleBuyerBan(buyerUserId: number, banned: boolean) {
  const reason = window.prompt(
    banned ? `确认禁止买家 #${buyerUserId} 使用社区出租分组？请输入原因：` : `确认解封买家 #${buyerUserId} 的社区出租使用权限？请输入备注：`,
    banned ? '触发 Cyber 策略违规' : '管理员核查后解封'
  )
  if (!reason) return
  try {
    await setBuyerRentalBan(buyerUserId, banned, reason)
    appStore.showSuccess(banned ? `已禁止买家 #${buyerUserId} 使用社区出租池` : `已解封买家 #${buyerUserId}`)
    await loadRisks()
  } catch (err: any) {
    appStore.showError(err?.message || '操作失败')
  }
}

onMounted(() => {
  void reloadAll()
})
</script>
