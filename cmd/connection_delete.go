package cmd

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

var connectionDeleteCmd = doorCommand(&cobra.Command{
	Use:   "delete <sub | invite id | connection id> [--client <client id>]",
	Short: "End a person (their invite, its code and every connection under it), or with --client one tool",
	Long: "Without --client it ends the person: the invite, its code and every connection under it. With\n" +
		"--client, or given a connection id, it ends that one tool. It asks first on a terminal; --yes\n" +
		"skips the question, and without a terminal it is refused unless --yes is given.",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := newDoorClient(cmd)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		h, err := resolveHandle(c, args[0])
		if err != nil {
			return reportDoorError(cmd, err)
		}
		if client, _ := cmd.Flags().GetString("client"); client != "" {
			h.ClientID = client
		}
		workspace, err := handleWorkspace(cmd, c, h)
		if err != nil {
			return reportDoorError(cmd, err)
		}
		what := fmt.Sprintf("%s: their invite, its code and every connection under it", h.Sub)
		if h.ClientID != "" {
			what = fmt.Sprintf("the connection of %s for %s", h.ClientID, h.Sub)
		}
		if yes, _ := cmd.Flags().GetBool("yes"); !yes {
			if !stdinIsTerminal(cmd) {
				return reportDoorError(cmd, fmt.Errorf("connection delete asks before it ends %s; pass --yes when it is not run in a terminal", what))
			}
			if !confirm(cmd, "End "+what+"?") {
				fmt.Fprintln(cmd.OutOrStdout(), "Nothing deleted.")
				return nil
			}
		}
		var status int
		if h.ClientID != "" {
			ack, derr := c.DeleteConnection(h.Sub, h.ClientID, workspace)
			status, err = ack.Status, derr
		} else {
			ack, derr := c.DeleteInvite(h.Sub, workspace)
			status, err = ack.Status, derr
		}
		if err != nil {
			return reportDoorError(cmd, err)
		}
		out := cmd.OutOrStdout()
		if wantsJSON(cmd) {
			return printJSON(out, map[string]int{"status": status})
		}
		if status == 200 {
			fmt.Fprintf(out, "Nothing to do: %s was already ended.\n", what)
			return nil
		}
		fmt.Fprintf(out, "Ended %s.\n", what)
		return nil
	},
})

// stdinIsTerminal says whether the command reads a person at a terminal, who can answer a question.
var stdinIsTerminal = func(cmd *cobra.Command) bool {
	f, ok := cmd.InOrStdin().(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// confirm asks the question on stdout and reads one line from stdin; only y/yes is a yes. A closed
// stdin is a no.
func confirm(cmd *cobra.Command, question string) bool {
	fmt.Fprint(cmd.OutOrStdout(), question+" [y/N] ")
	line, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	fmt.Fprintln(cmd.OutOrStdout())
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	return false
}

func init() {
	connectionDeleteCmd.Flags().String("client", "", "end only this tool's connection (its client id)")
	connectionDeleteCmd.Flags().String("workspace", "", "the invite's workspace (name or id), needed only when the sub holds invites in more than one")
	connectionDeleteCmd.Flags().BoolP("yes", "y", false, "end it without asking")
	connectionCmd.AddCommand(connectionDeleteCmd)
}
