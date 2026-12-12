package cmd

import (
	"fmt"

	"github.com/mmmnt/flmnt-cli/v2/internal/harness"
	"github.com/spf13/cobra"
)

var localUpdateCmd = &cobra.Command{
	Use:   "update",
	Short: "Move the local node's baseline to a newer flmnt release",
	Long: "Fetches the baseline (compose.yaml and the evidence bundle, with their signatures) of flmnt's latest\n" +
		"release, or of the one --release names, verifies both against flmnt's release key, and only then replaces\n" +
		"the cached baseline (~/.flmnt/harness). Nothing changes when a file cannot be fetched or does not verify.\n" +
		"The running node keeps its containers until the next `flmnt local up` (FLMNT-ADR-013 SL-2).",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		tag, _ := cmd.Flags().GetString("release")
		if tag == "" {
			latest, err := harness.LatestRelease()
			if err != nil {
				return err
			}
			tag = latest
		}
		from := harness.CachedRelease()
		if from != "" && !harness.Newer(tag, from) {
			return fmt.Errorf("flmnt %s is not newer than the cached baseline's %s; nothing changed", tag, from)
		}
		if err := harness.FetchBaseline(tag); err != nil {
			return err
		}
		if from == "" {
			from = "no recorded release"
		}
		fmt.Fprintf(cmd.OutOrStdout(), "The local node's baseline moved from %s to flmnt %s; `flmnt local up` runs it.\n", from, tag)
		return nil
	},
}

func init() {
	localUpdateCmd.Flags().String("release", "", "the flmnt release tag to move to (default: the latest)")
	localCmd.AddCommand(localUpdateCmd)
}
