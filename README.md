# gh-stackx

Guard rails for [`gh stack`](https://github.com/github/gh-stack) when several people push to one stack.

## Why

`gh stack sync` and `gh stack push` push every branch from your local copy. On a stack you share, a stale local copy of a teammate's layer overwrites their newer commits. And when a base PR merges, GitHub restacks every remote branch, so everyone's local branches diverge.

gh-stackx looks at each layer on its own and decides, with git, whether to keep local or take remote. It pushes only the layers that changed, each with an explicit lease, and refuses a push that would drop someone else's commits.

## Install

Needs git 2.38+, [`gh`](https://cli.github.com), and the gh-stack extension:

```sh
gh extension install github/gh-stack
gh extension install Rangoons/gh-stackx
```

Until tagged releases exist, build from a clone instead:

```sh
git clone https://github.com/Rangoons/gh-stackx && cd gh-stackx
go build -o gh-stackx . && gh extension install .
```

## Commands

Run them inside a repo that has a gh stack.

| Command | What it does |
|---|---|
| `gh stackx status` | Compare every layer with the remote; show what pull and push would do, and each PR's diff size now and after a push. |
| `gh stackx pull` | Make local match the remote, but keep layers that hold your unpushed work: they are replayed on top. Backs up first; branches move only if every replay succeeds. Never pushes. |
| `gh stackx push` | Push only the layers that changed, all or nothing. Blocks a push that would drop remote commits or make a PR's diff balloon. |
| `gh stackx prune` | Delete local branches of merged PRs. Backs up first. |
| `gh stackx restore [<backup-id>]` | List backups, or reset branches to one. |

Useful flags:

- `pull --keep <branch>` / `--take <branch>`: keep local or take remote for a diverged layer pull can't decide on.
- `pull --continue` / `--abort`: resume or give up a pull paused on a conflict.
- `pull --dry-run`: show the plan, change nothing.
- `pull --autostash`: stash uncommitted changes (tracked files) before the pull and restore them after, instead of refusing. A pull paused on a conflict holds the stash until `--continue` finishes or `--abort` ends it. If restoring conflicts, the stash is kept and the output says how to recover it. Untracked files are left in place (tracked changes only, like git's `--autostash`).
- `push --allow <branch>`: push even though it drops remote commits on that branch.
- `push --allow-size <branch>`: accept a much larger PR diff on that branch.
- `push`, `prune`, `restore`: `-y`/`--yes` skips the prompt. Without a terminal and without `--yes`, they print the plan and change nothing.
- `status`, `pull`, `push`: `--no-fetch` uses the remote-tracking refs as they are.
- `--remote <name>` on any command picks the remote (default: `remote.pushDefault`, or the only remote).
- `--json` on any command prints one JSON object instead, for scripts: see [docs/json.md](docs/json.md). It never asks, so without `--yes` it reports the plan.

Exit codes: 0 ok, 1 error, 3 pull needs `--keep`/`--take` or a conflict is waiting, 4 push blocked.

Run `gh stackx <command> --help` for the full list. Words like *layer*, *restacked* and *diverged* are defined in [GLOSSARY.md](GLOSSARY.md).

## License

MIT
