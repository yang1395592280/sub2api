package admin

import (
	"log/slog"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type TokenRentalHandler struct {
	rentalService *service.TokenRentalService
}

func NewTokenRentalHandler(rentalService *service.TokenRentalService) *TokenRentalHandler {
	return &TokenRentalHandler{rentalService: rentalService}
}

// GetOverview GET /api/v1/admin/token-rental/overview
func (h *TokenRentalHandler) GetOverview(c *gin.Context) {
	overview, err := h.rentalService.GetAdminOverview(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, overview)
}

// UpdateSettings PUT /api/v1/admin/token-rental/settings
func (h *TokenRentalHandler) UpdateSettings(c *gin.Context) {
	var req service.TokenRentalSettings
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid settings payload: "+err.Error())
		return
	}
	updated, err := h.rentalService.UpdateSettings(c.Request.Context(), req)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, updated)
}

// BootstrapPoolAndGroup POST /api/v1/admin/token-rental/bootstrap
func (h *TokenRentalHandler) BootstrapPoolAndGroup(c *gin.Context) {
	res, err := h.rentalService.AdminEnsureBootstrap(c.Request.Context())
	if err != nil {
		slog.Error("token_rental_bootstrap_failed", "error", err)
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// ListAccounts GET /api/v1/admin/token-rental/accounts
func (h *TokenRentalHandler) ListAccounts(c *gin.Context) {
	status := strings.TrimSpace(c.Query("status"))
	search := strings.TrimSpace(c.Query("search"))
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "30"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 30
	}
	items, total, err := h.rentalService.ListAllRentalAccountsAdmin(c.Request.Context(), status, search, pageSize, (page-1)*pageSize)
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

// UpdateAccountStatus POST /api/v1/admin/token-rental/accounts/:id/status
func (h *TokenRentalHandler) UpdateAccountStatus(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	var req struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid body")
		return
	}
	switch req.Status {
	case service.RentalAccountStatusActive, service.RentalAccountStatusPaused, service.RentalAccountStatusBanned:
	default:
		response.BadRequest(c, "unsupported status")
		return
	}
	if err := h.rentalService.AdminSetAccountStatus(c.Request.Context(), id, req.Status, req.Reason); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"updated": true})
}

// ProbeAccount POST /api/v1/admin/token-rental/accounts/:id/probe
func (h *TokenRentalHandler) ProbeAccount(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "invalid account id")
		return
	}
	probe, err := h.rentalService.RunQualityProbe(c.Request.Context(), id, "manual")
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, probe)
}

// ListLedgers GET /api/v1/admin/token-rental/ledgers
func (h *TokenRentalHandler) ListLedgers(c *gin.Context) {
	var sellerIDPtr *int64
	if raw := strings.TrimSpace(c.Query("seller_user_id")); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v > 0 {
			sellerIDPtr = &v
		}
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
	if pageSize < 1 || pageSize > 200 {
		pageSize = 30
	}
	items, total, err := h.rentalService.AdminListLedgers(c.Request.Context(), sellerIDPtr, rentalAccIDPtr, status, pageSize, (page-1)*pageSize)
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

// ForfeitLedger POST /api/v1/admin/token-rental/ledgers/:id/forfeit
func (h *TokenRentalHandler) ForfeitLedger(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "invalid ledger id")
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&req)
	ledger, err := h.rentalService.AdminForfeitFrozenLedger(c.Request.Context(), id, req.Reason)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, ledger)
}

// SetUserRentalBan POST /api/v1/admin/token-rental/users/:id/ban
func (h *TokenRentalHandler) SetUserRentalBan(c *gin.Context) {
	uid, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || uid <= 0 {
		response.BadRequest(c, "invalid user id")
		return
	}
	var req struct {
		Banned bool   `json:"banned"`
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid body")
		return
	}
	if err := h.rentalService.AdminSetUserRentalBanned(c.Request.Context(), uid, req.Banned, req.Reason); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"banned": req.Banned})
}

// SetBuyerRentalBan POST /api/v1/admin/token-rental/buyers/:id/ban
// 管理员封禁或解封某个买方使用社区算力出租分组的权限（通常由 Cyber 风控触发）。
func (h *TokenRentalHandler) SetBuyerRentalBan(c *gin.Context) {
	uid, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || uid <= 0 {
		response.BadRequest(c, "invalid user id")
		return
	}
	var req struct {
		Banned bool   `json:"banned"`
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid body")
		return
	}
	if err := h.rentalService.AdminSetBuyerRentalBanned(c.Request.Context(), uid, req.Banned, req.Reason); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"buyer_banned": req.Banned})
}

// ListRiskEvents GET /api/v1/admin/token-rental/risk-events
func (h *TokenRentalHandler) ListRiskEvents(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	items, err := h.rentalService.AdminListRiskEvents(c.Request.Context(), limit)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": items})
}

// TestCyberAudit POST /api/v1/admin/token-rental/cyber-test
// 管理员在线干跑测试文本与图片破限/Cyber 拦截链路（不扣费、不封号、不转发卖家）。
func (h *TokenRentalHandler) TestCyberAudit(c *gin.Context) {
	var req service.RentalCyberAuditTestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid test payload: "+err.Error())
		return
	}
	res, err := h.rentalService.AdminTestCyberAndImageAudit(c.Request.Context(), req)
	if err != nil {
		slog.Error("token_rental_cyber_test_failed", "error", err)
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}
