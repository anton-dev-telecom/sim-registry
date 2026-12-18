package core

import (
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// TestErrorAndTxLayerImports проверяет, что новые файлы слоя ошибок и
// транзакций (errors.go, tx.go) не импортируют net/http, HTTP-слой, сервер
// и доменные пакеты. Legacy-адаптер Req в core.go будет удалён в шаге 10.
func TestErrorAndTxLayerImports(t *testing.T) {
	forbidden := []string{
		"net/http",
		"registry3/internal/httpapi",
		"registry3/internal/server",
		"registry3/internal/auth",
		"registry3/internal/cards",
		"registry3/internal/imports",
		"registry3/internal/backups",
	}
	fset := token.NewFileSet()
	for _, file := range []string{"errors.go", "tx.go"} {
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
