package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/vanderheijden86/b9s/pkg/model"
)

type releaseRow struct {
	version, due, state string
	epics, closed       int
}

type releaseTable struct {
	rows     []releaseRow
	offset   int
	conflict string
}

func newReleaseTable(issues []model.Issue, now time.Time) releaseTable {
	releases := model.BuildReleases(issues, now)
	sort.SliceStable(releases, func(i, j int) bool {
		a, b := &releases[i], &releases[j]
		if (a.State == model.ReleaseReleased) != (b.State == model.ReleaseReleased) {
			return b.State == model.ReleaseReleased
		}
		da, db := a.Issue.DueDate, b.Issue.DueDate
		if da == nil || da.IsZero() {
			return false
		}
		return db == nil || db.IsZero() || da.Before(*db)
	})
	var table releaseTable
	scheduled := make(map[string]bool)
	for i := range releases {
		r := &releases[i]
		row := releaseRow{version: sanitizeTerminalLine(r.Issue.Title), due: "-", state: string(r.State), epics: len(r.Epics)}
		if due := r.Issue.DueDate; due != nil && !due.IsZero() {
			row.due = due.Local().Format(time.DateOnly)
		}
		for _, epic := range r.Epics {
			if epic.Status.IsClosed() {
				row.closed++
			}
			// A historical release does not schedule an epic for future work (ADR 0026).
			if r.State != model.ReleaseReleased {
				if scheduled[epic.ID] && table.conflict == "" {
					table.conflict = sanitizeTerminalLine(epic.ID)
				}
				scheduled[epic.ID] = true
			}
		}
		table.rows = append(table.rows, row)
	}
	bucket := releaseRow{version: "Unscheduled", due: "-", state: "-"}
	for _, issue := range issues {
		if issue.IssueType == model.TypeEpic && !scheduled[issue.ID] {
			bucket.epics++
			if issue.Status.IsClosed() {
				bucket.closed++
			}
		}
	}
	table.rows = append(table.rows, bucket)
	return table
}

func releasePageSize(height int) int { return max(1, height-3) }

func (t *releaseTable) scroll(delta, height int) {
	t.offset = max(0, min(t.offset+delta, len(t.rows)-releasePageSize(height)))
}

func (m Model) handleReleaseKey(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q":
		m.releaseTable = releaseTable{}
	case "j", "down":
		m.releaseTable.scroll(1, m.height)
	case "k", "up":
		m.releaseTable.scroll(-1, m.height)
	case "pgdown":
		m.releaseTable.scroll(releasePageSize(m.height), m.height)
	case "pgup":
		m.releaseTable.scroll(-releasePageSize(m.height), m.height)
	}
	return m, nil
}

func (t releaseTable) view(width, height int, theme Theme) string {
	title := "Releases"
	if t.conflict != "" {
		title += "  •  Epic in multiple open releases: " + t.conflict
	}
	heading := theme.Renderer.NewStyle().Bold(true).Foreground(theme.Primary)
	dim := theme.Renderer.NewStyle().Foreground(theme.Secondary)
	const columns = "  %-10s  %5s  %8s  %s"
	versionWidth := max(1, width-44)
	version := func(s string) string { return padRight(ansi.Truncate(s, versionWidth, "…"), versionWidth) }
	lines := []string{heading.Render(title), dim.Render(version("Version") + fmt.Sprintf(columns, "Due date", "Epics", "Progress", "State"))}
	t.scroll(0, height)
	end := min(len(t.rows), t.offset+releasePageSize(height))
	for _, r := range t.rows[t.offset:end] {
		progress := 0
		if r.epics > 0 {
			progress = 100 * r.closed / r.epics
		}
		lines = append(lines, version(r.version)+fmt.Sprintf(columns, r.due, fmt.Sprint(r.epics), fmt.Sprintf("%d%%", progress), r.state))
	}
	lines = append(lines, dim.Render(fmt.Sprintf("Esc back  •  j/k scroll  •  %d-%d of %d", t.offset+1, end, len(t.rows))))
	return theme.Renderer.NewStyle().MaxWidth(width).MaxHeight(height).Render(strings.Join(lines, "\n"))
}
