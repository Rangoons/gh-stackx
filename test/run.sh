#!/usr/bin/env bash
# Sandbox scenarios for gh-stackx. No GitHub: stack JSON is generated or taken from real gh-stack
# output in test/fixtures/, and PR lookups are off (or faked from a file through STACKX_PR_JSON).
set -euo pipefail
X="$(cd "$(dirname "$0")/.." && pwd)/gh-stackx"
FIX="$(cd "$(dirname "$0")" && pwd)/fixtures/gh-stack-view"
ROOT=$(mktemp -d "${TMPDIR:-/tmp}/stackx-test.XXXXXX")
cd "$ROOT"
export STACKX_NO_GH=1 GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
q() { "$@" >/dev/null 2>&1; }
step() { printf '\n========== %s\n' "$*"; }
FAILS=0
check() { if eval "$2"; then echo "ok: $1"; else echo "FAIL: $1"; FAILS=$((FAILS + 1)); fi; }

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
$X status --no-fetch || true

step "no sync record for b4 -> pull must ask (expect exit 3)"
git update-ref -d refs/stackx/synced/b4; git update-ref -d refs/stackx/synced-base/b4
set +e; $X pull --no-fetch; echo "exit=$?"; set -e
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
$X pull --no-fetch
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
check "b3 shows 2 edited, +1/+0" 'printf "%s\n" "$out" | grep -E "diverged +2 edited, \+1/\+0 .* b3$" >/dev/null'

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
stack_json3() { # [merged branch]
  local p=main c="" b m
  { printf '{"trunk":"main","branches":['
    for b in c1 c2 c3; do
      m=false; if [ "$b" = "${1:-}" ]; then m=true; fi
      pr=""; if [ -n "${PRS:-}" ]; then pr=',"pr":{"number":1'"${b#c}"'}'; fi
      printf '%s{"name":"%s","head":"%s","base":"%s","isMerged":%s,"isQueued":false%s}' "$c" $b "$(git rev-parse $b)" "$(git rev-parse $p)" $m "$pr"
      c=,; p=$b
    done
    echo ']}'; } > "$STACKX_STACK_JSON"
}

step "teammate amends c2 and force-pushes; I have no local work; pull"
fresh_stack amend
git clone -q ../amend.git ../amend-mate 2>/dev/null; cd ../amend-mate
git switch -q c2; printf 'a\nb\nc\nc2 v2 amended\n' > g2; git commit -q --amend -am "c2 amended"; git push -q -f origin c2
cd ../amend; git fetch -q origin; stack_json3
set +e; $X pull --no-fetch; rc=$?; set -e
check "pull exits 0" '[ $rc = 0 ]'
check "c2 is GitHub's amended copy" '[ "$(git rev-parse c2)" = "$(git rev-parse origin/c2)" ]'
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
check "GitHub c3 matches local" '[ "$(git rev-parse c3)" = "$(git rev-parse origin/c3)" ]'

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
out=$(STACKX_NO_GH= STACKX_PR_JSON=$ROOT/missing.json $X push --no-fetch 2>&1); rc=$?; echo "$out"
check "query failure: push still offered" '[ $rc = 0 ] && echo "$out" | grep -q "Re-run with --yes"'
check "query failure: owner unknown" 'echo "$out" | grep -qx "owner unknown: couldn'"'"'t reach GitHub"'
out=$(STACKX_NO_GH= STACKX_PR_JSON=$ROOT/owner-prs.json $X push --no-fetch --yes 2>&1); rc=$?; echo "$out"
check "push --yes exits 0" '[ $rc = 0 ] && [ "$(git rev-parse c3)" = "$(git rev-parse origin/c3)" ]'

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
push_out; refused "both sides" c2 "changed on both sides"
q $X pull --no-fetch --keep c2; stack_json3
push_out
check "after pull --keep: push exits 0" '[ $rc = 0 ]'
check "after pull --keep: not refused" '! echo "$out" | grep -q "out of sync"'
check "after pull --keep: c2 pushed" '[ "$(git rev-parse c2)" = "$(git ls-remote ../$LABEL.git refs/heads/c2 | cut -f1)" ]'

step "out of sync, remote-only: c3 has no local branch; I commit on c2; push"
LABEL=oos-remote-only; fresh_stack $LABEL
git switch -q c2; git branch -q -D c3; echo mine >> g2; git commit -qam "c2: mine"
push_out; refused remote-only c3 "remote-only"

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
row() { grep -E " $1\$" "$ROOT/real.out"; }

step "real fixture: stack built locally, never pushed (no head, no pr)"
cd "$ROOT"; rm -rf real real.git
git init -q --bare real.git; git clone -q real.git real 2>/dev/null; cd real; git switch -q -c main
echo a > r; git add r; git commit -qm init; git push -q origin main
for b in b1 b2 b3; do git switch -q -c $b; echo $b >> r; git commit -qam $b; done
export STACKX_STACK_JSON=$ROOT/real.json
fixture_json local
set +e; $X status --no-fetch > "$ROOT/real.out" 2>&1; rc=$?; set -e; cat "$ROOT/real.out"
check "status exits 0" '[ $rc = 0 ]'
check "b1 is new, no PR" 'row b1 | grep -qE "^- +- +new +not on GitHub"'
check "b3 is new, no PR" 'row b3 | grep -qE "^- +- +new"'

step "real fixture: submitted, three PRs"
git push -q origin b1 b2 b3; git fetch -q origin
fixture_json submitted
set +e; $X status --no-fetch > "$ROOT/real.out" 2>&1; rc=$?; set -e; cat "$ROOT/real.out"
check "status exits 0" '[ $rc = 0 ]'
check "b1 shows PR #1, in sync" 'row b1 | grep -qE "^#1 +- +in-sync +="'
check "b2 shows PR #2" 'row b2 | grep -qE "^#2 "'
check "b3 shows PR #3" 'row b3 | grep -qE "^#3 "'

step "real fixture: b1 merged on GitHub (isMerged true before any sync)"
fixture_json after-merge
set +e; $X status --no-fetch > "$ROOT/real.out" 2>&1; rc=$?; set -e; cat "$ROOT/real.out"
check "status exits 0" '[ $rc = 0 ]'
check "b1 is merged and prunable" 'row b1 | grep -qE "^#1 +- +merged +prunable"'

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
