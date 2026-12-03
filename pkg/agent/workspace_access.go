package agent

import (
	"context"
	"os"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/providers"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

const workspaceReadTool = "read_workspace_file"

func workspaceReadEnabled() bool {
	return os.Getenv("GENCLAW_WORKSPACE_FILE_READS") == "1"
}

func workspaceReadDefinition() providers.ToolDefinition {
	return providers.ToolDefinition{Type: "function", Function: providers.ToolFunctionDefinition{
		Name: workspaceReadTool, Description: "Read a text file by path in this channel's AtomicQMS workspace.",
		Parameters: map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"path"},
			"properties": map[string]any{"path": map[string]any{"type": "string"}},
		},
	}}
}

func (al *AgentLoop) protectedFileRead(ctx context.Context, opts processOptions, tc providers.ToolCall) (string, error) {
	if !workspaceReadEnabled() || tc.Name != workspaceReadTool || len(tc.Arguments) != 1 || opts.WorkspaceIdentity == nil {
		return "", workspaceaccess.ErrUnavailable
	}
	path, ok := tc.Arguments["path"].(string)
	if !ok {
		return "", workspaceaccess.ErrUnavailable
	}
	if err := al.checkWorkspace(ctx, opts.WorkspaceIdentity, opts.Channel, opts.ChatID); err != nil {
		return "", err
	}
	text, err := al.accessGate.ReadFile(ctx, *opts.WorkspaceIdentity, path)
	if err != nil {
		return "The requested file could not be read in this channel’s workspace.", nil
	}
	if err := al.checkWorkspace(ctx, opts.WorkspaceIdentity, opts.Channel, opts.ChatID); err != nil {
		return "", err
	}
	return text, nil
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
