package stackx

import (
	"reflect"
	"testing"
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
