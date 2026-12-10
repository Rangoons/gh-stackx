package stackx

import "testing"

func TestOwnerOf(t *testing.T) {
	tests := []struct {
		name, viewer, owner, kind string
		commits                   int
		note, line                string
	}{
		{"own PR", "me", "me", "rewrite", 0, "", ""},
		{"own PR, login case differs", "Me", "me", "fast-fwd", 2, "", ""},
		{"new branch", "me", "alice", "new", 0, "", ""},
		{"teammate fast-forward", "me", "alice", "fast-fwd", 2, "adds 2 commits to @alice's PR", "Not your PR: adds 2 commits to @alice's PR #12 (c2)."},
		{"one commit", "me", "alice", "fast-fwd", 1, "adds 1 commit to @alice's PR", "Not your PR: adds 1 commit to @alice's PR #12 (c2)."},
		{"teammate rewrite", "me", "alice", "rewrite", 3, "rewrites @alice's PR", "Not your PR: rewrites @alice's PR #12 (c2)."},
		{"bot", "me", "dependabot", "rewrite", 0, "rewrites @dependabot's PR", "Not your PR: rewrites @dependabot's PR #12 (c2)."},
		{"author unknown", "me", "", "rewrite", 0, "owner unknown", "owner unknown: PR #12 (c2)."},
		{"viewer unknown", "", "alice", "rewrite", 0, "owner unknown", "owner unknown: PR #12 (c2)."},
	}
	for _, tt := range tests {
		o := ownerOf(tt.viewer, tt.owner, tt.kind, tt.commits)
		if got := o.note(); got != tt.note {
			t.Errorf("%s: note = %q, want %q", tt.name, got, tt.note)
		}
		if got := o.line("12", "c2"); got != tt.line {
			t.Errorf("%s: line = %q, want %q", tt.name, got, tt.line)
		}
	}
}
