package cmd

import (
	"github.com/Rangoons/gh-stackx/internal/stackx"
	"github.com/spf13/cobra"
)

func restoreCmd() *cobra.Command {
	var opt stackx.Options
	c := &cobra.Command{
		Use:   "restore [<backup-id>]",
		Short: "List backups, or reset branches to one",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if len(args) == 1 {
				opt.BackupID = args[0]
			}
			return run(opt, (*stackx.App).Restore)
		},
	}
	c.Flags().BoolVarP(&opt.Yes, "yes", "y", false, "reset without asking")
	return c
}
