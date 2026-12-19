package service

import (
	"context"
	"testing"
)

func TestLoomexAgentService_KickUserDeviceAndOpsNoticeHeartbeat(t *testing.T) {
	ctx := context.Background()
	svc := NewLoomexAgentService(nil, nil, nil)

	// 1. Update ops notice with upgrade policy & announcement
	notice, err := svc.UpdateOpsNotice(ctx, LoomexAgentOpsNotice{
		NoticeEnabled:      true,
		NoticeLevel:        "warning",
		NoticeTitle:        "升级提醒",
		NoticeBody:         "请升级至最新版本以获得更佳缓存性能",
		NoticeLinkURL:      "https://example.com/release",
		MinRecommendVer:    "0.1.90",
		MinForceUpgradeVer: "0.1.50",
		UpgradeMessage:     "旧版本即将停用",
	})
	if err != nil {
		t.Fatalf("UpdateOpsNotice failed: %v", err)
	}
	if notice.NoticeID == "" {
		t.Fatalf("expected auto-generated notice_id")
	}

	// Invalid notice URL should fail
	if _, err := svc.UpdateOpsNotice(ctx, LoomexAgentOpsNotice{
		NoticeEnabled: true,
		NoticeLinkURL: "javascript:alert(1)",
	}); err == nil {
		t.Fatalf("expected invalid notice_link_url error")
	}

	// 2. Register two devices for same user and verify ops_notice piggybacks on register/heartbeat
	reg1, err := svc.RegisterSession(ctx, 42, LoomexAgentRegisterRequest{
		DeviceID:   "dev-alpha-001",
		DeviceName: "MacBook Pro",
		OS:         "macos",
		Arch:       "arm64",
		AppVersion: "0.1.88",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("RegisterSession dev1 failed: %v", err)
	}
	if reg1.OpsNotice == nil || reg1.OpsNotice.NoticeTitle != "升级提醒" {
		t.Fatalf("expected ops_notice on RegisterSession response")
	}

	_, err = svc.RegisterSession(ctx, 42, LoomexAgentRegisterRequest{
		DeviceID:   "dev-beta-002",
		DeviceName: "Windows PC",
		OS:         "windows",
		Arch:       "x64",
		AppVersion: "0.1.94",
	}, "127.0.0.2")
	if err != nil {
		t.Fatalf("RegisterSession dev2 failed: %v", err)
	}

	hb, err := svc.Heartbeat(ctx, 42, LoomexAgentHeartbeatRequest{
		SessionToken: reg1.SessionToken,
		AppVersion:   "0.1.88",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("Heartbeat failed: %v", err)
	}
	if hb.OpsNotice == nil || hb.OpsNotice.MinRecommendVer != "0.1.90" {
		t.Fatalf("expected ops_notice on Heartbeat response")
	}

	// 3. Kick dev1 and verify only dev2 stays online & dev1 heartbeat becomes invalid
	revoked, err := svc.KickUserDevice(ctx, 42, "dev-alpha-001")
	if err != nil {
		t.Fatalf("KickUserDevice failed: %v", err)
	}
	if revoked != 1 {
		t.Fatalf("expected 1 revoked session, got %d", revoked)
	}

	if _, err := svc.Heartbeat(ctx, 42, LoomexAgentHeartbeatRequest{
		SessionToken: reg1.SessionToken,
	}, "127.0.0.1"); err != ErrLoomexAgentSessionInvalid {
		t.Fatalf("expected kicked session to be invalid, got %v", err)
	}

	online, err := svc.GetOnlineStats(ctx)
	if err != nil {
		t.Fatalf("GetOnlineStats failed: %v", err)
	}
	if online.OnlineDevices != 1 || online.Devices[0].DeviceID != "dev-beta-002" {
		t.Fatalf("expected only dev-beta-002 online, got %+v", online.Devices)
	}
}

func TestLoomexAgentService_RemoteWSStatsAndOverview(t *testing.T) {
	ctx := context.Background()
	svc := NewLoomexAgentService(nil, nil, nil)

	c1 := svc.RegisterWSClient(100, "pc", "pc-dev-1")
	c2 := svc.RegisterWSClient(100, "mobile", "mob-dev-1")
	c3 := svc.RegisterWSClient(101, "pc", "pc-dev-2")
	defer svc.UnregisterWSClient(c1)
	defer svc.UnregisterWSClient(c2)
	defer svc.UnregisterWSClient(c3)

	pc, mob, paired := svc.GetRemoteWSStats()
	if pc != 2 || mob != 1 || paired != 1 {
		t.Fatalf("unexpected WS stats: pc=%d mob=%d paired=%d", pc, mob, paired)
	}

	overview, err := svc.GetRealtimeOverview(ctx, 24)
	if err != nil {
		t.Fatalf("GetRealtimeOverview failed: %v", err)
	}
	if overview.WSPCCount != 2 || overview.WSMobileCount != 1 || overview.WSPairedUsers != 1 {
		t.Fatalf("unexpected overview WS stats: %+v", overview)
	}
	if len(overview.Snapshots) == 0 {
		t.Fatalf("expected live trailing snapshot point in overview")
	}
}
