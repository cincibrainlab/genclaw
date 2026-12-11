package channels

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

type operationalAlertTransport struct {
	handle func(*http.Request) (*http.Response, error)
}

func (transport operationalAlertTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport.handle(request)
}

func TestOperationalAlertHTTPBoundary(test *testing.T) {
	channel := newTestDiscordChannel()
	defer channel.bus.Close()
	session, err := discordgo.New("Bot synthetic-token")
	if err != nil {
		test.Fatal(err)
	}
	channel.session = session
	called := false
	session.Client = &http.Client{Transport: operationalAlertTransport{handle: func(request *http.Request) (*http.Response, error) {
		called = true
		if request.Method != http.MethodPost || !strings.HasSuffix(request.URL.Path, "/channels/123/messages") {
			test.Fatal("incorrect alert destination")
		}
		var payload map[string]any
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			test.Fatal(err)
		}
		mentions, ok := payload["allowed_mentions"].(map[string]any)
		if !ok || payload["content"] != "Synthetic operational alert" || len(mentions) == 0 {
			test.Fatalf("missing bounded payload or mention policy: %v", payload)
		}
		for _, field := range []string{"parse", "users", "roles"} {
			if value := mentions[field]; value != nil {
				items, valid := value.([]any)
				if !valid || len(items) != 0 {
					test.Fatalf("alert permits mentions through %s", field)
				}
			}
		}
		if value := mentions["replied_user"]; value != nil && value != false {
			test.Fatal("alert permits reply mentions")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"id":"456","channel_id":"123","content":"Synthetic operational alert"}`)), Request: request}, nil
	}}}
	if err := channel.SendOperationalAlert(test.Context(), "123", "Synthetic operational alert"); err != nil || !called {
		test.Fatalf("sender failed: %v", err)
	}
}

func TestOperationalAlertHTTPCancellation(test *testing.T) {
	channel := newTestDiscordChannel()
	defer channel.bus.Close()
	session, err := discordgo.New("Bot synthetic-token")
	if err != nil {
		test.Fatal(err)
	}
	channel.session = session
	session.Client = &http.Client{Transport: operationalAlertTransport{handle: func(request *http.Request) (*http.Response, error) {
		<-request.Context().Done()
		return nil, request.Context().Err()
	}}}
	ctx, cancel := context.WithTimeout(test.Context(), 10*time.Millisecond)
	defer cancel()
	if err := channel.SendOperationalAlert(ctx, "123", "Synthetic operational alert"); err == nil {
		test.Fatal("blocked HTTP delivery ignored cancellation")
	}
}
