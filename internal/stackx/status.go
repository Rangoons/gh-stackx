package stackx

import (
	"strings"

	"github.com/Rangoons/gh-stackx/internal/theme"
)

// notOnParent is status's and pull's line for a layer whose remote copy is not
// on its parent (ly.NotOnParent; GLOSSARY), naming who should restack it.
func (a *App) notOnParent(ly *Layer) string {
	who := "ask its owner to restack it"
	switch owner, yours := a.layerOwner(ly); {
	case yours:
		who = "restack it: gh stack rebase"
	case owner != "":
		who = "ask @" + owner + " to restack it"
	}
	return sprintf("not on parent: %s doesn't contain %s on the remote; %s", ly.Name, a.layers[ly.Par].Name, who)
}

// layerOwner is the login of the layer's PR owner, "" when unknown, and
// whether that is you.
func (a *App) layerOwner(ly *Layer) (login string, yours bool) {
	login = ly.PRAuth
	if login == "?" {
		login = ""
	}
	return login, ownerOf(a.viewer, login, "", 0).kind == ownerYours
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

// cardGroup is where status, pull or push puts a layer's card (spec 2.4, 2.5):
// under what the command does with it, or on the one line of layers needing
// nothing.
type cardGroup int

const (
	groupNothing cardGroup = iota
	groupDecide            // pull stops until you pass --keep or --take
	groupPull              // pull takes the remote's copy
	groupPush              // push sends the local copy
	groupKeep              // pull keeps the local copy (pull's plan)
	groupRestack           // pull replays a layer the same on both sides onto the layer below (pull's plan)
	groupBlocked           // push refuses the layer (push's plan)
)

// pullGroupOf is where pull's plan puts a layer's card: by its pull choice,
// and a layer pull leaves as it is (no change) under groupRestack when it is
// replayed onto a layer below that moved.
func pullGroupOf(ly *Layer, replayed bool) cardGroup {
	switch pullWord(ly) {
	case "decide":
		return groupDecide
	case "take remote":
		return groupPull
	case "keep local":
		return groupKeep
	}
	if replayed {
		return groupRestack
	}
	return groupNothing
}

// groupOf follows pullWord, and push's rule of sending what differs from the
// remote: a layer kept local that matches the remote needs nothing.
func groupOf(ly *Layer) cardGroup {
	switch {
	case ly.Src == "ask":
		return groupDecide
	case outOfSyncReason(ly) != "":
		return groupPull
	case ly.Src == "local" && ly.L != ly.R:
		return groupPush
	}
	return groupNothing
}

// verdict is status's first word on the whole stack (spec 2.4).
type verdict int

const (
	verdictInSync       verdict = iota
	verdictAhead                // push would send local changes
	verdictOutOfSync            // pull would move a branch (GLOSSARY: out of sync)
	verdictShapesDiffer         // pull and push refuse until gh stack sync
)

func (v verdict) String() string {
	return [...]string{"In sync.", "Ahead of the remote.", "Out of sync.", "Shapes differ."}[v]
}

// slug is the verdict as the report spells it (docs/json.md).
func (v verdict) slug() string {
	return [...]string{"in-sync", "ahead", "out-of-sync", "shapes-differ"}[v]
}

// verdict reads the groups: any card for pull (to decide or take) means out of
// sync, any for push means ahead. A remote shape that extends yours shows as
// remote-only layers, which pull takes.
func (a *App) verdict() verdict {
	if a.shape.cmp == shapeDiffers {
		return verdictShapesDiffer
	}
	v := verdictInSync
	for _, ly := range a.layers {
		switch groupOf(ly) {
		case groupDecide, groupPull:
			return verdictOutOfSync
		case groupPush:
			v = verdictAhead
		}
	}
	return v
}

// What to do next: the report's next (docs/json.md), and status's footer.
const (
	nextSync    = "sync"    // the shapes differ: gh stack sync
	nextRestack = "restack" // a layer to pull isn't on its parent: its owner restacks it
	nextDecide  = "decide"  // pull needs --keep or --take
	nextPull    = "pull"
	nextPush    = "push"
	nextPrune   = "prune" // the report says none: pruning is read from layers[].prunable
	nextNone    = "none"
)

// nextStep is the one thing to do next: pull before push, which refuses while
// out of sync, and both before prune; a layer not on its parent, which pull
// refuses, is restacked before any pull. decide lists the layers to decide,
// top first; layer is the one to restack.
func (a *App) nextStep() (step string, decide []string, layer *Layer) {
	if a.shape.cmp == shapeDiffers {
		return nextSync, nil, nil
	}
	pull, push, prune := false, false, false
	for i := len(a.layers) - 1; i >= 0; i-- { // top first, as the cards are
		ly := a.layers[i]
		if ly.NotOnParent && layer == nil {
			layer = ly
		}
		switch groupOf(ly) {
		case groupDecide:
			decide = append(decide, ly.Name)
		case groupPull:
			pull = true
		case groupPush:
			push = true
		}
		if ly.State == theme.Merged && ly.L != "" {
			prune = true
		}
	}
	switch {
	case layer != nil && (pull || len(decide) > 0):
		return nextRestack, nil, layer
	case len(decide) > 0:
		return nextDecide, decide, nil
	case pull:
		return nextPull, nil, nil
	case push:
		return nextPush, nil, nil
	case prune:
		return nextPrune, nil, nil
	}
	return nextNone, nil, nil
}

// nextCommand is status's footer: nextStep as the command to run.
func (a *App) nextCommand() string {
	step, decide, layer := a.nextStep()
	switch step {
	case nextSync:
		return "gh stack sync (gh stackx pull and push refuse while the shapes differ)"
	case nextRestack:
		switch owner, yours := a.layerOwner(layer); {
		case yours:
			return "gh stack rebase"
		case owner != "":
			return sprintf("ask @%s to restack %s", owner, layer.Name)
		}
		return "ask its owner to restack " + layer.Name
	case nextDecide:
		if len(decide) == 1 {
			return sprintf("gh stackx pull --keep %s or --take %s", decide[0], decide[0])
		}
		last := len(decide) - 1
		return sprintf("gh stackx pull, deciding %s and %s with --keep or --take", strings.Join(decide[:last], ", "), decide[last])
	case nextNone:
		return "nothing to do"
	}
	return "gh stackx " + step
}

// cardWords is a layer's state in words, for its card: the GLOSSARY word, then
// what it means for this layer.
func cardWords(ly *Layer) string {
	rebased := ""
	if ly.Rebased {
		rebased = ", rebased"
	}
	switch ly.State {
	case theme.Ahead:
		return "ahead: " + plural(ly.LO, "local commit") + rebased
	case theme.Behind:
		return "behind: " + plural(ly.RO, "remote commit") + rebased
	case theme.Restacked:
		if ly.Src == "local" {
			return "restacked: same changes, rebased locally"
		}
		return "restacked: same changes, rebased on the remote"
	case theme.Diverged:
		return sprintf("diverged: %d edited, +%d local, +%d remote", ly.Mod, ly.LO, ly.RO)
	case theme.New:
		return "new: not on the remote"
	case theme.RemoteOnly:
		if ly.Extra {
			return "remote-only: added to the stack on the remote"
		}
		return "remote-only: no local branch"
	case theme.Missing:
		return "missing: no local or remote branch"
	case theme.Merged:
		if ly.L != "" {
			return "merged, prunable"
		}
		return "merged"
	}
	return "in sync"
}

// plural is "1 <word>" or "<n> <word>s".
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return sprintf("%d %ss", n, word)
}

// Status compares every layer with the remote and says what pull and push would do.
func (a *App) Status() error { return a.reported("status", a.status) }

func (a *App) status() error {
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
	if err := a.survey(); err != nil {
		return err
	}
	a.printStatus()
	return nil
}

var groupTitles = [...]string{
	groupDecide: "You decide", groupPull: "Pull takes the remote", groupPush: "Push sends local",
	groupKeep: "Pull keeps local", groupRestack: "Pull restacks", groupBlocked: "Blocked",
}

// printStatus is status's view (spec 2.4): the verdict line with the header
// facts, then a card for each layer pull or push acts on, grouped by what it
// does, top layer first within a group; the layers needing nothing on one
// line; notes; and the next command.
func (a *App) printStatus() {
	th := a.styles()
	a.println(a.verdictLine())
	a.printCards([]cardGroup{groupDecide, groupPull, groupPush},
		func(i int) cardGroup { return groupOf(a.layers[i]) }, a.cardBody)
	if notes := a.statusNotes(); len(notes) > 0 {
		a.println()
		for _, n := range notes {
			a.println(n)
		}
	}
	a.println()
	a.println(th.Strong.Render("Next:") + " " + a.nextCommand())
}

// verdictLine is the verdict with the header facts: layer count, trunk,
// remote, and how far local trunk is behind.
func (a *App) verdictLine() string {
	th := a.styles()
	v := a.verdict()
	facts := sprintf("%s · %s on %s", plural(len(a.layers), "layer"), a.trunk, a.remote)
	if a.lt != "" {
		if n := a.Git.Count(a.lt + ".." + a.rt); n != 0 {
			facts += sprintf(" · local %s is %s behind", a.trunk, plural(n, "commit"))
		}
	}
	return a.verdictStyle(v).Bold().Render(v.String()) + "  " + th.Muted.Render(facts)
}

// printCards prints, for status's view or pull's or push's plan, a card for
// each layer in one of the groups of order, under its group's title, groups in
// that order and top layer first within each, every card one width; then the
// layers needing nothing (groupNothing) on one line.
func (a *App) printCards(order []cardGroup, group func(i int) cardGroup, body func(i int) string) {
	th := a.styles()
	groups := make([]cardGroup, len(a.layers))
	for i := range a.layers {
		groups[i] = group(i)
	}
	var bodies []string
	var count [len(groupTitles)]int
	for _, g := range order {
		for i := len(a.layers) - 1; i >= 0; i-- {
			if groups[i] == g {
				bodies = append(bodies, body(i))
				count[g]++
			}
		}
	}
	var idle []string // the "Nothing to do" line
	for i := len(a.layers) - 1; i >= 0; i-- {
		if groups[i] == groupNothing {
			idle = append(idle, a.idleLayer(a.layers[i]))
		}
	}
	cards := th.Cards(bodies...) // one width for every card on the page
	for _, g := range order {
		if count[g] == 0 {
			continue
		}
		a.println()
		a.println(a.groupStyle(g).Render(groupTitles[g]) + " " + th.Muted.Render(sprintf("(%d)", count[g])))
		for _, c := range cards[:count[g]] {
			a.println(c)
		}
		cards = cards[count[g]:]
	}
	if len(idle) > 0 {
		a.println()
		a.println(th.Muted.Render("Nothing to do") + "  " + strings.Join(idle, "   "))
	}
}

func (a *App) verdictStyle(v verdict) theme.Style {
	th := a.styles()
	return [...]theme.Style{verdictInSync: th.Ok, verdictAhead: th.Push, verdictOutOfSync: th.Pull, verdictShapesDiffer: th.Decide}[v]
}

func (a *App) groupStyle(g cardGroup) theme.Style {
	th := a.styles()
	return [...]theme.Style{groupNothing: th.Muted, groupDecide: th.Decide, groupPull: th.Pull, groupPush: th.Push,
		groupKeep: th.Push, groupRestack: th.Pull, groupBlocked: th.Decide}[g]
}

// cardBody is a layer's card in status's view: branch, PR, owner and
// "(here)"; its state; its PR diff, now and after a push that would send it;
// and for a layer to decide, how to compare the two copies and the flags that
// choose one.
func (a *App) cardBody(i int) string {
	ly := a.layers[i]
	lines := a.cardHead(ly)
	var after *Stat
	if g := groupOf(ly); g == groupPush || g == groupDecide {
		st := a.Git.PRStat(a.pushedParent(i), ly.L)
		after = &st
	}
	if d := a.diffLine(ly, after); d != "" {
		lines = append(lines, d)
	}
	if ly.Src == "ask" {
		lines = append(lines, a.decideLines(ly)...)
	}
	return strings.Join(lines, "\n")
}

// cardHead is the top of every card: the title (branch, PR, owner, "(here)"),
// the state's glyph and words, and the reason for the pull choice when it
// needs one.
func (a *App) cardHead(ly *Layer) []string {
	th := a.styles()
	title := th.Strong.Render(ly.Name)
	if ly.PRNum != "" {
		title += " " + th.Muted.Render("#"+ly.PRNum)
	}
	if o := a.ownerTag(ly); o != "" {
		title += " · " + o
	}
	if ly.Name == a.current {
		title += " " + th.Muted.Render("(here)")
	}
	lines := []string{title, th.Glyph(ly.State) + " " + cardWords(ly)}
	if w := whyWords(ly); w != "" {
		lines = append(lines, "  "+w)
	}
	return lines
}

// whyWords is why pull keeps, takes or asks about a layer, for its card: the
// flag you passed, or for a diverged layer, which side changed since the last
// sync. Other layers' state says it.
func whyWords(ly *Layer) string {
	switch ly.Why {
	case "--keep", "--take":
		return "chosen with " + ly.Why + " " + ly.Name
	}
	if ly.State == theme.Diverged {
		return ly.Why
	}
	return ""
}

// diffLine is a card's PR diff: its size now when known, and after, when
// given, its size once pushed; "" when neither is known.
func (a *App) diffLine(ly *Layer, after *Stat) string {
	th := a.styles()
	var diff []string
	if ly.PR.Known {
		diff = append(diff, th.Muted.Render("PR diff:")+" "+a.diffWords(ly.PR))
	}
	if after != nil {
		label := "after push:"
		if !ly.PR.Known {
			label = "PR diff after push:"
		}
		diff = append(diff, th.Muted.Render(label)+" "+a.diffWords(*after))
	}
	return strings.Join(diff, th.Muted.Render("  → "))
}

// decideLines end a card for a layer to decide: how to compare the two copies,
// and the flags that choose one.
func (a *App) decideLines(ly *Layer) []string {
	th := a.styles()
	n := ly.Name
	return []string{
		th.Muted.Render("compare:") + sprintf(" git range-diff %s..%s %s..%s", short(ly.RB), short(ly.R), short(ly.LB), short(ly.L)),
		"keep local: " + th.Strong.Render("--keep "+n) + "   take remote: " + th.Strong.Render("--take "+n),
	}
}

// ownerTag is the PR owner on a card: @me, dimmed, for you; a teammate's login
// in colour; nothing when unknown.
func (a *App) ownerTag(ly *Layer) string {
	switch owner, yours := a.layerOwner(ly); {
	case yours:
		return a.styles().Muted.Render("@me")
	case owner != "":
		return a.styles().Teammate.Render("@" + owner)
	}
	return ""
}

// diffWords is a diff's size spelled out: "6 files, +210 −40".
func (a *App) diffWords(st Stat) string {
	th := a.styles()
	return sprintf("%s, %s %s", plural(st.Files, "file"), th.Added.Render(sprintf("+%d", st.Add)), th.Removed.Render(sprintf("−%d", st.Del)))
}

// idleLayer is a layer on the "Nothing to do" line: its glyph and branch.
func (a *App) idleLayer(ly *Layer) string {
	th := a.styles()
	s := th.Glyph(ly.State) + " " + ly.Name
	switch {
	case ly.State == theme.Merged:
		s = th.Glyph(ly.State) + " " + th.Muted.Render(ly.Name+" ("+cardWords(ly)+")")
	case ly.State == theme.Missing:
		s += " (missing)"
	}
	if ly.Name == a.current {
		s += " " + th.Muted.Render("(here)")
	}
	return s
}

// statusNotes are the lines between the cards and the next command: trunk
// commits the stack doesn't have, layers not on their parent, and both shapes
// when they differ.
func (a *App) statusNotes() []string {
	var notes []string
	if m := pausedOp(a.commonDir); m != "" {
		notes = append(notes, m)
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
			notes = append(notes, sprintf("%s/%s has %d commit(s) the stack does not. pull never rebases onto %s; use gh stack rebase when you want them.",
				a.remote, a.trunk, a.Git.Count(bt+".."+a.rt), a.trunk))
		}
		break
	}
	for _, ly := range a.layers {
		if ly.NotOnParent { // the same rule pull refuses on
			notes = append(notes, a.notOnParent(ly))
		}
	}
	if a.shape.cmp == shapeDiffers {
		notes = append(notes, a.bothShapes()...)
	}
	return notes
}
