package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *checkinRepository) ListTodayWheelSpins(
	ctx context.Context,
	userID int64,
	checkinDate string,
) ([]service.CheckinWheelSpin, error) {
	if r == nil || r.db == nil {
		return []service.CheckinWheelSpin{}, nil
	}
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT id, spin_index, source, slot_index, slot_label, prize_type,
		        reward_amount::double precision, multiplier::double precision,
		        upgrade_level, crit_card_id, streak_double_applied, makeup_card_granted, created_at
		 FROM checkin_wheel_spins
		 WHERE user_id = $1 AND checkin_date = $2
		 ORDER BY spin_index ASC, id ASC`,
		userID, checkinDate,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	spins := make([]service.CheckinWheelSpin, 0)
	for rows.Next() {
		var sp service.CheckinWheelSpin
		var critCardID sql.NullInt64
		if err := rows.Scan(
			&sp.ID, &sp.SpinIndex, &sp.Source, &sp.SlotIndex, &sp.SlotLabel, &sp.PrizeType,
			&sp.RewardAmount, &sp.Multiplier,
			&sp.UpgradeLevel, &critCardID, &sp.StreakDoubleApplied, &sp.MakeupCardGranted, &sp.CreatedAt,
		); err != nil {
			return nil, err
		}
		if critCardID.Valid {
			v := critCardID.Int64
			sp.CritCardID = &v
		}
		spins = append(spins, sp)
	}
	return spins, rows.Err()
}

func (r *checkinRepository) CountTodayGrantedAgentInvites(
	ctx context.Context,
	userID int64,
	dayStart, dayEnd time.Time,
) (int, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	var count int
	err := r.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*)
		 FROM loomex_agent_invite_rewards
		 WHERE inviter_id = $1
		   AND status = 'granted'
		   AND created_at >= $2 AND created_at < $3`,
		userID, dayStart, dayEnd,
	).Scan(&count)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (r *checkinRepository) lockAndConsumeCritCardTx(
	ctx context.Context,
	tx *sql.Tx,
	userID int64,
	checkinDate string,
) (*service.CheckinCritCard, error) {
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
	res, err := tx.ExecContext(
		ctx,
		`UPDATE checkin_crit_cards
		 SET status = 'used', used_checkin_date = $1, used_at = NOW()
		 WHERE id = $2 AND status = 'available'`,
		checkinDate, c.ID,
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
	return &c, nil
}

func grantMakeupCardTx(
	ctx context.Context,
	tx *sql.Tx,
	userID int64,
	source, sourceRef string,
	ttlDays int,
) error {
	if ttlDays <= 0 {
		ttlDays = 30
	}
	expiresAt := time.Now().AddDate(0, 0, ttlDays)
	_, err := tx.ExecContext(
		ctx,
		`INSERT INTO checkin_makeup_cards (user_id, source, source_ref, status, expires_at)
		 VALUES ($1, $2, $3, 'available', $4)
		 ON CONFLICT (source, source_ref) WHERE source_ref <> '' DO NOTHING`,
		userID, source, sourceRef, expiresAt,
	)
	return err
}

func (r *checkinRepository) CreateAndCreditWheelBaseSpin(
	ctx context.Context,
	userID int64,
	checkinDate string,
	useCritCard bool,
	grantStreakMakeupCard bool,
	makeupCardTTLDays int,
	build func(card *service.CheckinCritCard) (*service.CheckinRecord, *service.CheckinWheelSpin, error),
) (*service.CheckinRecord, *service.CheckinWheelSpin, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := lockWallet(ctx, tx, userID); err != nil {
		return nil, nil, err
	}
	if err := checkCheckinAllowed(ctx, tx, userID); err != nil {
		return nil, nil, err
	}

	var usedCard *service.CheckinCritCard
	if useCritCard {
		usedCard, err = r.lockAndConsumeCritCardTx(ctx, tx, userID, checkinDate)
		if err != nil {
			return nil, nil, err
		}
	}

	record, spin, err := build(usedCard)
	if err != nil {
		return nil, nil, err
	}
	if record == nil || spin == nil {
		return nil, nil, errors.New("wheel base checkin record and spin are required")
	}
	if record.RewardAmount < 0 || record.RewardAmount > 10000 || math.IsNaN(record.RewardAmount) || math.IsInf(record.RewardAmount, 0) {
		return nil, nil, errors.New("invalid wheel checkin reward")
	}
	record.RewardAmount = service.QuantizeUsageBillingAmount(record.RewardAmount)
	record.BaseRewardAmount = record.RewardAmount
	record.BonusStatus = service.CheckinBonusStatusNone
	record.BonusDeltaAmount = 0
	spin.RewardAmount = record.RewardAmount
	spin.SpinIndex = 1
	spin.Source = service.CheckinWheelSourceDailyBase

	var critCardID any
	if usedCard != nil {
		critCardID = usedCard.ID
		record.CritCardID = &usedCard.ID
		spin.CritCardID = &usedCard.ID
	}

	var createdAt time.Time
	err = tx.QueryRowContext(
		ctx,
		`INSERT INTO checkin_records (
			user_id, checkin_date, reward_amount, base_reward_amount, bonus_status, bonus_delta_amount, user_timezone,
			game_mode, win_probability, tasks_completed, game_outcome, selected_slot, crit_card_id, crit_multiplier,
			is_makeup, streak_days, streak_double_applied
		)
		 VALUES ($1, $2, $3, $4, 'none', 0, $5, $6, $7, $8, $9, $10, $11, $12, FALSE, $13, $14)
		 RETURNING id, created_at`,
		record.UserID,
		record.CheckinDate,
		record.RewardAmount,
		record.BaseRewardAmount,
		record.UserTimezone,
		record.GameMode,
		record.WinProbability,
		record.TasksCompleted,
		record.GameOutcome,
		record.SelectedSlot,
		critCardID,
		record.CritMultiplier,
		record.StreakDays,
		record.StreakDoubleApplied,
	).Scan(&record.ID, &createdAt)
	if err != nil {
		if isCheckinUniqueViolation(err) {
			return nil, nil, service.ErrCheckinAlreadyToday
		}
		return nil, nil, err
	}
	record.CreatedAt = createdAt

	var spinCreatedAt time.Time
	if err := tx.QueryRowContext(
		ctx,
		`INSERT INTO checkin_wheel_spins (
			user_id, checkin_date, spin_index, source, slot_index, slot_label, prize_type,
			reward_amount, multiplier, upgrade_level, crit_card_id, streak_double_applied, makeup_card_granted
		)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		 RETURNING id, created_at`,
		userID, checkinDate, spin.SpinIndex, spin.Source, spin.SlotIndex, spin.SlotLabel, spin.PrizeType,
		spin.RewardAmount, spin.Multiplier, spin.UpgradeLevel, critCardID, spin.StreakDoubleApplied, spin.MakeupCardGranted,
	).Scan(&spin.ID, &spinCreatedAt); err != nil {
		return nil, nil, err
	}
	spin.CreatedAt = spinCreatedAt

	// 做法 A：基础签到若已触发连签 D5 赠补签卡，不再同日叠加转盘补签卡格，避免单次签到双发
	if grantStreakMakeupCard {
		sourceRef := fmt.Sprintf("streak:%d:%s", userID, checkinDate)
		if err := grantMakeupCardTx(ctx, tx, userID, "streak_milestone", sourceRef, makeupCardTTLDays); err != nil {
			return nil, nil, err
		}
	} else if spin.PrizeType == service.CheckinWheelPrizeMakeupCard {
		sourceRef := fmt.Sprintf("wheel:%d:%s:%d", userID, checkinDate, spin.SpinIndex)
		if err := grantMakeupCardTx(ctx, tx, userID, "wheel_prize", sourceRef, makeupCardTTLDays); err != nil {
			return nil, nil, err
		}
	}

	if record.RewardAmount > 0 {
		if _, err := applyWalletDelta(ctx, tx, userID, service.WalletBalance{Checkin: record.RewardAmount}, "checkin", checkinDate, 0, nil, ""); err != nil {
			return nil, nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("commit tx: %w", err)
	}
	return record, spin, nil
}

func (r *checkinRepository) CreateAndCreditWheelInviteSpin(
	ctx context.Context,
	userID int64,
	checkinDate string,
	dayStart, dayEnd time.Time,
	inviteDailyLimit int,
	useCritCard bool,
	makeupCardTTLDays int,
	build func(spinIndex int, card *service.CheckinCritCard) (*service.CheckinWheelSpin, error),
) (*service.CheckinRecord, *service.CheckinWheelSpin, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := lockWallet(ctx, tx, userID); err != nil {
		return nil, nil, err
	}
	if err := checkCheckinAllowed(ctx, tx, userID); err != nil {
		return nil, nil, err
	}

	// Lock today's checkin_records row to serialize concurrent extra spins for the same user/day.
	var recordID int64
	if err := tx.QueryRowContext(
		ctx,
		`SELECT id FROM checkin_records WHERE user_id = $1 AND checkin_date = $2 FOR UPDATE`,
		userID, checkinDate,
	).Scan(&recordID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, service.ErrCheckinNoSpinsLeft
		}
		return nil, nil, err
	}

	// Re-verify earned invite spins inside transaction to prevent race double-spend.
	var invitedToday int
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COUNT(*)
		 FROM loomex_agent_invite_rewards
		 WHERE inviter_id = $1
		   AND status = 'granted'
		   AND created_at >= $2 AND created_at < $3`,
		userID, dayStart, dayEnd,
	).Scan(&invitedToday); err != nil {
		return nil, nil, err
	}
	if inviteDailyLimit < 0 {
		inviteDailyLimit = 0
	}
	earned := invitedToday
	if earned > inviteDailyLimit {
		earned = inviteDailyLimit
	}

	var inviteUsed int
	var maxSpinIndex int
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FILTER (WHERE source = 'invite_bonus'), COALESCE(MAX(spin_index), 1)
		 FROM checkin_wheel_spins
		 WHERE user_id = $1 AND checkin_date = $2`,
		userID, checkinDate,
	).Scan(&inviteUsed, &maxSpinIndex); err != nil {
		return nil, nil, err
	}
	if inviteUsed >= earned {
		return nil, nil, service.ErrCheckinNoSpinsLeft
	}

	var usedCard *service.CheckinCritCard
	if useCritCard {
		usedCard, err = r.lockAndConsumeCritCardTx(ctx, tx, userID, checkinDate)
		if err != nil {
			return nil, nil, err
		}
	}

	nextSpinIndex := maxSpinIndex + 1
	if nextSpinIndex < 2 {
		nextSpinIndex = 2
	}
	spin, err := build(nextSpinIndex, usedCard)
	if err != nil {
		return nil, nil, err
	}
	if spin == nil {
		return nil, nil, errors.New("wheel invite spin is required")
	}
	if spin.RewardAmount < 0 || spin.RewardAmount > 10000 || math.IsNaN(spin.RewardAmount) || math.IsInf(spin.RewardAmount, 0) {
		return nil, nil, errors.New("invalid wheel invite reward")
	}
	spin.RewardAmount = service.QuantizeUsageBillingAmount(spin.RewardAmount)
	spin.SpinIndex = nextSpinIndex
	spin.Source = service.CheckinWheelSourceInviteBonus

	var critCardID any
	if usedCard != nil {
		critCardID = usedCard.ID
		spin.CritCardID = &usedCard.ID
	}

	var spinCreatedAt time.Time
	if err := tx.QueryRowContext(
		ctx,
		`INSERT INTO checkin_wheel_spins (
			user_id, checkin_date, spin_index, source, slot_index, slot_label, prize_type,
			reward_amount, multiplier, upgrade_level, crit_card_id, streak_double_applied, makeup_card_granted
		)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, FALSE, $12)
		 RETURNING id, created_at`,
		userID, checkinDate, spin.SpinIndex, spin.Source, spin.SlotIndex, spin.SlotLabel, spin.PrizeType,
		spin.RewardAmount, spin.Multiplier, spin.UpgradeLevel, critCardID, spin.MakeupCardGranted,
	).Scan(&spin.ID, &spinCreatedAt); err != nil {
		return nil, nil, err
	}
	spin.CreatedAt = spinCreatedAt

	if spin.PrizeType == service.CheckinWheelPrizeMakeupCard {
		sourceRef := fmt.Sprintf("wheel:%d:%s:%d", userID, checkinDate, spin.SpinIndex)
		if err := grantMakeupCardTx(ctx, tx, userID, "wheel_prize", sourceRef, makeupCardTTLDays); err != nil {
			return nil, nil, err
		}
	}

	// Accumulate extra spin reward onto today's checkin_records row so calendar & totals stay exact.
	row := tx.QueryRowContext(
		ctx,
		`UPDATE checkin_records
		 SET reward_amount = reward_amount + $1,
		     base_reward_amount = base_reward_amount + $1,
		     selected_slot = $2
		 WHERE id = $3
		 RETURNING id, user_id, checkin_date, reward_amount, base_reward_amount, bonus_status, bonus_delta_amount, user_timezone, created_at, bonus_played_at,
		           COALESCE(game_mode, 'lucky_wheel'), COALESCE(win_probability, 100)::double precision, COALESCE(tasks_completed, 0),
		           COALESCE(game_outcome, 'win'), COALESCE(selected_slot, 0), crit_card_id, COALESCE(crit_multiplier, 1.0)::double precision,
		           revealed_cards, COALESCE(is_makeup, FALSE), COALESCE(streak_days, 0), COALESCE(streak_double_applied, FALSE), makeup_card_id`,
		spin.RewardAmount, spin.SlotIndex, recordID,
	)
	record, err := scanCheckinRecord(row)
	if err != nil {
		return nil, nil, err
	}

	if spin.RewardAmount > 0 {
		ref := fmt.Sprintf("%s#%d", checkinDate, spin.SpinIndex)
		if _, err := applyWalletDelta(ctx, tx, userID, service.WalletBalance{Checkin: spin.RewardAmount}, "checkin", ref, 0, nil, "邀请好友当日额外抽奖"); err != nil {
			return nil, nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("commit tx: %w", err)
	}
	return &record, spin, nil
}
