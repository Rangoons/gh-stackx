package cmd

import (
	"github.com/Rangoons/gh-stackx/internal/stackx"
	"github.com/spf13/cobra"
)

func pushCmd() *cobra.Command {
	var opt stackx.Options
	c := &cobra.Command{
		Use:   "push",
		Short: "Push only changed layers, each with an explicit lease, all or nothing",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return run(opt, (*stackx.App).Push)
		},
	}
	f := c.Flags()
	f.BoolVar(&opt.NoFetch, "no-fetch", false, "use the remote-tracking refs as they are")
	f.StringArrayVar(&opt.Allow, "allow", nil, "overwrite the remote's changes on this `branch` (repeatable)")
	f.StringArrayVar(&opt.AllowSize, "allow-size", nil, "accept a much larger PR diff on this `branch` (repeatable)")
	f.BoolVarP(&opt.Yes, "yes", "y", false, "push without asking")
	return c
}
