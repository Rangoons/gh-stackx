package stackx

// outOfSyncMsg is push's refusal while pull would move a branch (decided in #4, built in #20).
const outOfSyncMsg = "the remote has changes you haven't pulled: run gh stackx pull"

// outOfSyncReason says why pull would move ly, in GLOSSARY.md's words, or ""
// when pull leaves it alone. It reads the pull choice decideAll made, so a
// layer kept local by an earlier `pull --keep` (its last sync is the remote's
// copy) doesn't count.
func outOfSyncReason(ly *Layer) string {
	switch ly.Src {
	case "ask":
		return "changed on both sides"
	case "remote":
		switch ly.Cls {
		case "behind", "remote-commits":
			return "behind the remote"
		case "remote-only":
			return "remote-only"
		}
		return "changed on the remote"
	case "same":
		if ly.Cls == "restacked" {
			return "restacked on the remote"
		}
	}
	return ""
}

// outOfSync lists "branch (reason)" for every layer pull would move.
//
// Seam for #21: layers that exist only in the remote's shape (the stacks API)
// aren't in a.layers yet. When the remote's shape extends yours, add one entry
// per such layer here (reason "remote-only"); when the shapes differ, #21
// refuses separately, pointing to gh stack sync.
func (a *App) outOfSync() []string {
	var out []string
	for _, ly := range a.layers {
		if r := outOfSyncReason(ly); r != "" {
			out = append(out, ly.Name+" ("+r+")")
		}
	}
	return out
}
