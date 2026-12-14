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
	GameEnabled        *bool                       `json:"game_enabled,omitempty"`
	BaseWinRate        *float64                    `json:"base_win_rate,omitempty"`
	TaskStep           *float64                    `json:"task_step,omitempty"`
	ConsolationReward  *float64                    `json:"consolation_reward,omitempty"`
	Task2PaidThreshold *float64                    `json:"task2_paid_threshold,omitempty"`
	Task3PaidThreshold *float64                    `json:"task3_paid_threshold,omitempty"`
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
	return CheckinSettings{
		Enabled:            c.Enabled,
		MinReward:          c.MinReward,
		MaxReward:          c.MaxReward,
		BonusEnabled:       c.LuckyBonusEnabled,
		BonusSuccessRate:   c.LuckyBonusSuccessRate,
		Distribution:       c.Distribution,
		GameEnabled:        &gameEnabled,
		BaseWinRate:        &baseWinRate,
		TaskStep:           &taskStep,
		ConsolationReward:  &consolationReward,
		Task2PaidThreshold: &task2Threshold,
		Task3PaidThreshold: &task3Threshold,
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
	return s.settingRepo.SetMultiple(ctx, updates)
}
