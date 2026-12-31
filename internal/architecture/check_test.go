package architecture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestActualRepositoryBoundaries(t *testing.T) {
	graph, err := Inspect(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if graph.Files == 0 || len(graph.Edges) == 0 {
		t.Fatal("empty dependency map")
	}
	for _, violation := range Check(graph) {
		t.Error(violation.String())
	}
}

func TestForbiddenImportsAndExplicitCompositionExceptions(t *testing.T) {
	for _, tc := range []struct {
		file, imported string
		allowed        bool
	}{
		{"internal/service/added.go", internal("store"), false},
		{"internal/service/added.go", internal("datatransfer/sqlite"), false},
		{"internal/api/added.go", "database/sql", false},
		{"internal/transfer/added.go", "modernc.org/sqlite/lib", false},
		{"internal/service/added.go", internal("database"), false},
		{"internal/service/added.go", internal("station/dccex"), false},
		{"internal/model/added.go", internal("api"), false},
		{"internal/domain/added.go", "os", false},
		{"internal/domain/added.go", "net/http", false},
		{"internal/coordination/added.go", internal("station"), false},
		{"internal/api/added.go", internal("station/simulator"), false},
		{"internal/model/model.go", internal("station"), true},
		{"internal/service/repository.go", internal("persistence"), true},
		{"internal/database/backend.go", internal("store"), true},
		{"internal/application/application.go", internal("store"), true},
		{"internal/datatransfer/sqlite/adapter.go", internal("sqlite"), true},
		{"internal/observability/sqlite.go", "database/sql", true},
		{"internal/backup/sqlite.go", "modernc.org/sqlite", true},
		{"internal/api/server.go", internal("station/simulator"), true},
		{"internal/benchmark/scenario.go", internal("station/simulator/scenario"), true},
		{"internal/benchmark/engine.go", internal("client"), true},
		{"internal/service/sqlite_fixture_test.go", internal("store"), true},
		{"tests/integration/fixture_test.go", internal("station/dccex"), true},
	} {
		t.Run(tc.file+"/"+tc.imported, func(t *testing.T) {
			edge := Edge{File: tc.file, Line: 7, From: Module + "/" + filepath.ToSlash(filepath.Dir(tc.file)), To: tc.imported, Role: role(tc.file)}
			violations := Check(Graph{Edges: []Edge{edge}})
			if (len(violations) == 0) != tc.allowed {
				t.Fatal(violations)
			}
			if len(violations) > 0 {
				message := violations[0].String()
				if !strings.Contains(message, tc.file+":7") || !strings.Contains(message, tc.imported) {
					t.Fatal("imprecise diagnostic", message)
				}
			}
		})
	}
}

func TestInspectionIncludesConditionalImportsAndIgnoresNonSourceDirectories(t *testing.T) {
	root := t.TempDir()
	write := func(path, contents string) {
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module "+Module+"\n")
	write("internal/service/windows.go", "//go:build windows\n\npackage service\nimport _ \"database/sql\"\n")
	write("internal/service/fixture_test.go", "package service\nimport _ \""+internal("store")+"\"\n")
	write("internal/service/.ignored/broken.go", "not Go")
	write("unrelated/broken.go", "not Go")
	graph, err := Inspect(root)
	if err != nil {
		t.Fatal(err)
	}
	violations := Check(graph)
	if graph.Files != 2 || len(violations) != 1 || violations[0].Edge.File != "internal/service/windows.go" {
		t.Fatal(graph, violations)
	}
}
