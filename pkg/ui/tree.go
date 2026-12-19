// tree.go - Hierarchical tree view for epic/task/subtask relationships (bv-gllx)
package ui

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/vanderheijden86/b9s/internal/datasource"
	"github.com/vanderheijden86/b9s/pkg/identity"
	"github.com/vanderheijden86/b9s/pkg/model"
)

// TreeState represents the persistent state of the tree view (bv-zv7p).
// This is saved to .beads/tree-state.json to preserve expand/collapse state
// across sessions.
//
// File format (JSON):
//
//	{
//	  "version": 1,
//	  "expanded": {
//	    "bv-123": true,   // explicitly expanded
//	    "bv-456": false   // explicitly collapsed
//	  }
//	}
//
// Design notes:
//   - Only stores explicit user changes; nodes not in the map use default behavior
//   - Default: expanded for depth < 1, collapsed otherwise
//   - Version field enables future schema migrations
//   - Corrupted/missing file = use defaults (graceful degradation)
type TreeState struct {
	Version   int             `json:"version"`             // Schema version (currently 1)
	Expanded  map[string]bool `json:"expanded"`            // Issue ID -> explicitly set state
	Bookmarks []string        `json:"bookmarks,omitempty"` // Bookmarked issue IDs (bd-k4n)
	List      bool            `json:"list,omitempty"`      // Flat list chosen with t (bd-9faq)
}

// TreeStateVersion is the current schema version for tree persistence
const TreeStateVersion = 1

// DefaultTreeState returns a new TreeState with sensible defaults
func DefaultTreeState() *TreeState {
	return &TreeState{
		Version:  TreeStateVersion,
		Expanded: make(map[string]bool),
	}
}

// treeStateFileName is the filename for persisted tree state
const treeStateFileName = "tree-state.json"

// TreeStatePath returns the path to the tree state file.
// By default this is .beads/tree-state.json in the current directory.
// The beadsDir parameter allows overriding the .beads directory location
// (e.g., from BEADS_DIR environment variable).
func TreeStatePath(beadsDir string) string {
	if beadsDir == "" {
		beadsDir = ".beads"
	}
	return filepath.Join(beadsDir, treeStateFileName)
}

// SetBeadsDir sets the persistence directory before building a project's tree.
// An empty directory disables persistence for projects without a checkout.
func (t *TreeModel) SetBeadsDir(dir string) {
	// Distinct database-only projects share an empty persistence directory.
	t.bookmarks = nil
	t.flatMode = false
	t.listStateDir = ""
	t.beadsDir = dir
}

// saveState persists the current expand/collapse state to disk (bv-19vz).
// Only stores explicit user changes; nodes not in the map use default behavior.
// Errors are logged but do not interrupt the user experience.
// If beadsDir has not been set (empty string), persistence is skipped entirely
// to avoid reading/writing tree-state.json from the process working directory.
func (t *TreeModel) saveState() {
	if t.beadsDir == "" {
		return // No persistence directory configured
	}
	state := &TreeState{
		Version:  TreeStateVersion,
		Expanded: make(map[string]bool),
	}

	// Walk all nodes and record explicit expand state
	var walk func(node *IssueTreeNode)
	walk = func(node *IssueTreeNode) {
		if node == nil || node.Issue == nil {
			return
		}

		// Default: expanded for depth < 1, collapsed otherwise
		defaultExpanded := node.Depth < 1
		if node.Expanded != defaultExpanded {
			state.Expanded[node.Issue.ID] = node.Expanded
		}

		for _, child := range node.Children {
			walk(child)
		}
	}

	for _, root := range t.roots {
		walk(root)
	}

	state.List = t.flatMode

	// Save bookmarks (bd-k4n)
	for id := range t.bookmarks {
		state.Bookmarks = append(state.Bookmarks, id)
	}
	sort.Strings(state.Bookmarks) // Stable ordering for deterministic output

	// Write to file
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		log.Printf("warning: failed to marshal tree state: %v", err)
		return
	}

	path := TreeStatePath(t.beadsDir)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		log.Printf("warning: failed to create state directory %s: %v", dir, err)
		return
	}

	if err := os.WriteFile(path, data, 0644); err != nil {
		log.Printf("warning: failed to write tree state to %s: %v", path, err)
		return
	}
}

// loadState restores expand/collapse state from disk (bv-afcm).
// If the file doesn't exist or is corrupted, defaults are used silently.
// If beadsDir has not been set (empty string), loading is skipped entirely
// to avoid picking up tree-state.json from the process working directory.
func (t *TreeModel) loadState() {
	if t.beadsDir == "" {
		return // No persistence directory configured
	}
	firstLoad := t.listStateDir != t.beadsDir
	t.listStateDir = t.beadsDir
	if firstLoad {
		t.flatMode = false
	}
	path := TreeStatePath(t.beadsDir)
	data, err := os.ReadFile(path)
	if err != nil {
		// File doesn't exist = first run, use defaults
		return
	}

	var state TreeState
	if err := json.Unmarshal(data, &state); err != nil {
		log.Printf("warning: invalid tree state file, using defaults: %v", err)
		return
	}
	if firstLoad {
		t.flatMode = state.List
	}

	// Apply loaded state to nodes
	t.applyState(&state)
}

// applyState sets expand state on nodes based on loaded state (bv-afcm).
// Unknown IDs in state are silently ignored (stale IDs handled by bv-0jaz).
func (t *TreeModel) applyState(state *TreeState) {
	if state == nil {
		return
	}

	for id, expanded := range state.Expanded {
		if node, ok := t.issueMap[id]; ok {
			node.Expanded = expanded
		}
		// If ID not found, it's stale - ignore
	}

	// Restore bookmarks (bd-k4n)
	if len(state.Bookmarks) > 0 {
		t.bookmarks = make(map[string]bool, len(state.Bookmarks))
		for _, id := range state.Bookmarks {
			t.bookmarks[id] = true
		}
	}
}

// expansionByID records the expand state of every node in the current tree,
// keyed by issue ID, so a rebuild can lay it over the new nodes. The nodes on
// screen are the only complete record: tree-state.json lags behind expansions
// that are never saved (filter context) and does not exist at all when no
// beads directory is known, as for a database opened without a checkout.
func (t *TreeModel) expansionByID() map[string]bool {
	if len(t.issueMap) == 0 {
		return nil
	}
	state := make(map[string]bool, len(t.issueMap))
	for id, node := range t.issueMap {
		if node != nil {
			state[id] = node.Expanded
		}
	}
	return state
}

// restoreExpansion applies a state recorded by expansionByID. Issues that did
// not exist when it was recorded keep their default or persisted state.
func (t *TreeModel) restoreExpansion(state map[string]bool) {
	for id, expanded := range state {
		if node, ok := t.issueMap[id]; ok {
			node.Expanded = expanded
		}
	}
}

// TreeViewMode determines what relationships are displayed
type TreeViewMode int

const (
	TreeModeHierarchy TreeViewMode = iota // parent-child deps (default)
	TreeModeBlocking                      // blocking deps (future)
)

// selectionGutterWidth is the width reserved on the left of every tree row.
// Set to 0 since we now use full-line background highlighting instead of
// a left border gutter (bd-hdgh).
const selectionGutterWidth = 0

const computedBlockerBadgeWidth = 4

// ColumnPreference records whether an optional tree column follows the
// responsive default or an explicit preference.
type ColumnPreference uint8

const (
	ColumnAuto ColumnPreference = iota
	ColumnShow
	ColumnHide
)

func (p ColumnPreference) String() string {
	switch p {
	case ColumnShow:
		return "Show"
	case ColumnHide:
		return "Hide"
	default:
		return "Auto"
	}
}

// TreeColumn identifies the optional columns in the tree table. Issue details
// such as hierarchy, status, and title remain fixed because they identify the
// row itself.
type TreeColumn uint8

// ConfigKey stays independent of the visible column title.
func (c TreeColumn) ConfigKey() string {
	keys := [treeColumnCount]string{
		TreeColumnDispatch: "dispatch", TreeColumnUpdated: "updated", TreeColumnID: "id",
		TreeColumnPriority: "priority", TreeColumnCreator: "creator", TreeColumnAssignee: "assignee",
		TreeColumnCreated: "created", TreeColumnDeferred: "deferred", TreeColumnDue: "due", TreeColumnDecisions: "memory_links",
	}
	if c >= treeColumnCount {
		return ""
	}
	return keys[c]
}

const (
	TreeColumnDispatch TreeColumn = iota
	TreeColumnUpdated
	TreeColumnID
	TreeColumnPriority
	TreeColumnCreator
	TreeColumnAssignee
	TreeColumnCreated
	TreeColumnDeferred
	TreeColumnDue
	TreeColumnDecisions
	treeColumnCount
)

func (c TreeColumn) String() string {
	switch c {
	case TreeColumnDispatch:
		return dispatchColumnName
	case TreeColumnUpdated:
		return "Updated"
	case TreeColumnID:
		return "ID"
	case TreeColumnPriority:
		return "Priority"
	case TreeColumnCreator:
		return "Creator"
	case TreeColumnAssignee:
		return "Assignee"
	case TreeColumnCreated:
		return "Created"
	case TreeColumnDeferred:
		return "Deferred"
	case TreeColumnDue:
		return "Due"
	case TreeColumnDecisions:
		return "Memory links"
	default:
		return "Unknown"
	}
}

type treeColumnLayout struct {
	dispatch      bool
	priority      bool
	creator       bool
	assignee      bool
	created       bool
	updated       bool
	deferred      bool
	due           bool
	decisions     bool
	id            bool
	maxIDWidth    int
	creatorWidth  int
	assigneeWidth int
}

// IssueTreeNode represents a node in the hierarchical issue tree
type IssueTreeNode struct {
	Issue    *model.Issue     // Reference to the actual issue
	Children []*IssueTreeNode // Child nodes
	Expanded bool             // Is this node expanded?
	Depth    int              // Nesting level (0 = root)
	Parent   *IssueTreeNode   // Back-reference for navigation
}

// TreeModel manages the hierarchical tree view state
type TreeModel struct {
	roots    []*IssueTreeNode // Root nodes (issues with no parent)
	flatList []*IssueTreeNode // Flattened visible nodes for navigation
	cursor   int              // Current selection index in flatList
	viewport viewport.Model   // For scrolling
	theme    Theme            // Visual styling
	// decisionLookup returns the Memory graph read with the issues, when the
	// project is a Memory graph workspace. Build asks it again on every
	// reload, so the Memory Links column follows the rows it annotates.
	decisionLookup func() (datasource.MemoryGraph, bool)
	decisions      datasource.MemoryGraph
	hasDecisions   bool
	mode           TreeViewMode              // Hierarchy vs blocking
	issueMap       map[string]*IssueTreeNode // Quick lookup by issue ID
	width          int                       // Available width
	height         int                       // Available height
	viewportOffset int                       // Index of first visible node (bv-r4ng)
	sortMode       SortMode                  // Current sort mode for tree siblings (bd-adf) — legacy, kept for CycleSortMode compat
	sortField      SortField                 // Current sort field (bd-x3l)
	sortDirection  SortDirection             // Current sort direction (bd-x3l)
	narrowColumns  []ColumnPreference        // Preferences to restore when wide mode ends; nil when not wide
	wrapTitles     bool                      // Long titles continue on extra lines instead of ending in "…"

	// Build state
	built    bool   // Has tree been built?
	lastHash string // Hash of issues for cache invalidation

	// Persistence state (bv-19vz)
	beadsDir string // Directory containing .beads (for tree-state.json)

	// Filter state (bd-e3w, bd-dlqi, bd-gs45.1)
	currentFilter      string                  // "all", "open", "closed", "ready"
	labelFilter        string                  // "" = no label filter, "bug" = filter to label (bd-dlqi)
	assigneeFilter     string                  // "" = no assignee filter (bd-gs45.1)
	identities         *identity.Registry      // resolves people and assignee filters
	issueQuery         IssueQuery              // Shared ID/title/facet query owned by Model
	findMode           bool                    // The query marks hits and filters nothing
	filterMatches      map[string]bool         // Issue IDs that match the filter
	contextAncestors   map[string]bool         // Ancestor IDs shown for context (dimmed)
	appliedFilterKey   string                  // filterKey whose context ancestors were last opened
	contextDescendants map[string]bool         // Descendant IDs of query hits shown for context (dimmed) (bd-xkxb)
	globalIssueMap     map[string]*model.Issue // Reference to global issue map (for blocker checks in "ready" filter)
	// epicReleases holds the release of each epic, derived from
	// globalIssueMap whenever it is replaced, so drawing a row is a lookup
	// rather than a walk over every issue.
	epicReleases map[string]model.EpicRelease

	// Sort popup state (bd-t4e)
	sortPopupOpen   bool // Is the sort popup overlay visible?
	sortPopupCursor int  // Currently highlighted field index in the popup

	// Column popup state. Preferences are session-only, matching tree sort
	// overrides, so one terminal does not change another terminal's layout.
	columnPopupOpen   bool
	columnPopupCursor int
	columnPreferences [treeColumnCount]ColumnPreference
	columnLayoutCache treeColumnLayout
	columnLayoutValid bool
	// absoluteTimes shows the time columns as a date and minute instead of an
	// age. monthFirst picks MM-DD over DD-MM; the zero value is day first,
	// which most regions use.
	absoluteTimes bool
	monthFirst    bool

	// Search state (bd-uus)
	searchMode       bool             // Is search input active?
	searchQuery      string           // Current search query
	sharedQuery      bool             // Query input is rendered by the root title bar
	searchMatches    []*IssueTreeNode // Nodes matching search
	searchMatchIndex int              // Current match index for n/N cycling
	searchMatchIDs   map[string]bool  // Quick lookup for highlighting

	// Visibility cycling state (bd-8of)
	cycleStates      map[string]int // Per-node TAB cycle state: 0=folded, 1=children, 2=subtree
	globalCycleState int            // Global Shift+TAB cycle: 0=all-folded, 1=top-level, 2=all-expanded

	// Flat mode state (bd-39v)
	flatMode bool // When true, show all issues in flat list without hierarchy
	// listStateDir is the beads directory whose saved list choice flatMode
	// holds. Live reloads rebuild the tree every few seconds; only a new
	// project may replace the choice the user made in this one.
	listStateDir string

	// Advanced filter state (bd-08h)
	advancedPredicates []FilterPredicate // Parsed predicates for advanced filtering

	// Mark state (bd-cz0)
	markedIDs map[string]bool // Issue IDs that are marked/selected for batch ops

	// XRay state (bd-0rc)
	xrayRoot *IssueTreeNode // When set, only this subtree is shown

	// Bookmark state (bd-k4n)
	bookmarks map[string]bool // Issue IDs that are bookmarked

	// Follow mode state (bd-c0c)
	followMode   bool     // Whether follow mode is active
	lastIssueIDs []string // Issue IDs from last refresh, for detecting changes

	// Occur mode state (bd-sjs.2)
	occurMode    bool   // Is occur mode active?
	occurPattern string // Current occur pattern

}

// NewTreeModel creates an empty tree model
func NewTreeModel(theme Theme) TreeModel {
	return TreeModel{
		theme:         theme,
		mode:          TreeModeHierarchy,
		issueMap:      make(map[string]*IssueTreeNode),
		sortField:     SortFieldCreated, // Default: newest first (bd-ctu)
		sortDirection: SortDescending,   // Default: newest first (bd-ctu)
	}
}

// buildIssueTreeNodes constructs the hierarchical parent/child tree and returns:
// - roots: root nodes (sorted)
// - nodeMap: issue ID -> tree node
//
// This does NOT load persisted expand/collapse state or build the visible flat list.
// Those remain view concerns handled by TreeModel (so user state can change without
// requiring a snapshot rebuild).
func buildIssueTreeNodes(issues []model.Issue) ([]*IssueTreeNode, map[string]*IssueTreeNode) {
	t := TreeModel{
		issueMap: make(map[string]*IssueTreeNode),
	}
	if len(issues) == 0 {
		return nil, t.issueMap
	}

	issueByID := make(map[string]*model.Issue, len(issues))
	for i := range issues {
		issueByID[issues[i].ID] = &issues[i]
	}

	// Step 1: Build parent→children index from the parents each issue is drawn
	// under (treeParentIDs).
	childrenOf := make(map[string][]*model.Issue)
	hasValidParent := make(map[string]bool)
	for i := range issues {
		issue := &issues[i]
		for _, parentID := range treeParentIDs(issue, issueByID) {
			childrenOf[parentID] = append(childrenOf[parentID], issue)
			if _, exists := issueByID[parentID]; exists {
				hasValidParent[issue.ID] = true
			}
		}
	}

	// Step 2: Identify root nodes (issues with no parent OR whose parent doesn't exist)
	var rootIssues []*model.Issue
	for i := range issues {
		if !hasValidParent[issues[i].ID] {
			rootIssues = append(rootIssues, &issues[i])
		}
	}

	// Step 3: Build tree recursively with cycle detection
	visited := make(map[string]bool)
	for _, issue := range rootIssues {
		node := t.buildNode(issue, 0, childrenOf, nil, visited)
		if node != nil {
			t.roots = append(t.roots, node)
		}
	}

	// Step 4: Sort roots by priority, type, then created date
	t.sortNodes(t.roots)

	return t.roots, t.issueMap
}

// treeParentIDs lists the parents an issue is drawn under. A milestone is a
// release, which the tree hides unless the query asks for it (ADR 0026), so it
// holds no rows: a child of a milestone is drawn where the milestone sits,
// under the milestone's own parent or at the top level. The milestone stays a
// leaf, so hiding its row never hides work. A parent missing from the issues
// is kept, and the caller makes such an issue a root.
func treeParentIDs(issue *model.Issue, issueByID map[string]*model.Issue) []string {
	var parents []string
	var seenMilestones map[string]bool
	var collect func(from *model.Issue)
	collect = func(from *model.Issue) {
		for _, dep := range from.Dependencies {
			if dep == nil || dep.Type != model.DepParentChild {
				continue
			}
			parent, exists := issueByID[dep.DependsOnID]
			if !exists || parent.IssueType != model.TypeMilestone {
				if !slices.Contains(parents, dep.DependsOnID) {
					parents = append(parents, dep.DependsOnID)
				}
				continue
			}
			if seenMilestones == nil {
				seenMilestones = make(map[string]bool)
			}
			if !seenMilestones[parent.ID] {
				seenMilestones[parent.ID] = true
				collect(parent)
			}
		}
	}
	collect(issue)
	return parents
}

// SetSize updates the available dimensions for the tree view
func (t *TreeModel) SetSize(width, height int) {
	if t.width != width {
		t.invalidateColumnLayout()
	}
	heightChanged := t.height != height
	t.width = width
	t.height = height
	t.viewport.Width = width
	t.viewport.Height = height
	// A new height moves the bottom edge, which can leave the cursor below it
	if heightChanged {
		t.ensureCursorVisible()
	}
}

// Build constructs the tree from issues using parent-child dependencies.
// Implementation for bv-j3ck.
func (t *TreeModel) Build(issues []model.Issue) {
	t.refreshDecisions()
	// Live reloads rebuild the tree every few seconds, so the position is
	// captured here and restored below; otherwise every refresh would throw
	// the cursor back to the first row.
	prevSelectedID := ""
	if issue := t.SelectedIssue(); issue != nil {
		prevSelectedID = issue.ID
	}
	prevCursor, prevOffset := t.cursor, t.viewportOffset
	hadRows := len(t.flatList) > 0
	prevExpanded := t.expansionByID()

	// Reset state
	t.invalidateColumnLayout()
	t.roots = nil
	t.flatList = nil
	t.issueMap = make(map[string]*IssueTreeNode)
	globalIssueMap := make(map[string]*model.Issue, len(issues))
	for i := range issues {
		globalIssueMap[issues[i].ID] = &issues[i]
	}
	t.SetGlobalIssueMap(globalIssueMap)
	t.cursor = 0

	if len(issues) == 0 {
		// An emptied tree (project switch) starts the next build at the top.
		t.viewportOffset = 0
		t.built = true
		return
	}

	// Build tree structure (no state) and then apply persisted expand/collapse state.
	roots, nodeMap := buildIssueTreeNodes(issues)
	t.roots = roots
	t.issueMap = nodeMap

	// Step 5: Re-sort using the model's configured sortField/sortDirection (bd-2ty).
	// buildIssueTreeNodes uses a hardcoded priority-based sort internally, so we
	// must re-sort all sibling groups to honour the actual default (Created desc).
	t.sortAllSiblings()

	// Step 6: Handle empty tree (no parent-child relationships found)
	// If all issues are roots (no hierarchy), that's fine - show them all
	// The View() will handle displaying a helpful message if needed

	// Step 7: Load persisted state (bv-afcm)
	// This modifies node.Expanded values before we build the flat list
	t.loadState()
	t.restoreExpansion(prevExpanded)

	// Step 8: Build the flat list for navigation
	// This must come after loadState so expand states are applied
	if !hadRows {
		// A first build has no folds of its own to keep under the filter.
		t.appliedFilterKey = ""
	}
	t.refreshFilteredView()

	if hadRows {
		t.restorePosition(prevSelectedID, prevCursor, prevOffset)
	} else {
		t.viewportOffset = 0
	}

	t.built = true
}

// restorePosition puts the cursor back on the issue it was on before a
// rebuild. When that issue is gone (closed under an open filter, deleted) the
// cursor keeps its row, so the next issue takes the place of the one that
// left, as in k9s. The scroll offset is kept wherever the cursor stays in
// view.
func (t *TreeModel) restorePosition(selectedID string, cursor, offset int) {
	if len(t.flatList) == 0 {
		t.cursor, t.viewportOffset = 0, 0
		return
	}
	t.cursor = cursor
	if selectedID != "" {
		for i, node := range t.flatList {
			if node != nil && node.Issue != nil && node.Issue.ID == selectedID {
				t.cursor = i
				break
			}
		}
	}
	if t.cursor >= len(t.flatList) {
		t.cursor = len(t.flatList) - 1
	}
	if t.cursor < 0 {
		t.cursor = 0
	}
	t.viewportOffset = offset
	t.ensureCursorVisible()
}

// BuildFromSnapshot wires the tree view to precomputed tree data from a DataSnapshot.
// This avoids building the parent/child structure on the UI thread when the snapshot
// already contains it (bv-t435).
func (t *TreeModel) BuildFromSnapshot(snapshot *DataSnapshot) {
	if snapshot == nil {
		return
	}
	t.refreshDecisions()
	t.SetGlobalIssueMap(snapshot.IssueMap)

	// Skip work if we're already built for this snapshot.
	if t.built && snapshot.DataHash != "" && t.lastHash == snapshot.DataHash {
		return
	}

	// Preserve current selection (best-effort) by issue ID.
	prevSelectedID := ""
	if issue := t.SelectedIssue(); issue != nil {
		prevSelectedID = issue.ID
	}

	// If the snapshot didn't include tree data, fall back to building it now.
	// Build reads the expansion off the current nodes, so they must still be
	// in place when it runs.
	if len(snapshot.TreeRoots) == 0 || snapshot.TreeNodeMap == nil {
		t.Build(snapshot.Issues)
		t.lastHash = snapshot.DataHash
		return
	}

	// Reset view state, but keep dimensions/theme/beadsDir.
	prevExpanded := t.expansionByID()
	t.roots = snapshot.TreeRoots
	t.issueMap = snapshot.TreeNodeMap

	// Re-sort using the model's configured sortField/sortDirection (bd-2ty).
	// Snapshot tree roots were built with a hardcoded priority-based sort.
	t.sortAllSiblings()

	// Apply persisted expand/collapse state and rebuild visible list.
	t.loadState()
	t.restoreExpansion(prevExpanded)
	t.refreshFilteredView()
	t.built = true
	t.lastHash = snapshot.DataHash

	// Restore selection if possible.
	if prevSelectedID != "" {
		for i, node := range t.flatList {
			if node != nil && node.Issue != nil && node.Issue.ID == prevSelectedID {
				t.cursor = i
				t.ensureCursorVisible()
				break
			}
		}
	}
}

// buildNode recursively builds a tree node and its children.
// Uses visited map for cycle detection.
func (t *TreeModel) buildNode(issue *model.Issue, depth int,
	childrenOf map[string][]*model.Issue,
	parent *IssueTreeNode,
	visited map[string]bool) *IssueTreeNode {

	if issue == nil {
		return nil
	}

	// Cycle detection - if we've already visited this node in current path
	if visited[issue.ID] {
		// Return a node marked as part of a cycle (no children to break the loop)
		return &IssueTreeNode{
			Issue:    issue,
			Depth:    depth,
			Parent:   parent,
			Expanded: false,
			// Children intentionally left empty to break cycle
		}
	}

	// Mark as visited for cycle detection
	visited[issue.ID] = true
	defer func() { visited[issue.ID] = false }()

	node := &IssueTreeNode{
		Issue:    issue,
		Depth:    depth,
		Parent:   parent,
		Expanded: depth < 1, // Auto-expand root level only
	}

	// Store in lookup map
	t.issueMap[issue.ID] = node

	// Build children recursively
	children := childrenOf[issue.ID]
	for _, child := range children {
		childNode := t.buildNode(child, depth+1, childrenOf, node, visited)
		if childNode != nil {
			node.Children = append(node.Children, childNode)
		}
	}

	// Sort children
	t.sortNodes(node.Children)

	return node
}

// sortNodes sorts a slice of tree nodes by priority, issue type, then created date.
func (t *TreeModel) sortNodes(nodes []*IssueTreeNode) {
	if len(nodes) <= 1 {
		return
	}

	sort.Slice(nodes, func(i, j int) bool {
		// Defensive: check for nil nodes first
		if nodes[i] == nil || nodes[j] == nil {
			return nodes[i] != nil // Non-nil nodes first
		}
		a, b := nodes[i].Issue, nodes[j].Issue
		if a == nil || b == nil {
			return a != nil // Non-nil issues first
		}

		// 1. Priority (ascending - P0 first)
		if a.Priority != b.Priority {
			return a.Priority < b.Priority
		}

		// 2. IssueType order: epic → feature → task → bug → chore
		aTypeOrder := issueTypeOrder(a.IssueType)
		bTypeOrder := issueTypeOrder(b.IssueType)
		if aTypeOrder != bTypeOrder {
			return aTypeOrder < bTypeOrder
		}

		// 3. CreatedAt (oldest first for stable ordering)
		return a.CreatedAt.Before(b.CreatedAt)
	})
}

// issueTypeOrder returns a numeric order for issue types.
// Lower numbers sort first: epic → feature → task → bug → chore
func issueTypeOrder(t model.IssueType) int {
	switch t {
	case model.TypeEpic:
		return 0
	case model.TypeFeature:
		return 1
	case model.TypeTask:
		return 2
	case model.TypeBug:
		return 3
	case model.TypeChore:
		return 4
	default:
		return 5
	}
}

// CycleSortMode advances to the next sort field and re-sorts the tree (bd-adf).
// This preserves the legacy cycling behavior: each press advances to the next field
// with its default direction. Kept for backwards compatibility.
func (t *TreeModel) CycleSortMode() {
	t.sortField = (t.sortField + 1) % NumSortFields
	t.sortDirection = t.sortField.DefaultDirection()
	t.sortAllSiblings()
	t.rebuildFlatList()
}

// GetSortMode returns the current sort mode for legacy callers (bd-adf).
// Maps the new SortField/SortDirection to the old SortMode enum.
func (t *TreeModel) GetSortMode() SortMode {
	switch t.sortField {
	case SortFieldCreated:
		if t.sortDirection == SortAscending {
			return SortCreatedAsc
		}
		return SortCreatedDesc
	case SortFieldPriority:
		return SortPriority
	case SortFieldUpdated:
		return SortUpdated
	default:
		return SortDefault
	}
}

// SetSort sets the sort field and direction, re-sorts the tree, and rebuilds the flat list (bd-x3l).
func (t *TreeModel) SetSort(field SortField, dir SortDirection) {
	t.sortField = field
	t.sortDirection = dir
	t.sortAllSiblings()
	t.rebuildFlatList()
}

// GetSortField returns the current sort field (bd-x3l).
func (t *TreeModel) GetSortField() SortField {
	return t.sortField
}

// GetSortDirection returns the current sort direction (bd-x3l).
func (t *TreeModel) GetSortDirection() SortDirection {
	return t.sortDirection
}

// sortAllSiblings walks the entire tree and sorts children at each level (bd-adf).
func (t *TreeModel) sortAllSiblings() {
	t.sortNodesByFieldDirection(t.roots)
	var walk func(nodes []*IssueTreeNode, inEpic bool)
	walk = func(nodes []*IssueTreeNode, inEpic bool) {
		for _, node := range nodes {
			withinEpic := inEpic || (node.Issue != nil && node.Issue.IssueType == model.TypeEpic)
			if len(node.Children) > 1 {
				if t.sortField == SortFieldCreated && withinEpic {
					sort.Slice(node.Children, func(i, j int) bool {
						a, b := node.Children[i].Issue, node.Children[j].Issue
						if a == nil || b == nil {
							return a != nil
						}
						if cmp := compareNaturalTitle(a.Title, b.Title); cmp != 0 {
							return cmp < 0
						}
						return a.ID < b.ID
					})
				} else {
					t.sortNodesByFieldDirection(node.Children)
				}
			}
			walk(node.Children, withinEpic)
		}
	}
	walk(t.roots, false)
}

// compareNaturalTitle compares digit runs by magnitude without integer overflow.
func compareNaturalTitle(a, b string) int {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for len(a) > 0 && len(b) > 0 {
		if a[0] >= '0' && a[0] <= '9' && b[0] >= '0' && b[0] <= '9' {
			i, j := 0, 0
			for i < len(a) && a[i] >= '0' && a[i] <= '9' {
				i++
			}
			for j < len(b) && b[j] >= '0' && b[j] <= '9' {
				j++
			}
			x, y := strings.TrimLeft(a[:i], "0"), strings.TrimLeft(b[:j], "0")
			if len(x) < len(y) {
				return -1
			}
			if len(x) > len(y) {
				return 1
			}
			if cmp := strings.Compare(x, y); cmp != 0 {
				return cmp
			}
			a, b = a[i:], b[j:]
			continue
		}
		if a[0] != b[0] {
			return strings.Compare(a[:1], b[:1])
		}
		a, b = a[1:], b[1:]
	}
	return strings.Compare(a, b)
}

// sortNodesByFieldDirection sorts a slice of sibling nodes using the current
// sortField and sortDirection (bd-x3l). Replaces sortNodesBySortMode.
func (t *TreeModel) sortNodesByFieldDirection(nodes []*IssueTreeNode) {
	if len(nodes) <= 1 {
		return
	}
	asc := t.sortDirection == SortAscending
	newest := t.newestInSubtrees(nodes)
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i] == nil || nodes[j] == nil {
			return nodes[i] != nil
		}
		a, b := nodes[i].Issue, nodes[j].Issue
		if a == nil || b == nil {
			return a != nil
		}
		if x, y := newest[nodes[i]], newest[nodes[j]]; !x.Equal(y) {
			return x.Before(y) == asc
		}
		less := t.compareByField(a, b)
		if asc {
			return less
		}
		// For descending, reverse the comparison (but handle equality: use stable tiebreak)
		greater := t.compareByField(b, a)
		return greater
	})
}

// newestInSubtrees returns, for the Created and Updated sorts, the newest such
// date anywhere in each node's subtree, and nil for every other sort. A parent
// ranks by its descendants so that work on a subtask moves its epic up rather
// than leaving it at the epic's own, older date (bd-bb29). Flat-list nodes have
// no children, so they rank by their own date.
func (t *TreeModel) newestInSubtrees(nodes []*IssueTreeNode) map[*IssueTreeNode]time.Time {
	var date func(*model.Issue) time.Time
	switch t.sortField {
	case SortFieldCreated:
		date = func(i *model.Issue) time.Time { return i.CreatedAt }
	case SortFieldUpdated:
		date = func(i *model.Issue) time.Time { return i.UpdatedAt }
	default:
		return nil
	}
	var walk func(*IssueTreeNode) time.Time
	walk = func(n *IssueTreeNode) time.Time {
		var newest time.Time
		if n.Issue != nil {
			newest = date(n.Issue)
		}
		for _, c := range n.Children {
			if c == nil {
				continue
			}
			if d := walk(c); d.After(newest) {
				newest = d
			}
		}
		return newest
	}
	out := make(map[*IssueTreeNode]time.Time, len(nodes))
	for _, n := range nodes {
		if n != nil {
			out[n] = walk(n)
		}
	}
	return out
}

// compareByField returns true if a should sort before b for the current sortField
// in ascending order. Used by sortNodesByFieldDirection.
func (t *TreeModel) compareByField(a, b *model.Issue) bool {
	switch t.sortField {
	case SortFieldCreated:
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
	case SortFieldUpdated:
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			return a.UpdatedAt.Before(b.UpdatedAt)
		}
	case SortFieldDeferred:
		switch {
		case a.DeferUntil != nil && b.DeferUntil != nil:
			if !a.DeferUntil.Equal(*b.DeferUntil) {
				return a.DeferUntil.Before(*b.DeferUntil)
			}
		case a.DeferUntil != nil || b.DeferUntil != nil:
			// Descending sorting calls this with a and b swapped, so an
			// undated issue goes last only if the answer flips with the
			// direction too.
			return (a.DeferUntil != nil) == (t.sortDirection == SortAscending)
		}
	case SortFieldPriority:
		if a.Priority != b.Priority {
			return a.Priority < b.Priority
		}
	case SortFieldTitle:
		if a.Title != b.Title {
			return a.Title < b.Title
		}
	case SortFieldStatus:
		if a.Status != b.Status {
			return statusOrder(a.Status) < statusOrder(b.Status)
		}
	case SortFieldType:
		aOrder := issueTypeOrder(a.IssueType)
		bOrder := issueTypeOrder(b.IssueType)
		if aOrder != bOrder {
			return aOrder < bOrder
		}
	case SortFieldDepsCount:
		aDeps := len(a.Dependencies)
		bDeps := len(b.Dependencies)
		if aDeps != bDeps {
			return aDeps < bDeps
		}
	default:
		// Default sort: priority, then type, then created
		if a.Priority != b.Priority {
			return a.Priority < b.Priority
		}
		aOrder := issueTypeOrder(a.IssueType)
		bOrder := issueTypeOrder(b.IssueType)
		if aOrder != bOrder {
			return aOrder < bOrder
		}
		return a.CreatedAt.Before(b.CreatedAt)
	}
	// Tiebreak: fall back to ID for stable ordering
	return a.ID < b.ID
}

// statusOrder returns a numeric order for issue statuses.
// Lower numbers sort first: open → in_progress → blocked → closed → tombstone
func statusOrder(s model.Status) int {
	switch s {
	case model.StatusOpen:
		return 0
	case model.StatusInProgress:
		return 1
	case model.StatusBlocked:
		return 2
	case model.StatusClosed:
		return 3
	case model.StatusTombstone:
		return 4
	default:
		return 5
	}
}

// ── Sort popup methods (bd-t4e) ──

// IsSortPopupOpen returns whether the sort popup overlay is visible.
func (t *TreeModel) IsSortPopupOpen() bool {
	return t.sortPopupOpen
}

// OpenSortPopup opens the sort popup overlay, positioning the cursor on the current sort field.
func (t *TreeModel) OpenSortPopup() {
	t.columnPopupOpen = false
	t.sortPopupOpen = true
	t.sortPopupCursor = int(t.sortField)
}

// CloseSortPopup closes the sort popup overlay without changing the sort.
func (t *TreeModel) CloseSortPopup() {
	t.sortPopupOpen = false
}

// SortPopupCursor returns the currently highlighted field index in the popup.
func (t *TreeModel) SortPopupCursor() int {
	return t.sortPopupCursor
}

// SortPopupDown moves the popup cursor down one field.
func (t *TreeModel) SortPopupDown() {
	if t.sortPopupCursor < int(NumSortFields)-1 {
		t.sortPopupCursor++
	}
}

// SortPopupUp moves the popup cursor up one field.
func (t *TreeModel) SortPopupUp() {
	if t.sortPopupCursor > 0 {
		t.sortPopupCursor--
	}
}

// SortPopupSelect applies the highlighted sort field. If the selected field is
// already the current sort field, toggle the direction. Otherwise, set the new
// field with its default direction. Closes the popup.
func (t *TreeModel) SortPopupSelect() {
	selectedField := SortField(t.sortPopupCursor)
	if selectedField == t.sortField {
		// Toggle direction
		t.sortDirection = t.sortDirection.Toggle()
	} else {
		// New field with default direction
		t.sortField = selectedField
		t.sortDirection = selectedField.DefaultDirection()
	}
	t.sortAllSiblings()
	t.rebuildFlatList()
	t.sortPopupOpen = false
}

// RenderSortPopup renders the sort popup overlay as a string (bd-t4e).
// Shows all sort fields with the current one marked with a direction indicator.
func (t *TreeModel) RenderSortPopup() string {
	if !t.sortPopupOpen {
		return ""
	}

	r := t.theme.Renderer
	var sb strings.Builder

	for i := SortField(0); i < NumSortFields; i++ {
		isSelected := int(i) == t.sortPopupCursor
		isCurrent := i == t.sortField

		// Build the line
		var line string
		indicator := "  " // 2 chars for alignment
		if isCurrent {
			indicator = t.sortDirection.Indicator() + " "
		}

		label := indicator + i.String()

		if isSelected {
			style := r.NewStyle().
				Foreground(t.theme.Primary).
				Bold(true)
			line = style.Render("▸ " + label)
		} else {
			style := r.NewStyle().
				Foreground(lipgloss.AdaptiveColor{Light: "#333333", Dark: "#E8E8E8"})
			line = style.Render("  " + label)
		}

		sb.WriteString(line)
		sb.WriteString("\n")
	}

	content := strings.TrimRight(sb.String(), "\n")

	// Wrap in a bordered box
	boxStyle := r.NewStyle().
		Border(lipgloss.NormalBorder()).
		BorderForeground(t.theme.Primary).
		Padding(0, 1)

	titleStyle := r.NewStyle().
		Foreground(t.theme.Primary).
		Bold(true)

	return boxStyle.Render(titleStyle.Render("Sort by")+"\n"+content) + "\n"
}

// IsColumnPopupOpen returns whether the optional-column selector is visible.
func (t *TreeModel) IsColumnPopupOpen() bool {
	return t.columnPopupOpen
}

// OpenColumnPopup opens the selector without changing any preferences.
func (t *TreeModel) OpenColumnPopup() {
	t.sortPopupOpen = false
	t.columnPopupOpen = true
	t.columnPopupCursor = 0
}

// CloseColumnPopup closes the selector and keeps the session preferences.
func (t *TreeModel) CloseColumnPopup() {
	t.columnPopupOpen = false
}

// ColumnPopupDown moves to the next optional column.
func (t *TreeModel) ColumnPopupDown() {
	if t.columnPopupCursor < int(treeColumnCount)-1 {
		t.columnPopupCursor++
	}
}

// ColumnPopupUp moves to the previous optional column.
func (t *TreeModel) ColumnPopupUp() {
	if t.columnPopupCursor > 0 {
		t.columnPopupCursor--
	}
}

// CycleColumnPreference rotates Auto, Show, and Hide for the selected column.
func (t *TreeModel) CycleColumnPreference() {
	column := TreeColumn(t.columnPopupCursor)
	preference := t.ColumnPreference(column)
	t.SetColumnPreference(column, (preference+1)%3)
}

// SetColumnPreference changes visibility without writing user configuration.
func (t *TreeModel) SetColumnPreference(column TreeColumn, preference ColumnPreference) {
	if column >= treeColumnCount || preference > ColumnHide {
		return
	}
	t.columnPreferences[column] = preference
	t.invalidateColumnLayout()
}

// ColumnPreference returns the current preference for a column.
func (t *TreeModel) ColumnPreference(column TreeColumn) ColumnPreference {
	if column >= treeColumnCount {
		return ColumnAuto
	}
	return t.columnPreferences[column]
}

// ToggleWide shows every optional column, as k9s's Toggle Wide does, and on
// the next call restores the preferences that were in effect before.
func (t *TreeModel) ToggleWide() {
	if t.narrowColumns != nil {
		for c, preference := range t.narrowColumns {
			t.SetColumnPreference(TreeColumn(c), preference)
		}
		t.narrowColumns = nil
		return
	}
	t.narrowColumns = make([]ColumnPreference, treeColumnCount)
	for c := TreeColumn(0); c < treeColumnCount; c++ {
		t.narrowColumns[c] = t.ColumnPreference(c)
		t.SetColumnPreference(c, ColumnShow)
	}
}

// RenderColumnPopup renders the optional-column selector. Space or Enter cycles
// a preference; Escape or C closes it.
func (t *TreeModel) RenderColumnPopup() string {
	if !t.columnPopupOpen {
		return ""
	}

	r := t.theme.Renderer
	layout := t.resolveColumnLayout()
	var sb strings.Builder
	for column := TreeColumn(0); column < treeColumnCount; column++ {
		preference := t.ColumnPreference(column)
		preferenceLabel := preference.String()
		if preference == ColumnAuto {
			resolved := "hidden"
			switch column {
			case TreeColumnDispatch:
				if layout.dispatch {
					resolved = "shown"
				}
			case TreeColumnUpdated:
				if layout.updated {
					resolved = "shown"
				}
			case TreeColumnID:
				if layout.id {
					resolved = "shown"
				}
			case TreeColumnPriority:
				if layout.priority {
					resolved = "shown"
				}
			case TreeColumnCreator:
				if layout.creator {
					resolved = "shown"
				}
			case TreeColumnAssignee:
				if layout.assignee {
					resolved = "shown"
				}
			case TreeColumnCreated:
				if layout.created {
					resolved = "shown"
				}
			case TreeColumnDeferred:
				if layout.deferred {
					resolved = "shown"
				}
			case TreeColumnDue:
				if layout.due {
					resolved = "shown"
				}
			case TreeColumnDecisions:
				if layout.decisions {
					resolved = "shown"
				}
			}
			preferenceLabel = fmt.Sprintf("Auto (%s)", resolved)
		}
		line := fmt.Sprintf("%-12s  %s", column.String(), preferenceLabel)
		if int(column) == t.columnPopupCursor {
			line = r.NewStyle().Foreground(t.theme.Primary).Bold(true).Render("▸ " + line)
		} else {
			line = r.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#333333", Dark: "#E8E8E8"}).Render("  " + line)
		}
		sb.WriteString(line)
		sb.WriteString("\n")
	}
	sb.WriteString(r.NewStyle().Foreground(t.theme.Muted).Render("  space/enter: cycle  esc/C: close"))
	sb.WriteString("\n")

	content := strings.TrimRight(sb.String(), "\n")
	boxStyle := r.NewStyle().
		Border(lipgloss.NormalBorder()).
		BorderForeground(t.theme.Primary).
		Padding(0, 1)
	titleStyle := r.NewStyle().Foreground(t.theme.Primary).Bold(true)
	return boxStyle.Render(titleStyle.Render("Columns")+"\n"+content) + "\n"
}

// SetGlobalIssueMap provides the global issue map for blocker resolution in
// filters (bd-e3w) and derives the epic releases the rows show from it.
func (t *TreeModel) SetGlobalIssueMap(m map[string]*model.Issue) {
	t.globalIssueMap = m
	t.epicReleases = epicReleasesOf(m)
}

func (t *TreeModel) openBlockerIDs(issue *model.Issue) []string {
	if issue == nil || isClosedLikeStatus(issue.Status) {
		return nil
	}

	ids := make([]string, 0, len(issue.Dependencies))
	seen := make(map[string]struct{}, len(issue.Dependencies))
	for _, dep := range issue.Dependencies {
		if dep == nil || !dep.Type.IsBlocking() {
			continue
		}

		blocker, exists := t.globalIssueMap[dep.DependsOnID]
		if !exists {
			if node, ok := t.issueMap[dep.DependsOnID]; ok && node != nil {
				blocker = node.Issue
				exists = blocker != nil
			}
		}
		if !exists || isClosedLikeStatus(blocker.Status) {
			continue
		}
		if _, duplicate := seen[dep.DependsOnID]; duplicate {
			continue
		}
		seen[dep.DependsOnID] = struct{}{}
		ids = append(ids, dep.DependsOnID)
	}
	sort.Strings(ids)
	return ids
}

// GetFilter returns the current filter string (bd-e3w).
func (t *TreeModel) GetFilter() string {
	return t.currentFilter
}

// GetLabelFilter returns the current label filter (bd-ic9p).
func (t *TreeModel) GetLabelFilter() string {
	return t.labelFilter
}

// SetLabelFilter sets a label filter that composes with the status filter (bd-dlqi).
func (t *TreeModel) SetLabelFilter(label string) {
	t.labelFilter = label
	t.ApplyFilter(t.currentFilter) // rebuild with both filters
}

// GetAssigneeFilter returns the current assignee filter (bd-gs45.1).
func (t *TreeModel) GetAssigneeFilter() string {
	return t.assigneeFilter
}

// SetAssigneeFilter sets an assignee filter that composes with the status/label filter (bd-gs45.1).
func (t *TreeModel) SetAssigneeFilter(assignee string) {
	t.assigneeFilter = assignee
	t.ApplyFilter(t.currentFilter) // rebuild with all filters
}

// SetIssueQuery applies the shared cross-view query to the tree. In find mode
// the query hides nothing: it only marks the hits n/N step through.
func (t *TreeModel) SetIssueQuery(query IssueQuery, find bool) {
	t.issueQuery = query
	t.findMode = find
	t.sharedQuery = true
	t.searchMode = false
	t.searchQuery = query.Raw()
	t.ApplyFilter(t.currentFilter)
	if len(t.searchMatches) > 0 {
		// A filtered tree already expands the path to each hit; an unfiltered
		// one may have the first hit folded away.
		t.expandPathToNode(t.searchMatches[0])
		t.rebuildFlatList()
		t.SelectByID(t.searchMatches[0].Issue.ID)
		t.revealCursorWithContext()
	}
}

// IsFindMode reports whether the query marks hits without filtering.
func (t *TreeModel) IsFindMode() bool { return t.findMode }

// filterQuery is the part of the shared query that limits the rows.
func (t *TreeModel) filterQuery() IssueQuery {
	if t.findMode {
		return IssueQuery{}
	}
	return t.issueQuery
}

// ApplyFilter sets the current filter and rebuilds the visible flat list (bd-e3w).
func (t *TreeModel) ApplyFilter(filter string) {
	t.currentFilter = filter
	if filter == "" || filter == "all" {
		t.currentFilter = "all"
	}
	// When status, label, and assignee are all "show all", skip filtering
	if t.currentFilter == "all" && t.labelFilter == "" && t.assigneeFilter == "" && t.filterQuery().Empty() {
		t.appliedFilterKey = ""
		t.filterMatches = nil
		t.contextAncestors = nil
		t.contextDescendants = nil
		t.refreshSearchMatches() // matches are scoped to the filter (bd-oe1y)
		t.rebuildFlatList()
		return
	}

	t.filterMatches = make(map[string]bool)
	t.contextAncestors = make(map[string]bool)
	t.contextDescendants = make(map[string]bool)

	// Mark matching nodes
	for id, node := range t.issueMap {
		if t.nodeMatchesFilter(node) {
			t.filterMatches[id] = true
			// Mark all ancestors as context
			ancestor := node.Parent
			for ancestor != nil {
				if ancestor.Issue != nil {
					t.contextAncestors[ancestor.Issue.ID] = true
				}
				ancestor = ancestor.Parent
			}
		}
	}

	// Expand context ancestors so matching descendants are visible (bd-thpt),
	// but only when the user changed the filter. A reload reapplies the same
	// filter to fresh data, and opening the ancestors then would undo every
	// fold the user made under that filter (bd-t3ig).
	if key := t.filterKey(); key != t.appliedFilterKey {
		t.appliedFilterKey = key
		for id := range t.contextAncestors {
			if node, ok := t.issueMap[id]; ok {
				node.Expanded = true
			}
		}
	}

	// A text query keeps each hit's whole branch in view, so the subtree below
	// a hit is context as well. A status, label or assignee filter without a
	// query reveals nothing below its matches (bd-xkxb).
	if !t.filterQuery().Empty() {
		for id := range t.filterMatches {
			t.markContextDescendants(t.issueMap[id])
		}
	}

	// An active search is scoped to the filter, so its matches go stale as soon
	// as the filter changes (bd-oe1y).
	t.refreshSearchMatches()

	t.rebuildFlatList()
}

// filterKey names the combination of filters ApplyFilter applies.
func (t *TreeModel) filterKey() string {
	return strings.Join([]string{t.currentFilter, t.labelFilter, t.assigneeFilter, t.filterQuery().Raw()}, "\x00")
}

// refreshFilteredView recomputes the filter matches for freshly built nodes
// and rebuilds the visible list. The matches belong to the issues they were
// computed from, so a rebuild without this keeps showing yesterday's matches.
func (t *TreeModel) refreshFilteredView() {
	if t.filterMatches == nil {
		t.rebuildFlatList()
		return
	}
	t.ApplyFilter(t.currentFilter)
}

// nodeMatchesFilter checks if a single node matches the current filter (bd-e3w).
func (t *TreeModel) nodeMatchesFilter(node *IssueTreeNode) bool {
	if node == nil || node.Issue == nil {
		return false
	}
	return t.filterQuery().Matches(*node.Issue) && t.passesScopeFilters(node.Issue)
}

// passesScopeFilters checks the label, assignee and status filters, which
// bound both query hits and the branch context revealed around them.
func (t *TreeModel) passesScopeFilters(issue *model.Issue) bool {
	// Label filter (AND with status filter) (bd-dlqi)
	if t.labelFilter != "" {
		hasLabel := false
		for _, l := range issue.Labels {
			if l == t.labelFilter {
				hasLabel = true
				break
			}
		}
		if !hasLabel {
			return false
		}
	}

	// Assignee filter (AND with status/label filter) (bd-gs45.1)
	if t.assigneeFilter != "" && !t.identities.Matches(t.assigneeFilter, issue.Assignee) {
		return false
	}

	switch t.currentFilter {
	case "open":
		return !isClosedLikeStatus(issue.Status)
	case "closed":
		return isClosedLikeStatus(issue.Status)
	case "ready":
		if isClosedLikeStatus(issue.Status) || issue.Status == model.StatusBlocked {
			return false
		}
		return len(t.openBlockerIDs(issue)) == 0
	default:
		return true
	}
}

// markContextDescendants marks the descendants of a query hit that pass the
// scope filters and expands each parent on the way, so the branch is visible.
// A descendant failing a scope filter takes its subtree with it: the tree has
// no way to draw a child without its parent row.
func (t *TreeModel) markContextDescendants(node *IssueTreeNode) {
	if node == nil {
		return
	}
	for _, child := range node.Children {
		if child == nil || child.Issue == nil || !t.passesScopeFilters(child.Issue) {
			continue
		}
		t.contextDescendants[child.Issue.ID] = true
		node.Expanded = true
		t.markContextDescendants(child)
	}
}

// IsFilterDimmed returns true if the node is branch context (an ancestor or a
// descendant of a match, shown dimmed) rather than a direct filter match
// (bd-05v, bd-xkxb).
func (t *TreeModel) IsFilterDimmed(node *IssueTreeNode) bool {
	if node == nil || node.Issue == nil || t.filterMatches == nil {
		return false
	}
	id := node.Issue.ID
	return (t.contextAncestors[id] || t.contextDescendants[id]) && !t.filterMatches[id]
}

// View renders the tree view with a header row and windowed node rendering.
// Implementation for bv-1371, updated for windowed rendering (bv-db02).
// Only renders visible nodes based on viewportOffset and height for O(viewport)
// performance instead of O(n) where n is total nodes.
// The header row is included in the output and accounted for in the visible range.
func (t *TreeModel) View() string {
	if !t.built || len(t.flatList) == 0 {
		return t.renderEmptyState()
	}

	var sb strings.Builder
	layout := t.resolveColumnLayout()

	// Prepend the column header row (bd-0ex, bd-s2k)
	sb.WriteString(t.renderHeader(layout))
	// Show [FOLLOW] badge when follow mode is active (bd-c0c)
	if t.followMode {
		followBadge := t.theme.Renderer.NewStyle().
			Foreground(lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#282A36"}).
			Background(lipgloss.AdaptiveColor{Light: "#27AE60", Dark: "#50FA7B"}).
			Bold(true).
			Render(" FOLLOW ")
		sb.WriteString(" ")
		sb.WriteString(followBadge)
	}
	sb.WriteString("\n")

	// Show XRay indicator when in drill-down mode (bd-0rc)
	if t.xrayRoot != nil && t.xrayRoot.Issue != nil {
		xrayStyle := t.theme.Renderer.NewStyle().
			Foreground(t.theme.Highlight).
			Bold(true)
		sb.WriteString(xrayStyle.Render(fmt.Sprintf("[XRAY: %s]", sanitizeTerminalLine(t.xrayRoot.Issue.Title))))
		sb.WriteString("\n")
	}

	// Render sticky scroll lines if parent is off-screen (bd-2z9)
	stickyLines := t.StickyScrollLines()
	for _, stickyLine := range stickyLines {
		sb.WriteString(stickyLine)
		sb.WriteString("\n")
	}

	// visibleRange budgets rows for the sticky and XRay lines drawn above
	// (bd-tf1v), so every node in it fits within the height.
	start, end := t.visibleRange()

	// Render only visible nodes (bv-db02: windowed rendering)
	for i := start; i < end; i++ {
		node := t.flatList[i]
		if node == nil || node.Issue == nil {
			continue
		}

		isSelected := i == t.cursor
		line := t.renderNodeWithLayout(node, isSelected, layout)

		// renderNode already applies Width + Background for selected rows (bd-hdgh)
		if !isSelected && t.IsFilterDimmed(node) {
			// Context ancestors shown with muted/faint styling (bd-05v)
			dimStyle := t.theme.Renderer.NewStyle().Foreground(t.theme.Muted).Faint(true)
			line = dimStyle.Render(line)
		}

		sb.WriteString(line)
		sb.WriteString("\n")
	}

	// Add position indicator if scrolling is needed (bv-2nax)
	// Only shows when there are more nodes than fit in the viewport
	if len(t.flatList) > t.height && t.height > 0 {
		indicator := t.renderPositionIndicator(start, end)
		sb.WriteString(indicator)
	}

	// Keep accepted queries visible so highlighted matches and n/N navigation
	// always have an on-screen explanation.
	if (t.searchMode || t.searchQuery != "") && !t.sharedQuery {
		sb.WriteString("\n")
		sb.WriteString(t.renderSearchBar())
	}

	// Overlay sort popup on top of the last rows when open (bd-u81)
	if t.sortPopupOpen {
		output := sb.String()
		popupContent := t.RenderSortPopup()
		if popupContent != "" {
			// Split output into lines, replace last N lines with popup
			lines := strings.Split(strings.TrimRight(output, "\n"), "\n")
			popupLines := strings.Split(strings.TrimRight(popupContent, "\n"), "\n")
			// Replace from the bottom
			replaceStart := len(lines) - len(popupLines)
			if replaceStart < 1 { // keep at least the header
				replaceStart = 1
			}
			lines = lines[:replaceStart]
			lines = append(lines, popupLines...)
			return strings.Join(lines, "\n") + "\n"
		}
	}

	if t.columnPopupOpen {
		output := sb.String()
		popupContent := t.RenderColumnPopup()
		if popupContent != "" {
			lines := strings.Split(strings.TrimRight(output, "\n"), "\n")
			popupLines := strings.Split(strings.TrimRight(popupContent, "\n"), "\n")
			replaceStart := len(lines) - len(popupLines)
			if replaceStart < 1 {
				replaceStart = 1
			}
			lines = lines[:replaceStart]
			lines = append(lines, popupLines...)
			return strings.Join(lines, "\n") + "\n"
		}
	}

	return sb.String()
}

// renderPositionIndicator renders the scroll position indicator (bv-2nax).
// Shows page-based format "Page X/Y (start-end of total)" matching list view.
// Uses 1-indexed numbers for user-friendly display.
func (t *TreeModel) renderPositionIndicator(start, end int) string {
	total := len(t.flatList)
	// Convert to 1-indexed for display
	displayStart := start + 1
	displayEnd := end

	pageSize := t.effectiveVisibleCount()
	currentPage, totalPages := t.pageInfo(pageSize)

	indicator := fmt.Sprintf(" Page %d/%d (%d-%d of %d)", currentPage, totalPages, displayStart, displayEnd, total)
	return t.theme.Renderer.NewStyle().
		Foreground(t.theme.Muted).
		Render(indicator)
}

// pageInfo returns the current page number and total pages based on visible count.
// The current page is the one holding the last visible row. The viewport offset
// is clamped to total-pageSize, so when total is not a multiple of pageSize the
// final window starts short of the last page boundary; numbering by the first
// visible row would then never reach the last page.
func (t *TreeModel) pageInfo(pageSize int) (currentPage, totalPages int) {
	total := len(t.flatList)
	if pageSize <= 0 {
		pageSize = 1
	}
	totalPages = (total + pageSize - 1) / pageSize
	if totalPages < 1 {
		totalPages = 1
	}
	end := min(max(t.viewportOffset, 0)+pageSize, total)
	currentPage = max((end+pageSize-1)/pageSize, 1)
	if currentPage > totalPages {
		currentPage = totalPages
	}
	return currentPage, totalPages
}

// PageForwardFull moves the viewport forward by a full page of items.
func (t *TreeModel) PageForwardFull() {
	pageSize := t.effectiveVisibleCount()
	if pageSize < 1 {
		pageSize = 1
	}
	total := len(t.flatList)
	t.cursor += pageSize
	t.viewportOffset += pageSize
	if t.cursor >= total {
		t.cursor = total - 1
	}
	if t.cursor < 0 {
		t.cursor = 0
	}
	// Clamp viewport offset
	maxOffset := total - pageSize
	if maxOffset < 0 {
		maxOffset = 0
	}
	if t.viewportOffset > maxOffset {
		t.viewportOffset = maxOffset
	}
	t.ensureCursorVisible()
}

// PageBackwardFull moves the viewport backward by a full page of items.
func (t *TreeModel) PageBackwardFull() {
	pageSize := t.effectiveVisibleCount()
	if pageSize < 1 {
		pageSize = 1
	}
	t.cursor -= pageSize
	t.viewportOffset -= pageSize
	if t.cursor < 0 {
		t.cursor = 0
	}
	if t.viewportOffset < 0 {
		t.viewportOffset = 0
	}
	t.ensureCursorVisible()
}

// renderEmptyState renders the view when there are no issues.
func (t *TreeModel) renderEmptyState() string {
	r := t.theme.Renderer

	titleStyle := r.NewStyle().
		Foreground(t.theme.Primary).
		Bold(true)

	mutedStyle := r.NewStyle().
		Foreground(t.theme.Muted)

	var sb strings.Builder
	sb.WriteString(titleStyle.Render("Tree View"))
	sb.WriteString("\n\n")
	sb.WriteString(mutedStyle.Render("No issues to display."))
	sb.WriteString("\n\n")
	sb.WriteString(mutedStyle.Render("To create hierarchy, add parent-child dependencies:"))
	sb.WriteString("\n")
	sb.WriteString(mutedStyle.Render("  br dep add <child> parent-child:<parent>"))
	sb.WriteString("\n\n")
	sb.WriteString(mutedStyle.Render("Press E to return to list view."))

	return sb.String()
}

// RenderHeader returns a styled header row for the tree view, with column
// labels aligned to match the row content below (bd-xhyo, bd-y0ct).
// Row layout: [gutter 2] [expand 1] [space 1] [icon 1] [space 1] [status 4] [space 1] [title...] ... [lane 12] [space 2] [age 12] [space 2] [ID maxW]
func (t *TreeModel) RenderHeader() string {
	return t.renderHeader(t.resolveColumnLayout())
}

func (t *TreeModel) headerIssuePrefix() string {
	modeBadge := ""
	if t.IsListView() {
		modeBadge = "[LIST] "
	}
	if t.occurMode {
		modeBadge = fmt.Sprintf("[OCCUR[%s](%d)] ", t.occurPattern, len(t.flatList))
	}
	filterBadge := ""
	if t.currentFilter != "" && t.currentFilter != "all" && !strings.HasPrefix(t.currentFilter, "label:") {
		filterBadge = fmt.Sprintf("[%s] ", strings.ToUpper(t.currentFilter))
	}

	// Left: badges + "Issue" label aligned to where title text starts in rows
	// Row left side at depth 0 includes expand, type, status, and blocker badge slots.
	leftPrefix := modeBadge + filterBadge
	leftPrefixWidth := lipgloss.Width(leftPrefix)
	issueCol := 9 + computedBlockerBadgeWidth // where the title column starts in rows
	if leftPrefixWidth < issueCol {
		leftPrefix += strings.Repeat(" ", issueCol-leftPrefixWidth)
	}
	return leftPrefix + "Issue"
}

func (layout treeColumnLayout) headerColumns() string {
	rightParts := make([]string, 0, 10)
	if layout.priority {
		rightParts = append(rightParts, fmt.Sprintf("%-*s", treePriorityColumnWidth, "PRI"))
	}
	if layout.dispatch {
		rightParts = append(rightParts, fmt.Sprintf("%-12s", strings.ToUpper(dispatchColumnName)))
	}
	if layout.creator {
		rightParts = append(rightParts, fmt.Sprintf("%-*s", layout.creatorWidth, "CREATOR"))
	}
	if layout.assignee {
		rightParts = append(rightParts, fmt.Sprintf("%-*s", layout.assigneeWidth, "ASSIGNEE"))
	}
	for _, column := range layout.timeColumns() {
		rightParts = append(rightParts, fmt.Sprintf("%*s", treeTimeColumnWidth, strings.ToUpper(column.String())))
	}
	if layout.decisions {
		rightParts = append(rightParts, fmt.Sprintf("%-*s", treeDecisionsColumnWidth, "MEMORY LINKS"))
	}
	if layout.id {
		rightParts = append(rightParts, fmt.Sprintf("%-*s", layout.maxIDWidth, "ID"))
	}
	return strings.Join(rightParts, "  ")
}

func (t *TreeModel) renderHeader(layout treeColumnLayout) string {
	width := t.width
	if width <= 0 {
		width = 80
	}
	headerStyle := t.theme.Renderer.NewStyle().
		Foreground(lipgloss.AdaptiveColor{Light: "#333333", Dark: "#F8F8F2"}).
		Bold(true).
		Width(width)
	leftPrefix := t.headerIssuePrefix()

	// The sort badge sits beside the Issue label rather than over a column,
	// because the sort field and the column contents are independent.
	sortBadge := fmt.Sprintf(" [%s %s]", t.sortField.String(), t.sortDirection.Indicator())
	rightSide := layout.headerColumns()
	rightWidth := lipgloss.Width(rightSide)

	if lipgloss.Width(leftPrefix)+lipgloss.Width(sortBadge)+rightWidth+2 <= width {
		leftPrefix += sortBadge
	}
	leftPrefixWidth := lipgloss.Width(leftPrefix)

	// Fill space between "Issue" label and right columns.
	// Keep the right cluster offset in sync with renderNode() so "ID" starts on
	// the same column as row values (bd-y0ct).
	fillWidth := width - leftPrefixWidth - rightWidth - 2
	if fillWidth < 0 {
		fillWidth = 0
	}

	headerText := leftPrefix + strings.Repeat(" ", fillWidth) + rightSide
	return headerStyle.Render(headerText)
}

// injectBackground injects a background ANSI sequence that persists through
// inner SGR resets. It replaces every \x1b[0m (full reset) with a reset followed
// by the background re-application, so styled segments don't kill the row
// background. The bgSeq should be like "\x1b[48;2;R;G;Bm" (bd-hdgh).
func injectBackground(s, bgSeq string) string {
	// Handle both \x1b[0m and \x1b[m (equivalent reset forms)
	s = strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+bgSeq)
	s = strings.ReplaceAll(s, "\x1b[m", "\x1b[m"+bgSeq)
	// Wrap: set bg at start, reset at end
	s = bgSeq + s + "\x1b[0m"
	return s
}

// bgSeqFromColor returns the ANSI 24-bit background escape sequence for a hex color.
// Falls back to empty string if the color can't be parsed.
func bgSeqFromColor(c lipgloss.TerminalColor, r *lipgloss.Renderer) string {
	// Resolve the adaptive color via a dummy render, then extract the bg sequence.
	// Use a simpler approach: render a space with the background and extract the ANSI prefix.
	styled := r.NewStyle().Background(c).Render(" ")
	// Find the SGR sequence before the space
	idx := strings.Index(styled, " ")
	if idx > 0 {
		return styled[:idx]
	}
	return ""
}

// renderNode renders a single tree node with column-aligned layout matching the
// main list delegate: [tree-prefix] [expand] [type] [prio-badge] [status-badge] [ID] [title] [age]
func (t *TreeModel) renderNode(node *IssueTreeNode, isSelected bool, maxIDWidth int) string {
	layout := t.resolveColumnLayout()
	if layout.id {
		layout.maxIDWidth = maxIDWidth
	}
	return t.renderNodeWithLayout(node, isSelected, layout)
}

// renderNodePrefix is shared with column sizing so decorations and hierarchy
// consume the same space in the budget and in the rendered row.
func (t *TreeModel) renderNodePrefix(node *IssueTreeNode, isSelected bool) string {
	rawIssue := node.Issue
	r := t.theme.Renderer
	var leftSide strings.Builder

	// ── Mark indicator (bd-cz0) ──
	if t.IsMarked(rawIssue.ID) {
		markStyle := r.NewStyle().Foreground(t.theme.Highlight).Bold(true)
		leftSide.WriteString(markStyle.Render("●"))
	}

	// ── Tree prefix (indentation + branch characters) ──
	prefix := t.buildTreePrefix(node)
	leftSide.WriteString(prefix)

	// ── Expand/collapse indicator ──
	indicator := t.getExpandIndicator(node)
	indicatorStyle := r.NewStyle().Foreground(t.theme.Secondary)
	leftSide.WriteString(indicatorStyle.Render(indicator))
	leftSide.WriteString(" ")

	// ── Type icon (JIRA-style, bd-arxp) ──
	typeIcon, typeIconColor := t.theme.GetTypeIcon(sanitizeTerminalLine(string(rawIssue.IssueType)))
	typeIconStyle := r.NewStyle().Foreground(typeIconColor)
	leftSide.WriteString(typeIconStyle.Render(typeIcon))
	leftSide.WriteString(" ")

	// ── Status badge (polished, matching delegate) ──
	statusBadge := RenderStatusBadge(sanitizeTerminalLine(string(rawIssue.Status)))
	leftSide.WriteString(statusBadge)
	leftSide.WriteString(" ")

	blockerBadge := ""
	if blockerCount := len(t.openBlockerIDs(rawIssue)); blockerCount > 0 {
		blockerBadge = fmt.Sprintf("◈%d", blockerCount)
		blockerBadge = truncateRunesHelper(blockerBadge, computedBlockerBadgeWidth-1, "…")
	}
	blockerStyle := r.NewStyle().Foreground(t.theme.Highlight)
	if isSelected {
		blockerStyle = r.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#000000", Dark: "#1A1A1A"})
	}
	leftSide.WriteString(blockerStyle.Render(fmt.Sprintf("%-3s", blockerBadge)))
	leftSide.WriteString(" ")

	if t.bookmarks[rawIssue.ID] {
		bookmarkStyle := r.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#B8860B", Dark: "#F1FA8C"})
		leftSide.WriteString(bookmarkStyle.Render("\u2605"))
		leftSide.WriteString(" ")
	}
	return leftSide.String()
}

func (t *TreeModel) renderNodeWithLayout(node *IssueTreeNode, isSelected bool, layout treeColumnLayout) string {
	if node == nil || node.Issue == nil {
		return ""
	}

	rawIssue := node.Issue
	displayIssue := sanitizeIssueForTerminal(*rawIssue)
	issue := &displayIssue
	r := t.theme.Renderer
	width := t.width
	if width <= 0 {
		width = 80
	}
	// The spare terminal cell prevents wrapping at the right edge.
	width = width - 1 - selectionGutterWidth

	var leftSide strings.Builder
	leftSide.WriteString(t.renderNodePrefix(node, isSelected))

	// ── Calculate fixed widths (ID moved to right side, bd-03l) ──
	// Measure the rendered prefix so multi-width icons and styled badges cannot
	// shift the right-side columns when the layout is tight.
	fixedWidth := lipgloss.Width(leftSide.String())

	// ── Right side: dispatch state + age + short ID (bd-03l) ──
	// Use dark text when selected (highlight background needs contrast, bd-hdgh)
	rightWidth := 0
	var rightParts []string
	darkFg := lipgloss.AdaptiveColor{Light: "#000000", Dark: "#1A1A1A"}
	if layout.priority {
		priorityStyle := r.NewStyle().Foreground(t.GetPriorityColor(issue.Priority))
		if isSelected {
			priorityStyle = r.NewStyle().Foreground(darkFg)
		}
		rightParts = append(rightParts, priorityStyle.Render(formatPriorityCell(issue.Priority)))
	}
	if layout.dispatch {
		stage := truncateRunesHelper(dispatchState(issue.Labels), 12, "…")
		stageStyle := t.theme.SecondaryText
		if isSelected {
			stageStyle = r.NewStyle().Foreground(darkFg)
		}
		rightParts = append(rightParts, stageStyle.Render(fmt.Sprintf("%-12s", stage)))
	}
	personStyle := t.theme.SecondaryText
	if isSelected {
		personStyle = r.NewStyle().Foreground(darkFg)
	}
	if layout.creator {
		rightParts = append(rightParts, personStyle.Render(formatPersonCell(personLabel(t.identities, rawIssue.CreatedBy), layout.creatorWidth)))
	}
	if layout.assignee {
		rightParts = append(rightParts, personStyle.Render(formatPersonCell(personLabel(t.identities, rawIssue.Assignee), layout.assigneeWidth)))
	}
	timeStyle := t.theme.MutedText
	if isSelected {
		timeStyle = r.NewStyle().Foreground(darkFg)
	}
	for _, column := range layout.timeColumns() {
		cell := formatTimeCell(issueTime(issue, column), t.absoluteTimeLayout(), time.Now())
		rightParts = append(rightParts, timeStyle.Render(cell))
	}
	if layout.decisions {
		rightParts = append(rightParts, t.renderDecisionCell(rawIssue.ID, isSelected))
	}

	// Short ID suffix at the far right, left-aligned to maxIDWidth for column alignment (bd-03l, bd-uyzc)
	if layout.id {
		shortID := shortIDSuffix(issue.ID)
		paddedID := fmt.Sprintf("%-*s", layout.maxIDWidth, shortID)
		idStyle := t.theme.SecondaryText
		if isSelected {
			idStyle = r.NewStyle().Foreground(darkFg)
		}
		rightParts = append(rightParts, idStyle.Render(paddedID))
	}
	rightWidth = lipgloss.Width(strings.Join(rightParts, "  "))

	// ── Title (fills remaining space) ──
	titleWidth := width - fixedWidth - rightWidth - 2
	if titleWidth < treeMinTitleWidth {
		titleWidth = treeMinTitleWidth
	}
	// The release badge follows the title inside the title cell, so the
	// columns keep their places. It is the first thing a narrow row drops.
	titleCellWidth := titleWidth
	badge, badgeColor := t.epicReleaseBadge(rawIssue)
	if badge != "" {
		if bw := lipgloss.Width(badge) + 1; titleWidth-bw >= treeReleaseBadgeMinTitle {
			titleWidth -= bw
		} else {
			badge = ""
		}
	}

	var continuation []string
	title := truncateRunesHelper(issue.Title, titleWidth, "…")
	if t.wrapTitles {
		lines := wrapTitleLines(issue.Title, titleWidth)
		title, continuation = lines[0], lines[1:]
	}
	if badge == "" {
		if w := lipgloss.Width(title); w < titleWidth {
			title += strings.Repeat(" ", titleWidth-w)
		}
	}

	// A filter hit keeps its normal colours: non-matching branches are hidden
	// and branch context is dimmed, so the cursor is the only emphasis (bd-xkxb).
	// Find mode hides and dims nothing, so the title is the only thing that
	// tells a hit from the rows around it. Orange is the colour k9s marks find
	// hits with; the theme's orange is the deferred status colour.
	titleStyle := r.NewStyle()
	if isSelected {
		titleStyle = titleStyle.Foreground(lipgloss.AdaptiveColor{Light: "#000000", Dark: "#1A1A1A"}).Bold(true)
	} else if t.findMode && t.searchMatchIDs[issue.ID] {
		titleStyle = titleStyle.Foreground(t.theme.Deferred).Bold(true).Underline(true)
	} else {
		titleStyle = titleStyle.Foreground(lipgloss.AdaptiveColor{Light: "#333333", Dark: "#E8E8E8"})
	}

	// ── Right side ──
	rightSide := strings.Join(rightParts, "  ")
	rightLen := lipgloss.Width(rightSide)

	// ── Build highlighted portion (title + padding + right) separately (bd-hdgh) ──
	// The highlight background starts at the title, not the full row.
	leftLen := lipgloss.Width(leftSide.String())
	padding := width - leftLen - titleCellWidth - rightLen - 2 // -2 for spaces around right
	if padding < 0 {
		padding = 0
	}

	titleCell := titleStyle.Render(title)
	if badge != "" {
		if isSelected {
			badgeColor = darkFg
		}
		titleCell += " " + r.NewStyle().Foreground(badgeColor).Render(badge)
		if w := lipgloss.Width(titleCell); w < titleCellWidth {
			titleCell += strings.Repeat(" ", titleCellWidth-w)
		}
	}

	// Title portion: title + padding + right side
	titlePortion := titleCell + strings.Repeat(" ", padding) + " " + rightSide

	if isSelected {
		// Calculate remaining width for the highlighted portion
		highlightWidth := width - leftLen
		if highlightWidth < 1 {
			highlightWidth = 1
		}
		// Pad to fill the rest of the row
		visualW := lipgloss.Width(titlePortion)
		if visualW < highlightWidth {
			titlePortion += strings.Repeat(" ", highlightWidth-visualW)
		}
		// Inject background through all inner resets so it spans the full title area
		bgSeq := bgSeqFromColor(t.theme.Highlight, r)
		if bgSeq != "" {
			titlePortion = injectBackground(titlePortion, bgSeq)
		}
	}

	leftSide.WriteString(titlePortion)

	// Style.Width word-wraps an over-wide row onto a second line, which shifts
	// every row below it. Cut the row first so Width only pads.
	rowStyle := r.NewStyle().Width(width).MaxWidth(width)
	rows := []string{rowStyle.Render(ansi.Truncate(leftSide.String(), width, ""))}

	// Continuation lines start under the title so the columns to the left
	// stay readable as one block per issue.
	for _, line := range continuation {
		portion := titleStyle.Render(line)
		if isSelected {
			if pad := width - leftLen - lipgloss.Width(portion); pad > 0 {
				portion += strings.Repeat(" ", pad)
			}
			if bgSeq := bgSeqFromColor(t.theme.Highlight, r); bgSeq != "" {
				portion = injectBackground(portion, bgSeq)
			}
		}
		rows = append(rows, rowStyle.Render(strings.Repeat(" ", leftLen)+portion))
	}

	return strings.Join(rows, "\n")
}

// wrapTitleLines breaks title at word boundaries into lines of at most width
// cells. A word longer than width is split, so every line fits.
func wrapTitleLines(title string, width int) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(title) {
		for lipgloss.Width(word) > width {
			if line != "" {
				lines = append(lines, line)
				line = ""
			}
			head := truncateRunesHelper(word, width, "")
			lines = append(lines, head)
			word = word[len(head):]
		}
		switch {
		case line == "":
			line = word
		case lipgloss.Width(line)+1+lipgloss.Width(word) <= width:
			line += " " + word
		default:
			lines = append(lines, line)
			line = word
		}
	}
	if line != "" || len(lines) == 0 {
		lines = append(lines, line)
	}
	return lines
}

func (t *TreeModel) resolveColumnLayout() treeColumnLayout {
	if t.columnLayoutValid {
		return t.columnLayoutCache
	}
	effectiveWidth := t.width
	if effectiveWidth <= 0 {
		effectiveWidth = 80
	}
	layout := treeColumnLayout{
		created:  resolveColumnPreference(t.ColumnPreference(TreeColumnCreated), effectiveWidth > 60),
		id:       resolveColumnPreference(t.ColumnPreference(TreeColumnID), true),
		priority: resolveColumnPreference(t.ColumnPreference(TreeColumnPriority), true),
		dispatch: resolveColumnPreference(t.ColumnPreference(TreeColumnDispatch), true),
		// People and the other time columns cost title width on every row, so
		// they appear only on request.
		creator:  resolveColumnPreference(t.ColumnPreference(TreeColumnCreator), false),
		assignee: resolveColumnPreference(t.ColumnPreference(TreeColumnAssignee), false),
		updated:  resolveColumnPreference(t.ColumnPreference(TreeColumnUpdated), false),
		deferred: resolveColumnPreference(t.ColumnPreference(TreeColumnDeferred), false),
		due:      resolveColumnPreference(t.ColumnPreference(TreeColumnDue), false),
		// Only a Memory graph workspace has decisions to show; elsewhere the
		// column would be blank on every row.
		decisions: t.hasDecisions && resolveColumnPreference(t.ColumnPreference(TreeColumnDecisions), effectiveWidth > 120),
	}
	if layout.id {
		layout.maxIDWidth = t.displayedMaxIDWidth()
	}
	layout.creatorWidth, layout.assigneeWidth = treePersonColumnWidth, treePersonColumnWidth
	// Viewport budgets assume one line per unwrapped issue. Person columns
	// share the space left by the header, row prefix and minimum title.
	personLimit := max(treePersonColumnWidth, effectiveWidth/4)
	if layout.creator || layout.assignee {
		leftBudget := lipgloss.Width(t.headerIssuePrefix()) + 2
		for _, node := range t.flatList {
			if node == nil || node.Issue == nil {
				continue
			}
			rowBudget := 1 + selectionGutterWidth + lipgloss.Width(t.renderNodePrefix(node, false)) + treeMinTitleWidth + 2
			leftBudget = max(leftBudget, rowBudget)
			if layout.creator {
				layout.creatorWidth = min(personLimit, max(layout.creatorWidth, lipgloss.Width(personLabel(t.identities, node.Issue.CreatedBy))))
			}
			if layout.assignee {
				layout.assigneeWidth = min(personLimit, max(layout.assigneeWidth, lipgloss.Width(personLabel(t.identities, node.Issue.Assignee))))
			}
		}
		overflow := leftBudget + lipgloss.Width(layout.headerColumns()) - effectiveWidth
		for overflow > 0 {
			shrinkCreator := layout.creator && layout.creatorWidth > len("CREATOR")
			shrinkAssignee := layout.assignee && layout.assigneeWidth > len("ASSIGNEE")
			if !shrinkCreator && !shrinkAssignee {
				break
			}
			if shrinkCreator && (!shrinkAssignee || layout.creatorWidth >= layout.assigneeWidth) {
				layout.creatorWidth--
			} else {
				layout.assigneeWidth--
			}
			overflow--
		}
	}
	t.columnLayoutCache = layout
	t.columnLayoutValid = true
	return layout
}

func (t *TreeModel) invalidateColumnLayout() {
	t.columnLayoutValid = false
}

// SetDecisionLookup sets where the tree finds the Memory graph for its
// Memory Links column and detail section. A nil lookup means the project has no
// graph.
func (t *TreeModel) SetDecisionLookup(lookup func() (datasource.MemoryGraph, bool)) {
	t.decisionLookup = lookup
	t.refreshDecisions()
}

func (t *TreeModel) refreshDecisions() {
	had := t.hasDecisions
	t.decisions, t.hasDecisions = datasource.MemoryGraph{}, false
	if t.decisionLookup != nil {
		t.decisions, t.hasDecisions = t.decisionLookup()
	}
	if had != t.hasDecisions {
		t.invalidateColumnLayout()
	}
}

// MemoryGraph returns the graph behind the Memory Links column, if any.
func (t *TreeModel) MemoryGraph() (datasource.MemoryGraph, bool) {
	return t.decisions, t.hasDecisions
}

// The column contains a neutral count; full titles live in the detail pane.
const treeDecisionsColumnWidth = 16

func decisionCell(g datasource.MemoryGraph, id string) string {
	count := len(g.MemoryLinks(id))
	if count == 1 {
		return "1 Link"
	}
	return fmt.Sprintf("%d Links", count)
}

func (t *TreeModel) renderDecisionCell(id string, isSelected bool) string {
	text := decisionCell(t.decisions, id)
	cell := fmt.Sprintf("%-*s", treeDecisionsColumnWidth, truncateRunesHelper(text, treeDecisionsColumnWidth, "…"))
	if isSelected {
		return t.theme.Renderer.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#000000", Dark: "#1A1A1A"}).Render(cell)
	}
	return t.theme.MutedText.Render(cell)
}

// treePriorityColumnWidth fits the "PRI" header and a "P0".."P4" value.
const treePriorityColumnWidth = 3

func formatPriorityCell(priority int) string {
	return fmt.Sprintf("%-*s", treePriorityColumnWidth, fmt.Sprintf("P%d", priority))
}

// treePersonColumnWidth is the preferred width before labels need more room.
const treePersonColumnWidth = 12

const treeMinTitleWidth = 5

// treeReleaseBadgeMinTitle is the title width a row keeps before it shows an
// epic's release badge, and treeReleaseTitleMax caps the release name in it.
const (
	treeReleaseBadgeMinTitle = 16
	treeReleaseTitleMax      = 13
)

// epicReleaseBadge is "⚑ v1.4.0" for an epic with a release, with "+n" when
// n more open releases hold it (docs/adr/0026), and its state color. Other
// issues get "".
func (t *TreeModel) epicReleaseBadge(issue *model.Issue) (string, lipgloss.TerminalColor) {
	if issue.IssueType != model.TypeEpic {
		return "", nil
	}
	er, ok := t.epicReleases[issue.ID]
	if !ok {
		return "", nil
	}
	text := "⚑ " + truncateRunesHelper(detailReleaseTitle(er.Release.Issue), treeReleaseTitleMax, "…")
	if n := len(er.Conflicts); n > 0 {
		text += fmt.Sprintf(" +%d", n)
	}
	return text, releaseStateColor(t.theme, er.Release.State)
}

func formatPersonCell(label string, width int) string {
	if label == "" {
		return strings.Repeat(" ", width)
	}
	cell := truncateRunesHelper(label, width, "…")
	return cell + strings.Repeat(" ", max(0, width-lipgloss.Width(cell)))
}

// The absolute layouts show the date and the time to the minute in local time.
// The year is left out: every row pays for each character, and the age format
// already covers anything old enough for the year to matter. Both layouts have
// the same width, so the date order never moves a column.
const (
	treeDayFirstTimeLayout   = "02-01 15:04"
	treeMonthFirstTimeLayout = "01-02 15:04"
	treeTimeColumnWidth      = len(treeDayFirstTimeLayout)
)

// timeColumns lists the visible time columns in their on-screen order.
func (l treeColumnLayout) timeColumns() []TreeColumn {
	columns := make([]TreeColumn, 0, 4)
	if l.created {
		columns = append(columns, TreeColumnCreated)
	}
	if l.updated {
		columns = append(columns, TreeColumnUpdated)
	}
	if l.deferred {
		columns = append(columns, TreeColumnDeferred)
	}
	if l.due {
		columns = append(columns, TreeColumnDue)
	}
	return columns
}

// issueTime returns the timestamp a time column shows, or nil when the issue
// has none.
func issueTime(issue *model.Issue, column TreeColumn) *time.Time {
	switch column {
	case TreeColumnCreated:
		return &issue.CreatedAt
	case TreeColumnUpdated:
		return &issue.UpdatedAt
	case TreeColumnDeferred:
		return issue.DeferUntil
	case TreeColumnDue:
		return issue.DueDate
	default:
		return nil
	}
}

// formatTimeCell renders a right-aligned time cell: an age ("5m ago", "in 3d")
// or, when absoluteLayout is set, the local date and minute in that layout.
func formatTimeCell(at *time.Time, absoluteLayout string, now time.Time) string {
	if at == nil || at.IsZero() {
		return strings.Repeat(" ", treeTimeColumnWidth)
	}
	var cell string
	switch d := at.Sub(now); {
	case absoluteLayout != "":
		cell = at.Local().Format(absoluteLayout)
	case d >= time.Minute:
		cell = "in " + durationLabel(d)
	case d > -time.Minute:
		cell = "now"
	default:
		cell = durationLabel(-d) + " ago"
	}
	return fmt.Sprintf("%*s", treeTimeColumnWidth, cell)
}

// ToggleTimeFormat switches every time column between ages and absolute
// timestamps.
func (t *TreeModel) ToggleTimeFormat() {
	t.absoluteTimes = !t.absoluteTimes
}

// SetMonthFirst chooses MM-DD over DD-MM for absolute timestamps.
func (t *TreeModel) SetMonthFirst(monthFirst bool) {
	t.monthFirst = monthFirst
}

// absoluteTimeLayout returns the layout for absolute timestamps, or "" while
// the time columns show ages.
func (t *TreeModel) absoluteTimeLayout() string {
	switch {
	case !t.absoluteTimes:
		return ""
	case t.monthFirst:
		return treeMonthFirstTimeLayout
	default:
		return treeDayFirstTimeLayout
	}
}

func resolveColumnPreference(preference ColumnPreference, autoVisible bool) bool {
	switch preference {
	case ColumnShow:
		return true
	case ColumnHide:
		return false
	default:
		return autoVisible
	}
}

func (t *TreeModel) displayedMaxIDWidth() int {
	maxIDWidth := 2
	for _, node := range t.flatList {
		if node == nil || node.Issue == nil {
			continue
		}
		if width := lipgloss.Width(shortIDSuffix(node.Issue.ID)); width > maxIDWidth {
			maxIDWidth = width
		}
	}
	return maxIDWidth
}

// DispatchStateDimension identifies dispatch state independently of the harness
// that wrote it. Readers derive their label prefix from this constant.
const DispatchStateDimension = "dispatch"

// dispatchColumnName names the dispatcher stage column in the column picker;
// the tree header is its upper-case form.
const dispatchColumnName = "Dispatch"

// dispatchState returns the stage the dispatcher recorded on a task, or "" for
// a task no dispatcher has picked up.
func dispatchState(labels []string) string {
	prefix := DispatchStateDimension + ":"
	for _, label := range labels {
		if strings.HasPrefix(label, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(label, prefix))
		}
	}
	return ""
}

// buildTreePrefix builds the indentation and branch characters for a node.
func (t *TreeModel) buildTreePrefix(node *IssueTreeNode) string {
	if node.Depth == 0 {
		return "" // Root nodes have no prefix
	}

	r := t.theme.Renderer
	treeStyle := r.NewStyle().Foreground(t.theme.Muted)

	var prefixParts []string

	// Walk up the tree to build prefix
	ancestors := t.getAncestors(node)

	// For each ancestor level, determine if we need a vertical line
	for i := 0; i < len(ancestors)-1; i++ {
		ancestor := ancestors[i]
		if t.hasSiblingsBelow(ancestor) {
			prefixParts = append(prefixParts, "│   ")
		} else {
			prefixParts = append(prefixParts, "    ")
		}
	}

	// Add the branch character for this node
	if t.isLastChild(node) {
		prefixParts = append(prefixParts, "└── ")
	} else {
		prefixParts = append(prefixParts, "├── ")
	}

	prefix := strings.Join(prefixParts, "")
	return treeStyle.Render(prefix)
}

// getAncestors returns the ancestors of a node from root to parent, with the node itself at the end.
// The last element is the node - used by buildTreePrefix which iterates to len-1.
func (t *TreeModel) getAncestors(node *IssueTreeNode) []*IssueTreeNode {
	var ancestors []*IssueTreeNode
	current := node.Parent
	for current != nil {
		ancestors = append([]*IssueTreeNode{current}, ancestors...)
		current = current.Parent
	}
	ancestors = append(ancestors, node) // Include the node at the end
	return ancestors
}

// hasSiblingsBelow checks if a node has siblings below it in the tree.
func (t *TreeModel) hasSiblingsBelow(node *IssueTreeNode) bool {
	if node.Parent == nil {
		// For root nodes, check if there are more roots after this one
		for i, root := range t.roots {
			if root == node {
				return i < len(t.roots)-1
			}
		}
		return false
	}

	// For non-root nodes, check siblings
	for i, sibling := range node.Parent.Children {
		if sibling == node {
			return i < len(node.Parent.Children)-1
		}
	}
	return false
}

// isLastChild checks if a node is the last child of its parent.
func (t *TreeModel) isLastChild(node *IssueTreeNode) bool {
	if node.Parent == nil {
		// For root nodes, check if it's the last root
		return len(t.roots) > 0 && t.roots[len(t.roots)-1] == node
	}

	parent := node.Parent
	return len(parent.Children) > 0 && parent.Children[len(parent.Children)-1] == node
}

// getExpandIndicator returns the expand/collapse indicator for a node.
func (t *TreeModel) getExpandIndicator(node *IssueTreeNode) string {
	if len(node.Children) == 0 {
		return " " // Leaf node: no indicator
	}
	if node.Expanded {
		return "▾" // Expanded
	}
	return "▸" // Collapsed
}

// truncateTitle truncates a title to the given max length with ellipsis.
func (t *TreeModel) truncateTitle(title string, maxLen int) string {
	if maxLen <= 3 {
		return "..."
	}

	runes := []rune(title)
	if len(runes) <= maxLen {
		return title
	}

	return string(runes[:maxLen-1]) + "…"
}

// GetPriorityColor returns the color for a priority level.
func (t *TreeModel) GetPriorityColor(priority int) lipgloss.AdaptiveColor {
	switch priority {
	case 0:
		return t.theme.Primary // Critical - red/bright
	case 1:
		return t.theme.Highlight // High - highlighted
	case 2:
		return t.theme.Secondary // Medium - yellow
	default:
		return t.theme.Muted // Low/backlog - gray
	}
}

// SelectedIssue returns the currently selected issue, or nil if none.
func (t *TreeModel) SelectedIssue() *model.Issue {
	if t.cursor >= 0 && t.cursor < len(t.flatList) {
		if node := t.flatList[t.cursor]; node != nil {
			return node.Issue
		}
	}
	return nil
}

// SelectedNode returns the currently selected tree node, or nil if none.
func (t *TreeModel) SelectedNode() *IssueTreeNode {
	if t.cursor >= 0 && t.cursor < len(t.flatList) {
		return t.flatList[t.cursor]
	}
	return nil
}

// SelectedBranchPathIDs returns the levels f steps through for the selected
// node: its ancestors from the top-level root down, then the node itself when
// it has children. A leaf adds nothing, because limiting the view to a single
// row shows no branch. A standalone leaf resolves to itself alone.
func (t *TreeModel) SelectedBranchPathIDs() []string {
	node := t.SelectedNode()
	if node == nil || node.Issue == nil {
		return nil
	}
	var path []string
	if len(node.Children) > 0 {
		path = append(path, node.Issue.ID)
	}
	for ancestor := node.Parent; ancestor != nil; ancestor = ancestor.Parent {
		if ancestor.Issue != nil {
			path = append(path, ancestor.Issue.ID)
		}
	}
	if len(path) == 0 {
		return []string{node.Issue.ID}
	}
	slices.Reverse(path)
	return path
}

// MoveDown moves the cursor down in the flat list.
func (t *TreeModel) MoveDown() {
	if t.cursor < len(t.flatList)-1 {
		t.cursor++
		t.ensureCursorVisible()
	}
}

// MoveUp moves the cursor up in the flat list.
func (t *TreeModel) MoveUp() {
	if t.cursor > 0 {
		t.cursor--
		t.ensureCursorVisible()
	}
}

// ToggleExpand expands or collapses the currently selected node.
func (t *TreeModel) ToggleExpand() {
	node := t.SelectedNode()
	if node != nil && len(node.Children) > 0 {
		node.Expanded = !node.Expanded
		t.rebuildFlatList()
		t.saveState() // Persist expand/collapse state (bv-19vz)
		t.ensureCursorVisible()
	}
}

// ExpandAll expands all nodes in the tree.
func (t *TreeModel) ExpandAll() {
	for _, root := range t.roots {
		t.setExpandedRecursive(root, true)
	}
	t.rebuildFlatList()
	t.saveState() // Persist expand/collapse state (bv-19vz)
	t.ensureCursorVisible()
}

// ToggleExpandCollapseAll toggles between expand-all and collapse-all.
// If any expandable node is collapsed, expands all. Otherwise collapses all.
func (t *TreeModel) ToggleExpandCollapseAll() {
	if t.hasAnyCollapsed() {
		t.ExpandAll()
	} else {
		t.CollapseAll()
	}
}

// hasAnyCollapsed returns true if any node with children is collapsed.
func (t *TreeModel) hasAnyCollapsed() bool {
	for _, root := range t.roots {
		if t.nodeHasCollapsed(root) {
			return true
		}
	}
	return false
}

// nodeHasCollapsed recursively checks if a node or its descendants are collapsed.
func (t *TreeModel) nodeHasCollapsed(node *IssueTreeNode) bool {
	if len(node.Children) > 0 && !node.Expanded {
		return true
	}
	for _, child := range node.Children {
		if t.nodeHasCollapsed(child) {
			return true
		}
	}
	return false
}

// CollapseAll collapses all nodes in the tree.
func (t *TreeModel) CollapseAll() {
	for _, root := range t.roots {
		t.setExpandedRecursive(root, false)
	}
	t.rebuildFlatList()
	t.saveState() // Persist expand/collapse state (bv-19vz)
	t.ensureCursorVisible()
}

// JumpToTop moves cursor to the first node.
func (t *TreeModel) JumpToTop() {
	t.cursor = 0
	t.ensureCursorVisible()
}

// JumpToBottom moves cursor to the last node.
func (t *TreeModel) JumpToBottom() {
	if len(t.flatList) > 0 {
		t.cursor = len(t.flatList) - 1
		t.ensureCursorVisible()
	}
}

// JumpToParent moves cursor to the parent of the currently selected node.
// If already at a root node, does nothing.
func (t *TreeModel) JumpToParent() {
	node := t.SelectedNode()
	if node == nil || node.Parent == nil {
		return // No node selected or already at root
	}

	// Find parent in flatList
	for i, n := range t.flatList {
		if n == node.Parent {
			t.cursor = i
			t.ensureCursorVisible()
			return
		}
	}
}

// getSiblings returns the sibling slice for a node (parent's children or roots).
func (t *TreeModel) getSiblings(node *IssueTreeNode) []*IssueTreeNode {
	if node == nil {
		return nil
	}
	if node.Parent == nil {
		return t.roots
	}
	return node.Parent.Children
}

// NextSibling moves cursor to the next visible sibling at the same depth.
// If already at the last visible sibling, does nothing.
func (t *TreeModel) NextSibling() {
	node := t.SelectedNode()
	if node == nil {
		return
	}

	for i := t.cursor + 1; i < len(t.flatList); i++ {
		next := t.flatList[i]
		if next.Depth < node.Depth {
			return
		}
		if next.Parent == node.Parent {
			t.cursor = i
			t.ensureCursorVisible()
			return
		}
	}
}

// PrevSibling moves cursor to the previous visible sibling at the same depth.
// If already at the first visible sibling, does nothing.
func (t *TreeModel) PrevSibling() {
	node := t.SelectedNode()
	if node == nil {
		return
	}

	for i := t.cursor - 1; i >= 0; i-- {
		prev := t.flatList[i]
		if prev.Depth < node.Depth {
			return
		}
		if prev.Parent == node.Parent {
			t.cursor = i
			t.ensureCursorVisible()
			return
		}
	}
}

// FirstSibling moves cursor to the first sibling at the same depth (bd-ryu).
func (t *TreeModel) FirstSibling() {
	node := t.SelectedNode()
	if node == nil {
		return
	}

	siblings := t.getSiblings(node)
	if len(siblings) == 0 {
		return
	}
	first := siblings[0]
	for j, n := range t.flatList {
		if n == first {
			t.cursor = j
			t.ensureCursorVisible()
			return
		}
	}
}

// LastSibling moves cursor to the last sibling at the same depth (bd-ryu).
func (t *TreeModel) LastSibling() {
	node := t.SelectedNode()
	if node == nil {
		return
	}

	siblings := t.getSiblings(node)
	if len(siblings) == 0 {
		return
	}
	last := siblings[len(siblings)-1]
	for j, n := range t.flatList {
		if n == last {
			t.cursor = j
			t.ensureCursorVisible()
			return
		}
	}
}

// CycleNodeVisibility implements TAB cycling on the current node (bd-8of, bd-g4w7).
// Cycle: folded -> children visible -> folded (2-state toggle).
// On a leaf node, does nothing.
func (t *TreeModel) CycleNodeVisibility() {
	node := t.SelectedNode()
	if node == nil || node.Issue == nil || len(node.Children) == 0 {
		return // Leaf or no node
	}

	if t.cycleStates == nil {
		t.cycleStates = make(map[string]int)
	}

	id := node.Issue.ID

	// Detect current state if not explicitly set
	state, explicit := t.cycleStates[id]
	if !explicit {
		state = t.detectNodeCycleState(node)
		// Map subtree-expanded (2) to children-visible (1) for 2-state cycle
		if state == 2 {
			state = 1
		}
	}

	// Advance to next state (2-state: 0 <-> 1)
	switch state {
	case 0: // folded -> children visible
		node.Expanded = true
		// Collapse all children (show only direct children)
		for _, child := range node.Children {
			t.setExpandedRecursive(child, false)
		}
		t.cycleStates[id] = 1
	default: // children visible -> folded
		node.Expanded = false
		t.setExpandedRecursive(node, false)
		t.cycleStates[id] = 0
	}

	t.rebuildFlatList()
	t.saveState()
	t.ensureCursorVisible()
}

// detectNodeCycleState determines the current visibility state of a node.
// Returns 0 (folded), 1 (children visible), or 2 (subtree visible).
func (t *TreeModel) detectNodeCycleState(node *IssueTreeNode) int {
	if !node.Expanded {
		return 0 // folded
	}
	// Node is expanded - check if all descendants with children are also expanded
	if t.allDescendantsExpanded(node) {
		return 2 // subtree fully visible
	}
	return 1 // children visible but subtree not fully expanded
}

// allDescendantsExpanded checks if all descendant nodes with children are expanded.
func (t *TreeModel) allDescendantsExpanded(node *IssueTreeNode) bool {
	for _, child := range node.Children {
		if len(child.Children) > 0 {
			if !child.Expanded {
				return false
			}
			if !t.allDescendantsExpanded(child) {
				return false
			}
		}
	}
	return true
}

// CycleGlobalVisibility implements Shift+TAB global visibility cycling (bd-8of).
// Cycle: all-folded -> top-level children visible -> all-expanded -> all-folded
func (t *TreeModel) CycleGlobalVisibility() {
	// Advance global state
	switch t.globalCycleState {
	case 0: // -> all folded
		for _, root := range t.roots {
			t.setExpandedRecursive(root, false)
		}
		t.globalCycleState = 1
	case 1: // -> top-level children visible (expand roots only)
		for _, root := range t.roots {
			root.Expanded = true
			for _, child := range root.Children {
				t.setExpandedRecursive(child, false)
			}
		}
		t.globalCycleState = 2
	case 2: // -> all expanded
		for _, root := range t.roots {
			t.setExpandedRecursive(root, true)
		}
		t.globalCycleState = 0
	}

	// Clear per-node cycle states since global cycling overrides them
	t.cycleStates = nil

	t.rebuildFlatList()
	t.saveState()
	t.ensureCursorVisible()
}

// ExpandToLevel expands the tree to show nodes at depths 0..level-1 (bd-9jr).
// Pressing '1' shows only roots, '2' shows roots+children, etc.
// Preserves cursor position (moves to nearest visible ancestor if needed).
func (t *TreeModel) ExpandToLevel(level int) {
	// Remember selected ID for cursor preservation
	selectedID := t.GetSelectedID()

	var setLevel func(node *IssueTreeNode)
	setLevel = func(node *IssueTreeNode) {
		if node == nil {
			return
		}
		if len(node.Children) > 0 {
			node.Expanded = node.Depth < level-1
		}
		for _, child := range node.Children {
			setLevel(child)
		}
	}

	for _, root := range t.roots {
		setLevel(root)
	}

	// Clear cycle states since level-based expand overrides them
	t.cycleStates = nil

	t.rebuildFlatList()
	t.saveState()

	// Restore cursor to same node if still visible, otherwise keep current cursor
	if selectedID != "" {
		t.SelectByID(selectedID)
	}
	t.ensureCursorVisible()
}

// ExpandOrMoveToChild handles the → / l key:
// - If node has children and is collapsed: expand it
// - If node has children and is expanded: move to first visible child
// - If node is a leaf: do nothing
func (t *TreeModel) ExpandOrMoveToChild() {
	node := t.SelectedNode()
	if node == nil || len(node.Children) == 0 {
		return // No node selected or leaf node
	}

	if !node.Expanded {
		// Expand the node
		node.Expanded = true
		t.rebuildFlatList()
		t.saveState() // Persist expand/collapse state (bv-19vz)
		t.ensureCursorVisible()
	} else {
		for i, n := range t.flatList {
			if n.Parent == node {
				t.cursor = i
				t.ensureCursorVisible()
				return
			}
		}
	}
}

// CollapseOrJumpToParent handles the ← / h key:
// - If node has children and is expanded: collapse it
// - If node is collapsed or is a leaf: jump to parent
func (t *TreeModel) CollapseOrJumpToParent() {
	node := t.SelectedNode()
	if node == nil {
		return
	}

	if len(node.Children) > 0 && node.Expanded {
		// Collapse the node
		node.Expanded = false
		t.rebuildFlatList()
		t.saveState() // Persist expand/collapse state (bv-19vz)
		t.ensureCursorVisible()
	} else {
		// Jump to parent (already calls ensureCursorVisible)
		t.JumpToParent()
	}
}

// PageDown moves cursor down by half a viewport.
func (t *TreeModel) PageDown() {
	pageSize := t.height / 2
	if pageSize < 1 {
		pageSize = 5
	}
	t.cursor += pageSize
	if t.cursor >= len(t.flatList) {
		t.cursor = len(t.flatList) - 1
	}
	if t.cursor < 0 {
		t.cursor = 0
	}
	t.ensureCursorVisible()
}

// PageUp moves cursor up by half a viewport.
func (t *TreeModel) PageUp() {
	pageSize := t.height / 2
	if pageSize < 1 {
		pageSize = 5
	}
	t.cursor -= pageSize
	if t.cursor < 0 {
		t.cursor = 0
	}
	t.ensureCursorVisible()
}

// visibleRange returns the start and end indices of nodes to render (bv-r4ng).
// The range [start, end) holds rowsFrom(start) nodes, which leaves room for the
// header row (bd-s2k), the position indicator, and the sticky ancestor and
// XRay lines drawn above the nodes, so every index in it is actually drawn.
func (t *TreeModel) visibleRange() (start, end int) {
	n := len(t.flatList)
	if n == 0 {
		return 0, 0
	}

	start = min(max(t.viewportOffset, 0), n-1)

	// A window running past the last node moves back to the earliest start
	// whose window still reaches it, keeping the viewport full.
	if start+t.rowsFrom(start) > n {
		for s := max(0, n-t.effectiveVisibleCount()); s < start; s++ {
			if s+t.rowsFrom(s) >= n {
				start = s
				break
			}
		}
	}

	return start, min(n, start+t.rowsFrom(start))
}

// rowsFrom returns how many nodes fit when the viewport starts at start. The
// sticky ancestor lines and the XRay heading share the same height as the
// nodes, and which ancestors are sticky depends on the first drawn node.
func (t *TreeModel) rowsFrom(start int) int {
	rows := t.effectiveVisibleCount() - len(t.stickyAncestors(start))
	if t.xrayRoot != nil && t.xrayRoot.Issue != nil {
		rows--
	}
	if !t.wrapTitles {
		return max(rows, 1)
	}
	// Wrapped nodes take several lines, so count nodes until their lines
	// fill the budget. The first node always counts, even when it alone
	// is taller than the pane.
	nodes := 0
	for i := start; i < len(t.flatList) && rows > 0; i++ {
		h := t.nodeLineCount(i)
		if nodes > 0 && h > rows {
			break
		}
		rows -= h
		nodes++
	}
	return max(nodes, 1)
}

// nodeLineCount returns how many screen lines the node at index i renders to.
func (t *TreeModel) nodeLineCount(i int) int {
	if !t.wrapTitles || i < 0 || i >= len(t.flatList) {
		return 1
	}
	node := t.flatList[i]
	if node == nil || node.Issue == nil {
		return 1
	}
	return strings.Count(t.renderNodeWithLayout(node, false, t.resolveColumnLayout()), "\n") + 1
}

// WrapTitles reports whether long titles wrap onto extra lines.
func (t TreeModel) WrapTitles() bool { return t.wrapTitles }

// ToggleWrapTitles switches between wrapped and truncated titles and keeps
// the cursor on screen under the new row heights.
func (t *TreeModel) ToggleWrapTitles() {
	t.wrapTitles = !t.wrapTitles
	t.ensureCursorVisible()
}

// SelectByID moves cursor to the node with the given issue ID.
// Returns true if found, false otherwise.
// Useful for preserving cursor position after rebuild.
func (t *TreeModel) SelectByID(id string) bool {
	for i, node := range t.flatList {
		if node != nil && node.Issue != nil && node.Issue.ID == id {
			t.cursor = i
			return true
		}
	}
	return false
}

// GetSelectedID returns the ID of the currently selected issue, or empty string.
func (t *TreeModel) GetSelectedID() string {
	if issue := t.SelectedIssue(); issue != nil {
		return issue.ID
	}
	return ""
}

// setExpandedRecursive sets the expanded state for a node and all descendants.
func (t *TreeModel) setExpandedRecursive(node *IssueTreeNode, expanded bool) {
	if node == nil {
		return
	}
	node.Expanded = expanded
	for _, child := range node.Children {
		t.setExpandedRecursive(child, expanded)
	}
}

// rebuildFlatList rebuilds the flattened list of visible nodes.
// When flat mode is active, shows all issues without hierarchy (bd-39v).
// When a filter is active, dispatches to rebuildFilteredFlatList (bd-e3w).
// When XRay mode is active (bd-0rc), only shows the xrayRoot subtree.
func (t *TreeModel) rebuildFlatList() {
	t.invalidateColumnLayout()
	if t.IsListView() {
		t.rebuildFlatModeList()
		return
	}
	if t.filterMatches != nil && (!t.filterQuery().Empty() || t.labelFilter != "" || t.assigneeFilter != "" || (t.currentFilter != "" && t.currentFilter != "all")) {
		t.rebuildFilteredFlatList()
		// Occur narrows the filtered set further; it must not be dropped just
		// because a label/assignee/status filter is also active (bd-oe1y).
		if t.occurMode && t.occurPattern != "" {
			t.rebuildOccurFlatList()
		}
		return
	}
	// Occur mode: filter to matching issues (bd-sjs.2)
	if t.occurMode && t.occurPattern != "" {
		t.flatList = t.flatList[:0]
		if t.xrayRoot != nil {
			t.appendVisible(t.xrayRoot)
		} else {
			for _, root := range t.roots {
				t.appendVisible(root)
			}
		}
		t.rebuildOccurFlatList()
		return
	}
	t.flatList = t.flatList[:0]
	if t.xrayRoot != nil {
		// XRay mode: only show the subtree rooted at xrayRoot (bd-0rc)
		t.appendVisible(t.xrayRoot)
	} else {
		for _, root := range t.roots {
			t.appendVisible(root)
		}
	}
	// Ensure cursor stays in bounds
	if t.cursor >= len(t.flatList) {
		t.cursor = len(t.flatList) - 1
	}
	if t.cursor < 0 {
		t.cursor = 0
	}
}

// rebuildFlatModeList builds the flat list showing all issues without hierarchy (bd-39v).
// It shows only filter matches: a flat row has no parent to give context to,
// so the ancestor and descendant rows the tree adds around a match are left
// out (bd-9faq).
func (t *TreeModel) rebuildFlatModeList() {
	nodes := t.buildFlatNodes()

	if t.filterMatches != nil {
		filtered := nodes[:0]
		for _, node := range nodes {
			if node.Issue != nil && t.filterMatches[node.Issue.ID] {
				filtered = append(filtered, node)
			}
		}
		nodes = filtered
	}

	t.flatList = nodes
	if t.occurMode && t.occurPattern != "" {
		t.rebuildOccurFlatList()
	}

	// Ensure cursor stays in bounds
	if t.cursor >= len(t.flatList) {
		t.cursor = len(t.flatList) - 1
	}
	if t.cursor < 0 {
		t.cursor = 0
	}
}

// hidesIssue reports whether the tree leaves an issue out of its rows and its
// find hits. A release is a milestone issue, which is a plan rather than work,
// so the tree lists milestones only when the query names their type
// (ADR 0026). The query is parsed only for milestones, which are few. Callers
// may skip a hidden node's subtree, because treeParentIDs gives a milestone
// node no children.
func (t *TreeModel) hidesIssue(issue *model.Issue) bool {
	if issue == nil || issue.IssueType != model.TypeMilestone {
		return false
	}
	query := t.issueQuery
	if !t.sharedQuery {
		query = ParseIssueQuery(t.searchQuery)
	}
	return !query.AsksForType(model.TypeMilestone)
}

// appendVisible adds a node and its visible descendants to flatList.
func (t *TreeModel) appendVisible(node *IssueTreeNode) {
	if node == nil || t.hidesIssue(node.Issue) {
		return
	}
	t.flatList = append(t.flatList, node)
	if node.Expanded {
		for _, child := range node.Children {
			t.appendVisible(child)
		}
	}
}

// rebuildFilteredFlatList builds the flat list showing only matching nodes and
// their context ancestors (bd-e3w).
func (t *TreeModel) rebuildFilteredFlatList() {
	t.flatList = t.flatList[:0]
	for _, root := range t.roots {
		t.appendFilteredVisible(root)
	}
	if t.cursor >= len(t.flatList) {
		t.cursor = len(t.flatList) - 1
	}
	if t.cursor < 0 {
		t.cursor = 0
	}
}

// appendFilteredVisible adds a node to the flat list only if it matches the
// filter or is branch context: an ancestor of a match, or a descendant of a
// query hit (bd-e3w, bd-xkxb).
func (t *TreeModel) appendFilteredVisible(node *IssueTreeNode) {
	if node == nil || node.Issue == nil || t.hidesIssue(node.Issue) {
		return
	}
	id := node.Issue.ID
	isMatch := t.filterMatches[id]
	isContext := t.contextAncestors[id] || t.contextDescendants[id]

	if !isMatch && !isContext {
		return
	}

	t.flatList = append(t.flatList, node)

	// Respect node.Expanded state so TAB collapse works (bd-thpt).
	// Context ancestors are expanded when the filter is first applied
	// (in ApplyFilter), but the user can collapse them via TAB.
	if node.Expanded {
		for _, child := range node.Children {
			t.appendFilteredVisible(child)
		}
	}
}

// IsBuilt returns whether the tree has been built.
func (t *TreeModel) IsBuilt() bool {
	return t.built
}

// NodeCount returns the total number of visible nodes.
func (t *TreeModel) NodeCount() int {
	return len(t.flatList)
}

// RootCount returns the number of root nodes.
func (t *TreeModel) RootCount() int {
	return len(t.roots)
}

// effectiveVisibleCount returns the number of node lines that can be displayed,
// accounting for the header row and position indicator. This keeps
// ensureCursorVisible and visibleRange in sync (bd-s2k).
func (t *TreeModel) effectiveVisibleCount() int {
	visibleCount := t.height - 1 // subtract 1 for header row
	if visibleCount <= 0 {
		visibleCount = 19 // Default: 20 minus 1 for header
	}
	if (t.searchMode || t.searchQuery != "") && !t.sharedQuery {
		visibleCount--
	}
	// Reserve 1 more line for the position indicator when scrolling is needed
	if len(t.flatList) > visibleCount {
		visibleCount--
	}
	if visibleCount < 1 {
		visibleCount = 1
	}
	return visibleCount
}

// ensureCursorVisible adjusts viewportOffset so the cursor is visible (bv-lnc4).
// This method should be called after any cursor movement to maintain
// cursor-follows-viewport behavior. It implements cursor-at-edge scrolling:
// the viewport scrolls just enough to keep the cursor visible.
func (t *TreeModel) ensureCursorVisible() {
	if len(t.flatList) == 0 {
		return
	}

	offset := max(t.viewportOffset, 0)

	// Cursor above viewport - scroll up to show cursor at top
	if t.cursor < offset {
		offset = t.cursor
	}

	// Cursor below viewport - scroll down to show cursor at bottom. Scrolling
	// can bring a deeper node to the top whose sticky ancestors take rows back,
	// so step until the cursor fits the window its offset produces. Every step
	// raises offset, and a window starting at the cursor always holds it.
	for rows := t.rowsFrom(offset); t.cursor >= offset+rows; rows = t.rowsFrom(offset) {
		offset = t.cursor - rows + 1
	}

	t.viewportOffset = offset
	t.viewportOffset, _ = t.visibleRange()
}

// revealCursorWithContext positions the selected row near the upper third of
// the viewport so jumps retain useful context both before and after the match.
func (t *TreeModel) revealCursorWithContext() {
	if len(t.flatList) == 0 {
		return
	}

	t.viewportOffset = max(t.cursor-t.effectiveVisibleCount()/3, 0)
	t.ensureCursorVisible()
}

// GetViewportOffset returns the current viewport offset (for testing/debugging).
func (t *TreeModel) GetViewportOffset() int {
	return t.viewportOffset
}

// ── Flat mode methods (bd-39v) ──

// IsFlatMode returns whether flat mode is active.
func (t *TreeModel) IsFlatMode() bool {
	return t.flatMode
}

// IsListView reports whether rows are drawn as a flat list: the user chose it
// with t, or the query names an issue type (ADR 0027).
func (t *TreeModel) IsListView() bool {
	return t.flatMode || t.filterQuery().HasTypePredicate()
}

// ToggleFlatMode toggles between flat-list and tree-hierarchy view.
// In flat mode, all issues are shown at depth 0 without parent-child nesting,
// preserving the current sort and filter settings. The cursor stays on the
// issue it was on, and the choice is saved for the project.
func (t *TreeModel) ToggleFlatMode() {
	selectedID := t.GetSelectedID()
	t.flatMode = !t.flatMode
	t.rebuildFlatList()
	if selectedID != "" {
		t.SelectByID(selectedID)
	}
	t.ensureCursorVisible()
	t.saveState()
}

// buildFlatNodes returns all issues from the tree as flat (depth-0) nodes,
// sorted using the current sort mode. This is used when flat mode is active.
func (t *TreeModel) buildFlatNodes() []*IssueTreeNode {
	var nodes []*IssueTreeNode
	// Collect all nodes from the issue map
	for _, node := range t.issueMap {
		if node == nil || node.Issue == nil || t.hidesIssue(node.Issue) {
			continue
		}
		// Create a shallow copy with Depth=0 for flat display
		flatNode := &IssueTreeNode{
			Issue:    node.Issue,
			Children: nil, // No children in flat mode
			Expanded: false,
			Depth:    0,
			Parent:   nil, // No parent in flat mode
		}
		nodes = append(nodes, flatNode)
	}

	// Sort using current sort field/direction
	t.sortNodesByFieldDirection(nodes)
	return nodes
}

// ── Search methods (bd-uus) ──

// EnterSearchMode activates the search input bar.
func (t *TreeModel) EnterSearchMode() {
	t.sharedQuery = false
	t.searchMode = true
	t.searchQuery = ""
	t.searchMatches = nil
	t.searchMatchIDs = nil
	t.searchMatchIndex = 0
}

// ExitSearchMode deactivates the search input bar but keeps matches highlighted.
func (t *TreeModel) ExitSearchMode() {
	t.searchMode = false
}

// ClearSearch deactivates search mode and removes all match state.
func (t *TreeModel) ClearSearch() {
	t.searchMode = false
	t.searchQuery = ""
	t.searchMatches = nil
	t.searchMatchIDs = nil
	t.searchMatchIndex = 0
}

// IsSearchMode returns whether the search input bar is active.
func (t *TreeModel) IsSearchMode() bool { return t.searchMode }

// SearchQuery returns the current search query string.
func (t *TreeModel) SearchQuery() string { return t.searchQuery }

// SearchMatchCount returns the number of nodes matching the current search.
func (t *TreeModel) SearchMatchCount() int { return len(t.searchMatches) }

// SearchMatchIndex returns the 0-based index of the currently focused match.
func (t *TreeModel) SearchMatchIndex() int { return t.searchMatchIndex }

// SearchAddChar appends a character to the search query and re-executes the search.
func (t *TreeModel) SearchAddChar(ch rune) {
	t.searchQuery += string(ch)
	t.executeSearch()
}

// SearchBackspace removes the last character from the search query.
// If the query becomes empty, matches are cleared.
func (t *TreeModel) SearchBackspace() {
	if len(t.searchQuery) > 0 {
		runes := []rune(t.searchQuery)
		t.searchQuery = string(runes[:len(runes)-1])
	}
	if t.searchQuery == "" {
		t.searchMatches = nil
		t.searchMatchIDs = nil
		t.searchMatchIndex = 0
		return
	}
	t.executeSearch()
}

// isAdvancedQuery returns true if the query string contains advanced filter syntax (bd-08h).
func isAdvancedQuery(q string) bool {
	return strings.Contains(q, ":") || strings.HasPrefix(q, "!")
}

// isSearchable reports whether a node may be reported as a search match under
// the currently active status/label/assignee filter. Search composes with (ANDs)
// the filter so filtering is never silently dropped, and so every reported match
// is reachable with n/N (bd-oe1y).
func (t *TreeModel) isSearchable(node *IssueTreeNode) bool {
	if node == nil || node.Issue == nil {
		return false
	}
	if t.filterMatches == nil {
		return true // no filter active: everything is in scope
	}
	return t.filterMatches[node.Issue.ID]
}

// executeSearch recomputes the match list and navigates to the first match,
// auto-expanding its ancestors.
func (t *TreeModel) executeSearch() {
	t.refreshSearchMatches()

	// Auto-expand and navigate to first match
	if len(t.searchMatches) > 0 {
		t.expandPathToNode(t.searchMatches[0])
		t.rebuildFlatList()
		t.SelectByID(t.searchMatches[0].Issue.ID)
		t.revealCursorWithContext()
	}
}

// refreshSearchMatches walks ALL nodes in scope (including collapsed ones) and
// rebuilds the match list without moving the cursor. Scope is the XRay subtree
// when drilled down, and is always restricted to the active filter (bd-oe1y).
// If the query contains advanced filter syntax (field:value, !negation), uses
// structured predicate matching instead of plain text (bd-08h).
func (t *TreeModel) refreshSearchMatches() {
	t.searchMatches = nil
	t.searchMatchIDs = make(map[string]bool)
	t.searchMatchIndex = 0

	if t.searchQuery == "" {
		return
	}

	query := ParseIssueQuery(t.searchQuery)

	// Walk ALL nodes (including collapsed ones)
	var walk func(node *IssueTreeNode)
	walk = func(node *IssueTreeNode) {
		if node == nil || node.Issue == nil || t.hidesIssue(node.Issue) {
			return
		}

		if query.Matches(*node.Issue) && t.isSearchable(node) {
			t.searchMatches = append(t.searchMatches, node)
			t.searchMatchIDs[node.Issue.ID] = true
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	if t.xrayRoot != nil {
		// XRay mode: search is scoped to the drilled-down subtree (bd-0rc)
		walk(t.xrayRoot)
	} else {
		for _, root := range t.roots {
			walk(root)
		}
	}
}

// NextSearchMatch cycles forward through search matches (n key).
func (t *TreeModel) NextSearchMatch() {
	if len(t.searchMatches) == 0 {
		return
	}
	t.searchMatchIndex = (t.searchMatchIndex + 1) % len(t.searchMatches)
	match := t.searchMatches[t.searchMatchIndex]
	t.expandPathToNode(match)
	t.rebuildFlatList()
	t.SelectByID(match.Issue.ID)
	t.revealCursorWithContext()
}

// PrevSearchMatch cycles backward through search matches (N key).
func (t *TreeModel) PrevSearchMatch() {
	if len(t.searchMatches) == 0 {
		return
	}
	t.searchMatchIndex--
	if t.searchMatchIndex < 0 {
		t.searchMatchIndex = len(t.searchMatches) - 1
	}
	match := t.searchMatches[t.searchMatchIndex]
	t.expandPathToNode(match)
	t.rebuildFlatList()
	t.SelectByID(match.Issue.ID)
	t.revealCursorWithContext()
}

// expandPathToNode expands all ancestors so the node becomes visible.
// ExpandPathTo expands every ancestor of id and returns its top-level
// ancestor, or false when the tree holds no such issue.
func (t *TreeModel) ExpandPathTo(id string) (string, bool) {
	node, ok := t.issueMap[id]
	if !ok || node == nil {
		return "", false
	}
	t.expandPathToNode(node)
	t.rebuildFlatList()
	root := node
	for root.Parent != nil {
		root = root.Parent
	}
	if root.Issue == nil {
		return "", false
	}
	return root.Issue.ID, true
}

func (t *TreeModel) expandPathToNode(node *IssueTreeNode) {
	ancestor := node.Parent
	for ancestor != nil {
		ancestor.Expanded = true
		ancestor = ancestor.Parent
	}
}

// ── Bookmark methods (bd-k4n) ──

// ToggleBookmark toggles the bookmark state of the currently selected node.
// Bookmarks are persisted to tree-state.json.
func (t *TreeModel) ToggleBookmark() {
	issue := t.SelectedIssue()
	if issue == nil {
		return
	}
	if t.bookmarks == nil {
		t.bookmarks = make(map[string]bool)
	}
	if t.bookmarks[issue.ID] {
		delete(t.bookmarks, issue.ID)
	} else {
		t.bookmarks[issue.ID] = true
	}
	t.invalidateColumnLayout()
	t.saveState()
}

// CycleBookmark jumps the cursor to the next bookmarked node in flatList order.
// Wraps around to the first bookmark when reaching the end.
func (t *TreeModel) CycleBookmark() {
	if len(t.bookmarks) == 0 || len(t.flatList) == 0 {
		return
	}

	// Find bookmarked nodes in flatList order, starting after current cursor
	startIdx := t.cursor + 1
	n := len(t.flatList)

	for i := 0; i < n; i++ {
		idx := (startIdx + i) % n
		node := t.flatList[idx]
		if node != nil && node.Issue != nil && t.bookmarks[node.Issue.ID] {
			t.cursor = idx
			t.ensureCursorVisible()
			return
		}
	}
}

// TreeBookmarkedIDs returns the list of bookmarked issue IDs in a stable order.
func (t *TreeModel) TreeBookmarkedIDs() []string {
	if len(t.bookmarks) == 0 {
		return nil
	}
	// Return IDs in flatList order for stability
	var ids []string
	for _, node := range t.flatList {
		if node != nil && node.Issue != nil && t.bookmarks[node.Issue.ID] {
			ids = append(ids, node.Issue.ID)
		}
	}
	// Also include bookmarks for nodes not currently visible (collapsed parents)
	seen := make(map[string]bool)
	for _, id := range ids {
		seen[id] = true
	}
	for id := range t.bookmarks {
		if !seen[id] {
			ids = append(ids, id)
		}
	}
	return ids
}

// IsBookmarked returns true if the given issue ID is bookmarked.
func (t *TreeModel) IsBookmarked(id string) bool {
	return t.bookmarks[id]
}

// ── Follow mode methods (bd-c0c) ──

// ToggleFollowMode toggles follow mode on/off.
// When follow mode is active, external changes auto-reveal the changed node.
func (t *TreeModel) ToggleFollowMode() {
	t.followMode = !t.followMode
}

// GetFollowMode returns whether follow mode is active.
func (t *TreeModel) GetFollowMode() bool {
	return t.followMode
}

// DetectAndFollowChanges compares the current issues against the last known set.
// If follow mode is active and changes are detected, expands and scrolls to the
// first changed/new node. Returns the ID of the followed node, or "" if none.
func (t *TreeModel) DetectAndFollowChanges(currentIssueIDs []string) string {
	if !t.followMode || len(t.lastIssueIDs) == 0 {
		t.lastIssueIDs = currentIssueIDs
		return ""
	}

	// Build set of old IDs for diff
	oldSet := make(map[string]bool, len(t.lastIssueIDs))
	for _, id := range t.lastIssueIDs {
		oldSet[id] = true
	}

	// Find new IDs
	var changedID string
	for _, id := range currentIssueIDs {
		if !oldSet[id] {
			changedID = id
			break
		}
	}

	t.lastIssueIDs = currentIssueIDs

	if changedID == "" {
		return ""
	}

	// Auto-expand and scroll to the changed node
	if node, ok := t.issueMap[changedID]; ok {
		t.expandPathToNode(node)
		t.rebuildFlatList()
		t.SelectByID(changedID)
		t.ensureCursorVisible()
		return changedID
	}

	return ""
}

// renderSearchBar renders the search input bar shown at the bottom of the tree view.
func (t *TreeModel) renderSearchBar() string {
	r := t.theme.Renderer
	searchStyle := r.NewStyle().
		Foreground(t.theme.Primary).
		Bold(true)

	matchInfo := ""
	if len(t.searchMatches) > 0 {
		matchInfo = fmt.Sprintf(" [%d/%d]", t.searchMatchIndex+1, len(t.searchMatches))
	} else if t.searchQuery != "" {
		matchInfo = " [no matches]"
	}

	return searchStyle.Render(fmt.Sprintf("/%s%s", t.searchQuery, matchInfo))
}

// ── Sticky scroll methods (bd-2z9) ──

// StickyScrollLines returns header lines to pin at the top of the viewport when
// the parent (or grandparent) of the first visible node has scrolled off-screen.
// This provides VS Code-style "sticky scroll" context so the user knows where
// they are in the hierarchy. Returns at most 2 lines. Returns nil in flat mode
// or when no ancestors are off-screen.
func (t *TreeModel) StickyScrollLines() []string {
	start, _ := t.visibleRange()
	var lines []string
	for _, node := range t.stickyAncestors(start) {
		lines = append(lines, t.renderStickyLine(node))
	}
	return lines
}

// stickyAncestors returns the ancestors of the node at start that get a sticky
// line, outermost first. An ancestor always precedes its descendants in
// flatList, so every ancestor of the first drawn node is off-screen.
func (t *TreeModel) stickyAncestors(start int) []*IssueTreeNode {
	if t.IsListView() || start < 0 || start >= len(t.flatList) {
		return nil
	}
	firstVisible := t.flatList[start]
	if firstVisible == nil || firstVisible.Issue == nil {
		return nil
	}

	var ancestors []*IssueTreeNode
	for ancestor := firstVisible.Parent; ancestor != nil; ancestor = ancestor.Parent {
		ancestors = append([]*IssueTreeNode{ancestor}, ancestors...)
	}

	// Only the parent and grandparent, so sticky lines never crowd out nodes
	if len(ancestors) > 2 {
		ancestors = ancestors[len(ancestors)-2:]
	}

	var sticky []*IssueTreeNode
	for _, ancestor := range ancestors {
		if ancestor.Issue != nil {
			sticky = append(sticky, ancestor)
		}
	}
	return sticky
}

// renderStickyLine renders a single sticky scroll header line in muted style.
func (t *TreeModel) renderStickyLine(node *IssueTreeNode) string {
	if node == nil || node.Issue == nil {
		return ""
	}
	issue := sanitizeIssueForTerminal(*node.Issue)
	r := t.theme.Renderer
	mutedStyle := r.NewStyle().Foreground(t.theme.Muted).Faint(true)

	indicator := t.getExpandIndicator(node)
	icon, _ := t.theme.GetTypeIcon(string(issue.IssueType))

	line := fmt.Sprintf("%s %s %s  %s", indicator, icon, issue.ID, issue.Title)
	return mutedStyle.Render(line)
}

// ── Breadcrumb methods (bd-zq0) ──

// Breadcrumb returns the breadcrumb trail from root to the currently selected node.
// Format: "Epic: Title > Feature: Title > Task: Title"
// Returns empty string if no node is selected or the node is a root.
func (t *TreeModel) Breadcrumb() string {
	node := t.SelectedNode()
	if node == nil || node.Issue == nil {
		return ""
	}

	// Collect path from root to current node
	var path []*IssueTreeNode
	current := node
	for current != nil {
		path = append([]*IssueTreeNode{current}, path...)
		current = current.Parent
	}

	if len(path) <= 1 {
		return "" // Root node or single node - no breadcrumb needed
	}

	var parts []string
	for _, n := range path {
		if n.Issue == nil {
			continue
		}
		typeName := sanitizeTerminalLine(string(n.Issue.IssueType))
		if typeName == "" {
			typeName = "Issue"
		}
		// Capitalize type name
		if len(typeName) > 0 {
			typeName = strings.ToUpper(typeName[:1]) + typeName[1:]
		}
		parts = append(parts, fmt.Sprintf("%s: %s", typeName, sanitizeTerminalLine(n.Issue.Title)))
	}

	result := strings.Join(parts, " > ")

	// Truncate if too long (use width if available, default 80)
	maxLen := t.width
	if maxLen <= 0 {
		maxLen = 80
	}
	if len([]rune(result)) > maxLen {
		runes := []rune(result)
		result = "..." + string(runes[len(runes)-(maxLen-3):])
	}

	return result
}

// ── Advanced filter support (bd-08h) ──

// FilterPredicate represents a single parsed filter condition.
type FilterPredicate struct {
	Field   string // "" for plain text, "status", "priority", "type" for field filters
	Value   string // The value to match
	Negated bool   // True if prefixed with !
}

// ParseFilterPredicates parses a filter string into structured predicates.
// Supports: "field:value", "!field:value", "!value", "plain text".
// Field-specific tokens are split by space; remaining non-field text is
// combined as a single plain-text fuzzy predicate.
func ParseFilterPredicates(s string) []FilterPredicate {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}

	tokens := strings.Fields(s)
	var preds []FilterPredicate
	var plainParts []string

	for _, tok := range tokens {
		negated := false
		t := tok

		if strings.HasPrefix(t, "!") {
			negated = true
			t = t[1:]
		}

		if idx := strings.Index(t, ":"); idx > 0 {
			// field:value pattern
			field := strings.ToLower(t[:idx])
			value := strings.ToLower(t[idx+1:])
			preds = append(preds, FilterPredicate{
				Field:   field,
				Value:   value,
				Negated: negated,
			})
		} else if negated {
			// !value (negated text match on status shorthand)
			preds = append(preds, FilterPredicate{
				Field:   "status",
				Value:   strings.ToLower(t),
				Negated: true,
			})
		} else {
			// Plain text token - collect for fuzzy
			plainParts = append(plainParts, tok)
		}
	}

	if len(plainParts) > 0 {
		preds = append(preds, FilterPredicate{
			Value: strings.ToLower(strings.Join(plainParts, " ")),
		})
	}

	return preds
}

// ApplyAdvancedFilter parses the filter string and applies structured predicates (bd-08h).
// Supports: "status:open", "priority:1", "type:epic", "!status:closed", plain text fuzzy.
// Empty string clears the filter.
func (t *TreeModel) ApplyAdvancedFilter(filter string) {
	filter = strings.TrimSpace(filter)
	if filter == "" {
		t.currentFilter = "all"
		t.filterMatches = nil
		t.contextAncestors = nil
		t.contextDescendants = nil
		t.advancedPredicates = nil
		t.rebuildFlatList()
		return
	}

	preds := ParseFilterPredicates(filter)
	if len(preds) == 0 {
		t.ApplyFilter("all")
		return
	}

	t.currentFilter = "advanced"
	t.advancedPredicates = preds
	t.filterMatches = make(map[string]bool)
	t.contextAncestors = make(map[string]bool)
	t.contextDescendants = nil

	for id, node := range t.issueMap {
		if t.nodeMatchesAdvancedFilter(node, preds) {
			t.filterMatches[id] = true
			// Mark all ancestors as context
			ancestor := node.Parent
			for ancestor != nil {
				if ancestor.Issue != nil {
					t.contextAncestors[ancestor.Issue.ID] = true
				}
				ancestor = ancestor.Parent
			}
		}
	}

	// Expand context ancestors so matching descendants are visible (bd-thpt).
	for id := range t.contextAncestors {
		if node, ok := t.issueMap[id]; ok {
			node.Expanded = true
		}
	}

	t.rebuildFlatList()
}

// nodeMatchesAdvancedFilter checks if a node matches all given predicates (AND logic).
func (t *TreeModel) nodeMatchesAdvancedFilter(node *IssueTreeNode, preds []FilterPredicate) bool {
	if node == nil || node.Issue == nil {
		return false
	}
	issue := node.Issue

	for _, pred := range preds {
		match := false

		switch pred.Field {
		case "status":
			match = strings.ToLower(string(issue.Status)) == pred.Value
		case "priority":
			match = fmt.Sprintf("%d", issue.Priority) == pred.Value
		case "type":
			match = strings.ToLower(string(issue.IssueType)) == pred.Value
		case "": // plain text fuzzy search on title and ID
			match = strings.Contains(strings.ToLower(issue.Title), pred.Value) ||
				strings.Contains(strings.ToLower(issue.ID), pred.Value)
		default:
			// Unknown field - skip (treat as non-match)
			match = false
		}

		if pred.Negated {
			match = !match
		}

		if !match {
			return false // AND logic: all predicates must match
		}
	}
	return true
}

// ── Mark/multi-select methods (bd-cz0) ──

// ToggleMark marks or unmarks the currently selected node.
func (t *TreeModel) ToggleMark() {
	node := t.SelectedNode()
	if node == nil || node.Issue == nil {
		return
	}
	if t.markedIDs == nil {
		t.markedIDs = make(map[string]bool)
	}
	id := node.Issue.ID
	if t.markedIDs[id] {
		delete(t.markedIDs, id)
	} else {
		t.markedIDs[id] = true
	}
	t.invalidateColumnLayout()
}

// MarkSelected marks the currently selected node, leaving a marked one marked.
func (t *TreeModel) MarkSelected() {
	node := t.SelectedNode()
	if node == nil || node.Issue == nil {
		return
	}
	if t.markedIDs == nil {
		t.markedIDs = make(map[string]bool)
	}
	t.markedIDs[node.Issue.ID] = true
	t.invalidateColumnLayout()
}

// UnmarkAll clears all marks.
func (t *TreeModel) UnmarkAll() {
	t.markedIDs = nil
	t.invalidateColumnLayout()
}

// IsMarked returns true if the given issue ID is marked.
func (t *TreeModel) IsMarked(id string) bool {
	return t.markedIDs != nil && t.markedIDs[id]
}

// TreeMarkedIDs returns a sorted slice of marked issue IDs.
func (t *TreeModel) TreeMarkedIDs() []string {
	if len(t.markedIDs) == 0 {
		return nil
	}
	ids := make([]string, 0, len(t.markedIDs))
	for id := range t.markedIDs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// MarkedCount returns how many issues are marked.
func (t *TreeModel) MarkedCount() int {
	return len(t.markedIDs)
}

// Unmark removes the given issue IDs from the mark set. IDs that are not
// marked are ignored.
func (t *TreeModel) Unmark(ids ...string) {
	for _, id := range ids {
		delete(t.markedIDs, id)
	}
}

// SpanMark marks every visible row between the cursor and the nearest marked
// row, looking upward first and then downward, as k9s does for ctrl+space.
// With no marked row in view it marks the cursor row, which then anchors the
// next range.
func (t *TreeModel) SpanMark() {
	if t.cursor < 0 || t.cursor >= len(t.flatList) {
		return
	}
	anchor := -1
	for i := t.cursor - 1; i >= 0; i-- {
		if t.rowMarked(i) {
			anchor = i
			break
		}
	}
	if anchor == -1 {
		for i := t.cursor + 1; i < len(t.flatList); i++ {
			if t.rowMarked(i) {
				anchor = i
				break
			}
		}
	}
	if anchor == -1 {
		anchor = t.cursor
	}
	lo, hi := anchor, t.cursor
	if lo > hi {
		lo, hi = hi, lo
	}
	if t.markedIDs == nil {
		t.markedIDs = make(map[string]bool)
	}
	for i := lo; i <= hi; i++ {
		if node := t.flatList[i]; node != nil && node.Issue != nil {
			t.markedIDs[node.Issue.ID] = true
		}
	}
}

// rowMarked reports whether the visible row at index i holds a marked issue.
func (t *TreeModel) rowMarked(i int) bool {
	node := t.flatList[i]
	return node != nil && node.Issue != nil && t.IsMarked(node.Issue.ID)
}

// ── XRay drill-down methods (bd-0rc) ──

// ToggleXRay enters or exits XRay mode. When entering, it narrows the view to
// the selected node's subtree. When exiting, it restores the full tree.
func (t *TreeModel) ToggleXRay() {
	if t.xrayRoot != nil {
		// Exit XRay mode
		t.xrayRoot = nil
		t.rebuildFlatList()
		t.ensureCursorVisible()
		return
	}

	node := t.SelectedNode()
	if node == nil || len(node.Children) == 0 {
		return // Only enter XRay on parent nodes
	}

	t.xrayRoot = node
	t.rebuildFlatList()
	t.cursor = 0
	t.viewportOffset = 0
}

// ExitXRay exits XRay mode if active.
func (t *TreeModel) ExitXRay() {
	if t.xrayRoot != nil {
		t.xrayRoot = nil
		t.rebuildFlatList()
		t.ensureCursorVisible()
	}
}

// IsXRayMode returns true if XRay (subtree drill-down) mode is active.
func (t *TreeModel) IsXRayMode() bool {
	return t.xrayRoot != nil
}

// XRayTitle returns the title of the XRay root node, or empty string.
func (t *TreeModel) XRayTitle() string {
	if t.xrayRoot != nil && t.xrayRoot.Issue != nil {
		return t.xrayRoot.Issue.Title
	}
	return ""
}
