package openaicompat

import (
	"encoding/json"
	"testing"

	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/require"
)

func TestChatCompletionsRequestToResponsesRequestPreservesPromptCacheFields(t *testing.T) {
	req := &dto.GeneralOpenAIRequest{
		Model:                "gpt-5.4-mini",
		PromptCacheKey:       "chat-session-123",
		PromptCacheRetention: json.RawMessage(`{"scope":"ephemeral"}`),
		Messages: []dto.Message{
			{
				Role:    "user",
				Content: "hello",
			},
		},
	}

	resp, err := ChatCompletionsRequestToResponsesRequest(req)
	require.NoError(t, err)
	require.JSONEq(t, `"chat-session-123"`, string(resp.PromptCacheKey))
	require.JSONEq(t, `{"scope":"ephemeral"}`, string(resp.PromptCacheRetention))
}
