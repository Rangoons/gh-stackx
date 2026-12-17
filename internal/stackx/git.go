package stackx

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/Rangoons/gh-stackx/internal/theme"
)

// Git runs git commands in one directory.
type Git struct {
	Dir string
}

// Run returns stdout without its trailing newline. The error carries stderr.
func (g *Git) Run(args ...string) (string, error) {
	return g.RunInput("", args...)
}

// RunInput is Run with stdin.
func (g *Git) RunInput(stdin string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = g.Dir
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	s := strings.TrimRight(out.String(), "\n")
	if err != nil {
		return s, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return s, nil
}

// Combined runs git with extra env and returns stdout and stderr together.
func (g *Git) Combined(env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = g.Dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// gitNoColor is git push's colours off: git ignores NO_COLOR, and push doesn't
// read color.ui, so each setting it colours by is named.
var gitNoColor = []string{"-c", "color.push=never", "-c", "color.transport=never", "-c", "color.remote=never", "-c", "color.advice=never"}

// Passthrough runs git with the user's terminal attached, its stdout going to
// stdout, and returns its exit code. With NO_COLOR set, git prints no colour.
func (g *Git) Passthrough(stdout io.Writer, args ...string) int {
	if theme.NoColor(os.Getenv) {
		args = append(append([]string(nil), gitNoColor...), args...)
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = g.Dir
	cmd.Stdin = os.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		return 1
	}
	return 0
}

// Rev resolves a commit, or returns "".
func (g *Git) Rev(spec string) string {
	s, err := g.Run("rev-parse", "-q", "--verify", spec+"^{commit}")
	if err != nil {
		return ""
	}
	return s
}

// Anc reports whether a is an ancestor of b.
func (g *Git) Anc(a, b string) bool {
	_, err := g.Run("merge-base", "--is-ancestor", a, b)
	return err == nil
}

// MergeBase returns the merge-base of a and b, or "".
func (g *Git) MergeBase(a, b string) string {
	s, err := g.Run("merge-base", a, b)
	if err != nil {
		return ""
	}
	return s
}

// Count returns git rev-list --count for a range.
func (g *Git) Count(rng string) int {
	s, err := g.Run("rev-list", "--count", rng)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(s)
	return n
}

// RDCounts compares two layers commit by commit with git range-diff.
// Side 1 is the remote's layer, side 2 the local one.
type RDCounts struct {
	Same, Changed, LocalOnly, RemoteOnly int
}

func (c RDCounts) Identical() bool { return c.Changed == 0 && c.LocalOnly == 0 && c.RemoteOnly == 0 }

// RangeDiff runs git range-diff rb..r lb..l. Errors count as no commits.
//
// The creation factor is raised from git's default 60 to 90: a small commit
// replayed onto a parent that changed its context lines differs from its old
// copy by about as much as it contains, and below 84 range-diff reports the
// pair as one remote-only and one local-only commit instead of one edited
// commit (#10). At 100 it pairs even two unrelated small commits as edited.
// Only the counts of a diverged layer change; = matches and Identical do not.
func (g *Git) RangeDiff(rb, r, lb, l string) RDCounts {
	out, _ := g.Run("range-diff", "--no-color", "-s", "--creation-factor=90", rb+".."+r, lb+".."+l)
	return ParseRangeDiff(out)
}

var rdIndex = regexp.MustCompile(`^([0-9]+|-):$`)

// ParseRangeDiff counts the =, !, > and < lines of `git range-diff -s` output.
func ParseRangeDiff(out string) RDCounts {
	var c RDCounts
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || !rdIndex.MatchString(f[0]) {
			continue
		}
		switch f[2] {
		case "=":
			c.Same++
		case "!":
			c.Changed++
		case ">":
			c.LocalOnly++
		case "<":
			c.RemoteOnly++
		}
	}
	return c
}

// ContentSame reports whether layer b1..t1 holds the same commits as b2..t2.
func (g *Git) ContentSame(b1, t1, b2, t2 string) bool {
	if t1 == t2 && b1 == b2 {
		return true
	}
	return g.RangeDiff(b1, t1, b2, t2).Identical()
}

// Stat is a diff size. Known is false when it could not be read.
type Stat struct {
	Files, Add, Del int
	Known           bool
}

// PRStat is the diff GitHub would show for a PR: merge-base(base, head)..head.
func (g *Git) PRStat(base, head string) Stat {
	mb := g.MergeBase(base, head)
	if mb == "" {
		return Stat{Known: true}
	}
	out, _ := g.Run("diff", "--shortstat", mb, head)
	return ParseShortstat(out)
}

// ParseShortstat reads `git diff --shortstat` output.
func ParseShortstat(out string) Stat {
	s := Stat{Known: true}
	f := strings.Fields(out)
	for i := 0; i+1 < len(f); i++ {
		n, err := strconv.Atoi(f[i])
		if err != nil {
			continue
		}
		next := f[i+1]
		switch {
		case next == "file" || next == "files":
			s.Files = n
		case strings.HasPrefix(next, "insertion"):
			s.Add = n
		case strings.HasPrefix(next, "deletion"):
			s.Del = n
		}
	}
	return s
}

// PickBase returns the latest candidate that is an ancestor of tip. Candidates
// come in priority order; a later one wins only when it descends from the pick.
func (g *Git) PickBase(tip string, cands ...string) string {
	best := ""
	for _, c := range cands {
		if c == "" || !g.Anc(c, tip) {
			continue
		}
		if best == "" || g.Anc(best, c) {
			best = c
		}
	}
	return best
}

func short(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
}
