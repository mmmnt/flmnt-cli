package harness

import (
	"encoding/json"
	"strings"
	"testing"
)

// The exports folder's checks (FLMNT-ADR-013 amendment of 2026-12-17, X4; XP-4, flmnt decision 6a6be10d), mirroring
// mmmnt/flmnt's xtask::stack::compare. The baseline here is one core service; each stack adds one bind to it. The
// renderings are the shape `docker compose config --format json` gives a long-form bind (type, source, target).

const exportsBaseline = `{"services":{"flmnt-core":{"image":"core@sha256:0"}}}`

func stackWithBind(t *testing.T, service, source, target string) []byte {
	t.Helper()
	services := map[string]any{"flmnt-core": map[string]any{"image": "core@sha256:0"}}
	svc, _ := services[service].(map[string]any)
	if svc == nil {
		svc = map[string]any{"image": "added@sha256:1"}
		services[service] = svc
	}
	svc["volumes"] = []any{map[string]any{"type": "bind", "source": source, "target": target}}
	raw, err := json.Marshal(map[string]any{"services": services})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func judgeExports(t *testing.T, stacked []byte, volumes, exports string) []string {
	t.Helper()
	reasons, err := BaselineRefusals([]byte(exportsBaseline), stacked, volumes, exports, "/CHECKOUT")
	if err != nil {
		t.Fatal(err)
	}
	return reasons
}

// accepted-exports-default: core binds the default folder, under the home's .flmnt/ beside the volumes path and outside
// the checkout, at its exports directory.
func TestCoresExportsBindOutsideTheCheckoutAndTheVolumesPathIsAccepted(t *testing.T) {
	stacked := stackWithBind(t, "flmnt-core", "/HOME/.flmnt/exports", ExportsTarget)
	if reasons := judgeExports(t, stacked, "/HOME/.flmnt/volumes", "/HOME/.flmnt/exports"); len(reasons) != 0 {
		t.Fatalf("refused: %v", reasons)
	}
}

// refused-exports-bind-other-service: only core binds the exports folder.
func TestAnotherServiceBindingTheExportsFolderIsRefused(t *testing.T) {
	stacked := stackWithBind(t, "reader", "/HOME/.flmnt/exports", "/data")
	reasons := judgeExports(t, stacked, "/HOME/.flmnt/volumes", "/HOME/.flmnt/exports")
	if len(reasons) != 1 || !strings.Contains(reasons[0], "reader: it mounts the exports folder /HOME/.flmnt/exports at /data; only core does") {
		t.Fatalf("got %v", reasons)
	}
}

// Under the exports folder, core is admitted at its exports directory alone.
func TestCoreBindingTheExportsFolderElsewhereIsRefused(t *testing.T) {
	stacked := stackWithBind(t, "flmnt-core", "/HOME/.flmnt/exports/sub", "/tmp/x")
	if reasons := judgeExports(t, stacked, "/HOME/.flmnt/volumes", "/HOME/.flmnt/exports"); len(reasons) != 1 {
		t.Fatalf("got %v", reasons)
	}
}

// Bound 2: a bind that holds the exports folder (the home directory, ~/.flmnt) reads every archive and is refused.
func TestABindHoldingTheExportsFolderIsRefused(t *testing.T) {
	stacked := stackWithBind(t, "reader", "/CHECKOUT", "/src")
	reasons := judgeExports(t, stacked, "/HOME/.flmnt/volumes", "/CHECKOUT/archives")
	if len(reasons) != 1 || !strings.Contains(reasons[0], "which holds the exports folder /CHECKOUT/archives") {
		t.Fatalf("got %v", reasons)
	}
}

// refused-exports-inside-volumes and refused-volumes-contain-exports: the two may not overlap, either way or equal, and
// the refusal names both ways out.
func TestTheExportsFolderAndTheVolumesPathMayNotOverlap(t *testing.T) {
	stacked := []byte(exportsBaseline)
	for _, c := range []struct{ volumes, exports string }{
		{"/HOME/.flmnt/volumes", "/HOME/.flmnt/volumes/exports"},
		{"/HOME/.flmnt", "/HOME/.flmnt/exports"},
		{"/HOME/.flmnt/x", "/HOME/.flmnt/x"},
	} {
		reasons := judgeExports(t, stacked, c.volumes, c.exports)
		if len(reasons) != 1 || !strings.Contains(reasons[0], "the exports folder "+c.exports+" and the volumes path "+c.volumes+" overlap") ||
			!strings.Contains(reasons[0], "the default ~/.flmnt/volumes") || !strings.Contains(reasons[0], "an exports_path outside the volumes path") {
			t.Errorf("%+v: got %v", c, reasons)
		}
	}
	if reasons := judgeExports(t, stacked, "/HOME/.flmnt/volumes", "/HOME/.flmnt/volumes-exports"); len(reasons) != 0 {
		t.Fatalf("siblings sharing a prefix were refused: %v", reasons)
	}
}

// A secret's or config's file within the exports folder is refused, wherever the folder is.
func TestASecretFileWithinTheExportsFolderIsRefused(t *testing.T) {
	stacked := []byte(`{"services":{"flmnt-core":{"image":"core@sha256:0"}},"secrets":{"s":{"file":"/CHECKOUT/archives/key"}}}`)
	reasons := judgeExports(t, stacked, "/HOME/.flmnt/volumes", "/CHECKOUT/archives")
	if len(reasons) != 1 || !strings.Contains(reasons[0], "secrets s: its file /CHECKOUT/archives/key") {
		t.Fatalf("got %v", reasons)
	}
}
