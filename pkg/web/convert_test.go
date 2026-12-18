package web

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/vanderheijden86/b9s/pkg/model"
)

func TestConvertIssueExtraDetailFields(t *testing.T) {
	var src model.Issue
	if err := json.Unmarshal([]byte(`{"id":"bd-39","close_reason":"Finished after review","metadata":{"branch":"feature/planning","nested":{"count":9007199254740993}}}`), &src); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(convertIssue(&src, nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Finished after review", "feature/planning", "9007199254740993"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("web detail lost %q: %s", want, raw)
		}
	}
}

// The board's epic cell reads the summary and due date from a snapshot,
// which drops every long text field.
func TestLeanIssuesKeepEpicSummaryAndDue(t *testing.T) {
	due := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	got := leanIssues([]model.Issue{
		{ID: "x-1", Title: "Checkout", IssueType: model.TypeEpic, Status: model.StatusOpen,
			Description: "# Goal\nShip a faster checkout. Then more.", DueDate: &due,
			CloseReason: "Finished", Metadata: json.RawMessage(`{"branch":"main"}`)},
		{ID: "x-2", Title: "Task", IssueType: model.TypeTask, Status: model.StatusOpen,
			Description: "Not an epic. Stays out."},
	})
	if got[0].Summary != "Ship a faster checkout." {
		t.Errorf("epic summary = %q", got[0].Summary)
	}
	if got[0].Due != "2026-01-02T00:00:00Z" {
		t.Errorf("epic due = %q", got[0].Due)
	}
	if got[0].Description != "" {
		t.Errorf("snapshot kept the description %q", got[0].Description)
	}
	if got[0].CloseReason != "" || got[0].Metadata != "" {
		t.Fatal("snapshot kept extra detail text")
	}
	if got[1].Summary != "" || got[1].Due != "" {
		t.Errorf("task got summary %q due %q", got[1].Summary, got[1].Due)
	}
}

// releaseFixture covers each derived state, epic and issue progress, an epic
// held by two open releases and one held by a released milestone.
func releaseFixture(now time.Time) []model.Issue {
	past, later, latest := now.Add(-48*time.Hour), now.Add(48*time.Hour), now.Add(96*time.Hour)
	blocks := func(from string, to ...string) []*model.Dependency {
		var deps []*model.Dependency
		for _, id := range to {
			deps = append(deps, &model.Dependency{IssueID: from, DependsOnID: id, Type: model.DepBlocks})
		}
		return deps
	}
	child := func(id, parent string, status model.Status) model.Issue {
		return model.Issue{ID: id, Title: id, IssueType: model.TypeTask, Status: status,
			Dependencies: []*model.Dependency{{IssueID: id, DependsOnID: parent, Type: model.DepParentChild}}}
	}
	return []model.Issue{
		{ID: "m-planned-late", Title: "[m] v0.3", IssueType: model.TypeMilestone, Status: model.StatusOpen, DueDate: &latest, Dependencies: blocks("m-planned-late", "e-open")},
		{ID: "m-released", Title: "v0.1", IssueType: model.TypeMilestone, Status: model.StatusClosed, Dependencies: blocks("m-released", "e-done")},
		{ID: "m-undated", Title: "Someday", IssueType: model.TypeMilestone, Status: model.StatusOpen, Dependencies: blocks("m-undated", "e-later")},
		{ID: "m-ready", Title: "v0.2", IssueType: model.TypeMilestone, Status: model.StatusOpen, DueDate: &later, Dependencies: blocks("m-ready", "e-done")},
		{ID: "m-overdue", Title: "v0.0", IssueType: model.TypeMilestone, Status: model.StatusOpen, DueDate: &past, Dependencies: blocks("m-overdue", "e-open", "e-shipped")},
		{ID: "e-open", Title: "Open epic", IssueType: model.TypeEpic, Status: model.StatusInProgress},
		{ID: "e-shipped", Title: "Shipped epic", IssueType: model.TypeEpic, Status: model.StatusClosed},
		{ID: "e-done", Title: "Done epic", IssueType: model.TypeEpic, Status: model.StatusClosed},
		{ID: "e-later", Title: "Later epic", IssueType: model.TypeEpic, Status: model.StatusOpen},
		child("c-1", "e-open", model.StatusClosed),
		child("c-2", "e-open", model.StatusOpen),
		child("c-2.1", "c-2", model.StatusClosed),
		child("c-3", "e-shipped", model.StatusClosed),
	}
}

func TestReleasesCarryStateAndProgress(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	got := map[string]Release{}
	for _, r := range releasesOf(releaseFixture(now), now) {
		got[r.ID] = r
	}
	overdue := got["m-overdue"]
	if overdue.State != "overdue" || overdue.Due != "2026-12-16T12:00:00Z" {
		t.Errorf("m-overdue state %q due %q", overdue.State, overdue.Due)
	}
	if strings.Join(overdue.Epics, ",") != "e-open,e-shipped" || overdue.EpicsClosed != 1 {
		t.Errorf("m-overdue epics %v closed %d, want e-open,e-shipped and 1", overdue.Epics, overdue.EpicsClosed)
	}
	// e-open holds c-1, c-2 and c-2.1; e-shipped holds c-3.
	if overdue.IssuesTotal != 4 || overdue.IssuesClosed != 3 {
		t.Errorf("m-overdue issues %d/%d, want 3/4", overdue.IssuesClosed, overdue.IssuesTotal)
	}
	if strings.Join(overdue.Shared, ",") != "e-open" {
		t.Errorf("m-overdue shared %v, want e-open: m-planned-late also holds it", overdue.Shared)
	}
	if r := got["m-ready"]; r.State != "ready_to_ship" || r.EpicsClosed != 1 || len(r.Shared) != 0 {
		t.Errorf("m-ready %+v: a released milestone does not share its epics", r)
	}
	if r := got["m-released"]; r.State != "released" || len(r.Shared) != 0 {
		t.Errorf("m-released %+v", r)
	}
	if r := got["m-planned-late"]; r.State != "planned" || r.Title != "[m] v0.3" {
		t.Errorf("m-planned-late %+v", r)
	}
	if r := got["m-undated"]; r.State != "planned" || r.IssuesTotal != 0 || r.Shared == nil || r.Due != "" {
		t.Errorf("m-undated %+v: lists must not be null", r)
	}
}

// Releases that need attention come first: overdue, then ready to ship, then
// planned by due date with undated ones last, then released.
func TestReleasesOrderByStateThenDue(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	var ids []string
	for _, r := range releasesOf(releaseFixture(now), now) {
		ids = append(ids, r.ID)
	}
	want := "m-overdue,m-ready,m-planned-late,m-undated,m-released"
	if strings.Join(ids, ",") != want {
		t.Errorf("order %v, want %s", ids, want)
	}
}
