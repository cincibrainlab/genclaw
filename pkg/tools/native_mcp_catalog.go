package tools

import (
	_ "embed"
	"encoding/json"
	"errors"
	"regexp"
)

//go:embed native_mcp_catalog.json
var nativeMCPCatalog []byte

type nativeMCPCatalogDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

func parseNativeMCPCatalog(data []byte) ([]nativeMCPCatalogDefinition, error) {
	fail := errors.New("native MCP catalog unavailable or invalid")
	var catalog struct {
		Version int               `json:"version"`
		Tools   []json.RawMessage `json:"tools"`
	}
	if json.Unmarshal(data, &catalog) != nil || catalog.Version != 1 || len(catalog.Tools) == 0 {
		return nil, fail
	}
	definitions := make([]nativeMCPCatalogDefinition, 0, len(catalog.Tools))
	seen := map[string]bool{}
	validName := regexp.MustCompile(`^[a-zA-Z0-9_-]{1,54}$`)
	for _, raw := range catalog.Tools {
		var definition nativeMCPCatalogDefinition
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &definition) != nil || json.Unmarshal(raw, &fields) != nil || string(fields["description"]) == "null" || fields["description"] == nil || !validName.MatchString(definition.Name) || seen[definition.Name] {
			return nil, fail
		}
		var schema map[string]interface{}
		if json.Unmarshal(definition.InputSchema, &schema) != nil || schema == nil || schema["type"] != "object" {
			return nil, fail
		}
		seen[definition.Name] = true
		definitions = append(definitions, definition)
	}
	return definitions, nil
}
