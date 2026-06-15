package helper

import (
	"errors"
	"fmt"
	"net/http"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
)

func BuildStreamTimeoutRetryError(info *relaycommon.RelayInfo) *types.NewAPIError {
	if info == nil || info.StreamStatus == nil {
		return nil
	}
	if info.StreamStatus.EndReason != relaycommon.StreamEndReasonTimeout {
		return nil
	}
	if info.HasSendResponse() {
		return nil
	}
	timeout := info.GetFirstResponseTimeout()
	if timeout <= 0 {
		return nil
	}

	message := fmt.Sprintf("upstream first response timeout after %s", timeout)
	if info.StreamStatus.EndError != nil && info.StreamStatus.EndError.Error() != "" {
		message = info.StreamStatus.EndError.Error()
	}
	return types.NewOpenAIError(
		errors.New(message),
		types.ErrorCodeChannelResponseTimeExceeded,
		http.StatusServiceUnavailable,
	)
}

func BuildStreamClientGoneSkipRetryError(info *relaycommon.RelayInfo) *types.NewAPIError {
	if info == nil || info.StreamStatus == nil {
		return nil
	}
	if info.StreamStatus.EndReason != relaycommon.StreamEndReasonClientGone {
		return nil
	}

	message := "client closed request before upstream stream returned data"
	if info.StreamStatus.EndError != nil && info.StreamStatus.EndError.Error() != "" {
		message = info.StreamStatus.EndError.Error()
	}
	return types.NewOpenAIError(
		errors.New(message),
		types.ErrorCodeClientClosedRequest,
		499,
		types.ErrOptionWithSkipRetry(),
	)
}
