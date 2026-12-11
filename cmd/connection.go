package cmd

import "github.com/spf13/cobra"

// connectionCmd groups the host's verbs over its invites and connections (PRD §6.2, Connections (host);
// FLMNT-SPEC-SRV-005): only the host invites, lists, narrows and deletes, from the CLI on the machine
// (§7.5 invariant 7). A person is named by their sub and a tool by its client id, exactly what `flmnt
// whoami` prints on their machine; the invite id and connection id `connection list` prints are accepted
// too.
var connectionCmd = &cobra.Command{
	Use:   "connection",
	Short: "Invite people into a workspace on this machine, list, narrow or end their connections, and declare its tunnel",
}

func init() {
	rootCmd.AddCommand(connectionCmd)
}
