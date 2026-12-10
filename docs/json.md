# `--json` output

> **Planned, not yet implemented** (decided in [#7](https://github.com/Rangoons/gh-stackx/issues/7)). This is the contract the build follows.

Every command takes `--json` and prints one JSON object on stdout. It is the stable interface for the skill and scripts; the human output can change freely.

Words follow [GLOSSARY.md](../GLOSSARY.md). Keys are camelCase; values that name a glossary word are kebab-case.

## Versioning

`version` is `1`. Adding a field doesn't change it. Renaming or removing a field, or changing what one means, bumps it.

## Exit codes

| Exit | Meaning | stdout |
|---|---|---|
| 0 | done, or a plan that changed nothing | the report |
| 3 | pull needs a decision, or stopped on a conflict | the report |
| 4 | push blocked | the report |
| 1 | error | nothing; plain text on stderr |

## The report

`status`, `pull`, `push` and `prune` print the same report. After an applied pull, push or prune, `layers` and `verdict` describe the stack after the run; for plans (`pull --dry-run`, `push` without `--yes`) they describe it as it is.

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
  "warnings": ["owner unknown: couldn't reach the remote"]
}
```

| Field | Values |
|---|---|
| `trunk.behind` | commits local trunk lacks from the remote trunk |
| `verdict` | `in-sync`, `ahead`, `out-of-sync` |
| `next` | `decide`, `pull`, `push`, `none` (pruning is read from `layers[].prunable`) |
| `shape` | `same`, `extends` (the remote's shape extends yours), `differs`, `unknown` (stacks API unreachable) |
| `warnings` | what the human output prints as warnings |

### Layers

Bottom layer first, as in `gh stack view --json`.

```json
{
  "name": "billing-api",
  "current": false,
  "pr": { "number": 11, "url": "https://github.com/o/r/pull/11", "owner": "alice", "mine": false },
  "state": "diverged",
  "rebased": false,
  "prunable": false,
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
| `pr` | `null` when the layer has no PR |
| `state` | `in-sync`, `ahead`, `behind`, `restacked`, `diverged`, `new`, `remote-only`, `missing`, `merged` |
| `rebased` | ahead or behind, with the shared commits on a different base on each side |
| `commits` | commits only local, only remote, and edited on both sides |
| `pullChoice` | `keep-local`, `take-remote`, `no-change`, `decide` |
| `why` | short reason for the pull choice, or `null` |
| `diff.now`, `diff.afterPush` | `null` when unknown or nothing to push |
| `local`, `remote`, `lastSync` | `null` when that side has no branch, or there is no last sync; SHAs are full length |

To compare the two sides of any layer: `git range-diff <remote.base>..<remote.head> <local.base>..<local.head>`.

## Command sections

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

`applied` is false with `--dry-run`, and `moved` lists what would move. `shapeImported` is true when pull brought in layers added on GitHub. On a conflict (exit 3) `conflict` is `{ "layer": "b3", "files": ["notes.txt"] }`; resume with `pull --continue` or `pull --abort`.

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

One entry per layer with something to push. `kind`: `new`, `fast-forward`, `force`. `blocked.reason`: `out-of-sync`, `drops-remote-commits`, `not-on-parent`, `diff-too-large`; `override` is the flag that lifts it (`--allow <branch>` for drops-remote-commits, `--allow-size <branch>` for diff-too-large), or `null` for out-of-sync and not-on-parent, which pulling or restacking fixes. `applied` is false for the plan (no `--yes`). Pushing to someone else's PR is read from the layer's `pr.mine`, `pr.owner` and the entry's `kind`.

### `prune`

```json
"prune": { "applied": true, "backup": "…", "deleted": ["b1"], "kept": [{ "name": "b0", "why": "checked out in another worktree" }] }
```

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

`restored` is the id once a backup is restored.
