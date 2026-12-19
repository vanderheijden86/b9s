package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vanderheijden86/b9s/pkg/model"
)

// findModeIssues holds two epics, so a query that hits one child of the first
// hides the whole second branch in filter mode.
func findModeIssues() []model.Issue {
	now := time.Now()
	issue := func(id, title, parent string, typ model.IssueType, age int) model.Issue {
		i := model.Issue{ID: id, Title: title, Status: model.StatusOpen, IssueType: typ,
			Priority: 2, CreatedAt: now.Add(time.Duration(age) * time.Second)}
		if parent != "" {
			i.Dependencies = []*model.Dependency{{IssueID: id, DependsOnID: parent, Type: model.DepParentChild}}
		}
		return i
	}
	return []model.Issue{
		issue("ep-a", "Alpha epic", "", model.TypeEpic, 9),
		issue("ta-1", "Wire the tunnel", "ep-a", model.TypeTask, 8),
		issue("ta-2", "Plain chore", "ep-a", model.TypeTask, 7),
		issue("ep-b", "Beta epic", "", model.TypeEpic, 6),
		issue("tb-1", "Other work", "ep-b", model.TypeTask, 5),
		issue("tb-2", "Second tunnel", "ep-b", model.TypeTask, 4),
	}
}

func findModeModel(t *testing.T) Model {
	t.Helper()
	m := NewModel(findModeIssues(), "")
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m = updated.(Model)
	m.treeViewActive = true
	m.focused = focusTree
	m.tree.ExpandAll()
	m.tree.SelectByID("ep-a")
	return m
}

func typeQuery(m Model, query string) Model {
	m = pressKeys(m, runeKey("/"))
	for _, r := range query {
		m = pressKeys(m, runeKey(string(r)))
	}
	return pressKeys(m, tea.KeyMsg{Type: tea.KeyEnter})
}

// / filters the tree as a k9s table does; Ctrl-F switches the same query to
// find, which keeps every row, as a k9s YAML or describe view does, and n/N
// still step through the hits.
func TestCtrlFSwitchesSearchBetweenFilterAndFind(t *testing.T) {
	t.Setenv("B9S_TEST_MODE", "1")
	m := findModeModel(t)
	all := m.TreeNodeCount()

	m = typeQuery(m, "tunnel")
	filtered := m.TreeNodeCount()
	if filtered >= all {
		t.Fatalf("filter mode shows %d of %d rows; / must hide branches without a hit", filtered, all)
	}

	m = pressKeys(m, tea.KeyMsg{Type: tea.KeyCtrlF})
	if !m.queryState.Find() {
		t.Fatal("ctrl+f did not switch the query to find mode")
	}
	if got := m.TreeNodeCount(); got != all {
		t.Fatalf("find mode shows %d rows, want all %d", got, all)
	}
	if got := m.tree.SearchMatchCount(); got != 2 {
		t.Fatalf("find mode has %d hits, want 2", got)
	}
	first := m.TreeSelectedID()
	m = pressKeys(m, runeKey("n"))
	second := m.TreeSelectedID()
	if first == second || (first != "ta-1" && first != "tb-2") || (second != "ta-1" && second != "tb-2") {
		t.Fatalf("n moved %q -> %q, want the two tunnel hits", first, second)
	}

	m = pressKeys(m, tea.KeyMsg{Type: tea.KeyCtrlF})
	if m.queryState.Find() {
		t.Fatal("ctrl+f again did not switch back to filter mode")
	}
	if got := m.TreeNodeCount(); got != filtered {
		t.Fatalf("back in filter mode the tree shows %d rows, want %d", got, filtered)
	}
}

// Find mode survives the query being edited and cleared, so a user who
// chose find keeps it for the next search.
func TestFindModeKeepsAcrossQueries(t *testing.T) {
	t.Setenv("B9S_TEST_MODE", "1")
	m := findModeModel(t)
	all := m.TreeNodeCount()
	m = pressKeys(m, tea.KeyMsg{Type: tea.KeyCtrlF})
	for _, r := range "epic" {
		m = pressKeys(m, runeKey(string(r)))
	}
	m = pressKeys(m, tea.KeyMsg{Type: tea.KeyEnter})
	if got := m.queryState.Text(); got != "epic" {
		t.Fatalf("query text = %q, want %q", got, "epic")
	}
	if got := m.TreeNodeCount(); got != all {
		t.Fatalf("find mode shows %d rows, want all %d", got, all)
	}
	m = pressKeys(m, tea.KeyMsg{Type: tea.KeyEsc})
	m = typeQuery(m, "tunnel")
	if !m.queryState.Find() || m.TreeNodeCount() != all {
		t.Fatalf("after Esc and a new query: find %v, rows %d of %d", m.queryState.Find(), m.TreeNodeCount(), all)
	}
}

// Ctrl-F is no longer page down in the tree: it must not move the cursor.
func TestCtrlFDoesNotPageTheTree(t *testing.T) {
	t.Setenv("B9S_TEST_MODE", "1")
	m := findModeModel(t)
	before := m.TreeSelectedID()
	m = pressKeys(m, tea.KeyMsg{Type: tea.KeyCtrlF})
	if got := m.TreeSelectedID(); got != before {
		t.Fatalf("ctrl+f moved the cursor from %s to %s", before, got)
	}
}

// The query bar names find mode, since a query that hides nothing would
// otherwise look like a filter that matched everything.
func TestQueryBarNamesFindMode(t *testing.T) {
	t.Setenv("B9S_TEST_MODE", "1")
	m := typeQuery(findModeModel(t), "tunnel")
	if bar := m.renderUnifiedTitleBar(100); strings.Contains(bar, "find /") {
		t.Fatalf("filter mode bar says find:\n%s", bar)
	}
	m = pressKeys(m, tea.KeyMsg{Type: tea.KeyCtrlF})
	if bar := m.renderUnifiedTitleBar(100); !strings.Contains(bar, "find / tunnel") {
		t.Fatalf("find mode bar does not name the mode:\n%s", bar)
	}
}

// Ctrl-F with no query opens the query bar in find mode, as / opens it in
// filter mode, so the letters typed next are query text. Without the open bar,
// t, u and n would run their tree commands instead (bd-8umy).
func TestCtrlFWithoutQueryOpensQueryBarInFindMode(t *testing.T) {
	t.Setenv("B9S_TEST_MODE", "1")
	m := findModeModel(t)
	all := m.TreeNodeCount()

	m = pressKeys(m, tea.KeyMsg{Type: tea.KeyCtrlF})
	for _, r := range "tunnel" {
		m = pressKeys(m, runeKey(string(r)))
	}

	if got := m.queryState.Text(); got != "tunnel" {
		t.Fatalf("query text = %q, want %q: typed keys ran commands instead", got, "tunnel")
	}
	if !m.queryState.Find() {
		t.Fatal("ctrl+f with no query did not choose find mode")
	}
	if m.tree.IsFlatMode() || !m.treeViewActive || m.focused != focusTree {
		t.Fatal("typed query text changed the view")
	}
	if got := m.TreeNodeCount(); got != all {
		t.Fatalf("find mode shows %d rows, want all %d", got, all)
	}
	if got := m.tree.SearchMatchCount(); got != 2 {
		t.Fatalf("find mode has %d hits, want 2", got)
	}
}

// findReloadSnapshot hands the tree freshly allocated nodes for issues, as a
// live reload does, so a match kept from the previous build is a stale pointer.
func findReloadSnapshot(issues []model.Issue, hash string) *DataSnapshot {
	roots, nodeMap := buildIssueTreeNodes(issues)
	issueMap := make(map[string]*model.Issue, len(issues))
	for i := range issues {
		issueMap[issues[i].ID] = &issues[i]
	}
	return &DataSnapshot{Issues: issues, IssueMap: issueMap, TreeRoots: roots, TreeNodeMap: nodeMap, DataHash: hash}
}

// retitle returns findModeIssues with the titles in titles replaced.
func retitle(titles map[string]string) []model.Issue {
	issues := findModeIssues()
	for i := range issues {
		if title, ok := titles[issues[i].ID]; ok {
			issues[i].Title = title
		}
	}
	return issues
}

// assertFreshFindHits checks that the find hits are exactly want, in tree
// order, and that each one is the node the tree holds now, not one left over
// from the build before the reload.
func assertFreshFindHits(t *testing.T, tree *TreeModel, want ...string) {
	t.Helper()
	var got []string
	for _, node := range tree.searchMatches {
		got = append(got, node.Issue.ID)
		if fresh := tree.issueMap[node.Issue.ID]; fresh != node {
			t.Errorf("hit %s points at a node from an earlier build", node.Issue.ID)
		}
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("find hits = %v, want %v", got, want)
	}
	if len(tree.searchMatchIDs) != len(want) {
		t.Fatalf("highlighted IDs = %v, want exactly %v", tree.searchMatchIDs, want)
	}
	for _, id := range want {
		if !tree.searchMatchIDs[id] {
			t.Fatalf("hit %s is not highlighted; highlighted = %v", id, tree.searchMatchIDs)
		}
	}
}

// A reload that changes which issues match must move the find hits with it:
// a hit whose title no longer matches loses its highlight and its n/N stop,
// and an issue that starts to match gains both. Find mode with no status,
// label or assignee filter keeps no filter matches, which is the path a
// rebuild once took without recomputing the hits (bd-wjvh).
func TestFindHitsFollowReload(t *testing.T) {
	t.Setenv("B9S_TEST_MODE", "1")
	reloads := map[string]func(tree *TreeModel, issues []model.Issue){
		"snapshot": func(tree *TreeModel, issues []model.Issue) {
			tree.BuildFromSnapshot(findReloadSnapshot(issues, "second"))
		},
		"build": func(tree *TreeModel, issues []model.Issue) {
			tree.Build(issues)
		},
	}
	queries := map[string]string{
		"text":       "tunnel",
		"structured": "title:tunnel type:task",
	}
	for reloadName, reload := range reloads {
		for queryName, query := range queries {
			t.Run(reloadName+"/"+queryName, func(t *testing.T) {
				tree := NewTreeModel(newTreeTestTheme())
				tree.SetSize(120, 30)
				tree.BuildFromSnapshot(findReloadSnapshot(findModeIssues(), "first"))
				tree.ExpandAll()
				tree.SetIssueQuery(ParseIssueQuery(query), true)
				assertFreshFindHits(t, &tree, "ta-1", "tb-2")

				reload(&tree, retitle(map[string]string{"tb-2": "Second chore", "tb-1": "Other tunnel"}))

				assertFreshFindHits(t, &tree, "ta-1", "tb-1")
				visited := map[string]bool{}
				for i := 0; i < 4; i++ {
					tree.NextSearchMatch()
					visited[tree.SelectedIssue().ID] = true
				}
				tree.PrevSearchMatch()
				visited[tree.SelectedIssue().ID] = true
				if len(visited) != 2 || !visited["ta-1"] || !visited["tb-1"] {
					t.Fatalf("n/N visited %v, want only ta-1 and tb-1", visited)
				}
			})
		}
	}
}

// A reload that leaves the hits as they were keeps the focused hit, so n
// after a live refresh steps on from where the user was rather than starting
// over at the first hit.
func TestFindHitFocusSurvivesReload(t *testing.T) {
	t.Setenv("B9S_TEST_MODE", "1")
	tree := NewTreeModel(newTreeTestTheme())
	tree.SetSize(120, 30)
	tree.BuildFromSnapshot(findReloadSnapshot(findModeIssues(), "first"))
	tree.ExpandAll()
	tree.SetIssueQuery(ParseIssueQuery("tunnel"), true)
	tree.NextSearchMatch()
	focused := tree.searchMatches[tree.SearchMatchIndex()].Issue.ID

	tree.BuildFromSnapshot(findReloadSnapshot(findModeIssues(), "second"))

	if got := tree.searchMatches[tree.SearchMatchIndex()].Issue.ID; got != focused {
		t.Fatalf("focused hit after reload = %s, want %s", got, focused)
	}
}
