package controller

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestImageRelayAttemptBufferDropsFailedAttemptBody(t *testing.T) {
	gin.SetMode(gin.TestMode)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
	info := &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeImagesGenerations,
		IsStream:  false,
	}

	firstBuffer, firstOriginal := startRelayAttemptResponseBuffer(c, info)
	require.NotNil(t, firstBuffer)
	require.NotNil(t, firstOriginal)

	c.JSON(http.StatusBadGateway, gin.H{"error": "channel A failed"})
	err := finishRelayAttemptResponseBuffer(c, firstOriginal, firstBuffer, types.NewOpenAIError(errors.New("channel A failed"), types.ErrorCodeBadResponse, http.StatusBadGateway))
	require.NotNil(t, err)
	require.Empty(t, recorder.Body.String())

	secondBuffer, secondOriginal := startRelayAttemptResponseBuffer(c, info)
	require.NotNil(t, secondBuffer)
	require.NotNil(t, secondOriginal)

	c.Data(http.StatusOK, "application/json", []byte(`{"data":[{"url":"https://example.com/final.png"}]}`))
	err = finishRelayAttemptResponseBuffer(c, secondOriginal, secondBuffer, nil)
	require.Nil(t, err)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, `{"data":[{"url":"https://example.com/final.png"}]}`, recorder.Body.String())
	require.Equal(t, "application/json", recorder.Header().Get("Content-Type"))
}

func TestNonStreamRelayAttemptBufferConvertsWrittenErrorToRetryableError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeChatCompletions,
		IsStream:  false,
	}

	buffer, original := startRelayAttemptResponseBuffer(c, info)
	require.NotNil(t, buffer)
	require.NotNil(t, original)

	c.JSON(http.StatusBadGateway, gin.H{
		"error": gin.H{
			"message": "upstream returned empty response",
			"type":    "upstream_error",
			"code":    string(types.ErrorCodeEmptyResponse),
		},
	})
	err := finishRelayAttemptResponseBuffer(c, original, buffer, nil)
	require.NotNil(t, err)
	require.Equal(t, types.ErrorCodeEmptyResponse, err.GetErrorCode())
	require.Equal(t, http.StatusBadGateway, err.StatusCode)
	require.Empty(t, recorder.Body.String())
	require.True(t, shouldRetry(c, err, 1))
}

func TestNonStreamRelayAttemptBufferFlushesSuccessfulJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeChatCompletions,
		IsStream:  false,
	}

	buffer, original := startRelayAttemptResponseBuffer(c, info)
	require.NotNil(t, buffer)
	require.NotNil(t, original)

	c.JSON(http.StatusOK, gin.H{
		"id":      "chatcmpl_test",
		"object":  "chat.completion",
		"message": "ok",
	})
	err := finishRelayAttemptResponseBuffer(c, original, buffer, nil)
	require.Nil(t, err)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, `{"id":"chatcmpl_test","object":"chat.completion","message":"ok"}`, recorder.Body.String())
}

func TestShouldRetryEmptyImageResponseError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	err := types.NewOpenAIError(errors.New("image upstream returned no images"), types.ErrorCodeEmptyResponse, http.StatusBadGateway)

	require.True(t, shouldRetry(c, err, 1))
}
