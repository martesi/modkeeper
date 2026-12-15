package uiapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestMKButtonColorFeedback(t *testing.T) {
	for _, role := range []string{"primary", "secondary", "icon"} {
		t.Run(role, func(t *testing.T) {
			calls := 0
			theme := MKLight()
			tt := ui.NewTester(func() {
				ui.Current().SetTheme(MKMyGoTheme(theme))
				var button ui.Element
				switch role {
				case "primary":
					button = MKPrimaryButton(theme, "Action", MKButtonOptions{})
				case "secondary":
					button = MKSecondaryButton(theme, "Action", MKButtonOptions{})
				case "icon":
					button = MKIconButton(theme, "Action", "", MKButtonOptions{}, func() { ui.Text("…") })
				}
				button.OnClick(func() { calls++ })
			}, 260, 100)
			bounds := func() ui.Rect {
				node, ok := tt.AccessByRole(ui.RoleButton, "Action")
				if !ok || node.Offscreen || node.Disabled {
					t.Fatal("button not available")
				}
				return node.Bounds
			}
			rect := bounds()
			hit := ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2}
			outside := ui.Point{X: 250, Y: 90}
			pixel := func() uint32 {
				p := tt.Image().RGBAAt(int(rect.X)+6, int(rect.Y)+int(rect.H)/2)
				return uint32(p.R)<<24 | uint32(p.G)<<16 | uint32(p.B)<<8 | uint32(p.A)
			}
			tt.MoveTo(outside)
			rest := pixel()
			tt.MoveTo(hit)
			tt.Advance(45 * time.Millisecond)
			midway := pixel()
			tt.Advance(105 * time.Millisecond)
			hover := pixel()
			if hover == rest || midway == hover || midway == rest {
				t.Fatalf("hover frames: rest=%08x midway=%08x end=%08x", rest, midway, hover)
			}
			tt.Press(hit, 0)
			tt.Advance(45 * time.Millisecond)
			midway = pixel()
			tt.Advance(105 * time.Millisecond)
			pressed := pixel()
			if pressed == hover || pressed == midway || midway == hover || calls != 0 {
				t.Fatalf("press frames: hover=%08x midway=%08x end=%08x calls=%d", hover, midway, pressed, calls)
			}
			tt.Release(hit)
			tt.Advance(35 * time.Millisecond)
			tt.MoveTo(outside)
			tt.Advance(150 * time.Millisecond)
			if pixel() != rest || calls != 1 || rect != bounds() {
				t.Fatal("rapid release and exit changed rest, activation, or geometry")
			}

			tt.MoveTo(hit)
			tt.Advance(35 * time.Millisecond)
			tt.SetReduceMotion(true)
			// Apply the new preference on the next rendered frame.
			tt.Advance(time.Millisecond)
			if pixel() != hover {
				t.Fatalf("reduced-motion switch: got=%08x want=%08x rest=%08x", pixel(), hover, rest)
			}
			tt.Press(hit, 0)
			if pixel() != pressed || calls != 1 {
				t.Fatal("reduced-motion press did not paint instantly")
			}
			tt.Release(hit)
			tt.MoveTo(outside)
			if pixel() != rest || calls != 2 {
				t.Fatal("reduced-motion exit or pointer activation failed")
			}

			if err := tt.Focus("Action"); err != nil {
				t.Fatal(err)
			}
			tt.KeyPress(0, ui.KeySpace)
			if pixel() != pressed || calls != 2 {
				t.Fatal("held Space did not show press without activation")
			}
			tt.KeyRelease(0, ui.KeySpace)
			tt.Key(0, ui.KeyEnter)
			if calls != 4 || !tt.Focused("Action") || bounds() != rect {
				t.Fatal("keyboard activation, focus, or bounds changed")
			}
		})
	}
}
