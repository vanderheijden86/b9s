package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestListPodsSelectsManagedRunnerHosts(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	script := `#!/bin/sh
case "$*" in
  *"app.kubernetes.io/managed-by=omnigent,omnigent.ai/role=sandbox-host"*) ;;
  *) exit 1 ;;
esac
printf '%s\n' '{"items":[{"metadata":{"name":"omnigent-managed-123","namespace":"omnigent","labels":{"app.kubernetes.io/managed-by":"omnigent","omnigent.ai/role":"sandbox-host","omnigent.ai/agent":"codex-polly-b9s"}},"status":{"phase":"Running"}}]}'
`
	if err := os.WriteFile(filepath.Join(dir, "kubectl"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := ListPods(ctx, PodSource{Namespace: "omnigent"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Role != "codex-polly-b9s" {
		t.Fatalf("pods = %+v", got)
	}
}

func TestListPodsReportsKubectlError(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "kubectl"), []byte("#!/bin/sh\nprintf 'connection refused\\n' >&2\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := ListPods(ctx, PodSource{})
	if err == nil || !strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("error = %v", err)
	}
}

func TestParsePods(t *testing.T) {
	data := []byte(`{"items":[{"metadata":{"name":"lane-abc","namespace":"lanes","creationTimestamp":"2026-11-15T08:00:00Z","labels":{"omnigent.ai/lane-stage":"implement","omnigent.ai/lane-project":"b9s","omnigent.ai/beads-task-id":"bd-ab12"}},"status":{"phase":"Running"}},{"metadata":{"name":"lane-def","namespace":"lanes","labels":{}},"status":{"phase":"Pending"}}]}`)
	got, err := ParsePods(data, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Project != "b9s" || got[0].Role != "implement" || got[0].TaskID != "bd-ab12" || got[0].State != StateRunning || got[0].Where.Kind != WherePod {
		t.Fatalf("pods = %+v", got)
	}
	if got[1].State != StatePending {
		t.Errorf("pending state = %s", got[1].State)
	}
}

func TestParsePodLog(t *testing.T) {
	ev := ParsePodLog("2026-11-15T08:00:00Z starting\n2026-11-15T08:00:01Z error: boom\n")
	if len(ev) != 2 || ev[1].Kind != EventErr || ev[0].Time.IsZero() {
		t.Fatalf("events = %+v", ev)
	}
}
