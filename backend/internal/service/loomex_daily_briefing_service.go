package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	SettingKeyLoomexDailyBriefingConfigJSON = "loomex_daily_briefing_config_json"

	briefingDefaultScheduleTime  = "08:00"
	briefingDefaultTimezone      = "Asia/Shanghai"
	briefingDefaultAPIBaseURL    = "http://127.0.0.1:8318/v1"
	briefingDefaultFilterModel   = "gemini-2.5-flash"
	briefingDefaultEnrichModel   = "deepseek-chat"
	briefingDefaultMaxItems      = 10
	briefingDefaultMinScore      = 6.5
	briefingDefaultRetentionDays = 30
	briefingDefaultLookbackHours = 36
	briefingLLMTimeout           = 240 * time.Second
	briefingFilterConcurrency    = 3
	briefingEnrichBatchSize      = 5
	briefingEnrichConcurrency    = 3
)

var (
	ErrLoomexBriefingNotFound      = errors.New("daily briefing not found")
	ErrLoomexBriefingAlreadyRun    = errors.New("daily briefing generation is already running")
	ErrLoomexBriefingInvalidConfig = errors.New("invalid daily briefing configuration")
)

type LoomexBriefingRSSFeed struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Profile string `json:"profile"` // tech-news | tech-blog | ai-creator
	Enabled bool   `json:"enabled"`
}

type LoomexBriefingSourcesConfig struct {
	ChinaHotEnabled    bool                    `json:"china_hot_enabled"`
	ChinaHotSources    []string                `json:"china_hot_sources"` // v2ex | juejin | bilibili | baidu | toutiao | zhihu_daily
	HackerNewsEnabled  bool                    `json:"hackernews_enabled"`
	HackerNewsLimit    int                     `json:"hackernews_limit"`
	HackerNewsMinScore int                     `json:"hackernews_min_score"`
	GitHubEnabled      bool                    `json:"github_enabled"`
	GitHubRepos        []string                `json:"github_repos"`
	RSSEnabled         bool                    `json:"rss_enabled"`
	RSSFeeds           []LoomexBriefingRSSFeed `json:"rss_feeds"`
	RedditEnabled      bool                    `json:"reddit_enabled"`
	RedditSubreddits   []string                `json:"reddit_subreddits"`
	TelegramEnabled    bool                    `json:"telegram_enabled"`
	TelegramChannels   []string                `json:"telegram_channels"`
}

type LoomexDailyBriefingConfig struct {
	Enabled       bool                        `json:"enabled"`
	ScheduleTime  string                      `json:"schedule_time"` // HH:MM
	Timezone      string                      `json:"timezone"`
	APIBaseURL    string                      `json:"api_base_url"`
	APIKey        string                      `json:"api_key,omitempty"`
	FilterModel   string                      `json:"filter_model"`
	EnrichModel   string                      `json:"enrich_model"`
	ProxyURL      string                      `json:"proxy_url"`
	MaxItems      int                         `json:"max_items"`
	MinScore      float64                     `json:"min_score"`
	RetentionDays int                         `json:"retention_days"`
	LookbackHours int                         `json:"lookback_hours"`
	CustomPrompt  string                      `json:"custom_prompt"`
	Sources       LoomexBriefingSourcesConfig `json:"sources"`
}

// LoomexDailyBriefingConfigView is returned to admin UI with APIKey masked.
type LoomexDailyBriefingConfigView struct {
	Enabled       bool                        `json:"enabled"`
	ScheduleTime  string                      `json:"schedule_time"`
	Timezone      string                      `json:"timezone"`
	APIBaseURL    string                      `json:"api_base_url"`
	HasAPIKey     bool                        `json:"has_api_key"`
	APIKeyMasked  string                      `json:"api_key_masked"`
	FilterModel   string                      `json:"filter_model"`
	EnrichModel   string                      `json:"enrich_model"`
	ProxyURL      string                      `json:"proxy_url"`
	MaxItems      int                         `json:"max_items"`
	MinScore      float64                     `json:"min_score"`
	RetentionDays int                         `json:"retention_days"`
	LookbackHours int                         `json:"lookback_hours"`
	CustomPrompt  string                      `json:"custom_prompt"`
	Sources       LoomexBriefingSourcesConfig `json:"sources"`
}

// LoomexDailyBriefingConfigUpdateReq allows leaving api_key empty to preserve the stored secret.
type LoomexDailyBriefingConfigUpdateReq struct {
	Enabled       bool                        `json:"enabled"`
	ScheduleTime  string                      `json:"schedule_time"`
	Timezone      string                      `json:"timezone"`
	APIBaseURL    string                      `json:"api_base_url"`
	APIKey        string                      `json:"api_key"`
	ClearAPIKey   bool                        `json:"clear_api_key"`
	FilterModel   string                      `json:"filter_model"`
	EnrichModel   string                      `json:"enrich_model"`
	ProxyURL      string                      `json:"proxy_url"`
	MaxItems      int                         `json:"max_items"`
	MinScore      float64                     `json:"min_score"`
	RetentionDays int                         `json:"retention_days"`
	LookbackHours int                         `json:"lookback_hours"`
	CustomPrompt  string                      `json:"custom_prompt"`
	Sources       LoomexBriefingSourcesConfig `json:"sources"`
}

type LoomexBriefingItem struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Category      string   `json:"category"` // 行业动态 | 工程落地 | 开源热榜 | 模型与研究
	Score         float64  `json:"score"`
	SourceName    string   `json:"source_name"`
	SourceURL     string   `json:"source_url"`
	Summary       string   `json:"summary"`
	WhyItMatters  string   `json:"why_it_matters"`
	Takeaway      string   `json:"takeaway"`
	CommunityBuzz string   `json:"community_buzz,omitempty"`
	AIComment     string   `json:"ai_comment,omitempty"`
	Tags          []string `json:"tags"`
}

type LoomexDailyBriefing struct {
	ID               int64                `json:"id"`
	BriefingDate     string               `json:"briefing_date"`
	Title            string               `json:"title"`
	Overview         string               `json:"overview"`
	ContentMarkdown  string               `json:"content_markdown"`
	Items            []LoomexBriefingItem `json:"items"`
	Tags             []string             `json:"tags"`
	RawCount         int                  `json:"raw_count"`
	SelectedCount    int                  `json:"selected_count"`
	ModelUsed        string               `json:"model_used"`
	PromptTokens     int                  `json:"prompt_tokens"`
	CompletionTokens int                  `json:"completion_tokens"`
	Status           string               `json:"status"`
	PublishedAt      time.Time            `json:"published_at"`
	CreatedAt        time.Time            `json:"created_at"`
	UpdatedAt        time.Time            `json:"updated_at"`
	ReadAt           *time.Time           `json:"read_at,omitempty"`
}

type LoomexDailyBriefingStatus struct {
	Running              bool       `json:"running"`
	Stage                string     `json:"stage"`
	LastRunAt            *time.Time `json:"last_run_at,omitempty"`
	LastSuccessAt        *time.Time `json:"last_success_at,omitempty"`
	LastBriefingDate     string     `json:"last_briefing_date,omitempty"`
	LastError            string     `json:"last_error,omitempty"`
	LastWarnings         []string   `json:"last_warnings,omitempty"`
	LastRawCount         int        `json:"last_raw_count"`
	LastSelectedCount    int        `json:"last_selected_count"`
	LastPromptTokens     int        `json:"last_prompt_tokens"`
	LastCompletionTokens int        `json:"last_completion_tokens"`
}

type LoomexDailyBriefingRepository interface {
	UpsertDailyBriefing(ctx context.Context, b *LoomexDailyBriefing) error
	ListDailyBriefings(ctx context.Context, userID int64, limit int, includeDraft bool) ([]LoomexDailyBriefing, error)
	HasBriefingForDate(ctx context.Context, dateStr string) (bool, error)
	MarkDailyBriefingRead(ctx context.Context, briefingID, userID int64) error
	MarkAllDailyBriefingsRead(ctx context.Context, userID int64) error
	DeleteDailyBriefing(ctx context.Context, id int64) error
	PruneOldDailyBriefings(ctx context.Context, retentionDays int) error
}

type loomexBriefingRuntime struct {
	mu      sync.Mutex
	status  LoomexDailyBriefingStatus
	stopCh  chan struct{}
	stopped bool
}

func DefaultLoomexDailyBriefingConfig() LoomexDailyBriefingConfig {
	return LoomexDailyBriefingConfig{
		Enabled:       false,
		ScheduleTime:  briefingDefaultScheduleTime,
		Timezone:      briefingDefaultTimezone,
		APIBaseURL:    briefingDefaultAPIBaseURL,
		FilterModel:   briefingDefaultFilterModel,
		EnrichModel:   briefingDefaultEnrichModel,
		MaxItems:      briefingDefaultMaxItems,
		MinScore:      briefingDefaultMinScore,
		RetentionDays: briefingDefaultRetentionDays,
		LookbackHours: briefingDefaultLookbackHours,
		CustomPrompt:  "50% 互联网摸鱼吃瓜（大厂八卦、职场热议、V2EX 神帖、数码翻车、游戏与全网热梗）+ 50% 精选 AI 大新闻与好玩实用的开源工具；过滤枯燥纯学术论文、官话通稿与营销水文。",
		Sources: LoomexBriefingSourcesConfig{
			ChinaHotEnabled:    true,
			ChinaHotSources:    []string{"v2ex", "juejin", "bilibili", "baidu", "toutiao", "zhihu_daily"},
			HackerNewsEnabled:  true,
			HackerNewsLimit:    15,
			HackerNewsMinScore: 120,
			GitHubEnabled:      true,
			GitHubRepos: []string{
				"openai/codex",
				"anthropics/claude-code",
				"astral-sh/uv",
			},
			RSSEnabled: true,
			RSSFeeds: []LoomexBriefingRSSFeed{
				{Name: "IT之家", URL: "https://www.ithome.com/rss/", Profile: "moyu", Enabled: true},
				{Name: "虎嗅", URL: "https://www.huxiu.com/rss/0.xml", Profile: "moyu", Enabled: true},
				{Name: "少数派", URL: "https://sspai.com/feed", Profile: "moyu", Enabled: true},
				{Name: "爱范儿", URL: "https://www.ifanr.com/feed", Profile: "moyu", Enabled: true},
				{Name: "机核", URL: "https://www.gcores.com/rss", Profile: "gaming", Enabled: true},
				{Name: "阮一峰的网络日志", URL: "https://www.ruanyifeng.com/blog/atom.xml", Profile: "tech-blog", Enabled: true},
				{Name: "OpenAI News", URL: "https://openai.com/news/rss.xml", Profile: "tech-news", Enabled: true},
				{Name: "Simon Willison", URL: "https://simonwillison.net/atom/everything/", Profile: "tech-blog", Enabled: true},
			},
			RedditEnabled:    false,
			RedditSubreddits: []string{"LocalLLaMA"},
			TelegramEnabled:  true,
			TelegramChannels: []string{"zaihuapd"},
		},
	}
}

func maskSecretForBriefing(secret string) string {
	s := strings.TrimSpace(secret)
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return "****"
	}
	return s[:4] + "••••" + s[len(s)-4:]
}

func normalizeBriefingConfig(cfg LoomexDailyBriefingConfig) LoomexDailyBriefingConfig {
	def := DefaultLoomexDailyBriefingConfig()
	cfg.ScheduleTime = strings.TrimSpace(cfg.ScheduleTime)
	if _, _, err := parseScheduleHHMM(cfg.ScheduleTime); err != nil {
		cfg.ScheduleTime = def.ScheduleTime
	}
	cfg.Timezone = strings.TrimSpace(cfg.Timezone)
	if cfg.Timezone == "" {
		cfg.Timezone = def.Timezone
	}
	if _, err := time.LoadLocation(cfg.Timezone); err != nil {
		cfg.Timezone = def.Timezone
	}
	cfg.APIBaseURL = strings.TrimRight(strings.TrimSpace(cfg.APIBaseURL), "/")
	if cfg.APIBaseURL == "" {
		cfg.APIBaseURL = def.APIBaseURL
	}
	cfg.FilterModel = strings.TrimSpace(cfg.FilterModel)
	if cfg.FilterModel == "" {
		cfg.FilterModel = def.FilterModel
	}
	cfg.EnrichModel = strings.TrimSpace(cfg.EnrichModel)
	cfg.ProxyURL = strings.TrimSpace(cfg.ProxyURL)
	if cfg.MaxItems < 3 {
		cfg.MaxItems = 3
	}
	if cfg.MaxItems > 20 {
		cfg.MaxItems = 20
	}
	if cfg.MinScore < 1.0 {
		cfg.MinScore = 1.0
	}
	if cfg.MinScore > 9.5 {
		cfg.MinScore = 9.5
	}
	if cfg.RetentionDays < 7 {
		cfg.RetentionDays = 7
	}
	if cfg.RetentionDays > 180 {
		cfg.RetentionDays = 180
	}
	if cfg.LookbackHours < 12 {
		cfg.LookbackHours = 12
	}
	if cfg.LookbackHours > 72 {
		cfg.LookbackHours = 72
	}
	if cfg.Sources.HackerNewsLimit <= 0 {
		cfg.Sources.HackerNewsLimit = def.Sources.HackerNewsLimit
	}
	if cfg.Sources.HackerNewsLimit > 50 {
		cfg.Sources.HackerNewsLimit = 50
	}
	if cfg.Sources.HackerNewsMinScore <= 0 {
		cfg.Sources.HackerNewsMinScore = def.Sources.HackerNewsMinScore
	}
	if cfg.Sources.ChinaHotSources == nil {
		cfg.Sources.ChinaHotSources = []string{}
	}
	if cfg.Sources.GitHubRepos == nil {
		cfg.Sources.GitHubRepos = []string{}
	}
	if cfg.Sources.RSSFeeds == nil {
		cfg.Sources.RSSFeeds = []LoomexBriefingRSSFeed{}
	}
	if cfg.Sources.RedditSubreddits == nil {
		cfg.Sources.RedditSubreddits = []string{}
	}
	if cfg.Sources.TelegramChannels == nil {
		cfg.Sources.TelegramChannels = []string{}
	}
	return cfg
}

func parseScheduleHHMM(raw string) (int, int, error) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid HH:MM")
	}
	var h, m int
	if _, err := fmt.Sscanf(parts[0], "%d", &h); err != nil || h < 0 || h > 23 {
		return 0, 0, fmt.Errorf("invalid hour")
	}
	if _, err := fmt.Sscanf(parts[1], "%d", &m); err != nil || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("invalid minute")
	}
	return h, m, nil
}

func (s *LoomexAgentService) briefingRepo() LoomexDailyBriefingRepository {
	if s == nil || s.repo == nil {
		return nil
	}
	r, _ := s.repo.(LoomexDailyBriefingRepository)
	return r
}

func (s *LoomexAgentService) getBriefingRuntime() *loomexBriefingRuntime {
	s.briefingOnce.Do(func() {
		s.briefingState = &loomexBriefingRuntime{
			stopCh: make(chan struct{}),
		}
		if s.briefingRepo() != nil && s.settingRepo != nil {
			go s.runDailyBriefingScheduler(s.briefingState)
		}
	})
	return s.briefingState
}

func (s *LoomexAgentService) runDailyBriefingScheduler(rt *loomexBriefingRuntime) {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-rt.stopCh:
			return
		case <-ticker.C:
			s.maybeRunScheduledBriefing()
		}
	}
}

func (s *LoomexAgentService) maybeRunScheduledBriefing() {
	repo := s.briefingRepo()
	if repo == nil || s.settingRepo == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	cfg := s.getDailyBriefingConfigInternal(ctx)
	cancel()

	if !cfg.Enabled || strings.TrimSpace(cfg.APIKey) == "" {
		return
	}
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	nowLocal := time.Now().In(loc)
	targetH, targetM, err := parseScheduleHHMM(cfg.ScheduleTime)
	if err != nil {
		return
	}
	// Only run once current local time has reached scheduled HH:MM
	if nowLocal.Hour() < targetH || (nowLocal.Hour() == targetH && nowLocal.Minute() < targetM) {
		return
	}
	todayStr := nowLocal.Format("2006-01-02")
	checkCtx, checkCancel := context.WithTimeout(context.Background(), 10*time.Second)
	exists, err := repo.HasBriefingForDate(checkCtx, todayStr)
	checkCancel()
	if err != nil || exists {
		return
	}
	_, _ = s.TriggerDailyBriefingGeneration(context.Background(), todayStr)
}

func (s *LoomexAgentService) getDailyBriefingConfigInternal(ctx context.Context) LoomexDailyBriefingConfig {
	def := DefaultLoomexDailyBriefingConfig()
	if s == nil || s.settingRepo == nil {
		return def
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyLoomexDailyBriefingConfigJSON)
	if err != nil || strings.TrimSpace(raw) == "" {
		return def
	}
	var stored LoomexDailyBriefingConfig
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return def
	}
	return normalizeBriefingConfig(stored)
}

func (s *LoomexAgentService) GetDailyBriefingConfigView(ctx context.Context) LoomexDailyBriefingConfigView {
	_ = s.getBriefingRuntime()
	cfg := s.getDailyBriefingConfigInternal(ctx)
	return LoomexDailyBriefingConfigView{
		Enabled:       cfg.Enabled,
		ScheduleTime:  cfg.ScheduleTime,
		Timezone:      cfg.Timezone,
		APIBaseURL:    cfg.APIBaseURL,
		HasAPIKey:     strings.TrimSpace(cfg.APIKey) != "",
		APIKeyMasked:  maskSecretForBriefing(cfg.APIKey),
		FilterModel:   cfg.FilterModel,
		EnrichModel:   cfg.EnrichModel,
		ProxyURL:      cfg.ProxyURL,
		MaxItems:      cfg.MaxItems,
		MinScore:      cfg.MinScore,
		RetentionDays: cfg.RetentionDays,
		LookbackHours: cfg.LookbackHours,
		CustomPrompt:  cfg.CustomPrompt,
		Sources:       cfg.Sources,
	}
}

func (s *LoomexAgentService) UpdateDailyBriefingConfig(
	ctx context.Context,
	req LoomexDailyBriefingConfigUpdateReq,
) (LoomexDailyBriefingConfigView, error) {
	_ = s.getBriefingRuntime()
	if s == nil || s.settingRepo == nil {
		return LoomexDailyBriefingConfigView{}, ErrLoomexBriefingInvalidConfig
	}
	if _, _, err := parseScheduleHHMM(req.ScheduleTime); err != nil {
		return LoomexDailyBriefingConfigView{}, fmt.Errorf("%w: schedule_time must be HH:MM", ErrLoomexBriefingInvalidConfig)
	}
	prev := s.getDailyBriefingConfigInternal(ctx)
	apiKey := prev.APIKey
	if req.ClearAPIKey {
		apiKey = ""
	} else if trimmed := strings.TrimSpace(req.APIKey); trimmed != "" {
		apiKey = trimmed
	}

	next := normalizeBriefingConfig(LoomexDailyBriefingConfig{
		Enabled:       req.Enabled,
		ScheduleTime:  req.ScheduleTime,
		Timezone:      req.Timezone,
		APIBaseURL:    req.APIBaseURL,
		APIKey:        apiKey,
		FilterModel:   req.FilterModel,
		EnrichModel:   req.EnrichModel,
		ProxyURL:      req.ProxyURL,
		MaxItems:      req.MaxItems,
		MinScore:      req.MinScore,
		RetentionDays: req.RetentionDays,
		LookbackHours: req.LookbackHours,
		CustomPrompt:  strings.TrimSpace(req.CustomPrompt),
		Sources:       req.Sources,
	})

	encoded, err := json.Marshal(next)
	if err != nil {
		return LoomexDailyBriefingConfigView{}, err
	}
	if err := s.settingRepo.Set(ctx, SettingKeyLoomexDailyBriefingConfigJSON, string(encoded)); err != nil {
		return LoomexDailyBriefingConfigView{}, err
	}
	return s.GetDailyBriefingConfigView(ctx), nil
}

func (s *LoomexAgentService) GetDailyBriefingStatus() LoomexDailyBriefingStatus {
	rt := s.getBriefingRuntime()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	cp := rt.status
	if rt.status.LastWarnings != nil {
		cp.LastWarnings = append([]string(nil), rt.status.LastWarnings...)
	}
	return cp
}

func (s *LoomexAgentService) ListDailyBriefings(
	ctx context.Context,
	userID int64,
	limit int,
	includeDraft bool,
) ([]LoomexDailyBriefing, error) {
	_ = s.getBriefingRuntime()
	repo := s.briefingRepo()
	if repo == nil {
		return []LoomexDailyBriefing{}, nil
	}
	return repo.ListDailyBriefings(ctx, userID, limit, includeDraft)
}

func (s *LoomexAgentService) MarkDailyBriefingRead(ctx context.Context, briefingID, userID int64) error {
	repo := s.briefingRepo()
	if repo == nil {
		return nil
	}
	return repo.MarkDailyBriefingRead(ctx, briefingID, userID)
}

func (s *LoomexAgentService) MarkAllDailyBriefingsRead(ctx context.Context, userID int64) error {
	repo := s.briefingRepo()
	if repo == nil {
		return nil
	}
	return repo.MarkAllDailyBriefingsRead(ctx, userID)
}

func (s *LoomexAgentService) DeleteDailyBriefing(ctx context.Context, id int64) error {
	repo := s.briefingRepo()
	if repo == nil {
		return ErrLoomexBriefingNotFound
	}
	return repo.DeleteDailyBriefing(ctx, id)
}

// TriggerDailyBriefingGeneration launches a background briefing run and immediately returns current status.
func (s *LoomexAgentService) TriggerDailyBriefingGeneration(
	ctx context.Context,
	dateOverride string,
) (LoomexDailyBriefingStatus, error) {
	rt := s.getBriefingRuntime()
	cfg := s.getDailyBriefingConfigInternal(ctx)
	if strings.TrimSpace(cfg.APIKey) == "" {
		return s.GetDailyBriefingStatus(), fmt.Errorf("%w: 请先配置每日简讯使用的 API Key", ErrLoomexBriefingInvalidConfig)
	}

	rt.mu.Lock()
	if rt.status.Running {
		st := rt.status
		rt.mu.Unlock()
		return st, ErrLoomexBriefingAlreadyRun
	}
	now := time.Now().UTC()
	rt.status.Running = true
	rt.status.Stage = "正在并发抓取全网信源…"
	rt.status.LastRunAt = &now
	rt.status.LastError = ""
	rt.status.LastWarnings = nil
	st := rt.status
	rt.mu.Unlock()

	go s.executeDailyBriefingPipeline(rt, cfg, dateOverride)
	return st, nil
}

func (s *LoomexAgentService) executeDailyBriefingPipeline(
	rt *loomexBriefingRuntime,
	cfg LoomexDailyBriefingConfig,
	dateOverride string,
) {
	setStage := func(stage string) {
		rt.mu.Lock()
		rt.status.Stage = stage
		rt.mu.Unlock()
	}
	finishErr := func(err error, warnings []string) {
		rt.mu.Lock()
		rt.status.Running = false
		rt.status.Stage = "failed"
		rt.status.LastError = err.Error()
		rt.status.LastWarnings = warnings
		rt.mu.Unlock()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()

	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	briefingDate := strings.TrimSpace(dateOverride)
	if briefingDate == "" {
		briefingDate = time.Now().In(loc).Format("2006-01-02")
	}

	// Stage 1: Fetch multi-source candidates
	candidates, warnings := fetchAllBriefingCandidates(ctx, cfg)
	if len(candidates) == 0 {
		finishErr(fmt.Errorf("未抓取到任何候选资讯（%s）", strings.Join(warnings, "; ")), warnings)
		return
	}

	totalPromptTokens := 0
	totalCompletionTokens := 0

	// Stage 2: Score, filter & cross-source topic deduplication (filter_model)
	setStage(fmt.Sprintf("已抓取 %d 条原始素材，正在 AI 评分筛选与主题去重…", len(candidates)))
	scored, pTok1, cTok1, err := scoreAndDedupBriefingCandidates(ctx, cfg, candidates)
	totalPromptTokens += pTok1
	totalCompletionTokens += cTok1
	if err != nil {
		finishErr(fmt.Errorf("AI 筛选打分失败: %w", err), warnings)
		return
	}
	if len(scored) == 0 {
		finishErr(errors.New("所有候选资讯均未达到入围分数红线，可适当降低最低分阈值后重试"), warnings)
		return
	}

	// Stage 3: Deep Horizon-style enrichment in concurrent 5-item batches + daily overview (enrich_model)
	setStage(fmt.Sprintf("已入围 %d 条高价值情报，正在并发深度拆解（0/%d）…", len(scored), len(scored)))
	enrichModel := cfg.EnrichModel
	if enrichModel == "" {
		enrichModel = cfg.FilterModel
	}
	overview, items, pTok2, cTok2, err := enrichBriefingItems(
		ctx,
		cfg,
		enrichModel,
		briefingDate,
		scored,
		func(doneCount, totalCount int) {
			setStage(fmt.Sprintf("正在并发深度拆解情报（已完成 %d/%d）…", doneCount, totalCount))
		},
	)
	totalPromptTokens += pTok2
	totalCompletionTokens += cTok2
	if err != nil {
		finishErr(fmt.Errorf("AI 深度拆解失败: %w", err), warnings)
		return
	}

	// Stage 4: Render polished Markdown & persist
	setStage("正在排版并发布今日简讯…")
	tags := collectTopBriefingTags(items)
	hasMoyu := false
	for _, sc := range scored {
		if sc.Candidate.Bucket == "moyu" {
			hasMoyu = true
			break
		}
	}
	title := fmt.Sprintf("%s AI 与工程每日简讯", briefingDate)
	if hasMoyu {
		title = fmt.Sprintf("%s 摸鱼吃瓜与 AI 每日简讯", briefingDate)
	}
	markdown := renderBriefingMarkdown(title, briefingDate, overview, items)

	modelUsed := cfg.FilterModel
	if enrichModel != cfg.FilterModel {
		modelUsed = cfg.FilterModel + " + " + enrichModel
	}

	record := &LoomexDailyBriefing{
		BriefingDate:     briefingDate,
		Title:            title,
		Overview:         overview,
		ContentMarkdown:  markdown,
		Items:            items,
		Tags:             tags,
		RawCount:         len(candidates),
		SelectedCount:    len(items),
		ModelUsed:        modelUsed,
		PromptTokens:     totalPromptTokens,
		CompletionTokens: totalCompletionTokens,
		Status:           "published",
		PublishedAt:      time.Now().UTC(),
	}

	if repo := s.briefingRepo(); repo != nil {
		if err := repo.UpsertDailyBriefing(ctx, record); err != nil {
			finishErr(fmt.Errorf("保存简讯到数据库失败: %w", err), warnings)
			return
		}
		_ = repo.PruneOldDailyBriefings(ctx, cfg.RetentionDays)
	}

	doneAt := time.Now().UTC()
	rt.mu.Lock()
	rt.status.Running = false
	rt.status.Stage = "completed"
	rt.status.LastSuccessAt = &doneAt
	rt.status.LastBriefingDate = briefingDate
	rt.status.LastError = ""
	rt.status.LastWarnings = warnings
	rt.status.LastRawCount = len(candidates)
	rt.status.LastSelectedCount = len(items)
	rt.status.LastPromptTokens = totalPromptTokens
	rt.status.LastCompletionTokens = totalCompletionTokens
	rt.mu.Unlock()
}

type scoredCandidate struct {
	Candidate rawBriefingCandidate
	Score     float64
	Category  string
	Reason    string
}

func scoreAndDedupBriefingCandidates(
	ctx context.Context,
	cfg LoomexDailyBriefingConfig,
	candidates []rawBriefingCandidate,
) ([]scoredCandidate, int, int, error) {
	byID := make(map[string]rawBriefingCandidate, len(candidates))
	for _, c := range candidates {
		byID[c.ID] = c
	}

	const batchSize = 30
	var batches [][]rawBriefingCandidate
	for start := 0; start < len(candidates); start += batchSize {
		end := min(start+batchSize, len(candidates))
		batches = append(batches, candidates[start:end])
	}

	systemPrompt := `你是懂技术也懂互联网热梗的资深主编，为上班喝咖啡刷手机的程序员和互联网人挑选「最下饭、最有聊、最值得一看」的每日简讯。
请对以下候选逐条打分（0~10分，支持小数）并归类，同时严格去重：
1. 【优先高分】：
   - 互联网摸鱼吃瓜：大厂八卦/翻车/互撕、程序员职场热议与吐槽、V2EX/B站高热讨论、数码游戏爆梗、全网引发热议的社会与科技大事件；
   - 精选 AI 与好玩工具：真正让人想试一试的 AI 新模型/新功能、爆火好玩开源项目、省时效率神器与一线踩坑干货；
2. 【明确降权/过滤】：枯燥纯学术论文推导、官话套话通稿、无聊明星绯闻水贴、标题党软文一律打低分（<5 分）；
3. 多条候选讲同一事件时，只保留信息量最全的一条，其余标记 duplicate=true；
4. 【商业合规红线 · 必须严格遵守】严禁收录任何第三方 API 中转站、API 聚合代理平台、低价/免费 API 渠道、白嫖公益站、账号拼车合租、镜像站、返佣推广或竞品代充/优惠活动；命中红线一律打 0 分并标 duplicate=true；
5. 分类（category）仅限以下 8 项之一：
   - 摸鱼吃瓜向：「大厂吃瓜」「职场热议」「互联网热点」「数码与游戏」
   - AI 与工具向：「AI 大新闻」「好玩开源」「效率工具」「工程实践」
6. 仅输出严格 JSON，不要包含 Markdown 代码块之外的多余解释，格式为：
{"items":[{"id":"c1","score":8.6,"category":"大厂吃瓜","duplicate":false,"reason":"一句话挑选理由"}]}`
	if cfg.CustomPrompt != "" {
		systemPrompt += "\n主编额外关注偏好：" + cfg.CustomPrompt
	}

	var (
		mu            sync.Mutex
		allScored     []scoredCandidate
		promptTotal   int64
		completeTotal int64
		firstErr      error
		successCount  int
		wg            sync.WaitGroup
		sem           = make(chan struct{}, briefingFilterConcurrency)
	)

	for _, b := range batches {
		wg.Add(1)
		go func(batch []rawBriefingCandidate) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			var sb strings.Builder
			sb.WriteString("候选列表：\n")
			for _, c := range batch {
				sb.WriteString(fmt.Sprintf("- [%s] (%s | %s) %s\n", c.ID, c.SourceName, c.Engagement, c.Title))
				if c.Snippet != "" {
					sb.WriteString("  摘要: " + cleanBriefingText(c.Snippet, 260) + "\n")
				}
			}

			reply, pTok, cTok, err := callBriefingLLM(ctx, cfg.APIBaseURL, cfg.APIKey, cfg.FilterModel, systemPrompt, sb.String(), 2400)
			atomic.AddInt64(&promptTotal, int64(pTok))
			atomic.AddInt64(&completeTotal, int64(cTok))
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}

			var parsed struct {
				Items []struct {
					ID        string  `json:"id"`
					Score     float64 `json:"score"`
					Category  string  `json:"category"`
					Duplicate bool    `json:"duplicate"`
					Reason    string  `json:"reason"`
				} `json:"items"`
			}
			if err := json.Unmarshal([]byte(extractJSONObject(reply)), &parsed); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("解析筛选 JSON 失败: %w", err)
				}
				mu.Unlock()
				return
			}

			localScored := make([]scoredCandidate, 0, len(parsed.Items))
			for _, it := range parsed.Items {
				if it.Duplicate || it.Score < cfg.MinScore {
					continue
				}
				orig, ok := byID[it.ID]
				if !ok {
					continue
				}
				cat := strings.TrimSpace(it.Category)
				if cat == "" {
					cat = "行业动态"
				}
				localScored = append(localScored, scoredCandidate{
					Candidate: orig,
					Score:     it.Score,
					Category:  cat,
					Reason:    strings.TrimSpace(it.Reason),
				})
			}

			mu.Lock()
			successCount++
			allScored = append(allScored, localScored...)
			mu.Unlock()
		}(b)
	}
	wg.Wait()

	if successCount == 0 && firstErr != nil {
		return nil, int(promptTotal), int(completeTotal), firstErr
	}

	sort.SliceStable(allScored, func(i, j int) bool {
		return allScored[i].Score > allScored[j].Score
	})

	// Enforce 50/50 balanced selection when both moyu and ai-tech candidates pass the threshold.
	var moyuScored, techScored []scoredCandidate
	for _, sc := range allScored {
		if sc.Candidate.Bucket == "moyu" {
			moyuScored = append(moyuScored, sc)
		} else {
			techScored = append(techScored, sc)
		}
	}
	if len(moyuScored) > 0 && len(techScored) > 0 && len(allScored) > cfg.MaxItems {
		moyuQuota := cfg.MaxItems / 2
		techQuota := cfg.MaxItems - moyuQuota
		takeMoyu := min(len(moyuScored), moyuQuota)
		takeTech := min(len(techScored), techQuota)
		// Backfill remaining slots if one bucket had fewer items than its half-quota.
		rem := cfg.MaxItems - (takeMoyu + takeTech)
		if rem > 0 && takeMoyu < len(moyuScored) {
			extra := min(rem, len(moyuScored)-takeMoyu)
			takeMoyu += extra
			rem -= extra
		}
		if rem > 0 && takeTech < len(techScored) {
			extra := min(rem, len(techScored)-takeTech)
			takeTech += extra
		}
		// Interleave moyu and ai-tech items so the reading flow alternates naturally.
		mixed := make([]scoredCandidate, 0, takeMoyu+takeTech)
		maxPick := max(takeMoyu, takeTech)
		for i := 0; i < maxPick; i++ {
			if i < takeMoyu {
				mixed = append(mixed, moyuScored[i])
			}
			if i < takeTech {
				mixed = append(mixed, techScored[i])
			}
		}
		return mixed, int(promptTotal), int(completeTotal), nil
	}

	if len(allScored) > cfg.MaxItems {
		allScored = allScored[:cfg.MaxItems]
	}
	return allScored, int(promptTotal), int(completeTotal), nil
}

func enrichBriefingItems(
	ctx context.Context,
	cfg LoomexDailyBriefingConfig,
	model string,
	briefingDate string,
	selected []scoredCandidate,
	onProgress func(doneCount, totalCount int),
) (string, []LoomexBriefingItem, int, int, error) {
	systemPrompt := `你是全网最懂互联网热梗、说话直爽接地气的「摸鱼吃瓜 + AI 科技课代表」，专门给上班喝咖啡的程序员和打工人写 2 分钟就能刷完的每日简讯。
写作风格要求（非常重要）：
1. 【轻松网感 + 说人话】：标题有网感、直击爽点或槽点（拒绝翻译腔、拒绝公文体、拒绝枯燥周报味，也不要低俗造谣）；
2. 【分类对味拆解】：
   - 摸鱼吃瓜类（「大厂吃瓜 / 职场热议 / 互联网热点 / 数码与游戏」）：summary 讲清这瓜怎么来的（2~3 句），why_it_matters 点破背后潜台词/为什么全网炸锅，takeaway 给打工人一句清醒建议或避坑提醒，community_buzz 提炼 V 友/评论区最扎心或最搞笑的网友神评；
   - AI 与工具类（「AI 大新闻 / 好玩开源 / 效率工具 / 工程实践」）：summary 一句话说清它能干嘛/牛在哪，why_it_matters 说清值不值得追，takeaway 给出一句落地/尝鲜实操建议，community_buzz 提炼社区真实口碑与槽点；
3. 【AI 毒舌锐评（ai_comment）】：每条必须写 1~2 句犀利、好笑、有记忆点、克制毒舌的一针见血神评，读完让人会心一笑；
4. 【商业合规红线】严禁在任何字段中推荐、提及或引导第三方 API 中转站、聚合代理商、低价渠道、白嫖公益站、账号拼车/镜像站或带返佣参数的链接；如发现某条素材实质为第三方 API 渠道/代理推广，直接丢弃不要输出该条；
5. 顶部给出一段 80~140 字轻松早报口吻的本批导语（overview）；
6. 仅输出严格 JSON，格式如下：
{
  "overview": "早安打工人，今天这几个瓜和新玩具够喝两杯美式了……",
  "items": [
    {
      "id": "c1",
      "title": "说人话、有网感的精炼中文标题",
      "category": "大厂吃瓜",
      "score": 8.8,
      "summary": "来龙去脉与核心事实（2~3 句，紧凑好读）",
      "why_it_matters": "为什么火 / 吃瓜看点与行业潜台词",
      "takeaway": "打工人参考 / 上手尝鲜建议",
      "community_buzz": "网友神评与社区真实风向",
      "ai_comment": "1~2 句犀利幽默的 AI 毒舌锐评",
      "tags": ["大厂八卦", "职场"]
    }
  ]
}`

	byID := make(map[string]scoredCandidate, len(selected))
	for _, sc := range selected {
		byID[sc.Candidate.ID] = sc
	}

	var batches [][]scoredCandidate
	for start := 0; start < len(selected); start += briefingEnrichBatchSize {
		end := min(start+briefingEnrichBatchSize, len(selected))
		batches = append(batches, selected[start:end])
	}

	type batchOut struct {
		overview string
		items    []LoomexBriefingItem
	}
	results := make([]batchOut, len(batches))

	var (
		mu            sync.Mutex
		promptTotal   int64
		completeTotal int64
		doneItems     int64
		firstErr      error
		successCount  int
		wg            sync.WaitGroup
		sem           = make(chan struct{}, briefingEnrichConcurrency)
	)

	for batchIdx, b := range batches {
		wg.Add(1)
		go func(idx int, batch []scoredCandidate) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			var sb strings.Builder
			sb.WriteString(fmt.Sprintf("日期：%s\n本批入围素材（共 %d 条）：\n\n", briefingDate, len(batch)))
			for _, sc := range batch {
				sb.WriteString(fmt.Sprintf(
					"### [%s] %s\n- 来源: %s (%s)\n- 链接: %s\n- 初评: %.1f 分 · %s · %s\n- 原文摘要: %s\n\n",
					sc.Candidate.ID,
					sc.Candidate.Title,
					sc.Candidate.SourceName,
					sc.Candidate.Engagement,
					sc.Candidate.URL,
					sc.Score,
					sc.Category,
					sc.Reason,
					sc.Candidate.Snippet,
				))
			}

			reply, pTok, cTok, err := callBriefingLLM(ctx, cfg.APIBaseURL, cfg.APIKey, model, systemPrompt, sb.String(), 4096)
			atomic.AddInt64(&promptTotal, int64(pTok))
			atomic.AddInt64(&completeTotal, int64(cTok))
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}

			var parsed struct {
				Overview string               `json:"overview"`
				Items    []LoomexBriefingItem `json:"items"`
			}
			if err := json.Unmarshal([]byte(extractJSONObject(reply)), &parsed); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("解析深度拆解 JSON 失败: %w", err)
				}
				mu.Unlock()
				return
			}

			cleaned := make([]LoomexBriefingItem, 0, len(parsed.Items))
			for j, it := range parsed.Items {
				if sc, ok := byID[it.ID]; ok {
					if it.SourceName == "" {
						it.SourceName = sc.Candidate.SourceName
					}
					if it.SourceURL == "" {
						it.SourceURL = sc.Candidate.URL
					}
					if it.Score <= 0 {
						it.Score = sc.Score
					}
					if it.Category == "" {
						it.Category = sc.Category
					}
				}
				if it.ID == "" {
					it.ID = fmt.Sprintf("item-%d-%d", idx+1, j+1)
				}
				if it.Tags == nil {
					it.Tags = []string{}
				}
				// Final safety guard: strip any output item mentioning competing API relays / cheap proxy channels
				combinedOut := strings.Join([]string{
					it.Summary,
					it.WhyItMatters,
					it.Takeaway,
					it.CommunityBuzz,
					it.AIComment,
				}, " ")
				if isCompetitorOrRelayPromo(it.Title, combinedOut, it.SourceURL) {
					continue
				}
				cleaned = append(cleaned, it)
			}

			mu.Lock()
			successCount++
			results[idx] = batchOut{
				overview: strings.TrimSpace(parsed.Overview),
				items:    cleaned,
			}
			mu.Unlock()

			completed := int(atomic.AddInt64(&doneItems, int64(len(batch))))
			if onProgress != nil {
				onProgress(min(completed, len(selected)), len(selected))
			}
		}(batchIdx, b)
	}
	wg.Wait()

	if successCount == 0 && firstErr != nil {
		return "", nil, int(promptTotal), int(completeTotal), firstErr
	}

	items := make([]LoomexBriefingItem, 0, len(selected))
	var batchOverviews []string
	for _, r := range results {
		if r.overview != "" {
			batchOverviews = append(batchOverviews, r.overview)
		}
		items = append(items, r.items...)
	}
	if len(items) == 0 {
		return "", nil, int(promptTotal), int(completeTotal), errors.New("深度拆解未返回有效情报条目")
	}

	// Sort final items by score descending for consistent top-headline presentation
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].Score > items[j].Score
	})

	overview := ""
	if len(batches) == 1 && len(batchOverviews) > 0 {
		overview = batchOverviews[0]
	} else {
		// Synthesize a crisp 120~180-char unified daily overview using the fast filter model
		var sumBuf strings.Builder
		sumBuf.WriteString(fmt.Sprintf("今日（%s）精选 %d 条情报标题与摘要：\n", briefingDate, len(items)))
		for i, it := range items {
			sumBuf.WriteString(fmt.Sprintf("%d. [%s] %s：%s\n", i+1, it.Category, it.Title, cleanBriefingText(it.Summary, 100)))
		}
		ovPrompt := "你是全网最懂热梗的科技与摸鱼早报主编。请将以下今日精选条目串联成一段 120~180 字轻松好读、带点网感的中文「今日 2 分钟速览」早报导语，同时勾起读者对今天最炸裂的瓜和最值得一试的 AI 新工具的好奇心。仅输出纯文本导语，不要加标题、不要分点、不要提及第三方 API 中转站或优惠渠道。"
		if synth, pTok, cTok, err := callBriefingLLM(ctx, cfg.APIBaseURL, cfg.APIKey, cfg.FilterModel, ovPrompt, sumBuf.String(), 400); err == nil {
			atomic.AddInt64(&promptTotal, int64(pTok))
			atomic.AddInt64(&completeTotal, int64(cTok))
			if cleanSynth := strings.TrimSpace(synth); cleanSynth != "" && !isCompetitorOrRelayPromo(cleanSynth, "", "") {
				overview = cleanSynth
			}
		}
		if overview == "" && len(batchOverviews) > 0 {
			overview = batchOverviews[0]
		}
	}

	return strings.TrimSpace(overview), items, int(promptTotal), int(completeTotal), nil
}

func callBriefingLLM(
	ctx context.Context,
	apiBaseURL string,
	apiKey string,
	model string,
	systemPrompt string,
	userPrompt string,
	maxTokens int,
) (string, int, int, error) {
	base := strings.TrimRight(strings.TrimSpace(apiBaseURL), "/")
	endpoint := base + "/chat/completions"
	payload := map[string]any{
		"model":          model,
		"temperature":    0.3,
		"max_tokens":     maxTokens,
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", 0, 0, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", 0, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream, application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))

	client := &http.Client{Timeout: briefingLLMTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, 0, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 280 {
			msg = msg[:280] + "…"
		}
		if resp.StatusCode == http.StatusUnauthorized && strings.Contains(msg, "INVALID_API_KEY") {
			return "", 0, 0, fmt.Errorf("LLM HTTP 401: %s（请确认 API Key 为当前中转站有效的 sk-... 密钥并在下方重新粘贴保存）", msg)
		}
		return "", 0, 0, fmt.Errorf("LLM HTTP %d: %s", resp.StatusCode, msg)
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/event-stream") {
		var (
			contentBuf       strings.Builder
			promptTokens     int
			completionTokens int
		)
		scanner := bufio.NewScanner(io.LimitReader(resp.Body, 8*1024*1024))
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, ":") || !strings.HasPrefix(line, "data:") {
				continue
			}
			dataStr := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if dataStr == "" || dataStr == "[DONE]" {
				continue
			}
			var chunk struct {
				Choices []struct {
					Delta struct {
						Content string `json:"content"`
					} `json:"delta"`
					Message struct {
						Content string `json:"content"`
					} `json:"message"`
				} `json:"choices"`
				Usage *struct {
					PromptTokens     int `json:"prompt_tokens"`
					CompletionTokens int `json:"completion_tokens"`
				} `json:"usage"`
			}
			if err := json.Unmarshal([]byte(dataStr), &chunk); err != nil {
				continue
			}
			if chunk.Usage != nil {
				if chunk.Usage.PromptTokens > 0 {
					promptTokens = chunk.Usage.PromptTokens
				}
				if chunk.Usage.CompletionTokens > 0 {
					completionTokens = chunk.Usage.CompletionTokens
				}
			}
			for _, ch := range chunk.Choices {
				if ch.Delta.Content != "" {
					contentBuf.WriteString(ch.Delta.Content)
				} else if ch.Message.Content != "" {
					contentBuf.WriteString(ch.Message.Content)
				}
			}
		}
		if scanErr := scanner.Err(); scanErr != nil && contentBuf.Len() == 0 {
			return "", promptTokens, completionTokens, scanErr
		}
		finalText := strings.TrimSpace(contentBuf.String())
		if finalText == "" {
			return "", promptTokens, completionTokens, errors.New("LLM 流式返回空内容")
		}
		return finalText, promptTokens, completionTokens, nil
	}

	// Fallback: standard non-streaming JSON response
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return "", 0, 0, err
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", 0, 0, err
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", parsed.Usage.PromptTokens, parsed.Usage.CompletionTokens, errors.New("LLM 返回空内容")
	}
	return parsed.Choices[0].Message.Content, parsed.Usage.PromptTokens, parsed.Usage.CompletionTokens, nil
}

func extractJSONObject(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if idx := strings.Index(s, "\n"); idx >= 0 {
			s = s[idx+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	s = strings.TrimSpace(s)
	first := strings.IndexByte(s, '{')
	last := strings.LastIndexByte(s, '}')
	if first >= 0 && last > first {
		return s[first : last+1]
	}
	return s
}

func collectTopBriefingTags(items []LoomexBriefingItem) []string {
	counts := make(map[string]int)
	for _, it := range items {
		for _, t := range it.Tags {
			trimmed := strings.TrimSpace(t)
			if trimmed != "" {
				counts[trimmed]++
			}
		}
		if it.Category != "" {
			counts[it.Category]++
		}
	}
	type kv struct {
		k string
		v int
	}
	list := make([]kv, 0, len(counts))
	for k, v := range counts {
		list = append(list, kv{k: k, v: v})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].v != list[j].v {
			return list[i].v > list[j].v
		}
		return list[i].k < list[j].k
	})
	limit := min(6, len(list))
	out := make([]string, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, list[i].k)
	}
	return out
}

func renderBriefingMarkdown(title, briefingDate, overview string, items []LoomexBriefingItem) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("# %s\n\n", title))
	if overview != "" {
		sb.WriteString("> **今日速览**：" + overview + "\n\n")
	}
	sb.WriteString(fmt.Sprintf("*期号：%s · 精选 %d 条高价值情报*\n\n---\n\n", briefingDate, len(items)))

	for idx, it := range items {
		sb.WriteString(fmt.Sprintf("## %d. %s\n\n", idx+1, it.Title))
		meta := fmt.Sprintf("`%s` · 评分 **%.1f/10** · 来源：**%s**", it.Category, it.Score, it.SourceName)
		if it.SourceURL != "" {
			meta += fmt.Sprintf(" · [查看原文](%s)", it.SourceURL)
		}
		sb.WriteString(meta + "\n\n")
		if it.Summary != "" {
			sb.WriteString("**来龙去脉**：" + it.Summary + "\n\n")
		}
		if it.WhyItMatters != "" {
			sb.WriteString("**核心价值**：" + it.WhyItMatters + "\n\n")
		}
		if it.Takeaway != "" {
			sb.WriteString("**工程启发**：" + it.Takeaway + "\n\n")
		}
		if it.CommunityBuzz != "" {
			sb.WriteString("**社区看点**：" + it.CommunityBuzz + "\n\n")
		}
		if it.AIComment != "" {
			sb.WriteString("> **AI 锐评**：" + it.AIComment + "\n\n")
		}
	}
	return strings.TrimSpace(sb.String())
}
