package openai

import (
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"

	"github.com/gin-gonic/gin"
)

const inlineImageRedirectMessage = "生图请于侧边栏文生图分组进行"

func containsInlineBase64ImageChatDelta(data string) bool {
	if !containsInlineBase64Image(data) {
		return false
	}

	var streamResponse dto.ChatCompletionsStreamResponse
	if err := common.Unmarshal(common.StringToByteSlice(data), &streamResponse); err != nil {
		return true
	}

	for _, choice := range streamResponse.Choices {
		if containsInlineBase64Image(choice.Delta.GetContentString()) ||
			containsInlineBase64Image(choice.Delta.GetReasoningContent()) {
			return true
		}
	}
	return false
}

func containsInlineBase64ImageTextResponse(response *dto.OpenAITextResponse) bool {
	if response == nil {
		return false
	}
	for _, choice := range response.Choices {
		if containsInlineBase64Image(choice.Message.StringContent()) ||
			containsInlineBase64Image(choice.Message.GetReasoningContent()) {
			return true
		}
	}
	return false
}

func containsInlineBase64Image(text string) bool {
	text = strings.ToLower(text)
	return strings.Contains(text, "data:image/") && strings.Contains(text, ";base64,")
}

func sendInlineImageRedirectStream(c *gin.Context, info *relaycommon.RelayInfo, data string, model string) {
	now := time.Now().Unix()
	responseId := "chatcmpl-inline-image-blocked"

	var upstream dto.ChatCompletionsStreamResponse
	if err := common.Unmarshal(common.StringToByteSlice(data), &upstream); err == nil {
		if upstream.Id != "" {
			responseId = upstream.Id
		}
		if upstream.Created > 0 {
			now = upstream.Created
		}
		if upstream.Model != "" {
			model = upstream.Model
		}
	}

	msg := inlineImageRedirectMessage
	chunk := dto.ChatCompletionsStreamResponse{
		Id:      responseId,
		Object:  "chat.completion.chunk",
		Created: now,
		Model:   model,
		Choices: []dto.ChatCompletionsStreamResponseChoice{
			{
				Index: 0,
				Delta: dto.ChatCompletionsStreamResponseChoiceDelta{
					Role:    "assistant",
					Content: &msg,
				},
			},
		},
	}
	info.SendResponseCount++
	_ = helper.ObjectData(c, chunk)

	finishReason := "stop"
	chunk.Choices[0].Delta = dto.ChatCompletionsStreamResponseChoiceDelta{}
	chunk.Choices[0].FinishReason = &finishReason
	info.SendResponseCount++
	_ = helper.ObjectData(c, chunk)

	helper.Done(c)
}

func replaceInlineImageTextResponse(response *dto.OpenAITextResponse, model string) {
	if response == nil {
		return
	}
	if response.Model == "" {
		response.Model = model
	}
	for i := range response.Choices {
		response.Choices[i].Message.SetStringContent(inlineImageRedirectMessage)
		response.Choices[i].Message.ReasoningContent = nil
		response.Choices[i].Message.Reasoning = nil
		response.Choices[i].FinishReason = "stop"
	}
	response.Usage = dto.Usage{}
}
