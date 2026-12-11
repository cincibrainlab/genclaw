package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWatchdogConfigValidation(test *testing.T) {
	health := &GatewayHealthConfig{Heartbeat: "1s", StaleAfter: "3s", RequiredDependencies: []string{"scheduler"}}
	valid := GatewayWatchdogConfig{ChatID: "123", Interval: "1s", StallAfter: "1m", SendTimeout: "2s", Cooldown: "5m"}
	if err := ValidateGatewayWatchdogConfig(nil, nil); err != nil {
		test.Fatal("omitted watchdog must stay disabled")
	}
	if err := ValidateGatewayWatchdogConfig(&valid, health); err != nil {
		test.Fatal(err)
	}
	if err := ValidateGatewayWatchdogConfig(&valid, nil); err == nil {
		test.Fatal("watchdog enabled without private health evidence")
	}
	for _, value := range []string{"", "-1s", "0s", "invalid"} {
		invalid := valid
		invalid.Cooldown = value
		if ValidateGatewayWatchdogConfig(&invalid, health) == nil {
			test.Fatal("invalid timing accepted")
		}
	}
}

func TestWatchdogConfigRoundTrip(test *testing.T) {
	path := filepath.Join(test.TempDir(), "config.json")
	raw := `{"gateway":{"health":{"heartbeat":"1s","stale_after":"3s","required_dependencies":["scheduler"]},"watchdog":{"chat_id":"123","interval":"1s","stall_after":"1m","send_timeout":"2s","cooldown":"5m"}}}`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		test.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil || cfg.Gateway.Watchdog == nil {
		test.Fatalf("watchdog load failed: %v", err)
	}
	if err := SaveConfig(path, cfg); err != nil {
		test.Fatal(err)
	}
	reloaded, err := LoadConfig(path)
	if err != nil || *reloaded.Gateway.Watchdog != *cfg.Gateway.Watchdog {
		test.Fatalf("watchdog settings changed: %v", err)
	}
}
