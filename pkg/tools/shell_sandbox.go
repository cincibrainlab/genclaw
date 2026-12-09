package tools

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

const (
	execSandboxEnv     = "GENCLAW_EXEC_SANDBOX"
	execSandboxRootEnv = "GENCLAW_EXEC_SANDBOX_ROOT"
	execSandboxBinary  = "/usr/bin/bwrap"
)

func (t *ExecTool) isolatedCommand(ctx context.Context, mode, cwd, command string) (*exec.Cmd, error) {
	if mode != "bubblewrap" {
		return nil, errors.New("invalid shell isolation mode")
	}
	if !t.restrictToWorkspace {
		return nil, errors.New("shell isolation requires workspace restriction")
	}
	root := os.Getenv(execSandboxRootEnv)
	if err := verifyShellSandboxRuntime(root); err != nil {
		return nil, err
	}
	args, err := isolatedShellArgs(root, t.workingDir, cwd, command)
	if err != nil {
		return nil, err
	}

	// The launcher also starts without any gateway environment.
	cmd := exec.CommandContext(ctx, execSandboxBinary, args...)
	cmd.Env = []string{}
	cmd.Dir = "/"
	return cmd, nil
}

func isolatedShellArgs(root, workspace, cwd, command string) ([]string, error) {
	// The deployment owns the root directory and maps each routed workspace
	// to a direct child. Only that child is mounted in the job namespace.
	if !filepath.IsAbs(root) || !filepath.IsAbs(workspace) {
		return nil, errors.New("shell isolation requires absolute workspace bindings")
	}
	root = filepath.Clean(root)
	workspace = filepath.Clean(workspace)
	if root == "/" || filepath.Dir(workspace) != root {
		return nil, errors.New("shell isolation requires a single mapped workspace below its workspace root")
	}
	for _, reserved := range []string{"/usr", "/bin", "/lib", "/lib64", "/opt", "/proc", "/dev", "/etc", "/sys", "/tmp/genclaw-shell"} {
		if pathWithinRoot(workspace, reserved) || pathWithinRoot(reserved, workspace) {
			return nil, errors.New("shell workspace conflicts with sandbox runtime paths")
		}
	}
	for _, path := range []string{root, workspace} {
		real, err := filepath.EvalSymlinks(path)
		if err != nil || real != path {
			return nil, errors.New("shell isolation requires a stable workspace directory without symlinks")
		}
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			return nil, errors.New("shell isolation requires an existing workspace directory")
		}
	}
	workingDir, err := filepath.EvalSymlinks(cwd)
	if err != nil || !pathWithinRoot(workingDir, workspace) {
		return nil, errors.New("shell working directory is outside the isolated workspace")
	}

	return []string{
		"--unshare-user", "--disable-userns", "--unshare-pid", "--unshare-net", "--unshare-ipc", "--unshare-uts",
		"--die-with-parent", "--new-session", "--cap-drop", "ALL", "--clearenv",
		"--ro-bind", "/usr", "/usr",
		"--ro-bind", "/bin", "/bin",
		"--ro-bind-try", "/lib", "/lib",
		"--ro-bind-try", "/lib64", "/lib64",
		"--ro-bind-try", "/opt/quarto", "/opt/quarto",
		"--ro-bind-try", "/etc/alternatives", "/etc/alternatives",
		"--proc", "/proc", "--dev", "/dev",
		"--size", "67108864", "--tmpfs", "/tmp/genclaw-shell",
		"--bind", workspace, workspace,
		"--remount-ro", "/",
		"--chdir", workingDir,
		"--setenv", "PATH", "/usr/local/bin:/usr/bin:/bin",
		"--setenv", "HOME", "/tmp/genclaw-shell",
		"--setenv", "TMPDIR", "/tmp/genclaw-shell",
		"--setenv", "LANG", "C.UTF-8",
		"--", "/bin/sh", "-c", command,
	}, nil
}
