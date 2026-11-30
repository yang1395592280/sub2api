package handler

import (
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

func (h *LoomexAgentHandler) Service() *service.LoomexAgentService {
	if h == nil {
		return nil
	}
	return h.agentService
}

func (h *LoomexAgentHandler) RegisterSession(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req service.LoomexAgentRegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid agent session request")
		return
	}
	res, err := h.agentService.RegisterSession(c.Request.Context(), subject.UserID, req, middleware.SecurityClientIP(c))
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, res)
}

func (h *LoomexAgentHandler) Heartbeat(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req service.LoomexAgentHeartbeatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid heartbeat request")
		return
	}
	res, err := h.agentService.Heartbeat(c.Request.Context(), subject.UserID, req, middleware.SecurityClientIP(c))
	if err != nil {
		if errors.Is(err, service.ErrLoomexAgentSessionInvalid) {
			response.Unauthorized(c, "Agent session expired")
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

func (h *LoomexAgentHandler) Offline(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req struct {
		SessionToken string `json:"session_token"`
	}
	_ = c.ShouldBindJSON(&req)
	_ = h.agentService.Offline(c.Request.Context(), subject.UserID, req.SessionToken)
	response.Success(c, gin.H{"ok": true})
}

func (h *LoomexAgentHandler) ListDevices(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	items, err := h.agentService.ListUserDevices(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": items})
}

func (h *LoomexAgentHandler) RenameDevice(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req struct {
		DeviceName string `json:"device_name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid device rename request")
		return
	}
	if err := h.agentService.RenameUserDevice(c.Request.Context(), subject.UserID, c.Param("device_id"), req.DeviceName); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{"ok": true})
}

func (h *LoomexAgentHandler) DeleteDevice(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	if err := h.agentService.DeleteUserDevice(c.Request.Context(), subject.UserID, c.Param("device_id")); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"ok": true})
}

func (h *LoomexAgentHandler) SubmitFeedback(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req struct {
		Source     string `json:"source"`
		Category   string `json:"category"`
		Content    string `json:"content"`
		AppVersion string `json:"app_version"`
		OSInfo     string `json:"os_info"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "无效的反馈参数")
		return
	}
	item, err := h.feedbackService.Submit(c.Request.Context(), subject.UserID, service.CreateFeedbackInput{
		Source:     req.Source,
		Category:   req.Category,
		Content:    req.Content,
		AppVersion: req.AppVersion,
		OSInfo:     req.OSInfo,
	})
	if err != nil {
		if errors.Is(err, service.ErrFeedbackInvalidContent) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, item)
}

func (h *LoomexAgentHandler) ListMyFeedbacks(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	items, total, err := h.feedbackService.ListMyFeedbacks(c.Request.Context(), subject.UserID, page, pageSize)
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
