package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestOpenAIResponsesStreamInterruptionLog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const output = "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n"
	const completed = "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_log\",\"usage\":{\"input_tokens\":2,\"output_tokens\":1}}}\n\n"
	const upstreamError = "event: error\ndata: {\"type\":\"error\",\"code\":\"upstream_stream_read_error\",\"message\":\"private-upstream-message\"}\n\n"
	const failed = "event: response.failed\ndata: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"private-provider-code\"}}}\n\n"
	tests := []struct {
		name             string
		body             string
		readErr          error
		cancelDownstream bool
		failDownstream   bool
		direction        string
		signal           string
		detail           string
	}{
		{name: "completed", body: output + completed},
		{name: "upstream SSE error", body: output + upstreamError + failed, direction: "upstream", signal: "upstream_sse_error", detail: "upstream_stream_read_error"},
		{name: "provider code omitted", body: output + failed, direction: "upstream", signal: "upstream_sse_response_failed"},
		{name: "upstream read error", body: output, readErr: io.ErrUnexpectedEOF, direction: "upstream", signal: "upstream_read_error", detail: "unexpected_eof"},
		{name: "premature EOF", body: output, direction: "upstream", signal: "upstream_eof_before_terminal"},
		{name: "downstream cancellation", body: output, readErr: context.Canceled, cancelDownstream: true, direction: "downstream", signal: "downstream_context_done", detail: "canceled"},
		{name: "downstream write fails before upstream error", body: output + upstreamError, failDownstream: true, direction: "downstream", signal: "downstream_write_error", detail: "other_io_error"},
		{name: "cancellation and EOF both visible", body: output, readErr: io.ErrUnexpectedEOF, cancelDownstream: true, direction: "undetermined", signal: "upstream_read_error", detail: "unexpected_eof"},
		{name: "upstream context cancels independently", body: output, readErr: context.Canceled, direction: "undetermined", signal: "upstream_read_context_done", detail: "canceled"},
	}
	for _, mode := range []string{"native_sse", "passthrough_sse"} {
		t.Run(mode, func(t *testing.T) {
			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					core, logs := observer.New(zap.InfoLevel)
					log := zap.New(core).With(zap.String("request_id", "local-rid"), zap.String("client_request_id", "client-rid"))
					requestCtx, cancel := context.WithCancel(logger.IntoContext(context.Background(), log))
					defer cancel()
					if tt.cancelDownstream {
						cancel()
					}
					recorder := httptest.NewRecorder()
					c, _ := gin.CreateTestContext(recorder)
					c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(requestCtx)
					if tt.failDownstream {
						c.Writer = &passthroughFlushTestWriter{ResponseWriter: c.Writer, recorder: recorder, failAfterWrites: 0}
					}
					body := io.NopCloser(strings.NewReader(tt.body))
					if tt.readErr != nil {
						body = &passthroughFlushTestErrorBody{payload: []byte(tt.body), err: tt.readErr}
					}
					// A detached forwarding context must still report the downstream context state.
					forwardCtx := context.WithoutCancel(requestCtx)
					upstreamCtx, cancelUpstream := context.WithCancel(forwardCtx)
					defer cancelUpstream()
					if tt.readErr == context.Canceled {
						cancelUpstream()
					}
					resp := &http.Response{
						StatusCode: http.StatusOK, Proto: "HTTP/1.1", Body: body,
						Header:  http.Header{"X-Request-Id": []string{"upstream-rid"}},
						Request: httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(upstreamCtx),
					}
					account := &Account{ID: 141, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
					svc := &OpenAIGatewayService{cfg: &config.Config{}}
					if mode == "passthrough_sse" {
						_, _ = svc.handleStreamingResponsePassthrough(forwardCtx, resp, c, account, time.Now(), "gpt-test", "gpt-test")
					} else {
						_, _ = svc.handleStreamingResponse(forwardCtx, resp, c, account, time.Now(), "gpt-test", "gpt-test")
					}

					entries := logs.FilterMessage("openai.stream_interruption").All()
					if tt.signal == "" {
						require.Empty(t, entries)
						return
					}
					require.Len(t, entries, 1)
					fields := entries[0].ContextMap()
					require.Equal(t, tt.direction, fields["direction"])
					require.Equal(t, tt.signal, fields["signal"])
					require.Equal(t, tt.detail, fields["detail"])
					require.Equal(t, mode, fields["stream_mode"])
					require.Equal(t, "local-rid", fields["request_id"])
					require.Equal(t, "client-rid", fields["client_request_id"])
					require.Equal(t, "upstream-rid", fields["upstream_request_id"])
					require.Equal(t, int64(141), fields["account_id"])
					if tt.readErr == context.Canceled {
						require.Equal(t, "canceled", fields["upstream_request_context_state"])
					} else {
						require.Equal(t, "active", fields["upstream_request_context_state"])
					}
					if tt.cancelDownstream {
						require.Equal(t, "canceled", fields["downstream_context_state"])
					} else {
						require.Equal(t, "active", fields["downstream_context_state"])
					}
					for _, field := range fields {
						if value, ok := field.(string); ok {
							require.NotContains(t, value, "private-")
						}
					}
				})
			}
		})
	}
}
