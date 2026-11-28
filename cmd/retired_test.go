package cmd

import "testing"

/*
The founder, CL-2 "remove them": `link`, `local claim` and the auth-header helper are removed (PRD

	§6.2), and stay removed after the 2026-11-28 ruling that brought `local approve` and `login
	--local`'s device grant back (flmnt f45a002b, 78e9695d). Each is an unknown command.
*/
func TestTheRetiredCommandsAreGone(t *testing.T) {
	for _, c := range []string{"claim"} {
		for _, sub := range localCmd.Commands() {
			if sub.Name() == c {
				t.Errorf("flmnt local %s is still a command", c)
			}
		}
	}
	for _, sub := range rootCmd.Commands() {
		if sub.Name() == "link" || sub.Name() == "mcp" {
			t.Errorf("flmnt %s is still a command", sub.Name())
		}
	}
}
