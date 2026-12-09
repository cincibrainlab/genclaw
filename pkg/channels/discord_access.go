package channels

import (
	"context"
	"maps"
	"net/http"
	"regexp"
	"strings"

	"github.com/bwmarrin/discordgo"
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
	// A route binding does not authorize reading a local attachment path.
	if c.accessGate != nil && len(msg.Attachments) != 0 {
		return workspaceaccess.ErrUnavailable
	}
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
		part := bus.OutboundMessage{Channel: msg.Channel, ChatID: msg.ChatID, Content: chunk, WorkspaceIdentity: msg.WorkspaceIdentity, SendContext: ctx}
		if err := c.sendMessage(msg.ChatID, part); err != nil {
			return err
		}
	}
	return nil
}

type discordSendIdentityKey struct{}

func discordRequestOptions(gate *workspaceaccess.Gate, msg bus.OutboundMessage) []discordgo.RequestOption {
	if gate == nil {
		return nil
	}
	ctx := msg.SendContext
	if ctx == nil {
		ctx = context.Background()
	}
	if msg.WorkspaceIdentity != nil {
		ctx = context.WithValue(ctx, discordSendIdentityKey{}, *msg.WorkspaceIdentity)
	}
	return []discordgo.RequestOption{discordgo.WithContext(ctx)}
}

var discordMessagePath = regexp.MustCompile(`/channels/([1-9][0-9]*)/messages(?:/[1-9][0-9]*)?$`)

// DiscordGo may sleep on a bucket or retry a request after its caller checked.
// This check runs after those waits, immediately before every network attempt.
type discordAccessTransport struct {
	base http.RoundTripper
	gate *workspaceaccess.Gate
}

func (t *discordAccessTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if call, ok := req.Context().Value(resyncCallKey{}).(resyncCall); ok {
		if call.method != req.Method || call.endpoint != req.URL.String() {
			return nil, workspaceaccess.ErrUnavailable
		}
		if call.view != nil {
			current, err := t.gate.Resync(req.Context(), call.senderID)
			if err != nil || !maps.Equal(current, call.view) {
				return nil, workspaceaccess.ErrUnavailable
			}
		}
		return t.base.RoundTrip(req)
	}
	startupRead := req.Method == http.MethodGet && (strings.HasSuffix(req.URL.Path, "/users/@me") ||
		strings.HasSuffix(req.URL.Path, "/gateway") || strings.HasSuffix(req.URL.Path, "/gateway/bot"))
	if !startupRead {
		identity, ok := req.Context().Value(discordSendIdentityKey{}).(workspaceaccess.Identity)
		path := discordMessagePath.FindStringSubmatch(req.URL.Path)
		if !ok || identity.WorkspaceID == "" || len(path) != 2 || path[1] != identity.ChannelID ||
			(req.Method != http.MethodPost && req.Method != http.MethodPatch) {
			return nil, workspaceaccess.ErrUnavailable
		}
		if _, err := t.gate.Authorize(req.Context(), identity); err != nil {
			return nil, err
		}
	}
	return t.base.RoundTrip(req)
}
