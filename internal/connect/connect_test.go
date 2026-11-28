package connect

import (
	"os"
	"runtime"
	"testing"
)

func TestRecordKeepsTheHostAtMode0600(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	t.Setenv("HOME", t.TempDir())
	if err := Record(Host{ServerURL: "https://host.example/mcp", Code: "QQBK4-9HFXD-Q9AA7-FWCSV"}); err != nil {
		t.Fatal(err)
	}
	path, _ := Path()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, want 0600", st.Mode().Perm())
	}
	hosts, err := Load()
	if err != nil || len(hosts) != 1 || hosts[0].Code != "QQBK4-9HFXD-Q9AA7-FWCSV" {
		t.Fatalf("%v: %+v", err, hosts)
	}
}

func TestRecordTightensAFileThatWasLooser(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	t.Setenv("HOME", t.TempDir())
	path, _ := Path()
	_ = os.MkdirAll(path[:len(path)-len(FileName)], 0o700)
	if err := os.WriteFile(path, []byte(`{"hosts":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Record(Host{ServerURL: "u", Code: "c"}); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(path)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, want 0600", st.Mode().Perm())
	}
}

func TestRecordReplacesTheSameHostAndKeepsOthers(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	_ = Record(Host{ServerURL: "a", Code: "1"})
	_ = Record(Host{ServerURL: "b", Code: "2"})
	_ = Record(Host{ServerURL: "a", Code: "3"})
	hosts, _ := Load()
	if len(hosts) != 2 || hosts[0].ServerURL != "b" || hosts[1].Code != "3" {
		t.Fatalf("%+v", hosts)
	}
}

func TestAFileThatDoesNotParseIsLeftAsItWas(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path, _ := Path()
	_ = os.MkdirAll(path[:len(path)-len(FileName)], 0o700)
	_ = os.WriteFile(path, []byte("{nope"), 0o600)
	if err := Record(Host{ServerURL: "a", Code: "1"}); err == nil {
		t.Fatal("expected a refusal")
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "{nope" {
		t.Fatalf("the file was changed: %q", raw)
	}
}
