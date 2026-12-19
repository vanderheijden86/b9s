package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const testNamespace = "b9s-bd-a5xi-2"

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func sampleFixture(t *testing.T, issues int, count string) string {
	t.Helper()
	dir := t.TempDir()
	var body strings.Builder
	for i := 0; i < issues; i++ {
		body.WriteString(`{"id":"bd-` + string(rune('a'+i)) + `","title":"t","status":"open","priority":2,"issue_type":"task"}` + "\n")
	}
	path := filepath.Join(dir, "b9s.jsonl")
	writeFile(t, path, body.String())
	writeFile(t, filepath.Join(dir, "b9s.count"), count)
	return path
}

func objectsByKind(t *testing.T, list []byte) map[string]map[string]any {
	t.Helper()
	var decoded struct {
		Kind  string           `json:"kind"`
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(list, &decoded); err != nil {
		t.Fatalf("rendered manifest is not JSON: %v", err)
	}
	if decoded.Kind != "List" {
		t.Fatalf("kind = %q, want List", decoded.Kind)
	}
	objects := map[string]map[string]any{}
	for _, item := range decoded.Items {
		meta := item["metadata"].(map[string]any)
		if meta["namespace"] != testNamespace {
			t.Fatalf("%v %v is not in %s", item["kind"], meta["name"], testNamespace)
		}
		objects[item["kind"].(string)+"/"+meta["name"].(string)] = item
	}
	return objects
}

func dig(t *testing.T, value any, path ...any) any {
	t.Helper()
	for _, step := range path {
		switch key := step.(type) {
		case string:
			m, ok := value.(map[string]any)
			if !ok {
				t.Fatalf("%v: not an object at %q", path, key)
			}
			value = m[key]
		case int:
			list, ok := value.([]any)
			if !ok || key >= len(list) {
				t.Fatalf("%v: no element %d", path, key)
			}
			value = list[key]
		}
	}
	return value
}

func TestNamespaceMustBeAB9sWorktreeNamespace(t *testing.T) {
	for _, ok := range []string{"b9s-bd-a5xi-2", "b9s-main", "b9s-x"} {
		if err := validateNamespace(ok); err != nil {
			t.Errorf("validateNamespace(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"", "default", "kube-system", "b9s-", "B9S-x", "b9s-a_b", "b9s-x-", "omnigent-sandboxes",
		"b9s-" + strings.Repeat("a", 60)} {
		if err := validateNamespace(bad); err == nil {
			t.Errorf("validateNamespace(%q) = nil, want an error", bad)
		}
	}
}

func TestFixtureMustMatchItsRecordedCount(t *testing.T) {
	if _, err := loadFixture(sampleFixture(t, 3, "3\n")); err != nil {
		t.Fatalf("matching fixture: %v", err)
	}
	if _, err := loadFixture(sampleFixture(t, 3, "4\n")); err == nil {
		t.Fatal("a fixture whose count file disagrees with its records loaded")
	}
	if _, err := loadFixture(sampleFixture(t, 0, "0\n")); err == nil {
		t.Fatal("an empty fixture loaded")
	}
}

func TestRealFixtureFitsAConfigMap(t *testing.T) {
	fixture, err := loadFixture(filepath.Join("..", "..", "tests", "testdata", "real", "b9s.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	// A ConfigMap holds at most 1 MiB; leave room for the other keys.
	if len(fixture.Gzip) > 768*1024 {
		t.Fatalf("compressed fixture is %d bytes", len(fixture.Gzip))
	}
}

func renderTest(t *testing.T) (map[string]map[string]any, fixture) {
	t.Helper()
	fx, err := loadFixture(sampleFixture(t, 3, "3\n"))
	if err != nil {
		t.Fatal(err)
	}
	body, err := render(config{Namespace: testNamespace, Image: "registry.local:5000/b9s-wt-dolt:ctx-abc"}, fx)
	if err != nil {
		t.Fatal(err)
	}
	return objectsByKind(t, body), fx
}

func TestFixtureConfigMapRoundTripsTheSnapshot(t *testing.T) {
	objects, fx := renderTest(t)
	cm := objects["ConfigMap/wt-dolt-fixture"]
	if cm == nil {
		t.Fatal("no fixture ConfigMap")
	}
	if got := dig(t, cm, "data", "count"); got != "3" {
		t.Fatalf("count = %v, want 3", got)
	}
	raw := dig(t, cm, "binaryData", "issues.jsonl.gz").(string)
	var decoded []byte
	if err := json.Unmarshal([]byte(`"`+raw+`"`), &decoded); err != nil {
		t.Fatal(err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(decoded))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(plain, fx.JSONL) {
		t.Fatal("decompressed fixture differs from the source file")
	}
}

func TestClientsPointAtTheNamespaceServiceNeverTheHost(t *testing.T) {
	objects, _ := renderTest(t)
	client := objects["ConfigMap/wt-dolt-client"]
	if client == nil {
		t.Fatal("no client ConfigMap")
	}
	host := "wt-dolt." + testNamespace + ".svc.cluster.local"
	want := map[string]string{
		"BEADS_DOLT_SERVER_HOST":     host,
		"BEADS_DOLT_SERVER_PORT":     "3306",
		"BEADS_DOLT_SERVER_USER":     "beads",
		"BEADS_DOLT_SERVER_DATABASE": "b9s",
		"B9S_TRUSTED_DOLT_ENDPOINTS": host + ":3306",
	}
	for key, value := range want {
		if got := dig(t, client, "data", key); got != value {
			t.Errorf("%s = %v, want %s", key, got, value)
		}
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(dig(t, client, "data", "metadata.json").(string)), &meta); err != nil {
		t.Fatal(err)
	}
	if meta["dolt_server_host"] != host || meta["dolt_server_port"] != float64(3306) ||
		meta["dolt_database"] != "b9s" || meta["dolt_mode"] != "server" || meta["dolt_server_user"] != "beads" {
		t.Fatalf("metadata.json = %v", meta)
	}
	encoded, _ := json.Marshal(client)
	for _, loopback := range []string{"127.0.0.1", "localhost", "::1"} {
		if strings.Contains(string(encoded), loopback) {
			t.Fatalf("client configuration names %s: %s", loopback, encoded)
		}
	}
}

func TestServerStorageIsEphemeral(t *testing.T) {
	objects, fx := renderTest(t)
	deploy := objects["Deployment/wt-dolt"]
	if deploy == nil {
		t.Fatal("no Deployment")
	}
	if got := dig(t, deploy, "spec", "strategy", "type"); got != "Recreate" {
		t.Fatalf("strategy = %v; two pods could seed at once", got)
	}
	if got := dig(t, deploy, "spec", "replicas"); got != float64(1) {
		t.Fatalf("replicas = %v", got)
	}
	pod := dig(t, deploy, "spec", "template").(map[string]any)
	if got := dig(t, pod, "metadata", "annotations", "b9s.dev/fixture-sha256"); got != fx.SHA256 {
		t.Fatalf("fixture annotation = %v, want %s", got, fx.SHA256)
	}
	for _, volume := range dig(t, pod, "spec", "volumes").([]any) {
		v := volume.(map[string]any)
		if _, ok := v["emptyDir"]; ok {
			continue
		}
		if _, ok := v["configMap"]; ok {
			continue
		}
		t.Fatalf("volume %v is neither emptyDir nor ConfigMap", v)
	}
	for kind := range objects {
		if strings.HasPrefix(kind, "PersistentVolumeClaim/") {
			t.Fatalf("rendered %s", kind)
		}
	}
	if got := dig(t, pod, "spec", "automountServiceAccountToken"); got != false {
		t.Fatalf("automountServiceAccountToken = %v", got)
	}
	container := dig(t, pod, "spec", "containers", 0).(map[string]any)
	if got := dig(t, container, "securityContext", "readOnlyRootFilesystem"); got != true {
		t.Fatalf("readOnlyRootFilesystem = %v", got)
	}
	if got := dig(t, pod, "spec", "securityContext", "runAsNonRoot"); got != true {
		t.Fatalf("runAsNonRoot = %v", got)
	}
	if got := dig(t, container, "image"); got != "registry.local:5000/b9s-wt-dolt:ctx-abc" {
		t.Fatalf("image = %v", got)
	}
}

func TestOnlyPodsInTheNamespaceReachTheServer(t *testing.T) {
	objects, _ := renderTest(t)
	policy := objects["NetworkPolicy/wt-dolt"]
	if policy == nil {
		t.Fatal("no NetworkPolicy")
	}
	types := dig(t, policy, "spec", "policyTypes").([]any)
	if len(types) != 2 {
		t.Fatalf("policyTypes = %v, want Ingress and Egress", types)
	}
	if egress := dig(t, policy, "spec", "egress"); egress != nil && len(egress.([]any)) != 0 {
		t.Fatalf("egress = %v; the server dials nothing", egress)
	}
	ingress := dig(t, policy, "spec", "ingress").([]any)
	if len(ingress) != 1 {
		t.Fatalf("ingress = %v", ingress)
	}
	peers := dig(t, ingress[0], "from").([]any)
	for _, peer := range peers {
		if _, ok := peer.(map[string]any)["namespaceSelector"]; ok {
			t.Fatalf("peer %v admits another namespace", peer)
		}
	}
	if got := dig(t, ingress[0], "ports", 0, "port"); got != float64(3306) {
		t.Fatalf("port = %v", got)
	}
}

// fakeKubectl records each invocation's argv and stdin, and fails the calls
// whose argv contains a configured substring.
func fakeKubectl(t *testing.T, failOn map[string]string) (string, func() []call) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls.jsonl")
	script := `#!/bin/sh
stdin=""
case "$*" in *" -f -"*|*"--filename=-"*) stdin=$(cat) ;; esac
python3 -I -c 'import json,sys; print(json.dumps({"argv":sys.argv[2:],"stdin":sys.argv[1]}))' "$stdin" "$@" >> "` + log + `"
`
	for needle, stderr := range failOn {
		script += `case "$*" in *"` + needle + `"*) echo '` + stderr + `' >&2; exit 1 ;; esac
`
	}
	path := filepath.Join(dir, "kubectl")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, func() []call {
		body, err := os.ReadFile(log)
		if err != nil {
			return nil
		}
		var calls []call
		for _, line := range strings.Split(strings.TrimSpace(string(body)), "\n") {
			var c call
			if err := json.Unmarshal([]byte(line), &c); err != nil {
				t.Fatal(err)
			}
			calls = append(calls, c)
		}
		return calls
	}
}

type call struct {
	Argv  []string `json:"argv"`
	Stdin string   `json:"stdin"`
}

func (c call) String() string { return strings.Join(c.Argv, " ") }

func testConfig(t *testing.T, kubectl string) config {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 records the fake kubectl's calls")
	}
	return config{
		Namespace:  testNamespace,
		Image:      "registry.local:5000/b9s-wt-dolt:ctx-abc",
		Kubectl:    kubectl,
		Kubeconfig: "/k/config",
		Context:    "preview",
		Fixture:    sampleFixture(t, 3, "3\n"),
		Timeout:    30 * time.Second,
	}
}

func assertScoped(t *testing.T, calls []call) {
	t.Helper()
	for _, c := range calls {
		joined := c.String()
		if !strings.Contains(joined, "--namespace "+testNamespace) {
			t.Errorf("call is not scoped to %s: %s", testNamespace, joined)
		}
		if !strings.Contains(joined, "--kubeconfig /k/config --context preview") {
			t.Errorf("call does not name the credential: %s", joined)
		}
		for _, forbidden := range []string{"--all-namespaces", " -A", "delete namespace", "delete ns"} {
			if strings.Contains(joined, forbidden) {
				t.Errorf("call contains %q: %s", forbidden, joined)
			}
		}
		for _, arg := range c.Argv {
			if strings.Contains(arg, "BEADS_DOLT_PASSWORD=") {
				t.Errorf("password on argv: %s", joined)
			}
		}
	}
}

func TestUpCreatesThePasswordAppliesAndWaits(t *testing.T) {
	kubectl, calls := fakeKubectl(t, nil)
	if err := up(context.Background(), testConfig(t, kubectl)); err != nil {
		t.Fatal(err)
	}
	got := calls()
	assertScoped(t, got)
	if len(got) != 3 {
		t.Fatalf("calls = %v", got)
	}
	if !strings.Contains(got[0].String(), "create -f -") || !strings.Contains(got[0].Stdin, `"name":"wt-dolt-password"`) {
		t.Fatalf("first call does not create the password Secret: %s", got[0])
	}
	if !strings.Contains(got[1].String(), "apply --server-side --field-manager b9s-wt-dolt --force-conflicts -f -") ||
		!strings.Contains(got[1].Stdin, `"Deployment"`) || strings.Contains(got[1].Stdin, `"Secret"`) {
		t.Fatalf("second call does not apply the workload: %s", got[1])
	}
	if !strings.Contains(got[2].String(), "rollout status deployment/wt-dolt --timeout 30s") {
		t.Fatalf("third call does not wait for the seed: %s", got[2])
	}
}

func TestUpKeepsAnExistingPassword(t *testing.T) {
	kubectl, calls := fakeKubectl(t, map[string]string{"create -f -": `Error from server (AlreadyExists): secrets "wt-dolt-password" already exists`})
	if err := up(context.Background(), testConfig(t, kubectl)); err != nil {
		t.Fatal(err)
	}
	if n := len(calls()); n != 3 {
		t.Fatalf("calls = %d, want create, apply and rollout", n)
	}
}

func TestUpStopsWhenThePasswordCannotBeCreated(t *testing.T) {
	kubectl, calls := fakeKubectl(t, map[string]string{"create -f -": `Error from server (Forbidden): secrets is forbidden`})
	if err := up(context.Background(), testConfig(t, kubectl)); err == nil {
		t.Fatal("up succeeded without a password Secret")
	}
	if n := len(calls()); n != 1 {
		t.Fatalf("calls = %d, want only the failed create", n)
	}
}

func TestUpReportsASeedThatNeverBecomesReady(t *testing.T) {
	kubectl, _ := fakeKubectl(t, map[string]string{"rollout status": "error: timed out waiting for the condition"})
	if err := up(context.Background(), testConfig(t, kubectl)); err == nil {
		t.Fatal("up succeeded although the rollout timed out")
	}
}

func TestResetReplacesThePodAndWaitsForTheReseed(t *testing.T) {
	kubectl, calls := fakeKubectl(t, nil)
	if err := reset(context.Background(), testConfig(t, kubectl)); err != nil {
		t.Fatal(err)
	}
	got := calls()
	assertScoped(t, got)
	var steps []string
	for _, c := range got {
		steps = append(steps, c.String())
	}
	joined := strings.Join(steps, "\n")
	restart := strings.Index(joined, "rollout restart deployment/wt-dolt")
	wait := strings.LastIndex(joined, "rollout status deployment/wt-dolt")
	if restart < 0 || wait < restart {
		t.Fatalf("reset does not restart and then wait:\n%s", joined)
	}
}

func TestDownDeletesOnlyTheServerObjects(t *testing.T) {
	kubectl, calls := fakeKubectl(t, nil)
	cfg := testConfig(t, kubectl)
	if err := down(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	got := calls()
	assertScoped(t, got)
	joined := ""
	for _, c := range got {
		joined += c.String() + "\n"
	}
	for _, object := range []string{"deployment/wt-dolt", "service/wt-dolt", "networkpolicy/wt-dolt",
		"configmap/wt-dolt-fixture", "configmap/wt-dolt-client", "secret/wt-dolt-password"} {
		if !strings.Contains(joined, object) {
			t.Errorf("down does not delete %s:\n%s", object, joined)
		}
	}
	if !strings.Contains(joined, "--ignore-not-found") || !strings.Contains(joined, "wait --for=delete pod -l app.kubernetes.io/name=b9s-dolt") {
		t.Fatalf("down is not idempotent or does not wait for the pod:\n%s", joined)
	}
}

func TestImageTagFollowsTheBuildContext(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Dockerfile"), "FROM scratch\n")
	writeFile(t, filepath.Join(dir, "wt-dolt-server"), "#!/bin/sh\n")
	first, err := contextTag(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := contextTag(dir)
	writeFile(t, filepath.Join(dir, "wt-dolt-server"), "#!/bin/sh\nexit 0\n")
	changed, _ := contextTag(dir)
	if first != again || first == changed || !strings.HasPrefix(first, "ctx-") {
		t.Fatalf("tags %s, %s, %s", first, again, changed)
	}
}

// serverStubs puts fake dolt and bd executables on PATH. The fake server
// answers every query, reports `count` rows in the issues table, and logs
// each argv so a test can check the password never appears there.
func serverStubs(t *testing.T, count string) (dir, argvLog string) {
	t.Helper()
	dir = t.TempDir()
	argvLog = filepath.Join(dir, "argv.log")
	writeFile(t, filepath.Join(dir, "bin", "dolt"), `#!/bin/sh
echo "dolt $*" >> "`+argvLog+`"
case "$*" in
  *sql-server*) trap 'exit 0' TERM; while :; do sleep 0.1; done ;;
  config*) exit 0 ;;
esac
input=$(cat)
case "$input" in
  *"COUNT(*)"*) printf 'COUNT(*)\n%s\n' "`+count+`" ;;
esac
`)
	writeFile(t, filepath.Join(dir, "bin", "bd"), `#!/bin/sh
echo "bd $*" >> "`+argvLog+`"
test -s .beads/issues.jsonl || { echo "no fixture in $PWD" >&2; exit 1; }
`)
	for _, name := range []string{"dolt", "bd"} {
		if err := os.Chmod(filepath.Join(dir, "bin", name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	w.Write([]byte("{\"id\":\"bd-a\"}\n{\"id\":\"bd-b\"}\n"))
	w.Close()
	writeFile(t, filepath.Join(dir, "fixture", "issues.jsonl.gz"), gz.String())
	writeFile(t, filepath.Join(dir, "fixture", "count"), "2")
	return dir, argvLog
}

func startServer(t *testing.T, dir string) (*exec.Cmd, *bytes.Buffer) {
	t.Helper()
	cmd := exec.Command("sh", filepath.Join("image", "wt-dolt-server"))
	cmd.Env = []string{
		"PATH=" + filepath.Join(dir, "bin") + ":/usr/bin:/bin",
		"HOME=" + filepath.Join(dir, "home"),
		"WT_DOLT_DATABASE=b9s", "WT_DOLT_PREFIX=bd", "WT_DOLT_USER=beads", "WT_DOLT_PORT=3306",
		"WT_DOLT_PASSWORD=0123abcd",
		"WT_DOLT_DATA=" + filepath.Join(dir, "data"),
		"WT_DOLT_FIXTURE=" + filepath.Join(dir, "fixture"),
		"WT_DOLT_SEED=" + filepath.Join(dir, "seed"),
		"WT_DOLT_READY=" + filepath.Join(dir, "ready"),
	}
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	// The script starts a background server; killing only the shell would
	// leave that child running after a failed test.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	return cmd, &output
}

func waitFor(t *testing.T, deadline time.Duration, condition func() bool) bool {
	t.Helper()
	for end := time.Now().Add(deadline); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if condition() {
			return true
		}
	}
	return false
}

func TestServerBecomesReadyOnlyAfterTheCountMatches(t *testing.T) {
	dir, argvLog := serverStubs(t, "2")
	cmd, output := startServer(t, dir)
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	ready := filepath.Join(dir, "ready")
	if !waitFor(t, 10*time.Second, func() bool { _, err := os.Stat(ready); return err == nil }) {
		cmd.Process.Kill()
		t.Fatalf("no ready marker:\n%s", output)
	}
	if body, _ := os.ReadFile(ready); strings.TrimSpace(string(body)) != "2" {
		t.Fatalf("ready marker = %q", body)
	}
	cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		cmd.Process.Kill()
		t.Fatal("server did not stop on SIGTERM")
	}
	argv, _ := os.ReadFile(argvLog)
	if strings.Contains(string(argv), "0123abcd") {
		t.Fatalf("password on argv:\n%s", argv)
	}
	if !strings.Contains(string(argv), "bd init --server --external --server-host 127.0.0.1") ||
		!strings.Contains(string(argv), "--from-jsonl") {
		t.Fatalf("bd init was not run against the pod's own server:\n%s", argv)
	}
}

func TestServerRefusesAnIncompleteImport(t *testing.T) {
	dir, _ := serverStubs(t, "1")
	cmd, output := startServer(t, dir)
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	select {
	case err := <-exited:
		if err == nil {
			t.Fatalf("server accepted 1 of 2 issues:\n%s", output)
		}
	case <-time.After(10 * time.Second):
		cmd.Process.Kill()
		t.Fatalf("server kept running after an incomplete import:\n%s", output)
	}
	if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
		t.Fatal("ready marker written for an incomplete import")
	}
	if !strings.Contains(output.String(), "imported 1 issues, fixture records 2") {
		t.Fatalf("output does not name the mismatch:\n%s", output)
	}
}

func TestServerRefusesAPartialSeedAfterARestart(t *testing.T) {
	dir, _ := serverStubs(t, "2")
	writeFile(t, filepath.Join(dir, "data", "b9s", "leftover"), "x")
	cmd, output := startServer(t, dir)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(output.String(), "partial seed") {
			t.Fatalf("err = %v, output:\n%s", err, output)
		}
	case <-time.After(10 * time.Second):
		cmd.Process.Kill()
		t.Fatal("server started on a partial seed")
	}
}

// A pod stuck on a partial seed never becomes ready, so a reset that waits
// for readiness before replacing it can never recover the server.
func TestResetReplacesAFailedPodBeforeWaiting(t *testing.T) {
	kubectl, calls := fakeKubectl(t, nil)
	marker := filepath.Join(t.TempDir(), "restarted")
	script, err := os.ReadFile(kubectl)
	if err != nil {
		t.Fatal(err)
	}
	stateful := strings.Replace(string(script), "#!/bin/sh\n", `#!/bin/sh
case "$*" in *"rollout restart"*) : > "`+marker+`" ;; esac
case "$*" in *"rollout status"*) test -f "`+marker+`" || { echo 'error: deployment "wt-dolt" exceeded its progress deadline' >&2; exit 1; } ;; esac
`, 1)
	if err := os.WriteFile(kubectl, []byte(stateful), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := reset(context.Background(), testConfig(t, kubectl)); err != nil {
		t.Fatalf("reset did not recover a pod that never became ready: %v\ncalls: %v", err, calls())
	}
	got := calls()
	assertScoped(t, got)
	restarted := false
	for _, c := range got {
		switch {
		case strings.Contains(c.String(), "rollout restart deployment/wt-dolt"):
			restarted = true
		case strings.Contains(c.String(), "rollout status") && !restarted:
			t.Fatalf("reset waited before replacing the pod: %v", got)
		}
	}
	if !restarted {
		t.Fatalf("reset never replaced the pod: %v", got)
	}
}
