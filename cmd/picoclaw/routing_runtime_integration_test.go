package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/routing"
)

type routingReloadObserver struct{ reloaded chan struct{} }

func (observer routingReloadObserver) Write(data []byte) (int, error) {
	if strings.Contains(string(data), "route_reload_success") {
		select {
		case observer.reloaded <- struct{}{}:
		default:
		}
	}
	return len(data), nil
}

func TestIntegrationRoutingCLIProcess(t *testing.T) {
	if os.Getenv("SCICLAW_TEST_ROUTING_CLI") != "1" {
		t.Skip("isolated CLI subprocess fixture")
	}
	for index, arg := range os.Args {
		if arg == "--" {
			os.Args = append([]string{"sciclaw"}, os.Args[index+1:]...)
			routingCmd()
			return
		}
	}
	t.Fatal("missing CLI arguments")
}

func TestIntegrationRoutingUIToggleReloadsLiveDispatcher(t *testing.T) {
	for _, name := range []string{"GOCACHE", "GOMODCACHE"} {
		value, err := exec.Command("go", "env", name).Output()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv(name, strings.TrimSpace(string(value)))
	}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, "PICOCLAW_") || strings.HasSuffix(name, "_API_KEY") || strings.HasSuffix(name, "_API_BASE") {
			t.Setenv(name, "")
		}
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SCICLAW_TEST_ROUTING_CLI", "1")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	fixture := filepath.Join(t.TempDir(), "tui.test")
	build := exec.CommandContext(ctx, "go", "test", "-c", "-o", fixture, "./tui")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build UI fixture: %v\n%s", err, output)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cli := filepath.Join(t.TempDir(), "sciclaw")
	if err := os.WriteFile(cli, []byte("#!/bin/sh\nexec '"+executable+"' -test.run=^TestIntegrationRoutingCLIProcess$ -- \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body struct {
			Messages []struct {
				Role    string      `json:"role"`
				Content interface{} `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Error(err)
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		answer := "barrier-delivered"
		for index := len(body.Messages) - 1; index >= 0; index-- {
			if body.Messages[index].Role == "user" {
				if strings.Contains(fmt.Sprint(body.Messages[index].Content), "INTEGRATION_PROBE") {
					answer = "probe-delivered"
				}
				break
			}
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(writer, `{"choices":[{"message":{"role":"assistant","content":%q},"finish_reason":"stop"}]}`, answer)
	}))
	defer server.Close()
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = t.TempDir()
	cfg.Agents.Defaults.Provider = "openai"
	cfg.Agents.Defaults.Model = "integration-dummy"
	cfg.Providers.OpenAI.APIKey = "DUMMY"
	cfg.Providers.OpenAI.APIBase = server.URL
	required := true
	cfg.Routing.Enabled = true
	cfg.Routing.Mappings = []config.RoutingMapping{{
		Channel: "discord", ChatID: "synthetic-room", Workspace: cfg.Agents.Defaults.Workspace,
		AllowedSenders: config.FlexibleStringSlice{"synthetic-user"}, Label: "preserved", RequireMention: &required,
		Mode: "cloud",
	}}
	if err := config.SaveConfig(getConfigPath(), cfg); err != nil {
		t.Fatal(err)
	}
	resolver, err := routing.NewResolver(cfg)
	if err != nil {
		t.Fatal(err)
	}
	messageBus := bus.NewMessageBus()
	defer messageBus.Close()
	pool := routing.NewAgentLoopPool(cfg, messageBus)
	defer pool.Close()
	dispatcher := routing.NewDispatcher(messageBus, resolver, pool)
	observer := routingReloadObserver{reloaded: make(chan struct{}, 1)}
	previousWriter := log.Writer()
	log.SetOutput(observer)
	defer log.SetOutput(previousWriter)
	done := make(chan struct{})
	go func() {
		defer close(done)
		watchRoutingReload(ctx, dispatcher)
	}()
	defer func() { cancel(); <-done }()
	dispatchDone := make(chan struct{})
	go func() { defer close(dispatchDone); _ = dispatcher.Run(ctx) }()
	defer func() { cancel(); <-dispatchDone }()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	baselineReady := false
	for !baselineReady {
		select {
		case <-observer.reloaded:
			baselineReady = true
		case <-ticker.C:
			if err := requestRoutingReload(); err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal("watcher did not acknowledge baseline")
		}
	}
	ticker.Stop()
	for stage, mentionRequired := range []bool{true, false, true} {
		if stage > 0 {
			command := exec.CommandContext(ctx, fixture, "-test.run=^TestRuntimeIntegrationUIFixture$")
			command.Env = append(os.Environ(), "SCICLAW_TEST_UI_FIXTURE=mention", "SCICLAW_TEST_CLI="+cli)
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("UI toggle: %v\n%s", err, output)
			}
			select {
			case <-observer.reloaded:
			case <-ctx.Done():
				t.Fatalf("stage %d: CLI marker was not acknowledged", stage)
			}
		}
		saved, err := config.LoadConfig(getConfigPath())
		if err != nil {
			t.Fatal(err)
		}
		if len(saved.Routing.Mappings) != 1 || saved.Routing.Mappings[0].MentionRequired() != mentionRequired {
			t.Fatalf("stage %d: disk mention policy not toggled", stage)
		}
		wantMapping := cfg.Routing.Mappings[0]
		wantMapping.RequireMention = &mentionRequired
		if !reflect.DeepEqual(saved.Routing.Mappings[0], wantMapping) {
			t.Fatalf("toggle changed other mapping fields: %#v", saved.Routing.Mappings[0])
		}
		publish := func(content string, mentioned bool) {
			t.Helper()
			if err := messageBus.PublishInbound(ctx, bus.InboundMessage{
				Channel: "discord", ChatID: "synthetic-room", SenderID: "synthetic-user", Content: content,
				Metadata: map[string]string{"is_dm": "false", "is_mention": fmt.Sprint(mentioned)},
			}); err != nil {
				t.Fatal(err)
			}
		}
		publish("INTEGRATION_PROBE", false)
		publish("INTEGRATION_BARRIER", true)
		for _, want := range func() []string {
			if mentionRequired {
				return []string{"barrier-delivered"}
			}
			return []string{"probe-delivered", "barrier-delivered"}
		}() {
			output, ok := messageBus.SubscribeOutbound(ctx)
			if !ok || output.Content != want {
				t.Fatalf("stage %d: got %q, want %q (ok=%t)", stage, output.Content, want, ok)
			}
		}
	}
}
