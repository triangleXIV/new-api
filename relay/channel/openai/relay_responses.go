package openai

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

func isRetryableEmptyResponsesStream(hasMeaningfulOutput bool, usage *dto.Usage) bool {
	if hasMeaningfulOutput {
		return false
	}
	return usage == nil || usage.CompletionTokens == 0
}

func emptyResponsesStreamError(message string) *types.NewAPIError {
	return types.NewOpenAIError(
		errors.New(message),
		types.ErrorCodeEmptyResponse,
		http.StatusServiceUnavailable,
	)
}

func hasMeaningfulResponsesStreamEvent(streamResponse dto.ResponsesStreamResponse) bool {
	if streamResponse.Delta != "" {
		return true
	}
	if streamResponse.Item != nil {
		if streamResponse.Item.Type == dto.ResponsesOutputTypeImageGenerationCall {
			return true
		}
		if streamResponse.Item.Type == "function_call" {
			return true
		}
		if len(streamResponse.Item.Content) > 0 {
			for _, content := range streamResponse.Item.Content {
				if content.Text != "" {
					return true
				}
			}
		}
	}
	if streamResponse.Response != nil {
		if streamResponse.Response.HasImageGenerationCall() {
			return true
		}
		for _, output := range streamResponse.Response.Output {
			if output.Type == dto.ResponsesOutputTypeImageGenerationCall {
				return true
			}
			if output.Type == "function_call" {
				return true
			}
			for _, content := range output.Content {
				if content.Text != "" {
					return true
				}
			}
		}
	}
	return false
}

func OaiResponsesHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	// read response body
	var responsesResponse dto.OpenAIResponsesResponse
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}
	err = common.Unmarshal(responseBody, &responsesResponse)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	if oaiError := responsesResponse.GetOpenAIError(); oaiError != nil && oaiError.Type != "" {
		return nil, types.WithOpenAIError(*oaiError, resp.StatusCode)
	}

	if responsesResponse.HasImageGenerationCall() {
		c.Set("image_generation_call", true)
		c.Set("image_generation_call_quality", responsesResponse.GetQuality())
		c.Set("image_generation_call_size", responsesResponse.GetSize())
	}

	// Write through the original response body.
	service.IOCopyBytesGracefully(c, resp, responseBody)

	// compute usage
	usage := dto.Usage{}
	if responsesResponse.Usage != nil {
		usage.PromptTokens = responsesResponse.Usage.InputTokens
		usage.CompletionTokens = responsesResponse.Usage.OutputTokens
		usage.TotalTokens = responsesResponse.Usage.TotalTokens
		if responsesResponse.Usage.InputTokensDetails != nil {
			usage.PromptTokensDetails.CachedTokens = responsesResponse.Usage.InputTokensDetails.CachedTokens
		}
	}
	if info == nil || info.ResponsesUsageInfo == nil || info.ResponsesUsageInfo.BuiltInTools == nil {
		return &usage, nil
	}
	// Record built-in tool usage.
	for _, tool := range responsesResponse.Tools {
		buildToolinfo, ok := info.ResponsesUsageInfo.BuiltInTools[common.Interface2String(tool["type"])]
		if !ok || buildToolinfo == nil {
			logger.LogError(c, fmt.Sprintf("BuiltInTools not found for tool type: %v", tool["type"]))
			continue
		}
		buildToolinfo.CallCount++
	}
	return &usage, nil
}

func OaiResponsesStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		logger.LogError(c, "invalid response or response body")
		return nil, types.NewError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse)
	}

	defer service.CloseResponseBodyGracefully(resp)

	var usage = &dto.Usage{}
	var responseTextBuilder strings.Builder
	var pendingEvents []struct {
		streamResponse dto.ResponsesStreamResponse
		data           string
	}
	var hasMeaningfulOutput bool

	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {

		// Parse the current SSE event and defer forwarding until meaningful output appears.
		var streamResponse dto.ResponsesStreamResponse
		if err := common.UnmarshalJsonStr(data, &streamResponse); err != nil {
			logger.LogError(c, "failed to unmarshal stream response: "+err.Error())
			sr.Error(err)
			return
		}
		hasOutputThisEvent := hasMeaningfulResponsesStreamEvent(streamResponse)
		if hasOutputThisEvent {
			if !hasMeaningfulOutput {
				for _, pending := range pendingEvents {
					sendResponsesStreamData(c, pending.streamResponse, pending.data)
				}
				pendingEvents = nil
				hasMeaningfulOutput = true
			}
			sendResponsesStreamData(c, streamResponse, data)
		} else if !hasMeaningfulOutput {
			pendingEvents = append(pendingEvents, struct {
				streamResponse dto.ResponsesStreamResponse
				data           string
			}{
				streamResponse: streamResponse,
				data:           data,
			})
		} else {
			sendResponsesStreamData(c, streamResponse, data)
		}
		switch streamResponse.Type {
		case "response.completed":
			if streamResponse.Response != nil {
				if streamResponse.Response.Usage != nil {
					if streamResponse.Response.Usage.InputTokens != 0 {
						usage.PromptTokens = streamResponse.Response.Usage.InputTokens
					}
					if streamResponse.Response.Usage.OutputTokens != 0 {
						usage.CompletionTokens = streamResponse.Response.Usage.OutputTokens
					}
					if streamResponse.Response.Usage.TotalTokens != 0 {
						usage.TotalTokens = streamResponse.Response.Usage.TotalTokens
					}
					if streamResponse.Response.Usage.InputTokensDetails != nil {
						usage.PromptTokensDetails.CachedTokens = streamResponse.Response.Usage.InputTokensDetails.CachedTokens
					}
				}
				if streamResponse.Response.HasImageGenerationCall() {
					c.Set("image_generation_call", true)
					c.Set("image_generation_call_quality", streamResponse.Response.GetQuality())
					c.Set("image_generation_call_size", streamResponse.Response.GetSize())
				}
			}
		case "response.output_text.delta":
			// Accumulate streamed output text for fallback usage estimation.
			responseTextBuilder.WriteString(streamResponse.Delta)
		case dto.ResponsesOutputTypeItemDone:
			// Count built-in tool calls from completed output items.
			if streamResponse.Item != nil {
				switch streamResponse.Item.Type {
				case dto.BuildInCallWebSearchCall:
					if info != nil && info.ResponsesUsageInfo != nil && info.ResponsesUsageInfo.BuiltInTools != nil {
						if webSearchTool, exists := info.ResponsesUsageInfo.BuiltInTools[dto.BuildInToolWebSearchPreview]; exists && webSearchTool != nil {
							webSearchTool.CallCount++
						}
					}
				}
			}
		}
	})

	if timeoutErr := helper.BuildStreamTimeoutRetryError(info); timeoutErr != nil {
		return nil, timeoutErr
	}

	if usage.CompletionTokens == 0 {
		// Estimate completion tokens when upstream usage is missing.
		tempStr := responseTextBuilder.String()
		if len(tempStr) > 0 {
			// Count text tokens from accumulated deltas.
			completionTokens := service.CountTextToken(tempStr, info.UpstreamModelName)
			usage.CompletionTokens = completionTokens
		}
	}

	if usage.PromptTokens == 0 && usage.CompletionTokens != 0 {
		usage.PromptTokens = info.GetEstimatePromptTokens()
	}

	usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens

	if isRetryableEmptyResponsesStream(hasMeaningfulOutput, usage) {
		if clientGoneErr := helper.BuildStreamClientGoneSkipRetryError(info); clientGoneErr != nil {
			return nil, clientGoneErr
		}
		return nil, emptyResponsesStreamError("responses stream finished without usage or meaningful output")
	}
	if !hasMeaningfulOutput {
		for _, pending := range pendingEvents {
			sendResponsesStreamData(c, pending.streamResponse, pending.data)
		}
	}

	return usage, nil
}
