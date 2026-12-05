package screens

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLibraryPairTraceSchedulesBoundsAfterTransition(t *testing.T) {
	populated := false
	requested := false
	var bounds ui.Rect
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().FillHeight().Children(func() {
			if populated {
				bounds = libraryControl(c, "List view", libraryListIcon, false, false, false).Bounds()
				if libraryPairNeedsFrame("view.list", bounds, requested) {
					requested = true
					c.Invalidate()
				}
			}
		})
	}, 800, 600)
	populated = true
	tester.Frame()
	if bounds.W == 0 || bounds.H == 0 {
		t.Fatalf("newly rendered control has no previous-frame bounds: %+v", bounds)
	}
}

func TestLibraryPairTraceDoesNotSpinOnZeroSize(t *testing.T) {
	zero := ui.Rect{}
	if !libraryPairNeedsFrame("header.name", zero, false) || libraryPairNeedsFrame("header.name", zero, true) {
		t.Fatal("list header should request exactly one refresh while it has no bounds")
	}
	if libraryPairNeedsFrame("row.other", zero, false) || libraryPairNeedsFrame("view.list", ui.Rect{W: 32, H: 32}, false) {
		t.Fatal("trace requested an unnecessary refresh")
	}
}

func TestLibraryPairTraceFollowsResize(t *testing.T) {
	var traced ui.Rect
	var previous libraryPairFrame
	tester := ui.NewTester(func(c *ui.Context) {
		width, height := c.Size()
		current := libraryPairFrame{Width: width, Height: height, View: "grid"}
		if libraryPairFrameChanged(previous, current) {
			previous = current
			c.Invalidate()
		}
		ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
			traced = libraryControl(c, "List view", libraryListIcon, false, false, false).Bounds()
		})
	}, 800, 600)
	tester.Frame()
	tester.SetSize(350, 600)
	actual, found := tester.Find("List view")
	if !found || traced.X != actual.X {
		t.Fatalf("trace did not follow resize: trace=%+v actual=%+v found=%v", traced, actual, found)
	}
}

func TestLibraryPairFrameChangeIncludesView(t *testing.T) {
	grid := libraryPairFrame{Width: 350, Height: 800, View: "grid"}
	list := libraryPairFrame{Width: 350, Height: 800, View: "list"}
	if libraryPairFrameChanged(grid, grid) || !libraryPairFrameChanged(grid, list) {
		t.Fatal("view changes must refresh the trace without causing a stable-frame loop")
	}
}
