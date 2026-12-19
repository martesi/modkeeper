package screens

import (
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp"
)

func TestLibraryNeutralActionFeedback(t *testing.T) {
	for _, tc := range []struct {
		name    string
		width   float32
		reduced bool
	}{
		{"wide", 1040, false}, {"narrow", 440, false},
		{"reduced", 1040, true}, {"narrow-reduced", 440, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			theme, state := uiapp.MKLight(), NewLibraryState()
			tt := ui.NewTester(func() {
				ui.Current().SetTheme(uiapp.MKMyGoTheme(theme))
				LibraryViewWithActions(populatedBackend(), theme, state, func() {}, nil, func() { calls++ })
			}, tc.width, 650)
			tt.SetReduceMotion(tc.reduced)
			bounds := func() ui.Rect {
				found, ok := tt.AccessByRole(ui.RoleButton, "Sync")
				if !ok || found.Offscreen {
					t.Fatal("Sync button not visible")
				}
				return found.Bounds
			}
			rect := bounds()
			hit := ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2}
			outside := ui.Point{X: 2, Y: 620}
			pixel := func() color.RGBA { return tt.Image().RGBAAt(int(rect.X)+7, int(rect.Y)+5) }
			tt.MoveTo(outside)
			rest := pixel()
			tt.MoveTo(hit)
			early := pixel()
			tt.Advance(45 * time.Millisecond)
			hoverMiddle := pixel()
			tt.Advance(160 * time.Millisecond)
			hover := pixel()
			if hover == rest || tc.reduced && early != hover ||
				!tc.reduced && (hoverMiddle == rest || hoverMiddle == hover) {
				t.Fatalf("hover did not follow motion preference: rest=%v early=%v middle=%v end=%v", rest, early, hoverMiddle, hover)
			}

			tt.Press(hit, 0)
			early = pixel()
			tt.Advance(45 * time.Millisecond)
			pressMiddle := pixel()
			tt.Advance(160 * time.Millisecond)
			pressed := pixel()
			if pressed == hover || tc.reduced && early != pressed ||
				!tc.reduced && (pressMiddle == hover || pressMiddle == pressed) {
				t.Fatalf("press did not follow motion preference: hover=%v early=%v middle=%v end=%v", hover, early, pressMiddle, pressed)
			}
			if calls != 0 || bounds() != rect {
				t.Fatal("held pointer activated or moved Sync")
			}
			tt.Release(hit)
			if calls != 1 {
				t.Fatalf("release called Sync %d times", calls)
			}
			tt.MoveTo(outside)
			tt.Advance(170 * time.Millisecond)
			if got := pixel(); got != rest {
				t.Fatalf("rapid release and exit did not settle to rest: %v", got)
			}
			if err := tt.Focus("Manage Library"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyTab)
			if !tt.Focused("Sync") {
				t.Fatal("Tab did not reach Sync")
			}
			tt.KeyPress(0, ui.KeySpace)
			tt.Advance(170 * time.Millisecond)
			if got := pixel(); calls != 1 || got != pressed {
				t.Fatalf("held Space called Sync or lacked press feedback: calls=%d pixel=%v", calls, got)
			}
			tt.KeyRelease(0, ui.KeySpace)
			tt.Key(0, ui.KeyEnter)
			if calls != 3 || !tt.Focused("Sync") || bounds() != rect {
				t.Fatalf("keyboard input, focus, or geometry changed: calls=%d", calls)
			}

			if !tc.reduced {
				tt.MoveTo(hit)
				tt.Advance(40 * time.Millisecond)
				tt.SetReduceMotion(true)
				if got := pixel(); got != hover {
					t.Fatalf("switching to reduced motion did not finish hover: %v, want %v", got, hover)
				}
			}
		})
	}
}
