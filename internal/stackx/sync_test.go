package stackx

import (
	"testing"

	"github.com/Rangoons/gh-stackx/internal/theme"
)

func TestOutOfSyncReason(t *testing.T) {
	tests := []struct {
		name    string
		state   theme.State
		rebased bool
		src     string
		want    string
	}{
		{"in sync", theme.InSync, false, "same", ""},
		{"ahead", theme.Ahead, false, "local", ""},
		{"ahead, rebased", theme.Ahead, true, "local", ""},
		{"new", theme.New, false, "local", ""},
		{"merged", theme.Merged, false, "skip", ""},
		{"rebased locally", theme.Restacked, false, "local", ""},
		{"kept local after pull --keep", theme.Diverged, false, "local", ""},
		{"behind", theme.Behind, false, "remote", "behind the remote"},
		{"behind, rebased", theme.Behind, true, "remote", "behind the remote"},
		{"restacked on the remote", theme.Restacked, false, "same", "restacked on the remote"},
		{"amended on the remote", theme.Diverged, false, "remote", "changed on the remote"},
		{"both sides", theme.Diverged, false, "ask", "diverged"},
		{"remote-only", theme.RemoteOnly, false, "remote", "remote-only"},
	}
	for _, tt := range tests {
		if got := outOfSyncReason(&Layer{State: tt.state, Rebased: tt.rebased, Src: tt.src}); got != tt.want {
			t.Errorf("%s: outOfSyncReason = %q, want %q", tt.name, got, tt.want)
		}
	}
}
