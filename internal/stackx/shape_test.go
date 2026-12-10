package stackx

import (
	"reflect"
	"testing"
)

func TestCompareShape(t *testing.T) {
	// local layers: name, and whether it has a PR (is submitted)
	type lay struct {
		name string
		pr   bool
	}
	tests := []struct {
		name      string
		local     []lay
		remote    []string
		want      string
		wantExtra []string
	}{
		{"equal", []lay{{"b1", true}, {"b2", true}}, []string{"b1", "b2"}, shapeEqual, nil},
		{"remote adds a layer on top", []lay{{"b1", true}, {"b2", true}}, []string{"b1", "b2", "b3"}, shapeExtends, []string{"b3"}},
		{"unsubmitted local layer on top doesn't count", []lay{{"b1", true}, {"b2", false}}, []string{"b1"}, shapeEqual, nil},
		{"extends under an unsubmitted local layer", []lay{{"b1", true}, {"b2", false}}, []string{"b1", "b3"}, shapeExtends, []string{"b3"}},
		{"reordered", []lay{{"b1", true}, {"b2", true}, {"b3", true}}, []string{"b1", "b3", "b2"}, shapeDiffers, nil},
		{"removed on the remote", []lay{{"b1", true}, {"b2", true}, {"b3", true}}, []string{"b1", "b3"}, shapeDiffers, nil},
		{"both sides added", []lay{{"b1", true}, {"b2", true}}, []string{"b1", "b3"}, shapeDiffers, nil},
		{"unsubmitted layer in the middle counts", []lay{{"b1", true}, {"b2", false}, {"b3", true}}, []string{"b1", "b3"}, shapeDiffers, nil},
	}
	for _, tt := range tests {
		var ls []*Layer
		for _, l := range tt.local {
			ly := &Layer{Name: l.name}
			if l.pr {
				ly.PRNum = "1"
			}
			ls = append(ls, ly)
		}
		got, extra := compareShape(ls, tt.remote)
		if got != tt.want || !reflect.DeepEqual(extra, tt.wantExtra) {
			t.Errorf("%s: compareShape = %q %v, want %q %v", tt.name, got, extra, tt.want, tt.wantExtra)
		}
	}
}
