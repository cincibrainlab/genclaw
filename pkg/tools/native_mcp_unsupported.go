//go:build !unix

package tools

import "errors"

func NewNativePrototypeTools(_, _, _ string, _ bool) ([]Tool, error) {
	return nil, errors.New("native MCP unavailable on this platform")
}
