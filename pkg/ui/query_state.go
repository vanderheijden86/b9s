package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vanderheijden86/b9s/pkg/debug"
	"github.com/vanderheijden86/b9s/pkg/model"
)

// QueryMode is the finite interaction state of the shared query bar.
type QueryMode uint8

const (
	QueryIdle QueryMode = iota
	QueryEditing
)

// QueryField identifies a supported issue field in a structured query.
type QueryField string

const (
	QueryFieldText     QueryField = ""
	QueryFieldID       QueryField = "id"
	QueryFieldTitle    QueryField = "title"
	QueryFieldStatus   QueryField = "status"
	QueryFieldPriority QueryField = "priority"
	QueryFieldType     QueryField = "type"
	QueryFieldLabel    QueryField = "label"
	QueryFieldAssignee QueryField = "assignee"
	QueryFieldProject  QueryField = "project"
	QueryFieldRelease  QueryField = "release"
	// QueryFieldBranch names one issue by its exact ID. The tree shows that
	// issue's subtree as context, so the predicate limits the tree to one
	// branch. A fuzzy ID cannot do this: hierarchical IDs contain each other,
	// so bd-x.1 would also show bd-x.10 and every bd-x.1.N.
	QueryFieldBranch QueryField = "branch"
)

// BranchQuery is the query that limits the tree to the branch of id.
func BranchQuery(id string) string {
	return string(QueryFieldBranch) + ":" + id
}

type issueQueryPredicate struct {
	field   QueryField
	value   string
	negated bool
}

// IssueQuery is a parsed, immutable query. Positive values within one field
// are alternatives; distinct fields and negated values all compose with AND.
type IssueQuery struct {
	raw        string
	predicates []issueQueryPredicate
	releaseIDs map[string]map[string]bool
}

// ParseIssueQuery parses plain ID/title text and field:value predicates.
func ParseIssueQuery(raw string) IssueQuery {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return IssueQuery{}
	}

	tokens := strings.Fields(raw)
	predicates := make([]issueQueryPredicate, 0, len(tokens))
	plainParts := make([]string, 0, len(tokens))
	for _, token := range tokens {
		negated := strings.HasPrefix(token, "!")
		if negated {
			token = strings.TrimPrefix(token, "!")
		}

		if separator := strings.IndexRune(token, ':'); separator > 0 {
			value := strings.ToLower(token[separator+1:])
			if value == "" {
				continue
			}
			predicates = append(predicates, issueQueryPredicate{
				field:   QueryField(strings.ToLower(token[:separator])),
				value:   value,
				negated: negated,
			})
			continue
		}

		if negated {
			predicates = append(predicates, issueQueryPredicate{
				field:   QueryFieldStatus,
				value:   strings.ToLower(token),
				negated: true,
			})
			continue
		}
		plainParts = append(plainParts, token)
	}

	if len(plainParts) > 0 {
		predicates = append(predicates, issueQueryPredicate{
			field: QueryFieldText,
			value: strings.ToLower(strings.Join(plainParts, " ")),
		})
	}

	return IssueQuery{raw: raw, predicates: predicates}
}

// WithIssues resolves release terms against the full snapshot before scope
// filters can hide a milestone or an intermediate parent.
func (q IssueQuery) WithIssues(issues []model.Issue) IssueQuery {
	q.releaseIDs = nil
	for _, p := range q.predicates {
		if p.field == QueryFieldRelease {
			if q.releaseIDs == nil {
				q.releaseIDs = make(map[string]map[string]bool)
			}
			q.releaseIDs[p.value] = make(map[string]bool)
		}
	}
	if q.releaseIDs == nil {
		return q
	}

	unscheduled := q.releaseIDs["none"]
	children := make(map[string][]string)
	for _, issue := range issues {
		if unscheduled != nil && issue.IssueType == model.TypeEpic {
			unscheduled[issue.ID] = true
		}
		for _, dep := range issue.Dependencies {
			if dep != nil && dep.Type == model.DepParentChild {
				children[dep.DependsOnID] = append(children[dep.DependsOnID], issue.ID)
			}
		}
	}
	for _, release := range model.BuildReleases(issues, time.Now()) {
		if release.State != model.ReleaseReleased {
			for _, epic := range release.Epics {
				delete(unscheduled, epic.ID)
			}
		}
		for _, term := range strings.Fields(strings.ToLower(release.Issue.Title)) {
			ids := q.releaseIDs[term]
			if term == "none" || ids == nil {
				continue
			}
			pending := issueIDs(release.Epics)
			for len(pending) > 0 {
				id := pending[0]
				pending = pending[1:]
				if !ids[id] {
					ids[id] = true
					pending = append(pending, children[id]...)
				}
			}
		}
	}
	return q
}

// Empty reports whether the query places no constraints on issues.
func (q IssueQuery) Empty() bool {
	return len(q.predicates) == 0
}

// HasTypePredicate reports whether the query names an issue type, positive or
// negated. Such a query asks for issues of a kind, so the parent rows the tree
// would add for context are exactly what the query excludes (ADR 0027).
func (q IssueQuery) HasTypePredicate() bool {
	for _, predicate := range q.predicates {
		if predicate.field == QueryFieldType {
			return true
		}
	}
	return false
}

// Raw returns the normalized source text used to build the query.
func (q IssueQuery) Raw() string {
	return q.raw
}

// Matches reports whether an issue satisfies every field group in the query.
func (q IssueQuery) Matches(issue model.Issue) bool {
	if q.Empty() {
		return true
	}

	positiveByField := make(map[QueryField][]issueQueryPredicate)
	for _, predicate := range q.predicates {
		if predicate.negated {
			if q.predicateMatchesIssue(predicate, issue) {
				return false
			}
			continue
		}
		positiveByField[predicate.field] = append(positiveByField[predicate.field], predicate)
	}

	for _, alternatives := range positiveByField {
		matched := false
		for _, predicate := range alternatives {
			if q.predicateMatchesIssue(predicate, issue) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func (q IssueQuery) predicateMatchesIssue(predicate issueQueryPredicate, issue model.Issue) bool {
	value := predicate.value
	switch predicate.field {
	case QueryFieldText:
		return issueMatchesFuzzyText(issue, value)
	case QueryFieldID:
		return fuzzyTextMatch(issue.ID, value)
	case QueryFieldBranch:
		return strings.EqualFold(issue.ID, value)
	case QueryFieldRelease:
		return q.releaseIDs[value][issue.ID]
	case QueryFieldTitle:
		return fuzzyTextMatch(issue.Title, value)
	case QueryFieldStatus:
		return fuzzyTextMatch(string(issue.Status), value)
	case QueryFieldPriority:
		return fmt.Sprintf("%d", issue.Priority) == strings.TrimPrefix(value, "p")
	case QueryFieldType:
		return fuzzyTextMatch(string(issue.IssueType), value)
	case QueryFieldLabel:
		for _, label := range issue.Labels {
			if fuzzyTextMatch(label, value) {
				return true
			}
		}
		return false
	case QueryFieldAssignee:
		return fuzzyTextMatch(issue.Assignee, value)
	case QueryFieldProject:
		project := issue.SourceRepo
		if project == "" {
			project = ExtractRepoPrefix(issue.ID)
		}
		return fuzzyTextMatch(project, value)
	default:
		return false
	}
}

func fuzzyTextMatch(candidate, query string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return false
	}

	candidate = strings.ToLower(candidate)
	if strings.Contains(candidate, query) {
		return true
	}

	compactQuery := strings.Join(strings.Fields(query), "")
	// Long subsequences match ordinary text by chance and cease to express a
	// useful fuzzy relationship. Exact substrings remain unbounded.
	const maxFuzzySubsequenceLength = 16
	if len(compactQuery) > maxFuzzySubsequenceLength {
		return false
	}

	// A fuzzy match may span a short phrase, but never an entire prose field.
	// This keeps abbreviations useful without turning common letter sequences
	// into matches for nearly every issue description or note.
	const maxFuzzyWindowWords = 2
	terms := strings.Fields(candidate)
	for start := range terms {
		window := ""
		for end := start; end < len(terms) && end < start+maxFuzzyWindowWords; end++ {
			window += terms[end]
			if fuzzyScore(window, compactQuery) > 0 {
				return true
			}
		}
	}
	return false
}

// issueMatchesFuzzyText requires every whitespace-separated term to match on
// its own, each in any primary field, so "inh mapping" finds an issue by an ID
// fragment and a title word together.
func issueMatchesFuzzyText(issue model.Issue, query string) bool {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		return false
	}
	for _, term := range terms {
		if !issueMatchesFuzzyTerm(issue, term) {
			return false
		}
	}
	return true
}

func issueMatchesFuzzyTerm(issue model.Issue, term string) bool {
	for _, candidate := range issuePlainSearchValues(issue) {
		if fuzzyTextMatch(candidate, term) {
			return true
		}
	}
	return false
}

func issuePlainSearchValues(issue model.Issue) []string {
	values := []string{issue.ID, issue.Title}
	values = append(values, issue.Labels...)
	return values
}

// QueryState owns the editable text and its finite input lifecycle.
//
// find decides what the query does to the views. Off, the query filters, as
// / does in a k9s table. On, every issue stays visible and the query only
// marks hits for highlighting and n/N, as / does in a k9s YAML or describe
// view. It is independent of the text, so it outlives Clear.
type QueryState struct {
	mode  QueryMode
	text  string
	query IssueQuery
	find  bool
	caret int // Rune offset, independent of UTF-8 byte lengths.

	history       []string
	historyCursor int
	historyDraft  string
	historyFile   string
}

// ToggleFind switches the query between filtering and finding.
func (s *QueryState) ToggleFind() {
	s.find = !s.find
}

// Find reports whether the query finds rather than filters.
func (s QueryState) Find() bool {
	return s.find
}

// FilterQuery is the query the views filter by: empty in find mode.
func (s QueryState) FilterQuery() IssueQuery {
	if s.find {
		return IssueQuery{}
	}
	return s.query
}

const maxSearchHistory = 100

func (s *QueryState) StartEditing() {
	s.mode = QueryEditing
	s.caret = len([]rune(s.text))
	s.historyCursor = len(s.history)
	s.historyDraft = ""
}

func (s *QueryState) Accept() {
	s.mode = QueryIdle
}

func (s *QueryState) Clear() {
	s.mode = QueryIdle
	s.SetText("")
}

func (s *QueryState) SetText(text string) {
	s.text = text
	s.query = ParseIssueQuery(text)
	s.caret = len([]rune(text))
}

func (s *QueryState) Insert(runes ...rune) {
	text := []rune(s.text)
	caret := s.caret + len(runes)
	s.SetText(string(text[:s.caret]) + string(runes) + string(text[s.caret:]))
	s.caret = caret
}

func (s *QueryState) MoveCaret(delta int) {
	s.caret = max(0, min(s.caret+delta, len([]rune(s.text))))
}

func (s *QueryState) Backspace() {
	runes := []rune(s.text)
	if s.caret == 0 {
		return
	}
	caret := s.caret - 1
	s.SetText(string(runes[:caret]) + string(runes[s.caret:]))
	s.caret = caret
}

func (s QueryState) Mode() QueryMode {
	return s.mode
}

func (s QueryState) Text() string {
	return s.text
}

func (s QueryState) Empty() bool {
	return s.query.Empty()
}

func (s QueryState) Query() IssueQuery {
	return s.query
}

// Matches reports whether the query keeps issue in a filtered view. In find
// mode it keeps every issue.
func (s QueryState) Matches(issue model.Issue) bool {
	return s.FilterQuery().Matches(issue)
}

func (s *QueryState) recallHistory(previous bool) {
	if previous {
		if s.historyCursor == 0 {
			return
		}
		if s.historyCursor == len(s.history) {
			s.historyDraft = s.text
		}
		s.historyCursor--
	} else {
		if s.historyCursor == len(s.history) {
			return
		}
		s.historyCursor++
	}
	if s.historyCursor == len(s.history) {
		s.SetText(s.historyDraft)
	} else {
		s.SetText(s.history[s.historyCursor])
	}
}

func (s *QueryState) appendHistory(text string) {
	if strings.TrimSpace(text) == "" || len(s.history) > 0 && s.history[len(s.history)-1] == text {
		return
	}
	s.history = append(s.history, text)
	if len(s.history) > maxSearchHistory {
		s.history = s.history[len(s.history)-maxSearchHistory:]
	}
}

func (s *QueryState) useHistoryFile(beadsDir string) {
	path := ""
	if beadsDir != "" {
		path = filepath.Join(beadsDir, "search-history.json")
	}
	if s.historyFile == path {
		return
	}
	s.historyFile = path
	s.history = nil
	s.historyDraft = ""
	if path != "" {
		data, err := os.ReadFile(path)
		if err == nil {
			var entries []string
			if err := json.Unmarshal(data, &entries); err == nil {
				for _, entry := range entries {
					s.appendHistory(entry)
				}
			} else {
				debug.Log("loading search history: %v", err)
			}
		} else if !os.IsNotExist(err) {
			debug.Log("loading search history: %v", err)
		}
	}
	s.historyCursor = len(s.history)
}

func (s *QueryState) saveHistory() {
	s.appendHistory(s.text)
	s.historyCursor = len(s.history)
	s.historyDraft = ""
	if s.historyFile == "" {
		return
	}
	data, err := json.Marshal(s.history)
	if err == nil {
		err = os.WriteFile(s.historyFile, data, 0600)
	}
	if err != nil {
		debug.Log("saving search history: %v", err)
	}
}

// WithInitialQuery applies the canonical issue query before the TUI starts.
func (m Model) WithInitialQuery(query string) Model {
	m.setQueryText(query)
	m.queryState.Accept()
	return m
}

// toggleStatusTerm adds status:<status> to the query text, or takes it out
// when it is already there, and reports whether it added the term. Other terms stay in place, and status terms
// combine as alternatives, so two keys show both statuses.
func toggleStatusTerm(text, status string) (string, bool) {
	return toggleQueryTerm(text, QueryFieldStatus, status)
}

// toggleQueryTerm adds field:value to the query text, or takes it out when it
// is already there, and reports whether it added the term. Terms of one field
// combine as alternatives.
func toggleQueryTerm(text string, field QueryField, value string) (string, bool) {
	term := string(field) + ":" + value
	tokens := strings.Fields(text)
	kept := make([]string, 0, len(tokens)+1)
	removed := false
	for _, token := range tokens {
		if strings.EqualFold(token, term) {
			removed = true
			continue
		}
		kept = append(kept, token)
	}
	if !removed {
		kept = append(kept, term)
	}
	return strings.Join(kept, " "), !removed
}
