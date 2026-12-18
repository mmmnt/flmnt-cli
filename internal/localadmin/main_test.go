package localadmin

import (
	"testing"

	"github.com/mmmnt/flmnt-cli/v2/internal/testhome"
)

// TestMain runs this package's tests in a temporary HOME (testhome; the module sweep holds every package to it).
func TestMain(m *testing.M) { testhome.Main(m) }
