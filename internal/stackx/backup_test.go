package stackx

import (
	"strings"
	"testing"
	"time"
)

// restore's list gives each backup its age, in the largest whole unit (#28).
func TestBackupAge(t *testing.T) {
	// A backup id starts with the local time it was taken (newBackup).
	taken := time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local)
	for _, tt := range []struct {
		name  string
		since time.Duration
		want  string
	}{
		{"taken this second", 0, "just now"},
		{"under a minute", 59 * time.Second, "just now"},
		{"a minute", time.Minute, "1m ago"},
		{"under an hour", 59*time.Minute + 59*time.Second, "59m ago"},
		{"an hour", time.Hour, "1h ago"},
		{"hours, rounded down", 3*time.Hour + 40*time.Minute, "3h ago"},
		{"under a day", 23*time.Hour + 59*time.Minute, "23h ago"},
		{"a day", 24 * time.Hour, "1d ago"},
		{"days, rounded down", 71 * time.Hour, "2d ago"},
		{"weeks are still days", 40 * 24 * time.Hour, "40d ago"},
		{"in the future (another machine's clock)", -5 * time.Minute, "just now"},
	} {
		if got := backupAge("20260101-000000-4242", taken.Add(tt.since)); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
	if got := backupAge("before-the-port", taken); got != "" {
		t.Errorf("an id without a time: %q, want no age", got)
	}
}

func TestNowSetDirectly(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	a := &App{Now: func() time.Time { return at }}
	if !a.now().Equal(at) {
		t.Fatalf("now() = %v, want %v", a.now(), at)
	}
	if got := (&App{}).now(); got.IsZero() {
		t.Fatal("now() without Now should fall back to the wall clock")
	}
	r := newRepo(t)
	a.Git = r.git
	a.newBackup([][2]string{{"b", r.run("rev-parse", "HEAD")}})
	if want := "20260102-030405-"; !strings.HasPrefix(a.backupID, want) {
		t.Fatalf("backup id %q, want prefix %q", a.backupID, want)
	}
}
