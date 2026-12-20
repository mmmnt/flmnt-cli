package cmd

import (
	"context"
	"errors"
	"fmt"

	"github.com/mmmnt/flmnt-cli/v2/internal/auth"
	"github.com/mmmnt/flmnt-cli/v2/internal/door"
	"github.com/mmmnt/flmnt-cli/v2/internal/identity"
	"github.com/spf13/cobra"
)

// On this machine (a loopback server) the workspace verbs reach the node's own registry through the door (MR-14):
// listWorkspaces, registerWorkspace, renameWorkspace and deleteWorkspace (FLMNT-SPEC-SRV-005, rank 184), each under
// the node-level token the host credential asks for naming no workspace (FW-2, flmnt decision baf7315c), so a fresh
// node with none still answers.

// newNodeDoorClient is the door client authenticated node-level with the keychain's host credential (HA-1).
var newNodeDoorClient = func(cmd *cobra.Command) (*door.Client, error) {
	cred, err := identity.HostCredential()
	if err != nil {
		return nil, err
	}
	return door.NewAuthenticated(resolveDoorEndpoint(cmd), door.Auth{Credential: cred, Host: doorHost(cmd), NodeLevel: true})
}

// localWorkspace resolves a name or an id against the node's live workspaces.
func localWorkspace(c *door.Client, arg string) (door.Workspace, error) {
	wss, err := c.ListWorkspaces()
	if err != nil {
		return door.Workspace{}, err
	}
	for _, ws := range wss {
		if ws.ID == arg || ws.Name == arg {
			return ws, nil
		}
	}
	return door.Workspace{}, fmt.Errorf("workspace not found: %s", arg)
}

func localWorkspaceList(cmd *cobra.Command) error {
	c, err := newNodeDoorClient(cmd)
	if err != nil {
		return err
	}
	wss, err := c.ListWorkspaces()
	if err != nil {
		return reportDoorError(cmd, err)
	}
	cfg, _ := auth.LoadConfig()
	for _, ws := range wss {
		marker := " "
		if ws.ID == cfg.ActiveWorkspaceID {
			marker = "*"
		}
		fmt.Fprintf(cmd.OutOrStdout(), "%s %-24s %s\n", marker, ws.Name, ws.ID)
	}
	return nil
}

func localWorkspaceCreate(cmd *cobra.Command, name string) error {
	c, err := newNodeDoorClient(cmd)
	if err != nil {
		return err
	}
	registered, err := c.RegisterWorkspace(name)
	if err != nil {
		return reportDoorError(cmd, err)
	}
	if registered.ID == nil {
		return fmt.Errorf("the node registered %s but answered no id", name)
	}
	cfg, _ := auth.LoadConfig()
	cfg.ActiveWorkspaceID = *registered.ID
	cfg.ActiveWorkspaceName = name
	_ = auth.SaveConfig(cfg)
	fmt.Fprintf(cmd.OutOrStdout(), "Created workspace %s (%s) — now active\n", name, *registered.ID)
	return nil
}

func localWorkspaceUse(cmd *cobra.Command, arg string) error {
	c, err := newNodeDoorClient(cmd)
	if err != nil {
		return err
	}
	ws, err := localWorkspace(c, arg)
	if err != nil {
		return reportDoorError(cmd, err)
	}
	cfg, _ := auth.LoadConfig()
	cfg.ActiveWorkspaceID = ws.ID
	cfg.ActiveWorkspaceName = ws.Name
	if err := auth.SaveConfig(cfg); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Active workspace: %s (%s)\n", ws.Name, ws.ID)
	return nil
}

func localWorkspaceRename(cmd *cobra.Command, arg, name string) error {
	c, err := newNodeDoorClient(cmd)
	if err != nil {
		return err
	}
	ws, err := localWorkspace(c, arg)
	if err != nil {
		return reportDoorError(cmd, err)
	}
	if _, err := c.RenameWorkspace(ws.ID, name); err != nil {
		return reportDoorError(cmd, err)
	}
	cfg, _ := auth.LoadConfig()
	if cfg.ActiveWorkspaceID == ws.ID {
		cfg.ActiveWorkspaceName = name
		_ = auth.SaveConfig(cfg)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Renamed: %s → %s\n", arg, name)
	return nil
}

func localWorkspaceDelete(cmd *cobra.Command, arg string) error {
	// The verb says how the door answered itself (CL-3, CL-4); cobra adds nothing.
	cmd.SilenceErrors = true
	c, err := newNodeDoorClient(cmd)
	if err != nil {
		return reportDoorError(cmd, err)
	}
	ws, err := localWorkspace(c, arg)
	if err != nil {
		return reportDoorError(cmd, err)
	}
	if _, err := c.DeleteWorkspace(ws.ID); err != nil {
		return reportDoorError(cmd, err)
	}
	// A deletion has no run id: deletionResult keys on the workspace (rank 207, EXT-05; Q3 (a), flmnt decision
	// 1f8fcc61: Ctrl-C leaves the Erasure going, and there is no --no-wait).
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Deletion of %s started: workspace %s\n", ws.Name, ws.ID)
	ctx, stop := waitContext(context.Background())
	defer stop()
	outcome, absent, err := c.DeletionResult(ctx, ws.ID)
	if err != nil {
		if ctx.Err() != nil && errors.Is(err, context.Canceled) {
			fmt.Fprintf(cmd.ErrOrStderr(), "Interrupted: the deletion of %s (%s) goes on; `flmnt workspace list` no longer lists it once it has finished.\n", ws.Name, ws.ID)
			return &exitStatus{code: interrupted, err: err}
		}
		return reportDoorError(cmd, err)
	}
	if absent != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "No outcome for the deletion of %s: %s\n", ws.Name, absent.Detail)
		return errReported
	}
	// The active workspace is cleared only once the Erasure has finished.
	cfg, _ := auth.LoadConfig()
	if cfg.ActiveWorkspaceID == ws.ID {
		cfg.ActiveWorkspaceID = ""
		cfg.ActiveWorkspaceName = ""
		_ = auth.SaveConfig(cfg)
	}
	fmt.Fprintf(out, "Deleted %s: %d stream(s) purged (%s)\n", ws.Name, len(outcome.Streams), outcome.At)
	return nil
}
