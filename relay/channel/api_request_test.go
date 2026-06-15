package channel

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestProcessHeaderOverride_ChannelTestSkipsPassthroughRules(t *testing.T) {
	t.Parallel()

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Request.Header.Set("X-Trace-Id", "trace-123")

	info := &relaycommon.RelayInfo{
		IsChannelTest: true,
		ChannelMeta: &relaycommon.ChannelMeta{
			HeadersOverride: map[string]any{
				"*": "",
			},
		},
	}

	headers, err := processHeaderOverride(info, ctx)
	require.NoError(t, err)
	require.Empty(t, headers)
}

func TestUpstreamAttemptTimeout_ImageRelayUsesConfiguredTimeout(t *testing.T) {
	timeoutSetting := operation_setting.GetRelayTimeoutSetting()
	oldImageAttemptSeconds := timeoutSetting.ImageAttemptSeconds
	timeoutSetting.ImageAttemptSeconds = 45
	t.Cleanup(func() {
		timeoutSetting.ImageAttemptSeconds = oldImageAttemptSeconds
	})

	info := &relaycommon.RelayInfo{
		RelayMode:   relayconstant.RelayModeImagesEdits,
		UsingGroup:  "vip",
		ChannelMeta: &relaycommon.ChannelMeta{},
	}

	require.Equal(t, 45*time.Second, upstreamAttemptTimeout(info))
}

func TestProcessHeaderOverride_ChannelTestSkipsClientHeaderPlaceholder(t *testing.T) {
	t.Parallel()

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Request.Header.Set("X-Trace-Id", "trace-123")

	info := &relaycommon.RelayInfo{
		IsChannelTest: true,
		ChannelMeta: &relaycommon.ChannelMeta{
			HeadersOverride: map[string]any{
				"X-Upstream-Trace": "{client_header:X-Trace-Id}",
			},
		},
	}

	headers, err := processHeaderOverride(info, ctx)
	require.NoError(t, err)
	_, ok := headers["x-upstream-trace"]
	require.False(t, ok)
}

func TestProcessHeaderOverride_NonTestKeepsClientHeaderPlaceholder(t *testing.T) {
	t.Parallel()

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Request.Header.Set("X-Trace-Id", "trace-123")

	info := &relaycommon.RelayInfo{
		IsChannelTest: false,
		ChannelMeta: &relaycommon.ChannelMeta{
			HeadersOverride: map[string]any{
				"X-Upstream-Trace": "{client_header:X-Trace-Id}",
			},
		},
	}

	headers, err := processHeaderOverride(info, ctx)
	require.NoError(t, err)
	require.Equal(t, "trace-123", headers["x-upstream-trace"])
}

func TestProcessHeaderOverride_RuntimeOverrideIsFinalHeaderMap(t *testing.T) {
	t.Parallel()

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	info := &relaycommon.RelayInfo{
		IsChannelTest:             false,
		UseRuntimeHeadersOverride: true,
		RuntimeHeadersOverride: map[string]any{
			"x-static":  "runtime-value",
			"x-runtime": "runtime-only",
		},
		ChannelMeta: &relaycommon.ChannelMeta{
			HeadersOverride: map[string]any{
				"X-Static": "legacy-value",
				"X-Legacy": "legacy-only",
			},
		},
	}

	headers, err := processHeaderOverride(info, ctx)
	require.NoError(t, err)
	require.Equal(t, "runtime-value", headers["x-static"])
	require.Equal(t, "runtime-only", headers["x-runtime"])
	_, exists := headers["x-legacy"]
	require.False(t, exists)
}

func TestProcessHeaderOverride_PassthroughSkipsAcceptEncoding(t *testing.T) {
	t.Parallel()

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Request.Header.Set("X-Trace-Id", "trace-123")
	ctx.Request.Header.Set("Accept-Encoding", "gzip")

	info := &relaycommon.RelayInfo{
		IsChannelTest: false,
		ChannelMeta: &relaycommon.ChannelMeta{
			HeadersOverride: map[string]any{
				"*": "",
			},
		},
	}

	headers, err := processHeaderOverride(info, ctx)
	require.NoError(t, err)
	require.Equal(t, "trace-123", headers["x-trace-id"])

	_, hasAcceptEncoding := headers["accept-encoding"]
	require.False(t, hasAcceptEncoding)
}

func TestProcessHeaderOverride_PassHeadersTemplateSetsRuntimeHeaders(t *testing.T) {
	t.Parallel()

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	ctx.Request.Header.Set("Originator", "Codex CLI")
	ctx.Request.Header.Set("Session_id", "sess-123")

	info := &relaycommon.RelayInfo{
		IsChannelTest: false,
		RequestHeaders: map[string]string{
			"Originator": "Codex CLI",
			"Session_id": "sess-123",
		},
		ChannelMeta: &relaycommon.ChannelMeta{
			ParamOverride: map[string]any{
				"operations": []any{
					map[string]any{
						"mode":  "pass_headers",
						"value": []any{"Originator", "Session_id", "X-Codex-Beta-Features"},
					},
				},
			},
			HeadersOverride: map[string]any{
				"X-Static": "legacy-value",
			},
		},
	}

	_, err := relaycommon.ApplyParamOverrideWithRelayInfo([]byte(`{"model":"gpt-4.1"}`), info)
	require.NoError(t, err)
	require.True(t, info.UseRuntimeHeadersOverride)
	require.Equal(t, "Codex CLI", info.RuntimeHeadersOverride["originator"])
	require.Equal(t, "sess-123", info.RuntimeHeadersOverride["session_id"])
	_, exists := info.RuntimeHeadersOverride["x-codex-beta-features"]
	require.False(t, exists)
	require.Equal(t, "legacy-value", info.RuntimeHeadersOverride["x-static"])

	headers, err := processHeaderOverride(info, ctx)
	require.NoError(t, err)
	require.Equal(t, "Codex CLI", headers["originator"])
	require.Equal(t, "sess-123", headers["session_id"])
	_, exists = headers["x-codex-beta-features"]
	require.False(t, exists)

	upstreamReq := httptest.NewRequest(http.MethodPost, "https://example.com/v1/responses", nil)
	applyHeaderOverrideToRequest(upstreamReq, headers)
	require.Equal(t, "Codex CLI", upstreamReq.Header.Get("Originator"))
	require.Equal(t, "sess-123", upstreamReq.Header.Get("Session_id"))
	require.Empty(t, upstreamReq.Header.Get("X-Codex-Beta-Features"))
}

func TestDoRequest_StreamVIPResponseHeaderTimeoutReturnsRetryableError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldVIPTimeout := relaycommon.VIPFirstResponseTimeout
	relaycommon.VIPFirstResponseTimeout = time.Second
	t.Cleanup(func() {
		relaycommon.VIPFirstResponseTimeout = oldVIPTimeout
	})

	service.InitHttpClient()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(1500 * time.Millisecond)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("data: {\"ok\":true}\n\n"))
	}))
	defer server.Close()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"stream":true}`))

	req, err := http.NewRequest(http.MethodPost, server.URL, strings.NewReader(`{"stream":true}`))
	require.NoError(t, err)

	info := &relaycommon.RelayInfo{
		IsStream:    true,
		UsingGroup:  "vip",
		ChannelMeta: &relaycommon.ChannelMeta{},
	}

	resp, reqErr := DoRequest(ctx, req, info)
	require.Nil(t, resp)
	require.Error(t, reqErr)

	var newAPIError *types.NewAPIError
	require.True(t, errors.As(reqErr, &newAPIError))
	require.Equal(t, types.ErrorCodeChannelResponseTimeExceeded, newAPIError.GetErrorCode())
	require.Equal(t, http.StatusServiceUnavailable, newAPIError.StatusCode)
	require.Contains(t, newAPIError.Error(), "upstream first response timeout after 1s")
}

func TestDoRequest_ClientGoneSkipsRetryBeforeUpstreamCall(t *testing.T) {
	gin.SetMode(gin.TestMode)

	service.InitHttpClient()

	var called atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	requestContext, cancel := context.WithCancel(context.Background())
	cancel()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"stream":true}`)).WithContext(requestContext)

	req, err := http.NewRequestWithContext(requestContext, http.MethodPost, server.URL, strings.NewReader(`{"stream":true}`))
	require.NoError(t, err)

	info := &relaycommon.RelayInfo{
		IsStream:    true,
		ChannelMeta: &relaycommon.ChannelMeta{},
	}

	resp, reqErr := DoRequest(ctx, req, info)
	require.Nil(t, resp)
	require.Error(t, reqErr)
	require.False(t, called.Load(), "upstream server should not be called after client cancellation")

	var newAPIError *types.NewAPIError
	require.True(t, errors.As(reqErr, &newAPIError))
	require.Equal(t, types.ErrorCodeClientClosedRequest, newAPIError.GetErrorCode())
	require.Equal(t, 499, newAPIError.StatusCode)
	require.True(t, types.IsSkipRetryError(newAPIError))
}

func TestDoRequest_ClientGoneSkipsRetryWhenUpstreamFailsBeforeFirstResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)

	service.InitHttpClient()

	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		hijacker, ok := w.(http.Hijacker)
		require.True(t, ok)
		conn, _, err := hijacker.Hijack()
		require.NoError(t, err)
		_ = conn.Close()
	}))
	defer server.Close()

	requestContext, cancel := context.WithCancel(context.Background())
	defer cancel()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"stream":true}`)).WithContext(requestContext)

	info := &relaycommon.RelayInfo{
		IsStream:          true,
		StartTime:         time.Now(),
		FirstResponseTime: time.Now().Add(-time.Second),
		ChannelMeta:       &relaycommon.ChannelMeta{},
	}
	req, err := http.NewRequestWithContext(upstreamRequestContext(ctx, info), http.MethodPost, server.URL, strings.NewReader(`{"stream":true}`))
	require.NoError(t, err)

	type result struct {
		resp *http.Response
		err  error
	}
	resultCh := make(chan result, 1)
	go func() {
		resp, reqErr := DoRequest(ctx, req, info)
		resultCh <- result{resp: resp, err: reqErr}
	}()

	<-started
	cancel()
	close(release)

	select {
	case res := <-resultCh:
		require.Nil(t, res.resp)
		require.Error(t, res.err)
		var newAPIError *types.NewAPIError
		require.True(t, errors.As(res.err, &newAPIError))
		require.Equal(t, types.ErrorCodeClientClosedRequest, newAPIError.GetErrorCode())
		require.Equal(t, 499, newAPIError.StatusCode)
		require.True(t, types.IsSkipRetryError(newAPIError))
	case <-time.After(3 * time.Second):
		t.Fatal("DoRequest did not return after upstream connection closed")
	}
}

func TestDoRequest_StreamUpstreamRequestNotCanceledByClientAfterStart(t *testing.T) {
	gin.SetMode(gin.TestMode)

	service.InitHttpClient()

	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("data: {\"ok\":true}\n\n"))
	}))
	defer server.Close()

	requestContext, cancel := context.WithCancel(context.Background())
	defer cancel()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"stream":true}`)).WithContext(requestContext)

	info := &relaycommon.RelayInfo{
		IsStream:    true,
		ChannelMeta: &relaycommon.ChannelMeta{},
	}
	req, err := http.NewRequestWithContext(upstreamRequestContext(ctx, info), http.MethodPost, server.URL, strings.NewReader(`{"stream":true}`))
	require.NoError(t, err)

	type result struct {
		resp *http.Response
		err  error
	}
	resultCh := make(chan result, 1)
	go func() {
		resp, reqErr := DoRequest(ctx, req, info)
		resultCh <- result{resp: resp, err: reqErr}
	}()

	<-started
	cancel()
	close(release)

	select {
	case res := <-resultCh:
		require.NoError(t, res.err)
		require.NotNil(t, res.resp)
		_ = res.resp.Body.Close()
	case <-time.After(3 * time.Second):
		t.Fatal("DoRequest did not return after upstream responded")
	}
}
