// Package contracttest validates public payloads in integration tests. It is not
// imported by server binaries. Resources are local and network loading is denied.
package contracttest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"
)

const resourceBase = "https://trainpilot.invalid/contracts/"

type Contracts struct {
	Documents map[string]map[string]any
	compiler  *jsonschema.Compiler
}

type noNetwork struct{}

func (noNetwork) Load(url string) (any, error) {
	return nil, fmt.Errorf("contract resource is not bundled: %s", url)
}

func Load(directory string) (*Contracts, error) {
	c := &Contracts{Documents: map[string]map[string]any{}, compiler: jsonschema.NewCompiler()}
	c.compiler.UseLoader(noNetwork{})
	c.compiler.AssertFormat()
	for _, name := range []string{"openapi.yaml", "asyncapi.yaml"} {
		data, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil {
			return nil, err
		}
		var yamlDocument map[string]any
		if err := yaml.Unmarshal(data, &yamlDocument); err != nil {
			return nil, err
		}
		// JSON conversion makes numeric values and maps use the validator's
		// documented JSON representation, including enum/const constraints.
		encoded, err := json.Marshal(yamlDocument)
		if err != nil {
			return nil, err
		}
		var doc map[string]any
		if err := json.Unmarshal(encoded, &doc); err != nil {
			return nil, err
		}
		c.Documents[name] = doc
		if err := c.compiler.AddResource(resourceBase+name, doc); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func pointerToken(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, "~", "~0"), "/", "~1")
}

func (c *Contracts) Resolve(file, pointer string) (any, error) {
	var current any = c.Documents[file]
	for _, token := range strings.Split(strings.TrimPrefix(pointer, "/"), "/") {
		token = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
		object, ok := current.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("not an object: %s#%s", file, pointer)
		}
		current, ok = object[token]
		if !ok {
			return nil, fmt.Errorf("missing contract: %s#%s", file, pointer)
		}
	}
	return current, nil
}

func (c *Contracts) Validate(file, pointer string, payload any) error {
	schema, err := c.compiler.Compile(resourceBase + file + "#" + pointer)
	if err != nil {
		return err
	}
	return schema.Validate(payload)
}

func (c *Contracts) Compile(file, pointer string) error {
	_, err := c.compiler.Compile(resourceBase + file + "#" + pointer)
	return err
}

func (c *Contracts) ValidateResponse(method, path string, status int, mediaType string, payload any) error {
	pointer := "/paths/" + pointerToken(path) + "/" + strings.ToLower(method) + "/responses/" + strconv.Itoa(status)
	response, err := c.Resolve("openapi.yaml", pointer)
	if err != nil {
		return err
	}
	if ref, ok := response.(map[string]any)["$ref"].(string); ok {
		if !strings.HasPrefix(ref, "#/") {
			return fmt.Errorf("unsupported response ref: %s", ref)
		}
		pointer = strings.TrimPrefix(ref, "#")
		response, err = c.Resolve("openapi.yaml", pointer)
		if err != nil {
			return err
		}
	}
	if response.(map[string]any)["content"] == nil {
		if payload != nil {
			return fmt.Errorf("unexpected body for %s %s %d", method, path, status)
		}
		return nil
	}
	return c.Validate("openapi.yaml", pointer+"/content/"+pointerToken(mediaType)+"/schema", payload)
}

func (c *Contracts) ValidateEvent(payload map[string]any) error {
	messages, err := c.Resolve("asyncapi.yaml", "/components/messages")
	if err != nil {
		return err
	}
	for id, value := range messages.(map[string]any) {
		message := value.(map[string]any)
		if message["name"] == payload["type"] {
			return c.Validate("asyncapi.yaml", "/components/messages/"+pointerToken(id)+"/payload", payload)
		}
	}
	return fmt.Errorf("event has no public schema: %v", payload["type"])
}
