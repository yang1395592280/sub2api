package admin

import (
	"errors"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// ListCommunityPlugins lists all community plugins across all statuses for moderation.
// GET /api/v1/admin/agent/plugins
func (h *LoomexAgentHandler) ListCommunityPlugins(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "30"))
	items, total, err := h.agentService.ListAdminCommunityPlugins(c.Request.Context(), service.CommunityPluginListFilter{
		Keyword:  c.Query("keyword"),
		Category: c.Query("category"),
		Tier:     c.Query("tier"),
		Status:   c.Query("status"),
		Sort:     c.DefaultQuery("sort", "latest"),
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

// UpdateCommunityPluginStatus allows admins to take down (ban), restore, or feature a community plugin.
// POST /api/v1/admin/agent/plugins/:id/status
func (h *LoomexAgentHandler) UpdateCommunityPluginStatus(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid plugin id")
		return
	}
	var req service.CommunityPluginAdminStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid status payload")
		return
	}
	updated, err := h.agentService.UpdateAdminCommunityPluginStatus(c.Request.Context(), id, req)
	if err != nil {
		if errors.Is(err, service.ErrCommunityPluginNotFound) {
			response.NotFound(c, err.Error())
			return
		}
		if errors.Is(err, service.ErrCommunityPluginInvalid) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}

// ListCommunityPluginReports returns user abuse/bug reports for a community plugin.
// GET /api/v1/admin/agent/plugins/:id/reports
func (h *LoomexAgentHandler) ListCommunityPluginReports(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid plugin id")
		return
	}
	items, err := h.agentService.ListAdminCommunityPluginReports(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": items})
}
