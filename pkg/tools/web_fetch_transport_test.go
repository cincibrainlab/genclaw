package tools

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestWebFetchDestinationPolicy(t *testing.T) {
	for _, tc := range []struct {
		ip      string
		allowed bool
	}{
		{"93.184.216.34", true},
		{"2606:4700::1111", true},
		{"127.0.0.1", false},
		{"10.0.0.1", false},
		{"100.64.0.1", false},
		{"169.254.1.1", false},
		{"::1", false},
		{"fc00::1", false},
		{"fe80::1", false},
		{"::ffff:10.0.0.1", false},
	} {
		if got := isPublicWebFetchAddress(netip.MustParseAddr(tc.ip)); got != tc.allowed {
			t.Errorf("%s allowed = %v, want %v", tc.ip, got, tc.allowed)
		}
	}
}

func TestWebFetchDialUsesOnlyValidatedAddresses(t *testing.T) {
	public := netip.MustParseAddr("93.184.216.34")
	private := netip.MustParseAddr("10.0.0.1")
	var answers []netip.Addr
	var dialed []string
	stubDialError := errors.New("fixture dial stopped")
	dial := webFetchDialer(
		func(context.Context, string, string) ([]netip.Addr, error) { return answers, nil },
		func(_ context.Context, _, address string) (net.Conn, error) {
			dialed = append(dialed, address)
			return nil, stubDialError
		},
	)

	answers = []netip.Addr{public}
	if _, err := dial(context.Background(), "tcp", "fixture.example:443"); !errors.Is(err, stubDialError) {
		t.Fatalf("expected the simulated dial error, got %v", err)
	}
	if len(dialed) != 1 || dialed[0] != "93.184.216.34:443" {
		t.Fatalf("dial did not pin the resolved address: %v", dialed)
	}

	answers = []netip.Addr{public, private}
	if _, err := dial(context.Background(), "tcp", "fixture.example:443"); !errors.Is(err, errWebFetchDestination) {
		t.Fatalf("mixed result must be denied, got %v", err)
	}
	answers = []netip.Addr{private}
	if _, err := dial(context.Background(), "tcp", "fixture.example:443"); !errors.Is(err, errWebFetchDestination) {
		t.Fatalf("changed DNS answer must be denied, got %v", err)
	}
	if len(dialed) != 1 {
		t.Fatalf("denied DNS answers reached the dialer: %v", dialed)
	}
}

func TestWebFetchRedirectPolicy(t *testing.T) {
	client := newWebFetchClient()
	source := &http.Request{URL: &url.URL{Scheme: "https", Host: "fixture.example"}}
	target := &http.Request{URL: &url.URL{Scheme: "https", Host: "10.0.0.1"}}
	if err := client.CheckRedirect(target, []*http.Request{source}); !errors.Is(err, errWebFetchDestination) {
		t.Fatalf("expected denied redirect destination, got %v", err)
	}
	target.URL.Host = "next.example"
	if err := client.CheckRedirect(target, []*http.Request{source}); err != nil {
		t.Fatalf("public redirect rejected: %v", err)
	}
}

func TestWebFetchResponseBudget(t *testing.T) {
	for _, mode := range []string{"content-length", "chunked", "gzip"} {
		t.Run(mode, func(t *testing.T) {
			block := strings.Repeat("x", 64*1024)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				var bodyWriter io.Writer = w
				switch mode {
				case "content-length":
					w.Header().Set("Content-Length", fmt.Sprint(webFetchMaxBodyBytes+len(block)))
				case "chunked":
					w.(http.Flusher).Flush()
				case "gzip":
					w.Header().Set("Content-Encoding", "gzip")
					compressed := gzip.NewWriter(w)
					defer compressed.Close()
					bodyWriter = compressed
				}
				for sent := 0; sent <= webFetchMaxBodyBytes; sent += len(block) {
					if _, err := io.WriteString(bodyWriter, block); err != nil {
						return
					}
				}
			}))
			defer server.Close()
			tool, fixtureURL := webFetchFixture(server, 50000)
			result := tool.Execute(context.Background(), map[string]any{"url": fixtureURL, "maxChars": float64(1e9)})
			if !result.IsError || !strings.Contains(result.ForLLM, "response limit") {
				t.Fatalf("oversized fixture should hit the response limit: %s", result.ForLLM)
			}
		})
	}
}

func TestWebFetchCanceledResolutionDoesNotDial(t *testing.T) {
	dial := webFetchDialer(
		func(ctx context.Context, _, _ string) ([]netip.Addr, error) { return nil, ctx.Err() },
		func(context.Context, string, string) (net.Conn, error) {
			t.Fatal("canceled resolution reached the dialer")
			return nil, nil
		},
	)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := dial(ctx, "tcp", "fixture.example:443"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled, got %v", err)
	}
}
