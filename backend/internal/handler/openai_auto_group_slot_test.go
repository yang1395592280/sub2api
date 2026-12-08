//go:build unit

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAutomaticGroupReleasesSelectedAccountSlot(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const (
		responseBody    = `{"model":"gpt-5.1","input":"hello"}`
		imageToolBody   = `{"model":"gpt-5.1","input":"draw a cat","tools":[{"type":"image_generation"}]}`
		messagesBody    = `{"model":"gpt-5.1","max_tokens":10,"messages":[{"role":"user","content":"hello"}]}`
		imageBody       = `{"model":"gpt-image-1","prompt":"draw a cat"}`
		embeddingsBody  = `{"model":"text-embedding-3-small","input":"hello"}`
		alphaSearchBody = `{"model":"gpt-5.1","commands":{"search_query":[{"q":"news"}]}}`
	)
	for _, test := range []struct {
		name     string
		path     string
		body     string
		handler  func(*OpenAIGatewayHandler, *gin.Context)
		balance  float64
		deny     func(*service.Group)
		wantText string
		ws       bool
		forward  bool
	}{
		{name: "responses billing", path: "/v1/responses", body: responseBody, handler: (*OpenAIGatewayHandler).Responses},
		{name: "chat completions billing", path: "/v1/chat/completions", body: messagesBody, handler: (*OpenAIGatewayHandler).ChatCompletions},
		{name: "messages billing", path: "/v1/messages", body: messagesBody, handler: (*OpenAIGatewayHandler).Messages},
		{name: "images billing", path: "/v1/images/generations", body: imageBody, handler: (*OpenAIGatewayHandler).Images},
		{name: "embeddings billing", path: "/v1/embeddings", body: embeddingsBody, handler: (*OpenAIGatewayHandler).Embeddings},
		{name: "alpha search billing", path: "/v1/alpha/search", body: alphaSearchBody, handler: (*OpenAIGatewayHandler).AlphaSearch},
		{name: "alpha search success", path: "/v1/alpha/search", body: alphaSearchBody, handler: (*OpenAIGatewayHandler).AlphaSearch, balance: 1, forward: true},
		{name: "responses image permission", path: "/v1/responses", body: imageToolBody, handler: (*OpenAIGatewayHandler).Responses, balance: 1,
			deny: func(g *service.Group) { g.AllowImageGeneration = false }, wantText: service.ImageGenerationPermissionMessage()},
		{name: "images permission", path: "/v1/images/generations", body: imageBody, handler: (*OpenAIGatewayHandler).Images, balance: 1,
			deny: func(g *service.Group) { g.AllowImageGeneration = false }, wantText: service.ImageGenerationPermissionMessage()},
		{name: "messages permission", path: "/v1/messages", body: messagesBody, handler: (*OpenAIGatewayHandler).Messages, balance: 1,
			deny: func(g *service.Group) { g.AllowMessagesDispatch = false }, wantText: "This group does not allow /v1/messages dispatch"},
		{name: "websocket billing", path: "/v1/responses", body: responseBody, handler: (*OpenAIGatewayHandler).ResponsesWebSocket, ws: true,
			wantText: "billing check failed"},
		{name: "websocket image permission", path: "/v1/responses", body: imageToolBody, handler: (*OpenAIGatewayHandler).ResponsesWebSocket, ws: true, balance: 1,
			deny: func(g *service.Group) { g.AllowImageGeneration = false }, wantText: service.ImageGenerationPermissionMessage()},
	} {
		t.Run(test.name, func(t *testing.T) {
			group := service.Group{ID: 10, Platform: service.PlatformOpenAI, Status: service.StatusActive, RateMultiplier: 1,
				AllowAutoCheapestScheduling: true, AllowMessagesDispatch: true, AllowImageGeneration: true}
			if test.deny != nil {
				test.deny(&group)
			}
			key := &service.APIKey{ID: 7, UserID: 7, User: &service.User{ID: 7, Status: service.StatusActive}, GroupSelectMode: service.APIKeyGroupSelectModeOpenAIAutoCheapest}
			account := service.Account{ID: 11, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive,
				Schedulable: true, Concurrency: 1, GroupIDs: []int64{group.ID}, Credentials: map[string]any{"api_key": "sk-test"}}
			account.Extra = map[string]any{"openai_apikey_responses_websockets_v2_enabled": true}
			repo := &grokCredentialHandlerRepo{accounts: []service.Account{account}}
			upstream := &grokCredentialHandlerUpstream{}
			usage := &autoGroupFailoverUsageRepo{}
			var acquired atomic.Int32
			cache := &concurrencyCacheMock{
				acquireUserSlotFn: func(context.Context, int64, int, string) (bool, error) { return true, nil },
				acquireAccountSlotFn: func(context.Context, int64, int, string) (bool, error) {
					acquired.Add(1)
					return true, nil
				},
			}
			concurrency := service.NewConcurrencyService(cache)
			cfg := &config.Config{}
			if test.forward {
				cfg.RunMode = config.RunModeSimple
			}
			cfg.Gateway.OpenAIWS.Enabled = true
			cfg.Gateway.OpenAIWS.APIKeyEnabled = true
			cfg.Gateway.OpenAIWS.ResponsesWebsocketsV2 = true
			billing := service.NewBillingCacheService(newHandlerInflightCache(test.balance), nil, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billing.Stop)
			gateway := service.NewOpenAIGatewayService(repo, usage, nil, nil, nil, nil, nil, cfg, nil, concurrency,
				service.NewBillingService(cfg, nil), nil, billing, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
			gateway.SetOpenAIAutoCheapestGroupResolver(service.NewOpenAIAutoCheapestGroupResolver(&inflightAutoGroupsProvider{groups: []service.Group{group}}), nil)
			handler := NewOpenAIGatewayHandler(gateway, concurrency, billing, &service.APIKeyService{}, nil, nil, nil, nil, cfg)
			router := gin.New()
			handle := func(c *gin.Context) {
				c.Set(string(middleware.ContextKeyAPIKey), key)
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7, Concurrency: 1})
				test.handler(handler, c)
			}
			if test.ws {
				done := make(chan struct{})
				router.GET(test.path, func(c *gin.Context) {
					defer close(done)
					handle(c)
				})
				server := httptest.NewServer(router)
				defer server.Close()
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				client, _, err := coderws.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+test.path, nil)
				require.NoError(t, err)
				defer client.CloseNow()
				firstFrame := `{"type":"response.create",` + strings.TrimPrefix(test.body, "{")
				require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(firstFrame)))
				_, _, err = client.Read(ctx)
				require.Equal(t, coderws.StatusPolicyViolation, coderws.CloseStatus(err), "%v", err)
				require.ErrorContains(t, err, test.wantText)
				select {
				case <-done:
				case <-ctx.Done():
					t.Fatal("WebSocket handler did not finish")
				}
			} else {
				router.POST(test.path, handle)
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body))
				req.Header.Set("Content-Type", "application/json")
				router.ServeHTTP(rec, req)
				if test.forward {
					require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				} else {
					require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
					wantText := test.wantText
					if wantText == "" {
						wantText = service.ErrInsufficientBalance.Message
					}
					require.Contains(t, rec.Body.String(), wantText)
				}
			}
			if test.forward {
				require.Equal(t, []int64{account.ID}, upstream.accountHits())
				require.Len(t, usage.logs, 1)
				require.Equal(t, &group.ID, usage.logs[0].GroupID)
			} else {
				require.Empty(t, upstream.accountHits())
				require.Empty(t, usage.logs)
			}
			require.Equal(t, int32(1), acquired.Load(), "调度器应预占一个并发槽")
			require.Equal(t, int32(1), atomic.LoadInt32(&cache.releaseAccountCalled), "处理结束后必须归还调度器预占的并发槽")
		})
	}
}
