package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *loomexAgentRepository) TouchDeviceHardwareHash(ctx context.Context, userID int64, deviceID, hardwareHash string) error {
	if r == nil || r.db == nil || userID <= 0 || strings.TrimSpace(deviceID) == "" || strings.TrimSpace(hardwareHash) == "" {
		return nil
	}
	_, err := r.db.ExecContext(
		ctx,
		`UPDATE agent_devices
		 SET hardware_hash = $3, updated_at = NOW()
		 WHERE user_id = $1 AND device_id = $2`,
		userID,
		strings.TrimSpace(deviceID),
		strings.TrimSpace(hardwareHash),
	)
	return err
}

func generateRandomAffCodeSQL() (string, error) {
	b := make([]byte, affiliateCodeLength)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, affiliateCodeLength)
	for i := range out {
		out[i] = affiliateCodeCharset[int(b[i])%len(affiliateCodeCharset)]
	}
	return string(out), nil
}

// ensureAffCodeSQL ensures user_affiliates row exists for userID and returns aff_code + optional inviter_id.
func (r *loomexAgentRepository) ensureAffCodeSQL(ctx context.Context, userID int64) (string, sql.NullInt64, error) {
	var code string
	var inviterID sql.NullInt64
	err := r.db.QueryRowContext(
		ctx,
		`SELECT aff_code, inviter_id FROM user_affiliates WHERE user_id = $1 LIMIT 1`,
		userID,
	).Scan(&code, &inviterID)
	if err == nil {
		return code, inviterID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", sql.NullInt64{}, err
	}

	for i := 0; i < affiliateCodeMaxAttempts; i++ {
		candidate, genErr := generateRandomAffCodeSQL()
		if genErr != nil {
			return "", sql.NullInt64{}, genErr
		}
		_, insErr := r.db.ExecContext(
			ctx,
			`INSERT INTO user_affiliates (user_id, aff_code, created_at, updated_at)
			 VALUES ($1, $2, NOW(), NOW())
			 ON CONFLICT (user_id) DO NOTHING`,
			userID,
			candidate,
		)
		if insErr != nil {
			// retry on rare aff_code unique collision
			continue
		}
		err = r.db.QueryRowContext(
			ctx,
			`SELECT aff_code, inviter_id FROM user_affiliates WHERE user_id = $1 LIMIT 1`,
			userID,
		).Scan(&code, &inviterID)
		if err == nil {
			return code, inviterID, nil
		}
	}
	return "", sql.NullInt64{}, errors.New("failed to initialize user affiliate code")
}

func maskInviteEmail(email string) string {
	email = strings.TrimSpace(email)
	at := strings.Index(email, "@")
	if at <= 0 {
		if len(email) <= 2 {
			return "***"
		}
		return email[:1] + "***" + email[len(email)-1:]
	}
	local := email[:at]
	domain := email[at:]
	if len(local) <= 2 {
		return local[:1] + "***" + domain
	}
	return local[:2] + "***" + local[len(local)-1:] + domain
}

func (r *loomexAgentRepository) GetInviteSummary(
	ctx context.Context,
	userID int64,
	playDate time.Time,
	cfg service.LoomexAgentInviteConfig,
) (*service.LoomexAgentInviteSummary, error) {
	summary := &service.LoomexAgentInviteSummary{
		Enabled:            cfg.Enabled,
		RewardMode:         cfg.RewardMode,
		RewardAmount:       cfg.RewardAmount,
		CritCardCount:      cfg.CritCardCount,
		CritCardProbBoost:  cfg.CritCardProbBoost,
		CritCardMultiplier: cfg.CritCardMultiplier,
		MakeupCardCount:    cfg.MakeupCardCount,
		DailyCap:           cfg.DailyCap,
		TodayRemaining:     cfg.DailyCap,
		InviterMinUsage:    cfg.InviterMinUsage,
		InviteeMinRequests: cfg.InviteeMinRequests,
		RecentRecords:      []service.LoomexAgentInviteRecord{},
	}
	if r == nil || r.db == nil || userID <= 0 {
		return summary, nil
	}

	affCode, myInviterID, err := r.ensureAffCodeSQL(ctx, userID)
	if err != nil {
		return nil, err
	}
	summary.AffCode = affCode
	summary.HasInviter = myInviterID.Valid && myInviterID.Int64 > 0

	// Inviter eligibility stats
	var status string
	err = r.db.QueryRowContext(
		ctx,
		`SELECT u.status,
		        COALESCE(u.total_recharged, 0)::double precision,
		        COALESCE((SELECT SUM(ul.actual_cost) FROM usage_logs ul WHERE ul.user_id = u.id AND ul.actual_cost > 0), 0)::double precision
		 FROM users u
		 WHERE u.id = $1 AND u.deleted_at IS NULL`,
		userID,
	).Scan(&status, &summary.InviterTotalRecharged, &summary.InviterHistoricalUse)
	if err != nil {
		return nil, err
	}
	summary.InviterEligible = status == service.StatusActive &&
		(summary.InviterTotalRecharged > 0 || summary.InviterHistoricalUse >= cfg.InviterMinUsage)

	// Today's granted count & lifetime totals as inviter
	err = r.db.QueryRowContext(
		ctx,
		`SELECT
			COALESCE(COUNT(*) FILTER (WHERE play_date = $2 AND status = 'granted'), 0),
			COALESCE(COUNT(*) FILTER (WHERE status = 'granted'), 0),
			COALESCE(SUM(reward_amount) FILTER (WHERE status = 'granted'), 0)::double precision,
			COALESCE(SUM(crit_card_count) FILTER (WHERE status = 'granted'), 0),
			COALESCE(SUM(makeup_card_count) FILTER (WHERE status = 'granted'), 0)
		 FROM loomex_agent_invite_rewards
		 WHERE inviter_id = $1`,
		userID,
		playDate.Format("2006-01-02"),
	).Scan(&summary.TodayGrantedCount, &summary.TotalGrantedCount, &summary.TotalRewardAmount, &summary.TotalCritCards, &summary.TotalMakeupCards)
	if err != nil {
		return nil, err
	}
	_ = r.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM checkin_crit_cards
		 WHERE user_id = $1 AND status = 'available' AND expires_at > NOW()`,
		userID,
	).Scan(&summary.AvailableCritCards)
	_ = r.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM checkin_makeup_cards
		 WHERE user_id = $1 AND status = 'available' AND expires_at > NOW()`,
		userID,
	).Scan(&summary.AvailableMakeupCards)
	rem := cfg.DailyCap - summary.TodayGrantedCount
	if rem < 0 {
		rem = 0
	}
	summary.TodayRemaining = rem

	// Check my own activation record as an invitee (if any)
	var myStatus, myReason string
	if err := r.db.QueryRowContext(
		ctx,
		`SELECT status, risk_reason FROM loomex_agent_invite_rewards WHERE invitee_id = $1 LIMIT 1`,
		userID,
	).Scan(&myStatus, &myReason); err == nil {
		summary.MyActivationStatus = myStatus
		summary.MyActivationReason = myReason
	}

	// Recent records for this inviter
	rows, err := r.db.QueryContext(
		ctx,
		`SELECT r.id, r.inviter_id, r.invitee_id, COALESCE(u.email, ''),
		        TO_CHAR(r.play_date, 'YYYY-MM-DD'),
		        r.os, r.arch, r.app_version, r.is_vm,
		        COALESCE(r.reward_type, 'welfare'), r.reward_amount::double precision, COALESCE(r.crit_card_count, 0), COALESCE(r.makeup_card_count, 0),
		        r.status, r.risk_reason,
		        r.granted_at, r.revoked_at, r.created_at
		 FROM loomex_agent_invite_rewards r
		 LEFT JOIN users u ON u.id = r.invitee_id
		 WHERE r.inviter_id = $1
		 ORDER BY r.created_at DESC
		 LIMIT 20`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var rec service.LoomexAgentInviteRecord
		var rawEmail string
		var grantedAt, revokedAt sql.NullTime
		if scanErr := rows.Scan(
			&rec.ID,
			&rec.InviterID,
			&rec.InviteeID,
			&rawEmail,
			&rec.PlayDate,
			&rec.OS,
			&rec.Arch,
			&rec.AppVersion,
			&rec.IsVM,
			&rec.RewardType,
			&rec.RewardAmount,
			&rec.CritCardCount,
			&rec.MakeupCardCount,
			&rec.Status,
			&rec.RiskReason,
			&grantedAt,
			&revokedAt,
			&rec.CreatedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		rec.InviteeEmail = maskInviteEmail(rawEmail)
		if grantedAt.Valid {
			t := grantedAt.Time
			rec.GrantedAt = &t
		}
		if revokedAt.Valid {
			t := revokedAt.Time
			rec.RevokedAt = &t
		}
		summary.RecentRecords = append(summary.RecentRecords, rec)
	}
	return summary, rows.Err()
}

func (r *loomexAgentRepository) ProcessInviteActivation(
	ctx context.Context,
	in service.LoomexAgentInviteActivationInput,
) (_ *service.LoomexAgentInviteActivateResult, err error) {
	if r == nil || r.db == nil || in.InviteeID <= 0 {
		return nil, service.ErrLoomexInviteInvalidInput
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	playDateStr := in.PlayDate.Format("2006-01-02")

	// 0. Check if this invitee already has a settled record (strict lifetime uniqueness per invitee)
	var existingStatus, existingReason, existingType string
	var existingInviterID int64
	var existingAmount float64
	var existingCritCards int
	scanErr := tx.QueryRowContext(
		ctx,
		`SELECT inviter_id, status, risk_reason, COALESCE(reward_type, 'welfare'), reward_amount::double precision, COALESCE(crit_card_count, 0)
		 FROM loomex_agent_invite_rewards
		 WHERE invitee_id = $1
		 FOR UPDATE`,
		in.InviteeID,
	).Scan(&existingInviterID, &existingStatus, &existingReason, &existingType, &existingAmount, &existingCritCards)
	if scanErr == nil {
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		if existingStatus == service.LoomexAgentInviteStatusGranted {
			return &service.LoomexAgentInviteActivateResult{
				Status:           "already_granted",
				RewardMode:       existingType,
				InviterID:        existingInviterID,
				RewardAmount:     existingAmount,
				CritCardsGranted: existingCritCards,
				DailyCap:         in.DailyCap,
				AlreadySettled:   true,
				Message:          "该账号的首次使用邀请奖励已发放",
			}, nil
		}
		return &service.LoomexAgentInviteActivateResult{
			Status:         existingStatus,
			InviterID:      existingInviterID,
			DailyCap:       in.DailyCap,
			Reason:         existingReason,
			AlreadySettled: true,
			Message:        "该账号已触发防刷风控拦截，不重复发放奖励",
		}, nil
	} else if !errors.Is(scanErr, sql.ErrNoRows) {
		return nil, scanErr
	}

	// 1. Verify affiliate relationship and lock both inviter & invitee rows to prevent race conditions
	var inviterID sql.NullInt64
	var inviteeRegIP, inviteeCampDev string
	err = tx.QueryRowContext(
		ctx,
		`SELECT inviter_id, COALESCE(registration_ip, ''), COALESCE(campaign_device_hash, '')
		 FROM user_affiliates
		 WHERE user_id = $1
		 FOR UPDATE`,
		in.InviteeID,
	).Scan(&inviterID, &inviteeRegIP, &inviteeCampDev)
	if errors.Is(err, sql.ErrNoRows) || !inviterID.Valid || inviterID.Int64 <= 0 {
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return &service.LoomexAgentInviteActivateResult{
			Status:   "no_inviter",
			DailyCap: in.DailyCap,
			Message:  "当前账号未绑定邀请人",
		}, nil
	}
	if err != nil {
		return nil, err
	}
	if inviterID.Int64 == in.InviteeID {
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return &service.LoomexAgentInviteActivateResult{
			Status:   "blocked",
			DailyCap: in.DailyCap,
			Reason:   "self_invite_forbidden",
			Message:  "禁止自我邀请",
		}, nil
	}

	// Lock inviter user & wallet row + fetch inviter affiliate metadata
	var inviterStatus, inviteeStatus string
	var inviterTotalRecharged float64
	var inviterRegIP, inviterCampDev string
	err = tx.QueryRowContext(
		ctx,
		`SELECT iu.status,
		        COALESCE(iu.total_recharged, 0)::double precision,
		        eu.status,
		        COALESCE(ia.registration_ip, ''),
		        COALESCE(ia.campaign_device_hash, '')
		 FROM users iu
		 JOIN users eu ON eu.id = $2 AND eu.deleted_at IS NULL
		 LEFT JOIN user_affiliates ia ON ia.user_id = iu.id
		 WHERE iu.id = $1 AND iu.deleted_at IS NULL
		 FOR UPDATE OF iu`,
		inviterID.Int64,
		in.InviteeID,
	).Scan(&inviterStatus, &inviterTotalRecharged, &inviteeStatus, &inviterRegIP, &inviterCampDev)
	if err != nil {
		return nil, err
	}

	inviterIPNorm, inviterSubnet := service.NormalizeClientIPAndSubnet(inviterRegIP)
	inviteeIPNorm := in.ClientIP
	inviteeSubnet := in.ClientSubnet
	if inviteeIPNorm == "" {
		inviteeIPNorm, inviteeSubnet = service.NormalizeClientIPAndSubnet(inviteeRegIP)
	}

	recordBlocked := func(reason, msg string) (*service.LoomexAgentInviteActivateResult, error) {
		_, insErr := tx.ExecContext(
			ctx,
			`INSERT INTO loomex_agent_invite_rewards (
				inviter_id, invitee_id, play_date, hardware_hash, device_id,
				inviter_ip, invitee_ip, inviter_subnet, invitee_subnet,
				os, arch, app_version, is_vm, reward_amount, status, risk_reason,
				created_at, updated_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,'blocked',$15,NOW(),NOW())
			ON CONFLICT (invitee_id) DO NOTHING`,
			inviterID.Int64, in.InviteeID, playDateStr, in.HardwareHash, in.DeviceID,
			inviterIPNorm, inviteeIPNorm, inviterSubnet, inviteeSubnet,
			in.OS, in.Arch, in.AppVersion, in.IsVM, in.RewardAmount, reason,
		)
		if insErr != nil {
			return nil, insErr
		}
		if commitErr := tx.Commit(); commitErr != nil {
			return nil, commitErr
		}
		return &service.LoomexAgentInviteActivateResult{
			Status:         service.LoomexAgentInviteStatusBlocked,
			InviterID:      inviterID.Int64,
			DailyCap:       in.DailyCap,
			Reason:         reason,
			AlreadySettled: true,
			Message:        msg,
		}, nil
	}

	if inviterStatus != service.StatusActive || inviteeStatus != service.StatusActive {
		return recordBlocked("inactive_account", "账号状态异常，未发放邀请福利")
	}

	// 2. Anti-fraud: Virtual Machine environment check
	if in.IsVM {
		return recordBlocked("vm_environment_detected", "检测到虚拟机/沙盒环境，无法领取邀请福利")
	}

	// 3. Anti-fraud: Global lifetime uniqueness on hardware_hash (one physical machine = 1 reward ever)
	var hwRewardCount int
	if err = tx.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM loomex_agent_invite_rewards WHERE hardware_hash = $1 AND status = 'granted'`,
		in.HardwareHash,
	).Scan(&hwRewardCount); err != nil {
		return nil, err
	}
	if hwRewardCount > 0 {
		return recordBlocked("hardware_already_rewarded", "该设备已领取过首次使用邀请福利，不可重复领取")
	}

	// 4. Anti-fraud: Shared device/hardware check across users (inviter or other users on same machine)
	var otherUserDeviceCount int
	if err = tx.QueryRowContext(
		ctx,
		`SELECT COUNT(DISTINCT user_id)
		 FROM agent_devices
		 WHERE user_id <> $1
		   AND (
		     (hardware_hash <> '' AND hardware_hash = $2)
		     OR (device_id <> '' AND device_id = $3)
		   )`,
		in.InviteeID,
		in.HardwareHash,
		in.DeviceID,
	).Scan(&otherUserDeviceCount); err != nil {
		return nil, err
	}
	if otherUserDeviceCount > 0 {
		return recordBlocked("shared_hardware_device", "检测到同一设备登录过其他账号，判定为同人多号拦截")
	}

	// 5. Anti-fraud: Browser fingerprint overlap with inviter.
	// 不再按同 IP / 同网段拦截，避免公司内网、校园网或共享出口代理场景误杀真实同事互邀；
	// 审计字段 (inviter_ip / invitee_ip / subnet) 仍照常入库留痕，防刷由硬件指纹、虚拟机检测、
	// 同设备多号、浏览器指纹、邀请人活跃门槛及每日上限共同保障。
	if inviterCampDev != "" && inviteeCampDev != "" && inviterCampDev == inviteeCampDev {
		return recordBlocked("same_browser_fingerprint", "检测到注册环境指纹与邀请人一致，判定为同人操作")
	}

	// 6. Anti-fraud: Invitee MUST complete >= N real Loomex Agent AI chat requests first (do NOT mark blocked yet)
	minReq := in.InviteeMinRequests
	if minReq < 1 {
		minReq = 1
	}
	var agentRequestCount int
	if err = tx.QueryRowContext(
		ctx,
		`SELECT COUNT(*)
		 FROM usage_logs ul
		 LEFT JOIN api_keys ak ON ak.id = ul.api_key_id
		 WHERE ul.user_id = $1
		   AND (ul.input_tokens + ul.output_tokens) > 0
		   AND (
		     LOWER(COALESCE(ul.user_agent, '')) LIKE '%loomex-agent%'
		     OR LOWER(COALESCE(ak.name, '')) LIKE 'loomex agent%'
		     OR LOWER(COALESCE(ak.name, '')) LIKE 'desktop agent%'
		   )`,
		in.InviteeID,
	).Scan(&agentRequestCount); err != nil {
		return nil, err
	}
	if agentRequestCount < minReq {
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return &service.LoomexAgentInviteActivateResult{
			Status:    "awaiting_first_use",
			InviterID: inviterID.Int64,
			DailyCap:  in.DailyCap,
			Message:   "完成首次 Loomex Agent 对话后将自动为邀请人发放签到几率暴击卡",
		}, nil
	}

	// 7. Anti-fraud: Inviter active-user threshold (prevents zero-cost A->B->C multi-account daisy chains)
	var inviterHistoricalUse float64
	if err = tx.QueryRowContext(
		ctx,
		`SELECT COALESCE(SUM(actual_cost), 0)::double precision
		 FROM usage_logs
		 WHERE user_id = $1 AND actual_cost > 0`,
		inviterID.Int64,
	).Scan(&inviterHistoricalUse); err != nil {
		return nil, err
	}
	if inviterTotalRecharged <= 0 && inviterHistoricalUse < in.InviterMinUsage {
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return &service.LoomexAgentInviteActivateResult{
			Status:    "inviter_not_eligible",
			InviterID: inviterID.Int64,
			DailyCap:  in.DailyCap,
			Reason:    "inviter_below_active_threshold",
			Message:   fmt.Sprintf("邀请人需满足历史消费满 $%.2f 或有充值记录方可领取邀请福利", in.InviterMinUsage),
		}, nil
	}

	// 8. Enforce inviter strict daily cap (default 3/day) under FOR UPDATE lock on inviter row
	var todayGranted int
	if err = tx.QueryRowContext(
		ctx,
		`SELECT COUNT(*)
		 FROM loomex_agent_invite_rewards
		 WHERE inviter_id = $1 AND play_date = $2 AND status = 'granted'`,
		inviterID.Int64,
		playDateStr,
	).Scan(&todayGranted); err != nil {
		return nil, err
	}
	if todayGranted >= in.DailyCap {
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return &service.LoomexAgentInviteActivateResult{
			Status:     "daily_cap_reached",
			InviterID:  inviterID.Int64,
			TodayCount: todayGranted,
			DailyCap:   in.DailyCap,
			Reason:     "inviter_daily_cap_reached",
			Message:    fmt.Sprintf("邀请人今日邀请福利已达上限（%d/%d）", todayGranted, in.DailyCap),
		}, nil
	}

	// 9. Grant invite reward atomically: crit_card (default) or legacy welfare balance
	operationID := fmt.Sprintf("agent_invite:%d:%d", inviterID.Int64, in.InviteeID)
	rewardMode := strings.ToLower(strings.TrimSpace(in.RewardMode))
	if rewardMode != service.LoomexAgentInviteRewardModeWelfare {
		rewardMode = service.LoomexAgentInviteRewardModeCritCard
	}

	if rewardMode == service.LoomexAgentInviteRewardModeCritCard {
		cardCount := in.CritCardCount
		if cardCount < 1 {
			cardCount = service.DefaultLoomexAgentInviteCritCards
		}
		ttlDays := in.CritCardTTLDays
		if ttlDays < 1 {
			ttlDays = service.DefaultLoomexAgentInviteCritTTLDays
		}
		probBoost := in.CritCardProbBoost
		if probBoost <= 0 {
			probBoost = service.DefaultLoomexAgentInviteCritProbBoost
		}
		critMult := in.CritCardMultiplier
		if critMult < 1 {
			critMult = service.DefaultLoomexAgentInviteCritMultiplier
		}
		makeupCount := in.MakeupCardCount
		if makeupCount < 0 {
			makeupCount = 0
		}
		makeupTTL := in.MakeupCardTTLDays
		if makeupTTL < 1 {
			makeupTTL = service.DefaultLoomexAgentInviteMakeupTTLDays
		}

		_, err = tx.ExecContext(
			ctx,
			`INSERT INTO loomex_agent_invite_rewards (
				inviter_id, invitee_id, play_date, hardware_hash, device_id,
				inviter_ip, invitee_ip, inviter_subnet, invitee_subnet,
				os, arch, app_version, is_vm, reward_type, reward_amount, crit_card_count, makeup_card_count, status, risk_reason,
				operation_id, granted_at, created_at, updated_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,'crit_card',0,$14,$15,'granted','',$16,NOW(),NOW(),NOW())`,
			inviterID.Int64, in.InviteeID, playDateStr, in.HardwareHash, in.DeviceID,
			inviterIPNorm, inviteeIPNorm, inviterSubnet, inviteeSubnet,
			in.OS, in.Arch, in.AppVersion, in.IsVM, cardCount, makeupCount, operationID,
		)
		if err != nil {
			return nil, err
		}

		expiresAt := time.Now().AddDate(0, 0, ttlDays)
		for i := 1; i <= cardCount; i++ {
			sourceRef := fmt.Sprintf("%s:%d", operationID, i)
			if _, err = tx.ExecContext(
				ctx,
				`INSERT INTO checkin_crit_cards (
					user_id, source, source_ref, prob_boost, reward_multiplier, status, expires_at
				) VALUES ($1, 'agent_invite', $2, $3, $4, 'available', $5)
				ON CONFLICT (source, source_ref) WHERE source_ref <> '' DO NOTHING`,
				inviterID.Int64, sourceRef, probBoost, critMult, expiresAt,
			); err != nil {
				return nil, err
			}
		}

		if makeupCount > 0 {
			makeupExpiresAt := time.Now().AddDate(0, 0, makeupTTL)
			for i := 1; i <= makeupCount; i++ {
				sourceRef := fmt.Sprintf("%s:makeup:%d", operationID, i)
				if _, err = tx.ExecContext(
					ctx,
					`INSERT INTO checkin_makeup_cards (
						user_id, source, source_ref, status, expires_at
					) VALUES ($1, 'agent_invite', $2, 'available', $3)
					ON CONFLICT (source, source_ref) WHERE source_ref <> '' DO NOTHING`,
					inviterID.Int64, sourceRef, makeupExpiresAt,
				); err != nil {
					return nil, err
				}
			}
		}

		if err = tx.Commit(); err != nil {
			return nil, err
		}

		msg := fmt.Sprintf("已为邀请人发放 %d 张签到几率暴击卡（+%.0f%% 中奖率 / %.1f× 暴击）", cardCount, probBoost, critMult)
		if makeupCount > 0 {
			msg = fmt.Sprintf("已为邀请人发放 %d 张暴击卡 + %d 张补签卡", cardCount, makeupCount)
		}
		return &service.LoomexAgentInviteActivateResult{
			Status:             service.LoomexAgentInviteStatusGranted,
			RewardMode:         service.LoomexAgentInviteRewardModeCritCard,
			InviterID:          inviterID.Int64,
			RewardAmount:       0,
			CritCardsGranted:   cardCount,
			MakeupCardsGranted: makeupCount,
			TodayCount:         todayGranted + 1,
			DailyCap:           in.DailyCap,
			AlreadySettled:     true,
			WelfareCredited:    false,
			Message:            msg,
		}, nil
	}

	notes := fmt.Sprintf("Loomex Agent 邀请首次使用福利奖励（被邀请用户 #%d，设备 %s）", in.InviteeID, in.DeviceID)
	_, err = tx.ExecContext(
		ctx,
		`INSERT INTO loomex_agent_invite_rewards (
			inviter_id, invitee_id, play_date, hardware_hash, device_id,
			inviter_ip, invitee_ip, inviter_subnet, invitee_subnet,
			os, arch, app_version, is_vm, reward_type, reward_amount, crit_card_count, status, risk_reason,
			operation_id, granted_at, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,'welfare',$14,0,'granted','',$15,NOW(),NOW(),NOW())`,
		inviterID.Int64, in.InviteeID, playDateStr, in.HardwareHash, in.DeviceID,
		inviterIPNorm, inviteeIPNorm, inviterSubnet, inviteeSubnet,
		in.OS, in.Arch, in.AppVersion, in.IsVM, in.RewardAmount, operationID,
	)
	if err != nil {
		return nil, err
	}

	if _, err = applyWalletDelta(
		ctx,
		tx,
		inviterID.Int64,
		service.WalletBalance{Gift: in.RewardAmount},
		"agent_invite_reward",
		operationID,
		0,
		nil,
		notes,
	); err != nil {
		return nil, err
	}

	if err = tx.Commit(); err != nil {
		return nil, err
	}

	return &service.LoomexAgentInviteActivateResult{
		Status:          service.LoomexAgentInviteStatusGranted,
		RewardMode:      service.LoomexAgentInviteRewardModeWelfare,
		InviterID:       inviterID.Int64,
		RewardAmount:    in.RewardAmount,
		TodayCount:      todayGranted + 1,
		DailyCap:        in.DailyCap,
		AlreadySettled:  true,
		WelfareCredited: true,
		Message:         fmt.Sprintf("已为邀请人发放 $%.2f 福利余额", in.RewardAmount),
	}, nil
}

func (r *loomexAgentRepository) ListInviteRewardsAdmin(
	ctx context.Context,
	filter service.LoomexAgentInviteAdminFilter,
) ([]service.LoomexAgentInviteRecord, int64, error) {
	if r == nil || r.db == nil {
		return []service.LoomexAgentInviteRecord{}, 0, nil
	}
	where := make([]string, 0, 2)
	args := make([]any, 0, 4)
	argIdx := 1

	if s := strings.TrimSpace(filter.Status); s != "" && s != "all" {
		where = append(where, fmt.Sprintf("r.status = $%d", argIdx))
		args = append(args, s)
		argIdx++
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := "%" + kw + "%"
		where = append(where, fmt.Sprintf(
			"(iu.email ILIKE $%d OR eu.email ILIKE $%d OR r.hardware_hash ILIKE $%d OR r.invitee_ip ILIKE $%d OR r.risk_reason ILIKE $%d)",
			argIdx, argIdx, argIdx, argIdx, argIdx,
		))
		args = append(args, like)
		argIdx++
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "WHERE " + strings.Join(where, " AND ")
	}

	var total int64
	countSQL := fmt.Sprintf(`
		SELECT COUNT(*)
		FROM loomex_agent_invite_rewards r
		LEFT JOIN users iu ON iu.id = r.inviter_id
		LEFT JOIN users eu ON eu.id = r.invitee_id
		%s`, whereSQL)
	if err := r.db.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	offset := (filter.Page - 1) * filter.PageSize
	queryArgs := append(append([]any{}, args...), filter.PageSize, offset)
	listSQL := fmt.Sprintf(`
		SELECT r.id, r.inviter_id, COALESCE(iu.email, ''),
		       r.invitee_id, COALESCE(eu.email, ''),
		       TO_CHAR(r.play_date, 'YYYY-MM-DD'),
		       r.hardware_hash, r.device_id, r.inviter_ip, r.invitee_ip,
		       r.os, r.arch, r.app_version, r.is_vm,
		       COALESCE(r.reward_type, 'welfare'), r.reward_amount::double precision, COALESCE(r.crit_card_count, 0), COALESCE(r.makeup_card_count, 0),
		       r.status, r.risk_reason,
		       r.granted_at, r.revoked_at, r.created_at
		FROM loomex_agent_invite_rewards r
		LEFT JOIN users iu ON iu.id = r.inviter_id
		LEFT JOIN users eu ON eu.id = r.invitee_id
		%s
		ORDER BY r.created_at DESC
		LIMIT $%d OFFSET $%d`, whereSQL, argIdx, argIdx+1)

	rows, err := r.db.QueryContext(ctx, listSQL, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]service.LoomexAgentInviteRecord, 0)
	for rows.Next() {
		var rec service.LoomexAgentInviteRecord
		var grantedAt, revokedAt sql.NullTime
		if scanErr := rows.Scan(
			&rec.ID,
			&rec.InviterID,
			&rec.InviterEmail,
			&rec.InviteeID,
			&rec.InviteeEmail,
			&rec.PlayDate,
			&rec.HardwareHash,
			&rec.DeviceID,
			&rec.InviterIP,
			&rec.InviteeIP,
			&rec.OS,
			&rec.Arch,
			&rec.AppVersion,
			&rec.IsVM,
			&rec.RewardType,
			&rec.RewardAmount,
			&rec.CritCardCount,
			&rec.MakeupCardCount,
			&rec.Status,
			&rec.RiskReason,
			&grantedAt,
			&revokedAt,
			&rec.CreatedAt,
		); scanErr != nil {
			return nil, 0, scanErr
		}
		if grantedAt.Valid {
			t := grantedAt.Time
			rec.GrantedAt = &t
		}
		if revokedAt.Valid {
			t := revokedAt.Time
			rec.RevokedAt = &t
		}
		items = append(items, rec)
	}
	return items, total, rows.Err()
}

func (r *loomexAgentRepository) RevokeInviteReward(
	ctx context.Context,
	rewardID, actorID int64,
	reason string,
) (inviterID int64, err error) {
	if r == nil || r.db == nil || rewardID <= 0 {
		return 0, service.ErrLoomexInviteRewardNotFound
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	var status, rewardType, operationID string
	var rewardAmount float64
	err = tx.QueryRowContext(
		ctx,
		`SELECT inviter_id, status, COALESCE(reward_type, 'welfare'), reward_amount::double precision, COALESCE(operation_id, '')
		 FROM loomex_agent_invite_rewards
		 WHERE id = $1
		 FOR UPDATE`,
		rewardID,
	).Scan(&inviterID, &status, &rewardType, &rewardAmount, &operationID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, service.ErrLoomexInviteRewardNotFound
	}
	if err != nil {
		return 0, err
	}
	if status != service.LoomexAgentInviteStatusGranted {
		if err = tx.Commit(); err != nil {
			return 0, err
		}
		return inviterID, nil
	}

	var actorArg any
	if actorID > 0 {
		actorArg = actorID
	}
	if rewardType == service.LoomexAgentInviteRewardModeCritCard && operationID != "" {
		if _, err = tx.ExecContext(
			ctx,
			`UPDATE checkin_crit_cards
			 SET status = 'revoked', revoked_at = NOW(), revoked_by = $2
			 WHERE user_id = $1 AND source = 'agent_invite' AND source_ref LIKE $3 AND status = 'available'`,
			inviterID, actorArg, operationID+":%",
		); err != nil {
			return 0, err
		}
		if _, err = tx.ExecContext(
			ctx,
			`UPDATE checkin_makeup_cards
			 SET status = 'revoked', revoked_at = NOW(), revoked_by = $2
			 WHERE user_id = $1 AND source = 'agent_invite' AND source_ref LIKE $3 AND status = 'available'`,
			inviterID, actorArg, operationID+":makeup:%",
		); err != nil {
			return 0, err
		}
	} else if rewardAmount > 0 {
		wallet, err := lockWallet(ctx, tx, inviterID)
		if err != nil {
			return 0, err
		}
		deductGift := math.Min(wallet.Gift, rewardAmount)
		if deductGift > 0 {
			var actorPtr *int64
			if actorID > 0 {
				actorPtr = &actorID
			}
			notes := "管理员撤销 Loomex Agent 邀请违规福利奖励"
			if reason != "" {
				notes += "：" + reason
			}
			if _, err = applyWalletDelta(
				ctx,
				tx,
				inviterID,
				service.WalletBalance{Gift: -deductGift},
				"agent_invite_revoke",
				fmt.Sprintf("agent_invite_revoke:%d", rewardID),
				0,
				actorPtr,
				notes,
			); err != nil {
				return 0, err
			}
		}
	}

	finalReason := reason
	if finalReason == "" {
		finalReason = "revoked_by_admin"
	}
	if _, err = tx.ExecContext(
		ctx,
		`UPDATE loomex_agent_invite_rewards
		 SET status = 'revoked', risk_reason = $2, revoked_at = NOW(), revoked_by = $3, updated_at = NOW()
		 WHERE id = $1`,
		rewardID,
		finalReason,
		actorArg,
	); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return inviterID, nil
}
