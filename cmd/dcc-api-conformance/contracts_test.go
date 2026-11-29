package main

import (
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Check the actual YAML tree as well as the endpoint inventory. Text matching
// alone does not catch misplaced fields or broken recursive schema references.
func TestAPIContractsParseAndResolveSchemaReferences(t *testing.T) {
	documents := map[string]map[string]any{}
	for _, name := range []string{"openapi.yaml", "asyncapi.yaml"} {
		data, err := os.ReadFile("../../api/" + name)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := yaml.Unmarshal(data, &doc); err != nil {
			t.Fatal(name, err)
		}
		documents[name] = doc
	}
	resolve := func(file, ref string) any {
		t.Helper()
		parts := strings.SplitN(ref, "#", 2)
		if len(parts) != 2 {
			t.Fatalf("unsupported reference %s: %s", file, ref)
		}
		if parts[0] != "" {
			file = strings.TrimPrefix(parts[0], "./")
		}
		var current any = documents[file]
		for _, part := range strings.Split(strings.TrimPrefix(parts[1], "/"), "/") {
			object, ok := current.(map[string]any)
			if !ok {
				t.Fatalf("unresolved reference %s: %s", file, ref)
			}
			part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
			current, ok = object[part]
			if !ok {
				t.Fatalf("unresolved reference %s: %s", file, ref)
			}
		}
		return current
	}
	var walk func(string, any)
	walk = func(file string, value any) {
		switch value := value.(type) {
		case map[string]any:
			if ref, ok := value["$ref"].(string); ok {
				resolve(file, ref)
			}
			for _, child := range value {
				walk(file, child)
			}
		case []any:
			for _, child := range value {
				walk(file, child)
			}
		}
	}
	for file, doc := range documents {
		walk(file, doc)
	}
	field := resolve("openapi.yaml", "#/components/schemas/SignalDefinitionInput/properties/profileConfiguration").(map[string]any)
	if field["writeOnly"] != true {
		t.Fatal("inline profile configuration must remain write-only")
	}
}
