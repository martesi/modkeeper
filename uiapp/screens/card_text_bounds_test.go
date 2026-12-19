package screens

import (
	"fmt"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistryAndLibraryCardTextStaysInside(t *testing.T) {
	for _, width := range []int{400, 1000} {
		for _, view := range []string{"list", "grid"} {
			t.Run(fmt.Sprintf("%s-%d", view, width), func(t *testing.T) {
				testCardTextBounds(t, view, width)
			})
		}
	}
}

func testCardTextBounds(t *testing.T, view string, width int) {
	t.Helper()
	state := registryState(&registryBackend{})
	name := "Late to the Party"
	teaser := strings.Repeat("A long registry description for the test. ", 10) + strings.Repeat("x", 120)
	parent := strings.Repeat("Long parent mod name ", 16)
	path := "C:/Mods/" + strings.Repeat("long-source-path/", 20) + "archive.zip"
	item := models.ForgeSearchItem{Kind: models.ForgeKindAddon, Name: name, Teaser: &teaser,
		ParentModName: &parent, DetailURL: ptr("https://example.test/mod")}
	mod := models.ModSummary{Name: name, SourcePath: &path}
	tester := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			cardLayout(view, float32(width)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.MinWidth(0)).Label("Registry card bounds").Children(func() {
					renderRegistryCard(state, item, "")
				})
				libraryCard(uiapp.Light(), mod, view, width < compactCardBreakpoint, ui.NewSignal(false), func() {}, func() {})
			})
		})
	}, float32(width), 700)
	libraryLabel := locales.LibraryCardGroupName(name)
	if view == "list" {
		libraryLabel = locales.LibraryListRowName(name)
	}
	check := func(label string, texts ...string) {
		t.Helper()
		card, ok := tester.Find(label)
		if !ok {
			t.Fatalf("missing card %q", label)
		}
		for _, text := range texts {
			child, ok := tester.Find(text)
			if !ok || child.W <= 0 || child.H <= 0 || child.X < card.X ||
				child.X+child.W > card.X+card.W-15 || child.Y+child.H > card.Y+card.H {
				t.Fatalf("text %.30q escapes %q: text=%+v card=%+v", text, label, child, card)
			}
		}
	}
	check("Registry card bounds", teaser, locales.RegistryBadgeExtends(parent))
	check(libraryLabel, path)
	for _, site := range tester.Untracked() {
		if strings.Contains(site, "/screens/library_card.go:") {
			t.Fatalf("Library card read reactive state outside its width owner: %s", site)
		}
	}
}
