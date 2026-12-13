//go:build !js

package screens

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
)

func TestRegistryDescriptionsRenderNatively(t *testing.T) {
	const description = `<p>Explore <strong>Night Patrol</strong> &amp; keep your kit.</p><ul><li>New routes</li><li>Night signals</li></ul><p>Read the <a href="https://example.com/guide">setup guide</a>.</p>`
	const notes = `<p><em>Release notes</em><br>Improved tracking.</p><a href="javascript:example">Unsafe link label</a><script>hidden script text</script><img src="https://example.com/tracking.png">`
	lib := "lib"
	workspace := &models.LibraryWorkspace{
		ActiveLibraryID: &lib, Settings: config.DefaultSettings(),
		Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{ID: lib, Name: "Demo Library", SPTVersion: stringPointer("4.0.11")})},
	}
	state := registryState(&registryBackend{workspace: workspace})
	state.ShellLayout = true
	state.Detail = &models.ForgeDetail{Kind: models.ForgeKindMod, ID: 51, Name: "Night Patrol", Description: stringPointer(description)}
	state.Versions = &models.ForgeVersionsPage{
		Kind: models.ForgeKindMod, ItemID: 51,
		Versions: []models.ForgeVersion{{Kind: models.ForgeKindMod, ItemID: 51, ID: 51, Version: "1.0.0", Description: stringPointer(notes)}},
	}
	state.Results = emptyResponse("4.0.11")
	state.Results.Mods.Items = []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 51, "Night Patrol")}
	bindRegistryTestResultsScope(state)
	tester := ui.NewTester(func() { RegistryView(state) }, 1000, 760)
	visible := strings.Join(tester.Texts(), "")
	for _, want := range []string{"Explore Night Patrol & keep your kit.", "• New routes\n• Night signals", "Release notes\nImproved tracking.", "Unsafe link label"} {
		if !strings.Contains(visible, want) {
			t.Errorf("missing rendered text %q in %q", want, visible)
		}
	}
	for _, unwanted := range []string{"<p>", "<li>", "hidden script text", "tracking.png"} {
		if strings.Contains(visible, unwanted) {
			t.Errorf("unwanted HTML content %q appeared", unwanted)
		}
	}
	if _, ok := tester.AccessByRole(ui.RoleLink, "Unsafe link label"); ok {
		t.Error("unsafe URL became a link")
	}
	const address = "https://example.com/guide"
	link, ok := tester.AccessByRole(ui.RoleLink, "setup guide")
	if !ok || link.Value != address || link.Offscreen {
		t.Fatalf("safe link missing or wrong: %+v", link)
	}
	if urls := tester.OpenedURLs(); len(urls) != 0 {
		t.Fatalf("rendering description opened %q", urls)
	}
	tester.ClickAt(ui.Point{X: link.Bounds.X + link.Bounds.W/2, Y: link.Bounds.Y + link.Bounds.H/2})
	if urls := tester.OpenedURLs(); len(urls) != 1 || urls[0] != address {
		t.Errorf("link activation opened %q, want %q", urls, address)
	}
	const plain = "Explore Night Patrol & keep your kit.\n\n• New routes\n• Night signals\n\nRead the setup guide."
	body, ok := tester.Find(plain)
	if !ok {
		t.Fatal("missing assembled description text")
	}
	tester.ClickAt(ui.Point{X: body.X + 5, Y: body.Y + 5})
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Key(ui.Cmd, ui.KeyC)
	if got := tester.Clipboard(); got != plain {
		t.Errorf("copy description = %q, want %q", got, plain)
	}
}

func TestParseForgeDescriptionListParagraphs(t *testing.T) {
	const raw = `<ol><li><p>First</p><ul><li><p>Detail</p></li></ul></li><li>Second</li></ol>`
	var text strings.Builder
	for _, run := range parseForgeDescription(raw) {
		text.WriteString(run.text)
	}
	if got, want := text.String(), "1. First\n  • Detail\n2. Second"; got != want {
		t.Fatalf("formatted list = %q, want %q", got, want)
	}
}
