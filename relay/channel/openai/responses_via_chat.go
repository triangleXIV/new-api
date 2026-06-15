package openai

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay/channel/openrouter"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

type chatToolCallAccumulator struct {
	ID        string
	Name      string
	Arguments string
}

func localResponsesID(c *gin.Context) string {
	return "resp_" + strings.TrimPrefix(helper.GetResponseID(c), "chatcmpl-")
}

func responsesMessageID(responseID string) string {
	return "msg_" + strings.TrimPrefix(responseID, "resp_")
}

func responsesRawString(value string) json.RawMessage {
	raw, _ := common.Marshal(value)
	return raw
}

func chatToolArgumentsToResponsesRaw(arguments string) json.RawMessage {
	trimmed := strings.TrimSpace(arguments)
	if trimmed == "" {
		return json.RawMessage(`{}`)
	}
	raw := json.RawMessage(trimmed)
	if json.Valid(raw) {
		return raw
	}
	encoded, _ := common.Marshal(arguments)
	return encoded
}

func buildCompatResponsesResponse(id string, createdAt int64, model string, status string, req *dto.OpenAIResponsesRequest, output []dto.ResponsesOutput, usage *dto.Usage) *dto.OpenAIResponsesResponse {
	resp := &dto.OpenAIResponsesResponse{
		ID:                id,
		Object:            "response",
		CreatedAt:         int(createdAt),
		Status:            responsesRawString(status),
		Model:             model,
		Output:            output,
		ParallelToolCalls: true,
		ToolChoice:        responsesRawString("auto"),
		Tools:             []map[string]any{},
		Truncation:        responsesRawString("disabled"),
		Usage:             usage,
	}
	if req == nil {
		return resp
	}
	resp.Instructions = req.Instructions
	resp.Metadata = req.Metadata
	resp.Reasoning = req.Reasoning
	resp.ToolChoice = req.ToolChoice
	resp.User = req.User
	if req.PreviousResponseID != "" {
		resp.PreviousResponseID = responsesRawString(req.PreviousResponseID)
	}
	if req.Temperature != nil {
		resp.Temperature = *req.Temperature
	}
	if req.TopP != nil {
		resp.TopP = *req.TopP
	}
	if req.MaxOutputTokens != nil {
		resp.MaxOutputTokens = int(*req.MaxOutputTokens)
	}
	if len(req.Tools) > 0 {
		_ = common.Unmarshal(req.Tools, &resp.Tools)
	}
	if len(req.Store) > 0 && common.GetJsonType(req.Store) == "boolean" {
		_ = common.Unmarshal(req.Store, &resp.Store)
	}
	return resp
}

func writeResponsesStreamEvent(c *gin.Context, event dto.ResponsesStreamResponse) {
	data, err := common.Marshal(event)
	if err != nil {
		logger.LogError(c, "failed to marshal responses stream event: "+err.Error())
		return
	}
	helper.ResponseChunkData(c, event, string(data))
}

func OaiChatToResponsesHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response, responsesReq *dto.OpenAIResponsesRequest) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	defer service.CloseResponseBodyGracefully(resp)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}

	if info.ChannelType == constant.ChannelTypeOpenRouter && info.ChannelOtherSettings.IsOpenRouterEnterprise() {
		var enterpriseResponse openrouter.OpenRouterEnterpriseResponse
		if err := common.Unmarshal(body, &enterpriseResponse); err != nil {
			return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
		}
		if !enterpriseResponse.Success {
			return nil, types.NewOpenAIError(fmt.Errorf("openrouter response success=false"), types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
		}
		body = enterpriseResponse.Data
	}

	var chatResp dto.OpenAITextResponse
	if err := common.Unmarshal(body, &chatResp); err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	if oaiError := chatResp.GetOpenAIError(); oaiError != nil && oaiError.Type != "" {
		return nil, types.WithOpenAIError(*oaiError, resp.StatusCode)
	}

	responseID := localResponsesID(c)
	responsesResp, usage, err := service.ChatCompletionsResponseToResponsesResponse(&chatResp, responseID, responsesReq)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	if usage == nil || usage.TotalTokens == 0 {
		text := service.ExtractOutputTextFromResponses(responsesResp)
		usage = service.ResponseText2Usage(c, text, info.UpstreamModelName, info.GetEstimatePromptTokens())
		responsesUsage := service.ChatUsageToResponsesUsage(*usage)
		responsesResp.Usage = &responsesUsage
	}

	applyUsagePostProcessing(info, usage, body)
	responsesUsage := service.ChatUsageToResponsesUsage(*usage)
	responsesResp.Usage = &responsesUsage

	responseBody, err := common.Marshal(responsesResp)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeJsonMarshalFailed, http.StatusInternalServerError)
	}
	service.IOCopyBytesGracefully(c, resp, responseBody)
	return usage, nil
}

func OaiChatToResponsesStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response, responsesReq *dto.OpenAIResponsesRequest) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	defer service.CloseResponseBodyGracefully(resp)

	responseID := localResponsesID(c)
	itemID := responsesMessageID(responseID)
	createdAt := time.Now().Unix()
	model := info.UpstreamModelName
	usage := &dto.Usage{}
	var outputText strings.Builder
	var usageText strings.Builder
	var streamErr *types.NewAPIError
	var sentCreated bool
	var sentOutputStart bool
	var finishReason string

	toolCalls := make(map[int]*chatToolCallAccumulator)

	sendCreated := func() {
		if sentCreated {
			return
		}
		event := dto.ResponsesStreamResponse{
			Type: "response.created",
			Response: buildCompatResponsesResponse(
				responseID,
				createdAt,
				model,
				"in_progress",
				responsesReq,
				nil,
				nil,
			),
		}
		writeResponsesStreamEvent(c, event)
		sentCreated = true
	}

	sendOutputStart := func() {
		if sentOutputStart {
			return
		}
		sendCreated()
		item := &dto.ResponsesOutput{
			Type:    "message",
			ID:      itemID,
			Status:  "in_progress",
			Role:    "assistant",
			Content: []dto.ResponsesOutputContent{},
		}
		writeResponsesStreamEvent(c, dto.ResponsesStreamResponse{
			Type: "response.output_item.added",
			Item: item,
		})
		outputIndex := 0
		contentIndex := 0
		writeResponsesStreamEvent(c, dto.ResponsesStreamResponse{
			Type:         "response.content_part.added",
			ItemID:       itemID,
			OutputIndex:  &outputIndex,
			ContentIndex: &contentIndex,
			Part: &dto.ResponsesReasoningSummaryPart{
				Type: "output_text",
				Text: "",
			},
		})
		sentOutputStart = true
	}

	sendTextDelta := func(delta string) {
		if delta == "" {
			return
		}
		sendOutputStart()
		outputText.WriteString(delta)
		usageText.WriteString(delta)
		outputIndex := 0
		contentIndex := 0
		writeResponsesStreamEvent(c, dto.ResponsesStreamResponse{
			Type:         "response.output_text.delta",
			Delta:        delta,
			ItemID:       itemID,
			OutputIndex:  &outputIndex,
			ContentIndex: &contentIndex,
		})
	}

	sendReasoningDelta := func(delta string) {
		if delta == "" {
			return
		}
		sendCreated()
		usageText.WriteString(delta)
		writeResponsesStreamEvent(c, dto.ResponsesStreamResponse{
			Type:  "response.reasoning_summary_text.delta",
			Delta: delta,
		})
	}

	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {
		if currentStreamErr := getStreamPayloadError(data); currentStreamErr != nil {
			streamErr = currentStreamErr
			sr.Stop(currentStreamErr)
			return
		}

		var chunk dto.ChatCompletionsStreamResponse
		if err := common.UnmarshalJsonStr(data, &chunk); err != nil {
			streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
			sr.Error(err)
			return
		}
		if chunk.Created != 0 {
			createdAt = chunk.Created
		}
		if chunk.Model != "" {
			model = chunk.Model
		}
		if service.ValidUsage(chunk.Usage) {
			usage = chunk.Usage
		}

		for _, choice := range chunk.Choices {
			if choice.FinishReason != nil {
				finishReason = *choice.FinishReason
			}
			sendTextDelta(choice.Delta.GetContentString())
			sendReasoningDelta(choice.Delta.GetReasoningContent())

			for _, toolCall := range choice.Delta.ToolCalls {
				index := 0
				if toolCall.Index != nil {
					index = *toolCall.Index
				}
				acc := toolCalls[index]
				if acc == nil {
					acc = &chatToolCallAccumulator{}
					toolCalls[index] = acc
				}
				if strings.TrimSpace(toolCall.ID) != "" {
					acc.ID = strings.TrimSpace(toolCall.ID)
				}
				if strings.TrimSpace(toolCall.Function.Name) != "" {
					acc.Name = strings.TrimSpace(toolCall.Function.Name)
				}
				if toolCall.Function.Arguments != "" {
					acc.Arguments += toolCall.Function.Arguments
					usageText.WriteString(toolCall.Function.Arguments)
				}
			}
		}
	})

	if streamErr != nil {
		return nil, streamErr
	}
	if timeoutErr := helper.BuildStreamTimeoutRetryError(info); timeoutErr != nil {
		return nil, timeoutErr
	}

	if usage.TotalTokens == 0 {
		usage = service.ResponseText2Usage(c, usageText.String(), info.UpstreamModelName, info.GetEstimatePromptTokens())
	}
	if outputText.Len() == 0 && len(toolCalls) == 0 && usage.CompletionTokens == 0 {
		if clientGoneErr := helper.BuildStreamClientGoneSkipRetryError(info); clientGoneErr != nil {
			return nil, clientGoneErr
		}
		return nil, types.NewOpenAIError(
			fmt.Errorf("upstream stream finished without any content"),
			types.ErrorCodeEmptyResponse,
			http.StatusServiceUnavailable,
		)
	}

	output := make([]dto.ResponsesOutput, 0, 1)
	if outputText.Len() > 0 {
		sendOutputStart()
		outputIndex := 0
		contentIndex := 0
		fullText := outputText.String()
		writeResponsesStreamEvent(c, dto.ResponsesStreamResponse{
			Type:         "response.output_text.done",
			Text:         fullText,
			ItemID:       itemID,
			OutputIndex:  &outputIndex,
			ContentIndex: &contentIndex,
		})
		writeResponsesStreamEvent(c, dto.ResponsesStreamResponse{
			Type:         "response.content_part.done",
			ItemID:       itemID,
			OutputIndex:  &outputIndex,
			ContentIndex: &contentIndex,
			Part: &dto.ResponsesReasoningSummaryPart{
				Type: "output_text",
				Text: fullText,
			},
		})
		messageOutput := dto.ResponsesOutput{
			Type:   "message",
			ID:     itemID,
			Status: "completed",
			Role:   "assistant",
			Content: []dto.ResponsesOutputContent{
				{
					Type:        "output_text",
					Text:        fullText,
					Annotations: []interface{}{},
				},
			},
		}
		writeResponsesStreamEvent(c, dto.ResponsesStreamResponse{
			Type: "response.output_item.done",
			Item: &messageOutput,
		})
		output = append(output, messageOutput)
	} else {
		sendCreated()
		for index, acc := range toolCalls {
			if acc == nil || acc.Name == "" {
				continue
			}
			callID := acc.ID
			if callID == "" {
				callID = fmt.Sprintf("call_%d", index)
			}
			item := dto.ResponsesOutput{
				Type:      "function_call",
				ID:        "fc_" + callID,
				Status:    "completed",
				CallId:    callID,
				Name:      acc.Name,
				Arguments: chatToolArgumentsToResponsesRaw(acc.Arguments),
			}
			writeResponsesStreamEvent(c, dto.ResponsesStreamResponse{
				Type: "response.output_item.done",
				Item: &item,
			})
			output = append(output, item)
		}
	}

	if finishReason == constant.FinishReasonContentFilter {
		common.SetContextKey(c, constant.ContextKeyAdminRejectReason, "openai_finish_reason=content_filter")
	}

	applyUsagePostProcessing(info, usage, nil)
	responsesUsage := service.ChatUsageToResponsesUsage(*usage)

	completed := buildCompatResponsesResponse(
		responseID,
		createdAt,
		model,
		"completed",
		responsesReq,
		output,
		&responsesUsage,
	)
	writeResponsesStreamEvent(c, dto.ResponsesStreamResponse{
		Type:     "response.completed",
		Response: completed,
	})
	helper.Done(c)
	return usage, nil
}
