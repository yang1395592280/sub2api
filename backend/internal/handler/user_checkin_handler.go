package handler

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type CheckinHandler struct {
	checkin     *service.CheckinService
	auth        *service.AuthService
	loomexAgent *service.LoomexAgentService
}

func NewCheckinHandler(checkin *service.CheckinService, auth *service.AuthService) *CheckinHandler {
	return &CheckinHandler{checkin: checkin, auth: auth}
}

func (h *CheckinHandler) SetLoomexAgentService(agentService *service.LoomexAgentService) {
	h.loomexAgent = agentService
}

func (h *CheckinHandler) Status(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	status, err := h.checkin.GetStatus(c.Request.Context(), subject.UserID, c.Query("month"), "Asia/Shanghai")
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, status)
}

func (h *CheckinHandler) Challenge(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	token, err := h.checkin.CreatePageToken(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"token": token})
}

func (h *CheckinHandler) Claim(c *gin.Context) { h.play(c, false) }
func (h *CheckinHandler) Bonus(c *gin.Context) { h.play(c, true) }

func (h *CheckinHandler) play(c *gin.Context, bonus bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req struct {
		Token          string `json:"page_token"`
		Website        string `json:"website"`
		TurnstileToken string `json:"turnstile_token"`
		TencentTicket  string `json:"tencent_ticket"`
		TencentRandstr string `json:"tencent_randstr"`
		SelectedSlot   int    `json:"selected_slot"`
		UseCritCard    bool   `json:"use_crit_card"`
	}
	var rawBody []byte
	if c.Request.Body != nil {
		b, err := io.ReadAll(c.Request.Body)
		if err != nil {
			response.BadRequest(c, "Invalid check-in request")
			return
		}
		rawBody = b
		c.Request.Body = io.NopCloser(bytes.NewReader(rawBody))
	}
	if len(bytes.TrimSpace(rawBody)) == 0 || json.Unmarshal(rawBody, &req) != nil {
		response.BadRequest(c, "Invalid check-in request")
		return
	}
	ctx := c.Request.Context()
	ip := middleware.SecurityClientIP(c)
	record := func(event string) bool {
		if err := h.checkin.SecurityEvent(ctx, subject.UserID, event, ip, c.Request.UserAgent()); err != nil {
			response.ErrorFrom(c, err)
			return false
		}
		return true
	}
	if req.Website != "" {
		if record("honeypot") {
			response.Forbidden(c, "签到验证失败，请刷新页面后重试")
		}
		return
	}
	valid, err := h.checkin.CheckPageToken(ctx, subject.UserID, req.Token)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if !valid {
		if record("page_bypass") {
			response.Forbidden(c, "签到验证已失效，请刷新页面后重试")
		}
		return
	}
	// 官方 Loomex Agent 已验签请求安全豁免人机验证码（仍保留 honeypot 与一次性 page_token 校验）
	agentVerified := false
	if h.loomexAgent != nil && strings.TrimSpace(c.GetHeader(service.LoomexAgentHeaderToken)) != "" {
		sum := sha256.Sum256(rawBody)
		agentVerified = h.loomexAgent.VerifyUserSignedRequest(ctx, subject.UserID, service.LoomexAgentSignatureInput{
			Token:      c.GetHeader(service.LoomexAgentHeaderToken),
			Timestamp:  c.GetHeader(service.LoomexAgentHeaderTs),
			Nonce:      c.GetHeader(service.LoomexAgentHeaderNonce),
			Signature:  c.GetHeader(service.LoomexAgentHeaderSig),
			Method:     c.Request.Method,
			Path:       c.Request.URL.Path,
			BodySHA256: hex.EncodeToString(sum[:]),
		})
	}
	if !agentVerified {
		if err = h.auth.VerifyCaptcha(ctx, service.CaptchaProof{TurnstileToken: req.TurnstileToken, TencentTicket: req.TencentTicket, TencentRandstr: req.TencentRandstr}, ip); err != nil {
			// Only a direct proof rejection is evidence. Misconfiguration and wrapped
			// verifier/network errors must never count toward a user's confiscation.
			switch err {
			case service.ErrTurnstileVerificationFailed, service.ErrTencentCaptchaVerificationFailed, service.ErrAliyunCaptchaVerificationFailed:
				if !record("captcha_failure") {
					return
				}
			}
			response.ErrorFrom(c, err)
			return
		}
	}
	var result *service.CheckinRecord
	if bonus {
		result, err = h.checkin.PlayLuckyBonus(ctx, subject.UserID, "Asia/Shanghai")
	} else {
		result, err = h.checkin.CheckinWithOptions(ctx, subject.UserID, "Asia/Shanghai", service.CheckinClaimOptions{
			SelectedSlot: req.SelectedSlot,
			UseCritCard:  req.UseCritCard,
		})
	}
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *CheckinHandler) Makeup(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req struct {
		Date string `json:"date"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Date) == "" {
		response.BadRequest(c, "请选择需要补签的日期")
		return
	}
	result, err := h.checkin.MakeupCheckin(c.Request.Context(), subject.UserID, req.Date, "Asia/Shanghai")
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}
