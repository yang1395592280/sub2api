package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

const (
	SettingKeyLoomexAgentInviteEnabled            = "loomex_agent_invite_reward_enabled"
	SettingKeyLoomexAgentInviteRewardAmount       = "loomex_agent_invite_reward_amount"
	SettingKeyLoomexAgentInviteDailyCap           = "loomex_agent_invite_reward_daily_cap"
	SettingKeyLoomexAgentInviteInviterMinUsage    = "loomex_agent_invite_inviter_min_usage"
	SettingKeyLoomexAgentInviteInviteeMinRequests = "loomex_agent_invite_invitee_min_requests"

	DefaultLoomexAgentInviteEnabled            = true
	DefaultLoomexAgentInviteRewardAmount       = 10.0
	DefaultLoomexAgentInviteDailyCap           = 3
	DefaultLoomexAgentInviteInviterMinUsage    = 1.0
	DefaultLoomexAgentInviteInviteeMinRequests = 1

	LoomexAgentInviteStatusGranted = "granted"
	LoomexAgentInviteStatusBlocked = "blocked"
	LoomexAgentInviteStatusRevoked = "revoked"
)

var (
	ErrLoomexInviteRewardNotFound = errors.New("loomex agent invite reward not found")
	ErrLoomexInviteInvalidInput   = errors.New("invalid invite activation request")
	ErrLoomexInviteInvalidConfig  = errors.New("invalid loomex agent invite config")
)

type LoomexAgentInviteConfig struct {
	Enabled            bool    `json:"enabled"`
	RewardAmount       float64 `json:"reward_amount"`
	DailyCap           int     `json:"daily_cap"`
	InviterMinUsage    float64 `json:"inviter_min_usage"`
	InviteeMinRequests int     `json:"invitee_min_requests"`
}

// UserAgentInviteStats summarizes how many invited users used Loomex Agent for admin user list display.
type UserAgentInviteStats struct {
	TotalAgentUsers int
	GrantedCount    int
	BlockedCount    int
	RewardTotal     float64
}

type LoomexAgentInviteActivateRequest struct {
	SessionToken string `json:"session_token"`
	DeviceID     string `json:"device_id"`
	HardwareHash string `json:"hardware_hash"`
	OS           string `json:"os"`
	Arch         string `json:"arch"`
	AppVersion   string `json:"app_version"`
	IsVM         bool   `json:"is_vm"`
}

// LoomexAgentInviteActivateResult describes the outcome of a client first-use activation attempt.
// Status values:
//   - "granted": inviter received welfare reward (gift_balance)
//   - "already_granted": idempotent replay for already rewarded invitee
//   - "blocked": blocked by anti-fraud rules (persisted)
//   - "no_inviter": user was not invited via an affiliate code
//   - "awaiting_first_use": invitee has not yet completed required real Loomex Agent chat request(s)
//   - "inviter_not_eligible": inviter does not meet active-user threshold yet
//   - "daily_cap_reached": inviter already hit today's cap (3/day)
//   - "disabled": campaign currently disabled
type LoomexAgentInviteActivateResult struct {
	Status          string  `json:"status"`
	RewardAmount    float64 `json:"reward_amount"`
	InviterID       int64   `json:"inviter_id,omitempty"`
	TodayCount      int     `json:"today_count"`
	DailyCap        int     `json:"daily_cap"`
	Reason          string  `json:"reason,omitempty"`
	Message         string  `json:"message"`
	AlreadySettled  bool    `json:"already_settled"`
	WelfareCredited bool    `json:"welfare_credited"`
}

type LoomexAgentInviteRecord struct {
	ID           int64      `json:"id"`
	InviterID    int64      `json:"inviter_id"`
	InviterEmail string     `json:"inviter_email,omitempty"`
	InviteeID    int64      `json:"invitee_id"`
	InviteeEmail string     `json:"invitee_email"`
	PlayDate     string     `json:"play_date"`
	HardwareHash string     `json:"hardware_hash,omitempty"`
	DeviceID     string     `json:"device_id,omitempty"`
	InviterIP    string     `json:"inviter_ip,omitempty"`
	InviteeIP    string     `json:"invitee_ip,omitempty"`
	OS           string     `json:"os,omitempty"`
	Arch         string     `json:"arch,omitempty"`
	AppVersion   string     `json:"app_version,omitempty"`
	IsVM         bool       `json:"is_vm"`
	RewardAmount float64    `json:"reward_amount"`
	Status       string     `json:"status"`
	RiskReason   string     `json:"risk_reason,omitempty"`
	GrantedAt    *time.Time `json:"granted_at,omitempty"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

type LoomexAgentInviteSummary struct {
	Enabled               bool                      `json:"enabled"`
	AffCode               string                    `json:"aff_code"`
	RewardAmount          float64                   `json:"reward_amount"`
	DailyCap              int                       `json:"daily_cap"`
	TodayGrantedCount     int                       `json:"today_granted_count"`
	TodayRemaining        int                       `json:"today_remaining"`
	TotalGrantedCount     int                       `json:"total_granted_count"`
	TotalRewardAmount     float64                   `json:"total_reward_amount"`
	InviterEligible       bool                      `json:"inviter_eligible"`
	InviterMinUsage       float64                   `json:"inviter_min_usage"`
	InviterTotalRecharged float64                   `json:"inviter_total_recharged"`
	InviterHistoricalUse  float64                   `json:"inviter_historical_usage"`
	InviteeMinRequests    int                       `json:"invitee_min_requests"`
	HasInviter            bool                      `json:"has_inviter"`
	MyActivationStatus    string                    `json:"my_activation_status,omitempty"`
	MyActivationReason    string                    `json:"my_activation_reason,omitempty"`
	RecentRecords         []LoomexAgentInviteRecord `json:"recent_records"`
}

type LoomexAgentInviteAdminFilter struct {
	Status   string
	Keyword  string
	Page     int
	PageSize int
}

type LoomexAgentInviteActivationInput struct {
	InviteeID          int64
	DeviceID           string
	HardwareHash       string
	ClientIP           string
	ClientSubnet       string
	OS                 string
	Arch               string
	AppVersion         string
	IsVM               bool
	PlayDate           time.Time
	RewardAmount       float64
	DailyCap           int
	InviterMinUsage    float64
	InviteeMinRequests int
}

// LoomexAgentInviteRepository is an optional extension implemented by the SQL repository
// so existing mock implementations of LoomexAgentRepository stay backward compatible.
type LoomexAgentInviteRepository interface {
	TouchDeviceHardwareHash(ctx context.Context, userID int64, deviceID, hardwareHash string) error
	GetInviteSummary(ctx context.Context, userID int64, playDate time.Time, cfg LoomexAgentInviteConfig) (*LoomexAgentInviteSummary, error)
	ProcessInviteActivation(ctx context.Context, in LoomexAgentInviteActivationInput) (*LoomexAgentInviteActivateResult, error)
	ListInviteRewardsAdmin(ctx context.Context, filter LoomexAgentInviteAdminFilter) ([]LoomexAgentInviteRecord, int64, error)
	RevokeInviteReward(ctx context.Context, rewardID, actorID int64, reason string) (int64, error)
}

func DefaultLoomexAgentInviteConfig() LoomexAgentInviteConfig {
	return LoomexAgentInviteConfig{
		Enabled:            DefaultLoomexAgentInviteEnabled,
		RewardAmount:       DefaultLoomexAgentInviteRewardAmount,
		DailyCap:           DefaultLoomexAgentInviteDailyCap,
		InviterMinUsage:    DefaultLoomexAgentInviteInviterMinUsage,
		InviteeMinRequests: DefaultLoomexAgentInviteInviteeMinRequests,
	}
}

func (s *LoomexAgentService) GetInviteConfig(ctx context.Context) LoomexAgentInviteConfig {
	if s == nil {
		return DefaultLoomexAgentInviteConfig()
	}
	s.inviteConfigMu.RLock()
	if s.cachedInviteConfig != nil && (s.settingRepo == nil || time.Since(s.cachedInviteConfigAt) < loomexAgentSettingsCacheTTL) {
		out := *s.cachedInviteConfig
		s.inviteConfigMu.RUnlock()
		return out
	}
	s.inviteConfigMu.RUnlock()

	cfg := DefaultLoomexAgentInviteConfig()
	if s.settingRepo != nil {
		raw, err := s.settingRepo.GetMultiple(ctx, []string{
			SettingKeyLoomexAgentInviteEnabled,
			SettingKeyLoomexAgentInviteRewardAmount,
			SettingKeyLoomexAgentInviteDailyCap,
			SettingKeyLoomexAgentInviteInviterMinUsage,
			SettingKeyLoomexAgentInviteInviteeMinRequests,
		})
		if err == nil {
			if v := strings.TrimSpace(raw[SettingKeyLoomexAgentInviteEnabled]); v != "" {
				cfg.Enabled = strings.EqualFold(v, "true") || v == "1"
			}
			if v := strings.TrimSpace(raw[SettingKeyLoomexAgentInviteRewardAmount]); v != "" {
				if parsed, err := strconv.ParseFloat(v, 64); err == nil && parsed > 0 && parsed <= 500 {
					cfg.RewardAmount = parsed
				}
			}
			if v := strings.TrimSpace(raw[SettingKeyLoomexAgentInviteDailyCap]); v != "" {
				if parsed, err := strconv.Atoi(v); err == nil && parsed >= 1 && parsed <= 50 {
					cfg.DailyCap = parsed
				}
			}
			if v := strings.TrimSpace(raw[SettingKeyLoomexAgentInviteInviterMinUsage]); v != "" {
				if parsed, err := strconv.ParseFloat(v, 64); err == nil && parsed >= 0 && parsed <= 10000 {
					cfg.InviterMinUsage = parsed
				}
			}
			if v := strings.TrimSpace(raw[SettingKeyLoomexAgentInviteInviteeMinRequests]); v != "" {
				if parsed, err := strconv.Atoi(v); err == nil && parsed >= 1 && parsed <= 50 {
					cfg.InviteeMinRequests = parsed
				}
			}
		}
	}

	s.inviteConfigMu.Lock()
	cfgCopy := cfg
	s.cachedInviteConfig = &cfgCopy
	s.cachedInviteConfigAt = time.Now()
	s.inviteConfigMu.Unlock()
	return cfg
}

func (s *LoomexAgentService) UpdateInviteConfig(ctx context.Context, next LoomexAgentInviteConfig) (LoomexAgentInviteConfig, error) {
	if s == nil {
		return LoomexAgentInviteConfig{}, ErrLoomexInviteInvalidConfig
	}
	if math.IsNaN(next.RewardAmount) || math.IsInf(next.RewardAmount, 0) || next.RewardAmount < 0.01 || next.RewardAmount > 500 {
		return LoomexAgentInviteConfig{}, fmt.Errorf("%w: reward_amount must be between 0.01 and 500", ErrLoomexInviteInvalidConfig)
	}
	if next.DailyCap < 1 || next.DailyCap > 50 {
		return LoomexAgentInviteConfig{}, fmt.Errorf("%w: daily_cap must be between 1 and 50", ErrLoomexInviteInvalidConfig)
	}
	if math.IsNaN(next.InviterMinUsage) || math.IsInf(next.InviterMinUsage, 0) || next.InviterMinUsage < 0 || next.InviterMinUsage > 10000 {
		return LoomexAgentInviteConfig{}, fmt.Errorf("%w: inviter_min_usage must be between 0 and 10000", ErrLoomexInviteInvalidConfig)
	}
	if next.InviteeMinRequests < 1 || next.InviteeMinRequests > 50 {
		return LoomexAgentInviteConfig{}, fmt.Errorf("%w: invitee_min_requests must be between 1 and 50", ErrLoomexInviteInvalidConfig)
	}
	next.RewardAmount = math.Round(next.RewardAmount*100) / 100
	next.InviterMinUsage = math.Round(next.InviterMinUsage*100) / 100

	if s.settingRepo != nil {
		err := s.settingRepo.SetMultiple(ctx, map[string]string{
			SettingKeyLoomexAgentInviteEnabled:            strconv.FormatBool(next.Enabled),
			SettingKeyLoomexAgentInviteRewardAmount:       strconv.FormatFloat(next.RewardAmount, 'f', -1, 64),
			SettingKeyLoomexAgentInviteDailyCap:           strconv.Itoa(next.DailyCap),
			SettingKeyLoomexAgentInviteInviterMinUsage:    strconv.FormatFloat(next.InviterMinUsage, 'f', -1, 64),
			SettingKeyLoomexAgentInviteInviteeMinRequests: strconv.Itoa(next.InviteeMinRequests),
		})
		if err != nil {
			return LoomexAgentInviteConfig{}, err
		}
	}

	s.inviteConfigMu.Lock()
	cfgCopy := next
	s.cachedInviteConfig = &cfgCopy
	s.cachedInviteConfigAt = time.Now()
	s.inviteConfigMu.Unlock()
	return next, nil
}

func loomexInvitePlayDate(now time.Time) time.Time {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	local := now.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}

func NormalizeHardwareHash(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if len(s) != 64 {
		return ""
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return ""
		}
	}
	return s
}

func NormalizeClientIPAndSubnet(raw string) (string, string) {
	ipStr := strings.TrimSpace(raw)
	if ipStr == "" {
		return "", ""
	}
	addr, err := netip.ParseAddr(ipStr)
	if err != nil {
		return "", ""
	}
	addr = addr.Unmap()
	if addr.Is4() {
		prefix := netip.PrefixFrom(addr, 24).Masked()
		return addr.String(), prefix.String()
	}
	prefix := netip.PrefixFrom(addr, 56).Masked()
	return addr.String(), prefix.String()
}

func (s *LoomexAgentService) invalidateInviterBalanceCache(ctx context.Context, userID int64) {
	if s == nil || s.redis == nil || userID <= 0 {
		return
	}
	cacheCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_ = s.redis.Del(cacheCtx, fmt.Sprintf("billing:paid-balance:{%d}", userID)).Err()
}

func (s *LoomexAgentService) GetInviteSummary(ctx context.Context, userID int64) (*LoomexAgentInviteSummary, error) {
	if s == nil || userID <= 0 {
		return nil, ErrLoomexInviteInvalidInput
	}
	inviteRepo, ok := s.repo.(LoomexAgentInviteRepository)
	if !ok || inviteRepo == nil {
		cfg := s.GetInviteConfig(ctx)
		return &LoomexAgentInviteSummary{
			Enabled:            cfg.Enabled,
			RewardAmount:       cfg.RewardAmount,
			DailyCap:           cfg.DailyCap,
			TodayRemaining:     cfg.DailyCap,
			InviterMinUsage:    cfg.InviterMinUsage,
			InviteeMinRequests: cfg.InviteeMinRequests,
			RecentRecords:      []LoomexAgentInviteRecord{},
		}, nil
	}
	cfg := s.GetInviteConfig(ctx)
	return inviteRepo.GetInviteSummary(ctx, userID, loomexInvitePlayDate(time.Now()), cfg)
}

func (s *LoomexAgentService) ActivateInviteReward(
	ctx context.Context,
	userID int64,
	req LoomexAgentInviteActivateRequest,
	clientIP string,
) (*LoomexAgentInviteActivateResult, error) {
	if s == nil || userID <= 0 {
		return nil, ErrLoomexInviteInvalidInput
	}
	cfg := s.GetInviteConfig(ctx)
	if !cfg.Enabled {
		return &LoomexAgentInviteActivateResult{
			Status:   "disabled",
			DailyCap: cfg.DailyCap,
			Message:  "当前未开启客户端邀请福利活动",
		}, nil
	}

	sessionToken := strings.TrimSpace(req.SessionToken)
	if sessionToken == "" {
		return nil, ErrLoomexAgentSessionInvalid
	}
	sess, err := s.loadSession(ctx, sessionToken)
	if err != nil || sess == nil || sess.UserID != userID {
		return nil, ErrLoomexAgentSessionInvalid
	}

	deviceID := strings.TrimSpace(req.DeviceID)
	if deviceID == "" {
		deviceID = sess.DeviceID
	}
	if deviceID == "" || deviceID != sess.DeviceID {
		return nil, ErrLoomexInviteInvalidInput
	}

	hwHash := NormalizeHardwareHash(req.HardwareHash)
	if hwHash == "" {
		return nil, fmt.Errorf("%w: hardware_hash must be a valid 64-char sha256 hex digest", ErrLoomexInviteInvalidInput)
	}

	inviteRepo, ok := s.repo.(LoomexAgentInviteRepository)
	if !ok || inviteRepo == nil {
		return &LoomexAgentInviteActivateResult{
			Status:   "disabled",
			DailyCap: cfg.DailyCap,
			Message:  "邀请奖励仓储未初始化",
		}, nil
	}

	// Always record hardware_hash on agent_devices so future cross-account device sharing is detectable.
	_ = inviteRepo.TouchDeviceHardwareHash(ctx, userID, deviceID, hwHash)

	normIP, normSubnet := NormalizeClientIPAndSubnet(clientIP)
	osName := strings.TrimSpace(req.OS)
	if osName == "" {
		osName = sess.OS
	}
	archName := strings.TrimSpace(req.Arch)
	if archName == "" {
		archName = sess.Arch
	}
	appVer := strings.TrimSpace(req.AppVersion)
	if appVer == "" {
		appVer = sess.AppVersion
	}

	res, err := inviteRepo.ProcessInviteActivation(ctx, LoomexAgentInviteActivationInput{
		InviteeID:          userID,
		DeviceID:           deviceID,
		HardwareHash:       hwHash,
		ClientIP:           normIP,
		ClientSubnet:       normSubnet,
		OS:                 osName,
		Arch:               archName,
		AppVersion:         appVer,
		IsVM:               req.IsVM,
		PlayDate:           loomexInvitePlayDate(time.Now()),
		RewardAmount:       cfg.RewardAmount,
		DailyCap:           cfg.DailyCap,
		InviterMinUsage:    cfg.InviterMinUsage,
		InviteeMinRequests: cfg.InviteeMinRequests,
	})
	if err != nil {
		return nil, err
	}
	if res != nil && res.WelfareCredited && res.InviterID > 0 {
		s.invalidateInviterBalanceCache(ctx, res.InviterID)
	}
	return res, nil
}

func (s *LoomexAgentService) ListInviteRewardsAdmin(
	ctx context.Context,
	filter LoomexAgentInviteAdminFilter,
) ([]LoomexAgentInviteRecord, int64, error) {
	inviteRepo, ok := s.repo.(LoomexAgentInviteRepository)
	if !ok || inviteRepo == nil {
		return []LoomexAgentInviteRecord{}, 0, nil
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 || filter.PageSize > 100 {
		filter.PageSize = 20
	}
	return inviteRepo.ListInviteRewardsAdmin(ctx, filter)
}

func (s *LoomexAgentService) RevokeInviteReward(
	ctx context.Context,
	rewardID, actorID int64,
	reason string,
) error {
	inviteRepo, ok := s.repo.(LoomexAgentInviteRepository)
	if !ok || inviteRepo == nil {
		return ErrLoomexInviteRewardNotFound
	}
	inviterID, err := inviteRepo.RevokeInviteReward(ctx, rewardID, actorID, strings.TrimSpace(reason))
	if err != nil {
		return err
	}
	if inviterID > 0 {
		s.invalidateInviterBalanceCache(ctx, inviterID)
	}
	return nil
}
