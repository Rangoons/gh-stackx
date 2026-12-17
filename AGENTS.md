# gh-stackx: Agent Instructions

A `gh` extension layered on [`github/gh-stack`](https://github.com/github/gh-stack) for stacks that several engineers push to. `gh stack sync` and `gh stack push` push every branch from local state, so a stale local copy of a teammate's layer overwrites their newer commits; and when a base PR merges, GitHub restacks every remote branch and each collaborator's local copy diverges. stackx decides per layer, with git, which side's copy to keep, and pushes only what changed, each branch with an explicit lease.

stackx reads `gh stack view --json` and owns only its own state (below). gh-stack's stack file, locks and journals under `<common-dir>/gh-stack*` belong to gh-stack: read them through `gh stack`, and change stacks through `gh stack` commands.

Requires git 2.38+ and `gh` with `github/gh-stack` installed.

## Status

stackx began as a bash script, kept in the author's dotfiles at `claude/.claude/skills/gh-stackx/gh-stackx`. The Go port is done: same commands, flags, exit codes, output and state, checked line for line against the bash script.

Work now follows `docs/SPEC.md`. Stage 1 ships the port and adds behaviour the bash script lacks: push names the PR owner when it isn't you, push refuses while out of sync, the remote's shape is checked through the stacks API (pull adds layers added on the remote), and bug 2 (#10, range-diff pairing) is fixed. Stage 2 restyles the output, so bash parity has retired: golden-output tests (`test/golden`) take its place.

## Build and test

```sh
go build -o gh-stackx .     # the binary test/run.sh and `gh extension install .` expect
go vet ./...                # before tests
go test ./...
bash test/run.sh            # sandbox scenarios (needs jq and script); exits 1 if a check fails or output differs from test/golden
UPDATE_GOLDEN=1 bash test/run.sh   # rewrite test/golden after an intended output change
```

`test/run.sh` also compares the output of every step with `test/golden/NN-<step>.txt`, after normalising the sandbox path, backup ids and times, SHAs, and the git lines that differ between git versions (`hint:` advice, the `# ` in `Could not apply`) (a test clock dates the commits, so runs are repeatable; the script wraps `git` to advance it, and runs stackx on it through `STACKX_NOW`, a tick per run, so backups' ages repeat too). An output change shows up as a golden diff: rewrite the goldens and commit them with the change, so the review sees the new output. Adding, removing or renaming a step renumbers the files after it.

Plain mode (D4) is checked twice. The scenarios run piped, so every golden is plain output, and the run fails if anything it printed holds an escape code. The last step runs each command on a terminal through `script` (`on_tty`: util-linux or BSD syntax) with `NO_COLOR` set, and checks each output for escape codes; it keeps that output out of the log and the goldens, since `script` echoes input differently by platform. Git ignores `NO_COLOR`, so `Git.Passthrough` (git push on the user's terminal) turns git's colours off itself.

Install locally: `gh extension remove stackx; gh extension install .` (the bash version may already hold the name).

`test/run.sh` builds throwaway repos with a bare "GitHub" remote and fakes gh through four env hooks, which tests may use and production code must keep honouring:

- `STACKX_STACK_JSON=<file>`: read this instead of `gh stack view --json`.
- `STACKX_NO_GH=1`: skip the GitHub PR query.
- `STACKX_PR_JSON=<file>`: read this as the PR query's response (`{"data":{"viewer":{"login":...},"repository":{"p<N>":{additions deletions changedFiles baseRefName author{login}}}}}`) instead of calling `gh api graphql`; takes precedence over `STACKX_NO_GH`. A missing file acts as a failed query.
- `STACKX_STACKS_JSON=<file>`: read this as the stacks API response (`GET repos/{owner}/{repo}/stacks?pull_request=<n>`: `[{"number":7,"pull_requests":[{"number":11,"merged_at":null,"head":{"ref":"c1","sha":"..."}},...]}]`, bottom first) instead of calling `gh api`; takes precedence over `STACKX_NO_GH`, which otherwise skips the shape check. A missing file acts as a failed call.

A fifth hook sets the clock: `STACKX_NOW=<unix seconds>` is the time stackx dates a new backup's id with and reckons restore's ages from (`App.Now`; Go tests set `Now` directly). Code never reads the wall clock any other way.

The gh-stack commands stackx runs itself (`gh stack unstack --local` and `gh stack checkout <n>` when pull adds layers from the remote) go to a stub `gh` on `PATH` in the shape scenarios: it logs its arguments to `$GH_LOG` and, on checkout, creates the layers in `$CHECKOUT_LAYERS`, copies `$CHECKOUT_JSON` over `$STACKX_STACK_JSON` and switches to the top layer, as gh-stack does.

New behaviour gets a scenario in `test/run.sh` with `check` assertions (`jrun` runs a command with `--json`, printing the report a line per layer, and `jcheck` asserts a jq filter on it), plus Go unit tests for pure logic (range-diff and shortstat parsing, base selection). Tests use real git in `t.TempDir()` repos, not mocks: the logic under test is git's answer.

## Releasing

Push a `v*` tag on `main` (e.g. `git tag v0.3.0 && git push origin v0.3.0`). `.github/workflows/release.yml` runs `cli/gh-extension-precompile`, which cross-compiles the binaries `gh extension install Rangoons/gh-stackx` downloads, attaches them to a GitHub release, and stamps `cmd.version` with the tag minus its `v`. The `version` in `cmd/root.go` is only the fallback for local builds; bump it with the tag.

## Layout

Follows gh-stack's conventions so the two read alike: `main.go` calls `cmd.Execute()`; one cobra command per file in `cmd/`; the engine in `internal/stackx`, which shells out to git through `internal/stackx/git.go`. Every style lives in `internal/theme` (spec 2.3): code elsewhere renders through `a.styles()` (the theme for `a.Out`, plain unless it is a terminal) and its meaning-named styles (`Push`, `Pull`, `Decide`, ...), state glyphs and words, step marks (`Mark`: running, done, failed), `Bold`, and `Card` / `Cards` (a column of boxes at one width), and reads `Live` (a terminal, where a progress line is rewritten in place); it never names a colour, imports lipgloss or writes an escape code, and a test in `internal/theme` fails if it does. Colours are the 16 ANSI indexes only, through `ansi(n)`.

## Contract with the skill

A Claude skill drives stackx (in the dotfiles, `claude/.claude/skills/gh-stackx/SKILL.md`). It relies on:

- **Exit codes**: 0 ok, 1 error, 3 pull needs `--keep`/`--take` or a rebase conflict is waiting, 4 push blocked by a guard. These differ from gh-stack's codes on purpose; keep them.
- **No terminal means no change**: `push`, `prune` and `restore` without `--yes` and without a terminal print the plan, change nothing, and exit 0.
- **Plain output when piped**: colour and styling only on a terminal, and never when `NO_COLOR` is set.
- **`--json` is the stable interface** (`docs/json.md`): change its fields only as its Versioning section allows, and update `docs/json.md` and the goldens with them.

- **A paused gh-stack operation** (spec 4.5, #30): `pull` (also `--continue`), `push`, `prune` and `restore <id>` (listing backups is fine) refuse with exit 1, plain text on stderr and nothing on stdout (`--json` included), when `<common-dir>/gh-stack-rebase-state` or `<common-dir>/gh-stack-modify-state` exists: `a gh-stack rebase is paused (<path>): run gh stack rebase --continue or gh stack rebase --abort`, or the same with `modify`. The common dir is shared by worktrees, so a pause in another worktree counts. A modify journal whose `phase` is `pending_submit` doesn't block, and an unreadable modify journal does; nothing else is read from the journals, and they are never written. `status` still works and prints the same line among its notes. `pull --abort` is not refused (it moves no branch).
- **New in stage 1, for the skill to learn** (SKILL.md is updated by #17): push exits 4 with `out of sync: <branch> (<reason>)` lines while pull would move a branch; when the shapes differ, pull exits 1 and push exits 4 with "the remote's stack differs from yours: run gh stack sync"; push prints `Not your PR: ...` and `owner unknown: ...` lines above its confirmation; pull prints "Adding the remote's layers ..." when it adds layers added on the remote, now after every replay has succeeded (#33); status prints `not on parent: <branch> doesn't contain <parent> on the remote; ask @<owner> to restack it` (or `ask its owner to restack it` when the owner is unknown, `restack it: gh stack rebase` when it's yours) for a remote layer not on its parent, and pull prints the same line for the same layers and exits 1 (#32).
- **New in stage 2 (#12), for the skill to learn**: `prune` deletes `refs/stackx/synced/<b>` and `refs/stackx/synced-base/<b>` for each branch it deletes (backups stay), so a branch brought back by `restore` has no last sync until status or pull records one. No output line changed.
- **New in stage 2, for the skill to learn** (also by #17; the skill still ships the bash script, whose words haven't changed): the GLOSSARY words (#22).
  - States: `in sync` (was `in-sync`); `local-commits` and `remote-commits` are gone, shown as `ahead` / `behind` with `, rebased` after the count.
  - Every table is gone (status's in #23, pull's and push's in #27, below), and with them the `vs remote` column.
  - The pull choices: `keep local`, `take remote` (was `take GitHub`), `decide` (was `DECIDE`), `no change` (was `-`); `--json`'s `pullChoice` spells them as slugs. A layer restacked on the remote is `take remote`.
  - The reason without a last sync is `no last sync` (was `no sync record`), on the cards of status and pull.
  - Lines that meant the remote copy: `Nothing to push: every layer matches the remote.`, push's block note `the remote has changes you don't (...)`, `--take <branch>: the remote has no such branch`. Help text says "the remote" too.
  - Lines about the PR query or the stacks API now say GitHub, as #18 decided: `owner unknown: couldn't reach GitHub` (was `... the remote`), and the warnings `could not read PR sizes from GitHub` and `couldn't check the stack's shape on GitHub`.
  - `--json` on every command (#24, `docs/json.md`), for the skill to read instead of the human output: one JSON object on stdout for exits 0, 3 and 4, nothing on stdout for exit 1 (the error is on stderr). It never asks: `push`, `prune` and `restore` without `--yes` report the plan. `status`, `pull`, `push` and `prune` print one report: `verdict` (`in-sync`, `ahead`, `out-of-sync`, `shapes-differ`), `next` (`decide`, `pull`, `push`, `restack`, `sync`, `none`; pruning is read from `layers[].prunable`), `shape`, `warnings`, and `layers` bottom first, each with `state`, `pullChoice`, `why`, `commits`, `pr` (`owner`, `mine`), `notOnParent`, `diff.now`/`diff.afterPush`, and both sides' heads and bases (`local`, `remote`, `lastSync`) for `git range-diff`. Then the command's section: `pull` (`applied`, `backup`, `moved`, `shapeImported`, and `conflict` with the layer and files on a conflict), `push` (`applied`, an entry per layer with `kind` and `blocked` `{reason, override}`, the flag that lifts it), `prune` (`applied`, `backup`, `deleted`, `kept`). `restore` prints `{backups, restored}` instead. The skill reads exit 3's decision from `pullChoice: "decide"` and its conflict from `pull.conflict`, exit 4's reasons from `push.layers[].blocked` (none when `shape` is `differs`), and what to run from `next`.
  - Status's view (#23, spec 2.4) replaces its table. A verdict line: `In sync.`, `Ahead of the remote.`, `Out of sync.` or `Shapes differ.`, then `<n> layers · <trunk> on <remote>` and ` · local <trunk> is <n> commit(s) behind`. Cards under `You decide (<n>)`, `Pull takes the remote (<n>)` and `Push sends local (<n>)`, top layer first: boxes holding the branch, `#<pr>`, `@me` or `@<owner>`, `(here)`; the state's glyph and words (`ahead: 1 local commit, rebased`, `restacked: same changes, rebased on the remote`, `remote-only: added to the stack on the remote`, ...); `PR diff: 6 files, +210 −40  → after push: ...` (a true minus; `PR diff after push: ...` when the PR's size is unknown); for a layer to decide, its reason (`no last sync`), `compare: git range-diff <rb>..<r> <lb>..<l>` and `keep local: --keep <b>   take remote: --take <b>`. Then `Nothing to do  ✓ b2   ? b3 (missing)   ● b1 (merged, prunable)`, the notes (the trunk note, `not on parent: ...`, both shapes when they differ), and `Next: <command>`: `gh stack sync (...)`, `gh stackx pull --keep <b> or --take <b>`, `gh stackx pull, deciding <b> and <b> with --keep or --take`, `gh stackx pull`, `gh stackx push`, `gh stackx prune`, or `nothing to do`; while pull is next and a layer isn't on its parent, `gh stack rebase`, `ask @<owner> to restack <branch>` or `ask its owner to restack <branch>`. Gone from status: the table, the `Decide:` block, `Local matches the remote.`, `The remote's stack has layers yours lacks: ...`, `Local <trunk> is behind ...: git fetch ...` and `Merged branches still exist locally: gh stackx prune`.
  - Pull's and push's plans (#27, spec 2.5) replace their tables, in status's style: the verdict line, cards top layer first, then the `Nothing to do  ...` line.
    - Pull's groups: `You decide (<n>)`, `Pull takes the remote (<n>)`, `Pull keeps local (<n>)`, `Pull restacks (<n>)` (a layer the same on both sides, replayed onto a layer below that moved). A pull card has no PR diff; it holds the reason for the pull choice when there is one (`no last sync`, `only local changed since last sync`, `chosen with --keep <b>`), `replays <n> local commit(s) onto <layer>` when pull replays it (`remote` for the remote's copy, no side for a layer in sync; `onto its base on the remote` for the lowest), and for a layer to decide, `compare: ...` and the flags. Gone: the exit-3 lines `<b>: <reason>. Compare: git range-diff ...` (the card holds them; the exit message stays).
    - Replays: one line each, `✓ <b>: replayed <n> local commit(s) onto <layer>`; on a terminal the line shows `○ <b>: replaying ...` until it is done; piped, only the done line prints. Gone: `Replaying <b> (<side> copy, <n> commits) onto <sha>`.
    - A conflict marks its line `✗ <b>: conflict replaying ...`, then prints `Conflict while replaying <b>. No branch has moved yet.`, `Conflicted files:` with each file indented by two spaces, `Fix the files, git add them, then run: gh stackx pull --continue` and `To give up: gh stackx pull --abort`, in place of git's own output (`CONFLICT ...`, `Could not apply ...`); `pull --continue` still conflicted prints the same before its error.
    - After `Moved <n> branch(es). Backup: ...`, pull prints the verdict line, status's notes and `Next: <command>` in place of the table.
    - Push's groups: `Blocked (<n>)`, then `Push sends local (<n>)`. A push card holds `push: new branch`, `push: fast-forward` or `push: force`, then ` · ` and the owner note when the PR isn't yours (`adds 2 commits to @alice's PR`, `rewrites @alice's PR`, `owner unknown`, `owner unknown: couldn't reach GitHub`); status's PR diff line; `PR base is <b>, stack parent is <b>`; and each block as `✗ <note>`, its words unchanged (`does not contain its parent ...`, `the remote has changes you don't (...)`, `PR diff would grow from ...`). Gone: the table's `-> <notes>` lines and `BLOCK`.
    - Unchanged: push's refusals (`out of sync: ...`, the shapes), `Nothing to push: ...`, the `Not your PR: ...` and `owner unknown: ...` lines above the confirmation, git's push output and `Pushed <n> branches.`; pull's `Adding the remote's layers ...`, `Moved ...`, `No branch needed to move.`, `Nothing to pull.`, `Dry run: nothing changed.`, `not on parent: ...` and its refusals.
  - Restore's list (#28, spec 2.6) replaces `Backups (branches, id):` and its count-and-id lines: `Backups (<n>)`, then a line per backup, newest first, `  <id>  <age>  <branch>, <branch>`, the age in its largest whole unit (`just now`, `5m ago`, `3h ago`, `2d ago`), then a blank line and `Restore one: gh stackx restore <id>` (was `Restore one with: ...`). `No backups.` and restoring one are unchanged; `--json`'s `backups` stay oldest first, with `created` for the age.

- **New in stage 4, for the skill to learn** (#17): a pull started on a detached HEAD (#13) ends on the same commit, detached (before, it ended on the last replayed commit with `warning: could not switch back to `); status's output is unchanged (no layer is `(here)`). `pull --autostash` (#11) stashes uncommitted changes to tracked files after the plan is checked and before any replay, prints `Stashed your uncommitted changes.`, and prints `Restored your uncommitted changes.` once the branches have moved (or on `--abort`). A paused pull (exit 3) keeps the stash; `--continue` and `--abort` restore it. When restoring conflicts, pull still exits 0, keeps the stash, leaves the conflicts in the working tree and prints `Your uncommitted changes conflict with the pull, and are still in the stash (<sha>).` with `git stash drop` and `git stash apply` commands. `--json` adds `pull.autostash` (`stashed`, `restored`, `kept`). Without the flag, pull still refuses with `uncommitted changes; commit or stash them first`; a `--dry-run` stashes nothing.

When a command, flag, exit code or output line the skill quotes changes, update `SKILL.md` in the same change.

## State (all local)

| Where | What |
|---|---|
| `refs/stackx/synced/<branch>` | The remote's tip the last time local and the remote agreed (the last sync) |
| `refs/stackx/synced-base/<branch>` | That layer's base at the same moment |
| `refs/stackx/backup/<id>/<branch>` | Branch tips before a move; newest 10 ids kept |
| `<common-dir>/stackx/pull-state` | A paused pull (line format `key=value`, `entry=` fields joined by `\|`). `detached=<sha>` (Go only; `orig=` is then empty) is the commit HEAD was detached at when the pull began: pull ends, and `--continue` and `--abort` return, on it, detached. `autostash=<sha>` (Go only) is the commit holding the changes `pull --autostash` set aside; `--continue` finishing and `--abort` restore it. `import=<stack>` and `added=<a,b>` (Go only) mark a pull that adds the remote's layers once its replays succeed; the bash version ignores them, so don't continue such a pull with it. `stack=<json>` (Go only) is `gh stack view --json` as the pull found it, compacted: `pull --continue --json` reports the layers from it, as gh stack can't read the stack while the paused rebase has HEAD detached |

Users have this state from the bash version: read and write it in the same format. These last-sync refs are what let pull tell "GitHub only restacked" from "a teammate edited", so most diverged layers resolve without asking.

## Safety invariants

Every change preserves these; each exists because a shared stack punishes its absence.

- **Pull moves branches all or nothing.** Replays run detached; branch refs move in one `git update-ref --stdin` transaction only after every replay succeeds, after a backup. A conflict pauses with no branch moved. Adding the remote's layers to the stack comes after that transaction too, so a paused or aborted pull leaves gh-stack's stack as it was.
- **Pull never rebases onto trunk.** Taking trunk is the user's `gh stack rebase`.
- **Push is atomic and leased per branch**: `git push --atomic` with `--force-with-lease=refs/heads/<b>:<GitHub sha just fetched>`, pushing only layers that differ from GitHub.
- **Push refuses while out of sync (exit 4)**: when pull would move any branch (a layer behind, restacked, changed on the remote, or remote-only), push prints `out of sync: <branch> (<reason>)` per layer and stops with "the remote has changes you haven't pulled: run gh stackx pull". No flag overrides it. One rule (`outOfSyncReason`) feeds both this and status's verdict, its *Pull takes the remote* cards and its "Next: gh stackx pull".
- **Push blocks (exit 4)** when it would drop commits or edits GitHub has and local lacks, or when a PR's diff would grow far past its current size. `--allow` / `--allow-size` override per branch.
- **The remote's shape**: status, pull and push read it from the stacks API (one call, `loadShape`). Unsubmitted local layers and merged layers don't count in the comparison. When it extends yours, the extra layers are remote-only; pull plans, checks and replays with them as remote-only, and only once every replay has succeeded and the branches have moved (under the pull's one backup) adds them with `gh stack unstack --local` + `gh stack checkout <n>`; when the shapes differ, pull and push refuse and point to `gh stack sync`. Never write gh-stack's stack file, never run `gh stack sync` (it rebases and pushes). A failed call warns and carries on with the local shape.
- **Pull never replays a remote layer from trunk when it has a parent.** When the remote copy contains neither its parent's tip nor a sync candidate, the parent's earlier tips (its remote-tracking reflog and backups; not the local reflog, which starts at the branch's creation point) are tried; when none is contained, the layer is *not on parent* (`Layer.NotOnParent`, which status also reports from) and pull refuses before changing anything, in sync or not. Such a layer gets no sync record: its trunk base, recorded as `synced-base`, would count as on the parent next run.
- **Branches checked out in another worktree stay put.**

## Non-obvious things

- **Layer base** (`layerBase`): where a layer starts decides which commits a replay carries. The parent's tip wins when the layer contains it; otherwise the latest candidate the layer contains, from: the other side's parent tip, `synced/<parent>`, `synced-base/<branch>`, heads of merged layers in between, then trunk. For a remote copy with a parent, `remoteBase` tries the parent's earlier tips before settling for trunk, and otherwise marks the layer not on its parent, which pull refuses. Without the sync candidates, a layer whose parent was amended or left unrestacked falls back to trunk and replays every lower layer's commits into it (fixed in the bash version before the port).
- **Ref snapshot**: `loadRefs` snapshots refs once per classification, and `ref()` reads the snapshot, so sync records written during `classifyAll` are not seen by `decideAll` in the same run. The bash version behaves this way; keep it.
- **range-diff sides**: side 1 is the remote's layer, side 2 the local one, so `>` counts local-only commits and `<` remote-only ones.
- **Status records the last sync**: `status` writes `refs/stackx/synced/*` for layers in sync. That write is intended; it is the cheapest moment to learn a last sync.

## Agent skills

### Issue tracker

Issues live in GitHub Issues on Rangoons/gh-stackx, through the `gh` CLI. See `docs/agents/issue-tracker.md`.
