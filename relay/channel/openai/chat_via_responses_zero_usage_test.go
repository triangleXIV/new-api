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
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

func TestOaiResponsesToChatStreamHandlerReturnsRetryErrorOnZeroUsageWithoutMeaningfulOutput(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})

	body := strings.NewReader(
		"data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_chat_1\",\"model\":\"gpt-5.4\",\"created_at\":1}}\n\n" +
			"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_chat_1\",\"model\":\"gpt-5.4\",\"created_at\":1,\"output\":[],\"usage\":{\"input_tokens\":0,\"output_tokens\":0,\"total_tokens\":0}}}\n\n" +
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
		RelayFormat:       types.RelayFormatOpenAI,
		OriginModelName:   "gpt-5.4",
		RetryIndex:        0,
		ChannelMeta:       &relaycommon.ChannelMeta{},
	}

	usage, err := OaiResponsesToChatStreamHandler(ctx, info, resp)
	if usage != nil {
		t.Fatalf("expected nil usage, got %+v", usage)
	}
	if err == nil {
		t.Fatal("expected retryable empty response error")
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

func TestOaiResponsesToChatStreamHandlerReturnsRetryErrorWhenPromptTokensExistButOutputIsEmpty(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})

	body := strings.NewReader(
		"data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_chat_3\",\"model\":\"grok\",\"created_at\":1}}\n\n" +
			"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_chat_3\",\"model\":\"grok\",\"created_at\":1,\"output\":[],\"usage\":{\"input_tokens\":16,\"output_tokens\":0,\"total_tokens\":16}}}\n\n" +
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
		RelayFormat:       types.RelayFormatOpenAI,
		OriginModelName:   "grok",
		RetryIndex:        0,
		ChannelMeta:       &relaycommon.ChannelMeta{},
	}

	usage, err := OaiResponsesToChatStreamHandler(ctx, info, resp)
	if usage != nil {
		t.Fatalf("expected nil usage, got %+v", usage)
	}
	if err == nil {
		t.Fatal("expected retryable empty response error")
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

func TestOaiResponsesToChatStreamHandlerReturnsRetryErrorOnNonGPTZeroUsageWithoutMeaningfulOutput(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})

	body := strings.NewReader(
		"data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_chat_2\",\"model\":\"grok\",\"created_at\":1}}\n\n" +
			"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_chat_2\",\"model\":\"grok\",\"created_at\":1,\"output\":[],\"usage\":{\"input_tokens\":0,\"output_tokens\":0,\"total_tokens\":0}}}\n\n" +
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
		RelayFormat:       types.RelayFormatOpenAI,
		OriginModelName:   "grok",
		RetryIndex:        0,
		ChannelMeta:       &relaycommon.ChannelMeta{},
	}

	usage, err := OaiResponsesToChatStreamHandler(ctx, info, resp)
	if usage != nil {
		t.Fatalf("expected nil usage, got %+v", usage)
	}
	if err == nil {
		t.Fatal("expected retryable empty response error")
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
