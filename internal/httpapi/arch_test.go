package httpapi

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestPackageImports проверяет, что пакет httpapi не импортирует доменные
// пакеты, internal/core, internal/server и драйвер PostgreSQL, сохраняя
// независимость транспортного слоя.
func TestPackageImports(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("no Go files found in internal/httpapi")
	}
	forbidden := []string{
		"github.com/anton-dev-telecom/sim-registry/internal/auth",
		"github.com/anton-dev-telecom/sim-registry/internal/cards",
		"github.com/anton-dev-telecom/sim-registry/internal/imports",
		"github.com/anton-dev-telecom/sim-registry/internal/backups",
		"github.com/anton-dev-telecom/sim-registry/internal/core",
		"github.com/anton-dev-telecom/sim-registry/internal/server",
		"github.com/lib/pq",
	}
	fset := token.NewFileSet()
	for _, file := range files {
		astFile, err := parser.ParseFile(fset, file, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", file, err)
		}
		for _, spec := range astFile.Imports {
			path, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatalf("unquote import in %s: %v", file, err)
			}
			for _, bad := range forbidden {
				if path == bad || strings.HasPrefix(path, bad+"/") {
					t.Errorf("%s imports forbidden package %q", file, path)
				}
			}
		}
	}
}
