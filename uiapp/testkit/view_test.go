//go:build !js

package testkit

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestViewRendersAndClicks(t *testing.T) {
	clicked := false
	view := NewView(t, func(c *ui.Context) {
		ui.Column(c).Children(func() {
			ui.Text(c, "Harness sample")
			if ui.Button(c, "Run sample").Clicked() {
				clicked = true
			}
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
	view := NewView(t, func(c *ui.Context) {
		workspace := f.Workspace()
		if workspace.ActiveLibraryID != nil {
			ui.Text(c, "Temporary library active")
		}
		if ui.Button(c, "Refresh real workspace").Clicked() {
			if f.Workspace().ActiveLibraryID != nil {
				clicked = true
			}
		}
	}, 360, 200)
	view.RequireText(t, "Temporary library active")
	view.ClickWhenVisible(t, "Refresh real workspace")
	if !clicked {
		t.Fatal("view did not call the real backend workspace")
	}
}

func TestClickWhenVisibleWaitsForExactDelayedControl(t *testing.T) {
	var ready, clicked atomic.Bool
	view := NewView(t, func(c *ui.Context) {
		ui.Text(c, "Run sample later")
		if ready.Load() && ui.Button(c, "Run sample").Clicked() {
			clicked.Store(true)
		}
	}, 320, 180)
	go func() { time.Sleep(40 * time.Millisecond); ready.Store(true) }()
	view.ClickWhenVisible(t, "Run sample")
	if !clicked.Load() {
		t.Fatal("delayed sample control was not clicked")
	}
}

func TestViewTypesIntoFocusedInput(t *testing.T) {
	value := ""
	view := NewView(t, func(c *ui.Context) {
		ui.TextInput(c, &value).Label("Fixture input")
	}, 320, 180)
	view.Type(t, "Fixture input", "headless text")
	if value != "headless text" {
		t.Fatalf("typed value = %q, want %q", value, "headless text")
	}
}
