package cmd

import (
	"github.com/Rangoons/gh-stackx/internal/stackx"
	"github.com/spf13/cobra"
)

func pruneCmd() *cobra.Command {
	var opt stackx.Options
	c := &cobra.Command{
		Use:   "prune",
		Short: "Delete local branches of merged PRs (backed up first)",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return run(opt, (*stackx.App).Prune)
		},
	}
	c.Flags().BoolVarP(&opt.Yes, "yes", "y", false, "delete without asking")
	return c
}
