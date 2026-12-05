package admin

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"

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
