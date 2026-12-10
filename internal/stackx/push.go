package stackx

import (
	"os"
	"strings"
)

const unreachable = "owner unknown: couldn't reach the remote"

// ownerNote says whose PR a push touches when it isn't the viewer's: kind is
// the push kind, commits how many a fast-forward adds. Logins compare without
// case, as GitHub's do. Empty when the PR is the viewer's or the push is new.
func ownerNote(viewer, owner, kind string, commits int) string {
	switch {
	case kind == "new":
		return ""
	case viewer == "" || owner == "":
		return "owner unknown"
	case strings.EqualFold(viewer, owner):
		return ""
	case kind == "fast-fwd":
		s := "s"
		if commits == 1 {
			s = ""
		}
		return sprintf("adds %d commit%s to @%s's PR", commits, s, owner)
	}
	return sprintf("rewrites @%s's PR", owner)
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
		if ly.Cls == "merged" || ly.L == "" || ly.L == ly.R {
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
			loss := ly.Cls == "behind" || ly.Mod != 0 || ly.RO != 0
			if loss {
				bs, bb := a.ref("refs/stackx/synced/"+n), a.ref("refs/stackx/synced-base/"+n)
				if bs != "" && bs == ly.R {
					loss = false
				} else if bs != "" && bb != "" && a.Git.ContentSame(bb, bs, ly.RB, ly.R) {
					loss = false
				}
			}
			if loss && !contains(a.Opt.Allow, n) {
				notes = append(notes, sprintf("GitHub has changes you don't (%d commits, %d edited); --allow %s to overwrite", ly.RO, ly.Mod, n))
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
			} else if ly.PR.Known {
				author := ly.PRAuth
				if author == "?" {
					author = ""
				}
				if on := ownerNote(a.viewer, author, kind, a.Git.Count(ly.R+".."+ly.L)); on != "" {
					notes = append(notes, on)
					owners = append(owners, sprintf("%s #%s (%s)", on, ly.PRNum, n))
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
		a.println("Nothing to push: every layer matches GitHub.")
		return nil
	}
	if blocked {
		return dieCode(4, "push blocked; nothing was pushed")
	}
	if unknown {
		a.println(unreachable)
	}
	for _, o := range owners {
		if rest, ok := strings.CutPrefix(o, "owner unknown "); ok {
			a.printf("owner unknown: PR %s.\n", rest)
		} else {
			a.printf("Not your PR: %s.\n", o)
		}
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
		if ly.Cls == "merged" || ly.L == "" {
			continue
		}
		a.recordSynced(ly.Name, ly.L, a.pushedParent(i))
	}
	a.printf("Pushed %d branches.\n", count)
	return nil
}
