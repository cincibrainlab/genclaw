//go:build unix

package tools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestNativeMCPJobAdmissionAndCancellation(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "genclaw-launcher-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "job.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := os.Chmod(socket, 0600); err != nil {
		t.Fatal(err)
	}
	control := base64.RawURLEncoding.EncodeToString([]byte("01234567890123456789012345678901"))
	capability := base64.RawURLEncoding.EncodeToString([]byte("abcdefghijabcdefghijabcdefghijab"))
	var admitted, cancelled string
	var admissionExpiry int64
	var rejectCancel atomic.Bool
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+control {
			t.Error("wrong control authentication")
		}
		var input struct {
			JobID      string `json:"job_id"`
			FluxUser   string `json:"flux_user"`
			PersonalDM bool   `json:"personal_dm"`
			ExpiresAt  int64  `json:"expires_at"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
		}
		switch r.URL.Path {
		case "/v1/jobs":
			if input.FluxUser != "user" || !input.PersonalDM || input.ExpiresAt <= time.Now().Unix() || input.ExpiresAt > time.Now().Add(time.Hour).Unix() {
				t.Error("invalid job attestation")
			}
			admitted = input.JobID
			admissionExpiry = input.ExpiresAt
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]string{"capability": capability})
		case "/v1/jobs/cancel":
			if input.ExpiresAt != admissionExpiry {
				t.Error("cancellation did not preserve admission expiry")
			}
			cancelled = input.JobID
			if rejectCancel.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Error("unexpected endpoint")
		}
	})}
	go server.Serve(listener)
	defer server.Close()
	ctx := prototypeDM(nil, &discordgo.Channel{ID: "dm", Type: discordgo.ChannelTypeDM, Recipients: []*discordgo.User{{ID: "user"}}})
	marker := errors.New("callback failed")
	err = withNativeMCPJob(ctx, "http://127.0.0.1:1234/mcp", socket, control, func(context.Context, *nativeMCPPrototype) error { return marker })
	if err == nil || errors.Is(err, marker) || admitted == "" || cancelled != admitted {
		t.Fatalf("admission/cancellation failed: %v", err)
	}
	jobCtx, stop := context.WithCancel(ctx)
	admitted, cancelled = "", ""
	err = withNativeMCPJob(jobCtx, "http://127.0.0.1:1234/mcp", socket, control, func(context.Context, *nativeMCPPrototype) error {
		stop()
		return context.Canceled
	})
	if err == nil || admitted == "" || cancelled != admitted {
		t.Fatal("cancelled execution did not revoke the job")
	}
	rejectCancel.Store(true)
	if err := withNativeMCPJob(ctx, "http://127.0.0.1:1234/mcp", socket, control, func(context.Context, *nativeMCPPrototype) error { return nil }); err == nil {
		t.Fatal("unconfirmed cancellation accepted")
	}
	admitted, cancelled = "", ""
	if err := withNativeMCPJob(context.Background(), "http://127.0.0.1:1234/mcp", socket, control, func(context.Context, *nativeMCPPrototype) error { t.Error("callback invoked"); return nil }); err == nil {
		t.Fatal("missing identity accepted")
	}
	if admitted != "" || cancelled != "" {
		t.Fatal("missing identity reached connector")
	}
}
