package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type stubInviteAgentRepo struct {
	touchedHW map[string]string
	lastInput *LoomexAgentInviteActivationInput
	result    *LoomexAgentInviteActivateResult
	summary   *LoomexAgentInviteSummary
}

func (s *stubInviteAgentRepo) UpsertDevice(context.Context, *AgentDevice) error { return nil }
func (s *stubInviteAgentRepo) TouchDeviceSeen(context.Context, int64, string, string, string, time.Time) error {
	return nil
}
func (s *stubInviteAgentRepo) ListUserDevices(context.Context, int64) ([]AgentDevice, error) {
	return nil, nil
}
func (s *stubInviteAgentRepo) RenameUserDevice(context.Context, int64, string, string) error {
	return nil
}
func (s *stubInviteAgentRepo) DeleteUserDevice(context.Context, int64, string) error { return nil }
func (s *stubInviteAgentRepo) LookupUserEmails(context.Context, []int64) (map[int64]string, error) {
	return map[int64]string{}, nil
}
func (s *stubInviteAgentRepo) GetUsageAnalytics(context.Context, time.Time, time.Time, string, int) (*LoomexAgentUsageAnalytics, error) {
	return &LoomexAgentUsageAnalytics{}, nil
}
func (s *stubInviteAgentRepo) TouchDeviceHardwareHash(_ context.Context, _ int64, deviceID, hardwareHash string) error {
	if s.touchedHW == nil {
		s.touchedHW = map[string]string{}
	}
	s.touchedHW[deviceID] = hardwareHash
	return nil
}
func (s *stubInviteAgentRepo) GetInviteSummary(_ context.Context, _ int64, _ time.Time, cfg LoomexAgentInviteConfig) (*LoomexAgentInviteSummary, error) {
	if s.summary != nil {
		return s.summary, nil
	}
	return &LoomexAgentInviteSummary{
		Enabled:        cfg.Enabled,
		AffCode:        "LOOMEX2026AB",
		RewardAmount:   cfg.RewardAmount,
		DailyCap:       cfg.DailyCap,
		TodayRemaining: cfg.DailyCap,
	}, nil
}
func (s *stubInviteAgentRepo) ProcessInviteActivation(_ context.Context, in LoomexAgentInviteActivationInput) (*LoomexAgentInviteActivateResult, error) {
	cp := in
	s.lastInput = &cp
	if s.result != nil {
		return s.result, nil
	}
	return &LoomexAgentInviteActivateResult{
		Status:          LoomexAgentInviteStatusGranted,
		InviterID:       100,
		RewardAmount:    in.RewardAmount,
		TodayCount:      1,
		DailyCap:        in.DailyCap,
		AlreadySettled:  true,
		WelfareCredited: true,
	}, nil
}
func (s *stubInviteAgentRepo) ListInviteRewardsAdmin(context.Context, LoomexAgentInviteAdminFilter) ([]LoomexAgentInviteRecord, int64, error) {
	return nil, 0, nil
}
func (s *stubInviteAgentRepo) RevokeInviteReward(context.Context, int64, int64, string) (int64, error) {
	return 100, nil
}

func TestNormalizeHardwareHashAndSubnet(t *testing.T) {
	valid := strings.Repeat("a1", 32)
	require.Equal(t, valid, NormalizeHardwareHash("  "+strings.ToUpper(valid)+" "))
	require.Empty(t, NormalizeHardwareHash("short"))
	require.Empty(t, NormalizeHardwareHash(strings.Repeat("z", 64)))

	ip, sub := NormalizeClientIPAndSubnet("203.0.113.42")
	require.Equal(t, "203.0.113.42", ip)
	require.Equal(t, "203.0.113.0/24", sub)

	ip6, sub6 := NormalizeClientIPAndSubnet("2001:db8:abcd:1234::9")
	require.Equal(t, "2001:db8:abcd:1234::9", ip6)
	require.Equal(t, "2001:db8:abcd:1200::/56", sub6)
}

func TestActivateInviteRewardValidatesSessionDeviceAndHash(t *testing.T) {
	repo := &stubInviteAgentRepo{}
	svc := NewLoomexAgentService(repo, nil, nil)
	ctx := context.Background()

	hw := strings.Repeat("b2", 32)
	reg, err := svc.RegisterSession(ctx, 202, LoomexAgentRegisterRequest{
		DeviceID:     "dev-invite-001",
		DeviceName:   "MacBook Pro",
		OS:           "macos",
		Arch:         "aarch64",
		AppVersion:   "0.1.38",
		HardwareHash: hw,
	}, "198.51.100.77")
	require.NoError(t, err)
	require.Equal(t, hw, repo.touchedHW["dev-invite-001"])

	// Invalid session token rejected
	_, err = svc.ActivateInviteReward(ctx, 202, LoomexAgentInviteActivateRequest{
		SessionToken: "ag_invalid",
		DeviceID:     "dev-invite-001",
		HardwareHash: hw,
	}, "198.51.100.77")
	require.ErrorIs(t, err, ErrLoomexAgentSessionInvalid)

	// Invalid hardware hash rejected
	_, err = svc.ActivateInviteReward(ctx, 202, LoomexAgentInviteActivateRequest{
		SessionToken: reg.SessionToken,
		DeviceID:     "dev-invite-001",
		HardwareHash: "not-a-sha256",
	}, "198.51.100.77")
	require.ErrorIs(t, err, ErrLoomexInviteInvalidInput)

	// Valid request passes strict normalized inputs and defaults (10 reward, 3/day cap)
	res, err := svc.ActivateInviteReward(ctx, 202, LoomexAgentInviteActivateRequest{
		SessionToken: reg.SessionToken,
		DeviceID:     "dev-invite-001",
		HardwareHash: hw,
		IsVM:         false,
	}, "198.51.100.77")
	require.NoError(t, err)
	require.Equal(t, LoomexAgentInviteStatusGranted, res.Status)
	require.Equal(t, 10.0, res.RewardAmount)
	require.Equal(t, 3, res.DailyCap)
	require.NotNil(t, repo.lastInput)
	require.Equal(t, "198.51.100.0/24", repo.lastInput.ClientSubnet)
	require.Equal(t, DefaultLoomexAgentInviteInviterMinUsage, repo.lastInput.InviterMinUsage)
	require.Equal(t, DefaultLoomexAgentInviteInviteeMinRequests, repo.lastInput.InviteeMinRequests)
}
