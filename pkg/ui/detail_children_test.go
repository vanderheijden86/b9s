package ui

import (
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/vanderheijden86/b9s/pkg/model"
)

// detailChildrenIssues is a three-level branch d-root > d-mid > d-leaf, a
// second child of d-root that is closed, and an unrelated task.
func detailChildrenIssues() []model.Issue {
	return []model.Issue{
		{ID: "d-root", Title: "Root epic", Status: model.StatusOpen, IssueType: model.TypeEpic},
		childOf("d-mid", "Middle feature", "d-root", model.TypeFeature, model.StatusOpen),
		childOf("d-closed", "Closed feature", "d-root", model.TypeFeature, model.StatusClosed),
		childOf("d-leaf", "Leaf task", "d-mid", model.TypeTask, model.StatusOpen),
		{ID: "d-other", Title: "Other task", Status: model.StatusOpen, IssueType: model.TypeTask},
	}
}

// detailChildrenModel opens the detail of id in the tree view.
func detailChildrenModel(t *testing.T, issues []model.Issue, id string) Model {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := NewModel(issues, "")
	m = pressKeys(m, runeKey("a"))
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = next.(Model)
	if _, ok := m.tree.ExpandPathTo(id); !ok || !m.tree.SelectByID(id) {
		t.Fatalf("tree cannot select %q", id)
	}
	m.syncTreeToDetail()
	m.focused = focusDetail
	m.updateViewportContent()
	return m
}

// detailChildNumber returns the number the detail gives child under parent.
func detailChildNumber(t *testing.T, m Model, parent, child string) int {
	t.Helper()
	for i, id := range detailChildIDs(*m.issueMap[parent], m.issueMap) {
		if id == child {
			return i + 1
		}
	}
	t.Fatalf("%q is not a numbered child of %q", child, parent)
	return 0
}

func TestDetailDigitAboveChildCountReportsNoChild(t *testing.T) {
	m := detailChildrenModel(t, detailChildrenIssues(), "d-root")
	if n := len(detailChildIDs(*m.issueMap["d-root"], m.issueMap)); n != 2 {
		t.Fatalf("fixture: d-root has %d numbered children, want 2", n)
	}

	m = pressKeys(m, runeKey("3"))

	if m.statusMsg != "No child 3" {
		t.Errorf("status = %q, want %q", m.statusMsg, "No child 3")
	}
	if m.statusIsError {
		t.Error("a missing child must not be reported as an error")
	}
	if got := m.TreeSelectedID(); got != "d-root" {
		t.Errorf("selection moved to %q, want d-root", got)
	}
	if issue := m.detailIssue(); issue == nil || issue.ID != "d-root" {
		t.Errorf("detail moved off d-root: %v", issue)
	}
	if len(m.detailBack) != 0 {
		t.Errorf("detailBack = %v, want empty", m.detailBack)
	}
}

func TestDetailDigitOnQueryHiddenChildReportsFilter(t *testing.T) {
	m := detailChildrenModel(t, detailChildrenIssues(), "d-root")
	n := detailChildNumber(t, m, "d-root", "d-closed")
	// The tree keeps d-root as the context of the d-mid hit, without d-closed.
	m.setQueryText("middle")
	m.tree.ExpandPathTo("d-closed")
	if m.tree.SelectByID("d-closed") {
		t.Fatal("fixture: the query must hide d-closed from the tree")
	}
	if !m.tree.SelectByID("d-root") {
		t.Fatal("fixture: the query must keep d-root in the tree")
	}
	m.syncTreeToDetail()
	m.focused = focusDetail
	m.detailBack = []string{"d-other"}

	m = pressKeys(m, runeKey(string(rune('0'+n))))

	want := "Child " + string(rune('0'+n)) + " is hidden by the filter"
	if m.statusMsg != want {
		t.Errorf("status = %q, want %q", m.statusMsg, want)
	}
	if m.statusIsError {
		t.Error("a filtered child must not be reported as an error")
	}
	if !reflect.DeepEqual(m.detailBack, []string{"d-other"}) {
		t.Errorf("detailBack = %v, want it unchanged at [d-other]", m.detailBack)
	}
	if got := m.TreeSelectedID(); got != "d-root" {
		t.Errorf("selection moved to %q, want d-root", got)
	}
}

func TestDetailBackspaceSkipsIssueDroppedByReload(t *testing.T) {
	m := detailChildrenModel(t, detailChildrenIssues(), "d-root")
	m = pressKeys(m, runeKey(string(rune('0'+detailChildNumber(t, m, "d-root", "d-mid")))))
	m = pressKeys(m, runeKey("1"))
	if got := m.TreeSelectedID(); got != "d-leaf" {
		t.Fatalf("fixture: expected d-leaf after two digits, got %q", got)
	}
	if !reflect.DeepEqual(m.detailBack, []string{"d-root", "d-mid"}) {
		t.Fatalf("fixture: detailBack = %v, want [d-root d-mid]", m.detailBack)
	}

	var reloaded []model.Issue
	for _, is := range detailChildrenIssues() {
		switch is.ID {
		case "d-mid":
			continue
		case "d-leaf":
			is = childOf("d-leaf", "Leaf task", "d-root", model.TypeTask, model.StatusOpen)
		}
		reloaded = append(reloaded, is)
	}
	m, _ = m.applyReload(reloaded, nil, nil, time.Now(), 0, nil)
	if _, ok := m.issueMap["d-mid"]; ok {
		t.Fatal("fixture: the reload must drop d-mid")
	}
	if m.focused != focusDetail {
		t.Fatalf("fixture: reload left focus %v, want detail", m.focused)
	}

	m = pressKeys(m, tea.KeyMsg{Type: tea.KeyBackspace})

	if got := m.TreeSelectedID(); got != "d-root" {
		t.Errorf("Backspace selected %q, want d-root past the dropped d-mid", got)
	}
	if issue := m.detailIssue(); issue == nil || issue.ID != "d-root" {
		t.Errorf("detail shows %v, want d-root", issue)
	}
	if len(m.detailBack) != 0 {
		t.Errorf("detailBack = %v, want empty", m.detailBack)
	}
}

// A query keeps a matching epic's children on the board, while the list holds
// only the matches. The detail can show such a child until the list moves.
func TestDetailBoardPinHoldsUntilListCursorMoves(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	issues := []model.Issue{
		{ID: "k-epic", Title: "Kiwi plan", Status: model.StatusOpen, IssueType: model.TypeEpic},
		childOf("k-child", "Prepare the orchard", "k-epic", model.TypeTask, model.StatusOpen),
		{ID: "k-solo", Title: "Kiwi notes", Status: model.StatusOpen, IssueType: model.TypeTask},
	}
	m := newBranchSearchModel(issues)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
	m = pressBoard(t, next.(Model), runeKey("b"))
	m.setQueryText("kiwi")
	assertBoardIDs(t, m, "k-epic", "k-child", "k-solo")
	var listIDs []string
	for _, it := range m.list.Items() {
		listIDs = append(listIDs, it.(IssueItem).Issue.ID)
	}
	if len(listIDs) != 2 || strings.Contains(strings.Join(listIDs, ","), "k-child") {
		t.Fatalf("fixture: list = %v, want the two matches without k-child", listIDs)
	}

	if !m.board.SelectIssueByID("k-child") {
		t.Fatal("fixture: board cannot select k-child")
	}
	m.syncBoardToDetail()
	anchor := m.listSelectedID()

	if issue := m.detailIssue(); issue == nil || issue.ID != "k-child" {
		t.Fatalf("detail shows %v, want the pinned k-child", issue)
	}
	m.updateViewportContent()
	if issue := m.detailIssue(); issue == nil || issue.ID != "k-child" {
		t.Fatalf("pin lost without a list move, detail shows %v", issue)
	}

	other := 0
	for i, id := range listIDs {
		if id != anchor {
			other = i
		}
	}
	m.list.Select(other)

	if issue := m.detailIssue(); issue == nil || issue.ID != listIDs[other] {
		t.Fatalf("after the list moved to %q the detail shows %v", listIDs[other], issue)
	}
}
