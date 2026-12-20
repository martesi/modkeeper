package uiapp

import (
	"image"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestPrimaryButtonsSharePointerAndKeyboardFeedback(t *testing.T) {
	tests := []struct {
		name  string
		theme MKTheme
	}{
		{"light", MKLight()},
		{"dark", MKDark()},
		{"custom light", MKLight().WithAccent("#e91e63")},
		{"custom dark", MKDark().WithAccent("#e91e63")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			calls := map[string]int{}
			disabled := ui.NewSignal(false)
			tt := ui.NewTester(func() {
				ui.Current().SetTheme(MKMyGoTheme(tc.theme))
				ui.Column().Style(s.Padding(24), s.Align(s.Start), s.Gap(16)).Children(func() {
					raw := ui.PrimaryButton("Raw").Disabled(disabled.Get) // e.g. Manage Library actions
					raw.OnClick(func() { calls["Raw"]++ })
					MKPrimaryButton(tc.theme, "Wrapped", MKButtonOptions{}).
						OnClick(func() { calls["Wrapped"]++ })
					ui.PrimaryButton("Destructive").Style(MKDangerButtonStyle(tc.theme))
				})
			}, 300, 200)
			bounds := func(name string) ui.Rect {
				node, ok := tt.AccessByRole(ui.RoleButton, name)
				if !ok || node.Offscreen {
					t.Fatalf("%s is not available: %+v", name, node)
				}
				return node.Bounds
			}
			outside := ui.Point{X: 285, Y: 185}
			frame := func() { tt.Advance(200 * time.Millisecond) }
			center := func(rect ui.Rect) ui.Point { return ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2} }
			rawRect := bounds("Raw")
			var reference [3]uint32
			for _, name := range []string{"Raw", "Wrapped"} {
				rect := bounds(name)
				pixel := func() uint32 {
					p := tt.Image().RGBAAt(int(rect.X)+8, int(rect.Y+rect.H/2))
					return uint32(p.R)<<24 | uint32(p.G)<<16 | uint32(p.B)<<8 | uint32(p.A)
				}
				tt.MoveTo(outside)
				frame()
				rest := pixel()
				focusProbe := image.Pt(int(rect.X+rect.W/2), int(rect.Y)-2)
				noFocus := tt.Image().RGBAAt(focusProbe.X, focusProbe.Y)
				tt.MoveTo(center(rect))
				frame()
				hover := pixel()
				tt.Press(center(rect), 0)
				frame()
				press := pixel()
				if rest == hover || rest == press || hover == press || calls[name] != 0 {
					t.Fatalf("%s feedback rest=%08x hover=%08x press=%08x calls=%d", name, rest, hover, press, calls[name])
				}
				tt.Release(center(rect))
				tt.MoveTo(outside)
				frame()
				if pixel() != rest || calls[name] != 1 || bounds(name) != rect {
					t.Fatalf("%s did not restore its resting pixels or geometry after release/leave", name)
				}
				if err := tt.Focus(name); err != nil || !tt.Focused(name) {
					t.Fatalf("%s did not take keyboard focus: %v", name, err)
				}
				if ring := tt.Image().RGBAAt(focusProbe.X, focusProbe.Y); ring == noFocus {
					t.Fatalf("%s keyboard focus ring did not paint", name)
				}
				tt.KeyPress(0, ui.KeySpace)
				frame()
				if pixel() != press || calls[name] != 1 {
					t.Fatalf("%s held Space did not paint press without activating", name)
				}
				tt.KeyRelease(0, ui.KeySpace)
				if calls[name] != 2 {
					t.Fatalf("%s Space did not activate exactly once", name)
				}
				triple := [3]uint32{rest, hover, press}
				if name == "Raw" {
					reference = triple
				} else if triple != reference {
					t.Fatalf("wrapped colors %08x differ from raw %08x", triple, reference)
				}
			}

			disabled.Set(true)
			tt.Frame()
			node, ok := tt.AccessByRole(ui.RoleButton, "Raw")
			if !ok || !node.Disabled {
				t.Fatal("raw button did not update its disabled accessibility state")
			}
			disabledProbe := image.Pt(int(rawRect.X)+8, int(rawRect.Y+rawRect.H/2))
			rest := tt.Image().RGBAAt(disabledProbe.X, disabledProbe.Y)
			tt.MoveTo(center(rawRect))
			frame()
			tt.Press(center(rawRect), 0)
			frame()
			if p := tt.Image().RGBAAt(disabledProbe.X, disabledProbe.Y); p != rest {
				t.Fatalf("disabled raw button changed color: %v -> %v", rest, p)
			}
			tt.Release(center(rawRect))
			if calls["Raw"] != 2 {
				t.Fatal("disabled raw button activated")
			}

			dangerRect := bounds("Destructive")
			dangerPixel := func() uint32 {
				p := tt.Image().RGBAAt(int(dangerRect.X)+8, int(dangerRect.Y+dangerRect.H/2))
				if p.R <= p.B {
					t.Fatalf("custom destructive action lost its danger color: %v", p)
				}
				return uint32(p.R)<<24 | uint32(p.G)<<16 | uint32(p.B)<<8 | uint32(p.A)
			}
			base := dangerPixel()
			tt.MoveTo(center(dangerRect))
			frame()
			hover := dangerPixel()
			tt.Press(center(dangerRect), 0)
			frame()
			if press := dangerPixel(); hover == base || press == hover || press == base {
				t.Fatal("destructive button did not distinguish hover and press")
			}
			tt.Release(center(dangerRect))
		})
	}
}
