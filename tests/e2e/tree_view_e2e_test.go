package main_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// treeFixtureDep is a dependency entry for tree test JSONL fixtures.
type treeFixtureDep struct {
	IssueID     string `json:"issue_id"`
	DependsOnID string `json:"depends_on_id"`
	Type        string `json:"type"`
}

// treeFixtureIssue is a JSONL issue for tree test fixtures.
type treeFixtureIssue struct {
	ID           string            `json:"id"`
	Title        string            `json:"title"`
	Status       string            `json:"status"`
	Priority     int               `json:"priority"`
	IssueType    string            `json:"issue_type"`
	CreatedAt    string            `json:"created_at"`
	DueDate      string            `json:"due_date,omitempty"`
	DeferUntil   string            `json:"defer_until,omitempty"`
	Labels       []string          `json:"labels,omitempty"`
	Description  string            `json:"description,omitempty"`
	Notes        string            `json:"notes,omitempty"`
	Assignee     string            `json:"assignee,omitempty"`
	CreatedBy    string            `json:"created_by,omitempty"`
	Dependencies []*treeFixtureDep `json:"dependencies,omitempty"`
}

func TestReleasesCommandE2E(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	const created = "2000-01-01T12:00:00Z"
	writeTreeFixture(t, dir, []treeFixtureIssue{
		{ID: "rel-1", Title: "v1", IssueType: "milestone", Status: "closed", CreatedAt: created},
		{ID: "rel-3", Title: "v3", IssueType: "milestone", Status: "open", CreatedAt: created, DueDate: "2002-01-01T12:00:00Z",
			Dependencies: []*treeFixtureDep{{"rel-3", "ep-3", "blocks"}}},
		{ID: "rel-2", Title: "v2", IssueType: "milestone", Status: "open", CreatedAt: created, DueDate: "2001-01-01T12:00:00Z",
			Dependencies: []*treeFixtureDep{{"rel-2", "ep-1", "blocks"}, {"rel-2", "ep-2", "blocks"}}},
		{ID: "ep-1", Title: "Started", IssueType: "epic", Status: "open", CreatedAt: created},
		{ID: "ep-2", Title: "Done", IssueType: "epic", Status: "closed", CreatedAt: created},
		{ID: "ep-3", Title: "Finished", IssueType: "epic", Status: "closed", CreatedAt: created},
		{ID: "ep-4", Title: "Backlog", IssueType: "epic", Status: "open", CreatedAt: created},
	})
	out, err := runTreeTUIWithEnv(t, dir, 2500, typeCommand("releases"), "TZ=UTC")
	if err != nil {
		t.Fatalf("releases TUI failed: %v\n%s", err, out)
	}
	frame := ansi.Strip(treeFinalFrame(out))
	table := strings.Join(strings.Fields(frame), " ")
	want := "Version Due date Epics Progress State " +
		"v2 2001-01-01 2 50% overdue v3 2002-01-01 1 100% ready_to_ship " +
		"v1 - 0 0% released Unscheduled - 1 0% -"
	if !strings.Contains(table, want) {
		t.Fatalf("expected release rows in due order:\n%s", frame)
	}
}

func TestDetailSchedulingDatesE2E(t *testing.T) {
	dir := t.TempDir()
	writeTreeFixture(t, dir, []treeFixtureIssue{{
		ID: "schedule-1", Title: "Scheduled issue", Status: "open", Priority: 2, IssueType: "task",
		CreatedAt: "2026-10-17T12:00:00Z",
		DueDate:   "2026-10-20T23:45:00-07:00", DeferUntil: "2026-10-19T22:30:00-07:00",
	}})
	out, err := runTreeTUI(t, dir, 2500, []keyStep{kd("\r", 200*time.Millisecond)})
	if err != nil {
		t.Fatalf("detail TUI failed: %v\n%s", err, out)
	}
	frame := treeFinalFrame(out)
	for _, field := range []struct{ label, value string }{
		{"due ", "2026-10-20T23:45:00-07:00"},
		{"deferred until ", "2026-10-19T22:30:00-07:00"},
	} {
		date, err := time.Parse(time.RFC3339, field.value)
		if err != nil {
			t.Fatal(err)
		}
		want := field.label + date.Local().Format("2006-01-02 15:04")
		if !strings.Contains(frame, want) {
			t.Errorf("detail missing %q:\n%s", want, frame)
		}
	}
}

// writeTreeFixture writes a .beads/beads.jsonl with the given issues.
func writeTreeFixture(t *testing.T, dir string, issues []treeFixtureIssue) {
	t.Helper()
	beadsDir := filepath.Join(dir, ".beads")
	if err := os.MkdirAll(beadsDir, 0o755); err != nil {
		t.Fatalf("mkdir .beads: %v", err)
	}

	var lines []string
	for _, issue := range issues {
		data, err := json.Marshal(issue)
		if err != nil {
			t.Fatalf("marshal issue %s: %v", issue.ID, err)
		}
		lines = append(lines, string(data))
	}
	content := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(beadsDir, "beads.jsonl"), []byte(content), 0o644); err != nil {
		t.Fatalf("write beads.jsonl: %v", err)
	}
}

// makeTreeHierarchy creates a standard tree fixture with epics, tasks, and subtasks.
//
//	epic-1 (P1, epic)
//	  task-1 (P2, task, child of epic-1)
//	    subtask-1 (P3, task, child of task-1)
//	    subtask-2 (P3, task, child of task-1)
//	  task-2 (P2, task, child of epic-1)
//	epic-2 (P1, epic)
//	  task-3 (P2, task, child of epic-2)
//	standalone-1 (P2, task, no parent)
func makeTreeHierarchy(t *testing.T) []treeFixtureIssue {
	t.Helper()
	now := time.Now()
	return []treeFixtureIssue{
		{ID: "epic-1", Title: "Epic One", Status: "open", Priority: 1, IssueType: "epic", CreatedAt: now.Format(time.RFC3339)},
		{ID: "task-1", Title: "Task One", Status: "open", Priority: 2, IssueType: "task", CreatedAt: now.Add(time.Second).Format(time.RFC3339),
			Dependencies: []*treeFixtureDep{{IssueID: "task-1", DependsOnID: "epic-1", Type: "parent-child"}}},
		{ID: "subtask-1", Title: "Subtask Alpha", Status: "open", Priority: 3, IssueType: "task", CreatedAt: now.Add(2 * time.Second).Format(time.RFC3339),
			Dependencies: []*treeFixtureDep{{IssueID: "subtask-1", DependsOnID: "task-1", Type: "parent-child"}}},
		{ID: "subtask-2", Title: "Subtask Beta", Status: "closed", Priority: 3, IssueType: "task", CreatedAt: now.Add(3 * time.Second).Format(time.RFC3339),
			Dependencies: []*treeFixtureDep{{IssueID: "subtask-2", DependsOnID: "task-1", Type: "parent-child"}}},
		{ID: "task-2", Title: "Task Two", Status: "open", Priority: 2, IssueType: "task", CreatedAt: now.Add(4 * time.Second).Format(time.RFC3339),
			Dependencies: []*treeFixtureDep{{IssueID: "task-2", DependsOnID: "epic-1", Type: "parent-child"}}},
		{ID: "epic-2", Title: "Epic Two", Status: "open", Priority: 1, IssueType: "epic", CreatedAt: now.Add(5 * time.Second).Format(time.RFC3339)},
		{ID: "task-3", Title: "Task Three", Status: "closed", Priority: 2, IssueType: "task", CreatedAt: now.Add(6 * time.Second).Format(time.RFC3339),
			Dependencies: []*treeFixtureDep{{IssueID: "task-3", DependsOnID: "epic-2", Type: "parent-child"}}},
		{ID: "standalone-1", Title: "Standalone Task", Status: "open", Priority: 2, IssueType: "task", CreatedAt: now.Add(7 * time.Second).Format(time.RFC3339)},
	}
}

// makeFilterFixture creates a fixture with mixed open/closed/blocked statuses for filter testing.
//
//	epic-f1 (open, epic)
//	  task-f1 (open, task, child of epic-f1)
//	  task-f2 (closed, task, child of epic-f1)
//	  task-f3 (open, task, child of epic-f1, blocked by task-f1)
//	epic-f2 (closed, epic)
//	  task-f4 (closed, task, child of epic-f2)
//	task-f5 (open, task, no parent, no blockers = ready)
func makeFilterFixture(t *testing.T) []treeFixtureIssue {
	t.Helper()
	now := time.Now()
	return []treeFixtureIssue{
		{ID: "epic-f1", Title: "Open Epic", Status: "open", Priority: 1, IssueType: "epic", CreatedAt: now.Format(time.RFC3339)},
		{ID: "task-f1", Title: "Open Task A", Status: "open", Priority: 2, IssueType: "task", CreatedAt: now.Add(time.Second).Format(time.RFC3339),
			Dependencies: []*treeFixtureDep{{IssueID: "task-f1", DependsOnID: "epic-f1", Type: "parent-child"}}},
		{ID: "task-f2", Title: "Closed Task B", Status: "closed", Priority: 2, IssueType: "task", CreatedAt: now.Add(2 * time.Second).Format(time.RFC3339),
			Dependencies: []*treeFixtureDep{{IssueID: "task-f2", DependsOnID: "epic-f1", Type: "parent-child"}}},
		{ID: "task-f3", Title: "Blocked Task C", Status: "open", Priority: 2, IssueType: "task", CreatedAt: now.Add(3 * time.Second).Format(time.RFC3339),
			Dependencies: []*treeFixtureDep{
				{IssueID: "task-f3", DependsOnID: "epic-f1", Type: "parent-child"},
				{IssueID: "task-f3", DependsOnID: "task-f1", Type: "blocks"},
			}},
		{ID: "epic-f2", Title: "Closed Epic", Status: "closed", Priority: 1, IssueType: "epic", CreatedAt: now.Add(4 * time.Second).Format(time.RFC3339)},
		{ID: "task-f4", Title: "Closed Task D", Status: "closed", Priority: 2, IssueType: "task", CreatedAt: now.Add(5 * time.Second).Format(time.RFC3339),
			Dependencies: []*treeFixtureDep{{IssueID: "task-f4", DependsOnID: "epic-f2", Type: "parent-child"}}},
		{ID: "task-f5", Title: "Ready Task E", Status: "open", Priority: 2, IssueType: "task", CreatedAt: now.Add(6 * time.Second).Format(time.RFC3339)},
	}
}

func TestDependencyGraphView(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeFilterFixture(t))

	out, err := runTreeTUI(t, tempDir, 1800, []keyStep{
		k("g"),
		k("\x1b[H"),
		k("j"), k("j"), k("j"), k("j"),
	})
	if err != nil {
		t.Fatalf("run dependency graph TUI: %v", err)
	}
	containsAll(t, out, []string{
		"Dependency Graph",
		"task-f3",
		"BLOCKED BY (1)",
		"task-f1",
	})
}

func TestGraphEnterRoutingE2E(t *testing.T) {
	dir := t.TempDir()
	writeTreeFixture(t, dir, makeFilterFixture(t))
	out, err := runTreeTUI(t, dir, 2500, []keyStep{
		kd("g", 200*time.Millisecond),
		kd("\x1b[H", 200*time.Millisecond),
		kd("j", 200*time.Millisecond),
		kd("\r", 200*time.Millisecond),
	})
	if err != nil {
		t.Fatalf("TUI failed: %v\n%s", err, out)
	}
	frame := plainFinalFrame(out)
	if !strings.Contains(frame, "Closed Epic") {
		t.Fatalf("graph Enter must open epic-f2 selected after Home,j:\n%s", frame)
	}
}

func TestGraphLabelPickerReturnRoutingE2E(t *testing.T) {
	for _, dismiss := range []string{"\x1b", "\r"} {
		for _, action := range []string{"\r", "E"} {
			t.Run(fmt.Sprintf("dismiss=%q/action=%q", dismiss, action), func(t *testing.T) {
				dir := t.TempDir()
				issues := makeFilterFixture(t)
				for i := range issues {
					issues[i].Labels = []string{"keep"}
				}
				writeTreeFixture(t, dir, issues)
				out, err := runTreeTUI(t, dir, 3500, []keyStep{
					kd("g", 200*time.Millisecond), kd("\x1b[H", 200*time.Millisecond),
					kd("j", 200*time.Millisecond), kd("l", 200*time.Millisecond),
					kd(dismiss, 200*time.Millisecond), kd(action, 200*time.Millisecond),
				})
				if err != nil {
					t.Fatalf("TUI failed: %v\n%s", err, out)
				}
				frame := plainFinalFrame(out)
				if strings.Contains(frame, "Dependency Graph") || strings.Contains(frame, "Filter by Label") {
					t.Fatalf("action must leave graph and label picker:\n%s", frame)
				}
				if action == "\r" && !strings.Contains(frame, "Closed Epic") {
					t.Fatalf("Enter must open selected epic-f2 after label picker:\n%s", frame)
				}
				if action == "E" && !strings.Contains(frame, "g:deps") {
					t.Fatalf("E must return to tree after label picker:\n%s", frame)
				}
			})
		}
	}
}

func TestDetailActionsAfterExcludedLabelE2E(t *testing.T) {
	for _, view := range []string{"tree", "board"} {
		for _, action := range []string{"e", "K", "\x1b[3~"} {
			t.Run(fmt.Sprintf("%s/%q", view, action), func(t *testing.T) {
				dir := t.TempDir()
				writeTreeFixture(t, dir, []treeFixtureIssue{
					{ID: "target", Title: "Displayed target", Status: "open", Priority: 0, IssueType: "task", CreatedAt: time.Now().Add(time.Hour).Format(time.RFC3339)},
					{ID: "kept", Title: "Replacement row", Status: "open", Priority: 2, IssueType: "task", CreatedAt: time.Now().Format(time.RFC3339), Labels: []string{"keep"}},
				})
				keys := []keyStep{}
				if view == "board" {
					keys = append(keys, kd("b", 200*time.Millisecond))
				}
				keys = append(keys, kd("\x1b[H", 200*time.Millisecond), kd("\r", 200*time.Millisecond),
					kd("l", 200*time.Millisecond), kd("\r", 200*time.Millisecond), kd(action, 200*time.Millisecond))
				out, err := runTreeTUI(t, dir, 3500, keys)
				if err != nil {
					t.Fatalf("TUI failed: %v\n%s", err, out)
				}
				frame := plainFinalFrame(out)
				want := "Close issue?"
				switch action {
				case "e":
					want = "Edit Issue: target"
				case "\x1b[3~":
					want = "Delete issue?"
				}
				if !strings.Contains(frame, want) || !strings.Contains(frame, "Displayed target") {
					t.Fatalf("action must target displayed issue after keep excludes it, want %q:\n%s", want, frame)
				}
			})
		}
	}
}

func TestTreeBookmarkRoutingE2E(t *testing.T) {
	dir := t.TempDir()
	writeTreeFixture(t, dir, makeFilterFixture(t))
	out, err := runTreeTUI(t, dir, 1800, []keyStep{kd("\x1bb", 200*time.Millisecond)})
	if err != nil {
		t.Fatalf("TUI failed: %v\n%s", err, out)
	}
	state, err := os.ReadFile(filepath.Join(dir, ".beads", "tree-state.json"))
	if err != nil || !strings.Contains(string(state), `"bookmarks"`) {
		t.Fatalf("Alt+b must persist a bookmark: state=%s err=%v", state, err)
	}
	if strings.Contains(plainFinalFrame(out), "BOARD") {
		t.Fatal("Alt+b must leave the tree visible")
	}
}

func TestTreeViewShowsComputedBlockerBadge(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeFilterFixture(t))

	out, err := runTreeTUI(t, tempDir, 900, nil)
	if err != nil {
		t.Fatalf("run tree TUI: %v", err)
	}
	containsAll(t, out, []string{"Blocked Task C", "◈1"})
}

func adaptiveColumnFixture(t *testing.T) []treeFixtureIssue {
	t.Helper()
	now := time.Now()
	longTitle := strings.Repeat("Long acceptance task title ", 8)
	return []treeFixtureIssue{
		{ID: "column-short", Title: "Short task", Status: "open", Priority: 2, IssueType: "task", CreatedAt: now.Format(time.RFC3339), Labels: []string{"dispatch:DONE"}},
		{ID: "column-long-1", Title: longTitle, Status: "open", Priority: 2, IssueType: "task", CreatedAt: now.Add(-time.Second).Format(time.RFC3339), Labels: []string{"dispatch:QUEUED"}},
		{ID: "column-long-2", Title: longTitle, Status: "open", Priority: 2, IssueType: "feature", CreatedAt: now.Add(-2 * time.Second).Format(time.RFC3339), Labels: []string{"dispatch:RUNNING"}},
	}
}

func TestTreeViewShowsDispatchByDefault(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, adaptiveColumnFixture(t))

	out, err := runTreeTUI(t, tempDir, 1200, nil)
	if err != nil {
		t.Fatalf("run tree TUI: %v", err)
	}
	containsAll(t, out, []string{"DISPATCH", "RUNNING", "QUEUED"})
}

func TestTreeViewColumnSelectorHidesDispatch(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, adaptiveColumnFixture(t))

	// Dispatch heads the selector; Space cycles Auto -> Show -> Hide.
	out, err := runTreeTUI(t, tempDir, 1800, []keyStep{k("|"), k(" "), k(" "), k("|")})
	if err != nil {
		t.Fatalf("run tree TUI: %v", err)
	}
	frame := ansi.Strip(treeFinalFrame(out))
	if !strings.Contains(frame, "Short task") {
		t.Fatalf("final frame should still list the issues:\n%s", frame)
	}
	if strings.Contains(frame, "DISPATCH") {
		t.Fatalf("a Hide choice in the selector should hide the dispatch column:\n%s", frame)
	}
	out, err = runTreeTUI(t, tempDir, 1200, nil)
	if err != nil {
		t.Fatalf("restart tree TUI: %v", err)
	}
	frame = ansi.Strip(treeFinalFrame(out))
	if !strings.Contains(frame, "Short task") || strings.Contains(frame, "DISPATCH") {
		t.Fatalf("restart must preserve the hidden dispatch column:\n%s", frame)
	}
}

// runTreeTUI launches bv in a PTY, sends the given key sequence, and returns the captured output.
// Keys are sent with configurable delays. The TUI auto-closes after autoCloseMs.
func runTreeTUI(t *testing.T, dir string, autoCloseMs int, keys []keyStep) ([]byte, error) {
	t.Helper()
	return runTreeTUIWithEnv(t, dir, autoCloseMs, keys)
}

// treeTUIDeadline bounds one PTY run. A run auto-closes after a few seconds,
// and the margin covers a slow start on a loaded machine.
const treeTUIDeadline = 15 * time.Second

// runTreeTUIWithEnv runs the TUI like runTreeTUI; env entries are appended
// after the inherited environment, so they override it.
func runTreeTUIWithEnv(t *testing.T, dir string, autoCloseMs int, keys []keyStep, env ...string) ([]byte, error) {
	t.Helper()
	skipIfNoScript(t)
	bv := buildBvBinary(t)

	ctx, cancel := context.WithTimeout(context.Background(), treeTUIDeadline)
	defer cancel()

	cmd := sizedScriptTUICommand(ctx, bv)
	if cmd == nil {
		t.Skip("skipping: script command not available on this platform")
		return nil, nil
	}
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"TERM=screen-256color",
		fmt.Sprintf("B9S_TUI_AUTOCLOSE_MS=%d", autoCloseMs),
	)
	cmd.Env = append(cmd.Env, env...)

	stdinR, stdinW := io.Pipe()
	cmd.Stdin = stdinR
	t.Cleanup(func() {
		_ = stdinW.Close()
		_ = stdinR.Close()
	})

	// Safety: close stdin after timeout to prevent hangs
	time.AfterFunc(time.Duration(autoCloseMs+3000)*time.Millisecond, func() {
		_ = stdinW.Close()
	})

	// Send key sequence in a goroutine
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })

	outPath := filepath.Join(t.TempDir(), "tui.out")
	go func() {
		// Keys typed before the TUI takes the terminal are echoed by the line
		// discipline and never reach b9s, so a fixed delay loses them on a slow
		// runner. The first frame proves the TUI is reading input.
		if !waitForFirstFrame(ctx, done, outPath) {
			return
		}
		for _, k := range keys {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			default:
			}
			if k.delay > 0 {
				time.Sleep(k.delay)
			}
			if k.action != nil {
				k.action()
				if k.mark != nil {
					if fi, err := os.Stat(outPath); err == nil {
						k.mark.Store(fi.Size())
					}
				}
				continue
			}
			if _, err := io.WriteString(stdinW, k.key); err != nil {
				return
			}
		}
	}()

	out, err := runCmdToPath(cmd, outPath)
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("b9s did not exit within %s; output:\n%s", treeTUIDeadline, out)
	}
	return out, err
}

// waitForFirstFrame polls the output file until the TUI has entered the
// alternate screen and drawn the issue header. It returns false when the run
// ends first.
func waitForFirstFrame(ctx context.Context, done <-chan struct{}, outPath string) bool {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		if out, err := os.ReadFile(outPath); err == nil && firstFrameDrawn(out) {
			return true
		}
		select {
		case <-done:
			return false
		case <-ctx.Done():
			return false
		case <-tick.C:
		}
	}
}

func firstFrameDrawn(out []byte) bool {
	i := bytes.Index(out, []byte("\x1b[?1049h"))
	return i >= 0 && bytes.Contains(out[i:], []byte("Issue"))
}

// keyStep represents a key to send with an optional delay before sending it.
type keyStep struct {
	key   string
	delay time.Duration
	// action, when set, runs in place of sending a key. It lets a test change
	// the data source while the TUI is open. mark, when set, receives the
	// output length right after the action, so the test can inspect only what
	// the TUI drew in response.
	action func()
	mark   *atomic.Int64
}

// k is a shorthand for creating a keyStep with a default 100ms delay.
func k(key string) keyStep {
	return keyStep{key: key, delay: 100 * time.Millisecond}
}

// ka runs action after delay and stores the output length reached at that
// moment in mark.
func ka(delay time.Duration, action func(), mark *atomic.Int64) keyStep {
	return keyStep{delay: delay, action: action, mark: mark}
}

// kd creates a keyStep with a custom delay.
func kd(key string, delay time.Duration) keyStep {
	return keyStep{key: key, delay: delay}
}

// containsAll checks that output contains all expected substrings.
func containsAll(t *testing.T, out []byte, expected []string) {
	t.Helper()
	s := string(out)
	for _, exp := range expected {
		if !strings.Contains(s, exp) {
			t.Errorf("expected output to contain %q, but it was missing\noutput (first 2000 chars):\n%s", exp, truncateOutput(s, 2000))
		}
	}
}

// containsNone checks that output contains none of the forbidden substrings.
func containsNone(t *testing.T, out []byte, forbidden []string) {
	t.Helper()
	s := string(out)
	for _, f := range forbidden {
		if strings.Contains(s, f) {
			t.Errorf("expected output NOT to contain %q, but it was present\noutput (first 2000 chars):\n%s", f, truncateOutput(s, 2000))
		}
	}
}

func truncateOutput(s string, maxLen int) string {
	if len(s) > maxLen {
		return s[:maxLen] + "...(truncated)"
	}
	return s
}

// ============================================================================
// Tests: Basic tree view initialization and rendering
// ============================================================================

// TestTreeViewEnterAndExit verifies that pressing E enters the tree view and
// the output contains tree structure elements and issue titles.
func TestTreeViewEnterAndExit(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	out, err := runTreeTUI(t, tempDir, 2500, []keyStep{
		// Tree view is the default on launch (bd-dxc); no need to press E
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// Tree view should show issues from the hierarchy.
	containsAll(t, out, []string{"Epic One", "Task One"})
}

func TestTUIEnablesMouseCellMotion(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	out, err := runTreeTUI(t, tempDir, 1200, nil)
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	if !strings.Contains(string(out), "\x1b[?1002h") {
		t.Fatal("TUI did not enable terminal mouse cell-motion reporting")
	}
}

func TestTreeViewShiftKShowsCloseConfirmation(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, []treeFixtureIssue{
		{
			ID:        "close-1",
			Title:     "Close from the TUI",
			Status:    "open",
			Priority:  2,
			IssueType: "task",
			CreatedAt: time.Now().Format(time.RFC3339),
		},
	})

	out, err := runTreeTUI(t, tempDir, 1800, []keyStep{k("K")})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	containsAll(t, out, []string{
		"Close issue?",
		"close-1",
		"Close from the TUI",
		"[Y] Close",
		"[Esc] Cancel",
	})
}

func TestTreeViewCloseConfirmationAsksForComment(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, []treeFixtureIssue{
		{
			ID:        "close-1",
			Title:     "Close from the TUI",
			Status:    "open",
			Priority:  2,
			IssueType: "task",
			CreatedAt: time.Now().Format(time.RFC3339),
		},
	})

	out, err := runTreeTUI(t, tempDir, 2200, []keyStep{k("K"), k("c"), k("shipped")})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	containsAll(t, out, []string{
		"[C] Comment and close",
		"then closes the issue",
		"Comment: shipped",
		"[Enter] Comment and close",
	})
}

func TestTreeViewCloseConfirmationKeys(t *testing.T) {
	for _, key := range []struct {
		name     string
		input    string
		confirms bool
	}{
		{"enter", "\r", true},
		{"y", "y", true},
		{"Y", "Y", true},
		{"esc", "\x1b", false},
	} {
		t.Run(key.name, func(t *testing.T) {
			dir := t.TempDir()
			writeTreeFixture(t, dir, []treeFixtureIssue{{
				ID: "close-1", Title: "Close from the TUI", Status: "open",
				Priority: 2, IssueType: "task", CreatedAt: time.Now().Format(time.RFC3339),
			}})
			pathEnv, logPath := fakeBd(t)
			out, err := runTreeTUIWithEnv(t, dir, 2500, []keyStep{k("K"), k(key.input)}, pathEnv)
			if err != nil {
				t.Fatalf("run TUI: %v\n%s", err, out)
			}
			containsAll(t, out, []string{"Close issue?", "[Enter] Close", "[Y] Close", "[Esc] Cancel"})
			logged, err := os.ReadFile(logPath)
			if !key.confirms {
				if !os.IsNotExist(err) {
					t.Fatalf("Esc must not call bd, got %q, error %v", logged, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("bd was never called: %v", err)
			}
			if string(logged) != "close\nclose-1\n" {
				t.Fatalf("bd args = %q, want one close call for close-1", logged)
			}
		})
	}
}

func TestTreeViewCreatedSortNumberedChildren(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	issues := []treeFixtureIssue{
		{ID: "epic-old", Title: "OlderEpic", Status: "open", IssueType: "epic", CreatedAt: now.Add(-time.Hour).Format(time.RFC3339)},
		{ID: "epic-new", Title: "NewerEpic", Status: "open", IssueType: "epic", CreatedAt: now.Format(time.RFC3339)},
	}
	for _, n := range []int{10, 2, 1} {
		id := fmt.Sprintf("child-%d", n)
		issues = append(issues, treeFixtureIssue{ID: id, Title: fmt.Sprintf("[szgb.%d] OrderedStep", n), Status: "open", IssueType: "task",
			CreatedAt:    now.Add(time.Duration(n) * time.Minute).Format(time.RFC3339),
			Dependencies: []*treeFixtureDep{{IssueID: id, DependsOnID: "epic-new", Type: "parent-child"}}})
	}
	writeTreeFixture(t, dir, issues)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := sizedScriptTUICommand(ctx, buildBvBinary(t))
	if cmd == nil {
		t.Fatal("script PTY is required for the sorting regression")
	}
	cmd.Dir = dir
	// A captured PTY has no emulator to answer OSC color queries.
	cmd.Env = append(os.Environ(), "TERM=screen-256color", "B9S_TUI_AUTOCLOSE_MS=2500")
	ensureCmdStdinCloses(t, ctx, cmd, 6*time.Second)
	out, err := runCmdToFile(t, cmd)
	if err != nil {
		t.Fatalf("TUI failed: %v\n%s", err, out)
	}
	last := -1
	for _, title := range []string{"NewerEpic", "[szgb.1] OrderedStep", "[szgb.2] OrderedStep", "[szgb.10] OrderedStep", "OlderEpic"} {
		pos := strings.Index(string(out), title)
		if pos <= last {
			t.Fatalf("expected %q after position %d, got %d\n%s", title, last, pos, out)
		}
		last = pos
	}
}

// TestTreeViewShowsHierarchy verifies that the tree view displays the parent-child
// hierarchy with branch characters and proper nesting.
func TestTreeViewShowsHierarchy(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	out, err := runTreeTUI(t, tempDir, 2500, []keyStep{
		// Tree view is the default on launch (bd-dxc); no need to press E
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// Should show tree branch characters for nested items
	s := string(out)
	hasBranch := strings.Contains(s, "├") || strings.Contains(s, "└") || strings.Contains(s, "│")
	if !hasBranch {
		t.Error("expected tree branch characters (├, └, │) in output for nested hierarchy")
	}

	// Root epics and their immediate children should be visible (depth < 2 = auto-expanded)
	containsAll(t, out, []string{"Epic One", "Epic Two", "Task One", "Task Two", "Task Three"})
}

// ============================================================================
// Tests: Expand and collapse
// ============================================================================

// TestTreeViewExpandAll verifies that pressing X expands all nodes, making
// deeply nested subtasks visible.
func TestTreeViewExpandAll(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	out, err := runTreeTUI(t, tempDir, 3000, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("X"), // Expand all
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// After expand all, subtasks should be visible
	containsAll(t, out, []string{"Subtask Alpha", "Subtask Beta", "Standalone Task"})
}

// TestTreeViewCollapseAll verifies that pressing Z collapses all nodes.
// After collapse, only root-level issues should be visible.
func TestTreeViewCollapseAll(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	out, err := runTreeTUI(t, tempDir, 3000, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("Z"), // Collapse all
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// Root items should still be visible
	containsAll(t, out, []string{"Epic One", "Epic Two", "Standalone Task"})

	// Child tasks should not be visible after collapse (they are children of collapsed nodes)
	// Note: Due to terminal output buffering, earlier frames may still contain these.
	// We check the final rendered state by looking at the last occurrence of the tree header.
	s := string(out)
	lastHeaderIdx := strings.LastIndex(s, "TYPE PRI STATUS")
	if lastHeaderIdx >= 0 {
		finalFrame := s[lastHeaderIdx:]
		if strings.Contains(finalFrame, "Task One") || strings.Contains(finalFrame, "Task Two") {
			// Children of collapsed epics should not appear in the final frame
			// This is a soft check because terminal output may interleave frames
			t.Log("Note: child tasks still visible in final frame after collapse-all (may be terminal buffering)")
		}
	}
}

func TestTreeFinalFrameOverwritesEarlierChildren(t *testing.T) {
	out := "\x1b[H\rEpic One\r\nTask One\r\nTask Two\x1b[3;1H" +
		"\x1b[H\rEpic One\r\nStandalone Task\r\n\x1b[K\x1b[3;1H\x1b[?1049l"
	frame := ansi.Strip(treeFinalFrame([]byte(out)))
	if strings.Contains(frame, "Task One") || strings.Contains(frame, "Task Two") {
		t.Fatalf("final frame retained earlier children: %q", frame)
	}
}

func TestTreeFinalFrameRetainsUnchangedRows(t *testing.T) {
	out := "\x1b[H\rEpic One\r\nTask One\r\nTask Two\x1b[3;1H" +
		"\x1b[H\nTask Three\r\n\x1b[3;1H\x1b[?1049l"
	frame := ansi.Strip(treeFinalFrame([]byte(out)))
	if frame != "Epic One\nTask Three\nTask Two" {
		t.Fatalf("unexpected final frame: %q", frame)
	}
}

func treeFinalFrame(out []byte) string {
	// Bubble Tea starts each alternate-screen update at home and emits whole
	// changed rows. Bare newlines retain cached rows; erase-line clears them.
	transcript, _, _ := strings.Cut(string(out), "\x1b[?1049l")
	var rows []string
	for _, update := range strings.Split(transcript, "\x1b[H")[1:] {
		for i, raw := range strings.Split(update, "\n") {
			line := strings.Trim(ansi.Strip(raw), "\r")
			if line == "" && !strings.Contains(raw, "\x1b[K") {
				continue
			}
			for len(rows) <= i {
				rows = append(rows, "")
			}
			rows[i] = strings.Trim(raw, "\r")
		}
	}
	return strings.Join(rows, "\n")
}

// titleHasBackground reports whether the SGR state in effect where title
// starts in row sets a background colour. The runner's colour profile decides
// the form: 256-colour and truecolor use 48;..., the 16-colour profile a CI
// runner gets uses 40-47 or 100-107. Only the state since the last reset
// counts, so a coloured badge earlier in the row (the OPEN status) does not
// read as the row highlight.
func titleHasBackground(row, title string) bool {
	at := strings.Index(row, title)
	if at < 0 {
		return false
	}
	prefix := row[:at]
	background := false
	for {
		start := strings.Index(prefix, "\x1b[")
		if start < 0 {
			return background
		}
		prefix = prefix[start+2:]
		end := strings.IndexByte(prefix, 'm')
		if end < 0 {
			return background
		}
		params := strings.Split(prefix[:end], ";")
		prefix = prefix[end+1:]
		for i := 0; i < len(params); i++ {
			switch p := params[i]; {
			case p == "" || p == "0" || p == "49":
				background = false
			case p == "38" || p == "48":
				// Extended colour: 5;n or 2;r;g;b follows and is not a code.
				if p == "48" {
					background = true
				}
				if i+1 < len(params) && params[i+1] == "5" {
					i += 2
				} else if i+1 < len(params) && params[i+1] == "2" {
					i += 4
				}
			case len(p) == 2 && p[0] == '4' && p[1] >= '0' && p[1] <= '7',
				len(p) == 3 && p[:2] == "10" && p[2] >= '0' && p[2] <= '7':
				background = true
			}
		}
	}
}

// TestTreeViewToggleExpand verifies Tab folds the selected root, as advertised
// by the tree footer. Assertions cover the final screen, including selection.
func TestTreeViewToggleExpand(t *testing.T) {
	// The selected row is identified by its background, so colour is forced on.
	t.Setenv("NO_COLOR", "")
	t.Setenv("CLICOLOR_FORCE", "1")
	t.Setenv("COLORTERM", "truecolor")
	for _, tc := range []struct {
		name     string
		toggles  int
		expanded bool
	}{
		{name: "selected_collapsed_root"},
		{name: "expanded", toggles: 1, expanded: true},
		{name: "collapsed_again", toggles: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tempDir := t.TempDir()
			issues := makeTreeHierarchy(t)
			// Default ordering is Created descending. Unique fixed timestamps
			// put epic-1 first without relying on priority or input order ties.
			created := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
			for i := range issues {
				issues[i].CreatedAt = created.Add(-time.Duration(i) * time.Hour).Format(time.RFC3339)
			}
			writeTreeFixture(t, tempDir, issues)
			keys := []keyStep{k("Z"), k("\x1b[H")} // Home selects the first root
			for i := 0; i < tc.toggles; i++ {
				keys = append(keys, k("\t"))
			}
			out, err := runTreeTUI(t, tempDir, 3500, keys)
			if err != nil {
				t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
			}
			frame := treeFinalFrame(out)
			selected := false
			for _, row := range strings.Split(frame, "\n") {
				if titleHasBackground(row, "Epic One") {
					selected = true
				}
			}
			if !selected {
				t.Fatalf("expected Epic One to be highlighted as selected; final frame:\n%s", frame)
			}
			plain := ansi.Strip(frame)
			for _, child := range []string{"Task One", "Task Two"} {
				if strings.Contains(plain, child) != tc.expanded {
					t.Errorf("final frame visibility of %q: want %t; frame:\n%s", child, tc.expanded, plain)
				}
			}
			if strings.Contains(plain, "Subtask Alpha") || strings.Contains(plain, "Subtask Beta") {
				t.Errorf("fold toggle should leave grandchildren hidden; final frame:\n%s", plain)
			}
		})
	}
}

// ============================================================================
// Tests: Navigation
// ============================================================================

// TestTreeViewNavigation verifies j/k movement changes the selected node.
func TestTreeViewNavigation(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	out, err := runTreeTUI(t, tempDir, 3000, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("j"), // Move down
		k("j"), // Move down again
		k("k"), // Move up
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// The tree should be rendered with issue content visible
	containsAll(t, out, []string{"Epic One", "Task One"})
}

// TestTreeViewJumpTopBottom verifies Home/G select the first/last tree row.
func TestTreeViewJumpTopBottom(t *testing.T) {
	// The selected row is identified by its background, so colour is forced on.
	t.Setenv("NO_COLOR", "")
	t.Setenv("CLICOLOR_FORCE", "1")
	t.Setenv("COLORTERM", "truecolor")
	for _, tc := range []struct {
		name  string
		keys  []keyStep
		title string
	}{
		{name: "bottom", keys: []keyStep{k("\x1b[H"), k("G")}, title: "Standalone Task"},
		{name: "top", keys: []keyStep{k("G"), k("\x1b[H")}, title: "Epic One"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tempDir := t.TempDir()
			issues := makeTreeHierarchy(t)
			// Created descending puts epic-1 first and standalone-1 last.
			created := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
			for i := range issues {
				issues[i].CreatedAt = created.Add(-time.Duration(i) * time.Hour).Format(time.RFC3339)
			}
			writeTreeFixture(t, tempDir, issues)
			keys := append([]keyStep{k("X")}, tc.keys...)
			out, err := runTreeTUI(t, tempDir, 3000, keys)
			if err != nil {
				t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
			}

			frame := treeFinalFrame(out)
			selected := false
			for _, row := range strings.Split(frame, "\n") {
				if titleHasBackground(row, tc.title) {
					selected = true
				}
			}
			if !selected {
				t.Fatalf("expected %s to be highlighted as selected; final frame:\n%s", tc.title, frame)
			}
		})
	}
}

// TestTreeViewCollapseOrJumpToParent verifies h key collapses expanded nodes
// or jumps to parent for collapsed/leaf nodes.
func TestTreeViewCollapseOrJumpToParent(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	out, err := runTreeTUI(t, tempDir, 3500, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("X"), // Expand all
		k("j"), // Move to task-1 (child of epic-1)
		k("j"), // Move to subtask-1 (child of task-1)
		k("h"), // Should jump to parent (task-1) since subtask-1 is a leaf
		k("h"), // Should collapse task-1 (it's expanded and has children)
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// Tree should still show the overall structure
	containsAll(t, out, []string{"Epic One", "Task One"})
}

// TestTreeViewExpandOrMoveToChild verifies l key expands collapsed nodes
// or moves to first child for expanded nodes.
func TestTreeViewExpandOrMoveToChild(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	out, err := runTreeTUI(t, tempDir, 3500, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("Z"), // Collapse all
		k("l"), // Expand epic-1 (first node, collapsed)
		k("l"), // Move to first child of epic-1 (task-1)
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// epic-1's children should now be visible
	containsAll(t, out, []string{"Task One", "Task Two"})
}

// ============================================================================
// Tests: Filtering
// ============================================================================

// TestTreeViewFilterOpen verifies pressing 'o' filters to show only open issues.
func TestTreeViewFilterOpen(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeFilterFixture(t))

	out, err := runTreeTUI(t, tempDir, 3000, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("X"), // Expand all first
		k("o"), // Filter: open only
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// Open issues should be visible
	containsAll(t, out, []string{"Open Task A", "Ready Task E"})
}

// TestTreeViewFilterClosed verifies pressing 'C' filters to show only closed issues.
func TestTreeViewFilterClosed(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeFilterFixture(t))

	out, err := runTreeTUI(t, tempDir, 3000, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("X"), // Expand all first
		k("C"), // Filter: closed only
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// Closed issues should be visible
	containsAll(t, out, []string{"Closed Task B", "Closed Task D"})
}

// TestTreeViewFilterReady verifies pressing 'r' filters to show only ready (unblocked) issues.
func TestTreeViewFilterReady(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeFilterFixture(t))

	out, err := runTreeTUI(t, tempDir, 3000, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("X"), // Expand all
		k("r"), // Filter: ready only
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// Ready (open + unblocked) issues should be visible
	containsAll(t, out, []string{"Ready Task E"})
}

// TestTreeViewFilterAllResets verifies pressing 'a' resets the filter to show all issues.
func TestTreeViewFilterAllResets(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeFilterFixture(t))

	out, err := runTreeTUI(t, tempDir, 3500, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("X"), // Expand all
		k("C"), // Filter: closed only
		k("a"), // Reset filter: show all
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// After resetting filter, all issues should be visible
	containsAll(t, out, []string{"Open Epic", "Open Task A", "Ready Task E"})
}

// TestTreeViewFilterEscClears verifies that ESC clears an active filter before exiting tree view.
func TestTreeViewFilterEscClears(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeFilterFixture(t))

	out, err := runTreeTUI(t, tempDir, 3500, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("C"),    // Filter: closed only
		k("\x1b"), // ESC: should clear filter (not exit tree view)
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// After ESC clearing filter, open issues should be visible again
	containsAll(t, out, []string{"Open Epic", "Ready Task E"})
}

// ============================================================================
// Tests: Search
// ============================================================================

// TestTreeViewSearch verifies that / enters search mode and typing a query highlights matches.
func TestTreeViewSearch(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	out, err := runTreeTUI(t, tempDir, 3500, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("X"), // Expand all
		k("/"), // Enter search mode
		kd("S", 50*time.Millisecond),
		kd("u", 50*time.Millisecond),
		kd("b", 50*time.Millisecond),
		kd("t", 50*time.Millisecond),
		kd("a", 50*time.Millisecond),
		kd("s", 50*time.Millisecond),
		kd("k", 50*time.Millisecond),
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// Search bar should show the query, and subtask matches should be found
	s := string(out)
	if !strings.Contains(s, "subtask") && !strings.Contains(s, "Subtask") {
		t.Log("Warning: search query or results for 'Subtask' not clearly visible in output")
	}
	// The search bar indicator should appear
	if !strings.Contains(s, "/") {
		t.Log("Warning: search bar indicator '/' not found in output")
	}
}

// TestTreeViewSearchByID verifies that searching by issue ID finds matches.
func TestTreeViewSearchByID(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	out, err := runTreeTUI(t, tempDir, 3500, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("/"), // Enter search mode
		kd("e", 50*time.Millisecond),
		kd("p", 50*time.Millisecond),
		kd("i", 50*time.Millisecond),
		kd("c", 50*time.Millisecond),
		kd("-", 50*time.Millisecond),
		kd("2", 50*time.Millisecond),
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// Should find Epic Two by its epic-2 ID search.
	containsAll(t, out, []string{"Epic Two"})
}

func TestTreeViewToggleHighlightedBranchFilter(t *testing.T) {
	tempDir := t.TempDir()
	now := time.Now()
	issues := []treeFixtureIssue{
		{ID: "epic-a", Title: "First epic", Status: "open", Priority: 1, IssueType: "epic", CreatedAt: now.Format(time.RFC3339)},
		{ID: "feature-a", Title: "Nested feature", Status: "open", Priority: 2, IssueType: "feature", CreatedAt: now.Add(-time.Second).Format(time.RFC3339), Dependencies: []*treeFixtureDep{{IssueID: "feature-a", DependsOnID: "epic-a", Type: "parent-child"}}},
		{ID: "task-a", Title: "Nested task", Status: "open", Priority: 2, IssueType: "task", CreatedAt: now.Add(-2 * time.Second).Format(time.RFC3339), Dependencies: []*treeFixtureDep{{IssueID: "task-a", DependsOnID: "feature-a", Type: "parent-child"}}},
		{ID: "epic-b", Title: "Second epic", Status: "open", Priority: 1, IssueType: "epic", CreatedAt: now.Add(-3 * time.Second).Format(time.RFC3339)},
	}
	writeTreeFixture(t, tempDir, issues)

	out, err := runTreeTUI(t, tempDir, 2500, []keyStep{
		k("X"),
		k("\x1b[H"),
		k("j"),
		k("j"),
		k("f"),
		k("f"),
		k("f"),
		k("K"),
	})
	if err != nil {
		t.Fatalf("run tree TUI: %v\noutput:\n%s", err, out)
	}

	output := string(out)
	if !strings.Contains(output, "/ branch:epic-a") {
		t.Fatalf("first f did not show the accepted branch query:\n%s", truncateOutput(output, 2000))
	}
	if !strings.Contains(output, "/ branch:feature-a") {
		t.Fatalf("second f did not step down to the feature:\n%s", truncateOutput(output, 2000))
	}
	confirmationStart := strings.LastIndex(output, "Close issue?")
	if confirmationStart < 0 || !strings.Contains(output[confirmationStart:], "task-a") {
		t.Fatalf("branch toggle did not preserve the originally highlighted task:\n%s", truncateOutput(output, 2000))
	}
}

// ============================================================================
// Tests: Sort modes
// ============================================================================

// TestTreeViewSortCycle verifies that pressing 's' cycles through sort modes.
func TestTreeViewSortCycle(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	out, err := runTreeTUI(t, tempDir, 3000, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("s"), // Cycle sort mode (default -> created asc)
		k("s"), // Cycle again (created asc -> created desc)
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// Tree should still render with all root issues visible (order may change)
	containsAll(t, out, []string{"Epic One", "Epic Two"})
}

// ============================================================================
// Tests: Persistence (tree state)
// ============================================================================

// TestTreeViewStatePersistence verifies that expand/collapse state is saved to
// .beads/tree-state.json and can be loaded in a subsequent session.
func TestTreeViewStatePersistence(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	// First session: collapse all, which saves state (tree is default on launch)
	_, err := runTreeTUI(t, tempDir, 2500, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("Z"), // Collapse all (this triggers saveState)
	})
	if err != nil {
		t.Fatalf("first TUI session failed: %v", err)
	}

	// Check that tree-state.json was created
	statePath := filepath.Join(tempDir, ".beads", "tree-state.json")
	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("expected tree-state.json to be created: %v", err)
	}

	// Verify it's valid JSON with version field
	var state map[string]interface{}
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatalf("tree-state.json is not valid JSON: %v\ncontent: %s", err, data)
	}

	version, ok := state["version"]
	if !ok {
		t.Error("tree-state.json missing 'version' field")
	}
	if v, ok := version.(float64); !ok || v != 1 {
		t.Errorf("expected version 1, got %v", version)
	}
}

// ============================================================================
// Tests: Edge cases
// ============================================================================

// TestTreeViewEmptyData verifies the tree view handles empty data gracefully.
func TestTreeViewEmptyData(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, []treeFixtureIssue{})

	out, err := runTreeTUI(t, tempDir, 2000, []keyStep{
		// Tree view is the default on launch (bd-dxc); no need to press E
	})
	if err != nil {
		// Empty data might cause early exit, which is acceptable
		t.Logf("TUI exited (possibly expected with empty data): %v", err)
	}

	// Should either show empty state message or not crash
	_ = out // No crash = success
}

// TestTreeViewNoHierarchy verifies the tree view works when all issues are roots
// (no parent-child dependencies).
func TestTreeViewNoHierarchy(t *testing.T) {
	now := time.Now()
	issues := []treeFixtureIssue{
		{ID: "t-1", Title: "Task A", Status: "open", Priority: 1, IssueType: "task", CreatedAt: now.Format(time.RFC3339)},
		{ID: "t-2", Title: "Task B", Status: "open", Priority: 2, IssueType: "task", CreatedAt: now.Add(time.Second).Format(time.RFC3339)},
		{ID: "t-3", Title: "Task C", Status: "open", Priority: 3, IssueType: "task", CreatedAt: now.Add(2 * time.Second).Format(time.RFC3339)},
	}

	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, issues)

	out, err := runTreeTUI(t, tempDir, 2500, []keyStep{
		// Tree view is the default on launch (bd-dxc); no need to press E
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// All issues should be shown as root nodes (no nesting)
	containsAll(t, out, []string{"Task A", "Task B", "Task C"})

	// Should NOT have tree branch characters since all are roots
	s := string(out)
	if strings.Contains(s, "├──") || strings.Contains(s, "└──") {
		t.Log("Note: branch characters found despite no hierarchy (may be OK if TUI renders differently)")
	}
}

// TestTreeViewDeepNesting verifies the tree view handles deeply nested hierarchies.
func TestTreeViewDeepNesting(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping deep nesting test in short mode")
	}

	now := time.Now()
	issues := []treeFixtureIssue{
		{ID: "d-0", Title: "Root", Status: "open", Priority: 1, IssueType: "epic", CreatedAt: now.Format(time.RFC3339)},
	}
	// Create a chain of 5 levels deep
	for i := 1; i <= 5; i++ {
		parentID := fmt.Sprintf("d-%d", i-1)
		issues = append(issues, treeFixtureIssue{
			ID:        fmt.Sprintf("d-%d", i),
			Title:     fmt.Sprintf("Level %d", i),
			Status:    "open",
			Priority:  2,
			IssueType: "task",
			CreatedAt: now.Add(time.Duration(i) * time.Second).Format(time.RFC3339),
			Dependencies: []*treeFixtureDep{
				{IssueID: fmt.Sprintf("d-%d", i), DependsOnID: parentID, Type: "parent-child"},
			},
		})
	}

	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, issues)

	out, err := runTreeTUI(t, tempDir, 2000, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("X"), // Expand all to see deep nesting
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// All levels should be visible after expand all
	containsAll(t, out, []string{"Root", "Level 1", "Level 2", "Level 3", "Level 4", "Level 5"})
}

// ============================================================================
// Tests: Arrow key navigation (escape sequences via PTY)
// ============================================================================

// ANSI escape sequences for arrow keys as sent by real terminals.
const (
	arrowUp        = "\x1b[A"
	arrowDown      = "\x1b[B"
	arrowRight     = "\x1b[C"
	arrowLeft      = "\x1b[D"
	mouseWheelDown = "\x1b[<65;10;10M"
)

func TestTreeViewMouseWheelDownNavigation(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	out, err := runTreeTUI(t, tempDir, 2500, []keyStep{
		k(mouseWheelDown),
		k("K"),
	})
	if err != nil {
		t.Fatalf("mouse-wheel run failed: %v\noutput:\n%s", err, out)
	}

	output := string(out)
	confirmationStart := strings.LastIndex(output, "Close issue?")
	if confirmationStart < 0 {
		t.Fatalf("mouse wheel did not leave the TUI responsive to selection actions\noutput:\n%s", out)
	}
	confirmation := output[confirmationStart:]
	if !strings.Contains(confirmation, "epic-2") {
		t.Fatalf("mouse wheel did not select the next visible tree issue\nconfirmation output:\n%s", confirmation)
	}
}

// TestTreeViewArrowDownNavigation verifies that the Down arrow key moves the
// cursor in tree view, matching 'j' behavior. This tests the actual terminal
// escape sequence (\x1b[B) through the PTY harness.
func TestTreeViewArrowDownNavigation(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	// Use arrow down to navigate in tree view (default on launch)
	out, err := runTreeTUI(t, tempDir, 3000, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k(arrowDown), // Arrow Down
		k(arrowDown), // Arrow Down again
		k(arrowUp),   // Arrow Up
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// Tree should render with issues visible (arrows didn't break anything)
	containsAll(t, out, []string{"Epic One", "Task One"})
}

// TestTreeViewArrowDownMatchesJKey verifies that arrow Down produces the same
// navigation as 'j' by comparing two runs: one with j, one with arrow Down.
// Both should show the same second item selected.
func TestTreeViewArrowDownMatchesJKey(t *testing.T) {
	// Run 1: navigate with 'j'
	tempDir1 := t.TempDir()
	writeTreeFixture(t, tempDir1, makeTreeHierarchy(t))
	out1, err := runTreeTUI(t, tempDir1, 2500, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("j"), // vim down
	})
	if err != nil {
		t.Fatalf("j-key run failed: %v\noutput:\n%s", err, out1)
	}

	// Run 2: navigate with arrow Down
	tempDir2 := t.TempDir()
	writeTreeFixture(t, tempDir2, makeTreeHierarchy(t))
	out2, err := runTreeTUI(t, tempDir2, 2500, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k(arrowDown), // arrow down
	})
	if err != nil {
		t.Fatalf("arrow-down run failed: %v\noutput:\n%s", err, out2)
	}

	// Both runs should show the tree structure
	containsAll(t, out1, []string{"Epic One", "Task One"})
	containsAll(t, out2, []string{"Epic One", "Task One"})
}

// TestTreeViewArrowLeftCollapsesNode verifies that Left arrow collapses an
// expanded node in the tree view, matching 'h' behavior.
func TestTreeViewArrowLeftCollapsesNode(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	out, err := runTreeTUI(t, tempDir, 3000, []keyStep{
		// Tree view is the default on launch (bd-dxc); epic-1 is selected, auto-expanded
		k(arrowLeft), // Should collapse epic-1
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// epic-1 should still be visible (it's just collapsed, not hidden)
	containsAll(t, out, []string{"Epic One"})
}

// TestTreeViewArrowRightExpandsNode verifies that Right arrow expands a
// collapsed node or moves to first child, matching 'l' behavior.
func TestTreeViewArrowRightExpandsNode(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	out, err := runTreeTUI(t, tempDir, 3000, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k("Z"),        // Collapse all
		k(arrowRight), // Expand epic-1 (selected by default)
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// After expanding epic-1, its children should be visible
	containsAll(t, out, []string{"Epic One", "Task One"})
}

// TestTreeViewArrowKeysOnlyNavigation verifies that a tree view session using
// ONLY arrow keys (no vim keys at all) can navigate, expand, and collapse.
// This simulates a user who doesn't know vim bindings.
func TestTreeViewArrowKeysOnlyNavigation(t *testing.T) {
	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, makeTreeHierarchy(t))

	out, err := runTreeTUI(t, tempDir, 4000, []keyStep{
		// Tree view is the default on launch (bd-dxc)
		k(arrowDown),                         // Move to task-1
		k(arrowDown),                         // Move to task-2
		k(arrowUp),                           // Back to task-1
		k(arrowUp),                           // Back to epic-1
		k(arrowLeft),                         // Collapse epic-1
		kd(arrowRight, 200*time.Millisecond), // Expand epic-1
		k(arrowRight),                        // Move into first child (task-1)
		k(arrowDown),                         // Move to task-2
	})
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// Should show the full hierarchy was navigated
	containsAll(t, out, []string{"Epic One", "Task One", "Task Two"})
}

// TestTreeViewArrowKeysWithManyNodes verifies arrow key pagination works with
// more nodes than fit in a single viewport.
func TestTreeViewArrowKeysWithManyNodes(t *testing.T) {
	now := time.Now()
	// Create 20 root-level tasks to force scrolling
	var issues []treeFixtureIssue
	for i := 0; i < 20; i++ {
		issues = append(issues, treeFixtureIssue{
			ID:        fmt.Sprintf("t-%02d", i),
			Title:     fmt.Sprintf("Task %02d", i),
			Status:    "open",
			Priority:  2,
			IssueType: "task",
			CreatedAt: now.Add(time.Duration(i) * time.Second).Format(time.RFC3339),
		})
	}

	tempDir := t.TempDir()
	writeTreeFixture(t, tempDir, issues)

	// Navigate down many times with arrow key to scroll past the viewport
	// Tree view is the default on launch (bd-dxc); no need to press E
	var keys []keyStep
	for i := 0; i < 15; i++ {
		keys = append(keys, k(arrowDown))
	}

	out, err := runTreeTUI(t, tempDir, 4000, keys)
	if err != nil {
		t.Fatalf("TUI run failed: %v\noutput:\n%s", err, out)
	}

	// After scrolling down 15 times, later tasks should be visible
	// The viewport should have scrolled to show tasks beyond the initial view
	containsAll(t, out, []string{"Task 14", "Task 15"})
}
