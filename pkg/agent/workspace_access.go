package agent

import (
	"context"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/providers"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

type workspaceAuthorizedProvider struct {
	providers.LLMProvider
	authorize func(context.Context) error
}

func (provider workspaceAuthorizedProvider) Chat(ctx context.Context, messages []providers.Message, definitions []providers.ToolDefinition, model string, options map[string]interface{}) (*providers.LLMResponse, error) {
	if err := provider.authorize(ctx); err != nil {
		return nil, err
	}
	return provider.LLMProvider.Chat(ctx, messages, definitions, model, options)
}

func (al *AgentLoop) checkWorkspace(ctx context.Context, identity *workspaceaccess.Identity, channel, chatID string) error {
	if !al.protected {
		return nil
	}
	if al.accessErr != nil || al.accessGate == nil || identity == nil || identity.WorkspaceID == "" || channel != "discord" || chatID != identity.ChannelID {
		return workspaceaccess.ErrUnavailable
	}
	// These bridges may execute native tools outside the agent's tool boundary.
	switch al.provider.(type) {
	case *providers.ClaudeAgentProvider, *providers.ClaudeCliProvider:
		return workspaceaccess.ErrUnavailable
	}
	_, err := al.accessGate.Authorize(ctx, *identity)
	return err
}

func (al *AgentLoop) checkWorkspaceInbound(ctx context.Context, msg bus.InboundMessage) error {
	if !al.protected {
		return nil
	}
	identity := msg.WorkspaceIdentity
	if identity == nil || identity.SenderID != msg.SenderID || msg.Metadata["user_id"] != identity.SenderID ||
		msg.Metadata["guild_id"] != identity.GuildID || msg.Metadata["channel_id"] != identity.ChannelID || msg.Metadata["is_dm"] != "false" {
		return workspaceaccess.ErrUnavailable
	}
	return al.checkWorkspace(ctx, identity, msg.Channel, msg.ChatID)
}
