package service_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// A layout that states UTC in plain text prints whatever clock the time has, so
// the time has to be converted where it is formatted. CI runs in UTC, where no
// test of a response can see the difference: this reads the source instead.
func TestFormat_LayoutsStatingUTCTakeUTCTimes(t *testing.T) {
	t.Parallel()

	fset := token.NewFileSet()
	files := parseSources(t, fset, "../../internal", "../../cli")
	constants := stringConstants(files)
	checked := 0

	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}

			receiver, layout := formatCall(call, file.Name.Name, constants)
			if !statesUTC(layout) {
				return true
			}

			checked++

			if !isUTCCall(receiver) {
				t.Errorf("%s: layout %q states UTC, format t.UTC()", fset.Position(call.Pos()), layout)
			}

			return true
		})
	}

	if checked == 0 {
		t.Fatal("found no layout that states UTC: the sources were not read")
	}
}

func parseSources(t *testing.T, fset *token.FileSet, roots ...string) []*ast.File {
	t.Helper()

	var files []*ast.File

	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}

			file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}

			files = append(files, file)

			return nil
		})
		if err != nil {
			t.Fatalf("read %s: %v", root, err)
		}
	}

	return files
}

// stringConstants returns the values of the string constants of files, by
// package name and constant name.
func stringConstants(files []*ast.File) map[string]string {
	constants := make(map[string]string)

	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			spec, ok := node.(*ast.ValueSpec)
			if !ok || len(spec.Names) != len(spec.Values) {
				return true
			}

			for i, name := range spec.Names {
				if value, ok := stringLiteral(spec.Values[i]); ok {
					constants[file.Name.Name+"."+name.Name] = value
				}
			}

			return true
		})
	}

	return constants
}

// formatCall returns the time and the layout of a call of Time.Format or
// Time.AppendFormat, and an empty layout for any other call.
func formatCall(call *ast.CallExpr, pkg string, constants map[string]string) (ast.Expr, string) {
	method, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || (method.Sel.Name != "Format" && method.Sel.Name != "AppendFormat") || len(call.Args) == 0 {
		return nil, ""
	}

	switch arg := call.Args[len(call.Args)-1].(type) {
	case *ast.Ident:
		return method.X, constants[pkg+"."+arg.Name]
	case *ast.SelectorExpr:
		if from, ok := arg.X.(*ast.Ident); ok {
			return method.X, constants[from.Name+"."+arg.Sel.Name]
		}
	default:
		if value, ok := stringLiteral(arg); ok {
			return method.X, value
		}
	}

	return nil, ""
}

func stringLiteral(expr ast.Expr) (string, bool) {
	literal, ok := expr.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return "", false
	}

	value, err := strconv.Unquote(literal.Value)

	return value, err == nil
}

// statesUTC reports whether layout says UTC whatever the time's zone is. The
// zone verbs Z07:00 and -0700 do not end this way.
func statesUTC(layout string) bool {
	return strings.HasSuffix(layout, "Z") || strings.HasSuffix(layout, "GMT") || strings.HasSuffix(layout, "+0000")
}

func isUTCCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}

	method, ok := call.Fun.(*ast.SelectorExpr)

	return ok && method.Sel.Name == "UTC"
}
