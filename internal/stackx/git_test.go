package stackx

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestParseRangeDiff(t *testing.T) {
	out := strings.Join([]string{
		"1:  aaaaaaa = 1:  bbbbbbb same commit",
		"2:  ccccccc ! 2:  ddddddd edited commit",
		"-:  ------- > 3:  eeeeeee local only",
		"3:  fffffff < -:  ------- github only",
		"4:  1111111 < -:  ------- github only too",
		"    @@ not a commit line",
	}, "\n")
	got := ParseRangeDiff(out)
	want := RDCounts{Same: 1, Changed: 1, LocalOnly: 1, RemoteOnly: 2}
	if got != want {
		t.Fatalf("ParseRangeDiff = %+v, want %+v", got, want)
	}
	if got.Identical() {
		t.Fatal("Identical() = true with changes")
	}
	if !ParseRangeDiff("").Identical() {
		t.Fatal("empty output should be identical")
	}
}

func TestParseShortstat(t *testing.T) {
	tests := []struct {
		in   string
		want Stat
	}{
		{" 3 files changed, 10 insertions(+), 2 deletions(-)", Stat{3, 10, 2, true}},
		{" 1 file changed, 1 insertion(+)", Stat{1, 1, 0, true}},
		{" 1 file changed, 4 deletions(-)", Stat{1, 0, 4, true}},
		{"", Stat{0, 0, 0, true}},
	}
	for _, tt := range tests {
		if got := ParseShortstat(tt.in); got != tt.want {
			t.Errorf("ParseShortstat(%q) = %+v, want %+v", tt.in, got, tt.want)
		}
	}
}

func TestStatString(t *testing.T) {
	if s := (Stat{}).String(); s != "-" {
		t.Errorf("unknown stat = %q, want -", s)
	}
	if s := (Stat{2, 5, 1, true}).String(); s != "2f +5 -1" {
		t.Errorf("stat = %q", s)
	}
}

func TestRepoFromURL(t *testing.T) {
	for _, url := range []string{
		"git@github.com:octo/repo.git",
		"https://github.com/octo/repo.git",
		"https://github.com/octo/repo",
		"ssh://git@github.com/octo/repo.git",
	} {
		if o, r := repoFromURL(url); o != "octo" || r != "repo" {
			t.Errorf("repoFromURL(%q) = %q, %q", url, o, r)
		}
	}
}

// repo is a throwaway git repository for tests.
type repo struct {
	t   *testing.T
	git *Git
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	for k, v := range map[string]string{
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com",
		"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com",
		"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
	} {
		t.Setenv(k, v)
	}
	r := &repo{t: t, git: &Git{Dir: dir}}
	r.run("init", "-q", "-b", "main")
	r.commit("init", "f", "a\n")
	return r
}

func (r *repo) run(args ...string) string {
	r.t.Helper()
	out, err := r.git.Run(args...)
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

// commit writes file with content and commits it on the current branch.
func (r *repo) commit(msg, file, content string) string {
	r.t.Helper()
	if err := os.WriteFile(r.git.Dir+"/"+file, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.run("add", file)
	r.run("commit", "-q", "-m", msg)
	return r.run("rev-parse", "HEAD")
}

func TestPickBase(t *testing.T) {
	r := newRepo(t)
	c1 := r.commit("c1", "f", "1\n")
	c2 := r.commit("c2", "f", "2\n")
	tip := r.commit("c3", "f", "3\n")
	r.run("switch", "-q", "-c", "side", c1)
	side := r.commit("side", "g", "x\n")

	tests := []struct {
		name  string
		cands []string
		want  string
	}{
		{"latest ancestor wins", []string{c1, c2}, c2},
		{"earlier stays when later is older", []string{c2, c1}, c2},
		{"non-ancestors skipped", []string{side, c1}, c1},
		{"empty skipped", []string{"", c1}, c1},
		{"none", []string{side}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := r.git.PickBase(tip, tt.cands...); got != tt.want {
				t.Errorf("PickBase = %s, want %s", short(got), short(tt.want))
			}
		})
	}
}

// TestLayerBaseParentAmended pins the fix for pull replaying a lower layer's
// commits: GitHub's c2 was amended, so GitHub's c3 no longer contains it, and
// c3's base must come from c2's last sync point rather than trunk.
func TestLayerBaseParentAmended(t *testing.T) {
	r := newRepo(t)
	main := r.run("rev-parse", "HEAD")
	r.run("switch", "-q", "-c", "c2")
	oldC2 := r.commit("c2", "g", "v1\n")
	r.run("switch", "-q", "-c", "c3")
	c3 := r.commit("c3", "h", "3\n")
	r.run("switch", "-q", "c2")
	r.run("commit", "-q", "--amend", "-m", "c2 amended")
	newC2 := r.run("rev-parse", "HEAD")

	a := &App{Git: r.git, rt: main}
	if got := a.layerBase(c3, newC2, main); got != main {
		t.Fatalf("without sync candidates base = %s, want trunk %s (the old bug)", short(got), short(main))
	}
	if got := a.layerBase(c3, newC2, oldC2, main); got != oldC2 {
		t.Fatalf("with c2's sync point base = %s, want old c2 %s", short(got), short(oldC2))
	}
}

// TestRangeDiffPairsReplayedSmallCommits pins bug 2 (#10): a layer replayed onto
// a parent that changed the lines around its small commits must count those
// commits as edited, not as one GitHub-only and one local-only commit each.
func TestRangeDiffPairsReplayedSmallCommits(t *testing.T) {
	r := newRepo(t)
	r.commit("base", "f3", "line1\nline2\nline3\n")
	oldParent := r.run("rev-parse", "HEAD")
	r.run("switch", "-q", "-c", "github")
	r.commit("b3: edit f3", "f3", "line1\nline2\nline3\nb3 change\n")
	r.commit("b3: touch f4", "f4", "x\n")
	github := r.commit("b3: more", "f3", "line1\nline2\nline3\nb3 change\nb3 more\n")

	r.run("switch", "-q", "-c", "local", oldParent)
	newParent := r.commit("b2: teammate edits f3", "f3", "line1\nline2 TEAMMATE\nline3\n")
	r.commit("b3: edit f3", "f3", "line1\nline2 TEAMMATE\nline3\nb3 change\n")
	r.commit("b3: touch f4", "f4", "x\n")
	local := r.commit("b3: more", "f3", "line1\nline2 TEAMMATE\nline3\nb3 change\nb3 more\n")

	got := r.git.RangeDiff(oldParent, github, newParent, local)
	want := RDCounts{Same: 1, Changed: 2}
	if got != want {
		t.Fatalf("RangeDiff = %+v, want %+v", got, want)
	}
}

// TestRangeDiffKeepsUnrelatedCommitsApart guards the creation factor chosen for
// bug 2: two unrelated commits (different files, different messages) on the
// two sides are one remote-only and one local-only commit, not one edited.
func TestRangeDiffKeepsUnrelatedCommitsApart(t *testing.T) {
	r := newRepo(t)
	base := r.run("rev-parse", "HEAD")
	r.run("switch", "-q", "-c", "github")
	github := r.commit("add the parser", "parser.txt", "parse one\nparse two\n")
	r.run("switch", "-q", "-c", "local", base)
	local := r.commit("fix the login page", "login.txt", "login fix\n")

	got := r.git.RangeDiff(base, github, base, local)
	want := RDCounts{LocalOnly: 1, RemoteOnly: 1}
	if got != want {
		t.Fatalf("RangeDiff = %+v, want %+v", got, want)
	}
}
