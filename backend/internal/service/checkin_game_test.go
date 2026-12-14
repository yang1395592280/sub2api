package service

import (
	"context"
	"math/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type stubCheckinGameRepo struct {
	activity  CheckinGameActivity
	cards     []CheckinCritCard
	checkedIn bool
	saved     *CheckinRecord
}

func (r *stubCheckinGameRepo) HasCheckedInOnDate(context.Context, int64, string) (bool, error) {
	return r.checkedIn, nil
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
	return 0, 0, nil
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
func (r *stubCheckinGameRepo) CreateAndCreditGame(
	_ context.Context,
	_ int64,
	_ string,
	useCritCard bool,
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
	r.saved = rec
	r.checkedIn = true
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
		SettingKeyCheckinEnabled:              "true",
		SettingKeyCheckinMinReward:            "1.0",
		SettingKeyCheckinMaxReward:            "1.0",
		SettingKeyCheckinGameEnabled:          "true",
		SettingKeyCheckinGameBaseWinRate:      "25",
		SettingKeyCheckinGameTaskStep:         "25",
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

	// Claim with crit card -> 100% guaranteed crit win -> 1.0 * 1.5 = 1.5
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

	// 3 tasks (without crit card) -> 100% normal win -> 1.0
	repo.checkedIn = false
	repo.activity = CheckinGameActivity{AgentRequests: 1, TodayPaidSpend: 5.0, RecentInvites: 1}
	rec2, err := svc.CheckinWithOptions(context.Background(), 1, "Asia/Shanghai", CheckinClaimOptions{
		SelectedSlot: 3,
		UseCritCard:  false,
	})
	require.NoError(t, err)
	require.Equal(t, CheckinGameOutcomeWin, rec2.GameOutcome)
	require.InDelta(t, 100.0, rec2.WinProbability, 1e-6)
	require.InDelta(t, 1.0, rec2.RewardAmount, 1e-6)

	// Requesting crit card when empty returns ErrCheckinNoCritCardAvailable
	repo.checkedIn = false
	_, err = svc.CheckinWithOptions(context.Background(), 1, "Asia/Shanghai", CheckinClaimOptions{
		SelectedSlot: 0,
		UseCritCard:  true,
	})
	require.ErrorIs(t, err, ErrCheckinNoCritCardAvailable)
}
