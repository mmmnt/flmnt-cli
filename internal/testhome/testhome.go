// Package testhome keeps a package's tests off this machine's real state: every Go package with tests runs them
// through Main (or Run), and a guard test sweeps the module for any that does not (v2.4.1).
package testhome

import (
	"os"
	"testing"
)

// Run runs m with HOME, and XDG_CONFIG_HOME under it, at a fresh temporary directory, removed afterwards, and answers
// m's exit code. Every ring opener reads the keychain's file fallback, ~/.flmnt and git's global config from there;
// the default OS-keychain openers refuse under `go test` on their own (auth.ErrRealKeychainUnderTest).
func Run(m *testing.M) int {
	home, err := os.MkdirTemp("", "flmnt-test-home-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(home)
	_ = os.Setenv("HOME", home)
	_ = os.Setenv("XDG_CONFIG_HOME", home+"/.config")
	return m.Run()
}

// Main is Run, then exit with its code: a package's whole TestMain when it needs nothing else.
func Main(m *testing.M) { os.Exit(Run(m)) }
