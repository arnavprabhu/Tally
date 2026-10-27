package synthetic

import "testing"

func TestSmallPercentNotInflated(t *testing.T) {
	if q := parseQuota(map[string]any{"percentUsed": 1.0}, "x"); q == nil || q.pct != 1 {
		t.Fatalf("1%% used parsed as %v", q)
	}
	if q := parseQuota(map[string]any{"percentRemaining": 0.5}, "x"); q == nil || q.pct != 99.5 {
		t.Fatalf("0.5%% remaining parsed as %v", q)
	}
}
