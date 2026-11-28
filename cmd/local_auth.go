package cmd

import (
	"fmt"
	"time"

	"github.com/mmmnt/flmnt-cli/v2/internal/auth"
	"github.com/mmmnt/flmnt-cli/v2/internal/httpx"
	"github.com/spf13/cobra"
)

// cliTool is the CLI's own OAuth client id on the local broker: the device grant `flmnt login --local`
// runs, and the tool `flmnt local approve` derives the client id for when the pending sign-in is the
// CLI's own. Without it the local token would be another client's and every entry the CLI writes
// would be attributed to that client.
const cliTool = "flmnt-cli"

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
