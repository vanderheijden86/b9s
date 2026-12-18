package ui

import "testing"

// Every test name here contains "Tier" so `go test ./pkg/ui/ -run Tier`
// selects the whole table set.

func TestDatasetTierForIssueCount(t *testing.T) {
	cases := []struct {
		total int
		want  datasetTier
	}{
		{-1, datasetTierUnknown},
		{0, datasetTierUnknown},
		{1, datasetTierSmall},
		{999, datasetTierSmall},
		{1000, datasetTierMedium},
		{4999, datasetTierMedium},
		{5000, datasetTierLarge},
		{19999, datasetTierLarge},
		{20000, datasetTierHuge},
	}
	for _, tc := range cases {
		if got := datasetTierForIssueCount(tc.total); got != tc.want {
			t.Errorf("datasetTierForIssueCount(%d) = %v, want %v", tc.total, got, tc.want)
		}
	}
}

func TestDatasetTierString(t *testing.T) {
	cases := []struct {
		tier datasetTier
		want string
	}{
		{datasetTierUnknown, "unknown"},
		{datasetTierSmall, "small"},
		{datasetTierMedium, "medium"},
		{datasetTierLarge, "large"},
		{datasetTierHuge, "huge"},
		// A value outside the declared constants still has a printable name.
		{datasetTier(99), "unknown"},
		{datasetTier(-1), "unknown"},
	}
	for _, tc := range cases {
		if got := tc.tier.String(); got != tc.want {
			t.Errorf("datasetTier(%d).String() = %q, want %q", int(tc.tier), got, tc.want)
		}
	}
}

func TestSnapshotBuildConfigForTier(t *testing.T) {
	cases := []struct {
		tier         datasetTier
		wantTree     bool
		wantBoard bool
	}{
		{datasetTierUnknown, true, true},
		{datasetTierSmall, true, true},
		{datasetTierMedium, true, true},
		{datasetTierLarge, false, false},
		{datasetTierHuge, false, false},
	}
	for _, tc := range cases {
		cfg := snapshotBuildConfigForTier(tc.tier)
		if cfg.PrecomputeTree != tc.wantTree {
			t.Errorf("tier %s: PrecomputeTree = %v, want %v", tc.tier, cfg.PrecomputeTree, tc.wantTree)
		}
		if cfg.PrecomputeBoard != tc.wantBoard {
			t.Errorf("tier %s: PrecomputeBoard = %v, want %v", tc.tier, cfg.PrecomputeBoard, tc.wantBoard)
		}
	}
}

func TestCompactCountForTierLabels(t *testing.T) {
	cases := []struct {
		n    int
		want string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1k"},
		// Counts truncate toward zero rather than round.
		{1999, "1k"},
		{999999, "999k"},
		{1_000_000, "1m"},
		{2_500_000, "2m"},
	}
	for _, tc := range cases {
		if got := compactCount(tc.n); got != tc.want {
			t.Errorf("compactCount(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

func TestLargeDatasetWarningForTier(t *testing.T) {
	cases := []struct {
		name       string
		tier       datasetTier
		sourceHint int
		loaded     int
		openOnly   bool
		want       string
	}{
		{"unknown is silent", datasetTierUnknown, 0, 0, false, ""},
		{"small is silent", datasetTierSmall, 500, 500, false, ""},
		{"medium is silent", datasetTierMedium, 3000, 3000, false, ""},
		{"large prefers source hint", datasetTierLarge, 7000, 6500, false, "⚠ large 7k issues"},
		{"large without source hint uses loaded", datasetTierLarge, 0, 6500, false, "⚠ large 6k issues"},
		{"huge open-only with source hint", datasetTierHuge, 25000, 3000, true, "⚠ huge open-only 3k/25k"},
		{"huge full load with source hint", datasetTierHuge, 25000, 25000, false, "⚠ huge 25k issues"},
		{"huge open-only without source hint uses loaded", datasetTierHuge, 0, 3000, true, "⚠ huge 3k issues"},
		{"huge full load without source hint uses loaded", datasetTierHuge, 0, 1_200_000, false, "⚠ huge 1m issues"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := largeDatasetWarning(tc.tier, tc.sourceHint, tc.loaded, tc.openOnly)
			if got != tc.want {
				t.Errorf("largeDatasetWarning(%s, %d, %d, %v) = %q, want %q",
					tc.tier, tc.sourceHint, tc.loaded, tc.openOnly, got, tc.want)
			}
		})
	}
}
