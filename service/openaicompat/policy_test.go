package openaicompat

import (
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/stretchr/testify/require"
)

func TestShouldChatCompletionsUseResponsesPolicyRoutesGPT5Mini(t *testing.T) {
	policy := model_setting.ChatCompletionsToResponsesPolicy{
		Enabled:       true,
		ChannelTypes:  []int{constant.ChannelTypeOpenAI, constant.ChannelTypeAzure},
		ModelPatterns: []string{"^gpt-5.*$"},
	}

	require.True(t, ShouldChatCompletionsUseResponsesPolicy(policy, 3, constant.ChannelTypeOpenAI, "gpt-5.4-mini"))
	require.True(t, ShouldChatCompletionsUseResponsesPolicy(policy, 2, constant.ChannelTypeAzure, "gpt-5.4"))
	require.False(t, ShouldChatCompletionsUseResponsesPolicy(policy, 3, constant.ChannelTypeOpenAI, "gpt-4o"))
	require.False(t, ShouldChatCompletionsUseResponsesPolicy(policy, 3, constant.ChannelTypeDeepSeek, "gpt-5.4-mini"))
}

func TestDefaultChatCompletionsToResponsesPolicyRoutesGPT5Mini(t *testing.T) {
	policy := model_setting.GetGlobalSettings().ChatCompletionsToResponsesPolicy

	require.True(t, ShouldChatCompletionsUseResponsesPolicy(policy, 3, constant.ChannelTypeOpenAI, "gpt-5.4-mini"))
	require.True(t, ShouldChatCompletionsUseResponsesPolicy(policy, 2, constant.ChannelTypeOpenAI, "gpt-5.4"))
	require.False(t, ShouldChatCompletionsUseResponsesPolicy(policy, 3, constant.ChannelTypeOpenAI, "gpt-4o"))
	require.False(t, ShouldChatCompletionsUseResponsesPolicy(policy, 3, constant.ChannelTypeDeepSeek, "gpt-5.4-mini"))
}
