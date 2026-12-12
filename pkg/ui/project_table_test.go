package ui

import (
	"bytes"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/go-sql-driver/mysql"

	"github.com/vanderheijden86/b9s/internal/datasource"
	"github.com/vanderheijden86/b9s/pkg/config"
)

func TestProjectStartupAuthentication(t *testing.T) {
	t.Setenv("BEADS_DOLT_PASSWORD", "test-password")
	for _, mode := range []struct {
		name         string
		passwordless bool
		authSize     byte
	}{
		{name: "proxy", passwordless: true, authSize: 0},
		{name: "password", authSize: 20},
	} {
		t.Run(mode.name, func(t *testing.T) {
			for _, view := range []string{"catalog", "recent_counts"} {
				t.Run(view, func(t *testing.T) {
					addr, authSize := mysqlLoginProbe(t)
					m := NewModel(nil, "").WithDoltSource(datasource.DataSource{
						Type: datasource.SourceTypeDolt, Path: addr, User: "startup",
						Passwordless: mode.passwordless,
					})
					if view == "catalog" {
						_, cmd := m.Update(OpenProjectTableMsg{})
						msg := cmd().(projectTableLoadedMsg)
						if got := datasource.ClassifyConnError(msg.err); got != datasource.ReachDenied {
							t.Fatalf("catalog: got %v, want the fixture's login refusal", msg.err)
						}
					} else {
						project := config.Project{Name: "other", Database: "other", Host: addr}
						m.allProjects = []config.Project{{Name: "startup"}, project}
						msg := m.projectCountsCmd()().(projectCountsLoadedMsg)
						if got := msg.reach[projectKey(project)]; got != datasource.ReachDenied {
							t.Fatalf("recent project reachability = %v, want the fixture's login refusal", got)
						}
					}
					select {
					case got := <-authSize:
						if got != mode.authSize {
							t.Errorf("MySQL authentication payload = %d bytes, want %d", got, mode.authSize)
						}
					case <-time.After(time.Second):
						t.Fatal("MySQL fixture did not receive a login from the startup user")
					}
				})
			}
		})
	}
}

// mysqlLoginProbe reads the driver's authentication response and rejects the
// login so neither command needs a running Dolt server or executes any SQL.
func mysqlLoginProbe(t *testing.T) (string, <-chan byte) {
	t.Helper()
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	if err := listener.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	authSize := make(chan byte, 1)
	go func() {
		conn, err := listener.AcceptTCP()
		if err != nil {
			return
		}
		defer conn.Close()
		if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
			return
		}
		writePacket := func(sequence byte, payload []byte) error {
			_, err := conn.Write(append([]byte{byte(len(payload)), 0, 0, sequence}, payload...))
			return err
		}
		// MySQL protocol 4.1 with the native password challenge.
		greeting := []byte("\x0a8.0.0\x00\x01\x00\x00\x0012345678\x00\x01\x82\x21\x02\x00\x00\x00\x00")
		greeting = append(greeting, make([]byte, 10)...)
		greeting = append(greeting, "abcdefghijkl\x00"...)
		if err := writePacket(0, greeting); err != nil {
			return
		}
		var header [4]byte
		if _, err := io.ReadFull(conn, header[:]); err != nil {
			return
		}
		size := int(header[0]) | int(header[1])<<8 | int(header[2])<<16
		if size < 32 || size > 4096 {
			return
		}
		login := make([]byte, size)
		if _, err := io.ReadFull(conn, login); err != nil {
			return
		}
		user, auth, _ := bytes.Cut(login[32:], []byte{0})
		if string(user) != "startup" || len(auth) == 0 {
			return
		}
		authSize <- auth[0]
		_ = writePacket(2, []byte("\xff\x15\x04#28000fixture login refusal"))
	}()
	return listener.Addr().String(), authSize
}

// projectTableModel is a sized model whose startup project connects to the
// shared server as bd_b9s, with b9s already the first recent project.
func projectTableModel(t *testing.T) (Model, string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	checkout := t.TempDir()
	if err := os.Mkdir(filepath.Join(checkout, ".beads"), 0o755); err != nil {
		t.Fatal(err)
	}
	metadata := `{"backend":"dolt","dolt_mode":"server","dolt_server_host":"127.0.0.1","dolt_server_port":3306,"dolt_server_user":"bd_b9s","dolt_database":"b9s"}`
	if err := os.WriteFile(filepath.Join(checkout, ".beads", "metadata.json"), []byte(metadata), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{RecentProjects: []config.RecentProject{
		{Name: "b9s", Database: "b9s", Host: "127.0.0.1:3306", Path: checkout},
	}}
	m := NewModel(nil, "").
		WithDoltFailure(&DoltFailure{Server: "127.0.0.1:3306", Database: "b9s", User: "bd_b9s"}).
		WithConfig(cfg, "b9s", checkout)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	return updated.(Model), checkout
}

func loadedProjectTable(t *testing.T, databases ...string) (Model, string) {
	t.Helper()
	m, checkout := projectTableModel(t)
	updated, _ := m.Update(OpenProjectTableMsg{})
	updated, _ = updated.(Model).Update(projectTableLoadedMsg{databases: databases})
	return updated.(Model), checkout
}

func TestOpenProjectTableStartsLoading(t *testing.T) {
	m, _ := projectTableModel(t)

	updated, cmd := m.Update(OpenProjectTableMsg{})
	m = updated.(Model)

	if !m.showProjectTable {
		t.Fatal("OpenProjectTableMsg did not show the project table")
	}
	if got := m.projectTable.State(); got != ProjectTableLoading {
		t.Errorf("table state = %v, want loading", got)
	}
	if cmd == nil {
		t.Error("opening the table must start loading the database list")
	}
}

func TestProjectTableListsDatabasesAndMarksRecentOnes(t *testing.T) {
	m, _ := loadedProjectTable(t, "alpha", "b9s")

	if got := m.projectTable.State(); got != ProjectTableLoaded {
		t.Fatalf("table state = %v, want loaded", got)
	}
	view := stripANSI(m.View())
	for _, want := range []string{"alpha", "b9s", "<1>"} {
		if !strings.Contains(view, want) {
			t.Errorf("project table view lacks %q:\n%s", want, view)
		}
	}
}

func TestProjectTableShowsWhyLoadingFailed(t *testing.T) {
	m, _ := projectTableModel(t)
	updated, _ := m.Update(OpenProjectTableMsg{})

	updated, _ = updated.(Model).Update(projectTableLoadedMsg{err: &mysql.MySQLError{Number: 1045, Message: "Access denied"}})
	m = updated.(Model)

	if got := m.projectTable.State(); got != ProjectTableFailed {
		t.Fatalf("table state = %v, want failed", got)
	}
	if view := stripANSI(m.View()); !strings.Contains(view, "access denied") {
		t.Errorf("failed project table does not say why:\n%s", view)
	}
}

func TestProjectTableEnterSwitchesToSelectedProject(t *testing.T) {
	m, _ := loadedProjectTable(t, "alpha", "b9s")

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)

	if m.showProjectTable {
		t.Error("Enter must close the project table")
	}
	if cmd == nil {
		t.Fatal("Enter produced no command")
	}
	switchMsg, ok := cmd().(SwitchProjectMsg)
	if !ok {
		t.Fatalf("Enter produced %T, want SwitchProjectMsg", cmd())
	}
	want := config.Project{Name: "alpha", Database: "alpha", Host: "127.0.0.1:3306"}
	if switchMsg.Project != want {
		t.Errorf("switch project = %+v, want %+v", switchMsg.Project, want)
	}
	if first := m.appConfig.RecentProjects[0]; first.Database == "alpha" {
		t.Errorf("alpha is already a recent project before it opened: %+v", m.appConfig.RecentProjects)
	}
}

// A project enters the recent list only once it has opened, so a database
// that fails to open never takes a number key.
func TestProjectTableProjectBecomesRecentOnceItOpens(t *testing.T) {
	m, _ := loadedProjectTable(t, "alpha", "b9s")
	// A closed port: applying the switch starts a Dolt watcher, which must not
	// reach a real server from a unit test.
	alpha := config.Project{Name: "alpha", Database: "alpha", Host: "127.0.0.1:1"}
	updated, _ := m.Update(SwitchProjectMsg{Project: alpha})
	m = updated.(Model)

	updated, _ = m.Update(projectOpenedMsg{generation: m.projectSwitch.generation, project: alpha})
	m = updated.(Model)

	if first := m.appConfig.RecentProjects[0]; first.Database != "alpha" {
		t.Errorf("first recent project = %+v, want alpha prepended", first)
	}
	saved, err := os.ReadFile(config.ConfigPath())
	if err != nil || !strings.Contains(string(saved), "alpha") {
		t.Errorf("recent list not saved with alpha (err=%v):\n%s", err, saved)
	}
}

func TestProjectTableEnterOnRecentProjectKeepsItsCheckout(t *testing.T) {
	m, checkout := loadedProjectTable(t, "alpha", "b9s")
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(Model)

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if cmd == nil {
		t.Fatal("Enter produced no command")
	}
	switchMsg, ok := cmd().(SwitchProjectMsg)
	if !ok {
		t.Fatalf("Enter produced %T, want SwitchProjectMsg", cmd())
	}
	if switchMsg.Project.Path != checkout {
		t.Errorf("switch path = %q, want the recent project's checkout %q", switchMsg.Project.Path, checkout)
	}
}

func TestProjectTableEscCloses(t *testing.T) {
	m, _ := loadedProjectTable(t, "alpha")

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)

	if m.showProjectTable {
		t.Error("Esc must close the project table")
	}
}

func TestStartupDoltHostSurvivesFailedConnectionAndSwitch(t *testing.T) {
	m, _ := projectTableModel(t)
	if m.startupDoltHost != "127.0.0.1:3306" {
		t.Fatalf("startup host = %q, want the failed connection's server", m.startupDoltHost)
	}

	updated, _ := m.Update(SwitchProjectMsg{Project: config.Project{Name: "other", Database: "other", Host: "127.0.0.1:1"}})
	m = updated.(Model)

	if m.startupDoltHost != "127.0.0.1:3306" {
		t.Errorf("startup host after a switch = %q, want it unchanged", m.startupDoltHost)
	}
}
