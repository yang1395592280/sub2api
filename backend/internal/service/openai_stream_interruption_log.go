package service

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

// Each HTTP stream attempt reports its first observed interruption signal. A
// read error identifies the affected leg, even when the peer that closed it is
// unknown. A canceled downstream context can make the direction ambiguous.
type openAIStreamInterruptionLog struct {
	ctx               context.Context
	downstreamContext context.Context
	account           *Account
	upstream          *http.Response
	upstreamRequestID string
	mode              string
	model             string
	startTime         time.Time
	recorded          bool
}

func newOpenAIStreamInterruptionLog(ctx context.Context, c *gin.Context, account *Account, resp *http.Response, upstreamRequestID, mode, model string, startTime time.Time) openAIStreamInterruptionLog {
	downstreamContext := context.Background()
	if c.Request != nil {
		downstreamContext = c.Request.Context()
	}
	return openAIStreamInterruptionLog{
		ctx: ctx, downstreamContext: downstreamContext, account: account, upstream: resp,
		upstreamRequestID: upstreamRequestID, mode: mode, model: model, startTime: startTime,
	}
}

func (l *openAIStreamInterruptionLog) note(direction, signal, detail string, outputStarted bool) {
	if l.recorded {
		return
	}
	l.recorded = true
	downstreamState := openAIStreamContextState(l.downstreamContext.Err())
	if (signal == "upstream_read_error" || signal == "upstream_eof_before_terminal") && downstreamState != "active" {
		// Both signals are visible here. Their order on the network is unknown.
		direction = "undetermined"
	}
	fields := []zap.Field{
		zap.String("component", "service.openai_gateway"),
		zap.String("direction", direction),
		zap.String("signal", signal),
		zap.String("detail", detail),
		zap.String("stream_mode", l.mode),
		zap.String("model", l.model),
		zap.String("upstream_request_id", l.upstreamRequestID),
		zap.Int("upstream_http_status", l.upstream.StatusCode),
		zap.String("upstream_http_protocol", l.upstream.Proto),
		zap.String("downstream_context_state", downstreamState),
		zap.Bool("output_started", outputStarted),
		zap.Int64("elapsed_ms", time.Since(l.startTime).Milliseconds()),
	}
	if l.upstream.Request != nil {
		fields = append(fields, zap.String("upstream_request_context_state", openAIStreamContextState(l.upstream.Request.Context().Err())))
	}
	if l.account != nil {
		fields = append(fields, zap.Int64("account_id", l.account.ID))
	}
	logger.FromContext(l.ctx).Info("openai.stream_interruption", fields...)
}

func (l *openAIStreamInterruptionLog) noteReadEnd(err error, outputStarted bool) {
	if l.recorded {
		return
	}
	switch {
	case err == nil:
		l.note("upstream", "upstream_eof_before_terminal", "", outputStarted)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		if downstreamErr := l.downstreamContext.Err(); downstreamErr != nil && errors.Is(err, downstreamErr) {
			l.note("downstream", "downstream_context_done", openAIStreamContextState(downstreamErr), outputStarted)
			return
		}
		l.note("undetermined", "upstream_read_context_done", openAIStreamContextState(err), outputStarted)
	case errors.Is(err, bufio.ErrTooLong), errors.Is(err, errOpenAIFirstOutputScannerLimit), errors.Is(err, errSSETransportLimit):
		l.note("gateway", "stream_size_limit", "", outputStarted)
	case errors.Is(err, errOpenAISSEPanic):
		l.note("gateway", "stream_reader_panic", "", outputStarted)
	default:
		l.note("upstream", "upstream_read_error", openAIStreamIOErrorKind(err), outputStarted)
	}
}

func (l *openAIStreamInterruptionLog) noteDownstreamContext(outputStarted bool) {
	if err := l.downstreamContext.Err(); err != nil {
		l.note("downstream", "downstream_context_done", openAIStreamContextState(err), outputStarted)
	}
}

func (l *openAIStreamInterruptionLog) noteUpstreamEvent(eventType string, payload []byte, outputStarted bool) {
	if l.recorded {
		return
	}
	// Keep known transport codes for cross-gateway correlation. Upstream error
	// messages and arbitrary codes may contain request data or credentials.
	code := gjson.GetBytes(payload, "code").String()
	if code == "" {
		code = gjson.GetBytes(payload, "response.error.code").String()
	}
	if code == "" {
		code = gjson.GetBytes(payload, "error.code").String()
	}
	switch code {
	case OpenAIUpstreamStreamReadErrorCode, OpenAIUpstreamHTTP2StreamErrorCode, OpenAIUpstreamStreamTruncatedCode:
	default:
		code = ""
	}
	signal := "upstream_sse_error"
	if eventType == "response.failed" {
		signal = "upstream_sse_response_failed"
	}
	l.note("upstream", signal, code, outputStarted)
}

func openAIStreamContextState(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	default:
		return "active"
	}
}

func openAIStreamIOErrorKind(err error) string {
	switch {
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "unexpected_eof"
	case errors.Is(err, io.EOF):
		return "eof"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return openAIStreamContextState(err)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout"
	}
	if code, _ := classifyOpenAIUpstreamStreamReadError(err); code == OpenAIUpstreamHTTP2StreamErrorCode {
		return "http2_stream_error"
	}
	if isOpenAIUpstreamConnectionResetError(err) {
		return "connection_interrupted"
	}
	return "other_io_error"
}
