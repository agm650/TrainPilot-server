package contract

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/contracttest"
)

func TestPublicContractsRemainCompatibleWithApplication120Baseline(t *testing.T) {
	for name, want := range map[string]string{"openapi.yaml": "dddcb06b977d9b74e6ea6473fe4d44e424a95789a7dca4172ff1edeb95ea290d", "asyncapi.yaml": "789d0b3b1b38b8a7b897d64876625175f86bef6e1c18f2160008e450e31465b1"} {
		data, err := os.ReadFile("testdata/app-1.2.0/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != want {
			t.Fatalf("baseline %s changed; an explicit version/migration decision is required", name)
		}
	}
	baseline, err := contracttest.Load("testdata/app-1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	current, err := contracttest.Load("../../api")
	if err != nil {
		t.Fatal(err)
	}
	for name, doc := range baseline.Documents {
		if findings := contracttest.Incompatibilities(doc, current.Documents[name]); len(findings) > 0 {
			t.Errorf("%s incompatible with app 1.2.0 d3b4e7b:\n%s", name, strings.Join(findings, "\n"))
		}
	}
}

func TestPublicSchemasCompileWithOnlyBundledResources(t *testing.T) {
	c, err := contracttest.Load("../../api")
	if err != nil {
		t.Fatal(err)
	}
	for file, doc := range c.Documents {
		components := doc["components"].(map[string]any)
		for name := range components["schemas"].(map[string]any) {
			err := c.Compile(file, "/components/schemas/"+name)
			if err != nil {
				t.Errorf("compile %s %s: %v", file, name, err)
			}
		}
		if messages, ok := components["messages"].(map[string]any); ok {
			for name := range messages {
				if err := c.Compile(file, "/components/messages/"+name+"/payload"); err != nil {
					t.Errorf("compile event %s: %v", name, err)
				}
			}
		}
	}
}

func TestCompatibilityCheckerDetectsMutationsAndAllowsAdditions(t *testing.T) {
	original := map[string]any{"type": "object", "required": []any{"status"}, "properties": map[string]any{"status": map[string]any{"type": "string", "enum": []any{"ok", "error"}}, "description": map[string]any{"type": "string"}}}
	for name, mutate := range map[string]func(map[string]any){
		"removed field":             func(d map[string]any) { delete(d["properties"].(map[string]any), "status") },
		"removed description field": func(d map[string]any) { delete(d["properties"].(map[string]any), "description") },
		"type": func(d map[string]any) {
			d["properties"].(map[string]any)["status"].(map[string]any)["type"] = "integer"
		},
		"enum or stable error code": func(d map[string]any) {
			d["properties"].(map[string]any)["status"].(map[string]any)["enum"] = []any{"renamed_error"}
		},
		"new required":      func(d map[string]any) { d["required"] = []any{"status", "new"} },
		"removed guarantee": func(d map[string]any) { d["required"] = []any{} },
		"new constraint":    func(d map[string]any) { d["additionalProperties"] = false },
	} {
		t.Run(name, func(t *testing.T) {
			data, _ := json.Marshal(original)
			var mutated map[string]any
			_ = json.Unmarshal(data, &mutated)
			mutate(mutated)
			if len(contracttest.Incompatibilities(original, mutated)) == 0 {
				t.Fatal("breaking mutation accepted")
			}
		})
	}
	data, _ := json.Marshal(original)
	var additive map[string]any
	_ = json.Unmarshal(data, &additive)
	additive["properties"].(map[string]any)["optional"] = map[string]any{"type": "integer"}
	additive["properties"].(map[string]any)["status"].(map[string]any)["enum"] = []any{"ok", "error", "future"}
	if findings := contracttest.Incompatibilities(original, additive); len(findings) > 0 {
		t.Fatal(findings)
	}
}
