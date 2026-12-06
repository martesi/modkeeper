//go:build !js

package testkit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type View struct{ tester *ui.Tester }

func NewView(t testing.TB, view func(*ui.Context), width, height int) *View {
	t.Helper()
	return &View{tester: ui.NewTester(view, width, height)}
}

func (v *View) RequireText(t testing.TB, text string) {
	t.Helper()
	if !v.tester.HasText(text) {
		t.Fatalf("view does not contain %q; rendered text: %q", text, v.tester.Texts())
	}
}
func (v *View) RequireNoText(t testing.TB, text string) {
	t.Helper()
	if v.tester.HasText(text) {
		t.Fatalf("view unexpectedly contains %q; rendered text: %q", text, v.tester.Texts())
	}
}
func (v *View) RequireClick(t testing.TB, label string) {
	t.Helper()
	if err := v.tester.Click(label); err != nil {
		t.Fatalf("click %q: %v", label, err)
	}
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
