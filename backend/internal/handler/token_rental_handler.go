package handler

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/drain"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

type TokenRentalHandler struct {
	rentalService *service.TokenRentalService
}

func NewTokenRentalHandler(rentalService *service.TokenRentalService) *TokenRentalHandler {
	return &TokenRentalHandler{rentalService: rentalService}
}

func (h *TokenRentalHandler) Service() *service.TokenRentalService {
	if h == nil {
		return nil
	}
	return h.rentalService
}

func requireAuthUserID(c *gin.Context) (int64, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "unauthorized")
		return 0, false
	}
	return subject.UserID, true
}

// GetMarketOverview GET /api/v1/agent/rental/market
func (h *TokenRentalHandler) GetMarketOverview(c *gin.Context) {
	if _, ok := requireAuthUserID(c); !ok {
		return
	}
	overview, err := h.rentalService.GetMarketOverview(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, overview)
}

// GetSellerDashboard GET /api/v1/agent/rental/seller/dashboard
func (h *TokenRentalHandler) GetSellerDashboard(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	dash, err := h.rentalService.GetSellerDashboard(c.Request.Context(), userID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, dash)
}

// UpsertSellerAccount POST /api/v1/agent/rental/seller/accounts
func (h *TokenRentalHandler) UpsertSellerAccount(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	var req service.RentalAccountUpsertInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request body: "+err.Error())
		return
	}
	req.SellerUserID = userID
	acc, err := h.rentalService.UpsertSellerAccount(c.Request.Context(), req)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, acc)
}

// ToggleSellerAccount POST /api/v1/agent/rental/seller/accounts/:id/toggle
func (h *TokenRentalHandler) ToggleSellerAccount(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	accID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accID <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	var req struct {
		Active bool `json:"active"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request body")
		return
	}
	acc, err := h.rentalService.ToggleSellerAccount(c.Request.Context(), userID, accID, req.Active)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, acc)
}

// DeleteSellerAccount DELETE /api/v1/agent/rental/seller/accounts/:id
func (h *TokenRentalHandler) DeleteSellerAccount(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	accID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accID <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	archived, err := h.rentalService.DeleteSellerAccount(c.Request.Context(), userID, accID)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{"deleted": true, "archived": archived})
}

// TransferRentalBalance POST /api/v1/agent/rental/seller/transfer
// 将已解冻可用出租收益（rental_balance）原子划转至真实充值余额（users.balance）用于站内消费。
func (h *TokenRentalHandler) TransferRentalBalance(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	var req struct {
		Amount float64 `json:"amount"`
	}
	_ = c.ShouldBindJSON(&req)
	res, err := h.rentalService.TransferRentalBalanceToPaid(c.Request.Context(), userID, req.Amount)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, res)
}

// PauseAllSellerAccounts POST /api/v1/agent/rental/seller/accounts/pause-all
func (h *TokenRentalHandler) PauseAllSellerAccounts(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	affected, err := h.rentalService.PauseAllSellerAccounts(c.Request.Context(), userID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"paused_count": affected})
}

// TriggerSellerAccountProbe POST /api/v1/agent/rental/seller/accounts/:id/probe
func (h *TokenRentalHandler) TriggerSellerAccountProbe(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	accID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accID <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	// 校验归属
	dash, err := h.rentalService.GetSellerDashboard(c.Request.Context(), userID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	owned := false
	for _, a := range dash.Accounts {
		if a.ID == accID {
			owned = true
			break
		}
	}
	if !owned {
		response.Forbidden(c, "account does not belong to current user")
		return
	}
	probe, err := h.rentalService.RunQualityProbe(c.Request.Context(), accID, "manual")
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, probe)
}

// ListSellerLedgers GET /api/v1/agent/rental/seller/ledgers
func (h *TokenRentalHandler) ListSellerLedgers(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	var rentalAccIDPtr *int64
	if raw := strings.TrimSpace(c.Query("rental_account_id")); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v > 0 {
			rentalAccIDPtr = &v
		}
	}
	status := strings.TrimSpace(c.Query("status"))
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "30"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 30
	}
	items, total, err := h.rentalService.ListSellerLedgers(c.Request.Context(), userID, rentalAccIDPtr, status, pageSize, (page-1)*pageSize)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	// 脱敏：卖方视角不暴露 buyer_user_id
	for i := range items {
		items[i].BuyerUserID = 0
	}
	response.Success(c, gin.H{
		"items":     items,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

// ListBuyerRecords GET /api/v1/agent/rental/buyer/records
// 买方追溯自己每一笔走社区出租分组的调用记录（可精确追溯承接的脱敏社区节点与镜像账号，核对 Token 与实付金额）。
func (h *TokenRentalHandler) ListBuyerRecords(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	var rentalAccIDPtr *int64
	if raw := strings.TrimSpace(c.Query("rental_account_id")); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v > 0 {
			rentalAccIDPtr = &v
		}
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "30"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 30
	}
	items, total, err := h.rentalService.ListBuyerRecords(c.Request.Context(), userID, rentalAccIDPtr, pageSize, (page-1)*pageSize)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	// 脱敏：买方视角隐藏卖方真实邮箱、卖方 UID 与卖方分成金额，仅保留节点标识、镜像号、核验 Token 与买方实付
	for i := range items {
		items[i].SellerUserID = 0
		items[i].SellerEmail = ""
		items[i].SellerNetAmount = 0
		items[i].PlatformFeeAmount = 0
	}
	response.Success(c, gin.H{
		"items":     items,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

// NodeEventStream GET /api/v1/agent/rental/stream (HTTP/2 持久化 SSE 下行任务通道，天然兼容系统代理与 Nginx)
func (h *TokenRentalHandler) NodeEventStream(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	deviceID := strings.TrimSpace(c.Query("device_id"))
	if deviceID == "" {
		deviceID = strings.TrimSpace(c.GetHeader("X-Loomex-Device-Id"))
	}
	if deviceID == "" {
		response.BadRequest(c, "device_id is required")
		return
	}
	appVersion := strings.TrimSpace(c.Query("app_version"))
	if appVersion == "" {
		appVersion = strings.TrimSpace(c.GetHeader("X-Loomex-App-Version"))
	}
	clientIP := middleware.SecurityClientIP(c)

	if drain.Draining() {
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": 503, "message": "server draining, please reconnect"})
		return
	}

	sid, outbound, cleanup, err := h.rentalService.RegisterNodeConnection(c.Request.Context(), userID, deviceID, appVersion, clientIP)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	defer cleanup()

	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	writeEvent := func(evName string, payload any) bool {
		b, mErr := json.Marshal(payload)
		if mErr != nil {
			return false
		}
		if _, wErr := c.Writer.Write([]byte("event: " + evName + "\ndata: " + string(b) + "\n\n")); wErr != nil {
			return false
		}
		c.Writer.Flush()
		return true
	}

	if !writeEvent("connected", gin.H{"session_id": sid, "ts": time.Now().UnixMilli()}) {
		return
	}

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	// 蓝绿平滑热更新感知：旧进程进入 drain 状态后 1 秒内主动优雅关闭 SSE，促使卖家 Agent 2 秒内自动无缝重连到新进程
	drainCheck := time.NewTicker(1 * time.Second)
	defer drainCheck.Stop()

	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-drainCheck.C:
			if drain.Draining() {
				writeEvent("reconnect", gin.H{"reason": "server_draining", "ts": time.Now().UnixMilli()})
				return
			}
		case <-ticker.C:
			if !writeEvent("ping", gin.H{"ts": time.Now().UnixMilli()}) {
				return
			}
		case frame, open := <-outbound:
			if !open {
				return
			}
			if !writeEvent(frame.Type, frame) {
				return
			}
		}
	}
}

// NodeWebSocket GET /api/v1/agent/rental/ws (标准 WebSocket 双向隧道接口)
func (h *TokenRentalHandler) NodeWebSocket(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	deviceID := strings.TrimSpace(c.Query("device_id"))
	if deviceID == "" {
		response.BadRequest(c, "device_id is required")
		return
	}
	appVersion := strings.TrimSpace(c.Query("app_version"))
	clientIP := middleware.SecurityClientIP(c)

	conn, err := agentRemoteWSUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()

	_, outbound, cleanup, err := h.rentalService.RegisterNodeConnection(c.Request.Context(), userID, deviceID, appVersion, clientIP)
	if err != nil {
		return
	}
	defer cleanup()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			_, msg, rErr := conn.ReadMessage()
			if rErr != nil {
				return
			}
			var incoming struct {
				Type             string                          `json:"type"`
				DispatchID       string                          `json:"dispatch_id"`
				Data             string                          `json:"data"`
				ClaimedIn        int                             `json:"claimed_in"`
				ClaimedOut       int                             `json:"claimed_out"`
				ClaimedReasoning int                             `json:"claimed_reasoning"`
				ClaimedCached    int                             `json:"claimed_cached"`
				StatusCode       int                             `json:"status_code"`
				Error            string                          `json:"error"`
				Draining         bool                            `json:"draining"`
				Timestamp        int64                           `json:"ts"`
				Accounts         []service.RentalNodeSyncAccount `json:"accounts"`
			}
			if json.Unmarshal(msg, &incoming) != nil {
				continue
			}
			switch incoming.Type {
			case "node.heartbeat":
				h.rentalService.HandleNodeHeartbeat(userID, deviceID, incoming.Timestamp, clientIP)
			case "node.sync":
				_ = h.rentalService.HandleNodeSync(c.Request.Context(), userID, deviceID, incoming.Accounts)
			case "node.drain":
				h.rentalService.HandleNodeDrain(userID, deviceID, incoming.Draining)
			case "task.ack":
				h.rentalService.ReceiveTaskAck(userID, incoming.DispatchID)
			case "task.chunk":
				h.rentalService.ReceiveTaskEvent(userID, incoming.DispatchID, service.RentalChunkEvent{
					Type: "chunk",
					Data: []byte(incoming.Data),
				})
			case "task.done":
				h.rentalService.ReceiveTaskEvent(userID, incoming.DispatchID, service.RentalChunkEvent{
					Type:             "done",
					ClaimedIn:        incoming.ClaimedIn,
					ClaimedOut:       incoming.ClaimedOut,
					ClaimedReasoning: incoming.ClaimedReasoning,
					ClaimedCached:    incoming.ClaimedCached,
				})
			case "task.error":
				h.rentalService.ReceiveTaskEvent(userID, incoming.DispatchID, service.RentalChunkEvent{
					Type:       "error",
					StatusCode: incoming.StatusCode,
					ErrMessage: incoming.Error,
				})
			}
		}
	}()

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	drainCheck := time.NewTicker(1 * time.Second)
	defer drainCheck.Stop()
	for {
		select {
		case <-done:
			return
		case <-drainCheck.C:
			if drain.Draining() {
				_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseGoingAway, "server draining"))
				return
			}
		case <-ticker.C:
			if wErr := conn.WriteMessage(websocket.PingMessage, nil); wErr != nil {
				return
			}
		case frame, open := <-outbound:
			if !open {
				return
			}
			if wErr := conn.WriteJSON(frame); wErr != nil {
				return
			}
		}
	}
}

// NodeSync POST /api/v1/agent/rental/node/sync
func (h *TokenRentalHandler) NodeSync(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	var req struct {
		DeviceID string                          `json:"device_id"`
		Accounts []service.RentalNodeSyncAccount `json:"accounts"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.DeviceID) == "" {
		response.BadRequest(c, "device_id is required")
		return
	}
	if err := h.rentalService.HandleNodeSync(c.Request.Context(), userID, req.DeviceID, req.Accounts); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"synced": len(req.Accounts)})
}

// NodeHeartbeat POST /api/v1/agent/rental/node/heartbeat
func (h *TokenRentalHandler) NodeHeartbeat(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	var req struct {
		DeviceID  string `json:"device_id"`
		Timestamp int64  `json:"ts"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.DeviceID) == "" {
		response.BadRequest(c, "device_id is required")
		return
	}
	if !h.rentalService.HandleNodeHeartbeat(userID, req.DeviceID, req.Timestamp, middleware.SecurityClientIP(c)) {
		c.JSON(http.StatusGone, gin.H{"code": 410, "message": "rental tunnel session not found on this server, please reconnect"})
		return
	}
	response.Success(c, gin.H{"server_ts": time.Now().UnixMilli(), "connected": true})
}

// NodeDrain POST /api/v1/agent/rental/node/drain
func (h *TokenRentalHandler) NodeDrain(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	var req struct {
		DeviceID string `json:"device_id"`
		Draining bool   `json:"draining"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.DeviceID) == "" {
		response.BadRequest(c, "device_id is required")
		return
	}
	h.rentalService.HandleNodeDrain(userID, req.DeviceID, req.Draining)
	response.Success(c, gin.H{"draining": req.Draining})
}

// TaskAck POST /api/v1/agent/rental/tasks/:dispatch_id/ack
func (h *TokenRentalHandler) TaskAck(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	dispatchID := strings.TrimSpace(c.Param("dispatch_id"))
	if !h.rentalService.ReceiveTaskAck(userID, dispatchID) {
		response.NotFound(c, "dispatch task not active")
		return
	}
	response.Success(c, gin.H{"acked": true})
}

// TaskStreamUpload POST /api/v1/agent/rental/tasks/:dispatch_id/stream
// 卖方 Agent 通过 chunked HTTP/2 POST 将上游 SSE 原始字节流边读边推回网关，零缓冲延迟。
func (h *TokenRentalHandler) TaskStreamUpload(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	dispatchID := strings.TrimSpace(c.Param("dispatch_id"))
	if dispatchID == "" {
		response.BadRequest(c, "dispatch_id is required")
		return
	}
	if !h.rentalService.ReceiveTaskAck(userID, dispatchID) {
		response.NotFound(c, "dispatch task not active")
		return
	}

	reader := bufio.NewReaderSize(c.Request.Body, 8192)
	buf := make([]byte, 4096)
	for {
		n, rErr := reader.Read(buf)
		if n > 0 {
			chunkCopy := make([]byte, n)
			copy(chunkCopy, buf[:n])
			if !h.rentalService.ReceiveTaskEvent(userID, dispatchID, service.RentalChunkEvent{
				Type: "chunk",
				Data: chunkCopy,
			}) {
				break
			}
		}
		if rErr != nil {
			if rErr == io.EOF {
				h.rentalService.ReceiveTaskEvent(userID, dispatchID, service.RentalChunkEvent{
					Type: "done",
				})
			} else {
				h.rentalService.ReceiveTaskEvent(userID, dispatchID, service.RentalChunkEvent{
					Type:       "error",
					StatusCode: http.StatusBadGateway,
					ErrMessage: rErr.Error(),
				})
			}
			break
		}
	}
	response.Success(c, gin.H{"received": true})
}

// TaskError POST /api/v1/agent/rental/tasks/:dispatch_id/error
func (h *TokenRentalHandler) TaskError(c *gin.Context) {
	userID, ok := requireAuthUserID(c)
	if !ok {
		return
	}
	dispatchID := strings.TrimSpace(c.Param("dispatch_id"))
	var req struct {
		StatusCode int    `json:"status_code"`
		Error      string `json:"error"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.StatusCode == 0 {
		req.StatusCode = http.StatusBadGateway
	}
	h.rentalService.ReceiveTaskEvent(userID, dispatchID, service.RentalChunkEvent{
		Type:       "error",
		StatusCode: req.StatusCode,
		ErrMessage: req.Error,
	})
	response.Success(c, gin.H{"recorded": true})
}
