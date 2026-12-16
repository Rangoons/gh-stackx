package stackx

import (
	"testing"

	"github.com/Rangoons/gh-stackx/internal/theme"
)

// The words status and pull print for each layer: its state, how it differs
// from the remote (vs remote), and the pull choice, as GLOSSARY.md spells them.
func TestLayerWords(t *testing.T) {
	tests := []struct {
		name                  string
		ly                    Layer
		state, vsRemote, pull string
	}{
		{"in sync", Layer{State: theme.InSync, Src: "same"}, "in sync", "=", "no change"},
		{"ahead", Layer{State: theme.Ahead, LO: 2, Src: "local"}, "ahead", "+2 local", "keep local"},
		{"ahead, rebased", Layer{State: theme.Ahead, Rebased: true, LO: 1, Src: "local"}, "ahead", "+1 local, rebased", "keep local"},
		{"behind", Layer{State: theme.Behind, RO: 3, Src: "remote"}, "behind", "+3 remote", "take remote"},
		{"behind, rebased", Layer{State: theme.Behind, Rebased: true, RO: 1, Src: "remote"}, "behind", "+1 remote, rebased", "take remote"},
		{"restacked on the remote", Layer{State: theme.Restacked, Src: "same"}, "restacked", "same, rebased", "take remote"},
		{"rebased locally", Layer{State: theme.Restacked, Src: "local"}, "restacked", "same, rebased", "keep local"},
		{"diverged, undecided", Layer{State: theme.Diverged, Mod: 1, RO: 2, Src: "ask"}, "diverged", "1 edited, +0/+2", "decide"},
		{"diverged, only the remote changed", Layer{State: theme.Diverged, Mod: 1, Src: "remote"}, "diverged", "1 edited, +0/+0", "take remote"},
		{"diverged, kept with --keep", Layer{State: theme.Diverged, Mod: 1, LO: 1, Src: "local"}, "diverged", "1 edited, +1/+0", "keep local"},
		{"new", Layer{State: theme.New, LO: 1, Src: "local"}, "new", "not on the remote", "keep local"},
		{"remote-only", Layer{State: theme.RemoteOnly, Src: "remote"}, "remote-only", "not local", "take remote"},
		{"missing", Layer{State: theme.Missing, Src: "skip"}, "missing", "-", "no change"},
		{"merged, still local", Layer{State: theme.Merged, L: "abc123", Src: "skip"}, "merged", "prunable", "no change"},
		{"merged, gone locally", Layer{State: theme.Merged, Src: "skip"}, "merged", "-", "no change"},
	}
	a := &App{}
	for _, tt := range tests {
		ly := tt.ly
		if got := a.styles().Word(ly.State); got != tt.state {
			t.Errorf("%s: state = %q, want %q", tt.name, got, tt.state)
		}
		if got := vsRemote(&ly); got != tt.vsRemote {
			t.Errorf("%s: vs remote = %q, want %q", tt.name, got, tt.vsRemote)
		}
		if got := pullWord(&ly); got != tt.pull {
			t.Errorf("%s: pull = %q, want %q", tt.name, got, tt.pull)
		}
	}
}

// Status groups each layer's card by what pull and push do with it (spec 2.4):
// pull stopping for a decision, pull taking the remote's copy, push sending the
// local one; any other layer needs nothing.
func TestStatusGroups(t *testing.T) {
	tests := []struct {
		name string
		ly   Layer
		want cardGroup
	}{
		{"in sync", Layer{State: theme.InSync, L: "a", R: "a", Src: "same"}, groupNothing},
		{"ahead", Layer{State: theme.Ahead, L: "b", R: "a", LO: 1, Src: "local"}, groupPush},
		{"behind", Layer{State: theme.Behind, L: "a", R: "b", RO: 1, Src: "remote"}, groupPull},
		{"restacked on the remote", Layer{State: theme.Restacked, L: "a", R: "b", Src: "same"}, groupPull},
		{"rebased locally", Layer{State: theme.Restacked, L: "b", R: "a", Src: "local"}, groupPush},
		{"diverged, undecided", Layer{State: theme.Diverged, L: "b", R: "c", Src: "ask"}, groupDecide},
		{"diverged, only the remote changed", Layer{State: theme.Diverged, L: "b", R: "c", Src: "remote"}, groupPull},
		{"diverged, only local changed", Layer{State: theme.Diverged, L: "b", R: "c", Src: "local"}, groupPush},
		{"new", Layer{State: theme.New, L: "a", Src: "local"}, groupPush},
		{"remote-only", Layer{State: theme.RemoteOnly, R: "a", Src: "remote"}, groupPull},
		{"in sync, kept with --keep", Layer{State: theme.InSync, L: "a", R: "a", Src: "local"}, groupNothing},
		{"missing", Layer{State: theme.Missing, Src: "skip"}, groupNothing},
		{"merged, still local", Layer{State: theme.Merged, L: "a", Src: "skip"}, groupNothing},
	}
	for _, tt := range tests {
		if got := groupOf(&tt.ly); got != tt.want {
			t.Errorf("%s: group %v, want %v", tt.name, got, tt.want)
		}
	}
}

// A card spells its layer's state out: the GLOSSARY word first, then what it
// means for this layer. (A diverged layer's reason gets a line of its own.)
func TestCardWords(t *testing.T) {
	tests := []struct {
		name string
		ly   Layer
		want string
	}{
		{"in sync", Layer{State: theme.InSync, Src: "same"}, "in sync"},
		{"ahead by one", Layer{State: theme.Ahead, LO: 1, Src: "local"}, "ahead: 1 local commit"},
		{"ahead, rebased", Layer{State: theme.Ahead, LO: 2, Rebased: true, Src: "local"}, "ahead: 2 local commits, rebased"},
		{"behind", Layer{State: theme.Behind, RO: 3, Src: "remote"}, "behind: 3 remote commits"},
		{"behind, rebased", Layer{State: theme.Behind, RO: 1, Rebased: true, Src: "remote"}, "behind: 1 remote commit, rebased"},
		{"restacked on the remote", Layer{State: theme.Restacked, Src: "same"}, "restacked: same changes, rebased on the remote"},
		{"rebased locally", Layer{State: theme.Restacked, Src: "local", Why: "rebased locally"}, "restacked: same changes, rebased locally"},
		{"diverged, undecided", Layer{State: theme.Diverged, Mod: 1, LO: 1, RO: 2, Src: "ask", Why: "both changed since last sync"},
			"diverged: 1 edited, +1 local, +2 remote"},
		{"diverged, only the remote changed", Layer{State: theme.Diverged, Mod: 1, Src: "remote", Why: "only the remote changed since last sync"},
			"diverged: 1 edited, +0 local, +0 remote"},
		{"new", Layer{State: theme.New, LO: 1, Src: "local"}, "new: not on the remote"},
		{"remote-only", Layer{State: theme.RemoteOnly, Src: "remote"}, "remote-only: no local branch"},
		{"remote-only, added on the remote", Layer{State: theme.RemoteOnly, Src: "remote", Extra: true}, "remote-only: added to the stack on the remote"},
		{"missing", Layer{State: theme.Missing, Src: "skip"}, "missing: no local or remote branch"},
		{"merged, still local", Layer{State: theme.Merged, L: "abc123", Src: "skip"}, "merged, prunable"},
		{"merged, gone locally", Layer{State: theme.Merged, Src: "skip"}, "merged"},
	}
	for _, tt := range tests {
		if got := cardWords(&tt.ly); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// Layers for the verdict and next-command tests.
var (
	inSync     = &Layer{Name: "s", State: theme.InSync, L: "a", R: "a", Src: "same"}
	aheadLy    = &Layer{Name: "up", State: theme.Ahead, L: "b", R: "a", LO: 1, Src: "local"}
	behindLy   = &Layer{Name: "down", State: theme.Behind, L: "a", R: "b", RO: 1, Src: "remote"}
	decideLy   = &Layer{Name: "both", State: theme.Diverged, L: "b", R: "c", Src: "ask"}
	decideLy2  = &Layer{Name: "both2", State: theme.Diverged, L: "b", R: "c", Src: "ask"}
	extraLy    = &Layer{Name: "theirs", State: theme.RemoteOnly, R: "a", Src: "remote", Extra: true}
	prunableLy = &Layer{Name: "old", State: theme.Merged, L: "a", Src: "skip"}
	mergedLy   = &Layer{Name: "gone", State: theme.Merged, Src: "skip"}
	// in sync, but its remote copy isn't on its parent
	offParentInSync = &Layer{Name: "c4", State: theme.InSync, L: "a", R: "a", Src: "same", NotOnParent: true, PRAuth: "alice"}
)

// offParent is a remote-only layer c4 whose remote copy isn't on its parent,
// in a PR owned by owner.
func offParent(owner string) *Layer {
	return &Layer{Name: "c4", State: theme.RemoteOnly, R: "a", Src: "remote", NotOnParent: true, PRAuth: owner}
}

// The verdict line says, before any card, whether the remote has changes you
// haven't pulled, whether you have changes to push, or neither (spec 2.4);
// when the shapes differ, pull and push both refuse, so it says that instead.
func TestStatusVerdict(t *testing.T) {
	tests := []struct {
		name   string
		shape  string
		layers []*Layer
		want   string
	}{
		{"every layer in sync", shapeEqual, []*Layer{inSync, inSync}, "In sync."},
		{"merged layers need nothing", shapeEqual, []*Layer{prunableLy, mergedLy, inSync}, "In sync."},
		{"a layer to push", shapeEqual, []*Layer{inSync, aheadLy}, "Ahead of the remote."},
		{"a layer to pull and one to push", shapeEqual, []*Layer{behindLy, aheadLy}, "Out of sync."},
		{"a layer to decide", shapeEqual, []*Layer{decideLy, inSync}, "Out of sync."},
		{"the remote's shape extends yours", shapeExtends, []*Layer{inSync, extraLy}, "Out of sync."},
		{"shape unknown", shapeUnknown, []*Layer{aheadLy}, "Ahead of the remote."},
		{"shapes differ", shapeDiffers, []*Layer{inSync, aheadLy}, "Shapes differ."},
	}
	for _, tt := range tests {
		a := &App{layers: tt.layers, shape: remoteShape{cmp: tt.shape}}
		if got := a.verdict().String(); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// The footer names the single next command (spec 2.4): pull's decision first,
// then pull, push, prune, in the order they need running.
func TestStatusNext(t *testing.T) {
	tests := []struct {
		name   string
		shape  string
		layers []*Layer
		want   string
	}{
		{"shapes differ", shapeDiffers, []*Layer{behindLy, aheadLy},
			"gh stack sync (gh stackx pull and push refuse while the shapes differ)"},
		{"one layer to decide", shapeEqual, []*Layer{behindLy, decideLy}, "gh stackx pull --keep both or --take both"},
		{"layers to decide, named top first", shapeEqual, []*Layer{decideLy, inSync, decideLy2},
			"gh stackx pull, deciding both2 and both with --keep or --take"},
		{"to pull and to push", shapeEqual, []*Layer{behindLy, aheadLy, prunableLy}, "gh stackx pull"},
		{"the remote's shape extends yours", shapeExtends, []*Layer{inSync, extraLy}, "gh stackx pull"},
		{"to push", shapeEqual, []*Layer{prunableLy, aheadLy}, "gh stackx push"},
		{"a merged layer still local", shapeEqual, []*Layer{prunableLy, inSync}, "gh stackx prune"},
		{"nothing", shapeEqual, []*Layer{mergedLy, inSync}, "nothing to do"},
		// pull refuses while a layer isn't on its parent: its owner restacks it first.
		{"a teammate's layer not on its parent", shapeExtends, []*Layer{inSync, offParent("alice")}, "ask @alice to restack c4"},
		{"your layer not on its parent", shapeEqual, []*Layer{behindLy, offParent("Me")}, "gh stack rebase"},
		{"not on its parent, owner unknown", shapeEqual, []*Layer{decideLy, offParent("?")}, "ask its owner to restack c4"},
		{"not on its parent, nothing to pull", shapeEqual, []*Layer{prunableLy, offParentInSync}, "gh stackx prune"},
	}
	for _, tt := range tests {
		a := &App{layers: tt.layers, shape: remoteShape{cmp: tt.shape}, viewer: "me"}
		if got := a.nextCommand(); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// A card spells a PR's diff out (#6: "4f +120 -8" read as a commit hash).
func TestDiffWords(t *testing.T) {
	a := &App{}
	for _, tt := range []struct {
		st   Stat
		want string
	}{
		{Stat{Files: 6, Add: 210, Del: 40, Known: true}, "6 files, +210 −40"},
		{Stat{Files: 1, Add: 1, Known: true}, "1 file, +1 −0"},
		{Stat{Known: true}, "0 files, +0 −0"},
	} {
		if got := a.diffWords(tt.st); got != tt.want {
			t.Errorf("%+v: %q, want %q", tt.st, got, tt.want)
		}
	}
}
