package zai

import (
	"os"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func TestMain(m *testing.M) {
	apitest.UnsetPrefixes("Z_AI_")
	os.Exit(m.Run())
}
