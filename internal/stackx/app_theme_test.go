package stackx

import (
	"bytes"
	"testing"

	"github.com/Rangoons/gh-stackx/internal/theme"
)

func TestAppStylesFollowOut(t *testing.T) {
	if m := (&App{}).styles().Mode; m != theme.Plain {
		t.Errorf("an App built in a test (no Out) styles %v, want plain", m)
	}
	if m := (&App{Out: &bytes.Buffer{}}).styles().Mode; m != theme.Plain {
		t.Errorf("an App writing to a buffer styles %v, want plain", m)
	}
}
