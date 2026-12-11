package connect

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/mmmnt/flmnt-cli/v2/internal/httpx"
)

// Origin is the host's url as the guest connect route and the guest's entry use it: scheme and host only.
// A pasted MCP url keeps working: one trailing /mcp and any trailing slash are dropped. Any other path, a
// query, a fragment or userinfo is refused, naming the part, and so is plain http to a host that is not this
// machine (GS-1, 4933b237).
func Origin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	u.Path = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), "/mcp"), "/")
	switch {
	case u.User != nil:
		return "", refuse(raw, "carries userinfo")
	case u.RawQuery != "" || u.ForceQuery:
		return "", refuse(raw, "carries a query")
	case u.Fragment != "" || strings.Contains(raw, "#"):
		return "", refuse(raw, "carries a fragment")
	case u.Path != "":
		return "", refuse(raw, "carries the path "+u.Path)
	case u.Scheme == "http" && !httpx.LoopbackHost(u.Hostname()):
		return "", fmt.Errorf("%s: plain http would send the code and the connection's credential in clear to another machine; give the host's https url", raw)
	case u.Scheme != "http" && u.Scheme != "https":
		return "", refuse(raw, "is not an https url")
	}
	return u.String(), nil
}

func refuse(raw, what string) error {
	return fmt.Errorf("%s: the host's url %s; give its origin, scheme and host only (a trailing /mcp is fine)", raw, what)
}
