package handler

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	servermiddleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"

	"github.com/gin-gonic/gin"
)

func (h *AuthHandler) AuthorizeDesktop(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	subject, ok := servermiddleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Authentication required")
		return
	}
	var req struct {
		UserID              int64  `json:"user_id" binding:"required"`
		RedirectURI         string `json:"redirect_uri" binding:"required"`
		CodeChallenge       string `json:"code_challenge" binding:"required"`
		CodeChallengeMethod string `json:"code_challenge_method" binding:"required"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid desktop authorization request")
		return
	}
	if req.UserID != subject.UserID {
		response.Forbidden(c, "The signed-in account changed. Restart desktop authorization.")
		return
	}
	code, err := h.authService.IssueDesktopAuthCode(c.Request.Context(), subject.UserID, req.RedirectURI, req.CodeChallenge, req.CodeChallengeMethod)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"code": code})
}

func (h *AuthHandler) ExchangeDesktopCode(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req struct {
		Code         string `json:"code" binding:"required"`
		RedirectURI  string `json:"redirect_uri" binding:"required"`
		CodeVerifier string `json:"code_verifier" binding:"required"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid desktop token request")
		return
	}
	tokens, err := h.authService.ExchangeDesktopAuthCode(c.Request.Context(), req.Code, req.RedirectURI, req.CodeVerifier)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"access_token":  tokens.AccessToken,
		"refresh_token": tokens.RefreshToken,
		"expires_in":    tokens.ExpiresIn,
		"token_type":    "Bearer",
	})
}
