package common

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
)

func TestRelayInfoGetFirstResponseTimeoutByGroup(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		group string
		want  time.Duration
	}{
		{name: "default", group: "default", want: ExtendedFirstResponseTimeout},
		{name: "anthropic", group: "anthropic", want: ExtendedFirstResponseTimeout},
		{name: "openai", group: "openai", want: ExtendedFirstResponseTimeout},
		{name: "public chinese", group: "公益", want: PublicFirstResponseTimeout},
		{name: "other", group: "google", want: DefaultFirstResponseTimeout},
		{name: "vip", group: "vip", want: VIPFirstResponseTimeout},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			info := &RelayInfo{
				UsingGroup:  tt.group,
				ChannelMeta: &ChannelMeta{},
			}
			assert.Equal(t, tt.want, info.GetFirstResponseTimeout())
		})
	}
}

func TestRelayInfoResetStreamAttemptState(t *testing.T) {
	t.Parallel()

	start := time.Now()
	info := &RelayInfo{
		IsStream:              true,
		StartTime:             start,
		FirstResponseTime:     start.Add(time.Second),
		isFirstResponse:       false,
		SendResponseCount:     2,
		ReceivedResponseCount: 3,
		StreamStatus:          NewStreamStatus(),
	}
	info.StreamStatus.RecordError("previous attempt failed")
	info.StreamStatus.SetEndReason(StreamEndReasonTimeout, assert.AnError)

	info.ResetStreamAttemptState()

	assert.True(t, info.isFirstResponse)
	assert.False(t, info.HasSendResponse())
	assert.Equal(t, 0, info.SendResponseCount)
	assert.Equal(t, 0, info.ReceivedResponseCount)
	assert.NotNil(t, info.StreamStatus)
	assert.False(t, info.StreamStatus.HasErrors())
	assert.Equal(t, StreamEndReasonNone, info.StreamStatus.EndReason)
}

func TestRelayInfoGetFirstResponseTimeoutUsesConfiguredValues(t *testing.T) {
	timeoutSetting := operation_setting.GetRelayTimeoutSetting()
	oldDefault := timeoutSetting.DefaultFirstResponseSeconds
	oldExtended := timeoutSetting.ExtendedFirstResponseSeconds
	oldPublic := timeoutSetting.PublicFirstResponseSeconds
	oldVIP := timeoutSetting.VIPFirstResponseSeconds
	t.Cleanup(func() {
		timeoutSetting.DefaultFirstResponseSeconds = oldDefault
		timeoutSetting.ExtendedFirstResponseSeconds = oldExtended
		timeoutSetting.PublicFirstResponseSeconds = oldPublic
		timeoutSetting.VIPFirstResponseSeconds = oldVIP
	})

	timeoutSetting.DefaultFirstResponseSeconds = 11
	timeoutSetting.ExtendedFirstResponseSeconds = 22
	timeoutSetting.PublicFirstResponseSeconds = 33
	timeoutSetting.VIPFirstResponseSeconds = 44

	assert.Equal(t, 11*time.Second, (&RelayInfo{UsingGroup: "other"}).GetFirstResponseTimeout())
	assert.Equal(t, 22*time.Second, (&RelayInfo{UsingGroup: "default"}).GetFirstResponseTimeout())
	assert.Equal(t, 33*time.Second, (&RelayInfo{UsingGroup: "public"}).GetFirstResponseTimeout())
	assert.Equal(t, 44*time.Second, (&RelayInfo{UsingGroup: "vip"}).GetFirstResponseTimeout())
}
