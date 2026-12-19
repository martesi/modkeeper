//go:build !js

package testkit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type View struct{ tester *ui.Tester }

func NewView(t testing.TB, view func(), width, height int) *View {
	t.Helper()
	tester := ui.NewTester(view, float32(width), float32(height))
	t.Cleanup(tester.Close)
	return &View{tester: tester}
}

func (v *View) RequireText(t testing.TB, text string) {
	t.Helper()
	if !v.tester.HasText(text) {
		t.Fatalf("view does not contain %q; rendered text: %q", text, v.tester.Texts())
	}
}

func (v *View) WaitForText(t testing.TB, text string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if v.tester.HasText(text) {
			return
		}
		v.AdvanceFrame()
		time.Sleep(16 * time.Millisecond)
	}
	t.Fatalf("view did not contain %q before deadline; rendered text: %q", text, v.tester.Texts())
}
func (v *View) RequireNoText(t testing.TB, text string) {
	t.Helper()
	if v.tester.HasText(text) {
		t.Fatalf("view unexpectedly contains %q; rendered text: %q", text, v.tester.Texts())
	}
}

func (v *View) HasText(text string) bool { return v.tester.HasText(text) }

func (v *View) RequireVisible(t testing.TB, label string) {
	t.Helper()
	if _, visible := v.tester.Find(label); !visible {
		t.Fatalf("view does not expose visible element %q; rendered text: %q", label, v.tester.Texts())
	}
}

func (v *View) RequireNotVisible(t testing.TB, label string) {
	t.Helper()
	if _, visible := v.tester.Find(label); visible {
		t.Fatalf("view unexpectedly exposes visible element %q; rendered text: %q", label, v.tester.Texts())
	}
}
func (v *View) RequireClick(t testing.TB, label string) {
	t.Helper()
	if err := v.tester.Click(label); err != nil {
		t.Fatalf("click %q: %v", label, err)
	}
}

func (v *View) Key(mods ui.Modifiers, key ui.Key) {
	v.tester.Key(mods, key)
	v.tester.Frame()
}
func (v *View) ClickWhenVisible(t testing.TB, label string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, visible := v.tester.Find(label); visible {
			v.RequireClick(t, label)
			return
		}
		v.tester.Frame()
		v.tester.Advance(16 * time.Millisecond)
	}
	t.Fatalf("%q did not become visible before deadline; rendered text: %q", label, v.tester.Texts())
}

// Type enters text through MyGo's focused text input after locating its label.
func (v *View) Type(t testing.TB, label, text string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if bounds, visible := v.tester.Find(label); visible {
			v.tester.ClickAt(ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2})
			v.tester.Type(text)
			return
		}
		v.tester.Frame()
		v.tester.Advance(16 * time.Millisecond)
	}
	t.Fatalf("%q did not become visible before text entry; rendered text: %q", label, v.tester.Texts())
}

// AdvanceFrame processes pending invalidations and timers in the upstream tester.
func (v *View) AdvanceFrame() { v.tester.Frame(); v.tester.Advance(16 * time.Millisecond) }
