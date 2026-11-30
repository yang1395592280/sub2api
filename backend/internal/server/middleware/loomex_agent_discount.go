package middleware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// LoomexAgentDiscountMiddleware verifies signed Loomex Agent gateway requests and
// injects the verified discount multiplier into request context for balance pay-as-you-go billing.
// Requests without agent headers or with invalid/expired signatures gracefully fall back to standard pricing.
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
			c.Header(service.LoomexAgentHeaderDiscount, "none")
		}
		c.Next()
	}
}
