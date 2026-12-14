package service

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

const (
	SettingKeyCheckinGameEnabled            = "checkin_game_enabled"
	SettingKeyCheckinGameBaseWinRate        = "checkin_game_base_win_rate"
	SettingKeyCheckinGameTaskStep           = "checkin_game_task_step"
	SettingKeyCheckinGameConsolationReward  = "checkin_game_consolation_reward"
	SettingKeyCheckinGameTask2PaidThreshold = "checkin_game_task2_paid_threshold"
	SettingKeyCheckinGameTask3PaidThreshold = "checkin_game_task3_paid_threshold"

	defaultCheckinGameEnabled            = true
	defaultCheckinGameBaseWinRate        = 25.0
	defaultCheckinGameTaskStep           = 25.0
	defaultCheckinGameConsolationReward  = 0.10
	defaultCheckinGameTask2PaidThreshold = 5.0
	defaultCheckinGameTask3PaidThreshold = 15.0
	checkinGameSlotCount                 = 4

	CheckinGameModeClassic  = "classic"
	CheckinGameModeCardFlip = "card_flip"

	CheckinGameOutcomeWin         = "win"
	CheckinGameOutcomeCrit        = "crit"
	CheckinGameOutcomeConsolation = "consolation"
)

var (
	ErrCheckinNoCritCardAvailable = infraerrors.Conflict("CHECKIN_NO_CRIT_CARD", "no available crit card")
)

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
	GameEnabled        bool    `json:"game_enabled"`
	BaseWinRate        float64 `json:"base_win_rate"`
	TaskStep           float64 `json:"task_step"`
	ConsolationReward  float64 `json:"consolation_reward"`
	Task2PaidThreshold float64 `json:"task2_paid_threshold"`
	Task3PaidThreshold float64 `json:"task3_paid_threshold"`
}

// CheckinGameRepository is an optional extension implemented by the SQL repository
// so existing mock implementations of CheckinRepository remain backward compatible.
type CheckinGameRepository interface {
	GetUserGameActivity(ctx context.Context, userID int64, dayStart, dayEnd, inviteSince time.Time) (CheckinGameActivity, error)
	ListAvailableCritCards(ctx context.Context, userID int64) ([]CheckinCritCard, error)
	CreateAndCreditGame(
		ctx context.Context,
		userID int64,
		checkinDate string,
		useCritCard bool,
		buildRecord func(card *CheckinCritCard) (*CheckinRecord, error),
	) (*CheckinRecord, error)
}

func (s *CheckinService) loadGameSettings(ctx context.Context) CheckinGameSettings {
	return CheckinGameSettings{
		GameEnabled:        s.readBoolSetting(ctx, SettingKeyCheckinGameEnabled, defaultCheckinGameEnabled),
		BaseWinRate:        s.readRangedFloatSetting(ctx, SettingKeyCheckinGameBaseWinRate, defaultCheckinGameBaseWinRate, 0, 100),
		TaskStep:           s.readRangedFloatSetting(ctx, SettingKeyCheckinGameTaskStep, defaultCheckinGameTaskStep, 0, 100),
		ConsolationReward:  s.readRangedFloatSetting(ctx, SettingKeyCheckinGameConsolationReward, defaultCheckinGameConsolationReward, 0, 100),
		Task2PaidThreshold: s.readRangedFloatSetting(ctx, SettingKeyCheckinGameTask2PaidThreshold, defaultCheckinGameTask2PaidThreshold, 0.01, 10000),
		Task3PaidThreshold: s.readRangedFloatSetting(ctx, SettingKeyCheckinGameTask3PaidThreshold, defaultCheckinGameTask3PaidThreshold, 0.01, 10000),
	}
}

func (s *CheckinService) buildGameState(ctx context.Context, userID int64, now time.Time) (*CheckinGameState, error) {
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
			Description:  "今日通过 Loomex Agent 完成至少 1 次有效请求",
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
	case CheckinGameModeCardFlip:
		return CheckinGameModeCardFlip
	default:
		return CheckinGameModeClassic
	}
}

func normalizeGameOutcome(outcome string) string {
	switch strings.TrimSpace(outcome) {
	case CheckinGameOutcomeWin, CheckinGameOutcomeCrit, CheckinGameOutcomeConsolation:
		return strings.TrimSpace(outcome)
	default:
		return CheckinGameOutcomeWin
	}
}
