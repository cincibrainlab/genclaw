package providers

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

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
