package config

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// GetSealedSecret hands out a declared secret's stored value: only OpenSecret
// (and the service standing in for the store), and the boot sweep, which
// re-seals, may call it. Anything else reads a secret with OpenSecret.
func TestOnlyOpenSecretReadsSealedSecrets(t *testing.T) {
	allowed := map[string]bool{
		"internal/app/config/secrets.go": true,
		"internal/app/config/service.go": true,
		"internal/app/secrets/sweep.go":  true,
	}
	root := filepath.Join("..", "..", "..")
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			fset := token.NewFileSet()
			node, perr := parser.ParseFile(fset, path, nil, 0)
			if perr != nil {
				return perr
			}
			ast.Inspect(node, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "GetSealedSecret" && !allowed[rel] {
					t.Errorf("%s: reads a sealed secret directly, use appconfig.OpenSecret", fset.Position(call.Pos()))
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
