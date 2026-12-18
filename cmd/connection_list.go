package cmd

import (
	"fmt"
	"io"

	"github.com/mmmnt/flmnt-cli/v2/internal/door"
	"github.com/spf13/cobra"
)

var connectionListCmd = doorCommand(&cobra.Command{
	Use:   "list [--workspace <name or id>]",
	Short: "List who is connected: one block per person, one row per tool",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := newDoorClient(cmd)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		if w, _ := cmd.Flags().GetString("workspace"); w != "" {
			if _, err := doorWorkspace(cmd, c, false); err != nil {
				return reportDoorError(cmd, err)
			}
		}
		list, err := c.ListConnections()
		if err != nil {
			return reportDoorError(cmd, err)
		}
		if wantsJSON(cmd) {
			return printJSON(cmd.OutOrStdout(), list)
		}
		renderConnections(cmd.OutOrStdout(), list)
		return nil
	},
})

// renderConnections prints one block per person (sub, invite id, workspace, role) and one row per tool
// (client id, connection id, opened at, last seen); an invite nobody has opened is "(not opened)", and a
// tool with no last seen recorded is "last seen never", so every tool row has the same shape (LSG-4).
// This machine's own tools follow in their own block, each with its workspace (PT-3 (a)).
func renderConnections(w io.Writer, list door.Connections) {
	if len(list.People) == 0 {
		fmt.Fprintln(w, "No invites.")
	}
	for i, p := range list.People {
		if i > 0 {
			fmt.Fprintln(w)
		}
		sub := "(not opened)"
		if p.Sub != nil {
			sub = *p.Sub
		}
		fmt.Fprintf(w, "%s  invite %s  workspace %s  role %s\n", sub, p.InviteID, p.Workspace, p.Role)
		if len(p.Tools) == 0 {
			fmt.Fprintln(w, "  no tools connected")
		}
		for _, t := range p.Tools {
			fmt.Fprintf(w, "  %s  connection %s  opened %s  last seen %s\n", t.ClientID, t.ConnectionID, t.OpenedAt, seen(t.LastSeen))
		}
	}
	if len(list.Host) == 0 {
		return
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "this machine")
	for _, t := range list.Host {
		fmt.Fprintf(w, "  %s  workspace %s  connection %s  opened %s  last seen %s\n", t.ClientID, t.Workspace, t.ConnectionID, t.OpenedAt, seen(t.LastSeen))
	}
}

func seen(lastSeen *string) string {
	if lastSeen == nil {
		return "never"
	}
	return *lastSeen
}

func init() {
	connectionListCmd.Flags().String("workspace", "", "the workspace the connection token names (name or id; default: .flmnt.json project_id)")
	connectionCmd.AddCommand(connectionListCmd)
}
