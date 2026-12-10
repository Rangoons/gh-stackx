package stackx

import (
	"fmt"
	"os/exec"
	"strings"
)

// Shape comparison results (GLOSSARY.md: shape, extends, shapes differ).
const (
	shapeUnknown = ""        // not checked: nothing submitted, no stack on the remote, or the check failed
	shapeEqual   = "equal"   // the remote's shape is yours
	shapeExtends = "extends" // the remote's shape is yours with more layers on top
	shapeDiffers = "differs" // removed, reordered, or both sides added
)

// remoteShape is the stack's shape on the remote, as loadShape found it.
type remoteShape struct {
	cmp            string   // vs yours: shapeEqual, shapeExtends, shapeDiffers or shapeUnknown
	stack          int      // the stack's number on the remote
	names          []string // the remote's layers, bottom first
	unsubmittedTop []string // unsubmitted local layers above where the remote's extra layers go
}

const shapesDifferMsg = "the remote's stack differs from yours: run gh stack sync"

// compareShape compares the local layers with the remote's layer names, both
// bottom first. Unsubmitted local layers (no PR) on top don't count. When the
// remote's shape extends yours, extra lists the layers only the remote has.
func compareShape(local []*Layer, remote []string) (shape string, extra []string) {
	n := len(local)
	for n > 0 && local[n-1].PRNum == "" {
		n--
	}
	if len(remote) < n {
		return shapeDiffers, nil
	}
	for i := 0; i < n; i++ {
		if local[i].Name != remote[i] {
			return shapeDiffers, nil
		}
	}
	if len(remote) == n {
		return shapeEqual, nil
	}
	return shapeExtends, append([]string(nil), remote[n:]...)
}

// remoteStack is one entry of the stacks API response
// (GET repos/{owner}/{repo}/stacks?pull_request=N).
type remoteStack struct {
	Number       int `json:"number"`
	PullRequests []struct {
		Number   int     `json:"number"`
		MergedAt *string `json:"merged_at"`
		Head     struct {
			Ref string `json:"ref"`
			Sha string `json:"sha"`
		} `json:"head"`
	} `json:"pull_requests"`
}

// loadShape reads the stack's shape from the remote's stacks API (one call,
// keyed by any PR in the stack) and compares it with the local one. When the
// remote's shape extends yours, its extra layers join a.layers as Extra
// (remote-only) layers, so status, push and a dry-run pull see them. A failed
// call is a warning: stackx carries on with the local shape.
func (a *App) loadShape() {
	a.shape = remoteShape{}
	hook := "STACKX_STACKS_JSON"
	if ghSkipped(hook) {
		return
	}
	pr := ""
	for _, l := range a.layers {
		if l.PRNum != "" {
			pr = l.PRNum
			break
		}
	}
	if pr == "" {
		return // nothing submitted: the remote has no stack to compare with
	}
	var stacks []remoteStack
	if !a.ghAPI(hook, "couldn't check the stack's shape on the remote", func(owner, repo string) []string {
		return []string{fmt.Sprintf("repos/%s/%s/stacks?pull_request=%s", owner, repo, pr)}
	}, &stacks) {
		return
	}
	if len(stacks) == 0 || len(stacks[0].PullRequests) == 0 {
		return // the PR isn't in a stack on the remote
	}
	rs := stacks[0]
	a.shape.stack = rs.Number
	for _, p := range rs.PullRequests {
		a.shape.names = append(a.shape.names, p.Head.Ref)
	}
	var extra []string
	a.shape.cmp, extra = compareShape(a.layers, a.shape.names)
	if a.shape.cmp != shapeExtends {
		return
	}
	// Extra layers go above the last submitted layer, below unsubmitted local ones.
	at := len(a.layers)
	for at > 0 && a.layers[at-1].PRNum == "" {
		at--
	}
	a.shape.unsubmittedTop = nil
	for _, l := range a.layers[at:] {
		a.shape.unsubmittedTop = append(a.shape.unsubmittedTop, l.Name)
	}
	var add []*Layer
	for _, p := range rs.PullRequests[len(rs.PullRequests)-len(extra):] {
		add = append(add, &Layer{Name: p.Head.Ref, PRNum: fmt.Sprint(p.Number), JHead: p.Head.Sha,
			Merged: p.MergedAt != nil && *p.MergedAt != "", Extra: true})
	}
	rest := append([]*Layer(nil), a.layers[at:]...)
	a.layers = append(append(a.layers[:at], add...), rest...)
}

// extraNames lists the layers only the remote's shape has.
func (a *App) extraNames() []string {
	var out []string
	for _, l := range a.layers {
		if l.Extra {
			out = append(out, l.Name)
		}
	}
	return out
}

// shapeLine is a shape as "b1 -> b2 -> b3".
func shapeLine(names []string) string { return strings.Join(names, " -> ") }

func (a *App) localNames() []string {
	var out []string
	for _, l := range a.layers {
		if !l.Extra {
			out = append(out, l.Name)
		}
	}
	return out
}

// printShapesDiffer shows both shapes.
func (a *App) printShapesDiffer() {
	a.println("The remote's stack differs from yours:")
	a.printf("  local:  %s\n", shapeLine(a.localNames()))
	a.printf("  remote: %s\n", shapeLine(a.shape.names))
}

// importShape brings the remote's extra layers into the local stack: after a
// backup, `gh stack unstack --local` then `gh stack checkout <stack-number>`
// (checkout alone refuses when shapes differ), then back to the branch you
// were on. It never writes gh-stack's stack file and never runs gh stack sync,
// which rebases and pushes. Unpushed local commits stay on their branches.
func (a *App) importShape() error {
	extra := a.extraNames()
	if len(a.shape.unsubmittedTop) > 0 {
		return die("the remote's stack has layers yours lacks (%s), above where your unsubmitted layers sit (%s); adding them would drop those from your stack: remove them from it first, or use gh stack sync",
			strings.Join(extra, ", "), strings.Join(a.shape.unsubmittedTop, ", "))
	}
	var backup [][2]string
	for _, l := range a.layers {
		if l.Extra {
			continue
		}
		sha, _ := a.Git.Run("rev-parse", "-q", "--verify", "refs/heads/"+l.Name)
		backup = append(backup, [2]string{l.Name, sha})
	}
	a.newBackup(backup)
	a.printf("Adding the remote's layers %s to your stack (gh stack unstack --local; gh stack checkout %d). Backup: %s\n",
		strings.Join(extra, ", "), a.shape.stack, a.backupID)
	if err := a.ghStack("unstack", "--local"); err != nil {
		return die("gh stack unstack --local failed; nothing changed")
	}
	num := fmt.Sprint(a.shape.stack)
	if err := a.ghStack("checkout", num); err != nil {
		return die("gh stack checkout %s failed after gh stack unstack --local: your stack is no longer tracked locally. Run gh stack checkout %s; branches are untouched (backup %s)",
			num, num, a.backupID)
	}
	if a.current != "" {
		if _, err := a.Git.Run("switch", "--quiet", a.current); err != nil {
			a.warn("could not switch back to %s", a.current)
		}
	}
	return nil
}

// ghStack runs `gh stack <args>`, passing its output through to stderr.
func (a *App) ghStack(args ...string) error {
	cmd := exec.Command("gh", append([]string{"stack"}, args...)...)
	cmd.Dir = a.Git.Dir
	cmd.Stdout, cmd.Stderr = a.Err, a.Err
	return cmd.Run()
}
