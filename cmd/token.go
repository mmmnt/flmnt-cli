package cmd

import (
	"fmt"
	"time"

	"github.com/mmmnt/flmnt-cli/v2/internal/auth"
	"github.com/mmmnt/flmnt-cli/v2/internal/env"
	"github.com/mmmnt/flmnt-cli/v2/internal/setup"
	"github.com/spf13/cobra"
)

var (
	authHeaderLoadToken  = auth.LoadToken
	authHeaderStoreToken = auth.StoreToken
	authHeaderLoadConfig = auth.LoadConfig
)

const accessTokenRefreshThreshold = 2 * time.Minute

// resolveAuthServerURL is the upstream every command talks to: an explicit --server-url, then
// FLMNT_SERVER_URL, then THE LOGIN. The CLI holds one login at a time and records which server it
// was made against, so a logged-in person never has to say where a command goes: `flmnt login`
// points everything at the hosted MCP, `flmnt login --local` at the loopback server. A repo's own
// .flmnt.json answers only when nothing is logged in — it used to outrank the login, which is how
// a local login in a repo pinned to production kept reporting the production account.
func resolveAuthServerURL(cmd *cobra.Command) string {
	if v, _ := cmd.Flags().GetString("server-url"); v != "" {
		return v
	}
	if v := env.Get("SERVER_URL"); v != "" {
		return v
	}
	if cfg, err := authHeaderLoadConfig(); err == nil && cfg.Session() && cfg.ServerURL != "" {
		return cfg.ServerURL
	}
	if pc, err := setup.LoadProjectConfig(""); err == nil && pc.ServerURL != "" {
		return pc.ServerURL
	}
	return ""
}

func resolveActiveWorkspace(cmd *cobra.Command) string {
	if v, _ := cmd.Flags().GetString("workspace"); v != "" {
		return v
	}
	if cfg, err := authHeaderLoadConfig(); err == nil {
		return cfg.ActiveWorkspaceID
	}
	return ""
}

func resolveOAuthEndpoint(cmd *cobra.Command, serverURL string) (tokenURL, clientID string, err error) {
	tokenURL, _ = cmd.Flags().GetString("token-url")
	if tokenURL == "" {
		tokenURL = env.Get("TOKEN_URL")
	}
	clientID, _ = cmd.Flags().GetString("client-id")
	if clientID == "" {
		clientID = env.Get("CLIENT_ID")
	}
	if tokenURL == "" || clientID == "" {
		if cfg, cerr := authHeaderLoadConfig(); cerr == nil {
			if tokenURL == "" {
				tokenURL = cfg.TokenURL
			}
			if clientID == "" {
				clientID = cfg.ClientID
			}
		}
	}
	if tokenURL == "" {
		te, derr := discoverTokenEndpoint(serverURL)
		if derr != nil {
			return "", "", fmt.Errorf("could not resolve token endpoint: %w", derr)
		}
		tokenURL = te
	}
	if clientID == "" {
		return "", "", fmt.Errorf("client id required (--client-id, FLMNT_CLIENT_ID, or `flmnt login`)")
	}
	return tokenURL, clientID, nil
}

func discoverTokenEndpoint(serverURL string) (string, error) {
	doc, err := discoverOAuth(serverURL)
	if err != nil {
		return "", err
	}
	if doc.TokenEndpoint == "" {
		return "", fmt.Errorf("discovery doc has no token_endpoint")
	}
	return doc.TokenEndpoint, nil
}
