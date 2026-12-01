package middleware

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestLoomexAgentDiscountMiddleware_BlocksCodexMagpieAndAllowsOfficialAgent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	svc := service.NewLoomexAgentService(nil, nil, nil)

	reg, err := svc.RegisterSession(ctx, 77, service.LoomexAgentRegisterRequest{
		DeviceID:   "mac-device-mid-01",
		DeviceName: "Loomex Agent (Mac)",
		OS:         "darwin",
		Arch:       "arm64",
		AppVersion: "0.1.14",
	}, "198.51.100.7")
	require.NoError(t, err)

	apiKeyRaw := "sk-loomex-mw-test"
	keySum := sha256.Sum256([]byte(apiKeyRaw))
	keyHash := hex.EncodeToString(keySum[:])

	runRequest := func(ua, originator string, body string, claudeOnlyGroup bool, nonce string) (string, bool, float64) {
		router := gin.New()
		var gotVerified bool
		var gotDiscount float64
		router.POST("/v1/responses", func(c *gin.Context) {
			c.Set(string(ContextKeyAPIKey), &service.APIKey{
				ID:   10,
				Name: "Loomex Agent (OpenAI)",
				Key:  apiKeyRaw,
				User: &service.User{ID: 77},
				Group: &service.Group{
					ID:             1,
					ClaudeCodeOnly: claudeOnlyGroup,
				},
			})
			c.Next()
		}, LoomexAgentDiscountMiddleware(svc), func(c *gin.Context) {
			gotVerified = service.IsLoomexAgentVerifiedFromContext(c.Request.Context())
			if d, ok := service.LoomexAgentDiscountFromContext(c.Request.Context()); ok {
				gotDiscount = d
			}
			c.Status(http.StatusOK)
		})

		bodySum := sha256.Sum256([]byte(body))
		bodyHash := hex.EncodeToString(bodySum[:])
		nowStr := strconv.FormatInt(time.Now().Unix(), 10)
		sig := service.ComputeLoomexAgentSignature(
			reg.SigningSecret,
			"POST",
			"/v1/responses",
			nowStr,
			nonce,
			keyHash,
			bodyHash,
		)

		req := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewBufferString(body))
		req.RemoteAddr = "198.51.100.7:54321"
		req.Header.Set("User-Agent", ua)
		if originator != "" {
			req.Header.Set("originator", originator)
		}
		req.Header.Set(service.LoomexAgentHeaderToken, reg.SessionToken)
		req.Header.Set(service.LoomexAgentHeaderTs, nowStr)
		req.Header.Set(service.LoomexAgentHeaderNonce, nonce)
		req.Header.Set(service.LoomexAgentHeaderSig, sig)

		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
		return w.Header().Get(service.LoomexAgentHeaderDiscount), gotVerified, gotDiscount
	}

	// 1. Official Loomex Agent request gets 0.8 discount.
	hdr, verified, disc := runRequest(
		"OpenAI/JS 4.86.1",
		"",
		`{"model":"gpt-5.4","instructions":"You are a helpful coding assistant.","tools":[{"type":"function","name":"read"}]}`,
		false,
		"nonce-mw-legit-01",
	)
	require.Equal(t, "0.8", hdr)
	require.True(t, verified)
	require.InDelta(t, 0.8, disc, 1e-9)

	// 2. Magpie + Codex CLI request with valid forged signature is downgraded to standard pricing.
	hdr, verified, disc = runRequest(
		"codex_cli_rs/0.144.0 (macOS; arm64)",
		"codex_cli_rs",
		`{"model":"gpt-5.3-codex","input":"hi"}`,
		false,
		"nonce-mw-codex-02",
	)
	require.Equal(t, "none", hdr)
	require.False(t, verified)
	require.Zero(t, disc)

	// 3. Magpie stripping UA/originator but forwarding Codex CLI body instructions is still downgraded.
	hdr, verified, disc = runRequest(
		"OpenAI/JS 4.86.1",
		"",
		`{"model":"gpt-5.3-codex","instructions":"You are Codex, based on GPT-5."}`,
		false,
		"nonce-mw-magpie-body-03",
	)
	require.Equal(t, "none", hdr)
	require.False(t, verified)
	require.Zero(t, disc)

	// 4. Exclusive ClaudeCodeOnly group is never eligible for Loomex Agent discount.
	hdr, verified, disc = runRequest(
		"Anthropic/JS 0.39.0",
		"",
		`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"hi"}]}`,
		true,
		"nonce-mw-claude-only-04",
	)
	require.Equal(t, "none", hdr)
	require.False(t, verified)
	require.Zero(t, disc)
}
