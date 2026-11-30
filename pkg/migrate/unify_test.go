package migrate

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/paths"
	"github.com/sipeed/picoclaw/pkg/routing"
	"github.com/sipeed/picoclaw/pkg/session"
)

func TestUnifyRewriteConfigLeavesAlreadyInPlaceWorkspaceUnchanged(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sciclaw")
	workspace := filepath.Join(root, "workspaces", "research")
	raw := []byte(`{"agents":{"defaults":{"workspace":` + strconv.Quote(workspace) + `}}}`)
	got, changed, _, err := unifyRewriteConfig(raw, root, root)
	if err != nil {
		t.Fatal(err)
	}
	if changed || string(got) != string(raw) {
		t.Fatalf("already-in-place config must not be rewritten: changed=%v, got %s", changed, got)
	}
}

func TestUnifyOptionalDirectoryConflict(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	for _, dir := range []string{filepath.Join(legacy, "skills", "one"), user} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range map[string]string{
		filepath.Join(legacy, "config.json"):               "{}",
		filepath.Join(legacy, "skills", "one", "skill.md"): "old",
		filepath.Join(user, "skills"):                      "existing",
	} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := Unify(legacy, user, state, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) == 0 || result.FilesSkipped == 0 {
		t.Fatalf("missing conflict warning: %+v", result)
	}
	if data, err := os.ReadFile(filepath.Join(user, "skills")); err != nil || string(data) != "existing" {
		t.Fatalf("destination changed: %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(state, "config.json")); err != nil {
		t.Fatal(err)
	}
}

func TestUnifyRoutedSessionHistory(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	old := filepath.Join(legacy, "workspaces", "research")
	if err := os.MkdirAll(old, 0700); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"routing":{"enabled":true,"mappings":[{"channel":"discord","chat_id":"123","allowed_senders":["u1"],"workspace":` + strconv.Quote(old) + `}]}}`)
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.ParseConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	resolver, err := routing.NewResolver(cfg)
	if err != nil {
		t.Fatal(err)
	}
	msg := bus.InboundMessage{Channel: "discord", ChatID: "123", SenderID: "u1", Metadata: map[string]string{"is_mention": "true"}}
	oldRoute := resolver.Resolve(msg)
	if !oldRoute.Allowed {
		t.Fatalf("old route: %+v", oldRoute)
	}
	manager := session.NewSessionManager(filepath.Join(old, "sessions"))
	manager.AddMessage(oldRoute.SessionKey, "user", "before migration")
	if err := manager.Save(oldRoute.SessionKey); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(filepath.Join(state, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err = config.ParseConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	resolver, err = routing.NewResolver(cfg)
	if err != nil {
		t.Fatal(err)
	}
	route := resolver.Resolve(msg)
	if !route.Allowed {
		t.Fatalf("new route: %+v", route)
	}
	manager = session.NewSessionManager(filepath.Join(paths.WorkspaceStateDirForRoots(route.Workspace, user, state), "sessions"))
	history := manager.GetHistory(route.SessionKey)
	if len(history) != 1 || history[0].Content != "before migration" {
		t.Fatalf("migrated history for %q: %+v", route.SessionKey, history)
	}
}

func TestUnifyRoutedSessionAliasFilenameOccupiedByDifferentKey(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	old, workspace := filepath.Join(legacy, "workspaces", "research"), filepath.Join(user, "workspaces", "research")
	for _, dir := range []string{old, workspace} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	raw := []byte(`{"routing":{"enabled":true,"mappings":[{"channel":"discord","chat_id":"123","allowed_senders":["u1"],"workspace":` + strconv.Quote(old) + `}]}}`)
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.ParseConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	msg := bus.InboundMessage{Channel: "discord", ChatID: "123", SenderID: "u1", Metadata: map[string]string{"is_mention": "true"}}
	resolver, err := routing.NewResolver(cfg)
	if err != nil {
		t.Fatal(err)
	}
	oldKey := resolver.Resolve(msg).SessionKey
	oldManager := session.NewSessionManager(filepath.Join(old, "sessions"))
	oldManager.AddMessage(oldKey, "user", "legacy history")
	if err := oldManager.Save(oldKey); err != nil {
		t.Fatal(err)
	}
	cfg.Routing.Mappings[0].Workspace = workspace
	resolver, err = routing.NewResolver(cfg)
	if err != nil {
		t.Fatal(err)
	}
	newKey := resolver.Resolve(msg).SessionKey
	dir := filepath.Join(paths.WorkspaceStateDirForRoots(workspace, user, state), "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	occupied := filepath.Join(dir, newKey+".json")
	original := []byte(`{"key":"other:chat","messages":[{"role":"user","content":"existing history"}]}`)
	if err := os.WriteFile(occupied, original, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	manager := session.NewSessionManager(dir)
	for key, want := range map[string]string{newKey: "legacy history", "other:chat": "existing history"} {
		history := manager.GetHistory(key)
		if len(history) != 1 || history[0].Content != want {
			t.Errorf("history for %q: %+v", key, history)
		}
	}
	after, err := os.ReadFile(occupied)
	if err != nil || string(after) != string(original) {
		t.Fatalf("occupied file changed: %v", err)
	}
	manager.AddMessage(newKey, "assistant", "migrated update")
	if err := manager.Save(newKey); err != nil {
		t.Fatal(err)
	}
	after, err = os.ReadFile(occupied)
	if err != nil || string(after) != string(original) {
		t.Fatalf("saving migrated session changed occupied file: %v", err)
	}
	manager = session.NewSessionManager(dir)
	manager.AddMessage("other:chat", "assistant", "existing update")
	if err := manager.Save("other:chat"); err != nil {
		t.Fatal(err)
	}
	manager = session.NewSessionManager(dir)
	for key, want := range map[string]string{newKey: "migrated update", "other:chat": "existing update"} {
		history := manager.GetHistory(key)
		if len(history) != 2 || history[1].Content != want {
			t.Errorf("reloaded history for %q: %+v", key, history)
		}
	}
}

func TestAutomaticUnifyConfigOnlyDoesNotRequireUserRoot(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(user, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := AutomaticUnify(legacy, user, state); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(state, "config.json")); err != nil {
		t.Fatal(err)
	}
}

func TestUnifyRoutedSessionPreservesDestinationConflict(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	old, newWorkspace := filepath.Join(legacy, "workspaces", "research"), filepath.Join(user, "workspaces", "research")
	for _, dir := range []string{old, newWorkspace} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	raw := []byte(`{"routing":{"enabled":true,"mappings":[{"channel":"discord","chat_id":"123","allowed_senders":["u1"],"workspace":` + strconv.Quote(old) + `,"mode":"phi","local_backend":"ollama","local_model":"model"}]}}`)
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.ParseConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	msg := bus.InboundMessage{Channel: "discord", ChatID: "123", SenderID: "u1", Metadata: map[string]string{"is_mention": "true"}}
	resolver, err := routing.NewResolver(cfg)
	if err != nil {
		t.Fatal(err)
	}
	oldKey := resolver.Resolve(msg).SessionKey
	oldManager := session.NewSessionManager(filepath.Join(old, "sessions"))
	oldManager.AddMessage(oldKey, "user", "legacy")
	if err := oldManager.Save(oldKey); err != nil {
		t.Fatal(err)
	}
	sourcePath := filepath.Join(old, "sessions", oldKey+".json")
	before, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Routing.Mappings[0].Workspace = newWorkspace
	resolver, err = routing.NewResolver(cfg)
	if err != nil {
		t.Fatal(err)
	}
	newKey := resolver.Resolve(msg).SessionKey
	dir := filepath.Join(paths.WorkspaceStateDirForRoots(newWorkspace, user, state), "sessions")
	manager := session.NewSessionManager(dir)
	manager.AddMessage(newKey, "user", "destination")
	if err := manager.Save(newKey); err != nil {
		t.Fatal(err)
	}
	result, err := Unify(legacy, user, state, false)
	if err != nil {
		t.Fatal(err)
	}
	history := session.NewSessionManager(dir).GetHistory(newKey)
	if len(history) != 1 || history[0].Content != "destination" || len(result.Warnings) == 0 {
		t.Fatalf("destination history or warning lost: %+v %+v", history, result)
	}
	after, err := os.ReadFile(sourcePath)
	if err != nil || string(after) != string(before) {
		t.Fatalf("source changed: %v", err)
	}
}

func TestUnifyOptionalLeafDirectoryConflict(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	for _, dir := range []string{legacy, filepath.Join(state, "item")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range map[string]string{
		filepath.Join(legacy, "config.json"): "{}",
		filepath.Join(legacy, "item"):        "source",
		filepath.Join(state, "item", "keep"): "destination",
	} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := Unify(legacy, user, state, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.FilesSkipped == 0 || len(result.Warnings) == 0 {
		t.Fatalf("missing conflict warning: %+v", result)
	}
	if data, err := os.ReadFile(filepath.Join(state, "item", "keep")); err != nil || string(data) != "destination" {
		t.Fatalf("destination changed: %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(state, "config.json")); err != nil {
		t.Fatal(err)
	}
}

func TestUnifyRejectsOptionalLeafSymlink(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	for _, dir := range []string{legacy, state, filepath.Join(base, "outside")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"config.json", "item"} {
		if err := os.WriteFile(filepath.Join(legacy, name), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(base, "outside"), filepath.Join(state, "item")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := Unify(legacy, user, state, false); err == nil {
		t.Fatal("destination symlink accepted")
	}
}

func TestUnifyLargeAuthReplacementUsesBoundedMemory(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	for _, dir := range []string{legacy, state} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(legacy, "auth.json"), filepath.Join(state, "auth.json")} {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(48 << 20); err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(filepath.Base(filepath.Dir(path))); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(state, "auth.json"), old, old); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > 16<<20 {
		t.Fatalf("auth replacement allocated %d bytes", used)
	}
	for name, prefix := range map[string]string{"auth.json": "legacy", "auth.json.bak": "state"} {
		f, err := os.Open(filepath.Join(state, name))
		if err != nil {
			t.Fatal(err)
		}
		info, err := f.Stat()
		if err != nil || info.Size() != 48<<20 || info.Mode().Perm()&0077 != 0 {
			t.Fatalf("%s: size or permissions invalid: %v %v", name, info, err)
		}
		buf := make([]byte, len(prefix))
		_, err = io.ReadFull(f, buf)
		f.Close()
		if err != nil || string(buf) != prefix {
			t.Fatalf("%s: content %q: %v", name, buf, err)
		}
	}
}

func TestUnifyLargeFilesUseBoundedMemory(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(legacy, "large"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(64 << 20); err != nil {
		t.Fatal(err)
	}
	f.Close()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > 16<<20 {
		t.Fatalf("copy allocated %d bytes for a 64 MiB file", used)
	}
	if info, err := os.Stat(filepath.Join(state, "large")); err != nil || info.Size() != 64<<20 {
		t.Fatalf("large file not copied intact: %v %v", info, err)
	}
}

type failingUnifyReader struct{}

func (failingUnifyReader) Read([]byte) (int, error) {
	return 0, fmt.Errorf("source must not be read")
}

func TestUnifyCopySkipsExistingWithoutReadingSource(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "existing"), []byte("kept"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := unifyOpenRoot(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	result := &Result{}
	if err := unifyCopyMode(root, "existing", failingUnifyReader{}, result, 0600, time.Time{}, true); err != nil {
		t.Fatal(err)
	}
	if result.FilesSkipped != 1 || len(result.Warnings) != 1 {
		t.Fatalf("missing conflict report: %+v", result)
	}
}

func TestAutomaticUnifySkipsCompletedAndRetriesPending(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(legacy, "config.json")
	if err := os.WriteFile(config, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := AutomaticUnify(legacy, user, state)
	if err != nil || result == nil {
		t.Fatalf("initial migration: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "new-file"), []byte("later"), 0600); err != nil {
		t.Fatal(err)
	}
	result, err = AutomaticUnify(legacy, user, state)
	if err != nil || result != nil {
		t.Fatalf("completed migration repeated: result=%v err=%v", result, err)
	}
	if _, err := os.Stat(filepath.Join(state, "new-file")); !os.IsNotExist(err) {
		t.Fatalf("repeated migration copied file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(state, ".unify-pending"), []byte("pending"), 0600); err != nil {
		t.Fatal(err)
	}
	result, err = AutomaticUnify(legacy, user, state)
	if err != nil || result == nil {
		t.Fatalf("pending migration not retried: %v", err)
	}
	if _, err := os.Stat(filepath.Join(state, "new-file")); err != nil {
		t.Fatal(err)
	}
}

func TestAutomaticUnifyDoesNotTrustUncoordinatedMarker(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	if result, err := AutomaticUnify(legacy, user, state); err != nil || result == nil {
		t.Fatalf("uncoordinated marker was trusted: %v %v", result, err)
	}
}

func TestVerifyUnifyCompletionRequiresSuccessfulMatchingAttempt(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := Unify(legacy, user, state, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyUnifyCompletion(legacy, user, state, result); err != nil {
		t.Fatal(err)
	}
	overlap := filepath.Join(legacy, "nested")
	failed, err := Unify(legacy, overlap, state, false)
	if err == nil {
		t.Fatal("overlapping roots accepted")
	}
	if _, err := os.Stat(filepath.Join(state, ".unify-complete")); err != nil {
		t.Fatal(err)
	}
	if err := VerifyUnifyCompletion(legacy, overlap, state, result); err == nil {
		t.Fatal("overlapping roots trusted marker")
	}
	if err := VerifyUnifyCompletion(legacy, user, state, failed); err == nil {
		t.Fatal("failed attempt trusted old marker")
	}
	if err := VerifyUnifyCompletion(legacy, user, state, &Result{}); err == nil {
		t.Fatal("unissued result trusted old marker")
	}
	if _, err := os.Stat(overlap); !os.IsNotExist(err) {
		t.Fatalf("invalid root was modified: %v", err)
	}
	next, err := Unify(legacy, user, state, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyUnifyCompletion(legacy, user, state, result); err == nil {
		t.Fatal("previous attempt trusted newer marker")
	}
	if err := VerifyUnifyCompletion(legacy, user, state, next); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, ".unify-complete"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyUnifyCompletion(legacy, user, state, next); err == nil {
		t.Fatal("corrupt marker accepted")
	}
}

func TestVerifyUnifyCompletionRejectsFailedMarkerInvalidation(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(legacy, "config.json")
	if err := os.WriteFile(config, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(`{"agents":"invalid"}`), 0600); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(state, ".migration.lock")
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0700); err != nil {
		t.Fatal(err)
	}
	result, err := Unify(legacy, user, state, false)
	if err == nil || !strings.Contains(err.Error(), "invalid") || !strings.Contains(err.Error(), "invalidate completion marker") {
		t.Fatalf("missing invalidation error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(state, ".unify-complete")); err != nil {
		t.Fatal(err)
	}
	if err := VerifyUnifyCompletion(legacy, user, state, result); err == nil {
		t.Fatal("failed attempt trusted stale marker")
	}
}

func TestVerifyUnifyCompletionRejectsFailedMarkerRemoval(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix directory permissions required")
	}
	if os.Geteuid() == 0 {
		t.Skip("root can remove files from a read-only directory")
	}
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(legacy, "config.json")
	if err := os.WriteFile(config, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(`{"agents":"invalid"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(state, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(state, 0700) })
	result, err := Unify(legacy, user, state, false)
	if err == nil || !strings.Contains(err.Error(), "invalidate completion marker") {
		t.Fatalf("missing removal failure: %v", err)
	}
	if _, err := os.Stat(filepath.Join(state, ".unify-complete")); err != nil {
		t.Fatal(err)
	}
	if err := VerifyUnifyCompletion(legacy, user, state, result); err == nil {
		t.Fatal("failed attempt trusted stale marker")
	}
}

func TestUnifyCreatesRoutedWorkspaceWithoutUserFiles(t *testing.T) {
	for _, named := range []bool{false, true} {
		for _, managed := range []bool{false, true} {
			for _, destinationConfig := range []bool{false, true} {
				t.Run(fmt.Sprintf("named=%v/managed=%v/destination=%v", named, managed, destinationConfig), func(t *testing.T) {
					base := t.TempDir()
					legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
					old, name := filepath.Join(legacy, "workspace"), "default"
					if named {
						old, name = filepath.Join(legacy, "workspaces", "research"), "research"
					}
					if err := os.MkdirAll(old, 0700); err != nil {
						t.Fatal(err)
					}
					if managed {
						if err := os.MkdirAll(filepath.Join(old, "sessions"), 0700); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(filepath.Join(old, "sessions", "chat.json"), []byte("session"), 0600); err != nil {
							t.Fatal(err)
						}
					}
					config := `{"routing":{"mappings":[{"channel":"telegram","chat_id":"1","allowed_senders":["1"],"workspace":` + strconv.Quote(old) + `}]}}`
					sourceConfig := config
					if destinationConfig {
						sourceConfig = `{}`
						if err := os.MkdirAll(state, 0700); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(filepath.Join(state, "config.json"), []byte(config), 0600); err != nil {
							t.Fatal(err)
						}
					}
					if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(sourceConfig), 0600); err != nil {
						t.Fatal(err)
					}
					result, err := Unify(legacy, user, state, false)
					if err != nil {
						t.Fatal(err)
					}
					if err := VerifyUnifyCompletion(legacy, user, state, result); err != nil {
						t.Fatal(err)
					}
					info, err := os.Stat(filepath.Join(user, "workspaces", name))
					if err != nil || !info.IsDir() {
						t.Fatalf("missing routed workspace: %v", err)
					}
				})
			}
		}
	}
}

func TestUnifyNamedWorkspaceUsesCanonicalStateHelper(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "custom-user"), filepath.Join(base, "custom-state")
	t.Setenv("SCICLAW_HOME", user)
	t.Setenv("SCICLAW_STATE_HOME", state)
	if err := os.MkdirAll(filepath.Join(legacy, "workspaces", "named ", "sessions"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "workspaces", "named ", "sessions", "chat.json"), []byte("session"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(paths.WorkspaceStateDir(filepath.Join(user, "workspaces", "named ")), "sessions", "chat.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("canonical destination: %v", err)
	}
}

func TestUnifyRejectsUnusableConfig(t *testing.T) {
	for _, destination := range []bool{false, true} {
		t.Run(fmt.Sprint("destination=", destination), func(t *testing.T) {
			base := t.TempDir()
			legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
			if err := os.MkdirAll(legacy, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
				t.Fatal(err)
			}
			dir := legacy
			if destination {
				dir = state
				if err := os.MkdirAll(state, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"agents":"invalid"}`), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Unify(legacy, user, state, false); err == nil {
				t.Fatal("accepted unusable config")
			}
			if _, err := os.Stat(filepath.Join(state, ".unify-complete")); !os.IsNotExist(err) {
				t.Fatal("completion marker exists")
			}
		})
	}
}

func TestUnifyFailedSourceRetryInvalidatesCompletion(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(legacy, "config.json")
	if err := os.WriteFile(config, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(`{"agents":"invalid"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err == nil {
		t.Fatal("invalid retry succeeded")
	}
	if _, err := os.Stat(filepath.Join(state, ".unify-complete")); !os.IsNotExist(err) {
		t.Fatalf("stale marker: %v", err)
	}
}

func TestUnifyMissingDestinationWithBackupBlocksRetry(t *testing.T) {
	for _, name := range []string{"config.json", "auth.json"} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
			for _, dir := range []string{legacy, state} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(legacy, "auth.json"), []byte("legacy"), 0600); err != nil {
				t.Fatal(err)
			}
			if name == "auth.json" {
				if err := os.WriteFile(filepath.Join(state, "config.json"), []byte(`{}`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(state, name+".1.bak"), []byte("destination"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Unify(legacy, user, state, false); err == nil || !strings.Contains(err.Error(), "restore") {
				t.Fatalf("expected actionable recovery error, got %v", err)
			}
			if _, err := os.Stat(filepath.Join(state, name)); !os.IsNotExist(err) {
				t.Fatalf("destination activated: %v", err)
			}
		})
	}
}

func TestUnifyCopiesConfigWithoutChangingSource(t *testing.T) {
	base := t.TempDir()
	legacy := filepath.Join(base, "legacy")
	user := filepath.Join(base, "visible")
	state := filepath.Join(base, "state")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(legacy, "config.json")
	config := []byte(`{"unknown":{"retain":true}}`)
	if err := os.WriteFile(source, config, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{source, filepath.Join(state, "config.json")} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != string(config) {
			t.Fatalf("config at %s changed: %q", path, data)
		}
	}
}

func TestUnifyProcessLock(t *testing.T) {
	if os.Getenv("MIGRATE_LOCK_HELPER") == "1" {
		f, err := os.OpenFile(os.Getenv("MIGRATE_LOCK_PATH"), os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := unifyLock(f); err != nil {
			t.Fatal(err)
		}
		defer unifyUnlock(f)
		fmt.Println("locked")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		return
	}
	path := filepath.Join(t.TempDir(), "lock")
	start := func() (*exec.Cmd, io.WriteCloser, *bufio.Reader) {
		cmd := exec.Command(os.Args[0], "-test.run=^TestUnifyProcessLock$")
		cmd.Env = append(os.Environ(), "MIGRATE_LOCK_HELPER=1", "MIGRATE_LOCK_PATH="+path)
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = in.Close(); _ = cmd.Process.Kill(); _ = cmd.Wait() })
		return cmd, in, bufio.NewReader(out)
	}
	first, firstIn, firstOut := start()
	if line, err := firstOut.ReadString('\n'); err != nil || line != "locked\n" {
		t.Fatalf("first process: %q %v", line, err)
	}
	second, secondIn, secondOut := start()
	acquired := make(chan string, 1)
	go func() { line, _ := secondOut.ReadString('\n'); acquired <- line }()
	select {
	case line := <-acquired:
		t.Fatalf("second process acquired lock early: %q", line)
	case <-time.After(200 * time.Millisecond):
	}
	_, _ = firstIn.Write([]byte("\n"))
	if err := first.Wait(); err != nil {
		t.Fatal(err)
	}
	select {
	case line := <-acquired:
		if line != "locked\n" {
			t.Fatalf("second process: %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second process did not acquire released lock")
	}
	_, _ = secondIn.Write([]byte("\n"))
	if err := second.Wait(); err != nil {
		t.Fatal(err)
	}
}

func TestUnifyWaitsForStateLock(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	for _, dir := range []string{legacy, state} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(state, ".migration.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := unifyLock(f); err != nil {
		t.Fatal(err)
	}
	defer unifyUnlock(f)
	done := make(chan error, 1)
	go func() { _, err := Unify(legacy, user, state, false); done <- err }()
	select {
	case err := <-done:
		t.Fatalf("migration did not wait for lock: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if err := unifyUnlock(f); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("migration did not resume")
	}
}

func TestUnifyRejectsDestinationSymlinkWithoutWritingThroughIt(t *testing.T) {
	base := t.TempDir()
	legacy, user, state, outside := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state"), filepath.Join(base, "outside")
	for _, dir := range []string{filepath.Join(legacy, "workspace"), filepath.Join(user, "workspaces"), outside} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range map[string]string{filepath.Join(legacy, "config.json"): `{}`, filepath.Join(legacy, "workspace", "note.md"): "secret"} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(user, "workspaces", "default")); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err == nil {
		t.Fatal("destination symlink accepted")
	}
	if _, err := os.Stat(filepath.Join(outside, "note.md")); !os.IsNotExist(err) {
		t.Fatalf("wrote through symlink: %v", err)
	}
}

func TestUnifyRejectsInRootDestinationSymlink(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	for _, dir := range []string{filepath.Join(legacy, "workspace"), filepath.Join(user, "workspaces"), filepath.Join(user, "other")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range map[string]string{filepath.Join(legacy, "config.json"): `{}`, filepath.Join(legacy, "workspace", "note.md"): "note"} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../other", filepath.Join(user, "workspaces", "default")); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err == nil {
		t.Fatal("in-root destination symlink accepted")
	}
	if _, err := os.Stat(filepath.Join(user, "other", "note.md")); !os.IsNotExist(err) {
		t.Fatalf("wrote through symlink: %v", err)
	}
}

func TestUnifyRejectsPhysicallyOverlappingRoots(t *testing.T) {
	base := t.TempDir()
	legacy := filepath.Join(base, "legacy")
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "alias")
	if err := os.Symlink(legacy, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, filepath.Join(link, "nested"), filepath.Join(base, "state"), false); err == nil {
		t.Fatal("physical overlap accepted")
	}
	if _, err := os.Stat(filepath.Join(legacy, "nested")); !os.IsNotExist(err) {
		t.Fatalf("overlapping destination created: %v", err)
	}
}

func TestUnifyRejectsUnsafeSourceBeforeDestinationWrites(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.MkdirAll(filepath.Join(legacy, "workspace"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing", filepath.Join(legacy, "workspace", "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err == nil {
		t.Fatal("unsafe source accepted")
	}
	for _, path := range []string{user, state} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("destination created before validation: %s: %v", path, err)
		}
	}
}

func TestUnifyRejectsSymlinkLockFile(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	for _, dir := range []string{legacy, state} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "target"), []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target", filepath.Join(state, ".migration.lock")); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err == nil {
		t.Fatal("symlink lock accepted")
	}
}

func TestUnifyWaitsForSourceLockAcrossStateRoots(t *testing.T) {
	base := t.TempDir()
	legacy := filepath.Join(base, "legacy")
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(legacy, "config.json")
	if err := os.WriteFile(config, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(config)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := unifyLock(f); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := Unify(legacy, filepath.Join(base, "user"), filepath.Join(base, "state"), false)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("migration did not wait for source lock: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if err := unifyUnlock(f); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("migration did not resume")
	}
}

func TestUnifyWaitsForUserRootLockAcrossSources(t *testing.T) {
	base := t.TempDir()
	legacy, user := filepath.Join(base, "legacy"), filepath.Join(base, "user")
	for _, dir := range []string{legacy, user} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(user, ".migration.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := unifyLock(f); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := Unify(legacy, user, filepath.Join(base, "state"), false)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("migration did not wait for user-root lock: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if err := unifyUnlock(f); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("migration did not resume")
	}
}

func TestUnifyInvalidDestinationConfigDoesNotCopyWorkspace(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	for _, dir := range []string{filepath.Join(legacy, "workspace"), state} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, contents := range map[string]string{
		filepath.Join(legacy, "config.json"):          `{}`,
		filepath.Join(legacy, "workspace", "note.md"): "note",
		filepath.Join(state, "config.json"):           `{`,
	} {
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Unify(legacy, user, state, false); err == nil {
		t.Fatal("invalid destination config accepted")
	}
	if _, err := os.Stat(filepath.Join(user, "workspaces", "default", "note.md")); !os.IsNotExist(err) {
		t.Fatalf("workspace copied before config validation: %v", err)
	}
}

func TestUnifyNewerAuthBacksUpDestination(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "visible"), filepath.Join(base, "state")
	for _, dir := range []string{legacy, state} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, data := range map[string]string{
		filepath.Join(legacy, "config.json"): `{}`,
		filepath.Join(legacy, "auth.json"):   `{"credentials":{"new":{}}}`,
		filepath.Join(state, "auth.json"):    `{"credentials":{"old":{}}}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(state, "auth.json"), old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(state, "auth.json"))
	if err != nil || string(data) != `{"credentials":{"new":{}}}` {
		t.Fatalf("auth: %q %v", data, err)
	}
	matches, err := filepath.Glob(filepath.Join(state, "auth.json*.bak"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("backup: %v %v", matches, err)
	}
	data, err = os.ReadFile(matches[0])
	if err != nil || string(data) != `{"credentials":{"old":{}}}` {
		t.Fatalf("backup: %q %v", data, err)
	}
}

func TestUnifyWorkspaceAndStateRespectSuppliedRoots(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "visible"), filepath.Join(base, "state")
	for path, contents := range map[string]string{
		"config.json":               `{"agents":{"defaults":{"workspace":` + strconv.Quote(filepath.Join(base, "legacy", "workspace")) + `}}}`,
		"workspace/note.md":         "note",
		"workspace/sessions/a.json": "session",
	} {
		name := filepath.Join(legacy, path)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		filepath.Join(user, "workspaces/default/note.md"):          "note",
		filepath.Join(state, "workspaces/default/sessions/a.json"): "session",
	} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("%s: %q, %v", path, got, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(state, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	defaults := cfg["agents"].(map[string]any)["defaults"].(map[string]any)
	if got := defaults["workspace"]; got != filepath.Join(user, "workspaces", "default") {
		t.Fatalf("workspace: %v", got)
	}
}

func TestUnifyRejectsOverlappingRoots(t *testing.T) {
	base := t.TempDir()
	if _, err := Unify(base, filepath.Join(base, "user"), filepath.Join(base, "state"), false); err == nil {
		t.Fatal("overlapping roots accepted")
	}
}

func TestUnifyRejectsSourceSymlinks(t *testing.T) {
	base := t.TempDir()
	legacy := filepath.Join(base, "legacy")
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(base, "secret"), filepath.Join(legacy, "config.json")); err != nil {
		t.Fatal(err)
	}
	_, err := Unify(legacy, filepath.Join(base, "user"), filepath.Join(base, "state"), false)
	if err == nil || strings.Contains(err.Error(), "credential-secret") {
		t.Fatalf("unsafe symlink: %v", err)
	}
}

func TestUnifyDryRunDoesNotCreateDestinations(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, true); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{user, state} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("dry run created %s or could not inspect it: %v", path, err)
		}
	}
}

func TestUnifyInvalidConfigCanBeRetried(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(legacy, "config.json")
	if err := os.WriteFile(config, []byte(`{`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err == nil {
		t.Fatal("invalid config accepted")
	}
	if err := os.WriteFile(config, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatalf("retry after config repair: %v", err)
	}
}

func TestUnifyRewritesExistingConfigWithPrivateBackup(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "visible"), filepath.Join(base, "state")
	for _, dir := range []string{legacy, state} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	old := `{"agents":{"defaults":{"workspace":` + strconv.Quote(filepath.Join(legacy, "workspace")) + `}},"unknown":{"large":9007199254740993}}`
	if err := os.WriteFile(filepath.Join(state, "config.json"), []byte(old), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(state, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"large": 9007199254740993`) || !strings.Contains(string(data), strconv.Quote(filepath.Join(user, "workspaces", "default"))) {
		t.Fatalf("config lost fields or workspace: %s", data)
	}
	backup := filepath.Join(state, "config.json.bak")
	data, err = os.ReadFile(backup)
	if err != nil || string(data) != old {
		t.Fatalf("backup differs: %s %v", data, err)
	}
	info, err := os.Stat(backup)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("backup permissions: %v %v", info, err)
	}
}

func TestUnifyRewritesOnlyRecognizedWorkspaceFields(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(legacy, "workspace")
	external := filepath.Join(base, "custom")
	for _, dir := range []string{old, external} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(old, "note"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	config, err := json.Marshal(map[string]any{
		"agents":    map[string]any{"defaults": map[string]any{"workspace": old, "shared_workspace": old}},
		"routing":   map[string]any{"mappings": []any{map[string]any{"workspace": old, "channel": "telegram", "chat_id": "1", "allowed_senders": []string{"1"}}, map[string]any{"workspace": external, "channel": "telegram", "chat_id": "2", "allowed_senders": []string{"1"}}}},
		"unrelated": old,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), config, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(state, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(user, "workspaces", "default")
	defaults := got["agents"].(map[string]any)["defaults"].(map[string]any)
	mappings := got["routing"].(map[string]any)["mappings"].([]any)
	if defaults["workspace"] != want || defaults["shared_workspace"] != want || mappings[0].(map[string]any)["workspace"] != want || mappings[1].(map[string]any)["workspace"] != external || got["unrelated"] != old {
		t.Fatalf("unexpected rewrite: %s", data)
	}
}

func TestUnifyClassifiesLegacyDirectories(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	files := map[string]string{
		"config.json":                           `{}`,
		"profile/SOUL.md":                       "profile",
		"skills/tool/SKILL.md":                  "skill",
		"templates/template.docx":               "template",
		"backups/snapshot":                      "backup",
		"addons/addon":                          "addon",
		"logs/old.log":                          "log",
		"cache/item":                            "cache",
		"runtime/jobs.json":                     "jobs",
		"workspace/state/state.json":            "state",
		"workspace/inbound/image":               "media",
		"workspace/hooks/event":                 "hook",
		"workspace/note.md":                     "note",
		"workspaces/research/note.md":           "research",
		"workspaces/research/sessions/one.json": "history",
	}
	for name, contents := range files {
		path := filepath.Join(legacy, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		filepath.Join(user, "profile/SOUL.md"):                      "profile",
		filepath.Join(user, "skills/tool/SKILL.md"):                 "skill",
		filepath.Join(user, "templates/template.docx"):              "template",
		filepath.Join(user, "backups/snapshot"):                     "backup",
		filepath.Join(user, "addons/addon"):                         "addon",
		filepath.Join(state, "logs/old.log"):                        "log",
		filepath.Join(state, "cache/item"):                          "cache",
		filepath.Join(state, "runtime/jobs.json"):                   "jobs",
		filepath.Join(state, "workspaces/default/state/state.json"): "state",
		filepath.Join(state, "workspaces/default/inbound/image"):    "media",
		filepath.Join(state, "workspaces/default/hooks/event"):      "hook",
		filepath.Join(user, "workspaces/default/note.md"):           "note",
		filepath.Join(user, "workspaces/research/note.md"):          "research",
		filepath.Join(state, "workspaces", fmt.Sprintf("%x", sha256.Sum256([]byte(filepath.Join(user, "workspaces/research")))), "sessions/one.json"): "history",
	} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Errorf("%s: got %q: %v", path, got, err)
		}
	}
}

func TestUnifyCopyNeverExposesPartialDestination(t *testing.T) {
	dir := t.TempDir()
	root, err := unifyOpenRoot(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	data := make([]byte, 128<<20)
	done := make(chan error, 1)
	go func() { done <- unifyCopy(root, "large", data, &Result{}) }()
	for {
		info, err := os.Stat(filepath.Join(dir, "large"))
		if err == nil && info.Size() != int64(len(data)) {
			<-done
			t.Fatalf("partial destination visible: %d of %d", info.Size(), len(data))
		}
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			return
		default:
		}
	}
}

func TestUnifyRecordsCompletionOnlyAfterSuccessfulRetry(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(state, "config.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err == nil {
		t.Fatal("invalid destination accepted")
	}
	marker := filepath.Join(state, ".unify-complete")
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("completion recorded after failure: %v", err)
	}
	if err := os.Remove(filepath.Join(state, "config.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("completion missing after retry: %v", err)
	}
}

func TestUnifyDescriptorRejectsSymlinkComponents(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "real"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "real", "file"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	root, err := unifyOpenRoot(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if f, err := root.OpenFile("link/file", os.O_RDONLY, 0); err == nil {
		f.Close()
		t.Fatal("followed a symlink component")
	}
}

func TestUnifyRejectsSymlinkDestinationRoot(t *testing.T) {
	base := t.TempDir()
	legacy, user, state, outside := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state"), filepath.Join(base, "outside")
	for _, dir := range []string{legacy, outside} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, user); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err == nil {
		t.Fatal("symlink destination root accepted")
	}
}

func TestUnifyClearsOldCompletionBeforeFailedRetry(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	for _, dir := range []string{legacy, state} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, contents := range map[string]string{
		filepath.Join(legacy, "config.json"):    `{}`,
		filepath.Join(state, "config.json"):     `{`,
		filepath.Join(state, ".unify-complete"): "1\n",
	} {
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Unify(legacy, user, state, false); err == nil {
		t.Fatal("invalid destination config accepted")
	}
	if _, err := os.Stat(filepath.Join(state, ".unify-complete")); !os.IsNotExist(err) {
		t.Fatalf("stale completion survived failure: %v", err)
	}
}

func TestUnifyDoesNotImportLegacyCompletionMarker(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	for path, contents := range map[string]string{"config.json": `{}`, ".unify-complete": "not-a-completion"} {
		if err := os.WriteFile(filepath.Join(legacy, path), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(state, ".unify-complete"))
	var marker []string
	for i, root := range []string{legacy, user, state} {
		physical, e := unifyPhysicalPath(root)
		if e != nil {
			t.Fatal(e)
		}
		if err != nil || json.Unmarshal(data, &marker) != nil || len(marker) != 4 || marker[i] != physical {
			t.Fatalf("invalid completion marker: %q %v", data, err)
		}
	}
}

func TestUnifyRewritesNamedLegacyWorkspace(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(legacy, "workspaces", "research")
	if err := os.MkdirAll(old, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "note"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	config := `{"routing":{"mappings":[{"channel":"telegram","chat_id":"1","allowed_senders":["1"],"workspace":` + strconv.Quote(old) + `}]}}`
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(state, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Routing struct {
			Mappings []struct {
				Workspace string `json:"workspace"`
			} `json:"mappings"`
		} `json:"routing"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	if got, want := parsed.Routing.Mappings[0].Workspace, filepath.Join(user, "workspaces", "research"); got != want {
		t.Fatalf("workspace = %q, want %q", got, want)
	}
}

func TestUnifyCreatesConfigInTrustedEnvironment(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(state, "config.json")); err != nil || string(data) != "{}" {
		t.Fatalf("config = %q: %v", data, err)
	}
}

func TestUnifyKeepsEqualOrNewerDestinationAuthAndOrdinaryFiles(t *testing.T) {
	for _, age := range []time.Duration{0, time.Hour} {
		t.Run(age.String(), func(t *testing.T) {
			base := t.TempDir()
			legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
			for _, dir := range []string{filepath.Join(legacy, "workspace"), filepath.Join(user, "workspaces", "default"), state} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			for name, value := range map[string]string{
				filepath.Join(legacy, "config.json"):                 `{}`,
				filepath.Join(legacy, "auth.json"):                   "source",
				filepath.Join(state, "auth.json"):                    "destination",
				filepath.Join(legacy, "workspace", "note"):           "source",
				filepath.Join(user, "workspaces", "default", "note"): "destination",
			} {
				if err := os.WriteFile(name, []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			when := time.Unix(1700000000, 0)
			if err := os.Chtimes(filepath.Join(legacy, "auth.json"), when, when); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(filepath.Join(state, "auth.json"), when.Add(age), when.Add(age)); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				result, err := Unify(legacy, user, state, false)
				if err != nil {
					t.Fatal(err)
				}
				if result.FilesSkipped < 2 {
					t.Fatalf("skipped = %d", result.FilesSkipped)
				}
			}
			for _, name := range []string{filepath.Join(state, "auth.json"), filepath.Join(user, "workspaces", "default", "note")} {
				data, err := os.ReadFile(name)
				if err != nil || string(data) != "destination" {
					t.Fatalf("destination %s = %q: %v", name, data, err)
				}
			}
			backups, err := filepath.Glob(filepath.Join(state, "auth.json*.bak"))
			if err != nil || len(backups) != 0 {
				t.Fatalf("unexpected backups: %v %v", backups, err)
			}
		})
	}
}

func TestUnifyInterruptedCopyCanRetry(t *testing.T) {
	const size = 128 << 20
	if dir := os.Getenv("MIGRATE_INTERRUPT_DIR"); dir != "" {
		root, err := unifyOpenRoot(dir, false)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		if err := unifyCopy(root, "result", make([]byte, size), &Result{}); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestUnifyInterruptedCopyCanRetry$")
	cmd.Env = append(os.Environ(), "MIGRATE_INTERRUPT_DIR="+dir)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	deadline := time.Now().Add(10 * time.Second)
	staged := false
	for time.Now().Before(deadline) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".migration-") {
				staged = true
				break
			}
		}
		if staged {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !staged {
		t.Fatal("child did not begin staging")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	path := filepath.Join(dir, "result")
	if info, err := os.Stat(path); err == nil {
		if info.Size() != size {
			t.Fatalf("interruption exposed a partial file: %d", info.Size())
		}
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	root, err := unifyOpenRoot(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := unifyCopy(root, "result", make([]byte, size), &Result{}); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if info, err := os.Stat(path); err != nil || info.Size() != size {
		t.Fatalf("retry result: %v %v", info, err)
	}
}

func TestUnifyClassifiesLegacyWorkspaceRuntimeFiles(t *testing.T) {
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.MkdirAll(filepath.Join(legacy, "workspace"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"config.json": `{}`, "workspace/state.json": "state", "workspace/heartbeat.log": "heartbeat"} {
		if err := os.WriteFile(filepath.Join(legacy, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"state/state.json": "state", "heartbeat.log": "heartbeat"} {
		data, err := os.ReadFile(filepath.Join(state, "workspaces", "default", name))
		if err != nil || string(data) != want {
			t.Errorf("%s = %q: %v", name, data, err)
		}
	}
}

func TestUnifyInterruptedAuthReplacementRetainsRecovery(t *testing.T) {
	const size = 32 << 20
	if base := os.Getenv("MIGRATE_INTERRUPT_AUTH"); base != "" {
		_, err := Unify(filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state"), false)
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	base := t.TempDir()
	legacy, state := filepath.Join(base, "legacy"), filepath.Join(base, "state")
	for _, dir := range []string{legacy, state} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for name, contents := range map[string][]byte{
		filepath.Join(legacy, "config.json"): []byte(`{}`),
		filepath.Join(legacy, "auth.json"):   make([]byte, size),
		filepath.Join(state, "auth.json"):    []byte("old-auth"),
	} {
		if err := os.WriteFile(name, contents, 0600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(state, "auth.json"), old, old); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestUnifyInterruptedAuthReplacementRetainsRecovery$")
	cmd.Env = append(os.Environ(), "MIGRATE_INTERRUPT_AUTH="+base)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	deadline := time.Now().Add(10 * time.Second)
	staged := false
	for time.Now().Before(deadline) {
		entries, err := os.ReadDir(state)
		if err != nil {
			t.Fatal(err)
		}
		backup, temp := false, false
		for _, entry := range entries {
			backup = backup || entry.Name() == "auth.json.bak"
			temp = temp || strings.HasPrefix(entry.Name(), ".migration-")
		}
		if backup && temp {
			staged = true
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !staged {
		t.Fatal("replacement did not reach staging")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	backup, err := os.ReadFile(filepath.Join(state, "auth.json.bak"))
	if err != nil || string(backup) != "old-auth" {
		t.Fatalf("backup not recoverable: %q %v", backup, err)
	}
	info, err := os.Stat(filepath.Join(state, "auth.json"))
	if err != nil || (info.Size() != int64(len("old-auth")) && info.Size() != size) {
		t.Fatalf("interrupted auth invalid: %v %v", info, err)
	}
	if _, err := Unify(legacy, filepath.Join(base, "user"), state, false); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

func TestUnifyReplaceFailurePreservesOriginal(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(target, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)
	probe := filepath.Join(dir, "probe")
	if err := os.WriteFile(probe, []byte("probe"), 0600); err == nil {
		_ = os.Remove(probe)
		t.Skip("directory permissions are not enforced for this user")
	}
	root, err := unifyOpenRoot(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := unifyReplace(root, "auth.json", []byte("replacement"), &Result{}); err == nil {
		t.Fatal("replacement unexpectedly succeeded")
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "original" {
		t.Fatalf("original lost: %q %v", data, err)
	}
}

func TestUnifyPreservesRestrictiveAuthPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows credentials are protected with ACLs rather than Unix modes")
	}
	base := t.TempDir()
	legacy, user, state := filepath.Join(base, "legacy"), filepath.Join(base, "user"), filepath.Join(base, "state")
	if err := os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	auth := filepath.Join(legacy, "auth.json")
	if err := os.WriteFile(auth, []byte("credential"), 0400); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, user, state, false); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(state, "auth.json"))
	if err != nil || info.Mode().Perm()&0377 != 0 {
		t.Fatalf("auth permissions loosened: %v %v", info, err)
	}
}

func TestUnifyPreservesRestrictiveBackupPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows credentials are protected with ACLs rather than Unix modes")
	}
	base := t.TempDir()
	legacy, state := filepath.Join(base, "legacy"), filepath.Join(base, "state")
	for _, dir := range []string{legacy, state} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, data := range map[string]string{
		filepath.Join(legacy, "config.json"): `{}`,
		filepath.Join(legacy, "auth.json"):   "new",
		filepath.Join(state, "auth.json"):    "old",
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(state, "auth.json")
	if err := os.Chmod(target, 0400); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(target, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := Unify(legacy, filepath.Join(base, "user"), state, false); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target + ".bak")
	if err != nil || info.Mode().Perm()&0377 != 0 {
		t.Fatalf("backup permissions loosened: %v %v", info, err)
	}
}

func TestUnifyFutureDatedAuthDoesNotReplaceAgain(t *testing.T) {
	base := t.TempDir()
	legacy, state := filepath.Join(base, "legacy"), filepath.Join(base, "state")
	for _, dir := range []string{legacy, state} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, data := range map[string]string{
		filepath.Join(legacy, "config.json"): `{}`,
		filepath.Join(legacy, "auth.json"):   "new",
		filepath.Join(state, "auth.json"):    "old",
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	future := time.Now().Add(24 * time.Hour)
	if err := os.Chtimes(filepath.Join(legacy, "auth.json"), future, future); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := Unify(legacy, filepath.Join(base, "user"), state, false); err != nil {
			t.Fatal(err)
		}
	}
	backups, err := filepath.Glob(filepath.Join(state, "auth.json*.bak"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("auth repeatedly replaced: %v %v", backups, err)
	}
}

func TestUnifyPreservesExecutableWorkspaceFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not expose Unix executable mode bits")
	}
	base := t.TempDir()
	legacy := filepath.Join(base, "legacy")
	if err := os.MkdirAll(filepath.Join(legacy, "workspace"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "workspace", "script"), []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	user := filepath.Join(base, "user")
	if _, err := Unify(legacy, user, filepath.Join(base, "state"), false); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(user, "workspaces", "default", "script"))
	if err != nil || info.Mode().Perm()&0100 == 0 {
		t.Fatalf("executable bit lost: %v %v", info, err)
	}
}
