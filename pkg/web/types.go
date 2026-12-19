package web

// MemoryGraphResponse is the Memory graph of the open project. The graph is
// read on the first request for it (ADR 0051), so a response may report the
// read in progress instead.
type MemoryGraphResponse struct {
	Version   uint64 `json:"version"`
	Available bool   `json:"available"`
	// Reason says in one line why Available is false.
	Reason string `json:"reason,omitempty"`
	// Loading is true while the first read runs. Done of Total counts the
	// Issue components the latest read traversed, and Total is 0 while it
	// reads the inventory.
	Loading bool              `json:"loading"`
	Done    int               `json:"done"`
	Total   int               `json:"total"`
	Nodes   []MemoryGraphNode `json:"nodes"`
	Edges   []MemoryGraphEdge `json:"edges"`
}

type MemoryGraphNode struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Type    string `json:"type"`
	Version string `json:"record_version"`
	Body    string `json:"body"`
}

type MemoryGraphEdge struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Source string `json:"source"`
	Target string `json:"target"`
	Kind   string `json:"kind"`
	Note   string `json:"note"`
}

type IssueMemoryLink struct {
	Link     MemoryGraphEdge `json:"link"`
	Memory   MemoryGraphNode `json:"memory"`
	Outgoing bool            `json:"outgoing"`
}

// These types are the JSON contract between b9s web and the browser. The
// TypeScript in web/src/api.gen.ts is generated from them (see tsgen_test.go), so a
// change here that is not regenerated fails TestGeneratedTypesAreCurrent.

// Issue is one issue as the browser shows it. A snapshot leaves out
// Description, Design, Acceptance, Notes, CloseReason, Metadata and Comments,
// which make up most of its size, and the detail view reads them from GET
// api/issue. Blocked, Ready and ClosedLike are derived on the server with the
// TUI's rules, so both UIs count alike.
type Issue struct {
	// ProjectKey identifies the checkout or database that served a detail read.
	// Snapshot rows share the key in Snapshot.Project.
	ProjectKey      string            `json:"project_key,omitempty"`
	MemoryAvailable bool              `json:"memory_available"`
	MemoryLoading   bool              `json:"memory_loading"`
	MemoryLinks     []IssueMemoryLink `json:"memory_links"`
	ID              string            `json:"id"`
	Title           string            `json:"title"`
	Description     string            `json:"description"`
	Design          string            `json:"design"`
	Acceptance      string            `json:"acceptance"`
	Notes           string            `json:"notes"`
	CloseReason     string            `json:"close_reason"`
	Metadata        string            `json:"metadata"`
	Status          string            `json:"status"`
	Priority        int               `json:"priority"`
	Type            string            `json:"type"`
	Assignee        string            `json:"assignee"`
	CreatedBy       string            `json:"created_by"`
	CreatedAt       string            `json:"created_at"`
	UpdatedAt       string            `json:"updated_at"`
	ClosedAt        string            `json:"closed_at"`
	DeferUntil      string            `json:"defer_until"`
	Due             string            `json:"due"`
	// Summary is the first sentence of an epic's description, for the board's
	// epic cell. A snapshot keeps it while it drops Description.
	Summary        string   `json:"summary"`
	Labels         []string `json:"labels"`
	Parent         string   `json:"parent"`
	BlockedBy      []string `json:"blocked_by"`
	Related        []string `json:"related"`
	DiscoveredFrom []string `json:"discovered_from"`
	// Comments is empty in a snapshot, which carries only CommentCount.
	// GET api/issue returns them with the other long text fields.
	Comments     []Comment `json:"comments"`
	CommentCount int       `json:"comment_count"`
	Project      string    `json:"project"`
	Blocked      bool      `json:"blocked"`
	Ready        bool      `json:"ready"`
	ClosedLike   bool      `json:"closed_like"`
}

// Comment is one comment on an issue.
type Comment struct {
	Author    string `json:"author"`
	Text      string `json:"text"`
	CreatedAt string `json:"created_at"`
}

// Snapshot is everything the browser needs to draw one project.
type Snapshot struct {
	Version uint64      `json:"version"`
	Project ProjectInfo `json:"project"`
	Issues  []Issue     `json:"issues"`
	// Releases are the project's milestones with their epics (ADR 0026),
	// derived on the server with the TUI's rules.
	Releases []Release `json:"releases"`
	Actor    string    `json:"actor"`
	People   []Person  `json:"people"`
	Health   Health    `json:"health"`
}

// Release is one milestone on the releases page. State is one of planned,
// overdue, ready_to_ship and released (model.ReleaseState). The epic counts
// cover the epics the release depends on, and the issue counts every issue
// below those epics, as the board's epic cell counts them.
type Release struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Status      string        `json:"status"`
	State       string        `json:"state"`
	Due         string        `json:"due"`
	ClosedAt    string        `json:"closed_at"`
	EpicsDone   int           `json:"epics_done"`
	EpicsTotal  int           `json:"epics_total"`
	IssuesDone  int           `json:"issues_done"`
	IssuesTotal int           `json:"issues_total"`
	Epics       []ReleaseEpic `json:"epics"`
}

// ReleaseEpic is one epic of a release. Done and Total count the issues
// below it. SharedWith names the other open releases that also hold it, a
// state ADR 0026 forbids but a plain bd dep add can still create.
type ReleaseEpic struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Status     string   `json:"status"`
	ClosedLike bool     `json:"closed_like"`
	Done       int      `json:"done"`
	Total      int      `json:"total"`
	SharedWith []string `json:"shared_with"`
}

// ProjectInfo describes the project on screen.
type ProjectInfo struct {
	Name string `json:"name"`
	Key  string `json:"key"`
	// ReadOnly is set for a project without a checkout and for the combined
	// all-projects view: bd needs a checkout to write through.
	ReadOnly bool `json:"read_only"`
	All      bool `json:"all"`
}

// Health is the data source report behind the header dot (TUI key D).
type Health struct {
	OK       bool   `json:"ok"`
	Kind     string `json:"kind"`
	Source   string `json:"source"`
	Watching string `json:"watching"`
	LoadedAt string `json:"loaded_at"`
	Issues   int    `json:"issues"`
	// Fallback explains why a local export is shown instead of the Dolt
	// server named in the project's metadata.
	Fallback string `json:"fallback"`
	Error    string `json:"error"`
	BdFound  bool   `json:"bd_found"`
}

// Person is one identity for assignee pickers (ADR 0014).
type Person struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Aliases []string `json:"aliases"`
}

// ProjectEntry is one row of the project sheet. Slot is its number key, 1-9,
// or 0 beyond the ninth.
type ProjectEntry struct {
	Slot       int    `json:"slot"`
	Key        string `json:"key"`
	Name       string `json:"name"`
	Location   string `json:"location"`
	Active     bool   `json:"active"`
	Reach      string `json:"reach"`
	Open       int    `json:"open"`
	InProgress int    `json:"in_progress"`
	Ready      int    `json:"ready"`
	Blocked    int    `json:"blocked"`
}

// ProjectList is the project sheet.
type ProjectList struct {
	Projects []ProjectEntry `json:"projects"`
}

// OpenProjectRequest names the project to open by its key, or "*" for the
// read-only all-projects view.
type OpenProjectRequest struct {
	Key string `json:"key"`
}

// QueryResult lists the IDs that match a query in the current snapshot.
type QueryResult struct {
	Version uint64   `json:"version"`
	IDs     []string `json:"ids"`
	Error   string   `json:"error"`
}

// WriteOp is one of the writes the browser may request. Each maps to one bd
// command through the TUI's IssueWriter.
type WriteOp string

const (
	OpStatus  WriteOp = "status"
	OpClose   WriteOp = "close"
	OpDelete  WriteOp = "delete"
	OpUpdate  WriteOp = "update"
	OpCreate  WriteOp = "create"
	OpComment WriteOp = "comment"
	OpDefer   WriteOp = "defer"
)

// WriteRequest is a write. IDs holds the marked issues, or the one under the
// cursor (ADR 0011). Key makes a retried request return the first result
// instead of running bd twice.
type WriteRequest struct {
	Op     WriteOp           `json:"op"`
	IDs    []string          `json:"ids,omitempty"`
	Status string            `json:"status,omitempty"`
	Reason string            `json:"reason,omitempty"`
	Until  string            `json:"until,omitempty"`
	Text   string            `json:"text,omitempty"`
	Fields map[string]string `json:"fields,omitempty"`
	Key    string            `json:"key,omitempty"`
	// ProjectKey binds a draft to the project from which its issue was read.
	ProjectKey string `json:"project_key,omitempty"`
}

// WriteResult reports a write. Error carries bd's own message on failure.
type WriteResult struct {
	OK      bool     `json:"ok"`
	IDs     []string `json:"ids"`
	Created string   `json:"created"`
	Error   string   `json:"error"`
	Output  string   `json:"output"`
	Version uint64   `json:"version"`
}

// Session tells a paired browser the CSRF value every write must echo, and
// the query it starts with.
type Session struct {
	CSRF  string `json:"csrf"`
	Query string `json:"query"`
	// Public is true on a server anyone may open (b9s web --public). The
	// browser then offers no project switching.
	Public bool `json:"public"`
	// Banner is a short line to show above the board, or "".
	Banner string `json:"banner"`
	// BannerLink is an http(s) URL the banner links to, or "".
	BannerLink string `json:"banner_link"`
	// Version names the running b9s build for people to read: a release tag,
	// "dev after <tag>" or "dev". The bundle is embedded in the binary, so it
	// is also the web app's version.
	Version string `json:"version"`
	// Commit is the full commit hash the build came from, or "".
	Commit string `json:"commit"`
	// CommitURL links to Commit on GitHub, or is "".
	CommitURL string `json:"commit_url"`
	// Modified is true when the build had uncommitted changes.
	Modified bool `json:"modified"`
}

// Event is one Server-Sent Event: "hello" on connect, "changed" after the
// project's data changed, "project" after another project was opened, and
// "assets" after the SPA files changed under b9s web --dev-assets.
type Event struct {
	Type    string `json:"type"`
	Version uint64 `json:"version"`
}
