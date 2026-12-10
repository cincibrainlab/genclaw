package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPathsSkillsReadOnly(test *testing.T) {
	if os.Getenv("GENCLAW_PATHS_TEST_HELPER") == "1" {
		os.Args = []string{"sciclaw", "paths", "skills"}
		main()
		os.Exit(0)
	}
	for _, scenario := range []string{"fresh", "legacy", "override", "genclaw-precedence"} {
		home := test.TempDir()
		want := filepath.Join(home, "genclaw", "skills")
		if scenario == "legacy" || scenario == "genclaw-precedence" {
			directory := filepath.Join(home, ".picoclaw")
			if err := os.Mkdir(directory, 0700); err != nil {
				test.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(directory, "config.json"), []byte("{}"), 0600); err != nil {
				test.Fatal(err)
			}
			want = filepath.Join(directory, "skills")
		}
		if scenario == "genclaw-precedence" {
			directory := filepath.Join(home, ".genclaw")
			if err := os.Mkdir(directory, 0700); err != nil {
				test.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(directory, "config.json"), []byte("{}"), 0600); err != nil {
				test.Fatal(err)
			}
			want = filepath.Join(home, "genclaw", "skills")
		}
		command := exec.Command(os.Args[0], "-test.run=^TestPathsSkillsReadOnly$")
		for _, value := range os.Environ() {
			name := strings.SplitN(value, "=", 2)[0]
			if name != "HOME" && name != "SCICLAW_HOME" && name != "SCICLAW_STATE_HOME" && name != "PICOCLAW_HOME" && name != "GENCLAW_PATHS_TEST_HELPER" {
				command.Env = append(command.Env, value)
			}
		}
		command.Env = append(command.Env, "HOME="+home, "GENCLAW_PATHS_TEST_HELPER=1")
		if scenario == "override" {
			root := filepath.Join(home, "custom root")
			command.Env = append(command.Env, "SCICLAW_HOME="+root)
			want = filepath.Join(root, "skills")
		}
		output, err := command.Output()
		if err != nil || strings.TrimSpace(string(output)) != want {
			test.Fatalf("scenario=%s output=%q err=%v", scenario, output, err)
		}
		if _, err := os.Stat(want); !os.IsNotExist(err) {
			test.Fatal("path lookup created the skills directory")
		}
	}
}
