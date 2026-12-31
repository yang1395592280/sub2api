package service

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	briefingHTTPTimeout         = 18 * time.Second
	briefingMaxResponseBytes    = 2 * 1024 * 1024 // 2MB cap per feed/API response
	briefingMaxSnippetRunes     = 680
	briefingFetchMaxConcurrency = 10
)

var (
	briefingHTMLTagRe          = regexp.MustCompile(`<[^>]+>`)
	briefingMultiSpaceRe       = regexp.MustCompile(`\s+`)
	briefingTGMsgRe            = regexp.MustCompile(`(?s)<div class="tgme_widget_message_wrap[^"]*".*?<div class="tgme_widget_message_text[^"]*"[^>]*>(.*?)</div>.*?<a class="tgme_widget_message_date" href="([^"]+)"[^>]*>.*?datetime="([^"]+)"`)
	briefingRefParamRe         = regexp.MustCompile(`(?i)[?&](?:aff|ref|invite|referral|promo|coupon)=`)
	briefingGHTrendingCardRe   = regexp.MustCompile(`(?s)<article class="Box-row"[^>]*>(.*?)</article>`)
	briefingGHTrendingRepoRe   = regexp.MustCompile(`(?s)<h2[^>]*>.*?<a[^>]+href="/([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)"`)
	briefingGHTrendingDescRe   = regexp.MustCompile(`(?s)<p[^>]*>(.*?)</p>`)
	briefingGHTrendingLangRe   = regexp.MustCompile(`(?s)<span[^>]*itemprop="programmingLanguage"[^>]*>(.*?)</span>`)
	briefingGHTrendingStarsRe  = regexp.MustCompile(`(?s)href="/[^"]+/stargazers"[^>]*>.*?([0-9][0-9,]*)</a>`)
	briefingGHTrendingTodayRe  = regexp.MustCompile(`(?i)([0-9][0-9,]*)\s+stars\s+today`)
	briefingPrereleaseTagRe    = regexp.MustCompile(`(?i)(?:^|[-._])(alpha|beta|rc|nightly|canary|dev|preview|pre)[0-9._-]*$`)
)

// competitorRelayBlockedKeywords blocks third-party API relay/proxy/group-buy/free-tier promo content
// so Loomex daily briefings never advertise competing API resellers or cheap proxy channels to users.
var competitorRelayBlockedKeywords = []string{
	"中转站", "api中转", "api 中转", "中转api", "中转 api", "中转平台", "中转服务", "中转渠道",
	"公益站", "白嫖api", "白嫖 api", "免费api额度", "免费额度站", "免费中转",
	"低价api", "低价 api", "便宜api", "便宜 api", "白菜价api", "骨折价api", "一元api", "代充",
	"api拼车", "拼车合租", "合租拼车", "车队合租", "镜像站", "共享账号", "发卡网",
	"api聚合", "聚合api", "api代理", "代理api", "转发站", "转发api",
	"cheap api", "api reseller", "api proxy service", "free api key", "free openai key",
	"free claude key", "api group buy", "shared api key", "discount api key",
	"openrouter alternative", "one-api 站", "new-api 站",
}

func isCompetitorOrRelayPromo(title, snippet, rawURL string) bool {
	combined := strings.ToLower(title + " " + snippet)
	for _, kw := range competitorRelayBlockedKeywords {
		if strings.Contains(combined, kw) {
			return true
		}
	}
	lowerURL := strings.ToLower(strings.TrimSpace(rawURL))
	if lowerURL != "" && briefingRefParamRe.MatchString(lowerURL) {
		return true
	}
	return false
}

type rawBriefingCandidate struct {
	ID            string
	Bucket        string // moyu | ai-tech | finance | politics (used for balanced multi-domain selection)
	SourceType    string // hackernews | rss | github | reddit | telegram | v2ex | juejin | bilibili | douyin | coolapk | baidu | toutiao | zhihu | wallstreetcn | cls | jin10 | gelonghui | xueqiu | zaobao | thepaper | ifeng | cankaoxiaoxi | sputniknewscn | ithome_hot | solidot
	SourceName    string
	Profile       string // moyu | china-tech | tech-news | tech-blog | ai-creator | finance | politics | current-affairs
	Title         string
	URL           string
	CoverURL      string // Verified HTTPS cover image URL (e.g., Bilibili 16:9 WebP cover)
	MediaType     string // "video" | ""
	VideoDuration string // e.g. "04:22"
	PlayCount     string // e.g. "103.6万播放"
	AuthorName    string // e.g. Bilibili UP name
	Snippet       string
	Engagement    string
	PublishedAt   time.Time
}

func newBriefingHTTPClient(proxyRaw string) *http.Client {
	transport := &http.Transport{
		MaxIdleConns:          16,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 2 * time.Second,
	}
	if trimmed := strings.TrimSpace(proxyRaw); trimmed != "" {
		if parsed, err := url.Parse(trimmed); err == nil && parsed.Scheme != "" && parsed.Host != "" {
			transport.Proxy = http.ProxyURL(parsed)
		}
	} else {
		transport.Proxy = http.ProxyFromEnvironment
	}
	return &http.Client{
		Timeout:   briefingHTTPTimeout,
		Transport: transport,
	}
}

func fetchBriefingBytes(ctx context.Context, client *http.Client, targetURL string, extraHeaders map[string]string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 LoomexHorizonBot/1.0")
	req.Header.Set("Accept", "application/json, application/xml, application/rss+xml, application/atom+xml, text/html, */*;q=0.8")
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, targetURL)
	}
	return io.ReadAll(io.LimitReader(resp.Body, briefingMaxResponseBytes))
}

func cleanBriefingText(raw string, maxRunes int) string {
	if raw == "" {
		return ""
	}
	s := briefingHTMLTagRe.ReplaceAllString(raw, " ")
	s = html.UnescapeString(s)
	s = briefingMultiSpaceRe.ReplaceAllString(s, " ")
	s = strings.TrimSpace(s)
	if maxRunes > 0 {
		runes := []rune(s)
		if len(runes) > maxRunes {
			s = string(runes[:maxRunes]) + "…"
		}
	}
	return s
}

func parseFlexibleTime(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}
	}
	layouts := []string{
		time.RFC3339,
		time.RFC3339Nano,
		time.RFC1123Z,
		time.RFC1123,
		time.RFC822Z,
		time.RFC822,
		"Mon, 2 Jan 2006 15:04:05 -0700",
		"Mon, 2 Jan 2006 15:04:05 MST",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// fetchAllBriefingCandidates collects items concurrently from all enabled sources within lookbackHours.
func fetchAllBriefingCandidates(ctx context.Context, cfg LoomexDailyBriefingConfig) ([]rawBriefingCandidate, []string) {
	client := newBriefingHTTPClient(cfg.ProxyURL)
	lookback := time.Duration(cfg.LookbackHours) * time.Hour
	if lookback < 12*time.Hour {
		lookback = 36 * time.Hour
	}
	cutoff := time.Now().UTC().Add(-lookback)

	type fetchJob struct {
		name string
		fn   func(context.Context) ([]rawBriefingCandidate, error)
	}
	var jobs []fetchJob

	if cfg.Sources.ChinaHotEnabled {
		for _, src := range cfg.Sources.ChinaHotSources {
			key := strings.ToLower(strings.TrimSpace(src))
			if key == "" {
				continue
			}
			k := key
			jobs = append(jobs, fetchJob{
				name: "ChinaHot:" + k,
				fn: func(c context.Context) ([]rawBriefingCandidate, error) {
					return fetchChinaHotSourceCandidates(c, client, k, cutoff)
				},
			})
		}
	}

	if cfg.Sources.HackerNewsEnabled {
		limit := cfg.Sources.HackerNewsLimit
		if limit <= 0 {
			limit = 25
		}
		minScore := cfg.Sources.HackerNewsMinScore
		if minScore <= 0 {
			minScore = 80
		}
		jobs = append(jobs, fetchJob{
			name: "Hacker News",
			fn: func(c context.Context) ([]rawBriefingCandidate, error) {
				return fetchHackerNewsCandidates(c, client, limit, minScore, cutoff)
			},
		})
	}

	if cfg.Sources.GitHubEnabled {
		repos := append([]string(nil), cfg.Sources.GitHubRepos...)
		jobs = append(jobs, fetchJob{
			name: "GitHub Hot & Releases",
			fn: func(c context.Context) ([]rawBriefingCandidate, error) {
				return fetchGitHubCandidates(c, client, repos, cutoff)
			},
		})
	}

	if cfg.Sources.RSSEnabled {
		for _, feed := range cfg.Sources.RSSFeeds {
			if !feed.Enabled || strings.TrimSpace(feed.URL) == "" {
				continue
			}
			f := feed
			jobs = append(jobs, fetchJob{
				name: "RSS:" + f.Name,
				fn: func(c context.Context) ([]rawBriefingCandidate, error) {
					return fetchRSSFeedCandidates(c, client, f, cutoff)
				},
			})
		}
	}

	if cfg.Sources.RedditEnabled {
		for _, sub := range cfg.Sources.RedditSubreddits {
			trimmed := strings.TrimSpace(strings.TrimPrefix(sub, "r/"))
			if trimmed == "" {
				continue
			}
			s := trimmed
			jobs = append(jobs, fetchJob{
				name: "Reddit:r/" + s,
				fn: func(c context.Context) ([]rawBriefingCandidate, error) {
					return fetchRedditCandidates(c, client, s, 12, cutoff)
				},
			})
		}
	}

	if cfg.Sources.TelegramEnabled {
		for _, ch := range cfg.Sources.TelegramChannels {
			trimmed := strings.TrimSpace(strings.TrimPrefix(ch, "@"))
			if trimmed == "" {
				continue
			}
			channel := trimmed
			jobs = append(jobs, fetchJob{
				name: "Telegram:@" + channel,
				fn: func(c context.Context) ([]rawBriefingCandidate, error) {
					return fetchTelegramCandidates(c, client, channel, 15, cutoff)
				},
			})
		}
	}

	var (
		mu       sync.Mutex
		all      []rawBriefingCandidate
		warnings []string
		wg       sync.WaitGroup
		sem      = make(chan struct{}, briefingFetchMaxConcurrency)
	)

	for _, job := range jobs {
		wg.Add(1)
		go func(j fetchJob) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			items, err := j.fn(ctx)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("%s: %v", j.name, err))
				return
			}
			all = append(all, items...)
		}(job)
	}
	wg.Wait()

	// Deduplicate by normalized URL or title
	seenURL := make(map[string]struct{}, len(all))
	seenTitle := make(map[string]struct{}, len(all))
	deduped := make([]rawBriefingCandidate, 0, len(all))
	for _, it := range all {
		titleKey := strings.ToLower(strings.TrimSpace(it.Title))
		if titleKey == "" {
			continue
		}
		if isCompetitorOrRelayPromo(it.Title, it.Snippet, it.URL) {
			continue
		}
		urlKey := strings.ToLower(strings.TrimRight(strings.TrimSpace(it.URL), "/"))
		if urlKey != "" {
			if _, ok := seenURL[urlKey]; ok {
				continue
			}
			seenURL[urlKey] = struct{}{}
		}
		if _, ok := seenTitle[titleKey]; ok {
			continue
		}
		seenTitle[titleKey] = struct{}{}
		if it.Bucket == "" {
			it.Bucket = "ai-tech"
		}
		deduped = append(deduped, it)
	}

	// Multi-bucket balanced capping: preserve a generous candidate pool (up to 220 items so MaxItems up to 50
	// always has high-quality choices) evenly distributed across all active domain buckets
	// (moyu / ai-tech / finance / politics) and interleaved round-robin for LLM scoring batches.
	bucketOrder := []string{"finance", "ai-tech", "politics", "moyu"}
	bucketMap := make(map[string][]rawBriefingCandidate, len(bucketOrder))
	for _, it := range deduped {
		b := it.Bucket
		if b == "" {
			b = "ai-tech"
		}
		bucketMap[b] = append(bucketMap[b], it)
	}

	activeBuckets := make([]string, 0, len(bucketOrder))
	for _, name := range bucketOrder {
		if len(bucketMap[name]) > 0 {
			activeBuckets = append(activeBuckets, name)
		}
	}
	// Preserve any custom bucket name if ever introduced
	for name, list := range bucketMap {
		if len(list) == 0 {
			continue
		}
		known := false
		for _, b := range activeBuckets {
			if b == name {
				known = true
				break
			}
		}
		if !known {
			activeBuckets = append(activeBuckets, name)
		}
	}

	const maxTotalCandidates = 220
	var balanced []rawBriefingCandidate
	if len(activeBuckets) > 1 {
		perBucketCap := maxTotalCandidates / len(activeBuckets)
		if perBucketCap < 55 {
			perBucketCap = 55
		}
		maxLen := 0
		for _, name := range activeBuckets {
			if len(bucketMap[name]) > perBucketCap {
				bucketMap[name] = bucketMap[name][:perBucketCap]
			}
			if len(bucketMap[name]) > maxLen {
				maxLen = len(bucketMap[name])
			}
		}
		balanced = make([]rawBriefingCandidate, 0, min(maxTotalCandidates, len(deduped)))
		for i := 0; i < maxLen && len(balanced) < maxTotalCandidates; i++ {
			for _, name := range activeBuckets {
				if i < len(bucketMap[name]) && len(balanced) < maxTotalCandidates {
					balanced = append(balanced, bucketMap[name][i])
				}
			}
		}
	} else {
		balanced = deduped
		if len(balanced) > 160 {
			balanced = balanced[:160]
		}
	}

	for i := range balanced {
		balanced[i].ID = fmt.Sprintf("c%d", i+1)
	}
	return balanced, warnings
}

func fetchHackerNewsCandidates(
	ctx context.Context,
	client *http.Client,
	limit int,
	minScore int,
	cutoff time.Time,
) ([]rawBriefingCandidate, error) {
	body, err := fetchBriefingBytes(ctx, client, "https://hacker-news.firebaseio.com/v0/topstories.json", nil)
	if err != nil {
		return nil, err
	}
	var ids []int64
	if err := json.Unmarshal(body, &ids); err != nil {
		return nil, err
	}
	scanCount := limit * 2
	if scanCount > 55 {
		scanCount = 55
	}
	if len(ids) > scanCount {
		ids = ids[:scanCount]
	}

	type hnItem struct {
		ID          int64  `json:"id"`
		Title       string `json:"title"`
		URL         string `json:"url"`
		Text        string `json:"text"`
		Score       int    `json:"score"`
		Descendants int    `json:"descendants"`
		Time        int64  `json:"time"`
		Type        string `json:"type"`
	}

	var (
		mu  sync.Mutex
		out []rawBriefingCandidate
		wg  sync.WaitGroup
		sem = make(chan struct{}, 8)
	)
	for _, id := range ids {
		wg.Add(1)
		go func(storyID int64) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			itemURL := fmt.Sprintf("https://hacker-news.firebaseio.com/v0/item/%d.json", storyID)
			raw, err := fetchBriefingBytes(ctx, client, itemURL, nil)
			if err != nil {
				return
			}
			var item hnItem
			if err := json.Unmarshal(raw, &item); err != nil || item.Type != "story" || item.Title == "" {
				return
			}
			if item.Score < minScore {
				return
			}
			pub := time.Unix(item.Time, 0).UTC()
			if !pub.IsZero() && pub.Before(cutoff) {
				return
			}
			link := strings.TrimSpace(item.URL)
			if link == "" {
				link = fmt.Sprintf("https://news.ycombinator.com/item?id=%d", item.ID)
			}
			mu.Lock()
			out = append(out, rawBriefingCandidate{
				SourceType:  "hackernews",
				SourceName:  "Hacker News",
				Profile:     "tech-news",
				Title:       cleanBriefingText(item.Title, 200),
				URL:         link,
				Snippet:     cleanBriefingText(item.Text, briefingMaxSnippetRunes),
				Engagement:  fmt.Sprintf("%d points · %d comments", item.Score, item.Descendants),
				PublishedAt: pub,
			})
			mu.Unlock()
		}(id)
	}
	wg.Wait()
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func resolveOptionalGitHubToken() string {
	for _, key := range []string{"GITHUB_TOKEN", "UPDATE_GITHUB_TOKEN", "GH_TOKEN"} {
		if val := strings.TrimSpace(os.Getenv(key)); val != "" {
			return val
		}
	}
	return ""
}

func parseGitHubTrendingHTML(raw []byte, limit int) []rawBriefingCandidate {
	if limit <= 0 {
		limit = 12
	}
	cards := briefingGHTrendingCardRe.FindAllStringSubmatch(string(raw), -1)
	if len(cards) == 0 {
		return nil
	}
	now := time.Now().UTC()
	out := make([]rawBriefingCandidate, 0, min(limit, len(cards)))
	for _, card := range cards {
		if len(out) >= limit {
			break
		}
		block := card[1]
		repoMatch := briefingGHTrendingRepoRe.FindStringSubmatch(block)
		if len(repoMatch) < 2 {
			continue
		}
		fullName := strings.TrimSpace(repoMatch[1])
		if fullName == "" {
			continue
		}
		desc := ""
		if m := briefingGHTrendingDescRe.FindStringSubmatch(block); len(m) >= 2 {
			desc = cleanBriefingText(m[1], briefingMaxSnippetRunes)
		}
		lang := ""
		if m := briefingGHTrendingLangRe.FindStringSubmatch(block); len(m) >= 2 {
			lang = cleanBriefingText(m[1], 40)
		}
		totalStars := ""
		if m := briefingGHTrendingStarsRe.FindStringSubmatch(block); len(m) >= 2 {
			totalStars = strings.TrimSpace(m[1])
		}
		todayStars := ""
		if m := briefingGHTrendingTodayRe.FindStringSubmatch(block); len(m) >= 2 {
			todayStars = strings.TrimSpace(m[1])
		}

		metaParts := make([]string, 0, 3)
		if totalStars != "" {
			metaParts = append(metaParts, totalStars+"★")
		}
		if todayStars != "" {
			metaParts = append(metaParts, "+"+todayStars+" today")
		}
		if lang != "" {
			metaParts = append(metaParts, lang)
		}
		title := fullName
		if len(metaParts) > 0 {
			title = fmt.Sprintf("%s (%s)", fullName, strings.Join(metaParts, " · "))
		}
		engagement := ""
		if todayStars != "" && totalStars != "" {
			engagement = fmt.Sprintf("%s stars (+%s today)", totalStars, todayStars)
		} else if totalStars != "" {
			engagement = totalStars + " stars"
		} else if todayStars != "" {
			engagement = "+" + todayStars + " stars today"
		}
		out = append(out, rawBriefingCandidate{
			SourceType:  "github",
			SourceName:  "GitHub Trending",
			Profile:     "tech-blog",
			Title:       title,
			URL:         "https://github.com/" + fullName,
			Snippet:     desc,
			Engagement:  engagement,
			PublishedAt: now,
		})
	}
	return out
}

func parseGitHubReleasesAtom(repo string, raw []byte, cutoff time.Time) *rawBriefingCandidate {
	var atom atomDocument
	if err := xml.Unmarshal(raw, &atom); err != nil || len(atom.Entries) == 0 {
		return nil
	}

	var fallbackCandidate *rawBriefingCandidate
	for _, entry := range atom.Entries {
		pub := parseFlexibleTime(entry.Published)
		if pub.IsZero() {
			pub = parseFlexibleTime(entry.Updated)
		}
		if !pub.IsZero() && pub.Before(cutoff) {
			continue
		}

		link := ""
		for _, l := range entry.Links {
			if l.Href != "" && (l.Rel == "" || l.Rel == "alternate") {
				link = l.Href
				break
			}
		}
		if link == "" && len(entry.Links) > 0 {
			link = entry.Links[0].Href
		}
		link = strings.TrimSpace(link)
		if link == "" {
			link = "https://github.com/" + repo + "/releases"
		}

		rawTitle := cleanBriefingText(entry.Title, 120)
		tagFromURL := ""
		if idx := strings.Index(link, "/releases/tag/"); idx >= 0 {
			tagFromURL = strings.TrimSpace(link[idx+len("/releases/tag/"):])
			if q := strings.IndexAny(tagFromURL, "?#"); q >= 0 {
				tagFromURL = tagFromURL[:q]
			}
		}
		if rawTitle == "" {
			rawTitle = tagFromURL
		}
		if rawTitle == "" {
			continue
		}

		title := fmt.Sprintf("%s 发布 %s", repo, rawTitle)
		if strings.Contains(strings.ToLower(rawTitle), strings.ToLower(repo)) {
			title = rawTitle
		}
		snippet := entry.Content
		if snippet == "" {
			snippet = entry.Summary
		}

		cand := &rawBriefingCandidate{
			SourceType:  "github",
			SourceName:  "GitHub Release",
			Profile:     "tech-news",
			Title:       title,
			URL:         link,
			Snippet:     cleanBriefingText(snippet, briefingMaxSnippetRunes),
			Engagement:  "New Release",
			PublishedAt: pub,
		}

		// Prefer the latest stable release within cutoff; fall back to newest pre-release if none.
		isPre := briefingPrereleaseTagRe.MatchString(rawTitle) || briefingPrereleaseTagRe.MatchString(tagFromURL)
		if !isPre {
			return cand
		}
		if fallbackCandidate == nil {
			fallbackCandidate = cand
		}
	}
	return fallbackCandidate
}

func fetchGitHubCandidates(
	ctx context.Context,
	client *http.Client,
	repos []string,
	cutoff time.Time,
) ([]rawBriefingCandidate, error) {
	var (
		mu  sync.Mutex
		out []rawBriefingCandidate
		wg  sync.WaitGroup
	)

	// 1. Daily GitHub Trending via zero-quota github.com HTML (completely immune to api.github.com rate limit).
	wg.Add(1)
	go func() {
		defer wg.Done()
		var trendingItems []rawBriefingCandidate
		if raw, err := fetchBriefingBytes(ctx, client, "https://github.com/trending?since=daily", map[string]string{
			"Accept": "text/html,application/xhtml+xml",
		}); err == nil {
			trendingItems = parseGitHubTrendingHTML(raw, 12)
		}

		// Optional authenticated API fallback only if Trending HTML returned nothing and a GitHub token is configured.
		if len(trendingItems) == 0 {
			if token := resolveOptionalGitHubToken(); token != "" {
				since := time.Now().UTC().AddDate(0, 0, -7).Format("2006-01-02")
				searchURL := fmt.Sprintf(
					"https://api.github.com/search/repositories?q=%s&sort=stars&order=desc&per_page=10",
					url.QueryEscape(fmt.Sprintf("created:>%s stars:>120", since)),
				)
				if raw, err := fetchBriefingBytes(ctx, client, searchURL, map[string]string{
					"Accept":        "application/vnd.github+json",
					"Authorization": "Bearer " + token,
				}); err == nil {
					var parsed struct {
						Items []struct {
							FullName    string   `json:"full_name"`
							HTMLURL     string   `json:"html_url"`
							Description string   `json:"description"`
							Stars       int      `json:"stargazers_count"`
							Language    string   `json:"language"`
							Topics      []string `json:"topics"`
							CreatedAt   string   `json:"created_at"`
						} `json:"items"`
					}
					if json.Unmarshal(raw, &parsed) == nil {
						for _, repo := range parsed.Items {
							desc := cleanBriefingText(repo.Description, briefingMaxSnippetRunes)
							if len(repo.Topics) > 0 {
								desc = strings.TrimSpace(desc + " | Topics: " + strings.Join(repo.Topics[:min(6, len(repo.Topics))], ", "))
							}
							trendingItems = append(trendingItems, rawBriefingCandidate{
								SourceType:  "github",
								SourceName:  "GitHub Trending",
								Profile:     "tech-blog",
								Title:       fmt.Sprintf("%s (%d★ · %s)", repo.FullName, repo.Stars, repo.Language),
								URL:         repo.HTMLURL,
								Snippet:     desc,
								Engagement:  fmt.Sprintf("%d stars", repo.Stars),
								PublishedAt: parseFlexibleTime(repo.CreatedAt),
							})
						}
					}
				}
			}
		}

		if len(trendingItems) > 0 {
			mu.Lock()
			out = append(out, trendingItems...)
			mu.Unlock()
		}
	}()

	// 2. Watched repo latest releases via zero-quota releases.atom feeds (fetched concurrently).
	sem := make(chan struct{}, 6)
	for _, repo := range repos {
		trimmed := strings.TrimSpace(strings.Trim(repo, "/"))
		if !strings.Contains(trimmed, "/") {
			continue
		}
		wg.Add(1)
		go func(targetRepo string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			atomURL := fmt.Sprintf("https://github.com/%s/releases.atom", targetRepo)
			raw, err := fetchBriefingBytes(ctx, client, atomURL, map[string]string{
				"Accept": "application/atom+xml, application/xml, text/xml",
			})
			if err != nil {
				return
			}
			if cand := parseGitHubReleasesAtom(targetRepo, raw, cutoff); cand != nil {
				mu.Lock()
				out = append(out, *cand)
				mu.Unlock()
			}
		}(trimmed)
	}

	wg.Wait()
	return out, nil
}

type rssDocument struct {
	Channel struct {
		Items []struct {
			Title       string `xml:"title"`
			Link        string `xml:"link"`
			Description string `xml:"description"`
			Content     string `xml:"encoded"`
			PubDate     string `xml:"pubDate"`
		} `xml:"item"`
	} `xml:"channel"`
}

type atomDocument struct {
	Entries []struct {
		Title   string `xml:"title"`
		Links   []struct {
			Href string `xml:"href,attr"`
			Rel  string `xml:"rel,attr"`
		} `xml:"link"`
		Summary   string `xml:"summary"`
		Content   string `xml:"content"`
		Updated   string `xml:"updated"`
		Published string `xml:"published"`
	} `xml:"entry"`
}

func fetchRSSFeedCandidates(
	ctx context.Context,
	client *http.Client,
	feed LoomexBriefingRSSFeed,
	cutoff time.Time,
) ([]rawBriefingCandidate, error) {
	raw, err := fetchBriefingBytes(ctx, client, feed.URL, nil)
	if err != nil {
		return nil, err
	}
	profile := strings.TrimSpace(feed.Profile)
	if profile == "" {
		profile = "tech-news"
	}
	sourceName := strings.TrimSpace(feed.Name)
	if sourceName == "" {
		sourceName = "RSS"
	}

	bucket := "ai-tech"
	switch strings.ToLower(profile) {
	case "moyu", "china-tech", "gaming", "lifestyle":
		bucket = "moyu"
	case "finance", "business", "economy", "markets":
		bucket = "finance"
	case "politics", "world", "current-affairs", "news":
		bucket = "politics"
	default:
		lowerName := strings.ToLower(sourceName)
		matched := false
		for _, kw := range []string{"cnbc", "financial times", "ft ", "wsj", "bloomberg", "reuters business", "华尔街见闻", "财联社", "财经", "金融", "格隆汇", "第一财经", "雪球"} {
			if strings.Contains(lowerName, kw) {
				bucket = "finance"
				matched = true
				break
			}
		}
		if !matched {
			for _, kw := range []string{"bbc", "guardian", "联合早报", "澎湃", "凤凰", "参考消息", "时事", "政治", "国际", "aljazeera", "nytimes world"} {
				if strings.Contains(lowerName, kw) {
					bucket = "politics"
					matched = true
					break
				}
			}
		}
		if !matched {
			for _, kw := range []string{"虎嗅", "爱范儿", "机核", "摸鱼", "吃瓜"} {
				if strings.Contains(lowerName, kw) {
					bucket = "moyu"
					break
				}
			}
		}
	}

	var out []rawBriefingCandidate

	// Try RSS 2.0 first
	var rss rssDocument
	if xml.Unmarshal(raw, &rss) == nil && len(rss.Channel.Items) > 0 {
		for _, it := range rss.Channel.Items {
			if len(out) >= 10 {
				break
			}
			pub := parseFlexibleTime(it.PubDate)
			if !pub.IsZero() && pub.Before(cutoff) {
				continue
			}
			snippet := it.Description
			if snippet == "" {
				snippet = it.Content
			}
			out = append(out, rawBriefingCandidate{
				Bucket:      bucket,
				SourceType:  "rss",
				SourceName:  sourceName,
				Profile:     profile,
				Title:       cleanBriefingText(it.Title, 200),
				URL:         strings.TrimSpace(it.Link),
				Snippet:     cleanBriefingText(snippet, briefingMaxSnippetRunes),
				PublishedAt: pub,
			})
		}
		return out, nil
	}

	// Fallback to Atom
	var atom atomDocument
	if err := xml.Unmarshal(raw, &atom); err != nil {
		return nil, err
	}
	for _, entry := range atom.Entries {
		if len(out) >= 10 {
			break
		}
		pub := parseFlexibleTime(entry.Published)
		if pub.IsZero() {
			pub = parseFlexibleTime(entry.Updated)
		}
		if !pub.IsZero() && pub.Before(cutoff) {
			continue
		}
		link := ""
		for _, l := range entry.Links {
			if l.Href != "" && (l.Rel == "" || l.Rel == "alternate") {
				link = l.Href
				break
			}
		}
		if link == "" && len(entry.Links) > 0 {
			link = entry.Links[0].Href
		}
		snippet := entry.Summary
		if snippet == "" {
			snippet = entry.Content
		}
		out = append(out, rawBriefingCandidate{
			Bucket:      bucket,
			SourceType:  "rss",
			SourceName:  sourceName,
			Profile:     profile,
			Title:       cleanBriefingText(entry.Title, 200),
			URL:         strings.TrimSpace(link),
			Snippet:     cleanBriefingText(snippet, briefingMaxSnippetRunes),
			PublishedAt: pub,
		})
	}
	return out, nil
}

func fetchRedditCandidates(
	ctx context.Context,
	client *http.Client,
	subreddit string,
	limit int,
	cutoff time.Time,
) ([]rawBriefingCandidate, error) {
	target := fmt.Sprintf("https://www.reddit.com/r/%s/top.json?t=day&limit=%d", url.PathEscape(subreddit), limit)
	raw, err := fetchBriefingBytes(ctx, client, target, map[string]string{
		"Accept": "application/json",
	})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Data struct {
			Children []struct {
				Data struct {
					Title       string  `json:"title"`
					SelfText    string  `json:"selftext"`
					URL         string  `json:"url"`
					Permalink   string  `json:"permalink"`
					Score       int     `json:"score"`
					NumComments int     `json:"num_comments"`
					CreatedUTC  float64 `json:"created_utc"`
					Stickied    bool    `json:"stickied"`
				} `json:"data"`
			} `json:"children"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	var out []rawBriefingCandidate
	for _, ch := range parsed.Data.Children {
		d := ch.Data
		if d.Stickied || d.Score < 40 || d.Title == "" {
			continue
		}
		pub := time.Unix(int64(d.CreatedUTC), 0).UTC()
		if !pub.IsZero() && pub.Before(cutoff) {
			continue
		}
		link := strings.TrimSpace(d.URL)
		if link == "" && d.Permalink != "" {
			link = "https://www.reddit.com" + d.Permalink
		}
		out = append(out, rawBriefingCandidate{
			SourceType:  "reddit",
			SourceName:  "r/" + subreddit,
			Profile:     "tech-news",
			Title:       cleanBriefingText(d.Title, 200),
			URL:         link,
			Snippet:     cleanBriefingText(d.SelfText, briefingMaxSnippetRunes),
			Engagement:  fmt.Sprintf("%d upvotes · %d comments", d.Score, d.NumComments),
			PublishedAt: pub,
		})
	}
	return out, nil
}

func fetchTelegramCandidates(
	ctx context.Context,
	client *http.Client,
	channel string,
	limit int,
	cutoff time.Time,
) ([]rawBriefingCandidate, error) {
	target := fmt.Sprintf("https://t.me/s/%s", url.PathEscape(channel))
	raw, err := fetchBriefingBytes(ctx, client, target, nil)
	if err != nil {
		return nil, err
	}
	matches := briefingTGMsgRe.FindAllStringSubmatch(string(raw), -1)
	if len(matches) == 0 {
		return nil, nil
	}
	var out []rawBriefingCandidate
	// Traverse from newest to oldest
	for i := len(matches) - 1; i >= 0 && len(out) < limit; i-- {
		m := matches[i]
		text := cleanBriefingText(m[1], briefingMaxSnippetRunes)
		if len([]rune(text)) < 20 {
			continue
		}
		pub := parseFlexibleTime(m[3])
		if !pub.IsZero() && pub.Before(cutoff) {
			continue
		}
		title := text
		if runes := []rune(title); len(runes) > 64 {
			title = string(runes[:64]) + "…"
		}
		out = append(out, rawBriefingCandidate{
			Bucket:      "moyu",
			SourceType:  "telegram",
			SourceName:  "TG @" + channel,
			Profile:     "moyu",
			Title:       title,
			URL:         strings.TrimSpace(m[2]),
			Snippet:     text,
			PublishedAt: pub,
		})
	}
	return out, nil
}

func fetchChinaHotSourceCandidates(
	ctx context.Context,
	client *http.Client,
	sourceKey string,
	cutoff time.Time,
) ([]rawBriefingCandidate, error) {
	switch sourceKey {
	// 金融 / 财经
	case "wallstreetcn":
		return fetchWallstreetCNCandidates(ctx, client, cutoff)
	case "cls":
		return fetchCLSCandidates(ctx, client)
	case "jin10":
		return fetchNewsNowFeedWithMeta(ctx, client, "jin10", "jin10", "金十数据", "finance", "finance", 12, false)
	case "gelonghui":
		return fetchNewsNowFeedWithMeta(ctx, client, "gelonghui", "gelonghui", "格隆汇", "finance", "finance", 12, false)
	case "xueqiu":
		return fetchNewsNowFeedWithMeta(ctx, client, "xueqiu-hotstock", "xueqiu", "雪球热股", "finance", "finance", 10, false)
	// 科技热榜
	case "ithome_hot":
		return fetchNewsNowFeedWithMeta(ctx, client, "ithome", "ithome_hot", "IT之家热榜", "ai-tech", "tech-news", 12, false)
	case "solidot":
		return fetchNewsNowFeedWithMeta(ctx, client, "solidot", "solidot", "Solidot 奇客", "ai-tech", "tech-news", 10, false)
	// 政治 / 国际 / 时事
	case "zaobao":
		return fetchNewsNowFeedWithMeta(ctx, client, "zaobao", "zaobao", "联合早报", "politics", "politics", 14, false)
	case "thepaper":
		return fetchThePaperHotCandidates(ctx, client)
	case "ifeng":
		return fetchNewsNowFeedWithMeta(ctx, client, "ifeng", "ifeng", "凤凰网热点", "politics", "politics", 12, false)
	case "cankaoxiaoxi":
		return fetchNewsNowFeedWithMeta(ctx, client, "cankaoxiaoxi", "cankaoxiaoxi", "参考消息", "politics", "politics", 12, false)
	case "sputniknewscn":
		return fetchNewsNowFeedWithMeta(ctx, client, "sputniknewscn", "sputniknewscn", "国际时事快讯", "politics", "politics", 10, false)
	// 摸鱼热榜 / 社区 / 视频
	case "zhihu_hot":
		return fetchZhihuHotCandidates(ctx, client)
	case "weibo":
		return fetchWeiboHotCandidates(ctx, client)
	case "hupu":
		return fetchHupuHotCandidates(ctx, client)
	case "tieba":
		return fetchTiebaHotCandidates(ctx, client)
	case "v2ex":
		return fetchV2EXHotCandidates(ctx, client, cutoff)
	case "juejin":
		return fetchJuejinHotCandidates(ctx, client)
	case "bilibili":
		return fetchBilibiliPopularCandidates(ctx, client, cutoff)
	case "douyin":
		return fetchDouyinHotCandidates(ctx, client)
	case "coolapk":
		return fetchCoolapkHotCandidates(ctx, client)
	case "baidu":
		return fetchBaiduHotCandidates(ctx, client)
	case "toutiao":
		return fetchToutiaoHotCandidates(ctx, client)
	case "zhihu_daily", "zhihu":
		return fetchZhihuDailyCandidates(ctx, client)
	default:
		return nil, nil
	}
}

// isOfficialPropagandaHeadline strips dry official press-release slogans from public hot lists
// so the moyu/gossip bucket stays focused on real internet discussions, workplace drama, and viral memes.
func isOfficialPropagandaHeadline(title string) bool {
	s := strings.TrimSpace(title)
	if s == "" {
		return true
	}
	blocked := []string{
		"中纪委", "中央纪委", "习近平", "国务院常务", "全国人大", "全国政协",
		"外交部回应", "外交部发言人", "国新办", "贯彻落实", "高质量发展",
		"重要讲话", "民生为要", "步履不停", "中国式现代化", "牢记嘱托",
		"奋进新征程", "主题教育", "党中央", "两会", "新华社评", "人民日报评",
	}
	for _, kw := range blocked {
		if strings.Contains(s, kw) {
			return true
		}
	}
	return false
}

type newsNowResponse struct {
	Items []struct {
		ID    any    `json:"id"`
		Title string `json:"title"`
		URL   string `json:"url"`
		Extra struct {
			Info  string `json:"info"`
			Hover string `json:"hover"`
		} `json:"extra"`
	} `json:"items"`
}

func fetchNewsNowFeed(
	ctx context.Context,
	client *http.Client,
	feedID string,
	sourceType string,
	sourceName string,
	limit int,
) ([]rawBriefingCandidate, error) {
	return fetchNewsNowFeedWithMeta(ctx, client, feedID, sourceType, sourceName, "moyu", "moyu", limit, true)
}

func fetchNewsNowFeedWithMeta(
	ctx context.Context,
	client *http.Client,
	feedID string,
	sourceType string,
	sourceName string,
	bucket string,
	profile string,
	limit int,
	filterPropaganda bool,
) ([]rawBriefingCandidate, error) {
	target := "https://newsnow.busiyi.world/api/s?id=" + url.QueryEscape(feedID)
	raw, err := fetchBriefingBytes(ctx, client, target, map[string]string{
		"Accept": "application/json",
	})
	if err != nil {
		return nil, err
	}
	var parsed newsNowResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]rawBriefingCandidate, 0, min(limit, len(parsed.Items)))
	for idx, it := range parsed.Items {
		if len(out) >= limit {
			break
		}
		title := cleanBriefingText(it.Title, 180)
		if title == "" || (filterPropaganda && isOfficialPropagandaHeadline(title)) {
			continue
		}
		eng := fmt.Sprintf("热榜 #%d", idx+1)
		if info := strings.TrimSpace(it.Extra.Info); info != "" {
			eng += " · " + info
		}
		out = append(out, rawBriefingCandidate{
			Bucket:      bucket,
			SourceType:  sourceType,
			SourceName:  sourceName,
			Profile:     profile,
			Title:       title,
			URL:         strings.TrimSpace(it.URL),
			Snippet:     cleanBriefingText(it.Extra.Hover, briefingMaxSnippetRunes),
			Engagement:  eng,
			PublishedAt: now,
		})
	}
	return out, nil
}

func fetchWallstreetCNCandidates(
	ctx context.Context,
	client *http.Client,
	cutoff time.Time,
) ([]rawBriefingCandidate, error) {
	// Primary: official WallstreetCN global information flow API (articles with full summaries).
	raw, err := fetchBriefingBytes(
		ctx,
		client,
		"https://api-one-wscn.awtmt.com/apiv1/content/information-flow?channel=global&accept=article&limit=18",
		map[string]string{"Accept": "application/json"},
	)
	if err == nil {
		var parsed struct {
			Code int `json:"code"`
			Data struct {
				Items []struct {
					Resource struct {
						Title        string `json:"title"`
						ContentShort string `json:"content_short"`
						URI          string `json:"uri"`
						DisplayTime  int64  `json:"display_time"`
						SourceName   string `json:"source_name"`
					} `json:"resource"`
				} `json:"items"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &parsed) == nil && len(parsed.Data.Items) > 0 {
			out := make([]rawBriefingCandidate, 0, min(14, len(parsed.Data.Items)))
			for idx, it := range parsed.Data.Items {
				if len(out) >= 14 {
					break
				}
				res := it.Resource
				title := cleanBriefingText(res.Title, 180)
				if title == "" {
					continue
				}
				pub := time.Unix(res.DisplayTime, 0).UTC()
				if res.DisplayTime > 0 && pub.Before(cutoff) {
					continue
				}
				eng := fmt.Sprintf("华尔街见闻要闻 #%d", idx+1)
				if sn := strings.TrimSpace(res.SourceName); sn != "" {
					eng += " · " + sn
				}
				out = append(out, rawBriefingCandidate{
					Bucket:      "finance",
					SourceType:  "wallstreetcn",
					SourceName:  "华尔街见闻",
					Profile:     "finance",
					Title:       title,
					URL:         strings.TrimSpace(res.URI),
					Snippet:     cleanBriefingText(res.ContentShort, briefingMaxSnippetRunes),
					Engagement:  eng,
					PublishedAt: pub,
				})
			}
			if len(out) > 0 {
				return out, nil
			}
		}
	}
	// Fallback: NewsNow cached WallstreetCN hot list
	return fetchNewsNowFeedWithMeta(ctx, client, "wallstreetcn-hot", "wallstreetcn", "华尔街见闻", "finance", "finance", 14, false)
}

func fetchCLSCandidates(ctx context.Context, client *http.Client) ([]rawBriefingCandidate, error) {
	hot, errHot := fetchNewsNowFeedWithMeta(ctx, client, "cls-hot", "cls", "财联社热门", "finance", "finance", 10, false)
	tele, errTele := fetchNewsNowFeedWithMeta(ctx, client, "cls-telegraph", "cls", "财联社电报", "finance", "finance", 8, false)
	out := make([]rawBriefingCandidate, 0, len(hot)+len(tele))
	out = append(out, hot...)
	out = append(out, tele...)
	if len(out) == 0 {
		if errHot != nil {
			return nil, errHot
		}
		return nil, errTele
	}
	return out, nil
}

func fetchThePaperHotCandidates(ctx context.Context, client *http.Client) ([]rawBriefingCandidate, error) {
	// Primary: official ThePaper rightSidebar hotNews API (domestic & international current affairs)
	raw, err := fetchBriefingBytes(
		ctx,
		client,
		"https://cache.thepaper.cn/contentapi/wwwIndex/rightSidebar",
		map[string]string{"Accept": "application/json"},
	)
	if err == nil {
		var parsed struct {
			ResultCode int `json:"resultCode"`
			Data       struct {
				HotNews []struct {
					ContID         string `json:"contId"`
					Name           string `json:"name"`
					PubTime        string `json:"pubTime"`
					InteractionNum string `json:"interactionNum"`
					PraiseTimes    string `json:"praiseTimes"`
				} `json:"hotNews"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &parsed) == nil && len(parsed.Data.HotNews) > 0 {
			now := time.Now().UTC()
			out := make([]rawBriefingCandidate, 0, min(14, len(parsed.Data.HotNews)))
			for idx, item := range parsed.Data.HotNews {
				if len(out) >= 14 {
					break
				}
				title := cleanBriefingText(item.Name, 180)
				if title == "" {
					continue
				}
				link := ""
				if id := strings.TrimSpace(item.ContID); id != "" {
					link = "https://www.thepaper.cn/newsDetail_forward_" + id
				}
				engParts := []string{fmt.Sprintf("澎湃热榜 #%d", idx+1)}
				if item.PubTime != "" {
					engParts = append(engParts, item.PubTime)
				}
				if item.InteractionNum != "" && item.InteractionNum != "0" {
					engParts = append(engParts, item.InteractionNum+" 互动")
				}
				out = append(out, rawBriefingCandidate{
					Bucket:      "politics",
					SourceType:  "thepaper",
					SourceName:  "澎湃新闻",
					Profile:     "current-affairs",
					Title:       title,
					URL:         link,
					Snippet:     "",
					Engagement:  strings.Join(engParts, " · "),
					PublishedAt: now,
				})
			}
			if len(out) > 0 {
				return out, nil
			}
		}
	}
	return fetchNewsNowFeedWithMeta(ctx, client, "thepaper", "thepaper", "澎湃新闻", "politics", "current-affairs", 14, false)
}

func fetchZhihuHotCandidates(ctx context.Context, client *http.Client) ([]rawBriefingCandidate, error) {
	// Primary: official Zhihu v4 hot-list API (no auth required, returns top 15 with full excerpt + heat + answer count).
	raw, err := fetchBriefingBytes(ctx, client, "https://api.zhihu.com/topstory/hot-list?limit=15", map[string]string{
		"Accept": "application/json",
	})
	if err == nil {
		var parsed struct {
			Data []struct {
				DetailText string `json:"detail_text"`
				Target     struct {
					ID          int64  `json:"id"`
					Title       string `json:"title"`
					Excerpt     string `json:"excerpt"`
					AnswerCount int    `json:"answer_count"`
				} `json:"target"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &parsed) == nil && len(parsed.Data) > 0 {
			now := time.Now().UTC()
			out := make([]rawBriefingCandidate, 0, min(12, len(parsed.Data)))
			for idx, item := range parsed.Data {
				if len(out) >= 12 {
					break
				}
				title := cleanBriefingText(item.Target.Title, 160)
				if title == "" || isOfficialPropagandaHeadline(title) {
					continue
				}
				link := ""
				if item.Target.ID > 0 {
					link = fmt.Sprintf("https://www.zhihu.com/question/%d", item.Target.ID)
				}
				engParts := []string{fmt.Sprintf("知乎榜 #%d", idx+1)}
				if d := strings.TrimSpace(item.DetailText); d != "" {
					engParts = append(engParts, d)
				}
				if item.Target.AnswerCount > 0 {
					engParts = append(engParts, fmt.Sprintf("%d 回答", item.Target.AnswerCount))
				}
				out = append(out, rawBriefingCandidate{
					Bucket:      "moyu",
					SourceType:  "zhihu_hot",
					SourceName:  "知乎热榜",
					Profile:     "moyu",
					Title:       title,
					URL:         link,
					Snippet:     cleanBriefingText(item.Target.Excerpt, briefingMaxSnippetRunes),
					Engagement:  strings.Join(engParts, " · "),
					PublishedAt: now,
				})
			}
			if len(out) > 0 {
				return out, nil
			}
		}
	}
	// Fallback: NewsNow cached Zhihu hot list.
	return fetchNewsNowFeed(ctx, client, "zhihu", "zhihu_hot", "知乎热榜", 12)
}

func fetchWeiboHotCandidates(ctx context.Context, client *http.Client) ([]rawBriefingCandidate, error) {
	return fetchNewsNowFeed(ctx, client, "weibo", "weibo", "微博热搜", 12)
}

func fetchHupuHotCandidates(ctx context.Context, client *http.Client) ([]rawBriefingCandidate, error) {
	return fetchNewsNowFeed(ctx, client, "hupu", "hupu", "虎扑步行街", 12)
}

func fetchTiebaHotCandidates(ctx context.Context, client *http.Client) ([]rawBriefingCandidate, error) {
	raw, err := fetchBriefingBytes(ctx, client, "https://tieba.baidu.com/hottopic/browse/topicList", map[string]string{
		"Accept": "application/json",
	})
	if err == nil {
		var parsed struct {
			Data struct {
				BangTopic struct {
					TopicList []struct {
						TopicID    int64  `json:"topic_id"`
						TopicName  string `json:"topic_name"`
						TopicDesc  string `json:"topic_desc"`
						Abstract   string `json:"abstract"`
						TopicURL   string `json:"topic_url"`
						DiscussNum int64  `json:"discuss_num"`
					} `json:"topic_list"`
				} `json:"bang_topic"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &parsed) == nil && len(parsed.Data.BangTopic.TopicList) > 0 {
			now := time.Now().UTC()
			out := make([]rawBriefingCandidate, 0, 12)
			for idx, tp := range parsed.Data.BangTopic.TopicList {
				if len(out) >= 12 {
					break
				}
				title := cleanBriefingText(tp.TopicName, 140)
				if title == "" || isOfficialPropagandaHeadline(title) {
					continue
				}
				desc := tp.TopicDesc
				if desc == "" {
					desc = tp.Abstract
				}
				link := strings.TrimSpace(tp.TopicURL)
				if link == "" && tp.TopicID > 0 {
					link = fmt.Sprintf("https://tieba.baidu.com/hottopic/browse/hottopic?topic_id=%d", tp.TopicID)
				}
				eng := fmt.Sprintf("贴吧热议 #%d", idx+1)
				if tp.DiscussNum > 10000 {
					eng += fmt.Sprintf(" · %.1f万讨论", float64(tp.DiscussNum)/10000.0)
				} else if tp.DiscussNum > 0 {
					eng += fmt.Sprintf(" · %d 讨论", tp.DiscussNum)
				}
				out = append(out, rawBriefingCandidate{
					Bucket:      "moyu",
					SourceType:  "tieba",
					SourceName:  "贴吧热议",
					Profile:     "moyu",
					Title:       title,
					URL:         link,
					Snippet:     cleanBriefingText(desc, briefingMaxSnippetRunes),
					Engagement:  eng,
					PublishedAt: now,
				})
			}
			if len(out) > 0 {
				return out, nil
			}
		}
	}
	return fetchNewsNowFeed(ctx, client, "tieba", "tieba", "贴吧热议", 10)
}

func isLowSignalV2EXReply(text string) bool {
	s := strings.TrimSpace(text)
	runes := []rune(s)
	if len(runes) < 8 {
		return true
	}
	lower := strings.ToLower(s)
	for _, noise := range []string{"分母", "中奖", "站楼", "占楼", "拉低中奖", "分子", "感谢分享", "支持一下", "已star", "插眼", "mark", "@gmail", "@qq.com", "@163.com"} {
		if strings.Contains(lower, noise) {
			return true
		}
	}
	return false
}

func fetchV2EXTopReplies(ctx context.Context, client *http.Client, topicID int64) string {
	if topicID <= 0 {
		return ""
	}
	raw, err := fetchBriefingBytes(ctx, client, fmt.Sprintf("https://www.v2ex.com/api/replies/show.json?topic_id=%d", topicID), map[string]string{
		"Accept": "application/json",
	})
	if err != nil {
		return ""
	}
	var replies []struct {
		Content string `json:"content"`
		Member  struct {
			Username string `json:"username"`
		} `json:"member"`
	}
	if err := json.Unmarshal(raw, &replies); err != nil || len(replies) == 0 {
		return ""
	}
	picked := make([]string, 0, 3)
	for _, r := range replies {
		if len(picked) >= 3 {
			break
		}
		clean := cleanBriefingText(r.Content, 110)
		if isLowSignalV2EXReply(clean) {
			continue
		}
		user := strings.TrimSpace(r.Member.Username)
		if user != "" {
			picked = append(picked, fmt.Sprintf("@%s：%s", user, clean))
		} else {
			picked = append(picked, clean)
		}
	}
	if len(picked) == 0 {
		return ""
	}
	return "【真实网友神评】" + strings.Join(picked, " / ")
}

func fetchV2EXHotCandidates(ctx context.Context, client *http.Client, cutoff time.Time) ([]rawBriefingCandidate, error) {
	raw, err := fetchBriefingBytes(ctx, client, "https://www.v2ex.com/api/topics/hot.json", map[string]string{
		"Accept": "application/json",
	})
	if err != nil {
		return nil, err
	}
	var topics []struct {
		ID      int64  `json:"id"`
		Title   string `json:"title"`
		URL     string `json:"url"`
		Content string `json:"content"`
		Replies int    `json:"replies"`
		Created int64  `json:"created"`
		Node    struct {
			Title string `json:"title"`
		} `json:"node"`
	}
	if err := json.Unmarshal(raw, &topics); err != nil {
		return nil, err
	}
	type v2exPicked struct {
		topicID int64
		cand    rawBriefingCandidate
	}
	picked := make([]v2exPicked, 0, min(12, len(topics)))
	for _, t := range topics {
		if len(picked) >= 12 {
			break
		}
		if strings.TrimSpace(t.Title) == "" {
			continue
		}
		pub := time.Unix(t.Created, 0).UTC()
		if !pub.IsZero() && pub.Before(cutoff) {
			continue
		}
		link := strings.TrimSpace(t.URL)
		if link == "" && t.ID > 0 {
			link = fmt.Sprintf("https://www.v2ex.com/t/%d", t.ID)
		}
		eng := fmt.Sprintf("%d 条回复", t.Replies)
		if t.Node.Title != "" {
			eng = fmt.Sprintf("节点 %s · %d 条回复", t.Node.Title, t.Replies)
		}
		picked = append(picked, v2exPicked{
			topicID: t.ID,
			cand: rawBriefingCandidate{
				Bucket:      "moyu",
				SourceType:  "v2ex",
				SourceName:  "V2EX 热门",
				Profile:     "moyu",
				Title:       cleanBriefingText(t.Title, 180),
				URL:         link,
				Snippet:     cleanBriefingText(t.Content, 360),
				Engagement:  eng,
				PublishedAt: pub,
			},
		})
	}

	// Concurrently enrich the top 6 hottest V2EX threads with real human replies so LLM quotes genuine spicy comments.
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i := 0; i < min(6, len(picked)); i++ {
		if picked[i].topicID <= 0 {
			continue
		}
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			if commentSnip := fetchV2EXTopReplies(ctx, client, picked[idx].topicID); commentSnip != "" {
				if picked[idx].cand.Snippet != "" {
					picked[idx].cand.Snippet += " | " + commentSnip
				} else {
					picked[idx].cand.Snippet = commentSnip
				}
			}
		}(i)
	}
	wg.Wait()

	out := make([]rawBriefingCandidate, 0, len(picked))
	for _, p := range picked {
		out = append(out, p.cand)
	}
	return out, nil
}

func fetchJuejinHotCandidates(ctx context.Context, client *http.Client) ([]rawBriefingCandidate, error) {
	raw, err := fetchBriefingBytes(ctx, client, "https://api.juejin.cn/content_api/v1/content/article_rank?category_id=1&type=hot", map[string]string{
		"Accept": "application/json",
	})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Data []struct {
			Content struct {
				ContentID string `json:"content_id"`
				Title     string `json:"title"`
				Brief     string `json:"brief"`
			} `json:"content"`
			Counter struct {
				View         int `json:"view"`
				Like         int `json:"like"`
				CommentCount int `json:"comment_count"`
			} `json:"content_counter"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]rawBriefingCandidate, 0, min(10, len(parsed.Data)))
	for _, it := range parsed.Data {
		if len(out) >= 10 {
			break
		}
		title := cleanBriefingText(it.Content.Title, 180)
		if title == "" || it.Content.ContentID == "" {
			continue
		}
		out = append(out, rawBriefingCandidate{
			Bucket:      "ai-tech",
			SourceType:  "juejin",
			SourceName:  "掘金热榜",
			Profile:     "tech-blog",
			Title:       title,
			URL:         "https://juejin.cn/post/" + it.Content.ContentID,
			Snippet:     cleanBriefingText(it.Content.Brief, briefingMaxSnippetRunes),
			Engagement:  fmt.Sprintf("%d 浏览 · %d 点赞 · %d 评论", it.Counter.View, it.Counter.Like, it.Counter.CommentCount),
			PublishedAt: now,
		})
	}
	return out, nil
}

func fetchDouyinHotCandidates(ctx context.Context, client *http.Client) ([]rawBriefingCandidate, error) {
	return fetchNewsNowFeed(ctx, client, "douyin", "douyin", "抖音热榜", 12)
}

func fetchCoolapkHotCandidates(ctx context.Context, client *http.Client) ([]rawBriefingCandidate, error) {
	return fetchNewsNowFeed(ctx, client, "coolapk", "coolapk", "酷安热榜", 10)
}

func normalizeBilibiliCoverURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "//") {
		s = "https:" + s
	} else if strings.HasPrefix(s, "http://") {
		s = "https://" + strings.TrimPrefix(s, "http://")
	}
	parsed, err := url.Parse(s)
	if err != nil || parsed.Scheme != "https" {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	if !strings.HasSuffix(host, ".hdslb.com") && host != "archive.biliimg.com" {
		return ""
	}
	// Strip existing @... resize suffix if any, then append a crisp 16:9 WebP thumbnail suffix.
	base := s
	if atIdx := strings.IndexByte(base, '@'); atIdx > 0 {
		base = base[:atIdx]
	}
	return base + "@672w_378h_1c.webp"
}

func formatVideoDuration(seconds int) string {
	if seconds <= 0 {
		return ""
	}
	h := seconds / 3600
	m := (seconds % 3600) / 60
	s := seconds % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func formatChinesePlayCount(views int) string {
	if views <= 0 {
		return ""
	}
	if views >= 100000000 {
		return fmt.Sprintf("%.1f亿播放", float64(views)/100000000.0)
	}
	if views >= 10000 {
		return fmt.Sprintf("%.1f万播放", float64(views)/10000.0)
	}
	return fmt.Sprintf("%d播放", views)
}

func isSkippedBilibiliPartition(tname string) bool {
	s := strings.TrimSpace(tname)
	for _, kw := range []string{"番剧", "国产动画", "国创", "连载动画", "完结动画", "布袋戏", "资讯", "新闻"} {
		if strings.Contains(s, kw) {
			return true
		}
	}
	return false
}

func isLowSignalBilibiliReply(text string) bool {
	s := strings.TrimSpace(text)
	runes := []rune(s)
	if len(runes) < 8 {
		return true
	}
	lower := strings.ToLower(s)
	for _, noise := range []string{"三连", "催更", "第一", "热乎", "前排", "打卡", "来晚了", "已三连", "抽奖", "桌游已上线", "周边已上线", "优惠券", "领券", "淘宝", "拼多多", "京东"} {
		if strings.Contains(lower, noise) {
			return true
		}
	}
	return false
}

func fetchBilibiliTopReplies(ctx context.Context, client *http.Client, aid int64) string {
	if aid <= 0 {
		return ""
	}
	target := fmt.Sprintf("https://api.bilibili.com/x/v2/reply?type=1&oid=%d&sort=2&ps=5", aid)
	raw, err := fetchBriefingBytes(ctx, client, target, map[string]string{
		"Accept": "application/json",
	})
	if err != nil {
		return ""
	}
	var parsed struct {
		Code int `json:"code"`
		Data struct {
			Replies []struct {
				Like    int `json:"like"`
				Content struct {
					Message string `json:"message"`
				} `json:"content"`
				Member struct {
					Uname string `json:"uname"`
				} `json:"member"`
			} `json:"replies"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.Code != 0 || len(parsed.Data.Replies) == 0 {
		return ""
	}
	picked := make([]string, 0, 2)
	for _, r := range parsed.Data.Replies {
		if len(picked) >= 2 {
			break
		}
		clean := cleanBriefingText(r.Content.Message, 110)
		if isLowSignalBilibiliReply(clean) {
			continue
		}
		uname := strings.TrimSpace(r.Member.Uname)
		if uname != "" && r.Like >= 50 {
			picked = append(picked, fmt.Sprintf("@%s(%d赞)：%s", uname, r.Like, clean))
		} else if uname != "" {
			picked = append(picked, fmt.Sprintf("@%s：%s", uname, clean))
		} else {
			picked = append(picked, clean)
		}
	}
	if len(picked) == 0 {
		return ""
	}
	return "【B站真实热评】" + strings.Join(picked, " / ")
}

type bilibiliRawVideo struct {
	AID         int64  `json:"aid"`
	Title       string `json:"title"`
	BVID        string `json:"bvid"`
	Pic         string `json:"pic"`
	Desc        string `json:"desc"`
	TName       string `json:"tname"`
	Duration    int    `json:"duration"`
	PubDate     int64  `json:"pubdate"`
	ShortLinkV2 string `json:"short_link_v2"`
	Owner       struct {
		Name string `json:"name"`
	} `json:"owner"`
	RcmdReason struct {
		Content string `json:"content"`
	} `json:"rcmd_reason"`
	Stat struct {
		View    int `json:"view"`
		Danmaku int `json:"danmaku"`
		Reply   int `json:"reply"`
		Like    int `json:"like"`
	} `json:"stat"`
}

func fetchBilibiliVideoFeed(ctx context.Context, client *http.Client, endpoint string) ([]bilibiliRawVideo, error) {
	raw, err := fetchBriefingBytes(ctx, client, endpoint, map[string]string{
		"Accept": "application/json",
	})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Code int `json:"code"`
		Data struct {
			List []bilibiliRawVideo `json:"list"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if parsed.Code != 0 {
		return nil, fmt.Errorf("bilibili api code %d", parsed.Code)
	}
	return parsed.Data.List, nil
}

func fetchBilibiliPopularCandidates(ctx context.Context, client *http.Client, cutoff time.Time) ([]rawBriefingCandidate, error) {
	// Fetch 4 complementary Bilibili video feeds concurrently:
	// 1) 综合热门 (fresh trending), 2) 全站热榜, 3) 生活搞笑榜 (rid=160), 4) 娱乐吃瓜榜 (rid=5).
	type feedSpec struct {
		label string
		url   string
		cap   int
	}
	specs := []feedSpec{
		{label: "B站热门", url: "https://api.bilibili.com/x/web-interface/popular?ps=25&pn=1", cap: 6},
		{label: "B站热榜", url: "https://api.bilibili.com/x/web-interface/ranking/v2?rid=0&type=all", cap: 4},
		{label: "B站生活搞笑", url: "https://api.bilibili.com/x/web-interface/ranking/v2?rid=160&type=all", cap: 3},
		{label: "B站娱乐吃瓜", url: "https://api.bilibili.com/x/web-interface/ranking/v2?rid=5&type=all", cap: 3},
	}

	type feedRes struct {
		spec   feedSpec
		videos []bilibiliRawVideo
		err    error
	}
	results := make([]feedRes, len(specs))
	var wg sync.WaitGroup
	for i, sp := range specs {
		wg.Add(1)
		go func(idx int, s feedSpec) {
			defer wg.Done()
			vids, err := fetchBilibiliVideoFeed(ctx, client, s.url)
			results[idx] = feedRes{spec: s, videos: vids, err: err}
		}(i, sp)
	}
	wg.Wait()

	type pickedVideo struct {
		aid  int64
		cand rawBriefingCandidate
	}
	seenBVID := make(map[string]struct{})
	picked := make([]pickedVideo, 0, 14)
	var firstErr error

	// Allow slightly wider lookback (72h) for ranking charts since viral videos stay hot for 2-3 days.
	videoCutoff := cutoff.Add(-36 * time.Hour)

	for _, res := range results {
		if res.err != nil {
			if firstErr == nil {
				firstErr = res.err
			}
			continue
		}
		taken := 0
		for _, v := range res.videos {
			if taken >= res.spec.cap || len(picked) >= 14 {
				break
			}
			title := cleanBriefingText(v.Title, 180)
			if title == "" || isOfficialPropagandaHeadline(title) || isSkippedBilibiliPartition(v.TName) {
				continue
			}
			key := strings.TrimSpace(v.BVID)
			if key == "" {
				key = title
			}
			if _, ok := seenBVID[key]; ok {
				continue
			}
			pub := time.Unix(v.PubDate, 0).UTC()
			if !pub.IsZero() && pub.Before(videoCutoff) {
				continue
			}
			// Skip ultra-long full movies/livestream VODs (> 45 min) to keep briefing videos snackable.
			if v.Duration > 45*60 {
				continue
			}
			seenBVID[key] = struct{}{}

			link := strings.TrimSpace(v.ShortLinkV2)
			if link == "" && v.BVID != "" {
				link = "https://www.bilibili.com/video/" + v.BVID
			}
			coverURL := normalizeBilibiliCoverURL(v.Pic)
			durStr := formatVideoDuration(v.Duration)
			playStr := formatChinesePlayCount(v.Stat.View)
			author := cleanBriefingText(v.Owner.Name, 40)

			snippet := cleanBriefingText(v.Desc, 260)
			if v.RcmdReason.Content != "" {
				snippet = strings.TrimSpace("[" + v.RcmdReason.Content + "] " + snippet)
			}
			engParts := make([]string, 0, 4)
			if v.TName != "" {
				engParts = append(engParts, v.TName)
			}
			if playStr != "" {
				engParts = append(engParts, playStr)
			}
			if durStr != "" {
				engParts = append(engParts, durStr)
			}
			if v.Stat.Reply > 0 {
				engParts = append(engParts, fmt.Sprintf("%d 评论", v.Stat.Reply))
			}

			picked = append(picked, pickedVideo{
				aid: v.AID,
				cand: rawBriefingCandidate{
					Bucket:        "moyu",
					SourceType:    "bilibili",
					SourceName:    res.spec.label,
					Profile:       "moyu",
					Title:         title,
					URL:           link,
					CoverURL:      coverURL,
					MediaType:     "video",
					VideoDuration: durStr,
					PlayCount:     playStr,
					AuthorName:    author,
					Snippet:       snippet,
					Engagement:    strings.Join(engParts, " · "),
					PublishedAt:   pub,
				},
			})
			taken++
		}
	}

	if len(picked) == 0 && firstErr != nil {
		return nil, firstErr
	}

	// Concurrently enrich the top 8 picked Bilibili videos with real high-like viewer comments.
	var replyWG sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i := 0; i < min(8, len(picked)); i++ {
		if picked[i].aid <= 0 {
			continue
		}
		replyWG.Add(1)
		go func(idx int) {
			defer replyWG.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			if commentSnip := fetchBilibiliTopReplies(ctx, client, picked[idx].aid); commentSnip != "" {
				if picked[idx].cand.Snippet != "" {
					picked[idx].cand.Snippet += " | " + commentSnip
				} else {
					picked[idx].cand.Snippet = commentSnip
				}
			}
		}(i)
	}
	replyWG.Wait()

	out := make([]rawBriefingCandidate, 0, len(picked))
	for _, p := range picked {
		out = append(out, p.cand)
	}
	return out, nil
}

func fetchBaiduHotCandidates(ctx context.Context, client *http.Client) ([]rawBriefingCandidate, error) {
	raw, err := fetchBriefingBytes(ctx, client, "https://top.baidu.com/api/board?platform=wise&tab=realtime", map[string]string{
		"Accept": "application/json",
	})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Data struct {
			Cards []struct {
				Content []struct {
					Content []struct {
						IsTop    bool   `json:"isTop"`
						Index    int    `json:"index"`
						Word     string `json:"word"`
						Desc     string `json:"desc"`
						HotScore string `json:"hotScore"`
						URL      string `json:"url"`
					} `json:"content"`
				} `json:"content"`
			} `json:"cards"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]rawBriefingCandidate, 0, 12)
	for _, card := range parsed.Data.Cards {
		for _, grp := range card.Content {
			for _, item := range grp.Content {
				if len(out) >= 12 {
					return out, nil
				}
				if item.IsTop {
					continue
				}
				word := cleanBriefingText(item.Word, 120)
				if word == "" || isOfficialPropagandaHeadline(word) {
					continue
				}
				link := "https://www.baidu.com/s?wd=" + url.QueryEscape(word)
				eng := fmt.Sprintf("热搜榜 #%d", item.Index+1)
				if item.HotScore != "" {
					eng += " · 热度 " + item.HotScore
				}
				out = append(out, rawBriefingCandidate{
					Bucket:      "moyu",
					SourceType:  "baidu",
					SourceName:  "百度热搜",
					Profile:     "moyu",
					Title:       word,
					URL:         link,
					Snippet:     cleanBriefingText(item.Desc, briefingMaxSnippetRunes),
					Engagement:  eng,
					PublishedAt: now,
				})
			}
		}
	}
	return out, nil
}

func fetchToutiaoHotCandidates(ctx context.Context, client *http.Client) ([]rawBriefingCandidate, error) {
	raw, err := fetchBriefingBytes(ctx, client, "https://www.toutiao.com/hot-event/hot-board/?origin=toutiao_pc", map[string]string{
		"Accept": "application/json",
	})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Data []struct {
			ClusterID string `json:"ClusterIdStr"`
			Title     string `json:"Title"`
			HotValue  string `json:"HotValue"`
			Label     string `json:"Label"`
			URL       string `json:"Url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]rawBriefingCandidate, 0, 12)
	for idx, it := range parsed.Data {
		if len(out) >= 12 {
			break
		}
		title := cleanBriefingText(it.Title, 140)
		if title == "" || isOfficialPropagandaHeadline(title) {
			continue
		}
		link := strings.TrimSpace(it.URL)
		if qIdx := strings.IndexByte(link, '?'); qIdx > 0 {
			link = link[:qIdx]
		}
		if link == "" && it.ClusterID != "" {
			link = "https://www.toutiao.com/trending/" + it.ClusterID + "/"
		}
		eng := fmt.Sprintf("热榜 #%d", idx+1)
		if it.HotValue != "" {
			eng += " · 热度 " + it.HotValue
		}
		out = append(out, rawBriefingCandidate{
			Bucket:      "moyu",
			SourceType:  "toutiao",
			SourceName:  "头条热榜",
			Profile:     "moyu",
			Title:       title,
			URL:         link,
			Snippet:     "",
			Engagement:  eng,
			PublishedAt: now,
		})
	}
	return out, nil
}

func fetchZhihuDailyCandidates(ctx context.Context, client *http.Client) ([]rawBriefingCandidate, error) {
	raw, err := fetchBriefingBytes(ctx, client, "https://daily.zhihu.com/api/4/news/latest", map[string]string{
		"Accept": "application/json",
	})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Stories []struct {
			Title string `json:"title"`
			URL   string `json:"url"`
			Hint  string `json:"hint"`
		} `json:"stories"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]rawBriefingCandidate, 0, min(6, len(parsed.Stories)))
	for _, st := range parsed.Stories {
		if len(out) >= 6 {
			break
		}
		title := cleanBriefingText(st.Title, 160)
		if title == "" {
			continue
		}
		out = append(out, rawBriefingCandidate{
			Bucket:      "moyu",
			SourceType:  "zhihu",
			SourceName:  "知乎日报",
			Profile:     "moyu",
			Title:       title,
			URL:         strings.TrimSpace(st.URL),
			Snippet:     cleanBriefingText(st.Hint, 120),
			Engagement:  st.Hint,
			PublishedAt: now,
		})
	}
	return out, nil
}
