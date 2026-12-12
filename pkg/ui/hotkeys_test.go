package ui

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vanderheijden86/b9s/pkg/config"
	"github.com/vanderheijden86/b9s/pkg/model"
)

func TestShortCutSpellsKeysAsK9sDoes(t *testing.T) {
	for in, want := range map[string]string{
		"F1": "f1", "f12": "f12", "Ctrl-T": "ctrl+t", "ctrl-t": "ctrl+t", "Alt-x": "alt+x",
		"Shift-E": "E", "Shift-0": ")", "Shift-1": "!", "x": "x", "E": "E", "|": "|",
	} {
		got, err := keyForShortCut(in)
		if err != nil || got != want {
			t.Errorf("keyForShortCut(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", " ", "F13", "Ctrl-1", "Ctrl-Shift-T", "Shift-;", "ctrl+t", "Hyper-x"} {
		if got, err := keyForShortCut(in); err == nil {
			t.Errorf("keyForShortCut(%q) = %q, want an error", in, got)
		}
	}
}

func TestResolveHotkeysRunsCommands(t *testing.T) {
	hk, errs := ResolveHotkeys(config.Hotkeys{
		{Name: "open-epics", ShortCut: "Ctrl-T", Description: "Open epics", Command: "epic status:open"},
		{Name: "layout", ShortCut: "Ctrl-G", Command: "layout"},
	})
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	h, ok := hk.Lookup("ctrl+t", "")
	if !ok || h.Label() != "Open epics" || h.command.Query != "status:open" || h.command.IssueType != model.TypeEpic {
		t.Errorf("ctrl+t = %+v ok=%v", h, ok)
	}
	if h, _ := hk.Lookup("ctrl+g", ""); h.Label() != "layout" {
		t.Errorf("a hotkey without a description is labelled by its command, got %q", h.Label())
	}
	if len(hk.All()) != 2 {
		t.Errorf("All() = %d, want 2", len(hk.All()))
	}
}

func TestResolveHotkeysRejectsLoudly(t *testing.T) {
	tests := []struct {
		name   string
		hotkey config.Hotkey
		want   string
	}{
		{"unknown command", config.Hotkey{ShortCut: "Ctrl-T", Command: "explode"}, "unknown command: explode"},
		{"no command", config.Hotkey{ShortCut: "Ctrl-T"}, "needs a command"},
		{"no shortCut", config.Hotkey{Command: "epic"}, "needs a shortCut"},
		{"bad shortCut", config.Hotkey{ShortCut: "Ctrl-Shift-X", Command: "epic"}, "not a valid shortCut"},
		{"unknown query field", config.Hotkey{ShortCut: "Ctrl-T", Command: "epic typ:x"}, `unknown query field "typ"`},
		{"args on a command without them", config.Hotkey{ShortCut: "Ctrl-T", Command: "mouse on"}, "takes no arguments"},
		{"built-in key without override", config.Hotkey{ShortCut: "x", Command: "epic"}, "built-in"},
		{"reserved key even with override", config.Hotkey{ShortCut: "Shift-G", Command: "epic", Override: true}, "reserved"},
		{"digit is reserved", config.Hotkey{ShortCut: "3", Command: "epic", Override: true}, "reserved"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.hotkey.Name = "h"
			hk, errs := ResolveHotkeys(config.Hotkeys{tt.hotkey})
			if len(errs) != 1 || !strings.Contains(errs[0].Error(), tt.want) || !strings.Contains(errs[0].Error(), `hotKeys.h`) {
				t.Fatalf("errs = %v, want one naming hotKeys.h and containing %q", errs, tt.want)
			}
			if len(hk.All()) != 0 {
				t.Errorf("a rejected hotkey must not load")
			}
		})
	}
}

func TestResolveHotkeysOverrideShadowsBuiltIn(t *testing.T) {
	hk, errs := ResolveHotkeys(config.Hotkeys{{Name: "e", ShortCut: "F1", Command: "bug", Override: true}})
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, ok := hk.Lookup("f1", ""); !ok {
		t.Error("override hotkey missing")
	}
}

func TestResolveHotkeysRejectsTwoNamesOnOneKey(t *testing.T) {
	hk, errs := ResolveHotkeys(config.Hotkeys{
		{Name: "a", ShortCut: "Ctrl-T", Command: "epic"},
		{Name: "b", ShortCut: "ctrl-t", Command: "bug"},
	})
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), `already bound by hotKeys.a`) {
		t.Fatalf("errs = %v, want one duplicate error", errs)
	}
	if h, _ := hk.Lookup("ctrl+t", ""); h.Name != "a" {
		t.Errorf("the first hotkey must win, got %+v", h)
	}
}

// Guard: a key handled by a built-in switch must be known to the collision
// check, so a user binding can never shadow it without override: true.
func TestEveryHandledKeyIsKnownToCollisionCheck(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	literal := regexp.MustCompile(`(?:case\s+|String\(\)\s*==\s*)((?:"[^"]*"(?:\s*,\s*)?)+)`)
	quoted := regexp.MustCompile(`"([^"]*)"`)
	keyLike := regexp.MustCompile(`^(.|ctrl\+.+|alt\+.+|f[0-9]+|shift\+tab|enter|esc|tab|space|backspace|delete|up|down|left|right|home|end|pgup|pgdown)$`)
	var missing []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range literal.FindAllStringSubmatch(string(src), -1) {
			for _, q := range quoted.FindAllStringSubmatch(m[1], -1) {
				k, err := strconv.Unquote(q[0])
				if err != nil || k == "" || k == " " || !keyLike.MatchString(k) || isKnownKey(k) {
					continue
				}
				missing = append(missing, f+": "+k)
			}
		}
	}
	if len(missing) > 0 {
		t.Errorf("keys handled in the UI but absent from builtinKeys or reservedKeys in keybindings.go:\n%s", strings.Join(missing, "\n"))
	}
}

func keybindingTestModel(t *testing.T, hotkeys config.Hotkeys) Model {
	t.Helper()
	issues := []model.Issue{
		{ID: "t-1", Title: "Epic one", Status: model.StatusOpen, IssueType: model.TypeEpic, Priority: 1},
		{ID: "t-2", Title: "Bug two", Status: model.StatusOpen, IssueType: model.TypeBug, Priority: 1},
		{ID: "t-3", Title: "Task three", Status: model.StatusOpen, IssueType: model.TypeTask, Priority: 1},
	}
	resolved, errs := ResolveHotkeys(hotkeys)
	if len(errs) != 0 {
		t.Fatalf("hotkeys: %v", errs)
	}
	m := NewModel(issues, "").WithConfig(config.DefaultConfig(), "p", t.TempDir()).WithHotkeys(resolved)
	m.width, m.height = 120, 40
	return m
}

func pressNamedKey(m Model, key string) Model {
	msg, ok := keyMsgFor(key)
	if !ok {
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	}
	updated, _ := m.Update(msg)
	return updated.(Model)
}

// A hotkey runs its : command, as a k9s hotkey does. With query terms the
// command replaces the shared query.
func TestHotkeyRunsItsCommand(t *testing.T) {
	m := keybindingTestModel(t, config.Hotkeys{{Name: "oe", ShortCut: "Ctrl-T", Command: "epic status:open"}})
	m.setQueryText("label:ui")
	m.queryState.Accept()
	m = pressNamedKey(m, "ctrl+t")
	if got := m.QueryText(); got != "status:open type:epic" {
		t.Fatalf("query = %q, want status:open type:epic", got)
	}
	if n := len(m.FilteredIssues()); n != 1 {
		t.Errorf("shows %d issues, want the one open epic", n)
	}
}

func TestHotkeyOverridesBuiltInKey(t *testing.T) {
	m := keybindingTestModel(t, config.Hotkeys{{Name: "bugs", ShortCut: "b", Command: "bug", Override: true}})
	m = pressNamedKey(m, "b")
	if m.IsBoardView() {
		t.Error("overridden b must not open the board")
	}
	if got := m.QueryText(); got != "type:bug" {
		t.Errorf("query = %q, want type:bug", got)
	}
}

func TestHotkeyOverridesFunctionKey(t *testing.T) {
	m := keybindingTestModel(t, config.Hotkeys{{Name: "chores", ShortCut: "F1", Command: "chore", Override: true}})
	m = pressFKey(m, 1)
	if got := m.QueryText(); got != "type:chore" {
		t.Errorf("query = %q, want type:chore", got)
	}
}

func TestHotkeysAppearInFooterAndHelp(t *testing.T) {
	m := keybindingTestModel(t, config.Hotkeys{{Name: "oe", ShortCut: "Ctrl-T", Command: "epic status:open", Description: "Open epics"}})
	if footer := m.renderFooter(); !strings.Contains(footer, "Open epics") || !strings.Contains(footer, "^t") {
		t.Errorf("footer misses the hotkey hint: %q", footer)
	}
	m = pressNamedKey(m, "?")
	if help := m.View(); !strings.Contains(help, "Hotkeys") || !strings.Contains(help, "Open epics") || !strings.Contains(help, ":epic") {
		t.Errorf("help overlay misses the hotkeys section:\n%s", stripANSI(help))
	}
}

func hotkeyYAMLTestEntries(t *testing.T, body string) config.Hotkeys {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hotkeys.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	entries, err := config.LoadHotkeysFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestScopedHotkeyPrecedence(t *testing.T) {
	entries := hotkeyYAMLTestEntries(t, `hotKeys:
  global:
    shortCut: Ctrl-T
    command: issues title:global
  list:
    view: list
    shortCut: Ctrl-T
    command: issues title:list
  board:
    view: board
    shortCut: Ctrl-T
    command: issues title:board
  tree:
    view: tree
    shortCut: Ctrl-T
    command: issues title:tree
`)
	for _, tc := range []struct {
		name string
		keys []string
		want string
	}{
		{"tree", nil, "title:tree"},
		{"list", []string{"t"}, "title:list"},
		{"query forces list", []string{"f1"}, "title:list"},
		{"board", []string{"b"}, "title:board"},
		{"detail", []string{"enter"}, "title:global"},
		{"graph", []string{"g"}, "title:global"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := typeKeys(keybindingTestModel(t, entries), tc.keys...)
			m = pressNamedKey(m, "ctrl+t")
			if got := m.QueryText(); got != tc.want {
				t.Fatalf("query = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestHotkeyUnbindConsumesKeyOnlyInItsView(t *testing.T) {
	entries := hotkeyYAMLTestEntries(t, `hotKeys:
  global:
    shortCut: F1
    command: bug
    override: true
  free:
    view: board
    shortCut: F1
    unbind: true
    override: true
  board-sort:
    view: board
    shortCut: s
    unbind: true
    override: true
`)
	m := pressNamedKey(keybindingTestModel(t, entries), "b")
	m.width = 200
	swimMode := m.board.GetSwimLaneMode()
	for _, key := range []string{"f1", "s"} {
		m = pressNamedKey(m, key)
	}
	if m.QueryText() != "" || m.board.GetSwimLaneMode() != swimMode {
		t.Fatalf("board unbind fell through: query %q, swim mode %v", m.QueryText(), m.board.GetSwimLaneMode())
	}
	if footer := stripANSI(m.renderFooter()); strings.Contains(footer, "s:swim") ||
		strings.Contains(footer, "F1-4") || !strings.Contains(footer, "F2") {
		t.Errorf("footer advertises a disabled key or hides remaining type keys: %q", footer)
	}
	legend := stripANSI(strings.Join(m.projectPicker.RenderTypeLegendColumn(m.hotkeyShadows()), "\n"))
	if strings.Contains(legend, "F1") || !strings.Contains(legend, "F2") || !strings.Contains(legend, "Epic") {
		t.Errorf("type legend should hide the disabled shortcut but retain the type: %q", legend)
	}
	m = typeKeys(m, "?")
	if help := stripANSI(m.View()); strings.Contains(help, "Group columns") || strings.Contains(help, ":bug") {
		t.Errorf("help advertises a disabled key:\n%s", help)
	}
	m = typeKeys(m, "?", "b")
	if got := pressNamedKey(m, "f1").QueryText(); got != "type:bug" {
		t.Errorf("tree F1 query = %q, want global type:bug", got)
	}
	if got := pressNamedKey(m, "f2").QueryText(); got != "type:feature" {
		t.Errorf("unaffected F2 query = %q, want type:feature", got)
	}
}

func TestScopedHotkeyDoesNotConsumeQueryText(t *testing.T) {
	entries := hotkeyYAMLTestEntries(t, `hotKeys:
  free:
    view: tree
    shortCut: b
    unbind: true
    override: true
`)
	m := typeKeys(keybindingTestModel(t, entries), "b", "/", "b")
	if m.IsBoardView() || m.QueryText() != "b" {
		t.Fatalf("board = %v, typed query = %q", m.IsBoardView(), m.QueryText())
	}
}

func TestScopedHotkeyValidation(t *testing.T) {
	for _, tc := range []struct{ name, fields, want string }{
		{"unknown view", "    view: graph\n    command: bug\n", `unknown view "graph"`},
		{"both actions", "    unbind: true\n    command: bug\n    override: true\n", "cannot combine command and unbind"},
		{"requires override", "    unbind: true\n", "set override: true"},
		{"free key", "    shortCut: F6\n    unbind: true\n    override: true\n", "can only unbind a built-in key"},
		{"reserved key", "    shortCut: j\n    unbind: true\n    override: true\n", "is reserved"},
		{"same view", "    view: tree\n    command: bug\n    override: true\n", "already bound by hotKeys.first"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := tc.fields
			if !strings.HasPrefix(fields, "    shortCut:") {
				fields = "    shortCut: F1\n" + fields
			}
			entries := hotkeyYAMLTestEntries(t, `hotKeys:
  first:
    view: tree
    shortCut: f1
    command: bug
    override: true
  invalid:
`+fields)
			_, errs := ResolveHotkeys(entries)
			if len(errs) != 1 || !strings.Contains(errs[0].Error(), "hotKeys.invalid") ||
				!strings.Contains(errs[0].Error(), tc.want) {
				t.Fatalf("errors = %v, want one naming hotKeys.invalid and containing %q", errs, tc.want)
			}
		})
	}
}

func TestHotkeyReviewFlatListHelpUsesListScope(t *testing.T) {
	m := keybindingTestModel(t, config.Hotkeys{
		{Name: "free-sort", View: config.HotkeyViewList, ShortCut: "s", Override: true, Unbind: true},
	})
	m.width, m.height = 200, 80
	for _, step := range []struct {
		keys []string
		want bool
	}{
		{[]string{"?"}, true},
		{[]string{"?", "t", "?"}, false},
		{[]string{"?", "t", "f1", "?"}, false},
	} {
		for _, key := range step.keys {
			m = pressNamedKey(m, key)
		}
		if got := strings.Contains(stripANSI(m.View()), "Sort popup"); got != step.want {
			t.Errorf("after %v: sort hint visible = %v, want %v", step.keys, got, step.want)
		}
	}
}

func TestHotkeyReviewGlobalUnbindOverDBHealth(t *testing.T) {
	m := keybindingTestModel(t, config.Hotkeys{
		{Name: "free-epics", ShortCut: "F1", Override: true, Unbind: true},
		{Name: "copy", ShortCut: "c", Override: true, Unbind: true},
		{Name: "open-issues", ShortCut: "Ctrl-T", Command: "issues status:open"},
	})
	m.pickerVisible = true
	m = typeKeys(m, "D")
	if !m.showDBHealth {
		t.Fatal("database health did not open")
	}
	m = pressNamedKey(m, "f1")
	if m.QueryText() != "" || !m.showDBHealth {
		t.Errorf("unbound F1 changed query to %q or closed the popup", m.QueryText())
	}
	m = pressNamedKey(m, "ctrl+t")
	if m.QueryText() != "status:open" || !m.showDBHealth {
		t.Errorf("global hotkey should set the query and leave the popup open, query %q", m.QueryText())
	}
	var copied string
	m.dbHealth.Error = "connection failed"
	m.clipboardWrite = func(text string) error { copied = text; return nil }
	m = pressNamedKey(m, "c")
	if copied != "connection failed" || m.showDBHealth {
		t.Errorf("popup copy should still work and close the popup, copied %q", copied)
	}
}

func TestHotkeyReviewPickerHeadersKeepTypeLegend(t *testing.T) {
	for _, mode := range []struct{ name, key string }{{"labels", "L"}, {"assignees", "A"}} {
		for _, data := range []string{"empty", "populated"} {
			t.Run(mode.name+"/"+data, func(t *testing.T) {
				m := keybindingTestModel(t, config.Hotkeys{
					{Name: "free-project", View: config.HotkeyViewTree, ShortCut: "P", Override: true, Unbind: true},
				})
				m.width, m.height = 200, 80
				m = pressNamedKey(m, mode.key)
				if data == "populated" {
					m.labelEntries = []LabelEntry{{Number: 1, Label: "test-label"}}
					m.assigneeEntries = []AssigneeEntry{{Number: 1, Assignee: "test-assignee"}}
				}
				header := strings.SplitN(stripANSI(m.View()), "\n", 3)
				if len(header) < 2 || !strings.Contains(header[1], "F1 ♦ Epic") {
					t.Errorf("header clips the Epic legend with P unbound: %q", header[:min(2, len(header))])
				}
			})
		}
	}
}
