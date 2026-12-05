package service

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	CommunityPluginStatusPublished = "published"
	CommunityPluginStatusUnlisted  = "unlisted"
	CommunityPluginStatusBanned    = "banned"

	CommunityPluginSourceArchive = "archive"
	CommunityPluginSourceGit     = "git"

	communityPluginMaxArchiveBytes      = 10 * 1024 * 1024 // 10 MB compressed
	communityPluginMaxUncompressedBytes = 30 * 1024 * 1024 // 30 MB uncompressed
	communityPluginMaxFiles             = 300
	communityPluginDailyPublishLimit    = 10
)

var (
	ErrCommunityPluginNotFound      = errors.New("community plugin not found")
	ErrCommunityPluginInvalid       = errors.New("invalid community plugin payload")
	ErrCommunityPluginForbidden     = errors.New("not allowed to modify this community plugin")
	ErrCommunityPluginRateLimited   = errors.New("daily plugin publish limit reached")
	ErrCommunityPluginBanned        = errors.New("this plugin has been taken down by administrator")
	ErrCommunityPluginArchiveUnsafe = errors.New("plugin archive failed security validation")

	communitySlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,62}$`)
)

type CommunityPlugin struct {
	ID                int64           `json:"id"`
	Slug              string          `json:"slug"`
	AuthorUserID      int64           `json:"author_user_id"`
	AuthorName        string          `json:"author_name"`
	AuthorEmail       string          `json:"author_email,omitempty"`
	Name              string          `json:"name"`
	Description       string          `json:"description"`
	Category          string          `json:"category"`
	Tier              string          `json:"tier"`        // L1 | L2 | L3
	SourceKind        string          `json:"source_kind"` // archive | git
	GitURL            string          `json:"git_url,omitempty"`
	GitRef            string          `json:"git_ref,omitempty"`
	GitSubpath        string          `json:"git_subpath,omitempty"`
	LatestVersion     string          `json:"latest_version"`
	ArchiveFormat     string          `json:"archive_format,omitempty"` // tar.gz | zip
	ArchivePath       string          `json:"-"`
	ArchiveSHA256     string          `json:"archive_sha256,omitempty"`
	ArchiveSizeBytes  int64           `json:"archive_size_bytes"`
	FileCount         int             `json:"file_count"`
	ManifestJSON      json.RawMessage `json:"manifest_json,omitempty"`
	Permissions       []string        `json:"permissions"`
	Tags              []string        `json:"tags"`
	HasExecutableCode bool            `json:"has_executable_code"`
	HasService        bool            `json:"has_service"`
	HasPanel          bool            `json:"has_panel"`
	Status            string          `json:"status"`
	BanReason         string          `json:"ban_reason,omitempty"`
	DownloadsCount    int64           `json:"downloads_count"`
	ReportCount       int             `json:"report_count"`
	Featured          bool            `json:"featured"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`
}

type CommunityPluginReport struct {
	ID             int64     `json:"id"`
	PluginID       int64     `json:"plugin_id"`
	ReporterUserID int64     `json:"reporter_user_id"`
	ReporterEmail  string    `json:"reporter_email,omitempty"`
	Reason         string    `json:"reason"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
}

type CommunityPluginListFilter struct {
	Keyword  string
	Category string
	Tier     string
	Sort     string // popular | latest
	Status   string // admin only: published | unlisted | banned | all
	Page     int
	PageSize int
}

type CommunityPluginPublishArchiveRequest struct {
	Slug        string
	Name        string
	Description string
	Category    string
	Version     string
	Tags        []string
	Filename    string
	ArchiveData []byte
}

type CommunityPluginPublishGitRequest struct {
	Slug              string   `json:"slug"`
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	Category          string   `json:"category"`
	Version           string   `json:"version"`
	Tier              string   `json:"tier"`
	GitURL            string   `json:"git_url"`
	GitRef            string   `json:"git_ref"`
	GitSubpath        string   `json:"git_subpath"`
	Tags              []string `json:"tags"`
	Permissions       []string `json:"permissions"`
	HasExecutableCode bool     `json:"has_executable_code"`
	HasService        bool     `json:"has_service"`
	HasPanel          bool     `json:"has_panel"`
}

type CommunityPluginAdminStatusRequest struct {
	Status    string `json:"status"`
	BanReason string `json:"ban_reason"`
	Featured  *bool  `json:"featured"`
}

type CommunityPluginArchiveInspectResult struct {
	ArchiveFormat     string
	SHA256            string
	SizeBytes         int64
	FileCount         int
	ManifestRaw       json.RawMessage
	ManifestID        string
	ManifestName      string
	ManifestVersion   string
	ManifestDesc      string
	ManifestCategory  string
	Tier              string
	HasExecutableCode bool
	HasService        bool
	HasPanel          bool
	Permissions       []string
}

type LoomexCommunityPluginRepository interface {
	CountUserCommunityPublishesToday(ctx context.Context, userID int64, since time.Time) (int, error)
	LookupAuthorDisplay(ctx context.Context, userID int64) (string, error)
	GetCommunityPluginBySlug(ctx context.Context, slug string) (*CommunityPlugin, error)
	GetCommunityPluginByID(ctx context.Context, id int64) (*CommunityPlugin, error)
	UpsertCommunityPlugin(ctx context.Context, p *CommunityPlugin) (*CommunityPlugin, error)
	ListCommunityPlugins(ctx context.Context, filter CommunityPluginListFilter, publicOnly bool) ([]CommunityPlugin, int64, error)
	ListUserCommunityPlugins(ctx context.Context, userID int64) ([]CommunityPlugin, error)
	IncrementCommunityPluginDownloads(ctx context.Context, slug string) error
	UnlistUserCommunityPlugin(ctx context.Context, slug string, userID int64) error
	CreateCommunityPluginReport(ctx context.Context, pluginID, reporterUserID int64, reason string) error
	ListCommunityPluginReports(ctx context.Context, pluginID int64) ([]CommunityPluginReport, error)
	UpdateCommunityPluginAdminStatus(ctx context.Context, pluginID int64, status, banReason string, featured *bool) (*CommunityPlugin, error)
}

func communityPluginsStorageRoot() string {
	if custom := strings.TrimSpace(os.Getenv("LOOMEX_COMMUNITY_PLUGINS_DIR")); custom != "" {
		return custom
	}
	return filepath.Join("data", "community-plugins")
}

func sanitizeCommunitySlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		} else if c == ' ' || c == '.' || c == '/' {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if len(out) > 63 {
		out = out[:63]
	}
	return out
}

func isForbiddenBinaryExt(rel string) bool {
	ext := strings.ToLower(path.Ext(rel))
	switch ext {
	case ".exe", ".dll", ".so", ".dylib", ".bin", ".msi", ".dmg", ".pkg", ".appimage", ".bat", ".cmd", ".ps1":
		return true
	default:
		return false
	}
}

func validateArchiveRelPath(raw string) (string, error) {
	cleaned := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	cleaned = strings.TrimPrefix(cleaned, "./")
	if cleaned == "" || cleaned == "." {
		return "", nil
	}
	if strings.HasPrefix(cleaned, "/") || strings.Contains(cleaned, "\x00") {
		return "", fmt.Errorf("%w: absolute or null path %q", ErrCommunityPluginArchiveUnsafe, raw)
	}
	parts := strings.Split(cleaned, "/")
	for _, seg := range parts {
		if seg == ".." {
			return "", fmt.Errorf("%w: path traversal %q", ErrCommunityPluginArchiveUnsafe, raw)
		}
	}
	norm := path.Clean(cleaned)
	if norm == "." || norm == ".." || strings.HasPrefix(norm, "../") {
		return "", fmt.Errorf("%w: invalid path %q", ErrCommunityPluginArchiveUnsafe, raw)
	}
	if isForbiddenBinaryExt(norm) {
		return "", fmt.Errorf("%w: binary/executable artifact %q is not allowed", ErrCommunityPluginArchiveUnsafe, norm)
	}
	return norm, nil
}

// InspectAndValidateCommunityArchive validates a .tar.gz or .zip plugin package strictly
// and extracts manifest/tier/permissions from the real archive contents.
func InspectAndValidateCommunityArchive(data []byte) (*CommunityPluginArchiveInspectResult, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: archive is empty", ErrCommunityPluginInvalid)
	}
	if len(data) > communityPluginMaxArchiveBytes {
		return nil, fmt.Errorf("%w: archive exceeds 10MB limit", ErrCommunityPluginInvalid)
	}

	sum := sha256.Sum256(data)
	shaHex := hex.EncodeToString(sum[:])

	files := make(map[string][]byte)
	var archiveFormat string
	var totalUncompressed int64

	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		archiveFormat = "tar.gz"
		gz, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("%w: invalid gzip archive", ErrCommunityPluginInvalid)
		}
		defer gz.Close()
		tr := tar.NewReader(gz)
		for {
			hdr, err := tr.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("%w: invalid tar archive", ErrCommunityPluginInvalid)
			}
			if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
				return nil, fmt.Errorf("%w: symlinks are not allowed in plugin archives", ErrCommunityPluginArchiveUnsafe)
			}
			if hdr.Typeflag == tar.TypeDir {
				continue
			}
			if hdr.Typeflag != tar.TypeReg {
				continue
			}
			rel, err := validateArchiveRelPath(hdr.Name)
			if err != nil {
				return nil, err
			}
			if rel == "" {
				continue
			}
			if len(files) >= communityPluginMaxFiles {
				return nil, fmt.Errorf("%w: archive contains too many files (max %d)", ErrCommunityPluginArchiveUnsafe, communityPluginMaxFiles)
			}
			limited := io.LimitReader(tr, communityPluginMaxUncompressedBytes-totalUncompressed+1)
			content, err := io.ReadAll(limited)
			if err != nil {
				return nil, fmt.Errorf("%w: failed to read tar entry", ErrCommunityPluginInvalid)
			}
			totalUncompressed += int64(len(content))
			if totalUncompressed > communityPluginMaxUncompressedBytes {
				return nil, fmt.Errorf("%w: uncompressed archive exceeds 30MB limit", ErrCommunityPluginArchiveUnsafe)
			}
			files[rel] = content
		}
	} else if len(data) >= 4 && data[0] == 'P' && data[1] == 'K' {
		archiveFormat = "zip"
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, fmt.Errorf("%w: invalid zip archive", ErrCommunityPluginInvalid)
		}
		for _, f := range zr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			if f.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("%w: symlinks are not allowed in plugin archives", ErrCommunityPluginArchiveUnsafe)
			}
			rel, err := validateArchiveRelPath(f.Name)
			if err != nil {
				return nil, err
			}
			if rel == "" {
				continue
			}
			if len(files) >= communityPluginMaxFiles {
				return nil, fmt.Errorf("%w: archive contains too many files (max %d)", ErrCommunityPluginArchiveUnsafe, communityPluginMaxFiles)
			}
			rc, err := f.Open()
			if err != nil {
				return nil, fmt.Errorf("%w: failed to open zip entry", ErrCommunityPluginInvalid)
			}
			limited := io.LimitReader(rc, communityPluginMaxUncompressedBytes-totalUncompressed+1)
			content, readErr := io.ReadAll(limited)
			_ = rc.Close()
			if readErr != nil {
				return nil, fmt.Errorf("%w: failed to read zip entry", ErrCommunityPluginInvalid)
			}
			totalUncompressed += int64(len(content))
			if totalUncompressed > communityPluginMaxUncompressedBytes {
				return nil, fmt.Errorf("%w: uncompressed archive exceeds 30MB limit", ErrCommunityPluginArchiveUnsafe)
			}
			files[rel] = content
		}
	} else {
		return nil, fmt.Errorf("%w: only .tar.gz and .zip archives are supported", ErrCommunityPluginInvalid)
	}

	if len(files) == 0 {
		return nil, fmt.Errorf("%w: archive contains no files", ErrCommunityPluginInvalid)
	}

	// Normalize optional single top-level wrapper folder (e.g. my-plugin/loomex-plugin.json)
	stripPrefix := detectSingleRootPrefix(files)
	normalized := make(map[string][]byte, len(files))
	for k, v := range files {
		rel := k
		if stripPrefix != "" {
			rel = strings.TrimPrefix(k, stripPrefix)
		}
		normalized[rel] = v
	}

	res := &CommunityPluginArchiveInspectResult{
		ArchiveFormat: archiveFormat,
		SHA256:        shaHex,
		SizeBytes:     int64(len(data)),
		FileCount:     len(normalized),
		Tier:          "L1",
		Permissions:   []string{},
	}

	var manifestBytes []byte
	for _, candidate := range []string{"loomex-plugin.json", ".loomex-plugin/plugin.json", ".codex-plugin/plugin.json", ".claude-plugin/plugin.json"} {
		if b, ok := normalized[candidate]; ok {
			manifestBytes = b
			break
		}
	}

	hasSkill := false
	hasExtension := false
	hasServiceFile := false
	for rel := range normalized {
		low := strings.ToLower(rel)
		if strings.HasSuffix(low, "/skill.md") || low == "skill.md" {
			hasSkill = true
		}
		if strings.HasPrefix(low, "extensions/") && (strings.HasSuffix(low, ".ts") || strings.HasSuffix(low, ".js") || strings.HasSuffix(low, ".mjs")) {
			hasExtension = true
		}
		if low == "dist/service.mjs" || low == "service.mjs" || strings.HasPrefix(low, "service/") {
			hasServiceFile = true
		}
	}

	if len(manifestBytes) == 0 && !hasSkill && !hasExtension {
		return nil, fmt.Errorf("%w: archive must contain loomex-plugin.json or skills/*/SKILL.md", ErrCommunityPluginInvalid)
	}

	if len(manifestBytes) > 0 {
		var m map[string]any
		if err := json.Unmarshal(manifestBytes, &m); err != nil {
			return nil, fmt.Errorf("%w: loomex-plugin.json is not valid JSON", ErrCommunityPluginInvalid)
		}
		res.ManifestRaw = append(json.RawMessage(nil), manifestBytes...)
		res.ManifestID, _ = m["id"].(string)
		res.ManifestName, _ = m["name"].(string)
		res.ManifestVersion, _ = m["version"].(string)
		res.ManifestDesc, _ = m["description"].(string)
		res.ManifestCategory, _ = m["category"].(string)
		if _, ok := m["service"].(map[string]any); ok {
			res.HasService = true
		}
		if _, ok := m["panel"].(map[string]any); ok {
			res.HasPanel = true
		}
		if perms, ok := m["permissions"].([]any); ok {
			for _, item := range perms {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					res.Permissions = append(res.Permissions, strings.TrimSpace(s))
				}
			}
		}
		if exts, ok := m["extensions"].([]any); ok && len(exts) > 0 {
			hasExtension = true
		}
	}

	if hasServiceFile {
		res.HasService = true
	}
	if res.HasService {
		res.Tier = "L3"
		res.HasExecutableCode = true
	} else if hasExtension {
		res.Tier = "L2"
		res.HasExecutableCode = true
	} else {
		res.Tier = "L1"
	}

	return res, nil
}

func detectSingleRootPrefix(files map[string][]byte) string {
	var first string
	for k := range files {
		idx := strings.Index(k, "/")
		if idx <= 0 {
			return ""
		}
		root := k[:idx+1]
		if first == "" {
			first = root
		} else if first != root {
			return ""
		}
	}
	return first
}

func validatePublicGitURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 512 {
		return "", fmt.Errorf("%w: git_url is required", ErrCommunityPluginInvalid)
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", fmt.Errorf("%w: git_url must be a valid http(s) URL", ErrCommunityPluginInvalid)
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || host == "127.0.0.1" || host == "::1" || strings.HasSuffix(host, ".local") {
		return "", fmt.Errorf("%w: local/internal git URLs are not allowed", ErrCommunityPluginInvalid)
	}
	return trimmed, nil
}

func cleanStringList(items []string, maxCount, maxLen int) []string {
	out := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, raw := range items {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if len(s) > maxLen {
			s = s[:maxLen]
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
		if len(out) >= maxCount {
			break
		}
	}
	sort.Strings(out)
	return out
}

func (s *LoomexAgentService) communityRepo() (LoomexCommunityPluginRepository, error) {
	if s == nil {
		return nil, ErrCommunityPluginNotFound
	}
	repo, ok := s.repo.(LoomexCommunityPluginRepository)
	if !ok || repo == nil {
		return nil, errors.New("community plugin repository not configured")
	}
	return repo, nil
}

func (s *LoomexAgentService) PublishCommunityPluginArchive(
	ctx context.Context,
	userID int64,
	req CommunityPluginPublishArchiveRequest,
) (*CommunityPlugin, error) {
	repo, err := s.communityRepo()
	if err != nil {
		return nil, err
	}
	if userID <= 0 {
		return nil, ErrCommunityPluginForbidden
	}

	todayCount, err := repo.CountUserCommunityPublishesToday(ctx, userID, time.Now().UTC().Add(-24*time.Hour))
	if err == nil && todayCount >= communityPluginDailyPublishLimit {
		return nil, ErrCommunityPluginRateLimited
	}

	inspected, err := InspectAndValidateCommunityArchive(req.ArchiveData)
	if err != nil {
		return nil, err
	}

	slug := sanitizeCommunitySlug(req.Slug)
	if slug == "" {
		slug = sanitizeCommunitySlug(inspected.ManifestID)
	}
	if slug == "" {
		slug = sanitizeCommunitySlug(req.Name)
	}
	if slug == "" {
		slug = sanitizeCommunitySlug(inspected.ManifestName)
	}
	if !communitySlugRe.MatchString(slug) {
		return nil, fmt.Errorf("%w: slug must be 2-63 lowercase letters, digits, - or _", ErrCommunityPluginInvalid)
	}

	// Only original author can update an existing slug; banned plugins cannot be re-published
	existing, err := repo.GetCommunityPluginBySlug(ctx, slug)
	if err != nil && !errors.Is(err, ErrCommunityPluginNotFound) {
		return nil, err
	}
	if existing != nil {
		if existing.AuthorUserID != userID {
			return nil, fmt.Errorf("%w: slug %q is already owned by another author", ErrCommunityPluginForbidden, slug)
		}
		if existing.Status == CommunityPluginStatusBanned {
			return nil, ErrCommunityPluginBanned
		}
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = strings.TrimSpace(inspected.ManifestName)
	}
	if name == "" {
		name = slug
	}
	if len(name) > 120 {
		name = name[:120]
	}

	desc := strings.TrimSpace(req.Description)
	if desc == "" {
		desc = strings.TrimSpace(inspected.ManifestDesc)
	}
	if len(desc) > 2000 {
		desc = desc[:2000]
	}

	category := strings.TrimSpace(req.Category)
	if category == "" {
		category = strings.TrimSpace(inspected.ManifestCategory)
	}
	if category == "" {
		category = "general"
	}
	if len(category) > 40 {
		category = category[:40]
	}

	version := strings.TrimSpace(req.Version)
	if version == "" {
		version = strings.TrimSpace(inspected.ManifestVersion)
	}
	if version == "" {
		version = "1.0.0"
	}
	if len(version) > 40 {
		version = version[:40]
	}

	storageRoot := communityPluginsStorageRoot()
	pluginDir := filepath.Join(storageRoot, slug)
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		return nil, fmt.Errorf("failed to prepare plugin storage dir: %w", err)
	}
	ext := "tar.gz"
	if inspected.ArchiveFormat == "zip" {
		ext = "zip"
	}
	safeVer := sanitizeCommunitySlug(version)
	if safeVer == "" {
		safeVer = "v1"
	}
	archiveFile := filepath.Join(pluginDir, fmt.Sprintf("%s-%s.%s", safeVer, inspected.SHA256[:12], ext))
	if err := os.WriteFile(archiveFile, req.ArchiveData, 0o644); err != nil {
		return nil, fmt.Errorf("failed to persist plugin archive: %w", err)
	}

	authorName, _ := repo.LookupAuthorDisplay(ctx, userID)
	manifestJSON := inspected.ManifestRaw
	if len(manifestJSON) == 0 {
		manifestJSON = json.RawMessage(`{}`)
	}

	return repo.UpsertCommunityPlugin(ctx, &CommunityPlugin{
		Slug:              slug,
		AuthorUserID:      userID,
		AuthorName:        authorName,
		Name:              name,
		Description:       desc,
		Category:          category,
		Tier:              inspected.Tier,
		SourceKind:        CommunityPluginSourceArchive,
		LatestVersion:     version,
		ArchiveFormat:     inspected.ArchiveFormat,
		ArchivePath:       archiveFile,
		ArchiveSHA256:     inspected.SHA256,
		ArchiveSizeBytes:  inspected.SizeBytes,
		FileCount:         inspected.FileCount,
		ManifestJSON:      manifestJSON,
		Permissions:       cleanStringList(inspected.Permissions, 24, 64),
		Tags:              cleanStringList(req.Tags, 12, 32),
		HasExecutableCode: inspected.HasExecutableCode,
		HasService:        inspected.HasService,
		HasPanel:          inspected.HasPanel,
		Status:            CommunityPluginStatusPublished,
	})
}

func (s *LoomexAgentService) PublishCommunityPluginGit(
	ctx context.Context,
	userID int64,
	req CommunityPluginPublishGitRequest,
) (*CommunityPlugin, error) {
	repo, err := s.communityRepo()
	if err != nil {
		return nil, err
	}
	if userID <= 0 {
		return nil, ErrCommunityPluginForbidden
	}

	todayCount, err := repo.CountUserCommunityPublishesToday(ctx, userID, time.Now().UTC().Add(-24*time.Hour))
	if err == nil && todayCount >= communityPluginDailyPublishLimit {
		return nil, ErrCommunityPluginRateLimited
	}

	gitURL, err := validatePublicGitURL(req.GitURL)
	if err != nil {
		return nil, err
	}

	slug := sanitizeCommunitySlug(req.Slug)
	if slug == "" {
		slug = sanitizeCommunitySlug(req.Name)
	}
	if !communitySlugRe.MatchString(slug) {
		return nil, fmt.Errorf("%w: slug must be 2-63 lowercase letters, digits, - or _", ErrCommunityPluginInvalid)
	}

	existing, err := repo.GetCommunityPluginBySlug(ctx, slug)
	if err != nil && !errors.Is(err, ErrCommunityPluginNotFound) {
		return nil, err
	}
	if existing != nil {
		if existing.AuthorUserID != userID {
			return nil, fmt.Errorf("%w: slug %q is already owned by another author", ErrCommunityPluginForbidden, slug)
		}
		if existing.Status == CommunityPluginStatusBanned {
			return nil, ErrCommunityPluginBanned
		}
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = slug
	}
	if len(name) > 120 {
		name = name[:120]
	}
	desc := strings.TrimSpace(req.Description)
	if len(desc) > 2000 {
		desc = desc[:2000]
	}
	category := strings.TrimSpace(req.Category)
	if category == "" {
		category = "general"
	}
	version := strings.TrimSpace(req.Version)
	if version == "" {
		version = "1.0.0"
	}
	tier := strings.ToUpper(strings.TrimSpace(req.Tier))
	if tier != "L1" && tier != "L2" && tier != "L3" {
		if req.HasService {
			tier = "L3"
		} else if req.HasExecutableCode {
			tier = "L2"
		} else {
			tier = "L1"
		}
	}
	hasExec := req.HasExecutableCode || tier == "L2" || tier == "L3"

	authorName, _ := repo.LookupAuthorDisplay(ctx, userID)
	return repo.UpsertCommunityPlugin(ctx, &CommunityPlugin{
		Slug:              slug,
		AuthorUserID:      userID,
		AuthorName:        authorName,
		Name:              name,
		Description:       desc,
		Category:          category,
		Tier:              tier,
		SourceKind:        CommunityPluginSourceGit,
		GitURL:            gitURL,
		GitRef:            strings.TrimSpace(req.GitRef),
		GitSubpath:        strings.TrimSpace(req.GitSubpath),
		LatestVersion:     version,
		ManifestJSON:      json.RawMessage(`{}`),
		Permissions:       cleanStringList(req.Permissions, 24, 64),
		Tags:              cleanStringList(req.Tags, 12, 32),
		HasExecutableCode: hasExec,
		HasService:        req.HasService || tier == "L3",
		HasPanel:          req.HasPanel,
		Status:            CommunityPluginStatusPublished,
	})
}

func (s *LoomexAgentService) ListPublicCommunityPlugins(ctx context.Context, filter CommunityPluginListFilter) ([]CommunityPlugin, int64, error) {
	repo, err := s.communityRepo()
	if err != nil {
		return []CommunityPlugin{}, 0, nil
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 || filter.PageSize > 100 {
		filter.PageSize = 30
	}
	return repo.ListCommunityPlugins(ctx, filter, true)
}

func (s *LoomexAgentService) ListMyCommunityPlugins(ctx context.Context, userID int64) ([]CommunityPlugin, error) {
	repo, err := s.communityRepo()
	if err != nil {
		return []CommunityPlugin{}, nil
	}
	return repo.ListUserCommunityPlugins(ctx, userID)
}

func (s *LoomexAgentService) ResolveCommunityPluginDownload(ctx context.Context, slug string) (*CommunityPlugin, error) {
	repo, err := s.communityRepo()
	if err != nil {
		return nil, err
	}
	p, err := repo.GetCommunityPluginBySlug(ctx, sanitizeCommunitySlug(slug))
	if err != nil {
		return nil, err
	}
	if p.Status != CommunityPluginStatusPublished {
		return nil, ErrCommunityPluginBanned
	}
	if p.SourceKind != CommunityPluginSourceArchive || strings.TrimSpace(p.ArchivePath) == "" {
		return nil, fmt.Errorf("%w: plugin is not an archive download", ErrCommunityPluginInvalid)
	}
	if _, statErr := os.Stat(p.ArchivePath); statErr != nil {
		return nil, ErrCommunityPluginNotFound
	}
	_ = repo.IncrementCommunityPluginDownloads(ctx, p.Slug)
	return p, nil
}

func (s *LoomexAgentService) UnlistMyCommunityPlugin(ctx context.Context, slug string, userID int64) error {
	repo, err := s.communityRepo()
	if err != nil {
		return err
	}
	return repo.UnlistUserCommunityPlugin(ctx, sanitizeCommunitySlug(slug), userID)
}

func (s *LoomexAgentService) ReportCommunityPlugin(ctx context.Context, slug string, reporterUserID int64, reason string) error {
	repo, err := s.communityRepo()
	if err != nil {
		return err
	}
	cleanReason := strings.TrimSpace(reason)
	if len(cleanReason) < 4 || len(cleanReason) > 1000 {
		return fmt.Errorf("%w: report reason must be 4-1000 characters", ErrCommunityPluginInvalid)
	}
	p, err := repo.GetCommunityPluginBySlug(ctx, sanitizeCommunitySlug(slug))
	if err != nil {
		return err
	}
	return repo.CreateCommunityPluginReport(ctx, p.ID, reporterUserID, cleanReason)
}

func (s *LoomexAgentService) ListAdminCommunityPlugins(ctx context.Context, filter CommunityPluginListFilter) ([]CommunityPlugin, int64, error) {
	repo, err := s.communityRepo()
	if err != nil {
		return []CommunityPlugin{}, 0, nil
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 || filter.PageSize > 100 {
		filter.PageSize = 30
	}
	return repo.ListCommunityPlugins(ctx, filter, false)
}

func (s *LoomexAgentService) UpdateAdminCommunityPluginStatus(
	ctx context.Context,
	pluginID int64,
	req CommunityPluginAdminStatusRequest,
) (*CommunityPlugin, error) {
	repo, err := s.communityRepo()
	if err != nil {
		return nil, err
	}
	st := strings.TrimSpace(req.Status)
	if st != "" && st != CommunityPluginStatusPublished && st != CommunityPluginStatusUnlisted && st != CommunityPluginStatusBanned {
		return nil, fmt.Errorf("%w: invalid status %q", ErrCommunityPluginInvalid, st)
	}
	return repo.UpdateCommunityPluginAdminStatus(ctx, pluginID, st, strings.TrimSpace(req.BanReason), req.Featured)
}

func (s *LoomexAgentService) ListAdminCommunityPluginReports(ctx context.Context, pluginID int64) ([]CommunityPluginReport, error) {
	repo, err := s.communityRepo()
	if err != nil {
		return []CommunityPluginReport{}, nil
	}
	return repo.ListCommunityPluginReports(ctx, pluginID)
}
