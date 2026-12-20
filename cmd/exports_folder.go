package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/mmmnt/flmnt-cli/v2/internal/harness"
	"github.com/mmmnt/flmnt-cli/v2/internal/setup"
)

// declaredExportsFolder is the exports folder this checkout's .flmnt.json declares, resolved as `local up` resolves it
// (FLMNT-ADR-013 amendment of 2026-12-17, X1); a directory with no .flmnt.json declares the default.
func declaredExportsFolder() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	pc, err := setup.LoadProjectConfig(dir)
	if errors.Is(err, os.ErrNotExist) {
		pc = &setup.ProjectConfig{}
	} else if err != nil {
		return "", err
	}
	return harness.ExportsPath(pc, dir)
}

// printExportsFolder is `local status`'s line for the exports folder: the one the running core binds, read back from
// Docker (XP-2 (a), X5), and, when this checkout declares another, which one the node uses. With no core binding one, it
// names the declared folder and when it takes effect.
func printExportsFolder(w io.Writer) error {
	declared, err := declaredExportsFolder()
	if err != nil {
		return err
	}
	node, err := harness.NodeExportsFolder()
	if err != nil {
		fmt.Fprintf(w, "Exports folder: %s (declared; no running core binds it: it takes effect at the next `flmnt local up`)\n", declared)
		return nil
	}
	fmt.Fprintf(w, "Exports folder: %s\n", node)
	printExportsDifference(w, node, declared)
	return nil
}

// printExportsDifference says, in one line, that the node writes to a folder other than the one this checkout declares
// (XP-2 (a): a declared value that differs from the running one is reported, never silently overridden).
func printExportsDifference(w io.Writer, node, declared string) {
	if node != declared {
		fmt.Fprintf(w, "The node writes archives to %s; this checkout declares %s, which takes effect at the next `flmnt local up`.\n", node, declared)
	}
}
