package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	iofs "io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/vanderheijden86/b9s/internal/agents"
	"github.com/vanderheijden86/b9s/internal/datasource"
	"github.com/vanderheijden86/b9s/pkg/config"
	"github.com/vanderheijden86/b9s/pkg/debug"
	"github.com/vanderheijden86/b9s/pkg/loader"
	"github.com/vanderheijden86/b9s/pkg/ui"
	"github.com/vanderheijden86/b9s/pkg/web"
)

const defaultWebListen = "127.0.0.1:7979"

func webAgentCollector(fleet config.FleetConfig) *agents.Collector {
	var opts agents.Options
	pods := fleet.Pods
	if pods.Enabled {
		opts.Pods = &agents.PodSource{Context: pods.Context, Namespace: pods.Namespace, Selector: pods.Selector}
	}
	if fleet.Omnigent.Enabled {
		opts.Omnigent = &agents.OmnigentSource{URL: fleet.Omnigent.URL, Token: os.Getenv("B9S_OMNIGENT_TOKEN")}
	}
	return agents.NewCollector(opts)
}

type webDoltDiscovery struct {
	mu       sync.Mutex
	root     string
	source   datasource.DataSource
	list     func(context.Context, datasource.DataSource) ([]string, error)
	readable map[string]bool
}

func (d *webDoltDiscovery) projects(projects []config.Project) []config.Project {
	d.mu.Lock()
	defer d.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	names, err := d.list(ctx, d.source)
	if err == nil {
		readable := make(map[string]bool, len(names))
		for _, name := range names {
			if !datasource.IsProjectDatabaseName(name) {
				continue
			}
			if checkoutErr := d.ensureCheckout(name); checkoutErr != nil {
				debug.Log("web: preparing discovery checkout for %s failed: %v", name, checkoutErr)
				continue
			}
			readable[name] = true
		}
		d.readable = readable
	}
	if err != nil {
		if datasource.ClassifyConnError(err) == datasource.ReachDenied {
			d.readable = map[string]bool{}
		}
		debug.Log("web: discovering Dolt projects failed: %v", err)
	}
	candidates := withCheckoutsUnder(projects, d.root)
	result := make([]config.Project, 0, len(candidates))
	for _, p := range candidates {
		database := d.managedDatabase(p)
		if database != "" && d.readable != nil && !d.readable[database] {
			continue
		}
		result = append(result, p)
	}
	return result
}

func (d *webDoltDiscovery) managedDatabase(p config.Project) string {
	if p.ResolvedPath() == "" {
		if p.Host == d.source.Path {
			return p.Database
		}
		return ""
	}
	if filepath.Dir(filepath.Clean(p.ResolvedPath())) != filepath.Clean(d.root) {
		return ""
	}
	sources, _ := datasource.DiscoverSources(datasource.DiscoveryOptions{
		BeadsDir: filepath.Join(p.ResolvedPath(), ".beads"), SkipWorktreeSources: true,
	})
	for _, source := range sources {
		if source.Type == datasource.SourceTypeDolt && source.Path == d.source.Path && source.User == d.source.User {
			return source.Database
		}
	}
	return ""
}

func (d *webDoltDiscovery) ensureCheckout(database string) error {
	dir := filepath.Join(d.root, database)
	metadata := filepath.Join(dir, ".beads", "metadata.json")
	if _, err := os.Stat(dir); err == nil {
		if d.managedDatabase(config.Project{Path: dir}) == database {
			return nil
		}
		return fmt.Errorf("discovery checkout %s already belongs to another project", dir)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("checking discovery checkout: %w", err)
	}
	host, portText, err := net.SplitHostPort(d.source.Path)
	if err != nil {
		return fmt.Errorf("reading discovery endpoint: %w", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return fmt.Errorf("reading discovery port: %w", err)
	}
	data, err := json.Marshal(struct {
		Database string `json:"database"`
		Backend  string `json:"backend"`
		Mode     string `json:"dolt_mode"`
		Host     string `json:"dolt_server_host"`
		Port     int    `json:"dolt_server_port"`
		User     string `json:"dolt_server_user"`
		Name     string `json:"dolt_database"`
	}{"dolt", "dolt", "server", host, port, d.source.User, database})
	if err != nil {
		return fmt.Errorf("encoding discovery metadata: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(metadata), 0o700); err != nil {
		return fmt.Errorf("creating discovery checkout: %w", err)
	}
	if err := os.WriteFile(metadata, data, 0o600); err != nil {
		return fmt.Errorf("writing discovery metadata: %w", err)
	}
	return nil
}

// webSecretPath holds the secret the pairing token derives from. It lives
// beside config.yaml so a paired phone stays paired across restarts.
func webSecretPath() string {
	return filepath.Join(config.ConfigDir(), "web-secret")
}

// runWeb is `b9s web`: it serves the mobile UI for the project b9s would open
// in this folder, until interrupted.
func runWeb(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("b9s web", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", defaultWebListen, "Address to serve on. Anything but loopback needs the pairing token")
	noToken := fs.Bool("no-token", false, "Serve without pairing (loopback addresses only)")
	newToken := fs.Bool("new-token", false, "Replace the pairing secret, which unpairs every browser")
	trustHeader := fs.String("trust-header", "", "Behind a login proxy: pair requests whose `header` names --owner, instead of a pairing link")
	owner := fs.String("owner", "", "The `email` --trust-header must carry")
	projectsRoot := fs.String("projects-root", "", "List every Beads checkout directly under `dir` in the project sheet, after the recent ones")
	discoverDolt := fs.Bool("discover-dolt", false, "Refresh readable Dolt databases on project-list requests, creating checkouts under --projects-root")
	filter := fs.String("filter", "", "Start the browser with this issue query applied")
	public := fs.Bool("public", false, "Serve this project to anyone, with no pairing, on any address. For a disposable demo only: visitors can write")
	banner := fs.String("banner", "", "Show this `text` in a thin strip above the board")
	bannerLink := fs.String("banner-link", "", "Link the banner to this http(s) `url`")
	devAssets := fs.String("dev-assets", "", "Serve the web UI from `dir` instead of the binary, and reload open browsers when it changes (loopback only; see make web-dev)")
	debugFlag := fs.Bool("debug", false, "Enable debug logging to .b9s/debug.log")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: b9s web [flags]")
		fmt.Fprintln(stderr, "\nServes the mobile web UI for the project in this folder.")
		fmt.Fprintln(stderr, "Open the printed pairing link once on each phone or browser.")
		fmt.Fprintln(stderr, "\nFlags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *debugFlag {
		cwd, _ := os.Getwd()
		if cleanup, err := debug.EnableFileLogging(cwd); err == nil {
			defer cleanup()
		}
	}

	if err := checkPublicFlags(fs, *public, *bannerLink); err != nil {
		fmt.Fprintf(stderr, "b9s web: %v\n", err)
		return 2
	}
	if *devAssets != "" {
		if !web.IsLoopbackAddr(*listen) {
			fmt.Fprintln(stderr, "b9s web: --dev-assets serves files from disk, so it listens on loopback only")
			return 2
		}
		if st, err := os.Stat(*devAssets); err != nil || !st.IsDir() {
			fmt.Fprintf(stderr, "b9s web: --dev-assets %s is not a directory\n", *devAssets)
			return 2
		}
	}
	if (*trustHeader == "") != (*owner == "") {
		fmt.Fprintln(stderr, "b9s web: --trust-header and --owner go together")
		return 2
	}
	if *discoverDolt && *projectsRoot == "" {
		fmt.Fprintln(stderr, "b9s web: --discover-dolt requires --projects-root")
		return 2
	}
	if *trustHeader != "" && *noToken {
		fmt.Fprintln(stderr, "b9s web: --trust-header cannot be combined with --no-token")
		return 2
	}

	var auth *web.Auth
	if !*noToken && !*public {
		secret, err := web.LoadOrCreateSecret(webSecretPath(), *newToken)
		if err != nil {
			fmt.Fprintf(stderr, "b9s web: pairing secret: %v\n", err)
			return 1
		}
		if *trustHeader != "" {
			auth, err = web.NewHeaderAuth(secret, *trustHeader, *owner)
		} else {
			auth, err = web.NewAuth(secret)
		}
		if err != nil {
			fmt.Fprintf(stderr, "b9s web: %v\n", err)
			return 1
		}
	}
	// A public server has no pairing by design, on whatever address it is given.
	if err := web.CheckListen(*listen, auth); err != nil && !*public {
		fmt.Fprintf(stderr, "b9s web: %v\n", err)
		return 2
	}

	appCfg, cfgErr := config.Load()
	if cfgErr != nil {
		appCfg = config.DefaultConfig()
	}
	applyMemoryLever(appCfg)
	startupBeadsDir, _ := loader.GetBeadsDir("")
	startupDir := filepath.Dir(startupBeadsDir)
	// Never fall back to another project: a server started in the wrong
	// folder must fail rather than serve other data to a phone.
	choice, err := chooseStartupProject(filepath.Base(startupDir), startupDir, &appCfg, false, datasource.OpenProject)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	startupUser := choice.Opened.Source.User
	if choice.Opened.DoltFailure != nil && choice.Opened.DoltFailure.User != "" {
		startupUser = choice.Opened.DoltFailure.User
	}
	var discovery *webDoltDiscovery
	if *discoverDolt {
		if choice.Opened.Source.Type != datasource.SourceTypeDolt {
			fmt.Fprintln(stderr, "b9s web: --discover-dolt requires a Dolt server startup project")
			return 2
		}
		root, err := filepath.Abs(*projectsRoot)
		if err != nil {
			fmt.Fprintf(stderr, "b9s web: projects root: %v\n", err)
			return 1
		}
		discovery = &webDoltDiscovery{root: root, source: choice.Opened.Source, list: datasource.ReadableProjectDatabases}
	}

	store := web.NewStore(appCfg.RefreshPollInterval())
	defer store.Close()
	if failure := store.Open(datasource.OpenTarget{Name: choice.Name, Dir: choice.Dir}, startupKey(choice.Name, choice.Dir)); failure != nil {
		fmt.Fprint(stderr, formatOpenFailure(failure))
		return 1
	}
	// A public server writes no config: it serves one fixed project.
	if cfgErr == nil && !*public {
		if recent, ok := config.RecentFromCheckout(choice.Name, choice.Dir); ok {
			rememberRecent(recent)
		}
	}

	srv, err := web.NewServer(web.Options{
		Assets:       devAssetsFS(*devAssets),
		Agents:       webAgentCollector(appCfg.Fleet),
		Store:        store,
		Writer:       ui.NewIssueWriter(),
		Auth:         auth,
		StartupUser:  startupUser,
		InitialQuery: *filter,
		Public:       *public,
		Banner:       *banner,
		BannerLink:   *bannerLink,
		Projects: func() []config.Project {
			cfg, err := config.Load()
			if err != nil {
				cfg = appCfg
			}
			projects := ui.HeaderProjects(cfg.RecentProjects, recentFromTarget(store.Target()))
			if discovery != nil {
				return discovery.projects(projects)
			}
			return withCheckoutsUnder(projects, *projectsRoot)
		},
		Opened: func(p config.Project) {
			if cfgErr == nil && !*public {
				rememberRecent(config.RecentProject{Name: p.Name, Database: p.Database, Host: p.Host, Path: p.Path})
			}
		},
	})
	if err != nil {
		fmt.Fprintf(stderr, "b9s web: %v\n", err)
		return 1
	}

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintf(stderr, "b9s web: %v\n", err)
		return 1
	}
	httpServer := &http.Server{Handler: srv, ReadHeaderTimeout: 10 * time.Second}
	if *public {
		fmt.Fprintf(stdout, "b9s web is serving %s publicly on %s\nAnyone who reaches this address can read and change it. Press Ctrl+C to stop.\n", choice.Name, ln.Addr())
	} else {
		printWebBanner(stdout, choice.Name, ln.Addr().String(), auth)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *devAssets != "" {
		go func() {
			if err := web.WatchAssets(ctx, *devAssets, 150*time.Millisecond, srv.AssetsChanged, nil); err != nil {
				fmt.Fprintf(stderr, "b9s web: watching %s stopped: %v\n", *devAssets, err)
			}
		}()
		fmt.Fprintf(stdout, "Serving the web UI from %s: open browsers reload when it changes.\n", *devAssets)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- httpServer.Serve(ln) }()
	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(stderr, "b9s web: %v\n", err)
			return 1
		}
	case <-ctx.Done():
	}
	// Open event streams never end by themselves, so shutdown is bounded.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx)
	return 0
}

// devAssetsFS is the --dev-assets directory, or nil for the embedded bundle.
func devAssetsFS(dir string) iofs.FS {
	if dir == "" {
		return nil
	}
	return os.DirFS(dir)
}

// checkPublicFlags rejects --public beside any flag about pairing or other
// projects, and a banner link that is not a web address.
func checkPublicFlags(fs *flag.FlagSet, public bool, bannerLink string) error {
	if bannerLink != "" && !strings.HasPrefix(bannerLink, "https://") && !strings.HasPrefix(bannerLink, "http://") {
		return fmt.Errorf("--banner-link must start with https:// or http://")
	}
	if !public {
		return nil
	}
	var conflict error
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "no-token", "new-token", "trust-header", "owner", "projects-root", "discover-dolt", "dev-assets":
			if conflict == nil {
				conflict = fmt.Errorf("--public cannot be combined with --%s", f.Name)
			}
		}
	})
	return conflict
}

// withCheckoutsUnder appends every Beads checkout directly under root that
// projects does not already hold, in name order. The recent list keeps at most
// nine projects, so a board serving every database a person may read needs
// this to reach the rest.
func withCheckoutsUnder(projects []config.Project, root string) []config.Project {
	if root == "" {
		return projects
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		debug.Log("web: reading projects root %s failed: %v", root, err)
		return projects
	}
	listed := make(map[string]bool, len(projects))
	for _, p := range projects {
		listed[p.ResolvedPath()] = true
	}
	for _, e := range entries {
		dir := filepath.Join(root, e.Name())
		if !e.IsDir() || listed[dir] {
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, ".beads")); err != nil || !info.IsDir() {
			continue
		}
		projects = append(projects, config.Project{Name: e.Name(), Path: dir})
	}
	return projects
}

// startupKey is the project key the header gives the startup checkout.
func startupKey(name, dir string) string {
	return ui.ProjectKey(config.Project{Name: name, Path: dir})
}

func rememberRecent(recent config.RecentProject) {
	cfg, err := config.Load()
	if err != nil {
		return
	}
	cfg.TouchRecent(recent)
	if !cfg.MarkOpened(recent, time.Now()) {
		return
	}
	if err := config.SaveRecentTo(config.ConfigPath(), cfg.RecentProjects, cfg.LockRecent); err != nil {
		debug.Log("web: saving recent projects failed: %v", err)
	}
}

// pairURL is the link a browser opens once to pair.
func pairURL(base string, auth *web.Auth) string {
	if auth == nil {
		return base + "/"
	}
	return base + "/pair?t=" + auth.PairToken()
}

func printWebBanner(w io.Writer, project, addr string, auth *web.Auth) {
	if auth.TrustsHeader() {
		fmt.Fprintf(w, "b9s web is serving %s on %s behind a login proxy\n", project, addr)
		fmt.Fprintln(w, "Only requests the proxy signed in as the owner are served.")
		return
	}
	host, port, _ := net.SplitHostPort(addr)
	local := "http://" + net.JoinHostPort(host, port)
	if host == "::" || host == "0.0.0.0" || host == "" {
		local = "http://" + net.JoinHostPort("localhost", port)
	}
	fmt.Fprintf(w, "b9s web is serving %s\n\n", project)
	fmt.Fprintf(w, "  This machine  %s\n", pairURL(local, auth))

	phone := ""
	if name := tailscaleDNSName(); name != "" {
		phone = pairURL("https://"+name, auth)
		if web.IsLoopbackAddr(addr) {
			fmt.Fprintf(w, "\n  Phone         run once:  tailscale serve --bg %s\n", port)
			fmt.Fprintf(w, "                then open: %s\n", phone)
		} else {
			phone = pairURL("http://"+net.JoinHostPort(name, port), auth)
			fmt.Fprintf(w, "  Phone         %s\n", phone)
		}
	}
	if auth != nil {
		fmt.Fprintln(w, "\n  The link pairs a browser for 90 days. b9s web --new-token unpairs them all.")
	}
	if phone != "" {
		printQR(w, phone)
	}
	fmt.Fprintln(w, "\nPress Ctrl+C to stop.")
}

// tailscaleDNSName is this machine's tailnet name, or "" without Tailscale.
func tailscaleDNSName() string {
	if os.Getenv("B9S_TEST_MODE") != "" {
		return ""
	}
	path, err := exec.LookPath("tailscale")
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "status", "--json").Output()
	if err != nil {
		return ""
	}
	var status struct {
		Self struct {
			DNSName string `json:"DNSName"`
		} `json:"Self"`
	}
	if json.Unmarshal(out, &status) != nil {
		return ""
	}
	return strings.TrimSuffix(status.Self.DNSName, ".")
}

// printQR draws url as a terminal QR code when qrencode is installed, so a
// phone camera can open it.
func printQR(w io.Writer, url string) {
	f, ok := w.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) || os.Getenv("B9S_TEST_MODE") != "" {
		return
	}
	path, err := exec.LookPath("qrencode")
	if err != nil {
		fmt.Fprintln(w, "  Install qrencode to show this link as a QR code.")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "-t", "ANSIUTF8", url).Output()
	if err == nil {
		fmt.Fprintf(w, "\n%s", out)
	}
}

// recentFromTarget is the open project in the identity the recent list uses,
// so the header finds its entry by database when that entry has no path.
// A checkout names its server in .beads/metadata.json, which is read again on
// each call because the open project changes when the browser switches.
func recentFromTarget(target datasource.OpenTarget) config.RecentProject {
	if target.Dolt != nil {
		return config.RecentProject{Name: target.Name, Path: target.Dir, Database: target.Dolt.Database, Host: target.Dolt.Path}
	}
	if recent, ok := config.RecentFromCheckout(target.Name, target.Dir); ok {
		return recent
	}
	return config.RecentProject{Name: target.Name, Path: target.Dir}
}
