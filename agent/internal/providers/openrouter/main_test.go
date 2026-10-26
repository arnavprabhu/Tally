package openrouter

import (
	"os"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func TestMain(m *testing.M) {
	apitest.UnsetPrefixes("OPENROUTER_")
	os.Exit(m.Run())
}
