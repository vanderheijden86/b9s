package ui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/vanderheijden86/b9s/pkg/config"
)

// PromptMode is the ':' command prompt's input lifecycle.
type PromptMode uint8

const (
	PromptIdle PromptMode = iota
	PromptEditing
)

// OpenProjectTableMsg asks the model to show the :project table.
type OpenProjectTableMsg struct{}

// CommandPrompt owns the ':' prompt text.
type CommandPrompt struct {
	mode PromptMode
	text string
}

func (p CommandPrompt) Mode() PromptMode { return p.mode }

func (p CommandPrompt) Text() string { return p.text }

// Suggestion is the canonical command the typed text is a prefix of.
func (p CommandPrompt) Suggestion() string { return commandSuggestion(p.text) }

func (p *CommandPrompt) Start() {
	p.mode = PromptEditing
	p.text = ""
}

func (p *CommandPrompt) Cancel() {
	p.mode = PromptIdle
	p.text = ""
}

func (p *CommandPrompt) Append(runes ...rune) {
	p.text += string(runes)
}

func (p *CommandPrompt) Backspace() {
	runes := []rune(p.text)
	if len(runes) > 0 {
		p.text = string(runes[:len(runes)-1])
	}
}

func (p *CommandPrompt) AcceptSuggestion() {
	if suggestion := p.Suggestion(); suggestion != "" {
		p.text = suggestion
	}
}

func (m Model) handleCommandPromptKey(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.commandPrompt.Cancel()
	case "enter":
		text := m.commandPrompt.Text()
		m.commandPrompt.Cancel()
		if strings.TrimSpace(text) == "" {
			return m, nil
		}
		command, err := ResolveCommand(text)
		if err != nil {
			m.statusMsg = err.Error()
			m.statusIsError = true
			return m, nil
		}
		return m.executeCommand(command)
	case "tab", "right":
		m.commandPrompt.AcceptSuggestion()
	case "backspace":
		// Backspace on an empty prompt closes it, as in k9s.
		if m.commandPrompt.Text() == "" {
			m.commandPrompt.Cancel()
		} else {
			m.commandPrompt.Backspace()
		}
	default:
		if runes := typedRunes(msg); len(runes) > 0 {
			m.commandPrompt.Append(runes...)
		}
	}
	return m, nil
}

// typedRunes returns the text a key press contributes to a text input.
// Bubbletea reports the space bar as KeySpace rather than KeyRunes, so a
// KeyRunes-only check silently drops every space.
func typedRunes(msg tea.KeyMsg) []rune {
	if msg.Alt {
		return nil
	}
	if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
		return msg.Runes
	}
	return nil
}

func (m Model) executeCommand(command Command) (Model, tea.Cmd) {
	switch command.Kind {
	case CommandTypeFilter, CommandClearType:
		base := m.queryState.Text()
		if command.Query != "" {
			base = command.Query
		}
		m.setQueryText(withTypeFilter(base, command.IssueType))
	case CommandProjects:
		return m, func() tea.Msg { return OpenProjectTableMsg{} }
	case CommandReleases:
		m.releaseTable = newReleaseTable(m.issues, time.Now())
	case CommandForget:
		return m.forgetRecentProject(command.Arg), nil
	case CommandMouse:
		return m.toggleMouseCapture()
	case CommandLayout:
		return m.toggleSplitLayout(), nil
	case CommandWrap:
		return m.toggleTitleWrap(), nil
	case CommandBranch:
		return m.handleShowBranch(command.Arg)
	case CommandUpdate:
		m.showSelfUpdateModal()
	case CommandPreview:
		if m.canOpenQuickView() {
			m.openQuickView()
		}
		if m.quickView == nil {
			m.statusMsg = "preview needs a selected issue in the tree, list, board or detail"
			m.statusIsError = true
		}
	}
	return m, nil
}

// MouseCaptured reports whether b9s receives mouse events for wheel scrolling.
func (m Model) MouseCaptured() bool { return !m.mouseReleased }

// toggleMouseCapture hands the mouse to the terminal, or takes it back. While
// b9s captures it, tmux with "mouse on" forwards drags to b9s instead of
// starting copy mode, so text cannot be selected.
func (m Model) toggleMouseCapture() (Model, tea.Cmd) {
	m.mouseReleased = !m.mouseReleased
	m.appConfig.UI.Mouse = m.MouseCaptured()
	cmd := tea.EnableMouseCellMotion
	m.statusIsError = false
	if m.mouseReleased {
		m.statusMsg = "Mouse released: drag to select text, :mouse to restore wheel scroll"
		cmd = tea.DisableMouse
	} else {
		m.statusMsg = "Mouse captured: wheel scrolls b9s, :mouse to select text"
	}
	if m.preferenceConfigPath != "" {
		if err := config.SaveMousePreference(m.preferenceConfigPath, m.MouseCaptured()); err != nil {
			m.statusMsg = "Saving mouse: " + err.Error()
			m.statusIsError = true
		}
	}
	return m, cmd
}

// toggleSplitLayout switches the split between the detail pane to the right
// of the list and the detail pane below it.
func (m Model) toggleSplitLayout() Model {
	m.splitStacked = !m.splitStacked
	m.recalculateSplitPaneSizes()
	m.syncTreeSize()
	if m.treeViewActive && !m.treeDetailHidden {
		m.syncTreeToDetail()
	}
	if m.splitStacked {
		m.statusMsg = "Layout stacked: detail below the list, \\ for side by side"
	} else {
		m.statusMsg = "Layout side by side: detail right of the list, \\ to stack"
	}
	m.statusIsError = false
	return m
}

// toggleTitleWrap switches tree titles between one truncated line and the
// full title wrapped under the title column.
func (m Model) toggleTitleWrap() Model {
	m.tree.ToggleWrapTitles()
	if m.tree.WrapTitles() {
		m.statusMsg = "Titles wrapped: v or :wrap for one line per issue"
	} else {
		m.statusMsg = "Titles truncated: v or :wrap to show full titles"
	}
	m.statusIsError = false
	return m
}
