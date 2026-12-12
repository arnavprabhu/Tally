package cli

import (
	"os"
	"testing"
)

// Tests never fetch the public price list: syncs here price with the embedded table.
func TestMain(m *testing.M) {
	os.Setenv("TALLY_LIVE_PRICING", "0")
	os.Exit(m.Run())
}
