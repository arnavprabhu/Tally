package moonshot

import (
	"os"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func TestMain(m *testing.M) {
	apitest.UnsetPrefixes("MOONSHOT_")
	os.Exit(m.Run())
}
