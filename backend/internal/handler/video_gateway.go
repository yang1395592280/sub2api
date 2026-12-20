package handler

import (
	"context"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const (
	genericVideoUpstreamBalanceErrorCode      = "upstream_insufficient_balance"
	genericVideoUpstreamBalanceErrorMessage   = "当前视频服务上游通道余额不足，暂无法生成视频（本次未扣费），请联系管理员提醒补充通道余额后再试。"
	genericVideoUpstreamBalanceFreshTTL       = 15 * time.Second
	genericVideoUpstreamBalanceTightTTL       = 2 * time.Second
	genericVideoUpstreamBalanceRefreshTimeout = 5 * time.Second
)

type upstreamBalanceRefresher interface {
	Refresh(ctx context.Context, accountID int64) (*service.Account, error)
}

// SetUpstreamBalanceRefresher injects the upstream balance refresher for tests or custom wiring.
func (h *OpenAIGatewayHandler) SetUpstreamBalanceRefresher(r upstreamBalanceRefresher) {
	if h != nil {
		h.upstreamBalanceRefresher = r
	}
}

// ensureGenericVideoUpstreamBalance verifies that the selected PlatformVideo
// account has enough upstream balance for the quoted video task BEFORE calling
// the upstream /v1/videos endpoint.
//
// Freshness policy:
//   - If balance has never been fetched, failed previously, or is older than 15s,
//     perform a bounded live refresh first.
//   - If cached balance is tight (< 2x required cost) and older than 2s, also
//     refresh live so both recent spend and recent admin top-ups take effect promptly.
//   - If live refresh fails and no prior balance exists (e.g. an upstream without
//     sub2api/new-api balance APIs), fail open here and rely on runtime error detection.
func (h *OpenAIGatewayHandler) ensureGenericVideoUpstreamBalance(
	ctx context.Context,
	account *service.Account,
	quote *service.GenericVideoPriceQuote,
	reqLog *zap.Logger,
) (eligible bool, checked bool) {
	if account == nil || quote == nil {
		return true, false
	}
	requiredUSD := service.EstimateGenericVideoUpstreamCostUSD(account, quote)
	if requiredUSD <= 0 {
		return true, false
	}

	remainingUSD, updatedAt, status, hasBalance := service.ParseAccountUpstreamBalanceUSD(account)
	now := time.Now().UTC()

	shouldRefresh := h != nil &&
		h.upstreamBalanceRefresher != nil &&
		service.AccountSupportsUpstreamBalance(account) &&
		(!hasBalance ||
			status != service.UpstreamBalanceStatusOK ||
			updatedAt.IsZero() ||
			now.Sub(updatedAt) >= genericVideoUpstreamBalanceFreshTTL ||
			(remainingUSD < requiredUSD*2 && now.Sub(updatedAt) >= genericVideoUpstreamBalanceTightTTL))

	if shouldRefresh {
		refreshCtx, cancel := context.WithTimeout(ctx, genericVideoUpstreamBalanceRefreshTimeout)
		refreshed, err := h.upstreamBalanceRefresher.Refresh(refreshCtx, account.ID)
		cancel()
		if err != nil {
			if reqLog != nil {
				reqLog.Debug("video_gateway.upstream_balance_refresh_failed",
					zap.Int64("account_id", account.ID),
					zap.Error(err),
				)
			}
		} else if refreshed != nil {
			if freshRemaining, _, freshStatus, freshOK := service.ParseAccountUpstreamBalanceUSD(refreshed); freshOK && freshStatus == service.UpstreamBalanceStatusOK {
				remainingUSD = freshRemaining
				hasBalance = true
				if freshReq := service.EstimateGenericVideoUpstreamCostUSD(refreshed, quote); freshReq > 0 {
					requiredUSD = freshReq
				}
			}
		}
	}

	if !hasBalance {
		return true, false
	}
	if remainingUSD+1e-6 < requiredUSD {
		if reqLog != nil {
			reqLog.Warn("video_gateway.upstream_balance_insufficient",
				zap.Int64("account_id", account.ID),
				zap.String("account_name", account.Name),
				zap.Float64("upstream_remaining_usd", remainingUSD),
				zap.Float64("required_upstream_usd", requiredUSD),
			)
		}
		return false, true
	}
	return true, true
}

func (h *OpenAIGatewayHandler) refreshGenericVideoUpstreamBalanceAsync(ctx context.Context, accountID int64, reqLog *zap.Logger) {
	if h == nil || h.upstreamBalanceRefresher == nil || accountID <= 0 {
		return
	}
	refresher := h.upstreamBalanceRefresher
	bgCtx := context.WithoutCancel(ctx)
	go func() {
		refreshCtx, cancel := context.WithTimeout(bgCtx, 10*time.Second)
		defer cancel()
		if _, err := refresher.Refresh(refreshCtx, accountID); err != nil && reqLog != nil {
			reqLog.Debug("video_gateway.upstream_balance_post_refresh_failed",
				zap.Int64("account_id", accountID),
				zap.Error(err),
			)
		}
	}()
}

// VideoGeneration handles standard JSON /v1/videos and /v1/videos/generations
// requests for PlatformVideo groups.
func (h *OpenAIGatewayHandler) VideoGeneration(c *gin.Context) {
	if ct := strings.TrimSpace(c.GetHeader("Content-Type")); ct != "" {
		mediaType, _, err := mime.ParseMediaType(ct)
		if err != nil || mediaType != "application/json" {
			h.errorResponse(c, http.StatusUnsupportedMediaType, "invalid_request_error", "Video endpoint requires application/json")
			return
		}
	}
	setActualUpstreamEndpoint(c, EndpointVideos)
	h.handleGrokMedia(c, service.GenericVideoEndpointCreate, "")
}

// VideoStatus proxies GET /v1/videos/{id} to the task's bound PlatformVideo account.
func (h *OpenAIGatewayHandler) VideoStatus(c *gin.Context) {
	setActualUpstreamEndpoint(c, EndpointVideos)
	h.handleGrokMedia(c, service.GenericVideoEndpointStatus, service.GenericVideoTaskKey(c.Param("request_id")))
}

// VideoContent streams GET /v1/videos/{id}/content from the task's bound PlatformVideo account.
func (h *OpenAIGatewayHandler) VideoContent(c *gin.Context) {
	setActualUpstreamEndpoint(c, EndpointVideos)
	h.handleGrokMedia(c, service.GenericVideoEndpointContent, service.GenericVideoTaskKey(c.Param("request_id")))
}

// UploadVideoAsset handles POST /v1/videos/assets (multipart/form-data) to stage
// a local reference/first-frame image and return a public HTTPS URL suitable for
// video providers (e.g. Seedance 2.0) that require HTTPS image links and to avoid
// oversized JSON base64 bodies hitting reverse-proxy WAF limits.
func (h *OpenAIGatewayHandler) UploadVideoAsset(c *gin.Context) {
	if _, ok := middleware2.GetAPIKeyFromContext(c); !ok {
		h.errorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
		return
	}
	if _, ok := middleware2.GetAuthSubjectFromContext(c); !ok {
		h.errorResponse(c, http.StatusUnauthorized, "authentication_error", "User context not found")
		return
	}
	if h == nil || h.gatewayService == nil {
		h.errorResponse(c, http.StatusServiceUnavailable, "api_error", "Video asset upload service unavailable")
		return
	}
	if err := c.Request.ParseMultipartForm(service.MaxVideoReferenceImageBytes + (1 << 20)); err != nil {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Expected multipart/form-data with an image file")
		return
	}
	if c.Request.MultipartForm != nil {
		defer func() { _ = c.Request.MultipartForm.RemoveAll() }()
	}
	fileHeader, err := c.FormFile("file")
	if err != nil {
		fileHeader, err = c.FormFile("image")
	}
	if err != nil || fileHeader == nil {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Missing multipart field \"file\" (or \"image\")")
		return
	}
	if fileHeader.Size > service.MaxVideoReferenceImageBytes {
		h.errorResponse(c, http.StatusRequestEntityTooLarge, "invalid_request_error", "Reference image exceeds 16 MB limit")
		return
	}
	f, err := fileHeader.Open()
	if err != nil {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Failed to read uploaded image file")
		return
	}
	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(io.LimitReader(f, service.MaxVideoReferenceImageBytes+1))
	if err != nil {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Failed to read uploaded image bytes")
		return
	}
	if len(data) > service.MaxVideoReferenceImageBytes {
		h.errorResponse(c, http.StatusRequestEntityTooLarge, "invalid_request_error", "Reference image exceeds 16 MB limit")
		return
	}
	declaredCT := strings.TrimSpace(fileHeader.Header.Get("Content-Type"))
	publicURL, storageKind, contentType, err := h.gatewayService.StoreVideoReferenceImage(c.Request.Context(), c, data, declaredCT)
	if err != nil {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"url":          publicURL,
		"content_type": contentType,
		"bytes":        len(data),
		"storage":      storageKind,
	})
}

// preDeductGenericVideoCreate synchronously bills a newly accepted PlatformVideo task
// before the create handler releases its inflight reservation. This prevents both
// submit-and-abandon free-riding and low-balance concurrent overdraft bursts.
func preDeductGenericVideoCreate(
	c *gin.Context,
	h *OpenAIGatewayHandler,
	reqLog *zap.Logger,
	apiKey *service.APIKey,
	subject middleware2.AuthSubject,
	subscription *service.UserSubscription,
	account *service.Account,
	result *service.OpenAIForwardResult,
	quote *service.GenericVideoPriceQuote,
	requestModel string,
	body []byte,
) bool {
	if h == nil || h.gatewayService == nil || apiKey == nil || account == nil || result == nil {
		return false
	}
	taskKey := strings.TrimSpace(result.ResponseID)
	if taskKey == "" {
		return false
	}
	billingCtx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 15*time.Second)
	defer cancel()

	claimed, err := h.gatewayService.ClaimGrokVideoBilling(billingCtx, taskKey, subject.UserID, apiKey.ID)
	if err != nil {
		reqLog.Warn("video_gateway.pre_deduct_claim_failed", zap.String("request_id", taskKey), zap.Error(err))
		return false
	}
	if !claimed {
		return true
	}

	billResult := *result
	billResult.RequestID = service.StableGrokVideoBillingRequestID(taskKey)
	billResult.ResponseID = taskKey
	billResult.Model = requestModel
	billResult.BillingModel = firstNonEmptyString(result.BillingModel, requestModel)
	billResult.VideoCount = 1
	billResult.ImageCount = 0
	billResult.GenericVideo = true
	if quote != nil {
		billResult.VideoResolution = quote.Resolution
		billResult.VideoDurationSeconds = quote.DurationSeconds
	} else {
		billResult.VideoResolution = service.NormalizeVideoBillingResolutionOrDefault(billResult.VideoResolution)
		billResult.VideoDurationSeconds = service.NormalizeGenericVideoBillingDurationSeconds(billResult.VideoDurationSeconds)
	}

	inboundEndpoint := GetInboundEndpoint(c)
	upstreamEndpoint := GetUpstreamEndpoint(c, account.Platform)
	quotaPlatform := service.QuotaPlatform(c.Request.Context(), apiKey)
	channelUsageFields := service.ChannelUsageFields{
		OriginalModel:      clientRequestedModel(c, requestModel),
		ChannelMappedModel: requestModel,
	}
	payloadForHash := body
	if len(payloadForHash) == 0 {
		payloadForHash = []byte(taskKey)
	}

	if err := h.gatewayService.RecordUsage(billingCtx, &service.OpenAIRecordUsageInput{
		Result:             &billResult,
		APIKey:             apiKey,
		User:               apiKey.User,
		Account:            account,
		Subscription:       subscription,
		InboundEndpoint:    inboundEndpoint,
		UpstreamEndpoint:   upstreamEndpoint,
		UserAgent:          c.GetHeader("User-Agent"),
		IPAddress:          ip.GetClientIP(c),
		RequestPayloadHash: service.HashUsageRequestPayload(payloadForHash),
		APIKeyService:      h.apiKeyService,
		QuotaPlatform:      quotaPlatform,
		SessionID:          service.ExtractClientSessionID(c),
		ChannelUsageFields: channelUsageFields,
	}); err != nil {
		if releaseErr := h.gatewayService.ReleaseGrokVideoBilling(billingCtx, taskKey, subject.UserID, apiKey.ID); releaseErr != nil {
			reqLog.Warn("video_gateway.pre_deduct_claim_release_failed", zap.String("request_id", taskKey), zap.Error(releaseErr))
		}
		logger.L().With(
			zap.String("component", "handler.openai_gateway.video_gateway"),
			zap.Int64("user_id", subject.UserID),
			zap.Int64("api_key_id", apiKey.ID),
			zap.String("task_id", taskKey),
			zap.String("model", requestModel),
		).Error("video_gateway.pre_deduct_record_usage_failed", zap.Error(err))
		return false
	}
	return true
}

// handleGenericVideoFailureRefund returns the pre-deducted balance once when
// status polling observes an explicit upstream terminal failure state.
func handleGenericVideoFailureRefund(
	ctx context.Context,
	h *OpenAIGatewayHandler,
	reqLog *zap.Logger,
	apiKey *service.APIKey,
	subject middleware2.AuthSubject,
	taskKey string,
) {
	if h == nil || h.gatewayService == nil || apiKey == nil || strings.TrimSpace(taskKey) == "" {
		return
	}
	refundCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()

	pending, err := h.gatewayService.LoadGrokVideoPendingBilling(refundCtx, taskKey, subject.UserID, apiKey.ID)
	if err != nil || pending == nil || !pending.PreDeducted || pending.IsSubscription || pending.PreDeductedActualCost <= 0 {
		return
	}
	refundKey := "refund:" + taskKey
	claimed, err := h.gatewayService.ClaimGrokVideoBilling(refundCtx, refundKey, subject.UserID, apiKey.ID)
	if err != nil || !claimed {
		return
	}
	if err := h.gatewayService.RefundGenericVideoPreDeduction(refundCtx, subject.UserID, pending.PreDeductedActualCost); err != nil {
		_ = h.gatewayService.ReleaseGrokVideoBilling(refundCtx, refundKey, subject.UserID, apiKey.ID)
		logger.L().With(
			zap.String("component", "handler.openai_gateway.video_gateway"),
			zap.Int64("user_id", subject.UserID),
			zap.Int64("api_key_id", apiKey.ID),
			zap.String("task_id", taskKey),
			zap.Float64("refund_amount", pending.PreDeductedActualCost),
		).Error("video_gateway.pre_deduct_refund_failed", zap.Error(err))
		return
	}
	reqLog.Info("video_gateway.pre_deduct_refunded",
		zap.String("task_id", taskKey),
		zap.String("model", pending.Model),
		zap.Float64("refund_amount", pending.PreDeductedActualCost),
	)
}

// prepareGenericVideoCompletionBilling handles post-completion billing reconciliation:
//   - If already pre-deducted on create: no duplicate charge; for per-second models whose
//     upstream actual duration exceeded the pre-deducted duration, charge the exact delta once.
//   - If not pre-deducted (legacy task or create billing fallback): claim and bill once.
func prepareGenericVideoCompletionBilling(
	ctx context.Context,
	h *OpenAIGatewayHandler,
	reqLog *zap.Logger,
	apiKey *service.APIKey,
	subject middleware2.AuthSubject,
	taskKey string,
	statusResult *service.OpenAIForwardResult,
) *service.OpenAIForwardResult {
	if h == nil || h.gatewayService == nil || apiKey == nil || statusResult == nil {
		return nil
	}
	if statusResult.VideoCount <= 0 {
		return nil
	}
	taskKey = strings.TrimSpace(firstNonEmptyString(taskKey, statusResult.ResponseID))
	if taskKey == "" {
		return nil
	}
	pending, loadErr := h.gatewayService.LoadGrokVideoPendingBilling(ctx, taskKey, subject.UserID, apiKey.ID)
	if loadErr != nil {
		reqLog.Warn("video_gateway.pending_billing_load_failed", zap.String("request_id", taskKey), zap.Error(loadErr))
	}

	if pending != nil && pending.PreDeducted {
		// 固定按次模型提交时已扣足全额，或实际时长未超出预扣时长：不再重复扣费。
		if pending.PreDeductedPerRequest || statusResult.GenericVideoObservedDurationSeconds <= pending.VideoDurationSeconds {
			return nil
		}
		deltaSeconds := statusResult.GenericVideoObservedDurationSeconds - pending.VideoDurationSeconds
		if deltaSeconds <= 0 {
			return nil
		}
		deltaKey := "delta:" + taskKey
		claimed, err := h.gatewayService.ClaimGrokVideoBilling(ctx, deltaKey, subject.UserID, apiKey.ID)
		if err != nil || !claimed {
			return nil
		}
		merged := *statusResult
		merged.Model = firstNonEmptyString(pending.BillingModel, pending.Model, merged.Model)
		merged.BillingModel = firstNonEmptyString(pending.BillingModel, pending.Model, merged.Model)
		merged.UpstreamModel = firstNonEmptyString(pending.UpstreamModel, merged.UpstreamModel)
		merged.VideoResolution = service.NormalizeVideoBillingResolutionOrDefault(firstNonEmptyString(merged.VideoResolution, pending.VideoResolution))
		merged.VideoDurationSeconds = service.NormalizeGenericVideoBillingDurationSeconds(deltaSeconds)
		merged.RequestID = service.StableGrokVideoBillingRequestID(deltaKey)
		merged.ResponseID = deltaKey
		merged.VideoCount = 1
		merged.ImageCount = 0
		merged.GenericVideo = true
		return &merged
	}

	claimed, err := h.gatewayService.ClaimGrokVideoBilling(ctx, taskKey, subject.UserID, apiKey.ID)
	if err != nil {
		reqLog.Warn("video_gateway.billing_claim_failed", zap.String("request_id", taskKey), zap.Error(err))
		return nil
	}
	if !claimed {
		reqLog.Debug("video_gateway.billing_already_claimed", zap.String("request_id", taskKey))
		return nil
	}

	merged := *statusResult
	if pending != nil {
		if strings.TrimSpace(merged.Model) == "" {
			merged.Model = firstNonEmptyString(pending.BillingModel, pending.Model, pending.OriginalModel)
		}
		if strings.TrimSpace(merged.BillingModel) == "" {
			merged.BillingModel = firstNonEmptyString(pending.BillingModel, pending.Model, merged.Model)
		}
		if strings.TrimSpace(merged.UpstreamModel) == "" {
			merged.UpstreamModel = pending.UpstreamModel
		}
		if strings.TrimSpace(merged.VideoResolution) == "" {
			merged.VideoResolution = pending.VideoResolution
		}
		if merged.VideoDurationSeconds <= 0 {
			merged.VideoDurationSeconds = pending.VideoDurationSeconds
		}
		if e2e := service.GrokVideoE2EDuration(pending.CreatedAt, time.Now()); e2e > 0 {
			merged.Duration = e2e
		}
	}
	if strings.TrimSpace(merged.BillingModel) == "" {
		merged.BillingModel = merged.Model
	}
	merged.RequestID = service.StableGrokVideoBillingRequestID(taskKey)
	merged.ResponseID = taskKey
	merged.VideoCount = 1
	merged.ImageCount = 0
	merged.GenericVideo = true
	merged.VideoResolution = service.NormalizeVideoBillingResolutionOrDefault(merged.VideoResolution)
	merged.VideoDurationSeconds = service.NormalizeGenericVideoBillingDurationSeconds(merged.VideoDurationSeconds)
	return &merged
}
