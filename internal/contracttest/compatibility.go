package contracttest

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// Incompatibilities conservatively preserves the existing structural contract.
// New optional properties, endpoints, messages and enum values are additive.
// Constraint changes are review points, even when their variance may be safe.
func Incompatibilities(baseline, current any) []string {
	var findings []string
	var compare func(string, any, any)
	compare = func(path string, old, next any) {
		switch old := old.(type) {
		case map[string]any:
			names := strings.HasSuffix(path, "/properties") || strings.HasSuffix(path, "/schemas") || strings.HasSuffix(path, "/messages") || strings.HasSuffix(path, "/paths") || strings.HasSuffix(path, "/responses")
			object, ok := next.(map[string]any)
			if !ok {
				findings = append(findings, path+": object removed or type changed")
				return
			}
			for key, value := range old {
				if !names && metadata(key) {
					continue
				}
				other, exists := object[key]
				if !exists {
					findings = append(findings, path+"/"+key+": removed")
					continue
				}
				compare(path+"/"+key, value, other)
			}
			for key := range object {
				if _, exists := old[key]; !exists && !names && constraint(key) {
					findings = append(findings, path+"/"+key+": new constraint requires compatibility review")
				}
			}
		case []any:
			values, ok := next.([]any)
			if !ok {
				findings = append(findings, path+": array type changed")
				return
			}
			if strings.HasSuffix(path, "/enum") || strings.HasSuffix(path, "/required") {
				for _, value := range old {
					if !slices.ContainsFunc(values, func(other any) bool { return reflect.DeepEqual(value, other) }) {
						findings = append(findings, fmt.Sprintf("%s: value %v removed", path, value))
					}
				}
				if strings.HasSuffix(path, "/required") && len(old) != len(values) {
					findings = append(findings, path+": required fields changed")
				}
				return
			}
			if len(values) < len(old) {
				findings = append(findings, path+": alternatives/parameters removed")
				return
			}
			for i, value := range old {
				compare(fmt.Sprintf("%s/%d", path, i), value, values[i])
			}
			for _, value := range values[len(old):] {
				if object, ok := value.(map[string]any); ok && object["required"] == true {
					findings = append(findings, path+": new required parameter")
				}
			}
		default:
			if !reflect.DeepEqual(old, next) {
				x, _ := json.Marshal(old)
				y, _ := json.Marshal(next)
				findings = append(findings, fmt.Sprintf("%s: %s changed to %s", path, x, y))
			}
		}
	}
	compare("", baseline, current)
	slices.Sort(findings)
	return findings
}

func metadata(key string) bool {
	switch key {
	case "description", "summary", "title", "example", "examples", "externalDocs", "deprecated", "version", "contact", "license", "tags":
		return true
	}
	return strings.HasPrefix(key, "x-")
}

func constraint(key string) bool {
	switch key {
	case "required", "type", "enum", "const", "additionalProperties", "unevaluatedProperties", "pattern", "format", "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "minLength", "maxLength", "minItems", "maxItems", "uniqueItems", "allOf", "anyOf", "oneOf", "not", "if", "then", "else", "security":
		return true
	}
	return false
}
