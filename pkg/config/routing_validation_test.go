package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultConfig_RoutingDefaults(t *testing.T) {
	cfg := DefaultConfig()

	if cfg.Routing.Enabled {
		t.Fatal("routing should be disabled by default")
	}
	if cfg.Routing.UnmappedBehavior != RoutingUnmappedBehaviorMentionOnly {
		t.Fatalf("unexpected routing unmapped_behavior: %q", cfg.Routing.UnmappedBehavior)
	}
	if len(cfg.Routing.Mappings) != 0 {
		t.Fatalf("expected no default routing mappings, got %d", len(cfg.Routing.Mappings))
	}
}

func TestRoutingMapping_MentionRequiredJSONRoundTrip(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		name       string
		in         *bool
		want       bool
		wantInJSON bool
	}{
		{"unset defaults required", nil, true, false},
		{"explicit required", &yes, true, true},
		{"explicit optional", &no, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := RoutingMapping{Channel: "discord", ChatID: "1", Workspace: "/tmp", AllowedSenders: FlexibleStringSlice{"2"}, RequireMention: tc.in}
			if got := m.MentionRequired(); got != tc.want {
				t.Fatalf("MentionRequired() = %t, want %t", got, tc.want)
			}
			raw, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if hasMention := strings.Contains(string(raw), "require_mention"); hasMention != tc.wantInJSON {
				t.Fatalf("require_mention in JSON = %t, want %t: %s", hasMention, tc.wantInJSON, raw)
			}
			var back RoutingMapping
			if err := json.Unmarshal(raw, &back); err != nil {
				t.Fatal(err)
			}
			if got := back.MentionRequired(); got != tc.want {
				t.Fatalf("round-trip MentionRequired() = %t, want %t", got, tc.want)
			}
			if (back.RequireMention == nil) != (tc.in == nil) {
				t.Fatalf("round-trip nil-ness = %t, want %t", back.RequireMention == nil, tc.in == nil)
			}
		})
	}
}

func TestValidateRoutingConfig_Valid(t *testing.T) {
	workspace := t.TempDir()
	r := RoutingConfig{
		Enabled:          true,
		UnmappedBehavior: RoutingUnmappedBehaviorMentionOnly,
		Mappings: []RoutingMapping{
			{
				Channel:        "discord",
				ChatID:         "12345",
				Workspace:      workspace,
				AllowedSenders: FlexibleStringSlice{"u1", "u2"},
				Label:          "lab-a",
			},
		},
	}

	if err := ValidateRoutingConfig(r); err != nil {
		t.Fatalf("expected valid routing config, got error: %v", err)
	}
}

func TestValidateRoutingConfig_InvalidUnmappedBehavior(t *testing.T) {
	err := ValidateRoutingConfig(RoutingConfig{
		UnmappedBehavior: "drop",
	})
	if err == nil {
		t.Fatal("expected validation error for invalid unmapped_behavior")
	}
	if !strings.Contains(err.Error(), "routing.unmapped_behavior") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateRoutingConfig_RequiredFields(t *testing.T) {
	workspace := t.TempDir()
	tests := []struct {
		name string
		m    RoutingMapping
		want string
	}{
		{
			name: "missing channel",
			m: RoutingMapping{
				ChatID:         "100",
				Workspace:      workspace,
				AllowedSenders: FlexibleStringSlice{"u1"},
			},
			want: "channel is required",
		},
		{
			name: "missing chat_id",
			m: RoutingMapping{
				Channel:        "discord",
				Workspace:      workspace,
				AllowedSenders: FlexibleStringSlice{"u1"},
			},
			want: "chat_id is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateRoutingConfig(RoutingConfig{Mappings: []RoutingMapping{tt.m}})
			if err == nil {
				t.Fatal("expected validation error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestValidateRoutingConfig_DuplicateMapping(t *testing.T) {
	workspace := t.TempDir()
	err := ValidateRoutingConfig(RoutingConfig{
		Mappings: []RoutingMapping{
			{
				Channel:        "discord",
				ChatID:         "100",
				Workspace:      workspace,
				AllowedSenders: FlexibleStringSlice{"u1"},
			},
			{
				Channel:        "Discord",
				ChatID:         "100",
				Workspace:      workspace,
				AllowedSenders: FlexibleStringSlice{"u2"},
			},
		},
	})
	if err == nil {
		t.Fatal("expected duplicate mapping validation error")
	}
	if !strings.Contains(err.Error(), "duplicates mapping") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateRoutingConfig_RelativeWorkspaceRejected(t *testing.T) {
	err := ValidateRoutingConfig(RoutingConfig{
		Mappings: []RoutingMapping{
			{
				Channel:        "telegram",
				ChatID:         "abc",
				Workspace:      "relative/path",
				AllowedSenders: FlexibleStringSlice{"u1"},
			},
		},
	})
	if err == nil {
		t.Fatal("expected workspace path validation error")
	}
	if !strings.Contains(err.Error(), "absolute path") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateRoutingConfig_MissingWorkspaceRejected(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	err := ValidateRoutingConfig(RoutingConfig{
		Mappings: []RoutingMapping{
			{
				Channel:        "telegram",
				ChatID:         "abc",
				Workspace:      missing,
				AllowedSenders: FlexibleStringSlice{"u1"},
			},
		},
	})
	if err == nil {
		t.Fatal("expected missing workspace validation error")
	}
	if !strings.Contains(err.Error(), "not accessible") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateRoutingConfig_EmptyAllowedSendersRejected(t *testing.T) {
	workspace := t.TempDir()
	err := ValidateRoutingConfig(RoutingConfig{
		Mappings: []RoutingMapping{
			{
				Channel:        "discord",
				ChatID:         "100",
				Workspace:      workspace,
				AllowedSenders: FlexibleStringSlice{},
			},
		},
	})
	if err == nil {
		t.Fatal("expected empty allowed_senders validation error")
	}
	if !strings.Contains(err.Error(), "allowed_senders") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateRoutingConfig_LocalOverridesRequirePhiMode(t *testing.T) {
	workspace := t.TempDir()
	err := ValidateRoutingConfig(RoutingConfig{
		Mappings: []RoutingMapping{
			{
				Channel:        "discord",
				ChatID:         "100",
				Workspace:      workspace,
				AllowedSenders: FlexibleStringSlice{"u1"},
				Mode:           ModeCloud,
				LocalBackend:   BackendOllama,
				LocalModel:     "qwen3.5:4b",
			},
		},
	})
	if err == nil {
		t.Fatal("expected mode/local validation error")
	}
	if !strings.Contains(err.Error(), "local_* overrides require mode") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateRoutingConfig_LocalAliasIsAccepted(t *testing.T) {
	workspace := t.TempDir()
	err := ValidateRoutingConfig(RoutingConfig{
		Mappings: []RoutingMapping{
			{
				Channel:        "discord",
				ChatID:         "100",
				Workspace:      workspace,
				AllowedSenders: FlexibleStringSlice{"u1"},
				Mode:           "local",
				LocalBackend:   BackendOllama,
				LocalModel:     "qwen3.5:4b",
			},
		},
	})
	if err != nil {
		t.Fatalf("expected local alias to validate, got: %v", err)
	}
}

func TestValidateRoutingConfig_InvalidLocalBackendRejected(t *testing.T) {
	workspace := t.TempDir()
	err := ValidateRoutingConfig(RoutingConfig{
		Mappings: []RoutingMapping{
			{
				Channel:        "discord",
				ChatID:         "100",
				Workspace:      workspace,
				AllowedSenders: FlexibleStringSlice{"u1"},
				Mode:           ModePhi,
				LocalBackend:   "bogus",
				LocalModel:     "qwen3.5:4b",
			},
		},
	})
	if err == nil {
		t.Fatal("expected invalid local backend error")
	}
	if !strings.Contains(err.Error(), "local_backend") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateRoutingConfig_MLXLocalBackendRejected(t *testing.T) {
	workspace := t.TempDir()
	err := ValidateRoutingConfig(RoutingConfig{
		Mappings: []RoutingMapping{
			{
				Channel:        "discord",
				ChatID:         "100",
				Workspace:      workspace,
				AllowedSenders: FlexibleStringSlice{"u1"},
				Mode:           ModePhi,
				LocalBackend:   BackendMLX,
				LocalModel:     "qwen3.5:4b",
			},
		},
	})
	if err == nil {
		t.Fatal("expected mlx local backend error")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "not supported in this build") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLoadConfig_MissingRoutingSectionUsesDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig returned error: %v", err)
	}
	if cfg.Routing.UnmappedBehavior != RoutingUnmappedBehaviorMentionOnly {
		t.Fatalf("expected default unmapped_behavior %q, got %q", RoutingUnmappedBehaviorMentionOnly, cfg.Routing.UnmappedBehavior)
	}
}

func TestLoadConfig_InvalidRoutingRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	content := `{
  "routing": {
    "enabled": true,
    "unmapped_behavior": "block",
    "mappings": [
      {
        "channel": "discord",
        "chat_id": "100",
        "workspace": "not/absolute",
        "allowed_senders": ["u1"]
      }
    ]
  }
}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	_, err := LoadConfig(path)
	if err == nil {
		t.Fatal("expected LoadConfig to reject invalid routing config")
	}
	if !strings.Contains(err.Error(), "absolute path") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSaveConfig_InvalidRoutingRejected(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Routing.Enabled = true
	cfg.Routing.Mappings = []RoutingMapping{
		{
			Channel:        "discord",
			ChatID:         "100",
			Workspace:      "not/absolute",
			AllowedSenders: FlexibleStringSlice{"u1"},
		},
	}

	path := filepath.Join(t.TempDir(), "config.json")
	err := SaveConfig(path, cfg)
	if err == nil {
		t.Fatal("expected SaveConfig to reject invalid routing config")
	}
	if !strings.Contains(err.Error(), "absolute path") {
		t.Fatalf("unexpected error: %v", err)
	}
}
