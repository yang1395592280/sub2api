//go:build unit

package routes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	servermiddleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type desktopAuthUsers struct {
	service.UserRepository
	user service.User
}

func (r *desktopAuthUsers) GetByID(_ context.Context, id int64) (*service.User, error) {
	if id != r.user.ID {
		return nil, service.ErrUserNotFound
	}
	user := r.user
	return &user, nil
}

func (*desktopAuthUsers) GetUserAvatar(context.Context, int64) (*service.UserAvatar, error) {
	return nil, nil
}

func TestDesktopAuthorizationRoutes(t *testing.T) {
	cache := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: cache.Addr()})
	t.Cleanup(func() { _ = redisClient.Close() })
	now := time.Now()
	users := &desktopAuthUsers{user: service.User{
		ID: 123, Role: service.RoleUser, Status: service.StatusActive, LastActiveAt: &now,
	}}
	cfg := &config.Config{JWT: config.JWTConfig{
		Secret: "desktop-auth-test-secret", AccessTokenExpireMinutes: 60, RefreshTokenExpireDays: 1,
	}}
	authService := service.ProvideAuthService(
		nil, users, nil, repository.NewRefreshTokenCache(redisClient), cfg,
		nil, nil, nil, nil, nil, nil, // settings, email and captcha
		nil, nil, nil, nil, nil, // promo, subscriptions, affiliates, quotas and MCP
		repository.NewDesktopAuthCodeStore(redisClient),
	)
	userService := service.NewUserService(users, nil, nil, nil)
	jwt := servermiddleware.NewJWTAuthMiddleware(authService, userService, nil, nil)
	engine := gin.New()
	engine.Use(servermiddleware.SessionBindingContext(cfg))
	handlers := &handler.Handlers{Auth: handler.NewAuthHandler(cfg, authService, userService, nil, nil, nil, nil, nil)}
	RegisterAuthRoutes(engine.Group("/api/v1"), handlers, jwt, func(c *gin.Context) { c.Next() }, redisClient, nil,
		servermiddleware.NewPanelRateLimiter(redisClient, nil))

	browserBinding := &service.SessionBinding{IP: "192.0.2.20", UserAgent: "Test Browser"}
	browserContext := service.WithSessionBinding(context.Background(), browserBinding)
	browserSession, err := authService.GenerateTokenPair(browserContext, &users.user, "")
	require.NoError(t, err)
	browserClaims, err := authService.ValidateToken(browserSession.AccessToken)
	require.NoError(t, err)
	post := func(path, bearer, userAgent string, payload []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/desktop/"+path, bytes.NewReader(payload))
		req.RemoteAddr = "192.0.2.20:8080"
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, req)
		return response
	}
	const callback = "http://127.0.0.1:56000/loomex-agent-callback"
	const desktopAgent = "Loomex-Agent/test"
	verifier := strings.Repeat("a", 64)
	digest := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(digest[:])
	consent := func(userID int64, redirect, method string) []byte {
		t.Helper()
		body, err := json.Marshal(gin.H{
			"user_id": userID, "redirect_uri": redirect,
			"code_challenge": challenge, "code_challenge_method": method,
		})
		require.NoError(t, err)
		return body
	}
	issue := func(t *testing.T) string {
		t.Helper()
		response := post("authorize", browserSession.AccessToken, browserBinding.UserAgent, consent(users.user.ID, callback, "S256"))
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
		var result struct {
			Data struct {
				Code string `json:"code"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
		require.Len(t, result.Data.Code, 43)
		return result.Data.Code
	}
	tokenRequest := func(code, redirect, verifier string) []byte {
		t.Helper()
		body, err := json.Marshal(gin.H{"code": code, "redirect_uri": redirect, "code_verifier": verifier})
		require.NoError(t, err)
		return body
	}
	exchange := func(payload []byte) *httptest.ResponseRecorder { return post("token", "", desktopAgent, payload) }

	require.Equal(t, http.StatusUnauthorized, post("authorize", "", browserBinding.UserAgent, consent(users.user.ID, callback, "S256")).Code)
	require.Equal(t, http.StatusForbidden, post("authorize", browserSession.AccessToken, browserBinding.UserAgent, consent(users.user.ID+1, callback, "S256")).Code)
	for _, invalid := range [][]byte{
		consent(users.user.ID, "https://example.invalid/loomex-agent-callback", "S256"),
		consent(users.user.ID, callback, "plain"),
	} {
		require.Equal(t, http.StatusBadRequest, post("authorize", browserSession.AccessToken, browserBinding.UserAgent, invalid).Code)
	}
	t.Run("only one exchange can create a separate desktop session", func(t *testing.T) {
		code := issue(t)
		require.Equal(t, http.StatusBadRequest, exchange(tokenRequest(code, callback, strings.Repeat("b", 64))).Code)
		otherPort := strings.Replace(callback, "56000", "56001", 1)
		require.Equal(t, http.StatusBadRequest, exchange(tokenRequest(code, otherPort, verifier)).Code)
		payload := tokenRequest(code, callback, verifier)
		results := make(chan *httptest.ResponseRecorder, 4)
		for range cap(results) {
			go func() { results <- exchange(payload) }()
		}
		successes := 0
		for range cap(results) {
			response := <-results
			require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
			if response.Code != http.StatusOK {
				require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
				continue
			}
			successes++
			var result struct {
				Data service.TokenPair `json:"data"`
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
			require.NotEmpty(t, result.Data.RefreshToken)
			require.NotEqual(t, browserSession.RefreshToken, result.Data.RefreshToken)
			claims, err := authService.ValidateToken(result.Data.AccessToken)
			require.NoError(t, err)
			require.Equal(t, users.user.ID, claims.UserID)
			require.NotEqual(t, browserClaims.SessionID, claims.SessionID)
			desktopBinding := &service.SessionBinding{IP: browserBinding.IP, UserAgent: desktopAgent}
			require.Equal(t, desktopBinding.Hash(), claims.BindingHash)
		}
		require.Equal(t, 1, successes)
	})
	t.Run("expired code is rejected", func(t *testing.T) {
		code := issue(t)
		cache.FastForward(91 * time.Second)
		require.Equal(t, http.StatusBadRequest, exchange(tokenRequest(code, callback, verifier)).Code)
	})
	t.Run("disabled user is rejected", func(t *testing.T) {
		code := issue(t)
		users.user.Status = service.StatusDisabled
		t.Cleanup(func() { users.user.Status = service.StatusActive })
		require.Equal(t, http.StatusBadRequest, exchange(tokenRequest(code, callback, verifier)).Code)
	})
	t.Run("changed token version invalidates code", func(t *testing.T) {
		code := issue(t)
		users.user.TokenVersion++
		require.Equal(t, http.StatusBadRequest, exchange(tokenRequest(code, callback, verifier)).Code)
	})
}
