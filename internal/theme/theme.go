// Package theme holds every style stackx prints with; nothing else names a
// colour (spec 2.3, D3). Colours are the terminal's own 16 ANSI colours, so
// output follows each person's terminal theme: no hex values, no light/dark
// detection. Every state also has a glyph and a word, so meaning never rests on
// colour alone. Without a terminal, or with NO_COLOR, output is plain: the same
// layout with no escape codes (D4).
package theme

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// Mode is how a theme renders: with colour, or plain.
type Mode int

const (
	Plain Mode = iota
	Color
)

func (m Mode) String() string {
	if m == Color {
		return "color"
	}
	return "plain"
}

// Detect picks the mode for an output: colour only on a terminal, and never
// with NO_COLOR or on a dumb terminal.
func Detect(isTTY bool, getenv func(string) string) Mode {
	if !isTTY || NoColor(getenv) || getenv("TERM") == "dumb" {
		return Plain
	}
	return Color
}

// NoColor reports whether the user asked for no colour anywhere: NO_COLOR set
// to anything (no-color.org). It holds for the programs stackx runs too; git
// ignores NO_COLOR, so where git writes to the terminal stackx turns its
// colours off.
func NoColor(getenv func(string) string) bool { return getenv("NO_COLOR") != "" }

// Theme renders text for one output. Its styles are named for what they mean,
// never for their colour, so callers can't pick a colour.
type Theme struct {
	Mode Mode
	// Live is true on a terminal: a line can be rewritten in place, as progress
	// does to tick a step to done. Elsewhere each line is printed once.
	Live bool

	Ok       Style // in sync, done
	Push     Style // local's side: ahead, new, push sends local
	Pull     Style // the remote's side: behind, restacked, remote-only, pull takes the remote
	Decide   Style // needs you: diverged, missing, decide, blocks
	Teammate Style // another PR owner's login
	Muted    Style // secondary facts: @me, PR numbers, "(here)", unchanged diffs
	Strong   Style // branch names, flags to type (a verdict is its side's style, Bold)
	Added    Style // lines added in a diff
	Removed  Style // lines removed in a diff

	card lipgloss.Style
}

// Style renders text in one of the theme's styles.
type Style struct {
	s     lipgloss.Style
	plain bool
}

// Render returns text in this style. It changes colour, never text: plain mode
// returns text as it is, and colour mode styles each line on its own, so
// lipgloss doesn't expand tabs, drop "\r" or pad lines to one width.
func (s Style) Render(text string) string {
	if s.plain {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		cr := strings.HasSuffix(l, "\r")
		l = strings.TrimSuffix(l, "\r")
		if l != "" {
			l = s.s.Render(l)
		}
		if cr {
			l += "\r"
		}
		lines[i] = l
	}
	return strings.Join(lines, "\n")
}

// ForMode returns the theme for a mode.
func ForMode(m Mode) *Theme {
	r := lipgloss.NewRenderer(io.Discard)
	r.SetColorProfile(termenv.Ascii)
	if m == Color {
		r.SetColorProfile(termenv.ANSI)
	}
	plain := m != Color
	st := func(l lipgloss.Style) Style { return Style{l.TabWidth(lipgloss.NoTabConversion), plain} }
	fg := func(n int) lipgloss.Style { return r.NewStyle().Foreground(ansi(n)) }
	return &Theme{
		Mode:     m,
		Ok:       st(fg(2)),
		Push:     st(fg(6)),
		Pull:     st(fg(3)),
		Decide:   st(fg(1).Bold(true)),
		Teammate: st(fg(5)),
		Muted:    st(r.NewStyle().Faint(true)),
		Strong:   st(r.NewStyle().Bold(true)),
		Added:    st(fg(2)),
		Removed:  st(fg(1)),
		card:     r.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ansi(8)).Padding(0, 1),
	}
}

// ansi is one of the terminal's 16 colours, by index (D3): it can't be a hex
// value, and an index past 15 is a programming error.
func ansi(n int) lipgloss.Color {
	if n < 0 || n > 15 {
		panic(fmt.Sprintf("theme: colour %d is not one of the 16 ANSI colours", n))
	}
	return lipgloss.Color(strconv.Itoa(n))
}

// Bold is the style in bold as well, such as a verdict in its side's colour.
func (s Style) Bold() Style { return Style{s.s.Bold(true), s.plain} }

// Card draws body in a rounded box. Plain mode keeps the border.
func (t *Theme) Card(body string) string { return t.Cards(body)[0] }

// Cards draws each body in a rounded box, every box as wide as the widest
// body, so a column of cards lines up. Plain mode keeps the borders.
func (t *Theme) Cards(bodies ...string) []string {
	w := 0
	for _, b := range bodies {
		w = max(w, lipgloss.Width(b))
	}
	st := t.card.Width(w + t.card.GetHorizontalPadding())
	out := make([]string, len(bodies))
	for i, b := range bodies {
		out[i] = st.Render(b)
	}
	return out
}

// For returns the theme for an output: colour on a terminal, plain otherwise
// (a pipe, a file, a buffer) or with NO_COLOR set.
func For(w io.Writer) *Theme {
	f, ok := w.(*os.File)
	tty := ok && isTerminal(f)
	m := Detect(tty, os.Getenv)
	if m == Color {
		// A Windows console shows escape codes as text until virtual terminal
		// processing is on; elsewhere this does nothing. If it can't be turned on,
		// print plain rather than garbage.
		if _, err := termenv.EnableVirtualTerminalProcessing(termenv.NewOutput(f)); err != nil {
			m = Plain
		}
	}
	t := ForMode(m)
	t.Live = tty
	return t
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
