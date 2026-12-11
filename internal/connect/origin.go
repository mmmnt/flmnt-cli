package connect

import (
	"net/url"
	"strings"
)

// Origin is the host's url as the guest connect route and the guest's entry use it: scheme and host only.
// A pasted MCP url keeps working: one trailing /mcp and any trailing slash are dropped (GS-1, 4933b237).
func Origin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	u.Path = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), "/mcp"), "/")
	return u.String(), nil
}
