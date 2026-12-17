package stackx

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Rangoons/gh-stackx/internal/theme"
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
	// The commit holding the changes --autostash set aside, or "" (Go only).
	autostash string
	// The commit HEAD was detached at when the pull began, when orig is "" (Go only).
	detached string
}

func (a *App) saveState(ps *pullState) error {
	var b strings.Builder
	fmt.Fprintf(&b, "orig=%s\nbackup=%s\nbottom=%s\nconflict=%s\n", ps.orig, a.backupID, ps.bottom, ps.conflict)
	if ps.importStack != 0 {
		fmt.Fprintf(&b, "import=%d\nadded=%s\n", ps.importStack, strings.Join(ps.added, ","))
	}
	if ps.detached != "" {
		fmt.Fprintf(&b, "detached=%s\n", ps.detached)
	}
	if ps.autostash != "" {
		fmt.Fprintf(&b, "autostash=%s\n", ps.autostash)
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
		case "autostash":
			ps.autostash = v
		case "detached":
			ps.detached = v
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

// step is what pulling ps does with one entry's branch: the copy it takes
// (src, from base to tip), whether that copy is replayed onto where the entry
// below lands, and whether the branch ends up on another commit (or is created).
type step struct {
	src, base, tip string
	replay, moves  bool
}

// steps works out each entry's step, replaying nothing: a layer keeps its tip
// only when the copy pull takes is its branch and already sits on target; a
// replayed layer gets a new commit, and so does every layer above it.
func (ps *pullState) steps() []step {
	out := make([]step, len(ps.entries))
	target := ps.bottom
	for i := range ps.entries {
		e := &ps.entries[i]
		s := step{}
		s.src, s.base, s.tip = replaySource(e, target)
		lands := s.tip
		if s.base != target {
			s.replay, lands = true, "replayed "+e.Name // a commit that doesn't exist yet
		}
		s.moves = lands != e.Orig
		out[i] = s
		target = lands
	}
	return out
}

// wouldMove lists the branches pulling ps would move or create.
func (ps *pullState) wouldMove() []string {
	moved := []string{}
	for i, s := range ps.steps() {
		if s.moves {
			moved = append(moved, ps.entries[i].Name)
		}
	}
	return moved
}

// progressLine is one step of work on its own line (spec 2.5): on a terminal
// it shows the step running and is rewritten in place when the step ends;
// elsewhere only the ending is printed.
type progressLine struct {
	a       *App
	running string // what the terminal shows, "" when not live
}

func (a *App) progress(text string) *progressLine {
	p := &progressLine{a: a}
	if a.styles().Live {
		p.running = text
		a.printf("%s %s", a.styles().Mark(theme.Running), text)
	}
	return p
}

// progressEnd prints a step that has already ended.
func (a *App) progressEnd(s theme.Step, text string) { (&progressLine{a: a}).end(s, text) }

// end prints the step's ending over its running line, padded to cover it.
func (p *progressLine) end(s theme.Step, text string) {
	cr, pad := "", ""
	if p.running != "" {
		cr = "\r"
		pad = strings.Repeat(" ", max(0, utf8.RuneCountInString(p.running)-utf8.RuneCountInString(text)))
	}
	p.a.printf("%s%s %s%s\n", cr, p.a.styles().Mark(s), text, pad)
}

// replayWords is what replaying entry k carries, and onto what: "2 local
// commits onto b2". A layer the same on both sides names no side.
func (a *App) replayWords(ps *pullState, k int, st step) string {
	e := &ps.entries[k]
	what := "commit"
	if e.L != e.R {
		what = st.src + " commit"
	}
	onto := "its base on the remote" // ps.bottom: where the remote's lowest layer starts
	if k > 0 {
		onto = ps.entries[k-1].Name
	}
	return sprintf("%s onto %s", plural(a.Git.Count(st.base+".."+st.tip), what), onto)
}

// runReplays replays entries from k on, a progress line each. A conflict
// saves state and exits 3.
func (a *App) runReplays(ps *pullState, from int) error {
	for k := from; k < len(ps.entries); k++ {
		e := &ps.entries[k]
		if e.New != "" {
			continue
		}
		target := ps.target(k)
		st := step{}
		st.src, st.base, st.tip = replaySource(e, target)
		if st.base == target {
			e.New = st.tip
			continue
		}
		what := a.replayWords(ps, k, st)
		p := a.progress(e.Name + ": replaying " + what)
		out, err := a.Git.Combined([]string{"GIT_EDITOR=true"}, "rebase", "--quiet", "--onto", target, st.base, st.tip)
		if err != nil {
			if a.rebaseInProgress() {
				p.end(theme.Failed, e.Name+": conflict replaying "+what)
				ps.conflict = strconv.Itoa(k)
				if err := a.saveState(ps); err != nil {
					return err
				}
				a.pullOut.Conflict = a.conflict(e.Name)
				a.printConflict(a.pullOut.Conflict)
				return &ExitError{Code: 3}
			}
			p.end(theme.Failed, e.Name+": failed replaying "+what)
			fmt.Fprint(a.Err, out)
			a.finishAbort(ps)
			return die("git rebase failed for %s; nothing changed", e.Name)
		}
		p.end(theme.Done, e.Name+": replayed "+what)
		e.New, _ = a.Git.Run("rev-parse", "HEAD")
	}
	return nil
}

// printConflict is a paused replay (spec 2.5): the layer, the files git left
// conflicted, and the two ways on, in place of git's own advice.
func (a *App) printConflict(c *conflictReport) {
	a.println()
	a.printf("Conflict while replaying %s. No branch has moved yet.\n", c.Layer)
	if len(c.Files) > 0 {
		a.println("Conflicted files:")
		for _, f := range c.Files {
			a.println("  " + f)
		}
	}
	a.println("Fix the files, git add them, then run: " + a.styles().Strong.Render("gh stackx pull --continue"))
	a.println("To give up: " + a.styles().Strong.Render("gh stackx pull --abort"))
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

// homeArgs is the git command that puts HEAD back where the pull began: on
// its branch, or detached at its commit.
func (ps *pullState) homeArgs() []string {
	if ps.orig == "" {
		return []string{"switch", "--quiet", "--detach", ps.detached}
	}
	return []string{"switch", "--quiet", ps.orig}
}

// returnHome switches back to where the pull began, warning when it can't.
func (a *App) returnHome(ps *pullState) {
	if ps.orig == "" && ps.detached == "" {
		return
	}
	if _, err := a.Git.Run(ps.homeArgs()...); err != nil {
		a.warn("could not switch back to %s", firstNonEmpty(ps.orig, ps.detached))
	}
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (a *App) finishAbort(ps *pullState) {
	if a.rebaseInProgress() {
		a.Git.Run("rebase", "--abort")
	}
	if ps != nil {
		a.returnHome(ps)
	}
	os.Remove(a.statePath)
	a.restoreStash(ps)
}

// stashChanges sets the uncommitted changes aside, as a commit it can name
// whatever else lands on the stash list meanwhile.
func (a *App) stashChanges() (string, error) {
	if _, err := a.Git.Run("stash", "push", "--quiet", "--message", "gh-stackx autostash"); err != nil {
		return "", die("could not stash your uncommitted changes: %v", err)
	}
	sha, err := a.Git.Run("rev-parse", "--verify", "--quiet", "refs/stash")
	if err != nil || sha == "" {
		return "", die("could not stash your uncommitted changes")
	}
	a.println("Stashed your uncommitted changes.")
	a.pullOut.Autostash = "stashed"
	return sha, nil
}

// restoreStash puts the stashed changes back once the pull is over. When they
// conflict with what the pull brought, the stash stays, the conflicts stay in
// the working tree, and the way to recover is named. A stash that wasn't
// applied is never dropped.
func (a *App) restoreStash(ps *pullState) {
	if ps == nil || ps.autostash == "" {
		return
	}
	sha := ps.autostash
	// The entry's name on the stash list, found by its commit.
	entry := ""
	if list, err := a.Git.Run("stash", "list", "--format=%H %gd"); err == nil {
		for _, line := range strings.Split(list, "\n") {
			if h, ref, ok := strings.Cut(line, " "); ok && h == sha {
				entry = ref
			}
		}
	}
	if out, err := a.Git.Combined(nil, "stash", "apply", "--quiet", sha); err != nil {
		a.pullOut.Autostash = "kept"
		fmt.Fprint(a.Err, out)
		a.println("Your uncommitted changes conflict with the pull, and are still in the stash (" + sha[:min(len(sha), 8)] + ").")
		a.println("The conflicts are in your working tree. Once they are resolved, drop the stash: git stash drop " + entry)
		a.println("To try again from a clean tree: git checkout -- . && git stash apply " + sha)
		return
	}
	if entry != "" {
		a.Git.Run("stash", "drop", "--quiet", entry)
	}
	a.pullOut.Autostash = "restored"
	a.println("Restored your uncommitted changes.")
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
	a.returnHome(ps)
	// Layers kept local have now absorbed the remote's copy: record it so push and later pulls know.
	for _, e := range ps.entries {
		if e.R != "" && e.RB != "" {
			a.recordSynced(e.Name, e.R, e.RB)
		}
	}
	os.Remove(a.statePath)
	if ps.importStack != 0 {
		if err := a.importShape(ps.importStack, ps.added, ps); err != nil {
			a.restoreStash(ps)
			return err
		}
		a.shape.cmp = shapeEqual // the stack now has the remote's layers
	}
	a.pullOut.Applied, a.pullOut.Moved, a.pullOut.ShapeImported = true, names, ps.importStack != 0
	a.restoreStash(ps)
	if moved > 0 {
		a.printf("Moved %d branch(es). Backup: %s (gh stackx restore %s)\n", moved, a.backupID, a.backupID)
	} else {
		a.println("No branch needed to move.")
	}
	return nil
}

// reportAfterPull says where the stack stands once a pull has finished: the
// verdict line, status's notes, and the next command. A pull --continue reads
// the remote's shape here, having not read it before.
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
	a.println(a.verdictLine())
	for _, n := range a.statusNotes() {
		a.println(n)
	}
	a.println(a.styles().Strong.Render("Next:") + " " + a.nextCommand())
	return nil
}

// printPullPlan is pull's plan (spec 2.5), in status's style: the verdict
// line, then a card for each layer pull acts on, grouped by what it does, with
// the replay it makes when it runs; the layers needing nothing on one line.
// ps is nil when pull won't run (it refuses), so nothing is replayed.
func (a *App) printPullPlan(ps *pullState) {
	replays := map[string]string{} // layer: what its replay carries, onto what
	if ps != nil {
		for k, st := range ps.steps() {
			if st.replay {
				replays[ps.entries[k].Name] = a.replayWords(ps, k, st)
			}
		}
	}
	a.println(a.verdictLine())
	a.printCards([]cardGroup{groupDecide, groupPull, groupKeep, groupRestack},
		func(i int) cardGroup {
			_, replayed := replays[a.layers[i].Name]
			return pullGroupOf(a.layers[i], replayed)
		},
		func(i int) string {
			ly := a.layers[i]
			lines := a.cardHead(ly)
			if r := replays[ly.Name]; r != "" {
				lines = append(lines, "replays "+r)
			}
			if ly.Src == "ask" {
				lines = append(lines, a.decideLines(ly)...)
			}
			return strings.Join(lines, "\n")
		})
	a.println()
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
	if err := a.refusePaused(); err != nil {
		return err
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
	// A dry run changes nothing, so it doesn't need the tree clean either way.
	if !(a.Opt.Autostash && a.Opt.DryRun) {
		if err := a.requireClean(); err != nil && !a.Opt.Autostash {
			return err
		}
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
	queued := ""
	for _, ly := range a.layers {
		if ly.Queued && queued == "" {
			queued = ly.Name
		}
	}
	// A remote copy not on its parent would be replayed from trunk, carrying lower
	// layers' old commits into conflicts: refuse before anything changes.
	var off []*Layer
	for _, ly := range a.layers {
		if ly.NotOnParent && (ly.Src == "remote" || ly.Src == "same") {
			off = append(off, ly)
		}
	}
	var ps *pullState
	if queued == "" && !a.needAsk && len(off) == 0 {
		ps = a.pullPlan()
	}
	a.printPullPlan(ps)
	if queued != "" {
		return die("%s is in a merge queue; wait for it to land", queued)
	}
	if a.needAsk { // the cards to decide say why, how to compare, and the flags
		return dieCode(3, "decide each layer above with --keep <branch> or --take <branch>; nothing changed")
	}
	if len(off) > 0 {
		for _, ly := range off {
			a.println(a.notOnParent(ly))
		}
		return die("a layer on the remote isn't on its parent, and replaying it from %s would carry lower layers' old commits; nothing changed", a.trunk)
	}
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
	if a.Opt.Autostash && a.dirty() {
		sha, err := a.stashChanges()
		if err != nil {
			return err
		}
		ps.autostash = sha
	}
	if err := a.saveState(ps); err != nil {
		a.restoreStash(ps)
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
	if a.current == "" {
		ps.detached, _ = a.Git.Run("rev-parse", "HEAD")
	}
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
	e := &ps.entries[k]
	st := step{}
	st.src, st.base, st.tip = replaySource(e, ps.target(k))
	what := a.replayWords(ps, k, st)
	if a.rebaseInProgress() {
		out, err := a.Git.Combined([]string{"GIT_EDITOR=true"}, "rebase", "--continue")
		if err != nil {
			if a.rebaseInProgress() {
				a.progressEnd(theme.Failed, e.Name+": conflict replaying "+what)
				a.pullOut.Conflict = a.conflict(e.Name)
				a.printConflict(a.pullOut.Conflict)
				return dieCode(3, "still conflicted; fix, git add, then gh stackx pull --continue")
			}
			a.printf("%s", out)
			if ps.autostash != "" {
				return die("git rebase --continue failed; run gh stackx pull --abort (it restores your stashed changes)")
			}
			return die("git rebase --continue failed")
		}
	}
	if !a.Git.Anc(ps.target(k), "HEAD") {
		return die("HEAD is not on top of the replay target; run gh stackx pull --abort")
	}
	a.progressEnd(theme.Done, e.Name+": replayed "+what)
	e.New, _ = a.Git.Run("rev-parse", "HEAD")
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
