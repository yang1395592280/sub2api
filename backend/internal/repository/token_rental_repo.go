package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type tokenRentalRepository struct {
	db *sql.DB
}

func NewTokenRentalRepository(db *sql.DB) service.TokenRentalRepository {
	return &tokenRentalRepository{db: db}
}

func (r *tokenRentalRepository) UpsertRentalAccount(ctx context.Context, in service.RentalAccountUpsertInput) (*service.RentalAccount, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("token rental repository not initialized")
	}
	modelsJSON, err := json.Marshal(in.SupportedModels)
	if err != nil {
		modelsJSON = []byte("[]")
	}
	platform := strings.TrimSpace(in.Platform)
	if platform == "" {
		platform = service.PlatformOpenAI
	}
	planType := strings.TrimSpace(in.PlanType)
	if planType == "" {
		planType = "unknown"
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = service.RentalAccountStatusPaused
	}
	if in.MaxConcurrency < 1 {
		in.MaxConcurrency = 1
	}
	if in.MaxConcurrency > 4 {
		in.MaxConcurrency = 4
	}
	if in.Reserve5hPct < 5 {
		in.Reserve5hPct = 5
	}
	if in.Reserve5hPct > 95 {
		in.Reserve5hPct = 95
	}
	if in.Reserve7dPct < 5 {
		in.Reserve7dPct = 5
	}
	if in.Reserve7dPct > 95 {
		in.Reserve7dPct = 95
	}

	const q = `
		INSERT INTO rental_accounts (
			seller_user_id, device_id, local_account_id, account_label, platform, plan_type,
			supported_models, status, total_quota_cap, daily_quota_cap, reserve_5h_pct, reserve_7d_pct,
			max_concurrency, last_5h_remaining_pct, last_7d_remaining_pct, last_online_at, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7::jsonb, $8, $9, $10, $11, $12,
			$13, $14, $15, NOW(), NOW(), NOW()
		)
		ON CONFLICT (seller_user_id, device_id, local_account_id) DO UPDATE SET
			account_label         = CASE WHEN EXCLUDED.account_label <> '' THEN EXCLUDED.account_label ELSE rental_accounts.account_label END,
			plan_type             = CASE WHEN EXCLUDED.plan_type <> 'unknown' THEN EXCLUDED.plan_type ELSE rental_accounts.plan_type END,
			supported_models      = CASE WHEN jsonb_array_length(EXCLUDED.supported_models) > 0 THEN EXCLUDED.supported_models ELSE rental_accounts.supported_models END,
			status                = CASE
				WHEN rental_accounts.status = 'banned' THEN 'banned'
				ELSE EXCLUDED.status
			END,
			total_quota_cap       = EXCLUDED.total_quota_cap,
			daily_quota_cap       = EXCLUDED.daily_quota_cap,
			reserve_5h_pct        = EXCLUDED.reserve_5h_pct,
			reserve_7d_pct        = EXCLUDED.reserve_7d_pct,
			max_concurrency       = EXCLUDED.max_concurrency,
			last_5h_remaining_pct = COALESCE(EXCLUDED.last_5h_remaining_pct, rental_accounts.last_5h_remaining_pct),
			last_7d_remaining_pct = COALESCE(EXCLUDED.last_7d_remaining_pct, rental_accounts.last_7d_remaining_pct),
			last_online_at        = NOW(),
			updated_at            = NOW()
		RETURNING id
	`
	var id int64
	if err := r.db.QueryRowContext(ctx, q,
		in.SellerUserID, in.DeviceID, in.LocalAccountID, in.AccountLabel, platform, planType,
		string(modelsJSON), status, in.TotalQuotaCap, in.DailyQuotaCap, in.Reserve5hPct, in.Reserve7dPct,
		in.MaxConcurrency, in.Last5hRemainingPct, in.Last7dRemainingPct,
	).Scan(&id); err != nil {
		return nil, err
	}
	return r.GetRentalAccountByID(ctx, id)
}

func scanRentalAccount(scanner interface {
	Scan(dest ...any) error
}) (*service.RentalAccount, error) {
	var a service.RentalAccount
	var upstreamAccID sql.NullInt64
	var modelsRaw []byte
	var rem5h, rem7d sql.NullFloat64
	var lastQC, lastOnline sql.NullTime
	var sellerEmail, sellerUsername sql.NullString

	err := scanner.Scan(
		&a.ID, &a.SellerUserID, &upstreamAccID, &sellerEmail, &sellerUsername,
		&a.DeviceID, &a.LocalAccountID, &a.AccountLabel, &a.Platform, &a.PlanType,
		&modelsRaw, &a.Status,
		&a.TotalQuotaCap, &a.TotalQuotaUsed, &a.DailyQuotaCap, &a.DailyQuotaUsed, &a.DailyQuotaResetAt,
		&a.Reserve5hPct, &a.Reserve7dPct, &a.MaxConcurrency,
		&rem5h, &rem7d, &a.QualityStatus, &a.QualityScore,
		&lastQC, &lastOnline, &a.BanReason, &a.CreatedAt, &a.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if upstreamAccID.Valid {
		v := upstreamAccID.Int64
		a.UpstreamAccountID = &v
	}
	if sellerEmail.Valid {
		a.SellerEmail = sellerEmail.String
	}
	if sellerUsername.Valid {
		a.SellerUsername = sellerUsername.String
	}
	if len(modelsRaw) > 0 {
		_ = json.Unmarshal(modelsRaw, &a.SupportedModels)
	}
	if a.SupportedModels == nil {
		a.SupportedModels = []string{}
	}
	if rem5h.Valid {
		v := rem5h.Float64
		a.Last5hRemainingPct = &v
	}
	if rem7d.Valid {
		v := rem7d.Float64
		a.Last7dRemainingPct = &v
	}
	if lastQC.Valid {
		t := lastQC.Time
		a.LastQualityCheckAt = &t
	}
	if lastOnline.Valid {
		t := lastOnline.Time
		a.LastOnlineAt = &t
	}
	// 如果已经跨自然日，展示时将日已用按 0 呈现（真正落账时也会在 DB 事务重置）
	if !sameUTCDate(a.DailyQuotaResetAt, time.Now().UTC()) {
		a.DailyQuotaUsed = 0
	}
	return &a, nil
}

func sameUTCDate(a, b time.Time) bool {
	ay, am, ad := a.UTC().Date()
	by, bm, bd := b.UTC().Date()
	return ay == by && am == bm && ad == bd
}

const rentalAccountSelectCols = `
	ra.id, ra.seller_user_id, ra.upstream_account_id, u.email, u.username,
	ra.device_id, ra.local_account_id, ra.account_label, ra.platform, ra.plan_type,
	ra.supported_models, ra.status,
	ra.total_quota_cap::double precision, ra.total_quota_used::double precision,
	ra.daily_quota_cap::double precision, ra.daily_quota_used::double precision, ra.daily_quota_reset_at,
	ra.reserve_5h_pct, ra.reserve_7d_pct, ra.max_concurrency,
	ra.last_5h_remaining_pct, ra.last_7d_remaining_pct, ra.quality_status, ra.quality_score,
	ra.last_quality_check_at, ra.last_online_at, ra.ban_reason, ra.created_at, ra.updated_at
`

func (r *tokenRentalRepository) GetRentalAccountByID(ctx context.Context, id int64) (*service.RentalAccount, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT `+rentalAccountSelectCols+`
		FROM rental_accounts ra
		LEFT JOIN users u ON u.id = ra.seller_user_id
		WHERE ra.id = $1
	`, id)
	acc, err := scanRentalAccount(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return acc, err
}

func (r *tokenRentalRepository) GetRentalAccountByLocalKey(ctx context.Context, sellerUserID int64, deviceID, localAccountID string) (*service.RentalAccount, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT `+rentalAccountSelectCols+`
		FROM rental_accounts ra
		LEFT JOIN users u ON u.id = ra.seller_user_id
		WHERE ra.seller_user_id = $1 AND ra.device_id = $2 AND ra.local_account_id = $3
	`, sellerUserID, deviceID, localAccountID)
	acc, err := scanRentalAccount(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return acc, err
}

func (r *tokenRentalRepository) ListSellerRentalAccounts(ctx context.Context, sellerUserID int64) ([]service.RentalAccount, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT `+rentalAccountSelectCols+`
		FROM rental_accounts ra
		LEFT JOIN users u ON u.id = ra.seller_user_id
		WHERE ra.seller_user_id = $1 AND ra.status <> 'archived'
		ORDER BY ra.id ASC
	`, sellerUserID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]service.RentalAccount, 0)
	for rows.Next() {
		a, scanErr := scanRentalAccount(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (r *tokenRentalRepository) CountSellerRentalAccounts(ctx context.Context, sellerUserID int64) (int, error) {
	var cnt int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM rental_accounts WHERE seller_user_id = $1 AND status <> 'archived'`, sellerUserID).Scan(&cnt)
	return cnt, err
}

func (r *tokenRentalRepository) ListAllRentalAccounts(ctx context.Context, statusFilter, search string, limit, offset int) ([]service.RentalAccount, int64, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	where := make([]string, 0, 2)
	args := make([]any, 0, 4)
	argIdx := 1
	if s := strings.TrimSpace(statusFilter); s != "" && s != "all" {
		where = append(where, fmt.Sprintf("ra.status = $%d", argIdx))
		args = append(args, s)
		argIdx++
	} else {
		where = append(where, "ra.status <> 'archived'")
	}
	if q := strings.TrimSpace(search); q != "" {
		like := "%" + q + "%"
		where = append(where, fmt.Sprintf("(u.email ILIKE $%d OR u.username ILIKE $%d OR ra.account_label ILIKE $%d OR ra.device_id ILIKE $%d)", argIdx, argIdx, argIdx, argIdx))
		args = append(args, like)
		argIdx++
	}
	whereClause := ""
	if len(where) > 0 {
		whereClause = "WHERE " + strings.Join(where, " AND ")
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM rental_accounts ra LEFT JOIN users u ON u.id = ra.seller_user_id `+whereClause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	listArgs := append(args, limit, offset)
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM rental_accounts ra
		LEFT JOIN users u ON u.id = ra.seller_user_id
		%s
		ORDER BY ra.updated_at DESC, ra.id DESC
		LIMIT $%d OFFSET $%d
	`, rentalAccountSelectCols, whereClause, argIdx, argIdx+1), listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]service.RentalAccount, 0)
	for rows.Next() {
		a, scanErr := scanRentalAccount(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		out = append(out, *a)
	}
	return out, total, rows.Err()
}

func (r *tokenRentalRepository) UpdateRentalAccountStatus(ctx context.Context, id int64, status, banReason string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE rental_accounts
		SET status = $2,
		    ban_reason = CASE WHEN $3 <> '' THEN $3 ELSE ban_reason END,
		    updated_at = NOW()
		WHERE id = $1
	`, id, status, strings.TrimSpace(banReason))
	return err
}

// DeleteSellerRentalAccount 卖方下架挂牌账号：
// 1. 严禁删除被风控封禁的账号（防规避风控留痕）；
// 2. 停用并软删除对应的 1:1 镜像上游账号（accounts）；
// 3. 若该账号存在历史收益账本，采用 archived 状态归档以保护不可篡改流水（防止 ON DELETE CASCADE 误删账本），无流水时才物理删除。
func (r *tokenRentalRepository) DeleteSellerRentalAccount(ctx context.Context, sellerUserID, accountID int64) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var ownerID int64
	var status string
	var upstreamAccID sql.NullInt64
	err = tx.QueryRowContext(ctx, `
		SELECT seller_user_id, status, upstream_account_id
		FROM rental_accounts
		WHERE id = $1
		FOR UPDATE
	`, accountID).Scan(&ownerID, &status, &upstreamAccID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, errors.New("挂牌账号不存在")
	}
	if err != nil {
		return false, err
	}
	if ownerID != sellerUserID {
		return false, errors.New("forbidden")
	}
	if status == service.RentalAccountStatusBanned {
		return false, errors.New("该账号已被风控封禁，无法自行删除")
	}

	if upstreamAccID.Valid && upstreamAccID.Int64 > 0 {
		if _, err := tx.ExecContext(ctx, `
			UPDATE accounts
			SET status = 'inactive', schedulable = FALSE, deleted_at = NOW(), updated_at = NOW()
			WHERE id = $1
		`, upstreamAccID.Int64); err != nil {
			return false, err
		}
	}

	var ledgerCount int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM rental_earning_ledgers WHERE rental_account_id = $1`, accountID).Scan(&ledgerCount); err != nil {
		return false, err
	}

	archived := false
	if ledgerCount > 0 {
		archived = true
		if _, err := tx.ExecContext(ctx, `
			UPDATE rental_accounts
			SET status = 'archived', upstream_account_id = NULL, updated_at = NOW()
			WHERE id = $1
		`, accountID); err != nil {
			return false, err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `DELETE FROM rental_accounts WHERE id = $1`, accountID); err != nil {
			return false, err
		}
	}

	if err := tx.Commit(); err != nil {
		return false, err
	}
	return archived, nil
}

// TransferRentalBalanceToPaidTx 原子将卖方已解冻出租收益（users.rental_balance）划转至真实充值余额（users.balance），
// 同步写入 wallet_transactions 审计流水，保障账务可核验。
func (r *tokenRentalRepository) TransferRentalBalanceToPaidTx(ctx context.Context, userID int64, amount float64, operationID, notes string) (*service.RentalTransferResult, error) {
	if r == nil || r.db == nil || userID <= 0 {
		return nil, errors.New("invalid user")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var rentalBal float64
	var banned bool
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(rental_balance, 0)::double precision, COALESCE(rental_banned, FALSE)
		FROM users
		WHERE id = $1 AND deleted_at IS NULL
		FOR UPDATE
	`, userID).Scan(&rentalBal, &banned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, service.ErrUserNotFound
		}
		return nil, err
	}
	if banned {
		return nil, errors.New("当前账号的出租权限已被风控冻结，暂无法划转出租收益")
	}

	transferAmt := amount
	if transferAmt <= 0 {
		transferAmt = rentalBal
	}
	transferAmt = service.QuantizeUsageBillingAmount(transferAmt)
	if transferAmt < 0.01 {
		return nil, errors.New("可划转的已解冻收益不足（最低 $0.01）")
	}
	if transferAmt > rentalBal+1e-9 {
		return nil, fmt.Errorf("划转金额 $%.4f 超过当前已解冻可用收益 $%.4f", transferAmt, rentalBal)
	}
	if transferAmt > rentalBal {
		transferAmt = rentalBal
	}

	var rentalAfter float64
	if err := tx.QueryRowContext(ctx, `
		UPDATE users
		SET rental_balance = GREATEST(0, COALESCE(rental_balance, 0) - $1),
		    updated_at = NOW()
		WHERE id = $2
		RETURNING COALESCE(rental_balance, 0)::double precision
	`, transferAmt, userID).Scan(&rentalAfter); err != nil {
		return nil, err
	}

	afterWallet, err := applyWalletDelta(ctx, tx, userID, service.WalletBalance{Paid: transferAmt}, "rental_transfer", operationID, 0, &userID, notes)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &service.RentalTransferResult{
		TransferredAmount:  transferAmt,
		RentalBalanceAfter: service.QuantizeUsageBillingAmount(rentalAfter),
		PaidBalanceAfter:   service.QuantizeUsageBillingAmount(afterWallet.Paid),
	}, nil
}

func (r *tokenRentalRepository) PauseAllSellerAccounts(ctx context.Context, sellerUserID int64) (int64, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE rental_accounts
		SET status = 'paused', updated_at = NOW()
		WHERE seller_user_id = $1 AND status = 'active'
	`, sellerUserID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *tokenRentalRepository) UpdateRentalAccountWindowSnapshot(ctx context.Context, id int64, rem5h, rem7d *float64, models []string, planType string) error {
	var modelsJSON []byte
	if len(models) > 0 {
		modelsJSON, _ = json.Marshal(models)
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE rental_accounts
		SET last_5h_remaining_pct = COALESCE($2, last_5h_remaining_pct),
		    last_7d_remaining_pct = COALESCE($3, last_7d_remaining_pct),
		    supported_models = CASE WHEN $4 <> '' THEN $4::jsonb ELSE supported_models END,
		    plan_type = CASE WHEN $5 <> '' AND $5 <> 'unknown' THEN $5 ELSE plan_type END,
		    last_online_at = NOW(),
		    updated_at = NOW()
		WHERE id = $1
	`, id, rem5h, rem7d, string(modelsJSON), strings.TrimSpace(planType))
	return err
}

func (r *tokenRentalRepository) UpdateRentalAccountQuality(ctx context.Context, id int64, qualityStatus string, score int, checkedAt time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE rental_accounts
		SET quality_status = $2,
		    quality_score = $3,
		    last_quality_check_at = $4,
		    status = CASE
		        WHEN status = 'banned' THEN 'banned'
		        WHEN $2 = 'failed' THEN 'quality_failed'
		        ELSE status
		    END,
		    updated_at = NOW()
		WHERE id = $1
	`, id, qualityStatus, score, checkedAt.UTC())
	return err
}

// RecordFrozenEarningTx 原子记录单笔出租收益流水（按 dispatch_id 严格幂等）、累加卖方冻结收益并扣减账号出租额度。
func (r *tokenRentalRepository) RecordFrozenEarningTx(ctx context.Context, ledger *service.RentalEarningLedger) (bool, error) {
	if ledger == nil || strings.TrimSpace(ledger.DispatchID) == "" {
		return false, errors.New("dispatch_id is required")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var insertedID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO rental_earning_ledgers (
			dispatch_id, usage_log_id, seller_user_id, buyer_user_id, rental_account_id, model,
			server_input_tokens, server_output_tokens, claimed_input_tokens, claimed_output_tokens,
			buyer_paid_amount, platform_fee_rate, platform_fee_amount, seller_net_amount,
			status, unlock_at, created_at
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10,
			$11, $12, $13, $14,
			'frozen', $15, NOW()
		)
		ON CONFLICT (dispatch_id) DO NOTHING
		RETURNING id
	`,
		ledger.DispatchID, ledger.UsageLogID, ledger.SellerUserID, ledger.BuyerUserID, ledger.RentalAccountID, ledger.Model,
		ledger.ServerInputTokens, ledger.ServerOutputTokens, ledger.ClaimedInputTokens, ledger.ClaimedOutputTokens,
		ledger.BuyerPaidAmount, ledger.PlatformFeeRate, ledger.PlatformFeeAmount, ledger.SellerNetAmount,
		ledger.UnlockAt.UTC(),
	).Scan(&insertedID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil // 幂等去重
	}
	if err != nil {
		return false, err
	}
	ledger.ID = insertedID

	if ledger.SellerNetAmount > 0 {
		if _, err := tx.ExecContext(ctx, `
			UPDATE users
			SET rental_frozen_balance = COALESCE(rental_frozen_balance, 0) + $1,
			    updated_at = NOW()
			WHERE id = $2
		`, ledger.SellerNetAmount, ledger.SellerUserID); err != nil {
			return false, err
		}
	}

	if ledger.BuyerPaidAmount > 0 && ledger.RentalAccountID > 0 {
		if _, err := tx.ExecContext(ctx, `
			UPDATE rental_accounts
			SET total_quota_used = total_quota_used + $1,
			    daily_quota_used = CASE
			        WHEN (daily_quota_reset_at AT TIME ZONE 'UTC')::date = (NOW() AT TIME ZONE 'UTC')::date
			            THEN daily_quota_used + $1
			        ELSE $1
			    END,
			    daily_quota_reset_at = CASE
			        WHEN (daily_quota_reset_at AT TIME ZONE 'UTC')::date = (NOW() AT TIME ZONE 'UTC')::date
			            THEN daily_quota_reset_at
			        ELSE NOW()
			    END,
			    status = CASE
			        WHEN status = 'active' AND total_quota_cap > 0 AND (total_quota_used + $1) >= total_quota_cap
			            THEN 'quota_reached'
			        ELSE status
			    END,
			    updated_at = NOW()
			WHERE id = $2
		`, ledger.BuyerPaidAmount, ledger.RentalAccountID); err != nil {
			return false, err
		}
	}

	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// SettleDueFrozenEarnings 批量将到期（1~2天冻结期满）且卖方未被风控禁用的冻结收益原子解冻至 users.rental_balance。
func (r *tokenRentalRepository) SettleDueFrozenEarnings(ctx context.Context, now time.Time, batchLimit int) (int, float64, error) {
	if batchLimit <= 0 || batchLimit > 500 {
		batchLimit = 200
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, `
		SELECT l.id, l.seller_user_id, l.seller_net_amount::double precision
		FROM rental_earning_ledgers l
		JOIN users u ON u.id = l.seller_user_id
		WHERE l.status = 'frozen'
		  AND l.unlock_at <= $1
		  AND COALESCE(u.rental_banned, FALSE) = FALSE
		ORDER BY l.unlock_at ASC, l.id ASC
		LIMIT $2
		FOR UPDATE OF l SKIP LOCKED
	`, now.UTC(), batchLimit)
	if err != nil {
		return 0, 0, err
	}
	type dueRow struct {
		id     int64
		userID int64
		amount float64
	}
	var due []dueRow
	for rows.Next() {
		var d dueRow
		if scanErr := rows.Scan(&d.id, &d.userID, &d.amount); scanErr != nil {
			_ = rows.Close()
			return 0, 0, scanErr
		}
		due = append(due, d)
	}
	if err := rows.Close(); err != nil {
		return 0, 0, err
	}
	if len(due) == 0 {
		return 0, 0, nil
	}

	totalAmount := 0.0
	perUser := make(map[int64]float64)
	for _, d := range due {
		if _, err := tx.ExecContext(ctx, `
			UPDATE rental_earning_ledgers
			SET status = 'settled', settled_at = $2
			WHERE id = $1 AND status = 'frozen'
		`, d.id, now.UTC()); err != nil {
			return 0, 0, err
		}
		perUser[d.userID] += d.amount
		totalAmount += d.amount
	}

	for uid, amt := range perUser {
		if amt <= 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE users
			SET rental_frozen_balance = GREATEST(0, COALESCE(rental_frozen_balance, 0) - $1),
			    rental_balance        = COALESCE(rental_balance, 0) + $1,
			    updated_at            = NOW()
			WHERE id = $2
		`, amt, uid); err != nil {
			return 0, 0, err
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return len(due), service.QuantizeUsageBillingAmount(totalAmount), nil
}

// ForfeitFrozenLedger 管理员或风控系统罚没单笔仍处于冻结期的异常收益。
func (r *tokenRentalRepository) ForfeitFrozenLedger(ctx context.Context, ledgerID int64, reason string) (*service.RentalEarningLedger, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var l service.RentalEarningLedger
	err = tx.QueryRowContext(ctx, `
		SELECT id, dispatch_id, seller_user_id, buyer_user_id, rental_account_id, model,
		       buyer_paid_amount::double precision, platform_fee_rate::double precision,
		       platform_fee_amount::double precision, seller_net_amount::double precision,
		       status, unlock_at, created_at
		FROM rental_earning_ledgers
		WHERE id = $1
		FOR UPDATE
	`, ledgerID).Scan(
		&l.ID, &l.DispatchID, &l.SellerUserID, &l.BuyerUserID, &l.RentalAccountID, &l.Model,
		&l.BuyerPaidAmount, &l.PlatformFeeRate, &l.PlatformFeeAmount, &l.SellerNetAmount,
		&l.Status, &l.UnlockAt, &l.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("rental ledger not found")
	}
	if err != nil {
		return nil, err
	}
	if l.Status != service.RentalLedgerStatusFrozen {
		return nil, fmt.Errorf("ledger status is %q, only frozen ledgers can be forfeited", l.Status)
	}

	cleanReason := strings.TrimSpace(reason)
	if cleanReason == "" {
		cleanReason = "风控判定异常，冻结收益已罚没"
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE rental_earning_ledgers
		SET status = 'forfeited', forfeit_reason = $2
		WHERE id = $1
	`, ledgerID, cleanReason); err != nil {
		return nil, err
	}

	if l.SellerNetAmount > 0 {
		if _, err := tx.ExecContext(ctx, `
			UPDATE users
			SET rental_frozen_balance = GREATEST(0, COALESCE(rental_frozen_balance, 0) - $1),
			    updated_at = NOW()
			WHERE id = $2
		`, l.SellerNetAmount, l.SellerUserID); err != nil {
			return nil, err
		}
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO rental_risk_events (seller_user_id, buyer_user_id, rental_account_id, dispatch_id, event_type, severity, detail)
		VALUES ($1, $2, $3, $4, 'manual_forfeit', 'critical', $5)
	`, l.SellerUserID, l.BuyerUserID, l.RentalAccountID, l.DispatchID, cleanReason); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	l.Status = service.RentalLedgerStatusForfeited
	l.ForfeitReason = cleanReason
	return &l, nil
}

func (r *tokenRentalRepository) SetUserRentalBanned(ctx context.Context, userID int64, banned bool, reason string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE users SET rental_banned = $2, updated_at = NOW() WHERE id = $1`, userID, banned); err != nil {
		return err
	}
	if banned {
		if _, err := tx.ExecContext(ctx, `UPDATE rental_accounts SET status = 'banned', ban_reason = $2, updated_at = NOW() WHERE seller_user_id = $1`, userID, strings.TrimSpace(reason)); err != nil {
			return err
		}
		_, _ = tx.ExecContext(ctx, `INSERT INTO rental_risk_events (seller_user_id, event_type, severity, detail) VALUES ($1, 'manual_ban', 'critical', $2)`, userID, strings.TrimSpace(reason))
	}
	return tx.Commit()
}

func (r *tokenRentalRepository) SetUserRentalBuyerBanned(ctx context.Context, userID int64, banned bool, reason string) error {
	if r == nil || r.db == nil || userID <= 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if banned {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET rental_buyer_banned = TRUE, updated_at = NOW() WHERE id = $1`, userID); err != nil {
			return err
		}
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO rental_risk_events (buyer_user_id, event_type, severity, detail)
			VALUES ($1, 'buyer_cyber_manual_ban', 'critical', $2)
		`, userID, strings.TrimSpace(reason))
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET rental_buyer_banned = FALSE, rental_cyber_hits = 0, updated_at = NOW() WHERE id = $1`, userID); err != nil {
			return err
		}
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO rental_risk_events (buyer_user_id, event_type, severity, detail)
			VALUES ($1, 'buyer_cyber_unbanned', 'info', $2)
		`, userID, strings.TrimSpace(reason))
	}
	return tx.Commit()
}

// CheckBuyerCyberEligibility 仅检查该买方在社区出租分组（token_rental）的 Cyber 禁买标记。
// 严格隔离作用域：不关联全站官方分组的 content_moderation_logs，也不影响用户使用官方主力分组。
func (r *tokenRentalRepository) CheckBuyerCyberEligibility(ctx context.Context, buyerUserID int64, _ int) (bool, string, error) {
	if r == nil || r.db == nil || buyerUserID <= 0 {
		return false, "", nil
	}
	var banned bool
	var hits int
	if err := r.db.QueryRowContext(ctx, `
		SELECT COALESCE(rental_buyer_banned, FALSE), COALESCE(rental_cyber_hits, 0)
		FROM users
		WHERE id = $1
	`, buyerUserID).Scan(&banned, &hits); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, "", err
	}
	if banned {
		return true, fmt.Sprintf("您的账号因在社区算力出租分组触发破限/Cyber 安全风控（累计 %d 次）已被禁止使用社区出租分组；您的官方主力分组不受任何影响，请切换官方分组或联系管理员解封。", hits), nil
	}
	return false, "", nil
}

// RecordBuyerCyberViolation 原子累加买方社区 Cyber 违规计数，达阈值（默认 1 次）立即自动封禁该买方使用社区出租池。
func (r *tokenRentalRepository) RecordBuyerCyberViolation(ctx context.Context, buyerUserID, sellerUserID, rentalAccountID int64, dispatchID, detail string, autoBanThreshold int) (int, bool, error) {
	if r == nil || r.db == nil || buyerUserID <= 0 {
		return 0, false, nil
	}
	if autoBanThreshold < 1 {
		autoBanThreshold = 1
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback() }()

	var totalHits int
	var autoBanned bool
	if err := tx.QueryRowContext(ctx, `
		UPDATE users
		SET rental_cyber_hits = COALESCE(rental_cyber_hits, 0) + 1,
		    rental_buyer_banned = CASE
		        WHEN COALESCE(rental_cyber_hits, 0) + 1 >= $2 THEN TRUE
		        ELSE COALESCE(rental_buyer_banned, FALSE)
		    END,
		    updated_at = NOW()
		WHERE id = $1
		RETURNING rental_cyber_hits, rental_buyer_banned
	`, buyerUserID, autoBanThreshold).Scan(&totalHits, &autoBanned); err != nil {
		return 0, false, err
	}

	evType := "buyer_cyber_hit"
	if autoBanned {
		evType = "buyer_cyber_auto_banned"
	}
	var sellerPtr, accPtr any
	if sellerUserID > 0 {
		sellerPtr = sellerUserID
	}
	if rentalAccountID > 0 {
		accPtr = rentalAccountID
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO rental_risk_events (seller_user_id, buyer_user_id, rental_account_id, dispatch_id, event_type, severity, detail)
		VALUES ($1, $2, $3, $4, $5, 'critical', $6)
	`, sellerPtr, buyerUserID, accPtr, dispatchID, evType, detail); err != nil {
		return 0, false, err
	}
	if err := tx.Commit(); err != nil {
		return 0, false, err
	}
	return totalHits, autoBanned, nil
}

// ChargeBuyerPaidBalanceForImageAudit 原子预扣买方真实充值余额（users.balance）作为视觉安全预审费。
// 绝不动用福利余额；若真实充值余额不足直接拒绝，防止零成本刷视觉审核 API。
func (r *tokenRentalRepository) ChargeBuyerPaidBalanceForImageAudit(ctx context.Context, buyerUserID int64, amount float64, operationID, notes string) (float64, error) {
	if r == nil || r.db == nil || buyerUserID <= 0 || amount <= 0 {
		return 0, nil
	}
	amount = service.QuantizeUsageBillingAmount(amount)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	before, err := lockWallet(ctx, tx, buyerUserID)
	if err != nil {
		return 0, err
	}
	if before.Paid < amount {
		return before.Paid, service.ErrInsufficientBalanceForImageAudit
	}
	after, err := applyWalletDelta(ctx, tx, buyerUserID, service.WalletBalance{Paid: -amount}, "usage", operationID, 0, nil, notes)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return after.Paid, nil
}

func (r *tokenRentalRepository) GetUserRentalSummary(ctx context.Context, userID int64) (*service.UserRentalBalanceSummary, float64, float64, int64, int64, *time.Time, error) {
	var bal service.UserRentalBalanceSummary
	if err := r.db.QueryRowContext(ctx, `
		SELECT COALESCE(rental_balance, 0)::double precision,
		       COALESCE(rental_frozen_balance, 0)::double precision,
		       COALESCE(rental_banned, FALSE)
		FROM users
		WHERE id = $1
	`, userID).Scan(&bal.RentalBalance, &bal.RentalFrozenBalance, &bal.RentalBanned); err != nil {
		return nil, 0, 0, 0, 0, nil, err
	}

	var todayEarned, totalEarned float64
	var todayReqs, totalReqs int64
	var nextUnlock sql.NullTime
	if err := r.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(seller_net_amount) FILTER (WHERE status <> 'forfeited' AND created_at >= date_trunc('day', NOW() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'), 0)::double precision,
			COALESCE(SUM(seller_net_amount) FILTER (WHERE status <> 'forfeited'), 0)::double precision,
			COUNT(*) FILTER (WHERE status <> 'forfeited' AND created_at >= date_trunc('day', NOW() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'),
			COUNT(*) FILTER (WHERE status <> 'forfeited'),
			MIN(unlock_at) FILTER (WHERE status = 'frozen')
		FROM rental_earning_ledgers
		WHERE seller_user_id = $1
	`, userID).Scan(&todayEarned, &totalEarned, &todayReqs, &totalReqs, &nextUnlock); err != nil {
		return &bal, 0, 0, 0, 0, nil, err
	}
	var nextPtr *time.Time
	if nextUnlock.Valid {
		t := nextUnlock.Time
		nextPtr = &t
	}
	return &bal, todayEarned, totalEarned, todayReqs, totalReqs, nextPtr, nil
}

func scanRentalLedger(scanner interface{ Scan(dest ...any) error }) (*service.RentalEarningLedger, error) {
	var l service.RentalEarningLedger
	var usageLogID, upstreamAccID sql.NullInt64
	var sellerEmail, accLabel sql.NullString
	var settledAt sql.NullTime
	err := scanner.Scan(
		&l.ID, &l.DispatchID, &usageLogID,
		&l.SellerUserID, &sellerEmail, &l.BuyerUserID, &l.RentalAccountID, &upstreamAccID, &accLabel, &l.Model,
		&l.ServerInputTokens, &l.ServerOutputTokens, &l.ClaimedInputTokens, &l.ClaimedOutputTokens,
		&l.BuyerPaidAmount, &l.PlatformFeeRate, &l.PlatformFeeAmount, &l.SellerNetAmount,
		&l.Status, &l.UnlockAt, &settledAt, &l.ForfeitReason, &l.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	if usageLogID.Valid {
		v := usageLogID.Int64
		l.UsageLogID = &v
	}
	if upstreamAccID.Valid {
		v := upstreamAccID.Int64
		l.UpstreamAccountID = &v
	}
	if sellerEmail.Valid {
		l.SellerEmail = sellerEmail.String
	}
	if accLabel.Valid {
		l.AccountLabel = accLabel.String
	}
	if settledAt.Valid {
		t := settledAt.Time
		l.SettledAt = &t
	}
	return &l, nil
}

const rentalLedgerSelectCols = `
	l.id, l.dispatch_id, l.usage_log_id,
	l.seller_user_id, u.email, l.buyer_user_id, l.rental_account_id, ra.upstream_account_id, ra.account_label, l.model,
	l.server_input_tokens, l.server_output_tokens, l.claimed_input_tokens, l.claimed_output_tokens,
	l.buyer_paid_amount::double precision, l.platform_fee_rate::double precision,
	l.platform_fee_amount::double precision, l.seller_net_amount::double precision,
	l.status, l.unlock_at, l.settled_at, l.forfeit_reason, l.created_at
`

func (r *tokenRentalRepository) ListLedgersBySeller(ctx context.Context, sellerUserID int64, rentalAccountID *int64, status string, limit, offset int) ([]service.RentalEarningLedger, int64, error) {
	return r.ListAdminLedgers(ctx, &sellerUserID, rentalAccountID, status, limit, offset)
}

func (r *tokenRentalRepository) ListLedgersByBuyer(ctx context.Context, buyerUserID int64, rentalAccountID *int64, limit, offset int) ([]service.RentalEarningLedger, int64, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	where := []string{"l.buyer_user_id = $1"}
	args := []any{buyerUserID}
	idx := 2
	if rentalAccountID != nil && *rentalAccountID > 0 {
		where = append(where, fmt.Sprintf("l.rental_account_id = $%d", idx))
		args = append(args, *rentalAccountID)
		idx++
	}
	whereSQL := "WHERE " + strings.Join(where, " AND ")

	var total int64
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM rental_earning_ledgers l `+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM rental_earning_ledgers l
		LEFT JOIN users u ON u.id = l.seller_user_id
		LEFT JOIN rental_accounts ra ON ra.id = l.rental_account_id
		%s
		ORDER BY l.created_at DESC, l.id DESC
		LIMIT $%d OFFSET $%d
	`, rentalLedgerSelectCols, whereSQL, idx, idx+1), append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]service.RentalEarningLedger, 0)
	for rows.Next() {
		l, scanErr := scanRentalLedger(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		out = append(out, *l)
	}
	return out, total, rows.Err()
}

func (r *tokenRentalRepository) ListAdminLedgers(ctx context.Context, sellerUserID *int64, rentalAccountID *int64, status string, limit, offset int) ([]service.RentalEarningLedger, int64, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	where := make([]string, 0, 3)
	args := make([]any, 0, 5)
	idx := 1
	if sellerUserID != nil && *sellerUserID > 0 {
		where = append(where, fmt.Sprintf("l.seller_user_id = $%d", idx))
		args = append(args, *sellerUserID)
		idx++
	}
	if rentalAccountID != nil && *rentalAccountID > 0 {
		where = append(where, fmt.Sprintf("l.rental_account_id = $%d", idx))
		args = append(args, *rentalAccountID)
		idx++
	}
	if s := strings.TrimSpace(status); s != "" && s != "all" {
		where = append(where, fmt.Sprintf("l.status = $%d", idx))
		args = append(args, s)
		idx++
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "WHERE " + strings.Join(where, " AND ")
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM rental_earning_ledgers l `+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s
		FROM rental_earning_ledgers l
		LEFT JOIN users u ON u.id = l.seller_user_id
		LEFT JOIN rental_accounts ra ON ra.id = l.rental_account_id
		%s
		ORDER BY l.created_at DESC, l.id DESC
		LIMIT $%d OFFSET $%d
	`, rentalLedgerSelectCols, whereSQL, idx, idx+1), append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]service.RentalEarningLedger, 0)
	for rows.Next() {
		l, scanErr := scanRentalLedger(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		out = append(out, *l)
	}
	return out, total, rows.Err()
}

func (r *tokenRentalRepository) RecordQualityProbe(ctx context.Context, probe *service.RentalQualityProbe) error {
	if probe == nil {
		return nil
	}
	return r.db.QueryRowContext(ctx, `
		INSERT INTO rental_quality_probes (rental_account_id, probe_type, model, verdict, score, reason_code, ttft_ms, latency_ms, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW())
		RETURNING id, created_at
	`, probe.RentalAccountID, probe.ProbeType, probe.Model, probe.Verdict, probe.Score, probe.ReasonCode, probe.TTFTMS, probe.LatencyMS).
		Scan(&probe.ID, &probe.CreatedAt)
}

func (r *tokenRentalRepository) ListQualityProbes(ctx context.Context, accountID int64, limit int) ([]service.RentalQualityProbe, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, rental_account_id, probe_type, model, verdict, score, reason_code, ttft_ms, latency_ms, created_at
		FROM rental_quality_probes
		WHERE rental_account_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2
	`, accountID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]service.RentalQualityProbe, 0)
	for rows.Next() {
		var p service.RentalQualityProbe
		if scanErr := rows.Scan(&p.ID, &p.RentalAccountID, &p.ProbeType, &p.Model, &p.Verdict, &p.Score, &p.ReasonCode, &p.TTFTMS, &p.LatencyMS, &p.CreatedAt); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *tokenRentalRepository) RecordRiskEvent(ctx context.Context, ev *service.RentalRiskEvent) error {
	if ev == nil {
		return nil
	}
	return r.db.QueryRowContext(ctx, `
		INSERT INTO rental_risk_events (seller_user_id, buyer_user_id, rental_account_id, dispatch_id, event_type, severity, detail, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
		RETURNING id, created_at
	`, ev.SellerUserID, ev.BuyerUserID, ev.RentalAccountID, ev.DispatchID, ev.EventType, ev.Severity, ev.Detail).
		Scan(&ev.ID, &ev.CreatedAt)
}

func (r *tokenRentalRepository) ListRiskEvents(ctx context.Context, limit int) ([]service.RentalRiskEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, seller_user_id, buyer_user_id, rental_account_id, dispatch_id, event_type, severity, detail, created_at
		FROM rental_risk_events
		ORDER BY created_at DESC, id DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]service.RentalRiskEvent, 0)
	for rows.Next() {
		var e service.RentalRiskEvent
		var sID, bID, aID sql.NullInt64
		if scanErr := rows.Scan(&e.ID, &sID, &bID, &aID, &e.DispatchID, &e.EventType, &e.Severity, &e.Detail, &e.CreatedAt); scanErr != nil {
			return nil, scanErr
		}
		if sID.Valid {
			v := sID.Int64
			e.SellerUserID = &v
		}
		if bID.Valid {
			v := bID.Int64
			e.BuyerUserID = &v
		}
		if aID.Valid {
			v := aID.Int64
			e.RentalAccountID = &v
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r *tokenRentalRepository) GetAdminAggregateStats(ctx context.Context) (todayBuyer, todayFee, todaySeller float64, todayReqs int64, totalFrozen, totalAvail, totalFeeAll float64, totalAccounts int, err error) {
	err = r.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(buyer_paid_amount) FILTER (WHERE status <> 'forfeited' AND created_at >= date_trunc('day', NOW() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'), 0)::double precision,
			COALESCE(SUM(platform_fee_amount) FILTER (WHERE status <> 'forfeited' AND created_at >= date_trunc('day', NOW() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'), 0)::double precision,
			COALESCE(SUM(seller_net_amount) FILTER (WHERE status <> 'forfeited' AND created_at >= date_trunc('day', NOW() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'), 0)::double precision,
			COUNT(*) FILTER (WHERE status <> 'forfeited' AND created_at >= date_trunc('day', NOW() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'),
			COALESCE(SUM(platform_fee_amount) FILTER (WHERE status <> 'forfeited'), 0)::double precision
		FROM rental_earning_ledgers
	`).Scan(&todayBuyer, &todayFee, &todaySeller, &todayReqs, &totalFeeAll)
	if err != nil {
		return
	}
	err = r.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(rental_frozen_balance), 0)::double precision,
			COALESCE(SUM(rental_balance), 0)::double precision
		FROM users
		WHERE deleted_at IS NULL
	`).Scan(&totalFrozen, &totalAvail)
	if err != nil {
		return
	}
	err = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM rental_accounts`).Scan(&totalAccounts)
	return
}

func (r *tokenRentalRepository) ListRentalGroups(ctx context.Context) ([]service.RentalMarketGroupInfo, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, COALESCE(description, ''), platform, rate_multiplier::double precision
		FROM groups
		WHERE group_role = $1 AND status = 'active' AND deleted_at IS NULL
		ORDER BY id ASC
	`, service.GroupRoleTokenRental)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]service.RentalMarketGroupInfo, 0)
	for rows.Next() {
		var g service.RentalMarketGroupInfo
		if scanErr := rows.Scan(&g.ID, &g.Name, &g.Description, &g.Platform, &g.RateMultiplier); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (r *tokenRentalRepository) FindVirtualPoolAccountID(ctx context.Context) (*int64, error) {
	var id int64
	err := r.db.QueryRowContext(ctx, `
		SELECT id FROM accounts
		WHERE type IN ($1, $2) AND deleted_at IS NULL
		ORDER BY id ASC LIMIT 1
	`, service.AccountTypeAgentRentalNode, service.AccountTypeAgentRentalPool).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &id, nil
}

func ensureDefaultRentalGroupTx(ctx context.Context, tx *sql.Tx, defaultRate float64) (groupID int64, groupName string, rate float64, created bool, err error) {
	if defaultRate <= 0 {
		defaultRate = service.DefaultTokenRentalDefaultGroupRate
	}
	groupName = "社区算力出租池"
	rate = defaultRate
	err = tx.QueryRowContext(ctx, `
		SELECT id, name, rate_multiplier::double precision
		FROM groups
		WHERE group_role = $1 AND deleted_at IS NULL
		ORDER BY id ASC LIMIT 1
	`, service.GroupRoleTokenRental).Scan(&groupID, &groupName, &rate)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `
			INSERT INTO groups (
				name, description, platform, group_role, rate_multiplier, is_exclusive, status, subscription_type, created_at, updated_at
			) VALUES (
				$1, $2, 'openai', $3, $4, FALSE, 'active', 'standard', NOW(), NOW()
			)
			RETURNING id
		`,
			groupName,
			"Loomex Agent 社区在线算力出租专用分组：仅限真实充值余额（严禁福利余额抵扣、不叠加 Agent 88 折）。每个卖家上架的自有账号会自动 1:1 同步为独立上游镜像账号，走卖家本机原生代理内存零落盘转发（凭证永不离机），管理员可按规则自由分入不同出租分组。",
			service.GroupRoleTokenRental,
			defaultRate,
		).Scan(&groupID)
		if err != nil {
			return 0, "", 0, false, fmt.Errorf("create rental group: %w", err)
		}
		return groupID, groupName, defaultRate, true, nil
	}
	return groupID, groupName, rate, false, err
}

// SyncMirroredUpstreamAccount 将卖方上架的单个 rental_account 1:1 同步到 accounts 表（type=agent_rental_node），
// 首次创建时自动绑入默认 token_rental 分组；后续仅同步在线可调度态与并发数，绝不覆盖管理员手动调整的分组或优先级。
func (r *tokenRentalRepository) SyncMirroredUpstreamAccount(ctx context.Context, acc *service.RentalAccount, schedulable bool, defaultGroupRate float64) (int64, error) {
	if r == nil || r.db == nil || acc == nil || acc.ID <= 0 {
		return 0, nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	accountStatus := "active"
	if acc.Status == service.RentalAccountStatusBanned || acc.Status == service.RentalAccountStatusPaused {
		accountStatus = "inactive"
		schedulable = false
	}
	concurrency := acc.MaxConcurrency
	if concurrency < 1 {
		concurrency = 1
	}

	extraMap := map[string]any{
		"rental_account_id": acc.ID,
		"seller_user_id":    acc.SellerUserID,
		"device_id":         acc.DeviceID,
		"local_account_id":  acc.LocalAccountID,
		"plan_type":         acc.PlanType,
		"rental_node":       true,
	}
	extraJSON, _ := json.Marshal(extraMap)

	sellerTag := strings.TrimSpace(acc.SellerUsername)
	if sellerTag == "" {
		sellerTag = strings.TrimSpace(acc.SellerEmail)
	}
	if sellerTag == "" {
		sellerTag = fmt.Sprintf("UID%d", acc.SellerUserID)
	}
	labelTag := strings.TrimSpace(acc.AccountLabel)
	if labelTag == "" {
		labelTag = acc.LocalAccountID
	}
	mirrorName := fmt.Sprintf("[社区出租] %s · %s", sellerTag, labelTag)
	if len([]rune(mirrorName)) > 96 {
		mirrorName = string([]rune(mirrorName)[:96])
	}
	mirrorNotes := fmt.Sprintf(
		"卖家(UID:%d)在 Loomex Agent 上架的本地代理镜像账号（rental_account_id=%d）。凭证 100%% 留在卖家本机，绝不上传服务器；代码层强锁仅可挂入 token_rental 专用分组（仅充值余额、免88折）。管理员可自由调整其所属出租分组、优先级与限流规则。",
		acc.SellerUserID, acc.ID,
	)

	// 检查已有镜像账号是否仍存在（未软删除）
	var existingID int64
	if acc.UpstreamAccountID != nil && *acc.UpstreamAccountID > 0 {
		err = tx.QueryRowContext(ctx, `SELECT id FROM accounts WHERE id = $1 AND deleted_at IS NULL`, *acc.UpstreamAccountID).Scan(&existingID)
		if errors.Is(err, sql.ErrNoRows) {
			existingID = 0
		} else if err != nil {
			return 0, err
		}
	}

	if existingID > 0 {
		// 仅更新在线状态、并发与元数据，保留管理员手动设置的优先级和分组分配
		if _, err := tx.ExecContext(ctx, `
			UPDATE accounts
			SET status = $2,
			    schedulable = $3,
			    concurrency = $4,
			    extra = COALESCE(extra, '{}'::jsonb) || $5::jsonb,
			    updated_at = NOW()
			WHERE id = $1
		`, existingID, accountStatus, schedulable, concurrency, string(extraJSON)); err != nil {
			return 0, err
		}
		if err := tx.Commit(); err != nil {
			return 0, err
		}
		return existingID, nil
	}

	// 首次创建镜像账号并自动绑定到默认 token_rental 分组
	groupID, _, _, _, err := ensureDefaultRentalGroupTx(ctx, tx, defaultGroupRate)
	if err != nil {
		return 0, err
	}

	var newID int64
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO accounts (
			name, notes, platform, type, credentials, extra, concurrency, priority, status, schedulable, created_at, updated_at
		) VALUES (
			$1, $2, 'openai', $3, '{}'::jsonb, $4::jsonb, $5, 50, $6, $7, NOW(), NOW()
		)
		RETURNING id
	`, mirrorName, mirrorNotes, service.AccountTypeAgentRentalNode, string(extraJSON), concurrency, accountStatus, schedulable).Scan(&newID); err != nil {
		return 0, fmt.Errorf("create mirrored rental account: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO account_groups (account_id, group_id, priority, created_at)
		VALUES ($1, $2, 50, NOW())
		ON CONFLICT (account_id, group_id) DO NOTHING
	`, newID, groupID); err != nil {
		return 0, fmt.Errorf("bind mirrored rental account to default rental group: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE rental_accounts
		SET upstream_account_id = $2, updated_at = NOW()
		WHERE id = $1
	`, acc.ID, newID); err != nil {
		return 0, err
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	acc.UpstreamAccountID = &newID
	return newID, nil
}

// EnsureBootstrapPoolAndGroup 一键初始化默认 0.30x 出租专用分组，并将所有已挂牌卖家账号 1:1 同步为独立 agent_rental_node 上游镜像账号。
func (r *tokenRentalRepository) EnsureBootstrapPoolAndGroup(ctx context.Context, defaultRate float64) (*service.RentalBootstrapResult, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	groupID, groupName, rate, createdGroup, err := ensureDefaultRentalGroupTx(ctx, tx, defaultRate)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	// 将已存在的卖家挂牌账号全部 1:1 补齐同步为独立上游镜像账号
	allAccs, _, err := r.ListAllRentalAccounts(ctx, "all", "", 200, 0)
	if err != nil {
		return nil, err
	}
	synced := 0
	var firstAccID int64
	for i := range allAccs {
		a := allAccs[i]
		uid, syncErr := r.SyncMirroredUpstreamAccount(ctx, &a, false, rate)
		if syncErr == nil && uid > 0 {
			synced++
			if firstAccID == 0 {
				firstAccID = uid
			}
		}
	}

	return &service.RentalBootstrapResult{
		AccountID:       firstAccID,
		AccountName:     fmt.Sprintf("已同步 %d 个卖家 1:1 镜像账号", synced),
		GroupID:         groupID,
		GroupName:       groupName,
		RateMultiplier:  rate,
		CreatedAccount:  synced > 0,
		CreatedGroup:    createdGroup,
		SyncedNodeCount: synced,
	}, nil
}
