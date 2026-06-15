package relay

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"

	appconstant "github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type failingResponsesChatAdaptor struct{}

var _ channel.Adaptor = (*failingResponsesChatAdaptor)(nil)

func (a *failingResponsesChatAdaptor) Init(*relaycommon.RelayInfo) {}

func (a *failingResponsesChatAdaptor) GetRequestURL(*relaycommon.RelayInfo) (string, error) {
	return "", nil
}

func (a *failingResponsesChatAdaptor) SetupRequestHeader(*gin.Context, *http.Header, *relaycommon.RelayInfo) error {
	return nil
}

func (a *failingResponsesChatAdaptor) ConvertOpenAIRequest(*gin.Context, *relaycommon.RelayInfo, *dto.GeneralOpenAIRequest) (any, error) {
	return nil, errors.New("chat conversion failed")
}

func (a *failingResponsesChatAdaptor) ConvertRerankRequest(*gin.Context, int, dto.RerankRequest) (any, error) {
	return nil, nil
}

func (a *failingResponsesChatAdaptor) ConvertEmbeddingRequest(*gin.Context, *relaycommon.RelayInfo, dto.EmbeddingRequest) (any, error) {
	return nil, nil
}

func (a *failingResponsesChatAdaptor) ConvertAudioRequest(*gin.Context, *relaycommon.RelayInfo, dto.AudioRequest) (io.Reader, error) {
	return nil, nil
}

func (a *failingResponsesChatAdaptor) ConvertImageRequest(*gin.Context, *relaycommon.RelayInfo, dto.ImageRequest) (any, error) {
	return nil, nil
}

func (a *failingResponsesChatAdaptor) ConvertOpenAIResponsesRequest(*gin.Context, *relaycommon.RelayInfo, dto.OpenAIResponsesRequest) (any, error) {
	return nil, nil
}

func (a *failingResponsesChatAdaptor) DoRequest(*gin.Context, *relaycommon.RelayInfo, io.Reader) (any, error) {
	return nil, nil
}

func (a *failingResponsesChatAdaptor) DoResponse(*gin.Context, *http.Response, *relaycommon.RelayInfo) (any, *types.NewAPIError) {
	return nil, nil
}

func (a *failingResponsesChatAdaptor) GetModelList() []string {
	return nil
}

func (a *failingResponsesChatAdaptor) GetChannelName() string {
	return "test"
}

func (a *failingResponsesChatAdaptor) ConvertClaudeRequest(*gin.Context, *relaycommon.RelayInfo, *dto.ClaudeRequest) (any, error) {
	return nil, nil
}

func (a *failingResponsesChatAdaptor) ConvertGeminiRequest(*gin.Context, *relaycommon.RelayInfo, *dto.GeminiChatRequest) (any, error) {
	return nil, nil
}

func TestResponsesToChatFallbackAllowedForChatCompatibleChannel(t *testing.T) {
	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeResponses,
		OriginModelName: "minimax/minimax-m2.7",
		ChannelMeta:     &relaycommon.ChannelMeta{ApiType: appconstant.APITypeMiniMax, UpstreamModelName: "minimax/minimax-m2.7"},
	}

	require.True(t, responsesToChatFallbackAllowed(info))
}

func TestResponsesToChatFallbackAllowedGuards(t *testing.T) {
	require.False(t, responsesToChatFallbackAllowed(&relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeResponsesCompact,
		OriginModelName: "minimax/minimax-m2.7",
		ChannelMeta:     &relaycommon.ChannelMeta{ApiType: appconstant.APITypeMiniMax, UpstreamModelName: "minimax/minimax-m2.7"},
	}))
	require.False(t, responsesToChatFallbackAllowed(&relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeResponses,
		OriginModelName: "o3-pro",
		ChannelMeta:     &relaycommon.ChannelMeta{ApiType: appconstant.APITypeOpenAI, UpstreamModelName: "o3-pro"},
	}))
	require.False(t, responsesToChatFallbackAllowed(&relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeResponses,
		OriginModelName: "claude-sonnet-4",
		ChannelMeta:     &relaycommon.ChannelMeta{ApiType: appconstant.APITypeAnthropic, UpstreamModelName: "claude-sonnet-4"},
	}))
}

func TestShouldFallbackResponsesHTTPErrorForUnsupportedEndpoint(t *testing.T) {
	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeResponses,
		OriginModelName: "minimax/minimax-m2.7",
		ChannelMeta:     &relaycommon.ChannelMeta{ApiType: appconstant.APITypeMiniMax, UpstreamModelName: "minimax/minimax-m2.7"},
	}

	require.True(t, shouldFallbackResponsesHTTPError(info, types.NewOpenAIError(
		errors.New("404 page not found"),
		types.ErrorCodeBadResponseStatusCode,
		http.StatusNotFound,
	)))
	require.True(t, shouldFallbackResponsesHTTPError(info, types.NewOpenAIError(
		errors.New("unsupported endpoint /v1/responses"),
		types.ErrorCodeInvalidRequest,
		http.StatusBadRequest,
	)))
	require.False(t, shouldFallbackResponsesHTTPError(info, types.NewOpenAIError(
		errors.New("insufficient quota"),
		types.ErrorCodeInvalidRequest,
		http.StatusBadRequest,
	)))
}

func TestResponsesViaChatCompletionsRestoresRelayInfoOnFallbackFailure(t *testing.T) {
	stream := true
	request := &dto.OpenAIResponsesRequest{
		Model:         "minimax/minimax-m2.7",
		Input:         json.RawMessage(`"ping"`),
		Stream:        &stream,
		StreamOptions: &dto.StreamOptions{IncludeUsage: true},
	}
	info := &relaycommon.RelayInfo{
		RelayMode:               relayconstant.RelayModeResponses,
		OriginModelName:         "minimax/minimax-m2.7",
		RequestURLPath:          "/v1/responses",
		Request:                 request,
		RetryIndex:              2,
		RequestConversionChain:  []types.RelayFormat{types.RelayFormatOpenAIResponses},
		FinalRequestRelayFormat: types.RelayFormatOpenAIResponses,
		ChannelMeta: &relaycommon.ChannelMeta{
			ApiType:           appconstant.APITypeMiniMax,
			UpstreamModelName: "minimax/minimax-m2.7",
		},
	}

	_, err := responsesViaChatCompletions(nil, info, &failingResponsesChatAdaptor{}, request)

	require.NotNil(t, err)
	require.Equal(t, relayconstant.RelayModeResponses, info.RelayMode)
	require.Equal(t, "/v1/responses", info.RequestURLPath)
	require.Same(t, request, info.Request)
	require.False(t, info.IsStream)
	require.False(t, info.ShouldIncludeUsage)
	require.Equal(t, 2, info.RetryIndex)
	require.Equal(t, []types.RelayFormat{types.RelayFormatOpenAIResponses}, info.RequestConversionChain)
	require.Equal(t, types.RelayFormat(types.RelayFormatOpenAIResponses), info.FinalRequestRelayFormat)
}
