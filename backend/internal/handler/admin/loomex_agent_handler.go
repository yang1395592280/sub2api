package admin

import (
	"database/sql"
	"errors"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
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
