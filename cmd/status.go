package cmd

import (
	"github.com/Rangoons/gh-stackx/internal/stackx"
	"github.com/spf13/cobra"
)

func statusCmd() *cobra.Command {
	var opt stackx.Options
	c := &cobra.Command{
		Use:   "status",
		Short: "Compare every layer with GitHub; show what pull and push would do",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return run(opt, (*stackx.App).Status)
		},
	}
	c.Flags().BoolVar(&opt.NoFetch, "no-fetch", false, "use the remote-tracking refs as they are")
	c.Flags().BoolVar(&opt.Proto, "proto", false, "PROTOTYPE: switch between status layouts")
	c.Flags().BoolVar(&opt.Demo, "demo", false, "PROTOTYPE: use a demo stack with every state")
	_ = c.Flags().MarkHidden("proto")
	_ = c.Flags().MarkHidden("demo")
	return c
}
