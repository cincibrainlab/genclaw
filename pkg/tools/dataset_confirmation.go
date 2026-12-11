package tools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

var ErrDatasetDenied = errors.New("dataset download unavailable or not authorized")

type DatasetDownloadPolicy struct {
	MaxBytes          int64
	ReserveBytes      int64
	MaxConcurrent     int
	ConfirmationTTL   time.Duration
	InactivityTimeout time.Duration
	OverallTimeout    time.Duration
}

type DatasetProposal struct {
	Token         string
	URL           string
	Filename      string
	MaxBytes      int64
	ExpectedBytes *int64
	SHA256        string
	Expires       time.Time
}

type datasetPending struct {
	proposal  DatasetProposal
	identity  workspaceaccess.Identity
	workspace string
	rootInfo  os.FileInfo
}

type DatasetConfirmations struct {
	mu        sync.Mutex
	policy    DatasetDownloadPolicy
	authorize func(context.Context, workspaceaccess.Identity) (workspaceaccess.Identity, error)
	pending   map[string]datasetPending
	active    int
	reserved  int64
	client    *http.Client
	available func(*os.File) (uint64, error)
}

func NewDatasetConfirmations(policy DatasetDownloadPolicy, gate *workspaceaccess.Gate) (*DatasetConfirmations, error) {
	if gate == nil || policy.MaxBytes <= 0 || policy.ReserveBytes < 0 || policy.MaxConcurrent <= 0 || policy.ConfirmationTTL <= 0 || policy.InactivityTimeout <= 0 || policy.OverallTimeout <= 0 {
		return nil, ErrDatasetDenied
	}
	return &DatasetConfirmations{policy: policy, authorize: gate.Authorize, pending: make(map[string]datasetPending), client: newDatasetClient(), available: datasetAvailableBytes}, nil
}

func (manager *DatasetConfirmations) Propose(ctx context.Context, identity workspaceaccess.Identity, workspace, source, filename, checksum string, expected *int64) (DatasetProposal, error) {
	parsed, err := url.Parse(source)
	if err != nil || len(source) > 8192 || parsed.Scheme != "https" || parsed.Fragment != "" || validateWebFetchURL(parsed) != nil || filename == "" || filename == "." || filename == ".." || filepath.Base(filename) != filename || strings.ContainsAny(filename, "/\\\x00\r\n") || strings.HasPrefix(filename, ".dataset-") {
		return DatasetProposal{}, ErrDatasetDenied
	}
	if checksum != "" {
		decoded, err := hex.DecodeString(checksum)
		if err != nil || len(decoded) != 32 {
			return DatasetProposal{}, ErrDatasetDenied
		}
	}
	if expected != nil && (*expected < 0 || *expected > manager.policy.MaxBytes) {
		return DatasetProposal{}, ErrDatasetDenied
	}
	bound, err := manager.authorize(ctx, identity)
	if err != nil || bound != identity || bound.WorkspaceID == "" || !filepath.IsAbs(workspace) {
		return DatasetProposal{}, ErrDatasetDenied
	}
	canonical, err := filepath.EvalSymlinks(workspace)
	if err != nil || canonical != filepath.Clean(workspace) {
		return DatasetProposal{}, ErrDatasetDenied
	}
	rootInfo, err := os.Stat(workspace)
	if err != nil || !rootInfo.IsDir() || ctx.Err() != nil {
		return DatasetProposal{}, ErrDatasetDenied
	}
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return DatasetProposal{}, ErrDatasetDenied
	}
	proposal := DatasetProposal{Token: hex.EncodeToString(random), URL: source, Filename: filename, MaxBytes: manager.policy.MaxBytes, SHA256: strings.ToLower(checksum), Expires: time.Now().Add(manager.policy.ConfirmationTTL)}
	if expected != nil {
		value := *expected
		proposal.ExpectedBytes = &value
	}
	manager.mu.Lock()
	defer manager.mu.Unlock()
	for token, pending := range manager.pending {
		if !time.Now().Before(pending.proposal.Expires) {
			delete(manager.pending, token)
		}
	}
	if len(manager.pending) >= 128 {
		return DatasetProposal{}, ErrDatasetDenied
	}
	stored := proposal
	if proposal.ExpectedBytes != nil {
		value := *proposal.ExpectedBytes
		stored.ExpectedBytes = &value
	}
	manager.pending[proposal.Token] = datasetPending{proposal: stored, identity: identity, workspace: workspace, rootInfo: rootInfo}
	return proposal, nil
}

func (manager *DatasetConfirmations) Confirm(ctx context.Context, identity workspaceaccess.Identity, token string) (receipt DownloadReceipt, failure error) {
	failure = ErrDatasetDenied
	bound, err := manager.authorize(ctx, identity)
	if err != nil || bound != identity || ctx.Err() != nil {
		return receipt, failure
	}
	manager.mu.Lock()
	pending, exists := manager.pending[token]
	if !exists || pending.identity != identity || !time.Now().Before(pending.proposal.Expires) || manager.active >= manager.policy.MaxConcurrent {
		manager.mu.Unlock()
		return receipt, failure
	}
	delete(manager.pending, token)
	manager.active++
	manager.mu.Unlock()
	defer func() { manager.mu.Lock(); manager.active--; manager.mu.Unlock() }()
	root, err := os.OpenRoot(pending.workspace)
	if err != nil {
		return receipt, failure
	}
	defer root.Close()
	directory, err := root.Open(".")
	if err != nil {
		return receipt, failure
	}
	defer directory.Close()
	openedInfo, err := directory.Stat()
	if err != nil || !os.SameFile(openedInfo, pending.rootInfo) {
		return receipt, failure
	}
	manager.mu.Lock()
	available, err := manager.available(directory)
	needed := uint64(manager.policy.MaxBytes) + uint64(manager.policy.ReserveBytes)
	if err != nil || available < needed || uint64(manager.reserved) > available-needed || manager.reserved > int64(^uint64(0)>>1)-manager.policy.MaxBytes {
		manager.mu.Unlock()
		return receipt, failure
	}
	manager.reserved += manager.policy.MaxBytes
	manager.mu.Unlock()
	defer func() { manager.mu.Lock(); manager.reserved -= manager.policy.MaxBytes; manager.mu.Unlock() }()
	if _, err := root.Lstat(pending.proposal.Filename); !os.IsNotExist(err) {
		return receipt, failure
	}
	part := ".dataset-" + token + ".part"
	file, err := root.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return receipt, failure
	}
	defer func() {
		file.Close()
		if err := root.Remove(part); err != nil && !os.IsNotExist(err) {
			failure = ErrDatasetDenied
		}
	}()
	transferContext, cancel := context.WithTimeout(ctx, manager.policy.OverallTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(transferContext, http.MethodGet, pending.proposal.URL, nil)
	if err != nil {
		return receipt, failure
	}
	response, err := manager.client.Do(request)
	if err != nil {
		return receipt, failure
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || (response.Header.Get("Content-Encoding") != "" && response.Header.Get("Content-Encoding") != "identity") || response.ContentLength > manager.policy.MaxBytes {
		return receipt, failure
	}
	writer := datasetReserveWriter{file: file, directory: directory, available: manager.available, reserve: uint64(manager.policy.ReserveBytes)}
	result, err := streamDataset(transferContext, writer, response.Body, manager.policy.MaxBytes, manager.policy.InactivityTimeout, manager.policy.OverallTimeout)
	if err != nil || (pending.proposal.ExpectedBytes != nil && result.Bytes != *pending.proposal.ExpectedBytes) || (response.ContentLength >= 0 && result.Bytes != response.ContentLength) || (pending.proposal.SHA256 != "" && result.SHA256 != pending.proposal.SHA256) {
		return receipt, failure
	}
	current, err := manager.authorize(transferContext, identity)
	if err != nil || current != identity || transferContext.Err() != nil || file.Sync() != nil || file.Close() != nil {
		return receipt, failure
	}
	if err := root.Link(part, pending.proposal.Filename); err != nil {
		return receipt, failure
	}
	result.RelativePath = pending.proposal.Filename
	return result, nil
}

type datasetReserveWriter struct {
	file      io.Writer
	directory *os.File
	available func(*os.File) (uint64, error)
	reserve   uint64
}

func (writer datasetReserveWriter) Write(payload []byte) (int, error) {
	available, err := writer.available(writer.directory)
	if err != nil || available < writer.reserve || uint64(len(payload)) > available-writer.reserve {
		return 0, ErrDatasetDenied
	}
	return writer.file.Write(payload)
}
