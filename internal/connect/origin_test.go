package connect

import "testing"

func TestATrailingMcpOrSlashIsRecordedAsItsOrigin(t *testing.T) {
	for _, raw := range []string{"https://fieldnotes.tunnel.example/mcp", "https://fieldnotes.tunnel.example/mcp/", "https://fieldnotes.tunnel.example/", "https://fieldnotes.tunnel.example"} {
		got, err := Origin(raw)
		if err != nil || got != "https://fieldnotes.tunnel.example" {
			t.Fatalf("%s: %q %v", raw, got, err)
		}
	}
}
