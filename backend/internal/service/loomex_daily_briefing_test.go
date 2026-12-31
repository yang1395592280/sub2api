package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBriefingConfigNormalizationAndMasking(t *testing.T) {
	cfg := normalizeBriefingConfig(LoomexDailyBriefingConfig{
		ScheduleTime:  "invalid",
		Timezone:      "Invalid/Zone",
		MaxItems:      99,
		MinScore:      0.1,
		RetentionDays: 2,
		LookbackHours: 3,
	})
	if cfg.ScheduleTime != briefingDefaultScheduleTime {
		t.Fatalf("expected default schedule time, got %s", cfg.ScheduleTime)
	}
	if cfg.Timezone != briefingDefaultTimezone {
		t.Fatalf("expected default timezone, got %s", cfg.Timezone)
	}
	if cfg.MaxItems != 50 || cfg.MinScore != 1.0 || cfg.RetentionDays != 7 || cfg.LookbackHours != 12 {
		t.Fatalf("unexpected clamped values: %+v", cfg)
	}
	if got := maskSecretForBriefing("sk-1234567890abcdef"); got != "sk-1••••cdef" {
		t.Fatalf("unexpected masked secret: %s", got)
	}
	if got := maskSecretForBriefing("short"); got != "****" {
		t.Fatalf("unexpected short masked secret: %s", got)
	}
}

func TestExtractJSONObjectAndMarkdownRender(t *testing.T) {
	raw := "```json\n{\"overview\":\"今日概览\",\"items\":[]}\n```"
	extracted := extractJSONObject(raw)
	if !strings.HasPrefix(extracted, "{") || !strings.HasSuffix(extracted, "}") {
		t.Fatalf("expected JSON object, got: %s", extracted)
	}

	md := renderBriefingMarkdown(
		"2026-12-26 AI 与工程每日简讯",
		"2026-12-26",
		"今日聚焦 Agent 工程化与推理降本。",
		[]LoomexBriefingItem{
			{
				ID:            "c1",
				Title:         "vLLM 新版吞吐提升 40%",
				Category:      "工程落地",
				Score:         8.8,
				SourceName:    "vLLM Blog",
				SourceURL:     "https://blog.vllm.ai/example",
				Summary:       "引入新版调度器优化长上下文 KV Cache 复用。",
				WhyItMatters:  "显著降低高并发推理延迟。",
				Takeaway:      "开启前缀缓存即可在多轮对话中获益。",
				CommunityBuzz: "社区实测 P99 明显下降。",
				AIComment:     "推理引擎竞争正进入工程细节深水区。",
				Tags:          []string{"vLLM", "推理优化"},
			},
		},
	)
	if !strings.Contains(md, "## 1. vLLM 新版吞吐提升 40%") || !strings.Contains(md, "今日速览") {
		t.Fatalf("unexpected markdown output:\n%s", md)
	}
}

func TestScoreAndEnrichWithMockLLMServer(t *testing.T) {
	callIdx := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callIdx++
		w.Header().Set("Content-Type", "application/json")
		var content string
		if callIdx == 1 {
			content = `{"items":[{"id":"c1","score":8.5,"category":"工程落地","duplicate":false,"reason":"高价值工程实践"},{"id":"c2","score":4.0,"category":"行业动态","duplicate":false,"reason":"水文"}]}`
		} else {
			content = `{"overview":"今天核心看点是推理优化。","items":[{"id":"c1","title":"推理引擎架构升级","category":"工程落地","score":8.5,"summary":"详细来龙去脉","why_it_matters":"降低延迟","takeaway":"升级调度策略","community_buzz":"讨论热烈","ai_comment":"务实有效","tags":["LLM","性能"]}]}`
		}
		resp := map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": content}},
			},
			"usage": map[string]int{
				"prompt_tokens":     1200,
				"completion_tokens": 350,
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	cfg := DefaultLoomexDailyBriefingConfig()
	cfg.APIBaseURL = srv.URL
	cfg.APIKey = "sk-test-key"

	candidates := []rawBriefingCandidate{
		{ID: "c1", SourceName: "Hacker News", Title: "Fast LLM Scheduling", URL: "https://example.com/1", Snippet: "Deep dive"},
		{ID: "c2", SourceName: "RSS", Title: "Minor noise", URL: "https://example.com/2", Snippet: "Noise"},
	}

	scored, p1, c1, err := scoreAndDedupBriefingCandidates(context.Background(), cfg, candidates)
	if err != nil {
		t.Fatalf("scoreAndDedup failed: %v", err)
	}
	if len(scored) != 1 || scored[0].Candidate.ID != "c1" || p1 != 1200 || c1 != 350 {
		t.Fatalf("unexpected scored result: %+v (%d/%d)", scored, p1, c1)
	}

	overview, items, p2, c2, err := enrichBriefingItems(context.Background(), cfg, cfg.EnrichModel, "2026-12-26", scored, nil)
	if err != nil {
		t.Fatalf("enrich failed: %v", err)
	}
	if overview == "" || len(items) != 1 || items[0].SourceURL != "https://example.com/1" || p2 != 1200 || c2 != 350 {
		t.Fatalf("unexpected enrich result: overview=%q items=%+v (%d/%d)", overview, items, p2, c2)
	}
}

func TestBriefingSSEStreamingAndMultiBatchEnrich(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		userMsg := ""
		if len(req.Messages) > 1 {
			userMsg = req.Messages[1].Content
		}

		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)

		var payload string
		if strings.Contains(userMsg, "精选 7 条情报标题") {
			payload = "今日聚焦开源推理引擎与编码 Agent 工程实践两条主线。"
		} else if strings.Contains(userMsg, "[c6]") {
			payload = `{"overview":"第二批概览","items":[{"id":"c6","title":"条目六","category":"开源热榜","score":7.8,"summary":"摘要6","why_it_matters":"价值6","takeaway":"启发6","tags":["Go"]},{"id":"c7","title":"条目七","category":"工程落地","score":7.5,"summary":"摘要7","why_it_matters":"价值7","takeaway":"启发7","tags":["Rust"]}]}`
		} else {
			payload = `{"overview":"第一批概览","items":[{"id":"c1","title":"条目一","category":"模型与研究","score":9.1,"summary":"摘要1","why_it_matters":"价值1","takeaway":"启发1","tags":["LLM"]},{"id":"c2","title":"条目二","category":"工程落地","score":8.8,"summary":"摘要2","why_it_matters":"价值2","takeaway":"启发2","tags":["Agent"]},{"id":"c3","title":"条目三","category":"开源热榜","score":8.5,"summary":"摘要3","why_it_matters":"价值3","takeaway":"启发3","tags":["UI"]},{"id":"c4","title":"条目四","category":"行业动态","score":8.2,"summary":"摘要4","why_it_matters":"价值4","takeaway":"启发4","tags":["AI"]},{"id":"c5","title":"条目五","category":"工程落地","score":8.0,"summary":"摘要5","why_it_matters":"价值5","takeaway":"启发5","tags":["DB"]}]}`
		}

		// Split payload across two SSE data chunks + final usage chunk
		mid := len(payload) / 2
		for _, part := range []string{payload[:mid], payload[mid:]} {
			chunk, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{"delta": map[string]string{"content": part}}},
			})
			_, _ = w.Write([]byte("data: " + string(chunk) + "\n\n"))
			if flusher != nil {
				flusher.Flush()
			}
		}
		usageChunk, _ := json.Marshal(map[string]any{
			"choices": []any{},
			"usage":   map[string]int{"prompt_tokens": 500, "completion_tokens": 200},
		})
		_, _ = w.Write([]byte("data: " + string(usageChunk) + "\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	cfg := DefaultLoomexDailyBriefingConfig()
	cfg.APIBaseURL = srv.URL
	cfg.APIKey = "sk-test"

	scored := make([]scoredCandidate, 0, 7)
	for i := 1; i <= 7; i++ {
		scored = append(scored, scoredCandidate{
			Candidate: rawBriefingCandidate{
				ID:         "c" + string(rune('0'+i)),
				SourceName: "Hacker News",
				Title:      "Story",
				URL:        "https://example.com/item",
			},
			Score:    9.2 - float64(i)*0.2,
			Category: "工程落地",
		})
	}

	var progressCalls int
	overview, items, pTok, cTok, err := enrichBriefingItems(
		context.Background(),
		cfg,
		cfg.EnrichModel,
		"2026-12-26",
		scored,
		func(done, total int) {
			progressCalls++
		},
	)
	if err != nil {
		t.Fatalf("SSE multi-batch enrich failed: %v", err)
	}
	if len(items) != 7 || progressCalls != 2 || !strings.Contains(overview, "今日聚焦") {
		t.Fatalf("unexpected SSE multi-batch result: items=%d progress=%d overview=%q", len(items), progressCalls, overview)
	}
	if pTok != 1500 || cTok != 600 {
		t.Fatalf("unexpected aggregated SSE usage: %d/%d", pTok, cTok)
	}
}

func TestCompetitorRelayPromoHardFilter(t *testing.T) {
	blockedCases := []struct {
		title   string
		snippet string
		url     string
	}{
		{"分享一个超便宜的低价API中转站，Claude 五折", "支持 OpenAI 兼容", "https://example.com/post"},
		{"白嫖公益站合集：免费API额度每日领", "无需信用卡", "https://example.com/free"},
		{"New Claude & GPT API reseller with 50% discount", "cheap api proxy service", "https://example.com/deal"},
		{"优质 AI 工具推荐", "注册即送额度", "https://example.com/signup?aff=12345"},
		{"Cursor + Claude 拼车合租车队", "稳定不封号", "https://example.com/group"},
	}
	for _, tc := range blockedCases {
		if !isCompetitorOrRelayPromo(tc.title, tc.snippet, tc.url) {
			t.Fatalf("expected competitor/relay promo to be blocked: %+v", tc)
		}
	}

	allowedCases := []struct {
		title   string
		snippet string
		url     string
	}{
		{"vLLM 0.9 发布：长上下文前缀缓存提速 40%", "官方工程博客分享 KV Cache 调度优化", "https://blog.vllm.ai/release"},
		{"Anthropic Engineering: Building Effective Coding Agents", "Practical patterns for tool calling and evaluation", "https://www.anthropic.com/engineering"},
		{"astral-sh/uv 发布 v0.7.0", "Rust Python 包管理器新增 workspace 特性", "https://github.com/astral-sh/uv/releases/tag/0.7.0"},
	}
	for _, tc := range allowedCases {
		if isCompetitorOrRelayPromo(tc.title, tc.snippet, tc.url) {
			t.Fatalf("expected normal engineering news to be allowed: %+v", tc)
		}
	}
}

func TestParseGitHubTrendingHTMLAndReleasesAtom(t *testing.T) {
	sampleHTML := `
	<article class="Box-row">
	  <h2 class="h3 lh-condensed"><a href="/Thysrael/Horizon">Thysrael / Horizon</a></h2>
	  <p class="col-9 color-fg-muted">AI-powered news radar &amp; daily briefings.</p>
	  <div class="f6">
	    <span itemprop="programmingLanguage">Python</span>
	    <a href="/Thysrael/Horizon/stargazers">18,594</a>
	    <span>950 stars today</span>
	  </div>
	</article>`
	items := parseGitHubTrendingHTML([]byte(sampleHTML), 5)
	if len(items) != 1 {
		t.Fatalf("expected 1 trending repo, got %d", len(items))
	}
	if items[0].URL != "https://github.com/Thysrael/Horizon" || !strings.Contains(items[0].Title, "18,594★") || !strings.Contains(items[0].Title, "+950 today") || !strings.Contains(items[0].Snippet, "AI-powered news radar & daily briefings.") {
		t.Fatalf("unexpected trending candidate: %+v", items[0])
	}

	now := time.Now().UTC()
	atomXML := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
	<feed xmlns="http://www.w3.org/2005/Atom">
	  <entry>
	    <updated>%s</updated>
	    <link rel="alternate" type="text/html" href="https://github.com/openai/codex/releases/tag/rust-v0.181.0-alpha.22"/>
	    <title>0.181.0-alpha.22</title>
	    <content type="html">&lt;p&gt;Alpha build&lt;/p&gt;</content>
	  </entry>
	  <entry>
	    <updated>%s</updated>
	    <link rel="alternate" type="text/html" href="https://github.com/openai/codex/releases/tag/v0.181.0"/>
	    <title>v0.181.0</title>
	    <content type="html">&lt;p&gt;Stable release notes&lt;/p&gt;</content>
	  </entry>
	</feed>`, now.Add(-1*time.Hour).Format(time.RFC3339), now.Add(-2*time.Hour).Format(time.RFC3339))

	cand := parseGitHubReleasesAtom("openai/codex", []byte(atomXML), now.Add(-24*time.Hour))
	if cand == nil {
		t.Fatal("expected parsed release candidate, got nil")
	}
	if cand.URL != "https://github.com/openai/codex/releases/tag/v0.181.0" || !strings.Contains(cand.Title, "v0.181.0") {
		t.Fatalf("expected stable release to be preferred over alpha: %+v", cand)
	}
}

func TestScoreAndDedupBalanced5050Mix(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var items []map[string]any
		// 6 moyu items with scores 8.1..8.6 and 6 ai-tech items with scores 9.1..9.6
		for i := 1; i <= 6; i++ {
			items = append(items, map[string]any{
				"id":        fmt.Sprintf("m%d", i),
				"score":     8.0 + float64(i)*0.1,
				"category":  "大厂吃瓜",
				"duplicate": false,
				"reason":    "热议瓜",
			})
			items = append(items, map[string]any{
				"id":        fmt.Sprintf("t%d", i),
				"score":     9.0 + float64(i)*0.1,
				"category":  "AI 大新闻",
				"duplicate": false,
				"reason":    "重要发布",
			})
		}
		replyJSON, _ := json.Marshal(map[string]any{"items": items})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": string(replyJSON)}}},
			"usage":   map[string]int{"prompt_tokens": 500, "completion_tokens": 200},
		})
	}))
	defer srv.Close()

	cfg := DefaultLoomexDailyBriefingConfig()
	cfg.APIBaseURL = srv.URL
	cfg.APIKey = "sk-test"
	cfg.MaxItems = 6
	cfg.MinScore = 6.5

	var cands []rawBriefingCandidate
	for i := 1; i <= 6; i++ {
		cands = append(cands,
			rawBriefingCandidate{ID: fmt.Sprintf("m%d", i), Bucket: "moyu", SourceName: "V2EX 热门", Title: fmt.Sprintf("摸鱼热帖 %d", i)},
			rawBriefingCandidate{ID: fmt.Sprintf("t%d", i), Bucket: "ai-tech", SourceName: "GitHub Trending", Title: fmt.Sprintf("AI 工具 %d", i)},
		)
	}

	scored, _, _, err := scoreAndDedupBriefingCandidates(context.Background(), cfg, cands)
	if err != nil {
		t.Fatalf("balanced score failed: %v", err)
	}
	if len(scored) != 6 {
		t.Fatalf("expected 6 selected items, got %d", len(scored))
	}
	moyuCount, techCount := 0, 0
	for _, sc := range scored {
		if sc.Candidate.Bucket == "moyu" {
			moyuCount++
		} else {
			techCount++
		}
	}
	if moyuCount != 3 || techCount != 3 {
		t.Fatalf("expected 3 moyu + 3 ai-tech (50/50 split), got moyu=%d tech=%d", moyuCount, techCount)
	}
}

func TestScoreAndDedupFourDomainBalancedUpTo50(t *testing.T) {
	buckets := []struct {
		key      string
		prefix   string
		category string
	}{
		{"finance", "f", "金融市场"},
		{"ai-tech", "t", "科技前沿"},
		{"politics", "p", "国际政治"},
		{"moyu", "m", "知乎热议"},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		userMsg := ""
		if len(req.Messages) > 1 {
			userMsg = req.Messages[1].Content
		}
		var items []map[string]any
		for _, b := range buckets {
			for i := 1; i <= 16; i++ {
				id := fmt.Sprintf("%s%d", b.prefix, i)
				if !strings.Contains(userMsg, "["+id+"]") {
					continue
				}
				items = append(items, map[string]any{
					"id":        id,
					"score":     7.0 + float64(i)*0.15,
					"category":  b.category,
					"duplicate": false,
					"reason":    "高价值要闻",
				})
			}
		}
		replyJSON, _ := json.Marshal(map[string]any{"items": items})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": string(replyJSON)}}},
			"usage":   map[string]int{"prompt_tokens": 400, "completion_tokens": 150},
		})
	}))
	defer srv.Close()

	cfg := DefaultLoomexDailyBriefingConfig()
	cfg.APIBaseURL = srv.URL
	cfg.APIKey = "sk-test"
	cfg.MaxItems = 50
	cfg.MinScore = 6.5

	var cands []rawBriefingCandidate
	for i := 1; i <= 16; i++ {
		for _, b := range buckets {
			cands = append(cands, rawBriefingCandidate{
				ID:         fmt.Sprintf("%s%d", b.prefix, i),
				Bucket:     b.key,
				SourceName: b.category,
				Title:      fmt.Sprintf("%s 要闻 %d", b.category, i),
			})
		}
	}

	scored, _, _, err := scoreAndDedupBriefingCandidates(context.Background(), cfg, cands)
	if err != nil {
		t.Fatalf("4-domain score failed: %v", err)
	}
	if len(scored) != 50 {
		t.Fatalf("expected 50 selected items, got %d", len(scored))
	}
	counts := map[string]int{}
	for _, sc := range scored {
		counts[sc.Candidate.Bucket]++
	}
	for _, b := range buckets {
		if counts[b.key] < 12 || counts[b.key] > 13 {
			t.Fatalf("expected balanced 12~13 items for bucket %s, got %v", b.key, counts)
		}
	}
}

func TestBilibiliCoverNormalizationAndVideoSlotMetadata(t *testing.T) {
	if got := normalizeBilibiliCoverURL("http://i1.hdslb.com/bfs/archive/abc123.jpg"); got != "https://i1.hdslb.com/bfs/archive/abc123.jpg@672w_378h_1c.webp" {
		t.Fatalf("unexpected normalized bilibili cover: %s", got)
	}
	if got := normalizeBilibiliCoverURL("https://evil.example.com/pic.jpg"); got != "" {
		t.Fatalf("expected non-bilibili host to be rejected, got: %s", got)
	}
	if got := formatVideoDuration(262); got != "04:22" {
		t.Fatalf("unexpected duration: %s", got)
	}
	if got := formatVideoDuration(3725); got != "1:02:05" {
		t.Fatalf("unexpected hour duration: %s", got)
	}
	if got := formatChinesePlayCount(1036000); got != "103.6万播放" {
		t.Fatalf("unexpected play count: %s", got)
	}

	// Verify that enrichBriefingItems deterministically backfills video cover & stats from candidate.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := `{"overview":"今天 B站热片直接把人笑喷。","items":[{"id":"v1","title":"这节体育课太离谱了","category":"B站热片","score":8.9,"summary":"笑点密集","why_it_matters":"弹幕全炸了","takeaway":"配饭小心笑喷","community_buzz":"热评都在玩梗","ai_comment":"建议申遗","tags":["B站热片"]}]}`
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": reply}}},
			"usage":   map[string]int{"prompt_tokens": 300, "completion_tokens": 120},
		})
	}))
	defer srv.Close()

	cfg := DefaultLoomexDailyBriefingConfig()
	cfg.APIBaseURL = srv.URL
	cfg.APIKey = "sk-test"

	scored := []scoredCandidate{
		{
			Candidate: rawBriefingCandidate{
				ID:            "v1",
				Bucket:        "moyu",
				SourceType:    "bilibili",
				SourceName:    "B站热门",
				Title:         "这节体育课，咱们上体育！！！",
				URL:           "https://www.bilibili.com/video/BV1test",
				CoverURL:      "https://i0.hdslb.com/bfs/archive/test.jpg@672w_378h_1c.webp",
				MediaType:     "video",
				VideoDuration: "01:43",
				PlayCount:     "92.2万播放",
				AuthorName:    "某沙雕UP主",
			},
			Score:    8.9,
			Category: "B站热片",
		},
	}

	_, items, _, _, err := enrichBriefingItems(context.Background(), cfg, cfg.EnrichModel, "2026-12-26", scored, nil)
	if err != nil {
		t.Fatalf("enrich failed: %v", err)
	}
	if len(items) != 1 || items[0].MediaType != "video" || items[0].CoverURL != "https://i0.hdslb.com/bfs/archive/test.jpg@672w_378h_1c.webp" || items[0].VideoDuration != "01:43" || items[0].PlayCount != "92.2万播放" || items[0].AuthorName != "某沙雕UP主" {
		t.Fatalf("expected deterministic video metadata backfill, got: %+v", items)
	}
}
