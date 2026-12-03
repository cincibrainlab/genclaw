//go:build !linux

package tools

import "errors"

func verifyShellSandboxRuntime(string) error {
	return errors.New("shell isolation requires a non-root Linux runtime")
}
