package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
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

func TestLoomexAgentService_AntiSpoofingHardening(t *testing.T) {
	ctx := context.Background()
	svc := NewLoomexAgentService(nil, nil, nil)

	// 1. Re-registering the exact same device_id revokes the previous session token.
	reg1, err := svc.RegisterSession(ctx, 100, LoomexAgentRegisterRequest{
		DeviceID:   "win-pc-stable-01",
		DeviceName: "Loomex Agent (WIN)",
		OS:         "windows",
		Arch:       "x86_64",
		AppVersion: "0.1.14",
	}, "198.51.100.10")
	require.NoError(t, err)

	reg2, err := svc.RegisterSession(ctx, 100, LoomexAgentRegisterRequest{
		DeviceID:   "win-pc-stable-01",
		DeviceName: "Loomex Agent (WIN)",
		OS:         "windows",
		Arch:       "x86_64",
		AppVersion: "0.1.14",
	}, "198.51.100.10")
	require.NoError(t, err)
	require.NotEqual(t, reg1.SessionToken, reg2.SessionToken)

	apiKey := "sk-loomex-hardening-key"
	body := `{"model":"gpt-5.4","input":"hello"}`
	bodyHash := sha256HexString(body)
	keyHash := sha256HexString(apiKey)
	nowStr := strconv.FormatInt(time.Now().Unix(), 10)

	// Old token must no longer validate.
	oldSig := ComputeLoomexAgentSignature(reg1.SigningSecret, "POST", "/v1/responses", nowStr, "nonce-old-token-1", keyHash, bodyHash)
	_, _, ok := svc.VerifyGatewayDiscount(ctx, 100, apiKey, LoomexAgentSignatureInput{
		Token:      reg1.SessionToken,
		Timestamp:  nowStr,
		Nonce:      "nonce-old-token-1",
		Signature:  oldSig,
		Method:     "POST",
		Path:       "/v1/responses",
		BodySHA256: bodyHash,
		ClientIP:   "198.51.100.10",
	})
	require.False(t, ok, "revoked token from re-registered device must fail")

	// 2. Multi-IP session sharing (> 2 distinct IPs within 10m) rejects discount and revokes token.
	for i, ip := range []string{"198.51.100.10", "198.51.100.11"} {
		nonce := fmt.Sprintf("nonce-multi-ip-%d", i)
		sig := ComputeLoomexAgentSignature(reg2.SigningSecret, "POST", "/v1/responses", nowStr, nonce, keyHash, bodyHash)
		disc, _, valid := svc.VerifyGatewayDiscount(ctx, 100, apiKey, LoomexAgentSignatureInput{
			Token:      reg2.SessionToken,
			Timestamp:  nowStr,
			Nonce:      nonce,
			Signature:  sig,
			Method:     "POST",
			Path:       "/v1/responses",
			BodySHA256: bodyHash,
			ClientIP:   ip,
		})
		require.True(t, valid, "up to 2 distinct IPs should be tolerated for dual-stack/roaming")
		require.InDelta(t, 0.8, disc, 1e-9)
	}
	sig3 := ComputeLoomexAgentSignature(reg2.SigningSecret, "POST", "/v1/responses", nowStr, "nonce-multi-ip-3", keyHash, bodyHash)
	_, _, valid3 := svc.VerifyGatewayDiscount(ctx, 100, apiKey, LoomexAgentSignatureInput{
		Token:      reg2.SessionToken,
		Timestamp:  nowStr,
		Nonce:      "nonce-multi-ip-3",
		Signature:  sig3,
		Method:     "POST",
		Path:       "/v1/responses",
		BodySHA256: bodyHash,
		ClientIP:   "203.0.113.99",
	})
	require.False(t, valid3, "3rd distinct IP on the same session must be rejected as token sharing")

	// After revocation, even the original IP is rejected.
	sig4 := ComputeLoomexAgentSignature(reg2.SigningSecret, "POST", "/v1/responses", nowStr, "nonce-multi-ip-4", keyHash, bodyHash)
	_, _, valid4 := svc.VerifyGatewayDiscount(ctx, 100, apiKey, LoomexAgentSignatureInput{
		Token:      reg2.SessionToken,
		Timestamp:  nowStr,
		Nonce:      "nonce-multi-ip-4",
		Signature:  sig4,
		Method:     "POST",
		Path:       "/v1/responses",
		BodySHA256: bodyHash,
		ClientIP:   "198.51.100.10",
	})
	require.False(t, valid4)

	// 3. Invalid metadata and registration burst rate limit.
	_, err = svc.RegisterSession(ctx, 101, LoomexAgentRegisterRequest{
		DeviceID:   "dev-invalid-os",
		OS:         "fake-os",
		Arch:       "arm64",
		AppVersion: "0.1.14",
	}, "127.0.0.1")
	require.Error(t, err)

	for i := 0; i < loomexAgentRegisterRateLimitMax; i++ {
		_, err = svc.RegisterSession(ctx, 202, LoomexAgentRegisterRequest{
			DeviceID:   fmt.Sprintf("burst-device-%02d", i),
			OS:         "darwin",
			Arch:       "arm64",
			AppVersion: "0.1.14",
		}, "127.0.0.1")
		require.NoError(t, err)
	}
	_, err = svc.RegisterSession(ctx, 202, LoomexAgentRegisterRequest{
		DeviceID:   "burst-device-overflow",
		OS:         "darwin",
		Arch:       "arm64",
		AppVersion: "0.1.14",
	}, "127.0.0.1")
	require.ErrorIs(t, err, ErrLoomexAgentRegisterRateLimited)
}

func TestDetectExternalClientForLoomexDiscount(t *testing.T) {
	// Legitimate Loomex Agent (Pi runtime) request should NOT be blocked.
	legitHeaders := http.Header{
		"User-Agent": []string{"OpenAI/JS 4.86.1"},
	}
	legitBody := []byte(`{"model":"gpt-5.4","instructions":"You are an expert coding assistant.","tools":[{"type":"function","name":"read"},{"type":"function","name":"bash"}]}`)
	blocked, reason := DetectExternalClientForLoomexDiscount(legitHeaders, legitBody)
	require.False(t, blocked, "legitimate Pi SDK request must pass, got reason=%s", reason)

	// Codex CLI headers must be blocked.
	codexHeaders := http.Header{
		"User-Agent": []string{"codex_cli_rs/0.144.0 (macOS; arm64)"},
		"Originator": []string{"codex_cli_rs"},
	}
	blocked, _ = DetectExternalClientForLoomexDiscount(codexHeaders, nil)
	require.True(t, blocked)

	// Magpie custom proxy header must be blocked.
	magpieHeaders := http.Header{
		"User-Agent":       []string{"OpenAI/JS 4.86.1"},
		"X-Magpie-Account": []string{"pool-1"},
	}
	blocked, _ = DetectExternalClientForLoomexDiscount(magpieHeaders, nil)
	require.True(t, blocked)

	// Magpie spoofing clean UA while forwarding Codex CLI instructions body must STILL be blocked.
	codexBody := []byte(`{"model":"gpt-5.3-codex","instructions":"You are Codex, based on GPT-5. You are running as a coding agent in the Codex CLI."}`)
	blocked, reason = DetectExternalClientForLoomexDiscount(legitHeaders, codexBody)
	require.True(t, blocked)
	require.Equal(t, "codex_instructions_fingerprint", reason)

	// Magpie spoofing clean UA while forwarding Codex apply_patch + shell_command tools must be blocked.
	codexToolsBody := []byte(`{"model":"gpt-5.3-codex","tools":[{"type":"custom","name":"apply_patch"},{"type":"function","name":"shell_command"}]}`)
	blocked, reason = DetectExternalClientForLoomexDiscount(legitHeaders, codexToolsBody)
	require.True(t, blocked)
	require.Equal(t, "codex_tools_fingerprint", reason)

	// Claude Code official CLI system prompt must be blocked.
	claudeCodeBody := []byte(`{"model":"claude-sonnet-4-6","system":[{"type":"text","text":"You are Claude Code, Anthropic's official CLI for Claude."}]}`)
	blocked, reason = DetectExternalClientForLoomexDiscount(http.Header{"User-Agent": []string{"Anthropic/JS 0.39.0"}}, claudeCodeBody)
	require.True(t, blocked)
	require.Equal(t, "claude_code_system_fingerprint", reason)
}

func TestLoomexAgentService_MinDiscountVersion(t *testing.T) {
	ctx := context.Background()
	svc := NewLoomexAgentService(nil, nil, nil)

	// Invalid min_discount_version must be rejected.
	_, err := svc.UpdateSettings(ctx, LoomexAgentSettings{
		DiscountEnabled:    true,
		DiscountMultiplier: 0.8,
		MaxDevicesPerUser:  5,
		OnlineTTLSeconds:   120,
		MinDiscountVersion: "not-a-version",
	})
	require.ErrorIs(t, err, ErrLoomexAgentInvalidSettings)

	// Configure min_discount_version = "v0.1.15" (normalized to "0.1.15").
	saved, err := svc.UpdateSettings(ctx, LoomexAgentSettings{
		DiscountEnabled:    true,
		DiscountMultiplier: 0.8,
		MaxDevicesPerUser:  5,
		OnlineTTLSeconds:   120,
		MinDiscountVersion: "v0.1.15",
	})
	require.NoError(t, err)
	require.Equal(t, "0.1.15", saved.MinDiscountVersion)

	apiKey := "sk-loomex-minver-key"
	body := `{"model":"gpt-5.4","input":"hello"}`
	bodyHash := sha256HexString(body)
	keyHash := sha256HexString(apiKey)
	nowStr := strconv.FormatInt(time.Now().Unix(), 10)

	// Old version (0.1.14) can still register and heartbeat, but does NOT get discount.
	oldReg, err := svc.RegisterSession(ctx, 200, LoomexAgentRegisterRequest{
		DeviceID:   "old-client-01",
		DeviceName: "Old Client",
		OS:         "macos",
		Arch:       "aarch64",
		AppVersion: "0.1.14",
	}, "198.51.100.20")
	require.NoError(t, err)
	require.False(t, oldReg.DiscountEnabled)

	oldHb, err := svc.Heartbeat(ctx, 200, LoomexAgentHeartbeatRequest{
		SessionToken: oldReg.SessionToken,
		AppVersion:   "0.1.14",
	}, "198.51.100.20")
	require.NoError(t, err)
	require.False(t, oldHb.DiscountEnabled)

	oldSig := ComputeLoomexAgentSignature(oldReg.SigningSecret, "POST", "/v1/responses", nowStr, "nonce-old-ver-1", keyHash, bodyHash)
	_, _, oldOk := svc.VerifyGatewayDiscount(ctx, 200, apiKey, LoomexAgentSignatureInput{
		Token:      oldReg.SessionToken,
		Timestamp:  nowStr,
		Nonce:      "nonce-old-ver-1",
		Signature:  oldSig,
		Method:     "POST",
		Path:       "/v1/responses",
		BodySHA256: bodyHash,
		ClientIP:   "198.51.100.20",
	})
	require.False(t, oldOk)

	// Missing app_version also does NOT get discount when threshold is set.
	emptyVerReg, err := svc.RegisterSession(ctx, 201, LoomexAgentRegisterRequest{
		DeviceID:   "empty-ver-01",
		DeviceName: "Legacy Client",
		OS:         "windows",
		Arch:       "x86_64",
		AppVersion: "",
	}, "198.51.100.21")
	require.NoError(t, err)
	require.False(t, emptyVerReg.DiscountEnabled)

	// New version (0.1.15) gets full 0.8 discount.
	newReg, err := svc.RegisterSession(ctx, 202, LoomexAgentRegisterRequest{
		DeviceID:   "new-client-01",
		DeviceName: "New Client",
		OS:         "macos",
		Arch:       "aarch64",
		AppVersion: "0.1.15",
	}, "198.51.100.22")
	require.NoError(t, err)
	require.True(t, newReg.DiscountEnabled)

	newSig := ComputeLoomexAgentSignature(newReg.SigningSecret, "POST", "/v1/responses", nowStr, "nonce-new-ver-1", keyHash, bodyHash)
	disc, _, newOk := svc.VerifyGatewayDiscount(ctx, 202, apiKey, LoomexAgentSignatureInput{
		Token:      newReg.SessionToken,
		Timestamp:  nowStr,
		Nonce:      "nonce-new-ver-1",
		Signature:  newSig,
		Method:     "POST",
		Path:       "/v1/responses",
		BodySHA256: bodyHash,
		ClientIP:   "198.51.100.22",
	})
	require.True(t, newOk)
	require.InDelta(t, 0.8, disc, 1e-9)

	// Higher minor version (0.2.0 > 0.1.15) also passes.
	require.True(t, meetsLoomexAgentMinVersion("0.2.0", "0.1.15"))
	require.True(t, meetsLoomexAgentMinVersion("1.0.0", "0.1.15"))
	require.False(t, meetsLoomexAgentMinVersion("0.1.9", "0.1.15"))

	// Clearing min_discount_version restores discount for old version immediately.
	cleared, err := svc.UpdateSettings(ctx, LoomexAgentSettings{
		DiscountEnabled:    true,
		DiscountMultiplier: 0.8,
		MaxDevicesPerUser:  5,
		OnlineTTLSeconds:   120,
		MinDiscountVersion: "",
	})
	require.NoError(t, err)
	require.Empty(t, cleared.MinDiscountVersion)

	oldSig2 := ComputeLoomexAgentSignature(oldReg.SigningSecret, "POST", "/v1/responses", nowStr, "nonce-old-ver-2", keyHash, bodyHash)
	disc2, _, oldOk2 := svc.VerifyGatewayDiscount(ctx, 200, apiKey, LoomexAgentSignatureInput{
		Token:      oldReg.SessionToken,
		Timestamp:  nowStr,
		Nonce:      "nonce-old-ver-2",
		Signature:  oldSig2,
		Method:     "POST",
		Path:       "/v1/responses",
		BodySHA256: bodyHash,
		ClientIP:   "198.51.100.20",
	})
	require.True(t, oldOk2)
	require.InDelta(t, 0.8, disc2, 1e-9)
}

func TestLoomexAgentService_OnlineDevicesStableOrderAndUserCount(t *testing.T) {
	ctx := context.Background()
	svc := NewLoomexAgentService(nil, nil, nil)

	// User 10 has 1 device; User 20 has 2 devices; User 5 has 1 device.
	regU10, err := svc.RegisterSession(ctx, 10, LoomexAgentRegisterRequest{
		DeviceID:   "dev-u10-a",
		DeviceName: "Win-Office",
		OS:         "windows",
		Arch:       "x86_64",
		AppVersion: "0.1.62",
	}, "198.51.100.10")
	require.NoError(t, err)

	_, err = svc.RegisterSession(ctx, 20, LoomexAgentRegisterRequest{
		DeviceID:   "dev-u20-b",
		DeviceName: "MacBook-Pro",
		OS:         "macos",
		Arch:       "aarch64",
		AppVersion: "0.1.62",
	}, "198.51.100.20")
	require.NoError(t, err)

	_, err = svc.RegisterSession(ctx, 20, LoomexAgentRegisterRequest{
		DeviceID:   "dev-u20-a",
		DeviceName: "Home-PC",
		OS:         "windows",
		Arch:       "x86_64",
		AppVersion: "0.1.61",
	}, "198.51.100.21")
	require.NoError(t, err)

	_, err = svc.RegisterSession(ctx, 5, LoomexAgentRegisterRequest{
		DeviceID:   "dev-u5-a",
		DeviceName: "Linux-Box",
		OS:         "linux",
		Arch:       "x86_64",
		AppVersion: "0.1.62",
	}, "198.51.100.5")
	require.NoError(t, err)

	statsBefore, err := svc.GetOnlineStats(ctx)
	require.NoError(t, err)
	require.Equal(t, 3, statsBefore.OnlineUsers)
	require.Equal(t, 4, statsBefore.OnlineDevices)
	require.Len(t, statsBefore.Devices, 4)

	// User 20 (2 devices) comes first, sorted by device_name: Home-PC then MacBook-Pro;
	// followed by User 5 (1 device) then User 10 (1 device).
	require.Equal(t, []string{"dev-u20-a", "dev-u20-b", "dev-u5-a", "dev-u10-a"}, []string{
		statsBefore.Devices[0].DeviceID,
		statsBefore.Devices[1].DeviceID,
		statsBefore.Devices[2].DeviceID,
		statsBefore.Devices[3].DeviceID,
	})
	require.Equal(t, 2, statsBefore.Devices[0].UserOnlineCount)
	require.Equal(t, 2, statsBefore.Devices[1].UserOnlineCount)
	require.Equal(t, 1, statsBefore.Devices[2].UserOnlineCount)
	require.Equal(t, 1, statsBefore.Devices[3].UserOnlineCount)

	// Heartbeat from User 10 updates LastSeenAt, but must NOT disturb the deterministic row order.
	time.Sleep(15 * time.Millisecond)
	_, err = svc.Heartbeat(ctx, 10, LoomexAgentHeartbeatRequest{
		SessionToken: regU10.SessionToken,
		AppVersion:   "0.1.62",
	}, "198.51.100.10")
	require.NoError(t, err)

	statsAfter, err := svc.GetOnlineStats(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"dev-u20-a", "dev-u20-b", "dev-u5-a", "dev-u10-a"}, []string{
		statsAfter.Devices[0].DeviceID,
		statsAfter.Devices[1].DeviceID,
		statsAfter.Devices[2].DeviceID,
		statsAfter.Devices[3].DeviceID,
	})
}

func TestLoomexAgentService_RemoteSignalsAndDeviceControlMetadata(t *testing.T) {
	ctx := context.Background()
	svc := NewLoomexAgentService(nil, nil, nil)

	// Default L3 relay URL pins to high-bandwidth www.loomex.lol.
	require.Equal(t, "https://www.loomex.lol", svc.GetRemoteL3RelayURL())

	// Register both devices under user 55.
	_, err := svc.RegisterSession(ctx, 55, LoomexAgentRegisterRequest{
		DeviceID:   "pc-home",
		DeviceName: "Home Mac",
		OS:         "macos",
		Arch:       "aarch64",
		AppVersion: "0.1.64",
	}, "127.0.0.1")
	require.NoError(t, err)
	_, err = svc.RegisterSession(ctx, 55, LoomexAgentRegisterRequest{
		DeviceID:   "pc-office",
		DeviceName: "Office Win",
		OS:         "windows",
		Arch:       "x86_64",
		AppVersion: "0.1.64",
	}, "127.0.0.1")
	require.NoError(t, err)

	// Snapshot persists remote control metadata.
	err = svc.UpsertRemoteSnapshot(ctx, 55, RemoteDeviceSnapshot{
		DeviceID:             "pc-home",
		DeviceName:           "Home Mac",
		OS:                   "macos",
		Arch:                 "aarch64",
		RemoteControlEnabled: true,
		RemoteAuthMode:       "password",
		RemoteCapabilities:   []string{"L1", "L2"},
	})
	require.NoError(t, err)

	devices, err := svc.ListRemoteDevices(ctx, 55)
	require.NoError(t, err)
	require.Len(t, devices, 1)
	homeDev := &devices[0]
	require.True(t, homeDev.RemoteControlEnabled)
	require.Equal(t, "password", homeDev.RemoteAuthMode)
	require.Equal(t, []string{"L1", "L2"}, homeDev.RemoteCapabilities)

	// Spoofed unregistered from_device_id must be rejected to prevent lockout bypass.
	_, err = svc.DispatchRemoteSignal(ctx, 55, RemoteSignalMessage{
		FromDeviceID:   "spoofed-device-999",
		TargetDeviceID: "pc-home",
		SessionID:      "rc_sess_spoof",
		Kind:           "auth_req",
		Level:          "L1",
	})
	require.ErrorIs(t, err, ErrRemoteSignalInvalid)

	// Dispatch encrypted signal from pc-office -> pc-home under same user.
	sig, err := svc.DispatchRemoteSignal(ctx, 55, RemoteSignalMessage{
		FromDeviceID:   "pc-office",
		FromDeviceName: "Office Win",
		TargetDeviceID: "pc-home",
		SessionID:      "rc_sess_1",
		Kind:           "auth_req",
		Level:          "L1",
		Payload:        []byte(`{"eph_pub":"abc"}`),
	})
	require.NoError(t, err)
	require.NotEmpty(t, sig.ID)

	// Cross-user poll must see nothing.
	otherUserSignals, err := svc.PollRemoteSignals(ctx, 99, "pc-home")
	require.NoError(t, err)
	require.Empty(t, otherUserSignals)

	// Target device polls once and drains queue.
	polled, err := svc.PollRemoteSignals(ctx, 55, "pc-home")
	require.NoError(t, err)
	require.Len(t, polled, 1)
	require.Equal(t, "auth_req", polled[0].Kind)
	require.Equal(t, "pc-office", polled[0].FromDeviceID)

	polledAgain, err := svc.PollRemoteSignals(ctx, 55, "pc-home")
	require.NoError(t, err)
	require.Empty(t, polledAgain)

	// Relay ticket issuance enforces device ownership & signs with LOOMEX_REMOTE_RELAY_SECRET.
	t.Setenv("LOOMEX_REMOTE_RELAY_SECRET", "unit-test-relay-secret-32bytes!!")
	ticket, err := svc.IssueRemoteRelayTicket(ctx, 55, "pc-office", "rc_session_123456", "controller")
	require.NoError(t, err)
	require.Contains(t, ticket.Ticket, ".")
	require.Equal(t, "https://www.loomex.lol", ticket.RelayURL)

	_, err = svc.IssueRemoteRelayTicket(ctx, 55, "spoofed-dev", "rc_session_123456", "controller")
	require.ErrorIs(t, err, ErrRemoteSignalInvalid)
	_, err = svc.IssueRemoteRelayTicket(ctx, 55, "pc-office", "bad", "controller")
	require.ErrorIs(t, err, ErrRemoteSignalInvalid)

	// Self-signaling and unsupported kinds are rejected.
	_, err = svc.DispatchRemoteSignal(ctx, 55, RemoteSignalMessage{
		FromDeviceID:   "pc-home",
		TargetDeviceID: "pc-home",
		Kind:           "auth_req",
	})
	require.ErrorIs(t, err, ErrRemoteSignalInvalid)

	_, err = svc.DispatchRemoteSignal(ctx, 55, RemoteSignalMessage{
		FromDeviceID:   "pc-office",
		TargetDeviceID: "pc-home",
		Kind:           "evil_kind",
	})
	require.ErrorIs(t, err, ErrRemoteSignalInvalid)
}
