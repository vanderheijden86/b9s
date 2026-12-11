package agents

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOmnigentSessionsAndContext(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/sessions":
			fmt.Fprint(w, `{"data":[{"id":"parent","title":"lane: b9s/bd-m5js.24","agent_name":"polly","status":"running","created_at":1760000000,"updated_at":1760000001},{"id":"child","parent_session_id":"parent","title":"implementer:work","status":"running","created_at":1760000002,"updated_at":1760000003}],"has_more":false}`)
		case "/v1/sessions/parent/items":
			fmt.Fprint(w, `{"data":[],"has_more":false}`)
		case "/v1/sessions/child/items":
			fmt.Fprint(w, `{"data":[{"type":"message","role":"user","created_at":1760000002,"content":[{"type":"input_text","text":"You are the implementer. Work on bd-m5js.24 [m5js.24]"}]},{"type":"function_call","call_id":"c1","name":"shell","arguments":"{\"cmd\":\"cat /work/file.go\"}","created_at":1760000003},{"type":"function_call_output","call_id":"c1","output":"file content","created_at":1760000004}],"has_more":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	sessions, transcripts, err := readOmnigent(context.Background(), OmnigentSource{URL: server.URL, Token: "test-token"})
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 2 || sessions[1].TaskID != "bd-m5js.24" || sessions[1].Project != "b9s" || sessions[1].Tools != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	tr := transcripts["omnigent:child"]
	if tr == nil || len(tr.events) != 3 || !strings.Contains(fmt.Sprint(tr.sourceList()), "/work/file.go") {
		t.Fatalf("transcript = %+v", tr)
	}
}

func TestOmnigentUnauthorizedIsVisible(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "denied", http.StatusUnauthorized)
	}))
	defer server.Close()
	_, _, err := readOmnigent(context.Background(), OmnigentSource{URL: server.URL, Token: "secret"})
	if err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error = %v", err)
	}
}

func TestCollectorExposesOmnigentEventsAndContext(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/sessions" {
			fmt.Fprint(w, `{"data":[{"id":"parent","title":"lane: b9s/bd-m5js.24","status":"running","created_at":1760000000,"updated_at":1760000001}],"has_more":false}`)
			return
		}
		fmt.Fprint(w, `{"data":[{"type":"message","role":"user","created_at":1760000002,"content":[{"type":"input_text","text":"Work on bd-m5js.24"}]}],"has_more":false}`)
	}))
	defer server.Close()
	c := NewCollector(Options{Home: t.TempDir(), Omnigent: &OmnigentSource{URL: server.URL, Token: "test"}, Panes: func(context.Context) []Pane { return nil }})
	snap := c.Scan(context.Background())
	if len(snap.Sessions) != 1 || snap.PodError != "" {
		t.Fatalf("snapshot = %+v", snap)
	}
	events, err := c.Events(context.Background(), "omnigent:parent")
	if err != nil || len(events) != 1 || events[0].Kind != EventTask {
		t.Fatalf("events = %+v, error = %v", events, err)
	}
	report, ok := c.Context("omnigent:parent")
	if !ok || len(report.Sources) == 0 || report.Sources[0].Layer != LayerTask {
		t.Fatalf("context = %+v, found = %v", report, ok)
	}
}

func TestOmnigentErrorItemCountsAsError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/sessions" {
			fmt.Fprint(w, `{"data":[{"id":"parent","title":"lane: b9s/bd-m5js.24","status":"failed","created_at":1760000000,"updated_at":1760000001}],"has_more":false}`)
			return
		}
		fmt.Fprint(w, `{"data":[{"type":"error","source":"tool","code":"failed","message":"tool failed","created_at":1760000002}],"has_more":false}`)
	}))
	defer server.Close()
	sessions, transcripts, err := readOmnigent(context.Background(), OmnigentSource{URL: server.URL, Token: "test"})
	if err != nil || len(sessions) != 1 || sessions[0].Errors != 1 || len(transcripts["omnigent:parent"].events) != 1 {
		t.Fatalf("sessions = %+v, error = %v", sessions, err)
	}
}

func TestOmnigentAssociatesPullRequestWithLaneSessions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/sessions":
			fmt.Fprint(w, `{"data":[{"id":"parent","title":"lane: b9s/bd-m5js.24","status":"running"},{"id":"child","parent_session_id":"parent","title":"reviewer:work","status":"running"}],"has_more":false}`)
		case "/v1/sessions/parent/items":
			fmt.Fprint(w, `{"data":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Pull request: https://github.com/example/project/pull/42"}],"created_at":1760000001}],"has_more":false}`)
		default:
			fmt.Fprint(w, `{"data":[],"has_more":false}`)
		}
	}))
	defer server.Close()
	sessions, _, err := readOmnigent(context.Background(), OmnigentSource{URL: server.URL, Token: "test"})
	if err != nil || len(sessions) != 2 || sessions[0].PullRequest != "https://github.com/example/project/pull/42" || sessions[1].PullRequest != sessions[0].PullRequest {
		t.Fatalf("sessions = %+v, error = %v", sessions, err)
	}
}

func TestOmnigentReadsPullRequestFromGhOutput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/sessions" {
			fmt.Fprint(w, `{"data":[{"id":"parent","title":"lane: b9s/bd-m5js.24","status":"running"}],"has_more":false}`)
			return
		}
		fmt.Fprint(w, `{"data":[{"type":"function_call","call_id":"c","name":"shell","arguments":"{\"command\":\"gh pr create\"}"},{"type":"function_call_output","call_id":"c","output":"https://github.com/example/project/pull/42\n"}],"has_more":false}`)
	}))
	defer server.Close()
	sessions, _, err := readOmnigent(context.Background(), OmnigentSource{URL: server.URL, Token: "test"})
	if err != nil || len(sessions) != 1 || sessions[0].PullRequest != "https://github.com/example/project/pull/42" {
		t.Fatalf("sessions = %+v, error = %v", sessions, err)
	}
}
