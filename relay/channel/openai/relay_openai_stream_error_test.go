package openai

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

func TestOaiStreamHandlerReturnsErrorOnStreamedOpenAIErrorPayload(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})

	body := strings.NewReader("data: {\"error\":{\"message\":\"Asset upload returned 403\",\"type\":\"upstream_error\",\"code\":\"upstream_error\"}}\n\ndata: [DONE]\n\n")
	resp := &http.Response{Body: io.NopCloser(body)}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	start := time.Now()
	info := &relaycommon.RelayInfo{
		StartTime:         start,
		FirstResponseTime: start.Add(-time.Second),
		DisablePing:       true,
		RelayMode:         relayconstant.RelayModeChatCompletions,
		RelayFormat:       types.RelayFormatOpenAI,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "grok-4.20-0309-reasoning",
		},
	}

	usage, err := OaiStreamHandler(ctx, info, resp)
	if usage != nil {
		t.Fatalf("expected nil usage, got %+v", usage)
	}
	if err == nil {
		t.Fatal("expected streamed upstream error to be returned")
	}
	if err.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected status 500, got %d", err.StatusCode)
	}
	if err.GetErrorCode() != types.ErrorCode("upstream_error") {
		t.Fatalf("expected error code upstream_error, got %s", err.GetErrorCode())
	}
	if !strings.Contains(err.Error(), "Asset upload returned 403") {
		t.Fatalf("expected upstream error message to be preserved, got %q", err.Error())
	}
	if info.StreamStatus == nil || !info.StreamStatus.HasErrors() {
		t.Fatal("expected stream status to record an error")
	}
	if recorder.Body.Len() != 0 {
		t.Fatalf("expected no downstream body to be written, got %q", recorder.Body.String())
	}
}

func newBlockingStreamResponse() (*http.Response, func()) {
	reader, writer := io.Pipe()
	return &http.Response{Body: reader}, func() {
		_ = writer.Close()
	}
}

func TestOaiStreamHandlerReturnsRetryErrorOnFirstResponseTimeout(t *testing.T) {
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

	resp, release := newBlockingStreamResponse()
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
		RelayMode:         relayconstant.RelayModeChatCompletions,
		RelayFormat:       types.RelayFormatOpenAI,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "deepseek/deepseek-v4-pro",
		},
	}

	usage, err := OaiStreamHandler(ctx, info, resp)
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
	if info.StreamStatus == nil || info.StreamStatus.EndReason != relaycommon.StreamEndReasonTimeout {
		t.Fatalf("expected stream timeout end reason, got %+v", info.StreamStatus)
	}
	if info.HasSendResponse() {
		t.Fatal("expected first response to remain unsent")
	}
}

func TestOaiStreamHandlerReturnsRetryErrorOnRoleOnlyEmptyStream(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})

	body := strings.NewReader(
		"data: {\"id\":\"chatcmpl-empty\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"grok-4.20-0309-reasoning\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\"},\"finish_reason\":null}]}\n\n" +
			"data: {\"id\":\"chatcmpl-empty\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"grok-4.20-0309-reasoning\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":0,\"total_tokens\":10}}\n\n" +
			"data: [DONE]\n\n",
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
		RelayMode:         relayconstant.RelayModeChatCompletions,
		RelayFormat:       types.RelayFormatOpenAI,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "grok-4.20-0309-reasoning",
		},
	}

	usage, err := OaiStreamHandler(ctx, info, resp)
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

func TestOaiStreamHandlerFlushesLeadingRoleChunkWhenContentArrives(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})

	body := strings.NewReader(
		"data: {\"id\":\"chatcmpl-ok\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"grok-4.20-0309-reasoning\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\"},\"finish_reason\":null}]}\n\n" +
			"data: {\"id\":\"chatcmpl-ok\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"grok-4.20-0309-reasoning\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello\"},\"finish_reason\":null}]}\n\n" +
			"data: {\"id\":\"chatcmpl-ok\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"grok-4.20-0309-reasoning\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":1,\"total_tokens\":11}}\n\n" +
			"data: [DONE]\n\n",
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
		RelayMode:         relayconstant.RelayModeChatCompletions,
		RelayFormat:       types.RelayFormatOpenAI,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "grok-4.20-0309-reasoning",
		},
	}

	usage, err := OaiStreamHandler(ctx, info, resp)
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

func TestContainsInlineBase64ImageChatDelta(t *testing.T) {
	if containsInlineBase64ImageChatDelta("{\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}") {
		t.Fatal("expected ordinary text chunk not to be blocked")
	}
	if !containsInlineBase64ImageChatDelta("{\"choices\":[{\"delta\":{\"content\":\"![image](data:image/jpeg;base64,abc)\"}}]}") {
		t.Fatal("expected inline base64 image chunk to be blocked")
	}
	if !containsInlineBase64ImageChatDelta("{broken data:image/jpeg;base64,abc") {
		t.Fatal("expected malformed inline base64 image chunk to be blocked")
	}
}

func TestOaiStreamHandlerBlocksInlineBase64ImageWithoutError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})

	body := strings.NewReader(
		"data: {\"id\":\"chatcmpl-image\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"grok-4.20-fast\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\"},\"finish_reason\":null}]}\n\n" +
			"data: {\"id\":\"chatcmpl-image\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"grok-4.20-fast\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"![image](data:image/jpeg;base64,/9j/abc)\"},\"finish_reason\":null}]}\n\n" +
			"data: [DONE]\n\n",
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
		RelayMode:         relayconstant.RelayModeChatCompletions,
		RelayFormat:       types.RelayFormatOpenAI,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "grok-4.20-fast",
		},
	}

	usage, err := OaiStreamHandler(ctx, info, resp)
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if usage == nil {
		t.Fatal("expected usage to be returned")
	}
	if usage.CompletionTokens <= 0 || usage.CompletionTokens > 100 {
		t.Fatalf("expected short redirect usage, got %+v", usage)
	}
	bodyText := recorder.Body.String()
	if !strings.Contains(bodyText, inlineImageRedirectMessage) {
		t.Fatalf("expected redirect message, got %q", bodyText)
	}
	if strings.Contains(bodyText, "data:image/") {
		t.Fatalf("expected base64 image to be withheld, got %q", bodyText)
	}
	if !strings.Contains(bodyText, "[DONE]") {
		t.Fatalf("expected done marker, got %q", bodyText)
	}
	if info.StreamStatus == nil || info.StreamStatus.EndReason != relaycommon.StreamEndReasonDone {
		t.Fatalf("expected normal done stream status, got %+v", info.StreamStatus)
	}
}
