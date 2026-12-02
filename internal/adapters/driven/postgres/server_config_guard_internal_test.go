package postgres

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// No SQL on server_config outside server_config_repo.go: a repository that
// needs a setting uses its helpers, which refuse declared secrets.
func TestNoDirectSQLOnServerConfig(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "server_config_repo.go" {
			continue
		}
		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(node, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if ok && lit.Kind == token.STRING && strings.Contains(strings.ToLower(lit.Value), "server_config") {
				t.Errorf("%s: SQL on server_config outside server_config_repo.go: use configValue / putConfigValue", fset.Position(lit.Pos()))
			}
			return true
		})
	}
}
