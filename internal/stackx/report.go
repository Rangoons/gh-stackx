package stackx

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Rangoons/gh-stackx/internal/theme"
)

// The --json report: the contract is docs/json.md. Renaming or removing a
// field, or changing what one means, bumps reportVersion; adding one doesn't.
const reportVersion = 1

// report is what status, pull, push and prune print with --json.
type report struct {
	Version  int           `json:"version"`
	Command  string        `json:"command"`
	Trunk    trunkReport   `json:"trunk"`
	Remote   string        `json:"remote"`
	Verdict  string        `json:"verdict"`
	Next     string        `json:"next"`
	Shape    string        `json:"shape"`
	Layers   []layerReport `json:"layers"`
	Warnings []string      `json:"warnings"`
	Pull     *pullReport   `json:"pull,omitempty"`
	Push     *pushReport   `json:"push,omitempty"`
	Prune    *pruneReport  `json:"prune,omitempty"`
}

type trunkReport struct {
	Name   string `json:"name"`
	Behind int    `json:"behind"` // commits local trunk lacks from the remote's
}

type layerReport struct {
	Name        string       `json:"name"`
	Current     bool         `json:"current"`
	PR          *prReport    `json:"pr"`
	State       string       `json:"state"`
	Rebased     bool         `json:"rebased"`
	Prunable    bool         `json:"prunable"`
	NotOnParent bool         `json:"notOnParent"`
	Commits     commitCounts `json:"commits"`
	PullChoice  string       `json:"pullChoice"`
	Why         *string      `json:"why"`
	Diff        diffReport   `json:"diff"`
	Local       *sideReport  `json:"local"`
	Remote      *sideReport  `json:"remote"`
	LastSync    *sideReport  `json:"lastSync"`
}

type prReport struct {
	Number int     `json:"number"`
	URL    *string `json:"url"`
	Owner  *string `json:"owner"`
	Mine   *bool   `json:"mine"`
}

type commitCounts struct {
	Local  int `json:"local"`
	Remote int `json:"remote"`
	Edited int `json:"edited"`
}

type diffReport struct {
	Now       *diffSize `json:"now"`
	AfterPush *diffSize `json:"afterPush"`
}

type diffSize struct {
	Files     int `json:"files"`
	Additions int `json:"additions"`
	Deletions int `json:"deletions"`
}

type sideReport struct {
	Head string  `json:"head"`
	Base *string `json:"base"`
}

type pullReport struct {
	Applied       bool            `json:"applied"`
	Backup        *string         `json:"backup"`
	Moved         []string        `json:"moved"`
	ShapeImported bool            `json:"shapeImported"`
	Conflict      *conflictReport `json:"conflict"`
	// With --autostash, when changes were stashed: "stashed" (pull paused, the
	// stash held), "restored" or "kept" (restoring conflicted).
	Autostash string `json:"autostash,omitempty"`
}

type conflictReport struct {
	Layer string   `json:"layer"`
	Files []string `json:"files"`
}

type pushReport struct {
	Applied bool        `json:"applied"`
	Layers  []pushEntry `json:"layers"`
}

type pushEntry struct {
	Name    string     `json:"name"`
	Kind    *string    `json:"kind"`
	Blocked *pushBlock `json:"blocked"`
}

type pushBlock struct {
	Reason   string  `json:"reason"`
	Override *string `json:"override"`
}

type pruneReport struct {
	Applied bool         `json:"applied"`
	Backup  *string      `json:"backup"`
	Deleted []string     `json:"deleted"`
	Kept    []keptBranch `json:"kept"`
}

type keptBranch struct {
	Name string `json:"name"`
	Why  string `json:"why"`
}

// restoreReport is restore's own JSON: it doesn't read the stack.
type restoreReport struct {
	Version  int            `json:"version"`
	Command  string         `json:"command"`
	Backups  []backupReport `json:"backups"`
	Restored *string        `json:"restored"`
}

type backupReport struct {
	ID       string   `json:"id"`
	Created  string   `json:"created"`
	Branches []string `json:"branches"`
}

// reported runs a command. With --json it then prints the command's report on
// stdout when the command ends with exit 0, 3 or 4; on any other exit stdout
// stays empty, and the warnings the report would have held go to stderr.
func (a *App) reported(command string, run func() error) error {
	a.command = command
	err := run()
	if !a.Opt.JSON {
		return err
	}
	switch exitCode(err) {
	case 0, 3, 4:
		if rerr := a.writeReport(); rerr != nil {
			return rerr
		}
		return err
	}
	for _, w := range dedupe(a.warnings) {
		fmt.Fprintf(a.Err, "warning: %s\n", w)
	}
	return err
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *ExitError
	if errors.As(err, &ee) {
		return ee.Code
	}
	return 1
}

// survey classifies every layer, decides its pull choice and reads its PR, as
// the refs stand now. loadShape runs before it, so the remote's extra layers
// are among a.layers.
func (a *App) survey() error {
	if err := a.classifyAll(); err != nil {
		return err
	}
	if err := a.decideAll(); err != nil {
		return err
	}
	a.loadPRs()
	a.surveyed = true
	return nil
}

// writeReport prints the command's report. Commands that didn't survey the
// stack (prune, pull --abort), or changed it since (an applied push or prune),
// survey it here, so the report describes the stack after the run.
func (a *App) writeReport() error {
	var v any = a.restoreOut
	if a.command != "restore" {
		if a.layers == nil {
			if a.remote == "" {
				if err := a.resolveRemote(); err != nil {
					return err
				}
			}
			if err := a.loadStack(); err != nil {
				return err
			}
		}
		if !a.shapeLoaded {
			a.loadShape()
		}
		if !a.surveyed {
			if err := a.survey(); err != nil {
				return err
			}
		}
		v = a.report()
	}
	enc := json.NewEncoder(a.Report)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// report is the shared report for the stack as surveyed.
func (a *App) report() report {
	r := report{
		Version:  reportVersion,
		Command:  a.command,
		Trunk:    trunkReport{Name: a.trunk},
		Remote:   a.remote,
		Verdict:  a.verdict().slug(),
		Shape:    shapeSlug(a.shape.cmp),
		Layers:   []layerReport{},
		Warnings: dedupe(a.warnings),
		Pull:     a.pullOut,
		Push:     a.pushOut,
		Prune:    a.pruneOut,
	}
	if a.lt != "" {
		r.Trunk.Behind = a.Git.Count(a.lt + ".." + a.rt)
	}
	r.Next, _, _ = a.nextStep()
	if r.Next == nextPrune {
		r.Next = nextNone
	}
	synced := a.lastSyncs()
	for i := range a.layers {
		r.Layers = append(r.Layers, a.layerReport(i, synced))
	}
	return r
}

// shapeSlug is the shape comparison as the report spells it.
func shapeSlug(cmp string) string {
	switch cmp {
	case shapeEqual:
		return "same"
	case "":
		return "unknown"
	}
	return cmp
}

// lastSyncs reads refs/stackx/synced* afresh: unlike a.ref's snapshot, it sees
// the last syncs this run recorded.
func (a *App) lastSyncs() map[string]string {
	refs := map[string]string{}
	out, _ := a.Git.Run("for-each-ref", "--format=%(refname) %(objectname)", "refs/stackx/synced", "refs/stackx/synced-base")
	for _, line := range strings.Split(out, "\n") {
		if name, sha, ok := strings.Cut(line, " "); ok {
			refs[name] = sha
		}
	}
	return refs
}

// layerReport is layer i as the report shows it.
func (a *App) layerReport(i int, synced map[string]string) layerReport {
	ly := a.layers[i]
	lr := layerReport{
		Name:        ly.Name,
		Current:     ly.Name == a.current,
		PR:          a.prReport(ly),
		State:       slug(a.styles().Word(ly.State)),
		Rebased:     ly.Rebased,
		Prunable:    ly.State == theme.Merged && ly.L != "",
		NotOnParent: ly.NotOnParent,
		Commits:     commitCounts{Local: ly.LO, Remote: ly.RO, Edited: ly.Mod},
		PullChoice:  slug(pullWord(ly)),
		Why:         orNull(ly.Why),
		Local:       sideOf(ly.L, ly.LB),
		Remote:      sideOf(ly.R, ly.RB),
		LastSync:    sideOf(synced["refs/stackx/synced/"+ly.Name], synced["refs/stackx/synced-base/"+ly.Name]),
	}
	// Every commit of a layer on one side only is that side's alone.
	switch {
	case ly.State == theme.New && ly.LB != "":
		lr.Commits.Local = a.Git.Count(ly.LB + ".." + ly.L)
	case ly.State == theme.RemoteOnly && ly.RB != "":
		lr.Commits.Remote = a.Git.Count(ly.RB + ".." + ly.R)
	}
	if ly.PR.Known {
		lr.Diff.Now = sizeOf(ly.PR)
	}
	if g := groupOf(ly); g == groupPush || g == groupDecide { // as status's cards show it
		lr.Diff.AfterPush = sizeOf(a.Git.PRStat(a.pushedParent(i), ly.L))
	}
	return lr
}

func (a *App) prReport(ly *Layer) *prReport {
	n, err := strconv.Atoi(ly.PRNum)
	if err != nil {
		return nil
	}
	pr := &prReport{Number: n, URL: orNull(ly.PRURL)}
	if owner, yours := a.layerOwner(ly); owner != "" {
		pr.Owner = &owner
		if a.viewer != "" {
			pr.Mine = &yours
		}
	}
	return pr
}

func sizeOf(s Stat) *diffSize {
	return &diffSize{Files: s.Files, Additions: s.Add, Deletions: s.Del}
}

// sideOf is one copy of a layer, or null when it has no branch.
func sideOf(head, base string) *sideReport {
	if head == "" {
		return nil
	}
	return &sideReport{Head: head, Base: orNull(base)}
}

func orNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// slug is a GLOSSARY word as the report spells it: "in sync" is "in-sync".
func slug(word string) string { return strings.ReplaceAll(word, " ", "-") }

// dedupe drops repeats, keeping the first of each; never nil, so the report
// prints [] rather than null.
func dedupe(list []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
