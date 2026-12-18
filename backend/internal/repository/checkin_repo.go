package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type checkinRepository struct {
	db *sql.DB
}

func NewCheckinRepository(db *sql.DB) service.CheckinRepository {
	return &checkinRepository{db: db}
}

func (r *checkinRepository) HasCheckedInOnDate(ctx context.Context, userID int64, date string) (bool, error) {
	var exists bool
	err := r.db.QueryRowContext(
		ctx,
		`SELECT EXISTS (
			SELECT 1 FROM checkin_records WHERE user_id = $1 AND checkin_date = $2
		)`,
		userID,
		date,
	).Scan(&exists)
	if err != nil {
		return false, err
	}
	return exists, nil
}

func (r *checkinRepository) CreateAndCredit(ctx context.Context, record *service.CheckinRecord) (*service.CheckinRecord, error) {
	if record == nil {
		return nil, errors.New("checkin record is required")
	}
	if record.BaseRewardAmount <= 0 {
		record.BaseRewardAmount = record.RewardAmount
	}
	if strings.TrimSpace(record.BonusStatus) == "" {
		record.BonusStatus = service.CheckinBonusStatusNone
	}
	if record.RewardAmount < 0 || record.RewardAmount > 10000 || math.IsNaN(record.RewardAmount) || math.IsInf(record.RewardAmount, 0) || record.BaseRewardAmount != record.RewardAmount || record.BonusStatus != service.CheckinBonusStatusNone || record.BonusDeltaAmount != 0 {
		return nil, errors.New("invalid initial checkin reward")
	}
	record.RewardAmount = service.QuantizeUsageBillingAmount(record.RewardAmount)
	record.BaseRewardAmount = record.RewardAmount

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := lockWallet(ctx, tx, record.UserID); err != nil {
		return nil, err
	}
	if err := checkCheckinAllowed(ctx, tx, record.UserID); err != nil {
		return nil, err
	}

	var createdAt time.Time
	err = tx.QueryRowContext(
		ctx,
		`INSERT INTO checkin_records (
			user_id, checkin_date, reward_amount, base_reward_amount, bonus_status, bonus_delta_amount, user_timezone
		)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)
		 RETURNING id, created_at`,
		record.UserID,
		record.CheckinDate,
		record.RewardAmount,
		record.BaseRewardAmount,
		record.BonusStatus,
		record.BonusDeltaAmount,
		record.UserTimezone,
	).Scan(&record.ID, &createdAt)
	if err != nil {
		if isCheckinUniqueViolation(err) {
			return nil, service.ErrCheckinAlreadyToday
		}
		return nil, err
	}
	record.CreatedAt = createdAt

	if _, err := applyWalletDelta(ctx, tx, record.UserID, service.WalletBalance{Checkin: record.RewardAmount}, "checkin", record.CheckinDate, 0, nil, ""); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}
	return record, nil
}

func (r *checkinRepository) ListByUserAndDateRange(ctx context.Context, userID int64, startDate, endDate string) ([]service.CheckinRecord, error) {
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT id, user_id, checkin_date, reward_amount, base_reward_amount, bonus_status, bonus_delta_amount, user_timezone, created_at, bonus_played_at,
		        COALESCE(game_mode, 'classic'), COALESCE(win_probability, 100)::double precision, COALESCE(tasks_completed, 0),
		        COALESCE(game_outcome, 'win'), COALESCE(selected_slot, 0), crit_card_id, COALESCE(crit_multiplier, 1.0)::double precision,
		        revealed_cards, COALESCE(is_makeup, FALSE), COALESCE(streak_days, 0), COALESCE(streak_double_applied, FALSE), makeup_card_id
		 FROM checkin_records
		 WHERE user_id = $1 AND checkin_date >= $2 AND checkin_date <= $3
		 ORDER BY checkin_date DESC`,
		userID,
		startDate,
		endDate,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	records := make([]service.CheckinRecord, 0)
	for rows.Next() {
		record, err := scanCheckinRecord(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

func (r *checkinRepository) GetByUserAndDate(ctx context.Context, userID int64, date string) (*service.CheckinRecord, error) {
	row := r.db.QueryRowContext(
		ctx,
		`SELECT id, user_id, checkin_date, reward_amount, base_reward_amount, bonus_status, bonus_delta_amount, user_timezone, created_at, bonus_played_at,
		        COALESCE(game_mode, 'classic'), COALESCE(win_probability, 100)::double precision, COALESCE(tasks_completed, 0),
		        COALESCE(game_outcome, 'win'), COALESCE(selected_slot, 0), crit_card_id, COALESCE(crit_multiplier, 1.0)::double precision,
		        revealed_cards, COALESCE(is_makeup, FALSE), COALESCE(streak_days, 0), COALESCE(streak_double_applied, FALSE), makeup_card_id
		 FROM checkin_records
		 WHERE user_id = $1 AND checkin_date = $2
		 LIMIT 1`,
		userID,
		date,
	)

	record, err := scanCheckinRecord(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &record, nil
}

func (r *checkinRepository) ApplyBonusOutcome(ctx context.Context, userID int64, date, outcome string, delta float64) (*service.CheckinRecord, error) {
	if (outcome != service.CheckinBonusStatusWin && outcome != service.CheckinBonusStatusLose) || math.IsNaN(delta) || math.IsInf(delta, 0) {
		return nil, errors.New("invalid checkin bonus outcome")
	}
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
	var base, current float64
	if err := tx.QueryRowContext(ctx, `SELECT base_reward_amount,reward_amount FROM checkin_records WHERE user_id=$1 AND checkin_date=$2 AND bonus_status='none' FOR UPDATE`, userID, date).Scan(&base, &current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, service.ErrCheckinLuckyBonusAlreadyPlayed
		}
		return nil, err
	}
	expected, err := service.CheckinBonusDelta(base, current, outcome)
	if err != nil {
		return nil, err
	}
	if delta != expected {
		return nil, errors.New("checkin bonus amount mismatch")
	}

	row := tx.QueryRowContext(
		ctx,
		`UPDATE checkin_records
		 SET reward_amount = reward_amount + $1,
		     bonus_status = $2,
		     bonus_delta_amount = $1,
		     bonus_played_at = NOW()
		 WHERE user_id = $3
		   AND checkin_date = $4
		   AND bonus_status = $5
		 RETURNING id, user_id, checkin_date, reward_amount, base_reward_amount, bonus_status, bonus_delta_amount, user_timezone, created_at, bonus_played_at,
		           COALESCE(game_mode, 'classic'), COALESCE(win_probability, 100)::double precision, COALESCE(tasks_completed, 0),
		           COALESCE(game_outcome, 'win'), COALESCE(selected_slot, 0), crit_card_id, COALESCE(crit_multiplier, 1.0)::double precision,
		           revealed_cards, COALESCE(is_makeup, FALSE), COALESCE(streak_days, 0), COALESCE(streak_double_applied, FALSE), makeup_card_id`,
		delta,
		outcome,
		userID,
		date,
		service.CheckinBonusStatusNone,
	)

	record, err := scanCheckinRecord(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, service.ErrCheckinLuckyBonusAlreadyPlayed
		}
		return nil, err
	}

	if _, err := applyWalletDelta(ctx, tx, userID, service.WalletBalance{Checkin: delta}, "checkin_bonus", date, 0, nil, ""); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}
	return &record, nil
}

func (r *checkinRepository) GetUserTotals(ctx context.Context, userID int64) (int64, float64, error) {
	var totalCount int64
	var totalReward string
	err := r.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*), COALESCE(SUM(reward_amount), 0)
		 FROM checkin_records
		 WHERE user_id = $1`,
		userID,
	).Scan(&totalCount, &totalReward)
	if err != nil {
		return 0, 0, err
	}
	parsedReward, err := strconv.ParseFloat(totalReward, 64)
	if err != nil {
		return 0, 0, err
	}
	return totalCount, parsedReward, nil
}

func (r *checkinRepository) ListAdminRecords(ctx context.Context, page, pageSize int, search, date, timezone, sortBy, sortOrder string) ([]service.AdminCheckinRecord, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}

	whereParts := []string{"1=1"}
	args := make([]any, 0)
	argIndex := 1

	search = strings.TrimSpace(search)
	if search != "" {
		whereParts = append(whereParts, fmt.Sprintf("(u.email ILIKE $%d OR u.username ILIKE $%d)", argIndex, argIndex))
		args = append(args, "%"+search+"%")
		argIndex++
	}

	date = strings.TrimSpace(date)
	if date != "" {
		whereParts = append(whereParts, fmt.Sprintf("c.checkin_date = $%d", argIndex))
		args = append(args, date)
		argIndex++
	}

	timezone = strings.TrimSpace(timezone)
	if timezone != "" {
		whereParts = append(whereParts, fmt.Sprintf("c.user_timezone = $%d", argIndex))
		args = append(args, timezone)
		argIndex++
	}

	whereClause := strings.Join(whereParts, " AND ")

	countQuery := fmt.Sprintf(`SELECT COUNT(*) FROM checkin_records c JOIN users u ON u.id = c.user_id WHERE %s`, whereClause)
	var total int64
	if err := r.db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	orderClause := adminCheckinOrderBy(sortBy, sortOrder)
	args = append(args, pageSize, (page-1)*pageSize)
	dataQuery := fmt.Sprintf(`
		SELECT c.id, c.user_id, u.email, u.username, c.checkin_date, c.reward_amount, c.user_timezone, c.created_at, c.base_reward_amount, c.bonus_status, c.bonus_delta_amount
		FROM checkin_records c
		JOIN users u ON u.id = c.user_id
		WHERE %s
		ORDER BY %s
		LIMIT $%d OFFSET $%d
	`, whereClause, orderClause, argIndex, argIndex+1)

	rows, err := r.db.QueryContext(ctx, dataQuery, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]service.AdminCheckinRecord, 0)
	for rows.Next() {
		record, err := scanAdminCheckinRecord(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, record)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	return items, total, nil
}

func (r *checkinRepository) GetAdminOverview(ctx context.Context, filter service.AdminCheckinAnalyticsFilter) (service.AdminCheckinOverview, error) {
	whereClause, args := buildAdminCheckinAnalyticsWhere(filter)

	query := fmt.Sprintf(`
		SELECT
			COUNT(*),
			COALESCE(SUM(c.reward_amount), 0),
			COUNT(*) FILTER (WHERE c.checkin_date = (NOW() AT TIME ZONE 'Asia/Shanghai')::date::text),
			COALESCE(AVG(c.reward_amount), 0)
		FROM checkin_records c
		JOIN users u ON u.id = c.user_id
		WHERE %s
	`, whereClause)

	var overview service.AdminCheckinOverview
	var totalReward string
	var avgReward string
	err := r.db.QueryRowContext(ctx, query, args...).Scan(
		&overview.TotalCheckins,
		&totalReward,
		&overview.TodayCheckins,
		&avgReward,
	)
	if err != nil {
		return service.AdminCheckinOverview{}, err
	}

	overview.TotalRewardAmount, err = strconv.ParseFloat(totalReward, 64)
	if err != nil {
		return service.AdminCheckinOverview{}, err
	}
	overview.AvgRewardAmount, err = strconv.ParseFloat(avgReward, 64)
	if err != nil {
		return service.AdminCheckinOverview{}, err
	}
	return overview, nil
}

func (r *checkinRepository) GetAdminTrend(ctx context.Context, filter service.AdminCheckinAnalyticsFilter) ([]service.AdminCheckinTrendPoint, error) {
	whereClause, args := buildAdminCheckinAnalyticsWhere(filter)

	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT c.checkin_date, COUNT(*), COALESCE(SUM(c.reward_amount), 0)
		FROM checkin_records c
		JOIN users u ON u.id = c.user_id
		WHERE %s
		GROUP BY c.checkin_date
		ORDER BY c.checkin_date ASC
	`, whereClause), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	points := make([]service.AdminCheckinTrendPoint, 0)
	for rows.Next() {
		var point service.AdminCheckinTrendPoint
		var reward string
		if err := rows.Scan(&point.Date, &point.CheckinCount, &reward); err != nil {
			return nil, err
		}
		point.RewardAmount, err = strconv.ParseFloat(reward, 64)
		if err != nil {
			return nil, err
		}
		points = append(points, point)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return points, nil
}

func (r *checkinRepository) GetAdminRewardDistribution(ctx context.Context, filter service.AdminCheckinAnalyticsFilter) ([]service.AdminCheckinRewardBucket, error) {
	whereClause, args := buildAdminCheckinAnalyticsWhere(filter)

	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT c.reward_amount
		FROM checkin_records c
		JOIN users u ON u.id = c.user_id
		WHERE %s
		ORDER BY c.reward_amount ASC
	`, whereClause), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	rewards := make([]float64, 0)
	for rows.Next() {
		var reward string
		if err := rows.Scan(&reward); err != nil {
			return nil, err
		}
		value, err := strconv.ParseFloat(reward, 64)
		if err != nil {
			return nil, err
		}
		rewards = append(rewards, value)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(rewards) == 0 {
		return []service.AdminCheckinRewardBucket{}, nil
	}

	minReward := rewards[0]
	maxReward := rewards[len(rewards)-1]
	if len(rewards) == 1 || maxReward <= minReward {
		return []service.AdminCheckinRewardBucket{
			{
				Label:        formatRewardBucketLabel(minReward, maxReward),
				Count:        int64(len(rewards)),
				RewardAmount: sumFloat64s(rewards),
			},
		}, nil
	}

	const bucketCount = 5
	width := (maxReward - minReward) / bucketCount
	buckets := make([]service.AdminCheckinRewardBucket, bucketCount)
	for index := 0; index < bucketCount; index++ {
		start := minReward + float64(index)*width
		end := start + width
		if index == bucketCount-1 {
			end = maxReward
		}
		buckets[index].Label = formatRewardBucketLabel(start, end)
	}

	for _, reward := range rewards {
		bucketIndex := int(math.Floor((reward - minReward) / width))
		if bucketIndex < 0 {
			bucketIndex = 0
		}
		if bucketIndex >= bucketCount {
			bucketIndex = bucketCount - 1
		}
		buckets[bucketIndex].Count++
		buckets[bucketIndex].RewardAmount += reward
	}

	result := make([]service.AdminCheckinRewardBucket, 0, bucketCount)
	for _, bucket := range buckets {
		if bucket.Count == 0 {
			continue
		}
		result = append(result, bucket)
	}
	return result, nil
}

func (r *checkinRepository) GetAdminTopUsers(ctx context.Context, filter service.AdminCheckinAnalyticsFilter) ([]service.AdminCheckinTopUser, error) {
	whereClause, args := buildAdminCheckinAnalyticsWhere(filter)
	limit := filter.TopLimit
	if limit <= 0 {
		limit = 10
	}
	args = append(args, limit)

	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT
			u.id,
			u.email,
			u.username,
			COUNT(*),
			COALESCE(SUM(c.reward_amount), 0)
		FROM checkin_records c
		JOIN users u ON u.id = c.user_id
		WHERE %s
		GROUP BY u.id, u.email, u.username
		ORDER BY COUNT(*) DESC, COALESCE(SUM(c.reward_amount), 0) DESC, u.id ASC
		LIMIT $%d
	`, whereClause, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	users := make([]service.AdminCheckinTopUser, 0, limit)
	for rows.Next() {
		var item service.AdminCheckinTopUser
		var reward string
		if err := rows.Scan(&item.UserID, &item.UserEmail, &item.UserName, &item.CheckinCount, &reward); err != nil {
			return nil, err
		}
		item.RewardAmount, err = strconv.ParseFloat(reward, 64)
		if err != nil {
			return nil, err
		}
		users = append(users, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return users, nil
}

type checkinScanner interface {
	Scan(dest ...any) error
}

func scanCheckinRecord(scanner checkinScanner) (service.CheckinRecord, error) {
	var record service.CheckinRecord
	var reward string
	var baseReward string
	var bonusDelta string
	var bonusPlayedAt sql.NullTime
	var critCardID sql.NullInt64
	var revealedRaw []byte
	var makeupCardID sql.NullInt64
	err := scanner.Scan(
		&record.ID,
		&record.UserID,
		&record.CheckinDate,
		&reward,
		&baseReward,
		&record.BonusStatus,
		&bonusDelta,
		&record.UserTimezone,
		&record.CreatedAt,
		&bonusPlayedAt,
		&record.GameMode,
		&record.WinProbability,
		&record.TasksCompleted,
		&record.GameOutcome,
		&record.SelectedSlot,
		&critCardID,
		&record.CritMultiplier,
		&revealedRaw,
		&record.IsMakeup,
		&record.StreakDays,
		&record.StreakDoubleApplied,
		&makeupCardID,
	)
	if err != nil {
		return service.CheckinRecord{}, err
	}
	if critCardID.Valid {
		id := critCardID.Int64
		record.CritCardID = &id
	}
	if makeupCardID.Valid {
		id := makeupCardID.Int64
		record.MakeupCardID = &id
	}
	if len(revealedRaw) > 0 {
		var cards []service.CheckinRevealedCard
		if jsonErr := json.Unmarshal(revealedRaw, &cards); jsonErr == nil {
			record.RevealedCards = cards
		}
	}
	record.RewardAmount, err = strconv.ParseFloat(reward, 64)
	if err != nil {
		return service.CheckinRecord{}, err
	}
	record.BaseRewardAmount, err = strconv.ParseFloat(baseReward, 64)
	if err != nil {
		return service.CheckinRecord{}, err
	}
	record.BonusDeltaAmount, err = strconv.ParseFloat(bonusDelta, 64)
	if err != nil {
		return service.CheckinRecord{}, err
	}
	if bonusPlayedAt.Valid {
		record.BonusPlayedAt = &bonusPlayedAt.Time
	}
	return record, nil
}

func scanAdminCheckinRecord(scanner checkinScanner) (service.AdminCheckinRecord, error) {
	var record service.AdminCheckinRecord
	var reward string
	err := scanner.Scan(
		&record.ID,
		&record.UserID,
		&record.UserEmail,
		&record.UserName,
		&record.CheckinDate,
		&reward,
		&record.UserTimezone,
		&record.CreatedAt,
		&record.BaseRewardAmount, &record.BonusStatus, &record.BonusDeltaAmount,
	)
	if err != nil {
		return service.AdminCheckinRecord{}, err
	}
	record.RewardAmount, err = strconv.ParseFloat(reward, 64)
	if err != nil {
		return service.AdminCheckinRecord{}, err
	}
	return record, nil
}

func isCheckinUniqueViolation(err error) bool {
	var pgErr *pq.Error
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}

func isMakeupCardUniqueViolation(err error) bool {
	var pgErr *pq.Error
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505" && strings.Contains(pgErr.Constraint, "makeup_card_id")
	}
	return false
}

func adminCheckinOrderBy(sortBy, sortOrder string) string {
	field := "c.created_at"
	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case "reward_amount":
		field = "c.reward_amount"
	case "checkin_date":
		field = "c.checkin_date"
	case "user_email":
		field = "u.email"
	case "created_at", "":
		field = "c.created_at"
	}

	order := "DESC"
	if strings.EqualFold(strings.TrimSpace(sortOrder), "asc") {
		order = "ASC"
	}
	return fmt.Sprintf("%s %s, c.id %s", field, order, order)
}

func buildAdminCheckinAnalyticsWhere(filter service.AdminCheckinAnalyticsFilter) (string, []any) {
	whereParts := []string{"1=1"}
	args := make([]any, 0, 4)
	argIndex := 1

	if filter.StartDate != "" {
		whereParts = append(whereParts, fmt.Sprintf("c.checkin_date >= $%d", argIndex))
		args = append(args, filter.StartDate)
		argIndex++
	}
	if filter.EndDate != "" {
		whereParts = append(whereParts, fmt.Sprintf("c.checkin_date <= $%d", argIndex))
		args = append(args, filter.EndDate)
		argIndex++
	}

	search := strings.TrimSpace(filter.Search)
	if search != "" {
		whereParts = append(whereParts, fmt.Sprintf("(u.email ILIKE $%d OR u.username ILIKE $%d)", argIndex, argIndex))
		args = append(args, "%"+search+"%")
		argIndex++
	}

	timezone := strings.TrimSpace(filter.Timezone)
	if timezone != "" {
		whereParts = append(whereParts, fmt.Sprintf("c.user_timezone = $%d", argIndex))
		args = append(args, timezone)
	}

	return strings.Join(whereParts, " AND "), args
}

func formatRewardBucketLabel(start, end float64) string {
	return fmt.Sprintf("%.6f - %.6f", start, end)
}

func sumFloat64s(values []float64) float64 {
	total := 0.0
	for _, value := range values {
		total += value
	}
	return total
}
