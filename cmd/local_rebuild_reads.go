package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

// `local parity` and `local progress` read the workspace's latest finished rebuild (FLMNT-SPEC-PRJ-006,
// PRJ-005; PR-4/RP-3 "Also a CLI verb"). The workspace is --workspace, else the checkout's .flmnt.json
// project_id, else the active workspace, resolved through workspaceLookup (CL-5). An Absence is data: its
// detail is printed and the command exits 0.

var localParityCmd = doorCommand(&cobra.Command{
	Use:   "parity [--workspace <name or id>]",
	Short: "The parity of the workspace's latest finished rebuild",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := newDoorClient(cmd)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		ws, err := doorWorkspace(cmd, c, true)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		result, absent, err := c.ParityOf(ws.ID)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		out := cmd.OutOrStdout()
		if wantsJSON(cmd) {
			if absent != nil {
				return printJSON(out, absent)
			}
			return printJSON(out, result)
		}
		if absent != nil {
			fmt.Fprintf(out, "No parity for %s: %s\n", ws.Name, absent.Detail)
			return nil
		}
		if result.Parity.OK {
			fmt.Fprintf(out, "Parity of %s: ok (rebuild finished %s)\n", ws.Name, result.At)
			return nil
		}
		fmt.Fprintf(out, "Parity of %s: %d difference(s) (rebuild finished %s)\n", ws.Name, len(result.Parity.Differences), result.At)
		for _, d := range result.Parity.Differences {
			fmt.Fprintf(out, "  - %s\n", d)
		}
		return nil
	},
})

var localProgressCmd = doorCommand(&cobra.Command{
	Use:   "progress [--workspace <name or id>]",
	Short: "How many entries the workspace's latest finished rebuild replayed",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := newDoorClient(cmd)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		ws, err := doorWorkspace(cmd, c, true)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		result, absent, err := c.ProgressOf(ws.ID)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		out := cmd.OutOrStdout()
		if wantsJSON(cmd) {
			if absent != nil {
				return printJSON(out, absent)
			}
			return printJSON(out, result)
		}
		if absent != nil {
			fmt.Fprintf(out, "No rebuild progress for %s: %s\n", ws.Name, absent.Detail)
			return nil
		}
		fmt.Fprintf(out, "The latest rebuild of %s replayed %d entries (finished %s)\n", ws.Name, result.Replayed, result.At)
		return nil
	},
})

func init() {
	for _, c := range []*cobra.Command{localParityCmd, localProgressCmd} {
		c.Flags().String("workspace", "", "the workspace (name or id; default: .flmnt.json project_id, else the active workspace)")
		localCmd.AddCommand(c)
	}
}
