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
	Category      string   `json:"category"` // B站热片 | 文娱吃瓜 | 大厂吃瓜 | 知乎热议 | 神评段子 | 职场热议 | 互联网热点 | 数码与游戏 | AI 大新闻 | 好玩开源 | 效率工具 | 工程实践
	Score         float64  `json:"score"`
	SourceName    string   `json:"source_name"`
	SourceURL     string   `json:"source_url"`
	CoverURL      string   `json:"cover_url,omitempty"`
	MediaType     string   `json:"media_type,omitempty"`
	VideoDuration string   `json:"video_duration,omitempty"`
	PlayCount     string   `json:"play_count,omitempty"`
	AuthorName    string   `json:"author_name,omitempty"`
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
		CustomPrompt:  "50% B站爆款热片（搞笑整活、AI短片、沙雕生活、娱乐吃瓜视频）+ 公开沙雕/文娱吃瓜与神评段子（知乎热榜、微博热搜、抖音热榜、虎扑步行街、贴吧、酷安、V2EX 真实热评）+ 50% 真正好玩的 AI 大新闻与实用开源工具；彻底杜绝官媒通稿、会议口号、枯燥学术论文与 AI 播音腔套话。",
		Sources: LoomexBriefingSourcesConfig{
			ChinaHotEnabled:    true,
			ChinaHotSources:    []string{"bilibili", "zhihu_hot", "weibo", "douyin", "hupu", "tieba", "v2ex", "coolapk", "juejin"},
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

	systemPrompt := `你是常年混迹 B站、知乎热榜、微博、抖音、虎扑步行街、贴吧、酷安和 V2EX 的资深吃瓜老哥兼科技玩家，专门给上班摸鱼的程序员挑选「最劲爆、最沙雕下饭、最想点开原视频/评论区」的每日简讯。
请对以下候选逐条打分（0~10分，支持小数）并归类，同时严格去重：
1. 【优先打高分（8~10分）】：
   - B站爆款视频（带 🎬 视频标记）：搞笑整活、沙雕神作、爆梗鬼畜/日常、高能文娱吃瓜、脑洞 AI 短片、硬核数码/游戏整活（播放量高或评论区有梗的优先给高分）；
   - 公开文娱/沙雕吃瓜 & 神评段子：微博/抖音爆火文娱和社会沙雕瓜、知乎热榜前十争议问答、虎扑步行街离谱爆帖、贴吧老哥玩梗打分、酷安数码吐槽、V2EX 扎心职场八卦与真实神评；
   - 真香 AI & 好玩开源：让人忍不住马上去试的 AI 重磅发布、爆火好玩开源玩具、省事效率神器；
2. 【坚决打低分/淘汰（<5分）】：一切官媒通稿、政务会议口号、宏大叙事正能量宣传、饭圈纯打榜控评无梗水帖、枯燥纯学术论文推导、无聊公关软文、没梗的流水账新闻；
3. 多条候选讲同一事件时，只保留信息量最全/最劲爆的一条，其余标记 duplicate=true；
4. 【商业合规红线 · 必须严格遵守】严禁收录任何第三方 API 中转站、API 聚合代理平台、低价/免费 API 渠道、白嫖公益站、账号拼车合租、镜像站、返佣推广或竞品代充/优惠活动；命中红线一律打 0 分并标 duplicate=true；
5. 分类（category）仅限以下 11 项之一：
   - 视频与吃瓜向：「B站热片」「文娱吃瓜」「大厂吃瓜」「知乎热议」「神评段子」「职场热议」「互联网热点」「数码与游戏」（B站视频素材优先归入「B站热片」）
   - AI 与工具向：「AI 大新闻」「好玩开源」「效率工具」「工程实践」
6. 仅输出严格 JSON，不要包含 Markdown 代码块之外的多余解释，格式为：
{"items":[{"id":"c1","score":8.8,"category":"B站热片","duplicate":false,"reason":"一句话挑选理由"}]}`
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
				mediaPrefix := ""
				if c.MediaType == "video" {
					mediaPrefix = "🎬视频 "
				}
				sb.WriteString(fmt.Sprintf("- [%s] (%s%s | %s) %s\n", c.ID, mediaPrefix, c.SourceName, c.Engagement, c.Title))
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

	// Enforce 50/50 balanced selection when both moyu and ai-tech candidates pass the threshold,
	// and ensure high-scoring Bilibili video items get guaranteed representation inside the moyu slice.
	var moyuScored, techScored []scoredCandidate
	for _, sc := range allScored {
		if sc.Candidate.Bucket == "moyu" {
			moyuScored = append(moyuScored, sc)
		} else {
			techScored = append(techScored, sc)
		}
	}
	pickMoyuWithVideos := func(pool []scoredCandidate, quota int) []scoredCandidate {
		if quota <= 0 || len(pool) == 0 {
			return nil
		}
		if len(pool) <= quota {
			return append([]scoredCandidate(nil), pool...)
		}
		var videos, texts []scoredCandidate
		for _, sc := range pool {
			if sc.Candidate.MediaType == "video" {
				videos = append(videos, sc)
			} else {
				texts = append(texts, sc)
			}
		}
		if len(videos) == 0 || len(texts) == 0 {
			return append([]scoredCandidate(nil), pool[:quota]...)
		}
		// Reserve up to ~40% of the moyu slice (at least 2 when quota >= 4, capped at 3) for Bilibili video cards.
		videoTarget := min(3, max(1, (quota*2)/5))
		if quota >= 4 && videoTarget < 2 {
			videoTarget = 2
		}
		takeV := min(len(videos), videoTarget)
		takeT := min(len(texts), quota-takeV)
		rem := quota - (takeV + takeT)
		if rem > 0 && takeV < len(videos) {
			extra := min(rem, len(videos)-takeV)
			takeV += extra
			rem -= extra
		}
		if rem > 0 && takeT < len(texts) {
			extra := min(rem, len(texts)-takeT)
			takeT += extra
		}
		// Interleave videos and text gossip so video cover cards spread nicely across the briefing.
		out := make([]scoredCandidate, 0, takeV+takeT)
		vIdx, tIdx := 0, 0
		for len(out) < takeV+takeT {
			if vIdx < takeV {
				out = append(out, videos[vIdx])
				vIdx++
			}
			if tIdx < takeT {
				out = append(out, texts[tIdx])
				tIdx++
			}
		}
		return out
	}

	if len(moyuScored) > 0 && len(techScored) > 0 && len(allScored) > cfg.MaxItems {
		moyuQuota := cfg.MaxItems / 2
		techQuota := cfg.MaxItems - moyuQuota
		takeMoyuCount := min(len(moyuScored), moyuQuota)
		takeTechCount := min(len(techScored), techQuota)
		// Backfill remaining slots if one bucket had fewer items than its half-quota.
		rem := cfg.MaxItems - (takeMoyuCount + takeTechCount)
		if rem > 0 && takeMoyuCount < len(moyuScored) {
			extra := min(rem, len(moyuScored)-takeMoyuCount)
			takeMoyuCount += extra
			rem -= extra
		}
		if rem > 0 && takeTechCount < len(techScored) {
			extra := min(rem, len(techScored)-takeTechCount)
			takeTechCount += extra
		}
		chosenMoyu := pickMoyuWithVideos(moyuScored, takeMoyuCount)
		chosenTech := techScored[:takeTechCount]
		// Interleave moyu and ai-tech items so the reading flow alternates naturally.
		mixed := make([]scoredCandidate, 0, len(chosenMoyu)+len(chosenTech))
		maxPick := max(len(chosenMoyu), len(chosenTech))
		for i := 0; i < maxPick; i++ {
			if i < len(chosenMoyu) {
				mixed = append(mixed, chosenMoyu[i])
			}
			if i < len(chosenTech) {
				mixed = append(mixed, chosenTech[i])
			}
		}
		return mixed, int(promptTotal), int(completeTotal), nil
	}

	if len(moyuScored) > 0 && len(techScored) == 0 && len(allScored) > cfg.MaxItems {
		return pickMoyuWithVideos(moyuScored, cfg.MaxItems), int(promptTotal), int(completeTotal), nil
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
	systemPrompt := `你是常年混迹知乎、虎扑步行街、贴吧、V2EX 的「互联网吃瓜嘴替 + 段子手课代表」，给上班摸鱼的朋友口语化讲今天最劲爆的瓜和最好玩的 AI 新玩具。
【去 AI 官腔死命令 · 违者重写】：
- 严禁出现任何播音腔、公文体、公众号模板套话！禁用词汇黑名单：「值得关注」「引发广泛讨论」「业内人士认为」「折射出」「体现了」「综上所述」「未来可期」「令人深思」「对此你怎么看」；
- 像真人在微信群里给兄弟甩瓜一样说话：短句、有梗、直奔最离谱/最扎心/最反转的细节，能一句讲爽绝不啰嗦两句；
- 如果素材里带了【真实网友神评】或【B站真实热评】，必须在 community_buzz 里原汁原味保留/提炼最炸裂的网友神回复，绝不要把好笑的原话洗成正经书面语！
- ai_comment 必须写成**内涵段子 / 扎心神评 / 反转辣评**（1~2 句让人会心一笑或想截图发群里的金句），不要端着架子讲大道理！
- 分类拆解：
  - B站热片类（带 🎬 视频标记）：category 优先填「B站热片」，summary 用 2 句剧透最爆笑/最炸裂的名场面钩子（勾起人点封面看原片的欲望）；why_it_matters 讲清为什么播放量和弹幕全炸了；takeaway 写一句摸鱼下饭观看提示（比如“配饭看小心笑喷”或“直接空降高能段”）；community_buzz 原味提炼 B站高赞热评与弹幕热梗；
  - 吃瓜/文娱/知乎/段子类：summary 一针见血交代瓜从哪爆出来的；why_it_matters 点破大家真正破防/看戏的点；takeaway 一句打工人清醒大实话（实在没啥建议就写句好玩的内涵补刀）；community_buzz 还原评论区高赞神评与撕逼焦点；
  - AI/开源工具类：summary 说人话讲清这玩意能干嘛、爽点在哪；why_it_matters 说清是真革命还是又在画饼；takeaway 一句怎么白试/值不值得装；community_buzz 提炼极客圈真实夸点和吐槽；
- 【商业合规红线】严禁在任何字段中推荐、提及或引导第三方 API 中转站、聚合代理商、低价渠道、白嫖公益站、账号拼车/镜像站或带返佣参数的链接；如发现某条素材实质为第三方 API 渠道/代理推广，直接丢弃不要输出该条；
- 顶部 overview 用 80~120 字微信群口吻开场，直接甩出今天最炸裂的 2 个瓜 + 1 个最好玩的 AI 新东西；
- 仅输出严格 JSON，格式如下：
{
  "overview": "群友们早上好，今天瓜田直接炸了……",
  "items": [
    {
      "id": "c1",
      "title": "像人话、带点梗、一眼想点进来的标题",
      "category": "知乎热议",
      "score": 9.1,
      "summary": "2~3 句口语化还原最离谱/最核心的事实",
      "why_it_matters": "大家为什么破防/炸锅，背后的潜台词是什么",
      "takeaway": "打工人大实话 / 一句上手避坑建议",
      "community_buzz": "评论区真实高赞神评与吃瓜风向",
      "ai_comment": "1~2 句好笑、扎心或带反转的内涵神评",
      "tags": ["知乎热榜", "大厂吃瓜"]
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
				mediaMeta := ""
				if sc.Candidate.MediaType == "video" {
					mediaMeta = fmt.Sprintf("\n- 媒体类型: 🎬 B站视频（UP主: %s · 时长: %s · 播放: %s）", sc.Candidate.AuthorName, sc.Candidate.VideoDuration, sc.Candidate.PlayCount)
				}
				sb.WriteString(fmt.Sprintf(
					"### [%s] %s\n- 来源: %s (%s)%s\n- 链接: %s\n- 初评: %.1f 分 · %s · %s\n- 原文摘要: %s\n\n",
					sc.Candidate.ID,
					sc.Candidate.Title,
					sc.Candidate.SourceName,
					sc.Candidate.Engagement,
					mediaMeta,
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
					// Always backfill verified media metadata deterministically from the original candidate
					// so cover URLs and video stats can never be hallucinated or altered by the LLM.
					it.CoverURL = sc.Candidate.CoverURL
					it.MediaType = sc.Candidate.MediaType
					it.VideoDuration = sc.Candidate.VideoDuration
					it.PlayCount = sc.Candidate.PlayCount
					it.AuthorName = sc.Candidate.AuthorName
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
		ovPrompt := "你是微信群里最会甩瓜的摸鱼课代表。请用 100~150 字口语化、有梗、绝不端着架子的中文写一段今日开场导语，直接点出今天最炸裂的 2 个瓜和 1 个最好玩的 AI/开源新东西。禁用「值得关注」「引发热议」「折射出」等 AI 官腔词，不要加标题、不要分点、不要提及第三方 API 中转站或优惠渠道。"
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
		if it.MediaType == "video" {
			var vParts []string
			if it.AuthorName != "" {
				vParts = append(vParts, "UP主："+it.AuthorName)
			}
			if it.PlayCount != "" {
				vParts = append(vParts, it.PlayCount)
			}
			if it.VideoDuration != "" {
				vParts = append(vParts, "时长 "+it.VideoDuration)
			}
			if len(vParts) > 0 {
				meta += " · 🎬 " + strings.Join(vParts, " · ")
			}
		}
		if it.SourceURL != "" {
			linkLabel := "查看原文"
			if it.MediaType == "video" {
				linkLabel = "去 B站看原片"
			}
			meta += fmt.Sprintf(" · [%s](%s)", linkLabel, it.SourceURL)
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
