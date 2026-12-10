package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/sipeed/picoclaw/cmd/picoclaw/tui"
	"github.com/sipeed/picoclaw/pkg/paths"
)

const defaultGHCRImage = "ghcr.io/drpedapati/sciclaw"
const githubRawBaseURL = "https://raw.githubusercontent.com/drpedapati/sciclaw"

type vmHelperFiles struct {
	scriptPath    string
	templatePath  string
	toolchainPath string
	cleanupDir    string
}

var runAppTUI = tui.RunLocal

func tuiCmd() {
	runAppTUI()
}

func vmCmd() {
	// Intercept the TUI subcommand — runs pure Go, no bash delegation.
	if len(os.Args) > 2 && os.Args[2] == "tui" {
		tui.RunVM()
		return
	}

	helper, err := resolveVMHelperFiles()
	if err != nil {
		fmt.Printf("Error: VM helper setup failed: %v\n", err)
		os.Exit(1)
	}
	if helper.cleanupDir != "" {
		defer os.RemoveAll(helper.cleanupDir)
	}

	cmd := exec.Command("bash", append([]string{helper.scriptPath}, os.Args[2:]...)...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	cmd.Env = append(os.Environ(),
		"SCICLAW_VM_CLOUD_INIT_TEMPLATE="+helper.templatePath,
		"SCICLAW_VM_TOOLCHAIN_ENV="+helper.toolchainPath,
		"SCICLAW_VM_CMD_LABEL="+invokedCLIName()+" vm",
		"SCICLAW_HOST_VERSION="+version, // override toolchain.env so VM matches host
	)
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitCode())
		}
		fmt.Printf("Error: failed to execute VM helper: %v\n", err)
		os.Exit(1)
	}
}

func dockerCmd() {
	args := os.Args[2:]
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		printDockerHelp()
		return
	}

	image := defaultContainerImageRef()
	sub := args[0]
	switch sub {
	case "pull":
		if len(args) > 1 {
			image = args[1]
		}
		runAndExit("docker", "pull", image)
	case "doctor":
		if len(args) > 1 {
			image = args[1]
		}
		runAndExit("docker", "run", "--rm", image, "doctor")
	case "gateway":
		if len(args) > 1 {
			image = args[1]
		}
		if err := paths.ValidateHomes(); err != nil {
			fmt.Printf("Error: %v\n", err)
			return
		}
		userHome := paths.UserHome()
		stateHome := paths.StateHome()
		cfg, err := loadConfig()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
			os.Exit(1)
		}
		workspaces := []string{cfg.Agents.Defaults.Workspace, cfg.Agents.Defaults.SharedWorkspace}
		for _, mapping := range cfg.Routing.Mappings {
			workspaces = append(workspaces, strings.TrimSpace(mapping.Workspace))
		}
		dockerArgs, err := dockerGatewayArgs(image, userHome, stateHome, workspaces...)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error preparing Docker mounts: %v\n", err)
			os.Exit(1)
		}
		_ = os.MkdirAll(paths.DefaultWorkspace(), 0755)
		if err := paths.EnsureStateLayout(); err != nil {
			fmt.Printf("Error preparing machine state: %v\n", err)
			return
		}
		runAndExit("docker", dockerArgs...)
	default:
		// passthrough mode: `sciclaw docker <docker-args...>`
		runAndExit("docker", args...)
	}
}

func dockerGatewayArgs(image, userHome, stateHome string, workspaces ...string) ([]string, error) {
	stateTarget := "/root/.genclaw"
	if paths.LegacyRuntime() {
		stateTarget = "/root/.picoclaw"
	}
	args := []string{"run", "--rm", "-it", "-e", "SCICLAW_HOME=/root/genclaw", "-e", "SCICLAW_STATE_HOME=" + stateTarget}
	type mount struct{ source, target string }
	var mounts []mount
	add := func(source, target string) error {
		source, target = filepath.Clean(source), path.Clean(target)
		for _, prior := range mounts {
			if target == prior.target {
				equal, err := dockerSameSource(source, prior.source)
				if err != nil {
					return fmt.Errorf("cannot compare container path %s sources; choose separate accessible workspace or root paths: %w", target, err)
				}
				if equal {
					return nil
				}
				return fmt.Errorf("container path %s has conflicting sources %s and %s; choose separate workspace or root paths", target, prior.source, source)
			}
			parent, child := prior, mount{source, target}
			if strings.HasPrefix(prior.target, strings.TrimSuffix(target, "/")+"/") {
				parent, child = child, prior
			}
			prefix := strings.TrimSuffix(parent.target, "/") + "/"
			if strings.HasPrefix(child.target, prefix) {
				relative := strings.TrimPrefix(child.target, prefix)
				equal, err := dockerSameSource(filepath.Join(parent.source, filepath.FromSlash(relative)), child.source)
				if err != nil {
					return fmt.Errorf("cannot compare overlapping container paths %s and %s; choose separate accessible workspace or root paths: %w", parent.target, child.target, err)
				}
				if !equal {
					return fmt.Errorf("container paths %s and %s overlap with incompatible sources %s and %s; choose separate workspace or root paths", parent.target, child.target, parent.source, child.source)
				}
			}
		}
		mounts = append(mounts, mount{source, target})
		args = append(args, "-v", source+":"+target)
		return nil
	}
	if err := add(userHome, "/root/genclaw"); err != nil {
		return nil, err
	}
	if err := add(stateHome, stateTarget); err != nil {
		return nil, err
	}
	if userHome != "/root/genclaw" {
		if err := add(userHome, userHome); err != nil {
			return nil, err
		}
	}
	home, _ := os.UserHomeDir()
	for _, workspace := range workspaces {
		if strings.TrimSpace(workspace) == "" {
			continue
		}
		source := expandHomePath(workspace, home)
		target := workspace
		if workspace == "~" || strings.HasPrefix(workspace, "~/") {
			target = expandHomePath(workspace, "/root")
		}
		if !filepath.IsAbs(source) || !path.IsAbs(target) {
			return nil, fmt.Errorf("workspace %q cannot be mounted; choose separate absolute or home-relative workspace paths", workspace)
		}
		if err := add(source, target); err != nil {
			return nil, err
		}
	}
	return append(args, "-p", "8080:8080", image, "gateway"), nil
}

func dockerSameSource(first, second string) (bool, error) {
	resolve := func(name string) (string, error) {
		original := filepath.Clean(name)
		current := original
		for {
			_, err := os.Lstat(current)
			if err == nil {
				resolved, err := filepath.EvalSymlinks(current)
				if err != nil {
					return "", fmt.Errorf("cannot resolve Docker mount source %s: %w", original, err)
				}
				relative, err := filepath.Rel(current, original)
				if err != nil {
					return "", fmt.Errorf("cannot resolve Docker mount source %s: %w", original, err)
				}
				if relative != "." {
					resolvedInfo, err := os.Stat(current)
					if err != nil || !resolvedInfo.IsDir() {
						if err == nil {
							err = fmt.Errorf("%s is not a directory", current)
						}
						return "", fmt.Errorf("cannot resolve Docker mount source %s: %w", original, err)
					}
				}
				return filepath.Join(resolved, relative), nil
			}
			if !os.IsNotExist(err) {
				return "", fmt.Errorf("cannot inspect Docker mount source %s: %w", original, err)
			}
			parent := filepath.Dir(current)
			if parent == current {
				return "", fmt.Errorf("cannot resolve Docker mount source %s: %w", original, err)
			}
			current = parent
		}
	}
	resolvedFirst, err := resolve(first)
	if err != nil {
		return false, err
	}
	resolvedSecond, err := resolve(second)
	if err != nil {
		return false, err
	}
	return resolvedFirst == resolvedSecond, nil
}

func printDockerHelp() {
	image := defaultContainerImageRef()
	fmt.Println("Usage: sciclaw docker <subcommand>")
	fmt.Println("")
	fmt.Println("Subcommands:")
	fmt.Println("  pull [image]      Pull sciClaw container image")
	fmt.Println("  doctor [image]    Run doctor in a disposable container")
	fmt.Println("  gateway [image]   Run gateway with ~/sciclaw and ~/.sciclaw mounted")
	fmt.Println("")
	fmt.Println("Passthrough:")
	fmt.Println("  sciclaw docker <any docker args...>")
	fmt.Println("")
	fmt.Println("Default image:")
	fmt.Printf("  %s\n", image)
}

func runAndExit(name string, args ...string) {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitCode())
		}
		fmt.Printf("Error: failed to execute %s: %v\n", name, err)
		os.Exit(1)
	}
}

func resolveVMHelperFiles() (vmHelperFiles, error) {
	// 1) Use explicitly provided helper paths.
	if root := strings.TrimSpace(os.Getenv("SCICLAW_VM_HELPER_DIR")); root != "" {
		if hf, ok := helperFromRoot(root); ok {
			return hf, nil
		}
	}

	// 2) Use local repo helper if present.
	if wd, err := os.Getwd(); err == nil {
		if hf, ok := helperFromRoot(filepath.Join(wd, "deploy")); ok {
			return hf, nil
		}
	}

	// 3) Use packaged Homebrew share helper if present.
	if exe, err := os.Executable(); err == nil {
		for _, root := range packagedVMHelperRoots(exe) {
			if hf, ok := helperFromRoot(root); ok {
				return hf, nil
			}
		}
	}

	// 4) Fallback: download helper artifacts from GitHub for this version.
	if err := os.MkdirAll(paths.TempDir(), 0700); err != nil {
		return vmHelperFiles{}, err
	}
	tmpDir, err := os.MkdirTemp(paths.TempDir(), "vm-helper-*")
	if err != nil {
		return vmHelperFiles{}, err
	}

	scriptPath := filepath.Join(tmpDir, "vm")
	templatePath := filepath.Join(tmpDir, "multipass-cloud-init.yaml")
	toolchainPath := filepath.Join(tmpDir, "toolchain.env")

	var lastErr error
	for _, ref := range helperCandidateRefs() {
		_ = os.Remove(scriptPath)
		_ = os.Remove(templatePath)
		_ = os.Remove(toolchainPath)

		if err := downloadRawFile(ref, "deploy/vm", scriptPath, 0755); err != nil {
			lastErr = err
			continue
		}
		if err := downloadRawFile(ref, "deploy/multipass-cloud-init.yaml", templatePath, 0644); err != nil {
			lastErr = err
			continue
		}
		if err := downloadRawFile(ref, "deploy/toolchain.env", toolchainPath, 0644); err != nil {
			lastErr = err
			continue
		}
		return vmHelperFiles{
			scriptPath:    scriptPath,
			templatePath:  templatePath,
			toolchainPath: toolchainPath,
			cleanupDir:    tmpDir,
		}, nil
	}
	if lastErr == nil {
		lastErr = errors.New("unable to resolve helper artifacts")
	}
	_ = os.RemoveAll(tmpDir)
	return vmHelperFiles{}, lastErr
}

func packagedVMHelperRoots(executable string) []string {
	return []string{filepath.Clean(filepath.Join(filepath.Dir(executable), "..", "share", "sciclaw", "deploy"))}
}

func helperFromRoot(root string) (vmHelperFiles, bool) {
	scriptPath := filepath.Join(root, "vm")
	templatePath := filepath.Join(root, "multipass-cloud-init.yaml")
	toolchainPath := filepath.Join(root, "toolchain.env")
	if fileExists(scriptPath) && fileExists(templatePath) && fileExists(toolchainPath) {
		return vmHelperFiles{
			scriptPath:    scriptPath,
			templatePath:  templatePath,
			toolchainPath: toolchainPath,
		}, true
	}
	return vmHelperFiles{}, false
}

func helperGitRef() string {
	v := strings.TrimSpace(version)
	if v == "" || v == "dev" {
		return "main"
	}
	if strings.Contains(strings.ToLower(v), "dev") {
		return "development"
	}
	if strings.HasPrefix(v, "v") {
		return v
	}
	return "v" + v
}

func helperCandidateRefs() []string {
	refs := []string{helperGitRef()}
	for _, extra := range []string{"development", "main"} {
		found := false
		for _, r := range refs {
			if r == extra {
				found = true
				break
			}
		}
		if !found {
			refs = append(refs, extra)
		}
	}
	return refs
}

func downloadRawFile(ref, relPath, dst string, mode os.FileMode) error {
	url := fmt.Sprintf("%s/%s/%s", githubRawBaseURL, ref, relPath)
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return fmt.Errorf("download %s: %w", relPath, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: unexpected HTTP status %d", relPath, resp.StatusCode)
	}

	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer f.Close()

	if _, err := io.Copy(f, resp.Body); err != nil {
		return err
	}
	return nil
}

func defaultContainerImageRef() string {
	v := strings.TrimSpace(version)
	if v != "" && v != "dev" && !strings.Contains(strings.ToLower(v), "dev") {
		return fmt.Sprintf("%s:v%s", defaultGHCRImage, strings.TrimPrefix(v, "v"))
	}
	// development is published for integration flows.
	return defaultGHCRImage + ":development"
}
