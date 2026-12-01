//go:build !unix

package tools

import "context"

type unsupportedNativeMCP struct{}

func NewNativePrototypeTool(_, _, _ string) Tool      { return unsupportedNativeMCP{} }
func NewNativeLocalPrototypeTool(_, _, _ string) Tool { return unsupportedNativeMCP{} }
func (unsupportedNativeMCP) Name() string             { return "atomicqms_mcp" }
func (unsupportedNativeMCP) Description() string {
	return "Native MCP prototype is unavailable on this platform."
}
func (unsupportedNativeMCP) Parameters() map[string]interface{} {
	return map[string]interface{}{"type": "object", "properties": map[string]interface{}{"tool": map[string]interface{}{"type": "string"}}}
}
func (unsupportedNativeMCP) Execute(context.Context, map[string]interface{}) *ToolResult {
	return ErrorResult("Native MCP prototype is unavailable on this platform")
}
