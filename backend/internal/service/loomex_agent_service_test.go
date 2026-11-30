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

func TestLoomexAgentUsageMetaAndRemoteProjects(t *testing.T) {
	// 1. Verified Loomex Agent with 0.8 discount
	uaWithDiscount := AnnotateLoomexAgentUserAgent("anthropic-sdk-typescript/0.32", true, 0.8)
	require.Contains(t, uaWithDiscount, "Loomex-Agent/discount=0.8")
	src, disc := ParseLoomexAgentUsageMeta(&uaWithDiscount, "Loomex Agent (Claude)", BillingTypeBalance, 0.8, nil)
	require.Equal(t, "loomex_agent", src)
	require.NotNil(t, disc)
	require.InDelta(t, 0.8, *disc, 1e-6)

	// 2. Verified Loomex Agent without balance discount (e.g. subscription)
	uaVerified := AnnotateLoomexAgentUserAgent("OpenAI/JS", true, 0)
	src, disc = ParseLoomexAgentUsageMeta(&uaVerified, "Loomex Agent (Pro)", BillingTypeSubscription, 1.0, nil)
	require.Equal(t, "loomex_agent", src)
	require.Nil(t, disc)

	// 3. Regular API Key request
	plainUA := "curl/8.4.0"
	src, disc = ParseLoomexAgentUsageMeta(&plainUA, "my-prod-key", BillingTypeBalance, 1.0, nil)
	require.Equal(t, "api_key", src)
	require.Nil(t, disc)

	// 4. Legacy Loomex Agent key fallback infers 0.8 discount from group rate ratio
	groupRate := 1.0
	src, disc = ParseLoomexAgentUsageMeta(&plainUA, "Loomex Agent (OpenAI)", BillingTypeBalance, 0.8, &groupRate)
	require.Equal(t, "loomex_agent", src)
	require.NotNil(t, disc)
	require.InDelta(t, 0.8, *disc, 1e-6)

	// 5. Remote snapshot preserves projects & tasks and supports new_session / run_task commands
	svc := NewLoomexAgentService(nil, nil, nil)
	ctx := context.Background()
	err := svc.UpsertRemoteSnapshot(ctx, 9, RemoteDeviceSnapshot{
		DeviceID:   "pc-mac-1",
		DeviceName: "MacBook Pro",
		Projects: []RemoteProjectSnapshot{
			{Path: "/work/app-a", Name: "app-a", SessionCount: 2, RunningSessionCount: 1, TaskCount: 1, EnabledTaskCount: 1},
		},
		Tasks: []RemoteTaskSnapshot{
			{ID: "task-1", Name: "每日巡检", WorkspaceDir: "/work/app-a", ScheduleKind: "daily", DailyTime: "09:00", Enabled: true},
		},
		Sessions: []RemoteSessionSnapshot{
			{SessionID: "s-1", Title: "排查构建", WorkspaceDir: "/work/app-a", Status: "running", UpdatedAt: time.Now().UnixMilli()},
		},
	})
	require.NoError(t, err)

	devices, err := svc.ListRemoteDevices(ctx, 9)
	require.NoError(t, err)
	require.Len(t, devices, 1)
	require.Len(t, devices[0].Projects, 1)
	require.Equal(t, "app-a", devices[0].Projects[0].Name)
	require.Equal(t, 2, devices[0].Projects[0].SessionCount)
	require.Equal(t, 1, devices[0].Projects[0].TaskCount)
	require.Len(t, devices[0].Tasks, 1)

	cmd, err := svc.DispatchRemoteCommand(ctx, 9, RemoteCommand{
		DeviceID: "pc-mac-1",
		TaskID:   "task-1",
		Type:     "run_task",
	})
	require.NoError(t, err)
	require.Equal(t, "run_task", cmd.Type)

	// 6. Feedback image encoding/decoding roundtrip & validation
	sampleImg := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	imgs, err := sanitizeFeedbackImages([]string{sampleImg})
	require.NoError(t, err)
	require.Len(t, imgs, 1)
	packed := encodeFeedbackContentWithImages("界面截图如附", imgs)
	cleanText, unpacked := decodeFeedbackContentWithImages(packed)
	require.Equal(t, "界面截图如附", cleanText)
	require.Equal(t, []string{sampleImg}, unpacked)

	_, err = sanitizeFeedbackImages([]string{"https://evil.example/a.png"})
	require.ErrorIs(t, err, ErrFeedbackInvalidImages)
}
