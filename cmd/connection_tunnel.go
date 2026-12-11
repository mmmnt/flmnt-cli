package cmd

import (
	"errors"
	"fmt"

	"github.com/mmmnt/flmnt-cli/v2/internal/door"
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
		act, ok := tunnelAct{}, len(args) == 1
		if ok {
			act, ok = tunnelActs[args[0]]
		}
		if !ok {
			return reportDoorError(cmd, errors.New("say on or off: `flmnt connection tunnel on|off`"))
		}
		c, err := newDoorClient(cmd)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		ack, err := act.issue(c)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		if wantsJSON(cmd) {
			return printJSON(cmd.OutOrStdout(), ack)
		}
		if ack.Status == 200 {
			fmt.Fprintln(cmd.OutOrStdout(), act.unchanged)
			return nil
		}
		fmt.Fprintln(cmd.OutOrStdout(), act.done)
		return nil
	},
})

// tunnelAct is what `on` or `off` issues, and how its two answers read.
type tunnelAct struct {
	issue     func(*door.Client) (door.Ack, error)
	done      string
	unchanged string
}

var tunnelActs = map[string]tunnelAct{
	"on": {
		issue:     (*door.Client).DeclareTunnel,
		done:      "Tunnel declared: a guest you invited can now run `flmnt setup` through it. flmnt opens nothing; running the tunnel is yours.",
		unchanged: "Nothing to do: the tunnel is already declared.",
	},
	"off": {
		issue:     (*door.Client).WithdrawTunnel,
		done:      "Tunnel withdrawn: a guest's `flmnt setup` is refused TUNNEL_NOT_DECLARED until `flmnt connection tunnel on`.",
		unchanged: "Nothing to do: no tunnel is declared.",
	},
}

func init() {
	connectionCmd.AddCommand(connectionTunnelCmd)
}
