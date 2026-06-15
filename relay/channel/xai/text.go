package xai

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

func streamResponseXAI2OpenAI(xAIResp *dto.ChatCompletionsStreamResponse, usage *dto.Usage) *dto.ChatCompletionsStreamResponse {
	if xAIResp == nil {
		return nil
	}
	if xAIResp.Usage != nil {
		xAIResp.Usage.CompletionTokens = usage.CompletionTokens
	}
	openAIResp := &dto.ChatCompletionsStreamResponse{
		Id:      xAIResp.Id,
		Object:  xAIResp.Object,
		Created: xAIResp.Created,
		Model:   xAIResp.Model,
		Choices: xAIResp.Choices,
		Usage:   xAIResp.Usage,
	}

	return openAIResp
}

func hasMeaningfulXAIStreamResponse(resp *dto.ChatCompletionsStreamResponse) bool {
	if resp == nil {
		return false
	}
	for _, choice := range resp.Choices {
		if choice.Delta.GetContentString() != "" ||
			choice.Delta.GetReasoningContent() != "" ||
			len(choice.Delta.ToolCalls) > 0 {
			return true
		}
	}
	return false
}

func hasMeaningfulXAITextResponse(resp *ChatCompletionResponse) bool {
	if resp == nil {
		return false
	}
	for _, choice := range resp.Choices {
		if choice.Message.StringContent() != "" ||
			choice.Message.GetReasoningContent() != "" ||
			len(choice.Message.ParseToolCalls()) > 0 {
			return true
		}
	}
	return false
}

func emptyXAIResponseError(message string) *types.NewAPIError {
	return types.NewOpenAIError(
		errors.New(message),
		types.ErrorCodeEmptyResponse,
		http.StatusServiceUnavailable,
	)
}

func xAIStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	usage := &dto.Usage{}
	var responseTextBuilder strings.Builder
	var toolCount int
	var containStreamUsage bool
	var hasMeaningfulOutput bool
	var streamErr *types.NewAPIError
	var pendingResponses []*dto.ChatCompletionsStreamResponse

	sendResponse := func(response *dto.ChatCompletionsStreamResponse, sr *helper.StreamResult) bool {
		if response == nil {
			return true
		}
		if err := helper.ObjectData(c, response); err != nil {
			common.SysLog(err.Error())
			streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
			sr.Stop(streamErr)
			return false
		}
		return true
	}

	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {
		var xAIResp *dto.ChatCompletionsStreamResponse
		if err := common.UnmarshalJsonStr(data, &xAIResp); err != nil {
			common.SysLog("error unmarshalling stream response: " + err.Error())
			streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
			sr.Stop(streamErr)
			return
		}

		// 把 xAI 的usage转换为 OpenAI 的usage
		if xAIResp == nil {
			return
		}
		if xAIResp.Usage != nil {
			containStreamUsage = true
			usage.PromptTokens = xAIResp.Usage.PromptTokens
			usage.TotalTokens = xAIResp.Usage.TotalTokens
			usage.CompletionTokens = usage.TotalTokens - usage.PromptTokens
		}

		openaiResponse := streamResponseXAI2OpenAI(xAIResp, usage)
		if openaiResponse == nil {
			return
		}
		_ = openai.ProcessStreamResponse(*openaiResponse, &responseTextBuilder, &toolCount)

		hasOutputThisChunk := hasMeaningfulXAIStreamResponse(openaiResponse)
		if hasMeaningfulOutput || hasOutputThisChunk {
			if !hasMeaningfulOutput {
				for _, pending := range pendingResponses {
					if !sendResponse(pending, sr) {
						return
					}
				}
				pendingResponses = nil
				hasMeaningfulOutput = true
			}
			_ = sendResponse(openaiResponse, sr)
		} else {
			pendingResponses = append(pendingResponses, openaiResponse)
		}
	})

	if streamErr != nil {
		return nil, streamErr
	}
	if timeoutErr := helper.BuildStreamTimeoutRetryError(info); timeoutErr != nil {
		return nil, timeoutErr
	}

	if !containStreamUsage {
		usage = service.ResponseText2Usage(c, responseTextBuilder.String(), info.UpstreamModelName, info.GetEstimatePromptTokens())
		usage.CompletionTokens += toolCount * 7
	}

	if !hasMeaningfulOutput && usage.CompletionTokens == 0 && responseTextBuilder.Len() == 0 && toolCount == 0 {
		return nil, emptyXAIResponseError("xai stream finished without any content")
	}

	helper.Done(c)
	return usage, nil
}

func xAIHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}
	var xaiResponse ChatCompletionResponse
	err = common.Unmarshal(responseBody, &xaiResponse)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}
	if xaiResponse.Usage != nil {
		xaiResponse.Usage.CompletionTokens = xaiResponse.Usage.TotalTokens - xaiResponse.Usage.PromptTokens
		xaiResponse.Usage.CompletionTokenDetails.TextTokens = xaiResponse.Usage.CompletionTokens - xaiResponse.Usage.CompletionTokenDetails.ReasoningTokens
	}
	completionTokens := 0
	if xaiResponse.Usage != nil {
		completionTokens = xaiResponse.Usage.CompletionTokens
	}
	if !hasMeaningfulXAITextResponse(&xaiResponse) && completionTokens == 0 {
		return nil, emptyXAIResponseError("xai response finished without any content")
	}

	// new body
	encodeJson, err := common.Marshal(xaiResponse)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}

	service.IOCopyBytesGracefully(c, resp, encodeJson)

	return xaiResponse.Usage, nil
}
