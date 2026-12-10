package stackx

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// lay is a local layer for shape tests: name, whether it has a PR (is
// submitted), and whether it is merged.
type lay struct {
	name   string
	pr     bool
	merged bool
}

func layers(ls []lay) []*Layer {
	var out []*Layer
	for i, l := range ls {
		ly := &Layer{Name: l.name, Merged: l.merged}
		if l.pr {
			ly.PRNum = string(rune('1' + i))
		}
		out = append(out, ly)
	}
	return out
}

func TestCompareShape(t *testing.T) {
	open := func(names ...string) []remoteLayer {
		var out []remoteLayer
		for _, n := range names {
			out = append(out, remoteLayer{Name: n})
		}
		return out
	}
	tests := []struct {
		name      string
		local     []lay
		remote    []remoteLayer
		want      string
		wantExtra []string
	}{
		{"equal", []lay{{"b1", true, false}, {"b2", true, false}}, open("b1", "b2"), shapeEqual, nil},
		{"remote adds a layer on top", []lay{{"b1", true, false}, {"b2", true, false}}, open("b1", "b2", "b3"), shapeExtends, []string{"b3"}},
		{"unsubmitted local layer on top doesn't count", []lay{{"b1", true, false}, {"b2", false, false}}, open("b1"), shapeEqual, nil},
		{"extends under an unsubmitted local layer", []lay{{"b1", true, false}, {"b2", false, false}}, open("b1", "b3"), shapeExtends, []string{"b3"}},
		{"reordered", []lay{{"b1", true, false}, {"b2", true, false}, {"b3", true, false}}, open("b1", "b3", "b2"), shapeDiffers, nil},
		{"removed on the remote", []lay{{"b1", true, false}, {"b2", true, false}, {"b3", true, false}}, open("b1", "b3"), shapeDiffers, nil},
		{"both sides added", []lay{{"b1", true, false}, {"b2", true, false}}, open("b1", "b3"), shapeDiffers, nil},
		{"unsubmitted layer below a submitted one doesn't count", []lay{{"b1", true, false}, {"b2", false, false}, {"b3", true, false}}, open("b1", "b3"), shapeEqual, nil},
		{"merged layer dropped from the remote's list", []lay{{"b1", true, true}, {"b2", true, false}, {"b3", true, false}}, open("b2", "b3"), shapeEqual, nil},
		{"merged layer still in the remote's list", []lay{{"b1", true, true}, {"b2", true, false}}, []remoteLayer{{"b1", true}, {"b2", false}}, shapeEqual, nil},
		{"merged on the remote, not yet locally", []lay{{"b1", true, false}, {"b2", true, false}}, []remoteLayer{{"b1", true}, {"b2", false}}, shapeEqual, nil},
		{"extends after a merge", []lay{{"b1", true, true}, {"b2", true, false}}, open("b2", "b3"), shapeExtends, []string{"b3"}},
	}
	for _, tt := range tests {
		got, extra := compareShape(layers(tt.local), tt.remote)
		if got != tt.want || !reflect.DeepEqual(extra, tt.wantExtra) {
			t.Errorf("%s: compareShape = %q %v, want %q %v", tt.name, got, extra, tt.want, tt.wantExtra)
		}
	}
}

// TestLoadShapeAfterMerge feeds loadShape a stacks API response taken after
// b1 merged, both with b1 still listed (merged_at set) and with it gone:
// either way the shapes match.
func TestLoadShapeAfterMerge(t *testing.T) {
	for name, resp := range map[string]string{
		"merged PR listed": `[{"number":7,"pull_requests":[
			{"number":1,"merged_at":"2026-12-01T10:00:00Z","head":{"ref":"b1","sha":"a1"}},
			{"number":2,"merged_at":null,"head":{"ref":"b2","sha":"a2"}},
			{"number":3,"merged_at":null,"head":{"ref":"b3","sha":"a3"}}]}]`,
		"merged PR dropped": `[{"number":7,"pull_requests":[
			{"number":2,"merged_at":null,"head":{"ref":"b2","sha":"a2"}},
			{"number":3,"merged_at":null,"head":{"ref":"b3","sha":"a3"}}]}]`,
	} {
		t.Run(name, func(t *testing.T) {
			f := filepath.Join(t.TempDir(), "stacks.json")
			if err := os.WriteFile(f, []byte(resp), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("STACKX_STACKS_JSON", f)
			a := &App{Err: os.Stderr, layers: layers([]lay{{"b1", true, true}, {"b2", true, false}, {"b3", true, false}})}
			a.loadShape()
			if a.shape.cmp != shapeEqual || len(a.layers) != 3 {
				t.Fatalf("shape = %q with %d layers, want equal with 3", a.shape.cmp, len(a.layers))
			}
		})
	}
}
