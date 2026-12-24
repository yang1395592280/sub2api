package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	SettingKeyLoomexAgentOpsNoticeJSON = "loomex_agent_ops_notice_json"

	loomexAnalyticsCacheTTL         = 30 * time.Second
	loomexSnapshotInterval          = 5 * time.Minute
	loomexSnapshotRetentionDays     = 30
	loomexSecurityEventBufferSize   = 512
	loomexDistEventBufferSize       = 512
	loomexRemoteEventBufferSize     = 512
	loomexSecurityEventRetentionDay = 30
	loomexDistEventRetentionDay     = 60
)

var ErrLoomexAgentInvalidOpsNotice = errors.New("invalid loomex agent ops notice")

// ── Phase 1: Realtime Overview, Online Snapshots & Device Management ──

type LoomexAgentOnlineSnapshot struct {
	SampledAt            time.Time      `json:"sampled_at"`
	OnlineUsers          int            `json:"online_users"`
	OnlineDevices        int            `json:"online_devices"`
	DesktopOnlineDevices int            `json:"desktop_online_devices"`
	MobileOnlineDevices  int            `json:"mobile_online_devices"`
	WSPCCount            int            `json:"ws_pc_count"`
	WSMobileCount        int            `json:"ws_mobile_count"`
	PlatformJSON         map[string]int `json:"platform_breakdown,omitempty"`
	VersionJSON          map[string]int `json:"version_breakdown,omitempty"`
}

type LoomexAgentDeviceAssetSummary struct {
	TotalDevices             int64          `json:"total_devices"`
	TotalUsers               int64          `json:"total_users"`
	NewDevicesToday          int64          `json:"new_devices_today"`
	NewDevices7d             int64          `json:"new_devices_7d"`
	ActiveDevices7d          int64          `json:"active_devices_7d"`
	ActiveDevices30d         int64          `json:"active_devices_30d"`
	DormantDevices14d        int64          `json:"dormant_devices_14d"`
	OSArchBreakdown          map[string]int `json:"os_arch_breakdown"`
	VersionAll7d             map[string]int `json:"version_all_7d"`
	MobileTotalDevices       int64          `json:"mobile_total_devices"`
	MobileTotalUsers         int64          `json:"mobile_total_users"`
	MobileNewDevicesToday    int64          `json:"mobile_new_devices_today"`
	MobileNewDevices7d       int64          `json:"mobile_new_devices_7d"`
	MobileActiveDevicesToday int64          `json:"mobile_active_devices_today"`
	MobileActiveUsersToday   int64          `json:"mobile_active_users_today"`
	MobileActiveDevices7d    int64          `json:"mobile_active_devices_7d"`
	MobileActiveUsers7d      int64          `json:"mobile_active_users_7d"`
	MobileActiveDevices30d   int64          `json:"mobile_active_devices_30d"`
	MobileActiveUsers30d     int64          `json:"mobile_active_users_30d"`
	MobileOSBreakdown        map[string]int `json:"mobile_os_breakdown"`
	MobileVersionAll7d       map[string]int `json:"mobile_version_all_7d"`
}

type LoomexAgentVersionHealth struct {
	LatestVersion       string  `json:"latest_version"`
	LatestCoveragePct   float64 `json:"latest_coverage_pct"`
	LatestOnlineCount   int     `json:"latest_online_count"`
	BelowMinDiscountCnt int     `json:"below_min_discount_count"`
	BelowMinDiscountPct float64 `json:"below_min_discount_pct"`
	OutdatedOnlineCount int     `json:"outdated_online_count"`
}

type LoomexAgentRealtimeOverview struct {
	OnlineStats              *LoomexAgentOnlineStats       `json:"online_stats"`
	Assets                   LoomexAgentDeviceAssetSummary `json:"assets"`
	VersionHealth            LoomexAgentVersionHealth      `json:"version_health"`
	Snapshots                []LoomexAgentOnlineSnapshot   `json:"snapshots"`
	PeakUsers24h             int                           `json:"peak_users_24h"`
	PeakDevices24h           int                           `json:"peak_devices_24h"`
	DesktopOnlineUsers       int                           `json:"desktop_online_users"`
	DesktopOnlineDevices     int                           `json:"desktop_online_devices"`
	MobileOnlineUsers        int                           `json:"mobile_online_users"`
	MobileOnlineDevices      int                           `json:"mobile_online_devices"`
	PeakMobileDevices24h     int                           `json:"peak_mobile_devices_24h"`
	PeakMobileDevicesAllTime int                           `json:"peak_mobile_devices_all_time"`
	PeakMobileAt             *time.Time                    `json:"peak_mobile_at,omitempty"`
	WSPCCount                int                           `json:"ws_pc_count"`
	WSMobileCount            int                           `json:"ws_mobile_count"`
	WSPairedUsers            int                           `json:"ws_paired_users"`
	RemoteSyncUsers          int                           `json:"remote_sync_users"`
}

type LoomexAgentAdminDeviceFilter struct {
	Keyword    string
	OS         string
	Version    string
	OnlineOnly bool
	Page       int
	PageSize   int
}

type LoomexAgentAdminDeviceItem struct {
	ID           int64     `json:"id"`
	UserID       int64     `json:"user_id"`
	UserEmail    string    `json:"user_email"`
	Username     string    `json:"username"`
	DeviceID     string    `json:"device_id"`
	DeviceName   string    `json:"device_name"`
	OS           string    `json:"os"`
	Arch         string    `json:"arch"`
	AppVersion   string    `json:"app_version"`
	LastIP       string    `json:"last_ip"`
	HardwareHash string    `json:"hardware_hash,omitempty"`
	Online       bool      `json:"online"`
	WSConnected  bool      `json:"ws_connected"`
	LastSeenAt   time.Time `json:"last_seen_at"`
	CreatedAt    time.Time `json:"created_at"`
}

// ── Phase 2: Growth, Retention, Subsidy ROI & Efficiency ──

type LoomexAgentFunnelStep struct {
	Key        string  `json:"key"`
	Label      string  `json:"label"`
	Users      int64   `json:"users"`
	RatePct    float64 `json:"rate_pct"`
	PrevPct    float64 `json:"prev_pct"`
	SubCaption string  `json:"sub_caption,omitempty"`
}

type LoomexAgentRetentionCohort struct {
	CohortDate string  `json:"cohort_date"`
	NewUsers   int64   `json:"new_users"`
	D1Pct      float64 `json:"d1_pct"`
	D3Pct      float64 `json:"d3_pct"`
	D7Pct      float64 `json:"d7_pct"`
	D14Pct     float64 `json:"d14_pct"`
	D30Pct     float64 `json:"d30_pct"`
	D1Count    int64   `json:"d1_count"`
	D3Count    int64   `json:"d3_count"`
	D7Count    int64   `json:"d7_count"`
	D14Count   int64   `json:"d14_count"`
	D30Count   int64   `json:"d30_count"`
}

type LoomexAgentHeatmapCell struct {
	DayOfWeek int   `json:"day_of_week"` // 0=Sun .. 6=Sat
	Hour      int   `json:"hour"`        // 0..23
	Requests  int64 `json:"requests"`
	Users     int64 `json:"users"`
}

type LoomexAgentChurnRiskUser struct {
	UserID         int64     `json:"user_id"`
	Email          string    `json:"email"`
	Username       string    `json:"username"`
	Prev14dCost    float64   `json:"prev_14d_cost"`
	Prev14dReqs    int64     `json:"prev_14d_requests"`
	Recent3dApp    float64   `json:"recent_3d_app_cost"`
	Recent3dOther  float64   `json:"recent_3d_other_cost"`
	LastAppSeenAt  time.Time `json:"last_app_seen_at"`
	InactiveDays   int       `json:"inactive_days"`
	MigratedToAPI  bool      `json:"migrated_to_api"`
}

type LoomexAgentGrowthAnalytics struct {
	StartDate     string                       `json:"start_date"`
	EndDate       string                       `json:"end_date"`
	Days          int                          `json:"days"`
	DAU           int64                        `json:"dau"`
	WAU           int64                        `json:"wau"`
	MAU           int64                        `json:"mau"`
	StickinessPct float64                      `json:"stickiness_pct"` // DAU / MAU * 100
	NewAppUsers   int64                        `json:"new_app_users"`
	Funnel        []LoomexAgentFunnelStep      `json:"funnel"`
	Cohorts       []LoomexAgentRetentionCohort `json:"cohorts"`
	Heatmap       []LoomexAgentHeatmapCell     `json:"heatmap"`
	ChurnRisks    []LoomexAgentChurnRiskUser   `json:"churn_risks"`
}

type LoomexAgentWalletCostBreakdown struct {
	PaidCost         float64 `json:"paid_cost"`
	WelfareCost      float64 `json:"welfare_cost"`
	SubscriptionCost float64 `json:"subscription_cost"`
	LegacyBalance    float64 `json:"legacy_balance_cost"`
	PaidSharePct     float64 `json:"paid_share_pct"`
	WelfareSharePct  float64 `json:"welfare_share_pct"`
	SubSharePct      float64 `json:"subscription_share_pct"`
}

type LoomexAgentSubsidyROI struct {
	EvaluatedUsers      int64   `json:"evaluated_users"`
	AvgDailyCostBefore  float64 `json:"avg_daily_cost_before"`
	AvgDailyCostAfter   float64 `json:"avg_daily_cost_after"`
	IncrementalSpend7d  float64 `json:"incremental_spend_7d"`
	DiscountSubsidy7d   float64 `json:"discount_subsidy_7d"`
	ROIMultiplier       float64 `json:"roi_multiplier"` // incremental spend per $1 subsidy
	UpliftPct           float64 `json:"uplift_pct"`
	DiscountedReqCount  int64   `json:"discounted_requests"`
	FullPriceReqCount   int64   `json:"full_price_requests"`
	EffectiveDiscountRt float64 `json:"effective_discount_rate"`
}

type LoomexAgentEfficiencyMetrics struct {
	AppCacheHitPct       float64 `json:"app_cache_hit_pct"`
	NonAppCacheHitPct    float64 `json:"non_app_cache_hit_pct"`
	AppAvgTTFTMs         float64 `json:"app_avg_ttft_ms"`
	NonAppAvgTTFTMs      float64 `json:"non_app_avg_ttft_ms"`
	AppAvgDurationMs     float64 `json:"app_avg_duration_ms"`
	NonAppAvgDurationMs  float64 `json:"non_app_avg_duration_ms"`
	AppCacheReadTokens   int64   `json:"app_cache_read_tokens"`
	AppInputTotalTokens  int64   `json:"app_input_total_tokens"`
	AppAvgCostPerRequest float64 `json:"app_avg_cost_per_request"`
}

type LoomexAgentDailyModelPoint struct {
	Date   string             `json:"date"`
	Models map[string]float64 `json:"models"`
}

// ── Phase 3: Invite Funnel & Anti-Fraud Risk Center ──

type LoomexAgentInviteReasonStat struct {
	Reason string `json:"reason"`
	Count  int64  `json:"count"`
}

type LoomexAgentInviteKOCItem struct {
	UserID          int64   `json:"user_id"`
	Email           string  `json:"email"`
	Username        string  `json:"username"`
	GrantedCount    int64   `json:"granted_count"`
	BlockedCount    int64   `json:"blocked_count"`
	RevokedCount    int64   `json:"revoked_count"`
	TotalRewardAmt  float64 `json:"total_reward_amount"`
	InviteeTotalUse float64 `json:"invitee_total_spend"`
}

type LoomexAgentInviteDailyPoint struct {
	Date    string `json:"date"`
	Granted int64  `json:"granted"`
	Blocked int64  `json:"blocked"`
	Revoked int64  `json:"revoked"`
}

type LoomexAgentInviteAnalytics struct {
	Days               int                           `json:"days"`
	StartDate          string                        `json:"start_date"`
	EndDate            string                        `json:"end_date"`
	TotalBoundInvitees int64                         `json:"total_bound_invitees"`
	InstalledInvitees  int64                         `json:"installed_invitees"`
	GrantedCount       int64                         `json:"granted_count"`
	BlockedCount       int64                         `json:"blocked_count"`
	RevokedCount       int64                         `json:"revoked_count"`
	PaidInvitees       int64                         `json:"paid_invitees"`
	TotalRewardAmount  float64                       `json:"total_reward_amount"`
	VMBlockedCount     int64                         `json:"vm_blocked_count"`
	Funnel             []LoomexAgentFunnelStep       `json:"funnel"`
	Daily              []LoomexAgentInviteDailyPoint `json:"daily"`
	BlockReasons       []LoomexAgentInviteReasonStat `json:"block_reasons"`
	TopInviters        []LoomexAgentInviteKOCItem    `json:"top_inviters"`
}

type LoomexAgentSecurityEvent struct {
	EventType  string
	Reason     string
	UserID     int64
	DeviceID   string
	IP         string
	AppVersion string
	UserAgent  string
	CreatedAt  time.Time
}

type LoomexAgentRiskDailyPoint struct {
	Date            string `json:"date"`
	TotalBlocked    int64  `json:"total_blocked"`
	ExternalClient  int64  `json:"external_client"`
	SignatureFailed int64  `json:"signature_failed"`
	ControlRejected int64  `json:"control_rejected"`
}

type LoomexAgentRiskReasonItem struct {
	EventType string `json:"event_type"`
	Reason    string `json:"reason"`
	Count     int64  `json:"count"`
}

type LoomexAgentRiskTopActor struct {
	UserID    int64     `json:"user_id"`
	Email     string    `json:"email"`
	IP        string    `json:"ip"`
	HitCount  int64     `json:"hit_count"`
	TopReason string    `json:"top_reason"`
	LastHitAt time.Time `json:"last_hit_at"`
}

type LoomexAgentSharedHardwareRisk struct {
	HardwareHash string    `json:"hardware_hash"`
	AccountCount int64     `json:"account_count"`
	DeviceCount  int64     `json:"device_count"`
	UserEmails   []string  `json:"user_emails"`
	LastSeenAt   time.Time `json:"last_seen_at"`
}

type LoomexAgentMultiDeviceUserRisk struct {
	UserID           int64     `json:"user_id"`
	Email            string    `json:"email"`
	Username         string    `json:"username"`
	TotalDevices     int64     `json:"total_devices"`
	ActiveDevices7d  int64     `json:"active_devices_7d"`
	DistinctIPs7d    int64     `json:"distinct_ips_7d"`
	OnlineNow        int       `json:"online_now"`
	LastSeenAt       time.Time `json:"last_seen_at"`
}

type LoomexAgentRiskAnalytics struct {
	Days               int                              `json:"days"`
	StartDate          string                           `json:"start_date"`
	EndDate            string                           `json:"end_date"`
	TotalSecurityHits  int64                            `json:"total_security_hits"`
	ExternalClientHits int64                            `json:"external_client_hits"`
	SignatureFailHits  int64                            `json:"signature_fail_hits"`
	SharedHardwareCnt  int64                            `json:"shared_hardware_count"`
	MultiDeviceUserCnt int64                            `json:"multi_device_user_count"`
	Daily              []LoomexAgentRiskDailyPoint      `json:"daily"`
	TopReasons         []LoomexAgentRiskReasonItem      `json:"top_reasons"`
	TopActors          []LoomexAgentRiskTopActor        `json:"top_actors"`
	SharedHardwares    []LoomexAgentSharedHardwareRisk  `json:"shared_hardwares"`
	MultiDeviceUsers   []LoomexAgentMultiDeviceUserRisk `json:"multi_device_users"`
}

// ── Phase 4: Remote Sync, OTA/Release Distribution, Feedback & Plugin Ecosystem + Ops Notice ──

type LoomexAgentDistributionEvent struct {
	Kind           string
	Platform       string
	Version        string
	RuntimeVersion string
	IP             string
	CreatedAt      time.Time
}

type LoomexAgentRemoteDailyPoint struct {
	Date           string `json:"date"`
	PromptCmds     int64  `json:"prompt_cmds"`
	ApprovalCmds   int64  `json:"approval_cmds"`
	TaskCmds       int64  `json:"task_cmds"`
	OtherCmds      int64  `json:"other_cmds"`
	SignalL1       int64  `json:"signal_l1"`
	SignalL2       int64  `json:"signal_l2"`
	SignalL3       int64  `json:"signal_l3"`
	PreviewUploads int64  `json:"preview_uploads"`
}

type LoomexAgentDistributionBreakdown struct {
	Kind           string `json:"kind"`
	Platform       string `json:"platform"`
	Version        string `json:"version"`
	RuntimeVersion string `json:"runtime_version"`
	Count          int64  `json:"count"`
}

type LoomexAgentDistributionDailyPoint struct {
	Date         string `json:"date"`
	ReleaseCheck int64  `json:"release_check"`
	OTAManifest  int64  `json:"ota_manifest"`
	OTAAsset     int64  `json:"ota_asset"`
}

type LoomexAgentFeedbackVersionBug struct {
	AppVersion string `json:"app_version"`
	BugCount   int64  `json:"bug_count"`
	TotalCount int64  `json:"total_count"`
}

type LoomexAgentFeedbackQualitySummary struct {
	TotalCount        int64                           `json:"total_count"`
	PendingCount      int64                           `json:"pending_count"`
	ResolvedCount     int64                           `json:"resolved_count"`
	ResolutionRatePct float64                         `json:"resolution_rate_pct"`
	AvgResponseHours  float64                         `json:"avg_response_hours"`
	CategoryCounts    map[string]int64                `json:"category_counts"`
	TopBugVersions    []LoomexAgentFeedbackVersionBug `json:"top_bug_versions"`
}

type LoomexAgentPluginAuthorStat struct {
	AuthorUserID int64  `json:"author_user_id"`
	AuthorName   string `json:"author_name"`
	PluginCount  int64  `json:"plugin_count"`
	Downloads    int64  `json:"downloads"`
}

type LoomexAgentPluginEcosystemSummary struct {
	TotalPlugins     int64                         `json:"total_plugins"`
	PublishedCount   int64                         `json:"published_count"`
	BannedCount      int64                         `json:"banned_count"`
	FeaturedCount    int64                         `json:"featured_count"`
	TotalDownloads   int64                         `json:"total_downloads"`
	OpenReportsCount int64                         `json:"open_reports_count"`
	TierCounts       map[string]int64              `json:"tier_counts"`
	SourceCounts     map[string]int64              `json:"source_counts"`
	TopAuthors       []LoomexAgentPluginAuthorStat `json:"top_authors"`
}

type LoomexAgentEcosystemAnalytics struct {
	Days              int                                 `json:"days"`
	StartDate         string                              `json:"start_date"`
	EndDate           string                              `json:"end_date"`
	WSPCCount         int                                 `json:"ws_pc_count"`
	WSMobileCount     int                                 `json:"ws_mobile_count"`
	WSPairedUsers     int                                 `json:"ws_paired_users"`
	RemoteDaily       []LoomexAgentRemoteDailyPoint       `json:"remote_daily"`
	RemoteTotals      LoomexAgentRemoteDailyPoint         `json:"remote_totals"`
	DistributionDaily []LoomexAgentDistributionDailyPoint `json:"distribution_daily"`
	DistributionTop   []LoomexAgentDistributionBreakdown  `json:"distribution_top"`
	FeedbackQuality   LoomexAgentFeedbackQualitySummary   `json:"feedback_quality"`
	PluginEcosystem   LoomexAgentPluginEcosystemSummary   `json:"plugin_ecosystem"`
}

// LoomexAgentOpsNotice represents admin-configured client announcements & version upgrade policies,
// piggybacked onto /api/v1/agent/heartbeat responses as an optional field.
type LoomexAgentOpsNotice struct {
	NoticeEnabled     bool   `json:"notice_enabled"`
	NoticeID          string `json:"notice_id"`
	NoticeLevel       string `json:"notice_level"` // "info" | "warning" | "critical"
	NoticeTitle       string `json:"notice_title"`
	NoticeBody        string `json:"notice_body"`
	NoticeLinkURL     string `json:"notice_link_url"`
	NoticeLinkText    string `json:"notice_link_text"`
	MinRecommendVer   string `json:"min_recommend_version"`
	MinForceUpgradeVer string `json:"min_force_upgrade_version"`
	UpgradeMessage    string `json:"upgrade_message"`
	UpdatedAt         string `json:"updated_at,omitempty"`
}

// LoomexAgentAnalyticsRepository is an optional interface implemented by *loomexAgentRepository
// so existing mock repositories in unit tests remain unaffected.
type LoomexAgentAnalyticsRepository interface {
	SaveOnlineSnapshot(ctx context.Context, snap LoomexAgentOnlineSnapshot) error
	ListOnlineSnapshots(ctx context.Context, since time.Time, limit int) ([]LoomexAgentOnlineSnapshot, error)
	GetAllTimeMobileOnlinePeak(ctx context.Context) (int, *time.Time, error)
	CleanupOldOnlineSnapshots(ctx context.Context, olderThan time.Time) error
	GetDeviceAssetSummary(ctx context.Context, now time.Time) (LoomexAgentDeviceAssetSummary, error)
	ListAllDevicesAdmin(ctx context.Context, filter LoomexAgentAdminDeviceFilter, onlineKeys map[string]bool) ([]LoomexAgentAdminDeviceItem, int64, error)

	GetGrowthAnalytics(ctx context.Context, startTime, endTime time.Time, tzName string, days int) (*LoomexAgentGrowthAnalytics, error)
	EnrichUsageAnalytics(ctx context.Context, analytics *LoomexAgentUsageAnalytics, startTime, endTime time.Time, tzName string) error

	GetInviteAnalytics(ctx context.Context, startTime, endTime time.Time, tzName string, days int) (*LoomexAgentInviteAnalytics, error)
	InsertSecurityEvent(ctx context.Context, ev LoomexAgentSecurityEvent) error
	CleanupOldSecurityEvents(ctx context.Context, olderThan time.Time) error
	GetRiskAnalytics(ctx context.Context, startTime, endTime time.Time, tzName string, days int, onlineByUser map[int64]int) (*LoomexAgentRiskAnalytics, error)

	InsertDistributionEvent(ctx context.Context, ev LoomexAgentDistributionEvent) error
	CleanupOldDistributionEvents(ctx context.Context, olderThan time.Time) error
	IncrementRemoteDailyStat(ctx context.Context, statDate time.Time, field string) error
	GetEcosystemAnalytics(ctx context.Context, startTime, endTime time.Time, tzName string, days int) (*LoomexAgentEcosystemAnalytics, error)
}

type analyticsCacheEntry struct {
	payload   any
	expiresAt time.Time
}

type loomexAnalyticsRuntime struct {
	cacheMu sync.RWMutex
	cache   map[string]analyticsCacheEntry

	opsNoticeMu       sync.RWMutex
	cachedOpsNotice   *LoomexAgentOpsNotice
	cachedOpsNoticeAt time.Time

	secCh    chan LoomexAgentSecurityEvent
	distCh   chan LoomexAgentDistributionEvent
	remoteCh chan string
	started  sync.Once
}

func (s *LoomexAgentService) analyticsRT() *loomexAnalyticsRuntime {
	s.analyticsOnce.Do(func() {
		s.analyticsState = &loomexAnalyticsRuntime{
			cache:    make(map[string]analyticsCacheEntry),
			secCh:    make(chan LoomexAgentSecurityEvent, loomexSecurityEventBufferSize),
			distCh:   make(chan LoomexAgentDistributionEvent, loomexDistEventBufferSize),
			remoteCh: make(chan string, loomexRemoteEventBufferSize),
		}
	})
	return s.analyticsState
}

func (s *LoomexAgentService) analyticsRepo() LoomexAgentAnalyticsRepository {
	if s == nil || s.repo == nil {
		return nil
	}
	r, _ := s.repo.(LoomexAgentAnalyticsRepository)
	return r
}

// StartAnalyticsBackgroundWorkers lazily starts the periodic online snapshot sampler
// and async telemetry flushers once when a real analytics repository is available.
func (s *LoomexAgentService) StartAnalyticsBackgroundWorkers() {
	repo := s.analyticsRepo()
	if repo == nil {
		return
	}
	rt := s.analyticsRT()
	rt.started.Do(func() {
		go s.runAnalyticsEventWorker(repo, rt)
		go s.runOnlineSnapshotLoop(repo)
	})
}

func (s *LoomexAgentService) runAnalyticsEventWorker(repo LoomexAgentAnalyticsRepository, rt *loomexAnalyticsRuntime) {
	for {
		select {
		case ev := <-rt.secCh:
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = repo.InsertSecurityEvent(ctx, ev)
			cancel()
		case ev := <-rt.distCh:
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = repo.InsertDistributionEvent(ctx, ev)
			cancel()
		case field := <-rt.remoteCh:
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = repo.IncrementRemoteDailyStat(ctx, time.Now().UTC(), field)
			cancel()
		}
	}
}

func (s *LoomexAgentService) runOnlineSnapshotLoop(repo LoomexAgentAnalyticsRepository) {
	// Capture an initial snapshot shortly after startup so charts have data immediately.
	time.Sleep(10 * time.Second)
	s.captureOnlineSnapshot(repo)

	ticker := time.NewTicker(loomexSnapshotInterval)
	defer ticker.Stop()
	cleanupCounter := 0
	for range ticker.C {
		s.captureOnlineSnapshot(repo)
		cleanupCounter++
		// Cleanup old snapshots & telemetry once every ~6 hours (72 * 5m).
		if cleanupCounter >= 72 {
			cleanupCounter = 0
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			now := time.Now().UTC()
			_ = repo.CleanupOldOnlineSnapshots(ctx, now.AddDate(0, 0, -loomexSnapshotRetentionDays))
			_ = repo.CleanupOldSecurityEvents(ctx, now.AddDate(0, 0, -loomexSecurityEventRetentionDay))
			_ = repo.CleanupOldDistributionEvents(ctx, now.AddDate(0, 0, -loomexDistEventRetentionDay))
			cancel()
		}
	}
}

func (s *LoomexAgentService) captureOnlineSnapshot(repo LoomexAgentAnalyticsRepository) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stats, err := s.GetOnlineStats(ctx)
	if err != nil || stats == nil {
		return
	}
	wsPC, wsMobile, _ := s.GetRemoteWSStats()
	_ = repo.SaveOnlineSnapshot(ctx, LoomexAgentOnlineSnapshot{
		SampledAt:     time.Now().UTC(),
		OnlineUsers:   stats.OnlineUsers,
		OnlineDevices: stats.OnlineDevices,
		WSPCCount:     wsPC,
		WSMobileCount: wsMobile,
		PlatformJSON:  stats.PlatformBreakdown,
		VersionJSON:   stats.VersionBreakdown,
	})
}

func (s *LoomexAgentService) RecordSecurityEvent(ev LoomexAgentSecurityEvent) {
	if s == nil || s.analyticsRepo() == nil {
		return
	}
	s.StartAnalyticsBackgroundWorkers()
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	if len(ev.UserAgent) > 500 {
		ev.UserAgent = ev.UserAgent[:500]
	}
	if len(ev.Reason) > 120 {
		ev.Reason = ev.Reason[:120]
	}
	rt := s.analyticsRT()
	select {
	case rt.secCh <- ev:
	default:
		// Drop silently when buffer is full so request latency is never affected.
	}
}

func (s *LoomexAgentService) RecordDistributionEvent(ev LoomexAgentDistributionEvent) {
	if s == nil || s.analyticsRepo() == nil {
		return
	}
	s.StartAnalyticsBackgroundWorkers()
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	rt := s.analyticsRT()
	select {
	case rt.distCh <- ev:
	default:
	}
}

func (s *LoomexAgentService) RecordRemoteMetric(field string) {
	if s == nil || s.analyticsRepo() == nil || strings.TrimSpace(field) == "" {
		return
	}
	s.StartAnalyticsBackgroundWorkers()
	rt := s.analyticsRT()
	select {
	case rt.remoteCh <- field:
	default:
	}
}

func (s *LoomexAgentService) getCachedAnalytics(key string, forceRefresh bool) (any, bool) {
	if forceRefresh || s == nil {
		return nil, false
	}
	rt := s.analyticsRT()
	rt.cacheMu.RLock()
	entry, ok := rt.cache[key]
	rt.cacheMu.RUnlock()
	if !ok || time.Now().After(entry.expiresAt) {
		return nil, false
	}
	return entry.payload, true
}

func (s *LoomexAgentService) setCachedAnalytics(key string, payload any) {
	if s == nil {
		return
	}
	rt := s.analyticsRT()
	rt.cacheMu.Lock()
	if len(rt.cache) > 64 {
		now := time.Now()
		for k, v := range rt.cache {
			if now.After(v.expiresAt) {
				delete(rt.cache, k)
			}
		}
	}
	rt.cache[key] = analyticsCacheEntry{
		payload:   payload,
		expiresAt: time.Now().Add(loomexAnalyticsCacheTTL),
	}
	rt.cacheMu.Unlock()
}

// GetRemoteWSStats returns live counts of connected PC and Mobile WebSocket clients and paired users.
func (s *LoomexAgentService) GetRemoteWSStats() (pcCount int, mobileCount int, pairedUsers int) {
	if s == nil || s.remoteHub == nil {
		return 0, 0, 0
	}
	hub := s.remoteHub
	hub.mu.RLock()
	defer hub.mu.RUnlock()
	for _, userClients := range hub.clients {
		hasPC := false
		hasMobile := false
		for _, cl := range userClients {
			if cl.Role == "pc" {
				pcCount++
				hasPC = true
			} else {
				mobileCount++
				hasMobile = true
			}
		}
		if hasPC && hasMobile {
			pairedUsers++
		}
	}
	return pcCount, mobileCount, pairedUsers
}

// OnlineWSDeviceKeySet returns "userID:deviceID" keys currently connected via PC remote WebSocket.
func (s *LoomexAgentService) OnlineWSDeviceKeySet() map[string]bool {
	out := make(map[string]bool)
	if s == nil || s.remoteHub == nil {
		return out
	}
	hub := s.remoteHub
	hub.mu.RLock()
	defer hub.mu.RUnlock()
	for userID, userClients := range hub.clients {
		for _, cl := range userClients {
			if cl.DeviceID != "" {
				out[fmt.Sprintf("%d:%s", userID, cl.DeviceID)] = true
			}
		}
	}
	return out
}

// KickUserDevice forcibly revokes all active agent sessions for the given (userID, deviceID).
func (s *LoomexAgentService) KickUserDevice(ctx context.Context, userID int64, deviceID string) (int, error) {
	deviceID = strings.TrimSpace(deviceID)
	if userID <= 0 || deviceID == "" {
		return 0, ErrLoomexAgentDeviceNotFound
	}
	revoked := 0
	onlineKey := fmt.Sprintf("%d:%s", userID, deviceID)
	s.removeOnlineKey(ctx, onlineKey)

	if s.redis != nil {
		userKey := fmt.Sprintf("%s%d", redisKeyLoomexAgentUserSessionPrefix, userID)
		tokens, err := s.redis.ZRange(ctx, userKey, 0, -1).Result()
		if err == nil {
			for _, tok := range tokens {
				rec, err := s.loadSession(ctx, tok)
				if err == nil && rec != nil && rec.DeviceID == deviceID {
					s.deleteSession(ctx, rec)
					revoked++
				}
			}
		}
		return revoked, nil
	}

	s.memMu.Lock()
	var toDelete []*loomexAgentSessionRecord
	for _, tok := range s.memUserTokens[userID] {
		if rec, ok := s.memSessions[tok]; ok && rec.DeviceID == deviceID {
			cp := *rec
			toDelete = append(toDelete, &cp)
		}
	}
	s.memMu.Unlock()
	for _, rec := range toDelete {
		s.deleteSession(ctx, rec)
		revoked++
	}
	return revoked, nil
}

// GetRealtimeOverview aggregates live online stats, 24h/7d snapshot series, device assets, and version health.
func (s *LoomexAgentService) GetRealtimeOverview(ctx context.Context, hours int) (*LoomexAgentRealtimeOverview, error) {
	if hours <= 0 || hours > 168 {
		hours = 24
	}
	s.StartAnalyticsBackgroundWorkers()

	onlineStats, err := s.GetOnlineStats(ctx)
	if err != nil {
		return nil, err
	}
	wsPC, wsMobile, wsPaired := s.GetRemoteWSStats()
	wsDeviceSet := s.OnlineWSDeviceKeySet()
	for i := range onlineStats.Devices {
		key := fmt.Sprintf("%d:%s", onlineStats.Devices[i].UserID, onlineStats.Devices[i].DeviceID)
		onlineStats.Devices[i].WSConnected = wsDeviceSet[key]
	}

	effectiveMobileOnline := onlineStats.MobileOnlineDevices
	if wsMobile > effectiveMobileOnline {
		effectiveMobileOnline = wsMobile
	}
	out := &LoomexAgentRealtimeOverview{
		OnlineStats:              onlineStats,
		Snapshots:                []LoomexAgentOnlineSnapshot{},
		PeakUsers24h:             onlineStats.OnlineUsers,
		PeakDevices24h:           onlineStats.OnlineDevices,
		DesktopOnlineUsers:       onlineStats.DesktopOnlineUsers,
		DesktopOnlineDevices:     onlineStats.DesktopOnlineDevices,
		MobileOnlineUsers:        onlineStats.MobileOnlineUsers,
		MobileOnlineDevices:      effectiveMobileOnline,
		PeakMobileDevices24h:     effectiveMobileOnline,
		PeakMobileDevicesAllTime: effectiveMobileOnline,
		WSPCCount:                wsPC,
		WSMobileCount:            wsMobile,
		WSPairedUsers:            wsPaired,
		RemoteSyncUsers:          len(wsDeviceSet),
	}

	if repo := s.analyticsRepo(); repo != nil {
		now := time.Now().UTC()
		if assets, err := repo.GetDeviceAssetSummary(ctx, now); err == nil {
			out.Assets = assets
		}
		since := now.Add(-time.Duration(hours) * time.Hour)
		if snaps, err := repo.ListOnlineSnapshots(ctx, since, 500); err == nil {
			out.Snapshots = snaps
			for _, sn := range snaps {
				if sn.OnlineUsers > out.PeakUsers24h {
					out.PeakUsers24h = sn.OnlineUsers
				}
				if sn.OnlineDevices > out.PeakDevices24h {
					out.PeakDevices24h = sn.OnlineDevices
				}
				mCnt := sn.MobileOnlineDevices
				if sn.WSMobileCount > mCnt {
					mCnt = sn.WSMobileCount
				}
				if mCnt > out.PeakMobileDevices24h {
					out.PeakMobileDevices24h = mCnt
				}
			}
		}
		if peakMobile, peakAt, err := repo.GetAllTimeMobileOnlinePeak(ctx); err == nil {
			if peakMobile > out.PeakMobileDevicesAllTime {
				out.PeakMobileDevicesAllTime = peakMobile
				out.PeakMobileAt = peakAt
			} else if out.PeakMobileDevicesAllTime > 0 && out.PeakMobileAt == nil {
				t := now
				out.PeakMobileAt = &t
			}
		}
	}

	// Append current live point so the chart always ends at "now".
	out.Snapshots = append(out.Snapshots, LoomexAgentOnlineSnapshot{
		SampledAt:            time.Now().UTC(),
		OnlineUsers:          onlineStats.OnlineUsers,
		OnlineDevices:        onlineStats.OnlineDevices,
		DesktopOnlineDevices: onlineStats.DesktopOnlineDevices,
		MobileOnlineDevices:  effectiveMobileOnline,
		WSPCCount:            wsPC,
		WSMobileCount:        wsMobile,
	})

	// Compute version health against cached latest release (best-effort, non-blocking fallback).
	latestVer := s.peekCachedLatestVersion()
	settings := onlineStats.Settings
	vh := LoomexAgentVersionHealth{LatestVersion: latestVer}
	if onlineStats.OnlineDevices > 0 {
		for _, d := range onlineStats.Devices {
			if latestVer != "" && meetsLoomexAgentMinVersion(d.AppVersion, latestVer) {
				vh.LatestOnlineCount++
			} else if latestVer != "" {
				vh.OutdatedOnlineCount++
			}
			if settings.MinDiscountVersion != "" && !meetsLoomexAgentMinVersion(d.AppVersion, settings.MinDiscountVersion) {
				vh.BelowMinDiscountCnt++
			}
		}
		total := float64(onlineStats.OnlineDevices)
		vh.LatestCoveragePct = (float64(vh.LatestOnlineCount) / total) * 100
		vh.BelowMinDiscountPct = (float64(vh.BelowMinDiscountCnt) / total) * 100
	}
	out.VersionHealth = vh
	return out, nil
}

func (s *LoomexAgentService) peekCachedLatestVersion() string {
	if s == nil {
		return ""
	}
	s.releaseCacheMu.RLock()
	rel := s.cachedRelease
	s.releaseCacheMu.RUnlock()
	if rel != nil && strings.TrimSpace(rel.Version) != "" {
		return strings.TrimSpace(rel.Version)
	}
	// Trigger async warm-up if cache empty so next poll has latest version without delaying admin UI.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		_, _ = s.GetLatestRelease(ctx, false)
	}()
	return ""
}

func (s *LoomexAgentService) ListAllDevicesAdmin(ctx context.Context, filter LoomexAgentAdminDeviceFilter) ([]LoomexAgentAdminDeviceItem, int64, error) {
	repo := s.analyticsRepo()
	if repo == nil {
		return []LoomexAgentAdminDeviceItem{}, 0, nil
	}
	onlineSet := s.onlineDeviceKeySet(ctx)
	wsSet := s.OnlineWSDeviceKeySet()
	items, total, err := repo.ListAllDevicesAdmin(ctx, filter, onlineSet)
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		key := fmt.Sprintf("%d:%s", items[i].UserID, items[i].DeviceID)
		items[i].Online = onlineSet[key]
		items[i].WSConnected = wsSet[key]
	}
	return items, total, nil
}

func (s *LoomexAgentService) GetGrowthAnalytics(ctx context.Context, startTime, endTime time.Time, tzName string, days int, forceRefresh bool) (*LoomexAgentGrowthAnalytics, error) {
	cacheKey := fmt.Sprintf("growth:%s:%s:%s:%d", startTime.Format(time.RFC3339), endTime.Format(time.RFC3339), tzName, days)
	if cached, ok := s.getCachedAnalytics(cacheKey, forceRefresh); ok {
		if out, ok2 := cached.(*LoomexAgentGrowthAnalytics); ok2 {
			return out, nil
		}
	}
	repo := s.analyticsRepo()
	if repo == nil {
		return &LoomexAgentGrowthAnalytics{
			StartDate:  startTime.Format("2006-01-02"),
			EndDate:    endTime.Add(-24 * time.Hour).Format("2006-01-02"),
			Days:       days,
			Funnel:     []LoomexAgentFunnelStep{},
			Cohorts:    []LoomexAgentRetentionCohort{},
			Heatmap:    []LoomexAgentHeatmapCell{},
			ChurnRisks: []LoomexAgentChurnRiskUser{},
		}, nil
	}
	out, err := repo.GetGrowthAnalytics(ctx, startTime, endTime, tzName, days)
	if err != nil {
		return nil, err
	}
	s.setCachedAnalytics(cacheKey, out)
	return out, nil
}

func (s *LoomexAgentService) GetInviteAnalytics(ctx context.Context, startTime, endTime time.Time, tzName string, days int, forceRefresh bool) (*LoomexAgentInviteAnalytics, error) {
	cacheKey := fmt.Sprintf("invite:%s:%s:%s:%d", startTime.Format(time.RFC3339), endTime.Format(time.RFC3339), tzName, days)
	if cached, ok := s.getCachedAnalytics(cacheKey, forceRefresh); ok {
		if out, ok2 := cached.(*LoomexAgentInviteAnalytics); ok2 {
			return out, nil
		}
	}
	repo := s.analyticsRepo()
	if repo == nil {
		return &LoomexAgentInviteAnalytics{
			Days:         days,
			StartDate:    startTime.Format("2006-01-02"),
			EndDate:      endTime.Add(-24 * time.Hour).Format("2006-01-02"),
			Funnel:       []LoomexAgentFunnelStep{},
			Daily:        []LoomexAgentInviteDailyPoint{},
			BlockReasons: []LoomexAgentInviteReasonStat{},
			TopInviters:  []LoomexAgentInviteKOCItem{},
		}, nil
	}
	out, err := repo.GetInviteAnalytics(ctx, startTime, endTime, tzName, days)
	if err != nil {
		return nil, err
	}
	s.setCachedAnalytics(cacheKey, out)
	return out, nil
}

func (s *LoomexAgentService) GetRiskAnalytics(ctx context.Context, startTime, endTime time.Time, tzName string, days int, forceRefresh bool) (*LoomexAgentRiskAnalytics, error) {
	cacheKey := fmt.Sprintf("risk:%s:%s:%s:%d", startTime.Format(time.RFC3339), endTime.Format(time.RFC3339), tzName, days)
	if cached, ok := s.getCachedAnalytics(cacheKey, forceRefresh); ok {
		if out, ok2 := cached.(*LoomexAgentRiskAnalytics); ok2 {
			return out, nil
		}
	}
	repo := s.analyticsRepo()
	if repo == nil {
		return &LoomexAgentRiskAnalytics{
			Days:             days,
			StartDate:        startTime.Format("2006-01-02"),
			EndDate:          endTime.Add(-24 * time.Hour).Format("2006-01-02"),
			Daily:            []LoomexAgentRiskDailyPoint{},
			TopReasons:       []LoomexAgentRiskReasonItem{},
			TopActors:        []LoomexAgentRiskTopActor{},
			SharedHardwares:  []LoomexAgentSharedHardwareRisk{},
			MultiDeviceUsers: []LoomexAgentMultiDeviceUserRisk{},
		}, nil
	}
	onlineByUser := make(map[int64]int)
	if stats, err := s.GetOnlineStats(ctx); err == nil && stats != nil {
		for _, d := range stats.Devices {
			onlineByUser[d.UserID]++
		}
	}
	out, err := repo.GetRiskAnalytics(ctx, startTime, endTime, tzName, days, onlineByUser)
	if err != nil {
		return nil, err
	}
	s.setCachedAnalytics(cacheKey, out)
	return out, nil
}

func (s *LoomexAgentService) GetEcosystemAnalytics(ctx context.Context, startTime, endTime time.Time, tzName string, days int, forceRefresh bool) (*LoomexAgentEcosystemAnalytics, error) {
	cacheKey := fmt.Sprintf("eco:%s:%s:%s:%d", startTime.Format(time.RFC3339), endTime.Format(time.RFC3339), tzName, days)
	if cached, ok := s.getCachedAnalytics(cacheKey, forceRefresh); ok {
		if out, ok2 := cached.(*LoomexAgentEcosystemAnalytics); ok2 {
			// Refresh live WS counters even on cache hit.
			cp := *out
			cp.WSPCCount, cp.WSMobileCount, cp.WSPairedUsers = s.GetRemoteWSStats()
			return &cp, nil
		}
	}
	repo := s.analyticsRepo()
	if repo == nil {
		wsPC, wsMobile, wsPaired := s.GetRemoteWSStats()
		return &LoomexAgentEcosystemAnalytics{
			Days:              days,
			StartDate:         startTime.Format("2006-01-02"),
			EndDate:           endTime.Add(-24 * time.Hour).Format("2006-01-02"),
			WSPCCount:         wsPC,
			WSMobileCount:     wsMobile,
			WSPairedUsers:     wsPaired,
			RemoteDaily:       []LoomexAgentRemoteDailyPoint{},
			DistributionDaily: []LoomexAgentDistributionDailyPoint{},
			DistributionTop:   []LoomexAgentDistributionBreakdown{},
			FeedbackQuality: LoomexAgentFeedbackQualitySummary{
				CategoryCounts: map[string]int64{},
				TopBugVersions: []LoomexAgentFeedbackVersionBug{},
			},
			PluginEcosystem: LoomexAgentPluginEcosystemSummary{
				TierCounts:   map[string]int64{},
				SourceCounts: map[string]int64{},
				TopAuthors:   []LoomexAgentPluginAuthorStat{},
			},
		}, nil
	}
	out, err := repo.GetEcosystemAnalytics(ctx, startTime, endTime, tzName, days)
	if err != nil {
		return nil, err
	}
	out.WSPCCount, out.WSMobileCount, out.WSPairedUsers = s.GetRemoteWSStats()
	s.setCachedAnalytics(cacheKey, out)
	return out, nil
}

// ── Phase 4: Client Operations Notice & Upgrade Policy ──

func DefaultLoomexAgentOpsNotice() LoomexAgentOpsNotice {
	return LoomexAgentOpsNotice{
		NoticeEnabled: false,
		NoticeLevel:   "info",
	}
}

func (s *LoomexAgentService) GetOpsNotice(ctx context.Context) LoomexAgentOpsNotice {
	if s == nil {
		return DefaultLoomexAgentOpsNotice()
	}
	rt := s.analyticsRT()
	rt.opsNoticeMu.RLock()
	if rt.cachedOpsNotice != nil && time.Since(rt.cachedOpsNoticeAt) < loomexAgentSettingsCacheTTL {
		cp := *rt.cachedOpsNotice
		rt.opsNoticeMu.RUnlock()
		return cp
	}
	rt.opsNoticeMu.RUnlock()

	cfg := DefaultLoomexAgentOpsNotice()
	if s.settingRepo != nil {
		if raw, err := s.settingRepo.GetMultiple(ctx, []string{SettingKeyLoomexAgentOpsNoticeJSON}); err == nil {
			if val := strings.TrimSpace(raw[SettingKeyLoomexAgentOpsNoticeJSON]); val != "" {
				var parsed LoomexAgentOpsNotice
				if json.Unmarshal([]byte(val), &parsed) == nil {
					if parsed.NoticeLevel == "" {
						parsed.NoticeLevel = "info"
					}
					cfg = parsed
				}
			}
		}
	}

	rt.opsNoticeMu.Lock()
	cp := cfg
	rt.cachedOpsNotice = &cp
	rt.cachedOpsNoticeAt = time.Now()
	rt.opsNoticeMu.Unlock()
	return cfg
}

func (s *LoomexAgentService) UpdateOpsNotice(ctx context.Context, next LoomexAgentOpsNotice) (LoomexAgentOpsNotice, error) {
	next.NoticeTitle = strings.TrimSpace(next.NoticeTitle)
	next.NoticeBody = strings.TrimSpace(next.NoticeBody)
	next.NoticeLinkURL = strings.TrimSpace(next.NoticeLinkURL)
	next.NoticeLinkText = strings.TrimSpace(next.NoticeLinkText)
	next.UpgradeMessage = strings.TrimSpace(next.UpgradeMessage)
	next.NoticeLevel = strings.ToLower(strings.TrimSpace(next.NoticeLevel))
	switch next.NoticeLevel {
	case "", "info":
		next.NoticeLevel = "info"
	case "warning", "critical":
	default:
		return LoomexAgentOpsNotice{}, fmt.Errorf("%w: notice_level must be info, warning, or critical", ErrLoomexAgentInvalidOpsNotice)
	}
	if len(next.NoticeTitle) > 120 {
		return LoomexAgentOpsNotice{}, fmt.Errorf("%w: notice_title max 120 chars", ErrLoomexAgentInvalidOpsNotice)
	}
	if len(next.NoticeBody) > 1000 {
		return LoomexAgentOpsNotice{}, fmt.Errorf("%w: notice_body max 1000 chars", ErrLoomexAgentInvalidOpsNotice)
	}
	if next.NoticeLinkURL != "" && !strings.HasPrefix(next.NoticeLinkURL, "https://") && !strings.HasPrefix(next.NoticeLinkURL, "http://") {
		return LoomexAgentOpsNotice{}, fmt.Errorf("%w: notice_link_url must start with http:// or https://", ErrLoomexAgentInvalidOpsNotice)
	}
	if v := strings.TrimSpace(next.MinRecommendVer); v != "" {
		norm, _, ok := parseLoomexAgentSemver(v)
		if !ok {
			return LoomexAgentOpsNotice{}, fmt.Errorf("%w: min_recommend_version must be valid semver", ErrLoomexAgentInvalidOpsNotice)
		}
		next.MinRecommendVer = norm
	} else {
		next.MinRecommendVer = ""
	}
	if v := strings.TrimSpace(next.MinForceUpgradeVer); v != "" {
		norm, _, ok := parseLoomexAgentSemver(v)
		if !ok {
			return LoomexAgentOpsNotice{}, fmt.Errorf("%w: min_force_upgrade_version must be valid semver", ErrLoomexAgentInvalidOpsNotice)
		}
		next.MinForceUpgradeVer = norm
	} else {
		next.MinForceUpgradeVer = ""
	}
	if next.NoticeEnabled && strings.TrimSpace(next.NoticeID) == "" {
		next.NoticeID = fmt.Sprintf("notice-%d", time.Now().Unix())
	}
	next.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	raw, err := json.Marshal(next)
	if err != nil {
		return LoomexAgentOpsNotice{}, err
	}
	if s.settingRepo != nil {
		if err := s.settingRepo.SetMultiple(ctx, map[string]string{
			SettingKeyLoomexAgentOpsNoticeJSON: string(raw),
		}); err != nil {
			return LoomexAgentOpsNotice{}, err
		}
	}
	rt := s.analyticsRT()
	rt.opsNoticeMu.Lock()
	cp := next
	rt.cachedOpsNotice = &cp
	rt.cachedOpsNoticeAt = time.Now()
	rt.opsNoticeMu.Unlock()
	return next, nil
}

// BuildHeartbeatOpsNotice returns the optional client-facing notice/upgrade payload if active.
func (s *LoomexAgentService) BuildHeartbeatOpsNotice(ctx context.Context, appVersion string) *LoomexAgentOpsNotice {
	cfg := s.GetOpsNotice(ctx)
	needRecommend := cfg.MinRecommendVer != "" && appVersion != "" && !meetsLoomexAgentMinVersion(appVersion, cfg.MinRecommendVer)
	needForce := cfg.MinForceUpgradeVer != "" && appVersion != "" && !meetsLoomexAgentMinVersion(appVersion, cfg.MinForceUpgradeVer)
	if !cfg.NoticeEnabled && !needRecommend && !needForce {
		return nil
	}
	out := cfg
	return &out
}

// Helper to sort map[string]int descending by count for deterministic slices when needed.
func sortStringIntMapDesc(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	return keys
}
