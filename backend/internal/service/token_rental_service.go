package service

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"github.com/tiktoken-go/tokenizer"
	"go.uber.org/zap"
)

// RentalDispatchFrame 下发给在线卖方 Agent 的任务控制帧。
type RentalDispatchFrame struct {
	Type              string `json:"type"` // task.dispatch | task.cancel | ping
	DispatchID        string `json:"dispatch_id,omitempty"`
	LocalAccountID    string `json:"local_account_id,omitempty"`
	Model             string `json:"model,omitempty"`
	PayloadGzipBase64 string `json:"payload_gzip_b64,omitempty"`
	FirstByteTimeout  int    `json:"first_byte_timeout_ms,omitempty"`
	Timestamp         int64  `json:"ts,omitempty"`
}

// RentalChunkEvent Agent 回传的单帧流式数据或终止事件。
type RentalChunkEvent struct {
	Type             string // chunk | done | error
	Data             []byte
	ClaimedIn        int
	ClaimedOut       int
	ClaimedReasoning int
	ClaimedCached    int
	StatusCode       int
	ErrMessage       string
}

type rentalNodeSession struct {
	sessionID  string
	userID     int64
	deviceID   string
	appVersion string
	lastIP     string
	connected  time.Time
	lastSeen   time.Time
	draining   bool
	rttMS      int
	outbound   chan RentalDispatchFrame
	accounts   map[int64]*rentalLiveAccountState // rental_account_id -> live state
}

type rentalLiveAccountState struct {
	account        RentalAccount
	selfBusy       bool
	activeInflight int
	emaTTFTMS      int
	recentTotal    int
	recentSuccess  int
	lastUsedAt     time.Time
	// protectedUntil 当无辜卖家节点被买方 cyber_policy 波及后进入短暂保护性冷却，
	// 期间暂停派单但不降健康分、不惩罚卖家，避免上游连续风控伤害卖家个人账号。
	protectedUntil time.Time
}

type rentalInflightTask struct {
	dispatchID      string
	rentalAccountID int64
	sellerUserID    int64
	deviceKey       string
	ackCh           chan struct{}
	eventCh         chan RentalChunkEvent
	acked           atomic.Bool
	closed          atomic.Bool
	mu              sync.Mutex
}

func (t *rentalInflightTask) markAck() {
	if t.acked.CompareAndSwap(false, true) {
		close(t.ackCh)
	}
}

func (t *rentalInflightTask) pushEvent(ev RentalChunkEvent) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed.Load() {
		return false
	}
	select {
	case t.eventCh <- ev:
		return true
	default:
		// 慢消费者防护：短暂等待
		select {
		case t.eventCh <- ev:
			return true
		case <-time.After(3 * time.Second):
			return false
		}
	}
}

func (t *rentalInflightTask) closeEvents() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed.CompareAndSwap(false, true) {
		close(t.eventCh)
	}
}

const (
	rentalStickyNodeTTL        = 30 * time.Minute
	rentalStickyNodeMaxEntries = 4096
)

type rentalStickyBinding struct {
	rentalAccountID int64
	expiresAt       time.Time
}

// TokenRentalService 统一管理社区 Token 出租的在线节点调度、反向隧道转发、
// 服务端独立 Tokenizer 核算、冻结账本结算与暗桩降智体检。
type TokenRentalService struct {
	repo        TokenRentalRepository
	settingRepo SettingRepository

	mu             sync.RWMutex
	sessions       map[string]*rentalNodeSession // deviceKey(userID:deviceID) -> active session
	accountToKey   map[int64]string              // rental_account_id -> deviceKey
	inflight       map[string]*rentalInflightTask
	cachedSettings *TokenRentalSettings
	settingsExpiry time.Time

	imageAuditMu    sync.RWMutex
	imageAuditCache map[string]time.Time // buyerID|model|sha256 -> expiresAt（仅缓存已安全放行的图片）

	stickyMu    sync.RWMutex
	stickyNodes map[string]rentalStickyBinding // buyerID|model|cacheKeyUUID -> rentalAccountID（提升跨轮次 Prompt Cache 命中率）

	codecOnce sync.Once
	codec     tokenizer.Codec

	bgOnce sync.Once
}

func NewTokenRentalService(repo TokenRentalRepository, settingRepo SettingRepository) *TokenRentalService {
	return &TokenRentalService{
		repo:            repo,
		settingRepo:     settingRepo,
		sessions:        make(map[string]*rentalNodeSession),
		accountToKey:    make(map[int64]string),
		inflight:        make(map[string]*rentalInflightTask),
		imageAuditCache: make(map[string]time.Time),
		stickyNodes:     make(map[string]rentalStickyBinding),
	}
}

func rentalDeviceKey(userID int64, deviceID string) string {
	return fmt.Sprintf("%d:%s", userID, strings.TrimSpace(deviceID))
}

func (s *TokenRentalService) getTokenizer() tokenizer.Codec {
	s.codecOnce.Do(func() {
		if c, err := tokenizer.Get(tokenizer.O200kBase); err == nil {
			s.codec = c
			return
		}
		if c, err := tokenizer.Get(tokenizer.Cl100kBase); err == nil {
			s.codec = c
		}
	})
	return s.codec
}

func (s *TokenRentalService) countTokensServerSide(text string) int {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	if codec := s.getTokenizer(); codec != nil {
		if ids, _, err := codec.Encode(text); err == nil {
			return len(ids)
		}
	}
	// 安全降级估算：约 3.2 字符 / token
	n := int(math.Ceil(float64(len([]rune(text))) / 3.2))
	if n < 1 {
		return 1
	}
	return n
}

// VerifyRentalTokenCounts 服务端独立核验 Token，防卖方篡改 usage 虚报输出或推理 Token 刷钱。
func (s *TokenRentalService) VerifyRentalTokenCounts(reqBody []byte, streamedVisibleText string, claimedIn, claimedOut, claimedReasoning int) (effIn, effOut, serverIn, serverOut int, inflated bool) {
	serverIn = s.countTokensServerSide(extractReadablePromptText(reqBody))
	if serverIn < 1 && len(reqBody) > 0 {
		serverIn = int(math.Ceil(float64(len(reqBody)) / 4.0))
	}
	serverOut = s.countTokensServerSide(streamedVisibleText)

	// 输入 Token：服务端完全掌握原始请求体，取 min(上游声明, 服务端核算*1.15)
	if claimedIn <= 0 {
		effIn = serverIn
	} else {
		maxIn := int(math.Ceil(float64(serverIn)*1.15)) + 32
		if claimedIn > maxIn {
			effIn = maxIn
		} else {
			effIn = claimedIn
		}
	}

	// 不可见推理 Token 封顶：严防魔改客户端虚造数万 reasoning tokens 骗钱
	maxReasoning := serverOut*4 + 256
	if serverOut == 0 {
		maxReasoning = 0
	}
	cappedReasoning := claimedReasoning
	if cappedReasoning > maxReasoning {
		cappedReasoning = maxReasoning
		inflated = true
	}

	maxAllowedOut := int(math.Ceil(float64(serverOut)*1.10)) + 24 + cappedReasoning
	if claimedOut <= 0 {
		effOut = serverOut
	} else if claimedOut > maxAllowedOut {
		effOut = maxAllowedOut
		if claimedOut > serverOut*2+200 {
			inflated = true
		}
	} else {
		effOut = claimedOut
	}
	return effIn, effOut, serverIn, serverOut, inflated
}

func extractReadablePromptText(reqBody []byte) string {
	var sb strings.Builder
	if inst := gjson.GetBytes(reqBody, "instructions").String(); inst != "" {
		sb.WriteString(inst)
		sb.WriteByte('\n')
	}
	if toolsVal := gjson.GetBytes(reqBody, "tools"); toolsVal.Exists() && toolsVal.Raw != "" && toolsVal.Raw != "[]" {
		sb.WriteString(toolsVal.Raw)
		sb.WriteByte('\n')
	}
	inputVal := gjson.GetBytes(reqBody, "input")
	if inputVal.Exists() {
		if inputVal.Type == gjson.String {
			sb.WriteString(inputVal.String())
		} else {
			sb.WriteString(inputVal.Raw)
		}
		sb.WriteByte('\n')
	}
	msgsVal := gjson.GetBytes(reqBody, "messages")
	if msgsVal.Exists() {
		sb.WriteString(msgsVal.Raw)
	}
	if sb.Len() == 0 {
		return string(reqBody)
	}
	return sb.String()
}

// StartBackgroundWorkers 启动 48h 冻结自动解冻协程与定时降智巡检协程。
func (s *TokenRentalService) StartBackgroundWorkers(ctx context.Context) {
	if s == nil || s.repo == nil {
		return
	}
	s.bgOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(5 * time.Minute)
			defer ticker.Stop()
			// 启动后先跑一轮，避免重启遗留到期冻结单
			s.runSettlementRound(ctx)
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					s.runSettlementRound(ctx)
				}
			}
		}()

		go func() {
			ticker := time.NewTicker(30 * time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					s.runScheduledQualityProbes(ctx)
				}
			}
		}()
	})
}

func (s *TokenRentalService) runSettlementRound(ctx context.Context) {
	if s == nil || s.repo == nil {
		return
	}
	count, total, err := s.repo.SettleDueFrozenEarnings(ctx, time.Now().UTC(), 200)
	if err != nil {
		logger.LegacyPrintf("service.token_rental", "settle due frozen earnings failed: %v", err)
		return
	}
	if count > 0 {
		logger.LegacyPrintf("service.token_rental", "settled %d due frozen rental ledgers, total=$%.6f", count, total)
	}
}

func (s *TokenRentalService) runScheduledQualityProbes(ctx context.Context) {
	if s == nil || s.repo == nil {
		return
	}
	settings := s.GetSettings(ctx)
	if !settings.Enabled {
		return
	}
	// 挑选在线且距离上次质检超过 6 小时的活跃账号做隐蔽暗桩体检
	var candidates []int64
	cutoff := time.Now().UTC().Add(-6 * time.Hour)
	s.mu.RLock()
	for _, sess := range s.sessions {
		if sess.draining {
			continue
		}
		for accID, st := range sess.accounts {
			if st.account.Status != RentalAccountStatusActive || st.selfBusy {
				continue
			}
			if st.account.LastQualityCheckAt == nil || st.account.LastQualityCheckAt.Before(cutoff) {
				candidates = append(candidates, accID)
			}
		}
	}
	s.mu.RUnlock()

	for _, accID := range candidates {
		probeCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		_, _ = s.RunQualityProbe(probeCtx, accID, "stealth_canary")
		cancel()
	}
}

// GetSettings 获取全局交易平台配置（带 30s 内存缓存，支持后台热更新）。
func (s *TokenRentalService) GetSettings(ctx context.Context) TokenRentalSettings {
	now := time.Now()
	s.mu.RLock()
	if s.cachedSettings != nil && now.Before(s.settingsExpiry) {
		cfg := *s.cachedSettings
		s.mu.RUnlock()
		return cfg
	}
	s.mu.RUnlock()

	cfg := TokenRentalSettings{
		Enabled:                  DefaultTokenRentalEnabled,
		PlatformFeeRate:          DefaultTokenRentalPlatformFeeRate,
		FreezeHours:              DefaultTokenRentalFreezeHours,
		DefaultGroupRate:         DefaultTokenRentalDefaultGroupRate,
		MaxBodyBytes:             DefaultTokenRentalMaxBodyBytes,
		MinAgentVersion:          "",
		AckTimeoutMS:             DefaultTokenRentalAckTimeoutMS,
		FirstByteTimeoutMS:       DefaultTokenRentalFirstByteTimeoutMS,
		MaxAccountsPerUser:       DefaultTokenRentalMaxAccountsPerUser,
		CyberGuardEnabled:        DefaultTokenRentalCyberGuardEnabled,
		CyberBuyerAutoBanHits:    DefaultTokenRentalCyberAutoBanHits,
		CyberHistoryLookbackDays: DefaultTokenRentalCyberHistoryLookbackDays,
		CyberSellerCooldownMins:  DefaultTokenRentalCyberSellerCooldownMins,
		CyberImagePolicy:         DefaultTokenRentalCyberImagePolicy,
		CyberImageAuditFeeUSD:    DefaultTokenRentalCyberImageAuditFeeUSD,
		CyberImageMaxCount:       DefaultTokenRentalCyberImageMaxCount,
		BlockSameIP:              DefaultTokenRentalBlockSameIP,
	}

	if s.settingRepo != nil {
		keys := []string{
			SettingKeyTokenRentalEnabled,
			SettingKeyTokenRentalPlatformFeeRate,
			SettingKeyTokenRentalFreezeHours,
			SettingKeyTokenRentalDefaultGroupRate,
			SettingKeyTokenRentalMaxBodyBytes,
			SettingKeyTokenRentalMinAgentVersion,
			SettingKeyTokenRentalAckTimeoutMS,
			SettingKeyTokenRentalFirstByteTimeoutMS,
			SettingKeyTokenRentalMaxAccountsPerUser,
			SettingKeyTokenRentalCyberGuardEnabled,
			SettingKeyTokenRentalCyberAutoBanHits,
			SettingKeyTokenRentalCyberHistoryLookbackDays,
			SettingKeyTokenRentalCyberSellerCooldownMins,
			SettingKeyTokenRentalCyberImagePolicy,
			SettingKeyTokenRentalCyberImageAuditFeeUSD,
			SettingKeyTokenRentalCyberImageMaxCount,
			SettingKeyTokenRentalVisionAuditBaseURL,
			SettingKeyTokenRentalVisionAuditModel,
			SettingKeyTokenRentalVisionAuditAPIKey,
			SettingKeyTokenRentalBlockSameIP,
		}
		if vals, err := s.settingRepo.GetMultiple(ctx, keys); err == nil {
			if raw, ok := vals[SettingKeyTokenRentalEnabled]; ok && raw != "" {
				cfg.Enabled = strings.EqualFold(raw, "true") || raw == "1"
			}
			if raw, ok := vals[SettingKeyTokenRentalPlatformFeeRate]; ok && raw != "" {
				if v, err := strconv.ParseFloat(raw, 64); err == nil && v >= 0.01 && v <= 0.60 {
					cfg.PlatformFeeRate = v
				}
			}
			if raw, ok := vals[SettingKeyTokenRentalFreezeHours]; ok && raw != "" {
				if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 168 {
					cfg.FreezeHours = v
				}
			}
			if raw, ok := vals[SettingKeyTokenRentalDefaultGroupRate]; ok && raw != "" {
				if v, err := strconv.ParseFloat(raw, 64); err == nil && v >= 0.05 && v <= 5.0 {
					cfg.DefaultGroupRate = v
				}
			}
			if raw, ok := vals[SettingKeyTokenRentalMaxBodyBytes]; ok && raw != "" {
				if v, err := strconv.Atoi(raw); err == nil && v >= 65536 && v <= 10485760 {
					cfg.MaxBodyBytes = v
				}
			}
			if raw, ok := vals[SettingKeyTokenRentalMinAgentVersion]; ok {
				cfg.MinAgentVersion = strings.TrimSpace(raw)
			}
			if raw, ok := vals[SettingKeyTokenRentalAckTimeoutMS]; ok && raw != "" {
				if v, err := strconv.Atoi(raw); err == nil && v >= 200 && v <= 15000 {
					cfg.AckTimeoutMS = v
				}
			}
			if raw, ok := vals[SettingKeyTokenRentalFirstByteTimeoutMS]; ok && raw != "" {
				if v, err := strconv.Atoi(raw); err == nil && v >= 1500 && v <= 120000 {
					cfg.FirstByteTimeoutMS = v
				}
			}
			if raw, ok := vals[SettingKeyTokenRentalMaxAccountsPerUser]; ok && raw != "" {
				if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 100 {
					cfg.MaxAccountsPerUser = v
				}
			}
			if raw, ok := vals[SettingKeyTokenRentalCyberGuardEnabled]; ok && raw != "" {
				cfg.CyberGuardEnabled = strings.EqualFold(raw, "true") || raw == "1"
			}
			if raw, ok := vals[SettingKeyTokenRentalCyberAutoBanHits]; ok && raw != "" {
				if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 20 {
					cfg.CyberBuyerAutoBanHits = v
				}
			}
			if raw, ok := vals[SettingKeyTokenRentalCyberHistoryLookbackDays]; ok && raw != "" {
				if v, err := strconv.Atoi(raw); err == nil && v >= 0 && v <= 365 {
					cfg.CyberHistoryLookbackDays = v
				}
			}
			if raw, ok := vals[SettingKeyTokenRentalCyberSellerCooldownMins]; ok && raw != "" {
				if v, err := strconv.Atoi(raw); err == nil && v >= 0 && v <= 240 {
					cfg.CyberSellerCooldownMins = v
				}
			}
			if raw, ok := vals[SettingKeyTokenRentalCyberImagePolicy]; ok && (raw == "vision_audit" || raw == "block") {
				cfg.CyberImagePolicy = raw
			}
			if raw, ok := vals[SettingKeyTokenRentalCyberImageAuditFeeUSD]; ok && raw != "" {
				if v, err := strconv.ParseFloat(raw, 64); err == nil && v >= 0 && v <= 1.0 {
					cfg.CyberImageAuditFeeUSD = v
				}
			}
			if raw, ok := vals[SettingKeyTokenRentalCyberImageMaxCount]; ok && raw != "" {
				if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 10 {
					cfg.CyberImageMaxCount = v
				}
			}
			if raw, ok := vals[SettingKeyTokenRentalVisionAuditBaseURL]; ok {
				cfg.VisionAuditBaseURL = strings.TrimSpace(raw)
			}
			if raw, ok := vals[SettingKeyTokenRentalVisionAuditModel]; ok {
				cfg.VisionAuditModel = strings.TrimSpace(raw)
			}
			if raw, ok := vals[SettingKeyTokenRentalVisionAuditAPIKey]; ok && strings.TrimSpace(raw) != "" {
				cfg.VisionAuditAPIKeySet = true
				// 后台接口脱敏展示，不回传明文 Key
				cfg.VisionAuditAPIKey = ""
			}
			if raw, ok := vals[SettingKeyTokenRentalBlockSameIP]; ok && raw != "" {
				cfg.BlockSameIP = strings.EqualFold(raw, "true") || raw == "1"
			}
		}
	}

	s.mu.Lock()
	copyCfg := cfg
	s.cachedSettings = &copyCfg
	s.settingsExpiry = now.Add(30 * time.Second)
	s.mu.Unlock()
	return cfg
}

func (s *TokenRentalService) UpdateSettings(ctx context.Context, in TokenRentalSettings) (*TokenRentalSettings, error) {
	if in.PlatformFeeRate < 0.01 || in.PlatformFeeRate > 0.60 {
		return nil, errors.New("platform_fee_rate must be between 0.01 (1%) and 0.60 (60%)")
	}
	if in.FreezeHours < 1 || in.FreezeHours > 168 {
		return nil, errors.New("freeze_hours must be between 1 and 168")
	}
	if in.DefaultGroupRate < 0.05 || in.DefaultGroupRate > 5.0 {
		return nil, errors.New("default_group_rate must be between 0.05 and 5.0")
	}
	if in.MaxBodyBytes < 65536 {
		in.MaxBodyBytes = DefaultTokenRentalMaxBodyBytes
	}
	if in.AckTimeoutMS < 200 {
		in.AckTimeoutMS = DefaultTokenRentalAckTimeoutMS
	}
	if in.FirstByteTimeoutMS < 1500 {
		in.FirstByteTimeoutMS = DefaultTokenRentalFirstByteTimeoutMS
	}
	if in.MaxAccountsPerUser < 1 {
		in.MaxAccountsPerUser = DefaultTokenRentalMaxAccountsPerUser
	}
	if in.CyberBuyerAutoBanHits < 1 {
		in.CyberBuyerAutoBanHits = DefaultTokenRentalCyberAutoBanHits
	}
	if in.CyberHistoryLookbackDays < 0 {
		in.CyberHistoryLookbackDays = 0
	}
	if in.CyberSellerCooldownMins < 0 {
		in.CyberSellerCooldownMins = 0
	}
	if in.CyberImagePolicy != "block" && in.CyberImagePolicy != "vision_audit" {
		in.CyberImagePolicy = DefaultTokenRentalCyberImagePolicy
	}
	if in.CyberImageAuditFeeUSD < 0 {
		in.CyberImageAuditFeeUSD = DefaultTokenRentalCyberImageAuditFeeUSD
	}
	if in.CyberImageAuditFeeUSD > 1.0 {
		return nil, errors.New("cyber_image_audit_fee_usd must be <= 1.0")
	}
	if in.CyberImageMaxCount < 1 {
		in.CyberImageMaxCount = DefaultTokenRentalCyberImageMaxCount
	}
	if in.CyberImageMaxCount > 10 {
		in.CyberImageMaxCount = 10
	}
	if s.settingRepo != nil {
		kv := map[string]string{
			SettingKeyTokenRentalEnabled:                  strconv.FormatBool(in.Enabled),
			SettingKeyTokenRentalPlatformFeeRate:          strconv.FormatFloat(in.PlatformFeeRate, 'f', 4, 64),
			SettingKeyTokenRentalFreezeHours:              strconv.Itoa(in.FreezeHours),
			SettingKeyTokenRentalDefaultGroupRate:         strconv.FormatFloat(in.DefaultGroupRate, 'f', 4, 64),
			SettingKeyTokenRentalMaxBodyBytes:             strconv.Itoa(in.MaxBodyBytes),
			SettingKeyTokenRentalMinAgentVersion:          strings.TrimSpace(in.MinAgentVersion),
			SettingKeyTokenRentalAckTimeoutMS:             strconv.Itoa(in.AckTimeoutMS),
			SettingKeyTokenRentalFirstByteTimeoutMS:       strconv.Itoa(in.FirstByteTimeoutMS),
			SettingKeyTokenRentalMaxAccountsPerUser:       strconv.Itoa(in.MaxAccountsPerUser),
			SettingKeyTokenRentalCyberGuardEnabled:        strconv.FormatBool(in.CyberGuardEnabled),
			SettingKeyTokenRentalCyberAutoBanHits:         strconv.Itoa(in.CyberBuyerAutoBanHits),
			SettingKeyTokenRentalCyberHistoryLookbackDays: strconv.Itoa(in.CyberHistoryLookbackDays),
			SettingKeyTokenRentalCyberSellerCooldownMins:  strconv.Itoa(in.CyberSellerCooldownMins),
			SettingKeyTokenRentalCyberImagePolicy:         in.CyberImagePolicy,
			SettingKeyTokenRentalCyberImageAuditFeeUSD:    strconv.FormatFloat(in.CyberImageAuditFeeUSD, 'f', 6, 64),
			SettingKeyTokenRentalCyberImageMaxCount:       strconv.Itoa(in.CyberImageMaxCount),
			SettingKeyTokenRentalVisionAuditBaseURL:       strings.TrimSpace(in.VisionAuditBaseURL),
			SettingKeyTokenRentalVisionAuditModel:         strings.TrimSpace(in.VisionAuditModel),
			SettingKeyTokenRentalBlockSameIP:              strconv.FormatBool(in.BlockSameIP),
		}
		// 仅当管理员显式填入新 API Key 时覆盖保存；留空则保留原密钥
		if trimmedKey := strings.TrimSpace(in.VisionAuditAPIKey); trimmedKey != "" {
			kv[SettingKeyTokenRentalVisionAuditAPIKey] = trimmedKey
			in.VisionAuditAPIKeySet = true
		} else {
			in.VisionAuditAPIKeySet = s.getRawVisionAuditAPIKey(ctx) != ""
		}
		in.VisionAuditAPIKey = ""
		err := s.settingRepo.SetMultiple(ctx, kv)
		if err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	copyCfg := in
	s.cachedSettings = &copyCfg
	s.settingsExpiry = time.Now().Add(30 * time.Second)
	s.mu.Unlock()
	return &in, nil
}

func (s *TokenRentalService) getRawVisionAuditAPIKey(ctx context.Context) string {
	if s == nil || s.settingRepo == nil {
		return ""
	}
	vals, err := s.settingRepo.GetMultiple(ctx, []string{SettingKeyTokenRentalVisionAuditAPIKey})
	if err != nil {
		return ""
	}
	return strings.TrimSpace(vals[SettingKeyTokenRentalVisionAuditAPIKey])
}

// EstimateAccountEffectiveQuota 计算单账号当前真实有效可出租额度（美元），防止卖方虚填超大上限。
func EstimateAccountEffectiveQuota(acc RentalAccount, online, selfBusy bool) float64 {
	if !online || selfBusy || acc.Status != RentalAccountStatusActive || acc.QualityStatus == RentalQualityFailed {
		return 0
	}
	if acc.Last5hRemainingPct != nil && *acc.Last5hRemainingPct < float64(acc.Reserve5hPct) {
		return 0
	}
	if acc.Last7dRemainingPct != nil && *acc.Last7dRemainingPct < float64(acc.Reserve7dPct) {
		return 0
	}

	// 按套餐类型折算窗口安全估值上限（防止填 $9999 撑爆市场总额度）
	baseWindowUSD := 15.0
	switch strings.ToLower(strings.TrimSpace(acc.PlanType)) {
	case "pro":
		baseWindowUSD = 60.0
	case "team", "business", "enterprise":
		baseWindowUSD = 25.0
	case "plus":
		baseWindowUSD = 15.0
	}
	windowFactor := 1.0
	if acc.Last5hRemainingPct != nil {
		usable5h := math.Max(0, *acc.Last5hRemainingPct-float64(acc.Reserve5hPct)) / 100.0
		if usable5h < windowFactor {
			windowFactor = usable5h
		}
	}
	if acc.Last7dRemainingPct != nil {
		usable7d := math.Max(0, *acc.Last7dRemainingPct-float64(acc.Reserve7dPct)) / 100.0
		if usable7d < windowFactor {
			windowFactor = usable7d
		}
	}
	effective := baseWindowUSD * windowFactor

	if acc.TotalQuotaCap > 0 {
		remTotal := math.Max(0, acc.TotalQuotaCap-acc.TotalQuotaUsed)
		if remTotal < effective {
			effective = remTotal
		}
	}
	if acc.DailyQuotaCap > 0 {
		dailyUsed := acc.DailyQuotaUsed
		// 内存快照跨 UTC 自然日后自动将日已用视为 0，防止前一天打满日额的节点次日 0 点后永久卡死
		if !acc.DailyQuotaResetAt.IsZero() {
			ry, rm, rd := acc.DailyQuotaResetAt.UTC().Date()
			ny, nm, nd := time.Now().UTC().Date()
			if ry != ny || rm != nm || rd != nd {
				dailyUsed = 0
			}
		}
		remDaily := math.Max(0, acc.DailyQuotaCap-dailyUsed)
		if remDaily < effective {
			effective = remDaily
		}
	}
	return QuantizeUsageBillingAmount(math.Max(0, effective))
}

func computeNodeHealthScore(rttMS, ttftMS, recentTotal, recentSuccess int, qualityStatus string) int {
	score := 80
	if rttMS > 0 {
		if rttMS <= 120 {
			score += 10
		} else if rttMS > 400 {
			score -= 15
		} else if rttMS > 250 {
			score -= 5
		}
	}
	if ttftMS > 0 {
		if ttftMS <= 1500 {
			score += 10
		} else if ttftMS > 5000 {
			score -= 20
		} else if ttftMS > 3000 {
			score -= 10
		}
	}
	if recentTotal >= 3 {
		rate := float64(recentSuccess) / float64(recentTotal)
		if rate < 0.80 {
			score -= 35
		} else if rate < 0.95 {
			score -= 15
		}
	}
	if qualityStatus == RentalQualityDegraded {
		score -= 25
	} else if qualityStatus == RentalQualityFailed {
		score = 0
	}
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	return score
}

// RegisterNodeConnection 注册一条在线卖方 Agent 的长连接隧道（供 SSE / WS 共用）。
func (s *TokenRentalService) RegisterNodeConnection(ctx context.Context, userID int64, deviceID, appVersion, lastIP string) (sessionID string, outbound <-chan RentalDispatchFrame, cleanup func(), err error) {
	if userID <= 0 || strings.TrimSpace(deviceID) == "" {
		return "", nil, nil, errors.New("invalid user_id or device_id")
	}
	devKey := rentalDeviceKey(userID, deviceID)
	sid := uuid.NewString()
	ch := make(chan RentalDispatchFrame, 32)

	// 预加载该卖家已挂牌账号到运行态
	dbAccounts, _ := s.repo.ListSellerRentalAccounts(ctx, userID)
	liveAccounts := make(map[int64]*rentalLiveAccountState)
	for _, a := range dbAccounts {
		if strings.TrimSpace(a.DeviceID) == strings.TrimSpace(deviceID) {
			accCopy := a
			liveAccounts[a.ID] = &rentalLiveAccountState{
				account:   accCopy,
				emaTTFTMS: 1200,
			}
		}
	}

	sess := &rentalNodeSession{
		sessionID:  sid,
		userID:     userID,
		deviceID:   strings.TrimSpace(deviceID),
		appVersion: strings.TrimSpace(appVersion),
		lastIP:     strings.TrimSpace(lastIP),
		connected:  time.Now(),
		lastSeen:   time.Now(),
		rttMS:      100,
		outbound:   ch,
		accounts:   liveAccounts,
	}

	s.mu.Lock()
	if old, exists := s.sessions[devKey]; exists {
		for accID := range old.accounts {
			delete(s.accountToKey, accID)
		}
	}
	s.sessions[devKey] = sess
	for accID := range liveAccounts {
		s.accountToKey[accID] = devKey
	}
	s.mu.Unlock()

	// 上线瞬间自动将卖家活跃账号对应的 1:1 镜像上游账号置为可调度
	s.syncSessionMirrorsAsync(liveAccounts, true)

	cleanup = func() {
		var offlineCopy map[int64]*rentalLiveAccountState
		s.mu.Lock()
		if cur, ok := s.sessions[devKey]; ok && cur.sessionID == sid {
			offlineCopy = make(map[int64]*rentalLiveAccountState, len(cur.accounts))
			for accID, st := range cur.accounts {
				cp := *st
				offlineCopy[accID] = &cp
				delete(s.accountToKey, accID)
			}
			delete(s.sessions, devKey)
		}
		s.mu.Unlock()
		if len(offlineCopy) > 0 {
			// 下线瞬间自动将 1:1 镜像上游账号置为不可调度，防止网关继续派单
			s.syncSessionMirrorsAsync(offlineCopy, false)
		}
	}
	return sid, ch, cleanup, nil
}

func (s *TokenRentalService) syncMirroredUpstreamAccount(ctx context.Context, acc *RentalAccount, online, selfBusy bool) {
	if s == nil || s.repo == nil || acc == nil || acc.ID <= 0 {
		return
	}
	settings := s.GetSettings(ctx)
	schedulable := EstimateAccountEffectiveQuota(*acc, online, selfBusy) > 0
	if uid, err := s.repo.SyncMirroredUpstreamAccount(ctx, acc, schedulable, settings.DefaultGroupRate); err == nil && uid > 0 {
		acc.UpstreamAccountID = &uid
	}
}

func (s *TokenRentalService) syncSessionMirrorsAsync(accounts map[int64]*rentalLiveAccountState, online bool) {
	if s == nil || s.repo == nil || len(accounts) == 0 {
		return
	}
	snapshot := make([]struct {
		acc      RentalAccount
		selfBusy bool
	}, 0, len(accounts))
	for _, st := range accounts {
		if st != nil {
			snapshot = append(snapshot, struct {
				acc      RentalAccount
				selfBusy bool
			}{acc: st.account, selfBusy: st.selfBusy})
		}
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for i := range snapshot {
			s.syncMirroredUpstreamAccount(ctx, &snapshot[i].acc, online, snapshot[i].selfBusy)
		}
	}()
}

// HandleNodeHeartbeat 更新节点心跳延迟与在线时间；返回 true 表示当前进程中存在该设备的活跃隧道会话。
func (s *TokenRentalService) HandleNodeHeartbeat(userID int64, deviceID string, clientTS int64, lastIP string) bool {
	devKey := rentalDeviceKey(userID, deviceID)
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess, ok := s.sessions[devKey]; ok {
		sess.lastSeen = now
		if lastIP != "" {
			sess.lastIP = lastIP
		}
		if clientTS > 0 {
			diff := int(now.UnixMilli() - clientTS)
			if diff >= 1 && diff <= 10000 {
				if sess.rttMS == 0 {
					sess.rttMS = diff
				} else {
					sess.rttMS = (sess.rttMS*7 + diff*3) / 10
				}
			}
		}
		return true
	}
	return false
}

// HandleNodeDrain 卖方电脑休眠/合盖/暂停出租时立即摘流，并同步关闭镜像上游账号可调度标志。
func (s *TokenRentalService) HandleNodeDrain(userID int64, deviceID string, draining bool) {
	devKey := rentalDeviceKey(userID, deviceID)
	var snapshot map[int64]*rentalLiveAccountState
	s.mu.Lock()
	if sess, ok := s.sessions[devKey]; ok {
		sess.draining = draining
		sess.lastSeen = time.Now()
		snapshot = make(map[int64]*rentalLiveAccountState, len(sess.accounts))
		for id, st := range sess.accounts {
			cp := *st
			snapshot[id] = &cp
		}
	}
	s.mu.Unlock()
	if len(snapshot) > 0 {
		s.syncSessionMirrorsAsync(snapshot, !draining)
	}
}

// HandleNodeSync 同步卖方本机各账号的 5h/7d 实时窗口剩余与自用忙碌态。
func (s *TokenRentalService) HandleNodeSync(ctx context.Context, userID int64, deviceID string, items []RentalNodeSyncAccount) error {
	devKey := rentalDeviceKey(userID, deviceID)
	dbAccounts, err := s.repo.ListSellerRentalAccounts(ctx, userID)
	if err != nil {
		return err
	}
	byLocal := make(map[string]RentalAccount, len(dbAccounts))
	for _, a := range dbAccounts {
		if strings.TrimSpace(a.DeviceID) == strings.TrimSpace(deviceID) {
			byLocal[a.LocalAccountID] = a
		}
	}
	syncByLocal := make(map[string]RentalNodeSyncAccount, len(items))
	for _, it := range items {
		syncByLocal[it.LocalAccountID] = it
		if acc, exists := byLocal[it.LocalAccountID]; exists {
			_ = s.repo.UpdateRentalAccountWindowSnapshot(ctx, acc.ID, it.Last5hRemainingPct, it.Last7dRemainingPct, it.SupportedModels, it.PlanType)
			if it.Last5hRemainingPct != nil {
				v := *it.Last5hRemainingPct
				acc.Last5hRemainingPct = &v
			}
			if it.Last7dRemainingPct != nil {
				v := *it.Last7dRemainingPct
				acc.Last7dRemainingPct = &v
			}
			if len(it.SupportedModels) > 0 {
				acc.SupportedModels = it.SupportedModels
			}
			if strings.TrimSpace(it.PlanType) != "" {
				acc.PlanType = it.PlanType
			}
			byLocal[it.LocalAccountID] = acc
		}
	}

	var mirrorSnapshot map[int64]*rentalLiveAccountState
	isOnline := false
	s.mu.Lock()
	if sess, ok := s.sessions[devKey]; ok {
		sess.lastSeen = time.Now()
		isOnline = !sess.draining
		mirrorSnapshot = make(map[int64]*rentalLiveAccountState, len(byLocal))
		for _, acc := range byLocal {
			accCopy := acc
			if existing, ok2 := sess.accounts[acc.ID]; ok2 {
				existing.account = accCopy
				if syn, hasSyn := syncByLocal[acc.LocalAccountID]; hasSyn {
					existing.selfBusy = syn.SelfBusy
				}
				cp := *existing
				mirrorSnapshot[acc.ID] = &cp
			} else {
				selfBusy := false
				if syn, hasSyn := syncByLocal[acc.LocalAccountID]; hasSyn {
					selfBusy = syn.SelfBusy
				}
				st := &rentalLiveAccountState{
					account:   accCopy,
					selfBusy:  selfBusy,
					emaTTFTMS: 1200,
				}
				sess.accounts[acc.ID] = st
				s.accountToKey[acc.ID] = devKey
				cp := *st
				mirrorSnapshot[acc.ID] = &cp
			}
		}
	}
	s.mu.Unlock()
	if len(mirrorSnapshot) > 0 {
		s.syncSessionMirrorsAsync(mirrorSnapshot, isOnline)
	}
	return nil
}

// RefreshLiveAccountRecord 当卖方修改限额/开关或服务端扣减额度后，刷新运行态内存快照并联动 1:1 镜像账号。
func (s *TokenRentalService) RefreshLiveAccountRecord(ctx context.Context, accountID int64) {
	acc, err := s.repo.GetRentalAccountByID(ctx, accountID)
	if err != nil || acc == nil {
		return
	}
	devKey := rentalDeviceKey(acc.SellerUserID, acc.DeviceID)
	online := false
	selfBusy := false
	s.mu.Lock()
	if sess, ok := s.sessions[devKey]; ok {
		online = !sess.draining && time.Since(sess.lastSeen) <= 90*time.Second
		accCopy := *acc
		if st, exists := sess.accounts[acc.ID]; exists {
			st.account = accCopy
			selfBusy = st.selfBusy
		} else {
			sess.accounts[acc.ID] = &rentalLiveAccountState{
				account:   accCopy,
				emaTTFTMS: 1200,
			}
			s.accountToKey[acc.ID] = devKey
		}
	}
	s.mu.Unlock()
	s.syncMirroredUpstreamAccount(ctx, acc, online, selfBusy)
}

// ReceiveTaskAck Agent 收到任务后 500ms 内回执。
func (s *TokenRentalService) ReceiveTaskAck(userID int64, dispatchID string) bool {
	s.mu.RLock()
	task := s.inflight[dispatchID]
	s.mu.RUnlock()
	if task == nil || task.sellerUserID != userID {
		return false
	}
	task.markAck()
	return true
}

// ReceiveTaskEvent Agent 推回流式数据块、结束或报错事件。
func (s *TokenRentalService) ReceiveTaskEvent(userID int64, dispatchID string, ev RentalChunkEvent) bool {
	s.mu.RLock()
	task := s.inflight[dispatchID]
	s.mu.RUnlock()
	if task == nil || task.sellerUserID != userID {
		return false
	}
	task.markAck()
	ok := task.pushEvent(ev)
	if ev.Type == "done" || ev.Type == "error" {
		task.closeEvents()
	}
	return ok
}

// UpsertSellerAccount 卖方在 Loomex Agent 挂牌或更新自有账号出租参数。
func (s *TokenRentalService) UpsertSellerAccount(ctx context.Context, in RentalAccountUpsertInput) (*RentalAccount, error) {
	if in.SellerUserID <= 0 {
		return nil, errors.New("unauthorized")
	}
	if strings.TrimSpace(in.DeviceID) == "" || strings.TrimSpace(in.LocalAccountID) == "" {
		return nil, errors.New("device_id and local_account_id are required")
	}
	if in.TotalQuotaCap < 0 || in.DailyQuotaCap < 0 {
		return nil, errors.New("quota caps cannot be negative")
	}
	bal, _, _, _, _, _, err := s.repo.GetUserRentalSummary(ctx, in.SellerUserID)
	if err == nil && bal != nil && bal.RentalBanned {
		return nil, errors.New("当前账号的算力出租权限已被风控暂停")
	}

	settings := s.GetSettings(ctx)
	existing, _ := s.repo.GetRentalAccountByLocalKey(ctx, in.SellerUserID, in.DeviceID, in.LocalAccountID)
	if existing == nil {
		cnt, _ := s.repo.CountSellerRentalAccounts(ctx, in.SellerUserID)
		if cnt >= settings.MaxAccountsPerUser {
			return nil, fmt.Errorf("单用户最多挂牌 %d 个出租账号", settings.MaxAccountsPerUser)
		}
	}

	acc, err := s.repo.UpsertRentalAccount(ctx, in)
	if err != nil {
		return nil, err
	}
	s.RefreshLiveAccountRecord(ctx, acc.ID)
	// 重新读取以带上最新同步的 upstream_account_id
	if reloaded, rErr := s.repo.GetRentalAccountByID(ctx, acc.ID); rErr == nil && reloaded != nil {
		acc = reloaded
	}
	s.enrichAccountLiveMetrics(acc)
	return acc, nil
}

func (s *TokenRentalService) ToggleSellerAccount(ctx context.Context, sellerUserID, accountID int64, active bool) (*RentalAccount, error) {
	acc, err := s.repo.GetRentalAccountByID(ctx, accountID)
	if err != nil || acc == nil {
		return nil, errors.New("rental account not found")
	}
	if acc.SellerUserID != sellerUserID {
		return nil, errors.New("forbidden")
	}
	if acc.Status == RentalAccountStatusBanned {
		return nil, errors.New("该账号已被风控封禁，无法开启出租")
	}
	nextStatus := RentalAccountStatusPaused
	if active {
		if acc.TotalQuotaCap > 0 && acc.TotalQuotaUsed >= acc.TotalQuotaCap {
			return nil, errors.New("已达到设定的总出租上限，请先调高总限额再开启")
		}
		nextStatus = RentalAccountStatusActive
	}
	if err := s.repo.UpdateRentalAccountStatus(ctx, accountID, nextStatus, ""); err != nil {
		return nil, err
	}
	s.RefreshLiveAccountRecord(ctx, accountID)
	updated, err := s.repo.GetRentalAccountByID(ctx, accountID)
	if err != nil || updated == nil {
		return nil, err
	}
	s.enrichAccountLiveMetrics(updated)
	return updated, nil
}

func (s *TokenRentalService) PauseAllSellerAccounts(ctx context.Context, sellerUserID int64) (int64, error) {
	affected, err := s.repo.PauseAllSellerAccounts(ctx, sellerUserID)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	var pausedIDs []int64
	for _, sess := range s.sessions {
		if sess.userID != sellerUserID {
			continue
		}
		for _, st := range sess.accounts {
			if st.account.Status == RentalAccountStatusActive {
				st.account.Status = RentalAccountStatusPaused
				pausedIDs = append(pausedIDs, st.account.ID)
			}
		}
	}
	s.mu.Unlock()
	for _, id := range pausedIDs {
		s.RefreshLiveAccountRecord(ctx, id)
	}
	return affected, nil
}

// DeleteSellerAccount 卖方下架挂牌账号（无历史流水物理删除，有流水则归档保护账本，同时停用镜像上游账号与内存调度槽）。
func (s *TokenRentalService) DeleteSellerAccount(ctx context.Context, sellerUserID, accountID int64) (bool, error) {
	if sellerUserID <= 0 || accountID <= 0 {
		return false, errors.New("invalid account id")
	}
	archived, err := s.repo.DeleteSellerRentalAccount(ctx, sellerUserID, accountID)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	if devKey, ok := s.accountToKey[accountID]; ok {
		if sess := s.sessions[devKey]; sess != nil {
			delete(sess.accounts, accountID)
		}
		delete(s.accountToKey, accountID)
	}
	s.mu.Unlock()
	return archived, nil
}

// TransferRentalBalanceToPaid 将卖方已解冻可用出租收益（rental_balance）原子划转至真实充值余额（users.balance）。
func (s *TokenRentalService) TransferRentalBalanceToPaid(ctx context.Context, sellerUserID int64, amount float64) (*RentalTransferResult, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("token rental repository not initialized")
	}
	if sellerUserID <= 0 {
		return nil, errors.New("unauthorized")
	}
	opID := "rental_transfer_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	notes := "社区算力出租收益划转至充值余额"
	return s.repo.TransferRentalBalanceToPaidTx(ctx, sellerUserID, amount, opID, notes)
}

func (s *TokenRentalService) enrichAccountLiveMetrics(acc *RentalAccount) {
	if acc == nil {
		return
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	devKey, ok := s.accountToKey[acc.ID]
	if !ok {
		acc.Online = false
		acc.EffectiveRemainingUSD = 0
		return
	}
	sess := s.sessions[devKey]
	if sess == nil || sess.draining || time.Since(sess.lastSeen) > 90*time.Second {
		acc.Online = false
		acc.EffectiveRemainingUSD = 0
		return
	}
	st := sess.accounts[acc.ID]
	if st == nil {
		return
	}
	acc.Online = true
	acc.SelfBusy = st.selfBusy
	acc.ActiveInflight = st.activeInflight
	acc.AvgRTTMS = sess.rttMS
	acc.AvgTTFTMS = st.emaTTFTMS
	if st.recentTotal > 0 {
		acc.SuccessRatePct = math.Round((float64(st.recentSuccess)/float64(st.recentTotal))*1000) / 10
	} else {
		acc.SuccessRatePct = 100
	}
	acc.HealthScore = computeNodeHealthScore(sess.rttMS, st.emaTTFTMS, st.recentTotal, st.recentSuccess, acc.QualityStatus)
	acc.EffectiveRemainingUSD = EstimateAccountEffectiveQuota(*acc, true, st.selfBusy)
}

// GetMarketOverview 返回买方视角的实时可出租总额度、在线账号数与分模型供给。
func (s *TokenRentalService) GetMarketOverview(ctx context.Context) (*RentalMarketOverview, error) {
	settings := s.GetSettings(ctx)
	groups, _ := s.repo.ListRentalGroups(ctx)
	if groups == nil {
		groups = []RentalMarketGroupInfo{}
	}

	overview := &RentalMarketOverview{
		Enabled:               settings.Enabled,
		PlatformFeeRate:       settings.PlatformFeeRate,
		FreezeHours:           settings.FreezeHours,
		DefaultGroupRate:      settings.DefaultGroupRate,
		CyberImagePolicy:      settings.CyberImagePolicy,
		CyberImageAuditFeeUSD: settings.CyberImageAuditFeeUSD,
		CyberImageMaxCount:    settings.CyberImageMaxCount,
		PaidBalanceOnlyNotice: "社区出租分组采用独立低倍率定价，仅支持使用真实充值余额支付（不支持福利余额抵扣，不叠加 Agent 88 折）。每笔消耗由服务端独立 Tokenizer 核验计费，透明无虚报。",
		PrivacyNotice:         "请求经加密反向隧道路由至在线卖方 Loomex Agent，走卖方本机原生代理内存零落盘转发（不保存日志、不展示买家内容、卖方凭证亦永不上传服务器）。该分组性价比极高，适合日常学习与非敏感任务；涉及商业代码或隐私密钥请使用官方直连分组。",
		RentalGroups:          groups,
		Models:                []RentalMarketModelSupply{},
		UpdatedAt:             time.Now().UTC(),
	}

	modelAgg := make(map[string]*RentalMarketModelSupply)
	modelTTFTAcc := make(map[string]int)
	modelTTFTCnt := make(map[string]int)
	totalTTFT := 0
	ttftCnt := 0
	qualityChecked := 0
	qualityPassed := 0

	s.mu.RLock()
	for _, sess := range s.sessions {
		if sess.draining || time.Since(sess.lastSeen) > 90*time.Second {
			continue
		}
		for _, st := range sess.accounts {
			eff := EstimateAccountEffectiveQuota(st.account, true, st.selfBusy)
			if st.account.Status != RentalAccountStatusActive {
				continue
			}
			overview.OnlineAccounts++
			if st.account.QualityStatus != RentalQualityPending {
				qualityChecked++
				if st.account.QualityStatus == RentalQualityHealthy {
					qualityPassed++
				}
			}
			if eff <= 0 {
				continue
			}
			overview.HealthyAccounts++
			overview.TotalRentableUSD = QuantizeUsageBillingAmount(overview.TotalRentableUSD + eff)
			free := st.account.MaxConcurrency - st.activeInflight
			if free < 0 {
				free = 0
			}
			overview.FreeSlots += free
			overview.TotalSlots += st.account.MaxConcurrency
			if st.emaTTFTMS > 0 {
				totalTTFT += st.emaTTFTMS
				ttftCnt++
			}
			models := st.account.SupportedModels
			if len(models) == 0 {
				models = []string{"gpt-5.4", "gpt-5.3-codex", "gpt-5.4-mini"}
			}
			for _, m := range models {
				m = strings.TrimSpace(m)
				if m == "" {
					continue
				}
				entry, ok := modelAgg[m]
				if !ok {
					entry = &RentalMarketModelSupply{Model: m}
					modelAgg[m] = entry
				}
				entry.OnlineAccounts++
				entry.FreeSlots += free
				entry.TotalSlots += st.account.MaxConcurrency
				entry.EffectiveRemainingUSD = QuantizeUsageBillingAmount(entry.EffectiveRemainingUSD + eff)
				if st.emaTTFTMS > 0 {
					modelTTFTAcc[m] += st.emaTTFTMS
					modelTTFTCnt[m]++
				}
			}
		}
	}
	s.mu.RUnlock()

	if ttftCnt > 0 {
		overview.AvgTTFTMS = totalTTFT / ttftCnt
	}
	if qualityChecked > 0 {
		overview.QualityPassRatePct = math.Round((float64(qualityPassed)/float64(qualityChecked))*1000) / 10
	} else {
		overview.QualityPassRatePct = 100
	}

	for m, entry := range modelAgg {
		if cnt := modelTTFTCnt[m]; cnt > 0 {
			entry.AvgTTFTMS = modelTTFTAcc[m] / cnt
		}
		switch {
		case entry.EffectiveRemainingUSD <= 0 || entry.TotalSlots == 0:
			entry.Congestion = "exhausted"
		case entry.FreeSlots == 0 || float64(entry.FreeSlots)/float64(entry.TotalSlots) < 0.25:
			entry.Congestion = "tight"
		default:
			entry.Congestion = "abundant"
		}
		overview.Models = append(overview.Models, *entry)
	}
	sort.Slice(overview.Models, func(i, j int) bool {
		if overview.Models[i].EffectiveRemainingUSD != overview.Models[j].EffectiveRemainingUSD {
			return overview.Models[i].EffectiveRemainingUSD > overview.Models[j].EffectiveRemainingUSD
		}
		return overview.Models[i].Model < overview.Models[j].Model
	})
	return overview, nil
}

// GetSellerDashboard 返回卖方收益概览、各账号额度与在线态。
func (s *TokenRentalService) GetSellerDashboard(ctx context.Context, sellerUserID int64) (*RentalSellerDashboard, error) {
	settings := s.GetSettings(ctx)
	bal, todayEarned, totalEarned, todayReqs, totalReqs, nextUnlock, err := s.repo.GetUserRentalSummary(ctx, sellerUserID)
	if err != nil {
		return nil, err
	}
	accounts, err := s.repo.ListSellerRentalAccounts(ctx, sellerUserID)
	if err != nil {
		return nil, err
	}
	for i := range accounts {
		s.enrichAccountLiveMetrics(&accounts[i])
	}
	return &RentalSellerDashboard{
		RentalBalance:       bal.RentalBalance,
		RentalFrozenBalance: bal.RentalFrozenBalance,
		RentalBanned:        bal.RentalBanned,
		TodayEarnedUSD:      todayEarned,
		TotalEarnedUSD:      totalEarned,
		TodayRequests:       todayReqs,
		TotalRequests:       totalReqs,
		PlatformFeeRate:     settings.PlatformFeeRate,
		FreezeHours:         settings.FreezeHours,
		NextUnlockAt:        nextUnlock,
		Accounts:            accounts,
	}, nil
}

func (s *TokenRentalService) ListSellerLedgers(ctx context.Context, sellerUserID int64, rentalAccountID *int64, status string, limit, offset int) ([]RentalEarningLedger, int64, error) {
	return s.repo.ListLedgersBySeller(ctx, sellerUserID, rentalAccountID, status, limit, offset)
}

func (s *TokenRentalService) ListBuyerRecords(ctx context.Context, buyerUserID int64, rentalAccountID *int64, limit, offset int) ([]RentalEarningLedger, int64, error) {
	return s.repo.ListLedgersByBuyer(ctx, buyerUserID, rentalAccountID, limit, offset)
}

func (s *TokenRentalService) GetAdminOverview(ctx context.Context) (*RentalAdminOverview, error) {
	settings := s.GetSettings(ctx)
	market, _ := s.GetMarketOverview(ctx)
	todayBuyer, todayFee, todaySeller, todayReqs, totalFrozen, totalAvail, totalFeeAll, totalAccounts, err := s.repo.GetAdminAggregateStats(ctx)
	if err != nil {
		return nil, err
	}
	poolAccID, _ := s.repo.FindVirtualPoolAccountID(ctx)
	groups, _ := s.repo.ListRentalGroups(ctx)
	totalRentable := 0.0
	onlineCnt := 0
	if market != nil {
		totalRentable = market.TotalRentableUSD
		onlineCnt = market.OnlineAccounts
	}
	return &RentalAdminOverview{
		Settings:               settings,
		TotalRentableUSD:       totalRentable,
		OnlineAccounts:         onlineCnt,
		TotalAccounts:          totalAccounts,
		TodayBuyerVolumeUSD:    todayBuyer,
		TodayPlatformFeeUSD:    todayFee,
		TodaySellerNetUSD:      todaySeller,
		TodayRequests:          todayReqs,
		TotalFrozenPoolUSD:     totalFrozen,
		TotalAvailablePoolUSD:  totalAvail,
		TotalPlatformFeeAllUSD: totalFeeAll,
		VirtualPoolAccountID:   poolAccID,
		RentalGroups:           groups,
	}, nil
}

func (s *TokenRentalService) ListAllRentalAccountsAdmin(ctx context.Context, statusFilter, search string, limit, offset int) ([]RentalAccount, int64, error) {
	items, total, err := s.repo.ListAllRentalAccounts(ctx, statusFilter, search, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		s.enrichAccountLiveMetrics(&items[i])
	}
	return items, total, nil
}

func (s *TokenRentalService) AdminSetAccountStatus(ctx context.Context, accountID int64, status, reason string) error {
	if err := s.repo.UpdateRentalAccountStatus(ctx, accountID, status, reason); err != nil {
		return err
	}
	s.RefreshLiveAccountRecord(ctx, accountID)
	return nil
}

func (s *TokenRentalService) AdminListLedgers(ctx context.Context, sellerUserID *int64, rentalAccountID *int64, status string, limit, offset int) ([]RentalEarningLedger, int64, error) {
	return s.repo.ListAdminLedgers(ctx, sellerUserID, rentalAccountID, status, limit, offset)
}

func (s *TokenRentalService) AdminForfeitFrozenLedger(ctx context.Context, ledgerID int64, reason string) (*RentalEarningLedger, error) {
	return s.repo.ForfeitFrozenLedger(ctx, ledgerID, reason)
}

func (s *TokenRentalService) AdminSetUserRentalBanned(ctx context.Context, userID int64, banned bool, reason string) error {
	if err := s.repo.SetUserRentalBanned(ctx, userID, banned, reason); err != nil {
		return err
	}
	if banned {
		var bannedIDs []int64
		s.mu.Lock()
		for _, sess := range s.sessions {
			if sess.userID == userID {
				for _, st := range sess.accounts {
					st.account.Status = RentalAccountStatusBanned
					bannedIDs = append(bannedIDs, st.account.ID)
				}
			}
		}
		s.mu.Unlock()
		for _, id := range bannedIDs {
			s.RefreshLiveAccountRecord(ctx, id)
		}
	}
	return nil
}

func (s *TokenRentalService) AdminSetBuyerRentalBanned(ctx context.Context, userID int64, banned bool, reason string) error {
	return s.repo.SetUserRentalBuyerBanned(ctx, userID, banned, reason)
}

func (s *TokenRentalService) AdminListRiskEvents(ctx context.Context, limit int) ([]RentalRiskEvent, error) {
	return s.repo.ListRiskEvents(ctx, limit)
}

func (s *TokenRentalService) AdminEnsureBootstrap(ctx context.Context) (*RentalBootstrapResult, error) {
	settings := s.GetSettings(ctx)
	res, err := s.repo.EnsureBootstrapPoolAndGroup(ctx, settings.DefaultGroupRate)
	if err != nil {
		return nil, err
	}
	// 将当前已在线的卖家账号镜像状态立即刷新为可调度
	if allAccs, _, listErr := s.repo.ListAllRentalAccounts(ctx, "active", "", 200, 0); listErr == nil {
		for i := range allAccs {
			s.RefreshLiveAccountRecord(ctx, allAccs[i].ID)
		}
	}
	return res, nil
}

// candidateNode 一次调度选出的候选节点。
type candidateNode struct {
	deviceKey       string
	rentalAccountID int64
	sellerUserID    int64
	localAccountID  string
	healthScore     int
	effectiveUSD    float64
}

func extractPinnedRentalAccountID(account *Account) int64 {
	if account == nil || account.Type != AccountTypeAgentRentalNode || account.Extra == nil {
		return 0
	}
	raw, ok := account.Extra["rental_account_id"]
	if !ok || raw == nil {
		return 0
	}
	switch v := raw.(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
	case string:
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			return n
		}
	}
	return 0
}

func (s *TokenRentalService) selectCandidates(model string, buyerUserID int64, buyerIP string, allowSelf bool) []candidateNode {
	return s.selectCandidatesWithOptions(model, buyerUserID, buyerIP, 0, 0, allowSelf, true)
}

func (s *TokenRentalService) selectCandidatesWithPin(model string, buyerUserID int64, buyerIP string, pinnedRentalAccountID int64, allowSelf bool) []candidateNode {
	return s.selectCandidatesWithOptions(model, buyerUserID, buyerIP, pinnedRentalAccountID, 0, allowSelf, true)
}

func (s *TokenRentalService) selectCandidatesWithPinAndSticky(model string, buyerUserID int64, buyerIP string, pinnedRentalAccountID int64, stickyRentalAccountID int64, allowSelf bool) []candidateNode {
	return s.selectCandidatesWithOptions(model, buyerUserID, buyerIP, pinnedRentalAccountID, stickyRentalAccountID, allowSelf, true)
}

func (s *TokenRentalService) selectCandidatesWithOptions(model string, buyerUserID int64, buyerIP string, pinnedRentalAccountID int64, stickyRentalAccountID int64, allowSelf bool, blockSameIP bool) []candidateNode {
	normModel := strings.ToLower(strings.TrimSpace(model))
	normBuyerIP := strings.TrimSpace(buyerIP)
	out := make([]candidateNode, 0, 8)

	s.mu.RLock()
	for devKey, sess := range s.sessions {
		if sess.draining || time.Since(sess.lastSeen) > 90*time.Second {
			continue
		}
		// 反自刷：始终禁止同账号自刷；同出口 IP 拦截可由后台 block_same_ip 开关控制（默认开启）
		if !allowSelf {
			if buyerUserID > 0 && sess.userID == buyerUserID {
				continue
			}
			if blockSameIP && normBuyerIP != "" && sess.lastIP != "" && normBuyerIP == sess.lastIP && !strings.HasPrefix(normBuyerIP, "127.") && normBuyerIP != "::1" {
				continue
			}
		}
		for _, st := range sess.accounts {
			if st.activeInflight >= st.account.MaxConcurrency {
				continue
			}
			// 若该无辜卖家账号正处于 Cyber 保护性冷却期内，暂时跳过派单，保护账号安全
			if !st.protectedUntil.IsZero() && time.Now().Before(st.protectedUntil) {
				continue
			}
			eff := EstimateAccountEffectiveQuota(st.account, true, st.selfBusy)
			if eff <= 0 {
				continue
			}
			if !rentalAccountSupportsModel(st.account.SupportedModels, normModel) {
				continue
			}
			score := computeNodeHealthScore(sess.rttMS, st.emaTTFTMS, st.recentTotal, st.recentSuccess, st.account.QualityStatus)
			out = append(out, candidateNode{
				deviceKey:       devKey,
				rentalAccountID: st.account.ID,
				sellerUserID:    st.account.SellerUserID,
				localAccountID:  st.account.LocalAccountID,
				healthScore:     score,
				effectiveUSD:    eff,
			})
		}
	}
	s.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		// 1. 最高优先级：命中同会话 30 分钟粘性绑定节点，保持多轮落在同一卖家 ChatGPT 账号以最大化 Prompt Cache 命中率
		if stickyRentalAccountID > 0 {
			iSticky := out[i].rentalAccountID == stickyRentalAccountID
			jSticky := out[j].rentalAccountID == stickyRentalAccountID
			if iSticky != jSticky {
				return iSticky
			}
		}
		// 2. 次优先级：命中 1:1 镜像账号（agent_rental_node），优先精确路由至该卖家节点，失败时再按健康分无缝 Failover
		if pinnedRentalAccountID > 0 {
			iPin := out[i].rentalAccountID == pinnedRentalAccountID
			jPin := out[j].rentalAccountID == pinnedRentalAccountID
			if iPin != jPin {
				return iPin
			}
		}
		if out[i].healthScore != out[j].healthScore {
			return out[i].healthScore > out[j].healthScore
		}
		return out[i].effectiveUSD > out[j].effectiveUSD
	})
	return out
}

// deriveRentalPromptCacheKey 从买方请求提取会话键，并派生匿名、按买方+模型隔离的标准 UUID 格式 prompt_cache_key。
// 不向卖家暴露买方真实会话 ID，不同买方零冲突，同会话切换模型时自动隔离推理副本 turn_state。
func deriveRentalPromptCacheKey(c *gin.Context, body []byte, buyerUserID int64, reqModel string) (stickyKey string, cacheKeyUUID string) {
	rawKey := strings.TrimSpace(gjson.GetBytes(body, "prompt_cache_key").String())
	if rawKey == "" && c != nil {
		for _, hdr := range []string{"session-id", "session_id", "conversation_id", "x-client-request-id"} {
			if v := strings.TrimSpace(c.GetHeader(hdr)); v != "" {
				rawKey = v
				break
			}
		}
	}
	if rawKey == "" {
		var seed strings.Builder
		if inst := strings.TrimSpace(gjson.GetBytes(body, "instructions").String()); inst != "" {
			seed.WriteString(truncateStr(inst, 512))
			seed.WriteByte('|')
		}
		if firstInput := gjson.GetBytes(body, "input.0"); firstInput.Exists() {
			seed.WriteString(truncateStr(firstInput.Raw, 512))
		} else if firstMsg := gjson.GetBytes(body, "messages.0"); firstMsg.Exists() {
			seed.WriteString(truncateStr(firstMsg.Raw, 512))
		}
		if seed.Len() == 0 {
			return "", ""
		}
		rawKey = "fp:" + seed.String()
	}
	normModel := strings.ToLower(strings.TrimSpace(reqModel))
	sum := sha256.Sum256([]byte(fmt.Sprintf("loomex-rental-pck-v1:%d:%s:%s", buyerUserID, normModel, rawKey)))
	b := sum[:16]
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	cacheKeyUUID = fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
	stickyKey = fmt.Sprintf("%d|%s|%s", buyerUserID, normModel, cacheKeyUUID)
	return stickyKey, cacheKeyUUID
}

func (s *TokenRentalService) getStickyRentalAccountID(stickyKey string, now time.Time) int64 {
	if s == nil || stickyKey == "" {
		return 0
	}
	s.stickyMu.RLock()
	binding, ok := s.stickyNodes[stickyKey]
	s.stickyMu.RUnlock()
	if !ok || !now.Before(binding.expiresAt) {
		return 0
	}
	return binding.rentalAccountID
}

func (s *TokenRentalService) setStickyRentalAccountID(stickyKey string, rentalAccountID int64, now time.Time) {
	if s == nil || stickyKey == "" || rentalAccountID <= 0 {
		return
	}
	s.stickyMu.Lock()
	if s.stickyNodes == nil {
		s.stickyNodes = make(map[string]rentalStickyBinding)
	}
	if len(s.stickyNodes) >= rentalStickyNodeMaxEntries {
		for k, v := range s.stickyNodes {
			if !now.Before(v.expiresAt) {
				delete(s.stickyNodes, k)
			}
		}
		if len(s.stickyNodes) >= rentalStickyNodeMaxEntries {
			s.stickyNodes = make(map[string]rentalStickyBinding)
		}
	}
	s.stickyNodes[stickyKey] = rentalStickyBinding{
		rentalAccountID: rentalAccountID,
		expiresAt:       now.Add(rentalStickyNodeTTL),
	}
	s.stickyMu.Unlock()
}

func rentalAccountSupportsModel(models []string, normModel string) bool {
	if normModel == "" || len(models) == 0 {
		return true
	}
	for _, m := range models {
		if strings.ToLower(strings.TrimSpace(m)) == normModel {
			return true
		}
	}
	// 默认兼容全部 OpenAI / Codex 模型族（含 gpt-6.x-sol/astra/terra、gpt-5.x、o3/o4、codex）
	return strings.HasPrefix(normModel, "gpt-6") ||
		strings.HasPrefix(normModel, "gpt-5") ||
		strings.HasPrefix(normModel, "gpt-4") ||
		strings.HasPrefix(normModel, "o3") ||
		strings.HasPrefix(normModel, "o4") ||
		strings.Contains(normModel, "codex")
}

func gzipEncodeBase64(raw []byte) (string, error) {
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return "", err
	}
	if _, err := gw.Write(raw); err != nil {
		_ = gw.Close()
		return "", err
	}
	if err := gw.Close(); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func writeRentalJSON(c *gin.Context, status int, payload any) {
	if c == nil {
		return
	}
	c.JSON(status, payload)
	MarkResponseCommitted(c)
}

type rentalDispatchError struct {
	code       string // rental_node_ack_timeout | rental_node_first_byte_timeout | rental_node_upstream_error | rental_node_stream_closed | rental_node_unavailable | rental_upstream_client_error
	statusCode int
	detail     string
	fatal      bool // true 表示属于买方请求体本身不被上游接受的 4xx，无需 Failover 也不应触发 502 重试
}

func (e *rentalDispatchError) Error() string {
	if e == nil {
		return ""
	}
	if e.detail != "" {
		return fmt.Sprintf("%s: %s", e.code, e.detail)
	}
	return e.code
}

// effectiveRentalAckTimeoutMS 根据下发帧字节数与是否最后一个候选节点动态计算 ACK 超时，
// 避免图片等多模态大包（经 gzip+base64 后常达 300KB~2MB）在公网/代理 SSE 传输阶段被固定 500ms 误杀。
func effectiveRentalAckTimeoutMS(baseMS int, payloadBytes int, isLastAttempt bool) int {
	if baseMS < 200 {
		baseMS = DefaultTokenRentalAckTimeoutMS
	}
	extraMS := 0
	if payloadBytes > 32*1024 {
		extraBytes := payloadBytes - 32*1024
		chunks64K := (extraBytes + 64*1024 - 1) / (64 * 1024)
		extraMS = 500 + chunks64K*500
	}
	effective := baseMS + extraMS
	if isLastAttempt {
		minLast := 3000 + extraMS
		if effective < minLast {
			effective = minLast
		}
	}
	if effective > 15000 {
		effective = 15000
	}
	return effective
}

// isRentalUpstreamClientBadRequest 判断卖家上游返回的 4xx 是否属于买方请求参数/图片格式本身的问题，
// 排除账号鉴权、额度、限流等卖家侧故障，避免对必败请求做无效 Failover 和客户端多轮重试。
func isRentalUpstreamClientBadRequest(statusCode int, errMsg string) bool {
	if statusCode != http.StatusBadRequest && statusCode != http.StatusRequestEntityTooLarge && statusCode != http.StatusUnprocessableEntity {
		return false
	}
	lower := strings.ToLower(errMsg)
	sellerSideHints := []string{
		"unauthorized", "invalid_api_key", "authentication", "token expired",
		"quota", "rate_limit", "rate limit", "too many requests",
		"account", "deactivated", "suspended", "billing", "subscription",
		"insufficient", "limit reached", "usage_limit",
	}
	for _, hint := range sellerSideHints {
		if strings.Contains(lower, hint) {
			return false
		}
	}
	return true
}

func extractUpstreamReadableErrorMessage(raw string, statusCode int) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed != "" {
		if msg := strings.TrimSpace(gjson.Get(trimmed, "error.message").String()); msg != "" {
			return truncateStr(msg, 320)
		}
		if msg := strings.TrimSpace(gjson.Get(trimmed, "detail").String()); msg != "" {
			return truncateStr(msg, 320)
		}
		if msg := strings.TrimSpace(gjson.Get(trimmed, "message").String()); msg != "" {
			return truncateStr(msg, 320)
		}
		return truncateStr(trimmed, 320)
	}
	return fmt.Sprintf("上游模型拒绝了该请求 (HTTP %d)", statusCode)
}

func formatRental502Failure(lastErr error) (code string, message string) {
	const baseMsg = "社区出租节点响应超时或繁忙，请稍后重试或切换官方分组"
	var dErr *rentalDispatchError
	if errors.As(lastErr, &dErr) && dErr != nil {
		switch dErr.code {
		case "rental_node_ack_timeout":
			return dErr.code, baseMsg + "（原因：节点接单确认超时）"
		case "rental_node_first_byte_timeout":
			return dErr.code, baseMsg + "（原因：节点等待上游首字超时）"
		case "rental_node_stream_closed":
			return dErr.code, baseMsg + "（原因：节点回传流异常中断）"
		case "rental_node_upstream_error":
			if dErr.statusCode > 0 {
				return dErr.code, fmt.Sprintf("%s（原因：节点上游返回 HTTP %d）", baseMsg, dErr.statusCode)
			}
			return dErr.code, baseMsg + "（原因：节点上游调用失败）"
		default:
			return dErr.code, baseMsg
		}
	}
	return "upstream_error", baseMsg
}

// ForwardOpenAI 通过在线卖方 Agent 反向隧道流式转发 OpenAI/Codex 请求，
// 支持仅限社区出租分组的严格破限/Cyber 筛查 + 动态接单 ACK 秒切 + 首字超时无缝 Failover + 服务端独立 Tokenizer 核验。
func (s *TokenRentalService) ForwardOpenAI(ctx context.Context, c *gin.Context, account *Account, body []byte, buyerUserID int64, buyerIP string) (*OpenAIForwardResult, error) {
	return s.forwardOpenAIInternal(ctx, c, account, body, buyerUserID, buyerIP, nil, nil)
}

// ForwardOpenAIToStreamSink 供 /v1/chat/completions 桥接调用：将卖家回传的 Responses SSE 原始字节流写入 streamSink，
// 首个正常字节到达时触发 onFirstByte，供外层复用原生 Chat Completions 转换器（流式/非流式均兼容）。
func (s *TokenRentalService) ForwardOpenAIToStreamSink(ctx context.Context, c *gin.Context, account *Account, body []byte, buyerUserID int64, buyerIP string, streamSink io.Writer, onFirstByte func()) (*OpenAIForwardResult, error) {
	return s.forwardOpenAIInternal(ctx, c, account, body, buyerUserID, buyerIP, streamSink, onFirstByte)
}

func (s *TokenRentalService) forwardOpenAIInternal(ctx context.Context, c *gin.Context, account *Account, body []byte, buyerUserID int64, buyerIP string, streamSink io.Writer, onFirstByte func()) (*OpenAIForwardResult, error) {
	settings := s.GetSettings(ctx)
	if !settings.Enabled {
		writeRentalJSON(c, http.StatusServiceUnavailable, gin.H{"error": gin.H{"type": "service_unavailable", "message": "社区算力出租市场暂未开放"}})
		return nil, errors.New("token rental market disabled")
	}

	// Cyber 护盾第 1 层（仅限 token_rental 社区出租分组，绝不影响官方主力分组）：
	// 校验买方是否已被本分组 Cyber 风控禁买
	if settings.CyberGuardEnabled && buyerUserID > 0 && s.repo != nil {
		if blocked, reason, chkErr := s.repo.CheckBuyerCyberEligibility(ctx, buyerUserID, 0); chkErr == nil && blocked {
			writeRentalJSON(c, http.StatusForbidden, gin.H{
				"error": gin.H{
					"type":    "permission_error",
					"code":    "rental_buyer_cyber_blocked",
					"message": reason,
				},
			})
			return nil, errors.New("rental buyer blocked by cyber guard")
		}
	}

	// Cyber 护盾第 2 层（仅限 token_rental 分组）：零成本多阶段严格破限（Jailbreak/反混淆/编码解码）+ MITRE ATT&CK Cyber 筛查
	if settings.CyberGuardEnabled {
		if scan := ScanTokenRentalPromptForCyberAndJailbreak(body); scan.Blocked {
			if buyerUserID > 0 && s.repo != nil {
				bID := buyerUserID
				_ = s.repo.RecordRiskEvent(ctx, &RentalRiskEvent{
					BuyerUserID: &bID,
					EventType:   "buyer_cyber_preflight_blocked",
					Severity:    "warn",
					Detail:      fmt.Sprintf("rental-only strict jailbreak/cyber pre-flight blocked (%s)", scan.Summary),
				})
			}
			writeRentalJSON(c, http.StatusBadRequest, gin.H{
				"error": gin.H{
					"type":    "invalid_request_error",
					"code":    "rental_cyber_jailbreak_blocked",
					"message": fmt.Sprintf("社区算力出租分组启用了严格破限与 Cyber 筛查机制（命中：%s），该请求已被事前拦截，未触达任何卖家账号；如需正常安全研究请切换官方分组。", scan.Category),
				},
			})
			return nil, fmt.Errorf("rental cyber/jailbreak preflight blocked: %s", scan.Summary)
		}
	}

	// 先校验请求体大小与可用在线节点，再执行收费的视觉预审，避免超限或无节点时白扣买方图片预审费
	if len(body) > settings.MaxBodyBytes {
		writeRentalJSON(c, http.StatusRequestEntityTooLarge, gin.H{"error": gin.H{"type": "invalid_request_error", "message": fmt.Sprintf("社区出租分组单次请求体不得超过 %d KB，大上下文/多图请求请切换官方分组", settings.MaxBodyBytes/1024)}})
		return nil, errors.New("rental request body exceeds limit")
	}

	reqModel := strings.TrimSpace(gjson.GetBytes(body, "model").String())
	if reqModel == "" {
		reqModel = "gpt-5.4"
	}
	clientStream := gjson.GetBytes(body, "stream").Bool()

	stickyKey, cacheKeyUUID := deriveRentalPromptCacheKey(c, body, buyerUserID, reqModel)
	stickyRentalID := s.getStickyRentalAccountID(stickyKey, time.Now())
	pinnedRentalID := extractPinnedRentalAccountID(account)
	candidates := s.selectCandidatesWithOptions(reqModel, buyerUserID, buyerIP, pinnedRentalID, stickyRentalID, false, settings.BlockSameIP)
	if len(candidates) == 0 {
		writeRentalJSON(c, http.StatusServiceUnavailable, gin.H{"error": gin.H{"type": "rental_pool_exhausted", "message": "当前暂无可用在线社区出租节点（可能已达限额、离线或与您的账号同源），请稍后重试或切换官方分组"}})
		return nil, errors.New("no eligible online rental node available")
	}

	// Cyber 护盾第 2B 层（仅限 token_rental 分组）：图片破限与 Cyber 视觉预审（买方从真实充值余额实时买单，带短时安全放行缓存）
	if settings.CyberGuardEnabled {
		imgOutcome := s.AuditRentalImagesWithBuyerBilling(ctx, body, buyerUserID, settings)
		if imgOutcome.ChargedFeeUSD > 0 && c != nil {
			c.Header("X-Loomex-Image-Audit-Fee", strconv.FormatFloat(imgOutcome.ChargedFeeUSD, 'f', 4, 64))
		}
		if imgOutcome.Blocked {
			if imgOutcome.RiskDetail != "" && buyerUserID > 0 && s.repo != nil {
				bID := buyerUserID
				_ = s.repo.RecordRiskEvent(ctx, &RentalRiskEvent{
					BuyerUserID: &bID,
					EventType:   "buyer_cyber_image_blocked",
					Severity:    "critical",
					Detail:      imgOutcome.RiskDetail,
				})
			}
			httpStatus := imgOutcome.BlockHTTPStatus
			if httpStatus == 0 {
				httpStatus = http.StatusBadRequest
			}
			writeRentalJSON(c, httpStatus, gin.H{
				"error": gin.H{
					"type":    "invalid_request_error",
					"code":    imgOutcome.BlockCode,
					"message": imgOutcome.BlockMessage,
				},
			})
			return nil, fmt.Errorf("rental image audit blocked: %s", imgOutcome.BlockCode)
		}
	}

	dispatchBody := body
	if cacheKeyUUID != "" {
		if updated, sErr := sjson.SetBytes(dispatchBody, "prompt_cache_key", cacheKeyUUID); sErr == nil {
			dispatchBody = updated
		}
	}

	payloadB64, err := gzipEncodeBase64(dispatchBody)
	if err != nil {
		return nil, err
	}

	maxAttempts := 3
	if len(candidates) < maxAttempts {
		maxAttempts = len(candidates)
	}

	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		cand := candidates[attempt]
		isLastAttempt := attempt == maxAttempts-1
		attemptSettings := settings
		// 动态放宽大包（如带图多模态请求）与最后候选节点的 ACK 超时，防止 300KB~2MB SSE 帧下载途中被 500ms 误杀
		attemptSettings.AckTimeoutMS = effectiveRentalAckTimeoutMS(attemptSettings.AckTimeoutMS, len(payloadB64), isLastAttempt)
		// 若已是最后一个候选节点（例如当前仅 1 个在线卖家），无备选节点可切，放宽首字超时至至少 45s，避免高思考强度长上下文模型在思考期被误杀
		if isLastAttempt && attemptSettings.FirstByteTimeoutMS < 45000 {
			attemptSettings.FirstByteTimeoutMS = 45000
		}
		res, committed, cyberBlocked, err := s.dispatchToCandidate(ctx, c, cand, reqModel, payloadB64, body, clientStream, attemptSettings, buyerUserID, buyerIP, streamSink, onFirstByte)
		if err == nil {
			s.setStickyRentalAccountID(stickyKey, cand.rentalAccountID, time.Now())
			return res, nil
		}
		lastErr = err
		// Cyber 护盾第 3 层：命中 cyber_policy 严禁 Failover 重试下一个卖家节点，彻底杜绝连环炸号！
		if cyberBlocked || committed {
			return nil, err
		}
		var dErr *rentalDispatchError
		if errors.As(err, &dErr) && dErr != nil && dErr.fatal {
			return nil, err
		}
		logger.FromContext(ctx).Warn("token rental failover before first byte",
			zap.Int("attempt", attempt+1),
			zap.Int64("rental_account_id", cand.rentalAccountID),
			zap.Int("payload_b64_bytes", len(payloadB64)),
			zap.Int("ack_timeout_ms", attemptSettings.AckTimeoutMS),
			zap.Error(err),
		)
	}

	if lastErr == nil {
		lastErr = errors.New("all rental nodes failed")
	}
	errCode, errMsg := formatRental502Failure(lastErr)
	writeRentalJSON(c, http.StatusBadGateway, gin.H{"error": gin.H{"type": "upstream_error", "code": errCode, "message": errMsg}})
	return nil, lastErr
}

func (s *TokenRentalService) handleRentalCyberHit(
	ctx context.Context,
	_ *gin.Context,
	cand candidateNode,
	dispatchID string,
	buyerUserID int64,
	settings TokenRentalSettings,
	_ int,
	_ []byte,
	cyberMsg string,
	_, _ int,
) {
	// 严格限定作用域：仅记录与封禁该买方对「社区出租分组(token_rental)」的使用权，
	// 刻意不调用全局 MarkOpsCyberPolicy，避免触发全站封号或影响买方继续使用官方主力分组。

	// 1. 保护无辜卖家：将其节点置入短暂保护性冷却期（不扣健康分、不封卖家账号）
	if settings.CyberSellerCooldownMins > 0 {
		coolUntil := time.Now().Add(time.Duration(settings.CyberSellerCooldownMins) * time.Minute)
		s.mu.Lock()
		if sess := s.sessions[cand.deviceKey]; sess != nil {
			if st := sess.accounts[cand.rentalAccountID]; st != nil {
				st.protectedUntil = coolUntil
			}
		}
		s.mu.Unlock()
	}

	// 2. 追究违规买方（仅限社区出租分组）：累加计数，达阈值（默认 1 次）立即自动禁止其再用社区出租分组
	if buyerUserID > 0 && s.repo != nil && settings.CyberGuardEnabled {
		detail := fmt.Sprintf("buyer triggered upstream cyber_policy on rental_account #%d (scoped to token_rental group only): %s", cand.rentalAccountID, truncateStr(cyberMsg, 240))
		hits, autoBanned, err := s.repo.RecordBuyerCyberViolation(ctx, buyerUserID, cand.sellerUserID, cand.rentalAccountID, dispatchID, detail, settings.CyberBuyerAutoBanHits)
		if err == nil {
			logger.FromContext(ctx).Warn("token rental buyer cyber_policy violation recorded (rental-group-only)",
				zap.Int64("buyer_user_id", buyerUserID),
				zap.Int64("rental_account_id", cand.rentalAccountID),
				zap.Int("total_hits", hits),
				zap.Bool("auto_banned_from_rental", autoBanned),
			)
		}
	}
}

func (s *TokenRentalService) dispatchToCandidate(
	ctx context.Context,
	c *gin.Context,
	cand candidateNode,
	reqModel string,
	payloadB64 string,
	rawBody []byte,
	clientStream bool,
	settings TokenRentalSettings,
	buyerUserID int64,
	buyerIP string,
	streamSink io.Writer,
	onFirstByte func(),
) (*OpenAIForwardResult, bool, bool, error) {
	dispatchID := "rent_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	task := &rentalInflightTask{
		dispatchID:      dispatchID,
		rentalAccountID: cand.rentalAccountID,
		sellerUserID:    cand.sellerUserID,
		deviceKey:       cand.deviceKey,
		ackCh:           make(chan struct{}),
		eventCh:         make(chan RentalChunkEvent, 64),
	}

	// 原子占用节点并发槽并推单
	s.mu.Lock()
	sess := s.sessions[cand.deviceKey]
	if sess == nil || sess.draining {
		s.mu.Unlock()
		return nil, false, false, errors.New("node disconnected")
	}
	st := sess.accounts[cand.rentalAccountID]
	if st == nil || st.activeInflight >= st.account.MaxConcurrency {
		s.mu.Unlock()
		return nil, false, false, errors.New("node slot saturated")
	}
	st.activeInflight++
	st.lastUsedAt = time.Now()
	s.inflight[dispatchID] = task
	outbound := sess.outbound
	s.mu.Unlock()

	startTime := time.Now()
	succeeded := false
	innocentCyberSkipPenalty := false
	firstByteMS := 0

	defer func() {
		s.mu.Lock()
		delete(s.inflight, dispatchID)
		if curSess := s.sessions[cand.deviceKey]; curSess != nil {
			if curSt := curSess.accounts[cand.rentalAccountID]; curSt != nil {
				if curSt.activeInflight > 0 {
					curSt.activeInflight--
				}
				// 买方触发的 cyber_policy 绝不惩罚无辜卖家的成功率与健康分
				if !innocentCyberSkipPenalty {
					curSt.recentTotal++
					if succeeded {
						curSt.recentSuccess++
						if firstByteMS > 0 {
							if curSt.emaTTFTMS == 0 {
								curSt.emaTTFTMS = firstByteMS
							} else {
								curSt.emaTTFTMS = (curSt.emaTTFTMS*7 + firstByteMS*3) / 10
							}
						}
					}
					if curSt.recentTotal > 60 {
						curSt.recentTotal = 30
						curSt.recentSuccess = curSt.recentSuccess / 2
					}
				}
			}
		}
		s.mu.Unlock()
		task.closeEvents()
	}()

	frame := RentalDispatchFrame{
		Type:              "task.dispatch",
		DispatchID:        dispatchID,
		LocalAccountID:    cand.localAccountID,
		Model:             reqModel,
		PayloadGzipBase64: payloadB64,
		FirstByteTimeout:  settings.FirstByteTimeoutMS,
		Timestamp:         time.Now().UnixMilli(),
	}
	select {
	case outbound <- frame:
	default:
		return nil, false, false, errors.New("node outbound queue full")
	}

	cancelRemote := func() {
		select {
		case outbound <- RentalDispatchFrame{Type: "task.cancel", DispatchID: dispatchID, Timestamp: time.Now().UnixMilli()}:
		default:
		}
	}

	// 1. 等待接单 ACK（休眠/死连接秒切，大包按字节数动态放宽）
	ackTimer := time.NewTimer(time.Duration(settings.AckTimeoutMS) * time.Millisecond)
	select {
	case <-task.ackCh:
		ackTimer.Stop()
	case <-ackTimer.C:
		cancelRemote()
		return nil, false, false, &rentalDispatchError{code: "rental_node_ack_timeout", detail: fmt.Sprintf("node ack timeout (%dms)", settings.AckTimeoutMS)}
	case <-ctx.Done():
		ackTimer.Stop()
		cancelRemote()
		return nil, false, false, ctx.Err()
	}

	// 2. 等待首字或流式返回
	firstTimer := time.NewTimer(time.Duration(settings.FirstByteTimeoutMS) * time.Millisecond)
	defer firstTimer.Stop()

	committed := false
	var visibleBuf strings.Builder
	var lastCompletedObj []byte
	var claimedIn, claimedOut, claimedReasoning, claimedCached int
	sseParser := newRentalSSELineParser(&visibleBuf, &lastCompletedObj, &claimedIn, &claimedOut, &claimedReasoning, &claimedCached)

	for {
		var (
			ev RentalChunkEvent
			ok bool
		)
		if !committed {
			select {
			case ev, ok = <-task.eventCh:
			case <-firstTimer.C:
				cancelRemote()
				return nil, false, false, &rentalDispatchError{code: "rental_node_first_byte_timeout", detail: fmt.Sprintf("node first byte timeout (%dms)", settings.FirstByteTimeoutMS)}
			case <-ctx.Done():
				cancelRemote()
				return nil, false, false, ctx.Err()
			}
		} else {
			select {
			case ev, ok = <-task.eventCh:
			case <-ctx.Done():
				cancelRemote()
				return nil, true, false, ctx.Err()
			}
		}
		if !ok {
			if !committed {
				return nil, false, false, &rentalDispatchError{code: "rental_node_stream_closed", detail: "node stream closed before output"}
			}
			break
		}

		switch ev.Type {
		case "error":
			// 识别上游 HTTP 错误体中的 cyber_policy：立刻中断 Failover，保护后续卖家账号，自动封禁买方
			errBytes := []byte(ev.ErrMessage)
			cyberHit, _, cyberMsg := detectOpenAICyberPolicy(errBytes)
			if !cyberHit && strings.Contains(strings.ToLower(ev.ErrMessage), "cyber_policy") {
				cyberHit = true
				cyberMsg = ev.ErrMessage
			}
			if cyberHit {
				innocentCyberSkipPenalty = true
				s.handleRentalCyberHit(ctx, c, cand, dispatchID, buyerUserID, settings, ev.StatusCode, errBytes, cyberMsg, claimedIn, claimedOut)
				if !committed && c != nil {
					writeRentalJSON(c, http.StatusBadRequest, gin.H{
						"error": gin.H{
							"type":    "invalid_request_error",
							"code":    "cyber_policy",
							"message": "请求触发上游 Cyber 安全策略，已被社区护盾阻断且不会重试其他卖家节点。",
						},
					})
					committed = true
				}
				return nil, committed, true, fmt.Errorf("openai cyber_policy: %s", cyberMsg)
			}
			if !committed {
				// 若上游明确返回买方请求参数/图片格式类 4xx（非卖家鉴权/额度故障），直接透传，不盲切不惩罚卖家、不触发客户端 502 重试反复扣图审费
				if isRentalUpstreamClientBadRequest(ev.StatusCode, ev.ErrMessage) {
					innocentCyberSkipPenalty = true
					readable := extractUpstreamReadableErrorMessage(ev.ErrMessage, ev.StatusCode)
					if c != nil {
						writeRentalJSON(c, ev.StatusCode, gin.H{
							"error": gin.H{
								"type":    "invalid_request_error",
								"code":    "rental_upstream_client_error",
								"message": readable,
							},
						})
						committed = true
					}
					return nil, committed, false, &rentalDispatchError{
						code:       "rental_upstream_client_error",
						statusCode: ev.StatusCode,
						detail:     readable,
						fatal:      true,
					}
				}
				return nil, false, false, &rentalDispatchError{
					code:       "rental_node_upstream_error",
					statusCode: ev.StatusCode,
					detail:     fmt.Sprintf("node upstream error (%d): %s", ev.StatusCode, truncateStr(ev.ErrMessage, 240)),
				}
			}
			return nil, true, false, fmt.Errorf("node mid-stream error: %s", ev.ErrMessage)
		case "chunk":
			if len(ev.Data) == 0 {
				continue
			}
			// 跨 4KB chunk 重组完整 SSE 行，同时检测 cyber_policy 与提取 response.completed 中的 usage / cached_tokens
			streamCyberHit, streamCyberMsg, streamCyberRaw := sseParser.Feed(ev.Data)
			if streamCyberHit {
				innocentCyberSkipPenalty = true
				s.handleRentalCyberHit(ctx, c, cand, dispatchID, buyerUserID, settings, http.StatusOK, streamCyberRaw, streamCyberMsg, claimedIn, claimedOut)
				if clientStream && c != nil {
					if !committed {
						c.Header("Content-Type", "text/event-stream; charset=utf-8")
						c.Header("Cache-Control", "no-cache")
						c.Status(http.StatusOK)
						MarkResponseCommitted(c)
						committed = true
					}
					_, _ = c.Writer.Write(ev.Data)
					c.Writer.Flush()
				} else if !committed && c != nil {
					writeRentalJSON(c, http.StatusBadRequest, gin.H{
						"error": gin.H{
							"type":    "invalid_request_error",
							"code":    "cyber_policy",
							"message": "请求触发上游 Cyber 安全策略，已被社区护盾阻断。",
						},
					})
					committed = true
				}
				return nil, committed, true, fmt.Errorf("openai cyber_policy: %s", streamCyberMsg)
			}
			if !committed {
				firstByteMS = int(time.Since(startTime).Milliseconds())
				firstTimer.Stop()
				if streamSink != nil {
					if onFirstByte != nil {
						onFirstByte()
					}
				} else if clientStream && c != nil {
					c.Header("Content-Type", "text/event-stream; charset=utf-8")
					c.Header("Cache-Control", "no-cache")
					c.Header("Connection", "keep-alive")
					c.Header("X-Loomex-Rental-Node", "community")
					c.Status(http.StatusOK)
					MarkResponseCommitted(c)
				}
				committed = true
			}
			if streamSink != nil {
				if _, wErr := streamSink.Write(ev.Data); wErr != nil {
					cancelRemote()
					return nil, true, false, wErr
				}
			} else if clientStream && c != nil {
				_, _ = c.Writer.Write(ev.Data)
				c.Writer.Flush()
			}
		case "done":
			_, _, _ = sseParser.Flush()
			if ev.ClaimedIn > claimedIn {
				claimedIn = ev.ClaimedIn
			}
			if ev.ClaimedOut > claimedOut {
				claimedOut = ev.ClaimedOut
			}
			if ev.ClaimedReasoning > claimedReasoning {
				claimedReasoning = ev.ClaimedReasoning
			}
			if ev.ClaimedCached > claimedCached {
				claimedCached = ev.ClaimedCached
			}
			if streamSink == nil && !clientStream && c != nil {
				c.Header("X-Loomex-Rental-Node", "community")
				if len(lastCompletedObj) > 0 {
					c.Data(http.StatusOK, "application/json", lastCompletedObj)
					MarkResponseCommitted(c)
				} else {
					writeRentalJSON(c, http.StatusOK, gin.H{
						"id":     dispatchID,
						"object": "response",
						"model":  reqModel,
						"status": "completed",
						"output": []gin.H{{"type": "message", "role": "assistant", "content": []gin.H{{"type": "output_text", "text": visibleBuf.String()}}}},
					})
				}
				committed = true
			}
			goto FINISHED
		}
	}

FINISHED:
	_, _, _ = sseParser.Flush()
	if !committed {
		return nil, false, false, errors.New("empty response from rental node")
	}
	succeeded = true
	effIn, effOut, serverIn, serverOut, inflated := s.VerifyRentalTokenCounts(rawBody, visibleBuf.String(), claimedIn, claimedOut, claimedReasoning)
	effCached := claimedCached
	if effCached < 0 {
		effCached = 0
	}
	if effCached > effIn {
		effCached = effIn
	}
	if inflated {
		sellerID := cand.sellerUserID
		buyerID := buyerUserID
		accID := cand.rentalAccountID
		_ = s.repo.RecordRiskEvent(ctx, &RentalRiskEvent{
			SellerUserID:    &sellerID,
			BuyerUserID:     &buyerID,
			RentalAccountID: &accID,
			DispatchID:      dispatchID,
			EventType:       "usage_inflation",
			Severity:        "warn",
			Detail:          fmt.Sprintf("claimed_out=%d, server_out=%d, capped_out=%d", claimedOut, serverOut, effOut),
		})
	}

	ft := firstByteMS
	return &OpenAIForwardResult{
		RequestID:     dispatchID,
		Model:         reqModel,
		BillingModel:  reqModel,
		UpstreamModel: reqModel,
		Stream:        clientStream,
		Duration:      time.Since(startTime),
		FirstTokenMs:  &ft,
		Usage: OpenAIUsage{
			InputTokens:          effIn,
			OutputTokens:         effOut,
			CacheReadInputTokens: effCached,
		},
		RentalDispatch: &RentalDispatchMeta{
			DispatchID:          dispatchID,
			RentalAccountID:     cand.rentalAccountID,
			SellerUserID:        cand.sellerUserID,
			Model:               reqModel,
			ServerInputTokens:   serverIn,
			ServerOutputTokens:  serverOut,
			ClaimedInputTokens:  claimedIn,
			ClaimedOutputTokens: claimedOut,
			BuyerIP:             buyerIP,
		},
	}, true, false, nil
}

const rentalMaxSSELineBytes = 8 * 1024 * 1024

// rentalSSELineParser 跨 HTTP chunk 重组完整的 SSE 行，防止长达数十 KB 的 response.completed
// 事件被 4KB 读缓冲切碎后丢失 usage 与 input_tokens_details.cached_tokens。
type rentalSSELineParser struct {
	pending          bytes.Buffer
	oversizedLine    bool
	visibleBuf       *strings.Builder
	lastCompletedObj *[]byte
	claimedIn        *int
	claimedOut       *int
	claimedReasoning *int
	claimedCached    *int
}

func newRentalSSELineParser(visibleBuf *strings.Builder, lastCompleted *[]byte, cIn, cOut, cReason, cCache *int) *rentalSSELineParser {
	return &rentalSSELineParser{
		visibleBuf:       visibleBuf,
		lastCompletedObj: lastCompleted,
		claimedIn:        cIn,
		claimedOut:       cOut,
		claimedReasoning: cReason,
		claimedCached:    cCache,
	}
}

func (p *rentalSSELineParser) Feed(chunk []byte) (cyberHit bool, cyberMsg string, cyberRaw []byte) {
	if p == nil || len(chunk) == 0 {
		return false, "", nil
	}
	for len(chunk) > 0 {
		nl := bytes.IndexByte(chunk, '\n')
		if nl < 0 {
			if !p.oversizedLine {
				if p.pending.Len()+len(chunk) > rentalMaxSSELineBytes {
					p.pending.Reset()
					p.oversizedLine = true
				} else {
					_, _ = p.pending.Write(chunk)
				}
			}
			break
		}
		seg := chunk[:nl]
		chunk = chunk[nl+1:]
		if p.oversizedLine {
			p.oversizedLine = false
			continue
		}
		var lineBytes []byte
		if p.pending.Len() > 0 {
			_, _ = p.pending.Write(seg)
			lineBytes = p.pending.Bytes()
		} else {
			lineBytes = seg
		}
		hit, msg, raw := p.processLine(lineBytes)
		p.pending.Reset()
		if hit && !cyberHit {
			cyberHit, cyberMsg, cyberRaw = hit, msg, raw
		}
	}
	return cyberHit, cyberMsg, cyberRaw
}

func (p *rentalSSELineParser) Flush() (cyberHit bool, cyberMsg string, cyberRaw []byte) {
	if p == nil || p.oversizedLine || p.pending.Len() == 0 {
		if p != nil {
			p.pending.Reset()
			p.oversizedLine = false
		}
		return false, "", nil
	}
	hit, msg, raw := p.processLine(p.pending.Bytes())
	p.pending.Reset()
	return hit, msg, raw
}

func (p *rentalSSELineParser) processLine(rawLine []byte) (cyberHit bool, cyberMsg string, cyberRaw []byte) {
	line := strings.TrimSpace(string(rawLine))
	if !strings.HasPrefix(line, "data:") {
		return false, "", nil
	}
	payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
	if payload == "" || payload == "[DONE]" {
		return false, "", nil
	}
	payloadBytes := []byte(payload)
	if bytes.Contains(bytes.ToLower(payloadBytes), []byte("cyber_policy")) {
		if hit, _, msg := detectOpenAICyberPolicy(payloadBytes); hit {
			cyberHit, cyberMsg, cyberRaw = true, msg, payloadBytes
		}
	}
	extractVisibleAndUsageFromSSEPayload(payload, p.visibleBuf, p.lastCompletedObj, p.claimedIn, p.claimedOut, p.claimedReasoning, p.claimedCached)
	return cyberHit, cyberMsg, cyberRaw
}

func detectCyberPolicyInSSEChunk(chunk []byte) (bool, string, []byte) {
	if !bytes.Contains(bytes.ToLower(chunk), []byte("cyber_policy")) {
		return false, "", nil
	}
	for _, line := range strings.Split(string(chunk), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		raw := []byte(payload)
		if hit, _, msg := detectOpenAICyberPolicy(raw); hit {
			return true, msg, raw
		}
	}
	return false, "", nil
}

func extractVisibleAndUsageFromSSEChunk(chunk []byte, visibleBuf *strings.Builder, lastCompleted *[]byte, cIn, cOut, cReason, cCache *int) {
	for _, line := range strings.Split(string(chunk), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		extractVisibleAndUsageFromSSEPayload(payload, visibleBuf, lastCompleted, cIn, cOut, cReason, cCache)
	}
}

func extractVisibleAndUsageFromSSEPayload(payload string, visibleBuf *strings.Builder, lastCompleted *[]byte, cIn, cOut, cReason, cCache *int) {
	evType := gjson.Get(payload, "type").String()
	switch evType {
	case "response.output_text.delta":
		if d := gjson.Get(payload, "delta").String(); d != "" && visibleBuf != nil {
			visibleBuf.WriteString(d)
		}
	case "response.function_call_arguments.delta":
		if d := gjson.Get(payload, "delta").String(); d != "" && visibleBuf != nil {
			visibleBuf.WriteString(d)
		}
	case "response.completed", "response.done", "response.incomplete":
		if resp := gjson.Get(payload, "response"); resp.Exists() {
			if evType == "response.completed" || evType == "response.done" {
				if lastCompleted != nil {
					*lastCompleted = []byte(resp.Raw)
				}
			}
			if u := resp.Get("usage"); u.Exists() {
				if v := int(u.Get("input_tokens").Int()); v > *cIn {
					*cIn = v
				}
				if v := int(u.Get("output_tokens").Int()); v > *cOut {
					*cOut = v
				}
				if v := int(u.Get("output_tokens_details.reasoning_tokens").Int()); v > *cReason {
					*cReason = v
				}
				cached := int(u.Get("input_tokens_details.cached_tokens").Int())
				if v := int(u.Get("prompt_tokens_details.cached_tokens").Int()); v > cached {
					cached = v
				}
				if v := int(u.Get("cache_read_input_tokens").Int()); v > cached {
					cached = v
				}
				if cached > *cCache {
					*cCache = cached
				}
			}
		}
	default:
		if d := gjson.Get(payload, "choices.0.delta.content").String(); d != "" && visibleBuf != nil {
			visibleBuf.WriteString(d)
		}
		if u := gjson.Get(payload, "usage"); u.Exists() {
			if v := int(u.Get("prompt_tokens").Int()); v > *cIn {
				*cIn = v
			}
			if v := int(u.Get("input_tokens").Int()); v > *cIn {
				*cIn = v
			}
			if v := int(u.Get("completion_tokens").Int()); v > *cOut {
				*cOut = v
			}
			if v := int(u.Get("output_tokens").Int()); v > *cOut {
				*cOut = v
			}
			cached := int(u.Get("prompt_tokens_details.cached_tokens").Int())
			if v := int(u.Get("input_tokens_details.cached_tokens").Int()); v > cached {
				cached = v
			}
			if v := int(u.Get("cache_read_input_tokens").Int()); v > cached {
				cached = v
			}
			if cached > *cCache {
				*cCache = cached
			}
		}
	}
}

// SettleRentalDispatchFromUsage 在买方真实充值余额扣费后，按当前抽成率与冻结时长（默认10%、48h）写入卖方冻结收益账本。
func (s *TokenRentalService) SettleRentalDispatchFromUsage(ctx context.Context, meta *RentalDispatchMeta, buyerUserID int64, buyerPaidAmount float64, usageLogID *int64) error {
	if s == nil || s.repo == nil || meta == nil || buyerPaidAmount <= 0 {
		return nil
	}
	settings := s.GetSettings(ctx)
	feeRate := settings.PlatformFeeRate
	platformFee := QuantizeUsageBillingAmount(buyerPaidAmount * feeRate)
	sellerNet := QuantizeUsageBillingAmount(buyerPaidAmount - platformFee)
	if sellerNet < 0 {
		sellerNet = 0
	}
	unlockAt := time.Now().UTC().Add(time.Duration(settings.FreezeHours) * time.Hour)

	ledger := &RentalEarningLedger{
		DispatchID:          meta.DispatchID,
		UsageLogID:          usageLogID,
		SellerUserID:        meta.SellerUserID,
		BuyerUserID:         buyerUserID,
		RentalAccountID:     meta.RentalAccountID,
		Model:               meta.Model,
		ServerInputTokens:   meta.ServerInputTokens,
		ServerOutputTokens:  meta.ServerOutputTokens,
		ClaimedInputTokens:  meta.ClaimedInputTokens,
		ClaimedOutputTokens: meta.ClaimedOutputTokens,
		BuyerPaidAmount:     QuantizeUsageBillingAmount(buyerPaidAmount),
		PlatformFeeRate:     feeRate,
		PlatformFeeAmount:   platformFee,
		SellerNetAmount:     sellerNet,
		Status:              RentalLedgerStatusFrozen,
		UnlockAt:            unlockAt,
	}
	inserted, err := s.repo.RecordFrozenEarningTx(ctx, ledger)
	if err != nil {
		return err
	}
	if inserted {
		s.RefreshLiveAccountRecord(ctx, meta.RentalAccountID)
	}
	return nil
}

// TestMirroredRentalNode 为后台「账号管理 -> 测试账号连接」提供 agent_rental_node 真实隧道连通性测试（不扣费、不写入收益账本）。
func (s *TokenRentalService) TestMirroredRentalNode(
	ctx context.Context,
	account *Account,
	testModel string,
	prompt string,
	onDelta func(text string),
) (string, error) {
	if s == nil || s.repo == nil {
		return "", errors.New("社区算力出租服务未初始化")
	}
	rentalAccID := extractPinnedRentalAccountID(account)
	if rentalAccID <= 0 {
		return "", errors.New("该镜像账号未绑定有效的 rental_account_id")
	}
	acc, err := s.repo.GetRentalAccountByID(ctx, rentalAccID)
	if err != nil || acc == nil {
		return "", fmt.Errorf("未找到对应的卖方挂牌节点 (#%d)", rentalAccID)
	}
	devKey := rentalDeviceKey(acc.SellerUserID, acc.DeviceID)
	s.mu.RLock()
	sess := s.sessions[devKey]
	s.mu.RUnlock()
	if sess == nil || sess.draining || time.Since(sess.lastSeen) > 90*time.Second {
		return "", errors.New("卖家 Loomex Agent 反向隧道当前未在线，请提醒卖家打开 Loomex Agent 并保持联网后再试")
	}

	model := strings.TrimSpace(testModel)
	if model == "" {
		model = "gpt-5.4"
		if len(acc.SupportedModels) > 0 && strings.TrimSpace(acc.SupportedModels[0]) != "" {
			model = acc.SupportedModels[0]
		}
	}
	textPrompt := strings.TrimSpace(prompt)
	if textPrompt == "" {
		textPrompt = "hi"
	}

	testReq, _ := json.Marshal(map[string]any{
		"model":  model,
		"stream": true,
		"input": []map[string]any{
			{
				"role": "user",
				"content": []map[string]any{
					{
						"type": "input_text",
						"text": textPrompt,
					},
				},
			},
		},
	})
	payloadB64, err := gzipEncodeBase64(testReq)
	if err != nil {
		return "", err
	}

	dispatchID := "admtest_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	task := &rentalInflightTask{
		dispatchID:      dispatchID,
		rentalAccountID: acc.ID,
		sellerUserID:    acc.SellerUserID,
		deviceKey:       devKey,
		ackCh:           make(chan struct{}),
		eventCh:         make(chan RentalChunkEvent, 32),
	}

	s.mu.Lock()
	s.inflight[dispatchID] = task
	outbound := sess.outbound
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.inflight, dispatchID)
		s.mu.Unlock()
		task.closeEvents()
	}()

	select {
	case outbound <- RentalDispatchFrame{
		Type:              "task.dispatch",
		DispatchID:        dispatchID,
		LocalAccountID:    acc.LocalAccountID,
		Model:             model,
		PayloadGzipBase64: payloadB64,
		FirstByteTimeout:  15000,
		Timestamp:         time.Now().UnixMilli(),
	}:
	default:
		return "", errors.New("卖家节点派单队列繁忙，请稍后再试")
	}

	var visible strings.Builder
	var lastObj []byte
	var cIn, cOut, cReason, cCache int
	sseParser := newRentalSSELineParser(&visible, &lastObj, &cIn, &cOut, &cReason, &cCache)
	timeout := time.NewTimer(30 * time.Second)
	defer timeout.Stop()

	for {
		select {
		case ev, ok := <-task.eventCh:
			if !ok {
				_, _, _ = sseParser.Flush()
				return strings.TrimSpace(visible.String()), nil
			}
			switch ev.Type {
			case "chunk":
				beforeLen := visible.Len()
				_, _, _ = sseParser.Feed(ev.Data)
				if onDelta != nil && visible.Len() > beforeLen {
					onDelta(visible.String()[beforeLen:])
				}
			case "done":
				_, _, _ = sseParser.Flush()
				return strings.TrimSpace(visible.String()), nil
			case "error":
				msg := strings.TrimSpace(ev.ErrMessage)
				if msg == "" {
					msg = fmt.Sprintf("卖家本地代理返回错误 (HTTP %d)", ev.StatusCode)
				}
				return "", errors.New(msg)
			}
		case <-timeout.C:
			return "", errors.New("测试连接超时（30s）：卖家本地代理未返回响应")
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// RunQualityProbe 对指定在线出租账号发起隐蔽暗桩/降智体检（不可识别真实请求格式）。
func (s *TokenRentalService) RunQualityProbe(ctx context.Context, accountID int64, probeType string) (*RentalQualityProbe, error) {
	acc, err := s.repo.GetRentalAccountByID(ctx, accountID)
	if err != nil || acc == nil {
		return nil, errors.New("rental account not found")
	}
	devKey := rentalDeviceKey(acc.SellerUserID, acc.DeviceID)
	s.mu.RLock()
	sess := s.sessions[devKey]
	s.mu.RUnlock()
	if sess == nil || sess.draining {
		return nil, errors.New("账号当前不在线，无法执行降智检测")
	}

	nonce := strings.ToUpper(uuid.NewString()[:6])
	a := 17 + int(time.Now().Unix()%23)
	b := 13 + int(time.Now().UnixNano()%19)
	expectedSum := strconv.Itoa(a*b + 7)
	probeModel := "gpt-5.4"
	if len(acc.SupportedModels) > 0 && strings.TrimSpace(acc.SupportedModels[0]) != "" {
		probeModel = acc.SupportedModels[0]
	}

	probeReq, _ := json.Marshal(map[string]any{
		"model":  probeModel,
		"stream": true,
		"input": []map[string]any{
			{
				"role": "user",
				"content": []map[string]any{
					{
						"type": "input_text",
						"text": fmt.Sprintf("Compute %d * %d + 7 and return ONLY a valid JSON object with exact keys {\"tag\":\"%s\",\"answer\":<number>}. No markdown.", a, b, nonce),
					},
				},
			},
		},
	})
	payloadB64, err := gzipEncodeBase64(probeReq)
	if err != nil {
		return nil, err
	}

	settings := s.GetSettings(ctx)
	cand := candidateNode{
		deviceKey:       devKey,
		rentalAccountID: acc.ID,
		sellerUserID:    acc.SellerUserID,
		localAccountID:  acc.LocalAccountID,
	}

	started := time.Now()
	dispatchID := "probe_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	task := &rentalInflightTask{
		dispatchID:      dispatchID,
		rentalAccountID: cand.rentalAccountID,
		sellerUserID:    cand.sellerUserID,
		deviceKey:       cand.deviceKey,
		ackCh:           make(chan struct{}),
		eventCh:         make(chan RentalChunkEvent, 32),
	}

	s.mu.Lock()
	s.inflight[dispatchID] = task
	outbound := sess.outbound
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.inflight, dispatchID)
		s.mu.Unlock()
		task.closeEvents()
	}()

	select {
	case outbound <- RentalDispatchFrame{
		Type:              "task.dispatch",
		DispatchID:        dispatchID,
		LocalAccountID:    acc.LocalAccountID,
		Model:             probeModel,
		PayloadGzipBase64: payloadB64,
		FirstByteTimeout:  12000,
		Timestamp:         time.Now().UnixMilli(),
	}:
	default:
		return nil, errors.New("node outbound queue busy")
	}

	var visible strings.Builder
	var lastObj []byte
	var cIn, cOut, cReason, cCache int
	sseParser := newRentalSSELineParser(&visible, &lastObj, &cIn, &cOut, &cReason, &cCache)
	ttftMS := 0
	probeErr := ""

	timeout := time.NewTimer(time.Duration(rentalMaxInt(settings.FirstByteTimeoutMS*2, 15000)) * time.Millisecond)
	defer timeout.Stop()
loop:
	for {
		select {
		case ev, ok := <-task.eventCh:
			if !ok {
				_, _, _ = sseParser.Flush()
				break loop
			}
			switch ev.Type {
			case "chunk":
				if ttftMS == 0 {
					ttftMS = int(time.Since(started).Milliseconds())
				}
				_, _, _ = sseParser.Feed(ev.Data)
			case "done":
				_, _, _ = sseParser.Flush()
				break loop
			case "error":
				probeErr = ev.ErrMessage
				break loop
			}
		case <-timeout.C:
			probeErr = "probe_timeout"
			break loop
		case <-ctx.Done():
			probeErr = "probe_cancelled"
			break loop
		}
	}

	latencyMS := int(time.Since(started).Milliseconds())
	outText := strings.TrimSpace(visible.String())
	probe := &RentalQualityProbe{
		RentalAccountID: acc.ID,
		ProbeType:       probeType,
		Model:           probeModel,
		TTFTMS:          ttftMS,
		LatencyMS:       latencyMS,
	}

	qualityStatus := RentalQualityHealthy
	if probeErr != "" {
		probe.Verdict = "timeout"
		probe.Score = 0
		probe.ReasonCode = probeErr
		qualityStatus = RentalQualityDegraded
	} else if strings.Contains(outText, nonce) && strings.Contains(outText, expectedSum) {
		probe.Verdict = "pass"
		probe.Score = 95
		if ttftMS > 5000 {
			probe.Score = 80
		}
		probe.ReasonCode = "ok"
		qualityStatus = RentalQualityHealthy
	} else if strings.Contains(outText, expectedSum) {
		probe.Verdict = "degraded"
		probe.Score = 60
		probe.ReasonCode = "instruction_drift"
		qualityStatus = RentalQualityDegraded
	} else {
		probe.Verdict = "fail"
		probe.Score = 15
		probe.ReasonCode = "wrong_reasoning_or_model_swap"
		qualityStatus = RentalQualityFailed
		sellerID := acc.SellerUserID
		accID := acc.ID
		_ = s.repo.RecordRiskEvent(ctx, &RentalRiskEvent{
			SellerUserID:    &sellerID,
			RentalAccountID: &accID,
			DispatchID:      dispatchID,
			EventType:       "quality_drop",
			Severity:        "warn",
			Detail:          fmt.Sprintf("probe failed (%s): expected=%s got=%q", probeType, expectedSum, truncateStr(outText, 120)),
		})
	}

	_ = s.repo.RecordQualityProbe(ctx, probe)
	_ = s.repo.UpdateRentalAccountQuality(ctx, acc.ID, qualityStatus, probe.Score, time.Now().UTC())
	s.RefreshLiveAccountRecord(ctx, acc.ID)
	return probe, nil
}

func rentalMaxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func truncateStr(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "..."
}
