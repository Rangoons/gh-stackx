# Real gh-stack output (gh-stack v0.3.0)

Captured 2026-12-09 for [#2](https://github.com/Rangoons/gh-stackx/issues/2) on a private scratch repo (`Rangoons/gh-stackx-scratch`, since deleted): a three-branch stack b1 → b2 → b3 on `main`, one commit each. Raw files are in `gh-stack-capture/`, numbered in the order they were taken.

## Scenarios

| Files | State |
|---|---|
| 01 | stack built locally, not yet submitted |
| 02, 10 | after `gh stack submit --auto` (3 PRs) |
| 03 | on `main` (trunk) |
| 04 | on a branch in no stack |
| 05, 11 | new commit on b1, nothing restacked |
| 06 | after `gh stack rebase` + `gh stack push` |
| 07, 12 | after `gh stack merge 1 --squash`, GitHub restacked b2, b3 |
| 08, 13, 14 | after `gh stackx pull` |
| 09, 15 | after `gh stack sync` following the stackx pull |
| 10-after-prune, 16 | after `gh stackx prune --yes` |

## Findings

**Schema matches what stackx reads.** `trunk`, `branches[].name`, `.isMerged`, `.isQueued`, `.base`, `.head`, `.pr.number` all exist with the expected types. Extra fields stackx ignores: `currentBranch`, `branches[].isCurrent`, `.needsRebase`, `.pr.url`, `.pr.state` (`OPEN`/`MERGED`).

**Fixture gaps** (`test/run.sh` `stack_json`):
- it never emits `pr`, so the PR columns are untested;
- it always emits `head`; real output omits `head` and `pr` for a branch never pushed/submitted (01).

**Exit code outside a stack is 2**, stderr `✗ current branch "loose" is not part of a stack`, empty stdout (04). On trunk, exit 0 with the stack (03).

**`head` and `base` are gh-stack's record, not live refs.** `head` is the tip at the last gh-stack push/sync; `base` is the parent tip it was stacked on then. A local commit doesn't change them (05), a `gh stackx pull` doesn't either (08); only gh-stack commands do (06, 09).

**`needsRebase` is only the branch directly above** the one whose tip moved (05: b2 true, b3 false).

**`isMerged` is live** from GitHub: true immediately after the merge, before any sync (07).

**Merging a stacked PR needs `gh stack merge`.** `gh pr merge` fails: "This pull request is part of a stack and must be merged using the asynchronous merge REST API". Draft PRs (submit's default with `--auto`) must be marked ready first.

**GitHub restacks after a merge, within seconds.** After merging #1 it retargeted #2 to `main` and rebased b2 and b3 on the remote (new SHAs); stackx classified both as `restacked` / `same, rebased` (12) and its pull moved them cleanly (13, 14).

**The tools coexist.** `gh stack sync` after a stackx pull pushed nothing new, updated its record to the live tips (09, 15). `gh stack view` still works after stackx prunes the merged branch and still lists it with `isMerged: true` (10-after-prune).

**PR query works**: `status` fills the author and PR-diff columns on real PRs (10).

**Small finding:** `gh stackx pull` has no `--yes`; run without a terminal it applied the plan (no decisions were needed).
