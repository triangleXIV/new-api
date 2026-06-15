package relay

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	appconstant "github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay/channel"
	openaichannel "github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/samber/lo"

	"github.com/gin-gonic/gin"
)

func responsesToChatFallbackAllowed(info *relaycommon.RelayInfo) bool {
	if info == nil || info.RelayMode != relayconstant.RelayModeResponses {
		return false
	}
	if info.ChannelMeta == nil {
		return false
	}
	if model_setting.GetGlobalSettings().PassThroughRequestEnabled {
		return false
	}
	if info.ChannelSetting.PassThroughBodyEnabled {
		return false
	}
	if common.IsOpenAIResponseOnlyModel(info.OriginModelName) || common.IsOpenAIResponseOnlyModel(info.UpstreamModelName) {
		return false
	}

	switch info.ApiType {
	case appconstant.APITypeOpenAI,
		appconstant.APITypeOpenRouter,
		appconstant.APITypePerplexity,
		appconstant.APITypeSiliconFlow,
		appconstant.APITypeDeepSeek,
		appconstant.APITypeMoonshot,
		appconstant.APITypeMistral,
		appconstant.APITypeVolcEngine,
		appconstant.APITypeXai,
		appconstant.APITypeSubmodel,
		appconstant.APITypeMiniMax,
		appconstant.APITypeOllama:
		return true
	default:
		return false
	}
}

func shouldFallbackResponsesHTTPError(info *relaycommon.RelayInfo, err *types.NewAPIError) bool {
	if !responsesToChatFallbackAllowed(info) || err == nil {
		return false
	}
	switch err.StatusCode {
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return true
	}
	if err.StatusCode != http.StatusBadRequest && err.StatusCode != http.StatusUnprocessableEntity {
		return false
	}

	msg := strings.ToLower(err.Error())
	if !strings.Contains(msg, "response") && !strings.Contains(msg, "/v1/responses") && !strings.Contains(msg, "endpoint") {
		return false
	}
	for _, marker := range []string{
		"not support",
		"unsupported",
		"not found",
		"no route",
		"unknown url",
		"unknown endpoint",
		"invalid endpoint",
		"invalid path",
	} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

func postResponsesQuota(c *gin.Context, info *relaycommon.RelayInfo, usage *dto.Usage) {
	if usage == nil {
		usage = &dto.Usage{}
	}
	if strings.HasPrefix(info.OriginModelName, "gpt-4o-audio") {
		service.PostAudioConsumeQuota(c, info, usage, "")
		return
	}
	service.PostTextConsumeQuota(c, info, usage, nil)
}

func prepareResponsesFallbackChatRequest(info *relaycommon.RelayInfo, chatReq *dto.GeneralOpenAIRequest) {
	if info == nil || chatReq == nil {
		return
	}

	stream := lo.FromPtrOr(chatReq.Stream, false)
	includeUsage := true
	if chatReq.StreamOptions != nil {
		includeUsage = chatReq.StreamOptions.IncludeUsage
	}
	info.ShouldIncludeUsage = includeUsage

	if !stream || !info.SupportStreamOptions {
		chatReq.StreamOptions = nil
		return
	}
	if appconstant.ForceStreamOption && chatReq.StreamOptions == nil {
		chatReq.StreamOptions = &dto.StreamOptions{IncludeUsage: true}
	}
}

func responsesViaChatCompletions(c *gin.Context, info *relaycommon.RelayInfo, adaptor channel.Adaptor, request *dto.OpenAIResponsesRequest) (retUsage *dto.Usage, retErr *types.NewAPIError) {
	if !responsesToChatFallbackAllowed(info) {
		apiType := 0
		if info != nil {
			apiType = info.ApiType
		}
		return nil, types.NewErrorWithStatusCode(
			fmt.Errorf("responses to chat compatibility is not available for api type %d", apiType),
			types.ErrorCodeConvertRequestFailed,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}

	chatReq, err := service.ResponsesRequestToChatCompletionsRequest(request)
	if err != nil {
		return nil, types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	savedRelayMode := info.RelayMode
	savedRequestURLPath := info.RequestURLPath
	savedRequest := info.Request
	savedIsStream := info.IsStream
	savedShouldIncludeUsage := info.ShouldIncludeUsage
	savedConversionChain := append([]types.RelayFormat(nil), info.RequestConversionChain...)
	savedFinalRequestRelayFormat := info.FinalRequestRelayFormat

	prepareResponsesFallbackChatRequest(info, chatReq)
	applySystemPromptIfNeeded(c, info, chatReq)

	defer func() {
		info.RelayMode = savedRelayMode
		info.RequestURLPath = savedRequestURLPath
		info.Request = savedRequest
		if retErr != nil {
			info.IsStream = savedIsStream
			info.ShouldIncludeUsage = savedShouldIncludeUsage
			info.RequestConversionChain = savedConversionChain
			info.FinalRequestRelayFormat = savedFinalRequestRelayFormat
		}
	}()

	info.RelayMode = relayconstant.RelayModeChatCompletions
	info.RequestURLPath = "/v1/chat/completions"
	info.Request = chatReq
	info.AppendRequestConversion(types.RelayFormatOpenAI)

	convertedRequest, err := adaptor.ConvertOpenAIRequest(c, info, chatReq)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}
	relaycommon.AppendRequestConversionFromRequest(info, convertedRequest)

	jsonData, err := common.Marshal(convertedRequest)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeJsonMarshalFailed, types.ErrOptionWithSkipRetry())
	}

	jsonData, err = relaycommon.RemoveDisabledFields(jsonData, info.ChannelOtherSettings, info.ChannelSetting.PassThroughBodyEnabled)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}

	if len(info.ParamOverride) > 0 {
		jsonData, err = relaycommon.ApplyParamOverrideWithRelayInfo(jsonData, info)
		if err != nil {
			return nil, newAPIErrorFromParamOverride(err)
		}
	}

	logger.LogDebug(c, fmt.Sprintf("responses compatibility chat request body: %s", string(jsonData)))

	var requestBody io.Reader = bytes.NewBuffer(jsonData)
	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
	}
	if resp == nil {
		return nil, types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}

	httpResp := resp.(*http.Response)
	info.IsStream = info.IsStream || strings.HasPrefix(httpResp.Header.Get("Content-Type"), "text/event-stream")
	relaycommon.ApplyResponseTraceHeaders(c, info)

	statusCodeMappingStr := c.GetString("status_code_mapping")
	if httpResp.StatusCode != http.StatusOK {
		newAPIError := service.RelayErrorHandler(c.Request.Context(), httpResp, false)
		service.ResetStatusCode(newAPIError, statusCodeMappingStr)
		return nil, newAPIError
	}

	if info.IsStream {
		usage, newAPIError := openaichannel.OaiChatToResponsesStreamHandler(c, info, httpResp, request)
		if newAPIError != nil {
			service.ResetStatusCode(newAPIError, statusCodeMappingStr)
			return nil, newAPIError
		}
		return usage, nil
	}

	usage, newAPIError := openaichannel.OaiChatToResponsesHandler(c, info, httpResp, request)
	if newAPIError != nil {
		service.ResetStatusCode(newAPIError, statusCodeMappingStr)
		return nil, newAPIError
	}
	return usage, nil
}
