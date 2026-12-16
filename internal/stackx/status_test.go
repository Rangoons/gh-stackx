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
