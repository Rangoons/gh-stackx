package stackx

import (
	"os"
	"strings"

	"github.com/Rangoons/gh-stackx/internal/theme"
)

const unreachable = "owner unknown: couldn't reach GitHub"

// ownerKind is how a push touches a PR's owner.
type ownerKind int

const (
	ownerYours    ownerKind = iota // your PR, or a new branch: nothing to say
	ownerUnknown                   // the PR's author or your login is unknown
	ownerAdds                      // fast-forward onto someone else's PR
	ownerRewrites                  // rewrite of someone else's PR
)

// prOwner says whose PR a push touches when it isn't yours.
type prOwner struct {
	kind    ownerKind
	login   string
	commits int
}

// ownerOf decides whose PR a push of kind touches: commits is how many a
// fast-forward adds. Logins compare without case, as GitHub's do.
func ownerOf(viewer, owner, kind string, commits int) prOwner {
	switch {
	case kind == "new":
		return prOwner{}
	case viewer == "" || owner == "":
		return prOwner{kind: ownerUnknown}
	case strings.EqualFold(viewer, owner):
		return prOwner{}
	case kind == "fast-fwd":
		return prOwner{kind: ownerAdds, login: owner, commits: commits}
	}
	return prOwner{kind: ownerRewrites, login: owner}
}

// note is the plan's note for the push row, or "".
func (o prOwner) note() string {
	switch o.kind {
	case ownerUnknown:
		return "owner unknown"
	case ownerAdds:
		s := "s"
		if o.commits == 1 {
			s = ""
		}
		return sprintf("adds %d commit%s to @%s's PR", o.commits, s, o.login)
	case ownerRewrites:
		return sprintf("rewrites @%s's PR", o.login)
	}
	return ""
}

// line is the line printed above the confirmation for PR #pr on branch, or "".
func (o prOwner) line(pr, branch string) string {
	switch o.kind {
	case ownerUnknown:
		return sprintf("owner unknown: PR #%s (%s).", pr, branch)
	case ownerAdds, ownerRewrites:
		return sprintf("Not your PR: %s #%s (%s).", o.note(), pr, branch)
	}
	return ""
}

const pushRow = "%-8s %-10s %-18s %-18s %-8s %s\n"

// Push pushes only the layers that changed, each with an explicit lease, all or nothing.
func (a *App) Push() error {
	if a.rebaseInProgress() {
		return die("a git rebase is in progress")
	}
	if _, err := os.Stat(a.statePath); err == nil {
		return die("a pull is in progress: gh stackx pull --continue or --abort")
	}
	if err := a.resolveRemote(); err != nil {
		return err
	}
	if err := a.loadStack(); err != nil {
		return err
	}
	if err := a.fetch(); err != nil {
		return err
	}
	a.loadShape()
	if a.shape.cmp == shapeDiffers {
		a.printShapesDiffer()
		return dieCode(4, shapesDifferMsg)
	}
	if err := a.classifyAll(); err != nil {
		return err
	}
	if err := a.decideAll(); err != nil {
		return err
	}
	if oos := a.outOfSync(); len(oos) > 0 {
		for _, o := range oos {
			a.printf("out of sync: %s\n", o)
		}
		return dieCode(4, outOfSyncMsg)
	}
	a.loadPRs()

	var leases, refspecs, owners []string
	blocked, unknown := false, false
	for i, ly := range a.layers {
		n := ly.Name
		if ly.State == theme.Merged || ly.L == "" || ly.L == ly.R {
			continue
		}
		if len(refspecs) == 0 {
			a.printf(pushRow, "PR", "push", "PR diff now", "after push", "check", "branch")
		}
		if ly.Queued {
			return die("%s is in a merge queue; not pushing it", n)
		}
		p := ly.Par
		var notes []string
		kind := "rewrite"
		if ly.R == "" {
			kind = "new"
		} else if a.Git.Anc(ly.R, ly.L) {
			kind = "fast-fwd"
		}
		if p >= 0 && !a.Git.Anc(a.pushedParent(i), ly.L) {
			notes = append(notes, "does not contain its parent "+a.layers[p].Name+" (run gh stackx pull or gh stack rebase)")
			blocked = true
		}
		if kind == "rewrite" {
			loss := ly.State == theme.Behind || ly.Mod != 0 || ly.RO != 0
			if loss {
				bs, bb := a.ref("refs/stackx/synced/"+n), a.ref("refs/stackx/synced-base/"+n)
				if bs != "" && bs == ly.R {
					loss = false
				} else if bs != "" && bb != "" && a.Git.ContentSame(bb, bs, ly.RB, ly.R) {
					loss = false
				}
			}
			if loss && !contains(a.Opt.Allow, n) {
				notes = append(notes, sprintf("the remote has changes you don't (%d commits, %d edited); --allow %s to overwrite", ly.RO, ly.Mod, n))
				blocked = true
			}
		}
		after := a.Git.PRStat(a.pushedParent(i), ly.L)
		newLines := after.Add + after.Del
		if ly.PR.Known {
			cur := ly.PR.Add + ly.PR.Del
			if (newLines > cur*2+1000 || after.Files > ly.PR.Files*2+50) && !contains(a.Opt.AllowSize, n) {
				notes = append(notes, sprintf("PR diff would grow from %d to %d lines (%d files); --allow-size %s if expected", cur, newLines, after.Files, n))
				blocked = true
			}
			expect := a.trunk
			if p >= 0 {
				expect = a.layers[p].Name
			}
			if ly.PRBase != "" && ly.PRBase != expect {
				notes = append(notes, sprintf("PR base is %s, stack parent is %s", ly.PRBase, expect))
			}
		} else if newLines > 20000 && !contains(a.Opt.AllowSize, n) {
			notes = append(notes, sprintf("%d changed lines; --allow-size %s if expected", newLines, n))
			blocked = true
		}
		pr, check := "", "ok"
		if ly.PRNum != "" {
			pr = "#" + ly.PRNum
		}
		if len(notes) > 0 {
			check = "BLOCK"
		}
		if ly.PRNum != "" && kind != "new" {
			if a.prsFailed {
				notes = append(notes, unreachable)
				unknown = true
			} else if a.prsLoaded {
				author := "" // stays unknown when the PR is missing from the answer
				if ly.PR.Known && ly.PRAuth != "?" {
					author = ly.PRAuth
				}
				o := ownerOf(a.viewer, author, kind, a.Git.Count(ly.R+".."+ly.L))
				if o.kind != ownerYours {
					notes = append(notes, o.note())
					owners = append(owners, o.line(ly.PRNum, n))
				}
			}
		}
		a.printf(pushRow, pr, kind, ly.PR, after, check, n)
		if len(notes) > 0 {
			a.printf("         -> %s\n", strings.Join(notes, "; "))
		}
		leases = append(leases, "--force-with-lease=refs/heads/"+n+":"+ly.R)
		refspecs = append(refspecs, "refs/heads/"+n+":refs/heads/"+n)
	}
	if len(refspecs) == 0 {
		a.println("Nothing to push: every layer matches the remote.")
		return nil
	}
	if blocked {
		return dieCode(4, "push blocked; nothing was pushed")
	}
	if unknown {
		a.println(unreachable)
	}
	for _, o := range owners {
		a.println(o)
	}
	count := len(refspecs)
	if err := a.confirm(sprintf("Push %d branches to %s?", count, a.remote), sprintf("push these %d branches", count)); err != nil {
		return err
	}
	args := append(append([]string{"push", "--atomic", a.remote}, leases...), refspecs...)
	if code := a.Git.Passthrough(args...); code != 0 {
		return &ExitError{Code: code}
	}
	for i, ly := range a.layers {
		if ly.State == theme.Merged || ly.L == "" {
			continue
		}
		a.recordSynced(ly.Name, ly.L, a.pushedParent(i))
	}
	a.printf("Pushed %d branches.\n", count)
	return nil
}
