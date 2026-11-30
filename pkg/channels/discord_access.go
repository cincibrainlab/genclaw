package channels

import (
	"context"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

// Queued messages carry the original gateway identity, never the identity of
// whoever last spoke in a channel. Every actual part gets a fresh decision.
func (c *DiscordChannel) checkOutboundAccess(ctx context.Context, msg bus.OutboundMessage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.accessGate == nil {
		return nil
	}
	identity := msg.WorkspaceIdentity
	if identity == nil || identity.WorkspaceID == "" || msg.Channel != "discord" || msg.ChatID != identity.ChannelID {
		return workspaceaccess.ErrUnavailable
	}
	_, err := c.accessGate.Authorize(ctx, *identity)
	return err
}

func (c *DiscordChannel) sendScopedMessage(ctx context.Context, msg bus.OutboundMessage, chunks []string) error {
	remaining := append([]string(nil), chunks...)
	for i, attachment := range msg.Attachments {
		caption := ""
		if i == 0 && len(remaining) > 0 {
			caption, remaining = remaining[0], remaining[1:]
		}
		if err := c.checkOutboundAccess(ctx, msg); err != nil {
			return err
		}
		if err := c.sendFile(msg.ChatID, caption, attachment); err != nil {
			return err
		}
	}
	for _, chunk := range remaining {
		if err := c.checkOutboundAccess(ctx, msg); err != nil {
			return err
		}
		part := bus.OutboundMessage{Channel: msg.Channel, ChatID: msg.ChatID, Content: chunk, WorkspaceIdentity: msg.WorkspaceIdentity}
		if err := c.sendMessage(msg.ChatID, part); err != nil {
			return err
		}
	}
	return nil
}
