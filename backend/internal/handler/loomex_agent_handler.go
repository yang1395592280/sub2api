package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"go.uber.org/zap"
)

var agentRemoteWSUpgrader = websocket.Upgrader{
	ReadBufferSize:  8192,
	WriteBufferSize: 8192,
	CheckOrigin: func(r *http.Request) bool {
		// Authentication is enforced strictly by JWT before upgrade.
		return true
	},
}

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

// validateLoomexAgentControlHeaders ensures /api/v1/agent/session/register and /heartbeat
// originate from the official Loomex Agent desktop app rather than third-party plugins (e.g. Magpie).
func validateLoomexAgentControlHeaders(c *gin.Context, userID int64, endpoint string) bool {
	clientApp := strings.ToLower(strings.TrimSpace(c.GetHeader("X-Client-App")))
	if clientApp != "loomex-agent" {
		logger.FromContext(c.Request.Context()).Warn("loomex agent control endpoint rejected",
			zap.String("endpoint", endpoint),
			zap.String("reason", "missing_or_invalid_client_app_header"),
			zap.Int64("user_id", userID),
			zap.String("client_app", clientApp),
			zap.String("client_ip", middleware.SecurityClientIP(c)),
			zap.String("user_agent", c.GetHeader("User-Agent")),
		)
		return false
	}
	if blocked, reason := service.DetectExternalClientForLoomexDiscount(c.Request.Header, nil); blocked {
		logger.FromContext(c.Request.Context()).Warn("loomex agent control endpoint rejected",
			zap.String("endpoint", endpoint),
			zap.String("reason", reason),
			zap.Int64("user_id", userID),
			zap.String("client_ip", middleware.SecurityClientIP(c)),
			zap.String("user_agent", c.GetHeader("User-Agent")),
		)
		return false
	}
	return true
}

func (h *LoomexAgentHandler) RegisterSession(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	if !validateLoomexAgentControlHeaders(c, subject.UserID, "register") {
		response.Error(c, http.StatusForbidden, "Forbidden: official Loomex Agent client required")
		return
	}
	var req service.LoomexAgentRegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid agent session request")
		return
	}
	res, err := h.agentService.RegisterSession(c.Request.Context(), subject.UserID, req, middleware.SecurityClientIP(c))
	if err != nil {
		if errors.Is(err, service.ErrLoomexAgentRegisterRateLimited) {
			response.Error(c, http.StatusTooManyRequests, err.Error())
			return
		}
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
	if !validateLoomexAgentControlHeaders(c, subject.UserID, "heartbeat") {
		response.Error(c, http.StatusForbidden, "Forbidden: official Loomex Agent client required")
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
		Source     string   `json:"source"`
		Category   string   `json:"category"`
		Content    string   `json:"content"`
		Images     []string `json:"images"`
		AppVersion string   `json:"app_version"`
		OSInfo     string   `json:"os_info"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "无效的反馈参数")
		return
	}
	item, err := h.feedbackService.Submit(c.Request.Context(), subject.UserID, service.CreateFeedbackInput{
		Source:     req.Source,
		Category:   req.Category,
		Content:    req.Content,
		Images:     req.Images,
		AppVersion: req.AppVersion,
		OSInfo:     req.OSInfo,
	})
	if err != nil {
		if errors.Is(err, service.ErrFeedbackInvalidContent) || errors.Is(err, service.ErrFeedbackInvalidImages) {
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

// ── Phase 4: PC × Mobile Remote Sync & WebSocket Relay Hub ──

func (h *LoomexAgentHandler) SyncPushSnapshot(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var snap service.RemoteDeviceSnapshot
	if err := c.ShouldBindJSON(&snap); err != nil {
		response.BadRequest(c, "Invalid snapshot payload")
		return
	}
	if err := h.agentService.UpsertRemoteSnapshot(c.Request.Context(), subject.UserID, snap); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{"ok": true})
}

func (h *LoomexAgentHandler) SyncListDevices(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	devices, err := h.agentService.ListRemoteDevices(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"devices":      devices,
		"l3_relay_url": h.agentService.GetRemoteL3RelayURL(),
	})
}

func (h *LoomexAgentHandler) SyncDispatchCommand(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var cmd service.RemoteCommand
	if err := c.ShouldBindJSON(&cmd); err != nil {
		response.BadRequest(c, "Invalid command payload")
		return
	}
	dispatched, err := h.agentService.DispatchRemoteCommand(c.Request.Context(), subject.UserID, cmd)
	if err != nil {
		if errors.Is(err, service.ErrRemoteApprovalAlreadyResolved) {
			response.Error(c, http.StatusConflict, err.Error())
			return
		}
		if errors.Is(err, service.ErrRemoteCommandInvalid) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, dispatched)
}

func (h *LoomexAgentHandler) SyncPollCommands(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	deviceID := strings.TrimSpace(c.Query("device_id"))
	cmds, err := h.agentService.PollRemoteCommands(c.Request.Context(), subject.UserID, deviceID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"commands": cmds})
}

func (h *LoomexAgentHandler) SyncDispatchSignal(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var sig service.RemoteSignalMessage
	if err := c.ShouldBindJSON(&sig); err != nil {
		response.BadRequest(c, "Invalid signal payload")
		return
	}
	dispatched, err := h.agentService.DispatchRemoteSignal(c.Request.Context(), subject.UserID, sig)
	if err != nil {
		if errors.Is(err, service.ErrRemoteSignalInvalid) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, dispatched)
}

func (h *LoomexAgentHandler) SyncPollSignals(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	deviceID := strings.TrimSpace(c.Query("device_id"))
	signals, err := h.agentService.PollRemoteSignals(c.Request.Context(), subject.UserID, deviceID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"signals": signals})
}

func (h *LoomexAgentHandler) SyncIssueRelayTicket(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req struct {
		DeviceID  string `json:"device_id"`
		SessionID string `json:"session_id"`
		Role      string `json:"role"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid relay ticket payload")
		return
	}
	ticket, err := h.agentService.IssueRemoteRelayTicket(
		c.Request.Context(),
		subject.UserID,
		req.DeviceID,
		req.SessionID,
		req.Role,
	)
	if err != nil {
		if errors.Is(err, service.ErrRemoteSignalInvalid) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, ticket)
}

func (h *LoomexAgentHandler) SyncNotifyUIResolved(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req struct {
		DeviceID   string `json:"device_id"`
		RequestID  string `json:"request_id"`
		ResolvedBy string `json:"resolved_by"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid ui_resolved payload")
		return
	}
	resolvedBy := strings.TrimSpace(req.ResolvedBy)
	if resolvedBy == "" {
		resolvedBy = "pc"
	}
	claimed := h.agentService.NotifyApprovalResolved(c.Request.Context(), subject.UserID, req.DeviceID, req.RequestID, resolvedBy)
	response.Success(c, gin.H{"claimed": claimed})
}

func (h *LoomexAgentHandler) SyncUploadPreviewAsset(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req struct {
		DeviceID   string `json:"device_id"`
		Filename   string `json:"filename"`
		MimeType   string `json:"mime_type"`
		DataBase64 string `json:"data_base64"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid preview asset payload")
		return
	}
	stored, err := h.agentService.StoreRemotePreviewAsset(
		c.Request.Context(),
		subject.UserID,
		req.DeviceID,
		req.Filename,
		req.MimeType,
		req.DataBase64,
	)
	if err != nil {
		if errors.Is(err, service.ErrRemoteAssetInvalid) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"asset_id":   stored.AssetID,
		"filename":   stored.Filename,
		"mime_type":  stored.MimeType,
		"size_bytes": stored.SizeBytes,
	})
}

func (h *LoomexAgentHandler) SyncGetPreviewAsset(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	assetID := strings.TrimSpace(c.Param("asset_id"))
	data, meta, err := h.agentService.GetRemotePreviewAsset(c.Request.Context(), subject.UserID, assetID)
	if err != nil {
		if errors.Is(err, service.ErrRemoteAssetNotFound) {
			response.NotFound(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "private, max-age=3600")
	if meta.MimeType == "image/svg+xml" {
		c.Header("Content-Security-Policy", "sandbox")
	}
	c.Data(http.StatusOK, meta.MimeType, data)
}

func (h *LoomexAgentHandler) SyncWebSocket(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	role := strings.ToLower(strings.TrimSpace(c.DefaultQuery("role", "mobile")))
	if role != "pc" {
		role = "mobile"
	}
	deviceID := strings.TrimSpace(c.Query("device_id"))

	conn, err := agentRemoteWSUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	client := h.agentService.RegisterWSClient(subject.UserID, role, deviceID)
	if role == "pc" && deviceID != "" {
		h.agentService.BroadcastDevicePresence(subject.UserID, deviceID, true)
	}
	defer func() {
		h.agentService.UnregisterWSClient(client)
		if role == "pc" && deviceID != "" && !h.agentService.HasOnlineWSDevice(subject.UserID, "pc", deviceID) {
			h.agentService.BroadcastDevicePresence(subject.UserID, deviceID, false)
		}
	}()

	// Send initial devices snapshot right after mobile or pc connects.
	if role == "mobile" || role == "pc" {
		if devices, err := h.agentService.ListRemoteDevices(c.Request.Context(), subject.UserID); err == nil {
			if raw, err := json.Marshal(map[string]any{
				"type":    "initial_devices",
				"devices": devices,
			}); err == nil {
				select {
				case client.Send <- raw:
				default:
				}
			}
		}
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		pingTicker := time.NewTicker(30 * time.Second)
		defer pingTicker.Stop()
		for {
			select {
			case msg, ok := <-client.Send:
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if !ok {
					_ = conn.WriteMessage(websocket.CloseMessage, []byte{})
					return
				}
				if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
					return
				}
			case <-pingTicker.C:
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
					return
				}
			}
		}
	}()

	conn.SetReadLimit(1024 * 1024)
	_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	})

	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			break
		}
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		var envelope struct {
			Type       string                        `json:"type"`
			Snapshot   *service.RemoteDeviceSnapshot `json:"snapshot,omitempty"`
			Command    *service.RemoteCommand        `json:"command,omitempty"`
			Signal     *service.RemoteSignalMessage  `json:"signal,omitempty"`
			DeviceID   string                        `json:"device_id,omitempty"`
			RequestID  string                        `json:"request_id,omitempty"`
			ResolvedBy string                        `json:"resolved_by,omitempty"`
		}
		if json.Unmarshal(data, &envelope) != nil {
			continue
		}
		switch envelope.Type {
		case "ping":
			if raw, err := json.Marshal(map[string]any{"type": "pong", "ts": time.Now().UnixMilli()}); err == nil {
				select {
				case client.Send <- raw:
				default:
				}
			}
		case "snapshot":
			if role == "pc" && envelope.Snapshot != nil {
				if envelope.Snapshot.DeviceID == "" {
					envelope.Snapshot.DeviceID = deviceID
				}
				_ = h.agentService.UpsertRemoteSnapshot(c.Request.Context(), subject.UserID, *envelope.Snapshot)
			}
		case "ui_resolved":
			if envelope.RequestID != "" {
				devID := envelope.DeviceID
				if devID == "" {
					devID = deviceID
				}
				by := envelope.ResolvedBy
				if by == "" {
					by = role
				}
				h.agentService.NotifyApprovalResolved(c.Request.Context(), subject.UserID, devID, envelope.RequestID, by)
			}
		case "command":
			if envelope.Command != nil {
				_, _ = h.agentService.DispatchRemoteCommand(c.Request.Context(), subject.UserID, *envelope.Command)
			}
		case "remote_signal":
			if envelope.Signal != nil {
				if envelope.Signal.FromDeviceID == "" {
					envelope.Signal.FromDeviceID = deviceID
				}
				_, _ = h.agentService.DispatchRemoteSignal(c.Request.Context(), subject.UserID, *envelope.Signal)
			}
		}
	}
	<-done
}

// GetInviteSummary returns the user's Loomex Agent invite welfare reward progress and share code.
// GET /api/v1/agent/invite/summary
func (h *LoomexAgentHandler) GetInviteSummary(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	summary, err := h.agentService.GetInviteSummary(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, summary)
}

// ActivateInviteReward validates official Loomex Agent first-use eligibility and credits the inviter's welfare balance.
// POST /api/v1/agent/invite/activate
func (h *LoomexAgentHandler) ActivateInviteReward(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	if !validateLoomexAgentControlHeaders(c, subject.UserID, "invite_activate") {
		response.Error(c, http.StatusForbidden, "Forbidden: official Loomex Agent client required")
		return
	}
	var req service.LoomexAgentInviteActivateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid invite activation payload")
		return
	}
	res, err := h.agentService.ActivateInviteReward(c.Request.Context(), subject.UserID, req, middleware.SecurityClientIP(c))
	if err != nil {
		if errors.Is(err, service.ErrLoomexAgentSessionInvalid) {
			response.Unauthorized(c, err.Error())
			return
		}
		if errors.Is(err, service.ErrLoomexInviteInvalidInput) {
			response.BadRequest(c, err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// GetLatestRelease returns the cached latest Loomex Agent release manifest with direct GitHub asset download URLs.
// GET /api/v1/agent/latest-release
func (h *LoomexAgentHandler) GetLatestRelease(c *gin.Context) {
	forceRefresh := strings.TrimSpace(c.Query("refresh")) == "1" || strings.EqualFold(strings.TrimSpace(c.Query("refresh")), "true")
	rel, err := h.agentService.GetLatestRelease(c.Request.Context(), forceRefresh)
	if err != nil {
		response.Error(c, http.StatusBadGateway, "获取客户端最新版本失败，请稍后重试或直接前往 GitHub 发布页下载")
		return
	}
	response.Success(c, rel)
}
