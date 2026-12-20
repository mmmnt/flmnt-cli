package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/mmmnt/flmnt-cli/v2/internal/harness"
	"github.com/spf13/cobra"
)

// `flmnt export <path> [--workspace <name or id>]` and `flmnt import <path> [--as <name>]` (rank 206, EXT-05; audit
// P-3; PRD §6.2 Data as amended by §14.46). Each sends its run start with a bare file name in the node's one exports
// directory (XQ-1, c927cc37), prints the run id, then waits on the run's result (Q3 (a), 1f8fcc61: Ctrl-C leaves the run
// going, and there is no --no-wait). The archive's host path is the node's exports folder, read from the running core's
// bind and never from this checkout's file (XP-2 (a), ac216ce8), joined with the outcome's base name (X5). <path> reads
// as XP-1 (a) rules: a bare name stays in the folder; any other path is moved out after an export, or copied in before
// an import, at mode 0600 (SEC-15). Exit status: 0 on an outcome, 1 on a refusal or an Absence, 130 on Ctrl-C.

var exportCmd = doorCommand(&cobra.Command{
	Use:   "export <path> [--workspace <name or id>]",
	Short: "Export every workspace, or the one named, to an archive and wait for the outcome",
	Long: "Writes the snapshot of every workspace, or of the one --workspace names, never the session's, into the\n" +
		"node's exports folder (exports_path in .flmnt.json, default ~/.flmnt/exports), and prints the archive's full\n" +
		"path. A bare <path> is a file name in that folder; any other path is exported under its base name, then moved\n" +
		"there at mode 0600. The folder is the one the running node binds; when this checkout declares another, that is\n" +
		"said. Ctrl-C stops the wait, never the export.",
	Args: cobra.ExactArgs(1),
	RunE: runExport,
})

func init() {
	exportCmd.Flags().String("workspace", "", "the workspace to export (name or id; default: every live workspace)")
	rootCmd.AddCommand(exportCmd)
}

// isBareName is XP-1's reading of <path>: a name with no directory in it is a file name in the exports folder.
func isBareName(p string) bool {
	return !strings.ContainsRune(p, '/') && !strings.ContainsRune(p, filepath.Separator)
}

// nodeExportsFolder is the folder the running core binds (XP-2 (a)); when this checkout declares another, it says
// which one the node uses, on stderr. With no core binding one, nothing can be written or read, and nothing is sent.
func nodeExportsFolder(cmd *cobra.Command) (string, error) {
	folder, err := harness.NodeExportsFolder()
	if errors.Is(err, harness.ErrNoExportsBind) {
		return "", errors.New("no running node binds an exports folder, so it has nowhere to write or read an archive: run `flmnt local up` with a release that binds it (FLMNT-SCAF-38), then run this again")
	}
	if err != nil {
		return "", err
	}
	if declared, err := declaredExportsFolder(); err == nil {
		printExportsDifference(cmd.ErrOrStderr(), folder, declared)
	}
	return folder, nil
}

// hostPath is the archive's path on this machine: the node's folder joined with the base name of the path core
// answered inside its exports directory (X5).
func hostPath(folder, inCore string) string {
	return filepath.Join(folder, path.Base(inCore))
}

// copyAt0600 copies src to dst, which must not exist, at mode 0600, and syncs it to disk; a partial copy is removed.
func copyAt0600(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Chmod(0o600)
	}
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(dst)
	}
	return err
}

func runExport(cmd *cobra.Command, args []string) error {
	target := args[0]
	name, dest := target, ""
	if !isBareName(target) {
		abs, err := filepath.Abs(target)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		name, dest = filepath.Base(abs), abs
		if _, err := os.Lstat(dest); err == nil {
			return reportDoorError(cmd, fmt.Errorf("%s already exists; flmnt export never overwrites a file", dest))
		} else if !errors.Is(err, fs.ErrNotExist) {
			return reportDoorError(cmd, err)
		}
	}
	folder, err := nodeExportsFolder(cmd)
	if err != nil {
		return reportDoorError(cmd, err)
	}
	c, err := newDoorClient(cmd)
	if err != nil {
		return reportDoorError(cmd, err)
	}
	workspace, _ := cmd.Flags().GetString("workspace")
	started, err := c.StartExport(name, workspace)
	if err != nil {
		return reportDoorError(cmd, err)
	}
	if started.Run == nil {
		return reportDoorError(cmd, errors.New("the node started an export but answered no run id"))
	}
	run := *started.Run
	out := cmd.OutOrStdout()
	if wantsJSON(cmd) {
		out = cmd.ErrOrStderr()
	}
	fmt.Fprintf(out, "Export started: run %s\n", run)
	ctx, stop := waitContext(context.Background())
	defer stop()
	outcome, absent, err := c.ExportResult(ctx, run)
	if err != nil {
		if ctx.Err() != nil && errors.Is(err, context.Canceled) {
			msg := fmt.Sprintf("Interrupted: the export (run %s) goes on, and its archive lands at %s.", run, filepath.Join(folder, name))
			if dest != "" {
				msg += fmt.Sprintf(" It is not moved to %s.", dest)
			}
			fmt.Fprintln(cmd.ErrOrStderr(), msg)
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
	archive := hostPath(folder, outcome.Path)
	if dest != "" {
		if err := copyAt0600(archive, dest); err != nil {
			return reportDoorError(cmd, fmt.Errorf("the export finished at %s, but it could not be moved to %s: %w", archive, dest, err))
		}
		if err := os.Remove(archive); err != nil {
			return reportDoorError(cmd, fmt.Errorf("the archive was copied to %s, but its copy at %s could not be removed: %w", dest, archive, err))
		}
		archive = dest
	}
	if wantsJSON(cmd) {
		shown := *outcome
		shown.Path = archive
		return printJSON(cmd.OutOrStdout(), shown)
	}
	fmt.Fprintf(out, "Export finished: %s (%d workspace(s), %s)\n", archive, len(outcome.Workspaces), outcome.At)
	return nil
}
