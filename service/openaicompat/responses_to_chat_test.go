package openaicompat

import (
	"encoding/json"
	"testing"

	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/require"
)

func TestResponsesRequestToChatCompletionsRequestConvertsInputAndInstructions(t *testing.T) {
	stream := true
	req := &dto.OpenAIResponsesRequest{
		Model:        "minimax/minimax-m2.7",
		Instructions: json.RawMessage(`"You are concise."`),
		Input: json.RawMessage(`[
			{"role":"user","content":[{"type":"input_text","text":"hello"}]},
			{"type":"input_text","text":"direct item"}
		]`),
		Stream: &stream,
	}

	chatReq, err := ResponsesRequestToChatCompletionsRequest(req)
	require.NoError(t, err)
	require.Equal(t, "minimax/minimax-m2.7", chatReq.Model)
	require.True(t, *chatReq.Stream)
	require.Len(t, chatReq.Messages, 3)
	require.Equal(t, "system", chatReq.Messages[0].Role)
	require.Equal(t, "You are concise.", chatReq.Messages[0].Content)
	require.Equal(t, "user", chatReq.Messages[1].Role)
	require.Equal(t, "hello", chatReq.Messages[1].Content)
	require.Equal(t, "direct item", chatReq.Messages[2].Content)
}

func TestChatCompletionsResponseToResponsesResponseConvertsTextAndUsage(t *testing.T) {
	chatResp := &dto.OpenAITextResponse{
		Id:      "chatcmpl-test",
		Object:  "chat.completion",
		Created: float64(123),
		Model:   "minimax/minimax-m2.7",
		Choices: []dto.OpenAITextResponseChoice{
			{
				Index: 0,
				Message: dto.Message{
					Role:    "assistant",
					Content: "pong",
				},
				FinishReason: "stop",
			},
		},
		Usage: dto.Usage{
			PromptTokens:     2,
			CompletionTokens: 3,
			TotalTokens:      5,
		},
	}

	resp, usage, err := ChatCompletionsResponseToResponsesResponse(chatResp, "resp_test", &dto.OpenAIResponsesRequest{Model: "minimax/minimax-m2.7"})
	require.NoError(t, err)
	require.Equal(t, "resp_test", resp.ID)
	require.Equal(t, "response", resp.Object)
	require.Equal(t, "minimax/minimax-m2.7", resp.Model)
	require.Len(t, resp.Output, 1)
	require.Equal(t, "message", resp.Output[0].Type)
	require.Equal(t, "output_text", resp.Output[0].Content[0].Type)
	require.Equal(t, "pong", resp.Output[0].Content[0].Text)
	require.Equal(t, 2, usage.InputTokens)
	require.Equal(t, 3, usage.OutputTokens)
	require.Equal(t, 5, usage.TotalTokens)
}
