package channels

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestProtectedDiscordResyncKeepsResultsPrivateAndChecksRetry(t *testing.T) {
	revoked := discordPipelineAuthority(t)
	mb := bus.NewMessageBus()
	defer mb.Close()
	c, err := NewDiscordChannel(config.DiscordConfig{Token: "fixture-only"}, mb)
	if err != nil {
		t.Fatal(err)
	}
	c.botUserID = "77"
	var register, deferred, duplicate int
	var replies []string
	rateLimit := false
	var overlap func()
	c.session.Client.Transport.(*discordAccessTransport).base = accessWireRoundTripper(func(req *http.Request) (*http.Response, error) {
		status, response := http.StatusOK, "{}"
		switch {
		case req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/applications/77/commands"):
			var command discordgo.ApplicationCommand
			if json.NewDecoder(req.Body).Decode(&command) != nil || command.Name != "resync" {
				t.Error("unexpected command registration")
			}
			register++
		case req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/callback"):
			var body discordgo.InteractionResponse
			if json.NewDecoder(req.Body).Decode(&body) != nil || body.Data == nil || body.Data.Flags != discordgo.MessageFlagsEphemeral {
				t.Error("resync response was not deferred privately")
			} else if body.Type == discordgo.InteractionResponseDeferredChannelMessageWithSource {
				deferred++
			} else if body.Type == discordgo.InteractionResponseChannelMessageWithSource && strings.Contains(body.Data.Content, "already running") {
				duplicate++
			} else {
				t.Error("unexpected private callback")
			}
			status = http.StatusNoContent
		case req.Method == http.MethodPatch && strings.HasSuffix(req.URL.Path, "/messages/@original"):
			var body discordgo.WebhookEdit
			if json.NewDecoder(req.Body).Decode(&body) != nil || body.Content == nil {
				t.Error("missing resync content")
				break
			}
			replies = append(replies, *body.Content)
			if overlap != nil {
				call := overlap
				overlap = nil
				call()
			}
			if rateLimit {
				rateLimit = false
				revoked.Store(true)
				status, response = http.StatusTooManyRequests, `{"retry_after":0.001,"global":false}`
			}
		default:
			t.Error("unexpected unscoped wire request")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}},
			Body: io.NopCloser(strings.NewReader(response)), Request: req}, nil
	})
	if err := c.registerResync(t.Context()); err != nil || register != 1 {
		t.Fatal("protected registration failed", err)
	}
	invoke := func(id, sender, guild, cmd string) {
		c.handleInteractionCreate(nil, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
			ID: id, AppID: "77", Token: "fixture-interaction-token", GuildID: guild,
			Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Name: cmd},
			Member: &discordgo.Member{User: &discordgo.User{ID: sender}},
		}})
	}
	invoke("1", "11", "", "resync")
	invoke("2", "11", "22", "skill")
	if deferred != 0 || len(replies) != 0 {
		t.Fatal("unscoped interaction reached transport")
	}
	overlap = func() { invoke("8", "11", "22", "resync") }
	invoke("3", "11", "22", "resync")
	if deferred != 1 || duplicate != 1 || len(replies) != 1 || !strings.Contains(replies[0], "1 workspaces") {
		t.Fatal("allowed resync did not produce private view", deferred, replies)
	}
	revoked.Store(true)
	invoke("4", "11", "22", "resync")
	if len(replies) != 2 || !strings.Contains(replies[1], "1 removed") {
		t.Fatal("resync did not report changes for its sender", replies)
	}
	revoked.Store(false)
	rateLimit = true
	invoke("5", "11", "22", "resync")
	if len(replies) != 4 || !strings.Contains(replies[2], "1 added") || !strings.Contains(replies[3], "could not be refreshed") {
		t.Fatal("SDK retried a response after access changed", replies)
	}
	invoke("6", "11", "22", "resync")
	if len(replies) != 5 || !strings.Contains(replies[4], "0 added, 0 removed") {
		t.Fatal("failed send advanced the sender's last successful view", replies)
	}
}
