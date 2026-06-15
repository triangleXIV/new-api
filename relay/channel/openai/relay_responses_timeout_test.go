package openai

import (
	"context"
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

func TestOaiResponsesStreamHandlerReturnsRetryErrorOnFirstResponseTimeout(t *testing.T) {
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
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	start := time.Now()
	info := &relaycommon.RelayInfo{
		StartTime:         start,
		FirstResponseTime: start.Add(-time.Second),
		DisablePing:       true,
		UsingGroup:        "vip",
		ChannelMeta:       &relaycommon.ChannelMeta{},
	}

	usage, err := OaiResponsesStreamHandler(ctx, info, resp)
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

func TestOaiResponsesStreamHandlerClientGoneSkipsRetry(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})

	resp, release := newBlockingStreamResponse()
	defer release()

	requestContext, cancel := context.WithCancel(context.Background())
	cancel()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(requestContext)

	start := time.Now()
	info := &relaycommon.RelayInfo{
		StartTime:         start,
		FirstResponseTime: start.Add(-time.Second),
		DisablePing:       true,
		RelayFormat:       types.RelayFormatOpenAI,
		OriginModelName:   "gpt-5.5",
		RetryIndex:        0,
		ChannelMeta:       &relaycommon.ChannelMeta{},
	}

	usage, err := OaiResponsesStreamHandler(ctx, info, resp)
	if usage != nil {
		t.Fatalf("expected nil usage, got %+v", usage)
	}
	if err == nil {
		t.Fatal("expected client closed request error")
	}
	if err.GetErrorCode() != types.ErrorCodeClientClosedRequest {
		t.Fatalf("expected client closed request error code, got %s", err.GetErrorCode())
	}
	if err.StatusCode != 499 {
		t.Fatalf("expected status 499, got %d", err.StatusCode)
	}
	if !types.IsSkipRetryError(err) {
		t.Fatal("expected client closed request error to skip retry")
	}
	if info.StreamStatus == nil || info.StreamStatus.EndReason != relaycommon.StreamEndReasonClientGone {
		t.Fatalf("expected client_gone end reason, got %+v", info.StreamStatus)
	}
	if recorder.Body.Len() != 0 {
		t.Fatalf("expected no downstream body to be written, got %q", recorder.Body.String())
	}
}

func TestOaiResponsesStreamHandlerReturnsRetryErrorOnGPTZeroUsageWithoutMeaningfulOutput(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})

	body := strings.NewReader(
		"data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_1\",\"model\":\"gpt-5.4\",\"created_at\":1}}\n\n" +
			"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"model\":\"gpt-5.4\",\"created_at\":1,\"output\":[],\"usage\":{\"input_tokens\":0,\"output_tokens\":0,\"total_tokens\":0}}}\n\n" +
			"data: [DONE]\n\n",
	)
	resp := &http.Response{Body: io.NopCloser(body)}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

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

	usage, err := OaiResponsesStreamHandler(ctx, info, resp)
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

func TestOaiResponsesStreamHandlerReturnsRetryErrorOnLaterZeroUsageWithoutMeaningfulOutput(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})

	body := strings.NewReader(
		"data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_2\",\"model\":\"gpt-5.4\",\"created_at\":1}}\n\n" +
			"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_2\",\"model\":\"gpt-5.4\",\"created_at\":1,\"output\":[],\"usage\":{\"input_tokens\":0,\"output_tokens\":0,\"total_tokens\":0}}}\n\n" +
			"data: [DONE]\n\n",
	)
	resp := &http.Response{Body: io.NopCloser(body)}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	start := time.Now()
	info := &relaycommon.RelayInfo{
		StartTime:         start,
		FirstResponseTime: start.Add(-time.Second),
		DisablePing:       true,
		RelayFormat:       types.RelayFormatOpenAI,
		OriginModelName:   "gpt-5.4",
		RetryIndex:        1,
		ChannelMeta:       &relaycommon.ChannelMeta{},
	}

	usage, err := OaiResponsesStreamHandler(ctx, info, resp)
	if usage != nil {
		t.Fatalf("expected nil usage on retryable empty response, got %+v", usage)
	}
	if err == nil {
		t.Fatal("expected retryable empty response error on later attempt")
	}
	if err.GetErrorCode() != types.ErrorCodeEmptyResponse {
		t.Fatalf("expected empty response error code, got %s", err.GetErrorCode())
	}
	if err.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected status 503, got %d", err.StatusCode)
	}
}

func TestOaiResponsesStreamHandlerReturnsRetryErrorOnNonGPTZeroUsageWithoutMeaningfulOutput(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})

	body := strings.NewReader(
		"data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_3\",\"model\":\"deepseek-v3\",\"created_at\":1}}\n\n" +
			"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_3\",\"model\":\"deepseek-v3\",\"created_at\":1,\"output\":[],\"usage\":{\"input_tokens\":0,\"output_tokens\":0,\"total_tokens\":0}}}\n\n" +
			"data: [DONE]\n\n",
	)
	resp := &http.Response{Body: io.NopCloser(body)}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	start := time.Now()
	info := &relaycommon.RelayInfo{
		StartTime:         start,
		FirstResponseTime: start.Add(-time.Second),
		DisablePing:       true,
		RelayFormat:       types.RelayFormatOpenAI,
		OriginModelName:   "deepseek-v3",
		RetryIndex:        0,
		ChannelMeta:       &relaycommon.ChannelMeta{},
	}

	usage, err := OaiResponsesStreamHandler(ctx, info, resp)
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
}

func TestOaiResponsesStreamHandlerReturnsRetryErrorWhenPromptTokensExistButOutputIsEmpty(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})

	body := strings.NewReader(
		"data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_1b\",\"model\":\"grok\",\"created_at\":1}}\n\n" +
			"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1b\",\"model\":\"grok\",\"created_at\":1,\"output\":[],\"usage\":{\"input_tokens\":16,\"output_tokens\":0,\"total_tokens\":16}}}\n\n" +
			"data: [DONE]\n\n",
	)
	resp := &http.Response{Body: io.NopCloser(body)}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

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

	usage, err := OaiResponsesStreamHandler(ctx, info, resp)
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
