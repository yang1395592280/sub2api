package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestFillDashboardEntityStatsCountsOpenAIAutoCheapestUsers(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := &usageLogRepository{sql: db}
	stats := &usagestats.DashboardStats{}
	now := time.Date(2026, 7, 11, 8, 0, 0, 0, time.UTC)
	today := now.Truncate(24 * time.Hour)

	mock.ExpectQuery("FROM users\\s+WHERE deleted_at IS NULL").
		WithArgs(today).
		WillReturnRows(sqlmock.NewRows([]string{"total_users", "today_new_users"}).AddRow(int64(10), int64(2)))
	mock.ExpectQuery("group_select_mode = \\$2 AND u.deleted_at IS NULL").
		WithArgs(service.StatusActive, service.APIKeyGroupSelectModeOpenAIAutoCheapest).
		WillReturnRows(sqlmock.NewRows([]string{"total_api_keys", "active_api_keys", "openai_auto_cheapest_users"}).AddRow(int64(17), int64(15), int64(151)))
	mock.ExpectQuery("FROM accounts\\s+WHERE deleted_at IS NULL").
		WithArgs(service.StatusActive, service.StatusError, now, now).
		WillReturnRows(sqlmock.NewRows([]string{"total_accounts", "normal_accounts", "error_accounts", "ratelimit_accounts", "overload_accounts"}).AddRow(int64(5), int64(4), int64(1), int64(0), int64(0)))

	err := repo.fillDashboardEntityStats(context.Background(), stats, today, now)
	require.NoError(t, err)
	require.Equal(t, int64(151), stats.OpenAIAutoCheapestUsers)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGetUserDashboardStatsMergesQueriesAndRunsConcurrently(t *testing.T) {
	db, mock := newSQLMock(t)
	mock.MatchExpectationsInOrder(false)
	repo := &usageLogRepository{sql: db}

	mock.ExpectQuery("(?s)FROM api_keys\\s+WHERE user_id = \\$1 AND deleted_at IS NULL").
		WithArgs(int64(42), service.StatusActive).
		WillReturnRows(sqlmock.NewRows([]string{"total_api_keys", "active_api_keys"}).AddRow(int64(4), int64(3)))

	mock.ExpectQuery("(?s)COUNT\\(\\*\\) FILTER \\(WHERE created_at >= \\$2\\).*FROM usage_logs\\s+WHERE user_id = \\$1").
		WithArgs(int64(42), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"total_requests", "total_input_tokens", "total_output_tokens", "total_cache_creation_tokens", "total_cache_read_tokens",
			"total_cost", "total_actual_cost", "avg_duration_ms",
			"today_requests", "today_input_tokens", "today_output_tokens", "today_cache_creation_tokens", "today_cache_read_tokens",
			"today_cost", "today_actual_cost",
			"recent_requests", "recent_tokens",
		}).AddRow(
			int64(100), int64(1000), int64(500), int64(200), int64(300),
			12.5, 10.0, 420.5,
			int64(10), int64(100), int64(50), int64(20), int64(30),
			1.25, 1.0,
			int64(15), int64(2500),
		))

	mock.ExpectQuery("(?s)FROM wallet_transactions\\s+WHERE user_id = \\$1 AND event_type = 'usage' AND created_at >= \\$2").
		WithArgs(int64(42), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"today_paid_cost", "today_welfare_cost"}).AddRow(0.7, 0.3))

	mock.ExpectQuery("(?s)FROM usage_logs ul\\s+LEFT JOIN groups g").
		WithArgs(int64(42), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"platform", "total_requests", "total_tokens", "total_actual_cost",
			"today_requests", "today_tokens", "today_actual_cost",
		}).AddRow("openai", int64(60), int64(1200), 6.0, int64(6), int64(120), 0.6))

	stats, err := repo.GetUserDashboardStats(context.Background(), 42)
	require.NoError(t, err)
	require.Equal(t, int64(4), stats.TotalAPIKeys)
	require.Equal(t, int64(3), stats.ActiveAPIKeys)
	require.Equal(t, int64(2000), stats.TotalTokens)
	require.Equal(t, int64(200), stats.TodayTokens)
	require.Equal(t, int64(3), stats.Rpm)
	require.Equal(t, int64(500), stats.Tpm)
	require.InDelta(t, 0.7, stats.TodayPaidCost, 1e-9)
	require.InDelta(t, 0.3, stats.TodayWelfareCost, 1e-9)
	require.Len(t, stats.ByPlatform, 1)
	require.Equal(t, "openai", stats.ByPlatform[0].Platform)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGetAPIKeyDashboardStatsSinglePassScan(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := &usageLogRepository{sql: db}

	mock.ExpectQuery("(?s)COUNT\\(\\*\\) FILTER \\(WHERE created_at >= \\$2\\).*FROM usage_logs\\s+WHERE api_key_id = \\$1").
		WithArgs(int64(99), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"total_requests", "total_input_tokens", "total_output_tokens", "total_cache_creation_tokens", "total_cache_read_tokens",
			"total_cost", "total_actual_cost", "avg_duration_ms",
			"today_requests", "today_input_tokens", "today_output_tokens", "today_cache_creation_tokens", "today_cache_read_tokens",
			"today_cost", "today_actual_cost",
			"recent_requests", "recent_tokens",
		}).AddRow(
			int64(25), int64(500), int64(250), int64(50), int64(200),
			3.2, 2.56, 310.0,
			int64(5), int64(100), int64(50), int64(10), int64(40),
			0.64, 0.51,
			int64(10), int64(1000),
		))

	stats, err := repo.GetAPIKeyDashboardStats(context.Background(), 99)
	require.NoError(t, err)
	require.Equal(t, int64(1), stats.TotalAPIKeys)
	require.Equal(t, int64(1), stats.ActiveAPIKeys)
	require.Equal(t, int64(1000), stats.TotalTokens)
	require.Equal(t, int64(200), stats.TodayTokens)
	require.Equal(t, int64(2), stats.Rpm)
	require.Equal(t, int64(200), stats.Tpm)
	require.NoError(t, mock.ExpectationsWereMet())
}
