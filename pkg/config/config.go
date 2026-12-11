// Package config handles loading and saving b9s configuration.
//
// Configuration follows the XDG Base Directory specification:
//   - Config:  ~/.config/b9s/config.yaml
//   - Data:    ~/.local/share/b9s/ (themes, plugins)
//   - State:   ~/.local/state/b9s/ (recent projects, view state cache)
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vanderheijden86/b9s/pkg/clipboard"
	"gopkg.in/yaml.v3"
)

// Project is a project the header can switch to: a checkout at Path, or a Dolt
// database with no checkout.
type Project struct {
	Name string `yaml:"name"`
	Path string `yaml:"path"`
	// Database and Host identify a Dolt server project that has no checkout.
	Database string `yaml:"database,omitempty"`
	Host     string `yaml:"host,omitempty"`
}

// UIConfig holds UI preference settings.
type UIConfig struct {
	Mouse       bool              `yaml:"mouse"`                  // Capture the mouse for wheel scrolling
	Columns     map[string]string `yaml:"columns,omitempty"`      // auto, show or hide, keyed by column
	DefaultView string            `yaml:"default_view,omitempty"` // list, tree, board, split
	BoardEpics  string            `yaml:"board_epics,omitempty"`  // rail or rows; v switches at runtime
	SplitRatio  float64           `yaml:"split_ratio,omitempty"`  // Default split pane ratio (0.2-0.8)
	Headless    bool              `yaml:"headless,omitempty"`     // Compact header mode
	Sort        SortConfig        `yaml:"sort,omitempty"`         // Tree sort applied at startup
	DateOrder   DateOrder         `yaml:"date_order,omitempty"`   // auto, dmy or mdy for absolute dates
}

// SaveColumnPreference updates one preference without replacing unrelated
// settings or comments from another session's config.
func SaveColumnPreference(path, column, preference string) error {
	return savePreference(path, []string{"ui", "columns", column}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: preference})
}

// SaveMousePreference updates mouse capture without replacing unrelated
// settings or comments from another session's config.
func SaveMousePreference(path string, captured bool) error {
	return savePreference(path, []string{"ui", "mouse"}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: fmt.Sprint(captured)})
}

func savePreference(path string, keys []string, value *yaml.Node) error {
	if path == "" {
		return fmt.Errorf("cannot determine config directory")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("creating config directory: %w", err)
	}
	var doc yaml.Node
	data, err := os.ReadFile(path)
	if err == nil {
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return fmt.Errorf("parsing config: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("reading config: %w", err)
	}
	if len(doc.Content) == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	node := doc.Content[0]
	for _, key := range keys[:len(keys)-1] {
		if node.Kind != yaml.MappingNode {
			return fmt.Errorf("config parent of %s is not a mapping", key)
		}
		var child *yaml.Node
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				child = node.Content[i+1]
				break
			}
		}
		if child == nil {
			child = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			setMappingValue(node, key, child)
		}
		node = child
	}
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("%s is not a mapping", strings.Join(keys[:len(keys)-1], "."))
	}
	key := keys[len(keys)-1]
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			old := node.Content[i+1]
			value.HeadComment = old.HeadComment
			value.LineComment = old.LineComment
			value.FootComment = old.FootComment
			break
		}
	}
	setMappingValue(node, key, value)
	data, err = yaml.Marshal(&doc)
	if err != nil {
		return fmt.Errorf("marshaling config: %w", err)
	}
	return writeFileAtomic(path, data)
}

// SortConfig is the tree sort b9s starts with. The sort popup overrides it for
// the rest of the session and never writes the override back, so every start
// returns to this sort.
type SortConfig struct {
	Field     string `yaml:"field,omitempty"`     // One of SortFieldNames
	Direction string `yaml:"direction,omitempty"` // asc or desc; empty takes the field's natural direction
}

// sortFieldNames must stay in step with ui.SortField; the ui package tests that
// every name maps to a field, because ui imports config and not the reverse.
var sortFieldNames = []string{"priority", "created", "updated", "title", "status", "type", "deps", "deferred"}

// SortFieldNames returns the accepted ui.sort.field values.
func SortFieldNames() []string {
	return slices.Clone(sortFieldNames)
}

// UnmarshalYAML replaces the default sort as a whole: a file that names only a
// field must not inherit the default's direction, or `field: title` would sort Z-A.
func (s *SortConfig) UnmarshalYAML(node *yaml.Node) error {
	type plain SortConfig
	var decoded plain
	if err := node.Decode(&decoded); err != nil {
		return err
	}
	if decoded.Field != "" && !slices.Contains(sortFieldNames, decoded.Field) {
		return fmt.Errorf("invalid ui.sort.field %q: want one of %s", decoded.Field, strings.Join(sortFieldNames, ", "))
	}
	switch decoded.Direction {
	case "", "asc", "desc":
	default:
		return fmt.Errorf("invalid ui.sort.direction %q: want asc or desc", decoded.Direction)
	}
	*s = SortConfig(decoded)
	return nil
}

const (
	DefaultRefreshPollInterval = 500 * time.Millisecond
	// DefaultRefreshIdlePollInterval is the poll interval once nobody has
	// pressed a key for two minutes or the terminal has lost focus.
	DefaultRefreshIdlePollInterval = 5 * time.Second
	minimumRefreshPollInterval     = 100 * time.Millisecond
)

// RefreshInterval is a human-readable duration used in YAML configuration.
type RefreshInterval time.Duration

func (d *RefreshInterval) UnmarshalYAML(node *yaml.Node) error {
	parsed, err := time.ParseDuration(strings.TrimSpace(node.Value))
	if err != nil {
		return fmt.Errorf("invalid refresh poll interval %q: %w", node.Value, err)
	}
	if parsed < minimumRefreshPollInterval {
		return fmt.Errorf("refresh poll interval must be at least %s", minimumRefreshPollInterval)
	}
	*d = RefreshInterval(parsed)
	return nil
}

func (d RefreshInterval) MarshalYAML() (any, error) {
	return time.Duration(d).String(), nil
}

// RefreshConfig controls automatic data refresh behavior.
type RefreshConfig struct {
	PollInterval RefreshInterval `yaml:"poll_interval,omitempty"`
	// IdlePollInterval replaces PollInterval in the TUI while the user is
	// idle. After fifteen idle minutes the TUI polls every 30 seconds, or at
	// this interval when it is longer.
	IdlePollInterval RefreshInterval `yaml:"idle_poll_interval,omitempty"`
}

// ExperimentalConfig holds experimental feature flags.
type ExperimentalConfig struct {
	BackgroundMode *bool `yaml:"background_mode,omitempty"`
}

// Config is the top-level configuration for b9s.
type Config struct {
	Clipboard clipboard.Mode `yaml:"clipboard,omitempty"`
	// RecentProjects is newest first; see TouchRecent for the ordering rules.
	RecentProjects []RecentProject    `yaml:"recent_projects,omitempty"`
	LockRecent     bool               `yaml:"lock_recent,omitempty"`
	UI             UIConfig           `yaml:"ui,omitempty"`
	Refresh        RefreshConfig      `yaml:"refresh,omitempty"`
	Experimental   ExperimentalConfig `yaml:"experimental,omitempty"`
	// Memory set to "off" turns the Memory views off, like B9S_MEMORY=off.
	// Any other value leaves detection to decide.
	Memory string `yaml:"memory,omitempty"`
	// Attachments is nil when the project has not opted into attachments at
	// all, which is distinct from an AttachmentsConfig zero value: Load
	// never produces the latter, because a decoded section always has a
	// validated Backend.
	Attachments *AttachmentsConfig `yaml:"attachments,omitempty"`
	Fleet       FleetConfig        `yaml:"fleet,omitempty"`
}

// FleetConfig configures the agent fleet views (:agents, :xray, :pulse).
type FleetConfig struct {
	Pods     FleetPodsConfig     `yaml:"pods,omitempty"`
	Omnigent FleetOmnigentConfig `yaml:"omnigent,omitempty"`
}

// FleetOmnigentConfig enables the read-only Omnigent session API.
type FleetOmnigentConfig struct {
	Enabled bool   `yaml:"enabled,omitempty"`
	URL     string `yaml:"url,omitempty"`
}

// FleetPodsConfig adds Omnigent lane pods to the agent list. b9s runs only
// kubectl get and kubectl logs against this context.
type FleetPodsConfig struct {
	Enabled   bool   `yaml:"enabled,omitempty"`
	Context   string `yaml:"context,omitempty"`
	Namespace string `yaml:"namespace,omitempty"`
	// Selector is a label selector; empty selects Omnigent sandbox hosts.
	Selector string `yaml:"selector,omitempty"`
}

// legacyConfig holds the projects and numbered favorites older versions kept.
// They are read only to seed recent_projects once. The discovery scan settings
// of those versions are not read at all.
type legacyConfig struct {
	Projects  []Project      `yaml:"projects"`
	Favorites map[int]string `yaml:"favorites"`
}

func (l legacyConfig) findProject(name string) *Project {
	for i := range l.Projects {
		if strings.EqualFold(l.Projects[i].Name, name) {
			return &l.Projects[i]
		}
	}
	return nil
}

// DefaultConfig returns a Config with sensible defaults.
func DefaultConfig() Config {
	return Config{
		Clipboard: clipboard.Auto,
		UI: UIConfig{
			Mouse:       true,
			DefaultView: "list",
			SplitRatio:  0.4,
			Sort:        SortConfig{Field: "created", Direction: "desc"},
		},
		Refresh: RefreshConfig{
			PollInterval: RefreshInterval(DefaultRefreshPollInterval),
		},
	}
}

// RefreshPollInterval returns the configured interval or the default when a
// Config value was assembled programmatically without refresh settings.
func (c Config) RefreshPollInterval() time.Duration {
	interval := time.Duration(c.Refresh.PollInterval)
	if interval == 0 {
		return DefaultRefreshPollInterval
	}
	return interval
}

// RefreshIdlePollInterval returns the configured idle interval or its default.
func (c Config) RefreshIdlePollInterval() time.Duration {
	interval := time.Duration(c.Refresh.IdlePollInterval)
	if interval == 0 {
		return DefaultRefreshIdlePollInterval
	}
	return interval
}

// ConfigDir returns the XDG config directory for b9s.
func ConfigDir() string {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "b9s")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "b9s")
}

// DataDir returns the XDG data directory for b9s.
func DataDir() string {
	if dir := os.Getenv("XDG_DATA_HOME"); dir != "" {
		return filepath.Join(dir, "b9s")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "b9s")
}

// StateDir returns the XDG state directory for b9s.
func StateDir() string {
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return filepath.Join(dir, "b9s")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "state", "b9s")
}

// ConfigPath returns the full path to config.yaml.
func ConfigPath() string {
	dir := ConfigDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "config.yaml")
}

// Load reads the config file from the XDG config directory.
// Returns DefaultConfig if the file doesn't exist.
func Load() (Config, error) {
	path := ConfigPath()
	if path == "" {
		return DefaultConfig(), nil
	}
	return LoadFrom(path)
}

// LoadFrom reads config from a specific path.
// Returns DefaultConfig if the file doesn't exist.
func LoadFrom(path string) (Config, error) {
	cfg := DefaultConfig()

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("reading config: %w", err)
	}

	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parsing config: %w", err)
	}
	for i := range cfg.RecentProjects {
		cfg.RecentProjects[i].Path = expandHome(cfg.RecentProjects[i].Path)
	}

	var legacy legacyConfig
	if err := yaml.Unmarshal(data, &legacy); err == nil {
		for i := range legacy.Projects {
			legacy.Projects[i].Path = expandHome(legacy.Projects[i].Path)
		}
		cfg.migrateFavorites(legacy)
	}

	return cfg, nil
}

// Save writes the config to the XDG config directory.
func Save(cfg Config) error {
	path := ConfigPath()
	if path == "" {
		return fmt.Errorf("cannot determine config directory")
	}
	return SaveTo(cfg, path)
}

// SaveTo writes the config to a specific path.
func SaveTo(cfg Config, path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating config directory: %w", err)
	}

	if existing, err := os.ReadFile(path); err == nil {
		cfg.RecentProjects = mergeRecent(cfg.RecentProjects, recentOnDisk(existing), cfg.LockRecent)
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshaling config: %w", err)
	}
	return writeFileAtomic(path, data)
}

// writeFileAtomic writes data to a temp file beside path and renames it into
// place, so a reader never sees a half-written config.
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.yaml")
	if err != nil {
		return fmt.Errorf("creating temp config: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("writing config: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return fmt.Errorf("writing config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("writing config: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replacing config: %w", err)
	}
	return nil
}

// ResolvedPath returns the project path with ~ expanded.
func (p Project) ResolvedPath() string {
	return expandHome(p.Path)
}

func expandHome(path string) string {
	if !strings.HasPrefix(path, "~") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return filepath.Join(home, path[1:])
}
