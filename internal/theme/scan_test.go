package theme

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Outside internal/theme, Go code renders through a Theme: it never styles text
// itself or writes escape codes.
var styling = regexp.MustCompile(`lipgloss\.|termenv\.|\\x1b\[|\\033\[|\\u001b\[|\\e\[`)

// Inside it, colours go through ansi(n), which takes only the 16 indexes; a
// lipgloss.Color written directly would bypass that.
var directColour = regexp.MustCompile(`lipgloss\.Color\(`)

func TestNothingElseNamesAColour(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	here, _ := os.Getwd()
	scanned, direct := 0, 0
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Dot directories hold no package of this module (Go ignores them),
		// only .git and agent worktrees under .claude with their own copies.
		if d.IsDir() && p != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "test") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		scanned++
		rel, _ := filepath.Rel(root, p)
		if filepath.Dir(p) == here {
			if strings.HasSuffix(p, "_test.go") {
				return nil
			}
			direct += len(directColour.FindAllString(string(b), -1))
			return nil
		}
		for i, line := range strings.Split(string(b), "\n") {
			if styling.MatchString(line) {
				t.Errorf("%s:%d styles text outside internal/theme: %s", rel, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if direct != 1 {
		t.Errorf("internal/theme calls lipgloss.Color %d times; colours go through ansi(n), its one call", direct)
	}
	if scanned < 10 {
		t.Fatalf("scanned only %d Go files from %s; is the root right?", scanned, root)
	}
}
