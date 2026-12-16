package theme

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func env(kv ...string) func(string) string {
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return func(k string) string { return m[k] }
}

func TestDetect(t *testing.T) {
	cases := []struct {
		name   string
		tty    bool
		getenv func(string) string
		want   Mode
	}{
		{"terminal", true, env("TERM", "xterm-256color"), Color},
		{"pipe", false, env("TERM", "xterm-256color"), Plain},
		{"NO_COLOR on a terminal", true, env("TERM", "xterm-256color", "NO_COLOR", "1"), Plain},
		{"empty NO_COLOR is unset (no-color.org)", true, env("TERM", "xterm", "NO_COLOR", ""), Color},
		{"dumb terminal", true, env("TERM", "dumb"), Plain},
	}
	for _, c := range cases {
		if got := Detect(c.tty, c.getenv); got != c.want {
			t.Errorf("%s: Detect = %v, want %v", c.name, got, c.want)
		}
	}
}

// rendered is everything a theme can print, for checks that apply to all of it.
func rendered(th *Theme) map[string]string {
	out := map[string]string{"card": th.Card("body\nline two")}
	for name, st := range map[string]Style{
		"ok": th.Ok, "push": th.Push, "pull": th.Pull, "decide": th.Decide, "teammate": th.Teammate,
		"muted": th.Muted, "strong": th.Strong, "added": th.Added, "removed": th.Removed,
	} {
		out[name] = st.Render("text")
	}
	for _, s := range States {
		out["glyph "+th.Word(s)] = th.Glyph(s)
	}
	for _, s := range Steps {
		out["mark "+strconv.Itoa(int(s))] = th.Mark(s)
	}
	return out
}

func TestPlainHasNoEscapeCodes(t *testing.T) {
	th := ForMode(Plain)
	for name, s := range rendered(th) {
		if strings.Contains(s, "\x1b") {
			t.Errorf("plain %s: %q has an escape code", name, s)
		}
	}
	if got := th.Push.Render("text"); got != "text" {
		t.Errorf("plain style changed its text: %q", got)
	}
	if card := th.Card("body"); !strings.Contains(card, "╭") || !strings.Contains(card, "body") {
		t.Errorf("plain card lost its border or body:\n%s", card)
	}
}

var sgr = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

func TestColorUsesOnlyTheSixteenANSIColours(t *testing.T) {
	th := ForMode(Color)
	if got := th.Push.Render("text"); !sgr.MatchString(got) {
		t.Fatalf("colour mode rendered no colour: %q", got)
	}
	for name, s := range rendered(th) {
		for _, m := range sgr.FindAllStringSubmatch(s, -1) {
			for _, p := range strings.Split(m[1], ";") {
				n, _ := strconv.Atoi(p) // "" is 0, a reset
				ansi16 := n >= 30 && n <= 37 || n >= 90 && n <= 97 || n >= 40 && n <= 47 || n >= 100 && n <= 107
				attr := n <= 2 || n == 22 || n == 39 || n == 49
				if !ansi16 && !attr {
					t.Errorf("colour %s: %q uses SGR %d, outside the 16 ANSI colours", name, s, n)
				}
			}
		}
	}
}

func TestEveryStateHasAGlyphAndAWord(t *testing.T) {
	th := ForMode(Plain)
	// The states of GLOSSARY.md, in its order, with the prototype's glyphs (#6).
	want := []struct{ word, glyph string }{
		{"in sync", "✓"}, {"ahead", "↑"}, {"behind", "↓"}, {"restacked", "↻"}, {"diverged", "⇅"},
		{"new", "+"}, {"remote-only", "⇣"}, {"missing", "?"}, {"merged", "●"},
	}
	if len(States) != len(want) {
		t.Fatalf("%d states, want the glossary's %d", len(States), len(want))
	}
	words, glyphs := map[string]bool{}, map[string]bool{}
	for i, s := range States {
		w, g := th.Word(s), th.Glyph(s)
		if w != want[i].word || g != want[i].glyph {
			t.Errorf("state %d: %q %q, want %q %q", i, g, w, want[i].glyph, want[i].word)
		}
		if words[w] || glyphs[g] {
			t.Errorf("state %q shares its glyph or word with another state", w)
		}
		words[w], glyphs[g] = true, true
	}
}

func TestForAWriterThatIsNotATerminal(t *testing.T) {
	if m := For(&bytes.Buffer{}).Mode; m != Plain {
		t.Errorf("For(buffer) = %v, want plain", m)
	}
}

// Styles change colour, never text: tabs, "\r\n" and trailing newlines survive
// in both modes (with the escape codes removed, in colour).
func TestStylesKeepTheTextAsItIs(t *testing.T) {
	texts := []string{"tab\there", "+x\r\ny", "-a  \n", "two\nlines of\ndifferent width", "", "\n"}
	for _, m := range []Mode{Plain, Color} {
		th := ForMode(m)
		for _, s := range []Style{th.Push, th.Decide, th.Muted, th.Added, th.Removed} {
			for _, text := range texts {
				if got := sgr.ReplaceAllString(s.Render(text), ""); got != text {
					t.Errorf("%v: Render(%q) = %q", m, text, got)
				}
			}
		}
	}
}

// A step of work (one of pull's replays) is marked running, done or failed,
// each with its own glyph, so the mark never rests on colour alone.
func TestEveryStepHasItsOwnMark(t *testing.T) {
	th := ForMode(Plain)
	want := map[Step]string{Running: "○", Done: "✓", Failed: "✗"}
	if len(Steps) != len(want) {
		t.Fatalf("%d steps, want %d", len(Steps), len(want))
	}
	for _, s := range Steps {
		if got := th.Mark(s); got != want[s] {
			t.Errorf("step %d: mark %q, want %q", s, got, want[s])
		}
	}
}

// Only a terminal is live: a line on it can be rewritten in place, so progress
// can tick a line to done. A pipe or a file gets each line once.
func TestOnlyATerminalIsLive(t *testing.T) {
	if For(&bytes.Buffer{}).Live {
		t.Error("For(buffer) is live")
	}
	for _, m := range []Mode{Plain, Color} {
		if ForMode(m).Live {
			t.Errorf("ForMode(%v) is live; only For(a terminal) is", m)
		}
	}
}
