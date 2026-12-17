package stackx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPausedOp(t *testing.T) {
	write := func(t *testing.T, dir, name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name, file, body string
		want             string // substring of the message; "" means no pause
	}{
		{"none", "", "", ""},
		{"rebase journal", "gh-stack-rebase-state", `{"phase":"conflict"}`, "gh stack rebase --continue or gh stack rebase --abort"},
		{"rebase journal, any content", "gh-stack-rebase-state", `not json`, "gh stack rebase --continue"},
		{"modify conflict", "gh-stack-modify-state", `{"phase":"conflict"}`, "gh stack modify --continue or gh stack modify --abort"},
		{"modify applying", "gh-stack-modify-state", `{"phase":"applying"}`, "gh stack modify --continue"},
		{"modify pending_submit does not block", "gh-stack-modify-state", `{"phase":"pending_submit","plan":{}}`, ""},
		{"modify unreadable fails closed", "gh-stack-modify-state", `{`, "gh stack modify --continue"},
		{"modify without a phase fails closed", "gh-stack-modify-state", `{}`, "gh stack modify --continue"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if c.file != "" {
				write(t, dir, c.file, c.body)
			}
			got := pausedOp(dir)
			if c.want == "" {
				if got != "" {
					t.Fatalf("want no pause, got %q", got)
				}
				return
			}
			if !strings.Contains(got, c.want) || !strings.Contains(got, filepath.Join(dir, c.file)) {
				t.Fatalf("got %q, want it to name %q and the journal", got, c.want)
			}
		})
	}
}
