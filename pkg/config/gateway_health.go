package config

import (
	"errors"
	"time"
)

type GatewayHealthConfig struct {
	Heartbeat            string   `json:"heartbeat"`
	StaleAfter           string   `json:"stale_after"`
	RequiredDependencies []string `json:"required_dependencies"`
}

func SupportedHealthDependency(label string) bool {
	switch label {
	case "scheduler", "provider", "channel.whatsapp", "channel.telegram", "channel.feishu", "channel.discord", "channel.email", "channel.maixcam", "channel.qq", "channel.dingtalk", "channel.slack", "channel.line":
		return true
	default:
		return false
	}
}

func ValidateGatewayHealthConfig(health *GatewayHealthConfig) error {
	if health == nil {
		return nil
	}
	heartbeat, heartbeatErr := time.ParseDuration(health.Heartbeat)
	stale, staleErr := time.ParseDuration(health.StaleAfter)
	if heartbeatErr != nil || staleErr != nil || heartbeat <= 0 || stale <= heartbeat {
		return errors.New("gateway.health requires explicit durations: stale_after > heartbeat > 0")
	}
	if len(health.RequiredDependencies) == 0 {
		return errors.New("gateway.health requires an explicit nonempty required_dependencies set")
	}
	seen := make(map[string]bool)
	for _, label := range health.RequiredDependencies {
		if !SupportedHealthDependency(label) || seen[label] {
			return errors.New("gateway.health requires unique supported dependency labels")
		}
		seen[label] = true
	}
	return nil
}
