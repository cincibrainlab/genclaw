package datasettransfer

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

var ErrDenied = errors.New("dataset transfer denied")

type CatalogEntry struct {
	Version     string
	SourceURL   string
	Destination string
	MaxBytes    int64
	SHA256      string
	Inactivity  time.Duration
	Overall     time.Duration
}

type Grant struct {
	Identity  workspaceaccess.Identity
	Job       string
	CatalogID string
	Entry     CatalogEntry
	Expires   time.Time
	State     string
}

type Authority struct {
	policyDigest []byte
	operation    sync.Mutex
	root         *os.Root
	gate         *workspaceaccess.Gate
	catalog      map[string]CatalogEntry
	ceiling      int64
	reserve      int64
	protection   *authorityProtection
}

func NewAuthority(directory string, gate *workspaceaccess.Gate, catalog map[string]CatalogEntry, ceiling, reserve int64) (*Authority, error) {
	if gate == nil || ceiling <= 0 || reserve < 0 || reserve >= ceiling {
		return nil, ErrDenied
	}
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return nil, ErrDenied
	}
	protection, err := protectAuthority(directory)
	if err != nil {
		return nil, ErrDenied
	}
	owned := false
	defer func() {
		if !owned {
			protection.close()
		}
	}()
	root, err := protection.openRoot()
	if err != nil {
		return nil, ErrDenied
	}
	defer func() {
		if !owned {
			root.Close()
		}
	}()
	entries := make(map[string]CatalogEntry, len(catalog))
	for id, entry := range catalog {
		parsed, err := url.Parse(entry.SourceURL)
		if id == "" || entry.Version == "" || err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" || !safeName(entry.Destination) || entry.MaxBytes <= 0 || entry.MaxBytes > ceiling-reserve || entry.Inactivity <= 0 || entry.Overall <= 0 {
			return nil, ErrDenied
		}
		if entry.SHA256 != "" {
			decoded, err := hex.DecodeString(entry.SHA256)
			if err != nil || len(decoded) != 32 {
				return nil, ErrDenied
			}
		}
		entries[id] = entry
	}
	authority := &Authority{root: root, gate: gate, catalog: entries, ceiling: ceiling, reserve: reserve, protection: protection}
	policy, _ := json.Marshal(struct {
		Catalog          map[string]CatalogEntry
		Ceiling, Reserve int64
	}{entries, ceiling, reserve})
	digest := sha256.Sum256(policy)
	if !protection.policyMatches(digest) {
		return nil, ErrDenied
	}
	authority.policyDigest = append([]byte(nil), digest[:]...)
	err = authority.locked(func() error {
		existing, readErr := root.ReadFile("policy")
		if readErr != nil || !bytes.Equal(existing, digest[:]) {
			return ErrDenied
		}
		return nil
	})

	if err != nil {
		return nil, ErrDenied
	}
	owned = true
	return authority, nil
}

func safeName(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name && !strings.ContainsAny(name, "/\\\x00\r\n")
}
func (authority *Authority) Close() error {
	if authority.protection != nil {
		authority.protection.close()
	}
	return authority.root.Close()
}

func (authority *Authority) Issue(ctx context.Context, identity workspaceaccess.Identity, job, catalogID string, lifetime time.Duration) (string, error) {
	if identity.WorkspaceID == "" || !safeName(job) || lifetime <= 0 || lifetime > 15*time.Minute {
		return "", ErrDenied
	}
	verified, err := authority.gate.Authorize(ctx, identity)
	if err != nil || verified != identity {
		return "", ErrDenied
	}
	entry, ok := authority.catalog[catalogID]
	if !ok {
		return "", ErrDenied
	}
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return "", ErrDenied
	}
	id := hex.EncodeToString(token)
	grant := Grant{identity, job, catalogID, entry, time.Now().Add(lifetime), "issued"}
	err = authority.locked(func() error { return authority.write(id, grant, true) })
	if err != nil {
		return "", ErrDenied
	}
	return id, nil
}

func (authority *Authority) Claim(ctx context.Context, identity workspaceaccess.Identity, job, id string) (Grant, error) {
	var claimed Grant
	if identity.WorkspaceID == "" {
		return claimed, ErrDenied
	}
	verified, err := authority.gate.Authorize(ctx, identity)
	if err != nil || verified != identity {
		return claimed, ErrDenied
	}
	err = authority.lockedContext(ctx, func() error {
		if ctx.Err() != nil {
			return ErrDenied
		}
		verified, authErr := authority.gate.Authorize(ctx, identity)
		if authErr != nil || verified != identity || ctx.Err() != nil {
			return ErrDenied
		}
		grant, err := authority.read(id)
		if err != nil || grant.Identity != identity || grant.Job != job || grant.State != "issued" || authority.catalog[grant.CatalogID] != grant.Entry || !time.Now().Before(grant.Expires) {
			return ErrDenied
		}
		charged, err := authority.charged()
		if err != nil || charged > authority.ceiling-authority.reserve-grant.Entry.MaxBytes {
			return ErrDenied
		}
		if ctx.Err() != nil {
			return ErrDenied
		}
		grant.State = "claimed"
		if err := authority.write(id, grant, false); err != nil {
			return err
		}
		claimed = grant
		return nil
	})
	if err != nil {
		return Grant{}, ErrDenied
	}
	return claimed, nil
}

func (authority *Authority) Revoke(id string) error {
	return authority.locked(func() error {
		grant, err := authority.read(id)
		if err != nil {
			return ErrDenied
		}
		if grant.State == "issued" {
			grant.State = "revoked"
		}
		return authority.write(id, grant, false)
	})
}

func (authority *Authority) read(id string) (Grant, error) {
	var grant Grant
	decoded, err := hex.DecodeString(id)
	if err != nil || len(decoded) != 32 {
		return grant, ErrDenied
	}
	file, err := authority.root.Open(id + ".json")
	if err != nil {
		return grant, ErrDenied
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 16385))
	if err != nil || len(raw) > 16384 || json.Unmarshal(raw, &grant) != nil {
		return grant, ErrDenied
	}
	return grant, nil
}
func (authority *Authority) write(id string, grant Grant, exclusive bool) error {
	data, err := json.Marshal(grant)
	if err != nil {
		return ErrDenied
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	name := id + ".pending"
	file, err := authority.root.OpenFile(name, flags, 0600)
	if err != nil {
		return ErrDenied
	}
	defer file.Close()
	if _, err = file.Write(data); err != nil {
		return ErrDenied
	}
	if err = file.Sync(); err != nil {
		return ErrDenied
	}
	if err = file.Close(); err != nil {
		return ErrDenied
	}
	if exclusive {
		if _, err := authority.root.Stat(id + ".json"); !os.IsNotExist(err) {
			return ErrDenied
		}
	}
	if err = authority.root.Rename(name, id+".json"); err != nil {
		return ErrDenied
	}
	directory, err := authority.root.Open(".")
	if err != nil {
		return ErrDenied
	}
	defer directory.Close()
	return directory.Sync()
}
func (authority *Authority) charged() (int64, error) {
	directory, err := authority.root.Open(".")
	if err != nil {
		return 0, ErrDenied
	}
	defer directory.Close()
	names, err := directory.Readdirnames(-1)
	if err != nil {
		return 0, ErrDenied
	}
	var total int64
	for _, name := range names {
		if strings.HasSuffix(name, ".pending") {
			return 0, ErrDenied
		}
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		grant, err := authority.read(strings.TrimSuffix(name, ".json"))
		if err != nil {
			return 0, ErrDenied
		}
		if grant.State == "claimed" {
			if grant.Entry.MaxBytes <= 0 || total > authority.ceiling-grant.Entry.MaxBytes {
				return 0, ErrDenied
			}
			total += grant.Entry.MaxBytes
		}
	}
	return total, nil
}
