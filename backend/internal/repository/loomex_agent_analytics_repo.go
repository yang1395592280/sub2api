package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Compile-time check that *loomexAgentRepository implements service.LoomexAgentAnalyticsRepository.
var _ service.LoomexAgentAnalyticsRepository = (*loomexAgentRepository)(nil)

// ── Phase 1: Online Snapshots & Device Assets ──

func (r *loomexAgentRepository) SaveOnlineSnapshot(ctx context.Context, snap service.LoomexAgentOnlineSnapshot) error {
	if r == nil || r.db == nil {
		return nil
	}
	if snap.SampledAt.IsZero() {
		snap.SampledAt = time.Now().UTC()
	}
	platRaw, _ := json.Marshal(snap.PlatformJSON)
	if len(platRaw) == 0 || string(platRaw) == "null" {
		platRaw = []byte("{}")
	}
	verRaw, _ := json.Marshal(snap.VersionJSON)
	if len(verRaw) == 0 || string(verRaw) == "null" {
		verRaw = []byte("{}")
	}
	_, err := r.db.ExecContext(
		ctx,
		`INSERT INTO agent_online_snapshots (
			sampled_at, online_users, online_devices, ws_pc_count, ws_mobile_count, platform_json, version_json
		) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb)`,
		snap.SampledAt,
		snap.OnlineUsers,
		snap.OnlineDevices,
		snap.WSPCCount,
		snap.WSMobileCount,
		string(platRaw),
		string(verRaw),
	)
	return err
}

func (r *loomexAgentRepository) ListOnlineSnapshots(ctx context.Context, since time.Time, limit int) ([]service.LoomexAgentOnlineSnapshot, error) {
	out := make([]service.LoomexAgentOnlineSnapshot, 0)
	if r == nil || r.db == nil {
		return out, nil
	}
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT sampled_at, online_users, online_devices, ws_pc_count, ws_mobile_count, platform_json
		 FROM (
			SELECT sampled_at, online_users, online_devices, ws_pc_count, ws_mobile_count, platform_json
			FROM agent_online_snapshots
			WHERE sampled_at >= $1
			ORDER BY sampled_at DESC
			LIMIT $2
		 ) sub
		 ORDER BY sampled_at ASC`,
		since,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item service.LoomexAgentOnlineSnapshot
		var platBytes []byte
		if err := rows.Scan(
			&item.SampledAt,
			&item.OnlineUsers,
			&item.OnlineDevices,
			&item.WSPCCount,
			&item.WSMobileCount,
			&platBytes,
		); err != nil {
			return nil, err
		}
		if len(platBytes) > 0 {
			var plat map[string]int
			if json.Unmarshal(platBytes, &plat) == nil && len(plat) > 0 {
				item.PlatformJSON = plat
				mobileCnt := 0
				for k, v := range plat {
					if service.IsMobileLoomexAgentOS(k) {
						mobileCnt += v
					}
				}
				item.MobileOnlineDevices = mobileCnt
			}
		}
		if item.WSMobileCount > item.MobileOnlineDevices {
			item.MobileOnlineDevices = item.WSMobileCount
		}
		desktopCnt := item.OnlineDevices - item.MobileOnlineDevices
		if desktopCnt < 0 {
			desktopCnt = 0
		}
		item.DesktopOnlineDevices = desktopCnt
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *loomexAgentRepository) GetAllTimeMobileOnlinePeak(ctx context.Context) (int, *time.Time, error) {
	if r == nil || r.db == nil {
		return 0, nil, nil
	}
	var peak int
	var sampledAt time.Time
	err := r.db.QueryRowContext(
		ctx,
		`SELECT
			GREATEST(
				ws_mobile_count,
				COALESCE((platform_json->>'ios')::int, 0) + COALESCE((platform_json->>'android')::int, 0)
			) AS mobile_cnt,
			sampled_at
		 FROM agent_online_snapshots
		 ORDER BY mobile_cnt DESC, sampled_at DESC
		 LIMIT 1`,
	).Scan(&peak, &sampledAt)
	if err != nil {
		return 0, nil, nil
	}
	if peak <= 0 {
		return 0, nil, nil
	}
	t := sampledAt.UTC()
	return peak, &t, nil
}

func (r *loomexAgentRepository) CleanupOldOnlineSnapshots(ctx context.Context, olderThan time.Time) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM agent_online_snapshots WHERE sampled_at < $1`, olderThan)
	return err
}

func (r *loomexAgentRepository) GetDeviceAssetSummary(ctx context.Context, now time.Time) (service.LoomexAgentDeviceAssetSummary, error) {
	summary := service.LoomexAgentDeviceAssetSummary{
		OSArchBreakdown:    make(map[string]int),
		VersionAll7d:       make(map[string]int),
		MobileOSBreakdown:  make(map[string]int),
		MobileVersionAll7d: make(map[string]int),
	}
	if r == nil || r.db == nil {
		return summary, nil
	}
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	ago7d := now.AddDate(0, 0, -7)
	ago14d := now.AddDate(0, 0, -14)
	ago30d := now.AddDate(0, 0, -30)

	if err := r.db.QueryRowContext(
		ctx,
		`SELECT
			COUNT(*) AS total_devices,
			COUNT(DISTINCT user_id) AS total_users,
			COUNT(*) FILTER (WHERE created_at >= $1) AS new_today,
			COUNT(*) FILTER (WHERE created_at >= $2) AS new_7d,
			COUNT(*) FILTER (WHERE last_seen_at >= $2) AS active_7d,
			COUNT(*) FILTER (WHERE last_seen_at >= $4) AS active_30d,
			COUNT(*) FILTER (WHERE last_seen_at < $3) AS dormant_14d
		 FROM agent_devices`,
		todayStart,
		ago7d,
		ago14d,
		ago30d,
	).Scan(
		&summary.TotalDevices,
		&summary.TotalUsers,
		&summary.NewDevicesToday,
		&summary.NewDevices7d,
		&summary.ActiveDevices7d,
		&summary.ActiveDevices30d,
		&summary.DormantDevices14d,
	); err != nil {
		return summary, err
	}

	// OS / Arch breakdown across 30d active devices (fallback all if none)
	osRows, err := r.db.QueryContext(
		ctx,
		`SELECT
			COALESCE(NULLIF(LOWER(TRIM(os)), ''), 'unknown') || '/' || COALESCE(NULLIF(LOWER(TRIM(arch)), ''), 'unknown') AS os_arch,
			COUNT(*) AS cnt
		 FROM agent_devices
		 WHERE last_seen_at >= $1
		 GROUP BY 1
		 ORDER BY cnt DESC
		 LIMIT 16`,
		ago30d,
	)
	if err == nil {
		defer osRows.Close()
		for osRows.Next() {
			var k string
			var cnt int
			if osRows.Scan(&k, &cnt) == nil {
				summary.OSArchBreakdown[k] = cnt
			}
		}
	}

	verRows, err := r.db.QueryContext(
		ctx,
		`SELECT
			COALESCE(NULLIF(TRIM(app_version), ''), 'unknown') AS ver,
			COUNT(*) AS cnt
		 FROM agent_devices
		 WHERE last_seen_at >= $1
		 GROUP BY 1
		 ORDER BY cnt DESC
		 LIMIT 20`,
		ago7d,
	)
	if err == nil {
		defer verRows.Close()
		for verRows.Next() {
			var k string
			var cnt int
			if verRows.Scan(&k, &cnt) == nil {
				summary.VersionAll7d[k] = cnt
			}
		}
	}

	// Mobile app historical & active asset breakdown (ios / android)
	_ = r.db.QueryRowContext(
		ctx,
		`SELECT
			COUNT(*) AS total_devices,
			COUNT(DISTINCT user_id) AS total_users,
			COUNT(*) FILTER (WHERE created_at >= $1) AS new_today,
			COUNT(*) FILTER (WHERE created_at >= $2) AS new_7d,
			COUNT(*) FILTER (WHERE last_seen_at >= $1) AS active_today_devices,
			COUNT(DISTINCT user_id) FILTER (WHERE last_seen_at >= $1) AS active_today_users,
			COUNT(*) FILTER (WHERE last_seen_at >= $2) AS active_7d_devices,
			COUNT(DISTINCT user_id) FILTER (WHERE last_seen_at >= $2) AS active_7d_users,
			COUNT(*) FILTER (WHERE last_seen_at >= $3) AS active_30d_devices,
			COUNT(DISTINCT user_id) FILTER (WHERE last_seen_at >= $3) AS active_30d_users
		 FROM agent_devices
		 WHERE LOWER(TRIM(os)) IN ('ios', 'android')`,
		todayStart,
		ago7d,
		ago30d,
	).Scan(
		&summary.MobileTotalDevices,
		&summary.MobileTotalUsers,
		&summary.MobileNewDevicesToday,
		&summary.MobileNewDevices7d,
		&summary.MobileActiveDevicesToday,
		&summary.MobileActiveUsersToday,
		&summary.MobileActiveDevices7d,
		&summary.MobileActiveUsers7d,
		&summary.MobileActiveDevices30d,
		&summary.MobileActiveUsers30d,
	)

	mOsRows, err := r.db.QueryContext(
		ctx,
		`SELECT LOWER(TRIM(os)) AS os_name, COUNT(*) AS cnt
		 FROM agent_devices
		 WHERE LOWER(TRIM(os)) IN ('ios', 'android')
		 GROUP BY 1`,
	)
	if err == nil {
		defer mOsRows.Close()
		for mOsRows.Next() {
			var k string
			var cnt int
			if mOsRows.Scan(&k, &cnt) == nil {
				summary.MobileOSBreakdown[k] = cnt
			}
		}
	}

	mVerRows, err := r.db.QueryContext(
		ctx,
		`SELECT COALESCE(NULLIF(TRIM(app_version), ''), 'unknown') AS ver, COUNT(*) AS cnt
		 FROM agent_devices
		 WHERE LOWER(TRIM(os)) IN ('ios', 'android') AND last_seen_at >= $1
		 GROUP BY 1
		 ORDER BY cnt DESC
		 LIMIT 12`,
		ago7d,
	)
	if err == nil {
		defer mVerRows.Close()
		for mVerRows.Next() {
			var k string
			var cnt int
			if mVerRows.Scan(&k, &cnt) == nil {
				summary.MobileVersionAll7d[k] = cnt
			}
		}
	}

	return summary, nil
}

func (r *loomexAgentRepository) ListAllDevicesAdmin(
	ctx context.Context,
	filter service.LoomexAgentAdminDeviceFilter,
	onlineKeys map[string]bool,
) ([]service.LoomexAgentAdminDeviceItem, int64, error) {
	if r == nil || r.db == nil {
		return []service.LoomexAgentAdminDeviceItem{}, 0, nil
	}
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

	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := "%" + kw + "%"
		whereParts = append(whereParts, fmt.Sprintf(
			"(COALESCE(u.email, '') ILIKE $%d OR COALESCE(u.username, '') ILIKE $%d OR d.device_name ILIKE $%d OR d.device_id ILIKE $%d OR d.last_ip ILIKE $%d)",
			argIdx, argIdx, argIdx, argIdx, argIdx,
		))
		args = append(args, like)
		argIdx++
	}
	if osVal := strings.ToLower(strings.TrimSpace(filter.OS)); osVal != "" {
		whereParts = append(whereParts, fmt.Sprintf("LOWER(d.os) = $%d", argIdx))
		args = append(args, osVal)
		argIdx++
	}
	if ver := strings.TrimSpace(filter.Version); ver != "" {
		whereParts = append(whereParts, fmt.Sprintf("d.app_version = $%d", argIdx))
		args = append(args, ver)
		argIdx++
	}
	if filter.OnlineOnly {
		if len(onlineKeys) == 0 {
			return []service.LoomexAgentAdminDeviceItem{}, 0, nil
		}
		keyList := make([]string, 0, len(onlineKeys))
		for k := range onlineKeys {
			keyList = append(keyList, k)
		}
		placeholders := make([]string, 0, len(keyList))
		for _, k := range keyList {
			placeholders = append(placeholders, fmt.Sprintf("$%d", argIdx))
			args = append(args, k)
			argIdx++
		}
		whereParts = append(whereParts, fmt.Sprintf("(d.user_id::text || ':' || d.device_id) IN (%s)", strings.Join(placeholders, ",")))
	}

	whereClause := ""
	if len(whereParts) > 0 {
		whereClause = " WHERE " + strings.Join(whereParts, " AND ")
	}

	var total int64
	countSQL := `SELECT COUNT(*) FROM agent_devices d LEFT JOIN users u ON u.id = d.user_id` + whereClause
	if err := r.db.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	listSQL := fmt.Sprintf(
		`SELECT
			d.id, d.user_id, COALESCE(u.email, ''), COALESCE(u.username, ''),
			d.device_id, d.device_name, d.os, d.arch, d.app_version, d.last_ip,
			COALESCE(d.hardware_hash, ''), d.last_seen_at, d.created_at
		 FROM agent_devices d
		 LEFT JOIN users u ON u.id = d.user_id%s
		 ORDER BY d.last_seen_at DESC, d.id DESC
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

	items := make([]service.LoomexAgentAdminDeviceItem, 0)
	for rows.Next() {
		var it service.LoomexAgentAdminDeviceItem
		if err := rows.Scan(
			&it.ID,
			&it.UserID,
			&it.UserEmail,
			&it.Username,
			&it.DeviceID,
			&it.DeviceName,
			&it.OS,
			&it.Arch,
			&it.AppVersion,
			&it.LastIP,
			&it.HardwareHash,
			&it.LastSeenAt,
			&it.CreatedAt,
		); err != nil {
			return nil, 0, err
		}
		items = append(items, it)
	}
	return items, total, rows.Err()
}

// ── Phase 2: Growth, Retention, Funnel, Heatmap, Churn Risks & Commercial ROI ──

func (r *loomexAgentRepository) GetGrowthAnalytics(
	ctx context.Context,
	startTime, endTime time.Time,
	tzName string,
	days int,
) (*service.LoomexAgentGrowthAnalytics, error) {
	out := &service.LoomexAgentGrowthAnalytics{
		StartDate:  startTime.Format("2006-01-02"),
		EndDate:    endTime.Add(-24 * time.Hour).Format("2006-01-02"),
		Days:       days,
		Funnel:     make([]service.LoomexAgentFunnelStep, 0, 5),
		Cohorts:    make([]service.LoomexAgentRetentionCohort, 0),
		Heatmap:    make([]service.LoomexAgentHeatmapCell, 0),
		ChurnRisks: make([]service.LoomexAgentChurnRiskUser, 0),
	}
	if r == nil || r.db == nil {
		return out, nil
	}
	if strings.TrimSpace(tzName) == "" {
		tzName = resolveUsageStatsTimezone()
	}

	isAppExpr := loomexAgentRowCondition("ul")
	now := time.Now().UTC()
	ago1d := now.Add(-24 * time.Hour)
	ago7d := now.AddDate(0, 0, -7)
	ago30d := now.AddDate(0, 0, -30)

	// 1. DAU / WAU / MAU (rolling 24h / 7d / 30d based on App usage_logs)
	dauSQL := fmt.Sprintf(`
		SELECT
			COUNT(DISTINCT ul.user_id) FILTER (WHERE ul.created_at >= $1) AS dau,
			COUNT(DISTINCT ul.user_id) FILTER (WHERE ul.created_at >= $2) AS wau,
			COUNT(DISTINCT ul.user_id) AS mau
		FROM usage_logs ul
		WHERE ul.created_at >= $3 AND %s
	`, isAppExpr)
	if err := r.db.QueryRowContext(ctx, dauSQL, ago1d, ago7d, ago30d).Scan(&out.DAU, &out.WAU, &out.MAU); err != nil {
		return nil, err
	}
	if out.MAU > 0 {
		out.StickinessPct = (float64(out.DAU) / float64(out.MAU)) * 100
	}

	// New App users (first device registered in selected range)
	_ = r.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM (
			SELECT user_id, MIN(created_at) AS first_seen
			FROM agent_devices
			GROUP BY user_id
			HAVING MIN(created_at) >= $1 AND MIN(created_at) < $2
		) sub`,
		startTime,
		endTime,
	).Scan(&out.NewAppUsers)

	// 2. Site -> App Conversion Funnel within selected window
	funnelSQL := fmt.Sprintf(`
		WITH site_users AS (
			SELECT
				ul.user_id,
				SUM(ul.actual_cost) AS total_cost,
				SUM(ul.actual_cost) FILTER (WHERE %s) AS app_cost,
				COUNT(*) FILTER (WHERE %s) AS app_reqs,
				COUNT(DISTINCT DATE(ul.created_at AT TIME ZONE $3)) FILTER (WHERE %s) AS app_active_days
			FROM usage_logs ul
			WHERE ul.created_at >= $1 AND ul.created_at < $2
			GROUP BY ul.user_id
		),
		installed_users AS (
			SELECT DISTINCT user_id FROM agent_devices
		)
		SELECT
			COUNT(*) AS site_active,
			COUNT(*) FILTER (WHERE su.user_id IN (SELECT user_id FROM installed_users) OR su.app_reqs > 0) AS installed,
			COUNT(*) FILTER (WHERE su.app_reqs > 0) AS first_chat,
			COUNT(*) FILTER (WHERE su.app_active_days >= 2) AS repeat_users,
			COUNT(*) FILTER (WHERE su.app_reqs > 0 AND su.total_cost > 0 AND (COALESCE(su.app_cost, 0) / su.total_cost) >= 0.5) AS primary_users
		FROM site_users su
	`, isAppExpr, isAppExpr, isAppExpr)
	var fSite, fInstalled, fChat, fRepeat, fPrimary int64
	if err := r.db.QueryRowContext(ctx, funnelSQL, startTime, endTime, tzName).Scan(
		&fSite, &fInstalled, &fChat, &fRepeat, &fPrimary,
	); err == nil {
		pct := func(num, den int64) float64 {
			if den <= 0 {
				return 0
			}
			return (float64(num) / float64(den)) * 100
		}
		out.Funnel = []service.LoomexAgentFunnelStep{
			{Key: "site_active", Label: "全站活跃用户", Users: fSite, RatePct: 100, PrevPct: 100, SubCaption: "期间全站有 API 调用"},
			{Key: "installed", Label: "已装机 / 登录 App", Users: fInstalled, RatePct: pct(fInstalled, fSite), PrevPct: pct(fInstalled, fSite), SubCaption: "已注册客户端设备"},
			{Key: "first_chat", Label: "完成 App 对话", Users: fChat, RatePct: pct(fChat, fSite), PrevPct: pct(fChat, fInstalled), SubCaption: "通过客户端产生调用"},
			{Key: "repeat", Label: "多日复购用户", Users: fRepeat, RatePct: pct(fRepeat, fSite), PrevPct: pct(fRepeat, fChat), SubCaption: "期间至少 2 天活跃"},
			{Key: "primary", Label: "App 主力用户", Users: fPrimary, RatePct: pct(fPrimary, fSite), PrevPct: pct(fPrimary, fRepeat), SubCaption: "App 消费占比 ≥ 50%"},
		}
	}

	// 3. Weekly Cohort Retention (last 8 weeks of first-time App users)
	cohortSQL := fmt.Sprintf(`
		WITH user_app_days AS (
			SELECT
				ul.user_id,
				DATE(ul.created_at AT TIME ZONE $1) AS active_day
			FROM usage_logs ul
			WHERE ul.created_at >= NOW() - INTERVAL '95 days'
			  AND %s
			GROUP BY ul.user_id, DATE(ul.created_at AT TIME ZONE $1)
		),
		first_day AS (
			SELECT
				user_id,
				MIN(active_day) AS first_active_day,
				DATE_TRUNC('week', MIN(active_day))::date AS cohort_week
			FROM user_app_days
			GROUP BY user_id
		)
		SELECT
			TO_CHAR(f.cohort_week, 'YYYY-MM-DD') AS cohort_date,
			COUNT(DISTINCT f.user_id) AS new_users,
			COUNT(DISTINCT CASE WHEN d.active_day = f.first_active_day + 1 THEN f.user_id END) AS d1,
			COUNT(DISTINCT CASE WHEN d.active_day BETWEEN f.first_active_day + 2 AND f.first_active_day + 3 THEN f.user_id END) AS d3,
			COUNT(DISTINCT CASE WHEN d.active_day BETWEEN f.first_active_day + 4 AND f.first_active_day + 7 THEN f.user_id END) AS d7,
			COUNT(DISTINCT CASE WHEN d.active_day BETWEEN f.first_active_day + 8 AND f.first_active_day + 14 THEN f.user_id END) AS d14,
			COUNT(DISTINCT CASE WHEN d.active_day BETWEEN f.first_active_day + 15 AND f.first_active_day + 30 THEN f.user_id END) AS d30
		FROM first_day f
		LEFT JOIN user_app_days d ON d.user_id = f.user_id
		WHERE f.cohort_week >= (DATE_TRUNC('week', NOW() AT TIME ZONE $1)::date - INTERVAL '56 days')
		GROUP BY f.cohort_week
		ORDER BY f.cohort_week DESC
		LIMIT 8
	`, isAppExpr)
	if cRows, err := r.db.QueryContext(ctx, cohortSQL, tzName); err == nil {
		defer cRows.Close()
		for cRows.Next() {
			var c service.LoomexAgentRetentionCohort
			if cRows.Scan(&c.CohortDate, &c.NewUsers, &c.D1Count, &c.D3Count, &c.D7Count, &c.D14Count, &c.D30Count) == nil {
				if c.NewUsers > 0 {
					denom := float64(c.NewUsers)
					c.D1Pct = float64(c.D1Count) / denom * 100
					c.D3Pct = float64(c.D3Count) / denom * 100
					c.D7Pct = float64(c.D7Count) / denom * 100
					c.D14Pct = float64(c.D14Count) / denom * 100
					c.D30Pct = float64(c.D30Count) / denom * 100
				}
				out.Cohorts = append(out.Cohorts, c)
			}
		}
	}

	// 4. 24 x 7 Activity Heatmap (day_of_week 0=Sun..6=Sat, hour 0..23)
	heatSQL := fmt.Sprintf(`
		SELECT
			EXTRACT(DOW FROM ul.created_at AT TIME ZONE $3)::int AS dow,
			EXTRACT(HOUR FROM ul.created_at AT TIME ZONE $3)::int AS hr,
			COUNT(*) AS reqs,
			COUNT(DISTINCT ul.user_id) AS users
		FROM usage_logs ul
		WHERE ul.created_at >= $1 AND ul.created_at < $2
		  AND %s
		GROUP BY 1, 2
		ORDER BY 1, 2
	`, isAppExpr)
	if hRows, err := r.db.QueryContext(ctx, heatSQL, startTime, endTime, tzName); err == nil {
		defer hRows.Close()
		for hRows.Next() {
			var cell service.LoomexAgentHeatmapCell
			if hRows.Scan(&cell.DayOfWeek, &cell.Hour, &cell.Requests, &cell.Users) == nil {
				out.Heatmap = append(out.Heatmap, cell)
			}
		}
	}

	// 5. High-value Churn Risks: active on App in [now-17d, now-3d) with meaningful spend, silent on App in last 3d
	ago17d := now.AddDate(0, 0, -17)
	ago3d := now.AddDate(0, 0, -3)
	churnSQL := fmt.Sprintf(`
		WITH app_prev AS (
			SELECT
				ul.user_id,
				COALESCE(SUM(ul.actual_cost), 0) AS prev_cost,
				COUNT(*) AS prev_reqs,
				MAX(ul.created_at) AS last_app_at
			FROM usage_logs ul
			WHERE ul.created_at >= $1 AND ul.created_at < $2
			  AND %s
			GROUP BY ul.user_id
			HAVING COUNT(*) >= 5 OR COALESCE(SUM(ul.actual_cost), 0) >= 0.5
		),
		recent_3d AS (
			SELECT
				ul.user_id,
				COALESCE(SUM(ul.actual_cost) FILTER (WHERE %s), 0) AS recent_app_cost,
				COALESCE(SUM(ul.actual_cost) FILTER (WHERE NOT %s), 0) AS recent_other_cost
			FROM usage_logs ul
			WHERE ul.created_at >= $2
			GROUP BY ul.user_id
		)
		SELECT
			p.user_id,
			COALESCE(u.email, ''),
			COALESCE(u.username, ''),
			p.prev_cost,
			p.prev_reqs,
			COALESCE(r.recent_app_cost, 0),
			COALESCE(r.recent_other_cost, 0),
			p.last_app_at
		FROM app_prev p
		LEFT JOIN recent_3d r ON r.user_id = p.user_id
		LEFT JOIN users u ON u.id = p.user_id
		WHERE COALESCE(r.recent_app_cost, 0) = 0
		ORDER BY p.prev_cost DESC, p.prev_reqs DESC
		LIMIT 15
	`, isAppExpr, isAppExpr, isAppExpr)
	if chRows, err := r.db.QueryContext(ctx, churnSQL, ago17d, ago3d); err == nil {
		defer chRows.Close()
		for chRows.Next() {
			var u service.LoomexAgentChurnRiskUser
			if chRows.Scan(
				&u.UserID,
				&u.Email,
				&u.Username,
				&u.Prev14dCost,
				&u.Prev14dReqs,
				&u.Recent3dApp,
				&u.Recent3dOther,
				&u.LastAppSeenAt,
			) == nil {
				u.InactiveDays = int(math.Max(0, now.Sub(u.LastAppSeenAt).Hours()/24))
				u.MigratedToAPI = u.Recent3dOther > 0
				out.ChurnRisks = append(out.ChurnRisks, u)
			}
		}
	}

	return out, nil
}

// EnrichUsageAnalytics appends wallet breakdown, 8.8-fold subsidy ROI, cache hit rate / latency comparison,
// per-model performance metrics, and top-6 daily model trends onto the base usage analytics response.
func (r *loomexAgentRepository) EnrichUsageAnalytics(
	ctx context.Context,
	analytics *service.LoomexAgentUsageAnalytics,
	startTime, endTime time.Time,
	tzName string,
) error {
	if r == nil || r.db == nil || analytics == nil {
		return nil
	}
	if strings.TrimSpace(tzName) == "" {
		tzName = resolveUsageStatsTimezone()
	}

	isAppExpr := loomexAgentRowCondition("ul")
	savedExpr := loomexDiscountSavedExpr("ul")

	// 1. Wallet Cost Breakdown (Paid vs Welfare vs Subscription vs Legacy Balance)
	walletSQL := fmt.Sprintf(`
		SELECT
			COALESCE(-SUM(w.paid_delta), 0) AS paid_cost,
			COALESCE(-SUM(w.checkin_delta + w.liyu_delta + w.gift_delta), 0) AS welfare_cost,
			COALESCE(SUM(ul.actual_cost) FILTER (WHERE ul.billing_type = 1), 0) AS sub_cost,
			COALESCE(SUM(ul.actual_cost) FILTER (WHERE ul.billing_type = 0 AND w.id IS NULL), 0) AS legacy_cost
		FROM usage_logs ul
		LEFT JOIN wallet_transactions w
			ON ul.billing_type = 0
			AND w.user_id = ul.user_id
			AND w.api_key_id = ul.api_key_id
			AND w.operation_id = ul.request_id
			AND w.event_type = 'usage'
		WHERE ul.created_at >= $1 AND ul.created_at < $2
		  AND %s
	`, isAppExpr)
	var wb service.LoomexAgentWalletCostBreakdown
	if err := r.db.QueryRowContext(ctx, walletSQL, startTime, endTime).Scan(
		&wb.PaidCost, &wb.WelfareCost, &wb.SubscriptionCost, &wb.LegacyBalance,
	); err == nil {
		totalW := wb.PaidCost + wb.WelfareCost + wb.SubscriptionCost + wb.LegacyBalance
		if totalW > 0 {
			wb.PaidSharePct = ((wb.PaidCost + wb.LegacyBalance) / totalW) * 100
			wb.WelfareSharePct = (wb.WelfareCost / totalW) * 100
			wb.SubSharePct = (wb.SubscriptionCost / totalW) * 100
		}
		analytics.WalletBreakdown = wb
	}

	// 2. Efficiency Metrics: Prompt Cache Hit Rate, TTFT & Duration (App vs Non-App)
	effSQL := fmt.Sprintf(`
		SELECT
			COALESCE(SUM(ul.cache_read_tokens) FILTER (WHERE %s), 0) AS app_cache_read,
			COALESCE(SUM(ul.input_tokens + ul.cache_creation_tokens + ul.cache_read_tokens) FILTER (WHERE %s), 0) AS app_input_total,
			COALESCE(SUM(ul.cache_read_tokens) FILTER (WHERE NOT %s), 0) AS non_app_cache_read,
			COALESCE(SUM(ul.input_tokens + ul.cache_creation_tokens + ul.cache_read_tokens) FILTER (WHERE NOT %s), 0) AS non_app_input_total,
			COALESCE(AVG(ul.first_token_ms) FILTER (WHERE %s AND ul.first_token_ms > 0 AND ul.first_token_ms < 120000), 0) AS app_ttft,
			COALESCE(AVG(ul.first_token_ms) FILTER (WHERE NOT %s AND ul.first_token_ms > 0 AND ul.first_token_ms < 120000), 0) AS non_app_ttft,
			COALESCE(AVG(ul.duration_ms) FILTER (WHERE %s AND ul.duration_ms > 0 AND ul.duration_ms < 600000), 0) AS app_dur,
			COALESCE(AVG(ul.duration_ms) FILTER (WHERE NOT %s AND ul.duration_ms > 0 AND ul.duration_ms < 600000), 0) AS non_app_dur
		FROM usage_logs ul
		WHERE ul.created_at >= $1 AND ul.created_at < $2
	`, isAppExpr, isAppExpr, isAppExpr, isAppExpr, isAppExpr, isAppExpr, isAppExpr, isAppExpr)
	var eff service.LoomexAgentEfficiencyMetrics
	var nonAppCacheRead, nonAppInputTotal int64
	if err := r.db.QueryRowContext(ctx, effSQL, startTime, endTime).Scan(
		&eff.AppCacheReadTokens,
		&eff.AppInputTotalTokens,
		&nonAppCacheRead,
		&nonAppInputTotal,
		&eff.AppAvgTTFTMs,
		&eff.NonAppAvgTTFTMs,
		&eff.AppAvgDurationMs,
		&eff.NonAppAvgDurationMs,
	); err == nil {
		if eff.AppInputTotalTokens > 0 {
			eff.AppCacheHitPct = (float64(eff.AppCacheReadTokens) / float64(eff.AppInputTotalTokens)) * 100
		}
		if nonAppInputTotal > 0 {
			eff.NonAppCacheHitPct = (float64(nonAppCacheRead) / float64(nonAppInputTotal)) * 100
		}
		if analytics.Summary.AppRequests > 0 {
			eff.AppAvgCostPerRequest = analytics.Summary.AppActualCost / float64(analytics.Summary.AppRequests)
		}
		analytics.Efficiency = eff
	}

	// 3. Subsidy ROI: compare 7d pre-adoption vs 7d post-adoption daily spend for users who first used App in last 90d
	roiSQL := fmt.Sprintf(`
		WITH first_app AS (
			SELECT
				ul.user_id,
				MIN(ul.created_at) AS first_at
			FROM usage_logs ul
			WHERE ul.created_at >= NOW() - INTERVAL '90 days'
			  AND %s
			GROUP BY ul.user_id
		),
		user_window AS (
			SELECT
				fa.user_id,
				COALESCE(SUM(ul.actual_cost) FILTER (WHERE ul.created_at >= fa.first_at - INTERVAL '7 days' AND ul.created_at < fa.first_at), 0) AS before_7d,
				COALESCE(SUM(ul.actual_cost) FILTER (WHERE ul.created_at >= fa.first_at AND ul.created_at < fa.first_at + INTERVAL '7 days'), 0) AS after_7d,
				COALESCE(SUM(CASE WHEN %s AND ul.created_at >= fa.first_at AND ul.created_at < fa.first_at + INTERVAL '7 days' THEN %s ELSE 0 END), 0) AS subsidy_7d
			FROM first_app fa
			JOIN usage_logs ul
				ON ul.user_id = fa.user_id
				AND ul.created_at >= fa.first_at - INTERVAL '7 days'
				AND ul.created_at < fa.first_at + INTERVAL '7 days'
			GROUP BY fa.user_id
		)
		SELECT
			COUNT(*) AS eval_users,
			COALESCE(AVG(before_7d / 7.0), 0) AS avg_daily_before,
			COALESCE(AVG(after_7d / 7.0), 0) AS avg_daily_after,
			COALESCE(SUM(after_7d - before_7d), 0) AS inc_7d,
			COALESCE(SUM(subsidy_7d), 0) AS sub_7d
		FROM user_window
	`, isAppExpr, isAppExpr, savedExpr)
	var roi service.LoomexAgentSubsidyROI
	if err := r.db.QueryRowContext(ctx, roiSQL).Scan(
		&roi.EvaluatedUsers,
		&roi.AvgDailyCostBefore,
		&roi.AvgDailyCostAfter,
		&roi.IncrementalSpend7d,
		&roi.DiscountSubsidy7d,
	); err == nil {
		if roi.DiscountSubsidy7d > 0 {
			roi.ROIMultiplier = roi.IncrementalSpend7d / roi.DiscountSubsidy7d
		}
		if roi.AvgDailyCostBefore > 0 {
			roi.UpliftPct = ((roi.AvgDailyCostAfter - roi.AvgDailyCostBefore) / roi.AvgDailyCostBefore) * 100
		}
	}

	// Discounted vs full-price request split in selected range
	discSplitSQL := fmt.Sprintf(`
		SELECT
			COUNT(*) FILTER (WHERE (%s) > 0) AS disc_reqs,
			COUNT(*) FILTER (WHERE (%s) <= 0) AS full_reqs
		FROM usage_logs ul
		WHERE ul.created_at >= $1 AND ul.created_at < $2
		  AND %s
	`, savedExpr, savedExpr, isAppExpr)
	_ = r.db.QueryRowContext(ctx, discSplitSQL, startTime, endTime).Scan(&roi.DiscountedReqCount, &roi.FullPriceReqCount)
	if analytics.Summary.AppStandardCost > 0 {
		roi.EffectiveDiscountRt = (analytics.Summary.AppActualCost / analytics.Summary.AppStandardCost) * 100
	}
	analytics.SubsidyROI = roi

	// 4. Enrich TopModels with AvgTTFTMs, AvgDurationMs, CacheHitPct
	if len(analytics.TopModels) > 0 {
		modelPerfSQL := fmt.Sprintf(`
			SELECT
				COALESCE(NULLIF(TRIM(ul.requested_model), ''), ul.model) AS model,
				COALESCE(AVG(ul.first_token_ms) FILTER (WHERE ul.first_token_ms > 0 AND ul.first_token_ms < 120000), 0) AS avg_ttft,
				COALESCE(AVG(ul.duration_ms) FILTER (WHERE ul.duration_ms > 0 AND ul.duration_ms < 600000), 0) AS avg_dur,
				COALESCE(SUM(ul.cache_read_tokens), 0) AS cache_read,
				COALESCE(SUM(ul.input_tokens + ul.cache_creation_tokens + ul.cache_read_tokens), 0) AS input_total
			FROM usage_logs ul
			WHERE ul.created_at >= $1 AND ul.created_at < $2
			  AND %s
			GROUP BY 1
		`, isAppExpr)
		if pRows, err := r.db.QueryContext(ctx, modelPerfSQL, startTime, endTime); err == nil {
			defer pRows.Close()
			type perf struct {
				ttft, dur, cachePct float64
			}
			perfMap := make(map[string]perf)
			for pRows.Next() {
				var m string
				var ttft, dur float64
				var cRead, inTot int64
				if pRows.Scan(&m, &ttft, &dur, &cRead, &inTot) == nil {
					cp := 0.0
					if inTot > 0 {
						cp = float64(cRead) / float64(inTot) * 100
					}
					perfMap[m] = perf{ttft: ttft, dur: dur, cachePct: cp}
				}
			}
			for i := range analytics.TopModels {
				if p, ok := perfMap[analytics.TopModels[i].Model]; ok {
					analytics.TopModels[i].AvgTTFTMs = p.ttft
					analytics.TopModels[i].AvgDurationMs = p.dur
					analytics.TopModels[i].CacheHitPct = p.cachePct
				}
			}
		}

		// 5. Daily Model Trend (Top 6 models)
		topNames := make([]string, 0, 6)
		topSet := make(map[string]bool)
		for i := 0; i < len(analytics.TopModels) && i < 6; i++ {
			name := analytics.TopModels[i].Model
			topNames = append(topNames, name)
			topSet[name] = true
		}
		analytics.DailyModelNames = topNames

		dailyModelSQL := fmt.Sprintf(`
			SELECT
				TO_CHAR(ul.created_at AT TIME ZONE $3, 'YYYY-MM-DD') AS day,
				COALESCE(NULLIF(TRIM(ul.requested_model), ''), ul.model) AS model,
				COALESCE(SUM(ul.actual_cost), 0) AS cost
			FROM usage_logs ul
			WHERE ul.created_at >= $1 AND ul.created_at < $2
			  AND %s
			GROUP BY 1, 2
			ORDER BY 1 ASC
		`, isAppExpr)
		if dmRows, err := r.db.QueryContext(ctx, dailyModelSQL, startTime, endTime, tzName); err == nil {
			defer dmRows.Close()
			byDay := make(map[string]map[string]float64)
			dayOrder := make([]string, 0)
			for dmRows.Next() {
				var day, model string
				var cost float64
				if dmRows.Scan(&day, &model, &cost) == nil {
					bucket := model
					if !topSet[model] {
						bucket = "其他模型"
					}
					if _, exists := byDay[day]; !exists {
						byDay[day] = make(map[string]float64)
						dayOrder = append(dayOrder, day)
					}
					byDay[day][bucket] += cost
				}
			}
			sort.Strings(dayOrder)
			hasOther := false
			points := make([]service.LoomexAgentDailyModelPoint, 0, len(dayOrder))
			for _, d := range dayOrder {
				if byDay[d]["其他模型"] > 0 {
					hasOther = true
				}
				points = append(points, service.LoomexAgentDailyModelPoint{
					Date:   d,
					Models: byDay[d],
				})
			}
			if hasOther {
				analytics.DailyModelNames = append(analytics.DailyModelNames, "其他模型")
			}
			analytics.DailyModels = points
		}
	}

	return nil
}

// ── Phase 3: Invite Funnel, KOC Leaderboard & Anti-Fraud Risk Center ──

func (r *loomexAgentRepository) GetInviteAnalytics(
	ctx context.Context,
	startTime, endTime time.Time,
	tzName string,
	days int,
) (*service.LoomexAgentInviteAnalytics, error) {
	out := &service.LoomexAgentInviteAnalytics{
		Days:         days,
		StartDate:    startTime.Format("2006-01-02"),
		EndDate:      endTime.Add(-24 * time.Hour).Format("2006-01-02"),
		Funnel:       make([]service.LoomexAgentFunnelStep, 0, 4),
		Daily:        make([]service.LoomexAgentInviteDailyPoint, 0),
		BlockReasons: make([]service.LoomexAgentInviteReasonStat, 0),
		TopInviters:  make([]service.LoomexAgentInviteKOCItem, 0),
	}
	if r == nil || r.db == nil {
		return out, nil
	}
	if strings.TrimSpace(tzName) == "" {
		tzName = resolveUsageStatsTimezone()
	}

	// 1. Invite funnel counts inside range
	_ = r.db.QueryRowContext(
		ctx,
		`WITH bound AS (
			SELECT user_id
			FROM user_affiliates
			WHERE inviter_id IS NOT NULL
			  AND created_at >= $1 AND created_at < $2
		)
		SELECT
			COUNT(*) AS total_bound,
			COUNT(*) FILTER (WHERE EXISTS (SELECT 1 FROM agent_devices d WHERE d.user_id = bound.user_id)) AS installed,
			COUNT(*) FILTER (WHERE EXISTS (SELECT 1 FROM users u WHERE u.id = bound.user_id AND COALESCE(u.total_recharged, 0) > 0)) AS paid
		FROM bound`,
		startTime,
		endTime,
	).Scan(&out.TotalBoundInvitees, &out.InstalledInvitees, &out.PaidInvitees)

	// 2. Reward settlement totals in range
	_ = r.db.QueryRowContext(
		ctx,
		`SELECT
			COUNT(*) FILTER (WHERE status = 'granted') AS granted_cnt,
			COUNT(*) FILTER (WHERE status = 'blocked') AS blocked_cnt,
			COUNT(*) FILTER (WHERE status = 'revoked') AS revoked_cnt,
			COALESCE(SUM(reward_amount) FILTER (WHERE status = 'granted'), 0) AS reward_sum,
			COUNT(*) FILTER (WHERE is_vm = TRUE) AS vm_cnt
		 FROM loomex_agent_invite_rewards
		 WHERE created_at >= $1 AND created_at < $2`,
		startTime,
		endTime,
	).Scan(&out.GrantedCount, &out.BlockedCount, &out.RevokedCount, &out.TotalRewardAmount, &out.VMBlockedCount)

	pct := func(num, den int64) float64 {
		if den <= 0 {
			return 0
		}
		return (float64(num) / float64(den)) * 100
	}
	funnelBase := out.TotalBoundInvitees
	if funnelBase < out.InstalledInvitees {
		funnelBase = out.InstalledInvitees
	}
	if funnelBase < out.GrantedCount {
		funnelBase = out.GrantedCount
	}
	out.Funnel = []service.LoomexAgentFunnelStep{
		{Key: "bound", Label: "绑定邀请关系", Users: out.TotalBoundInvitees, RatePct: 100, PrevPct: 100},
		{Key: "installed", Label: "好友装机登录", Users: out.InstalledInvitees, RatePct: pct(out.InstalledInvitees, funnelBase), PrevPct: pct(out.InstalledInvitees, out.TotalBoundInvitees)},
		{Key: "granted", Label: "激活并成功发奖", Users: out.GrantedCount, RatePct: pct(out.GrantedCount, funnelBase), PrevPct: pct(out.GrantedCount, out.InstalledInvitees)},
		{Key: "paid", Label: "好友后续真实充值", Users: out.PaidInvitees, RatePct: pct(out.PaidInvitees, funnelBase), PrevPct: pct(out.PaidInvitees, out.GrantedCount)},
	}

	// 3. Daily invite reward trend
	if dRows, err := r.db.QueryContext(
		ctx,
		`SELECT
			TO_CHAR(created_at AT TIME ZONE $3, 'YYYY-MM-DD') AS day,
			COUNT(*) FILTER (WHERE status = 'granted') AS granted,
			COUNT(*) FILTER (WHERE status = 'blocked') AS blocked,
			COUNT(*) FILTER (WHERE status = 'revoked') AS revoked
		 FROM loomex_agent_invite_rewards
		 WHERE created_at >= $1 AND created_at < $2
		 GROUP BY 1
		 ORDER BY 1 ASC`,
		startTime, endTime, tzName,
	); err == nil {
		defer dRows.Close()
		for dRows.Next() {
			var pt service.LoomexAgentInviteDailyPoint
			if dRows.Scan(&pt.Date, &pt.Granted, &pt.Blocked, &pt.Revoked) == nil {
				out.Daily = append(out.Daily, pt)
			}
		}
	}

	// 4. Block / Risk Reasons distribution
	if rRows, err := r.db.QueryContext(
		ctx,
		`SELECT
			COALESCE(NULLIF(TRIM(risk_reason), ''), status) AS reason,
			COUNT(*) AS cnt
		 FROM loomex_agent_invite_rewards
		 WHERE created_at >= $1 AND created_at < $2
		   AND status IN ('blocked', 'revoked')
		 GROUP BY 1
		 ORDER BY cnt DESC
		 LIMIT 12`,
		startTime, endTime,
	); err == nil {
		defer rRows.Close()
		for rRows.Next() {
			var item service.LoomexAgentInviteReasonStat
			if rRows.Scan(&item.Reason, &item.Count) == nil {
				out.BlockReasons = append(out.BlockReasons, item)
			}
		}
	}

	// 5. KOC Top Inviters Leaderboard (with invitees' cumulative actual spend)
	if kRows, err := r.db.QueryContext(
		ctx,
		`WITH inv AS (
			SELECT
				inviter_id,
				COUNT(*) FILTER (WHERE status = 'granted') AS granted_cnt,
				COUNT(*) FILTER (WHERE status = 'blocked') AS blocked_cnt,
				COUNT(*) FILTER (WHERE status = 'revoked') AS revoked_cnt,
				COALESCE(SUM(reward_amount) FILTER (WHERE status = 'granted'), 0) AS reward_sum
			FROM loomex_agent_invite_rewards
			WHERE created_at >= $1 AND created_at < $2
			GROUP BY inviter_id
		),
		invitee_spend AS (
			SELECT
				r.inviter_id,
				COALESCE(SUM(ul.actual_cost), 0) AS spend
			FROM loomex_agent_invite_rewards r
			JOIN usage_logs ul ON ul.user_id = r.invitee_id AND ul.created_at >= $1 AND ul.created_at < $2
			WHERE r.created_at >= $1 AND r.created_at < $2
			  AND r.status = 'granted'
			GROUP BY r.inviter_id
		)
		SELECT
			inv.inviter_id,
			COALESCE(u.email, ''),
			COALESCE(u.username, ''),
			inv.granted_cnt,
			inv.blocked_cnt,
			inv.revoked_cnt,
			inv.reward_sum,
			COALESCE(isp.spend, 0)
		FROM inv
		LEFT JOIN users u ON u.id = inv.inviter_id
		LEFT JOIN invitee_spend isp ON isp.inviter_id = inv.inviter_id
		ORDER BY inv.granted_cnt DESC, COALESCE(isp.spend, 0) DESC
		LIMIT 15`,
		startTime, endTime,
	); err == nil {
		defer kRows.Close()
		for kRows.Next() {
			var k service.LoomexAgentInviteKOCItem
			if kRows.Scan(
				&k.UserID, &k.Email, &k.Username,
				&k.GrantedCount, &k.BlockedCount, &k.RevokedCount,
				&k.TotalRewardAmt, &k.InviteeTotalUse,
			) == nil {
				out.TopInviters = append(out.TopInviters, k)
			}
		}
	}

	return out, nil
}

func (r *loomexAgentRepository) InsertSecurityEvent(ctx context.Context, ev service.LoomexAgentSecurityEvent) error {
	if r == nil || r.db == nil {
		return nil
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	_, err := r.db.ExecContext(
		ctx,
		`INSERT INTO agent_security_events (
			event_type, reason, user_id, device_id, ip, app_version, user_agent, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		ev.EventType, ev.Reason, ev.UserID, ev.DeviceID, ev.IP, ev.AppVersion, ev.UserAgent, ev.CreatedAt,
	)
	return err
}

func (r *loomexAgentRepository) CleanupOldSecurityEvents(ctx context.Context, olderThan time.Time) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM agent_security_events WHERE created_at < $1`, olderThan)
	return err
}

func (r *loomexAgentRepository) GetRiskAnalytics(
	ctx context.Context,
	startTime, endTime time.Time,
	tzName string,
	days int,
	onlineByUser map[int64]int,
) (*service.LoomexAgentRiskAnalytics, error) {
	out := &service.LoomexAgentRiskAnalytics{
		Days:             days,
		StartDate:        startTime.Format("2006-01-02"),
		EndDate:          endTime.Add(-24 * time.Hour).Format("2006-01-02"),
		Daily:            make([]service.LoomexAgentRiskDailyPoint, 0),
		TopReasons:       make([]service.LoomexAgentRiskReasonItem, 0),
		TopActors:        make([]service.LoomexAgentRiskTopActor, 0),
		SharedHardwares:  make([]service.LoomexAgentSharedHardwareRisk, 0),
		MultiDeviceUsers: make([]service.LoomexAgentMultiDeviceUserRisk, 0),
	}
	if r == nil || r.db == nil {
		return out, nil
	}
	if strings.TrimSpace(tzName) == "" {
		tzName = resolveUsageStatsTimezone()
	}

	// 1. Security events summary & daily trend
	_ = r.db.QueryRowContext(
		ctx,
		`SELECT
			COUNT(*) AS total,
			COUNT(*) FILTER (WHERE event_type = 'external_client') AS ext_hits,
			COUNT(*) FILTER (WHERE event_type IN ('hmac_failed', 'session_sharing')) AS sig_hits
		 FROM agent_security_events
		 WHERE created_at >= $1 AND created_at < $2`,
		startTime, endTime,
	).Scan(&out.TotalSecurityHits, &out.ExternalClientHits, &out.SignatureFailHits)

	if dRows, err := r.db.QueryContext(
		ctx,
		`SELECT
			TO_CHAR(created_at AT TIME ZONE $3, 'YYYY-MM-DD') AS day,
			COUNT(*) AS total,
			COUNT(*) FILTER (WHERE event_type = 'external_client') AS ext_cnt,
			COUNT(*) FILTER (WHERE event_type IN ('hmac_failed', 'session_sharing')) AS sig_cnt,
			COUNT(*) FILTER (WHERE event_type IN ('invalid_header', 'rate_limited', 'device_limit', 'group_blocked')) AS ctrl_cnt
		 FROM agent_security_events
		 WHERE created_at >= $1 AND created_at < $2
		 GROUP BY 1
		 ORDER BY 1 ASC`,
		startTime, endTime, tzName,
	); err == nil {
		defer dRows.Close()
		for dRows.Next() {
			var pt service.LoomexAgentRiskDailyPoint
			if dRows.Scan(&pt.Date, &pt.TotalBlocked, &pt.ExternalClient, &pt.SignatureFailed, &pt.ControlRejected) == nil {
				out.Daily = append(out.Daily, pt)
			}
		}
	}

	// 2. Top rejection reasons
	if rRows, err := r.db.QueryContext(
		ctx,
		`SELECT event_type, COALESCE(NULLIF(TRIM(reason), ''), event_type) AS reason, COUNT(*) AS cnt
		 FROM agent_security_events
		 WHERE created_at >= $1 AND created_at < $2
		 GROUP BY 1, 2
		 ORDER BY cnt DESC
		 LIMIT 12`,
		startTime, endTime,
	); err == nil {
		defer rRows.Close()
		for rRows.Next() {
			var it service.LoomexAgentRiskReasonItem
			if rRows.Scan(&it.EventType, &it.Reason, &it.Count) == nil {
				out.TopReasons = append(out.TopReasons, it)
			}
		}
	}

	// 3. Top suspicious actors (by user_id + ip)
	if aRows, err := r.db.QueryContext(
		ctx,
		`SELECT
			e.user_id,
			COALESCE(u.email, ''),
			e.ip,
			COUNT(*) AS hits,
			MAX(e.reason) AS top_reason,
			MAX(e.created_at) AS last_hit
		 FROM agent_security_events e
		 LEFT JOIN users u ON u.id = e.user_id
		 WHERE e.created_at >= $1 AND e.created_at < $2
		 GROUP BY e.user_id, u.email, e.ip
		 ORDER BY hits DESC, last_hit DESC
		 LIMIT 15`,
		startTime, endTime,
	); err == nil {
		defer aRows.Close()
		for aRows.Next() {
			var a service.LoomexAgentRiskTopActor
			if aRows.Scan(&a.UserID, &a.Email, &a.IP, &a.HitCount, &a.TopReason, &a.LastHitAt) == nil {
				out.TopActors = append(out.TopActors, a)
			}
		}
	}

	// 4. Shared hardware_hash multi-account abuse detection (same machine >= 2 accounts)
	if hwRows, err := r.db.QueryContext(
		ctx,
		`SELECT
			d.hardware_hash,
			COUNT(DISTINCT d.user_id) AS acct_cnt,
			COUNT(*) AS dev_cnt,
			STRING_AGG(DISTINCT COALESCE(NULLIF(u.email, ''), '#' || d.user_id::text), ',') AS emails,
			MAX(d.last_seen_at) AS last_seen
		 FROM agent_devices d
		 LEFT JOIN users u ON u.id = d.user_id
		 WHERE d.hardware_hash <> ''
		 GROUP BY d.hardware_hash
		 HAVING COUNT(DISTINCT d.user_id) >= 2
		 ORDER BY acct_cnt DESC, last_seen DESC
		 LIMIT 20`,
	); err == nil {
		defer hwRows.Close()
		for hwRows.Next() {
			var item service.LoomexAgentSharedHardwareRisk
			var emailsCSV string
			if hwRows.Scan(&item.HardwareHash, &item.AccountCount, &item.DeviceCount, &emailsCSV, &item.LastSeenAt) == nil {
				if emailsCSV != "" {
					item.UserEmails = strings.Split(emailsCSV, ",")
				} else {
					item.UserEmails = []string{}
				}
				out.SharedHardwares = append(out.SharedHardwares, item)
			}
		}
	}
	out.SharedHardwareCnt = int64(len(out.SharedHardwares))

	// 5. Multi-device / multi-IP sharing detection (users with >= 3 devices or >= 3 distinct IPs in 7d)
	ago7d := time.Now().UTC().AddDate(0, 0, -7)
	if mdRows, err := r.db.QueryContext(
		ctx,
		`SELECT
			d.user_id,
			COALESCE(u.email, ''),
			COALESCE(u.username, ''),
			COUNT(*) AS total_devices,
			COUNT(*) FILTER (WHERE d.last_seen_at >= $1) AS active_7d,
			COUNT(DISTINCT NULLIF(d.last_ip, '')) FILTER (WHERE d.last_seen_at >= $1) AS ips_7d,
			MAX(d.last_seen_at) AS last_seen
		 FROM agent_devices d
		 LEFT JOIN users u ON u.id = d.user_id
		 GROUP BY d.user_id, u.email, u.username
		 HAVING COUNT(*) >= 3 OR COUNT(DISTINCT NULLIF(d.last_ip, '')) FILTER (WHERE d.last_seen_at >= $1) >= 3
		 ORDER BY active_7d DESC, ips_7d DESC, total_devices DESC
		 LIMIT 20`,
		ago7d,
	); err == nil {
		defer mdRows.Close()
		for mdRows.Next() {
			var item service.LoomexAgentMultiDeviceUserRisk
			if mdRows.Scan(
				&item.UserID, &item.Email, &item.Username,
				&item.TotalDevices, &item.ActiveDevices7d, &item.DistinctIPs7d, &item.LastSeenAt,
			) == nil {
				if onlineByUser != nil {
					item.OnlineNow = onlineByUser[item.UserID]
				}
				out.MultiDeviceUsers = append(out.MultiDeviceUsers, item)
			}
		}
	}
	out.MultiDeviceUserCnt = int64(len(out.MultiDeviceUsers))

	return out, nil
}

// ── Phase 4: Distribution, Remote Sync, Feedback Quality & Plugin Ecosystem ──

func (r *loomexAgentRepository) InsertDistributionEvent(ctx context.Context, ev service.LoomexAgentDistributionEvent) error {
	if r == nil || r.db == nil {
		return nil
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	_, err := r.db.ExecContext(
		ctx,
		`INSERT INTO agent_distribution_events (
			kind, platform, version, runtime_version, ip, created_at
		) VALUES ($1, $2, $3, $4, $5, $6)`,
		ev.Kind, ev.Platform, ev.Version, ev.RuntimeVersion, ev.IP, ev.CreatedAt,
	)
	return err
}

func (r *loomexAgentRepository) CleanupOldDistributionEvents(ctx context.Context, olderThan time.Time) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM agent_distribution_events WHERE created_at < $1`, olderThan)
	return err
}

func (r *loomexAgentRepository) IncrementRemoteDailyStat(ctx context.Context, statDate time.Time, field string) error {
	if r == nil || r.db == nil {
		return nil
	}
	// Strict whitelist of column names to prevent SQL injection.
	col := ""
	switch field {
	case "prompt_cmds", "approval_cmds", "task_cmds", "other_cmds",
		"signal_l1", "signal_l2", "signal_l3", "preview_uploads":
		col = field
	default:
		return nil
	}
	dateStr := statDate.UTC().Format("2006-01-02")
	query := fmt.Sprintf(`
		INSERT INTO agent_remote_daily_stats (stat_date, %s, updated_at)
		VALUES ($1::date, 1, NOW())
		ON CONFLICT (stat_date) DO UPDATE SET
			%s = agent_remote_daily_stats.%s + 1,
			updated_at = NOW()
	`, col, col, col)
	_, err := r.db.ExecContext(ctx, query, dateStr)
	return err
}

func (r *loomexAgentRepository) GetEcosystemAnalytics(
	ctx context.Context,
	startTime, endTime time.Time,
	tzName string,
	days int,
) (*service.LoomexAgentEcosystemAnalytics, error) {
	out := &service.LoomexAgentEcosystemAnalytics{
		Days:              days,
		StartDate:         startTime.Format("2006-01-02"),
		EndDate:           endTime.Add(-24 * time.Hour).Format("2006-01-02"),
		RemoteDaily:       make([]service.LoomexAgentRemoteDailyPoint, 0),
		DistributionDaily: make([]service.LoomexAgentDistributionDailyPoint, 0),
		DistributionTop:   make([]service.LoomexAgentDistributionBreakdown, 0),
		FeedbackQuality: service.LoomexAgentFeedbackQualitySummary{
			CategoryCounts: make(map[string]int64),
			TopBugVersions: make([]service.LoomexAgentFeedbackVersionBug, 0),
		},
		PluginEcosystem: service.LoomexAgentPluginEcosystemSummary{
			TierCounts:   make(map[string]int64),
			SourceCounts: make(map[string]int64),
			TopAuthors:   make([]service.LoomexAgentPluginAuthorStat, 0),
		},
	}
	if r == nil || r.db == nil {
		return out, nil
	}
	if strings.TrimSpace(tzName) == "" {
		tzName = resolveUsageStatsTimezone()
	}

	// 1. Remote sync daily stats
	if rmRows, err := r.db.QueryContext(
		ctx,
		`SELECT
			TO_CHAR(stat_date, 'YYYY-MM-DD') AS day,
			prompt_cmds, approval_cmds, task_cmds, other_cmds,
			signal_l1, signal_l2, signal_l3, preview_uploads
		 FROM agent_remote_daily_stats
		 WHERE stat_date >= $1::date AND stat_date <= $2::date
		 ORDER BY stat_date ASC`,
		startTime.UTC().Format("2006-01-02"),
		endTime.UTC().Format("2006-01-02"),
	); err == nil {
		defer rmRows.Close()
		for rmRows.Next() {
			var pt service.LoomexAgentRemoteDailyPoint
			if rmRows.Scan(
				&pt.Date, &pt.PromptCmds, &pt.ApprovalCmds, &pt.TaskCmds, &pt.OtherCmds,
				&pt.SignalL1, &pt.SignalL2, &pt.SignalL3, &pt.PreviewUploads,
			) == nil {
				out.RemoteDaily = append(out.RemoteDaily, pt)
				out.RemoteTotals.PromptCmds += pt.PromptCmds
				out.RemoteTotals.ApprovalCmds += pt.ApprovalCmds
				out.RemoteTotals.TaskCmds += pt.TaskCmds
				out.RemoteTotals.OtherCmds += pt.OtherCmds
				out.RemoteTotals.SignalL1 += pt.SignalL1
				out.RemoteTotals.SignalL2 += pt.SignalL2
				out.RemoteTotals.SignalL3 += pt.SignalL3
				out.RemoteTotals.PreviewUploads += pt.PreviewUploads
			}
		}
	}

	// 2. Distribution & OTA daily trend + top breakdown
	if distRows, err := r.db.QueryContext(
		ctx,
		`SELECT
			TO_CHAR(created_at AT TIME ZONE $3, 'YYYY-MM-DD') AS day,
			COUNT(*) FILTER (WHERE kind = 'release_check') AS rel_chk,
			COUNT(*) FILTER (WHERE kind = 'ota_manifest') AS ota_man,
			COUNT(*) FILTER (WHERE kind = 'ota_asset') AS ota_ast
		 FROM agent_distribution_events
		 WHERE created_at >= $1 AND created_at < $2
		 GROUP BY 1
		 ORDER BY 1 ASC`,
		startTime, endTime, tzName,
	); err == nil {
		defer distRows.Close()
		for distRows.Next() {
			var pt service.LoomexAgentDistributionDailyPoint
			if distRows.Scan(&pt.Date, &pt.ReleaseCheck, &pt.OTAManifest, &pt.OTAAsset) == nil {
				out.DistributionDaily = append(out.DistributionDaily, pt)
			}
		}
	}

	if dtRows, err := r.db.QueryContext(
		ctx,
		`SELECT kind, platform, version, runtime_version, COUNT(*) AS cnt
		 FROM agent_distribution_events
		 WHERE created_at >= $1 AND created_at < $2
		 GROUP BY 1, 2, 3, 4
		 ORDER BY cnt DESC
		 LIMIT 15`,
		startTime, endTime,
	); err == nil {
		defer dtRows.Close()
		for dtRows.Next() {
			var it service.LoomexAgentDistributionBreakdown
			if dtRows.Scan(&it.Kind, &it.Platform, &it.Version, &it.RuntimeVersion, &it.Count) == nil {
				out.DistributionTop = append(out.DistributionTop, it)
			}
		}
	}

	// 3. Feedback Quality Summary (overall + version bug clustering + SLA)
	var avgRespSec float64
	_ = r.db.QueryRowContext(
		ctx,
		`SELECT
			COUNT(*) AS total,
			COUNT(*) FILTER (WHERE status IN ('pending', 'reviewing')) AS pending_cnt,
			COUNT(*) FILTER (WHERE status IN ('resolved', 'closed')) AS resolved_cnt,
			COALESCE(AVG(EXTRACT(EPOCH FROM (replied_at - created_at))) FILTER (WHERE replied_at IS NOT NULL AND replied_at >= created_at), 0) AS avg_resp_sec
		 FROM user_feedbacks`,
	).Scan(&out.FeedbackQuality.TotalCount, &out.FeedbackQuality.PendingCount, &out.FeedbackQuality.ResolvedCount, &avgRespSec)
	if out.FeedbackQuality.TotalCount > 0 {
		out.FeedbackQuality.ResolutionRatePct = (float64(out.FeedbackQuality.ResolvedCount) / float64(out.FeedbackQuality.TotalCount)) * 100
	}
	out.FeedbackQuality.AvgResponseHours = avgRespSec / 3600.0

	if catRows, err := r.db.QueryContext(
		ctx,
		`SELECT COALESCE(NULLIF(TRIM(category), ''), 'other') AS cat, COUNT(*) FROM user_feedbacks GROUP BY 1`,
	); err == nil {
		defer catRows.Close()
		for catRows.Next() {
			var cat string
			var cnt int64
			if catRows.Scan(&cat, &cnt) == nil {
				out.FeedbackQuality.CategoryCounts[cat] = cnt
			}
		}
	}

	if vbRows, err := r.db.QueryContext(
		ctx,
		`SELECT
			COALESCE(NULLIF(TRIM(app_version), ''), 'unknown') AS ver,
			COUNT(*) FILTER (WHERE category = 'bug') AS bug_cnt,
			COUNT(*) AS total_cnt
		 FROM user_feedbacks
		 GROUP BY 1
		 ORDER BY bug_cnt DESC, total_cnt DESC
		 LIMIT 10`,
	); err == nil {
		defer vbRows.Close()
		for vbRows.Next() {
			var item service.LoomexAgentFeedbackVersionBug
			if vbRows.Scan(&item.AppVersion, &item.BugCount, &item.TotalCount) == nil {
				out.FeedbackQuality.TopBugVersions = append(out.FeedbackQuality.TopBugVersions, item)
			}
		}
	}

	// 4. Community Plugin Ecosystem Summary
	_ = r.db.QueryRowContext(
		ctx,
		`SELECT
			COUNT(*) AS total,
			COUNT(*) FILTER (WHERE status = 'published') AS pub_cnt,
			COUNT(*) FILTER (WHERE status = 'banned') AS ban_cnt,
			COUNT(*) FILTER (WHERE featured = TRUE) AS feat_cnt,
			COALESCE(SUM(downloads_count), 0) AS dl_sum
		 FROM loomex_community_plugins`,
	).Scan(
		&out.PluginEcosystem.TotalPlugins,
		&out.PluginEcosystem.PublishedCount,
		&out.PluginEcosystem.BannedCount,
		&out.PluginEcosystem.FeaturedCount,
		&out.PluginEcosystem.TotalDownloads,
	)

	_ = r.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM loomex_community_plugin_reports WHERE status = 'open'`,
	).Scan(&out.PluginEcosystem.OpenReportsCount)

	if tRows, err := r.db.QueryContext(
		ctx,
		`SELECT COALESCE(NULLIF(TRIM(tier), ''), 'L1'), COUNT(*) FROM loomex_community_plugins GROUP BY 1`,
	); err == nil {
		defer tRows.Close()
		for tRows.Next() {
			var tier string
			var cnt int64
			if tRows.Scan(&tier, &cnt) == nil {
				out.PluginEcosystem.TierCounts[tier] = cnt
			}
		}
	}

	if sRows, err := r.db.QueryContext(
		ctx,
		`SELECT COALESCE(NULLIF(TRIM(source_kind), ''), 'archive'), COUNT(*) FROM loomex_community_plugins GROUP BY 1`,
	); err == nil {
		defer sRows.Close()
		for sRows.Next() {
			var src string
			var cnt int64
			if sRows.Scan(&src, &cnt) == nil {
				out.PluginEcosystem.SourceCounts[src] = cnt
			}
		}
	}

	if auRows, err := r.db.QueryContext(
		ctx,
		`SELECT
			author_user_id,
			COALESCE(NULLIF(MAX(author_name), ''), '#' || author_user_id::text) AS name,
			COUNT(*) AS plugin_cnt,
			COALESCE(SUM(downloads_count), 0) AS dl_sum
		 FROM loomex_community_plugins
		 GROUP BY author_user_id
		 ORDER BY dl_sum DESC, plugin_cnt DESC
		 LIMIT 10`,
	); err == nil {
		defer auRows.Close()
		for auRows.Next() {
			var a service.LoomexAgentPluginAuthorStat
			if auRows.Scan(&a.AuthorUserID, &a.AuthorName, &a.PluginCount, &a.Downloads) == nil {
				out.PluginEcosystem.TopAuthors = append(out.PluginEcosystem.TopAuthors, a)
			}
		}
	}

	return out, nil
}
