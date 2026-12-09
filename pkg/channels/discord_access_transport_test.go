package channels

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bwmarrin/discordgo"
	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

type accessWireRoundTripper func(*http.Request) (*http.Response, error)

func (f accessWireRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProtectedDiscordChecksActualSDKRequestsAndRetries(t *testing.T) {
	for _, mode := range []string{"allowed", "revoke after 429"} {
		t.Run(mode, func(t *testing.T) {
			revoked := discordPipelineAuthority(t)
			mb := bus.NewMessageBus()
			defer mb.Close()
			channel, err := NewDiscordChannel(config.DiscordConfig{Token: "fixture-only"}, mb)
			if err != nil {
				t.Fatal(err)
			}
			channel.setRunning(true)
			var attempts atomic.Int32
			channel.session.Client.Transport.(*discordAccessTransport).base = accessWireRoundTripper(func(req *http.Request) (*http.Response, error) {
				attempt := attempts.Add(1)
				status, body := http.StatusOK, `{"id":"91","channel_id":"33","content":"reply"}`
				if mode == "revoke after 429" && attempt == 1 {
					status, body = http.StatusTooManyRequests, `{"retry_after":0.001,"global":false}`
					revoked.Store(true)
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
			})
			identity := workspaceaccess.Identity{SenderID: "11", GuildID: "22", ChannelID: "33", WorkspaceID: "repo-one"}
			msg := bus.OutboundMessage{Channel: "discord", ChatID: "33", Content: "reply", WorkspaceIdentity: &identity}
			err = channel.Send(t.Context(), msg)
			if mode == "revoke after 429" {
				if !errors.Is(err, workspaceaccess.ErrUnavailable) || attempts.Load() != 1 {
					t.Fatal("SDK retried onto the wire after revocation", err, attempts.Load())
				}
			} else {
				if err != nil || attempts.Load() != 1 {
					t.Fatal("allowed SDK send failed", err, attempts.Load())
				}
				if _, err := channel.SendOrEditProgress(t.Context(), "33", "91", msg); err != nil || attempts.Load() != 2 {
					t.Fatal("scoped progress edit failed", err, attempts.Load())
				}
			}
			before := attempts.Load()
			// A raw SDK caller cannot skip the trusted bus identity.
			if _, err := channel.session.ChannelMessageSendComplex("33", &discordgo.MessageSend{Content: "unscoped"}); !errors.Is(err, workspaceaccess.ErrUnavailable) || attempts.Load() != before {
				t.Fatal("unscoped SDK request escaped", err)
			}
			revoked.Store(false)
			msg.Attachments = []bus.OutboundAttachment{{Path: "/unbound/local/file.txt"}}
			if err := channel.Send(t.Context(), msg); !errors.Is(err, workspaceaccess.ErrUnavailable) || attempts.Load() != before {
				t.Fatal("route authorization allowed reading a local attachment", err)
			}
		})
	}
}
