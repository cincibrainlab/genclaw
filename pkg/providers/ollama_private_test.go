//go:build unix

package providers

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrivateOllamaResponseBound(test *testing.T) {
	provider, err := NewPrivateOllamaProvider("invalid")
	if err == nil || provider != nil {
		test.Fatal("invalid private peer admitted")
	}
	private := &OllamaProvider{apiBase: "http://private-model", httpClient: &http.Client{Transport: privateBodyTransport{}}, privateResponseLimit: 1024}
	if _, err := private.Chat(test.Context(), nil, nil, "synthetic", nil); err == nil {
		test.Fatal("oversized private success body accepted")
	}
	public := &OllamaProvider{apiBase: "http://public-model", httpClient: private.httpClient}
	if response, err := public.Chat(test.Context(), nil, nil, "synthetic", nil); err != nil || len(response.Content) != 2048 {
		test.Fatal("public response behavior changed")
	}
}

type privateBodyTransport struct{}

func TestOllamaTerminalDoneProvenancePreservesGenericContent(test *testing.T) {
	for _, terminal := range []string{"", `,"done":false`, `,"done":null`, `,"done":true`} {
		response, err := parseOllamaChatResponse([]byte(`{"message":{"content":"generic"},"done_reason":"stop"` + terminal + `}`))
		if err != nil || response.Content != "generic" || response.FinishReason != "stop" || response.Diagnostics == nil {
			test.Fatal("generic parser behavior changed")
		}
		if response.Diagnostics.TerminalDone != (terminal == `,"done":true`) {
			test.Fatal("incorrect terminal provenance")
		}
	}
}

func (privateBodyTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"message":{"content":"` + strings.Repeat("a", 2048) + `"}}`)), Header: make(http.Header)}, nil
}

func TestPrivateOllamaExactUnixPeer(test *testing.T) {
	directory, err := os.MkdirTemp(".", ".private-model-")
	if err != nil {
		test.Fatal(err)
	}
	defer os.RemoveAll(directory)
	directory, err = filepath.Abs(directory)
	if err != nil {
		test.Fatal(err)
	}
	socket := filepath.Join(directory, "model.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		test.Fatal(err)
	}
	if os.Chmod(socket, 0600) != nil {
		test.Fatal("socket chmod")
	}
	requests := 0
	server := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests++
		if request.URL.Path != "/api/chat" || request.Header.Get("Authorization") != "" {
			test.Error("incorrect native private request")
		}
		if requests == 2 {
			writer.Header().Set("Location", "http://unapproved.invalid/api/chat")
			writer.WriteHeader(http.StatusTemporaryRedirect)
			return
		}
		io.WriteString(writer, `{"message":{"content":"synthetic response"},"done":true}`)
	})}
	go server.Serve(listener)
	defer server.Close()
	for _, environment := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		test.Setenv(environment, "http://unapproved.invalid")
	}
	provider, err := NewPrivateOllamaProvider(socket)
	if err != nil {
		test.Fatal(err)
	}
	if provider.privateResponseLimit != 128<<10 {
		test.Fatal("private constructor omitted response body bound")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	response, err := provider.Chat(ctx, nil, nil, "synthetic-model", nil)
	if err != nil || response.Content != "synthetic response" {
		test.Fatal("native Unix provider failed")
	}
	if _, err := provider.Chat(ctx, nil, nil, "synthetic-model", nil); err == nil || requests != 2 {
		test.Fatal("redirect escaped exact model peer")
	}
	server.Close()
	replacement, err := net.Listen("unix", socket)
	if err != nil {
		test.Fatal(err)
	}
	defer replacement.Close()
	if os.Chmod(socket, 0600) != nil {
		test.Fatal("socket chmod")
	}
	if _, err := provider.Chat(ctx, nil, nil, "synthetic-model", nil); err == nil {
		test.Fatal("replaced peer accepted")
	}
	if os.Chmod(directory, 0755) != nil {
		test.Fatal("directory chmod")
	}
	if _, err := NewPrivateOllamaProvider(socket); err == nil {
		test.Fatal("public model directory accepted")
	}
	for _, invalid := range []string{"", "http://localhost:11434", "relative.sock"} {
		if _, err := NewPrivateOllamaProvider(invalid); err == nil {
			test.Fatal("non-exact peer accepted")
		}
	}
}
