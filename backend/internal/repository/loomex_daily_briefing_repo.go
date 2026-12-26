package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *loomexAgentRepository) UpsertDailyBriefing(ctx context.Context, b *service.LoomexDailyBriefing) error {
	if r == nil || r.db == nil || b == nil {
		return nil
	}
	itemsBytes, err := json.Marshal(b.Items)
	if err != nil {
		itemsBytes = []byte("[]")
	}
	tagsBytes, err := json.Marshal(b.Tags)
	if err != nil {
		tagsBytes = []byte("[]")
	}
	now := time.Now().UTC()
	publishedAt := b.PublishedAt
	if publishedAt.IsZero() {
		publishedAt = now
	}
	status := b.Status
	if status == "" {
		status = "published"
	}

	return r.db.QueryRowContext(
		ctx,
		`INSERT INTO agent_daily_briefings (
			briefing_date, title, overview, content_markdown, items_json, tags_json,
			raw_count, selected_count, model_used, prompt_tokens, completion_tokens,
			status, published_at, created_at, updated_at
		) VALUES ($1::date, $2, $3, $4, $5::jsonb, $6::jsonb, $7, $8, $9, $10, $11, $12, $13, $14, $14)
		ON CONFLICT (briefing_date) DO UPDATE SET
			title = EXCLUDED.title,
			overview = EXCLUDED.overview,
			content_markdown = EXCLUDED.content_markdown,
			items_json = EXCLUDED.items_json,
			tags_json = EXCLUDED.tags_json,
			raw_count = EXCLUDED.raw_count,
			selected_count = EXCLUDED.selected_count,
			model_used = EXCLUDED.model_used,
			prompt_tokens = EXCLUDED.prompt_tokens,
			completion_tokens = EXCLUDED.completion_tokens,
			status = EXCLUDED.status,
			published_at = EXCLUDED.published_at,
			updated_at = EXCLUDED.updated_at
		RETURNING id, created_at, updated_at`,
		b.BriefingDate,
		b.Title,
		b.Overview,
		b.ContentMarkdown,
		string(itemsBytes),
		string(tagsBytes),
		b.RawCount,
		b.SelectedCount,
		b.ModelUsed,
		b.PromptTokens,
		b.CompletionTokens,
		status,
		publishedAt,
		now,
	).Scan(&b.ID, &b.CreatedAt, &b.UpdatedAt)
}

func (r *loomexAgentRepository) ListDailyBriefings(
	ctx context.Context,
	userID int64,
	limit int,
	includeDraft bool,
) ([]service.LoomexDailyBriefing, error) {
	if r == nil || r.db == nil {
		return []service.LoomexDailyBriefing{}, nil
	}
	if limit <= 0 {
		limit = 14
	}
	if limit > 60 {
		limit = 60
	}

	var (
		rows *sql.Rows
		err  error
	)
	if userID > 0 {
		rows, err = r.db.QueryContext(
			ctx,
			`SELECT
				b.id,
				TO_CHAR(b.briefing_date, 'YYYY-MM-DD') AS briefing_date,
				b.title,
				b.overview,
				b.content_markdown,
				b.items_json,
				b.tags_json,
				b.raw_count,
				b.selected_count,
				b.model_used,
				b.prompt_tokens,
				b.completion_tokens,
				b.status,
				b.published_at,
				b.created_at,
				b.updated_at,
				rd.read_at
			FROM agent_daily_briefings b
			LEFT JOIN agent_daily_briefing_reads rd
				ON rd.briefing_id = b.id AND rd.user_id = $1
			WHERE ($2::boolean OR b.status = 'published')
			ORDER BY b.briefing_date DESC
			LIMIT $3`,
			userID,
			includeDraft,
			limit,
		)
	} else {
		rows, err = r.db.QueryContext(
			ctx,
			`SELECT
				b.id,
				TO_CHAR(b.briefing_date, 'YYYY-MM-DD') AS briefing_date,
				b.title,
				b.overview,
				b.content_markdown,
				b.items_json,
				b.tags_json,
				b.raw_count,
				b.selected_count,
				b.model_used,
				b.prompt_tokens,
				b.completion_tokens,
				b.status,
				b.published_at,
				b.created_at,
				b.updated_at,
				NULL::timestamptz AS read_at
			FROM agent_daily_briefings b
			WHERE ($1::boolean OR b.status = 'published')
			ORDER BY b.briefing_date DESC
			LIMIT $2`,
			includeDraft,
			limit,
		)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.LoomexDailyBriefing, 0, limit)
	for rows.Next() {
		var (
			item       service.LoomexDailyBriefing
			itemsRaw   []byte
			tagsRaw    []byte
			readAtNull sql.NullTime
		)
		if scanErr := rows.Scan(
			&item.ID,
			&item.BriefingDate,
			&item.Title,
			&item.Overview,
			&item.ContentMarkdown,
			&itemsRaw,
			&tagsRaw,
			&item.RawCount,
			&item.SelectedCount,
			&item.ModelUsed,
			&item.PromptTokens,
			&item.CompletionTokens,
			&item.Status,
			&item.PublishedAt,
			&item.CreatedAt,
			&item.UpdatedAt,
			&readAtNull,
		); scanErr != nil {
			return nil, scanErr
		}
		if len(itemsRaw) > 0 {
			_ = json.Unmarshal(itemsRaw, &item.Items)
		}
		if item.Items == nil {
			item.Items = []service.LoomexBriefingItem{}
		}
		if len(tagsRaw) > 0 {
			_ = json.Unmarshal(tagsRaw, &item.Tags)
		}
		if item.Tags == nil {
			item.Tags = []string{}
		}
		if readAtNull.Valid {
			t := readAtNull.Time.UTC()
			item.ReadAt = &t
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *loomexAgentRepository) HasBriefingForDate(ctx context.Context, dateStr string) (bool, error) {
	if r == nil || r.db == nil {
		return false, nil
	}
	var exists bool
	err := r.db.QueryRowContext(
		ctx,
		`SELECT EXISTS(SELECT 1 FROM agent_daily_briefings WHERE briefing_date = $1::date)`,
		dateStr,
	).Scan(&exists)
	return exists, err
}

func (r *loomexAgentRepository) MarkDailyBriefingRead(ctx context.Context, briefingID, userID int64) error {
	if r == nil || r.db == nil || briefingID <= 0 || userID <= 0 {
		return nil
	}
	_, err := r.db.ExecContext(
		ctx,
		`INSERT INTO agent_daily_briefing_reads (briefing_id, user_id, read_at)
		 VALUES ($1, $2, NOW())
		 ON CONFLICT (briefing_id, user_id) DO NOTHING`,
		briefingID,
		userID,
	)
	return err
}

func (r *loomexAgentRepository) MarkAllDailyBriefingsRead(ctx context.Context, userID int64) error {
	if r == nil || r.db == nil || userID <= 0 {
		return nil
	}
	_, err := r.db.ExecContext(
		ctx,
		`INSERT INTO agent_daily_briefing_reads (briefing_id, user_id, read_at)
		 SELECT id, $1, NOW()
		 FROM agent_daily_briefings
		 WHERE status = 'published'
		 ON CONFLICT (briefing_id, user_id) DO NOTHING`,
		userID,
	)
	return err
}

func (r *loomexAgentRepository) DeleteDailyBriefing(ctx context.Context, id int64) error {
	if r == nil || r.db == nil || id <= 0 {
		return nil
	}
	res, err := r.db.ExecContext(ctx, `DELETE FROM agent_daily_briefings WHERE id = $1`, id)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return service.ErrLoomexBriefingNotFound
	}
	return nil
}

func (r *loomexAgentRepository) PruneOldDailyBriefings(ctx context.Context, retentionDays int) error {
	if r == nil || r.db == nil || retentionDays <= 0 {
		return nil
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays).Format("2006-01-02")
	_, err := r.db.ExecContext(
		ctx,
		`DELETE FROM agent_daily_briefings WHERE briefing_date < $1::date`,
		cutoff,
	)
	return err
}
