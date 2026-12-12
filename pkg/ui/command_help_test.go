package ui

import (
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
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
