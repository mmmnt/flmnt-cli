package cmd

import (
	"fmt"
	"time"

	"github.com/mmmnt/flmnt-cli/v2/internal/auth"
	"github.com/mmmnt/flmnt-cli/v2/internal/env"
	"github.com/mmmnt/flmnt-cli/v2/internal/httpx"
	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
	"github.com/spf13/cobra"
)

var (
	identityMarker = identity.Marker
	identityOSUser = identity.OSUser
	identitySave   = identity.Save
	identityLoad   = identity.Load
)

// runLocalLogin records the LOCAL LOGIN with no input: the identity the machine already holds, or on
// the first login the marker the host machine carries and the OS user, digested to the sub a local
// flmnt mints for. Only the digest is written; a machine with no readable marker is refused and an
// identity is never invented.
//
// It is also THE login from here on: the session config records the local kind and the loopback
// server it is for (--server-url / FLMNT_SERVER_URL when they name one, else the harness default),
// so every command resolves its upstream from the login and needs no flag; and, one login at a time,
// every hosted token is cleared, so nothing hosted can answer for this person again. It connects to
// nothing and obtains no token (PRD §6.2): this machine's flmnt acts as its own local identity and the
// CLI sends it no Authorization header (CD-10); the device grant it once ran is removed (CL-2).
func runLocalLogin(cmd *cobra.Command) error {
	serverURL := firstNonEmpty(flagString(cmd, "server-url"), env.Get("SERVER_URL"), defaultLocalURL)
	if !httpx.IsLoopback(serverURL) {
		return fmt.Errorf("local login refused: %s is not a loopback server (a local login is for a local flmnt; `flmnt login` signs in to a hosted one)", serverURL)
	}
	renew, _ := cmd.Flags().GetBool("new")
	id, err := recordedOrDerivedIdentity(renew)
	if err != nil {
		return err
	}
	cleared, err := loginDeleteAllTokens()
	if err != nil {
		return fmt.Errorf("clearing the hosted login: %w", err)
	}
	session := localSession(id, serverURL, loginNow())
	if err := loginSaveConfig(session); err != nil {
		return fmt.Errorf("recording the session: %w", err)
	}
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Local login recorded: sub %s (kept in %s)\n", id.Sub, identity.StorageDescription())
	if formerly := id.Formerly(); len(formerly) > 0 {
		fmt.Fprintf(out, "This machine formerly answered as %s; the history travels with the identity so those records link to the same account.\n", joinComma(formerly))
	}
	fmt.Fprintf(out, "Every command now talks to %s until `flmnt logout`.\n", serverURL)
	if origins := auth.OriginsOf(cleared); len(origins) > 0 {
		fmt.Fprintf(out, "The hosted login was cleared (%s): one login at a time.\n", joinComma(origins))
	}
	return nil
}

// recordedOrDerivedIdentity is the identity the machine already holds, or — on the first local login
// — a freshly SALTED one derived from its marker, the OS user and a random salt, and recorded
// (QRM-ADR-016 §5g: unique by construction). The recorded identity is the identity from then on: a
// login never re-derives over it, so the sub a machine answers with never changes underneath its
// records. `--new` re-mints on purpose — a refused connection on a teammate's harness, a fresh start —
// and the old sub is kept in the identity's history, never asked of anyone.
func recordedOrDerivedIdentity(renew bool) (identity.Identity, error) {
	held, err := identityLoad()
	if err == nil && !renew {
		return held, nil
	}
	marker, err := identityMarker()
	if err != nil {
		return identity.Identity{}, fmt.Errorf("local login refused: %w", err)
	}
	osUser, err := identityOSUser()
	if err != nil {
		return identity.Identity{}, fmt.Errorf("local login refused: %w", err)
	}
	var id identity.Identity
	if renew && held.Sub != "" {
		id = identity.Remint(held, marker, osUser, loginNow())
	} else {
		id = identity.DeriveSalted(marker, osUser, identity.NewSalt())
	}
	if err := identitySave(id); err != nil {
		return identity.Identity{}, fmt.Errorf("recording the local login: %w", err)
	}
	return id, nil
}

// localSession is the config a local login records. Nothing hosted carries over: no OAuth endpoints,
// no active workspace (a hosted setting that names nothing on the harness).
func localSession(id identity.Identity, serverURL string, now time.Time) auth.CLIConfig {
	return auth.CLIConfig{
		Login:      auth.LoginLocal,
		ServerURL:  serverURL,
		Sub:        id.Sub,
		Identity:   id.Sub,
		LoggedInAt: now.UTC().Format(time.RFC3339),
	}
}

// runLocalLogout ends a LOCAL session: its token and the config go, as `logout` would, and the
// identity stays — who this machine is outlives every login. A hosted session is not what --local
// names and is left alone, with the command that does end it.
func runLocalLogout(cmd *cobra.Command) error {
	cfg, _ := logoutLoadConfig()
	out := cmd.OutOrStdout()
	if cfg.LoginKind() != auth.LoginLocal {
		if cfg.LoginKind() == auth.LoginHosted {
			fmt.Fprintf(out, "The session is a hosted login (%s), not a local one; `flmnt logout` ends it.\n", firstNonEmpty(cfg.Identity, cfg.ServerURL))
			return nil
		}
		fmt.Fprintln(out, "No local login to end.")
		return nil
	}
	removed, err := logoutDeleteAllTokens()
	if err != nil {
		return fmt.Errorf("clearing keychain: %w", err)
	}
	if err := logoutClearConfig(); err != nil {
		return fmt.Errorf("clearing the session: %w", err)
	}
	identitySub := ""
	if id, err := identityLoad(); err == nil {
		identitySub = id.Sub
	}
	fmt.Fprintln(out, logoutLine(cfg, auth.OriginsOf(removed), identitySub))
	return nil
}

func flagString(cmd *cobra.Command, name string) string {
	v, _ := cmd.Flags().GetString(name)
	return v
}

func joinComma(items []string) string {
	out := ""
	for i, item := range items {
		if i > 0 {
			out += ", "
		}
		out += item
	}
	return out
}
