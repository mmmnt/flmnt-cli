package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

// connectionTunnelCmd declares or withdraws the host's tunnel (PRD §6.2, Connections (host)). It only
// issues the command on core's subgraph: `flmnt setup` stays the one writer of a tool's url (TN-3, flmnt
// decision 44fe5834), and flmnt does nothing about the network itself (PRD §8, Exposure).
var connectionTunnelCmd = doorCommand(&cobra.Command{
	Use:   "tunnel on|off",
	Short: "Declare (on) or withdraw (off) this machine's tunnel, so a guest you invited can connect through it",
	Args:  cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := newDoorClient(cmd)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		ack, err := c.DeclareTunnel()
		if err != nil {
			return reportDoorError(cmd, err)
		}
		if ack.Status == 200 {
			fmt.Fprintln(cmd.OutOrStdout(), "Nothing to do: the tunnel is already declared.")
			return nil
		}
		fmt.Fprintln(cmd.OutOrStdout(), "Tunnel declared: a guest you invited can now run `flmnt setup` through it. flmnt opens nothing; running the tunnel is yours.")
		return nil
	},
})

func init() {
	connectionCmd.AddCommand(connectionTunnelCmd)
}
