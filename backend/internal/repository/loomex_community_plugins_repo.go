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

func (r *loomexAgentRepository) CountUserCommunityPublishesToday(ctx context.Context, userID int64, since time.Time) (int, error) {
	if r == nil || r.db == nil || userID <= 0 {
		return 0, nil
	}
	var cnt int
	err := r.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM loomex_community_plugins WHERE author_user_id = $1 AND updated_at >= $2`,
		userID,
		since,
	).Scan(&cnt)
	return cnt, err
}

func (r *loomexAgentRepository) LookupAuthorDisplay(ctx context.Context, userID int64) (string, error) {
	if r == nil || r.db == nil || userID <= 0 {
		return "社区开发者", nil
	}
	var username, email string
	err := r.db.QueryRowContext(
		ctx,
		`SELECT COALESCE(username, ''), COALESCE(email, '') FROM users WHERE id = $1`,
		userID,
	).Scan(&username, &email)
	if err != nil {
		return "社区开发者", err
	}
	if strings.TrimSpace(username) != "" {
		return strings.TrimSpace(username), nil
	}
	if at := strings.Index(email, "@"); at > 0 {
		return maskInviteEmail(email), nil
	}
	return fmt.Sprintf("用户#%d", userID), nil
}

const communityPluginSelectCols = `
	p.id, p.slug, p.author_user_id, p.author_name, COALESCE(u.email, ''),
	p.name, p.description, p.category, p.tier, p.source_kind,
	p.git_url, p.git_ref, p.git_subpath, p.latest_version,
	p.archive_format, p.archive_path, TRIM(p.archive_sha256), p.archive_size_bytes, p.file_count,
	p.manifest_json, p.permissions, p.tags,
	p.has_executable_code, p.has_service, p.has_panel,
	p.status, p.ban_reason, p.downloads_count, p.report_count, p.featured,
	p.created_at, p.updated_at
`

func scanCommunityPlugin(scanner interface{ Scan(...any) error }, includeAuthorEmail bool) (*service.CommunityPlugin, error) {
	var p service.CommunityPlugin
	var authorEmail string
	var manifestBytes, permsBytes, tagsBytes []byte
	if err := scanner.Scan(
		&p.ID, &p.Slug, &p.AuthorUserID, &p.AuthorName, &authorEmail,
		&p.Name, &p.Description, &p.Category, &p.Tier, &p.SourceKind,
		&p.GitURL, &p.GitRef, &p.GitSubpath, &p.LatestVersion,
		&p.ArchiveFormat, &p.ArchivePath, &p.ArchiveSHA256, &p.ArchiveSizeBytes, &p.FileCount,
		&manifestBytes, &permsBytes, &tagsBytes,
		&p.HasExecutableCode, &p.HasService, &p.HasPanel,
		&p.Status, &p.BanReason, &p.DownloadsCount, &p.ReportCount, &p.Featured,
		&p.CreatedAt, &p.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if includeAuthorEmail {
		p.AuthorEmail = authorEmail
	}
	if len(manifestBytes) > 0 {
		p.ManifestJSON = json.RawMessage(manifestBytes)
	}
	p.Permissions = []string{}
	_ = json.Unmarshal(permsBytes, &p.Permissions)
	p.Tags = []string{}
	_ = json.Unmarshal(tagsBytes, &p.Tags)
	return &p, nil
}

func (r *loomexAgentRepository) GetCommunityPluginBySlug(ctx context.Context, slug string) (*service.CommunityPlugin, error) {
	if r == nil || r.db == nil || slug == "" {
		return nil, service.ErrCommunityPluginNotFound
	}
	row := r.db.QueryRowContext(
		ctx,
		`SELECT `+communityPluginSelectCols+`
		 FROM loomex_community_plugins p
		 LEFT JOIN users u ON u.id = p.author_user_id
		 WHERE p.slug = $1 LIMIT 1`,
		slug,
	)
	p, err := scanCommunityPlugin(row, false)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrCommunityPluginNotFound
	}
	return p, err
}

func (r *loomexAgentRepository) GetCommunityPluginByID(ctx context.Context, id int64) (*service.CommunityPlugin, error) {
	if r == nil || r.db == nil || id <= 0 {
		return nil, service.ErrCommunityPluginNotFound
	}
	row := r.db.QueryRowContext(
		ctx,
		`SELECT `+communityPluginSelectCols+`
		 FROM loomex_community_plugins p
		 LEFT JOIN users u ON u.id = p.author_user_id
		 WHERE p.id = $1 LIMIT 1`,
		id,
	)
	p, err := scanCommunityPlugin(row, true)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrCommunityPluginNotFound
	}
	return p, err
}

func (r *loomexAgentRepository) UpsertCommunityPlugin(ctx context.Context, p *service.CommunityPlugin) (*service.CommunityPlugin, error) {
	if r == nil || r.db == nil || p == nil {
		return nil, service.ErrCommunityPluginInvalid
	}
	permsJSON, _ := json.Marshal(p.Permissions)
	tagsJSON, _ := json.Marshal(p.Tags)
	manifestRaw := string(p.ManifestJSON)
	if strings.TrimSpace(manifestRaw) == "" {
		manifestRaw = "{}"
	}

	var id int64
	err := r.db.QueryRowContext(
		ctx,
		`INSERT INTO loomex_community_plugins (
			slug, author_user_id, author_name, name, description, category, tier, source_kind,
			git_url, git_ref, git_subpath, latest_version,
			archive_format, archive_path, archive_sha256, archive_size_bytes, file_count,
			manifest_json, permissions, tags, has_executable_code, has_service, has_panel,
			status, created_at, updated_at
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,
			$9,$10,$11,$12,
			$13,$14,$15,$16,$17,
			$18::jsonb,$19::jsonb,$20::jsonb,$21,$22,$23,
			$24,NOW(),NOW()
		)
		ON CONFLICT (slug) DO UPDATE SET
			author_name = EXCLUDED.author_name,
			name = EXCLUDED.name,
			description = EXCLUDED.description,
			category = EXCLUDED.category,
			tier = EXCLUDED.tier,
			source_kind = EXCLUDED.source_kind,
			git_url = EXCLUDED.git_url,
			git_ref = EXCLUDED.git_ref,
			git_subpath = EXCLUDED.git_subpath,
			latest_version = EXCLUDED.latest_version,
			archive_format = EXCLUDED.archive_format,
			archive_path = EXCLUDED.archive_path,
			archive_sha256 = EXCLUDED.archive_sha256,
			archive_size_bytes = EXCLUDED.archive_size_bytes,
			file_count = EXCLUDED.file_count,
			manifest_json = EXCLUDED.manifest_json,
			permissions = EXCLUDED.permissions,
			tags = EXCLUDED.tags,
			has_executable_code = EXCLUDED.has_executable_code,
			has_service = EXCLUDED.has_service,
			has_panel = EXCLUDED.has_panel,
			status = CASE WHEN loomex_community_plugins.status = 'banned' THEN 'banned' ELSE EXCLUDED.status END,
			updated_at = NOW()
		RETURNING id`,
		p.Slug, p.AuthorUserID, p.AuthorName, p.Name, p.Description, p.Category, p.Tier, p.SourceKind,
		p.GitURL, p.GitRef, p.GitSubpath, p.LatestVersion,
		p.ArchiveFormat, p.ArchivePath, p.ArchiveSHA256, p.ArchiveSizeBytes, p.FileCount,
		manifestRaw, string(permsJSON), string(tagsJSON), p.HasExecutableCode, p.HasService, p.HasPanel,
		p.Status,
	).Scan(&id)
	if err != nil {
		return nil, err
	}
	return r.GetCommunityPluginBySlug(ctx, p.Slug)
}

func (r *loomexAgentRepository) ListCommunityPlugins(
	ctx context.Context,
	filter service.CommunityPluginListFilter,
	publicOnly bool,
) ([]service.CommunityPlugin, int64, error) {
	if r == nil || r.db == nil {
		return []service.CommunityPlugin{}, 0, nil
	}
	where := make([]string, 0, 4)
	args := make([]any, 0, 6)
	idx := 1

	if publicOnly {
		where = append(where, "p.status = 'published'")
	} else if st := strings.TrimSpace(filter.Status); st != "" && st != "all" {
		where = append(where, fmt.Sprintf("p.status = $%d", idx))
		args = append(args, st)
		idx++
	}
	if cat := strings.TrimSpace(filter.Category); cat != "" && cat != "all" {
		where = append(where, fmt.Sprintf("p.category = $%d", idx))
		args = append(args, cat)
		idx++
	}
	if tier := strings.ToUpper(strings.TrimSpace(filter.Tier)); tier == "L1" || tier == "L2" || tier == "L3" {
		where = append(where, fmt.Sprintf("p.tier = $%d", idx))
		args = append(args, tier)
		idx++
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := "%" + kw + "%"
		where = append(where, fmt.Sprintf("(p.name ILIKE $%d OR p.slug ILIKE $%d OR p.description ILIKE $%d OR p.author_name ILIKE $%d)", idx, idx, idx, idx))
		args = append(args, like)
		idx++
	}

	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "WHERE " + strings.Join(where, " AND ")
	}

	var total int64
	if err := r.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM loomex_community_plugins p `+whereSQL,
		args...,
	).Scan(&total); err != nil {
		return nil, 0, err
	}

	orderSQL := "ORDER BY p.featured DESC, p.downloads_count DESC, p.updated_at DESC"
	if strings.EqualFold(strings.TrimSpace(filter.Sort), "latest") {
		orderSQL = "ORDER BY p.featured DESC, p.updated_at DESC"
	} else if !publicOnly && strings.EqualFold(strings.TrimSpace(filter.Sort), "reports") {
		orderSQL = "ORDER BY p.report_count DESC, p.updated_at DESC"
	}

	offset := (filter.Page - 1) * filter.PageSize
	queryArgs := append(append([]any{}, args...), filter.PageSize, offset)
	rows, err := r.db.QueryContext(
		ctx,
		fmt.Sprintf(`SELECT `+communityPluginSelectCols+`
			FROM loomex_community_plugins p
			LEFT JOIN users u ON u.id = p.author_user_id
			%s %s LIMIT $%d OFFSET $%d`, whereSQL, orderSQL, idx, idx+1),
		queryArgs...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]service.CommunityPlugin, 0)
	for rows.Next() {
		item, scanErr := scanCommunityPlugin(rows, !publicOnly)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		items = append(items, *item)
	}
	return items, total, rows.Err()
}

func (r *loomexAgentRepository) ListUserCommunityPlugins(ctx context.Context, userID int64) ([]service.CommunityPlugin, error) {
	if r == nil || r.db == nil || userID <= 0 {
		return []service.CommunityPlugin{}, nil
	}
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT `+communityPluginSelectCols+`
		 FROM loomex_community_plugins p
		 LEFT JOIN users u ON u.id = p.author_user_id
		 WHERE p.author_user_id = $1
		 ORDER BY p.updated_at DESC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]service.CommunityPlugin, 0)
	for rows.Next() {
		item, scanErr := scanCommunityPlugin(rows, false)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *loomexAgentRepository) IncrementCommunityPluginDownloads(ctx context.Context, slug string) error {
	if r == nil || r.db == nil || slug == "" {
		return nil
	}
	_, err := r.db.ExecContext(
		ctx,
		`UPDATE loomex_community_plugins SET downloads_count = downloads_count + 1 WHERE slug = $1`,
		slug,
	)
	return err
}

func (r *loomexAgentRepository) UnlistUserCommunityPlugin(ctx context.Context, slug string, userID int64) error {
	if r == nil || r.db == nil {
		return service.ErrCommunityPluginNotFound
	}
	res, err := r.db.ExecContext(
		ctx,
		`UPDATE loomex_community_plugins
		 SET status = 'unlisted', updated_at = NOW()
		 WHERE slug = $1 AND author_user_id = $2 AND status <> 'banned'`,
		slug,
		userID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return service.ErrCommunityPluginNotFound
	}
	return nil
}

func (r *loomexAgentRepository) CreateCommunityPluginReport(ctx context.Context, pluginID, reporterUserID int64, reason string) error {
	if r == nil || r.db == nil {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if _, err = tx.ExecContext(
		ctx,
		`INSERT INTO loomex_community_plugin_reports (plugin_id, reporter_user_id, reason, status, created_at)
		 VALUES ($1, $2, $3, 'open', NOW())`,
		pluginID, reporterUserID, reason,
	); err != nil {
		return err
	}
	if _, err = tx.ExecContext(
		ctx,
		`UPDATE loomex_community_plugins SET report_count = report_count + 1, updated_at = NOW() WHERE id = $1`,
		pluginID,
	); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *loomexAgentRepository) ListCommunityPluginReports(ctx context.Context, pluginID int64) ([]service.CommunityPluginReport, error) {
	if r == nil || r.db == nil || pluginID <= 0 {
		return []service.CommunityPluginReport{}, nil
	}
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT r.id, r.plugin_id, r.reporter_user_id, COALESCE(u.email, ''), r.reason, r.status, r.created_at
		 FROM loomex_community_plugin_reports r
		 LEFT JOIN users u ON u.id = r.reporter_user_id
		 WHERE r.plugin_id = $1
		 ORDER BY r.created_at DESC
		 LIMIT 50`,
		pluginID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]service.CommunityPluginReport, 0)
	for rows.Next() {
		var rep service.CommunityPluginReport
		if scanErr := rows.Scan(
			&rep.ID, &rep.PluginID, &rep.ReporterUserID, &rep.ReporterEmail,
			&rep.Reason, &rep.Status, &rep.CreatedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		items = append(items, rep)
	}
	return items, rows.Err()
}

func (r *loomexAgentRepository) UpdateCommunityPluginAdminStatus(
	ctx context.Context,
	pluginID int64,
	status, banReason string,
	featured *bool,
) (*service.CommunityPlugin, error) {
	if r == nil || r.db == nil || pluginID <= 0 {
		return nil, service.ErrCommunityPluginNotFound
	}
	sets := []string{"updated_at = NOW()"}
	args := make([]any, 0, 4)
	idx := 1
	if status != "" {
		sets = append(sets, fmt.Sprintf("status = $%d", idx))
		args = append(args, status)
		idx++
		sets = append(sets, fmt.Sprintf("ban_reason = $%d", idx))
		if status == service.CommunityPluginStatusBanned {
			args = append(args, banReason)
		} else {
			args = append(args, "")
		}
		idx++
	}
	if featured != nil {
		sets = append(sets, fmt.Sprintf("featured = $%d", idx))
		args = append(args, *featured)
		idx++
	}
	args = append(args, pluginID)
	res, err := r.db.ExecContext(
		ctx,
		fmt.Sprintf(`UPDATE loomex_community_plugins SET %s WHERE id = $%d`, strings.Join(sets, ", "), idx),
		args...,
	)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, service.ErrCommunityPluginNotFound
	}
	return r.GetCommunityPluginByID(ctx, pluginID)
}
