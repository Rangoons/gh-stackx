# gh-stackx spec

Working plan for gh-stackx after the Go port. Each stage lists its items as
checkboxes with acceptance criteria; tick an item only when its criteria hold.
Decisions are collected at the end and referenced inline as **D1**, **D2**, ...
Each item names its GitHub issue; blocking between them is wired on the issues.
Issues labelled `ready-for-human` need the owner and are skipped by agents.
Words follow [GLOSSARY.md](../GLOSSARY.md).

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

- [x] Real gh-stack v0.3.0 output captured and checked (#2): the schema and
      exit codes match; findings in `docs/research/gh-stack-capture.md` on
      branch `research/gh-stack-capture`.

## Stage 1: ship the port

The Go binary replaces the bash script on the owner's machine, then for the team.

- [x] **1.1 First commit** of the repo as it stands.
- [x] **1.2 Real fixture** (#14). The capture is done (#2); commit a
      sanitised capture as a test fixture in `test/fixtures/`, cover the
      fixture's gaps (`pr` present; `head` absent before the first push), and
      fix any mismatch.
- [ ] **1.3 Switch the owner's install** (#15, owner): `gh extension remove stackx && gh
      extension install .` from the repo. *Done when* status, pull and push have
      each run cleanly once on a real stack at work (**D1**); that run unblocks
      1.7 and sharing with the team.
- [x] **1.4 README** (#16). The public repo (**D2**) and MIT licence are done;
      the README covers install, the commands, and why it exists.
- [ ] **1.5 Releases** (#8): a `release.yml` workflow using
      `cli/gh-extension-precompile` on `v*` tags, as gh-stack does. *Done when*
      `gh extension install Rangoons/gh-stackx` installs a tagged binary on
      macOS and Linux. Workflow written; done once a `v*` tag installs.
- [x] **1.6 CI** (#9): `test.yml` runs `go vet`, `go test ./...` and `test/run.sh`
      on pushes and PRs (macOS and Linux).
- [ ] **1.7 Retire the bash version** (#17, owner). Update `SKILL.md` in the dotfiles: install
      line, test line, and that the skill needs the extension installed rather
      than shipping it. Delete the bash script and its `test/` from the skill
      folder. *Done when* the skill folder holds only `SKILL.md` and Claude can
      still drive status, pull and push.
- [ ] **1.8 Pushing someone else's PR** (#18). `push` names the PR owner when
      it isn't you (`viewer { login }` in the same query), so a push to a
      teammate's PR is never a surprise; rules decided in #4. *Done when* a
      `test/run.sh` scenario with a faked author shows the warning, and the
      skill relays it before asking for a yes. stackx side done; the skill's relay waits on 1.7.
- [x] **1.9 Bug 2** (#10). After the conflict scenario, b3 reported "0 edited,
      +3/+2"; it now reports "2 edited, +1/+0" (1 same, 2 edited, 1
      local-only). The original "2 same" expectation was wrong. Fix: run
      range-diff with `--creation-factor=90` (100 paired unrelated
      commits).
- [x] **1.10 Push refuses while out of sync** (#20): when pull would move any
      branch, push stops with "run gh stackx pull". Decided in #4.
- [x] **1.11 Layers added on GitHub** (#21): status reads the stack's shape
      from GitHub's stacks API; pull re-imports an extended shape; differing
      shapes refuse. Decided in #19.
- [x] **1.12 Not on parent** (#32): pull tries the parent's earlier tips
      (remote-tracking reflog, backups) before trunk and refuses when none
      fits; status flags the same layers, by the same rule, and names their
      owner. Such a layer gets no sync record, which would otherwise count as
      on its parent.
- [x] **1.13 Import after replays** (#33): pull adds the remote's layers only
      once every replay has succeeded, so `--abort` leaves the stack's shape as
      it was.

## Stage 2: the look

Output becomes readable at a glance on a terminal and machine-readable for the
skill. First, apply the settled vocabulary to today's output (#22, done), right after
the golden tests. This stage changes output on purpose, so the bash parity check retires
here; golden-output tests take its place (2.1).

- [x] **2.1 Golden tests** (#25). Before restyling, snapshot today's plain output of
      each `test/run.sh` step into golden files, compared after normalising
      SHAs, ids and paths. Restyling then updates goldens in reviewed diffs.
- [x] **2.2 `--json`** (#24) on every command, per the contract in
      [`docs/json.md`](json.md) (decided in #7): one shared report (verdict,
      next, shape, layers bottom-first with both sides' heads and bases),
      command sections for pull, push and prune, and restore as the exception.
      *Done when* the output matches `docs/json.md` (drop its "planned"
      banner), golden tests cover it, and `SKILL.md` reads JSON instead of the
      table. stackx side done; the skill switches to JSON in #17.
- [x] **2.3 Theme** (#26). One `internal/theme` package holds every style; nothing
      else names a colour. Colours are the terminal's own 16 ANSI colours
      (**D3**), so output follows each person's terminal theme: no hex values,
      no light/dark detection. Meaning never rests on colour alone: every state
      also has a glyph or a word.
- [x] **2.4 Status view** (#23). Chosen by prototype (#6, layout E on branch
      `prototype/status-view`). A verdict line ("Out of sync." / "Ahead of the
      remote." / "In sync.", or "Shapes differ." when pull and push refuse for
      the shapes), then cards grouped under *You decide*, *Pull
      takes the remote*, *Push sends local*, in that order, top layer first
      inside each. A card: branch, PR, owner (`@me` dimmed, teammates coloured),
      "(here)" for the current branch; a state glyph and the state in words;
      "PR diff: 6 files, +210 −40 → after push: …"; for decide, the `--keep`
      and `--take` flags. Layers needing nothing collapse to one "Nothing to
      do" line (merged ones marked prunable). Footer: the single next command
      (a restack first when a layer to pull isn't on its parent).
      Header facts (layer count, trunk, remote, how far local trunk is behind)
      sit on the verdict line. Plain mode keeps the borders, drops colour.
- [x] **2.5 Plans and progress** (#27). `push` and `pull` show their plan in the same
      style. Replays show one line per layer that ticks to done. A conflict
      prints the conflicted files and the two commands, not git's hint block.
- [x] **2.6 Restore list** (#28): id, age ("3h ago"), branch names.
- [x] **2.7 Plain mode** (#29). Without a terminal, or with `NO_COLOR`, output is the
      same new layout with no escape codes (**D4**); today's fixed-width table
      is retired. Scripts that need stable output use `--json`.
      *Done when* golden tests cover plain mode and a test asserts no escape
      codes in piped output. The tables went with 2.4 and 2.5; `test/run.sh`
      fails on an escape code anywhere in its piped run, and runs every
      command on a terminal with `NO_COLOR`, where git push's colours were
      the one leak (git ignores `NO_COLOR`; stackx now turns them off).

## Stage 3: speed

Not ticketed yet: decided after the benchmark (3.1), on the wayfinder map (#1).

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

- [ ] **4.1 Who changed it** (not ticketed: GitHub logs its post-merge
      restack as a force-push by whoever merged, so the approach is undecided). Where GitHub has commits you don't, show their
      authors: "+2 from GitHub (alice)". Also in push blocks.
- [x] **4.2 `pull --autostash`** (#11), instead of refusing on uncommitted changes.
- [x] **4.3 Prune cleans up** (#12) `refs/stackx/synced*` of the branches it deletes.
- [x] **4.4 Detached HEAD** (#13). A pull started detached returns to the same commit.
- [x] **4.5 gh-stack locks** (#30). Refuse to move refs while a gh-stack
      operation is paused (its journal file exists), the way stackx refuses
      during a git rebase.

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
  (1.8) and bug 2 (1.9) moved up from stage 4 into stage 1, and the
  out-of-sync work (1.10, 1.11) joined stage 1 as the main reason the tool
  exists.
