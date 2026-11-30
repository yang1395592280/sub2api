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
