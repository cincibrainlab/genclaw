package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInvalidSplitConfigCannotBeHiddenByPicoClaw(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"migrate", "--unify"}, {"migrate", "--unify", "--dry-run"}} {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			home := t.TempDir()
			for path, content := range map[string]string{
				".sciclaw/config.json":  "invalid",
				".picoclaw/config.json": "{}",
			} {
				name := filepath.Join(home, path)
				if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(name, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			out, err := runUnifyCommand(t, home, args...)
			if err == nil || !strings.Contains(out, "SciClaw") {
				t.Fatalf("invalid higher-priority source must block migration: %v %s", err, out)
			}
			if _, err := os.Stat(filepath.Join(home, "state")); !os.IsNotExist(err) {
				t.Fatalf("migration wrote destination despite invalid source: %v", err)
			}
		})
	}
}
