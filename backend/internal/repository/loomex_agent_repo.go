package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type loomexAgentRepository struct {
	db *sql.DB
}

func NewLoomexAgentRepository(db *sql.DB) service.LoomexAgentRepository {
	return &loomexAgentRepository{db: db}
}

func (r *loomexAgentRepository) UpsertDevice(ctx context.Context, device *service.AgentDevice) error {
	if r == nil || r.db == nil || device == nil {
		return nil
	}
	now := time.Now().UTC()
	if device.LastSeenAt.IsZero() {
		device.LastSeenAt = now
	}
	return r.db.QueryRowContext(
		ctx,
		`INSERT INTO agent_devices (
			user_id, device_id, device_name, os, arch, app_version, last_ip, last_seen_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8, $8)
		ON CONFLICT (user_id, device_id) DO UPDATE SET
			device_name = CASE WHEN EXCLUDED.device_name <> '' THEN EXCLUDED.device_name ELSE agent_devices.device_name END,
			os = EXCLUDED.os,
			arch = EXCLUDED.arch,
			app_version = EXCLUDED.app_version,
			last_ip = EXCLUDED.last_ip,
			last_seen_at = EXCLUDED.last_seen_at,
			updated_at = EXCLUDED.updated_at
		RETURNING id, created_at, updated_at`,
		device.UserID,
		device.DeviceID,
		device.DeviceName,
		device.OS,
		device.Arch,
		device.AppVersion,
		device.LastIP,
		device.LastSeenAt,
	).Scan(&device.ID, &device.CreatedAt, &device.UpdatedAt)
}

func (r *loomexAgentRepository) TouchDeviceSeen(ctx context.Context, userID int64, deviceID, appVersion, lastIP string, seenAt time.Time) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(
		ctx,
		`UPDATE agent_devices
		 SET last_seen_at = $3,
		     updated_at = $3,
		     app_version = CASE WHEN $4 <> '' THEN $4 ELSE app_version END,
		     last_ip = CASE WHEN $5 <> '' THEN $5 ELSE last_ip END
		 WHERE user_id = $1 AND device_id = $2`,
		userID,
		deviceID,
		seenAt,
		appVersion,
		lastIP,
	)
	return err
}

func (r *loomexAgentRepository) ListUserDevices(ctx context.Context, userID int64) ([]service.AgentDevice, error) {
	if r == nil || r.db == nil {
		return []service.AgentDevice{}, nil
	}
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT id, user_id, device_id, device_name, os, arch, app_version, last_ip, last_seen_at, created_at, updated_at
		 FROM agent_devices
		 WHERE user_id = $1
		 ORDER BY last_seen_at DESC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]service.AgentDevice, 0)
	for rows.Next() {
		var item service.AgentDevice
		if err := rows.Scan(
			&item.ID,
			&item.UserID,
			&item.DeviceID,
			&item.DeviceName,
			&item.OS,
			&item.Arch,
			&item.AppVersion,
			&item.LastIP,
			&item.LastSeenAt,
			&item.CreatedAt,
			&item.UpdatedAt,
		); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *loomexAgentRepository) RenameUserDevice(ctx context.Context, userID int64, deviceID, name string) error {
	if r == nil || r.db == nil {
		return nil
	}
	res, err := r.db.ExecContext(
		ctx,
		`UPDATE agent_devices SET device_name = $3, updated_at = NOW() WHERE user_id = $1 AND device_id = $2`,
		userID,
		deviceID,
		name,
	)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (r *loomexAgentRepository) DeleteUserDevice(ctx context.Context, userID int64, deviceID string) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(
		ctx,
		`DELETE FROM agent_devices WHERE user_id = $1 AND device_id = $2`,
		userID,
		deviceID,
	)
	return err
}

func (r *loomexAgentRepository) LookupUserEmails(ctx context.Context, userIDs []int64) (map[int64]string, error) {
	result := make(map[int64]string)
	if r == nil || r.db == nil || len(userIDs) == 0 {
		return result, nil
	}
	placeholders := make([]string, 0, len(userIDs))
	args := make([]any, 0, len(userIDs))
	for i, id := range userIDs {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, id)
	}
	query := fmt.Sprintf(`SELECT id, COALESCE(email, '') FROM users WHERE id IN (%s)`, strings.Join(placeholders, ","))
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var email string
		if err := rows.Scan(&id, &email); err != nil {
			return nil, err
		}
		result[id] = email
	}
	return result, rows.Err()
}

func (r *loomexAgentRepository) GetUsageAnalytics(ctx context.Context, startTime, endTime time.Time, tzName string, days int) (*service.LoomexAgentUsageAnalytics, error) {
	out := &service.LoomexAgentUsageAnalytics{
		Summary: service.LoomexAgentUsageSummary{
			Days:      days,
			StartDate: startTime.Format("2006-01-02"),
			EndDate:   endTime.Add(-24 * time.Hour).Format("2006-01-02"),
		},
		Daily:     make([]service.LoomexAgentDailyTrendPoint, 0),
		TopModels: make([]service.LoomexAgentModelStat, 0),
		TopUsers:  make([]service.LoomexAgentTopUserStat, 0),
	}
	if r == nil || r.db == nil {
		return out, nil
	}
	if strings.TrimSpace(tzName) == "" {
		tzName = resolveUsageStatsTimezone()
	}

	isAppExpr := loomexAgentRowCondition("ul")
	savedExpr := loomexDiscountSavedExpr("ul")

	// 1. 总体汇总（同时查 App 口径与全站口径以便计算 App 占比）
	summaryQuery := fmt.Sprintf(`
		SELECT
			COUNT(*) FILTER (WHERE %s) AS app_requests,
			COUNT(DISTINCT ul.user_id) FILTER (WHERE %s) AS active_users,
			COALESCE(SUM(ul.input_tokens + ul.output_tokens + ul.cache_creation_tokens + ul.cache_read_tokens) FILTER (WHERE %s), 0) AS app_tokens,
			COALESCE(SUM(ul.actual_cost) FILTER (WHERE %s), 0) AS app_actual_cost,
			COALESCE(SUM(ul.total_cost) FILTER (WHERE %s), 0) AS app_standard_cost,
			COALESCE(SUM(CASE WHEN %s THEN %s ELSE 0 END), 0) AS app_discount_saved,
			COUNT(*) AS site_total_requests,
			COALESCE(SUM(ul.actual_cost), 0) AS site_total_actual_cost
		FROM usage_logs ul
		WHERE ul.created_at >= $1 AND ul.created_at < $2
	`, isAppExpr, isAppExpr, isAppExpr, isAppExpr, isAppExpr, isAppExpr, savedExpr)

	if err := r.db.QueryRowContext(ctx, summaryQuery, startTime, endTime).Scan(
		&out.Summary.AppRequests,
		&out.Summary.ActiveUsers,
		&out.Summary.AppTokens,
		&out.Summary.AppActualCost,
		&out.Summary.AppStandardCost,
		&out.Summary.AppDiscountSaved,
		&out.Summary.SiteTotalRequests,
		&out.Summary.SiteTotalActualCost,
	); err != nil {
		return nil, err
	}
	if out.Summary.SiteTotalActualCost > 0 {
		out.Summary.AppCostSharePct = (out.Summary.AppActualCost / out.Summary.SiteTotalActualCost) * 100
	}
	if out.Summary.SiteTotalRequests > 0 {
		out.Summary.AppRequestSharePct = (float64(out.Summary.AppRequests) / float64(out.Summary.SiteTotalRequests)) * 100
	}

	_ = r.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM agent_devices WHERE last_seen_at >= $1 AND last_seen_at < $2`,
		startTime,
		endTime,
	).Scan(&out.Summary.RegisteredDevices)

	// 2. 按日趋势（含 DAU、App 请求/Token/消费/8折补贴与全站对比）
	dailyQuery := fmt.Sprintf(`
		SELECT
			TO_CHAR(ul.created_at AT TIME ZONE $3, 'YYYY-MM-DD') AS day,
			COUNT(DISTINCT ul.user_id) FILTER (WHERE %s) AS active_users,
			COUNT(*) FILTER (WHERE %s) AS app_requests,
			COALESCE(SUM(ul.input_tokens + ul.output_tokens + ul.cache_creation_tokens + ul.cache_read_tokens) FILTER (WHERE %s), 0) AS app_tokens,
			COALESCE(SUM(ul.actual_cost) FILTER (WHERE %s), 0) AS app_actual_cost,
			COALESCE(SUM(CASE WHEN %s THEN %s ELSE 0 END), 0) AS discount_saved,
			COALESCE(SUM(ul.actual_cost), 0) AS site_actual_cost,
			COUNT(*) AS site_requests
		FROM usage_logs ul
		WHERE ul.created_at >= $1 AND ul.created_at < $2
		GROUP BY day
		ORDER BY day ASC
	`, isAppExpr, isAppExpr, isAppExpr, isAppExpr, isAppExpr, savedExpr)

	dailyRows, err := r.db.QueryContext(ctx, dailyQuery, startTime, endTime, tzName)
	if err != nil {
		return nil, err
	}
	defer dailyRows.Close()
	for dailyRows.Next() {
		var pt service.LoomexAgentDailyTrendPoint
		if err := dailyRows.Scan(
			&pt.Date,
			&pt.ActiveUsers,
			&pt.AppRequests,
			&pt.AppTokens,
			&pt.AppActualCost,
			&pt.DiscountSaved,
			&pt.SiteActualCost,
			&pt.SiteRequests,
		); err != nil {
			return nil, err
		}
		if pt.SiteActualCost > 0 {
			pt.AppCostSharePct = (pt.AppActualCost / pt.SiteActualCost) * 100
		}
		out.Daily = append(out.Daily, pt)
	}
	if err := dailyRows.Err(); err != nil {
		return nil, err
	}

	// 3. App 热门模型 Top 10
	modelQuery := fmt.Sprintf(`
		SELECT
			COALESCE(NULLIF(TRIM(ul.requested_model), ''), ul.model) AS model,
			COUNT(*) AS requests,
			COUNT(DISTINCT ul.user_id) AS users,
			COALESCE(SUM(ul.input_tokens + ul.output_tokens + ul.cache_creation_tokens + ul.cache_read_tokens), 0) AS total_tokens,
			COALESCE(SUM(ul.actual_cost), 0) AS actual_cost
		FROM usage_logs ul
		WHERE ul.created_at >= $1 AND ul.created_at < $2
		  AND %s
		GROUP BY 1
		ORDER BY actual_cost DESC, requests DESC
		LIMIT 10
	`, isAppExpr)

	modelRows, err := r.db.QueryContext(ctx, modelQuery, startTime, endTime)
	if err != nil {
		return nil, err
	}
	defer modelRows.Close()
	for modelRows.Next() {
		var m service.LoomexAgentModelStat
		if err := modelRows.Scan(&m.Model, &m.Requests, &m.Users, &m.TotalTokens, &m.ActualCost); err != nil {
			return nil, err
		}
		out.TopModels = append(out.TopModels, m)
	}
	if err := modelRows.Err(); err != nil {
		return nil, err
	}

	// 4. App 用户消费排行 Top 10
	userQuery := fmt.Sprintf(`
		SELECT
			ul.user_id,
			COALESCE(u.email, '') AS email,
			COALESCE(u.username, '') AS username,
			COUNT(*) AS requests,
			COALESCE(SUM(ul.input_tokens + ul.output_tokens + ul.cache_creation_tokens + ul.cache_read_tokens), 0) AS total_tokens,
			COALESCE(SUM(ul.actual_cost), 0) AS actual_cost,
			COALESCE(SUM(%s), 0) AS discount_saved
		FROM usage_logs ul
		LEFT JOIN users u ON u.id = ul.user_id
		WHERE ul.created_at >= $1 AND ul.created_at < $2
		  AND %s
		GROUP BY ul.user_id, u.email, u.username
		ORDER BY actual_cost DESC, requests DESC
		LIMIT 10
	`, savedExpr, isAppExpr)

	userRows, err := r.db.QueryContext(ctx, userQuery, startTime, endTime)
	if err != nil {
		return nil, err
	}
	defer userRows.Close()
	for userRows.Next() {
		var u service.LoomexAgentTopUserStat
		if err := userRows.Scan(&u.UserID, &u.Email, &u.Username, &u.Requests, &u.TotalTokens, &u.ActualCost, &u.DiscountSaved); err != nil {
			return nil, err
		}
		out.TopUsers = append(out.TopUsers, u)
	}
	if err := userRows.Err(); err != nil {
		return nil, err
	}

	return out, nil
}

// feedbackRepository persists user feedbacks in PostgreSQL.
type feedbackRepository struct {
	db *sql.DB
}

func NewFeedbackRepository(db *sql.DB) service.FeedbackRepository {
	return &feedbackRepository{db: db}
}

func (r *feedbackRepository) Create(ctx context.Context, item *service.UserFeedback) (*service.UserFeedback, error) {
	if item == nil {
		return nil, fmt.Errorf("feedback item is required")
	}
	err := r.db.QueryRowContext(
		ctx,
		`INSERT INTO user_feedbacks (
			user_id, source, category, content, app_version, os_info, status
		) VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, created_at, updated_at`,
		item.UserID,
		item.Source,
		item.Category,
		item.Content,
		item.AppVersion,
		item.OSInfo,
		item.Status,
	).Scan(&item.ID, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return item, nil
}

func (r *feedbackRepository) ListByUser(ctx context.Context, userID int64, page, pageSize int) ([]service.UserFeedback, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	var total int64
	if err := r.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM user_feedbacks WHERE user_id = $1`,
		userID,
	).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT id, user_id, source, category, content, app_version, os_info, status, admin_reply, replied_by, replied_at, created_at, updated_at
		 FROM user_feedbacks
		 WHERE user_id = $1
		 ORDER BY created_at DESC, id DESC
		 LIMIT $2 OFFSET $3`,
		userID,
		pageSize,
		(page-1)*pageSize,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]service.UserFeedback, 0)
	for rows.Next() {
		var item service.UserFeedback
		var repliedBy sql.NullInt64
		var repliedAt sql.NullTime
		if err := rows.Scan(
			&item.ID,
			&item.UserID,
			&item.Source,
			&item.Category,
			&item.Content,
			&item.AppVersion,
			&item.OSInfo,
			&item.Status,
			&item.AdminReply,
			&repliedBy,
			&repliedAt,
			&item.CreatedAt,
			&item.UpdatedAt,
		); err != nil {
			return nil, 0, err
		}
		if repliedBy.Valid {
			v := repliedBy.Int64
			item.RepliedBy = &v
		}
		if repliedAt.Valid {
			t := repliedAt.Time
			item.RepliedAt = &t
		}
		items = append(items, item)
	}
	return items, total, rows.Err()
}

func (r *feedbackRepository) ListAll(ctx context.Context, filter service.FeedbackListFilter) ([]service.UserFeedback, int64, error) {
	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	whereParts := make([]string, 0, 4)
	args := make([]any, 0, 6)
	argIdx := 1

	if s := strings.TrimSpace(filter.Status); s != "" {
		whereParts = append(whereParts, fmt.Sprintf("f.status = $%d", argIdx))
		args = append(args, s)
		argIdx++
	}
	if cat := strings.TrimSpace(filter.Category); cat != "" {
		whereParts = append(whereParts, fmt.Sprintf("f.category = $%d", argIdx))
		args = append(args, cat)
		argIdx++
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := "%" + kw + "%"
		whereParts = append(whereParts, fmt.Sprintf("(f.content ILIKE $%d OR COALESCE(u.email, '') ILIKE $%d OR COALESCE(u.username, '') ILIKE $%d)", argIdx, argIdx, argIdx))
		args = append(args, like)
		argIdx++
	}
	whereClause := ""
	if len(whereParts) > 0 {
		whereClause = " WHERE " + strings.Join(whereParts, " AND ")
	}

	var total int64
	countSQL := `SELECT COUNT(*) FROM user_feedbacks f LEFT JOIN users u ON u.id = f.user_id` + whereClause
	if err := r.db.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	listSQL := fmt.Sprintf(
		`SELECT f.id, f.user_id, COALESCE(u.email, ''), COALESCE(u.username, ''), f.source, f.category, f.content, f.app_version, f.os_info, f.status, f.admin_reply, f.replied_by, f.replied_at, f.created_at, f.updated_at
		 FROM user_feedbacks f
		 LEFT JOIN users u ON u.id = f.user_id%s
		 ORDER BY f.created_at DESC, f.id DESC
		 LIMIT $%d OFFSET $%d`,
		whereClause,
		argIdx,
		argIdx+1,
	)
	listArgs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)

	rows, err := r.db.QueryContext(ctx, listSQL, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]service.UserFeedback, 0)
	for rows.Next() {
		var item service.UserFeedback
		var repliedBy sql.NullInt64
		var repliedAt sql.NullTime
		if err := rows.Scan(
			&item.ID,
			&item.UserID,
			&item.UserEmail,
			&item.Username,
			&item.Source,
			&item.Category,
			&item.Content,
			&item.AppVersion,
			&item.OSInfo,
			&item.Status,
			&item.AdminReply,
			&repliedBy,
			&repliedAt,
			&item.CreatedAt,
			&item.UpdatedAt,
		); err != nil {
			return nil, 0, err
		}
		if repliedBy.Valid {
			v := repliedBy.Int64
			item.RepliedBy = &v
		}
		if repliedAt.Valid {
			t := repliedAt.Time
			item.RepliedAt = &t
		}
		items = append(items, item)
	}
	return items, total, rows.Err()
}

func (r *feedbackRepository) UpdateAdminReply(ctx context.Context, id int64, status, adminReply string, repliedBy int64) (*service.UserFeedback, error) {
	var item service.UserFeedback
	var repBy sql.NullInt64
	var repAt sql.NullTime
	err := r.db.QueryRowContext(
		ctx,
		`UPDATE user_feedbacks
		 SET status = $2,
		     admin_reply = $3,
		     replied_by = CASE WHEN $3 <> '' THEN $4 ELSE replied_by END,
		     replied_at = CASE WHEN $3 <> '' THEN NOW() ELSE replied_at END,
		     updated_at = NOW()
		 WHERE id = $1
		 RETURNING id, user_id, source, category, content, app_version, os_info, status, admin_reply, replied_by, replied_at, created_at, updated_at`,
		id,
		status,
		adminReply,
		repliedBy,
	).Scan(
		&item.ID,
		&item.UserID,
		&item.Source,
		&item.Category,
		&item.Content,
		&item.AppVersion,
		&item.OSInfo,
		&item.Status,
		&item.AdminReply,
		&repBy,
		&repAt,
		&item.CreatedAt,
		&item.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if repBy.Valid {
		v := repBy.Int64
		item.RepliedBy = &v
	}
	if repAt.Valid {
		t := repAt.Time
		item.RepliedAt = &t
	}
	return &item, nil
}
