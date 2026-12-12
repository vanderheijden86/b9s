package ui

import (
	"slices"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestBoardLaneProgressBar(t *testing.T) {
	for _, tc := range []struct {
		name               string
		done, total, width int
		want               string
	}{
		{name: "zero total", width: 4, want: "────"},
		{name: "zero width", done: 1, total: 2, want: ""},
		{name: "complete", done: 3, total: 3, width: 4, want: "━━━━"},
		{name: "rounds fractional fill down", done: 2, total: 3, width: 4, want: "━━──"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := progressBar(tc.done, tc.total, tc.width); got != tc.want {
				t.Errorf("progressBar(%d, %d, %d) = %q, want %q", tc.done, tc.total, tc.width, got, tc.want)
			}
		})
	}
}

func TestBoardLaneWindowStart(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		total, shown, selStart, selEnd int
		want                           int
	}{
		{name: "selection starts above the bottom-aligned window", total: 12, shown: 4, selStart: 2, selEnd: 7, want: 2},
		{name: "selection inside the first window", total: 12, shown: 4, selStart: 1, selEnd: 3, want: 0},
		{name: "selection below the first window", total: 12, shown: 4, selStart: 6, selEnd: 7, want: 4},
		{name: "fewer lines than the window", total: 3, shown: 5, selStart: 1, selEnd: 2, want: 0},
		{name: "negative selection start", total: 12, shown: 4, selStart: -1, selEnd: 7, want: 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := windowStart(tc.total, tc.shown, tc.selStart, tc.selEnd); got != tc.want {
				t.Errorf("windowStart(%d, %d, %d, %d) = %d, want %d", tc.total, tc.shown, tc.selStart, tc.selEnd, got, tc.want)
			}
		})
	}
}

func TestBoardLaneClampLines(t *testing.T) {
	for _, tc := range []struct {
		name     string
		lines    []string
		n, width int
		want     []string
	}{
		{name: "fewer than the limit", lines: []string{"one"}, n: 2, width: 4, want: []string{"one"}},
		{name: "exactly the limit", lines: []string{"one", "four"}, n: 2, width: 4, want: []string{"one", "four"}},
		{name: "ellipsis fits beside the last line", lines: []string{"one", "two", "three"}, n: 2, width: 4, want: []string{"one", "two…"}},
		{name: "last line makes room for ellipsis", lines: []string{"one", "four", "five"}, n: 2, width: 4, want: []string{"one", "fou…"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := clampLines(tc.lines, tc.n, tc.width)
			if !slices.Equal(got, tc.want) {
				t.Errorf("clampLines(%q, %d, %d) = %q, want %q", tc.lines, tc.n, tc.width, got, tc.want)
			}
			for _, line := range got {
				if width := lipgloss.Width(line); width > tc.width {
					t.Errorf("line %q has width %d, want at most %d", line, width, tc.width)
				}
			}
		})
	}
}

func TestBoardLaneFitParts(t *testing.T) {
	b := newEpicBoard(BoardEpicRail)
	parts := []textPart{{text: "abc", color: b.theme.Primary}, {text: " def", color: b.theme.Secondary}}
	wide := []textPart{{text: "界界", color: b.theme.Primary}}
	for _, tc := range []struct {
		name  string
		parts []textPart
		width int
		want  string
	}{
		{name: "fits exactly", parts: parts, width: 7, want: "abc def"},
		{name: "cuts inside a part", parts: parts, width: 6, want: "abc d…"},
		{name: "wide runes fit in four cells", parts: wide, width: 4, want: "界界"},
		{name: "wide rune and ellipsis fit in three cells", parts: wide, width: 3, want: "界…"},
		{name: "one cell leaves room for ellipsis only", parts: wide, width: 1, want: "…"},
		{name: "zero width", parts: parts, width: 0, want: ""},
		{name: "negative width", parts: parts, width: -1, want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := b.fitParts(tc.parts, tc.width, false)
			if text := stripANSI(got); text != tc.want {
				t.Errorf("fitParts text = %q, want %q", text, tc.want)
			}
			if width := lipgloss.Width(got); width != lipgloss.Width(tc.want) || width > max(tc.width, 0) {
				t.Errorf("fitParts width = %d, want %d within budget %d", width, lipgloss.Width(tc.want), max(tc.width, 0))
			}
		})
	}
}

func TestBoardLaneCountOrDot(t *testing.T) {
	for _, tc := range []struct {
		name   string
		count  int
		suffix string
		want   string
	}{
		{name: "zero omits the suffix", suffix: " hidden", want: " ·"},
		{name: "positive count", count: 2, want: " 2"},
		{name: "positive count with suffix", count: 12, suffix: " hidden", want: " 12 hidden"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := countOrDot(tc.count, tc.suffix); got != tc.want {
				t.Errorf("countOrDot(%d, %q) = %q, want %q", tc.count, tc.suffix, got, tc.want)
			}
		})
	}
}

func TestBoardLaneOrder(t *testing.T) {
	b := newEpicBoard(BoardEpicRail)
	b.ToggleClosedColumn()
	const (
		capture = "spectroscope-eg0"
		cluster = "spectroscope-k3s"
	)
	for _, tc := range []struct {
		name    string
		regions []boardRegion
		want    []string
	}{
		{name: "urgent epic first and no epic last", regions: []boardRegion{{col: ColOpen}, {col: ColClosed}}, want: []string{cluster, capture, ""}},
		{name: "same lane order when the less urgent epic is seen first", regions: []boardRegion{{col: ColClosed}, {col: ColOpen}}, want: []string{cluster, capture, ""}},
		{name: "only epics in shown regions", regions: []boardRegion{{col: ColClosed}}, want: []string{capture}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := b.laneOrder(tc.regions); !slices.Equal(got, tc.want) {
				t.Errorf("laneOrder(%+v) = %q, want %q", tc.regions, got, tc.want)
			}
		})
	}
}
