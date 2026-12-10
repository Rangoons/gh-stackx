# gh-stackx spec

Working plan for gh-stackx after the Go port. Each stage lists its items as
checkboxes with acceptance criteria; tick an item only when its criteria hold.
Decisions are collected at the end and referenced inline as **D1**, **D2**, ...

## Goal

Make shared stacks safe and pleasant: several engineers push to one `gh stack`,
nobody overwrites anyone, and everyone can see at a glance whose work is where.
Teammates install it with `gh extension install Rangoons/gh-stackx`; a Claude
skill drives it through the same commands.

## Where we are

- [x] Go port of the bash script: same commands, flags, exit codes, output and
      `refs/stackx/*` state. `test/run.sh` passes, and its full output matches
      the bash script's line for line (fixed commit dates).
- [x] Bug 1 fixed in both versions: pull replayed lower layers' commits into a
      layer whose parent had been amended or left unrestacked.
- [x] Go unit tests for parsing and base selection.

Not yet verified anywhere: the real `gh stack view --json` schema and exit
codes, and the GraphQL PR query. The tests fake both.

## Stage 1: ship the port

The Go binary replaces the bash script on the owner's machine, then for the team.

- [ ] **1.1 First commit** of the repo as it stands.
- [ ] **1.2 Verify against real gh-stack.** On a real stack at work, capture
      `gh stack view --json` output and check the fields stackx reads: `trunk`,
      `branches[].name`, `.isMerged`, `.isQueued`, `.base`, `.head`,
      `.pr.number`. Check the exit code when the current branch is in no stack
      (stackx assumes 2). Run `status`; check the PR columns fill in.
      *Done when* a sanitised capture is committed as a test fixture in
      `test/fixtures/` and any schema mismatch is fixed.
- [ ] **1.3 Switch the owner's install**: `gh extension remove stackx && gh
      extension install .` from the repo. *Done when* status, pull and push have
      each run cleanly once on a real stack at work (**D1**); that run unblocks
      1.7 and sharing with the team.
- [ ] **1.4 Public GitHub repo** `Rangoons/gh-stackx` (**D2**), pushed, with a
      README (install, the commands, why it exists) and a licence.
- [ ] **1.5 Releases**: a `release.yml` workflow using
      `cli/gh-extension-precompile` on `v*` tags, as gh-stack does. *Done when*
      `gh extension install Rangoons/gh-stackx` installs a tagged binary on
      macOS and Linux.
- [ ] **1.6 CI**: `test.yml` runs `go vet`, `go test ./...` and `test/run.sh`
      on pushes and PRs (macOS and Linux).
- [ ] **1.7 Retire the bash version.** Update `SKILL.md` in the dotfiles: install
      line, test line, and that the skill needs the extension installed rather
      than shipping it. Delete the bash script and its `test/` from the skill
      folder. *Done when* the skill folder holds only `SKILL.md` and Claude can
      still drive status, pull and push.
- [ ] **1.8 Pushing someone else's PR.** `push` names the PR author when it is
      not you (`viewer { login }` in the same query), so a force-push to a
      teammate's PR is never a surprise. *Done when* a
      `test/run.sh` scenario with a faked author shows the warning, and the
      skill relays it before asking for a yes.
- [ ] **1.9 Bug 2.** After the conflict scenario, b3 reports "0 edited,
      +3/+2" where 2 same and 1 or 2 changed is expected. Find whether
      `rangeDiff` inputs or counting are wrong; fix with a test.

## Stage 2: the look

Output becomes readable at a glance on a terminal and machine-readable for the
skill. This stage changes output on purpose, so the bash parity check retires
here; golden-output tests take its place (2.1).

- [ ] **2.1 Golden tests.** Before restyling, snapshot today's plain output of
      each `test/run.sh` step into golden files, compared after normalising
      SHAs, ids and paths. Restyling then updates goldens in reviewed diffs.
- [ ] **2.2 `status --json`.** One JSON object: `trunk`, `remote`, `next`
      (`pull`, `push`, `decide`, `none`), `trunkBehind`, `prunable`, and
      `layers[]` with `name`, `pr`, `author`, `state`, `localOnly`,
      `githubOnly`, `edited`, `pull` (`keep-local`, `take-github`, `decide`,
      `none`), `why`, `prDiff` and `ifPushed` (each `{files, additions,
      deletions}` or null), plus `rangeDiff` for layers to decide. Same for
      `pull --dry-run --json` and `push --json` (the plan, nothing pushed).
      *Done when* the fields are documented in `docs/json.md`, covered by
      golden tests, and `SKILL.md` reads JSON instead of the table.
- [ ] **2.3 Theme.** One `internal/theme` package holds every style; nothing
      else names a colour. Colours are the terminal's own 16 ANSI colours
      (**D3**), so output follows each person's terminal theme: no hex values,
      no light/dark detection. Meaning never rests on colour alone: every state
      also has a glyph or a word.
- [ ] **2.4 Status view.** Chosen by prototype (#6, layout E on branch
      `prototype/status-view`). A verdict line ("Out of sync." / "Ahead of the
      remote." / "In sync."), then cards grouped under *You decide*, *Pull
      takes the remote*, *Push sends local*, in that order, stack order inside
      each. A card: branch, PR, owner (`@me` dimmed, teammates coloured),
      "(here)" for the current branch; a state glyph and the state in words;
      "PR diff: 6 files, +210 −40 → after push: …"; for decide, the `--keep`
      and `--take` flags. Layers needing nothing collapse to one "Nothing to
      do" line (merged ones marked prunable). Footer: the single next command.
      Header facts (layer count, trunk, remote, how far local trunk is behind)
      sit on the verdict line. Plain mode keeps the borders, drops colour.
- [ ] **2.5 Plans and progress.** `push` and `pull` show their plan in the same
      style. Replays show one line per layer that ticks to done. A conflict
      prints the conflicted files and the two commands, not git's hint block.
- [ ] **2.6 Restore list**: id, age ("3h ago"), branch names.
- [ ] **2.7 Plain mode.** Without a terminal, or with `NO_COLOR`, output is the
      same new layout with no escape codes (**D4**); today's fixed-width table
      is retired. Scripts that need stable output use `--json`.
      *Done when* golden tests cover plain mode and a test asserts no escape
      codes in piped output.

## Stage 3: speed

Targets on the 15-layer benchmark (bench script in `test/bench.sh`, taken from
the port's scratch benchmark), measured locally with `--no-fetch`:

| | port today | target |
|---|---|---|
| status, in sync | 0.06s | ≤ 0.06s |
| status after a restack | 1.00s | ≤ 0.30s |
| pull after a restack | 2.33s | ≤ 1.2s |

- [ ] **3.1 Commit `test/bench.sh`** and record the baseline in this table.
- [ ] **3.2 Concurrent network.** `git fetch`, `gh stack view --json` and the PR
      query run at the same time; the PR query starts as soon as PR numbers are
      known. *Done when* the wall time of `status` with network is about the
      slowest of the three, not their sum (measured at work).
- [ ] **3.3 Cache by SHA.** range-diff counts keyed by the four SHAs, and diff
      sizes keyed by the two, in `<common-dir>/stackx/cache`. Results never
      change for the same SHAs, so the cache needs no invalidation, only a
      size cap.
- [ ] **3.4 Fewer git processes.** Batch ancestry checks (`git merge-base
      --independent` / `rev-list` over all candidates at once) instead of one
      `merge-base --is-ancestor` per candidate.
- [ ] **3.5 PR query in-process** through `go-gh` instead of `gh api graphql`.

## Stage 4: built for teams

- [ ] **4.1 Who changed it.** Where GitHub has commits you don't, show their
      authors: "+2 from GitHub (alice)". Also in push blocks.
- [ ] **4.2 `pull --autostash`**, instead of refusing on uncommitted changes.
- [ ] **4.3 Prune cleans up** `refs/stackx/synced*` of the branches it deletes.
- [ ] **4.4 Detached HEAD.** A pull started detached returns to the same commit.
- [ ] **4.5 gh-stack locks.** Refuse to move refs while a gh-stack operation is
      paused (its journal exists), the way stackx refuses during a git rebase.

## Decisions

- **D1** Rollout: the bash version is deleted and the repo shared with the team
  after the first clean run of status, pull and push on a real stack.
- **D2** The repo is public: `Rangoons/gh-stackx`. Nothing in it is specific to
  an employer; it builds only on the public gh-stack.
- **D3** Colours are the terminal's 16 ANSI colours, following each person's
  theme, rather than a fixed palette.
- **D4** Piped output uses the new layout without colour. `--json` is the
  stable interface for scripts and the skill.
- **D5** Order: stages run 1 → 2 → 3 → 4, except that the force-push warning
  (1.8) and bug 2 (1.9) moved up from stage 4 into stage 1.
