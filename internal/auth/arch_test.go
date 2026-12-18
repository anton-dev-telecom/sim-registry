package auth

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestAuthPackageBoundaries проверяет, что пакет auth (включая тесты) не импортирует
// net/http, HTTP-слой, сервер и другие доменные пакеты, а исходный код не ссылается
// на удалённый тип core.Req.
func TestAuthPackageBoundaries(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("no Go files found in internal/auth")
	}
	forbidden := []string{
		"net/http",
		"registry3/internal/httpapi",
		"registry3/internal/server",
		"registry3/internal/cards",
		"registry3/internal/imports",
		"registry3/internal/backups",
	}
	fset := token.NewFileSet()
	for _, file := range files {
		astFile, err := parser.ParseFile(fset, file, nil, 0)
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
		ast.Inspect(astFile, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Req" {
				return true
			}
			if ident, ok := sel.X.(*ast.Ident); ok && ident.Name == "core" {
				t.Errorf("%s references removed legacy type core.Req", file)
			}
			return true
		})
	}
}
