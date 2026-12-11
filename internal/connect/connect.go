// Package connect keeps the hosts this machine connected to with `flmnt connect`: for each, the host's
// url and the code its host gave. A connect is a CLI step and issues no domain command (PRD §7.5); the
// guest's later `flmnt setup` opens the connection with the code (Open), and keeps it for a re-run or a second
// tool to reconnect with (GS-5). The file holds a secret, so it is written with mode 0600 in a 0700 directory,
// always (the founder, CL-6).
package connect

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/mmmnt/flmnt-cli/v2/internal/home"
)

// FileName is the file under the CLI's directory (~/.flmnt).
const FileName = "connections.json"

// Host is one host this machine connected to.
type Host struct {
	ServerURL string `json:"server_url"`
	Code      string `json:"code"`
}

type file struct {
	Hosts []Host `json:"hosts"`
}

// Path is where the hosts are kept.
func Path() (string, error) {
	dir, err := home.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, FileName), nil
}

// Load reads the hosts; none recorded is an empty list.
func Load() ([]Host, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON; fix or remove it and try again (it was left as it was): %w", path, err)
	}
	return f.Hosts, nil
}

// Record keeps host, replacing an earlier record for the same url. The file is replaced whole through a
// temporary file created 0600, so it is never readable by anyone else, not even mid-write.
func Record(host Host) error {
	hosts, err := Load()
	if err != nil {
		return err
	}
	kept := []Host{}
	for _, h := range hosts {
		if h.ServerURL != host.ServerURL {
			kept = append(kept, h)
		}
	}
	kept = append(kept, host)
	path, err := Path()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(file{Hosts: kept}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, FileName+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

// Find is the host recorded for origin, if any.
func Find(origin string) (Host, bool, error) {
	hosts, err := Load()
	if err != nil {
		return Host{}, false, err
	}
	for _, h := range hosts {
		if h.ServerURL == origin {
			return h, true, nil
		}
	}
	return Host{}, false, nil
}
