package workspaceaccess

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type bindingTransport struct{}

func (bindingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"workspace_id":"repository-456","text":"SYNTHETIC_OTHER_WORKSPACE"}`)), Header: make(http.Header)}, nil
}

func TestHTTP200WrongWorkspaceReturnsNoText(t *testing.T) {
	gate := &Gate{client: &http.Client{Transport: bindingTransport{}}}
	identity := Identity{SenderID: "11", GuildID: "22", ChannelID: "33", WorkspaceID: "repository-123"}
	text, err := gate.ReadFile(context.Background(), identity, "input.txt")
	if err == nil || text != "" {
		t.Fatalf("wrong binding returned text %q, error %v", text, err)
	}
	bound, err := gate.Authorize(context.Background(), identity)
	if err == nil || bound != (Identity{}) {
		t.Fatalf("wrong binding authorized %+v, error %v", bound, err)
	}
}
