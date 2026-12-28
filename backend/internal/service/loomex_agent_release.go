package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	LoomexAgentReleaseRepo              = "yang1395592280/loomex-agent-releases"
	LoomexAgentMobileReleaseRepo        = "yang1395592280/loomex-agent-mobile-releases"
	DefaultLoomexReleasePublicBaseURL   = "https://dl.loomex.cfd"
	loomexAgentLatestManifestURL        = "https://github.com/" + LoomexAgentReleaseRepo + "/releases/latest/download/latest.json"
	loomexAgentLatestGitHubAPIURL       = "https://api.github.com/repos/" + LoomexAgentReleaseRepo + "/releases/latest"
	loomexAgentReleasesPageURL          = "https://github.com/" + LoomexAgentReleaseRepo + "/releases/latest"
	loomexAgentMobileLatestManifestURL  = "https://github.com/" + LoomexAgentMobileReleaseRepo + "/releases/latest/download/latest.json"
	loomexAgentMobileLatestGitHubAPIURL = "https://api.github.com/repos/" + LoomexAgentMobileReleaseRepo + "/releases/latest"
	loomexAgentMobileReleasesPageURL    = "https://github.com/" + LoomexAgentMobileReleaseRepo + "/releases/latest"
	loomexAgentReleaseCacheTTL          = 5 * time.Minute
	loomexAgentRefreshMinInterval       = 15 * time.Second
	loomexAgentManifestMaxBytes         = 2 * 1024 * 1024
)

// resolveLoomexReleasePublicBaseURL returns the configured primary R2/CDN public base URL.
// Override via LOOMEX_RELEASE_PUBLIC_BASE_URL to rotate the download domain without rebuilding clients.
func resolveLoomexReleasePublicBaseURL() string {
	raw := strings.TrimSpace(os.Getenv("LOOMEX_RELEASE_PUBLIC_BASE_URL"))
	if raw == "" {
		return DefaultLoomexReleasePublicBaseURL
	}
	if strings.EqualFold(raw, "off") || strings.EqualFold(raw, "disabled") {
		return ""
	}
	if !strings.HasPrefix(raw, "https://") {
		return DefaultLoomexReleasePublicBaseURL
	}
	return strings.TrimRight(raw, "/")
}

func isAllowedLoomexReleaseDownloadURL(downloadURL string, publicBaseURL string) bool {
	if strings.HasPrefix(downloadURL, "https://github.com/") ||
		strings.HasPrefix(downloadURL, "https://objects.githubusercontent.com/") ||
		strings.HasPrefix(downloadURL, DefaultLoomexReleasePublicBaseURL+"/") {
		return true
	}
	if publicBaseURL != "" && strings.HasPrefix(downloadURL, strings.TrimRight(publicBaseURL, "/")+"/") {
		return true
	}
	return false
}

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
	Mobile       *LoomexAgentLatestRelease `json:"mobile,omitempty"`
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

func cloneLoomexAgentRelease(src *LoomexAgentLatestRelease) *LoomexAgentLatestRelease {
	if src == nil {
		return nil
	}
	cp := *src
	cp.Assets = append([]LoomexAgentReleaseAsset(nil), src.Assets...)
	if src.Mobile != nil {
		cp.Mobile = cloneLoomexAgentRelease(src.Mobile)
	}
	return &cp
}

func classifyLoomexAgentReleaseAsset(name string) (platform string, format string) {
	lower := strings.ToLower(strings.TrimSpace(name))
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(lower)), ".")
	format = ext

	switch {
	case ext == "apk" || ext == "aab" || strings.Contains(lower, "android"):
		return "android", format
	case ext == "ipa" || strings.Contains(lower, "-ios") || strings.Contains(lower, "_ios") || strings.HasPrefix(lower, "ios-"):
		return "ios", format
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
	return parseLoomexAgentReleasePayloadForRepo(raw, LoomexAgentReleaseRepo, "Loomex Agent")
}

func parseLoomexAgentReleasePayloadForRepo(raw []byte, repo string, defaultTitlePrefix string) (*LoomexAgentLatestRelease, error) {
	var payload githubReleasePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	tag := strings.TrimSpace(payload.TagName)
	version := strings.TrimPrefix(strings.TrimPrefix(tag, "v"), "V")
	htmlURL := strings.TrimSpace(payload.HTMLURL)
	if htmlURL == "" {
		if tag != "" {
			htmlURL = fmt.Sprintf("https://github.com/%s/releases/tag/%s", repo, tag)
		} else {
			htmlURL = fmt.Sprintf("https://github.com/%s/releases/latest", repo)
		}
	}
	name := strings.TrimSpace(payload.Name)
	if name == "" && tag != "" {
		name = defaultTitlePrefix + " " + tag
	}

	out := &LoomexAgentLatestRelease{
		Repo:        repo,
		TagName:     tag,
		Version:     version,
		Name:        name,
		Body:        strings.TrimSpace(payload.Body),
		HTMLURL:     htmlURL,
		PublishedAt: strings.TrimSpace(payload.PublishedAt),
		Assets:      make([]LoomexAgentReleaseAsset, 0, len(payload.Assets)),
	}

	publicBaseURL := resolveLoomexReleasePublicBaseURL()
	for _, asset := range payload.Assets {
		assetName := strings.TrimSpace(asset.Name)
		downloadURL := strings.TrimSpace(asset.BrowserDownloadURL)
		if assetName == "" || downloadURL == "" {
			continue
		}
		lowerName := strings.ToLower(assetName)
		if lowerName == "latest.json" || strings.HasSuffix(lowerName, ".sig") {
			continue
		}
		if !isAllowedLoomexReleaseDownloadURL(downloadURL, publicBaseURL) {
			continue
		}
		if strings.HasPrefix(lowerName, "sha256sums") && strings.HasSuffix(lowerName, ".txt") {
			out.ChecksumsURL = downloadURL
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

func fetchLoomexAgentReleaseFromURL(
	ctx context.Context,
	client *http.Client,
	targetURL string,
	repo string,
	defaultTitlePrefix string,
) (*LoomexAgentLatestRelease, error) {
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
	return parseLoomexAgentReleasePayloadForRepo(body, repo, defaultTitlePrefix)
}

func (s *LoomexAgentService) getLatestDesktopRelease(ctx context.Context, forceRefresh bool) (*LoomexAgentLatestRelease, error) {
	if s != nil {
		s.releaseCacheMu.RLock()
		cached := s.cachedRelease
		cachedAt := s.cachedReleaseAt
		s.releaseCacheMu.RUnlock()

		if cached != nil {
			age := time.Since(cachedAt)
			if (!forceRefresh && age < loomexAgentReleaseCacheTTL) || (forceRefresh && age < loomexAgentRefreshMinInterval) {
				return cloneLoomexAgentRelease(cached), nil
			}
		}
	}

	fetchCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 8 * time.Second}

	var (
		rel *LoomexAgentLatestRelease
		err error
	)

	// 1. Primary (domestic-friendly zero-egress R2 CDN): <R2_PUBLIC_BASE_URL>/desktop/latest/latest.json
	if publicBase := resolveLoomexReleasePublicBaseURL(); publicBase != "" {
		r2URL := fmt.Sprintf("%s/desktop/latest/latest.json?_t=%d", publicBase, time.Now().Unix())
		if r2Rel, r2Err := fetchLoomexAgentReleaseFromURL(
			fetchCtx,
			client,
			r2URL,
			LoomexAgentReleaseRepo,
			"Loomex Agent",
		); r2Err == nil && r2Rel != nil && len(r2Rel.Assets) > 0 {
			rel = r2Rel
		} else {
			err = r2Err
		}
	}

	// 2. Dual-insurance fallback: GitHub static latest.json (avoids api.github.com anonymous rate limits)
	if rel == nil || len(rel.Assets) == 0 {
		rel, err = fetchLoomexAgentReleaseFromURL(
			fetchCtx,
			client,
			loomexAgentLatestManifestURL,
			LoomexAgentReleaseRepo,
			"Loomex Agent",
		)
	}
	if err != nil || rel == nil || len(rel.Assets) == 0 {
		if fallback, fallbackErr := fetchLoomexAgentReleaseFromURL(
			fetchCtx,
			client,
			loomexAgentLatestGitHubAPIURL,
			LoomexAgentReleaseRepo,
			"Loomex Agent",
		); fallbackErr == nil && fallback != nil {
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
				return cloneLoomexAgentRelease(stale), nil
			}
		}
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("failed to fetch latest loomex agent release")
	}

	if s != nil {
		s.releaseCacheMu.Lock()
		s.cachedRelease = cloneLoomexAgentRelease(rel)
		s.cachedReleaseAt = time.Now()
		s.releaseCacheMu.Unlock()
	}

	return rel, nil
}

// GetLatestMobileRelease fetches and caches the latest public Loomex Agent Mobile release manifest (Android / iOS).
func (s *LoomexAgentService) GetLatestMobileRelease(ctx context.Context, forceRefresh bool) (*LoomexAgentLatestRelease, error) {
	if s != nil {
		s.mobileReleaseCacheMu.RLock()
		cached := s.cachedMobileRelease
		cachedAt := s.cachedMobileReleaseAt
		s.mobileReleaseCacheMu.RUnlock()

		if cached != nil {
			age := time.Since(cachedAt)
			if (!forceRefresh && age < loomexAgentReleaseCacheTTL) || (forceRefresh && age < loomexAgentRefreshMinInterval) {
				return cloneLoomexAgentRelease(cached), nil
			}
		}
	}

	fetchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 8 * time.Second}

	var (
		rel *LoomexAgentLatestRelease
		err error
	)

	// 1. Primary (domestic-friendly zero-egress R2 CDN): <R2_PUBLIC_BASE_URL>/mobile/latest/latest.json
	if publicBase := resolveLoomexReleasePublicBaseURL(); publicBase != "" {
		r2URL := fmt.Sprintf("%s/mobile/latest/latest.json?_t=%d", publicBase, time.Now().Unix())
		if r2Rel, r2Err := fetchLoomexAgentReleaseFromURL(
			fetchCtx,
			client,
			r2URL,
			LoomexAgentMobileReleaseRepo,
			"Loomex Agent Mobile",
		); r2Err == nil && r2Rel != nil && len(r2Rel.Assets) > 0 {
			rel = r2Rel
		} else {
			err = r2Err
		}
	}

	// 2. Dual-insurance fallback: GitHub static latest.json -> GitHub REST API
	if rel == nil || len(rel.Assets) == 0 {
		rel, err = fetchLoomexAgentReleaseFromURL(
			fetchCtx,
			client,
			loomexAgentMobileLatestManifestURL,
			LoomexAgentMobileReleaseRepo,
			"Loomex Agent Mobile",
		)
	}
	if err != nil || rel == nil || len(rel.Assets) == 0 {
		if fallback, fallbackErr := fetchLoomexAgentReleaseFromURL(
			fetchCtx,
			client,
			loomexAgentMobileLatestGitHubAPIURL,
			LoomexAgentMobileReleaseRepo,
			"Loomex Agent Mobile",
		); fallbackErr == nil && fallback != nil {
			rel = fallback
			err = nil
		}
	}

	if err != nil || rel == nil {
		if s != nil {
			s.mobileReleaseCacheMu.RLock()
			stale := s.cachedMobileRelease
			s.mobileReleaseCacheMu.RUnlock()
			if stale != nil {
				return cloneLoomexAgentRelease(stale), nil
			}
		}
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("failed to fetch latest loomex agent mobile release")
	}

	if s != nil {
		s.mobileReleaseCacheMu.Lock()
		s.cachedMobileRelease = cloneLoomexAgentRelease(rel)
		s.cachedMobileReleaseAt = time.Now()
		s.mobileReleaseCacheMu.Unlock()
	}

	return rel, nil
}

// GetLatestRelease fetches and caches the latest public Loomex Agent desktop & mobile release manifests from GitHub.
// Direct download URLs still point to GitHub Releases so users download directly from GitHub.
func (s *LoomexAgentService) GetLatestRelease(ctx context.Context, forceRefresh bool) (*LoomexAgentLatestRelease, error) {
	var (
		desktopRel *LoomexAgentLatestRelease
		desktopErr error
		mobileRel  *LoomexAgentLatestRelease
		wg         sync.WaitGroup
	)

	wg.Add(2)
	go func() {
		defer wg.Done()
		desktopRel, desktopErr = s.getLatestDesktopRelease(ctx, forceRefresh)
	}()
	go func() {
		defer wg.Done()
		if m, err := s.GetLatestMobileRelease(ctx, forceRefresh); err == nil && m != nil {
			mobileRel = m
		}
	}()
	wg.Wait()

	if desktopErr != nil || desktopRel == nil {
		return nil, desktopErr
	}
	out := cloneLoomexAgentRelease(desktopRel)
	out.Mobile = cloneLoomexAgentRelease(mobileRel)
	return out, nil
}
