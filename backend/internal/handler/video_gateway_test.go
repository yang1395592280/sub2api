package handler

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type stubUpstreamBalanceRefresher struct {
	calls   int
	account *service.Account
	err     error
}

func (s *stubUpstreamBalanceRefresher) Refresh(_ context.Context, _ int64) (*service.Account, error) {
	s.calls++
	return s.account, s.err
}

func TestEnsureGenericVideoUpstreamBalance(t *testing.T) {
	quote := &service.GenericVideoPriceQuote{TotalCost: 5.0, ActualCost: 6.0}

	t.Run("fresh sufficient balance skips live refresh", func(t *testing.T) {
		refresher := &stubUpstreamBalanceRefresher{}
		h := &OpenAIGatewayHandler{upstreamBalanceRefresher: refresher}
		acc := &service.Account{
			ID:       1,
			Platform: service.PlatformVideo,
			Type:     service.AccountTypeAPIKey,
			Extra: map[string]any{
				"upstream_balance_remaining":  30.0,
				"upstream_balance_unit":       "USD",
				"upstream_balance_status":     service.UpstreamBalanceStatusOK,
				"upstream_balance_updated_at": time.Now().UTC().Format(time.RFC3339),
			},
		}
		eligible, checked := h.ensureGenericVideoUpstreamBalance(context.Background(), acc, quote, nil)
		require.True(t, eligible)
		require.True(t, checked)
		require.Equal(t, 0, refresher.calls)
	})

	t.Run("insufficient balance rejects after live refresh confirms low balance", func(t *testing.T) {
		refresher := &stubUpstreamBalanceRefresher{
			account: &service.Account{
				ID:       2,
				Platform: service.PlatformVideo,
				Type:     service.AccountTypeAPIKey,
				Extra: map[string]any{
					"upstream_balance_remaining":  1.2,
					"upstream_balance_unit":       "USD",
					"upstream_balance_status":     service.UpstreamBalanceStatusOK,
					"upstream_balance_updated_at": time.Now().UTC().Format(time.RFC3339),
				},
			},
		}
		h := &OpenAIGatewayHandler{upstreamBalanceRefresher: refresher}
		acc := &service.Account{
			ID:       2,
			Platform: service.PlatformVideo,
			Type:     service.AccountTypeAPIKey,
			Extra: map[string]any{
				"upstream_balance_remaining":  1.5,
				"upstream_balance_unit":       "USD",
				"upstream_balance_status":     service.UpstreamBalanceStatusOK,
				"upstream_balance_updated_at": time.Now().UTC().Add(-5 * time.Second).Format(time.RFC3339),
			},
		}
		eligible, checked := h.ensureGenericVideoUpstreamBalance(context.Background(), acc, quote, nil)
		require.False(t, eligible)
		require.True(t, checked)
		require.Equal(t, 1, refresher.calls)
	})

	t.Run("stale low balance passes once live refresh sees admin top-up", func(t *testing.T) {
		refresher := &stubUpstreamBalanceRefresher{
			account: &service.Account{
				ID:       3,
				Platform: service.PlatformVideo,
				Type:     service.AccountTypeAPIKey,
				Extra: map[string]any{
					"upstream_balance_remaining":  50.0,
					"upstream_balance_unit":       "USD",
					"upstream_balance_status":     service.UpstreamBalanceStatusOK,
					"upstream_balance_updated_at": time.Now().UTC().Format(time.RFC3339),
				},
			},
		}
		h := &OpenAIGatewayHandler{upstreamBalanceRefresher: refresher}
		acc := &service.Account{
			ID:       3,
			Platform: service.PlatformVideo,
			Type:     service.AccountTypeAPIKey,
			Extra: map[string]any{
				"upstream_balance_remaining":  0.5,
				"upstream_balance_unit":       "USD",
				"upstream_balance_status":     service.UpstreamBalanceStatusOK,
				"upstream_balance_updated_at": time.Now().UTC().Add(-20 * time.Second).Format(time.RFC3339),
			},
		}
		eligible, checked := h.ensureGenericVideoUpstreamBalance(context.Background(), acc, quote, nil)
		require.True(t, eligible)
		require.True(t, checked)
		require.Equal(t, 1, refresher.calls)
	})

	t.Run("unknown balance when live refresh fails allows request to proceed", func(t *testing.T) {
		refresher := &stubUpstreamBalanceRefresher{err: errors.New("unsupported upstream")}
		h := &OpenAIGatewayHandler{upstreamBalanceRefresher: refresher}
		acc := &service.Account{
			ID:       4,
			Platform: service.PlatformVideo,
			Type:     service.AccountTypeAPIKey,
		}
		eligible, checked := h.ensureGenericVideoUpstreamBalance(context.Background(), acc, quote, nil)
		require.True(t, eligible)
		require.False(t, checked)
		require.Equal(t, 1, refresher.calls)
	})
}
