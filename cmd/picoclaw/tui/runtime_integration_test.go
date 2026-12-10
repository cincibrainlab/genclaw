package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type diskOnlySettingsExecutor struct{ *LocalExecutor }

func (diskOnlySettingsExecutor) ExecShell(time.Duration, string) (string, error) {
	return "", fmt.Errorf("shell execution disabled in settings integration fixture")
}

func TestRuntimeIntegrationUIFixture(t *testing.T) {
	mode := os.Getenv("SCICLAW_TEST_UI_FIXTURE")
	if mode == "" {
		t.Skip("subprocess fixture for runtime integration tests")
	}
	executor := NewLocalExecutor()
	if mode == "pubmed" {
		if err := os.MkdirAll(filepath.Dir(executor.ConfigPath()), 0700); err != nil {
			t.Fatal(err)
		}
		if err := executor.WriteFile(executor.ConfigPath(), []byte(`{"tools":{"pubmed":{"max_results":7}},"synthetic_marker":"preserved"}`), 0600); err != nil {
			t.Fatal(err)
		}
		isolated := diskOnlySettingsExecutor{executor}
		model := NewSettingsModel(isolated)
		for range 6 {
			model, _ = model.Update(tea.KeyMsg{Type: tea.KeyDown}, nil)
		}
		model, _ = model.Update(tea.KeyMsg{Type: tea.KeyEnter}, nil)
		model, _ = model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("INTEGRATION_DUMMY_KEY")}, nil)
		_, save := model.Update(tea.KeyMsg{Type: tea.KeyEnter}, nil)
		if save == nil {
			t.Fatal("Enter did not save PubMed key")
		}
		if msg := save().(actionDoneMsg); msg.output != "Updated api_key" {
			t.Fatal(msg.output)
		}
		if got := fetchSettingsData(isolated)().(settingsDataMsg).pubmedAPIKey; got != "INTEGRATION_DUMMY_KEY" {
			t.Fatalf("reloaded key = %q", got)
		}
		return
	}
	if mode != "mention" {
		t.Fatalf("unknown fixture %q", mode)
	}
	executor.self = os.Getenv("SCICLAW_TEST_CLI")
	if executor.self == "" {
		t.Fatal("missing isolated CLI")
	}
	model := NewRoutingModel(executor)
	model.HandleList(fetchRoutingListCmd(executor)().(routingListMsg))
	if len(model.mappings) != 1 {
		t.Fatalf("expected one mapping: %#v", model.mappings)
	}
	model, toggle := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")}, nil)
	if toggle == nil {
		t.Fatal("n did not toggle mention policy")
	}
	msg := toggle().(routingActionMsg)
	model.HandleAction(msg)
	if !msg.ok {
		t.Fatal(msg.output)
	}
}
