package tools

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"
)

func TestNativeMCPCatalogRejectsInvalid(t *testing.T) {
	valid := `{"name":"example","description":"Read","inputSchema":{"type":"object"}}`
	for _, data := range []string{
		`{`, `{"version":1,"tools":[` + valid + `]} {}`, `{"version":2,"tools":[` + valid + `]}`,
		`{"version":1,"tools":[]}`, `{"version":1,"tools":[{"name":"example","description":"Read"}]}`,
		`{"version":1,"tools":[{"name":"example","description":"Read","inputSchema":{"type":"array"}}]}`,
		`{"version":1,"tools":[{"name":"example","description":5,"inputSchema":{"type":"object"}}]}`,
		`{"version":1,"tools":[{"name":"` + strings.Repeat("a", 55) + `","description":"Read","inputSchema":{"type":"object"}}]}`, `{"version":1,"tools":[` + valid + `,` + valid + `]}`,
		`{"version":1,"tools":[{"name":"bad name","description":"Read","inputSchema":{"type":"object"}}]}`,
		`{"version":1,"tools":[{"name":"example","description":null,"inputSchema":{"type":"object"}}]}`,
		`{"version":1,"tools":[{"description":"Read","inputSchema":{"type":"object"}}]}`,
		`{"version":1,"tools":[{"name":"example","description":"Read","inputSchema":[]}]}`,
	} {
		definitions, err := parseNativeMCPCatalog([]byte(data))
		if err == nil || len(definitions) != 0 {
			t.Fatalf("invalid catalog accepted: %s", data)
		}
	}
}

func TestNativeMCPCatalogFullSchemasIndependent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native unavailable")
	}
	definitions, err := parseNativeMCPCatalog(nativeMCPCatalog)
	if err != nil || len(definitions) != 48 {
		t.Fatalf("catalog: %d %v", len(definitions), err)
	}
	tools, err := NewNativePrototypeTools("http://127.0.0.1:1/mcp", "/missing", "/missing", true)
	if err != nil || len(tools) != 48 {
		t.Fatalf("startup needs network or credentials: %v", err)
	}
	other, err := NewNativePrototypeTools("", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	for index, tool := range tools {
		if tool.Name() != "atomicqms_"+definitions[index].Name || tool.Description() != definitions[index].Description {
			t.Fatal("definition changed")
		}
		schema := tool.Parameters()
		original, _ := json.Marshal(schema)
		schema["properties"].(map[string]interface{})["injected"] = true
		subsequent, _ := json.Marshal(tool.Parameters())
		independent, _ := json.Marshal(other[index].Parameters())
		if string(original) != string(subsequent) || string(original) != string(independent) {
			t.Fatal("shared mutable schema")
		}
		if definitions[index].Name == "create_or_update_file" {
			if _, exists := tool.Parameters()["properties"].(map[string]interface{})["encoding"]; exists {
				t.Fatal("invented encoding")
			}
		}
	}
}

func TestNativeMCPCatalogFailureNeverPartiallyConstructs(t *testing.T) {
	original := nativeMCPCatalog
	defer func() { nativeMCPCatalog = original }()
	nativeMCPCatalog = []byte(`{"version":1,"tools":[{"name":"get_me","description":"Read","inputSchema":{"type":"object"}},{"name":"bad name"}]}`)
	tools, err := NewNativePrototypeTools("", "", "", false)
	if err == nil || len(tools) != 0 {
		t.Fatal("partial or fallback tools constructed")
	}
}
