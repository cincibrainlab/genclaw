package processing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/sipeed/picoclaw/pkg/agent"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/providers"
)

type applicationRequest struct {
	Input       string
	ModelSocket string
	Model       string
}

type applicationResult struct {
	Text string
}

func RunApplicationWorker(ctx context.Context, input io.Reader, output io.Writer) error {
	unavailable := errors.New("unavailable")
	raw, err := io.ReadAll(io.LimitReader(input, privateRequestLimit+1))
	if err != nil || len(raw) > privateRequestLimit {
		return unavailable
	}
	var request applicationRequest
	if json.Unmarshal(raw, &request) != nil || !privateText(request.Input) || request.Model == "" || len(request.Model) > privateModelLimit || len(request.ModelSocket) > privateSocketLimit {
		return unavailable
	}
	provider, err := providers.NewPrivateOllamaProvider(request.ModelSocket)
	if err != nil {
		return unavailable
	}
	directory, err := os.Getwd()
	if err != nil {
		return unavailable
	}
	workspace := filepath.Join(directory, "workspace")
	if os.WriteFile(filepath.Join(workspace, "input.txt"), []byte(request.Input), 0600) != nil {
		return unavailable
	}
	cfg := &config.Config{Agents: config.AgentsConfig{Defaults: config.AgentDefaults{
		Workspace:           workspace,
		SharedWorkspace:     workspace,
		RestrictToWorkspace: true,
		Model:               request.Model,
		LocalModel:          request.Model,
		LocalBackend:        config.BackendOllama,
		Mode:                config.ModePhi,
		MaxToolIterations:   4,
		MaxTokens:           4096,
	}}}
	privateBus := bus.NewMessageBus()
	defer privateBus.Close()
	loop := agent.NewAgentLoopWithOptions(cfg, privateBus, provider, agent.LoopOptions{ToolProfile: agent.ToolProfilePrivateProcessing})
	defer loop.Stop()
	response, err := loop.RunJob(ctx, bus.InboundMessage{Channel: "cli", SenderID: "private", ChatID: "private", SessionKey: "private-job", Content: "Summarize input.txt after using read_file to inspect its contents."}, nil)
	if err != nil || !privateText(response) {
		return unavailable
	}
	event, ok := privateBus.SubscribeOutbound(ctx)
	if !ok || event.Channel != "cli" || event.ChatID != "private" || event.Content != response || len(event.Attachments) != 0 || len(event.Embeds) != 0 || event.Subject != "" {
		return unavailable
	}
	if json.NewEncoder(output).Encode(applicationResult{Text: event.Content}) != nil {
		return unavailable
	}
	return nil
}
