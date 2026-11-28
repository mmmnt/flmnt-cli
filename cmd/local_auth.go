package cmd

import (
	"fmt"
	"time"

	"github.com/mmmnt/flmnt-cli/v2/internal/auth"
	"github.com/mmmnt/flmnt-cli/v2/internal/httpx"
	"github.com/spf13/cobra"
)

// loginRequired is the refusal for a hosted server with no stored token: the keychain is filled per
// server URL by `flmnt login`.
func loginRequired(serverURL string) error {
	return fmt.Errorf("not logged in to %s: run `flmnt login --server-url %s`", serverURL, serverURL)
}

// bestEffortBearer returns a fresh "Bearer <token>" if logged in to a hosted serverURL, else "". A
// loopback server is never sent one: this machine's flmnt acts as its own local identity and reads no
// Authorization header (CD-10), and `flmnt login --local` obtains no token (CL-2). Nothing is ever
// substituted when the keychain holds none.
func bestEffortBearer(cmd *cobra.Command, serverURL string) string {
	if httpx.IsLoopback(serverURL) {
		return ""
	}
	tokens, err := authHeaderLoadToken(serverURL)
	if err != nil {
		return ""
	}
	tokenURL, clientID, err := resolveOAuthEndpoint(cmd, serverURL)
	if err != nil {
		return ""
	}
	fresh, refreshed, err := auth.EnsureFreshAccessToken(tokens, tokenURL, clientID, accessTokenRefreshThreshold, time.Now())
	if err != nil {
		return ""
	}
	if refreshed {
		_ = authHeaderStoreToken(serverURL, fresh)
	}
	return "Bearer " + fresh.AccessToken
}
