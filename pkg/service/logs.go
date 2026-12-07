package service

import (
	"os"
	"strings"
)

func tailFileLines(path string, lines int) (string, error) {
	if lines <= 0 {
		lines = 100
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	txt := strings.TrimRight(string(b), "\n")
	if txt == "" {
		return "", nil
	}
	all := strings.Split(txt, "\n")
	if len(all) <= lines {
		return strings.Join(all, "\n") + "\n", nil
	}
	return strings.Join(all[len(all)-lines:], "\n") + "\n", nil
}
