package chutes

import "testing"

func TestCountsPreferredOverAmbiguousPercent(t *testing.T) {
	w := parseQuota(map[string]any{"used": 5.0, "limit": 1000.0, "usedPercent": 0.5}, "x", 0)
	if w == nil || w.pct != 0.5 {
		t.Fatalf("want 0.5%% from counts, got %+v", w)
	}
}
