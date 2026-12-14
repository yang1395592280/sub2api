package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGameExchangeChecksWelfareNetUnderLock(t *testing.T) {
	const userID int64 = 7
	const pointsBefore int64 = 10
	for _, tc := range []struct {
		name   string
		wallet service.WalletBalance
		amount float64
		denied bool
	}{
		{name: "negative net", wallet: service.WalletBalance{Liyu: -14, Gift: 0.01}, amount: 0.01, denied: true},
		{name: "zero net", wallet: service.WalletBalance{Liyu: -1, Gift: 1}, amount: 0.01, denied: true},
		{name: "above positive net", wallet: service.WalletBalance{Checkin: 0.25, Liyu: -0.25, Gift: 0.75}, amount: 0.76, denied: true},
		{name: "exact positive net", wallet: service.WalletBalance{Checkin: 0.25, Liyu: -0.25, Gift: 0.75}, amount: 0.75},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer func() { _ = db.Close() }()
			repo := NewGameCenterRepository(nil, db)
			input := service.ExchangeBalanceToPointsInput{UserID: userID, Amount: tc.amount, TargetPoints: 75, Rate: 100}

			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT checkin_balance, liyu_balance, gift_balance, points FROM users WHERE id = \$1 AND deleted_at IS NULL FOR UPDATE`).
				WithArgs(userID).
				WillReturnRows(sqlmock.NewRows([]string{"checkin_balance", "liyu_balance", "gift_balance", "points"}).
					AddRow(tc.wallet.Checkin, tc.wallet.Liyu, tc.wallet.Gift, pointsBefore))
			if tc.denied {
				mock.ExpectRollback()
			} else {
				const paid = 11.87
				mock.ExpectQuery(walletDeltaSQL).WithArgs(0.0, -0.25, 0.0, -0.50, userID).
					WillReturnRows(walletRows(service.WalletBalance{Paid: paid, Liyu: -0.25, Gift: 0.25}))
				mock.ExpectExec(`INSERT INTO wallet_transactions`).
					WithArgs(userID, "game_exchange_in", sqlmock.AnyArg(), 0, 0.0, -0.25, 0.0, -0.50, paid, 0.0, -0.25, 0.25, nil, sqlmock.AnyArg()).
					WillReturnResult(sqlmock.NewResult(1, 1))
				mock.ExpectExec(`UPDATE users SET points`).WithArgs(userID, pointsBefore+input.TargetPoints).
					WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectQuery(`INSERT INTO game_points_exchanges`).
					WithArgs(userID, service.GameCenterExchangeDirectionBalanceToPoints, input.Amount, input.TargetPoints, input.Rate).
					WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
				mock.ExpectExec(`INSERT INTO game_points_ledger`).
					WithArgs(userID, input.TargetPoints, pointsBefore, pointsBefore+input.TargetPoints, 1).
					WillReturnResult(sqlmock.NewResult(1, 1))
				mock.ExpectCommit()
			}

			result, err := repo.ExchangeBalanceToPoints(context.Background(), input)
			if tc.denied {
				require.ErrorIs(t, err, service.ErrGameCenterInsufficientBalance)
				require.Nil(t, result)
			} else {
				require.NoError(t, err)
				require.Equal(t, input.TargetPoints, result.TargetPoints)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestBuildGamePointsWhere(t *testing.T) {
	t.Run("empty filter", func(t *testing.T) {
		where, args := buildGamePointsWhere("gl", "created_at", service.GamePointsLedgerFilter{})
		require.Empty(t, where)
		require.Empty(t, args)
	})

	t.Run("filter with user_id only", func(t *testing.T) {
		uid := int64(123)
		where, args := buildGamePointsWhere("gl", "created_at", service.GamePointsLedgerFilter{
			UserID: &uid,
		})
		require.Equal(t, " WHERE gl.user_id = $1", where)
		require.Equal(t, []any{int64(123)}, args)
	})

	t.Run("filter with start and end time", func(t *testing.T) {
		start := time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC)
		end := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
		where, args := buildGamePointsWhere("gl", "created_at", service.GamePointsLedgerFilter{
			StartTime: &start,
			EndTime:   &end,
		})
		require.Equal(t, " WHERE gl.created_at >= $1 AND gl.created_at < $2", where)
		require.Len(t, args, 2)
		require.Equal(t, start, args[0])
		require.Equal(t, end, args[1])
	})

	t.Run("filter with user_id and times", func(t *testing.T) {
		uid := int64(456)
		start := time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC)
		end := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
		where, args := buildGamePointsWhere("gpc", "claimed_at", service.GamePointsLedgerFilter{
			UserID:    &uid,
			StartTime: &start,
			EndTime:   &end,
		})
		require.Equal(t, " WHERE gpc.user_id = $1 AND gpc.claimed_at >= $2 AND gpc.claimed_at < $3", where)
		require.Len(t, args, 3)
		require.Equal(t, int64(456), args[0])
		require.Equal(t, start, args[1])
		require.Equal(t, end, args[2])
	})
}
