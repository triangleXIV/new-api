package operation_setting

import (
	"time"

	"github.com/QuantumNous/new-api/setting/config"
)

const (
	DefaultRelayTimeoutDefaultFirstResponseSeconds  = 30
	DefaultRelayTimeoutExtendedFirstResponseSeconds = 180
	DefaultRelayTimeoutPublicFirstResponseSeconds   = 180
	DefaultRelayTimeoutVIPFirstResponseSeconds      = 30
	DefaultRelayTimeoutImageAttemptSeconds          = 180

	maxRelayTimeoutSeconds = 24 * 60 * 60
)

type RelayTimeoutSetting struct {
	DefaultFirstResponseSeconds  int `json:"default_first_response_seconds"`
	ExtendedFirstResponseSeconds int `json:"extended_first_response_seconds"`
	PublicFirstResponseSeconds   int `json:"public_first_response_seconds"`
	VIPFirstResponseSeconds      int `json:"vip_first_response_seconds"`
	ImageAttemptSeconds          int `json:"image_attempt_seconds"`
}

var relayTimeoutSetting = RelayTimeoutSetting{
	DefaultFirstResponseSeconds:  DefaultRelayTimeoutDefaultFirstResponseSeconds,
	ExtendedFirstResponseSeconds: DefaultRelayTimeoutExtendedFirstResponseSeconds,
	PublicFirstResponseSeconds:   DefaultRelayTimeoutPublicFirstResponseSeconds,
	VIPFirstResponseSeconds:      DefaultRelayTimeoutVIPFirstResponseSeconds,
	ImageAttemptSeconds:          DefaultRelayTimeoutImageAttemptSeconds,
}

func init() {
	config.GlobalConfig.Register("relay_timeout_setting", &relayTimeoutSetting)
}

func GetRelayTimeoutSetting() *RelayTimeoutSetting {
	return &relayTimeoutSetting
}

func relayTimeoutDuration(seconds int, fallbackSeconds int) time.Duration {
	if seconds < 0 {
		seconds = fallbackSeconds
	}
	if seconds > maxRelayTimeoutSeconds {
		seconds = maxRelayTimeoutSeconds
	}
	if seconds == 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

func (s *RelayTimeoutSetting) DefaultFirstResponseTimeout() time.Duration {
	if s == nil {
		return time.Duration(DefaultRelayTimeoutDefaultFirstResponseSeconds) * time.Second
	}
	return relayTimeoutDuration(s.DefaultFirstResponseSeconds, DefaultRelayTimeoutDefaultFirstResponseSeconds)
}

func (s *RelayTimeoutSetting) ExtendedFirstResponseTimeout() time.Duration {
	if s == nil {
		return time.Duration(DefaultRelayTimeoutExtendedFirstResponseSeconds) * time.Second
	}
	return relayTimeoutDuration(s.ExtendedFirstResponseSeconds, DefaultRelayTimeoutExtendedFirstResponseSeconds)
}

func (s *RelayTimeoutSetting) PublicFirstResponseTimeout() time.Duration {
	if s == nil {
		return time.Duration(DefaultRelayTimeoutPublicFirstResponseSeconds) * time.Second
	}
	return relayTimeoutDuration(s.PublicFirstResponseSeconds, DefaultRelayTimeoutPublicFirstResponseSeconds)
}

func (s *RelayTimeoutSetting) VIPFirstResponseTimeout() time.Duration {
	if s == nil {
		return time.Duration(DefaultRelayTimeoutVIPFirstResponseSeconds) * time.Second
	}
	return relayTimeoutDuration(s.VIPFirstResponseSeconds, DefaultRelayTimeoutVIPFirstResponseSeconds)
}

func (s *RelayTimeoutSetting) ImageAttemptTimeout() time.Duration {
	if s == nil {
		return time.Duration(DefaultRelayTimeoutImageAttemptSeconds) * time.Second
	}
	return relayTimeoutDuration(s.ImageAttemptSeconds, DefaultRelayTimeoutImageAttemptSeconds)
}
