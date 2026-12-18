package service

import (
	"context"
	"math/rand"
	"testing"
	"time"

	timezoneutil "github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/stretchr/testify/require"
)

type stubCheckinGameRepo struct {
	activity         CheckinGameActivity
	cards            []CheckinCritCard
	makeupCards      []CheckinMakeupCard
	dates            []string
	checkedIn        bool
	saved            *CheckinRecord
	makeupGrantedCnt int
	makeupRecords    []*CheckinRecord
	makeupGrantDates []string
	doubleDates      []string
}

func (r *stubCheckinGameRepo) HasCheckedInOnDate(_ context.Context, _ int64, date string) (bool, error) {
	if r.checkedIn {
		return true, nil
	}
	for _, d := range r.dates {
		if d == date {
			return true, nil
		}
	}
	return false, nil
}
func (r *stubCheckinGameRepo) CreateAndCredit(_ context.Context, rec *CheckinRecord) (*CheckinRecord, error) {
	r.saved = rec
	r.checkedIn = true
	return rec, nil
}
func (r *stubCheckinGameRepo) ListByUserAndDateRange(context.Context, int64, string, string) ([]CheckinRecord, error) {
	return nil, nil
}
func (r *stubCheckinGameRepo) GetByUserAndDate(context.Context, int64, string) (*CheckinRecord, error) {
	return r.saved, nil
}
func (r *stubCheckinGameRepo) ApplyBonusOutcome(context.Context, int64, string, string, float64) (*CheckinRecord, error) {
	return r.saved, nil
}
func (r *stubCheckinGameRepo) GetUserTotals(context.Context, int64) (int64, float64, error) {
	return int64(len(r.dates)), 0, nil
}
func (r *stubCheckinGameRepo) ListAdminRecords(context.Context, int, int, string, string, string, string, string) ([]AdminCheckinRecord, int64, error) {
	return nil, 0, nil
}
func (r *stubCheckinGameRepo) GetAdminOverview(context.Context, AdminCheckinAnalyticsFilter) (AdminCheckinOverview, error) {
	return AdminCheckinOverview{}, nil
}
func (r *stubCheckinGameRepo) GetAdminTrend(context.Context, AdminCheckinAnalyticsFilter) ([]AdminCheckinTrendPoint, error) {
	return nil, nil
}
func (r *stubCheckinGameRepo) GetAdminRewardDistribution(context.Context, AdminCheckinAnalyticsFilter) ([]AdminCheckinRewardBucket, error) {
	return nil, nil
}
func (r *stubCheckinGameRepo) GetAdminTopUsers(context.Context, AdminCheckinAnalyticsFilter) ([]AdminCheckinTopUser, error) {
	return nil, nil
}

func (r *stubCheckinGameRepo) GetUserGameActivity(context.Context, int64, time.Time, time.Time, time.Time) (CheckinGameActivity, error) {
	return r.activity, nil
}
func (r *stubCheckinGameRepo) ListAvailableCritCards(context.Context, int64) ([]CheckinCritCard, error) {
	return r.cards, nil
}
func (r *stubCheckinGameRepo) ListAvailableMakeupCards(context.Context, int64) ([]CheckinMakeupCard, error) {
	return r.makeupCards, nil
}
func (r *stubCheckinGameRepo) ListUserCheckinDates(context.Context, int64) ([]string, error) {
	return r.dates, nil
}
func (r *stubCheckinGameRepo) CountUserMakeupCheckinsInRange(_ context.Context, _ int64, startDate, endDate string) (int, error) {
	count := 0
	for _, rec := range r.makeupRecords {
		if rec.CheckinDate >= startDate && rec.CheckinDate <= endDate {
			count++
		}
	}
	return count, nil
}
func (r *stubCheckinGameRepo) HasRecentStreakMilestone(_ context.Context, _ int64, startDate, endDate string) (bool, bool, error) {
	hasMakeup := false
	for _, d := range r.makeupGrantDates {
		if d >= startDate && d <= endDate {
			hasMakeup = true
			break
		}
	}
	hasDouble := false
	for _, d := range r.doubleDates {
		if d >= startDate && d <= endDate {
			hasDouble = true
			break
		}
	}
	return hasMakeup, hasDouble, nil
}
func (r *stubCheckinGameRepo) CreateAndCreditGame(
	_ context.Context,
	_ int64,
	checkinDate string,
	useCritCard bool,
	grantMakeupCard bool,
	_ int,
	buildRecord func(card *CheckinCritCard) (*CheckinRecord, error),
) (*CheckinRecord, error) {
	var card *CheckinCritCard
	if useCritCard {
		if len(r.cards) == 0 {
			return nil, ErrCheckinNoCritCardAvailable
		}
		c := r.cards[0]
		card = &c
		r.cards = r.cards[1:]
	}
	rec, err := buildRecord(card)
	if err != nil {
		return nil, err
	}
	if card != nil {
		rec.CritCardID = &card.ID
	}
	if grantMakeupCard {
		r.makeupGrantedCnt++
		r.makeupGrantDates = append(r.makeupGrantDates, checkinDate)
		r.makeupCards = append(r.makeupCards, CheckinMakeupCard{
			ID:        int64(100 + r.makeupGrantedCnt),
			UserID:    1,
			Source:    "streak_milestone",
			Status:    "available",
			ExpiresAt: time.Now().Add(30 * 24 * time.Hour),
		})
	}
	if rec.StreakDoubleApplied {
		r.doubleDates = append(r.doubleDates, checkinDate)
	}
	r.saved = rec
	r.checkedIn = true
	r.dates = append(r.dates, checkinDate)
	return rec, nil
}
func (r *stubCheckinGameRepo) CreateMakeupCheckin(_ context.Context, userID int64, targetDate, userTZ, monthStart, monthEnd string, monthlyLimit int) (*CheckinRecord, error) {
	if monthlyLimit > 0 && monthStart != "" && monthEnd != "" {
		used := 0
		for _, existing := range r.makeupRecords {
			if existing.CheckinDate >= monthStart && existing.CheckinDate <= monthEnd {
				used++
			}
		}
		if used >= monthlyLimit {
			return nil, ErrCheckinMakeupMonthlyLimitReached
		}
	}
	if len(r.makeupCards) == 0 {
		return nil, ErrCheckinNoMakeupCardAvailable
	}
	card := r.makeupCards[0]
	r.makeupCards = r.makeupCards[1:]
	rec := &CheckinRecord{
		UserID:       userID,
		CheckinDate:  targetDate,
		RewardAmount: 0,
		UserTimezone: userTZ,
		GameMode:     CheckinGameModeMakeup,
		GameOutcome:  CheckinGameOutcomeMakeup,
		IsMakeup:     true,
		MakeupCardID: &card.ID,
	}
	r.dates = append(r.dates, targetDate)
	r.makeupRecords = append(r.makeupRecords, rec)
	return rec, nil
}

type stubGameSettingRepo struct {
	kv map[string]string
}

func (s *stubGameSettingRepo) Get(context.Context, string) (*Setting, error) {
	return nil, ErrSettingNotFound
}
func (s *stubGameSettingRepo) GetValue(_ context.Context, key string) (string, error) {
	if v, ok := s.kv[key]; ok {
		return v, nil
	}
	return "", ErrSettingNotFound
}
func (s *stubGameSettingRepo) Set(_ context.Context, key, value string) error {
	s.kv[key] = value
	return nil
}
func (s *stubGameSettingRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := s.kv[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}
func (s *stubGameSettingRepo) SetMultiple(_ context.Context, values map[string]string) error {
	for k, v := range values {
		s.kv[k] = v
	}
	return nil
}
func (s *stubGameSettingRepo) GetAll(context.Context) (map[string]string, error) { return s.kv, nil }
func (s *stubGameSettingRepo) Delete(context.Context, string) error              { return nil }

func TestCheckinGameProbabilitiesAndCritCard(t *testing.T) {
	settings := &stubGameSettingRepo{kv: map[string]string{
		SettingKeyCheckinEnabled:               "true",
		SettingKeyCheckinMinReward:             "1.0",
		SettingKeyCheckinMaxReward:             "1.0",
		SettingKeyCheckinGameEnabled:           "true",
		SettingKeyCheckinGameBaseWinRate:       "25",
		SettingKeyCheckinGameTaskStep:          "25",
		SettingKeyCheckinGameConsolationReward: "0.10",
	}}
	repo := &stubCheckinGameRepo{
		activity: CheckinGameActivity{AgentRequests: 0, TodayPaidSpend: 0, RecentInvites: 0},
		cards: []CheckinCritCard{
			{ID: 77, UserID: 1, ProbBoost: 25, RewardMultiplier: 1.5, Status: "available", ExpiresAt: time.Now().Add(24 * time.Hour)},
		},
	}
	svc := NewCheckinService(repo, settings, nil, nil)
	svc.randSource = rand.New(rand.NewSource(42))

	// 0 tasks -> 25% base, 50% with crit card
	st, err := svc.GetStatus(context.Background(), 1, "", "Asia/Shanghai")
	require.NoError(t, err)
	require.NotNil(t, st.Game)
	require.Equal(t, 0, st.Game.TasksCompleted)
	require.InDelta(t, 25.0, st.Game.CurrentWinRate, 1e-6)
	require.InDelta(t, 50.0, st.Game.EffectiveWinRateWithCrit, 1e-6)
	require.Equal(t, 1, st.Game.AvailableCritCards)

	// 2 tasks (agent active + paid spend >= 5) -> 75% base, 100% with crit card
	repo.activity = CheckinGameActivity{AgentRequests: 2, TodayPaidSpend: 6.5, RecentInvites: 0}
	st, err = svc.GetStatus(context.Background(), 1, "", "Asia/Shanghai")
	require.NoError(t, err)
	require.Equal(t, 2, st.Game.TasksCompleted)
	require.InDelta(t, 75.0, st.Game.CurrentWinRate, 1e-6)
	require.InDelta(t, 100.0, st.Game.EffectiveWinRateWithCrit, 1e-6)

	// Claim with crit card -> 100% guaranteed crit win -> 1.0 * 1.5 = 1.5, all 4 cards revealed
	rec, err := svc.CheckinWithOptions(context.Background(), 1, "Asia/Shanghai", CheckinClaimOptions{
		SelectedSlot: 2,
		UseCritCard:  true,
	})
	require.NoError(t, err)
	require.Equal(t, CheckinGameModeCardFlip, rec.GameMode)
	require.Equal(t, CheckinGameOutcomeCrit, rec.GameOutcome)
	require.InDelta(t, 100.0, rec.WinProbability, 1e-6)
	require.Equal(t, 2, rec.SelectedSlot)
	require.InDelta(t, 1.5, rec.RewardAmount, 1e-6)
	require.NotNil(t, rec.CritCardID)
	require.Equal(t, int64(77), *rec.CritCardID)
	require.Len(t, rec.RevealedCards, 4)
	require.True(t, rec.RevealedCards[2].Selected)
	require.InDelta(t, 1.5, rec.RevealedCards[2].Amount, 1e-6)

	// 3 tasks (without crit card) -> 100% normal win -> 1.0
	repo.checkedIn = false
	repo.dates = nil
	repo.activity = CheckinGameActivity{AgentRequests: 1, TodayPaidSpend: 5.0, RecentInvites: 1}
	rec2, err := svc.CheckinWithOptions(context.Background(), 1, "Asia/Shanghai", CheckinClaimOptions{
		SelectedSlot: 3,
		UseCritCard:  false,
	})
	require.NoError(t, err)
	require.Equal(t, CheckinGameOutcomeWin, rec2.GameOutcome)
	require.InDelta(t, 100.0, rec2.WinProbability, 1e-6)
	require.InDelta(t, 1.0, rec2.RewardAmount, 1e-6)
	require.Len(t, rec2.RevealedCards, 4)

	// Requesting crit card when empty returns ErrCheckinNoCritCardAvailable
	repo.checkedIn = false
	repo.dates = nil
	_, err = svc.CheckinWithOptions(context.Background(), 1, "Asia/Shanghai", CheckinClaimOptions{
		SelectedSlot: 0,
		UseCritCard:  true,
	})
	require.ErrorIs(t, err, ErrCheckinNoCritCardAvailable)
}

func TestCheckinStreakMilestonesAndMakeupCard(t *testing.T) {
	settings := &stubGameSettingRepo{kv: map[string]string{
		SettingKeyCheckinEnabled:                "true",
		SettingKeyCheckinMinReward:              "1.0",
		SettingKeyCheckinMaxReward:              "1.0",
		SettingKeyCheckinGameEnabled:            "true",
		SettingKeyCheckinGameBaseWinRate:        "25",
		SettingKeyCheckinGameTaskStep:           "25",
		SettingKeyCheckinGameConsolationReward:  "0.10",
		SettingKeyCheckinStreakCycleDays:        "7",
		SettingKeyCheckinStreakMakeupRewardDay:  "5",
		SettingKeyCheckinStreakDoubleRewardDay:  "7",
		SettingKeyCheckinStreakDoubleMultiplier: "2.0",
	}}
	now := timezoneutil.NowInUserLocation("Asia/Shanghai")
	makePrevDays := func(n int) []string {
		out := make([]string, 0, n)
		for i := 1; i <= n; i++ {
			out = append(out, now.AddDate(0, 0, -i).Format("2006-01-02"))
		}
		return out
	}

	// Day 5 streak milestone grants 1 makeup card
	repo5 := &stubCheckinGameRepo{dates: makePrevDays(4)}
	svc5 := NewCheckinService(repo5, settings, nil, nil)
	svc5.randSource = rand.New(rand.NewSource(7))
	rec5, err := svc5.CheckinWithOptions(context.Background(), 1, "Asia/Shanghai", CheckinClaimOptions{SelectedSlot: 1})
	require.NoError(t, err)
	require.Equal(t, 5, rec5.StreakDays)
	require.True(t, rec5.MakeupCardGranted)
	require.False(t, rec5.StreakDoubleApplied)
	require.Equal(t, 1, repo5.makeupGrantedCnt)
	require.Len(t, rec5.RevealedCards, 4)

	// Day 7 streak milestone guarantees 100% win + 2x multiplier without consuming crit card
	repo7 := &stubCheckinGameRepo{
		dates: makePrevDays(6),
		cards: []CheckinCritCard{
			{ID: 88, UserID: 1, ProbBoost: 25, RewardMultiplier: 1.5, Status: "available", ExpiresAt: time.Now().Add(24 * time.Hour)},
		},
	}
	svc7 := NewCheckinService(repo7, settings, nil, nil)
	svc7.randSource = rand.New(rand.NewSource(9))
	rec7, err := svc7.CheckinWithOptions(context.Background(), 1, "Asia/Shanghai", CheckinClaimOptions{
		SelectedSlot: 0,
		UseCritCard:  true, // should NOT waste crit card on guaranteed 100% 2x day
	})
	require.NoError(t, err)
	require.Equal(t, 7, rec7.StreakDays)
	require.True(t, rec7.StreakDoubleApplied)
	require.Equal(t, CheckinGameOutcomeStreakDouble, rec7.GameOutcome)
	require.InDelta(t, 100.0, rec7.WinProbability, 1e-6)
	require.InDelta(t, 2.0, rec7.RewardAmount, 1e-6)
	require.Nil(t, rec7.CritCardID)
	require.Len(t, repo7.cards, 1) // crit card preserved!

	// Makeup check-in validation & execution
	repoM := &stubCheckinGameRepo{
		makeupCards: []CheckinMakeupCard{
			{ID: 501, UserID: 1, Source: "agent_invite", Status: "available", ExpiresAt: time.Now().Add(30 * 24 * time.Hour)},
		},
	}
	svcM := NewCheckinService(repoM, settings, nil, nil)

	// Today is rejected
	_, err = svcM.MakeupCheckin(context.Background(), 1, now.Format("2006-01-02"), "Asia/Shanghai")
	require.ErrorIs(t, err, ErrCheckinMakeupDateOutOfRange)

	// Previous month is rejected
	prevMonthDate := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).AddDate(0, 0, -1).Format("2006-01-02")
	_, err = svcM.MakeupCheckin(context.Background(), 1, prevMonthDate, "Asia/Shanghai")
	require.ErrorIs(t, err, ErrCheckinMakeupDateOutOfRange)

	// Valid earlier day in current month (skip only if today is 1st of month)
	if now.Day() > 1 {
		validDate := time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, now.Location()).Format("2006-01-02")
		mRec, mErr := svcM.MakeupCheckin(context.Background(), 1, validDate, "Asia/Shanghai")
		require.NoError(t, mErr)
		require.True(t, mRec.IsMakeup)
		require.InDelta(t, 0.0, mRec.RewardAmount, 1e-9)
		require.Empty(t, repoM.makeupCards)

		// Repeating makeup when cards empty fails (disable monthly limit so card depletion is tested)
		if now.Day() > 2 {
			settings.kv[SettingKeyCheckinMakeupMonthlyLimit] = "0"
			validDate2 := time.Date(now.Year(), now.Month(), now.Day()-2, 0, 0, 0, 0, now.Location()).Format("2006-01-02")
			_, err = svcM.MakeupCheckin(context.Background(), 1, validDate2, "Asia/Shanghai")
			require.ErrorIs(t, err, ErrCheckinNoMakeupCardAvailable)
		}
	}
}

func TestCheckinMakeup_MonthlyLimitBlocksSecondUse(t *testing.T) {
	now := timezoneutil.NowInUserLocation("Asia/Shanghai")
	if now.Day() < 3 {
		t.Skip("requires at least 2 earlier days in current month")
	}
	settings := &stubGameSettingRepo{kv: map[string]string{
		SettingKeyCheckinEnabled:            "true",
		SettingKeyCheckinGameEnabled:        "true",
		SettingKeyCheckinMakeupMonthlyLimit: "1",
	}}
	repo := &stubCheckinGameRepo{
		makeupCards: []CheckinMakeupCard{
			{ID: 601, UserID: 1, Source: "streak_milestone", Status: "available", ExpiresAt: time.Now().Add(30 * 24 * time.Hour)},
			{ID: 602, UserID: 1, Source: "wheel_prize", Status: "available", ExpiresAt: time.Now().Add(30 * 24 * time.Hour)},
		},
	}
	svc := NewCheckinService(repo, settings, nil, nil)

	d1 := time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, now.Location()).Format("2006-01-02")
	d2 := time.Date(now.Year(), now.Month(), now.Day()-2, 0, 0, 0, 0, now.Location()).Format("2006-01-02")

	// First makeup succeeds and consumes 1 card
	_, err := svc.MakeupCheckin(context.Background(), 1, d1, "Asia/Shanghai")
	require.NoError(t, err)
	require.Len(t, repo.makeupCards, 1)

	// Status reports monthly quota reached even though 1 card remains
	st, err := svc.GetStatus(context.Background(), 1, "", "Asia/Shanghai")
	require.NoError(t, err)
	require.NotNil(t, st.Streak)
	require.Equal(t, 1, st.Streak.AvailableMakeupCards)
	require.Equal(t, 1, st.Streak.MonthlyMakeupUsed)
	require.Equal(t, 1, st.Streak.MonthlyMakeupLimit)
	require.False(t, st.Streak.CanMakeupThisMonth)

	// Second makeup in the same month is rejected
	_, err = svc.MakeupCheckin(context.Background(), 1, d2, "Asia/Shanghai")
	require.ErrorIs(t, err, ErrCheckinMakeupMonthlyLimitReached)
	require.Len(t, repo.makeupCards, 1)
}

func TestCheckinStreak_MakeupBridgeDoesNotRetriggerMilestoneWithinCooldown(t *testing.T) {
	now := timezoneutil.NowInUserLocation("Asia/Shanghai")
	makePrevDays := func(n int) []string {
		out := make([]string, 0, n)
		for i := 1; i <= n; i++ {
			out = append(out, now.AddDate(0, 0, -i).Format("2006-01-02"))
		}
		return out
	}
	settings := &stubGameSettingRepo{kv: map[string]string{
		SettingKeyCheckinEnabled:                "true",
		SettingKeyCheckinMinReward:              "1.0",
		SettingKeyCheckinMaxReward:              "1.0",
		SettingKeyCheckinGameEnabled:            "true",
		SettingKeyCheckinGameBaseWinRate:        "100",
		SettingKeyCheckinStreakCycleDays:        "7",
		SettingKeyCheckinStreakMakeupRewardDay:  "5",
		SettingKeyCheckinStreakDoubleRewardDay:  "7",
		SettingKeyCheckinStreakDoubleMultiplier: "2.0",
	}}

	// Scenario 1: User bridged a gap to reach streak 12 (cycleDay=5), but already received D5 makeup card yesterday.
	repoD5 := &stubCheckinGameRepo{
		dates:            makePrevDays(11),
		makeupGrantDates: []string{now.AddDate(0, 0, -1).Format("2006-01-02")},
	}
	svcD5 := NewCheckinService(repoD5, settings, nil, nil)
	svcD5.randSource = rand.New(rand.NewSource(11))
	stD5, err := svcD5.GetStatus(context.Background(), 1, "", "Asia/Shanghai")
	require.NoError(t, err)
	require.Equal(t, 5, stD5.Streak.CycleDay)
	require.False(t, stD5.Streak.TodayGrantsMakeupCard)

	recD5, err := svcD5.CheckinWithOptions(context.Background(), 1, "Asia/Shanghai", CheckinClaimOptions{})
	require.NoError(t, err)
	require.False(t, recD5.MakeupCardGranted)
	require.Equal(t, 0, repoD5.makeupGrantedCnt)

	// Scenario 2: User bridged a gap to reach streak 14 (cycleDay=7), but already received D7 2x double yesterday.
	repoD7 := &stubCheckinGameRepo{
		dates:       makePrevDays(13),
		doubleDates: []string{now.AddDate(0, 0, -1).Format("2006-01-02")},
	}
	svcD7 := NewCheckinService(repoD7, settings, nil, nil)
	svcD7.randSource = rand.New(rand.NewSource(13))
	stD7, err := svcD7.GetStatus(context.Background(), 1, "", "Asia/Shanghai")
	require.NoError(t, err)
	require.Equal(t, 7, stD7.Streak.CycleDay)
	require.False(t, stD7.Streak.TodayIsDoubleDay)

	recD7, err := svcD7.CheckinWithOptions(context.Background(), 1, "Asia/Shanghai", CheckinClaimOptions{})
	require.NoError(t, err)
	require.False(t, recD7.StreakDoubleApplied)
	require.InDelta(t, 1.0, recD7.RewardAmount, 1e-6)

	// Scenario 3: Normal 7-day cycle (previous D7 was exactly 7 days ago, outside 6-day cooldown) -> still triggers 2x!
	repoNormal := &stubCheckinGameRepo{
		dates:       makePrevDays(13),
		doubleDates: []string{now.AddDate(0, 0, -7).Format("2006-01-02")},
	}
	svcNormal := NewCheckinService(repoNormal, settings, nil, nil)
	svcNormal.randSource = rand.New(rand.NewSource(17))
	recNormal, err := svcNormal.CheckinWithOptions(context.Background(), 1, "Asia/Shanghai", CheckinClaimOptions{})
	require.NoError(t, err)
	require.True(t, recNormal.StreakDoubleApplied)
	require.InDelta(t, 2.0, recNormal.RewardAmount, 1e-6)
}
