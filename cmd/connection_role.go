package cmd

import (
	"fmt"
	"strings"

	"github.com/mmmnt/flmnt-cli/v2/internal/door"
	"github.com/spf13/cobra"
)

var connectionRoleCmd = doorCommand(&cobra.Command{
	Use:   "role <sub | invite id | connection id> read|write",
	Short: "Change the role of a person's invite; every connection under it takes the new role",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := newDoorClient(cmd)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		h, err := resolveHandle(c, args[0])
		if err != nil {
			return reportDoorError(cmd, err)
		}
		workspace, err := handleWorkspace(cmd, c, h)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		role := args[1]
		ack, err := c.ChangeRole(h.Sub, role, workspace)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		if wantsJSON(cmd) {
			return printJSON(cmd.OutOrStdout(), ack)
		}
		if ack.Status == 200 {
			fmt.Fprintf(cmd.OutOrStdout(), "Nothing to do: %s already holds %s.\n", h.Sub, role)
			return nil
		}
		fmt.Fprintf(cmd.OutOrStdout(), "%s now holds %s, on every connection under the invite.\n", h.Sub, role)
		return nil
	},
})

// handle is what a person or a tool was named by, resolved to the sub (and client id) the door takes. A
// handle found by its invite or connection id also names that row's workspace.
type handle struct {
	Sub       string
	ClientID  string
	Workspace string
}

// resolveHandle accepts a sub, or an invite id or connection id `connection list` prints, which resolve
// through listConnections to the sub (and, for a connection, its client id) (PRD §6.2; CD-8). A sub
// (`local_…`) is taken as it is; anything the list does not hold is sent as the sub, and the door's
// refusal passes through.
func resolveHandle(c *door.Client, value string) (handle, error) {
	if strings.HasPrefix(value, "local_") {
		return handle{Sub: value}, nil
	}
	list, err := c.ListConnections()
	if err != nil {
		return handle{}, err
	}
	for _, p := range list.People {
		if p.Sub == nil {
			continue
		}
		if p.InviteID == value {
			return handle{Sub: *p.Sub, Workspace: p.Workspace}, nil
		}
		for _, t := range p.Tools {
			if t.ConnectionID == value {
				return handle{Sub: *p.Sub, ClientID: t.ClientID, Workspace: p.Workspace}, nil
			}
		}
	}
	return handle{Sub: value}, nil
}

// handleWorkspace is --workspace when given, resolved through workspaceLookup, else the workspace the
// handle's row names, else none: the door needs one only when the sub is ambiguous (HELD-91).
func handleWorkspace(cmd *cobra.Command, c *door.Client, h handle) (string, error) {
	if v, _ := cmd.Flags().GetString("workspace"); v != "" {
		ws, err := doorWorkspace(cmd, c, false)
		return ws.ID, err
	}
	return h.Workspace, nil
}

func init() {
	connectionRoleCmd.Flags().String("workspace", "", "the invite's workspace (name or id), needed only when the sub holds invites in more than one")
	connectionCmd.AddCommand(connectionRoleCmd)
}
