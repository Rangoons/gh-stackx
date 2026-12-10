package stackx

import (
	"fmt"
	"strings"
)

func (a *App) drift(ly *Layer) string {
	switch ly.Cls {
	case "in-sync":
		return "="
	case "ahead", "local-commits":
		return fmt.Sprintf("+%d local", ly.LO)
	case "behind", "remote-commits":
		return fmt.Sprintf("+%d GitHub", ly.RO)
	case "restacked":
		return "same, rebased"
	case "diverged":
		return fmt.Sprintf("%d edited, +%d/+%d", ly.Mod, ly.LO, ly.RO)
	case "new":
		return "not on GitHub"
	case "remote-only":
		return "not local"
	case "merged":
		if ly.L != "" {
			return "prunable"
		}
	}
	return "-"
}

// notOnParent is status's and pull's line for a remote layer that doesn't
// contain its parent's tip (GLOSSARY: not on parent), naming who should restack it.
func (a *App) notOnParent(ly *Layer) string {
	who := "ask its owner to restack it"
	switch {
	case ly.PRAuth != "" && ly.PRAuth != "?" && a.viewer != "" && strings.EqualFold(ly.PRAuth, a.viewer):
		who = "restack it: gh stack rebase"
	case ly.PRAuth != "" && ly.PRAuth != "?":
		who = "ask @" + ly.PRAuth + " to restack it"
	}
	return sprintf("not on parent: %s doesn't contain %s on the remote; %s", ly.Name, a.layers[ly.Par].Name, who)
}

func pullWord(src string) string {
	switch src {
	case "local":
		return "keep local"
	case "remote":
		return "take GitHub"
	case "ask":
		return "DECIDE"
	}
	return "-"
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

const tableRow = "%-8s %-16s %-15s %-20s %-12s %-18s %-18s %s\n"

func (a *App) printTable() {
	a.printf(tableRow, "PR", "author", "state", "vs GitHub", "pull", "PR diff now", "if pushed", "branch")
	for i, ly := range a.layers {
		pr := "-"
		if ly.PRNum != "" {
			pr = "#" + ly.PRNum
		}
		ifp := "-"
		if ly.Cls != "merged" && ly.L != "" && ly.L != ly.R {
			ifp = a.Git.PRStat(a.pushedParent(i), ly.L).String()
		}
		a.printf(tableRow, pr, dash(ly.PRAuth), ly.Cls, a.drift(ly), pullWord(ly.Src), ly.PR, ifp, ly.Name)
	}
}

// Status compares every layer with GitHub and says what pull and push would do.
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
		if ly.Cls == "merged" && ly.L != "" {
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
		if ly.Cls == "merged" {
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
		if ly.Cls != "merged" && ly.R != "" && ly.Par >= 0 {
			if pr := a.layers[ly.Par].R; pr != "" && !a.Git.Anc(pr, ly.R) {
				a.println(a.notOnParent(ly))
			}
		}
	}
	if a.needAsk {
		a.println("DECIDE: these layers changed on both sides. Compare with")
		a.printf("  git range-diff <github-base>..%s/<branch> <local-base>..<branch>\n", a.remote)
		a.println("then run pull with --keep <branch> (local wins) or --take <branch> (GitHub wins):")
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
		a.println("Local matches GitHub.")
	}
	if prunable {
		a.println("Merged branches still exist locally: gh stackx prune")
	}
	return nil
}
