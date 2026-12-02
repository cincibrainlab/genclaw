package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSplitSciClawIsIgnored(t *testing.T) {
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
			if err != nil {
				t.Fatalf("split roots must not block operation: %v %s", err, out)
			}
			data, err := os.ReadFile(filepath.Join(home, ".sciclaw", "config.json"))
			if err != nil || string(data) != "invalid" {
				t.Fatalf("split source modified: %q %v", data, err)
			}
		})
	}
}
