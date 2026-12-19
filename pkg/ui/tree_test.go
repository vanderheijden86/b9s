package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/vanderheijden86/b9s/pkg/config"
	"github.com/vanderheijden86/b9s/pkg/model"
)

// testTheme returns a minimal Theme for testing.
func testTheme() Theme {
	return DefaultTheme(lipgloss.NewRenderer(nil))
}

// stripANSI removes ANSI escape sequences for plain-text column comparison.
var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

func stripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

func newTreeTestTheme() Theme {
	return DefaultTheme(lipgloss.NewRenderer(nil))
}

func TestColumnPickerReportsSaveFailure(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := NewModel(nil, "").WithConfig(config.DefaultConfig(), "", "")
	if err := os.MkdirAll(config.ConfigPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	m.tree.OpenColumnPopup()
	m = m.handleTreeKeys(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.statusIsError || !strings.Contains(m.statusMsg, "Saving columns:") {
		t.Fatalf("save failure must be visible: %q (error=%v)", m.statusMsg, m.statusIsError)
	}
}

func TestColumnPickerPersistsPreferenceAcrossRestart(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := config.ConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# Keep this comment\ncustom: preserved\nui:\n  sort:\n    field: title\n  columns:\n    updated: show\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(nil, "").WithConfig(cfg, "", "")
	m.tree.OpenColumnPopup()
	m = m.handleTreeKeys(tea.KeyMsg{Type: tea.KeyEnter})
	m = m.handleTreeKeys(tea.KeyMsg{Type: tea.KeyEnter})
	cfg, err = config.Load()
	if err != nil {
		t.Fatal(err)
	}
	restarted := NewModel(nil, "").WithConfig(cfg, "", "")
	if got := restarted.tree.ColumnPreference(TreeColumnDispatch); got != ColumnHide {
		t.Fatalf("dispatch = %v, want Hide", got)
	}
	if got := restarted.tree.ColumnPreference(TreeColumnUpdated); got != ColumnShow {
		t.Fatalf("updated = %v, want Show", got)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# Keep this comment", "custom: preserved", "field: title"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("config lost %q: %s", want, data)
		}
	}
}

func TestTreeViewRemovesTerminalControlPayloads(t *testing.T) {
	issue := model.Issue{
		ID:        "bd-1\x1b[2J",
		Title:     "safe\x1b]52;c;YXR0YWNr\x07title",
		Status:    model.StatusOpen,
		IssueType: model.TypeTask,
		Labels:    []string{"dispatch:stage:\u009b31mbad"},
	}
	tree := NewTreeModel(newTreeTestTheme())
	tree.SetSize(120, 20)
	tree.Build([]model.Issue{issue})
	out := tree.View()
	for _, forbidden := range []string{"\x1b]52", "YXR0YWNr", "[2J", "[31m"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("tree retained terminal control payload %q: %q", forbidden, out)
		}
	}
}

func TestTreeAncillaryViewsRemoveTerminalControlPayloads(t *testing.T) {
	parent := model.Issue{ID: "bd-parent\x1b[2J", Title: "parent\x1b]52;c;YXR0YWNr\x07", Status: model.StatusOpen, IssueType: model.TypeEpic}
	child := model.Issue{
		ID: "bd-child", Title: "child", Status: model.StatusOpen, IssueType: model.TypeTask,
		Dependencies: []*model.Dependency{{IssueID: "bd-child", DependsOnID: parent.ID, Type: model.DepParentChild}},
	}
	tree := NewTreeModel(newTreeTestTheme())
	tree.SetSize(100, 3)
	tree.Build([]model.Issue{parent, child})
	tree.cursor = 1
	tree.viewportOffset = 1

	out := strings.Join(tree.StickyScrollLines(), "\n") + tree.Breadcrumb()
	for _, forbidden := range []string{"\x1b]52", "YXR0YWNr", "[2J"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("ancillary tree view retained terminal payload %q: %q", forbidden, out)
		}
	}
}

// TestTreeBuildEmpty verifies Build() handles empty issues slice
func TestTreeBuildEmpty(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(nil)

	if !tree.IsBuilt() {
		t.Error("expected tree to be marked as built")
	}
	if tree.RootCount() != 0 {
		t.Errorf("expected 0 roots, got %d", tree.RootCount())
	}
	if tree.NodeCount() != 0 {
		t.Errorf("expected 0 nodes, got %d", tree.NodeCount())
	}
}

// TestTreeBuildNoHierarchy verifies all issues become roots when no parent-child deps
func TestTreeBuildNoHierarchy(t *testing.T) {
	issues := []model.Issue{
		{ID: "bv-1", Title: "Task 1", Priority: 1, IssueType: model.TypeTask},
		{ID: "bv-2", Title: "Task 2", Priority: 2, IssueType: model.TypeTask},
		{ID: "bv-3", Title: "Task 3", Priority: 0, IssueType: model.TypeBug},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	if tree.RootCount() != 3 {
		t.Errorf("expected 3 roots (no hierarchy), got %d", tree.RootCount())
	}
	if tree.NodeCount() != 3 {
		t.Errorf("expected 3 visible nodes, got %d", tree.NodeCount())
	}
}

// TestTreeBuildParentChild verifies proper nesting with parent-child deps
func TestTreeBuildParentChild(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "task-1", Title: "Task under Epic", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{
				{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild},
			},
		},
		{
			ID: "subtask-1", Title: "Subtask", Priority: 3, IssueType: model.TypeTask, CreatedAt: now.Add(2 * time.Hour),
			Dependencies: []*model.Dependency{
				{IssueID: "subtask-1", DependsOnID: "task-1", Type: model.DepParentChild},
			},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads")) // Isolate from CWD state
	tree.Build(issues)

	// Should have 1 root (epic-1)
	if tree.RootCount() != 1 {
		t.Errorf("expected 1 root, got %d", tree.RootCount())
	}

	// With depth < 1 auto-expand, root + direct children should be visible (2 nodes)
	if tree.NodeCount() != 2 {
		t.Errorf("expected 2 visible nodes (auto-expanded), got %d", tree.NodeCount())
	}

	// Verify hierarchy structure
	root := tree.roots[0]
	if root.Issue.ID != "epic-1" {
		t.Errorf("expected root to be epic-1, got %s", root.Issue.ID)
	}
	if len(root.Children) != 1 {
		t.Errorf("expected epic to have 1 child, got %d", len(root.Children))
	}
	if root.Children[0].Issue.ID != "task-1" {
		t.Errorf("expected child to be task-1, got %s", root.Children[0].Issue.ID)
	}
	if len(root.Children[0].Children) != 1 {
		t.Errorf("expected task to have 1 child, got %d", len(root.Children[0].Children))
	}
	if root.Children[0].Children[0].Issue.ID != "subtask-1" {
		t.Errorf("expected grandchild to be subtask-1, got %s", root.Children[0].Children[0].Issue.ID)
	}
}

// TestTreeBuildOrphanParent verifies issues with non-existent parent become roots
func TestTreeBuildOrphanParent(t *testing.T) {
	issues := []model.Issue{
		{ID: "root-1", Title: "Root", Priority: 1, IssueType: model.TypeTask},
		{
			ID: "orphan-1", Title: "Orphan with missing parent", Priority: 2, IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{
				{IssueID: "orphan-1", DependsOnID: "nonexistent-parent", Type: model.DepParentChild},
			},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// orphan-1 declares a parent that doesn't exist in the issue set.
	// Rather than disappearing from the tree entirely (bad UX), orphan-1
	// should be treated as a root - its parent reference is dangling.

	if tree.RootCount() != 2 {
		t.Errorf("expected 2 roots (orphan with missing parent becomes root), got %d", tree.RootCount())
	}
	// Both issues should be visible as roots
	if tree.NodeCount() != 2 {
		t.Errorf("expected 2 visible nodes, got %d", tree.NodeCount())
	}
}

// TestTreeBuildCycleDetection verifies cycles are handled gracefully
func TestTreeBuildCycleDetection(t *testing.T) {
	// Create a cycle: A -> B -> A (A is parent of B, B is parent of A)
	// This shouldn't cause infinite recursion
	issues := []model.Issue{
		{
			ID: "cycle-a", Title: "Cycle A", Priority: 1, IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{
				{IssueID: "cycle-a", DependsOnID: "cycle-b", Type: model.DepParentChild},
			},
		},
		{
			ID: "cycle-b", Title: "Cycle B", Priority: 1, IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{
				{IssueID: "cycle-b", DependsOnID: "cycle-a", Type: model.DepParentChild},
			},
		},
	}

	// This should not hang or panic
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Both issues have parents, so neither is a root in the normal sense
	// But they form a cycle, which the algorithm handles
	if !tree.IsBuilt() {
		t.Error("expected tree to be built despite cycle")
	}
	// With the cycle, both have parents, so there are no roots
	// This is correct behavior - a pure cycle has no entry point
}

// TestTreeBuildChildSorting verifies epic children are sorted by title.
func TestTreeBuildChildSorting(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "parent", Title: "Parent", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "child-p2-task", Title: "P2 Task", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "child-p2-task", DependsOnID: "parent", Type: model.DepParentChild}},
		},
		{
			ID: "child-p1-bug", Title: "P1 Bug", Priority: 1, IssueType: model.TypeBug, CreatedAt: now.Add(2 * time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "child-p1-bug", DependsOnID: "parent", Type: model.DepParentChild}},
		},
		{
			ID: "child-p1-task", Title: "P1 Task", Priority: 1, IssueType: model.TypeTask, CreatedAt: now.Add(3 * time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "child-p1-task", DependsOnID: "parent", Type: model.DepParentChild}},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	if tree.RootCount() != 1 {
		t.Fatalf("expected 1 root, got %d", tree.RootCount())
	}

	children := tree.roots[0].Children
	if len(children) != 3 {
		t.Fatalf("expected 3 children, got %d", len(children))
	}

	expectedOrder := []string{"child-p1-bug", "child-p1-task", "child-p2-task"}
	for i, expected := range expectedOrder {
		if children[i].Issue.ID != expected {
			t.Errorf("child[%d]: expected %s, got %s", i, expected, children[i].Issue.ID)
		}
	}
}

// TestTreeBuildBlockingDepsIgnored verifies blocking deps don't create hierarchy
func TestTreeBuildBlockingDepsIgnored(t *testing.T) {
	issues := []model.Issue{
		{ID: "blocker", Title: "Blocker", Priority: 1, IssueType: model.TypeTask},
		{
			ID: "blocked", Title: "Blocked task", Priority: 2, IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{
				{IssueID: "blocked", DependsOnID: "blocker", Type: model.DepBlocks},
			},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Blocking deps shouldn't create hierarchy - both should be roots
	if tree.RootCount() != 2 {
		t.Errorf("expected 2 roots (blocking deps ignored), got %d", tree.RootCount())
	}
}

func TestTreeRendersComputedOpenBlockerCount(t *testing.T) {
	issues := []model.Issue{
		{ID: "open-blocker", Title: "Open prerequisite", Status: model.StatusOpen, IssueType: model.TypeTask},
		{ID: "closed-blocker", Title: "Finished prerequisite", Status: model.StatusClosed, IssueType: model.TypeTask},
		{
			ID:        "dependent",
			Title:     "Dependent work",
			Status:    model.StatusOpen,
			IssueType: model.TypeFeature,
			Dependencies: []*model.Dependency{
				{IssueID: "dependent", DependsOnID: "open-blocker", Type: model.DepBlocks},
				{IssueID: "dependent", DependsOnID: "closed-blocker", Type: model.DepBlocks},
			},
		},
	}
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)
	tree.SetSize(100, 20)

	view := stripANSI(tree.View())
	line := ""
	for _, candidate := range strings.Split(view, "\n") {
		if strings.Contains(candidate, "Dependent work") {
			line = candidate
			break
		}
	}
	if line == "" {
		t.Fatalf("dependent row missing from tree:\n%s", view)
	}
	if !strings.Contains(line, "◈1") {
		t.Fatalf("dependent row missing computed blocker count: %q", line)
	}
	if strings.Contains(line, "BLOCK") {
		t.Fatalf("computed dependency changed the stored OPEN status: %q", line)
	}
}

func TestTreeOpenBlockerIDsExposeBlockerIdentity(t *testing.T) {
	issues := []model.Issue{
		{ID: "bd-a", Title: "A", Status: model.StatusOpen, IssueType: model.TypeTask},
		{ID: "bd-b", Title: "B", Status: model.StatusDeferred, IssueType: model.TypeTask},
		{ID: "bd-c", Title: "C", Status: model.StatusClosed, IssueType: model.TypeTask},
		{
			ID:        "bd-work",
			Title:     "Work",
			Status:    model.StatusOpen,
			IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{
				{IssueID: "bd-work", DependsOnID: "bd-b", Type: model.DepBlocks},
				{IssueID: "bd-work", DependsOnID: "bd-c", Type: model.DepBlocks},
				{IssueID: "bd-work", DependsOnID: "bd-a", Type: model.DepBlocks},
				{IssueID: "bd-work", DependsOnID: "bd-related", Type: model.DepRelated},
			},
		},
	}
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	got := tree.openBlockerIDs(tree.issueMap["bd-work"].Issue)
	want := []string{"bd-a", "bd-b"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("open blocker IDs = %v, want %v", got, want)
	}
}

// TestTreeBuildRelatedDepsIgnored verifies related deps don't create hierarchy
func TestTreeBuildRelatedDepsIgnored(t *testing.T) {
	issues := []model.Issue{
		{ID: "main", Title: "Main task", Priority: 1, IssueType: model.TypeTask},
		{
			ID: "related", Title: "Related task", Priority: 2, IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{
				{IssueID: "related", DependsOnID: "main", Type: model.DepRelated},
			},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Related deps shouldn't create hierarchy - both should be roots
	if tree.RootCount() != 2 {
		t.Errorf("expected 2 roots (related deps ignored), got %d", tree.RootCount())
	}
}

// TestTreeNavigation verifies cursor movement through the tree
func TestTreeNavigation(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "root-1", Title: "Root 1", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now.Add(2 * time.Hour)},
		{
			ID: "child-1", Title: "Child 1", Priority: 1, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "child-1", DependsOnID: "root-1", Type: model.DepParentChild}},
		},
		{ID: "root-2", Title: "Root 2", Priority: 2, IssueType: model.TypeTask, CreatedAt: now},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads")) // Isolate from CWD state
	tree.Build(issues)

	// Initial selection should be first node (root-1)
	if sel := tree.SelectedIssue(); sel == nil || sel.ID != "root-1" {
		t.Errorf("expected initial selection root-1, got %v", sel)
	}

	// Move down to child-1 (auto-expanded)
	tree.MoveDown()
	if sel := tree.SelectedIssue(); sel == nil || sel.ID != "child-1" {
		t.Errorf("expected selection child-1 after MoveDown, got %v", sel)
	}

	// Move down to root-2
	tree.MoveDown()
	if sel := tree.SelectedIssue(); sel == nil || sel.ID != "root-2" {
		t.Errorf("expected selection root-2 after second MoveDown, got %v", sel)
	}

	// Move up back to child-1
	tree.MoveUp()
	if sel := tree.SelectedIssue(); sel == nil || sel.ID != "child-1" {
		t.Errorf("expected selection child-1 after MoveUp, got %v", sel)
	}

	// Jump to bottom
	tree.JumpToBottom()
	if sel := tree.SelectedIssue(); sel == nil || sel.ID != "root-2" {
		t.Errorf("expected selection root-2 after JumpToBottom, got %v", sel)
	}

	// Jump to top
	tree.JumpToTop()
	if sel := tree.SelectedIssue(); sel == nil || sel.ID != "root-1" {
		t.Errorf("expected selection root-1 after JumpToTop, got %v", sel)
	}
}

// TestTreeExpandCollapse verifies expand/collapse functionality
func TestTreeExpandCollapse(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "root", Title: "Root", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "child", Title: "Child", Priority: 1, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "child", DependsOnID: "root", Type: model.DepParentChild}},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads")) // Isolate from CWD state
	tree.Build(issues)

	// Initially auto-expanded (depth < 1)
	if tree.NodeCount() != 2 {
		t.Errorf("expected 2 visible nodes (auto-expanded), got %d", tree.NodeCount())
	}

	// Collapse root
	tree.ToggleExpand() // cursor is on root
	if tree.NodeCount() != 1 {
		t.Errorf("expected 1 visible node after collapse, got %d", tree.NodeCount())
	}

	// Expand root
	tree.ToggleExpand()
	if tree.NodeCount() != 2 {
		t.Errorf("expected 2 visible nodes after expand, got %d", tree.NodeCount())
	}

	// Collapse all
	tree.CollapseAll()
	if tree.NodeCount() != 1 {
		t.Errorf("expected 1 visible node after CollapseAll, got %d", tree.NodeCount())
	}

	// Expand all
	tree.ExpandAll()
	if tree.NodeCount() != 2 {
		t.Errorf("expected 2 visible nodes after ExpandAll, got %d", tree.NodeCount())
	}
}

// TestTreeIssueMap verifies the issueMap lookup is populated
func TestTreeIssueMap(t *testing.T) {
	issues := []model.Issue{
		{ID: "test-1", Title: "Test 1", Priority: 1, IssueType: model.TypeTask},
		{ID: "test-2", Title: "Test 2", Priority: 2, IssueType: model.TypeTask},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Verify issueMap contains all nodes
	if len(tree.issueMap) != 2 {
		t.Errorf("expected issueMap to have 2 entries, got %d", len(tree.issueMap))
	}

	if _, ok := tree.issueMap["test-1"]; !ok {
		t.Error("expected test-1 in issueMap")
	}
	if _, ok := tree.issueMap["test-2"]; !ok {
		t.Error("expected test-2 in issueMap")
	}
}

// TestIssueTypeOrder verifies the ordering of issue types
func TestIssueTypeOrder(t *testing.T) {
	tests := []struct {
		issueType model.IssueType
		expected  int
	}{
		{model.TypeEpic, 0},
		{model.TypeFeature, 1},
		{model.TypeTask, 2},
		{model.TypeBug, 3},
		{model.TypeChore, 4},
		{"unknown", 5},
	}

	for _, tt := range tests {
		got := issueTypeOrder(tt.issueType)
		if got != tt.expected {
			t.Errorf("issueTypeOrder(%s) = %d, want %d", tt.issueType, got, tt.expected)
		}
	}
}

// TestTreeViewEmpty verifies View() output for empty tree
func TestTreeViewEmpty(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(nil)
	tree.SetSize(80, 20)

	view := tree.View()
	if !strings.Contains(view, "No issues to display") {
		t.Errorf("expected empty state message, got:\n%s", view)
	}
	if !strings.Contains(view, "Press E to return") {
		t.Errorf("expected return hint in empty state, got:\n%s", view)
	}
}

// TestTreeViewRendering verifies View() renders tree structure correctly
func TestTreeViewRendering(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic Issue", Priority: 1, IssueType: model.TypeEpic, Status: model.StatusOpen, CreatedAt: now},
		{
			ID: "task-1", Title: "Task under Epic", Priority: 2, IssueType: model.TypeTask, Status: model.StatusInProgress, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads")) // Isolate from CWD state
	tree.Build(issues)
	tree.SetSize(100, 30)

	view := tree.View()

	// Should contain both issue titles (full IDs stripped, bd-03l)
	if !strings.Contains(view, "Epic Issue") {
		t.Errorf("expected 'Epic Issue' in view, got:\n%s", view)
	}
	if !strings.Contains(view, "Task under Epic") {
		t.Errorf("expected 'Task under Epic' in view, got:\n%s", view)
	}

	// Should contain tree characters (for child node)
	if !strings.Contains(view, "└") && !strings.Contains(view, "├") {
		t.Errorf("expected tree branch characters in view, got:\n%s", view)
	}

	// Should contain expand/collapse indicators
	if !strings.Contains(view, "▾") && !strings.Contains(view, "▸") {
		t.Errorf("expected expand/collapse indicators in view, got:\n%s", view)
	}
}

// TestTreeViewIndicators verifies expand/collapse indicators
func TestTreeViewIndicators(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())

	// Test leaf node indicator (space, no visible dot)
	leafNode := &IssueTreeNode{
		Issue:    &model.Issue{ID: "leaf"},
		Children: nil,
	}
	if got := tree.getExpandIndicator(leafNode); got != " " {
		t.Errorf("leaf indicator = %q, want %q", got, " ")
	}

	// Test expanded node indicator
	expandedNode := &IssueTreeNode{
		Issue:    &model.Issue{ID: "expanded"},
		Children: []*IssueTreeNode{{Issue: &model.Issue{ID: "child"}}},
		Expanded: true,
	}
	if got := tree.getExpandIndicator(expandedNode); got != "▾" {
		t.Errorf("expanded indicator = %q, want %q", got, "▾")
	}

	// Test collapsed node indicator
	collapsedNode := &IssueTreeNode{
		Issue:    &model.Issue{ID: "collapsed"},
		Children: []*IssueTreeNode{{Issue: &model.Issue{ID: "child"}}},
		Expanded: false,
	}
	if got := tree.getExpandIndicator(collapsedNode); got != "▸" {
		t.Errorf("collapsed indicator = %q, want %q", got, "▸")
	}
}

// TestTreeTruncateTitle verifies title truncation
func TestTreeTruncateTitle(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())

	tests := []struct {
		title  string
		maxLen int
		want   string
	}{
		{"Short", 20, "Short"},
		{"This is a very long title that should be truncated", 20, "This is a very long…"},
		{"ABC", 3, "..."},
		{"A", 10, "A"},
	}

	for _, tt := range tests {
		got := tree.truncateTitle(tt.title, tt.maxLen)
		if got != tt.want {
			t.Errorf("truncateTitle(%q, %d) = %q, want %q", tt.title, tt.maxLen, got, tt.want)
		}
	}
}

// TestTreeJumpToParent verifies JumpToParent navigation
func TestTreeJumpToParent(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "root", Title: "Root", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "child", Title: "Child", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "child", DependsOnID: "root", Type: model.DepParentChild}},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads")) // Isolate from CWD state
	tree.Build(issues)

	// Move to child
	tree.MoveDown()
	if tree.GetSelectedID() != "child" {
		t.Fatalf("expected child selected, got %s", tree.GetSelectedID())
	}

	// Jump to parent
	tree.JumpToParent()
	if tree.GetSelectedID() != "root" {
		t.Errorf("expected root after JumpToParent, got %s", tree.GetSelectedID())
	}

	// Jump to parent at root should do nothing
	tree.JumpToParent()
	if tree.GetSelectedID() != "root" {
		t.Errorf("expected root to stay selected, got %s", tree.GetSelectedID())
	}
}

// TestTreeExpandOrMoveToChild verifies → key behavior
func TestTreeExpandOrMoveToChild(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "root", Title: "Root", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "child", Title: "Child", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "child", DependsOnID: "root", Type: model.DepParentChild}},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads")) // Isolate from CWD state
	tree.Build(issues)

	// Root is initially expanded (auto-expand depth < 1)
	// ExpandOrMoveToChild should move to first child
	tree.ExpandOrMoveToChild()
	if tree.GetSelectedID() != "child" {
		t.Errorf("expected child after ExpandOrMoveToChild on expanded node, got %s", tree.GetSelectedID())
	}

	// Go back to root
	tree.JumpToTop()

	// Collapse root first
	tree.ToggleExpand()
	if tree.NodeCount() != 1 {
		t.Fatalf("expected 1 node after collapse, got %d", tree.NodeCount())
	}

	// Now ExpandOrMoveToChild should expand
	tree.ExpandOrMoveToChild()
	if tree.NodeCount() != 2 {
		t.Errorf("expected 2 nodes after expand, got %d", tree.NodeCount())
	}
	// Cursor should still be on root
	if tree.GetSelectedID() != "root" {
		t.Errorf("expected cursor on root after expand, got %s", tree.GetSelectedID())
	}
}

// TestTreeCollapseOrJumpToParent verifies ← key behavior
func TestTreeCollapseOrJumpToParent(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "root", Title: "Root", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "child", Title: "Child", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "child", DependsOnID: "root", Type: model.DepParentChild}},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads")) // Isolate from CWD state
	tree.Build(issues)

	// Root is expanded - CollapseOrJumpToParent should collapse
	tree.CollapseOrJumpToParent()
	if tree.NodeCount() != 1 {
		t.Errorf("expected 1 node after collapse, got %d", tree.NodeCount())
	}

	// Now root is collapsed - CollapseOrJumpToParent should do nothing (already at root)
	tree.CollapseOrJumpToParent()
	if tree.GetSelectedID() != "root" {
		t.Errorf("expected cursor on root, got %s", tree.GetSelectedID())
	}

	// Expand and move to child
	tree.ExpandOrMoveToChild() // expand
	tree.ExpandOrMoveToChild() // move to child
	if tree.GetSelectedID() != "child" {
		t.Fatalf("expected child selected, got %s", tree.GetSelectedID())
	}

	// CollapseOrJumpToParent on leaf should jump to parent
	tree.CollapseOrJumpToParent()
	if tree.GetSelectedID() != "root" {
		t.Errorf("expected root after jump to parent from leaf, got %s", tree.GetSelectedID())
	}
}

// TestTreePageNavigation verifies PageUp/PageDown
func TestTreePageNavigation(t *testing.T) {
	// Create many issues for pagination testing
	var issues []model.Issue
	for i := 0; i < 20; i++ {
		issues = append(issues, model.Issue{
			ID:        fmt.Sprintf("issue-%d", i),
			Title:     fmt.Sprintf("Issue %d", i),
			Priority:  2,
			IssueType: model.TypeTask,
		})
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)
	tree.SetSize(80, 10) // Height of 10 -> page size of 5

	// PageDown
	tree.PageDown()
	if tree.cursor != 5 {
		t.Errorf("expected cursor at 5 after PageDown, got %d", tree.cursor)
	}

	// PageDown again
	tree.PageDown()
	if tree.cursor != 10 {
		t.Errorf("expected cursor at 10 after 2nd PageDown, got %d", tree.cursor)
	}

	// PageUp
	tree.PageUp()
	if tree.cursor != 5 {
		t.Errorf("expected cursor at 5 after PageUp, got %d", tree.cursor)
	}

	// Jump to bottom and PageDown should stay at end
	tree.JumpToBottom()
	tree.PageDown()
	if tree.cursor != 19 {
		t.Errorf("expected cursor at 19 (end), got %d", tree.cursor)
	}
}

// TestTreeSelectByID verifies cursor preservation by ID
func TestTreeSelectByID(t *testing.T) {
	issues := []model.Issue{
		{ID: "first", Title: "First", Priority: 1, IssueType: model.TypeTask},
		{ID: "second", Title: "Second", Priority: 2, IssueType: model.TypeTask},
		{ID: "third", Title: "Third", Priority: 3, IssueType: model.TypeTask},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Select middle issue
	if !tree.SelectByID("second") {
		t.Fatal("SelectByID failed to find 'second'")
	}
	if tree.GetSelectedID() != "second" {
		t.Errorf("expected 'second' selected, got %s", tree.GetSelectedID())
	}

	// Try to select non-existent
	if tree.SelectByID("nonexistent") {
		t.Error("SelectByID should return false for non-existent ID")
	}
	// Cursor should remain unchanged
	if tree.GetSelectedID() != "second" {
		t.Errorf("cursor should not change after failed SelectByID, got %s", tree.GetSelectedID())
	}
}

// =============================================================================
// TreeState persistence tests (bv-zv7p)
// =============================================================================

func TestDefaultTreeState(t *testing.T) {
	state := DefaultTreeState()

	if state.Version != TreeStateVersion {
		t.Errorf("expected version %d, got %d", TreeStateVersion, state.Version)
	}
	if state.Expanded == nil {
		t.Error("Expanded map should not be nil")
	}
	if len(state.Expanded) != 0 {
		t.Errorf("expected empty Expanded map, got %d entries", len(state.Expanded))
	}
}

func TestTreeStatePath(t *testing.T) {
	tests := []struct {
		name     string
		beadsDir string
		want     string
	}{
		{
			name:     "default empty beads dir",
			beadsDir: "",
			want:     ".beads/tree-state.json",
		},
		{
			name:     "custom beads dir",
			beadsDir: "/path/to/beads",
			want:     "/path/to/beads/tree-state.json",
		},
		{
			name:     "relative beads dir",
			beadsDir: "custom/.beads",
			want:     "custom/.beads/tree-state.json",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TreeStatePath(tt.beadsDir)
			if got != tt.want {
				t.Errorf("TreeStatePath(%q) = %q, want %q", tt.beadsDir, got, tt.want)
			}
		})
	}
}

func TestTreeStateVersion(t *testing.T) {
	// Ensure version constant is reasonable
	if TreeStateVersion < 1 {
		t.Errorf("TreeStateVersion should be >= 1, got %d", TreeStateVersion)
	}
}

// =============================================================================
// visibleRange tests (bv-r4ng)
// =============================================================================

func TestVisibleRange(t *testing.T) {
	// effectiveVisibleCount logic:
	//   visibleCount = height - 1 (for header); default 19 when height <= 0
	//   if flatList > visibleCount: visibleCount-- (for position indicator)
	//   minimum 1
	//
	// height=10 => 9 nodes; with indicator (100 > 9) => 8
	// height=10, 5 nodes => 9 nodes capacity, 5 < 9 so no indicator => 9 (but clamped to 5)
	// height=10, 10 nodes => 9, 10 > 9 so indicator => 8
	// height=0 => default 19; with indicator (100 > 19) => 18
	tests := []struct {
		name      string
		nodeCount int
		height    int
		offset    int
		wantStart int
		wantEnd   int
	}{
		{"empty tree", 0, 10, 0, 0, 0},
		{"fewer nodes than viewport", 5, 10, 0, 0, 5},                          // 5 < 9, no indicator
		{"exact fit", 10, 10, 0, 0, 8},                                         // 10 > 9 => indicator => 8
		{"offset at start", 100, 10, 0, 0, 8},                                  // 100 > 9 => indicator => 8
		{"offset in middle", 100, 10, 45, 45, 53},                              // 8 nodes visible
		{"offset near end", 100, 10, 92, 92, 100},                              // last 8
		{"offset past end clamps", 100, 10, 95, 92, 100},                       // clamped to 92
		{"zero height uses default 19 minus indicator", 100, 0, 0, 0, 18},      // 19-1=18
		{"negative height uses default 19 minus indicator", 100, -5, 0, 0, 18}, // 19-1=18
		{"single node", 1, 10, 0, 0, 1},
		{"negative offset clamps to start", 100, 10, -5, 0, 8}, // 8 nodes visible
		{"negative offset small list", 5, 10, -5, 0, 5},        // no indicator
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create tree model with test nodes
			tree := NewTreeModel(testTheme())
			tree.height = tt.height
			tree.viewportOffset = tt.offset

			// Create fake flat list with the specified number of nodes
			tree.flatList = make([]*IssueTreeNode, tt.nodeCount)
			for i := 0; i < tt.nodeCount; i++ {
				tree.flatList[i] = &IssueTreeNode{
					Issue: &model.Issue{ID: fmt.Sprintf("test-%d", i)},
				}
			}

			gotStart, gotEnd := tree.visibleRange()

			if gotStart != tt.wantStart {
				t.Errorf("visibleRange() start = %d, want %d", gotStart, tt.wantStart)
			}
			if gotEnd != tt.wantEnd {
				t.Errorf("visibleRange() end = %d, want %d", gotEnd, tt.wantEnd)
			}

			// Verify the range is valid
			if gotEnd < gotStart {
				t.Errorf("visibleRange() end (%d) < start (%d)", gotEnd, gotStart)
			}
			if gotStart < 0 {
				t.Errorf("visibleRange() start (%d) is negative", gotStart)
			}
			if gotEnd > tt.nodeCount {
				t.Errorf("visibleRange() end (%d) exceeds node count (%d)", gotEnd, tt.nodeCount)
			}
		})
	}
}

func TestVisibleRangePerformance(t *testing.T) {
	// Verify O(1) behavior - should complete quickly regardless of tree size
	tree := NewTreeModel(testTheme())
	tree.height = 20

	// Large tree
	tree.flatList = make([]*IssueTreeNode, 100000)
	tree.viewportOffset = 50000

	// Should complete instantly (O(1))
	// height=20 => 19 - 1 (indicator for 100000 nodes) = 18
	start, end := tree.visibleRange()

	if start != 50000 || end != 50018 {
		t.Errorf("visibleRange() = (%d, %d), want (50000, 50018)", start, end)
	}
}

// =============================================================================
// saveState tests (bv-19vz)
// =============================================================================

// TestSaveState tests the saveState method
func TestSaveState(t *testing.T) {
	// Create temp directory for test
	tmpDir := t.TempDir()
	beadsDir := filepath.Join(tmpDir, ".beads")

	// Create a tree with test data
	issues := []model.Issue{
		{ID: "root-1", Title: "Root 1", Status: model.StatusOpen, IssueType: model.TypeEpic},
		{ID: "child-1", Title: "Child 1", Status: model.StatusOpen, IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{{IssueID: "child-1", DependsOnID: "root-1", Type: model.DepParentChild}}},
		{ID: "grandchild-1", Title: "Grandchild 1", Status: model.StatusOpen, IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{{IssueID: "grandchild-1", DependsOnID: "child-1", Type: model.DepParentChild}}},
	}

	theme := DefaultTheme(lipgloss.NewRenderer(nil))
	tree := NewTreeModel(theme)
	tree.SetBeadsDir(beadsDir)
	tree.Build(issues)

	// Initially, root-1 (depth=0) is expanded by default (depth < 1)
	// child-1 (depth=1) and grandchild-1 (depth=2) are collapsed by default

	// Expand child-1 (non-default state for depth >= 1)
	for i, node := range tree.flatList {
		if node.Issue != nil && node.Issue.ID == "child-1" {
			tree.cursor = i
			break
		}
	}
	tree.ToggleExpand() // This should save state

	// Verify the file was created
	statePath := filepath.Join(beadsDir, "tree-state.json")
	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("Failed to read state file: %v", err)
	}

	// Parse and verify content
	var state TreeState
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatalf("Failed to parse state file: %v", err)
	}

	if state.Version != TreeStateVersion {
		t.Errorf("State version = %d, want %d", state.Version, TreeStateVersion)
	}

	// child-1 at depth=1 was collapsed by default (depth < 1), now expanded
	// So it should be in the Expanded map as true
	if expanded, ok := state.Expanded["child-1"]; !ok || !expanded {
		t.Errorf("Expected child-1 to be in Expanded map as true, got %v (ok=%v)", expanded, ok)
	}
}

// TestSaveStateOnlyNonDefault verifies that only non-default states are saved
func TestSaveStateOnlyNonDefault(t *testing.T) {
	tmpDir := t.TempDir()
	beadsDir := filepath.Join(tmpDir, ".beads")

	// Create deep tree
	issues := []model.Issue{
		{ID: "root", Title: "Root", Status: model.StatusOpen, IssueType: model.TypeEpic},
		{ID: "d1", Title: "Depth 1", Status: model.StatusOpen, IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{{IssueID: "d1", DependsOnID: "root", Type: model.DepParentChild}}},
		{ID: "d2", Title: "Depth 2", Status: model.StatusOpen, IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{{IssueID: "d2", DependsOnID: "d1", Type: model.DepParentChild}}},
		{ID: "d3", Title: "Depth 3", Status: model.StatusOpen, IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{{IssueID: "d3", DependsOnID: "d2", Type: model.DepParentChild}}},
	}

	theme := DefaultTheme(lipgloss.NewRenderer(nil))
	tree := NewTreeModel(theme)
	tree.SetBeadsDir(beadsDir)
	tree.Build(issues)

	// Default state (depth < 1):
	// - root (depth=0): expanded (default)
	// - d1 (depth=1): collapsed (default)
	// - d2 (depth=2): collapsed (default)
	// - d3 (depth=3): collapsed (default)

	// Expand all - this makes d1, d2 and d3 non-default (expanded when default is collapsed)
	tree.ExpandAll()

	// Read state
	statePath := filepath.Join(beadsDir, "tree-state.json")
	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("Failed to read state file: %v", err)
	}

	var state TreeState
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatalf("Failed to parse state file: %v", err)
	}

	// root should NOT be in the map (it's in default expanded state)
	if _, ok := state.Expanded["root"]; ok {
		t.Error("root should not be in Expanded map (already default expanded)")
	}

	// d1, d2 and d3 SHOULD be in the map as true (expanded is non-default for depth >= 1)
	if expanded, ok := state.Expanded["d1"]; !ok || !expanded {
		t.Errorf("d1 should be in Expanded map as true, got %v (ok=%v)", expanded, ok)
	}
	if expanded, ok := state.Expanded["d2"]; !ok || !expanded {
		t.Errorf("d2 should be in Expanded map as true, got %v (ok=%v)", expanded, ok)
	}
	if expanded, ok := state.Expanded["d3"]; !ok || !expanded {
		t.Errorf("d3 should be in Expanded map as true, got %v (ok=%v)", expanded, ok)
	}

	// Now collapse all
	tree.CollapseAll()

	// Read state again
	data, err = os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("Failed to read state file after collapse: %v", err)
	}

	// Re-initialize state to ensure clean unmarshal
	state = TreeState{}
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatalf("Failed to parse state file after collapse: %v", err)
	}

	// Only root should be in the map as false (collapsed is non-default for depth < 1)
	if expanded, ok := state.Expanded["root"]; !ok || expanded {
		t.Errorf("root should be in Expanded map as false after CollapseAll, got %v (ok=%v)", expanded, ok)
	}

	// d1, d2 and d3 should NOT be in the map (collapsed is default for depth >= 1)
	if _, ok := state.Expanded["d1"]; ok {
		t.Error("d1 should not be in Expanded map after CollapseAll (collapsed is default)")
	}
	if _, ok := state.Expanded["d2"]; ok {
		t.Error("d2 should not be in Expanded map after CollapseAll (collapsed is default)")
	}
	if _, ok := state.Expanded["d3"]; ok {
		t.Error("d3 should not be in Expanded map after CollapseAll (collapsed is default)")
	}
}

// TestSetBeadsDir tests the SetBeadsDir method
func TestSetBeadsDir(t *testing.T) {
	theme := DefaultTheme(lipgloss.NewRenderer(nil))
	tree := NewTreeModel(theme)

	// Default should be empty
	if tree.beadsDir != "" {
		t.Errorf("Expected empty beadsDir initially, got %q", tree.beadsDir)
	}

	// Set custom directory
	tree.SetBeadsDir("/custom/path")
	if tree.beadsDir != "/custom/path" {
		t.Errorf("Expected beadsDir to be /custom/path, got %q", tree.beadsDir)
	}
}

// =============================================================================
// loadState tests (bv-afcm)
// =============================================================================

// TestLoadState tests that loadState correctly restores expand/collapse state
func TestLoadState(t *testing.T) {
	tmpDir := t.TempDir()
	beadsDir := filepath.Join(tmpDir, ".beads")
	if err := os.MkdirAll(beadsDir, 0755); err != nil {
		t.Fatalf("Failed to create beads dir: %v", err)
	}

	// Create a state file that makes child-1 collapsed (non-default for depth 1)
	// and grandchild-1 expanded (non-default for depth 2)
	state := TreeState{
		Version: TreeStateVersion,
		Expanded: map[string]bool{
			"child-1":      false, // collapsed (non-default for depth 1)
			"grandchild-1": true,  // expanded (non-default for depth 2)
		},
	}
	data, _ := json.MarshalIndent(state, "", "  ")
	statePath := filepath.Join(beadsDir, "tree-state.json")
	if err := os.WriteFile(statePath, data, 0644); err != nil {
		t.Fatalf("Failed to write state file: %v", err)
	}

	// Create issues
	issues := []model.Issue{
		{ID: "root-1", Title: "Root 1", Status: model.StatusOpen, IssueType: model.TypeEpic},
		{ID: "child-1", Title: "Child 1", Status: model.StatusOpen, IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{{IssueID: "child-1", DependsOnID: "root-1", Type: model.DepParentChild}}},
		{ID: "grandchild-1", Title: "Grandchild 1", Status: model.StatusOpen, IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{{IssueID: "grandchild-1", DependsOnID: "child-1", Type: model.DepParentChild}}},
	}

	// Build tree with beadsDir set
	theme := DefaultTheme(lipgloss.NewRenderer(nil))
	tree := NewTreeModel(theme)
	tree.SetBeadsDir(beadsDir)
	tree.Build(issues)

	// Verify state was loaded correctly
	child1 := tree.issueMap["child-1"]
	if child1 == nil {
		t.Fatal("child-1 not found in issueMap")
	}
	if child1.Expanded {
		t.Error("Expected child-1 to be collapsed (from state file)")
	}

	grandchild1 := tree.issueMap["grandchild-1"]
	if grandchild1 == nil {
		t.Fatal("grandchild-1 not found in issueMap")
	}
	if !grandchild1.Expanded {
		t.Error("Expected grandchild-1 to be expanded (from state file)")
	}

	// root-1 should still be expanded (default for depth 0, no override in state)
	root1 := tree.issueMap["root-1"]
	if root1 == nil {
		t.Fatal("root-1 not found in issueMap")
	}
	if !root1.Expanded {
		t.Error("Expected root-1 to be expanded (default behavior)")
	}
}

// TestLoadStateNoFile tests that missing state file uses defaults
func TestLoadStateNoFile(t *testing.T) {
	tmpDir := t.TempDir()
	beadsDir := filepath.Join(tmpDir, ".beads")
	// Intentionally NOT creating state file

	issues := []model.Issue{
		{ID: "root", Title: "Root", Status: model.StatusOpen, IssueType: model.TypeEpic},
		{ID: "child", Title: "Child", Status: model.StatusOpen, IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{{IssueID: "child", DependsOnID: "root", Type: model.DepParentChild}}},
	}

	theme := DefaultTheme(lipgloss.NewRenderer(nil))
	tree := NewTreeModel(theme)
	tree.SetBeadsDir(beadsDir)
	tree.Build(issues)

	// Should use defaults without error
	if !tree.IsBuilt() {
		t.Error("Tree should be built even without state file")
	}

	// Default: root (depth 0) should be expanded, child (depth 1) should be collapsed
	if !tree.issueMap["root"].Expanded {
		t.Error("Expected root to be expanded (default for depth 0)")
	}
	if tree.issueMap["child"].Expanded {
		t.Error("Expected child to be collapsed (default for depth >= 1)")
	}
}

// TestLoadStateCorrupted tests that corrupted state file uses defaults
func TestLoadStateCorrupted(t *testing.T) {
	tmpDir := t.TempDir()
	beadsDir := filepath.Join(tmpDir, ".beads")
	if err := os.MkdirAll(beadsDir, 0755); err != nil {
		t.Fatalf("Failed to create beads dir: %v", err)
	}

	// Write invalid JSON
	statePath := filepath.Join(beadsDir, "tree-state.json")
	if err := os.WriteFile(statePath, []byte("not valid json {"), 0644); err != nil {
		t.Fatalf("Failed to write corrupted state file: %v", err)
	}

	issues := []model.Issue{
		{ID: "root", Title: "Root", Status: model.StatusOpen, IssueType: model.TypeEpic},
	}

	theme := DefaultTheme(lipgloss.NewRenderer(nil))
	tree := NewTreeModel(theme)
	tree.SetBeadsDir(beadsDir)

	// Should not panic
	tree.Build(issues)

	// Should use defaults
	if !tree.IsBuilt() {
		t.Error("Tree should be built despite corrupted state file")
	}
	if !tree.issueMap["root"].Expanded {
		t.Error("Expected root to be expanded (default) after corrupted state file")
	}
}

// TestLoadStateStaleIDs tests that stale IDs in state file are ignored
func TestLoadStateStaleIDs(t *testing.T) {
	tmpDir := t.TempDir()
	beadsDir := filepath.Join(tmpDir, ".beads")
	if err := os.MkdirAll(beadsDir, 0755); err != nil {
		t.Fatalf("Failed to create beads dir: %v", err)
	}

	// Create state file with IDs that don't exist
	state := TreeState{
		Version: TreeStateVersion,
		Expanded: map[string]bool{
			"nonexistent-1": true,
			"nonexistent-2": false,
			"root":          false, // This one exists
		},
	}
	data, _ := json.MarshalIndent(state, "", "  ")
	statePath := filepath.Join(beadsDir, "tree-state.json")
	if err := os.WriteFile(statePath, data, 0644); err != nil {
		t.Fatalf("Failed to write state file: %v", err)
	}

	issues := []model.Issue{
		{ID: "root", Title: "Root", Status: model.StatusOpen, IssueType: model.TypeEpic},
	}

	theme := DefaultTheme(lipgloss.NewRenderer(nil))
	tree := NewTreeModel(theme)
	tree.SetBeadsDir(beadsDir)
	tree.Build(issues)

	// Should not panic, should build successfully
	if !tree.IsBuilt() {
		t.Error("Tree should be built despite stale IDs in state file")
	}

	// The existing ID should have its state applied
	if tree.issueMap["root"].Expanded {
		t.Error("Expected root to be collapsed (from state file)")
	}
}

// =============================================================================
// ensureCursorVisible tests (bv-lnc4)
// =============================================================================

// TestEnsureCursorVisible verifies the cursor-follows-viewport behavior
// Note: effectiveVisibleCount = height-1 (header), then -1 more if flatList > that
// For height=10, 100 nodes: effective = 10-1-1 = 8
// For height=0, 100 nodes: effective = 19-1 = 18
func TestEnsureCursorVisible(t *testing.T) {
	tests := []struct {
		name          string
		nodeCount     int
		height        int
		initialCursor int
		initialOffset int
		wantOffset    int
	}{
		{"cursor at start, offset at start", 100, 10, 0, 0, 0},
		{"cursor in visible range", 100, 10, 5, 0, 0},
		{"cursor below viewport - scroll down", 100, 10, 15, 0, 8},
		{"cursor above viewport - scroll up", 100, 10, 0, 10, 0},
		{"cursor at viewport bottom edge", 100, 10, 9, 0, 2},
		{"cursor just past viewport bottom", 100, 10, 10, 0, 3},
		{"cursor at end of list", 100, 10, 99, 0, 92},
		{"offset already correct", 100, 10, 50, 45, 45},
		{"empty list", 0, 10, 0, 0, 0},
		{"single node", 1, 10, 0, 0, 0},
		{"fewer nodes than viewport", 5, 10, 3, 0, 0},
		{"zero height uses default", 100, 0, 25, 0, 8},
		{"large cursor with max offset clamping", 100, 10, 95, 0, 88},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tree := NewTreeModel(testTheme())
			tree.height = tt.height
			tree.cursor = tt.initialCursor
			tree.viewportOffset = tt.initialOffset

			// Create fake flat list
			tree.flatList = make([]*IssueTreeNode, tt.nodeCount)
			for i := 0; i < tt.nodeCount; i++ {
				tree.flatList[i] = &IssueTreeNode{
					Issue: &model.Issue{ID: fmt.Sprintf("test-%d", i)},
				}
			}

			tree.ensureCursorVisible()

			if tree.viewportOffset != tt.wantOffset {
				t.Errorf("ensureCursorVisible() offset = %d, want %d", tree.viewportOffset, tt.wantOffset)
			}

			// Verify cursor is now within visible range (unless empty)
			if tt.nodeCount > 0 {
				visibleCount := tree.effectiveVisibleCount()
				if tree.cursor < tree.viewportOffset || tree.cursor >= tree.viewportOffset+visibleCount {
					// This check needs adjustment for edge case where list is smaller than viewport
					if tt.nodeCount > visibleCount && tree.cursor >= tree.viewportOffset+visibleCount {
						t.Errorf("cursor %d not visible with offset %d and effectiveVisible %d",
							tree.cursor, tree.viewportOffset, visibleCount)
					}
				}
			}
		})
	}
}

// TestEnsureCursorVisibleNegativeOffset tests clamping of negative offset
func TestEnsureCursorVisibleNegativeOffset(t *testing.T) {
	tree := NewTreeModel(testTheme())
	tree.height = 10
	tree.cursor = 0
	tree.viewportOffset = -5 // Invalid negative offset

	tree.flatList = make([]*IssueTreeNode, 100)
	for i := 0; i < 100; i++ {
		tree.flatList[i] = &IssueTreeNode{
			Issue: &model.Issue{ID: fmt.Sprintf("test-%d", i)},
		}
	}

	tree.ensureCursorVisible()

	if tree.viewportOffset < 0 {
		t.Errorf("viewportOffset should be >= 0, got %d", tree.viewportOffset)
	}
}

// TestNavigationCallsEnsureCursorVisible verifies navigation methods maintain visibility
func TestNavigationCallsEnsureCursorVisible(t *testing.T) {
	// Create many issues for testing scroll
	var issues []model.Issue
	for i := 0; i < 50; i++ {
		issues = append(issues, model.Issue{
			ID:        fmt.Sprintf("issue-%d", i),
			Title:     fmt.Sprintf("Issue %d", i),
			Priority:  2,
			IssueType: model.TypeTask,
		})
	}

	tree := NewTreeModel(testTheme())
	tree.Build(issues)
	tree.SetSize(80, 10) // Viewport of 10 lines

	// Test MoveDown past viewport
	for i := 0; i < 15; i++ {
		tree.MoveDown()
	}
	// Cursor at 15, viewport should have scrolled
	if tree.cursor != 15 {
		t.Errorf("cursor should be 15, got %d", tree.cursor)
	}
	if tree.viewportOffset == 0 {
		t.Error("viewportOffset should have scrolled down")
	}
	// Cursor should be visible (using effectiveVisibleCount)
	effVis := tree.effectiveVisibleCount()
	if tree.cursor < tree.viewportOffset || tree.cursor >= tree.viewportOffset+effVis {
		t.Errorf("cursor %d not visible with offset %d (effective %d)", tree.cursor, tree.viewportOffset, effVis)
	}

	// Test JumpToBottom
	tree.JumpToBottom()
	if tree.cursor != 49 {
		t.Errorf("cursor should be 49 after JumpToBottom, got %d", tree.cursor)
	}
	// Cursor should still be visible
	if tree.cursor < tree.viewportOffset || tree.cursor >= tree.viewportOffset+effVis {
		t.Errorf("cursor %d not visible after JumpToBottom with offset %d", tree.cursor, tree.viewportOffset)
	}

	// Test JumpToTop
	tree.JumpToTop()
	if tree.cursor != 0 {
		t.Errorf("cursor should be 0 after JumpToTop, got %d", tree.cursor)
	}
	if tree.viewportOffset != 0 {
		t.Errorf("viewportOffset should be 0 after JumpToTop, got %d", tree.viewportOffset)
	}

	// Test PageDown
	tree.PageDown()
	// Cursor should be visible
	if tree.cursor < tree.viewportOffset || tree.cursor >= tree.viewportOffset+effVis {
		t.Errorf("cursor %d not visible after PageDown with offset %d", tree.cursor, tree.viewportOffset)
	}
}

// TestGetViewportOffset tests the accessor method
func TestGetViewportOffset(t *testing.T) {
	tree := NewTreeModel(testTheme())
	tree.viewportOffset = 42

	if got := tree.GetViewportOffset(); got != 42 {
		t.Errorf("GetViewportOffset() = %d, want 42", got)
	}
}

// =============================================================================
// Windowed rendering tests (bv-db02)
// =============================================================================

// TestViewRendersOnlyVisible verifies that View() only renders visible nodes
func TestViewRendersOnlyVisible(t *testing.T) {
	// Create many issues for testing.
	// CreatedAt is set in descending order so that default sort (created desc)
	// preserves the expected display order: issue-00 first, issue-99 last.
	now := time.Now()
	var issues []model.Issue
	for i := 0; i < 100; i++ {
		issues = append(issues, model.Issue{
			ID:        fmt.Sprintf("issue-%02d", i),
			Title:     fmt.Sprintf("Issue %d", i),
			Priority:  2,
			IssueType: model.TypeTask,
			CreatedAt: now.Add(-time.Duration(i) * time.Minute),
		})
	}

	tree := NewTreeModel(testTheme())
	tree.Build(issues)
	tree.SetSize(80, 10) // Viewport of 10 lines

	// Scroll to middle
	tree.viewportOffset = 50

	output := tree.View()
	lines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")

	// With height=10, effectiveVisibleCount = 10-1(header)-1(indicator) = 8 nodes visible.
	// Output: 1 header + 8 node lines + 1 position indicator = 10 lines total.
	if len(lines) != 10 {
		t.Errorf("expected 10 lines (1 header + 8 content + 1 indicator), got %d", len(lines))
	}

	// Should contain node 50's content (bd-03l: check by title, not full ID)
	if !strings.Contains(output, "Issue 50") {
		t.Error("first visible node (Issue 50) not rendered")
	}

	// Should contain node 57's content (last visible: 50+8-1=57)
	if !strings.Contains(output, "Issue 57") {
		t.Error("last visible node (Issue 57) not rendered")
	}

	// Should NOT contain node 0's content
	if strings.Contains(output, "Issue 0 ") {
		t.Error("non-visible node (Issue 0) incorrectly rendered")
	}

	// Should NOT contain node 49's content (just before viewport)
	if strings.Contains(output, "Issue 49") {
		t.Error("non-visible node (Issue 49) incorrectly rendered")
	}

	// Should NOT contain node 58's content (just after viewport)
	if strings.Contains(output, "Issue 58") {
		t.Error("non-visible node (Issue 58) incorrectly rendered")
	}
}

// TestViewRendersSmallTree verifies small trees still work correctly
func TestViewRendersSmallTree(t *testing.T) {
	issues := []model.Issue{
		{ID: "issue-1", Title: "Issue 1", Priority: 1, IssueType: model.TypeTask},
		{ID: "issue-2", Title: "Issue 2", Priority: 2, IssueType: model.TypeTask},
		{ID: "issue-3", Title: "Issue 3", Priority: 3, IssueType: model.TypeTask},
	}

	tree := NewTreeModel(testTheme())
	tree.Build(issues)
	tree.SetSize(80, 20) // Viewport larger than tree

	output := tree.View()

	// Should contain all 3 issues (check by title; full IDs stripped, bd-03l)
	if !strings.Contains(output, "Issue 1") {
		t.Error("Issue 1 not rendered")
	}
	if !strings.Contains(output, "Issue 2") {
		t.Error("Issue 2 not rendered")
	}
	if !strings.Contains(output, "Issue 3") {
		t.Error("Issue 3 not rendered")
	}
}

// TestViewSelectionHighlightWithOffset verifies selection works with offset
func TestViewSelectionHighlightWithOffset(t *testing.T) {
	// Create issues
	var issues []model.Issue
	for i := 0; i < 50; i++ {
		issues = append(issues, model.Issue{
			ID:        fmt.Sprintf("issue-%02d", i),
			Title:     fmt.Sprintf("Issue %d", i),
			Priority:  2,
			IssueType: model.TypeTask,
		})
	}

	tree := NewTreeModel(testTheme())
	tree.Build(issues)
	tree.SetSize(80, 10)

	// Move cursor to position 25 and ensure it's visible
	tree.cursor = 25
	tree.ensureCursorVisible()

	output := tree.View()

	// The selected issue should be in the output (check by title; full IDs stripped, bd-03l)
	if !strings.Contains(output, "Issue 25") {
		t.Error("selected issue (Issue 25) not in output")
	}

	// Cursor should be visible (use effectiveVisibleCount)
	eff := tree.effectiveVisibleCount()
	if tree.cursor < tree.viewportOffset || tree.cursor >= tree.viewportOffset+eff {
		t.Errorf("cursor %d not visible with offset %d (effective %d)", tree.cursor, tree.viewportOffset, eff)
	}
}

// TestViewAtEndOfList verifies rendering at the end of a long list
func TestViewAtEndOfList(t *testing.T) {
	now := time.Now()
	var issues []model.Issue
	for i := 0; i < 100; i++ {
		issues = append(issues, model.Issue{
			ID:        fmt.Sprintf("issue-%02d", i),
			Title:     fmt.Sprintf("Issue %d", i),
			Priority:  2,
			IssueType: model.TypeTask,
			CreatedAt: now.Add(-time.Duration(i) * time.Minute),
		})
	}

	tree := NewTreeModel(testTheme())
	tree.Build(issues)
	tree.SetSize(80, 10)

	// Jump to bottom
	tree.JumpToBottom()

	output := tree.View()

	// Should contain the last issue (check by title; full IDs stripped, bd-03l)
	if !strings.Contains(output, "Issue 99") {
		t.Error("last issue (Issue 99) not rendered")
	}

	// height=10, 100 nodes -> effective=8. Last 8 items: 92-99
	if !strings.Contains(output, "Issue 92") {
		t.Error("Issue 92 not rendered (first in last window)")
	}

	// Should NOT contain Issue 91 (just before the visible window, bd-03l)
	if strings.Contains(output, "Issue 91") {
		t.Error("Issue 91 incorrectly rendered")
	}
}

// =============================================================================
// Position indicator tests (bv-2nax)
// =============================================================================

// TestPositionIndicatorShown verifies indicator appears for large trees
func TestPositionIndicatorShown(t *testing.T) {
	var issues []model.Issue
	for i := 0; i < 100; i++ {
		issues = append(issues, model.Issue{
			ID:        fmt.Sprintf("issue-%02d", i),
			Title:     fmt.Sprintf("Issue %d", i),
			Priority:  2,
			IssueType: model.TypeTask,
		})
	}

	tree := NewTreeModel(testTheme())
	tree.Build(issues)
	tree.SetSize(80, 10) // Viewport of 10, 100 nodes

	output := tree.View()

	// height=10, 100 nodes -> effective=8. Position indicator: "Page 1/13 (1-8 of 100)"
	if !strings.Contains(output, "Page 1/13 (1-8 of 100)") {
		t.Errorf("position indicator not found in output, got:\n%s", output)
	}
}

// TestPositionIndicatorMiddle verifies indicator at middle of list
func TestPositionIndicatorMiddle(t *testing.T) {
	var issues []model.Issue
	for i := 0; i < 100; i++ {
		issues = append(issues, model.Issue{
			ID:        fmt.Sprintf("issue-%02d", i),
			Title:     fmt.Sprintf("Issue %d", i),
			Priority:  2,
			IssueType: model.TypeTask,
		})
	}

	tree := NewTreeModel(testTheme())
	tree.Build(issues)
	tree.SetSize(80, 10)

	// Move cursor to 50 and scroll
	tree.cursor = 50
	tree.ensureCursorVisible()

	output := tree.View()

	// Should contain updated position indicator with Page format
	// The offset should be adjusted so cursor 50 is visible
	if !strings.Contains(output, "of 100)") {
		t.Errorf("position indicator with 'of 100)' not found, got:\n%s", output)
	}
}

// TestPositionIndicatorNotShownSmallTree verifies no indicator for small trees
func TestPositionIndicatorNotShownSmallTree(t *testing.T) {
	issues := []model.Issue{
		{ID: "issue-1", Title: "Issue 1", Priority: 1, IssueType: model.TypeTask},
		{ID: "issue-2", Title: "Issue 2", Priority: 2, IssueType: model.TypeTask},
		{ID: "issue-3", Title: "Issue 3", Priority: 3, IssueType: model.TypeTask},
	}

	tree := NewTreeModel(testTheme())
	tree.Build(issues)
	tree.SetSize(80, 20) // Viewport larger than tree

	output := tree.View()

	// Should NOT contain position indicator (all nodes fit)
	if strings.Contains(output, " of ") {
		t.Errorf("position indicator should not show for small tree, got:\n%s", output)
	}
}

// TestPositionIndicatorAtEnd verifies indicator at end of list
func TestPositionIndicatorAtEnd(t *testing.T) {
	var issues []model.Issue
	for i := 0; i < 100; i++ {
		issues = append(issues, model.Issue{
			ID:        fmt.Sprintf("issue-%02d", i),
			Title:     fmt.Sprintf("Issue %d", i),
			Priority:  2,
			IssueType: model.TypeTask,
		})
	}

	tree := NewTreeModel(testTheme())
	tree.Build(issues)
	tree.SetSize(80, 10)

	// Jump to bottom
	tree.JumpToBottom()

	output := tree.View()

	// height=10, 100 nodes -> effective=8. Last window shows "93-100 of 100" with page info
	if !strings.Contains(output, "93-100 of 100)") {
		t.Errorf("position indicator at end not found, got:\n%s", output)
	}
}

// TestPositionIndicatorReachesLastPage verifies that the window showing the
// last row reports the last page when the row count is not a multiple of the
// page size, which clamps the final window short of a page boundary (bd-nr95).
func TestPositionIndicatorReachesLastPage(t *testing.T) {
	var issues []model.Issue
	for i := 0; i < 100; i++ {
		issues = append(issues, model.Issue{
			ID:        fmt.Sprintf("issue-%02d", i),
			Title:     fmt.Sprintf("Issue %d", i),
			Priority:  2,
			IssueType: model.TypeTask,
		})
	}

	tree := NewTreeModel(testTheme())
	tree.Build(issues)
	tree.SetSize(80, 10) // effective visible = 8, so 13 pages

	tree.JumpToBottom()
	if output := tree.View(); !strings.Contains(output, "Page 13/13 (93-100 of 100)") {
		t.Errorf("expected Page 13/13 at the bottom, got:\n%s", output)
	}

	tree.JumpToTop()
	for i := 0; i < 20; i++ {
		tree.PageForwardFull()
	}
	if output := tree.View(); !strings.Contains(output, "Page 13/13 (93-100 of 100)") {
		t.Errorf("expected Page 13/13 after paging to the end, got:\n%s", output)
	}

	tree.PageBackwardFull()
	if output := tree.View(); !strings.Contains(output, "Page 12/13") {
		t.Errorf("expected Page 12/13 one page back from the end, got:\n%s", output)
	}
}

// TestPositionIndicatorUpdatesOnPageForward verifies page indicator changes after PageForwardFull (bd-apg)
func TestPositionIndicatorUpdatesOnPageForward(t *testing.T) {
	var issues []model.Issue
	for i := 0; i < 100; i++ {
		issues = append(issues, model.Issue{
			ID:        fmt.Sprintf("issue-%02d", i),
			Title:     fmt.Sprintf("Issue %d", i),
			Priority:  2,
			IssueType: model.TypeTask,
		})
	}

	tree := NewTreeModel(testTheme())
	tree.Build(issues)
	tree.SetSize(80, 10) // height=10 -> effective visible = 8

	// Initially at page 1
	output := tree.View()
	if !strings.Contains(output, "Page 1/") {
		t.Fatalf("expected Page 1/ initially, got:\n%s", output)
	}

	// Page forward with right arrow
	tree.PageForwardFull()
	output = tree.View()
	if !strings.Contains(output, "Page 2/") {
		t.Errorf("expected Page 2/ after PageForwardFull, got:\n%s", output)
	}

	// Page forward again
	tree.PageForwardFull()
	output = tree.View()
	if !strings.Contains(output, "Page 3/") {
		t.Errorf("expected Page 3/ after second PageForwardFull, got:\n%s", output)
	}

	// Page backward
	tree.PageBackwardFull()
	output = tree.View()
	if !strings.Contains(output, "Page 2/") {
		t.Errorf("expected Page 2/ after PageBackwardFull, got:\n%s", output)
	}
}

// =============================================================================
// Filter tests (bd-e3w, bd-05v)
// =============================================================================

// TestTreeApplyFilterAll verifies "all" filter shows everything
func TestTreeApplyFilterAll(t *testing.T) {
	issues := []model.Issue{
		{ID: "open-1", Title: "Open", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
		{ID: "closed-1", Title: "Closed", Priority: 2, IssueType: model.TypeTask, Status: model.StatusClosed},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Apply "all" filter - nothing should change
	tree.ApplyFilter("all")
	if tree.NodeCount() != 2 {
		t.Errorf("expected 2 visible nodes with 'all' filter, got %d", tree.NodeCount())
	}
	if tree.GetFilter() != "all" {
		t.Errorf("expected filter 'all', got %q", tree.GetFilter())
	}
}

// TestTreeApplyFilterOpen verifies "open" filter hides closed issues
func TestTreeApplyFilterOpen(t *testing.T) {
	issues := []model.Issue{
		{ID: "open-1", Title: "Open", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
		{ID: "in-progress-1", Title: "In Progress", Priority: 1, IssueType: model.TypeTask, Status: model.StatusInProgress},
		{ID: "closed-1", Title: "Closed", Priority: 2, IssueType: model.TypeTask, Status: model.StatusClosed},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	tree.ApplyFilter("open")
	if tree.NodeCount() != 2 {
		t.Errorf("expected 2 visible nodes with 'open' filter, got %d", tree.NodeCount())
	}
	if tree.GetFilter() != "open" {
		t.Errorf("expected filter 'open', got %q", tree.GetFilter())
	}
}

// TestTreeApplyFilterClosed verifies "closed" filter shows only closed issues
func TestTreeApplyFilterClosed(t *testing.T) {
	issues := []model.Issue{
		{ID: "open-1", Title: "Open", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
		{ID: "closed-1", Title: "Closed", Priority: 2, IssueType: model.TypeTask, Status: model.StatusClosed},
		{ID: "closed-2", Title: "Tombstone", Priority: 2, IssueType: model.TypeTask, Status: model.StatusTombstone},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	tree.ApplyFilter("closed")
	if tree.NodeCount() != 2 {
		t.Errorf("expected 2 visible nodes with 'closed' filter, got %d", tree.NodeCount())
	}
}

// TestTreeApplyFilterReady verifies "ready" filter excludes blocked issues
func TestTreeApplyFilterReady(t *testing.T) {
	issues := []model.Issue{
		{ID: "open-1", Title: "Open Ready", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
		{ID: "blocked-1", Title: "Blocked", Priority: 1, IssueType: model.TypeTask, Status: model.StatusBlocked},
		{ID: "closed-1", Title: "Closed", Priority: 2, IssueType: model.TypeTask, Status: model.StatusClosed},
		{
			ID: "has-blocker", Title: "Has Open Blocker", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen,
			Dependencies: []*model.Dependency{
				{IssueID: "has-blocker", DependsOnID: "open-1", Type: model.DepBlocks},
			},
		},
	}

	// Provide global issue map for blocker resolution
	globalMap := make(map[string]*model.Issue)
	for i := range issues {
		globalMap[issues[i].ID] = &issues[i]
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)
	tree.SetGlobalIssueMap(globalMap)

	tree.ApplyFilter("ready")

	// Only "open-1" should pass: blocked-1 has status=blocked, closed-1 is closed,
	// has-blocker has an open blocker
	if tree.NodeCount() != 1 {
		t.Errorf("expected 1 visible node with 'ready' filter, got %d", tree.NodeCount())
		for i := 0; i < tree.NodeCount(); i++ {
			t.Logf("  visible[%d]: %s (%s)", i, tree.flatList[i].Issue.ID, tree.flatList[i].Issue.Status)
		}
	}
}

// TestTreeFilterWithHierarchy verifies context ancestors are shown dimmed
func TestTreeFilterWithHierarchy(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic", Priority: 1, IssueType: model.TypeEpic, Status: model.StatusOpen, CreatedAt: now},
		{
			ID: "task-open", Title: "Open Task", Priority: 2, IssueType: model.TypeTask, Status: model.StatusOpen, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-open", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
		{
			ID: "task-closed", Title: "Closed Task", Priority: 2, IssueType: model.TypeTask, Status: model.StatusClosed, CreatedAt: now.Add(2 * time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-closed", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Filter to "closed" - only task-closed matches, epic-1 is context ancestor
	tree.ApplyFilter("closed")

	// Should show 2 nodes: epic-1 (context) + task-closed (match)
	if tree.NodeCount() != 2 {
		t.Errorf("expected 2 visible nodes (1 context + 1 match), got %d", tree.NodeCount())
		for i := 0; i < tree.NodeCount(); i++ {
			t.Logf("  visible[%d]: %s", i, tree.flatList[i].Issue.ID)
		}
	}

	// Verify epic-1 is dimmed (context ancestor, not match)
	if epic := tree.issueMap["epic-1"]; epic != nil {
		if !tree.IsFilterDimmed(epic) {
			t.Error("expected epic-1 to be dimmed (context ancestor)")
		}
	}

	// Verify task-closed is NOT dimmed (direct match)
	if task := tree.issueMap["task-closed"]; task != nil {
		if tree.IsFilterDimmed(task) {
			t.Error("expected task-closed to NOT be dimmed (direct match)")
		}
	}
}

// TestTreeFilterResetToAll verifies clearing filter restores full tree
func TestTreeFilterResetToAll(t *testing.T) {
	issues := []model.Issue{
		{ID: "open-1", Title: "Open", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
		{ID: "closed-1", Title: "Closed", Priority: 2, IssueType: model.TypeTask, Status: model.StatusClosed},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Apply filter then clear
	tree.ApplyFilter("open")
	if tree.NodeCount() != 1 {
		t.Errorf("expected 1 node with 'open' filter, got %d", tree.NodeCount())
	}

	tree.ApplyFilter("all")
	if tree.NodeCount() != 2 {
		t.Errorf("expected 2 nodes after clearing filter, got %d", tree.NodeCount())
	}

	// filterMatches and contextAncestors should be nil
	if tree.filterMatches != nil {
		t.Error("expected filterMatches to be nil after 'all' filter")
	}
	if tree.contextAncestors != nil {
		t.Error("expected contextAncestors to be nil after 'all' filter")
	}
}

// TestTreeFilterEmptyResult verifies filter with no matches shows nothing
func TestTreeFilterEmptyResult(t *testing.T) {
	issues := []model.Issue{
		{ID: "open-1", Title: "Open", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	tree.ApplyFilter("closed")
	if tree.NodeCount() != 0 {
		t.Errorf("expected 0 nodes with 'closed' filter (no closed issues), got %d", tree.NodeCount())
	}
}

// TestTreeFilterDeepHierarchy verifies ancestor chain is preserved for deep matches
func TestTreeFilterDeepHierarchy(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "root", Title: "Root", Priority: 1, IssueType: model.TypeEpic, Status: model.StatusOpen, CreatedAt: now},
		{
			ID: "mid", Title: "Mid", Priority: 2, IssueType: model.TypeFeature, Status: model.StatusOpen, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "mid", DependsOnID: "root", Type: model.DepParentChild}},
		},
		{
			ID: "leaf-closed", Title: "Leaf Closed", Priority: 3, IssueType: model.TypeTask, Status: model.StatusClosed, CreatedAt: now.Add(2 * time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "leaf-closed", DependsOnID: "mid", Type: model.DepParentChild}},
		},
		{
			ID: "leaf-open", Title: "Leaf Open", Priority: 3, IssueType: model.TypeTask, Status: model.StatusOpen, CreatedAt: now.Add(3 * time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "leaf-open", DependsOnID: "mid", Type: model.DepParentChild}},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Filter to "closed" - only leaf-closed matches
	// But root and mid should appear as context ancestors
	tree.ApplyFilter("closed")

	if tree.NodeCount() != 3 {
		t.Errorf("expected 3 visible nodes (root + mid as context, leaf-closed as match), got %d", tree.NodeCount())
		for i := 0; i < tree.NodeCount(); i++ {
			t.Logf("  visible[%d]: %s", i, tree.flatList[i].Issue.ID)
		}
	}

	// Verify dimming
	if !tree.IsFilterDimmed(tree.issueMap["root"]) {
		t.Error("expected root to be dimmed")
	}
	if !tree.IsFilterDimmed(tree.issueMap["mid"]) {
		t.Error("expected mid to be dimmed")
	}
	if tree.IsFilterDimmed(tree.issueMap["leaf-closed"]) {
		t.Error("expected leaf-closed to NOT be dimmed")
	}
}

// TestTreeFilterNoDimmedWithoutFilter verifies IsFilterDimmed returns false when no filter
func TestTreeFilterNoDimmedWithoutFilter(t *testing.T) {
	issues := []model.Issue{
		{ID: "test-1", Title: "Test", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	if tree.IsFilterDimmed(tree.issueMap["test-1"]) {
		t.Error("expected no dimming when no filter is active")
	}
}

// TestTreeTabCollapseWorksWhenFiltered verifies that TAB collapse works on
// context ancestor nodes when a filter is active (bd-thpt).
// Bug: when filtered, context ancestors always show children because
// appendFilteredVisible checks (node.Expanded || isContext), so collapsing
// via TAB (setting Expanded=false) has no visual effect.
func TestTreeTabCollapseWorksWhenFiltered(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic", Priority: 1, IssueType: model.TypeEpic, Status: model.StatusClosed, CreatedAt: now},
		{
			ID: "task-open", Title: "Open Task", Priority: 2, IssueType: model.TypeTask, Status: model.StatusOpen, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-open", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Filter to "open" - task-open matches, epic-1 is context ancestor
	tree.ApplyFilter("open")

	// Both nodes should be visible: epic-1 (context) + task-open (match)
	if tree.NodeCount() != 2 {
		t.Fatalf("expected 2 visible nodes after open filter, got %d", tree.NodeCount())
	}

	// Cursor should be on epic-1 (first node)
	if sel := tree.SelectedNode(); sel == nil || sel.Issue.ID != "epic-1" {
		t.Fatalf("expected cursor on epic-1, got %v", sel)
	}

	// TAB to collapse epic-1
	tree.CycleNodeVisibility()

	// After collapse, only epic-1 should be visible (child hidden)
	if tree.NodeCount() != 1 {
		t.Errorf("expected 1 visible node after TAB collapse on context ancestor, got %d", tree.NodeCount())
		for i := 0; i < tree.NodeCount(); i++ {
			t.Logf("  visible[%d]: %s", i, tree.flatList[i].Issue.ID)
		}
	}

	// TAB again to re-expand
	tree.CycleNodeVisibility()

	// Should be back to 2 nodes
	if tree.NodeCount() != 2 {
		t.Errorf("expected 2 visible nodes after TAB re-expand, got %d", tree.NodeCount())
	}
}

// TestTreeTabCollapseWorksWhenFilteredMatchAndContext verifies that TAB collapse
// works when a node is both a filter match AND a context ancestor (bd-thpt).
// Example: open epic with open children, filtered to "open".
func TestTreeTabCollapseWorksWhenFilteredMatchAndContext(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic", Priority: 1, IssueType: model.TypeEpic, Status: model.StatusOpen, CreatedAt: now},
		{
			ID: "task-1", Title: "Task 1", Priority: 2, IssueType: model.TypeTask, Status: model.StatusOpen, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Filter to "open" - both match; epic-1 is also a context ancestor
	tree.ApplyFilter("open")

	initialCount := tree.NodeCount()
	if initialCount != 2 {
		t.Fatalf("expected 2 visible nodes, got %d", initialCount)
	}

	// Cursor on epic-1
	if sel := tree.SelectedNode(); sel == nil || sel.Issue.ID != "epic-1" {
		t.Fatalf("expected cursor on epic-1, got %v", sel)
	}

	// TAB to collapse
	tree.CycleNodeVisibility()

	if tree.NodeCount() != 1 {
		t.Errorf("expected 1 visible node after TAB collapse (match+context), got %d", tree.NodeCount())
	}

	// TAB to re-expand
	tree.CycleNodeVisibility()

	if tree.NodeCount() != 2 {
		t.Errorf("expected 2 visible nodes after re-expand, got %d", tree.NodeCount())
	}
}

// TestTreeSetGlobalIssueMap verifies the global issue map is stored
func TestTreeSetGlobalIssueMap(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	m := map[string]*model.Issue{
		"test-1": {ID: "test-1"},
	}
	tree.SetGlobalIssueMap(m)
	if tree.globalIssueMap == nil {
		t.Error("expected globalIssueMap to be set")
	}
	if tree.globalIssueMap["test-1"] == nil {
		t.Error("expected test-1 in globalIssueMap")
	}
}

// =============================================================================
// SortField/SortDirection type refactor tests (bd-x3l)
// =============================================================================

// TestSortFieldValues verifies that all expected SortField constants exist and have correct values
func TestSortFieldValues(t *testing.T) {
	fields := []struct {
		field SortField
		name  string
	}{
		{SortFieldPriority, "Priority"},
		{SortFieldCreated, "Created"},
		{SortFieldUpdated, "Updated"},
		{SortFieldTitle, "Title"},
		{SortFieldStatus, "Status"},
		{SortFieldType, "Type"},
		{SortFieldDepsCount, "Deps"},
		{SortFieldDeferred, "Deferred"},
	}

	for _, tt := range fields {
		t.Run(tt.name, func(t *testing.T) {
			label := tt.field.String()
			if label == "" {
				t.Errorf("SortField %d has empty string label", tt.field)
			}
			if label != tt.name {
				t.Errorf("SortField.String() = %q, want %q", label, tt.name)
			}
		})
	}
}

// =============================================================================
// Multi-select (mark) tests (bd-cz0)
// =============================================================================

// TestTreeToggleMark verifies marking and unmarking a node
func TestTreeToggleMark(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "item-1", Title: "Item 1", Priority: 1, IssueType: model.TypeTask, CreatedAt: now.Add(2 * time.Hour)},
		{ID: "item-2", Title: "Item 2", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour)},
		{ID: "item-3", Title: "Item 3", Priority: 3, IssueType: model.TypeTask, CreatedAt: now},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Initially no marks
	if len(tree.TreeMarkedIDs()) != 0 {
		t.Errorf("expected 0 marked items initially, got %d", len(tree.TreeMarkedIDs()))
	}

	// Mark first item
	tree.ToggleMark()
	marked := tree.TreeMarkedIDs()
	if len(marked) != 1 || marked[0] != "item-1" {
		t.Errorf("expected [item-1] marked, got %v", marked)
	}

	// Move down and mark second item
	tree.MoveDown()
	tree.ToggleMark()
	marked = tree.TreeMarkedIDs()
	if len(marked) != 2 {
		t.Errorf("expected 2 marked items, got %d", len(marked))
	}

	// Toggle mark on first item (unmark it)
	tree.MoveUp()
	tree.ToggleMark()
	marked = tree.TreeMarkedIDs()
	if len(marked) != 1 || marked[0] != "item-2" {
		t.Errorf("expected [item-2] marked after unmarking item-1, got %v", marked)
	}
}

// TestTreeUnmarkAll verifies clearing all marks
func TestTreeUnmarkAll(t *testing.T) {
	issues := []model.Issue{
		{ID: "item-1", Title: "Item 1", Priority: 1, IssueType: model.TypeTask},
		{ID: "item-2", Title: "Item 2", Priority: 2, IssueType: model.TypeTask},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Mark both items
	tree.ToggleMark()
	tree.MoveDown()
	tree.ToggleMark()
	if len(tree.TreeMarkedIDs()) != 2 {
		t.Fatalf("expected 2 marked items, got %d", len(tree.TreeMarkedIDs()))
	}

	// Unmark all
	tree.UnmarkAll()
	if len(tree.TreeMarkedIDs()) != 0 {
		t.Errorf("expected 0 marked items after UnmarkAll, got %d", len(tree.TreeMarkedIDs()))
	}
}

// TestTreeMarkSurvivesExpandCollapse verifies marks persist across expand/collapse
func TestTreeMarkSurvivesExpandCollapse(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "task-1", Title: "Task", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(t.TempDir()) // isolate from stale tree-state.json
	tree.Build(issues)

	// Verify initial position
	if tree.GetSelectedID() != "epic-1" {
		t.Fatalf("expected initial selection epic-1, got %s", tree.GetSelectedID())
	}

	// Mark child task
	tree.MoveDown() // move to task-1
	if tree.GetSelectedID() != "task-1" {
		t.Fatalf("expected task-1 after MoveDown, got %s", tree.GetSelectedID())
	}
	tree.ToggleMark()
	if len(tree.TreeMarkedIDs()) != 1 {
		t.Fatalf("expected 1 marked item, got %d", len(tree.TreeMarkedIDs()))
	}
	if tree.TreeMarkedIDs()[0] != "task-1" {
		t.Fatalf("expected task-1 to be marked, got %v", tree.TreeMarkedIDs())
	}

	// Collapse root
	tree.JumpToTop()
	tree.ToggleExpand()

	// Mark should still be there even though task-1 is hidden
	if len(tree.TreeMarkedIDs()) != 1 || tree.TreeMarkedIDs()[0] != "task-1" {
		t.Errorf("marks should survive collapse, got %v", tree.TreeMarkedIDs())
	}

	// Expand root
	tree.ToggleExpand()
	if len(tree.TreeMarkedIDs()) != 1 || tree.TreeMarkedIDs()[0] != "task-1" {
		t.Errorf("marks should survive expand, got %v", tree.TreeMarkedIDs())
	}
}

// TestTreeIsMarked verifies the IsMarked check
func TestTreeIsMarked(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "item-1", Title: "Item 1", Priority: 1, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour)},
		{ID: "item-2", Title: "Item 2", Priority: 2, IssueType: model.TypeTask, CreatedAt: now},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	if tree.IsMarked("item-1") {
		t.Error("item-1 should not be marked initially")
	}

	tree.ToggleMark() // marks item-1 (cursor at 0)
	if !tree.IsMarked("item-1") {
		t.Error("item-1 should be marked after ToggleMark")
	}
	if tree.IsMarked("item-2") {
		t.Error("item-2 should not be marked")
	}
}

// =============================================================================
// XRay drill-down tests (bd-0rc)
// =============================================================================

// TestTreeXRayEnterExit verifies entering and exiting XRay mode
func TestTreeXRayEnterExit(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic 1", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now.Add(2 * time.Hour)},
		{
			ID: "task-1", Title: "Task 1", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
		{ID: "epic-2", Title: "Epic 2", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(t.TempDir())
	tree.Build(issues)

	// Initially NOT in XRay mode
	if tree.IsXRayMode() {
		t.Error("expected NOT in XRay mode initially")
	}

	// Full tree should show all 3 nodes (epic-1, task-1, epic-2)
	if tree.NodeCount() != 3 {
		t.Errorf("expected 3 visible nodes, got %d", tree.NodeCount())
	}

	// Enter XRay on epic-1 (cursor at 0)
	tree.ToggleXRay()
	if !tree.IsXRayMode() {
		t.Error("expected IN XRay mode after ToggleXRay")
	}
	if tree.XRayTitle() != "Epic 1" {
		t.Errorf("expected XRay title 'Epic 1', got %q", tree.XRayTitle())
	}

	// Should only show epic-1 and its child task-1
	if tree.NodeCount() != 2 {
		t.Errorf("expected 2 visible nodes in XRay mode, got %d", tree.NodeCount())
	}

	// epic-2 should NOT be visible
	found := false
	for _, node := range tree.flatList {
		if node.Issue.ID == "epic-2" {
			found = true
		}
	}
	if found {
		t.Error("epic-2 should NOT be visible in XRay mode")
	}

	// Exit XRay
	tree.ToggleXRay()
	if tree.IsXRayMode() {
		t.Error("expected NOT in XRay mode after second ToggleXRay")
	}
	if tree.NodeCount() != 3 {
		t.Errorf("expected 3 visible nodes after exiting XRay, got %d", tree.NodeCount())
	}
}

// TestTreeXRayOnLeafNode verifies XRay doesn't activate on leaf nodes
func TestTreeXRayOnLeafNode(t *testing.T) {
	issues := []model.Issue{
		{ID: "leaf-1", Title: "Leaf 1", Priority: 1, IssueType: model.TypeTask},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Try to enter XRay on a leaf node
	tree.ToggleXRay()
	if tree.IsXRayMode() {
		t.Error("should NOT enter XRay mode on a leaf node")
	}
}

// TestTreeXRayNavigationWorks verifies navigation works within XRay subtree
func TestTreeXRayNavigationWorks(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic 1", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now.Add(2 * time.Hour)},
		{
			ID: "task-1", Title: "Task 1", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
		{
			ID: "task-2", Title: "Task 2", Priority: 3, IssueType: model.TypeTask, CreatedAt: now,
			Dependencies: []*model.Dependency{{IssueID: "task-2", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(t.TempDir())
	tree.Build(issues)

	// Enter XRay on epic-1
	tree.ToggleXRay()
	if tree.NodeCount() != 3 {
		t.Fatalf("expected 3 nodes in XRay (epic-1 + 2 children), got %d", tree.NodeCount())
	}

	// Navigate down
	tree.MoveDown()
	if tree.GetSelectedID() != "task-1" {
		t.Errorf("expected task-1 after MoveDown, got %s", tree.GetSelectedID())
	}
	tree.MoveDown()
	if tree.GetSelectedID() != "task-2" {
		t.Errorf("expected task-2 after second MoveDown, got %s", tree.GetSelectedID())
	}

	// Navigate up
	tree.MoveUp()
	if tree.GetSelectedID() != "task-1" {
		t.Errorf("expected task-1 after MoveUp, got %s", tree.GetSelectedID())
	}

	// Jump to bottom/top
	tree.JumpToBottom()
	if tree.GetSelectedID() != "task-2" {
		t.Errorf("expected task-2 after JumpToBottom, got %s", tree.GetSelectedID())
	}
	tree.JumpToTop()
	if tree.GetSelectedID() != "epic-1" {
		t.Errorf("expected epic-1 after JumpToTop, got %s", tree.GetSelectedID())
	}
}

// TestTreeXRayExitWithEscape verifies ExitXRay works
func TestTreeXRayExitWithEscape(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic 1", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now.Add(2 * time.Hour)},
		{
			ID: "task-1", Title: "Task 1", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
		{ID: "root-2", Title: "Root 2", Priority: 1, IssueType: model.TypeTask, CreatedAt: now},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(t.TempDir())
	tree.Build(issues)

	tree.ToggleXRay()
	if tree.NodeCount() != 2 {
		t.Fatalf("expected 2 nodes in XRay, got %d", tree.NodeCount())
	}

	tree.ExitXRay()
	if tree.IsXRayMode() {
		t.Error("expected NOT in XRay mode after ExitXRay")
	}
	if tree.NodeCount() != 3 {
		t.Errorf("expected 3 nodes after ExitXRay, got %d", tree.NodeCount())
	}
}

// TestTreeXRayViewIndicator verifies the View shows XRay indicator
func TestTreeXRayViewIndicator(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "My Epic", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "task-1", Title: "Task 1", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(t.TempDir())
	tree.Build(issues)
	tree.SetSize(100, 20)

	tree.ToggleXRay()
	view := tree.View()

	// Should show XRay indicator
	if !strings.Contains(view, "[XRAY:") {
		t.Errorf("expected [XRAY: ...] indicator in view, got:\n%s", view)
	}
	if !strings.Contains(view, "My Epic") {
		t.Errorf("expected epic title in XRay indicator, got:\n%s", view)
	}
}

// =============================================================================
// Advanced filter tests (bd-08h)
// =============================================================================

// TestTreeParseFilterPredicates verifies parsing of filter strings
func TestTreeParseFilterPredicates(t *testing.T) {
	tests := []struct {
		name  string
		input string
		count int // expected number of predicates
	}{
		{"empty", "", 0},
		{"plain text", "login", 1},
		{"field:value", "status:open", 1},
		{"negated", "!closed", 1},
		{"negated field", "!status:closed", 1},
		{"combined", "priority:1 !status:closed", 2},
		{"multiple fields", "type:epic status:open priority:1", 3},
		{"plain with negation", "login !status:closed", 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			preds := ParseFilterPredicates(tt.input)
			if len(preds) != tt.count {
				t.Errorf("ParseFilterPredicates(%q) = %d predicates, want %d", tt.input, len(preds), tt.count)
			}
		})
	}
}

// TestSortDirectionValues verifies Ascending and Descending constants
func TestSortDirectionValues(t *testing.T) {
	if SortAscending == SortDescending {
		t.Error("SortAscending and SortDescending should be different values")
	}

	if SortAscending.String() != "Ascending" {
		t.Errorf("SortAscending.String() = %q, want %q", SortAscending.String(), "Ascending")
	}
	if SortDescending.String() != "Descending" {
		t.Errorf("SortDescending.String() = %q, want %q", SortDescending.String(), "Descending")
	}
}

// TestSortDirectionIndicator verifies arrow indicators for sort direction
func TestSortDirectionIndicator(t *testing.T) {
	if SortAscending.Indicator() != "▲" {
		t.Errorf("SortAscending.Indicator() = %q, want %q", SortAscending.Indicator(), "▲")
	}
	if SortDescending.Indicator() != "▼" {
		t.Errorf("SortDescending.Indicator() = %q, want %q", SortDescending.Indicator(), "▼")
	}
}

// TestSortDirectionToggle verifies toggling between ascending and descending
func TestSortDirectionToggle(t *testing.T) {
	if SortAscending.Toggle() != SortDescending {
		t.Error("SortAscending.Toggle() should return SortDescending")
	}
	if SortDescending.Toggle() != SortAscending {
		t.Error("SortDescending.Toggle() should return SortAscending")
	}
}

// TestSortFieldDefaultDirection verifies each field has a sensible default direction
func TestSortFieldDefaultDirection(t *testing.T) {
	// Priority: ascending (P0 first)
	if SortFieldPriority.DefaultDirection() != SortAscending {
		t.Error("Priority default should be ascending")
	}
	// Created: descending (newest first)
	if SortFieldCreated.DefaultDirection() != SortDescending {
		t.Error("Created default should be descending")
	}
	// Updated: descending (most recent first)
	if SortFieldUpdated.DefaultDirection() != SortDescending {
		t.Error("Updated default should be descending")
	}
	// Title: ascending (A-Z)
	if SortFieldTitle.DefaultDirection() != SortAscending {
		t.Error("Title default should be ascending")
	}
	// Deferred: ascending (soonest first)
	if SortFieldDeferred.DefaultDirection() != SortAscending {
		t.Error("Deferred default should be ascending")
	}
}

// TestTreeSetSortFieldDirection verifies setting sort field and direction on tree
func TestTreeSetSortFieldDirection(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "a", Title: "Alpha", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(2 * time.Hour)},
		{ID: "b", Title: "Beta", Priority: 1, IssueType: model.TypeBug, CreatedAt: now},
		{ID: "c", Title: "Charlie", Priority: 3, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour)},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Sort by title ascending
	tree.SetSort(SortFieldTitle, SortAscending)
	if tree.GetSortField() != SortFieldTitle {
		t.Errorf("expected SortFieldTitle, got %v", tree.GetSortField())
	}
	if tree.GetSortDirection() != SortAscending {
		t.Errorf("expected SortAscending, got %v", tree.GetSortDirection())
	}

	// Verify sorted order: Alpha, Beta, Charlie
	ids := make([]string, len(tree.flatList))
	for i, n := range tree.flatList {
		ids[i] = n.Issue.ID
	}
	if ids[0] != "a" || ids[1] != "b" || ids[2] != "c" {
		t.Errorf("expected [a, b, c] for title ascending, got %v", ids)
	}

	// Sort by title descending
	tree.SetSort(SortFieldTitle, SortDescending)
	ids = make([]string, len(tree.flatList))
	for i, n := range tree.flatList {
		ids[i] = n.Issue.ID
	}
	if ids[0] != "c" || ids[1] != "b" || ids[2] != "a" {
		t.Errorf("expected [c, b, a] for title descending, got %v", ids)
	}
}

// TestTreeSortByCreated verifies sorting by creation date
func TestTreeSortByCreated(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "old", Title: "Old", Priority: 1, IssueType: model.TypeTask, CreatedAt: now},
		{ID: "new", Title: "New", Priority: 1, IssueType: model.TypeTask, CreatedAt: now.Add(2 * time.Hour)},
		{ID: "mid", Title: "Mid", Priority: 1, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour)},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Created ascending (oldest first)
	tree.SetSort(SortFieldCreated, SortAscending)
	ids := make([]string, len(tree.flatList))
	for i, n := range tree.flatList {
		ids[i] = n.Issue.ID
	}
	if ids[0] != "old" || ids[1] != "mid" || ids[2] != "new" {
		t.Errorf("expected [old, mid, new] for created ascending, got %v", ids)
	}

	// Created descending (newest first)
	tree.SetSort(SortFieldCreated, SortDescending)
	ids = make([]string, len(tree.flatList))
	for i, n := range tree.flatList {
		ids[i] = n.Issue.ID
	}
	if ids[0] != "new" || ids[1] != "mid" || ids[2] != "old" {
		t.Errorf("expected [new, mid, old] for created descending, got %v", ids)
	}
}

// TestTreeSortByPriority verifies sorting by priority
func TestTreeSortByPriority(t *testing.T) {
	issues := []model.Issue{
		{ID: "p3", Title: "Low", Priority: 3, IssueType: model.TypeTask},
		{ID: "p0", Title: "Critical", Priority: 0, IssueType: model.TypeTask},
		{ID: "p1", Title: "High", Priority: 1, IssueType: model.TypeTask},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Priority ascending (P0 first)
	tree.SetSort(SortFieldPriority, SortAscending)
	ids := make([]string, len(tree.flatList))
	for i, n := range tree.flatList {
		ids[i] = n.Issue.ID
	}
	if ids[0] != "p0" || ids[1] != "p1" || ids[2] != "p3" {
		t.Errorf("expected [p0, p1, p3] for priority ascending, got %v", ids)
	}

	// Priority descending (P3 first)
	tree.SetSort(SortFieldPriority, SortDescending)
	ids = make([]string, len(tree.flatList))
	for i, n := range tree.flatList {
		ids[i] = n.Issue.ID
	}
	if ids[0] != "p3" || ids[1] != "p1" || ids[2] != "p0" {
		t.Errorf("expected [p3, p1, p0] for priority descending, got %v", ids)
	}
}

// TestTreeSortByDepsCount verifies sorting by dependency count
func TestTreeSortByDepsCount(t *testing.T) {
	issues := []model.Issue{
		{ID: "no-deps", Title: "No deps", Priority: 1, IssueType: model.TypeTask},
		{
			ID: "two-deps", Title: "Two deps", Priority: 1, IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{
				{IssueID: "two-deps", DependsOnID: "no-deps", Type: model.DepBlocks},
				{IssueID: "two-deps", DependsOnID: "one-dep", Type: model.DepRelated},
			},
		},
		{
			ID: "one-dep", Title: "One dep", Priority: 1, IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{
				{IssueID: "one-dep", DependsOnID: "no-deps", Type: model.DepBlocks},
			},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Deps count descending (most deps first)
	tree.SetSort(SortFieldDepsCount, SortDescending)
	ids := make([]string, len(tree.flatList))
	for i, n := range tree.flatList {
		ids[i] = n.Issue.ID
	}
	if ids[0] != "two-deps" || ids[1] != "one-dep" || ids[2] != "no-deps" {
		t.Errorf("expected [two-deps, one-dep, no-deps] for deps descending, got %v", ids)
	}
}

// TestSortModeBackwardsCompatibility verifies old SortMode still works through conversion
func TestSortModeBackwardsCompatibility(t *testing.T) {
	// The old SortMode enum should still compile and CycleSortMode should still work
	tree := NewTreeModel(newTreeTestTheme())
	issues := []model.Issue{
		{ID: "a", Title: "A", Priority: 1, IssueType: model.TypeTask},
		{ID: "b", Title: "B", Priority: 2, IssueType: model.TypeTask},
	}
	tree.Build(issues)

	// CycleSortMode should still function (for backwards compat)
	tree.CycleSortMode()
	// Should have changed from default (Created descending, bd-ctu)
	field := tree.GetSortField()
	if field == SortFieldCreated && tree.GetSortDirection() == SortDescending {
		t.Error("cycling should change from default Created/Descending")
	}
}

// TestSortFieldCount verifies the total number of sort fields
func TestSortFieldCount(t *testing.T) {
	if NumSortFields != 8 {
		t.Errorf("expected 8 sort fields, got %d", NumSortFields)
	}
}

func TestTreeSortSupportedFields(t *testing.T) {
	early := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	late := early.Add(time.Hour)
	for _, tc := range []struct {
		field SortField
		a, b  model.Issue
	}{
		{SortFieldPriority, model.Issue{Priority: 3}, model.Issue{Priority: 1}},
		{SortFieldCreated, model.Issue{CreatedAt: late}, model.Issue{CreatedAt: early}},
		{SortFieldUpdated, model.Issue{UpdatedAt: late}, model.Issue{UpdatedAt: early}},
		{SortFieldTitle, model.Issue{Title: "Zulu"}, model.Issue{Title: "Alpha"}},
		{SortFieldStatus, model.Issue{Status: model.StatusClosed}, model.Issue{Status: model.StatusOpen}},
		{SortFieldType, model.Issue{IssueType: model.TypeChore}, model.Issue{IssueType: model.TypeEpic}},
		{
			SortFieldDepsCount,
			model.Issue{Dependencies: []*model.Dependency{
				{IssueID: "a", DependsOnID: "missing-1", Type: model.DepBlocks},
				{IssueID: "a", DependsOnID: "missing-2", Type: model.DepBlocks},
			}},
			model.Issue{},
		},
		{SortFieldDeferred, model.Issue{DeferUntil: &late}, model.Issue{DeferUntil: &early}},
	} {
		t.Run(tc.field.String(), func(t *testing.T) {
			tc.a.ID, tc.b.ID = "a", "b"
			for _, direction := range []struct {
				name string
				dir  SortDirection
				want []string
			}{
				{"ascending", SortAscending, []string{"b", "a"}},
				{"descending", SortDescending, []string{"a", "b"}},
			} {
				t.Run(direction.name, func(t *testing.T) {
					tree := NewTreeModel(newTreeTestTheme())
					tree.Build([]model.Issue{tc.a, tc.b})
					tree.SetSort(tc.field, direction.dir)
					assertOrder(t, treeRootIDs(&tree), direction.want...)
				})
			}
		})
	}
}

// =============================================================================
// Sort popup menu tests (bd-t4e)
// =============================================================================

// TestSortPopupOpenClose verifies opening and closing the sort popup
func TestSortPopupOpenClose(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	issues := []model.Issue{
		{ID: "a", Title: "A", Priority: 1, IssueType: model.TypeTask},
	}
	tree.Build(issues)

	if tree.IsSortPopupOpen() {
		t.Error("sort popup should be closed initially")
	}

	tree.OpenSortPopup()
	if !tree.IsSortPopupOpen() {
		t.Error("sort popup should be open after OpenSortPopup()")
	}

	tree.CloseSortPopup()
	if tree.IsSortPopupOpen() {
		t.Error("sort popup should be closed after CloseSortPopup()")
	}
}

// TestSortPopupCursorNavigation verifies j/k movement in the popup
func TestSortPopupCursorNavigation(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	issues := []model.Issue{
		{ID: "a", Title: "A", Priority: 1, IssueType: model.TypeTask},
	}
	tree.Build(issues)
	tree.OpenSortPopup()

	// Initially, cursor should be on the current sort field (SortFieldCreated = 1, bd-ctu)
	if tree.SortPopupCursor() != int(SortFieldCreated) {
		t.Errorf("expected popup cursor at %d (Created), got %d", SortFieldCreated, tree.SortPopupCursor())
	}

	// Move down
	tree.SortPopupDown()
	if tree.SortPopupCursor() != int(SortFieldUpdated) {
		t.Errorf("expected popup cursor at %d (Updated), got %d", SortFieldUpdated, tree.SortPopupCursor())
	}

	// Move up
	tree.SortPopupUp()
	if tree.SortPopupCursor() != int(SortFieldCreated) {
		t.Errorf("expected popup cursor at %d (Created), got %d", SortFieldCreated, tree.SortPopupCursor())
	}

	// Move up to Priority (one above Created)
	tree.SortPopupUp()
	if tree.SortPopupCursor() != int(SortFieldPriority) {
		t.Errorf("expected popup cursor at %d (Priority), got %d", SortFieldPriority, tree.SortPopupCursor())
	}

	// Move up at top should stay at top
	tree.SortPopupUp()
	if tree.SortPopupCursor() != int(SortFieldPriority) {
		t.Errorf("expected popup cursor to stay at top, got %d", tree.SortPopupCursor())
	}
}

// TestSortPopupSelectField verifies selecting a sort field applies it
func TestSortPopupSelectField(t *testing.T) {
	now := time.Now()
	tree := NewTreeModel(newTreeTestTheme())
	issues := []model.Issue{
		{ID: "b", Title: "Beta", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour)},
		{ID: "a", Title: "Alpha", Priority: 1, IssueType: model.TypeTask, CreatedAt: now},
	}
	tree.Build(issues)

	tree.OpenSortPopup()

	// Navigate to Title field (index 3) — cursor starts at Created (1, bd-ctu)
	tree.SortPopupDown() // Updated
	tree.SortPopupDown() // Title
	if tree.SortPopupCursor() != int(SortFieldTitle) {
		t.Fatalf("expected cursor at Title, got %d", tree.SortPopupCursor())
	}

	// Select it
	tree.SortPopupSelect()

	// Popup should close
	if tree.IsSortPopupOpen() {
		t.Error("popup should close after select")
	}

	// Sort should be applied: Title ascending
	if tree.GetSortField() != SortFieldTitle {
		t.Errorf("expected SortFieldTitle, got %v", tree.GetSortField())
	}
	if tree.GetSortDirection() != SortAscending {
		t.Errorf("expected ascending (Title default), got %v", tree.GetSortDirection())
	}
}

// TestSortPopupToggleDirection verifies selecting the current field toggles direction
func TestSortPopupToggleDirection(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	issues := []model.Issue{
		{ID: "a", Title: "A", Priority: 1, IssueType: model.TypeTask},
	}
	tree.Build(issues)

	// Default is SortFieldCreated, SortDescending (bd-ctu)
	tree.OpenSortPopup()

	// Select Created (already current) -> should toggle direction to ascending
	tree.SortPopupSelect()

	if tree.GetSortDirection() != SortAscending {
		t.Errorf("selecting current field should toggle direction to ascending, got %v", tree.GetSortDirection())
	}

	// Do it again -> should toggle back to descending
	tree.OpenSortPopup()
	tree.SortPopupSelect()

	if tree.GetSortDirection() != SortDescending {
		t.Errorf("selecting current field again should toggle back to descending, got %v", tree.GetSortDirection())
	}
}

// TestSortPopupRendering verifies the popup renders field names and indicators
func TestSortPopupRendering(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	tree.SetSize(80, 20)
	issues := []model.Issue{
		{ID: "a", Title: "A", Priority: 1, IssueType: model.TypeTask},
	}
	tree.Build(issues)
	tree.OpenSortPopup()

	view := tree.RenderSortPopup()

	// Should contain all field names
	for _, name := range []string{"Priority", "Created", "Updated", "Title", "Status", "Type", "Deps", "Deferred"} {
		if !strings.Contains(view, name) {
			t.Errorf("popup should contain field name %q, got:\n%s", name, view)
		}
	}
	if strings.Contains(view, "PageRank") {
		t.Errorf("popup contains unsupported PageRank sort:\n%s", view)
	}

	// Should contain a direction indicator for the current sort
	if !strings.Contains(view, "▲") && !strings.Contains(view, "▼") {
		t.Errorf("popup should contain a direction indicator, got:\n%s", view)
	}
}

// TestSortPopupCursorWrapsAtBottom verifies cursor doesn't go past last field
func TestSortPopupCursorWrapsAtBottom(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	issues := []model.Issue{
		{ID: "a", Title: "A", Priority: 1, IssueType: model.TypeTask},
	}
	tree.Build(issues)
	tree.OpenSortPopup()

	// Move to bottom
	for i := 0; i < int(NumSortFields)+5; i++ {
		tree.SortPopupDown()
	}
	if tree.SortPopupCursor() != int(NumSortFields)-1 {
		t.Errorf("expected cursor at last field (%d), got %d", int(NumSortFields)-1, tree.SortPopupCursor())
	}
}

// =============================================================================
// Flat mode toggle tests (bd-39v)
// =============================================================================

// newIsolatedTree creates a TreeModel with an isolated beadsDir to prevent
// stale tree-state.json files from affecting test results.
func newIsolatedTree(t *testing.T) TreeModel {
	t.Helper()
	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads"))
	return tree
}

// TestFlatModeDefault verifies flat mode is off by default
func TestFlatModeDefault(t *testing.T) {
	tree := newIsolatedTree(t)
	if tree.IsFlatMode() {
		t.Error("expected flat mode to be off by default")
	}
}

// TestToggleFlatMode verifies ToggleFlatMode flips the flag
func TestToggleFlatMode(t *testing.T) {
	tree := newIsolatedTree(t)
	tree.ToggleFlatMode()
	if !tree.IsFlatMode() {
		t.Error("expected flat mode to be on after toggle")
	}
	tree.ToggleFlatMode()
	if tree.IsFlatMode() {
		t.Error("expected flat mode to be off after second toggle")
	}
}

// TestFlatModeShowsAllNodesWithoutHierarchy verifies flat mode lists all nodes
// at depth 0 without parent-child nesting, even when tree has hierarchy
func TestFlatModeShowsAllNodesWithoutHierarchy(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "task-1", Title: "Task under Epic", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{
				{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild},
			},
		},
		{
			ID: "subtask-1", Title: "Subtask", Priority: 3, IssueType: model.TypeTask, CreatedAt: now.Add(2 * time.Hour),
			Dependencies: []*model.Dependency{
				{IssueID: "subtask-1", DependsOnID: "task-1", Type: model.DepParentChild},
			},
		},
	}

	tree := newIsolatedTree(t)
	tree.Build(issues)

	// Expand all so we can see the full hierarchy first
	tree.ExpandAll()
	if tree.NodeCount() != 3 {
		t.Fatalf("expected 3 visible nodes after expand all, got %d", tree.NodeCount())
	}

	// Now collapse all — only epic-1 visible
	tree.CollapseAll()
	if tree.NodeCount() != 1 {
		t.Fatalf("expected 1 visible node after collapse all, got %d", tree.NodeCount())
	}

	// Toggle flat mode — all 3 issues should be visible regardless of expand state
	tree.ToggleFlatMode()
	if tree.NodeCount() != 3 {
		t.Errorf("expected 3 visible nodes in flat mode (ignoring hierarchy), got %d", tree.NodeCount())
	}

	// Verify nodes in flat mode have no tree prefix (depth 0 behavior)
	for i := 0; i < tree.NodeCount(); i++ {
		node := tree.flatList[i]
		if node.Depth != 0 {
			t.Errorf("flat mode node[%d] %s has depth %d, expected 0", i, node.Issue.ID, node.Depth)
		}
	}
}

// =============================================================================
// Bookmark tests (bd-k4n)
// =============================================================================

// TestTreeToggleBookmark verifies toggling a bookmark on/off for the selected node
func TestTreeToggleBookmark(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "issue-1", Title: "Issue 1", Priority: 1, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour)},
		{ID: "issue-2", Title: "Issue 2", Priority: 2, IssueType: model.TypeTask, CreatedAt: now},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads"))
	tree.Build(issues)

	// Initially no bookmarks
	if len(tree.TreeBookmarkedIDs()) != 0 {
		t.Errorf("expected 0 bookmarks initially, got %d", len(tree.TreeBookmarkedIDs()))
	}

	// Toggle bookmark on issue-1 (cursor is on first item)
	tree.ToggleBookmark()
	bookmarks := tree.TreeBookmarkedIDs()
	if len(bookmarks) != 1 || bookmarks[0] != "issue-1" {
		t.Errorf("expected [issue-1] bookmarked, got %v", bookmarks)
	}

	// Toggle again to remove bookmark
	tree.ToggleBookmark()
	if len(tree.TreeBookmarkedIDs()) != 0 {
		t.Errorf("expected 0 bookmarks after toggle off, got %d", len(tree.TreeBookmarkedIDs()))
	}
}

// TestTreeCycleBookmarks verifies cycling through bookmarked nodes with 'B'
func TestTreeCycleBookmarks(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "issue-0", Title: "Issue 0", Priority: 1, IssueType: model.TypeTask, CreatedAt: now.Add(3 * time.Hour)},
		{ID: "issue-1", Title: "Issue 1", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(2 * time.Hour)},
		{ID: "issue-2", Title: "Issue 2", Priority: 3, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour)},
		{ID: "issue-3", Title: "Issue 3", Priority: 4, IssueType: model.TypeTask, CreatedAt: now},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads"))
	tree.Build(issues)

	// Bookmark issue-1 and issue-3
	tree.MoveDown() // cursor on issue-1
	tree.ToggleBookmark()
	tree.MoveDown() // cursor on issue-2
	tree.MoveDown() // cursor on issue-3
	tree.ToggleBookmark()

	// Go back to top
	tree.JumpToTop()
	if tree.GetSelectedID() != "issue-0" {
		t.Fatalf("expected cursor on issue-0, got %s", tree.GetSelectedID())
	}

	// Cycle to next bookmark -> should jump to issue-1
	tree.CycleBookmark()
	if tree.GetSelectedID() != "issue-1" {
		t.Errorf("expected cursor on issue-1 after first CycleBookmark, got %s", tree.GetSelectedID())
	}

	// Cycle again -> should jump to issue-3
	tree.CycleBookmark()
	if tree.GetSelectedID() != "issue-3" {
		t.Errorf("expected cursor on issue-3 after second CycleBookmark, got %s", tree.GetSelectedID())
	}

	// Cycle again -> should wrap around to issue-1
	tree.CycleBookmark()
	if tree.GetSelectedID() != "issue-1" {
		t.Errorf("expected cursor on issue-1 after wrap CycleBookmark, got %s", tree.GetSelectedID())
	}
}

// TestTreeCycleBookmarkEmpty verifies CycleBookmark does nothing with no bookmarks
func TestTreeCycleBookmarkEmpty(t *testing.T) {
	issues := []model.Issue{
		{ID: "issue-0", Title: "Issue 0", Priority: 1, IssueType: model.TypeTask},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads"))
	tree.Build(issues)

	// No bookmarks - CycleBookmark should not crash and cursor stays
	tree.CycleBookmark()
	if tree.GetSelectedID() != "issue-0" {
		t.Errorf("expected cursor on issue-0 (unchanged), got %s", tree.GetSelectedID())
	}
}

// TestTreeBookmarkIndicatorInView verifies bookmarked nodes show a visual indicator
func TestTreeBookmarkIndicatorInView(t *testing.T) {
	issues := []model.Issue{
		{ID: "issue-1", Title: "Bookmarked Issue", Priority: 1, IssueType: model.TypeTask},
		{ID: "issue-2", Title: "Normal Issue", Priority: 2, IssueType: model.TypeTask},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads"))
	tree.Build(issues)
	tree.SetSize(120, 20)

	// Bookmark issue-1
	tree.ToggleBookmark()

	view := tree.View()

	// The bookmarked node should have a star indicator
	if !strings.Contains(view, "\u2605") { // ★ character
		t.Errorf("expected bookmark indicator (★) in view for bookmarked node, got:\n%s", view)
	}
}

// TestTreeBookmarkPersistence verifies bookmarks are saved/loaded from tree-state.json
func TestTreeBookmarkPersistence(t *testing.T) {
	tmpDir := t.TempDir()
	beadsDir := filepath.Join(tmpDir, ".beads")

	issues := []model.Issue{
		{ID: "root-1", Title: "Root 1", Status: model.StatusOpen, IssueType: model.TypeEpic},
		{ID: "child-1", Title: "Child 1", Status: model.StatusOpen, IssueType: model.TypeTask,
			Dependencies: []*model.Dependency{{IssueID: "child-1", DependsOnID: "root-1", Type: model.DepParentChild}}},
	}

	// Build tree with bookmark
	theme := DefaultTheme(lipgloss.NewRenderer(nil))
	tree := NewTreeModel(theme)
	tree.SetBeadsDir(beadsDir)
	tree.Build(issues)

	// Bookmark root-1
	tree.ToggleBookmark()

	// Read state file and verify bookmarks field
	statePath := filepath.Join(beadsDir, "tree-state.json")
	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("Failed to read state file: %v", err)
	}

	// The state file should contain a bookmarks field
	if !strings.Contains(string(data), "bookmarks") {
		t.Errorf("expected 'bookmarks' in state file, got:\n%s", string(data))
	}

	// Build a new tree from same issues and verify bookmark is restored
	tree2 := NewTreeModel(theme)
	tree2.SetBeadsDir(beadsDir)
	tree2.Build(issues)

	bookmarks := tree2.TreeBookmarkedIDs()
	if len(bookmarks) != 1 || bookmarks[0] != "root-1" {
		t.Errorf("expected [root-1] restored from persistence, got %v", bookmarks)
	}
}

// TestTreeBookmarkNoEffectOnEmpty verifies ToggleBookmark on empty tree doesn't crash
func TestTreeBookmarkNoEffectOnEmpty(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads"))
	tree.Build(nil)

	// Should not panic
	tree.ToggleBookmark()
	tree.CycleBookmark()

	if len(tree.TreeBookmarkedIDs()) != 0 {
		t.Error("expected 0 bookmarks on empty tree")
	}
}

// =============================================================================
// Follow mode tests (bd-c0c)
// =============================================================================

// TestTreeFollowModeToggle verifies 'F' toggles follow mode
func TestTreeFollowModeToggle(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads"))
	tree.Build(nil)

	if tree.GetFollowMode() {
		t.Error("expected follow mode off initially")
	}

	tree.ToggleFollowMode()
	if !tree.GetFollowMode() {
		t.Error("expected follow mode on after toggle")
	}

	tree.ToggleFollowMode()
	if tree.GetFollowMode() {
		t.Error("expected follow mode off after second toggle")
	}
}

// TestTreeFollowModeDetectsNewIssue verifies auto-reveal when a new issue appears
func TestTreeFollowModeDetectsNewIssue(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "task-1", Title: "Task 1", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads"))
	tree.Build(issues)
	tree.ToggleFollowMode()

	// Establish baseline
	oldIDs := []string{"epic-1", "task-1"}
	tree.DetectAndFollowChanges(oldIDs)

	// Simulate adding a new issue
	newIssues := []model.Issue{
		{ID: "epic-1", Title: "Epic", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "task-1", Title: "Task 1", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
		{
			ID: "task-new", Title: "New Task", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(2 * time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-new", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
	}
	tree.Build(newIssues)

	newIDs := []string{"epic-1", "task-1", "task-new"}
	followedID := tree.DetectAndFollowChanges(newIDs)

	if followedID != "task-new" {
		t.Errorf("expected follow to reveal task-new, got %q", followedID)
	}
	if tree.GetSelectedID() != "task-new" {
		t.Errorf("expected cursor on task-new after follow, got %s", tree.GetSelectedID())
	}
}

// TestFlatModePreservesSortMode verifies flat mode respects the current sort order
func TestFlatModePreservesSortMode(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "a", Title: "A", Priority: 3, IssueType: model.TypeTask, CreatedAt: now.Add(2 * time.Hour)},
		{ID: "b", Title: "B", Priority: 1, IssueType: model.TypeTask, CreatedAt: now},
		{ID: "c", Title: "C", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour)},
	}

	tree := newIsolatedTree(t)
	tree.Build(issues)

	// In default sort mode (created descending, bd-ctu), order should be a(+2h), c(+1h), b(now)
	tree.ToggleFlatMode()
	if tree.NodeCount() != 3 {
		t.Fatalf("expected 3 nodes, got %d", tree.NodeCount())
	}

	expectedOrder := []string{"a", "c", "b"}
	for i, expected := range expectedOrder {
		got := tree.flatList[i].Issue.ID
		if got != expected {
			t.Errorf("flat mode node[%d]: expected %s, got %s", i, expected, got)
		}
	}
}

// TestFlatModePreservesFilter verifies flat mode respects the current filter
func TestFlatModePreservesFilter(t *testing.T) {
	issues := []model.Issue{
		{ID: "open-1", Title: "Open", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
		{ID: "closed-1", Title: "Closed", Priority: 2, IssueType: model.TypeTask, Status: model.StatusClosed},
	}

	tree := newIsolatedTree(t)
	tree.Build(issues)

	// Apply "open" filter first, then toggle flat mode
	tree.ApplyFilter("open")
	tree.ToggleFlatMode()

	// Should only show open issue
	if tree.NodeCount() != 1 {
		t.Errorf("expected 1 node with open filter in flat mode, got %d", tree.NodeCount())
	}
}

// TestTreeFilterPredicateNegation verifies negated predicate structure
func TestTreeFilterPredicateNegation(t *testing.T) {
	preds := ParseFilterPredicates("!status:closed")
	if len(preds) != 1 {
		t.Fatalf("expected 1 predicate, got %d", len(preds))
	}
	if !preds[0].Negated {
		t.Error("expected predicate to be negated")
	}
	if preds[0].Field != "status" {
		t.Errorf("expected field 'status', got %q", preds[0].Field)
	}
	if preds[0].Value != "closed" {
		t.Errorf("expected value 'closed', got %q", preds[0].Value)
	}
}

// TestTreeFilterPredicatePlainText verifies plain text predicate
func TestTreeFilterPredicatePlainText(t *testing.T) {
	preds := ParseFilterPredicates("login page")
	if len(preds) != 1 {
		t.Fatalf("expected 1 predicate (plain text is single), got %d", len(preds))
	}
	if preds[0].Field != "" {
		t.Errorf("expected empty field for plain text, got %q", preds[0].Field)
	}
	if preds[0].Value != "login page" {
		t.Errorf("expected value 'login page', got %q", preds[0].Value)
	}
}

// TestTreeAdvancedFilterStatusOpen verifies status:open filter
func TestTreeAdvancedFilterStatusOpen(t *testing.T) {
	issues := []model.Issue{
		{ID: "open-1", Title: "Open", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
		{ID: "closed-1", Title: "Closed", Priority: 2, IssueType: model.TypeTask, Status: model.StatusClosed},
		{ID: "wip-1", Title: "WIP", Priority: 1, IssueType: model.TypeTask, Status: model.StatusInProgress},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	tree.ApplyAdvancedFilter("status:open")
	if tree.NodeCount() != 1 {
		t.Errorf("expected 1 node with status:open, got %d", tree.NodeCount())
	}
	if tree.flatList[0].Issue.ID != "open-1" {
		t.Errorf("expected open-1, got %s", tree.flatList[0].Issue.ID)
	}
}

// TestFlatModeViewIndicator verifies the view shows a [FLAT] indicator in flat mode
// and no [TREE] badge in tree mode (bd-4s6: tree is default, no badge needed)
func TestFlatModeViewIndicator(t *testing.T) {
	issues := []model.Issue{
		{ID: "test-1", Title: "Test", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
	}

	tree := newIsolatedTree(t)
	tree.Build(issues)
	tree.SetSize(100, 20)

	// Tree mode: no [TREE] badge (it's the default)
	view := tree.View()
	if strings.Contains(view, "[TREE]") {
		t.Errorf("tree mode should not show [TREE] badge (it's the default)")
	}

	// Flat mode should show FLAT indicator
	tree.ToggleFlatMode()
	view = tree.View()
	if !strings.Contains(view, "[LIST]") {
		t.Errorf("expected [LIST] badge in list mode view")
	}
}

// TestFlatModeToggleBackRestoresTree verifies toggling back restores hierarchy
func TestFlatModeToggleBackRestoresTree(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "task-1", Title: "Task", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{
				{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild},
			},
		},
	}

	tree := newIsolatedTree(t)
	tree.Build(issues)

	// Record tree mode state
	treeCount := tree.NodeCount()

	// Toggle to flat, then back to tree
	tree.ToggleFlatMode()
	tree.ToggleFlatMode()

	// Should restore tree hierarchy
	if tree.NodeCount() != treeCount {
		t.Errorf("expected %d nodes after restoring tree mode, got %d", treeCount, tree.NodeCount())
	}

	// Verify hierarchy is restored (task-1 should have depth > 0)
	for _, node := range tree.flatList {
		if node.Issue.ID == "task-1" && node.Depth == 0 {
			t.Error("expected task-1 to have depth > 0 in restored tree mode")
		}
	}
}

// =============================================================================
// Sticky scroll tests (bd-2z9)
// =============================================================================

// TestStickyScrollNoParentOffScreen verifies no sticky header when parent is visible
func TestStickyScrollNoParentOffScreen(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic One", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "task-1", Title: "Task One", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{
				{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild},
			},
		},
	}

	tree := newIsolatedTree(t)
	tree.Build(issues)
	tree.SetSize(100, 20) // Large viewport - everything visible

	// Select task-1 (child) — parent epic-1 is visible on screen
	tree.MoveDown()
	if tree.GetSelectedID() != "task-1" {
		t.Fatalf("expected task-1 selected, got %s", tree.GetSelectedID())
	}

	// No sticky lines should be generated since parent is visible
	lines := tree.StickyScrollLines()
	if len(lines) != 0 {
		t.Errorf("expected 0 sticky lines when parent is visible, got %d", len(lines))
	}
}

// TestStickyScrollParentOffScreen verifies sticky header appears when parent scrolls off
func TestStickyScrollParentOffScreen(t *testing.T) {
	now := time.Now()

	// Create a deep tree with enough nodes to force scrolling
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic One", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
	}
	// Add 20 children under epic-1 so the parent scrolls off screen
	for i := 0; i < 20; i++ {
		issues = append(issues, model.Issue{
			ID:        fmt.Sprintf("task-%02d", i),
			Title:     fmt.Sprintf("Task %02d", i),
			Priority:  2,
			IssueType: model.TypeTask,
			CreatedAt: now.Add(time.Duration(i+1) * time.Hour),
			Dependencies: []*model.Dependency{
				{IssueID: fmt.Sprintf("task-%02d", i), DependsOnID: "epic-1", Type: model.DepParentChild},
			},
		})
	}

	tree := newIsolatedTree(t)
	tree.Build(issues)
	tree.SetSize(100, 10) // Small viewport — will need scrolling

	// Move cursor down until parent scrolls off screen
	for i := 0; i < 15; i++ {
		tree.MoveDown()
	}

	// Parent epic-1 should now be off screen
	start, _ := tree.visibleRange()
	if start == 0 {
		t.Fatal("expected viewport to have scrolled past the parent")
	}

	// Sticky lines should contain parent info
	lines := tree.StickyScrollLines()
	if len(lines) == 0 {
		t.Error("expected sticky scroll lines when parent is off screen")
	}

	// The sticky line should reference the parent issue
	found := false
	for _, line := range lines {
		if strings.Contains(line, "Epic One") || strings.Contains(line, "epic-1") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("sticky lines should reference parent 'Epic One', got: %v", lines)
	}
}

// TestStickyScrollMaxLines verifies sticky scroll is limited to 2 lines max
func TestStickyScrollMaxLines(t *testing.T) {
	now := time.Now()

	// Create a deeply nested tree: epic -> feature -> task -> many subtasks
	issues := []model.Issue{
		{ID: "epic", Title: "Epic", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "feature", Title: "Feature", Priority: 1, IssueType: model.TypeFeature, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{
				{IssueID: "feature", DependsOnID: "epic", Type: model.DepParentChild},
			},
		},
		{
			ID: "task", Title: "Task", Priority: 1, IssueType: model.TypeTask, CreatedAt: now.Add(2 * time.Hour),
			Dependencies: []*model.Dependency{
				{IssueID: "task", DependsOnID: "feature", Type: model.DepParentChild},
			},
		},
	}
	// Add subtasks under task
	for i := 0; i < 20; i++ {
		issues = append(issues, model.Issue{
			ID:        fmt.Sprintf("sub-%02d", i),
			Title:     fmt.Sprintf("Subtask %02d", i),
			Priority:  2,
			IssueType: model.TypeTask,
			CreatedAt: now.Add(time.Duration(i+3) * time.Hour),
			Dependencies: []*model.Dependency{
				{IssueID: fmt.Sprintf("sub-%02d", i), DependsOnID: "task", Type: model.DepParentChild},
			},
		})
	}

	tree := newIsolatedTree(t)
	tree.Build(issues)
	tree.SetSize(100, 10) // Small viewport

	// Expand all nodes to make subtasks visible
	tree.ExpandAll()

	// Move cursor far down so all ancestors scroll off
	for i := 0; i < 18; i++ {
		tree.MoveDown()
	}

	lines := tree.StickyScrollLines()

	// Should be at most 2 lines (don't consume too much viewport space)
	if len(lines) > 2 {
		t.Errorf("expected at most 2 sticky scroll lines, got %d", len(lines))
	}
}

// TestStickyScrollInFlatMode verifies no sticky scroll in flat mode
func TestStickyScrollInFlatMode(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "task-1", Title: "Task", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{
				{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild},
			},
		},
	}

	tree := newIsolatedTree(t)
	tree.Build(issues)
	tree.SetSize(100, 10)

	// Switch to flat mode
	tree.ToggleFlatMode()

	lines := tree.StickyScrollLines()
	if len(lines) != 0 {
		t.Errorf("expected 0 sticky lines in flat mode, got %d", len(lines))
	}
}

// TestStickyScrollRenderedInView verifies sticky scroll appears in the View output
func TestStickyScrollRenderedInView(t *testing.T) {
	now := time.Now()

	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic One", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
	}
	for i := 0; i < 20; i++ {
		issues = append(issues, model.Issue{
			ID:        fmt.Sprintf("task-%02d", i),
			Title:     fmt.Sprintf("Task %02d", i),
			Priority:  2,
			IssueType: model.TypeTask,
			CreatedAt: now.Add(time.Duration(i+1) * time.Hour),
			Dependencies: []*model.Dependency{
				{IssueID: fmt.Sprintf("task-%02d", i), DependsOnID: "epic-1", Type: model.DepParentChild},
			},
		})
	}

	tree := newIsolatedTree(t)
	tree.Build(issues)
	tree.SetSize(100, 10)

	// Scroll down past parent
	for i := 0; i < 15; i++ {
		tree.MoveDown()
	}

	view := tree.View()
	// The view should contain some indicator of the sticky parent
	// The sticky parent line contains the parent's title in a muted style
	if !strings.Contains(view, "Epic One") {
		t.Errorf("expected sticky parent 'Epic One' in view output when parent is scrolled off-screen")
	}
}

// TestTreeAdvancedFilterNegation verifies !status:closed filter
func TestTreeAdvancedFilterNegation(t *testing.T) {
	issues := []model.Issue{
		{ID: "open-1", Title: "Open", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
		{ID: "closed-1", Title: "Closed", Priority: 2, IssueType: model.TypeTask, Status: model.StatusClosed},
		{ID: "wip-1", Title: "WIP", Priority: 1, IssueType: model.TypeTask, Status: model.StatusInProgress},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	tree.ApplyAdvancedFilter("!status:closed")
	if tree.NodeCount() != 2 {
		t.Errorf("expected 2 nodes with !status:closed, got %d", tree.NodeCount())
		for i := 0; i < tree.NodeCount(); i++ {
			t.Logf("  visible[%d]: %s (%s)", i, tree.flatList[i].Issue.ID, tree.flatList[i].Issue.Status)
		}
	}
}

// TestTreeAdvancedFilterPriority verifies priority:N filter
func TestTreeAdvancedFilterPriority(t *testing.T) {
	issues := []model.Issue{
		{ID: "p1", Title: "P1 Item", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
		{ID: "p2", Title: "P2 Item", Priority: 2, IssueType: model.TypeTask, Status: model.StatusOpen},
		{ID: "p3", Title: "P3 Item", Priority: 3, IssueType: model.TypeTask, Status: model.StatusOpen},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	tree.ApplyAdvancedFilter("priority:1")
	if tree.NodeCount() != 1 {
		t.Errorf("expected 1 node with priority:1, got %d", tree.NodeCount())
	}
	if tree.flatList[0].Issue.ID != "p1" {
		t.Errorf("expected p1, got %s", tree.flatList[0].Issue.ID)
	}
}

// TestTreeAdvancedFilterType verifies type:epic filter
func TestTreeAdvancedFilterType(t *testing.T) {
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic", Priority: 1, IssueType: model.TypeEpic, Status: model.StatusOpen},
		{ID: "task-1", Title: "Task", Priority: 2, IssueType: model.TypeTask, Status: model.StatusOpen},
		{ID: "bug-1", Title: "Bug", Priority: 1, IssueType: model.TypeBug, Status: model.StatusOpen},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	tree.ApplyAdvancedFilter("type:epic")
	if tree.NodeCount() != 1 {
		t.Errorf("expected 1 node with type:epic, got %d", tree.NodeCount())
	}
	if tree.flatList[0].Issue.ID != "epic-1" {
		t.Errorf("expected epic-1, got %s", tree.flatList[0].Issue.ID)
	}
}

// TestTreeAdvancedFilterCombined verifies combined filters
func TestTreeAdvancedFilterCombined(t *testing.T) {
	issues := []model.Issue{
		{ID: "open-p1", Title: "Open P1", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
		{ID: "closed-p1", Title: "Closed P1", Priority: 1, IssueType: model.TypeTask, Status: model.StatusClosed},
		{ID: "open-p2", Title: "Open P2", Priority: 2, IssueType: model.TypeTask, Status: model.StatusOpen},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	tree.ApplyAdvancedFilter("priority:1 !status:closed")
	if tree.NodeCount() != 1 {
		t.Errorf("expected 1 node with priority:1 !status:closed, got %d", tree.NodeCount())
		for i := 0; i < tree.NodeCount(); i++ {
			t.Logf("  visible[%d]: %s", i, tree.flatList[i].Issue.ID)
		}
	}
	if tree.NodeCount() > 0 && tree.flatList[0].Issue.ID != "open-p1" {
		t.Errorf("expected open-p1, got %s", tree.flatList[0].Issue.ID)
	}
}

// TestTreeAdvancedFilterPlainTextFuzzy verifies plain text works as fuzzy title search
func TestTreeAdvancedFilterPlainTextFuzzy(t *testing.T) {
	issues := []model.Issue{
		{ID: "login-1", Title: "Fix login page", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
		{ID: "signup-1", Title: "Add signup flow", Priority: 2, IssueType: model.TypeTask, Status: model.StatusOpen},
		{ID: "logout-1", Title: "Logout button broken", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	tree.ApplyAdvancedFilter("login")
	if tree.NodeCount() != 1 {
		t.Errorf("expected 1 node matching 'login', got %d", tree.NodeCount())
	}
	if tree.NodeCount() > 0 && tree.flatList[0].Issue.ID != "login-1" {
		t.Errorf("expected login-1, got %s", tree.flatList[0].Issue.ID)
	}
}

// TestTreeAdvancedFilterClearRestores verifies clearing the filter restores the tree
func TestTreeAdvancedFilterClearRestores(t *testing.T) {
	issues := []model.Issue{
		{ID: "a", Title: "A", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
		{ID: "b", Title: "B", Priority: 2, IssueType: model.TypeTask, Status: model.StatusClosed},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	tree.ApplyAdvancedFilter("status:open")
	if tree.NodeCount() != 1 {
		t.Fatalf("expected 1 node with filter, got %d", tree.NodeCount())
	}

	tree.ApplyAdvancedFilter("")
	if tree.NodeCount() != 2 {
		t.Errorf("expected 2 nodes after clearing filter, got %d", tree.NodeCount())
	}
}

// TestTreeMarkRenderIndicator verifies marked nodes show visual marker in View()
func TestTreeMarkRenderIndicator(t *testing.T) {
	issues := []model.Issue{
		{ID: "item-1", Title: "Item 1", Priority: 1, IssueType: model.TypeTask},
		{ID: "item-2", Title: "Item 2", Priority: 2, IssueType: model.TypeTask},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)
	tree.SetSize(100, 20)

	// Mark first item
	tree.ToggleMark()

	view := tree.View()
	// The marked item should have a visual marker (e.g., "●")
	if !strings.Contains(view, "●") {
		t.Errorf("expected mark indicator '●' in view for marked item, got:\n%s", view)
	}
}

// TestTreeFollowModeOffDoesNotFollow verifies no auto-reveal when follow mode is off
func TestTreeFollowModeOffDoesNotFollow(t *testing.T) {
	issues := []model.Issue{
		{ID: "issue-1", Title: "Issue 1", Priority: 1, IssueType: model.TypeTask},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads"))
	tree.Build(issues)

	// Follow mode is off (default)
	oldIDs := []string{"issue-1"}
	tree.DetectAndFollowChanges(oldIDs)

	// Add new issue
	newIssues := []model.Issue{
		{ID: "issue-1", Title: "Issue 1", Priority: 1, IssueType: model.TypeTask},
		{ID: "issue-2", Title: "Issue 2", Priority: 2, IssueType: model.TypeTask},
	}
	tree.Build(newIssues)

	newIDs := []string{"issue-1", "issue-2"}
	followedID := tree.DetectAndFollowChanges(newIDs)

	if followedID != "" {
		t.Errorf("expected no follow when mode is off, got %q", followedID)
	}
}

// TestTreeFollowModeNoChangeNoFollow verifies no action when issue list is unchanged
func TestTreeFollowModeNoChangeNoFollow(t *testing.T) {
	issues := []model.Issue{
		{ID: "issue-1", Title: "Issue 1", Priority: 1, IssueType: model.TypeTask},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads"))
	tree.Build(issues)
	tree.ToggleFollowMode()

	ids := []string{"issue-1"}
	tree.DetectAndFollowChanges(ids)

	// Same IDs again — no change
	followedID := tree.DetectAndFollowChanges(ids)
	if followedID != "" {
		t.Errorf("expected no follow when IDs unchanged, got %q", followedID)
	}
}

// TestTreeFollowModeIndicatorInView verifies [FOLLOW] badge when follow mode is active
func TestTreeFollowModeIndicatorInView(t *testing.T) {
	issues := []model.Issue{
		{ID: "issue-1", Title: "Issue 1", Priority: 1, IssueType: model.TypeTask},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads"))
	tree.Build(issues)
	tree.SetSize(100, 20)

	// No follow mode -> no badge
	view := tree.View()
	if strings.Contains(view, "FOLLOW") {
		t.Error("expected no FOLLOW badge when follow mode is off")
	}

	// Enable follow mode
	tree.ToggleFollowMode()
	view = tree.View()
	if !strings.Contains(view, "FOLLOW") {
		t.Errorf("expected FOLLOW badge when follow mode is on, got:\n%s", view)
	}
}

// TestTreeFollowModeExpandsCollapsedParent verifies auto-expand of collapsed parents
func TestTreeFollowModeExpandsCollapsedParent(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "task-1", Title: "Task 1", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads"))
	tree.Build(issues)
	tree.ToggleFollowMode()

	// Collapse the parent
	tree.CollapseAll()
	if tree.NodeCount() != 1 {
		t.Fatalf("expected 1 node after collapse, got %d", tree.NodeCount())
	}

	// Establish baseline
	oldIDs := []string{"epic-1", "task-1"}
	tree.DetectAndFollowChanges(oldIDs)

	// Add a child under epic-1
	newIssues := []model.Issue{
		{ID: "epic-1", Title: "Epic", Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
		{
			ID: "task-1", Title: "Task 1", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
		{
			ID: "task-new", Title: "New Task", Priority: 2, IssueType: model.TypeTask, CreatedAt: now.Add(2 * time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-new", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
	}
	tree.Build(newIssues)

	newIDs := []string{"epic-1", "task-1", "task-new"}
	followedID := tree.DetectAndFollowChanges(newIDs)

	if followedID != "task-new" {
		t.Errorf("expected follow to reveal task-new, got %q", followedID)
	}
	// Parent should have been expanded to make task-new visible
	if tree.NodeCount() < 3 {
		t.Errorf("expected at least 3 visible nodes (parent expanded), got %d", tree.NodeCount())
	}
}

// TestTreeConnectorAlignmentOnSelectedRow verifies that tree connector characters
// (│, ├, └) on the selected row align with the same characters on non-selected
// sibling rows. Regression test for bd-6yz.
func TestTreeConnectorAlignmentOnSelectedRow(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{ID: "epic-1", Title: "Parent Epic", Priority: 1, IssueType: model.TypeEpic, Status: model.StatusOpen, CreatedAt: now.Add(2 * time.Hour)},
		{
			ID: "task-1", Title: "First Child", Priority: 2, IssueType: model.TypeTask, Status: model.StatusOpen, CreatedAt: now.Add(time.Hour),
			Dependencies: []*model.Dependency{{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
		{
			ID: "task-2", Title: "Second Child", Priority: 2, IssueType: model.TypeTask, Status: model.StatusOpen, CreatedAt: now,
			Dependencies: []*model.Dependency{{IssueID: "task-2", DependsOnID: "epic-1", Type: model.DepParentChild}},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(filepath.Join(t.TempDir(), ".beads"))
	tree.Build(issues)
	tree.SetSize(120, 30)

	// Select the first child (index 1 in flatList: epic=0, task-1=1, task-2=2)
	tree.MoveDown()

	if tree.GetSelectedID() != "task-1" {
		t.Fatalf("expected task-1 selected, got %q", tree.GetSelectedID())
	}

	view := tree.View()
	lines := strings.Split(view, "\n")

	// Find lines containing the child tasks by their titles (bd-03l: IDs are now short suffixes at end)
	var task1Line, task2Line string
	for _, line := range lines {
		plain := stripANSI(line)
		if strings.Contains(plain, "First Child") {
			task1Line = plain
		}
		if strings.Contains(plain, "Second Child") {
			task2Line = plain
		}
	}

	if task1Line == "" || task2Line == "" {
		t.Fatalf("could not find First Child and Second Child lines in view output:\n%s", view)
	}

	// Find the column position of the branch connector (├ or └) in each line.
	// Both siblings should have their connector at the same column.
	findConnectorCol := func(line string) int {
		for i, r := range []rune(line) {
			if r == '├' || r == '└' || r == '│' {
				return i
			}
		}
		return -1
	}

	col1 := findConnectorCol(task1Line)
	col2 := findConnectorCol(task2Line)

	if col1 == -1 || col2 == -1 {
		t.Fatalf("could not find connector chars: task-1 col=%d, task-2 col=%d\ntask-1: %q\ntask-2: %q", col1, col2, task1Line, task2Line)
	}

	if col1 != col2 {
		t.Errorf("tree connectors misaligned: task-1 connector at column %d, task-2 at column %d\ntask-1: %q\ntask-2: %q", col1, col2, task1Line, task2Line)
	}
}

// =============================================================================
// Default view on launch (bd-dxc)
// =============================================================================

// TestTreeViewIsDefaultOnLaunch verifies that NewModel starts in tree view
// rather than list view, with the tree properly built and focused.
func TestTreeViewIsDefaultOnLaunch(t *testing.T) {
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic One", Priority: 1, IssueType: model.TypeEpic, Status: model.StatusOpen},
		{
			ID: "task-1", Title: "Task under Epic", Priority: 2, IssueType: model.TypeTask, Status: model.StatusOpen,
			Dependencies: []*model.Dependency{
				{IssueID: "task-1", DependsOnID: "epic-1", Type: model.DepParentChild},
			},
		},
		{ID: "task-2", Title: "Standalone Task", Priority: 3, IssueType: model.TypeTask, Status: model.StatusOpen},
	}

	m := NewModel(issues, "")

	// Focus should be tree, not list
	if m.focused != focusTree {
		t.Errorf("expected focused = focusTree, got %v (FocusState = %q)", m.focused, m.FocusState())
	}

	// treeViewActive flag should be set
	if !m.treeViewActive {
		t.Error("expected treeViewActive = true on launch")
	}

	// Tree should be built with nodes visible
	if m.TreeNodeCount() == 0 {
		t.Error("expected tree to have visible nodes after build, got 0")
	}
}

// TestTreeViewPermanentNoToggle verifies that 'E' is a no-op from tree (bd-8hw.4).
func TestTreeViewPermanentNoToggle(t *testing.T) {
	issues := []model.Issue{
		{ID: "bv-1", Title: "Issue One", Priority: 1, IssueType: model.TypeTask, Status: model.StatusOpen},
	}

	m := NewModel(issues, "")

	// Should start in tree
	if m.FocusState() != "tree" {
		t.Fatalf("expected initial focus = tree, got %q", m.FocusState())
	}

	// Press 'E' — no-op, tree is permanent (bd-8hw.4)
	newM, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'E'}})
	m = newM.(Model)

	if m.FocusState() != "tree" {
		t.Errorf("after pressing 'E', expected focus = tree (permanent), got %q", m.FocusState())
	}
	if !m.treeViewActive {
		t.Error("treeViewActive should still be true (permanent)")
	}
}

// TestTreeDefaultSortCreatedDesc verifies that the default sort order is
// Created/Descending (newest first) in the tree view (bd-2ty).
// This is a regression test: the tree was sorting by priority instead of
// by creation date descending because buildIssueTreeNodes used a hardcoded
// priority-based sort and Build() never re-sorted using the model's configured
// sortField/sortDirection.
func TestTreeDefaultSortCreatedDesc(t *testing.T) {
	now := time.Now()

	// Create issues with different creation dates and priorities.
	// If sorted by priority, the order would be: P0, P1, P2
	// If sorted by created desc, the order should be: newest, middle, oldest
	issues := []model.Issue{
		{
			ID:        "old-1",
			Title:     "Oldest issue",
			Priority:  0, // Highest priority
			IssueType: model.TypeTask,
			CreatedAt: now.Add(-3 * time.Hour),
		},
		{
			ID:        "mid-2",
			Title:     "Middle issue",
			Priority:  1,
			IssueType: model.TypeTask,
			CreatedAt: now.Add(-1 * time.Hour),
		},
		{
			ID:        "new-3",
			Title:     "Newest issue",
			Priority:  2, // Lowest priority
			IssueType: model.TypeTask,
			CreatedAt: now,
		},
	}

	tree := NewTreeModel(newTreeTestTheme())

	// Verify default sort settings
	if tree.GetSortField() != SortFieldCreated {
		t.Fatalf("expected default sort field = SortFieldCreated, got %v", tree.GetSortField())
	}
	if tree.GetSortDirection() != SortDescending {
		t.Fatalf("expected default sort direction = SortDescending, got %v", tree.GetSortDirection())
	}

	tree.Build(issues)

	// The flat list should be ordered newest-first (created descending).
	if tree.NodeCount() != 3 {
		t.Fatalf("expected 3 nodes, got %d", tree.NodeCount())
	}

	// Navigate through the flat list and collect issue IDs in display order.
	var displayOrder []string
	for i := 0; i < tree.NodeCount(); i++ {
		tree.cursor = i
		issue := tree.SelectedIssue()
		if issue == nil {
			t.Fatalf("node at index %d has nil issue", i)
		}
		displayOrder = append(displayOrder, issue.ID)
	}

	// Expected: newest first (created descending)
	expectedOrder := []string{"new-3", "mid-2", "old-1"}
	for i, expected := range expectedOrder {
		if displayOrder[i] != expected {
			t.Errorf("position %d: expected %s, got %s (display order: %v)",
				i, expected, displayOrder[i], displayOrder)
		}
	}
}

// TestTreeDefaultSortCreatedDescWithHierarchy verifies that the default sort
// (Created/Descending) works correctly with parent-child hierarchies (bd-2ty).
// Roots rank by the newest creation date in their subtree (bd-bb29); epic
// children use ascending titles.
func TestTreeDefaultSortCreatedDescWithHierarchy(t *testing.T) {
	now := time.Now()

	issues := []model.Issue{
		{
			ID:        "epic-old",
			Title:     "Old Epic",
			Priority:  0,
			IssueType: model.TypeEpic,
			CreatedAt: now.Add(-5 * time.Hour),
		},
		{
			ID:        "epic-new",
			Title:     "New Epic",
			Priority:  1,
			IssueType: model.TypeEpic,
			CreatedAt: now.Add(-1 * time.Hour),
		},
		{
			// Child of old epic, created recently
			ID:        "child-new",
			Title:     "New Child",
			Priority:  2,
			IssueType: model.TypeTask,
			CreatedAt: now,
			Dependencies: []*model.Dependency{
				{IssueID: "child-new", DependsOnID: "epic-old", Type: model.DepParentChild},
			},
		},
		{
			// Child of old epic, created long ago
			ID:        "child-old",
			Title:     "Old Child",
			Priority:  0,
			IssueType: model.TypeTask,
			CreatedAt: now.Add(-4 * time.Hour),
			Dependencies: []*model.Dependency{
				{IssueID: "child-old", DependsOnID: "epic-old", Type: model.DepParentChild},
			},
		},
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)

	// Collect display order. With created desc:
	// Root order: epic-old first, because child-new is the newest issue
	// Under epic-old: child-new (New Child) before child-old (Old Child)
	var displayOrder []string
	for i := 0; i < tree.NodeCount(); i++ {
		tree.cursor = i
		issue := tree.SelectedIssue()
		if issue == nil {
			t.Fatalf("node at index %d has nil issue", i)
		}
		displayOrder = append(displayOrder, issue.ID)
	}

	// Verify root ordering: the epic with the newest subtree first
	rootOrder := []string{}
	for _, id := range displayOrder {
		if id == "epic-old" || id == "epic-new" {
			rootOrder = append(rootOrder, id)
		}
	}
	if len(rootOrder) < 2 || rootOrder[0] != "epic-old" {
		t.Errorf("expected epic-old before epic-new in root order, got %v (full: %v)", rootOrder, displayOrder)
	}

	// Verify alphabetical child ordering under epic-old.
	childOrder := []string{}
	for _, id := range displayOrder {
		if id == "child-new" || id == "child-old" {
			childOrder = append(childOrder, id)
		}
	}
	if len(childOrder) < 2 || childOrder[0] != "child-new" {
		t.Errorf("expected child-new before child-old in child order, got %v (full: %v)", childOrder, displayOrder)
	}
}

func TestCompareNaturalTitle(t *testing.T) {
	for _, pair := range [][2]string{
		{"[epic.2] Z", "[epic.10] A"},
		{"Phase 2", "Phase 10"},
		{"alpha", "Beta"},
		{"[epic.1.2] Step", "[epic.1.10] Step"},
		{"Step 99999999999999999999", "Step 100000000000000000000"},
		{"Step 02 A", "Step 2 B"},
		{"", "A"},
	} {
		if compareNaturalTitle(pair[0], pair[1]) >= 0 || compareNaturalTitle(pair[1], pair[0]) <= 0 {
			t.Errorf("expected natural ordering %q before %q", pair[0], pair[1])
		}
	}
	if compareNaturalTitle("Step 02", "step 2") != 0 {
		t.Error("case and leading zeroes should compare equally")
	}
}

func TestTreeCreatedSortEpicChildrenNaturalTitle(t *testing.T) {
	for _, dir := range []SortDirection{SortAscending, SortDescending} {
		t.Run(fmt.Sprint(dir), func(t *testing.T) {
			now := time.Now()
			issues := []model.Issue{
				{ID: "epic", Title: "Z Epic", IssueType: model.TypeEpic, CreatedAt: now},
				{ID: "older", Title: "A Epic", IssueType: model.TypeEpic, CreatedAt: now.Add(-time.Hour)},
			}
			for _, n := range []int{10, 2, 1} {
				id := fmt.Sprintf("child-%d", n)
				issues = append(issues, model.Issue{ID: id, Title: fmt.Sprintf("[szgb.%d] Step", n), IssueType: model.TypeTask,
					CreatedAt:    now.Add(time.Duration(n) * time.Minute),
					Dependencies: []*model.Dependency{{IssueID: id, DependsOnID: "epic", Type: model.DepParentChild}}})
			}
			for _, parent := range []string{"child-1", "nested"} {
				for _, n := range []int{10, 2, 1} {
					id := fmt.Sprintf("%s-%d", parent, n)
					issues = append(issues, model.Issue{ID: id, Title: fmt.Sprintf("Phase %d", n), IssueType: model.TypeTask,
						CreatedAt:    now.Add(time.Duration(n) * time.Minute),
						Dependencies: []*model.Dependency{{IssueID: id, DependsOnID: parent, Type: model.DepParentChild}}})
				}
			}
			issues = append(issues, model.Issue{ID: "nested", Title: "Nested epic", IssueType: model.TypeEpic,
				Dependencies: []*model.Dependency{{IssueID: "nested", DependsOnID: "child-2", Type: model.DepParentChild}}})
			tree := NewTreeModel(newTreeTestTheme())
			tree.Build(issues)
			tree.SetSort(SortFieldCreated, dir)
			wantRoot := "epic"
			if dir == SortAscending {
				wantRoot = "older"
			}
			if tree.roots[0].Issue.ID != wantRoot {
				t.Fatalf("root = %s, want %s", tree.roots[0].Issue.ID, wantRoot)
			}
			epic := tree.roots[0]
			if dir == SortAscending {
				epic = tree.roots[1]
			}
			for i, want := range []string{"child-1", "child-2", "child-10"} {
				if got := epic.Children[i].Issue.ID; got != want {
					t.Errorf("child %d = %s, want %s", i, got, want)
				}
			}
			for _, parent := range []*IssueTreeNode{epic.Children[0], epic.Children[1].Children[0]} {
				for i, n := range []int{1, 2, 10} {
					want := fmt.Sprintf("%s-%d", parent.Issue.ID, n)
					if got := parent.Children[i].Issue.ID; got != want {
						t.Errorf("descendant %d = %s, want %s", i, got, want)
					}
				}
			}
		})
	}
}

// TestTreeViewDefaultEmptyIssues verifies default tree view works with zero issues.
func TestTreeViewDefaultEmptyIssues(t *testing.T) {
	m := NewModel([]model.Issue{}, "")

	if m.focused != focusTree {
		t.Errorf("expected focused = focusTree even with 0 issues, got %v", m.focused)
	}
	if !m.treeViewActive {
		t.Error("expected treeViewActive = true even with 0 issues")
	}
	if m.TreeNodeCount() != 0 {
		t.Errorf("expected 0 tree nodes for empty issues, got %d", m.TreeNodeCount())
	}
}

// bd-och: sort indicator should appear in tree header
func TestTreeHeaderShowsSortIndicator(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	tree.SetSize(120, 40)

	// Default sort is Created ▼
	header := tree.RenderHeader()
	if !strings.Contains(header, "Created") {
		t.Fatalf("expected header to contain sort field 'Created', got %q", header)
	}
	if !strings.Contains(header, "▼") {
		t.Fatalf("expected header to contain '▼' for descending sort, got %q", header)
	}

	// Change sort to Priority ascending
	tree.SetSort(SortFieldPriority, SortAscending)
	header = tree.RenderHeader()
	if !strings.Contains(header, "Priority") {
		t.Fatalf("expected header to contain 'Priority' after sort change, got %q", header)
	}
	if !strings.Contains(header, "▲") {
		t.Fatalf("expected header to contain '▲' for ascending sort, got %q", header)
	}
}

// legacyTreeStateWithSort is a tree-state.json as older builds wrote it, carrying
// Updated ascending in its sort keys.
const legacyTreeStateWithSort = `{"version":1,"expanded":{},"sort_field":2,"sort_direction":0}`

func writeLegacyTreeState(t *testing.T) string {
	t.Helper()
	beadsDir := t.TempDir()
	if err := os.WriteFile(TreeStatePath(beadsDir), []byte(legacyTreeStateWithSort), 0o644); err != nil {
		t.Fatalf("write tree state: %v", err)
	}
	return beadsDir
}

func sortTestIssues() []model.Issue {
	return []model.Issue{
		{ID: "a", Title: "Alpha", IssueType: model.TypeTask, Priority: 1, CreatedAt: time.Now()},
		{ID: "b", Title: "Beta", IssueType: model.TypeTask, Priority: 2, CreatedAt: time.Now().Add(-time.Hour)},
	}
}

// Sort comes from the user config, never from per-project tree state.
func TestTreeBuildIgnoresPersistedSort(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(writeLegacyTreeState(t))
	tree.Build(sortTestIssues())

	if tree.GetSortField() != SortFieldCreated || tree.GetSortDirection() != SortDescending {
		t.Fatalf("sort = %v %v, want Created descending", tree.GetSortField(), tree.GetSortDirection())
	}
}

// Every data refresh rebuilds the tree; a sort chosen in the session must survive it.
func TestTreeSortSurvivesRebuild(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	tree.SetBeadsDir(writeLegacyTreeState(t))
	tree.Build(sortTestIssues())

	tree.SetSort(SortFieldTitle, SortAscending)
	tree.Build(sortTestIssues())

	if tree.GetSortField() != SortFieldTitle || tree.GetSortDirection() != SortAscending {
		t.Fatalf("sort = %v %v after rebuild, want Title ascending", tree.GetSortField(), tree.GetSortDirection())
	}
}

func TestTreeSaveStateOmitsSort(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	beadsDir := t.TempDir()
	tree.SetBeadsDir(beadsDir)
	tree.Build(sortTestIssues())
	tree.SetSort(SortFieldTitle, SortAscending)
	tree.saveState()

	data, err := os.ReadFile(TreeStatePath(beadsDir))
	if err != nil {
		t.Fatalf("read tree state: %v", err)
	}
	if strings.Contains(string(data), "sort_") {
		t.Fatalf("tree state must not carry sort keys, got %s", data)
	}
}

// bd-03l: ID column should show only short suffix and appear at the end (right side).
func TestTreeNode_ShortIDAtEnd(t *testing.T) {
	issues := []model.Issue{
		{ID: "agents-config-oa9", Title: "My test issue", Status: "open", IssueType: model.TypeTask, Priority: 2, CreatedAt: time.Now()},
	}
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)
	tree.SetSize(120, 40)

	view := tree.View()

	// Should contain short ID suffix "oa9", not the full "agents-config-oa9"
	if !strings.Contains(view, "oa9") {
		t.Error("expected short ID 'oa9' in tree view")
	}
	if strings.Contains(view, "agents-config-oa9") {
		t.Error("full ID 'agents-config-oa9' should NOT appear in tree view; only short suffix")
	}

	// Header should show ID at the end, not between STATUS and TITLE
	header := tree.RenderHeader()
	statusIdx := strings.Index(header, "STATUS")
	titleIdx := strings.Index(header, "TITLE")
	idIdx := strings.Index(header, "ID")
	if statusIdx >= 0 && titleIdx >= 0 && idIdx >= 0 {
		if idIdx > statusIdx && idIdx < titleIdx {
			t.Error("ID column should NOT be between STATUS and TITLE; it should be at the end")
		}
	}
}

func TestTreeViewRendersDispatchColumn(t *testing.T) {
	issues := []model.Issue{
		{
			ID:        "agents-config-eg0.1.1",
			Title:     "Blocked lane task",
			Status:    model.StatusOpen,
			IssueType: model.TypeTask,
			Priority:  1,
			CreatedAt: time.Now(),
			Labels:    []string{"dispatch-queue=default", "dispatch:BLOCKED"},
		},
	}
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)
	tree.SetSize(140, 20)
	tree.SetColumnPreference(TreeColumnDispatch, ColumnShow)

	view := stripANSI(tree.View())
	if !strings.Contains(view, "DISPATCH") {
		t.Fatalf("tree header missing dispatch column: %q", view)
	}
	if !strings.Contains(view, "BLOCKED") {
		t.Fatalf("tree row missing dispatcher stage: %q", view)
	}
}

// A dispatcher lane transition bumps updated_at but never created_at, so the
// Updated column must follow updated_at or a freshly moved lane task reads as
// weeks stale beside its new dispatch state.
func TestTreeViewUpdatedColumnShowsUpdatedAt(t *testing.T) {
	now := time.Now()
	issues := []model.Issue{
		{
			ID:        "bd-4epf",
			Title:     "Lane task created long ago",
			Status:    model.StatusOpen,
			IssueType: model.TypeBug,
			CreatedAt: now.Add(-21 * 24 * time.Hour),
			UpdatedAt: now.Add(-5*time.Minute - 10*time.Second),
			Labels:    []string{"dispatch:ABANDONED"},
		},
	}
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)
	tree.SetSize(140, 20)
	tree.SetColumnPreference(TreeColumnCreated, ColumnHide)
	tree.SetColumnPreference(TreeColumnUpdated, ColumnShow)
	tree.SetColumnPreference(TreeColumnDispatch, ColumnShow)

	row := ""
	for _, line := range strings.Split(stripANSI(tree.View()), "\n") {
		if strings.Contains(line, "ABANDONED") {
			row = line
			break
		}
	}
	if row == "" {
		t.Fatalf("tree view has no row for the lane task:\n%s", stripANSI(tree.View()))
	}
	if !strings.Contains(row, "5m ago") {
		t.Fatalf("age column must show time since updated_at (5m ago), got row: %q", row)
	}
	if strings.Contains(row, "3w ago") {
		t.Fatalf("age column must not show time since created_at (3w ago), got row: %q", row)
	}
}

func TestTreeViewRendersDispatchAtMinimumColumnWidth(t *testing.T) {
	issues := []model.Issue{
		{
			ID:        "bd-lane",
			Title:     "Lane threshold test",
			Status:    model.StatusOpen,
			IssueType: model.TypeTask,
			CreatedAt: time.Now(),
			Labels:    []string{"dispatch:RUNNING"},
		},
	}
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)
	tree.SetSize(100, 20)
	tree.SetColumnPreference(TreeColumnDispatch, ColumnShow)

	view := stripANSI(tree.View())
	if !strings.Contains(view, "DISPATCH") || !strings.Contains(view, "RUNNING") {
		t.Fatalf("dispatch header and row must use the same width threshold: %q", view)
	}
	lines := strings.Split(view, "\n")
	// Compare cells, not bytes: the header's sort badge holds a multi-byte arrow.
	cellIndex := func(line, s string) int { return lipgloss.Width(line[:strings.Index(line, s)]) }
	if got, want := cellIndex(lines[1], "RUNNING"), cellIndex(lines[0], "DISPATCH"); got != want {
		t.Fatalf("dispatch state must align with its header: header column=%d row column=%d\n%s", want, got, view)
	}
}

func TestTreeViewShowsDispatchByDefault(t *testing.T) {
	issues := []model.Issue{
		{ID: "bd-short", Title: "Short task", Status: model.StatusOpen, IssueType: model.TypeTask, CreatedAt: time.Now(), Labels: []string{"dispatch:RUNNING"}},
	}
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)
	tree.SetSize(200, 20)

	view := stripANSI(tree.View())
	if !strings.Contains(view, "DISPATCH") || !strings.Contains(view, "RUNNING") {
		t.Fatalf("dispatch state should show under Auto:\n%s", view)
	}
}

// The dispatcher writes the stage with `bd set-state <id> dispatch=<STAGE>`,
// which stores the label dispatch:<STAGE>; its other labels are not stages.
func TestDispatchStateReadsStateDimensionLabel(t *testing.T) {
	cases := []struct {
		name   string
		labels []string
		want   string
	}{
		{"state dimension", []string{"dispatch-queue=default", "dispatch:DELIVERED"}, "DELIVERED"},
		{"other dispatcher labels are not a stage", []string{"dispatch-queue=default", "dispatch-attempt=2", "dispatch-failure=timeout"}, ""},
		{"retired lane-stage label is not read", []string{"lane-stage=BLOCKED"}, ""},
		{"no labels", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := dispatchState(tc.labels); got != tc.want {
				t.Fatalf("dispatchState(%q) = %q, want %q", tc.labels, got, tc.want)
			}
		})
	}
}

func TestTreeColumnPopupCanForceDispatchVisible(t *testing.T) {
	longTitle := strings.Repeat("long task title ", 5)
	issues := []model.Issue{
		{ID: "bd-long-1", Title: longTitle, Status: model.StatusOpen, IssueType: model.TypeTask, CreatedAt: time.Now(), Labels: []string{"dispatch:QUEUED"}},
		{ID: "bd-long-2", Title: longTitle, Status: model.StatusOpen, IssueType: model.TypeFeature, CreatedAt: time.Now(), Labels: []string{"dispatch:RUNNING"}},
		{ID: "bd-short", Title: "Short task", Status: model.StatusOpen, IssueType: model.TypeTask, CreatedAt: time.Now(), Labels: []string{"dispatch:DONE"}},
	}
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)
	tree.SetSize(100, 20)

	tree.SetColumnPreference(TreeColumnDispatch, ColumnHide)
	if strings.Contains(stripANSI(tree.View()), "DISPATCH") {
		t.Fatal("a Hide preference must hide the dispatch column")
	}

	tree.SetColumnPreference(TreeColumnDispatch, ColumnShow)
	view := stripANSI(tree.View())
	if !strings.Contains(view, "DISPATCH") || !strings.Contains(view, "RUNNING") {
		t.Fatalf("an explicit Show preference must override narrow-mode adaptation:\n%s", view)
	}
}

func TestTreeColumnPopupListsOptionalColumnsAndCyclesPreference(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	tree.OpenColumnPopup()

	popup := stripANSI(tree.RenderColumnPopup())
	for _, label := range []string{"Dispatch", "Updated", "ID"} {
		if !strings.Contains(popup, label) {
			t.Fatalf("column popup missing %q: %q", label, popup)
		}
	}
	if got := tree.ColumnPreference(TreeColumnDispatch); got != ColumnAuto {
		t.Fatalf("dispatch should default to Auto, got %v", got)
	}
	if !strings.Contains(popup, "Auto (shown)") {
		t.Fatalf("Auto should disclose its resolved visibility: %q", popup)
	}

	tree.CycleColumnPreference()
	if got := tree.ColumnPreference(TreeColumnDispatch); got != ColumnShow {
		t.Fatalf("first cycle should force Show, got %v", got)
	}
	tree.CycleColumnPreference()
	if got := tree.ColumnPreference(TreeColumnDispatch); got != ColumnHide {
		t.Fatalf("second cycle should force Hide, got %v", got)
	}
	tree.CycleColumnPreference()
	if got := tree.ColumnPreference(TreeColumnDispatch); got != ColumnAuto {
		t.Fatalf("third cycle should return to Auto, got %v", got)
	}
}

func TestHelpOverlayAdvertisesGraphView(t *testing.T) {
	m := NewModel(nil, "")
	help := stripANSI(m.renderHelpOverlay())

	if !strings.Contains(help, "Dependency graph") {
		t.Fatalf("help omits graph view: %q", help)
	}
}

func TestTreeHeaderIDAlignedWithRowIDStart(t *testing.T) {
	issues := []model.Issue{
		{ID: "agents-config-7w79", Title: "Header alignment test", Status: "open", IssueType: model.TypeTask, Priority: 2, CreatedAt: time.Now()},
	}
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)
	tree.SetSize(120, 20)

	view := stripANSI(tree.View())
	lines := strings.Split(view, "\n")
	if len(lines) < 2 {
		t.Fatalf("expected header + at least one row, got %d lines", len(lines))
	}
	header := lines[0]
	row := lines[1]

	idHeaderIdx := strings.Index(header, "ID")
	if idHeaderIdx < 0 {
		t.Fatalf("header missing ID label: %q", header)
	}

	shortID := shortIDSuffix(issues[0].ID)
	idRowIdx := strings.Index(row, shortID)
	if idRowIdx < 0 {
		t.Fatalf("row missing short id %q: %q", shortID, row)
	}

	if idHeaderIdx != idRowIdx {
		t.Fatalf("ID header should be left-aligned with row ID start: header idx=%d row idx=%d\nheader=%q\nrow=%q", idHeaderIdx, idRowIdx, header, row)
	}
}

// TestTreeViewOutputFitsHeight verifies that the tree View() output never
// exceeds t.height lines, even with sticky scroll lines present (bd-tf1v).
func TestTreeViewOutputFitsHeight(t *testing.T) {
	now := time.Now()
	// Create a deep hierarchy: epic → task → subtask, so scrolling produces sticky lines
	issues := []model.Issue{
		{ID: "epic-1", Title: "Epic One", Status: model.StatusOpen, Priority: 1, IssueType: model.TypeEpic, CreatedAt: now},
	}
	// Add 30 child tasks under epic-1 to force scrolling
	for i := 1; i <= 30; i++ {
		issues = append(issues, model.Issue{
			ID:        fmt.Sprintf("task-%d", i),
			Title:     fmt.Sprintf("Task %d under epic", i),
			Status:    model.StatusOpen,
			Priority:  2,
			IssueType: model.TypeTask,
			CreatedAt: now.Add(-time.Duration(i) * time.Minute),
			Dependencies: []*model.Dependency{
				{IssueID: fmt.Sprintf("task-%d", i), DependsOnID: "epic-1", Type: model.DepParentChild},
			},
		})
	}

	theme := DefaultTheme(nil)
	tree := NewTreeModel(theme)
	tree.Build(issues)
	viewHeight := 15
	tree.SetSize(80, viewHeight)

	// Scroll down to trigger sticky lines (epic-1 goes off-screen)
	for i := 0; i < 20; i++ {
		tree.MoveDown()
	}

	// Verify sticky lines exist
	stickyLines := tree.StickyScrollLines()
	if len(stickyLines) == 0 {
		t.Fatal("expected sticky lines when scrolled past parent")
	}

	view := tree.View()
	lines := strings.Split(strings.TrimRight(view, "\n"), "\n")

	if len(lines) > viewHeight {
		t.Errorf("tree View() output %d lines exceeds height %d (sticky lines: %d)",
			len(lines), viewHeight, len(stickyLines))
	}
}

// releaseTreeIssues is the epic p-e1 with one task, the epic p-e2 with no
// release, and the open milestone p-r1 ("v1.4.0") holding p-e1 through a
// blocks edge (docs/adr/0026). Extra issues follow them.
func releaseTreeIssues(extra ...model.Issue) []model.Issue {
	now := time.Now()
	issues := []model.Issue{
		{ID: "p-e1", Title: "Events pipeline", Status: model.StatusOpen, IssueType: model.TypeEpic, CreatedAt: now},
		{ID: "p-t1", Title: "Kafka consumer", Status: model.StatusOpen, IssueType: model.TypeTask, CreatedAt: now,
			Dependencies: []*model.Dependency{{IssueID: "p-t1", DependsOnID: "p-e1", Type: model.DepParentChild}}},
		{ID: "p-e2", Title: "Search revamp", Status: model.StatusOpen, IssueType: model.TypeEpic, CreatedAt: now},
		{ID: "p-r1", Title: "[r1] v1.4.0", Status: model.StatusOpen, IssueType: model.TypeMilestone, CreatedAt: now,
			Dependencies: []*model.Dependency{{IssueID: "p-r1", DependsOnID: "p-e1", Type: model.DepBlocks}}},
	}
	return append(issues, extra...)
}

// treeRow returns the plain row that holds text, or "" when none does.
func treeRow(tree *TreeModel, text string) string {
	for _, line := range strings.Split(stripANSI(tree.View()), "\n") {
		if strings.Contains(line, text) {
			return line
		}
	}
	return ""
}

func TestTreeEpicRowShowsItsRelease(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(releaseTreeIssues())
	tree.ExpandAll()
	tree.SetSize(120, 20)

	if row := treeRow(&tree, "Events pipeline"); !strings.Contains(row, "Events pipeline ⚑ v1.4.0 ") {
		t.Fatalf("epic row = %q, want the release badge right after the title", row)
	}
	for _, text := range []string{"Search revamp", "Kafka consumer"} {
		row := treeRow(&tree, text)
		if row == "" {
			t.Fatalf("no row holds %q:\n%s", text, stripANSI(tree.View()))
		}
		if strings.Contains(row, "⚑") {
			t.Errorf("only an epic with a release has a badge, got %q", row)
		}
	}
}

func TestTreeEpicRowNamesAReleaseConflict(t *testing.T) {
	second := model.Issue{ID: "p-r2", Title: "v2.0.0", Status: model.StatusOpen, IssueType: model.TypeMilestone, CreatedAt: time.Now(),
		Dependencies: []*model.Dependency{{IssueID: "p-r2", DependsOnID: "p-e1", Type: model.DepBlocks}}}
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(releaseTreeIssues(second))
	tree.SetSize(120, 20)

	if row := treeRow(&tree, "Events pipeline"); !strings.Contains(row, "⚑ v1.4.0 +1") {
		t.Fatalf("epic row = %q, want the release and +1 for the second open release", row)
	}
}

// The badge never pushes a row past the pane, and it gives way before the
// title does: a narrow pane keeps the title and drops the badge.
func TestTreeEpicReleaseBadgeFitsNarrowPanes(t *testing.T) {
	long := model.Issue{ID: "p-r1", Title: "Release " + strings.Repeat("long name ", 5), Status: model.StatusOpen,
		IssueType: model.TypeMilestone, CreatedAt: time.Now(),
		Dependencies: []*model.Dependency{{IssueID: "p-r1", DependsOnID: "p-e1", Type: model.DepBlocks}}}
	issues := releaseTreeIssues()
	issues[3] = long
	for _, width := range []int{40, 63, 90, 160} {
		tree := NewTreeModel(newTreeTestTheme())
		tree.Build(issues)
		tree.SetSize(width, 20)
		for _, line := range strings.Split(stripANSI(tree.View()), "\n") {
			if w := lipgloss.Width(line); w > width {
				t.Fatalf("width %d: line is %d cells: %q", width, w, line)
			}
		}
		// At 40 cells the title itself is cut to "Even…".
		row := treeRow(&tree, "Even")
		if row == "" {
			t.Fatalf("width %d: the epic title is gone:\n%s", width, stripANSI(tree.View()))
		}
		if badge := strings.Contains(row, "⚑"); width >= 90 && !strings.Contains(row, "Events pipeline ⚑ Release long…") {
			t.Errorf("width %d: want the full title and a capped badge, got %q", width, row)
		} else if width < 63 && badge {
			t.Errorf("width %d: a narrow pane drops the badge, got %q", width, row)
		}
	}
}

// Rows read releases from a map the build fills, so drawing a row never
// walks the issues.
func TestTreeEpicReleasesFollowTheIssueMap(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(releaseTreeIssues())
	if got := tree.epicReleases["p-e1"].Release.Issue.ID; got != "p-r1" {
		t.Fatalf("after Build, release of p-e1 = %q, want p-r1", got)
	}
	issues := releaseTreeIssues()
	m := make(map[string]*model.Issue, len(issues)-1)
	for i := range issues[:3] {
		m[issues[i].ID] = &issues[i]
	}
	tree.SetGlobalIssueMap(m)
	if _, ok := tree.epicReleases["p-e1"]; ok {
		t.Fatal("a new issue map without the milestone must drop the release")
	}
}

// An overdue release is red, and on the selected row the badge takes the
// dark text every other cell uses on the highlight.
func TestTreeEpicReleaseBadgeColors(t *testing.T) {
	renderer := lipgloss.NewRenderer(nil)
	renderer.SetColorProfile(termenv.TrueColor)
	issues := releaseTreeIssues()
	past := time.Now().Add(-24 * time.Hour)
	issues[3].DueDate = &past
	tree := NewTreeModel(DefaultTheme(renderer))
	tree.Build(issues)
	tree.SetSize(120, 20)
	node := tree.issueMap["p-e1"]
	layout := tree.resolveColumnLayout()

	prefix := func(c lipgloss.TerminalColor) string {
		s := renderer.NewStyle().Foreground(c).Render("⚑")
		return s[:strings.Index(s, "⚑")] + "⚑"
	}
	if row := tree.renderNodeWithLayout(node, false, layout); !strings.Contains(row, prefix(overdueColor)) {
		t.Fatalf("an overdue release must be red: %q", row)
	}
	dark := lipgloss.AdaptiveColor{Light: "#000000", Dark: "#1A1A1A"}
	if row := tree.renderNodeWithLayout(node, true, layout); !strings.Contains(row, prefix(dark)) {
		t.Fatalf("the selected row's badge must use the dark text: %q", row)
	}
}

// A pane that fits a plain badge also fits one with a conflict count, so a
// conflict is not the first badge a narrowing pane hides.
func TestTreeEpicReleaseConflictBadgeAt80Columns(t *testing.T) {
	second := model.Issue{ID: "p-r2", Title: "v2.0.0", Status: model.StatusOpen, IssueType: model.TypeMilestone, CreatedAt: time.Now(),
		Dependencies: []*model.Dependency{{IssueID: "p-r2", DependsOnID: "p-e1", Type: model.DepBlocks}}}
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(releaseTreeIssues(second))
	tree.SetSize(80, 20)
	if row := treeRow(&tree, "Events pipeline"); !strings.Contains(row, "⚑ v1.4.0 +1") {
		t.Fatalf("epic row at 80 = %q, want the badge with its conflict count", row)
	}
}

// ADR 0026: an epic held only by released milestones is unscheduled, so its
// row has no badge.
func TestTreeEpicRowWithOnlyAReleasedMilestoneHasNoBadge(t *testing.T) {
	issues := releaseTreeIssues()
	closed := time.Now()
	issues[3].Status, issues[3].ClosedAt = model.StatusClosed, &closed
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(issues)
	tree.SetSize(120, 20)
	if row := treeRow(&tree, "Events pipeline"); row == "" || strings.Contains(row, "⚑") {
		t.Fatalf("epic row = %q, want no badge", row)
	}
}

// treeRowIDs lists the issue IDs of the tree's visible rows.
func treeRowIDs(tree *TreeModel) []string {
	ids := make([]string, 0, len(tree.flatList))
	for _, node := range tree.flatList {
		if node != nil && node.Issue != nil {
			ids = append(ids, node.Issue.ID)
		}
	}
	return ids
}

// ADR 0026: a release is a milestone issue, and views that list work hide the
// milestone type unless the user asks for it.
func TestTreeHidesMilestoneRows(t *testing.T) {
	cases := []struct {
		name  string
		setup func(tree *TreeModel)
	}{
		{"tree", func(tree *TreeModel) {}},
		{"status filter", func(tree *TreeModel) { tree.ApplyFilter("open") }},
		{"text query", func(tree *TreeModel) { tree.SetIssueQuery(ParseIssueQuery("v1.4.0"), false) }},
		{"list view", func(tree *TreeModel) { tree.ToggleFlatMode() }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree := NewTreeModel(newTreeTestTheme())
			tree.Build(releaseTreeIssues())
			tree.ExpandAll()
			tc.setup(&tree)
			for _, id := range treeRowIDs(&tree) {
				if id == "p-r1" {
					t.Fatalf("rows %v hold the milestone p-r1", treeRowIDs(&tree))
				}
			}
		})
	}
}

// A find over the tree never lands on a row the tree does not draw.
func TestTreeFindSkipsHiddenMilestones(t *testing.T) {
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(releaseTreeIssues())
	tree.SetIssueQuery(ParseIssueQuery("v1.4.0"), true)
	if got := tree.SearchMatchCount(); got != 0 {
		t.Fatalf("find v1.4.0 matched %d rows, want 0: the milestone is hidden", got)
	}
}

func TestTreeShowsMilestonesWhenAQueryAsksForThem(t *testing.T) {
	for _, find := range []bool{false, true} {
		tree := NewTreeModel(newTreeTestTheme())
		tree.Build(releaseTreeIssues())
		tree.SetIssueQuery(ParseIssueQuery("type:milestone"), find)
		if !slices.Contains(treeRowIDs(&tree), "p-r1") {
			t.Fatalf("find=%v: rows %v lack p-r1 under type:milestone", find, treeRowIDs(&tree))
		}
	}
	// A negated type predicate excludes milestones rather than asking for them.
	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(releaseTreeIssues())
	tree.SetIssueQuery(ParseIssueQuery("!type:task"), false)
	if slices.Contains(treeRowIDs(&tree), "p-r1") {
		t.Fatalf("rows %v hold p-r1 under !type:task", treeRowIDs(&tree))
	}
}

// releaseNotesTask is an open task parented to the milestone p-r1. ADR 0026
// hides the milestone type, never the work filed under a milestone.
func releaseNotesTask() model.Issue {
	return model.Issue{ID: "p-n1", Title: "Write release notes", Status: model.StatusOpen, IssueType: model.TypeTask,
		CreatedAt:    time.Now(),
		Dependencies: []*model.Dependency{{IssueID: "p-n1", DependsOnID: "p-r1", Type: model.DepParentChild}}}
}

func TestTreeKeepsChildrenOfAHiddenMilestone(t *testing.T) {
	cases := []struct {
		name  string
		setup func(tree *TreeModel)
	}{
		{"tree", func(tree *TreeModel) {}},
		{"status filter", func(tree *TreeModel) { tree.ApplyFilter("open") }},
		{"text query", func(tree *TreeModel) { tree.SetIssueQuery(ParseIssueQuery("notes"), false) }},
		{"find", func(tree *TreeModel) { tree.SetIssueQuery(ParseIssueQuery("notes"), true) }},
		{"list view", func(tree *TreeModel) { tree.ToggleFlatMode() }},
		{"milestones asked for", func(tree *TreeModel) { tree.SetIssueQuery(ParseIssueQuery("type:milestone"), true) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree := NewTreeModel(newTreeTestTheme())
			tree.Build(releaseTreeIssues(releaseNotesTask()))
			tc.setup(&tree)
			if !slices.Contains(treeRowIDs(&tree), "p-n1") {
				t.Fatalf("rows %v lack p-n1, the task under the milestone", treeRowIDs(&tree))
			}
		})
	}

	tree := NewTreeModel(newTreeTestTheme())
	tree.Build(releaseTreeIssues(releaseNotesTask()))
	tree.SetIssueQuery(ParseIssueQuery("notes"), true)
	if got := tree.SearchMatchCount(); got != 1 {
		t.Fatalf("find notes matched %d rows, want 1", got)
	}
	if got := tree.GetSelectedID(); got != "p-n1" {
		t.Fatalf("find notes selected %q, want p-n1", got)
	}
}

// A milestone's children attach where the milestone sits: at the top level for
// a top-level milestone, under the milestone's parent otherwise. The milestone
// itself is a leaf, so showing or hiding it never moves other rows.
func TestTreeAttachesMilestoneChildrenAtTheMilestoneLevel(t *testing.T) {
	nested := model.Issue{ID: "p-r2", Title: "v2.0.0", Status: model.StatusOpen, IssueType: model.TypeMilestone,
		CreatedAt:    time.Now(),
		Dependencies: []*model.Dependency{{IssueID: "p-r2", DependsOnID: "p-e2", Type: model.DepParentChild}}}
	underNested := model.Issue{ID: "p-n2", Title: "Draft changelog", Status: model.StatusOpen, IssueType: model.TypeTask,
		CreatedAt:    time.Now(),
		Dependencies: []*model.Dependency{{IssueID: "p-n2", DependsOnID: "p-r2", Type: model.DepParentChild}}}
	roots, nodes := buildIssueTreeNodes(releaseTreeIssues(releaseNotesTask(), nested, underNested))

	if n := nodes["p-n1"]; n == nil || n.Parent != nil || n.Depth != 0 || !slices.Contains(roots, n) {
		t.Fatalf("p-n1 = %+v, want a top-level row beside its top-level milestone", n)
	}
	if n := nodes["p-n2"]; n == nil || n.Parent == nil || n.Parent.Issue.ID != "p-e2" || n.Depth != 1 {
		t.Fatalf("p-n2 = %+v, want a child of p-e2, the parent of its milestone", n)
	}
	for _, id := range []string{"p-r1", "p-r2"} {
		if n := nodes[id]; n == nil || len(n.Children) != 0 {
			t.Fatalf("milestone %s = %+v, want a node with no children", id, n)
		}
	}
}
