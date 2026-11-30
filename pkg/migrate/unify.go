package migrate

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	appconfig "github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/paths"
	"github.com/sipeed/picoclaw/pkg/routing"
)

// AutomaticUnify migrates once per root triple. A nil result means an earlier
// successful entrypoint migration was already completed.
func AutomaticUnify(legacyRoot, userRoot, stateRoot string) (*Result, error) {
	return lockedUnify(legacyRoot, userRoot, stateRoot, true)
}

// RunUnify serializes manual migrations with automatic migrations and verifies
// the receipt before releasing the entrypoint lock.
func RunUnify(legacyRoot, userRoot, stateRoot string) (*Result, error) {
	return lockedUnify(legacyRoot, userRoot, stateRoot, false)
}

func lockedUnify(legacyRoot, userRoot, stateRoot string, automatic bool) (*Result, error) {
	roots, physical, err := unifyRoots(legacyRoot, userRoot, stateRoot)
	if err != nil {
		return nil, err
	}
	state, err := unifyOpenRoot(roots[2], true)
	if err != nil {
		return nil, err
	}
	defer state.Close()
	lock, err := state.OpenFile(".unify-entry.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if err := unifyLock(lock); err != nil {
		return nil, err
	}
	defer unifyUnlock(lock)
	pending, err := state.OpenFile(".unify-pending", os.O_RDONLY, 0)
	if err == nil {
		pending.Close()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	} else if automatic {
		marker, openErr := state.OpenFile(".unify-entry-complete", os.O_RDONLY, 0)
		if openErr == nil {
			data, readErr := io.ReadAll(io.LimitReader(marker, 16384))
			marker.Close()
			var fields []string
			if readErr == nil && json.Unmarshal(data, &fields) == nil && len(fields) == 4 &&
				fields[0] == physical[0] && fields[1] == physical[1] && fields[2] == physical[2] && fields[3] != "" {
				current, currentErr := state.OpenFile(".unify-complete", os.O_RDONLY, 0)
				if currentErr == nil {
					currentData, currentErr := io.ReadAll(io.LimitReader(current, 16384))
					current.Close()
					if currentErr == nil && bytes.Equal(data, currentData) {
						return nil, nil
					}
				} else if !errors.Is(currentErr, fs.ErrNotExist) {
					return nil, currentErr
				}
			}
		} else if !errors.Is(openErr, fs.ErrNotExist) {
			return nil, openErr
		}
	}
	pending, err = state.OpenFile(".unify-pending", os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	err = errors.Join(pending.Sync(), pending.Close())
	if err != nil {
		return nil, err
	}
	if err := state.SyncDir("."); err != nil {
		return nil, err
	}
	result, err := Unify(legacyRoot, userRoot, stateRoot, false)
	if err != nil {
		return result, err
	}
	if err := VerifyUnifyCompletion(legacyRoot, userRoot, stateRoot, result); err != nil {
		return result, err
	}
	if err := state.Remove(".unify-entry-complete"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return result, err
	}
	if err := unifyCopy(state, ".unify-entry-complete", []byte(result.unifyReceipt), &Result{}); err != nil {
		return result, err
	}
	if err := state.Remove(".unify-pending"); err != nil {
		return result, err
	}
	if err := state.SyncDir("."); err != nil {
		return result, err
	}
	return result, nil
}

// Unify requires a trusted local filesystem and stopped legacy writers.
func Unify(legacyRoot, userRoot, stateRoot string, dryRun bool) (_ *Result, retErr error) {
	result := &Result{}
	roots, physicalRoots, err := unifyRoots(legacyRoot, userRoot, stateRoot)
	if err != nil {
		return result, err
	}
	legacyRoot, userRoot, stateRoot = roots[0], roots[1], roots[2]
	preflight := true
	defer func() {
		if !dryRun && preflight && retErr != nil {
			if err := unifyInvalidateExistingMarker(stateRoot); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf("invalidate completion marker: %w", err))
			}
		}
	}()
	source, err := unifyOpenRoot(legacyRoot, false)
	if err != nil {
		return result, err
	}
	defer source.Close()
	configFile, err := source.OpenFile("config.json", os.O_RDONLY, 0)
	if err != nil {
		return result, errors.New("cannot read legacy config")
	}
	defer configFile.Close()
	if !dryRun {
		if err := unifyLock(configFile); err != nil {
			return result, err
		}
		defer unifyUnlock(configFile)
	}
	data, err := io.ReadAll(configFile)
	if err != nil {
		return result, errors.New("cannot read legacy config")
	}
	legacyConfig, err := appconfig.ParseConfig(data)
	if err != nil {
		return result, errors.New("invalid migration config")
	}
	data, _, routedDirs, err := unifyRewriteConfig(data, legacyRoot, userRoot)
	if err != nil {
		return result, err
	}
	needsUser := false
	err = source.walk(".", func(path string, entry fs.DirEntry) error {
		needsUser = needsUser || unifyUserFile(path)
		f, err := source.OpenFile(path, os.O_RDONLY, 0)
		if err != nil {
			return err
		}
		f.Close()
		return nil
	})
	if err != nil {
		return result, err
	}
	if dryRun {
		return result, nil
	}
	state, err := unifyOpenRoot(stateRoot, true)
	if err != nil {
		return result, err
	}
	defer state.Close()
	// The destination config takes precedence over the legacy config.
	// Inspect it before choosing locks; recheck after locking below.
	configBeforeLock, openErr := state.OpenFile("config.json", os.O_RDONLY, 0)
	if openErr == nil {
		before, readErr := io.ReadAll(configBeforeLock)
		configBeforeLock.Close()
		if readErr != nil {
			return result, errors.New("cannot read destination config")
		}
		_, _, routedDirs, err = unifyRewriteConfig(before, legacyRoot, userRoot)
		if err != nil {
			return result, err
		}
	} else if !errors.Is(openErr, fs.ErrNotExist) {
		return result, openErr
	}
	needsUser = needsUser || len(routedDirs) != 0
	var user *unifyRoot
	userLocked := false
	lockRoots := []*unifyRoot{state}
	info, statErr := os.Lstat(userRoot)
	if statErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return result, errors.New("unsafe migration root")
	}
	if needsUser || (statErr == nil && info.IsDir()) {
		user, err = unifyOpenRoot(userRoot, needsUser)
		if err != nil && (needsUser || !errors.Is(err, fs.ErrPermission)) {
			return result, err
		}
		if user != nil {
			defer user.Close()
			lockRoots = append(lockRoots, user)
			if physicalRoots[1] < physicalRoots[2] {
				lockRoots[0], lockRoots[1] = lockRoots[1], lockRoots[0]
			}
		}
	}
	for _, root := range lockRoots {
		lock, err := unifyOpenLock(root)
		if err != nil {
			if root == user && !needsUser && errors.Is(err, fs.ErrPermission) {
				continue
			}
			return result, err
		}
		defer lock.Close()
		if err := unifyLock(lock); err != nil {
			return result, err
		}
		defer unifyUnlock(lock)
		if root == user {
			userLocked = true
		}
	}
	if err := state.Remove(".unify-complete"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return result, err
	}
	if err := state.SyncDir("."); err != nil {
		return result, err
	}
	preflight = false
	entries, err := os.ReadDir(stateRoot)
	if err != nil {
		return result, err
	}
	for _, name := range []string{"config.json", "auth.json"} {
		f, err := state.OpenFile(name, os.O_RDONLY, 0)
		if err == nil {
			f.Close()
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return result, err
		}
		for _, entry := range entries {
			if entry.Name() == name+".bak" || (strings.HasPrefix(entry.Name(), name+".") && strings.HasSuffix(entry.Name(), ".bak")) {
				return result, fmt.Errorf("missing destination %s with backup %s; inspect and restore the destination before retrying", name, entry.Name())
			}
		}
	}
	existingConfig := false
	configChanged := false
	configDest, err := state.OpenFile("config.json", os.O_RDONLY, 0)
	if err == nil {
		existingConfig = true
		data, err = io.ReadAll(configDest)
		configDest.Close()
		if err != nil {
			return result, errors.New("cannot read destination config")
		}
		data, configChanged, routedDirs, err = unifyRewriteConfig(data, legacyRoot, userRoot)
		if err != nil {
			return result, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return result, err
	}
	if !userLocked && len(routedDirs) != 0 {
		return result, errors.New("destination config changed during migration; retry")
	}
	for _, dir := range routedDirs {
		if err := user.MkdirAll(dir, 0700); err != nil {
			return result, fmt.Errorf("create routed workspace: %w", err)
		}
	}
	effectiveConfig, err := appconfig.ParseConfig(data)
	if err != nil {
		return result, errors.New("migrated config is not usable")
	}
	err = source.walk(".", func(path string, entry fs.DirEntry) error {
		if path == "config.json" || path == ".unify-complete" || path == ".migration.lock" {
			return nil
		}
		file, err := source.OpenFile(path, os.O_RDONLY, 0)
		if err != nil {
			return err
		}
		info, err := file.Stat()
		if err != nil {
			file.Close()
			return err
		}
		target, name := state, path
		workspaceName, relative := "", ""
		if strings.HasPrefix(path, "workspace/") {
			workspaceName, relative = "default", strings.TrimPrefix(path, "workspace/")
		} else if strings.HasPrefix(path, "workspaces/") {
			workspaceName, relative, _ = strings.Cut(strings.TrimPrefix(path, "workspaces/"), "/")
		}
		if workspaceName != "" && relative != "" {
			if relative == "state.json" {
				prefix := strings.TrimSuffix(path, "state.json")
				newer, statErr := source.OpenFile(prefix+"state/state.json", os.O_RDONLY, 0)
				if statErr == nil {
					newer.Close()
					file.Close()
					result.FilesSkipped++
					result.Warnings = append(result.Warnings, "skipped older workspace state: "+path)
					return nil
				}
				if !errors.Is(statErr, fs.ErrNotExist) {
					file.Close()
					return statErr
				}
				relative = "state/state.json"
			}
			part, _, _ := strings.Cut(relative, "/")
			switch part {
			case "sessions", "state", "inbound", "hooks", ".venv", "heartbeat.log":
				stateDir := paths.WorkspaceStateDirForRoots(filepath.Join(userRoot, "workspaces", workspaceName), userRoot, stateRoot)
				name, err = filepath.Rel(stateRoot, filepath.Join(stateDir, relative))
				if err != nil {
					file.Close()
					return err
				}
			default:
				target = user
				name = filepath.Join("workspaces", workspaceName, relative)
			}
		} else {
			part, _, _ := strings.Cut(path, "/")
			switch part {
			case "profile", "skills", "templates", "backups", "addons":
				target = user
			}
		}
		defer file.Close()
		if path == "auth.json" {
			mode := info.Mode().Perm() & 0600
			if mode&0400 == 0 {
				return errors.New("legacy auth must be readable by its owner")
			}
			existingFile, statErr := state.OpenFile(path, os.O_RDONLY, 0)
			if statErr == nil {
				existing, statErr := existingFile.Stat()
				existingFile.Close()
				if statErr != nil {
					return statErr
				}
				if info.ModTime().After(existing.ModTime()) {
					return unifyReplaceMode(state, path, file, result, mode, info.ModTime())
				}
			} else if !errors.Is(statErr, fs.ErrNotExist) {
				return statErr
			}
			return unifyCopyMode(target, name, file, result, mode, info.ModTime(), false)
		}
		mode := info.Mode().Perm()&0700 | 0400
		if workspaceName != "" && strings.HasPrefix(relative, "sessions/") &&
			!strings.Contains(strings.TrimPrefix(relative, "sessions/"), "/") && filepath.Ext(relative) == ".json" {
			oldWorkspace := filepath.Join(legacyRoot, "workspaces", workspaceName)
			if strings.HasPrefix(path, "workspace/") {
				oldWorkspace = filepath.Join(legacyRoot, "workspace")
			}
			newWorkspace := filepath.Join(userRoot, "workspaces", workspaceName)
			return unifySession(state, name, file, mode, oldWorkspace, newWorkspace, legacyConfig, effectiveConfig, result)
		}
		return unifyCopyMode(target, name, file, result, mode, time.Time{}, true)
	})
	if err != nil {
		return result, err
	}
	if _, err := appconfig.ParseConfig(data); err != nil {
		return result, errors.New("migrated config is not usable")
	}
	if !existingConfig {
		err = unifyCopy(state, "config.json", data, result)
		result.ConfigMigrated = err == nil
	} else if !configChanged {
		result.FilesSkipped++
	} else {
		err = unifyReplace(state, "config.json", data, result)
		result.ConfigMigrated = err == nil
	}
	if err != nil {
		return result, err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return result, err
	}
	marker, err := json.Marshal(append(physicalRoots, hex.EncodeToString(nonce[:])))
	if err != nil {
		return result, err
	}
	err = unifyCopy(state, ".unify-complete", marker, &Result{})
	if err == nil {
		result.unifyReceipt = string(marker)
	}
	return result, err
}

func unifySession(state *unifyRoot, name string, source io.Reader, mode os.FileMode, oldWorkspace, newWorkspace string, legacy, effective *appconfig.Config, result *Result) error {
	data, err := io.ReadAll(source)
	if err != nil {
		return err
	}
	skipped := result.FilesSkipped
	if err := unifyCopyMode(state, name, bytes.NewReader(data), result, mode, time.Time{}, true); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	var key string
	if json.Unmarshal(data, &fields) != nil || json.Unmarshal(fields["key"], &key) != nil {
		return nil
	}
	newKey := routing.RebaseSessionKey(key, oldWorkspace, newWorkspace, legacy)
	if newKey == key {
		newKey = routing.RebaseSessionKey(key, oldWorkspace, newWorkspace, effective)
	}
	if newKey == key || newKey != filepath.Base(newKey) || strings.ContainsAny(newKey, `/\`) {
		return nil
	}
	// Only alias the source if its original destination was not a conflict.
	original, err := state.OpenFile(name, os.O_RDONLY, 0)
	if err != nil {
		if result.FilesSkipped > skipped || errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	existing, err := io.ReadAll(original)
	original.Close()
	if err != nil || !bytes.Equal(existing, data) {
		return err
	}
	// A session's embedded key, not its filename, is the manager's identity.
	// ponytail: scans a session directory per alias; index keys if histories grow large.
	conflict := false
	err = state.walk(filepath.Dir(name), func(path string, entry fs.DirEntry) error {
		if filepath.ToSlash(filepath.Dir(path)) != filepath.ToSlash(filepath.Dir(name)) || filepath.Ext(path) != ".json" {
			return nil
		}
		f, err := state.OpenFile(path, os.O_RDONLY, 0)
		if err != nil {
			return err
		}
		var stored struct {
			Key string `json:"key"`
		}
		decodeErr := json.NewDecoder(f).Decode(&stored)
		f.Close()
		if decodeErr == nil && stored.Key == newKey {
			conflict = true
		}
		return nil
	})
	if err != nil {
		return err
	}
	if conflict {
		result.FilesSkipped++
		result.Warnings = append(result.Warnings, "skipped existing session: "+newKey)
		return nil
	}
	fields["key"], err = json.Marshal(newKey)
	if err != nil {
		return err
	}
	alias, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	aliasName := newKey + ".json"
	for {
		skipped := result.FilesSkipped
		if err := unifyCopyMode(state, filepath.Join(filepath.Dir(name), aliasName), bytes.NewReader(alias), result, mode, time.Time{}, true); err != nil {
			return err
		}
		if result.FilesSkipped == skipped {
			return nil
		}
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return err
		}
		aliasName = "migration-" + hex.EncodeToString(nonce[:]) + ".json"
	}
}

func unifyUserFile(path string) bool {
	if strings.HasPrefix(path, "workspace/") {
		path = strings.TrimPrefix(path, "workspace/")
	} else if strings.HasPrefix(path, "workspaces/") {
		_, relative, ok := strings.Cut(strings.TrimPrefix(path, "workspaces/"), "/")
		if !ok || relative == "" {
			return false
		}
		path = relative
	} else {
		part, _, _ := strings.Cut(path, "/")
		switch part {
		case "profile", "skills", "templates", "backups", "addons":
			return true
		}
		return false
	}
	part, _, _ := strings.Cut(path, "/")
	switch part {
	case "sessions", "state", "state.json", "inbound", "hooks", ".venv", "heartbeat.log":
		return false
	}
	return true
}

func unifyRoots(legacyRoot, userRoot, stateRoot string) ([]string, []string, error) {
	roots := []string{legacyRoot, userRoot, stateRoot}
	var physicalRoots []string
	for i, root := range roots {
		if strings.TrimSpace(root) == "" {
			return nil, nil, errors.New("empty migration root")
		}
		var err error
		roots[i], err = filepath.Abs(root)
		if err != nil {
			return nil, nil, err
		}
		physical, err := unifyPhysicalPath(roots[i])
		if err != nil {
			return nil, nil, err
		}
		for j := 0; j < i; j++ {
			if unifyWithin(roots[i], roots[j]) || unifyWithin(roots[j], roots[i]) || unifyWithin(physical, physicalRoots[j]) || unifyWithin(physicalRoots[j], physical) {
				return nil, nil, errors.New("migration roots overlap")
			}
		}
		physicalRoots = append(physicalRoots, physical)
	}
	return roots, physicalRoots, nil
}

// VerifyUnifyCompletion verifies the marker against the roots and result of
// the current successful, non-dry-run Unify call. Never reuse an earlier
// result after any later attempt; its marker may be impossible to remove.
// Callers must first check Unify's error. Marker existence alone is not proof.
func VerifyUnifyCompletion(legacyRoot, userRoot, stateRoot string, result *Result) error {
	roots, physical, err := unifyRoots(legacyRoot, userRoot, stateRoot)
	if err != nil {
		return err
	}
	if result == nil || result.unifyReceipt == "" {
		return errors.New("no successful migration attempt")
	}
	var marker []string
	if json.Unmarshal([]byte(result.unifyReceipt), &marker) != nil || len(marker) != 4 ||
		marker[0] != physical[0] || marker[1] != physical[1] || marker[2] != physical[2] {
		return errors.New("migration receipt does not match roots")
	}
	state, err := unifyOpenRoot(roots[2], false)
	if err != nil {
		return err
	}
	defer state.Close()
	f, err := state.OpenFile(".unify-complete", os.O_RDONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(len(result.unifyReceipt)+1)))
	if err != nil {
		return err
	}
	if string(data) != result.unifyReceipt {
		return errors.New("migration completion marker does not match attempt")
	}
	return nil
}

// The marker describes the latest attempt for a state root, not a reusable
// completion claim for other roots. Serialize invalidation with migrations.
func unifyInvalidateExistingMarker(stateRoot string) error {
	root, err := unifyOpenRoot(stateRoot, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	lock, err := unifyOpenLock(root)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := unifyLock(lock); err != nil {
		return err
	}
	defer unifyUnlock(lock)
	if err := root.Remove(".unify-complete"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return root.SyncDir(".")
}

func unifyOpenLock(root *unifyRoot) (*os.File, error) {
	return root.OpenFile(".migration.lock", os.O_CREATE|os.O_RDWR, 0600)
}

func unifyRewriteConfig(data []byte, legacyRoot, userRoot string) ([]byte, bool, []string, error) {
	var config map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if !json.Valid(data) || decoder.Decode(&config) != nil || config == nil {
		return nil, false, nil, errors.New("invalid migration config")
	}
	if _, err := appconfig.ParseConfig(data); err != nil {
		return nil, false, nil, errors.New("invalid migration config")
	}
	agents, _ := config["agents"].(map[string]any)
	defaults, _ := agents["defaults"].(map[string]any)
	changed := false
	rewrite := func(fields map[string]any, key string) string {
		workspace, ok := fields[key].(string)
		if !ok {
			return ""
		}
		workspace = filepath.Clean(expandHome(workspace))
		if workspace == filepath.Join(legacyRoot, "workspace") {
			fields[key] = filepath.Join(userRoot, "workspaces", "default")
			changed = true
			return filepath.Join("workspaces", "default")
		} else if rel, err := filepath.Rel(filepath.Join(legacyRoot, "workspaces"), workspace); err == nil &&
			rel != "." && rel != ".." && !strings.Contains(rel, string(filepath.Separator)) {
			destination := filepath.Join(userRoot, "workspaces", rel)
			if workspace == destination {
				return ""
			}
			fields[key] = destination
			changed = true
			return filepath.Join("workspaces", rel)
		}
		return ""
	}
	rewrite(defaults, "workspace")
	rewrite(defaults, "shared_workspace")
	routing, _ := config["routing"].(map[string]any)
	mappings, _ := routing["mappings"].([]any)
	var routedDirs []string
	for _, value := range mappings {
		mapping, _ := value.(map[string]any)
		if dir := rewrite(mapping, "workspace"); dir != "" {
			routedDirs = append(routedDirs, dir)
		}
	}
	if !changed {
		return data, false, routedDirs, nil
	}
	updated, err := json.MarshalIndent(config, "", "  ")
	return updated, true, routedDirs, err
}

func unifyReplace(root *unifyRoot, name string, data []byte, result *Result) error {
	return unifyReplaceMode(root, name, bytes.NewReader(data), result, 0600, time.Time{})
}

func unifyReplaceMode(root *unifyRoot, name string, data io.Reader, result *Result, mode os.FileMode, modTime time.Time) error {
	original, err := root.OpenFile(name, os.O_RDONLY, 0)
	if err != nil {
		return err
	}
	info, err := original.Stat()
	if err != nil {
		original.Close()
		return err
	}
	defer original.Close()
	backup := name + ".bak"
	for i := 1; ; i++ {
		f, err := root.OpenFile(backup, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, fs.ErrExist) {
			backup = fmt.Sprintf("%s.%d.bak", name, i)
			continue
		}
		if err != nil {
			return err
		}
		if err := f.Chmod(info.Mode().Perm() & 0600); err != nil {
			f.Close()
			_ = root.Remove(backup)
			return err
		}
		_, writeErr := io.Copy(f, original)
		syncErr := f.Sync()
		closeErr := f.Close()
		if writeErr != nil || syncErr != nil || closeErr != nil {
			_ = root.Remove(backup)
			return errors.Join(writeErr, syncErr, closeErr)
		}
		break
	}
	if err := original.Close(); err != nil {
		return err
	}
	result.BackupsCreated++
	if err := root.SyncDir("."); err != nil {
		return err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	temp := ".migration-" + hex.EncodeToString(nonce[:])
	f, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	_, writeErr := io.Copy(f, data)
	if writeErr == nil && !modTime.IsZero() {
		writeErr = root.Chtimes(temp, modTime)
	}
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		return errors.Join(writeErr, syncErr, closeErr)
	}
	if err := root.Rename(temp, name); err != nil {
		return err
	}
	if err := root.SyncDir("."); err != nil {
		return err
	}
	result.FilesCopied++
	return nil
}

func unifyWithin(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func unifyPhysicalPath(path string) (string, error) {
	current := path
	for {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			rel, err := filepath.Rel(current, path)
			if err != nil {
				return "", err
			}
			return filepath.Join(resolved, rel), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", err
		}
		current = parent
	}
}

var errUnifyDirectoryConflict = errors.New("directory conflicts with regular file")

// unifyCopy creates a private file without replacing an existing destination.
func unifyCopy(root *unifyRoot, name string, data []byte, result *Result) error {
	return unifyCopyMode(root, name, bytes.NewReader(data), result, 0600, time.Time{}, false)
}

func unifyCopyMode(root *unifyRoot, name string, data io.Reader, result *Result, mode os.FileMode, modTime time.Time, optional bool) error {
	return unifyCopyWithMkdir(root, name, data, result, mode, modTime, optional, root.MkdirAll)
}

func unifyCopyWithMkdir(root *unifyRoot, name string, data io.Reader, result *Result, mode os.FileMode, modTime time.Time, optional bool, mkdir func(string, os.FileMode) error) error {
	destination := name
	if err := mkdir(filepath.Dir(name), 0700); err != nil {
		if optional && errors.Is(err, errUnifyDirectoryConflict) {
			result.FilesSkipped++
			result.Warnings = append(result.Warnings, "skipped existing file: "+destination)
			return nil
		}
		return err
	}
	parent, err := root.Subdir(filepath.Dir(name))
	if err != nil {
		return err
	}
	defer parent.Close()
	root = parent
	name = filepath.Base(name)
	existing, err := root.OpenFile(name, os.O_RDONLY, 0)
	if err != nil && optional {
		dir, dirErr := root.Subdir(name)
		if dirErr == nil {
			dir.Close()
			result.FilesSkipped++
			result.Warnings = append(result.Warnings, "skipped existing directory: "+destination)
			return nil
		}
	}
	if err == nil {
		existing.Close()
		result.FilesSkipped++
		result.Warnings = append(result.Warnings, "skipped existing file: "+destination)
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	temp := ".migration-" + hex.EncodeToString(nonce[:])
	f, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	_, writeErr := io.Copy(f, data)
	if writeErr == nil && !modTime.IsZero() {
		writeErr = root.Chtimes(temp, modTime)
	}
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		return errors.Join(writeErr, syncErr, closeErr)
	}
	if err := root.Link(temp, name); errors.Is(err, fs.ErrExist) {
		existing, statErr := root.OpenFile(name, os.O_RDONLY, 0)
		if statErr != nil {
			if optional {
				dir, dirErr := root.Subdir(name)
				if dirErr == nil {
					dir.Close()
					result.FilesSkipped++
					result.Warnings = append(result.Warnings, "skipped existing directory: "+destination)
					return nil
				}
			}
			return fmt.Errorf("unsafe destination: %s", name)
		}
		existing.Close()
		result.FilesSkipped++
		result.Warnings = append(result.Warnings, "skipped existing file: "+destination)
		return nil
	} else if err != nil {
		return err
	}
	if err := root.SyncDir(filepath.Dir(name)); err != nil {
		return err
	}
	result.FilesCopied++
	return nil
}
