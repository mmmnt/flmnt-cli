package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

var connectionInviteCmd = doorCommand(&cobra.Command{
	Use:   "invite --workspace <name or id> [--role read|write]",
	Short: "Mint a one-time code for one person in one workspace (read when no role is given)",
	Long: "Mints an invite for one workspace and one role and prints its code once: the code is given out\n" +
		"only now and never kept. One invocation sends one idempotency key, reused if the CLI must send\n" +
		"again, so an invite that already landed answers \"already issued\" and no code (CD-11).",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := newDoorClient(cmd)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		if w, _ := cmd.Flags().GetString("workspace"); w == "" {
			return reportDoorError(cmd, fmt.Errorf("--workspace <name or id> is required: an invite names one workspace"))
		}
		ws, err := doorWorkspace(cmd, c, false)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		role, _ := cmd.Flags().GetString("role")
		inv, err := c.CreateInvite(ws.ID, role)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		out := cmd.OutOrStdout()
		if wantsJSON(cmd) {
			return printJSON(out, inv)
		}
		if inv.Status == 200 || inv.Code == nil {
			fmt.Fprintf(out, "Invite %s already issued for %s: its code was given out once and is not shown again.\n", inv.InviteID, ws.Name)
			return nil
		}
		fmt.Fprintf(out, "Invite %s for %s, role %s.\n", inv.InviteID, ws.Name, firstNonEmpty(role, "read"))
		fmt.Fprintf(out, "Code: %s\n", *inv.Code)
		fmt.Fprintln(out, "Give this code to the person you invite. It is shown only now.")
		return nil
	},
})

func init() {
	connectionInviteCmd.Flags().String("workspace", "", "the workspace the invite names (name or id; required)")
	connectionInviteCmd.Flags().String("role", "", "read or write (default read)")
	connectionCmd.AddCommand(connectionInviteCmd)
}
