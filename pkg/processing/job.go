package processing

import (
	"bytes"
	"context"
	"errors"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
	"io"
	"net"
	"os"
	"os/exec"
	"time"
)

type Access interface {
	Authorize(context.Context, workspaceaccess.Identity) (workspaceaccess.Identity, error)
	ReadFile(context.Context, workspaceaccess.Identity, string) (string, error)
}
type Output interface {
	Store(context.Context, workspaceaccess.Identity, string, string) error
}
type Server struct {
	Access      Access
	Output      Output
	Worker      string
	StateRoot   string
	Poll        time.Duration
	Source      TaskSource
	ModelSocket string
	Model       string
}

type boundedOutput struct{ bytes.Buffer }

func (b *boundedOutput) Write(value []byte) (int, error) {
	if b.Len()+len(value) > 16384 {
		return 0, errors.New("output limit")
	}
	return b.Buffer.Write(value)
}

func (s Server) Serve(parent context.Context, conn net.Conn, identity workspaceaccess.Identity, task string) (failure error) {
	defer conn.Close()
	defer func() {
		status := "complete\n"
		if failure != nil {
			status = "unavailable\n"
		}
		conn.SetWriteDeadline(time.Now().Add(time.Second))
		io.WriteString(conn, status)
	}()
	if s.Access == nil || s.Output == nil || s.Worker == "" || task == "" || identity.WorkspaceID != "" {
		return errors.New("unavailable")
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	go func() { var value [1]byte; conn.Read(value[:]); cancel() }()
	bound, err := s.Access.Authorize(ctx, identity)
	if err != nil {
		return errors.New("unavailable")
	}
	input, err := s.Access.ReadFile(ctx, bound, "input.txt")
	if err != nil {
		return errors.New("unavailable")
	}
	directory, err := os.MkdirTemp(s.StateRoot, "private-job-")
	if err != nil {
		return errors.New("unavailable")
	}
	defer func() {
		if err := os.RemoveAll(directory); err != nil {
			failure = errors.New("unavailable")
		}
	}()
	command := exec.CommandContext(ctx, s.Worker)
	command.Dir = directory
	command.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + directory, "TMPDIR=" + directory}
	command.Stdin = bytes.NewBufferString(input)
	output := &boundedOutput{}
	command.Stdout = output
	command.Stderr = io.Discard
	command.WaitDelay = 100 * time.Millisecond
	if err := command.Start(); err != nil {
		return errors.New("unavailable")
	}
	finished := make(chan error, 1)
	go func() { finished <- command.Wait() }()
	interval := s.Poll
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
			return errors.New("unavailable")
		case <-ticker.C:
			current, err := s.Access.Authorize(ctx, bound)
			if err != nil || current != bound {
				cancel()
				<-finished
				return errors.New("unavailable")
			}
		case err := <-finished:
			if err != nil || ctx.Err() != nil {
				return errors.New("unavailable")
			}
			current, err := s.Access.Authorize(ctx, bound)
			if err != nil || current != bound {
				return errors.New("unavailable")
			}
			if err := s.Output.Store(ctx, bound, task, output.String()); err != nil {
				return errors.New("unavailable")
			}
			return nil
		}
	}
}
