package datasource

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/vanderheijden86/b9s/pkg/debug"
	"github.com/vanderheijden86/b9s/pkg/model"
)

// debugMySQLLogger redirects the MySQL driver's error output to our debug logger
// instead of stderr, preventing TUI corruption from connection errors (bd-gc9o).
type debugMySQLLogger struct{}

func (l debugMySQLLogger) Print(v ...any) {
	debug.Log("mysql: %v", fmt.Sprint(v...))
}

var initMySQLLogger sync.Once

// The driver can report ErrInvalidConn both during setup and on later queries.
var errDoltConnect = errors.New("cannot connect to Dolt")

func init() {
	// Suppress MySQL driver stderr logging on first import (bd-gc9o).
	initMySQLLogger.Do(func() {
		_ = mysql.SetLogger(debugMySQLLogger{})
	})
}

// DoltReader provides read access to a Dolt database via the MySQL protocol.
type DoltReader struct {
	db             *sql.DB
	addr           string
	lastLoggedHash string // suppress repeated hash log lines
}

// NewDoltReader opens a connection to a Dolt server using the MySQL protocol.
// Connection details come from the DataSource fields:
//   - Path: host:port address (default "127.0.0.1:3306")
//   - Database: database name (default "beads")
//   - User: MySQL user (default "root")
//
// The password is read from the BEADS_DOLT_PASSWORD environment variable.
// The connection is verified with a ping before returning.
func NewDoltReader(source DataSource) (*DoltReader, error) {
	if source.Type != SourceTypeDolt {
		return nil, fmt.Errorf("source is not Dolt: %s", source.Type)
	}

	addr := source.Path
	if addr == "" {
		addr = "127.0.0.1:3306"
	}
	dbName := source.Database
	if dbName == "" {
		dbName = "beads"
	}
	user := source.User
	if user == "" {
		user = "root"
	}

	cfg, err := doltConnectionConfig(DataSource{Type: SourceTypeDolt, Path: addr, User: user, Passwordless: source.Passwordless}, dbName)
	if err != nil {
		return nil, err
	}
	debug.Log("dolt: connecting %s@%s/%s", user, addr, dbName)
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, fmt.Errorf("cannot open Dolt connection: %w", err)
	}

	db.SetMaxOpenConns(leanReadQueries)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(2 * time.Minute) // Close idle conns before server drops them (bd-gc9o)

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("%w at %s: %w", errDoltConnect, addr, err)
	}

	return &DoltReader{
		db:   db,
		addr: source.Path,
	}, nil
}

// Close closes the underlying database connection.
func (r *DoltReader) Close() error {
	if r.db != nil {
		return r.db.Close()
	}
	return nil
}

// LoadIssues reads all issues from the Dolt database.
func (r *DoltReader) LoadIssues() ([]model.Issue, error) {
	return r.LoadIssuesFiltered(nil)
}

// LoadIssuesFiltered reads issues from the Dolt database, applying the optional
// filter function to each scanned issue. Passing nil loads all issues.
// Falls back to a minimal column set if the full-schema query fails.
func (r *DoltReader) LoadIssuesFiltered(filter func(*model.Issue) bool) ([]model.Issue, error) {
	// Query matches bd v0.63 schema. Labels are in a separate table.
	// Uses due_at (bd schema) with COALESCE fallback for due_date (legacy).
	query := `
		SELECT
			id, title, description, status, priority, issue_type,
			assignee, estimated_minutes, created_at, updated_at,
			due_at, closed_at, external_ref, compaction_level,
			compacted_at, compacted_at_commit, original_size,
			design, acceptance_criteria, notes, source_repo, defer_until
		FROM issues
		WHERE status != 'tombstone'
		ORDER BY updated_at DESC
	`

	debug.Log("dolt: QUERY issues (full schema, 22 cols) addr=%s", r.addr)
	debug.Log("dolt: SQL: %s", strings.TrimSpace(query))
	rows, err := r.db.Query(query)
	if err != nil {
		if !doltMissingColumnError(err) {
			// A transient failure (a dropped connection, a permissions
			// change) must be reported, not quietly downgraded to a
			// partial load by treating it the same as a schema mismatch.
			debug.Log("dolt: full query FAILED (%v), not a missing-column error, returning it unchanged", err)
			return nil, fmt.Errorf("query issues: %w", err)
		}
		// Fall back to minimal schema if some columns are absent.
		debug.Log("dolt: full query FAILED (%v), falling back to simple query", err)
		return r.loadIssuesSimple(filter)
	}
	defer rows.Close()

	var issues []model.Issue
	var scanErrors int
	for rows.Next() {
		issue, err := scanIssue(rows)
		if err != nil {
			scanErrors++
			debug.Log("dolt: scan error on row: %v", err)
			continue
		}
		issues = append(issues, issue)
	}
	if err := rows.Err(); err != nil {
		debug.Log("dolt: rows iteration error: %v", err)
		return nil, fmt.Errorf("error iterating issues: %w", err)
	}
	debug.Log("dolt: scanned %d issues (%d scan errors), batch-loading relations", len(issues), scanErrors)

	// Batch-load labels, deps, comments in 3 queries instead of 3*N
	allLabels := r.loadAllLabels()
	allDeps, err := r.loadAllDependencies()
	if err != nil {
		return nil, err
	}
	// A failed comments batch degrades the result rather than failing the
	// whole load: allComments stays nil and every issue's Comments field
	// with it, but the issues themselves, their labels and their
	// dependencies are still real and still returned. commentsErr is
	// reported alongside them so a caller that must not treat "unknown" as
	// "none" (internal/attach's CommentLoader, in turn OpenProject) can
	// fail on it, while one that can tolerate a degraded comments view (the
	// TUI reload path) keeps the issues and shows a note instead.
	allComments, commentsErr := r.loadAllComments()
	if commentsErr != nil {
		debug.Log("dolt: comments unavailable, issues will report no comments: %v", commentsErr)
	}
	applyCreators(r.db, issues)
	if err := applyIssueDetails(r.db, issues); err != nil {
		return nil, err
	}

	var result []model.Issue
	for i := range issues {
		issues[i].Labels = allLabels[issues[i].ID]
		issues[i].Dependencies = allDeps[issues[i].ID]
		if allComments != nil {
			issues[i].Comments = allComments[issues[i].ID]
		}

		if filter != nil && !filter(&issues[i]) {
			continue
		}
		result = append(result, issues[i])
	}

	debug.Log("dolt: RESULT: %d issues loaded (labels=%d deps=%d comments=%d batches)",
		len(result), len(allLabels), len(allDeps), len(allComments))
	return result, commentsErr
}

// doltMissingColumnErrorText is the message a real Dolt server sends for a
// missing column. Dolt never sends MySQL's own 1054 for this; it reuses its
// generic 1105 code, so the number alone cannot discriminate it from an
// unrelated server error arriving over the same code (bd-t8j5.18).
const doltMissingColumnErrorText = "could not be found in any table in scope"

// doltMissingColumnError reports whether err is a MySQL "Unknown column"
// error (1054, from a plain MySQL server), or Dolt's own 1105 carrying
// doltMissingColumnErrorText - the only two signals that legitimately mean
// "try the older, narrower schema." Any other failure, including a 1105 with
// a different message, must propagate unchanged rather than quietly
// downgrading to a partial load.
func doltMissingColumnError(err error) bool {
	var mysqlErr *mysql.MySQLError
	if !errors.As(err, &mysqlErr) {
		return false
	}
	switch mysqlErr.Number {
	case mysqlErrUnknownColumn:
		return true
	case mysqlErrUnknown:
		return strings.Contains(mysqlErr.Message, doltMissingColumnErrorText)
	default:
		return false
	}
}

// loadIssuesSimple is a fallback for Dolt databases with fewer columns.
func (r *DoltReader) loadIssuesSimple(filter func(*model.Issue) bool) ([]model.Issue, error) {
	query := `
		SELECT id, title, description, status, priority, issue_type, created_at, updated_at
		FROM issues
		WHERE status != 'tombstone'
		ORDER BY updated_at DESC
	`

	debug.Log("dolt: QUERY issues (simple, 8 cols) addr=%s", r.addr)
	rows, err := r.db.Query(query)
	if err != nil {
		debug.Log("dolt: simple query FAILED: %v", err)
		return nil, fmt.Errorf("query failed: %w", err)
	}
	defer rows.Close()

	var issues []model.Issue
	for rows.Next() {
		var issue model.Issue
		var description sql.NullString
		var createdAt, updatedAt sql.NullTime
		var issueType string

		if err := rows.Scan(
			&issue.ID, &issue.Title, &description, &issue.Status, &issue.Priority, &issueType,
			&createdAt, &updatedAt,
		); err != nil {
			continue
		}

		if description.Valid {
			issue.Description = description.String
		}
		issue.IssueType = model.IssueType(issueType)
		if createdAt.Valid {
			issue.CreatedAt = createdAt.Time
		}
		if updatedAt.Valid {
			issue.UpdatedAt = updatedAt.Time
		}

		if filter != nil && !filter(&issue) {
			continue
		}

		issues = append(issues, issue)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating issues: %w", err)
	}

	applyCreators(r.db, issues)
	if err := applyIssueDetails(r.db, issues); err != nil {
		return nil, err
	}

	// The simple fallback must load comments too, and report a failure
	// rather than silently returning nil error with no comments at all
	// (bd-t8j5.18): a caller that must not mistake "unknown" for "none"
	// (internal/attach's CommentLoader) needs this signal from every load
	// path, not just the full-schema one.
	allComments, commentsErr := r.loadAllComments()
	if commentsErr != nil {
		debug.Log("dolt: simple query: comments unavailable: %v", commentsErr)
	}
	for i := range issues {
		if allComments != nil {
			issues[i].Comments = allComments[issues[i].ID]
		}
	}
	return issues, commentsErr
}

// loadIssueDetailsWhere keeps optional bd columns separate from the core query,
// so an older schema does not discard the issue's other text.
func loadIssueDetailsWhere(db *sql.DB, and string, args ...any) (map[string]IssueText, error) {
	details := map[string]IssueText{}
	for _, column := range []string{"close_reason", "metadata"} {
		rows, err := db.Query("SELECT id, "+column+" FROM issues WHERE 1 = 1"+and, args...)
		if err != nil {
			if doltMissingColumnError(err) || sqliteMissingColumnError(err) {
				continue
			}
			return nil, fmt.Errorf("query issue %s: %w", column, err)
		}
		for rows.Next() {
			var id string
			var value sql.NullString
			if err := rows.Scan(&id, &value); err != nil {
				rows.Close()
				return nil, fmt.Errorf("scan issue %s: %w", column, err)
			}
			text := details[id]
			if column == "close_reason" {
				text.CloseReason = value.String
			} else if value.Valid && strings.TrimSpace(value.String) != "" {
				if !json.Valid([]byte(value.String)) {
					rows.Close()
					return nil, fmt.Errorf("read metadata of %s: invalid JSON", id)
				}
				text.Metadata = json.RawMessage(value.String)
			}
			details[id] = text
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, fmt.Errorf("iterate issue %s: %w", column, err)
		}
	}
	return details, nil
}

func applyIssueDetails(db *sql.DB, issues []model.Issue) error {
	if len(issues) == 0 {
		return nil
	}
	// Whole-project reads must not consume one SQL parameter per issue.
	details, err := loadIssueDetailsWhere(db, "")
	if err != nil {
		return err
	}
	for i := range issues {
		issues[i].CloseReason = details[issues[i].ID].CloseReason
		issues[i].Metadata = details[issues[i].ID].Metadata
	}
	return nil
}

// scanIssue scans a full-schema row from the issues table into a model.Issue.
// Matches bd v0.63 schema: 21 columns (labels are in a separate table).
func scanIssue(rows *sql.Rows) (model.Issue, error) {
	var issue model.Issue
	var estimatedMinutes, compactionLevel, originalSize sql.NullInt64
	var createdAt, updatedAt, dueAt, closedAt, compactedAt, deferUntil sql.NullTime
	var description, assignee, externalRef, design, acceptanceCriteria, notes, sourceRepo, compactedAtCommit sql.NullString
	var issueType string

	err := rows.Scan(
		&issue.ID, &issue.Title, &description, &issue.Status, &issue.Priority, &issueType,
		&assignee, &estimatedMinutes, &createdAt, &updatedAt,
		&dueAt, &closedAt, &externalRef, &compactionLevel,
		&compactedAt, &compactedAtCommit, &originalSize,
		&design, &acceptanceCriteria, &notes, &sourceRepo, &deferUntil,
	)
	if err != nil {
		return model.Issue{}, err
	}

	if description.Valid {
		issue.Description = description.String
	}
	issue.IssueType = model.IssueType(issueType)
	if assignee.Valid {
		issue.Assignee = assignee.String
	}
	if estimatedMinutes.Valid {
		v := int(estimatedMinutes.Int64)
		issue.EstimatedMinutes = &v
	}
	if createdAt.Valid {
		issue.CreatedAt = createdAt.Time
	}
	if updatedAt.Valid {
		issue.UpdatedAt = updatedAt.Time
	}
	if dueAt.Valid {
		t := dueAt.Time
		issue.DueDate = &t
	}
	if closedAt.Valid {
		t := closedAt.Time
		issue.ClosedAt = &t
	}
	if deferUntil.Valid {
		t := deferUntil.Time
		issue.DeferUntil = &t
	}
	if externalRef.Valid {
		s := externalRef.String
		issue.ExternalRef = &s
	}
	if compactionLevel.Valid {
		issue.CompactionLevel = int(compactionLevel.Int64)
	}
	if compactedAt.Valid {
		t := compactedAt.Time
		issue.CompactedAt = &t
	}
	if compactedAtCommit.Valid {
		s := compactedAtCommit.String
		issue.CompactedAtCommit = &s
	}
	if originalSize.Valid {
		issue.OriginalSize = int(originalSize.Int64)
	}
	if design.Valid {
		issue.Design = design.String
	}
	if acceptanceCriteria.Valid {
		issue.AcceptanceCriteria = acceptanceCriteria.String
	}
	if notes.Valid {
		issue.Notes = notes.String
	}
	if sourceRepo.Valid {
		issue.SourceRepo = sourceRepo.String
	}
	// Labels are loaded separately via loadLabels (bd v0.63 uses a labels table)

	return issue, nil
}

// loadLabels loads labels from the labels table for a single issue.
func (r *DoltReader) loadLabels(issueID string) []string {
	query := `SELECT label FROM labels WHERE issue_id = ?`
	rows, err := r.db.Query(query, issueID)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var labels []string
	for rows.Next() {
		var label string
		if err := rows.Scan(&label); err != nil {
			continue
		}
		labels = append(labels, label)
	}
	return labels
}

// loadDependencies loads the dependencies for a single issue. Returns nil on
// any error; this is a best-effort helper.
func (r *DoltReader) loadDependencies(issueID string) []*model.Dependency {
	query := `
		SELECT COALESCE(depends_on_issue_id, depends_on_wisp_id, depends_on_external), type
		FROM dependencies
		WHERE issue_id = ?
	`
	rows, err := r.db.Query(query, issueID)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var deps []*model.Dependency
	for rows.Next() {
		var dep model.Dependency
		var depType string
		if err := rows.Scan(&dep.DependsOnID, &depType); err != nil {
			continue
		}
		dep.IssueID = issueID
		dep.Type = model.DependencyType(depType)
		deps = append(deps, &dep)
	}
	return deps
}

// loadAllLabels loads labels for all issues in a single query.
// Returns a map from issue ID to label slice.
func (r *DoltReader) loadAllLabels() map[string][]string {
	return r.labelsWhere("")
}

// labelsWhere loads the labels that match an AND clause such as idFilter's.
func (r *DoltReader) labelsWhere(and string, args ...any) map[string][]string {
	rows, err := r.db.Query(`SELECT issue_id, label FROM labels WHERE 1 = 1`+and, args...)
	if err != nil {
		debug.Log("dolt: batch labels query failed: %v", err)
		return nil
	}
	defer rows.Close()

	result := make(map[string][]string)
	for rows.Next() {
		var issueID, label string
		if err := rows.Scan(&issueID, &label); err != nil {
			continue
		}
		result[issueID] = append(result[issueID], label)
	}
	return result
}

// loadAllDependencies loads dependencies for all issues in a single query.
// Beads stores issue, wisp, and external targets in separate nullable columns.
func (r *DoltReader) loadAllDependencies() (map[string][]*model.Dependency, error) {
	return r.dependenciesWhere("")
}

// dependenciesWhere loads the dependencies that match an AND clause such as
// idFilter's.
func (r *DoltReader) dependenciesWhere(and string, args ...any) (map[string][]*model.Dependency, error) {
	rows, err := r.db.Query(`
		SELECT issue_id,
			COALESCE(depends_on_issue_id, depends_on_wisp_id, depends_on_external),
			type
		FROM dependencies
		WHERE 1 = 1`+and, args...)
	if err != nil {
		debug.Log("dolt: batch dependencies query failed: %v", err)
		return nil, fmt.Errorf("query dependencies: %w", err)
	}
	defer rows.Close()

	result := make(map[string][]*model.Dependency)
	for rows.Next() {
		var dep model.Dependency
		var depType string
		if err := rows.Scan(&dep.IssueID, &dep.DependsOnID, &depType); err != nil {
			return nil, fmt.Errorf("scan dependency: %w", err)
		}
		dep.Type = model.DependencyType(depType)
		result[dep.IssueID] = append(result[dep.IssueID], &dep)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate dependencies: %w", err)
	}
	return result, nil
}

// loadAllComments loads comments for all issues in a single query, all or
// nothing: a query, scan or iteration failure returns a nil map and an
// error wrapping ErrCommentsUnavailable instead of whatever rows it already
// scanned, so a caller can never mistake a partial batch for a complete one.
// Returns a map from issue ID to comment slice.
func (r *DoltReader) loadAllComments() (map[string][]*model.Comment, error) {
	rows, err := r.db.Query(`SELECT id, issue_id, author, text, created_at FROM comments ORDER BY created_at`)
	if err != nil {
		debug.Log("dolt: batch comments query failed: %v", err)
		return nil, fmt.Errorf("%w: query comments: %w", ErrCommentsUnavailable, err)
	}
	return scanAllComments(rows)
}

// AllComments loads every comment in the database in one all-or-nothing
// call, for a consumer that must see every attachment reference or none at
// all (b9s attach gc, bd-t8j5.16): unlike loadAllComments as used from
// LoadIssuesFiltered, which degrades to a nil map on failure so the issue
// list keeps rendering, a gc walking this map for live references must
// never see a partial one - that would make a real reference look garbage
// and delete a blob still in use.
func (r *DoltReader) AllComments() (map[string][]*model.Comment, error) {
	return r.loadAllComments()
}

// GetHeadHash returns the Dolt commit hash for HEAD.
func (r *DoltReader) GetHeadHash() (string, error) {
	var hash string
	if err := r.db.QueryRow("SELECT HASHOF('HEAD')").Scan(&hash); err != nil {
		debug.Log("dolt: HASHOF('HEAD') failed: %v", err)
		return "", fmt.Errorf("failed to get HEAD hash: %w", err)
	}
	// Only log when hash changes (avoid flooding debug log with poll ticks)
	if hash != r.lastLoggedHash {
		debug.Log("dolt: HASHOF('HEAD') = %s", hash)
		r.lastLoggedHash = hash
	}
	return hash, nil
}

// GetDatabaseHash returns a hash of the current branch's working database
// contents. Unlike HEAD, this changes for writes that have not been committed.
func (r *DoltReader) GetDatabaseHash() (string, error) {
	var hash string
	if err := r.db.QueryRow("SELECT DOLT_HASHOF_DB()").Scan(&hash); err != nil {
		debug.Log("dolt: DOLT_HASHOF_DB() failed: %v", err)
		return "", fmt.Errorf("failed to get database hash: %w", err)
	}
	return hash, nil
}

// GetLastModified returns the most recent updated_at timestamp across all issues.
func (r *DoltReader) GetLastModified() (time.Time, error) {
	var updatedAt sql.NullTime
	if err := r.db.QueryRow("SELECT MAX(updated_at) FROM issues").Scan(&updatedAt); err != nil {
		return time.Time{}, err
	}
	if !updatedAt.Valid {
		return time.Time{}, nil
	}
	return updatedAt.Time, nil
}

// GetIssueByID retrieves a single issue by ID.
func (r *DoltReader) GetIssueByID(id string) (*model.Issue, error) {
	issues, err := r.LoadIssuesFiltered(func(issue *model.Issue) bool {
		return issue.ID == id
	})
	if err != nil {
		return nil, err
	}
	if len(issues) == 0 {
		return nil, fmt.Errorf("issue not found: %s", id)
	}
	return &issues[0], nil
}

// CountIssues returns the count of non-tombstone issues.
func (r *DoltReader) CountIssues() (int, error) {
	var count int
	err := r.db.QueryRow("SELECT COUNT(*) FROM issues WHERE status != 'tombstone'").Scan(&count)
	if err != nil {
		debug.Log("dolt: COUNT(*) failed: %v", err)
		return 0, err
	}
	debug.Log("dolt: COUNT(*) = %d", count)
	return count, nil
}
