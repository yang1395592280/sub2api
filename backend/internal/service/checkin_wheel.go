package service

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

const (
	SettingKeyCheckinWheelInviteDailyLimit = "checkin_wheel_invite_daily_limit"

	defaultCheckinWheelInviteDailyLimit = 5
	checkinWheelSlotCount               = 8

	CheckinGameModeLuckyWheel = "lucky_wheel"

	CheckinWheelSourceDailyBase   = "daily_base"
	CheckinWheelSourceInviteBonus = "invite_bonus"

	CheckinWheelPrizeAmount     = "amount"
	CheckinWheelPrizeDoubleCrit = "double_crit"
	CheckinWheelPrizeMakeupCard = "makeup_card"
)

var (
	ErrCheckinNoSpinsLeft = infraerrors.Conflict("CHECKIN_NO_SPINS_LEFT", "今日抽奖次数已用完，邀请好友今日激活 Loomex Agent 可获当天额外抽奖机会")
)

type CheckinWheelSlot struct {
	Index       int     `json:"index"`
	Label       string  `json:"label"`
	SubLabel    string  `json:"sub_label,omitempty"`
	PrizeType   string  `json:"prize_type"` // amount | double_crit | makeup_card
	Amount      float64 `json:"amount"`
	BaseAmount  float64 `json:"base_amount"`
	Tier        string  `json:"tier"` // normal | gold | jackpot | crit | makeup
	Upgraded    bool    `json:"upgraded"`
	UpgradeTier int     `json:"upgrade_tier"` // 0 = fixed, 1 = upgraded by task 1, 2 = upgraded by task 2
	Weight      int     `json:"weight"`
}

type CheckinWheelSpin struct {
	ID                  int64     `json:"id"`
	SpinIndex           int       `json:"spin_index"`
	Source              string    `json:"source"` // daily_base | invite_bonus
	SlotIndex           int       `json:"slot_index"`
	SlotLabel           string    `json:"slot_label"`
	PrizeType           string    `json:"prize_type"`
	RewardAmount        float64   `json:"reward_amount"`
	Multiplier          float64   `json:"multiplier"`
	UpgradeLevel        int       `json:"upgrade_level"`
	CritCardID          *int64    `json:"crit_card_id,omitempty"`
	StreakDoubleApplied bool      `json:"streak_double_applied"`
	MakeupCardGranted   bool      `json:"makeup_card_granted"`
	CreatedAt           time.Time `json:"created_at"`
}

type CheckinWheelState struct {
	Enabled              bool               `json:"enabled"`
	Slots                []CheckinWheelSlot `json:"slots"`
	UpgradeLevel         int                `json:"upgrade_level"`
	UpgradedSlotCount    int                `json:"upgraded_slot_count"`
	Task1Done            bool               `json:"task1_done"`
	Task2Done            bool               `json:"task2_done"`
	Task2Threshold       float64            `json:"task2_threshold"`
	Task2Progress        float64            `json:"task2_progress"`
	BaseSpinsTotal       int                `json:"base_spins_total"`
	BaseSpinsUsed        int                `json:"base_spins_used"`
	InviteDailyLimit     int                `json:"invite_daily_limit"`
	TodayInvitedCount    int                `json:"today_invited_count"`
	InviteSpinsEarned    int                `json:"invite_spins_earned"`
	InviteSpinsUsed      int                `json:"invite_spins_used"`
	RemainingSpins       int                `json:"remaining_spins"`
	RemainingBaseSpins   int                `json:"remaining_base_spins"`
	RemainingInviteSpins int                `json:"remaining_invite_spins"`
	TodayTotalReward     float64            `json:"today_total_reward"`
	TodaySpins           []CheckinWheelSpin `json:"today_spins"`
	NextSpinIsDoubleDay  bool               `json:"next_spin_is_double_day"`
	AvailableCritCards   int                `json:"available_crit_cards"`
	NextCritCard         *CheckinCritCard   `json:"next_crit_card,omitempty"`
}

// CheckinWheelRepository extends CheckinGameRepository with lucky-wheel spin persistence.
// Kept optional so legacy mock repositories continue to compile and pass unit tests.
type CheckinWheelRepository interface {
	ListTodayWheelSpins(ctx context.Context, userID int64, checkinDate string) ([]CheckinWheelSpin, error)
	CountTodayGrantedAgentInvites(ctx context.Context, userID int64, dayStart, dayEnd time.Time) (int, error)
	CreateAndCreditWheelBaseSpin(
		ctx context.Context,
		userID int64,
		checkinDate string,
		useCritCard bool,
		grantStreakMakeupCard bool,
		makeupCardTTLDays int,
		build func(card *CheckinCritCard) (*CheckinRecord, *CheckinWheelSpin, error),
	) (*CheckinRecord, *CheckinWheelSpin, error)
	CreateAndCreditWheelInviteSpin(
		ctx context.Context,
		userID int64,
		checkinDate string,
		dayStart, dayEnd time.Time,
		inviteDailyLimit int,
		useCritCard bool,
		makeupCardTTLDays int,
		build func(spinIndex int, card *CheckinCritCard) (*CheckinWheelSpin, error),
	) (*CheckinRecord, *CheckinWheelSpin, error)
}

func wheelAmountAtFraction(minR, maxR, fraction float64) float64 {
	if maxR <= minR {
		return roundWheelDisplayAmount(minR)
	}
	raw := minR + (maxR-minR)*fraction
	return roundWheelDisplayAmount(raw)
}

func roundWheelDisplayAmount(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	// Preserve fine precision for very small rewards (e.g. $0.002~$0.020), round cleanly to 2 decimals for >= $0.10.
	if v >= 0.1 {
		return decimal.NewFromFloat(v).Round(2).InexactFloat64()
	}
	return decimal.NewFromFloat(v).Round(4).InexactFloat64()
}

func formatWheelSlotMoney(v float64) string {
	if v >= 0.1 {
		return fmt.Sprintf("$%.2f", v)
	}
	s := strconv.FormatFloat(v, 'f', 4, 64)
	for len(s) > 0 && s[len(s)-1] == '0' {
		s = s[:len(s)-1]
	}
	if len(s) > 0 && s[len(s)-1] == '.' {
		s = s[:len(s)-1]
	}
	return "$" + s
}

func computeWheelUpgradeLevel(task1Done, task2Done bool) (level int, upgradedSlots int) {
	if task1Done && task2Done {
		return 2, 4
	}
	if task1Done || task2Done {
		return 1, 2
	}
	return 0, 0
}

// buildWheelSlots constructs the 8-slot wheel matching the finalized dark-gold/emerald UI:
// Slot 0 (top-right): normal -> Lv.2 gold
// Slot 1 (upper-right): normal -> Lv.1 gold
// Slot 2 (lower-right): normal -> Lv.1 gold
// Slot 3 (bottom-right): Jackpot (always bright gold)
// Slot 4 (bottom-left): 2x Crit (emerald special)
// Slot 5 (lower-left): Makeup Card (special)
// Slot 6 (upper-left): normal -> Lv.2 gold
// Slot 7 (top-left): steady base floor
func buildWheelSlots(
	settings checkinSettings,
	gs CheckinGameSettings,
	task1Done, task2Done bool,
	multiplier float64,
	suppressMakeupSlot bool,
	noBonusPenaltyActive bool,
) []CheckinWheelSlot {
	if multiplier < 1.0 {
		multiplier = 1.0
	}
	minR := settings.MinReward
	maxR := settings.MaxReward
	if maxR < minR {
		maxR = minR
	}

	lv1Upgraded := task1Done || task2Done
	lv2Upgraded := task1Done && task2Done

	floorAmt := wheelAmountAtFraction(minR, maxR, 0.21)
	if gs.ConsolationReward > floorAmt && gs.ConsolationReward <= maxR {
		floorAmt = roundWheelDisplayAmount(gs.ConsolationReward)
	}
	floorSubLabel := ""
	if noBonusPenaltyActive && gs.NoBonusConsolationRate > 0 {
		if gs.ConsolationReward > 0 && gs.ConsolationReward <= maxR {
			floorAmt = roundWheelDisplayAmount(gs.ConsolationReward)
		} else {
			floorAmt = roundWheelDisplayAmount(minR)
		}
		floorSubLabel = "保底"
	}

	makeMoneySlot := func(idx int, baseFrac, upFrac float64, upgraded bool, upgradeTier int, baseWeight, upWeight int, forceTier, subLabel string) CheckinWheelSlot {
		baseAmt := wheelAmountAtFraction(minR, maxR, baseFrac)
		if upgraded {
			baseAmt = wheelAmountAtFraction(minR, maxR, upFrac)
		}
		finalAmt := roundWheelDisplayAmount(applyCritMultiplier(baseAmt, multiplier))
		tier := forceTier
		if tier == "" {
			if upgraded {
				tier = "gold"
			} else {
				tier = "normal"
			}
		}
		weight := baseWeight
		if upgraded {
			weight = upWeight
		}
		return CheckinWheelSlot{
			Index:       idx,
			Label:       formatWheelSlotMoney(finalAmt),
			SubLabel:    subLabel,
			PrizeType:   CheckinWheelPrizeAmount,
			Amount:      finalAmt,
			BaseAmount:  baseAmt,
			Tier:        tier,
			Upgraded:    upgraded,
			UpgradeTier: upgradeTier,
			Weight:      weight,
		}
	}

	slot0 := makeMoneySlot(0, 0.41, 0.70, lv2Upgraded, 2, 16, 18, "", "")
	slot1 := makeMoneySlot(1, 0.28, 0.58, lv1Upgraded, 1, 18, 20, "", "")
	slot2 := makeMoneySlot(2, 0.36, 0.74, lv1Upgraded, 1, 14, 18, "", "")

	jackpotBase := roundWheelDisplayAmount(maxR)
	jackpotAmt := roundWheelDisplayAmount(applyCritMultiplier(jackpotBase, multiplier))
	jackpotWeight := 4
	if lv2Upgraded {
		jackpotWeight = 10
	} else if lv1Upgraded {
		jackpotWeight = 7
	}
	slot3 := CheckinWheelSlot{
		Index:       3,
		Label:       formatWheelSlotMoney(jackpotAmt),
		SubLabel:    "大奖",
		PrizeType:   CheckinWheelPrizeAmount,
		Amount:      jackpotAmt,
		BaseAmount:  jackpotBase,
		Tier:        "jackpot",
		Upgraded:    true,
		UpgradeTier: 0,
		Weight:      jackpotWeight,
	}

	critWeight := 7
	if lv2Upgraded {
		critWeight = 12
	} else if lv1Upgraded {
		critWeight = 9
	}
	slot4 := CheckinWheelSlot{
		Index:       4,
		Label:       "2×",
		SubLabel:    "暴击",
		PrizeType:   CheckinWheelPrizeDoubleCrit,
		Amount:      0,
		BaseAmount:  0,
		Tier:        "crit",
		Upgraded:    false,
		UpgradeTier: 0,
		Weight:      critWeight,
	}

	makeupSlotWeight := 6
	if suppressMakeupSlot {
		// 连签 D5 基础签到已必赠 1 张补签卡，本次基础转盘屏蔽补签卡格权重，避免单次签到双发
		makeupSlotWeight = 0
	}
	slot5 := CheckinWheelSlot{
		Index:       5,
		Label:       "补签卡",
		SubLabel:    "+1 张",
		PrizeType:   CheckinWheelPrizeMakeupCard,
		Amount:      0,
		BaseAmount:  0,
		Tier:        "makeup",
		Upgraded:    false,
		UpgradeTier: 0,
		Weight:      makeupSlotWeight,
	}

	slot6 := makeMoneySlot(6, 0.30, 0.64, lv2Upgraded, 2, 17, 17, "", "")

	floorWeight := 22
	if lv2Upgraded {
		floorWeight = 8
	} else if lv1Upgraded {
		floorWeight = 14
	}
	floorFinal := roundWheelDisplayAmount(applyCritMultiplier(floorAmt, multiplier))
	slot7 := CheckinWheelSlot{
		Index:       7,
		Label:       formatWheelSlotMoney(floorFinal),
		SubLabel:    floorSubLabel,
		PrizeType:   CheckinWheelPrizeAmount,
		Amount:      floorFinal,
		BaseAmount:  floorAmt,
		Tier:        "normal",
		Upgraded:    false,
		UpgradeTier: 0,
		Weight:      floorWeight,
	}

	slots := []CheckinWheelSlot{slot0, slot1, slot2, slot3, slot4, slot5, slot6, slot7}
	// When user has skipped lucky bonus for N consecutive check-in days, shift weight heavily
	// toward the consolation floor slot (default 85%) until they play lucky bonus once.
	if noBonusPenaltyActive && gs.NoBonusConsolationRate > 0 {
		rate := gs.NoBonusConsolationRate
		if rate >= 100 {
			for i := 0; i < 7; i++ {
				slots[i].Weight = 0
			}
			slots[7].Weight = 100
		} else {
			otherWeight := 0
			for i := 0; i < 7; i++ {
				if slots[i].Weight > 0 {
					otherWeight += slots[i].Weight
				}
			}
			if otherWeight > 0 {
				computed := int(math.Round(float64(otherWeight) * rate / (100.0 - rate)))
				if computed < 1 {
					computed = 1
				}
				slots[7].Weight = computed
			}
		}
	}
	return slots
}

func (s *CheckinService) rollWheelSlot(slots []CheckinWheelSlot) CheckinWheelSlot {
	if len(slots) == 0 {
		return CheckinWheelSlot{}
	}
	totalWeight := 0
	for _, sl := range slots {
		if sl.Weight > 0 {
			totalWeight += sl.Weight
		}
	}
	if totalWeight <= 0 {
		return slots[0]
	}
	s.randMu.Lock()
	target := s.randSource.Intn(totalWeight)
	s.randMu.Unlock()

	acc := 0
	for _, sl := range slots {
		if sl.Weight <= 0 {
			continue
		}
		acc += sl.Weight
		if target < acc {
			return sl
		}
	}
	return slots[len(slots)-1]
}

// effectiveWheelInviteDailyLimit synchronizes the wheel's invite spin cap with the
// Loomex Agent invite reward daily cap so the wheel UI never promises more daily invite
// spins than the invite activation pipeline can actually grant.
func (s *CheckinService) effectiveWheelInviteDailyLimit(ctx context.Context, gs CheckinGameSettings) int {
	limit := gs.WheelInviteDailyLimit
	if limit <= 0 {
		return 0
	}
	inviteDailyCap := s.readIntSetting(ctx, SettingKeyLoomexAgentInviteDailyCap, DefaultLoomexAgentInviteDailyCap, 1, 50)
	if inviteDailyCap < limit {
		return inviteDailyCap
	}
	return limit
}

func (s *CheckinService) buildWheelState(
	ctx context.Context,
	userID int64,
	now time.Time,
	today string,
	checkedToday bool,
	settings checkinSettings,
	gs CheckinGameSettings,
	streak *CheckinStreakState,
	gameState *CheckinGameState,
	noBonusPenaltyActive bool,
) (*CheckinWheelState, error) {
	if !gs.GameEnabled || gameState == nil {
		return nil, nil
	}
	wheelRepo, hasWheelRepo := s.repo.(CheckinWheelRepository)

	task1Done := false
	task2Done := false
	task2Progress := 0.0
	for _, t := range gameState.Tasks {
		switch t.Key {
		case "agent_active":
			task1Done = t.Completed
		case "paid_spend":
			task2Done = t.Completed
			task2Progress = t.Progress
		}
	}

	upgradeLevel, upgradedCount := computeWheelUpgradeLevel(task1Done, task2Done)

	var todaySpins []CheckinWheelSpin
	todayInvited := 0
	if hasWheelRepo {
		var err error
		todaySpins, err = wheelRepo.ListTodayWheelSpins(ctx, userID, today)
		if err != nil {
			return nil, err
		}
		dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		dayEnd := dayStart.Add(24 * time.Hour)
		todayInvited, err = wheelRepo.CountTodayGrantedAgentInvites(ctx, userID, dayStart, dayEnd)
		if err != nil {
			return nil, err
		}
	} else {
		todaySpins = []CheckinWheelSpin{}
	}

	baseUsed := 0
	inviteUsed := 0
	todayTotalReward := 0.0
	for _, sp := range todaySpins {
		if sp.Source == CheckinWheelSourceInviteBonus {
			inviteUsed++
		} else {
			baseUsed++
		}
		todayTotalReward += sp.RewardAmount
	}
	// Backfill compatibility: if the user checked in today before migrating to wheel spins,
	// treat base spin as used so they don't get a duplicate daily_base checkin_records conflict.
	if checkedToday && baseUsed == 0 {
		baseUsed = 1
	}

	inviteLimit := s.effectiveWheelInviteDailyLimit(ctx, gs)
	inviteEarned := todayInvited
	if inviteEarned > inviteLimit {
		inviteEarned = inviteLimit
	}

	remBase := 1 - baseUsed
	if remBase < 0 {
		remBase = 0
	}
	remInvite := inviteEarned - inviteUsed
	if remInvite < 0 {
		remInvite = 0
	}

	nextIsDoubleDay := remBase > 0 && streak != nil && streak.TodayIsDoubleDay
	displayMult := 1.0
	if nextIsDoubleDay && streak.DoubleMultiplier > 1.0 {
		displayMult = streak.DoubleMultiplier
	}

	suppressMakeupSlot := remBase > 0 && streak != nil && streak.TodayGrantsMakeupCard
	slots := buildWheelSlots(settings, gs, task1Done, task2Done, displayMult, suppressMakeupSlot, noBonusPenaltyActive)

	return &CheckinWheelState{
		Enabled:              true,
		Slots:                slots,
		UpgradeLevel:         upgradeLevel,
		UpgradedSlotCount:    upgradedCount,
		Task1Done:            task1Done,
		Task2Done:            task2Done,
		Task2Threshold:       gs.Task2PaidThreshold,
		Task2Progress:        task2Progress,
		BaseSpinsTotal:       1,
		BaseSpinsUsed:        baseUsed,
		InviteDailyLimit:     inviteLimit,
		TodayInvitedCount:    todayInvited,
		InviteSpinsEarned:    inviteEarned,
		InviteSpinsUsed:      inviteUsed,
		RemainingSpins:       remBase + remInvite,
		RemainingBaseSpins:   remBase,
		RemainingInviteSpins: remInvite,
		TodayTotalReward:     roundTo8(todayTotalReward),
		TodaySpins:           todaySpins,
		NextSpinIsDoubleDay:  nextIsDoubleDay,
		AvailableCritCards:   gameState.AvailableCritCards,
		NextCritCard:         gameState.NextCritCard,
	}, nil
}

func (s *CheckinService) executeWheelSpinReward(
	settings checkinSettings,
	gs CheckinGameSettings,
	task1Done, task2Done bool,
	isDoubleDay bool,
	suppressMakeupSlot bool,
	noBonusPenaltyActive bool,
	card *CheckinCritCard,
) (slot CheckinWheelSlot, rewardAmount float64, mult float64, outcome string, grantSlotMakeup bool) {
	mult = 1.0
	if isDoubleDay && gs.StreakDoubleMultiplier > 1.0 {
		mult = gs.StreakDoubleMultiplier
	} else if card != nil && card.RewardMultiplier > 1.0 {
		mult = card.RewardMultiplier
	}

	slots := buildWheelSlots(settings, gs, task1Done, task2Done, mult, suppressMakeupSlot, noBonusPenaltyActive)
	slot = s.rollWheelSlot(slots)

	switch slot.PrizeType {
	case CheckinWheelPrizeDoubleCrit:
		// 2x Crit slot: roll a solid base reward from the upgraded mid-to-high range and double it!
		lowFrac := 0.35
		if task1Done && task2Done {
			lowFrac = 0.55
		} else if task1Done || task2Done {
			lowFrac = 0.45
		}
		minCrit := settings.MinReward + (settings.MaxReward-settings.MinReward)*lowFrac
		baseRoll := s.randomReward(minCrit, settings.MaxReward, nil)
		// Apply 2x crit (and if stacked with crit card / double day, apply card multiplier with cap)
		totalMult := 2.0 * mult
		if totalMult > 4.0 {
			totalMult = 4.0
		}
		rewardAmount = roundTo8(applyCritMultiplier(baseRoll, totalMult))
		mult = totalMult
		outcome = CheckinGameOutcomeCrit
		if isDoubleDay {
			outcome = CheckinGameOutcomeStreakDouble
		}
	case CheckinWheelPrizeMakeupCard:
		rewardAmount = 0
		grantSlotMakeup = true
		outcome = CheckinGameOutcomeWin
	default:
		rewardAmount = roundTo8(slot.Amount)
		if noBonusPenaltyActive && slot.Index == 7 {
			outcome = CheckinGameOutcomeConsolation
		} else if isDoubleDay {
			outcome = CheckinGameOutcomeStreakDouble
		} else if card != nil && mult > 1.0 {
			outcome = CheckinGameOutcomeCrit
		} else {
			outcome = CheckinGameOutcomeWin
		}
	}
	return slot, rewardAmount, mult, outcome, grantSlotMakeup
}
