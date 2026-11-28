package cmd

import "github.com/spf13/cobra"

// localCmd groups the operations on the local flmnt node: running its stack (up, down, status,
// compose), approving a pending sign-in on its broker for the local login (approve), and reading its
// latest rebuild (parity, progress).
var localCmd = &cobra.Command{
	Use:   "local",
	Short: "Operations on the local flmnt harness",
}

func init() {
	rootCmd.AddCommand(localCmd)
}
