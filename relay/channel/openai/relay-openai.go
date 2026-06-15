package openai

import (
	"context"
	"errors"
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
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

const (
	modelScopeImageBaseURL      = "https://api-inference.modelscope.cn"
	modelScopeImagePollInterval = 2 * time.Second
	modelScopeImagePollTimeout  = 300 * time.Second
)

type modelScopeImageTaskResponse struct {
	TaskID       string   `json:"task_id"`
	TaskStatus   string   `json:"task_status"`
	RequestID    string   `json:"request_id"`
	OutputImages []string `json:"output_images"`
	Errors       any      `json:"errors"`
	Error        any      `json:"error"`
}

type openAIImageEnvelope struct {
	Data   []dto.ImageData    `json:"data"`
	Images []dto.ImageData    `json:"images"`
	Error  *types.OpenAIError `json:"error"`
}

func isModelScopeImageChannel(info *relaycommon.RelayInfo) bool {
	if info == nil || info.ChannelMeta == nil {
		return false
	}
	return strings.HasPrefix(strings.TrimRight(info.ChannelBaseUrl, "/"), modelScopeImageBaseURL)
}

func handleModelScopeImageResponse(c *gin.Context, info *relaycommon.RelayInfo, responseBody []byte) ([]byte, *dto.Usage, *types.NewAPIError, bool) {
	if !isModelScopeImageChannel(info) {
		return nil, nil, nil, false
	}

	var taskResp modelScopeImageTaskResponse
	if err := common.Unmarshal(responseBody, &taskResp); err != nil {
		return nil, nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError), true
	}

	if errMsg := modelScopeImageErrorMessage(taskResp); errMsg != "" {
		return nil, nil, types.NewOpenAIError(errors.New(errMsg), types.ErrorCodeBadResponse, http.StatusBadGateway), true
	}

	if len(taskResp.OutputImages) == 0 && taskResp.TaskID != "" {
		polled, err := pollModelScopeImageTask(c.Request.Context(), info, taskResp.TaskID)
		if err != nil {
			return nil, nil, types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusBadGateway), true
		}
		taskResp = polled
	}

	if len(taskResp.OutputImages) == 0 {
		return nil, nil, types.NewOpenAIError(fmt.Errorf("modelscope image task returned no output images"), types.ErrorCodeEmptyResponse, http.StatusBadGateway), true
	}

	imageResp := dto.ImageResponse{
		Created: time.Now().Unix(),
		Data:    make([]dto.ImageData, 0, len(taskResp.OutputImages)),
	}
	for _, imageURL := range taskResp.OutputImages {
		if strings.TrimSpace(imageURL) == "" {
			continue
		}
		imageResp.Data = append(imageResp.Data, dto.ImageData{Url: imageURL})
	}
	if len(imageResp.Data) == 0 {
		return nil, nil, types.NewOpenAIError(fmt.Errorf("modelscope image task returned empty image urls"), types.ErrorCodeEmptyResponse, http.StatusBadGateway), true
	}

	convertedBody, err := common.Marshal(imageResp)
	if err != nil {
		return nil, nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError), true
	}

	return convertedBody, &dto.Usage{PromptTokens: 1, TotalTokens: 1}, nil, true
}

func isOpenAIImageRelay(info *relaycommon.RelayInfo) bool {
	if info == nil {
		return false
	}
	return info.RelayMode == relayconstant.RelayModeImagesGenerations || info.RelayMode == relayconstant.RelayModeImagesEdits
}

func handleOpenAIImageSuccessResponse(info *relaycommon.RelayInfo, responseBody []byte) ([]byte, *dto.Usage, *types.NewAPIError, bool) {
	if !isOpenAIImageRelay(info) {
		return nil, nil, nil, false
	}

	var imageResp openAIImageEnvelope
	if err := common.Unmarshal(responseBody, &imageResp); err != nil {
		return nil, nil, types.NewOpenAIError(
			fmt.Errorf("image response body is not valid json: %w", err),
			types.ErrorCodeBadResponseBody,
			http.StatusBadGateway,
		), true
	}

	if imageResp.Error != nil {
		message := strings.TrimSpace(imageResp.Error.Message)
		if message == "" {
			message = "unknown upstream image error"
		}
		return nil, nil, types.NewOpenAIError(
			fmt.Errorf("image upstream returned error payload with HTTP 200: %s", message),
			types.ErrorCodeBadResponse,
			http.StatusBadGateway,
		), true
	}

	imageData := imageResp.Data
	if len(imageData) == 0 && len(imageResp.Images) > 0 {
		imageData = imageResp.Images
	}
	if len(imageData) == 0 {
		return nil, nil, types.NewOpenAIError(
			fmt.Errorf("image upstream returned no images with HTTP 200"),
			types.ErrorCodeEmptyResponse,
			http.StatusBadGateway,
		), true
	}

	hasImage := false
	for _, item := range imageData {
		if strings.TrimSpace(item.Url) != "" || strings.TrimSpace(item.B64Json) != "" {
			hasImage = true
			break
		}
	}
	if !hasImage {
		return nil, nil, types.NewOpenAIError(
			fmt.Errorf("image upstream returned image entries without url or b64_json with HTTP 200"),
			types.ErrorCodeEmptyResponse,
			http.StatusBadGateway,
		), true
	}
	return nil, nil, nil, false
}

func pollModelScopeImageTask(parentCtx context.Context, info *relaycommon.RelayInfo, taskID string) (modelScopeImageTaskResponse, error) {
	ctx, cancel := context.WithTimeout(parentCtx, modelScopeImagePollTimeout)
	defer cancel()

	baseURL := strings.TrimRight(info.ChannelBaseUrl, "/")
	taskURL := fmt.Sprintf("%s/v1/tasks/%s", baseURL, taskID)

	ticker := time.NewTicker(modelScopeImagePollInterval)
	defer ticker.Stop()

	var lastResp modelScopeImageTaskResponse
	for {
		select {
		case <-ctx.Done():
			if lastResp.TaskStatus != "" {
				return lastResp, fmt.Errorf("modelscope image task %s timed out with status %s", taskID, lastResp.TaskStatus)
			}
			return lastResp, fmt.Errorf("modelscope image task %s timed out", taskID)
		default:
		}

		resp, err := fetchModelScopeImageTask(ctx, info, taskURL)
		if err != nil {
			return lastResp, err
		}
		lastResp = resp

		if errMsg := modelScopeImageErrorMessage(resp); errMsg != "" {
			return lastResp, errors.New(errMsg)
		}

		status := strings.ToUpper(strings.TrimSpace(resp.TaskStatus))
		if len(resp.OutputImages) > 0 || status == "SUCCEED" || status == "SUCCESS" {
			return resp, nil
		}
		if status == "FAILED" || status == "FAILURE" || status == "CANCELED" || status == "CANCELLED" {
			return resp, fmt.Errorf("modelscope image task %s failed with status %s", taskID, resp.TaskStatus)
		}

		select {
		case <-ctx.Done():
			return lastResp, fmt.Errorf("modelscope image task %s timed out with status %s", taskID, resp.TaskStatus)
		case <-ticker.C:
		}
	}
}

func fetchModelScopeImageTask(ctx context.Context, info *relaycommon.RelayInfo, taskURL string) (modelScopeImageTaskResponse, error) {
	var taskResp modelScopeImageTaskResponse

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, taskURL, nil)
	if err != nil {
		return taskResp, err
	}
	req.Header.Set("Authorization", "Bearer "+info.ApiKey)
	req.Header.Set("X-ModelScope-Task-Type", "image_generation")

	client := service.GetHttpClient()
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return taskResp, err
	}
	defer service.CloseResponseBodyGracefully(resp)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return taskResp, err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return taskResp, fmt.Errorf("modelscope task fetch failed: status_code=%d, body=%s", resp.StatusCode, string(body))
	}
	if err := common.Unmarshal(body, &taskResp); err != nil {
		return taskResp, err
	}
	return taskResp, nil
}

func modelScopeImageErrorMessage(resp modelScopeImageTaskResponse) string {
	if msg := modelScopeRawErrorMessage(resp.Errors); msg != "" {
		return msg
	}
	return modelScopeRawErrorMessage(resp.Error)
}

func modelScopeRawErrorMessage(raw any) string {
	if raw == nil {
		return ""
	}

	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v)
	case map[string]any:
		if msg, ok := v["message"].(string); ok && strings.TrimSpace(msg) != "" {
			return strings.TrimSpace(msg)
		}
		if msg, ok := v["error"].(string); ok && strings.TrimSpace(msg) != "" {
			return strings.TrimSpace(msg)
		}
	}
	return strings.TrimSpace(fmt.Sprintf("%v", raw))
}

func getStreamPayloadError(data string) *types.NewAPIError {
	if strings.TrimSpace(data) == "" {
		return nil
	}

	var simpleResponse dto.SimpleResponse
	if err := common.UnmarshalJsonStr(data, &simpleResponse); err != nil {
		return nil
	}

	if oaiError := simpleResponse.GetOpenAIError(); oaiError != nil && oaiError.Type != "" {
		return types.WithOpenAIError(*oaiError, http.StatusInternalServerError)
	}

	return nil
}

func sendStreamData(c *gin.Context, info *relaycommon.RelayInfo, data string, forceFormat bool, thinkToContent bool) error {
	if data == "" {
		return nil
	}

	if !forceFormat && !thinkToContent {
		return helper.StringData(c, data)
	}

	var lastStreamResponse dto.ChatCompletionsStreamResponse
	if err := common.UnmarshalJsonStr(data, &lastStreamResponse); err != nil {
		return err
	}

	if !thinkToContent {
		return helper.ObjectData(c, lastStreamResponse)
	}

	hasThinkingContent := false
	hasContent := false
	var thinkingContent strings.Builder
	for _, choice := range lastStreamResponse.Choices {
		if len(choice.Delta.GetReasoningContent()) > 0 {
			hasThinkingContent = true
			thinkingContent.WriteString(choice.Delta.GetReasoningContent())
		}
		if len(choice.Delta.GetContentString()) > 0 {
			hasContent = true
		}
	}

	// Handle think to content conversion
	if info.ThinkingContentInfo.IsFirstThinkingContent {
		if hasThinkingContent {
			response := lastStreamResponse.Copy()
			for i := range response.Choices {
				// send `think` tag with thinking content
				response.Choices[i].Delta.SetContentString("<think>\n" + thinkingContent.String())
				response.Choices[i].Delta.ReasoningContent = nil
				response.Choices[i].Delta.Reasoning = nil
			}
			info.ThinkingContentInfo.IsFirstThinkingContent = false
			info.ThinkingContentInfo.HasSentThinkingContent = true
			return helper.ObjectData(c, response)
		}
	}

	if lastStreamResponse.Choices == nil || len(lastStreamResponse.Choices) == 0 {
		return helper.ObjectData(c, lastStreamResponse)
	}

	// Process each choice
	for i, choice := range lastStreamResponse.Choices {
		// Handle transition from thinking to content
		// only send `</think>` tag when previous thinking content has been sent
		if hasContent && !info.ThinkingContentInfo.SendLastThinkingContent && info.ThinkingContentInfo.HasSentThinkingContent {
			response := lastStreamResponse.Copy()
			for j := range response.Choices {
				response.Choices[j].Delta.SetContentString("\n</think>\n")
				response.Choices[j].Delta.ReasoningContent = nil
				response.Choices[j].Delta.Reasoning = nil
			}
			info.ThinkingContentInfo.SendLastThinkingContent = true
			helper.ObjectData(c, response)
		}

		// Convert reasoning content to regular content if any
		if len(choice.Delta.GetReasoningContent()) > 0 {
			lastStreamResponse.Choices[i].Delta.SetContentString(choice.Delta.GetReasoningContent())
			lastStreamResponse.Choices[i].Delta.ReasoningContent = nil
			lastStreamResponse.Choices[i].Delta.Reasoning = nil
		} else if !hasThinkingContent && !hasContent {
			// flush thinking content
			lastStreamResponse.Choices[i].Delta.ReasoningContent = nil
			lastStreamResponse.Choices[i].Delta.Reasoning = nil
		}
	}

	return helper.ObjectData(c, lastStreamResponse)
}

func OaiStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		logger.LogError(c, "invalid response or response body")
		return nil, types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}

	defer service.CloseResponseBodyGracefully(resp)

	model := info.UpstreamModelName
	var responseId string
	var createAt int64 = 0
	var systemFingerprint string
	var containStreamUsage bool
	var responseTextBuilder strings.Builder
	var toolCount int
	var usage = &dto.Usage{}
	var lastStreamData string
	var pendingStreamData []string
	var secondLastStreamData string // Previous stream data, used to extract audio model usage.
	var hasMeaningfulOutput bool
	var streamErr *types.NewAPIError
	var blockedInlineImage bool
	var blockedInlineImageUsage *dto.Usage

	isAudioModel := strings.Contains(strings.ToLower(model), "audio")

	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {
		if currentStreamErr := getStreamPayloadError(data); currentStreamErr != nil {
			streamErr = currentStreamErr
			sr.Stop(currentStreamErr)
			return
		}

		if containsInlineBase64ImageChatDelta(data) {
			blockedInlineImage = true
			sendInlineImageRedirectStream(c, info, data, model)
			blockedInlineImageUsage = service.ResponseText2Usage(c, inlineImageRedirectMessage, info.UpstreamModelName, info.GetEstimatePromptTokens())
			sr.Done()
			return
		}

		if lastStreamData != "" {
			lastChunkHasOutput := hasMeaningfulOpenAIStreamChunk(info.RelayMode, lastStreamData)
			if hasMeaningfulOutput || lastChunkHasOutput {
				if !hasMeaningfulOutput {
					for _, pendingData := range pendingStreamData {
						if err := HandleStreamFormat(c, info, pendingData, info.ChannelSetting.ForceFormat, info.ChannelSetting.ThinkingToContent); err != nil {
							common.SysLog("error handling stream format: " + err.Error())
							sr.Error(err)
							return
						}
					}
					pendingStreamData = nil
					hasMeaningfulOutput = true
				}
				if err := HandleStreamFormat(c, info, lastStreamData, info.ChannelSetting.ForceFormat, info.ChannelSetting.ThinkingToContent); err != nil {
					common.SysLog("error handling stream format: " + err.Error())
					sr.Error(err)
				}
			} else {
				pendingStreamData = append(pendingStreamData, lastStreamData)
			}
		}
		if len(data) > 0 {
			// 闁诲酣娼х紞濠囨偂閼哥绱ｉ柟瀵镐迹娓氣偓瀹曞湱鈧絽澧庣粈澶娗庨崶銊х畵闁宦板姂瀹曟劙骞掗幘瀛橆啀缂備焦顨忛崗娑氳姳閳哄倻鈻旈柣姘辩剻ream data
			if isAudioModel && lastStreamData != "" {
				secondLastStreamData = lastStreamData
			}

			lastStreamData = data
			if err := processTokenData(info.RelayMode, data, &responseTextBuilder, &toolCount); err != nil {
				logger.LogError(c, "error processing stream token data: "+err.Error())
				sr.Error(err)
			}
		}
	})

	if streamErr != nil {
		return nil, streamErr
	}

	if blockedInlineImage {
		return blockedInlineImageUsage, nil
	}

	if timeoutErr := helper.BuildStreamTimeoutRetryError(info); timeoutErr != nil {
		return nil, timeoutErr
	}

	if isAudioModel && secondLastStreamData != "" {
		var streamResp struct {
			Usage *dto.Usage `json:"usage"`
		}
		err := common.Unmarshal([]byte(secondLastStreamData), &streamResp)
		if err == nil && streamResp.Usage != nil && service.ValidUsage(streamResp.Usage) {
			usage = streamResp.Usage
			containStreamUsage = true

			if common.DebugEnabled {
				logger.LogDebug(c, "Audio model usage extracted from second last SSE: PromptTokens=%d, CompletionTokens=%d, TotalTokens=%d, InputTokens=%d, OutputTokens=%d",
					usage.PromptTokens, usage.CompletionTokens, usage.TotalTokens,
					usage.InputTokens, usage.OutputTokens)
			}
		}
	}

	shouldSendLastResp := true
	if err := handleLastResponse(lastStreamData, &responseId, &createAt, &systemFingerprint, &model, &usage,
		&containStreamUsage, info, &shouldSendLastResp); err != nil {
		if strings.TrimSpace(lastStreamData) == "" {
			logger.LogInfo(c, "upstream stream finished without content before final chunk")
		} else {
			logger.LogError(c, fmt.Sprintf("error handling last response: %s, lastStreamData: [%s]", err.Error(), lastStreamData))
		}
	}

	if !containStreamUsage {
		usage = service.ResponseText2Usage(c, responseTextBuilder.String(), info.UpstreamModelName, info.GetEstimatePromptTokens())
		usage.CompletionTokens += toolCount * 7
	}

	lastChunkHasOutput := hasMeaningfulOpenAIStreamChunk(info.RelayMode, lastStreamData)
	if !hasMeaningfulOutput && !lastChunkHasOutput && usage.CompletionTokens == 0 && responseTextBuilder.Len() == 0 && toolCount == 0 {
		if clientGoneErr := helper.BuildStreamClientGoneSkipRetryError(info); clientGoneErr != nil {
			return nil, clientGoneErr
		}
		return nil, types.NewOpenAIError(
			fmt.Errorf("upstream stream finished without any content"),
			types.ErrorCodeEmptyResponse,
			http.StatusServiceUnavailable,
		)
	}

	if !hasMeaningfulOutput && lastChunkHasOutput {
		for _, pendingData := range pendingStreamData {
			if err := HandleStreamFormat(c, info, pendingData, info.ChannelSetting.ForceFormat, info.ChannelSetting.ThinkingToContent); err != nil {
				logger.LogError(c, "error handling buffered stream format: "+err.Error())
				break
			}
		}
		hasMeaningfulOutput = true
	}

	if info.RelayFormat == types.RelayFormatOpenAI && shouldSendLastResp {
		_ = sendStreamData(c, info, lastStreamData, info.ChannelSetting.ForceFormat, info.ChannelSetting.ThinkingToContent)
	}

	applyUsagePostProcessing(info, usage, common.StringToByteSlice(lastStreamData))

	HandleFinalResponse(c, info, lastStreamData, responseId, createAt, model, systemFingerprint, usage, containStreamUsage)

	return usage, nil
}

func OpenaiHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	var simpleResponse dto.OpenAITextResponse
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}
	logger.LogDebug(c, "upstream response body: %s", responseBody)
	// Unmarshal to simpleResponse
	if info.ChannelType == constant.ChannelTypeOpenRouter && info.ChannelOtherSettings.IsOpenRouterEnterprise() {
		// 闁诲繐绻戠换鍡涙儊椤栨粍鍠嗛柨婵嗘閳ь剝濮ょ粙?openrouter enterprise
		var enterpriseResponse openrouter.OpenRouterEnterpriseResponse
		err = common.Unmarshal(responseBody, &enterpriseResponse)
		if err != nil {
			return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
		}
		if enterpriseResponse.Success {
			responseBody = enterpriseResponse.Data
		} else {
			logger.LogError(c, fmt.Sprintf("openrouter enterprise response success=false, data: %s", enterpriseResponse.Data))
			return nil, types.NewOpenAIError(fmt.Errorf("openrouter response success=false"), types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
		}
	}

	err = common.Unmarshal(responseBody, &simpleResponse)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	if oaiError := simpleResponse.GetOpenAIError(); oaiError != nil && oaiError.Type != "" {
		return nil, types.WithOpenAIError(*oaiError, resp.StatusCode)
	}

	for _, choice := range simpleResponse.Choices {
		if choice.FinishReason == constant.FinishReasonContentFilter {
			common.SetContextKey(c, constant.ContextKeyAdminRejectReason, "openai_finish_reason=content_filter")
			break
		}
	}

	forceFormat := false
	if info.ChannelSetting.ForceFormat {
		forceFormat = true
	}

	if containsInlineBase64ImageTextResponse(&simpleResponse) {
		replaceInlineImageTextResponse(&simpleResponse, info.UpstreamModelName)
		simpleResponse.Usage = *service.ResponseText2Usage(c, inlineImageRedirectMessage, info.UpstreamModelName, info.GetEstimatePromptTokens())
		responseBody, err = common.Marshal(simpleResponse)
		if err != nil {
			return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
		}
		service.IOCopyBytesGracefully(c, resp, responseBody)
		return &simpleResponse.Usage, nil
	}

	usageModified := false
	if simpleResponse.Usage.PromptTokens == 0 {
		completionTokens := simpleResponse.Usage.CompletionTokens
		if completionTokens == 0 {
			for _, choice := range simpleResponse.Choices {
				ctkm := service.CountTextToken(choice.Message.StringContent()+choice.Message.GetReasoningContent(), info.UpstreamModelName)
				completionTokens += ctkm
			}
		}
		simpleResponse.Usage = dto.Usage{
			PromptTokens:     info.GetEstimatePromptTokens(),
			CompletionTokens: completionTokens,
			TotalTokens:      info.GetEstimatePromptTokens() + completionTokens,
		}
		usageModified = true
	}

	applyUsagePostProcessing(info, &simpleResponse.Usage, responseBody)

	switch info.RelayFormat {
	case types.RelayFormatOpenAI:
		if usageModified {
			var bodyMap map[string]interface{}
			err = common.Unmarshal(responseBody, &bodyMap)
			if err != nil {
				return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
			}
			bodyMap["usage"] = simpleResponse.Usage
			responseBody, _ = common.Marshal(bodyMap)
		}
		if forceFormat {
			responseBody, err = common.Marshal(simpleResponse)
			if err != nil {
				return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
			}
		} else {
			break
		}
	case types.RelayFormatClaude:
		claudeResp := service.ResponseOpenAI2Claude(&simpleResponse, info)
		claudeRespStr, err := common.Marshal(claudeResp)
		if err != nil {
			return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
		}
		responseBody = claudeRespStr
	case types.RelayFormatGemini:
		geminiResp := service.ResponseOpenAI2Gemini(&simpleResponse, info)
		geminiRespStr, err := common.Marshal(geminiResp)
		if err != nil {
			return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
		}
		responseBody = geminiRespStr
	}

	service.IOCopyBytesGracefully(c, resp, responseBody)

	return &simpleResponse.Usage, nil
}
func streamTTSResponse(c *gin.Context, resp *http.Response) {
	c.Writer.WriteHeaderNow()

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		logger.LogWarn(c, "streaming not supported")
		_, err := io.Copy(c.Writer, resp.Body)
		if err != nil {
			logger.LogWarn(c, err.Error())
		}
		return
	}

	buffer := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buffer)
		//logger.LogInfo(c, fmt.Sprintf("streamTTSResponse read %d bytes", n))
		if n > 0 {
			if _, writeErr := c.Writer.Write(buffer[:n]); writeErr != nil {
				logger.LogError(c, writeErr.Error())
				break
			}
			flusher.Flush()
		}
		if err != nil {
			if err != io.EOF {
				logger.LogError(c, err.Error())
			}
			break
		}
	}
}
