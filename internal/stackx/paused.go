package stackx

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// pausedOp reports a paused gh-stack operation: its journal, in the common
// dir, names it. Existence is enough, except that a modify journal in phase
// pending_submit (the rewrite is done, gh stack submit is next) doesn't block,
// as in gh-stack; that phase is the only field read. A modify journal that
// can't be read fails closed. The journals belong to gh-stack: never written.
// The result is the message, or "" when nothing is paused.
func pausedOp(commonDir string) string {
	rebase := filepath.Join(commonDir, "gh-stack-rebase-state")
	if _, err := os.Stat(rebase); err == nil {
		return "a gh-stack rebase is paused (" + rebase + "): run gh stack rebase --continue or gh stack rebase --abort"
	}
	modify := filepath.Join(commonDir, "gh-stack-modify-state")
	b, err := os.ReadFile(modify)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
	} else {
		var j struct {
			Phase string `json:"phase"`
		}
		if json.Unmarshal(b, &j) == nil && j.Phase == "pending_submit" {
			return ""
		}
	}
	return "a gh-stack modify is paused (" + modify + "): run gh stack modify --continue or gh stack modify --abort"
}

// refusePaused is the guard before a command moves refs.
func (a *App) refusePaused() error {
	if m := pausedOp(a.commonDir); m != "" {
		return die("%s", m)
	}
	return nil
}
