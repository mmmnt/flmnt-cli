package cmd

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"
)

// `flmnt local rebuild` (rank 205, EXT-05; audit P-2; PRD §6.2 Data) starts a rebuild of the workspace's projections
// and waits on its result (Q3 (a), flmnt decision 1f8fcc61: Ctrl-C leaves the run going, and there is no --no-wait).
// The workspace is --workspace, resolved through workspaceLookup (CD-8), else the checkout's .flmnt.json project_id.
// Exit status: 0 on an outcome, 1 on a refusal or an Absence, 130 on Ctrl-C after saying how to read the run.

var localRebuildCmd = doorCommand(&cobra.Command{
	Use:   "rebuild [--workspace <name or id>]",
	Short: "Rebuild the workspace's projections and wait for the outcome",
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
		started, err := c.StartRebuild(ws.ID)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		if started.Run == nil {
			return reportDoorError(cmd, fmt.Errorf("the node started a rebuild of %s but answered no run id", ws.Name))
		}
		run := *started.Run
		out := cmd.OutOrStdout()
		if wantsJSON(cmd) {
			out = cmd.ErrOrStderr()
		}
		fmt.Fprintf(out, "Rebuild started: run %s\n", run)
		ctx, stop := waitContext(context.Background())
		defer stop()
		outcome, absent, err := c.RebuildResult(ctx, run)
		if err != nil {
			if ctx.Err() != nil && errors.Is(err, context.Canceled) {
				fmt.Fprintf(cmd.ErrOrStderr(), "Interrupted: the rebuild (run %s) goes on. Read it with `flmnt local progress --workspace %s` and `flmnt local parity --workspace %s`.\n", run, ws.ID, ws.ID)
				return &exitStatus{code: interrupted, err: err}
			}
			return reportDoorError(cmd, err)
		}
		if wantsJSON(cmd) {
			if absent != nil {
				_ = printJSON(cmd.OutOrStdout(), absent)
				return errReported
			}
			return printJSON(cmd.OutOrStdout(), outcome)
		}
		if absent != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "No outcome for run %s: %s\n", run, absent.Detail)
			return errReported
		}
		if outcome.Parity.OK {
			fmt.Fprintf(out, "Rebuild of %s finished: replayed %d entries, parity ok (%s)\n", ws.Name, outcome.Replayed, outcome.At)
			return nil
		}
		fmt.Fprintf(out, "Rebuild of %s finished: replayed %d entries, %d parity difference(s) (%s)\n", ws.Name, outcome.Replayed, len(outcome.Parity.Differences), outcome.At)
		for _, d := range outcome.Parity.Differences {
			fmt.Fprintf(out, "  - %s\n", d)
		}
		return nil
	},
})

func init() {
	localRebuildCmd.Flags().String("workspace", "", "the workspace (name or id; default: .flmnt.json project_id)")
	localCmd.AddCommand(localRebuildCmd)
}
