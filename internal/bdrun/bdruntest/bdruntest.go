// Package bdruntest gives a test a bd whose Memory probe answer is known
// before the test starts, so a test whose subject is not the probe never
// waits on it.
package bdruntest

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/vanderheijden86/b9s/internal/bdrun"
)

// SeedMemoryProbe records dialect as the Memory probe's answer for the bd on
// PATH, in a probe cache under a new XDG_CACHE_HOME, so every later probe of
// that bd in the test reads the cache and never runs it.
//
// The probe gives each bd help call a two-second deadline. Under the load of
// a full test run, starting even a shell script can take longer, and the
// probe then reports that bd gave no answer, so a test about anything after
// the probe would fail on the probe. A test of the probe itself must run the
// real probe instead.
//
// Call it after the last write of the bd file: the cache entry holds the
// file's size and modification time, and a bd that changed is probed again.
func SeedMemoryProbe(t testing.TB, dialect bdrun.MemoryDialect) {
	t.Helper()
	bd, ok := bdrun.Resolve()
	if !ok {
		t.Fatal("SeedMemoryProbe: no bd on PATH to seed")
	}
	info, err := os.Stat(bd)
	if err != nil {
		t.Fatalf("SeedMemoryProbe: %v", err)
	}
	key, err := filepath.Abs(bd)
	if err != nil {
		t.Fatalf("SeedMemoryProbe: %v", err)
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	cacheFile := bdrun.DefaultProbeCacheFile()

	// The probe cache format of internal/bdrun/capability.go. The check below
	// fails every seeding test if that format changes without this copy.
	cache := map[string]any{"binaries": map[string]any{
		key: map[string]any{"size": info.Size(), "mod_time_ns": info.ModTime().UnixNano(), "memory": dialect},
	}}
	data, err := json.Marshal(cache)
	if err != nil {
		t.Fatalf("SeedMemoryProbe: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(cacheFile), 0o755); err != nil {
		t.Fatalf("SeedMemoryProbe: %v", err)
	}
	if err := os.WriteFile(cacheFile, data, 0o644); err != nil {
		t.Fatalf("SeedMemoryProbe: %v", err)
	}

	// With its context already cancelled, ProbeMemoryCached can answer only
	// from the cache: a miss cannot start bd and fails here, at once.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, hit, err := bdrun.ProbeMemoryCached(ctx, bd, cacheFile)
	if err != nil || !hit || got != dialect {
		t.Fatalf("SeedMemoryProbe: the probe cache did not answer %q for %s (got %q, hit %t, err %v): the cache format of internal/bdrun changed", dialect, bd, got, hit, err)
	}
}
