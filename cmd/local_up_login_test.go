package cmd

import (
	"strings"
	"testing"
)

// D5 (the v2.4.0 release candidate): the baseline hands core this machine's local identity and its host credential's
// hash, which `flmnt login --local` makes. Run before it, local up refuses before anything runs and names that step,
// where it used to hand compose an unset FLMNT_SECRET_LOCAL_IDENTITY and print compose's own error.
func TestLocalUpBeforeLocalLoginIsRefusedNamingTheStepAndRunsNothing(t *testing.T) {
	noLocalLogin = true
	t.Cleanup(func() { noLocalLogin = false })
	release := newSigner(t)
	trust(t, release)
	withBaseline(t, func(t *testing.T, home string) { cacheBaseline(t, home, release) })
	out, _, err := runLocalHarness(t, "", "up")
	if err == nil || out != "" {
		t.Fatalf("local up ran with no local login: %q (%v)", out, err)
	}
	if !strings.Contains(err.Error(), "run `flmnt login --local` first") {
		t.Fatalf("the refusal does not name the step to run first: %v", err)
	}
}
