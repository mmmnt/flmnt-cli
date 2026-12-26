package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/mmmnt/flmnt-cli/v2/internal/door"
	"github.com/spf13/cobra"
)

// `flmnt import <path> [--as <name>]` (rank 206, EXT-05; audit P-3), as `flmnt export` is: see export.go.

var importCmd = doorCommand(&cobra.Command{
	Use:   "import <path> [--as <name>]",
	Short: "Import an archive and wait for the outcome",
	Long: "Reads an archive from the node's exports folder (exports_path in .flmnt.json, default ~/.flmnt/exports) and\n" +
		"registers each archived workspace under its id, or one workspace under a new name with --as, then rebuilds it.\n" +
		"A bare <path> is a file name in that folder; any other path is first copied into it under its base name at\n" +
		"mode 0600, refused when that name is taken, and the copy stays. Ctrl-C stops the wait, never the import.",
	Args: cobra.ExactArgs(1),
	RunE: runImport,
})

func init() {
	importCmd.Flags().String("as", "", "register the archive's one workspace under this new name, with a fresh id")
	rootCmd.AddCommand(importCmd)
}

func runImport(cmd *cobra.Command, args []string) error {
	target := args[0]
	folder, err := nodeExportsFolder(cmd)
	if err != nil {
		return reportDoorError(cmd, err)
	}
	name := target
	if !isBareName(target) {
		name = filepath.Base(target)
		copied := filepath.Join(folder, name)
		if _, err := os.Lstat(copied); err == nil {
			return reportDoorError(cmd, fmt.Errorf("the exports folder already holds %s; rename the archive, or import that one by its name", copied))
		} else if !errors.Is(err, fs.ErrNotExist) {
			return reportDoorError(cmd, err)
		}
		if err := copyAt0600(target, copied); err != nil {
			return reportDoorError(cmd, fmt.Errorf("%s could not be copied into the exports folder: %w", target, err))
		}
	}
	c, err := newDoorClient(cmd)
	if err != nil {
		return reportDoorError(cmd, err)
	}
	as, _ := cmd.Flags().GetString("as")
	started, err := c.StartImport(name, as)
	if err != nil {
		return reportDoorError(cmd, err)
	}
	if started.Run == nil {
		return reportDoorError(cmd, errors.New("the node started an import but answered no run id"))
	}
	run := *started.Run
	out := cmd.OutOrStdout()
	if wantsJSON(cmd) {
		out = cmd.ErrOrStderr()
	}
	fmt.Fprintf(out, "Import started: run %s\n", run)
	ctx, stop := waitContext(context.Background())
	defer stop()
	outcome, absent, err := c.ImportResult(ctx, run)
	if err != nil {
		if ctx.Err() != nil && errors.Is(err, context.Canceled) {
			fmt.Fprintf(cmd.ErrOrStderr(), "Interrupted: the import (run %s) goes on, reading %s. Its workspaces are listed by `flmnt workspace list` once it ends.\n", run, filepath.Join(folder, name))
			return &exitStatus{code: interrupted, err: err}
		}
		return reportDoorError(cmd, err)
	}
	if absent != nil {
		if wantsJSON(cmd) {
			_ = printJSON(cmd.OutOrStdout(), absent)
		} else {
			fmt.Fprintf(cmd.ErrOrStderr(), "No outcome for run %s: %s\n", run, absent.Detail)
		}
		return errReported
	}
	if wantsJSON(cmd) {
		shown := *outcome
		shown.Path = hostPath(folder, outcome.Path)
		return printJSON(cmd.OutOrStdout(), shown)
	}
	fmt.Fprintf(out, "Import finished: %s, %d entries into %d workspace(s) (%s)\n", hostPath(folder, outcome.Path), outcome.Entries, len(outcome.Workspaces), outcome.At)
	for _, r := range outcome.Rebuilt {
		printImportedRebuild(out, r)
	}
	return nil
}

func printImportedRebuild(w io.Writer, r door.ImportedRebuild) {
	if r.Parity.OK {
		fmt.Fprintf(w, "  %s: replayed %d entries, parity ok\n", r.Workspace, r.Replayed)
		return
	}
	fmt.Fprintf(w, "  %s: replayed %d entries, %d parity difference(s)\n", r.Workspace, r.Replayed, len(r.Parity.Differences))
	for _, d := range r.Parity.Differences {
		fmt.Fprintf(w, "    - %s\n", d)
	}
}
