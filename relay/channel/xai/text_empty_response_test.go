package xai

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

func TestXAIStreamHandlerReturnsRetryErrorOnEmptyStream(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = oldTimeout
	})

	body := strings.NewReader(
		"data: {\"id\":\"chatcmpl-empty\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"grok\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\"},\"finish_reason\":null}]}\n\n" +
			"data: {\"id\":\"chatcmpl-empty\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"grok\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":0,\"total_tokens\":10}}\n\n" +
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
		ChannelMeta:       &relaycommon.ChannelMeta{UpstreamModelName: "grok"},
	}

	usage, err := xAIStreamHandler(ctx, info, resp)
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
