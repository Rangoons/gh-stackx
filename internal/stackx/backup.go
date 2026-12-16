package stackx

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

const keepBackups = 10

// backupIDs lists backup ids, oldest first.
func (a *App) backupIDs() []string {
	out, _ := a.Git.Run("for-each-ref", "--format=%(refname)", "refs/stackx/backup/")
	seen := map[string]bool{}
	var ids []string
	for _, r := range strings.Split(out, "\n") {
		rest, ok := strings.CutPrefix(r, "refs/stackx/backup/")
		if !ok {
			continue
		}
		id, _, _ := strings.Cut(rest, "/")
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

// newBackup saves branch tips under a new id and keeps the newest 10 ids.
// entries are name, sha pairs; an empty sha is skipped.
func (a *App) newBackup(entries [][2]string) {
	a.backupID = fmt.Sprintf("%s-%d", a.Now().Format("20060102-150405"), os.Getpid())
	if !a.addToBackup(entries) {
		return
	}
	ids := a.backupIDs()
	if len(ids) <= keepBackups {
		return
	}
	var del strings.Builder
	for _, id := range ids[:len(ids)-keepBackups] {
		out, _ := a.Git.Run("for-each-ref", "--format=delete %(refname)", "refs/stackx/backup/"+id+"/")
		del.WriteString(out + "\n")
	}
	a.Git.RunInput(del.String(), "update-ref", "--stdin")
}

// addToBackup saves branch tips under the current backup id. It reports
// whether it saved any.
func (a *App) addToBackup(entries [][2]string) bool {
	var in strings.Builder
	for _, e := range entries {
		if e[1] != "" {
			fmt.Fprintf(&in, "update refs/stackx/backup/%s/%s %s\n", a.backupID, e[0], e[1])
		}
	}
	if in.Len() == 0 {
		return false
	}
	a.Git.RunInput(in.String(), "update-ref", "--stdin")
	return true
}

// backupTips lists branch's tips in every backup, oldest backup first.
func (a *App) backupTips(branch string) []string {
	out, _ := a.Git.Run("for-each-ref", "--format=%(refname) %(objectname)", "refs/stackx/backup/")
	var tips []string
	for _, line := range strings.Split(out, "\n") {
		ref, sha, _ := strings.Cut(line, " ")
		rest, _ := strings.CutPrefix(ref, "refs/stackx/backup/")
		if _, b, ok := strings.Cut(rest, "/"); ok && b == branch {
			tips = append(tips, sha)
		}
	}
	return tips
}

// otherWorktreeBranches lists branches checked out in other worktrees: those
// must not be moved from here.
func (a *App) otherWorktreeBranches() map[string]bool {
	here, _ := a.Git.Run("rev-parse", "--show-toplevel")
	out, _ := a.Git.Run("worktree", "list", "--porcelain")
	other := map[string]bool{}
	path := ""
	for _, line := range strings.Split(out, "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			path = p
		} else if b, ok := strings.CutPrefix(line, "branch refs/heads/"); ok && path != here {
			other[b] = true
		}
	}
	return other
}

// backupTaken is when backup id was taken: its id starts with the local time
// (newBackup, and the bash version's date +%Y%m%d-%H%M%S). ok is false when it
// doesn't.
func backupTaken(id string) (t time.Time, ok bool) {
	if len(id) < 15 {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("20060102-150405", id[:15], time.Local)
	return t, err == nil
}

// backupAge is how long before now backup id was taken, in its largest whole
// unit: "just now", "5m ago", "3h ago", "2d ago"; "" when its id doesn't say.
func backupAge(id string, now time.Time) string {
	t, ok := backupTaken(id)
	if !ok {
		return ""
	}
	switch d := now.Sub(t); {
	case d < time.Minute:
		return "just now" // a clock behind the one that took it, too
	case d < time.Hour:
		return sprintf("%dm ago", int(d/time.Minute))
	case d < 24*time.Hour:
		return sprintf("%dh ago", int(d/time.Hour))
	default:
		return sprintf("%dd ago", int(d/(24*time.Hour)))
	}
}
