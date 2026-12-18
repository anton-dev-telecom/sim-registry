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
		"registry3/internal/auth",
		"registry3/internal/cards",
		"registry3/internal/imports",
		"registry3/internal/backups",
		"registry3/internal/core",
		"registry3/internal/server",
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
