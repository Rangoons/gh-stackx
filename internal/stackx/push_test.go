package stackx

import "testing"

func TestOwnerNote(t *testing.T) {
	tests := []struct {
		name, viewer, owner, kind string
		commits                   int
		want                      string
	}{
		{"own PR", "me", "me", "rewrite", 0, ""},
		{"own PR, login case differs", "Me", "me", "fast-fwd", 2, ""},
		{"teammate fast-forward", "me", "alice", "fast-fwd", 2, "adds 2 commits to @alice's PR"},
		{"one commit", "me", "alice", "fast-fwd", 1, "adds 1 commit to @alice's PR"},
		{"teammate rewrite", "me", "alice", "rewrite", 3, "rewrites @alice's PR"},
		{"bot", "me", "dependabot", "rewrite", 0, "rewrites @dependabot's PR"},
		{"author unknown", "me", "", "rewrite", 0, "owner unknown"},
		{"viewer unknown", "", "alice", "rewrite", 0, "owner unknown"},
	}
	for _, tt := range tests {
		if got := ownerNote(tt.viewer, tt.owner, tt.kind, tt.commits); got != tt.want {
			t.Errorf("%s: ownerNote = %q, want %q", tt.name, got, tt.want)
		}
	}
}
