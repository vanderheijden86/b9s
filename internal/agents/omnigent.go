package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// OmnigentSource identifies an authenticated, read-only session API.
type OmnigentSource struct {
	URL   string
	Token string
}

type omnigentSession struct {
	ID        string `json:"id"`
	Parent    string `json:"parent_session_id"`
	Title     string `json:"title"`
	Agent     string `json:"agent_name"`
	Status    string `json:"status"`
	Workspace string `json:"workspace"`
	Branch    string `json:"git_branch"`
	HostID    string `json:"host_id"`
	Created   int64  `json:"created_at"`
	Updated   int64  `json:"updated_at"`
}

type omnigentItem struct {
	codexPayload
	Created int64  `json:"created_at"`
	IsMeta  bool   `json:"is_meta"`
	Level   string `json:"level"`
}

var omnigentPR = regexp.MustCompile(`(?i)\b(?:pull request|PR)(?:\s+url)?\s*[:#]?\s*(https://github\.com/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/pull/[0-9]+)\b`)
var omnigentPRURL = regexp.MustCompile(`^https://github\.com/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/pull/[0-9]+$`)
var omnigentPRCommand = regexp.MustCompile(`\bgh\s+pr\s+(?:create|view)\b`)

func omnigentGet(ctx context.Context, src OmnigentSource, path string, query url.Values) ([]byte, error) {
	base, err := url.Parse(src.URL)
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") || base.Host == "" || base.User != nil {
		return nil, fmt.Errorf("Omnigent: invalid server URL")
	}
	if src.Token == "" {
		return nil, fmt.Errorf("Omnigent: B9S_OMNIGENT_TOKEN is empty")
	}
	base.Path = strings.TrimRight(base.Path, "/") + path
	base.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("Omnigent: invalid request")
	}
	req.Header.Set("Authorization", "Bearer "+src.Token)
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Omnigent request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Omnigent request: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (16<<20)+1))
	if err != nil {
		return nil, fmt.Errorf("Omnigent response: %w", err)
	}
	if len(data) > 16<<20 {
		return nil, fmt.Errorf("Omnigent response: size limit reached")
	}
	return data, nil
}

// omnigentPages bounds both response size and the number of requests.
func omnigentPages(ctx context.Context, src OmnigentSource, path string, query url.Values, consume func(json.RawMessage) error) error {
	query.Set("limit", "1000")
	for page := 0; page < 20; page++ {
		data, err := omnigentGet(ctx, src, path, query)
		if err != nil {
			return err
		}
		var result struct {
			Data   []json.RawMessage `json:"data"`
			More   bool              `json:"has_more"`
			LastID string            `json:"last_id"`
		}
		err = json.Unmarshal(data, &result)
		if err != nil {
			return fmt.Errorf("Omnigent response: %w", err)
		}
		for _, raw := range result.Data {
			if err := consume(raw); err != nil {
				return err
			}
		}
		if !result.More {
			return nil
		}
		if result.LastID == "" || query.Get("after") == result.LastID {
			return fmt.Errorf("Omnigent response: invalid pagination cursor")
		}
		query.Set("after", result.LastID)
	}
	return fmt.Errorf("Omnigent response: page limit reached")
}

func readOmnigent(ctx context.Context, src OmnigentSource) ([]Session, map[string]*transcript, error) {
	var rows []omnigentSession
	err := omnigentPages(ctx, src, "/v1/sessions", url.Values{"kind": {"any"}, "order": {"asc"}}, func(raw json.RawMessage) error {
		var row omnigentSession
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("Omnigent session: %w", err)
		}
		rows = append(rows, row)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	parents := map[string]Session{}
	for _, row := range rows {
		if !strings.HasPrefix(row.Title, "lane: ") || row.Parent != "" {
			continue
		}
		project, task, ok := strings.Cut(strings.TrimPrefix(row.Title, "lane: "), "/")
		if ok && project != "" && task != "" {
			parent := Session{Project: project, TaskID: task, Role: "polly", HostID: row.HostID, Cwd: row.Workspace, Branch: row.Branch}
			parents[row.ID] = parent
		}
	}
	var sessions []Session
	transcripts := map[string]*transcript{}
	parentIDs := map[string]string{}
	for _, row := range rows {
		base, ok := parents[row.ID]
		if !ok {
			base, ok = parents[row.Parent]
		}
		if !ok || row.ID == "" {
			continue
		}
		base.ID, base.Name, base.Tool = "omnigent:"+row.ID, row.Title, ToolLane
		if row.Workspace != "" {
			base.Cwd = row.Workspace
		}
		if row.Branch != "" {
			base.Branch = row.Branch
		}
		if row.HostID != "" {
			base.HostID = row.HostID
		}
		base.Started, base.LastActivity = time.Unix(row.Created, 0), time.Unix(row.Updated, 0)
		if row.Parent != "" {
			base.Role = strings.SplitN(row.Title, ":", 2)[0]
		}
		switch row.Status {
		case "running":
			base.State = StateRunning
		case "waiting":
			base.State = StateWaiting
		case "failed":
			base.State = StateFailed
		default:
			base.State = StateDone
		}
		tr := newTranscript(ToolLane, "")
		tr.sess = base
		tr.taskFromBD = true
		prCalls := map[string]bool{}
		err := omnigentPages(ctx, src, "/v1/sessions/"+url.PathEscape(row.ID)+"/items", url.Values{"order": {"asc"}}, func(raw json.RawMessage) error {
			var item omnigentItem
			if err := json.Unmarshal(raw, &item); err != nil {
				return fmt.Errorf("Omnigent item: %w", err)
			}
			at := time.Unix(item.Created, 0)
			if item.Model != "" {
				tr.sess.Model = item.Model
			}
			if item.Type == "message" {
				if match := omnigentPR.FindStringSubmatch(codexText(item.Content)); match != nil {
					tr.sess.PullRequest = match[1]
				}
			}
			if item.Type == "function_call" {
				commands := codexCommands(item.Arguments)
				var args struct {
					Command string `json:"command"`
				}
				if json.Unmarshal([]byte(item.Arguments), &args) == nil && args.Command != "" {
					commands = append(commands, args.Command)
				}
				for _, command := range commands {
					if omnigentPRCommand.MatchString(strings.TrimSpace(command)) {
						prCalls[item.CallID] = true
					}
				}
			}
			if item.Type == "function_call_output" && prCalls[item.CallID] {
				value := strings.TrimSpace(codexText(item.Output))
				if omnigentPRURL.MatchString(value) {
					tr.sess.PullRequest = value
				}
				delete(prCalls, item.CallID)
			}
			if item.Type == "error" {
				kind := EventErr
				if item.Level == "info" {
					kind = EventCtx
				} else {
					tr.sess.Errors++
				}
				tr.emit(Event{Time: at, Kind: kind, Text: item.Message, Detail: item.Message})
			} else if item.IsMeta && item.Type == "message" {
				text := codexText(item.Content)
				tr.addSource("meta:"+string(raw), Source{Layer: LayerInstructions, Name: oneLine(text, 60), Scope: "session", Tokens: EstimateTokens(len(text)), LoadedAt: at})
				tr.emit(Event{Time: at, Kind: EventCtx, Text: text, Detail: text})
			} else {
				tr.codexItem(at, item.codexPayload)
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
		sessions = append(sessions, tr.sess)
		transcripts[base.ID] = tr
		parentIDs[base.ID] = row.Parent
	}
	for i := range sessions {
		if sessions[i].PullRequest != "" {
			continue
		}
		if parent := transcripts["omnigent:"+parentIDs[sessions[i].ID]]; parent != nil {
			sessions[i].PullRequest = parent.sess.PullRequest
			transcripts[sessions[i].ID].sess.PullRequest = parent.sess.PullRequest
		}
	}
	return sessions, transcripts, nil
}
