// Package stackx is guard rails on top of `gh stack` for stacks that several
// people push to.
package stackx

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Rangoons/gh-stackx/internal/theme"
)

// ExitError ends the program with Code. An empty Msg prints nothing.
type ExitError struct {
	Code int
	Msg  string
}

func (e *ExitError) Error() string { return e.Msg }

func die(format string, a ...any) error {
	return &ExitError{Code: 1, Msg: fmt.Sprintf(format, a...)}
}

func dieCode(code int, format string, a ...any) error {
	return &ExitError{Code: code, Msg: fmt.Sprintf(format, a...)}
}

// exitQuiet ends the program with code 0 and no message.
var exitQuiet = &ExitError{Code: 0}

// Options are the command-line flags.
type Options struct {
	Remote    string
	NoFetch   bool
	Yes       bool
	DryRun    bool
	Continue  bool
	Abort     bool
	Autostash bool // pull: stash uncommitted changes first, restore them after
	Keep      []string
	Take      []string
	Allow     []string
	AllowSize []string
	BackupID  string
	JSON      bool // print one JSON object on stdout instead of the human output (docs/json.md)
}

// Layer is one branch of the stack and what stackx learned about it.
type Layer struct {
	Name    string
	Merged  bool
	Queued  bool
	PRNum   string
	PRURL   string // the PR's URL, as gh stack knows it
	RecBase string // base recorded by gh stack
	JHead   string // head recorded by gh stack

	L, R   string // local and remote tips
	Par    int    // index of the nearest unmerged layer below, or -1
	LB, RB string // where the local and remote layers start
	State  theme.State
	// Ahead or behind with the shared commits on a different base on each side,
	// so a push or pull rewrites the other side rather than adding to it.
	Rebased bool
	Mod     int // commits edited on both sides
	LO, RO  int // commits only local / only on the remote
	Src     string
	Why     string

	PR     Stat // PR diff size on GitHub now
	PRBase string
	PRAuth string

	Extra bool // only in the remote's shape: added on the remote, not pulled yet
	// The remote copy has a parent but no base on it (GLOSSARY: not on parent):
	// replaying it would start from trunk and carry lower layers' old commits.
	NotOnParent bool
}

// App holds one run's state.
type App struct {
	Opt Options
	Out io.Writer // the human output; discarded with --json
	Err io.Writer
	In  io.Reader
	Git *Git
	// Report is where --json writes the command's report (stdout).
	Report io.Writer
	// Theme styles what goes to Out. Leave it nil: styles() builds it from Out on
	// first use, plain when Out isn't a terminal or NO_COLOR is set.
	Theme *theme.Theme
	// Now is the time: when a backup is taken, and how old restore's list says
	// each one is. New sets the wall clock, or STACKX_NOW (unix seconds; tests).
	Now func() time.Time

	commonDir string
	wtGitDir  string
	statePath string

	remote    string
	trunk     string
	current   string
	layers    []*Layer
	refs      map[string]string
	rt, lt    string
	fullBases bool
	needAsk   bool
	backupID  string
	viewer    string // login gh is signed in as, from the PR query
	prsFailed bool   // the PR query failed, so owners are unknown

	prsLoaded bool // the PR query answered, so a PR missing from it has an unknown owner
	shape     remoteShape

	// For the --json report (report.go).
	command       string
	warnings      []string
	shapeLoaded   bool   // loadShape ran: a.shape is what the remote said, or unknown
	surveyed      bool   // a.layers are classified, decided and sized as the refs stand now
	stackRaw      []byte // the stack as gh stack view gave it, compacted: a pull saves it
	stackSnapshot []byte // read this instead of gh stack view (a paused pull's stack)
	pullOut       *pullReport
	pushOut       *pushReport
	pruneOut      *pruneReport
	restoreOut    *restoreReport
}

// New prepares an App for the repository at dir.
func New(dir string, opt Options) (*App, error) {
	a := &App{Opt: opt, Out: os.Stdout, Err: os.Stderr, In: os.Stdin, Git: &Git{Dir: dir}, Now: clock(os.Getenv("STACKX_NOW"))}
	if opt.JSON {
		// stdout carries only the report. Every base is placed, as pull places
		// them, so the report has both sides' bases for in-sync layers too.
		a.Out, a.Report, a.fullBases = io.Discard, os.Stdout, true
	}
	if _, err := a.Git.Run("rev-parse", "--git-dir"); err != nil {
		return nil, die("not in a git repository")
	}
	cd, err := a.Git.Run("rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return nil, die("%v", err)
	}
	gd, err := a.Git.Run("rev-parse", "--path-format=absolute", "--git-dir")
	if err != nil {
		return nil, die("%v", err)
	}
	a.commonDir, a.wtGitDir = cd, gd
	sd := filepath.Join(cd, "stackx")
	if err := os.MkdirAll(sd, 0o755); err != nil {
		return nil, die("%v", err)
	}
	a.statePath = filepath.Join(sd, "pull-state")
	a.backupID = opt.BackupID
	return a, nil
}

// clock is the wall clock, or with STACKX_NOW set (unix seconds), that moment:
// a test hook, so backups are dated by the tests' clock and their ages repeat.
func clock(env string) func() time.Time {
	if s, err := strconv.ParseInt(env, 10, 64); err == nil {
		return func() time.Time { return time.Unix(s, 0) }
	}
	return time.Now
}

// now is the time, from a.Now when set, else the wall clock; a test may build
// an App without New and set Now directly. STACKX_NOW is read only in New.
func (a *App) now() time.Time {
	if a.Now == nil {
		return time.Now()
	}
	return a.Now()
}

func (a *App) printf(format string, args ...any) { fmt.Fprintf(a.Out, format, args...) }
func (a *App) println(args ...any)               { fmt.Fprintln(a.Out, args...) }

// warn prints a warning on stderr; with --json it goes in the report instead.
func (a *App) warn(format string, args ...any) {
	w := fmt.Sprintf(format, args...)
	a.warnings = append(a.warnings, w)
	if !a.Opt.JSON {
		fmt.Fprintf(a.Err, "warning: %s\n", w)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (a *App) rebaseInProgress() bool {
	for _, d := range []string{"rebase-merge", "rebase-apply"} {
		if fi, err := os.Stat(filepath.Join(a.wtGitDir, d)); err == nil && fi.IsDir() {
			return true
		}
	}
	return false
}

// dirty reports uncommitted changes to tracked files, staged or not.
func (a *App) dirty() bool {
	if _, err := a.Git.Run("diff", "--quiet"); err != nil {
		return true
	}
	_, err := a.Git.Run("diff", "--cached", "--quiet")
	return err != nil
}

func (a *App) requireClean() error {
	if a.dirty() {
		return die("uncommitted changes; commit or stash them first")
	}
	return nil
}

func (a *App) resolveRemote() error {
	if a.Opt.Remote != "" {
		a.remote = a.Opt.Remote
		return nil
	}
	if r, _ := a.Git.Run("config", "--get", "remote.pushDefault"); r != "" {
		a.remote = r
		return nil
	}
	rs, _ := a.Git.Run("remote")
	if rs == "" {
		return die("no git remote")
	}
	if strings.Contains(rs, "\n") {
		return die("several remotes; pass --remote <name> or set remote.pushDefault")
	}
	a.remote = rs
	return nil
}

func (a *App) fetch() error {
	if a.Opt.NoFetch {
		return nil
	}
	if _, err := a.Git.Run("fetch", "--quiet", a.remote); err != nil {
		return die("git fetch %s failed", a.remote)
	}
	return nil
}

// styles is the theme for Out, built from Out the first time it is needed, so
// an App whose Out is a buffer (as in tests) renders plain.
func (a *App) styles() *theme.Theme {
	if a.Theme == nil {
		a.Theme = theme.For(a.Out)
	}
	return a.Theme
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// confirm asks on a terminal. Without --yes and without a terminal it stops the
// program, saying what --yes would do. --json never asks: without --yes the
// report is the plan.
func (a *App) confirm(question, what string) error {
	if a.Opt.Yes {
		return nil
	}
	if !a.Opt.JSON && isTerminal(os.Stdin) && isTerminal(os.Stdout) {
		a.printf("%s [y/N] ", question)
		ans, _ := bufio.NewReader(a.In).ReadString('\n')
		switch strings.TrimSpace(ans) {
		case "y", "Y", "yes", "YES":
			return nil
		}
		a.println("Nothing changed.")
		return exitQuiet
	}
	a.printf("Not a terminal, so nothing changed. Re-run with --yes to %s.\n", what)
	return exitQuiet
}

// ---------------------------------------------------------------- stack model

type stackJSON struct {
	Trunk    string `json:"trunk"`
	Branches []struct {
		Name     string `json:"name"`
		IsMerged bool   `json:"isMerged"`
		IsQueued bool   `json:"isQueued"`
		Base     string `json:"base"`
		Head     string `json:"head"`
		PR       *struct {
			Number int    `json:"number"`
			URL    string `json:"url"`
		} `json:"pr"`
	} `json:"branches"`
}

func (a *App) loadStack() error {
	var data []byte
	if a.stackSnapshot != nil {
		data = a.stackSnapshot
	} else if p := os.Getenv("STACKX_STACK_JSON"); p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			return die("%v", err)
		}
		data = b
	} else {
		cmd := exec.Command("gh", "stack", "view", "--json")
		cmd.Dir = a.Git.Dir
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		if err := cmd.Run(); err != nil {
			a.Err.Write(errb.Bytes())
			var ee *exec.ExitError
			if errors.As(err, &ee) && ee.ExitCode() == 2 {
				return die("the current branch is not in a gh stack")
			}
			code := -1
			if ee != nil {
				code = ee.ExitCode()
			}
			return die("gh stack view --json failed (exit %d)", code)
		}
		data = out.Bytes()
	}
	var sj stackJSON
	if err := json.Unmarshal(data, &sj); err != nil {
		return die("cannot read gh stack view --json: %v", err)
	}
	var c bytes.Buffer
	if json.Compact(&c, data) == nil {
		a.stackRaw = c.Bytes()
	}
	a.trunk = sj.Trunk
	a.current, _ = a.Git.Run("symbolic-ref", "-q", "--short", "HEAD")
	a.layers = nil
	for _, b := range sj.Branches {
		l := &Layer{Name: b.Name, Merged: b.IsMerged, Queued: b.IsQueued, RecBase: b.Base, JHead: b.Head}
		if b.PR != nil && b.PR.Number != 0 {
			l.PRNum, l.PRURL = fmt.Sprint(b.PR.Number), b.PR.URL
		}
		a.layers = append(a.layers, l)
	}
	if len(a.layers) == 0 {
		return die("the stack has no branches")
	}
	return a.validateNames()
}

func (a *App) validateNames() error {
	for _, set := range [][]string{a.Opt.Keep, a.Opt.Take, a.Opt.Allow, a.Opt.AllowSize} {
		for _, n := range set {
			found := false
			for _, l := range a.layers {
				if l.Name == n {
					found = true
				}
			}
			if !found {
				return die("%s is not a branch in this stack", n)
			}
		}
	}
	return nil
}

func (a *App) parentOf(i int) int {
	for j := i - 1; j >= 0; j-- {
		if !a.layers[j].Merged {
			return j
		}
	}
	return -1
}

// loadRefs snapshots the refs stackx reads. Later ref updates in the same run
// are not seen through ref(), matching the snapshot each decision was made from.
func (a *App) loadRefs() {
	a.refs = map[string]string{}
	out, _ := a.Git.Run("for-each-ref", "--format=%(refname) %(objectname)", "refs/heads",
		"refs/remotes/"+a.remote, "refs/stackx/synced", "refs/stackx/synced-base")
	for _, line := range strings.Split(out, "\n") {
		if name, sha, ok := strings.Cut(line, " "); ok {
			a.refs[name] = sha
		}
	}
}

func (a *App) ref(name string) string { return a.refs[name] }

func (a *App) recordSynced(name, sha, base string) {
	a.Git.RunInput(fmt.Sprintf("update refs/stackx/synced/%s %s\nupdate refs/stackx/synced-base/%s %s\n",
		name, sha, name, base), "update-ref", "--stdin")
}

// layerBase is the parent's tip when the layer contains it (gh stack checks that
// first too), otherwise the latest other candidate it contains, otherwise its
// merge-base with trunk.
func (a *App) layerBase(tip, parent string, cands ...string) string {
	if parent != "" && a.Git.Anc(parent, tip) {
		return parent
	}
	if b := a.Git.PickBase(tip, cands...); b != "" {
		return b
	}
	return a.Git.MergeBase(tip, a.rt)
}

// remoteBase is where the remote copy of ly starts, and whether it is not on
// its parent. parentCands are the parent-side candidates (layerBase's, without
// trunk). When the copy contains none of them, nor the parent's tip, the
// parent's earlier tips (reflogs and backups) are tried before trunk; when it
// contains none of those either, it is not on its parent.
func (a *App) remoteBase(ly *Layer, rp string, parentCands []string) (string, bool) {
	base := a.layerBase(ly.R, rp, append(append([]string(nil), parentCands...), a.rt)...)
	if ly.Par < 0 || base != "" && (base == rp || contains(parentCands, base)) {
		return base, false
	}
	if b := a.Git.PickBase(ly.R, a.earlierTips(a.layers[ly.Par].Name)...); b != "" {
		return a.Git.PickBase(ly.R, b, base), false
	}
	return base, true
}

// earlierTips lists where the remote's branch name has been: its
// remote-tracking reflog, newest first, then its tips in stackx backups. Not
// the local reflog: it starts where the branch was created, which is trunk or
// a lower layer's tip, and would place a layer below its parent.
func (a *App) earlierTips(name string) []string {
	var out []string
	if log, err := a.Git.Run("log", "-g", "--format=%H", "refs/remotes/"+a.remote+"/"+name, "--"); err == nil && log != "" {
		out = strings.Split(log, "\n")
	}
	return append(out, a.backupTips(name)...)
}

func (a *App) classifyAll() error {
	a.loadRefs()
	a.rt = a.ref("refs/remotes/" + a.remote + "/" + a.trunk)
	if a.rt == "" {
		return die("no %s/%s; fetch first", a.remote, a.trunk)
	}
	a.lt = a.ref("refs/heads/" + a.trunk)
	for i, ly := range a.layers {
		n := ly.Name
		ly.L = a.ref("refs/heads/" + n)
		ly.R = a.ref("refs/remotes/" + a.remote + "/" + n)
		if ly.Extra {
			// Not in your stack yet, whatever branches exist: always remote-only.
			ly.L = ""
			if ly.R == "" {
				ly.R = ly.JHead
			}
			// git errors on a missing object would read as "no commits": refuse instead.
			if _, err := a.Git.Run("cat-file", "-e", ly.R+"^{commit}"); err != nil {
				how := "git fetch " + a.remote
				if a.Opt.NoFetch {
					how = "run without --no-fetch"
				}
				return die("the remote's layer %s (%s) isn't fetched: %s", n, short(ly.R), how)
			}
		}
		ly.Par = a.parentOf(i)
		ly.LB, ly.RB, ly.Src, ly.Why = "", "", "", ""
		ly.Mod, ly.LO, ly.RO, ly.Rebased = 0, 0, 0, false
		ly.PR, ly.PRBase, ly.PRAuth = Stat{}, "", ""
		ly.NotOnParent = false
		if ly.Merged {
			ly.State = theme.Merged
			continue
		}
		p := ly.Par
		var mh []string // heads of merged layers between the parent and this one
		for j := p + 1; j < i; j++ {
			h := a.ref("refs/heads/" + a.layers[j].Name)
			if h == "" {
				h = a.layers[j].JHead
			}
			mh = append(mh, h)
		}
		// Where the parent and this layer were at the last sync: when the parent has
		// moved since (a teammate amended it, or local commits were not restacked),
		// these still mark where this layer starts, so lower layers' commits stay out.
		var lp, rp, sp string
		if p >= 0 {
			lp, rp = a.layers[p].L, a.layers[p].R
			sp = a.ref("refs/stackx/synced/" + a.layers[p].Name)
		}
		sb := a.ref("refs/stackx/synced-base/" + n)
		parentCands := append([]string{lp, sp, sb}, mh...)
		localCands := append(append([]string{rp, sp, sb}, mh...), ly.RecBase, a.rt, a.lt)

		if ly.L != "" && ly.L == ly.R {
			ly.State = theme.InSync
			if a.fullBases || a.ref("refs/stackx/synced/"+n) != ly.R {
				ly.RB, ly.NotOnParent = a.remoteBase(ly, rp, parentCands)
				if lp == rp {
					ly.LB = ly.RB
				} else {
					ly.LB = a.layerBase(ly.L, lp, localCands...)
				}
				// A base not on the parent is trunk's: recorded as synced-base, it would
				// count as on the parent next time and let pull replay from trunk.
				if ly.RB != "" && !ly.NotOnParent {
					a.recordSynced(n, ly.R, ly.RB)
				}
			}
			continue
		}
		if ly.L != "" {
			ly.LB = a.layerBase(ly.L, lp, localCands...)
		}
		if ly.R != "" {
			ly.RB, ly.NotOnParent = a.remoteBase(ly, rp, parentCands)
		}
		switch {
		case ly.L == "" && ly.R == "":
			ly.State = theme.Missing
		case ly.R == "":
			ly.State = theme.New
		case ly.L == "":
			ly.State = theme.RemoteOnly
		case a.Git.Anc(ly.R, ly.L):
			ly.State = theme.Ahead
			ly.LO = a.Git.Count(ly.R + ".." + ly.L)
		case a.Git.Anc(ly.L, ly.R):
			ly.State = theme.Behind
			ly.RO = a.Git.Count(ly.L + ".." + ly.R)
		default:
			c := a.Git.RangeDiff(ly.RB, ly.R, ly.LB, ly.L)
			ly.Mod, ly.LO, ly.RO = c.Changed, c.LocalOnly, c.RemoteOnly
			switch {
			case c.Changed == 0 && c.LocalOnly == 0 && c.RemoteOnly == 0:
				ly.State = theme.Restacked
			case c.Changed == 0 && c.RemoteOnly == 0:
				ly.State, ly.Rebased = theme.Ahead, true
			case c.Changed == 0 && c.LocalOnly == 0:
				ly.State, ly.Rebased = theme.Behind, true
			default:
				ly.State = theme.Diverged
			}
		}
	}
	return nil
}

// decideAll picks where pull takes each layer from: local, remote, same
// (identical content), ask or skip.
func (a *App) decideAll() error {
	a.needAsk = false
	for _, ly := range a.layers {
		n := ly.Name
		if ly.State == theme.Merged {
			ly.Src = "skip"
			continue
		}
		if contains(a.Opt.Keep, n) {
			if ly.L == "" {
				return die("--keep %s: there is no local branch", n)
			}
			ly.Src, ly.Why = "local", "--keep"
			continue
		}
		if contains(a.Opt.Take, n) {
			if ly.R == "" {
				return die("--take %s: the remote has no such branch", n)
			}
			ly.Src, ly.Why = "remote", "--take"
			continue
		}
		switch ly.State {
		case theme.Missing:
			ly.Src, ly.Why = "skip", "no local or remote branch"
		case theme.InSync:
			ly.Src = "same"
		case theme.Restacked:
			// The remote unchanged since the last sync means the rebase happened here
			// (e.g. onto a newer trunk).
			if bs := a.ref("refs/stackx/synced/" + n); bs != "" && bs == ly.R {
				ly.Src, ly.Why = "local", "rebased locally"
			} else {
				ly.Src = "same"
			}
		case theme.Behind, theme.RemoteOnly:
			ly.Src = "remote"
		case theme.Ahead, theme.New:
			ly.Src = "local"
		case theme.Diverged:
			bs, bb := a.ref("refs/stackx/synced/"+n), a.ref("refs/stackx/synced-base/"+n)
			if bs == "" || bb == "" {
				ly.Src, ly.Why = "ask", "no last sync"
				break
			}
			rch := ly.R != bs && !a.Git.ContentSame(bb, bs, ly.RB, ly.R)
			lch := !a.Git.ContentSame(bb, bs, ly.LB, ly.L)
			switch {
			case rch && lch:
				ly.Src, ly.Why = "ask", "both changed since last sync"
			case rch:
				ly.Src, ly.Why = "remote", "only the remote changed since last sync"
			default:
				ly.Src, ly.Why = "local", "only local changed since last sync"
			}
		}
		if ly.Src == "ask" {
			a.needAsk = true
		}
	}
	return nil
}

// pushedParent is the parent tip the remote would have once every changed layer is pushed.
func (a *App) pushedParent(i int) string {
	p := a.layers[i].Par
	if p < 0 {
		return a.rt
	}
	if a.layers[p].L != "" {
		return a.layers[p].L
	}
	return a.layers[p].R
}
