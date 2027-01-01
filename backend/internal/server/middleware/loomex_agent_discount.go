package middleware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// LoomexAgentDiscountMiddleware verifies signed Loomex Agent gateway requests and
// injects the verified discount multiplier into request context for balance pay-as-you-go billing.
// Requests without agent headers, from third-party CLI/proxy tools (e.g. Magpie/Codex/Claude Code),
// or with invalid/expired signatures gracefully fall back to standard pricing.
func LoomexAgentDiscountMiddleware(agentService *service.LoomexAgentService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if agentService == nil {
			c.Next()
			return
		}
		token := strings.TrimSpace(c.GetHeader(service.LoomexAgentHeaderToken))
		if token == "" {
			c.Next()
			return
		}

		apiKey, ok := GetAPIKeyFromContext(c)
		if !ok || apiKey == nil || apiKey.User == nil || apiKey.Key == "" {
			c.Next()
			return
		}

		clientIP := SecurityClientIP(c)

		// 社区算力出租分组本身为低价共享池，不叠加 Agent 88 折，保证平台抽成与防套利边界。
		if apiKey.Group != nil && apiKey.Group.IsTokenRental() {
			c.Header(service.LoomexAgentHeaderDiscount, "none")
			c.Next()
			return
		}

		// Exclusive CLI-only groups (e.g. Claude Code only) are never eligible for Loomex Agent discount.
		if apiKey.Group != nil && apiKey.Group.ClaudeCodeOnly {
			logger.FromContext(c.Request.Context()).Warn("loomex agent discount rejected",
				zap.String("reason", "group_claude_code_only"),
				zap.Int64("user_id", apiKey.User.ID),
				zap.Int64("api_key_id", apiKey.ID),
				zap.String("api_key_name", apiKey.Name),
				zap.String("client_ip", clientIP),
				zap.String("user_agent", c.GetHeader("User-Agent")),
			)
			agentService.RecordSecurityEvent(service.LoomexAgentSecurityEvent{
				EventType: "group_blocked",
				Reason:    "group_claude_code_only",
				UserID:    apiKey.User.ID,
				IP:        clientIP,
				UserAgent: c.GetHeader("User-Agent"),
			})
			c.Header(service.LoomexAgentHeaderDiscount, "none")
			c.Next()
			return
		}

		var bodyBytes []byte
		if c.Request.Body != nil {
			raw, err := io.ReadAll(c.Request.Body)
			if err != nil {
				c.Next()
				return
			}
			bodyBytes = raw
			c.Request.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		}

		// Reject third-party CLI / local gateway proxies (e.g. Magpie + Codex CLI) trying to spoof agent discount.
		if blocked, reason := service.DetectExternalClientForLoomexDiscount(c.Request.Header, bodyBytes); blocked {
			logger.FromContext(c.Request.Context()).Warn("loomex agent discount rejected",
				zap.String("reason", reason),
				zap.Int64("user_id", apiKey.User.ID),
				zap.Int64("api_key_id", apiKey.ID),
				zap.String("api_key_name", apiKey.Name),
				zap.String("client_ip", clientIP),
				zap.String("user_agent", c.GetHeader("User-Agent")),
				zap.String("originator", c.GetHeader("originator")),
			)
			agentService.RecordSecurityEvent(service.LoomexAgentSecurityEvent{
				EventType: "external_client",
				Reason:    reason,
				UserID:    apiKey.User.ID,
				IP:        clientIP,
				UserAgent: c.GetHeader("User-Agent"),
			})
			c.Header(service.LoomexAgentHeaderDiscount, "none")
			c.Next()
			return
		}

		sum := sha256.Sum256(bodyBytes)
		bodySHA256 := hex.EncodeToString(sum[:])

		discount, _, verified := agentService.VerifyGatewayDiscount(
			c.Request.Context(),
			apiKey.User.ID,
			apiKey.Key,
			service.LoomexAgentSignatureInput{
				Token:      token,
				Timestamp:  c.GetHeader(service.LoomexAgentHeaderTs),
				Nonce:      c.GetHeader(service.LoomexAgentHeaderNonce),
				Signature:  c.GetHeader(service.LoomexAgentHeaderSig),
				Method:     c.Request.Method,
				Path:       c.Request.URL.Path,
				BodySHA256: bodySHA256,
				ClientIP:   clientIP,
			},
		)
		if verified {
			ctx := service.WithLoomexAgentVerified(c.Request.Context())
			if discount > 0 && discount < 1.0 {
				ctx = service.WithLoomexAgentDiscount(ctx, discount)
				c.Header(service.LoomexAgentHeaderDiscount, strconv.FormatFloat(discount, 'f', -1, 64))
			} else {
				c.Header(service.LoomexAgentHeaderDiscount, "none")
			}
			c.Request = c.Request.WithContext(ctx)
		} else {
			logger.FromContext(c.Request.Context()).Warn("loomex agent discount rejected",
				zap.String("reason", "signature_or_session_invalid"),
				zap.Int64("user_id", apiKey.User.ID),
				zap.Int64("api_key_id", apiKey.ID),
				zap.String("api_key_name", apiKey.Name),
				zap.String("client_ip", clientIP),
				zap.String("user_agent", c.GetHeader("User-Agent")),
			)
			agentService.RecordSecurityEvent(service.LoomexAgentSecurityEvent{
				EventType: "hmac_failed",
				Reason:    "signature_or_session_invalid",
				UserID:    apiKey.User.ID,
				IP:        clientIP,
				UserAgent: c.GetHeader("User-Agent"),
			})
			c.Header(service.LoomexAgentHeaderDiscount, "none")
		}
		c.Next()
	}
}
