package service

import (
	"context"
	"time"
)

// Token Rental settings keys stored in settings table.
const (
	SettingKeyTokenRentalEnabled            = "token_rental_enabled"
	SettingKeyTokenRentalPlatformFeeRate    = "token_rental_platform_fee_rate"
	SettingKeyTokenRentalFreezeHours        = "token_rental_freeze_hours"
	SettingKeyTokenRentalDefaultGroupRate   = "token_rental_default_group_rate"
	SettingKeyTokenRentalMaxBodyBytes       = "token_rental_max_body_bytes"
	SettingKeyTokenRentalMinAgentVersion    = "token_rental_min_agent_version"
	SettingKeyTokenRentalAckTimeoutMS       = "token_rental_ack_timeout_ms"
	SettingKeyTokenRentalFirstByteTimeoutMS       = "token_rental_first_byte_timeout_ms"
	SettingKeyTokenRentalMaxAccountsPerUser       = "token_rental_max_accounts_per_user"
	SettingKeyTokenRentalCyberGuardEnabled        = "token_rental_cyber_guard_enabled"
	SettingKeyTokenRentalCyberAutoBanHits         = "token_rental_cyber_auto_ban_hits"
	SettingKeyTokenRentalCyberHistoryLookbackDays = "token_rental_cyber_history_lookback_days"
	SettingKeyTokenRentalCyberSellerCooldownMins  = "token_rental_cyber_seller_cooldown_mins"
	SettingKeyTokenRentalCyberImagePolicy         = "token_rental_cyber_image_policy"
	SettingKeyTokenRentalCyberImageAuditFeeUSD    = "token_rental_cyber_image_audit_fee_usd"
	SettingKeyTokenRentalCyberImageMaxCount       = "token_rental_cyber_image_max_count"
	SettingKeyTokenRentalVisionAuditBaseURL       = "token_rental_vision_audit_base_url"
	SettingKeyTokenRentalVisionAuditModel         = "token_rental_vision_audit_model"
	SettingKeyTokenRentalVisionAuditAPIKey        = "token_rental_vision_audit_api_key"
	SettingKeyTokenRentalBlockSameIP              = "token_rental_block_same_ip"
)

const (
	DefaultTokenRentalEnabled                  = true
	DefaultTokenRentalPlatformFeeRate          = 0.10 // 默认平台抽成 10%，后台可调
	DefaultTokenRentalFreezeHours              = 48   // 默认冻结 48 小时（1~2天可调）
	DefaultTokenRentalDefaultGroupRate         = 0.30 // 默认出租分组买方倍率 0.30x（不叠88折）
	DefaultTokenRentalMaxBodyBytes             = 1572864
	DefaultTokenRentalAckTimeoutMS             = 500
	DefaultTokenRentalFirstByteTimeoutMS       = 6000
	DefaultTokenRentalMaxAccountsPerUser       = 10
	DefaultTokenRentalCyberGuardEnabled        = true // 默认开启买方 Cyber 护盾，保护卖家个人账号
	DefaultTokenRentalCyberAutoBanHits         = 1    // 默认零容忍：触发 1 次 cyber_policy 即自动禁止该买方再用社区池
	DefaultTokenRentalCyberHistoryLookbackDays = 0    // 严格隔离在 token_rental 分组内，不关联官方分组历史
	DefaultTokenRentalCyberSellerCooldownMins  = 15   // 被买方 Cyber 波及的无辜卖家账号短暂保护性冷却 15 分钟
	DefaultTokenRentalCyberImagePolicy         = "vision_audit" // vision_audit（默认：允许内联图但买方付费先过视觉预审）| block（紧急禁图）
	DefaultTokenRentalCyberImageAuditFeeUSD    = 0.0020         // 默认每张图片安全预审费 $0.002（由请求买方从充值余额买单）
	DefaultTokenRentalCyberImageMaxCount       = 4              // 单次请求最多允许 4 张图片
	DefaultTokenRentalBlockSameIP              = true           // 默认禁止同出口 IP 互相租用（反自刷），可按需在后台关闭
)

const (
	RentalAccountStatusActive       = "active"
	RentalAccountStatusPaused       = "paused"
	RentalAccountStatusQuotaReached = "quota_reached"
	RentalAccountStatusQualityFail  = "quality_failed"
	RentalAccountStatusBanned       = "banned"
	RentalAccountStatusArchived     = "archived"

	RentalQualityPending  = "pending"
	RentalQualityHealthy  = "healthy"
	RentalQualityDegraded = "degraded"
	RentalQualityFailed   = "failed"

	RentalLedgerStatusFrozen    = "frozen"
	RentalLedgerStatusSettled   = "settled"
	RentalLedgerStatusForfeited = "forfeited"
)

// TokenRentalSettings 后台可热更新的全局交易市场配置。
type TokenRentalSettings struct {
	Enabled            bool    `json:"enabled"`
	PlatformFeeRate    float64 `json:"platform_fee_rate"`
	FreezeHours        int     `json:"freeze_hours"`
	DefaultGroupRate   float64 `json:"default_group_rate"`
	MaxBodyBytes       int     `json:"max_body_bytes"`
	MinAgentVersion    string  `json:"min_agent_version"`
	AckTimeoutMS              int     `json:"ack_timeout_ms"`
	FirstByteTimeoutMS        int     `json:"first_byte_timeout_ms"`
	MaxAccountsPerUser        int     `json:"max_accounts_per_user"`
	CyberGuardEnabled         bool    `json:"cyber_guard_enabled"`
	CyberBuyerAutoBanHits     int     `json:"cyber_buyer_auto_ban_hits"`
	CyberHistoryLookbackDays  int     `json:"cyber_history_lookback_days"`
	CyberSellerCooldownMins   int     `json:"cyber_seller_cooldown_mins"`
	CyberImagePolicy          string  `json:"cyber_image_policy"` // vision_audit | block
	CyberImageAuditFeeUSD     float64 `json:"cyber_image_audit_fee_usd"`
	CyberImageMaxCount        int     `json:"cyber_image_max_count"`
	VisionAuditBaseURL        string  `json:"vision_audit_base_url"`
	VisionAuditModel          string  `json:"vision_audit_model"`
	VisionAuditAPIKey         string  `json:"vision_audit_api_key,omitempty"`
	VisionAuditAPIKeySet      bool    `json:"vision_audit_api_key_set"`
	BlockSameIP               bool    `json:"block_same_ip"`
}

// RentalTransferResult 卖方将已解冻出租收益（rental_balance）划转至站内充值余额（balance）的结果。
type RentalTransferResult struct {
	TransferredAmount  float64 `json:"transferred_amount"`
	RentalBalanceAfter float64 `json:"rental_balance_after"`
	PaidBalanceAfter   float64 `json:"paid_balance_after"`
}

// RentalAccount 卖方挂牌的单个自有账号记录（独立于 accounts 表）。
type RentalAccount struct {
	ID                 int64      `json:"id"`
	SellerUserID       int64      `json:"seller_user_id"`
	UpstreamAccountID  *int64     `json:"upstream_account_id,omitempty"`
	SellerEmail        string     `json:"seller_email,omitempty"`
	SellerUsername     string     `json:"seller_username,omitempty"`
	DeviceID           string     `json:"device_id"`
	LocalAccountID     string     `json:"local_account_id"`
	AccountLabel       string     `json:"account_label"`
	Platform           string     `json:"platform"`
	PlanType           string     `json:"plan_type"`
	SupportedModels    []string   `json:"supported_models"`
	Status             string     `json:"status"`
	TotalQuotaCap      float64    `json:"total_quota_cap"`
	TotalQuotaUsed     float64    `json:"total_quota_used"`
	DailyQuotaCap      float64    `json:"daily_quota_cap"`
	DailyQuotaUsed     float64    `json:"daily_quota_used"`
	DailyQuotaResetAt  time.Time  `json:"daily_quota_reset_at"`
	Reserve5hPct       int        `json:"reserve_5h_pct"`
	Reserve7dPct       int        `json:"reserve_7d_pct"`
	MaxConcurrency     int        `json:"max_concurrency"`
	Last5hRemainingPct *float64   `json:"last_5h_remaining_pct,omitempty"`
	Last7dRemainingPct *float64   `json:"last_7d_remaining_pct,omitempty"`
	QualityStatus      string     `json:"quality_status"`
	QualityScore       int        `json:"quality_score"`
	LastQualityCheckAt *time.Time `json:"last_quality_check_at,omitempty"`
	LastOnlineAt       *time.Time `json:"last_online_at,omitempty"`
	BanReason          string     `json:"ban_reason,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`

	// 运行态实时指标（由内存 Hub 动态注入，不落库）
	Online                bool    `json:"online"`
	SelfBusy              bool    `json:"self_busy"`
	ActiveInflight        int     `json:"active_inflight"`
	EffectiveRemainingUSD float64 `json:"effective_remaining_usd"`
	AvgRTTMS              int     `json:"avg_rtt_ms"`
	AvgTTFTMS             int     `json:"avg_ttft_ms"`
	SuccessRatePct        float64 `json:"success_rate_pct"`
	HealthScore           int     `json:"health_score"`
}

// RentalEarningLedger 不可篡改的单笔出租收益冻结/结算流水。
type RentalEarningLedger struct {
	ID                  int64      `json:"id"`
	DispatchID          string     `json:"dispatch_id"`
	UsageLogID          *int64     `json:"usage_log_id,omitempty"`
	SellerUserID        int64      `json:"seller_user_id"`
	SellerEmail         string     `json:"seller_email,omitempty"`
	BuyerUserID         int64      `json:"buyer_user_id"`
	RentalAccountID     int64      `json:"rental_account_id"`
	UpstreamAccountID   *int64     `json:"upstream_account_id,omitempty"`
	AccountLabel        string     `json:"account_label,omitempty"`
	Model               string     `json:"model"`
	ServerInputTokens   int        `json:"server_input_tokens"`
	ServerOutputTokens  int        `json:"server_output_tokens"`
	ClaimedInputTokens  int        `json:"claimed_input_tokens"`
	ClaimedOutputTokens int        `json:"claimed_output_tokens"`
	BuyerPaidAmount     float64    `json:"buyer_paid_amount"`
	PlatformFeeRate     float64    `json:"platform_fee_rate"`
	PlatformFeeAmount   float64    `json:"platform_fee_amount"`
	SellerNetAmount     float64    `json:"seller_net_amount"`
	Status              string     `json:"status"`
	UnlockAt            time.Time  `json:"unlock_at"`
	SettledAt           *time.Time `json:"settled_at,omitempty"`
	ForfeitReason       string     `json:"forfeit_reason,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
}

// RentalQualityProbe 降智与暗桩质量检测记录。
type RentalQualityProbe struct {
	ID              int64     `json:"id"`
	RentalAccountID int64     `json:"rental_account_id"`
	ProbeType       string    `json:"probe_type"`
	Model           string    `json:"model"`
	Verdict         string    `json:"verdict"`
	Score           int       `json:"score"`
	ReasonCode      string    `json:"reason_code"`
	TTFTMS          int       `json:"ttft_ms"`
	LatencyMS       int       `json:"latency_ms"`
	CreatedAt       time.Time `json:"created_at"`
}

// RentalRiskEvent 风控告警与审计日志。
type RentalRiskEvent struct {
	ID              int64     `json:"id"`
	SellerUserID    *int64    `json:"seller_user_id,omitempty"`
	BuyerUserID     *int64    `json:"buyer_user_id,omitempty"`
	RentalAccountID *int64    `json:"rental_account_id,omitempty"`
	DispatchID      string    `json:"dispatch_id,omitempty"`
	EventType       string    `json:"event_type"`
	Severity        string    `json:"severity"`
	Detail          string    `json:"detail"`
	CreatedAt       time.Time `json:"created_at"`
}

// RentalDispatchMeta 附加在 OpenAIForwardResult 上，用于计费落账与卖方冻结分成。
type RentalDispatchMeta struct {
	DispatchID          string
	RentalAccountID     int64
	SellerUserID        int64
	Model               string
	ServerInputTokens   int
	ServerOutputTokens  int
	ClaimedInputTokens  int
	ClaimedOutputTokens int
	BuyerIP             string
}

// RentalMarketModelSupply 买方算力市场单模型实时供给摘要。
type RentalMarketModelSupply struct {
	Model                 string  `json:"model"`
	OnlineAccounts        int     `json:"online_accounts"`
	FreeSlots             int     `json:"free_slots"`
	TotalSlots            int     `json:"total_slots"`
	EffectiveRemainingUSD float64 `json:"effective_remaining_usd"`
	AvgTTFTMS             int     `json:"avg_ttft_ms"`
	Congestion            string  `json:"congestion"` // abundant | tight | exhausted
}

// RentalMarketGroupInfo 买方可见的社区出租分组入口信息。
type RentalMarketGroupInfo struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	Description    string  `json:"description"`
	Platform       string  `json:"platform"`
	RateMultiplier float64 `json:"rate_multiplier"`
}

// RentalMarketOverview 买方视角实时算力市场总览（脱敏聚合）。
type RentalMarketOverview struct {
	Enabled                 bool                      `json:"enabled"`
	TotalRentableUSD        float64                   `json:"total_rentable_usd"`
	OnlineAccounts          int                       `json:"online_accounts"`
	HealthyAccounts         int                       `json:"healthy_accounts"`
	FreeSlots               int                       `json:"free_slots"`
	TotalSlots              int                       `json:"total_slots"`
	AvgTTFTMS               int                       `json:"avg_ttft_ms"`
	QualityPassRatePct      float64                   `json:"quality_pass_rate_pct"`
	PlatformFeeRate         float64                   `json:"platform_fee_rate"`
	FreezeHours             int                       `json:"freeze_hours"`
	DefaultGroupRate        float64                   `json:"default_group_rate"`
	CyberImagePolicy        string                    `json:"cyber_image_policy"`
	CyberImageAuditFeeUSD   float64                   `json:"cyber_image_audit_fee_usd"`
	CyberImageMaxCount      int                       `json:"cyber_image_max_count"`
	PaidBalanceOnlyNotice   string                    `json:"paid_balance_only_notice"`
	PrivacyNotice           string                    `json:"privacy_notice"`
	RentalGroups            []RentalMarketGroupInfo   `json:"rental_groups"`
	Models                  []RentalMarketModelSupply `json:"models"`
	UpdatedAt               time.Time                 `json:"updated_at"`
}

// RentalSellerDashboard 卖方视角总览。
type RentalSellerDashboard struct {
	RentalBalance        float64          `json:"rental_balance"`
	RentalFrozenBalance  float64          `json:"rental_frozen_balance"`
	RentalBanned         bool             `json:"rental_banned"`
	TodayEarnedUSD       float64          `json:"today_earned_usd"`
	TotalEarnedUSD       float64          `json:"total_earned_usd"`
	TodayRequests        int64            `json:"today_requests"`
	TotalRequests        int64            `json:"total_requests"`
	PlatformFeeRate      float64          `json:"platform_fee_rate"`
	FreezeHours          int              `json:"freeze_hours"`
	NextUnlockAt         *time.Time       `json:"next_unlock_at,omitempty"`
	Accounts             []RentalAccount  `json:"accounts"`
}

// RentalAdminOverview 管理员全局算力交易大盘。
type RentalAdminOverview struct {
	Settings               TokenRentalSettings `json:"settings"`
	TotalRentableUSD       float64             `json:"total_rentable_usd"`
	OnlineAccounts         int                 `json:"online_accounts"`
	TotalAccounts          int                 `json:"total_accounts"`
	TodayBuyerVolumeUSD    float64             `json:"today_buyer_volume_usd"`
	TodayPlatformFeeUSD    float64             `json:"today_platform_fee_usd"`
	TodaySellerNetUSD      float64             `json:"today_seller_net_usd"`
	TodayRequests          int64               `json:"today_requests"`
	TotalFrozenPoolUSD     float64             `json:"total_frozen_pool_usd"`
	TotalAvailablePoolUSD  float64             `json:"total_available_pool_usd"`
	TotalPlatformFeeAllUSD float64             `json:"total_platform_fee_all_usd"`
	VirtualPoolAccountID   *int64              `json:"virtual_pool_account_id,omitempty"`
	RentalGroups           []RentalMarketGroupInfo `json:"rental_groups"`
}

// RentalAccountUpsertInput 卖方挂牌/更新自有账号配置入参。
type RentalAccountUpsertInput struct {
	SellerUserID       int64    `json:"-"`
	DeviceID           string   `json:"device_id"`
	LocalAccountID     string   `json:"local_account_id"`
	AccountLabel       string   `json:"account_label"`
	Platform           string   `json:"platform"`
	PlanType           string   `json:"plan_type"`
	SupportedModels    []string `json:"supported_models"`
	Status             string   `json:"status"`
	TotalQuotaCap      float64  `json:"total_quota_cap"`
	DailyQuotaCap      float64  `json:"daily_quota_cap"`
	Reserve5hPct       int      `json:"reserve_5h_pct"`
	Reserve7dPct       int      `json:"reserve_7d_pct"`
	MaxConcurrency     int      `json:"max_concurrency"`
	Last5hRemainingPct *float64 `json:"last_5h_remaining_pct,omitempty"`
	Last7dRemainingPct *float64 `json:"last_7d_remaining_pct,omitempty"`
}

// RentalNodeSyncAccount Agent 心跳/同步上报的单账号实时状态。
type RentalNodeSyncAccount struct {
	LocalAccountID     string   `json:"local_account_id"`
	AccountLabel       string   `json:"account_label"`
	PlanType           string   `json:"plan_type"`
	SupportedModels    []string `json:"supported_models"`
	SelfBusy           bool     `json:"self_busy"`
	Last5hRemainingPct *float64 `json:"last_5h_remaining_pct,omitempty"`
	Last7dRemainingPct *float64 `json:"last_7d_remaining_pct,omitempty"`
}

// RentalBootstrapResult 一键初始化虚拟上游账号 + 默认 0.30x 出租分组的结果。
type RentalBootstrapResult struct {
	AccountID       int64   `json:"account_id"`
	AccountName     string  `json:"account_name"`
	GroupID         int64   `json:"group_id"`
	GroupName       string  `json:"group_name"`
	RateMultiplier  float64 `json:"rate_multiplier"`
	CreatedAccount  bool    `json:"created_account"`
	CreatedGroup    bool    `json:"created_group"`
	SyncedNodeCount int     `json:"synced_node_count"`
}

// TokenRentalRepository 定义 Token 出租平台的持久化接口。
type TokenRentalRepository interface {
	UpsertRentalAccount(ctx context.Context, in RentalAccountUpsertInput) (*RentalAccount, error)
	GetRentalAccountByID(ctx context.Context, id int64) (*RentalAccount, error)
	GetRentalAccountByLocalKey(ctx context.Context, sellerUserID int64, deviceID, localAccountID string) (*RentalAccount, error)
	ListSellerRentalAccounts(ctx context.Context, sellerUserID int64) ([]RentalAccount, error)
	CountSellerRentalAccounts(ctx context.Context, sellerUserID int64) (int, error)
	ListAllRentalAccounts(ctx context.Context, statusFilter, search string, limit, offset int) ([]RentalAccount, int64, error)
	UpdateRentalAccountStatus(ctx context.Context, id int64, status, banReason string) error
	DeleteSellerRentalAccount(ctx context.Context, sellerUserID, accountID int64) (archived bool, err error)
	PauseAllSellerAccounts(ctx context.Context, sellerUserID int64) (int64, error)
	UpdateRentalAccountWindowSnapshot(ctx context.Context, id int64, rem5h, rem7d *float64, models []string, planType string) error
	UpdateRentalAccountQuality(ctx context.Context, id int64, qualityStatus string, score int, checkedAt time.Time) error

	RecordFrozenEarningTx(ctx context.Context, ledger *RentalEarningLedger) (bool, error)
	SettleDueFrozenEarnings(ctx context.Context, now time.Time, batchLimit int) (int, float64, error)
	TransferRentalBalanceToPaidTx(ctx context.Context, userID int64, amount float64, operationID, notes string) (*RentalTransferResult, error)
	ForfeitFrozenLedger(ctx context.Context, ledgerID int64, reason string) (*RentalEarningLedger, error)
	SetUserRentalBanned(ctx context.Context, userID int64, banned bool, reason string) error
	SetUserRentalBuyerBanned(ctx context.Context, userID int64, banned bool, reason string) error
	CheckBuyerCyberEligibility(ctx context.Context, buyerUserID int64, lookbackDays int) (blocked bool, reason string, err error)
	RecordBuyerCyberViolation(ctx context.Context, buyerUserID, sellerUserID, rentalAccountID int64, dispatchID, detail string, autoBanThreshold int) (totalHits int, autoBanned bool, err error)
	ChargeBuyerPaidBalanceForImageAudit(ctx context.Context, buyerUserID int64, amount float64, operationID, notes string) (paidAfter float64, err error)

	GetUserRentalSummary(ctx context.Context, userID int64) (*UserRentalBalanceSummary, float64, float64, int64, int64, *time.Time, error)
	ListLedgersBySeller(ctx context.Context, sellerUserID int64, rentalAccountID *int64, status string, limit, offset int) ([]RentalEarningLedger, int64, error)
	ListLedgersByBuyer(ctx context.Context, buyerUserID int64, rentalAccountID *int64, limit, offset int) ([]RentalEarningLedger, int64, error)
	ListAdminLedgers(ctx context.Context, sellerUserID *int64, rentalAccountID *int64, status string, limit, offset int) ([]RentalEarningLedger, int64, error)

	RecordQualityProbe(ctx context.Context, probe *RentalQualityProbe) error
	ListQualityProbes(ctx context.Context, accountID int64, limit int) ([]RentalQualityProbe, error)
	RecordRiskEvent(ctx context.Context, ev *RentalRiskEvent) error
	ListRiskEvents(ctx context.Context, limit int) ([]RentalRiskEvent, error)

	GetAdminAggregateStats(ctx context.Context) (todayBuyer, todayFee, todaySeller float64, todayReqs int64, totalFrozen, totalAvail, totalFeeAll float64, totalAccounts int, err error)
	ListRentalGroups(ctx context.Context) ([]RentalMarketGroupInfo, error)
	FindVirtualPoolAccountID(ctx context.Context) (*int64, error)
	SyncMirroredUpstreamAccount(ctx context.Context, acc *RentalAccount, schedulable bool, defaultGroupRate float64) (int64, error)
	EnsureBootstrapPoolAndGroup(ctx context.Context, defaultRate float64) (*RentalBootstrapResult, error)
}
