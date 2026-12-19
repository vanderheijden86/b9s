package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/vanderheijden86/b9s/internal/attachref"
	"github.com/vanderheijden86/b9s/pkg/identity"
	"github.com/vanderheijden86/b9s/pkg/model"
)

// detailUpdateNotice carries a pending self-update into the detail pane.
type detailUpdateNotice struct {
	Tag string
}

// detailRelation is one row of the RELATIONS section.
type detailRelation struct {
	label string
	arrow string
	id    string
	issue *model.Issue
}

// renderIssueDetail draws the detail pane: a lipgloss header in the style of
// the board cards, then the free-text sections through glamour. The clipboard
// copy keeps formatIssueMarkdown, because markdown is what gets pasted.
// decisions holds the rendered decision section of a Memory graph workspace,
// or nil for a project without one.
func renderIssueDetail(item model.Issue, issueMap map[string]*model.Issue, identities *identity.Registry, t Theme, width int, md *MarkdownRenderer, update *detailUpdateNotice, decisions []string, oldestFirst bool) string {
	if width < 20 {
		width = 20
	}
	rawID := item.ID
	creator, assignee := personLabel(identities, item.CreatedBy), personLabel(identities, item.Assignee)
	item = sanitizeIssueForTerminal(item)
	r := t.Renderer
	muted := r.NewStyle().Foreground(t.Muted)
	wrap := r.NewStyle().Width(width)

	var blocks []string

	if update != nil {
		tag := sanitizeTerminalLine(update.Tag)
		blocks = append(blocks, wrap.Render(
			r.NewStyle().Foreground(t.Primary).Render("↑ "+tag+" available")+
				muted.Render(" · :update to install")))
	}

	// The header card: type, ID and age, the title, then status, priority
	// and people, framed in the status color like a board card.
	statusColor := detailStatusColor(t, item.Status)
	inner := width - 4
	icon, iconColor := t.GetTypeIcon(string(item.IssueType))
	typeName := string(item.IssueType)
	if typeName == "" {
		typeName = "issue"
	}
	left := r.NewStyle().Foreground(iconColor).Render(icon+" "+typeName) +
		muted.Render(" · ") +
		r.NewStyle().Bold(true).Foreground(t.Secondary).Render(item.ID)
	right, exact := "", ""
	if !item.UpdatedAt.IsZero() {
		right = r.NewStyle().Foreground(getAgeColor(item.UpdatedAt)).Render("updated " + FormatTimeRel(item.UpdatedAt))
		exact = muted.Render(item.UpdatedAt.Local().Format("2006-01-02 15:04"))
	}
	alignRight := func(l, rt string) (string, bool) {
		gap := inner - lipgloss.Width(l) - lipgloss.Width(rt)
		if rt == "" || gap < 2 {
			return l, false
		}
		return l + strings.Repeat(" ", gap) + rt, true
	}
	head, _ := alignRight(left, right)
	title := r.NewStyle().Bold(true).Foreground(t.Base.GetForeground()).Render(item.Title)
	// The exact time sits under the relative age. A title too long to share
	// its line wraps, and the time moves to the spacer line below it.
	spacer := ""
	if withTime, ok := alignRight(title, exact); ok {
		title = withTime
	} else if exact != "" {
		spacer, _ = alignRight("", exact)
	}

	chip := r.NewStyle().Bold(true).Padding(0, 1).
		Foreground(badgeForeground(r, lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#282A36"}, statusColor)).
		Background(statusColor).
		Render(strings.ToUpper(strings.ReplaceAll(string(item.Status), "_", " ")))
	prioStyle := r.NewStyle().Bold(true).Foreground(t.Secondary)
	if item.Priority <= 1 {
		prioStyle = prioStyle.Foreground(lipgloss.AdaptiveColor{Light: "#c62828", Dark: "#ef5350"})
	}
	people := muted.Render("creator ") + detailPerson(r, t, creator, "unknown") +
		muted.Render("  assignee ") + detailPerson(r, t, assignee, "none")
	meta := chip + "  " + prioStyle.Render(formatPriority(item.Priority)) + "  " + people

	card := r.NewStyle().
		Border(lipgloss.ThickBorder()).
		BorderForeground(statusColor).
		Padding(0, 1).
		Width(width - 2)
	blocks = append(blocks, card.Render(strings.Join([]string{head, title, spacer, meta}, "\n")))

	facts := []string{}
	if !item.CreatedAt.IsZero() {
		facts = append(facts, "created "+item.CreatedAt.Format("2006-01-02"))
	}
	if item.Owner != "" {
		facts = append(facts, item.Owner)
	}
	if len(facts) > 0 {
		blocks = append(blocks, wrap.Render(muted.Render(strings.Join(facts, " · "))))
	}
	if item.DeferUntil != nil {
		blocks = append(blocks, wrap.Render(r.NewStyle().Foreground(t.Deferred).Render("deferred until "+item.DeferUntil.Local().Format("2006-01-02 15:04"))))
	}
	if item.DueDate != nil {
		blocks = append(blocks, wrap.Render(r.NewStyle().Foreground(t.Secondary).Render("due "+item.DueDate.Local().Format("2006-01-02 15:04"))))
	}
	if len(item.Labels) > 0 {
		tags := make([]string, len(item.Labels))
		for i, l := range item.Labels {
			tags[i] = r.NewStyle().Foreground(t.Primary).Render("#" + sanitizeTerminalLine(l))
		}
		blocks = append(blocks, wrap.Render(strings.Join(tags, " ")))
	}
	// Without an issue map the pane cannot see the milestones, so it shows
	// no release line rather than claim the epic has none.
	if item.IssueType == model.TypeEpic && issueMap != nil {
		release, ok := detailEpicRelease(rawID, issueMap)
		blocks = append(blocks, renderDetailRelease(t, width, release, ok)...)
	}
	blocks = append(blocks, "")

	section := func(label string) string {
		return r.NewStyle().Bold(true).Foreground(t.Muted).Render(label)
	}
	markdownSection := func(label, body string) {
		if strings.TrimSpace(body) == "" {
			return
		}
		rendered := body
		if md != nil {
			if out, err := md.Render(body); err == nil {
				rendered = strings.Trim(out, "\n")
			}
		}
		blocks = append(blocks, section(label), rendered, "")
	}
	markdownSection("CLOSE REASON", item.CloseReason)
	markdownSection("DESCRIPTION", item.Description)
	markdownSection("DESIGN", item.Design)
	markdownSection("ACCEPTANCE", item.AcceptanceCriteria)
	markdownSection("NOTES", item.Notes)
	if metadata := item.MetadataJSON(); metadata != "" {
		markdownSection("METADATA", "    "+strings.ReplaceAll(sanitizeTerminalText(metadata), "\n", "\n    "))
	}

	if len(decisions) > 0 {
		blocks = append(blocks, section("MEMORY LINKS"))
		blocks = append(blocks, decisions...)
		blocks = append(blocks, "")
	}

	rels, children := detailRelations(rawID, item, issueMap)
	if len(children) > 0 {
		done := 0
		for _, c := range children {
			if c.issue != nil && c.issue.Status == model.StatusClosed {
				done++
			}
		}
		label := fmt.Sprintf("CHILDREN · %d/%d", done, len(children))
		barW := min(30, width-lipgloss.Width(label)-2)
		line := section(label)
		if barW >= 4 {
			line += "  " + r.NewStyle().Foreground(t.Open).Render(progressBar(done, len(children), barW))
		}
		blocks = append(blocks, line)
		idWidth := 0
		for _, c := range children {
			idWidth = max(idWidth, lipgloss.Width(detailShortID(c.id)))
		}
		idWidth = min(idWidth, width/3)
		for n, c := range children {
			// The number is the key that opens the child from the detail pane.
			num := "  "
			if n < 9 {
				num = fmt.Sprintf("%d ", n+1)
			}
			blocks = append(blocks, renderDetailRelation(r, t, c, width, idWidth, num))
		}
		blocks = append(blocks, "")
	}
	if len(rels) > 0 {
		blocks = append(blocks, section(fmt.Sprintf("RELATIONS · %d", len(rels))))
		idWidth := 0
		for _, rel := range rels {
			idWidth = max(idWidth, lipgloss.Width(detailShortID(rel.id)))
		}
		idWidth = min(idWidth, width/3)
		for _, rel := range rels {
			blocks = append(blocks, renderDetailRelation(r, t, rel, width, idWidth, fmt.Sprintf("%s %-10s ", rel.arrow, rel.label)))
		}
		blocks = append(blocks, "")
	}

	attachments := attachref.Collect(item.Comments)
	if len(attachments) > 0 {
		blocks = append(blocks, section(fmt.Sprintf("ATTACHMENTS · %d", len(attachments))))
		body := r.NewStyle().Width(width - 2).PaddingLeft(2)
		for _, a := range attachments {
			name := r.NewStyle().Bold(true).Foreground(t.Primary).Render(sanitizeTerminalLine(a.Name))
			meta := muted.Render(fmt.Sprintf("%s · %s", sanitizeTerminalLine(a.Type), formatBytes(a.Size)))
			by := muted.Render("added by " + sanitizeTerminalLine(a.AddedBy) + " · " + FormatTimeRel(a.AddedAt))
			blocks = append(blocks, body.Render(name+"  "+meta), body.Render(by))
		}
		blocks = append(blocks, "")
	}

	if len(item.Comments) > 0 {
		order := "newest first"
		if oldestFirst {
			order = "oldest first"
		}
		blocks = append(blocks, section(fmt.Sprintf("COMMENTS · %d · %s · s: reverse", len(item.Comments), order)))
		body := r.NewStyle().Width(width - 2).PaddingLeft(2)
		comments := append([]*model.Comment(nil), item.Comments...)
		sort.SliceStable(comments, func(i, j int) bool {
			if comments[i] == nil {
				return false
			}
			if comments[j] == nil {
				return true
			}
			if oldestFirst {
				return comments[i].CreatedAt.Before(comments[j].CreatedAt)
			}
			return comments[i].CreatedAt.After(comments[j].CreatedAt)
		})
		for _, c := range comments {
			if c == nil {
				continue
			}
			head := r.NewStyle().Bold(true).Foreground(t.Primary).Render(sanitizeTerminalLine(c.Author)) +
				muted.Render(" · "+FormatTimeRel(c.CreatedAt))
			text := sanitizeTerminalText(attachref.StripMachineLines(c.Text))
			var rendered string
			if md == nil {
				rendered = body.Render(text)
			} else {
				rendered = md.Block("comment", width, text, func() string {
					if out, err := md.RenderAt(width-4, text); err == nil {
						text = strings.Trim(out, "\n")
					}
					return body.Render(text)
				})
			}
			blocks = append(blocks, wrap.Render(head), rendered, "")
		}
	}

	return strings.TrimRight(strings.Join(blocks, "\n"), "\n") + "\n"
}

func detailPerson(r *lipgloss.Renderer, t Theme, name, empty string) string {
	if name == "" {
		return r.NewStyle().Foreground(t.Muted).Italic(true).Render(empty)
	}
	return r.NewStyle().Foreground(t.Base.GetForeground()).Render(name)
}

func detailStatusColor(t Theme, s model.Status) lipgloss.AdaptiveColor {
	switch s {
	case model.StatusDeferred:
		return t.Deferred
	case model.StatusPinned:
		return t.Pinned
	case model.StatusHooked:
		return t.Hooked
	case model.StatusTombstone:
		return t.Tombstone
	}
	return t.GetStatusColor(string(s))
}

// detailRelations lists the issue's own dependencies and the issues that
// point back at it, so children and dependents show without opening them.
// Children come back apart from the other relations: they get their own
// section with a progress bar.
func detailRelations(rawID string, item model.Issue, issueMap map[string]*model.Issue) (rels, children []detailRelation) {
	var parents, blockedBy, related, blocks []detailRelation
	for _, dep := range item.Dependencies {
		if dep == nil {
			continue
		}
		rel := detailRelation{id: dep.DependsOnID, issue: issueMap[dep.DependsOnID]}
		switch dep.Type {
		case model.DepParentChild:
			rel.arrow, rel.label = "↑", "parent"
			parents = append(parents, rel)
		case model.DepBlocks:
			rel.arrow, rel.label = "⊘", "blocked by"
			blockedBy = append(blockedBy, rel)
		case model.DepDiscoveredFrom:
			rel.arrow, rel.label = "↖", "found in"
			related = append(related, rel)
		default:
			rel.arrow, rel.label = "~", "related"
			related = append(related, rel)
		}
	}
	for id, other := range issueMap {
		if other == nil || id == rawID {
			continue
		}
		for _, dep := range other.Dependencies {
			if dep == nil || dep.DependsOnID != rawID {
				continue
			}
			rel := detailRelation{id: id, issue: other}
			switch dep.Type {
			case model.DepParentChild:
				rel.arrow, rel.label = "↓", "child"
				children = append(children, rel)
			case model.DepBlocks:
				rel.arrow, rel.label = "→", "blocks"
				blocks = append(blocks, rel)
			}
		}
	}
	byID := func(rs []detailRelation) []detailRelation {
		sort.Slice(rs, func(i, j int) bool { return rs[i].id < rs[j].id })
		return rs
	}
	out := append(parents, blockedBy...)
	out = append(out, byID(blocks)...)
	return append(out, related...), byID(children)
}

// detailEpicRelease finds the release that holds the epic.
func detailEpicRelease(rawID string, issueMap map[string]*model.Issue) (model.EpicRelease, bool) {
	issues := releaseScope(issueMap, func(milestone model.Issue) bool { return blocksOn(milestone, rawID) })
	if len(issues) == 0 {
		return model.EpicRelease{}, false
	}
	release, ok := model.EpicReleases(model.BuildReleases(issues, time.Now()))[rawID]
	return release, ok
}

// epicReleasesOf maps every epic in issueMap to its release.
func epicReleasesOf(issueMap map[string]*model.Issue) map[string]model.EpicRelease {
	issues := releaseScope(issueMap, func(model.Issue) bool { return true })
	if len(issues) == 0 {
		return nil
	}
	return model.EpicReleases(model.BuildReleases(issues, time.Now()))
}

// releaseScope lists the milestones that keep accepts and the issues they
// block on, which is all model.BuildReleases reads, so callers copy a few
// issues rather than the whole map.
func releaseScope(issueMap map[string]*model.Issue, keep func(milestone model.Issue) bool) []model.Issue {
	var issues []model.Issue
	seen := map[string]bool{}
	add := func(is *model.Issue) {
		if is != nil && !seen[is.ID] {
			seen[is.ID] = true
			issues = append(issues, *is)
		}
	}
	for _, other := range issueMap {
		if other == nil || other.IssueType != model.TypeMilestone || !keep(*other) {
			continue
		}
		add(other)
		for _, dep := range other.Dependencies {
			if dep != nil && dep.Type.IsBlocking() {
				add(issueMap[dep.DependsOnID])
			}
		}
	}
	return issues
}

// blocksOn reports whether issue has a blocking dependency on id.
func blocksOn(issue model.Issue, id string) bool {
	for _, dep := range issue.Dependencies {
		if dep != nil && dep.DependsOnID == id && dep.Type.IsBlocking() {
			return true
		}
	}
	return false
}

// renderDetailRelease draws an epic's release, wrapped to width:
//
//	⚑ release v1.4.0 · planned · due 2026-12-20
//	also in open release v2.0.0
//
// The second line names the other open releases that hold the epic, which
// ADR 0026 forbids and the reader reports. An epic without one reads
// "⚑ no release".
func renderDetailRelease(t Theme, width int, er model.EpicRelease, ok bool) []string {
	r := t.Renderer
	muted := r.NewStyle().Foreground(t.Muted)
	wrap := r.NewStyle().Width(width)
	if !ok {
		return []string{wrap.Render(muted.Render("⚑ no release"))}
	}
	release := er.Release.Issue
	state := r.NewStyle().Foreground(releaseStateColor(t, er.Release.State))
	line := state.Render("⚑") + muted.Render(" release ") +
		r.NewStyle().Bold(true).Foreground(t.Base.GetForeground()).Render(detailReleaseTitle(release)) +
		muted.Render(" · ") + state.Render(strings.ReplaceAll(string(er.Release.State), "_", " "))
	if release.DueDate != nil && !release.DueDate.IsZero() {
		line += muted.Render(" · due " + release.DueDate.Local().Format("2006-01-02"))
	}
	out := []string{wrap.Render(line)}
	if len(er.Conflicts) > 0 {
		titles := make([]string, len(er.Conflicts))
		for i, c := range er.Conflicts {
			titles[i] = detailReleaseTitle(c.Issue)
		}
		label := "also in open release "
		if len(titles) > 1 {
			label = "also in open releases "
		}
		out = append(out, wrap.Render(r.NewStyle().Foreground(overdueColor).Render(label+strings.Join(titles, ", "))))
	}
	return out
}

// detailReleaseTitle is a milestone's title without its own ID prefix.
func detailReleaseTitle(milestone model.Issue) string {
	return withoutOwnIDPrefix(sanitizeTerminalLine(milestone.Title), milestone.ID)
}

// detailChildIDs lists the issue's children in the order the detail's
// CHILDREN section numbers them.
func detailChildIDs(item model.Issue, issueMap map[string]*model.Issue) []string {
	_, children := detailRelations(item.ID, item, issueMap)
	ids := make([]string, len(children))
	for n, c := range children {
		ids[n] = c.id
	}
	return ids
}

// detailShortID drops the project prefix, as the board cards do.
func detailShortID(id string) string {
	id = sanitizeTerminalLine(id)
	if prefix := ExtractRepoPrefix(id); prefix != "" && strings.HasPrefix(id, prefix+"-") {
		return strings.TrimPrefix(id, prefix+"-")
	}
	return id
}

// renderDetailRelation draws one row: the muted label, then the short ID,
// the title and the status on the right edge.
func renderDetailRelation(r *lipgloss.Renderer, t Theme, rel detailRelation, width, idWidth int, label string) string {
	muted := r.NewStyle().Foreground(t.Muted)
	idWidth = max(min(idWidth, width-lipgloss.Width(label)-1), 4)
	id := truncateRunesHelper(detailShortID(rel.id), idWidth, "…")
	id += strings.Repeat(" ", max(idWidth-lipgloss.Width(id), 0))
	head := muted.Render(label) + r.NewStyle().Bold(true).Foreground(t.Secondary).Render(id) + "  "

	status, title := "", ""
	if rel.issue != nil {
		st := sanitizeTerminalLine(string(rel.issue.Status))
		status = r.NewStyle().Foreground(detailStatusColor(t, rel.issue.Status)).Render("● " + strings.ReplaceAll(st, "_", " "))
		title = sanitizeTerminalLine(rel.issue.Title)
	}
	room := width - lipgloss.Width(head) - lipgloss.Width(status) - 1
	if room < 4 {
		// Too narrow for a title beside the status: keep the ID and status.
		status, title, room = "", "", 0
		if rel.issue != nil {
			status = r.NewStyle().Foreground(detailStatusColor(t, rel.issue.Status)).Render("●")
		}
	}
	title = truncateRunesHelper(title, room, "…")
	pad := width - lipgloss.Width(head) - lipgloss.Width(title) - lipgloss.Width(status)
	if pad < 1 {
		pad = 1
	}
	return head + title + strings.Repeat(" ", pad) + status
}
