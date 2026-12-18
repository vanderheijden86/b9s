package web

import (
	"sort"
	"time"

	"github.com/vanderheijden86/b9s/pkg/model"
	"github.com/vanderheijden86/b9s/pkg/ui"
)

// convertIssues builds the browser's issues, deriving blocked and ready with
// the rules of the TUI's counts and its r filter: an issue is blocked by its
// status or by a blocking dependency on an issue that is not closed.
func convertIssues(issues []model.Issue) []Issue {
	status := statusByID(issues)
	out := make([]Issue, len(issues))
	for i := range issues {
		out[i] = convertIssue(&issues[i], status)
	}
	return out
}

// leanIssues is convertIssues without the long text fields, for a snapshot.
func leanIssues(issues []model.Issue) []Issue {
	out := convertIssues(issues)
	for i := range out {
		out[i].Description, out[i].Design, out[i].Acceptance, out[i].Notes = "", "", "", ""
		out[i].CloseReason, out[i].Metadata = "", ""
		out[i].Comments = []Comment{}
	}
	return out
}

func statusByID(issues []model.Issue) map[string]model.Status {
	status := make(map[string]model.Status, len(issues))
	for i := range issues {
		status[issues[i].ID] = issues[i].Status
	}
	return status
}

// convertIssue needs the status of every issue to tell an open blocker from
// a closed one.
func convertIssue(src *model.Issue, status map[string]model.Status) Issue {
	dst := Issue{
		ID:             src.ID,
		Title:          src.Title,
		Description:    src.Description,
		Design:         src.Design,
		Acceptance:     src.AcceptanceCriteria,
		Notes:          src.Notes,
		CloseReason:    src.CloseReason,
		Metadata:       src.MetadataJSON(),
		Status:         string(src.Status),
		Priority:       src.Priority,
		Type:           string(src.IssueType),
		Assignee:       src.Assignee,
		CreatedBy:      src.CreatedBy,
		CreatedAt:      formatTime(src.CreatedAt),
		UpdatedAt:      formatTime(src.UpdatedAt),
		ClosedAt:       formatTimePtr(src.ClosedAt),
		DeferUntil:     formatTimePtr(src.DeferUntil),
		Due:            formatTimePtr(src.DueDate),
		Labels:         nonNil(src.Labels),
		BlockedBy:      []string{},
		Related:        []string{},
		DiscoveredFrom: []string{},
		Comments:       make([]Comment, 0, len(src.Comments)),
		MemoryLinks:    []IssueMemoryLink{},
		Project:        src.SourceRepo,
		ClosedLike:     ui.IsClosedLike(src.Status),
	}
	if src.IssueType == model.TypeEpic {
		dst.Summary = ui.FirstSentence(src.Description)
	}
	if dst.Project == "" || dst.Project == "." {
		dst.Project = ui.ExtractRepoPrefix(src.ID)
	}

	openBlocker := false
	for _, dep := range src.Dependencies {
		if dep == nil || dep.DependsOnID == "" {
			continue
		}
		switch {
		case dep.Type == model.DepParentChild:
			if dst.Parent == "" {
				dst.Parent = dep.DependsOnID
			}
		case dep.Type.IsBlocking():
			dst.BlockedBy = append(dst.BlockedBy, dep.DependsOnID)
			if s, ok := status[dep.DependsOnID]; ok && !ui.IsClosedLike(s) {
				openBlocker = true
			}
		case dep.Type == model.DepRelated:
			dst.Related = append(dst.Related, dep.DependsOnID)
		case dep.Type == model.DepDiscoveredFrom:
			dst.DiscoveredFrom = append(dst.DiscoveredFrom, dep.DependsOnID)
		}
	}
	for _, c := range src.Comments {
		if c == nil {
			continue
		}
		dst.Comments = append(dst.Comments, Comment{Author: c.Author, Text: c.Text, CreatedAt: formatTime(c.CreatedAt)})
	}
	dst.CommentCount = len(dst.Comments)

	if !dst.ClosedLike {
		dst.Blocked = src.Status == model.StatusBlocked || openBlocker
		dst.Ready = !dst.Blocked
	}
	return dst
}

// releaseRank orders the releases page: the states that ask for action first.
var releaseRank = map[model.ReleaseState]int{
	model.ReleaseOverdue:     0,
	model.ReleaseReadyToShip: 1,
	model.ReleasePlanned:     2,
	model.ReleaseReleased:    3,
}

// releasesOf derives the releases of a snapshot at now. Within a state the
// earliest due date comes first and an undated release last; equal dates keep
// snapshot order.
func releasesOf(issues []model.Issue, now time.Time) []Release {
	built := model.BuildReleases(issues, now)
	sort.SliceStable(built, func(a, b int) bool {
		ra, rb := releaseRank[built[a].State], releaseRank[built[b].State]
		if ra != rb {
			return ra < rb
		}
		da, db := built[a].Issue.DueDate, built[b].Issue.DueDate
		switch {
		case da == nil || db == nil:
			return da != nil && db == nil
		default:
			return da.Before(*db)
		}
	})

	openHolders := map[string]int{}
	for _, r := range built {
		if r.State == model.ReleaseReleased {
			continue
		}
		for _, epic := range r.Epics {
			openHolders[epic.ID]++
		}
	}
	children := map[string][]*model.Issue{}
	for i := range issues {
		for _, dep := range issues[i].Dependencies {
			if dep != nil && dep.Type == model.DepParentChild && dep.DependsOnID != "" {
				children[dep.DependsOnID] = append(children[dep.DependsOnID], &issues[i])
			}
		}
	}

	out := make([]Release, 0, len(built))
	for _, r := range built {
		rel := Release{
			ID:     r.Issue.ID,
			Title:  r.Issue.Title,
			State:  string(r.State),
			Due:    formatTimePtr(r.Issue.DueDate),
			Epics:  make([]string, 0, len(r.Epics)),
			Shared: []string{},
		}
		// One seen set per release: an issue reached through two epics counts once.
		seen := map[string]bool{}
		var walk func(id string)
		walk = func(id string) {
			for _, c := range children[id] {
				if seen[c.ID] {
					continue
				}
				seen[c.ID] = true
				rel.IssuesTotal++
				if ui.IsClosedLike(c.Status) {
					rel.IssuesClosed++
				}
				walk(c.ID)
			}
		}
		for _, epic := range r.Epics {
			rel.Epics = append(rel.Epics, epic.ID)
			// The same test that decides ready_to_ship in model.BuildReleases.
			if epic.Status.IsClosed() {
				rel.EpicsClosed++
			}
			if r.State != model.ReleaseReleased && openHolders[epic.ID] > 1 {
				rel.Shared = append(rel.Shared, epic.ID)
			}
			seen[epic.ID] = true
			walk(epic.ID)
		}
		out = append(out, rel)
	}
	return out
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func formatTimePtr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return formatTime(*t)
}
