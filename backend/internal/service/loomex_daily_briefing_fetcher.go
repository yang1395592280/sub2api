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
	briefingFetchMaxConcurrency = 6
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
	ID          string
	SourceType  string // hackernews | rss | github | reddit | telegram
	SourceName  string
	Profile     string // tech-news | tech-blog | ai-creator
	Title       string
	URL         string
	Snippet     string
	Engagement  string
	PublishedAt time.Time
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
	req.Header.Set("User-Agent", "LoomexHorizonBot/1.0 (+https://www.loomex.lol)")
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
		it.ID = fmt.Sprintf("c%d", len(deduped)+1)
		deduped = append(deduped, it)
	}

	// Cap total candidates sent to LLM to keep token budget predictable
	if len(deduped) > 90 {
		deduped = deduped[:90]
	}
	return deduped, warnings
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

	var out []rawBriefingCandidate

	// Try RSS 2.0 first
	var rss rssDocument
	if xml.Unmarshal(raw, &rss) == nil && len(rss.Channel.Items) > 0 {
		for _, it := range rss.Channel.Items {
			if len(out) >= 8 {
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
		if len(out) >= 8 {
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
			SourceType:  "telegram",
			SourceName:  "TG @" + channel,
			Profile:     "tech-news",
			Title:       title,
			URL:         strings.TrimSpace(m[2]),
			Snippet:     text,
			PublishedAt: pub,
		})
	}
	return out, nil
}
