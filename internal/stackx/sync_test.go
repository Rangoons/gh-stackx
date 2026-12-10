package stackx

import "testing"

func TestOutOfSyncReason(t *testing.T) {
	tests := []struct {
		name, cls, src, want string
	}{
		{"in sync", "in-sync", "same", ""},
		{"ahead", "ahead", "local", ""},
		{"new", "new", "local", ""},
		{"merged", "merged", "skip", ""},
		{"rebased locally", "restacked", "local", ""},
		{"kept local after pull --keep", "diverged", "local", ""},
		{"behind", "behind", "remote", "behind the remote"},
		{"remote commits", "remote-commits", "remote", "behind the remote"},
		{"restacked on the remote", "restacked", "same", "restacked on the remote"},
		{"amended on the remote", "diverged", "remote", "changed on the remote"},
		{"both sides", "diverged", "ask", "changed on both sides"},
		{"remote-only", "remote-only", "remote", "remote-only"},
	}
	for _, tt := range tests {
		if got := outOfSyncReason(&Layer{Cls: tt.cls, Src: tt.src}); got != tt.want {
			t.Errorf("%s: outOfSyncReason = %q, want %q", tt.name, got, tt.want)
		}
	}
}
