package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/redis/go-redis/v9"
)

const (
	LoomexAgentHeaderToken    = "X-Loomex-Agent-Token"
	LoomexAgentHeaderTs       = "X-Loomex-Agent-Ts"
	LoomexAgentHeaderNonce    = "X-Loomex-Agent-Nonce"
	LoomexAgentHeaderSig      = "X-Loomex-Agent-Sig"
	LoomexAgentHeaderDiscount = "X-Loomex-Agent-Discount"

	SettingKeyLoomexAgentDiscountEnabled    = "loomex_agent_discount_enabled"
	SettingKeyLoomexAgentDiscountMultiplier = "loomex_agent_discount_multiplier"
	SettingKeyLoomexAgentMaxDevicesPerUser  = "loomex_agent_max_devices_per_user"
	SettingKeyLoomexAgentOnlineTTLSeconds   = "loomex_agent_online_ttl_seconds"

	defaultLoomexAgentDiscountEnabled    = true
	defaultLoomexAgentDiscountMultiplier = 0.8
	defaultLoomexAgentMaxDevicesPerUser  = 5
	defaultLoomexAgentOnlineTTLSeconds   = 120
	loomexAgentSessionTTL                = 30 * time.Minute
	loomexAgentMaxClockSkewSeconds       = 60
	loomexAgentNonceTTL                  = 150 * time.Second
	loomexAgentHeartbeatIntervalSeconds  = 45
	loomexAgentSettingsCacheTTL          = 15 * time.Second

	redisKeyLoomexAgentSessionPrefix     = "loomex:agent:sess:"
	redisKeyLoomexAgentOnlineZSet        = "loomex:agent:online"
	redisKeyLoomexAgentOnlineInfoPrefix  = "loomex:agent:online:info:"
	redisKeyLoomexAgentUserSessionPrefix = "loomex:agent:user_sessions:"
	redisKeyLoomexAgentNoncePrefix       = "loomex:agent:nonce:"
)

var (
	ErrLoomexAgentSessionInvalid  = errors.New("invalid or expired agent session")
	ErrLoomexAgentDeviceNotFound  = errors.New("agent device not found")
	ErrLoomexAgentInvalidSettings = errors.New("invalid loomex agent settings")
)

type AgentDevice struct {
	ID         int64     `json:"id"`
	UserID     int64     `json:"user_id"`
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	OS         string    `json:"os"`
	Arch       string    `json:"arch"`
	AppVersion string    `json:"app_version"`
	LastIP     string    `json:"last_ip"`
	LastSeenAt time.Time `json:"last_seen_at"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	Online     bool      `json:"online"`
}

type LoomexAgentRepository interface {
	UpsertDevice(ctx context.Context, device *AgentDevice) error
	TouchDeviceSeen(ctx context.Context, userID int64, deviceID, appVersion, lastIP string, seenAt time.Time) error
	ListUserDevices(ctx context.Context, userID int64) ([]AgentDevice, error)
	RenameUserDevice(ctx context.Context, userID int64, deviceID, name string) error
	DeleteUserDevice(ctx context.Context, userID int64, deviceID string) error
	LookupUserEmails(ctx context.Context, userIDs []int64) (map[int64]string, error)
}

type LoomexAgentSettings struct {
	DiscountEnabled    bool    `json:"discount_enabled"`
	DiscountMultiplier float64 `json:"discount_multiplier"`
	MaxDevicesPerUser  int     `json:"max_devices_per_user"`
	OnlineTTLSeconds   int     `json:"online_ttl_seconds"`
}

type LoomexAgentRegisterRequest struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	AppVersion string `json:"app_version"`
}

type LoomexAgentRegisterResponse struct {
	SessionToken       string  `json:"session_token"`
	SigningSecret      string  `json:"signing_secret"`
	ExpiresIn          int     `json:"expires_in"`
	HeartbeatInterval  int     `json:"heartbeat_interval"`
	DiscountEnabled    bool    `json:"discount_enabled"`
	DiscountMultiplier float64 `json:"discount_multiplier"`
}

type LoomexAgentHeartbeatRequest struct {
	SessionToken string `json:"session_token"`
	AppVersion   string `json:"app_version"`
}

type LoomexAgentHeartbeatResponse struct {
	OK                 bool    `json:"ok"`
	ExpiresIn          int     `json:"expires_in"`
	HeartbeatInterval  int     `json:"heartbeat_interval"`
	DiscountEnabled    bool    `json:"discount_enabled"`
	DiscountMultiplier float64 `json:"discount_multiplier"`
}

type LoomexAgentOnlineDevice struct {
	UserID     int64     `json:"user_id"`
	UserEmail  string    `json:"user_email"`
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	OS         string    `json:"os"`
	Arch       string    `json:"arch"`
	AppVersion string    `json:"app_version"`
	IP         string    `json:"ip"`
	LastSeenAt time.Time `json:"last_seen_at"`
}

type LoomexAgentOnlineStats struct {
	OnlineUsers       int                       `json:"online_users"`
	OnlineDevices     int                       `json:"online_devices"`
	PlatformBreakdown map[string]int            `json:"platform_breakdown"`
	VersionBreakdown  map[string]int            `json:"version_breakdown"`
	Devices           []LoomexAgentOnlineDevice `json:"devices"`
	Settings          LoomexAgentSettings       `json:"settings"`
}

type LoomexAgentSignatureInput struct {
	Token      string
	Timestamp  string
	Nonce      string
	Signature  string
	Method     string
	Path       string
	BodySHA256 string
}

type loomexAgentSessionRecord struct {
	Token           string `json:"token"`
	UserID          int64  `json:"user_id"`
	DeviceID        string `json:"device_id"`
	DeviceName      string `json:"device_name"`
	OS              string `json:"os"`
	Arch            string `json:"arch"`
	AppVersion      string `json:"app_version"`
	SigningSecret   string `json:"signing_secret"`
	IP              string `json:"ip"`
	CreatedAt       int64  `json:"created_at"`
	LastHeartbeatAt int64  `json:"last_heartbeat_at"`
	LastDBTouchAt   int64  `json:"last_db_touch_at"`
}

type LoomexAgentService struct {
	repo        LoomexAgentRepository
	settingRepo SettingRepository
	redis       *redis.Client

	settingsMu       sync.RWMutex
	cachedSettings   *LoomexAgentSettings
	cachedSettingsAt time.Time

	// In-memory fallback used when redis == nil (unit tests or local non-redis dev).
	memMu         sync.Mutex
	memSessions   map[string]*loomexAgentSessionRecord
	memOnline     map[string]*LoomexAgentOnlineDevice
	memUserTokens map[int64][]string
	memNonces     map[string]time.Time

	remoteOnce sync.Once
	remoteHub  *loomexRemoteSyncState
}

func NewLoomexAgentService(repo LoomexAgentRepository, settingRepo SettingRepository, redisClient *redis.Client) *LoomexAgentService {
	return &LoomexAgentService{
		repo:          repo,
		settingRepo:   settingRepo,
		redis:         redisClient,
		memSessions:   make(map[string]*loomexAgentSessionRecord),
		memOnline:     make(map[string]*LoomexAgentOnlineDevice),
		memUserTokens: make(map[int64][]string),
		memNonces:     make(map[string]time.Time),
	}
}

func WithLoomexAgentDiscount(ctx context.Context, multiplier float64) context.Context {
	if ctx == nil || multiplier <= 0 || multiplier >= 1.0 || math.IsNaN(multiplier) || math.IsInf(multiplier, 0) {
		return ctx
	}
	return context.WithValue(ctx, ctxkey.LoomexAgentDiscountMultiplier, multiplier)
}

func LoomexAgentDiscountFromContext(ctx context.Context) (float64, bool) {
	if ctx == nil {
		return 1.0, false
	}
	v, ok := ctx.Value(ctxkey.LoomexAgentDiscountMultiplier).(float64)
	if !ok || v <= 0 || v >= 1.0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 1.0, false
	}
	return v, true
}

func WithLoomexAgentVerified(ctx context.Context) context.Context {
	if ctx == nil {
		return ctx
	}
	return context.WithValue(ctx, ctxkey.LoomexAgentVerified, true)
}

func IsLoomexAgentVerifiedFromContext(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(ctxkey.LoomexAgentVerified).(bool)
	return v
}

// AnnotateLoomexAgentUserAgent enriches the stored UsageLog.UserAgent with a verified Loomex Agent
// source tag and applied discount (never mutates upstream HTTP headers).
func AnnotateLoomexAgentUserAgent(rawUA string, verified bool, appliedDiscount float64) string {
	trimmed := strings.TrimSpace(rawUA)
	if !verified {
		return trimmed
	}
	tag := "Loomex-Agent/verified"
	if appliedDiscount > 0 && appliedDiscount < 1.0 && !math.IsNaN(appliedDiscount) && !math.IsInf(appliedDiscount, 0) {
		tag = "Loomex-Agent/discount=" + strconv.FormatFloat(appliedDiscount, 'f', -1, 64)
	}
	if strings.HasPrefix(trimmed, "Loomex-Agent/") {
		return trimmed
	}
	var out string
	if trimmed == "" {
		out = tag
	} else {
		out = tag + " (" + trimmed + ")"
	}
	if len(out) > 512 {
		out = out[:512]
	}
	return out
}

// ParseLoomexAgentUsageMeta extracts structured client source ("loomex_agent" | "api_key") and
// applied Loomex Agent discount multiplier (e.g. 0.8) from a UsageLog, supporting both annotated
// new rows and legacy rows created via Loomex Agent managed keys.
func ParseLoomexAgentUsageMeta(
	userAgent *string,
	apiKeyName string,
	billingType int8,
	rateMultiplier float64,
	groupRateMultiplier *float64,
) (string, *float64) {
	ua := ""
	if userAgent != nil {
		ua = strings.TrimSpace(*userAgent)
	}
	keyName := strings.TrimSpace(apiKeyName)
	keyLower := strings.ToLower(keyName)
	uaLower := strings.ToLower(ua)

	isAgent := strings.Contains(uaLower, "loomex-agent") ||
		strings.HasPrefix(keyLower, "loomex agent") ||
		strings.HasPrefix(keyLower, "desktop agent")

	if !isAgent {
		return "api_key", nil
	}

	// 1. Prefer exact discount annotated by verified middleware during billing.
	const prefix = "loomex-agent/discount="
	if idx := strings.Index(uaLower, prefix); idx >= 0 {
		rest := ua[idx+len(prefix):]
		end := strings.IndexAny(rest, " ();\t\r\n")
		token := rest
		if end >= 0 {
			token = rest[:end]
		}
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(token), 64); err == nil &&
			parsed > 0 && parsed < 1.0 && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) {
			d := math.Round(parsed*10000) / 10000
			return "loomex_agent", &d
		}
	}

	// 2. Legacy balance row fallback: compare effective rate_multiplier against group rate_multiplier.
	if billingType == BillingTypeBalance && groupRateMultiplier != nil && *groupRateMultiplier > 0 && rateMultiplier > 0 {
		ratio := rateMultiplier / *groupRateMultiplier
		if ratio >= 0.45 && ratio <= 0.995 {
			d := math.Round(ratio*100) / 100
			if d > 0 && d < 1.0 {
				return "loomex_agent", &d
			}
		}
	}

	return "loomex_agent", nil
}

func DefaultLoomexAgentSettings() LoomexAgentSettings {
	return LoomexAgentSettings{
		DiscountEnabled:    defaultLoomexAgentDiscountEnabled,
		DiscountMultiplier: defaultLoomexAgentDiscountMultiplier,
		MaxDevicesPerUser:  defaultLoomexAgentMaxDevicesPerUser,
		OnlineTTLSeconds:   defaultLoomexAgentOnlineTTLSeconds,
	}
}

func (s *LoomexAgentService) GetSettings(ctx context.Context) LoomexAgentSettings {
	if s == nil {
		return DefaultLoomexAgentSettings()
	}
	s.settingsMu.RLock()
	if s.cachedSettings != nil && time.Since(s.cachedSettingsAt) < loomexAgentSettingsCacheTTL {
		out := *s.cachedSettings
		s.settingsMu.RUnlock()
		return out
	}
	s.settingsMu.RUnlock()

	cfg := DefaultLoomexAgentSettings()
	if s.settingRepo != nil {
		raw, err := s.settingRepo.GetMultiple(ctx, []string{
			SettingKeyLoomexAgentDiscountEnabled,
			SettingKeyLoomexAgentDiscountMultiplier,
			SettingKeyLoomexAgentMaxDevicesPerUser,
			SettingKeyLoomexAgentOnlineTTLSeconds,
		})
		if err == nil {
			if v, ok := raw[SettingKeyLoomexAgentDiscountEnabled]; ok && strings.TrimSpace(v) != "" {
				cfg.DiscountEnabled = strings.EqualFold(strings.TrimSpace(v), "true") || strings.TrimSpace(v) == "1"
			}
			if v, ok := raw[SettingKeyLoomexAgentDiscountMultiplier]; ok && strings.TrimSpace(v) != "" {
				if parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && parsed >= 0.1 && parsed <= 1.0 {
					cfg.DiscountMultiplier = parsed
				}
			}
			if v, ok := raw[SettingKeyLoomexAgentMaxDevicesPerUser]; ok && strings.TrimSpace(v) != "" {
				if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && parsed >= 1 && parsed <= 50 {
					cfg.MaxDevicesPerUser = parsed
				}
			}
			if v, ok := raw[SettingKeyLoomexAgentOnlineTTLSeconds]; ok && strings.TrimSpace(v) != "" {
				if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && parsed >= 30 && parsed <= 600 {
					cfg.OnlineTTLSeconds = parsed
				}
			}
		}
	}

	s.settingsMu.Lock()
	cfgCopy := cfg
	s.cachedSettings = &cfgCopy
	s.cachedSettingsAt = time.Now()
	s.settingsMu.Unlock()
	return cfg
}

func (s *LoomexAgentService) UpdateSettings(ctx context.Context, next LoomexAgentSettings) (LoomexAgentSettings, error) {
	if next.DiscountMultiplier < 0.1 || next.DiscountMultiplier > 1.0 || math.IsNaN(next.DiscountMultiplier) || math.IsInf(next.DiscountMultiplier, 0) {
		return LoomexAgentSettings{}, fmt.Errorf("%w: discount_multiplier must be between 0.1 and 1.0", ErrLoomexAgentInvalidSettings)
	}
	if next.MaxDevicesPerUser < 1 || next.MaxDevicesPerUser > 50 {
		return LoomexAgentSettings{}, fmt.Errorf("%w: max_devices_per_user must be between 1 and 50", ErrLoomexAgentInvalidSettings)
	}
	if next.OnlineTTLSeconds < 30 || next.OnlineTTLSeconds > 600 {
		return LoomexAgentSettings{}, fmt.Errorf("%w: online_ttl_seconds must be between 30 and 600", ErrLoomexAgentInvalidSettings)
	}
	next.DiscountMultiplier = math.Round(next.DiscountMultiplier*1000) / 1000
	if s.settingRepo != nil {
		err := s.settingRepo.SetMultiple(ctx, map[string]string{
			SettingKeyLoomexAgentDiscountEnabled:    strconv.FormatBool(next.DiscountEnabled),
			SettingKeyLoomexAgentDiscountMultiplier: strconv.FormatFloat(next.DiscountMultiplier, 'f', -1, 64),
			SettingKeyLoomexAgentMaxDevicesPerUser:  strconv.Itoa(next.MaxDevicesPerUser),
			SettingKeyLoomexAgentOnlineTTLSeconds:   strconv.Itoa(next.OnlineTTLSeconds),
		})
		if err != nil {
			return LoomexAgentSettings{}, err
		}
	}
	s.settingsMu.Lock()
	cfgCopy := next
	s.cachedSettings = &cfgCopy
	s.cachedSettingsAt = time.Now()
	s.settingsMu.Unlock()
	return next, nil
}

func (s *LoomexAgentService) RegisterSession(ctx context.Context, userID int64, req LoomexAgentRegisterRequest, clientIP string) (*LoomexAgentRegisterResponse, error) {
	if userID <= 0 {
		return nil, ErrLoomexAgentSessionInvalid
	}
	deviceID := strings.TrimSpace(req.DeviceID)
	if len(deviceID) < 6 || len(deviceID) > 128 {
		return nil, fmt.Errorf("device_id must be 6-128 characters")
	}
	deviceName := strings.TrimSpace(req.DeviceName)
	if len(deviceName) > 120 {
		deviceName = deviceName[:120]
	}
	osName := strings.TrimSpace(req.OS)
	if len(osName) > 32 {
		osName = osName[:32]
	}
	arch := strings.TrimSpace(req.Arch)
	if len(arch) > 32 {
		arch = arch[:32]
	}
	appVersion := strings.TrimSpace(req.AppVersion)
	if len(appVersion) > 32 {
		appVersion = appVersion[:32]
	}
	if deviceName == "" {
		if osName != "" {
			deviceName = fmt.Sprintf("Loomex Agent (%s)", osName)
		} else {
			deviceName = "Loomex Agent"
		}
	}

	tokenRaw, err := randomHexBytes(24)
	if err != nil {
		return nil, err
	}
	secretRaw, err := randomHexBytes(32)
	if err != nil {
		return nil, err
	}
	token := "ag_" + tokenRaw

	now := time.Now().UTC()
	settings := s.GetSettings(ctx)

	if s.repo != nil {
		_ = s.repo.UpsertDevice(ctx, &AgentDevice{
			UserID:     userID,
			DeviceID:   deviceID,
			DeviceName: deviceName,
			OS:         osName,
			Arch:       arch,
			AppVersion: appVersion,
			LastIP:     clientIP,
			LastSeenAt: now,
		})
	}

	rec := &loomexAgentSessionRecord{
		Token:           token,
		UserID:          userID,
		DeviceID:        deviceID,
		DeviceName:      deviceName,
		OS:              osName,
		Arch:            arch,
		AppVersion:      appVersion,
		SigningSecret:   secretRaw,
		IP:              clientIP,
		CreatedAt:       now.Unix(),
		LastHeartbeatAt: now.Unix(),
		LastDBTouchAt:   now.Unix(),
	}

	if err := s.storeSession(ctx, rec, settings); err != nil {
		return nil, err
	}
	s.markOnline(ctx, rec, settings)

	return &LoomexAgentRegisterResponse{
		SessionToken:       token,
		SigningSecret:      secretRaw,
		ExpiresIn:          int(loomexAgentSessionTTL.Seconds()),
		HeartbeatInterval:  loomexAgentHeartbeatIntervalSeconds,
		DiscountEnabled:    settings.DiscountEnabled,
		DiscountMultiplier: settings.DiscountMultiplier,
	}, nil
}

func (s *LoomexAgentService) Heartbeat(ctx context.Context, userID int64, req LoomexAgentHeartbeatRequest, clientIP string) (*LoomexAgentHeartbeatResponse, error) {
	token := strings.TrimSpace(req.SessionToken)
	if token == "" {
		return nil, ErrLoomexAgentSessionInvalid
	}
	rec, err := s.loadSession(ctx, token)
	if err != nil || rec == nil || rec.UserID != userID {
		return nil, ErrLoomexAgentSessionInvalid
	}
	now := time.Now().UTC()
	rec.LastHeartbeatAt = now.Unix()
	if v := strings.TrimSpace(req.AppVersion); v != "" {
		rec.AppVersion = v
	}
	if clientIP != "" {
		rec.IP = clientIP
	}
	settings := s.GetSettings(ctx)
	if now.Unix()-rec.LastDBTouchAt >= 120 {
		rec.LastDBTouchAt = now.Unix()
		if s.repo != nil {
			_ = s.repo.TouchDeviceSeen(ctx, userID, rec.DeviceID, rec.AppVersion, rec.IP, now)
		}
	}
	if err := s.saveSessionRecord(ctx, rec); err != nil {
		return nil, err
	}
	s.markOnline(ctx, rec, settings)

	return &LoomexAgentHeartbeatResponse{
		OK:                 true,
		ExpiresIn:          int(loomexAgentSessionTTL.Seconds()),
		HeartbeatInterval:  loomexAgentHeartbeatIntervalSeconds,
		DiscountEnabled:    settings.DiscountEnabled,
		DiscountMultiplier: settings.DiscountMultiplier,
	}, nil
}

func (s *LoomexAgentService) Offline(ctx context.Context, userID int64, sessionToken string) error {
	token := strings.TrimSpace(sessionToken)
	if token == "" {
		return nil
	}
	rec, err := s.loadSession(ctx, token)
	if err != nil || rec == nil || rec.UserID != userID {
		return nil
	}
	s.deleteSession(ctx, rec)
	return nil
}

func (s *LoomexAgentService) ListUserDevices(ctx context.Context, userID int64) ([]AgentDevice, error) {
	if s.repo == nil {
		return []AgentDevice{}, nil
	}
	devices, err := s.repo.ListUserDevices(ctx, userID)
	if err != nil {
		return nil, err
	}
	onlineSet := s.onlineDeviceKeySet(ctx)
	for i := range devices {
		key := fmt.Sprintf("%d:%s", devices[i].UserID, devices[i].DeviceID)
		devices[i].Online = onlineSet[key]
	}
	return devices, nil
}

func (s *LoomexAgentService) RenameUserDevice(ctx context.Context, userID int64, deviceID, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 120 {
		return fmt.Errorf("device_name must be 1-120 characters")
	}
	if s.repo == nil {
		return nil
	}
	return s.repo.RenameUserDevice(ctx, userID, strings.TrimSpace(deviceID), name)
}

func (s *LoomexAgentService) DeleteUserDevice(ctx context.Context, userID int64, deviceID string) error {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return ErrLoomexAgentDeviceNotFound
	}
	s.removeOnlineKey(ctx, fmt.Sprintf("%d:%s", userID, deviceID))
	if s.repo == nil {
		return nil
	}
	return s.repo.DeleteUserDevice(ctx, userID, deviceID)
}

// VerifyGatewayDiscount verifies an anti-cheat signed Loomex Agent request against the authenticated API key user.
// Returns (discountMultiplier, deviceID, verified). When verified && discountEnabled && multiplier < 1.0,
// callers attach the discount multiplier to the request context for balance pay-as-you-go billing.
func (s *LoomexAgentService) VerifyGatewayDiscount(ctx context.Context, expectedUserID int64, apiKeyRaw string, sig LoomexAgentSignatureInput) (float64, string, bool) {
	if s == nil || expectedUserID <= 0 || strings.TrimSpace(apiKeyRaw) == "" {
		return 1.0, "", false
	}
	credHash := sha256HexString(apiKeyRaw)
	rec, ok := s.verifySignature(ctx, expectedUserID, credHash, sig)
	if !ok {
		return 1.0, "", false
	}
	settings := s.GetSettings(ctx)
	if !settings.DiscountEnabled || settings.DiscountMultiplier <= 0 || settings.DiscountMultiplier >= 1.0 {
		return 1.0, rec.DeviceID, false
	}
	return settings.DiscountMultiplier, rec.DeviceID, true
}

// VerifyUserSignedRequest verifies a signed Loomex Agent request for user-panel endpoints (e.g., captcha-free check-in).
func (s *LoomexAgentService) VerifyUserSignedRequest(ctx context.Context, userID int64, sig LoomexAgentSignatureInput) bool {
	if s == nil || userID <= 0 {
		return false
	}
	credHash := fmt.Sprintf("user:%d", userID)
	_, ok := s.verifySignature(ctx, userID, credHash, sig)
	return ok
}

func ComputeLoomexAgentSignature(signingSecret, method, path, ts, nonce, credentialHash, bodySHA256 string) string {
	canonical := strings.Join([]string{
		strings.ToUpper(strings.TrimSpace(method)),
		path,
		strings.TrimSpace(ts),
		strings.TrimSpace(nonce),
		credentialHash,
		strings.ToLower(strings.TrimSpace(bodySHA256)),
	}, "\n")
	mac := hmac.New(sha256.New, []byte(signingSecret))
	mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *LoomexAgentService) verifySignature(ctx context.Context, expectedUserID int64, credentialHash string, sig LoomexAgentSignatureInput) (*loomexAgentSessionRecord, bool) {
	token := strings.TrimSpace(sig.Token)
	tsStr := strings.TrimSpace(sig.Timestamp)
	nonce := strings.TrimSpace(sig.Nonce)
	providedSig := strings.ToLower(strings.TrimSpace(sig.Signature))
	if token == "" || tsStr == "" || len(nonce) < 8 || len(nonce) > 64 || len(providedSig) != 64 {
		return nil, false
	}
	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return nil, false
	}
	now := time.Now().Unix()
	if absInt64(now-ts) > loomexAgentMaxClockSkewSeconds {
		return nil, false
	}
	rec, err := s.loadSession(ctx, token)
	if err != nil || rec == nil || rec.UserID != expectedUserID || rec.SigningSecret == "" {
		return nil, false
	}
	settings := s.GetSettings(ctx)
	// Require active heartbeat within onlineTTL + 30s grace window.
	if now-rec.LastHeartbeatAt > int64(settings.OnlineTTLSeconds+30) {
		return nil, false
	}

	expectedSig := ComputeLoomexAgentSignature(
		rec.SigningSecret,
		sig.Method,
		sig.Path,
		tsStr,
		nonce,
		credentialHash,
		sig.BodySHA256,
	)
	if !hmac.Equal([]byte(providedSig), []byte(expectedSig)) {
		return nil, false
	}
	// Anti-replay: consume nonce once.
	if !s.consumeNonce(ctx, token, nonce) {
		return nil, false
	}
	return rec, true
}

func (s *LoomexAgentService) GetOnlineStats(ctx context.Context) (*LoomexAgentOnlineStats, error) {
	settings := s.GetSettings(ctx)
	cutoff := time.Now().UTC().Add(-time.Duration(settings.OnlineTTLSeconds) * time.Second)
	devices := s.listOnlineDevices(ctx, cutoff)

	userIDSet := make(map[int64]struct{})
	userIDs := make([]int64, 0, len(devices))
	for _, d := range devices {
		if _, exists := userIDSet[d.UserID]; !exists {
			userIDSet[d.UserID] = struct{}{}
			userIDs = append(userIDs, d.UserID)
		}
	}
	emailMap := map[int64]string{}
	if s.repo != nil && len(userIDs) > 0 {
		if m, err := s.repo.LookupUserEmails(ctx, userIDs); err == nil {
			emailMap = m
		}
	}

	platformBreakdown := make(map[string]int)
	versionBreakdown := make(map[string]int)
	for i := range devices {
		if email := emailMap[devices[i].UserID]; email != "" {
			devices[i].UserEmail = email
		}
		osKey := strings.TrimSpace(devices[i].OS)
		if osKey == "" {
			osKey = "unknown"
		}
		platformBreakdown[osKey]++
		verKey := strings.TrimSpace(devices[i].AppVersion)
		if verKey == "" {
			verKey = "unknown"
		}
		versionBreakdown[verKey]++
	}

	sort.Slice(devices, func(i, j int) bool {
		return devices[i].LastSeenAt.After(devices[j].LastSeenAt)
	})

	return &LoomexAgentOnlineStats{
		OnlineUsers:       len(userIDSet),
		OnlineDevices:     len(devices),
		PlatformBreakdown: platformBreakdown,
		VersionBreakdown:  versionBreakdown,
		Devices:           devices,
		Settings:          settings,
	}, nil
}

// ── Storage helpers (Redis + in-memory fallback) ──

func (s *LoomexAgentService) storeSession(ctx context.Context, rec *loomexAgentSessionRecord, settings LoomexAgentSettings) error {
	if err := s.saveSessionRecord(ctx, rec); err != nil {
		return err
	}
	if s.redis != nil {
		userKey := fmt.Sprintf("%s%d", redisKeyLoomexAgentUserSessionPrefix, rec.UserID)
		_ = s.redis.ZAdd(ctx, userKey, redis.Z{Score: float64(rec.CreatedAt), Member: rec.Token}).Err()
		_ = s.redis.Expire(ctx, userKey, loomexAgentSessionTTL*2).Err()
		// Enforce max concurrent active sessions per user.
		tokens, err := s.redis.ZRange(ctx, userKey, 0, -1).Result()
		if err == nil && len(tokens) > settings.MaxDevicesPerUser {
			excess := len(tokens) - settings.MaxDevicesPerUser
			for i := 0; i < excess; i++ {
				oldTok := tokens[i]
				_ = s.redis.ZRem(ctx, userKey, oldTok).Err()
				_ = s.redis.Del(ctx, redisKeyLoomexAgentSessionPrefix+oldTok).Err()
			}
		}
		return nil
	}

	s.memMu.Lock()
	defer s.memMu.Unlock()
	list := append(s.memUserTokens[rec.UserID], rec.Token)
	if len(list) > settings.MaxDevicesPerUser {
		excess := len(list) - settings.MaxDevicesPerUser
		for i := 0; i < excess; i++ {
			delete(s.memSessions, list[i])
		}
		list = list[excess:]
	}
	s.memUserTokens[rec.UserID] = list
	return nil
}

func (s *LoomexAgentService) saveSessionRecord(ctx context.Context, rec *loomexAgentSessionRecord) error {
	if s.redis != nil {
		raw, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		return s.redis.Set(ctx, redisKeyLoomexAgentSessionPrefix+rec.Token, raw, loomexAgentSessionTTL).Err()
	}
	s.memMu.Lock()
	defer s.memMu.Unlock()
	copied := *rec
	s.memSessions[rec.Token] = &copied
	return nil
}

func (s *LoomexAgentService) loadSession(ctx context.Context, token string) (*loomexAgentSessionRecord, error) {
	if s.redis != nil {
		raw, err := s.redis.Get(ctx, redisKeyLoomexAgentSessionPrefix+token).Bytes()
		if err != nil {
			if errors.Is(err, redis.Nil) {
				return nil, ErrLoomexAgentSessionInvalid
			}
			return nil, err
		}
		var rec loomexAgentSessionRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			return nil, err
		}
		return &rec, nil
	}
	s.memMu.Lock()
	defer s.memMu.Unlock()
	rec, ok := s.memSessions[token]
	if !ok {
		return nil, ErrLoomexAgentSessionInvalid
	}
	copied := *rec
	return &copied, nil
}

func (s *LoomexAgentService) deleteSession(ctx context.Context, rec *loomexAgentSessionRecord) {
	onlineKey := fmt.Sprintf("%d:%s", rec.UserID, rec.DeviceID)
	if s.redis != nil {
		_ = s.redis.Del(ctx, redisKeyLoomexAgentSessionPrefix+rec.Token).Err()
		_ = s.redis.ZRem(ctx, fmt.Sprintf("%s%d", redisKeyLoomexAgentUserSessionPrefix, rec.UserID), rec.Token).Err()
		_ = s.redis.ZRem(ctx, redisKeyLoomexAgentOnlineZSet, onlineKey).Err()
		_ = s.redis.Del(ctx, redisKeyLoomexAgentOnlineInfoPrefix+onlineKey).Err()
		return
	}
	s.memMu.Lock()
	defer s.memMu.Unlock()
	delete(s.memSessions, rec.Token)
	delete(s.memOnline, onlineKey)
}

func (s *LoomexAgentService) markOnline(ctx context.Context, rec *loomexAgentSessionRecord, settings LoomexAgentSettings) {
	onlineKey := fmt.Sprintf("%d:%s", rec.UserID, rec.DeviceID)
	now := time.Unix(rec.LastHeartbeatAt, 0).UTC()
	info := LoomexAgentOnlineDevice{
		UserID:     rec.UserID,
		DeviceID:   rec.DeviceID,
		DeviceName: rec.DeviceName,
		OS:         rec.OS,
		Arch:       rec.Arch,
		AppVersion: rec.AppVersion,
		IP:         rec.IP,
		LastSeenAt: now,
	}
	if s.redis != nil {
		_ = s.redis.ZAdd(ctx, redisKeyLoomexAgentOnlineZSet, redis.Z{
			Score:  float64(rec.LastHeartbeatAt),
			Member: onlineKey,
		}).Err()
		if raw, err := json.Marshal(info); err == nil {
			ttl := time.Duration(settings.OnlineTTLSeconds+60) * time.Second
			_ = s.redis.Set(ctx, redisKeyLoomexAgentOnlineInfoPrefix+onlineKey, raw, ttl).Err()
		}
		return
	}
	s.memMu.Lock()
	defer s.memMu.Unlock()
	s.memOnline[onlineKey] = &info
}

func (s *LoomexAgentService) removeOnlineKey(ctx context.Context, onlineKey string) {
	if s.redis != nil {
		_ = s.redis.ZRem(ctx, redisKeyLoomexAgentOnlineZSet, onlineKey).Err()
		_ = s.redis.Del(ctx, redisKeyLoomexAgentOnlineInfoPrefix+onlineKey).Err()
		return
	}
	s.memMu.Lock()
	defer s.memMu.Unlock()
	delete(s.memOnline, onlineKey)
}

func (s *LoomexAgentService) onlineDeviceKeySet(ctx context.Context) map[string]bool {
	settings := s.GetSettings(ctx)
	cutoff := time.Now().UTC().Add(-time.Duration(settings.OnlineTTLSeconds) * time.Second)
	devices := s.listOnlineDevices(ctx, cutoff)
	out := make(map[string]bool, len(devices))
	for _, d := range devices {
		out[fmt.Sprintf("%d:%s", d.UserID, d.DeviceID)] = true
	}
	return out
}

func (s *LoomexAgentService) listOnlineDevices(ctx context.Context, cutoff time.Time) []LoomexAgentOnlineDevice {
	if s.redis != nil {
		cutoffScore := fmt.Sprintf("%d", cutoff.Unix())
		_ = s.redis.ZRemRangeByScore(ctx, redisKeyLoomexAgentOnlineZSet, "-inf", cutoffScore).Err()
		members, err := s.redis.ZRangeByScore(ctx, redisKeyLoomexAgentOnlineZSet, &redis.ZRangeBy{
			Min: cutoffScore,
			Max: "+inf",
		}).Result()
		if err != nil || len(members) == 0 {
			return []LoomexAgentOnlineDevice{}
		}
		keys := make([]string, len(members))
		for i, m := range members {
			keys[i] = redisKeyLoomexAgentOnlineInfoPrefix + m
		}
		vals, err := s.redis.MGet(ctx, keys...).Result()
		if err != nil {
			return []LoomexAgentOnlineDevice{}
		}
		devices := make([]LoomexAgentOnlineDevice, 0, len(vals))
		for _, v := range vals {
			str, ok := v.(string)
			if !ok || str == "" {
				continue
			}
			var info LoomexAgentOnlineDevice
			if err := json.Unmarshal([]byte(str), &info); err == nil {
				if !info.LastSeenAt.Before(cutoff) {
					devices = append(devices, info)
				}
			}
		}
		return devices
	}
	s.memMu.Lock()
	defer s.memMu.Unlock()
	devices := make([]LoomexAgentOnlineDevice, 0, len(s.memOnline))
	for k, v := range s.memOnline {
		if v.LastSeenAt.Before(cutoff) {
			delete(s.memOnline, k)
			continue
		}
		devices = append(devices, *v)
	}
	return devices
}

func (s *LoomexAgentService) consumeNonce(ctx context.Context, token, nonce string) bool {
	key := fmt.Sprintf("%s%s:%s", redisKeyLoomexAgentNoncePrefix, token, nonce)
	if s.redis != nil {
		ok, err := s.redis.SetNX(ctx, key, "1", loomexAgentNonceTTL).Result()
		if err != nil {
			return false
		}
		return ok
	}
	s.memMu.Lock()
	defer s.memMu.Unlock()
	now := time.Now()
	for k, exp := range s.memNonces {
		if exp.Before(now) {
			delete(s.memNonces, k)
		}
	}
	if exp, exists := s.memNonces[key]; exists && exp.After(now) {
		return false
	}
	s.memNonces[key] = now.Add(loomexAgentNonceTTL)
	return true
}

func randomHexBytes(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func sha256HexString(input string) string {
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:])
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
