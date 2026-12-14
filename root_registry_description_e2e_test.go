//go:build e2e && !server

package main

import (
	"context"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestHeadlessProductionDesktopRootRegistryRendersForgeDescriptions(t *testing.T) {
	withRegistryMatchSandbox(t, verifyRegistryDescriptions)
}

func verifyRegistryDescriptions(t *testing.T, root string) {
	const setup = "https://example.com/setup"
	const changes = "https://example.com/changes"
	const body = `<p>Explore <strong>Night Patrol</strong> &amp; keep your kit.</p><ul><li>New routes</li><li>Night signals</li></ul><p>Read the <a href="` + setup + `">setup guide</a>.</p>`
	const notes = `<p><em>Release notes</em><br>Improved tracking.</p><p><a href="` + changes + `">Full changes</a> · <a href="javascript:example">Unsafe link</a></p>`
	tester := mountRegistryDescription(t, root, 1200, 800, body, notes)
	rendered := strings.Join(tester.Texts(), "\n")
	for _, text := range []string{"Explore Night Patrol & keep your kit.", "• New routes\n• Night signals", "Release notes\nImproved tracking.", "Unsafe link"} {
		if !strings.Contains(rendered, text) {
			t.Errorf("missing formatted text %q in UI: %q", text, rendered)
		}
	}
	for _, text := range []string{"<p>", "hidden script text", "description-resource.png", "release-resource.html"} {
		if strings.Contains(rendered, text) {
			t.Errorf("HTML markup/content %q leaked into the UI", text)
		}
	}
	if _, ok := tester.AccessByRole(ui.RoleLink, "Unsafe link"); ok {
		t.Error("unsafe URL became actionable")
	}
	if urls := tester.OpenedURLs(); len(urls) != 0 {
		t.Fatalf("rendering automatically opened URLs: %q", urls)
	}
	writeRegistryDescriptionProof(t, tester)
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	for _, item := range []struct{ label, url string }{{"setup guide", setup}, {"Full changes", changes}} {
		if item.label == "Full changes" {
			chooseRegistryVersion(t, tester)
		}
		link, ok := tester.AccessByRole(ui.RoleLink, item.label)
		if !ok || link.Offscreen || link.Value != item.url {
			t.Fatalf("missing visible safe %q link: %+v", item.label, link)
		}
		tester.ClickAt(ui.Point{X: link.Bounds.X + link.Bounds.W/2, Y: link.Bounds.Y + link.Bounds.H/2})
	}
	if urls := tester.OpenedURLs(); len(urls) != 2 || urls[0] != setup || urls[1] != changes {
		t.Fatalf("deliberate activation dispatched wrong URLs: %q", urls)
	}
}

type registryDescriptionRelease struct {
	id                               int
	version, constraint, description string
}

func mountRegistryDescription(t *testing.T, root string, width, height float32, body, release string, extra ...registryDescriptionRelease) *ui.Tester {
	t.Helper()
	desktopTaskStateDir = filepath.Join(root, "task-state")
	bus := uiapp.NewEventBus()
	var appBackend uiapp.Backend
	fixture := testkit.NewFixtureAtWithAppSetup(t, filepath.Join(root, "app"), func(fixture *testkit.Fixture) func() {
		appBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		return bus.Observe(func(event uiapp.Event) {
			testkit.RecordBusEvent(fixture.Events, event.Kind, event.Sequence, event.Data, func(err error) {
				t.Errorf("record production Registry description event: %v", err)
			})
		})
	})
	fixture.InstallArchives(fixture.WriteArchive("Local Patrol Mod", "entry.dll"))
	const name = "Night Patrol Fixture"
	var mu sync.Mutex
	var unexpected []string
	forge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		const metadata = `{"current_page":1,"last_page":1}`
		switch r.URL.Path {
		case "/mods":
			_, _ = w.Write([]byte(`{"data":[{"id":51,"guid":"patrol-fixture","name":"` + name + `","slug":"night-patrol"}],"meta":` + metadata + `}`))
		case "/addons":
			_, _ = w.Write([]byte(`{"data":[],"meta":` + metadata + `}`))
		case "/mod/51":
			description := body + `<img src="http://` + r.Host + `/description-resource.png">`
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
				"id": 51, "guid": "patrol-fixture", "name": name, "slug": "night-patrol", "description": description,
			}})
		case "/mod/51/versions":
			notes := release + `<iframe src="http://` + r.Host + `/release-resource.html"></iframe><script>hidden script text</script>`
			var versions []map[string]any
			for _, v := range append([]registryDescriptionRelease{{5101, "2.4.6", "^4.0.0", notes}}, extra...) {
				versions = append(versions, map[string]any{"id": v.id, "version": v.version, "link": "http://" + r.Host + "/archive-" + v.version + ".zip",
					"content_length": 128, "spt_version_constraint": v.constraint, "description": v.description})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": versions, "meta": json.RawMessage(metadata)})
		default:
			mu.Lock()
			unexpected = append(unexpected, r.Method+" "+r.URL.Path)
			mu.Unlock()
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(forge.Close)
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = forge.URL
	settings.Theme = config.ThemeLight
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatalf("configure synthetic Forge: %v", err)
	}
	if err := fixture.App.Library.WaitForInitialLoad(); err != nil {
		t.Fatal(err)
	}
	var registry *screens.RegistryState
	uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithRegistryHook(b, bus, manage, func(state *screens.RegistryState) {
			registry = state
		})
	})
	t.Cleanup(func() {
		if registry != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := registry.WaitForAsyncWorkForTesting(ctx); err != nil {
				t.Errorf("drain Registry fixture work: %v", err)
			}
		}
		mu.Lock()
		defer mu.Unlock()
		if len(unexpected) != 0 {
			t.Errorf("rendering/activation requested HTML resources or other unexpected paths: %q", unexpected)
		}
	})
	tester := ui.NewTester(RootView(appBackend, bus), width, height)
	waitForDesktopRootWorkspace(t, tester, bus)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; UI=%q", label, err, tester.Texts())
		}
	}
	click("Registry")
	if !waitForDesktopRootText(t, tester, name) {
		t.Fatalf("synthetic Forge result did not load: %q", tester.Texts())
	}
	click(name)
	if !waitForDesktopRootText(t, tester, "v2.4.6") {
		t.Fatalf("synthetic Forge release did not load: %q", tester.Texts())
	}

	chooseRegistryVersion(t, tester)
	return tester
}

func writeRegistryDescriptionProof(t *testing.T, tester *ui.Tester) {
	t.Helper()
	out := os.Getenv("MODKEEPER_REGISTRY_DESCRIPTION_PROOF")
	if out == "" {
		return
	}
	tester.MoveTo(ui.Point{})
	tester.Frame()
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	encodeErr := png.Encode(f, tester.Image())
	closeErr := f.Close()
	if encodeErr != nil {
		t.Fatal(encodeErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}

func TestHeadlessProductionDesktopRootRegistryStyledForgeLinks(t *testing.T) {
	withRegistryMatchSandbox(t, verifyRegistryStyledForgeLinks)
}

func verifyRegistryStyledForgeLinks(t *testing.T, root string) {
	const guide = "https://example.com/setup"
	const notesURL = "http://example.com/release"
	const first = "Start with the complete desktop setup guide and read the compatibility notes before downloading this release"
	const second = "Another guide"
	const third = "Changes in this build"
	const body = `<p><a href="` + guide + `">Start with the <strong>complete desktop setup guide</strong> and read the <em>compatibility notes</em> before downloading this release</a><a href="` + guide + `"><code>Another</code> guide</a></p>`
	const notes = `<p><a href="` + notesURL + `">Changes in <em>this build</em></a> · <a href="javascript:alert(1)">Unsafe executable</a> · <a href="//example.com/guide">Unsafe relative</a> · <a href="https://someone@example.com/private">Unsafe credentials</a></p>`
	tester := mountRegistryDescription(t, root, 440, 800, body, notes)
	tester.Advance(250 * time.Millisecond)
	var got []string
	for _, n := range tester.AccessAll() {
		if n.Role == ui.RoleLink {
			got = append(got, n.Name)
		}
	}
	filtered := slices.DeleteFunc(got, func(s string) bool { return s == "Open in Forge" })
	if !slices.Equal(filtered, []string{first, second, third}) {
		t.Fatalf("want one accessible link per source anchor (including separate adjacent same-URL anchors), got %q", filtered)
	}
	for i, item := range []struct{ name, url string }{{first, guide}, {second, guide}, {third, notesURL}} {
		link, ok := tester.AccessByRole(ui.RoleLink, item.name)
		if !ok || (link.Value != item.url && link.Description != item.url) || (i == 0 && link.Bounds.H <= 24) {
			t.Fatalf("link name, target or wrapping mismatch: %+v", link)
		}
	}
	if urls := tester.OpenedURLs(); len(urls) != 0 {
		t.Fatalf("rendering opened URLs: %q", urls)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	linkFocused := func(name string) bool { link, _ := tester.AccessByRole(ui.RoleLink, name); return link.Focused }
	for i := 0; i < 50 && !linkFocused(first); i++ {
		tester.Key(0, ui.KeyTab)
	}
	if !linkFocused(first) {
		t.Fatal("could not Tab to first anchor")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Key(0, ui.KeyTab)
	if !linkFocused(second) {
		t.Fatal("next Tab should reach the second anchor rather than another styled span")
	}
	tester.Key(0, ui.KeySpace)
	tester.Key(ui.Shift, ui.KeyTab)
	if !linkFocused(first) {
		t.Fatal("Shift+Tab should return to the first anchor")
	}
	chooseRegistryVersion(t, tester)
	for i := 0; i < 25 && !linkFocused(third); i++ {
		tester.Key(0, ui.KeyTab)
	}
	if !linkFocused(third) {
		t.Fatal("could not Tab to the release-notes anchor")
	}
	tester.Key(0, ui.KeyEnter)
	if got := tester.OpenedURLs(); !slices.Equal(got, []string{guide, guide, notesURL}) {
		t.Fatalf("keyboard activated unwanted URLs: %q", got)
	}
}
