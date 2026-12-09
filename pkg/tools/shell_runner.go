package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	execRunnerSocketEnv = "GENCLAW_EXEC_RUNNER_SOCKET"
	maxRunnerFrame      = 64 * 1024
	maxRunnerOutput     = 10000
	runnerJobTimeout    = 5 * time.Minute
)

type shellJob struct {
	Workspace string
	Directory string
	Command   string
}

type shellJobResult struct {
	Output string
	Failed bool
}

func (t *ExecTool) executeShellRunner(ctx context.Context, cwd, command string) *ToolResult {
	if !t.restrictToWorkspace {
		return ErrorResult("shell runner requires workspace restriction")
	}
	socket := os.Getenv(execRunnerSocketEnv)
	if !filepath.IsAbs(socket) {
		return ErrorResult("shell runner requires an absolute Unix socket path")
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", socket)
	if err != nil {
		return ErrorResult("isolated shell runner is unavailable")
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return ErrorResult("could not set isolated shell runner deadline")
		}
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	job := shellJob{Workspace: t.workingDir, Directory: cwd, Command: command}
	data, err := json.Marshal(job)
	if err != nil || len(data)+1 >= maxRunnerFrame {
		return ErrorResult("isolated shell request is too large")
	}
	if _, err := conn.Write(append(data, '\n')); err != nil {
		return ErrorResult("could not send isolated shell request")
	}
	line, err := bufio.NewReaderSize(conn, maxRunnerFrame).ReadSlice('\n')
	if err != nil {
		return ErrorResult("isolated shell runner did not complete the request")
	}
	var result shellJobResult
	if err := json.Unmarshal(line, &result); err != nil || result.Output == "" {
		return ErrorResult("isolated shell runner returned an invalid response")
	}
	return &ToolResult{ForLLM: result.Output, ForUser: result.Output, IsError: result.Failed}
}

// ServeShellRunnerJob handles one connection accepted by the deployment's Unix
// socket. Only the authenticated gateway service can connect to that socket.
func ServeShellRunnerJob(conn net.Conn) error {
	defer conn.Close()
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	reader := bufio.NewReaderSize(conn, maxRunnerFrame)
	line, err := reader.ReadSlice('\n')
	if err != nil {
		return errors.New("missing or oversized isolated shell request")
	}
	var job shellJob
	if err := json.Unmarshal(line, &job); err != nil || strings.TrimSpace(job.Command) == "" {
		return errors.New("invalid isolated shell request")
	}
	if err := conn.SetReadDeadline(time.Time{}); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), runnerJobTimeout)
	defer cancel()
	// An EOF (or any additional request bytes) ends this one-job connection.
	go func() {
		_, _ = reader.ReadByte()
		cancel()
	}()

	tool := NewExecTool(job.Workspace, true)
	cmd, err := tool.isolatedCommand(ctx, "bubblewrap", job.Directory, job.Command)
	result := shellJobResult{Failed: err != nil}
	if err != nil {
		result.Output = err.Error()
	} else {
		var output jobOutput
		cmd.Stdout, cmd.Stderr = &output, &output
		cmd.WaitDelay = 2 * time.Second
		err = cmd.Run()
		result.Output = output.buf.String()
		if err != nil {
			result.Failed = true
			result.Output += fmt.Sprintf("\nShell job failed: %v", err)
		}
		if output.truncated {
			result.Output += "\n... (output truncated)"
		}
		if result.Output == "" {
			result.Output = "(no output)"
		}
	}

	if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	return json.NewEncoder(conn).Encode(result)
}

type jobOutput struct {
	buf       bytes.Buffer
	truncated bool
}

func (w *jobOutput) Write(p []byte) (int, error) {
	n := min(len(p), maxRunnerOutput-w.buf.Len())
	_, _ = w.buf.Write(p[:n])
	w.truncated = w.truncated || n < len(p)
	return len(p), nil
}
