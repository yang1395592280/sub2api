package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
	if cfg.MaxItems != 20 || cfg.MinScore != 1.0 || cfg.RetentionDays != 7 || cfg.LookbackHours != 12 {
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

	overview, items, p2, c2, err := enrichBriefingItems(context.Background(), cfg, cfg.EnrichModel, "2026-12-26", scored)
	if err != nil {
		t.Fatalf("enrich failed: %v", err)
	}
	if overview == "" || len(items) != 1 || items[0].SourceURL != "https://example.com/1" || p2 != 1200 || c2 != 350 {
		t.Fatalf("unexpected enrich result: overview=%q items=%+v (%d/%d)", overview, items, p2, c2)
	}
}
