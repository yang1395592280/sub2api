//go:build unit

package handler

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type agentKeyHandlerRepo struct {
	service.APIKeyRepository
	key        service.APIKey
	keys       []service.APIKey
	source     string
	deletedIDs []int64
}

func (r *agentKeyHandlerRepo) ListByUserID(_ context.Context, _ int64, _ pagination.PaginationParams, filters service.APIKeyListFilters) ([]service.APIKey, *pagination.PaginationResult, error) {
	r.source = filters.Source
	if len(r.keys) > 0 {
		return r.keys, &pagination.PaginationResult{Total: int64(len(r.keys))}, nil
	}
	return []service.APIKey{r.key}, &pagination.PaginationResult{Total: 1}, nil
}

func (r *agentKeyHandlerRepo) DeleteWithAudit(_ context.Context, id int64) error {
	r.deletedIDs = append(r.deletedIDs, id)
	return nil
}

func (r *agentKeyHandlerRepo) GetByID(context.Context, int64) (*service.APIKey, error) {
	return &r.key, nil
}

func TestAPIKeyHandler_AgentKeyVisibility(t *testing.T) {
	const fixture = "demo-a-only-for-this-test-b123"
	repo := &agentKeyHandlerRepo{key: service.APIKey{ID: 7, UserID: 2, Name: "Loomex Agent (Codex)", Key: fixture}}
	h := NewAPIKeyHandler(service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, nil))
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
	})
	router.GET("/keys", h.List)
	router.GET("/keys/:id", h.GetByID)
	router.POST("/keys", h.Create)

	for _, tc := range []struct {
		path  string
		value string
	}{
		{"/keys?source=loomex_agent", "demo-a****b123"},
		{"/keys?source=all", "demo-a****b123"},
		{"/keys/7", "demo-a****b123"},
		{"/keys?status=active", fixture},
	} {
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, tc.path, nil))
		require.Equal(t, http.StatusOK, rr.Code)
		require.Contains(t, rr.Body.String(), tc.value)
		if tc.value != fixture {
			require.NotContains(t, rr.Body.String(), fixture)
		}
		if tc.path == "/keys?source=loomex_agent" {
			require.Equal(t, service.APIKeySourceLoomexAgent, repo.source)
		}
	}

	rr := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/keys?source=personal", strings.NewReader(`{"name":"Loomex Agent (Codex)"}`))
	router.ServeHTTP(rr, request)
	require.Equal(t, http.StatusBadRequest, rr.Code)
	require.Contains(t, rr.Body.String(), "AGENT_API_KEY_NAME_RESERVED")
}

func TestAPIKeyHandler_DeleteLoomexAgentKeys(t *testing.T) {
	repo := &agentKeyHandlerRepo{
		keys: []service.APIKey{
			{ID: 7, UserID: 2, Name: "Loomex Agent (Codex)", Key: "sk-agent-7"},
			{ID: 8, UserID: 2, Name: "Personal key", Key: "sk-personal-8"},
		},
	}
	h := NewAPIKeyHandler(service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, nil))
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
	})
	router.DELETE("/keys", h.DeleteLoomexAgentKeys)

	for _, badPath := range []string{"/keys", "/keys?source=personal", "/keys?source=all"} {
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, httptest.NewRequest(http.MethodDelete, badPath, nil))
		require.Equal(t, http.StatusBadRequest, rr.Code)
	}
	require.Empty(t, repo.deletedIDs)

	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, httptest.NewRequest(http.MethodDelete, "/keys?source=loomex_agent", nil))
	require.Equal(t, http.StatusOK, rr.Code)
	require.Contains(t, rr.Body.String(), `"deleted_count":1`)
	require.Equal(t, []int64{7}, repo.deletedIDs)
}

func TestValidateAPIKeyCreateRequest(t *testing.T) {
	zero, large, negative, nan, inf := 0.0, 1e100, -1.0, math.NaN(), math.Inf(1)
	positiveDays, zeroDays, negativeDays := 1, 0, -1
	require.NoError(t, validateAPIKeyCreateRequest(CreateAPIKeyRequest{}))
	require.NoError(t, validateAPIKeyCreateRequest(CreateAPIKeyRequest{Quota: &zero, RateLimit5h: &large, ExpiresInDays: &positiveDays}))

	for _, req := range []CreateAPIKeyRequest{
		{Quota: &negative},
		{Quota: &nan},
		{RateLimit5h: &inf},
		{RateLimit1d: &negative},
		{RateLimit7d: &negative},
		{ExpiresInDays: &zeroDays},
		{ExpiresInDays: &negativeDays},
	} {
		require.Error(t, validateAPIKeyCreateRequest(req))
	}
}

func TestValidateAPIKeyUpdateRequest(t *testing.T) {
	zero, large, negative, nan, inf := 0.0, 1e100, -1.0, math.NaN(), math.Inf(-1)
	require.NoError(t, validateAPIKeyUpdateRequest(UpdateAPIKeyRequest{Quota: &zero, RateLimit7d: &large}))

	for _, req := range []UpdateAPIKeyRequest{
		{Quota: &negative},
		{RateLimit5h: &nan},
		{RateLimit1d: &inf},
		{RateLimit7d: &negative},
	} {
		require.Error(t, validateAPIKeyUpdateRequest(req))
	}
}
