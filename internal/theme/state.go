package theme

// State is a layer's state, as GLOSSARY.md defines them.
type State int

const (
	InSync State = iota
	Ahead
	Behind
	Restacked
	Diverged
	New
	RemoteOnly
	Missing
	Merged
)

// States lists every state, in the order above.
var States = []State{InSync, Ahead, Behind, Restacked, Diverged, New, RemoteOnly, Missing, Merged}

var stateWords = [...]string{"in sync", "ahead", "behind", "restacked", "diverged", "new", "remote-only", "missing", "merged"}

// Glyphs from the status prototype (#6).
var stateGlyphs = [...]string{"✓", "↑", "↓", "↻", "⇅", "+", "⇣", "?", "●"}

// Word is the state's name, as GLOSSARY.md spells it.
func (t *Theme) Word(s State) string { return stateWords[s] }

// Glyph is the state's mark, coloured by which side it concerns.
func (t *Theme) Glyph(s State) string { return t.stateStyle(s).Render(stateGlyphs[s]) }

func (t *Theme) stateStyle(s State) Style {
	switch s {
	case InSync:
		return t.Ok
	case Ahead, New:
		return t.Push
	case Behind, Restacked, RemoteOnly:
		return t.Pull
	case Diverged, Missing:
		return t.Decide
	}
	return t.Muted
}

// Step is how far a step of work has got, such as one of pull's replays.
type Step int

const (
	Running Step = iota
	Done
	Failed
)

// Steps lists every step, in the order above.
var Steps = []Step{Running, Done, Failed}

var stepMarks = [...]string{"○", "✓", "✗"}

// Mark is the step's glyph, coloured by how it went.
func (t *Theme) Mark(s Step) string {
	return [...]Style{Running: t.Muted, Done: t.Ok, Failed: t.Decide}[s].Render(stepMarks[s])
}
