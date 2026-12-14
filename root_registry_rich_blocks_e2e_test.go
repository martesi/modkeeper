//go:build e2e && !server

package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestHeadlessProductionDesktopRootRegistryRichBlocks(t *testing.T) {
	withRegistryMatchSandbox(t, func(t *testing.T, root string) {
		for _, width := range []float32{1200, 440} {
			t.Run(fmt.Sprint(width), func(t *testing.T) {
				verifyRegistryRichBlocks(t, filepath.Join(root, fmt.Sprint(width)), width)
			})
		}
	})
}

func verifyRegistryRichBlocks(t *testing.T, root string, width float32) {
	const body = `<p><strong>Patrol presets</strong></p><table><thead><tr><th>Preset</th><th>Start time</th><th>Visibility</th><th>Setup guide</th></tr></thead><tbody><tr><th scope="row">Dawn</th><td>06:30</td><td>Clear</td><td><a href="https://example.com/setup">Field notes guide</a></td></tr><tr><th scope="row">Evening</th><td>18:00</td><td>Light haze</td><td><a href="javascript:example">Local only</a></td></tr></tbody></table><blockquote>Choose a preset before starting.</blockquote><pre><code>[patrol]
    route = north
    count = 3</code></pre><hr><p><s>Manual setup</s> · Automatic setup now available.</p>`
	const notes = `<p><em>Release notes</em></p><table><tr><th>Setting</th><th>Before</th><th>Now</th></tr><tr><td>Rounds</td><td>2</td><td><strong>3</strong></td></tr></table><p><a href="https://example.com/changes">All changes</a></p>`
	// Keep 52 DIP in range even with compact font metrics. A short list
	// correctly clamps at its end (TestRegistryDetailScrollClampsForShortCompatibleList).
	tester := mountRegistryDescription(t, root, width, 900, body, notes,
		registryDescriptionRelease{5102, "2.3.0", "^3.0.0", "Requires the older build."},
		registryDescriptionRelease{5103, "2.2.0", "^4.0.0", "Earlier patrol improvements."},
		registryDescriptionRelease{5104, "2.1.0", "^4.0.0", "Initial patrol presets."},
		registryDescriptionRelease{5105, "2.0.0", "^4.0.0", "Earlier releases keep the full-height dialog scrollable."},
		registryDescriptionRelease{5106, "1.9.0", "^4.0.0", "Initial release."})
	tester.MoveTo(ui.Point{})
	// Measure table movement after the 150 ms drawer transition, not
	// while the whole dialog is still sliding into the viewport.
	tester.Advance(200 * time.Millisecond)
	visible := func(role ui.AccessRole, name string) ui.AccessInfo {
		t.Helper()
		n, ok := tester.AccessByRole(role, name)
		if !ok || n.Offscreen || n.Bounds.W <= 0 || n.Bounds.H <= 0 {
			t.Fatalf("missing visible %q: %+v", name, n)
		}
		return n
	}
	panel := visible(ui.RoleComplementary, "Registry details").Bounds
	wantTables := []struct{ rows, columns int }{{3, 4}, {2, 3}}
	tables := 0
	for _, n := range tester.AccessAll() {
		if n.Role != ui.RoleTable {
			continue
		}
		if tables >= len(wantTables) || n.RowCount != wantTables[tables].rows || n.ColumnCount != wantTables[tables].columns || n.Bounds.X < panel.X || n.Bounds.X+n.Bounds.W > panel.X+panel.W || n.Offscreen {
			t.Fatalf("table %d: %+v", tables+1, n)
		}
		tables++
	}
	if tables != len(wantTables) {
		t.Fatalf("want 2 tables, got %d: %q", tables, tester.Texts())
	}
	if _, ok := tester.AccessByRole(ui.RoleLink, "Local only"); ok || len(tester.OpenedURLs()) != 0 || tester.HasText("hidden script text") {
		t.Fatal("unsafe or automatic HTML action")
	}
	header := visible(ui.RoleColumnHeader, "Preset")
	dawn := visible(ui.RoleRowHeader, "Dawn")
	if header.Bounds.X != dawn.Bounds.X || header.Bounds.Y >= dawn.Bounds.Y || dawn.RowIndex != 2 || dawn.ColumnIndex != 1 {
		t.Fatalf("unaligned headers: %+v, %+v", header, dawn)
	}
	settings := visible(ui.RoleColumnHeader, "Setting").Bounds
	for _, name := range []string{"Match version 2.4.6", "Install 2.4.6"} {
		button := visible(ui.RoleButton, name).Bounds
		if button.Y+button.H > settings.Y || button.X+button.W > panel.X+panel.W {
			t.Fatalf("action %q overlaps table or outside inspector: %+v", name, button)
		}
	}
	filter := func() ui.AccessInfo { return visible(ui.RoleSwitch, "Compatible versions only") }
	y := filter().Bounds.Y
	if width == 440 {
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
		// The longer anchor must start clipped even with Liberation Sans in
		// the full-height 392 DIP drawer. Both Tab and a horizontal wheel
		// gesture must reveal it without moving the inspector.
		start := visible(ui.RoleLink, "Field notes guide").Bounds
		for i := 0; i < 24; i++ {
			tester.Key(0, ui.KeyTab)
			if n, _ := tester.AccessByRole(ui.RoleLink, "Field notes guide"); n.Focused {
				break
			}
		}
		shown := visible(ui.RoleLink, "Field notes guide")
		if !shown.Focused || shown.Bounds.W <= start.W || shown.Bounds.X >= start.X ||
			visible(ui.RoleComplementary, "Registry details").Bounds != panel || len(tester.OpenedURLs()) != 0 {
			t.Fatalf("Tab did not reveal link safely: %+v -> %+v", start, shown)
		}
		point := header.Bounds.Center()
		tester.Scroll(point, -400, 0)
		left := visible(ui.RoleColumnHeader, "Setup guide").Bounds
		tester.Scroll(point, 400, 0)
		right := visible(ui.RoleColumnHeader, "Setup guide").Bounds
		if right.X >= left.X || right.W <= left.W || visible(ui.RoleColumnHeader, "Preset").Bounds.Y != header.Bounds.Y {
			t.Fatalf("table scroll was not isolated: %+v -> %+v", left, right)
		}
	}
	for _, label := range []string{"Field notes guide", "All changes"} {
		if width == 440 && label == "All changes" {
			chooseRegistryVersion(t, tester)
		}
		tester.ClickAt(visible(ui.RoleLink, label).Bounds.Center())
	}
	if got := tester.OpenedURLs(); len(got) != 2 || got[0] != "https://example.com/setup" || got[1] != "https://example.com/changes" {
		t.Fatalf("opened %q", got)
	}
	copyAll := func(cell string) string {
		tester.ClickAt(visible(ui.RoleText, cell).Bounds.Center())
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Key(ui.Cmd, ui.KeyC)
		return tester.Clipboard()
	}
	text := copyAll("Clear")
	if !strings.HasPrefix(text, "Patrol presets") || !strings.Contains(text, "Field notes guide") || !strings.Contains(text, "[patrol]\n    route = north\n    count = 3") || !strings.HasSuffix(text, "Automatic setup now available.") {
		t.Fatalf("item copy: %q", text)
	}
	if got := copyAll("Rounds"); !strings.HasPrefix(got, "Release notes") || !strings.Contains(got, "Now") || !strings.HasSuffix(got, "All changes") {
		t.Fatalf("release copy: %q", got)
	}
	releaseY := visible(ui.RoleCell, "Rounds").Bounds.Y
	tester.Scroll(visible(ui.RoleCell, "Rounds").Bounds.Center(), 0, 52)
	offset := filter().Bounds.Y
	if offset != y || visible(ui.RoleCell, "Rounds").Bounds.Y >= releaseY {
		t.Fatal("vertical wheel over table did not scroll the inspector")
	}
	scrolledTable := visible(ui.RoleColumnHeader, "Setup guide").Bounds
	for _, want := range []bool{true, false} {
		if want {
			tester.ClickAt(filter().Bounds.Center())
		} else {
			tester.Key(0, ui.KeySpace)
		}
		check := filter()
		if !check.Focused || check.Checked != want || check.Bounds.Y != offset || tester.HasText("Install 2.3.0") == want || !tester.HasText("Install 2.4.6") || !tester.HasText("Install 2.2.0") || !tester.HasText("Install 2.1.0") {
			t.Fatalf("compatibility filter moved from %v, lost focus or returned wrong releases: %+v %q", offset, check, tester.Texts())
		}
		if got := visible(ui.RoleColumnHeader, "Setup guide").Bounds; got != scrolledTable {
			t.Fatalf("filter reset the description table scroll: %+v -> %+v", scrolledTable, got)
		}
	}
}
