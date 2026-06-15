package openaicompat

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
)

func rawJSONString(value string) json.RawMessage {
	raw, _ := common.Marshal(value)
	return raw
}

func rawMessageFromAny(value any) json.RawMessage {
	switch v := value.(type) {
	case nil:
		return nil
	case json.RawMessage:
		return append(json.RawMessage(nil), v...)
	case []byte:
		return append(json.RawMessage(nil), v...)
	default:
		raw, _ := common.Marshal(v)
		return raw
	}
}

func rawValueToString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	if common.GetJsonType(raw) == "string" {
		var s string
		if err := common.Unmarshal(raw, &s); err == nil {
			return s
		}
	}
	return strings.TrimSpace(string(raw))
}

func responseValueToString(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.RawMessage:
		return rawValueToString(v)
	default:
		raw, err := common.Marshal(v)
		if err != nil {
			return fmt.Sprintf("%v", v)
		}
		return rawValueToString(raw)
	}
}

func responsesPartImageURL(part map[string]any) any {
	imageURL := part["image_url"]
	if imageURL == nil {
		imageURL = part["file_id"]
	}
	if detail := strings.TrimSpace(common.Interface2String(part["detail"])); detail != "" {
		if url := common.Interface2String(imageURL); url != "" {
			return map[string]any{
				"url":    url,
				"detail": detail,
			}
		}
	}
	return imageURL
}

func responsesPartFile(part map[string]any) any {
	if file := part["file"]; file != nil {
		return file
	}
	file := make(map[string]any)
	for _, key := range []string{"file_id", "file_data", "filename", "file_name"} {
		if value, ok := part[key]; ok {
			file[key] = value
		}
	}
	if len(file) == 0 {
		return nil
	}
	return file
}

func responsesContentToChatContent(role string, content any) any {
	switch v := content.(type) {
	case nil:
		return ""
	case string:
		return v
	case []any:
		parts := make([]dto.MediaContent, 0, len(v))
		textOnly := true
		var textBuilder strings.Builder
		for _, itemAny := range v {
			part, ok := itemAny.(map[string]any)
			if !ok {
				continue
			}
			partType := strings.TrimSpace(common.Interface2String(part["type"]))
			switch partType {
			case "input_text", "output_text", "text":
				text := common.Interface2String(part["text"])
				parts = append(parts, dto.MediaContent{
					Type: dto.ContentTypeText,
					Text: text,
				})
				textBuilder.WriteString(text)
			case "input_image", "image_url":
				textOnly = false
				parts = append(parts, dto.MediaContent{
					Type:     dto.ContentTypeImageURL,
					ImageUrl: responsesPartImageURL(part),
				})
			case "input_audio":
				textOnly = false
				inputAudio := part["input_audio"]
				if inputAudio == nil {
					inputAudio = map[string]any{
						"data":   part["data"],
						"format": part["format"],
					}
				}
				parts = append(parts, dto.MediaContent{
					Type:       dto.ContentTypeInputAudio,
					InputAudio: inputAudio,
				})
			case "input_file", "file":
				textOnly = false
				parts = append(parts, dto.MediaContent{
					Type: dto.ContentTypeFile,
					File: responsesPartFile(part),
				})
			case "input_video", "video_url":
				textOnly = false
				videoURL := part["video_url"]
				if videoURL == nil {
					videoURL = part["url"]
				}
				parts = append(parts, dto.MediaContent{
					Type:     dto.ContentTypeVideoUrl,
					VideoUrl: videoURL,
				})
			}
		}
		if len(parts) == 0 {
			return ""
		}
		if textOnly {
			return textBuilder.String()
		}
		return parts
	default:
		return responseValueToString(v)
	}
}

func responsesFunctionArgumentsString(value any) string {
	raw := rawMessageFromAny(value)
	if len(raw) == 0 {
		return "{}"
	}
	if common.GetJsonType(raw) == "string" {
		var s string
		if err := common.Unmarshal(raw, &s); err == nil {
			if strings.TrimSpace(s) == "" {
				return "{}"
			}
			return s
		}
	}
	return strings.TrimSpace(string(raw))
}

func responsesFunctionCallToMessage(item map[string]any) dto.Message {
	callID := strings.TrimSpace(common.Interface2String(item["call_id"]))
	if callID == "" {
		callID = strings.TrimSpace(common.Interface2String(item["id"]))
	}
	if callID == "" {
		callID = "call_0"
	}
	toolCall := dto.ToolCallRequest{
		ID:   callID,
		Type: "function",
		Function: dto.FunctionRequest{
			Name:      strings.TrimSpace(common.Interface2String(item["name"])),
			Arguments: responsesFunctionArgumentsString(item["arguments"]),
		},
	}
	msg := dto.Message{
		Role:    "assistant",
		Content: nil,
	}
	msg.SetToolCalls([]dto.ToolCallRequest{toolCall})
	return msg
}

func responsesFunctionCallOutputToMessage(item map[string]any) dto.Message {
	return dto.Message{
		Role:       "tool",
		Content:    responseValueToString(item["output"]),
		ToolCallId: strings.TrimSpace(common.Interface2String(item["call_id"])),
	}
}

func responsesInputItemToMessages(item map[string]any) []dto.Message {
	itemType := strings.TrimSpace(common.Interface2String(item["type"]))
	switch itemType {
	case "function_call":
		return []dto.Message{responsesFunctionCallToMessage(item)}
	case "function_call_output":
		return []dto.Message{responsesFunctionCallOutputToMessage(item)}
	case "input_text", "input_image", "input_audio", "input_file", "input_video", "image_url", "file", "video_url":
		return []dto.Message{{
			Role:    "user",
			Content: responsesContentToChatContent("user", []any{item}),
		}}
	}

	role := strings.TrimSpace(common.Interface2String(item["role"]))
	if role == "" {
		if itemType == "message" || item["content"] != nil {
			role = "user"
		}
	}
	if role == "" {
		return nil
	}

	return []dto.Message{
		{
			Role:    role,
			Content: responsesContentToChatContent(role, item["content"]),
		},
	}
}

func responsesInputToChatMessages(input json.RawMessage) ([]dto.Message, error) {
	if len(input) == 0 || common.GetJsonType(input) == "null" {
		return nil, nil
	}

	switch common.GetJsonType(input) {
	case "string":
		return []dto.Message{{
			Role:    "user",
			Content: rawValueToString(input),
		}}, nil
	case "array":
		var items []any
		if err := common.Unmarshal(input, &items); err != nil {
			return nil, err
		}
		messages := make([]dto.Message, 0, len(items))
		for _, itemAny := range items {
			item, ok := itemAny.(map[string]any)
			if !ok {
				if text := responseValueToString(itemAny); strings.TrimSpace(text) != "" {
					messages = append(messages, dto.Message{Role: "user", Content: text})
				}
				continue
			}
			messages = append(messages, responsesInputItemToMessages(item)...)
		}
		return messages, nil
	case "object":
		var item map[string]any
		if err := common.Unmarshal(input, &item); err != nil {
			return nil, err
		}
		return responsesInputItemToMessages(item), nil
	default:
		return []dto.Message{{
			Role:    "user",
			Content: strings.TrimSpace(string(input)),
		}}, nil
	}
}

func convertResponsesToolsToChatTools(raw json.RawMessage) []dto.ToolCallRequest {
	if len(raw) == 0 {
		return nil
	}
	var tools []map[string]any
	if err := common.Unmarshal(raw, &tools); err != nil {
		return nil
	}

	chatTools := make([]dto.ToolCallRequest, 0, len(tools))
	for _, tool := range tools {
		toolType := strings.TrimSpace(common.Interface2String(tool["type"]))
		if toolType != "function" {
			continue
		}

		function := tool
		if fn, ok := tool["function"].(map[string]any); ok {
			function = fn
		}
		name := strings.TrimSpace(common.Interface2String(function["name"]))
		if name == "" {
			continue
		}
		chatTools = append(chatTools, dto.ToolCallRequest{
			Type: "function",
			Function: dto.FunctionRequest{
				Name:        name,
				Description: common.Interface2String(function["description"]),
				Parameters:  function["parameters"],
			},
		})
	}
	return chatTools
}

func convertResponsesToolChoiceToChat(raw json.RawMessage) any {
	if len(raw) == 0 || common.GetJsonType(raw) == "null" {
		return nil
	}
	if common.GetJsonType(raw) == "string" {
		return rawValueToString(raw)
	}
	var choice map[string]any
	if err := common.Unmarshal(raw, &choice); err != nil {
		return nil
	}
	if strings.TrimSpace(common.Interface2String(choice["type"])) != "function" {
		return choice
	}
	name := strings.TrimSpace(common.Interface2String(choice["name"]))
	if name == "" {
		if fn, ok := choice["function"].(map[string]any); ok {
			name = strings.TrimSpace(common.Interface2String(fn["name"]))
		}
	}
	if name == "" {
		return choice
	}
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name": name,
		},
	}
}

func convertResponsesTextToChatResponseFormat(raw json.RawMessage) *dto.ResponseFormat {
	if len(raw) == 0 {
		return nil
	}
	var text map[string]any
	if err := common.Unmarshal(raw, &text); err != nil {
		return nil
	}
	format, ok := text["format"].(map[string]any)
	if !ok {
		return nil
	}
	formatType := strings.TrimSpace(common.Interface2String(format["type"]))
	if formatType == "" {
		return nil
	}
	out := &dto.ResponseFormat{Type: formatType}
	if formatType == "json_schema" {
		schema := make(map[string]any, len(format))
		for key, value := range format {
			if key == "type" {
				continue
			}
			schema[key] = value
		}
		if len(schema) > 0 {
			out.JsonSchema, _ = common.Marshal(schema)
		}
	}
	return out
}

func rawStringField(raw json.RawMessage) string {
	if len(raw) == 0 || common.GetJsonType(raw) == "null" {
		return ""
	}
	return rawValueToString(raw)
}

func rawBoolPtr(raw json.RawMessage) *bool {
	if len(raw) == 0 || common.GetJsonType(raw) == "null" {
		return nil
	}
	var value bool
	if err := common.Unmarshal(raw, &value); err != nil {
		return nil
	}
	return &value
}

// ResponsesRequestToChatCompletionsRequest converts a downstream Responses API
// request to an OpenAI-compatible Chat Completions request for chat-only
// upstreams.
func ResponsesRequestToChatCompletionsRequest(req *dto.OpenAIResponsesRequest) (*dto.GeneralOpenAIRequest, error) {
	if req == nil {
		return nil, errors.New("request is nil")
	}
	if strings.TrimSpace(req.Model) == "" {
		return nil, errors.New("model is required")
	}

	messages, err := responsesInputToChatMessages(req.Input)
	if err != nil {
		return nil, err
	}

	if instructions := rawStringField(req.Instructions); strings.TrimSpace(instructions) != "" {
		messages = append([]dto.Message{{
			Role:    "system",
			Content: instructions,
		}}, messages...)
	}

	if len(messages) == 0 {
		messages = []dto.Message{{
			Role:    "user",
			Content: "",
		}}
	}

	chatReq := &dto.GeneralOpenAIRequest{
		Model:                req.Model,
		Messages:             messages,
		Stream:               req.Stream,
		StreamOptions:        nil,
		MaxTokens:            req.MaxOutputTokens,
		Temperature:          req.Temperature,
		TopP:                 req.TopP,
		TopLogProbs:          req.TopLogProbs,
		Tools:                convertResponsesToolsToChatTools(req.Tools),
		ToolChoice:           convertResponsesToolChoiceToChat(req.ToolChoice),
		ResponseFormat:       convertResponsesTextToChatResponseFormat(req.Text),
		User:                 req.User,
		Store:                req.Store,
		PromptCacheKey:       rawStringField(req.PromptCacheKey),
		PromptCacheRetention: req.PromptCacheRetention,
		Metadata:             req.Metadata,
		EnableThinking:       req.EnableThinking,
	}
	if req.StreamOptions != nil {
		chatReq.StreamOptions = &dto.StreamOptions{
			IncludeUsage: req.StreamOptions.IncludeUsage,
		}
	}
	if req.ParallelToolCalls != nil {
		chatReq.ParallelTooCalls = rawBoolPtr(req.ParallelToolCalls)
	}
	if req.ServiceTier != "" {
		chatReq.ServiceTier = rawJSONString(req.ServiceTier)
	}
	if req.Reasoning != nil && req.Reasoning.Effort != "" {
		chatReq.ReasoningEffort = req.Reasoning.Effort
	}
	return chatReq, nil
}

func chatCreatedAt(created any) int {
	switch v := created.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case json.Number:
		i, _ := strconv.ParseInt(v.String(), 10, 64)
		return int(i)
	case string:
		i, _ := strconv.ParseInt(v, 10, 64)
		return int(i)
	}
	return int(time.Now().Unix())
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

func ChatUsageToResponsesUsage(usage dto.Usage) dto.Usage {
	if usage.PromptTokens == 0 && usage.InputTokens != 0 {
		usage.PromptTokens = usage.InputTokens
	}
	if usage.CompletionTokens == 0 && usage.OutputTokens != 0 {
		usage.CompletionTokens = usage.OutputTokens
	}
	if usage.InputTokens == 0 && usage.PromptTokens != 0 {
		usage.InputTokens = usage.PromptTokens
	}
	if usage.OutputTokens == 0 && usage.CompletionTokens != 0 {
		usage.OutputTokens = usage.CompletionTokens
	}
	if usage.TotalTokens == 0 {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}
	if usage.InputTokensDetails == nil {
		details := usage.PromptTokensDetails
		usage.InputTokensDetails = &details
	}
	return usage
}

// ChatCompletionsResponseToResponsesResponse converts a Chat Completions
// upstream response back to a downstream Responses API response.
func ChatCompletionsResponseToResponsesResponse(chatResp *dto.OpenAITextResponse, id string, req *dto.OpenAIResponsesRequest) (*dto.OpenAIResponsesResponse, *dto.Usage, error) {
	if chatResp == nil {
		return nil, nil, errors.New("response is nil")
	}
	if id == "" {
		id = strings.TrimSpace(chatResp.Id)
	}
	if id == "" {
		id = "resp_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	}

	model := strings.TrimSpace(chatResp.Model)
	if model == "" && req != nil {
		model = req.Model
	}

	usage := ChatUsageToResponsesUsage(chatResp.Usage)
	output := make([]dto.ResponsesOutput, 0, 1)

	if len(chatResp.Choices) > 0 {
		choice := chatResp.Choices[0]
		toolCalls := choice.Message.ParseToolCalls()
		if len(toolCalls) > 0 && strings.TrimSpace(choice.Message.StringContent()) == "" {
			for i, toolCall := range toolCalls {
				callID := strings.TrimSpace(toolCall.ID)
				if callID == "" {
					callID = fmt.Sprintf("call_%d", i)
				}
				output = append(output, dto.ResponsesOutput{
					Type:      "function_call",
					ID:        "fc_" + callID,
					Status:    "completed",
					CallId:    callID,
					Name:      toolCall.Function.Name,
					Arguments: chatToolArgumentsToResponsesRaw(toolCall.Function.Arguments),
				})
			}
		} else {
			text := choice.Message.StringContent()
			if text == "" {
				text = choice.Message.GetReasoningContent()
			}
			output = append(output, dto.ResponsesOutput{
				Type:   "message",
				ID:     "msg_" + strings.TrimPrefix(id, "resp_"),
				Status: "completed",
				Role:   "assistant",
				Content: []dto.ResponsesOutputContent{
					{
						Type:        "output_text",
						Text:        text,
						Annotations: []interface{}{},
					},
				},
			})
		}
	}

	out := &dto.OpenAIResponsesResponse{
		ID:                 id,
		Object:             "response",
		CreatedAt:          chatCreatedAt(chatResp.Created),
		Status:             rawJSONString("completed"),
		Model:              model,
		Output:             output,
		ParallelToolCalls:  true,
		PreviousResponseID: nil,
		ToolChoice:         rawJSONString("auto"),
		Tools:              []map[string]any{},
		Truncation:         rawJSONString("disabled"),
		Usage:              &usage,
	}
	if req != nil {
		out.Instructions = req.Instructions
		out.Metadata = req.Metadata
		out.Reasoning = req.Reasoning
		out.ToolChoice = req.ToolChoice
		out.User = req.User
		if req.PreviousResponseID != "" {
			out.PreviousResponseID = rawJSONString(req.PreviousResponseID)
		}
		if req.Temperature != nil {
			out.Temperature = *req.Temperature
		}
		if req.TopP != nil {
			out.TopP = *req.TopP
		}
		if req.MaxOutputTokens != nil {
			out.MaxOutputTokens = int(*req.MaxOutputTokens)
		}
		if len(req.Tools) > 0 {
			_ = common.Unmarshal(req.Tools, &out.Tools)
		}
		if len(req.Store) > 0 && common.GetJsonType(req.Store) == "boolean" {
			_ = common.Unmarshal(req.Store, &out.Store)
		}
	}

	return out, &usage, nil
}

func ResponsesResponseToChatCompletionsResponse(resp *dto.OpenAIResponsesResponse, id string) (*dto.OpenAITextResponse, *dto.Usage, error) {
	if resp == nil {
		return nil, nil, errors.New("response is nil")
	}

	text := ExtractOutputTextFromResponses(resp)

	usage := &dto.Usage{}
	if resp.Usage != nil {
		if resp.Usage.InputTokens != 0 {
			usage.PromptTokens = resp.Usage.InputTokens
			usage.InputTokens = resp.Usage.InputTokens
		}
		if resp.Usage.OutputTokens != 0 {
			usage.CompletionTokens = resp.Usage.OutputTokens
			usage.OutputTokens = resp.Usage.OutputTokens
		}
		if resp.Usage.TotalTokens != 0 {
			usage.TotalTokens = resp.Usage.TotalTokens
		} else {
			usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
		}
		if resp.Usage.InputTokensDetails != nil {
			usage.PromptTokensDetails.CachedTokens = resp.Usage.InputTokensDetails.CachedTokens
			usage.PromptTokensDetails.ImageTokens = resp.Usage.InputTokensDetails.ImageTokens
			usage.PromptTokensDetails.AudioTokens = resp.Usage.InputTokensDetails.AudioTokens
		}
		if resp.Usage.CompletionTokenDetails.ReasoningTokens != 0 {
			usage.CompletionTokenDetails.ReasoningTokens = resp.Usage.CompletionTokenDetails.ReasoningTokens
		}
	}

	created := resp.CreatedAt

	var toolCalls []dto.ToolCallResponse
	if text == "" && len(resp.Output) > 0 {
		for _, out := range resp.Output {
			if out.Type != "function_call" {
				continue
			}
			name := strings.TrimSpace(out.Name)
			if name == "" {
				continue
			}
			callId := strings.TrimSpace(out.CallId)
			if callId == "" {
				callId = strings.TrimSpace(out.ID)
			}
			toolCalls = append(toolCalls, dto.ToolCallResponse{
				ID:   callId,
				Type: "function",
				Function: dto.FunctionResponse{
					Name:      name,
					Arguments: out.ArgumentsString(),
				},
			})
		}
	}

	finishReason := "stop"
	if len(toolCalls) > 0 {
		finishReason = "tool_calls"
	}

	msg := dto.Message{
		Role:    "assistant",
		Content: text,
	}
	if len(toolCalls) > 0 {
		msg.SetToolCalls(toolCalls)
		msg.Content = ""
	}

	out := &dto.OpenAITextResponse{
		Id:      id,
		Object:  "chat.completion",
		Created: created,
		Model:   resp.Model,
		Choices: []dto.OpenAITextResponseChoice{
			{
				Index:        0,
				Message:      msg,
				FinishReason: finishReason,
			},
		},
		Usage: *usage,
	}

	return out, usage, nil
}

func ExtractOutputTextFromResponses(resp *dto.OpenAIResponsesResponse) string {
	if resp == nil || len(resp.Output) == 0 {
		return ""
	}

	var sb strings.Builder

	// Prefer assistant message outputs.
	for _, out := range resp.Output {
		if out.Type != "message" {
			continue
		}
		if out.Role != "" && out.Role != "assistant" {
			continue
		}
		for _, c := range out.Content {
			if c.Type == "output_text" && c.Text != "" {
				sb.WriteString(c.Text)
			}
		}
	}
	if sb.Len() > 0 {
		return sb.String()
	}
	for _, out := range resp.Output {
		for _, c := range out.Content {
			if c.Text != "" {
				sb.WriteString(c.Text)
			}
		}
	}
	return sb.String()
}
