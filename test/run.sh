#!/usr/bin/env bash
# Sandbox scenarios for gh-stackx. No GitHub: stack JSON is generated or taken from real gh-stack
# output in test/fixtures/, and PR lookups are off (or faked from a file through STACKX_PR_JSON).
#
# Golden output (#25): the script runs itself again with its output piped (so stackx prints its
# plain output), then normalises that output and splits it, one file per step, into
# test/golden/NN-<step>.txt. Any difference from the committed goldens fails the run.
# UPDATE_GOLDEN=1 rewrites them instead; review the diff like any other change.
set -euo pipefail
for tool in jq script; do
  command -v "$tool" >/dev/null || { echo "test/run.sh needs $tool on PATH (ubuntu: sudo apt-get install jq bsdutils)"; exit 1; }
done
HERE="$(cd "$(dirname "$0")" && pwd)"
X="$(dirname "$HERE")/gh-stackx"
FIX="$HERE/fixtures/gh-stack-view"
GOLDEN="$HERE/golden"

if [ -z "${STACKX_TEST_ROOT:-}" ]; then
  tmp=${TMPDIR:-/tmp}
  OUT=$(mktemp -d "${tmp%/}/stackx-test.XXXXXX")
  set +e
  STACKX_TEST_ROOT="$OUT/sandbox" bash "$0" </dev/null 2>&1 | tee "$OUT/run.log"
  rc=${PIPESTATUS[0]}
  set -e
  # D4: everything the scenarios printed went to a pipe, so none of it, from any command, its
  # errors and prompts included, may hold an escape code.
  if grep -n -m 5 $'\x1b' "$OUT/run.log"; then
    echo "FAIL: piped output has escape codes (above, with their line numbers in $OUT/run.log)"
    [ "$rc" != 0 ] || rc=1
  else
    echo "ok: piped output has no escape codes"
  fi
  # Normalise what differs between runs and machines: the sandbox path (also as the shell's
  # physical path, /private/var on macOS), backup ids (time and pid), SHAs (a test clock dates the
  # commits, so these are stable already; normalising keeps golden diffs to output changes), and
  # git's "hint:" advice and the "# " newer git puts in "Could not apply", which change between
  # git versions.
  real=$(cd "$OUT" && pwd -P)
  OUT="$OUT" REAL="$real" perl -pe '
    s/\Q$ENV{REAL}\E/<tmp>/g; s/\Q$ENV{OUT}\E/<tmp>/g;
    s/\b\d{8}-\d{6}-\d+\b/<backup-id>/g;
    s/\b\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ\b/<time>/g;   # restore --json: when a backup was taken
    s/\b[0-9a-f]{7,40}\b/<sha>/g;
    $_ = "" if /^hint: /;
    s/^(Could not apply <sha>\.\.\. )# /$1/;   # newer git puts "# " before the subject
  ' "$OUT/run.log" > "$OUT/run.norm"
  mkdir "$OUT/golden"
  # One file per step, numbered in run order and named after the step; lines before the first
  # step go to 00-setup.txt. Blank lines are held back so a step's file doesn't end with the
  # blank line step() prints before the next header.
  awk -v dir="$OUT/golden" '
    BEGIN { n = 0; f = dir "/00-setup.txt" }
    /^========== / {
      s = tolower(substr($0, 12)); gsub(/[^a-z0-9]+/, "-", s); gsub(/^-|-$/, "", s)
      s = substr(s, 1, 60); sub(/-$/, "", s)
      close(f); f = sprintf("%s/%02d-%s.txt", dir, ++n, s); blank = 0
    }
    /^$/ { blank++; next }
    { for (; blank > 0; blank--) print "" > f; print > f }
  ' "$OUT/run.norm"
  if [ "${UPDATE_GOLDEN:-}" = 1 ]; then
    rm -rf "$GOLDEN"; cp -R "$OUT/golden" "$GOLDEN"
    echo "golden: rewrote $(ls "$GOLDEN" | wc -l | tr -d ' ') files in test/golden"
  elif ! diff -ru "$GOLDEN" "$OUT/golden" > "$OUT/golden.diff"; then
    cat "$OUT/golden.diff"
    echo "FAIL: output differs from test/golden (above; UPDATE_GOLDEN=1 bash test/run.sh rewrites it)"
    [ "$rc" != 0 ] || rc=1
  else
    echo "ok: output matches test/golden"
  fi
  if [ "$rc" = 0 ]; then rm -rf "$OUT"; else echo "sandbox kept: $OUT"; fi
  exit "$rc"
fi

ROOT=$STACKX_TEST_ROOT
mkdir -p "$ROOT"
cd "$ROOT"
export STACKX_NO_GH=1 GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
# A test clock, so SHAs are the same on every run: each git call here is one second later than
# the last, as on a real machine, so two sides rebasing the same commits still make different
# ones. stackx's own git calls get the fixed date below.
export GIT_AUTHOR_DATE="@1767225600 +0000" GIT_COMMITTER_DATE="@1767225600 +0000"
echo 0 > "$ROOT/.clock"
git() {
  local t; t=$(( $(cat "$ROOT/.clock") + 1 )); echo $t > "$ROOT/.clock"
  GIT_AUTHOR_DATE="@$((1767225600 + t)) +0000" GIT_COMMITTER_DATE="@$((1767225600 + t)) +0000" command git "$@"
}
# stackx keeps the same clock through STACKX_NOW, one tick per run, so the backups it takes are
# dated by it and restore's list gives the same ages on every run.
BIN=$X X=$ROOT/stackx
cat > "$X" <<EOF
#!/usr/bin/env bash
t=\$(( \$(cat "$ROOT/.clock") + 1 )); echo \$t > "$ROOT/.clock"
STACKX_NOW=\$((1767225600 + t)) exec "$BIN" "\$@"
EOF
chmod +x "$X"
q() { "$@" >/dev/null 2>&1; }
step() { printf '\n========== %s\n' "$*"; }
FAILS=0
check() { if eval "$2"; then echo "ok: $1"; else echo "FAIL: $1"; FAILS=$((FAILS + 1)); fi; }
# jcheck <label> <jq filter>: the filter holds on the --json report in $json (docs/json.md).
jcheck() { if jq -e "$2" <<<"$json" >/dev/null 2>&1; then echo "ok: $1"; else echo "FAIL: $1"; FAILS=$((FAILS + 1)); fi; }
# jrun <args...>: run stackx with --json (and the stub gh of the shape scenarios); sets json, err
# and rc. Prints the report compactly: everything but the layers on one line, then a line per
# layer (JFULL=1 prints it as stackx does). Then stderr, prefixed, and the exit code.
jrun() {
  set +e; json=$(PATH="$ROOT/stubgh:$PATH" "$X" "$@" --json 2>"$ROOT/.err"); rc=$?; set -e; err=$(cat "$ROOT/.err")
  if [ -n "${JFULL:-}" ] || [ -z "$json" ]; then [ -z "$json" ] || echo "$json"
  else jq -c 'del(.layers)' <<<"$json"; jq -c '.layers[]?' <<<"$json"; fi
  [ -z "$err" ] || sed 's/^/stderr: /' <<<"$err"
  echo "exit=$rc"
}
# card <branch>: from the output of status, or of pull's or push's plan, in $out, the heading of
# the group holding <branch>'s card, then the card's lines without their border.
card() {
  echo "$out" | awk -v b="$1" '
    /^(You decide|Pull takes the remote|Push sends local|Pull keeps local|Pull restacks|Blocked) \(/ { g = $0; sub(/ \(.*/, "", g) }
    /^╭/ { n = 0; buf = "" }
    /^│/ { l = $0; sub(/^│ /, "", l); sub(/ *│$/, "", l); if (++n == 1) { split(l, w, " "); t = w[1] }; buf = buf l "\n" }
    /^╰/ { if (t == b) printf "%s\n%s", g, buf }'
}

git init -q --bare -b main remote.git
git clone -q remote.git me 2>/dev/null
cd me
git switch -q -c main
for f in f1 f2 f3 f4 f5; do printf 'line1\nline2\nline3\n' > $f; done
git add . && git commit -qm "init" && git push -q origin main
mk() { git switch -q -c "$1" "$2"; printf '%s\n' "$3" >> "$4"; git commit -qam "$1: edit $4"; }
mk b1 main "b1 change" f1
mk b2 b1 "b2 change" f2
mk b3 b2 "b3 change" f3
mk b4 b3 "b4 change" f4
mk b5 b4 "b5 change" f5
git push -q origin b1 b2 b3 b4 b5

# stack JSON from current local refs; merged list as args
stack_json() {
  local merged=" $* " prev=main out='{"trunk":"main","currentBranch":"'"$(git branch --show-current)"'","branches":['
  local b first=1 m
  for b in b1 b2 b3 b4 b5; do
    m=false; case "$merged" in *" $b "*) m=true ;; esac
    h=$(git rev-parse -q --verify "refs/heads/$b" || git rev-parse "refs/stackx/test-merged/$b")
    base=$(git rev-parse -q --verify "refs/heads/$prev" 2>/dev/null || git rev-parse "refs/stackx/test-merged/$prev")
    [ $first = 1 ] || out="$out,"; first=0
    out="$out{\"name\":\"$b\",\"head\":\"$h\",\"base\":\"$base\",\"isCurrent\":false,\"isMerged\":$m,\"isQueued\":false,\"needsRebase\":false}"
    prev=$b
  done
  echo "$out]}" > ../stack-me.json
}
export STACKX_STACK_JSON=$ROOT/stack-me.json

step "baseline status (all in sync)"
git switch -q b3
stack_json
$X status

cd "$ROOT"; git clone -q remote.git mate 2>/dev/null; cd mate
for b in b1 b2 b3 b4 b5; do q git branch "$b" "origin/$b"; done
git switch -q main

step "teammate: squash-merge b1, GitHub-style restack of b2..b5 onto new main"
git merge -q --squash b1 && git commit -qm "b1 squashed (#1)" && git push -q origin main
old=b1
for b in b2 b3 b4 b5; do
  oldtip=$(git rev-parse $b)
  if [ $b = b2 ]; then git rebase -q --onto main "$(git rev-parse b1)" $b; else git rebase -q --onto "$prevnew" "$prevold" $b; fi
  prevold=$oldtip; prevnew=$(git rev-parse $b)
done
git push -q -f origin b2 b3 b4 b5

cd "$ROOT/me"
step "me: unpushed commit on b3 that conflicts with b4, then local restack of b4/b5 (resolving conflict)"
git switch -q b3
printf 'line1\nline2 EDITED by b3\nline3\n' > f4; git commit -qam "b3: local work touching f4"
oldb3=$(git rev-parse b3@{1})
git switch -q b4
if ! git rebase -q --onto b3 "$oldb3" b4 2>/dev/null; then
  printf 'line1\nline2 EDITED by b3\nline3\nb4 change\n' > f4; git add f4; GIT_EDITOR=true git rebase --continue >/dev/null 2>&1 || true
fi
oldb4=$(git rev-parse ORIG_HEAD)
git rebase -q --onto b4 "$(git merge-base "$oldb4" b5)" b5 2>/dev/null || git rebase -q --onto b4 b4@{2} b5
git switch -q b3
git update-ref refs/stackx/test-merged/b1 "$(git rev-parse b1)"
stack_json b1
git fetch -q origin

step "status after teammate restack + my local work"
out=$($X status --no-fetch 2>&1 || true); echo "$out"
check "verdict line: out of sync, with the header facts" '[ "$(echo "$out" | head -1)" = "Out of sync.  5 layers · main on origin · local main is 1 commit behind" ]'
check "b2 restacked on the remote: pull takes the remote" '[ "$(card b2 | head -1)" = "Pull takes the remote" ] && card b2 | grep -qxF "↻ restacked: same changes, rebased on the remote"'
check "b3 ahead, rebased: push sends local" '[ "$(card b3 | head -1)" = "Push sends local" ] && card b3 | grep -qxF "↑ ahead: 1 local commit, rebased"'
check "b3 is here" 'card b3 | grep -qxF "b3 (here)"'
check "merged b1 needs nothing, prunable" 'echo "$out" | grep -qxF "Nothing to do  ● b1 (merged, prunable)"'
JFULL=1 jrun status --no-fetch
jcheck "status --json: the report" '.version == 1 and .command == "status" and .trunk == {name: "main", behind: 1} and .remote == "origin"
  and .verdict == "out-of-sync" and .next == "pull" and .shape == "unknown" and .warnings == [] and ([.layers[].name] == ["b1","b2","b3","b4","b5"])'
jcheck "status --json: b1 merged, prunable, no PR" '.layers[0] | .state == "merged" and .prunable and .pullChoice == "no-change" and .pr == null'
jcheck "status --json: b2 restacked, pull takes the remote" '.layers[1] | .state == "restacked" and .pullChoice == "take-remote" and .why == null and .diff.afterPush == null'
jcheck "status --json: b3 here, 1 local commit, rebased, and its diff after push" '.layers[2] | .current and .state == "ahead" and .rebased
  and .commits == {local: 1, remote: 0, edited: 0} and .pullChoice == "keep-local" and .diff == {now: null, afterPush: {files: 2, additions: 2, deletions: 1}}'
jcheck "status --json: b4 diverged, kept local, and why" '.layers[3] | .state == "diverged" and .commits.edited == 1 and .pullChoice == "keep-local" and .why == "only local changed since last sync"'
jcheck "status --json: both sides' heads, full length" ".layers[2].local.head == \"$(git rev-parse b3)\" and .layers[2].remote.head == \"$(git rev-parse origin/b3)\""

step "no last sync for b4 -> pull must ask (expect exit 3)"
git update-ref -d refs/stackx/synced/b4; git update-ref -d refs/stackx/synced-base/b4
out=$($X status --no-fetch 2>&1 || true); echo "$out"
check "status: b4 to decide, with the flags" '[ "$(card b4 | head -1)" = "You decide" ] && card b4 | grep -qxF "keep local: --keep b4   take remote: --take b4"'
check "status: b4 has no last sync" 'card b4 | grep -qxF "  no last sync"'
check "status: b4's range-diff" 'card b4 | grep -qE "^compare: git range-diff [0-9a-f]+\.\.[0-9a-f]+ [0-9a-f]+\.\.[0-9a-f]+$"'
check "status: next is the decision" 'echo "$out" | grep -qxF "Next: gh stackx pull --keep b4 or --take b4"'
set +e; out=$($X pull --no-fetch 2>&1); rc=$?; set -e; echo "$out"; echo "exit=$rc"
check "pull exits 3" '[ $rc = 3 ]'
check "pull's plan: b4 to decide, with the flags" '[ "$(card b4 | head -1)" = "You decide" ] && card b4 | grep -qxF "keep local: --keep b4   take remote: --take b4"'
check "pull's plan: b4 has no last sync, and its range-diff" 'card b4 | grep -qxF "  no last sync" && card b4 | grep -qE "^compare: git range-diff [0-9a-f]+\.\.[0-9a-f]+ [0-9a-f]+\.\.[0-9a-f]+$"'
check "pull's plan: b2 taken from the remote, b3 kept local" '[ "$(card b2 | head -1)" = "Pull takes the remote" ] && [ "$(card b3 | head -1)" = "Pull keeps local" ]'
check "pull's plan: no table" '! echo "$out" | grep -q "vs remote"'
jrun pull --no-fetch
check "pull --json exits 3" '[ $rc = 3 ]'
jcheck "pull --json: b4 to decide, with no last sync" '.command == "pull" and .next == "decide" and (.layers[3] | .pullChoice == "decide" and .why == "no last sync" and .lastSync == null)'
jcheck "pull --json: nothing applied" '.pull == {applied: false, backup: null, moved: [], shapeImported: false, conflict: null}'
git branch --show-current; git log --oneline -1 b3

step "pull --keep b4"
jrun pull --no-fetch --keep b4 --dry-run
jcheck "pull --dry-run --json: what would move" '.pull == {applied: false, backup: null, moved: ["b2","b3","b4","b5"], shapeImported: false, conflict: null}'
out=$($X pull --no-fetch --keep b4 2>&1); echo "$out"
check "pull --keep: b4 kept local, as chosen, replayed onto b3" '[ "$(card b4 | head -1)" = "Pull keeps local" ] && card b4 | grep -qxF "  chosen with --keep b4" && card b4 | grep -qxF "replays 1 local commit onto b3"'
check "pull --keep: b5 taken from the remote, replayed onto b4" '[ "$(card b5 | head -1)" = "Pull takes the remote" ] && card b5 | grep -qxF "replays 1 remote commit onto b4"'
check "pull --keep: a line per replay, ticked done" 'echo "$out" | grep -qxF "✓ b3: replayed 2 local commits onto b2" && echo "$out" | grep -qxF "✓ b4: replayed 1 local commit onto b3" && echo "$out" | grep -qxF "✓ b5: replayed 1 remote commit onto b4"'
check "pull --keep: piped, no carriage return" '! echo "$out" | grep -q $'"'"'\r'"'"''
check "pull --keep: then the verdict, and push next" 'echo "$out" | sed -n "/^Moved/,\$p" | grep -q "^Ahead of the remote\." && echo "$out" | grep -qxF "Next: gh stackx push"'
echo "--- b3 layer:"; git log --oneline origin/b2..b3
echo "--- b4 content f4:"; cat <(git show b4:f4)
echo "--- chain check"; for p in "origin/main b2" "b2 b3" "b3 b4" "b4 b5"; do set -- $p; git merge-base --is-ancestor $1 $2 && echo "$2 contains $1"; done

step "push dry (non-tty, no --yes)"
stack_json b1
out=$($X push --no-fetch 2>&1); echo "$out"
check "push's plan: the verdict first" '[ "$(echo "$out" | head -1)" = "Ahead of the remote.  5 layers · main on origin · local main is 1 commit behind" ]'
check "push's plan: b3 sent, a force push, and its PR diff after it" '[ "$(card b3 | head -1)" = "Push sends local" ] && card b3 | grep -qxF "push: force" && card b3 | grep -qxF "PR diff after push: 2 files, +2 −1"'
check "push's plan: b2 and merged b1 need nothing" 'echo "$out" | grep -qxF "Nothing to do  ✓ b2   ● b1 (merged, prunable)"'
check "push's plan: no table" '! echo "$out" | grep -q "after push  *check"'
jrun push --no-fetch
check "push --json without --yes exits 0" '[ $rc = 0 ]'
jcheck "push --json: the plan, nothing applied" '.push == {applied: false, layers: [{name: "b3", kind: "force", blocked: null}, {name: "b4", kind: "force", blocked: null}, {name: "b5", kind: "force", blocked: null}]}'
step "push --yes"
$X push --no-fetch --yes
$X status

step "teammate adds commit to b5 and pushes"
cd "$ROOT/mate"; git fetch -q origin; git switch -q -C b5 origin/b5
echo "mate b5 extra" >> f5; git commit -qam "b5: teammate commit"; git push -q origin b5
cd "$ROOT/me"
step "me: amend b3 and restack locally with stale b5, then push (expect out of sync, exit 4)"
git switch -q b3; echo "b3 more" >> f3; git commit -qam "b3: more local work"
git switch -q b5; git rebase -q --update-refs --onto b3 b3@{1} b5 2>/dev/null || true
git switch -q b3
stack_json b1
git fetch -q origin
set +e; $X push --no-fetch --yes; echo "exit=$?"; set -e
jrun push --no-fetch --yes
check "push --json exits 4" '[ $rc = 4 ]'
jcheck "push --json: b5 blocks it, out of sync; b3 and b4 would go" '(.push.applied | not) and .next == "pull"
  and .push.layers == [{name: "b3", kind: "fast-forward", blocked: null}, {name: "b4", kind: "force", blocked: null}, {name: "b5", kind: "force", blocked: {reason: "out-of-sync", override: null}}]'

step "pull (should take teammate's b5 and replay it onto my b4)"
out=$($X pull --no-fetch 2>&1); echo "$out"
check "b5 behind, rebased: pull takes the remote" '[ "$(card b5 | head -1)" = "Pull takes the remote" ] && card b5 | grep -qxF "↓ behind: 1 remote commit, rebased"'
git log --oneline -3 b5
step "push --yes after pull"
$X push --no-fetch --yes

step "conflict path: teammate edits b2 on the same line my new b3 commit touches"
cd "$ROOT/mate"; git fetch -q origin; git switch -q -C b2 origin/b2
printf 'line1\nline2 TEAMMATE\nline3\n' > f3; git commit -qam "b2: teammate edits f3"; git push -q origin b2
cd "$ROOT/me"
git switch -q b3; printf 'line1\nline2 ME\nline3\nb3 change\nb3 more\n' > f3; git commit -qam "b3: me edits f3 line2"
git rebase -q --update-refs --onto b3 b3@{1} b5 2>/dev/null; git switch -q b3
stack_json b1
git fetch -q origin
set +e; out=$($X pull --no-fetch 2>&1); rc=$?; set -e; echo "$out"; echo "exit=$rc"
check "conflict: exits 3" '[ $rc = 3 ]'
check "conflict: b3's replay marked failed" 'echo "$out" | grep -qxF "✗ b3: conflict replaying 4 local commits onto b2"'
check "conflict: the conflicted files" 'echo "$out" | grep -A1 -xF "Conflicted files:" | grep -qxF "  f3"'
check "conflict: the two commands" 'echo "$out" | grep -qxF "Fix the files, git add them, then run: gh stackx pull --continue" && echo "$out" | grep -qxF "To give up: gh stackx pull --abort"'
check "conflict: none of the output git printed" '! echo "$out" | grep -q "^CONFLICT\|^Auto-merging\|^error: could not apply"'
step "abort"
$X pull --abort; git branch --show-current; git status -sb | head -1
step "pull again, resolve, continue"
set +e; $X pull --no-fetch; echo "exit=$?"; set -e
printf 'line1\nline2 TEAMMATE+ME\nline3\nb3 change\nb3 more\n' > f3; git add f3
out=$($X pull --continue 2>&1); echo "$out"
check "continue: b3 ticked done, then the layers above" 'echo "$out" | grep -qxF "✓ b3: replayed 4 local commits onto b2" && echo "$out" | grep -qxF "✓ b4: replayed 1 local commit onto b3"'
git show b3:f3
# b3's three GitHub commits were replayed onto the teammate's b2: the f4 one is
# unchanged, the two small f3 ones changed context, and one commit is new (#10).
out=$($X status --no-fetch 2>&1 || true)
check "b3 shows 2 edited, +1 local" 'card b3 | grep -qxF "⇅ diverged: 2 edited, +1 local, +0 remote"'

step "prune merged b1 (non-tty without --yes, then --yes), then restore"
stack_json b1
$X prune
echo $(( $(cat "$ROOT/.clock") + 2 * 24 * 3600 )) > "$ROOT/.clock"   # two days after the pulls' backups
$X prune --yes
git branch --list b1
out=$($X restore); echo "$out"
check "restore lists the backups under their count" 'echo "$out" | head -1 | grep -qxF "Backups (4)"'
check "restore lists the newest first: prune's backup of b1, just now" 'echo "$out" | sed -n 2p | grep -qE "^  [0-9]{8}-[0-9]{6}-[0-9]+  just now  b1$"'
check "restore lists each backup's age and branches" '[ "$(echo "$out" | grep -cE "^  [0-9]{8}-[0-9]{6}-[0-9]+  2d ago    b2, b3, b4, b5$")" = 2 ] && echo "$out" | grep -qE "^  [0-9]{8}-[0-9]{6}-[0-9]+  2d ago    b5$"'
check "restore says how to restore one" 'echo "$out" | tail -1 | grep -qxF "Restore one: gh stackx restore <id>"'
id=$(git for-each-ref --format='%(refname)' refs/stackx/backup/ | sed -E 's#refs/stackx/backup/([^/]+)/.*#\1#' | sort -u | tail -1)
$X restore "$id" --yes
git branch --list b1
git worktree add -q ../me-wt b1
jrun prune --yes
jcheck "prune --json: b1 kept, checked out in another worktree" '.prune == {applied: true, backup: null, deleted: [], kept: [{name: "b1", why: "checked out in another worktree"}]}'
git worktree remove ../me-wt
jrun prune
check "prune --json without --yes exits 0, deletes nothing" '[ $rc = 0 ] && git rev-parse -q --verify refs/heads/b1 >/dev/null'
jcheck "prune --json: the plan names b1" '.command == "prune" and .prune == {applied: false, backup: null, deleted: ["b1"], kept: []} and .layers[0].prunable'
jrun prune --yes
jcheck "prune --yes --json: b1 deleted, with a backup; no longer prunable" '.prune.applied and .prune.deleted == ["b1"] and (.prune.backup | type == "string") and (.layers[0].prunable | not)'
pruned=$(jq -r .prune.backup <<<"$json")
jrun restore
jcheck "restore --json: the backups, with their branches and times" '.version == 1 and .command == "restore" and .restored == null
  and any(.backups[]; .id == "'"$pruned"'" and .branches == ["b1"]) and all(.backups[]; .created | test("^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$"))'
jrun restore "$pruned" --yes
check "restore --json brings b1 back" '[ $rc = 0 ] && git rev-parse -q --verify refs/heads/b1 >/dev/null'
jcheck "restore --json: restored names the backup" '.restored == "'"$pruned"'"'

# ---------------------------------------------------------------- layer bases
# Fresh sandboxes. A layer's base must follow its parent's previous position, so pull
# never replays a lower layer's commits into the layer above.

# Three layers c1 <- c2 <- c3 on main in $ROOT/$1, pushed, synced. Leaves cwd in $ROOT/$1.
fresh_stack() {
  cd "$ROOT"; rm -rf "$1" "$1.git" "$1-mate"
  git init -q --bare -b main "$1.git"; git clone -q "$1.git" "$1" 2>/dev/null; cd "$1"; git switch -q -c main
  for f in g1 g2 g3; do printf 'a\nb\nc\n' > $f; done; git add .; git commit -qm init; git push -q origin main
  git switch -q -c c1; echo c1 >> g1; git commit -qam c1
  git switch -q -c c2; echo "c2 v1" >> g2; git commit -qam c2
  git switch -q -c c3; echo c3 >> g3; git commit -qam c3
  git push -q origin c1 c2 c3
  export STACKX_STACK_JSON=$ROOT/$1.json
  stack_json3; $X status >/dev/null
}
stack_json3() { # [merged branch]; layers from $LAYERS (default c1 c2 c3), PR 1<n> for c<n> when $PRS is set
  local p=main c="" b m
  { printf '{"trunk":"main","branches":['
    for b in ${LAYERS:-c1 c2 c3}; do
      m=false; if [ "$b" = "${1:-}" ]; then m=true; fi
      pr=""; if [ -n "${PRS:-}" ]; then pr=',"pr":{"number":1'"${b#c}"'}'; fi
      printf '%s{"name":"%s","head":"%s","base":"%s","isMerged":%s,"isQueued":false%s}' "$c" $b "$(rev $b)" "$(rev $p)" $m "$pr"
      c=,; p=$b
    done
    echo ']}'; } > "${OUT_JSON:-$STACKX_STACK_JSON}"
}
rev() { git rev-parse -q --verify "refs/heads/$1" || git rev-parse "origin/$1"; }
stacks_json() { # <stack number> <layer>...: the stacks API response for these layers
  local n=$1 c="" b; shift
  { printf '[{"id":1,"number":%s,"base":{"ref":"main"},"open":true,"pull_requests":[' "$n"
    for b in "$@"; do
      printf '%s{"number":1%s,"state":"open","draft":false,"merged_at":null,"head":{"ref":"%s","sha":"%s"}}' "$c" "${b#c}" $b "$(git rev-parse origin/$b)"
      c=,
    done
    echo ']}]'; } > "$STACKX_STACKS_JSON"
}

step "teammate amends c2 and force-pushes; I have no local work; pull"
fresh_stack amend
git clone -q ../amend.git ../amend-mate 2>/dev/null; cd ../amend-mate
git switch -q c2; printf 'a\nb\nc\nc2 v2 amended\n' > g2; git commit -q --amend -am "c2 amended"; git push -q -f origin c2
cd ../amend; git fetch -q origin; stack_json3
set +e; out=$($X pull --no-fetch 2>&1); rc=$?; set -e; echo "$out"
check "pull exits 0" '[ $rc = 0 ]'
check "c3, in sync, restacked onto the remote's c2" '[ "$(card c3 | head -1)" = "Pull restacks" ] && card c3 | grep -qxF "replays 1 commit onto c2"'
check "c2 is the remote's amended copy" '[ "$(git rev-parse c2)" = "$(git rev-parse origin/c2)" ]'
check "c3 layer is one commit" '[ "$(git rev-list --count c2..c3)" = 1 ]'
check "c3 has no old c2 content" '! git show c3:g2 | grep -q "c2 v1"'

step "c1 squash-merged and GitHub restacked c2/c3; I commit on old c2 without restacking c3; pull, then push"
fresh_stack norestack
git clone -q ../norestack.git ../norestack-mate 2>/dev/null; cd ../norestack-mate
git branch -q c1 origin/c1; git branch -q c2 origin/c2; git branch -q c3 origin/c3
git merge -q --squash c1 >/dev/null; git commit -qm "c1 (#1)"; git push -q origin main
oc2=$(git rev-parse c2); git rebase -q --onto main c1 c2; git rebase -q --onto c2 "$oc2" c3
git push -q -f origin c2 c3
cd ../norestack; git fetch -q origin
git switch -q c2; echo "c2 more" >> g2; git commit -qam "c2: more"
git switch -q c3; stack_json3 c1
set +e; out=$($X pull --no-fetch 2>&1); rc=$?; set -e; echo "$out"
check "pull exits 0" '[ $rc = 0 ]'
check "c2 kept local, replayed onto its base on the remote" '[ "$(card c2 | head -1)" = "Pull keeps local" ] && card c2 | grep -qxF "replays 2 local commits onto its base on the remote"'
check "c3 contains new c2" 'git merge-base --is-ancestor c2 c3'
check "c3 layer is one commit" '[ "$(git rev-list --count c2..c3)" = 1 ]'
check "c3 is on new main" 'git merge-base --is-ancestor origin/main c3'
stack_json3 c1
set +e; $X push --no-fetch --yes; rc=$?; set -e
check "push exits 0" '[ $rc = 0 ]'
check "remote c3 matches local" '[ "$(git rev-parse c3)" = "$(git rev-parse origin/c3)" ]'

step "push to a teammate's PRs names the owner; never blocks"
fresh_stack owner
cat > ../owner-prs.json <<'JSON'
{"data":{"viewer":{"login":"Me"},"repository":{
 "p11":{"additions":1,"deletions":0,"changedFiles":1,"baseRefName":"main","author":{"login":"me"}},
 "p12":{"additions":1,"deletions":0,"changedFiles":1,"baseRefName":"c1","author":{"login":"alice"}},
 "p13":{"additions":1,"deletions":0,"changedFiles":1,"baseRefName":"c2","author":{"login":"alice"}}}}}
JSON
git switch -q c2; echo "c2 more" >> g2; git commit -qam "c2: more"; echo "c2 again" >> g2; git commit -qam "c2: again"
git switch -q c3; git rebase -q c2
PRS=1 stack_json3
# STACKX_NO_GH is cleared below so the PR hook answers; fake the stacks API too, or it calls GitHub.
export STACKX_STACKS_JSON=$ROOT/owner-stacks.json; stacks_json 7 c1 c2 c3
out=$(STACKX_NO_GH= STACKX_PR_JSON=$ROOT/owner-prs.json $X push --no-fetch 2>&1); rc=$?; echo "$out"
check "dry push exits 0" '[ $rc = 0 ]'
check "plan: fast-forward names owner" 'card c2 | grep -qxF "push: fast-forward · adds 2 commits to @alice'"'"'s PR"'
check "plan: rewrite names owner" 'card c3 | grep -qxF "push: force · rewrites @alice'"'"'s PR"'
check "plan: c2's PR diff now and after the push" 'card c2 | grep -qxF "PR diff: 1 file, +1 −0  → after push: 1 file, +3 −0"'
check "line above confirmation (c2)" 'echo "$out" | grep -qx "Not your PR: adds 2 commits to @alice'"'"'s PR #12 (c2)."'
check "line above confirmation (c3)" 'echo "$out" | grep -qx "Not your PR: rewrites @alice'"'"'s PR #13 (c3)."'
check "not blocked" '! echo "$out" | grep -q "^Blocked ("'
STACKX_NO_GH= STACKX_PR_JSON=$ROOT/owner-prs.json jrun push --no-fetch
jcheck "push --json: each PR's owner, and whether it is mine" '[.layers[].pr | {number, owner, mine}] == [{number: 11, owner: "me", mine: true}, {number: 12, owner: "alice", mine: false}, {number: 13, owner: "alice", mine: false}]'
jcheck "push --json: a fast-forward to c2, a force to c3; shapes the same" '.push.layers == [{name: "c2", kind: "fast-forward", blocked: null}, {name: "c3", kind: "force", blocked: null}] and .shape == "same"'
jcheck "push --json: c2's PR diff now and after the push" '.layers[1].diff == {now: {files: 1, additions: 1, deletions: 0}, afterPush: {files: 1, additions: 3, deletions: 0}}'
sed 's/"alice"}}}}}/"me"}}}}}/' ../owner-prs.json > ../owner-prs-mine.json
out=$(STACKX_NO_GH= STACKX_PR_JSON=$ROOT/owner-prs-mine.json $X push --no-fetch 2>&1); echo "$out"
check "own PR (login in other case) not named" '! echo "$out" | grep -q "#13 (c3)" && echo "$out" | grep -q "#12 (c2)"'
grep -v '"p13"' ../owner-prs.json | sed 's/"alice"}},$/"alice"}}}}}/' > ../owner-prs-no13.json
out=$(STACKX_NO_GH= STACKX_PR_JSON=$ROOT/owner-prs-no13.json $X push --no-fetch 2>&1); echo "$out"
check "PR missing from the answer: owner unknown" 'echo "$out" | grep -qxF "owner unknown: PR #13 (c3)."'
out=$(STACKX_NO_GH= STACKX_PR_JSON=$ROOT/missing.json $X push --no-fetch 2>&1); rc=$?; echo "$out"
check "query failure: push still offered" '[ $rc = 0 ] && echo "$out" | grep -q "Re-run with --yes"'
check "query failure: owner unknown" 'echo "$out" | grep -qx "owner unknown: couldn'"'"'t reach GitHub" && card c2 | grep -qxF "push: fast-forward · owner unknown: couldn'"'"'t reach GitHub"'
STACKX_NO_GH= STACKX_PR_JSON=$ROOT/missing.json jrun push --no-fetch
jcheck "push --json, GitHub unreachable: owners unknown, and the warnings" '[.layers[].pr.owner] == [null, null, null]
  and (.warnings[0] | startswith("could not read PR sizes from GitHub: ")) and any(.warnings[]; . == "owner unknown: couldn'"'"'t reach GitHub")'
STACKX_NO_GH= STACKX_PR_JSON=$ROOT/owner-prs.json jrun push --no-fetch --yes
check "push --yes exits 0" '[ $rc = 0 ] && [ "$(git rev-parse c3)" = "$(git rev-parse origin/c3)" ]'
jcheck "push --yes --json: applied; the layers after it, in sync" '.push.applied and [.push.layers[].name] == ["c2","c3"] and ([.layers[].state] | all(. == "in-sync")) and .verdict == "in-sync" and .next == "none"'
unset STACKX_STACKS_JSON

# ---------------------------------------------------------------- out of sync
# push refuses (exit 4) while pull would move a branch: the remote has changes you haven't pulled.
REFUSAL="gh stackx: the remote has changes you haven't pulled: run gh stackx pull"
# Clone $1 as a teammate in $1-mate with every layer checked out locally; cwd stays there.
mate_of() { cd "$ROOT"; rm -rf "$1-mate"; git clone -q "$1.git" "$1-mate" 2>/dev/null; cd "$1-mate"; for b in c1 c2 c3; do q git branch $b origin/$b; done; }
refused() { # <label> <branch> <reason>
  check "$1: push exits 4" '[ $rc = 4 ]'
  check "$1: refusal line" 'echo "$out" | grep -qxF "$REFUSAL"'
  want="out of sync: $2 ($3)"
  check "$1: names $2 ($3)" 'echo "$out" | grep -qxF "$want"'
  check "$1: nothing pushed" '[ "$(git rev-parse origin/c3)" = "$(git ls-remote ../$LABEL.git refs/heads/c3 | cut -f1)" ]'
}
push_out() { set +e; out=$($X push --no-fetch --yes 2>&1); rc=$?; set -e; echo "$out"; }

step "out of sync, behind: teammate adds a commit to c2; I commit on c3; push"
LABEL=oos-behind; fresh_stack $LABEL; mate_of $LABEL
git switch -q c2; echo mate >> g2; git commit -qam "c2: mate"; git push -q origin c2
cd ../$LABEL; git fetch -q origin; git switch -q c3; echo mine >> g3; git commit -qam "c3: mine"; stack_json3
push_out; refused behind c2 "behind the remote"

step "out of sync, restacked: teammate rebases the stack onto a newer main; I commit on c3; push"
LABEL=oos-restack; fresh_stack $LABEL; mate_of $LABEL
git switch -q main; echo trunk >> g3.main; git add g3.main; git commit -qm "main: more"; git push -q origin main
git rebase -q main c1 2>/dev/null; git rebase -q c1 c2 2>/dev/null; git rebase -q c2 c3 2>/dev/null; git push -q -f origin c1 c2 c3
cd ../$LABEL; git fetch -q origin; git switch -q c3; echo mine >> g3; git commit -qam "c3: mine"; stack_json3
push_out; refused restacked c1 "restacked on the remote"

step "out of sync, changed on the remote: teammate amends c2; I commit on c3; push"
LABEL=oos-amend; fresh_stack $LABEL; mate_of $LABEL
git switch -q c2; echo amended >> g2; git commit -q --amend -am "c2 amended"; git push -q -f origin c2
cd ../$LABEL; git fetch -q origin; git switch -q c3; echo mine >> g3; git commit -qam "c3: mine"; stack_json3
push_out; refused "changed on the remote" c2 "changed on the remote"

step "out of sync, both sides: teammate and I each amend c2; push, then pull --keep c2 and push"
git switch -q c2; echo "my amend" >> g2; git commit -q --amend -am "c2 my amend"; git rebase -q --onto c2 c2@{1} c3; git switch -q c3; stack_json3
push_out; refused "both sides" c2 "diverged"
q $X pull --no-fetch --keep c2; stack_json3
push_out
check "after pull --keep: push exits 0" '[ $rc = 0 ]'
check "after pull --keep: not refused" '! echo "$out" | grep -q "out of sync"'
check "after pull --keep: c2 pushed" '[ "$(git rev-parse c2)" = "$(git ls-remote ../$LABEL.git refs/heads/c2 | cut -f1)" ]'

step "out of sync, remote-only: c3 has no local branch; I commit on c2; push"
LABEL=oos-remote-only; fresh_stack $LABEL
git switch -q c2; git branch -q -D c3; echo mine >> g2; git commit -qam "c2: mine"
push_out; refused remote-only c3 "remote-only"

# ---------------------------------------------------------------- shape
# The remote's shape comes from the stacks API, faked through STACKX_STACKS_JSON. pull's
# `gh stack unstack --local` / `gh stack checkout <n>` go to a stub gh that logs its calls and,
# on checkout, does what gh-stack does: tracks the remote's layers and leaves you on the top one.
mkdir -p "$ROOT/stubgh"
cat > "$ROOT/stubgh/gh" <<'STUB'
#!/usr/bin/env bash
echo "gh $*" >> "$GH_LOG"
case "$*" in
  "stack unstack --local") exit 0 ;;
  "stack checkout "*)
    for b in $CHECKOUT_LAYERS; do git rev-parse -q --verify "refs/heads/$b" >/dev/null || git branch -q --track "$b" "origin/$b"; done
    cp "$CHECKOUT_JSON" "$STACKX_STACK_JSON"; git switch -q "${CHECKOUT_LAYERS##* }"; exit 0 ;;
esac
echo "stub gh: unexpected: $*" >&2; exit 1
STUB
chmod +x "$ROOT/stubgh/gh"
shape_run() { # <command...>: run stackx with the stub gh; sets out, rc
  set +e; out=$(PATH="$ROOT/stubgh:$PATH" "$X" "$@" 2>&1); rc=$?; set -e; echo "$out"
}

step "shape extends: teammate adds c4 on the remote; I have an unpushed commit on c3"
LABEL=shape-ext; fresh_stack $LABEL; mate_of $LABEL
git switch -q -c c4 c3; echo c4 >> g1; git commit -qam c4; git push -q origin c4
cd ../$LABEL; git fetch -q origin; git switch -q c3; echo mine >> g3; git commit -qam "c3: mine"
export PRS=1 STACKX_STACKS_JSON=$ROOT/$LABEL-stacks.json GH_LOG=$ROOT/$LABEL-gh.log
export CHECKOUT_LAYERS="c1 c2 c3 c4" CHECKOUT_JSON=$ROOT/$LABEL-after.json
stack_json3; stacks_json 7 c1 c2 c3 c4
LAYERS="c1 c2 c3 c4" OUT_JSON=$CHECKOUT_JSON stack_json3
: > "$GH_LOG"
shape_run status --no-fetch
check "status exits 0" '[ $rc = 0 ]'
check "c4: remote-only, added on the remote, for pull to take" '[ "$(card c4 | head -1)" = "Pull takes the remote" ] && card c4 | grep -qxF "⇣ remote-only: added to the stack on the remote" && card c4 | grep -qxF "c4 #14"'
check "next is pull" 'echo "$out" | grep -qxF "Next: gh stackx pull"'
jrun status --no-fetch
jcheck "status --json: the remote's shape extends yours; c4 remote-only, for pull to take" '.shape == "extends" and .next == "pull"
  and (.layers[3] | .name == "c4" and .state == "remote-only" and .pr.number == 14 and .pullChoice == "take-remote" and .local == null and .commits.remote == 1)'
shape_run push --no-fetch --yes
check "push exits 4" '[ $rc = 4 ]'
check "push names c4 remote-only" 'echo "$out" | grep -qxF "out of sync: c4 (remote-only)"'
check "push: gh stack not called" '[ ! -s "$GH_LOG" ]'
shape_run pull --no-fetch --dry-run
check "dry run exits 0" '[ $rc = 0 ] && [ ! -s "$GH_LOG" ]'
check "dry run: no local c4" '! git rev-parse -q --verify refs/heads/c4 >/dev/null'
jrun pull --no-fetch --dry-run
jcheck "pull --dry-run --json: would create c4 and add it to the stack" '.pull == {applied: false, backup: null, moved: ["c4"], shapeImported: true, conflict: null}'
check "pull --dry-run --json: gh stack not called" '[ ! -s "$GH_LOG" ]'
mine=$(git rev-parse c3)
ids_before=$(git for-each-ref --format='%(refname)' refs/stackx/backup/ | cut -d/ -f4 | sort -u | wc -l)
shape_run pull --no-fetch
check "pull exits 0" '[ $rc = 0 ]'
added_id=$(echo "$out" | sed -nE 's/^Adding .* Backup: ([^ ]+)$/\1/p')
moved_id=$(echo "$out" | sed -nE 's/^Moved [0-9]+ branch\(es\)\. Backup: ([^ ]+) .*/\1/p')
ids_after=$(git for-each-ref --format='%(refname)' refs/stackx/backup/ | cut -d/ -f4 | sort -u | wc -l)
check "one backup for the pull" '[ -n "$added_id" ] && [ "$added_id" = "$moved_id" ] && [ $((ids_after - ids_before)) = 1 ]'
check "the backup holds c3 as it was, and no c4 (it didn't exist)" '[ "$(git rev-parse refs/stackx/backup/$added_id/c3)" = "$mine" ] && ! git rev-parse -q --verify refs/stackx/backup/$added_id/c4 >/dev/null'
check "pull ran unstack --local then checkout 7" '[ "$(cat "$GH_LOG")" = "$(printf "gh stack unstack --local\ngh stack checkout 7")" ]'
check "pull says it adds c4, with a backup" 'echo "$out" | grep -qE "^Adding the remote'"'"'s layers c4 to your stack \(gh stack unstack --local; gh stack checkout 7\)\. Backup: [^ ]+$"'
check "back on c3" '[ "$(git branch --show-current)" = c3 ]'
check "c3 kept my unpushed commit" '[ "$(git rev-parse c3)" = "$mine" ]'
check "c4 now local, on my c3" 'git merge-base --is-ancestor c3 c4 && [ "$(git rev-list --count c3..c4)" = 1 ]'
check "after the pull, nothing left to pull: push next" 'echo "$out" | sed -n "/^Moved/,\$p" | grep -q "^Ahead of the remote\." && echo "$out" | grep -qxF "Next: gh stackx push"'

step "shape extends, and c3 diverged: pull stops for a decision before adding c4"
unset STACKX_STACKS_JSON; LABEL=shape-ask; fresh_stack $LABEL; mate_of $LABEL
git switch -q c3; echo mate >> g3; git commit -q --amend -am "c3 mate"; git push -q -f origin c3
git switch -q -c c4 c3; echo c4 >> g1; git commit -qam c4; git push -q origin c4
cd ../$LABEL; git fetch -q origin; git switch -q c3; echo mine >> g3; git commit -q --amend -am "c3 mine"
export STACKX_STACKS_JSON=$ROOT/$LABEL-stacks.json GH_LOG=$ROOT/$LABEL-gh.log CHECKOUT_JSON=$ROOT/$LABEL-after.json
stack_json3; stacks_json 7 c1 c2 c3 c4
LAYERS="c1 c2 c3 c4" OUT_JSON=$CHECKOUT_JSON stack_json3
: > "$GH_LOG"; before=$(git for-each-ref refs/heads refs/stackx/backup)
shape_run pull --no-fetch
check "pull exits 3" '[ $rc = 3 ]'
check "asks about c3" '[ "$(card c3 | head -1)" = "You decide" ] && card c3 | grep -qxF "  both changed since last sync"'
check "gh stack not called, nothing changed" '[ ! -s "$GH_LOG" ] && [ "$(git for-each-ref refs/heads refs/stackx/backup)" = "$before" ]'
step "shape extends, and replaying c4 conflicts: abort leaves the stack as it was (#33)"
unset STACKX_STACKS_JSON; LABEL=shape-abort; fresh_stack $LABEL; mate_of $LABEL
git switch -q -c c4 c3; echo c4 >> g1; git commit -qam c4; git push -q origin c4
cd ../$LABEL; git fetch -q origin; git switch -q c3; echo mine >> g1; git commit -qam "c3: mine, on c4's line"
export STACKX_STACKS_JSON=$ROOT/$LABEL-stacks.json GH_LOG=$ROOT/$LABEL-gh.log CHECKOUT_JSON=$ROOT/$LABEL-after.json
stack_json3; stacks_json 7 c1 c2 c3 c4; cp "$STACKX_STACK_JSON" ../$LABEL-before.json
LAYERS="c1 c2 c3 c4" OUT_JSON=$CHECKOUT_JSON stack_json3
: > "$GH_LOG"; before=$(git for-each-ref refs/heads)
shape_run pull --no-fetch
check "pull exits 3 on the conflict" '[ $rc = 3 ]'
check "gh stack not called before the replays finish" '[ ! -s "$GH_LOG" ]'
check "conflict says nothing moved" 'echo "$out" | grep -qxF "Conflict while replaying c4. No branch has moved yet."'
shape_run pull --abort
check "abort exits 0" '[ $rc = 0 ]'
check "abort: stack keeps its old shape, gh stack never called" 'cmp -s "$STACKX_STACK_JSON" ../$LABEL-before.json && [ ! -s "$GH_LOG" ]'
check "abort: no branch moved or created" '[ "$(git for-each-ref refs/heads)" = "$before" ] && [ "$(git branch --show-current)" = c3 ]'
shape_run pull --no-fetch
check "pull again conflicts" '[ $rc = 3 ]'
printf 'a\nb\nc\nmine\nc4\n' > g1; git add g1
jrun pull --continue
check "continue exits 0" '[ $rc = 0 ]'
jcheck "continue --json: c4 added to the stack; the shapes now the same" '.pull.shapeImported and .shape == "same" and any(.pull.moved[]; . == "c4") and [.layers[].name] == ["c1","c2","c3","c4"]'
check "continue adds c4 to the stack" '[ "$(cat "$GH_LOG")" = "$(printf "gh stack unstack --local\ngh stack checkout 7")" ]'
check "continue: back on c3, c4 one commit on it" '[ "$(git branch --show-current)" = c3 ] && [ "$(git rev-list --count c3..c4)" = 1 ]'

cd ../shape-ext; export STACKX_STACKS_JSON=$ROOT/shape-ext-stacks.json GH_LOG=$ROOT/shape-ext-gh.log CHECKOUT_JSON=$ROOT/shape-ext-after.json

step "shapes differ: the remote reorders c2 and c3"
LAYERS="c1 c2 c3 c4" stack_json3
stacks_json 7 c1 c3 c2 c4
: > "$GH_LOG"; before=$(git for-each-ref refs/heads)
shape_run status --no-fetch
check "status exits 0" '[ $rc = 0 ]'
check "status shows both shapes" 'echo "$out" | grep -qxF "  local:  c1 -> c2 -> c3 -> c4" && echo "$out" | grep -qxF "  remote: c1 -> c3 -> c2 -> c4"'
check "next is gh stack sync" 'echo "$out" | grep -qxF "Next: gh stack sync (gh stackx pull and push refuse while the shapes differ)"'
shape_run pull --no-fetch
check "pull exits 1" '[ $rc = 1 ]'
check "pull points to gh stack sync" 'echo "$out" | grep -qxF "gh stackx: the remote'"'"'s stack differs from yours: run gh stack sync"'
shape_run push --no-fetch --yes
check "push exits 4" '[ $rc = 4 ]'
check "push points to gh stack sync" 'echo "$out" | grep -qxF "gh stackx: the remote'"'"'s stack differs from yours: run gh stack sync"'
check "nothing moved, gh stack not called" '[ "$(git for-each-ref refs/heads)" = "$before" ] && [ ! -s "$GH_LOG" ]'
jrun push --no-fetch --yes
check "push --json exits 4" '[ $rc = 4 ]'
jcheck "push --json: shapes differ; nothing planned" '.verdict == "shapes-differ" and .next == "sync" and .shape == "differs" and .push == {applied: false, layers: []}'
jrun pull --no-fetch
check "pull --json exits 1: nothing on stdout, the error on stderr" '[ $rc = 1 ] && [ -z "$json" ] && [ "$err" = "gh stackx: the remote'"'"'s stack differs from yours: run gh stack sync" ]'

step "shape: an unsubmitted local layer on top doesn't count"
git switch -q -c c5 c4; echo c5 >> g2; git commit -qam c5
LAYERS="c1 c2 c3 c4 c5" stack_json3; sed -i.bak 's/,"pr":{"number":15}//' "$STACKX_STACK_JSON"
stacks_json 7 c1 c2 c3 c4
shape_run status --no-fetch
check "status exits 0" '[ $rc = 0 ]'
check "no shape message" '! echo "$out" | grep -q "stack differs\|layers yours lacks"'
git push -q origin c4:refs/heads/c6; git fetch -q origin; stacks_json 7 c1 c2 c3 c4 c6; : > "$GH_LOG"
shape_run pull --no-fetch
check "remote adds c6 where my unsubmitted c5 sits: pull exits 1" '[ $rc = 1 ] && [ ! -s "$GH_LOG" ]'
check "names both" 'echo "$out" | grep -qF "layers yours lacks (c6), above where your unsubmitted layers sit (c5)"'
git switch -q c3

step "shape extends, --no-fetch, and the new layer was never fetched"
unset STACKX_STACKS_JSON; LABEL=shape-unfetched; fresh_stack $LABEL; mate_of $LABEL
git switch -q -c c4 c3; echo c4 >> g1; git commit -qam c4; git push -q origin c4; c4=$(git rev-parse c4)
cd ../$LABEL; git switch -q c3
export STACKX_STACKS_JSON=$ROOT/$LABEL-stacks.json GH_LOG=$ROOT/$LABEL-gh.log
stack_json3; stacks_json 7 c1 c2 c3
sed -i.bak 's/]}]$/,{"number":14,"state":"open","draft":false,"merged_at":null,"head":{"ref":"c4","sha":"'"$c4"'"}}]}]/' "$STACKX_STACKS_JSON"
: > "$GH_LOG"
shape_run status --no-fetch
check "status exits 1" '[ $rc = 1 ]'
check "says c4 isn't fetched" 'echo "$out" | grep -qF "the remote'"'"'s layer c4 (${c4:0:10}) isn'"'"'t fetched: run without --no-fetch"'
shape_run pull --no-fetch
check "pull exits 1, gh stack not called" '[ $rc = 1 ] && [ ! -s "$GH_LOG" ]'
check "pull: no local c4" '! git rev-parse -q --verify refs/heads/c4 >/dev/null'

step "shape: the stacks API fails"
LAYERS="c1 c2 c3 c4" stack_json3
out=$(STACKX_STACKS_JSON=$ROOT/missing.json $X status --no-fetch 2>&1); rc=$?; echo "$out"
check "status exits 0" '[ $rc = 0 ]'
check "warns" 'echo "$out" | grep -q "^warning: couldn'"'"'t check the stack'"'"'s shape on GitHub"'
check "carries on with the local shape" 'echo "$out" | grep -qF "? c4 (missing)" && ! echo "$out" | grep -q "added to the stack on the remote"'
STACKX_STACKS_JSON=$ROOT/missing.json jrun status --no-fetch
jcheck "status --json: the shape unknown, and the warning in the report" '.shape == "unknown" and (.warnings | length == 1) and (.warnings[0] | startswith("couldn'"'"'t check the stack'"'"'s shape on GitHub: "))'
check "status --json: no warning on stderr" '[ -z "$err" ]'
unset PRS STACKX_STACKS_JSON GH_LOG CHECKOUT_LAYERS CHECKOUT_JSON

# A teammate's new top layer c4 sits on c3 from before c1 was squash-merged and GitHub
# restacked c2/c3 (#32). Its base on trunk would carry old c1..c3 commits: pull must find
# c3's earlier tip, or refuse. Leaves cwd in $ROOT/$1, with c4 on the remote only.
off_parent_stack() {
  unset STACKX_STACKS_JSON; fresh_stack $1; mate_of $1
  git merge -q --squash c1 >/dev/null; git commit -qm "c1 (#11)"; git push -q origin main
  oc3=$(git rev-parse c3); oc2=$(git rev-parse c2)
  git rebase -q --onto main c1 c2; git rebase -q --onto c2 "$oc2" c3; git push -q -f origin c2 c3
  cd ../$1; git fetch -q origin; git switch -q c3; stack_json3 c1; q $X pull --no-fetch
  cd ../$1-mate; git switch -q -c c4 "$oc3"; echo c4 >> g1; git commit -qam c4; git push -q origin c4
  cd ../$1; git fetch -q origin
  export PRS=1 STACKX_STACKS_JSON=$ROOT/$1-stacks.json GH_LOG=$ROOT/$1-gh.log
  export CHECKOUT_LAYERS="c2 c3 c4" CHECKOUT_JSON=$ROOT/$1-after.json
  stack_json3 c1; stacks_json 7 c1 c2 c3 c4
  LAYERS="c1 c2 c3 c4" OUT_JSON=$CHECKOUT_JSON stack_json3 c1
  cat > ../$1-prs.json <<'JSON'
{"data":{"viewer":{"login":"me"},"repository":{
 "p12":{"additions":1,"deletions":0,"changedFiles":1,"baseRefName":"main","author":{"login":"me"}},
 "p13":{"additions":1,"deletions":0,"changedFiles":1,"baseRefName":"c2","author":{"login":"me"}},
 "p14":{"additions":4,"deletions":0,"changedFiles":4,"baseRefName":"c3","author":{"login":"alice"}}}}}
JSON
  export STACKX_PR_JSON=$ROOT/$1-prs.json
  : > "$GH_LOG"
}
NOT_ON_PARENT="not on parent: c4 doesn't contain c3 on the remote; ask @alice to restack it"
OFF_REFUSAL="gh stackx: a layer on the remote isn't on its parent, and replaying it from main would carry lower layers' old commits; nothing changed"

step "not on parent: teammate's new c4 on the pre-merge c3; c3's old tip is in my reflogs"
off_parent_stack offpar
shape_run status --no-fetch
check "status exits 0" '[ $rc = 0 ]'
check "status doesn't flag c4: pull can place it on c3's old tip" '! echo "$out" | grep -q "^not on parent"'
shape_run pull --no-fetch
check "pull exits 0" '[ $rc = 0 ]'
check "replays c4's one commit from c3's old tip" 'echo "$out" | grep -qxF "✓ c4: replayed 1 remote commit onto c3"'
check "c4 is its one commit on c3" '[ "$(git rev-list --count c3..c4)" = 1 ] && git merge-base --is-ancestor c3 c4'
check "c4 has no old c1 commit" '! git log --format=%s main..c4 | grep -qx c1'

step "not on parent, and c3's old tip is nowhere: pull refuses before changing anything"
off_parent_stack offpar-gone
git reflog expire --expire=now --all
git for-each-ref --format='delete %(refname)' refs/stackx/backup refs/stackx/synced refs/stackx/synced-base | git update-ref --stdin
before=$(git for-each-ref refs/heads)
shape_run status --no-fetch
check "status flags c4 as not on parent, naming its owner" 'echo "$out" | grep -qxF "$NOT_ON_PARENT"'
jrun status --no-fetch
jcheck "status --json: c4, alice's, not on its parent: restack before pulling" '.next == "restack" and (.layers[] | select(.name == "c4") | .notOnParent and .pr.owner == "alice" and .pr.mine == false)'
shape_run pull --no-fetch
check "pull exits 1" '[ $rc = 1 ]'
check "pull names c4 not on parent" 'echo "$out" | grep -qxF "$NOT_ON_PARENT"'
check "pull says it won't replay from trunk" 'echo "$out" | grep -qxF "$OFF_REFUSAL"'
check "nothing replayed, moved or imported" '[ "$(git for-each-ref refs/heads)" = "$before" ] && [ ! -s "$GH_LOG" ] && ! echo "$out" | grep -q "replayed"'

step "not on parent, c4 already in my stack and in sync: status records no last sync, pull refuses"
off_parent_stack offpar-insync
git branch -q c4 origin/c4; git reflog expire --expire=now --all
git for-each-ref --format='delete %(refname)' refs/stackx/backup refs/stackx/synced refs/stackx/synced-base | git update-ref --stdin
LAYERS="c1 c2 c3 c4" stack_json3 c1
before=$(git for-each-ref refs/heads)
shape_run status --no-fetch
check "status flags c4, in sync, as not on parent" 'echo "$out" | grep -qxF "$NOT_ON_PARENT"'
check "status records no last sync for c4" '! git rev-parse -q --verify refs/stackx/synced-base/c4 >/dev/null'
shape_run pull --no-fetch
check "pull exits 1, after status" '[ $rc = 1 ] && echo "$out" | grep -qxF "$OFF_REFUSAL"'
check "nothing replayed or moved" '[ "$(git for-each-ref refs/heads)" = "$before" ] && ! echo "$out" | grep -q "replayed"'
unset PRS STACKX_STACKS_JSON STACKX_PR_JSON GH_LOG CHECKOUT_LAYERS CHECKOUT_JSON

# ---------------------------------------------------------------- real gh-stack output
# test/fixtures/gh-stack-view/ holds sanitised `gh stack view --json` output from gh-stack
# v0.3.0 (stack b1 <- b2 <- b3 on main), in $FIX. fixture_json swaps its SHAs for this sandbox's.
fixture_json() { # <fixture name>
  sed -e "s/356e5fe437aa36e1f36cacaa793788619b89f5e3/$(git rev-parse main)/g" \
      -e "s/bd9fc5852806c759caf685b37fa8c4636a108afc/$(git rev-parse b1)/g" \
      -e "s/118e84d7adce56ff4f9065cfd7d5728fd469b6f9/$(git rev-parse b2)/g" \
      -e "s/8211910e1405e47b7e774ee054a2566aee5fd750/$(git rev-parse b3)/g" \
      "$FIX/$1.json" > "$STACKX_STACK_JSON"
}

step "real fixture: stack built locally, never pushed (no head, no pr)"
cd "$ROOT"; rm -rf real real.git
git init -q --bare real.git; git clone -q real.git real 2>/dev/null; cd real; git switch -q -c main
echo a > r; git add r; git commit -qm init; git push -q origin main
for b in b1 b2 b3; do git switch -q -c $b; echo $b >> r; git commit -qam $b; done
export STACKX_STACK_JSON=$ROOT/real.json
fixture_json local
set +e; $X status --no-fetch > "$ROOT/real.out" 2>&1; rc=$?; set -e; cat "$ROOT/real.out"
check "status exits 0" '[ $rc = 0 ]'
out=$(cat "$ROOT/real.out")
check "b1 is new, no PR" '[ "$(card b1 | head -1)" = "Push sends local" ] && [ "$(card b1 | sed -n 2p)" = b1 ] && card b1 | grep -qxF "+ new: not on the remote"'
check "b3 is new, no PR" '[ "$(card b3 | sed -n 2p)" = "b3 (here)" ] && card b3 | grep -qxF "+ new: not on the remote"'

step "real fixture: submitted, three PRs"
git push -q origin b1 b2 b3; git fetch -q origin
fixture_json submitted
set +e; $X status --no-fetch > "$ROOT/real.out" 2>&1; rc=$?; set -e; cat "$ROOT/real.out"
check "status exits 0" '[ $rc = 0 ]'
check "every layer in sync" 'grep -qxF "Nothing to do  ✓ b3 (here)   ✓ b2   ✓ b1" "$ROOT/real.out"'
out=$($X pull --no-fetch --dry-run 2>&1); echo "$out"
check "pull --dry-run: nothing to do" 'echo "$out" | grep -qxF "Nothing to do  ✓ b3 (here)   ✓ b2   ✓ b1" && echo "$out" | grep -qxF "Dry run: nothing changed."'
jrun status --no-fetch
jcheck "status --json: each PR's URL, from gh stack" '[.layers[].pr | {number, url}] == [{number: 1, url: "https://github.com/octo-org/scratch/pull/1"}, {number: 2, url: "https://github.com/octo-org/scratch/pull/2"}, {number: 3, url: "https://github.com/octo-org/scratch/pull/3"}]'

step "real fixture: b1 merged on GitHub (isMerged true before any sync)"
fixture_json after-merge
set +e; $X status --no-fetch > "$ROOT/real.out" 2>&1; rc=$?; set -e; cat "$ROOT/real.out"
check "status exits 0" '[ $rc = 0 ]'
check "b1 is merged and prunable" 'grep -qxF "Nothing to do  ✓ b3 (here)   ✓ b2   ● b1 (merged, prunable)" "$ROOT/real.out"'

step "real gh-stack: branch in no stack (gh stack view exits 2)"
mkdir -p "$ROOT/fakebin"
{ echo '#!/usr/bin/env bash'
  echo "cat '$FIX/not-in-stack.err' >&2; exit 2"; } > "$ROOT/fakebin/gh"
chmod +x "$ROOT/fakebin/gh"
git switch -q -c loose main
set +e; out=$(env -u STACKX_STACK_JSON PATH="$ROOT/fakebin:$PATH" $X status --no-fetch 2>&1); rc=$?; set -e
echo "$out"
check "status exits 1" '[ $rc = 1 ]'
check "passes gh-stack's message through" 'grep -q "is not part of a stack" <<<"$out"'
check "says the branch is not in a stack" 'grep -q "not in a gh stack" <<<"$out"'

# ---------------------------------------------------------------- --json
# docs/json.md: one JSON object on stdout for exit 0, 3 and 4; nothing on stdout for exit 1.

step "pull --json: a conflict, abort, then two conflicts in a row, and continue"
LABEL=json-pull; fresh_stack $LABEL; mate_of $LABEL
git switch -q c1; printf 'a\nb mate\nc\n' > g2; printf 'a\nb mate\nc\n' > g3; git commit -qam "c1: mate edits g2 and g3"; git push -q origin c1
cd ../$LABEL; git fetch -q origin
git switch -q c2; printf 'a\nb me\nc\nc2 v1\n' > g2; git commit -qam "c2: me"
git switch -q c3; git rebase -q c2; printf 'a\nb me\nc\nc3\n' > g3; git commit -qam "c3: me"
stack_json3
before=$(git for-each-ref refs/heads)
jrun pull --no-fetch
check "exits 3 on the conflict" '[ $rc = 3 ]'
jcheck "the conflict: c2, in g2; nothing applied or moved" '.pull == {applied: false, backup: null, moved: [], shapeImported: false, conflict: {layer: "c2", files: ["g2"]}}'
jcheck "layers as they were: c1 behind, c2 and c3 kept local" '[.layers[] | .pullChoice] == ["take-remote", "keep-local", "keep-local"]'
jrun pull --abort
check "abort exits 0, no branch moved" '[ $rc = 0 ] && [ "$(git for-each-ref refs/heads)" = "$before" ]'
jcheck "abort: nothing applied; back on c3" '.pull == {applied: false, backup: null, moved: [], shapeImported: false, conflict: null} and .layers[2].current'
q $X pull --no-fetch || true
printf 'a\nb mate+me\nc\nc2 v1\n' > g2; git add g2
STACKX_STACK_JSON=$ROOT/missing.json jrun pull --continue
check "continue exits 3 on the next conflict" '[ $rc = 3 ]'
jcheck "the next conflict: c3, in g3" '.pull.conflict == {layer: "c3", files: ["g3"]} and .pull.moved == [] and (.pull.applied | not)'
jcheck "continue reads the stack the pull started from (gh stack can't, mid-rebase)" '[.layers[].name] == ["c1","c2","c3"]'
printf 'a\nb mate+me\nc\nc3\n' > g3; git add g3
jrun pull --continue
check "continue exits 0" '[ $rc = 0 ]'
jcheck "applied: every branch moved, with a backup" '.pull.applied and .pull.moved == ["c1","c2","c3"] and (.pull.backup | type == "string") and .pull.conflict == null'
jcheck "the layers after the pull: c1 in sync; c2 and c3, edited by the resolutions, to push" '[.layers[] | .state] == ["in-sync", "diverged", "diverged"]
  and [.layers[] | .pullChoice] == ["no-change", "keep-local", "keep-local"] and .verdict == "ahead" and .next == "push"'

step "push --json: blocked: c2's PR diff balloons, c3 doesn't contain c2"
LABEL=json-push; fresh_stack $LABEL
git switch -q c2; seq 1 1500 > big; git add big; git commit -qm "c2: big"
git switch -q c3; echo more >> g3; git commit -qam "c3: more"
PRS=1 stack_json3
cat > ../$LABEL-prs.json <<'JSON'
{"data":{"viewer":{"login":"me"},"repository":{
 "p11":{"additions":1,"deletions":0,"changedFiles":1,"baseRefName":"main","author":{"login":"me"}},
 "p12":{"additions":1,"deletions":0,"changedFiles":1,"baseRefName":"c1","author":{"login":"me"}},
 "p13":{"additions":1,"deletions":0,"changedFiles":1,"baseRefName":"c2","author":{"login":"me"}}}}}
JSON
set +e; out=$(STACKX_PR_JSON=$ROOT/$LABEL-prs.json $X push --no-fetch --yes 2>&1); rc=$?; set -e; echo "$out"
check "blocked: exits 4" '[ $rc = 4 ]'
check "blocked: c2, its diff too large, and the flag that lifts it" '[ "$(card c2 | head -1)" = "Blocked" ] && card c2 | grep -qxF "✗ PR diff would grow from 1 to 1501 lines (2 files); --allow-size c2 if expected"'
check "blocked: c3, not on its parent" '[ "$(card c3 | head -1)" = "Blocked" ] && card c3 | grep -qxF "✗ does not contain its parent c2 (run gh stackx pull or gh stack rebase)"'
check "blocked: nothing to send" '! echo "$out" | grep -q "^Push sends local"'
STACKX_PR_JSON=$ROOT/$LABEL-prs.json jrun push --no-fetch --yes
check "exits 4, nothing pushed" '[ $rc = 4 ] && [ "$(git rev-parse origin/c2)" != "$(git rev-parse c2)" ]'
jcheck "c2: diff too large; --allow-size lifts it" '.push.layers[0] == {name: "c2", kind: "fast-forward", blocked: {reason: "diff-too-large", override: "--allow-size c2"}}'
jcheck "c3: not on its parent; restacking fixes it" '.push.layers[1] == {name: "c3", kind: "fast-forward", blocked: {reason: "not-on-parent", override: null}}'
jcheck "nothing applied" '.push.applied | not'

# ---------------------------------------------------------------- plain mode on a terminal
# D4: with NO_COLOR a terminal gets the plain layout, as a pipe does. script(1) gives each run a
# terminal. What it printed goes to a file, never to this log (the outer run checks the log for
# escape codes), and only checks go to the golden: script echoes its input differently by platform.

# on_tty <cmd...>: run it on a pseudo-terminal, stdin passed on. Sets rc; raw, the file holding
# every byte the terminal got; and out, what the terminal shows (a line rewritten after \r shows
# its last version).
on_tty() {
  raw=$ROOT/tty.raw
  set +e
  if script --version >/dev/null 2>&1; then script -qec "$(printf '%q ' "$@")" /dev/null >"$raw" 2>&1   # util-linux
  else script -q /dev/null "$@" >"$raw" 2>&1; fi                                                        # BSD (macOS)
  rc=$?; set -e
  out=$(perl -pe 's/\^D\x08\x08//g; s/\r\n/\n/g; s/^.*\r//; s/ +$//' "$raw")
}
has_esc() { grep -q $'\x1b' "$raw"; }

step "NO_COLOR on a terminal: every command prints plain, git's push output too"
LABEL=tty; fresh_stack $LABEL; mate_of $LABEL
git switch -q c2; echo mate >> g2; git commit -qam "c2: mate"; git push -q origin c2
cd ../$LABEL; git fetch -q origin
git switch -q c3; echo me >> g3; git commit -qam "c3: me"
export TERM=xterm-256color
on_tty $X status --no-fetch
check "without NO_COLOR, the terminal gets colour" 'has_esc'
export NO_COLOR=1
on_tty $X status --no-fetch
check "status: no escape codes" '! has_esc'
check "status: the plain layout, cards' borders kept" '[ "$(echo "$out" | head -1)" = "Out of sync.  3 layers · main on origin" ] && [ "$(card c2 | head -1)" = "Pull takes the remote" ]'
on_tty $X pull --no-fetch
check "pull: exits 0, no escape codes" '[ $rc = 0 ] && ! has_esc'
check "pull: on a terminal, the replay's line ticks to done in place" 'grep -q $'"'"'\r'"'"' "$raw" && echo "$out" | grep -qxF "✓ c3: replayed 2 local commits onto c2"'
on_tty $X push --no-fetch <<<n
# (The terminal echoes the answer where it stands when script passes it on, usually before the
# prompt, so the checks don't place it.)
check "push: the prompt, answered no; no escape codes" '[ $rc = 0 ] && echo "$out" | grep -qF "Push 1 branches to origin? [y/N] " && echo "$out" | grep -qF "Nothing changed." && ! has_esc'
cd ../$LABEL-mate; git fetch -q origin; git switch -q -C c3 origin/c3; echo mate >> g1; git commit -qam "c3: mate"; git push -q origin c3
cd ../$LABEL
on_tty $X push --no-fetch --yes
check "push: git refuses the stale lease, and its output has no escape codes either" '[ $rc != 0 ] && echo "$out" | grep -q "\[rejected\].*c3 -> c3 (stale info)" && ! has_esc'
stack_json3 c1
on_tty $X prune --yes
check "prune: no escape codes" '[ $rc = 0 ] && echo "$out" | grep -qxF "Deleted c1" && ! has_esc'
on_tty $X restore
check "restore's list: no escape codes" '[ $rc = 0 ] && echo "$out" | grep -qxF "Restore one: gh stackx restore <id>" && ! has_esc'
id=$(git for-each-ref --format='%(refname)' refs/stackx/backup/ | sed -E 's#refs/stackx/backup/([^/]+)/.*#\1#' | sort -u | tail -1)
on_tty $X restore "$id" --yes
check "restore: no escape codes" '[ $rc = 0 ] && echo "$out" | grep -q "^Restored 1 branches from " && ! has_esc'
unset NO_COLOR

# ---------------------------------------------------------------- pull --autostash
# spec 4.2: uncommitted changes are stashed before any replay and restored once the pull is over.

# mate_edit <branch> <file> <content>: the teammate commits <content> to <file> on <branch> and pushes it.
mate_edit() { (cd "$ROOT/$LABEL-mate"; git switch -q "$1"; printf '%s' "$3" > "$2"; git commit -qam "$1: mate edits $2"; git push -q origin "$1"); }
# pull_run <args...>: run pull, printing it; sets out and rc.
pull_run() { set +e; out=$($X pull "$@" 2>&1); rc=$?; set -e; echo "$out"; }
stashes() { git stash list | wc -l | tr -d ' '; }
pull_state() { echo "$(git rev-parse --git-common-dir)/stackx/pull-state"; }

step "pull --autostash: without it, uncommitted changes still refuse; a dry run stashes nothing"
LABEL=autostash; fresh_stack $LABEL; mate_of $LABEL
mate_edit c1 g1 $'a\nb\nc\nmate\n'
cd "$ROOT/$LABEL"; git fetch -q origin
echo dirty >> g2
pull_run --no-fetch
check "refused as before, exit 1, nothing stashed" '[ $rc = 1 ] && echo "$out" | grep -qF "uncommitted changes; commit or stash them first" && [ "$(stashes)" = 0 ]'
pull_run --no-fetch --autostash --dry-run
check "dry run: exit 0, the plan, nothing stashed, edit still there" '[ $rc = 0 ] && echo "$out" | grep -qxF "Dry run: nothing changed." && [ "$(stashes)" = 0 ] && grep -qx dirty g2'

step "pull --autostash: a clean pull, the stash restored"
pull_run --no-fetch --autostash
check "exit 0; stashed, then restored" '[ $rc = 0 ] && echo "$out" | grep -qxF "Stashed your uncommitted changes." && echo "$out" | grep -qxF "Restored your uncommitted changes."'
check "c1 moved, the edit is back, no stash left" '[ "$(git rev-parse c1)" = "$(git rev-parse origin/c1)" ] && grep -qx dirty g2 && [ "$(stashes)" = 0 ]'
check "restored comes before the verdict" '[ "$(echo "$out" | grep -n "^Restored" | cut -d: -f1)" -lt "$(echo "$out" | grep -n "^Next:" | cut -d: -f1)" ]'

# A conflict in c2 (mate's c1 edits g2; mine c2 edits it too), with an uncommitted edit to g1 on top.
conflict_setup() {
  LABEL=$1; fresh_stack $LABEL; mate_of $LABEL
  mate_edit c1 g2 $'a\nb mate\nc\n'
  cd "$ROOT/$LABEL"; git fetch -q origin
  git switch -q c2; printf 'a\nb me\nc\nc2 v1\n' > g2; git commit -qam "c2: me"
  git switch -q c3; git rebase -q c2
  echo dirty >> g1
  stack_json3
}

step "pull --autostash: a conflict pauses it holding the stash; --abort restores it"
conflict_setup autostash-abort
before=$(git for-each-ref refs/heads)
pull_run --no-fetch --autostash
check "exit 3, the changes stashed, tree clean" '[ $rc = 3 ] && echo "$out" | grep -qxF "Stashed your uncommitted changes." && [ "$(stashes)" = 1 ] && ! echo "$out" | grep -q "^Restored"'
check "pull-state remembers the stash" 'grep -qx "autostash=$(git rev-parse refs/stash)" "$(pull_state)"'
pull_run --no-fetch --autostash
check "a second pull is refused while paused" '[ $rc = 1 ] && echo "$out" | grep -qF "a pull is in progress"'
pull_run --abort
check "abort: no branch moved, the edit back, no stash left" '[ $rc = 0 ] && [ "$(git for-each-ref refs/heads)" = "$before" ] && grep -qx dirty g1 && [ "$(stashes)" = 0 ] && [ ! -e "$(pull_state)" ]'
check "abort says it restored" 'echo "$out" | grep -qxF "Restored your uncommitted changes."'

step "pull --autostash: a conflict, resolved and continued, restores the stash at the end"
conflict_setup autostash-continue
jrun pull --no-fetch --autostash
jcheck "report: stashed while paused" '.pull.autostash == "stashed" and .pull.conflict.layer == "c2"'
printf 'a\nb mate+me\nc\nc2 v1\n' > g2; git add g2
pull_run --continue
check "continue: exit 0, restored after the moves" '[ $rc = 0 ] && echo "$out" | grep -qxF "Restored your uncommitted changes." && echo "$out" | grep -q "^Moved 3 branch"'
check "finished: the edit back, no stash, no pull-state" '[ "$(stashes)" = 0 ] && grep -qx dirty g1 && [ ! -e "$(pull_state)" ]'
check "the paused edit to g1 was never lost, tree has only that change" '[ "$(git status --porcelain | grep -v "^??")" = " M g1" ]'

step "pull --autostash: the stash conflicts with the pull, so it is kept"
LABEL=autostash-pop; fresh_stack $LABEL; mate_of $LABEL
mate_edit c3 g3 $'mate\nb\nc\nc3\n'
cd "$ROOT/$LABEL"; git fetch -q origin
printf 'me\nb\nc\nc3\n' > g3
pull_run --no-fetch --autostash
check "exit 0: the pull finished, c3 moved" '[ $rc = 0 ] && [ "$(git rev-parse c3)" = "$(git rev-parse origin/c3)" ]'
check "says the stash is kept and how to recover" 'echo "$out" | grep -qE "^Your uncommitted changes conflict with the pull, and are still in the stash \([0-9a-f]{8}\)\.$" && echo "$out" | grep -qF "git stash apply "'
check "the stash is still there, the conflict is in the tree" '[ "$(stashes)" = 1 ] && grep -q "^<<<<<<<" g3'
check "no \"Restored\" line" '! echo "$out" | grep -q "^Restored"'

# spec 4.3: prune deletes the sync refs of the branches it deletes, and only those.
step "prune deletes the last-sync refs of what it deletes; restore then status and pull cope"
fresh_stack prune12
refs_of() { git for-each-ref --format='%(refname)' "refs/stackx/synced/$1" "refs/stackx/synced-base/$1" | wc -l | tr -d ' '; }
check "setup: every layer has both sync refs" '[ "$(refs_of c1)" = 2 ] && [ "$(refs_of c2)" = 2 ] && [ "$(refs_of c3)" = 2 ]'
stack_json3 c1
pull_run_prune() { set +e; out=$($X prune "$@" 2>&1); rc=$?; set -e; echo "$out"; }
pull_run_prune
check "without --yes and without a terminal: nothing deleted, refs kept" '[ $rc = 0 ] && git rev-parse -q --verify refs/heads/c1 >/dev/null && [ "$(refs_of c1)" = 2 ]'
pull_run_prune --yes
check "prune --yes: c1 and its sync refs gone" '[ $rc = 0 ] && ! git rev-parse -q --verify refs/heads/c1 >/dev/null && [ "$(refs_of c1)" = 0 ]'
check "the layers prune left alone keep both refs" '[ "$(refs_of c2)" = 2 ] && [ "$(refs_of c3)" = 2 ]'
pid=$(git for-each-ref --format='%(refname)' refs/stackx/backup/ | sed -E 's#refs/stackx/backup/([^/]+)/.*#\1#' | sort -u | tail -1)
check "the backup of c1 stays" 'git rev-parse -q --verify "refs/stackx/backup/$pid/c1" >/dev/null'
pull_run_prune --yes
check "a second prune has nothing to do" '[ $rc = 0 ] && echo "$out" | grep -qxF "No merged branches to prune."'
set +e; out=$($X restore "$pid" --yes 2>&1); rc=$?; set -e; echo "$out"
check "restore brings c1 back, still without a last sync" '[ $rc = 0 ] && git rev-parse -q --verify refs/heads/c1 >/dev/null && [ "$(refs_of c1)" = 0 ]'
stack_json3 c1
set +e; out=$($X status --no-fetch 2>&1); rc=$?; set -e; echo "$out"
check "status: c1 is merged and prunable again, no complaint" '[ $rc = 0 ] && echo "$out" | grep -qF "● c1 (merged, prunable)"'
pull_run --no-fetch
check "pull: nothing to move, exit 0" '[ $rc = 0 ] && ! echo "$out" | grep -qi "decide"'
# spec 4.5: a paused gh-stack operation (its journal in the common dir) stops every command that moves refs.
step "a paused gh-stack rebase or modify: pull, push, prune and restore refuse; status reports it"
fresh_stack paused30
echo "c3 local" >> g3; git commit -qam "c3 local"
cd="$(git rev-parse --git-common-dir)"
heads() { git for-each-ref --format='%(refname) %(objectname)' refs/heads; }
before=$(heads)
refuse_all() { # <journal name> <gh stack verb>
  local j=$1 verb=$2 cmd
  for cmd in "pull" "push --yes" "prune --yes" "restore x --yes"; do
    set +e; out=$($X $cmd 2>"$ROOT/.err"); rc=$?; set -e; err=$(cat "$ROOT/.err"); echo "$cmd: rc=$rc $out$err"
    check "$j: $cmd refuses (exit 1), naming gh stack $verb --continue or --abort" '[ $rc = 1 ] && [ -z "$out" ] && echo "$err" | grep -qF "gh stack '$verb' --continue or gh stack '$verb' --abort" && echo "$err" | grep -qF "$cd/'$j'"'
  done
  set +e; json=$($X pull --json 2>"$ROOT/.err"); rc=$?; set -e
  check "$j: pull --json refuses with nothing on stdout" '[ $rc = 1 ] && [ -z "$json" ] && grep -q "is paused" "$ROOT/.err"'
  check "$j: no branch moved" '[ "$(heads)" = "$before" ]'
}
printf '{"phase":"conflict"}\n' > "$cd/gh-stack-rebase-state"
refuse_all gh-stack-rebase-state rebase
set +e; out=$($X status --no-fetch 2>&1); rc=$?; set -e; echo "$out"
check "status still works and notes the pause" '[ $rc = 0 ] && echo "$out" | grep -qF "a gh-stack rebase is paused"'
git worktree add -q "$ROOT/paused30-wt" -b wt-b c1 2>/dev/null
set +e; out=$(cd "$ROOT/paused30-wt" && $X pull 2>&1); rc=$?; set -e; echo "$out"
check "from another worktree the common dir's journal still refuses" '[ $rc = 1 ] && echo "$out" | grep -qF "a gh-stack rebase is paused"'
git worktree remove --force "$ROOT/paused30-wt"; git branch -q -D wt-b
rm "$cd/gh-stack-rebase-state"
printf '{"schema_version":1,"phase":"conflict","conflict_type":"rebase"}\n' > "$cd/gh-stack-modify-state"
refuse_all gh-stack-modify-state modify
printf '{"schema_version":1,"phase":"pending_submit"}\n' > "$cd/gh-stack-modify-state"
set +e; out=$($X push --yes 2>&1); rc=$?; set -e; echo "$out"
check "a modify journal in pending_submit does not block push" '[ $rc = 0 ] && ! echo "$out" | grep -q "is paused"'
set +e; out=$($X status --no-fetch 2>&1); rc=$?; set -e
check "...nor does status mention it" '! echo "$out" | grep -q "is paused"'
rm "$cd/gh-stack-modify-state"

# spec 4.4: a pull started on a detached HEAD ends on the same commit, detached.
at_start() { [ -z "$(git branch --show-current)" ] && [ "$(git rev-parse HEAD)" = "$start" ]; }

step "detached HEAD: a clean pull ends on the same commit, detached"
LABEL=detached; fresh_stack $LABEL; mate_of $LABEL
mate_edit c1 g1 $'a\nb\nc\nmate\n'
cd "$ROOT/$LABEL"; git fetch -q origin
git switch -q --detach c3; start=$(git rev-parse HEAD); stack_json3
pull_run --no-fetch
check "exit 0, all three branches moved" '[ $rc = 0 ] && echo "$out" | grep -q "^Moved 3 branch" && [ "$(git rev-parse c1)" = "$(git rev-parse origin/c1)" ]'
check "HEAD is the starting commit, detached, no warning" 'at_start && ! echo "$out" | grep -q "could not switch back"'
check "no pull-state left" '[ ! -e "$(pull_state)" ]'
set +e; out=$($X status --no-fetch 2>&1); rc=$?; set -e; echo "$out"
check "status from a detached HEAD works and marks no layer (here)" '[ $rc = 0 ] && ! echo "$out" | grep -qF "(here)"'
check "status leaves HEAD alone" 'at_start'

step "detached HEAD: a conflict pauses with the starting commit saved; --continue returns to it"
conflict_setup detached-continue
git checkout -q g1
git switch -q --detach c3; start=$(git rev-parse HEAD)
pull_run --no-fetch
check "exit 3, no branch moved yet" '[ $rc = 3 ]'
check "pull-state remembers the starting commit" 'grep -qx "detached=$start" "$(pull_state)" && grep -qx "orig=" "$(pull_state)"'
printf 'a\nb mate+me\nc\nc2 v1\n' > g2; git add g2
pull_run --continue
check "continue: exit 0, branches moved" '[ $rc = 0 ] && echo "$out" | grep -q "^Moved 3 branch"'
check "HEAD is the starting commit, detached; no pull-state" 'at_start && [ ! -e "$(pull_state)" ]'

step "detached HEAD: a conflict, then --abort returns to the starting commit"
conflict_setup detached-abort
git checkout -q g1
git switch -q --detach c3; start=$(git rev-parse HEAD)
before=$(git for-each-ref refs/heads)
pull_run --no-fetch
check "exit 3" '[ $rc = 3 ]'
pull_run --abort
check "abort: exit 0, no branch moved, HEAD is the starting commit, detached" '[ $rc = 0 ] && [ "$(git for-each-ref refs/heads)" = "$before" ] && at_start && [ ! -e "$(pull_state)" ]'

step "detached HEAD: --autostash, a clean pull and a conflict then --continue"
LABEL=detached-stash; fresh_stack $LABEL; mate_of $LABEL
mate_edit c1 g1 $'a\nb\nc\nmate\n'
cd "$ROOT/$LABEL"; git fetch -q origin
git switch -q --detach c3; start=$(git rev-parse HEAD); stack_json3
echo dirty >> g2
pull_run --no-fetch --autostash
check "clean: stashed, restored, back on the starting commit" '[ $rc = 0 ] && echo "$out" | grep -qxF "Restored your uncommitted changes." && at_start && grep -qx dirty g2 && [ "$(stashes)" = 0 ]'
conflict_setup detached-stash-conflict
git switch -q --detach c3; start=$(git rev-parse HEAD)
pull_run --no-fetch --autostash
check "conflict: exit 3, stash held, state has both" '[ $rc = 3 ] && [ "$(stashes)" = 1 ] && grep -qx "detached=$start" "$(pull_state)" && grep -qx "autostash=$(git rev-parse refs/stash)" "$(pull_state)"'
printf 'a\nb mate+me\nc\nc2 v1\n' > g2; git add g2
pull_run --continue
check "continue: restored, back on the starting commit, edit back" '[ $rc = 0 ] && echo "$out" | grep -qxF "Restored your uncommitted changes." && at_start && grep -qx dirty g1 && [ "$(stashes)" = 0 ]'

step "detached HEAD: pull --json reports no current layer"
LABEL=detached-json; fresh_stack $LABEL; mate_of $LABEL
mate_edit c1 g1 $'a\nb\nc\nmate\n'
cd "$ROOT/$LABEL"; git fetch -q origin
git switch -q --detach c3; start=$(git rev-parse HEAD); stack_json3
jrun pull --no-fetch
jcheck "no layer is current" '[.layers[].current] | all(. == false)'
check "HEAD is the starting commit" 'at_start'

echo
if [ "$FAILS" != 0 ]; then echo "$FAILS CHECK(S) FAILED"; exit 1; fi
echo "ALL SCENARIOS RAN"
