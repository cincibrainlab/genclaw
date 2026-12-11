package tools

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

type confirmationTransport struct {
	request func(*http.Request) (*http.Response, error)
}

func (transport confirmationTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport.request(request)
}

func confirmationFixture(test *testing.T, payload string) (*DatasetConfirmations, workspaceaccess.Identity, string, *int) {
	test.Helper()
	identity := workspaceaccess.Identity{SenderID: "11", GuildID: "22", ChannelID: "33", WorkspaceID: "repo-one"}
	manager := &DatasetConfirmations{
		policy: DatasetDownloadPolicy{MaxBytes: 16, ReserveBytes: 8, MaxConcurrent: 1, ConfirmationTTL: time.Minute, InactivityTimeout: time.Second, OverallTimeout: time.Second},
		authorize: func(_ context.Context, supplied workspaceaccess.Identity) (workspaceaccess.Identity, error) {
			if supplied != identity {
				return workspaceaccess.Identity{}, ErrDatasetDenied
			}
			return identity, nil
		},
		pending:   make(map[string]datasetPending),
		available: func(*os.File) (uint64, error) { return 1024, nil },
	}
	calls := new(int)
	manager.client = &http.Client{Transport: confirmationTransport{request: func(request *http.Request) (*http.Response, error) {
		*calls++
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(payload)), ContentLength: int64(len(payload)), Request: request}, nil
	}}}
	workspace, err := filepath.EvalSymlinks(test.TempDir())
	if err != nil {
		test.Fatal(err)
	}
	return manager, identity, workspace, calls
}

func TestDatasetConfirmationRequiresMatchingUserAndSingleUse(test *testing.T) {
	manager, identity, workspace, calls := confirmationFixture(test, "abc")
	proposal, err := manager.Propose(test.Context(), identity, workspace, "https://example.org/data", "data.csv", "", nil)
	if err != nil || *calls != 0 {
		test.Fatalf("proposal contacted network or failed: %v", err)
	}
	wrong := identity
	wrong.SenderID = "44"
	if _, err := manager.Confirm(test.Context(), wrong, proposal.Token); err == nil || *calls != 0 {
		test.Fatal("wrong user started a download")
	}
	receipt, err := manager.Confirm(test.Context(), identity, proposal.Token)
	if err != nil || receipt.Bytes != 3 || receipt.RelativePath != "data.csv" || *calls != 1 {
		test.Fatalf("confirmed download failed: %+v %v", receipt, err)
	}
	data, err := os.ReadFile(filepath.Join(workspace, "data.csv"))
	if err != nil || string(data) != "abc" {
		test.Fatal("dataset was not saved in the usual workspace")
	}
	if _, err := manager.Confirm(test.Context(), identity, proposal.Token); err == nil || *calls != 1 {
		test.Fatal("confirmation replay started a download")
	}
}

func TestDatasetConfirmationFailureCleanup(test *testing.T) {
	for _, scenario := range []string{"oversize", "checksum", "reserve", "existing", "cancelled"} {
		test.Run(scenario, func(test *testing.T) {
			manager, identity, workspace, _ := confirmationFixture(test, "abc")
			checksum := ""
			if scenario == "checksum" {
				checksum = strings.Repeat("0", 64)
			}
			proposal, err := manager.Propose(test.Context(), identity, workspace, "https://example.org/data", "data.csv", checksum, nil)
			if err != nil {
				test.Fatal(err)
			}
			if scenario == "oversize" {
				manager.policy.MaxBytes = 2
			}
			if scenario == "reserve" {
				manager.available = func(*os.File) (uint64, error) { return 1, nil }
			}
			if scenario == "existing" {
				if err := os.WriteFile(filepath.Join(workspace, "data.csv"), []byte("original"), 0600); err != nil {
					test.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(test.Context())
			defer cancel()
			if scenario == "cancelled" {
				cancel()
			}
			if _, err := manager.Confirm(ctx, identity, proposal.Token); err == nil {
				test.Fatal("unsafe download succeeded")
			}
			entries, err := os.ReadDir(workspace)
			if err != nil {
				test.Fatal(err)
			}
			for _, entry := range entries {
				if scenario != "existing" || entry.Name() != "data.csv" {
					test.Fatal("failed transfer retained a partial or published file")
				}
			}
		})
	}
}

func TestDatasetConfirmationConcurrencyAndExpiry(test *testing.T) {
	manager, identity, workspace, _ := confirmationFixture(test, "abc")
	proposal, err := manager.Propose(test.Context(), identity, workspace, "https://example.org/data", "data.csv", "", nil)
	if err != nil {
		test.Fatal(err)
	}
	manager.active = manager.policy.MaxConcurrent
	if _, err := manager.Confirm(test.Context(), identity, proposal.Token); err == nil {
		test.Fatal("concurrent limit ignored")
	}
	manager.active = 0
	pending := manager.pending[proposal.Token]
	pending.proposal.Expires = time.Now().Add(-time.Second)
	manager.pending[proposal.Token] = pending
	if _, err := manager.Confirm(test.Context(), identity, proposal.Token); err == nil {
		test.Fatal("expired confirmation accepted")
	}
}

func TestDatasetConfirmationPinsWorkspace(test *testing.T) {
	manager, identity, workspace, calls := confirmationFixture(test, "abc")
	proposal, err := manager.Propose(test.Context(), identity, workspace, "https://example.org/data", "data.csv", "", nil)
	if err != nil {
		test.Fatal(err)
	}
	if err := os.Rename(workspace, workspace+"-old"); err != nil {
		test.Fatal(err)
	}
	test.Cleanup(func() { os.RemoveAll(workspace + "-old") })
	if err := os.Mkdir(workspace, 0700); err != nil {
		test.Fatal(err)
	}
	if _, err := manager.Confirm(test.Context(), identity, proposal.Token); err == nil || *calls != 0 {
		test.Fatal("changed workspace accepted")
	}
}
