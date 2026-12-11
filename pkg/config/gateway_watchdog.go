package config

import (
	"errors"
	"strings"
	"time"
)

type GatewayWatchdogConfig struct {
	ChatID      string `json:"chat_id"`
	Interval    string `json:"interval"`
	StallAfter  string `json:"stall_after"`
	SendTimeout string `json:"send_timeout"`
	Cooldown    string `json:"cooldown"`
}

func ValidateGatewayWatchdogConfig(watchdog *GatewayWatchdogConfig, health *GatewayHealthConfig) error {
	if watchdog == nil {
		return nil
	}
	invalid := errors.New("gateway.watchdog requires health, a numeric Discord thread ID and positive interval/stall/send/cooldown durations")
	if health == nil || ValidateGatewayHealthConfig(health) != nil || strings.TrimSpace(watchdog.ChatID) == "" {
		return invalid
	}
	for _, character := range watchdog.ChatID {
		if character < '0' || character > '9' {
			return invalid
		}
	}
	for _, value := range []string{watchdog.Interval, watchdog.StallAfter, watchdog.SendTimeout, watchdog.Cooldown} {
		duration, err := time.ParseDuration(value)
		if err != nil || duration <= 0 {
			return invalid
		}
	}
	return nil
}
