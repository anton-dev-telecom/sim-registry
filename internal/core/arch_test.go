package core

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestArchitectureBoundaries проверяет, что production-файлы internal/core и
// доменных пакетов auth, cards, imports, backups не импортируют net/http,
// HTTP-слой и сервер, а код пакетов не ссылается на удалённые core.Req и
// legacy-адаптер adaptLegacy. Для пакетов без HTTP-зависимости net/http
// запрещён и в тестовых файлах.
func TestArchitectureBoundaries(t *testing.T) {
	packages := []struct {
		dir        string
		forbidHTTP bool
	}{
		{dir: ".", forbidHTTP: true},
		{dir: filepath.Join("..", "auth"), forbidHTTP: true},
		{dir: filepath.Join("..", "cards"), forbidHTTP: true},
		{dir: filepath.Join("..", "imports"), forbidHTTP: true},
		{dir: filepath.Join("..", "backups"), forbidHTTP: true},
		{dir: filepath.Join("..", "server"), forbidHTTP: false},
	}
	fset := token.NewFileSet()
	for _, pkg := range packages {
		files, err := filepath.Glob(filepath.Join(pkg.dir, "*.go"))
		if err != nil {
			t.Fatalf("glob %s: %v", pkg.dir, err)
		}
		if len(files) == 0 {
			t.Fatalf("no Go files found in %s", pkg.dir)
		}
		for _, file := range files {
			isTest := strings.HasSuffix(file, "_test.go")
			astFile, err := parser.ParseFile(fset, file, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", file, err)
			}
			for _, spec := range astFile.Imports {
				path, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					t.Fatalf("unquote import in %s: %v", file, err)
				}
				if pkg.forbidHTTP && path == "net/http" {
					t.Errorf("%s imports forbidden package %q", file, path)
				}
				if pkg.forbidHTTP && !isTest && (path == "github.com/anton-dev-telecom/sim-registry/internal/httpapi" || path == "github.com/anton-dev-telecom/sim-registry/internal/server") {
					t.Errorf("%s imports forbidden HTTP/server package %q", file, path)
				}
			}
			ast.Inspect(astFile, func(n ast.Node) bool {
				switch v := n.(type) {
				case *ast.SelectorExpr:
					if ident, ok := v.X.(*ast.Ident); ok && ident.Name == "core" && v.Sel.Name == "Req" {
						t.Errorf("%s references removed legacy type core.Req", file)
					}
				case *ast.Ident:
					if v.Name == "adaptLegacy" {
						t.Errorf("%s references removed legacy adapter adaptLegacy", file)
					}
				}
				return true
			})
		}
	}
}
