package stackx

import "testing"

// The report says the verdict, the next step and the shape in docs/json.md's
// words, by the rules status's view follows; pruning isn't a next step there,
// it is read from the layers' prunable.
func TestReportVerdictNextShape(t *testing.T) {
	r := newRepo(t)
	tests := []struct {
		name                  string
		shape                 string
		layers                []*Layer
		verdict, next, shaped string
	}{
		{"in sync", shapeEqual, []*Layer{inSync}, "in-sync", "none", "same"},
		{"a merged layer still local", shapeEqual, []*Layer{prunableLy, inSync}, "in-sync", "none", "same"},
		{"to push", shapeEqual, []*Layer{inSync, aheadLy}, "ahead", "push", "same"},
		{"shape unknown", shapeUnknown, []*Layer{aheadLy}, "ahead", "push", "unknown"},
		{"to pull, then push", shapeEqual, []*Layer{behindLy, aheadLy}, "out-of-sync", "pull", "same"},
		{"to decide", shapeEqual, []*Layer{decideLy}, "out-of-sync", "decide", "same"},
		{"the remote's shape extends yours", shapeExtends, []*Layer{inSync, extraLy}, "out-of-sync", "pull", "extends"},
		{"a layer to pull isn't on its parent", shapeExtends, []*Layer{inSync, offParent("alice")}, "out-of-sync", "restack", "extends"},
		{"shapes differ", shapeDiffers, []*Layer{inSync, aheadLy}, "shapes-differ", "sync", "differs"},
	}
	for _, tt := range tests {
		a := &App{Git: r.git, layers: tt.layers, shape: remoteShape{cmp: tt.shape}, viewer: "me"}
		got := a.report()
		if got.Verdict != tt.verdict || got.Next != tt.next || got.Shape != tt.shaped {
			t.Errorf("%s: verdict %q, next %q, shape %q; want %q, %q, %q", tt.name, got.Verdict, got.Next, got.Shape, tt.verdict, tt.next, tt.shaped)
		}
	}
}
