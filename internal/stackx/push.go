package stackx

import (
	"io"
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

// pushKind is how pushing ly's local copy changes the remote's branch: "new",
// "fast-fwd" or "rewrite".
func (a *App) pushKind(ly *Layer) string {
	switch {
	case ly.R == "":
		return "new"
	case a.Git.Anc(ly.R, ly.L):
		return "fast-fwd"
	}
	return "rewrite"
}

// kindWord is a push kind as the report spells it.
func kindWord(kind string) *string {
	w := map[string]string{"new": "new", "fast-fwd": "fast-forward", "rewrite": "force"}[kind]
	return &w
}

// sendable reports whether push would send ly: its local copy differs from the remote's.
func sendable(ly *Layer) bool { return ly.State != theme.Merged && ly.L != "" && ly.L != ly.R }

// outOfSyncEntries is push's plan for the report while out of sync: every
// layer pull would move, blocked, and every other layer push would send.
// Push stops before its other checks, so those carry no block.
func (a *App) outOfSyncEntries() []pushEntry {
	out := []pushEntry{}
	for _, ly := range a.layers {
		reason := outOfSyncReason(ly)
		if reason == "" && !sendable(ly) {
			continue
		}
		e := pushEntry{Name: ly.Name}
		if ly.L != "" { // a layer only the remote has sends nothing: kind null
			e.Kind = kindWord(a.pushKind(ly))
		}
		if reason != "" {
			e.Blocked = &pushBlock{Reason: "out-of-sync"}
		}
		out = append(out, e)
	}
	return out
}

// pushCard is what push's plan shows for a layer it would send: how the push
// changes the remote's branch, the PR's diff after it, and why push refuses
// the layer, if it does.
type pushCard struct {
	kind   string   // pushKind
	after  Stat     // the PR's diff once pushed
	blocks []string // why push refuses the layer
	notes  []string // other things to know
	owner  string   // whose PR it is when not yours (prOwner.note), or why that's unknown
}

// kindWords is how a push changes the remote's branch, on a card.
var kindWords = map[string]string{"new": "new branch", "fast-fwd": "fast-forward", "rewrite": "force"}

// printPushPlan is push's plan (spec 2.5), in status's style: the verdict
// line, then a card for each layer push would send, the blocked ones first;
// the layers it leaves alone on one line.
func (a *App) printPushPlan(plan map[int]*pushCard) {
	th := a.styles()
	a.println(a.verdictLine())
	a.printCards([]cardGroup{groupBlocked, groupPush},
		func(i int) cardGroup {
			switch pc := plan[i]; {
			case pc == nil:
				return groupNothing
			case len(pc.blocks) > 0:
				return groupBlocked
			}
			return groupPush
		},
		func(i int) string {
			ly, pc := a.layers[i], plan[i]
			lines := a.cardHead(ly)
			kind := "push: " + kindWords[pc.kind]
			if pc.owner != "" {
				kind += " · " + pc.owner
			}
			lines = append(lines, kind)
			if d := a.diffLine(ly, &pc.after); d != "" {
				lines = append(lines, d)
			}
			lines = append(lines, pc.notes...)
			for _, b := range pc.blocks {
				lines = append(lines, th.Mark(theme.Failed)+" "+b)
			}
			return strings.Join(lines, "\n")
		})
	a.println()
}

// Push pushes only the layers that changed, each with an explicit lease, all or nothing.
func (a *App) Push() error { return a.reported("push", a.push) }

func (a *App) push() error {
	if err := a.refusePaused(); err != nil {
		return err
	}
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
	a.pushOut = &pushReport{Layers: []pushEntry{}}
	a.loadShape()
	if a.shape.cmp == shapeDiffers {
		a.printShapesDiffer()
		return dieCode(4, shapesDifferMsg)
	}
	if err := a.survey(); err != nil {
		return err
	}
	if oos := a.outOfSync(); len(oos) > 0 {
		for _, o := range oos {
			a.printf("out of sync: %s\n", o)
		}
		a.pushOut.Layers = a.outOfSyncEntries()
		return dieCode(4, outOfSyncMsg)
	}

	var leases, refspecs, owners []string
	blocked, unknown := false, false
	plan := map[int]*pushCard{}
	for i, ly := range a.layers {
		n := ly.Name
		if !sendable(ly) {
			continue
		}
		if ly.Queued {
			return die("%s is in a merge queue; not pushing it", n)
		}
		p := ly.Par
		pc := &pushCard{kind: a.pushKind(ly)}
		var block *pushBlock // the first reason the report gives
		blockFor := func(note, reason, override string) {
			pc.blocks = append(pc.blocks, note)
			if block == nil {
				block = &pushBlock{Reason: reason, Override: orNull(override)}
			}
			blocked = true
		}
		if p >= 0 && !a.Git.Anc(a.pushedParent(i), ly.L) {
			blockFor("does not contain its parent "+a.layers[p].Name+" (run gh stackx pull or gh stack rebase)", "not-on-parent", "")
		}
		if pc.kind == "rewrite" {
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
				blockFor(sprintf("the remote has changes you don't (%d commits, %d edited); --allow %s to overwrite", ly.RO, ly.Mod, n),
					"drops-remote-commits", "--allow "+n)
			}
		}
		pc.after = a.Git.PRStat(a.pushedParent(i), ly.L)
		newLines := pc.after.Add + pc.after.Del
		if ly.PR.Known {
			cur := ly.PR.Add + ly.PR.Del
			if (newLines > cur*2+1000 || pc.after.Files > ly.PR.Files*2+50) && !contains(a.Opt.AllowSize, n) {
				blockFor(sprintf("PR diff would grow from %d to %d lines (%d files); --allow-size %s if expected", cur, newLines, pc.after.Files, n),
					"diff-too-large", "--allow-size "+n)
			}
			expect := a.trunk
			if p >= 0 {
				expect = a.layers[p].Name
			}
			if ly.PRBase != "" && ly.PRBase != expect {
				pc.notes = append(pc.notes, sprintf("PR base is %s, stack parent is %s", ly.PRBase, expect))
			}
		} else if newLines > 20000 && !contains(a.Opt.AllowSize, n) {
			blockFor(sprintf("%d changed lines; --allow-size %s if expected", newLines, n), "diff-too-large", "--allow-size "+n)
		}
		if ly.PRNum != "" && pc.kind != "new" {
			if a.prsFailed {
				pc.owner = unreachable
				unknown = true
			} else if a.prsLoaded {
				author := "" // stays unknown when the PR is missing from the answer
				if ly.PR.Known && ly.PRAuth != "?" {
					author = ly.PRAuth
				}
				o := ownerOf(a.viewer, author, pc.kind, a.Git.Count(ly.R+".."+ly.L))
				if o.kind != ownerYours {
					pc.owner = o.note()
					owners = append(owners, o.line(ly.PRNum, n))
				}
			}
		}
		a.pushOut.Layers = append(a.pushOut.Layers, pushEntry{Name: n, Kind: kindWord(pc.kind), Blocked: block})
		plan[i] = pc
		leases = append(leases, "--force-with-lease=refs/heads/"+n+":"+ly.R)
		refspecs = append(refspecs, "refs/heads/"+n+":refs/heads/"+n)
	}
	if len(refspecs) == 0 {
		a.pushOut.Applied = a.Opt.Yes
		a.println("Nothing to push: every layer matches the remote.")
		return nil
	}
	a.printPushPlan(plan)
	if blocked {
		return dieCode(4, "push blocked; nothing was pushed")
	}
	if unknown {
		a.warnings = append(a.warnings, unreachable) // the report's warning; here, a line of the plan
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
	var gitOut io.Writer = os.Stdout
	if a.Opt.JSON {
		gitOut = a.Err // stdout is the report's
	}
	if code := a.Git.Passthrough(gitOut, args...); code != 0 {
		return &ExitError{Code: code}
	}
	a.pushOut.Applied, a.surveyed = true, false // the report surveys the stack as pushed
	for i, ly := range a.layers {
		if ly.State == theme.Merged || ly.L == "" {
			continue
		}
		a.recordSynced(ly.Name, ly.L, a.pushedParent(i))
	}
	a.printf("Pushed %d branches.\n", count)
	return nil
}
