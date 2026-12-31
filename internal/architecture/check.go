// Package architecture checks the explicit dependency boundaries of this repo.
// It parses imports only, including files excluded by the current build tags.
package architecture

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const Module = "github.com/agm650/TrainPilot-server"

type Edge struct {
	File string `json:"file"`
	Line int    `json:"line"`
	From string `json:"from"`
	To   string `json:"to"`
	Role string `json:"role"`
}
type Graph struct {
	Files       int            `json:"files"`
	Edges       []Edge         `json:"edges"`
	FilesByRole map[string]int `json:"filesByRole"`
}
type Violation struct {
	Edge         Edge
	Rule, Reason string
}

func (v Violation) String() string {
	return fmt.Sprintf("%s:%d: %s: import %q: %s", v.Edge.File, v.Edge.Line, v.Rule, v.Edge.To, v.Reason)
}

func role(path string) string {
	if strings.HasSuffix(path, "_test.go") {
		return "test"
	}
	switch {
	case strings.HasPrefix(path, "cmd/"):
		return "cli"
	case strings.HasPrefix(path, "scripts/"):
		return "tool"
	case strings.HasPrefix(path, "internal/benchmark/"):
		return "benchmark"
	case strings.HasPrefix(path, "internal/application/"), strings.HasPrefix(path, "internal/database/"):
		return "composition"
	case strings.HasPrefix(path, "internal/maintenance/"), strings.HasPrefix(path, "internal/backup/"), strings.HasPrefix(path, "internal/diagnostic/"), strings.HasPrefix(path, "internal/datatransfer/"):
		return "maintenance"
	default:
		return "production"
	}
}

func Inspect(root string) (Graph, error) {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return Graph{}, err
	}
	if !strings.HasPrefix(string(data), "module "+Module+"\n") {
		return Graph{}, fmt.Errorf("unexpected module; review architecture.Module before checking")
	}
	graph := Graph{FilesByRole: map[string]int{}}
	fset := token.NewFileSet()
	// Enumerate source roots, never .git or environment-owned directories.
	for _, directory := range []string{"cmd", "internal", "scripts", "tests"} {
		path := filepath.Join(root, directory)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return graph, err
		}
		err := filepath.WalkDir(path, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if strings.HasPrefix(entry.Name(), ".") || entry.Name() == "vendor" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(entry.Name(), ".go") {
				return nil
			}
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			relative = filepath.ToSlash(relative)
			file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			graph.Files++
			graph.FilesByRole[role(relative)]++
			for _, spec := range file.Imports {
				imported, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return err
				}
				graph.Edges = append(graph.Edges, Edge{File: relative, Line: fset.Position(spec.Pos()).Line, From: Module + "/" + filepath.ToSlash(filepath.Dir(relative)), To: imported, Role: role(relative)})
			}
			return nil
		})
		if err != nil {
			return graph, err
		}
	}
	sort.Slice(graph.Edges, func(i, j int) bool {
		a, b := graph.Edges[i], graph.Edges[j]
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Line < b.Line
	})
	return graph, nil
}

func packageWithin(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}
func internal(path string) string { return Module + "/internal/" + path }
func concreteDatabase(path string) bool {
	return packageWithin(path, internal("store")) || packageWithin(path, internal("sqlite")) || packageWithin(path, internal("datatransfer/sqlite")) || packageWithin(path, "modernc.org/sqlite") || packageWithin(path, "database/sql")
}
func concreteStation(path string) bool {
	for _, driver := range []string{"dccex", "z21", "simulator"} {
		if packageWithin(path, internal("station/"+driver)) {
			return true
		}
	}
	return false
}

// Exceptions are file-scoped composition points, not whole-layer exemptions.
func databaseComposition(file string) bool {
	switch file {
	case "cmd/dccd/database.go", "internal/application/application.go", "internal/database/backend.go", "internal/datatransfer/sqlite/adapter.go", "internal/backup/sqlite.go", "internal/observability/sqlite.go":
		return true
	}
	return strings.HasPrefix(file, "internal/store/") || strings.HasPrefix(file, "internal/sqlite/")
}
func stationComposition(edge Edge) bool {
	file := edge.File
	if strings.HasPrefix(file, "internal/station/") {
		return true
	}
	switch file {
	case "cmd/dccd/main.go", "internal/diagnostic/extended_accessory.go":
		return true
	case "internal/api/server.go", "internal/api/handlers_simulator.go", "internal/benchmark/scenario.go":
		return packageWithin(edge.To, internal("station/simulator"))
	}
	return false
}

func Check(graph Graph) []Violation {
	var violations []Violation
	for _, edge := range graph.Edges {
		add := func(rule, reason string) {
			violations = append(violations, Violation{Edge: edge, Rule: rule, Reason: reason})
		}
		// Cross-layer fixtures are explicit test-only composition points.
		if edge.Role == "test" {
			continue
		}
		if concreteDatabase(edge.To) && !databaseComposition(edge.File) {
			add("database-boundary", "use a consumer-owned repository; select SQLite only at a documented composition point")
		}
		if concreteStation(edge.To) && !stationComposition(edge) {
			add("station-boundary", "depend on the station contract; construct a concrete driver only at a documented composition point")
		}
		pure := false
		for _, prefix := range []string{"model", "domain", "presentation", "topology"} {
			if packageWithin(edge.From, internal(prefix)) {
				pure = true
			}
		}
		if pure {
			for _, prefix := range []string{"api", "service", "transfer", "datatransfer", "database", "application", "observability"} {
				if packageWithin(edge.To, internal(prefix)) {
					add("pure-domain", "model and pure rules cannot import application, transport or infrastructure layers")
					break
				}
			}
			if edge.To == "os" || packageWithin(edge.To, "net") {
				add("pure-domain-io", "pure production rules cannot perform filesystem or network I/O")
			}
		}
		for _, prefix := range []string{"service", "api", "transfer"} {
			if packageWithin(edge.From, internal(prefix)) && packageWithin(edge.To, internal("database")) {
				add("consumer-composition", "backend selection belongs to application/CLI composition, not a consumer")
			}
		}
		if packageWithin(edge.From, internal("coordination")) {
			for _, prefix := range []string{"api", "service", "transfer", "datatransfer", "application", "database", "station"} {
				if packageWithin(edge.To, internal(prefix)) {
					add("coordination-boundary", "the coordinator owns guards, not services, storage or hardware")
					break
				}
			}
		}
	}
	return violations
}
