package docs

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/yuin/goldmark"
	markdown "github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	table "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

func TestGuideOptionCells(t *testing.T) {
	const heading = "## Command-line options\n\n| Option | Effect |\n| --- | --- |\n"
	const reprobe = "| `--reprobe` | Refresh the capability check |\n"
	const debug = "| `--debug` | Write a log |\n"
	guide := heading + reprobe + debug

	cases := []struct {
		name, guide, file, option string
		want                      bool
	}{
		{"documented", guide, "main.go", "--reprobe", true},
		{"row deleted", strings.Replace(guide, reprobe, "", 1), "main.go", "--reprobe", false},
		{"effect cell", heading + "| `--debug` | See `--reprobe` |\n", "main.go", "--reprobe", false},
		{"dotted name", strings.Replace(guide, "--reprobe", "--reprobe.extra", 1), "main.go", "--reprobe", false},
		{"dotted name intact", strings.Replace(guide, "--reprobe", "--reprobe.extra", 1), "main.go", "--reprobe.extra", true},
		{"assigned value", heading + "| `--filter=<query>` | Apply a query |\n", "main.go", "--filter", true},
		{"option as an assigned value", heading + "| `--filter=--reprobe` | Apply a query |\n", "main.go", "--reprobe", false},
		{"paired flags", heading + "| `--background-mode`, `--no-background-mode` | Toggle loading |\n", "main.go", "--no-background-mode", true},
		{"optional pipes and aligned cells", "## Command-line options\n\nEffect | Option\n:--- | ---:\nRefresh | **`--reprobe`**\n", "main.go", "--reprobe", true},
		{"web options", "## Phone and browser\n\n### Pairing\n\n| Option | Effect |\n| --- | --- |\n| `--listen <addr>` | Serve |\n", "web.go", "--listen", true},
		{"web flag in wrong command", guide, "web.go", "--debug", false},
		{"ctl synopsis", heading + "| `ctl [--pane %N] branch [--if-known] <id>...` | Steer b9s |\n", "ctl.go", "--if-known", true},
		{"ctl synopsis for top-level flag", heading + "| `ctl [--reprobe]` | Steer b9s |\n", "main.go", "--reprobe", false},
		{"unrelated table", "## Projects\n\n| Key | Effect |\n| --- | --- |\n| `P` | See `--listen` |\n", "web.go", "--listen", false},
		{"fenced example", "## Command-line options\n\n```markdown\n| Option | Effect |\n| --- | --- |\n" + reprobe + "```\n", "main.go", "--reprobe", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := optionsInGuide(tc.guide)[tc.file][tc.option]
			if got != tc.want {
				t.Errorf("counts %s in %s: got %t, want %t", tc.option, tc.file, got, tc.want)
			}
		})
	}
}

func TestCLIFlagsAreDocumented(t *testing.T) {
	const guide = "docs/USER_GUIDE.md"
	lines := readLines(t, filepath.Join(repoRoot, guide))
	options := optionsInGuide(strings.Join(lines, "\n"))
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
				if file == "main.go" && internalFlags[name] {
					return true
				}
				option := "--" + name
				if !options[file][option] {
					t.Errorf("%s:%d: document %s in the command's Option column in %s", path, line, option, guide)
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

func optionsInGuide(guide string) map[string]map[string]bool {
	options := map[string]map[string]bool{
		"main.go": {},
		"web.go":  {},
		"ctl.go":  {},
	}
	source := []byte(guide)
	doc := goldmark.New(goldmark.WithExtensions(extension.Table)).Parser().Parse(text.NewReader(source))
	section := ""
	for block := doc.FirstChild(); block != nil; block = block.NextSibling() {
		switch block := block.(type) {
		case *markdown.Heading:
			if block.Level <= 2 {
				section = string(block.Text(source))
			}
		case *table.Table:
			for _, cell := range optionCells(block, source) {
				flags := options[optionCommand(section, cell)]
				if flags == nil {
					continue
				}
				// Split synopsis syntax while preserving punctuation inside names.
				for _, field := range strings.FieldsFunc(cell, func(r rune) bool {
					return unicode.IsSpace(r) || strings.ContainsRune(",[]", r)
				}) {
					if strings.HasPrefix(field, "--") {
						name, _, _ := strings.Cut(field, "=")
						flags[name] = true
					}
				}
			}
		}
	}
	return options
}

func optionCells(block *table.Table, source []byte) []string {
	header := block.FirstChild()
	column := 0
	for cell := header.FirstChild(); cell != nil; cell = cell.NextSibling() {
		label := strings.TrimSpace(string(cell.Text(source)))
		if strings.EqualFold(label, "Option") || strings.EqualFold(label, "Flag") {
			var cells []string
			for row := header.NextSibling(); row != nil; row = row.NextSibling() {
				cell := row.FirstChild()
				for i := 0; i < column && cell != nil; i++ {
					cell = cell.NextSibling()
				}
				if cell != nil {
					cells = append(cells, strings.TrimSpace(string(cell.Text(source))))
				}
			}
			return cells
		}
		column++
	}
	return nil
}

func optionCommand(section, cell string) string {
	first, _, _ := strings.Cut(cell, " ")
	switch section {
	case "Command-line options":
		switch first {
		case "ctl":
			return "ctl.go"
		case "web":
			return "web.go"
		}
		if strings.HasPrefix(cell, "--") {
			return "main.go"
		}
	case "Phone and browser":
		return "web.go"
	case "Steering b9s from another program":
		return "ctl.go"
	}
	return ""
}
