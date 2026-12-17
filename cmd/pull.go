package cmd

import (
	"github.com/Rangoons/gh-stackx/internal/stackx"
	"github.com/spf13/cobra"
)

func pullCmd() *cobra.Command {
	var opt stackx.Options
	c := &cobra.Command{
		Use:   "pull",
		Short: "Make local match the remote, keeping layers with unpushed local work",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return run(opt, (*stackx.App).Pull)
		},
	}
	f := c.Flags()
	f.BoolVar(&opt.NoFetch, "no-fetch", false, "use the remote-tracking refs as they are")
	f.StringArrayVar(&opt.Keep, "keep", nil, "local copy wins for this `branch` (repeatable)")
	f.StringArrayVar(&opt.Take, "take", nil, "the remote's copy wins for this `branch` (repeatable)")
	f.BoolVar(&opt.DryRun, "dry-run", false, "show the plan; change nothing")
	f.BoolVar(&opt.Continue, "continue", false, "resume after resolving a conflict")
	f.BoolVar(&opt.Abort, "abort", false, "give up a paused pull; no branch moves")
	f.BoolVar(&opt.Autostash, "autostash", false, "stash uncommitted changes first and restore them after, instead of refusing")
	c.MarkFlagsMutuallyExclusive("continue", "abort")
	return c
}
