package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const (
	// MaxVideoReferenceImageBytes caps a single uploaded/offloaded video reference image.
	MaxVideoReferenceImageBytes = 16 << 20 // 16 MiB
	maxVideoOffloadImages       = 8
)

// SetImageStorageResolver injects the dynamic S3/R2 image storage resolver used
// to offload video reference images to public HTTPS URLs.
func (s *OpenAIGatewayService) SetImageStorageResolver(resolver ImageStorageResolver) {
	if s != nil {
		s.imageStorageResolver = resolver
	}
}

// StoreVideoReferenceImage validates an image payload (PNG/JPEG/WebP/GIF, <= 16 MiB)
// and stores it to obtain a public HTTPS URL suitable for video generation upstreams
// (such as Seedance 2.0) that require HTTPS reference_images URLs rather than data URIs.
//
// Priority:
//  1. Configured S3/R2 ImageStorage (returns storageKind = "image_storage").
//  2. Built-in temporary /v1/images/files/:id file store with automatic TTL cleanup
//     (returns storageKind = "local_files"), so uploads work out-of-the-box even
//     before S3/R2 object storage is configured.
func (s *OpenAIGatewayService) StoreVideoReferenceImage(
	ctx context.Context,
	c *gin.Context,
	data []byte,
	declaredContentType string,
) (publicURL string, storageKind string, contentType string, err error) {
	if len(data) == 0 {
		return "", "", "", fmt.Errorf("image file is empty")
	}
	if len(data) > MaxVideoReferenceImageBytes {
		return "", "", "", fmt.Errorf("image file exceeds %d MB limit", MaxVideoReferenceImageBytes/(1<<20))
	}
	detected := detectedImageContentType(data)
	if detected == "" {
		return "", "", "", fmt.Errorf("uploaded file is not a supported image (PNG/JPEG/WebP/GIF)")
	}
	contentType = detected
	if decl := strings.ToLower(strings.TrimSpace(strings.Split(declaredContentType, ";")[0])); strings.HasPrefix(decl, "image/") {
		// Prefer detected magic-byte type unless both are image/* and magic matched generic webp/png/jpeg.
		if detected == "" {
			contentType = decl
		}
	}

	var rnd [12]byte
	_, _ = rand.Read(rnd[:])
	assetID := strconv.FormatInt(time.Now().UTC().Unix(), 10) + "-" + hex.EncodeToString(rnd[:])

	if s != nil && s.imageStorageResolver != nil {
		if uploader, ok := s.imageStorageResolver(); ok && uploader != nil {
			if savedURL, saveErr := uploader.SaveAsset(ctx, "video-refs", assetID, contentType, data); saveErr == nil && strings.TrimSpace(savedURL) != "" {
				return strings.TrimSpace(savedURL), "image_storage", contentType, nil
			}
		}
	}

	if s == nil {
		return "", "", "", fmt.Errorf("video asset storage service unavailable")
	}
	fileID, storeErr := s.StoreImageFile(data, contentType)
	if storeErr != nil {
		return "", "", "", fmt.Errorf("store video reference image: %w", storeErr)
	}
	return buildPublicImageFileURL(c, fileID), "local_files", contentType, nil
}

func decodeVideoReferenceDataURL(raw string) ([]byte, string, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < 5 || !strings.EqualFold(trimmed[:5], "data:") {
		return nil, "", false, nil
	}
	header, payload, ok := strings.Cut(trimmed[5:], ",")
	if !ok {
		return nil, "", true, fmt.Errorf("invalid image data URI: missing comma")
	}
	parts := strings.Split(header, ";")
	if len(parts) < 2 || !strings.EqualFold(strings.TrimSpace(parts[len(parts)-1]), "base64") {
		return nil, "", true, fmt.Errorf("invalid image data URI: base64 encoding required")
	}
	mediaType, _, err := mime.ParseMediaType(strings.Join(parts[:len(parts)-1], ";"))
	if err != nil {
		return nil, "", true, fmt.Errorf("invalid image data URI media type: %w", err)
	}
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	if !strings.HasPrefix(mediaType, "image/") {
		return nil, "", true, fmt.Errorf("data URI media type %q is not an image", mediaType)
	}
	dec := base64.NewDecoder(base64.StdEncoding, strings.NewReader(strings.TrimSpace(payload)))
	data, err := io.ReadAll(io.LimitReader(dec, MaxVideoReferenceImageBytes+1))
	if err != nil {
		return nil, "", true, fmt.Errorf("decode image data URI: %w", err)
	}
	if len(data) > MaxVideoReferenceImageBytes {
		return nil, "", true, fmt.Errorf("decoded reference image exceeds %d MB limit", MaxVideoReferenceImageBytes/(1<<20))
	}
	return data, mediaType, true, nil
}

// offloadGenericVideoDataURLs scans standard video image input fields
// (first_frame, last_frame, image, images, reference_images) for base64 data URIs
// and transparently replaces them with public HTTPS URLs via StoreVideoReferenceImage,
// preserving the exact JSON field structure expected by upstream video providers.
func (s *OpenAIGatewayService) offloadGenericVideoDataURLs(ctx context.Context, c *gin.Context, body []byte) ([]byte, error) {
	if s == nil || len(body) == 0 || !bytes.Contains(body, []byte("data:image/")) {
		return body, nil
	}
	updated := body
	offloaded := 0

	replaceAtPath := func(path string) error {
		val := gjson.GetBytes(updated, path)
		if !val.Exists() || val.Type != gjson.String {
			return nil
		}
		raw := val.String()
		data, mediaType, isDataURI, err := decodeVideoReferenceDataURL(raw)
		if !isDataURI {
			return nil
		}
		if err != nil {
			return err
		}
		if offloaded >= maxVideoOffloadImages {
			return fmt.Errorf("too many inline reference images (max %d)", maxVideoOffloadImages)
		}
		publicURL, _, _, storeErr := s.StoreVideoReferenceImage(ctx, c, data, mediaType)
		if storeErr != nil {
			return storeErr
		}
		nextBody, setErr := sjson.SetBytes(updated, path, publicURL)
		if setErr != nil {
			return setErr
		}
		updated = nextBody
		offloaded++
		return nil
	}

	processNode := func(basePath string) error {
		node := gjson.GetBytes(updated, basePath)
		if !node.Exists() {
			return nil
		}
		switch {
		case node.Type == gjson.String:
			return replaceAtPath(basePath)
		case node.IsObject():
			for _, sub := range []string{"image_url", "url"} {
				if err := replaceAtPath(basePath + "." + sub); err != nil {
					return err
				}
			}
		case node.IsArray():
			count := len(node.Array())
			for i := 0; i < count; i++ {
				elemPath := basePath + "." + strconv.Itoa(i)
				elem := gjson.GetBytes(updated, elemPath)
				if elem.Type == gjson.String {
					if err := replaceAtPath(elemPath); err != nil {
						return err
					}
				} else if elem.IsObject() {
					for _, sub := range []string{"image_url", "url"} {
						if err := replaceAtPath(elemPath + "." + sub); err != nil {
							return err
						}
					}
				}
			}
		}
		return nil
	}

	for _, field := range []string{"first_frame", "last_frame", "image", "images", "reference_images"} {
		if err := processNode(field); err != nil {
			return nil, err
		}
	}
	return updated, nil
}

// ErrVideoPricingNotConfigured 表示通用视频模型既未配置渠道定价也未配置分组视频价。
// 为防止回落默认低价造成倒贴，通用视频平台对未定价模型一律采用 Fail-Closed 拒单。
var ErrVideoPricingNotConfigured = errors.New("video model pricing is not configured")

// GenericVideoUpstreamBalanceError 表示上游视频通道在提交任务时明确返回余额/额度不足。
type GenericVideoUpstreamBalanceError struct {
	AccountID  int64
	StatusCode int
	Detail     string
}

func (e *GenericVideoUpstreamBalanceError) Error() string {
	if e == nil {
		return "upstream video account balance insufficient"
	}
	if strings.TrimSpace(e.Detail) != "" {
		return fmt.Sprintf("upstream video account %d insufficient balance (HTTP %d): %s", e.AccountID, e.StatusCode, e.Detail)
	}
	return fmt.Sprintf("upstream video account %d insufficient balance (HTTP %d)", e.AccountID, e.StatusCode)
}

// EstimateGenericVideoUpstreamCostUSD 计算本次通用视频任务在上游账号口径下所需的最小余额（USD）。
// 与 upstream_balance_remaining 保持同一换算口径：
// - 若账号已配置/探测出 ChannelPrice（已按 EffectiveUpstreamRechargeRatio 归一化），按 TotalCost * ChannelPrice 估算；
// - 否则按 TotalCost / EffectiveUpstreamRechargeRatio 估算。
func EstimateGenericVideoUpstreamCostUSD(account *Account, quote *GenericVideoPriceQuote) float64 {
	if quote == nil {
		return 0
	}
	baseCost := quote.TotalCost
	if baseCost <= 0 || math.IsNaN(baseCost) || math.IsInf(baseCost, 0) {
		baseCost = quote.ActualCost
	}
	if baseCost <= 0 || math.IsNaN(baseCost) || math.IsInf(baseCost, 0) {
		return 0
	}
	if account != nil && account.ChannelPrice != nil && *account.ChannelPrice > 0 && !math.IsNaN(*account.ChannelPrice) && !math.IsInf(*account.ChannelPrice, 0) {
		return baseCost * (*account.ChannelPrice)
	}
	ratio := 1.0
	if account != nil {
		ratio = account.EffectiveUpstreamRechargeRatio()
	}
	if ratio <= 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0) {
		ratio = 1.0
	}
	return baseCost / ratio
}

// IsUpstreamInsufficientBalanceResponse 判断上游视频创建接口返回的非 2xx 响应是否属于上游账户余额/额度不足。
func IsUpstreamInsufficientBalanceResponse(statusCode int, body []byte) bool {
	if statusCode == http.StatusPaymentRequired {
		return true
	}
	if statusCode < 400 || len(body) == 0 {
		return false
	}
	parts := make([]string, 0, 5)
	if gjson.ValidBytes(body) {
		for _, path := range []string{"error.type", "error.code", "error.message", "code", "message", "error"} {
			v := gjson.GetBytes(body, path)
			if v.Type == gjson.String {
				if s := strings.TrimSpace(v.String()); s != "" {
					parts = append(parts, s)
				}
			}
		}
	}
	if len(parts) == 0 {
		raw := strings.TrimSpace(string(body))
		if len(raw) > 512 {
			raw = raw[:512]
		}
		if raw != "" {
			parts = append(parts, raw)
		}
	}
	combined := strings.ToLower(strings.Join(parts, " "))
	for _, keyword := range []string{
		"insufficient_balance",
		"insufficient_quota",
		"insufficient balance",
		"insufficient quota",
		"quota is not enough",
		"quota not enough",
		"balance is not enough",
		"balance not enough",
		"not enough quota",
		"not enough balance",
		"credit balance is too low",
		"out of credits",
		"余额不足",
		"额度不足",
		"配额不足",
		"可用额度不足",
		"账户余额不足",
		"欠费",
	} {
		if strings.Contains(combined, keyword) {
			return true
		}
	}
	return false
}

// GenericVideoPriceQuote 是提交通用视频任务前的精确费用试算结果。
type GenericVideoPriceQuote struct {
	TotalCost       float64
	ActualCost      float64
	PerRequest      bool
	Resolution      string
	DurationSeconds int
	RateMultiplier  float64
}

const (
	GenericVideoEndpointCreate  GrokMediaEndpoint = "generic_video_create"
	GenericVideoEndpointStatus  GrokMediaEndpoint = "generic_video_status"
	GenericVideoEndpointContent GrokMediaEndpoint = "generic_video_content"
)

func (e GrokMediaEndpoint) IsGenericVideo() bool {
	return e == GenericVideoEndpointCreate || e == GenericVideoEndpointStatus || e == GenericVideoEndpointContent
}

// GenericVideoTaskKey isolates ownership and billing keys for generic video
// accounts so they never collide with Grok or Seedance task IDs.
func GenericVideoTaskKey(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if strings.HasPrefix(id, "generic-video:") {
		return id
	}
	return "generic-video:" + id
}

func stripGenericVideoTaskPrefix(taskKey string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(taskKey), "generic-video:"))
}

// ParseGenericVideoRequest parses metadata (model, prompt, duration/seconds,
// resolution, reference image URLs) from a generic /v1/videos JSON request
// without mutating the payload.
func ParseGenericVideoRequest(body []byte) (GrokMediaRequestInfo, error) {
	var info GrokMediaRequestInfo
	info.N = 1
	if !gjson.ValidBytes(body) || !gjson.ParseBytes(body).IsObject() {
		return info, fmt.Errorf("request body must be a JSON object")
	}
	model := gjson.GetBytes(body, "model")
	if model.Type != gjson.String || strings.TrimSpace(model.String()) == "" {
		return info, fmt.Errorf("model is required")
	}
	info.Model = strings.TrimSpace(model.String())
	info.Prompt = strings.TrimSpace(gjson.GetBytes(body, "prompt").String())
	info.Size = strings.TrimSpace(gjson.GetBytes(body, "size").String())
	info.AspectRatio = firstNonEmpty(
		strings.TrimSpace(gjson.GetBytes(body, "ratio").String()),
		strings.TrimSpace(gjson.GetBytes(body, "aspect_ratio").String()),
	)
	info.Resolution = NormalizeVideoBillingResolutionOrDefault(gjson.GetBytes(body, "resolution").String())
	info.DurationSeconds = NormalizeGenericVideoBillingDurationSeconds(parseGenericVideoDurationSeconds(body))

	appendImageURL := func(value gjson.Result) {
		if !value.Exists() {
			return
		}
		if value.IsArray() {
			for _, item := range value.Array() {
				if u := extractGrokMediaImageURL(item); u != "" {
					info.InputImageURLs = append(info.InputImageURLs, u)
				}
			}
			return
		}
		if u := extractGrokMediaImageURL(value); u != "" {
			info.InputImageURLs = append(info.InputImageURLs, u)
		}
	}
	appendImageURL(gjson.GetBytes(body, "first_frame"))
	appendImageURL(gjson.GetBytes(body, "last_frame"))
	appendImageURL(gjson.GetBytes(body, "reference_images"))
	appendImageURL(gjson.GetBytes(body, "image"))
	appendImageURL(gjson.GetBytes(body, "images"))
	return info, nil
}

func parseGenericVideoDurationSeconds(body []byte) int {
	for _, path := range []string{
		"duration",
		"seconds",
		"video.duration",
		"data.duration",
		"data.seconds",
		"data.video.duration",
		"usage.duration",
	} {
		v := gjson.GetBytes(body, path)
		if !v.Exists() {
			continue
		}
		switch v.Type {
		case gjson.Number:
			if f := v.Float(); f > 0 {
				// 计费时长遇到小数向上取整，防止向下截断导致上游按整秒计费而下游少扣。
				return int(math.Ceil(f))
			}
		case gjson.String:
			s := strings.TrimSpace(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(v.String())), "s"))
			if n, err := strconv.Atoi(s); err == nil && n > 0 {
				return n
			}
			if f, err := strconv.ParseFloat(s, 64); err == nil && f > 0 {
				return int(math.Ceil(f))
			}
		}
	}
	return 0
}

func normalizeGenericVideoBaseOrigin(base string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if len(base) >= 3 && strings.EqualFold(base[len(base)-3:], "/v1") {
		base = base[:len(base)-3]
	}
	return strings.TrimRight(base, "/")
}

func buildGenericVideoURL(base string, endpoint GrokMediaEndpoint, taskID string) (string, error) {
	origin := normalizeGenericVideoBaseOrigin(base)
	if origin == "" {
		return "", fmt.Errorf("video account base_url is required")
	}
	switch endpoint {
	case GenericVideoEndpointCreate:
		return origin + "/v1/videos", nil
	case GenericVideoEndpointStatus:
		rawID := stripGenericVideoTaskPrefix(taskID)
		if err := validateUpstreamPathSegment("video task ID", rawID); err != nil || rawID == "" {
			return "", fmt.Errorf("invalid video task ID")
		}
		return origin + "/v1/videos/" + url.PathEscape(rawID), nil
	case GenericVideoEndpointContent:
		rawID := stripGenericVideoTaskPrefix(taskID)
		if err := validateUpstreamPathSegment("video task ID", rawID); err != nil || rawID == "" {
			return "", fmt.Errorf("invalid video task ID")
		}
		return origin + "/v1/videos/" + url.PathEscape(rawID) + "/content", nil
	default:
		return "", fmt.Errorf("unsupported generic video endpoint: %s", endpoint)
	}
}

func buildGenericVideoModelsURL(base string) (string, error) {
	origin := normalizeGenericVideoBaseOrigin(base)
	if origin == "" {
		return "", fmt.Errorf("video account base_url is required")
	}
	return origin + "/v1/models", nil
}

// IsGenericVideoStatusBillable reports whether a generic /v1/videos/{id} status
// payload represents a completed video generation task.
func IsGenericVideoStatusBillable(statusBody []byte) bool {
	if len(statusBody) == 0 || !gjson.ValidBytes(statusBody) {
		return false
	}
	status := strings.ToLower(firstNonEmpty(
		strings.TrimSpace(gjson.GetBytes(statusBody, "status").String()),
		strings.TrimSpace(gjson.GetBytes(statusBody, "state").String()),
		strings.TrimSpace(gjson.GetBytes(statusBody, "data.status").String()),
		strings.TrimSpace(gjson.GetBytes(statusBody, "data.state").String()),
	))
	switch status {
	case "completed", "succeeded", "success", "done":
		return true
	default:
		return false
	}
}

// IsGenericVideoStatusFailed reports whether a generic /v1/videos/{id} status
// payload represents a terminal failure / cancellation / expiration state.
func IsGenericVideoStatusFailed(statusBody []byte) bool {
	if len(statusBody) == 0 || !gjson.ValidBytes(statusBody) {
		return false
	}
	status := strings.ToLower(firstNonEmpty(
		strings.TrimSpace(gjson.GetBytes(statusBody, "status").String()),
		strings.TrimSpace(gjson.GetBytes(statusBody, "state").String()),
		strings.TrimSpace(gjson.GetBytes(statusBody, "data.status").String()),
		strings.TrimSpace(gjson.GetBytes(statusBody, "data.state").String()),
	))
	switch status {
	case "failed", "error", "cancelled", "canceled", "expired":
		return true
	default:
		return false
	}
}

// QuoteGenericVideoCost computes the exact pre-deduction cost for a PlatformVideo
// request using the same pricing resolution as RecordUsage, and fails closed with
// ErrVideoPricingNotConfigured when neither channel nor group video pricing exists.
func (s *OpenAIGatewayService) QuoteGenericVideoCost(
	ctx context.Context,
	apiKey *APIKey,
	userID int64,
	isSubscription bool,
	model, resolution string,
	durationSeconds int,
) (*GenericVideoPriceQuote, error) {
	if s == nil || s.billingService == nil || apiKey == nil || apiKey.Group == nil {
		return nil, ErrVideoPricingNotConfigured
	}
	model = strings.TrimSpace(model)
	if model == "" {
		return nil, ErrVideoPricingNotConfigured
	}
	normRes := NormalizeVideoBillingResolutionOrDefault(resolution)
	normDur := NormalizeGenericVideoBillingDurationSeconds(durationSeconds)

	baseMultiplier := 1.0
	if s.cfg != nil && s.cfg.Default.RateMultiplier > 0 {
		baseMultiplier = s.cfg.Default.RateMultiplier
	}
	if apiKey.GroupID != nil {
		baseMultiplier = s.ResolveUserGroupRateMultiplier(ctx, userID, *apiKey.GroupID, apiKey.Group.RateMultiplier)
	}
	videoMultiplier := resolveVideoRateMultiplier(apiKey, baseMultiplier)

	apiKey = s.apiKeyWithFreshGroupMediaPricing(ctx, apiKey)
	resolved := s.resolveOpenAIChannelPricing(ctx, model, apiKey)

	var breakdown *CostBreakdown
	perRequest := false

	// 1. 渠道按模型定价最高优先级（同时覆盖按次如 Seedance 与按秒如 WAN3.0 / TTseadanco）。
	if resolved != nil && resolved.Source == PricingSourceChannel &&
		(resolved.Mode == BillingModePerRequest || resolved.Mode == BillingModeImage || resolved.Mode == BillingModeVideo) {
		gid := apiKey.Group.ID
		units := 1.0
		if resolved.Mode == BillingModeVideo {
			units = float64(normDur)
		} else {
			perRequest = true
		}
		cost, err := s.billingService.CalculateCostUnified(CostInput{
			Ctx:            ctx,
			Model:          model,
			GroupID:        &gid,
			Group:          apiKey.Group,
			RequestCount:   1,
			UsageUnits:     units,
			SizeTier:       normRes,
			RateMultiplier: videoMultiplier,
			Resolver:       s.resolver,
			Resolved:       resolved,
		})
		if err == nil && cost != nil {
			breakdown = cost
		}
	}

	// 2. 分组级视频定价兜底（仅当管理员显式配置了分组视频单价时才放行）。
	if breakdown == nil && resolved != nil && resolved.Source == PricingSourceGroup && resolved.Mode == BillingModeVideo {
		gid := apiKey.Group.ID
		cost, err := s.billingService.CalculateCostUnified(CostInput{
			Ctx:            ctx,
			Model:          model,
			GroupID:        &gid,
			Group:          apiKey.Group,
			UsageUnits:     float64(normDur),
			SizeTier:       normRes,
			RateMultiplier: videoMultiplier,
			Resolver:       s.resolver,
			Resolved:       resolved,
		})
		if err == nil && cost != nil {
			breakdown = cost
		}
	}
	if breakdown == nil && apiKeyHasConfiguredVideoPrice(apiKey, model, normRes) {
		breakdown = s.billingService.CalculateGenericVideoCost(
			model, normRes, 1, normDur, videoPriceConfigFromAPIKey(apiKey), videoMultiplier,
		)
	}

	// 3. 既未配渠道定价也未配分组视频价：严禁回落默认低价，直接 Fail-Closed 拒单。
	if breakdown == nil {
		return nil, ErrVideoPricingNotConfigured
	}

	actualCost := breakdown.ActualCost
	effectiveMultiplier := videoMultiplier
	if !isSubscription && actualCost > 0 {
		if agentDiscount, ok := LoomexAgentDiscountFromContext(ctx); ok {
			actualCost = QuantizeUsageBillingAmount(actualCost * agentDiscount)
			effectiveMultiplier *= agentDiscount
		}
	}

	return &GenericVideoPriceQuote{
		TotalCost:       breakdown.TotalCost,
		ActualCost:      actualCost,
		PerRequest:      perRequest,
		Resolution:      normRes,
		DurationSeconds: normDur,
		RateMultiplier:  effectiveMultiplier,
	}, nil
}

// RefundGenericVideoPreDeduction atomically returns pre-deducted balance when a
// generic video task reaches an explicit upstream failure state.
func (s *OpenAIGatewayService) RefundGenericVideoPreDeduction(ctx context.Context, userID int64, amount float64) error {
	if s == nil || s.userRepo == nil || userID <= 0 || amount <= 0 {
		return nil
	}
	if err := s.userRepo.UpdateBalance(ctx, userID, amount); err != nil {
		return err
	}
	if s.billingCacheService != nil {
		_ = s.billingCacheService.InvalidateUserBalance(ctx, userID)
	}
	return nil
}

// ExtractGenericVideoBillingFromStatusBody extracts billable metadata from a
// completed generic video status payload.
func ExtractGenericVideoBillingFromStatusBody(statusBody []byte, pending *GrokVideoPendingBilling, taskKey string) *OpenAIForwardResult {
	if !IsGenericVideoStatusBillable(statusBody) {
		return nil
	}
	model := firstNonEmpty(
		strings.TrimSpace(gjson.GetBytes(statusBody, "model").String()),
		strings.TrimSpace(gjson.GetBytes(statusBody, "data.model").String()),
	)
	billingModel := ""
	upstreamModel := ""
	resolution := firstNonEmpty(
		strings.TrimSpace(gjson.GetBytes(statusBody, "resolution").String()),
		strings.TrimSpace(gjson.GetBytes(statusBody, "video.resolution").String()),
		strings.TrimSpace(gjson.GetBytes(statusBody, "data.resolution").String()),
	)
	durationSeconds := parseGenericVideoDurationSeconds(statusBody)

	if pending != nil {
		if model == "" {
			model = firstNonEmpty(pending.BillingModel, pending.Model, pending.OriginalModel)
		}
		billingModel = firstNonEmpty(pending.BillingModel, pending.Model, model)
		upstreamModel = pending.UpstreamModel
		if resolution == "" {
			resolution = pending.VideoResolution
		}
		if durationSeconds <= 0 {
			durationSeconds = pending.VideoDurationSeconds
		}
	}
	if billingModel == "" {
		billingModel = model
	}
	if resolution != "" {
		resolution = NormalizeVideoBillingResolutionOrDefault(resolution)
	}
	if durationSeconds > 0 {
		durationSeconds = NormalizeGenericVideoBillingDurationSeconds(durationSeconds)
	}
	responseID := GenericVideoTaskKey(firstNonEmpty(extractGrokMediaVideoRequestID(statusBody), stripGenericVideoTaskPrefix(taskKey)))
	return &OpenAIForwardResult{
		ResponseID:           responseID,
		Model:                model,
		BillingModel:         billingModel,
		UpstreamModel:        upstreamModel,
		VideoCount:           1,
		VideoResolution:      resolution,
		VideoDurationSeconds: durationSeconds,
		GenericVideo:         true,
	}
}

// ForwardGenericVideo proxies standard JSON /v1/videos requests verbatim to a
// PlatformVideo API key upstream, rewriting only the model field according to
// the account's model_mapping.
func (s *OpenAIGatewayService) ForwardGenericVideo(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	endpoint GrokMediaEndpoint,
	taskKey string,
	body []byte,
) (*OpenAIForwardResult, error) {
	if account == nil || account.Platform != PlatformVideo || account.Type != AccountTypeAPIKey || !endpoint.IsGenericVideo() {
		return nil, fmt.Errorf("generic video requires a video platform API key account")
	}
	base, err := s.validateUpstreamBaseURL(account.GetCredential("base_url"))
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(account.GetCredential("api_key"))
	if token == "" {
		return nil, fmt.Errorf("video account missing api_key")
	}
	targetURL, err := buildGenericVideoURL(base, endpoint, taskKey)
	if err != nil {
		return nil, err
	}

	started := time.Now()
	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}

	if endpoint == GenericVideoEndpointContent {
		return s.forwardGenericVideoContent(ctx, c, account, targetURL, token, proxyURL, taskKey, started)
	}

	method := http.MethodGet
	model := ""
	upstreamModel := ""
	var reqInfo GrokMediaRequestInfo
	var bodyReader io.Reader
	if endpoint == GenericVideoEndpointCreate {
		method = http.MethodPost
		var parseErr error
		reqInfo, parseErr = ParseGenericVideoRequest(body)
		if parseErr != nil {
			return nil, &GrokMediaInputValidationError{Reason: parseErr.Error()}
		}
		model = reqInfo.Model
		upstreamModel = strings.TrimSpace(account.GetMappedModel(model))
		if upstreamModel == "" {
			upstreamModel = model
		}
		if upstreamModel != model {
			body, err = sjson.SetBytes(body, "model", upstreamModel)
			if err != nil {
				return nil, fmt.Errorf("rewrite video account mapped model: %w", err)
			}
		}
		body, err = s.offloadGenericVideoDataURLs(ctx, c, body)
		if err != nil {
			return nil, &GrokMediaInputValidationError{Reason: err.Error()}
		}
		bodyReader = bytes.NewReader(body)
	}

	upstreamCtx, releaseUpstreamCtx := detachUpstreamContext(ctx)
	defer releaseUpstreamCtx()
	req, err := http.NewRequestWithContext(upstreamCtx, method, targetURL, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if endpoint == GenericVideoEndpointCreate {
		req.Header.Set("Content-Type", "application/json")
	}
	account.ApplyHeaderOverrides(req.Context(), req.Header)

	upstreamStart := time.Now()
	resp, err := s.httpUpstream.Do(req, proxyURL, account.ID, account.Concurrency)
	SetOpsLatencyMs(c, OpsUpstreamLatencyMsKey, time.Since(upstreamStart).Milliseconds())
	if err != nil {
		return nil, s.handleOpenAIUpstreamTransportError(ctx, c, account, err, false)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := ReadUpstreamResponseBody(resp.Body, s.cfg, c, openAITooLargeError)
	if err != nil {
		return nil, err
	}
	// Preserve native status codes and bodies on error (400/401/403/404/409/415/429/5xx)
	// and never auto-retry ambiguous creates to avoid duplicate billing upstream.
	if resp.StatusCode >= 300 {
		// 创建阶段若上游明确返回余额/额度不足，不直接向终端用户暴露原始上游报错，
		// 交由外层尝试切换同组其他有余额账号或返回统一“上游通道余额不足”提示。
		if endpoint == GenericVideoEndpointCreate && IsUpstreamInsufficientBalanceResponse(resp.StatusCode, respBody) {
			detail := strings.TrimSpace(string(respBody))
			if len(detail) > 240 {
				detail = detail[:240]
			}
			return nil, &GenericVideoUpstreamBalanceError{
				AccountID:  account.ID,
				StatusCode: resp.StatusCode,
				Detail:     detail,
			}
		}
		MarkResponseCommitted(c)
		writeGrokMediaResponse(c, resp, respBody, s.responseHeaderFilter)
		return nil, fmt.Errorf("generic video upstream status %d", resp.StatusCode)
	}

	rawTaskID := stripGenericVideoTaskPrefix(taskKey)
	if endpoint == GenericVideoEndpointStatus && rawTaskID != "" {
		// Only rewrite URLs that point to upstream's own /videos/{id}/content proxy
		// endpoint so external direct CDN/OSS URLs remain intact for fallback downloads.
		respBody = rewriteGenericVideoProxyContentURLs(respBody, rawTaskID, grokMediaContentProxyURL(c, rawTaskID))
	}

	MarkResponseCommitted(c)
	writeGrokMediaResponse(c, resp, respBody, s.responseHeaderFilter)

	requestIDHeader := firstNonEmpty(resp.Header.Get("x-request-id"), resp.Header.Get("request-id"))
	result := &OpenAIForwardResult{
		RequestID:            requestIDHeader,
		UpstreamHeaders:      resp.Header,
		ResponseHeaders:      resp.Header.Clone(),
		Model:                model,
		BillingModel:         model,
		UpstreamModel:        upstreamModel,
		Duration:             time.Since(started),
		VideoResolution:      reqInfo.Resolution,
		VideoDurationSeconds: reqInfo.DurationSeconds,
		GenericVideo:         true,
	}
	if endpoint == GenericVideoEndpointCreate {
		id := extractGrokMediaVideoRequestID(respBody)
		if id == "" {
			return nil, fmt.Errorf("video create response missing task ID")
		}
		result.ResponseID = GenericVideoTaskKey(id)
	}
	if endpoint == GenericVideoEndpointStatus {
		result.ResponseID = GenericVideoTaskKey(rawTaskID)
		result.GenericVideoTerminalFailed = IsGenericVideoStatusFailed(respBody)
		result.GenericVideoObservedDurationSeconds = parseGenericVideoDurationSeconds(respBody)
		if billed := ExtractGenericVideoBillingFromStatusBody(respBody, nil, taskKey); billed != nil {
			result.VideoCount = billed.VideoCount
			if billed.Model != "" {
				result.Model = billed.Model
			}
			if billed.BillingModel != "" {
				result.BillingModel = billed.BillingModel
			}
			if billed.VideoResolution != "" {
				result.VideoResolution = billed.VideoResolution
			}
			if billed.VideoDurationSeconds > 0 {
				result.VideoDurationSeconds = billed.VideoDurationSeconds
			}
		}
	}
	return result, nil
}

func (s *OpenAIGatewayService) forwardGenericVideoContent(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	targetURL, token, proxyURL, taskKey string,
	started time.Time,
) (*OpenAIForwardResult, error) {
	upstreamCtx, releaseUpstreamCtx := detachUpstreamContext(ctx)
	defer releaseUpstreamCtx()

	req, err := http.NewRequestWithContext(upstreamCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "*/*")
	if c != nil {
		if rangeHeader := strings.TrimSpace(c.GetHeader("Range")); rangeHeader != "" {
			req.Header.Set("Range", rangeHeader)
		}
	}
	account.ApplyHeaderOverrides(req.Context(), req.Header)

	upstreamStart := time.Now()
	resp, err := s.httpUpstream.Do(req, proxyURL, account.ID, account.Concurrency)
	SetOpsLatencyMs(c, OpsUpstreamLatencyMsKey, time.Since(upstreamStart).Milliseconds())
	if err != nil {
		return nil, s.handleOpenAIUpstreamTransportError(ctx, c, account, err, false)
	}
	defer func() { _ = resp.Body.Close() }()

	requestIDHeader := firstNonEmpty(resp.Header.Get("x-request-id"), resp.Header.Get("request-id"))
	// Pass through 404, 409 ("video archive is not ready"), 416, etc. verbatim so
	// downstream clients can follow the documented retry or direct-URL fallback flow.
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		errBody, readErr := ReadUpstreamResponseBody(resp.Body, s.cfg, c, openAITooLargeError)
		if readErr != nil {
			return nil, readErr
		}
		MarkResponseCommitted(c)
		writeGrokMediaResponse(c, resp, errBody, s.responseHeaderFilter)
		return nil, fmt.Errorf("generic video content upstream status %d", resp.StatusCode)
	}

	if err := writeGrokMediaContentResponse(c, resp); err != nil {
		return nil, err
	}

	result := &OpenAIForwardResult{
		RequestID:       requestIDHeader,
		ResponseID:      GenericVideoTaskKey(stripGenericVideoTaskPrefix(taskKey)),
		UpstreamHeaders: resp.Header,
		ResponseHeaders: resp.Header.Clone(),
		Duration:        time.Since(started),
		GenericVideo:    true,
	}
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
	if (resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent) &&
		(strings.HasPrefix(mediaType, "video/") || mediaType == "application/octet-stream") {
		// Content download proves task completion even if the client skipped a final status poll.
		result.VideoCount = 1
	}
	return result, nil
}

func rewriteGenericVideoProxyContentURLs(body []byte, requestID, proxyURL string) []byte {
	if len(body) == 0 || strings.TrimSpace(requestID) == "" || strings.TrimSpace(proxyURL) == "" || !gjson.ValidBytes(body) {
		return body
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return body
	}
	if !rewriteGrokMediaVideoContentURLValue(&value, requestID, proxyURL) {
		return body
	}
	rewritten, err := json.Marshal(value)
	if err != nil {
		return body
	}
	return rewritten
}

// FetchGenericVideoModels fetches visible model IDs from an active PlatformVideo
// account's /v1/models endpoint when no static model mapping is configured.
func (s *OpenAIGatewayService) FetchGenericVideoModels(ctx context.Context, groupID *int64) ([]string, error) {
	if s == nil || s.accountRepo == nil || s.httpUpstream == nil {
		return nil, nil
	}
	var accounts []Account
	var err error
	if groupID != nil && *groupID > 0 {
		accounts, err = s.accountRepo.ListSchedulableByGroupIDAndPlatform(ctx, *groupID, PlatformVideo)
	} else {
		accounts, err = s.accountRepo.ListSchedulableByPlatform(ctx, PlatformVideo)
	}
	if err != nil || len(accounts) == 0 {
		return nil, err
	}
	for i := range accounts {
		acc := &accounts[i]
		if !acc.IsSchedulable() || acc.Type != AccountTypeAPIKey {
			continue
		}
		models, fetchErr := s.fetchModelsFromGenericVideoAccount(ctx, acc)
		if fetchErr == nil {
			return models, nil
		}
	}
	return nil, nil
}

func (s *OpenAIGatewayService) fetchModelsFromGenericVideoAccount(ctx context.Context, account *Account) ([]string, error) {
	base, err := s.validateUpstreamBaseURL(account.GetCredential("base_url"))
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(account.GetCredential("api_key"))
	if token == "" {
		return nil, fmt.Errorf("video account missing api_key")
	}
	modelsURL, err := buildGenericVideoModelsURL(base)
	if err != nil {
		return nil, err
	}
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, modelsURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	account.ApplyHeaderOverrides(req.Context(), req.Header)

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	resp, err := s.httpUpstream.Do(req, proxyURL, account.ID, account.Concurrency)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("video models upstream status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}
	return parseGenericVideoModelIDs(body), nil
}

func parseGenericVideoModelIDs(body []byte) []string {
	if !gjson.ValidBytes(body) {
		return nil
	}
	data := gjson.GetBytes(body, "data")
	if !data.IsArray() {
		return nil
	}
	seen := make(map[string]struct{}, len(data.Array()))
	ids := make([]string, 0, len(data.Array()))
	for _, item := range data.Array() {
		id := strings.TrimSpace(item.Get("id").String())
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

// testVideoAccountConnection probes a PlatformVideo API key account via GET /v1/models
// so testing does not trigger billable video generation tasks upstream.
func (s *AccountTestService) testVideoAccountConnection(c *gin.Context, account *Account) error {
	ctx := c.Request.Context()
	if account.Type != AccountTypeAPIKey {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Unsupported account type for video platform: %s", account.Type))
	}
	apiKey := strings.TrimSpace(account.GetCredential("api_key"))
	if apiKey == "" {
		return s.sendErrorAndEnd(c, "No API key available")
	}
	baseURL, err := s.validateUpstreamBaseURL(account.GetCredential("base_url"))
	if err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Invalid base URL: %s", err.Error()))
	}
	modelsURL, err := buildGenericVideoModelsURL(baseURL)
	if err != nil {
		return s.sendErrorAndEnd(c, err.Error())
	}

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer.Flush()

	s.sendEvent(c, TestEvent{Type: "test_start", Model: "video/models"})

	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, modelsURL, nil)
	if err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Failed to create request: %v", err))
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Accept", "application/json")
	account.ApplyHeaderOverrides(req.Context(), req.Header)

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	resp, err := s.httpUpstream.Do(req, proxyURL, account.ID, account.Concurrency)
	if err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Upstream connection failed: %v", err))
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Failed to read response: %v", err))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return s.sendErrorAndEnd(c, fmt.Sprintf("Upstream returned HTTP %d: %s", resp.StatusCode, msg))
	}

	models := parseGenericVideoModelIDs(body)
	summary := fmt.Sprintf("Connected to %s (%d models available)", modelsURL, len(models))
	if len(models) > 0 {
		limit := min(len(models), 6)
		summary += ": " + strings.Join(models[:limit], ", ")
		if len(models) > limit {
			summary += fmt.Sprintf(" (+%d more)", len(models)-limit)
		}
	}
	s.sendEvent(c, TestEvent{Type: "content", Text: summary})
	s.sendEvent(c, TestEvent{Type: "test_complete", Success: true})
	return nil
}
