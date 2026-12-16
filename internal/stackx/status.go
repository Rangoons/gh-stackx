package stackx

import (
	"fmt"
	"strings"

	"github.com/Rangoons/gh-stackx/internal/theme"
)

// vsRemote is how a layer differs from the remote, for status's "vs remote" column.
func vsRemote(ly *Layer) string {
	rebased := ""
	if ly.Rebased {
		rebased = ", rebased"
	}
	switch ly.State {
	case theme.InSync:
		return "="
	case theme.Ahead:
		return fmt.Sprintf("+%d local%s", ly.LO, rebased)
	case theme.Behind:
		return fmt.Sprintf("+%d remote%s", ly.RO, rebased)
	case theme.Restacked:
		return "same, rebased"
	case theme.Diverged:
		return fmt.Sprintf("%d edited, +%d/+%d", ly.Mod, ly.LO, ly.RO)
	case theme.New:
		return "not on the remote"
	case theme.RemoteOnly:
		return "not local"
	case theme.Merged:
		if ly.L != "" {
			return "prunable"
		}
	}
	return "-"
}

// notOnParent is status's and pull's line for a layer whose remote copy is not
// on its parent (ly.NotOnParent; GLOSSARY), naming who should restack it.
func (a *App) notOnParent(ly *Layer) string {
	author := ly.PRAuth
	if author == "?" {
		author = ""
	}
	who := "ask its owner to restack it"
	switch {
	case ownerOf(a.viewer, author, "", 0).kind == ownerYours:
		who = "restack it: gh stack rebase"
	case author != "":
		who = "ask @" + author + " to restack it"
	}
	return sprintf("not on parent: %s doesn't contain %s on the remote; %s", ly.Name, a.layers[ly.Par].Name, who)
}

// pullWord is the pull choice (GLOSSARY.md) decideAll made for a layer. Any
// other layer pull moves takes the remote's copy, by the rule push refuses on: a
// layer restacked on the remote has the same changes, but its branch moves.
func pullWord(ly *Layer) string {
	switch {
	case ly.Src == "ask":
		return "decide"
	case ly.Src == "local":
		return "keep local"
	case outOfSyncReason(ly) != "":
		return "take remote"
	}
	return "no change"
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

const tableRow = "%-8s %-16s %-15s %-20s %-12s %-18s %-18s %s\n"

func (a *App) printTable() {
	a.printf(tableRow, "PR", "author", "state", "vs remote", "pull", "PR diff now", "if pushed", "branch")
	for i, ly := range a.layers {
		pr := "-"
		if ly.PRNum != "" {
			pr = "#" + ly.PRNum
		}
		ifp := "-"
		if ly.State != theme.Merged && ly.L != "" && ly.L != ly.R {
			ifp = a.Git.PRStat(a.pushedParent(i), ly.L).String()
		}
		a.printf(tableRow, pr, dash(ly.PRAuth), a.styles().Word(ly.State), vsRemote(ly), pullWord(ly), ly.PR, ifp, ly.Name)
	}
}

// Status compares every layer with the remote and says what pull and push would do.
func (a *App) Status() error {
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
	if err := a.classifyAll(); err != nil {
		return err
	}
	if err := a.decideAll(); err != nil {
		return err
	}
	a.loadPRs()
	a.printf("trunk %s, remote %s\n", a.trunk, a.remote)
	a.printTable()
	a.println()

	pullNeeded, pushNeeded, prunable := false, false, false
	for _, ly := range a.layers {
		if outOfSyncReason(ly) != "" {
			pullNeeded = true
		}
		if ly.Src == "local" && ly.L != ly.R {
			pushNeeded = true
		}
		if ly.State == theme.Merged && ly.L != "" {
			prunable = true
		}
	}
	if a.lt != "" {
		if n := a.Git.Count(a.lt + ".." + a.rt); n != 0 {
			a.printf("Local %s is behind %s/%s by %d commit(s): git fetch %s %s:%s\n",
				a.trunk, a.remote, a.trunk, n, a.remote, a.trunk, a.trunk)
		}
	}
	for _, ly := range a.layers {
		if ly.State == theme.Merged {
			continue
		}
		bt := ly.R
		if bt == "" {
			bt = ly.L
		}
		if bt != "" && !a.Git.Anc(a.rt, bt) {
			a.printf("%s/%s has %d commit(s) the stack does not. pull never rebases onto %s; use gh stack rebase when you want them.\n",
				a.remote, a.trunk, a.Git.Count(bt+".."+a.rt), a.trunk)
		}
		break
	}
	for _, ly := range a.layers {
		if ly.NotOnParent { // the same rule pull refuses on
			a.println(a.notOnParent(ly))
		}
	}
	if a.needAsk {
		a.println("Decide: these layers changed on both sides. Compare with")
		a.printf("  git range-diff <remote-base>..%s/<branch> <local-base>..<branch>\n", a.remote)
		a.println("then run pull with --keep <branch> (local wins) or --take <branch> (remote wins):")
		for _, ly := range a.layers {
			if ly.Src == "ask" {
				a.printf("  %s: %s; range-diff %s..%s %s..%s\n", ly.Name, ly.Why,
					short(ly.RB), short(ly.R), short(ly.LB), short(ly.L))
			}
		}
	}
	switch a.shape.cmp {
	case shapeExtends:
		a.printf("The remote's stack has layers yours lacks: %s.\n", strings.Join(a.extraNames(), ", "))
	case shapeDiffers:
		a.printShapesDiffer()
	}
	switch {
	case a.shape.cmp == shapeDiffers:
		a.println("Next: gh stack sync (gh stackx pull and push refuse while the shapes differ)")
	case pullNeeded:
		a.println("Next: gh stackx pull")
	case pushNeeded:
		a.println("Next: gh stackx push")
	default:
		a.println("Local matches the remote.")
	}
	if prunable {
		a.println("Merged branches still exist locally: gh stackx prune")
	}
	return nil
}
