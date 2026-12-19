package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"
)

// Issue represents a trackable work item
type Issue struct {
	ID                 string          `json:"id"`
	ContentHash        string          `json:"-"`
	Title              string          `json:"title"`
	Description        string          `json:"description"`
	Design             string          `json:"design,omitempty"`
	AcceptanceCriteria string          `json:"acceptance_criteria,omitempty"`
	Notes              string          `json:"notes,omitempty"`
	CloseReason        string          `json:"close_reason,omitempty"`
	Metadata           json.RawMessage `json:"metadata,omitempty"`
	Status             Status          `json:"status"`
	Priority           int             `json:"priority"`
	IssueType          IssueType       `json:"issue_type"`
	Assignee           string          `json:"assignee,omitempty"`
	// CreatedBy is the bd actor that created the issue and never changes;
	// Assignee is whoever holds it now. Owner is the creator's git email.
	CreatedBy         string        `json:"created_by,omitempty"`
	Owner             string        `json:"owner,omitempty"`
	EstimatedMinutes  *int          `json:"estimated_minutes,omitempty"`
	CreatedAt         time.Time     `json:"created_at"`
	UpdatedAt         time.Time     `json:"updated_at"`
	DueDate           *time.Time    `json:"due_date,omitempty"`
	DeferUntil        *time.Time    `json:"defer_until,omitempty"`
	ClosedAt          *time.Time    `json:"closed_at,omitempty"`
	ExternalRef       *string       `json:"external_ref,omitempty"`
	CompactionLevel   int           `json:"compaction_level,omitempty"`
	CompactedAt       *time.Time    `json:"compacted_at,omitempty"`
	CompactedAtCommit *string       `json:"compacted_at_commit,omitempty"`
	OriginalSize      int           `json:"original_size,omitempty"`
	Labels            []string      `json:"labels,omitempty"`
	Dependencies      []*Dependency `json:"dependencies,omitempty"`
	Comments          []*Comment    `json:"comments,omitempty"`
	SourceRepo        string        `json:"source_repo,omitempty"`
	// Abridged marks an issue read without its long text and comments
	// (Description, Design, AcceptanceCriteria, Notes, CloseReason, Metadata,
	// Comments). They are unknown, not empty: a reader must load them before
	// showing, copying or editing them.
	Abridged bool `json:"-"`
}

// MetadataJSON formats the original JSON without rounding numbers or interpreting
// values as Markdown. An absent or empty object has no detail section.
func (i Issue) MetadataJSON() string {
	var compact bytes.Buffer
	if err := json.Compact(&compact, i.Metadata); err != nil {
		return ""
	}
	if compact.String() == "null" || compact.String() == "{}" {
		return ""
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, compact.Bytes(), "", "  "); err != nil {
		return ""
	}
	return pretty.String()
}

// issueAlias is used by UnmarshalJSON to avoid infinite recursion.
type issueAlias Issue

// issueJSON captures both legacy and current JSONL field names.
type issueJSON struct {
	issueAlias
	// bd v0.63 Dolt export uses "type" instead of "issue_type"
	TypeAlt IssueType `json:"type"`
	// bd v0.63 uses "due_at" instead of "due_date"
	DueAt *time.Time `json:"due_at,omitempty"`
}

// UnmarshalJSON implements json.Unmarshaler so that Issue accepts both
// "issue_type" and "type" fields, and both "due_date" and "due_at".
func (i *Issue) UnmarshalJSON(data []byte) error {
	var raw issueJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*i = Issue(raw.issueAlias)
	// Fall back to "type" if "issue_type" was empty
	if i.IssueType == "" && raw.TypeAlt != "" {
		i.IssueType = raw.TypeAlt
	}
	// Fall back to "due_at" if "due_date" was nil
	if i.DueDate == nil && raw.DueAt != nil {
		i.DueDate = raw.DueAt
	}
	return nil
}

// Clone creates a deep copy of the issue
func (i Issue) Clone() Issue {
	clone := i
	clone.Metadata = append(json.RawMessage(nil), i.Metadata...)

	if i.EstimatedMinutes != nil {
		v := *i.EstimatedMinutes
		clone.EstimatedMinutes = &v
	}
	if i.ClosedAt != nil {
		v := *i.ClosedAt
		clone.ClosedAt = &v
	}
	if i.DueDate != nil {
		v := *i.DueDate
		clone.DueDate = &v
	}
	if i.DeferUntil != nil {
		v := *i.DeferUntil
		clone.DeferUntil = &v
	}
	if i.ExternalRef != nil {
		v := *i.ExternalRef
		clone.ExternalRef = &v
	}
	if i.CompactedAt != nil {
		v := *i.CompactedAt
		clone.CompactedAt = &v
	}
	if i.CompactedAtCommit != nil {
		v := *i.CompactedAtCommit
		clone.CompactedAtCommit = &v
	}

	if i.Labels != nil {
		clone.Labels = make([]string, len(i.Labels))
		copy(clone.Labels, i.Labels)
	}

	if i.Dependencies != nil {
		clone.Dependencies = make([]*Dependency, len(i.Dependencies))
		for idx, dep := range i.Dependencies {
			if dep != nil {
				v := *dep
				clone.Dependencies[idx] = &v
			}
		}
	}

	if i.Comments != nil {
		clone.Comments = make([]*Comment, len(i.Comments))
		for idx, comment := range i.Comments {
			if comment != nil {
				v := *comment
				clone.Comments[idx] = &v
			}
		}
	}

	return clone
}

// Validate checks if the issue data is logically valid
func (i *Issue) Validate() error {
	if i.ID == "" {
		return fmt.Errorf("issue ID cannot be empty")
	}
	if i.Title == "" {
		return fmt.Errorf("issue title cannot be empty")
	}
	if !i.Status.IsValid() {
		return fmt.Errorf("invalid status: %s", i.Status)
	}
	if !i.IssueType.IsValid() {
		return fmt.Errorf("invalid issue type: %s", i.IssueType)
	}
	if !i.UpdatedAt.IsZero() && !i.CreatedAt.IsZero() && i.UpdatedAt.Before(i.CreatedAt) {
		return fmt.Errorf("updated_at (%v) cannot be before created_at (%v)", i.UpdatedAt, i.CreatedAt)
	}
	return nil
}

// Status represents the current state of an issue
type Status string

const (
	StatusOpen       Status = "open"
	StatusInProgress Status = "in_progress"
	StatusBlocked    Status = "blocked"
	StatusDeferred   Status = "deferred" // Deliberately put on ice for later
	StatusPinned     Status = "pinned"   // Persistent bead that stays open indefinitely
	StatusHooked     Status = "hooked"   // Work attached to an agent's hook (GUPP)
	StatusReview     Status = "review"   // Awaiting review before completion
	StatusClosed     Status = "closed"
	StatusTombstone  Status = "tombstone" // Soft-deleted issue
)

// IsValid returns true if the status is a recognized value
func (s Status) IsValid() bool {
	switch s {
	case StatusOpen, StatusInProgress, StatusBlocked, StatusDeferred,
		StatusPinned, StatusHooked, StatusReview, StatusClosed, StatusTombstone:
		return true
	}
	return false
}

// IsClosed returns true if the status represents a closed state
func (s Status) IsClosed() bool {
	return s == StatusClosed
}

// IsOpen returns true if the status represents an active (open or in_progress) state
func (s Status) IsOpen() bool {
	return s == StatusOpen || s == StatusInProgress
}

// IsTombstone returns true if the status represents a permanently deleted/archived state
func (s Status) IsTombstone() bool {
	return s == StatusTombstone
}

// IssueType categorizes the kind of work
type IssueType string

const (
	TypeBug       IssueType = "bug"
	TypeFeature   IssueType = "feature"
	TypeTask      IssueType = "task"
	TypeEpic      IssueType = "epic"
	TypeChore     IssueType = "chore"
	TypeMilestone IssueType = "milestone"
)

// IsValid returns true if the issue type is non-empty.
// Any non-empty type is considered valid to support extensibility in the Beads ecosystem
// (e.g., Gastown orchestration types like "role", "agent", "molecule").
// The UI will display a default icon for unrecognized types.
func (t IssueType) IsValid() bool {
	return t != ""
}

// IsKnownType returns true if the issue type is one of the standard bv types.
// This is used for sorting and icon selection, not validation.
func (t IssueType) IsKnownType() bool {
	switch t {
	case TypeBug, TypeFeature, TypeTask, TypeEpic, TypeChore:
		return true
	}
	return false
}

// Dependency represents a relationship between issues
type Dependency struct {
	IssueID     string         `json:"issue_id"`
	DependsOnID string         `json:"depends_on_id"`
	Type        DependencyType `json:"type"`
	CreatedAt   time.Time      `json:"created_at"`
	CreatedBy   string         `json:"created_by"`
}

// IssueMetrics holds computed metrics for export/robot consumers.
type IssueMetrics struct {
	PageRank          float64 `json:"pagerank,omitempty"`
	Betweenness       float64 `json:"betweenness,omitempty"`
	CriticalPathDepth int     `json:"critical_path_depth,omitempty"`
	TriageScore       float64 `json:"triage_score,omitempty"`
	BlocksCount       int     `json:"blocks_count,omitempty"`
	BlockedByCount    int     `json:"blocked_by_count,omitempty"`
}

// DependencyType categorizes the relationship
type DependencyType string

const (
	DepBlocks         DependencyType = "blocks"
	DepRelated        DependencyType = "related"
	DepParentChild    DependencyType = "parent-child"
	DepDiscoveredFrom DependencyType = "discovered-from"
)

// IsValid returns true if the dependency type is a recognized value
func (d DependencyType) IsValid() bool {
	switch d {
	case DepBlocks, DepRelated, DepParentChild, DepDiscoveredFrom:
		return true
	}
	return false
}

// IsBlocking returns true if this dependency type represents a blocking relationship.
// Note: An empty string ("") is treated as blocking for backward compatibility with
// legacy beads data that predates the typed dependency system. This means dependencies
// created without an explicit type will block by default.
func (d DependencyType) IsBlocking() bool {
	return d == "" || d == DepBlocks
}

// ReleaseState is the derived lifecycle of a milestone (ADR 0026).
type ReleaseState string

const (
	ReleasePlanned     ReleaseState = "planned"
	ReleaseOverdue     ReleaseState = "overdue"
	ReleaseReadyToShip ReleaseState = "ready_to_ship"
	ReleaseReleased    ReleaseState = "released"
)

// IsValid reports whether the state belongs to the release lifecycle.
func (s ReleaseState) IsValid() bool {
	switch s {
	case ReleasePlanned, ReleaseOverdue, ReleaseReadyToShip, ReleaseReleased:
		return true
	}
	return false
}

// Release is a milestone snapshot with its blocking epic scope and derived state.
type Release struct {
	Issue Issue        `json:"issue"`
	Epics []Issue      `json:"epics,omitempty"`
	State ReleaseState `json:"state"`
}

// BuildReleases derives releases from an issue snapshot at the supplied time.
// Milestones retain snapshot order, and epics retain dependency order.
// Missing blocking targets prevent readiness because their type and status are
// unknown. Shared epics remain in each release for callers to report conflicts.
func BuildReleases(issues []Issue, now time.Time) []Release {
	byID := make(map[string]Issue, len(issues))
	for _, issue := range issues {
		byID[issue.ID] = issue
	}
	var releases []Release
	for _, issue := range issues {
		if issue.IssueType != TypeMilestone {
			continue
		}
		release := Release{Issue: issue}
		allEpicsClosed := true
		seen := make(map[string]bool)
		for _, dep := range issue.Dependencies {
			if dep == nil || dep.IssueID != issue.ID || !dep.Type.IsBlocking() {
				continue
			}
			epic, found := byID[dep.DependsOnID]
			if !found {
				allEpicsClosed = false
				continue
			}
			if epic.IssueType != TypeEpic || seen[epic.ID] {
				continue
			}
			seen[epic.ID] = true
			release.Epics = append(release.Epics, epic)
			allEpicsClosed = allEpicsClosed && epic.Status.IsClosed()
		}
		release.State = deriveReleaseState(issue, allEpicsClosed, now)
		releases = append(releases, release)
	}
	return releases
}

// EpicRelease is the release a view shows for one epic.
type EpicRelease struct {
	Release Release
	// Conflicts holds the other open releases that also hold the epic. ADR
	// 0026 allows one, but a plain bd dep add can add more, and views report
	// them rather than pick one silently.
	Conflicts []Release
}

// EpicReleases maps each epic to the release that holds it. An open release
// wins, the earliest due date first and then the lowest ID, so the pick does
// not depend on snapshot order. An epic held only by released milestones
// gets the one closed last. Epics without a release are absent.
func EpicReleases(releases []Release) map[string]EpicRelease {
	open := map[string][]Release{}
	shipped := map[string]Release{}
	for _, r := range releases {
		for _, epic := range r.Epics {
			if r.State != ReleaseReleased {
				open[epic.ID] = append(open[epic.ID], r)
				continue
			}
			if prev, ok := shipped[epic.ID]; !ok || closedAfter(r.Issue, prev.Issue) {
				shipped[epic.ID] = r
			}
		}
	}
	out := make(map[string]EpicRelease, len(open)+len(shipped))
	for epic, r := range shipped {
		out[epic] = EpicRelease{Release: r}
	}
	for epic, rs := range open {
		sort.SliceStable(rs, func(i, j int) bool { return releaseDueBefore(rs[i].Issue, rs[j].Issue) })
		er := EpicRelease{Release: rs[0]}
		if len(rs) > 1 {
			er.Conflicts = rs[1:]
		}
		out[epic] = er
	}
	return out
}

// releaseDueBefore orders open releases by due date, undated last, then ID.
func releaseDueBefore(a, b Issue) bool {
	aDue, bDue := a.DueDate != nil && !a.DueDate.IsZero(), b.DueDate != nil && !b.DueDate.IsZero()
	switch {
	case aDue && bDue && !a.DueDate.Equal(*b.DueDate):
		return a.DueDate.Before(*b.DueDate)
	case aDue != bDue:
		return aDue
	}
	return a.ID < b.ID
}

// closedAfter reports whether a closed later than b, the ID breaking ties.
func closedAfter(a, b Issue) bool {
	var aAt, bAt time.Time
	if a.ClosedAt != nil {
		aAt = *a.ClosedAt
	}
	if b.ClosedAt != nil {
		bAt = *b.ClosedAt
	}
	if !aAt.Equal(bAt) {
		return aAt.After(bAt)
	}
	return a.ID > b.ID
}

func deriveReleaseState(milestone Issue, allEpicsClosed bool, now time.Time) ReleaseState {
	overdue := milestone.DueDate != nil && !milestone.DueDate.IsZero() && milestone.DueDate.Before(now)
	switch {
	case milestone.Status.IsClosed():
		return ReleaseReleased
	case allEpicsClosed:
		return ReleaseReadyToShip
	case overdue:
		return ReleaseOverdue
	default:
		return ReleasePlanned
	}
}

// Comment represents a comment on an issue.
// ID is a string to support both legacy integer IDs and bd v0.63 UUID IDs.
type Comment struct {
	ID        string    `json:"id"`
	IssueID   string    `json:"issue_id"`
	Author    string    `json:"author"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
}

// commentAlias is used by UnmarshalJSON to avoid infinite recursion.
type commentAlias struct {
	ID        json.RawMessage `json:"id"`
	IssueID   string          `json:"issue_id"`
	Author    string          `json:"author"`
	Text      string          `json:"text"`
	CreatedAt time.Time       `json:"created_at"`
}

// UnmarshalJSON implements json.Unmarshaler so that Comment.ID accepts both
// legacy integer values (e.g. "id": 1) and current string values (e.g. "id": "uuid").
func (c *Comment) UnmarshalJSON(data []byte) error {
	var alias commentAlias
	if err := json.Unmarshal(data, &alias); err != nil {
		return err
	}
	c.IssueID = alias.IssueID
	c.Author = alias.Author
	c.Text = alias.Text
	c.CreatedAt = alias.CreatedAt

	if len(alias.ID) == 0 {
		return nil
	}
	// Try string first ("uuid" or "1").
	var s string
	if err := json.Unmarshal(alias.ID, &s); err == nil {
		c.ID = s
		return nil
	}
	// Fall back to integer (legacy format: 1, 42, ...).
	var n int64
	if err := json.Unmarshal(alias.ID, &n); err == nil {
		c.ID = strconv.FormatInt(n, 10)
		return nil
	}
	return fmt.Errorf("comment: cannot unmarshal id field: %s", alias.ID)
}

// Forecast represents an ETA prediction for a specific bead
type Forecast struct {
	BeadID     string    `json:"bead_id"`
	ETADate    time.Time `json:"eta_date"`
	Confidence float64   `json:"confidence"`
	Factors    []string  `json:"factors,omitempty"`
	CreatedAt  time.Time `json:"created_at,omitzero"`
}

// Validate checks if the forecast data is logically valid.
func (f *Forecast) Validate() error {
	if f.BeadID == "" {
		return fmt.Errorf("bead_id cannot be empty")
	}
	if f.ETADate.IsZero() {
		return fmt.Errorf("eta_date cannot be empty")
	}
	if f.Confidence < 0 || f.Confidence > 1 {
		return fmt.Errorf("confidence (%v) must be between 0 and 1", f.Confidence)
	}
	return nil
}

// BurndownPoint represents a single point in a burndown chart
type BurndownPoint struct {
	Date      time.Time `json:"date"`
	Remaining int       `json:"remaining"`
	Completed int       `json:"completed"`
}

// Validate checks if the burndown point data is logically valid.
func (b *BurndownPoint) Validate() error {
	if b.Date.IsZero() {
		return fmt.Errorf("date cannot be empty")
	}
	if b.Remaining < 0 {
		return fmt.Errorf("remaining (%d) cannot be negative", b.Remaining)
	}
	if b.Completed < 0 {
		return fmt.Errorf("completed (%d) cannot be negative", b.Completed)
	}
	return nil
}
