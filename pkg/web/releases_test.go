package web

import (
	"reflect"
	"testing"
	"time"

	"github.com/vanderheijden86/b9s/pkg/model"
)

func releaseFixture() ([]model.Issue, time.Time) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	past := now.AddDate(0, 0, -3)
	soon := now.AddDate(0, 0, 10)
	later := now.AddDate(0, 1, 0)
	closedAt := now.AddDate(0, 0, -20)
	blocks := func(from, to string) *model.Dependency {
		return &model.Dependency{IssueID: from, DependsOnID: to, Type: model.DepBlocks}
	}
	child := func(from, parent string) *model.Dependency {
		return &model.Dependency{IssueID: from, DependsOnID: parent, Type: model.DepParentChild}
	}
	issues := []model.Issue{
		{ID: "x-r3", Title: "[r3] v3.0", IssueType: model.TypeMilestone, Status: model.StatusOpen, DueDate: &later,
			Dependencies: []*model.Dependency{blocks("x-r3", "x-e2")}},
		{ID: "x-r1", Title: "[r1] v1.0", IssueType: model.TypeMilestone, Status: model.StatusClosed, ClosedAt: &closedAt,
			Dependencies: []*model.Dependency{blocks("x-r1", "x-e3")}},
		{ID: "x-r2", Title: "[r2] v2.0", IssueType: model.TypeMilestone, Status: model.StatusOpen, DueDate: &soon,
			Dependencies: []*model.Dependency{blocks("x-r2", "x-e1"), blocks("x-r2", "x-e2"), blocks("x-r2", "x-t9")}},
		{ID: "x-r4", Title: "v4.0", IssueType: model.TypeMilestone, Status: model.StatusOpen, DueDate: &past,
			Dependencies: []*model.Dependency{blocks("x-r4", "x-e4")}},
		{ID: "x-r5", Title: "v5.0", IssueType: model.TypeMilestone, Status: model.StatusOpen},
		{ID: "x-e1", Title: "[e1] Checkout", IssueType: model.TypeEpic, Status: model.StatusOpen},
		{ID: "x-e2", Title: "Search", IssueType: model.TypeEpic, Status: model.StatusClosed},
		{ID: "x-e3", Title: "Login", IssueType: model.TypeEpic, Status: model.StatusClosed},
		{ID: "x-e4", Title: "Billing", IssueType: model.TypeEpic, Status: model.StatusInProgress},
		{ID: "x-f1", Title: "Cart", IssueType: model.TypeFeature, Status: model.StatusOpen,
			Dependencies: []*model.Dependency{child("x-f1", "x-e1")}},
		{ID: "x-t1", Title: "Total", IssueType: model.TypeTask, Status: model.StatusClosed,
			Dependencies: []*model.Dependency{child("x-t1", "x-f1")}},
		{ID: "x-t2", Title: "Tax", IssueType: model.TypeTask, Status: model.StatusOpen,
			Dependencies: []*model.Dependency{child("x-t2", "x-f1")}},
		{ID: "x-t3", Title: "Index", IssueType: model.TypeTask, Status: model.StatusClosed,
			Dependencies: []*model.Dependency{child("x-t3", "x-e2")}},
		{ID: "x-t9", Title: "Not an epic", IssueType: model.TypeTask, Status: model.StatusOpen},
	}
	return issues, now
}

// The release page lists open releases by due date, undated last, and then
// the released ones, so the next release to ship is on top.
func TestConvertReleasesOrderAndState(t *testing.T) {
	issues, now := releaseFixture()
	got := convertReleases(issues, now)
	var ids, states []string
	for _, r := range got {
		ids = append(ids, r.ID)
		states = append(states, r.State)
	}
	if want := []string{"x-r4", "x-r2", "x-r3", "x-r5", "x-r1"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("order = %v, want %v", ids, want)
	}
	if want := []string{"overdue", "planned", "ready_to_ship", "ready_to_ship", "released"}; !reflect.DeepEqual(states, want) {
		t.Fatalf("states = %v, want %v", states, want)
	}
	if got[1].Title != "[r2] v2.0" || got[1].Due != "2026-12-29T12:00:00Z" {
		t.Errorf("r2 title/due = %q %q", got[1].Title, got[1].Due)
	}
	if got[4].ClosedAt == "" {
		t.Error("released milestone lost its closed date")
	}
}

// Progress counts the epics a release holds and every issue below them, the
// same descendants the board's epic cell counts.
func TestConvertReleasesProgress(t *testing.T) {
	issues, now := releaseFixture()
	r2 := convertReleases(issues, now)[1]
	if r2.EpicsDone != 1 || r2.EpicsTotal != 2 {
		t.Errorf("epics = %d/%d, want 1/2", r2.EpicsDone, r2.EpicsTotal)
	}
	if r2.IssuesDone != 2 || r2.IssuesTotal != 4 {
		t.Errorf("issues = %d/%d, want 2/4", r2.IssuesDone, r2.IssuesTotal)
	}
	want := []ReleaseEpic{
		{ID: "x-e1", Title: "[e1] Checkout", Status: "open", ClosedLike: false, Done: 1, Total: 3, SharedWith: []string{}},
		{ID: "x-e2", Title: "Search", Status: "closed", ClosedLike: true, Done: 1, Total: 1, SharedWith: []string{"x-r3"}},
	}
	if !reflect.DeepEqual(r2.Epics, want) {
		t.Errorf("epics = %+v\nwant %+v", r2.Epics, want)
	}
}

// ADR 0026 allows an epic in one open release, but bd can add a second, so
// the page names the other open release instead of hiding it.
func TestConvertReleasesSharedEpicNamesOpenReleasesOnly(t *testing.T) {
	issues, now := releaseFixture()
	for _, r := range convertReleases(issues, now) {
		if r.ID == "x-r1" && len(r.Epics[0].SharedWith) != 0 {
			t.Errorf("released r1 reports shared %v", r.Epics[0].SharedWith)
		}
		if r.ID == "x-r3" && !reflect.DeepEqual(r.Epics[0].SharedWith, []string{"x-r2"}) {
			t.Errorf("r3 shared = %v, want [x-r2]", r.Epics[0].SharedWith)
		}
	}
}

func TestConvertReleasesEmptyIsNotNil(t *testing.T) {
	if got := convertReleases(nil, time.Now()); got == nil || len(got) != 0 {
		t.Fatalf("convertReleases(nil) = %#v, want an empty slice for JSON []", got)
	}
}

func TestSnapshotCarriesReleases(t *testing.T) {
	issues, _ := releaseFixture()
	s := &Store{issues: issues}
	snap := s.Snapshot(false)
	if len(snap.Releases) != 5 {
		t.Fatalf("snapshot releases = %d, want 5", len(snap.Releases))
	}
}
