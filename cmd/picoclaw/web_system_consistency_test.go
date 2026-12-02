package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/paths"
)

func TestSystemProfileOverrideConsistency(t *testing.T) {
	for _, action := range []string{"file", "reset"} {
		for _, mode := range []string{"override", "empty override", "missing profile", "no override", "unreadable override", "memory", "same target", "same physical target"} {
			t.Run(action+"/"+mode, func(t *testing.T) {
				home := t.TempDir()
				t.Setenv("HOME", home)
				t.Setenv("SCICLAW_HOME", filepath.Join(home, "user"))
				t.Setenv("SCICLAW_STATE_HOME", filepath.Join(home, "state"))
				workspace := filepath.Join(home, "workspace")
				if mode == "same target" {
					workspace = paths.ProfileDir()
				}
				if err := os.MkdirAll(workspace, 0700); err != nil {
					t.Fatal(err)
				}
				cfg := config.DefaultConfig()
				cfg.Agents.Defaults.Workspace = workspace
				if err := config.SaveConfig(paths.ConfigPath(), cfg); err != nil {
					t.Fatal(err)
				}
				rel := "TOOLS.md"
				if mode == "memory" {
					rel = "memory/MEMORY.md"
				}
				global := filepath.Join(paths.ProfileDir(), rel)
				local := filepath.Join(workspace, rel)
				if mode != "missing profile" {
					if err := os.MkdirAll(filepath.Dir(global), 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(global, []byte("global before"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				override := mode == "override" || mode == "empty override" || mode == "missing profile"
				localBefore := "workspace before"
				if mode == "empty override" {
					localBefore = ""
				}
				if override || mode == "memory" {
					if err := os.MkdirAll(filepath.Dir(local), 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(local, []byte(localBefore), 0600); err != nil {
						t.Fatal(err)
					}
				}
				if mode == "same physical target" {
					if err := os.Symlink(global, local); err != nil {
						t.Fatal(err)
					}
				}
				if mode == "unreadable override" {
					if err := os.MkdirAll(local, 0700); err != nil {
						t.Fatal(err)
					}
				}
				payload, err := json.Marshal(map[string]string{"workspace": workspace, "path": rel, "content": "saved"})
				if err != nil {
					t.Fatal(err)
				}
				method := http.MethodPut
				if action == "reset" {
					method = http.MethodPost
				}
				rec := httptest.NewRecorder()
				newWebServer(nil, "").ServeHTTP(rec, httptest.NewRequest(method, "/api/system/"+action, strings.NewReader(string(payload))))
				if override {
					if rec.Code != http.StatusConflict {
						t.Errorf("want conflict, got %d: %s", rec.Code, rec.Body.String())
					}
					if !strings.Contains(rec.Body.String(), local) || !strings.Contains(rec.Body.String(), "override") {
						t.Errorf("missing actionable override path: %s", rec.Body.String())
					}
					data, err := os.ReadFile(local)
					if err != nil || string(data) != localBefore {
						t.Errorf("workspace changed: %q %v", data, err)
					}
					if mode == "missing profile" {
						if _, err := os.Stat(paths.ProfileDir()); !os.IsNotExist(err) {
							t.Errorf("guard created profile directory: %v", err)
						}
					} else if data, err := os.ReadFile(global); err != nil || string(data) != "global before" {
						t.Errorf("profile changed: %q %v", data, err)
					}
					return
				}
				if rec.Code != http.StatusOK {
					t.Fatalf("want success, got %d: %s", rec.Code, rec.Body.String())
				}
				target := global
				if mode == "memory" {
					target = local
				}
				data, err := os.ReadFile(target)
				if err != nil || (action == "file" && string(data) != "saved") || (action == "reset" && (len(data) == 0 || string(data) == "global before" || string(data) == localBefore)) {
					t.Errorf("target not updated: %q %v", data, err)
				}
				if mode == "memory" {
					if data, err := os.ReadFile(global); err != nil || string(data) != "global before" {
						t.Errorf("global memory changed: %q %v", data, err)
					}
				}
			})
		}
	}
}
