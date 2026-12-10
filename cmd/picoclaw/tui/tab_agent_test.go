package tui

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	diagnosticLogLine = "DIAGNOSTIC-LOG-LINE from historical logs"
	staleLogLine      = "STALE-OLD-LOG-LINE from before attempt"
)

type serviceTestExec struct {
	home      string
	actionOut string
	actionErr error
	statusOut string
	statusErr error
	logsOut   string
	logsErr   error
	calls     []string
}

func (e *serviceTestExec) Mode() Mode { return ModeLocal }

func (e *serviceTestExec) ExecShell(_ time.Duration, shellCmd string) (string, error) {
	e.calls = append(e.calls, shellCmd)
	if strings.Contains(shellCmd, "service status") {
		return e.statusOut, e.statusErr
	}
	if strings.Contains(shellCmd, "service logs") {
		return e.logsOut, e.logsErr
	}
	return e.actionOut, e.actionErr
}

func (e *serviceTestExec) ExecCommand(_ time.Duration, _ ...string) (string, error) { return "", nil }

func (e *serviceTestExec) ReadFile(_ string) (string, error) { return "", os.ErrNotExist }

func (e *serviceTestExec) WriteFile(_ string, _ []byte, _ os.FileMode) error { return nil }

func (e *serviceTestExec) ConfigPath() string { return "/tmp/config.json" }

func (e *serviceTestExec) AuthPath() string { return "/tmp/auth.json" }

func (e *serviceTestExec) HomePath() string { return e.home }

func (e *serviceTestExec) BinaryPath() string { return "sciclaw" }

func (e *serviceTestExec) AgentVersion() string { return "vtest" }

func (e *serviceTestExec) ServiceInstalled() bool { return true }

func (e *serviceTestExec) ServiceActive() bool { return true }

func (e *serviceTestExec) InteractiveProcess(_ ...string) *exec.Cmd { return exec.Command("true") }

func TestAgentModel_HandleServiceAction(t *testing.T) {
	m := NewAgentModel(&routingTestExec{home: "/Users/tester"})
	m.HandleServiceAction(serviceActionMsg{
		action:   "start",
		ok:       true,
		output:   "service started",
		duration: 1500 * time.Millisecond,
	})

	if !m.logsLoaded {
		t.Fatal("logsLoaded = false, want true")
	}
	if got := m.logsViewport.View(); got == "" {
		t.Fatal("logs viewport content is empty")
	}
}

func TestAgentModel_SanitizesTerminalControlsBeforeStoring(t *testing.T) {
	const useful = "useful\ttext\nnext line"
	const controls = "\x1b]52;c;Y2xpcGJvYXJkLXBheWxvYWQ=\x07\x1b]52;c;c3QtcGF5bG9hZA==\x1b\\\x1b[2J\x1b[H\x00\x07\x08\x0b\x0c\x0d\x7f\u0085"
	input := controls + useful
	for _, handler := range []string{"logs", "service action"} {
		t.Run(handler, func(t *testing.T) {
			m := NewAgentModel(&serviceTestExec{home: "/Users/tester"})
			m.HandleResize(100, 60)
			if handler == "logs" {
				m.HandleLogsMsg(logsMsg{content: input})
				if m.logsContent != useful {
					t.Errorf("stored logs = %q, want %q", m.logsContent, useful)
				}
			} else {
				m.HandleServiceAction(serviceActionMsg{action: "start", output: input, logs: input})
				if m.lastAction.output != useful || m.lastAction.logs != useful {
					t.Errorf("stored action output = %q, logs = %q, want %q", m.lastAction.output, m.lastAction.logs, useful)
				}
				if !strings.Contains(m.failedLaunch, "useful\ttext") {
					t.Errorf("summary lost useful text: %q", m.failedLaunch)
				}
			}
			if !strings.Contains(m.logsContent, useful) {
				t.Errorf("logs lost useful text/newline/tab: %q", m.logsContent)
			}
			view := m.View(&VMSnapshot{ServiceInstalled: true}, 100)
			if !strings.Contains(view, "useful") || !strings.Contains(view, "next line") {
				t.Errorf("view lost useful text: %q", view)
			}
			for name, text := range map[string]string{"logsContent": m.logsContent, "summary": m.failedLaunch, "View": view} {
				for _, forbidden := range []string{"\x1b]52", "Y2xpcGJvYXJkLXBheWxvYWQ=", "c3QtcGF5bG9hZA==", "\x1b[2J", "\x1b[H"} {
					if strings.Contains(text, forbidden) {
						t.Errorf("%s contains terminal sequence/payload %q: %q", name, forbidden, text)
					}
				}
				for _, char := range ansi.Strip(text) {
					if unicode.IsControl(char) && char != '\n' && char != '\t' {
						t.Errorf("%s contains control %q: %q", name, char, text)
					}
				}
			}
		})
	}
}

func TestServiceAction_NormalizesStatusWhenLaunchdReturnsError(t *testing.T) {
	execStub := &serviceTestExec{
		home:      "/Users/tester",
		actionOut: "Service restart failed: kickstart failed:",
		actionErr: errors.New("exit status 1"),
		statusOut: "Gateway service status:\n  Installed: yes\n  Running:   yes\n",
	}

	msg := serviceAction(execStub, "restart")().(serviceActionMsg)
	if !msg.ok {
		t.Fatalf("msg.ok = false, want true; output=%q", msg.output)
	}
	if !msg.normalized {
		t.Fatal("msg.normalized = false, want true")
	}
	if !msg.statusKnown || !msg.running || !msg.installed {
		t.Fatalf("unexpected status parse: known=%v installed=%v running=%v", msg.statusKnown, msg.installed, msg.running)
	}
}

func TestInferServiceActionSuccess(t *testing.T) {
	if !inferServiceActionSuccess("start", true, true) {
		t.Fatal("start should be successful when running=true")
	}
	if inferServiceActionSuccess("stop", true, true) {
		t.Fatal("stop should not be successful when running=true")
	}
	if !inferServiceActionSuccess("stop", true, false) {
		t.Fatal("stop should be successful when running=false")
	}
	if !inferServiceActionSuccess("install", true, false) {
		t.Fatal("install should be successful when installed=true")
	}
	if !inferServiceActionSuccess("uninstall", false, false) {
		t.Fatal("uninstall should be successful when installed=false")
	}
}

func runServiceActionForTest(t *testing.T, e *serviceTestExec, action string) serviceActionMsg {
	t.Helper()
	msg, ok := serviceAction(e, action)().(serviceActionMsg)
	if !ok {
		t.Fatal("expected serviceActionMsg")
	}
	return msg
}

func TestServiceAction_FailedStartIsFailureWithDiagnosticLogs(t *testing.T) {
	tests := []struct {
		name      string
		action    string
		actionErr error
	}{
		{"start exit zero but not running", "start", nil},
		{"restart exit zero but not running", "restart", nil},
		{"refresh exit zero but not running", "refresh", nil},
		{"start command error and not running", "start", errors.New("exit status 1")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			execStub := &serviceTestExec{
				home:      "/Users/tester",
				actionOut: "command output",
				actionErr: tc.actionErr,
				statusOut: "Gateway service status:\n  Installed: yes\n  Running:   no\n",
				logsOut:   "2000-01-01T00:00:00Z older entry\n" + diagnosticLogLine,
			}

			msg := runServiceActionForTest(t, execStub, tc.action)
			if msg.ok {
				t.Errorf("msg.ok = true, want false for failed %s; output=%q", tc.action, msg.output)
			}
			if msg.normalized {
				t.Error("msg.normalized = true, want false when observed running=no")
			}
			if !msg.statusKnown || !msg.installed || msg.running {
				t.Errorf("unexpected status parse: known=%v installed=%v running=%v", msg.statusKnown, msg.installed, msg.running)
			}
			if msg.logs != execStub.logsOut {
				t.Errorf("historical logs must be preserved without timestamp filtering: %q", msg.logs)
			}
		})
	}
}

func TestServiceAction_UnknownStatusIsNotClaimedVerified(t *testing.T) {
	execStub := &serviceTestExec{
		home:      "/Users/tester",
		actionOut: "command output",
		statusOut: "status exploded",
		statusErr: errors.New("status unavailable"),
		logsOut:   diagnosticLogLine,
	}

	msg := runServiceActionForTest(t, execStub, "start")
	if !msg.ok {
		t.Error("exit-zero with unknown status must preserve existing success behavior")
	}
	if msg.statusKnown {
		t.Error("msg.statusKnown = true, want false when status command fails")
	}
	if msg.normalized {
		t.Error("msg.normalized = true, want false when status is unknown")
	}
	if !strings.Contains(msg.output, "status exploded") {
		t.Errorf("msg.output should preserve raw status output; output=%q", msg.output)
	}
}

func failedStartMsgForTest() serviceActionMsg {
	return serviceActionMsg{
		action:      "start",
		ok:          false,
		statusKnown: true,
		installed:   true,
		running:     false,
		output:      "start exploded\nObserved status: installed=yes running=no",
		logs:        strings.Repeat("historical line\n", 100) + diagnosticLogLine,
	}
}

func assertFailedStartVisible(t *testing.T, m AgentModel, where string) {
	t.Helper()
	visible := m.renderServicePanel(&VMSnapshot{ServiceInstalled: true}, 76)
	if !strings.Contains(visible, "Service start failed") {
		t.Errorf("%s: failed start no longer visible; logsContent=%q", where, m.logsContent)
	}
	if !strings.Contains(visible, "start exploded") || !strings.Contains(visible, "Observed status: installed=yes running=no") {
		t.Errorf("%s: command/status failure details missing: %q", where, visible)
	}
}

func TestAgentModel_FailedStartSurvivesFetchAndUnverifiedSuccessUntilVerifiedRunning(t *testing.T) {
	m := NewAgentModel(&serviceTestExec{home: "/Users/tester"})

	m.HandleServiceAction(failedStartMsgForTest())
	assertFailedStartVisible(t, m, "after failed start")

	m.HandleLogsMsg(logsMsg{content: staleLogLine})
	assertFailedStartVisible(t, m, "after fetching logs")

	m.HandleServiceAction(serviceActionMsg{
		action:      "start",
		ok:          true,
		statusKnown: false,
		running:     false,
		output:      "start claimed success without observed status",
	})
	assertFailedStartVisible(t, m, "after unverified start success")

	m.HandleServiceAction(serviceActionMsg{
		action:      "restart",
		ok:          true,
		normalized:  true,
		statusKnown: true,
		installed:   true,
		running:     true,
		output:      "restarted and verified running",
	})
	visible := m.View(&VMSnapshot{ServiceInstalled: true, ServiceRunning: true}, 80)
	if strings.Contains(visible, "Service start failed") || strings.Contains(visible, diagnosticLogLine) {
		t.Errorf("after verified running restart, failed start should be cleared; logsContent=%q", m.logsContent)
	}
}

func TestAgentModel_OtherActionDoesNotEraseFailedStart(t *testing.T) {
	tests := []struct {
		name string
		msg  serviceActionMsg
	}{
		{"successful stop", serviceActionMsg{action: "stop", ok: true, statusKnown: true, installed: true, running: false, output: "stopped"}},
		{"successful install", serviceActionMsg{action: "install", ok: true, statusKnown: true, installed: true, running: false, output: "installed"}},
		{"unverified refresh", serviceActionMsg{action: "refresh", ok: true, statusKnown: false, output: "refreshed"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := NewAgentModel(&serviceTestExec{home: "/Users/tester"})
			m.HandleServiceAction(failedStartMsgForTest())
			m.HandleServiceAction(tc.msg)
			assertFailedStartVisible(t, m, "after "+tc.name)
		})
	}
}

func TestAgentModel_LatestFailedLaunchSurvivesScrollingUntilVerifiedRefresh(t *testing.T) {
	m := NewAgentModel(&serviceTestExec{home: "/Users/tester"})
	m.HandleResize(80, 40)
	m.HandleServiceAction(failedStartMsgForTest())
	view := m.View(&VMSnapshot{ServiceInstalled: true}, 80)
	t.Logf("80x40 View with 100 historical lines: %d rendered lines", lipgloss.Height(view))
	if height := lipgloss.Height(view); height > 32 {
		t.Fatalf("100 historical lines made View too tall: %d lines\n%s", height, view)
	}
	if !m.logsViewport.AtBottom() || !strings.Contains(view, diagnosticLogLine) {
		t.Fatalf("latest diagnostic must be visible in viewport: %q", view)
	}
	if !strings.Contains(view, "Recent historical logs (may predate this attempt)") {
		t.Fatalf("historical warning must remain visible with latest diagnostic: %q", view)
	}
	assertFailedStartVisible(t, m, "with 100 historical lines")
	m.logsViewport.GotoTop()
	assertFailedStartVisible(t, m, "after scrolling")
	longOutput := strings.Repeat("latest refresh failure", 1000) + "\n" + strings.Repeat("output line\n", 100)
	m.HandleServiceAction(serviceActionMsg{action: "refresh", output: longOutput})
	if !strings.Contains(m.logsContent, strings.TrimSpace(longOutput)) {
		t.Fatal("full command output must remain available in the viewport")
	}
	visible := m.renderServicePanel(&VMSnapshot{ServiceInstalled: true}, 76)
	if !strings.Contains(visible, "Service refresh failed") || !strings.Contains(visible, "latest refresh failure") {
		t.Fatalf("latest failure not pinned outside viewport: %q", visible)
	}
	if strings.Contains(visible, "Service start failed") {
		t.Fatalf("old failure not replaced: %q", visible)
	}
	if height := lipgloss.Height(m.View(&VMSnapshot{ServiceInstalled: true}, 80)); height > 32 {
		t.Fatalf("long command output made View too tall: %d lines", height)
	}
	m.HandleServiceAction(serviceActionMsg{action: "refresh", ok: true, statusKnown: true, running: true})
	if strings.Contains(m.View(&VMSnapshot{ServiceRunning: true}, 80), "latest refresh failure") {
		t.Fatal("verified refresh did not clear failure")
	}
}

func TestServiceAction_FailedLogFetchPreservesActionAndStatus(t *testing.T) {
	execStub := &serviceTestExec{
		home:      "/Users/tester",
		actionOut: "start command failed",
		actionErr: errors.New("exit status 1"),
		statusOut: "Installed: yes\nRunning: no",
		logsErr:   errors.New("logs unavailable"),
	}
	msg := runServiceActionForTest(t, execStub, "start")
	for _, want := range []string{"start command failed", "Observed status: installed=yes running=no"} {
		if !strings.Contains(msg.output, want) {
			t.Errorf("missing %q in %q", want, msg.output)
		}
	}
	if !strings.Contains(msg.logs, "Error fetching logs: logs unavailable") {
		t.Errorf("missing log fetch error: %q", msg.logs)
	}
	if msg.ok {
		t.Fatal("failed log fetch must not turn failed start into success")
	}
}

func TestAgentModel_FetchLogsPositionsViewportAtLatestLines(t *testing.T) {
	m := NewAgentModel(&serviceTestExec{home: "/Users/tester"})
	m.HandleResize(80, 40)

	m.HandleLogsMsg(logsMsg{content: "oldest log\n" + strings.Repeat("historical line\n", 100) + diagnosticLogLine})

	if !m.logsViewport.AtBottom() {
		t.Errorf("logs viewport not at bottom after fetch; YOffset=%d", m.logsViewport.YOffset)
	}
	view := m.View(&VMSnapshot{ServiceInstalled: true}, 80)
	if !strings.Contains(view, diagnosticLogLine) {
		t.Errorf("logs viewport missing latest line; view=%q", view)
	}
	if !strings.Contains(view, "Recent historical logs (may predate this attempt)") {
		t.Errorf("historical warning must remain visible after fetching logs: %q", view)
	}
	if strings.Contains(view, "oldest log") {
		t.Errorf("logs viewport still shows oldest line; view=%q", view)
	}
}

func TestSettingsModel_FailedRestartDoesNotClearRestartHints(t *testing.T) {
	execStub := &serviceTestExec{
		home:      "/Users/tester",
		actionOut: "command output",
		statusOut: "Gateway service status:\n  Installed: yes\n  Running:   no\n",
		logsOut:   diagnosticLogLine,
	}
	m := NewSettingsModel(execStub)
	m.modelNeedsRestart = true
	m.effortNeedsRestart = true

	msg := runServiceActionForTest(t, execStub, "restart")
	m.HandleServiceAction(msg)

	if !m.modelNeedsRestart {
		t.Errorf("modelNeedsRestart cleared by failed restart (msg.ok=%v output=%q)", msg.ok, msg.output)
	}
	if !m.effortNeedsRestart {
		t.Errorf("effortNeedsRestart cleared by failed restart (msg.ok=%v output=%q)", msg.ok, msg.output)
	}
}
