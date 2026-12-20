package harness

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/mmmnt/flmnt-cli/v2/internal/home"
	"github.com/mmmnt/flmnt-cli/v2/internal/setup"
)

// ExportsTarget is the node's one exports directory inside core, a constant of core's composition (XQ-1, XQ-5), where
// `flmnt local up` binds the person's exports folder (FLMNT-ADR-013 amendment of 2026-12-17, X2).
const ExportsTarget = "/var/lib/flmnt/exports"

// ExportsService is the one service that binds the exports folder (X2, X4).
const ExportsService = "flmnt-core"

// exportsGitignore keeps every archive out of a repository when a person declares the folder inside a checkout (X1).
const exportsGitignore = "*\n!.gitignore\n"

// ExportsPath is the folder the node writes archives to (FLMNT-ADR-013 amendment of 2026-12-17, X1): the checkout's
// exports_path, a leading ~ read as the home directory and a relative path read against projectDir, the directory
// holding .flmnt.json; else ~/.flmnt/exports, beside the volumes path (bd77fa7c).
func ExportsPath(pc *setup.ProjectConfig, projectDir string) (string, error) {
	p := pc.ExportsPath
	switch {
	case p == "":
		dir, err := home.Dir()
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, "exports"), nil
	case p == "~" || strings.HasPrefix(p, "~/"):
		h, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(h, strings.TrimPrefix(p, "~")), nil
	case filepath.IsAbs(p):
		return filepath.Clean(p), nil
	default:
		return filepath.Join(projectDir, p), nil
	}
}

// MakeExportsDir creates the exports folder when it is absent, at mode 0700 and owned by the person, the node user,
// before compose runs, since a folder the daemon made would be root's (X1, X2); a folder that already exists keeps the
// person's mode. It writes the folder's .gitignore when absent and never overwrites one.
func MakeExportsDir(path string) error {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := os.MkdirAll(path, 0o700); err != nil {
			return err
		}
		if err := os.Chmod(path, 0o700); err != nil {
			return err
		}
	case err != nil:
		return err
	case !info.IsDir():
		return fmt.Errorf("the exports folder %s is not a directory (exports_path in %s)", path, setup.ProjectConfigFile)
	}
	f, err := os.OpenFile(filepath.Join(path, ".gitignore"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := f.WriteString(exportsGitignore); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
