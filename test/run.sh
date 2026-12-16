#!/usr/bin/env bash
# Sandbox scenarios for gh-stackx. No GitHub: stack JSON is generated or taken from real gh-stack
# output in test/fixtures/, and PR lookups are off (or faked from a file through STACKX_PR_JSON).
#
# Golden output (#25): the script runs itself again with its output piped (so stackx prints its
# plain output), then normalises that output and splits it, one file per step, into
# test/golden/NN-<step>.txt. Any difference from the committed goldens fails the run.
# UPDATE_GOLDEN=1 rewrites them instead; review the diff like any other change.
set -euo pipefail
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
  # Normalise what differs between runs and machines: the sandbox path (also as the shell's
  # physical path, /private/var on macOS), backup ids (time and pid), SHAs (a test clock dates the
  # commits, so these are stable already; normalising keeps golden diffs to output changes), and
  # git's "hint:" advice and the "# " newer git puts in "Could not apply", which change between
  # git versions.
  real=$(cd "$OUT" && pwd -P)
  OUT="$OUT" REAL="$real" perl -pe '
    s/\Q$ENV{REAL}\E/<tmp>/g; s/\Q$ENV{OUT}\E/<tmp>/g;
    s/\b\d{8}-\d{6}-\d+\b/<backup-id>/g;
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
q() { "$@" >/dev/null 2>&1; }
step() { printf '\n========== %s\n' "$*"; }
FAILS=0
check() { if eval "$2"; then echo "ok: $1"; else echo "FAIL: $1"; FAILS=$((FAILS + 1)); fi; }
# card <branch>: from status's output in $out, the heading of the group holding <branch>'s card,
# then the card's lines without their border.
card() {
  echo "$out" | awk -v b="$1" '
    /^(You decide|Pull takes the remote|Push sends local) \(/ { g = $0; sub(/ \(.*/, "", g) }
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

step "no last sync for b4 -> pull must ask (expect exit 3)"
git update-ref -d refs/stackx/synced/b4; git update-ref -d refs/stackx/synced-base/b4
out=$($X status --no-fetch 2>&1 || true); echo "$out"
check "status: b4 to decide, with the flags" '[ "$(card b4 | head -1)" = "You decide" ] && card b4 | grep -qxF "keep local: --keep b4   take remote: --take b4"'
check "status: b4 has no last sync" 'card b4 | grep -qxF "  no last sync"'
check "status: b4's range-diff" 'card b4 | grep -qE "^compare: git range-diff [0-9a-f]+\.\.[0-9a-f]+ [0-9a-f]+\.\.[0-9a-f]+$"'
check "status: next is the decision" 'echo "$out" | grep -qxF "Next: gh stackx pull --keep b4 or --take b4"'
set +e; out=$($X pull --no-fetch 2>&1); rc=$?; set -e; echo "$out"; echo "exit=$rc"
check "pull: b4 is decide" 'echo "$out" | grep -qE "^- +- +diverged +1 edited, \+0/\+0 +decide .* b4$"'
check "pull: b4 has no last sync" 'echo "$out" | grep -qE "^b4: no last sync\. Compare: git range-diff "'
git branch --show-current; git log --oneline -1 b3

step "pull --keep b4"
$X pull --no-fetch --keep b4
echo "--- b3 layer:"; git log --oneline origin/b2..b3
echo "--- b4 content f4:"; cat <(git show b4:f4)
echo "--- chain check"; for p in "origin/main b2" "b2 b3" "b3 b4" "b4 b5"; do set -- $p; git merge-base --is-ancestor $1 $2 && echo "$2 contains $1"; done

step "push dry (non-tty, no --yes)"
stack_json b1
$X push --no-fetch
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

step "pull (should take teammate's b5 and replay it onto my b4)"
out=$($X pull --no-fetch 2>&1); echo "$out"
check "b5 behind, rebased: pull takes the remote" 'echo "$out" | grep -qE "^- +- +behind +\+1 remote, rebased +take remote .* b5$"'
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
set +e; $X pull --no-fetch; echo "exit=$?"; set -e
step "abort"
$X pull --abort; git branch --show-current; git status -sb | head -1
step "pull again, resolve, continue"
set +e; $X pull --no-fetch; echo "exit=$?"; set -e
printf 'line1\nline2 TEAMMATE+ME\nline3\nb3 change\nb3 more\n' > f3; git add f3
$X pull --continue
git show b3:f3
# b3's three GitHub commits were replayed onto the teammate's b2: the f4 one is
# unchanged, the two small f3 ones changed context, and one commit is new (#10).
out=$($X status --no-fetch 2>&1 || true)
check "b3 shows 2 edited, +1 local" 'card b3 | grep -qxF "⇅ diverged: 2 edited, +1 local, +0 remote"'

step "prune merged b1 (non-tty without --yes, then --yes), then restore"
stack_json b1
$X prune
$X prune --yes
git branch --list b1
$X restore
id=$(git for-each-ref --format='%(refname)' refs/stackx/backup/ | sed -E 's#refs/stackx/backup/([^/]+)/.*#\1#' | sort -u | tail -1)
$X restore "$id" --yes
git branch --list b1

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
set +e; $X pull --no-fetch; rc=$?; set -e
check "pull exits 0" '[ $rc = 0 ]'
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
set +e; $X pull --no-fetch; rc=$?; set -e
check "pull exits 0" '[ $rc = 0 ]'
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
check "plan: fast-forward names owner" 'echo "$out" | grep -q -- "-> adds 2 commits to @alice'"'"'s PR"'
check "plan: rewrite names owner" 'echo "$out" | grep -q -- "-> rewrites @alice'"'"'s PR"'
check "line above confirmation (c2)" 'echo "$out" | grep -qx "Not your PR: adds 2 commits to @alice'"'"'s PR #12 (c2)."'
check "line above confirmation (c3)" 'echo "$out" | grep -qx "Not your PR: rewrites @alice'"'"'s PR #13 (c3)."'
check "not blocked" '! echo "$out" | grep -q BLOCK'
sed 's/"alice"}}}}}/"me"}}}}}/' ../owner-prs.json > ../owner-prs-mine.json
out=$(STACKX_NO_GH= STACKX_PR_JSON=$ROOT/owner-prs-mine.json $X push --no-fetch 2>&1); echo "$out"
check "own PR (login in other case) not named" '! echo "$out" | grep -q "#13 (c3)" && echo "$out" | grep -q "#12 (c2)"'
grep -v '"p13"' ../owner-prs.json | sed 's/"alice"}},$/"alice"}}}}}/' > ../owner-prs-no13.json
out=$(STACKX_NO_GH= STACKX_PR_JSON=$ROOT/owner-prs-no13.json $X push --no-fetch 2>&1); echo "$out"
check "PR missing from the answer: owner unknown" 'echo "$out" | grep -qxF "owner unknown: PR #13 (c3)."'
out=$(STACKX_NO_GH= STACKX_PR_JSON=$ROOT/missing.json $X push --no-fetch 2>&1); rc=$?; echo "$out"
check "query failure: push still offered" '[ $rc = 0 ] && echo "$out" | grep -q "Re-run with --yes"'
check "query failure: owner unknown" 'echo "$out" | grep -qx "owner unknown: couldn'"'"'t reach GitHub"'
out=$(STACKX_NO_GH= STACKX_PR_JSON=$ROOT/owner-prs.json $X push --no-fetch --yes 2>&1); rc=$?; echo "$out"
check "push --yes exits 0" '[ $rc = 0 ] && [ "$(git rev-parse c3)" = "$(git rev-parse origin/c3)" ]'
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
shape_run push --no-fetch --yes
check "push exits 4" '[ $rc = 4 ]'
check "push names c4 remote-only" 'echo "$out" | grep -qxF "out of sync: c4 (remote-only)"'
check "push: gh stack not called" '[ ! -s "$GH_LOG" ]'
shape_run pull --no-fetch --dry-run
check "dry run exits 0" '[ $rc = 0 ] && [ ! -s "$GH_LOG" ]'
check "dry run: no local c4" '! git rev-parse -q --verify refs/heads/c4 >/dev/null'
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
check "c4 no longer remote-only after the pull" '! echo "$out" | sed -n "/^Moved/,\$p" | grep -qE "remote-only .* c4$"'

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
check "asks about c3" 'echo "$out" | grep -q "^c3: both changed since last sync"'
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
shape_run pull --continue
check "continue exits 0" '[ $rc = 0 ]'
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
check "replays c4's one commit from c3's old tip" 'echo "$out" | grep -qE "^Replaying c4 \(remote copy, 1 commits\) onto "'
check "c4 is its one commit on c3" '[ "$(git rev-list --count c3..c4)" = 1 ] && git merge-base --is-ancestor c3 c4'
check "c4 has no old c1 commit" '! git log --format=%s main..c4 | grep -qx c1'

step "not on parent, and c3's old tip is nowhere: pull refuses before changing anything"
off_parent_stack offpar-gone
git reflog expire --expire=now --all
git for-each-ref --format='delete %(refname)' refs/stackx/backup refs/stackx/synced refs/stackx/synced-base | git update-ref --stdin
before=$(git for-each-ref refs/heads)
shape_run status --no-fetch
check "status flags c4 as not on parent, naming its owner" 'echo "$out" | grep -qxF "$NOT_ON_PARENT"'
shape_run pull --no-fetch
check "pull exits 1" '[ $rc = 1 ]'
check "pull names c4 not on parent" 'echo "$out" | grep -qxF "$NOT_ON_PARENT"'
check "pull says it won't replay from trunk" 'echo "$out" | grep -qxF "$OFF_REFUSAL"'
check "nothing replayed, moved or imported" '[ "$(git for-each-ref refs/heads)" = "$before" ] && [ ! -s "$GH_LOG" ] && ! echo "$out" | grep -q "^Replaying"'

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
check "nothing replayed or moved" '[ "$(git for-each-ref refs/heads)" = "$before" ] && ! echo "$out" | grep -q "^Replaying"'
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
# Every layer is in sync, so status shows no card, and no PR number: pull's table does.
out=$($X pull --no-fetch --dry-run 2>&1); echo "$out"
row() { echo "$out" | grep -E " $1\$"; }
check "b1 shows PR #1, in sync" 'row b1 | grep -qE "^#1 +- +in sync += +no change "'
check "b2 shows PR #2" 'row b2 | grep -qE "^#2 "'
check "b3 shows PR #3" 'row b3 | grep -qE "^#3 "'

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

echo
if [ "$FAILS" != 0 ]; then echo "$FAILS CHECK(S) FAILED"; exit 1; fi
echo "ALL SCENARIOS RAN"
