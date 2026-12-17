# `--json` output

Decided in [#7](https://github.com/Rangoons/gh-stackx/issues/7), built in [#24](https://github.com/Rangoons/gh-stackx/issues/24). `test/run.sh` checks it, and its goldens (`test/golden`) hold real reports.

Every command takes `--json` and prints one JSON object on stdout. It is the stable interface for the skill and scripts; the human output can change freely. With `--json` nothing else goes to stdout (git's and gh-stack's own output goes to stderr), and nothing asks: `push`, `prune` and `restore` without `--yes` report the plan and change nothing, even on a terminal.

Words follow [GLOSSARY.md](../GLOSSARY.md). Keys are camelCase; values that name a glossary word are kebab-case.

## Versioning

`version` is `1`. Adding a field doesn't change it. Renaming or removing a field, or changing what one means, bumps it.

## Exit codes

| Exit | Meaning | stdout |
|---|---|---|
| 0 | done, or a plan that changed nothing | the report |
| 3 | pull needs a decision, or stopped on a conflict | the report |
| 4 | push blocked | the report |
| 1 | error | nothing; plain text on stderr, after any warnings |

Exits 3 and 4 also print their one-line reason on stderr, as without `--json`.

## The report

`status`, `pull`, `push` and `prune` print the same report. After an applied pull, push or prune, `layers` and `verdict` describe the stack after the run; for plans (`pull --dry-run`, `push` or `prune` without `--yes`) and stops (exit 3 or 4) they describe it as it is.

```json
{
  "version": 1,
  "command": "status",
  "trunk": { "name": "main", "behind": 3 },
  "remote": "origin",
  "verdict": "out-of-sync",
  "next": "decide",
  "shape": "same",
  "layers": [],
  "warnings": ["owner unknown: couldn't reach GitHub"]
}
```

| Field | Values |
|---|---|
| `trunk.behind` | commits local trunk lacks from the remote trunk (0 without a local trunk) |
| `verdict` | `in-sync`, `ahead`, `out-of-sync`, `shapes-differ`: status's verdict line |
| `next` | `decide`, `pull`, `push`, `none`; `restack` when a layer to pull isn't on its parent (`layers[].notOnParent`; its `pr.owner` restacks it); `sync` when the shapes differ (`gh stack sync`). Pruning is read from `layers[].prunable` |
| `shape` | `same`, `extends` (the remote's shape extends yours), `differs`, `unknown` (not checked: nothing submitted, no stack on the remote, or the stacks API unreachable) |
| `warnings` | what the human output prints as warnings, and push's `owner unknown: couldn't reach GitHub` |

### Layers

Bottom layer first, as in `gh stack view --json`. When the remote's shape extends yours, its extra layers are among them, `remote-only`.

```json
{
  "name": "billing-api",
  "current": false,
  "pr": { "number": 11, "url": "https://github.com/o/r/pull/11", "owner": "alice", "mine": false },
  "state": "diverged",
  "rebased": false,
  "prunable": false,
  "notOnParent": false,
  "commits": { "local": 1, "remote": 2, "edited": 1 },
  "pullChoice": "decide",
  "why": "no last sync",
  "diff": {
    "now": { "files": 6, "additions": 210, "deletions": 40 },
    "afterPush": { "files": 6, "additions": 230, "deletions": 41 }
  },
  "local": { "head": "<sha>", "base": "<sha>" },
  "remote": { "head": "<sha>", "base": "<sha>" },
  "lastSync": { "head": "<sha>", "base": "<sha>" }
}
```

| Field | Values |
|---|---|
| `current` | `true` for the layer whose branch is checked out; `false` for every layer when HEAD is detached |
| `pr` | `null` when the layer has no PR. `url` is `null` when gh stack doesn't know it (a layer added on the remote, not pulled yet); `owner` and `mine` are `null` when GitHub couldn't say |
| `state` | `in-sync`, `ahead`, `behind`, `restacked`, `diverged`, `new`, `remote-only`, `missing`, `merged` |
| `rebased` | ahead or behind, with the shared commits on a different base on each side |
| `notOnParent` | the remote copy doesn't contain its parent's tip, nor any earlier tip of it (GLOSSARY: not on parent): pull refuses until it is restacked |
| `commits` | commits only local, only remote, and edited on both sides. A new layer's commits are all local, a remote-only layer's all remote |
| `pullChoice` | `keep-local`, `take-remote`, `no-change`, `decide` |
| `why` | short reason for the pull choice, or `null` |
| `diff.now` | the PR's diff on GitHub, or `null` when unknown |
| `diff.afterPush` | the PR's diff once push sends the layer, for layers push sends or you decide; else `null` |
| `local`, `remote`, `lastSync` | `null` when that side has no branch, or there is no last sync; SHAs are full length. `base` is `null` for a merged layer |

To compare the two sides of any layer: `git range-diff <remote.base>..<remote.head> <local.base>..<local.head>`.

## Command sections

`applied` is true when the command ran for real to its end: not a plan, not stopped by exit 3 or 4.

### `pull`

```json
"pull": {
  "applied": true,
  "backup": "20261209-220643-70825",
  "moved": ["b2", "b3"],
  "shapeImported": false,
  "conflict": null
}
```

With `--autostash`, when changes were stashed, `autostash` is added: `"stashed"` while a conflict holds the pull (exit 3), then `"restored"` once the pull finishes or is aborted, or `"kept"` when restoring them conflicted and the stash was kept. Without a stash the key is absent.

`moved` lists the branches pull moved or created; `backup` is `null` when it took none. `applied` is false with `--dry-run`, and then `moved` lists what would move and `shapeImported` whether the remote's layers would join the stack. `shapeImported` is true when pull brought in layers added on GitHub. On a conflict (exit 3) `conflict` is `{ "layer": "b3", "files": ["notes.txt"] }`, nothing has moved, and `layers` are as the pull found them; resume with `pull --continue` or `pull --abort`, which take `--json` too (`--abort` reports `applied: false`).

### `push`

```json
"push": {
  "applied": false,
  "layers": [
    { "name": "b3", "kind": "force", "blocked": null },
    { "name": "b5", "kind": "fast-forward",
      "blocked": { "reason": "diff-too-large", "override": "--allow-size b5" } }
  ]
}
```

One entry per layer with something to push. `kind`: `new`, `fast-forward`, `force`. `blocked.reason`: `out-of-sync`, `drops-remote-commits`, `not-on-parent`, `diff-too-large`, the first that applies; `override` is the flag that lifts it (`--allow <branch>` for drops-remote-commits, `--allow-size <branch>` for diff-too-large), or `null` for out-of-sync and not-on-parent, which pulling or restacking fixes. While out of sync push checks nothing else: every layer pull would move has an entry blocked `out-of-sync` (with `kind` `null` when it has no local branch to send), and the others carry no block. When the shapes differ push plans nothing: `layers` is empty and `shape` is `differs`. `applied` is false for the plan (no `--yes`). Pushing to someone else's PR is read from the layer's `pr.mine`, `pr.owner` and the entry's `kind`.

### `prune`

```json
"prune": { "applied": true, "backup": "…", "deleted": ["b1"], "kept": [{ "name": "b0", "why": "checked out in another worktree" }] }
```

Without `--yes`, `deleted` lists what would be deleted.

### `restore`

The one command without the shared report: it doesn't read the stack.

```json
{
  "version": 1,
  "command": "restore",
  "backups": [{ "id": "20261209-220643-70825", "created": "2026-12-09T22:06:43Z", "branches": ["b2", "b3"] }],
  "restored": null
}
```

`backups` is every backup, oldest first; `created` is UTC. `restored` is the id once a backup is restored (with `--yes`), else `null`.
