// Package cmd holds the cobra commands. Each one fills stackx.Options and runs
// the matching stackx.App method.
package cmd

import (
	"errors"
	"fmt"
	"os"

	"github.com/Rangoons/gh-stackx/internal/stackx"
	"github.com/spf13/cobra"
)

// version is overridden at release by -ldflags -X from the tag (see .github/workflows/release.yml).
var version = "0.2.0"

var (
	remote  string
	jsonOut bool
)

// Execute runs the CLI and exits with stackx's exit codes.
func Execute() {
	root := &cobra.Command{
		Use:     "stackx",
		Short:   "Guard rails for gh stack when several people push to one stack",
		Long:    long,
		Version: version,
		Annotations: map[string]string{
			cobra.CommandDisplayNameAnnotation: "gh stackx",
		},
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().StringVar(&remote, "remote", "", "remote to use (default: remote.pushDefault, or the only remote)")
	root.PersistentFlags().BoolVar(&jsonOut, "json", false, "print one JSON object on stdout (docs/json.md); never asks")
	root.AddCommand(statusCmd(), pullCmd(), pushCmd(), pruneCmd(), restoreCmd())
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetVersionTemplate("{{.Version}}\n")

	err := root.Execute()
	if err == nil {
		return
	}
	var ee *stackx.ExitError
	if errors.As(err, &ee) {
		if ee.Msg != "" {
			fmt.Fprintf(os.Stderr, "gh stackx: %s\n", ee.Msg)
		}
		os.Exit(ee.Code)
	}
	fmt.Fprintf(os.Stderr, "gh stackx: %v\n", err)
	os.Exit(1)
}

// run builds an App in the current directory and calls fn on it.
func run(opt stackx.Options, fn func(*stackx.App) error) error {
	opt.Remote, opt.JSON = remote, jsonOut
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	app, err := stackx.New(dir, opt)
	if err != nil {
		return err
	}
	return fn(app)
}

const long = `gh stackx: guard rails for gh stack when several people push to one stack

status   Compare every layer with the remote and show what pull and push
         would do, each PR's diff size now, and its size if you pushed.
pull     Make local match the remote but keep layers that hold your own
         unpushed work. Layers without local work take the remote's copy;
         layers with local work are replayed on top. Branch refs only move
         once every replay has succeeded. Backs up first. Never pushes. When
         the remote's stack has layers on top that yours lacks, adds them
         after the replays (gh stack unstack --local, then gh stack
         checkout). When the shapes differ (layers removed or reordered),
         refuses: use gh stack sync.
push     Push only the layers that changed, each with an explicit lease, all
         or nothing. Refuses while the remote has changes you haven't pulled
         (any layer pull would move; run pull first) or the shapes differ.
         Refuses when a push would drop commits or edits that the remote has
         and you don't (--allow <branch> overrides), or when a PR's diff would
         grow far past its current size (--allow-size <branch> overrides).
prune    Delete local branches of merged PRs, like ` + "`gh stack sync --prune`" + `
         without the sync. Backs up first.
restore  List backups, or reset branches to one.

With --json, every command prints one JSON object on stdout instead (exit 0,
3 and 4; nothing on exit 1), the stable interface for scripts: see docs/json.md.

Exit codes: 0 ok, 1 error, 3 pull needs --keep/--take or a rebase conflict is
waiting, 4 push blocked by a guard.`
