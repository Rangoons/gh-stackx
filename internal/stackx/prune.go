package stackx

import (
	"fmt"
	"strings"
	"time"
)

var sprintf = fmt.Sprintf

// Prune deletes local branches of merged PRs, like `gh stack sync --prune` without the sync.
func (a *App) Prune() error { return a.reported("prune", a.prune) }

func (a *App) prune() error {
	a.pruneOut = &pruneReport{Deleted: []string{}, Kept: []keptBranch{}}
	if err := a.resolveRemote(); err != nil {
		return err
	}
	if err := a.loadStack(); err != nil {
		return err
	}
	other := a.otherWorktreeBranches()
	var targets []string
	firstActive := ""
	for _, ly := range a.layers {
		if !ly.Merged {
			if firstActive == "" {
				firstActive = ly.Name
			}
			continue
		}
		if a.Git.Rev("refs/heads/"+ly.Name) == "" {
			continue
		}
		if other[ly.Name] {
			const why = "checked out in another worktree"
			a.pruneOut.Kept = append(a.pruneOut.Kept, keptBranch{ly.Name, why})
			a.printf("Keeping %s: %s\n", ly.Name, why)
			continue
		}
		targets = append(targets, ly.Name)
	}
	if len(targets) == 0 {
		a.pruneOut.Applied = a.Opt.Yes
		a.println("No merged branches to prune.")
		return nil
	}
	a.pruneOut.Deleted = targets // the plan, until the branches go
	a.println("Merged on GitHub, still local:")
	for _, t := range targets {
		a.printf("  %s\n", t)
	}
	if err := a.confirm(sprintf("Delete these %d local branches?", len(targets)), "delete them"); err != nil {
		return err
	}
	var backup [][2]string
	for _, t := range targets {
		backup = append(backup, [2]string{t, a.Git.Rev("refs/heads/" + t)})
	}
	a.newBackup(backup)
	a.pruneOut.Applied, a.pruneOut.Backup, a.pruneOut.Deleted = true, &a.backupID, []string{}
	if contains(targets, a.current) {
		to := firstActive
		if to == "" {
			to = a.trunk
		}
		if _, err := a.Git.Run("switch", "--quiet", to); err != nil {
			return die("%v", err)
		}
	}
	for _, t := range targets {
		if _, err := a.Git.Run("branch", "--quiet", "-D", t); err == nil {
			a.pruneOut.Deleted = append(a.pruneOut.Deleted, t)
			a.printf("Deleted %s\n", t)
		}
	}
	a.printf("Backup: %s (gh stackx restore %s)\n", a.backupID, a.backupID)
	return nil
}

// Restore lists backups, or resets branches to one.
func (a *App) Restore() error { return a.reported("restore", a.restore) }

func (a *App) restore() error {
	backups := a.backups()
	a.restoreOut = &restoreReport{Version: reportVersion, Command: "restore", Backups: backups}
	if a.backupID == "" {
		if len(backups) == 0 {
			a.println("No backups.")
			return nil
		}
		a.println("Backups (branches, id):")
		for _, b := range backups {
			a.printf("%4d %s\n", len(b.Branches), b.ID)
		}
		a.println("Restore one with: gh stackx restore <id>")
		return nil
	}
	if a.rebaseInProgress() {
		return die("a git rebase is in progress")
	}
	if err := a.requireClean(); err != nil {
		return err
	}
	orig, _ := a.Git.Run("symbolic-ref", "-q", "--short", "HEAD")
	other := a.otherWorktreeBranches()
	prefix := "refs/stackx/backup/" + a.backupID + "/"
	out, _ := a.Git.Run("for-each-ref", "--format=%(refname) %(objectname)", prefix)
	var in strings.Builder
	count, curMoves := 0, false
	for _, line := range strings.Split(out, "\n") {
		ref, sha, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		name := strings.TrimPrefix(ref, prefix)
		cur := a.Git.Rev("refs/heads/" + name)
		if cur == sha {
			continue
		}
		if other[name] {
			return die("%s is checked out in another worktree", name)
		}
		shown := cur
		if shown == "" {
			shown = "none"
		}
		a.printf("  %s: %s -> %s\n", name, short(shown), short(sha))
		if cur != "" {
			fmt.Fprintf(&in, "update refs/heads/%s %s %s\n", name, sha, cur)
		} else {
			fmt.Fprintf(&in, "create refs/heads/%s %s\n", name, sha)
		}
		if name == orig {
			curMoves = true
		}
		count++
	}
	if count == 0 {
		a.printf("Branches already match backup %s (or it does not exist).\n", a.backupID)
		return nil
	}
	if err := a.confirm(sprintf("Reset %d branches to backup %s?", count, a.backupID), "reset them"); err != nil {
		return err
	}
	if curMoves {
		a.Git.Run("switch", "--quiet", "--detach")
	}
	if _, err := a.Git.RunInput(in.String(), "update-ref", "--stdin"); err != nil {
		return die("%v", err)
	}
	if orig != "" {
		a.Git.Run("switch", "--quiet", orig)
	}
	a.restoreOut.Restored = &a.backupID
	a.printf("Restored %d branches from %s.\n", count, a.backupID)
	return nil
}

// backups lists every backup, oldest first, with the branches it holds.
func (a *App) backups() []backupReport {
	out, _ := a.Git.Run("for-each-ref", "--format=%(refname)", "refs/stackx/backup/")
	branches := map[string][]string{}
	for _, r := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(r, "refs/stackx/backup/"); ok {
			id, b, _ := strings.Cut(rest, "/")
			branches[id] = append(branches[id], b)
		}
	}
	list := []backupReport{}
	for _, id := range a.backupIDs() {
		list = append(list, backupReport{ID: id, Created: backupTime(id), Branches: branches[id]})
	}
	return list
}

// backupTime is when backup id was taken, in UTC: its id starts with the local
// time (newBackup), "" if it doesn't.
func backupTime(id string) string {
	if len(id) < 15 {
		return ""
	}
	t, err := time.ParseInLocation("20060102-150405", id[:15], time.Local)
	if err != nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
