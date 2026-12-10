# Glossary

Words follow git's wherever git has one: engineers know git whatever the host.

## The stack

**Layer**: one level of a stack: a branch and its pull request. _Avoid_: level, entry.

**Branch**: the git ref of a layer, local or on the remote.

**Local** / **remote**: the two copies of every layer: your branch, and the branch on the remote (the remote-tracking ref). _Avoid_: GitHub, origin, yours.

**Shape**: which layers a stack has, and in which order. The remote's shape **extends** yours when it is your layers in the same order with more on top; otherwise, if they aren't equal, the **shapes differ**. Layers you added locally and haven't submitted yet don't count against the comparison.

## People

**You**: the GitHub login `gh` is signed in as. The same login on another machine or worktree is still you.

**PR owner**: the author of a layer's pull request on GitHub. A bot that opened the PR is its owner. Commits others push to the PR don't change its owner.

## Layer states

Each layer is in exactly one state.

**In sync**: local and remote are the same commit.

**Ahead**: local has commits the remote lacks, and the remote has nothing local lacks. **Rebased** when the shared commits sit on a different base on each side, so pushing rewrites the remote branch rather than adding to it.

**Behind**: the mirror of ahead: the remote has commits local lacks. Can be rebased too.

**Restacked**: same changes on both sides, rebased onto a different base: by GitHub after a merge, by a teammate's upstack rebase, or by you onto a newer trunk.

**Diverged**: each side has changes the other lacks: edited commits, or new commits on both.

**New**: the layer has a local branch but none on the remote yet.

**Remote-only**: the layer has a remote branch but no local one, including layers added to the stack on GitHub that you haven't pulled.

**Missing**: the stack lists the layer but neither side has a branch.

**Merged**: the layer's PR is merged. **Prunable** when its local branch still exists, so `prune` would delete it.

**Out of sync**: the remote has changes you haven't pulled: a layer behind, restacked or diverged with remote-side changes, a remote-only layer, or the remote's shape extending yours.

## Pull and push

**Pull choice**: what `pull` does with a layer: **keep local**, **take remote**, **no change**, or **decide**, which stops the pull until you pass `--keep` or `--take`.

**Last sync**: for each layer, the last moment local and remote matched: the commit and the base it sat on. Diverged layers are judged against it: which side changed since then. _Avoid_: sync point, sync record.

**Backup**: a saved copy of every branch, taken before `pull` or `prune` moves anything. The newest 10 are kept; `restore <id>` brings one back.

**Block**: push refusing a layer, for one of four reasons: **out of sync** (pull first), **drops remote commits** (the push would lose commits only the remote has), **not on parent** (the layer doesn't contain its parent's tip: restack it first), **diff too large** (the PR's diff would balloon, usually a replay gone wrong). Drops remote commits and diff too large have override flags; out of sync and not on parent are fixed by pulling or restacking. One rule decides it for status and pull: a remote layer that contains neither its parent's tip, nor a sync candidate, nor any earlier tip of its parent is not on parent. Status flags it, naming who should restack it, and pull refuses to replay it.
