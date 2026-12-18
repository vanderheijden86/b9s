package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vanderheijden86/b9s/pkg/model"
)

func TestReleasesCommand(t *testing.T) {
	early := time.Date(2001, 1, 1, 12, 0, 0, 0, time.Local)
	late := early.AddDate(0, 0, 1)
	issues := []model.Issue{
		{ID: "r1", Title: "v1", IssueType: model.TypeMilestone, Status: model.StatusClosed, DueDate: &early, Dependencies: []*model.Dependency{{IssueID: "r1", DependsOnID: "old", Type: model.DepBlocks}}},
		{ID: "r4", Title: "v4", IssueType: model.TypeMilestone, Status: model.StatusOpen},
		{ID: "r3", Title: "v3", IssueType: model.TypeMilestone, Status: model.StatusOpen, DueDate: &late},
		{ID: "r2", Title: "v2", IssueType: model.TypeMilestone, Status: model.StatusOpen, DueDate: &early, Dependencies: []*model.Dependency{{IssueID: "r2", DependsOnID: "a", Type: model.DepBlocks}, {IssueID: "r2", DependsOnID: "b", Type: model.DepBlocks}}},
		{ID: "a", IssueType: model.TypeEpic, Status: model.StatusOpen},
		{ID: "b", IssueType: model.TypeEpic, Status: model.StatusClosed},
		{ID: "old", IssueType: model.TypeEpic, Status: model.StatusClosed},
		{ID: "free", IssueType: model.TypeEpic, Status: model.StatusOpen},
		{ID: "task", IssueType: model.TypeTask, Status: model.StatusOpen},
	}
	updated, _ := NewModel(issues, "").Update(tea.WindowSizeMsg{Width: 90, Height: 20})
	m := submitCommand(t, updated.(Model), "task")
	m = submitCommand(t, m, "releases")
	frame := strings.Join(strings.Fields(stripANSI(m.View())), " ")
	for _, want := range []string{"Version Due date Epics Progress State", "v2 2001-01-01 2 50% overdue", "v3 2001-01-02 0 0% ready_to_ship", "v4 - 0 0% ready_to_ship", "v1 2001-01-01 1 100% released", "Unscheduled - 2 50% -"} {
		_, rest, ok := strings.Cut(frame, want)
		if !ok {
			t.Fatalf("missing or out of order %q in %s", want, frame)
		}
		frame = rest
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.queryState.Text() != "type:task" || strings.Contains(m.View(), "Unscheduled") {
		t.Fatal("Esc must return to the filtered view")
	}
}

func TestReleasesSharedEpic(t *testing.T) {
	issues := []model.Issue{{ID: "e", IssueType: model.TypeEpic, Status: model.StatusOpen}}
	for _, id := range []string{"v1", "v2"} {
		issues = append(issues, model.Issue{ID: id, Title: id, IssueType: model.TypeMilestone, Status: model.StatusOpen, Dependencies: []*model.Dependency{{IssueID: id, DependsOnID: "e", Type: model.DepBlocks}}})
	}
	updated, _ := NewModel(issues, "").Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	m := submitCommand(t, updated.(Model), "releases")
	frame := strings.Join(strings.Fields(stripANSI(m.View())), " ")
	for _, want := range []string{"Epic in multiple open releases", "v1 - 1 0% planned", "v2 - 1 0% planned", "Unscheduled - 0 0% -"} {
		if !strings.Contains(frame, want) {
			t.Errorf("missing %q in %s", want, frame)
		}
	}
}

func TestReleasesScroll(t *testing.T) {
	issues := []model.Issue{{ID: "a", Title: strings.Repeat("界", 50), IssueType: model.TypeMilestone, Status: model.StatusOpen}}
	updated, _ := NewModel(issues, "").Update(tea.WindowSizeMsg{Width: 60, Height: 4})
	m := submitCommand(t, updated.(Model), "releases")
	if frame := stripANSI(m.View()); !strings.Contains(frame, "ready_to_ship") || strings.Contains(frame, "Unscheduled") {
		t.Fatalf("first page:\n%s", frame)
	}
	m = pressKeys(m, runeKey("j"))
	if !strings.Contains(m.View(), "Unscheduled") {
		t.Fatalf("second page:\n%s", m.View())
	}
	m = pressKeys(m, runeKey("k"))
	if !strings.Contains(m.View(), "ready_to_ship") {
		t.Fatal("k did not scroll back")
	}
}
