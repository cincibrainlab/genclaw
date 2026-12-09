package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGatewayHealthConfigValidation(test *testing.T) {
	cases := []struct {
		name    string
		health  string
		wantErr bool
	}{
		{name: "omitted"},
		{name: "fixture", health: `{"heartbeat":"5s","stale_after":"15s","required_dependencies":["scheduler","provider","channel.discord"]}`},
		{name: "missing durations", health: `{}`, wantErr: true},
		{name: "omitted required set", health: `{"heartbeat":"5s","stale_after":"15s"}`, wantErr: true},
		{name: "empty required set", health: `{"heartbeat":"5s","stale_after":"15s","required_dependencies":[]}`, wantErr: true},
		{name: "missing heartbeat", health: `{"stale_after":"15s","required_dependencies":["scheduler"]}`, wantErr: true},
		{name: "zero", health: `{"heartbeat":"0s","stale_after":"15s","required_dependencies":["scheduler"]}`, wantErr: true},
		{name: "negative", health: `{"heartbeat":"-5s","stale_after":"15s","required_dependencies":["scheduler"]}`, wantErr: true},
		{name: "equal", health: `{"heartbeat":"5s","stale_after":"5s","required_dependencies":["scheduler"]}`, wantErr: true},
		{name: "shorter stale", health: `{"heartbeat":"15s","stale_after":"5s","required_dependencies":["scheduler"]}`, wantErr: true},
		{name: "overflow", health: `{"heartbeat":"999999999999999999h","stale_after":"15s","required_dependencies":["scheduler"]}`, wantErr: true},
		{name: "unsupported dependency", health: `{"heartbeat":"5s","stale_after":"15s","required_dependencies":["SECRET-marker"]}`, wantErr: true},
		{name: "duplicate dependency", health: `{"heartbeat":"5s","stale_after":"15s","required_dependencies":["scheduler","scheduler"]}`, wantErr: true},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			path := filepath.Join(test.TempDir(), "config.json")
			data := `{}`
			if testCase.health != "" {
				data = `{"gateway":{"health":` + testCase.health + `}}`
			}
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				test.Fatal(err)
			}
			cfg, err := LoadConfig(path)
			if (err != nil) != testCase.wantErr {
				test.Fatalf("load error = %v, want error %v", err, testCase.wantErr)
			}
			if err != nil {
				if strings.Contains(err.Error(), "SECRET-marker") {
					test.Fatal("validation echoed untrusted dependency")
				}
				return
			}
			if testCase.health == "" && cfg.Gateway.Health != nil {
				test.Fatal("legacy config opted into health")
			}
			if err := SaveConfig(path, cfg); err != nil {
				test.Fatal(err)
			}
			reloaded, err := LoadConfig(path)
			if err != nil {
				test.Fatal(err)
			}
			before, _ := json.Marshal(cfg.Gateway.Health)
			after, _ := json.Marshal(reloaded.Gateway.Health)
			if string(before) != string(after) {
				test.Fatal("health settings changed on round trip")
			}
		})
	}
}

func TestSaveConfigRejectsInvalidGatewayHealthBeforeWriting(test *testing.T) {
	path := filepath.Join(test.TempDir(), "absent", "config.json")
	cfg := DefaultConfig()
	cfg.Gateway.Health = &GatewayHealthConfig{}
	if err := SaveConfig(path, cfg); err == nil {
		test.Fatal("invalid health config saved")
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		test.Fatal("invalid config created a directory")
	}
}
