package relay

import (
	"errors"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/require"
)

func TestShouldFallbackChatCompletionsToResponsesForGenericEmptyStream(t *testing.T) {
	err := types.NewOpenAIError(errors.New("upstream stream finished without any content"), types.ErrorCodeEmptyResponse, http.StatusServiceUnavailable)
	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeChatCompletions,
		OriginModelName: "future-response-only-model",
	}

	require.True(t, shouldFallbackChatCompletionsToResponses(info, &dto.GeneralOpenAIRequest{}, err, false))
}

func TestShouldFallbackChatCompletionsToResponsesGuards(t *testing.T) {
	err := types.NewOpenAIError(errors.New("upstream stream finished without any content"), types.ErrorCodeEmptyResponse, http.StatusServiceUnavailable)

	require.False(t, shouldFallbackChatCompletionsToResponses(
		&relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeChatCompletions, SendResponseCount: 1},
		&dto.GeneralOpenAIRequest{},
		err,
		false,
	))
	require.False(t, shouldFallbackChatCompletionsToResponses(
		&relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeChatCompletions},
		&dto.GeneralOpenAIRequest{},
		err,
		true,
	))
	require.False(t, shouldFallbackChatCompletionsToResponses(
		&relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeResponses},
		&dto.GeneralOpenAIRequest{},
		err,
		false,
	))
	require.False(t, shouldFallbackChatCompletionsToResponses(
		&relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeChatCompletions},
		&dto.GeneralOpenAIRequest{},
		types.NewOpenAIError(errors.New("bad upstream response"), types.ErrorCodeBadResponse, http.StatusInternalServerError),
		false,
	))
}
