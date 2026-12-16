package stackx

import "github.com/Rangoons/gh-stackx/internal/theme"

// outOfSyncMsg is push's refusal while pull would move a branch (decided in #4, built in #20).
const outOfSyncMsg = "the remote has changes you haven't pulled: run gh stackx pull"

// outOfSyncReason says why pull would move ly, in GLOSSARY.md's words, or ""
// when pull leaves it alone. It reads the pull choice decideAll made, so a
// layer kept local by an earlier `pull --keep` (its last sync is the remote's
// copy) doesn't count.
func outOfSyncReason(ly *Layer) string {
	switch ly.Src {
	case "ask":
		return "diverged"
	case "remote":
		switch ly.State {
		case theme.Behind:
			return "behind the remote"
		case theme.RemoteOnly:
			return "remote-only"
		}
		return "changed on the remote"
	case "same":
		if ly.State == theme.Restacked {
			return "restacked on the remote"
		}
	}
	return ""
}

// outOfSync lists "branch (reason)" for every layer pull would move. Layers
// only in the remote's shape (loadShape adds them as Extra layers when it
// extends yours) are remote-only, so they count too; when the shapes differ,
// push and pull refuse before this, pointing to gh stack sync.
func (a *App) outOfSync() []string {
	var out []string
	for _, ly := range a.layers {
		if r := outOfSyncReason(ly); r != "" {
			out = append(out, ly.Name+" ("+r+")")
		}
	}
	return out
}
