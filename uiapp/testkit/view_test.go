//go:build !js

package testkit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestViewRendersAndClicks(t *testing.T) {
	clicked := false
	view := NewView(t, func() {
		ui.Column().Children(func() {
			ui.Text("Harness sample")
			ui.Button("Run sample").OnClick(func() {
				clicked = true
			})
		})
	}, 320, 180)
	view.RequireText(t, "Harness sample")
	view.RequireNoText(t, "Not present")
	view.ClickWhenVisible(t, "Run sample")
	if !clicked {
		t.Fatal("sample view click did not run")
	}
}

func TestViewRendersRealTemporaryBackendWorkspace(t *testing.T) {
	f := NewFixture(t)
	clicked := false
	view := NewView(t, func() {
		workspace := f.Workspace()
		if workspace.ActiveLibraryID != nil {
			ui.Text("Temporary library active")
		}
		ui.Button("Refresh real workspace").OnClick(func() {
			if f.Workspace().ActiveLibraryID != nil {
				clicked = true
			}
		})
	}, 360, 200)
	view.RequireText(t, "Temporary library active")
	view.ClickWhenVisible(t, "Refresh real workspace")
	if !clicked {
		t.Fatal("view did not call the real backend workspace")
	}
}

func TestClickWhenVisibleWaitsForExactDelayedControl(t *testing.T) {
	ready := ui.NewSignal(false)
	clicked := false
	view := NewView(t, func() {
		ui.Text("Run sample later")
		c := ui.Current()
		go func() {
			time.Sleep(40 * time.Millisecond)
			c.Post(func() { ready.Set(true) })
		}()
		ui.Show(ready, func() {
			ui.Button("Run sample").OnClick(func() { clicked = true })
		})
	}, 320, 180)
	view.ClickWhenVisible(t, "Run sample")
	if !clicked {
		t.Fatal("delayed sample control was not clicked")
	}
}

func TestViewTypesIntoFocusedInput(t *testing.T) {
	value := ui.NewSignal("")
	view := NewView(t, func() {
		ui.TextInput(value).Label("Fixture input")
	}, 320, 180)
	view.Type(t, "Fixture input", "headless text")
	if value.Peek() != "headless text" {
		t.Fatalf("typed value = %q, want %q", value.Peek(), "headless text")
	}
}
