package docs

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestCLIFlagsAreDocumented(t *testing.T) {
	const guide = "docs/USER_GUIDE.md"
	lines := readLines(t, filepath.Join(repoRoot, guide))
	allFlags := documentedFlags(strings.Join(lines, "\n"))
	topLevelFlags := documentedFlags(commandLineOptionRows(lines))
	internalFlags := map[string]bool{
		"cpu-profile": true, // Runtime profiling is for maintainers.
	}

	for _, file := range []string{"main.go", "web.go", "ctl.go"} {
		t.Run(file, func(t *testing.T) {
			path := filepath.Join("cmd", "b9s", file)
			fset := token.NewFileSet()
			source, err := parser.ParseFile(fset, filepath.Join(repoRoot, path), nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(source, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				method, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || (method.Sel.Name != "Bool" && method.Sel.Name != "String" && method.Sel.Name != "Int") {
					return true
				}
				receiver, ok := method.X.(*ast.Ident)
				if !ok || (!isFlagPackage(receiver) && !isLocalFlagSet(receiver)) {
					return true
				}
				line := fset.Position(call.Pos()).Line
				literal, ok := call.Args[0].(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					t.Errorf("%s:%d: use a string literal for the flag name so its documentation can be checked", path, line)
					return true
				}
				name, err := strconv.Unquote(literal.Value)
				if err != nil {
					t.Errorf("%s:%d: invalid flag name: %v", path, line, err)
					return true
				}
				if internalFlags[name] {
					return true
				}
				option := "--" + name
				if isFlagPackage(receiver) && !topLevelFlags[option] {
					t.Errorf("%s:%d: document %s in the Command-line options table in %s", path, line, option, guide)
				} else if !allFlags[option] {
					t.Errorf("%s:%d: document %s in %s", path, line, option, guide)
				}
				return true
			})
		})
	}
}

func isFlagPackage(id *ast.Ident) bool {
	return id.Name == "flag" && id.Obj == nil
}

func isLocalFlagSet(id *ast.Ident) bool {
	if id.Obj == nil {
		return false
	}
	switch decl := id.Obj.Decl.(type) {
	case *ast.AssignStmt:
		for i, lhs := range decl.Lhs {
			if lhs.Pos() == id.Obj.Pos() && i < len(decl.Rhs) {
				return isNewFlagSet(decl.Rhs[i])
			}
		}
	case *ast.ValueSpec:
		for i, name := range decl.Names {
			if name.Obj == id.Obj && i < len(decl.Values) {
				return isNewFlagSet(decl.Values[i])
			}
		}
	}
	return false
}

func isNewFlagSet(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	method, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || method.Sel.Name != "NewFlagSet" {
		return false
	}
	receiver, ok := method.X.(*ast.Ident)
	return ok && isFlagPackage(receiver)
}

// Match the whole name so that --banner-link cannot count as --banner.
var flagToken = regexp.MustCompile(`(?:^|[^[:alnum:]_-])(--[[:alnum:]_-]+)`)

func documentedFlags(text string) map[string]bool {
	flags := make(map[string]bool)
	for _, match := range flagToken.FindAllStringSubmatch(text, -1) {
		flags[match[1]] = true
	}
	return flags
}

func commandLineOptionRows(lines []string) string {
	var rows []string
	inOptions := false
	for _, line := range lines {
		if strings.HasPrefix(line, "## ") {
			inOptions = line == "## Command-line options"
		}
		if inOptions && strings.HasPrefix(line, "|") {
			rows = append(rows, line)
		}
	}
	return strings.Join(rows, "\n")
}
