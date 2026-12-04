package handler

import (
	"context"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type sizeBetService interface {
	GetCurrentRoundView(ctx context.Context, userID int64, now time.Time) (*service.SizeBetCurrentRoundView, error)
	PlaceBet(ctx context.Context, req service.PlaceSizeBetRequest) (*service.SizeBet, error)
	GetHistory(ctx context.Context, userID int64, params pagination.PaginationParams) ([]service.SizeBetUserHistoryItem, *pagination.PaginationResult, error)
	ListRounds(ctx context.Context, params pagination.PaginationParams) ([]service.SizeBetRound, *pagination.PaginationResult, error)
	GetStatsOverview(ctx context.Context, date string) (*service.SizeBetStatsOverview, error)
	ListStatsUsers(ctx context.Context, date string, params pagination.PaginationParams) ([]service.SizeBetStatsUserItem, *pagination.PaginationResult, error)
	GetLeaderboard(ctx context.Context, scope string, now time.Time) (*service.SizeBetLeaderboardView, error)
	GetBalanceLeaderboard(ctx context.Context, viewerID int64) ([]service.SizeBetBalanceRank, error)
	GetRules(ctx context.Context, now time.Time) (*service.SizeBetRulesView, error)
}

type SizeBetHandler struct {
	service sizeBetService
}

type sizeBetCurrentRoundResponse struct {
	ID                  int64   `json:"id"`
	RoundNo             int64   `json:"round_no"`
	Status              string  `json:"status"`
	StartsAt            string  `json:"starts_at"`
	BetClosesAt         string  `json:"bet_closes_at"`
	SettlesAt           string  `json:"settles_at"`
	ProbSmall           float64 `json:"prob_small"`
	ProbMid             float64 `json:"prob_mid"`
	ProbBig             float64 `json:"prob_big"`
	OddsSmall           float64 `json:"odds_small"`
	OddsMid             float64 `json:"odds_mid"`
	OddsBig             float64 `json:"odds_big"`
	AllowedStakes       []int   `json:"allowed_stakes"`
	ServerSeedHash      string  `json:"server_seed_hash"`
	CountdownSeconds    int     `json:"countdown_seconds"`
	BetCountdownSeconds int     `json:"bet_countdown_seconds"`
}

type sizeBetResponse struct {
	ID              int64   `json:"id"`
	RoundID         int64   `json:"round_id"`
	Direction       string  `json:"direction"`
	StakeAmount     float64 `json:"stake_amount"`
	PayoutAmount    float64 `json:"payout_amount"`
	NetResultAmount float64 `json:"net_result_amount"`
	Status          string  `json:"status"`
	PlacedAt        string  `json:"placed_at,omitempty"`
	SettledAt       *string `json:"settled_at,omitempty"`
}

type sizeBetRoundSummaryResponse struct {
	ID              int64   `json:"id"`
	RoundNo         int64   `json:"round_no"`
	Status          string  `json:"status"`
	StartsAt        string  `json:"starts_at"`
	SettlesAt       string  `json:"settles_at"`
	ResultNumber    *int    `json:"result_number,omitempty"`
	ResultDirection string  `json:"result_direction,omitempty"`
	ServerSeedHash  string  `json:"server_seed_hash,omitempty"`
	ServerSeed      *string `json:"server_seed,omitempty"`
}

type sizeBetUserHistoryResponse struct {
	BetID           int64   `json:"bet_id"`
	RoundNo         int64   `json:"round_no"`
	Direction       string  `json:"direction"`
	Selection       string  `json:"selection"`
	ResultNumber    *int    `json:"result_number,omitempty"`
	ResultDirection string  `json:"result_direction,omitempty"`
	StakeAmount     float64 `json:"stake_amount"`
	PayoutAmount    float64 `json:"payout_amount"`
	NetResultAmount float64 `json:"net_result_amount"`
	PointsAfter     *int64  `json:"points_after,omitempty"`
	Status          string  `json:"status"`
	PlacedAt        string  `json:"placed_at"`
	SettledAt       *string `json:"settled_at,omitempty"`
}

type sizeBetCurrentRoundViewResponse struct {
	Enabled       bool                         `json:"enabled"`
	Phase         string                       `json:"phase"`
	ServerTime    string                       `json:"server_time"`
	Round         *sizeBetCurrentRoundResponse `json:"round,omitempty"`
	MyBet         *sizeBetResponse             `json:"my_bet,omitempty"`
	BetCounts     *service.SizeBetBetCounts    `json:"bet_counts,omitempty"`
	PreviousRound *sizeBetRoundSummaryResponse `json:"previous_round,omitempty"`
}

type sizeBetStatsOverviewResponse struct {
	Date             string  `json:"date"`
	ParticipantCount int64   `json:"participant_count"`
	TotalStake       float64 `json:"total_stake"`
	TotalPayout      float64 `json:"total_payout"`
	TotalUserNet     float64 `json:"total_user_net"`
	HouseNet         float64 `json:"house_net"`
}

type sizeBetStatsUserResponse struct {
	Username      string  `json:"username"`
	TotalStake    float64 `json:"total_stake"`
	WonCount      int64   `json:"won_count"`
	LostCount     int64   `json:"lost_count"`
	RefundedCount int64   `json:"refunded_count"`
	NetResult     float64 `json:"net_result"`
}

type PlaceBetRequest struct {
	RoundID        int64                    `json:"round_id" binding:"required"`
	Direction      service.SizeBetDirection `json:"direction" binding:"required"`
	StakeAmount    float64                  `json:"stake_amount" binding:"required"`
	IdempotencyKey string                   `json:"idempotency_key"`
}

func NewSizeBetHandler(sizeBetService *service.SizeBetService) *SizeBetHandler {
	return &SizeBetHandler{service: sizeBetService}
}

func (h *SizeBetHandler) GetCurrent(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	c.Header("Cache-Control", "private, no-store")
	result, err := h.service.GetCurrentRoundView(c.Request.Context(), subject.UserID, time.Now())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, toSizeBetCurrentRoundViewResponse(result))
}

func (h *SizeBetHandler) PlaceBet(c *gin.Context) {
	var req PlaceBetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	bet, err := h.service.PlaceBet(c.Request.Context(), service.PlaceSizeBetRequest{
		UserID:         subject.UserID,
		RoundID:        req.RoundID,
		Direction:      req.Direction,
		StakeAmount:    req.StakeAmount,
		IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, toSizeBetResponse(bet))
}

func (h *SizeBetHandler) GetHistory(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	page, pageSize := response.ParsePagination(c)
	items, paginationResult, err := h.service.GetHistory(c.Request.Context(), subject.UserID, pagination.PaginationParams{
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	var respPagination *response.PaginationResult
	if paginationResult != nil {
		respPagination = &response.PaginationResult{
			Total:    paginationResult.Total,
			Page:     paginationResult.Page,
			PageSize: paginationResult.PageSize,
			Pages:    paginationResult.Pages,
		}
	}
	response.PaginatedWithResult(c, toSizeBetUserHistoryResponses(items), respPagination)
}

func (h *SizeBetHandler) ListRecentRounds(c *gin.Context) {
	page, pageSize := response.ParsePagination(c)
	items, paginationResult, err := h.service.ListRounds(c.Request.Context(), pagination.PaginationParams{
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	var respPagination *response.PaginationResult
	if paginationResult != nil {
		respPagination = &response.PaginationResult{
			Total:    paginationResult.Total,
			Page:     paginationResult.Page,
			PageSize: paginationResult.PageSize,
			Pages:    paginationResult.Pages,
		}
	}
	response.PaginatedWithResult(c, toSizeBetRoundSummaryResponses(items), respPagination)
}

func (h *SizeBetHandler) GetStatsOverview(c *gin.Context) {
	result, err := h.service.GetStatsOverview(c.Request.Context(), c.Query("date"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, toSizeBetStatsOverviewResponse(result))
}

func (h *SizeBetHandler) ListStatsUsers(c *gin.Context) {
	page, pageSize := response.ParsePagination(c)
	items, paginationResult, err := h.service.ListStatsUsers(c.Request.Context(), c.Query("date"), pagination.PaginationParams{
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	var respPagination *response.PaginationResult
	if paginationResult != nil {
		respPagination = &response.PaginationResult{
			Total:    paginationResult.Total,
			Page:     paginationResult.Page,
			PageSize: paginationResult.PageSize,
			Pages:    paginationResult.Pages,
		}
	}
	response.PaginatedWithResult(c, toSizeBetStatsUserResponses(items), respPagination)
}

func (h *SizeBetHandler) GetLeaderboard(c *gin.Context) {
	result, err := h.service.GetLeaderboard(c.Request.Context(), c.Query("scope"), time.Now())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *SizeBetHandler) GetBalanceLeaderboard(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	c.Header("Cache-Control", "private, no-store")
	items, err := h.service.GetBalanceLeaderboard(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, items)
}

func toSizeBetCurrentRoundViewResponse(view *service.SizeBetCurrentRoundView) *sizeBetCurrentRoundViewResponse {
	if view == nil {
		return nil
	}
	return &sizeBetCurrentRoundViewResponse{
		Enabled:       view.Enabled,
		Phase:         string(view.Phase),
		ServerTime:    formatTime(view.ServerTime),
		Round:         toSizeBetCurrentRoundResponse(view.Round),
		MyBet:         toSizeBetResponse(view.MyBet),
		BetCounts:     view.BetCounts,
		PreviousRound: toSizeBetRoundSummaryResponse(view.PreviousRound),
	}
}

func toSizeBetCurrentRoundResponse(round *service.SizeBetCurrentRound) *sizeBetCurrentRoundResponse {
	if round == nil {
		return nil
	}
	return &sizeBetCurrentRoundResponse{
		ID:                  round.ID,
		RoundNo:             round.RoundNo,
		Status:              string(round.Status),
		StartsAt:            formatTime(round.StartsAt),
		BetClosesAt:         formatTime(round.BetClosesAt),
		SettlesAt:           formatTime(round.SettlesAt),
		ProbSmall:           round.ProbSmall,
		ProbMid:             round.ProbMid,
		ProbBig:             round.ProbBig,
		OddsSmall:           round.OddsSmall,
		OddsMid:             round.OddsMid,
		OddsBig:             round.OddsBig,
		AllowedStakes:       append([]int(nil), round.AllowedStakes...),
		ServerSeedHash:      round.ServerSeedHash,
		CountdownSeconds:    round.CountdownSeconds,
		BetCountdownSeconds: round.BetCountdownSeconds,
	}
}

func toSizeBetResponse(bet *service.SizeBet) *sizeBetResponse {
	if bet == nil {
		return nil
	}
	resp := &sizeBetResponse{
		ID:              bet.ID,
		RoundID:         bet.RoundID,
		Direction:       string(bet.Direction),
		StakeAmount:     bet.StakeAmount,
		PayoutAmount:    bet.PayoutAmount,
		NetResultAmount: bet.NetResultAmount,
		Status:          string(bet.Status),
		PlacedAt:        formatTime(bet.PlacedAt),
	}
	if bet.SettledAt != nil {
		settledAt := formatTime(*bet.SettledAt)
		resp.SettledAt = &settledAt
	}
	return resp
}

func toSizeBetRoundSummaryResponses(rounds []service.SizeBetRound) []sizeBetRoundSummaryResponse {
	items := make([]sizeBetRoundSummaryResponse, 0, len(rounds))
	for i := range rounds {
		if item := toSizeBetRoundSummaryResponse(&rounds[i]); item != nil {
			items = append(items, *item)
		}
	}
	return items
}

func toSizeBetRoundSummaryResponse(round *service.SizeBetRound) *sizeBetRoundSummaryResponse {
	if round == nil {
		return nil
	}
	resp := &sizeBetRoundSummaryResponse{
		ID:             round.ID,
		RoundNo:        round.RoundNo,
		Status:         string(round.Status),
		StartsAt:       formatTime(round.StartsAt),
		SettlesAt:      formatTime(round.SettlesAt),
		ResultNumber:   round.ResultNumber,
		ServerSeedHash: round.ServerSeedHash,
	}
	if round.ResultDirection != "" {
		resp.ResultDirection = string(round.ResultDirection)
	}
	if round.Status == service.SizeBetRoundStatusSettled && round.ResultNumber != nil && round.ServerSeed != "" {
		serverSeed := round.ServerSeed
		resp.ServerSeed = &serverSeed
	}
	return resp
}

func toSizeBetUserHistoryResponses(items []service.SizeBetUserHistoryItem) []sizeBetUserHistoryResponse {
	respItems := make([]sizeBetUserHistoryResponse, 0, len(items))
	for i := range items {
		respItems = append(respItems, toSizeBetUserHistoryResponse(items[i]))
	}
	return respItems
}

func toSizeBetUserHistoryResponse(item service.SizeBetUserHistoryItem) sizeBetUserHistoryResponse {
	resp := sizeBetUserHistoryResponse{
		BetID:           item.BetID,
		RoundNo:         item.RoundNo,
		Direction:       string(item.Direction),
		Selection:       string(item.Direction),
		ResultNumber:    item.ResultNumber,
		StakeAmount:     item.StakeAmount,
		PayoutAmount:    item.PayoutAmount,
		NetResultAmount: item.NetResultAmount,
		PointsAfter:     item.PointsAfter,
		Status:          string(item.Status),
		PlacedAt:        formatTime(item.PlacedAt),
	}
	if item.ResultDirection != "" {
		resp.ResultDirection = string(item.ResultDirection)
	}
	if item.SettledAt != nil {
		settledAt := formatTime(*item.SettledAt)
		resp.SettledAt = &settledAt
	}
	return resp
}

func toSizeBetStatsOverviewResponse(item *service.SizeBetStatsOverview) *sizeBetStatsOverviewResponse {
	if item == nil {
		return nil
	}
	return &sizeBetStatsOverviewResponse{
		Date:             item.Date,
		ParticipantCount: item.ParticipantCount,
		TotalStake:       item.TotalStake,
		TotalPayout:      item.TotalPayout,
		TotalUserNet:     item.TotalUserNet,
		HouseNet:         item.HouseNet,
	}
}

func toSizeBetStatsUserResponses(items []service.SizeBetStatsUserItem) []sizeBetStatsUserResponse {
	respItems := make([]sizeBetStatsUserResponse, 0, len(items))
	for i := range items {
		respItems = append(respItems, sizeBetStatsUserResponse{
			Username:      maskSensitiveUsername(items[i].Username),
			TotalStake:    items[i].TotalStake,
			WonCount:      items[i].WonCount,
			LostCount:     items[i].LostCount,
			RefundedCount: items[i].RefundedCount,
			NetResult:     items[i].NetResult,
		})
	}
	return respItems
}

func maskSensitiveUsername(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "***"
	}
	if atIndex := strings.Index(raw, "@"); atIndex > 0 {
		prefix := raw[:atIndex]
		domain := raw[atIndex:]
		runes := []rune(prefix)
		if len(runes) <= 2 {
			return string(runes[:1]) + "***" + domain
		}
		return string(runes[:2]) + "***" + domain
	}

	runes := []rune(raw)
	n := len(runes)
	if n <= 1 {
		return string(runes) + "*"
	}
	if n == 2 {
		return string(runes[:1]) + "*"
	}
	if n <= 4 {
		return string(runes[:1]) + strings.Repeat("*", n-2) + string(runes[n-1:])
	}
	return string(runes[:2]) + "***" + string(runes[n-2:])
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func (h *SizeBetHandler) GetRules(c *gin.Context) {
	result, err := h.service.GetRules(c.Request.Context(), time.Now())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}
