package setup

import (
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/testhome"
)

// TestMain keeps every test off this machine's ~/.flmnt: setup writes its hook scripts to ~/.flmnt/hooks (G-2), so
// HOME is a temporary directory for the whole package (testhome); a test that inspects the scripts sets its own.
func TestMain(m *testing.M) { testhome.Main(m) }
