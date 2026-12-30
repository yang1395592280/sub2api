package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *checkinRepository) GetUserGameActivity(
	ctx context.Context,
	userID int64,
	dayStart, dayEnd, inviteSince time.Time,
) (service.CheckinGameActivity, error) {
	var act service.CheckinGameActivity
	if r == nil || r.db == nil {
		return act, nil
	}

	// 1. 今日是否通过 Loomex Agent 连接官方中转站完成有效对话请求
	if err := r.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*)
		 FROM usage_logs ul
		 LEFT JOIN api_keys ak ON ak.id = ul.api_key_id
		 WHERE ul.user_id = $1
		   AND ul.created_at >= $2 AND ul.created_at < $3
		   AND (ul.input_tokens + ul.output_tokens) > 0
		   AND (
		     LOWER(COALESCE(ul.user_agent, '')) LIKE '%loomex-agent%'
		     OR LOWER(COALESCE(ak.name, '')) LIKE 'loomex agent%'
		     OR LOWER(COALESCE(ak.name, '')) LIKE 'desktop agent%'
		   )`,
		userID, dayStart, dayEnd,
	).Scan(&act.AgentRequests); err != nil {
		return act, err
	}

	// 2. 今日真实充值余额扣款（仅统计 paid_delta < 0 的已结算消费）
	if err := r.db.QueryRowContext(
		ctx,
		`SELECT COALESCE(-SUM(paid_delta), 0)::double precision
		 FROM wallet_transactions
		 WHERE user_id = $1
		   AND event_type = 'usage'
		   AND paid_delta < 0
		   AND created_at >= $2 AND created_at < $3`,
		userID, dayStart, dayEnd,
	).Scan(&act.TodayPaidSpend); err != nil {
		return act, err
	}

	// 3. 近 7 天成功邀请好友激活 Loomex Agent 次数
	if err := r.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*)
		 FROM loomex_agent_invite_rewards
		 WHERE inviter_id = $1
		   AND status = 'granted'
		   AND created_at >= $2`,
		userID, inviteSince,
	).Scan(&act.RecentInvites); err != nil {
		return act, err
	}

	return act, nil
}

func (r *checkinRepository) ListAvailableCritCards(ctx context.Context, userID int64) ([]service.CheckinCritCard, error) {
	if r == nil || r.db == nil {
		return []service.CheckinCritCard{}, nil
	}
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT id, user_id, source, prob_boost::double precision, reward_multiplier::double precision,
		        status, expires_at, created_at, used_at
		 FROM checkin_crit_cards
		 WHERE user_id = $1
		   AND status = 'available'
		   AND expires_at > NOW()
		 ORDER BY expires_at ASC, id ASC
		 LIMIT 50`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cards := make([]service.CheckinCritCard, 0)
	for rows.Next() {
		var c service.CheckinCritCard
		var usedAt sql.NullTime
		if err := rows.Scan(
			&c.ID, &c.UserID, &c.Source, &c.ProbBoost, &c.RewardMultiplier,
			&c.Status, &c.ExpiresAt, &c.CreatedAt, &usedAt,
		); err != nil {
			return nil, err
		}
		if usedAt.Valid {
			t := usedAt.Time
			c.UsedAt = &t
		}
		cards = append(cards, c)
	}
	return cards, rows.Err()
}

func (r *checkinRepository) ListAvailableMakeupCards(ctx context.Context, userID int64) ([]service.CheckinMakeupCard, error) {
	if r == nil || r.db == nil {
		return []service.CheckinMakeupCard{}, nil
	}
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT id, user_id, source, status, COALESCE(used_checkin_date, ''), expires_at, created_at, used_at
		 FROM checkin_makeup_cards
		 WHERE user_id = $1
		   AND status = 'available'
		   AND expires_at > NOW()
		 ORDER BY expires_at ASC, id ASC
		 LIMIT 50`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cards := make([]service.CheckinMakeupCard, 0)
	for rows.Next() {
		var c service.CheckinMakeupCard
		var usedAt sql.NullTime
		if err := rows.Scan(
			&c.ID, &c.UserID, &c.Source, &c.Status, &c.UsedCheckinDate,
			&c.ExpiresAt, &c.CreatedAt, &usedAt,
		); err != nil {
			return nil, err
		}
		if usedAt.Valid {
			t := usedAt.Time
			c.UsedAt = &t
		}
		cards = append(cards, c)
	}
	return cards, rows.Err()
}

func (r *checkinRepository) ListUserCheckinDates(ctx context.Context, userID int64) ([]string, error) {
	if r == nil || r.db == nil {
		return []string{}, nil
	}
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT checkin_date
		 FROM checkin_records
		 WHERE user_id = $1
		 ORDER BY checkin_date DESC
		 LIMIT 366`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	dates := make([]string, 0)
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		dates = append(dates, d)
	}
	return dates, rows.Err()
}

func (r *checkinRepository) ListRecentCashCheckinBonusHistory(
	ctx context.Context,
	userID int64,
	upToDate string,
	limit int,
) ([]service.CheckinBonusHistoryItem, error) {
	if r == nil || r.db == nil {
		return []service.CheckinBonusHistoryItem{}, nil
	}
	if limit <= 0 {
		limit = 10
	}
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT checkin_date, COALESCE(bonus_status, 'none')
		 FROM checkin_records
		 WHERE user_id = $1
		   AND checkin_date <= $2
		   AND COALESCE(is_makeup, FALSE) = FALSE
		   AND GREATEST(base_reward_amount, reward_amount) > 0
		 ORDER BY checkin_date DESC
		 LIMIT $3`,
		userID, upToDate, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]service.CheckinBonusHistoryItem, 0, limit)
	for rows.Next() {
		var item service.CheckinBonusHistoryItem
		if err := rows.Scan(&item.CheckinDate, &item.BonusStatus); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *checkinRepository) CreateAndCreditGame(
	ctx context.Context,
	userID int64,
	checkinDate string,
	useCritCard bool,
	grantMakeupCard bool,
	makeupCardTTLDays int,
	buildRecord func(card *service.CheckinCritCard) (*service.CheckinRecord, error),
) (*service.CheckinRecord, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := lockWallet(ctx, tx, userID); err != nil {
		return nil, err
	}
	if err := checkCheckinAllowed(ctx, tx, userID); err != nil {
		return nil, err
	}

	var usedCard *service.CheckinCritCard
	if useCritCard {
		var c service.CheckinCritCard
		err := tx.QueryRowContext(
			ctx,
			`SELECT id, user_id, source, prob_boost::double precision, reward_multiplier::double precision,
			        status, expires_at, created_at
			 FROM checkin_crit_cards
			 WHERE user_id = $1
			   AND status = 'available'
			   AND expires_at > NOW()
			 ORDER BY expires_at ASC, id ASC
			 LIMIT 1
			 FOR UPDATE`,
			userID,
		).Scan(&c.ID, &c.UserID, &c.Source, &c.ProbBoost, &c.RewardMultiplier, &c.Status, &c.ExpiresAt, &c.CreatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, service.ErrCheckinNoCritCardAvailable
		}
		if err != nil {
			return nil, err
		}
		usedCard = &c
	}

	record, err := buildRecord(usedCard)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, errors.New("checkin record is required")
	}
	if record.BaseRewardAmount <= 0 {
		record.BaseRewardAmount = record.RewardAmount
	}
	if strings.TrimSpace(record.BonusStatus) == "" {
		record.BonusStatus = service.CheckinBonusStatusNone
	}
	if record.RewardAmount < 0 || record.RewardAmount > 10000 || math.IsNaN(record.RewardAmount) || math.IsInf(record.RewardAmount, 0) || record.BonusStatus != service.CheckinBonusStatusNone || record.BonusDeltaAmount != 0 {
		return nil, errors.New("invalid initial checkin reward")
	}
	record.RewardAmount = service.QuantizeUsageBillingAmount(record.RewardAmount)
	record.BaseRewardAmount = record.RewardAmount

	var critCardID any
	if usedCard != nil {
		critCardID = usedCard.ID
		record.CritCardID = &usedCard.ID
		res, err := tx.ExecContext(
			ctx,
			`UPDATE checkin_crit_cards
			 SET status = 'used', used_checkin_date = $1, used_at = NOW()
			 WHERE id = $2 AND status = 'available'`,
			checkinDate, usedCard.ID,
		)
		if err != nil {
			return nil, err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return nil, err
		}
		if affected != 1 {
			return nil, service.ErrCheckinNoCritCardAvailable
		}
	}

	var revealedArg any
	if len(record.RevealedCards) > 0 {
		raw, mErr := json.Marshal(record.RevealedCards)
		if mErr != nil {
			return nil, mErr
		}
		revealedArg = string(raw)
	}

	var createdAt time.Time
	err = tx.QueryRowContext(
		ctx,
		`INSERT INTO checkin_records (
			user_id, checkin_date, reward_amount, base_reward_amount, bonus_status, bonus_delta_amount, user_timezone,
			game_mode, win_probability, tasks_completed, game_outcome, selected_slot, crit_card_id, crit_multiplier,
			revealed_cards, is_makeup, streak_days, streak_double_applied
		)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15::jsonb, FALSE, $16, $17)
		 RETURNING id, created_at`,
		record.UserID,
		record.CheckinDate,
		record.RewardAmount,
		record.BaseRewardAmount,
		record.BonusStatus,
		record.BonusDeltaAmount,
		record.UserTimezone,
		record.GameMode,
		record.WinProbability,
		record.TasksCompleted,
		record.GameOutcome,
		record.SelectedSlot,
		critCardID,
		record.CritMultiplier,
		revealedArg,
		record.StreakDays,
		record.StreakDoubleApplied,
	).Scan(&record.ID, &createdAt)
	if err != nil {
		if isCheckinUniqueViolation(err) {
			return nil, service.ErrCheckinAlreadyToday
		}
		return nil, err
	}
	record.CreatedAt = createdAt

	if grantMakeupCard {
		ttl := makeupCardTTLDays
		if ttl <= 0 {
			ttl = 30
		}
		sourceRef := fmt.Sprintf("streak:%d:%s", userID, checkinDate)
		expiresAt := time.Now().AddDate(0, 0, ttl)
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO checkin_makeup_cards (user_id, source, source_ref, status, expires_at)
			 VALUES ($1, 'streak_milestone', $2, 'available', $3)
			 ON CONFLICT (source, source_ref) WHERE source_ref <> '' DO NOTHING`,
			userID, sourceRef, expiresAt,
		); err != nil {
			return nil, err
		}
	}

	if _, err := applyWalletDelta(ctx, tx, record.UserID, service.WalletBalance{Checkin: record.RewardAmount}, "checkin", record.CheckinDate, 0, nil, ""); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}
	return record, nil
}

func (r *checkinRepository) CountUserMakeupCheckinsInRange(
	ctx context.Context,
	userID int64,
	startDate, endDate string,
) (int, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	var count int
	err := r.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*)
		 FROM checkin_records
		 WHERE user_id = $1
		   AND is_makeup = TRUE
		   AND checkin_date >= $2
		   AND checkin_date <= $3`,
		userID, startDate, endDate,
	).Scan(&count)
	return count, err
}

func (r *checkinRepository) HasRecentStreakMilestone(
	ctx context.Context,
	userID int64,
	startDate, endDate string,
) (hasMakeupGrant bool, hasDoubleApplied bool, err error) {
	if r == nil || r.db == nil || startDate == "" || endDate == "" || startDate > endDate {
		return false, false, nil
	}
	// source_ref for streak_milestone is strictly formatted as "streak:<user_id>:<YYYY-MM-DD>".
	if err = r.db.QueryRowContext(
		ctx,
		`SELECT EXISTS (
			SELECT 1
			FROM checkin_makeup_cards
			WHERE user_id = $1
			  AND source = 'streak_milestone'
			  AND SPLIT_PART(source_ref, ':', 3) >= $2
			  AND SPLIT_PART(source_ref, ':', 3) <= $3
		)`,
		userID, startDate, endDate,
	).Scan(&hasMakeupGrant); err != nil {
		return false, false, err
	}
	if err = r.db.QueryRowContext(
		ctx,
		`SELECT EXISTS (
			SELECT 1
			FROM checkin_records
			WHERE user_id = $1
			  AND streak_double_applied = TRUE
			  AND checkin_date >= $2
			  AND checkin_date <= $3
		)`,
		userID, startDate, endDate,
	).Scan(&hasDoubleApplied); err != nil {
		return false, false, err
	}
	return hasMakeupGrant, hasDoubleApplied, nil
}

func (r *checkinRepository) CreateMakeupCheckin(
	ctx context.Context,
	userID int64,
	targetDate, userTZ, monthStart, monthEnd string,
	monthlyLimit int,
) (*service.CheckinRecord, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := lockWallet(ctx, tx, userID); err != nil {
		return nil, err
	}
	if err := checkCheckinAllowed(ctx, tx, userID); err != nil {
		return nil, err
	}

	// Enforce per-month makeup quota atomically under the user row lock.
	if monthlyLimit > 0 && monthStart != "" && monthEnd != "" {
		var monthlyUsed int
		if err := tx.QueryRowContext(
			ctx,
			`SELECT COUNT(*)
			 FROM checkin_records
			 WHERE user_id = $1
			   AND is_makeup = TRUE
			   AND checkin_date >= $2
			   AND checkin_date <= $3`,
			userID, monthStart, monthEnd,
		).Scan(&monthlyUsed); err != nil {
			return nil, err
		}
		if monthlyUsed >= monthlyLimit {
			return nil, service.ErrCheckinMakeupMonthlyLimitReached
		}
	}

	var cardID int64
	err = tx.QueryRowContext(
		ctx,
		`SELECT id
		 FROM checkin_makeup_cards
		 WHERE user_id = $1
		   AND status = 'available'
		   AND expires_at > NOW()
		 ORDER BY expires_at ASC, id ASC
		 LIMIT 1
		 FOR UPDATE`,
		userID,
	).Scan(&cardID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrCheckinNoMakeupCardAvailable
	}
	if err != nil {
		return nil, err
	}

	res, err := tx.ExecContext(
		ctx,
		`UPDATE checkin_makeup_cards
		 SET status = 'used', used_checkin_date = $1, used_at = NOW()
		 WHERE id = $2 AND status = 'available'`,
		targetDate, cardID,
	)
	if err != nil {
		return nil, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected != 1 {
		return nil, service.ErrCheckinNoMakeupCardAvailable
	}

	record := &service.CheckinRecord{
		UserID:           userID,
		CheckinDate:      targetDate,
		RewardAmount:     0,
		BaseRewardAmount: 0,
		BonusStatus:      service.CheckinBonusStatusNone,
		BonusDeltaAmount: 0,
		UserTimezone:     userTZ,
		GameMode:         service.CheckinGameModeMakeup,
		WinProbability:   0,
		GameOutcome:      service.CheckinGameOutcomeMakeup,
		CritMultiplier:   1.0,
		IsMakeup:         true,
		MakeupCardID:     &cardID,
	}

	var createdAt time.Time
	err = tx.QueryRowContext(
		ctx,
		`INSERT INTO checkin_records (
			user_id, checkin_date, reward_amount, base_reward_amount, bonus_status, bonus_delta_amount, user_timezone,
			game_mode, win_probability, tasks_completed, game_outcome, selected_slot, crit_multiplier,
			is_makeup, streak_days, streak_double_applied, makeup_card_id
		)
		 VALUES ($1, $2, 0, 0, 'none', 0, $3, 'makeup', 0, 0, 'makeup', 0, 1.0, TRUE, 0, FALSE, $4)
		 RETURNING id, created_at`,
		userID, targetDate, userTZ, cardID,
	).Scan(&record.ID, &createdAt)
	if err != nil {
		if isCheckinUniqueViolation(err) {
			if isMakeupCardUniqueViolation(err) {
				return nil, service.ErrCheckinNoMakeupCardAvailable
			}
			return nil, service.ErrCheckinAlreadyOnDate
		}
		return nil, err
	}
	record.CreatedAt = createdAt

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}
	return record, nil
}
