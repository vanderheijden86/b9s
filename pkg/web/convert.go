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

// convertReleases builds the releases page from model.BuildReleases, so a
// release's state and epics mean what they mean in the TUI. Open releases
// come first by due date, undated last, then released ones, the most
// recently closed first.
func convertReleases(issues []model.Issue, now time.Time) []Release {
	releases := model.BuildReleases(issues, now)
	children := map[string][]string{}
	closed := make(map[string]bool, len(issues))
	for i := range issues {
		closed[issues[i].ID] = ui.IsClosedLike(issues[i].Status)
		for _, dep := range issues[i].Dependencies {
			if dep != nil && dep.Type == model.DepParentChild && dep.DependsOnID != "" {
				children[dep.DependsOnID] = append(children[dep.DependsOnID], issues[i].ID)
				break
			}
		}
	}
	holders := map[string][]string{}
	for _, r := range releases {
		if r.State == model.ReleaseReleased {
			continue
		}
		for _, e := range r.Epics {
			holders[e.ID] = append(holders[e.ID], r.Issue.ID)
		}
	}

	out := make([]Release, 0, len(releases))
	for _, r := range releases {
		dst := Release{
			ID:       r.Issue.ID,
			Title:    r.Issue.Title,
			Status:   string(r.Issue.Status),
			State:    string(r.State),
			Due:      formatTimePtr(r.Issue.DueDate),
			ClosedAt: formatTimePtr(r.Issue.ClosedAt),
			Epics:    make([]ReleaseEpic, 0, len(r.Epics)),
		}
		for _, e := range r.Epics {
			re := ReleaseEpic{
				ID:         e.ID,
				Title:      e.Title,
				Status:     string(e.Status),
				ClosedLike: ui.IsClosedLike(e.Status),
				SharedWith: []string{},
			}
			seen := map[string]bool{e.ID: true}
			stack := append([]string(nil), children[e.ID]...)
			for len(stack) > 0 {
				id := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if seen[id] {
					continue
				}
				seen[id] = true
				re.Total++
				if closed[id] {
					re.Done++
				}
				stack = append(stack, children[id]...)
			}
			if r.State != model.ReleaseReleased {
				for _, other := range holders[e.ID] {
					if other != r.Issue.ID {
						re.SharedWith = append(re.SharedWith, other)
					}
				}
			}
			dst.EpicsTotal++
			if re.ClosedLike {
				dst.EpicsDone++
			}
			dst.IssuesTotal += re.Total
			dst.IssuesDone += re.Done
			dst.Epics = append(dst.Epics, re)
		}
		out = append(out, dst)
	}
	sort.SliceStable(out, func(i, j int) bool { return releaseBefore(out[i], out[j]) })
	return out
}

// releaseBefore orders the releases page. The times are RFC 3339 in UTC, so
// they compare as strings.
func releaseBefore(a, b Release) bool {
	aDone, bDone := a.State == string(model.ReleaseReleased), b.State == string(model.ReleaseReleased)
	switch {
	case aDone != bDone:
		return bDone
	case aDone:
		if a.ClosedAt != b.ClosedAt {
			return a.ClosedAt > b.ClosedAt
		}
	case a.Due != b.Due:
		if a.Due == "" || b.Due == "" {
			return b.Due == ""
		}
		return a.Due < b.Due
	}
	return a.ID < b.ID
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
