package setup

import (
	"os"
	"testing"
)

// TestMain keeps every test off this machine's ~/.flmnt: setup writes its hook scripts to ~/.flmnt/hooks (G-2), so
// HOME is a temporary directory for the whole package; a test that inspects the scripts sets its own.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "flmnt-setup-test-home-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("HOME", home)
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}
