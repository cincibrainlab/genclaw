package tools

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestDatasetAdmissionDisabled(t *testing.T) {
	for _, grant := range []string{"", "opaque-grant", "https://example.org/phi"} {
		if _, err := RedeemDatasetGrant(context.Background(), grant); !errors.Is(err, ErrDatasetAdmissionDisabled) {
			t.Fatalf("unsafe admission: %v", err)
		}
	}
}
func TestDatasetCopyLimit(t *testing.T) {
	for _, input := range []string{"abc", "abcd"} {
		var output strings.Builder
		receipt, err := copyDataset(context.Background(), &output, strings.NewReader(input), 3)
		if output.String() != "abc" || receipt.Bytes != 3 {
			t.Fatalf("unbounded write: %q %+v", output.String(), receipt)
		}
		if (err != nil) != (len(input) > 3) {
			t.Fatalf("limit error: %v", err)
		}
	}
}

type datasetGeneratedReader struct{ remaining int64 }

func (reader *datasetGeneratedReader) Read(buffer []byte) (int, error) {
	if reader.remaining == 0 {
		return 0, io.EOF
	}
	count := int64(len(buffer))
	if count > reader.remaining {
		count = reader.remaining
	}
	clear(buffer[:int(count)])
	reader.remaining -= count
	return int(count), nil
}
func TestDatasetGeneratedOver4GiB(t *testing.T) {
	const size = int64(4<<30) + 1
	receipt, err := copyDataset(context.Background(), io.Discard, &datasetGeneratedReader{size}, size)
	if err != nil || receipt.Bytes != size || len(receipt.SHA256) != 64 {
		t.Fatalf("large stream: %+v %v", receipt, err)
	}
}
func TestDatasetCopyCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var output strings.Builder
	_, err := copyDataset(ctx, &output, strings.NewReader("secret"), 6)
	if !errors.Is(err, context.Canceled) || output.Len() != 0 {
		t.Fatalf("cancel wrote payload: %v", err)
	}
}
func TestDatasetTransport(t *testing.T) {
	client := newDatasetClient()
	if client.Timeout != 0 || client.Jar != nil {
		t.Fatal("page timeout or ambient cookies inherited")
	}
}

func TestDatasetStalledReadInterrupted(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	started := time.Now()
	_, err := streamDataset(context.Background(), io.Discard, reader, 3, 10*time.Millisecond, time.Second)
	if err == nil || time.Since(started) > time.Second {
		t.Fatalf("stalled read was not interrupted: %v", err)
	}
}

func TestDatasetOverallDeadline(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	started := time.Now()
	_, err := streamDataset(context.Background(), io.Discard, reader, 3, time.Second, 10*time.Millisecond)
	if err == nil || time.Since(started) > time.Second {
		t.Fatalf("overall deadline ignored: %v", err)
	}
}

func TestDatasetTransportRedirects(t *testing.T) {
	client := newDatasetClient()
	transport := client.Transport.(*http.Transport)
	if transport.Proxy != nil || transport.DialTLSContext != nil || !transport.DisableCompression {
		t.Fatal("ambient transport authority")
	}
	previous, _ := http.NewRequest("GET", "https://example.org", nil)
	for _, target := range []string{"http://example.org", "https://127.0.0.1", "https://user:pass@example.org"} {
		request, _ := http.NewRequest("GET", target, nil)
		if err := client.CheckRedirect(request, []*http.Request{previous}); err == nil {
			t.Fatalf("redirect accepted: %s", target)
		}
	}
	request, _ := http.NewRequest("GET", "https://example.net", nil)
	request.Header.Set("Authorization", "secret")
	request.Header.Set("Cookie", "secret")
	if err := client.CheckRedirect(request, []*http.Request{previous}); err != nil || request.Header.Get("Authorization") != "" || request.Header.Get("Cookie") != "" {
		t.Fatal("credential forwarding")
	}
}

type datasetBrokenWriter struct{}

func (datasetBrokenWriter) Write(payload []byte) (int, error) {
	return 0, errors.New("sensitive storage details")
}

func TestDatasetStorageErrorSanitized(t *testing.T) {
	receipt, err := copyDataset(context.Background(), datasetBrokenWriter{}, strings.NewReader("abc"), 3)
	if err == nil || strings.Contains(err.Error(), "sensitive") || receipt.Bytes != 0 || receipt.SHA256 != "" {
		t.Fatalf("unsafe failure receipt: %+v %v", receipt, err)
	}
}

func TestDatasetHashRepresentation(t *testing.T) {
	receipt, err := copyDataset(context.Background(), io.Discard, strings.NewReader("abc"), 3)
	if err != nil || receipt.SHA256 != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("wrong written-byte hash: %+v %v", receipt, err)
	}
}
