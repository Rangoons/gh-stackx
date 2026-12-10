# How gh-stack marks a paused operation

Research for issue #5 / spec item 4.5 ("Refuse to move refs while a gh-stack operation is paused").

**Source:** `github/gh-stack` at commit
[`80b6d6e910cc1b7eaa26b961d7721ade21084fed`](https://github.com/github/gh-stack/tree/80b6d6e910cc1b7eaa26b961d7721ade21084fed)
(2026-11-16). Each `path:line` below refers to that commit, i.e.
`https://github.com/github/gh-stack/blob/80b6d6e910cc1b7eaa26b961d7721ade21084fed/<path>#L<line>`.

## Answer in brief

- A paused gh-stack operation leaves a **JSON journal file** in Git's **common
  directory**: `<common-dir>/gh-stack-rebase-state` for `rebase` (and, briefly,
  `sync`), or `<common-dir>/gh-stack-modify-state` for `modify`.
- If either file exists, gh-stack refuses every other mutating command except
  the matching `--continue`/`--abort`. The one exception is a modify journal in
  phase `pending_submit`.
- The **lock files** (`gh-stack.lock`, `gh-stack-operation.lock`) do **not**
  mark a paused operation. They are `flock` locks, held only while a process
  runs, and the files stay on disk afterwards. Checking whether they exist tells
  you nothing.
- The journal **file names and their location** are documented in the README.
  The **contents** (JSON fields, phases, execution modes) are internal and change
  between preview builds. gh-stackx should check only whether the files exist,
  and read at most the `phase` field.
- No `gh stack` command reports a paused operation. `gh stack view --json` does
  not show one. The only signal is the files themselves.

## The journals

### `<common-dir>/gh-stack-rebase-state`

- **Name:** `rebaseStateFile = "gh-stack-rebase-state"` (`cmd/rebase.go:60`).
- **Directory:** whatever `beginStackMutation` picks (`cmd/worktree_utils.go:63-93`),
  through `mutationStateDir` (`cmd/worktree_utils.go:210-277`). Normally this is
  `git rev-parse --git-common-dir` (`commonStackDir`, `cmd/worktree_utils.go:18-33`).
  It is the per-worktree git dir only when recovering a legacy (pre-migration)
  session.
- **Format:** pretty-printed JSON (`json.MarshalIndent`) of `rebaseState`
  (`cmd/rebase.go:33-57`), written atomically (temp file and rename) by
  `saveRebaseState` (`cmd/rebase.go:681-690`, `internal/stack/atomic.go:20`).
  The fields include:
  - `phase`: one of `applying`, `conflict`, `restoring` or `complete`.
  - `worktrees`: origin worktree, branch owners, `touched` refs, and the `pending` branch.
  - `stackId`.
  - `stackBranches`.
  - `originalRefs`: branch to SHA before the operation started.
  - `originalBranch`.
  - `conflictBranch`.
  - `remainingBranches`.
  - `trunkRef` and `trunkSha`.
  - `executionMode`.

  `worktree.Context` is defined in `internal/worktree/context.go:24-30`.
- **Lifecycle:**
  - **Created** before the first branch moves: by `gh stack rebase`
    (`cmd/rebase.go:293-296`) and by `gh stack sync` when a cascade is needed
    (`cmd/sync.go:229-240`). The initial phase is `applying`
    (`cmd/rebase_worktree.go:24-42`).
  - **Rewritten** before and after each branch rebase. On a conflict the phase
    becomes `conflict` (`cmd/utils.go:1602-1660`).
  - **Paused:** `rebase` prints "Resolve conflicts on X, then run
    `gh stack rebase --continue`" and exits 3 (`ErrConflict`). The journal stays
    behind (`cmd/rebase.go:321-331`).
  - **`sync` never stays paused.** On a conflict or error it rolls back and
    deletes the journal (`cmd/sync.go:255-280`). A `sync` journal survives only
    if the process is killed mid-cascade; it then shows phase `applying`.
  - **Removed** by `clearRebaseState` (`cmd/rebase.go:721-727`), which runs:
    - on success, from `publishCompletedRebase`: phase set to `complete`, then
      the stack file is saved, then the journal is deleted
      (`cmd/rebase_worktree.go:340-358`);
    - after a successful `--abort` or rollback, from `rollbackWorktreeRebase`
      (`cmd/rebase_worktree.go:57-114`).

    If a restore only partly succeeds, the journal is **kept**, with phase
    `restoring`.
- **`--continue`** (`continueRebase`, `cmd/rebase.go:365-`, and
  `continueWorktreeRebase`, `cmd/rebase_worktree.go:173-`):
  1. Loads the journal. If it is missing, prints "no rebase in progress".
  2. Refuses phase `restoring`.
  3. Runs `git rebase --continue` in the recorded *pending* worktree if Git's
     rebase is still active.
  4. Cascades the `remainingBranches`, then publishes and clears the journal.
- **`--abort`** (`abortRebase`, `cmd/rebase.go:537-`):
  1. Runs `git rebase --abort` in the pending worktree.
  2. Restores every touched branch to `originalRefs` and puts back the stack
     metadata.
  3. Clears the journal.

### `<common-dir>/gh-stack-modify-state`

- **Name and directory:** `stateFileName = "gh-stack-modify-state"`. The doc
  comment says "stored at `<common-dir>/gh-stack-modify-state`"
  (`internal/modify/state.go:16-25`).
- **Format:** pretty-printed JSON of `modify.StateFile`
  (`internal/modify/state.go:26-62`). Fields include:
  - `schema_version`, currently 1. A version above 1 is refused
    (`internal/modify/state.go:106-108`).
  - `phase`.
  - `snapshot` of the original branch tips.
  - `plan`.
  - `worktrees`.
  - `original_refs`.
  - `conflict_branch`.
  - `conflict_type`: `rebase` or `cherry_pick`.

  The file is written atomically (`internal/modify/state.go:116-125`).
- **Phases:** `applying`, `conflict` and `pending_submit`
  (`internal/modify/state.go:18-22`):
  - `applying` means the session was interrupted, for example by a crash.
  - `conflict` means it is paused on a rebase or cherry-pick conflict.
  - `pending_submit` means the local rewrite is finished and waiting for
    `gh stack submit`. The branches are no longer mid-operation.
- **Writers:** `gh stack modify` (`internal/modify/apply.go:219`,
  `internal/modify/actions.go:172`, `internal/modify/recovery.go`). It is
  promoted to `pending_submit`, or cleared, at `internal/modify/recovery.go:346-351`.
  `gh stack submit` consumes it and clears a `pending_submit` journal
  (`cmd/submit.go:770-853`).
- **`--continue` / `--abort`:** `gh stack modify --continue|--abort`
  (`cmd/modify.go:225`, `cmd/modify.go:278`). The flow follows the rebase one.
  Exit code 10 (`ErrModifyRecovery`, `cmd/utils.go:38`) means a modify session
  needs recovery.

## How gh-stack itself guards on the journals

`readStackJournals` (`cmd/worktree_utils.go:130-208`) looks for
`gh-stack-rebase-state` and `gh-stack-modify-state` in each of these
directories:

- the common dir;
- the current worktree's git dir;
- **every** `<common-dir>/worktrees/*` directory. These are legacy locations,
  from before catalogs were consolidated into the common dir.

Then `mutationStateDir` (`cmd/worktree_utils.go:210-277`) handles what it finds:

- **Refusal:** any journal it finds makes every mutating command (`add`,
  `checkout`, `init`, `link`, `merge`, `modify`, `push`, `rebase`, `submit`,
  `sync`, `trunk`, `unstack`; see the `beginStackMutation` callers) fail with:
  - "a rebase operation is already in progress (<path>)";
  - then "Run `gh stack rebase --continue` or `gh stack rebase --abort` before
    another mutation".

  The exit code is **7** (`ErrRebaseActive`) for a rebase journal, or **10**
  (`ErrModifyRecovery`) for a modify journal (`cmd/worktree_utils.go:241-265`).
- **Allowed through:** only the matching `<kind>-continue` / `<kind>-abort`
  (`journalAllowsRecovery`, `cmd/worktree_utils.go:279-284`).
- **The exception:** a modify journal in phase `pending_submit` is **skipped**.
  It does not block other mutations (`cmd/worktree_utils.go:237-239`).
- **Bad journal:** a journal that cannot be parsed, has an unknown `phase`, or
  is not a regular file also fails closed (`cmd/worktree_utils.go:151-200`).

`stack.checkMigrationRecovery` checks the same two file names and blocks
migration of the legacy catalog (`internal/stack/migration.go:278-301`).

## Locks: not a pause marker

`internal/stack/lock.go:11-112`, with `flock(LOCK_EX|LOCK_NB)` on Unix
(`internal/stack/lock_unix.go`):

- `<common-dir>/gh-stack.lock`: the short catalog lock, held while the stack
  file is saved.
- `<common-dir>/gh-stack-operation.lock`: the clone-wide mutation lock. A
  mutating command holds it **for the life of the process**
  (`beginStackMutation`, `cmd/worktree_utils.go:71-92`).
- Lock files are **never deleted** (`lock.go:101-104`). Contention past 5 s
  gives exit 8.
- The gh-stack skill's troubleshooting page says so directly. It calls these the
  locks to wait on, says "Do not delete lock files", and says "Paused operations
  are also guarded by shared recovery journals after their process lock has been
  released" (`skills/gh-stack/references/troubleshooting.md:163-168`).

gh-stackx could take `gh-stack-operation.lock` non-blocking with `flock` to
avoid racing a gh-stack process **that is running**. That is a separate concern
from 4.5, and it ties stackx to gh-stack's locking scheme, which is more
internal than the journal names.

## Stable contract or internal detail?

| Item | Where it is stated | Status |
|---|---|---|
| Journal names `gh-stack-rebase-state`, `gh-stack-modify-state`, and that they live in the common dir | `README.md:96`; `docs/src/content/docs/guides/modify.md:111`; gh-stack `AGENTS.md` "Recovery" bullet | **User-facing documentation.** As stable as anything in a preview tool. |
| Lock file names | `skills/gh-stack/references/troubleshooting.md:165-166`; gh-stack `AGENTS.md` "Locking" bullet | Documented, but only for "wait and retry". |
| JSON contents (fields, `phase` values, `executionMode`) | Code only | **Internal.** It changes across preview stages. The README tells users "do not edit or remove the journal" and to finish paused operations before switching versions (`README.md:100`). |
| Exit 7 / 10 when a journal blocks | `README.md:800`; `docs/src/content/docs/reference/cli.md:792`; `skills/gh-stack/SKILL.md:156` | Documented. |

Tests write and read the files by name, for example `cmd/rebase_test.go:488`,
`:543`, `:590`, `:1132` and `cmd/modify_test.go:760`. So the names are pinned in
gh-stack's own suite.

## Recommendation for 4.5

1. **Refuse** while either `<common-dir>/gh-stack-rebase-state` or
   `<common-dir>/gh-stack-modify-state` exists. Use `git rev-parse
   --git-common-dir` (stackx already keeps its own `pull-state` there). The
   message should name the file and say "run `gh stack rebase --continue` or
   `--abort`" (or `modify`). Exit 1, or reuse 3 if the skill should treat it as
   "waiting".
2. **Treat existence as enough.** Do not parse beyond an optional `phase` read.
   To match gh-stack exactly, let a modify journal whose `phase` is
   `pending_submit` through, perhaps with a warning that `gh stack submit` is
   pending. If it cannot be parsed, refuse, as gh-stack does.
3. **Optionally also check `<common-dir>/worktrees/*/`** for the same two names
   (legacy journals). gh-stack itself refuses on those. Old sessions are rare
   but this is cheap.
4. **Widen the native-rebase check.** A paused gh-stack rebase runs `git rebase`
   in the worktree that **owns the conflicting branch**, which may not be the one
   stackx runs in (`ctx.Pending`, `cmd/rebase_worktree.go:57-114`). stackx's
   `rebaseInProgress` (`internal/stackx/app.go:137`) checks only its own
   worktree's git dir. The journal check covers this case. It also covers the
   case where the user finished `git rebase --continue` by hand: Git's markers
   are gone, but gh-stack's cascade of the remaining branches has not run.
5. **Run the check in every command that moves refs** (`pull`, `push`, `prune`,
   `restore`), at the same points that `rebaseInProgress()` is checked today.

## Other things gh-stackx shares with gh-stack

- **Stack catalog:** `<common-dir>/gh-stack`, JSON schema v1
  (`internal/stack/stack.go:16`, `internal/stack/schema.json`). stackx reads it
  only through `gh stack view --json`. Keep it that way.
- **Migration record:** `<common-dir>/gh-stack-migration`, and
  `*.pre-worktree-migration` backups (`internal/stack/migration.go:15-19`).
  These matter only while legacy per-worktree catalogs are being merged. stackx
  should ignore them.
- **Git config** that gh-stack writes (`internal/git/gitops.go:353-400`):
  - `rerere.enabled=true` and `rerere.autoupdate=true`, if the user accepts.
    This affects stackx's own replays: rerere may auto-resolve and auto-stage.
  - `gh-stack.rerere-declined`.
  - `gh-stack.remote`: the remote the user chose. stackx could reuse it to pick
    the remote the same way gh-stack does.
- **No custom refs.** gh-stack keeps original SHAs inside the journal JSON
  (`originalRefs`, `worktrees.touched`), not under `refs/`. There is no overlap
  with `refs/stackx/*`.
- **Update-check state** lives outside the repo: `<gh state dir>/gh-stack/state.yml`
  (`internal/update/update.go:49`). It does not matter to stackx.
