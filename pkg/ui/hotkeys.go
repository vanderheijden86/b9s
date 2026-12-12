package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/vanderheijden86/b9s/pkg/config"
)

// reservedKeys never accept a user binding, even with override: true. They
// leave the program (ctrl+c), back out of a state (esc), carry the text-entry
// and navigation contract every view relies on, or stand for an index (digits).
var reservedKeys = []string{
	"ctrl+c", "esc", "enter", "tab", "shift+tab", "backspace", "space",
	"up", "down", "left", "right", "pgup", "pgdown", "home", "end",
	"alt+up", "alt+down",
	"j", "k", "h", "l", "G",
	"/", ":", "?", "`",
	"0", "1", "2", "3", "4", "5", "6", "7", "8", "9",
}

// builtinKeys are the other keys some view handles. A user binding on one needs
// override: true. A test scans the UI source so a newly handled key cannot be
// left off this list.
var builtinKeys = []string{
	"a", "A", "b", "B", "c", "C", "d", "D", "e", "E", "f", "F", "g", "H", "i", "I",
	"J", "K", "L", "m", "M", "n", "N", "o", "O", "p", "P", "q", "r", "R", "s", "S",
	"t", "T", "u", "U", "v", "V", "w", "W", "x", "X", "y", "Y", "z", "Z",
	"[", "]", "{", "}", "\\", "<", ">", "|", "$", "&", "delete",
	"ctrl+a", "ctrl+b", "ctrl+d", "ctrl+e", "ctrl+f", "ctrl+n", "ctrl+p", "ctrl+r",
	"ctrl+s", "ctrl+u", "ctrl+w", "ctrl+\\", "ctrl+@", "f1", "f2", "f3", "f4", "f5",
	"alt+b",
}

func isKnownKey(key string) bool {
	return slices.Contains(reservedKeys, key) || slices.Contains(builtinKeys, key)
}

// shiftedDigits are the characters a US keyboard sends for Shift-0 to
// Shift-9. A terminal reports the character, never the shift, so k9s's
// Shift-0 has to name the character to be pressable.
const shiftedDigits = ")!@#$%^&*("

// keyForShortCut turns a k9s shortCut into the key name tea.KeyMsg.String
// reports: F1 to F12, Ctrl-<letter>, Alt-<character>, Shift-<letter or digit>
// or one character. Modifier names ignore case, as in k9s.
func keyForShortCut(shortCut string) (string, error) {
	invalid := fmt.Errorf("%q is not a valid shortCut: use F1 to F12, Ctrl-<letter>, Alt-<character>, Shift-<letter or digit> or one character", shortCut)
	if runes := []rune(shortCut); len(runes) == 1 {
		if shortCut == " " {
			return "", invalid
		}
		return shortCut, nil
	}
	lower := strings.ToLower(shortCut)
	if n, err := strconv.Atoi(strings.TrimPrefix(lower, "f")); err == nil && strings.HasPrefix(lower, "f") && n >= 1 && n <= len(functionKeyTypes) {
		return "f" + strconv.Itoa(n), nil
	}
	modifier, rest, ok := strings.Cut(shortCut, "-")
	if !ok || len([]rune(rest)) != 1 {
		return "", invalid
	}
	r := []rune(rest)[0]
	switch strings.ToLower(modifier) {
	case "ctrl":
		if unicode.IsLetter(r) && r < unicode.MaxASCII {
			return "ctrl+" + string(unicode.ToLower(r)), nil
		}
	case "alt":
		if r != ' ' {
			return "alt+" + rest, nil
		}
	case "shift":
		switch {
		case r >= '0' && r <= '9':
			return string(shiftedDigits[r-'0']), nil
		case unicode.IsLetter(r):
			return string(unicode.ToUpper(r)), nil
		}
	}
	return "", invalid
}

// keyMsgFor builds the key message that stringifies to key. It covers the
// forms the action table uses: one character, or ctrl+<letter>.
var functionKeyTypes = []tea.KeyType{
	tea.KeyF1, tea.KeyF2, tea.KeyF3, tea.KeyF4, tea.KeyF5, tea.KeyF6,
	tea.KeyF7, tea.KeyF8, tea.KeyF9, tea.KeyF10, tea.KeyF11, tea.KeyF12,
}

func keyMsgFor(key string) (tea.KeyMsg, bool) {
	if strings.HasPrefix(key, "ctrl+") && len(key) == len("ctrl+")+1 {
		letter := key[len("ctrl+")]
		if letter >= 'a' && letter <= 'z' {
			return tea.KeyMsg{Type: tea.KeyType(1 + letter - 'a')}, true
		}
		return tea.KeyMsg{}, false
	}
	if n, err := strconv.Atoi(strings.TrimPrefix(key, "f")); err == nil && strings.HasPrefix(key, "f") && n >= 1 && n <= len(functionKeyTypes) {
		return tea.KeyMsg{Type: functionKeyTypes[n-1]}, true
	}
	if runes := []rune(key); len(runes) == 1 {
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: runes}, true
	}
	return tea.KeyMsg{}, false
}

// Hotkey is a validated entry of hotkeys.yaml.
type Hotkey struct {
	Name        string
	Key         string // as tea.KeyMsg.String reports it
	ShortCut    string // as the user wrote it
	Description string
	CommandText string
	view        config.HotkeyView
	unbind      bool
	command     Command
}

// Label is the text the footer shows for the hotkey.
func (h Hotkey) Label() string {
	if h.Description != "" {
		return h.Description
	}
	return h.CommandText
}

// Hotkeys holds the validated hotkeys in file order.
type Hotkeys struct {
	keys []Hotkey
}

// Lookup prefers the view's entry, then falls back to the global entry.
// key uses the spelling reported by tea.KeyMsg.String.
func (h Hotkeys) Lookup(key string, view config.HotkeyView) (Hotkey, bool) {
	var global Hotkey
	var found bool
	for _, k := range h.keys {
		if k.Key != key {
			continue
		}
		if k.view == view {
			return k, true
		}
		if k.view == "" {
			global, found = k, true
		}
	}
	return global, found
}

func (h Hotkeys) commands(view config.HotkeyView) []Hotkey {
	var commands []Hotkey
	for _, k := range h.keys {
		if k.unbind || (k.view != "" && k.view != view) {
			continue
		}
		if effective, _ := h.Lookup(k.Key, view); effective.view == k.view {
			commands = append(commands, k)
		}
	}
	return commands
}

// All returns the validated hotkeys in file order.
func (h Hotkeys) All() []Hotkey {
	return slices.Clone(h.keys)
}

// ResolveHotkeys validates the entries of hotkeys.yaml. An entry that breaks a
// rule is dropped and reported, so a typo never leaves a key doing something
// other than the user wrote: the caller shows every error and stops.
func ResolveHotkeys(in config.Hotkeys) (Hotkeys, []error) {
	var out Hotkeys
	var errs []error
	type slot struct {
		view config.HotkeyView
		key  string
	}
	owner := map[slot]string{}
	for _, entry := range in {
		fail := func(format string, args ...any) {
			errs = append(errs, fmt.Errorf("hotKeys.%s (shortCut %q): %s", entry.Name, entry.ShortCut, fmt.Sprintf(format, args...)))
		}
		switch entry.View {
		case "", config.HotkeyViewList, config.HotkeyViewTree, config.HotkeyViewBoard:
		default:
			fail("unknown view %q: want list, tree or board", entry.View)
			continue
		}
		if entry.ShortCut == "" {
			fail("needs a shortCut")
			continue
		}
		key, err := keyForShortCut(entry.ShortCut)
		if err != nil {
			fail("%v", err)
			continue
		}
		if slices.Contains(reservedKeys, key) {
			fail("%s is reserved and cannot be rebound", key)
			continue
		}
		builtIn := slices.Contains(builtinKeys, key)
		var command Command
		if entry.Unbind {
			if strings.TrimSpace(entry.Command) != "" {
				fail("cannot combine command and unbind: true")
				continue
			}
			if !builtIn {
				fail("can only unbind a built-in key")
				continue
			}
		} else {
			if strings.TrimSpace(entry.Command) == "" {
				fail("needs a command or unbind: true")
				continue
			}
			command, err = ResolveCommand(entry.Command)
			if err != nil {
				fail("%v", err)
				continue
			}
		}
		if builtIn && !entry.Override {
			fail("%s is a built-in key: set override: true to replace it, or pick a free key such as Ctrl-<letter>", key)
			continue
		}
		binding := slot{entry.View, key}
		if first, taken := owner[binding]; taken {
			fail("%s is already bound by hotKeys.%s", key, first)
			continue
		}
		owner[binding] = entry.Name
		out.keys = append(out.keys, Hotkey{
			Name: entry.Name, Key: key, ShortCut: entry.ShortCut, Description: entry.Description,
			CommandText: strings.Join(strings.Fields(entry.Command), " "), command: command,
			view: entry.View, unbind: entry.Unbind,
		})
	}
	return out, errs
}

// hotkeyView follows keyboard focus and the effective layout of the tree pane.
func (m *Model) hotkeyView(focused focus) config.HotkeyView {
	switch focused {
	case focusList:
		return config.HotkeyViewList
	case focusTree:
		if m.tree.IsListView() {
			return config.HotkeyViewList
		}
		return config.HotkeyViewTree
	case focusBoard:
		return config.HotkeyViewBoard
	default:
		return ""
	}
}

func (m *Model) hotkeyFor(msg tea.KeyMsg) (Hotkey, bool) {
	if len(m.hotkeys.keys) == 0 || m.showHelp || m.showTutorial ||
		m.focused == focusLabelPicker || m.tree.IsSortPopupOpen() || m.tree.IsColumnPopupOpen() ||
		m.list.FilterState() == list.Filtering {
		return Hotkey{}, false
	}
	if m.showDBHealth {
		// Global hotkeys can reach the actions behind database health, but
		// unbinding a view action must leave the popup's own controls active.
		key := msg.String()
		h, ok := m.hotkeys.Lookup(key, "")
		switch key {
		case "D", "c", "C":
			return h, ok && !h.unbind
		default:
			return h, ok
		}
	}
	return m.hotkeys.Lookup(msg.String(), m.hotkeyView(m.focused))
}

func (h Hotkeys) shadows(view config.HotkeyView) func(string) bool {
	return func(key string) bool {
		_, found := h.Lookup(key, view)
		return found
	}
}

func (m *Model) hotkeyShadows() func(string) bool {
	return m.hotkeys.shadows(m.hotkeyView(m.focused))
}

// hotkeyHelpRows lists the effective commands for the view that opened help.
func (m *Model) hotkeyHelpRows() []struct{ key, desc string } {
	commands := m.hotkeys.commands(m.hotkeyView(m.focusBeforeHelp))
	rows := make([]struct{ key, desc string }, 0, len(commands))
	for _, h := range commands {
		desc := ":" + h.CommandText
		if h.Description != "" {
			desc = h.Description + " (" + desc + ")"
		}
		rows = append(rows, struct{ key, desc string }{h.ShortCut, desc})
	}
	return rows
}

var queryFields = []QueryField{
	QueryFieldID, QueryFieldTitle, QueryFieldStatus, QueryFieldPriority,
	QueryFieldType, QueryFieldLabel, QueryFieldAssignee, QueryFieldProject,
	QueryFieldBranch,
}

func queryFieldNames() []string {
	names := make([]string, len(queryFields))
	for i, f := range queryFields {
		names[i] = string(f)
	}
	return names
}

// unknownQueryField returns the first field:value token whose field is not a
// query field. ParseIssueQuery accepts any field name and then matches nothing,
// which would leave a shortcut that silently empties the view.
func unknownQueryField(query string) (string, bool) {
	for _, predicate := range ParseIssueQuery(query).predicates {
		if predicate.field != QueryFieldText && !slices.Contains(queryFields, predicate.field) {
			return string(predicate.field), true
		}
	}
	return "", false
}

// footerKeyLabel shortens a key name for the footer: ctrl+e becomes ^e.
func footerKeyLabel(key string) string {
	return strings.Replace(key, "ctrl+", "^", 1)
}

// visibleShortcut keeps the available alternatives in a compact key hint.
func visibleShortcut(label string, shadowed func(string) bool) string {
	switch label {
	case "F1-4":
		var keys []string
		for _, tk := range typeFunctionKeys {
			if !shadowed(tk.key) {
				keys = append(keys, strings.ToUpper(tk.key))
			}
		}
		if len(keys) == len(typeFunctionKeys) {
			return label
		}
		return strings.Join(keys, "/")
	case "[]":
		var keys string
		for _, key := range []string{"[", "]"} {
			if !shadowed(key) {
				keys += key
			}
		}
		return keys
	case "/":
		return label
	}

	keys := slices.DeleteFunc(strings.Split(label, "/"), func(key string) bool {
		switch key {
		case "gg":
			key = "g"
		case "del":
			key = "delete"
		}
		if strings.HasPrefix(key, "^") {
			key = "ctrl+" + strings.ToLower(key[1:])
		}
		return shadowed(key)
	})
	return strings.Join(keys, "/")
}
