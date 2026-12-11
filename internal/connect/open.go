package connect

import (
	"bytes"
	"encoding/json"
	"net/http"

	"github.com/mmmnt/flmnt-cli/v2/internal/httpx"
)

// Route is the guest connect route on the host's origin (FLMNT-SPEC-SRV-012).
const Route = "/connect"

// Opening is OpenConnection's input, the route's fixed body: the code, and the actor the connection is for. It
// names no workspace and no actor header travels with it (GR-3; SRV-012's enforce).
type Opening struct {
	Code     string `json:"code"`
	Sub      string `json:"sub"`
	ClientID string `json:"clientId"`
}

// Opened is the route's 201: the connection and its credential, given out once.
type Opened struct {
	ConnectionID string `json:"connectionId"`
	Token        string `json:"token"`
}

// Open issues OpenConnection through the host's guest connect route.
func Open(origin string, opening Opening) (Opened, error) {
	raw, err := json.Marshal(opening)
	if err != nil {
		return Opened{}, err
	}
	req, err := http.NewRequest(http.MethodPost, origin+Route, bytes.NewReader(raw))
	if err != nil {
		return Opened{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpx.Client.Do(req)
	if err != nil {
		return Opened{}, err
	}
	defer resp.Body.Close()
	var opened Opened
	err = json.NewDecoder(resp.Body).Decode(&opened)
	return opened, err
}
