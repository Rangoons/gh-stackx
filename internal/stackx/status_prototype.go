// PROTOTYPE, throwaway: four status layouts for ticket #6, switchable with
// ←/→ (or 1-4), d toggles live/demo data, q quits. Lives on the
// prototype/status-view branch only; never merge.
//
//	go run . status --proto          # live stack, interactive
//	go run . status --proto --demo   # demo stack with every state
//	go run . status --proto | cat    # all variants, plain, one after another
package stackx

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"
)

type pRow struct {
	PR, Branch, Owner  string
	Mine, Current      bool
	State              string // glossary state
	Rebased, Prunable  bool
	LO, RO, Edited     int
	Choice             string // keep local, take remote, no change, decide
	DiffNow, DiffAfter Stat
}

type pView struct {
	Source      string
	Trunk       string
	Remote      string
	TrunkBehind int
	Rows        []pRow // top layer first
}

// ---------- data ----------

func demoView() pView {
	s := func(f, a, d int) Stat { return Stat{Files: f, Add: a, Del: d, Known: true} }
	return pView{Source: "demo", Trunk: "main", Remote: "origin", TrunkBehind: 3, Rows: []pRow{
		{PR: "#13", Branch: "billing-ui", Owner: "bob", State: "remote-only", Choice: "take remote", DiffNow: s(4, 120, 8)},
		{PR: "#11", Branch: "billing-api", Owner: "alice", State: "diverged", Edited: 1, LO: 1, RO: 2, Choice: "decide", DiffNow: s(6, 210, 40), DiffAfter: s(6, 230, 41)},
		{PR: "#10", Branch: "billing-model", Owner: "alice", State: "behind", RO: 2, Rebased: true, Choice: "take remote", DiffNow: s(3, 80, 12)},
		{PR: "#9", Branch: "billing-schema", Owner: "you", Mine: true, State: "restacked", Choice: "take remote", DiffNow: s(2, 30, 0)},
		{PR: "#8", Branch: "auth-refactor", Owner: "you", Mine: true, Current: true, State: "ahead", LO: 1, Choice: "keep local", DiffNow: s(3, 10, 2), DiffAfter: s(4, 18, 2)},
		{PR: "#7", Branch: "auth-config", Owner: "you", Mine: true, State: "in sync", Choice: "no change", DiffNow: s(1, 4, 1)},
		{PR: "#6", Branch: "auth-base", Owner: "you", Mine: true, State: "merged", Prunable: true, Choice: "no change", DiffNow: s(5, 60, 20)},
	}}
}

func (a *App) liveView() pView {
	me, _ := exec.Command("gh", "api", "user", "-q", ".login").Output()
	login := strings.TrimSpace(string(me))
	cur, _ := a.Git.Run("branch", "--show-current")
	v := pView{Source: "live", Trunk: a.trunk, Remote: a.remote}
	if a.lt != "" {
		v.TrunkBehind = a.Git.Count(a.lt + ".." + a.rt)
	}
	for i := len(a.layers) - 1; i >= 0; i-- {
		ly := a.layers[i]
		r := pRow{Branch: ly.Name, Owner: ly.PRAuth, Current: ly.Name == cur, DiffNow: ly.PR,
			LO: ly.LO, RO: ly.RO, Edited: ly.Mod}
		if ly.PRNum != "" {
			r.PR = "#" + ly.PRNum
		}
		r.Mine = login != "" && ly.PRAuth == login
		switch ly.Cls {
		case "local-commits":
			r.State, r.Rebased = "ahead", true
		case "remote-commits":
			r.State, r.Rebased = "behind", true
		case "in-sync":
			r.State = "in sync"
		default:
			r.State = ly.Cls
		}
		r.Prunable = ly.Cls == "merged" && ly.L != ""
		switch {
		case ly.Src == "ask":
			r.Choice = "decide"
		case ly.Src == "remote", ly.Src == "same" && ly.Cls == "restacked":
			r.Choice = "take remote"
		case ly.Src == "local" && ly.L != ly.R:
			r.Choice = "keep local"
		default:
			r.Choice = "no change"
		}
		if ly.Cls != "merged" && ly.L != "" && ly.L != ly.R {
			r.DiffAfter = a.Git.PRStat(a.pushedParent(i), ly.L)
		}
		v.Rows = append(v.Rows, r)
	}
	return v
}

// ---------- shared words, glyphs, colours (terminal's 16 ANSI colours) ----------

var (
	cGreen   = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	cYellow  = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	cRed     = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true)
	cCyan    = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	cMagenta = lipgloss.NewStyle().Foreground(lipgloss.Color("5"))
	cDim     = lipgloss.NewStyle().Faint(true)
	cBold    = lipgloss.NewStyle().Bold(true)
)

func plural(n int, w string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", w)
	}
	return fmt.Sprintf("%d %ss", n, w)
}

func (r pRow) words() string {
	reb := ""
	if r.Rebased {
		reb = ", rebased"
	}
	switch r.State {
	case "ahead":
		return plural(r.LO, "local commit") + reb
	case "behind":
		return plural(r.RO, "remote commit") + reb
	case "restacked":
		return "restacked, same changes"
	case "diverged":
		return fmt.Sprintf("diverged: %d edited, +%d local, +%d remote", r.Edited, r.LO, r.RO)
	case "new":
		return "new, not on remote"
	case "remote-only":
		return "remote-only, not pulled"
	case "merged":
		if r.Prunable {
			return "merged, prunable"
		}
		return "merged"
	}
	return r.State
}

func (r pRow) glyph() string {
	switch r.State {
	case "in sync":
		return cGreen.Render("✓")
	case "ahead":
		return cCyan.Render("↑")
	case "behind":
		return cYellow.Render("↓")
	case "restacked":
		return cYellow.Render("↻")
	case "diverged":
		return cRed.Render("⇅")
	case "new":
		return cCyan.Render("+")
	case "remote-only":
		return cYellow.Render("⇣")
	case "missing":
		return cRed.Render("?")
	case "merged":
		return cDim.Render("●")
	}
	return " "
}

func (r pRow) next() string {
	switch {
	case r.Choice == "decide":
		return cRed.Render("decide")
	case r.Choice == "take remote":
		return cYellow.Render("pull")
	case r.Choice == "keep local" && r.State != "in sync":
		return cCyan.Render("push")
	case r.Prunable:
		return cDim.Render("prune")
	}
	return ""
}

func (r pRow) owner() string {
	if r.Mine {
		return cDim.Render("@me")
	}
	if r.Owner == "" {
		return ""
	}
	return cMagenta.Render("@" + r.Owner)
}

func (r pRow) diff() string {
	if !r.DiffNow.Known && r.DiffAfter.Files == 0 {
		return ""
	}
	if r.DiffAfter.Files == 0 && r.DiffAfter.Add == 0 {
		return cDim.Render(r.DiffNow.String())
	}
	return cDim.Render(r.DiffNow.String()+" → ") + r.DiffAfter.String()
}

func (r pRow) branch() string {
	if r.Current {
		return cBold.Render(r.Branch) + cDim.Render(" (here)")
	}
	if r.State == "merged" {
		return cDim.Render(r.Branch)
	}
	return r.Branch
}

func pad(s string, w int) string {
	if n := lipgloss.Width(s); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
}

func (v pView) nextCmd() string {
	var decide []string
	pull, push, prune := false, false, false
	for _, r := range v.Rows {
		switch {
		case r.Choice == "decide":
			decide = append(decide, r.Branch)
		case r.Choice == "take remote":
			pull = true
		case r.Choice == "keep local" && r.State != "in sync":
			push = true
		}
		prune = prune || r.Prunable
	}
	var s string
	switch {
	case len(decide) > 0:
		s = fmt.Sprintf("gh stackx pull --keep %s  or  --take %s", decide[0], decide[0])
	case pull:
		s = "gh stackx pull"
	case push:
		s = "gh stackx push"
	default:
		s = "nothing to do: local matches the remote"
	}
	if prune {
		s += cDim.Render("   (then gh stackx prune)")
	}
	return s
}

func (v pView) header() string {
	t := fmt.Sprintf("%s on %s", cBold.Render(v.Trunk), v.Remote)
	if v.TrunkBehind > 0 {
		t += cYellow.Render(fmt.Sprintf(" · local %s is %d behind", v.Trunk, v.TrunkBehind))
	}
	return t
}

// ---------- variant A: tree (spec 2.4) ----------

func variantTree(v pView) string {
	var b strings.Builder
	wb := 0
	for _, r := range v.Rows {
		wb = max(wb, lipgloss.Width(r.branch()))
	}
	for i, r := range v.Rows {
		fmt.Fprintf(&b, "  %s %s %s %s %s %s %s\n",
			r.glyph(), pad(cDim.Render(r.PR), 4), pad(r.branch(), wb), pad(r.words(), 44),
			pad(r.next(), 7), pad(r.diff(), 26), r.owner())
		if i < len(v.Rows)-1 {
			b.WriteString(cDim.Render("  │") + "\n")
		}
	}
	b.WriteString(cDim.Render("  └ ") + v.header() + "\n\n")
	b.WriteString(cBold.Render("Next: ") + v.nextCmd() + "\n")
	return b.String()
}

// ---------- variant B: grouped by what happens next ----------

func variantGrouped(v pView) string {
	groups := []struct {
		title string
		match func(pRow) bool
	}{
		{"You decide", func(r pRow) bool { return r.Choice == "decide" }},
		{"Pull takes the remote", func(r pRow) bool { return r.Choice == "take remote" }},
		{"Push sends local", func(r pRow) bool { return r.Choice == "keep local" && r.State != "in sync" }},
		{"In sync", func(r pRow) bool { return r.State == "in sync" }},
		{"Merged", func(r pRow) bool { return r.State == "merged" }},
	}
	var b strings.Builder
	b.WriteString(v.header() + "\n")
	for _, g := range groups {
		var rows []pRow
		for _, r := range v.Rows {
			if g.match(r) {
				rows = append(rows, r)
			}
		}
		if len(rows) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n%s %s\n", cBold.Render(g.title), cDim.Render(fmt.Sprintf("(%d)", len(rows))))
		for _, r := range rows {
			fmt.Fprintf(&b, "  %s %s %s %s  %s\n", r.glyph(), pad(r.branch(), 22), pad(cDim.Render(r.PR), 4), pad(r.words(), 44), r.owner())
			if r.Choice == "decide" {
				b.WriteString(cDim.Render("      keep local: --keep "+r.Branch+"   take remote: --take "+r.Branch) + "\n")
			}
		}
	}
	b.WriteString("\n" + cBold.Render("→ ") + v.nextCmd() + "\n")
	return b.String()
}

// ---------- variant C: local | remote lanes ----------

func variantLanes(v pView) string {
	var b strings.Builder
	b.WriteString(v.header() + "\n\n")
	fmt.Fprintf(&b, "  %s %s %s %s\n", pad("", 24), pad(cBold.Render("local"), 16), pad("", 5), cBold.Render(v.Remote))
	cnt := func(n int, rebased bool) string {
		if n == 0 {
			return cDim.Render("·")
		}
		s := fmt.Sprintf("+%d", n)
		if rebased {
			s += " ↻"
		}
		return s
	}
	for _, r := range v.Rows {
		var l, arrow, rt string
		switch r.State {
		case "in sync":
			l, arrow, rt = cGreen.Render("═══════"), cGreen.Render(" ═══ "), cGreen.Render("═══════ same")
		case "ahead":
			l, arrow, rt = cCyan.Render(cnt(r.LO, r.Rebased)), cCyan.Render("  ━▶ "), cDim.Render("·")
		case "behind":
			l, arrow, rt = cDim.Render("·"), cYellow.Render(" ◀━  "), cYellow.Render(cnt(r.RO, r.Rebased))
		case "restacked":
			l, arrow, rt = cYellow.Render("old base"), cYellow.Render(" ◀━  "), cYellow.Render("new base, same changes")
		case "diverged":
			l, arrow, rt = cRed.Render(fmt.Sprintf("+%d ✎%d", r.LO, r.Edited)), cRed.Render(" ◀━▶ "), cRed.Render(fmt.Sprintf("+%d ✎%d", r.RO, r.Edited))
		case "new":
			l, arrow, rt = cCyan.Render("branch"), cCyan.Render("  ━▶ "), cDim.Render("none")
		case "remote-only":
			l, arrow, rt = cDim.Render("none"), cYellow.Render(" ◀━  "), cYellow.Render("branch")
		case "merged":
			l, arrow, rt = cDim.Render("merged into "+v.Trunk), "", ""
			if r.Prunable {
				l += cDim.Render(", prunable")
			}
		}
		fmt.Fprintf(&b, "  %s %s %s %s %s %s  %s\n", r.glyph(), pad(r.branch(), 22), pad(l, 16), pad(arrow, 5), pad(rt, 24), pad(r.next(), 7), r.owner())
	}
	b.WriteString(cDim.Render("\n  ━▶ push   ◀━ pull   ◀━▶ you decide   ↻ rebased   ✎ edited\n"))
	b.WriteString("\n" + cBold.Render("Next: ") + v.nextCmd() + "\n")
	return b.String()
}

// ---------- variant D: verdict first, cards only for layers that need you ----------

func variantCards(v pView) string {
	var b strings.Builder
	n := map[string]int{}
	var quiet []string
	for _, r := range v.Rows {
		switch {
		case r.Choice == "decide":
			n["decide"]++
		case r.Choice == "take remote":
			n["pull"]++
		case r.Choice == "keep local" && r.State != "in sync":
			n["push"]++
		}
	}
	verdict := cGreen.Render("In sync.")
	if n["decide"]+n["pull"] > 0 {
		verdict = cYellow.Render("Out of sync.")
	} else if n["push"] > 0 {
		verdict = cCyan.Render("Ahead of the remote.")
	}
	var parts []string
	if n["pull"] > 0 {
		parts = append(parts, fmt.Sprintf("%d to pull", n["pull"]))
	}
	if n["decide"] > 0 {
		parts = append(parts, cRed.Render(fmt.Sprintf("%d to decide", n["decide"])))
	}
	if n["push"] > 0 {
		parts = append(parts, fmt.Sprintf("%d to push", n["push"]))
	}
	fmt.Fprintf(&b, "%s %s   %s\n\n", cBold.Render(verdict), strings.Join(parts, ", "), cDim.Render(fmt.Sprintf("%d layers · %s", len(v.Rows), v.header())))
	card := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("8")).Padding(0, 1).Width(76)
	for _, r := range v.Rows {
		if r.State == "in sync" || r.State == "merged" {
			q := r.glyph() + " " + r.Branch
			if r.Prunable {
				q += cDim.Render(" (prunable)")
			}
			quiet = append(quiet, q)
			continue
		}
		title := cBold.Render(r.Branch) + " " + cDim.Render(r.PR)
		if o := r.owner(); o != "" {
			title += " · " + o
		}
		if r.Current {
			title += cDim.Render(" (here)")
		}
		body := r.glyph() + " " + r.words()
		if d := r.diff(); d != "" {
			body += "\n" + cDim.Render("PR diff ") + d
		}
		switch r.Choice {
		case "decide":
			body += "\n" + cRed.Render("decide: ") + "--keep " + r.Branch + " or --take " + r.Branch
		case "take remote":
			body += "\n" + cYellow.Render("pull takes the remote")
		case "keep local":
			body += "\n" + cCyan.Render("push sends local")
		}
		b.WriteString(card.Render(title+"\n"+body) + "\n")
	}
	if len(quiet) > 0 {
		b.WriteString("  " + strings.Join(quiet, cDim.Render("   ")) + "\n")
	}
	b.WriteString("\n" + cBold.Render("Next: ") + v.nextCmd() + "\n")
	return b.String()
}

// ---------- variant E: D's cards, grouped like B, diff spelled out ----------

func words(st Stat) string {
	f := "files"
	if st.Files == 1 {
		f = "file"
	}
	return fmt.Sprintf("%d %s, %s %s", st.Files, f, cGreen.Render(fmt.Sprintf("+%d", st.Add)), cRed.UnsetBold().Render(fmt.Sprintf("−%d", st.Del)))
}

func variantGroupedCards(v pView) string {
	var b strings.Builder
	n := map[string]int{}
	for _, r := range v.Rows {
		switch {
		case r.Choice == "decide":
			n["decide"]++
		case r.Choice == "take remote":
			n["pull"]++
		case r.Choice == "keep local" && r.State != "in sync":
			n["push"]++
		}
	}
	verdict := cGreen.Render("In sync.")
	if n["decide"]+n["pull"] > 0 {
		verdict = cYellow.Render("Out of sync.")
	} else if n["push"] > 0 {
		verdict = cCyan.Render("Ahead of the remote.")
	}
	fmt.Fprintf(&b, "%s   %s\n", cBold.Render(verdict), cDim.Render(fmt.Sprintf("%d layers · %s", len(v.Rows), v.header())))
	card := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("8")).Padding(0, 1).Width(76)
	groups := []struct {
		title string
		style lipgloss.Style
		match func(pRow) bool
	}{
		{"You decide", cRed, func(r pRow) bool { return r.Choice == "decide" }},
		{"Pull takes the remote", cYellow, func(r pRow) bool { return r.Choice == "take remote" }},
		{"Push sends local", cCyan, func(r pRow) bool { return r.Choice == "keep local" && r.State != "in sync" }},
	}
	for _, g := range groups {
		var cards []string
		for _, r := range v.Rows {
			if !g.match(r) {
				continue
			}
			title := cBold.Render(r.Branch) + " " + cDim.Render(r.PR)
			if o := r.owner(); o != "" {
				title += " · " + o
			}
			if r.Current {
				title += cDim.Render(" (here)")
			}
			body := r.glyph() + " " + r.words()
			if r.DiffNow.Known {
				body += "\n" + cDim.Render("PR diff: ") + words(r.DiffNow)
				if r.DiffAfter.Files > 0 || r.DiffAfter.Add > 0 {
					body += cDim.Render("  → after push: ") + words(r.DiffAfter)
				}
			}
			if r.Choice == "decide" {
				body += "\n" + "keep local: " + cBold.Render("--keep "+r.Branch) + "   take remote: " + cBold.Render("--take "+r.Branch)
			}
			cards = append(cards, card.Render(title+"\n"+body))
		}
		if len(cards) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n%s %s\n%s\n", g.style.Render(g.title), cDim.Render(fmt.Sprintf("(%d)", len(cards))), strings.Join(cards, "\n"))
	}
	var quiet []string
	for _, r := range v.Rows {
		if r.State == "in sync" || r.State == "merged" {
			q := r.glyph() + " " + r.Branch
			if r.Prunable {
				q += cDim.Render(" (merged, prunable)")
			}
			quiet = append(quiet, q)
		}
	}
	if len(quiet) > 0 {
		b.WriteString("\n" + cDim.Render("Nothing to do  ") + strings.Join(quiet, cDim.Render("   ")) + "\n")
	}
	b.WriteString("\n" + cBold.Render("Next: ") + v.nextCmd() + "\n")
	return b.String()
}

// ---------- switcher ----------

var protoVariants = []struct {
	name string
	fn   func(pView) string
}{
	{"Tree", variantTree},
	{"Grouped by next step", variantGrouped},
	{"Local | remote lanes", variantLanes},
	{"Verdict + cards", variantCards},
	{"Grouped cards (D + B)", variantGroupedCards},
}

func (a *App) protoStatus(demo bool) error {
	var live *pView
	getLive := func() pView {
		if live == nil {
			lv := a.liveView()
			live = &lv
		}
		return *live
	}
	view := func() pView {
		if demo {
			return demoView()
		}
		return getLive()
	}
	fd := int(os.Stdout.Fd())
	if !term.IsTerminal(fd) || !term.IsTerminal(int(os.Stdin.Fd())) {
		for i, pv := range protoVariants {
			fmt.Printf("===== %c: %s (%s data) =====\n%s\n", 'A'+i, pv.name, view().Source, pv.fn(view()))
		}
		return nil
	}
	old, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		return err
	}
	defer term.Restore(int(os.Stdin.Fd()), old)
	bar := lipgloss.NewStyle().Reverse(true).Padding(0, 2)
	i := 0
	buf := make([]byte, 3)
	for {
		v := view()
		out := protoVariants[i].fn(v)
		label := fmt.Sprintf("◀  %c (%s) · %s data  ▶", 'A'+i, protoVariants[i].name, v.Source)
		out += "\n\n" + bar.Render(label) + cDim.Render("   ←/→ or 1-5 switch · d live/demo · q quit")
		fmt.Print("\033[H\033[2J" + strings.ReplaceAll(out, "\n", "\r\n"))
		n, _ := os.Stdin.Read(buf)
		k := string(buf[:n])
		switch {
		case k == "q" || k == "\x03":
			fmt.Print("\r\n")
			return nil
		case k == "\x1b[C" || k == "l":
			i = (i + 1) % len(protoVariants)
		case k == "\x1b[D" || k == "h":
			i = (i + len(protoVariants) - 1) % len(protoVariants)
		case k >= "1" && k <= "5":
			i = int(k[0] - '1')
		case k == "d":
			demo = !demo
		}
	}
}
