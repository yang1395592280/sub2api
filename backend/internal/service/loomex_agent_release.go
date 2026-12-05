package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

const (
	LoomexAgentReleaseRepo        = "yang1395592280/loomex-agent-releases"
	loomexAgentLatestManifestURL  = "https://github.com/" + LoomexAgentReleaseRepo + "/releases/latest/download/latest.json"
	loomexAgentLatestGitHubAPIURL = "https://api.github.com/repos/" + LoomexAgentReleaseRepo + "/releases/latest"
	loomexAgentReleasesPageURL    = "https://github.com/" + LoomexAgentReleaseRepo + "/releases/latest"
	loomexAgentReleaseCacheTTL    = 5 * time.Minute
	loomexAgentRefreshMinInterval = 15 * time.Second
	loomexAgentManifestMaxBytes   = 2 * 1024 * 1024
)

type LoomexAgentReleaseAsset struct {
	Name        string `json:"name"`
	Platform    string `json:"platform"`
	Format      string `json:"format"`
	Size        int64  `json:"size"`
	DownloadURL string `json:"download_url"`
}

type LoomexAgentLatestRelease struct {
	Repo         string                    `json:"repo"`
	TagName      string                    `json:"tag_name"`
	Version      string                    `json:"version"`
	Name         string                    `json:"name"`
	Body         string                    `json:"body"`
	HTMLURL      string                    `json:"html_url"`
	PublishedAt  string                    `json:"published_at"`
	ChecksumsURL string                    `json:"checksums_url,omitempty"`
	Assets       []LoomexAgentReleaseAsset `json:"assets"`
}

type githubReleasePayload struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	Body        string `json:"body"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
	Assets      []struct {
		Name               string `json:"name"`
		Size               int64  `json:"size"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func classifyLoomexAgentReleaseAsset(name string) (platform string, format string) {
	lower := strings.ToLower(strings.TrimSpace(name))
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(lower)), ".")
	format = ext

	switch {
	case strings.Contains(lower, "macos") || strings.Contains(lower, "darwin") || ext == "dmg":
		if strings.Contains(lower, "arm64") || strings.Contains(lower, "aarch64") || strings.Contains(lower, "apple-silicon") {
			return "macos-arm64", format
		}
		if strings.Contains(lower, "x64") || strings.Contains(lower, "x86_64") || strings.Contains(lower, "intel") {
			return "macos-x64", format
		}
		return "macos", format
	case strings.Contains(lower, "win") || ext == "exe" || ext == "msi":
		if strings.Contains(lower, "arm64") || strings.Contains(lower, "aarch64") {
			return "windows-arm64", format
		}
		return "windows-x64", format
	case strings.Contains(lower, "linux") || ext == "deb" || ext == "appimage" || ext == "rpm":
		if strings.Contains(lower, "arm64") || strings.Contains(lower, "aarch64") {
			return "linux-arm64", format
		}
		return "linux-amd64", format
	default:
		return "other", format
	}
}

func parseLoomexAgentReleasePayload(raw []byte) (*LoomexAgentLatestRelease, error) {
	var payload githubReleasePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	tag := strings.TrimSpace(payload.TagName)
	version := strings.TrimPrefix(strings.TrimPrefix(tag, "v"), "V")
	htmlURL := strings.TrimSpace(payload.HTMLURL)
	if htmlURL == "" {
		if tag != "" {
			htmlURL = fmt.Sprintf("https://github.com/%s/releases/tag/%s", LoomexAgentReleaseRepo, tag)
		} else {
			htmlURL = loomexAgentReleasesPageURL
		}
	}
	name := strings.TrimSpace(payload.Name)
	if name == "" && tag != "" {
		name = "Loomex Agent " + tag
	}

	out := &LoomexAgentLatestRelease{
		Repo:        LoomexAgentReleaseRepo,
		TagName:     tag,
		Version:     version,
		Name:        name,
		Body:        strings.TrimSpace(payload.Body),
		HTMLURL:     htmlURL,
		PublishedAt: strings.TrimSpace(payload.PublishedAt),
		Assets:      make([]LoomexAgentReleaseAsset, 0, len(payload.Assets)),
	}

	for _, asset := range payload.Assets {
		assetName := strings.TrimSpace(asset.Name)
		downloadURL := strings.TrimSpace(asset.BrowserDownloadURL)
		if assetName == "" || downloadURL == "" {
			continue
		}
		lowerName := strings.ToLower(assetName)
		if lowerName == "latest.json" {
			continue
		}
		if strings.HasPrefix(lowerName, "sha256sums") && strings.HasSuffix(lowerName, ".txt") {
			out.ChecksumsURL = downloadURL
			continue
		}
		if !strings.HasPrefix(downloadURL, "https://github.com/") && !strings.HasPrefix(downloadURL, "https://objects.githubusercontent.com/") {
			continue
		}
		platform, format := classifyLoomexAgentReleaseAsset(assetName)
		out.Assets = append(out.Assets, LoomexAgentReleaseAsset{
			Name:        assetName,
			Platform:    platform,
			Format:      format,
			Size:        asset.Size,
			DownloadURL: downloadURL,
		})
	}
	return out, nil
}

func fetchLoomexAgentReleaseFromURL(ctx context.Context, client *http.Client, targetURL string) (*LoomexAgentLatestRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json, application/json")
	req.Header.Set("User-Agent", "Loomex-Sub2API-ReleaseFetcher/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("upstream release endpoint returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, loomexAgentManifestMaxBytes))
	if err != nil {
		return nil, err
	}
	return parseLoomexAgentReleasePayload(body)
}

// GetLatestRelease fetches and caches the latest public Loomex Agent release manifest from GitHub.
// Direct download URLs still point to GitHub Releases so users download directly from GitHub.
func (s *LoomexAgentService) GetLatestRelease(ctx context.Context, forceRefresh bool) (*LoomexAgentLatestRelease, error) {
	if s != nil {
		s.releaseCacheMu.RLock()
		cached := s.cachedRelease
		cachedAt := s.cachedReleaseAt
		s.releaseCacheMu.RUnlock()

		if cached != nil {
			age := time.Since(cachedAt)
			if (!forceRefresh && age < loomexAgentReleaseCacheTTL) || (forceRefresh && age < loomexAgentRefreshMinInterval) {
				cp := *cached
				cp.Assets = append([]LoomexAgentReleaseAsset(nil), cached.Assets...)
				return &cp, nil
			}
		}
	}

	fetchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 10 * time.Second}

	// Prefer static latest.json to avoid api.github.com unauthenticated 60 req/hr rate limits.
	rel, err := fetchLoomexAgentReleaseFromURL(fetchCtx, client, loomexAgentLatestManifestURL)
	if err != nil || rel == nil || len(rel.Assets) == 0 {
		if fallback, fallbackErr := fetchLoomexAgentReleaseFromURL(fetchCtx, client, loomexAgentLatestGitHubAPIURL); fallbackErr == nil && fallback != nil {
			rel = fallback
			err = nil
		}
	}

	if err != nil || rel == nil {
		if s != nil {
			s.releaseCacheMu.RLock()
			stale := s.cachedRelease
			s.releaseCacheMu.RUnlock()
			if stale != nil {
				cp := *stale
				cp.Assets = append([]LoomexAgentReleaseAsset(nil), stale.Assets...)
				return &cp, nil
			}
		}
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("failed to fetch latest loomex agent release")
	}

	if s != nil {
		s.releaseCacheMu.Lock()
		cp := *rel
		cp.Assets = append([]LoomexAgentReleaseAsset(nil), rel.Assets...)
		s.cachedRelease = &cp
		s.cachedReleaseAt = time.Now()
		s.releaseCacheMu.Unlock()
	}

	return rel, nil
}
