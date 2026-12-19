package screens

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistryOverlayMotionAndKeyboard(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		name := "motion"
		if reduce {
			name = "reduced"
		}
		t.Run(name, func(t *testing.T) {
			backend := &registryBackend{}
			s := registryState(backend)
			item := searchItem(models.ForgeKindMod, 5, "Night Flight")
			s.Results = emptyResponse("")
			s.Results.Mods.Items = []models.ForgeSearchItem{item}
			bindRegistryTestResultsScope(s)
			tester := ui.NewTesterWith(func() { registryShellForTest(s) }, 1000, 650, ui.TesterOptions{ReduceMotion: reduce})
			open := func() {
				t.Helper()
				s.change(func() {
					s.openGeneration++
					s.SelectedItem = &item
					s.Detail = &models.ForgeDetail{Kind: item.Kind, ID: item.ID, Name: item.Name}
				})
				tester.Frame()
				if !tester.Focused(locales.RegistryDetailClose()) {
					t.Fatal("missing initial keyboard focus")
				}
			}
			pane := func() bool { _, ok := tester.AccessByRole(ui.RoleDialog, locales.RegistryA11yDetails()); return ok }
			// Sample a strip inside the final leading edge, below the titlebar.
			// A single channel at one pixel can match both surfaces.
			pixel := func() int {
				frame := tester.Image()
				sum := 0
				for y := 48; y < 124; y += 4 {
					for x := 542; x < 564; x += 2 {
						c := frame.RGBAAt(x, y)
						sum += int(c.R) + int(c.G) + int(c.B)
					}
				}
				return sum
			}
			open()
			start := pixel()
			stats := tester.Stats()
			tester.Advance(60 * time.Millisecond)
			mid := pixel()
			tester.Advance(180 * time.Millisecond)
			end := pixel()
			after := tester.Stats()
			t.Logf("entry strip %d -> %d -> %d, measured=%d arranged=%d made=%d", start, mid, end, after.Measured-stats.Measured, after.Arranged-stats.Arranged, after.Made-stats.Made)
			if after.Measured != stats.Measured || after.Arranged != stats.Arranged || after.Made != stats.Made {
				t.Fatal("overlay animated layout")
			}
			if reduce && (start != end || mid != end) || !reduce && start == end {
				t.Fatal("unexpected transition")
			}
			close, _ := tester.AccessByRole(ui.RoleButton, locales.RegistryDetailClose())
			tester.MoveTo(close.Bounds.Center())
			tester.Advance(700 * time.Millisecond)
			tester.Key(0, ui.KeyEscape)
			if pane() {
				t.Fatal("Escape left an active dialog")
			}
			// Reverse exit and immediately activate Close via keyboard during entry.
			open()
			tester.Key(0, ui.KeyEnter)
			tester.Advance(250 * time.Millisecond)
			if pane() || s.Detail != nil {
				t.Fatal("lost Close while reversing transition")
			}
		})
	}
}

func TestRegistryResultsResizeWithAndWithoutDetail(t *testing.T) {
	for _, list := range []bool{false, true} {
		mode := "grid"
		if list {
			mode = "list"
		}
		t.Run(mode, func(t *testing.T) {
			base := &registryBackend{}
			s := registryState(base)
			s.View = mode
			s.Results = emptyResponse("")
			for i := 1; i <= 16; i++ {
				s.Results.Mods.Items = append(s.Results.Mods.Items, searchItem(models.ForgeKindMod, uint32(i), fmt.Sprintf("Resize fixture %02d", i)))
			}
			bindRegistryTestResultsScope(s)
			s.Backend = &registryInspectorBackend{
				registryBackend: base,
				detail: func(kind string, id uint32) (*models.ForgeDetail, error) {
					return &models.ForgeDetail{Kind: models.ForgeKind(kind), ID: id, Name: "Resize fixture 01"}, nil
				},
				versions: func(kind string, id, page uint32) (*models.ForgeVersionsPage, error) {
					return &models.ForgeVersionsPage{Kind: models.ForgeKind(kind), ItemID: id}, nil
				},
			}
			tester := ui.NewTester(func() { registryPageForTest(s) }, 1200, 680)
			const first, second = "Resize fixture 01", "Resize fixture 02"
			scroller, ok := tester.AccessByRole(ui.RoleScroll, locales.RegistryA11yResults())
			if !ok {
				t.Fatal("missing Registry scroller")
			}
			tester.Scroll(ui.Point{X: scroller.Bounds.X + 24, Y: scroller.Bounds.Y + 56}, 0, 12)
			tester.Frame()
			scroll := s.scroll.results
			offset := scroll.Y()
			if offset == 0 {
				t.Fatal("fixture did not scroll")
			}
			check := func(width float32, covered bool) {
				t.Helper()
				a, aOK := tester.AccessByRole(ui.RoleButton, first)
				b, bOK := tester.AccessByRole(ui.RoleButton, second)
				if !aOK || !bOK || a.Offscreen || b.Offscreen || a.Disabled != covered || b.Disabled != covered ||
					a.Bounds.W <= 0 || b.Bounds.W <= 0 {
					t.Fatalf("width %.0f, covered=%t: missing or incorrect card state: %+v, %+v", width, covered, a, b)
				}
				sameRow := a.Bounds.Y == b.Bounds.Y && a.Bounds.X < b.Bounds.X
				sameColumn := a.Bounds.X == b.Bounds.X && a.Bounds.Y < b.Bounds.Y
				if wide := !list && width >= cardGridBreakpoint; wide && !sameRow || !wide && !sameColumn {
					t.Fatalf("width %.0f, covered=%t: incorrect card layout: %+v, %+v", width, covered, a.Bounds, b.Bounds)
				}
				if s.scroll.results != scroll || scroll.Y() != offset {
					t.Fatalf("resize lost results scroll: want %g, got %g", offset, scroll.Y())
				}
			}
			for _, covered := range []bool{false, true} {
				if covered {
					if err := tester.Click(first); err != nil {
						t.Fatal(err)
					}
					waitForRegistryAsync(t, s)
					tester.Frame()
				}
				for _, width := range []float32{1200, 440, 1200} {
					tester.Resize(width, 680)
					tester.Advance(180 * time.Millisecond)
					check(width, covered)
					if covered && !tester.Focused(locales.RegistryDetailClose()) {
						t.Fatal("resize lost drawer focus")
					}
				}
			}
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			check(1200, false)
			if !tester.Focused(first) {
				t.Fatal("drawer dismissal did not restore its opener")
			}
		})
	}
}

func TestRegistryStickyChooser(t *testing.T) {
	for _, width := range []float32{440, 1200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			b := &registryBackend{}
			s := registryState(b)
			item := searchItem(models.ForgeKindMod, 5, "Sticky fixture")
			s.Results = emptyResponse("")
			s.Results.Mods.Items = []models.ForgeSearchItem{item}
			bindRegistryTestResultsScope(s)
			s.SelectedItem = &item
			s.Detail = &models.ForgeDetail{Kind: item.Kind, ID: item.ID, Name: item.Name, Description: stringPointer(strings.Repeat("<p>Read the route details before setting out.</p>", 60))}
			s.Versions = &models.ForgeVersionsPage{Versions: []models.ForgeVersion{{Kind: item.Kind, ItemID: item.ID, ID: 1, Version: "2.0.0"}}}
			for i := 2; i <= 20; i++ {
				s.Versions.Versions = append(s.Versions.Versions, models.ForgeVersion{Kind: item.Kind, ItemID: item.ID, ID: uint32(i), Version: fmt.Sprintf("1.0.%d", i)})
			}
			tt := ui.NewTesterWith(func() { registryPageForTest(s) }, width, 680, ui.TesterOptions{ReduceMotion: width == 440})
			tt.Advance(300 * time.Millisecond)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			bounds := func(role ui.AccessRole, name string) ui.Rect {
				t.Helper()
				n, ok := tt.AccessByRole(role, name)
				if !ok || n.Offscreen {
					t.Fatalf("missing %s: %+v", name, n)
				}
				return n.Bounds
			}
			choose := locales.RegistryDetailChooseVersion()
			action := locales.RegistryActionsInstallVersion("2.0.0")
			trigger := bounds(ui.RoleButton, choose)
			body := bounds(ui.RoleScroll, locales.RegistryA11yDetailContent())
			tt.Scroll(body.Center(), 0, 180)
			tt.Frame()
			if s.scroll.detail.Y() <= 0 || trigger != bounds(ui.RoleButton, choose) || tt.HasText(action) {
				t.Fatal("scroll changed chooser position or exposed install")
			}
			click(locales.RegistryDetailExpand())
			if got := bounds(ui.RoleDialog, locales.RegistryA11yDetails()).W; got != width {
				t.Fatalf("expanded width %g", got)
			}
			offset := s.scroll.detail.Y()
			click(choose)
			if !tt.Focused(locales.RegistryDetailCloseVersions()) || !tt.HasText(action) {
				t.Fatal("sheet did not focus close or expose explicit action")
			}
			sheet := bounds(ui.RoleScroll, locales.RegistryDetailSelectRelease())
			if sheet.Y+sheet.H > trigger.Y || sheet.H > 680*.68 {
				t.Fatalf("unbounded sheet %+v", sheet)
			}
			reading := ui.Point{X: sheet.X + 36, Y: body.Y + 30}
			release := sheet.Center()
			wheel := func(p ui.Point, delta float32) {
				tt.Scroll(p, 0, delta)
				tt.Frame()
			}
			wheel(reading, 80)
			moved := s.scroll.detail.Y()
			if moved <= offset || s.scroll.releases.Y() != 0 {
				t.Fatalf("wheel over exposed detail: detail=%g (was %g), releases=%g", moved, offset, s.scroll.releases.Y())
			}
			wheel(release, 10000)
			if max := s.scroll.releases.MaxY(); max <= 0 || s.scroll.releases.Y() != max || s.scroll.detail.Y() != moved {
				t.Fatalf("release wheel did not reach independent bottom: %g/%g", s.scroll.releases.Y(), max)
			}
			wheel(release, 60)
			if s.scroll.detail.Y() != moved {
				t.Fatal("wheel at bottom went to detail")
			}
			wheel(release, -10000)
			wheel(release, -60)
			if s.scroll.releases.Y() != 0 || s.scroll.detail.Y() != moved {
				t.Fatal("release wheel up went to detail")
			}
			wheel(reading, -80)
			if !s.scroll.sheet.Peek() || s.scroll.detail.Y() != offset || s.scroll.releases.Y() != 0 {
				t.Fatal("detail wheel up did not preserve sheet and return to original offset")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if !tt.Focused(choose) || tt.HasText(action) || s.scroll.detail.Y() != offset {
				t.Fatal("sheet dismissal lost reading position or focus")
			}
			click(locales.RegistryDetailCollapse())
			if got := bounds(ui.RoleDialog, locales.RegistryA11yDetails()).W; got != min(width, 460) {
				t.Fatalf("collapsed width %g", got)
			}
		})
	}
}

func TestRegistryVersionSheetProtectsReadingLinks(t *testing.T) {
	base := &registryBackend{}
	s := registryState(base)
	base.workspace.WorkspaceRevision = 1
	item := searchItem(models.ForgeKindMod, 5, "Keyboard fixture")
	s.Results = emptyResponse("")
	s.Results.Mods.Items = []models.ForgeSearchItem{item}
	bindRegistryTestResultsScope(s)
	const link = "Buried guide"
	body := strings.Repeat("<p>Long description of the night flight.</p>", 60) + `<p><a href="https://example.org/guide">Buried guide</a></p>`
	s.Backend = &registryInspectorBackend{
		registryBackend: base,
		detail: func(kind string, id uint32) (*models.ForgeDetail, error) {
			return &models.ForgeDetail{Kind: item.Kind, ID: id, Name: item.Name, Description: &body}, nil
		},
		versions: func(kind string, id, page uint32) (*models.ForgeVersionsPage, error) {
			return &models.ForgeVersionsPage{Kind: item.Kind, ItemID: id, Versions: []models.ForgeVersion{{Kind: item.Kind, ItemID: id, ID: 1, Version: "1.0.0"}, {Kind: item.Kind, ItemID: id, ID: 2, Version: "2.0.0"}}}, nil
		},
	}
	tt := ui.NewTester(func() { registryPageForTest(s) }, 1200, 680)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	choose := locales.RegistryDetailChooseVersion()
	closeList := locales.RegistryDetailCloseVersions()
	click(locales.RegistryActionsInstallNamed(item.Name))
	waitForRegistryAsync(t, s)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	if !tt.Focused(closeList) {
		t.Error("card Install did not focus the release sheet")
	}
	dismiss := func() {
		t.Helper()
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if !tt.Focused(choose) {
			t.Logf("sheet open: %v", s.scroll.sheet.Peek())
			for _, n := range tt.AccessAll() {
				if n.Focused {
					t.Logf("focused %s", n.Name)
				}
			}
			t.Fatal("Escape did not focus Choose version")
		}
	}
	dismiss()
	scroll, ok := tt.AccessByRole(ui.RoleScroll, locales.RegistryA11yDetailContent())
	if !ok {
		t.Fatal("missing reading surface")
	}
	tt.Scroll(scroll.Bounds.Center(), 0, 10000)
	tt.Frame()
	offset := s.scroll.detail.Y()
	anchor, ok := tt.AccessByRole(ui.RoleLink, link)
	if !ok || anchor.Offscreen || offset <= 0 {
		t.Fatal("fixture link must be visible near the bottom")
	}
	click(choose)
	sheet, ok := tt.AccessByRole(ui.RoleScroll, locales.RegistryDetailSelectRelease())
	if !ok || sheet.Bounds.Y >= anchor.Bounds.Y {
		t.Fatal("link must sit behind the version list")
	}
	for _, reverse := range []bool{true, false} {
		if err := tt.Focus(closeList); err != nil {
			t.Fatal(err)
		}
		visited := false
		for n := 0; n < 24; n++ {
			if reverse {
				tt.Key(ui.Shift, ui.KeyTab)
			} else {
				tt.Key(0, ui.KeyTab)
			}
			tt.Frame()
			if node, _ := tt.AccessByRole(ui.RoleLink, link); node.Focused {
				tt.Key(0, ui.KeyEnter)
				t.Errorf("reverse=%t covered link took focus, dispatched %v", reverse, tt.OpenedURLs())
				break
			}
			if tt.Focused(locales.RegistryDetailCompatibleOnly()) {
				visited = true
			}
		}
		if !visited {
			t.Errorf("reverse=%t: filter not reached", reverse)
		}
	}
	if err := tt.Focus(closeList); err != nil {
		t.Fatal(err)
	}
	dismiss()
	if s.scroll.detail.Y() != offset {
		t.Fatal("sheet moved reading position")
	}
	for i := 0; i < 24; i++ {
		tt.Key(ui.Shift, ui.KeyTab)
		if node, _ := tt.AccessByRole(ui.RoleLink, link); node.Focused {
			tt.Key(0, ui.KeyEnter)
			if len(tt.OpenedURLs()) != 1 {
				t.Fatalf("restored link dispatched %q", tt.OpenedURLs())
			}
			return
		}
	}
	node, _ := tt.AccessByRole(ui.RoleLink, link)
	t.Fatalf("link unavailable after dismissal: %+v", node)
}
