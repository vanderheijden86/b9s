package control

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// shortDir returns a directory whose socket paths fit the 104-byte limit on
// macOS, which t.TempDir under /var/folders can exceed.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "b9sctl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func TestServeRegistersTheInstanceAndDeliversABranchRequest(t *testing.T) {
	dir := shortDir(t)
	got := make(chan Request, 1)
	srv, err := Serve(dir, Instance{PID: os.Getpid(), TmuxPane: "%7", Cwd: "/work"}, func(r Request) error {
		got <- r
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("state dir mode = %v, %v; want 0700", info.Mode().Perm(), err)
	}
	instances, err := List(dir)
	if err != nil || len(instances) != 1 || instances[0].TmuxPane != "%7" {
		t.Fatalf("List = %+v, %v; want the one registered instance", instances, err)
	}

	if err := Send(instances[0], Request{Verb: VerbBranch, ID: "bd-abc"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	select {
	case r := <-got:
		if r.Verb != VerbBranch || r.ID != "bd-abc" {
			t.Fatalf("handler got %+v", r)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("handler never received the request")
	}
}

func TestServeRejectsAnUnknownVerb(t *testing.T) {
	dir := shortDir(t)
	srv, err := Serve(dir, Instance{PID: os.Getpid()}, func(Request) error {
		t.Error("handler called for an unknown verb")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	instances, _ := List(dir)

	err = Send(instances[0], Request{Verb: "keys", ID: "q"})
	if err == nil || !strings.Contains(err.Error(), "unknown verb") {
		t.Fatalf("Send(unknown verb) = %v, want an unknown verb error", err)
	}
}

func TestCloseRemovesTheSocketAndRegistration(t *testing.T) {
	dir := shortDir(t)
	srv, err := Serve(dir, Instance{PID: os.Getpid()}, func(Request) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	srv.Close()

	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("Close left %d files behind", len(entries))
	}
}

func TestListDropsRegistrationsOfDeadProcesses(t *testing.T) {
	dir := shortDir(t)
	outside := leaveClosedSocket(t, filepath.Join(shortDir(t), "stale.sock"))
	stale := filepath.Join(dir, "999999.json")
	writeRegistration(t, stale, Instance{PID: 999999, Socket: outside})

	instances, err := List(dir)
	if err != nil || len(instances) != 0 {
		t.Fatalf("List = %+v, %v; want no live instances", instances, err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale registration still present: stat error = %v", err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside socket was not preserved: %v", err)
	}
}

func leaveClosedSocket(t *testing.T, path string) string {
	t.Helper()
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeRegistration(t *testing.T, path string, inst Instance) {
	t.Helper()
	data, err := json.Marshal(inst)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestListRemovesStaleRegistrationForALivePID(t *testing.T) {
	dir := shortDir(t)
	socket := leaveClosedSocket(t, filepath.Join(dir, "stale.sock"))
	stale := filepath.Join(dir, "stale.json")
	writeRegistration(t, stale, Instance{PID: os.Getpid(), Socket: socket})

	instances, err := List(dir)
	if err != nil || len(instances) != 0 {
		t.Errorf("List = %+v, %v; want no live instances", instances, err)
	}
	for _, path := range []string{stale, socket} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("stale path %s still present: stat error = %v", path, err)
		}
	}
}

func TestListRemovesRefusedLegacyRelativeSocket(t *testing.T) {
	dir := shortDir(t)
	pid := os.Getpid()
	base := strconv.Itoa(pid)
	socket := leaveClosedSocket(t, filepath.Join(dir, base+".sock"))
	registration := filepath.Join(dir, base+".json")
	writeRegistration(t, registration, Instance{PID: pid, Socket: filepath.Join("..", "registry", base+".sock")})

	instances, err := List(dir)
	if err != nil || len(instances) != 0 {
		t.Fatalf("List = %+v, %v; want no instances", instances, err)
	}
	for _, path := range []string{registration, socket} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("stale path %s remains: lstat error = %v", path, err)
		}
	}
}

func longRegistryWithShortAlias(t *testing.T) (dir, alias string) {
	t.Helper()
	root := shortDir(t)
	dir = filepath.Join(root, strings.Repeat("d", 110))
	alias = filepath.Join(root, "registry")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	return dir, alias
}

func TestServeBindsThroughShortRegistryAlias(t *testing.T) {
	dir, alias := longRegistryWithShortAlias(t)
	pid := os.Getpid()
	server, err := Serve(alias, Instance{PID: pid}, func(Request) error { return nil })
	if err != nil {
		t.Fatalf("Serve through a short alias: %v", err)
	}
	defer server.Close()

	instances, err := List(alias)
	if err != nil || len(instances) != 1 {
		t.Fatalf("List through a short alias = %+v, %v; want one listener", instances, err)
	}
	if err := Send(instances[0], Request{Verb: VerbBranch}); err != nil {
		t.Fatalf("Send through a short alias: %v", err)
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{".sock", ".json"} {
		path := filepath.Join(dir, strconv.Itoa(pid)+ext)
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("path %s remains after Close: lstat error = %v", path, err)
		}
	}
}

func TestListDialsRecordedShortAliasFromCanonicalRegistry(t *testing.T) {
	dir, alias := longRegistryWithShortAlias(t)
	pid := os.Getpid()
	base := strconv.Itoa(pid)
	socket := filepath.Join(alias, base+".sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	writeRegistration(t, filepath.Join(dir, base+".json"), Instance{PID: pid, Socket: socket})

	instances, err := List(dir)
	if err != nil || len(instances) != 1 || instances[0].Socket != socket {
		t.Fatalf("List = %+v, %v; want one listener at %s", instances, err, socket)
	}
}

func TestListKeepsListenerWhenProbeIsInconclusive(t *testing.T) {
	dir := shortDir(t)
	server, err := Serve(dir, Instance{PID: os.Getpid()}, func(Request) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	instances, err := list(dir, func(string, string, time.Duration) (net.Conn, error) {
		return nil, os.ErrDeadlineExceeded
	})
	if err != nil || len(instances) != 1 {
		t.Fatalf("List after probe timeout = %+v, %v; want one listener", instances, err)
	}
	if err := Send(instances[0], Request{Verb: VerbBranch}); err != nil {
		t.Fatalf("Send after probe timeout: %v", err)
	}
	if _, err := os.Lstat(server.regPath); err != nil {
		t.Errorf("registration after probe timeout: %v", err)
	}
}

func TestListCleanupDoesNotRemoveAConcurrentReplacement(t *testing.T) {
	dir := shortDir(t)
	inst := Instance{PID: os.Getpid()}
	base := strconv.Itoa(inst.PID)
	socket := leaveClosedSocket(t, filepath.Join(dir, base+".sock"))
	writeRegistration(t, filepath.Join(dir, base+".json"), Instance{PID: inst.PID, Socket: socket})

	probed := make(chan error, 1)
	resume := make(chan struct{})
	released := false
	defer func() {
		if !released {
			close(resume)
		}
	}()
	listed := make(chan error, 1)
	go func() {
		_, err := list(dir, func(network, address string, timeout time.Duration) (net.Conn, error) {
			conn, err := net.DialTimeout(network, address, timeout)
			probed <- err
			<-resume
			return conn, err
		})
		listed <- err
	}()
	select {
	case err := <-probed:
		if err == nil {
			t.Fatal("expected the stale socket probe to fail")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("List did not probe")
	}

	type serveResult struct {
		server *Server
		err    error
	}
	replacement := make(chan serveResult, 1)
	go func() {
		server, err := Serve(dir, inst, func(Request) error { return nil })
		replacement <- serveResult{server, err}
	}()
	var result serveResult
	startedEarly := false
	select {
	case result = <-replacement:
		startedEarly = true
	case <-time.After(200 * time.Millisecond):
	}
	close(resume)
	released = true
	select {
	case err := <-listed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("List did not finish")
	}
	if !startedEarly {
		select {
		case result = <-replacement:
		case <-time.After(3 * time.Second):
			t.Fatal("replacement Serve did not finish")
		}
	}
	if result.err != nil {
		t.Fatal(result.err)
	}
	defer result.server.Close()
	if err := Send(Instance{Socket: result.server.sockPath}, Request{Verb: VerbBranch}); err != nil {
		t.Errorf("replacement listener was lost after stale cleanup: %v", err)
	}
	if _, err := os.Stat(result.server.regPath); err != nil {
		t.Errorf("replacement registration was lost after stale cleanup: %v", err)
	}
	if startedEarly {
		t.Error("Serve replaced the registration before stale cleanup finished")
	}
}

func TestClosePreservesAReplacementRegistration(t *testing.T) {
	dir := shortDir(t)
	inst := Instance{PID: os.Getpid()}
	old, err := Serve(dir, inst, func(Request) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	replacement, err := Serve(dir, inst, func(Request) error { return nil })
	if err != nil {
		old.Close()
		t.Fatal(err)
	}
	defer replacement.Close()
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	instances, err := List(dir)
	if err != nil || len(instances) != 1 {
		t.Fatalf("List after closing the old listener = %+v, %v; want the replacement", instances, err)
	}
}

func TestListPreservesSocketBehindLexicalPathAlias(t *testing.T) {
	dir := shortDir(t)
	other := filepath.Join(shortDir(t), "child")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	server, err := Serve(dir, Instance{PID: os.Getpid()}, func(Request) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	raw := filepath.Join(dir, "link") + "/../" + filepath.Base(server.sockPath)
	writeRegistration(t, filepath.Join(dir, "stale.json"), Instance{PID: os.Getpid(), Socket: raw})
	if _, err := List(dir); err != nil {
		t.Fatal(err)
	}
	if err := Send(Instance{Socket: server.sockPath}, Request{Verb: VerbBranch}); err != nil {
		t.Fatalf("an invalid path removed the live socket: %v", err)
	}
}

func TestListFindsRegistrationsFromAnotherWorkingDirectory(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		name := "absolute"
		if legacy {
			name = "legacy relative"
		}
		t.Run(name, func(t *testing.T) {
			work := shortDir(t)
			dir := filepath.Join(work, "registry")
			writer := filepath.Join(work, "writer")
			reader := filepath.Join(work, "reader", "nested")
			for _, path := range []string{writer, reader} {
				if err := os.MkdirAll(path, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			t.Chdir(writer)
			relativeDir := filepath.Join("..", "registry")
			pid := os.Getpid()
			server, err := Serve(relativeDir, Instance{PID: pid}, func(Request) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { server.Close() })
			base := strconv.Itoa(pid)
			registration := filepath.Join(dir, base+".json")
			if legacy {
				writeRegistration(t, registration, Instance{PID: pid, Socket: filepath.Join(relativeDir, base+".sock")})
			}
			t.Chdir(reader)
			instances, err := List(dir)
			if err != nil || len(instances) != 1 || !filepath.IsAbs(instances[0].Socket) {
				t.Errorf("List from another working directory = %+v, %v; want an absolute endpoint", instances, err)
			} else if err := Send(instances[0], Request{Verb: VerbBranch}); err != nil {
				t.Errorf("discovered endpoint is unreachable: %v", err)
			}
			if _, err := os.Stat(registration); err != nil {
				t.Errorf("live registration was lost: %v", err)
			}
		})
	}
}

func TestPickChoosesTheOnlyListenerDespiteAStaleRegistration(t *testing.T) {
	dir := shortDir(t)
	srv, err := Serve(dir, Instance{PID: os.Getpid()}, func(Request) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	stale := filepath.Join(dir, "stale.json")
	writeRegistration(t, stale, Instance{PID: os.Getpid(), Socket: filepath.Join(dir, "missing.sock")})

	instances, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Pick(instances, nil, Selector{})
	if err != nil {
		t.Fatalf("Pick = %+v, %v; want the listening instance", got, err)
	}
	if err := Send(got, Request{Verb: VerbBranch}); err != nil {
		t.Fatalf("Pick returned an unreachable listener: %v", err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("registration for missing socket still present: stat error = %v", err)
	}
}

func TestPickChoosesTheInstanceInTheCallersTmuxWindow(t *testing.T) {
	instances := []Instance{
		{PID: 1, TmuxPane: "%10"},
		{PID: 2, TmuxPane: "%20"},
		{PID: 3},
	}
	windows := map[string]string{"%1": "@1", "%10": "@1", "%2": "@2", "%20": "@2", "%30": "@3"}

	tests := []struct {
		name    string
		sel     Selector
		wantPID int
		wantErr string
	}{
		{name: "explicit pane", sel: Selector{Pane: "%20", CallerPane: "%1"}, wantPID: 2},
		{name: "same window", sel: Selector{CallerPane: "%2"}, wantPID: 2},
		{name: "empty window", sel: Selector{CallerPane: "%30"}, wantErr: "no b9s in this tmux window"},
		{name: "unknown pane", sel: Selector{Pane: "%99"}, wantErr: "no b9s in pane %99"},
		{name: "outside tmux with several", sel: Selector{}, wantErr: "3 b9s instances"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Pick(instances, windows, tt.sel)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Pick err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got.PID != tt.wantPID {
				t.Fatalf("Pick = %+v, %v; want pid %d", got, err, tt.wantPID)
			}
		})
	}
}

func TestPickOutsideTmuxTakesTheOnlyInstance(t *testing.T) {
	got, err := Pick([]Instance{{PID: 5}}, nil, Selector{})
	if err != nil || got.PID != 5 {
		t.Fatalf("Pick = %+v, %v; want the only instance", got, err)
	}
}

func TestPickRejectsTwoInstancesInOneWindow(t *testing.T) {
	instances := []Instance{{PID: 1, TmuxPane: "%10"}, {PID: 2, TmuxPane: "%11"}}
	windows := map[string]string{"%1": "@1", "%10": "@1", "%11": "@1"}
	_, err := Pick(instances, windows, Selector{CallerPane: "%1"})
	if err == nil || !strings.Contains(err.Error(), "--pane") {
		t.Fatalf("Pick err = %v, want a hint to pass --pane", err)
	}
}

func TestParseTmuxPanesMapsPanesToWindows(t *testing.T) {
	got := parseTmuxPanes("%1 @3\n%12 @3\n\n%4 @9\n")
	if len(got) != 3 || got["%1"] != "@3" || got["%12"] != "@3" || got["%4"] != "@9" {
		t.Fatalf("parseTmuxPanes = %v", got)
	}
}
