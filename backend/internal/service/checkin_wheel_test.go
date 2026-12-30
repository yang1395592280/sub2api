package service

import (
	"context"
	"math/rand"
	"testing"
	"time"

	timezoneutil "github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/stretchr/testify/require"
)

type stubCheckinWheelRepo struct {
	stubCheckinGameRepo
	todayInvited int
	spins        []CheckinWheelSpin
}

func (r *stubCheckinWheelRepo) ListTodayWheelSpins(_ context.Context, _ int64, _ string) ([]CheckinWheelSpin, error) {
	out := make([]CheckinWheelSpin, len(r.spins))
	copy(out, r.spins)
	return out, nil
}

func (r *stubCheckinWheelRepo) CountTodayGrantedAgentInvites(_ context.Context, _ int64, _, _ time.Time) (int, error) {
	return r.todayInvited, nil
}

func (r *stubCheckinWheelRepo) CreateAndCreditWheelBaseSpin(
	_ context.Context,
	_ int64,
	checkinDate string,
	useCritCard bool,
	grantStreakMakeupCard bool,
	_ int,
	build func(card *CheckinCritCard) (*CheckinRecord, *CheckinWheelSpin, error),
) (*CheckinRecord, *CheckinWheelSpin, error) {
	var card *CheckinCritCard
	if useCritCard {
		if len(r.cards) == 0 {
			return nil, nil, ErrCheckinNoCritCardAvailable
		}
		c := r.cards[0]
		card = &c
		r.cards = r.cards[1:]
	}
	rec, sp, err := build(card)
	if err != nil {
		return nil, nil, err
	}
	if card != nil {
		rec.CritCardID = &card.ID
		sp.CritCardID = &card.ID
	}
	sp.ID = int64(len(r.spins) + 1)
	sp.SpinIndex = 1
	sp.Source = CheckinWheelSourceDailyBase
	r.spins = append(r.spins, *sp)
	r.saved = rec
	r.checkedIn = true
	r.dates = append(r.dates, checkinDate)
	if grantStreakMakeupCard {
		r.makeupGrantedCnt++
	}
	return rec, sp, nil
}

func (r *stubCheckinWheelRepo) CreateAndCreditWheelInviteSpin(
	_ context.Context,
	_ int64,
	_ string,
	_, _ time.Time,
	inviteDailyLimit int,
	useCritCard bool,
	_ int,
	build func(spinIndex int, card *CheckinCritCard) (*CheckinWheelSpin, error),
) (*CheckinRecord, *CheckinWheelSpin, error) {
	earned := r.todayInvited
	if earned > inviteDailyLimit {
		earned = inviteDailyLimit
	}
	used := 0
	for _, s := range r.spins {
		if s.Source == CheckinWheelSourceInviteBonus {
			used++
		}
	}
	if used >= earned {
		return nil, nil, ErrCheckinNoSpinsLeft
	}
	var card *CheckinCritCard
	if useCritCard {
		if len(r.cards) == 0 {
			return nil, nil, ErrCheckinNoCritCardAvailable
		}
		c := r.cards[0]
		card = &c
		r.cards = r.cards[1:]
	}
	nextIdx := len(r.spins) + 1
	sp, err := build(nextIdx, card)
	if err != nil {
		return nil, nil, err
	}
	if card != nil {
		sp.CritCardID = &card.ID
	}
	sp.ID = int64(nextIdx)
	sp.SpinIndex = nextIdx
	sp.Source = CheckinWheelSourceInviteBonus
	r.spins = append(r.spins, *sp)
	if r.saved != nil {
		r.saved.RewardAmount = roundTo8(r.saved.RewardAmount + sp.RewardAmount)
		r.saved.BaseRewardAmount = r.saved.RewardAmount
		r.saved.SelectedSlot = sp.SlotIndex
	}
	return r.saved, sp, nil
}

func newTestWheelCheckinService(repo *stubCheckinWheelRepo, extra map[string]string) *CheckinService {
	values := map[string]string{
		SettingKeyCheckinEnabled:               "true",
		SettingKeyCheckinMinReward:             "0.1",
		SettingKeyCheckinMaxReward:             "2.0",
		SettingKeyCheckinLuckyBonusEnabled:     "true",
		SettingKeyCheckinGameEnabled:           "true",
		SettingKeyCheckinGameConsolationReward: "0.5",
		SettingKeyCheckinGameTask2PaidThreshold: "5",
		SettingKeyCheckinWheelInviteDailyLimit: "5",
	}
	for k, v := range extra {
		values[k] = v
	}
	svc := NewCheckinService(repo, &stubGameSettingRepo{kv: values}, nil, nil)
	svc.randSource = rand.New(rand.NewSource(42))
	return svc
}

func TestCheckinWheel_UpgradeLevelsAndStatus(t *testing.T) {
	ctx := context.Background()
	repo := &stubCheckinWheelRepo{
		stubCheckinGameRepo: stubCheckinGameRepo{
			activity: CheckinGameActivity{AgentRequests: 0, TodayPaidSpend: 0},
		},
		todayInvited: 7, // exceeds daily limit 5
	}
	svc := newTestWheelCheckinService(repo, nil)

	// Lv.0: 0 upgraded slots, invite spins capped at 5
	st, err := svc.GetStatus(ctx, 1, "", "Asia/Shanghai")
	require.NoError(t, err)
	require.NotNil(t, st.Wheel)
	require.True(t, st.Wheel.Enabled)
	require.Len(t, st.Wheel.Slots, 8)
	require.Equal(t, 0, st.Wheel.UpgradeLevel)
	require.Equal(t, 0, st.Wheel.UpgradedSlotCount)
	require.Equal(t, 5, st.Wheel.InviteDailyLimit)
	require.Equal(t, 7, st.Wheel.TodayInvitedCount)
	require.Equal(t, 5, st.Wheel.InviteSpinsEarned)
	require.Equal(t, 6, st.Wheel.RemainingSpins)
	// Lucky bonus stays enabled in wheel mode when admin enables it; available only after winning cash today.
	require.True(t, st.BonusEnabled)
	require.False(t, st.BonusAvailable)

	// Lv.1: Agent request done -> 2 gold slots upgraded
	repo.activity.AgentRequests = 1
	st1, err := svc.GetStatus(ctx, 1, "", "Asia/Shanghai")
	require.NoError(t, err)
	require.Equal(t, 1, st1.Wheel.UpgradeLevel)
	require.Equal(t, 2, st1.Wheel.UpgradedSlotCount)
	require.True(t, st1.Wheel.Slots[1].Upgraded)
	require.True(t, st1.Wheel.Slots[2].Upgraded)
	require.False(t, st1.Wheel.Slots[0].Upgraded)

	// Lv.2: Agent request + paid spend >= $5 -> 4 gold slots upgraded
	repo.activity.TodayPaidSpend = 6.5
	st2, err := svc.GetStatus(ctx, 1, "", "Asia/Shanghai")
	require.NoError(t, err)
	require.Equal(t, 2, st2.Wheel.UpgradeLevel)
	require.Equal(t, 4, st2.Wheel.UpgradedSlotCount)
	require.True(t, st2.Wheel.Slots[0].Upgraded)
	require.True(t, st2.Wheel.Slots[6].Upgraded)
}

func TestCheckinWheel_BaseAndInviteExtraSpinsLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := &stubCheckinWheelRepo{
		stubCheckinGameRepo: stubCheckinGameRepo{
			activity: CheckinGameActivity{AgentRequests: 1, TodayPaidSpend: 5.0},
		},
		todayInvited: 2, // 1 base + 2 invite = 3 total spins
	}
	svc := newTestWheelCheckinService(repo, nil)

	// Spin 1: daily_base
	rec1, err := svc.CheckinWithOptions(ctx, 1, "Asia/Shanghai", CheckinClaimOptions{})
	require.NoError(t, err)
	require.NotNil(t, rec1.Spin)
	require.Equal(t, CheckinWheelSourceDailyBase, rec1.Spin.Source)
	require.Equal(t, 1, rec1.Spin.SpinIndex)
	require.Equal(t, 2, rec1.RemainingSpins)
	require.Equal(t, 2, rec1.RemainingInviteSpins)

	// Spin 2: invite_bonus #1
	rec2, err := svc.CheckinWithOptions(ctx, 1, "Asia/Shanghai", CheckinClaimOptions{})
	require.NoError(t, err)
	require.NotNil(t, rec2.Spin)
	require.Equal(t, CheckinWheelSourceInviteBonus, rec2.Spin.Source)
	require.Equal(t, 2, rec2.Spin.SpinIndex)
	require.Equal(t, 1, rec2.RemainingSpins)
	require.Equal(t, 1, rec2.RemainingInviteSpins)

	// Spin 3: invite_bonus #2
	rec3, err := svc.CheckinWithOptions(ctx, 1, "Asia/Shanghai", CheckinClaimOptions{})
	require.NoError(t, err)
	require.NotNil(t, rec3.Spin)
	require.Equal(t, CheckinWheelSourceInviteBonus, rec3.Spin.Source)
	require.Equal(t, 3, rec3.Spin.SpinIndex)
	require.Equal(t, 0, rec3.RemainingSpins)
	require.Equal(t, 0, rec3.RemainingInviteSpins)

	// Spin 4: exhausted -> ErrCheckinNoSpinsLeft
	_, err = svc.CheckinWithOptions(ctx, 1, "Asia/Shanghai", CheckinClaimOptions{})
	require.ErrorIs(t, err, ErrCheckinNoSpinsLeft)
}

func TestCheckinWheel_StreakDay7DoubleDoesNotConsumeCritCard(t *testing.T) {
	ctx := context.Background()
	now := timezoneutil.NowInUserLocation("Asia/Shanghai")
	prevDates := make([]string, 0, 6)
	for i := 1; i <= 6; i++ {
		prevDates = append(prevDates, now.AddDate(0, 0, -i).Format("2006-01-02"))
	}
	repo := &stubCheckinWheelRepo{
		stubCheckinGameRepo: stubCheckinGameRepo{
			dates: prevDates,
			cards: []CheckinCritCard{{ID: 99, ProbBoost: 25, RewardMultiplier: 1.5, Status: "available"}},
		},
	}
	svc := newTestWheelCheckinService(repo, nil)

	rec, err := svc.CheckinWithOptions(ctx, 1, "Asia/Shanghai", CheckinClaimOptions{UseCritCard: true})
	require.NoError(t, err)
	require.True(t, rec.StreakDoubleApplied)
	require.NotNil(t, rec.Spin)
	require.True(t, rec.Spin.StreakDoubleApplied)
	// Crit card must be preserved on Day 7 2x super wheel
	require.Len(t, repo.cards, 1)
}

func TestCheckinWheel_InviteDailyLimitSyncedWithAgentInviteCap(t *testing.T) {
	ctx := context.Background()
	repo := &stubCheckinWheelRepo{
		todayInvited: 5,
	}
	svc := newTestWheelCheckinService(repo, map[string]string{
		SettingKeyCheckinWheelInviteDailyLimit: "5",
		SettingKeyLoomexAgentInviteDailyCap:    "3",
	})

	st, err := svc.GetStatus(ctx, 1, "", "Asia/Shanghai")
	require.NoError(t, err)
	require.NotNil(t, st.Wheel)
	require.Equal(t, 3, st.Wheel.InviteDailyLimit)
	require.Equal(t, 3, st.Wheel.InviteSpinsEarned)
	require.Equal(t, 4, st.Wheel.RemainingSpins)
}

func TestCheckinWheel_Day5SuppressesMakeupWheelSlot(t *testing.T) {
	ctx := context.Background()
	now := timezoneutil.NowInUserLocation("Asia/Shanghai")
	prevDates := make([]string, 0, 4)
	for i := 1; i <= 4; i++ {
		prevDates = append(prevDates, now.AddDate(0, 0, -i).Format("2006-01-02"))
	}
	repo := &stubCheckinWheelRepo{
		stubCheckinGameRepo: stubCheckinGameRepo{
			dates: prevDates,
		},
		todayInvited: 1,
	}
	svc := newTestWheelCheckinService(repo, nil)

	// Before base spin on Day 5, the makeup_card wheel slot weight must be 0 so it never double-grants with D5 milestone.
	st, err := svc.GetStatus(ctx, 1, "", "Asia/Shanghai")
	require.NoError(t, err)
	require.True(t, st.Streak.TodayGrantsMakeupCard)
	require.Equal(t, CheckinWheelPrizeMakeupCard, st.Wheel.Slots[5].PrizeType)
	require.Equal(t, 0, st.Wheel.Slots[5].Weight)

	// Verify 200 simulated rolls on Day 5 base spin never land on the makeup_card slot.
	settings := svc.loadSettings(ctx)
	gs := svc.loadGameSettings(ctx)
	for i := 0; i < 200; i++ {
		slot, _, _, _, grantSlotMakeup := svc.executeWheelSpinReward(settings, gs, false, false, false, true, false, nil)
		require.NotEqual(t, CheckinWheelPrizeMakeupCard, slot.PrizeType)
		require.False(t, grantSlotMakeup)
	}

	// Base spin completes and grants only the single D5 streak makeup card.
	rec, err := svc.CheckinWithOptions(ctx, 1, "Asia/Shanghai", CheckinClaimOptions{})
	require.NoError(t, err)
	require.True(t, rec.MakeupCardGranted)
	require.Equal(t, 1, repo.makeupGrantedCnt)
	require.NotEqual(t, CheckinWheelPrizeMakeupCard, rec.Spin.PrizeType)

	// After base spin is used, remaining invite spin restores makeup_card slot weight.
	stAfter, err := svc.GetStatus(ctx, 1, "", "Asia/Shanghai")
	require.NoError(t, err)
	require.Greater(t, stAfter.Wheel.Slots[5].Weight, 0)
}

type stubCheckinWheelRepoWithHistory struct {
	stubCheckinWheelRepo
	bonusHistory []CheckinBonusHistoryItem
}

func (r *stubCheckinWheelRepoWithHistory) ListRecentCashCheckinBonusHistory(
	_ context.Context,
	_ int64,
	_ string,
	_ int,
) ([]CheckinBonusHistoryItem, error) {
	out := make([]CheckinBonusHistoryItem, len(r.bonusHistory))
	copy(out, r.bonusHistory)
	return out, nil
}

func TestCheckinWheel_NoBonus3DaysTriggers85PercentConsolationAndClearsOnPlay(t *testing.T) {
	ctx := context.Background()
	now := timezoneutil.NowInUserLocation("Asia/Shanghai")
	today := now.Format("2006-01-02")
	d1 := now.AddDate(0, 0, -1).Format("2006-01-02")
	d2 := now.AddDate(0, 0, -2).Format("2006-01-02")
	d3 := now.AddDate(0, 0, -3).Format("2006-01-02")

	// 1. Only 2 consecutive no-bonus days -> NOT penalized yet.
	repo := &stubCheckinWheelRepoWithHistory{
		bonusHistory: []CheckinBonusHistoryItem{
			{CheckinDate: d1, BonusStatus: CheckinBonusStatusNone},
			{CheckinDate: d2, BonusStatus: CheckinBonusStatusNone},
			{CheckinDate: d3, BonusStatus: CheckinBonusStatusLose},
		},
	}
	svc := NewCheckinService(repo, &stubGameSettingRepo{kv: map[string]string{
		SettingKeyCheckinEnabled:                "true",
		SettingKeyCheckinMinReward:              "0.1",
		SettingKeyCheckinMaxReward:              "2.0",
		SettingKeyCheckinLuckyBonusEnabled:      "true",
		SettingKeyCheckinGameEnabled:            "true",
		SettingKeyCheckinGameConsolationReward:  "0.1",
		SettingKeyCheckinNoBonusPenaltyDays:     "3",
		SettingKeyCheckinNoBonusConsolationRate: "85",
	}}, nil, nil)
	svc.randSource = rand.New(rand.NewSource(7))

	st2, err := svc.GetStatus(ctx, 1, "", "Asia/Shanghai")
	require.NoError(t, err)
	require.Equal(t, 2, st2.NoBonusStreakDays)
	require.False(t, st2.NoBonusPenaltyActive)
	require.Equal(t, "", st2.Wheel.Slots[7].SubLabel)

	// 2. 3 consecutive no-bonus days -> penalty ACTIVE, slot 7 weight ~= 85% and labeled 保底.
	repo.bonusHistory = []CheckinBonusHistoryItem{
		{CheckinDate: d1, BonusStatus: CheckinBonusStatusNone},
		{CheckinDate: d2, BonusStatus: CheckinBonusStatusNone},
		{CheckinDate: d3, BonusStatus: CheckinBonusStatusNone},
	}
	st3, err := svc.GetStatus(ctx, 1, "", "Asia/Shanghai")
	require.NoError(t, err)
	require.Equal(t, 3, st3.NoBonusStreakDays)
	require.Equal(t, 3, st3.NoBonusPenaltyDays)
	require.Equal(t, 85.0, st3.NoBonusConsolationRate)
	require.True(t, st3.NoBonusPenaltyActive)
	require.Equal(t, "保底", st3.Wheel.Slots[7].SubLabel)
	require.InDelta(t, 0.1, st3.Wheel.Slots[7].Amount, 1e-6)
	require.InDelta(t, 15.0, st3.Game.CurrentWinRate, 1e-6)

	totalW := 0
	for _, sl := range st3.Wheel.Slots {
		totalW += sl.Weight
	}
	slot7Ratio := float64(st3.Wheel.Slots[7].Weight) / float64(totalW)
	require.InDelta(t, 0.85, slot7Ratio, 0.01)

	// Statistical verification over 1000 rolls: slot 7 consolation lands ~85% of the time.
	settings := svc.loadSettings(ctx)
	gs := svc.loadGameSettings(ctx)
	consolationHits := 0
	for i := 0; i < 1000; i++ {
		slot, _, _, outcome, _ := svc.executeWheelSpinReward(settings, gs, false, false, false, false, true, nil)
		if slot.Index == 7 {
			require.Equal(t, CheckinGameOutcomeConsolation, outcome)
			consolationHits++
		}
	}
	require.Greater(t, consolationHits, 780)
	require.Less(t, consolationHits, 920)

	// 3. Playing lucky bonus today (even losing!) clears the streak immediately.
	repo.bonusHistory = append([]CheckinBonusHistoryItem{
		{CheckinDate: today, BonusStatus: CheckinBonusStatusLose},
	}, repo.bonusHistory...)
	stCleared, err := svc.GetStatus(ctx, 1, "", "Asia/Shanghai")
	require.NoError(t, err)
	require.Equal(t, 0, stCleared.NoBonusStreakDays)
	require.False(t, stCleared.NoBonusPenaltyActive)
}
