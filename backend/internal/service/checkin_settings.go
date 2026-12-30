package service

import (
	"context"
	"encoding/json"
	"math"
	"strconv"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	SettingKeyCheckinEnabled               = "checkin_enabled"
	SettingKeyCheckinMinReward             = "checkin_min_reward"
	SettingKeyCheckinMaxReward             = "checkin_max_reward"
	SettingKeyCheckinDistributionEnabled   = "checkin_distribution_enabled"
	SettingKeyCheckinDistributionConfig    = "checkin_distribution_config"
	SettingKeyCheckinLuckyBonusEnabled     = "checkin_lucky_bonus_enabled"
	SettingKeyCheckinLuckyBonusSuccessRate = "checkin_lucky_bonus_success_rate"
)

type CheckinSettings struct {
	Enabled            bool                        `json:"enabled"`
	MinReward          float64                     `json:"min_reward"`
	MaxReward          float64                     `json:"max_reward"`
	BonusEnabled       bool                        `json:"bonus_enabled"`
	BonusSuccessRate   float64                     `json:"bonus_success_rate"`
	Distribution       []CheckinDistributionBucket `json:"distribution"`
	GameEnabled            *bool    `json:"game_enabled,omitempty"`
	BaseWinRate            *float64 `json:"base_win_rate,omitempty"`
	TaskStep               *float64 `json:"task_step,omitempty"`
	ConsolationReward      *float64 `json:"consolation_reward,omitempty"`
	Task2PaidThreshold     *float64 `json:"task2_paid_threshold,omitempty"`
	Task3PaidThreshold     *float64 `json:"task3_paid_threshold,omitempty"`
	StreakCycleDays        *int     `json:"streak_cycle_days,omitempty"`
	StreakMakeupRewardDay  *int     `json:"streak_makeup_reward_day,omitempty"`
	StreakDoubleRewardDay  *int     `json:"streak_double_reward_day,omitempty"`
	StreakDoubleMultiplier *float64 `json:"streak_double_multiplier,omitempty"`
	MakeupCardTTLDays      *int     `json:"makeup_card_ttl_days,omitempty"`
	MakeupMonthlyLimit     *int     `json:"makeup_monthly_limit,omitempty"`
	WheelInviteDailyLimit  *int     `json:"wheel_invite_daily_limit,omitempty"`
	NoBonusPenaltyDays     *int     `json:"no_bonus_penalty_days,omitempty"`
	NoBonusConsolationRate *float64 `json:"no_bonus_consolation_rate,omitempty"`
}

func (s *CheckinService) GetSettings(ctx context.Context) CheckinSettings {
	c := s.loadSettings(ctx)
	g := s.loadGameSettings(ctx)
	gameEnabled := g.GameEnabled
	baseWinRate := g.BaseWinRate
	taskStep := g.TaskStep
	consolationReward := g.ConsolationReward
	task2Threshold := g.Task2PaidThreshold
	task3Threshold := g.Task3PaidThreshold
	streakCycleDays := g.StreakCycleDays
	streakMakeupDay := g.StreakMakeupRewardDay
	streakDoubleDay := g.StreakDoubleRewardDay
	streakDoubleMult := g.StreakDoubleMultiplier
	makeupCardTTL := g.MakeupCardTTLDays
	makeupMonthlyLimit := g.MakeupMonthlyLimit
	wheelInviteLimit := g.WheelInviteDailyLimit
	noBonusPenaltyDays := g.NoBonusPenaltyDays
	noBonusConsolationRate := g.NoBonusConsolationRate
	return CheckinSettings{
		Enabled:                c.Enabled,
		MinReward:              c.MinReward,
		MaxReward:              c.MaxReward,
		BonusEnabled:           c.LuckyBonusEnabled,
		BonusSuccessRate:       c.LuckyBonusSuccessRate,
		Distribution:           c.Distribution,
		GameEnabled:            &gameEnabled,
		BaseWinRate:            &baseWinRate,
		TaskStep:               &taskStep,
		ConsolationReward:      &consolationReward,
		Task2PaidThreshold:     &task2Threshold,
		Task3PaidThreshold:     &task3Threshold,
		StreakCycleDays:        &streakCycleDays,
		StreakMakeupRewardDay:  &streakMakeupDay,
		StreakDoubleRewardDay:  &streakDoubleDay,
		StreakDoubleMultiplier: &streakDoubleMult,
		MakeupCardTTLDays:      &makeupCardTTL,
		MakeupMonthlyLimit:     &makeupMonthlyLimit,
		WheelInviteDailyLimit:  &wheelInviteLimit,
		NoBonusPenaltyDays:     &noBonusPenaltyDays,
		NoBonusConsolationRate: &noBonusConsolationRate,
	}
}

func (s *CheckinService) UpdateSettings(ctx context.Context, c CheckinSettings) error {
	for _, n := range []float64{c.MinReward, c.MaxReward, c.BonusSuccessRate} {
		if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
			return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", "invalid check-in amount or probability")
		}
	}
	if c.MaxReward < c.MinReward || c.MaxReward > 10000 || c.BonusSuccessRate > 100 {
		return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", "invalid reward range or success rate")
	}
	if len(c.Distribution) > 0 {
		if err := validateCheckinDistributionBuckets(c.Distribution); err != nil {
			return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", err.Error())
		}
	}
	distribution, err := json.Marshal(c.Distribution)
	if err != nil {
		return err
	}
	updates := map[string]string{
		SettingKeyCheckinEnabled:               strconv.FormatBool(c.Enabled),
		SettingKeyCheckinMinReward:             strconv.FormatFloat(c.MinReward, 'f', 8, 64),
		SettingKeyCheckinMaxReward:             strconv.FormatFloat(c.MaxReward, 'f', 8, 64),
		SettingKeyCheckinLuckyBonusEnabled:     strconv.FormatBool(c.BonusEnabled),
		SettingKeyCheckinLuckyBonusSuccessRate: strconv.FormatFloat(c.BonusSuccessRate, 'f', 4, 64),
		SettingKeyCheckinDistributionEnabled:   strconv.FormatBool(len(c.Distribution) > 0),
		SettingKeyCheckinDistributionConfig:    string(distribution),
	}
	if c.GameEnabled != nil {
		updates[SettingKeyCheckinGameEnabled] = strconv.FormatBool(*c.GameEnabled)
	}
	if c.BaseWinRate != nil {
		if math.IsNaN(*c.BaseWinRate) || math.IsInf(*c.BaseWinRate, 0) || *c.BaseWinRate < 0 || *c.BaseWinRate > 100 {
			return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", "invalid base win rate")
		}
		updates[SettingKeyCheckinGameBaseWinRate] = strconv.FormatFloat(*c.BaseWinRate, 'f', 2, 64)
	}
	if c.TaskStep != nil {
		if math.IsNaN(*c.TaskStep) || math.IsInf(*c.TaskStep, 0) || *c.TaskStep < 0 || *c.TaskStep > 100 {
			return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", "invalid task win rate step")
		}
		updates[SettingKeyCheckinGameTaskStep] = strconv.FormatFloat(*c.TaskStep, 'f', 2, 64)
	}
	if c.ConsolationReward != nil {
		if math.IsNaN(*c.ConsolationReward) || math.IsInf(*c.ConsolationReward, 0) || *c.ConsolationReward < 0 || *c.ConsolationReward > 100 {
			return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", "invalid consolation reward")
		}
		updates[SettingKeyCheckinGameConsolationReward] = strconv.FormatFloat(*c.ConsolationReward, 'f', 8, 64)
	}
	if c.Task2PaidThreshold != nil {
		if math.IsNaN(*c.Task2PaidThreshold) || math.IsInf(*c.Task2PaidThreshold, 0) || *c.Task2PaidThreshold <= 0 || *c.Task2PaidThreshold > 10000 {
			return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", "invalid task2 paid threshold")
		}
		updates[SettingKeyCheckinGameTask2PaidThreshold] = strconv.FormatFloat(*c.Task2PaidThreshold, 'f', 2, 64)
	}
	if c.Task3PaidThreshold != nil {
		if math.IsNaN(*c.Task3PaidThreshold) || math.IsInf(*c.Task3PaidThreshold, 0) || *c.Task3PaidThreshold <= 0 || *c.Task3PaidThreshold > 10000 {
			return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", "invalid task3 paid threshold")
		}
		updates[SettingKeyCheckinGameTask3PaidThreshold] = strconv.FormatFloat(*c.Task3PaidThreshold, 'f', 2, 64)
	}
	cycleDays := s.loadGameSettings(ctx).StreakCycleDays
	if c.StreakCycleDays != nil {
		if *c.StreakCycleDays < 2 || *c.StreakCycleDays > 31 {
			return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", "invalid streak cycle days")
		}
		cycleDays = *c.StreakCycleDays
		updates[SettingKeyCheckinStreakCycleDays] = strconv.Itoa(*c.StreakCycleDays)
	}
	if c.StreakMakeupRewardDay != nil {
		if *c.StreakMakeupRewardDay < 0 || *c.StreakMakeupRewardDay > cycleDays {
			return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", "invalid streak makeup reward day")
		}
		updates[SettingKeyCheckinStreakMakeupRewardDay] = strconv.Itoa(*c.StreakMakeupRewardDay)
	}
	if c.StreakDoubleRewardDay != nil {
		if *c.StreakDoubleRewardDay < 0 || *c.StreakDoubleRewardDay > cycleDays {
			return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", "invalid streak double reward day")
		}
		updates[SettingKeyCheckinStreakDoubleRewardDay] = strconv.Itoa(*c.StreakDoubleRewardDay)
	}
	if c.StreakDoubleMultiplier != nil {
		if math.IsNaN(*c.StreakDoubleMultiplier) || math.IsInf(*c.StreakDoubleMultiplier, 0) || *c.StreakDoubleMultiplier < 1.0 || *c.StreakDoubleMultiplier > 5.0 {
			return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", "invalid streak double multiplier")
		}
		updates[SettingKeyCheckinStreakDoubleMultiplier] = strconv.FormatFloat(*c.StreakDoubleMultiplier, 'f', 2, 64)
	}
	if c.MakeupCardTTLDays != nil {
		if *c.MakeupCardTTLDays < 1 || *c.MakeupCardTTLDays > 180 {
			return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", "invalid makeup card ttl days")
		}
		updates[SettingKeyCheckinMakeupCardTTLDays] = strconv.Itoa(*c.MakeupCardTTLDays)
	}
	if c.MakeupMonthlyLimit != nil {
		if *c.MakeupMonthlyLimit < 0 || *c.MakeupMonthlyLimit > 31 {
			return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", "invalid makeup monthly limit")
		}
		updates[SettingKeyCheckinMakeupMonthlyLimit] = strconv.Itoa(*c.MakeupMonthlyLimit)
	}
	if c.WheelInviteDailyLimit != nil {
		if *c.WheelInviteDailyLimit < 0 || *c.WheelInviteDailyLimit > 20 {
			return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", "invalid wheel invite daily limit")
		}
		updates[SettingKeyCheckinWheelInviteDailyLimit] = strconv.Itoa(*c.WheelInviteDailyLimit)
	}
	if c.NoBonusPenaltyDays != nil {
		if *c.NoBonusPenaltyDays < 0 || *c.NoBonusPenaltyDays > 30 {
			return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", "invalid no-bonus penalty days")
		}
		updates[SettingKeyCheckinNoBonusPenaltyDays] = strconv.Itoa(*c.NoBonusPenaltyDays)
	}
	if c.NoBonusConsolationRate != nil {
		if math.IsNaN(*c.NoBonusConsolationRate) || math.IsInf(*c.NoBonusConsolationRate, 0) || *c.NoBonusConsolationRate < 0 || *c.NoBonusConsolationRate > 100 {
			return infraerrors.BadRequest("CHECKIN_INVALID_SETTINGS", "invalid no-bonus consolation rate")
		}
		updates[SettingKeyCheckinNoBonusConsolationRate] = strconv.FormatFloat(*c.NoBonusConsolationRate, 'f', 2, 64)
	}
	return s.settingRepo.SetMultiple(ctx, updates)
}
