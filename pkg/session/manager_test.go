package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/providers"
)

func TestPreloadTimeoutClearsAfterBackgroundCompletion(t *testing.T) {
	dir := t.TempDir()
	oldRead, oldTimeout := readDir, sessionLoadTimeout
	release := make(chan struct{})
	finished := make(chan struct{})
	readDir = func(path string) ([]os.DirEntry, error) {
		<-release
		defer close(finished)
		return os.ReadDir(path)
	}
	sessionLoadTimeout = time.Millisecond
	defer func() { readDir, sessionLoadTimeout = oldRead, oldTimeout }()
	sm := NewSessionManager(dir)
	if !IsLoadTimedOut(sm.LoadError()) {
		t.Fatalf("expected timeout: %v", sm.LoadError())
	}
	close(release)
	<-finished
	deadline := time.Now().Add(time.Second)
	for IsLoadTimedOut(sm.LoadError()) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if err := sm.LoadError(); err != nil {
		t.Fatalf("completed preload remains failed: %v", err)
	}
}

func TestPreloadTimeoutReportsLateFailure(t *testing.T) {
	dir := t.TempDir()
	oldRead, oldTimeout := readDir, sessionLoadTimeout
	release := make(chan struct{})
	finished := make(chan struct{})
	readDir = func(string) ([]os.DirEntry, error) {
		<-release
		defer close(finished)
		return nil, os.ErrPermission
	}
	sessionLoadTimeout = time.Millisecond
	defer func() { readDir, sessionLoadTimeout = oldRead, oldTimeout }()
	sm := NewSessionManager(dir)
	if !IsLoadTimedOut(sm.LoadError()) {
		t.Fatal("expected timeout")
	}
	close(release)
	<-finished
	deadline := time.Now().Add(time.Second)
	for IsLoadTimedOut(sm.LoadError()) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !errors.Is(sm.LoadError(), os.ErrPermission) {
		t.Fatalf("late error lost: %v", sm.LoadError())
	}
}

func TestSessionRejectsWritableByOtherUsers(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0777); err != nil {
		t.Fatal(err)
	}
	sm := NewSessionManager(dir)
	if err := sm.LoadError(); err == nil {
		t.Fatal("unsafe shared session directory accepted")
	}
	sm.AddMessage("chat", "user", "secret")
	if err := sm.Save("chat"); err == nil {
		t.Fatal("saved into unsafe shared directory")
	}
}

func TestSessionDirectorySymlinkIsNotChmodded(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "shared")
	if err := os.Mkdir(target, 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "sessions")
	if err := os.Symlink(target, link); err != nil {
		t.Skip(err)
	}
	sm := NewSessionManager(link)
	if err := sm.LoadError(); err != nil {
		t.Fatal(err)
	}
	sm.AddMessage("chat", "user", "secret")
	if err := sm.Save("chat"); err != nil {
		t.Fatal(err)
	}
	dir, _ := os.Stat(target)
	file, err := os.Stat(filepath.Join(target, "chat.json"))
	if err != nil || dir.Mode().Perm() != 0755 || file.Mode().Perm() != 0600 {
		t.Fatalf("target mode %o, file %v, error %v", dir.Mode().Perm(), file, err)
	}
}

func TestSaveWithoutHardLinks(t *testing.T) {
	old := linkSessionFile
	linkSessionFile = func(string, string) error { return syscall.ENOTSUP }
	defer func() { linkSessionFile = old }()
	dir := t.TempDir()
	original := []byte(`{"key":"other","messages":[]}`)
	if err := os.WriteFile(filepath.Join(dir, "chat.json"), original, 0600); err != nil {
		t.Fatal(err)
	}
	sm := NewSessionManager(dir)
	sm.AddMessage("chat", "user", "saved")
	if err := sm.Save("chat"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "chat.json")); err != nil || string(data) != string(original) {
		t.Fatalf("collision changed: %v", err)
	}
	history := NewSessionManager(dir).GetHistory("chat")
	if len(history) != 1 || history[0].Content != "saved" {
		t.Fatalf("history: %+v", history)
	}
}

func TestSaveWithoutHardLinksUnsupportedError(t *testing.T) {
	old := linkSessionFile
	linkSessionFile = func(string, string) error { return fmt.Errorf("link: %w", errors.ErrUnsupported) }
	defer func() { linkSessionFile = old }()
	dir := t.TempDir()
	sm := NewSessionManager(dir)
	sm.AddMessage("chat", "user", "saved")
	if err := sm.Save("chat"); err != nil {
		t.Fatal(err)
	}
	if history := NewSessionManager(dir).GetHistory("chat"); len(history) != 1 || history[0].Content != "saved" {
		t.Fatalf("history: %+v", history)
	}
}

func TestSaveRetryAfterDirectorySyncFailure(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "chat.json"), []byte(`{"key":"other","messages":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	sm := NewSessionManager(dir)
	sm.AddMessage("chat", "user", "first")
	old := syncSessionDir
	syncSessionDir = func(string) error { return errors.New("sync failure") }
	err := sm.Save("chat")
	syncSessionDir = old
	if err == nil {
		t.Fatal("expected sync error")
	}
	sm.AddMessage("chat", "assistant", "second")
	if err := sm.Save("chat"); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected collision and one session file, got %v", entries)
	}
	history := NewSessionManager(dir).GetHistory("chat")
	if len(history) != 2 || history[1].Content != "second" {
		t.Fatalf("reloaded history: %+v", history)
	}
}

func TestPrimarySymlinkPrecedesLegacyRegular(t *testing.T) {
	primary, legacy, external := t.TempDir(), t.TempDir(), t.TempDir()
	target := filepath.Join(external, "history")
	if err := os.WriteFile(target, []byte(`{"key":"chat","messages":[{"role":"user","content":"primary"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(primary, "z.json")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "chat.json"), []byte(`{"key":"chat","messages":[{"role":"user","content":"legacy"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	history := NewSessionManager(primary, legacy).GetHistory("chat")
	if len(history) != 1 || history[0].Content != "primary" {
		t.Fatalf("history: %+v", history)
	}
}

func TestSymlinkHistorySurvivesSaveReload(t *testing.T) {
	dir, external := t.TempDir(), t.TempDir()
	target := filepath.Join(external, "history")
	original := []byte(`{"key":"chat","messages":[{"role":"user","content":"old"}]}`)
	if err := os.WriteFile(target, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "z.json")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	sm := NewSessionManager(dir)
	if history := sm.GetHistory("chat"); len(history) != 1 || history[0].Content != "old" {
		t.Fatalf("symlink history: %+v", history)
	}
	sm.AddMessage("chat", "assistant", "new")
	if err := sm.Save("chat"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != string(original) {
		t.Fatalf("symlink target changed: %v", err)
	}
	history := NewSessionManager(dir).GetHistory("chat")
	if len(history) != 2 || history[1].Content != "new" {
		t.Fatalf("reloaded history: %+v", history)
	}
}

func TestSaveNewKeyPreservesDifferentlyKeyedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new.json")
	original := []byte(`{"key":"other","messages":[{"role":"user","content":"original"}]}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	sm := NewSessionManager(dir)
	sm.AddMessage("new", "user", "new history")
	if err := sm.Save("new"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != string(original) {
		t.Fatalf("existing session changed: %v", err)
	}
	sm = NewSessionManager(dir)
	for key, content := range map[string]string{"other": "original", "new": "new history"} {
		history := sm.GetHistory(key)
		if len(history) != 1 || history[0].Content != content {
			t.Errorf("history for %s: %+v", key, history)
		}
	}
}

func TestSaveLegacySessionDoesNotModifyLegacyFile(t *testing.T) {
	legacy, storage := t.TempDir(), t.TempDir()
	path := filepath.Join(legacy, "unusual.json")
	original := []byte(`{"key":"chat","messages":[{"role":"user","content":"legacy"}]}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	sm := NewSessionManager(storage, legacy)
	sm.AddMessage("chat", "assistant", "updated")
	if err := sm.Save("chat"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != string(original) {
		t.Fatalf("legacy file changed: %v", err)
	}
	history := NewSessionManager(storage).GetHistory("chat")
	if len(history) != 2 || history[1].Content != "updated" {
		t.Fatalf("updated history: %+v", history)
	}
}

func TestSessionManagerListKeysSorted(t *testing.T) {
	sm := NewSessionManager("")
	sm.AddMessage("discord:z", "user", "z")
	sm.AddMessage("discord:a", "user", "a")
	sm.AddMessage("discord:m", "user", "m")

	keys := sm.ListKeys()
	if len(keys) != 3 {
		t.Fatalf("expected 3 keys, got %d", len(keys))
	}
	if keys[0] != "discord:a" || keys[1] != "discord:m" || keys[2] != "discord:z" {
		t.Fatalf("unexpected key order: %#v", keys)
	}
}

func TestSessionManagerSnapshotDeepCopy(t *testing.T) {
	sm := NewSessionManager("")
	sm.AddMessage("discord:test", "user", "hello")
	sm.AddMessage("discord:test", "assistant", "world")
	sm.RegisterArtifacts("discord:test", Artifact{
		Role:   "input",
		Path:   filepath.Join(t.TempDir(), "input.docx"),
		Label:  "input.docx",
		Source: "test",
	})

	snap, ok := sm.Snapshot("discord:test")
	if !ok {
		t.Fatal("expected snapshot to exist")
	}
	if len(snap.Messages) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(snap.Messages))
	}

	// Mutate snapshot and ensure manager state is unchanged.
	snap.Messages[0].Content = "mutated"
	history := sm.GetHistory("discord:test")
	if history[0].Content != "hello" {
		t.Fatalf("manager history should remain unchanged, got %q", history[0].Content)
	}
	snap.Artifacts[0].Path = "mutated"
	artifacts := sm.GetArtifacts("discord:test")
	if artifacts[0].Path == "mutated" {
		t.Fatalf("manager artifacts should remain unchanged, got %#v", artifacts)
	}
}

func TestSessionManagerReplaceHistory(t *testing.T) {
	sm := NewSessionManager("")
	sm.AddMessage("discord:test", "user", "old")

	newHistory := []providers.Message{
		{Role: "user", Content: "u1"},
		{Role: "assistant", Content: "a1"},
	}
	sm.ReplaceHistory("discord:test", newHistory)

	history := sm.GetHistory("discord:test")
	if len(history) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(history))
	}
	if history[0].Content != "u1" || history[1].Content != "a1" {
		t.Fatalf("unexpected replaced history: %#v", history)
	}

	// Mutating caller slice should not mutate stored history.
	newHistory[0].Content = "changed"
	history = sm.GetHistory("discord:test")
	if history[0].Content != "u1" {
		t.Fatalf("stored history mutated by caller slice change: %#v", history)
	}
}

func TestSessionManagerPreloadFastPath(t *testing.T) {
	dir := t.TempDir()
	artifactPath := filepath.Join(dir, "input.docx")
	if err := os.WriteFile(artifactPath, []byte("hello"), 0o644); err != nil {
		t.Fatalf("write artifact: %v", err)
	}
	payload := Session{
		Key: "discord:123@abc",
		Messages: []providers.Message{
			{Role: "user", Content: "hello"},
			{Role: "assistant", Content: "world"},
		},
		Artifacts: []Artifact{
			{Role: "input", Path: artifactPath, Label: "input.docx", Source: "test", Updated: time.Now().UTC()},
		},
		Created: time.Now().UTC(),
		Updated: time.Now().UTC(),
	}
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, payload.Key+".json"), data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	sm := NewSessionManager(dir)
	history := sm.GetHistory(payload.Key)
	if len(history) != 2 {
		t.Fatalf("expected 2 messages preloaded, got %d", len(history))
	}
	if history[0].Content != "hello" || history[1].Content != "world" {
		t.Fatalf("unexpected preloaded history: %#v", history)
	}
	artifacts := sm.GetArtifacts(payload.Key)
	if len(artifacts) != 1 || artifacts[0].Path != artifactPath {
		t.Fatalf("unexpected preloaded artifacts: %#v", artifacts)
	}
}

func TestSessionManagerPreloadTimeoutDoesNotBlockConstructor(t *testing.T) {
	dir := t.TempDir()

	prevTimeout := sessionLoadTimeout
	prevReadDir := readDir
	prevReadFile := readFile
	defer func() {
		sessionLoadTimeout = prevTimeout
		readDir = prevReadDir
		readFile = prevReadFile
	}()

	sessionLoadTimeout = 20 * time.Millisecond
	release := make(chan struct{})
	readDir = func(string) ([]os.DirEntry, error) {
		<-release
		return nil, nil
	}

	start := time.Now()
	sm := NewSessionManager(dir)
	elapsed := time.Since(start)
	if elapsed > 120*time.Millisecond {
		t.Fatalf("constructor blocked too long: %v", elapsed)
	}
	if err := sm.LoadError(); err == nil {
		t.Fatalf("expected preload timeout error to be recorded")
	} else if !IsLoadTimedOut(err) {
		t.Fatalf("expected recorded preload error to be classified as timeout, got %v", err)
	}

	// Let background preload goroutine finish before restoring globals.
	close(release)
	time.Sleep(5 * time.Millisecond)
}

func TestSessionManagerRegisterArtifactsDedupsAndBuildsContext(t *testing.T) {
	dir := t.TempDir()
	inputPath := filepath.Join(dir, ".sciclaw", "inbound", "discord", "123", "source.docx")
	outputPath := filepath.Join(dir, "outputs", "report.docx")
	if err := os.MkdirAll(filepath.Dir(inputPath), 0o755); err != nil {
		t.Fatalf("mkdir input: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		t.Fatalf("mkdir output: %v", err)
	}
	if err := os.WriteFile(inputPath, []byte("input"), 0o644); err != nil {
		t.Fatalf("write input: %v", err)
	}
	if err := os.WriteFile(outputPath, []byte("output"), 0o644); err != nil {
		t.Fatalf("write output: %v", err)
	}

	sm := NewSessionManager("")
	sm.RegisterArtifacts("discord:test",
		Artifact{Role: "input", Path: inputPath, Label: "source.docx", Source: "inbound_media"},
		Artifact{Role: "output", Path: outputPath, Label: "report.docx", Source: "write_file"},
		Artifact{Role: "output", Path: outputPath, Label: "report.docx", Source: "message"},
	)

	artifacts := sm.GetArtifacts("discord:test")
	if len(artifacts) != 2 {
		t.Fatalf("expected 2 artifacts after dedup, got %#v", artifacts)
	}

	context := sm.BuildArtifactContext("discord:test", dir)
	if !strings.Contains(context, "## Working Artifacts") {
		t.Fatalf("expected working artifact header, got %q", context)
	}
	if !strings.Contains(context, "source.docx -> .sciclaw/inbound/discord/123/source.docx") {
		t.Fatalf("expected relative input path, got %q", context)
	}
	if !strings.Contains(context, "report.docx -> outputs/report.docx") {
		t.Fatalf("expected relative output path, got %q", context)
	}
	if !strings.Contains(context, "canonical local paths") {
		t.Fatalf("expected canonical-path guidance, got %q", context)
	}
}

func TestSessionManagerCompactsLargeBulkyToolMessage(t *testing.T) {
	sm := NewSessionManager("")
	content := strings.Repeat("x", durableToolContentSoftLimit+100)
	sm.AddFullMessage("discord:test", providers.Message{
		Role:       "tool",
		ToolName:   "read_file",
		ToolCallID: "call_1",
		Content:    content,
	})

	history := sm.GetHistory("discord:test")
	if len(history) != 1 {
		t.Fatalf("expected 1 history message, got %d", len(history))
	}
	if history[0].Content == content {
		t.Fatalf("expected large tool output to be compacted")
	}
	if !strings.Contains(history[0].Content, "omitted from durable session history") {
		t.Fatalf("expected durable-history compaction marker, got %q", history[0].Content)
	}
	if history[0].ToolName != "read_file" || history[0].ToolCallID != "call_1" {
		t.Fatalf("expected tool metadata preserved, got %#v", history[0])
	}
}

func TestSessionManagerKeepsSmallToolMessageVerbatim(t *testing.T) {
	sm := NewSessionManager("")
	content := "short listing"
	sm.AddFullMessage("discord:test", providers.Message{
		Role:       "tool",
		ToolName:   "list_dir",
		ToolCallID: "call_1",
		Content:    content,
	})

	history := sm.GetHistory("discord:test")
	if len(history) != 1 {
		t.Fatalf("expected 1 history message, got %d", len(history))
	}
	if history[0].Content != content {
		t.Fatalf("expected small tool output to remain verbatim, got %q", history[0].Content)
	}
}

func TestSessionManagerCompactsHugeUnknownToolMessage(t *testing.T) {
	sm := NewSessionManager("")
	content := strings.Repeat("z", durableToolContentHardLimit+10)
	sm.AddFullMessage("discord:test", providers.Message{
		Role:       "tool",
		ToolName:   "custom_tool",
		ToolCallID: "call_1",
		Content:    content,
	})

	history := sm.GetHistory("discord:test")
	if len(history) != 1 {
		t.Fatalf("expected 1 history message, got %d", len(history))
	}
	if history[0].Content == content {
		t.Fatalf("expected huge unknown tool output to be compacted")
	}
	if !strings.Contains(history[0].Content, "custom_tool") {
		t.Fatalf("expected tool name preserved in compact summary, got %q", history[0].Content)
	}
}

func TestSessionHelpersExposeCompactionState(t *testing.T) {
	if !WouldCompactToolMessage("read_file", durableToolContentSoftLimit+50) {
		t.Fatal("expected read_file to compact above soft limit")
	}
	if WouldCompactToolMessage("exec", durableToolContentSoftLimit+50) {
		t.Fatal("did not expect exec to compact above soft limit")
	}
	if !WouldCompactToolMessage("exec", durableToolContentHardLimit) {
		t.Fatal("expected hard limit to compact any tool")
	}
	if !IsCompactedToolMessageContent("Tool output from `read_file` omitted from durable session history for efficiency (1800 chars, 20 lines). Re-run the tool if full content is needed.") {
		t.Fatal("expected compaction placeholder to be detected")
	}
	if IsCompactedToolMessageContent("plain output") {
		t.Fatal("did not expect plain output to be detected as compacted")
	}
}
