package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	redisKeyRemoteSnapshotPrefix    = "loomex:agent:sync:snap:"
	redisKeyRemoteCmdQueuePrefix    = "loomex:agent:sync:cmds:"
	redisKeyRemoteSignalQueuePrefix = "loomex:agent:sync:sigs:"
	redisKeyRemoteUILockPrefix      = "loomex:agent:sync:ui_lock:"
	redisKeyRemoteAssetPrefix       = "loomex:agent:sync:asset:"
	remoteSnapshotTTL               = 5 * time.Minute
	remoteCmdQueueTTL               = 2 * time.Minute
	remoteSignalQueueTTL            = 2 * time.Minute
	remoteUILockTTL                 = 10 * time.Minute
	remotePreviewAssetTTL           = 2 * time.Hour
	remoteMaxPreviewAssetBytes      = 3 * 1024 * 1024
	remoteMaxSignalPayloadBytes     = 512 * 1024
	remoteMaxSessionsPerSnapshot    = 50
	remoteMaxProjectsPerSnapshot    = 50
	remoteMaxTasksPerSnapshot       = 80
	remoteMaxTurnsPerSession        = 12
	remoteMaxPendingCommandsPerDev  = 30
	remoteMaxPendingSignalsPerDev   = 120
	remoteRelayTicketTTL            = 10 * time.Minute
	defaultRemoteL3RelayURL         = "https://www.loomex.lol"
)

var validRemoteSessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,96}$`)

var (
	ErrRemoteApprovalAlreadyResolved = errors.New("该请求已在其他设备处理完成")
	ErrRemoteCommandInvalid          = errors.New("无效的远程控制指令")
	ErrRemoteSignalInvalid           = errors.New("无效的远程控制信令")
	ErrRemoteAssetNotFound           = errors.New("远程预览图片不存在或已过期")
	ErrRemoteAssetInvalid            = errors.New("远程预览图片格式或大小不符合要求")
)

type RemotePreviewAsset struct {
	RawPath  string `json:"raw_path,omitempty"`
	AssetID  string `json:"asset_id"`
	Filename string `json:"filename,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
}

type RemoteGroupOption struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	Platform       string  `json:"platform,omitempty"`
	RateMultiplier float64 `json:"rate_multiplier,omitempty"`
}

type RemoteTurnProcessItem struct {
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	Status string `json:"status,omitempty"`
}

type RemoteTurnSummary struct {
	ID            string                  `json:"id"`
	Role          string                  `json:"role"`
	Content       string                  `json:"content"`
	Status        string                  `json:"status,omitempty"`
	Error         string                  `json:"error,omitempty"`
	CreatedAt     int64                   `json:"created_at"`
	ProcessItems  []RemoteTurnProcessItem `json:"process_items,omitempty"`
	PreviewAssets []RemotePreviewAsset    `json:"preview_assets,omitempty"`
}

type RemoteSessionSnapshot struct {
	SessionID         string              `json:"session_id"`
	Title             string              `json:"title"`
	WorkspaceDir      string              `json:"workspace_dir,omitempty"`
	Status            string              `json:"status"` // "idle" | "running" | "needs_approval" | "unread"
	UpdatedAt         int64               `json:"updated_at"`
	ActiveTurnPreview string              `json:"active_turn_preview,omitempty"`
	Turns             []RemoteTurnSummary `json:"turns,omitempty"`
}

type RemotePendingApproval struct {
	RequestID   string   `json:"request_id"`
	SessionID   string   `json:"session_id"`
	Method      string   `json:"method"` // "confirm" | "select" | "input" | "editor"
	Title       string   `json:"title"`
	Message     string   `json:"message,omitempty"`
	Options     []string `json:"options,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	CreatedAt   int64    `json:"created_at"`
}

type RemoteProjectSnapshot struct {
	Path                string `json:"path"`
	Name                string `json:"name"`
	IsDefault           bool   `json:"is_default,omitempty"`
	Pinned              bool   `json:"pinned,omitempty"`
	SessionCount        int    `json:"session_count"`
	RunningSessionCount int    `json:"running_session_count"`
	TaskCount           int    `json:"task_count"`
	EnabledTaskCount    int    `json:"enabled_task_count"`
	LastActivityAt      int64  `json:"last_activity_at,omitempty"`
}

type RemoteTaskSnapshot struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Prompt          string `json:"prompt,omitempty"`
	WorkspaceDir    string `json:"workspace_dir,omitempty"`
	ScheduleKind    string `json:"schedule_kind,omitempty"` // "interval" | "daily" | "weekly" | "manual"
	IntervalMinutes int    `json:"interval_minutes,omitempty"`
	DailyTime       string `json:"daily_time,omitempty"`
	WeeklyDay       int    `json:"weekly_day,omitempty"`
	Enabled         bool   `json:"enabled"`
	ReadOnly        bool   `json:"read_only,omitempty"`
	LastStatus      string `json:"last_status,omitempty"`
	LastRunAt       int64  `json:"last_run_at,omitempty"`
	NextRunAt       int64  `json:"next_run_at,omitempty"`
}

type RemoteDeviceSnapshot struct {
	DeviceID                string                  `json:"device_id"`
	DeviceName              string                  `json:"device_name,omitempty"`
	OS                      string                  `json:"os,omitempty"`
	Arch                    string                  `json:"arch,omitempty"`
	AppVersion              string                  `json:"app_version,omitempty"`
	Online                  bool                    `json:"online"`
	UpdatedAt               int64                   `json:"updated_at"`
	RemoteControlEnabled    bool                    `json:"remote_control_enabled,omitempty"`
	RemoteAuthMode          string                  `json:"remote_auth_mode,omitempty"` // "password" | "confirm"
	RemoteCapabilities      []string                `json:"remote_capabilities,omitempty"`
	ActiveSessionID         string                  `json:"active_session_id,omitempty"`
	DefaultWorkspaceDir     string                  `json:"default_workspace_dir,omitempty"`
	ActiveGroupID           int64                   `json:"active_group_id,omitempty"`
	ActiveGroupName         string                  `json:"active_group_name,omitempty"`
	ActiveModelID           string                  `json:"active_model_id,omitempty"`
	ActiveThinkingLevel     string                  `json:"active_thinking_level,omitempty"`
	AvailableGroups         []RemoteGroupOption     `json:"available_groups,omitempty"`
	AvailableModels         []string                `json:"available_models,omitempty"`
	AvailableThinkingLevels []string                `json:"available_thinking_levels,omitempty"`
	Projects                []RemoteProjectSnapshot `json:"projects"`
	Tasks                   []RemoteTaskSnapshot    `json:"tasks"`
	Sessions                []RemoteSessionSnapshot `json:"sessions"`
	PendingApprovals        []RemotePendingApproval `json:"pending_approvals"`
}

type RemoteCommand struct {
	ID            string `json:"id"`
	DeviceID      string `json:"device_id"`
	SessionID     string `json:"session_id,omitempty"`
	WorkspaceDir  string `json:"workspace_dir,omitempty"`
	TaskID        string `json:"task_id,omitempty"`
	Type          string `json:"type"` // "prompt" | "abort" | "resolve_ui" | "new_session" | "run_task" | "select_model" | "fetch_preview_asset"
	Text          string `json:"text,omitempty"`
	Mode          string `json:"mode,omitempty"` // "queue" | "steer"
	RequestID     string `json:"request_id,omitempty"`
	Confirmed     *bool  `json:"confirmed,omitempty"`
	Value         string `json:"value,omitempty"`
	Cancelled     bool   `json:"cancelled,omitempty"`
	GroupID       int64  `json:"group_id,omitempty"`
	ModelID       string `json:"model_id,omitempty"`
	ThinkingLevel string `json:"thinking_level,omitempty"`
	Path          string `json:"path,omitempty"`
	CreatedAt     int64  `json:"created_at"`
}

type StoredRemotePreviewAsset struct {
	AssetID    string    `json:"asset_id"`
	DeviceID   string    `json:"device_id,omitempty"`
	Filename   string    `json:"filename"`
	MimeType   string    `json:"mime_type"`
	DataBase64 string    `json:"data_base64"`
	SizeBytes  int       `json:"size_bytes"`
	ExpiresAt  time.Time `json:"expires_at"`
}

type RemoteWSClient struct {
	ID       string
	UserID   int64
	Role     string // "pc" | "mobile"
	DeviceID string
	Send     chan []byte
}

type RemoteSignalMessage struct {
	ID             string          `json:"id"`
	FromDeviceID   string          `json:"from_device_id"`
	FromDeviceName string          `json:"from_device_name,omitempty"`
	TargetDeviceID string          `json:"target_device_id"`
	SessionID      string          `json:"session_id,omitempty"`
	Kind           string          `json:"kind"` // "auth_req" | "auth_challenge" | "auth_response" | "auth_ok" | "auth_reject" | "disconnect" | "e2ee_frame" | "ice_candidate" | "sdp_offer" | "sdp_answer"
	Level          string          `json:"level,omitempty"` // "L1" | "L2" | "L3"
	Payload        json.RawMessage `json:"payload,omitempty"`
	CreatedAt      int64           `json:"created_at"`
}

type loomexRemoteSyncState struct {
	mu           sync.RWMutex
	clients      map[int64]map[string]*RemoteWSClient
	memSnapshots map[string]RemoteDeviceSnapshot     // key: userID:deviceID
	memCommands  map[string][]RemoteCommand          // key: userID:deviceID
	memSignals   map[string][]RemoteSignalMessage    // key: userID:targetDeviceID
	memUILocks   map[string]uiLockEntry              // key: userID:deviceID:requestID
	memAssets    map[string]StoredRemotePreviewAsset // key: userID:assetID
}

type uiLockEntry struct {
	ResolvedBy string
	ExpiresAt  time.Time
}

func (s *LoomexAgentService) remote() *loomexRemoteSyncState {
	s.remoteOnce.Do(func() {
		s.remoteHub = &loomexRemoteSyncState{
			clients:      make(map[int64]map[string]*RemoteWSClient),
			memSnapshots: make(map[string]RemoteDeviceSnapshot),
			memCommands:  make(map[string][]RemoteCommand),
			memSignals:   make(map[string][]RemoteSignalMessage),
			memUILocks:   make(map[string]uiLockEntry),
			memAssets:    make(map[string]StoredRemotePreviewAsset),
		}
	})
	return s.remoteHub
}

func (s *LoomexAgentService) RegisterWSClient(userID int64, role, deviceID string) *RemoteWSClient {
	id, _ := randomHexBytes(12)
	client := &RemoteWSClient{
		ID:       id,
		UserID:   userID,
		Role:     strings.ToLower(strings.TrimSpace(role)),
		DeviceID: strings.TrimSpace(deviceID),
		Send:     make(chan []byte, 48),
	}
	if client.Role != "pc" {
		client.Role = "mobile"
	}
	hub := s.remote()
	hub.mu.Lock()
	if hub.clients[userID] == nil {
		hub.clients[userID] = make(map[string]*RemoteWSClient)
	}
	hub.clients[userID][client.ID] = client
	hub.mu.Unlock()
	return client
}

func (s *LoomexAgentService) UnregisterWSClient(client *RemoteWSClient) {
	if client == nil {
		return
	}
	hub := s.remote()
	hub.mu.Lock()
	if userClients, ok := hub.clients[client.UserID]; ok {
		delete(userClients, client.ID)
		if len(userClients) == 0 {
			delete(hub.clients, client.UserID)
		}
	}
	hub.mu.Unlock()
	close(client.Send)
}

func (s *LoomexAgentService) broadcastWSEvent(userID int64, targetRole, targetDeviceID string, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	hub := s.remote()
	hub.mu.RLock()
	defer hub.mu.RUnlock()
	userClients := hub.clients[userID]
	for _, c := range userClients {
		if targetRole != "" && c.Role != targetRole {
			continue
		}
		if targetDeviceID != "" && c.DeviceID != targetDeviceID {
			continue
		}
		select {
		case c.Send <- raw:
		default:
			// Drop frame for slow client instead of blocking the hub.
		}
	}
}

func sanitizeSnapshot(in RemoteDeviceSnapshot) RemoteDeviceSnapshot {
	in.DeviceID = strings.TrimSpace(in.DeviceID)
	in.DeviceName = strings.TrimSpace(in.DeviceName)
	in.Online = true
	if in.UpdatedAt <= 0 {
		in.UpdatedAt = time.Now().UnixMilli()
	}
	if len(in.Sessions) > remoteMaxSessionsPerSnapshot {
		in.Sessions = in.Sessions[:remoteMaxSessionsPerSnapshot]
	}
	for i := range in.Sessions {
		if len(in.Sessions[i].Turns) > remoteMaxTurnsPerSession {
			start := len(in.Sessions[i].Turns) - remoteMaxTurnsPerSession
			in.Sessions[i].Turns = in.Sessions[i].Turns[start:]
		}
		for j := range in.Sessions[i].Turns {
			// Bound per-turn text payload to keep sync fast & lightweight.
			if len(in.Sessions[i].Turns[j].Content) > 16000 {
				in.Sessions[i].Turns[j].Content = in.Sessions[i].Turns[j].Content[:16000] + "\n…(内容过长已截断)"
			}
		}
	}
	if in.Sessions == nil {
		in.Sessions = []RemoteSessionSnapshot{}
	}
	if in.PendingApprovals == nil {
		in.PendingApprovals = []RemotePendingApproval{}
	}
	if len(in.Tasks) > remoteMaxTasksPerSnapshot {
		in.Tasks = in.Tasks[:remoteMaxTasksPerSnapshot]
	}
	if in.Tasks == nil {
		in.Tasks = []RemoteTaskSnapshot{}
	}
	if len(in.Projects) > remoteMaxProjectsPerSnapshot {
		in.Projects = in.Projects[:remoteMaxProjectsPerSnapshot]
	}
	// 兼容旧版客户端：若未显式上报 projects，自动基于 sessions / tasks 聚合项目列表
	if len(in.Projects) == 0 && (len(in.Sessions) > 0 || len(in.Tasks) > 0) {
		projIdx := make(map[string]int)
		derived := make([]RemoteProjectSnapshot, 0)
		ensureProj := func(dir string) int {
			d := strings.TrimSpace(dir)
			if d == "" {
				d = "__default__"
			}
			if idx, ok := projIdx[d]; ok {
				return idx
			}
			name := d
			if d == "__default__" {
				name = "默认文件夹"
			} else {
				trimmed := strings.TrimRight(d, `/\`)
				if idx := strings.LastIndexAny(trimmed, `/\`); idx >= 0 && idx+1 < len(trimmed) {
					name = trimmed[idx+1:]
				}
			}
			idx := len(derived)
			projIdx[d] = idx
			derived = append(derived, RemoteProjectSnapshot{
				Path:      d,
				Name:      name,
				IsDefault: d == "__default__" || (in.DefaultWorkspaceDir != "" && d == in.DefaultWorkspaceDir),
			})
			return idx
		}
		for _, sess := range in.Sessions {
			idx := ensureProj(sess.WorkspaceDir)
			derived[idx].SessionCount++
			if sess.Status == "running" || sess.Status == "needs_approval" {
				derived[idx].RunningSessionCount++
			}
			if sess.UpdatedAt > derived[idx].LastActivityAt {
				derived[idx].LastActivityAt = sess.UpdatedAt
			}
		}
		for _, task := range in.Tasks {
			idx := ensureProj(task.WorkspaceDir)
			derived[idx].TaskCount++
			if task.Enabled {
				derived[idx].EnabledTaskCount++
			}
			if task.LastRunAt > derived[idx].LastActivityAt {
				derived[idx].LastActivityAt = task.LastRunAt
			}
		}
		in.Projects = derived
	}
	if in.Projects == nil {
		in.Projects = []RemoteProjectSnapshot{}
	}
	return in
}

func (s *LoomexAgentService) UpsertRemoteSnapshot(ctx context.Context, userID int64, snap RemoteDeviceSnapshot) error {
	if userID <= 0 || strings.TrimSpace(snap.DeviceID) == "" {
		return fmt.Errorf("device_id is required")
	}
	snap = sanitizeSnapshot(snap)
	key := fmt.Sprintf("%d:%s", userID, snap.DeviceID)

	// Filter out any approvals that were already atomically resolved on another device.
	if len(snap.PendingApprovals) > 0 {
		filtered := make([]RemotePendingApproval, 0, len(snap.PendingApprovals))
		for _, p := range snap.PendingApprovals {
			if !s.isApprovalResolved(ctx, userID, snap.DeviceID, p.RequestID) {
				filtered = append(filtered, p)
			}
		}
		snap.PendingApprovals = filtered
	}

	if s.redis != nil {
		if raw, err := json.Marshal(snap); err == nil {
			_ = s.redis.Set(ctx, redisKeyRemoteSnapshotPrefix+key, raw, remoteSnapshotTTL).Err()
		}
	} else {
		hub := s.remote()
		hub.mu.Lock()
		hub.memSnapshots[key] = snap
		hub.mu.Unlock()
	}

	s.broadcastWSEvent(userID, "mobile", "", map[string]any{
		"type":     "snapshot_update",
		"snapshot": snap,
	})
	s.broadcastWSEventExceptDevice(userID, "pc", snap.DeviceID, map[string]any{
		"type":     "snapshot_update",
		"snapshot": snap,
	})
	return nil
}

func (s *LoomexAgentService) HasOnlineWSDevice(userID int64, role, deviceID string) bool {
	if userID <= 0 || strings.TrimSpace(deviceID) == "" {
		return false
	}
	targetRole := strings.ToLower(strings.TrimSpace(role))
	targetDev := strings.TrimSpace(deviceID)
	hub := s.remote()
	hub.mu.RLock()
	defer hub.mu.RUnlock()
	for _, c := range hub.clients[userID] {
		if targetRole != "" && c.Role != targetRole {
			continue
		}
		if c.DeviceID == targetDev {
			return true
		}
	}
	return false
}

func (s *LoomexAgentService) BroadcastDevicePresence(userID int64, deviceID string, online bool) {
	devID := strings.TrimSpace(deviceID)
	if userID <= 0 || devID == "" {
		return
	}
	payload := map[string]any{
		"type":      "device_presence",
		"device_id": devID,
		"online":    online,
		"ts":        time.Now().UnixMilli(),
	}
	s.broadcastWSEvent(userID, "mobile", "", payload)
	s.broadcastWSEventExceptDevice(userID, "pc", devID, payload)
}

func (s *LoomexAgentService) broadcastWSEventExceptDevice(userID int64, targetRole, excludeDeviceID string, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	hub := s.remote()
	hub.mu.RLock()
	defer hub.mu.RUnlock()
	for _, c := range hub.clients[userID] {
		if targetRole != "" && c.Role != targetRole {
			continue
		}
		if excludeDeviceID != "" && c.DeviceID == excludeDeviceID {
			continue
		}
		select {
		case c.Send <- raw:
		default:
		}
	}
}

func (s *LoomexAgentService) loadRemoteSnapshot(ctx context.Context, userID int64, deviceID string) (*RemoteDeviceSnapshot, bool) {
	key := fmt.Sprintf("%d:%s", userID, deviceID)
	if s.redis != nil {
		raw, err := s.redis.Get(ctx, redisKeyRemoteSnapshotPrefix+key).Bytes()
		if err != nil {
			return nil, false
		}
		var snap RemoteDeviceSnapshot
		if err := json.Unmarshal(raw, &snap); err != nil {
			return nil, false
		}
		return &snap, true
	}
	hub := s.remote()
	hub.mu.RLock()
	snap, ok := hub.memSnapshots[key]
	hub.mu.RUnlock()
	if !ok {
		return nil, false
	}
	return &snap, true
}

func (s *LoomexAgentService) ListRemoteDevices(ctx context.Context, userID int64) ([]RemoteDeviceSnapshot, error) {
	registered, err := s.ListUserDevices(ctx, userID)
	if err != nil {
		return nil, err
	}

	byID := make(map[string]*RemoteDeviceSnapshot, len(registered))
	for _, dev := range registered {
		entry := &RemoteDeviceSnapshot{
			DeviceID:         dev.DeviceID,
			DeviceName:       dev.DeviceName,
			OS:               dev.OS,
			Arch:             dev.Arch,
			AppVersion:       dev.AppVersion,
			Online:           dev.Online,
			UpdatedAt:        dev.LastSeenAt.UnixMilli(),
			Projects:         []RemoteProjectSnapshot{},
			Tasks:            []RemoteTaskSnapshot{},
			Sessions:         []RemoteSessionSnapshot{},
			PendingApprovals: []RemotePendingApproval{},
		}
		if snap, ok := s.loadRemoteSnapshot(ctx, userID, dev.DeviceID); ok {
			normalized := sanitizeSnapshot(*snap)
			entry.RemoteControlEnabled = normalized.RemoteControlEnabled
			entry.RemoteAuthMode = normalized.RemoteAuthMode
			entry.RemoteCapabilities = normalized.RemoteCapabilities
			entry.DefaultWorkspaceDir = normalized.DefaultWorkspaceDir
			entry.ActiveGroupID = normalized.ActiveGroupID
			entry.ActiveGroupName = normalized.ActiveGroupName
			entry.ActiveModelID = normalized.ActiveModelID
			entry.ActiveThinkingLevel = normalized.ActiveThinkingLevel
			entry.AvailableGroups = normalized.AvailableGroups
			entry.AvailableModels = normalized.AvailableModels
			entry.AvailableThinkingLevels = normalized.AvailableThinkingLevels
			entry.Projects = normalized.Projects
			entry.Tasks = normalized.Tasks
			entry.Sessions = normalized.Sessions
			entry.PendingApprovals = normalized.PendingApprovals
			entry.ActiveSessionID = normalized.ActiveSessionID
			if normalized.UpdatedAt > entry.UpdatedAt {
				entry.UpdatedAt = normalized.UpdatedAt
			}
			// Treat device as online if a fresh snapshot arrived within 90s even if heartbeat lagged.
			if time.Since(time.UnixMilli(normalized.UpdatedAt)) <= 90*time.Second {
				entry.Online = true
			}
		}
		byID[dev.DeviceID] = entry
	}

	// Include in-memory snapshots for unit tests / devices without DB rows yet.
	if s.redis == nil {
		hub := s.remote()
		hub.mu.RLock()
		prefix := fmt.Sprintf("%d:", userID)
		for k, snap := range hub.memSnapshots {
			if !strings.HasPrefix(k, prefix) {
				continue
			}
			if _, exists := byID[snap.DeviceID]; !exists {
				copied := snap
				byID[snap.DeviceID] = &copied
			}
		}
		hub.mu.RUnlock()
	}

	out := make([]RemoteDeviceSnapshot, 0, len(byID))
	for _, v := range byID {
		out = append(out, *v)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		if out[i].RemoteControlEnabled != out[j].RemoteControlEnabled {
			return out[i].RemoteControlEnabled
		}
		nameI := strings.ToLower(strings.TrimSpace(out[i].DeviceName))
		nameJ := strings.ToLower(strings.TrimSpace(out[j].DeviceName))
		if nameI != nameJ {
			return nameI < nameJ
		}
		return out[i].DeviceID < out[j].DeviceID
	})
	return out, nil
}

// ClaimApprovalResolution enforces cross-device atomic mutex on a pending UI request_id.
func (s *LoomexAgentService) ClaimApprovalResolution(ctx context.Context, userID int64, deviceID, requestID, resolvedBy string) (bool, string) {
	deviceID = strings.TrimSpace(deviceID)
	requestID = strings.TrimSpace(requestID)
	if deviceID == "" || requestID == "" {
		return false, ""
	}
	if strings.TrimSpace(resolvedBy) == "" {
		resolvedBy = "unknown"
	}
	key := fmt.Sprintf("%d:%s:%s", userID, deviceID, requestID)
	if s.redis != nil {
		ok, err := s.redis.SetNX(ctx, redisKeyRemoteUILockPrefix+key, resolvedBy, remoteUILockTTL).Result()
		if err != nil {
			return false, ""
		}
		if ok {
			return true, ""
		}
		winner, _ := s.redis.Get(ctx, redisKeyRemoteUILockPrefix+key).Result()
		return false, winner
	}

	hub := s.remote()
	hub.mu.Lock()
	defer hub.mu.Unlock()
	now := time.Now()
	for k, e := range hub.memUILocks {
		if e.ExpiresAt.Before(now) {
			delete(hub.memUILocks, k)
		}
	}
	if existing, exists := hub.memUILocks[key]; exists && existing.ExpiresAt.After(now) {
		return false, existing.ResolvedBy
	}
	hub.memUILocks[key] = uiLockEntry{
		ResolvedBy: resolvedBy,
		ExpiresAt:  now.Add(remoteUILockTTL),
	}
	return true, ""
}

func (s *LoomexAgentService) isApprovalResolved(ctx context.Context, userID int64, deviceID, requestID string) bool {
	key := fmt.Sprintf("%d:%s:%s", userID, strings.TrimSpace(deviceID), strings.TrimSpace(requestID))
	if s.redis != nil {
		n, err := s.redis.Exists(ctx, redisKeyRemoteUILockPrefix+key).Result()
		return err == nil && n > 0
	}
	hub := s.remote()
	hub.mu.RLock()
	e, ok := hub.memUILocks[key]
	hub.mu.RUnlock()
	return ok && e.ExpiresAt.After(time.Now())
}

func (s *LoomexAgentService) removePendingApprovalFromSnapshot(ctx context.Context, userID int64, deviceID, requestID string) {
	snap, ok := s.loadRemoteSnapshot(ctx, userID, deviceID)
	if !ok || snap == nil || len(snap.PendingApprovals) == 0 {
		return
	}
	next := make([]RemotePendingApproval, 0, len(snap.PendingApprovals))
	for _, item := range snap.PendingApprovals {
		if item.RequestID != requestID {
			next = append(next, item)
		}
	}
	if len(next) == len(snap.PendingApprovals) {
		return
	}
	snap.PendingApprovals = next
	key := fmt.Sprintf("%d:%s", userID, deviceID)
	if s.redis != nil {
		if raw, err := json.Marshal(snap); err == nil {
			_ = s.redis.Set(ctx, redisKeyRemoteSnapshotPrefix+key, raw, remoteSnapshotTTL).Err()
		}
	} else {
		hub := s.remote()
		hub.mu.Lock()
		hub.memSnapshots[key] = *snap
		hub.mu.Unlock()
	}
}

func (s *LoomexAgentService) NotifyApprovalResolved(ctx context.Context, userID int64, deviceID, requestID, resolvedBy string) bool {
	claimed, _ := s.ClaimApprovalResolution(ctx, userID, deviceID, requestID, resolvedBy)
	s.removePendingApprovalFromSnapshot(ctx, userID, deviceID, requestID)
	s.broadcastWSEvent(userID, "", "", map[string]any{
		"type":        "ui_resolved",
		"device_id":   strings.TrimSpace(deviceID),
		"request_id":  strings.TrimSpace(requestID),
		"resolved_by": resolvedBy,
	})
	return claimed
}

func (s *LoomexAgentService) DispatchRemoteCommand(ctx context.Context, userID int64, cmd RemoteCommand) (*RemoteCommand, error) {
	cmd.DeviceID = strings.TrimSpace(cmd.DeviceID)
	cmd.SessionID = strings.TrimSpace(cmd.SessionID)
	cmd.Type = strings.ToLower(strings.TrimSpace(cmd.Type))
	if cmd.DeviceID == "" {
		return nil, fmt.Errorf("%w: device_id is required", ErrRemoteCommandInvalid)
	}
	switch cmd.Type {
	case "prompt":
		cmd.Text = strings.TrimSpace(cmd.Text)
		if cmd.Text == "" {
			return nil, fmt.Errorf("%w: prompt text is empty", ErrRemoteCommandInvalid)
		}
		if cmd.Mode != "steer" {
			cmd.Mode = "queue"
		}
	case "abort":
		// session_id optional (defaults to active session on PC)
	case "new_session":
		cmd.WorkspaceDir = strings.TrimSpace(cmd.WorkspaceDir)
		cmd.Text = strings.TrimSpace(cmd.Text)
	case "run_task":
		cmd.TaskID = strings.TrimSpace(cmd.TaskID)
		if cmd.TaskID == "" {
			return nil, fmt.Errorf("%w: task_id is required", ErrRemoteCommandInvalid)
		}
	case "select_model":
		cmd.ModelID = strings.TrimSpace(cmd.ModelID)
		cmd.ThinkingLevel = strings.TrimSpace(cmd.ThinkingLevel)
		if cmd.GroupID <= 0 && cmd.ModelID == "" && cmd.ThinkingLevel == "" {
			return nil, fmt.Errorf("%w: group_id, model_id or thinking_level is required", ErrRemoteCommandInvalid)
		}
	case "fetch_preview_asset":
		cmd.Path = strings.TrimSpace(cmd.Path)
		cmd.WorkspaceDir = strings.TrimSpace(cmd.WorkspaceDir)
		if cmd.Path == "" {
			return nil, fmt.Errorf("%w: path is required", ErrRemoteCommandInvalid)
		}
	case "resolve_ui":
		cmd.RequestID = strings.TrimSpace(cmd.RequestID)
		if cmd.RequestID == "" {
			return nil, fmt.Errorf("%w: request_id is required", ErrRemoteCommandInvalid)
		}
		claimed, _ := s.ClaimApprovalResolution(ctx, userID, cmd.DeviceID, cmd.RequestID, "mobile")
		if !claimed {
			return nil, ErrRemoteApprovalAlreadyResolved
		}
		s.removePendingApprovalFromSnapshot(ctx, userID, cmd.DeviceID, cmd.RequestID)
		s.broadcastWSEvent(userID, "", "", map[string]any{
			"type":        "ui_resolved",
			"device_id":   cmd.DeviceID,
			"request_id":  cmd.RequestID,
			"resolved_by": "mobile",
		})
	default:
		return nil, fmt.Errorf("%w: unsupported command type %q", ErrRemoteCommandInvalid, cmd.Type)
	}
	switch cmd.Type {
	case "prompt":
		s.RecordRemoteMetric("prompt_cmds")
	case "resolve_ui":
		s.RecordRemoteMetric("approval_cmds")
	case "run_task":
		s.RecordRemoteMetric("task_cmds")
	default:
		s.RecordRemoteMetric("other_cmds")
	}

	cmdID, _ := randomHexBytes(12)
	cmd.ID = "cmd_" + cmdID
	cmd.CreatedAt = time.Now().UnixMilli()

	// Store in command queue for reliable delivery (HTTP poll fallback / reconnect recovery).
	qKey := fmt.Sprintf("%d:%s", userID, cmd.DeviceID)
	if s.redis != nil {
		if raw, err := json.Marshal(cmd); err == nil {
			redisKey := redisKeyRemoteCmdQueuePrefix + qKey
			_ = s.redis.RPush(ctx, redisKey, raw).Err()
			_ = s.redis.LTrim(ctx, redisKey, -remoteMaxPendingCommandsPerDev, -1).Err()
			_ = s.redis.Expire(ctx, redisKey, remoteCmdQueueTTL).Err()
		}
	} else {
		hub := s.remote()
		hub.mu.Lock()
		list := append(hub.memCommands[qKey], cmd)
		if len(list) > remoteMaxPendingCommandsPerDev {
			list = list[len(list)-remoteMaxPendingCommandsPerDev:]
		}
		hub.memCommands[qKey] = list
		hub.mu.Unlock()
	}

	// Push immediately to connected PC WebSocket if online.
	s.broadcastWSEvent(userID, "pc", cmd.DeviceID, map[string]any{
		"type":    "command",
		"command": cmd,
	})

	return &cmd, nil
}

func (s *LoomexAgentService) PollRemoteCommands(ctx context.Context, userID int64, deviceID string) ([]RemoteCommand, error) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return []RemoteCommand{}, nil
	}
	qKey := fmt.Sprintf("%d:%s", userID, deviceID)
	if s.redis != nil {
		redisKey := redisKeyRemoteCmdQueuePrefix + qKey
		pipe := s.redis.TxPipeline()
		lrange := pipe.LRange(ctx, redisKey, 0, -1)
		pipe.Del(ctx, redisKey)
		if _, err := pipe.Exec(ctx); err != nil {
			return []RemoteCommand{}, nil
		}
		rawList := lrange.Val()
		out := make([]RemoteCommand, 0, len(rawList))
		for _, raw := range rawList {
			var c RemoteCommand
			if err := json.Unmarshal([]byte(raw), &c); err == nil {
				out = append(out, c)
			}
		}
		return out, nil
	}

	hub := s.remote()
	hub.mu.Lock()
	items := hub.memCommands[qKey]
	delete(hub.memCommands, qKey)
	hub.mu.Unlock()
	if items == nil {
		return []RemoteCommand{}, nil
	}
	return items, nil
}

func isAllowedRemoteAssetMime(mime string) bool {
	switch strings.ToLower(strings.TrimSpace(mime)) {
	case "image/png", "image/jpeg", "image/webp", "image/gif", "image/svg+xml":
		return true
	default:
		return false
	}
}

func (s *LoomexAgentService) StoreRemotePreviewAsset(
	ctx context.Context,
	userID int64,
	deviceID, filename, mimeType, dataBase64 string,
) (*StoredRemotePreviewAsset, error) {
	if userID <= 0 {
		return nil, ErrRemoteAssetInvalid
	}
	cleanMime := strings.ToLower(strings.TrimSpace(mimeType))
	if !isAllowedRemoteAssetMime(cleanMime) {
		return nil, fmt.Errorf("%w: unsupported mime type", ErrRemoteAssetInvalid)
	}
	trimmedB64 := strings.TrimSpace(dataBase64)
	if trimmedB64 == "" {
		return nil, fmt.Errorf("%w: empty payload", ErrRemoteAssetInvalid)
	}
	decoded, err := base64.StdEncoding.DecodeString(trimmedB64)
	if err != nil || len(decoded) == 0 || len(decoded) > remoteMaxPreviewAssetBytes {
		return nil, fmt.Errorf("%w: invalid base64 or exceeds 3MB limit", ErrRemoteAssetInvalid)
	}
	cleanName := strings.TrimSpace(filename)
	if cleanName == "" {
		cleanName = "preview.png"
	}
	if len(cleanName) > 180 {
		cleanName = cleanName[:180]
	}
	assetHex, _ := randomHexBytes(16)
	assetID := "ast_" + assetHex
	entry := StoredRemotePreviewAsset{
		AssetID:    assetID,
		DeviceID:   strings.TrimSpace(deviceID),
		Filename:   cleanName,
		MimeType:   cleanMime,
		DataBase64: trimmedB64,
		SizeBytes:  len(decoded),
		ExpiresAt:  time.Now().Add(remotePreviewAssetTTL),
	}

	key := fmt.Sprintf("%d:%s", userID, assetID)
	if s.redis != nil {
		if raw, err := json.Marshal(entry); err == nil {
			if err := s.redis.Set(ctx, redisKeyRemoteAssetPrefix+key, raw, remotePreviewAssetTTL).Err(); err != nil {
				return nil, err
			}
		}
	} else {
		hub := s.remote()
		hub.mu.Lock()
		now := time.Now()
		for k, v := range hub.memAssets {
			if v.ExpiresAt.Before(now) {
				delete(hub.memAssets, k)
			}
		}
		if len(hub.memAssets) >= 120 {
			for k := range hub.memAssets {
				delete(hub.memAssets, k)
				if len(hub.memAssets) < 100 {
					break
				}
			}
		}
		hub.memAssets[key] = entry
		hub.mu.Unlock()
	}
	s.RecordRemoteMetric("preview_uploads")
	return &entry, nil
}

func (s *LoomexAgentService) GetRemotePreviewAsset(
	ctx context.Context,
	userID int64,
	assetID string,
) ([]byte, *StoredRemotePreviewAsset, error) {
	cleanID := strings.TrimSpace(assetID)
	if userID <= 0 || cleanID == "" {
		return nil, nil, ErrRemoteAssetNotFound
	}
	key := fmt.Sprintf("%d:%s", userID, cleanID)
	var entry StoredRemotePreviewAsset
	if s.redis != nil {
		raw, err := s.redis.Get(ctx, redisKeyRemoteAssetPrefix+key).Bytes()
		if err != nil {
			return nil, nil, ErrRemoteAssetNotFound
		}
		if err := json.Unmarshal(raw, &entry); err != nil {
			return nil, nil, ErrRemoteAssetNotFound
		}
	} else {
		hub := s.remote()
		hub.mu.RLock()
		found, ok := hub.memAssets[key]
		hub.mu.RUnlock()
		if !ok || found.ExpiresAt.Before(time.Now()) {
			return nil, nil, ErrRemoteAssetNotFound
		}
		entry = found
	}
	decoded, err := base64.StdEncoding.DecodeString(entry.DataBase64)
	if err != nil {
		return nil, nil, ErrRemoteAssetNotFound
	}
	return decoded, &entry, nil
}

// GetRemoteL3RelayURL returns the dedicated high-bandwidth relay base URL for L3 remote desktop.
// It always pins to www.loomex.lol by default so low-quota secondary sites (e.g. www.loomex.space)
// never carry L3 media relay traffic.
func (s *LoomexAgentService) GetRemoteL3RelayURL() string {
	raw := strings.TrimSpace(os.Getenv("LOOMEX_REMOTE_L3_RELAY_URL"))
	if raw == "" {
		return defaultRemoteL3RelayURL
	}
	return strings.TrimRight(raw, "/")
}

func isAllowedRemoteSignalKind(kind string) bool {
	switch kind {
	case "auth_req", "auth_challenge", "auth_response", "auth_ok", "auth_reject",
		"disconnect", "e2ee_frame", "ice_candidate", "sdp_offer", "sdp_answer":
		return true
	default:
		return false
	}
}

type RemoteRelayTicket struct {
	Ticket    string `json:"ticket"`
	ExpiresAt int64  `json:"expires_at"`
	RelayURL  string `json:"relay_url"`
}

func (s *LoomexAgentService) isRegisteredRemoteDevice(ctx context.Context, userID int64, deviceID string) bool {
	cleanID := strings.TrimSpace(deviceID)
	if userID <= 0 || cleanID == "" {
		return false
	}
	if onlineSet := s.onlineDeviceKeySet(ctx); onlineSet[fmt.Sprintf("%d:%s", userID, cleanID)] {
		return true
	}
	devices, err := s.ListUserDevices(ctx, userID)
	if err == nil {
		for _, dev := range devices {
			if strings.TrimSpace(dev.DeviceID) == cleanID {
				return true
			}
		}
	}
	return false
}

// IssueRemoteRelayTicket mints a short-lived stateless HMAC-SHA256 ticket verified by
// `loomex-remote-relay` on www.loomex.lol so anonymous clients cannot hijack sessions or abuse relay bandwidth.
func (s *LoomexAgentService) IssueRemoteRelayTicket(
	ctx context.Context,
	userID int64,
	deviceID, sessionID, role string,
) (*RemoteRelayTicket, error) {
	if userID <= 0 {
		return nil, ErrRemoteSignalInvalid
	}
	cleanDevice := strings.TrimSpace(deviceID)
	cleanSession := strings.TrimSpace(sessionID)
	cleanRole := strings.ToLower(strings.TrimSpace(role))
	if cleanRole != "host" && cleanRole != "controller" {
		return nil, fmt.Errorf("%w: invalid relay role", ErrRemoteSignalInvalid)
	}
	if !validRemoteSessionIDPattern.MatchString(cleanSession) {
		return nil, fmt.Errorf("%w: invalid session_id format", ErrRemoteSignalInvalid)
	}
	if !s.isRegisteredRemoteDevice(ctx, userID, cleanDevice) {
		return nil, fmt.Errorf("%w: unregistered device_id", ErrRemoteSignalInvalid)
	}

	expiresAt := time.Now().Add(remoteRelayTicketTTL).Unix()
	secret := strings.TrimSpace(os.Getenv("LOOMEX_REMOTE_RELAY_SECRET"))
	ticket := ""
	if secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = fmt.Fprintf(mac, "loomex-relay-v1|%s|%s|%d", cleanSession, cleanRole, expiresAt)
		ticket = fmt.Sprintf("%d.%s", expiresAt, hex.EncodeToString(mac.Sum(nil)))
	}
	return &RemoteRelayTicket{
		Ticket:    ticket,
		ExpiresAt: expiresAt,
		RelayURL:  s.GetRemoteL3RelayURL(),
	}, nil
}

// DispatchRemoteSignal forwards an end-to-end encrypted control/signaling packet
// between two devices signed into the exact same user account.
func (s *LoomexAgentService) DispatchRemoteSignal(ctx context.Context, userID int64, sig RemoteSignalMessage) (*RemoteSignalMessage, error) {
	if userID <= 0 {
		return nil, ErrRemoteSignalInvalid
	}
	sig.FromDeviceID = strings.TrimSpace(sig.FromDeviceID)
	sig.FromDeviceName = strings.TrimSpace(sig.FromDeviceName)
	sig.TargetDeviceID = strings.TrimSpace(sig.TargetDeviceID)
	sig.SessionID = strings.TrimSpace(sig.SessionID)
	sig.Kind = strings.ToLower(strings.TrimSpace(sig.Kind))
	sig.Level = strings.ToUpper(strings.TrimSpace(sig.Level))

	if sig.FromDeviceID == "" || sig.TargetDeviceID == "" {
		return nil, fmt.Errorf("%w: from_device_id and target_device_id are required", ErrRemoteSignalInvalid)
	}
	if sig.FromDeviceID == sig.TargetDeviceID {
		return nil, fmt.Errorf("%w: cannot signal the same device", ErrRemoteSignalInvalid)
	}
	// Enforce strict registered device ownership so a compromised JWT cannot spoof arbitrary
	// random from_device_id values to bypass the host's per-device password lockout.
	if !s.isRegisteredRemoteDevice(ctx, userID, sig.FromDeviceID) {
		return nil, fmt.Errorf("%w: from_device_id is not a registered device of this account", ErrRemoteSignalInvalid)
	}
	if !s.isRegisteredRemoteDevice(ctx, userID, sig.TargetDeviceID) {
		return nil, fmt.Errorf("%w: target_device_id is not a registered device of this account", ErrRemoteSignalInvalid)
	}
	if !isAllowedRemoteSignalKind(sig.Kind) {
		return nil, fmt.Errorf("%w: unsupported signal kind %q", ErrRemoteSignalInvalid, sig.Kind)
	}
	if len(sig.Payload) > remoteMaxSignalPayloadBytes {
		return nil, fmt.Errorf("%w: payload exceeds %d bytes", ErrRemoteSignalInvalid, remoteMaxSignalPayloadBytes)
	}
	if len(sig.FromDeviceName) > 120 {
		sig.FromDeviceName = sig.FromDeviceName[:120]
	}

	if sig.ID == "" {
		idHex, _ := randomHexBytes(12)
		sig.ID = "sig_" + idHex
	}
	sig.CreatedAt = time.Now().UnixMilli()

	key := fmt.Sprintf("%d:%s", userID, sig.TargetDeviceID)
	if s.redis != nil {
		if raw, err := json.Marshal(sig); err == nil {
			listKey := redisKeyRemoteSignalQueuePrefix + key
			pipe := s.redis.Pipeline()
			pipe.RPush(ctx, listKey, raw)
			pipe.LTrim(ctx, listKey, -remoteMaxPendingSignalsPerDev, -1)
			pipe.Expire(ctx, listKey, remoteSignalQueueTTL)
			_, _ = pipe.Exec(ctx)
		}
	} else {
		hub := s.remote()
		hub.mu.Lock()
		queue := append(hub.memSignals[key], sig)
		if len(queue) > remoteMaxPendingSignalsPerDev {
			queue = queue[len(queue)-remoteMaxPendingSignalsPerDev:]
		}
		hub.memSignals[key] = queue
		hub.mu.Unlock()
	}

	switch sig.Level {
	case "L1":
		s.RecordRemoteMetric("signal_l1")
	case "L2":
		s.RecordRemoteMetric("signal_l2")
	case "L3":
		s.RecordRemoteMetric("signal_l3")
	}
	s.broadcastWSEvent(userID, "pc", sig.TargetDeviceID, map[string]any{
		"type":   "remote_signal",
		"signal": sig,
	})
	return &sig, nil
}

// PollRemoteSignals drains queued cross-device signals addressed to deviceID under userID.
func (s *LoomexAgentService) PollRemoteSignals(ctx context.Context, userID int64, deviceID string) ([]RemoteSignalMessage, error) {
	deviceID = strings.TrimSpace(deviceID)
	if userID <= 0 || deviceID == "" {
		return []RemoteSignalMessage{}, nil
	}
	if !s.isRegisteredRemoteDevice(ctx, userID, deviceID) {
		return []RemoteSignalMessage{}, nil
	}
	key := fmt.Sprintf("%d:%s", userID, deviceID)
	if s.redis != nil {
		listKey := redisKeyRemoteSignalQueuePrefix + key
		pipe := s.redis.TxPipeline()
		lrange := pipe.LRange(ctx, listKey, 0, -1)
		pipe.Del(ctx, listKey)
		if _, err := pipe.Exec(ctx); err != nil {
			return []RemoteSignalMessage{}, nil
		}
		rawList := lrange.Val()
		if len(rawList) == 0 {
			return []RemoteSignalMessage{}, nil
		}
		out := make([]RemoteSignalMessage, 0, len(rawList))
		for _, item := range rawList {
			var sig RemoteSignalMessage
			if json.Unmarshal([]byte(item), &sig) == nil {
				out = append(out, sig)
			}
		}
		return out, nil
	}

	hub := s.remote()
	hub.mu.Lock()
	items := hub.memSignals[key]
	delete(hub.memSignals, key)
	hub.mu.Unlock()
	if items == nil {
		return []RemoteSignalMessage{}, nil
	}
	return items, nil
}
