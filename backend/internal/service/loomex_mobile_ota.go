package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	loomexMobileOTAManifestCacheTTL    = 60 * time.Second
	loomexMobileOTANotFoundCacheTTL    = 30 * time.Second
	loomexMobileOTARefreshMinInterval  = 10 * time.Second
	loomexMobileOTAManifestMaxBytes    = 4 * 1024 * 1024
	loomexMobileOTABundleZipMaxBytes   = 64 * 1024 * 1024
	loomexMobileOTASingleAssetMaxBytes = 32 * 1024 * 1024
	loomexMobileOTAMaxCachedBundles    = 4
)

var (
	ErrMobileOTAInvalidInput = errors.New("invalid mobile OTA request parameter")
	ErrMobileOTANotFound     = errors.New("mobile OTA update or asset not found")

	mobileOTARuntimeVersionRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)
	mobileOTAAssetKeyRe       = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)
	mobileOTAUpdateIDRe       = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// MobileOTASourceAsset describes a single asset inside ota-manifest.json uploaded to GitHub Releases.
type MobileOTASourceAsset struct {
	Hash          string `json:"hash"`
	Key           string `json:"key"`
	ContentType   string `json:"contentType"`
	FileExtension string `json:"fileExtension,omitempty"`
	Path          string `json:"path"`
}

// MobileOTAPlatformBundle describes platform-specific launchAsset and static assets.
type MobileOTAPlatformBundle struct {
	ID          string                 `json:"id,omitempty"`
	LaunchAsset MobileOTASourceAsset   `json:"launchAsset"`
	Assets      []MobileOTASourceAsset `json:"assets"`
}

// MobileOTASourceManifest is the metadata document uploaded as ota-manifest.json to tag ota-r<runtimeVersion>.
type MobileOTASourceManifest struct {
	SchemaVersion   int                                `json:"schemaVersion"`
	ID              string                             `json:"id"`
	CreatedAt       string                             `json:"createdAt"`
	RuntimeVersion  string                             `json:"runtimeVersion"`
	AppVersion      string                             `json:"appVersion"`
	OTAVersion      string                             `json:"otaVersion,omitempty"`
	Notes           string                             `json:"notes,omitempty"`
	BundleZipURL    string                             `json:"bundleZipUrl"`
	BundleZipSHA256 string                             `json:"bundleZipSha256,omitempty"`
	ExpoConfig      map[string]any                     `json:"expoConfig,omitempty"`
	Platforms       map[string]MobileOTAPlatformBundle `json:"platforms"`
}

// ExpoUpdatesAsset matches the Expo Updates Protocol v1 Asset object.
type ExpoUpdatesAsset struct {
	Hash          string `json:"hash,omitempty"`
	Key           string `json:"key"`
	ContentType   string `json:"contentType"`
	FileExtension string `json:"fileExtension,omitempty"`
	URL           string `json:"url"`
}

// ExpoUpdatesManifest matches the Expo Updates Protocol v1 Manifest body.
type ExpoUpdatesManifest struct {
	ID             string             `json:"id"`
	CreatedAt      string             `json:"createdAt"`
	RuntimeVersion string             `json:"runtimeVersion"`
	LaunchAsset    ExpoUpdatesAsset   `json:"launchAsset"`
	Assets         []ExpoUpdatesAsset `json:"assets"`
	Metadata       map[string]string  `json:"metadata"`
	Extra          map[string]any     `json:"extra"`
}

// MobileOTAManifestResult represents the evaluated manifest decision for a client request.
type MobileOTAManifestResult struct {
	NoUpdateAvailable bool
	Manifest          *ExpoUpdatesManifest
	ManifestJSON      []byte
}

// MobileOTAAssetPayload represents a resolved asset file served to expo-updates.
type MobileOTAAssetPayload struct {
	ContentType string
	Data        []byte
	ETag        string
}

type cachedMobileOTAManifestEntry struct {
	manifest  *MobileOTASourceManifest
	notFound  bool
	fetchedAt time.Time
}

type cachedMobileOTABundle struct {
	updateID string
	zipURL   string
	assets   map[string]MobileOTAAssetPayload // keyed by assetKey
	lastUsed time.Time
}

type loomexMobileOTAState struct {
	mu            sync.RWMutex
	manifests     map[string]*cachedMobileOTAManifestEntry // runtimeVersion -> entry
	bundles       map[string]*cachedMobileOTABundle        // updateID (lowercase) -> extracted assets
	bundleLocksMu sync.Mutex
	bundleLocks   map[string]*sync.Mutex // per-updateID singleflight lock for zip fetch

	// Test hooks (nil in production -> default GitHub Release URL & http.Client).
	httpClient          *http.Client
	manifestURLBuilder  func(runtimeVersion string) string
	allowedZipURLVerify func(rawURL string) bool
}

func (s *LoomexAgentService) mobileOTAState() *loomexMobileOTAState {
	if s == nil {
		return &loomexMobileOTAState{
			manifests:   make(map[string]*cachedMobileOTAManifestEntry),
			bundles:     make(map[string]*cachedMobileOTABundle),
			bundleLocks: make(map[string]*sync.Mutex),
		}
	}
	s.mobileOTAOnce.Do(func() {
		s.mobileOTA = &loomexMobileOTAState{
			manifests:   make(map[string]*cachedMobileOTAManifestEntry),
			bundles:     make(map[string]*cachedMobileOTABundle),
			bundleLocks: make(map[string]*sync.Mutex),
		}
	})
	return s.mobileOTA
}

func defaultMobileOTAManifestURL(runtimeVersion string) string {
	return fmt.Sprintf(
		"https://github.com/%s/releases/download/ota-r%s/ota-manifest.json",
		LoomexAgentMobileReleaseRepo,
		url.PathEscape(runtimeVersion),
	)
}

func isAllowedMobileOTAZipURL(rawURL string) bool {
	u := strings.TrimSpace(rawURL)
	return strings.HasPrefix(u, "https://github.com/"+LoomexAgentMobileReleaseRepo+"/") ||
		strings.HasPrefix(u, "https://objects.githubusercontent.com/")
}

func normalizeOTAPlatform(raw string) (string, error) {
	p := strings.ToLower(strings.TrimSpace(raw))
	if p != "ios" && p != "android" {
		return "", fmt.Errorf("%w: unsupported expo-platform %q", ErrMobileOTAInvalidInput, raw)
	}
	return p, nil
}

func validateOTARuntimeVersion(raw string) (string, error) {
	rv := strings.TrimSpace(raw)
	if !mobileOTARuntimeVersionRe.MatchString(rv) {
		return "", fmt.Errorf("%w: invalid expo-runtime-version", ErrMobileOTAInvalidInput)
	}
	return rv, nil
}

func sanitizeZipEntryPath(raw string) (string, bool) {
	cleaned := path.Clean("/" + strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/"))
	cleaned = strings.TrimPrefix(cleaned, "/")
	if cleaned == "" || cleaned == "." || strings.HasPrefix(cleaned, "..") {
		return "", false
	}
	return cleaned, true
}

func (st *loomexMobileOTAState) client() *http.Client {
	if st.httpClient != nil {
		return st.httpClient
	}
	return &http.Client{Timeout: 25 * time.Second}
}

func (st *loomexMobileOTAState) manifestURL(runtimeVersion string) string {
	if st.manifestURLBuilder != nil {
		return st.manifestURLBuilder(runtimeVersion)
	}
	return defaultMobileOTAManifestURL(runtimeVersion)
}

func (st *loomexMobileOTAState) isAllowedZipURL(rawURL string) bool {
	if st.allowedZipURLVerify != nil {
		return st.allowedZipURLVerify(rawURL)
	}
	return isAllowedMobileOTAZipURL(rawURL)
}

func (st *loomexMobileOTAState) lockForBundle(updateID string) *sync.Mutex {
	st.bundleLocksMu.Lock()
	defer st.bundleLocksMu.Unlock()
	if m, ok := st.bundleLocks[updateID]; ok {
		return m
	}
	m := &sync.Mutex{}
	st.bundleLocks[updateID] = m
	return m
}

func (s *LoomexAgentService) getMobileOTASourceManifest(
	ctx context.Context,
	runtimeVersion string,
	forceRefresh bool,
) (*MobileOTASourceManifest, bool, error) {
	st := s.mobileOTAState()

	st.mu.RLock()
	cached := st.manifests[runtimeVersion]
	st.mu.RUnlock()

	if cached != nil {
		age := time.Since(cached.fetchedAt)
		if cached.notFound {
			if (!forceRefresh && age < loomexMobileOTANotFoundCacheTTL) || (forceRefresh && age < loomexMobileOTARefreshMinInterval) {
				return nil, true, nil
			}
		} else if cached.manifest != nil {
			if (!forceRefresh && age < loomexMobileOTAManifestCacheTTL) || (forceRefresh && age < loomexMobileOTARefreshMinInterval) {
				return cached.manifest, false, nil
			}
		}
	}

	fetchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, st.manifestURL(runtimeVersion), nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Loomex-Sub2API-MobileOTA/1.0")

	resp, err := st.client().Do(req)
	if err != nil {
		if cached != nil && cached.manifest != nil {
			return cached.manifest, false, nil
		}
		return nil, false, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		st.mu.Lock()
		st.manifests[runtimeVersion] = &cachedMobileOTAManifestEntry{
			notFound:  true,
			fetchedAt: time.Now(),
		}
		st.mu.Unlock()
		return nil, true, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if cached != nil && cached.manifest != nil {
			return cached.manifest, false, nil
		}
		return nil, false, fmt.Errorf("upstream mobile OTA manifest returned HTTP %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, loomexMobileOTAManifestMaxBytes))
	if err != nil {
		if cached != nil && cached.manifest != nil {
			return cached.manifest, false, nil
		}
		return nil, false, err
	}

	var parsed MobileOTASourceManifest
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, false, fmt.Errorf("failed to parse mobile OTA manifest: %w", err)
	}
	if strings.TrimSpace(parsed.RuntimeVersion) == "" {
		parsed.RuntimeVersion = runtimeVersion
	}
	if !st.isAllowedZipURL(parsed.BundleZipURL) {
		return nil, false, fmt.Errorf("mobile OTA manifest bundleZipUrl is not allowed")
	}

	st.mu.Lock()
	st.manifests[runtimeVersion] = &cachedMobileOTAManifestEntry{
		manifest:  &parsed,
		notFound:  false,
		fetchedAt: time.Now(),
	}
	st.mu.Unlock()

	return &parsed, false, nil
}

// GetMobileOTAManifest resolves an Expo Updates v1 manifest for the requesting platform and runtimeVersion.
// Asset URLs are rewritten to point to publicBaseURL (/api/v1/agent/mobile/ota/assets/...) so clients download via sub2api.
func (s *LoomexAgentService) GetMobileOTAManifest(
	ctx context.Context,
	platformRaw string,
	runtimeVersionRaw string,
	currentUpdateID string,
	publicBaseURL string,
	forceRefresh bool,
) (*MobileOTAManifestResult, error) {
	platform, err := normalizeOTAPlatform(platformRaw)
	if err != nil {
		return nil, err
	}
	runtimeVersion, err := validateOTARuntimeVersion(runtimeVersionRaw)
	if err != nil {
		return nil, err
	}

	src, notFound, err := s.getMobileOTASourceManifest(ctx, runtimeVersion, forceRefresh)
	if err != nil {
		return nil, err
	}
	if notFound || src == nil {
		return &MobileOTAManifestResult{NoUpdateAvailable: true}, nil
	}

	platBundle, ok := src.Platforms[platform]
	if !ok || strings.TrimSpace(platBundle.LaunchAsset.Key) == "" || strings.TrimSpace(platBundle.LaunchAsset.Path) == "" {
		return &MobileOTAManifestResult{NoUpdateAvailable: true}, nil
	}

	updateID := strings.ToLower(strings.TrimSpace(platBundle.ID))
	if updateID == "" {
		updateID = strings.ToLower(strings.TrimSpace(src.ID))
	}
	if !mobileOTAUpdateIDRe.MatchString(updateID) {
		return nil, fmt.Errorf("invalid update UUID in mobile OTA manifest")
	}

	if current := strings.ToLower(strings.TrimSpace(currentUpdateID)); current != "" && current == updateID {
		return &MobileOTAManifestResult{NoUpdateAvailable: true}, nil
	}

	baseURL := strings.TrimRight(strings.TrimSpace(publicBaseURL), "/")
	buildAssetURL := func(assetKey string) string {
		return fmt.Sprintf(
			"%s/api/v1/agent/mobile/ota/assets/%s/%s/%s",
			baseURL,
			url.PathEscape(runtimeVersion),
			url.PathEscape(updateID),
			url.PathEscape(assetKey),
		)
	}

	launchContentType := strings.TrimSpace(platBundle.LaunchAsset.ContentType)
	if launchContentType == "" {
		launchContentType = "application/javascript"
	}
	launchAsset := ExpoUpdatesAsset{
		Hash:        strings.TrimSpace(platBundle.LaunchAsset.Hash),
		Key:         strings.TrimSpace(platBundle.LaunchAsset.Key),
		ContentType: launchContentType,
		URL:         buildAssetURL(strings.TrimSpace(platBundle.LaunchAsset.Key)),
	}

	assets := make([]ExpoUpdatesAsset, 0, len(platBundle.Assets))
	for _, a := range platBundle.Assets {
		key := strings.TrimSpace(a.Key)
		if key == "" || !mobileOTAAssetKeyRe.MatchString(key) {
			continue
		}
		ext := strings.TrimSpace(a.FileExtension)
		if ext != "" && !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		ct := strings.TrimSpace(a.ContentType)
		if ct == "" {
			ct = "application/octet-stream"
		}
		assets = append(assets, ExpoUpdatesAsset{
			Hash:          strings.TrimSpace(a.Hash),
			Key:           key,
			ContentType:   ct,
			FileExtension: ext,
			URL:           buildAssetURL(key),
		})
	}

	metadata := map[string]string{
		"runtimeVersion": runtimeVersion,
	}
	if v := strings.TrimSpace(src.AppVersion); v != "" {
		metadata["appVersion"] = v
	}
	if v := strings.TrimSpace(src.OTAVersion); v != "" {
		metadata["otaVersion"] = v
	}
	if v := strings.TrimSpace(src.Notes); v != "" {
		metadata["notes"] = v
	}

	extra := make(map[string]any)
	if len(src.ExpoConfig) > 0 {
		expoClient := make(map[string]any, len(src.ExpoConfig)+1)
		for k, v := range src.ExpoConfig {
			expoClient[k] = v
		}
		if v := strings.TrimSpace(src.AppVersion); v != "" {
			expoClient["version"] = v
		}
		extra["expoClient"] = expoClient
	}

	manifest := &ExpoUpdatesManifest{
		ID:             updateID,
		CreatedAt:      strings.TrimSpace(src.CreatedAt),
		RuntimeVersion: runtimeVersion,
		LaunchAsset:    launchAsset,
		Assets:         assets,
		Metadata:       metadata,
		Extra:          extra,
	}
	manifestJSON, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}

	return &MobileOTAManifestResult{
		NoUpdateAvailable: false,
		Manifest:          manifest,
		ManifestJSON:      manifestJSON,
	}, nil
}

// GetMobileOTAAsset serves a cached asset extracted from the OTA bundle zip for the given updateID and assetKey.
func (s *LoomexAgentService) GetMobileOTAAsset(
	ctx context.Context,
	runtimeVersionRaw string,
	updateIDRaw string,
	assetKeyRaw string,
) (*MobileOTAAssetPayload, error) {
	runtimeVersion, err := validateOTARuntimeVersion(runtimeVersionRaw)
	if err != nil {
		return nil, err
	}
	updateID := strings.ToLower(strings.TrimSpace(updateIDRaw))
	if !mobileOTAUpdateIDRe.MatchString(updateID) {
		return nil, fmt.Errorf("%w: invalid updateID", ErrMobileOTAInvalidInput)
	}
	assetKey := strings.TrimSpace(assetKeyRaw)
	if !mobileOTAAssetKeyRe.MatchString(assetKey) {
		return nil, fmt.Errorf("%w: invalid assetKey", ErrMobileOTAInvalidInput)
	}

	st := s.mobileOTAState()

	// Fast path: already hydrated in memory bundle cache.
	st.mu.Lock()
	if bundle, ok := st.bundles[updateID]; ok {
		bundle.lastUsed = time.Now()
		asset, found := bundle.assets[assetKey]
		st.mu.Unlock()
		if !found {
			return nil, ErrMobileOTANotFound
		}
		return &asset, nil
	}
	st.mu.Unlock()

	src, notFound, err := s.getMobileOTASourceManifest(ctx, runtimeVersion, false)
	if err != nil {
		return nil, err
	}
	if notFound || src == nil {
		return nil, ErrMobileOTANotFound
	}

	// Ensure updateID matches one or more platforms in the manifest (or top-level ID).
	matchedBundles := findPlatformBundlesByUpdateID(src, updateID)
	if len(matchedBundles) == 0 {
		// Refresh manifest once in case a brand-new OTA was just published before cache TTL expired.
		src, notFound, err = s.getMobileOTASourceManifest(ctx, runtimeVersion, true)
		if err != nil {
			return nil, err
		}
		if notFound || src == nil {
			return nil, ErrMobileOTANotFound
		}
		matchedBundles = findPlatformBundlesByUpdateID(src, updateID)
		if len(matchedBundles) == 0 {
			return nil, ErrMobileOTANotFound
		}
	}

	// Singleflight hydrate the bundle zip for this updateID.
	bLock := st.lockForBundle(updateID)
	bLock.Lock()
	defer bLock.Unlock()

	st.mu.Lock()
	if bundle, ok := st.bundles[updateID]; ok {
		bundle.lastUsed = time.Now()
		asset, found := bundle.assets[assetKey]
		st.mu.Unlock()
		if !found {
			return nil, ErrMobileOTANotFound
		}
		return &asset, nil
	}
	st.mu.Unlock()

	assetsMap, err := st.downloadAndExtractBundle(ctx, src, matchedBundles)
	if err != nil {
		return nil, err
	}

	st.mu.Lock()
	st.bundles[updateID] = &cachedMobileOTABundle{
		updateID: updateID,
		zipURL:   src.BundleZipURL,
		assets:   assetsMap,
		lastUsed: time.Now(),
	}
	st.evictOldBundlesLocked()
	st.mu.Unlock()

	asset, found := assetsMap[assetKey]
	if !found {
		return nil, ErrMobileOTANotFound
	}
	return &asset, nil
}

func findPlatformBundlesByUpdateID(src *MobileOTASourceManifest, updateID string) []MobileOTAPlatformBundle {
	if src == nil {
		return nil
	}
	topID := strings.ToLower(strings.TrimSpace(src.ID))
	var out []MobileOTAPlatformBundle
	for _, plat := range src.Platforms {
		pid := strings.ToLower(strings.TrimSpace(plat.ID))
		if pid == "" {
			pid = topID
		}
		if pid == updateID {
			out = append(out, plat)
		}
	}
	return out
}

func (st *loomexMobileOTAState) downloadAndExtractBundle(
	ctx context.Context,
	src *MobileOTASourceManifest,
	plats []MobileOTAPlatformBundle,
) (map[string]MobileOTAAssetPayload, error) {
	if !st.isAllowedZipURL(src.BundleZipURL) {
		return nil, fmt.Errorf("mobile OTA bundleZipUrl is not allowed")
	}

	fetchCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, src.BundleZipURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Loomex-Sub2API-MobileOTA/1.0")

	resp, err := st.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("upstream mobile OTA bundle returned HTTP %d", resp.StatusCode)
	}

	zipBytes, err := io.ReadAll(io.LimitReader(resp.Body, loomexMobileOTABundleZipMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(zipBytes) > loomexMobileOTABundleZipMaxBytes {
		return nil, fmt.Errorf("mobile OTA bundle exceeds max allowed size")
	}

	if expectedHex := strings.ToLower(strings.TrimSpace(src.BundleZipSHA256)); expectedHex != "" {
		sum := sha256.Sum256(zipBytes)
		if hex.EncodeToString(sum[:]) != expectedHex {
			return nil, fmt.Errorf("mobile OTA bundle zip sha256 mismatch")
		}
	}

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return nil, fmt.Errorf("failed to open mobile OTA bundle zip: %w", err)
	}

	// Build path -> metadata lookup from all declared assets across matching platform bundles.
	wantedByPath := make(map[string]MobileOTASourceAsset)
	for _, plat := range plats {
		if p, ok := sanitizeZipEntryPath(plat.LaunchAsset.Path); ok && strings.TrimSpace(plat.LaunchAsset.Key) != "" {
			wantedByPath[p] = plat.LaunchAsset
		}
		for _, a := range plat.Assets {
			if p, ok := sanitizeZipEntryPath(a.Path); ok && strings.TrimSpace(a.Key) != "" {
				wantedByPath[p] = a
			}
		}
	}

	out := make(map[string]MobileOTAAssetPayload, len(wantedByPath))
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		cleanPath, ok := sanitizeZipEntryPath(f.Name)
		if !ok {
			continue
		}
		meta, needed := wantedByPath[cleanPath]
		if !needed {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, loomexMobileOTASingleAssetMaxBytes+1))
		_ = rc.Close()
		if readErr != nil {
			return nil, readErr
		}
		if len(data) > loomexMobileOTASingleAssetMaxBytes {
			return nil, fmt.Errorf("mobile OTA asset %q exceeds max allowed size", meta.Key)
		}

		// Verify base64url (unpadded) SHA-256 hash matches manifest if present.
		sum := sha256.Sum256(data)
		actualHash := base64.RawURLEncoding.EncodeToString(sum[:])
		if expectedHash := strings.TrimSpace(meta.Hash); expectedHash != "" && expectedHash != actualHash {
			return nil, fmt.Errorf("mobile OTA asset %q hash mismatch", meta.Key)
		}

		ct := strings.TrimSpace(meta.ContentType)
		if ct == "" {
			ct = "application/octet-stream"
		}
		out[strings.TrimSpace(meta.Key)] = MobileOTAAssetPayload{
			ContentType: ct,
			Data:        data,
			ETag:        `"` + actualHash + `"`,
		}
	}

	return out, nil
}

func (st *loomexMobileOTAState) evictOldBundlesLocked() {
	for len(st.bundles) > loomexMobileOTAMaxCachedBundles {
		var oldestKey string
		var oldestTime time.Time
		for k, v := range st.bundles {
			if oldestKey == "" || v.lastUsed.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.lastUsed
			}
		}
		if oldestKey == "" {
			break
		}
		delete(st.bundles, oldestKey)
	}
}

// BuildExpoUpdatesMultipartManifest encodes a manifest JSON body into an RFC 2046 multipart/mixed payload
// conforming to the Expo Updates v1 protocol specification.
func BuildExpoUpdatesMultipartManifest(manifestJSON []byte) (body []byte, contentType string, err error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)

	manifestHeader := make(textproto.MIMEHeader)
	manifestHeader.Set("Content-Disposition", `form-data; name="manifest"`)
	manifestHeader.Set("Content-Type", "application/json; charset=utf-8")
	part, err := mw.CreatePart(manifestHeader)
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(manifestJSON); err != nil {
		return nil, "", err
	}

	extHeader := make(textproto.MIMEHeader)
	extHeader.Set("Content-Disposition", `form-data; name="extensions"`)
	extHeader.Set("Content-Type", "application/json; charset=utf-8")
	extPart, err := mw.CreatePart(extHeader)
	if err != nil {
		return nil, "", err
	}
	if _, err := extPart.Write([]byte(`{"assetRequestHeaders":{}}`)); err != nil {
		return nil, "", err
	}

	if err := mw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), "multipart/mixed; boundary=" + mw.Boundary(), nil
}
