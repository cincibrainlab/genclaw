package agent

import (
	"path/filepath"

	"github.com/sipeed/picoclaw/pkg/paths"
)

func workspaceSessionDirs(workspace, workspaceState string) (string, []string) {
	var legacy []string
	if paths.ValidateWorkspace(workspace) == nil && (paths.LegacyRuntime() || !paths.IsPicoClawPath(filepath.Join(workspace, "sessions"))) && filepath.Clean(workspaceState) != filepath.Clean(workspace) {
		legacy = append(legacy, filepath.Join(workspace, "sessions"))
	}
	return filepath.Join(workspaceState, "sessions"), legacy
}
