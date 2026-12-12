package ui

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vanderheijden86/b9s/pkg/config"
)

func TestHelpOverlayListsCommandPrompt(t *testing.T) {
	updated, _ := NewModel(nil, "").Update(tea.WindowSizeMsg{Width: 180, Height: 60})
	m := updated.(Model)

	help := stripANSI(m.renderHelpOverlay())

	if !strings.Contains(help, "Command prompt") {
		t.Errorf("help overlay does not list the ':' command prompt:\n%s", help)
	}
}

func TestHelpOverlayListsEveryCommand(t *testing.T) {
	m := openHelpOverlay(t)
	words := strings.Fields(stripANSI(m.View()))

	for _, name := range commandNames {
		if !slices.Contains(words, ":"+name) {
			t.Errorf("help overlay is missing :%s; add its command help row in model.go", name)
		}
	}
}

func TestHelpOverlayKeepsGraphShortcutVisibleWithHotkeys(t *testing.T) {
	for _, height := range []int{24, 40} {
		t.Run("100x"+strconv.Itoa(height), func(t *testing.T) {
			m := keybindingTestModel(t, config.Hotkeys{{
				Name: "epics", ShortCut: "Ctrl-T", Command: "epic", Description: "Open epics",
			}})
			updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: height})
			m = sendKeys(updated.(Model), tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")})
			help := strings.Join(strings.Fields(stripANSI(m.View())), " ")
			if !strings.Contains(help, "Ctrl-T Open epics") {
				t.Fatal("custom hotkey is missing from the first help screen")
			}
			if !strings.Contains(help, "g Return to tree") {
				t.Error("graph shortcut is missing from the first help screen")
			}
		})
	}
}

func TestHelpOverlaySearchFindsForgetCommand(t *testing.T) {
	m := openHelpOverlay(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	m = sendKeys(updated.(Model), tea.KeyMsg{Type: tea.KeyCtrlS})
	m = typeText(m, ":forget")

	help := strings.Join(strings.Fields(stripANSI(m.View())), " ")
	if !strings.Contains(help, ":forget N Forget recent project N") {
		t.Errorf("help search is missing the forget command row: %s", help)
	}
}
