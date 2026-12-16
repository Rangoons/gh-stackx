package stackx

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// pEntry is one layer of a pull, in stack order.
type pEntry struct {
	Name, Orig, Src, LB, L, RB, R, New, Remote string
}

// pullState is a pull in progress. Its file format is shared with the bash
// version, which knows nothing of import and added.
type pullState struct {
	orig     string // branch checked out when the pull began
	bottom   string // where the first layer is replayed onto
	conflict string // index of the entry whose replay is paused, or ""
	entries  []pEntry
	// The remote's stack to import once every replay has succeeded (its number,
	// or 0), and the layers that adds.
	importStack int
	added       []string
	// The stack as the pull found it (gh stack view --json, compacted): --json
	// reports a paused pull's layers from it, as gh stack can't read the stack
	// while HEAD is detached.
	stack string
}

func (a *App) saveState(ps *pullState) error {
	var b strings.Builder
	fmt.Fprintf(&b, "orig=%s\nbackup=%s\nbottom=%s\nconflict=%s\n", ps.orig, a.backupID, ps.bottom, ps.conflict)
	if ps.importStack != 0 {
		fmt.Fprintf(&b, "import=%d\nadded=%s\n", ps.importStack, strings.Join(ps.added, ","))
	}
	if ps.stack != "" {
		fmt.Fprintf(&b, "stack=%s\n", ps.stack)
	}
	for _, e := range ps.entries {
		fmt.Fprintf(&b, "entry=%s\n", strings.Join([]string{e.Name, e.Orig, e.Src, e.LB, e.L, e.RB, e.R, e.New, e.Remote}, "|"))
	}
	if err := os.WriteFile(a.statePath, []byte(b.String()), 0o644); err != nil {
		return die("cannot save pull state: %v", err)
	}
	return nil
}

func (a *App) loadState() (*pullState, error) {
	data, err := os.ReadFile(a.statePath)
	if err != nil {
		return nil, die("no pull in progress")
	}
	ps := &pullState{}
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "orig":
			ps.orig = v
		case "backup":
			a.backupID = v
		case "bottom":
			ps.bottom = v
		case "conflict":
			ps.conflict = v
		case "import":
			ps.importStack, _ = strconv.Atoi(v)
		case "added":
			ps.added = strings.Split(v, ",")
		case "stack":
			ps.stack = v
		case "entry":
			f := strings.SplitN(v, "|", 9)
			for len(f) < 9 {
				f = append(f, "")
			}
			ps.entries = append(ps.entries, pEntry{f[0], f[1], f[2], f[3], f[4], f[5], f[6], f[7], f[8]})
		}
	}
	return ps, nil
}

func (ps *pullState) target(k int) string {
	if k == 0 {
		return ps.bottom
	}
	return ps.entries[k-1].New
}

// replaySource is the copy pull takes for e when the layer below lands on
// target, and that copy's base and tip. A layer the same on both sides takes
// its local copy when that already sits on target.
func replaySource(e *pEntry, target string) (src, base, tip string) {
	src = e.Src
	if src == "same" {
		if e.L != "" && e.LB == target {
			src = "local"
		} else {
			src = "remote"
		}
	}
	if src == "local" {
		return src, e.LB, e.L
	}
	return src, e.RB, e.R
}

// wouldMove lists the branches pulling ps would move or create, replaying
// nothing: a layer keeps its tip only when the copy pull takes is its branch
// and already sits on target; a replayed layer gets a new commit, and so does
// every layer above it.
func (ps *pullState) wouldMove() []string {
	moved := []string{}
	target := ps.bottom
	for i := range ps.entries {
		e := &ps.entries[i]
		_, base, tip := replaySource(e, target)
		if base != target {
			tip = "replayed " + e.Name // a commit that doesn't exist yet
		}
		if tip != e.Orig {
			moved = append(moved, e.Name)
		}
		target = tip
	}
	return moved
}

// runReplays replays entries from k on. A conflict saves state and exits 3.
func (a *App) runReplays(ps *pullState, from int) error {
	for k := from; k < len(ps.entries); k++ {
		e := &ps.entries[k]
		if e.New != "" {
			continue
		}
		target := ps.target(k)
		src, sbase, stip := replaySource(e, target)
		if sbase == target {
			e.New = stip
			continue
		}
		a.printf("Replaying %s (%s copy, %d commits) onto %s\n", e.Name, src, a.Git.Count(sbase+".."+stip), short(target))
		out, err := a.Git.Combined([]string{"GIT_EDITOR=true"}, "rebase", "--quiet", "--onto", target, sbase, stip)
		if err != nil {
			if a.rebaseInProgress() {
				ps.conflict = strconv.Itoa(k)
				if err := a.saveState(ps); err != nil {
					return err
				}
				a.printf("%s", out)
				a.println()
				a.pullOut.Conflict = a.conflict(e.Name)
				a.printf("Conflict while replaying %s. No branch has moved yet.\n", e.Name)
				a.println("Fix the files, git add them, then run: gh stackx pull --continue")
				a.println("To give up: gh stackx pull --abort")
				return &ExitError{Code: 3}
			}
			fmt.Fprint(a.Err, out)
			a.finishAbort(ps)
			return die("git rebase failed for %s; nothing changed", e.Name)
		}
		e.New, _ = a.Git.Run("rev-parse", "HEAD")
	}
	return nil
}

// conflict is the paused replay of layer for the report: it and the files
// git left conflicted.
func (a *App) conflict(layer string) *conflictReport {
	files := []string{}
	if out, _ := a.Git.Run("diff", "--name-only", "--diff-filter=U"); out != "" {
		files = strings.Split(out, "\n")
	}
	return &conflictReport{Layer: layer, Files: files}
}

func (a *App) finishAbort(ps *pullState) {
	if a.rebaseInProgress() {
		a.Git.Run("rebase", "--abort")
	}
	if ps != nil && ps.orig != "" {
		a.Git.Run("switch", "--quiet", ps.orig)
	}
	os.Remove(a.statePath)
}

// finalizePull moves every branch in one transaction, after a backup, then
// adds the remote's layers to the stack when the pull imports them. Nothing
// changes before this, so an aborted pull leaves branches and stack as they were.
func (a *App) finalizePull(ps *pullState) error {
	var in strings.Builder
	moved, curMoves := 0, false
	var backup [][2]string
	names := []string{}
	for _, e := range ps.entries {
		if e.New == e.Orig {
			if ps.importStack != 0 {
				backup = append(backup, [2]string{e.Name, e.Orig}) // the import may touch it
			}
			continue
		}
		moved++
		names = append(names, e.Name)
		backup = append(backup, [2]string{e.Name, e.Orig})
		if e.Name == ps.orig {
			curMoves = true
		}
		if e.Orig != "" {
			fmt.Fprintf(&in, "update refs/heads/%s %s %s\n", e.Name, e.New, e.Orig)
		} else {
			fmt.Fprintf(&in, "create refs/heads/%s %s\n", e.Name, e.New)
		}
	}
	if moved > 0 || ps.importStack != 0 {
		a.newBackup(backup)
		a.pullOut.Backup = &a.backupID
	}
	if moved > 0 {
		if cur, _ := a.Git.Run("symbolic-ref", "-q", "--short", "HEAD"); curMoves && cur == ps.orig {
			a.Git.Run("switch", "--quiet", "--detach")
		}
		if _, err := a.Git.RunInput(in.String(), "update-ref", "--stdin"); err != nil {
			a.finishAbort(ps)
			return die("updating branch refs failed; nothing changed")
		}
		for _, e := range ps.entries {
			if e.Orig == "" && e.Remote != "" {
				a.Git.Run("branch", "--quiet", "--set-upstream-to", a.remote+"/"+e.Name, e.Name)
			}
		}
	}
	if _, err := a.Git.Run("switch", "--quiet", ps.orig); err != nil {
		a.warn("could not switch back to %s", ps.orig)
	}
	// Layers kept local have now absorbed the remote's copy: record it so push and later pulls know.
	for _, e := range ps.entries {
		if e.R != "" && e.RB != "" {
			a.recordSynced(e.Name, e.R, e.RB)
		}
	}
	os.Remove(a.statePath)
	if ps.importStack != 0 {
		if err := a.importShape(ps.importStack, ps.added, ps.orig); err != nil {
			return err
		}
		a.shape.cmp = shapeEqual // the stack now has the remote's layers
	}
	a.pullOut.Applied, a.pullOut.Moved, a.pullOut.ShapeImported = true, names, ps.importStack != 0
	if moved > 0 {
		a.printf("Moved %d branch(es). Backup: %s (gh stackx restore %s)\n", moved, a.backupID, a.backupID)
	} else {
		a.println("No branch needed to move.")
	}
	return nil
}

// reportAfterPull prints the table as it stands once a pull has finished. A
// pull --continue reads the remote's shape here, having not read it before.
func (a *App) reportAfterPull() error {
	a.println()
	if err := a.loadStack(); err != nil {
		return err
	}
	if !a.shapeLoaded {
		a.loadShape()
	}
	if err := a.survey(); err != nil {
		return err
	}
	a.printTable()
	return nil
}

// Pull makes local match the remote but keeps layers that hold unpushed local work.
func (a *App) Pull() error { return a.reported("pull", a.pull) }

func (a *App) pull() error {
	a.pullOut = &pullReport{Moved: []string{}}
	if a.Opt.Abort {
		ps, err := a.loadState()
		if err != nil {
			return err
		}
		a.finishAbort(ps)
		a.println("Pull aborted; no branch was moved.")
		return nil
	}
	if a.Opt.Continue {
		return a.pullContinue()
	}
	if _, err := os.Stat(a.statePath); err == nil {
		return die("a pull is in progress: gh stackx pull --continue or --abort")
	}
	if a.rebaseInProgress() {
		return die("a git rebase is in progress")
	}
	if err := a.requireClean(); err != nil {
		return err
	}
	a.fullBases = true
	if err := a.resolveRemote(); err != nil {
		return err
	}
	if err := a.loadStack(); err != nil {
		return err
	}
	if err := a.fetch(); err != nil {
		return err
	}
	// Plan and check against the remote's shape before changing anything: its
	// extra layers stay remote-only, are replayed as such, and join the stack
	// in finalizePull, after every replay has succeeded.
	a.loadShape()
	if a.shape.cmp == shapeDiffers {
		a.printShapesDiffer()
		return die(shapesDifferMsg)
	}
	if err := a.checkImport(); err != nil {
		return err
	}
	if err := a.survey(); err != nil {
		return err
	}
	a.printTable()
	a.println()
	for _, ly := range a.layers {
		if ly.Queued {
			return die("%s is in a merge queue; wait for it to land", ly.Name)
		}
	}
	if a.needAsk {
		for _, ly := range a.layers {
			if ly.Src == "ask" {
				a.printf("%s: %s. Compare: git range-diff %s..%s %s..%s\n", ly.Name, ly.Why,
					short(ly.RB), short(ly.R), short(ly.LB), short(ly.L))
			}
		}
		return dieCode(3, "decide each layer above with --keep <branch> or --take <branch>; nothing changed")
	}
	// A remote copy not on its parent would be replayed from trunk, carrying lower
	// layers' old commits into conflicts: refuse before anything changes.
	off := false
	for _, ly := range a.layers {
		if ly.NotOnParent && (ly.Src == "remote" || ly.Src == "same") {
			a.println(a.notOnParent(ly))
			off = true
		}
	}
	if off {
		return die("a layer on the remote isn't on its parent, and replaying it from %s would carry lower layers' old commits; nothing changed", a.trunk)
	}
	ps := a.pullPlan()
	if len(ps.entries) == 0 {
		a.pullOut.Applied = !a.Opt.DryRun
		a.println("Nothing to pull.")
		return nil
	}
	if a.Opt.DryRun {
		a.pullOut.Moved, a.pullOut.ShapeImported = ps.wouldMove(), a.shape.cmp == shapeExtends
		a.println("Dry run: nothing changed.")
		return nil
	}
	other := a.otherWorktreeBranches()
	for _, e := range ps.entries {
		if other[e.Name] {
			return die("%s is checked out in another worktree", e.Name)
		}
	}
	if a.shape.cmp == shapeExtends {
		// The remote's layers join the stack only once every replay has succeeded
		// (finalizePull), so a conflict or --abort leaves the stack as it was.
		ps.importStack, ps.added = a.shape.stack, a.extraNames()
		for i, e := range ps.entries {
			if !contains(ps.added, e.Name) {
				continue
			}
			if l := a.ref("refs/heads/" + e.Name); l != "" {
				if l != e.R {
					return die("%s exists locally but isn't in your stack, and differs from the remote's %s: rename or delete it, then pull again", e.Name, e.Name)
				}
				ps.entries[i].Orig = l // the remote's copy, not in the stack yet
			}
		}
	}
	if err := a.saveState(ps); err != nil {
		return err
	}
	if err := a.runReplays(ps, 0); err != nil {
		return err
	}
	if err := a.finalizePull(ps); err != nil {
		return err
	}
	return a.reportAfterPull()
}

// pullPlan lists the layers pull replays, in stack order, from decideAll's choices.
func (a *App) pullPlan() *pullState {
	ps := &pullState{orig: a.current, stack: string(a.stackRaw)}
	for _, ly := range a.layers {
		if ly.Src == "skip" {
			continue
		}
		if len(ps.entries) == 0 {
			ps.bottom = ly.RB
			if ps.bottom == "" {
				ps.bottom = ly.LB
			}
		}
		ps.entries = append(ps.entries, pEntry{Name: ly.Name, Orig: ly.L, Src: ly.Src,
			LB: ly.LB, L: ly.L, RB: ly.RB, R: ly.R, Remote: ly.R})
	}
	return ps
}

func (a *App) pullContinue() error {
	ps, err := a.loadState()
	if err != nil {
		return err
	}
	if err := a.resolveRemote(); err != nil {
		return err
	}
	if ps.stack != "" { // until the replays are done, the stack is as the pull found it
		a.stackSnapshot = []byte(ps.stack)
	}
	k, err := strconv.Atoi(ps.conflict)
	if err != nil || k < 0 || k >= len(ps.entries) {
		return die("no paused replay recorded; run gh stackx pull --abort")
	}
	if a.rebaseInProgress() {
		out, err := a.Git.Combined([]string{"GIT_EDITOR=true"}, "rebase", "--continue")
		if err != nil {
			a.printf("%s", out)
			if a.rebaseInProgress() {
				a.pullOut.Conflict = a.conflict(ps.entries[k].Name)
				return dieCode(3, "still conflicted; fix, git add, then gh stackx pull --continue")
			}
			return die("git rebase --continue failed")
		}
	}
	if !a.Git.Anc(ps.target(k), "HEAD") {
		return die("HEAD is not on top of the replay target; run gh stackx pull --abort")
	}
	ps.entries[k].New, _ = a.Git.Run("rev-parse", "HEAD")
	ps.conflict = ""
	if err := a.saveState(ps); err != nil {
		return err
	}
	if err := a.runReplays(ps, k+1); err != nil {
		return err
	}
	a.stackSnapshot = nil
	if err := a.finalizePull(ps); err != nil {
		return err
	}
	return a.reportAfterPull()
}
