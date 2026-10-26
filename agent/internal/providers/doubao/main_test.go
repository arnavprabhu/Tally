package doubao

import (
	"os"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func TestMain(m *testing.M) {
	apitest.UnsetPrefixes("VOLC", "DOUBAO_", "ARK_")
	os.Exit(m.Run())
}
