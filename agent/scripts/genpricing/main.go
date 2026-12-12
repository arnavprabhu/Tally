// Command genpricing builds agent/internal/pricing/pricing.json from LiteLLM's
// model_prices_and_context_window.json plus internal/pricing/overrides.json. The
// building itself is pricing.Build, the same code the agent runs when it refreshes
// prices live.
//
//	go run ./scripts/genpricing -in litellm.json -out internal/pricing/pricing.json
//
// The table it replaces (-prev, by default the existing -out file) is not discarded:
// every price or alias that changed or disappeared is appended to the new table's
// "history" with until = now, so usage from before this run keeps its old price (see
// pricing.Supersede). Regenerating is therefore safe at any time; never start from an
// empty -out file.
//
// To rebuild the history from saved snapshots of the table (oldest first), each change
// taking effect at the generated_at of the snapshot that introduced it:
//
//	go run ./scripts/genpricing -replay old1.json,old2.json,current.json -out internal/pricing/pricing.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/pricing"
)

func main() {
	in := flag.String("in", "", "LiteLLM model_prices_and_context_window.json")
	ovPath := flag.String("overrides", "", "overrides json (default: the one embedded in internal/pricing)")
	out := flag.String("out", "internal/pricing/pricing.json", "output path")
	prevPath := flag.String("prev", "", "table being replaced, whose prices become history (default: the -out file)")
	replay := flag.String("replay", "", "comma-separated table snapshots, oldest first: rebuild history from them instead of generating")
	flag.Parse()
	if *replay != "" {
		replayTables(strings.Split(*replay, ","), *out)
		return
	}
	if *in == "" {
		fmt.Fprintln(os.Stderr, "-in required")
		os.Exit(2)
	}
	raw, err := os.ReadFile(*in)
	must(err)
	var overrides []byte
	if *ovPath != "" {
		overrides, err = os.ReadFile(*ovPath)
		must(err)
	}
	next, info, err := pricing.Build(raw, overrides)
	must(err)
	for _, w := range info.Warnings {
		fmt.Fprintln(os.Stderr, "warning:", w)
	}

	now := time.Now().UTC().Truncate(time.Second)
	if *prevPath == "" {
		*prevPath = *out
	}
	nHist := 0
	if b, err := os.ReadFile(*prevPath); err == nil {
		var prev pricing.Table
		must(json.Unmarshal(b, &prev))
		before := prev.History.Len()
		pricing.Supersede(&prev, next, now)
		nHist = next.History.Len() - before
	} else if !os.IsNotExist(err) {
		must(err)
	} else {
		fmt.Fprintf(os.Stderr, "warning: no previous table at %s: starting with an empty price history\n", *prevPath)
	}
	write(*out, next, now)
	fmt.Printf("wrote %s: %d models (%d derived, %d from overrides), %d aliases, %d superseded prices/aliases moved to history, version %s\n",
		*out, len(next.Models), info.Derived, info.FromOverrides, len(next.Aliases), nHist, next.Version)
}

// replayTables folds table snapshots (oldest first) into the last one, dating each
// change at the generated_at of the snapshot that introduced it.
func replayTables(paths []string, out string) {
	var acc *pricing.Table
	var at time.Time
	for _, p := range paths {
		b, err := os.ReadFile(strings.TrimSpace(p))
		must(err)
		t := &pricing.Table{}
		must(json.Unmarshal(b, t))
		at, err = time.Parse(time.RFC3339, t.Generated)
		if err != nil {
			must(fmt.Errorf("%s: generated_at: %w", p, err))
		}
		if acc != nil {
			pricing.Supersede(acc, t, at)
		}
		acc = t
	}
	if acc == nil {
		must(fmt.Errorf("-replay needs at least one table"))
	}
	write(out, acc, at)
	fmt.Printf("wrote %s: %d models, %d aliases, %d history entries, version %s\n",
		out, len(acc.Models), len(acc.Aliases), acc.History.Len(), acc.Version)
}

func write(path string, t *pricing.Table, now time.Time) {
	b, err := t.Encode(now)
	must(err)
	must(os.WriteFile(path, b, 0o644))
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "genpricing:", err)
		os.Exit(1)
	}
}
