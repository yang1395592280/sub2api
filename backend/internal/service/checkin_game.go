package service

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	timezoneutil "github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/shopspring/decimal"
)

const (
	SettingKeyCheckinGameEnabled            = "checkin_game_enabled"
	SettingKeyCheckinGameBaseWinRate        = "checkin_game_base_win_rate"
	SettingKeyCheckinGameTaskStep           = "checkin_game_task_step"
	SettingKeyCheckinGameConsolationReward  = "checkin_game_consolation_reward"
	SettingKeyCheckinGameTask2PaidThreshold = "checkin_game_task2_paid_threshold"
	SettingKeyCheckinGameTask3PaidThreshold = "checkin_game_task3_paid_threshold"

	SettingKeyCheckinStreakCycleDays        = "checkin_streak_cycle_days"
	SettingKeyCheckinStreakMakeupRewardDay  = "checkin_streak_makeup_reward_day"
	SettingKeyCheckinStreakDoubleRewardDay  = "checkin_streak_double_reward_day"
	SettingKeyCheckinStreakDoubleMultiplier = "checkin_streak_double_multiplier"
	SettingKeyCheckinMakeupCardTTLDays      = "checkin_makeup_card_ttl_days"
	SettingKeyCheckinMakeupMonthlyLimit     = "checkin_makeup_monthly_limit"
	SettingKeyCheckinNoBonusPenaltyDays     = "checkin_no_bonus_penalty_days"
	SettingKeyCheckinNoBonusConsolationRate = "checkin_no_bonus_consolation_rate"

	defaultCheckinGameEnabled              = true
	defaultCheckinGameBaseWinRate          = 25.0
	defaultCheckinGameTaskStep             = 25.0
	defaultCheckinGameConsolationReward    = 0.10
	defaultCheckinGameTask2PaidThreshold   = 5.0
	defaultCheckinGameTask3PaidThreshold   = 15.0
	defaultCheckinNoBonusPenaltyDays       = 3
	defaultCheckinNoBonusConsolationRate   = 85.0
	checkinGameSlotCount                   = 4

	defaultCheckinStreakCycleDays        = 7
	defaultCheckinStreakMakeupRewardDay  = 5
	defaultCheckinStreakDoubleRewardDay  = 7
	defaultCheckinStreakDoubleMultiplier = 2.0
	defaultCheckinMakeupCardTTLDays      = 30
	defaultCheckinMakeupMonthlyLimit     = 1

	CheckinGameModeClassic  = "classic"
	CheckinGameModeCardFlip = "card_flip"
	CheckinGameModeMakeup   = "makeup"

	CheckinGameOutcomeWin          = "win"
	CheckinGameOutcomeCrit         = "crit"
	CheckinGameOutcomeStreakDouble = "streak_double"
	CheckinGameOutcomeConsolation  = "consolation"
	CheckinGameOutcomeMakeup       = "makeup"
)

var (
	ErrCheckinNoCritCardAvailable   = infraerrors.Conflict("CHECKIN_NO_CRIT_CARD", "no available crit card")
	ErrCheckinNoMakeupCardAvailable     = infraerrors.Conflict("CHECKIN_NO_MAKEUP_CARD", "没有可用的补签卡")
	ErrCheckinMakeupMonthlyLimitReached = infraerrors.Conflict("CHECKIN_MAKEUP_MONTHLY_LIMIT", "本月补签次数已达上限")
	ErrCheckinInvalidMakeupDate         = infraerrors.BadRequest("CHECKIN_INVALID_MAKEUP_DATE", "补签日期格式无效")
	ErrCheckinMakeupDateOutOfRange  = infraerrors.BadRequest("CHECKIN_MAKEUP_DATE_OUT_OF_RANGE", "仅支持补签本月内今天之前的漏签日期")
	ErrCheckinAlreadyOnDate         = infraerrors.Conflict("CHECKIN_ALREADY_ON_DATE", "该日期已有签到记录，无需补签")
)

type CheckinRevealedCard struct {
	Slot     int     `json:"slot"`
	Outcome  string  `json:"outcome"`
	Amount   float64 `json:"amount"`
	Selected bool    `json:"selected"`
}

type CheckinGameTask struct {
	Key          string  `json:"key"`
	Title        string  `json:"title"`
	Description  string  `json:"description"`
	BoostPercent float64 `json:"boost_percent"`
	Completed    bool    `json:"completed"`
	Progress     float64 `json:"progress"`
	Target       float64 `json:"target"`
	Unit         string  `json:"unit"`
}

type CheckinCritCard struct {
	ID               int64      `json:"id"`
	UserID           int64      `json:"user_id"`
	Source           string     `json:"source"`
	ProbBoost        float64    `json:"prob_boost"`
	RewardMultiplier float64    `json:"reward_multiplier"`
	Status           string     `json:"status"`
	ExpiresAt        time.Time  `json:"expires_at"`
	CreatedAt        time.Time  `json:"created_at"`
	UsedAt           *time.Time `json:"used_at,omitempty"`
}

type CheckinMakeupCard struct {
	ID              int64      `json:"id"`
	UserID          int64      `json:"user_id"`
	Source          string     `json:"source"`
	Status          string     `json:"status"`
	UsedCheckinDate string     `json:"used_checkin_date,omitempty"`
	ExpiresAt       time.Time  `json:"expires_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UsedAt          *time.Time `json:"used_at,omitempty"`
}

type CheckinStreakState struct {
	CurrentStreak         int                `json:"current_streak"`
	LongestStreak         int                `json:"longest_streak"`
	CycleDays             int                `json:"cycle_days"`
	CycleDay              int                `json:"cycle_day"`
	NextStreakDay         int                `json:"next_streak_day"`
	MakeupRewardDay       int                `json:"makeup_reward_day"`
	DoubleRewardDay       int                `json:"double_reward_day"`
	DoubleMultiplier      float64            `json:"double_multiplier"`
	TodayIsDoubleDay      bool               `json:"today_is_double_day"`
	TodayGrantsMakeupCard bool               `json:"today_grants_makeup_card"`
	AvailableMakeupCards  int                `json:"available_makeup_cards"`
	NextMakeupCard        *CheckinMakeupCard `json:"next_makeup_card,omitempty"`
	MonthlyMakeupUsed     int                `json:"monthly_makeup_used"`
	MonthlyMakeupLimit    int                `json:"monthly_makeup_limit"`
	CanMakeupThisMonth    bool               `json:"can_makeup_this_month"`
}

type CheckinGameState struct {
	Enabled                  bool              `json:"enabled"`
	SlotCount                int               `json:"slot_count"`
	BaseWinRate              float64           `json:"base_win_rate"`
	TaskStep                 float64           `json:"task_step"`
	ConsolationReward        float64           `json:"consolation_reward"`
	TasksCompleted           int               `json:"tasks_completed"`
	Tasks                    []CheckinGameTask `json:"tasks"`
	CurrentWinRate           float64           `json:"current_win_rate"`
	AvailableCritCards       int               `json:"available_crit_cards"`
	NextCritCard             *CheckinCritCard  `json:"next_crit_card,omitempty"`
	EffectiveWinRateWithCrit float64           `json:"effective_win_rate_with_crit"`
}

type CheckinClaimOptions struct {
	SelectedSlot int
	UseCritCard  bool
}

type CheckinGameActivity struct {
	AgentRequests  int
	TodayPaidSpend float64
	RecentInvites  int
}

type CheckinGameSettings struct {
	GameEnabled            bool    `json:"game_enabled"`
	BaseWinRate            float64 `json:"base_win_rate"`
	TaskStep               float64 `json:"task_step"`
	ConsolationReward      float64 `json:"consolation_reward"`
	Task2PaidThreshold     float64 `json:"task2_paid_threshold"`
	Task3PaidThreshold     float64 `json:"task3_paid_threshold"`
	StreakCycleDays        int     `json:"streak_cycle_days"`
	StreakMakeupRewardDay  int     `json:"streak_makeup_reward_day"`
	StreakDoubleRewardDay  int     `json:"streak_double_reward_day"`
	StreakDoubleMultiplier float64 `json:"streak_double_multiplier"`
	MakeupCardTTLDays      int     `json:"makeup_card_ttl_days"`
	MakeupMonthlyLimit     int     `json:"makeup_monthly_limit"`
	WheelInviteDailyLimit  int     `json:"wheel_invite_daily_limit"`
	NoBonusPenaltyDays     int     `json:"no_bonus_penalty_days"`
	NoBonusConsolationRate float64 `json:"no_bonus_consolation_rate"`
}

// CheckinBonusHistoryItem represents a cash check-in day's lucky-bonus participation status.
type CheckinBonusHistoryItem struct {
	CheckinDate string
	BonusStatus string
}

// CheckinBonusHistoryRepository is an optional extension for fast indexed lookup of recent
// cash check-ins to evaluate consecutive non-doubling days without scanning full date ranges.
type CheckinBonusHistoryRepository interface {
	ListRecentCashCheckinBonusHistory(ctx context.Context, userID int64, upToDate string, limit int) ([]CheckinBonusHistoryItem, error)
}

// CheckinGameRepository is an optional extension implemented by the SQL repository
// so existing mock implementations of CheckinRepository remain backward compatible.
type CheckinGameRepository interface {
	GetUserGameActivity(ctx context.Context, userID int64, dayStart, dayEnd, inviteSince time.Time) (CheckinGameActivity, error)
	ListAvailableCritCards(ctx context.Context, userID int64) ([]CheckinCritCard, error)
	ListAvailableMakeupCards(ctx context.Context, userID int64) ([]CheckinMakeupCard, error)
	ListUserCheckinDates(ctx context.Context, userID int64) ([]string, error)
	CountUserMakeupCheckinsInRange(ctx context.Context, userID int64, startDate, endDate string) (int, error)
	HasRecentStreakMilestone(ctx context.Context, userID int64, startDate, endDate string) (hasMakeupGrant bool, hasDoubleApplied bool, err error)
	CreateAndCreditGame(
		ctx context.Context,
		userID int64,
		checkinDate string,
		useCritCard bool,
		grantMakeupCard bool,
		makeupCardTTLDays int,
		buildRecord func(card *CheckinCritCard) (*CheckinRecord, error),
	) (*CheckinRecord, error)
	CreateMakeupCheckin(ctx context.Context, userID int64, targetDate, userTZ, monthStart, monthEnd string, monthlyLimit int) (*CheckinRecord, error)
}

func (s *CheckinService) readIntSetting(ctx context.Context, key string, fallback, minVal, maxVal int) int {
	if s.settingRepo == nil {
		return fallback
	}
	raw, err := s.settingRepo.GetValue(ctx, key)
	if err != nil || strings.TrimSpace(raw) == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || parsed < minVal || parsed > maxVal {
		return fallback
	}
	return parsed
}

func (s *CheckinService) loadGameSettings(ctx context.Context) CheckinGameSettings {
	cycleDays := s.readIntSetting(ctx, SettingKeyCheckinStreakCycleDays, defaultCheckinStreakCycleDays, 2, 31)
	makeupDay := s.readIntSetting(ctx, SettingKeyCheckinStreakMakeupRewardDay, defaultCheckinStreakMakeupRewardDay, 0, cycleDays)
	doubleDay := s.readIntSetting(ctx, SettingKeyCheckinStreakDoubleRewardDay, defaultCheckinStreakDoubleRewardDay, 0, cycleDays)
	return CheckinGameSettings{
		GameEnabled:            s.readBoolSetting(ctx, SettingKeyCheckinGameEnabled, defaultCheckinGameEnabled),
		BaseWinRate:            s.readRangedFloatSetting(ctx, SettingKeyCheckinGameBaseWinRate, defaultCheckinGameBaseWinRate, 0, 100),
		TaskStep:               s.readRangedFloatSetting(ctx, SettingKeyCheckinGameTaskStep, defaultCheckinGameTaskStep, 0, 100),
		ConsolationReward:      s.readRangedFloatSetting(ctx, SettingKeyCheckinGameConsolationReward, defaultCheckinGameConsolationReward, 0, 100),
		Task2PaidThreshold:     s.readRangedFloatSetting(ctx, SettingKeyCheckinGameTask2PaidThreshold, defaultCheckinGameTask2PaidThreshold, 0.01, 10000),
		Task3PaidThreshold:     s.readRangedFloatSetting(ctx, SettingKeyCheckinGameTask3PaidThreshold, defaultCheckinGameTask3PaidThreshold, 0.01, 10000),
		StreakCycleDays:        cycleDays,
		StreakMakeupRewardDay:  makeupDay,
		StreakDoubleRewardDay:  doubleDay,
		StreakDoubleMultiplier: s.readRangedFloatSetting(ctx, SettingKeyCheckinStreakDoubleMultiplier, defaultCheckinStreakDoubleMultiplier, 1.0, 5.0),
		MakeupCardTTLDays:      s.readIntSetting(ctx, SettingKeyCheckinMakeupCardTTLDays, defaultCheckinMakeupCardTTLDays, 1, 180),
		MakeupMonthlyLimit:     s.readIntSetting(ctx, SettingKeyCheckinMakeupMonthlyLimit, defaultCheckinMakeupMonthlyLimit, 0, 31),
		WheelInviteDailyLimit:  s.readIntSetting(ctx, SettingKeyCheckinWheelInviteDailyLimit, defaultCheckinWheelInviteDailyLimit, 0, 20),
		NoBonusPenaltyDays:     s.readIntSetting(ctx, SettingKeyCheckinNoBonusPenaltyDays, defaultCheckinNoBonusPenaltyDays, 0, 30),
		NoBonusConsolationRate: s.readRangedFloatSetting(ctx, SettingKeyCheckinNoBonusConsolationRate, defaultCheckinNoBonusConsolationRate, 0, 100),
	}
}

// computeNoBonusPenaltyState counts how many consecutive cash (non-makeup) check-in days
// immediately preceding today did not participate in the lucky-bonus double challenge.
// Participating in lucky bonus today (win or lose) immediately clears the streak to 0.
func (s *CheckinService) computeNoBonusPenaltyState(
	ctx context.Context,
	userID int64,
	now time.Time,
	settings checkinSettings,
	gs CheckinGameSettings,
) (int, bool, error) {
	if !settings.LuckyBonusEnabled || gs.NoBonusPenaltyDays <= 0 {
		return 0, false, nil
	}
	today := now.Format("2006-01-02")
	limit := gs.NoBonusPenaltyDays + 5
	if limit < 10 {
		limit = 10
	}

	var items []CheckinBonusHistoryItem
	if histRepo, ok := s.repo.(CheckinBonusHistoryRepository); ok {
		var err error
		items, err = histRepo.ListRecentCashCheckinBonusHistory(ctx, userID, today, limit)
		if err != nil {
			return 0, false, err
		}
	} else {
		startDate := now.AddDate(0, 0, -120).Format("2006-01-02")
		records, err := s.repo.ListByUserAndDateRange(ctx, userID, startDate, today)
		if err != nil {
			return 0, false, err
		}
		// Sort descending by checkin_date without mutating caller slices.
		sorted := make([]CheckinRecord, 0, len(records))
		for _, rec := range records {
			if rec.IsMakeup {
				continue
			}
			if rec.BaseRewardAmount <= 0 && rec.RewardAmount <= 0 {
				continue
			}
			if rec.CheckinDate > today {
				continue
			}
			sorted = append(sorted, rec)
		}
		for i := 0; i < len(sorted); i++ {
			for j := i + 1; j < len(sorted); j++ {
				if sorted[j].CheckinDate > sorted[i].CheckinDate {
					sorted[i], sorted[j] = sorted[j], sorted[i]
				}
			}
		}
		items = make([]CheckinBonusHistoryItem, 0, len(sorted))
		for _, rec := range sorted {
			items = append(items, CheckinBonusHistoryItem{
				CheckinDate: rec.CheckinDate,
				BonusStatus: rec.BonusStatus,
			})
		}
	}

	streak := 0
	for _, item := range items {
		date := strings.TrimSpace(item.CheckinDate)
		status := normalizeBonusStatus(item.BonusStatus)
		if date == today {
			// Playing lucky bonus today (win or lose) clears the penalty immediately.
			if status != CheckinBonusStatusNone {
				return 0, false, nil
			}
			// Today is not over yet; don't count today's unplayed record toward prior-day penalty.
			continue
		}
		if date > today {
			continue
		}
		if status == CheckinBonusStatusNone {
			streak++
		} else {
			break
		}
	}
	return streak, streak >= gs.NoBonusPenaltyDays, nil
}

func computeStreakMetrics(dates []string, now time.Time) (currentStreak, longestStreak, streakBeforeToday int, checkedToday bool) {
	dateSet := make(map[string]struct{}, len(dates))
	for _, d := range dates {
		trimmed := strings.TrimSpace(d)
		if len(trimmed) == 10 {
			dateSet[trimmed] = struct{}{}
		}
	}
	todayDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	todayStr := todayDate.Format("2006-01-02")
	_, checkedToday = dateSet[todayStr]

	// Consecutive days strictly before today
	for cursor := todayDate.AddDate(0, 0, -1); ; cursor = cursor.AddDate(0, 0, -1) {
		if _, ok := dateSet[cursor.Format("2006-01-02")]; !ok {
			break
		}
		streakBeforeToday++
	}
	if checkedToday {
		currentStreak = streakBeforeToday + 1
	} else {
		currentStreak = streakBeforeToday
	}

	// Longest historical streak across all recorded dates
	for dStr := range dateSet {
		parsed, err := time.Parse("2006-01-02", dStr)
		if err != nil {
			continue
		}
		prevStr := parsed.AddDate(0, 0, -1).Format("2006-01-02")
		if _, hasPrev := dateSet[prevStr]; hasPrev {
			continue // start only from sequence heads
		}
		length := 1
		for next := parsed.AddDate(0, 0, 1); ; next = next.AddDate(0, 0, 1) {
			if _, ok := dateSet[next.Format("2006-01-02")]; !ok {
				break
			}
			length++
		}
		if length > longestStreak {
			longestStreak = length
		}
	}
	return currentStreak, longestStreak, streakBeforeToday, checkedToday
}

func streakCycleDay(streakDay, cycleDays int) int {
	if streakDay <= 0 || cycleDays <= 0 {
		return 0
	}
	return ((streakDay - 1) % cycleDays) + 1
}

func (s *CheckinService) buildStreakState(ctx context.Context, userID int64, now time.Time) (*CheckinStreakState, int, error) {
	gameRepo, ok := s.repo.(CheckinGameRepository)
	if !ok {
		return nil, 0, nil
	}
	gs := s.loadGameSettings(ctx)
	dates, err := gameRepo.ListUserCheckinDates(ctx, userID)
	if err != nil {
		return nil, 0, err
	}
	makeupCards, err := gameRepo.ListAvailableMakeupCards(ctx, userID)
	if err != nil {
		return nil, 0, err
	}

	currentStreak, longestStreak, streakBeforeToday, checkedToday := computeStreakMetrics(dates, now)
	nextStreakDay := streakBeforeToday + 1
	if checkedToday {
		nextStreakDay = currentStreak
	}
	cycleDay := streakCycleDay(nextStreakDay, gs.StreakCycleDays)

	// Prevent makeup-card streak bridging from re-triggering Day 5 makeup card or Day 7 2x double
	// within the same cycle window (past cycleDays-1 calendar days strictly before today).
	recentMakeupGrant := false
	recentDoubleApplied := false
	if gs.StreakCycleDays > 1 {
		todayDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		cooldownStart := todayDate.AddDate(0, 0, -(gs.StreakCycleDays - 1)).Format("2006-01-02")
		cooldownEnd := todayDate.AddDate(0, 0, -1).Format("2006-01-02")
		recentMakeupGrant, recentDoubleApplied, err = gameRepo.HasRecentStreakMilestone(ctx, userID, cooldownStart, cooldownEnd)
		if err != nil {
			return nil, 0, err
		}
	}

	monthStart, monthEnd := resolveMonthDateRange(now.Format("2006-01"), "Asia/Shanghai")
	monthlyMakeupUsed, err := gameRepo.CountUserMakeupCheckinsInRange(ctx, userID, monthStart, monthEnd)
	if err != nil {
		return nil, 0, err
	}

	todayIsDouble := gs.StreakDoubleRewardDay > 0 && cycleDay == gs.StreakDoubleRewardDay && !recentDoubleApplied
	todayGrantsMakeup := gs.StreakMakeupRewardDay > 0 && cycleDay == gs.StreakMakeupRewardDay && !recentMakeupGrant
	canMakeupThisMonth := len(makeupCards) > 0 && (gs.MakeupMonthlyLimit <= 0 || monthlyMakeupUsed < gs.MakeupMonthlyLimit)

	var nextMakeup *CheckinMakeupCard
	if len(makeupCards) > 0 {
		c := makeupCards[0]
		nextMakeup = &c
	}

	return &CheckinStreakState{
		CurrentStreak:         currentStreak,
		LongestStreak:         longestStreak,
		CycleDays:             gs.StreakCycleDays,
		CycleDay:              cycleDay,
		NextStreakDay:         nextStreakDay,
		MakeupRewardDay:       gs.StreakMakeupRewardDay,
		DoubleRewardDay:       gs.StreakDoubleRewardDay,
		DoubleMultiplier:      gs.StreakDoubleMultiplier,
		TodayIsDoubleDay:      todayIsDouble,
		TodayGrantsMakeupCard: todayGrantsMakeup,
		AvailableMakeupCards:  len(makeupCards),
		NextMakeupCard:        nextMakeup,
		MonthlyMakeupUsed:     monthlyMakeupUsed,
		MonthlyMakeupLimit:    gs.MakeupMonthlyLimit,
		CanMakeupThisMonth:    canMakeupThisMonth,
	}, streakBeforeToday, nil
}

func (s *CheckinService) buildGameState(ctx context.Context, userID int64, now time.Time, streak *CheckinStreakState, noBonusPenaltyActive bool) (*CheckinGameState, error) {
	gameRepo, ok := s.repo.(CheckinGameRepository)
	if !ok {
		return nil, nil
	}
	gs := s.loadGameSettings(ctx)
	if !gs.GameEnabled {
		return &CheckinGameState{
			Enabled:           false,
			SlotCount:         checkinGameSlotCount,
			BaseWinRate:       gs.BaseWinRate,
			TaskStep:          gs.TaskStep,
			ConsolationReward: gs.ConsolationReward,
			Tasks:             []CheckinGameTask{},
		}, nil
	}

	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	dayEnd := dayStart.Add(24 * time.Hour)
	inviteSince := dayStart.AddDate(0, 0, -6) // 近 7 天

	act, err := gameRepo.GetUserGameActivity(ctx, userID, dayStart, dayEnd, inviteSince)
	if err != nil {
		return nil, err
	}
	cards, err := gameRepo.ListAvailableCritCards(ctx, userID)
	if err != nil {
		return nil, err
	}

	task1Done := act.AgentRequests >= 1
	task2Done := act.TodayPaidSpend >= gs.Task2PaidThreshold
	task3Done := act.RecentInvites >= 1 || act.TodayPaidSpend >= gs.Task3PaidThreshold

	task1Progress := float64(act.AgentRequests)
	if task1Progress > 1 {
		task1Progress = 1
	}
	task2Progress := math.Min(act.TodayPaidSpend, gs.Task2PaidThreshold)
	task3Progress := math.Min(act.TodayPaidSpend, gs.Task3PaidThreshold)
	if act.RecentInvites >= 1 {
		task3Progress = gs.Task3PaidThreshold
	}

	tasks := []CheckinGameTask{
		{
			Key:          "agent_active",
			Title:        "使用 Loomex Agent 对话",
			Description:  "今日通过 Loomex Agent 连接官方中转站完成至少 1 次有效对话（不含本地网关）",
			BoostPercent: gs.TaskStep,
			Completed:    task1Done,
			Progress:     task1Progress,
			Target:       1,
			Unit:         "次",
		},
		{
			Key:          "paid_spend",
			Title:        "今日充值消费达标",
			Description:  "今日使用充值余额消费满 $" + strconv.FormatFloat(gs.Task2PaidThreshold, 'f', -1, 64),
			BoostPercent: gs.TaskStep,
			Completed:    task2Done,
			Progress:     QuantizeUsageBillingAmount(task2Progress),
			Target:       gs.Task2PaidThreshold,
			Unit:         "USD",
		},
		{
			Key:          "invite_or_high_spend",
			Title:        "邀请好友或深度消费",
			Description:  "近 7 天邀请好友激活 Agent，或今日充值消费满 $" + strconv.FormatFloat(gs.Task3PaidThreshold, 'f', -1, 64),
			BoostPercent: gs.TaskStep,
			Completed:    task3Done,
			Progress:     QuantizeUsageBillingAmount(task3Progress),
			Target:       gs.Task3PaidThreshold,
			Unit:         "USD",
		},
	}

	completed := 0
	for _, t := range tasks {
		if t.Completed {
			completed++
		}
	}
	currentRate := clampWinRate(gs.BaseWinRate + float64(completed)*gs.TaskStep)
	if noBonusPenaltyActive && gs.NoBonusConsolationRate > 0 {
		penalizedRate := clampWinRate(100.0 - gs.NoBonusConsolationRate)
		if penalizedRate < currentRate {
			currentRate = penalizedRate
		}
	}
	if streak != nil && streak.TodayIsDoubleDay {
		currentRate = 100
	}
	effectiveWithCrit := currentRate
	var nextCard *CheckinCritCard
	if len(cards) > 0 {
		c := cards[0]
		nextCard = &c
		effectiveWithCrit = clampWinRate(currentRate + c.ProbBoost)
	}

	return &CheckinGameState{
		Enabled:                  true,
		SlotCount:                checkinGameSlotCount,
		BaseWinRate:              gs.BaseWinRate,
		TaskStep:                 gs.TaskStep,
		ConsolationReward:        gs.ConsolationReward,
		TasksCompleted:           completed,
		Tasks:                    tasks,
		CurrentWinRate:           currentRate,
		AvailableCritCards:       len(cards),
		NextCritCard:             nextCard,
		EffectiveWinRateWithCrit: effectiveWithCrit,
	}, nil
}

// buildRevealedCards constructs the full 4-card reveal board so the player sees what was behind all 4 cards after flipping.
func (s *CheckinService) buildRevealedCards(
	selectedSlot int,
	finalRate float64,
	selectedOutcome string,
	selectedAmount float64,
	prizeMult float64,
	settings checkinSettings,
	gs CheckinGameSettings,
) []CheckinRevealedCard {
	cards := make([]CheckinRevealedCard, checkinGameSlotCount)
	selectedWon := selectedOutcome != CheckinGameOutcomeConsolation

	// Decide how many of the 4 cards represent prize cards to match the player's win rate visually.
	totalPrizeCards := int(math.Round(finalRate / 25.0))
	if finalRate >= 100 {
		totalPrizeCards = checkinGameSlotCount
	} else if finalRate <= 0 {
		totalPrizeCards = 0
	} else {
		if totalPrizeCards < 1 {
			totalPrizeCards = 1
		}
		if totalPrizeCards >= checkinGameSlotCount {
			totalPrizeCards = checkinGameSlotCount - 1
		}
	}

	otherSlots := make([]int, 0, checkinGameSlotCount-1)
	for i := 0; i < checkinGameSlotCount; i++ {
		if i != selectedSlot {
			otherSlots = append(otherSlots, i)
		}
	}
	// Shuffle otherSlots so prize placement across unpicked cards is unpredictable.
	s.randMu.Lock()
	for i := len(otherSlots) - 1; i > 0; i-- {
		j := s.randSource.Intn(i + 1)
		otherSlots[i], otherSlots[j] = otherSlots[j], otherSlots[i]
	}
	s.randMu.Unlock()

	otherPrizeCount := totalPrizeCards
	if selectedWon && otherPrizeCount > 0 {
		otherPrizeCount--
	}
	if otherPrizeCount > len(otherSlots) {
		otherPrizeCount = len(otherSlots)
	}
	if otherPrizeCount < 0 {
		otherPrizeCount = 0
	}

	otherPrizeOutcome := CheckinGameOutcomeWin
	if selectedOutcome == CheckinGameOutcomeStreakDouble {
		otherPrizeOutcome = CheckinGameOutcomeStreakDouble
	} else if prizeMult > 1.0 {
		otherPrizeOutcome = CheckinGameOutcomeCrit
	}

	isOtherPrize := make(map[int]bool, otherPrizeCount)
	for i := 0; i < otherPrizeCount; i++ {
		isOtherPrize[otherSlots[i]] = true
	}

	consolation := roundTo8(gs.ConsolationReward)
	for slot := 0; slot < checkinGameSlotCount; slot++ {
		if slot == selectedSlot {
			cards[slot] = CheckinRevealedCard{
				Slot:     slot,
				Outcome:  selectedOutcome,
				Amount:   roundTo8(selectedAmount),
				Selected: true,
			}
			continue
		}
		if isOtherPrize[slot] {
			amt := s.randomReward(settings.MinReward, settings.MaxReward, settings.Distribution)
			if prizeMult > 1.0 {
				amt = applyCritMultiplier(amt, prizeMult)
			}
			cards[slot] = CheckinRevealedCard{
				Slot:     slot,
				Outcome:  otherPrizeOutcome,
				Amount:   roundTo8(amt),
				Selected: false,
			}
		} else {
			cards[slot] = CheckinRevealedCard{
				Slot:     slot,
				Outcome:  CheckinGameOutcomeConsolation,
				Amount:   consolation,
				Selected: false,
			}
		}
	}
	return cards
}

func (s *CheckinService) MakeupCheckin(ctx context.Context, userID int64, targetDate, userTZ string) (*CheckinRecord, error) {
	settings := s.loadSettings(ctx)
	if !settings.Enabled {
		return nil, ErrCheckinDisabled
	}
	gameRepo, ok := s.repo.(CheckinGameRepository)
	if !ok {
		return nil, ErrCheckinDisabled
	}
	trimmedDate := strings.TrimSpace(targetDate)
	parsedDate, err := time.Parse("2006-01-02", trimmedDate)
	if err != nil || parsedDate.Format("2006-01-02") != trimmedDate {
		return nil, ErrCheckinInvalidMakeupDate
	}

	now := timezoneutil.NowInUserLocation("Asia/Shanghai")
	todayStr := now.Format("2006-01-02")
	// 仅支持补签本月内今天之前的漏签日期
	if trimmedDate >= todayStr || trimmedDate[:7] != todayStr[:7] {
		return nil, ErrCheckinMakeupDateOutOfRange
	}

	hasChecked, err := s.repo.HasCheckedInOnDate(ctx, userID, trimmedDate)
	if err != nil {
		return nil, err
	}
	if hasChecked {
		return nil, ErrCheckinAlreadyOnDate
	}

	gs := s.loadGameSettings(ctx)
	monthStart, monthEnd := resolveMonthDateRange(now.Format("2006-01"), "Asia/Shanghai")
	if gs.MakeupMonthlyLimit > 0 {
		used, err := gameRepo.CountUserMakeupCheckinsInRange(ctx, userID, monthStart, monthEnd)
		if err != nil {
			return nil, err
		}
		if used >= gs.MakeupMonthlyLimit {
			return nil, ErrCheckinMakeupMonthlyLimitReached
		}
	}

	record, err := gameRepo.CreateMakeupCheckin(ctx, userID, trimmedDate, userTZ, monthStart, monthEnd, gs.MakeupMonthlyLimit)
	if err != nil {
		return nil, err
	}
	s.invalidateCaches(ctx, userID)
	return record, nil
}

func clampWinRate(rate float64) float64 {
	if math.IsNaN(rate) || math.IsInf(rate, 0) || rate < 0 {
		return 0
	}
	if rate > 100 {
		return 100
	}
	return math.Round(rate*100) / 100
}

func normalizeSelectedSlot(slot int) int {
	if slot < 0 || slot >= checkinGameSlotCount {
		return 0
	}
	return slot
}

func applyCritMultiplier(base float64, mult float64) float64 {
	if mult <= 1.0 {
		return QuantizeUsageBillingAmount(base)
	}
	return decimal.NewFromFloat(base).
		Mul(decimal.NewFromFloat(mult)).
		Round(UsageBillingMonetaryScale).
		InexactFloat64()
}

func normalizeGameMode(mode string) string {
	switch strings.TrimSpace(mode) {
	case CheckinGameModeLuckyWheel:
		return CheckinGameModeLuckyWheel
	case CheckinGameModeCardFlip:
		return CheckinGameModeCardFlip
	case CheckinGameModeMakeup:
		return CheckinGameModeMakeup
	default:
		return CheckinGameModeClassic
	}
}

func normalizeGameOutcome(outcome string) string {
	switch strings.TrimSpace(outcome) {
	case CheckinGameOutcomeWin, CheckinGameOutcomeCrit, CheckinGameOutcomeStreakDouble, CheckinGameOutcomeConsolation, CheckinGameOutcomeMakeup:
		return strings.TrimSpace(outcome)
	default:
		return CheckinGameOutcomeWin
	}
}
