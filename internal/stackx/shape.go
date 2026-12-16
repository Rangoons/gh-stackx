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

// remoteLayer is one layer of the remote's shape.
type remoteLayer struct {
	Name   string
	Merged bool
}

// compareShape compares the local layers with the remote's, both bottom
// first. Unsubmitted local layers (no PR) don't count, wherever they sit.
// Merged layers don't count either, on both sides: whether the stacks API
// still lists a merged PR is unknown (docs/research/gh-stack-capture.md
// captured no stacks API response), so a layer merged on either side is left
// out. When the remote's shape extends yours, extra lists the layers only the
// remote has.
func compareShape(local []*Layer, remote []remoteLayer) (shape string, extra []string) {
	merged := map[string]bool{}
	for _, l := range local {
		if l.Merged {
			merged[l.Name] = true
		}
	}
	for _, r := range remote {
		if r.Merged {
			merged[r.Name] = true
		}
	}
	var mine, theirs []string
	for _, l := range local {
		if l.PRNum != "" && !merged[l.Name] {
			mine = append(mine, l.Name)
		}
	}
	for _, r := range remote {
		if !merged[r.Name] {
			theirs = append(theirs, r.Name)
		}
	}
	if len(theirs) < len(mine) {
		return shapeDiffers, nil
	}
	for i := range mine {
		if mine[i] != theirs[i] {
			return shapeDiffers, nil
		}
	}
	if len(theirs) == len(mine) {
		return shapeEqual, nil
	}
	return shapeExtends, append([]string(nil), theirs[len(mine):]...)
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
	a.shape, a.shapeLoaded = remoteShape{}, true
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
	if !a.ghAPI(hook, "couldn't check the stack's shape on GitHub", func(owner, repo string) []string {
		return []string{fmt.Sprintf("repos/%s/%s/stacks?pull_request=%s", owner, repo, pr)}
	}, &stacks) {
		return
	}
	if len(stacks) == 0 || len(stacks[0].PullRequests) == 0 {
		return // the PR isn't in a stack on the remote
	}
	rs := stacks[0]
	a.shape.stack = rs.Number
	var remote []remoteLayer
	for _, p := range rs.PullRequests {
		a.shape.names = append(a.shape.names, p.Head.Ref)
		remote = append(remote, remoteLayer{Name: p.Head.Ref, Merged: p.MergedAt != nil && *p.MergedAt != ""})
	}
	var extra []string
	a.shape.cmp, extra = compareShape(a.layers, remote)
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
	for _, p := range rs.PullRequests {
		if contains(extra, p.Head.Ref) {
			add = append(add, &Layer{Name: p.Head.Ref, PRNum: fmt.Sprint(p.Number), JHead: p.Head.Sha, Extra: true})
		}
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

// bothShapes is the lines showing both shapes when they differ.
func (a *App) bothShapes() []string {
	return []string{
		"The remote's stack differs from yours:",
		"  local:  " + shapeLine(a.localNames()),
		"  remote: " + shapeLine(a.shape.names),
	}
}

func (a *App) printShapesDiffer() {
	for _, l := range a.bothShapes() {
		a.println(l)
	}
}

// checkImport refuses a pull when the remote's shape extends yours above
// unsubmitted local layers: adding the remote's layers would drop them.
func (a *App) checkImport() error {
	if a.shape.cmp != shapeExtends || len(a.shape.unsubmittedTop) == 0 {
		return nil
	}
	return die("the remote's stack has layers yours lacks (%s), above where your unsubmitted layers sit (%s); adding them would drop those from your stack: remove them from it first, or use gh stack sync",
		strings.Join(a.extraNames(), ", "), strings.Join(a.shape.unsubmittedTop, ", "))
}

// importShape adds the remote's extra layers to the local stack:
// `gh stack unstack --local` then `gh stack checkout <stack>` (checkout alone
// refuses when shapes differ), then back to the branch you were on. It never
// writes gh-stack's stack file and never runs gh stack sync, which rebases and
// pushes. finalizePull calls it once every replay has succeeded and every
// branch has moved, under the pull's backup; checkout keeps local commits.
func (a *App) importShape(stack int, added []string, orig string) error {
	a.printf("Adding the remote's layers %s to your stack (gh stack unstack --local; gh stack checkout %d). Backup: %s\n",
		strings.Join(added, ", "), stack, a.backupID)
	num := fmt.Sprint(stack)
	if err := a.ghStack("unstack", "--local"); err != nil {
		return die("gh stack unstack --local failed: branches have moved (backup %s), but %s isn't in your stack yet. Run gh stack unstack --local, then gh stack checkout %s",
			a.backupID, strings.Join(added, ", "), num)
	}
	if err := a.ghStack("checkout", num); err != nil {
		return die("gh stack checkout %s failed after gh stack unstack --local: your stack is no longer tracked locally. Run gh stack checkout %s; branches have moved (backup %s)",
			num, num, a.backupID)
	}
	if orig != "" {
		if _, err := a.Git.Run("switch", "--quiet", orig); err != nil {
			a.warn("could not switch back to %s", orig)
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
