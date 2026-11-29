package cmd

import (
	"fmt"
	"io"

	"github.com/mmmnt/flmnt-cli/v2/internal/door"
	"github.com/spf13/cobra"
)

var connectionListCmd = doorCommand(&cobra.Command{
	Use:   "list",
	Short: "List who is connected: one block per person, one row per tool",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := newDoorClient(cmd)
		if err != nil {
			return reportDoorError(cmd, err)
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
func renderConnections(w io.Writer, list door.Connections) {
	if len(list.People) == 0 {
		fmt.Fprintln(w, "No invites.")
		return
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
			lastSeen := "never"
			if t.LastSeen != nil {
				lastSeen = *t.LastSeen
			}
			fmt.Fprintf(w, "  %s  connection %s  opened %s  last seen %s\n", t.ClientID, t.ConnectionID, t.OpenedAt, lastSeen)
		}
	}
}

func init() {
	connectionCmd.AddCommand(connectionListCmd)
}
