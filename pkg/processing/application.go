package processing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/sipeed/picoclaw/pkg/agent"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

type Task struct {
	ID            string
	WorkspaceID   string
	InputRevision string
	Operation     string
	Destination   string
	NotBefore     time.Time
	ExpiresAt     time.Time
}

type Claim struct {
	Task      Task
	Token     string
	Input     string
	Committed bool
}

type TaskSource interface {
	Claim(context.Context, workspaceaccess.Identity, Task) (Claim, error)
	Commit(context.Context, workspaceaccess.Identity, Task, string, string) error
}

func (task Task) equal(other Task) bool {
	return task.ID == other.ID && task.WorkspaceID == other.WorkspaceID && task.InputRevision == other.InputRevision && task.Operation == other.Operation && task.Destination == other.Destination && task.NotBefore.Equal(other.NotBefore) && task.ExpiresAt.Equal(other.ExpiresAt)
}

func privateStateRoot(path string) (string, bool) {
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", false
	}
	info, err := os.Lstat(canonical)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return canonical, ok && stat.Uid == uint32(os.Geteuid())
}

func taskValid(task Task) bool {
	for _, value := range []string{task.ID, task.WorkspaceID, task.InputRevision, task.Destination} {
		if value == "" || len(value) > 128 || strings.TrimSpace(value) != value || strings.ContainsAny(value, "\x00\r\n") {
			return false
		}
	}
	now := time.Now()
	return task.Operation == "summarize" && !now.Before(task.NotBefore) && now.Before(task.ExpiresAt) && task.ExpiresAt.Sub(task.NotBefore) <= 5*time.Minute
}

func privateText(value string) bool {
	return len(value) > 0 && len(value) <= agent.PrivateProcessingTextLimit && utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}

const privateModelLimit = 128
const privateSocketLimit = 1024
const privateRequestLimit = 6*(agent.PrivateProcessingTextLimit+privateModelLimit+privateSocketLimit) + 128
const privateResultLimit = 6*agent.PrivateProcessingTextLimit + 128

type applicationOutput struct{ bytes.Buffer }

func (output *applicationOutput) Write(value []byte) (int, error) {
	if len(value) > privateResultLimit-output.Len() {
		return 0, errors.New("unavailable")
	}
	return output.Buffer.Write(value)
}

func (server Server) ServeTask(parent context.Context, connection net.Conn, identity workspaceaccess.Identity, task Task) (failure error) {
	defer connection.Close()
	defer func() {
		status := "complete\n"
		if failure != nil {
			status = "unavailable\n"
		}
		connection.SetWriteDeadline(time.Now().Add(time.Second))
		io.WriteString(connection, status)
	}()
	unavailable := errors.New("unavailable")
	if server.Access == nil || server.Source == nil || !filepath.IsAbs(server.Worker) || !filepath.IsAbs(server.StateRoot) || server.ModelSocket == "" || len(server.ModelSocket) > privateSocketLimit || server.Model == "" || len(server.Model) > privateModelLimit || !taskValid(task) {
		return unavailable
	}
	stateRoot, valid := privateStateRoot(server.StateRoot)
	if !valid {
		return unavailable
	}
	ctx, cancel := context.WithDeadline(parent, task.ExpiresAt)
	defer cancel()
	go func() { var value [1]byte; connection.Read(value[:]); cancel() }()
	bound, err := server.Access.Authorize(ctx, identity)
	if err != nil || bound.SenderID != identity.SenderID || bound.GuildID != identity.GuildID || bound.ChannelID != identity.ChannelID || bound.WorkspaceID != task.WorkspaceID || (identity.WorkspaceID != "" && identity.WorkspaceID != bound.WorkspaceID) {
		return unavailable
	}
	claim, err := server.Source.Claim(ctx, bound, task)
	if err != nil || !claim.Task.equal(task) || ctx.Err() != nil {
		return unavailable
	}
	refresh := func() bool {
		current, err := server.Access.Authorize(ctx, bound)
		return err == nil && current == bound && ctx.Err() == nil && taskValid(task)
	}
	if !refresh() {
		return unavailable
	}
	if claim.Committed {
		return nil
	}
	if claim.Token == "" || len(claim.Token) > 256 || !privateText(claim.Input) {
		return unavailable
	}
	directory, err := os.MkdirTemp(stateRoot, "private-job-")
	if err != nil {
		return unavailable
	}
	defer func() {
		if os.RemoveAll(directory) != nil {
			failure = unavailable
		}
	}()
	for _, name := range []string{"home", "tmp", "cache", "workspace"} {
		if os.Mkdir(filepath.Join(directory, name), 0700) != nil {
			return unavailable
		}
	}
	input, err := json.Marshal(applicationRequest{Input: claim.Input, ModelSocket: server.ModelSocket, Model: server.Model})
	if err != nil || len(input) > privateRequestLimit {
		return unavailable
	}
	command := exec.CommandContext(ctx, server.Worker, "private-processing-worker")
	command.Dir = directory
	command.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + filepath.Join(directory, "home"), "TMPDIR=" + filepath.Join(directory, "tmp"), "XDG_CACHE_HOME=" + filepath.Join(directory, "cache")}
	command.Stdin = bytes.NewReader(input)
	output := &applicationOutput{}
	command.Stdout = output
	command.Stderr = io.Discard
	command.WaitDelay = 100 * time.Millisecond
	if command.Start() != nil {
		return unavailable
	}
	finished := make(chan error, 1)
	go func() { finished <- command.Wait() }()
	interval := server.Poll
	if interval <= 0 {
		interval = 100 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			cancel()
			<-finished
			return unavailable
		case <-ticker.C:
			if !refresh() {
				cancel()
				<-finished
				return unavailable
			}
		case err := <-finished:
			if err != nil || !refresh() {
				return unavailable
			}
			var result applicationResult
			if json.Unmarshal(output.Bytes(), &result) != nil || !privateText(result.Text) {
				return unavailable
			}
			if server.Source.Commit(ctx, bound, task, claim.Token, result.Text) != nil {
				return unavailable
			}
			return nil
		}
	}
}
