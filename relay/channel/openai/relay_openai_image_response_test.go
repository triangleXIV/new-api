package openai

import (
	"net/http"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
)

func TestHandleOpenAIImageSuccessResponseErrorEnvelope(t *testing.T) {
	info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeImagesGenerations}
	body := []byte(`{"error":{"message":"Invalid API key","type":"invalid_request_error","code":"401"}}`)

	convertedBody, usage, newAPIError, handled := handleOpenAIImageSuccessResponse(info, body)

	if !handled {
		t.Fatalf("expected handled=true")
	}
	if convertedBody != nil {
		t.Fatalf("expected no converted body, got %q", string(convertedBody))
	}
	if usage != nil {
		t.Fatalf("expected no usage, got %#v", usage)
	}
	if newAPIError == nil {
		t.Fatalf("expected retryable error")
	}
	if newAPIError.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want %d", newAPIError.StatusCode, http.StatusBadGateway)
	}
}

func TestHandleOpenAIImageSuccessResponsePassesStandardDataThrough(t *testing.T) {
	info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeImagesGenerations}
	body := []byte(`{"data":[{"url":"https://example.com/a.png"}]}`)

	convertedBody, usage, newAPIError, handled := handleOpenAIImageSuccessResponse(info, body)

	if handled {
		t.Fatalf("expected handled=false")
	}
	if convertedBody != nil || usage != nil || newAPIError != nil {
		t.Fatalf("expected passthrough, got body=%q usage=%#v err=%v", string(convertedBody), usage, newAPIError)
	}
}

func TestHandleOpenAIImageSuccessResponsePassesImagesAliasThrough(t *testing.T) {
	info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeImagesGenerations}
	body := []byte(`{"images":[{"url":"https://example.com/a.png"}]}`)

	convertedBody, usage, newAPIError, handled := handleOpenAIImageSuccessResponse(info, body)

	if handled {
		t.Fatalf("expected handled=false")
	}
	if convertedBody != nil || usage != nil || newAPIError != nil {
		t.Fatalf("expected passthrough, got body=%q usage=%#v err=%v", string(convertedBody), usage, newAPIError)
	}
}
