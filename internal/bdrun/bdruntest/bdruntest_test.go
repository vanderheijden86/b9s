package bdruntest

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/vanderheijden86/b9s/internal/bdrun"
)

// The seeded answer must reach the probe the way DetectMemory asks for it,
// with a live context, and bd must never run.
func TestSeedMemoryProbeAnswersWithoutRunningBd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake bd script needs a POSIX shell")
	}
	bin := t.TempDir()
	ran := filepath.Join(bin, "ran")
	if err := os.WriteFile(filepath.Join(bin, "bd"), []byte("#!/bin/sh\ntouch '"+ran+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")

	for _, dialect := range []bdrun.MemoryDialect{bdrun.MemoryDialectPreviewV2, bdrun.MemoryDialectNone} {
		SeedMemoryProbe(t, dialect)
		bd, _ := bdrun.Resolve()
		got, hit, err := bdrun.ProbeMemoryCached(context.Background(), bd, bdrun.DefaultProbeCacheFile())
		if err != nil || !hit || got != dialect {
			t.Errorf("after seeding %q: ProbeMemoryCached = %q, hit %t, err %v", dialect, got, hit, err)
		}
	}
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Error("bd ran, want the seeded answer without a probe")
	}
}
