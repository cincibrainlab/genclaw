package channels

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

type resyncCallKey struct{}

// resyncCall admits exactly one SDK request shape from this handler. Only the
// successful, private result needs independent authorization before sending.
type resyncCall struct {
	method, endpoint, senderID string
	view                       map[int64]struct{}
}

func (call resyncCall) withContext(ctx context.Context) discordgo.RequestOption {
	return discordgo.WithContext(context.WithValue(ctx, resyncCallKey{}, call))
}

func (c *DiscordChannel) registerResync(ctx context.Context) error {
	contexts := []discordgo.InteractionContextType{discordgo.InteractionContextGuild}
	call := resyncCall{method: http.MethodPost, endpoint: discordgo.EndpointApplicationGlobalCommands(c.botUserID)}
	_, err := c.session.ApplicationCommandCreate(c.botUserID, "", &discordgo.ApplicationCommand{
		Name: "resync", Description: "Check your current AtomicQMS workspace access", Contexts: &contexts,
	}, call.withContext(ctx))
	return err
}

func (c *DiscordChannel) handleProtectedResync(i *discordgo.Interaction) {
	if i.Type != discordgo.InteractionApplicationCommand || i.Member == nil || i.Member.User == nil ||
		i.GuildID == "" || i.AppID != c.botUserID || i.ID == "" || i.Token == "" || c.session == nil {
		return
	}
	data, ok := i.Data.(discordgo.ApplicationCommandInteractionData)
	sender := i.Member.User
	if !ok || data.Name != "resync" || len(data.Options) != 0 || sender.Bot || !c.IsAllowed(sender.ID) {
		return
	}
	ctx, cancel := context.WithTimeout(c.getContext(), 20*time.Second)
	defer cancel()
	ack := resyncCall{method: http.MethodPost, endpoint: discordgo.EndpointInteractionResponse(i.ID, i.Token)}
	c.resyncMu.Lock()
	if c.resyncPending[sender.ID] {
		c.resyncMu.Unlock()
		_ = c.session.InteractionRespond(i, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral, Content: "Your workspace refresh is already running."},
		}, ack.withContext(ctx))
		return
	}
	if c.resyncPending == nil {
		c.resyncPending = make(map[string]bool)
	}
	c.resyncPending[sender.ID] = true
	c.resyncMu.Unlock()
	defer func() {
		c.resyncMu.Lock()
		delete(c.resyncPending, sender.ID)
		c.resyncMu.Unlock()
	}()
	if err := c.session.InteractionRespond(i, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
	}, ack.withContext(ctx)); err != nil {
		return
	}
	current, err := c.accessGate.Resync(ctx, sender.ID)
	reply := resyncCall{method: http.MethodPatch, endpoint: discordgo.EndpointInteractionResponseActions(i.AppID, i.Token)}
	unavailable := "Workspace access could not be refreshed. Please try again."
	content := unavailable
	if err == nil {
		content = c.describeResync(sender.ID, current)
		reply.senderID, reply.view = sender.ID, current
	}
	if _, err := c.session.InteractionResponseEdit(i, &discordgo.WebhookEdit{Content: &content}, reply.withContext(ctx)); err != nil {
		if errors.Is(err, workspaceaccess.ErrUnavailable) {
			reply.view = nil
			_, _ = c.session.InteractionResponseEdit(i, &discordgo.WebhookEdit{Content: &unavailable}, reply.withContext(ctx))
		}
		return
	}
	if current == nil {
		return
	}
	c.resyncMu.Lock()
	defer c.resyncMu.Unlock()
	if len(c.resyncViews) >= 1024 || c.resyncViews == nil {
		c.resyncViews = make(map[string]map[int64]struct{})
	}
	c.resyncViews[sender.ID] = current
}

func (c *DiscordChannel) describeResync(senderID string, current map[int64]struct{}) string {
	c.resyncMu.Lock()
	defer c.resyncMu.Unlock()
	previous, found := c.resyncViews[senderID]
	if !found {
		return fmt.Sprintf("Workspace access refreshed. You have access to %d workspaces.", len(current))
	}
	var added, removed int
	for id := range current {
		if _, exists := previous[id]; !exists {
			added++
		}
	}
	for id := range previous {
		if _, exists := current[id]; !exists {
			removed++
		}
	}
	return fmt.Sprintf("Workspace access refreshed. %d added, %d removed. You have access to %d workspaces.", added, removed, len(current))
}
