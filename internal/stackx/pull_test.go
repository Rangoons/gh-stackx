package stackx

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/Rangoons/gh-stackx/internal/theme"
)

// A dry run lists the branches pull would move without replaying anything: a
// layer keeps its tip only when the copy pull takes is its branch and already
// sits where the layer below lands; once one layer is replayed, every layer
// above it is too.
func TestPullWouldMove(t *testing.T) {
	tests := []struct {
		name    string
		bottom  string
		entries []pEntry
		want    []string
	}{
		{"in sync on the remote's bottom", "m", []pEntry{
			{Name: "c1", Orig: "1", Src: "same", LB: "m", L: "1", RB: "m", R: "1"},
			{Name: "c2", Orig: "2", Src: "same", LB: "1", L: "2", RB: "1", R: "2"},
		}, []string{}},
		{"bottom behind: takes the remote's tip; the layer above, in sync on it, stays", "m", []pEntry{
			{Name: "c1", Orig: "1", Src: "remote", LB: "m", L: "1", RB: "m", R: "1b"},
			{Name: "c2", Orig: "2", Src: "same", LB: "1b", L: "2", RB: "1b", R: "2"},
		}, []string{"c1"}},
		{"kept local on a parent that moved: replayed, and so is everything above", "m", []pEntry{
			{Name: "c1", Orig: "1", Src: "remote", LB: "m", L: "1", RB: "m", R: "1b"},
			{Name: "c2", Orig: "2", Src: "local", LB: "1", L: "2", RB: "1b", R: "2r"},
			{Name: "c3", Orig: "3", Src: "same", LB: "2", L: "3", RB: "2", R: "3"},
		}, []string{"c1", "c2", "c3"}},
		{"restacked on the remote: takes the remote's copy without a replay", "m", []pEntry{
			{Name: "c1", Orig: "1", Src: "same", LB: "old", L: "1", RB: "m", R: "1r"},
		}, []string{"c1"}},
		{"remote-only: its branch is created", "m", []pEntry{
			{Name: "c1", Orig: "1", Src: "same", LB: "m", L: "1", RB: "m", R: "1"},
			{Name: "c2", Orig: "", Src: "remote", RB: "1", R: "2"},
		}, []string{"c2"}},
	}
	for _, tt := range tests {
		ps := &pullState{bottom: tt.bottom, entries: tt.entries}
		if got := ps.wouldMove(); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// Pull's plan says, for each layer, which copy it takes and whether it replays
// that copy onto the layer below: a copy already sitting where the layer below
// lands is taken as it is; once one layer is replayed, every layer above it is
// too, whatever its pull choice.
func TestPullSteps(t *testing.T) {
	type want struct {
		src    string
		replay bool
	}
	tests := []struct {
		name    string
		entries []pEntry
		want    []want
	}{
		{"in sync on the remote's bottom: nothing replays", []pEntry{
			{Name: "c1", Orig: "1", Src: "same", LB: "m", L: "1", RB: "m", R: "1"},
			{Name: "c2", Orig: "2", Src: "same", LB: "1", L: "2", RB: "1", R: "2"},
		}, []want{{"local", false}, {"local", false}}},
		{"restacked on the remote: its copy is taken as it is", []pEntry{
			{Name: "c1", Orig: "1", Src: "same", LB: "old", L: "1", RB: "m", R: "1r"},
		}, []want{{"remote", false}}},
		{"kept local on a parent that moved: replayed, and the in-sync layer above too", []pEntry{
			{Name: "c1", Orig: "1", Src: "remote", LB: "m", L: "1", RB: "m", R: "1b"},
			{Name: "c2", Orig: "2", Src: "local", LB: "1", L: "2", RB: "1b", R: "2r"},
			{Name: "c3", Orig: "3", Src: "same", LB: "2", L: "3", RB: "2", R: "3"},
		}, []want{{"remote", false}, {"local", true}, {"remote", true}}},
		{"kept local on a different base than the remote's bottom: replayed onto it", []pEntry{
			{Name: "c2", Orig: "2", Src: "local", LB: "old", L: "2", RB: "m", R: "2r"},
		}, []want{{"local", true}}},
	}
	for _, tt := range tests {
		ps := &pullState{bottom: "m", entries: tt.entries}
		steps := ps.steps()
		if len(steps) != len(tt.want) {
			t.Fatalf("%s: %d steps, want %d", tt.name, len(steps), len(tt.want))
		}
		for i, s := range steps {
			if s.src != tt.want[i].src || s.replay != tt.want[i].replay {
				t.Errorf("%s: %s takes %s, replay %v; want %s, replay %v", tt.name, tt.entries[i].Name, s.src, s.replay, tt.want[i].src, tt.want[i].replay)
			}
		}
	}
}

// Pull's plan groups each layer's card by what pull does with it (spec 2.5):
// stop for a decision, take the remote's copy, keep the local one, or, for a
// layer the same on both sides, replay it onto the layer below that moved.
// Any other layer needs nothing.
func TestPullGroups(t *testing.T) {
	tests := []struct {
		name     string
		ly       Layer
		replayed bool
		want     cardGroup
	}{
		{"in sync", Layer{State: theme.InSync, L: "a", R: "a", Src: "same"}, false, groupNothing},
		{"in sync on a layer that moved", Layer{State: theme.InSync, L: "a", R: "a", Src: "same"}, true, groupRestack},
		{"behind", Layer{State: theme.Behind, L: "a", R: "b", RO: 1, Src: "remote"}, false, groupPull},
		{"restacked on the remote", Layer{State: theme.Restacked, L: "a", R: "b", Src: "same"}, true, groupPull},
		{"remote-only", Layer{State: theme.RemoteOnly, R: "a", Src: "remote"}, true, groupPull},
		{"ahead, staying put", Layer{State: theme.Ahead, L: "b", R: "a", LO: 1, Src: "local"}, false, groupKeep},
		{"ahead, replayed", Layer{State: theme.Ahead, L: "b", R: "a", LO: 1, Src: "local"}, true, groupKeep},
		{"rebased locally", Layer{State: theme.Restacked, L: "b", R: "a", Src: "local"}, false, groupKeep},
		{"diverged, undecided", Layer{State: theme.Diverged, L: "b", R: "c", Src: "ask"}, false, groupDecide},
		{"diverged, --take", Layer{State: theme.Diverged, L: "b", R: "c", Src: "remote", Why: "--take"}, false, groupPull},
		{"new", Layer{State: theme.New, L: "a", Src: "local"}, false, groupKeep},
		{"missing", Layer{State: theme.Missing, Src: "skip"}, false, groupNothing},
		{"merged, still local", Layer{State: theme.Merged, L: "a", Src: "skip"}, false, groupNothing},
	}
	for _, tt := range tests {
		if got := pullGroupOf(&tt.ly, tt.replayed); got != tt.want {
			t.Errorf("%s: group %v, want %v", tt.name, got, tt.want)
		}
	}
}

// A replay's progress line (spec 2.5): on a terminal it shows the replay
// running, then is rewritten in place, padded over the longer running line,
// when it ends; piped, only the ending is printed, so the output holds no
// carriage return.
func TestProgressTicksToDone(t *testing.T) {
	for _, tt := range []struct {
		name string
		live bool
		end  theme.Step
		want string
	}{
		{"terminal", true, theme.Done, "○ b3: replaying 2 local commits onto b2\r✓ b3: replayed 2 local commits onto b2 \n"},
		{"pipe", false, theme.Done, "✓ b3: replayed 2 local commits onto b2\n"},
		{"pipe, conflict", false, theme.Failed, "✗ b3: conflict replaying 2 local commits onto b2\n"},
	} {
		var out bytes.Buffer
		th := theme.ForMode(theme.Plain)
		th.Live = tt.live
		a := &App{Out: &out, Theme: th}
		p := a.progress("b3: replaying 2 local commits onto b2")
		if tt.end == theme.Done {
			p.end(theme.Done, "b3: replayed 2 local commits onto b2")
		} else {
			p.end(theme.Failed, "b3: conflict replaying 2 local commits onto b2")
		}
		if got := out.String(); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// The stash --autostash takes is remembered in pull-state, and put back by its
// commit: a stash entry pushed meanwhile doesn't confuse it, and one that
// conflicts is kept, never dropped.
func TestAutostashStateAndRestore(t *testing.T) {
	r := newRepo(t)
	a := &App{Git: r.git, Out: &bytes.Buffer{}, Err: &bytes.Buffer{}, pullOut: &pullReport{}}
	a.statePath = r.git.Dir + "/.git/pull-state"
	f := r.git.Dir + "/f"

	os.WriteFile(f, []byte("mine\n"), 0o644)
	sha, err := a.stashChanges()
	if err != nil {
		t.Fatal(err)
	}
	if a.dirty() {
		t.Fatal("tree still dirty after stashing")
	}
	if err := a.saveState(&pullState{orig: "main", autostash: sha}); err != nil {
		t.Fatal(err)
	}
	ps, err := a.loadState()
	if err != nil || ps.autostash != sha {
		t.Fatalf("autostash after reload = %q, %v; want %q", ps.autostash, err, sha)
	}

	// Another stash lands on top meanwhile.
	os.WriteFile(f, []byte("other\n"), 0o644)
	r.run("stash", "push", "-q")
	a.restoreStash(ps)
	if got, _ := os.ReadFile(f); string(got) != "mine\n" || a.pullOut.Autostash != "restored" {
		t.Fatalf("restored file = %q, report %q", got, a.pullOut.Autostash)
	}
	if n := len(strings.Split(r.run("stash", "list"), "\n")); n != 1 {
		t.Fatalf("stash entries = %d, want only the other one", n)
	}

	// A conflicting restore keeps the entry.
	r.run("checkout", "-q", "--", ".")
	os.WriteFile(f, []byte("mine2\n"), 0o644)
	sha, _ = a.stashChanges()
	r.commit("upstream", "f", "theirs\n")
	a.restoreStash(&pullState{autostash: sha})
	if a.pullOut.Autostash != "kept" {
		t.Fatalf("report = %q, want kept", a.pullOut.Autostash)
	}
	if !strings.Contains(r.run("stash", "list", "--format=%H"), sha) {
		t.Fatal("conflicting stash was dropped")
	}
}

func TestDetachedStartRoundTripsAndReturns(t *testing.T) {
	r := newRepo(t)
	a := &App{Git: r.git, Out: &bytes.Buffer{}, Err: &bytes.Buffer{}, pullOut: &pullReport{}}
	a.statePath = r.git.Dir + "/.git/pull-state"
	start := r.run("rev-parse", "HEAD")
	r.run("switch", "-q", "--detach")
	r.commit("later", "f", "later\n") // HEAD wanders off, as a replay leaves it

	if err := a.saveState(&pullState{detached: start}); err != nil {
		t.Fatal(err)
	}
	ps, err := a.loadState()
	if err != nil || ps.orig != "" || ps.detached != start {
		t.Fatalf("reloaded orig=%q detached=%q, %v; want \"\" and %q", ps.orig, ps.detached, err, start)
	}
	a.returnHome(ps)
	if got := r.run("rev-parse", "HEAD"); got != start {
		t.Fatalf("HEAD = %s, want the starting commit %s", got, start)
	}
	if b := r.run("branch", "--show-current"); b != "" {
		t.Fatalf("on branch %q, want detached", b)
	}
}

func TestReturnHomeEmptyStateDoesNothing(t *testing.T) {
	r := newRepo(t)
	var errb bytes.Buffer
	a := &App{Git: r.git, Out: &bytes.Buffer{}, Err: &errb, pullOut: &pullReport{}}
	a.statePath = r.git.Dir + "/.git/pull-state"
	before := r.run("rev-parse", "HEAD")
	a.finishAbort(&pullState{})
	if got := r.run("rev-parse", "HEAD"); got != before || errb.Len() != 0 {
		t.Fatalf("HEAD %s (was %s), stderr %q; want no change and no warning", got, before, errb.String())
	}
}
