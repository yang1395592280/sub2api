package admin

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type LoomexAgentHandler struct {
	agentService    *service.LoomexAgentService
	feedbackService *service.FeedbackService
}

func NewLoomexAgentHandler(agentService *service.LoomexAgentService, feedbackService *service.FeedbackService) *LoomexAgentHandler {
	return &LoomexAgentHandler{
		agentService:    agentService,
		feedbackService: feedbackService,
	}
}

// GetOnlineStats returns live online users/devices and breakdown for Loomex Agent.
// GET /api/v1/admin/agent/online
func (h *LoomexAgentHandler) GetOnlineStats(c *gin.Context) {
	stats, err := h.agentService.GetOnlineStats(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, stats)
}

// GetUsageAnalytics returns historical usage trends, top models and top users for Loomex Agent.
// GET /api/v1/admin/agent/usage-stats?days=14&timezone=Asia/Shanghai
func (h *LoomexAgentHandler) GetUsageAnalytics(c *gin.Context) {
	days := 14
	if raw := strings.TrimSpace(c.Query("days")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 90 {
			response.BadRequest(c, "Invalid days parameter (1-90)")
			return
		}
		days = parsed
	}
	userTZ := strings.TrimSpace(c.Query("timezone"))
	now := timezone.NowInUserLocation(userTZ)
	startTime := timezone.StartOfDayInUserLocation(now.AddDate(0, 0, -(days-1)), userTZ)
	endTime := timezone.StartOfDayInUserLocation(now.AddDate(0, 0, 1), userTZ)

	if startDateStr := strings.TrimSpace(c.Query("start_date")); startDateStr != "" {
		t, err := timezone.ParseInUserLocation("2006-01-02", startDateStr, userTZ)
		if err != nil {
			response.BadRequest(c, "Invalid start_date format, use YYYY-MM-DD")
			return
		}
		startTime = t
	}
	if endDateStr := strings.TrimSpace(c.Query("end_date")); endDateStr != "" {
		t, err := timezone.ParseInUserLocation("2006-01-02", endDateStr, userTZ)
		if err != nil {
			response.BadRequest(c, "Invalid end_date format, use YYYY-MM-DD")
			return
		}
		endTime = t.AddDate(0, 0, 1)
	}
	if !endTime.After(startTime) {
		response.BadRequest(c, "end_date must be >= start_date")
		return
	}
	computedDays := int(endTime.Sub(startTime).Hours() / 24)
	if computedDays < 1 {
		computedDays = 1
	}

	analytics, err := h.agentService.GetUsageAnalytics(c.Request.Context(), startTime, endTime, userTZ, computedDays)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, analytics)
}

// GetSettings returns Loomex Agent discount & online configuration.
// GET /api/v1/admin/agent/settings
func (h *LoomexAgentHandler) GetSettings(c *gin.Context) {
	response.Success(c, h.agentService.GetSettings(c.Request.Context()))
}

// UpdateSettings updates Loomex Agent discount & online configuration.
// PUT /api/v1/admin/agent/settings
func (h *LoomexAgentHandler) UpdateSettings(c *gin.Context) {
	var req service.LoomexAgentSettings
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid agent settings payload")
		return
	}
	updated, err := h.agentService.UpdateSettings(c.Request.Context(), req)
	if err != nil {
		if errors.Is(err, service.ErrLoomexAgentInvalidSettings) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}

// GetInviteConfig returns Loomex Agent invite welfare reward configuration.
// GET /api/v1/admin/agent/invite-config
func (h *LoomexAgentHandler) GetInviteConfig(c *gin.Context) {
	response.Success(c, h.agentService.GetInviteConfig(c.Request.Context()))
}

// UpdateInviteConfig updates Loomex Agent invite welfare reward switch, amount and anti-fraud thresholds.
// PUT /api/v1/admin/agent/invite-config
func (h *LoomexAgentHandler) UpdateInviteConfig(c *gin.Context) {
	var req service.LoomexAgentInviteConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid agent invite config payload")
		return
	}
	updated, err := h.agentService.UpdateInviteConfig(c.Request.Context(), req)
	if err != nil {
		if errors.Is(err, service.ErrLoomexInviteInvalidConfig) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}

// ListFeedbacks lists all users' feedbacks with filters.
// GET /api/v1/admin/feedbacks
func (h *LoomexAgentHandler) ListFeedbacks(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	items, total, err := h.feedbackService.ListAllFeedbacks(c.Request.Context(), service.FeedbackListFilter{
		Status:   c.Query("status"),
		Category: c.Query("category"),
		Keyword:  c.Query("keyword"),
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"items":     items,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

// ReplyFeedback updates status and/or writes an admin reply for a user feedback item.
// PATCH /api/v1/admin/feedbacks/:id
func (h *LoomexAgentHandler) ReplyFeedback(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Admin not authenticated")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid feedback id")
		return
	}
	var req struct {
		Status     string `json:"status"`
		AdminReply string `json:"admin_reply"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid feedback update payload")
		return
	}
	updated, err := h.feedbackService.Reply(c.Request.Context(), id, req.Status, req.AdminReply, subject.UserID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			response.NotFound(c, "Feedback not found")
			return
		}
		if errors.Is(err, service.ErrFeedbackInvalidStatus) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}

// ListInviteRewards lists Loomex Agent first-use invite welfare reward & risk-blocked records.
// GET /api/v1/admin/agent/invite-rewards
func (h *LoomexAgentHandler) ListInviteRewards(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	items, total, err := h.agentService.ListInviteRewardsAdmin(c.Request.Context(), service.LoomexAgentInviteAdminFilter{
		Status:   c.Query("status"),
		Keyword:  c.Query("keyword"),
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"items":     items,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

// RevokeInviteReward revokes a granted Loomex Agent invite reward and deducts gift_balance.
// POST /api/v1/admin/agent/invite-rewards/:id/revoke
func (h *LoomexAgentHandler) RevokeInviteReward(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Admin not authenticated")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid reward id")
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&req)
	if err := h.agentService.RevokeInviteReward(c.Request.Context(), id, subject.UserID, req.Reason); err != nil {
		if errors.Is(err, service.ErrLoomexInviteRewardNotFound) {
			response.NotFound(c, "Invite reward record not found")
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"revoked": true})
}

func parseAdminAgentDateRange(c *gin.Context, defaultDays int) (time.Time, time.Time, string, int, bool) {
	days := defaultDays
	if raw := strings.TrimSpace(c.Query("days")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 90 {
			response.BadRequest(c, "Invalid days parameter (1-90)")
			return time.Time{}, time.Time{}, "", 0, false
		}
		days = parsed
	}
	userTZ := strings.TrimSpace(c.Query("timezone"))
	now := timezone.NowInUserLocation(userTZ)
	startTime := timezone.StartOfDayInUserLocation(now.AddDate(0, 0, -(days-1)), userTZ)
	endTime := timezone.StartOfDayInUserLocation(now.AddDate(0, 0, 1), userTZ)

	if startDateStr := strings.TrimSpace(c.Query("start_date")); startDateStr != "" {
		t, err := timezone.ParseInUserLocation("2006-01-02", startDateStr, userTZ)
		if err != nil {
			response.BadRequest(c, "Invalid start_date format, use YYYY-MM-DD")
			return time.Time{}, time.Time{}, "", 0, false
		}
		startTime = t
	}
	if endDateStr := strings.TrimSpace(c.Query("end_date")); endDateStr != "" {
		t, err := timezone.ParseInUserLocation("2006-01-02", endDateStr, userTZ)
		if err != nil {
			response.BadRequest(c, "Invalid end_date format, use YYYY-MM-DD")
			return time.Time{}, time.Time{}, "", 0, false
		}
		endTime = t.AddDate(0, 0, 1)
	}
	if !endTime.After(startTime) {
		response.BadRequest(c, "end_date must be >= start_date")
		return time.Time{}, time.Time{}, "", 0, false
	}
	computedDays := int(endTime.Sub(startTime).Hours() / 24)
	if computedDays < 1 {
		computedDays = 1
	}
	return startTime, endTime, userTZ, computedDays, true
}

func isForceRefreshQuery(c *gin.Context) bool {
	v := strings.TrimSpace(c.Query("refresh"))
	return v == "1" || strings.EqualFold(v, "true")
}

// GetRealtimeOverview returns live online stats, 24h/7d snapshot series, device assets, and version health.
// GET /api/v1/admin/agent/realtime-overview?hours=24
func (h *LoomexAgentHandler) GetRealtimeOverview(c *gin.Context) {
	hours := 24
	if raw := strings.TrimSpace(c.Query("hours")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 1 && parsed <= 168 {
			hours = parsed
		}
	}
	data, err := h.agentService.GetRealtimeOverview(c.Request.Context(), hours)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, data)
}

// ListAllDevices returns paginated historical & online Loomex Agent devices with search/filter.
// GET /api/v1/admin/agent/devices
func (h *LoomexAgentHandler) ListAllDevices(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	onlineOnly := strings.TrimSpace(c.Query("online_only")) == "1" || strings.EqualFold(strings.TrimSpace(c.Query("online_only")), "true")
	items, total, err := h.agentService.ListAllDevicesAdmin(c.Request.Context(), service.LoomexAgentAdminDeviceFilter{
		Keyword:    c.Query("keyword"),
		OS:         c.Query("os"),
		Version:    c.Query("version"),
		OnlineOnly: onlineOnly,
		Page:       page,
		PageSize:   pageSize,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"items":     items,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

// KickDevice forcibly revokes active sessions for a specific user device.
// POST /api/v1/admin/agent/devices/kick
func (h *LoomexAgentHandler) KickDevice(c *gin.Context) {
	var req struct {
		UserID   int64  `json:"user_id"`
		DeviceID string `json:"device_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.UserID <= 0 || strings.TrimSpace(req.DeviceID) == "" {
		response.BadRequest(c, "user_id and device_id are required")
		return
	}
	revoked, err := h.agentService.KickUserDevice(c.Request.Context(), req.UserID, req.DeviceID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"kicked": true, "revoked_sessions": revoked})
}

// GetGrowthAnalytics returns DAU/WAU/MAU, conversion funnel, cohort retention, 24x7 heatmap, and churn risks.
// GET /api/v1/admin/agent/growth-stats?days=30&timezone=Asia/Shanghai
func (h *LoomexAgentHandler) GetGrowthAnalytics(c *gin.Context) {
	startTime, endTime, userTZ, computedDays, ok := parseAdminAgentDateRange(c, 30)
	if !ok {
		return
	}
	data, err := h.agentService.GetGrowthAnalytics(c.Request.Context(), startTime, endTime, userTZ, computedDays, isForceRefreshQuery(c))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, data)
}

// ExportUsageAnalyticsCSV exports daily Loomex Agent usage & discount subsidy data as CSV.
// GET /api/v1/admin/agent/usage-stats/export?days=14&timezone=Asia/Shanghai
func (h *LoomexAgentHandler) ExportUsageAnalyticsCSV(c *gin.Context) {
	startTime, endTime, userTZ, computedDays, ok := parseAdminAgentDateRange(c, 14)
	if !ok {
		return
	}
	analytics, err := h.agentService.GetUsageAnalytics(c.Request.Context(), startTime, endTime, userTZ, computedDays)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	var buf bytes.Buffer
	// Write UTF-8 BOM so Excel opens Chinese headers without mojibake.
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"日期", "App活跃用户(DAU)", "App请求数", "App Token", "App实际消费(USD)", "折扣立省(USD)", "全站消费(USD)", "全站请求数", "App消费占比(%)"})
	for _, pt := range analytics.Daily {
		_ = w.Write([]string{
			pt.Date,
			strconv.FormatInt(pt.ActiveUsers, 10),
			strconv.FormatInt(pt.AppRequests, 10),
			strconv.FormatInt(pt.AppTokens, 10),
			fmt.Sprintf("%.6f", pt.AppActualCost),
			fmt.Sprintf("%.6f", pt.DiscountSaved),
			fmt.Sprintf("%.6f", pt.SiteActualCost),
			strconv.FormatInt(pt.SiteRequests, 10),
			fmt.Sprintf("%.2f", pt.AppCostSharePct),
		})
	}
	w.Flush()
	filename := fmt.Sprintf("loomex-agent-usage-%s-to-%s.csv", analytics.Summary.StartDate, analytics.Summary.EndDate)
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}

// GetInviteAnalytics returns invite funnel, daily trends, risk block reasons, and KOC leaderboard.
// GET /api/v1/admin/agent/invite-stats?days=30&timezone=Asia/Shanghai
func (h *LoomexAgentHandler) GetInviteAnalytics(c *gin.Context) {
	startTime, endTime, userTZ, computedDays, ok := parseAdminAgentDateRange(c, 30)
	if !ok {
		return
	}
	data, err := h.agentService.GetInviteAnalytics(c.Request.Context(), startTime, endTime, userTZ, computedDays, isForceRefreshQuery(c))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, data)
}

// GetRiskAnalytics returns anti-cheat rejection trends, shared hardware multi-account alerts, and multi-device alerts.
// GET /api/v1/admin/agent/risk-stats?days=30&timezone=Asia/Shanghai
func (h *LoomexAgentHandler) GetRiskAnalytics(c *gin.Context) {
	startTime, endTime, userTZ, computedDays, ok := parseAdminAgentDateRange(c, 30)
	if !ok {
		return
	}
	data, err := h.agentService.GetRiskAnalytics(c.Request.Context(), startTime, endTime, userTZ, computedDays, isForceRefreshQuery(c))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, data)
}

// GetEcosystemAnalytics returns PC x Mobile remote sync stats, release/OTA distribution, feedback SLA, and plugin stats.
// GET /api/v1/admin/agent/ecosystem-stats?days=30&timezone=Asia/Shanghai
func (h *LoomexAgentHandler) GetEcosystemAnalytics(c *gin.Context) {
	startTime, endTime, userTZ, computedDays, ok := parseAdminAgentDateRange(c, 30)
	if !ok {
		return
	}
	data, err := h.agentService.GetEcosystemAnalytics(c.Request.Context(), startTime, endTime, userTZ, computedDays, isForceRefreshQuery(c))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, data)
}

// GetOpsNotice returns client announcement & minimum version upgrade guidance config.
// GET /api/v1/admin/agent/ops-notice
func (h *LoomexAgentHandler) GetOpsNotice(c *gin.Context) {
	response.Success(c, h.agentService.GetOpsNotice(c.Request.Context()))
}

// UpdateOpsNotice updates client announcement & minimum version upgrade guidance config.
// PUT /api/v1/admin/agent/ops-notice
func (h *LoomexAgentHandler) UpdateOpsNotice(c *gin.Context) {
	var req service.LoomexAgentOpsNotice
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid ops notice payload")
		return
	}
	updated, err := h.agentService.UpdateOpsNotice(c.Request.Context(), req)
	if err != nil {
		if errors.Is(err, service.ErrLoomexAgentInvalidOpsNotice) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}

// GetDailyBriefingConfig returns Horizon-style daily AI briefing configuration (API key masked).
// GET /api/v1/admin/agent/briefings/config
func (h *LoomexAgentHandler) GetDailyBriefingConfig(c *gin.Context) {
	response.Success(c, h.agentService.GetDailyBriefingConfigView(c.Request.Context()))
}

// UpdateDailyBriefingConfig updates Horizon-style daily AI briefing configuration.
// PUT /api/v1/admin/agent/briefings/config
func (h *LoomexAgentHandler) UpdateDailyBriefingConfig(c *gin.Context) {
	var req service.LoomexDailyBriefingConfigUpdateReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid daily briefing config payload")
		return
	}
	updated, err := h.agentService.UpdateDailyBriefingConfig(c.Request.Context(), req)
	if err != nil {
		if errors.Is(err, service.ErrLoomexBriefingInvalidConfig) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}

// GetDailyBriefingStatus returns live execution status & token consumption of the briefing pipeline.
// GET /api/v1/admin/agent/briefings/status
func (h *LoomexAgentHandler) GetDailyBriefingStatus(c *gin.Context) {
	response.Success(c, h.agentService.GetDailyBriefingStatus())
}

// TriggerDailyBriefingGenerate kicks off an immediate background briefing run.
// POST /api/v1/admin/agent/briefings/generate
func (h *LoomexAgentHandler) TriggerDailyBriefingGenerate(c *gin.Context) {
	var req struct {
		Date string `json:"date"`
	}
	_ = c.ShouldBindJSON(&req)
	status, err := h.agentService.TriggerDailyBriefingGeneration(c.Request.Context(), req.Date)
	if err != nil {
		if errors.Is(err, service.ErrLoomexBriefingAlreadyRun) {
			response.Error(c, http.StatusConflict, err.Error())
			return
		}
		if errors.Is(err, service.ErrLoomexBriefingInvalidConfig) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, status)
}

// ListDailyBriefings returns stored daily briefings for admin review.
// GET /api/v1/admin/agent/briefings?limit=30
func (h *LoomexAgentHandler) ListDailyBriefings(c *gin.Context) {
	limit := 30
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 60 {
			limit = parsed
		}
	}
	items, err := h.agentService.ListDailyBriefings(c.Request.Context(), 0, limit, true)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, items)
}

// DeleteDailyBriefing deletes a daily briefing issue by id.
// DELETE /api/v1/admin/agent/briefings/:id
func (h *LoomexAgentHandler) DeleteDailyBriefing(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid briefing id")
		return
	}
	if err := h.agentService.DeleteDailyBriefing(c.Request.Context(), id); err != nil {
		if errors.Is(err, service.ErrLoomexBriefingNotFound) {
			response.NotFound(c, "Daily briefing not found")
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"message": "deleted"})
}
