package testguard

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
)

// WritesTo lists where the product's own files in dir (no _test.go) assign one
// of names, take its address, or declare it by a call: the time limits a TestMain raises are vars
// for its sake alone (D-298), and a flag or an environment variable that
// reached one would be a way past a limit the gate depends on. Not seen: a
// write by //go:linkname or from another package's exported pointer.
func WritesTo(dir string, names ...string) (sites []string, err error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		tree, err := parser.ParseFile(fset, f, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		check := func(x ast.Expr) {
			for {
				p, ok := x.(*ast.ParenExpr)
				if !ok {
					break
				}
				x = p.X
			}
			if id, ok := x.(*ast.Ident); ok && slices.Contains(names, id.Name) {
				p := fset.Position(id.Pos())
				sites = append(sites, fmt.Sprintf("%s:%d %s", filepath.Base(p.Filename), p.Line, id.Name))
			}
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				for _, l := range n.Lhs {
					check(l)
				}
			case *ast.ValueSpec: // `= fromEnv()`, whose default would look shipped
				for i, id := range n.Names {
					if i < len(n.Values) {
						ast.Inspect(n.Values[i], func(v ast.Node) bool {
							if _, ok := v.(*ast.CallExpr); ok {
								check(id)
								return false
							}
							return true
						})
					}
				}
			case *ast.IncDecStmt:
				check(n.X)
			case *ast.RangeStmt:
				check(n.Key)
				check(n.Value)
			case *ast.UnaryExpr:
				if n.Op == token.AND {
					check(n.X)
				}
			}
			return true
		})
	}
	return sites, nil
}
