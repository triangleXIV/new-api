package claude

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

func newBlockingClaudeStreamResponse() (*http.Response, func()) {
	reader, writer := io.Pipe()
	return &http.Response{Body: reader}, func() {
		_ = writer.Close()
	}
}

func TestClaudeStreamHandlerReturnsRetryErrorOnFirstResponseTimeout(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})
	oldVIPTimeout := relaycommon.VIPFirstResponseTimeout
	relaycommon.VIPFirstResponseTimeout = time.Second
	t.Cleanup(func() {
		relaycommon.VIPFirstResponseTimeout = oldVIPTimeout
	})

	resp, release := newBlockingClaudeStreamResponse()
	defer release()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	start := time.Now()
	info := &relaycommon.RelayInfo{
		StartTime:         start,
		FirstResponseTime: start.Add(-time.Second),
		DisablePing:       true,
		UsingGroup:        "vip",
		RelayFormat:       types.RelayFormatOpenAI,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "grok-4.20-0309-reasoning",
		},
	}

	usage, err := ClaudeStreamHandler(ctx, resp, info)
	if usage != nil {
		t.Fatalf("expected nil usage, got %+v", usage)
	}
	if err == nil {
		t.Fatal("expected retryable timeout error")
	}
	if err.GetErrorCode() != types.ErrorCodeChannelResponseTimeExceeded {
		t.Fatalf("expected channel response timeout error code, got %s", err.GetErrorCode())
	}
	if err.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected status 503, got %d", err.StatusCode)
	}
	if recorder.Body.Len() != 0 {
		t.Fatalf("expected no downstream body to be written, got %q", recorder.Body.String())
	}
}

func TestClaudeStreamHandlerReturnsErrorOnEmptyOpenAICompatibleStream(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})

	body := strings.NewReader(
		"data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_empty\",\"model\":\"grok-4.20-0309-reasoning\",\"usage\":{\"input_tokens\":10}}}\n\n" +
			"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":0}}\n\n",
	)
	resp := &http.Response{Body: io.NopCloser(body)}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	start := time.Now()
	info := &relaycommon.RelayInfo{
		StartTime:         start,
		FirstResponseTime: start.Add(-time.Second),
		DisablePing:       true,
		RelayFormat:       types.RelayFormatOpenAI,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "grok-4.20-0309-reasoning",
		},
	}

	usage, err := ClaudeStreamHandler(ctx, resp, info)
	if usage != nil {
		t.Fatalf("expected nil usage, got %+v", usage)
	}
	if err == nil {
		t.Fatal("expected empty streamed response to return an error")
	}
	if err.GetErrorCode() != types.ErrorCodeEmptyResponse {
		t.Fatalf("expected empty response error code, got %s", err.GetErrorCode())
	}
	if err.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected status 503, got %d", err.StatusCode)
	}
	if recorder.Body.Len() != 0 {
		t.Fatalf("expected no downstream body to be written, got %q", recorder.Body.String())
	}
}

func TestClaudeStreamHandlerFlushesBufferedStartWhenContentArrives(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})

	body := strings.NewReader(
		"data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_ok\",\"model\":\"grok-4.20-0309-reasoning\",\"usage\":{\"input_tokens\":10}}}\n\n" +
			"data: {\"type\":\"content_block_delta\",\"delta\":{\"text\":\"hello\"}}\n\n" +
			"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":1}}\n\n",
	)
	resp := &http.Response{Body: io.NopCloser(body)}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	start := time.Now()
	info := &relaycommon.RelayInfo{
		StartTime:         start,
		FirstResponseTime: start.Add(-time.Second),
		DisablePing:       true,
		RelayFormat:       types.RelayFormatOpenAI,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "grok-4.20-0309-reasoning",
		},
	}

	usage, err := ClaudeStreamHandler(ctx, resp, info)
	if usage == nil {
		t.Fatal("expected usage to be returned")
	}
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if usage.PromptTokens != 10 || usage.CompletionTokens != 1 {
		t.Fatalf("unexpected usage: %+v", usage)
	}
	if !strings.Contains(recorder.Body.String(), "\"role\":\"assistant\"") {
		t.Fatalf("expected role chunk to be flushed, got %q", recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "\"content\":\"hello\"") {
		t.Fatalf("expected content chunk to be flushed, got %q", recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "[DONE]") {
		t.Fatalf("expected done marker, got %q", recorder.Body.String())
	}
}

func TestClaudeStreamHandlerAllowsToolUseOnlyStream(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})

	body := strings.NewReader(
		"data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_tool\",\"model\":\"grok-4.20-0309-reasoning\",\"usage\":{\"input_tokens\":10}}}\n\n" +
			"data: {\"type\":\"content_block_start\",\"index\":1,\"content_block\":{\"type\":\"tool_use\",\"id\":\"toolu_1\",\"name\":\"search\",\"input\":{}}}\n\n" +
			"data: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\\\"q\\\":\\\"hi\\\"}\"}}\n\n" +
			"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"tool_use\"},\"usage\":{\"output_tokens\":0}}\n\n",
	)
	resp := &http.Response{Body: io.NopCloser(body)}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	start := time.Now()
	info := &relaycommon.RelayInfo{
		StartTime:         start,
		FirstResponseTime: start.Add(-time.Second),
		DisablePing:       true,
		RelayFormat:       types.RelayFormatOpenAI,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "grok-4.20-0309-reasoning",
		},
	}

	usage, err := ClaudeStreamHandler(ctx, resp, info)
	if usage == nil {
		t.Fatal("expected usage to be returned")
	}
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if !strings.Contains(recorder.Body.String(), "\"tool_calls\"") {
		t.Fatalf("expected tool call chunk to be flushed, got %q", recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "[DONE]") {
		t.Fatalf("expected done marker, got %q", recorder.Body.String())
	}
}
