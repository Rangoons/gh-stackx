package stackx

import "testing"

// offParentRepo builds c2 <- c3 on main, then a teammate's c4 on that c3, then
// restacks c3 onto a new c2 (as GitHub does after a merge below). c4 still
// sits on the old c3. Local c3 never held the old c3: it was created at the old
// c2 and later reset to the new c3, so its reflog holds only those.
func offParentRepo(t *testing.T) (r *repo, a *App, c4 *Layer, oldC3, newC3 string) {
	r = newRepo(t)
	r.run("switch", "-q", "--detach")
	oldC2 := r.commit("c2", "g2", "c2\n")
	oldC3 = r.commit("c3", "g3", "c3\n")
	c4tip := r.commit("c4", "g4", "c4\n")
	r.run("switch", "-q", "main")
	trunk := r.commit("main moves", "f", "b\n")
	r.run("switch", "-q", "-c", "c2")
	r.commit("c2 restacked", "g2", "c2\n")
	newC3 = r.commit("c3 restacked", "g3", "c3\n")
	r.run("branch", "c3", oldC2)
	r.run("branch", "-f", "c3", newC3)

	a = &App{Git: r.git, remote: "origin", rt: trunk}
	a.layers = []*Layer{{Name: "c2", Par: -1}, {Name: "c3", Par: 0, R: newC3}, {Name: "c4", Par: 1, R: c4tip}}
	return r, a, a.layers[2], oldC3, newC3
}

func TestRemoteBaseNotOnParent(t *testing.T) {
	_, a, c4, _, newC3 := offParentRepo(t)
	if _, off := a.remoteBase(c4, newC3, nil); !off {
		t.Fatal("c4 placed on its parent's creation point; want not on parent")
	}
}

func TestRemoteBaseEarlierRemoteTip(t *testing.T) {
	r, a, c4, oldC3, newC3 := offParentRepo(t)
	r.run("update-ref", "refs/remotes/origin/c3", oldC3)
	r.run("update-ref", "refs/remotes/origin/c3", newC3)
	base, off := a.remoteBase(c4, newC3, nil)
	if off || base != oldC3 {
		t.Fatalf("remoteBase = %s, off %v; want the old c3 %s", short(base), off, short(oldC3))
	}
}

func TestRemoteBaseBackupTip(t *testing.T) {
	r, a, c4, oldC3, newC3 := offParentRepo(t)
	r.run("update-ref", "refs/stackx/backup/20260101-000000-1/c3", oldC3)
	if base, off := a.remoteBase(c4, newC3, nil); off || base != oldC3 {
		t.Fatalf("remoteBase = %s, off %v; want the backed-up c3 %s", short(base), off, short(oldC3))
	}
}
