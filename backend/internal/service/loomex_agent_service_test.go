package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestLoomexAgentService_SessionDiscountAntiCheatAndOnlineStats(t *testing.T) {
	ctx := context.Background()
	svc := NewLoomexAgentService(nil, nil, nil)

	reg, err := svc.RegisterSession(ctx, 42, LoomexAgentRegisterRequest{
		DeviceID:   "mac-device-001",
		DeviceName: "Jayden's MacBook Pro",
		OS:         "darwin",
		Arch:       "arm64",
		AppVersion: "0.4.0",
	}, "127.0.0.1")
	require.NoError(t, err)
	require.NotEmpty(t, reg.SessionToken)
	require.NotEmpty(t, reg.SigningSecret)
	require.True(t, reg.DiscountEnabled)
	require.InDelta(t, 0.8, reg.DiscountMultiplier, 1e-9)

	// Online stats include registered device.
	stats, err := svc.GetOnlineStats(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, stats.OnlineUsers)
	require.Equal(t, 1, stats.OnlineDevices)
	require.Equal(t, 1, stats.PlatformBreakdown["darwin"])
	require.Equal(t, 1, stats.VersionBreakdown["0.4.0"])

	apiKeyRaw := "sk-loomex-test-key-123"
	body := `{"model":"gpt-5","input":"hi"}`
	bodySum := sha256.Sum256([]byte(body))
	bodyHash := hex.EncodeToString(bodySum[:])
	apiKeySum := sha256.Sum256([]byte(apiKeyRaw))
	apiKeyHash := hex.EncodeToString(apiKeySum[:])

	nowStr := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := "nonce-abcdef123456"
	sig := ComputeLoomexAgentSignature(reg.SigningSecret, "POST", "/v1/responses", nowStr, nonce, apiKeyHash, bodyHash)

	// Valid request gets 0.8 discount.
	discount, deviceID, ok := svc.VerifyGatewayDiscount(ctx, 42, apiKeyRaw, LoomexAgentSignatureInput{
		Token:      reg.SessionToken,
		Timestamp:  nowStr,
		Nonce:      nonce,
		Signature:  sig,
		Method:     "POST",
		Path:       "/v1/responses",
		BodySHA256: bodyHash,
	})
	require.True(t, ok)
	require.Equal(t, "mac-device-001", deviceID)
	require.InDelta(t, 0.8, discount, 1e-9)

	// Replay with identical nonce must be rejected.
	_, _, ok = svc.VerifyGatewayDiscount(ctx, 42, apiKeyRaw, LoomexAgentSignatureInput{
		Token:      reg.SessionToken,
		Timestamp:  nowStr,
		Nonce:      nonce,
		Signature:  sig,
		Method:     "POST",
		Path:       "/v1/responses",
		BodySHA256: bodyHash,
	})
	require.False(t, ok)

	// Cross-user API key reuse must be rejected.
	nonce2 := "nonce-user-mismatch"
	sig2 := ComputeLoomexAgentSignature(reg.SigningSecret, "POST", "/v1/responses", nowStr, nonce2, apiKeyHash, bodyHash)
	_, _, ok = svc.VerifyGatewayDiscount(ctx, 99, apiKeyRaw, LoomexAgentSignatureInput{
		Token:      reg.SessionToken,
		Timestamp:  nowStr,
		Nonce:      nonce2,
		Signature:  sig2,
		Method:     "POST",
		Path:       "/v1/responses",
		BodySHA256: bodyHash,
	})
	require.False(t, ok)

	// User-signed request for check-in captcha bypass.
	nonce3 := "nonce-checkin-001"
	userCred := fmt.Sprintf("user:%d", 42)
	sig3 := ComputeLoomexAgentSignature(reg.SigningSecret, "POST", "/api/v1/user/checkin", nowStr, nonce3, userCred, bodyHash)
	require.True(t, svc.VerifyUserSignedRequest(ctx, 42, LoomexAgentSignatureInput{
		Token:      reg.SessionToken,
		Timestamp:  nowStr,
		Nonce:      nonce3,
		Signature:  sig3,
		Method:     "POST",
		Path:       "/api/v1/user/checkin",
		BodySHA256: bodyHash,
	}))

	// Disabling discount turns off gateway discount immediately.
	_, err = svc.UpdateSettings(ctx, LoomexAgentSettings{
		DiscountEnabled:    false,
		DiscountMultiplier: 0.75,
		MaxDevicesPerUser:  3,
		OnlineTTLSeconds:   120,
	})
	require.NoError(t, err)
	nonce4 := "nonce-disabled-001"
	sig4 := ComputeLoomexAgentSignature(reg.SigningSecret, "POST", "/v1/responses", nowStr, nonce4, apiKeyHash, bodyHash)
	_, _, ok = svc.VerifyGatewayDiscount(ctx, 42, apiKeyRaw, LoomexAgentSignatureInput{
		Token:      reg.SessionToken,
		Timestamp:  nowStr,
		Nonce:      nonce4,
		Signature:  sig4,
		Method:     "POST",
		Path:       "/v1/responses",
		BodySHA256: bodyHash,
	})
	require.False(t, ok)

	// Offline removes device from online stats.
	require.NoError(t, svc.Offline(ctx, 42, reg.SessionToken))
	statsAfter, err := svc.GetOnlineStats(ctx)
	require.NoError(t, err)
	require.Equal(t, 0, statsAfter.OnlineDevices)
}

func TestLoomexAgentService_RemoteSyncAndApprovalMutex(t *testing.T) {
	ctx := context.Background()
	svc := NewLoomexAgentService(nil, nil, nil)

	// Push PC device snapshot with an active session and a pending approval.
	err := svc.UpsertRemoteSnapshot(ctx, 7, RemoteDeviceSnapshot{
		DeviceID:   "pc-office-1",
		DeviceName: "公司 MacBook",
		OS:         "darwin",
		Arch:       "arm64",
		AppVersion: "0.1.7",
		Sessions: []RemoteSessionSnapshot{
			{
				SessionID: "sess-1",
				Title:     "修复登录接口",
				Status:    "needs_approval",
				UpdatedAt: time.Now().UnixMilli(),
			},
		},
		PendingApprovals: []RemotePendingApproval{
			{
				RequestID: "req-bash-99",
				SessionID: "sess-1",
				Method:    "confirm",
				Title:     "执行命令确认",
				Message:   "rm -rf dist",
			},
		},
	})
	require.NoError(t, err)

	devices, err := svc.ListRemoteDevices(ctx, 7)
	require.NoError(t, err)
	require.Len(t, devices, 1)
	require.Len(t, devices[0].PendingApprovals, 1)

	// Mobile resolves the pending approval first -> succeeds and queues command for PC.
	yes := true
	cmd, err := svc.DispatchRemoteCommand(ctx, 7, RemoteCommand{
		DeviceID:  "pc-office-1",
		SessionID: "sess-1",
		Type:      "resolve_ui",
		RequestID: "req-bash-99",
		Confirmed: &yes,
	})
	require.NoError(t, err)
	require.NotEmpty(t, cmd.ID)

	// Second attempt on the same request_id must be rejected by atomic mutex.
	_, err = svc.DispatchRemoteCommand(ctx, 7, RemoteCommand{
		DeviceID:  "pc-office-1",
		SessionID: "sess-1",
		Type:      "resolve_ui",
		RequestID: "req-bash-99",
		Confirmed: &yes,
	})
	require.ErrorIs(t, err, ErrRemoteApprovalAlreadyResolved)

	// Pending approval is removed from snapshot immediately.
	devicesAfter, err := svc.ListRemoteDevices(ctx, 7)
	require.NoError(t, err)
	require.Empty(t, devicesAfter[0].PendingApprovals)

	// PC polls queued command once and drains it.
	polled, err := svc.PollRemoteCommands(ctx, 7, "pc-office-1")
	require.NoError(t, err)
	require.Len(t, polled, 1)
	require.Equal(t, "resolve_ui", polled[0].Type)

	polledAgain, err := svc.PollRemoteCommands(ctx, 7, "pc-office-1")
	require.NoError(t, err)
	require.Empty(t, polledAgain)
}
