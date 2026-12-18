package cmd

import (
	"runtime/debug"
	"testing"
)

func buildInfo(module string) func() (*debug.BuildInfo, bool) {
	return func() (*debug.BuildInfo, bool) { return &debug.BuildInfo{Main: debug.Module{Version: module}}, true }
}

// v2.4.1: `go install github.com/mmmnt/flmnt-cli/v2@v2.4.1` sets no ldflags, so the build reported "dev"; it reports the
// module version go recorded, in the release's own form (no leading v). A version set by ldflags (a release build)
// stands, and a build with no module version ("(devel)", or none recorded) stays "dev".
func TestTheVersionFallsBackToTheModuleVersionGoRecorded(t *testing.T) {
	cases := []struct {
		ldflags string
		info    func() (*debug.BuildInfo, bool)
		want    string
	}{
		{"dev", buildInfo("v2.4.1"), "2.4.1"},
		{"2.4.0", buildInfo("v2.4.1"), "2.4.0"},
		{"dev", buildInfo("(devel)"), "dev"},
		{"dev", buildInfo(""), "dev"},
		{"dev", func() (*debug.BuildInfo, bool) { return nil, false }, "dev"},
	}
	for _, c := range cases {
		if got := resolveVersion(c.ldflags, c.info); got != c.want {
			t.Errorf("resolveVersion(%q) = %q, want %q", c.ldflags, got, c.want)
		}
	}
}
