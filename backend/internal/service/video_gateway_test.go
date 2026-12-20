//go:build unit

package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type genericVideoTestUpstream struct {
	do func(req *http.Request, proxyURL string, accountID int64, concurrency int) (*http.Response, error)
}

func (u *genericVideoTestUpstream) Do(req *http.Request, proxyURL string, accountID int64, concurrency int) (*http.Response, error) {
	return u.do(req, proxyURL, accountID, concurrency)
}

func (u *genericVideoTestUpstream) DoWithTLS(req *http.Request, proxyURL string, accountID int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.do(req, proxyURL, accountID, concurrency)
}

func genericVideoTestAccount(baseURL string, modelMapping map[string]string) *Account {
	creds := map[string]any{
		"api_key":  "sk-video-test",
		"base_url": baseURL,
	}
	if len(modelMapping) > 0 {
		mm := make(map[string]any, len(modelMapping))
		for k, v := range modelMapping {
			mm[k] = v
		}
		creds["model_mapping"] = mm
	}
	return &Account{
		ID:          77,
		Platform:    PlatformVideo,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		Credentials: creds,
	}
}

func TestBuildGenericVideoURL(t *testing.T) {
	u, err := buildGenericVideoURL("https://sub.zzshu.cc", GenericVideoEndpointCreate, "")
	require.NoError(t, err)
	require.Equal(t, "https://sub.zzshu.cc/v1/videos", u)

	u, err = buildGenericVideoURL("https://sub.zzshu.cc/v1/", GenericVideoEndpointCreate, "")
	require.NoError(t, err)
	require.Equal(t, "https://sub.zzshu.cc/v1/videos", u)

	u, err = buildGenericVideoURL("https://sub.zzshu.cc", GenericVideoEndpointStatus, "generic-video:vid_123")
	require.NoError(t, err)
	require.Equal(t, "https://sub.zzshu.cc/v1/videos/vid_123", u)

	u, err = buildGenericVideoURL("https://sub.zzshu.cc/v1", GenericVideoEndpointContent, "generic-video:vid_123")
	require.NoError(t, err)
	require.Equal(t, "https://sub.zzshu.cc/v1/videos/vid_123/content", u)
}

func TestParseGenericVideoRequestPreservesDurationAndRefs(t *testing.T) {
	body := []byte(`{
		"model": "wan3.0",
		"prompt": "a cat walking on the beach",
		"seconds": "30",
		"ratio": "16:9",
		"resolution": "720p",
		"first_frame": {"image_url": "https://cdn.example.com/f1.png"},
		"reference_images": [{"image_url": "https://cdn.example.com/r1.png"}],
		"reference_videos": [{"video_url": "https://cdn.example.com/v1.mp4"}],
		"reference_audios": [{"audio_url": "https://cdn.example.com/a1.mp3"}]
	}`)
	info, err := ParseGenericVideoRequest(body)
	require.NoError(t, err)
	require.Equal(t, "wan3.0", info.Model)
	require.Equal(t, "720p", info.Resolution)
	require.Equal(t, "16:9", info.AspectRatio)
	require.Equal(t, 30, info.DurationSeconds)
	require.Equal(t, []string{"https://cdn.example.com/f1.png", "https://cdn.example.com/r1.png"}, info.InputImageURLs)
}

func TestForwardGenericVideoCreatePreservesReferenceImageSchema(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var capturedURL, capturedAuth string
	var capturedBody []byte
	upstream := &genericVideoTestUpstream{
		do: func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
			capturedURL = req.URL.String()
			capturedAuth = req.Header.Get("Authorization")
			capturedBody, _ = io.ReadAll(req.Body)
			return &http.Response{
				StatusCode: http.StatusAccepted,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader([]byte(`{"id":"vid_999","status":"queued"}`))),
			}, nil
		},
	}
	svc := &OpenAIGatewayService{
		cfg:          &config.Config{Security: config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{AllowInsecureHTTP: true, AllowPrivateHosts: true}}},
		httpUpstream: upstream,
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", nil)

	reqBody := []byte(`{
		"model": "seedance-alias",
		"duration": 20,
		"ratio": "16:9",
		"resolution": "720p",
		"prompt": "test",
		"reference_images": [{"image_url": "https://example.com/ref.png"}],
		"reference_videos": [{"video_url": "https://example.com/ref.mp4"}],
		"reference_audios": [{"audio_url": "https://example.com/ref.mp3"}]
	}`)
	acc := genericVideoTestAccount("https://sub.zzshu.cc", map[string]string{"seedance-alias": "seedance-2.5-720p"})

	result, err := svc.ForwardGenericVideo(context.Background(), c, acc, GenericVideoEndpointCreate, "", reqBody)
	require.NoError(t, err)
	require.Equal(t, "https://sub.zzshu.cc/v1/videos", capturedURL)
	require.Equal(t, "Bearer sk-video-test", capturedAuth)
	require.Equal(t, "seedance-2.5-720p", gjson.GetBytes(capturedBody, "model").String())
	// Must NOT rewrite reference_images[0].image_url into url
	require.Equal(t, "https://example.com/ref.png", gjson.GetBytes(capturedBody, "reference_images.0.image_url").String())
	require.False(t, gjson.GetBytes(capturedBody, "reference_images.0.url").Exists())
	require.Equal(t, "https://example.com/ref.mp4", gjson.GetBytes(capturedBody, "reference_videos.0.video_url").String())
	require.Equal(t, "https://example.com/ref.mp3", gjson.GetBytes(capturedBody, "reference_audios.0.audio_url").String())
	require.Equal(t, http.StatusAccepted, w.Code)
	require.Equal(t, "generic-video:vid_999", result.ResponseID)
	require.Equal(t, 20, result.VideoDurationSeconds)
	require.True(t, result.GenericVideo)
}

func TestForwardGenericVideoStatusAndContent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Run("completed status bills and keeps direct CDN url intact", func(t *testing.T) {
		upstream := &genericVideoTestUpstream{
			do: func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
				require.Equal(t, "https://sub.zzshu.cc/v1/videos/vid_999", req.URL.String())
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(bytes.NewReader([]byte(`{"id":"vid_999","status":"completed","progress":100,"url":"https://oss.example.com/out.mp4"}`))),
				}, nil
			},
		}
		svc := &OpenAIGatewayService{
			cfg:          &config.Config{Security: config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{AllowInsecureHTTP: true, AllowPrivateHosts: true}}},
			httpUpstream: upstream,
		}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/vid_999", nil)

		result, err := svc.ForwardGenericVideo(context.Background(), c, genericVideoTestAccount("https://sub.zzshu.cc", nil), GenericVideoEndpointStatus, "generic-video:vid_999", nil)
		require.NoError(t, err)
		require.Equal(t, 1, result.VideoCount)
		require.True(t, result.GenericVideo)
		require.Equal(t, "https://oss.example.com/out.mp4", gjson.GetBytes(w.Body.Bytes(), "url").String())
	})

	t.Run("content endpoint passes through 409 archive pending verbatim", func(t *testing.T) {
		upstream := &genericVideoTestUpstream{
			do: func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
				require.Equal(t, "https://sub.zzshu.cc/v1/videos/vid_999/content", req.URL.String())
				return &http.Response{
					StatusCode: http.StatusConflict,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(bytes.NewReader([]byte(`{"error":{"message":"video archive is not ready"}}`))),
				}, nil
			},
		}
		svc := &OpenAIGatewayService{
			cfg:          &config.Config{Security: config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{AllowInsecureHTTP: true, AllowPrivateHosts: true}}},
			httpUpstream: upstream,
		}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/vid_999/content", nil)

		_, err := svc.ForwardGenericVideo(context.Background(), c, genericVideoTestAccount("https://sub.zzshu.cc", nil), GenericVideoEndpointContent, "generic-video:vid_999", nil)
		require.Error(t, err)
		require.Equal(t, http.StatusConflict, w.Code)
		require.Contains(t, w.Body.String(), "video archive is not ready")
	})

	t.Run("content endpoint streams 206 video with Range header", func(t *testing.T) {
		var gotRange string
		upstream := &genericVideoTestUpstream{
			do: func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
				gotRange = req.Header.Get("Range")
				return &http.Response{
					StatusCode:    http.StatusPartialContent,
					ContentLength: 4,
					Header: http.Header{
						"Content-Type":  []string{"video/mp4"},
						"Content-Range": []string{"bytes 0-3/100"},
					},
					Body: io.NopCloser(bytes.NewReader([]byte("mp4!"))),
				}, nil
			},
		}
		svc := &OpenAIGatewayService{
			cfg:          &config.Config{Security: config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{AllowInsecureHTTP: true, AllowPrivateHosts: true}}},
			httpUpstream: upstream,
		}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/vid_999/content", nil)
		c.Request.Header.Set("Range", "bytes=0-3")

		result, err := svc.ForwardGenericVideo(context.Background(), c, genericVideoTestAccount("https://sub.zzshu.cc", nil), GenericVideoEndpointContent, "generic-video:vid_999", nil)
		require.NoError(t, err)
		require.Equal(t, "bytes=0-3", gotRange)
		require.Equal(t, http.StatusPartialContent, w.Code)
		require.Equal(t, "mp4!", w.Body.String())
		require.Equal(t, 1, result.VideoCount)
	})
}

func TestCalculateGenericVideoCostSupports30Seconds(t *testing.T) {
	svc := newTestBillingService()
	price720p := 0.06
	cost := svc.CalculateGenericVideoCost("wan3.0", "720p", 1, 30, &VideoPriceConfig{Price720P: &price720p}, 1.0)
	require.InDelta(t, 1.8, cost.TotalCost, 1e-10)
	require.InDelta(t, 1.8, cost.ActualCost, 1e-10)
	require.Equal(t, string(BillingModeVideo), cost.BillingMode)
}

func TestParseGenericVideoDurationCeilsFractionsAndDefaultsTo8(t *testing.T) {
	info1, err := ParseGenericVideoRequest([]byte(`{"model":"wan-3.0-720p","duration":5.2}`))
	require.NoError(t, err)
	require.Equal(t, 6, info1.DurationSeconds)

	info2, err := ParseGenericVideoRequest([]byte(`{"model":"wan-3.0-720p","seconds":"12.1s"}`))
	require.NoError(t, err)
	require.Equal(t, 13, info2.DurationSeconds)

	info3, err := ParseGenericVideoRequest([]byte(`{"model":"wan-3.0-720p"}`))
	require.NoError(t, err)
	require.Equal(t, 8, info3.DurationSeconds)
}

func TestQuoteGenericVideoCostFailClosedAndChannelPriority(t *testing.T) {
	billingSvc := newTestBillingService()
	groupID := int64(101)

	t.Run("rejects unpriced video model fail-closed", func(t *testing.T) {
		svc := &OpenAIGatewayService{billingService: billingSvc}
		apiKey := &APIKey{
			ID:      1,
			GroupID: &groupID,
			Group:   &Group{ID: groupID, Platform: PlatformVideo, RateMultiplier: 1.0},
		}
		_, err := svc.QuoteGenericVideoCost(context.Background(), apiKey, 10, false, "特价seedance-2.5-720p", "720p", 15)
		require.ErrorIs(t, err, ErrVideoPricingNotConfigured)
	})

	t.Run("channel per_request and per_second beat lower group fallback price", func(t *testing.T) {
		seedanceFixed := 5.5
		wan1080PerSec := 0.47
		groupLowPrice := 0.05

		chSvc := &ChannelService{}
		chSvc.cache.Store(&channelCache{
			loadedAt: time.Now(),
			channelByGroupID: map[int64]*Channel{
				groupID: {ID: 9, Name: "video-ch", Status: StatusActive},
			},
			groupPlatform: map[int64]string{
				groupID: PlatformVideo,
			},
			pricingByGroupModel: map[channelModelKey]*ChannelModelPricing{
				{groupID: groupID, platform: PlatformVideo, model: normalizeChannelPricingModelName("特价seedance-2.5-720p")}: {
					Platform:        PlatformVideo,
					BillingMode:     BillingModePerRequest,
					PerRequestPrice: &seedanceFixed,
				},
				{groupID: groupID, platform: PlatformVideo, model: normalizeChannelPricingModelName("wan-3.0-1080p")}: {
					Platform:        PlatformVideo,
					BillingMode:     BillingModeVideo,
					PerRequestPrice: &wan1080PerSec,
				},
			},
		})
		resolver := NewModelPricingResolver(chSvc, billingSvc)
		svc := &OpenAIGatewayService{
			billingService: billingSvc,
			channelService: chSvc,
			resolver:       resolver,
		}
		apiKey := &APIKey{
			ID:      1,
			GroupID: &groupID,
			Group: &Group{
				ID:             groupID,
				Platform:       PlatformVideo,
				RateMultiplier: 1.2,
				VideoPrice480P: &groupLowPrice,
				VideoPrice720P: &groupLowPrice,
			},
		}

		// Seedance 固定按次：$5.5 * 1.2 = $6.60（不乘 30 秒，也不被分组 $0.05 覆盖）
		qSeedance, err := svc.QuoteGenericVideoCost(context.Background(), apiKey, 10, false, "特价seedance-2.5-720p", "720p", 30)
		require.NoError(t, err)
		require.True(t, qSeedance.PerRequest)
		require.InDelta(t, 5.5, qSeedance.TotalCost, 1e-10)
		require.InDelta(t, 6.6, qSeedance.ActualCost, 1e-10)

		// WAN3.0 1080p 按秒：$0.47 * 30 * 1.2 = $16.92（即使客户端省略 resolution 也不被分组 480p $0.05 覆盖）
		qWan, err := svc.QuoteGenericVideoCost(context.Background(), apiKey, 10, false, "wan-3.0-1080p", "", 30)
		require.NoError(t, err)
		require.False(t, qWan.PerRequest)
		require.InDelta(t, 14.1, qWan.TotalCost, 1e-10)
		require.InDelta(t, 16.92, qWan.ActualCost, 1e-10)
	})
}

func TestIsGenericVideoStatusFailedAndForwardFlag(t *testing.T) {
	require.True(t, IsGenericVideoStatusFailed([]byte(`{"id":"vid_1","status":"failed","error":{"message":"nsfw"}}`)))
	require.True(t, IsGenericVideoStatusFailed([]byte(`{"data":{"state":"CANCELLED"}}`)))
	require.True(t, IsGenericVideoStatusFailed([]byte(`{"status":"expired"}`)))
	require.False(t, IsGenericVideoStatusFailed([]byte(`{"status":"completed"}`)))
	require.False(t, IsGenericVideoStatusFailed([]byte(`{"status":"processing"}`)))

	gin.SetMode(gin.TestMode)
	upstream := &genericVideoTestUpstream{
		do: func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader([]byte(`{"id":"vid_fail","status":"failed","fail_reason":"upstream error"}`))),
			}, nil
		},
	}
	svc := &OpenAIGatewayService{
		cfg:          &config.Config{Security: config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{AllowInsecureHTTP: true, AllowPrivateHosts: true}}},
		httpUpstream: upstream,
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/vid_fail", nil)

	result, err := svc.ForwardGenericVideo(context.Background(), c, genericVideoTestAccount("https://sub.zzshu.cc", nil), GenericVideoEndpointStatus, "generic-video:vid_fail", nil)
	require.NoError(t, err)
	require.True(t, result.GenericVideoTerminalFailed)
	require.Zero(t, result.VideoCount)
}

func TestEstimateGenericVideoUpstreamCostUSD(t *testing.T) {
	quote := &GenericVideoPriceQuote{TotalCost: 5.5, ActualCost: 6.6}

	// Default channel price / recharge ratio = 1
	accDefault := &Account{Platform: PlatformVideo, Type: AccountTypeAPIKey}
	require.InDelta(t, 5.5, EstimateGenericVideoUpstreamCostUSD(accDefault, quote), 1e-9)

	// ChannelPrice already normalized by recharge ratio
	cp := 0.5
	accWithChannelPrice := &Account{Platform: PlatformVideo, Type: AccountTypeAPIKey, ChannelPrice: &cp, UpstreamRechargeRatio: 2}
	require.InDelta(t, 2.75, EstimateGenericVideoUpstreamCostUSD(accWithChannelPrice, quote), 1e-9)

	// RechargeRatio without explicit ChannelPrice
	accWithRatioOnly := &Account{Platform: PlatformVideo, Type: AccountTypeAPIKey, UpstreamRechargeRatio: 5}
	require.InDelta(t, 1.1, EstimateGenericVideoUpstreamCostUSD(accWithRatioOnly, quote), 1e-9)
}

func TestIsUpstreamInsufficientBalanceResponseAndForwardDetection(t *testing.T) {
	require.True(t, IsUpstreamInsufficientBalanceResponse(http.StatusPaymentRequired, []byte(`{"error":"pay"}`)))
	require.True(t, IsUpstreamInsufficientBalanceResponse(http.StatusForbidden, []byte(`{"error":{"type":"insufficient_quota","message":"user quota is not enough"}}`)))
	require.True(t, IsUpstreamInsufficientBalanceResponse(http.StatusTooManyRequests, []byte(`{"error":{"message":"余额不足，请充值"}}`)))
	require.False(t, IsUpstreamInsufficientBalanceResponse(http.StatusBadRequest, []byte(`{"error":{"message":"invalid prompt parameter"}}`)))

	gin.SetMode(gin.TestMode)
	upstream := &genericVideoTestUpstream{
		do: func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusForbidden,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader([]byte(`{"error":{"type":"insufficient_quota","message":"user quota is not enough"}}`))),
			}, nil
		},
	}
	svc := &OpenAIGatewayService{
		cfg:          &config.Config{Security: config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{AllowInsecureHTTP: true, AllowPrivateHosts: true}}},
		httpUpstream: upstream,
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", nil)

	_, err := svc.ForwardGenericVideo(
		context.Background(),
		c,
		genericVideoTestAccount("https://sub.zzshu.cc", nil),
		GenericVideoEndpointCreate,
		"",
		[]byte(`{"model":"seedance-2.0","prompt":"a cat"}`),
	)
	var balErr *GenericVideoUpstreamBalanceError
	require.ErrorAs(t, err, &balErr)
	require.Equal(t, http.StatusForbidden, balErr.StatusCode)
	require.False(t, IsResponseCommitted(c), "upstream insufficient balance should not commit raw upstream body so handler can failover or return friendly notice")
}
