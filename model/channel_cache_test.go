package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestGetRandomSatisfiedChannelExcludesUsedChannels(t *testing.T) {
	oldMemoryCacheEnabled := common.MemoryCacheEnabled
	oldGroup2Model2Channels := group2model2channels
	oldChannelsIDM := channelsIDM
	t.Cleanup(func() {
		common.MemoryCacheEnabled = oldMemoryCacheEnabled
		group2model2channels = oldGroup2Model2Channels
		channelsIDM = oldChannelsIDM
	})

	common.MemoryCacheEnabled = true

	priority := int64(0)
	weight := uint(0)
	group2model2channels = map[string]map[string][]int{
		"vip": {
			"ds-v4-pro": {314, 326},
		},
	}
	channelsIDM = map[int]*Channel{
		314: {Id: 314, Priority: &priority, Weight: &weight},
		326: {Id: 326, Priority: &priority, Weight: &weight},
	}

	channel, err := GetRandomSatisfiedChannel("vip", "ds-v4-pro", 0, []int{314})
	require.NoError(t, err)
	require.NotNil(t, channel)
	require.Equal(t, 326, channel.Id)
}

func TestGetRandomSatisfiedChannelRetryKeepsPriorityOrderWithExcludedChannels(t *testing.T) {
	oldMemoryCacheEnabled := common.MemoryCacheEnabled
	oldGroup2Model2Channels := group2model2channels
	oldChannelsIDM := channelsIDM
	t.Cleanup(func() {
		common.MemoryCacheEnabled = oldMemoryCacheEnabled
		group2model2channels = oldGroup2Model2Channels
		channelsIDM = oldChannelsIDM
	})

	common.MemoryCacheEnabled = true

	priority2 := int64(2)
	priority1 := int64(1)
	priority0 := int64(0)
	weight := uint(0)
	group2model2channels = map[string]map[string][]int{
		"default": {
			"gpt-5.4": {1, 3, 2},
		},
	}
	channelsIDM = map[int]*Channel{
		1: {Id: 1, Priority: &priority2, Weight: &weight},
		3: {Id: 3, Priority: &priority1, Weight: &weight},
		2: {Id: 2, Priority: &priority0, Weight: &weight},
	}

	channel, err := GetRandomSatisfiedChannel("default", "gpt-5.4", 1, []int{1})
	require.NoError(t, err)
	require.NotNil(t, channel)
	require.Equal(t, 3, channel.Id)
}

func TestGetRandomSatisfiedChannelExhaustsSamePriorityBeforeFallback(t *testing.T) {
	oldMemoryCacheEnabled := common.MemoryCacheEnabled
	oldGroup2Model2Channels := group2model2channels
	oldChannelsIDM := channelsIDM
	t.Cleanup(func() {
		common.MemoryCacheEnabled = oldMemoryCacheEnabled
		group2model2channels = oldGroup2Model2Channels
		channelsIDM = oldChannelsIDM
	})

	common.MemoryCacheEnabled = true

	priority2 := int64(2)
	priority1 := int64(1)
	priority0 := int64(0)
	weight := uint(0)
	group2model2channels = map[string]map[string][]int{
		"default": {
			"gpt-5.4": {1, 3, 4, 2},
		},
	}
	channelsIDM = map[int]*Channel{
		1: {Id: 1, Priority: &priority2, Weight: &weight},
		3: {Id: 3, Priority: &priority1, Weight: &weight},
		4: {Id: 4, Priority: &priority1, Weight: &weight},
		2: {Id: 2, Priority: &priority0, Weight: &weight},
	}

	channel, err := GetRandomSatisfiedChannel("default", "gpt-5.4", 2, []int{1, 3})
	require.NoError(t, err)
	require.NotNil(t, channel)
	require.Equal(t, 4, channel.Id)
}
